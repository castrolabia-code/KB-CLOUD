package files

import (
	"errors"
	"testing"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/storage"
)

func TestTrashFolderSizeEmptyAndRetention(t *testing.T) {
	f := setup(t)
	f.write(f.pathA, "viejo/a.txt", "12345")
	f.write(f.pathA, "viejo/sub/b.txt", "123")
	f.write(f.pathA, "nuevo.txt", "1234567")
	f.write(f.pathB, "otro.txt", "x")
	dir, err := f.svc.Trash(f.ctx, f.admin, f.areaA.ID, "viejo")
	if err != nil {
		t.Fatal(err)
	}
	if dir.Size == nil || *dir.Size != 8 {
		t.Fatalf("folder size in trash: %v", dir.Size)
	}
	if _, err := f.svc.Trash(f.ctx, f.admin, f.areaA.ID, "nuevo.txt"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Trash(f.ctx, f.admin, f.areaB.ID, "otro.txt"); err != nil {
		t.Fatal(err)
	}

	// Retention: only items older than the policy go; 0 never deletes anything.
	if _, err := f.svc.DB.ExecContext(f.ctx, `UPDATE trash_items SET deleted_at='2020-01-01T00:00:00.000Z' WHERE id=?`, dir.ID); err != nil {
		t.Fatal(err)
	}
	if n, _, err := f.svc.PurgeExpired(f.ctx, 0); n != 0 || err != nil {
		t.Fatalf("policy 0: %d %v", n, err)
	}
	n, freed, err := f.svc.PurgeExpired(f.ctx, 30)
	if n != 1 || freed != 8 || err != nil {
		t.Fatalf("expired: %d %d %v", n, freed, err)
	}
	if exists(f.pathA, storage.TrashDirName+"/"+dir.ID) {
		t.Fatal("expired item still on disk")
	}
	if items, _ := f.svc.ListTrash(f.ctx, f.admin, ""); len(items) != 2 {
		t.Fatalf("recent items must stay: %d", len(items))
	}

	// Emptying is admin only and per area.
	if _, _, err := f.svc.EmptyTrash(f.ctx, f.user, f.areaA.ID); !errors.Is(err, ErrAccessDenied) {
		t.Fatalf("non-admin empty: %v", err)
	}
	if n, freed, err := f.svc.EmptyTrash(f.ctx, f.admin, f.areaA.ID); n != 1 || freed != 7 || err != nil {
		t.Fatalf("empty area A: %d %d %v", n, freed, err)
	}
	if items, _ := f.svc.ListTrash(f.ctx, f.admin, ""); len(items) != 1 || items[0].AreaID != f.areaB.ID {
		t.Fatalf("area B untouched: %+v", items)
	}
	if n, _, err := f.svc.EmptyTrash(f.ctx, f.admin, ""); n != 1 || err != nil {
		t.Fatalf("empty all: %d %v", n, err)
	}
}
