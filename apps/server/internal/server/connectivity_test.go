package server

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/config"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/httpapi"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/identity"
)

func TestServerProof(t *testing.T) {
	r := start(t, initDir(t))
	defer r.stop(t)
	nonce := "abcdefghijklmnop0123_-"
	code, body := r.do(t, "GET", "/api/v1/server/proof?nonce="+nonce, nil, nil)
	if code != 200 || body["serverId"] != r.id.ServerID {
		t.Fatalf("%d %v", code, body)
	}
	spki, _ := base64.StdEncoding.DecodeString(body["spki"].(string))
	sig, _ := base64.StdEncoding.DecodeString(body["signature"].(string))
	if !identity.VerifyProof(spki, r.id.Fingerprint, r.id.ServerID, nonce, sig) {
		t.Fatal("proof does not verify against the pinned key")
	}
	if identity.VerifyProof(spki, r.id.Fingerprint, r.id.ServerID, nonce+"x", sig) {
		t.Fatal("proof verified for another nonce (replay)")
	}
	if identity.VerifyProof(spki, strings.Repeat("0", 64), r.id.ServerID, nonce, sig) {
		t.Fatal("proof verified against another pin")
	}
	if code, _ := r.do(t, "GET", "/api/v1/server/proof?nonce=short", nil, nil); code != 400 {
		t.Fatalf("short nonce: %d", code)
	}
}

// A TLS reverse proxy with its own certificate stands in for a Cloudflare
// Tunnel domain: the check must prove the domain leads to this very server,
// and the visitor address must come from CF-Connecting-IP only through it.
func TestConnectivityAndTunnel(t *testing.T) {
	dir := initDir(t)
	r := start(t, dir)
	defer r.stop(t)
	r.loginAs(t, "admin", adminPW)

	code, body := r.do(t, "GET", "/api/v1/admin/connectivity", nil, nil)
	if code != 200 {
		t.Fatalf("%d %v", code, body)
	}
	link := body["pairingLink"].(string)
	if !strings.HasPrefix(link, "kbcloud://add?") || !strings.Contains(link, "fp="+r.id.Fingerprint) || strings.Contains(strings.ToLower(link), "password") {
		t.Fatalf("pairing link %q", link)
	}
	if body["remote"].(map[string]any)["publicUrl"] != nil {
		t.Fatal("no public URL expected yet")
	}
	devs := body["devices"].([]any)
	if len(devs) == 0 || devs[0].(map[string]any)["via"] != "local" {
		t.Fatalf("devices %v", devs)
	}

	// Invalid public URLs are refused; nothing is written.
	for _, bad := range []string{"http://nube.example.com", "https://", "https://x.example.com/path", "https://user:pw@x.example.com"} {
		if code, _ := r.do(t, "PUT", "/api/v1/admin/connectivity/public-url", map[string]string{"publicUrl": bad}, nil); code != 400 {
			t.Errorf("%q accepted: %d", bad, code)
		}
	}

	// The "tunnel": public-looking TLS in front, origin verified with the server certificate (no TLS bypass).
	origin, _ := url.Parse(r.base)
	pool := x509.NewCertPool()
	pool.AddCert(r.id.Cert)
	proxy := httputil.NewSingleHostReverseProxy(origin)
	proxy.Transport = &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, ServerName: "127.0.0.1"}}
	director := proxy.Director
	proxy.Director = func(req *http.Request) { director(req); req.Header.Set("CF-Connecting-IP", "203.0.113.7") }
	edge := httptest.NewTLSServer(proxy)
	defer edge.Close()
	httpapi.PublicURLTransport = edge.Client().Transport
	defer func() { httpapi.PublicURLTransport = nil }()

	if code, body := r.do(t, "PUT", "/api/v1/admin/connectivity/public-url", map[string]string{"publicUrl": edge.URL}, nil); code != 200 {
		t.Fatalf("set: %d %v", code, body)
	}
	c, err := config.Load(dir)
	if err != nil || c.Remote.PublicURL != edge.URL {
		t.Fatalf("not saved: %v %+v", err, c)
	}
	code, body = r.do(t, "POST", "/api/v1/admin/connectivity/check", nil, nil)
	if code != 200 || body["status"] != "ok" {
		t.Fatalf("check through the tunnel: %d %v", code, body)
	}

	// Signing in through the tunnel records the visitor's address, classified as Internet.
	via := &running{base: edge.URL, client: edge.Client()}
	via.loginAs(t, "admin", adminPW)
	_, body = r.do(t, "GET", "/api/v1/admin/connectivity", nil, nil)
	found := false
	for _, d := range body["devices"].([]any) {
		m := d.(map[string]any)
		if m["lastIp"] == "203.0.113.7" && m["via"] == "internet" {
			found = true
		}
	}
	if !found {
		t.Fatalf("tunnel visitor not recorded: %v", body["devices"])
	}

	// A domain that leads to another server is reported as such.
	fake := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"serverId":"` + r.id.ServerID + `","spki":"AAAA","signature":"AAAA"}`))
	}))
	defer fake.Close()
	httpapi.PublicURLTransport = fake.Client().Transport
	r.do(t, "PUT", "/api/v1/admin/connectivity/public-url", map[string]string{"publicUrl": fake.URL}, nil)
	_, body = r.do(t, "POST", "/api/v1/admin/connectivity/check", nil, nil)
	if body["status"] != "error" || body["error"] != "not_this_server" {
		t.Fatalf("impostor accepted: %v", body)
	}

	// Clearing it removes it from the file.
	if code, _ := r.do(t, "PUT", "/api/v1/admin/connectivity/public-url", map[string]string{"publicUrl": ""}, nil); code != 200 {
		t.Fatal("clear failed")
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "config.json"))
	if strings.Contains(string(raw), "publicUrl") {
		t.Fatalf("still in config: %s", raw)
	}

	// Without a session nothing of this is visible.
	r.token = ""
	if code, _ := r.do(t, "GET", "/api/v1/admin/connectivity", nil, nil); code != 401 {
		t.Fatalf("anonymous: %d", code)
	}
}
