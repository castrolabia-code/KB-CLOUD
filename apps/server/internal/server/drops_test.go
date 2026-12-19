package server

import (
	"bytes"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

func TestFileRequestLink(t *testing.T) {
	r := start(t, initDir(t))
	r.loginAs(t, "admin", adminPW)
	disk := t.TempDir()
	_ = os.MkdirAll(filepath.Join(disk, "Recibidos"), 0o755)
	_ = os.WriteFile(filepath.Join(disk, "Recibidos", "foto.jpg"), []byte("previa"), 0o644)
	code, body := r.do(t, "POST", "/api/v1/admin/storage/areas", map[string]string{"name": "Datos", "path": disk, "kind": "folder"}, nil)
	if code != 201 {
		t.Fatalf("create area: %d %v", code, body)
	}
	area := body["id"].(string)

	for _, bad := range []map[string]any{
		{"areaId": area, "path": "Recibidos", "title": "", "validHours": 24, "maxBytes": 100, "maxFiles": 2},
		{"areaId": area, "path": "Recibidos", "title": "x", "validHours": 24 * 31, "maxBytes": 100, "maxFiles": 2},
		{"areaId": area, "path": "Recibidos", "title": "x", "validHours": 24, "maxBytes": 0, "maxFiles": 2},
	} {
		if code, body = r.do(t, "POST", "/api/v1/files/requests", bad, nil); code != 400 {
			t.Fatalf("invalid link accepted: %d %v", code, body)
		}
	}
	if code, body = r.do(t, "POST", "/api/v1/files/requests", map[string]any{"areaId": area, "path": "NoExiste", "title": "x", "validHours": 24, "maxBytes": 100, "maxFiles": 2}, nil); code != 404 {
		t.Fatalf("missing folder: %d %v", code, body)
	}
	code, body = r.do(t, "POST", "/api/v1/files/requests", map[string]any{"areaId": area, "path": "Recibidos", "title": "Fotos del cumple", "validHours": 48, "maxBytes": 20, "maxFiles": 2}, nil)
	if code != 201 {
		t.Fatalf("create link: %d %v", code, body)
	}
	tok := body["token"].(string)
	reqID := body["request"].(map[string]any)["id"].(string)
	if len(tok) != 43 {
		t.Fatalf("token: %q", tok)
	}

	owner := r.token
	r.token = "" // the public side has no account
	hdr := map[string]string{"X-KB-Drop-Token": tok}
	if code, body = r.do(t, "GET", "/api/v1/drop/info", nil, hdr); code != 200 || body["title"] != "Fotos del cumple" || body["remainingFiles"].(float64) != 2 {
		t.Fatalf("info: %d %v", code, body)
	}
	put := func(id string, off int, b []byte) int {
		req, _ := http.NewRequest("PUT", fmt.Sprintf("%s/api/v1/drop/uploads/%s?offset=%d", r.base, id, off), bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/octet-stream")
		req.Header.Set("X-KB-Drop-Token", tok)
		resp, err := r.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	// Same name as an existing file: kept apart, and the answer reveals nothing.
	code, body = r.do(t, "POST", "/api/v1/drop/uploads", map[string]any{"name": "foto.jpg", "size": 5}, hdr)
	if code != 201 || body["path"] != nil || body["areaId"] != nil {
		t.Fatalf("start: %d %v", code, body)
	}
	id := body["id"].(string)
	if c := put(id, 0, []byte("nueva")); c != 200 {
		t.Fatalf("chunk: %d", c)
	}
	if code, body = r.do(t, "POST", "/api/v1/drop/uploads/"+id+"/complete", nil, hdr); code != 204 {
		t.Fatalf("complete: %d %v", code, body)
	}
	if b, _ := os.ReadFile(filepath.Join(disk, "Recibidos", "foto.jpg")); string(b) != "previa" {
		t.Fatalf("existing file changed: %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(disk, "Recibidos", "foto (2).jpg")); string(b) != "nueva" {
		t.Fatalf("received file: %q", b)
	}
	// Over the size limit (20 bytes, 5 used).
	if code, body = r.do(t, "POST", "/api/v1/drop/uploads", map[string]any{"name": "grande.bin", "size": 16}, hdr); code != 413 || body["error"].(map[string]any)["code"] != "drop.limit_exceeded" {
		t.Fatalf("limit: %d %v", code, body)
	}
	// Names cannot climb out of the folder.
	if code, body = r.do(t, "POST", "/api/v1/drop/uploads", map[string]any{"name": "../x.txt", "size": 1}, hdr); code != 400 {
		t.Fatalf("traversal: %d %v", code, body)
	}
	// An upload of another link (or of a user) is not reachable.
	r.token = owner
	code, body = r.do(t, "POST", "/api/v1/files/uploads", map[string]any{"area": area, "path": "", "name": "mio.txt", "size": 1}, nil)
	if code != 201 {
		t.Fatalf("owner upload: %d %v", code, body)
	}
	own := body["id"].(string)
	r.token = ""
	if c := put(own, 0, []byte("x")); c != 404 {
		t.Fatalf("foreign upload reachable: %d", c)
	}

	// Revoke: the link stops working at once.
	r.token = owner
	if code, _ = r.do(t, "DELETE", "/api/v1/files/requests/"+reqID, nil, nil); code != 204 {
		t.Fatalf("revoke: %d", code)
	}
	code, body = r.do(t, "GET", "/api/v1/files/requests", nil, nil)
	it := body["items"].([]any)[0].(map[string]any)
	if code != 200 || it["active"] != false || it["usedFiles"].(float64) != 1 || it["token"] != nil {
		t.Fatalf("list: %d %v", code, body)
	}
	r.token = ""
	if code, body = r.do(t, "GET", "/api/v1/drop/info", nil, hdr); code != 404 || body["error"].(map[string]any)["code"] != "drop.not_found" {
		t.Fatalf("revoked: %d %v", code, body)
	}
	// Guessing is throttled.
	for i := 0; i < 25; i++ {
		code, _ = r.do(t, "GET", "/api/v1/drop/info", nil, map[string]string{"X-KB-Drop-Token": fmt.Sprintf("%043d", i)})
	}
	if code != 429 {
		t.Fatalf("throttle: %d", code)
	}
}
