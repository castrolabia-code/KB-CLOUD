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

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/auth"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/config"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/identity"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/lock"
)

const adminPW = "clave de prueba segura"

type running struct {
	token  string // bearer token used by do() when set
	base   string
	client *http.Client
	cancel context.CancelFunc
	done   chan error
	id     *identity.Identity
}

// start runs a real server over real TLS on a loopback port.
func start(t *testing.T, dataDir string) *running {
	t.Helper()
	return startWith(t, Options{DataDir: dataDir})
}

// startWith is start with explicit options (DataDir, Listener and Ready are set here).
func startWith(t *testing.T, opts Options) *running {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	ready := make(chan *identity.Identity, 1)
	done := make(chan error, 1)
	go func() {
		opts.Listener = ln
		opts.Ready = func(_ string, id *identity.Identity) { ready <- id }
		done <- Run(ctx, opts)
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
	if r.token != "" {
		req.Header.Set("Authorization", "Bearer "+r.token)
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
	if _, err := Initialize(context.Background(), dir, config.Default(), &auth.NewUser{Username: "admin", Password: adminPW}); err != nil {
		t.Fatal(err)
	}
	return dir
}

// loginAs authenticates over the real API and stores the token on r.
func (r *running) loginAs(t *testing.T, user, pass string) {
	t.Helper()
	r.token = ""
	code, body := r.do(t, "POST", "/api/v1/auth/login", map[string]string{"username": user, "password": pass, "deviceName": "test", "deviceKind": "cli"}, nil)
	if code != 200 {
		t.Fatalf("login %s: %d %v", user, code, body)
	}
	r.token = body["accessToken"].(string)
}

func errCode(body map[string]any) any {
	if e, ok := body["error"].(map[string]any); ok {
		return e["code"]
	}
	return nil
}

func TestEndToEndLifecycle(t *testing.T) {
	dir := initDir(t)
	if _, err := Initialize(context.Background(), dir, config.Default(), nil); !errors.Is(err, ErrAlreadyInitialized) {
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
	// Admin endpoints require an administrator token.
	code, body = r.do(t, "GET", "/api/v1/admin/system/metrics", nil, nil)
	if code != 401 || errCode(body) != "unauthorized" {
		t.Fatalf("unauthenticated admin access: %d %v", code, body)
	}
	r.loginAs(t, "admin", adminPW)
	code, body = r.do(t, "GET", "/api/v1/admin/system/metrics", nil, nil)
	if code != 200 || body["memory"] == nil || body["temperatureC"] != nil {
		t.Fatalf("metrics: %d %v", code, body)
	}
	code, body = r.do(t, "GET", "/api/v1/admin/system/access", nil, nil)
	if _, ok := body["addresses"].([]any); code != 200 || !ok || body["port"] == nil {
		t.Fatalf("access: %d %v", code, body)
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
	r.loginAs(t, "admin", adminPW)
	code, body := r.do(t, "POST", "/api/v1/admin/storage/areas", map[string]string{"name": "fotos", "path": disk, "kind": "external_hdd"}, nil)
	if code != 201 {
		t.Fatalf("%d %v", code, body)
	}
	fp := r.id.Fingerprint
	r.stop(t)

	r2 := start(t, dir)
	r2.loginAs(t, "admin", adminPW)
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

func TestAuthOverHTTP(t *testing.T) {
	dir := initDir(t)
	r := start(t, dir)

	code, body := r.do(t, "POST", "/api/v1/auth/login", map[string]string{"username": "admin", "password": "nope nope nope", "deviceName": "x", "deviceKind": "cli"}, nil)
	if code != 401 || errCode(body) != "auth.invalid_credentials" {
		t.Fatalf("bad login: %d %v", code, body)
	}

	r.loginAs(t, "admin", adminPW)
	code, body = r.do(t, "POST", "/api/v1/admin/users", map[string]any{"username": "bob", "role": "standard", "password": "123"}, nil)
	if code != 400 || errCode(body) != "auth.password_too_short" {
		t.Fatalf("weak password: %d %v", code, body)
	}
	code, body = r.do(t, "POST", "/api/v1/admin/users", map[string]any{"username": "bob", "role": "standard", "password": "el gato duerme en la silla"}, nil)
	if code != 201 || body["role"] != "standard" || body["passwordHash"] != nil {
		t.Fatalf("create user: %d %v", code, body)
	}
	bobID := body["id"].(string)
	code, body = r.do(t, "PATCH", "/api/v1/admin/users/"+bobID, map[string]any{"quotaBytes": 1073741824}, nil)
	if code != 200 || body["quotaBytes"].(float64) != 1073741824 {
		t.Fatalf("quota: %d %v", code, body)
	}
	adminID := ""
	code, body = r.do(t, "GET", "/api/v1/auth/me", nil, nil)
	if code == 200 {
		adminID = body["user"].(map[string]any)["id"].(string)
	}
	code, body = r.do(t, "DELETE", "/api/v1/admin/users/"+adminID, nil, nil)
	if code != 409 || errCode(body) != "user.last_admin" {
		t.Fatalf("delete last admin: %d %v", code, body)
	}

	// A standard user cannot use admin endpoints.
	r.loginAs(t, "bob", "el gato duerme en la silla")
	code, body = r.do(t, "GET", "/api/v1/admin/users", nil, nil)
	if code != 403 || errCode(body) != "forbidden" {
		t.Fatalf("standard user on admin API: %d %v", code, body)
	}
	code, body = r.do(t, "GET", "/api/v1/auth/sessions", nil, nil)
	if code != 200 || len(body["items"].([]any)) != 1 {
		t.Fatalf("own sessions: %d %v", code, body)
	}
	// Logout invalidates the token.
	if code, _ = r.do(t, "POST", "/api/v1/auth/logout", nil, nil); code != 204 {
		t.Fatalf("logout: %d", code)
	}
	if code, _ = r.do(t, "GET", "/api/v1/auth/me", nil, nil); code != 401 {
		t.Fatalf("token valid after logout: %d", code)
	}

	// The activity log recorded the logins (and never the passwords).
	r.loginAs(t, "admin", adminPW)
	code, body = r.do(t, "GET", "/api/v1/admin/activity?limit=200", nil, nil)
	raw, _ := json.Marshal(body)
	if code != 200 || !bytes.Contains(raw, []byte("auth.login")) || bytes.Contains(raw, []byte(adminPW)) || bytes.Contains(raw, []byte("nope nope")) {
		t.Fatalf("activity log: %d %s", code, raw)
	}

	// Brute force is throttled with Retry-After.
	r.token = ""
	var last int
	var resp *http.Response
	for i := 0; i < 6; i++ {
		b, _ := json.Marshal(map[string]string{"username": "bob", "password": "guess guess guess", "deviceName": "x", "deviceKind": "cli"})
		req, _ := http.NewRequest("POST", r.base+"/api/v1/auth/login", bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		var err error
		resp, err = r.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		last = resp.StatusCode
	}
	if last != 429 || resp.Header.Get("Retry-After") == "" {
		t.Fatalf("throttling: status %d retry-after %q", last, resp.Header.Get("Retry-After"))
	}
}
