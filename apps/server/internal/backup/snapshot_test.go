package backup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/storage"
)

func write(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func testOptions(t *testing.T) (Options, string, string) {
	t.Helper()
	base := t.TempDir()
	area := filepath.Join(base, "area")
	dest := filepath.Join(base, "dest")
	idDir := filepath.Join(base, "identity")
	for _, d := range []string{area, dest} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write(t, filepath.Join(area, "Fotos", "a.jpg"), "foto A")
	write(t, filepath.Join(area, "Docs", "b.txt"), "documento B")
	write(t, filepath.Join(area, storage.TrashDirName, "x", "old.txt"), "papelera")
	write(t, filepath.Join(area, storage.UploadsDirName, "u.part"), "parcial")
	write(t, filepath.Join(area, storage.VersionsDirName, "v1"), "version")
	write(t, filepath.Join(idDir, "server-id"), "abcdef0123456789")
	write(t, filepath.Join(idDir, "server.crt"), "CERT")
	write(t, filepath.Join(idDir, "server.key"), "PRIVATE KEY")
	write(t, filepath.Join(idDir, "secrets.key"), "SECRET")
	if err := os.Symlink("/etc", filepath.Join(area, "link")); err != nil {
		t.Fatal(err)
	}
	clock := time.Date(2026, 12, 19, 10, 0, 0, 0, time.Local)
	o := Options{
		Dest: dest, ServerID: "abcdef0123456789", ServerName: "KB-TEST", Version: "test", Schema: 11,
		DBBackup:    func(_ context.Context, p string) error { return os.WriteFile(p, []byte("DB"), 0o600) },
		IdentityDir: idDir, IncludeVersions: true, Keep: 2,
		Sources: []Source{{AreaID: "a1", Name: "Familia", Path: area, Dir: "Familia"}},
		now:     func() time.Time { clock = clock.Add(time.Hour); return clock },
	}
	return o, area, dest
}

func TestSnapshotIncrementalVerifyRetention(t *testing.T) {
	o, area, dest := testOptions(t)
	ctx := context.Background()
	r1, err := Snapshot(ctx, o)
	if err != nil {
		t.Fatal(err)
	}
	repo := RepoPath(dest, o.ServerID)
	s1 := filepath.Join(repo, r1.Name)
	if b, _ := os.ReadFile(filepath.Join(s1, "files", "Familia", "Fotos", "a.jpg")); string(b) != "foto A" {
		t.Fatalf("copy: %q", b)
	}
	for _, p := range []string{storage.TrashDirName, storage.UploadsDirName, "link"} {
		if _, err := os.Lstat(filepath.Join(s1, "files", "Familia", p)); err == nil {
			t.Fatalf("%s should not be copied", p)
		}
	}
	if _, err := os.Stat(filepath.Join(s1, "files", "Familia", storage.VersionsDirName, "v1")); err != nil {
		t.Fatal("versions should be copied")
	}
	if r1.Files != 3 || r1.CopiedFiles != 3 || r1.Skipped != 1 || r1.Identity != "public-only" {
		t.Fatalf("report 1: %+v", r1)
	}
	if _, err := os.Stat(filepath.Join(s1, "server", "identity-public", "server.key")); err == nil {
		t.Fatal("private key must not be copied without a password")
	}

	// Second snapshot: one file changed, one new.
	time.Sleep(10 * time.Millisecond)
	write(t, filepath.Join(area, "Docs", "b.txt"), "documento B, cambiado")
	write(t, filepath.Join(area, "Docs", "c.txt"), "nuevo")
	r2, err := Snapshot(ctx, o)
	if err != nil {
		t.Fatal(err)
	}
	if r2.LinkedFiles != 2 || r2.CopiedFiles != 2 || r2.Files != 4 {
		t.Fatalf("report 2: %+v", r2)
	}
	s2 := filepath.Join(repo, r2.Name)
	a1, _ := os.Stat(filepath.Join(s1, "files", "Familia", "Fotos", "a.jpg"))
	a2, _ := os.Stat(filepath.Join(s2, "files", "Familia", "Fotos", "a.jpg"))
	if !os.SameFile(a1, a2) {
		t.Fatal("unchanged file should be a hard link")
	}
	okDB := func(context.Context, string) error { return nil }
	v, err := Verify(ctx, s2, okDB, nil)
	if err != nil || !v.OK() || v.Files != 4 {
		t.Fatalf("verify: %+v %v", v, err)
	}
	write(t, filepath.Join(s2, "files", "Familia", "Docs", "c.txt"), "alterado")
	if err := os.Remove(filepath.Join(s2, "files", "Familia", "Docs", "b.txt")); err != nil {
		t.Fatal(err)
	}
	v, _ = Verify(ctx, s2, okDB, nil)
	if v.OK() || v.Damaged != 1 || v.Missing != 1 {
		t.Fatalf("verify damaged: %+v", v)
	}

	// Third snapshot: Keep=2 removes the first one.
	r3, err := Snapshot(ctx, o)
	if err != nil {
		t.Fatal(err)
	}
	if len(r3.Removed) != 1 || r3.Removed[0] != r1.Name {
		t.Fatalf("retention: %+v", r3.Removed)
	}
	if _, err := os.Stat(s1); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("old snapshot should be gone")
	}
	all, _ := Snapshots(repo)
	if len(all) != 2 {
		t.Fatalf("snapshots: %d", len(all))
	}
	// The linked file of the removed snapshot still exists in the newer ones.
	if b, _ := os.ReadFile(filepath.Join(repo, r3.Name, "files", "Familia", "Fotos", "a.jpg")); string(b) != "foto A" {
		t.Fatal("hard link content lost")
	}
}

func TestSnapshotIdentityEncrypted(t *testing.T) {
	o, _, dest := testOptions(t)
	l, err := NewLock("contraseña de copia 2026")
	if err != nil {
		t.Fatal(err)
	}
	if !l.CheckPassword("contraseña de copia 2026") || l.CheckPassword("otra") {
		t.Fatal("CheckPassword")
	}
	o.Lock = &l
	r, err := Snapshot(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(RepoPath(dest, o.ServerID), r.Name, "server", identityFn))
	if err != nil || r.Identity != "encrypted" {
		t.Fatal(err, r.Identity)
	}
	if strings.Contains(string(raw), "PRIVATE") || strings.Contains(string(raw), "SECRET") {
		t.Fatal("identity stored in clear")
	}
	if _, err := openIdentity(raw, "otra"); !errors.Is(err, ErrWrongPassword) {
		t.Fatal("wrong password accepted")
	}
	files, err := openIdentity(raw, "contraseña de copia 2026")
	if err != nil || string(files["server.key"]) != "PRIVATE KEY" || string(files["secrets.key"]) != "SECRET" {
		t.Fatalf("open: %v %v", err, files)
	}
}

func TestDestRules(t *testing.T) {
	o, area, dest := testOptions(t)
	if err := CheckDest("relative", "", nil); !errors.Is(err, ErrDest) {
		t.Fatal("relative accepted")
	}
	if err := CheckDest(filepath.Join(dest, "missing"), "", nil); !errors.Is(err, ErrDest) {
		t.Fatal("missing accepted")
	}
	if err := CheckDest(filepath.Join(area, "Docs"), "", []string{area}); !errors.Is(err, ErrDest) {
		t.Fatal("inside area accepted")
	}
	if err := CheckDest(dest, "", []string{area}); err != nil {
		t.Fatal(err)
	}
	if _, err := Snapshot(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	o.ServerID = "ffffffff00000000"
	write(t, filepath.Join(RepoPath(dest, o.ServerID), repoMarker), `{"serverId":"abcdef0123456789"}`)
	if _, err := Snapshot(context.Background(), o); !errors.Is(err, ErrForeignRepo) {
		t.Fatalf("foreign repo: %v", err)
	}
}
