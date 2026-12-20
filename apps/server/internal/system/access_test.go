package system

import (
	"context"
	"net"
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
	a := ReadAccess(context.Background(), "", 8443, "KB-CLOUD VALHALLA Server", "KB-CLOUD VALHALLA Server (Tailscale)", "KB-CLOUD VALHALLA Server (Internet)", true)
	if a.Port != 8443 || !a.AllAddresses || a.Addresses == nil || a.VPNAddresses == nil {
		t.Fatalf("unexpected %+v", a)
	}
	for _, x := range a.Addresses {
		if !strings.HasPrefix(x.URL, "https://"+x.Address+":8443") {
			t.Errorf("bad url %+v", x)
		}
	}
	if b := ReadAccess(context.Background(), "127.0.0.1", 8443, "x", "y", "z", false); b.AllAddresses || len(b.Addresses) != 0 {
		t.Errorf("loopback-only listener must offer no LAN address: %+v", b)
	}
}

func TestOSAccessInfoNeverBlocksLong(t *testing.T) {
	old := accessWait
	accessWait = 50 * time.Millisecond
	defer func() { accessWait = old }()
	start := time.Now()
	osAccessInfo(context.Background(), "x", "y", "z")
	osAccessInfo(context.Background(), "x", "y", "z")
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("took %v", d)
	}
}

func TestTailscaleDetection(t *testing.T) {
	for _, n := range []string{"Tailscale", "tailscale0"} {
		if !tailscaleAdapter(n) {
			t.Errorf("%q should be Tailscale's", n)
		}
	}
	if tailscaleAdapter("Wi-Fi") {
		t.Error("Wi-Fi is not Tailscale")
	}
	for ip, in := range map[string]bool{"100.64.0.1": true, "100.101.102.5": true, "100.127.255.254": true, "100.128.0.1": false, "192.168.1.110": false} {
		if got := tailscaleNet.Contains(net.ParseIP(ip)); got != in {
			t.Errorf("%s: got %v", ip, got)
		}
	}
}

func TestParseTailscale(t *testing.T) {
	out := []byte(`{"Version":"1.80.0","BackendState":"Running","TailscaleIPs":["100.101.102.5","fd7a:115c:a1e0::5"],
	  "Self":{"HostName":"KB-SERVER","DNSName":"kb-server.tail1234.ts.net.","Online":true},"Peer":null}`)
	ts := parseTailscale(out, Tailscale{Installed: true, IPs: []string{}})
	if ts.BackendState == nil || *ts.BackendState != "Running" || ts.DNSName == nil || *ts.DNSName != "kb-server.tail1234.ts.net" ||
		len(ts.IPs) != 2 || ts.Online == nil || !*ts.Online {
		t.Fatalf("%+v", ts)
	}
	empty := parseTailscale([]byte(`not json`), Tailscale{Installed: true, IPs: []string{}})
	if empty.BackendState != nil || empty.DNSName != nil || !empty.Installed {
		t.Fatalf("%+v", empty)
	}
}
