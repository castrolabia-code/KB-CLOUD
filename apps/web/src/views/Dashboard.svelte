<script lang="ts">
  import { onMount } from "svelte";
  import { get, type LanAccess, type ServerInfo, type StorageArea, type SystemMetrics } from "../lib/api";
  import { t, tError } from "../lib/i18n.svelte";
  import { bytes, dateTime, duration, fingerprint, percent } from "../lib/format";
  import { subscribeEvents } from "../lib/events";

  let info = $state<ServerInfo | null>(null);
  let m = $state<SystemMetrics | null>(null);
  let areas = $state<StorageArea[]>([]);
  let error = $state("");
  let access = $state<LanAccess | null>(null);
  let copied = $state("");

  async function copy(url: string) {
    try { await navigator.clipboard.writeText(url); copied = url; setTimeout(() => (copied = ""), 2500); } catch { /* clipboard needs a secure context; the address stays selectable */ }
  }

  const na = () => t("common.unavailable");

  async function refresh() {
    try {
      [m, areas] = await Promise.all([
        get<SystemMetrics>("/admin/system/metrics"),
        get<{ items: StorageArea[] }>("/admin/storage/areas").then((r) => r.items),
      ]);
      error = "";
    } catch (e) {
      error = tError(e);
    }
  }

  async function loadAreas() {
    try { areas = (await get<{ items: StorageArea[] }>("/admin/storage/areas")).items; } catch (e) { error = tError(e); }
  }

  // Live updates over SSE; polling every 5 s only while the stream is down.
  let live = $state(false);
  onMount(() => {
    get<ServerInfo>("/server/info").then((i) => (info = i)).catch((e) => (error = tError(e)));
    refresh();
    get<LanAccess>("/admin/system/access").then((a) => (access = a)).catch(() => (access = null));
    const stop = subscribeEvents(
      {
        metrics: (d) => { m = d as SystemMetrics; error = ""; },
        storage: () => void loadAreas(),
      },
      (v) => (live = v),
    );
    const id = setInterval(() => { if (!live && !document.hidden) refresh(); }, 5000);
    return () => { stop(); clearInterval(id); };
  });

  let counts = $derived(areas.reduce((acc, a) => ((acc[a.status] = (acc[a.status] ?? 0) + 1), acc), {} as Record<string, number>));
</script>

<div class="row title">
  <h1>{t("web.nav.dashboard")}</h1>
  <span class="spacer"></span>
  <span class="live" class:on={live} role="status">{live ? t("web.dashboard.live") : t("web.dashboard.polling")}</span>
</div>
{#if error}<p class="alert bad" role="alert">{error}</p>{/if}

<div class="stack">
  {#if info}
    <section class="card server">
      <div class="identity">
        <h2>{info.serverName}</h2>
        <p class="muted">{info.product} {info.version} · API {info.apiVersion}</p>
      </div>
      <div class="fp">
        <p class="eyebrow">{t("web.dashboard.fingerprint")}</p>
        <code>{fingerprint(info.spkiSha256)}</code>
        <p class="muted small">{t("web.dashboard.certExpiry", { date: dateTime(info.certificateExpiry) ?? na() })}</p>
      </div>
    </section>
  {/if}

  {#if access}
    {@const pub = access.addresses.filter((a) => a.network?.category === "public")}
    <section class="card access" aria-labelledby="access-title">
      <h2 id="access-title">{t("access.title")}</h2>
      {#if !access.allAddresses && access.addresses.length === 0}
        <p class="alert warn">{t("access.localOnly", { address: "127.0.0.1" })}</p>
      {:else if access.addresses.length === 0}
        <p class="muted">{t("access.none")}</p>
      {:else}
        <p class="muted">{t("access.hint")}</p>
        <ul class="urls">
          {#each access.addresses as a (a.url)}
            <li>
              <code class="url">{a.url}</code>
              <button type="button" class="small" onclick={() => copy(a.url)}>{copied === a.url ? t("access.copied") : t("access.copy")}</button>
              <span class="muted small">{a.interface}{#if a.network}{" · "}{t("access.network", { name: a.network.name, category: t("access.category." + a.network.category) })}{/if}</span>
            </li>
          {/each}
        </ul>
        {#each pub as a (a.url)}
          <p class="alert warn" role="alert">{t("access.publicWarning", { name: a.network?.name ?? a.interface })}</p>
        {/each}
        {#if access.firewallRule === true}
          <p class="muted small">{t("access.firewallOk")}</p>
        {:else if access.firewallRule === false}
          <p class="alert warn">{t("access.firewallMissing")} {t("access.firewallHowTo")}</p>
        {/if}
        <p class="muted small">{t("access.certHint")}</p>
      {/if}
      <h3>{t("access.remoteTitle")}</h3>
      <p class="small"><a href="#/connectivity">{t("connectivity.open")}</a></p>
      {#if access.vpnAddresses.length === 0}
        <p class="muted">{t("access.remoteNone")}</p>
      {:else}
        <p class="muted">{t("access.remoteHint")}</p>
        <ul class="urls">
          {#each access.vpnAddresses as a (a.url)}
            <li>
              <code class="url">{a.url}</code>
              <button type="button" class="small" onclick={() => copy(a.url)}>{copied === a.url ? t("access.copied") : t("access.copy")}</button>
              <span class="muted small">{a.interface}</span>
            </li>
          {/each}
        </ul>
        {#if access.vpnFirewallRule === true}
          <p class="muted small">{t("access.remoteFirewallOk")}</p>
        {:else if access.vpnFirewallRule === false}
          <p class="alert warn">{t("access.remoteFirewallMissing")} {t("access.remoteFirewallHowTo")}</p>
        {/if}
        <p class="muted small">{t("access.remote2fa")}</p>
      {/if}
    </section>
  {/if}

  {#if m}
    <section class="grid" aria-live="polite">
      <div class="card">
        <h3>{t("web.dashboard.cpu")}</h3>
        <div class="stat">{percent(m.cpuPercent) ?? na()}</div>
        {#if m.cpuPercent != null}<meter min="0" max="100" low="70" high="90" optimum="0" value={m.cpuPercent}></meter>{/if}
      </div>
      <div class="card">
        <h3>{t("web.dashboard.memory")}</h3>
        {#if m.memory}
          <div class="stat">{bytes(m.memory.usedBytes)}</div>
          <p class="muted">{t("web.dashboard.ofTotal", { total: bytes(m.memory.totalBytes) ?? "" })}</p>
          <meter min="0" max={m.memory.totalBytes} low={m.memory.totalBytes * 0.75} high={m.memory.totalBytes * 0.9} optimum="0" value={m.memory.usedBytes}></meter>
        {:else}<div class="stat">{na()}</div>{/if}
      </div>
      <div class="card">
        <h3>{t("web.dashboard.engine")}</h3>
        <div class="stat">{bytes(m.process.residentBytes) ?? na()}</div>
        <p class="muted">{t("web.dashboard.engineHint")}</p>
      </div>
      <div class="card">
        <h3>{t("web.dashboard.dataDisk")}</h3>
        {#if m.dataDirDisk}
          <div class="stat">{bytes(m.dataDirDisk.freeBytes)}</div>
          <p class="muted">{t("web.dashboard.freeOf", { total: bytes(m.dataDirDisk.totalBytes) ?? "" })}</p>
        {:else}<div class="stat">{na()}</div>{/if}
      </div>
      <div class="card">
        <h3>{t("web.dashboard.diskIO")}</h3>
        {#if m.dataDirIO}
          {@const rd = t("web.dashboard.diskRead", { value: bytes(m.dataDirIO.readBytesPerSec) ?? "" })}
          {@const wr = t("web.dashboard.diskWrite", { value: bytes(m.dataDirIO.writeBytesPerSec) ?? "" })}
          <div class="stat" title={rd}><span class="tag" aria-hidden="true">{t("web.dashboard.diskReadShort")}</span><span class="sr">{rd}</span><span aria-hidden="true">{bytes(m.dataDirIO.readBytesPerSec)}/s</span></div>
          <p class="muted" title={wr}><span aria-hidden="true">{t("web.dashboard.diskWriteShort")} {bytes(m.dataDirIO.writeBytesPerSec)}/s</span><span class="sr">{wr}</span></p>
          {#if m.dataDirIO.busyPercent != null}
            <p class="muted small">{t("web.dashboard.diskBusy", { value: percent(m.dataDirIO.busyPercent) ?? "" })}</p>
            <meter min="0" max="100" low="60" high="85" optimum="0" value={m.dataDirIO.busyPercent}></meter>
          {/if}
        {:else}<div class="stat">{na()}</div>{/if}
      </div>
      <div class="card">
        <h3>{t("web.dashboard.uptime")}</h3>
        <div class="stat">{duration(m.serverUptimeS)}</div>
        <p class="muted">{t("web.dashboard.hostUptime", { value: duration(m.hostUptimeS) ?? na() })}</p>
      </div>
      <div class="card">
        <h3>{t("web.dashboard.network")}</h3>
        {#if m.network}
          <!-- Arrows for the eye, full words for screen readers and on hover. -->
          {@const rx = t("web.dashboard.networkRx", { value: bytes(m.network.rxBytesPerSec) ?? "" })}
          {@const tx = t("web.dashboard.networkTx", { value: bytes(m.network.txBytesPerSec) ?? "" })}
          <div class="stat" title={rx}><span class="dir" aria-hidden="true">↓</span><span class="sr">{rx}</span><span aria-hidden="true">{bytes(m.network.rxBytesPerSec)}/s</span></div>
          <p class="muted" title={tx}><span aria-hidden="true">↑ {bytes(m.network.txBytesPerSec)}/s</span><span class="sr">{tx}</span></p>
          <p class="muted">{t("web.dashboard.networkAdapters", { count: m.network.adapters })}</p>
        {:else}<div class="stat">{na()}</div>{/if}
      </div>
      <div class="card">
        <h3>{t("web.dashboard.sensors")}</h3>
        <p class="muted">{t("web.dashboard.sensorsUnavailable")}</p>
      </div>
    </section>
  {/if}

  <section class="card">
    <div class="row"><h2>{t("web.nav.storage")}</h2><span class="spacer"></span><a href="#/storage">{t("web.dashboard.manage")}</a></div>
    {#if areas.length === 0}
      <p class="muted">{t("web.storage.empty")}</p>
    {:else}
      <div class="row">
        {#each Object.entries(counts) as [status, n] (status)}
          <span class="badge {status === 'available' ? 'ok' : status === 'disabled' ? 'info' : 'bad'}">{t("storage.status." + status)}: {n}</span>
        {/each}
      </div>
    {/if}
  </section>
</div>

<style>
  .server { display: grid; grid-template-columns: minmax(180px, 1fr) minmax(0, 2fr); gap: var(--kb-space-5); align-items: start; }
  .server h2 { font-size: 1.25rem; font-weight: 500; letter-spacing: 0.02em; margin-bottom: var(--kb-space-1); }
  .server p { margin: 0; }
  .fp { border-left: 2px solid var(--kb-primary); padding-left: var(--kb-space-4); display: flex; flex-direction: column; gap: var(--kb-space-2); }
  .fp code { font-size: 0.85rem; color: var(--kb-text); letter-spacing: 0.02em; }
  .small { font-size: 0.8rem; }
  .access h2 { margin-bottom: var(--kb-space-2); }
  .access p { margin: var(--kb-space-2) 0 0; }
  .urls { list-style: none; padding: 0; margin: var(--kb-space-3) 0 0; display: flex; flex-direction: column; gap: var(--kb-space-2); }
  .urls li { display: flex; flex-wrap: wrap; align-items: center; gap: var(--kb-space-3); }
  .url { font-size: 1.05rem; color: var(--kb-text); user-select: all; }
  .title h1 { margin: 0; }
  .title { margin-bottom: var(--kb-space-4); }
  .live { font-size: 0.72rem; letter-spacing: 0.14em; text-transform: uppercase; color: var(--kb-text-muted); display: inline-flex; align-items: center; gap: var(--kb-space-2); }
  .live::before { content: ""; width: 7px; height: 7px; border-radius: 50%; background: var(--kb-border-strong); }
  .live.on::before { background: var(--kb-success); }
  .sr { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }
  .tag { font-size: 0.7rem; font-weight: 600; letter-spacing: 0.12em; text-transform: uppercase; color: var(--kb-steel); margin-right: 0.5em; vertical-align: middle; }
  .dir { color: var(--kb-steel); margin-right: 0.25em; font-weight: 400; }
  @media (max-width: 760px) { .server { grid-template-columns: 1fr; } }
</style>
