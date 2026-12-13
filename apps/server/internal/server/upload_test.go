package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

// chunk sends one binary chunk; returns status, decoded body and Upload-Offset.
func (r *running) chunk(t *testing.T, id string, off int, b []byte, ct string) (int, map[string]any, string) {
	t.Helper()
	req, _ := http.NewRequest("PUT", fmt.Sprintf("%s/api/v1/files/uploads/%s?offset=%d", r.base, id, off), bytes.NewReader(b))
	req.Header.Set("Authorization", "Bearer "+r.token)
	req.Header.Set("Content-Type", ct)
	resp, err := r.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	return resp.StatusCode, m, resp.Header.Get("Upload-Offset")
}

func TestUploadOverHTTP(t *testing.T) {
	r := start(t, initDir(t))
	r.loginAs(t, "admin", adminPW)
	disk := t.TempDir()
	code, body := r.do(t, "POST", "/api/v1/admin/storage/areas", map[string]string{"name": "Datos", "path": disk, "kind": "folder"}, nil)
	if code != 201 {
		t.Fatalf("create area: %d %v", code, body)
	}
	area := body["id"].(string)

	data := bytes.Repeat([]byte("kb-cloud "), 3<<20/9) // ~3 MiB
	h := sha256.Sum256(data)
	code, body = r.do(t, "POST", "/api/v1/files/uploads", map[string]any{
		"area": area, "path": "", "name": "grande.bin", "size": len(data), "sha256": hex.EncodeToString(h[:]),
	}, nil)
	if code != 201 || body["received"].(float64) != 0 {
		t.Fatalf("create: %d %v", code, body)
	}
	id := body["id"].(string)

	// JSON bodies are not accepted as chunks.
	if c, b, _ := r.chunk(t, id, 0, data[:10], "application/json"); c != 415 {
		t.Fatalf("json chunk: %d %v", c, b)
	}
	const part = 1 << 20
	if c, b, off := r.chunk(t, id, 0, data[:part], "application/octet-stream"); c != 200 || off != fmt.Sprint(part) {
		t.Fatalf("chunk 1: %d %v %s", c, b, off)
	}
	// Wrong offset: 409 with the offset to resume from.
	if c, b, off := r.chunk(t, id, 2*part, data[2*part:], "application/octet-stream"); c != 409 || errCode(b) != "upload.offset_mismatch" || off != fmt.Sprint(part) {
		t.Fatalf("gap: %d %v %s", c, b, off)
	}
	// Resume: the client asks where to continue.
	code, body = r.do(t, "GET", "/api/v1/files/uploads/"+id, nil, nil)
	if code != 200 || body["received"].(float64) != part {
		t.Fatalf("get: %d %v", code, body)
	}
	code, body = r.do(t, "POST", "/api/v1/files/uploads/"+id+"/complete", nil, nil)
	if code != 409 || errCode(body) != "upload.incomplete" {
		t.Fatalf("early complete: %d %v", code, body)
	}
	for off := part; off < len(data); off += part {
		end := min(off+part, len(data))
		if c, b, _ := r.chunk(t, id, off, data[off:end], "application/octet-stream"); c != 200 {
			t.Fatalf("chunk at %d: %d %v", off, c, b)
		}
	}
	code, body = r.do(t, "GET", "/api/v1/files/uploads", nil, nil)
	if code != 200 || len(body["items"].([]any)) != 1 {
		t.Fatalf("list: %d %v", code, body)
	}
	code, body = r.do(t, "POST", "/api/v1/files/uploads/"+id+"/complete", map[string]string{}, nil)
	if code != 200 || body["sha256"] != hex.EncodeToString(h[:]) || body["entry"].(map[string]any)["path"] != "grande.bin" {
		t.Fatalf("complete: %d %v", code, body)
	}
	got, err := os.ReadFile(filepath.Join(disk, "grande.bin"))
	if err != nil || !bytes.Equal(got, data) {
		t.Fatal("stored file differs")
	}
	code, body = r.do(t, "GET", "/api/v1/files/uploads/"+id, nil, nil)
	if code != 404 || errCode(body) != "upload.not_found" {
		t.Fatalf("finished session: %d %v", code, body)
	}

	// Existing name: completion fails, then "keep both".
	code, body = r.do(t, "POST", "/api/v1/files/uploads", map[string]any{"area": area, "name": "grande.bin", "size": 3}, nil)
	if code != 201 {
		t.Fatalf("create 2: %d %v", code, body)
	}
	id = body["id"].(string)
	r.chunk(t, id, 0, []byte("abc"), "application/octet-stream")
	code, body = r.do(t, "POST", "/api/v1/files/uploads/"+id+"/complete", nil, nil)
	if code != 409 || errCode(body) != "file.exists" {
		t.Fatalf("conflict: %d %v", code, body)
	}
	code, body = r.do(t, "POST", "/api/v1/files/uploads/"+id+"/complete", map[string]string{"onConflict": "rename"}, nil)
	if code != 200 || body["entry"].(map[string]any)["name"] != "grande (2).bin" {
		t.Fatalf("keep both: %d %v", code, body)
	}

	// Oversized chunk is refused before reading it.
	code, body = r.do(t, "POST", "/api/v1/files/uploads", map[string]any{"area": area, "name": "x.bin", "size": 40 << 20}, nil)
	if code != 201 {
		t.Fatalf("create 3: %d %v", code, body)
	}
	id = body["id"].(string)
	if c, b, _ := r.chunk(t, id, 0, make([]byte, 16<<20+1), "application/octet-stream"); c != 413 {
		t.Fatalf("big chunk: %d %v", c, b)
	}
	if code, body = r.do(t, "DELETE", "/api/v1/files/uploads/"+id, nil, nil); code != 204 {
		t.Fatalf("abort: %d %v", code, body)
	}
	if _, err := os.Stat(filepath.Join(disk, ".kbcloud-uploads", id+".part")); !os.IsNotExist(err) {
		t.Fatal("part must be removed on abort")
	}
}
