<script lang="ts">
  import { onMount } from "svelte";
  import {
    ApiError, del, fileQuery, get, post,
    type FileEntry, type FileListing, type FileRoot, type OnConflict, type TrashItem, type User, type UserUsage,
  } from "../lib/api";
  import { t, tError } from "../lib/i18n.svelte";
  import { bytes, dateTime } from "../lib/format";

  let { me }: { me: User } = $props();

  const PAGE = 200;

  let roots = $state<FileRoot[]>([]);
  let root = $state<FileRoot | null>(null);
  let path = $state("");
  let listing = $state<FileListing | null>(null);
  let entries = $state<FileEntry[]>([]);
  let mode = $state<"browse" | "trash">("browse");
  let trash = $state<TrashItem[]>([]);
  let loaded = $state(false);
  let error = $state("");
  let notice = $state("");
  let busy = $state(false);

  let newFolder = $state<string | null>(null);
  let renaming = $state<string | null>(null);
  let newName = $state("");
  let clip = $state<{ op: "copy" | "move"; area: string; entry: FileEntry } | null>(null);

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
      root = r; path = l.path; listing = l; entries = l.entries; mode = "browse";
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

  async function showTrash(keepNotice = false) {
    error = "";
    if (!keepNotice) notice = "";
    try {
      trash = (await get<{ items: TrashItem[] }>("/files/trash")).items;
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

  onMount(() => { loadRoots(); loadMine(); });
</script>

<div class="row"><h1>{t("web.nav.files")}</h1><span class="spacer"></span>
  {#if mine?.quotaBytes != null}
    <span class="mine muted" title={t("web.quota.mineHint")}>{t("web.quota.mine", { used: bytes(mine.usedBytes) ?? "", quota: bytes(mine.quotaBytes) ?? "" })}</span>
  {/if}
  {#if mode === "browse"}
    <button onclick={() => showTrash()}>{t("web.files.trash")}</button>
  {:else}
    <button onclick={() => root && open(root, path)}>{t("web.files.backToFiles")}</button>
  {/if}
</div>
{#if error}<p class="alert bad" role="alert">{error}</p>{/if}
{#if notice}<p class="alert ok" role="status">{notice}</p>{/if}

{#if loaded && roots.length === 0}
  <section class="card"><p class="muted">{me.role === "admin" ? t("web.files.noAreasAdmin") : t("web.files.noAccess")}</p></section>
{:else if mode === "trash"}
  <section class="card">
    <h2>{t("web.files.trash")}</h2>
    <p class="muted">{t("web.files.trashHint")}</p>
    {#if trash.length === 0}
      <p class="muted">{t("web.files.trashEmpty")}</p>
    {:else}
      <div class="table-wrap"><table>
        <thead><tr><th>{t("web.files.name")}</th><th>{t("web.files.location")}</th><th>{t("web.files.size")}</th><th>{t("web.files.deletedAt")}</th><th></th></tr></thead>
        <tbody>
          {#each trash as it (it.id)}
            <tr>
              <td><span class="kind" aria-hidden="true">{it.isDir ? "▸" : ""}</span>{it.name}</td>
              <td><span class="muted">{areaName(it.areaId)}</span> <code>/{it.originalPath}</code></td>
              <td class="num">{it.isDir ? "" : bytes(it.size)}</td>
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

    <section class="card main">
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
        <button class="small" disabled={busy} onclick={() => root && open(root, path)}>{t("web.files.refresh")}</button>
      </div>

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
          <div class="table-wrap"><table class="files">
            <thead><tr><th>{t("web.files.name")}</th><th class="num">{t("web.files.size")}</th><th class="mod">{t("web.files.modified")}</th><th><span class="sr">{t("web.files.actions")}</span></th></tr></thead>
            <tbody>
              {#each entries as f (f.path)}
                <tr>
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
                      <span class="kind" aria-hidden="true"></span><button class="link file" onclick={() => download(f)} title={t("web.files.download")}>{f.name}</button>
                    {/if}
                  </td>
                  <td class="num">{f.isDir || f.link ? "" : bytes(f.size)}</td>
                  <td class="mod">{dateTime(f.modified)}</td>
                  <td class="act"><div class="row end">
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
    </section>
  </div>
{/if}

<style>
  .mine { font-size: 0.85rem; }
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
