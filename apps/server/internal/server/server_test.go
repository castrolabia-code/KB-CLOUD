package server

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/config"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/identity"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/lock"
)

type running struct {
	base   string
	client *http.Client
	cancel context.CancelFunc
	done   chan error
	id     *identity.Identity
}

// start runs a real server over real TLS on a loopback port.
func start(t *testing.T, dataDir string) *running {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	ready := make(chan *identity.Identity, 1)
	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, Options{DataDir: dataDir, Listener: ln, Ready: func(_ string, id *identity.Identity) { ready <- id }})
	}()
	var id *identity.Identity
	select {
	case id = <-ready:
	case err := <-done:
		t.Fatalf("server exited early: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("server did not start")
	}
	pin := id.Fingerprint
	client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{
		InsecureSkipVerify: true, // chain validation replaced by SPKI pinning below (ADR-0004)
		VerifyConnection: func(cs tls.ConnectionState) error {
			if identity.SPKIFingerprint(cs.PeerCertificates[0]) != pin {
				return errors.New("pin mismatch")
			}
			return nil
		},
	}}}
	r := &running{base: "https://" + ln.Addr().String(), client: client, cancel: cancel, done: done, id: id}
	t.Cleanup(func() { r.stop(t) })
	return r
}

func (r *running) stop(t *testing.T) {
	if r.cancel == nil {
		return
	}
	r.cancel()
	r.cancel = nil
	select {
	case err := <-r.done:
		if err != nil {
			t.Errorf("server returned error on shutdown: %v", err)
		}
	case <-time.After(30 * time.Second):
		t.Error("server did not shut down")
	}
}

func (r *running) do(t *testing.T, method, path string, body any, hdr map[string]string) (int, map[string]any) {
	t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, r.base+path, rd)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := r.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func initDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if _, err := Initialize(context.Background(), dir, config.Default()); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestEndToEndLifecycle(t *testing.T) {
	dir := initDir(t)
	if _, err := Initialize(context.Background(), dir, config.Default()); !errors.Is(err, ErrAlreadyInitialized) {
		t.Fatalf("re-init must be refused: %v", err)
	}
	r := start(t, dir)

	code, body := r.do(t, "GET", "/api/v1/health", nil, nil)
	if code != 200 || body["status"] != "ok" || body["apiVersion"] != "v1" {
		t.Fatalf("health: %d %v", code, body)
	}
	code, body = r.do(t, "GET", "/api/v1/server/info", nil, nil)
	if code != 200 || body["spkiSha256"] != r.id.Fingerprint {
		t.Fatalf("info: %d %v", code, body)
	}
	code, body = r.do(t, "GET", "/api/v1/admin/system/metrics", nil, nil)
	if code != 200 || body["memory"] == nil || body["temperatureC"] != nil {
		t.Fatalf("metrics: %d %v", code, body)
	}

	// Register storage over the API.
	disk := t.TempDir()
	code, body = r.do(t, "POST", "/api/v1/admin/storage/areas", map[string]string{"name": "Nube Castro", "path": disk, "kind": "folder"}, nil)
	if code != 201 || body["status"] != "available" {
		t.Fatalf("create area: %d %v", code, body)
	}
	areaID := body["id"].(string)

	// Conflicts and validation map to stable error codes.
	code, body = r.do(t, "POST", "/api/v1/admin/storage/areas", map[string]string{"name": "Nube Castro", "path": t.TempDir(), "kind": "folder"}, nil)
	if code != 409 || body["error"].(map[string]any)["code"] != "storage.area_exists" {
		t.Fatalf("dup: %d %v", code, body)
	}
	code, _ = r.do(t, "POST", "/api/v1/admin/storage/areas", map[string]any{"name": "x", "bogus": 1}, nil)
	if code != 400 {
		t.Fatalf("unknown field accepted: %d", code)
	}

	// CSRF protections.
	code, body = r.do(t, "POST", "/api/v1/admin/storage/check", map[string]string{}, map[string]string{"Sec-Fetch-Site": "cross-site"})
	if code != 403 || body["error"].(map[string]any)["code"] != "csrf_rejected" {
		t.Fatalf("cross-site: %d %v", code, body)
	}
	req, _ := http.NewRequest("POST", r.base+"/api/v1/admin/storage/check", bytes.NewReader([]byte("a=b")))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := r.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 415 {
		t.Fatalf("form post accepted: %d", resp.StatusCode)
	}
	if resp.Header.Get("X-Content-Type-Options") != "nosniff" || resp.Header.Get("X-Request-Id") == "" {
		t.Fatal("security headers missing")
	}

	code, _ = r.do(t, "GET", "/api/v1/nope", nil, nil)
	if code != 404 {
		t.Fatalf("404 expected, got %d", code)
	}

	// Unregistering removes the area but keeps files on disk.
	code, _ = r.do(t, "DELETE", "/api/v1/admin/storage/areas/"+areaID, nil, nil)
	if code != 204 {
		t.Fatalf("delete: %d", code)
	}
	code, _ = r.do(t, "GET", "/api/v1/admin/storage/areas/"+areaID, nil, nil)
	if code != 404 {
		t.Fatalf("deleted area still visible: %d", code)
	}

	// Lock is released after a clean shutdown.
	r.stop(t)
	l, err := lock.Acquire(dir)
	if err != nil {
		t.Fatalf("lock not released after shutdown: %v", err)
	}
	l.Release()
}

func TestPersistenceAcrossRestart(t *testing.T) {
	dir := initDir(t)
	disk := t.TempDir()
	r := start(t, dir)
	code, body := r.do(t, "POST", "/api/v1/admin/storage/areas", map[string]string{"name": "fotos", "path": disk, "kind": "external_hdd"}, nil)
	if code != 201 {
		t.Fatalf("%d %v", code, body)
	}
	fp := r.id.Fingerprint
	r.stop(t)

	r2 := start(t, dir)
	if r2.id.Fingerprint != fp {
		t.Fatal("identity changed across restart")
	}
	code, body = r2.do(t, "GET", "/api/v1/admin/storage/areas", nil, nil)
	items := body["items"].([]any)
	if code != 200 || len(items) != 1 || items[0].(map[string]any)["name"] != "fotos" {
		t.Fatalf("areas lost: %d %v", code, body)
	}
	// WAL was checkpointed on clean shutdown of the first run.
	r2.stop(t)
	if fi, err := os.Stat(filepath.Join(dir, config.DirDB, "kbcloud.db-wal")); err == nil && fi.Size() > 0 {
		t.Fatalf("WAL not truncated on clean shutdown (%d bytes)", fi.Size())
	}
}

func TestSecondInstanceRefused(t *testing.T) {
	dir := initDir(t)
	start(t, dir)
	err := Run(context.Background(), Options{DataDir: dir})
	if !errors.Is(err, lock.ErrLocked) {
		t.Fatalf("expected ErrLocked, got %v", err)
	}
}

func TestUninitializedRefused(t *testing.T) {
	err := Run(context.Background(), Options{DataDir: t.TempDir()})
	if !errors.Is(err, config.ErrNotInitialized) {
		t.Fatalf("expected ErrNotInitialized, got %v", err)
	}
}
