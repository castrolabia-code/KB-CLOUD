<script lang="ts">
  import { fileQuery, refreshSession, type FileEntry } from "../lib/api";
  import { t } from "../lib/i18n.svelte";
  import { MAX_TEXT, viewKind } from "../lib/viewer";
  import { viewUrl } from "../lib/player.svelte";
  import { bytes, dateTime } from "../lib/format";

  // Shows PDF, images and text inside the panel; anything else is downloaded (ADR-0025).
  let { area, entry, onDownload, onClose }: { area: string; entry: FileEntry; onDownload: () => void; onClose: () => void } = $props();

  let kind = $derived(viewKind(entry.name));
  let url = $derived(viewUrl(area, entry.path));
  let text = $state<string | null>(null);
  let failed = $state(false);
  let tooBig = $derived(kind === "text" && (entry.size ?? 0) > MAX_TEXT);

  async function fetchText(): Promise<string> {
    for (let i = 0; i < 2; i++) {
      const res = await fetch(`/api/v1/files/view?${fileQuery(area, entry.path)}`, { credentials: "same-origin" });
      if (res.ok) return res.text();
      if (res.status !== 401 || !(await refreshSession())) break;
    }
    throw new Error("view failed");
  }

  $effect(() => {
    text = null;
    failed = false;
    if (kind === "text" && !tooBig) fetchText().then((s) => (text = s)).catch(() => (failed = true));
  });

  function key(e: KeyboardEvent) { if (e.key === "Escape") onClose(); }
</script>

<svelte:window onkeydown={key} />

<div class="viewer" role="dialog" aria-modal="true" aria-label={entry.name}>
  <div class="bar">
    <strong>{entry.name}</strong>
    <span class="muted">{dateTime(entry.modified)} · {bytes(entry.size)}</span>
    <span class="spacer"></span>
    {#if kind === "pdf"}<a class="small button" href={url} target="_blank" rel="noopener">{t("web.viewer.newTab")}</a>{/if}
    <button class="small" onclick={onDownload}>{t("web.files.download")}</button>
    <button class="small" onclick={onClose} aria-label={t("common.close")}>✕</button>
  </div>
  <div class="body">
    {#if failed}
      <p class="msg">{t("web.viewer.failed")}</p>
    {:else if kind === "pdf"}
      <iframe src={url} title={entry.name}></iframe>
    {:else if kind === "image"}
      <img src={url} alt={entry.name} onerror={() => (failed = true)} />
    {:else if tooBig}
      <p class="msg">{t("web.viewer.tooBig")}</p>
    {:else if text === null}
      <p class="msg" role="status">{t("common.loading")}</p>
    {:else}
      <pre>{text}</pre>
    {/if}
  </div>
</div>

<style>
  .viewer { position: fixed; inset: 0; z-index: 50; background: rgba(8, 9, 11, 0.94); display: flex; flex-direction: column; color: #E6E8EB; }
  .bar { display: flex; align-items: center; gap: var(--kb-space-3); padding: var(--kb-space-2) var(--kb-space-4); flex-wrap: wrap; }
  .bar .muted { color: #9AA3AF; }
  .bar button { color: #E6E8EB; border-color: #3D4552; }
  .bar a { color: #E6E8EB; border: 1px solid #3D4552; border-radius: var(--kb-radius, 6px); padding: 4px 10px; text-decoration: none; font-size: 0.875rem; }
  .spacer { flex: 1; }
  .body { flex: 1; min-height: 0; display: flex; justify-content: center; align-items: center; padding: 0 var(--kb-space-4) var(--kb-space-4); }
  iframe { width: 100%; height: 100%; border: 0; background: #fff; border-radius: 4px; }
  img { max-width: 100%; max-height: 100%; object-fit: contain; }
  pre {
    width: 100%; max-width: 1000px; height: 100%; margin: 0; overflow: auto; padding: var(--kb-space-4);
    background: var(--kb-surface); color: var(--kb-text); border-radius: 6px; white-space: pre-wrap; overflow-wrap: anywhere;
    font-size: 0.9rem; align-self: stretch;
  }
  .msg { color: #C9CED6; }
</style>
