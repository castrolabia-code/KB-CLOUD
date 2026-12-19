package server

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
)

func TestVaultOverHTTP(t *testing.T) {
	r := start(t, initDir(t))
	r.loginAs(t, "admin", adminPW)
	disk := t.TempDir()
	code, body := r.do(t, "POST", "/api/v1/admin/storage/areas", map[string]string{"name": "Datos", "path": disk, "kind": "folder"}, nil)
	if code != 201 {
		t.Fatalf("create area: %d %v", code, body)
	}
	area := body["id"].(string)
	errCode := func(b map[string]any) any { e, _ := b["error"].(map[string]any); return e["code"] }
	if code, body = r.do(t, "GET", "/api/v1/vault", nil, nil); code != 200 || body["exists"] != false {
		t.Fatalf("status: %d %v", code, body)
	}
	if code, body = r.do(t, "GET", "/api/v1/vault/files", nil, nil); code != 403 || errCode(body) != "vault.locked" {
		t.Fatalf("closed list: %d %v", code, body)
	}
	if code, body = r.do(t, "POST", "/api/v1/vault", map[string]any{"areaId": area, "path": "", "passphrase": adminPW, "acceptLossRisk": true}, nil); code != 400 || errCode(body) != "vault.same_as_login" {
		t.Fatalf("login password: %d %v", code, body)
	}
	code, body = r.do(t, "POST", "/api/v1/vault", map[string]any{"areaId": area, "path": "", "passphrase": "frase de la caja fuerte", "acceptLossRisk": true}, nil)
	if code != 201 || len(body["recoveryKey"].(string)) < 50 {
		t.Fatalf("create: %d %v", code, body)
	}
	data := bytes.Repeat([]byte("documento privado "), 10000) // ~180 KB: 3 segments
	code, body = r.do(t, "POST", "/api/v1/vault/files", map[string]any{"name": "escritura.pdf", "size": len(data)}, nil)
	if code != 201 {
		t.Fatalf("start: %d %v", code, body)
	}
	id := body["id"].(string)
	req, _ := http.NewRequest("PUT", fmt.Sprintf("%s/api/v1/vault/files/%s/content?offset=0", r.base, id), bytes.NewReader(data))
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Authorization", "Bearer "+r.token)
	resp, err := r.client.Do(req)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("chunk: %v %d", err, resp.StatusCode)
	}
	resp.Body.Close()
	if code, body = r.do(t, "POST", "/api/v1/vault/files/"+id+"/complete", nil, nil); code != 200 || body["state"] != "ready" {
		t.Fatalf("complete: %d %v", code, body)
	}
	get := func() (int, []byte, http.Header) {
		req, _ := http.NewRequest("GET", r.base+"/api/v1/vault/files/"+id+"/content", nil)
		req.Header.Set("Authorization", "Bearer "+r.token)
		resp, err := r.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, b, resp.Header
	}
	c, b, h := get()
	if c != 200 || !bytes.Equal(b, data) || h.Get("Cache-Control") != "no-store" || !strings.HasPrefix(h.Get("Content-Disposition"), "attachment") {
		t.Fatalf("download: %d %d %v", c, len(b), h)
	}
	// Nothing of the vault shows in the file API, search or on disk in clear.
	if code, body = r.do(t, "GET", "/api/v1/files/search?area="+area+"&name=escritura", nil, nil); code != 200 || len(body["items"].([]any)) != 0 {
		t.Fatalf("search found vault content: %d %v", code, body)
	}
	entries, _ := os.ReadDir(disk)
	for _, e := range entries {
		if e.Name() != ".kbcloud-vault" && !strings.HasPrefix(e.Name(), ".kbcloud") {
			t.Fatalf("unexpected file %s", e.Name())
		}
	}
	// Closing locks it; the passphrase opens it again.
	if code, _ = r.do(t, "POST", "/api/v1/vault/close", nil, nil); code != 204 {
		t.Fatalf("close: %d", code)
	}
	if c, _, _ = get(); c != 403 {
		t.Fatalf("closed download: %d", c)
	}
	if code, body = r.do(t, "POST", "/api/v1/vault/open", map[string]any{"passphrase": "no es"}, nil); code != 403 || errCode(body) != "vault.wrong_secret" {
		t.Fatalf("wrong: %d %v", code, body)
	}
	if code, body = r.do(t, "POST", "/api/v1/vault/open", map[string]any{"passphrase": "frase de la caja fuerte"}, nil); code != 200 || body["open"] != true || body["files"].(float64) != 1 {
		t.Fatalf("open: %d %v", code, body)
	}
	// Another login session of the same user does not see it open.
	other := start2(t, r)
	if code, _ = other.do(t, "GET", "/api/v1/vault/files", nil, nil); code != 403 {
		t.Fatalf("other session: %d", code)
	}
	if code, _ = r.do(t, "DELETE", "/api/v1/vault/files/"+id, nil, nil); code != 204 {
		t.Fatalf("delete: %d", code)
	}
}

// start2 logs the same admin in again (a second session on the same server).
func start2(t *testing.T, r *running) *running {
	cp := *r
	cp.token = ""
	cp.loginAs(t, "admin", adminPW)
	return &cp
}
