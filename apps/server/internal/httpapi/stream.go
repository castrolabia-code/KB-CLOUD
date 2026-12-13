package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/apierr"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/auth"
)

// Event stream tuning (ADR-0013).
const (
	// streamHeartbeat keeps proxies from closing an idle stream and is when the
	// access token is re-checked: a revoked session or an expired token ends the
	// stream within this interval.
	streamHeartbeat = 25 * time.Second
	streamWriteWait = 30 * time.Second
	streamRetryMS   = 5000
)

// PublishMetrics sends the current metrics to live subscribers. It is called
// by the background sampler right after each refresh; it does nothing when no
// one is listening.
func (a *API) PublishMetrics() {
	if a.Events == nil || a.Events.Subscribers() == 0 {
		return
	}
	if err := a.Events.Publish("metrics", a.metricsSnapshot()); err != nil {
		a.Log.Warn("publish metrics", "err", err)
	}
}

// PublishStorageChanged tells subscribers to re-read the storage areas.
func (a *API) PublishStorageChanged() { a.publishStorage() }

func (a *API) publishStorage() {
	if a.Events == nil {
		return
	}
	_ = a.Events.Publish("storage", map[string]any{"at": time.Now().UTC().Format(time.RFC3339)})
}

// eventStream serves GET /api/v1/admin/events as text/event-stream.
func (a *API) eventStream(w http.ResponseWriter, r *http.Request) {
	if a.Events == nil {
		apierr.Write(w, r, http.StatusServiceUnavailable, apierr.Unavailable, "event stream disabled")
		return
	}
	// Same credential requireAuth accepted, re-checked on every heartbeat.
	tok := bearer(r)
	if tok == "" {
		tok = cookieValue(r, accessCookie)
	}
	ch, cancel, ok := a.Events.Subscribe()
	if !ok {
		w.Header().Set("Retry-After", "30")
		apierr.Write(w, r, http.StatusServiceUnavailable, apierr.Unavailable, "too many event streams")
		return
	}
	defer cancel()

	rc := http.NewResponseController(w)
	h := w.Header()
	h.Set("Content-Type", "text/event-stream; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	write := func(format string, args ...any) bool {
		_ = rc.SetWriteDeadline(time.Now().Add(streamWriteWait))
		if _, err := fmt.Fprintf(w, format, args...); err != nil {
			return false
		}
		return rc.Flush() == nil
	}
	// Reconnect delay for EventSource, then an immediate snapshot so the client
	// renders without waiting for the next sampler tick.
	if !write("retry: %d\n\n", streamRetryMS) {
		return
	}
	if !write("event: metrics\ndata: %s\n\n", mustJSON(a.metricsSnapshot())) {
		return
	}

	every := streamHeartbeat
	if a.StreamHeartbeat > 0 {
		every = a.StreamHeartbeat
	}
	hb := time.NewTicker(every)
	defer hb.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case ev, open := <-ch:
			if !open {
				return
			}
			if !write("event: %s\ndata: %s\n\n", ev.Type, ev.Data) {
				return
			}
		case <-hb.C:
			if _, err := a.Auth.Authenticate(r.Context(), tok); err != nil {
				if errors.Is(err, auth.ErrInvalidToken) {
					// Tell the client to refresh its token and reconnect.
					write("event: reauth\ndata: {}\n\n")
				}
				return
			}
			if !write(": ping\n\n") {
				return
			}
		}
	}
}

func mustJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		return []byte("null")
	}
	return b
}
