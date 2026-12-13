//go:build windows

package system

import "testing"

func TestParseProfiles(t *testing.T) {
	m := parseProfiles([]byte(`{"Name":"Casa","InterfaceAlias":"Wi-Fi","Category":"Public"}`))
	if m["Wi-Fi"] != (NetworkProfile{Name: "Casa", Category: "public"}) {
		t.Fatalf("got %v", m)
	}
	m = parseProfiles([]byte(`[{"Name":"A","InterfaceAlias":"Ethernet","Category":"Private"},{"Name":"B","InterfaceAlias":"X","Category":"DomainAuthenticated"}]`))
	if m["Ethernet"].Category != "private" || m["X"].Category != "domain" {
		t.Fatalf("got %v", m)
	}
	if parseProfiles([]byte("")) != nil || parseProfiles([]byte("garbage")) != nil {
		t.Fatal("bad input must yield nil")
	}
}
