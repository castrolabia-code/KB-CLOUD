<script lang="ts">
  import { onMount } from "svelte";
  import { del, get, post, type Session, type User } from "../lib/api";
  import { t, tError } from "../lib/i18n.svelte";
  import { dateTime } from "../lib/format";
  import QrCode from "../lib/QrCode.svelte";

  let { me = $bindable() }: { me: User } = $props();

  let error = $state("");
  let notice = $state("");
  let busy = $state(false);
  let sessions = $state<Session[]>([]);

  let pw = $state({ current: "", next: "", repeat: "" });
  let totp = $state<{ secret: string; otpauthUri: string } | null>(null);
  let totpCode = $state("");
  let recoveryCodes = $state<string[]>([]);
  let disablePw = $state("");

  async function loadSessions() {
    try { sessions = (await get<{ items: Session[] }>("/auth/sessions")).items; } catch (e) { error = tError(e); }
  }
  async function reloadMe() { me = (await get<{ user: User }>("/auth/me")).user; }

  async function run(f: () => Promise<unknown>, ok?: string) {
    busy = true; error = ""; notice = "";
    try { await f(); if (ok) notice = ok; return true; }
    catch (e) { error = tError(e); return false; }
    finally { busy = false; }
  }

  async function changePassword(e: SubmitEvent) {
    e.preventDefault();
    if (pw.next !== pw.repeat) { error = t("web.account.mismatch"); return; }
    const body = { currentPassword: pw.current, newPassword: pw.next };
    pw = { current: "", next: "", repeat: "" };
    if (await run(() => post("/auth/password", body), t("web.account.passwordChanged"))) await loadSessions();
  }

  async function confirmTotp(e: SubmitEvent) {
    e.preventDefault();
    await run(async () => {
      recoveryCodes = (await post<{ recoveryCodes: string[] }>("/auth/totp/confirm", { code: totpCode.trim() })).recoveryCodes;
      totp = null; totpCode = "";
      await reloadMe();
    }, t("web.account.totpEnabled"));
  }

  async function disableTotp(e: SubmitEvent) {
    e.preventDefault();
    const password = disablePw;
    disablePw = "";
    await run(async () => { await post("/auth/totp/disable", { password }); await reloadMe(); }, t("web.account.totpDisabled"));
  }

  function revoke(s: Session) {
    if (confirm(t("web.sessions.confirmRevoke", { device: s.deviceName }))) run(async () => { await del(`/auth/sessions/${s.id}`); await loadSessions(); });
  }

  const group = (s: string) => s.match(/.{1,4}/g)?.join(" ") ?? s;

  onMount(loadSessions);
</script>

<h1>{t("web.nav.account")}</h1>
{#if error}<p class="alert bad" role="alert">{error}</p>{/if}
{#if notice}<p class="alert ok" role="status">{notice}</p>{/if}

<div class="stack">
  <section class="card">
    <h2>{me.displayName}</h2>
    <p class="muted">{me.username} · {t("roles." + me.role)}</p>
    {#if me.role !== "admin"}<p class="muted">{t("web.account.filesSoon")}</p>{/if}
  </section>

  <section class="card">
    <h2>{t("web.account.changePassword")}</h2>
    <form class="inline" onsubmit={changePassword}>
      <label>{t("web.account.currentPassword")}<input type="password" bind:value={pw.current} autocomplete="current-password" required maxlength="256" /></label>
      <label>{t("web.users.newPassword")}<input type="password" bind:value={pw.next} autocomplete="new-password" required minlength="10" maxlength="256" /></label>
      <label>{t("web.account.repeatPassword")}<input type="password" bind:value={pw.repeat} autocomplete="new-password" required minlength="10" maxlength="256" /></label>
      <button class="primary" disabled={busy}>{t("web.account.changePassword")}</button>
    </form>
    <p class="muted">{t("web.users.passwordPolicy")} {t("web.account.otherSessionsClosed")}</p>
  </section>

  <section class="card">
    <h2>{t("web.account.twoStep")}</h2>
    {#if recoveryCodes.length}
      <div class="alert warn">
        <p><strong>{t("web.account.recoveryTitle")}</strong></p>
        <p>{t("web.account.recoveryHint")}</p>
        <ul class="codes">{#each recoveryCodes as c (c)}<li><code>{c}</code></li>{/each}</ul>
        <button onclick={() => (recoveryCodes = [])}>{t("web.account.recoverySaved")}</button>
      </div>
    {:else if me.totpEnabled}
      <p class="ok">{t("web.users.enabled")}</p>
      <form class="inline" onsubmit={disableTotp}>
        <label>{t("auth.password")}<input type="password" bind:value={disablePw} autocomplete="current-password" required maxlength="256" /></label>
        <button class="danger" disabled={busy}>{t("web.account.totpDisable")}</button>
      </form>
    {:else if totp}
      <ol class="stack steps">
        <li>{t("web.account.totpStepScan")}
          <div class="qr"><QrCode value={totp.otpauthUri} label={t("web.account.totpQrLabel")} /></div>
          {t("web.account.totpStep1")}<br /><code class="secret">{group(totp.secret)}</code></li>
        <li>{t("web.account.totpStep2")}</li>
      </ol>
      <form class="inline" onsubmit={confirmTotp}>
        <label>{t("auth.totpCode")}<input bind:value={totpCode} inputmode="numeric" autocomplete="one-time-code" required maxlength="8" /></label>
        <button class="primary" disabled={busy}>{t("web.account.totpConfirm")}</button>
        <button type="button" onclick={() => (totp = null)}>{t("common.cancel")}</button>
      </form>
    {:else}
      <p class="muted">{t("web.account.totpIntro")}</p>
      <button class="primary" disabled={busy} onclick={() => run(async () => { totp = await post("/auth/totp/setup"); })}>{t("web.account.totpStart")}</button>
    {/if}
  </section>

  <section class="card table-wrap">
    <h2>{t("auth.devices")}</h2>
    <table>
      <thead><tr><th>{t("web.sessions.device")}</th><th>{t("web.sessions.lastUsed")}</th><th>{t("web.sessions.ip")}</th><th></th></tr></thead>
      <tbody>
        {#each sessions as s (s.id)}
          <tr>
            <td>{s.deviceName} <span class="muted">({s.deviceKind})</span> {#if s.current}<span class="badge ok">{t("auth.thisDevice")}</span>{/if}</td>
            <td>{dateTime(s.lastUsedAt)}</td>
            <td><code>{s.lastIp ?? t("common.unavailable")}</code></td>
            <td>{#if !s.current}<button class="small danger" disabled={busy} onclick={() => revoke(s)}>{t("web.sessions.revoke")}</button>{/if}</td>
          </tr>
        {/each}
      </tbody>
    </table>
  </section>
</div>

<style>
  .codes { columns: 2; font-size: 1.05rem; }
  .secret { font-size: 1.1rem; letter-spacing: 0.05em; }
  .steps { padding-left: var(--kb-space-5); }
  .qr { margin: var(--kb-space-3) 0; }
</style>
