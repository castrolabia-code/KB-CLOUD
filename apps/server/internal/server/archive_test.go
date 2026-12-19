package server

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestZipJobs(t *testing.T) {
	dir := initDir(t)
	r := start(t, dir)
	r.loginAs(t, "admin", adminPW)
	disk := t.TempDir()
	_ = os.MkdirAll(filepath.Join(disk, "Viaje", "fotos"), 0o755)
	_ = os.WriteFile(filepath.Join(disk, "Viaje", "fotos", "a.jpg"), []byte("jpeg"), 0o644)
	_ = os.WriteFile(filepath.Join(disk, "Viaje", "notas.txt"), []byte("hola"), 0o644)
	_ = os.WriteFile(filepath.Join(disk, "roto.zip"), []byte("no"), 0o644)
	code, body := r.do(t, "POST", "/api/v1/admin/storage/areas", map[string]string{"name": "Datos", "path": disk, "kind": "folder"}, nil)
	if code != 201 {
		t.Fatalf("create area: %d %v", code, body)
	}
	area := body["id"].(string)
	wait := func() map[string]any {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for {
			_, b := r.do(t, "GET", "/api/v1/files/archive-job", nil, nil)
			if b["state"] != "running" || time.Now().After(deadline) {
				return b
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	if code, body = r.do(t, "POST", "/api/v1/files/zip", map[string]any{"area": area, "path": "", "names": []string{"Viaje"}, "name": "Viaje"}, nil); code != 202 || body["kind"] != "zip" {
		t.Fatalf("zip: %d %v", code, body)
	}
	body = wait()
	res, _ := body["result"].(map[string]any)
	if body["state"] != "done" || res == nil || res["files"].(float64) != 2 || res["entry"].(map[string]any)["path"] != "Viaje.zip" {
		t.Fatalf("zip done: %v", body)
	}
	if code, body = r.do(t, "POST", "/api/v1/files/unzip", map[string]any{"area": area, "path": "Viaje.zip"}, nil); code != 202 {
		t.Fatalf("unzip: %d %v", code, body)
	}
	body = wait()
	if body["state"] != "done" || body["result"].(map[string]any)["entry"].(map[string]any)["path"] != "Viaje (2)" {
		t.Fatalf("unzip done: %v", body)
	}
	if b, err := os.ReadFile(filepath.Join(disk, "Viaje (2)", "Viaje", "notas.txt")); err != nil || string(b) != "hola" {
		t.Fatalf("extracted: %q %v", b, err)
	}
	if code, _ = r.do(t, "POST", "/api/v1/files/unzip", map[string]any{"area": area, "path": "roto.zip"}, nil); code != 202 {
		t.Fatalf("unzip broken: %d", code)
	}
	if body = wait(); body["state"] != "failed" || body["error"] != "archive.invalid" {
		t.Fatalf("broken: %v", body)
	}
	if code, body = r.do(t, "POST", "/api/v1/files/unzip", map[string]any{"area": area, "path": "nada.zip"}, nil); code != 404 {
		t.Fatalf("missing: %d %v", code, body)
	}
	if code, _ = r.do(t, "DELETE", "/api/v1/files/archive-job", nil, nil); code != 204 {
		t.Fatalf("forget: %d", code)
	}
	if _, body = r.do(t, "GET", "/api/v1/files/archive-job", nil, nil); body["state"] != "none" {
		t.Fatalf("forgotten: %v", body)
	}
}
