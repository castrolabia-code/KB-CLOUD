// Resumable upload queue for the panel (ADR-0016). Files go one at a time in
// chunks; a dropped connection is retried with backoff and resumes from the
// offset the server confirmed. Re-selecting a file after a page reload finds
// its unfinished session (same place, name, size and date) and continues it.
import { ApiError, del, get, post, refreshSession, fileQuery, type FileEntry } from "./api";

export type UploadState = "queued" | "conflict" | "uploading" | "retrying" | "done" | "failed" | "cancelled";
export type UploadPolicy = "fail" | "rename" | "replace";

export interface ServerUpload {
  id: string; areaId: string; path: string; name: string; size: number; received: number;
  chunkSize: number; onConflict: UploadPolicy; modified?: string; createdAt: string; updatedAt: string;
}

export interface UploadItem {
  key: number;
  file: File;
  area: string;
  dir: string;
  /** Folder that existed when queued; only levels below it are created. */
  base: string;
  name: string;
  state: UploadState;
  sent: number;
  error: unknown;
  id: string | null;
  policy: UploadPolicy;
  result: FileEntry | null;
}

const MAX_RETRIES = 6;
let nextKey = 1;

const modifiedOf = (f: File) => new Date(f.lastModified).toISOString();
/** Re-reads the state: it changes across awaits (cancel button). */
const stopped = (it: UploadItem) => it.state === "cancelled";
const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));

/** Sends one chunk with XHR (fetch has no upload progress). */
function sendChunk(id: string, offset: number, blob: Blob, onProgress: (n: number) => void, signal: { xhr?: XMLHttpRequest }):
  Promise<{ status: number; offset: number | null; body: { error?: { code: string; message: string } } | null }> {
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest();
    signal.xhr = xhr;
    xhr.open("PUT", `/api/v1/files/uploads/${encodeURIComponent(id)}?offset=${offset}`);
    xhr.setRequestHeader("Content-Type", "application/octet-stream");
    xhr.setRequestHeader("X-KB-CSRF", "1");
    xhr.withCredentials = true;
    xhr.upload.onprogress = (e) => onProgress(e.loaded);
    xhr.onload = () => {
      let body = null;
      try { body = JSON.parse(xhr.responseText); } catch { /* not JSON */ }
      const h = xhr.getResponseHeader("Upload-Offset");
      resolve({ status: xhr.status, offset: h == null ? null : Number(h), body });
    };
    xhr.onerror = () => reject(new Error("network"));
    xhr.onabort = () => reject(new Error("aborted"));
    xhr.send(blob);
  });
}

class UploadQueue {
  items = $state<UploadItem[]>([]);
  /** Called after a file is published, to refresh the listing and usage. */
  onPublished: (it: UploadItem) => void = () => {};
  private running = false;
  private current: { xhr?: XMLHttpRequest } = {};

  get active() {
    return this.items.some((i) => i.state === "queued" || i.state === "uploading" || i.state === "retrying");
  }

  /** Queues files. rel, when given, is each file's folder relative to dir
   * (folder uploads); missing folders are created on the way. */
  add(files: Iterable<File | { file: File; rel: string }>, area: string, dir: string) {
    for (const f of files) {
      const file = f instanceof File ? f : f.file;
      const rel = f instanceof File ? "" : f.rel;
      const d = [dir, rel].filter(Boolean).join("/");
      this.items.push({
        key: nextKey++, file, area, dir: d, base: dir, name: file.name, state: "queued", sent: 0, error: null,
        id: null, policy: "fail", result: null,
      });
    }
    void this.pump();
  }

  /** Applies one answer to every pending name clash. */
  resolveAll(policy: UploadPolicy) {
    for (const x of this.items) if (x.state === "conflict") { x.policy = policy; x.state = "queued"; x.error = null; }
    void this.pump();
  }

  get conflicts() { return this.items.filter((i) => i.state === "conflict").length; }

  private made = new Set<string>();

  /** Creates the destination folders of a folder upload, one level at a time.
   * An existing folder is reused (merged into), never replaced. */
  private async ensureDir(area: string, base: string, dir: string) {
    const parts = dir ? dir.split("/") : [];
    const from = base ? base.split("/").length + 1 : 1;
    for (let i = from; i <= parts.length; i++) {
      const p = parts.slice(0, i).join("/");
      const key = area + "\u0000" + p;
      if (this.made.has(key)) continue;
      try {
        await post("/files/mkdir", { area, path: parts.slice(0, i - 1).join("/"), name: parts[i - 1], onConflict: "fail" });
      } catch (e) {
        if (!(e instanceof ApiError && e.code === "file.exists")) throw e;
      }
      this.made.add(key);
    }
  }

  /** The user chose how to resolve a name clash. */
  resolve(it: UploadItem, policy: UploadPolicy) {
    const x = this.find(it);
    if (!x) return;
    x.policy = policy; x.state = "queued"; x.error = null;
    void this.pump();
  }

  retry(it: UploadItem) {
    const x = this.find(it);
    if (!x) return;
    x.state = "queued"; x.error = null;
    void this.pump();
  }

  async cancel(it: UploadItem) {
    const x = this.find(it);
    if (!x) return;
    const was = x.state;
    x.state = "cancelled";
    if (was === "uploading" || was === "retrying") this.current.xhr?.abort();
    if (x.id) {
      try { await del(`/files/uploads/${x.id}`); } catch { /* expires on its own */ }
      x.id = null;
    }
  }

  clearFinished() {
    this.items = this.items.filter((i) => i.state !== "done" && i.state !== "cancelled");
  }

  private find(it: UploadItem) { return this.items.find((i) => i.key === it.key); }

  private async pump() {
    if (this.running) return;
    this.running = true;
    try {
      for (;;) {
        const it = this.items.find((i) => i.state === "queued");
        if (!it) break;
        await this.upload(it);
      }
    } finally { this.running = false; }
  }

  /** Finds an unfinished session of this same file, so a reload resumes. */
  private async existing(it: UploadItem): Promise<ServerUpload | null> {
    const { items } = await get<{ items: ServerUpload[] }>("/files/uploads");
    const mod = modifiedOf(it.file);
    return items.find((u) => u.areaId === it.area && u.path === it.dir && u.name === it.name &&
      u.size === it.file.size && u.modified != null && new Date(u.modified).getTime() === new Date(mod).getTime()) ?? null;
  }

  private async upload(it: UploadItem) {
    it.state = "uploading"; it.error = null;
    try {
      let s: ServerUpload | null = it.id ? await get<ServerUpload>(`/files/uploads/${it.id}`).catch(() => null) : null;
      s ??= await this.existing(it);
      if (!s) {
        await this.ensureDir(it.area, it.base, it.dir);
        // Ask before sending gigabytes if the name is already taken.
        if (it.policy === "fail") {
          const taken = await get(`/files/stat?${fileQuery(it.area, it.dir ? `${it.dir}/${it.name}` : it.name)}`)
            .then(() => true, (e) => (e instanceof ApiError && e.code === "file.not_found" ? false : Promise.reject(e)));
          if (taken) { it.state = "conflict"; return; }
        }
        s = await post<ServerUpload>("/files/uploads", {
          area: it.area, path: it.dir, name: it.name, size: it.file.size,
          onConflict: it.policy, modified: modifiedOf(it.file),
        });
      }
      it.id = s.id;
      it.sent = s.received;
      await this.sendAll(it, s);
      if (this.find(it)?.state === "cancelled") return;
      it.state = "uploading";
      try {
        const r = await post<{ entry: FileEntry }>(`/files/uploads/${it.id}/complete`, it.policy === "fail" ? {} : { onConflict: it.policy });
        it.result = r.entry; it.name = r.entry.name; it.id = null; it.state = "done";
        this.onPublished(it);
      } catch (e) {
        if (e instanceof ApiError && e.code === "file.exists") { it.state = "conflict"; return; }
        throw e;
      }
    } catch (e) {
      if (stopped(it)) return;
      it.state = "failed"; it.error = e;
      if (e instanceof ApiError && (e.code === "upload.not_found" || e.code === "upload.hash_mismatch")) it.id = null;
    }
  }

  private async sendAll(it: UploadItem, s: ServerUpload) {
    const size = it.file.size;
    const chunk = Math.max(256 << 10, s.chunkSize || 8 << 20);
    let offset = s.received;
    let failures = 0;
    while (offset < size) { // an empty file has nothing to send
      if (stopped(it)) return;
      const end = Math.min(offset + chunk, size);
      try {
        const r = await sendChunk(it.id!, offset, it.file.slice(offset, end), (n) => (it.sent = offset + n), this.current);
        if (r.status === 401 && (await refreshSession())) continue;
        if (r.status === 200 && r.offset != null) {
          offset = r.offset; it.sent = offset; failures = 0;
          if (it.state === "retrying") it.state = "uploading";
          continue;
        }
        if (r.status === 409 && r.body?.error?.code === "upload.offset_mismatch" && r.offset != null) {
          offset = r.offset; it.sent = offset;
          continue;
        }
        const err = new ApiError(r.status, r.body?.error?.code ?? (r.status >= 500 ? "internal_error" : "bad_request"), r.body?.error?.message ?? "");
        if (r.status < 500 && r.status !== 409 && r.status !== 429) throw err;
        throw Object.assign(err, { transient: true });
      } catch (e) {
        if (stopped(it)) return;
        const transient = !(e instanceof ApiError) || (e as ApiError & { transient?: boolean }).transient;
        if (!transient || ++failures > MAX_RETRIES) throw e;
        it.state = "retrying";
        await sleep(Math.min(30_000, 1000 * 2 ** (failures - 1)));
        if (stopped(it)) return;
        // Ask the server where it stands before resending.
        const now = await get<ServerUpload>(`/files/uploads/${it.id}`).catch(() => null);
        if (now) { offset = now.received; it.sent = offset; }
      }
    }
  }
}

export const uploads = new UploadQueue();

// Leaving the page stops uploads; warn while any is running.
addEventListener("beforeunload", (e) => {
  if (uploads.active) e.preventDefault();
});
