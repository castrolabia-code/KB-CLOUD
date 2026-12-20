package system

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

func TestClassifyWAN(t *testing.T) {
	for ip, want := range map[string]string{"181.45.10.20": "public", "100.72.1.2": "cgnat", "192.168.0.10": "private", "10.1.2.3": "private"} {
		if got := ClassifyWAN(netip.MustParseAddr(ip)); got != want {
			t.Errorf("%s: %s, want %s", ip, got, want)
		}
	}
}

func TestIGDExternalIP(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/desc.xml":
			_, _ = w.Write([]byte(`<?xml version="1.0"?><root><device><deviceType>urn:schemas-upnp-org:device:InternetGatewayDevice:1</deviceType><modelName>Router X</modelName>
<deviceList><device><deviceList><device><serviceList><service><serviceType>urn:schemas-upnp-org:service:WANIPConnection:1</serviceType><controlURL>/ctl</controlURL></service></serviceList></device></deviceList></device></deviceList></device></root>`))
		case "/ctl":
			if !strings.Contains(r.Header.Get("SOAPAction"), "GetExternalIPAddress") {
				http.Error(w, "bad", 400)
				return
			}
			_, _ = w.Write([]byte(`<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:GetExternalIPAddressResponse xmlns:u="urn:schemas-upnp-org:service:WANIPConnection:1"><NewExternalIPAddress>181.45.10.20</NewExternalIPAddress></u:GetExternalIPAddressResponse></s:Body></s:Envelope>`))
		}
	}))
	defer srv.Close()
	// The test server listens on 127.0.0.1, which the local-only client refuses on purpose.
	old := localHTTP
	localHTTP = srv.Client()
	defer func() { localHTTP = old }()
	ctl, svc, model, err := igdControl(context.Background(), srv.URL+"/desc.xml")
	if err != nil || model != "Router X" || !strings.HasSuffix(ctl, "/ctl") {
		t.Fatalf("igdControl: %q %q %q %v", ctl, svc, model, err)
	}
	ip, err := externalIP(context.Background(), ctl, svc)
	if err != nil || ip.String() != "181.45.10.20" {
		t.Fatalf("externalIP: %v %v", ip, err)
	}
	if _, err := old.Get(srv.URL + "/desc.xml"); err == nil {
		t.Fatal("the UPnP client must refuse addresses outside the home network")
	}
}
