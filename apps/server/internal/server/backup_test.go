package server

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/backup"
)

// waitIdle polls the backup list until no task runs.
func waitIdle(t *testing.T, r *running) map[string]any {
	t.Helper()
	for i := 0; i < 200; i++ {
		code, body := r.do(t, "GET", "/api/v1/admin/backups", nil, nil)
		if code != 200 {
			t.Fatalf("list: %d %v", code, body)
		}
		if body["active"] == nil {
			return body
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("backup task did not finish")
	return nil
}

// TestBackupAndRealRestore makes a backup through the API, restores a folder
// from it, verifies it, then rebuilds the whole server elsewhere (as when moving
// to another computer) and starts it: same identity, users and files.
func TestBackupAndRealRestore(t *testing.T) {
	dataDir := initDir(t)
	r := start(t, dataDir)
	r.loginAs(t, "admin", adminPW)
	disk := t.TempDir()
	code, body := r.do(t, "POST", "/api/v1/admin/storage/areas", map[string]string{"name": "Familia", "path": disk, "kind": "folder"}, nil)
	if code != 201 {
		t.Fatalf("area: %d %v", code, body)
	}
	area := body["id"].(string)
	for rel, s := range map[string]string{"Fotos/a.jpg": "foto A", "Fotos/2020/b.jpg": "foto B", "Docs/c.txt": "doc C"} {
		p := filepath.Join(disk, filepath.FromSlash(rel))
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	dest := t.TempDir()
	const pw = "contraseña de las copias 2026"

	if code, body = r.do(t, "POST", "/api/v1/admin/backups", map[string]any{"name": "Disco externo", "dest": dest, "areas": []string{area}, "everyHours": 0}, nil); code != 422 || errCode(body) != "backup.need_password" {
		t.Fatalf("no password: %d %v", code, body)
	}
	if code, body = r.do(t, "POST", "/api/v1/admin/backups", map[string]any{"name": "Dentro", "dest": filepath.Join(disk, "Docs"), "areas": []string{area}, "password": pw}, nil); code != 422 || errCode(body) != "backup.invalid_dest" {
		t.Fatalf("dest inside area: %d %v", code, body)
	}
	code, body = r.do(t, "POST", "/api/v1/admin/backups", map[string]any{"name": "Disco externo", "dest": dest, "areas": []string{area}, "everyHours": 24, "at": "03:30", "keep": 5, "password": pw}, nil)
	if code != 201 || body["protected"] != true || body["nextRunAt"] == nil || body["destAvailable"] != true {
		t.Fatalf("create: %d %v", code, body)
	}
	plan := body["id"].(string)
	t.Logf("same physical disk: %v", body["sameDisk"])

	if code, _ = r.do(t, "POST", "/api/v1/admin/backups/"+plan+"/run", nil, nil); code != 202 {
		t.Fatalf("run: %d", code)
	}
	list := waitIdle(t, r)
	last := list["items"].([]any)[0].(map[string]any)["lastRun"].(map[string]any)
	if last["state"] != "ok" || last["files"].(float64) != 4 { // 3 files + the area marker
		t.Fatalf("last run: %v", last)
	}
	code, body = r.do(t, "GET", "/api/v1/admin/backups/"+plan+"/snapshots", nil, nil)
	snaps := body["items"].([]any)
	if code != 200 || len(snaps) != 1 {
		t.Fatalf("snapshots: %d %v", code, body)
	}
	snap := snaps[0].(map[string]any)["name"].(string)
	code, body = r.do(t, "GET", "/api/v1/admin/backups/"+plan+"/snapshots/"+snap+"/browse?areaId="+area+"&path=Fotos", nil, nil)
	if code != 200 || len(body["items"].([]any)) != 2 {
		t.Fatalf("browse: %d %v", code, body)
	}

	// Restore one folder from the panel: a new folder, nothing replaced.
	code, body = r.do(t, "POST", "/api/v1/admin/backups/"+plan+"/snapshots/"+snap+"/restore", map[string]any{
		"areaId": area, "path": "Fotos", "targetAreaId": area, "targetPath": "", "name": "Fotos (copia)"}, nil)
	if code != 202 {
		t.Fatalf("restore files: %d %v", code, body)
	}
	list = waitIdle(t, r)
	if lr := list["lastRestore"].(map[string]any); lr["error"] != nil || lr["files"].(float64) != 2 {
		t.Fatalf("last restore: %v", lr)
	}
	if b, _ := os.ReadFile(filepath.Join(disk, "Fotos (copia)", "2020", "b.jpg")); string(b) != "foto B" {
		t.Fatal("restored file content")
	}

	// Verify the copy.
	if code, _ = r.do(t, "POST", "/api/v1/admin/backups/"+plan+"/verify", nil, nil); code != 202 {
		t.Fatalf("verify: %d", code)
	}
	waitIdle(t, r)
	_, body = r.do(t, "GET", "/api/v1/admin/backups/"+plan+"/runs", nil, nil)
	if v := body["items"].([]any)[0].(map[string]any); v["kind"] != "verify" || v["state"] != "ok" {
		t.Fatalf("verify run: %v", v)
	}
	fingerprint := r.id.Fingerprint
	r.stop(t)

	// Full restore on "another computer": new data folder, area on another disk.
	snapDir := filepath.Join(backup.RepoPath(dest, r.id.ServerID), snap)
	newData := filepath.Join(t.TempDir(), "KB-CLOUD")
	newDisk := t.TempDir()
	opts := backup.RestoreOptions{Snapshot: snapDir, DataDir: newData, Password: "equivocada", Map: map[string]string{"Familia": newDisk}, CopyFiles: true}
	if _, err := backup.Restore(context.Background(), opts); !errors.Is(err, backup.ErrWrongPassword) {
		t.Fatalf("wrong password: %v", err)
	}
	if _, err := os.Stat(newData); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("nothing must be written before the password is checked")
	}
	opts.Password = pw
	rep, err := backup.Restore(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Identity != "restored" || len(rep.Areas) != 1 || rep.Areas[0].Status != "copied" || rep.Areas[0].Files != 4 {
		t.Fatalf("restore report: %+v", rep)
	}
	if _, err := backup.Restore(context.Background(), opts); !errors.Is(err, backup.ErrTargetInUse) {
		t.Fatalf("second restore over a server: %v", err)
	}

	r2 := start(t, newData)
	if r2.id.Fingerprint != fingerprint {
		t.Fatal("restored server must keep its identity (devices stay paired)")
	}
	r2.loginAs(t, "admin", adminPW)
	code, body = r2.do(t, "GET", "/api/v1/admin/storage/areas/"+area, nil, nil)
	if code != 200 || body["path"] != newDisk || body["status"] != "available" {
		t.Fatalf("remapped area: %d %v", code, body)
	}
	code, body = r2.do(t, "GET", "/api/v1/files/list?area="+area+"&path=Fotos", nil, nil)
	if code != 200 || len(body["entries"].([]any)) != 2 {
		t.Fatalf("files after restore: %d %v", code, body)
	}
	r2.stop(t)

	// Without the password: a new identity, sessions gone, data intact.
	newData2 := filepath.Join(t.TempDir(), "KB-CLOUD")
	rep, err = backup.Restore(context.Background(), backup.RestoreOptions{Snapshot: snapDir, DataDir: newData2, Map: map[string]string{area: disk}})
	if err != nil || rep.Identity != "new" || rep.Areas[0].Status != "in-place" {
		t.Fatalf("restore without identity: %+v %v", rep, err)
	}
	r3 := start(t, newData2)
	if r3.id.Fingerprint == fingerprint {
		t.Fatal("a new identity was expected")
	}
	r3.loginAs(t, "admin", adminPW)
}
