<script lang="ts">
  import { onMount } from "svelte";
  import { get, type ServerInfo, type StorageArea, type SystemMetrics } from "../lib/api";
  import { t, tError } from "../lib/i18n.svelte";
  import { bytes, dateTime, duration, fingerprint, percent } from "../lib/format";

  let info = $state<ServerInfo | null>(null);
  let m = $state<SystemMetrics | null>(null);
  let areas = $state<StorageArea[]>([]);
  let error = $state("");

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

  onMount(() => {
    get<ServerInfo>("/server/info").then((i) => (info = i)).catch((e) => (error = tError(e)));
    refresh();
    const id = setInterval(() => { if (!document.hidden) refresh(); }, 5000);
    return () => clearInterval(id);
  });

  let counts = $derived(areas.reduce((acc, a) => ((acc[a.status] = (acc[a.status] ?? 0) + 1), acc), {} as Record<string, number>));
</script>

<h1>{t("web.nav.dashboard")}</h1>
{#if error}<p class="alert bad" role="alert">{error}</p>{/if}

<div class="stack">
  {#if info}
    <section class="card">
      <h2>{info.serverName}</h2>
      <p class="muted">{info.product} {info.version} · API {info.apiVersion}</p>
      <p>{t("web.dashboard.fingerprint")}<br /><code>{fingerprint(info.spkiSha256)}</code></p>
      <p class="muted">{t("web.dashboard.certExpiry", { date: dateTime(info.certificateExpiry) ?? na() })}</p>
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
        <h3>{t("web.dashboard.uptime")}</h3>
        <div class="stat">{duration(m.serverUptimeS)}</div>
        <p class="muted">{t("web.dashboard.hostUptime", { value: duration(m.hostUptimeS) ?? na() })}</p>
      </div>
      <div class="card">
        <h3>{t("web.dashboard.network")}</h3>
        {#if m.network}
          <div class="stat">{t("web.dashboard.networkRx", { value: bytes(m.network.rxBytesPerSec) ?? "" })}</div>
          <p class="muted">{t("web.dashboard.networkTx", { value: bytes(m.network.txBytesPerSec) ?? "" })}</p>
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
