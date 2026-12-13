package system

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestVirtualAdapter(t *testing.T) {
	for _, n := range []string{"vEthernet (WSL)", "VirtualBox Host-Only Network", "docker0", "Loopback Pseudo-Interface 1"} {
		if !virtualAdapter(n) {
			t.Errorf("%q should be virtual", n)
		}
	}
	for _, n := range []string{"Wi-Fi", "Ethernet", "eth0", "wlan0"} {
		if virtualAdapter(n) {
			t.Errorf("%q should not be virtual", n)
		}
	}
}

func TestReadAccess(t *testing.T) {
	a := ReadAccess(context.Background(), "", 8443, "KB-CLOUD VALHALLA Server", true)
	if a.Port != 8443 || !a.AllAddresses || a.Addresses == nil {
		t.Fatalf("unexpected %+v", a)
	}
	for _, x := range a.Addresses {
		if !strings.HasPrefix(x.URL, "https://"+x.Address+":8443") {
			t.Errorf("bad url %+v", x)
		}
	}
	if b := ReadAccess(context.Background(), "127.0.0.1", 8443, "x", false); b.AllAddresses || len(b.Addresses) != 0 {
		t.Errorf("loopback-only listener must offer no LAN address: %+v", b)
	}
}

func TestOSAccessInfoNeverBlocksLong(t *testing.T) {
	old := accessWait
	accessWait = 50 * time.Millisecond
	defer func() { accessWait = old }()
	start := time.Now()
	osAccessInfo(context.Background(), "x")
	osAccessInfo(context.Background(), "x")
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("took %v", d)
	}
}
