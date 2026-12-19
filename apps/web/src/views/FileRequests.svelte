<script lang="ts">
  // File request links ("buzón", ADR-0031): ask someone without an account to send
  // files into the current folder. The link is shown once; only its hash is kept.
  import { onMount } from "svelte";
  import { del, get, post } from "../lib/api";
  import { t, tError } from "../lib/i18n.svelte";
  import { bytes, dateTime } from "../lib/format";

  interface FileRequest {
    id: string; areaId: string; path: string; title: string; expiresAt: string; maxBytes: number; maxFiles: number;
    usedBytes: number; usedFiles: number; revokedAt: string | null; lastUsedAt: string | null; createdAt: string; active: boolean;
  }
  let { area, path, folderName, onClose }: { area: string; path: string; folderName: string; onClose: () => void } = $props();

  let items = $state<FileRequest[] | null>(null);
  let error = $state("");
  let busy = $state(false);
  let title = $state("");
  let days = $state(7);
  let maxGiB = $state(5);
  let maxFiles = $state(100);
  let link = $state("");
  let copied = $state(false);

  async function load() {
    try { items = (await get<{ items: FileRequest[] }>("/files/requests")).items; }
    catch (e) { error = tError(e); }
  }

  async function create(e: SubmitEvent) {
    e.preventDefault();
    busy = true; error = ""; link = ""; copied = false;
    try {
      const r = await post<{ token: string }>("/files/requests", {
        areaId: area, path, title: title.trim(), validHours: Math.round(days * 24),
        maxBytes: Math.round(maxGiB * 1024 ** 3), maxFiles,
      });
      link = `${location.origin}/#/drop/${r.token}`;
      title = "";
      await load();
    } catch (e) { error = tError(e); }
    finally { busy = false; }
  }

  async function copy() {
    try { await navigator.clipboard.writeText(link); copied = true; } catch { copied = false; }
  }

  async function revoke(r: FileRequest) {
    if (!confirm(t("web.drops.confirmRevoke", { title: r.title }))) return;
    busy = true; error = "";
    try { await del(`/files/requests/${encodeURIComponent(r.id)}`); await load(); }
    catch (e) { error = tError(e); }
    finally { busy = false; }
  }

  function stateOf(r: FileRequest) {
    if (r.revokedAt) return t("web.drops.revoked");
    if (r.active) return t("web.drops.active");
    return new Date(r.expiresAt) <= new Date() ? t("web.drops.expired") : t("web.drops.full");
  }
  function key(e: KeyboardEvent) { if (e.key === "Escape") onClose(); }
  onMount(load);
</script>

<svelte:window onkeydown={key} />

<div class="backdrop" role="presentation" onclick={(e) => e.target === e.currentTarget && onClose()}>
  <div class="card dialog" role="dialog" aria-modal="true" aria-label={t("web.drops.title")}>
    <div class="row">
      <h2>{t("web.drops.title")}</h2>
      <span class="spacer"></span>
      <button class="small" onclick={onClose}>{t("web.versions.close")}</button>
    </div>
    <p class="muted">{t("web.drops.intro")}</p>
    <p class="alert info">{t("web.drops.reach")}</p>
    {#if error}<p class="alert bad" role="alert">{error}</p>{/if}

    <form class="grid" onsubmit={create}>
      <p class="full">{t("web.drops.into", { folder: folderName })}</p>
      <label class="full">{t("web.drops.name")}<input required maxlength="120" bind:value={title} placeholder={t("web.drops.namePlaceholder")} /></label>
      <label>{t("web.drops.days")}<input type="number" min="1" max="30" required bind:value={days} /></label>
      <label>{t("web.drops.maxGiB")}<input type="number" min="0.01" max="100" step="0.01" required bind:value={maxGiB} /></label>
      <label>{t("web.drops.maxFiles")}<input type="number" min="1" max="10000" required bind:value={maxFiles} /></label>
      <div class="full row end"><button class="primary" disabled={busy}>{t("web.drops.create")}</button></div>
    </form>

    {#if link}
      <div class="alert ok" role="status">
        <p>{t("web.drops.created")}</p>
        <div class="row"><input class="grow" readonly value={link} aria-label={t("web.drops.link")} onfocus={(e) => e.currentTarget.select()} />
          <button class="small primary" onclick={copy}>{copied ? t("web.drops.copied") : t("web.drops.copy")}</button></div>
        <p class="muted">{t("web.drops.once")}</p>
      </div>
    {/if}

    <h3>{t("web.drops.mine")}</h3>
    {#if items && items.length === 0}
      <p class="muted">{t("web.drops.none")}</p>
    {:else if items}
      <div class="table-wrap"><table>
        <thead><tr><th>{t("web.drops.name")}</th><th>{t("web.drops.folder")}</th><th>{t("web.drops.state")}</th><th>{t("web.drops.received")}</th><th>{t("web.drops.expires")}</th><th></th></tr></thead>
        <tbody>
          {#each items as r (r.id)}
            <tr>
              <td>{r.title}</td>
              <td class="muted">/{r.path}</td>
              <td>{stateOf(r)}</td>
              <td>{t("web.drops.usage", { files: r.usedFiles, maxFiles: r.maxFiles, used: bytes(r.usedBytes) ?? "", max: bytes(r.maxBytes) ?? "" })}</td>
              <td>{dateTime(r.expiresAt)}</td>
              <td>{#if !r.revokedAt}<button class="small danger" disabled={busy} onclick={() => revoke(r)}>{t("web.drops.revoke")}</button>{/if}</td>
            </tr>
          {/each}
        </tbody>
      </table></div>
    {:else if !error}
      <p class="muted" role="status">{t("common.loading")}</p>
    {/if}
  </div>
</div>

<style>
  .backdrop { position: fixed; inset: 0; z-index: 40; background: rgba(8, 9, 11, 0.55); display: flex; align-items: flex-start; justify-content: center; padding: 5vh 1rem; overflow: auto; }
  .dialog { width: min(860px, 100%); }
  .spacer { flex: 1; }
  .grid { display: grid; grid-template-columns: repeat(3, 1fr); gap: var(--kb-space-3); margin-bottom: var(--kb-space-4); }
  .full { grid-column: 1 / -1; margin: 0; }
  .grow { flex: 1; }
  @media (max-width: 600px) { .grid { grid-template-columns: 1fr; } }
</style>
