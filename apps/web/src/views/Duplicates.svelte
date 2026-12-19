<script lang="ts">
  // Duplicate finder (ADR-0028): the server compares size, then SHA-256 (never
  // names). Nothing is deleted automatically: the user picks copies and they go to
  // the trash, where they can be restored. At least one file of each group is kept.
  import { onDestroy, onMount } from "svelte";
  import { ApiError, del, get, post, type FileEntry } from "../lib/api";
  import { t, tError } from "../lib/i18n.svelte";
  import { bytes, dateTime } from "../lib/format";

  interface Group { size: number; sha256: string; items: FileEntry[] }
  interface Report { areaId: string; path: string; groups: Group[]; files: number; reclaimableBytes: number; truncated: boolean }
  interface Scan { state: "none" | "running" | "done" | "failed" | "canceled"; areaId?: string; path?: string; doneBytes?: number; totalBytes?: number; error?: string; report?: Report | null; finishedAt?: string | null }

  let { area, path, onOpenFolder, onClose }: {
    area: string; path: string; onOpenFolder: (folder: string) => void; onClose: () => void;
  } = $props();

  let scan = $state<Scan>({ state: "none" });
  let minKB = $state(0);
  let error = $state("");
  let notice = $state("");
  let busy = $state(false);
  let picked = $state<Record<string, boolean>>({});
  let timer: ReturnType<typeof setTimeout> | undefined;

  const key = (g: Group, f: FileEntry) => g.sha256 + "\u0000" + f.path;
  let report = $derived(scan.state === "done" && scan.report && scan.report.areaId === area ? scan.report : null);
  let pickedCount = $derived(Object.values(picked).filter(Boolean).length);
  let pickedBytes = $derived(report ? report.groups.reduce((n, g) => n + g.items.filter((f) => picked[key(g, f)]).length * g.size, 0) : 0);
  let pct = $derived(scan.totalBytes ? Math.min(100, Math.round(((scan.doneBytes ?? 0) / scan.totalBytes) * 100)) : 0);

  const parent = (p: string) => p.split("/").slice(0, -1).join("/");

  async function poll() {
    clearTimeout(timer);
    try {
      scan = await get<Scan>("/files/duplicates");
      if (scan.state === "running") timer = setTimeout(poll, 1000);
    } catch (e) { error = tError(e); }
  }

  async function start() {
    error = ""; notice = ""; picked = {};
    try {
      scan = await post<Scan>("/files/duplicates", { area, path, minSize: Math.max(0, Math.round(minKB * 1024)) });
      timer = setTimeout(poll, 500);
    } catch (e) {
      error = e instanceof ApiError && e.code === "conflict" ? t("web.dupes.busy") : tError(e);
    }
  }

  async function cancel() {
    try { await del("/files/duplicates"); } catch (e) { error = tError(e); }
    await poll();
  }

  function toggle(g: Group, f: FileEntry) {
    const k = key(g, f);
    if (!picked[k] && g.items.filter((x) => picked[key(g, x)]).length >= g.items.length - 1) {
      error = t("web.dupes.keepOne");
      return;
    }
    error = "";
    picked = { ...picked, [k]: !picked[k] };
  }

  /** Picks every copy but the oldest of each group (the user still reviews and confirms). */
  function pickAllButOldest() {
    if (!report) return;
    const next: Record<string, boolean> = {};
    for (const g of report.groups) {
      const keep = [...g.items].sort((a, b) => a.modified.localeCompare(b.modified) || a.path.localeCompare(b.path))[0];
      for (const f of g.items) if (f !== keep) next[key(g, f)] = true;
    }
    picked = next;
  }

  async function trashPicked() {
    if (!report || !confirm(t("web.dupes.confirm", { count: pickedCount, size: bytes(pickedBytes) ?? "" }))) return;
    busy = true; error = ""; notice = "";
    let ok = 0;
    const failed: string[] = [];
    const done = new Set<string>();
    for (const g of report.groups) {
      for (const f of g.items) {
        if (!picked[key(g, f)]) continue;
        try { await post("/files/trash", { area: report.areaId, path: f.path }); ok++; done.add(key(g, f)); }
        catch (e) { failed.push(`${f.path}: ${tError(e)}`); }
      }
    }
    // Drop trashed files from the report locally; groups left with one file disappear.
    const groups = report.groups
      .map((g) => ({ ...g, items: g.items.filter((f) => !done.has(key(g, f))) }))
      .filter((g) => g.items.length > 1);
    scan = { ...scan, report: { ...report, groups, reclaimableBytes: groups.reduce((n, g) => n + g.size * (g.items.length - 1), 0) } };
    picked = {};
    busy = false;
    if (ok) notice = t("web.dupes.trashed", { count: ok });
    if (failed.length) error = failed.join(" · ");
  }

  onMount(poll);
  onDestroy(() => clearTimeout(timer));
</script>

<div class="row toolbar">
  <h2>{t("web.dupes.title")}</h2>
  <span class="spacer"></span>
  <button class="small" onclick={onClose}>{t("web.gallery.back")}</button>
</div>
<p class="muted">{t("web.dupes.hint")}</p>
{#if scan.state === "running"}
  <div class="row">
    <progress max="100" value={pct} aria-label={t("web.dupes.scanning")}></progress>
    <span>{t("web.dupes.scanning")} {pct}%</span>
    <button class="small" onclick={cancel}>{t("common.cancel")}</button>
  </div>
{:else}
  <div class="row">
    <label>{t("web.dupes.minSize")} <input class="kb" type="number" min="0" step="1" bind:value={minKB} /></label>
    <button class="primary" onclick={start}>{t("web.dupes.start", { folder: "/" + path })}</button>
  </div>
{/if}
{#if error}<p class="alert bad" role="alert">{error}</p>{/if}
{#if notice}<p class="alert ok" role="status">{notice}</p>{/if}
{#if scan.state === "failed"}<p class="alert bad" role="alert">{t("web.dupes.failed")} {scan.error ? t("errors." + scan.error) : ""}</p>{/if}
{#if scan.state === "canceled"}<p class="muted">{t("web.dupes.canceled")}</p>{/if}
{#if scan.state === "done" && scan.report && scan.report.areaId !== area}<p class="muted">{t("web.dupes.otherArea")}</p>{/if}
{#if report}
  <p>{t("web.dupes.summary", { files: report.files, groups: report.groups.length, size: bytes(report.reclaimableBytes) ?? "" })}
    <span class="muted">· /{report.path} · {dateTime(scan.finishedAt ?? null)}</span></p>
  {#if report.truncated}<p class="alert info">{t("web.dupes.truncated")}</p>{/if}
  {#if report.groups.length === 0}
    <p class="muted">{t("web.dupes.none")}</p>
  {:else}
    <div class="row">
      <button class="small" onclick={pickAllButOldest}>{t("web.dupes.pickAll")}</button>
      <button class="small" disabled={pickedCount === 0} onclick={() => (picked = {})}>{t("web.dupes.clear")}</button>
      <span class="spacer"></span>
      <button class="danger" disabled={busy || pickedCount === 0} onclick={trashPicked}>{t("web.dupes.trash", { count: pickedCount, size: bytes(pickedBytes) ?? "" })}</button>
    </div>
    {#each report.groups as g (g.sha256)}
      <section class="group">
        <h3>{t("web.dupes.group", { count: g.items.length, size: bytes(g.size) ?? "" })}</h3>
        <ul>
          {#each g.items as f (f.path)}
            <li class:picked={picked[key(g, f)]}>
              <label><input type="checkbox" checked={!!picked[key(g, f)]} onchange={() => toggle(g, f)} />
                <span class="name">{f.name}</span> <code>/{parent(f.path)}</code></label>
              <span class="muted">{dateTime(f.modified)}</span>
              <button class="small" onclick={() => onOpenFolder(parent(f.path))}>{t("web.gallery.openFolder")}</button>
            </li>
          {/each}
        </ul>
      </section>
    {/each}
  {/if}
{/if}

<style>
  progress { flex: 1; min-width: 8rem; }
  .kb { width: 7em; }
  .group { border-top: 1px solid var(--border, #ddd); padding: 0.5rem 0; }
  .group h3 { font-size: 0.95rem; margin: 0.25rem 0; }
  .group ul { list-style: none; margin: 0; padding: 0; }
  .group li { display: flex; flex-wrap: wrap; gap: 0.5rem; align-items: center; padding: 0.25rem 0; }
  .group li label { flex: 1; min-width: 12rem; display: flex; flex-direction: row; justify-content: flex-start; text-align: left; gap: 0.5rem; align-items: center; flex-wrap: wrap; }
  .group li label input { width: auto; }
  .group li.picked .name { text-decoration: line-through; }
</style>
