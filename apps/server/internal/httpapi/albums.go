package httpapi

import (
	"errors"
	"net/http"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/albums"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/apierr"
)

// albumRoutes mounts family albums (ADR-0026) for any signed-in user; what each
// one may do is decided by its role in the album.
func (a *API) albumRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/albums", a.albumList)
	mux.HandleFunc("POST /api/v1/albums", a.albumCreate)
	mux.HandleFunc("GET /api/v1/albums/{id}", a.albumGet)
	mux.HandleFunc("PATCH /api/v1/albums/{id}", a.albumRename)
	mux.HandleFunc("DELETE /api/v1/albums/{id}", a.albumDelete)
	mux.HandleFunc("PUT /api/v1/albums/{id}/members", a.albumSetMember)
	mux.HandleFunc("DELETE /api/v1/albums/{id}/members/{user}", a.albumRemoveMember)
	mux.HandleFunc("POST /api/v1/albums/{id}/items", a.albumAddItems)
	mux.HandleFunc("DELETE /api/v1/albums/{id}/items/{item}", a.albumRemoveItem)
	mux.HandleFunc("GET /api/v1/albums/{id}/items/{item}/thumbnail", a.albumItemThumbnail)
	mux.HandleFunc("GET /api/v1/albums/{id}/items/{item}/download", a.albumItemDownload)
}

func albumError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, albums.ErrNotFound):
		apierr.Write(w, r, http.StatusNotFound, apierr.AlbumNotFound, err.Error())
	case errors.Is(err, albums.ErrItemNotFound):
		apierr.Write(w, r, http.StatusNotFound, apierr.AlbumItemNotFound, err.Error())
	case errors.Is(err, albums.ErrUserNotFound):
		apierr.Write(w, r, http.StatusNotFound, apierr.AlbumUserNotFound, err.Error())
	case errors.Is(err, albums.ErrForbidden):
		apierr.Write(w, r, http.StatusForbidden, apierr.Forbidden, err.Error())
	case errors.Is(err, albums.ErrNotMedia):
		apierr.Write(w, r, http.StatusUnprocessableEntity, apierr.AlbumNotMedia, err.Error())
	case errors.Is(err, albums.ErrFull):
		apierr.Write(w, r, http.StatusConflict, apierr.AlbumFull, err.Error())
	case errors.Is(err, albums.ErrInvalid):
		apierr.Write(w, r, http.StatusBadRequest, apierr.BadRequest, err.Error())
	default:
		fileError(w, r, err) // file checks while adding or opening, then internal
	}
}

func (a *API) albumList(w http.ResponseWriter, r *http.Request) {
	list, err := a.Albums.List(r.Context(), actor(r))
	if err != nil {
		albumError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

type albumName struct {
	Name string `json:"name"`
}

func (a *API) albumCreate(w http.ResponseWriter, r *http.Request) {
	var req albumName
	if !decodeJSON(w, r, &req) {
		return
	}
	al, err := a.Albums.Create(r.Context(), actor(r), req.Name)
	if err != nil {
		albumError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, al)
}

func (a *API) albumGet(w http.ResponseWriter, r *http.Request) {
	d, err := a.Albums.Get(r.Context(), actor(r), r.PathValue("id"))
	if err != nil {
		albumError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (a *API) albumRename(w http.ResponseWriter, r *http.Request) {
	var req albumName
	if !decodeJSON(w, r, &req) {
		return
	}
	al, err := a.Albums.Rename(r.Context(), actor(r), r.PathValue("id"), req.Name)
	if err != nil {
		albumError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, al)
}

func (a *API) albumDelete(w http.ResponseWriter, r *http.Request) {
	if err := a.Albums.Delete(r.Context(), actor(r), r.PathValue("id")); err != nil {
		albumError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) albumSetMember(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username string `json:"username"`
		Role     string `json:"role"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	m, err := a.Albums.SetMember(r.Context(), actor(r), r.PathValue("id"), req.Username, req.Role)
	if err != nil {
		albumError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, m)
}

func (a *API) albumRemoveMember(w http.ResponseWriter, r *http.Request) {
	if err := a.Albums.RemoveMember(r.Context(), actor(r), r.PathValue("id"), r.PathValue("user")); err != nil {
		albumError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) albumAddItems(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Area  string   `json:"area"`
		Paths []string `json:"paths"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	n, err := a.Albums.AddItems(r.Context(), actor(r), r.PathValue("id"), req.Area, req.Paths)
	if err != nil {
		albumError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"added": n})
}

func (a *API) albumRemoveItem(w http.ResponseWriter, r *http.Request) {
	if err := a.Albums.RemoveItem(r.Context(), actor(r), r.PathValue("id"), r.PathValue("item")); err != nil {
		albumError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) albumItemThumbnail(w http.ResponseWriter, r *http.Request) {
	size, ok := thumbSize(w, r)
	if !ok {
		return
	}
	f, fi, key, err := a.Albums.OpenItem(r.Context(), actor(r), r.PathValue("id"), r.PathValue("item"))
	if err != nil {
		albumError(w, r, err)
		return
	}
	defer f.Close()
	a.serveThumb(w, r, key, f, fi, size)
}

func (a *API) albumItemDownload(w http.ResponseWriter, r *http.Request) {
	f, fi, _, err := a.Albums.OpenItem(r.Context(), actor(r), r.PathValue("id"), r.PathValue("item"))
	if err != nil {
		albumError(w, r, err)
		return
	}
	defer f.Close()
	serveDownload(w, r, f, fi)
}
