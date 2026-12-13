<script lang="ts">
  import { post, type BrowserSession, type User } from "../lib/api";
  import { t, tError } from "../lib/i18n.svelte";
  import logo from "$packages/design-system/assets/brand/kb-cloud-valhalla-logo.jpg";

  let { onSignedIn }: { onSignedIn: (u: User) => void } = $props();

  let username = $state("");
  let password = $state("");
  let code = $state("");
  let useRecovery = $state(false);
  let needCode = $state(false);
  let busy = $state(false);
  let error = $state("");

  function deviceName(): string {
    const ua = navigator.userAgent;
    const browser = /Edg\//.test(ua) ? "Edge" : /Firefox\//.test(ua) ? "Firefox" : /Chrome\//.test(ua) ? "Chrome" : /Safari\//.test(ua) ? "Safari" : "Browser";
    const os = /Windows/.test(ua) ? "Windows" : /Android/.test(ua) ? "Android" : /Mac OS/.test(ua) ? "macOS" : /Linux/.test(ua) ? "Linux" : "";
    return (os ? `${browser} · ${os}` : browser).slice(0, 64);
  }

  async function submit(e: SubmitEvent) {
    e.preventDefault();
    busy = true;
    error = "";
    try {
      const body: Record<string, string> = { username, password, deviceName: deviceName(), deviceKind: "web" };
      if (needCode) body[useRecovery ? "recoveryCode" : "totpCode"] = code.trim();
      const s = await post<BrowserSession>("/auth/login", body);
      password = "";
      onSignedIn(s.user);
    } catch (err) {
      const c = (err as { code?: string }).code;
      if (c === "auth.totp_required") {
        needCode = true;
      } else {
        error = tError(err);
      }
    } finally {
      busy = false;
    }
  }
</script>

<div class="wrap">
  <!-- Brand panel: the official logo on its own graphite gradient, edges faded into it. -->
  <aside class="brand-panel">
    <img src={logo} alt={t("app.name")} class="logo" />
    <p class="tagline">{t("app.tagline")}</p>
  </aside>
  <form class="stack" onsubmit={submit}>
    <h1>{t("auth.signIn")}</h1>
    <label>{t("auth.username")}
      <input bind:value={username} autocomplete="username" required maxlength="32" disabled={needCode} />
    </label>
    <label>{t("auth.password")}
      <input type="password" bind:value={password} autocomplete="current-password" required maxlength="256" disabled={needCode} />
    </label>
    {#if needCode}
      <p class="alert info">{t("errors.auth.totp_required")}</p>
      <label>{useRecovery ? t("auth.recoveryCode") : t("auth.totpCode")}
        <!-- svelte-ignore a11y_autofocus -->
        <input bind:value={code} autocomplete="one-time-code" inputmode={useRecovery ? "text" : "numeric"} required autofocus maxlength="32" />
      </label>
      <button type="button" class="small" onclick={() => { useRecovery = !useRecovery; code = ""; }}>
        {useRecovery ? t("web.login.useTotp") : t("web.login.useRecovery")}
      </button>
    {/if}
    {#if error}<p class="alert bad" role="alert">{error}</p>{/if}
    <button class="primary" type="submit" disabled={busy}>{busy ? t("common.loading") : t("auth.signIn")}</button>
    <p class="muted small-print">{t("app.signature")}</p>
  </form>
</div>

<style>
  .wrap { min-height: 100vh; display: grid; grid-template-columns: minmax(0, 1.1fr) minmax(320px, 1fr); }
  .brand-panel {
    display: flex; flex-direction: column; align-items: center; justify-content: center; gap: var(--kb-space-4);
    padding: var(--kb-space-6);
    background: radial-gradient(ellipse 80% 70% at 50% 35%, var(--kb-brand-top), var(--kb-brand-bottom) 75%);
    border-right: 1px solid var(--kb-brand-gold);
  }
  .logo {
    width: min(440px, 100%); aspect-ratio: 1; object-fit: cover;
    -webkit-mask-image: radial-gradient(closest-side, #000 72%, transparent 100%);
    mask-image: radial-gradient(closest-side, #000 72%, transparent 100%);
  }
  .tagline { margin: 0; color: #9AA3AF; font-size: 0.78rem; letter-spacing: 0.22em; text-transform: uppercase; text-align: center; }
  form { width: min(360px, 100%); align-self: center; justify-self: center; padding: var(--kb-space-6) var(--kb-space-4); }
  h1 { margin-bottom: var(--kb-space-2); }
  form button.primary { margin-top: var(--kb-space-2); }
  .small-print { font-size: 0.75rem; margin: 0; letter-spacing: 0.08em; }
  @media (max-width: 820px) {
    .wrap { grid-template-columns: 1fr; }
    .brand-panel { border-right: none; border-bottom: 1px solid var(--kb-brand-gold); padding: var(--kb-space-4); }
    .logo { width: min(240px, 70vw); }
  }
</style>
