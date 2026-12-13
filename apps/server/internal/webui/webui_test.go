package webui

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func get(t *testing.T, method, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	Handler().ServeHTTP(rec, httptest.NewRequest(method, path, nil))
	return rec
}

func TestHandler(t *testing.T) {
	if rec := get(t, http.MethodPost, "/"); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST: %d", rec.Code)
	}
	if !Available() {
		// Go-only build: the panel is absent and says so with a JSON error.
		rec := get(t, http.MethodGet, "/")
		if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "service_unavailable") {
			t.Fatalf("unbuilt panel: %d %s", rec.Code, rec.Body)
		}
		t.Skip("web panel not built (run npm run build in apps/web); built-panel checks skipped")
	}
	for _, p := range []string{"/", "/some/client/route"} {
		rec := get(t, http.MethodGet, p)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `<div id="app">`) {
			t.Fatalf("%s: %d", p, rec.Code)
		}
		if strings.Contains(rec.Header().Get("Cache-Control"), "immutable") {
			t.Fatalf("%s: index.html must not be cached as immutable", p)
		}
	}
	// Traversal attempts never reach the file system (net/http refuses "..").
	if rec := get(t, http.MethodGet, "/../../etc/passwd"); rec.Code != http.StatusBadRequest || strings.Contains(rec.Body.String(), "root:") {
		t.Fatalf("traversal: %d", rec.Code)
	}
	if rec := get(t, http.MethodGet, "/assets/missing.js"); rec.Code != http.StatusNotFound {
		t.Fatalf("missing asset: %d", rec.Code)
	}
	assets, _ := fs.Glob(embedded, "dist/assets/*.js")
	if len(assets) == 0 {
		t.Fatal("no JS assets embedded")
	}
	rec := get(t, http.MethodGet, strings.TrimPrefix(assets[0], "dist"))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("asset: %d %q", rec.Code, rec.Header().Get("Cache-Control"))
	}
	if rec := get(t, http.MethodGet, "/.gitkeep"); strings.Contains(rec.Body.String(), "gitkeep") || rec.Code != http.StatusOK {
		t.Fatalf("dotfile handling: %d", rec.Code)
	}
}
