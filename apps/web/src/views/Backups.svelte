<script lang="ts">
  // Server backups (ADR-0034): plans, history, snapshots and restoring files.
  import { onMount } from "svelte";
  import { del, get, patch, post, type StorageArea } from "../lib/api";
  import { t, tError } from "../lib/i18n.svelte";
  import { bytes, dateTime } from "../lib/format";

  interface Run {
    id: string; kind: "backup" | "verify"; state: "running" | "ok" | "warning" | "failed"; snapshot: string | null;
    startedAt: string; finishedAt: string | null; files: number; bytes: number; copiedFiles: number; copiedBytes: number;
    linkedFiles: number; problems: number; error: string | null; notes: string[];
  }
  interface Plan {
    id: string; name: string; dest: string; areas: string[]; includeVersions: boolean; includeTrash: boolean;
    everyHours: number; at: string | null; keep: number; protected: boolean; enabled: boolean; nextRunAt: string | null;
    lastRun: Run | null; lastOk: string | null; destAvailable: boolean; freeBytes: number | null; sameDisk: boolean | null;
  }
  interface Progress { phase: string; files: number; totalFiles: number; bytes: number; totalBytes: number }
  interface Activity { planId: string; kind: "backup" | "verify" | "restore"; startedAt: string; progress: Progress }
  interface RestoreResult { planId: string; snapshot: string; entry: { name: string } | null; files: number; skipped: number; error: string | null; at: string }
  interface Source { areaId: string; name: string; dir: string }
  interface Snapshot { name: string; startedAt: string; finishedAt: string; identity: string; sources: Source[]; files: number; bytes: number; copiedBytes: number; skipped: number }
  interface Entry { name: string; isDir: boolean; size: number; modified: string }

  let plans = $state<Plan[] | null>(null);
  let active = $state<Activity | null>(null);
  let lastRestore = $state<RestoreResult | null>(null);
  let areas = $state<StorageArea[]>([]);
  let error = $state("");
  let notice = $state("");
  let busy = $state(false);

  // Plan form (create or edit).
  let editing = $state<Plan | null>(null);
  let showForm = $state(false);
  let fName = $state("");
  let fDest = $state("");
  let fAreas = $state<string[]>([]);
  let fEvery = $state(24);
  let fAt = $state("03:00");
  let fKeep = $state(14);
  let fVersions = $state(false);
  let fTrash = $state(false);
  let fEnabled = $state(true);
  let fPassword = $state("");
  let fPassword2 = $state("");
  let fNoIdentity = $state(false);
  let check = $state<{ sameDisk: boolean | null; freeBytes: number | null } | null>(null);

  // Details panel of one plan.
  let open = $state<Plan | null>(null);
  let runs = $state<Run[]>([]);
  let snaps = $state<Snapshot[] | null>(null);
  let snapError = $state("");
  let snap = $state<Snapshot | null>(null);
  let src = $state<Source | null>(null);
  let path = $state("");
  let entries = $state<Entry[]>([]);
  let restoring = $state<{ path: string; name: string } | null>(null);
  let rArea = $state("");
  let rPath = $state("");

  let available = $derived(areas.filter((a) => a.status === "available"));
  const areaName = (id: string) => areas.find((a) => a.id === id)?.name ?? id;

  async function load() {
    try {
      const r = await get<{ items: Plan[]; active: Activity | null; lastRestore: RestoreResult | null }>("/admin/backups");
      const wasActive = active;
      plans = r.items; active = r.active; lastRestore = r.lastRestore;
      if (open) {
        open = r.items.find((p) => p.id === open!.id) ?? null;
        if (open && wasActive && !active) void loadDetails(false);
        else if (open) get<{ items: Run[] }>(`/admin/backups/${open.id}/runs`).then((x) => (runs = x.items), () => {});
      }
    } catch (e) { error = tError(e); }
  }

  async function act(f: () => Promise<unknown>, ok = "") {
    busy = true; error = ""; notice = "";
    try { await f(); if (ok) notice = ok; await load(); return true; }
    catch (e) { error = tError(e); return false; }
    finally { busy = false; }
  }

  function newPlan() {
    editing = null; showForm = true; check = null;
    fName = t("web.backups.defaultName"); fDest = ""; fAreas = available.map((a) => a.id);
    fEvery = 24; fAt = "03:00"; fKeep = 14; fVersions = false; fTrash = false; fEnabled = true;
    fPassword = ""; fPassword2 = ""; fNoIdentity = false;
  }
  function editPlan(p: Plan) {
    editing = p; showForm = true; check = null;
    fName = p.name; fDest = p.dest; fAreas = [...p.areas]; fEvery = p.everyHours; fAt = p.at ?? "03:00"; fKeep = p.keep;
    fVersions = p.includeVersions; fTrash = p.includeTrash; fEnabled = p.enabled;
    fPassword = ""; fPassword2 = ""; fNoIdentity = false;
  }
  function toggleArea(id: string, on: boolean) { fAreas = on ? [...fAreas, id] : fAreas.filter((x) => x !== id); }

  async function checkDest() {
    error = ""; check = null;
    try { check = await post("/admin/backups/check", { dest: fDest.trim(), areas: fAreas }); }
    catch (e) { error = tError(e); }
  }

  async function save(e: SubmitEvent) {
    e.preventDefault();
    if (fPassword !== fPassword2) { error = t("web.backups.passwordMismatch"); return; }
    if (fAreas.length === 0) { error = t("web.backups.noAreasChosen"); return; }
    const body: Record<string, unknown> = {
      name: fName.trim(), dest: fDest.trim(), areas: fAreas, includeVersions: fVersions, includeTrash: fTrash,
      everyHours: fEvery, at: fEvery >= 24 ? fAt : "", keep: fKeep, enabled: fEnabled,
    };
    if (fPassword) body.password = fPassword;
    if (fNoIdentity && !fPassword) body.noIdentity = true;
    const ok = await act(() => (editing ? patch(`/admin/backups/${editing.id}`, body) : post("/admin/backups", body)), t("web.backups.saved"));
    if (ok) { showForm = false; fPassword = ""; fPassword2 = ""; }
  }

  const runNow = (p: Plan) => act(() => post(`/admin/backups/${p.id}/run`), t("web.backups.started"));
  const verify = (p: Plan, name = "") => act(() => post(`/admin/backups/${p.id}/verify`, name ? { snapshot: name } : {}), t("web.backups.verifyStarted"));
  const setEnabled = (p: Plan, on: boolean) => act(() => patch(`/admin/backups/${p.id}`, { enabled: on }));
  async function remove(p: Plan) {
    if (!confirm(t("web.backups.confirmDelete", { name: p.name }))) return;
    if (await act(() => del(`/admin/backups/${p.id}`), t("web.backups.deleted")) && open?.id === p.id) open = null;
  }

  async function loadDetails(reset = true) {
    if (!open) return;
    const id = open.id;
    if (reset) { snap = null; src = null; snaps = null; restoring = null; }
    snapError = "";
    try { runs = (await get<{ items: Run[] }>(`/admin/backups/${id}/runs`)).items; } catch (e) { error = tError(e); }
    try { snaps = (await get<{ items: Snapshot[] }>(`/admin/backups/${id}/snapshots`)).items; }
    catch (e) { snaps = []; snapError = tError(e); }
  }
  function showDetails(p: Plan) { open = open?.id === p.id ? null : p; if (open) void loadDetails(); }

  async function browse(s: Snapshot, source: Source, p: string) {
    if (!open) return;
    error = ""; restoring = null;
    try {
      const q = new URLSearchParams({ areaId: source.areaId, path: p });
      entries = (await get<{ items: Entry[] }>(`/admin/backups/${open.id}/snapshots/${encodeURIComponent(s.name)}/browse?${q}`)).items;
      snap = s; src = source; path = p;
    } catch (e) { error = tError(e); }
  }
  const join = (a: string, b: string) => (a ? `${a}/${b}` : b);
  function up() { if (snap && src) void browse(snap, src, path.split("/").slice(0, -1).join("/")); }

  function startRestore(p: string) {
    if (!snap || !src) return;
    const base = p.split("/").pop() || src.name;
    restoring = { path: p, name: t("web.backups.restoreName", { name: base, date: safeDate(snap.startedAt) }) };
    rArea = available.some((a) => a.id === src!.areaId) ? src.areaId : (available[0]?.id ?? "");
    rPath = p.split("/").slice(0, -1).join("/");
  }
  async function doRestore(e: SubmitEvent) {
    e.preventDefault();
    if (!open || !snap || !src || !restoring) return;
    const ok = await act(() => post(`/admin/backups/${open!.id}/snapshots/${encodeURIComponent(snap!.name)}/restore`, {
      areaId: src!.areaId, path: restoring!.path, targetAreaId: rArea, targetPath: rPath.trim().replace(/^\/+|\/+$/g, ""), name: restoring!.name.trim(),
    }), t("web.backups.restoreStarted"));
    if (ok) restoring = null;
  }

  function schedule(p: Plan) {
    if (p.everyHours === 0) return t("web.backups.every.0");
    const s = t("web.backups.every." + p.everyHours);
    return p.at && p.everyHours >= 24 ? t("web.backups.atTime", { every: s, at: p.at }) : s;
  }
  // A date that is valid inside a file name on every system (no "/" or ":").
  function safeDate(iso: string) {
    const d = new Date(iso);
    if (isNaN(d.getTime())) return iso.replace(/[^0-9-]/g, "");
    const two = (n: number) => String(n).padStart(2, "0");
    return `${d.getFullYear()}-${two(d.getMonth() + 1)}-${two(d.getDate())} ${two(d.getHours())}.${two(d.getMinutes())}`;
  }
  function snapDate(s: Snapshot) { return dateTime(s.startedAt) ?? s.name; }
  function runText(r: Run) {
    const k = t("web.backups.kind." + r.kind);
    if (r.state === "failed" && r.error) return `${k}: ${t("web.backups.err." + r.error)}`;
    return `${k}: ${t("web.backups.state." + r.state)}`;
  }
  function stateClass(s: string) { return s === "ok" ? "ok" : s === "failed" ? "bad" : s === "warning" ? "warn" : "muted"; }
  function noteText(n: string) { return n === "low_space" ? t("web.backups.lowSpace") : n; }
  function pct(a: Activity) {
    const p = a.progress;
    if (p.totalBytes > 0) return Math.min(100, Math.floor((p.bytes / p.totalBytes) * 100));
    if (p.totalFiles > 0) return Math.min(100, Math.floor((p.files / p.totalFiles) * 100));
    return null;
  }

  onMount(() => {
    void load();
    get<{ items: StorageArea[] }>("/admin/storage/areas").then((r) => (areas = r.items), (e) => (error = tError(e)));
    const timer = setInterval(() => { if (!busy && document.visibilityState === "visible") void load(); }, 2000);
    return () => clearInterval(timer);
  });
</script>

<h1>{t("web.nav.backups")}</h1>
<p class="muted">{t("web.backups.intro")}</p>
<p class="alert warn">{t("web.backups.rule321")}</p>
{#if error}<p class="alert bad" role="alert">{error}</p>{/if}
{#if notice}<p class="alert ok" role="status">{notice}</p>{/if}

{#if active}
  <section class="card" aria-live="polite">
    <h2>{t("web.backups.running", { task: t("web.backups.kind." + active.kind), plan: plans?.find((p) => p.id === active!.planId)?.name ?? "" })}</h2>
    <progress max="100" value={pct(active) ?? undefined}></progress>
    <p class="muted small">{t("web.backups.phase." + (active.progress.phase || "scan"))} ·
      {t("web.backups.progress", { files: active.progress.files, totalFiles: active.progress.totalFiles, got: bytes(active.progress.bytes) ?? "0", total: bytes(active.progress.totalBytes) ?? "?" })}</p>
  </section>
{/if}
{#if lastRestore}
  <p class="alert {lastRestore.error ? 'bad' : 'ok'}" role="status">
    {#if lastRestore.error}{t("web.backups.restoreFailed")}
    {:else}{t("web.backups.restoreDone", { name: lastRestore.entry?.name ?? "", files: lastRestore.files })}{#if lastRestore.skipped}{" "}{t("web.backups.restoreSkipped", { n: lastRestore.skipped })}{/if}{/if}
  </p>
{/if}

<section class="card">
  <div class="row"><h2 class="grow">{t("web.backups.plans")}</h2>
    {#if !showForm}<button class="primary" onclick={newPlan} disabled={available.length === 0}>{t("web.backups.new")}</button>{/if}</div>
  {#if !plans}
    <p class="muted" role="status">{t("common.loading")}</p>
  {:else if plans.length === 0 && !showForm}
    <p class="muted">{t("web.backups.empty")}</p>
  {:else}
    <ul class="items">
      {#each plans as p (p.id)}
        <li>
          <div class="row">
            <strong class="grow ellipsis">{p.name}</strong>
            {#if !p.enabled}<span class="muted">{t("web.backups.paused")}</span>{/if}
          </div>
          <div class="muted small ellipsis" title={p.dest}>{p.dest} · {p.areas.map(areaName).join(", ")}</div>
          <div class="small">{schedule(p)} · {t("web.backups.keepN", { n: p.keep })}
            {#if p.enabled && p.nextRunAt && p.everyHours}· {t("web.backups.next", { when: dateTime(p.nextRunAt) ?? "" })}{/if}
            {#if p.freeBytes != null}· {t("web.backups.free", { free: bytes(p.freeBytes) ?? "" })}{/if}</div>
          {#if p.lastRun}
            <div class="small"><span class={stateClass(p.lastRun.state)}>{runText(p.lastRun)}</span> · {dateTime(p.lastRun.finishedAt ?? p.lastRun.startedAt)}
              {#if p.lastRun.kind === "backup" && p.lastRun.state !== "failed" && p.lastRun.state !== "running"}
                · {t("web.backups.copied", { files: p.lastRun.files, total: bytes(p.lastRun.bytes) ?? "0", copied: bytes(p.lastRun.copiedBytes) ?? "0" })}{/if}</div>
          {:else}<div class="muted small">{t("web.backups.never")}</div>{/if}
          {#if !p.destAvailable}<div class="bad small">{t("web.backups.destMissing")}</div>{/if}
          {#if p.sameDisk}<div class="warn small">{t("web.backups.sameDisk")}</div>{/if}
          {#if !p.protected}<div class="warn small">{t("web.backups.noIdentityWarn")}</div>{/if}
          <div class="row end">
            <button class="small primary" disabled={busy || !!active || !p.destAvailable} onclick={() => runNow(p)}>{t("web.backups.runNow")}</button>
            <button class="small" disabled={busy || !!active || !p.lastOk} onclick={() => verify(p)}>{t("web.backups.verify")}</button>
            <button class="small" onclick={() => showDetails(p)} aria-expanded={open?.id === p.id}>{t("web.backups.details")}</button>
            <button class="small" disabled={busy} onclick={() => editPlan(p)}>{t("web.backups.edit")}</button>
            <button class="small" disabled={busy} onclick={() => setEnabled(p, !p.enabled)}>{p.enabled ? t("web.backups.pause") : t("web.backups.resume")}</button>
            <button class="small danger" disabled={busy || active?.planId === p.id} onclick={() => remove(p)}>{t("web.backups.delete")}</button>
          </div>
        </li>
      {/each}
    </ul>
  {/if}
</section>

{#if showForm}
  <section class="card">
    <h2>{editing ? t("web.backups.editTitle") : t("web.backups.newTitle")}</h2>
    <form class="grid" onsubmit={save}>
      <label>{t("web.backups.name")}<input required maxlength="80" bind:value={fName} /></label>
      <label class="span2">{t("web.backups.dest")}<input required bind:value={fDest} placeholder={t("web.backups.destHint")} oninput={() => (check = null)} /></label>
      <div class="full row">
        <button type="button" class="small" disabled={!fDest.trim()} onclick={checkDest}>{t("web.backups.check")}</button>
        {#if check}
          <span class={check.sameDisk ? "warn small" : "ok small"}>
            {check.sameDisk ? t("web.backups.sameDisk") : check.sameDisk === false ? t("web.backups.otherDisk") : t("web.backups.diskUnknown")}
            {#if check.freeBytes != null} · {t("web.backups.free", { free: bytes(check.freeBytes) ?? "" })}{/if}</span>
        {/if}
      </div>
      <p class="full muted small">{t("web.backups.destRules")}</p>
      <fieldset class="full">
        <legend>{t("web.backups.areas")}</legend>
        {#each areas as a (a.id)}
          <label class="inline"><input type="checkbox" checked={fAreas.includes(a.id)} onchange={(e) => toggleArea(a.id, e.currentTarget.checked)} /> {a.name}
            {#if a.status !== "available"}<span class="muted small">({t("storage.status." + a.status)})</span>{/if}</label>
        {/each}
        <label class="inline"><input type="checkbox" bind:checked={fVersions} /> {t("web.backups.includeVersions")}</label>
        <label class="inline"><input type="checkbox" bind:checked={fTrash} /> {t("web.backups.includeTrash")}</label>
      </fieldset>
      <label>{t("web.backups.schedule")}
        <select bind:value={fEvery}>{#each [0, 6, 12, 24, 168] as h (h)}<option value={h}>{t("web.backups.every." + h)}</option>{/each}</select>
      </label>
      {#if fEvery >= 24}<label>{t("web.backups.at")}<input type="time" required bind:value={fAt} /></label>{/if}
      <label>{t("web.backups.keep")}<input type="number" min="1" max="365" required bind:value={fKeep} /></label>
      <label class="inline full"><input type="checkbox" bind:checked={fEnabled} /> {t("web.backups.enabled")}</label>
      <p class="full muted small">{editing?.protected ? t("web.backups.passwordKeep") : t("web.backups.passwordIntro")}</p>
      <label>{t("web.backups.password")}<input type="password" autocomplete="new-password" bind:value={fPassword} disabled={fNoIdentity} /></label>
      <label>{t("web.backups.password2")}<input type="password" autocomplete="new-password" bind:value={fPassword2} disabled={fNoIdentity} /></label>
      {#if !editing?.protected}
        <label class="inline full"><input type="checkbox" bind:checked={fNoIdentity} disabled={!!fPassword} /> {t("web.backups.noIdentity")}</label>
      {/if}
      <div class="full row end">
        <button type="button" onclick={() => (showForm = false)}>{t("common.cancel")}</button>
        <button class="primary" disabled={busy}>{t("web.backups.save")}</button>
      </div>
    </form>
  </section>
{/if}

{#if open}
  <section class="card">
    <h2>{t("web.backups.snapshotsOf", { name: open.name })}</h2>
    {#if snapError}<p class="alert bad">{snapError}</p>{/if}
    {#if !snaps}
      <p class="muted" role="status">{t("common.loading")}</p>
    {:else if snaps.length === 0 && !snapError}
      <p class="muted">{t("web.backups.noSnapshots")}</p>
    {:else}
      <div class="table-wrap"><table>
        <thead><tr><th>{t("web.backups.when")}</th><th class="num">{t("web.backups.files")}</th><th class="num">{t("web.backups.size")}</th><th>{t("web.backups.contents")}</th><th></th></tr></thead>
        <tbody>
          {#each snaps as s (s.name)}
            <tr class:sel={snap?.name === s.name}>
              <td>{snapDate(s)}{#if s.identity !== "encrypted"}<div class="muted small">{t("web.backups.publicOnly")}</div>{/if}</td>
              <td class="num">{s.files}</td>
              <td class="num">{bytes(s.bytes)}</td>
              <td><div class="row">{#each s.sources as so (so.dir)}<button class="small" onclick={() => browse(s, so, "")}>{so.name}</button>{/each}</div></td>
              <td><button class="small" disabled={busy || !!active} onclick={() => verify(open!, s.name)}>{t("web.backups.verify")}</button></td>
            </tr>
          {/each}
        </tbody>
      </table></div>
    {/if}

    {#if snap && src}
      <h3>{snapDate(snap)} · {src.name}{path ? " / " + path : ""}</h3>
      <div class="row">
        {#if path}<button class="small" onclick={up}>{t("web.backups.up")}</button>{/if}
        <button class="small primary" disabled={busy || !!active} onclick={() => startRestore(path)}>{path ? t("web.backups.restoreThisFolder") : t("web.backups.restoreAll")}</button>
      </div>
      {#if entries.length === 0}<p class="muted">{t("web.backups.emptyFolder")}</p>{/if}
      <ul class="entries">
        {#each entries as en (en.name)}
          <li class="row">
            {#if en.isDir}<button class="link grow ellipsis" onclick={() => browse(snap!, src!, join(path, en.name))}>📁 {en.name}</button>
            {:else}<span class="grow ellipsis">{en.name}</span><span class="muted small">{bytes(en.size)} · {dateTime(en.modified)}</span>{/if}
            <button class="small" disabled={busy || !!active} onclick={() => startRestore(join(path, en.name))}>{t("web.backups.restore")}</button>
          </li>
        {/each}
      </ul>
    {/if}

    {#if restoring}
      <form class="grid restore" onsubmit={doRestore}>
        <p class="full">{t("web.backups.restoreIntro")}</p>
        <label>{t("web.backups.restoreArea")}
          <select bind:value={rArea}>{#each available as a (a.id)}<option value={a.id}>{a.name}</option>{/each}</select></label>
        <label>{t("web.backups.restoreFolder")}<input bind:value={rPath} placeholder={t("web.backups.restoreFolderHint")} /></label>
        <label>{t("web.backups.restoreAs")}<input required maxlength="200" bind:value={restoring.name} /></label>
        <div class="full row end">
          <button type="button" onclick={() => (restoring = null)}>{t("common.cancel")}</button>
          <button class="primary" disabled={busy || !rArea}>{t("web.backups.restore")}</button>
        </div>
      </form>
    {/if}

    <h3>{t("web.backups.history")}</h3>
    {#if runs.length === 0}<p class="muted">{t("web.backups.never")}</p>{:else}
      <ul class="entries">
        {#each runs as r (r.id)}
          <li>
            <span class={stateClass(r.state)}>{runText(r)}</span> · {dateTime(r.startedAt)}
            {#if r.problems}<span class="warn small"> · {t("web.backups.problems", { n: r.problems })}</span>{/if}
            {#if r.notes.length}<details><summary class="small">{t("web.backups.technical")}</summary>
              <ul class="small mono">{#each r.notes as n, i (i)}<li>{noteText(n)}</li>{/each}</ul></details>{/if}
          </li>
        {/each}
      </ul>
    {/if}
  </section>
{/if}

<style>
  .grid { display: grid; grid-template-columns: repeat(3, 1fr); gap: var(--kb-space-3); }
  .full { grid-column: 1 / -1; }
  .span2 { grid-column: span 2; }
  .items, .entries { list-style: none; padding: 0; margin: 0; display: flex; flex-direction: column; gap: var(--kb-space-3); }
  .items li { border-bottom: 1px solid var(--kb-border); padding-bottom: var(--kb-space-3); display: flex; flex-direction: column; gap: var(--kb-space-1); }
  .entries li { border-bottom: 1px solid var(--kb-border); padding: var(--kb-space-1) 0; }
  .grow { flex: 1; min-width: 0; }
  .ellipsis { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; max-width: 100%; }
  progress { width: 100%; }
  .small { font-size: 0.85rem; }
  .mono { font-family: ui-monospace, monospace; overflow-wrap: anywhere; }
  .ok { color: var(--kb-ok, #3fa66b); } .bad { color: var(--kb-danger, #d0504a); } .warn { color: var(--kb-warn, #c98a1b); }
  label.inline { flex-direction: row; align-items: center; gap: var(--kb-space-2); }
  fieldset { border: 1px solid var(--kb-border); border-radius: var(--kb-radius, 6px); display: flex; flex-wrap: wrap; gap: var(--kb-space-3); }
  button.link { background: none; border: none; text-align: left; padding: 0; color: inherit; cursor: pointer; }
  tr.sel { background: var(--kb-surface-2, rgba(127, 127, 127, 0.1)); }
  .restore { margin-top: var(--kb-space-4); padding-top: var(--kb-space-3); border-top: 1px solid var(--kb-border); }
  section { margin-bottom: var(--kb-space-5); }
  h3 { margin-top: var(--kb-space-4); }
  @media (max-width: 700px) { .grid { grid-template-columns: 1fr; } .span2 { grid-column: auto; } }
</style>
