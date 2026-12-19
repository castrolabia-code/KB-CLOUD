package server

import (
	"bytes"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestFamilyAlbums(t *testing.T) {
	dir := initDir(t)
	r := start(t, dir)
	r.loginAs(t, "admin", adminPW)
	disk := t.TempDir()
	day := time.Date(2026, 7, 9, 12, 0, 0, 0, time.UTC)
	writeJPEG(t, filepath.Join(disk, "Fotos", "playa.jpg"), 400, 300, day)
	writeJPEG(t, filepath.Join(disk, "Fotos", "sierra.jpg"), 400, 300, day.Add(time.Hour))
	writeJPEG(t, filepath.Join(disk, "Privado", "secreto.jpg"), 100, 100, day)
	_ = os.WriteFile(filepath.Join(disk, "Fotos", "notas.txt"), []byte("x"), 0o644)
	code, body := r.do(t, "POST", "/api/v1/admin/storage/areas", map[string]string{"name": "Datos", "path": disk, "kind": "folder"}, nil)
	if code != 201 {
		t.Fatalf("create area: %d %v", code, body)
	}
	area := body["id"].(string)
	ids := map[string]string{}
	for _, u := range []struct{ name, role string }{{"ana", "standard"}, {"beto", "standard"}, {"invitado", "guest"}} {
		code, body = r.do(t, "POST", "/api/v1/admin/users", map[string]any{"username": u.name, "password": "otra clave muy segura", "role": u.role}, nil)
		if code != 201 {
			t.Fatalf("create %s: %d %v", u.name, code, body)
		}
		ids[u.name] = body["id"].(string)
	}
	// beto can read Fotos only; ana has no file access at all.
	if code, body = r.do(t, "PUT", "/api/v1/admin/files/grants", map[string]string{"areaId": area, "userId": ids["beto"], "path": "Fotos", "access": "read"}, nil); code != 200 {
		t.Fatalf("grant: %d %v", code, body)
	}
	admin := r.token
	as := func(user string) {
		if user == "admin" {
			r.token = admin
			return
		}
		r.loginAs(t, user, "otra clave muy segura")
	}
	get := func(path string) (*http.Response, []byte) {
		req, _ := http.NewRequest("GET", r.base+path, nil)
		req.Header.Set("Authorization", "Bearer "+r.token)
		resp, err := r.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var b bytes.Buffer
		_, _ = b.ReadFrom(resp.Body)
		return resp, b.Bytes()
	}

	// beto makes an album, private by default, with photos he can read.
	as("beto")
	code, body = r.do(t, "POST", "/api/v1/albums", map[string]string{"name": "  Vacaciones 2026  "}, nil)
	if code != 201 || body["name"] != "Vacaciones 2026" || body["role"] != "owner" || body["itemCount"].(float64) != 0 {
		t.Fatalf("create album: %d %v", code, body)
	}
	al := body["id"].(string)
	base := "/api/v1/albums/" + al
	if code, body = r.do(t, "POST", base+"/items", map[string]any{"area": area, "paths": []string{"Fotos/playa.jpg", "Fotos/sierra.jpg"}}, nil); code != 200 || body["added"].(float64) != 2 {
		t.Fatalf("add items: %d %v", code, body)
	}
	if code, body = r.do(t, "POST", base+"/items", map[string]any{"area": area, "paths": []string{"Fotos/playa.jpg"}}, nil); code != 200 || body["added"].(float64) != 0 {
		t.Fatalf("add again: %d %v", code, body)
	}
	if code, body = r.do(t, "POST", base+"/items", map[string]any{"area": area, "paths": []string{"Fotos/notas.txt"}}, nil); code != 422 || body["error"].(map[string]any)["code"] != "album.not_media" {
		t.Fatalf("not media: %d %v", code, body)
	}
	if code, body = r.do(t, "POST", base+"/items", map[string]any{"area": area, "paths": []string{"Privado/secreto.jpg"}}, nil); code != 404 {
		t.Fatalf("a photo he cannot read: %d %v", code, body)
	}

	// Not shared yet: ana does not even see it exists.
	as("ana")
	if code, body = r.do(t, "GET", "/api/v1/albums", nil, nil); code != 200 || len(body["items"].([]any)) != 0 {
		t.Fatalf("ana's albums: %d %v", code, body)
	}
	if code, body = r.do(t, "GET", base, nil, nil); code != 404 || body["error"].(map[string]any)["code"] != "album.not_found" {
		t.Fatalf("private album: %d %v", code, body)
	}

	as("beto")
	if code, body = r.do(t, "PUT", base+"/members", map[string]string{"username": "nadie", "role": "viewer"}, nil); code != 404 || body["error"].(map[string]any)["code"] != "album.user_not_found" {
		t.Fatalf("unknown member: %d %v", code, body)
	}
	if code, body = r.do(t, "PUT", base+"/members", map[string]string{"username": "ana", "role": "viewer"}, nil); code != 200 || body["role"] != "viewer" {
		t.Fatalf("add member: %d %v", code, body)
	}

	// ana sees the shared photos without any file permission, but not where they live.
	as("ana")
	code, body = r.do(t, "GET", base, nil, nil)
	if code != 200 || body["role"] != "viewer" || len(body["items"].([]any)) != 2 || len(body["members"].([]any)) != 1 {
		t.Fatalf("shared album: %d %v", code, body)
	}
	first := body["items"].([]any)[0].(map[string]any)
	if first["path"] != nil || first["areaId"] != nil || first["name"] != "sierra.jpg" || first["kind"] != "image" {
		t.Fatalf("item seen by a viewer: %v", first)
	}
	item := first["id"].(string)
	if resp, b := get(base + "/items/" + item + "/thumbnail"); resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "image/jpeg" {
		t.Fatalf("thumbnail via album: %d %s", resp.StatusCode, b)
	}
	if resp, b := get(base + "/items/" + item + "/download"); resp.StatusCode != 200 || len(b) < 100 {
		t.Fatalf("download via album: %d", resp.StatusCode)
	}
	if resp, _ := get("/api/v1/files/thumbnail?area=" + area + "&path=" + url.QueryEscape("Fotos/sierra.jpg")); resp.StatusCode != 404 {
		t.Fatalf("the album does not open the folder: %d", resp.StatusCode)
	}
	for _, c := range []struct {
		method, path string
		body         any
	}{
		{"POST", base + "/items", map[string]any{"area": area, "paths": []string{"Fotos/playa.jpg"}}},
		{"PATCH", base, map[string]string{"name": "Mío"}},
		{"PUT", base + "/members", map[string]string{"username": "admin", "role": "viewer"}},
		{"DELETE", base + "/items/" + item, nil},
		{"DELETE", base, nil},
	} {
		if code, body = r.do(t, c.method, c.path, c.body, nil); code != 403 {
			t.Fatalf("viewer %s %s: %d %v", c.method, c.path, code, body)
		}
	}

	// Revoking is immediate.
	as("beto")
	if code, _ = r.do(t, "DELETE", base+"/members/"+ids["ana"], nil, nil); code != 204 {
		t.Fatalf("remove member: %d", code)
	}
	as("ana")
	if resp, _ := get(base + "/items/" + item + "/thumbnail"); resp.StatusCode != 404 {
		t.Fatalf("after revocation: %d", resp.StatusCode)
	}

	// Shared with beto's access, checked on every request: when he loses access, so does the album.
	as("beto")
	if code, _ = r.do(t, "PUT", base+"/members", map[string]string{"username": "ana", "role": "contributor"}, nil); code != 200 {
		t.Fatalf("re-add: %d", code)
	}
	as("admin")
	if code, _ = r.do(t, "DELETE", "/api/v1/admin/files/grants?area="+area+"&user="+ids["beto"]+"&path=Fotos", nil, nil); code != 204 {
		t.Fatalf("revoke grant: %d", code)
	}
	as("ana")
	if resp, b := get(base + "/items/" + item + "/thumbnail"); resp.StatusCode != 404 || !bytes.Contains(b, []byte("album.item_not_found")) {
		t.Fatalf("adder lost access: %d %s", resp.StatusCode, b)
	}
	// A contributor adds only what it can read itself.
	if code, body = r.do(t, "POST", base+"/items", map[string]any{"area": area, "paths": []string{"Privado/secreto.jpg"}}, nil); code != 404 {
		t.Fatalf("contributor without access: %d %v", code, body)
	}
	if code, _ = r.do(t, "DELETE", base+"/members/"+ids["ana"], nil, nil); code != 204 {
		t.Fatalf("a member may leave: %d", code)
	}

	// Guests can be members but cannot create albums.
	as("invitado")
	if code, _ = r.do(t, "POST", "/api/v1/albums", map[string]string{"name": "x"}, nil); code != 403 {
		t.Fatalf("guest creates: %d", code)
	}

	// Deleting the album deletes no photo.
	as("beto")
	if code, _ = r.do(t, "DELETE", base, nil, nil); code != 204 {
		t.Fatalf("delete album: %d", code)
	}
	for _, p := range []string{"Fotos/playa.jpg", "Fotos/sierra.jpg"} {
		if _, err := os.Stat(filepath.Join(disk, filepath.FromSlash(p))); err != nil {
			t.Fatalf("%s gone: %v", p, err)
		}
	}
	if code, _ = r.do(t, "GET", base, nil, nil); code != 404 {
		t.Fatalf("deleted album: %d", code)
	}
}
