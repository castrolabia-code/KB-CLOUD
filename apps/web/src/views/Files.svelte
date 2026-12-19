<script lang="ts">
  import { onMount } from "svelte";
  import {
    ApiError, del, fileQuery, get, post, put,
    type FileEntry, type FileListing, type FileRoot, type OnConflict, type TrashItem, type User, type UserUsage,
  } from "../lib/api";
  import { t, tError } from "../lib/i18n.svelte";
  import { bytes, dateTime } from "../lib/format";
  import { uploads, type UploadItem } from "../lib/uploads.svelte";
  import Gallery from "./Gallery.svelte";
  import Search from "./Search.svelte";
  import Duplicates from "./Duplicates.svelte";
  import Versions from "./Versions.svelte";
  import FileRequests from "./FileRequests.svelte";
  import DocViewer from "./DocViewer.svelte";
  import { isCover, viewKind } from "../lib/viewer";
  import { playQueue } from "../lib/player.svelte";

  let { me }: { me: User } = $props();

  const PAGE = 200;

  let roots = $state<FileRoot[]>([]);
  let root = $state<FileRoot | null>(null);
  let path = $state("");
  let listing = $state<FileListing | null>(null);
  let entries = $state<FileEntry[]>([]);
  let mode = $state<"browse" | "trash" | "gallery" | "search" | "dupes">("browse");
  let trash = $state<TrashItem[]>([]);
  let retention = $state(0);
  let retentionInput = $state(0);
  let trashSel = $state<Set<string>>(new Set());
  let trashBytes = $derived(trash.reduce((n, it) => n + (it.size ?? 0), 0));
  let loaded = $state(false);
  let error = $state("");
  let notice = $state("");
  let busy = $state(false);

  let newFolder = $state<string | null>(null);
  let renaming = $state<string | null>(null);
  let newName = $state("");
  let viewing = $state<FileEntry | null>(null);
  let versionsOf = $state<FileEntry | null>(null);
  let requesting = $state(false);
  let clip = $state<{ op: "copy" | "move"; area: string; entry: FileEntry } | null>(null);

  // ZIP (ADR-0029)
  interface ArchiveJob { kind?: "zip" | "unzip"; state: "none" | "running" | "done" | "failed" | "canceled"; areaId?: string; path?: string; doneBytes?: number; totalBytes?: number; error?: string; result?: { entry: FileEntry; files: number; skipped: number } | null }
  let sel = $state<Set<string>>(new Set());
  let job = $state<ArchiveJob>({ state: "none" });
  let jobTimer: ReturnType<typeof setTimeout> | undefined;
  let jobPct = $derived(job.totalBytes ? Math.min(100, Math.round(((job.doneBytes ?? 0) / job.totalBytes) * 100)) : 0);
  const isZip = (f: FileEntry) => !f.isDir && !f.link && f.name.toLowerCase().endsWith(".zip");
  const parentOf = (p: string) => p.split("/").slice(0, -1).join("/");

  async function pollJob(first = false) {
    clearTimeout(jobTimer);
    try {
      const prev = job.state;
      job = await get<ArchiveJob>("/files/archive-job");
      if (job.state === "running") jobTimer = setTimeout(() => pollJob(), 1000);
      else if (prev === "running" && !first && job.state === "done" && root && job.areaId === root.areaId) await reload();
    } catch { /* the status is informative only */ }
  }

  function toggleSel(name: string) {
    const next = new Set(sel);
    if (next.has(name)) next.delete(name); else next.add(name);
    sel = next;
  }

  async function zipSelected() {
    if (!root || sel.size === 0) return;
    const names = [...sel];
    const suggested = names.length === 1 ? names[0].replace(/\.[^.]*$/, "") || names[0] : (crumbs.at(-1)?.name ?? "ZIP");
    const name = prompt(t("web.zip.namePrompt"), suggested);
    if (!name?.trim()) return;
    error = ""; notice = "";
    try {
      job = await post<ArchiveJob>("/files/zip", { area: root.areaId, path, names, name: name.trim() });
      sel = new Set();
      jobTimer = setTimeout(() => pollJob(), 500);
    } catch (e) { error = e instanceof ApiError && e.code === "conflict" ? t("web.zip.busy") : tError(e); }
  }

  async function unzip(f: FileEntry) {
    if (!root) return;
    error = ""; notice = "";
    try {
      job = await post<ArchiveJob>("/files/unzip", { area: root.areaId, path: f.path });
      jobTimer = setTimeout(() => pollJob(), 500);
    } catch (e) { error = e instanceof ApiError && e.code === "conflict" ? t("web.zip.busy") : tError(e); }
  }

  async function cancelJob() {
    try { await del("/files/archive-job"); } catch (e) { error = tError(e); }
    await pollJob(true);
  }

  let mine = $state<UserUsage | null>(null);
  const loadMine = () => get<UserUsage>("/files/usage").then((u) => (mine = u)).catch(() => {});

  let canWrite = $derived(listing?.access === "write");
  let crumbs = $derived.by(() => {
    if (!root) return [];
    const base = root.path ? root.path.split("/") : [];
    const parts = path ? path.split("/") : [];
    const out = [{ name: root.name, path: root.path }];
    for (let i = base.length; i < parts.length; i++) out.push({ name: parts[i], path: parts.slice(0, i + 1).join("/") });
    return out;
  });
  let areaName = $derived((id: string) => roots.find((r) => r.areaId === id)?.areaName ?? id);

  async function loadRoots() {
    try {
      roots = (await get<{ items: FileRoot[] }>("/files/roots")).items;
      if (!root && roots.length) await open(roots[0], roots[0].path);
      loaded = true;
    } catch (e) { error = tError(e); }
  }

  /** Opens a folder. keepNotice keeps the message of the operation that triggered a reload. */
  async function open(r: FileRoot, p: string, keepNotice = false) {
    error = ""; renaming = null; newFolder = null;
    if (!keepNotice) notice = "";
    try {
      const l = await get<FileListing>(`/files/list?${fileQuery(r.areaId, p)}&limit=${PAGE}`);
      root = r; path = l.path; listing = l; entries = l.entries; mode = "browse"; sel = new Set();
    } catch (e) {
      root = r; path = p; listing = null; entries = [];
      error = tError(e);
    }
  }

  async function more() {
    if (!root || !listing) return;
    try {
      const l = await get<FileListing>(`/files/list?${fileQuery(root.areaId, path)}&offset=${entries.length}&limit=${PAGE}`);
      entries = [...entries, ...l.entries]; listing = { ...l, entries };
    } catch (e) { error = tError(e); }
  }

  const reload = () => root && open(root, path, true);

  /** Runs a mutation; on a name clash offers to keep both (never overwrites). */
  async function run<T>(f: (p: OnConflict) => Promise<T>, ok: string): Promise<T | null> {
    busy = true; error = ""; notice = "";
    try {
      let res: T;
      try { res = await f("fail"); }
      catch (e) {
        if (e instanceof ApiError && e.code === "file.exists" && confirm(t("web.files.keepBoth"))) res = await f("rename");
        else throw e;
      }
      notice = ok;
      return res;
    } catch (e) { error = tError(e); return null; }
    finally { busy = false; }
  }

  async function mkdir(e: SubmitEvent) {
    e.preventDefault();
    if (!root || newFolder == null) return;
    const name = newFolder.trim();
    if (await run((p) => post("/files/mkdir", { area: root!.areaId, path, name, onConflict: p }), t("web.files.created"))) {
      await reload();
    }
  }

  async function rename(e: SubmitEvent, f: FileEntry) {
    e.preventDefault();
    if (!root) return;
    if (await run((p) => post("/files/rename", { area: root!.areaId, path: f.path, newName: newName.trim(), onConflict: p }), t("web.files.renamed"))) {
      await reload();
    }
  }

  async function toTrash(f: FileEntry) {
    if (!root || !confirm(t("web.files.confirmTrash", { name: f.name }))) return;
    if (await run(() => post("/files/trash", { area: root!.areaId, path: f.path }), t("web.files.trashed"))) await reload();
  }

  async function paste() {
    if (!root || !clip) return;
    const c = clip;
    const res = await run<{ skippedLinks: number; sourceKept: boolean }>(
      (p) => post(`/files/${c.op}`, { area: c.area, path: c.entry.path, toArea: root!.areaId, toPath: path, onConflict: p }),
      t(c.op === "copy" ? "web.files.copied" : "web.files.moved"),
    );
    if (res) {
      loadMine();
      if (res.skippedLinks > 0) notice += " " + t("web.files.skippedLinks", { n: res.skippedLinks });
      if (res.sourceKept) notice += " " + t("web.files.sourceKept");
      clip = null;
      await reload();
    }
  }

  /** Checks the session first (refreshing it if needed), then lets the browser download. */
  async function download(f: FileEntry) {
    if (!root) return;
    const q = fileQuery(root.areaId, f.path);
    try {
      await get(`/files/stat?${q}`);
      location.assign(`/api/v1/files/download?${q}`);
    } catch (e) { error = tError(e); }
  }

  /** Music plays in the panel's player (with the folder as queue), PDF/images/text open in the viewer, the rest downloads. */
  function openFile(f: FileEntry) {
    if (!root) return;
    const kind = viewKind(f.name);
    if (kind === "audio") {
      const tracks = entries.filter((e) => !e.isDir && !e.link && viewKind(e.name) === "audio");
      const cover = entries.find((e) => !e.isDir && !e.link && isCover(e.name))?.path ?? null;
      const area = root.areaId;
      playQueue(tracks.map((e) => ({ area, path: e.path, name: e.name, cover })), tracks.findIndex((e) => e.path === f.path));
    } else if (kind) {
      viewing = f;
    } else {
      download(f);
    }
  }

  async function showTrash(keepNotice = false) {
    error = "";
    if (!keepNotice) notice = "";
    try {
      const res = await get<{ items: TrashItem[]; retentionDays: number }>("/files/trash");
      trash = res.items;
      retention = retentionInput = res.retentionDays;
      trashSel = new Set([...trashSel].filter((id) => trash.some((it) => it.id === id)));
      mode = "trash";
    } catch (e) { error = tError(e); }
  }

  async function restore(it: TrashItem) {
    if (await run((p) => post(`/files/trash/${it.id}/restore`, { onConflict: p }), t("web.files.restored"))) await showTrash(true);
  }

  async function purge(it: TrashItem) {
    if (!confirm(t("web.files.confirmPurge", { name: it.name }))) return;
    if (await run(() => del(`/files/trash/${it.id}`), t("web.files.purged"))) await showTrash(true);
  }

  async function restorePicked() {
    const items = trash.filter((it) => trashSel.has(it.id));
    busy = true; error = ""; notice = "";
    let ok = 0;
    const failed: string[] = [];
    for (const it of items) {
      try {
        try { await post(`/files/trash/${it.id}/restore`, { onConflict: "fail" }); }
        catch (e) {
          // Never overwrite: a name clash keeps both, as in a single restore.
          if (e instanceof ApiError && e.code === "file.exists") await post(`/files/trash/${it.id}/restore`, { onConflict: "rename" });
          else throw e;
        }
        ok++;
      } catch (e) { failed.push(t("web.files.restoreFailed", { name: it.name, error: tError(e) })); }
    }
    busy = false;
    trashSel = new Set();
    await showTrash(true);
    notice = ok ? t("web.files.restoredMany", { count: ok }) : "";
    error = failed.join(" ");
  }

  function togglePick(id: string) {
    const next = new Set(trashSel);
    if (next.has(id)) next.delete(id); else next.add(id);
    trashSel = next;
  }

  async function emptyTrash() {
    if (!confirm(t("web.files.confirmEmpty", { count: trash.length }))) return;
    const res = await run(() => del<{ purged: number; freedBytes: number }>("/files/trash"), "");
    if (res) {
      await showTrash(true);
      notice = t("web.files.emptied", { count: res.purged, size: bytes(res.freedBytes) ?? "" });
    }
  }

  async function saveRetention(e: SubmitEvent) {
    e.preventDefault();
    if (await run(() => put("/admin/files/trash-policy", { retentionDays: Number(retentionInput) }), t("web.files.retentionSaved"))) await showTrash(true);
  }

  // Uploads (ADR-0016)
  let picker = $state<HTMLInputElement>();
  let folderPicker = $state<HTMLInputElement>();
  let dragging = $state(0);

  function addFiles(list: Iterable<File | { file: File; rel: string }>) {
    if (!root || !canWrite) { error = t("web.upload.readOnly"); return; }
    uploads.add(list, root.areaId, path);
  }

  function picked(e: Event) {
    const input = e.currentTarget as HTMLInputElement;
    if (input.files) addFiles(Array.from(input.files));
    input.value = "";
  }

  /** Folder picker: webkitRelativePath is "Folder/sub/file.ext". */
  function pickedFolder(e: Event) {
    const input = e.currentTarget as HTMLInputElement;
    const list = Array.from(input.files ?? []).map((file) => {
      const rel = (file as File & { webkitRelativePath: string }).webkitRelativePath;
      return { file, rel: rel.includes("/") ? rel.slice(0, rel.lastIndexOf("/")) : "" };
    });
    input.value = "";
    if (list.length) addFiles(list);
  }

  /** Reads a dropped folder recursively. readEntries returns batches. */
  async function walk(entry: FileSystemEntry, rel: string, out: { file: File; rel: string }[]) {
    if (entry.isFile) {
      const file = await new Promise<File>((res, rej) => (entry as FileSystemFileEntry).file(res, rej));
      out.push({ file, rel });
      return;
    }
    if (!entry.isDirectory) return;
    const reader = (entry as FileSystemDirectoryEntry).createReader();
    const sub = rel ? `${rel}/${entry.name}` : entry.name;
    for (;;) {
      const batch = await new Promise<FileSystemEntry[]>((res, rej) => reader.readEntries(res, rej));
      if (!batch.length) break;
      for (const ch of batch) await walk(ch, sub, out);
    }
  }

  async function dropped(e: DragEvent) {
    e.preventDefault();
    dragging = 0;
    const dt = e.dataTransfer;
    if (!dt) return;
    // Entries must be taken synchronously, before the first await.
    const entries = Array.from(dt.items).filter((i) => i.kind === "file")
      .map((i) => ({ entry: i.webkitGetAsEntry?.() ?? null, file: i.getAsFile() }));
    const list: { file: File; rel: string }[] = [];
    try {
      for (const x of entries) {
        if (x.entry?.isDirectory) await walk(x.entry, "", list);
        else if (x.file) list.push({ file: x.file, rel: "" });
      }
    } catch { error = t("web.upload.folderUnreadable"); }
    if (list.length) addFiles(list);
  }

  const dragHasFiles = (e: DragEvent) => !!e.dataTransfer?.types.includes("Files");

  function replace(it: UploadItem) {
    if (confirm(t("web.upload.confirmReplace", { name: it.name }))) uploads.resolve(it, "replace");
  }

  const uploadPlace = (it: UploadItem) => areaName(it.area) + (it.dir ? "/" + it.dir : "");

  onMount(() => {
    // A folder upload publishes many files: refresh at most every 700 ms.
    let pending: ReturnType<typeof setTimeout> | null = null;
    uploads.onPublished = (it) => {
      if (!root || it.area !== root.areaId || mode !== "browse") return;
      if (it.dir !== path && !it.dir.startsWith(path ? path + "/" : "")) return;
      pending ??= setTimeout(() => { pending = null; loadMine(); void reload(); }, 700);
    };
    loadRoots(); loadMine(); void pollJob(true);
    return () => { uploads.onPublished = () => {}; clearTimeout(jobTimer); };
  });
</script>

<div class="row"><h1>{t("web.nav.files")}</h1><span class="spacer"></span>
  {#if mine?.quotaBytes != null}
    <span class="mine muted" title={t("web.quota.mineHint")}>{t("web.quota.mine", { used: bytes(mine.usedBytes) ?? "", quota: bytes(mine.quotaBytes) ?? "" })}</span>
  {/if}
  {#if mode === "browse"}
    {#if root}
      <button onclick={() => (mode = "search")}>{t("web.search.open")}</button>
      <button onclick={() => (mode = "gallery")} title={t("web.gallery.hint")}>{t("web.gallery.open")}</button>
      <button onclick={() => (mode = "dupes")}>{t("web.dupes.open")}</button>
    {/if}
    <button onclick={() => showTrash()}>{t("web.files.trash")}</button>
  {:else}
    <button onclick={() => root && open(root, path)}>{t("web.files.backToFiles")}</button>
  {/if}
</div>
{#if error}<p class="alert bad" role="alert">{error}</p>{/if}
{#if notice}<p class="alert ok" role="status">{notice}</p>{/if}
{#if job.state === "running"}
  <div class="alert info row" role="status">
    <span>{t("web.zip." + job.kind + "Running", { name: "/" + (job.path ?? "") })}</span>
    <progress max="100" value={jobPct} aria-label={t("web.zip." + job.kind + "Running", { name: "" })}></progress>
    <span class="num">{jobPct}%</span>
    <button class="small" onclick={cancelJob}>{t("common.cancel")}</button>
  </div>
{:else if job.state === "done" && job.result}
  <div class="alert ok row" role="status">
    <span>{t("web.zip." + job.kind + "Done", { name: job.result.entry.name, files: job.result.files })}{job.result.skipped ? " " + t("web.zip.skipped", { n: job.result.skipped }) : ""}</span>
    <span class="spacer"></span>
    {#if root && job.areaId === root.areaId}
      <button class="small" onclick={() => root && job.result && open(root, job.result.entry.isDir ? job.result.entry.path : parentOf(job.result.entry.path))}>{t("web.zip.show")}</button>
    {/if}
    <button class="small" onclick={cancelJob}>{t("web.zip.dismiss")}</button>
  </div>
{:else if job.state === "failed"}
  <div class="alert bad row" role="alert">
    <span>{t("web.zip." + job.kind + "Failed")} {job.error ? t("errors." + job.error) : ""}</span>
    <span class="spacer"></span><button class="small" onclick={cancelJob}>{t("web.zip.dismiss")}</button>
  </div>
{/if}

{#if loaded && roots.length === 0}
  <section class="card"><p class="muted">{me.role === "admin" ? t("web.files.noAreasAdmin") : t("web.files.noAccess")}</p></section>
{:else if mode === "gallery" && root}
  <section class="card">
    <Gallery area={root.areaId} {path} onOpenFolder={(f) => root && open(root, f)} onClose={() => (mode = "browse")} />
  </section>
{:else if mode === "search" && root}
  <section class="card">
    <Search area={root.areaId} {path} onOpenFolder={(f) => root && open(root, f)} onOpenFile={(f) => openFile(f)} onClose={() => (mode = "browse")} />
  </section>
{:else if mode === "dupes" && root}
  <section class="card">
    <Duplicates area={root.areaId} {path} onOpenFolder={(f) => root && open(root, f)} onClose={() => (mode = "browse")} />
  </section>
{:else if mode === "trash"}
  <section class="card">
    <h2>{t("web.files.trash")}</h2>
    <p class="muted">{retention > 0 ? t("web.files.trashRetention", { days: retention }) : t("web.files.trashHint")}</p>
    {#if me.role === "admin"}
      <form class="row" onsubmit={saveRetention}>
        <label>{t("web.files.retentionLabel")}
          <input type="number" min="0" max="3650" step="1" required bind:value={retentionInput} class="days" />
        </label>
        <button type="submit" disabled={busy || Number(retentionInput) === retention}>{t("web.files.retentionSave")}</button>
      </form>
    {/if}
    {#if trash.length === 0}
      <p class="muted">{t("web.files.trashEmpty")}</p>
    {:else}
      <div class="row">
        <span class="muted">{t("web.files.trashTotal", { count: trash.length, size: bytes(trashBytes) ?? "" })}</span>
        <span class="spacer"></span>
        <button disabled={busy || trashSel.size === 0} onclick={restorePicked}>{t("web.files.restoreSelected", { count: trashSel.size })}</button>
        {#if me.role === "admin"}<button class="danger" disabled={busy} onclick={emptyTrash}>{t("web.files.emptyTrash")}</button>{/if}
      </div>
      <div class="table-wrap"><table>
        <thead><tr><th><input type="checkbox" aria-label={t("web.files.selectAll")} checked={trashSel.size === trash.length}
          onchange={(e) => (trashSel = new Set(e.currentTarget.checked ? trash.map((it) => it.id) : []))} /></th><th>{t("web.files.name")}</th><th>{t("web.files.location")}</th><th>{t("web.files.size")}</th><th>{t("web.files.deletedAt")}</th><th></th></tr></thead>
        <tbody>
          {#each trash as it (it.id)}
            <tr>
              <td><input type="checkbox" aria-label={it.name} checked={trashSel.has(it.id)} onchange={() => togglePick(it.id)} /></td>
              <td><span class="kind" aria-hidden="true">{it.isDir ? "▸" : ""}</span>{it.name}</td>
              <td><span class="muted">{areaName(it.areaId)}</span> <code>/{it.originalPath}</code></td>
              <td class="num">{it.size == null ? "" : bytes(it.size)}</td>
              <td>{dateTime(it.deletedAt)}</td>
              <td><div class="row end">
                <button class="small" disabled={busy} onclick={() => restore(it)}>{t("web.files.restore")}</button>
                {#if me.role === "admin"}<button class="small danger" disabled={busy} onclick={() => purge(it)}>{t("web.files.purge")}</button>{/if}
              </div></td>
            </tr>
          {/each}
        </tbody>
      </table></div>
    {/if}
  </section>
{:else}
  <div class="explorer">
    <nav class="roots card" aria-label={t("web.files.locations")}>
      <h3>{t("web.files.locations")}</h3>
      {#each roots as r (r.areaId + "/" + r.path)}
        <button class="root" aria-current={root?.areaId === r.areaId && root?.path === r.path ? "true" : undefined} onclick={() => open(r, r.path)}>
          <span class="rname">{r.name}</span>
          <span class="rmeta">
            {#if r.status !== "available"}<span class="badge bad">{t("storage.status." + r.status)}</span>
            {:else if r.access === "read"}<span class="badge info">{t("web.files.readOnly")}</span>{/if}
          </span>
        </button>
      {/each}
    </nav>

    <div class="card main" role="region" aria-label={t("web.nav.files")} class:dropping={dragging > 0 && canWrite}
      ondragenter={(e) => { if (dragHasFiles(e)) { e.preventDefault(); dragging++; } }}
      ondragover={(e) => { if (dragHasFiles(e)) { e.preventDefault(); if (e.dataTransfer) e.dataTransfer.dropEffect = canWrite ? "copy" : "none"; } }}
      ondragleave={() => (dragging = Math.max(0, dragging - 1))}
      ondrop={dropped}>
      {#if dragging > 0 && canWrite}<div class="dropzone" aria-hidden="true">{t("web.upload.dropHere")}</div>{/if}
      <div class="row toolbar">
        <ol class="crumbs" aria-label={t("web.files.path")}>
          {#each crumbs as c, i (c.path)}
            <li>{#if i < crumbs.length - 1}<button class="link" onclick={() => root && open(root, c.path)}>{c.name}</button>{:else}<span aria-current="location">{c.name}</span>{/if}</li>
          {/each}
        </ol>
        <span class="spacer"></span>
        {#if clip}
          <span class="clip muted">{t(clip.op === "copy" ? "web.files.clipCopy" : "web.files.clipMove", { name: clip.entry.name })}</span>
          <button class="small primary" disabled={busy || !canWrite} onclick={paste}>{t("web.files.pasteHere")}</button>
          <button class="small" onclick={() => (clip = null)}>{t("common.cancel")}</button>
        {/if}
        <button class="small" disabled={busy || !canWrite} onclick={() => (newFolder = "")}>{t("web.files.newFolder")}</button>
        <button class="small primary" disabled={!canWrite} onclick={() => picker?.click()}>{t("web.upload.upload")}</button>
        <button class="small" disabled={!canWrite} onclick={() => folderPicker?.click()}>{t("web.upload.uploadFolder")}</button>
        {#if me.role !== "guest"}<button class="small" disabled={!canWrite} onclick={() => (requesting = true)}>{t("web.drops.open")}</button>{/if}
        <input class="sr" type="file" multiple tabindex="-1" aria-hidden="true" bind:this={picker} onchange={picked} />
        <input class="sr" type="file" webkitdirectory tabindex="-1" aria-hidden="true" bind:this={folderPicker} onchange={pickedFolder} />
        <button class="small" disabled={busy} onclick={() => root && open(root, path)}>{t("web.files.refresh")}</button>
      </div>

      {#if uploads.items.length}
        <section class="uploads" aria-label={t("web.upload.title")}>
          <div class="row">
            <h3>{t("web.upload.title")}</h3><span class="spacer"></span>
            <button class="small" onclick={() => uploads.clearFinished()}>{t("web.upload.clear")}</button>
          </div>
          {#if uploads.active}<p class="muted hint">{t("web.upload.leaveHint")}</p>{/if}
          {#if uploads.conflicts > 1}
            <div class="row allc">
              <span class="warn">{t("web.upload.conflictsN", { n: uploads.conflicts })}</span>
              <button class="small" onclick={() => uploads.resolveAll("rename")}>{t("web.upload.keepBothAll")}</button>
              <button class="small" onclick={() => confirm(t("web.upload.confirmReplaceAll", { n: uploads.conflicts })) && uploads.resolveAll("replace")}>{t("web.upload.replaceAll")}</button>
            </div>
          {/if}
          <ul>
            {#each uploads.items as it (it.key)}
              {@const pct = it.file.size ? Math.min(100, (it.sent / it.file.size) * 100) : it.state === "done" ? 100 : 0}
              <li class={"up " + it.state}>
                <div class="uline">
                  <span class="uname" title={it.name}>{it.name}</span>
                  <span class="muted uplace">{t("web.upload.to", { place: uploadPlace(it) })}</span>
                  <span class="spacer"></span>
                  <span class="ustate">{t("web.upload." + (it.state === "conflict" ? "nameTaken" : it.state))}</span>
                </div>
                {#if it.state !== "done" && it.state !== "cancelled"}
                  <progress max="100" value={pct} aria-label={it.name}></progress>
                {/if}
                <div class="uline small-text">
                  <span class="muted num">{t("web.upload.progress", { sent: bytes(it.state === "done" ? it.file.size : it.sent) ?? "", total: bytes(it.file.size) ?? "" })}</span>
                  <span class="spacer"></span>
                  {#if it.state === "conflict"}
                    <span class="warn">{t("web.upload.conflict")}</span>
                    <button class="small" onclick={() => uploads.resolve(it, "rename")}>{t("web.upload.keepBoth")}</button>
                    <button class="small" onclick={() => replace(it)}>{t("web.upload.replace")}</button>
                  {:else if it.state === "failed"}
                    <span class="bad-text">{tError(it.error)}</span>
                    <button class="small" onclick={() => uploads.retry(it)}>{t("web.upload.retry")}</button>
                  {/if}
                  {#if it.state !== "done" && it.state !== "cancelled"}
                    <button class="small" onclick={() => uploads.cancel(it)}>{t("common.cancel")}</button>
                  {/if}
                </div>
              </li>
            {/each}
          </ul>
        </section>
      {/if}

      {#if newFolder != null}
        <form class="inline" onsubmit={mkdir}>
          <label class="grow">{t("web.files.folderName")}<input bind:value={newFolder} required maxlength="255" /></label>
          <button class="primary" disabled={busy}>{t("web.files.create")}</button>
          <button type="button" onclick={() => (newFolder = null)}>{t("common.cancel")}</button>
        </form>
      {/if}

      {#if listing}
        {#if entries.length === 0}
          <p class="muted empty">{t("web.files.emptyFolder")}</p>
        {:else}
          {#if canWrite && sel.size > 0}
            <div class="row selbar">
              <span>{t("web.zip.selected", { n: sel.size })}</span>
              <button class="small primary" disabled={job.state === "running"} onclick={zipSelected}>{t("web.zip.compress")}</button>
              <button class="small" onclick={() => (sel = new Set())}>{t("web.dupes.clear")}</button>
            </div>
          {/if}
          <div class="table-wrap"><table class="files">
            <thead><tr>{#if canWrite}<th class="pick"><input type="checkbox" aria-label={t("web.files.selectAll")} checked={sel.size > 0 && sel.size === entries.filter((e) => !e.link).length}
              onchange={(e) => (sel = new Set(e.currentTarget.checked ? entries.filter((x) => !x.link).map((x) => x.name) : []))} /></th>{/if}<th>{t("web.files.name")}</th><th class="num">{t("web.files.size")}</th><th class="mod">{t("web.files.modified")}</th><th><span class="sr">{t("web.files.actions")}</span></th></tr></thead>
            <tbody>
              {#each entries as f (f.path)}
                <tr>
                  {#if canWrite}<td class="pick">{#if !f.link}<input type="checkbox" aria-label={f.name} checked={sel.has(f.name)} onchange={() => toggleSel(f.name)} />{/if}</td>{/if}
                  <td class="name">
                    {#if renaming === f.path}
                      <form class="inline" onsubmit={(e) => rename(e, f)}>
                        <input aria-label={t("web.files.newName")} bind:value={newName} required maxlength="255" />
                        <button class="small primary" disabled={busy}>{t("web.files.rename")}</button>
                        <button class="small" type="button" onclick={() => (renaming = null)}>{t("common.cancel")}</button>
                      </form>
                    {:else if f.link}
                      <span class="kind" aria-hidden="true">↪</span><span class="muted" title={t("web.files.linkHint")}>{f.name}</span>
                    {:else if f.isDir}
                      <span class="kind dir" aria-hidden="true">▸</span><button class="link" onclick={() => root && open(root, f.path)}>{f.name}</button>
                    {:else}
                      <span class="kind" aria-hidden="true"></span><button class="link file" onclick={() => openFile(f)} title={viewKind(f.name) === "audio" ? t("web.player.play") : viewKind(f.name) ? t("web.viewer.open") : t("web.files.download")}>{f.name}</button>
                    {/if}
                  </td>
                  <td class="num">{f.isDir || f.link ? "" : bytes(f.size)}</td>
                  <td class="mod">{dateTime(f.modified)}</td>
                  <td class="act"><div class="row end">
                    {#if !f.link && !f.isDir}<button class="small" onclick={() => download(f)}>{t("web.files.download")}</button>{/if}
                    {#if !f.link && !f.isDir}<button class="small" onclick={() => (versionsOf = f)}>{t("web.versions.open")}</button>{/if}
                    {#if canWrite && isZip(f)}<button class="small" disabled={job.state === "running"} onclick={() => unzip(f)}>{t("web.zip.extract")}</button>{/if}
                    {#if !f.link}
                      <button class="small" disabled={busy} onclick={() => root && (clip = { op: "copy", area: root.areaId, entry: f })}>{t("web.files.copy")}</button>
                      {#if canWrite}
                        <button class="small" disabled={busy} onclick={() => root && (clip = { op: "move", area: root.areaId, entry: f })}>{t("web.files.move")}</button>
                        <button class="small" disabled={busy} onclick={() => { renaming = f.path; newName = f.name; }}>{t("web.files.rename")}</button>
                      {/if}
                    {/if}
                    {#if canWrite}<button class="small danger" disabled={busy} onclick={() => toTrash(f)}>{t("web.files.toTrash")}</button>{/if}
                  </div></td>
                </tr>
              {/each}
            </tbody>
          </table></div>
          {#if entries.length < listing.total}
            <div class="row more"><button onclick={more}>{t("web.files.loadMore", { shown: entries.length, total: listing.total })}</button></div>
          {/if}
        {/if}
      {/if}
    </div>
  </div>
{/if}

{#if requesting && root}
  <FileRequests area={root.areaId} {path} folderName={crumbs[crumbs.length - 1]?.name ?? root.name} onClose={() => (requesting = false)} />
{/if}
{#if versionsOf && root}
  <Versions area={root.areaId} entry={versionsOf} admin={me.role === "admin"} {canWrite} onChanged={() => void reload()} onClose={() => (versionsOf = null)} />
{/if}
{#if viewing && root}
  <DocViewer area={root.areaId} entry={viewing} onDownload={() => viewing && download(viewing)} onClose={() => (viewing = null)} />
{/if}

<style>
  .pick { width: 2rem; }
  .selbar { margin: 0.5rem 0; }
  .days { width: 7em; }
  .mine { font-size: 0.85rem; }
  .main { position: relative; }
  .main.dropping { outline: 2px dashed var(--kb-primary); outline-offset: -6px; }
  .dropzone {
    position: absolute; inset: 0; z-index: 2; display: grid; place-items: center; pointer-events: none;
    background: color-mix(in srgb, var(--kb-bg) 70%, transparent); font-weight: 600; font-size: 1.1rem;
  }
  .uploads { border: 1px solid var(--kb-border); border-radius: var(--kb-radius-md); padding: var(--kb-space-3); margin-bottom: var(--kb-space-3); }
  .uploads h3 { margin: 0; }
  .allc { gap: var(--kb-space-2); margin-top: var(--kb-space-2); font-size: 0.85rem; flex-wrap: wrap; }
  .uploads ul { list-style: none; margin: var(--kb-space-2) 0 0; padding: 0; display: flex; flex-direction: column; gap: var(--kb-space-3); max-height: 320px; overflow-y: auto; }
  .uploads .hint { font-size: 0.85rem; margin: var(--kb-space-1) 0 0; }
  .uline { display: flex; align-items: center; gap: var(--kb-space-2); flex-wrap: wrap; }
  .uname { font-weight: 500; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; max-width: 50%; }
  .uplace { font-size: 0.85rem; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .ustate { font-size: 0.85rem; }
  .up.done .ustate { color: var(--kb-success); }
  .up.failed .ustate, .bad-text { color: var(--kb-danger); }
  .warn { color: var(--kb-warning); }
  .small-text { font-size: 0.85rem; margin-top: 2px; }
  .up progress {
    appearance: none; width: 100%; height: 8px; border: none; border-radius: var(--kb-radius-pill);
    background: var(--kb-steel-deep); overflow: hidden; margin-top: var(--kb-space-1);
  }
  .up progress::-webkit-progress-bar { background: var(--kb-steel-deep); }
  .up progress::-webkit-progress-value { background: var(--kb-primary); transition: width var(--kb-duration-base) var(--kb-easing); }
  .up progress::-moz-progress-bar { background: var(--kb-primary); }
  .up.retrying progress::-webkit-progress-value { background: var(--kb-warning); }
  .up.retrying progress::-moz-progress-bar { background: var(--kb-warning); }
  .explorer { display: grid; grid-template-columns: 220px 1fr; gap: var(--kb-space-4); align-items: start; }
  .roots { padding: var(--kb-space-3); display: flex; flex-direction: column; gap: 2px; }
  .roots h3 { padding: 0 var(--kb-space-2); }
  .root {
    display: flex; flex-direction: column; align-items: flex-start; gap: 2px; text-align: left;
    border: none; border-left: 2px solid transparent; border-radius: 0; padding: var(--kb-space-2) var(--kb-space-3);
  }
  .root[aria-current="true"] { background: var(--kb-steel-deep); border-left-color: var(--kb-primary); }
  .rname { font-weight: 500; overflow-wrap: anywhere; }
  .main { min-width: 0; padding: var(--kb-space-4); }
  .toolbar { margin-bottom: var(--kb-space-3); }
  .crumbs { list-style: none; display: flex; flex-wrap: wrap; gap: 0; margin: 0; padding: 0; font-size: 0.95rem; }
  .crumbs li + li::before { content: "/"; color: var(--kb-text-muted); padding: 0 var(--kb-space-2); }
  .crumbs [aria-current] { font-weight: 600; }
  button.link {
    border: none; background: none; padding: 0; min-height: 0; color: var(--kb-text); font-weight: 500;
    text-align: left; overflow-wrap: anywhere;
  }
  button.link:hover:not(:disabled) { background: none; color: var(--kb-primary-hover); text-decoration: underline; text-underline-offset: 3px; }
  button.link.file { font-weight: 400; }
  .name { min-width: 200px; }
  .kind { display: inline-block; width: 1.2em; color: var(--kb-steel); }
  .kind.dir { color: var(--kb-primary); }
  .num { text-align: right; font-variant-numeric: tabular-nums; white-space: nowrap; }
  .end { justify-content: flex-end; gap: var(--kb-space-1); }
  .end button { white-space: nowrap; }
  .mod { white-space: nowrap; }
  .empty { padding: var(--kb-space-5) 0; text-align: center; }
  .more { justify-content: center; margin-top: var(--kb-space-3); }
  .clip { font-size: 0.85rem; max-width: 260px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .grow { flex: 1; min-width: 200px; }
  .inline { display: flex; gap: var(--kb-space-2); align-items: flex-end; flex-wrap: wrap; }
  @media (max-width: 760px) {
    .explorer { grid-template-columns: 1fr; }
    .mod { display: none; }
    .files thead { display: none; }
    .files tr { display: grid; grid-template-columns: 1fr auto; border-bottom: 1px solid var(--kb-border); padding: var(--kb-space-2) 0; }
    .files td { border-bottom: none; padding: var(--kb-space-1) var(--kb-space-2); }
    .files td.name { min-width: 0; }
    .files td.act { grid-column: 1 / -1; }
    .files .end { justify-content: flex-start; }
  }
</style>
