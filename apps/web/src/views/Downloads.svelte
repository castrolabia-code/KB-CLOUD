<script lang="ts">
  // Download centre (ADR-0032): the server downloads into the user's folders.
  import { onMount } from "svelte";
  import { del, get, patch, post, type FileRoot } from "../lib/api";
  import { t, tError } from "../lib/i18n.svelte";
  import { bytes, dateTime } from "../lib/format";

  interface Download {
    id: string; areaId: string; path: string; name: string; url: string; priority: number;
    state: "queued" | "running" | "paused" | "done" | "failed" | "cancelled";
    size: number | null; received: number; sha256: string | null; speedLimit: number; attempts: number; nextTryAt: string | null;
    error: string | null; errorDetail: string | null; resultName: string | null; createdAt: string; finishedAt: string | null; bytesPerSec: number | null;
  }
  interface DownloadList { items: Download[]; maxActive: number; maxAttempts: number; allowPrivateNetworks: boolean }

  let list = $state<DownloadList | null>(null);
  let roots = $state<FileRoot[]>([]);
  let error = $state("");
  let notice = $state("");
  let busy = $state(false);
  let url = $state("");
  let rootIdx = $state(0);
  let folder = $state("");
  let name = $state("");
  let sha = $state("");
  let priority = $state(0);
  let limitMiB = $state(0);
  let showMore = $state(false);

  const unfinished = (d: Download) => d.state === "queued" || d.state === "running" || d.state === "paused";
  let queue = $derived(list?.items.filter(unfinished) ?? []);
  let log = $derived(list?.items.filter((d) => !unfinished(d)) ?? []);
  let writable = $derived(roots.filter((r) => r.access === "write" && r.status === "available"));

  async function load() {
    try { list = await get<DownloadList>("/files/downloads"); }
    catch (e) { error = tError(e); }
  }

  async function add(e: SubmitEvent) {
    e.preventDefault();
    const r = writable[rootIdx];
    if (!r) return;
    busy = true; error = ""; notice = "";
    const sub = folder.trim().replace(/^\/+|\/+$/g, "");
    try {
      await post("/files/downloads", {
        url: url.trim(), areaId: r.areaId, path: [r.path, sub].filter(Boolean).join("/"),
        name: name.trim(), sha256: sha.trim(), priority, speedLimit: Math.round(limitMiB * 1024 * 1024),
      });
      url = ""; name = ""; sha = "";
      notice = t("web.downloads.queued");
      await load();
    } catch (e) { error = tError(e); }
    finally { busy = false; }
  }

  async function act(f: () => Promise<unknown>) {
    busy = true; error = ""; notice = "";
    try { await f(); await load(); }
    catch (e) { error = tError(e); }
    finally { busy = false; }
  }
  const op = (d: Download, what: string) => act(() => post(`/files/downloads/${encodeURIComponent(d.id)}/${what}`));
  const setPriority = (d: Download, p: number) => act(() => patch(`/files/downloads/${encodeURIComponent(d.id)}`, { priority: p }));
  function cancel(d: Download) { if (confirm(t("web.downloads.confirmCancel"))) void op(d, "cancel"); }
  const remove = (d: Download) => act(() => del(`/files/downloads/${encodeURIComponent(d.id)}`));
  const clear = () => act(() => del("/files/downloads"));

  function pct(d: Download) { return d.size ? Math.min(100, Math.floor((d.received / d.size) * 100)) : null; }
  function host(u: string) { try { return new URL(u).host; } catch { return u; } }
  function where(d: Download) {
    const r = roots.find((x) => x.areaId === d.areaId);
    return `${r?.areaName ?? ""}/${d.path}`;
  }
  function errText(d: Download) {
    if (!d.error) return "";
    const base = t("web.downloads.err." + d.error);
    return d.error === "http_status" && d.errorDetail ? `${base} (HTTP ${d.errorDetail})` : base;
  }
  function stateText(d: Download) {
    if (d.state === "queued" && d.nextTryAt) return t("web.downloads.retrying", { n: d.attempts, max: list?.maxAttempts ?? 5 });
    return t("web.downloads.state." + d.state);
  }

  onMount(() => {
    void load();
    get<{ items: FileRoot[] }>("/files/roots").then((r) => (roots = r.items), (e) => (error = tError(e)));
    const timer = setInterval(() => { if (!busy && document.visibilityState === "visible") void load(); }, 2000);
    return () => clearInterval(timer);
  });
</script>

<h1>{t("web.nav.downloads")}</h1>
<p class="muted">{t("web.downloads.intro")}</p>
{#if error}<p class="alert bad" role="alert">{error}</p>{/if}
{#if notice}<p class="alert ok" role="status">{notice}</p>{/if}

<section class="card">
  <h2>{t("web.downloads.new")}</h2>
  {#if writable.length === 0}
    <p class="muted">{t("web.downloads.noFolder")}</p>
  {:else}
    <form class="grid" onsubmit={add}>
      <label class="full">{t("web.downloads.url")}<input type="url" required maxlength="2048" placeholder="https://" bind:value={url} /></label>
      <label>{t("web.downloads.area")}
        <select bind:value={rootIdx}>{#each writable as r, i (r.areaId + r.path)}<option value={i}>{r.name}</option>{/each}</select>
      </label>
      <label>{t("web.downloads.folder")}<input bind:value={folder} placeholder={t("web.downloads.folderHint")} /></label>
      <label>{t("web.downloads.priority")}
        <select bind:value={priority}>
          <option value={1}>{t("web.downloads.prio.1")}</option><option value={0}>{t("web.downloads.prio.0")}</option><option value={-1}>{t("web.downloads.prio.-1")}</option>
        </select>
      </label>
      {#if showMore}
        <label>{t("web.downloads.name")}<input bind:value={name} placeholder={t("web.downloads.nameHint")} /></label>
        <label>{t("web.downloads.limit")}<input type="number" min="0" step="0.1" bind:value={limitMiB} /></label>
        <label class="full">{t("web.downloads.sha256")}<input bind:value={sha} pattern={"[0-9a-fA-F]{64}"} placeholder={t("web.downloads.sha256Hint")} /></label>
      {/if}
      <div class="full row end">
        <button type="button" class="small" onclick={() => (showMore = !showMore)}>{showMore ? t("web.downloads.less") : t("web.downloads.more")}</button>
        <button class="primary" disabled={busy}>{t("web.downloads.add")}</button>
      </div>
    </form>
    <p class="muted small">{list?.allowPrivateNetworks ? t("web.downloads.safetyLan") : t("web.downloads.safety")}</p>
  {/if}
</section>

<section class="card">
  <h2>{t("web.downloads.queue")}</h2>
  {#if !list}
    <p class="muted" role="status">{t("common.loading")}</p>
  {:else if queue.length === 0}
    <p class="muted">{t("web.downloads.empty")}</p>
  {:else}
    <ul class="items">
      {#each queue as d (d.id)}
        <li>
          <div class="row">
            <strong class="grow ellipsis" title={d.url}>{d.name || host(d.url)}</strong>
            <span class="muted">{stateText(d)}</span>
          </div>
          <div class="muted small ellipsis" title={d.url}>{d.url} → {where(d)}</div>
          {#if d.state === "running" || d.received > 0}
            <progress max="100" value={pct(d) ?? undefined}></progress>
            <div class="muted small">{t("web.downloads.progress", { got: bytes(d.received) ?? "", total: bytes(d.size) ?? "?" })}
              {#if d.state === "running" && d.bytesPerSec}· {t("web.downloads.speed", { speed: bytes(d.bytesPerSec) ?? "" })}{/if}
              {#if d.speedLimit}· {t("web.downloads.limited", { speed: bytes(d.speedLimit) ?? "" })}{/if}</div>
          {/if}
          {#if d.error}<div class="bad small">{errText(d)}</div>{/if}
          <div class="row end">
            <label class="inline">{t("web.downloads.priority")}
              <select value={d.priority} disabled={busy} onchange={(e) => setPriority(d, Number(e.currentTarget.value))}>
                <option value={1}>{t("web.downloads.prio.1")}</option><option value={0}>{t("web.downloads.prio.0")}</option><option value={-1}>{t("web.downloads.prio.-1")}</option>
              </select></label>
            {#if d.state === "paused"}<button class="small primary" disabled={busy} onclick={() => op(d, "resume")}>{t("web.downloads.resume")}</button>
            {:else}<button class="small" disabled={busy} onclick={() => op(d, "pause")}>{t("web.downloads.pause")}</button>{/if}
            <button class="small danger" disabled={busy} onclick={() => cancel(d)}>{t("web.downloads.cancel")}</button>
          </div>
        </li>
      {/each}
    </ul>
  {/if}
</section>

<section class="card">
  <div class="row"><h2 class="grow">{t("web.downloads.log")}</h2>
    {#if log.length}<button class="small" disabled={busy} onclick={clear}>{t("web.downloads.clear")}</button>{/if}</div>
  {#if log.length === 0}
    <p class="muted">{t("web.downloads.logEmpty")}</p>
  {:else}
    <div class="table-wrap"><table>
      <thead><tr><th>{t("web.downloads.file")}</th><th>{t("web.downloads.result")}</th><th class="num">{t("web.downloads.size")}</th><th>{t("web.downloads.when")}</th><th></th></tr></thead>
      <tbody>
        {#each log as d (d.id)}
          <tr>
            <td><div class="ellipsis" title={d.url}>{d.resultName ?? (d.name || host(d.url))}</div><div class="muted small">{where(d)}</div></td>
            <td>{#if d.state === "done"}<span class="ok">{t("web.downloads.state.done")}</span>{#if d.sha256} · {t("web.downloads.verified")}{/if}
              {:else if d.state === "failed"}<span class="bad">{errText(d)}</span>
              {:else}<span class="muted">{t("web.downloads.state." + d.state)}</span>{/if}</td>
            <td class="num">{bytes(d.size)}</td>
            <td>{dateTime(d.finishedAt)}</td>
            <td><div class="row end">
              {#if d.state === "failed"}<button class="small" disabled={busy} onclick={() => op(d, "resume")}>{t("web.downloads.retry")}</button>{/if}
              <button class="small" disabled={busy} onclick={() => remove(d)}>{t("web.downloads.remove")}</button>
            </div></td>
          </tr>
        {/each}
      </tbody>
    </table></div>
  {/if}
</section>

<style>
  .grid { display: grid; grid-template-columns: repeat(3, 1fr); gap: var(--kb-space-3); }
  .full { grid-column: 1 / -1; }
  .items { list-style: none; padding: 0; margin: 0; display: flex; flex-direction: column; gap: var(--kb-space-4); }
  .items li { border-bottom: 1px solid var(--kb-border); padding-bottom: var(--kb-space-3); display: flex; flex-direction: column; gap: var(--kb-space-1); }
  .grow { flex: 1; min-width: 0; }
  .ellipsis { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; max-width: 100%; }
  progress { width: 100%; }
  .small { font-size: 0.85rem; }
  .ok { color: var(--kb-ok, #3fa66b); } .bad { color: var(--kb-danger, #d0504a); }
  label.inline { flex-direction: row; align-items: center; gap: var(--kb-space-2); }
  section { margin-bottom: var(--kb-space-5); }
  @media (max-width: 700px) { .grid { grid-template-columns: 1fr; } }
</style>
