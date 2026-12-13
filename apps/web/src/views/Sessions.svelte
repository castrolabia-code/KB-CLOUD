<script lang="ts">
  import { onMount } from "svelte";
  import { del, get, type Session, type User } from "../lib/api";
  import { t, tError } from "../lib/i18n.svelte";
  import { dateTime } from "../lib/format";

  let sessions = $state<Session[]>([]);
  let users = $state<Record<string, string>>({});
  let error = $state("");

  async function load() {
    try {
      const [s, u] = await Promise.all([
        get<{ items: Session[] }>("/admin/sessions"),
        get<{ items: User[] }>("/admin/users"),
      ]);
      sessions = s.items;
      users = Object.fromEntries(u.items.map((x) => [x.id, x.username]));
    } catch (e) { error = tError(e); }
  }

  async function revoke(s: Session) {
    if (!confirm(t("web.sessions.confirmRevoke", { device: s.deviceName }))) return;
    try { await del(`/admin/sessions/${s.id}`); await load(); } catch (e) { error = tError(e); }
  }

  onMount(load);
</script>

<h1>{t("web.nav.sessions")}</h1>
{#if error}<p class="alert bad" role="alert">{error}</p>{/if}
<section class="card table-wrap">
  <table>
    <thead><tr><th>{t("web.sessions.user")}</th><th>{t("web.sessions.device")}</th><th>{t("web.sessions.lastUsed")}</th><th>{t("web.sessions.ip")}</th><th>{t("web.sessions.expires")}</th><th></th></tr></thead>
    <tbody>
      {#each sessions as s (s.id)}
        <tr>
          <td>{users[s.userId] ?? s.userId}</td>
          <td>{s.deviceName} <span class="muted">({s.deviceKind})</span> {#if s.current}<span class="badge ok">{t("auth.thisDevice")}</span>{/if}</td>
          <td>{dateTime(s.lastUsedAt)}</td>
          <td><code>{s.lastIp ?? t("common.unavailable")}</code></td>
          <td>{dateTime(s.expiresAt)}</td>
          <td>{#if !s.current}<button class="small danger" onclick={() => revoke(s)}>{t("web.sessions.revoke")}</button>{/if}</td>
        </tr>
      {:else}
        <tr><td colspan="6" class="muted">{t("web.sessions.empty")}</td></tr>
      {/each}
    </tbody>
  </table>
</section>
