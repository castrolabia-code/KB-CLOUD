// Package webui serves the browser administration panel (apps/web), which is
// built by Vite into dist/ and embedded in the binary. When the panel has not
// been built (a Go-only build), Handler answers 503 so the API keeps working.
package webui

import (
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/apierr"
)

//go:embed all:dist
var embedded embed.FS

// Available reports whether a built panel is embedded.
func Available() bool {
	_, err := fs.Stat(embedded, "dist/index.html")
	return err == nil
}

// Handler serves the panel. Hashed files under /assets/ are cached forever;
// any other path that is not a file falls back to index.html so client-side
// routes work after a reload.
func Handler() http.Handler {
	root, _ := fs.Sub(embedded, "dist")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			apierr.Write(w, r, http.StatusMethodNotAllowed, apierr.MethodNotAllowed, "method not allowed")
			return
		}
		if !Available() {
			apierr.Write(w, r, http.StatusServiceUnavailable, apierr.Unavailable, "web panel not built")
			return
		}
		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if name == "" || strings.HasPrefix(name, ".") {
			name = "index.html"
		}
		if st, err := fs.Stat(root, name); err != nil || st.IsDir() {
			if strings.HasPrefix(name, "assets/") {
				apierr.Write(w, r, http.StatusNotFound, apierr.NotFound, "not found")
				return
			}
			name = "index.html"
		}
		if strings.HasPrefix(name, "assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		http.ServeFileFS(w, r, root, name)
	})
}
