package server

import (
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

// TestIntegrationCredentialsAndProtection checks that an integration credential
// reaches only its folder, never administration, stops at once when revoked,
// and that a burst of renames pauses it until an administrator resumes it.
func TestIntegrationCredentialsAndProtection(t *testing.T) {
	dataDir := initDir(t)
	r := start(t, dataDir)
	r.loginAs(t, "admin", adminPW)
	disk := t.TempDir()
	for _, rel := range []string{"Musica/tema.mp3", "Privado/secreto.txt"} {
		p := filepath.Join(disk, filepath.FromSlash(rel))
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	code, body := r.do(t, "POST", "/api/v1/admin/storage/areas", map[string]string{"name": "Familia", "path": disk, "kind": "folder"}, nil)
	if code != 201 {
		t.Fatalf("area: %d %v", code, body)
	}
	area := body["id"].(string)

	code, body = r.do(t, "POST", "/api/v1/admin/integrations", map[string]any{"name": "KB Musiquero", "areaId": area, "path": "/Musica/", "expiresDays": 30}, nil)
	if code != 201 {
		t.Fatalf("create: %d %v", code, body)
	}
	ro := body["token"].(string)
	cred := body["credential"].(map[string]any)
	if cred["path"] != "Musica" || cred["write"] != false || cred["expiresAt"] == nil {
		t.Fatalf("credential: %v", cred)
	}
	as := func(tok string) map[string]string { return map[string]string{"Authorization": "Bearer " + tok} }
	q := func(p string) string { return "area=" + area + "&path=" + url.QueryEscape(p) }

	if code, body = r.do(t, "GET", "/api/v1/integration", nil, as(ro)); code != 200 || body["name"] != "KB Musiquero" || body["apiVersion"] != "v1" {
		t.Fatalf("whoami: %d %v", code, body)
	}
	if code, body = r.do(t, "GET", "/api/v1/files/roots", nil, as(ro)); code != 200 || len(body["items"].([]any)) != 1 {
		t.Fatalf("roots: %d %v", code, body)
	}
	if code, body = r.do(t, "GET", "/api/v1/files/list?"+q("Musica"), nil, as(ro)); code != 200 {
		t.Fatalf("list inside: %d %v", code, body)
	}
	for _, p := range []string{"Privado", ""} {
		if code, body = r.do(t, "GET", "/api/v1/files/list?"+q(p), nil, as(ro)); code != 404 {
			t.Fatalf("list %q outside the scope: %d %v", p, code, body)
		}
	}
	if code, body = r.do(t, "POST", "/api/v1/files/mkdir", map[string]string{"area": area, "path": "Musica", "name": "Nueva"}, as(ro)); code != 403 {
		t.Fatalf("read-only mkdir: %d %v", code, body)
	}
	for _, p := range []string{"/api/v1/admin/users", "/api/v1/files/search?q=x", "/api/v1/vault", "/api/v1/auth/me", "/api/v1/files/downloads"} {
		if code, body = r.do(t, "GET", p, nil, as(ro)); code != 403 || errCode(body) != "integration.forbidden" {
			t.Fatalf("%s: %d %v", p, code, body)
		}
	}
	// The admin's session is unaffected and sees the credential.
	code, body = r.do(t, "GET", "/api/v1/admin/integrations", nil, nil)
	if code != 200 || len(body["items"].([]any)) != 1 {
		t.Fatalf("list: %d %v", code, body)
	}
	if code, _ = r.do(t, "DELETE", "/api/v1/admin/integrations/"+cred["id"].(string), nil, nil); code != 404 {
		t.Fatalf("delete of an active credential must be refused: %d", code)
	}
	if code, _ = r.do(t, "POST", "/api/v1/admin/integrations/"+cred["id"].(string)+"/revoke", nil, nil); code != 204 {
		t.Fatalf("revoke: %d", code)
	}
	if code, _ = r.do(t, "GET", "/api/v1/integration", nil, as(ro)); code != 401 {
		t.Fatalf("revoked token still works: %d", code)
	}
	if code, _ = r.do(t, "DELETE", "/api/v1/admin/integrations/"+cred["id"].(string), nil, nil); code != 204 {
		t.Fatalf("delete revoked: %d", code)
	}

	// A read-write credential, then a burst of renames (as ransomware would).
	code, body = r.do(t, "POST", "/api/v1/admin/integrations", map[string]any{"name": "Sincronizador", "areaId": area, "path": "Musica", "write": true}, nil)
	if code != 201 {
		t.Fatalf("create rw: %d %v", code, body)
	}
	rw := body["token"].(string)
	if code, body = r.do(t, "POST", "/api/v1/files/mkdir", map[string]string{"area": area, "path": "Musica", "name": "Nueva"}, as(rw)); code != 201 {
		t.Fatalf("rw mkdir: %d %v", code, body)
	}
	name := "tema.mp3"
	paused := -1
	for i := 0; i < 205; i++ {
		next := "tema-" + strconv.Itoa(i) + ".mp3"
		code, body = r.do(t, "POST", "/api/v1/files/rename", map[string]string{"area": area, "path": "Musica/" + name, "newName": next}, as(rw))
		if code == 423 {
			if errCode(body) != "protect.paused" {
				t.Fatalf("paused code: %v", body)
			}
			paused = i
			break
		}
		if code != 200 {
			t.Fatalf("rename %d: %d %v", i, code, body)
		}
		name = next
	}
	if paused != 201 { // the 201st change crosses the limit and still goes through
		t.Fatalf("expected a pause after 201 changes, got %d", paused)
	}
	// Reading still works while paused.
	if code, _ = r.do(t, "GET", "/api/v1/files/list?"+q("Musica"), nil, as(rw)); code != 200 {
		t.Fatalf("list while paused: %d", code)
	}
	code, body = r.do(t, "GET", "/api/v1/admin/protection", nil, nil)
	items := body["items"].([]any)
	if code != 200 || len(items) != 1 || items[0].(map[string]any)["label"] != "Sincronizador" {
		t.Fatalf("pauses: %d %v", code, body)
	}
	key := items[0].(map[string]any)["key"].(string)
	if code, _ = r.do(t, "POST", "/api/v1/admin/protection/resume", map[string]string{"key": key}, nil); code != 204 {
		t.Fatalf("resume: %d", code)
	}
	if code, body = r.do(t, "POST", "/api/v1/files/rename", map[string]string{"area": area, "path": "Musica/" + name, "newName": "tema.mp3"}, as(rw)); code != 200 {
		t.Fatalf("after resume: %d %v", code, body)
	}
	if _, err := os.Stat(filepath.Join(disk, "Privado", "secreto.txt")); err != nil {
		t.Fatal(err)
	}
}
