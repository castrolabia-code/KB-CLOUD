package files

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/db"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/storage"
)

type fixture struct {
	svc   *Service
	areaA *storage.Area
	areaB *storage.Area
	admin Actor
	user  Actor
	guest Actor
	pathA string
	pathB string
	ctx   context.Context
	t     *testing.T
}

func setup(t *testing.T) *fixture {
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
	base := t.TempDir()
	f := &fixture{ctx: ctx, t: t, pathA: filepath.Join(base, "a"), pathB: filepath.Join(base, "b")}
	for _, p := range []string{f.pathA, f.pathB} {
		if err := os.Mkdir(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if f.areaA, err = m.Register(ctx, "admin", "Disco A", f.pathA, "folder"); err != nil {
		t.Fatal(err)
	}
	if f.areaB, err = m.Register(ctx, "admin", "Disco B", f.pathB, "folder"); err != nil {
		t.Fatal(err)
	}
	for _, u := range []struct{ id, role string }{{"u-admin", "admin"}, {"u-std", "standard"}, {"u-guest", "guest"}} {
		if _, err := d.ExecContext(ctx, `INSERT INTO users(id, username, display_name, role, password_hash) VALUES (?,?,?,?,?)`,
			u.id, strings.TrimPrefix(u.id, "u-"), u.id, u.role, "x"); err != nil {
			t.Fatal(err)
		}
	}
	f.admin, f.user, f.guest = Actor{ID: "u-admin", Role: "admin"}, Actor{ID: "u-std", Role: "standard"}, Actor{ID: "u-guest", Role: "guest"}
	f.svc = &Service{DB: d.DB, Storage: m}
	return f
}

func (f *fixture) write(base, rel, content string) {
	f.t.Helper()
	p := filepath.Join(base, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) read(base, rel string) string {
	f.t.Helper()
	b, err := os.ReadFile(filepath.Join(base, filepath.FromSlash(rel)))
	if err != nil {
		f.t.Fatal(err)
	}
	return string(b)
}

func exists(base, rel string) bool {
	_, err := os.Lstat(filepath.Join(base, filepath.FromSlash(rel)))
	return err == nil
}

func names(l *Listing) []string {
	var out []string
	for _, e := range l.Entries {
		out = append(out, e.Name)
	}
	return out
}

func TestListHidesInternalsAndSorts(t *testing.T) {
	f := setup(t)
	f.write(f.pathA, "b.txt", "b")
	f.write(f.pathA, "A.txt", "a")
	f.write(f.pathA, "zeta/x.txt", "x")
	f.write(f.pathA, ".doc.kbtmp-1234", "partial")
	if err := os.Mkdir(filepath.Join(f.pathA, storage.TrashDirName), 0o755); err != nil {
		t.Fatal(err)
	}
	l, err := f.svc.List(f.ctx, f.admin, f.areaA.ID, "", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(names(l), ","); got != "zeta,A.txt,b.txt" {
		t.Fatalf("listing = %s", got)
	}
	if l.Entries[1].Size == nil || *l.Entries[1].Size != 1 || l.Entries[0].Size != nil {
		t.Fatal("sizes wrong")
	}
	page, _ := f.svc.List(f.ctx, f.admin, f.areaA.ID, "/", 1, 1)
	if page.Total != 3 || len(page.Entries) != 1 || page.Entries[0].Name != "A.txt" {
		t.Fatalf("page = %+v", page)
	}
	for _, p := range []string{storage.MarkerName, storage.TrashDirName, storage.TrashDirName + "/x", "../a"} {
		if _, err := f.svc.List(f.ctx, f.admin, f.areaA.ID, p, 0, 0); err == nil {
			t.Fatalf("listing %q must fail", p)
		}
	}
	if _, err := f.svc.List(f.ctx, f.admin, f.areaA.ID, "b.txt", 0, 0); !errors.Is(err, ErrNotDirectory) {
		t.Fatalf("list of a file: %v", err)
	}
}

func TestUnavailableAreaIsNotEmpty(t *testing.T) {
	f := setup(t)
	// Simulate an unplugged disk: the folder exists but is a different one.
	if err := os.Remove(filepath.Join(f.pathA, storage.MarkerName)); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.List(f.ctx, f.admin, f.areaA.ID, "", 0, 0); !errors.Is(err, storage.ErrAreaUnavailable) {
		t.Fatalf("want ErrAreaUnavailable, got %v", err)
	}
	if _, err := f.svc.Mkdir(f.ctx, f.admin, f.areaA.ID, "", "x", PolicyFail); !errors.Is(err, storage.ErrAreaUnavailable) {
		t.Fatalf("mkdir on unavailable area: %v", err)
	}
	if exists(f.pathA, "x") {
		t.Fatal("must not write into an unverified folder")
	}
}

func TestGrantsAndRoles(t *testing.T) {
	f := setup(t)
	f.write(f.pathA, "fotos/2024/a.jpg", "img")
	f.write(f.pathA, "privado/s.txt", "s")
	// No grant: invisible.
	if _, err := f.svc.List(f.ctx, f.user, f.areaA.ID, "", 0, 0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("no grant: %v", err)
	}
	if _, err := f.svc.SetGrant(f.ctx, f.admin, f.areaA.ID, f.user.ID, "fotos", "read"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.SetGrant(f.ctx, f.admin, f.areaA.ID, f.user.ID, "fotos/2024", "write"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.SetGrant(f.ctx, f.admin, f.areaA.ID, f.guest.ID, "fotos", "write"); !errors.Is(err, ErrInvalidGrant) {
		t.Fatalf("guest write grant: %v", err)
	}
	if _, err := f.svc.SetGrant(f.ctx, f.admin, f.areaA.ID, f.user.ID, storage.TrashDirName, "read"); !errors.Is(err, ErrInvalidGrant) {
		t.Fatalf("grant on trash: %v", err)
	}
	roots, err := f.svc.Roots(f.ctx, f.user)
	if err != nil || len(roots) != 1 || roots[0].Path != "fotos" || roots[0].Access != "read" {
		t.Fatalf("roots = %+v, %v", roots, err)
	}
	if _, err := f.svc.List(f.ctx, f.user, f.areaA.ID, "fotos", 0, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.List(f.ctx, f.user, f.areaA.ID, "privado", 0, 0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("outside grant: %v", err)
	}
	if _, err := f.svc.Mkdir(f.ctx, f.user, f.areaA.ID, "fotos", "nueva", PolicyFail); !errors.Is(err, ErrAccessDenied) {
		t.Fatalf("read-only mkdir: %v", err)
	}
	if _, err := f.svc.Mkdir(f.ctx, f.user, f.areaA.ID, "fotos/2024", "nueva", PolicyFail); err != nil {
		t.Fatal(err)
	}
	// Moving out of the write subtree into a read-only parent is refused.
	if _, err := f.svc.Move(f.ctx, f.user, f.areaA.ID, "fotos/2024/a.jpg", f.areaA.ID, "fotos", PolicyFail); !errors.Is(err, ErrAccessDenied) {
		t.Fatalf("move to read-only: %v", err)
	}
	if !exists(f.pathA, "fotos/2024/a.jpg") {
		t.Fatal("source must remain")
	}
	if err := f.svc.DeleteGrant(f.ctx, f.admin, f.areaA.ID, f.user.ID, "fotos"); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.DeleteGrant(f.ctx, f.admin, f.areaA.ID, f.user.ID, "fotos"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete: %v", err)
	}
}

func TestMkdirRenameConflicts(t *testing.T) {
	f := setup(t)
	f.write(f.pathA, "doc.txt", "1")
	if _, err := f.svc.Mkdir(f.ctx, f.admin, f.areaA.ID, "", "doc.txt", PolicyFail); !errors.Is(err, ErrExists) {
		t.Fatalf("mkdir over file: %v", err)
	}
	e, err := f.svc.Mkdir(f.ctx, f.admin, f.areaA.ID, "", "doc.txt", PolicyRename)
	if err != nil || e.Name != "doc (2).txt" || !e.IsDir {
		t.Fatalf("rename policy: %+v %v", e, err)
	}
	for _, bad := range []string{"", "a/b", "con", "x.", storage.MarkerName, storage.TrashDirName} {
		if _, err := f.svc.Mkdir(f.ctx, f.admin, f.areaA.ID, "", bad, PolicyFail); err == nil {
			t.Fatalf("mkdir %q must fail", bad)
		}
	}
	f.write(f.pathA, "otro.txt", "2")
	if _, err := f.svc.Rename(f.ctx, f.admin, f.areaA.ID, "otro.txt", "doc.txt", PolicyFail); !errors.Is(err, ErrExists) {
		t.Fatalf("rename onto existing: %v", err)
	}
	if f.read(f.pathA, "doc.txt") != "1" {
		t.Fatal("existing file must not be replaced")
	}
	e, err = f.svc.Rename(f.ctx, f.admin, f.areaA.ID, "otro.txt", "Otro.TXT", PolicyFail)
	if err != nil || e.Name != "Otro.TXT" {
		t.Fatalf("case rename: %+v %v", e, err)
	}
	if _, err := f.svc.Rename(f.ctx, f.admin, f.areaA.ID, "", "x", PolicyFail); !errors.Is(err, ErrInvalidMove) {
		t.Fatalf("rename root: %v", err)
	}
}

func TestCopyAndMove(t *testing.T) {
	f := setup(t)
	f.write(f.pathA, "proj/a.txt", "AAA")
	f.write(f.pathA, "proj/sub/b.txt", "BBB")
	if _, err := f.svc.Mkdir(f.ctx, f.admin, f.areaA.ID, "", "dest", PolicyFail); err != nil {
		t.Fatal(err)
	}
	r, err := f.svc.Copy(f.ctx, f.admin, f.areaA.ID, "proj", f.areaA.ID, "dest", PolicyFail)
	if err != nil || r.Entry.Path != "dest/proj" {
		t.Fatalf("copy: %+v %v", r, err)
	}
	if f.read(f.pathA, "dest/proj/sub/b.txt") != "BBB" || f.read(f.pathA, "proj/a.txt") != "AAA" {
		t.Fatal("copy content")
	}
	if _, err := f.svc.Copy(f.ctx, f.admin, f.areaA.ID, "proj", f.areaA.ID, "dest", PolicyFail); !errors.Is(err, ErrExists) {
		t.Fatalf("copy conflict: %v", err)
	}
	r, err = f.svc.Copy(f.ctx, f.admin, f.areaA.ID, "proj/a.txt", f.areaA.ID, "proj", PolicyRename)
	if err != nil || r.Entry.Name != "a (2).txt" {
		t.Fatalf("copy rename: %+v %v", r, err)
	}
	if _, err := f.svc.Copy(f.ctx, f.admin, f.areaA.ID, "proj", f.areaA.ID, "proj/sub", PolicyFail); !errors.Is(err, ErrInvalidMove) {
		t.Fatalf("copy into itself: %v", err)
	}
	if _, err := f.svc.Move(f.ctx, f.admin, f.areaA.ID, "proj", f.areaA.ID, "proj/sub", PolicyFail); !errors.Is(err, ErrInvalidMove) {
		t.Fatalf("move into itself: %v", err)
	}
	// Same-area move.
	if _, err := f.svc.Move(f.ctx, f.admin, f.areaA.ID, "proj/sub/b.txt", f.areaA.ID, "", PolicyFail); err != nil {
		t.Fatal(err)
	}
	if exists(f.pathA, "proj/sub/b.txt") || f.read(f.pathA, "b.txt") != "BBB" {
		t.Fatal("same-area move")
	}
	// Cross-area move: copy + source to trash (recoverable).
	r, err = f.svc.Move(f.ctx, f.admin, f.areaA.ID, "proj", f.areaB.ID, "", PolicyFail)
	if err != nil || r.Entry.Path != "proj" {
		t.Fatalf("cross move: %+v %v", r, err)
	}
	if exists(f.pathA, "proj") || f.read(f.pathB, "proj/a.txt") != "AAA" {
		t.Fatal("cross-area move result")
	}
	tr, err := f.svc.ListTrash(f.ctx, f.admin, f.areaA.ID)
	if err != nil || len(tr) != 1 || tr[0].OriginalPath != "proj" || !tr[0].IsDir {
		t.Fatalf("trash after cross move: %+v %v", tr, err)
	}
	// No leftover temp files anywhere.
	for _, base := range []string{f.pathA, f.pathB} {
		_ = filepath.Walk(base, func(p string, _ os.FileInfo, _ error) error {
			if strings.Contains(p, tmpMarker) {
				t.Errorf("leftover temp %s", p)
			}
			return nil
		})
	}
}

func TestTrashRestorePurge(t *testing.T) {
	f := setup(t)
	f.write(f.pathA, "docs/informe.txt", "v1")
	item, err := f.svc.Trash(f.ctx, f.admin, f.areaA.ID, "docs/informe.txt")
	if err != nil {
		t.Fatal(err)
	}
	if exists(f.pathA, "docs/informe.txt") {
		t.Fatal("not moved to trash")
	}
	if f.read(f.pathA, storage.TrashDirName+"/"+item.ID+"/item") != "v1" {
		t.Fatal("trash payload")
	}
	if !strings.Contains(f.read(f.pathA, storage.TrashDirName+"/"+item.ID+"/info.json"), "docs/informe.txt") {
		t.Fatal("info.json")
	}
	// Something new took the name meanwhile: fail keeps both, rename restores beside it.
	f.write(f.pathA, "docs/informe.txt", "v2")
	if _, err := f.svc.Restore(f.ctx, f.admin, item.ID, PolicyFail); !errors.Is(err, ErrExists) {
		t.Fatalf("restore conflict: %v", err)
	}
	e, err := f.svc.Restore(f.ctx, f.admin, item.ID, PolicyRename)
	if err != nil || e.Name != "informe (2).txt" {
		t.Fatalf("restore rename: %+v %v", e, err)
	}
	if f.read(f.pathA, "docs/informe (2).txt") != "v1" || f.read(f.pathA, "docs/informe.txt") != "v2" {
		t.Fatal("restore content")
	}
	if exists(f.pathA, storage.TrashDirName+"/"+item.ID) {
		t.Fatal("trash folder left behind")
	}
	// Restore recreates a missing parent.
	item, _ = f.svc.Trash(f.ctx, f.admin, f.areaA.ID, "docs")
	if _, err := f.svc.Restore(f.ctx, f.admin, item.ID, PolicyFail); err != nil || f.read(f.pathA, "docs/informe.txt") != "v2" {
		t.Fatalf("restore dir: %v", err)
	}
	f.write(f.pathA, "deep/x/y.txt", "y")
	item, _ = f.svc.Trash(f.ctx, f.admin, f.areaA.ID, "deep/x/y.txt")
	if err := os.RemoveAll(filepath.Join(f.pathA, "deep")); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Restore(f.ctx, f.admin, item.ID, PolicyFail); err != nil || f.read(f.pathA, "deep/x/y.txt") != "y" {
		t.Fatalf("restore with missing parent: %v", err)
	}
	// Purge: admin only.
	item, _ = f.svc.Trash(f.ctx, f.admin, f.areaA.ID, "deep")
	if _, err := f.svc.SetGrant(f.ctx, f.admin, f.areaA.ID, f.user.ID, "", "write"); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Purge(f.ctx, f.user, item.ID); !errors.Is(err, ErrAccessDenied) {
		t.Fatalf("non-admin purge: %v", err)
	}
	if tr, _ := f.svc.ListTrash(f.ctx, f.user, ""); len(tr) != 1 {
		t.Fatalf("user sees trash of granted area: %d", len(tr))
	}
	if err := f.svc.Purge(f.ctx, f.admin, item.ID); err != nil {
		t.Fatal(err)
	}
	if exists(f.pathA, storage.TrashDirName+"/"+item.ID) {
		t.Fatal("purge left files")
	}
	if _, err := f.svc.Restore(f.ctx, f.admin, item.ID, PolicyFail); !errors.Is(err, ErrTrashNotFound) {
		t.Fatalf("restore purged: %v", err)
	}
}

func TestOpenDownload(t *testing.T) {
	f := setup(t)
	f.write(f.pathA, "a.txt", "hola")
	fh, fi, err := f.svc.Open(f.ctx, f.admin, f.areaA.ID, "a.txt")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(fh)
	fh.Close()
	if string(b) != "hola" || fi.Size() != 4 {
		t.Fatal("content")
	}
	if _, _, err := f.svc.Open(f.ctx, f.admin, f.areaA.ID, ""); !errors.Is(err, ErrIsDirectory) {
		t.Fatalf("open root: %v", err)
	}
	if _, _, err := f.svc.Open(f.ctx, f.admin, f.areaA.ID, storage.MarkerName); !errors.Is(err, ErrNotFound) {
		t.Fatalf("open marker: %v", err)
	}
}

func TestLinksAreNotFollowed(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation needs privileges on Windows; covered by storage link tests")
	}
	f := setup(t)
	outside := t.TempDir()
	f.write(outside, "secreto.txt", "no")
	if err := os.Symlink(outside, filepath.Join(f.pathA, "fuga")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "secreto.txt"), filepath.Join(f.pathA, "link.txt")); err != nil {
		t.Fatal(err)
	}
	f.write(f.pathA, "dir/ok.txt", "ok")
	if err := os.Symlink(outside, filepath.Join(f.pathA, "dir", "fuga2")); err != nil {
		t.Fatal(err)
	}
	l, err := f.svc.List(f.ctx, f.admin, f.areaA.ID, "", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range l.Entries {
		if (e.Name == "fuga" || e.Name == "link.txt") && (!e.Link || e.IsDir) {
			t.Fatalf("link not flagged: %+v", e)
		}
	}
	if _, err := f.svc.List(f.ctx, f.admin, f.areaA.ID, "fuga", 0, 0); !errors.Is(err, storage.ErrLinkNotAllowed) {
		t.Fatalf("list through link: %v", err)
	}
	if _, _, err := f.svc.Open(f.ctx, f.admin, f.areaA.ID, "link.txt"); err == nil {
		t.Fatal("open through link must fail")
	}
	if _, err := f.svc.Mkdir(f.ctx, f.admin, f.areaA.ID, "fuga", "x", PolicyFail); err == nil || exists(outside, "x") {
		t.Fatal("mkdir through link must fail")
	}
	r, err := f.svc.Copy(f.ctx, f.admin, f.areaA.ID, "dir", f.areaB.ID, "", PolicyFail)
	if err != nil || r.SkippedLinks != 1 || exists(f.pathB, "dir/fuga2") {
		t.Fatalf("copy with link: %+v %v", r, err)
	}
	// Trashing a link moves the link itself, never the target.
	if _, err := f.svc.Trash(f.ctx, f.admin, f.areaA.ID, "fuga"); err != nil {
		t.Fatal(err)
	}
	if f.read(outside, "secreto.txt") != "no" {
		t.Fatal("link target touched")
	}
}
