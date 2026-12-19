<script lang="ts">
  // Family albums (ADR-0026): private until members are added; photos are references, never copies.
  import { onMount } from "svelte";
  import {
    albumItemUrl, del, get, patch, post, put, refreshSession,
    type Album, type AlbumDetail, type AlbumItem, type User,
  } from "../lib/api";
  import { t, tError } from "../lib/i18n.svelte";
  import { dateTime } from "../lib/format";

  let { me }: { me: User } = $props();

  let albums = $state<Album[] | null>(null);
  let open = $state<AlbumDetail | null>(null);
  let error = $state("");
  let notice = $state("");
  let busy = $state(false);
  let newName = $state("");
  let renaming = $state<string | null>(null);
  let member = $state({ username: "", role: "viewer" as "viewer" | "contributor" });
  let viewing = $state<number | null>(null);
  const retried = new Set<string>();
  let failed = $state<Record<string, boolean>>({});

  let isOwner = $derived(open?.role === "owner");
  let photos = $derived(open?.items ?? []);
  let current = $derived(viewing == null ? null : photos[viewing] ?? null);

  async function run(f: () => Promise<void>, ok = "") {
    busy = true; error = ""; notice = "";
    try { await f(); notice = ok; } catch (e) { error = tError(e); }
    finally { busy = false; }
  }

  const loadList = () => run(async () => { albums = (await get<{ items: Album[] }>("/albums")).items; });
  const show = (id: string) => run(async () => { open = await get<AlbumDetail>(`/albums/${encodeURIComponent(id)}`); viewing = null; });
  const reload = () => open && show(open.id);
  const base = () => `/albums/${encodeURIComponent(open!.id)}`;

  function create(e: SubmitEvent) {
    e.preventDefault();
    const name = newName;
    void run(async () => {
      const a = await post<Album>("/albums", { name });
      newName = "";
      await loadList();
      await show(a.id);
    });
  }

  function rename(e: SubmitEvent) {
    e.preventDefault();
    const name = renaming ?? "";
    void run(async () => { await patch(base(), { name }); renaming = null; await reload(); });
  }

  function remove() {
    if (!open || !confirm(t("web.albums.confirmDelete", { name: open.name }))) return;
    void run(async () => { await del(base()); open = null; await loadList(); }, t("web.albums.deleted"));
  }

  function addMember(e: SubmitEvent) {
    e.preventDefault();
    const m = { ...member };
    void run(async () => { await put(`${base()}/members`, m); member.username = ""; await reload(); }, t("web.albums.memberAdded", { name: m.username }));
  }

  const setRole = (username: string, role: string) => run(async () => { await put(`${base()}/members`, { username, role }); await reload(); });

  function revoke(id: string, name: string) {
    if (!confirm(t("web.albums.confirmRevoke", { name }))) return;
    void run(async () => { await del(`${base()}/members/${encodeURIComponent(id)}`); await reload(); });
  }

  function leave() {
    if (!open || !confirm(t("web.albums.confirmLeave", { name: open.name }))) return;
    void run(async () => { await del(`${base()}/members/${encodeURIComponent(me.id)}`); open = null; await loadList(); });
  }

  function takeOut(it: AlbumItem) {
    void run(async () => { await del(`${base()}/items/${encodeURIComponent(it.id)}`); viewing = null; await reload(); }, t("web.albums.itemRemoved"));
  }

  /** Checks the session (refreshing it if needed), then lets the browser download. */
  function download(it: AlbumItem) {
    void run(async () => { await get(base()); location.assign(albumItemUrl(open!.id, it.id, "download")); });
  }

  async function broken(e: Event, key: string, retry: string) {
    const img = e.currentTarget as HTMLImageElement;
    if (!retried.has(key) && (await refreshSession())) { retried.add(key); img.src = retry + "&r=1"; return; }
    failed[key] = true;
  }

  function step(d: number) {
    if (viewing == null) return;
    let n = viewing + d;
    while (n >= 0 && n < photos.length && photos[n].kind === "video") n += d;
    if (n >= 0 && n < photos.length) viewing = n;
  }

  function keys(e: KeyboardEvent) {
    if (viewing == null) return;
    if (e.key === "Escape") viewing = null;
    else if (e.key === "ArrowRight") step(1);
    else if (e.key === "ArrowLeft") step(-1);
  }

  const canTakeOut = (it: AlbumItem) => isOwner || it.addedBy.id === me.id;

  onMount(() => { void loadList(); });
</script>

<svelte:window onkeydown={keys} />

<div class="row head">
  <h1>{t("web.nav.albums")}</h1>
  {#if open}<button onclick={() => { open = null; notice = ""; void loadList(); }}>{t("web.albums.all")}</button>{/if}
</div>
{#if error}<p class="alert bad" role="alert">{error}</p>{/if}
{#if notice}<p class="alert ok" role="status">{notice}</p>{/if}

{#if !open}
  <p class="muted">{t("web.albums.hint")}</p>
  {#if me.role !== "guest"}
    <form class="row create" onsubmit={create}>
      <label><span class="sr">{t("web.albums.name")}</span><input bind:value={newName} placeholder={t("web.albums.name")} maxlength="100" required /></label>
      <button class="primary" disabled={busy || !newName.trim()}>{t("web.albums.create")}</button>
    </form>
  {/if}
  {#if albums && albums.length === 0}<p class="muted empty">{t("web.albums.empty")}</p>{/if}
  <ul class="cards">
    {#each albums ?? [] as a (a.id)}
      <li>
        <button class="card album" onclick={() => show(a.id)}>
          <span class="cover">
            {#if a.cover && !failed["c" + a.id]}
              <img src={albumItemUrl(a.id, a.cover, "thumbnail")} alt="" loading="lazy" onerror={(e) => broken(e, "c" + a.id, albumItemUrl(a.id, a.cover!, "thumbnail"))} />
            {:else}<span aria-hidden="true">▦</span>{/if}
          </span>
          <strong>{a.name}</strong>
          <span class="muted">{t("web.albums.count", { n: a.itemCount })} · {a.role === "owner" ? t("web.albums.mine") : t("web.albums.sharedBy", { name: a.owner.displayName })}</span>
        </button>
      </li>
    {/each}
  </ul>
{:else}
  <section class="card">
    <div class="row title">
      {#if renaming !== null}
        <form class="row" onsubmit={rename}>
          <input bind:value={renaming} maxlength="100" required aria-label={t("web.albums.name")} />
          <button class="small primary" disabled={busy}>{t("common.ok")}</button>
          <button class="small" type="button" onclick={() => (renaming = null)}>{t("common.cancel")}</button>
        </form>
      {:else}
        <h2>{open.name}</h2>
        <span class="badge">{t("web.albums.role." + open.role)}</span>
      {/if}
      <span class="spacer"></span>
      {#if isOwner && renaming === null}
        <button class="small" onclick={() => (renaming = open!.name)}>{t("web.files.rename")}</button>
        <button class="small danger" onclick={remove}>{t("web.albums.delete")}</button>
      {:else if !isOwner}
        <button class="small" onclick={leave}>{t("web.albums.leave")}</button>
      {/if}
    </div>
    <p class="muted">
      {isOwner ? t("web.albums.ownerHint") : t("web.albums.sharedBy", { name: open.owner.displayName })}
      {#if open.role === "contributor"} {t("web.albums.contributorHint")}{/if}
    </p>

    <h3>{t("web.albums.members")}</h3>
    {#if open.members.length === 0}
      <p class="muted">{t("web.albums.private")}</p>
    {:else}
      <ul class="members">
        {#each open.members as m (m.id)}
          <li class="row">
            <span>{m.displayName} <span class="muted">({m.username})</span></span>
            <span class="spacer"></span>
            {#if isOwner}
              <select value={m.role} onchange={(e) => setRole(m.username, e.currentTarget.value)} aria-label={t("web.albums.roleOf", { name: m.displayName })} disabled={busy}>
                <option value="viewer">{t("web.albums.role.viewer")}</option>
                <option value="contributor">{t("web.albums.role.contributor")}</option>
              </select>
              <button class="small danger" onclick={() => revoke(m.id, m.displayName)} disabled={busy}>{t("web.albums.revoke")}</button>
            {:else}
              <span class="muted">{t("web.albums.role." + m.role)}</span>
            {/if}
          </li>
        {/each}
      </ul>
    {/if}
    {#if isOwner}
      <form class="row addm" onsubmit={addMember}>
        <label><span class="sr">{t("web.albums.username")}</span><input bind:value={member.username} placeholder={t("web.albums.username")} autocomplete="off" required /></label>
        <label><span class="sr">{t("web.albums.roleLabel")}</span>
          <select bind:value={member.role}>
            <option value="viewer">{t("web.albums.role.viewer")}</option>
            <option value="contributor">{t("web.albums.role.contributor")}</option>
          </select>
        </label>
        <button class="small primary" disabled={busy || !member.username.trim()}>{t("web.albums.share")}</button>
      </form>
    {/if}

    <h3>{t("web.albums.photos")}</h3>
    {#if photos.length === 0}<p class="muted">{t("web.albums.noPhotos")}</p>{/if}
    <ul class="grid">
      {#each photos as it, i (it.id)}
        <li>
          <button class="tile" onclick={() => (it.kind === "video" ? download(it) : (viewing = i))} title={it.name + " · " + t("web.albums.addedBy", { name: it.addedBy.displayName })}>
            {#if it.kind === "video"}
              <span class="ph"><span class="play" aria-hidden="true">▶</span><span class="ext">{t("web.gallery.video")}</span></span>
            {:else if failed[it.id]}
              <span class="ph"><span class="ext">{it.name}</span></span>
            {:else}
              <img src={albumItemUrl(open.id, it.id, "thumbnail")} alt={it.name} loading="lazy" decoding="async" onerror={(e) => broken(e, it.id, albumItemUrl(open!.id, it.id, "thumbnail"))} />
            {/if}
          </button>
        </li>
      {/each}
    </ul>
  </section>
{/if}

{#if open && current}
  <div class="viewer" role="dialog" aria-modal="true" aria-label={current.name}>
    <div class="vbar">
      <span class="vname">{current.name}</span>
      <span class="muted">{t("web.albums.addedBy", { name: current.addedBy.displayName })} · {dateTime(current.addedAt)}</span>
      <span class="spacer"></span>
      <button class="small" onclick={() => current && download(current)}>{t("web.files.download")}</button>
      {#if canTakeOut(current)}<button class="small" onclick={() => current && takeOut(current)}>{t("web.albums.takeOut")}</button>{/if}
      <button class="small" onclick={() => (viewing = null)} aria-label={t("common.close")}>✕</button>
    </div>
    <div class="stage">
      <button class="nav" onclick={() => step(-1)} aria-label={t("web.gallery.prev")} disabled={viewing === 0}>‹</button>
      {#key current.id}
        {#if failed[current.id + "@1024"]}
          <p class="muted">{t("errors.album.item_not_found")}</p>
        {:else}
          <img src={albumItemUrl(open.id, current.id, "thumbnail", 1024)} alt={current.name} onerror={() => current && (failed[current.id + "@1024"] = true)} />
        {/if}
      {/key}
      <button class="nav" onclick={() => step(1)} aria-label={t("web.gallery.next")} disabled={viewing === photos.length - 1}>›</button>
    </div>
  </div>
{/if}

<style>
  .head { justify-content: space-between; }
  .create, .addm { gap: var(--kb-space-2); margin: var(--kb-space-3) 0; flex-wrap: wrap; }
  .empty { padding: var(--kb-space-5) 0; }
  .cards { list-style: none; margin: var(--kb-space-3) 0 0; padding: 0; display: grid; grid-template-columns: repeat(auto-fill, minmax(200px, 1fr)); gap: var(--kb-space-3); }
  .album { width: 100%; display: flex; flex-direction: column; align-items: stretch; gap: var(--kb-space-1); text-align: left; padding: var(--kb-space-3); }
  .album .muted { font-size: 0.85rem; font-weight: 400; }
  .cover { aspect-ratio: 4 / 3; border-radius: var(--kb-radius-md); overflow: hidden; background: var(--kb-steel-deep); display: grid; place-items: center; font-size: 2rem; color: var(--kb-text-muted); margin-bottom: var(--kb-space-2); }
  .cover img { width: 100%; height: 100%; object-fit: cover; }
  .title { gap: var(--kb-space-2); flex-wrap: wrap; }
  .title h2 { margin: 0; }
  .members { list-style: none; padding: 0; margin: 0; }
  .members li { gap: var(--kb-space-2); padding: var(--kb-space-2) 0; border-bottom: 1px solid var(--kb-border); flex-wrap: wrap; }
  .members select, .addm select { min-height: 32px; padding: 2px var(--kb-space-2); }
  .grid { list-style: none; margin: 0; padding: 0; display: grid; grid-template-columns: repeat(auto-fill, minmax(132px, 1fr)); gap: var(--kb-space-2); }
  .tile { display: block; width: 100%; aspect-ratio: 1; padding: 0; border: 1px solid var(--kb-border); border-radius: var(--kb-radius-md); overflow: hidden; background: var(--kb-steel-deep); min-height: 0; }
  .tile:hover:not(:disabled) { border-color: var(--kb-primary); background: var(--kb-steel-deep); }
  .tile img { width: 100%; height: 100%; object-fit: cover; display: block; }
  .ph { display: flex; flex-direction: column; align-items: center; justify-content: center; height: 100%; gap: var(--kb-space-1); color: var(--kb-text-muted); padding: var(--kb-space-1); overflow-wrap: anywhere; }
  .play { font-size: 1.8rem; color: var(--kb-primary); }
  .ext { font-size: 0.8rem; }
  .viewer { position: fixed; inset: 0; z-index: 50; background: rgba(8, 9, 11, 0.94); display: flex; flex-direction: column; color: #E6E8EB; }
  .vbar { display: flex; align-items: center; gap: var(--kb-space-3); padding: var(--kb-space-2) var(--kb-space-4); flex-wrap: wrap; }
  .vbar .muted { color: #9AA3AF; font-size: 0.85rem; }
  .vbar button { color: #E6E8EB; border-color: #3D4552; }
  .vname { font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; max-width: 40vw; }
  .stage { flex: 1; display: flex; align-items: center; justify-content: center; gap: var(--kb-space-2); min-height: 0; padding: 0 var(--kb-space-2) var(--kb-space-3); }
  .stage img { max-width: calc(100% - 120px); max-height: 100%; object-fit: contain; }
  .nav { font-size: 2rem; width: 48px; height: 64px; color: #E6E8EB; border-color: #3D4552; background: transparent; }
  .sr { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); }
  @media (max-width: 760px) {
    .grid { grid-template-columns: repeat(auto-fill, minmax(96px, 1fr)); }
    .stage img { max-width: calc(100% - 88px); }
    .nav { width: 36px; }
  }
</style>
