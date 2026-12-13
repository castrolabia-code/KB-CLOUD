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
  <form class="card stack" onsubmit={submit}>
    <img src={logo} alt={t("app.name")} class="logo" />
    <p class="muted tagline">{t("app.tagline")}</p>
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
  .wrap { min-height: 100vh; display: grid; place-items: center; padding: var(--kb-space-4); }
  form { width: min(400px, 100%); }
  .logo { width: 100%; max-height: 220px; object-fit: contain; border-radius: var(--kb-radius-md); }
  .tagline { text-align: center; margin: 0; }
  .small-print { text-align: center; font-size: 0.8rem; margin: 0; }
</style>
