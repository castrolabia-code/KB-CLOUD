package drops

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/db"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/files"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/storage"
)

func setup(t *testing.T) (*Service, files.Actor, string, string) {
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
	m := &storage.Manager{DB: d.DB, DataDir: dataDir, ServerID: "srv-test"}
	disk := t.TempDir()
	if err := os.Mkdir(filepath.Join(disk, "In"), 0o755); err != nil {
		t.Fatal(err)
	}
	area, err := m.Register(ctx, "admin", "Disco", disk, "folder")
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range []struct{ id, role string }{{"u-admin", "admin"}, {"u-guest", "guest"}} {
		if _, err := d.ExecContext(ctx, `INSERT INTO users(id, username, display_name, role, password_hash) VALUES (?,?,?,?,?)`,
			u.id, u.id, u.id, u.role, "x"); err != nil {
			t.Fatal(err)
		}
	}
	return &Service{DB: d.DB, Files: &files.Service{DB: d.DB, Storage: m}}, files.Actor{ID: "u-admin", Role: "admin"}, area.ID, disk
}

func TestLinkLifecycle(t *testing.T) {
	s, admin, area, disk := setup(t)
	ctx := context.Background()
	if _, _, err := s.Create(ctx, files.Actor{ID: "u-guest", Role: "guest"}, New{AreaID: area, Path: "In", Title: "x", ValidHours: 1, MaxBytes: 10, MaxFiles: 1}); !errors.Is(err, files.ErrAccessDenied) {
		t.Fatalf("guest created a link: %v", err)
	}
	r, tok, err := s.Create(ctx, admin, New{AreaID: area, Path: "In", Title: "Docs", ValidHours: 1, MaxBytes: 10, MaxFiles: 1})
	if err != nil {
		t.Fatal(err)
	}
	var stored string
	_ = s.DB.QueryRow(`SELECT token_hash FROM file_requests WHERE id=?`, r.ID).Scan(&stored)
	if stored == tok || stored != hashToken(tok) {
		t.Fatal("token must be stored only as its hash")
	}
	u, err := s.StartUpload(ctx, tok, "a.txt", 3, "")
	if err != nil {
		t.Fatal(err)
	}
	// The file limit counts pending uploads too.
	if _, err := s.StartUpload(ctx, tok, "b.txt", 1, ""); !errors.Is(err, ErrLimit) {
		t.Fatalf("second file: %v", err)
	}
	if _, err := s.PutChunk(ctx, tok, u.ID, 0, 3, bytes.NewReader([]byte("abc"))); err != nil {
		t.Fatal(err)
	}
	if err := s.Complete(ctx, tok, u.ID); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(disk, "In", "a.txt")); string(b) != "abc" {
		t.Fatalf("content %q", b)
	}
	// Exhausted: the link now reads as not found.
	if _, err := s.Info(ctx, tok); err != nil {
		t.Fatalf("info after use: %v", err) // still valid, but nothing left
	}
	if _, err := s.StartUpload(ctx, tok, "c.txt", 1, ""); !errors.Is(err, ErrLimit) {
		t.Fatalf("exhausted: %v", err)
	}

	// Expired links stop working.
	r2, tok2, _ := s.Create(ctx, admin, New{AreaID: area, Path: "In", Title: "Viejo", ValidHours: 1, MaxBytes: 10, MaxFiles: 5})
	_, _ = s.DB.Exec(`UPDATE file_requests SET expires_at='2000-01-01T00:00:00.000Z' WHERE id=?`, r2.ID)
	if _, err := s.Info(ctx, tok2); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expired: %v", err)
	}
	// So do the links of a disabled owner.
	_, tok3, _ := s.Create(ctx, admin, New{AreaID: area, Path: "In", Title: "Otro", ValidHours: 1, MaxBytes: 10, MaxFiles: 5})
	_, _ = s.DB.Exec(`UPDATE users SET status='disabled' WHERE id='u-admin'`)
	if _, err := s.Info(ctx, tok3); !errors.Is(err, ErrNotFound) {
		t.Fatalf("disabled owner: %v", err)
	}
	if _, err := s.Info(ctx, "corto"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("bad token: %v", err)
	}
}
