<script lang="ts">
  import { onMount } from "svelte";
  import { get, post, setSessionLostHandler, type User } from "./lib/api";
  import { t, locale, languages, setLang, type Lang } from "./lib/i18n.svelte";
  import { applyTheme, currentTheme, type Theme } from "./lib/theme";
  import Login from "./views/Login.svelte";
  import Dashboard from "./views/Dashboard.svelte";
  import Storage from "./views/Storage.svelte";
  import Users from "./views/Users.svelte";
  import Sessions from "./views/Sessions.svelte";
  import Activity from "./views/Activity.svelte";
  import Account from "./views/Account.svelte";
  import logo from "$packages/design-system/assets/brand/kb-cloud-mark.svg";

  let phase = $state<"loading" | "login" | "app">("loading");
  let me = $state<User | null>(null);
  let route = $state(location.hash.slice(2) || "");
  let theme = $state<Theme>(currentTheme());

  const adminViews = ["dashboard", "storage", "users", "sessions", "activity", "account"] as const;
  const userViews = ["account"] as const;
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
    phase = "login";
  }

  onMount(() => {
    setSessionLostHandler(() => { me = null; phase = "login"; });
    const onHash = () => (route = location.hash.slice(2));
    addEventListener("hashchange", onHash);
    loadMe();
    return () => removeEventListener("hashchange", onHash);
  });

  $effect(() => { applyTheme(theme); });
  $effect(() => { document.title = `${t("web.nav." + current)} · ${t("app.name")}`; });
</script>

{#if phase === "loading"}
  <p class="center muted" role="status">{t("common.loading")}</p>
{:else if phase === "login"}
  <Login onSignedIn={signedIn} />
{:else if me}
  <div class="shell">
    <header>
      <img src={logo} alt="" width="32" height="32" />
      <strong>{t("app.name")}</strong>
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
      {:else if current === "storage"}<Storage />
      {:else if current === "users"}<Users {me} />
      {:else if current === "sessions"}<Sessions />
      {:else if current === "activity"}<Activity />
      {:else}<Account bind:me />{/if}
    </main>
  </div>
{/if}

<style>
  .center { text-align: center; margin-top: 30vh; }
  .shell { display: grid; grid-template-columns: 220px 1fr; grid-template-rows: auto 1fr; min-height: 100vh; }
  header { grid-column: 1 / -1; display: flex; align-items: center; gap: var(--kb-space-3); padding: var(--kb-space-3) var(--kb-space-5); border-bottom: 1px solid var(--kb-border); background: var(--kb-surface); flex-wrap: wrap; }
  nav { display: flex; flex-direction: column; padding: var(--kb-space-4); gap: var(--kb-space-1); border-right: 1px solid var(--kb-border); }
  nav a { white-space: nowrap; color: var(--kb-text); text-decoration: none; padding: var(--kb-space-2) var(--kb-space-3); border-radius: var(--kb-radius-sm); }
  nav a:hover { background: var(--kb-surface); }
  nav a[aria-current="page"] { background: var(--kb-surface-raised); color: var(--kb-primary); font-weight: 600; }
  main { padding: var(--kb-space-5); max-width: 1200px; width: 100%; }
  .compact select { min-height: 32px; padding: 2px var(--kb-space-2); }
  .sr { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); }
  @media (max-width: 760px) {
    .shell { grid-template-columns: 1fr; }
    nav { flex-direction: row; overflow-x: auto; border-right: none; border-bottom: 1px solid var(--kb-border); }
  }
</style>
