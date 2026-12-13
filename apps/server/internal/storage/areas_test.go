package storage

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/db"
)

func newManager(t *testing.T) *Manager {
	t.Helper()
	ctx := context.Background()
	dataDir := t.TempDir()
	d, err := db.Open(ctx, filepath.Join(dataDir, "db", db.FileName))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	if _, err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	return &Manager{DB: d.DB, DataDir: dataDir, ServerID: "srv-test"}
}

func TestRegisterAndDisconnect(t *testing.T) {
	ctx := context.Background()
	m := newManager(t)
	disk := t.TempDir()
	a, err := m.Register(ctx, "admin", "Disco Externo 1TB", disk, "external_hdd")
	if err != nil {
		t.Fatal(err)
	}
	if a.Status != StatusAvailable || a.Capacity == nil {
		t.Fatalf("unexpected area %+v", a)
	}
	if _, err := os.Stat(filepath.Join(disk, MarkerName)); err != nil {
		t.Fatal("marker not written")
	}

	// Simulate unplugging: the directory disappears.
	moved := disk + "-unplugged"
	if err := os.Rename(disk, moved); err != nil {
		t.Fatal(err)
	}
	changed, err := m.CheckAll(ctx)
	if err != nil || len(changed) != 1 || changed[0].Status != StatusUnavailable {
		t.Fatalf("expected unavailable: %+v %v", changed, err)
	}

	// Another (empty) disk appears at the same path: must NOT be treated as the area.
	os.Mkdir(disk, 0o700)
	changed, _ = m.CheckAll(ctx)
	if len(changed) != 1 || changed[0].Status != StatusMarkerMismatch {
		t.Fatalf("expected marker_mismatch: %+v", changed)
	}

	// The original disk is reconnected under a different path (new drive letter).
	if _, err := m.Relocate(ctx, "admin", a.ID, disk); !errors.Is(err, ErrMarkerMismatch) {
		t.Fatalf("relocate to wrong disk must fail, got %v", err)
	}
	got, err := m.Relocate(ctx, "admin", a.ID, moved)
	if err != nil || got.Status != StatusAvailable || got.Path != moved {
		t.Fatalf("relocate failed: %+v %v", got, err)
	}
}

func TestRegisterRejections(t *testing.T) {
	ctx := context.Background()
	m := newManager(t)
	base := t.TempDir()
	if _, err := m.Register(ctx, "a", "x", filepath.Join(base, "missing"), "folder"); !errors.Is(err, ErrNotDirectory) {
		t.Fatalf("missing dir: %v", err)
	}
	if _, err := m.Register(ctx, "a", "x", "relative/path", "folder"); !errors.Is(err, ErrInvalidAreaInput) {
		t.Fatalf("relative: %v", err)
	}
	if _, err := m.Register(ctx, "a", "x", m.DataDir, "folder"); !errors.Is(err, ErrAreaOverlap) {
		t.Fatalf("data dir: %v", err)
	}
	// A relative DataDir must still be detected as overlapping.
	wd, _ := os.Getwd()
	if rel, err := filepath.Rel(wd, m.DataDir); err == nil {
		abs := m.DataDir
		m.DataDir = rel
		if _, err := m.Register(ctx, "a", "x", abs, "folder"); !errors.Is(err, ErrAreaOverlap) {
			t.Fatalf("relative data dir: %v", err)
		}
		m.DataDir = abs
	}
	if _, err := m.Register(ctx, "a", "data", base, "folder"); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(base, "sub")
	os.Mkdir(sub, 0o700)
	if _, err := m.Register(ctx, "a", "nested", sub, "folder"); !errors.Is(err, ErrAreaOverlap) {
		t.Fatalf("nested: %v", err)
	}
	other := t.TempDir()
	if _, err := m.Register(ctx, "a", "DATA", other, "folder"); !errors.Is(err, ErrAreaExists) {
		t.Fatalf("dup name: %v", err)
	}
	// A folder carrying another registration's marker is refused.
	os.WriteFile(filepath.Join(other, MarkerName), []byte(`{"areaId":"zzz"}`), 0o600)
	if _, err := m.Register(ctx, "a", "foreign", other, "folder"); !errors.Is(err, ErrForeignMarker) {
		t.Fatalf("foreign marker: %v", err)
	}
	if runtime.GOOS != "windows" {
		if _, err := m.Register(ctx, "a", "proc", "/", "folder"); !errors.Is(err, ErrForbiddenPath) {
			t.Fatalf("root: %v", err)
		}
	}
}

func TestUnregisterKeepsFiles(t *testing.T) {
	ctx := context.Background()
	m := newManager(t)
	disk := t.TempDir()
	os.WriteFile(filepath.Join(disk, "foto.jpg"), []byte("data"), 0o600)
	a, err := m.Register(ctx, "admin", "fotos", disk, "folder")
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Unregister(ctx, "admin", a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(disk, "foto.jpg")); err != nil {
		t.Fatal("user file removed on unregister")
	}
}
