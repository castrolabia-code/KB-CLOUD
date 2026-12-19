package files

import (
	"errors"
	"io"
	"testing"
)

func TestVersions(t *testing.T) {
	f := setup(t)
	replace := func(dir, name, content string) {
		t.Helper()
		u, err := f.svc.CreateUpload(f.ctx, f.admin, NewUpload{AreaID: f.areaA.ID, Dir: dir, Name: name, Size: int64(len(content)), OnConflict: "replace"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.chunk(f.admin, u.ID, 0, []byte(content)); err != nil {
			t.Fatal(err)
		}
		if _, err := f.svc.CompleteUpload(f.ctx, f.admin, u.ID, ""); err != nil {
			t.Fatal(err)
		}
	}
	f.write(f.pathA, "docs/informe.txt", "v1")
	f.write(f.pathA, "otros/a.txt", "a1")
	if _, err := f.svc.SetVersionPolicy(f.ctx, f.user, VersionPolicy{AreaID: f.areaA.ID, Path: "docs"}); !errors.Is(err, ErrAccessDenied) {
		t.Fatalf("non-admin policy: %v", err)
	}
	if _, err := f.svc.SetVersionPolicy(f.ctx, f.admin, VersionPolicy{AreaID: f.areaA.ID, Path: "docs", MaxVersions: 2}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.SetVersionPolicy(f.ctx, f.admin, VersionPolicy{AreaID: f.areaA.ID, Path: "x", KeepDays: -1}); !errors.Is(err, ErrInvalidPolicy) {
		t.Fatalf("invalid: %v", err)
	}
	replace("docs", "informe.txt", "v2")
	replace("docs", "informe.txt", "v3")
	replace("otros", "a.txt", "a2") // no policy: the old one goes to the trash
	l, err := f.svc.Versions(f.ctx, f.admin, f.areaA.ID, "docs/informe.txt")
	if err != nil || len(l.Items) != 2 || l.Policy == nil || l.Policy.Path != "docs" {
		t.Fatalf("list: %+v %v", l, err)
	}
	if trash, _ := f.svc.ListTrash(f.ctx, f.admin, ""); len(trash) != 1 || trash[0].OriginalPath != "otros/a.txt" {
		t.Fatalf("trash: %+v", trash)
	}
	if l, _ := f.svc.Versions(f.ctx, f.admin, f.areaA.ID, "otros/a.txt"); len(l.Items) != 0 || l.Policy != nil {
		t.Fatalf("no policy: %+v", l)
	}
	// Download the newest version (v2).
	fh, v, err := f.svc.OpenVersion(f.ctx, f.admin, l.Items[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(fh)
	fh.Close()
	if string(b) != "v2" || v.Size != 2 {
		t.Fatalf("download: %q %+v", b, v)
	}
	// Max 2 per file: a fourth content drops the oldest (v1).
	replace("docs", "informe.txt", "v4")
	l, _ = f.svc.Versions(f.ctx, f.admin, f.areaA.ID, "docs/informe.txt")
	var got []string
	for _, it := range l.Items {
		fh, _, err := f.svc.OpenVersion(f.ctx, f.admin, it.ID)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(fh)
		fh.Close()
		got = append(got, string(b))
	}
	if len(got) != 2 || got[0] != "v3" || got[1] != "v2" {
		t.Fatalf("pruned: %v", got)
	}
	// Restore v2: the current v4 becomes a version, nothing is lost.
	if _, err := f.svc.RestoreVersion(f.ctx, f.user, l.Items[1].ID); !errors.Is(err, ErrVersionNotFound) {
		t.Fatalf("user without access: %v", err)
	}
	if _, err := f.svc.RestoreVersion(f.ctx, f.admin, l.Items[1].ID); err != nil {
		t.Fatal(err)
	}
	if f.read(f.pathA, "docs/informe.txt") != "v2" {
		t.Fatal("not restored")
	}
	l, _ = f.svc.Versions(f.ctx, f.admin, f.areaA.ID, "docs/informe.txt")
	if len(l.Items) != 2 {
		t.Fatalf("after restore: %+v", l.Items)
	}
	fh, _, _ = f.svc.OpenVersion(f.ctx, f.admin, l.Items[0].ID)
	b, _ = io.ReadAll(fh)
	fh.Close()
	if string(b) != "v4" {
		t.Fatalf("current content not kept: %q", b)
	}
	// Size limit across the folder, applied by maintenance; deleting is admin only.
	if _, err := f.svc.SetVersionPolicy(f.ctx, f.admin, VersionPolicy{AreaID: f.areaA.ID, Path: "docs", MaxBytes: 2}); err != nil {
		t.Fatal(err)
	}
	if n, err := f.svc.PruneVersions(f.ctx); n != 1 || err != nil {
		t.Fatalf("prune by size: %d %v", n, err)
	}
	l, _ = f.svc.Versions(f.ctx, f.admin, f.areaA.ID, "docs/informe.txt")
	if len(l.Items) != 1 {
		t.Fatalf("size limit: %+v", l.Items)
	}
	if err := f.svc.DeleteVersion(f.ctx, f.user, l.Items[0].ID); !errors.Is(err, ErrAccessDenied) {
		t.Fatalf("user delete: %v", err)
	}
	if err := f.svc.DeleteVersion(f.ctx, f.admin, l.Items[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.DeleteVersionPolicy(f.ctx, f.admin, f.areaA.ID, "docs"); err != nil {
		t.Fatal(err)
	}
	if ps, _ := f.svc.VersionPolicies(f.ctx, f.admin); len(ps) != 0 {
		t.Fatalf("policies: %+v", ps)
	}
	// The versions folder is invisible to listings and the file API.
	if _, err := f.svc.List(f.ctx, f.admin, f.areaA.ID, ".kbcloud-versions", 0, 0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("reserved: %v", err)
	}
}
