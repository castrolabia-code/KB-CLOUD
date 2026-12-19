<script lang="ts">
  // Encrypted vault (ADR-0033). Encryption is done by the server: the page says so
  // and never claims end-to-end encryption.
  import { onMount } from "svelte";
  import { ApiError, del, get, patch, post, refreshSession, type FileRoot } from "../lib/api";
  import { t, tError } from "../lib/i18n.svelte";
  import { bytes, dateTime } from "../lib/format";

  interface VaultStatus { exists: boolean; open: boolean; areaId: string | null; files: number; bytes: number; openUntil: string | null; pausedUntil: string | null }
  interface VaultFile { id: string; name: string; size: number; received: number; state: "partial" | "ready" | "damaged"; modified: string | null; createdAt: string; chunkSize: number }
  interface Sending { name: string; size: number; sent: number; error: string }

  let st = $state<VaultStatus | null>(null);
  let items = $state<VaultFile[]>([]);
  let roots = $state<FileRoot[]>([]);
  let error = $state("");
  let notice = $state("");
  let busy = $state(false);
  let pass = $state("");
  let pass2 = $state("");
  let rootIdx = $state(0);
  let accept = $state(false);
  let recovery = $state("");
  let saved = $state(false);
  let mode = $state<"open" | "recover" | "change">("open");
  let recKey = $state("");
  let current = $state("");
  let sending = $state<Sending[]>([]);
  let picker: HTMLInputElement | undefined = $state();

  let writable = $derived(roots.filter((r) => r.access === "write" && r.status === "available"));
  let ready = $derived(items.filter((f) => f.state !== "partial"));

  async function load() {
    try {
      st = await get<VaultStatus>("/vault");
      if (st.open) items = (await get<{ items: VaultFile[] }>("/vault/files")).items;
      else items = [];
    } catch (e) { error = tError(e); }
  }

  async function run(f: () => Promise<unknown>, ok = "") {
    busy = true; error = ""; notice = "";
    try { await f(); notice = ok; } catch (e) { error = tError(e); }
    finally { busy = false; pass = ""; pass2 = ""; current = ""; recKey = ""; await load(); }
  }

  function create(e: SubmitEvent) {
    e.preventDefault();
    if (pass !== pass2) { error = t("web.vault.mismatch"); return; }
    const r = writable[rootIdx];
    if (!r) return;
    void run(async () => {
      recovery = (await post<{ recoveryKey: string }>("/vault", { areaId: r.areaId, path: r.path, passphrase: pass, acceptLossRisk: accept })).recoveryKey;
      saved = false;
    });
  }
  function open(e: SubmitEvent) { e.preventDefault(); void run(() => post("/vault/open", { passphrase: pass })); }
  function recover(e: SubmitEvent) {
    e.preventDefault();
    if (pass !== pass2) { error = t("web.vault.mismatch"); return; }
    void run(async () => {
      recovery = (await post<{ recoveryKey: string }>("/vault/recover", { recoveryKey: recKey, newPassphrase: pass })).recoveryKey;
      saved = false; mode = "open";
    });
  }
  function change(e: SubmitEvent) {
    e.preventDefault();
    if (pass !== pass2) { error = t("web.vault.mismatch"); return; }
    void run(() => post("/vault/passphrase", { passphrase: current, newPassphrase: pass }).then(() => (mode = "open")), t("web.vault.changed"));
  }
  const close = () => run(() => post("/vault/close"));

  async function copyRecovery() { try { await navigator.clipboard.writeText(recovery); notice = t("web.vault.copied"); } catch { /* manual copy */ } }

  async function sendFile(file: File, s: Sending) {
    const f = await post<VaultFile>("/vault/files", { name: file.name, size: file.size, modified: new Date(file.lastModified).toISOString() });
    const chunk = f.chunkSize || 4 << 20;
    let off = 0;
    while (off < file.size) {
      const end = Math.min(off + chunk, file.size);
      const res = await fetch(`/api/v1/vault/files/${encodeURIComponent(f.id)}/content?offset=${off}`, {
        method: "PUT", body: file.slice(off, end), credentials: "same-origin", cache: "no-store",
        headers: { "Content-Type": "application/octet-stream", "X-KB-CSRF": "1" },
      });
      if (res.status === 401 && (await refreshSession())) continue;
      if (!res.ok) {
        let code = "internal_error";
        try { code = (await res.json()).error.code; } catch { /* not JSON */ }
        throw new ApiError(res.status, code, "");
      }
      off = end; s.sent = off;
    }
    await post(`/vault/files/${encodeURIComponent(f.id)}/complete`);
    s.sent = file.size;
  }

  async function add(list: FileList | null) {
    if (!list || !list.length) return;
    busy = true; error = ""; notice = "";
    for (const file of Array.from(list)) {
      const s: Sending = $state({ name: file.name, size: file.size, sent: 0, error: "" });
      sending.push(s);
      try { await sendFile(file, s); } catch (e) { s.error = tError(e); }
    }
    busy = false;
    sending = sending.filter((s) => s.error);
    await load();
  }

  async function download(f: VaultFile) {
    try { await get("/vault"); location.assign(`/api/v1/vault/files/${encodeURIComponent(f.id)}/content`); }
    catch (e) { error = tError(e); }
  }
  function rename(f: VaultFile) {
    const name = prompt(t("web.vault.renamePrompt"), f.name);
    if (name && name.trim() && name !== f.name) void run(() => patch(`/vault/files/${encodeURIComponent(f.id)}`, { name: name.trim() }));
  }
  function remove(f: VaultFile) {
    if (confirm(t("web.vault.confirmDelete", { name: f.name }))) void run(() => del(`/vault/files/${encodeURIComponent(f.id)}`), t("web.vault.deleted"));
  }
  function discard(f: VaultFile) { void run(() => del(`/vault/files/${encodeURIComponent(f.id)}`)); }

  onMount(() => {
    void load();
    get<{ items: FileRoot[] }>("/files/roots").then((r) => (roots = r.items), () => {});
    const timer = setInterval(() => { if (st?.open && !busy) void get<VaultStatus>("/vault").then((s) => { if (!s.open) { st = s; items = []; } }, () => {}); }, 30_000);
    return () => clearInterval(timer);
  });
</script>

<h1>{t("web.nav.vault")}</h1>
<p class="alert info">{t("web.vault.model")}</p>
{#if error}<p class="alert bad" role="alert">{error}</p>{/if}
{#if notice}<p class="alert ok" role="status">{notice}</p>{/if}

{#if recovery}
  <section class="card recovery">
    <h2>{t("web.vault.recoveryTitle")}</h2>
    <p>{t("web.vault.recoveryText")}</p>
    <p class="key"><code>{recovery}</code></p>
    <div class="row">
      <button class="small" onclick={copyRecovery}>{t("web.vault.copy")}</button>
      <label class="inline"><input type="checkbox" bind:checked={saved} /> {t("web.vault.recoverySaved")}</label>
      <button class="primary" disabled={!saved} onclick={() => (recovery = "")}>{t("web.vault.continue")}</button>
    </div>
  </section>
{:else if !st}
  <p class="muted" role="status">{t("common.loading")}</p>
{:else if !st.exists}
  <section class="card">
    <h2>{t("web.vault.createTitle")}</h2>
    <p class="muted">{t("web.vault.createIntro")}</p>
    {#if writable.length === 0}
      <p class="muted">{t("web.downloads.noFolder")}</p>
    {:else}
      <form class="grid" onsubmit={create}>
        <label>{t("web.vault.where")}<select bind:value={rootIdx}>{#each writable as r, i (r.areaId + r.path)}<option value={i}>{r.name}</option>{/each}</select></label>
        <label>{t("web.vault.passphrase")}<input type="password" autocomplete="new-password" required minlength="10" bind:value={pass} /></label>
        <label>{t("web.vault.repeat")}<input type="password" autocomplete="new-password" required bind:value={pass2} /></label>
        <p class="full alert warn">{t("web.vault.lossWarning")}</p>
        <label class="full inline"><input type="checkbox" bind:checked={accept} /> {t("web.vault.accept")}</label>
        <div class="full row end"><button class="primary" disabled={busy || !accept}>{t("web.vault.create")}</button></div>
      </form>
    {/if}
  </section>
{:else if !st.open}
  <section class="card">
    {#if st.pausedUntil}<p class="alert bad">{t("web.vault.paused", { time: dateTime(st.pausedUntil) ?? "" })}</p>{/if}
    {#if mode === "open"}
      <h2>{t("web.vault.closed")}</h2>
      <p class="muted">{t("web.vault.summary", { files: st.files, size: bytes(st.bytes) ?? "" })}</p>
      <form class="row" onsubmit={open}>
        <label class="grow">{t("web.vault.passphrase")}<input type="password" autocomplete="current-password" required bind:value={pass} /></label>
        <button class="primary" disabled={busy}>{t("web.vault.open")}</button>
      </form>
      <div class="row"><button class="link" onclick={() => (mode = "recover")}>{t("web.vault.forgot")}</button>
        <button class="link" onclick={() => (mode = "change")}>{t("web.vault.changeTitle")}</button></div>
    {:else if mode === "recover"}
      <h2>{t("web.vault.recoverTitle")}</h2>
      <p class="muted">{t("web.vault.recoverIntro")}</p>
      <form class="grid" onsubmit={recover}>
        <label class="full">{t("web.vault.recoveryKey")}<input required autocomplete="off" spellcheck="false" bind:value={recKey} /></label>
        <label>{t("web.vault.newPassphrase")}<input type="password" autocomplete="new-password" required minlength="10" bind:value={pass} /></label>
        <label>{t("web.vault.repeat")}<input type="password" autocomplete="new-password" required bind:value={pass2} /></label>
        <div class="full row end"><button type="button" class="small" onclick={() => (mode = "open")}>{t("common.cancel")}</button><button class="primary" disabled={busy}>{t("web.vault.recover")}</button></div>
      </form>
    {:else}
      <h2>{t("web.vault.changeTitle")}</h2>
      <form class="grid" onsubmit={change}>
        <label>{t("web.vault.currentPassphrase")}<input type="password" autocomplete="current-password" required bind:value={current} /></label>
        <label>{t("web.vault.newPassphrase")}<input type="password" autocomplete="new-password" required minlength="10" bind:value={pass} /></label>
        <label>{t("web.vault.repeat")}<input type="password" autocomplete="new-password" required bind:value={pass2} /></label>
        <div class="full row end"><button type="button" class="small" onclick={() => (mode = "open")}>{t("common.cancel")}</button><button class="primary" disabled={busy}>{t("web.vault.change")}</button></div>
      </form>
    {/if}
  </section>
{:else}
  <section class="card">
    <div class="row">
      <h2 class="grow">{t("web.vault.openTitle")}</h2>
      <span class="muted small">{t("web.vault.openUntil", { time: dateTime(st.openUntil) ?? "" })}</span>
      <button class="small primary" disabled={busy} onclick={() => picker?.click()}>{t("web.vault.add")}</button>
      <button class="small" disabled={busy} onclick={close}>{t("web.vault.close")}</button>
      <input class="sr" type="file" multiple tabindex="-1" aria-hidden="true" bind:this={picker} onchange={(e) => { void add(e.currentTarget.files); e.currentTarget.value = ""; }} />
    </div>
    {#each sending as s, i (i)}
      <div class="row small"><span class="grow">{s.name}</span>
        {#if s.error}<span class="bad">{s.error}</span>{:else}<progress max={s.size || 1} value={s.sent}></progress>{/if}</div>
    {/each}
    {#if ready.length === 0 && sending.length === 0}
      <p class="muted">{t("web.vault.empty")}</p>
    {:else if ready.length}
      <div class="table-wrap"><table>
        <thead><tr><th>{t("web.vault.name")}</th><th class="num">{t("web.vault.size")}</th><th>{t("web.vault.added")}</th><th></th></tr></thead>
        <tbody>
          {#each ready as f (f.id)}
            <tr>
              <td>{f.state === "damaged" ? t("web.vault.damaged") : f.name}</td>
              <td class="num">{bytes(f.size)}</td>
              <td>{dateTime(f.createdAt)}</td>
              <td><div class="row end">
                <button class="small" onclick={() => download(f)}>{t("web.vault.download")}</button>
                <button class="small" disabled={busy} onclick={() => rename(f)}>{t("web.vault.rename")}</button>
                <button class="small danger" disabled={busy} onclick={() => remove(f)}>{t("web.vault.delete")}</button>
              </div></td>
            </tr>
          {/each}
        </tbody>
      </table></div>
    {/if}
    {#each items.filter((f) => f.state === "partial") as f (f.id)}
      <div class="row small muted"><span class="grow">{t("web.vault.unfinished", { name: f.name })}</span>
        <button class="small" disabled={busy} onclick={() => discard(f)}>{t("web.vault.discard")}</button></div>
    {/each}
    <p class="muted small">{t("web.vault.downloadNote")}</p>
  </section>
{/if}

<style>
  .grid { display: grid; grid-template-columns: repeat(3, 1fr); gap: var(--kb-space-3); }
  .full { grid-column: 1 / -1; }
  .grow { flex: 1; min-width: 0; }
  .small { font-size: 0.85rem; }
  .bad { color: var(--kb-danger, #d0504a); }
  label.inline { flex-direction: row; align-items: center; gap: var(--kb-space-2); }
  .key code { font-size: 1.15rem; letter-spacing: 0.04em; word-break: break-all; user-select: all; }
  .recovery { border-color: var(--kb-brand-gold); }
  .sr { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); }
  section { margin-bottom: var(--kb-space-5); }
  @media (max-width: 700px) { .grid { grid-template-columns: 1fr; } }
</style>
