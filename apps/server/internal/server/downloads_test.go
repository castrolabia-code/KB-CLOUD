package server

import (
	"os"
	"testing"
	"time"
)

func TestDownloadCentreAPI(t *testing.T) {
	r := start(t, initDir(t))
	r.loginAs(t, "admin", adminPW)
	disk := t.TempDir()
	_ = os.Mkdir(disk+"/Bajadas", 0o755)
	code, body := r.do(t, "POST", "/api/v1/admin/storage/areas", map[string]string{"name": "Datos", "path": disk, "kind": "folder"}, nil)
	if code != 201 {
		t.Fatalf("create area: %d %v", code, body)
	}
	area := body["id"].(string)
	errCode := func(b map[string]any) any { e, _ := b["error"].(map[string]any); return e["code"] }
	if code, body = r.do(t, "POST", "/api/v1/files/downloads", map[string]any{"url": "ftp://example.com/x", "areaId": area, "path": "Bajadas"}, nil); code != 400 || errCode(body) != "download.invalid_url" {
		t.Fatalf("ftp: %d %v", code, body)
	}
	if code, body = r.do(t, "POST", "/api/v1/files/downloads", map[string]any{"url": "http://169.254.169.254/latest/", "areaId": area, "path": "Bajadas"}, nil); code != 422 || errCode(body) != "download.blocked" {
		t.Fatalf("metadata: %d %v", code, body)
	}
	if code, body = r.do(t, "POST", "/api/v1/files/downloads", map[string]any{"url": "https://example.com/a", "areaId": area, "path": "NoExiste"}, nil); code != 404 {
		t.Fatalf("missing folder: %d %v", code, body)
	}
	// The server itself: its address is loopback, refused when connecting.
	code, body = r.do(t, "POST", "/api/v1/files/downloads", map[string]any{"url": r.base + "/api/v1/health", "areaId": area, "path": "Bajadas", "priority": 1}, nil)
	if code != 422 { // literal 127.0.0.1: refused at once
		t.Fatalf("self: %d %v", code, body)
	}
	code, body = r.do(t, "POST", "/api/v1/files/downloads", map[string]any{"url": "https://kbcloud-test.invalid/x.bin", "areaId": area, "path": "Bajadas"}, nil)
	if code != 201 {
		t.Fatalf("create: %d %v", code, body)
	}
	id := body["id"].(string)
	if code, body = r.do(t, "POST", "/api/v1/files/downloads/"+id+"/pause", nil, nil); code != 200 || body["state"] != "paused" {
		// it may have failed DNS already and be waiting to retry: still pausable (queued)
		t.Fatalf("pause: %d %v", code, body)
	}
	if code, body = r.do(t, "DELETE", "/api/v1/files/downloads/"+id, nil, nil); code != 409 || errCode(body) != "download.state" {
		t.Fatalf("remove paused: %d %v", code, body)
	}
	lim := 1 << 20
	if code, body = r.do(t, "PATCH", "/api/v1/files/downloads/"+id, map[string]any{"speedLimit": lim, "priority": -1}, nil); code != 200 || body["priority"].(float64) != -1 {
		t.Fatalf("patch: %d %v", code, body)
	}
	if code, body = r.do(t, "POST", "/api/v1/files/downloads/"+id+"/cancel", nil, nil); code != 200 || body["state"] != "cancelled" {
		t.Fatalf("cancel: %d %v", code, body)
	}
	time.Sleep(50 * time.Millisecond)
	if code, body = r.do(t, "GET", "/api/v1/files/downloads", nil, nil); code != 200 || len(body["items"].([]any)) != 1 || body["maxActive"].(float64) != 2 {
		t.Fatalf("list: %d %v", code, body)
	}
	if code, body = r.do(t, "DELETE", "/api/v1/files/downloads", nil, nil); code != 200 || body["removed"].(float64) != 1 {
		t.Fatalf("clear: %d %v", code, body)
	}
	if code, _ = r.do(t, "GET", "/api/v1/files/downloads/"+id, nil, nil); code != 404 {
		t.Fatalf("gone: %d", code)
	}
}
