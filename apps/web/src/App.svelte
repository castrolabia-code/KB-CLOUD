<script lang="ts">
  import { onMount } from "svelte";
  import { get, post, setSessionLostHandler, type User } from "./lib/api";
  import { t, locale, languages, setLang, type Lang } from "./lib/i18n.svelte";
  import { applyTheme, currentTheme, type Theme } from "./lib/theme";
  import Login from "./views/Login.svelte";
  import Dashboard from "./views/Dashboard.svelte";
  import Storage from "./views/Storage.svelte";
  import Files from "./views/Files.svelte";
  import Albums from "./views/Albums.svelte";
  import Users from "./views/Users.svelte";
  import Sessions from "./views/Sessions.svelte";
  import Activity from "./views/Activity.svelte";
  import Account from "./views/Account.svelte";
  import Connectivity from "./views/Connectivity.svelte";
  import Player from "./views/Player.svelte";
  import Drop from "./views/Drop.svelte";
  import Downloads from "./views/Downloads.svelte";
  import Vault from "./views/Vault.svelte";
  import Backups from "./views/Backups.svelte";
  import Integrations from "./views/Integrations.svelte";
  import Updates from "./views/Updates.svelte";
  import { stop } from "./lib/player.svelte";
  import logo from "$packages/design-system/assets/brand/kb-cloud-mark.svg";

  // A file request link (ADR-0031) opens its public upload page, with no session.
  const dropToken = location.hash.startsWith("#/drop/") ? decodeURIComponent(location.hash.slice(7)) : "";
  let phase = $state<"loading" | "login" | "app">("loading");
  let me = $state<User | null>(null);
  let route = $state(location.hash.slice(2) || "");
  let theme = $state<Theme>(currentTheme());

  const adminViews = ["dashboard", "connectivity", "files", "albums", "downloads", "vault", "storage", "backups", "integrations", "updates", "users", "sessions", "activity", "account"] as const;
  const userViews = ["files", "albums", "downloads", "vault", "account"] as const;
  let views = $derived<readonly string[]>(me?.role === "admin" ? adminViews : userViews);
  let current = $derived(views.includes(route) ? route : views[0]);

  async function loadMe() {
    try {
      me = (await get<{ user: User }>("/auth/me")).user;
      phase = "app";
    } catch {
      me = null;
      phase = "login";
    }
  }

  function signedIn(u: User) { me = u; phase = "app"; }

  async function signOut() {
    try { await post("/auth/logout"); } catch { /* cookies are cleared server-side when possible */ }
    me = null;
    stop();
    phase = "login";
  }

  onMount(() => {
    setSessionLostHandler(() => { me = null; phase = "login"; });
    const onHash = () => (route = location.hash.slice(2));
    addEventListener("hashchange", onHash);
    if (!dropToken) loadMe();
    return () => removeEventListener("hashchange", onHash);
  });

  $effect(() => { applyTheme(theme); });
  $effect(() => { if (!dropToken) document.title = `${t("web.nav." + current)} · ${t("app.name")}`; });
</script>

{#if dropToken}
  <Drop token={dropToken} />
{:else if phase === "loading"}
  <p class="center muted" role="status">{t("common.loading")}</p>
{:else if phase === "login"}
  <Login onSignedIn={signedIn} />
{:else if me}
  <div class="shell">
    <header>
      <a class="brand" href="#/" aria-label={t("app.name")}>
        <img src={logo} alt="" width="30" height="30" />
        <span class="wordmark"><strong>{t("app.wordmark")}</strong><span>{t("app.wordmarkSub")}</span></span>
      </a>
      <span class="spacer"></span>
      <label class="compact">
        <span class="sr">{t("web.language")}</span>
        <select value={locale.lang} onchange={(e) => setLang(e.currentTarget.value as Lang)}>
          {#each Object.entries(languages) as [code, name] (code)}<option value={code}>{name}</option>{/each}
        </select>
      </label>
      <label class="compact">
        <span class="sr">{t("web.theme")}</span>
        <select bind:value={theme}>
          <option value="auto">{t("theme.auto")}</option>
          <option value="dark">{t("theme.dark")}</option>
          <option value="light">{t("theme.light")}</option>
        </select>
      </label>
      <span class="muted">{me.displayName}</span>
      <button onclick={signOut}>{t("auth.signOut")}</button>
    </header>
    <nav aria-label={t("web.navigation")}>
      {#each views as v (v)}
        <a href={"#/" + v} aria-current={current === v ? "page" : undefined}>{t("web.nav." + v)}</a>
      {/each}
    </nav>
    <main>
      {#if current === "dashboard"}<Dashboard />
      {:else if current === "connectivity"}<Connectivity />
      {:else if current === "files"}<Files {me} />
      {:else if current === "albums"}<Albums {me} />
      {:else if current === "downloads"}<Downloads />
      {:else if current === "vault"}<Vault />
      {:else if current === "backups"}<Backups />
      {:else if current === "integrations"}<Integrations />
      {:else if current === "updates"}<Updates />
      {:else if current === "storage"}<Storage />
      {:else if current === "users"}<Users {me} />
      {:else if current === "sessions"}<Sessions />
      {:else if current === "activity"}<Activity />
      {:else}<Account bind:me />{/if}
    </main>
    <Player />
  </div>
{/if}

<style>
  .center { text-align: center; margin-top: 30vh; }
  .shell { display: grid; grid-template-columns: 220px 1fr; grid-template-rows: auto 1fr; min-height: 100vh; }
  /* The header always sits on the logo's own graphite, in both themes, so the mark keeps its colours. */
  header {
    grid-column: 1 / -1; display: flex; align-items: center; gap: var(--kb-space-3);
    padding: var(--kb-space-2) var(--kb-space-5); min-height: 56px; flex-wrap: wrap;
    background: linear-gradient(180deg, var(--kb-brand-top), var(--kb-brand-bottom));
    border-bottom: 1px solid var(--kb-brand-gold); color: var(--kb-brand-silver); color-scheme: dark;
  }
  header .muted { color: #9AA3AF; }
  header button { color: var(--kb-brand-silver); border-color: #3D4552; }
  header button:hover:not(:disabled) { background: #22262E; border-color: #8C9CAC; }
  header select { background: #131418; color: var(--kb-brand-silver); border-color: #3D4552; }
  .brand { display: flex; align-items: center; gap: var(--kb-space-3); text-decoration: none; color: inherit; }
  .wordmark { display: flex; flex-direction: column; line-height: 1.05; }
  .wordmark strong { font-size: 0.98rem; font-weight: 600; letter-spacing: 0.12em; color: var(--kb-brand-silver); }
  .wordmark span { font-size: 0.62rem; font-weight: 600; letter-spacing: 0.42em; color: var(--kb-brand-gold); }
  nav { display: flex; flex-direction: column; padding: var(--kb-space-4) 0; gap: 2px; border-right: 1px solid var(--kb-border); background: var(--kb-surface); }
  nav a {
    white-space: nowrap; color: var(--kb-text-muted); text-decoration: none;
    padding: var(--kb-space-2) var(--kb-space-5); border-left: 2px solid transparent;
  }
  nav a:hover { color: var(--kb-text); background: var(--kb-surface-raised); }
  nav a[aria-current="page"] { color: var(--kb-text); background: var(--kb-steel-deep); border-left-color: var(--kb-primary); font-weight: 600; }
  main { padding: var(--kb-space-6) var(--kb-space-6); max-width: 1240px; width: 100%; }
  .compact select { min-height: 32px; padding: 2px var(--kb-space-2); }
  .sr { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); }
  @media (max-width: 760px) {
    .shell { grid-template-columns: 1fr; grid-template-rows: auto auto 1fr; }
    nav { flex-direction: row; overflow-x: auto; border-right: none; border-bottom: 1px solid var(--kb-border); padding: 0; }
    nav a { border-left: none; border-bottom: 2px solid transparent; padding: var(--kb-space-3) var(--kb-space-4); }
    nav a[aria-current="page"] { border-bottom-color: var(--kb-primary); }
    main { padding: var(--kb-space-4); }
  }
</style>
