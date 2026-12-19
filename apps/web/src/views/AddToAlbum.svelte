<script lang="ts">
  // Adds photos or videos to an album the user owns or contributes to (ADR-0026).
  import { onMount } from "svelte";
  import { get, post, type Album } from "../lib/api";
  import { t, tError } from "../lib/i18n.svelte";

  let { area, paths, onDone }: { area: string; paths: string[]; onDone: (message: string) => void } = $props();

  let albums = $state<Album[] | null>(null);
  let chosen = $state("");
  let busy = $state(false);
  let error = $state("");

  onMount(async () => {
    try {
      albums = (await get<{ items: Album[] }>("/albums")).items.filter((a) => a.role !== "viewer");
      chosen = albums[0]?.id ?? "";
    } catch (e) { error = tError(e); albums = []; }
  });

  async function add() {
    if (!chosen || paths.length === 0) return;
    busy = true; error = "";
    try {
      const r = await post<{ added: number }>(`/albums/${encodeURIComponent(chosen)}/items`, { area, paths });
      onDone(t("web.albums.added", { n: r.added, album: albums?.find((a) => a.id === chosen)?.name ?? "" }));
    } catch (e) { error = tError(e); }
    finally { busy = false; }
  }
</script>

<span class="add">
  {#if albums && albums.length === 0}
    <span class="muted">{error || t("web.albums.noneToAdd")}</span>
  {:else if albums}
    <label><span class="sr">{t("web.albums.addTo")}</span>
      <select bind:value={chosen} disabled={busy}>
        {#each albums as a (a.id)}<option value={a.id}>{a.name}</option>{/each}
      </select>
    </label>
    <button class="small primary" onclick={add} disabled={busy || !chosen || paths.length === 0}>{t("web.albums.addTo")}</button>
    {#if error}<span class="err" role="alert">{error}</span>{/if}
  {/if}
</span>

<style>
  .add { display: inline-flex; align-items: center; gap: var(--kb-space-2); flex-wrap: wrap; }
  select { min-height: 32px; padding: 2px var(--kb-space-2); max-width: 220px; }
  .err { color: var(--kb-danger); font-size: 0.85rem; }
  .sr { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); }
</style>
