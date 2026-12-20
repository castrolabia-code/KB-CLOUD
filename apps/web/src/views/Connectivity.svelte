<script lang="ts">
  // Remote connectivity (ADR-0020, ADR-0021): how devices reach this server from
  // home and from outside, what is missing, and who is connected. It only reads
  // the server's state; the one setting is the public URL of a tunnel the user
  // created elsewhere. Firewall rules are added from the Admin app on the server PC.
  import { onMount } from "svelte";
  import { del, get, post, put, type Connectivity, type DirectConnection, type RemoteCheck, type RouterInfo } from "../lib/api";
  import { t, tError } from "../lib/i18n.svelte";
  import { dateTime, duration } from "../lib/format";
  import QrCode from "../lib/QrCode.svelte";

  let c = $state<Connectivity | null>(null);
  let error = $state("");
  let notice = $state("");
  let publicUrl = $state("");
  let busy = $state(false);
  let copied = $state("");
  // Direct connection (ADR-0039): the user's router forwards a port here; no third party.
  let directAddress = $state("");
  let directPort = $state(0);
  let directEnabled = $state(false);
  let routerMsg = $state("");
  let routerClass = $state("info");
  let detecting = $state(false);

  async function load(refresh = false) {
    try {
      c = await get<Connectivity>("/admin/connectivity" + (refresh ? "?refresh=1" : ""));
      publicUrl = c.remote.publicUrl ?? "";
      if (!directTouched) {
        directAddress = c.direct.address ?? "";
        directPort = c.direct.port;
        directEnabled = c.direct.enabled;
      }
      error = "";
    } catch (e) { error = tError(e); }
  }

  let directTouched = false;

  async function detectRouter() {
    detecting = true;
    routerMsg = "";
    try {
      const r = await get<RouterInfo>("/admin/connectivity/router");
      if (r.address) {
        routerMsg = t("connectivity.direct.router." + r.kind, { address: r.address });
        routerClass = r.kind === "public" ? "ok" : "bad";
        if (r.kind === "public") { directAddress = r.address; directTouched = true; }
      } else {
        routerMsg = t("connectivity.direct.router." + (r.error ?? "no_answer"));
        routerClass = "warn";
      }
    } catch (err) { error = tError(err); } finally { detecting = false; }
  }

  async function saveDirect(e: SubmitEvent) {
    e.preventDefault();
    if (directEnabled && !c?.direct.enabled && !confirm(t("connectivity.direct.enableConfirm"))) return;
    busy = true;
    try {
      const port = directPort && directPort !== c?.server.port ? directPort : 0;
      await put<DirectConnection>("/admin/connectivity/direct", { enabled: directEnabled, address: directAddress.trim(), port });
      notice = t("connectivity.direct.saved");
      directTouched = false;
      await load();
    } catch (err) { error = tError(err); } finally { busy = false; }
  }

  // The router's page is usually the first address of the home network (x.x.x.1).
  let routerPage = $derived.by(() => {
    const a = c?.lan.addresses[0]?.address;
    return a ? "http://" + a.split(".").slice(0, 3).join(".") + ".1" : "http://192.168.1.1";
  });

  async function savePublicUrl(e: SubmitEvent) {
    e.preventDefault();
    busy = true;
    try {
      await put("/admin/connectivity/public-url", { publicUrl: publicUrl.trim() });
      notice = t("connectivity.remote.saved");
      await load();
    } catch (err) { error = tError(err); } finally { busy = false; }
  }

  async function check() {
    busy = true;
    try {
      const r = await post<RemoteCheck>("/admin/connectivity/check");
      notice = r.status === "ok" ? t("connectivity.diag.publicUrlOk") : t("connectivity.diag.publicUrl." + r.error);
      await load();
    } catch (err) { error = tError(err); } finally { busy = false; }
  }

  async function revoke(id: string, device: string) {
    if (!confirm(t("web.sessions.confirmRevoke", { device }))) return;
    try { await del(`/admin/sessions/${id}`); await load(); } catch (err) { error = tError(err); }
  }

  async function copy(text: string) {
    try { await navigator.clipboard.writeText(text); copied = text; } catch { copied = ""; }
  }

  // Remote access works when at least one way in from outside is ready.
  let remoteState = $derived.by(() => {
    if (!c) return "unknown";
    const vpnReady = c.vpn.addresses.length > 0 && c.vpn.firewallRule !== false;
    const domainReady = c.remote.publicUrl != null && c.remote.lastCheck?.status === "ok";
    const directReady = c.direct.enabled && c.direct.firewallRule !== false;
    if (vpnReady || domainReady) return "ok";
    // The router port cannot be checked from inside the house: only a device that came in from outside proves it.
    if (directReady) return c.devices.some((d) => d.via === "internet") ? "ok" : "untested";
    if (c.vpn.addresses.length > 0 || c.remote.publicUrl || c.direct.enabled) return "warn";
    return "off";
  });

  let steps = $derived.by(() => {
    if (!c) return [];
    const ts = c.vpn.tailscale;
    return [
      { key: "connectivity.wizard.s1", done: ts.installed },
      { key: "connectivity.wizard.s2", done: ts.backendState === "Running" || c.vpn.addresses.length > 0 },
      { key: "connectivity.wizard.s3", done: c.vpn.firewallRule === true },
      { key: "connectivity.wizard.s4", done: c.devices.some((d) => d.via === "vpn") },
      { key: "connectivity.wizard.s5", done: false },
    ];
  });

  const statusClass = (s: string) => (s === "ok" ? "ok" : s === "warn" ? "warn" : s === "error" ? "bad" : "info");

  onMount(() => {
    load();
    const timer = setInterval(() => load(), 30_000);
    return () => clearInterval(timer);
  });
</script>

<h1>{t("web.nav.connectivity")}</h1>
{#if error}<p class="alert bad" role="alert">{error}</p>{/if}
{#if notice}<p class="alert info" role="status">{notice}</p>{/if}

{#if c}
  <section class="card summary" aria-labelledby="st">
    <h2 id="st">{t("connectivity.status.title")}</h2>
    <p>
      <span class="badge ok">{t("connectivity.status.online")}</span>
      {c.server.serverName} · {t("connectivity.status.version", { version: c.server.version })} ·
      {t("connectivity.status.uptime", { time: duration(c.server.uptimeS) ?? "" })}
    </p>
    <p>
      <span class={"badge " + statusClass(remoteState === "off" || remoteState === "untested" ? "warn" : remoteState)}>{t("connectivity.remote.state." + remoteState)}</span>
      {#if remoteState !== "unknown"}{t("connectivity.remote.stateHint." + remoteState)}{/if}
    </p>
    <p class="muted small">{t("connectivity.status.fingerprint")} <code>{c.server.fingerprint}</code></p>
    <button type="button" class="small" onclick={() => load(true)}>{t("admin.access.refresh")}</button>
  </section>

  <section class="card direct" aria-labelledby="direct">
    <h2 id="direct">{t("connectivity.direct.title")}</h2>
    <p>{t("connectivity.direct.intro")}</p>
    {#if c.direct.url}
      <p><strong>{t("connectivity.direct.url")}</strong> <code>{c.direct.url}</code>
        <button type="button" class="small" onclick={() => copy(c!.direct.url!)}>{copied === c.direct.url ? t("access.copied") : t("access.copy")}</button></p>
      <p class="muted small">{t("connectivity.direct.browser")}</p>
    {/if}
    {#if c.direct.firewallRule === true}<p class="small ok">{t("connectivity.direct.firewallOk")}</p>
    {:else if c.direct.firewallRule === false}<p class="alert warn">{t("connectivity.direct.firewallMissing")}</p>{/if}
    <p><button type="button" disabled={detecting} onclick={detectRouter}>{detecting ? t("connectivity.direct.detecting") : t("connectivity.direct.detect")}</button></p>
    {#if routerMsg}<p class={"alert " + routerClass} role="status">{routerMsg}</p>{/if}
    <form class="inline" onsubmit={saveDirect}>
      <label>{t("connectivity.direct.address")}
        <input type="text" bind:value={directAddress} oninput={() => (directTouched = true)} placeholder="181.45.10.20" autocomplete="off" spellcheck="false" />
      </label>
      <label>{t("connectivity.direct.port")}
        <input type="number" min="1" max="65535" bind:value={directPort} oninput={() => (directTouched = true)} />
      </label>
      <label class="check"><input type="checkbox" bind:checked={directEnabled} onchange={() => (directTouched = true)} /> {t("connectivity.direct.enable")}</label>
      <button type="submit" disabled={busy}>{t("connectivity.direct.save")}</button>
    </form>
    <h3>{t("connectivity.direct.stepsTitle")}</h3>
    <ol class="steps">
      <li>{t("connectivity.direct.s1", { router: routerPage, port: c.direct.port, lan: c.lan.addresses[0]?.address ?? "?", serverPort: c.server.port })}
        <br /><span class="muted small">{t("connectivity.direct.s1fixed", { lan: c.lan.addresses[0]?.address ?? "?" })}</span></li>
      <li class={c.direct.firewallRule === true ? "done" : ""}>{#if c.direct.firewallRule === true}<span class="badge ok">✓</span>{/if} {t("connectivity.direct.s2")}</li>
      <li class={c.direct.enabled ? "done" : ""}>{#if c.direct.enabled}<span class="badge ok">✓</span>{/if} {t("connectivity.direct.s3")}</li>
      <li>{t("connectivity.direct.s4")}</li>
      <li>{t("connectivity.direct.s5")}</li>
      <li class={c.devices.some((d) => d.via === "internet") ? "done" : ""}>{#if c.devices.some((d) => d.via === "internet")}<span class="badge ok">✓</span>{/if} {t("connectivity.direct.s6")}</li>
    </ol>
    <p class="muted small">{t("connectivity.direct.ipChanges")}</p>
  </section>

  <div class="cols">
    <section class="card" aria-labelledby="lan">
      <h2 id="lan">{t("connectivity.lan.title")}</h2>
      {#if c.lan.addresses.length === 0}<p class="muted">{t("access.none")}</p>{/if}
      <ul class="urls">
        {#each c.lan.addresses as a (a.url)}
          <li><code>{a.url}</code> <button type="button" class="small" onclick={() => copy(a.url)}>{copied === a.url ? t("access.copied") : t("access.copy")}</button> <span class="muted small">{a.interface}</span></li>
        {/each}
      </ul>
    </section>

    <section class="card" aria-labelledby="vpn">
      <h2 id="vpn">{t("connectivity.vpn.title")}</h2>
      <p class="muted small">
        {#if !c.vpn.tailscale.installed}{t("connectivity.vpn.notInstalled")}
        {:else}{t("connectivity.vpn.state", { state: c.vpn.tailscale.backendState ?? t("common.unavailable") })}{/if}
      </p>
      <ul class="urls">
        {#if c.vpn.tailscale.dnsName}
          {@const u = `https://${c.vpn.tailscale.dnsName}:${c.server.port}/`}
          <li><code>{u}</code> <button type="button" class="small" onclick={() => copy(u)}>{copied === u ? t("access.copied") : t("access.copy")}</button> <span class="muted small">{t("connectivity.vpn.name")}</span></li>
        {/if}
        {#each c.vpn.addresses as a (a.url)}
          <li><code>{a.url}</code> <button type="button" class="small" onclick={() => copy(a.url)}>{copied === a.url ? t("access.copied") : t("access.copy")}</button> <span class="muted small">{a.interface}</span></li>
        {/each}
      </ul>
      {#if c.vpn.firewallRule === true}<p class="muted small">{t("access.remoteFirewallOk")}</p>
      {:else if c.vpn.firewallRule === false && c.vpn.addresses.length > 0}<p class="alert warn">{t("access.remoteFirewallMissing")} {t("access.remoteFirewallHowTo")}</p>{/if}
    </section>

    <section class="card" aria-labelledby="dom">
      <h2 id="dom">{t("connectivity.remote.title")}</h2>
      <p class="muted small">{t("connectivity.remote.hint")}</p>
      <form class="inline" onsubmit={savePublicUrl}>
        <label>{t("connectivity.remote.url")}
          <input type="url" bind:value={publicUrl} placeholder="https://nube.example.com" inputmode="url" autocomplete="off" />
        </label>
        <button type="submit" disabled={busy}>{t("connectivity.remote.save")}</button>
        {#if c.remote.publicUrl}<button type="button" disabled={busy} onclick={check}>{t("connectivity.remote.check")}</button>{/if}
      </form>
      {#if c.remote.lastCheck}
        <p class={"small " + statusClass(c.remote.lastCheck.status === "ok" ? "ok" : "error")}>
          {c.remote.lastCheck.status === "ok" ? t("connectivity.diag.publicUrlOk") : t("connectivity.diag.publicUrl." + c.remote.lastCheck.error)}
          · {dateTime(c.remote.lastCheck.checkedAt)}
          {#if c.remote.lastCheck.detail}<br /><span class="muted">{c.remote.lastCheck.detail}</span>{/if}
        </p>
      {/if}
      <p class="muted small">{t("connectivity.remote.limits")}</p>
    </section>
  </div>

  <section class="card pair" aria-labelledby="pair">
    <h2 id="pair">{t("connectivity.pair.title")}</h2>
    <div class="pairgrid">
      <QrCode value={c.pairingLink} label={t("connectivity.pair.qrLabel")} size={240} />
      <div>
        <p>{t("connectivity.pair.hint")}</p>
        <p class="muted small">{t("connectivity.pair.noSecret")}</p>
        <button type="button" class="small" onclick={() => copy(c!.pairingLink)}>{copied === c.pairingLink ? t("access.copied") : t("connectivity.pair.copy")}</button>
      </div>
    </div>
  </section>

  <section class="card" aria-labelledby="diag">
    <h2 id="diag">{t("connectivity.diag.title")}</h2>
    <ul class="diag">
      {#each c.diagnostics as d (d.id + d.key)}
        <li><span class={"badge " + statusClass(d.status)}>{t("connectivity.level." + d.status)}</span> {t(d.key, { detail: d.detail ?? "" })}</li>
      {/each}
    </ul>
  </section>

  <section class="card table-wrap" aria-labelledby="dev">
    <h2 id="dev">{t("connectivity.devices.title")}</h2>
    <table>
      <thead><tr><th>{t("web.sessions.user")}</th><th>{t("web.sessions.device")}</th><th>{t("connectivity.devices.via")}</th><th>{t("web.sessions.lastUsed")}</th><th>{t("web.sessions.ip")}</th><th></th></tr></thead>
      <tbody>
        {#each c.devices as d (d.sessionId)}
          <tr>
            <td>{d.username}</td>
            <td>{d.deviceName} <span class="muted">({d.deviceKind})</span> {#if d.recent}<span class="badge ok">{t("connectivity.devices.active")}</span>{/if}</td>
            <td>{t("connectivity.via." + d.via)}</td>
            <td>{dateTime(d.lastUsedAt)}</td>
            <td>{d.lastIp ?? ""}</td>
            <td><button type="button" class="small" onclick={() => revoke(d.sessionId, d.deviceName)}>{t("web.sessions.revoke")}</button></td>
          </tr>
        {/each}
      </tbody>
    </table>
  </section>

  <section class="card" aria-labelledby="wiz">
    <h2 id="wiz">{t("connectivity.wizard.title")}</h2>
    <p class="muted">{t("connectivity.wizard.intro")}</p>
    <ol class="steps">
      {#each steps as s (s.key)}
        <li class={s.done ? "done" : ""}>{#if s.done}<span class="badge ok">✓</span>{/if} {t(s.key, { port: c.server.port })}</li>
      {/each}
    </ol>
    <p class="muted small">{t("connectivity.wizard.cloudflare")}</p>
  </section>
{:else if !error}
  <p class="muted" role="status">{t("common.loading")}</p>
{/if}

<style>
  .cols { display: grid; gap: var(--kb-space-3); grid-template-columns: repeat(auto-fit, minmax(300px, 1fr)); margin-bottom: var(--kb-space-3); }
  section.card { margin-bottom: var(--kb-space-3); }
  .urls { list-style: none; padding: 0; margin: var(--kb-space-2) 0; display: grid; gap: var(--kb-space-2); }
  .urls code { word-break: break-all; }
  .pairgrid { display: flex; gap: var(--kb-space-4); flex-wrap: wrap; align-items: flex-start; }
  .pairgrid > div { flex: 1 1 260px; }
  .diag { list-style: none; padding: 0; display: grid; gap: var(--kb-space-2); }
  .steps { display: grid; gap: var(--kb-space-2); }
  .steps li.done { color: var(--kb-text-muted); }
  .small { font-size: 0.85rem; }
  .direct form { flex-wrap: wrap; align-items: flex-end; }
  .direct input[type="number"] { width: 7rem; }
  .direct form label.check { display: flex; flex-direction: row; gap: var(--kb-space-2); align-items: center; padding-bottom: 0.5rem; }
</style>
