package identity

import (
	"crypto/tls"
	"crypto/x509"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestLoadOrCreateIsStable(t *testing.T) {
	dir := t.TempDir()
	a, created, err := LoadOrCreate(dir, "test")
	if err != nil || !created {
		t.Fatalf("create: %v %v", created, err)
	}
	b, created, err := LoadOrCreate(dir, "test")
	if err != nil || created {
		t.Fatalf("reload: %v %v", created, err)
	}
	if a.ServerID != b.ServerID || a.Fingerprint != b.Fingerprint {
		t.Fatal("identity changed across reloads")
	}
	fi, _ := os.Stat(filepath.Join(Dir(dir), keyFile))
	if runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 { // Windows: protected by data-dir ACL
		t.Fatalf("key permissions %v", fi.Mode())
	}
	// Renewal keeps the pinned fingerprint.
	if err := b.Renew("test"); err != nil {
		t.Fatal(err)
	}
	if b.Fingerprint != SPKIFingerprint(b.Cert) {
		t.Fatal("fingerprint changed after renewal")
	}
}

// TestPinnedClient demonstrates the client-side verification model: system
// roots are not used; the server is accepted only if its SPKI matches the pin.
func TestPinnedClient(t *testing.T) {
	id, _, err := LoadOrCreate(t.TempDir(), "test")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) }))
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{id.TLS}, MinVersion: tls.VersionTLS12}
	srv.StartTLS()
	defer srv.Close()

	client := func(pin string) *http.Client {
		return &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{
			InsecureSkipVerify: true, // replaced by VerifyConnection below; chain validation is meaningless for a pinned self-signed key
			VerifyConnection: func(cs tls.ConnectionState) error {
				if len(cs.PeerCertificates) == 0 || SPKIFingerprint(cs.PeerCertificates[0]) != pin {
					return x509.UnknownAuthorityError{}
				}
				return nil
			},
		}}}
	}
	if _, err := client(id.Fingerprint).Get(srv.URL); err != nil {
		t.Fatalf("pinned client rejected correct server: %v", err)
	}
	if _, err := client("00" + id.Fingerprint[2:]).Get(srv.URL); err == nil {
		t.Fatal("pinned client accepted wrong fingerprint")
	}
	// A default client (system roots) must reject the self-signed cert.
	if _, err := http.Get(srv.URL); err == nil {
		t.Fatal("default client accepted self-signed certificate")
	}
	_ = net.IPv4len
}

func TestFormatFingerprint(t *testing.T) {
	if got := FormatFingerprint("abcd1234ef"); got != "ABCD:1234:EF" {
		t.Fatal(got)
	}
}
