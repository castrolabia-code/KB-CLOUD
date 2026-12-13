<script lang="ts">
  import { onMount } from "svelte";
  import { del, get, patch, post, type StorageUsage, type User } from "../lib/api";
  import { t, tError } from "../lib/i18n.svelte";
  import { bytes, bytesToGb, dateTime, gbToBytes } from "../lib/format";

  let { me }: { me: User } = $props();

  const roles = ["admin", "standard", "guest"] as const;
  const usernamePattern = "[A-Za-z0-9][A-Za-z0-9._\\-]{2,31}"; // mirrors usernameRe in internal/auth
  let users = $state<User[]>([]);
  let error = $state("");
  let notice = $state("");
  let busy = $state(false);

  let nu = $state({ username: "", displayName: "", role: "standard", password: "" });
  let resetFor = $state<string | null>(null);
  let resetPw = $state("");

  let used = $state<Record<string, number>>({});
  let quotaFor = $state<string | null>(null);
  let quotaGb = $state("");

  async function load() {
    try {
      users = (await get<{ items: User[] }>("/admin/users")).items;
      used = Object.fromEntries((await get<StorageUsage>("/admin/storage/usage")).users.map((u) => [u.userId, u.usedBytes]));
    } catch (e) { error = tError(e); }
  }

  async function saveQuota(e: SubmitEvent, u: User) {
    e.preventDefault();
    const q = gbToBytes(quotaGb);
    if (q === undefined) { error = t("web.quota.invalid"); return; }
    if (await run(() => patch(`/admin/users/${u.id}`, { quotaBytes: q }), t("web.users.updated", { name: u.username }))) quotaFor = null;
  }

  async function run(f: () => Promise<unknown>, ok: string) {
    busy = true; error = ""; notice = "";
    try { await f(); notice = ok; await load(); return true; }
    catch (e) { error = tError(e); await load(); return false; }
    finally { busy = false; }
  }

  async function create(e: SubmitEvent) {
    e.preventDefault();
    const body = { username: nu.username.trim(), displayName: nu.displayName.trim() || undefined, role: nu.role, password: nu.password };
    if (await run(() => post("/admin/users", body), t("web.users.created", { name: body.username }))) {
      nu = { username: "", displayName: "", role: "standard", password: "" };
    } else {
      nu.password = "";
    }
  }

  async function resetPassword(e: SubmitEvent, u: User) {
    e.preventDefault();
    const pw = resetPw;
    resetPw = "";
    if (await run(() => post(`/admin/users/${u.id}/password`, { newPassword: pw }), t("web.users.passwordReset", { name: u.username }))) resetFor = null;
  }

  function remove(u: User) {
    if (confirm(t("web.users.confirmRemove", { name: u.username }))) run(() => del(`/admin/users/${u.id}`), t("web.users.removed", { name: u.username }));
  }

  function resetTotp(u: User) {
    if (confirm(t("web.users.confirmTotpReset", { name: u.username }))) run(() => post(`/admin/users/${u.id}/totp/reset`), t("web.users.totpResetDone", { name: u.username }));
  }

  onMount(load);
</script>

<h1>{t("web.nav.users")}</h1>
{#if error}<p class="alert bad" role="alert">{error}</p>{/if}
{#if notice}<p class="alert ok" role="status">{notice}</p>{/if}

<div class="stack">
  <section class="card table-wrap">
    <table>
      <thead><tr><th>{t("auth.username")}</th><th>{t("web.users.role")}</th><th>{t("web.users.status")}</th><th>{t("web.users.twoStep")}</th><th>{t("web.quota.space")}</th><th>{t("web.users.created_at")}</th><th></th></tr></thead>
      <tbody>
        {#each users as u (u.id)}
          <tr>
            <td><strong>{u.username}</strong><br /><span class="muted">{u.displayName}</span></td>
            <td>
              <select value={u.role} disabled={busy || u.id === me.id} aria-label={t("web.users.role")}
                onchange={(e) => run(() => patch(`/admin/users/${u.id}`, { role: e.currentTarget.value }), t("web.users.updated", { name: u.username }))}>
                {#each roles as r (r)}<option value={r}>{t("roles." + r)}</option>{/each}
              </select>
            </td>
            <td><span class="badge {u.status === 'active' ? 'ok' : 'bad'}">{t("web.users.status_" + u.status)}</span></td>
            <td>{u.totpEnabled ? t("web.users.enabled") : t("web.users.notEnabled")}</td>
            <td>
              {u.quotaBytes != null ? t("web.quota.ofQuota", { used: bytes(used[u.id] ?? 0) ?? "", quota: bytes(u.quotaBytes) ?? "" }) : `${bytes(used[u.id] ?? 0)} · ${t("web.quota.noLimit")}`}
              <br /><button class="small" disabled={busy} onclick={() => { quotaFor = quotaFor === u.id ? null : u.id; quotaGb = bytesToGb(u.quotaBytes); }}>{t("web.quota.title")}</button>
            </td>
            <td>{dateTime(u.createdAt)}</td>
            <td><div class="row">
              {#if u.id !== me.id}
                <button class="small" disabled={busy} onclick={() => run(() => patch(`/admin/users/${u.id}`, { status: u.status === "active" ? "disabled" : "active" }), t("web.users.updated", { name: u.username }))}>
                  {u.status === "active" ? t("web.users.disable") : t("web.users.enable")}
                </button>
                <button class="small" disabled={busy} onclick={() => { resetFor = resetFor === u.id ? null : u.id; resetPw = ""; }}>{t("web.users.resetPassword")}</button>
                {#if u.totpEnabled}<button class="small" disabled={busy} onclick={() => resetTotp(u)}>{t("web.users.resetTotp")}</button>{/if}
                <button class="small danger" disabled={busy} onclick={() => remove(u)}>{t("web.users.remove")}</button>
              {:else}
                <span class="muted">{t("web.users.you")}</span>
              {/if}
            </div></td>
          </tr>
          {#if quotaFor === u.id}
            <tr><td colspan="7">
              <form class="inline" onsubmit={(e) => saveQuota(e, u)}>
                <label>{t("web.quota.limitGb")}<input bind:value={quotaGb} inputmode="decimal" placeholder={t("web.quota.noLimit")} maxlength="12" /></label>
                <button class="primary" disabled={busy}>{t("web.quota.save")}</button>
                <button type="button" onclick={() => (quotaFor = null)}>{t("common.cancel")}</button>
              </form>
              <p class="muted">{t("web.quota.userHint")}</p>
            </td></tr>
          {/if}
          {#if resetFor === u.id}
            <tr><td colspan="7">
              <form class="inline" onsubmit={(e) => resetPassword(e, u)}>
                <label>{t("web.users.newPassword")}<input type="password" bind:value={resetPw} autocomplete="new-password" minlength="10" maxlength="256" required /></label>
                <button class="primary" disabled={busy}>{t("web.users.resetPassword")}</button>
                <button type="button" onclick={() => (resetFor = null)}>{t("common.cancel")}</button>
              </form>
              <p class="muted">{t("web.users.resetHint")}</p>
            </td></tr>
          {/if}
        {/each}
      </tbody>
    </table>
  </section>

  <section class="card">
    <h2>{t("web.users.addTitle")}</h2>
    <form class="inline" onsubmit={create}>
      <label>{t("auth.username")}<input bind:value={nu.username} required maxlength="32" pattern={usernamePattern} autocomplete="off" /></label>
      <label>{t("web.users.displayName")}<input bind:value={nu.displayName} maxlength="64" autocomplete="off" /></label>
      <label>{t("web.users.role")}
        <select bind:value={nu.role}>{#each roles as r (r)}<option value={r}>{t("roles." + r)}</option>{/each}</select>
      </label>
      <label>{t("auth.password")}<input type="password" bind:value={nu.password} required minlength="10" maxlength="256" autocomplete="new-password" /></label>
      <button class="primary" disabled={busy}>{t("web.users.add")}</button>
    </form>
    <p class="muted">{t("web.users.passwordPolicy")}</p>
  </section>
</div>
