<script lang="ts">
  // Admin: folders that keep previous contents as versions (ADR-0030).
  import { onMount } from "svelte";
  import { del, get, put, type StorageArea } from "../lib/api";
  import { t, tError } from "../lib/i18n.svelte";
  import { bytes } from "../lib/format";

  interface Policy { areaId: string; path: string; keepDays: number; maxVersions: number; maxBytes: number }
  let { areas }: { areas: StorageArea[] } = $props();
  const GB = 1024 ** 3;

  let items = $state<Policy[]>([]);
  let area = $state("");
  let folder = $state("");
  let keepDays = $state(30);
  let maxVersions = $state(10);
  let maxGB = $state(0);
  let busy = $state(false);
  let error = $state("");
  let notice = $state("");

  const areaName = (id: string) => areas.find((a) => a.id === id)?.name ?? id;

  async function load() {
    try { items = (await get<{ items: Policy[] }>("/admin/files/version-policies")).items; }
    catch (e) { error = tError(e); }
  }

  async function save(e: SubmitEvent) {
    e.preventDefault();
    busy = true; error = ""; notice = "";
    try {
      await put("/admin/files/version-policies", { areaId: area || areas[0]?.id, path: folder.trim(), keepDays: Number(keepDays), maxVersions: Number(maxVersions), maxBytes: Math.round(Number(maxGB) * GB) });
      notice = t("web.versionPolicies.saved");
      folder = "";
      await load();
    } catch (err) { error = tError(err); }
    finally { busy = false; }
  }

  function edit(p: Policy) {
    area = p.areaId; folder = p.path; keepDays = p.keepDays; maxVersions = p.maxVersions; maxGB = Math.round((p.maxBytes / GB) * 100) / 100;
  }

  async function remove(p: Policy) {
    if (!confirm(t("web.versionPolicies.confirmRemove", { folder: "/" + p.path }))) return;
    busy = true; error = ""; notice = "";
    try {
      await del(`/admin/files/version-policies?area=${encodeURIComponent(p.areaId)}&path=${encodeURIComponent(p.path)}`);
      notice = t("web.versionPolicies.removed");
      await load();
    } catch (err) { error = tError(err); }
    finally { busy = false; }
  }

  onMount(load);
</script>

<section class="card">
  <h2>{t("web.versionPolicies.title")}</h2>
  <p class="muted">{t("web.versionPolicies.hint")}</p>
  {#if error}<p class="alert bad" role="alert">{error}</p>{/if}
  {#if notice}<p class="alert ok" role="status">{notice}</p>{/if}
  {#if items.length === 0}
    <p class="muted">{t("web.versionPolicies.none")}</p>
  {:else}
    <div class="table-wrap"><table>
      <thead><tr><th>{t("web.versionPolicies.area")}</th><th>{t("web.versionPolicies.folder")}</th><th>{t("web.versionPolicies.keepDays")}</th><th>{t("web.versionPolicies.maxVersions")}</th><th>{t("web.versionPolicies.maxGB")}</th><th></th></tr></thead>
      <tbody>
        {#each items as p (p.areaId + "/" + p.path)}
          <tr>
            <td>{areaName(p.areaId)}</td>
            <td><code>/{p.path}</code></td>
            <td class="num">{p.keepDays || "∞"}</td>
            <td class="num">{p.maxVersions || "∞"}</td>
            <td class="num">{p.maxBytes ? bytes(p.maxBytes) : "∞"}</td>
            <td><div class="row end">
              <button class="small" disabled={busy} onclick={() => edit(p)}>{t("web.versionPolicies.edit")}</button>
              <button class="small danger" disabled={busy} onclick={() => remove(p)}>{t("web.versionPolicies.remove")}</button>
            </div></td>
          </tr>
        {/each}
      </tbody>
    </table></div>
  {/if}
  {#if areas.length > 0}
    <form class="inline" onsubmit={save}>
      <label>{t("web.versionPolicies.area")}
        <select bind:value={area}>{#each areas as a (a.id)}<option value={a.id}>{a.name}</option>{/each}</select>
      </label>
      <label class="grow">{t("web.versionPolicies.folder")}<input bind:value={folder} maxlength="1024" placeholder={t("web.grants.folderPlaceholder")} /></label>
      <label>{t("web.versionPolicies.keepDays")}<input class="n" type="number" min="0" max="36500" bind:value={keepDays} /></label>
      <label>{t("web.versionPolicies.maxVersions")}<input class="n" type="number" min="0" max="10000" bind:value={maxVersions} /></label>
      <label>{t("web.versionPolicies.maxGB")}<input class="n" type="number" min="0" step="any" bind:value={maxGB} /></label>
      <button class="primary" disabled={busy}>{t("web.versionPolicies.add")}</button>
    </form>
  {/if}
</section>

<style>
  .grow { flex: 1; min-width: 200px; }
  .n { width: 8em; }
</style>
