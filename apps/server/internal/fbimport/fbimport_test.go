package fbimport

import (
	"net"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/storage"
)

func TestDetectReadsSourcesAndPortWithoutWriting(t *testing.T) {
	dir := t.TempDir()
	nube := filepath.Join(t.TempDir(), "Nube Castro")
	if err := os.Mkdir(nube, 0o755); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port
	cfg := "http:\n  port: " + itoa(port) + "\nserver:\n  database:\n    path: \"fb.sqlite\"\n  sources:\n    - path: \"" + filepath.ToSlash(nube) + "\"\n      name: \"Nube Castro\"\n    - path: \"relativa\"\n      config:\n        readOnly: true\n"
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "fb.sqlite"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	before := snapshot(t, dir)

	r, err := Detect(dir, []storage.Area{{ID: "a1", Name: "Familia", Path: nube}}, port)
	if err != nil {
		t.Fatal(err)
	}
	if r.Port == nil || *r.Port != port || r.PortInUse == nil || !*r.PortInUse || !r.Conflict {
		t.Fatalf("port: %+v", r)
	}
	if r.Database == nil || filepath.Base(*r.Database) != "fb.sqlite" {
		t.Fatalf("database: %v", r.Database)
	}
	if len(r.Sources) != 2 {
		t.Fatalf("sources: %+v", r.Sources)
	}
	s0, s1 := r.Sources[0], r.Sources[1]
	if !s0.Exists || s0.Name != "Nube Castro" || s0.AreaID == nil || *s0.AreaID != "a1" {
		t.Fatalf("s0: %+v", s0)
	}
	if s1.Exists || s1.Problem == nil || *s1.Problem != "missing" || !s1.ReadOnly || s1.Path != filepath.Join(dir, "relativa") {
		t.Fatalf("s1: %+v", s1)
	}
	if after := snapshot(t, dir); after != before {
		t.Fatalf("FileBrowser folder changed: %s -> %s", before, after)
	}
}

func TestDetectOlderLayoutAndMissing(t *testing.T) {
	dir := t.TempDir()
	if _, err := Detect(dir, nil, 8443); err != ErrNotFound {
		t.Fatalf("empty dir: %v", err)
	}
	if _, err := Detect("relative", nil, 8443); err != ErrNotFound {
		t.Fatalf("relative: %v", err)
	}
	cfg := "server:\n  port: 8080\n  database: database.db\n  root: datos\n"
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := Detect(dir, nil, 8443)
	if err != nil {
		t.Fatal(err)
	}
	if r.Port == nil || *r.Port != 8080 || r.Conflict || len(r.Sources) != 1 || r.Sources[0].Path != filepath.Join(dir, "datos") || r.Database != nil {
		t.Fatalf("%+v", r)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte("server: [unclosed"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Detect(dir, nil, 8443); err == nil {
		t.Fatal("bad yaml accepted")
	}
}

func itoa(n int) string { return strconv.Itoa(n) }

func snapshot(t *testing.T, dir string) string {
	t.Helper()
	out := ""
	err := filepath.Walk(dir, func(p string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		out += p + "|" + fi.ModTime().String() + "|" + itoa(int(fi.Size())) + "\n"
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}
