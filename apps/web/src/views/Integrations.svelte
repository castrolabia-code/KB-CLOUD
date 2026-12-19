<script lang="ts">
  // Integration credentials and preventive protection (ADR-0036).
  import { onMount } from "svelte";
  import { del, get, post, type StorageArea } from "../lib/api";
  import { t, tError } from "../lib/i18n.svelte";
  import { dateTime } from "../lib/format";

  interface Cred { id: string; name: string; areaId: string; path: string; write: boolean; createdAt: string;
    expiresAt: string | null; lastUsedAt: string | null; revokedAt: string | null }
  interface Pause { key: string; label: string; items: number; pausedAt: string }

  let creds = $state<Cred[] | null>(null);
  let pauses = $state<Pause[]>([]);
  let rule = $state({ limit: 200, windowMinutes: 10 });
  let areas = $state<StorageArea[]>([]);
  let error = $state("");
  let notice = $state("");
  let busy = $state(false);
  let fName = $state("");
  let fArea = $state("");
  let fPath = $state("");
  let fWrite = $state(false);
  let fDays = $state(0);
  let created = $state<{ name: string; token: string } | null>(null);
  let copied = $state(false);

  const areaName = (id: string) => areas.find((a) => a.id === id)?.name ?? id;
  const expired = (c: Cred) => !!c.expiresAt && new Date(c.expiresAt) <= new Date();
  const active = (c: Cred) => !c.revokedAt && !expired(c);

  async function load() {
    try {
      creds = (await get<{ items: Cred[] }>("/admin/integrations")).items;
      const p = await get<{ items: Pause[]; limit: number; windowMinutes: number }>("/admin/protection");
      pauses = p.items; rule = { limit: p.limit, windowMinutes: p.windowMinutes };
    } catch (e) { error = tError(e); }
  }
  async function act(f: () => Promise<unknown>, ok = "") {
    busy = true; error = ""; notice = "";
    try { await f(); if (ok) notice = ok; await load(); return true; }
    catch (e) { error = tError(e); return false; }
    finally { busy = false; }
  }
  async function create(e: SubmitEvent) {
    e.preventDefault();
    busy = true; error = ""; notice = ""; copied = false;
    try {
      const r = await post<{ credential: Cred; token: string }>("/admin/integrations", {
        name: fName.trim(), areaId: fArea, path: fPath.trim().replace(/^\/+|\/+$/g, ""), write: fWrite, expiresDays: fDays });
      created = { name: r.credential.name, token: r.token };
      fName = ""; fPath = ""; fWrite = false;
      await load();
    } catch (e) { error = tError(e); }
    finally { busy = false; }
  }
  async function copy() {
    if (!created) return;
    try { await navigator.clipboard.writeText(created.token); copied = true; } catch { copied = false; }
  }
  function revoke(c: Cred) {
    if (confirm(t("web.integrations.confirmRevoke", { name: c.name }))) void act(() => post(`/admin/integrations/${c.id}/revoke`), t("web.integrations.revoked"));
  }
  const remove = (c: Cred) => act(() => del(`/admin/integrations/${c.id}`));
  const resume = (p: Pause) => act(() => post("/admin/protection/resume", { key: p.key }), t("web.protect.resumed", { name: p.label }));

  onMount(() => {
    void load();
    get<{ items: StorageArea[] }>("/admin/storage/areas").then((r) => { areas = r.items; fArea = r.items[0]?.id ?? ""; }, (e) => (error = tError(e)));
  });
</script>

<h1>{t("web.nav.integrations")}</h1>
{#if error}<p class="alert bad" role="alert">{error}</p>{/if}
{#if notice}<p class="alert ok" role="status">{notice}</p>{/if}

<section class="card">
  <h2>{t("web.protect.title")}</h2>
  <p class="muted">{t("web.protect.intro", { limit: rule.limit, minutes: rule.windowMinutes })}</p>
  {#if pauses.length === 0}
    <p class="ok">{t("web.protect.none")}</p>
  {:else}
    <p class="alert warn">{t("web.protect.warning")}</p>
    <ul class="items">
      {#each pauses as p (p.key)}
        <li class="row">
          <div class="grow"><strong>{p.label}</strong>
            <div class="muted small">{t("web.protect.pausedAt", { when: dateTime(p.pausedAt) ?? "", n: p.items, minutes: rule.windowMinutes })}</div></div>
          <button class="small primary" disabled={busy} onclick={() => resume(p)}>{t("web.protect.resume")}</button>
        </li>
      {/each}
    </ul>
  {/if}
</section>

<section class="card">
  <h2>{t("web.integrations.title")}</h2>
  <p class="muted">{t("web.integrations.intro")}</p>
  {#if created}
    <div class="alert ok" role="status">
      <p>{t("web.integrations.created", { name: created.name })}</p>
      <code class="token">{created.token}</code>
      <div class="row end">
        <button class="small" onclick={copy}>{copied ? t("web.integrations.copied") : t("web.integrations.copy")}</button>
        <button class="small" onclick={() => (created = null)}>{t("web.integrations.done")}</button>
      </div>
    </div>
  {/if}
  <form class="grid" onsubmit={create}>
    <label>{t("web.integrations.name")}<input required maxlength="80" bind:value={fName} placeholder="KB Musiquero" /></label>
    <label>{t("web.integrations.area")}
      <select bind:value={fArea} required>{#each areas as a (a.id)}<option value={a.id}>{a.name}</option>{/each}</select></label>
    <label>{t("web.integrations.folder")}<input bind:value={fPath} placeholder={t("web.integrations.folderHint")} /></label>
    <label>{t("web.integrations.expires")}
      <select bind:value={fDays}>{#each [0, 30, 90, 365] as d (d)}<option value={d}>{t("web.integrations.days." + d)}</option>{/each}</select></label>
    <label class="inline span2"><input type="checkbox" bind:checked={fWrite} /> {t("web.integrations.write")}</label>
    <div class="full row end"><button class="primary" disabled={busy || !fArea}>{t("web.integrations.create")}</button></div>
  </form>

  {#if !creds}
    <p class="muted" role="status">{t("common.loading")}</p>
  {:else if creds.length === 0}
    <p class="muted">{t("web.integrations.empty")}</p>
  {:else}
    <div class="table-wrap"><table>
      <thead><tr><th>{t("web.integrations.name")}</th><th>{t("web.integrations.reach")}</th><th>{t("web.integrations.lastUsed")}</th><th>{t("web.integrations.state")}</th><th></th></tr></thead>
      <tbody>
        {#each creds as c (c.id)}
          <tr>
            <td>{c.name}</td>
            <td>{areaName(c.areaId)}{c.path ? " / " + c.path : ""} · {c.write ? t("web.integrations.rw") : t("web.integrations.ro")}</td>
            <td>{c.lastUsedAt ? dateTime(c.lastUsedAt) : t("web.integrations.never")}</td>
            <td>{#if c.revokedAt}<span class="muted">{t("web.integrations.isRevoked")}</span>
              {:else if expired(c)}<span class="muted">{t("web.integrations.isExpired")}</span>
              {:else}<span class="ok">{t("web.integrations.isActive")}</span>{#if c.expiresAt}<div class="muted small">{t("web.integrations.until", { when: dateTime(c.expiresAt) ?? "" })}</div>{/if}{/if}</td>
            <td><div class="row end">
              {#if active(c)}<button class="small danger" disabled={busy} onclick={() => revoke(c)}>{t("web.integrations.revoke")}</button>
              {:else}<button class="small" disabled={busy} onclick={() => remove(c)}>{t("web.integrations.remove")}</button>{/if}
            </div></td>
          </tr>
        {/each}
      </tbody>
    </table></div>
  {/if}
  <p class="muted small">{t("web.integrations.howto")}</p>
</section>

<style>
  .grid { display: grid; grid-template-columns: repeat(4, 1fr); gap: var(--kb-space-3); margin-bottom: var(--kb-space-4); }
  .full { grid-column: 1 / -1; } .span2 { grid-column: span 2; }
  .items { list-style: none; padding: 0; margin: 0; display: flex; flex-direction: column; gap: var(--kb-space-3); }
  .grow { flex: 1; min-width: 0; }
  .small { font-size: 0.85rem; }
  .token { display: block; overflow-wrap: anywhere; font-family: ui-monospace, monospace; padding: var(--kb-space-2) 0; user-select: all; }
  .ok { color: var(--kb-ok, #3fa66b); }
  label.inline { flex-direction: row; align-items: center; gap: var(--kb-space-2); }
  section { margin-bottom: var(--kb-space-5); }
  @media (max-width: 800px) { .grid { grid-template-columns: 1fr; } .span2 { grid-column: auto; } }
</style>
