package updates

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func sample(pkg []byte) *Manifest {
	sum := sha256.Sum256(pkg)
	return &Manifest{
		Format: Format, Product: Product, Version: "0.4.0", Released: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC),
		Notes: "Cambios", Schema: 13, MinClientVersion: "0.3.0",
		Artifacts: []Artifact{{Kind: KindClientInstaller, Name: "KB-CLOUD-Setup.exe", URL: "pkg/KB-CLOUD-Setup.exe", Size: int64(len(pkg)), SHA256: hex.EncodeToString(sum[:])}},
	}
}

func TestCompare(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"0.3.0", "0.3.0", 0}, {"0.4.0", "0.3.9", 1}, {"0.3.0-dev", "0.3.0", -1}, {"1.0.0", "0.99.99", 1},
		{"0.3.0-rc.2", "0.3.0-rc.10", -1}, {"0.3.0-rc.1", "0.3.0-rc", 1}, {"0.3.0-alpha", "0.3.0-beta", -1},
		{"0.3.10", "0.3.9", 1}, {"bad", "0.0.1", -1},
	}
	for _, c := range cases {
		if got := Compare(c.a, c.b); got != c.want {
			t.Errorf("Compare(%q, %q) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

func TestSignVerify(t *testing.T) {
	pub, priv, _ := GenerateKey()
	_, other, _ := GenerateKey()
	raw, err := Sign(sample([]byte("x")), priv)
	if err != nil {
		t.Fatal(err)
	}
	m, by, err := Verify(raw, []string{FormatKey(pub)})
	if err != nil || m.Version != "0.4.0" || by != FormatKey(pub) {
		t.Fatalf("verify: %v %v %q", m, err, by)
	}
	if _, _, err := Verify(raw, nil); !errors.Is(err, ErrNoKeys) {
		t.Fatalf("no keys: %v", err)
	}
	if _, _, err := Verify(raw, []string{FormatKey(other.Public().(ed25519.PublicKey))}); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("wrong key: %v", err)
	}
	// Tampered payload: same signature, different version.
	var env Envelope
	_ = json.Unmarshal(raw, &env)
	p, _ := base64.StdEncoding.DecodeString(env.Payload)
	env.Payload = base64.StdEncoding.EncodeToString([]byte(strings.Replace(string(p), "0.4.0", "9.9.9", 1)))
	bad, _ := json.Marshal(env)
	if _, _, err := Verify(bad, []string{FormatKey(pub)}); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("tampered: %v", err)
	}
}

func TestValidateRejectsUnsafeArtifacts(t *testing.T) {
	for _, name := range []string{"../x.exe", ".hidden", "a/b.exe", "a\\b.exe", ""} {
		m := sample([]byte("x"))
		m.Artifacts[0].Name = name
		if err := m.Validate(); err == nil {
			t.Errorf("name %q accepted", name)
		}
	}
	m := sample([]byte("x"))
	m.Artifacts[0].Kind = "script"
	if m.Validate() == nil {
		t.Error("unknown kind accepted")
	}
	m = sample([]byte("x"))
	m.Product = "other"
	if m.Validate() == nil {
		t.Error("other product accepted")
	}
}

func TestParseKey(t *testing.T) {
	pub, _, _ := GenerateKey()
	k, err := ParseKey("  " + FormatKey(pub) + "\n")
	if err != nil || !k.Equal(pub) {
		t.Fatal(err)
	}
	for _, s := range []string{"", "kbup1:abc", base64.RawURLEncoding.EncodeToString(pub)} {
		if _, err := ParseKey(s); err == nil {
			t.Errorf("%q accepted", s)
		}
	}
}

func TestServiceCheckDownloadServe(t *testing.T) {
	pkg := []byte(strings.Repeat("instalador ", 1000))
	pub, priv, _ := GenerateKey()
	raw, _ := Sign(sample(pkg), priv)
	corrupt := false
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rel/kbcloud-update.json":
			_, _ = w.Write(raw)
		case "/rel/pkg/KB-CLOUD-Setup.exe":
			b := pkg
			if corrupt {
				b = append([]byte{'X'}, pkg[1:]...)
			}
			_, _ = w.Write(b)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	set := Settings{Source: srv.URL + "/rel/kbcloud-update.json"}
	var events []string
	s := &Service{DataDir: t.TempDir(), Version: "0.3.0", Schema: 12, Settings: func() Settings { return set }, Client: srv.Client,
		Notify: func(typ string, _ any) { events = append(events, typ) }}

	if _, err := s.Check(context.Background()); !errors.Is(err, ErrNoKeys) {
		t.Fatalf("check without keys: %v", err)
	}
	if st := s.Status(); st.LastError == nil || *st.LastError != ProblemNoKeys {
		t.Fatalf("status: %+v", st)
	}
	set.TrustedKeys = []string{FormatKey(pub)}
	st, err := s.Check(context.Background())
	if err != nil || st.Available == nil || !st.Newer || !st.Migrates || st.LastError != nil {
		t.Fatalf("check: %+v %v", st, err)
	}
	if len(events) != 1 || events[0] != "update.available" {
		t.Fatalf("events %v", events)
	}

	// Not downloaded yet.
	if _, _, _, err := s.Open("KB-CLOUD-Setup.exe"); !errors.Is(err, ErrNotAvailable) {
		t.Fatalf("open before download: %v", err)
	}
	// A corrupted package is refused and nothing is kept.
	corrupt = true
	if err := s.StartDownload(); err != nil {
		t.Fatal(err)
	}
	if err := s.Download(context.Background()); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("corrupt download: %v", err)
	}
	if st := s.Status(); len(st.Downloaded) != 0 || *st.LastError != ProblemDownload {
		t.Fatalf("after corrupt: %+v", st)
	}
	// An old version folder is removed after a good download.
	old := filepath.Join(s.DataDir, "updates", "v0.3.5")
	_ = os.MkdirAll(old, 0o700)
	corrupt = false
	_ = s.StartDownload()
	if err := s.Download(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatal("old version kept")
	}
	f, a, _, err := s.Open("KB-CLOUD-Setup.exe")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(f)
	f.Close()
	if string(b) != string(pkg) || a.Kind != KindClientInstaller {
		t.Fatal("served bytes differ")
	}

	// Removing the key makes the stored manifest stop counting.
	set.TrustedKeys = nil
	if st := s.Status(); st.Available != nil {
		t.Fatal("manifest still trusted after removing the key")
	}
	// Builtin keys count too, and state survives a restart.
	s2 := &Service{DataDir: s.DataDir, Version: "0.4.0", BuiltinKeys: []string{FormatKey(pub)}, Settings: func() Settings { return set }}
	if st := s2.Status(); st.Available == nil || st.Newer || len(st.Downloaded) != 1 {
		t.Fatalf("restart: %+v", st)
	}
}

func TestImportAndSourceRules(t *testing.T) {
	pub, priv, _ := GenerateKey()
	raw, _ := Sign(sample([]byte("x")), priv)
	s := &Service{DataDir: t.TempDir(), Version: "0.3.0", Settings: func() Settings { return Settings{TrustedKeys: []string{FormatKey(pub)}} }}
	if _, err := s.Check(context.Background()); !errors.Is(err, ErrNoSource) {
		t.Fatalf("no source: %v", err)
	}
	st, err := s.Import(raw)
	if err != nil || st.Available == nil {
		t.Fatal(err)
	}
	// Relative package URL without a source cannot be downloaded.
	_ = s.StartDownload()
	if err := s.Download(context.Background()); err == nil {
		t.Fatal("relative download without source")
	}
	if _, err := s.Import([]byte(`{"payload":"e30=","signatures":[]}`)); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("unsigned: %v", err)
	}
	for _, src := range []string{"http://x/y.json", "https://u:p@x/y", "ftp://x"} {
		if CheckSource(src) == nil {
			t.Errorf("%q accepted", src)
		}
	}
}
