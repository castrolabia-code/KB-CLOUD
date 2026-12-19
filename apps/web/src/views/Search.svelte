<script lang="ts">
  // Advanced search (ADR-0028): walks the current folder live on the server; no
  // index and no content search.
  import { get, type FileEntry } from "../lib/api";
  import { t, tError } from "../lib/i18n.svelte";
  import { bytes, dateTime } from "../lib/format";

  let { area, path, onOpenFolder, onOpenFile, onClose }: {
    area: string; path: string; onOpenFolder: (folder: string) => void; onOpenFile: (f: FileEntry) => void; onClose: () => void;
  } = $props();

  const kinds = ["image", "video", "audio", "document", "archive", "folder"];
  const MB = 1024 * 1024;
  let q = $state("");
  let kind = $state("");
  let ext = $state("");
  let minMB = $state<number | null>(null);
  let maxMB = $state<number | null>(null);
  let after = $state("");
  let before = $state("");
  let items = $state<FileEntry[] | null>(null);
  let truncated = $state(false);
  let busy = $state(false);
  let error = $state("");

  const parent = (p: string) => p.split("/").slice(0, -1).join("/");

  async function search(e: SubmitEvent) {
    e.preventDefault();
    const p = new URLSearchParams({ area, path });
    if (q.trim()) p.set("q", q.trim());
    if (kind) p.set("type", kind);
    if (ext.trim()) p.set("ext", ext.trim());
    if (minMB != null && minMB > 0) p.set("minSize", String(Math.round(minMB * MB)));
    if (maxMB != null && maxMB > 0) p.set("maxSize", String(Math.round(maxMB * MB)));
    if (after) p.set("after", after);
    if (before) p.set("before", before);
    busy = true; error = "";
    try {
      const res = await get<{ items: FileEntry[]; truncated: boolean }>(`/files/search?${p}`);
      items = res.items; truncated = res.truncated;
    } catch (err) { error = tError(err); items = null; }
    finally { busy = false; }
  }
</script>

<div class="row toolbar">
  <h2>{t("web.search.title")}</h2>
  <span class="spacer"></span>
  <button class="small" onclick={onClose}>{t("web.gallery.back")}</button>
</div>
<p class="muted">{t("web.search.hint", { folder: "/" + path })}</p>
<form class="filters" onsubmit={search}>
  <label class="wide">{t("web.search.name")}
    <input type="search" bind:value={q} maxlength="255" placeholder={t("web.search.namePlaceholder")} />
  </label>
  <label>{t("web.search.type")}
    <select bind:value={kind}>
      <option value="">{t("web.search.anyType")}</option>
      {#each kinds as k (k)}<option value={k}>{t("web.search.kind." + k)}</option>{/each}
    </select>
  </label>
  <label>{t("web.search.ext")}<input bind:value={ext} placeholder="pdf, docx" /></label>
  <label>{t("web.search.minSize")}<input type="number" min="0" step="any" bind:value={minMB} /></label>
  <label>{t("web.search.maxSize")}<input type="number" min="0" step="any" bind:value={maxMB} /></label>
  <label>{t("web.search.after")}<input type="date" bind:value={after} /></label>
  <label>{t("web.search.before")}<input type="date" bind:value={before} /></label>
  <div class="go"><button type="submit" class="primary" disabled={busy}>{busy ? t("web.search.searching") : t("web.search.go")}</button></div>
</form>
{#if error}<p class="alert bad" role="alert">{error}</p>{/if}
{#if items}
  {#if truncated}<p class="alert info" role="status">{t("web.search.truncated")}</p>{/if}
  {#if items.length === 0}
    <p class="muted">{t("web.search.none")}</p>
  {:else}
    <p class="muted">{t("web.search.count", { count: items.length })}</p>
    <div class="table-wrap"><table>
      <thead><tr><th>{t("web.files.name")}</th><th>{t("web.search.folder")}</th><th>{t("web.files.size")}</th><th>{t("web.files.modified")}</th><th></th></tr></thead>
      <tbody>
        {#each items as it (it.path)}
          <tr>
            <td><span class="kind" aria-hidden="true">{it.isDir ? "▸" : ""}</span>{it.name}</td>
            <td><code>/{parent(it.path)}</code></td>
            <td class="num">{it.size == null ? "" : bytes(it.size)}</td>
            <td>{dateTime(it.modified)}</td>
            <td><div class="row end">
              {#if it.isDir}
                <button class="small" onclick={() => onOpenFolder(it.path)}>{t("web.search.openItem")}</button>
              {:else}
                <button class="small" onclick={() => onOpenFile(it)}>{t("web.search.openItem")}</button>
                <button class="small" onclick={() => onOpenFolder(parent(it.path))}>{t("web.gallery.openFolder")}</button>
              {/if}
            </div></td>
          </tr>
        {/each}
      </tbody>
    </table></div>
  {/if}
{/if}

<style>
  .filters { display: grid; grid-template-columns: repeat(auto-fill, minmax(11rem, 1fr)); gap: 0.75rem; margin: 1rem 0; align-items: end; }
  .filters label { display: flex; flex-direction: column; gap: 0.25rem; }
  .filters .wide { grid-column: span 2; }
  .filters input, .filters select { width: 100%; }
  @media (max-width: 30rem) { .filters .wide { grid-column: auto; } }
</style>
