<script lang="ts">
  import { onMount } from "svelte";
  import { get, type ActivityEntry, type User } from "../lib/api";
  import { t, tError } from "../lib/i18n.svelte";
  import { dateTime } from "../lib/format";

  const pageSize = 50;
  let items = $state<ActivityEntry[]>([]);
  let users = $state<Record<string, string>>({});
  let more = $state(true);
  let busy = $state(false);
  let error = $state("");

  async function page() {
    busy = true;
    try {
      const before = items.length ? `&before=${items[items.length - 1].id}` : "";
      const r = await get<{ items: ActivityEntry[] }>(`/admin/activity?limit=${pageSize}${before}`);
      items = [...items, ...r.items];
      more = r.items.length === pageSize;
    } catch (e) { error = tError(e); }
    finally { busy = false; }
  }

  onMount(() => {
    get<{ items: User[] }>("/admin/users").then((u) => (users = Object.fromEntries(u.items.map((x) => [x.id, x.username])))).catch(() => {});
    page();
  });
</script>

<h1>{t("web.nav.activity")}</h1>
<p class="muted">{t("web.activity.hint")}</p>
{#if error}<p class="alert bad" role="alert">{error}</p>{/if}
<section class="card table-wrap">
  <table>
    <thead><tr><th>{t("web.activity.when")}</th><th>{t("web.activity.who")}</th><th>{t("web.activity.action")}</th><th>{t("web.activity.target")}</th><th>{t("web.activity.outcome")}</th><th>{t("web.activity.ip")}</th></tr></thead>
    <tbody>
      {#each items as e (e.id)}
        <tr>
          <td>{dateTime(e.at)}</td>
          <td>{users[e.actor] ?? e.actor}</td>
          <td><code>{e.action}</code></td>
          <td><code>{users[e.target] ?? e.target}</code></td>
          <td><span class="badge {e.outcome === 'success' ? 'ok' : 'bad'}">{t("web.activity." + (e.outcome === "success" ? "success" : "failure"))}</span></td>
          <td><code>{e.remoteIp}</code></td>
        </tr>
      {/each}
    </tbody>
  </table>
  {#if more}<p><button disabled={busy} onclick={page}>{t("web.activity.more")}</button></p>{/if}
</section>
