<script lang="ts">
  import { refreshSession } from "../lib/api";
  import { t } from "../lib/i18n.svelte";
  import { current, player, step, stop, thumbUrl, viewUrl } from "../lib/player.svelte";

  // A basic player: the browser decodes (no transcoding, no DSP), the queue is the folder's tracks.
  let audio = $state<HTMLAudioElement | null>(null);
  let failed = $state(false);
  let retried = "";
  let track = $derived(current());
  let src = $derived(track ? viewUrl(track.area, track.path) : "");

  $effect(() => {
    if (!audio) return;
    const v = Number(localStorage.getItem("kb.volume"));
    if (v >= 0 && v <= 1 && localStorage.getItem("kb.volume") !== null) audio.volume = v;
  });

  $effect(() => {
    void src;
    failed = false;
    const ms = navigator.mediaSession;
    if (!ms || !track) return;
    ms.metadata = new MediaMetadata({ title: track.name.replace(/\.[^.]+$/, ""), album: folder(track.path), artwork: track.cover ? [{ src: thumbUrl(track.area, track.cover), sizes: "256x256", type: "image/jpeg" }] : [] });
    ms.setActionHandler("previoustrack", () => step(-1));
    ms.setActionHandler("nexttrack", () => step(1));
  });

  const folder = (p: string) => p.includes("/") ? p.slice(p.lastIndexOf("/", p.lastIndexOf("/") - 1) + 1, p.lastIndexOf("/")) : "";

  /** The session cookie may have expired while playing: refresh it once and retry the track. */
  async function errored() {
    if (!audio || !track) return;
    if (retried !== src && (await refreshSession())) {
      retried = src;
      const at = audio.currentTime;
      audio.src = src;
      audio.currentTime = at;
      void audio.play().catch(() => {});
      return;
    }
    failed = true;
  }

  // The bar is fixed to the bottom of the window: leave room for it under the page.
  $effect(() => {
    document.body.style.paddingBottom = track ? "var(--kb-player-room, 72px)" : "";
    return () => { document.body.style.paddingBottom = ""; };
  });

  function ended() { if (!step(1)) audio?.pause(); }
</script>

{#if track}
  <section class="player" aria-label={t("web.player.title")}>
    {#if track.cover}<img class="cover" src={thumbUrl(track.area, track.cover)} alt="" />{:else}<span class="cover note" aria-hidden="true">♪</span>{/if}
    <div class="info">
      <strong title={track.name}>{track.name}</strong>
      <span class="muted">{failed ? t("web.player.error") : t("web.player.position", { n: player.index + 1, total: player.queue.length })}</span>
    </div>
    <button class="small" onclick={() => step(-1)} disabled={player.index <= 0} aria-label={t("web.player.prev")}>⏮</button>
    <!-- svelte-ignore a11y_media_has_caption -->
    <audio bind:this={audio} {src} controls autoplay preload="metadata" onended={ended} onerror={errored}
      onvolumechange={() => audio && localStorage.setItem("kb.volume", String(audio.volume))}></audio>
    <button class="small" onclick={() => step(1)} disabled={player.index >= player.queue.length - 1} aria-label={t("web.player.next")}>⏭</button>
    <button class="small" onclick={stop} aria-label={t("web.player.close")}>✕</button>
  </section>
{/if}

<style>
  .player {
    position: fixed; left: 0; right: 0; bottom: 0; z-index: 40; display: flex; align-items: center; gap: var(--kb-space-3);
    padding: var(--kb-space-2) var(--kb-space-4); background: var(--kb-surface-raised); border-top: 1px solid var(--kb-border);
  }
  .cover { width: 48px; height: 48px; border-radius: 6px; object-fit: cover; flex: none; }
  .note { display: grid; place-items: center; background: var(--kb-steel-deep); font-size: 1.4rem; }
  .info { display: flex; flex-direction: column; min-width: 0; flex: 0 1 260px; }
  .info strong { white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  audio { flex: 1 1 280px; min-width: 0; height: 40px; }
  @media (max-width: 760px) {
    :global(body) { --kb-player-room: 124px; }
    .player { flex-wrap: wrap; gap: var(--kb-space-2); padding: var(--kb-space-2); }
    .info { flex: 1 1 0; }
    audio { order: 10; flex-basis: 100%; }
  }
</style>
