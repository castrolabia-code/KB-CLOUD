package httpapi

import (
	"net/http/httptest"
	"testing"
)

func TestRemoteIPTunnelHeader(t *testing.T) {
	defer trustTunnelHeader.Store(false)
	req := func(peer string) string {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = peer
		r.Header.Set("CF-Connecting-IP", "203.0.113.7")
		return remoteIP(r)
	}
	trustTunnelHeader.Store(false)
	if got := req("127.0.0.1:5000"); got != "127.0.0.1" {
		t.Fatalf("header believed without a tunnel: %s", got)
	}
	trustTunnelHeader.Store(true)
	if got := req("127.0.0.1:5000"); got != "203.0.113.7" {
		t.Fatalf("tunnel visitor: %s", got)
	}
	// A device of the network (or anyone not on this PC) cannot claim another address.
	if got := req("192.168.1.20:5000"); got != "192.168.1.20" {
		t.Fatalf("spoofed from the LAN: %s", got)
	}
}

func TestClassifyIP(t *testing.T) {
	s := func(v string) *string { return &v }
	for ip, want := range map[string]string{
		"127.0.0.1": "local", "::1": "local", "192.168.1.20": "lan", "10.0.0.5": "lan", "fe80::1": "lan",
		"100.101.102.5": "vpn", "fd7a:115c:a1e0::1": "vpn", "203.0.113.7": "internet", "garbage": "unknown",
	} {
		if got := classifyIP(s(ip)); got != want {
			t.Errorf("%s: %s, want %s", ip, got, want)
		}
	}
	if classifyIP(nil) != "unknown" {
		t.Error("nil")
	}
}
