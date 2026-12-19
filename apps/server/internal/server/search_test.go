package server

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSearchAndDuplicates(t *testing.T) {
	dir := initDir(t)
	r := start(t, dir)
	r.loginAs(t, "admin", adminPW)
	disk := t.TempDir()
	content := strings.Repeat("foto", 50000)
	for p, c := range map[string]string{"Fotos/playa.jpg": content, "Copias/playa copia.jpg": content, "Docs/playa.pdf": "x", "Docs/otro.txt": "y"} {
		_ = os.MkdirAll(filepath.Dir(filepath.Join(disk, p)), 0o755)
		if err := os.WriteFile(filepath.Join(disk, p), []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	code, body := r.do(t, "POST", "/api/v1/admin/storage/areas", map[string]string{"name": "Datos", "path": disk, "kind": "folder"}, nil)
	if code != 201 {
		t.Fatalf("create area: %d %v", code, body)
	}
	area := body["id"].(string)
	q := url.Values{"area": {area}, "q": {"playa"}, "type": {"image"}, "after": {"2000-01-01"}}
	code, body = r.do(t, "GET", "/api/v1/files/search?"+q.Encode(), nil, nil)
	if code != 200 || len(body["items"].([]any)) != 2 || body["truncated"] != false {
		t.Fatalf("search: %d %v", code, body)
	}
	for _, bad := range []string{"type=exe", "minSize=abc", "before=ayer", "minSize=9&maxSize=1"} {
		if code, body = r.do(t, "GET", "/api/v1/files/search?area="+area+"&"+bad, nil, nil); code != 400 {
			t.Fatalf("%s: %d %v", bad, code, body)
		}
	}

	if code, body = r.do(t, "GET", "/api/v1/files/duplicates", nil, nil); code != 200 || body["state"] != "none" {
		t.Fatalf("no job: %d %v", code, body)
	}
	if code, body = r.do(t, "POST", "/api/v1/files/duplicates", map[string]any{"area": area, "path": "Nada"}, nil); code != 404 {
		t.Fatalf("missing folder: %d %v", code, body)
	}
	if code, body = r.do(t, "POST", "/api/v1/files/duplicates", map[string]any{"area": area, "path": ""}, nil); code != 202 || body["state"] != "running" {
		t.Fatalf("start: %d %v", code, body)
	}
	deadline := time.Now().Add(10 * time.Second)
	for body["state"] == "running" && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
		_, body = r.do(t, "GET", "/api/v1/files/duplicates", nil, nil)
	}
	rep, _ := body["report"].(map[string]any)
	if body["state"] != "done" || rep == nil || len(rep["groups"].([]any)) != 1 || rep["reclaimableBytes"].(float64) != float64(len(content)) {
		t.Fatalf("report: %v", body)
	}
	// The report is per user; another user sees none.
	if code, body = r.do(t, "POST", "/api/v1/admin/users", map[string]any{"username": "ana", "password": "otra clave muy segura", "role": "standard"}, nil); code != 201 {
		t.Fatalf("user: %d %v", code, body)
	}
	admin := r.token
	r.loginAs(t, "ana", "otra clave muy segura")
	if _, body = r.do(t, "GET", "/api/v1/files/duplicates", nil, nil); body["state"] != "none" {
		t.Fatalf("other user: %v", body)
	}
	if code, _ = r.do(t, "POST", "/api/v1/files/duplicates", map[string]any{"area": area}, nil); code != 404 {
		t.Fatalf("no access: %d", code)
	}
	r.token = admin
	if code, _ = r.do(t, "DELETE", "/api/v1/files/duplicates", nil, nil); code != 204 {
		t.Fatalf("forget: %d", code)
	}
	if _, body = r.do(t, "GET", "/api/v1/files/duplicates", nil, nil); body["state"] != "none" {
		t.Fatalf("forgotten: %v", body)
	}
	for _, p := range []string{"Fotos/playa.jpg", "Copias/playa copia.jpg"} {
		if _, err := os.Stat(filepath.Join(disk, p)); err != nil {
			t.Fatalf("a scan must never delete: %v", err)
		}
	}
}
