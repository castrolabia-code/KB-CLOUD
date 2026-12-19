<script lang="ts">
  // A file's version history (ADR-0030): download, restore (the current content is
  // kept as a version or trashed, never lost) and, for admins, delete.
  import { onMount } from "svelte";
  import { del, get, post, type FileEntry } from "../lib/api";
  import { t, tError } from "../lib/i18n.svelte";
  import { bytes, dateTime } from "../lib/format";

  interface Version { id: string; size: number; modified: string; createdAt: string; createdBy?: string }
  interface VersionList { items: Version[]; policy: { path: string } | null }
  let { area, entry, admin, canWrite, onChanged, onClose }: {
    area: string; entry: FileEntry; admin: boolean; canWrite: boolean; onChanged: () => void; onClose: () => void;
  } = $props();

  let list = $state<VersionList | null>(null);
  let error = $state("");
  let notice = $state("");
  let busy = $state(false);

  async function load() {
    try { list = await get<VersionList>(`/files/versions?area=${encodeURIComponent(area)}&path=${encodeURIComponent(entry.path)}`); }
    catch (e) { error = tError(e); }
  }

  async function download(v: Version) {
    try {
      await get(`/files/versions?area=${encodeURIComponent(area)}&path=${encodeURIComponent(entry.path)}`); // refreshes the session if needed
      location.assign(`/api/v1/files/versions/${encodeURIComponent(v.id)}/download`);
    } catch (e) { error = tError(e); }
  }

  async function act(f: () => Promise<unknown>, ok: string) {
    busy = true; error = ""; notice = "";
    try { await f(); notice = ok; await load(); onChanged(); }
    catch (e) { error = tError(e); }
    finally { busy = false; }
  }

  function restore(v: Version) {
    if (confirm(t("web.versions.confirmRestore"))) void act(() => post(`/files/versions/${encodeURIComponent(v.id)}/restore`), t("web.versions.restored"));
  }
  function remove(v: Version) {
    if (confirm(t("web.versions.confirmDelete"))) void act(() => del(`/files/versions/${encodeURIComponent(v.id)}`), t("web.versions.deleted"));
  }
  function key(e: KeyboardEvent) { if (e.key === "Escape") onClose(); }
  onMount(load);
</script>

<svelte:window onkeydown={key} />

<div class="backdrop" role="presentation" onclick={(e) => e.target === e.currentTarget && onClose()}>
  <div class="card dialog" role="dialog" aria-modal="true" aria-label={t("web.versions.title", { name: entry.name })}>
    <div class="row">
      <h2>{t("web.versions.title", { name: entry.name })}</h2>
      <span class="spacer"></span>
      <button class="small" onclick={onClose}>{t("web.versions.close")}</button>
    </div>
    <p class="alert info">{t("web.versions.warning")}</p>
    {#if error}<p class="alert bad" role="alert">{error}</p>{/if}
    {#if notice}<p class="alert ok" role="status">{notice}</p>{/if}
    {#if list}
      <p class="muted">{list.policy ? t("web.versions.policy") : t("web.versions.noPolicy")}</p>
      {#if list.items.length === 0}
        <p class="muted">{t("web.versions.none")}</p>
      {:else}
        <div class="table-wrap"><table>
          <thead><tr><th>{t("web.versions.replacedAt")}</th><th>{t("web.versions.modified")}</th><th class="num">{t("web.versions.size")}</th><th></th></tr></thead>
          <tbody>
            {#each list.items as v (v.id)}
              <tr>
                <td>{dateTime(v.createdAt)}</td>
                <td>{dateTime(v.modified)}</td>
                <td class="num">{bytes(v.size)}</td>
                <td><div class="row end">
                  <button class="small" onclick={() => download(v)}>{t("web.versions.download")}</button>
                  {#if canWrite}<button class="small" disabled={busy} onclick={() => restore(v)}>{t("web.versions.restore")}</button>{/if}
                  {#if admin}<button class="small danger" disabled={busy} onclick={() => remove(v)}>{t("web.versions.delete")}</button>{/if}
                </div></td>
              </tr>
            {/each}
          </tbody>
        </table></div>
      {/if}
    {:else if !error}
      <p class="muted" role="status">{t("common.loading")}</p>
    {/if}
  </div>
</div>

<style>
  .backdrop { position: fixed; inset: 0; z-index: 40; background: rgba(8, 9, 11, 0.55); display: flex; align-items: flex-start; justify-content: center; padding: 5vh 1rem; overflow: auto; }
  .dialog { width: min(760px, 100%); }
  .spacer { flex: 1; }
</style>
