package server

import (
	"bufio"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

type sseEvent struct{ name, data string }

// openStream opens the admin event stream with a client that has no overall
// timeout (the shared one would cut the long-lived body after 5 s).
func openStream(t *testing.T, r *running, token string) (*http.Response, <-chan sseEvent) {
	t.Helper()
	req, _ := http.NewRequest("GET", r.base+"/api/v1/admin/events", nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	c := &http.Client{Transport: r.client.Transport}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	out := make(chan sseEvent, 32)
	if resp.StatusCode != 200 {
		close(out)
		return resp, out
	}
	go func() {
		defer close(out)
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 64<<10), 1<<20)
		var ev sseEvent
		for sc.Scan() {
			line := sc.Text()
			switch {
			case line == "":
				if ev.name != "" {
					out <- ev
				}
				ev = sseEvent{}
			case strings.HasPrefix(line, "event: "):
				ev.name = strings.TrimPrefix(line, "event: ")
			case strings.HasPrefix(line, "data: "):
				ev.data = strings.TrimPrefix(line, "data: ")
			}
		}
	}()
	return resp, out
}

func next(t *testing.T, ch <-chan sseEvent, want string, within time.Duration) sseEvent {
	t.Helper()
	deadline := time.After(within)
	for {
		select {
		case ev, ok := <-ch:
			if !ok {
				t.Fatalf("stream ended while waiting for %q", want)
			}
			if ev.name == want {
				return ev
			}
		case <-deadline:
			t.Fatalf("no %q event within %v", want, within)
		}
	}
}

// TestEventStream covers ADR-0013: admin-only SSE with an immediate metrics
// snapshot, storage hints after changes, and the stream ending (with a reauth
// hint) once the session is revoked.
func TestEventStream(t *testing.T) {
	dir := initDir(t)
	r := startWith(t, Options{DataDir: dir, EventHeartbeat: 300 * time.Millisecond})

	if resp, _ := openStream(t, r, ""); resp.StatusCode != 401 {
		t.Fatalf("anonymous stream: %d", resp.StatusCode)
	}

	r.loginAs(t, "admin", adminPW)
	code, _ := r.do(t, "POST", "/api/v1/admin/users", map[string]any{"username": "ana", "password": "otra clave muy segura", "role": "standard"}, nil)
	if code != 201 {
		t.Fatalf("create user: %d", code)
	}
	adminTok := r.token

	resp, ch := openStream(t, r, adminTok)
	if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("stream: %d %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	ev := next(t, ch, "metrics", 2*time.Second)
	var m map[string]any
	if err := json.Unmarshal([]byte(ev.data), &m); err != nil || m["process"] == nil || m["collectedAt"] == nil {
		t.Fatalf("metrics snapshot: %v %s", err, ev.data)
	}

	code, _ = r.do(t, "POST", "/api/v1/admin/storage/areas", map[string]string{"name": "Prueba", "path": t.TempDir(), "kind": "folder"}, nil)
	if code != 201 {
		t.Fatalf("create area: %d", code)
	}
	next(t, ch, "storage", 2*time.Second)

	// A standard user may not subscribe.
	r.loginAs(t, "ana", "otra clave muy segura")
	if resp, _ := openStream(t, r, r.token); resp.StatusCode != 403 {
		t.Fatalf("standard user stream: %d", resp.StatusCode)
	}

	// Logging out (revoking the session) ends the admin stream within a heartbeat.
	r.token = adminTok
	if code, _ = r.do(t, "POST", "/api/v1/auth/logout", nil, nil); code != 204 {
		t.Fatalf("logout: %d", code)
	}
	next(t, ch, "reauth", 3*time.Second)
	select {
	case _, ok := <-ch:
		for ok {
			_, ok = <-ch
		}
	case <-time.After(3 * time.Second):
		t.Fatal("stream still open after revocation")
	}

	// Shutdown with a stream open must not wait for the stream.
	r.loginAs(t, "admin", adminPW)
	openStream(t, r, r.token)
	t0 := time.Now()
	r.stop(t)
	if d := time.Since(t0); d > 5*time.Second {
		t.Fatalf("shutdown took %v with an open stream", d)
	}
}
