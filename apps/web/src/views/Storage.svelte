<script lang="ts">
  import { onMount } from "svelte";
  import { del, get, post, storageKinds, type StorageArea, type StorageKind } from "../lib/api";
  import { t, tError } from "../lib/i18n.svelte";
  import { bytes, dateTime } from "../lib/format";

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

  async function load() {
    try {
      areas = (await get<{ items: StorageArea[] }>("/admin/storage/areas")).items;
      loaded = true;
    } catch (e) { error = tError(e); }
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

  onMount(load);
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
          <th>{t("web.storage.path")}</th><th>{t("web.storage.free")}</th><th>{t("web.storage.lastSeen")}</th><th></th>
        </tr></thead>
        <tbody>
          {#each areas as a (a.id)}
            <tr>
              <td>{a.name}</td>
              <td><span class="badge {statusClass(a.status)}">{t("storage.status." + a.status)}</span></td>
              <td>{t("storage.kind." + a.kind)}</td>
              <td><code>{a.path}</code></td>
              <td>{a.capacity ? t("web.storage.freeOf", { free: bytes(a.capacity.freeBytes) ?? "", total: bytes(a.capacity.totalBytes) ?? "" }) : t("common.unavailable")}</td>
              <td>{dateTime(a.lastSeenAt) ?? t("common.unavailable")}</td>
              <td><div class="row">
                <button class="small" disabled={busy} onclick={() => { relocating = relocating === a.id ? null : a.id; newPath = a.path; }}>{t("web.storage.relocate")}</button>
                <button class="small danger" disabled={busy} onclick={() => remove(a)}>{t("web.storage.remove")}</button>
              </div></td>
            </tr>
            {#if relocating === a.id}
              <tr><td colspan="7">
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
</div>

<style>
  .grow { flex: 1; min-width: 240px; }
</style>
