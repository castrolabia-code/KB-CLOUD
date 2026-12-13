import { locale } from "./i18n.svelte";

const units = ["B", "KB", "MB", "GB", "TB", "PB"];

export function bytes(n: number | null | undefined): string | null {
  if (n == null) return null;
  let i = 0;
  let v = n;
  while (v >= 1024 && i < units.length - 1) { v /= 1024; i++; }
  return `${v.toLocaleString(locale.lang, { maximumFractionDigits: v < 10 && i > 0 ? 1 : 0 })} ${units[i]}`;
}

export function dateTime(iso: string | null | undefined): string | null {
  if (!iso) return null;
  return new Date(iso).toLocaleString(locale.lang, { dateStyle: "short", timeStyle: "short" });
}

export function duration(s: number | null | undefined): string | null {
  if (s == null) return null;
  const d = Math.floor(s / 86400), h = Math.floor((s % 86400) / 3600), m = Math.floor((s % 3600) / 60);
  return d > 0 ? `${d} d ${h} h` : h > 0 ? `${h} h ${m} min` : `${m} min`;
}

export function percent(v: number | null | undefined): string | null {
  return v == null ? null : `${v.toLocaleString(locale.lang, { maximumFractionDigits: 1 })} %`;
}

export function fingerprint(hex: string): string {
  return hex.toUpperCase().match(/.{1,4}/g)?.join(":") ?? hex;
}

const GB = 1024 ** 3;

/** Quota input in GB ("" = no limit) to bytes; undefined if invalid. */
export function gbToBytes(s: string): number | null | undefined {
  const v = s.trim().replace(",", ".");
  if (v === "") return null;
  const n = Number(v);
  return Number.isFinite(n) && n >= 0 ? Math.round(n * GB) : undefined;
}

/** Bytes to the GB value shown in a quota input. */
export function bytesToGb(n: number | null | undefined): string {
  return n == null ? "" : String(Math.round((n / GB) * 100) / 100);
}
