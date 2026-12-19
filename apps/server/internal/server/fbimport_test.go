package server

import (
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestFileBrowserImport detects a FileBrowser Quantum folder through the API,
// copies one of its sources into an area and checks the original is untouched.
func TestFileBrowserImport(t *testing.T) {
	dataDir := initDir(t)
	r := start(t, dataDir)
	r.loginAs(t, "admin", adminPW)
	disk := t.TempDir()
	code, body := r.do(t, "POST", "/api/v1/admin/storage/areas", map[string]string{"name": "Familia", "path": disk, "kind": "folder"}, nil)
	if code != 201 {
		t.Fatalf("area: %d %v", code, body)
	}
	area := body["id"].(string)

	fb := t.TempDir()
	nube := filepath.Join(t.TempDir(), "Nube Castro")
	for rel, s := range map[string]string{"Fotos/a.jpg": "foto A", "Docs/b.txt": "doc B"} {
		p := filepath.Join(nube, filepath.FromSlash(rel))
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cfg := "http:\n  port: 8080\nserver:\n  sources:\n    - path: \"" + filepath.ToSlash(nube) + "\"\n      name: \"Nube Castro\"\n    - path: \"" + filepath.ToSlash(disk) + "\"\n"
	if err := os.WriteFile(filepath.Join(fb, "config.yaml"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}

	code, body = r.do(t, "GET", "/api/v1/admin/import/filebrowser?dir="+url.QueryEscape(t.TempDir()), nil, nil)
	if code != 200 || body["report"] != nil || body["problem"] == nil {
		t.Fatalf("empty dir: %d %v", code, body)
	}
	code, body = r.do(t, "GET", "/api/v1/admin/import/filebrowser?dir="+url.QueryEscape(fb), nil, nil)
	rep, _ := body["report"].(map[string]any)
	if code != 200 || rep == nil || rep["port"].(float64) != 8080 || rep["conflict"] != false {
		t.Fatalf("detect: %d %v", code, body)
	}
	srcs := rep["sources"].([]any)
	if len(srcs) != 2 || srcs[0].(map[string]any)["exists"] != true || srcs[1].(map[string]any)["areaId"] != area {
		t.Fatalf("sources: %v", srcs)
	}

	// The second source is the area itself: copying it into the area is refused.
	if code, body = r.do(t, "POST", "/api/v1/admin/import/filebrowser/copy", map[string]any{"dir": fb, "source": 1, "targetAreaId": area, "name": "x"}, nil); code != 422 || errCode(body) != "import.invalid_source" {
		t.Fatalf("overlap: %d %v", code, body)
	}
	if code, body = r.do(t, "POST", "/api/v1/admin/import/filebrowser/copy", map[string]any{"dir": fb, "source": 7, "targetAreaId": area, "name": "x"}, nil); code != 422 {
		t.Fatalf("bad index: %d %v", code, body)
	}
	if code, body = r.do(t, "POST", "/api/v1/admin/import/filebrowser/copy", map[string]any{"dir": fb, "source": 0, "targetAreaId": area, "name": "Nube Castro"}, nil); code != 202 {
		t.Fatalf("copy: %d %v", code, body)
	}
	var last map[string]any
	for i := 0; i < 200; i++ {
		_, body = r.do(t, "GET", "/api/v1/admin/import/filebrowser?dir="+url.QueryEscape(fb), nil, nil)
		if body["active"] == nil && body["last"] != nil {
			last = body["last"].(map[string]any)
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if last == nil || last["error"] != nil || last["files"].(float64) != 2 {
		t.Fatalf("result: %v", last)
	}
	if b, err := os.ReadFile(filepath.Join(disk, "Nube Castro", "Fotos", "a.jpg")); err != nil || string(b) != "foto A" {
		t.Fatalf("copied file: %q %v", b, err)
	}
	if b, err := os.ReadFile(filepath.Join(nube, "Fotos", "a.jpg")); err != nil || string(b) != "foto A" {
		t.Fatalf("original changed: %q %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(nube, ".kbcloud-area.json")); !os.IsNotExist(err) {
		t.Fatalf("copy must not mark the original: %v", err)
	}
}
