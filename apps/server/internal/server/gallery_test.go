package server

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeJPEG(t *testing.T, path string, w, h int, mod time.Time) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = 200
	}
	img.Set(0, 0, color.Black)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, mod, mod); err != nil {
		t.Fatal(err)
	}
}

func TestGalleryAndThumbnails(t *testing.T) {
	dir := initDir(t)
	r := start(t, dir)
	r.loginAs(t, "admin", adminPW)
	disk := t.TempDir()
	day := time.Date(2026, 3, 14, 12, 0, 0, 0, time.UTC)
	writeJPEG(t, filepath.Join(disk, "Fotos", "2026", "03", "playa.jpg"), 1200, 800, day)
	writeJPEG(t, filepath.Join(disk, "Fotos", "2025", "viejo.jpg"), 100, 100, day.AddDate(-1, 0, 0))
	_ = os.WriteFile(filepath.Join(disk, "Fotos", "video.mp4"), []byte("not really a video"), 0o644)
	_ = os.Chtimes(filepath.Join(disk, "Fotos", "video.mp4"), day.Add(time.Hour), day.Add(time.Hour))
	_ = os.WriteFile(filepath.Join(disk, "Fotos", "notas.txt"), []byte("x"), 0o644)
	code, body := r.do(t, "POST", "/api/v1/admin/storage/areas", map[string]string{"name": "Datos", "path": disk, "kind": "folder"}, nil)
	if code != 201 {
		t.Fatalf("create area: %d %v", code, body)
	}
	area := body["id"].(string)
	q := func(path string) string { return "area=" + area + "&path=" + url.QueryEscape(path) }

	// A trashed photo is not part of the gallery.
	writeJPEG(t, filepath.Join(disk, "Fotos", "borrada.jpg"), 50, 50, day.Add(2*time.Hour))
	if code, body = r.do(t, "POST", "/api/v1/files/trash", map[string]string{"area": area, "path": "Fotos/borrada.jpg"}, nil); code != 200 {
		t.Fatalf("trash: %d %v", code, body)
	}

	code, body = r.do(t, "GET", "/api/v1/files/media?"+q(""), nil, nil)
	if code != 200 {
		t.Fatalf("media: %d %v", code, body)
	}
	items := body["items"].([]any)
	var got []string
	for _, it := range items {
		m := it.(map[string]any)
		got = append(got, m["path"].(string)+":"+m["kind"].(string))
	}
	want := []string{"Fotos/video.mp4:video", "Fotos/2026/03/playa.jpg:image", "Fotos/2025/viejo.jpg:image"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] {
		t.Fatalf("media order: %v", got)
	}
	if body["total"].(float64) != 3 || body["truncated"].(bool) {
		t.Fatalf("media totals: %v", body)
	}
	if code, body = r.do(t, "GET", "/api/v1/files/media?"+q("Fotos")+"&offset=1&limit=1", nil, nil); code != 200 || len(body["items"].([]any)) != 1 ||
		body["items"].([]any)[0].(map[string]any)["path"] != "Fotos/2026/03/playa.jpg" {
		t.Fatalf("media page: %d %v", code, body)
	}
	if code, body = r.do(t, "GET", "/api/v1/files/media?"+q("Fotos/notas.txt"), nil, nil); code != 422 {
		t.Fatalf("media of a file: %d %v", code, body)
	}

	thumb := func(path, size, etag string) (*http.Response, []byte) {
		req, _ := http.NewRequest("GET", r.base+"/api/v1/files/thumbnail?"+q(path)+size, nil)
		req.Header.Set("Authorization", "Bearer "+r.token)
		if etag != "" {
			req.Header.Set("If-None-Match", etag)
		}
		resp, err := r.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var b bytes.Buffer
		_, _ = b.ReadFrom(resp.Body)
		return resp, b.Bytes()
	}
	resp, b := thumb("Fotos/2026/03/playa.jpg", "", "")
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "image/jpeg" {
		t.Fatalf("thumbnail: %d %s", resp.StatusCode, b)
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(b))
	if err != nil || cfg.Width != 256 || cfg.Height != 170 {
		t.Fatalf("thumbnail size %v %v", cfg, err)
	}
	etag := resp.Header.Get("ETag")
	if resp, _ = thumb("Fotos/2026/03/playa.jpg", "", etag); resp.StatusCode != 304 {
		t.Fatalf("revalidation: %d", resp.StatusCode)
	}
	if resp, b = thumb("Fotos/2026/03/playa.jpg", "&size=1024", ""); resp.StatusCode != 200 {
		t.Fatalf("preview: %d", resp.StatusCode)
	} else if cfg, _ = jpeg.DecodeConfig(bytes.NewReader(b)); cfg.Width != 1024 {
		t.Fatalf("preview size %v", cfg)
	}
	if resp, _ = thumb("Fotos/2026/03/playa.jpg", "&size=300", ""); resp.StatusCode != 400 {
		t.Fatalf("odd size: %d", resp.StatusCode)
	}
	for _, p := range []string{"Fotos/video.mp4", "Fotos/notas.txt"} {
		if resp, b = thumb(p, "", ""); resp.StatusCode != 415 || !bytes.Contains(b, []byte("file.no_preview")) {
			t.Fatalf("%s: %d %s", p, resp.StatusCode, b)
		}
	}
	if resp, _ = thumb("Fotos/2026", "", ""); resp.StatusCode != 422 {
		t.Fatalf("folder: %d", resp.StatusCode)
	}
	// Thumbnails live in the data directory's cache, never in the user's area.
	if m, _ := filepath.Glob(filepath.Join(dir, "cache", "thumbs", "*", "*.jpg")); len(m) != 2 {
		t.Fatalf("cache files: %v", m)
	}
	if m, _ := filepath.Glob(filepath.Join(disk, "Fotos", "2026", "03", "*")); len(m) != 1 {
		t.Fatalf("area touched: %v", m)
	}

	// Someone without access gets nothing, not even the existence of the photo.
	if code, _ = r.do(t, "POST", "/api/v1/admin/users", map[string]any{"username": "ana", "password": "otra clave muy segura", "role": "standard"}, nil); code != 201 {
		t.Fatalf("create user: %d", code)
	}
	r.loginAs(t, "ana", "otra clave muy segura")
	if resp, _ = thumb("Fotos/2026/03/playa.jpg", "", ""); resp.StatusCode != 404 {
		t.Fatalf("thumbnail without access: %d", resp.StatusCode)
	}
	if code, _ = r.do(t, "GET", "/api/v1/files/media?"+q(""), nil, nil); code != 404 {
		t.Fatalf("media without access: %d", code)
	}
}

func TestViewInline(t *testing.T) {
	dir := initDir(t)
	r := start(t, dir)
	r.loginAs(t, "admin", adminPW)
	disk := t.TempDir()
	files := map[string]string{
		"Docs/manual.pdf":   "%PDF-1.4\n%fake but enough\n",
		"Docs/notas.txt":    "hola, mundo",
		"Docs/pagina.html":  "<script>alert(1)</script>",
		"Docs/dibujo.svg":   "<svg xmlns='http://www.w3.org/2000/svg'><script>alert(1)</script></svg>",
		"Música/tema.mp3":   string(make([]byte, 4096)),
		"Docs/sin tipo.bin": "x",
	}
	for p, c := range files {
		_ = os.MkdirAll(filepath.Dir(filepath.Join(disk, p)), 0o755)
		if err := os.WriteFile(filepath.Join(disk, p), []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	code, body := r.do(t, "POST", "/api/v1/admin/storage/areas", map[string]string{"name": "Datos", "path": disk, "kind": "folder"}, nil)
	if code != 201 {
		t.Fatalf("create area: %d %v", code, body)
	}
	area := body["id"].(string)
	view := func(p, rng string) (*http.Response, []byte) {
		req, _ := http.NewRequest("GET", r.base+"/api/v1/files/view?area="+area+"&path="+url.QueryEscape(p), nil)
		req.Header.Set("Authorization", "Bearer "+r.token)
		if rng != "" {
			req.Header.Set("Range", rng)
		}
		resp, err := r.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var b bytes.Buffer
		_, _ = b.ReadFrom(resp.Body)
		return resp, b.Bytes()
	}
	for p, ct := range map[string]string{"Docs/manual.pdf": "application/pdf", "Docs/notas.txt": "text/plain; charset=utf-8", "Música/tema.mp3": "audio/mpeg"} {
		resp, b := view(p, "")
		if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != ct || string(b) != files[p] {
			t.Fatalf("%s: %d %q", p, resp.StatusCode, resp.Header.Get("Content-Type"))
		}
		if !strings.HasPrefix(resp.Header.Get("Content-Disposition"), "inline") || resp.Header.Get("X-Frame-Options") != "SAMEORIGIN" ||
			resp.Header.Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("%s headers: %v", p, resp.Header)
		}
		csp := resp.Header.Get("Content-Security-Policy")
		if !strings.Contains(csp, "frame-ancestors 'self'") || strings.Contains(csp, "sandbox") != (ct != "application/pdf") {
			t.Fatalf("%s csp: %q", p, csp)
		}
	}
	// Audio can be seeked (the player asks for ranges).
	if resp, b := view("Música/tema.mp3", "bytes=1000-1999"); resp.StatusCode != 206 || len(b) != 1000 {
		t.Fatalf("range: %d %d", resp.StatusCode, len(b))
	}
	// Active content and unknown types are never shown inline: download only.
	for _, p := range []string{"Docs/pagina.html", "Docs/dibujo.svg", "Docs/sin tipo.bin"} {
		if resp, b := view(p, ""); resp.StatusCode != 415 || !bytes.Contains(b, []byte("file.no_preview")) {
			t.Fatalf("%s: %d %s", p, resp.StatusCode, b)
		}
	}
	if resp, _ := view("Docs", ""); resp.StatusCode != 422 {
		t.Fatalf("folder: %d", resp.StatusCode)
	}
	if code, _ = r.do(t, "POST", "/api/v1/admin/users", map[string]any{"username": "ana", "password": "otra clave muy segura", "role": "standard"}, nil); code != 201 {
		t.Fatalf("create user: %d", code)
	}
	r.loginAs(t, "ana", "otra clave muy segura")
	if resp, _ := view("Docs/notas.txt", ""); resp.StatusCode != 404 {
		t.Fatalf("without access: %d", resp.StatusCode)
	}
}
