package logging

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRedaction(t *testing.T) {
	var buf bytes.Buffer
	l := New(&buf, ParseLevel("info"), false)
	l.Info("login", "user", "ana", "password", "hunter2", "access_token", "abc", "X-Auth-Token", "zzz")
	out := buf.String()
	for _, leaked := range []string{"hunter2", "abc", "zzz"} {
		if strings.Contains(out, leaked) {
			t.Fatalf("secret %q leaked into log: %s", leaked, out)
		}
	}
	if !strings.Contains(out, `"user":"ana"`) {
		t.Fatalf("non-sensitive attribute missing: %s", out)
	}
}

func TestRotationKeepsMaxFiles(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "server.log")
	r, err := OpenRotating(p, 100, 2, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	i := 0
	r.now = func() time.Time { i++; return base.Add(time.Duration(i) * time.Second) }
	line := []byte(strings.Repeat("x", 60) + "\n")
	for range 10 {
		if _, err := r.Write(line); err != nil {
			t.Fatal(err)
		}
	}
	r.Close()
	rotated, _ := filepath.Glob(p + ".*")
	if len(rotated) != 2 {
		t.Fatalf("expected 2 rotated files, got %d: %v", len(rotated), rotated)
	}
	if fi, err := os.Stat(p); err != nil || fi.Size() > 100 {
		t.Fatalf("current log missing or oversized: %v", err)
	}
}
