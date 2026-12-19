package files

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestImportTree(t *testing.T) {
	f := setup(t)
	s, area := f.svc, f.areaA
	src := t.TempDir()
	old := time.Date(2020, 5, 1, 12, 0, 0, 0, time.UTC)
	mk := func(rel, body string) {
		p := filepath.Join(src, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		_ = os.Chtimes(p, old, old)
	}
	mk("Fotos/a.jpg", "AAA")
	mk("Fotos/2020/b.jpg", "BBBB")
	mk(".kbcloud-versions/x", "no")
	if err := os.Symlink("/etc/passwd", filepath.Join(src, "Fotos", "link")); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	admin := f.admin
	res, err := s.ImportTree(ctx, admin, area.ID, "", "Restaurado", src, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Files != 2 || res.Skipped != 1 || res.Entry.Name != "Restaurado" {
		t.Fatalf("%+v", res)
	}
	fi, err := os.Stat(filepath.Join(area.Path, "Restaurado", "Fotos", "2020", "b.jpg"))
	if err != nil || !fi.ModTime().Equal(old) {
		t.Fatalf("copy or mtime: %v %v", err, fi)
	}
	// Second import: never merged, gets a new name. A single file works too.
	res, err = s.ImportTree(ctx, admin, area.ID, "", "Restaurado", filepath.Join(src, "Fotos", "a.jpg"), nil)
	if err != nil || res.Entry.Name != "Restaurado (2)" || res.Files != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	if b, _ := os.ReadFile(filepath.Join(area.Path, "Restaurado (2)", "a.jpg")); string(b) != "AAA" {
		t.Fatal("single file")
	}
	if _, err := os.Stat(filepath.Join(src, "Fotos", "a.jpg")); err != nil {
		t.Fatal("source must stay untouched")
	}
	if _, err := s.ImportTree(ctx, admin, area.ID, "", ".kbcloud-trash", src, nil); err == nil {
		t.Fatal("reserved name accepted")
	}
}
