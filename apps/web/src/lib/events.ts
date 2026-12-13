import { refreshSession } from "./api";

/**
 * Live server events over Server-Sent Events (ADR-0013). The browser sends the
 * session cookie; when the access token expires the server sends "reauth" (or
 * the connection fails), so the session is refreshed and the stream reopened
 * with backoff. `onLive(false)` tells the view to fall back to polling.
 */
export function subscribeEvents(
  handlers: Record<string, (data: unknown) => void>,
  onLive: (live: boolean) => void,
): () => void {
  let es: EventSource | null = null;
  let stopped = false;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let backoff = 2000;

  const reconnect = async () => {
    es?.close();
    es = null;
    onLive(false);
    if (stopped) return;
    await refreshSession(); // harmless if the session is still valid
    timer = setTimeout(open, backoff);
    backoff = Math.min(backoff * 2, 60000);
  };

  const open = () => {
    if (stopped) return;
    es = new EventSource("/api/v1/admin/events", { withCredentials: true });
    es.onopen = () => { backoff = 2000; onLive(true); };
    es.onerror = () => {
      // CONNECTING: the browser retries by itself (network blip). CLOSED: an
      // HTTP error such as 401 or 503, which EventSource never retries.
      if (es?.readyState === EventSource.CLOSED) void reconnect();
      else onLive(false);
    };
    es.addEventListener("reauth", () => void reconnect());
    for (const [name, f] of Object.entries(handlers)) {
      es.addEventListener(name, (e) => {
        try { f(JSON.parse((e as MessageEvent<string>).data)); } catch { /* ignore malformed event */ }
      });
    }
  };

  open();
  return () => {
    stopped = true;
    clearTimeout(timer);
    es?.close();
  };
}
