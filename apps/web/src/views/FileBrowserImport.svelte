<script lang="ts">
  // Bring folders over from FileBrowser Quantum (ADR-0035). Detection only reads
  // FileBrowser's config.yaml; nothing of FileBrowser is changed.
  import { onMount } from "svelte";
  import { get, post, type StorageArea } from "../lib/api";
  import { t, tError } from "../lib/i18n.svelte";
  import { bytes } from "../lib/format";

  let { areas, onchange }: { areas: StorageArea[]; onchange: () => void } = $props();

  interface Source { index: number; name: string; path: string; exists: boolean; readOnly: boolean; disabled: boolean;
    areaId: string | null; areaName: string | null; protected: boolean; problem: string | null }
  interface Report { dir: string; configFile: string; port: number | null; portInUse: boolean | null; kbPort: number;
    conflict: boolean; database: string | null; sources: Source[]; notes: string[] }
  interface Status {
    defaultDir: string; report: Report | null; problem?: string;
    active: { source: string; bytes: number; total: number } | null;
    last: { source: string; entry: { name: string } | null; files: number; skipped: number; error: string | null } | null;
  }

  let dir = $state("");
  let st = $state<Status | null>(null);
  let searched = $state(false);
  let error = $state("");
  let notice = $state("");
  let busy = $state(false);
  let copying = $state<Source | null>(null);
  let cArea = $state("");
  let cPath = $state("");
  let cName = $state("");
  let poll: ReturnType<typeof setInterval> | undefined;

  let available = $derived(areas.filter((a) => a.status === "available"));

  async function detect(show = true) {
    error = ""; if (show) notice = "";
    try {
      st = await get<Status>(`/admin/import/filebrowser?dir=${encodeURIComponent(dir.trim())}`);
      if (!dir && st.defaultDir) dir = st.defaultDir;
      searched = show || searched;
      if (st.active && !poll) poll = setInterval(() => void detect(false), 1500);
      if (!st.active && poll) { clearInterval(poll); poll = undefined; onchange(); }
    } catch (e) { error = tError(e); }
  }

  async function useAsArea(s: Source) {
    if (!confirm(t("web.fbimport.confirmArea", { path: s.path }))) return;
    busy = true; error = ""; notice = "";
    try {
      await post("/admin/storage/areas", { name: s.name, path: s.path, kind: "folder" });
      notice = t("web.fbimport.areaAdded", { name: s.name });
      onchange(); await detect(false);
    } catch (e) { error = tError(e); }
    finally { busy = false; }
  }

  function startCopy(s: Source) {
    copying = s; cName = s.name; cPath = "";
    cArea = available.find((a) => a.id !== s.areaId)?.id ?? "";
  }
  async function copy(e: SubmitEvent) {
    e.preventDefault();
    if (!copying) return;
    busy = true; error = ""; notice = "";
    try {
      await post("/admin/import/filebrowser/copy", { dir: dir.trim(), source: copying.index, targetAreaId: cArea,
        targetPath: cPath.trim().replace(/^\/+|\/+$/g, ""), name: cName.trim() });
      copying = null; notice = t("web.fbimport.copyStarted");
      await detect(false);
    } catch (e) { error = tError(e); }
    finally { busy = false; }
  }
  const pct = (a: { bytes: number; total: number }) => (a.total > 0 ? Math.min(100, Math.floor((a.bytes / a.total) * 100)) : null);

  onMount(() => { void detect(false); return () => { if (poll) clearInterval(poll); }; });
</script>

<section class="card">
  <h2>{t("web.fbimport.title")}</h2>
  <p class="muted">{t("web.fbimport.intro")}</p>
  {#if error}<p class="alert bad" role="alert">{error}</p>{/if}
  {#if notice}<p class="alert ok" role="status">{notice}</p>{/if}
  <form class="inline" onsubmit={(e) => { e.preventDefault(); void detect(); }}>
    <label class="grow">{t("web.fbimport.dir")}<input bind:value={dir} placeholder="C:\FileBrowser" /></label>
    <button>{t("web.fbimport.detect")}</button>
  </form>

  {#if st?.active}
    <p role="status">{t("web.fbimport.copying", { path: st.active.source })}</p>
    <progress max="100" value={pct(st.active) ?? undefined}></progress>
    <p class="muted small">{bytes(st.active.bytes)} / {bytes(st.active.total) ?? "?"}</p>
  {/if}
  {#if st?.last}
    <p class="alert {st.last.error ? 'bad' : 'ok'}">
      {#if st.last.error}{t("web.fbimport.copyFailed")}{:else}{t("web.fbimport.copyDone", { name: st.last.entry?.name ?? "", files: st.last.files })}{#if st.last.skipped}{" "}{t("web.fbimport.skipped", { n: st.last.skipped })}{/if}{/if}
    </p>
  {/if}

  {#if st && !st.report && searched}
    <p class="muted">{t("web.fbimport.notFound")}</p>
  {:else if st?.report}
    {@const r = st.report}
    <p class="small">{t("web.fbimport.found", { file: r.configFile })}</p>
    {#if r.port}
      <p class="small {r.conflict ? 'bad' : ''}">
        {r.conflict ? t("web.fbimport.portConflict", { port: r.port }) : t("web.fbimport.port", { port: r.port, kb: r.kbPort })}
        {#if r.portInUse}· {t("web.fbimport.running")}{/if}
      </p>
    {/if}
    <p class="muted small">{t("web.fbimport.untouched")}</p>
    {#if r.sources.length === 0}<p class="muted">{t("web.fbimport.noSources")}</p>{/if}
    <ul class="items">
      {#each r.sources as s (s.index)}
        <li>
          <div class="row"><strong class="grow">{s.name}</strong>
            {#if s.readOnly}<span class="muted small">{t("web.fbimport.readOnly")}</span>{/if}
            {#if s.disabled}<span class="muted small">{t("web.fbimport.disabled")}</span>{/if}</div>
          <div class="muted small mono">{s.path}</div>
          {#if s.problem}<div class="bad small">{t("web.fbimport.problem." + s.problem)}</div>
          {:else if s.areaId}<div class="ok small">{t("web.fbimport.inArea", { name: s.areaName ?? "" })}</div>{/if}
          {#if s.exists}
            <div class="row end">
              {#if !s.areaId && !s.protected}<button class="small primary" disabled={busy} onclick={() => useAsArea(s)}>{t("web.fbimport.useAsArea")}</button>{/if}
              <button class="small" disabled={busy || !!st.active || available.length === 0} onclick={() => startCopy(s)}>{t("web.fbimport.copy")}</button>
            </div>
          {/if}
          {#if copying?.index === s.index}
            <form class="grid" onsubmit={copy}>
              <p class="full small">{t("web.fbimport.copyIntro")}</p>
              <label>{t("web.fbimport.targetArea")}
                <select bind:value={cArea}>{#each available as a (a.id)}<option value={a.id}>{a.name}</option>{/each}</select></label>
              <label>{t("web.fbimport.targetFolder")}<input bind:value={cPath} placeholder={t("web.fbimport.targetFolderHint")} /></label>
              <label>{t("web.fbimport.newName")}<input required maxlength="200" bind:value={cName} /></label>
              <div class="full row end">
                <button type="button" onclick={() => (copying = null)}>{t("common.cancel")}</button>
                <button class="primary" disabled={busy || !cArea}>{t("web.fbimport.copy")}</button>
              </div>
            </form>
          {/if}
        </li>
      {/each}
    </ul>
  {/if}
</section>

<style>
  .items { list-style: none; padding: 0; margin: 0; display: flex; flex-direction: column; gap: var(--kb-space-3); }
  .items li { border-bottom: 1px solid var(--kb-border); padding-bottom: var(--kb-space-3); display: flex; flex-direction: column; gap: var(--kb-space-1); }
  .grid { display: grid; grid-template-columns: repeat(3, 1fr); gap: var(--kb-space-3); margin-top: var(--kb-space-2); }
  .full { grid-column: 1 / -1; }
  .grow { flex: 1; min-width: 0; }
  .small { font-size: 0.85rem; }
  .mono { font-family: ui-monospace, monospace; overflow-wrap: anywhere; }
  progress { width: 100%; }
  .ok { color: var(--kb-ok, #3fa66b); } .bad { color: var(--kb-danger, #d0504a); }
  @media (max-width: 700px) { .grid { grid-template-columns: 1fr; } }
</style>
