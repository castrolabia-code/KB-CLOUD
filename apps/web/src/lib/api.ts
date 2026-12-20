// API client for the embedded panel. Authentication uses the HttpOnly cookies
// set by a "web" login (ADR-0011); tokens never reach JavaScript. Every
// request carries X-KB-CSRF, which cookie-authenticated writes require.

export interface ApiErrorBody { code: string; message: string; requestId?: string }

export class ApiError extends Error {
  constructor(public status: number, public code: string, message: string) {
    super(message);
  }
}

export interface User {
  id: string; username: string; displayName: string; role: "admin" | "standard" | "guest";
  status: "active" | "disabled"; totpEnabled: boolean; quotaBytes: number | null;
  failedLogins: number; passwordChangedAt: string; createdAt: string; updatedAt: string;
}
export interface BrowserSession { accessExpiresAt: string; refreshExpiresAt: string; sessionId: string; user: User }
export interface Disk { totalBytes: number; freeBytes: number }
export interface LanAccess {
  port: number; allAddresses: boolean; firewallRule: boolean | null;
  addresses: { interface: string; address: string; url: string; network: { name: string; category: "private" | "public" | "domain" } | null }[];
  vpnAddresses: { interface: string; address: string; url: string }[]; vpnFirewallRule: boolean | null;
}

// Remote connectivity (ADR-0020, ADR-0021)
export interface RemoteCheck { status: "ok" | "error"; error: string | null; detail: string | null; checkedAt: string }
export interface ConnAddress { interface: string; address: string; url: string }
export interface Connectivity {
  server: { serverId: string; serverName: string; version: string; uptimeS: number; port: number; fingerprint: string; certificateExpiry: string };
  lan: { addresses: ConnAddress[]; allAddresses: boolean; firewallRule: boolean | null };
  vpn: { addresses: ConnAddress[]; firewallRule: boolean | null;
         tailscale: { installed: boolean; backendState: string | null; dnsName: string | null; ips: string[]; online: boolean | null } };
  remote: { publicUrl: string | null; lastCheck: RemoteCheck | null };
  direct: DirectConnection;
  devices: { sessionId: string; username: string; deviceName: string; deviceKind: string; lastUsedAt: string; lastIp: string | null;
             via: "local" | "lan" | "vpn" | "internet" | "unknown"; recent: boolean }[];
  diagnostics: { id: string; status: "ok" | "warn" | "error" | "info"; key: string; detail: string | null }[];
  pairingLink: string;
}

export interface DirectConnection {
  enabled: boolean; address: string | null; port: number; serverPort: number; url: string | null; firewallRule: boolean | null;
}
export interface RouterInfo {
  address: string | null; kind: "public" | "cgnat" | "private" | "unknown"; model: string | null;
  error: "no_answer" | "unsupported" | "invalid" | null;
}

export interface SystemMetrics {
  collectedAt: string; cpuPercent: number | null;
  memory: { totalBytes: number; availableBytes: number; usedBytes: number } | null;
  process: { pid: number; residentBytes: number | null; goHeapBytes: number; goSysBytes: number; goroutines: number };
  dataDirDisk: Disk | null; serverUptimeS: number; hostUptimeS: number | null;
  network: { rxBytesPerSec: number; txBytesPerSec: number; adapters: number } | null;
  dataDirIO: { readBytesPerSec: number; writeBytesPerSec: number; busyPercent: number | null } | null;
}
export interface ServerInfo {
  serverId: string; serverName: string; product: string; version: string; apiVersion: string;
  spkiSha256: string; certificateExpiry: string;
}
export type StorageStatus = "available" | "unavailable" | "marker_mismatch" | "disabled";
export const storageKinds = ["internal_ssd", "internal_hdd", "external_ssd", "external_hdd", "usb", "folder", "unknown"] as const;
export type StorageKind = (typeof storageKinds)[number];
export interface StorageArea {
  id: string; name: string; path: string; kind: StorageKind; status: StorageStatus; volumeHint: string;
  quotaBytes: number | null; createdAt: string; lastSeenAt: string | null; lastCheckedAt: string | null;
  capacity: Disk | null;
}
export interface Session {
  id: string; userId: string; deviceName: string; deviceKind: string; createdAt: string; lastUsedAt: string;
  lastIp: string | null; expiresAt: string; revokedAt: string | null; current: boolean;
}
export interface ActivityEntry {
  id: number; at: string; actor: string; action: string; target: string; outcome: string; remoteIp: string; details: string;
}

let onSessionLost: () => void = () => {};
export function setSessionLostHandler(f: () => void) { onSessionLost = f; }

let refreshing: Promise<boolean> | null = null;

async function raw(method: string, path: string, body?: unknown): Promise<Response> {
  const headers: Record<string, string> = { "X-KB-CSRF": "1" };
  if (body !== undefined) headers["Content-Type"] = "application/json";
  return fetch("/api/v1" + path, {
    method, headers, credentials: "same-origin", cache: "no-store",
    body: body === undefined ? undefined : JSON.stringify(body),
  });
}

async function toError(res: Response): Promise<ApiError> {
  try {
    const b = (await res.json()) as { error?: ApiErrorBody };
    if (b.error) return new ApiError(res.status, b.error.code, b.error.message);
  } catch { /* not JSON */ }
  return new ApiError(res.status, res.status >= 500 ? "internal_error" : "bad_request", res.statusText);
}

/** Rotates the session cookies; concurrent callers share one refresh. */
export function refreshSession(): Promise<boolean> {
  refreshing ??= raw("POST", "/auth/refresh", {})
    .then((r) => r.ok)
    .catch(() => false)
    .finally(() => { refreshing = null; });
  return refreshing;
}

export async function api<T>(method: string, path: string, body?: unknown): Promise<T> {
  let res = await raw(method, path, body);
  if (res.status === 401 && !path.startsWith("/auth/login")) {
    if (await refreshSession()) {
      res = await raw(method, path, body);
    }
    if (res.status === 401) {
      onSessionLost();
    }
  }
  if (!res.ok) throw await toError(res);
  if (res.status === 204) return undefined as T;
  const text = await res.text(); // 202 Accepted may come with no body
  return (text ? JSON.parse(text) : undefined) as T;
}

export const get = <T>(path: string) => api<T>("GET", path);
export const post = <T>(path: string, body: unknown = {}) => api<T>("POST", path, body);
export const patch = <T>(path: string, body: unknown) => api<T>("PATCH", path, body);
export const del = <T = void>(path: string) => api<T>("DELETE", path);
export const put = <T>(path: string, body: unknown) => api<T>("PUT", path, body);

// Files (ADR-0014)
export type FileAccess = "read" | "write";
export type OnConflict = "fail" | "rename";
export interface FileRoot { areaId: string; areaName: string; path: string; name: string; access: FileAccess; status: StorageStatus }
export interface FileEntry { name: string; path: string; isDir: boolean; size: number | null; modified: string; link: boolean }
export interface FileListing { areaId: string; path: string; access: FileAccess; entries: FileEntry[]; total: number; offset: number }
export interface TrashItem { id: string; areaId: string; originalPath: string; name: string; isDir: boolean; size: number | null; deletedBy?: string; deletedAt: string }
export interface FileGrant { areaId: string; userId: string; path: string; access: FileAccess; createdBy?: string; createdAt: string }

// Gallery (ADR-0024)
export interface MediaItem extends FileEntry { kind: "image" | "video" }
export interface MediaPage { areaId: string; path: string; items: MediaItem[]; total: number; offset: number; truncated: boolean }

/** Query string for an area-relative path. */
export const fileQuery = (area: string, path: string) =>
  `area=${encodeURIComponent(area)}&path=${encodeURIComponent(path)}`;

// Quotas (ADR-0015)
export interface AreaUsage { areaId: string; usedBytes: number | null; fileCount: number | null; quotaBytes: number | null; reservedBytes: number; scannedAt: string | null; scanning: boolean }
export interface UserBytes { userId: string; usedBytes: number }
export interface StorageUsage { items: AreaUsage[]; users: UserBytes[] }
export interface UserUsage { usedBytes: number; quotaBytes: number | null }

// Family albums (ADR-0026)
export type AlbumRole = "owner" | "contributor" | "viewer";
export interface AlbumPerson { id: string; username: string; displayName: string }
export interface Album { id: string; name: string; owner: AlbumPerson; role: AlbumRole; itemCount: number; cover: string | null; createdAt: string; updatedAt: string }
export interface AlbumMember extends AlbumPerson { role: "viewer" | "contributor"; addedAt: string }
export interface AlbumItem { id: string; name: string; kind: "image" | "video"; areaId: string | null; path: string | null; addedBy: AlbumPerson; addedAt: string }
export interface AlbumDetail extends Album { members: AlbumMember[]; items: AlbumItem[] }
export const albumItemUrl = (album: string, item: string, what: "thumbnail" | "download", size = 256) =>
  `/api/v1/albums/${encodeURIComponent(album)}/items/${encodeURIComponent(item)}/${what}` + (what === "thumbnail" ? `?size=${size}` : "");
