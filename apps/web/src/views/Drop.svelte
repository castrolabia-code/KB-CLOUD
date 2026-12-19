<script lang="ts">
  // Public page of a file request link (ADR-0031): no account, no view of the
  // folder. The token comes from the address fragment, which browsers never send
  // to a server, and goes to the API in the X-KB-Drop-Token header only.
  import { onMount } from "svelte";
  import { ApiError } from "../lib/api";
  import { t, tError, locale, languages, setLang, type Lang } from "../lib/i18n.svelte";
  import { bytes, dateTime } from "../lib/format";
  import logo from "$packages/design-system/assets/brand/kb-cloud-mark.svg";

  let { token }: { token: string } = $props();
  interface Info { title: string; expiresAt: string; remainingBytes: number; remainingFiles: number; chunkSize: number }
  interface Item { file: File; sent: number; state: "queued" | "uploading" | "done" | "failed"; error: string }

  let info = $state<Info | null>(null);
  let error = $state("");
  let items = $state<Item[]>([]);
  let running = $state(false);
  let picker: HTMLInputElement | undefined = $state();
  let dragging = $state(false);

  const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));

  async function call<T>(method: string, path: string, body?: unknown, raw?: Blob): Promise<{ res: Response; data: T | null }> {
    const headers: Record<string, string> = { "X-KB-Drop-Token": token };
    if (raw) headers["Content-Type"] = "application/octet-stream";
    else if (body !== undefined) headers["Content-Type"] = "application/json";
    const res = await fetch("/api/v1/drop" + path, {
      method, headers, cache: "no-store", credentials: "omit", referrerPolicy: "no-referrer",
      body: raw ?? (body === undefined ? undefined : JSON.stringify(body)),
    });
    let data: T | null = null;
    try { data = (await res.json()) as T; } catch { /* empty */ }
    return { res, data };
  }

  function fail(res: Response, data: unknown): ApiError {
    const e = (data as { error?: { code: string; message: string } } | null)?.error;
    return new ApiError(res.status, e?.code ?? (res.status >= 500 ? "internal_error" : "bad_request"), e?.message ?? "");
  }

  async function load() {
    const { res, data } = await call<Info>("GET", "/info").catch(() => ({ res: null, data: null }));
    if (!res) { error = t("errors.service_unavailable"); return; }
    if (!res.ok) { error = tError(fail(res, data)); info = null; return; }
    info = data;
  }

  function add(list: FileList | null) {
    if (!list) return;
    for (const f of Array.from(list)) items.push({ file: f, sent: 0, state: "queued", error: "" });
    void run();
  }

  async function send(it: Item) {
    const start = await call<{ id: string; received: number; chunkSize: number }>("POST", "/uploads",
      { name: it.file.name, size: it.file.size, modified: new Date(it.file.lastModified).toISOString() });
    if (!start.res.ok || !start.data) throw fail(start.res, start.data);
    const id = start.data.id;
    const chunk = Math.max(256 << 10, start.data.chunkSize || 8 << 20);
    let offset = 0, failures = 0;
    while (offset < it.file.size) {
      const end = Math.min(offset + chunk, it.file.size);
      try {
        const r = await call<{ received: number }>("PUT", `/uploads/${encodeURIComponent(id)}?offset=${offset}`, undefined, it.file.slice(offset, end));
        const h = r.res.headers.get("Upload-Offset");
        if ((r.res.ok || r.res.status === 409) && h != null) { offset = Number(h); it.sent = offset; failures = 0; continue; }
        const err = fail(r.res, r.data);
        if (r.res.status < 500 && r.res.status !== 429) throw err;
        throw Object.assign(err, { transient: true });
      } catch (e) {
        const transient = !(e instanceof ApiError) || (e as ApiError & { transient?: boolean }).transient;
        if (!transient || ++failures > 6) throw e;
        await sleep(Math.min(30_000, 1000 * 2 ** (failures - 1)));
        const now = await call<{ received: number }>("GET", `/uploads/${encodeURIComponent(id)}`).catch(() => null);
        if (now?.res.ok && now.data) { offset = now.data.received; it.sent = offset; }
      }
    }
    const done = await call("POST", `/uploads/${encodeURIComponent(id)}/complete`);
    if (!done.res.ok) throw fail(done.res, done.data);
  }

  async function run() {
    if (running) return;
    running = true;
    try {
      for (const it of items) {
        if (it.state !== "queued") continue;
        it.state = "uploading";
        try { await send(it); it.sent = it.file.size; it.state = "done"; }
        catch (e) { it.state = "failed"; it.error = e instanceof ApiError ? tError(e) : t("errors.service_unavailable"); }
      }
    } finally {
      running = false;
      await load();
    }
  }

  function pct(it: Item) { return it.file.size ? Math.floor((it.sent / it.file.size) * 100) : 100; }
  const hasFiles = (e: DragEvent) => !!e.dataTransfer?.types.includes("Files");

  onMount(() => {
    void load();
    const warn = (e: BeforeUnloadEvent) => { if (running) e.preventDefault(); };
    addEventListener("beforeunload", warn);
    return () => removeEventListener("beforeunload", warn);
  });
  $effect(() => { document.title = `${info?.title ?? t("web.drop.page")} · ${t("app.name")}`; });
</script>

<div class="page">
  <header>
    <img src={logo} alt="" width="30" height="30" />
    <strong>{t("app.wordmark")}</strong>
    <span class="spacer"></span>
    <label class="compact">
      <span class="sr">{t("web.language")}</span>
      <select value={locale.lang} onchange={(e) => setLang(e.currentTarget.value as Lang)}>
        {#each Object.entries(languages) as [code, name] (code)}<option value={code}>{name}</option>{/each}
      </select>
    </label>
  </header>
  <main class="card">
    {#if error && !info}
      <h1>{t("web.drop.page")}</h1>
      <p class="alert bad" role="alert">{error}</p>
    {:else if info}
      <h1>{info.title}</h1>
      <p class="muted">{t("web.drop.intro")}</p>
      <p class="muted">{t("web.drop.limits", { files: info.remainingFiles, size: bytes(info.remainingBytes) ?? "", date: dateTime(info.expiresAt) ?? "" })}</p>
      <div class="zone" class:over={dragging} role="region" aria-label={t("web.drop.zone")}
        ondragover={(e) => { if (hasFiles(e)) { e.preventDefault(); dragging = true; } }}
        ondragleave={() => (dragging = false)}
        ondrop={(e) => { e.preventDefault(); dragging = false; add(e.dataTransfer?.files ?? null); }}>
        <p>{t("web.drop.dropHere")}</p>
        <button class="primary" disabled={info.remainingFiles <= 0} onclick={() => picker?.click()}>{t("web.drop.choose")}</button>
        <input class="sr" type="file" multiple tabindex="-1" aria-hidden="true" bind:this={picker} onchange={(e) => { add(e.currentTarget.files); e.currentTarget.value = ""; }} />
      </div>
      {#if items.length}
        <ul class="list" aria-live="polite">
          {#each items as it, i (i)}
            <li>
              <span class="name">{it.file.name}</span>
              <span class="muted">{bytes(it.file.size)}</span>
              {#if it.state === "done"}<span class="ok">{t("web.drop.sent")}</span>
              {:else if it.state === "failed"}<span class="bad">{it.error}</span>
              {:else if it.state === "uploading"}<progress max="100" value={pct(it)}></progress>
              {:else}<span class="muted">{t("web.drop.waiting")}</span>{/if}
            </li>
          {/each}
        </ul>
      {/if}
      <p class="muted small">{t("web.drop.privacy")}</p>
    {:else}
      <p class="muted" role="status">{t("common.loading")}</p>
    {/if}
  </main>
</div>

<style>
  .page { min-height: 100vh; display: flex; flex-direction: column; align-items: center; }
  header { width: 100%; display: flex; align-items: center; gap: var(--kb-space-3); padding: var(--kb-space-2) var(--kb-space-5);
    background: linear-gradient(180deg, var(--kb-brand-top), var(--kb-brand-bottom)); border-bottom: 1px solid var(--kb-brand-gold);
    color: var(--kb-brand-silver); color-scheme: dark; letter-spacing: 0.12em; }
  header select { background: #131418; color: var(--kb-brand-silver); border-color: #3D4552; }
  .spacer { flex: 1; }
  main { width: min(720px, calc(100% - 2rem)); margin: var(--kb-space-6) 0; }
  .zone { border: 2px dashed var(--kb-border); border-radius: 8px; padding: var(--kb-space-6); text-align: center; margin: var(--kb-space-4) 0; }
  .zone.over { border-color: var(--kb-primary); background: var(--kb-surface-raised); }
  .list { list-style: none; padding: 0; display: flex; flex-direction: column; gap: var(--kb-space-2); }
  .list li { display: grid; grid-template-columns: 1fr auto 12rem; gap: var(--kb-space-3); align-items: center; }
  .name { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .ok { color: var(--kb-ok, #3fa66b); } .bad { color: var(--kb-danger, #d0504a); }
  progress { width: 100%; }
  .small { font-size: 0.85rem; }
  .compact select { min-height: 32px; padding: 2px var(--kb-space-2); }
  .sr { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); }
  @media (max-width: 560px) { .list li { grid-template-columns: 1fr; } }
</style>
