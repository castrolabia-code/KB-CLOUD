package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/config"
)

func TestInternetPeer(t *testing.T) {
	for addr, want := range map[string]bool{
		"127.0.0.1:1": false, "[::1]:1": false, "192.168.1.20:1": false, "10.0.0.2:1": false, "100.101.1.1:1": false,
		"[fe80::1]:1": false, "181.45.10.20:1": true, "[2800:810:1::5]:1": true, "garbage": false,
	} {
		if got := internetPeer(addr); got != want {
			t.Errorf("%s: %v, want %v", addr, got, want)
		}
	}
}

func TestDirectGate(t *testing.T) {
	a := &API{Cfg: &config.Config{Port: 8443}}
	var sawInternet bool
	h := a.directGate(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawInternet = fromInternet(r)
		w.WriteHeader(204)
	}))
	call := func(peer, path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		r.RemoteAddr = peer
		w := httptest.NewRecorder()
		sawInternet = false
		h.ServeHTTP(w, r)
		return w
	}
	if w := call("181.45.10.20:5000", "/api/v1/files/"); w.Code != 403 || !strings.Contains(w.Body.String(), "remote.direct_off") {
		t.Fatalf("off: %d %s", w.Code, w.Body)
	}
	if w := call("192.168.1.20:5000", "/api/v1/admin/users"); w.Code != 204 || sawInternet {
		t.Fatalf("home network: %d", w.Code)
	}
	a.Cfg.Remote.Direct = config.DirectConfig{Enabled: true, Address: "181.45.10.20"}
	if w := call("181.45.10.20:5000", "/api/v1/admin/users"); w.Code != 403 || !strings.Contains(w.Body.String(), "remote.admin_local_only") {
		t.Fatalf("admin from the Internet: %d %s", w.Code, w.Body)
	}
	if w := call("181.45.10.20:5000", "/api/v1/files/"); w.Code != 204 || !sawInternet {
		t.Fatalf("files from the Internet: %d %v", w.Code, sawInternet)
	}
	if got := a.directURL(); got != "https://181.45.10.20:8443/" {
		t.Fatalf("url %s", got)
	}
}

func TestValidateDirect(t *testing.T) {
	for _, c := range []struct {
		d  config.DirectConfig
		ok bool
	}{
		{config.DirectConfig{}, true},
		{config.DirectConfig{Enabled: true}, false},
		{config.DirectConfig{Enabled: true, Address: "181.45.10.20", Port: 443}, true},
		{config.DirectConfig{Enabled: true, Address: "minube.ddns.net"}, true},
		{config.DirectConfig{Enabled: true, Address: "192.168.1.110"}, false},
		{config.DirectConfig{Enabled: true, Address: "100.70.1.1"}, false},
		{config.DirectConfig{Enabled: true, Address: "https://x.com"}, false},
		{config.DirectConfig{Enabled: true, Address: "x.com", Port: 70000}, false},
	} {
		if err := config.ValidateDirect(c.d); (err == nil) != c.ok {
			t.Errorf("%+v: %v", c.d, err)
		}
	}
}
