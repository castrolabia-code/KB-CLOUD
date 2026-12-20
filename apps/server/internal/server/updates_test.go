package server

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/updates"
)

// TestUpdateNotifications checks the update flow over the real API: nothing is
// trusted until the administrator adds a key, only signed manifests count, the
// apps see their packages (never the server installer unless admin), and the
// settings survive a restart.
func TestUpdateNotifications(t *testing.T) {
	dataDir := initDir(t)
	r := start(t, dataDir)
	r.loginAs(t, "admin", adminPW)

	pub, priv, _ := updates.GenerateKey()
	m := &updates.Manifest{Format: updates.Format, Product: updates.Product, Version: "99.0.0", Released: time.Now().UTC().Truncate(time.Second),
		Notes: "Novedades", Schema: 999, MinClientVersion: "0.3.0", Artifacts: []updates.Artifact{
			{Kind: updates.KindServerInstaller, Name: "KB-CLOUD-Server-Setup.exe", URL: "KB-CLOUD-Server-Setup.exe", Size: 10, SHA256: strings.Repeat("a", 64)},
			{Kind: updates.KindClientInstaller, Name: "KB-CLOUD-Setup.exe", URL: "KB-CLOUD-Setup.exe", Size: 10, SHA256: strings.Repeat("b", 64)},
		}}
	raw, err := updates.Sign(m, priv)
	if err != nil {
		t.Fatal(err)
	}

	code, body := r.do(t, "GET", "/api/v1/admin/updates", nil, nil)
	st, _ := body["status"].(map[string]any)
	if code != 200 || st["available"] != nil || st["installed"] == "" {
		t.Fatalf("status: %d %v", code, body)
	}
	if code, body = r.do(t, "POST", "/api/v1/admin/updates/manifest", json.RawMessage(raw), nil); code != 409 || errCode(body) != "update.no_keys" {
		t.Fatalf("import without keys: %d %v", code, body)
	}
	if code, body = r.do(t, "POST", "/api/v1/admin/updates/check", nil, nil); code != 409 || errCode(body) != "update.no_source" {
		t.Fatalf("check without source: %d %v", code, body)
	}
	for _, bad := range []map[string]any{{"trustedKeys": []string{"kbup1:nope"}}, {"source": "http://example.com/u.json"}} {
		if code, body = r.do(t, "PUT", "/api/v1/admin/updates/settings", bad, nil); code != 400 {
			t.Fatalf("bad settings %v: %d %v", bad, code, body)
		}
	}
	if code, body = r.do(t, "PUT", "/api/v1/admin/updates/settings", map[string]any{"source": "https://example.com/kbcloud-update.json", "trustedKeys": []string{updates.FormatKey(pub)}, "autoCheck": true}, nil); code != 200 {
		t.Fatalf("settings: %d %v", code, body)
	}

	// A manifest signed by another key is refused.
	_, other, _ := updates.GenerateKey()
	rawOther, _ := updates.Sign(m, other)
	if code, body = r.do(t, "POST", "/api/v1/admin/updates/manifest", json.RawMessage(rawOther), nil); code != 422 || errCode(body) != "update.bad_signature" {
		t.Fatalf("foreign signature: %d %v", code, body)
	}
	if code, body = r.do(t, "POST", "/api/v1/admin/updates/manifest", json.RawMessage(raw), nil); code != 200 {
		t.Fatalf("import: %d %v", code, body)
	}
	st = body["status"].(map[string]any)
	if st["newer"] != true || st["migrates"] != true || st["available"].(map[string]any)["version"] != "99.0.0" {
		t.Fatalf("status after import: %v", st)
	}
	if code, body = r.do(t, "GET", "/api/v1/updates/files/KB-CLOUD-Setup.exe", nil, nil); code != 404 || errCode(body) != "update.not_available" {
		t.Fatalf("package before download: %d %v", code, body)
	}

	// A standard user sees the app package, not the server installer, and no administration.
	if code, _ = r.do(t, "POST", "/api/v1/admin/users", map[string]any{"username": "ana", "password": "otra clave muy segura", "role": "standard"}, nil); code != 201 {
		t.Fatalf("user: %d", code)
	}
	r.loginAs(t, "ana", "otra clave muy segura")
	code, body = r.do(t, "GET", "/api/v1/updates", nil, nil)
	latest, _ := body["latest"].(map[string]any)
	if code != 200 || body["minClientVersion"] == nil || latest == nil || latest["version"] != "99.0.0" {
		t.Fatalf("client updates: %d %v", code, body)
	}
	arts := latest["artifacts"].([]any)
	if len(arts) != 1 || arts[0].(map[string]any)["kind"] != "client-installer" || arts[0].(map[string]any)["available"] != false {
		t.Fatalf("client artifacts: %v", arts)
	}
	if code, _ = r.do(t, "GET", "/api/v1/admin/updates", nil, nil); code != 403 {
		t.Fatalf("standard user reached admin updates: %d", code)
	}

	// Settings and the verified manifest survive a restart.
	r.stop(t)
	r = start(t, dataDir)
	r.loginAs(t, "admin", adminPW)
	code, body = r.do(t, "GET", "/api/v1/admin/updates", nil, nil)
	set := body["settings"].(map[string]any)
	if code != 200 || set["autoCheck"] != true || len(set["trustedKeys"].([]any)) != 1 || body["status"].(map[string]any)["available"] == nil {
		t.Fatalf("after restart: %d %v", code, body)
	}
	// Removing the key withdraws trust from the stored manifest at once.
	if code, _ = r.do(t, "PUT", "/api/v1/admin/updates/settings", map[string]any{"source": "", "trustedKeys": []string{}}, nil); code != 200 {
		t.Fatal(code)
	}
	if _, body = r.do(t, "GET", "/api/v1/updates", nil, nil); body["latest"] != nil {
		t.Fatalf("manifest still offered without its key: %v", body)
	}
}
