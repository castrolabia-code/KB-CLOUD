<script lang="ts">
  // Gallery (ADR-0024): photos and videos under a folder and its subfolders, newest
  // first, grouped by month, with thumbnails made by the server and a full-screen
  // viewer. Videos are not played here: they download, to open with any player.
  import { onMount } from "svelte";
  import { fileQuery, get, refreshSession, type MediaItem, type MediaPage } from "../lib/api";
  import { locale, t, tError } from "../lib/i18n.svelte";
  import { bytes, dateTime } from "../lib/format";
  import AddToAlbum from "./AddToAlbum.svelte";

  let { area, path, onOpenFolder, onClose }: {
    area: string; path: string; onOpenFolder: (folder: string) => void; onClose: () => void;
  } = $props();

  const PAGE = 300;
  let items = $state<MediaItem[]>([]);
  let total = $state(0);
  let truncated = $state(false);
  let loading = $state(true);
  let error = $state("");
  let query = $state("");
  let viewing = $state<number | null>(null);
  /** Thumbnails that failed once and were retried after refreshing the session. */
  const retried = new Set<string>();
  let failed = $state<Record<string, boolean>>({});
  /** Selection for "add to album". */
  let selecting = $state(false);
  let picked = $state<Record<string, boolean>>({});
  let pickedPaths = $derived(Object.keys(picked).filter((p) => picked[p]));
  let notice = $state("");

  let shown = $derived(query.trim() ? items.filter((i) => i.name.toLowerCase().includes(query.trim().toLowerCase())) : items);
  let groups = $derived.by(() => {
    const fmt = new Intl.DateTimeFormat(locale.lang, { month: "long", year: "numeric" });
    const out: { label: string; items: { item: MediaItem; index: number }[] }[] = [];
    shown.forEach((item, index) => {
      const label = fmt.format(new Date(item.modified));
      if (out.at(-1)?.label !== label) out.push({ label, items: [] });
      out.at(-1)!.items.push({ item, index });
    });
    return out;
  });
  let current = $derived(viewing == null ? null : shown[viewing] ?? null);

  const thumb = (i: MediaItem, size = 256) => `/api/v1/files/thumbnail?${fileQuery(area, i.path)}&size=${size}`;
  const folderOf = (p: string) => (p.includes("/") ? p.slice(0, p.lastIndexOf("/")) : "");

  async function load(more = false) {
    loading = true; error = "";
    try {
      const p = await get<MediaPage>(`/files/media?${fileQuery(area, path)}&offset=${more ? items.length : 0}&limit=${PAGE}`);
      items = more ? [...items, ...p.items] : p.items;
      total = p.total; truncated = p.truncated;
    } catch (e) { error = tError(e); }
    finally { loading = false; }
  }

  /** A thumbnail can fail because the session cookie expired: refresh once and retry; otherwise show a placeholder. */
  async function broken(e: Event, i: MediaItem) {
    const img = e.currentTarget as HTMLImageElement;
    if (!retried.has(i.path) && (await refreshSession())) {
      retried.add(i.path);
      img.src = thumb(i) + "&r=1";
      return;
    }
    failed[i.path] = true;
  }

  /** Checks the session first, then lets the browser download (as the explorer does). */
  async function download(i: MediaItem) {
    const q = fileQuery(area, i.path);
    try {
      await get(`/files/stat?${q}`);
      location.assign(`/api/v1/files/download?${q}`);
    } catch (e) { error = tError(e); }
  }

  function open(index: number) {
    if (selecting) { const p = shown[index].path; picked[p] = !picked[p]; return; }
    if (shown[index]?.kind === "video") void download(shown[index]);
    else viewing = index;
  }

  function step(d: number) {
    if (viewing == null) return;
    let n = viewing + d;
    while (n >= 0 && n < shown.length && shown[n].kind === "video") n += d; // the viewer shows photos only
    if (n >= 0 && n < shown.length) viewing = n;
  }

  function keys(e: KeyboardEvent) {
    if (viewing == null) return;
    if (e.key === "Escape") viewing = null;
    else if (e.key === "ArrowRight") step(1);
    else if (e.key === "ArrowLeft") step(-1);
  }

  onMount(() => { void load(); });
</script>

<svelte:window onkeydown={keys} />

<div class="row toolbar">
  <h2>{t("web.gallery.title")}</h2>
  <span class="spacer"></span>
  <label class="search"><span class="sr">{t("web.gallery.search")}</span>
    <input type="search" placeholder={t("web.gallery.search")} bind:value={query} />
  </label>
  <button class="small" aria-pressed={selecting} onclick={() => { selecting = !selecting; picked = {}; }}>{selecting ? t("common.cancel") : t("web.albums.select")}</button>
  <button class="small" onclick={onClose}>{t("web.gallery.back")}</button>
</div>
{#if selecting}
  <div class="row pickbar" role="region" aria-label={t("web.albums.select")}>
    <span>{t("web.albums.picked", { n: pickedPaths.length })}</span>
    <AddToAlbum {area} paths={pickedPaths} onDone={(m) => { notice = m; selecting = false; picked = {}; }} />
  </div>
{/if}
{#if notice}<p class="alert ok" role="status">{notice}</p>{/if}
<p class="muted hint">{t("web.gallery.hint")}</p>
{#if error}<p class="alert bad" role="alert">{error}</p>{/if}
{#if truncated}<p class="alert info" role="status">{t("web.gallery.truncated")}</p>{/if}

{#if !loading && items.length === 0 && !error}
  <p class="muted empty">{t("web.gallery.empty")}</p>
{/if}

{#each groups as g (g.label)}
  <section class="month" aria-label={g.label}>
    <h3>{g.label}</h3>
    <ul class="grid">
      {#each g.items as { item, index } (item.path)}
        <li>
          <button class="tile" class:picked={picked[item.path]} aria-pressed={selecting ? !!picked[item.path] : undefined} onclick={() => open(index)} title={item.name + " · " + (dateTime(item.modified) ?? "")}>
            {#if item.kind === "video"}
              <span class="ph"><span class="play" aria-hidden="true">▶</span><span class="ext">{t("web.gallery.video")}</span></span>
            {:else if failed[item.path]}
              <span class="ph"><span class="ext">{item.name.split(".").pop()?.toUpperCase()}</span></span>
            {:else}
              <img src={thumb(item)} alt={item.name} loading="lazy" decoding="async" onerror={(e) => broken(e, item)} />
            {/if}
          </button>
        </li>
      {/each}
    </ul>
  </section>
{/each}

{#if loading}<p class="muted" role="status">{t("common.loading")}</p>{/if}
{#if !loading && items.length < total}
  <div class="row more"><button onclick={() => load(true)}>{t("web.gallery.loadMore", { shown: items.length, total })}</button></div>
{/if}

{#if current}
  <div class="viewer" role="dialog" aria-modal="true" aria-label={current.name}>
    <div class="vbar">
      <span class="vname" title={current.path}>{current.name}</span>
      <span class="muted">{dateTime(current.modified)} · {bytes(current.size)}</span>
      <span class="spacer"></span>
      <AddToAlbum {area} paths={[current.path]} onDone={(m) => { notice = m; viewing = null; }} />
      <button class="small" onclick={() => current && download(current)}>{t("web.files.download")}</button>
      <button class="small" onclick={() => { if (current) { onOpenFolder(folderOf(current.path)); viewing = null; } }}>{t("web.gallery.openFolder")}</button>
      <button class="small" onclick={() => (viewing = null)} aria-label={t("common.close")}>✕</button>
    </div>
    <div class="stage">
      <button class="nav" onclick={() => step(-1)} aria-label={t("web.gallery.prev")} disabled={viewing === 0}>‹</button>
      {#key current.path}
        {#if failed[current.path + "@1024"]}
          <p class="muted">{t("errors.file.no_preview")}</p>
        {:else}
          <img src={thumb(current, 1024)} alt={current.name} onerror={() => current && (failed[current.path + "@1024"] = true)} />
        {/if}
      {/key}
      <button class="nav" onclick={() => step(1)} aria-label={t("web.gallery.next")} disabled={viewing === shown.length - 1}>›</button>
    </div>
  </div>
{/if}

<style>
  .toolbar { gap: var(--kb-space-2); flex-wrap: wrap; margin-bottom: var(--kb-space-1); }
  .toolbar h2 { margin: 0; }
  .search input { min-width: 200px; }
  .hint { font-size: 0.85rem; margin: 0 0 var(--kb-space-3); }
  .month h3::first-letter { text-transform: uppercase; }
  .month h3 { margin: var(--kb-space-4) 0 var(--kb-space-2); }
  .grid { list-style: none; margin: 0; padding: 0; display: grid; grid-template-columns: repeat(auto-fill, minmax(132px, 1fr)); gap: var(--kb-space-2); }
  .tile {
    display: block; width: 100%; aspect-ratio: 1; padding: 0; border: 1px solid var(--kb-border); border-radius: var(--kb-radius-md);
    overflow: hidden; background: var(--kb-steel-deep); min-height: 0;
  }
  .tile:hover:not(:disabled) { border-color: var(--kb-primary); background: var(--kb-steel-deep); }
  .tile.picked { outline: 3px solid var(--kb-primary); outline-offset: -3px; }
  .tile.picked img { opacity: 0.75; }
  .pickbar { gap: var(--kb-space-3); flex-wrap: wrap; padding: var(--kb-space-2) 0; }
  .vbar :global(select) { background: #131418; color: #E6E8EB; border-color: #3D4552; }
  .tile img { width: 100%; height: 100%; object-fit: cover; display: block; }
  .ph { display: flex; flex-direction: column; align-items: center; justify-content: center; height: 100%; gap: var(--kb-space-1); color: var(--kb-text-muted); }
  .play { font-size: 1.8rem; color: var(--kb-primary); }
  .ext { font-size: 0.8rem; letter-spacing: 0.08em; }
  .empty { padding: var(--kb-space-5) 0; text-align: center; }
  .more { justify-content: center; margin-top: var(--kb-space-3); }
  .viewer { position: fixed; inset: 0; z-index: 50; background: rgba(8, 9, 11, 0.94); display: flex; flex-direction: column; color: #E6E8EB; }
  .vbar { display: flex; align-items: center; gap: var(--kb-space-3); padding: var(--kb-space-2) var(--kb-space-4); flex-wrap: wrap; }
  .vbar .muted { color: #9AA3AF; font-size: 0.85rem; }
  .vbar button { color: #E6E8EB; border-color: #3D4552; }
  .vname { font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; max-width: 40vw; }
  .stage { flex: 1; display: flex; align-items: center; justify-content: center; gap: var(--kb-space-2); min-height: 0; padding: 0 var(--kb-space-2) var(--kb-space-3); }
  .stage img { max-width: calc(100% - 120px); max-height: 100%; object-fit: contain; }
  .nav { font-size: 2rem; width: 48px; height: 64px; color: #E6E8EB; border-color: #3D4552; background: transparent; }
  @media (max-width: 760px) {
    .grid { grid-template-columns: repeat(auto-fill, minmax(96px, 1fr)); }
    .stage img { max-width: calc(100% - 88px); }
    .nav { width: 36px; }
  }
</style>
