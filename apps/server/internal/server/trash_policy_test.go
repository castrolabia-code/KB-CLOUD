package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTrashPolicyAndEmpty(t *testing.T) {
	dir := initDir(t)
	r := start(t, dir)
	r.loginAs(t, "admin", adminPW)
	code, body := r.do(t, "GET", "/api/v1/admin/files/trash-policy", nil, nil)
	if code != 200 || body["retentionDays"].(float64) != 0 {
		t.Fatalf("default policy must never purge: %d %v", code, body)
	}
	for _, bad := range []int{-1, 3651} {
		if code, body = r.do(t, "PUT", "/api/v1/admin/files/trash-policy", map[string]int{"retentionDays": bad}, nil); code != 400 {
			t.Fatalf("invalid %d: %d %v", bad, code, body)
		}
	}
	if code, body = r.do(t, "PUT", "/api/v1/admin/files/trash-policy", map[string]int{"retentionDays": 30}, nil); code != 200 || body["retentionDays"].(float64) != 30 {
		t.Fatalf("set: %d %v", code, body)
	}
	if code, body = r.do(t, "GET", "/api/v1/admin/files/trash-policy", nil, nil); body["retentionDays"].(float64) != 30 {
		t.Fatalf("get: %d %v", code, body)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if err != nil || !strings.Contains(string(raw), `"retentionDays": 30`) {
		t.Fatalf("not persisted: %v %s", err, raw)
	}

	disk := t.TempDir()
	_ = os.WriteFile(filepath.Join(disk, "a.txt"), []byte("hola"), 0o644)
	code, body = r.do(t, "POST", "/api/v1/admin/storage/areas", map[string]string{"name": "Datos", "path": disk, "kind": "folder"}, nil)
	if code != 201 {
		t.Fatalf("create area: %d %v", code, body)
	}
	area := body["id"].(string)
	if code, body = r.do(t, "POST", "/api/v1/files/trash", map[string]string{"area": area, "path": "a.txt"}, nil); code != 200 {
		t.Fatalf("trash: %d %v", code, body)
	}
	admin := r.token
	if code, body = r.do(t, "POST", "/api/v1/admin/users", map[string]any{"username": "ana", "password": "otra clave muy segura", "role": "standard"}, nil); code != 201 {
		t.Fatalf("user: %d %v", code, body)
	}
	r.loginAs(t, "ana", "otra clave muy segura")
	if code, body = r.do(t, "DELETE", "/api/v1/files/trash", nil, nil); code != 403 {
		t.Fatalf("non-admin empty: %d %v", code, body)
	}
	if code, _ = r.do(t, "GET", "/api/v1/admin/files/trash-policy", nil, nil); code != 403 {
		t.Fatalf("non-admin policy: %d", code)
	}
	r.token = admin
	if code, body = r.do(t, "DELETE", "/api/v1/files/trash?area="+area, nil, nil); code != 200 || body["purged"].(float64) != 1 || body["freedBytes"].(float64) != 4 {
		t.Fatalf("empty: %d %v", code, body)
	}
}
