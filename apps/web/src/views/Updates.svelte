<script lang="ts">
  // New-version notifications (spec §21, ADR-0038). The administrator decides
  // when to install: nothing here runs an installer.
  import { onDestroy, onMount } from "svelte";
  import { get, post, put } from "../lib/api";
  import { t, tError } from "../lib/i18n.svelte";
  import { bytes, dateTime } from "../lib/format";

  interface Artifact { kind: string; name: string; url: string; size: number; sha256: string }
  interface Manifest { version: string; released: string; notes: string; schema: number; minClientVersion: string; artifacts: Artifact[] }
  interface Overview {
    status: { installed: string; schema: number; available: Manifest | null; newer: boolean; migrates: boolean; signedBy: string | null;
      checkedAt: string | null; lastError: string | null; downloaded: string[]; downloading: boolean; progress: number };
    settings: { source: string; trustedKeys: string[]; autoCheck: boolean; builtinKeys: string[] };
    preUpdateCopies: { name: string; size: number; created: string }[];
  }

  let ov = $state<Overview | null>(null);
  let error = $state("");
  let notice = $state("");
  let busy = $state(false);
  let source = $state("");
  let keysText = $state("");
  let autoCheck = $state(false);
  let timer: ReturnType<typeof setInterval> | undefined;
  let picker = $state<HTMLInputElement>();

  function apply(o: Overview) {
    ov = o;
    source = o.settings.source;
    keysText = o.settings.trustedKeys.join("\n");
    autoCheck = o.settings.autoCheck;
    if (o.status.downloading && !timer) timer = setInterval(refresh, 2000);
    if (!o.status.downloading && timer) { clearInterval(timer); timer = undefined; }
  }
  async function refresh() {
    try { apply(await get<Overview>("/admin/updates")); } catch (e) { error = tError(e); }
  }
  async function act(f: () => Promise<Overview>, ok = "") {
    busy = true; error = ""; notice = "";
    try { apply(await f()); if (ok) notice = ok; }
    catch (e) { error = tError(e); await refresh(); }
    finally { busy = false; }
  }
  const save = (e: SubmitEvent) => {
    e.preventDefault();
    const trustedKeys = keysText.split(/\s+/).map((k) => k.trim()).filter(Boolean);
    return act(() => put<Overview>("/admin/updates/settings", { source: source.trim(), trustedKeys, autoCheck }), t("web.updates.saved"));
  };
  const check = () => act(() => post<Overview>("/admin/updates/check"));
  const download = () => act(() => post<Overview>("/admin/updates/download"));
  async function importFile(e: Event) {
    const input = e.currentTarget as HTMLInputElement;
    const f = input.files?.[0];
    input.value = "";
    if (!f) return;
    let body: unknown;
    try { body = JSON.parse(await f.text()); } catch { error = t("errors.update.invalid"); return; }
    await act(() => post<Overview>("/admin/updates/manifest", body));
  }

  function saveFile(name: string) {
    const a = document.createElement("a");
    a.href = "/api/v1/updates/files/" + encodeURIComponent(name);
    a.download = name;
    a.click();
  }
  const kindLabel = (k: string) => t("web.updates.kind." + k);
  const short = (k: string) => (k.length > 24 ? k.slice(0, 16) + "…" + k.slice(-6) : k);

  onMount(refresh);
  onDestroy(() => timer && clearInterval(timer));
</script>

<h1>{t("web.nav.updates")}</h1>
{#if error}<p class="alert bad" role="alert">{error}</p>{/if}
{#if notice}<p class="alert ok" role="status">{notice}</p>{/if}

{#if !ov}
  <p class="muted" role="status">{t("common.loading")}</p>
{:else}
  {@const s = ov.status}
  <section class="card">
    <h2>{t("web.updates.versions")}</h2>
    <dl class="facts">
      <dt>{t("web.updates.installed")}</dt><dd>{s.installed}</dd>
      <dt>{t("web.updates.available")}</dt>
      <dd>{#if s.available}{s.available.version}
          {#if s.newer}<span class="badge">{t("web.updates.new")}</span>{:else}<span class="muted"> · {t("web.updates.upToDate")}</span>{/if}
        {:else}<span class="muted">{t("web.updates.none")}</span>{/if}</dd>
      <dt>{t("web.updates.checked")}</dt><dd>{s.checkedAt ? dateTime(s.checkedAt) : t("web.updates.never")}</dd>
      {#if s.signedBy}<dt>{t("web.updates.signedBy")}</dt><dd><code title={s.signedBy}>{short(s.signedBy)}</code></dd>{/if}
    </dl>
    {#if s.lastError}<p class="alert warn" role="status">{t("web.updates.problem." + s.lastError)}</p>{/if}
    <div class="row">
      <button class="primary" disabled={busy || !ov.settings.source} onclick={check}>{t("web.updates.check")}</button>
      <button disabled={busy} onclick={() => picker?.click()}>{t("web.updates.import")}</button>
      <input class="sr" type="file" accept=".json,application/json" tabindex="-1" aria-hidden="true" bind:this={picker} onchange={importFile} />
    </div>
    <p class="muted small">{t("web.updates.decide")}</p>
  </section>

  {#if s.available && s.newer}
    {@const m = s.available}
    <section class="card">
      <h2>{t("web.updates.release", { version: m.version })}</h2>
      <p class="muted small">{dateTime(m.released)}</p>
      {#if m.notes}<pre class="notes">{m.notes}</pre>{/if}
      {#if s.migrates}<p class="alert warn">{t("web.updates.migrates")}</p>{/if}
      <ul class="items">
        {#each m.artifacts as a (a.name)}
          <li class="row">
            <div class="grow"><strong>{kindLabel(a.kind)}</strong> <span class="muted">{a.name} · {bytes(a.size)}</span>
              <div class="muted small mono" title={a.sha256}>SHA-256 {a.sha256}</div></div>
            {#if s.downloaded.includes(a.name)}
              <button class="small" onclick={() => saveFile(a.name)}>{t("web.updates.save")}</button>
            {:else}<span class="muted small">{t("web.updates.notDownloaded")}</span>{/if}
          </li>
        {/each}
      </ul>
      <div class="row actions">
        <button disabled={busy || s.downloading || s.downloaded.length === m.artifacts.length} onclick={download}>
          {s.downloading ? t("web.updates.downloading", { done: bytes(s.progress) ?? "0" }) : t("web.updates.download")}</button>
      </div>
      <h3>{t("web.updates.howTitle")}</h3>
      <ol class="small">
        <li>{t("web.updates.how1")}</li>
        <li>{t("web.updates.how2")}</li>
        <li>{t("web.updates.how3")}</li>
        <li>{t("web.updates.how4")}</li>
      </ol>
    </section>
  {/if}

  <section class="card">
    <h2>{t("web.updates.settings")}</h2>
    <p class="muted">{t("web.updates.settingsIntro")}</p>
    <form class="stack" onsubmit={save}>
      <label>{t("web.updates.source")}<input type="url" bind:value={source} placeholder="https://…/kbcloud-update.json" /></label>
      <label>{t("web.updates.keys")}<textarea rows="3" bind:value={keysText} placeholder="kbup1:…" spellcheck="false"></textarea></label>
      {#if ov.settings.builtinKeys.length}
        <p class="muted small">{t("web.updates.builtin", { n: ov.settings.builtinKeys.length })}</p>
      {/if}
      <label class="inline"><input type="checkbox" bind:checked={autoCheck} disabled={!source.trim()} /> {t("web.updates.auto")}</label>
      <div class="row end"><button class="primary" disabled={busy}>{t("web.updates.saveSettings")}</button></div>
    </form>
  </section>

  <section class="card">
    <h2>{t("web.updates.copies")}</h2>
    <p class="muted">{t("web.updates.copiesIntro")}</p>
    {#if ov.preUpdateCopies.length === 0}
      <p class="muted">{t("web.updates.noCopies")}</p>
    {:else}
      <ul class="items">
        {#each ov.preUpdateCopies as c (c.name)}
          <li class="row"><span class="grow mono">{c.name}</span><span class="muted small">{bytes(c.size)} · {dateTime(c.created)}</span></li>
        {/each}
      </ul>
    {/if}
  </section>
{/if}

<style>
  .facts { display: grid; grid-template-columns: max-content 1fr; gap: var(--kb-space-2) var(--kb-space-4); margin: 0 0 var(--kb-space-4); }
  .facts dt { color: var(--kb-text-muted); }
  .facts dd { margin: 0; }
  .badge { background: var(--kb-primary); color: var(--kb-on-primary, #fff); border-radius: 999px; padding: 0 var(--kb-space-2); font-size: 0.8rem; margin-left: var(--kb-space-2); }
  .notes { white-space: pre-wrap; font-family: inherit; background: var(--kb-surface-raised); padding: var(--kb-space-3); border-radius: var(--kb-radius, 6px); max-height: 20rem; overflow: auto; }
  .items { list-style: none; padding: 0; margin: 0 0 var(--kb-space-4); display: flex; flex-direction: column; gap: var(--kb-space-3); }
  .grow { flex: 1; min-width: 0; }
  .small { font-size: 0.85rem; }
  .mono { font-family: ui-monospace, monospace; overflow-wrap: anywhere; }
  .actions { margin-bottom: var(--kb-space-5); }
  .stack { display: flex; flex-direction: column; gap: var(--kb-space-3); }
  textarea { font-family: ui-monospace, monospace; }
  label.inline { flex-direction: row; align-items: center; gap: var(--kb-space-2); }
  section { margin-bottom: var(--kb-space-5); }
</style>
