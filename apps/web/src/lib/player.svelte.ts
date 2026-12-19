// Music queue shared by the whole panel, so playback continues while browsing (ADR-0025).
import { fileQuery } from "./api";

export interface Track { area: string; path: string; name: string; cover: string | null }

export const player = $state({
  queue: [] as Track[],
  index: -1,
});

export const current = () => player.queue[player.index] ?? null;

export function playQueue(tracks: Track[], start: number) {
  player.queue = tracks;
  player.index = start;
}

export function step(d: number): boolean {
  const i = player.index + d;
  if (i < 0 || i >= player.queue.length) return false;
  player.index = i;
  return true;
}

export function stop() {
  player.queue = [];
  player.index = -1;
}

export const viewUrl = (area: string, path: string) => `/api/v1/files/view?${fileQuery(area, path)}`;
export const thumbUrl = (area: string, path: string) => `/api/v1/files/thumbnail?${fileQuery(area, path)}&size=256`;
