package httpapi

import (
	"net/http"
	"path"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/files"
)

// File version history (ADR-0030).

func (a *API) listVersions(w http.ResponseWriter, r *http.Request) {
	l, err := a.Files.Versions(r.Context(), actor(r), r.URL.Query().Get("area"), r.URL.Query().Get("path"))
	if err != nil {
		fileError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, l)
}

func (a *API) downloadVersion(w http.ResponseWriter, r *http.Request) {
	f, v, err := a.Files.OpenVersion(r.Context(), actor(r), r.PathValue("id"))
	if err != nil {
		fileError(w, r, err)
		return
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		fileError(w, r, err)
		return
	}
	// The stored file is named by its id: give the browser the original name.
	serveDownloadAs(w, r, f, fi, path.Base(v.Path))
}

func (a *API) restoreVersion(w http.ResponseWriter, r *http.Request) {
	e, err := a.Files.RestoreVersion(r.Context(), actor(r), r.PathValue("id"))
	if err != nil {
		fileError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, e)
}

func (a *API) deleteVersion(w http.ResponseWriter, r *http.Request) {
	if err := a.Files.DeleteVersion(r.Context(), actor(r), r.PathValue("id")); err != nil {
		fileError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) listVersionPolicies(w http.ResponseWriter, r *http.Request) {
	ps, err := a.Files.VersionPolicies(r.Context(), actor(r))
	if err != nil {
		fileError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": ps})
}

func (a *API) setVersionPolicy(w http.ResponseWriter, r *http.Request) {
	var p files.VersionPolicy
	if !decodeJSON(w, r, &p) {
		return
	}
	out, err := a.Files.SetVersionPolicy(r.Context(), actor(r), p)
	if err != nil {
		fileError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *API) deleteVersionPolicy(w http.ResponseWriter, r *http.Request) {
	if err := a.Files.DeleteVersionPolicy(r.Context(), actor(r), r.URL.Query().Get("area"), r.URL.Query().Get("path")); err != nil {
		fileError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
