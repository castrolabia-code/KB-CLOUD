package server

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVersionHistory(t *testing.T) {
	dir := initDir(t)
	r := start(t, dir)
	r.loginAs(t, "admin", adminPW)
	disk := t.TempDir()
	_ = os.MkdirAll(filepath.Join(disk, "Docs"), 0o755)
	_ = os.WriteFile(filepath.Join(disk, "Docs", "plan.txt"), []byte("uno"), 0o644)
	code, body := r.do(t, "POST", "/api/v1/admin/storage/areas", map[string]string{"name": "Datos", "path": disk, "kind": "folder"}, nil)
	if code != 201 {
		t.Fatalf("create area: %d %v", code, body)
	}
	area := body["id"].(string)
	if code, body = r.do(t, "PUT", "/api/v1/admin/files/version-policies", map[string]any{"areaId": area, "path": "Docs", "maxVersions": 5, "keepDays": -2}, nil); code != 400 {
		t.Fatalf("invalid policy: %d %v", code, body)
	}
	if code, body = r.do(t, "PUT", "/api/v1/admin/files/version-policies", map[string]any{"areaId": area, "path": "/Docs/", "maxVersions": 5}, nil); code != 200 || body["path"] != "Docs" {
		t.Fatalf("policy: %d %v", code, body)
	}
	if code, body = r.do(t, "GET", "/api/v1/admin/files/version-policies", nil, nil); code != 200 || len(body["items"].([]any)) != 1 {
		t.Fatalf("list policies: %d %v", code, body)
	}
	// Replace the file through the upload API.
	code, body = r.do(t, "POST", "/api/v1/files/uploads", map[string]any{"area": area, "path": "Docs", "name": "plan.txt", "size": 3, "onConflict": "replace"}, nil)
	if code != 201 {
		t.Fatalf("upload: %d %v", code, body)
	}
	id := body["id"].(string)
	if c, b, _ := r.chunk(t, id, 0, []byte("dos"), "application/octet-stream"); c != 200 {
		t.Fatalf("chunk: %d %v", c, b)
	}
	if code, body = r.do(t, "POST", "/api/v1/files/uploads/"+id+"/complete", nil, nil); code != 200 {
		t.Fatalf("complete: %d %v", code, body)
	}
	code, body = r.do(t, "GET", "/api/v1/files/versions?area="+area+"&path=Docs/plan.txt", nil, nil)
	items, _ := body["items"].([]any)
	if code != 200 || len(items) != 1 || body["policy"] == nil {
		t.Fatalf("versions: %d %v", code, body)
	}
	vid := items[0].(map[string]any)["id"].(string)
	req, _ := http.NewRequest("GET", r.base+"/api/v1/files/versions/"+vid+"/download", nil)
	req.Header.Set("Authorization", "Bearer "+r.token)
	resp, err := r.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || string(b) != "uno" || !strings.Contains(resp.Header.Get("Content-Disposition"), "plan.txt") {
		t.Fatalf("download: %d %q %s", resp.StatusCode, b, resp.Header.Get("Content-Disposition"))
	}
	if code, body = r.do(t, "POST", "/api/v1/files/versions/"+vid+"/restore", nil, nil); code != 200 {
		t.Fatalf("restore: %d %v", code, body)
	}
	if got, _ := os.ReadFile(filepath.Join(disk, "Docs", "plan.txt")); string(got) != "uno" {
		t.Fatalf("restored content: %q", got)
	}
	_, body = r.do(t, "GET", "/api/v1/files/versions?area="+area+"&path=Docs/plan.txt", nil, nil)
	if items = body["items"].([]any); len(items) != 1 {
		t.Fatalf("the replaced content must be kept: %v", body)
	}
	if code, body = r.do(t, "POST", "/api/v1/files/versions/nada/restore", nil, nil); code != 404 || errCode(body) != "version.not_found" {
		t.Fatalf("missing: %d %v", code, body)
	}
	if code, _ = r.do(t, "DELETE", "/api/v1/admin/files/version-policies?area="+area+"&path=Docs", nil, nil); code != 204 {
		t.Fatalf("delete policy: %d", code)
	}
	if code, _ = r.do(t, "DELETE", "/api/v1/files/versions/"+items[0].(map[string]any)["id"].(string), nil, nil); code != 204 {
		t.Fatalf("delete version: %d", code)
	}
}
