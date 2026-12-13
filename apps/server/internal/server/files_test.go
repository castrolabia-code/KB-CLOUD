package server

import (
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFilesOverHTTP(t *testing.T) {
	r := start(t, initDir(t))
	r.loginAs(t, "admin", adminPW)
	disk := t.TempDir()
	if err := os.WriteFile(filepath.Join(disk, "hola.txt"), []byte("hola mundo"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, body := r.do(t, "POST", "/api/v1/admin/storage/areas", map[string]string{"name": "Datos", "path": disk, "kind": "folder"}, nil)
	if code != 201 {
		t.Fatalf("create area: %d %v", code, body)
	}
	area := body["id"].(string)
	q := func(path string) string { return "area=" + area + "&path=" + url.QueryEscape(path) }

	code, body = r.do(t, "GET", "/api/v1/files/list?"+q(""), nil, nil)
	if code != 200 || body["total"].(float64) != 1 {
		t.Fatalf("list: %d %v", code, body)
	}
	code, body = r.do(t, "POST", "/api/v1/files/mkdir", map[string]string{"area": area, "path": "", "name": "Fotos"}, nil)
	if code != 201 || body["path"] != "Fotos" {
		t.Fatalf("mkdir: %d %v", code, body)
	}
	code, body = r.do(t, "POST", "/api/v1/files/mkdir", map[string]string{"area": area, "name": "Fotos"}, nil)
	if code != 409 || errCode(body) != "file.exists" {
		t.Fatalf("mkdir conflict: %d %v", code, body)
	}
	code, body = r.do(t, "POST", "/api/v1/files/mkdir", map[string]string{"area": area, "name": "x", "onConflict": "overwrite"}, nil)
	if code != 400 {
		t.Fatalf("overwrite policy must be refused: %d %v", code, body)
	}
	code, body = r.do(t, "POST", "/api/v1/files/copy", map[string]string{"area": area, "path": "hola.txt", "toPath": "Fotos"}, nil)
	if code != 200 || body["entry"].(map[string]any)["path"] != "Fotos/hola.txt" {
		t.Fatalf("copy: %d %v", code, body)
	}
	code, body = r.do(t, "GET", "/api/v1/files/list?"+q("../"), nil, nil)
	if code != 400 || errCode(body) != "path_traversal" {
		t.Fatalf("traversal: %d %v", code, body)
	}
	code, body = r.do(t, "GET", "/api/v1/files/list?"+q(".kbcloud-area.json"), nil, nil)
	if code != 404 || errCode(body) != "file.not_found" {
		t.Fatalf("marker must be hidden: %d %v", code, body)
	}

	// Download: attachment, neutral type, ranges.
	req, _ := http.NewRequest("GET", r.base+"/api/v1/files/download?"+q("hola.txt"), nil)
	req.Header.Set("Authorization", "Bearer "+r.token)
	req.Header.Set("Range", "bytes=5-")
	resp, err := r.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 206 || string(b) != "mundo" || resp.Header.Get("Content-Type") != "application/octet-stream" ||
		!strings.HasPrefix(resp.Header.Get("Content-Disposition"), "attachment") {
		t.Fatalf("download: %d %q %v", resp.StatusCode, b, resp.Header)
	}

	// Trash and restore.
	code, body = r.do(t, "POST", "/api/v1/files/trash", map[string]string{"area": area, "path": "hola.txt"}, nil)
	if code != 200 {
		t.Fatalf("trash: %d %v", code, body)
	}
	trashID := body["id"].(string)
	code, body = r.do(t, "GET", "/api/v1/files/trash", nil, nil)
	if code != 200 || len(body["items"].([]any)) != 1 {
		t.Fatalf("trash list: %d %v", code, body)
	}
	code, body = r.do(t, "POST", "/api/v1/files/trash/"+trashID+"/restore", nil, nil)
	if code != 200 || body["path"] != "hola.txt" {
		t.Fatalf("restore: %d %v", code, body)
	}

	// Area quota: set, measure (async), then a copy that does not fit is refused with 507.
	code, body = r.do(t, "PATCH", "/api/v1/admin/storage/areas/"+area, map[string]any{"quotaBytes": 100}, nil)
	if code != 200 || body["quotaBytes"].(float64) != 100 {
		t.Fatalf("set quota: %d %v", code, body)
	}
	if code, body = r.do(t, "POST", "/api/v1/admin/storage/areas/"+area+"/scan", nil, nil); code != 202 {
		t.Fatalf("scan: %d %v", code, body)
	}
	var used float64
	for i := 0; i < 100; i++ {
		_, body = r.do(t, "GET", "/api/v1/admin/storage/usage", nil, nil)
		it := body["items"].([]any)[0].(map[string]any)
		if it["usedBytes"] != nil && it["scanning"] == false {
			used = it["usedBytes"].(float64)
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if used == 0 {
		t.Fatal("scan did not finish")
	}
	if us := body["users"].([]any); len(us) != 1 || us[0].(map[string]any)["usedBytes"].(float64) != 10 {
		t.Fatalf("users usage: %v", body["users"])
	}
	code, body = r.do(t, "POST", "/api/v1/files/copy", map[string]string{"area": area, "path": "hola.txt", "toPath": "", "onConflict": "rename"}, nil)
	if code != 507 || errCode(body) != "quota.area_exceeded" {
		t.Fatalf("over quota: %d %v", code, body)
	}
	if code, _ = r.do(t, "PATCH", "/api/v1/admin/storage/areas/"+area, map[string]any{"quotaBytes": nil}, nil); code != 200 {
		t.Fatalf("remove quota: %d", code)
	}
	code, body = r.do(t, "GET", "/api/v1/files/usage", nil, nil)
	if code != 200 || body["usedBytes"].(float64) != 10 || body["quotaBytes"] != nil { // Fotos/hola.txt copied by admin
		t.Fatalf("my usage: %d %v", code, body)
	}

	// A standard user sees nothing until granted, then only the granted folder.
	code, _ = r.do(t, "POST", "/api/v1/admin/users", map[string]any{"username": "ana", "password": "otra clave muy segura", "role": "standard"}, nil)
	if code != 201 {
		t.Fatalf("create user: %d", code)
	}
	_, users := r.do(t, "GET", "/api/v1/admin/users", nil, nil)
	var anaID string
	for _, u := range users["items"].([]any) {
		if m := u.(map[string]any); m["username"] == "ana" {
			anaID = m["id"].(string)
		}
	}
	code, body = r.do(t, "PUT", "/api/v1/admin/files/grants", map[string]string{"areaId": area, "userId": anaID, "path": "Fotos", "access": "read"}, nil)
	if code != 200 || body["path"] != "Fotos" {
		t.Fatalf("grant: %d %v", code, body)
	}
	adminTok := r.token
	r.loginAs(t, "ana", "otra clave muy segura")
	code, body = r.do(t, "GET", "/api/v1/files/roots", nil, nil)
	if code != 200 || len(body["items"].([]any)) != 1 {
		t.Fatalf("roots: %d %v", code, body)
	}
	if code, body = r.do(t, "GET", "/api/v1/files/list?"+q(""), nil, nil); code != 404 {
		t.Fatalf("ungranted root: %d %v", code, body)
	}
	if code, body = r.do(t, "GET", "/api/v1/files/list?"+q("Fotos"), nil, nil); code != 200 {
		t.Fatalf("granted folder: %d %v", code, body)
	}
	code, body = r.do(t, "POST", "/api/v1/files/trash", map[string]string{"area": area, "path": "Fotos/hola.txt"}, nil)
	if code != 403 || errCode(body) != "file.access_denied" {
		t.Fatalf("read-only trash: %d %v", code, body)
	}
	if code, _ = r.do(t, "GET", "/api/v1/admin/files/grants", nil, nil); code != 403 {
		t.Fatalf("grants are admin-only: %d", code)
	}
	if code, _ = r.do(t, "DELETE", "/api/v1/files/trash/"+trashID, nil, nil); code != 403 {
		t.Fatalf("purge is admin-only: %d", code)
	}
	r.token = adminTok

	// Unplugged disk: explicit unavailability, never an empty listing.
	if err := os.Remove(filepath.Join(disk, ".kbcloud-area.json")); err != nil {
		t.Fatal(err)
	}
	code, body = r.do(t, "GET", "/api/v1/files/list?"+q(""), nil, nil)
	if code != 503 || errCode(body) != "storage.area_unavailable" {
		t.Fatalf("unavailable: %d %v", code, body)
	}
}
