<script lang="ts">
  import VersionPolicies from "./VersionPolicies.svelte";
  import FileBrowserImport from "./FileBrowserImport.svelte";
  import { onMount } from "svelte";
  import { del, get, patch, post, put, storageKinds, type AreaUsage, type FileAccess, type FileGrant, type StorageArea, type StorageKind, type StorageUsage, type User } from "../lib/api";
  import { t, tError } from "../lib/i18n.svelte";
  import { bytes, bytesToGb, dateTime, gbToBytes } from "../lib/format";

  let areas = $state<StorageArea[]>([]);
  let loaded = $state(false);
  let error = $state("");
  let notice = $state("");
  let busy = $state(false);

  let name = $state("");
  let path = $state("");
  let kind = $state<StorageKind>("folder");
  let relocating = $state<string | null>(null);
  let newPath = $state("");

  // Folder grants (ADR-0014): who may read or write which folder of an area.
  let granting = $state<string | null>(null);
  let grants = $state<FileGrant[]>([]);
  let users = $state<User[]>([]);
  let gUser = $state("");
  let gPath = $state("");
  let gAccess = $state<FileAccess>("read");
  let gUserObj = $derived(users.find((u) => u.id === gUser));
  const userName = (id: string) => users.find((u) => u.id === id)?.displayName ?? id;

  async function openGrants(a: StorageArea) {
    if (granting === a.id) { granting = null; return; }
    error = "";
    try {
      if (users.length === 0) users = (await get<{ items: User[] }>("/admin/users")).items.filter((u) => u.role !== "admin");
      grants = (await get<{ items: FileGrant[] }>(`/admin/files/grants?area=${encodeURIComponent(a.id)}`)).items;
      granting = a.id; gUser = users[0]?.id ?? ""; gPath = ""; gAccess = "read";
    } catch (e) { error = tError(e); }
  }

  async function reloadGrants(id: string) {
    grants = (await get<{ items: FileGrant[] }>(`/admin/files/grants?area=${encodeURIComponent(id)}`)).items;
  }

  async function addGrant(e: SubmitEvent, a: StorageArea) {
    e.preventDefault();
    const access = gUserObj?.role === "guest" ? "read" : gAccess;
    if (await run(() => put("/admin/files/grants", { areaId: a.id, userId: gUser, path: gPath.trim(), access }), t("web.grants.saved"))) {
      gPath = "";
      await reloadGrants(a.id);
    }
  }

  async function removeGrant(g: FileGrant) {
    const q = `area=${encodeURIComponent(g.areaId)}&user=${encodeURIComponent(g.userId)}&path=${encodeURIComponent(g.path)}`;
    if (await run(() => del(`/admin/files/grants?${q}`), t("web.grants.removed"))) await reloadGrants(g.areaId);
  }

  // Space accounting (ADR-0015).
  let usage = $state<Record<string, AreaUsage>>({});
  let quotaFor = $state<string | null>(null);
  let quotaGb = $state("");
  let poll: ReturnType<typeof setTimeout> | undefined;

  async function load() {
    try {
      areas = (await get<{ items: StorageArea[] }>("/admin/storage/areas")).items;
      loaded = true;
      await loadUsage();
    } catch (e) { error = tError(e); }
  }

  async function loadUsage() {
    const u = await get<StorageUsage>("/admin/storage/usage");
    usage = Object.fromEntries(u.items.map((x) => [x.areaId, x]));
    clearTimeout(poll);
    if (u.items.some((x) => x.scanning)) poll = setTimeout(() => loadUsage().catch(() => {}), 2000);
  }

  async function scan(a: StorageArea) {
    if (await run(() => post(`/admin/storage/areas/${a.id}/scan`), t("web.quota.scanStarted"))) setTimeout(() => loadUsage().catch(() => {}), 500);
  }

  async function saveQuota(e: SubmitEvent, a: StorageArea) {
    e.preventDefault();
    const q = gbToBytes(quotaGb);
    if (q === undefined) { error = t("web.quota.invalid"); return; }
    if (await run(() => patch(`/admin/storage/areas/${a.id}`, { quotaBytes: q }), t("web.quota.saved"))) quotaFor = null;
  }

  async function run(f: () => Promise<unknown>, ok?: string) {
    busy = true; error = ""; notice = "";
    try { await f(); if (ok) notice = ok; await load(); return true; }
    catch (e) { error = tError(e); return false; }
    finally { busy = false; }
  }

  async function add(e: SubmitEvent) {
    e.preventDefault();
    if (await run(() => post("/admin/storage/areas", { name: name.trim(), path: path.trim(), kind }), t("web.storage.added"))) {
      name = ""; path = "";
    }
  }

  async function relocate(e: SubmitEvent, a: StorageArea) {
    e.preventDefault();
    if (await run(() => post(`/admin/storage/areas/${a.id}/relocate`, { path: newPath.trim() }), t("web.storage.relocated"))) {
      relocating = null; newPath = "";
    }
  }

  function remove(a: StorageArea) {
    if (confirm(t("web.storage.confirmRemove", { name: a.name }))) {
      run(() => del(`/admin/storage/areas/${a.id}`), t("web.storage.removed"));
    }
  }

  const statusClass = (s: string) => (s === "available" ? "ok" : s === "disabled" ? "info" : "bad");

  onMount(() => { load(); return () => clearTimeout(poll); });
</script>

<div class="row"><h1>{t("web.nav.storage")}</h1><span class="spacer"></span>
  <button disabled={busy} onclick={() => run(() => post("/admin/storage/check"), t("web.storage.checked"))}>{t("web.storage.checkNow")}</button>
</div>
{#if error}<p class="alert bad" role="alert">{error}</p>{/if}
{#if notice}<p class="alert ok" role="status">{notice}</p>{/if}

<div class="stack">
  <section class="card">
    {#if loaded && areas.length === 0}
      <p class="muted">{t("web.storage.empty")}</p>
    {:else}
      <div class="table-wrap"><table>
        <thead><tr>
          <th>{t("web.storage.name")}</th><th>{t("web.storage.status")}</th><th>{t("web.storage.kind")}</th>
          <th>{t("web.storage.path")}</th><th>{t("web.quota.used")}</th><th>{t("web.storage.free")}</th><th>{t("web.storage.lastSeen")}</th><th></th>
        </tr></thead>
        <tbody>
          {#each areas as a (a.id)}
            <tr>
              <td>{a.name}</td>
              <td><span class="badge {statusClass(a.status)}">{t("storage.status." + a.status)}</span></td>
              <td>{t("storage.kind." + a.kind)}</td>
              <td><code>{a.path}</code></td>
              <td class="usage">
                {#if usage[a.id]?.scanning}<span class="muted">{t("web.quota.scanning")}</span>
                {:else if usage[a.id]?.usedBytes != null}
                  {a.quotaBytes != null ? t("web.quota.ofQuota", { used: bytes(usage[a.id].usedBytes) ?? "", quota: bytes(a.quotaBytes) ?? "" }) : bytes(usage[a.id].usedBytes)}
                  {#if a.quotaBytes}<meter min="0" max={a.quotaBytes} value={usage[a.id].usedBytes} high={a.quotaBytes * 0.9}></meter>{/if}
                  <br /><span class="muted small">{t("web.quota.measured", { when: dateTime(usage[a.id].scannedAt) ?? "" })}</span>
                {:else}<span class="muted">{t("web.quota.notMeasured")}</span>{/if}
              </td>
              <td>{a.capacity ? t("web.storage.freeOf", { free: bytes(a.capacity.freeBytes) ?? "", total: bytes(a.capacity.totalBytes) ?? "" }) : t("common.unavailable")}</td>
              <td>{dateTime(a.lastSeenAt) ?? t("common.unavailable")}</td>
              <td><div class="row">
                <button class="small" disabled={busy} aria-expanded={granting === a.id} onclick={() => openGrants(a)}>{t("web.grants.title")}</button>
                <button class="small" disabled={busy} onclick={() => { quotaFor = quotaFor === a.id ? null : a.id; quotaGb = bytesToGb(a.quotaBytes); }}>{t("web.quota.title")}</button>
                <button class="small" disabled={busy || usage[a.id]?.scanning || a.status !== "available"} onclick={() => scan(a)}>{t("web.quota.scan")}</button>
                <button class="small" disabled={busy} onclick={() => { relocating = relocating === a.id ? null : a.id; newPath = a.path; }}>{t("web.storage.relocate")}</button>
                <button class="small danger" disabled={busy} onclick={() => remove(a)}>{t("web.storage.remove")}</button>
              </div></td>
            </tr>
            {#if quotaFor === a.id}
              <tr><td colspan="8">
                <form class="inline" onsubmit={(e) => saveQuota(e, a)}>
                  <label>{t("web.quota.limitGb")}<input bind:value={quotaGb} inputmode="decimal" placeholder={t("web.quota.noLimit")} maxlength="12" /></label>
                  <button class="primary" disabled={busy}>{t("web.quota.save")}</button>
                  <button type="button" onclick={() => (quotaFor = null)}>{t("common.cancel")}</button>
                </form>
                <p class="muted">{t("web.quota.areaHint")}</p>
              </td></tr>
            {/if}
            {#if granting === a.id}
              <tr><td colspan="8" class="grants">
                <h3>{t("web.grants.title")} · {a.name}</h3>
                <p class="muted">{t("web.grants.hint")}</p>
                {#if grants.length === 0}
                  <p class="muted">{t("web.grants.none")}</p>
                {:else}
                  <table>
                    <thead><tr><th>{t("web.grants.user")}</th><th>{t("web.grants.folder")}</th><th>{t("web.grants.access")}</th><th></th></tr></thead>
                    <tbody>
                      {#each grants as g (g.userId + "/" + g.path)}
                        <tr>
                          <td>{userName(g.userId)}</td>
                          <td><code>/{g.path}</code>{#if !g.path} <span class="muted">{t("web.grants.wholeArea")}</span>{/if}</td>
                          <td>{t("web.grants.level." + g.access)}</td>
                          <td><button class="small danger" disabled={busy} onclick={() => removeGrant(g)}>{t("web.grants.remove")}</button></td>
                        </tr>
                      {/each}
                    </tbody>
                  </table>
                {/if}
                {#if users.length === 0}
                  <p class="muted">{t("web.grants.noUsers")}</p>
                {:else}
                  <form class="inline" onsubmit={(e) => addGrant(e, a)}>
                    <label>{t("web.grants.user")}
                      <select bind:value={gUser}>{#each users as u (u.id)}<option value={u.id}>{u.displayName} ({t("roles." + u.role)})</option>{/each}</select>
                    </label>
                    <label class="grow">{t("web.grants.folder")}<input bind:value={gPath} maxlength="1024" placeholder={t("web.grants.folderPlaceholder")} /></label>
                    <label>{t("web.grants.access")}
                      <select bind:value={gAccess} disabled={gUserObj?.role === "guest"}>
                        <option value="read">{t("web.grants.level.read")}</option>
                        {#if gUserObj?.role !== "guest"}<option value="write">{t("web.grants.level.write")}</option>{/if}
                      </select>
                    </label>
                    <button class="primary" disabled={busy || !gUser}>{t("web.grants.add")}</button>
                  </form>
                {/if}
              </td></tr>
            {/if}
            {#if relocating === a.id}
              <tr><td colspan="8">
                <form class="inline" onsubmit={(e) => relocate(e, a)}>
                  <label class="grow">{t("web.storage.newPath")}<input bind:value={newPath} required maxlength="1024" /></label>
                  <button class="primary" disabled={busy}>{t("web.storage.relocate")}</button>
                  <button type="button" onclick={() => (relocating = null)}>{t("common.cancel")}</button>
                </form>
                <p class="muted">{t("web.storage.relocateHint")}</p>
              </td></tr>
            {/if}
          {/each}
        </tbody>
      </table></div>
    {/if}
  </section>

  <section class="card">
    <h2>{t("web.storage.addTitle")}</h2>
    <form class="inline" onsubmit={add}>
      <label>{t("web.storage.name")}<input bind:value={name} required maxlength="64" /></label>
      <label class="grow">{t("web.storage.path")}<input bind:value={path} required maxlength="1024" placeholder="D:\Nube" /></label>
      <label>{t("web.storage.kind")}
        <select bind:value={kind}>{#each storageKinds as k (k)}<option value={k}>{t("storage.kind." + k)}</option>{/each}</select>
      </label>
      <button class="primary" disabled={busy}>{t("web.storage.add")}</button>
    </form>
    <p class="muted">{t("web.storage.addHint")}</p>
  </section>

  {#if loaded}<FileBrowserImport {areas} onchange={() => void load()} />{/if}
  {#if loaded}<VersionPolicies {areas} />{/if}
</div>

<style>
  .grow { flex: 1; min-width: 240px; }
  .usage { min-width: 150px; }
  .usage meter { margin-top: var(--kb-space-1); }
  .small { font-size: 0.8rem; }
  .grants { background: var(--kb-bg); padding: var(--kb-space-4); }
  .grants table { margin-bottom: var(--kb-space-3); }
</style>
