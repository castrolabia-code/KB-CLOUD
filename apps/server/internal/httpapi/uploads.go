package httpapi

import (
	"mime"
	"net/http"
	"strconv"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/apierr"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/files"
)

// Resumable uploads (ADR-0016).

type uploadReq struct {
	Area       string `json:"area"`
	Path       string `json:"path"`
	Name       string `json:"name"`
	Size       *int64 `json:"size"`
	SHA256     string `json:"sha256"`
	OnConflict string `json:"onConflict"`
	Modified   string `json:"modified"`
}

func writeUpload(w http.ResponseWriter, status int, u *files.Upload) {
	w.Header().Set("Upload-Offset", strconv.FormatInt(u.Received, 10))
	writeJSON(w, status, u)
}

func (a *API) uploadCreate(w http.ResponseWriter, r *http.Request) {
	var req uploadReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Size == nil {
		apierr.Write(w, r, http.StatusBadRequest, apierr.BadRequest, "size is required")
		return
	}
	u, err := a.Files.CreateUpload(r.Context(), actor(r), files.NewUpload{
		AreaID: req.Area, Dir: req.Path, Name: req.Name, Size: *req.Size,
		SHA256: req.SHA256, OnConflict: req.OnConflict, Modified: req.Modified,
	})
	if err != nil {
		fileError(w, r, err)
		return
	}
	writeUpload(w, http.StatusCreated, u)
}

func (a *API) uploadList(w http.ResponseWriter, r *http.Request) {
	items, err := a.Files.ListUploads(r.Context(), actor(r))
	if err != nil {
		fileError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "maxChunk": files.MaxChunk})
}

func (a *API) uploadGet(w http.ResponseWriter, r *http.Request) {
	u, err := a.Files.GetUpload(r.Context(), actor(r), r.PathValue("id"))
	if err != nil {
		fileError(w, r, err)
		return
	}
	writeUpload(w, http.StatusOK, u)
}

func (a *API) uploadChunk(w http.ResponseWriter, r *http.Request) {
	if ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); ct != "application/octet-stream" {
		apierr.Write(w, r, http.StatusUnsupportedMediaType, apierr.UnsupportedMedia, "Content-Type must be application/octet-stream")
		return
	}
	offset, err := strconv.ParseInt(r.URL.Query().Get("offset"), 10, 64)
	if err != nil || offset < 0 {
		apierr.Write(w, r, http.StatusBadRequest, apierr.BadRequest, "offset query parameter is required")
		return
	}
	if r.ContentLength < 0 {
		apierr.Write(w, r, http.StatusLengthRequired, apierr.BadRequest, "Content-Length is required")
		return
	}
	u, err := a.Files.PutChunk(r.Context(), actor(r), r.PathValue("id"), offset, r.ContentLength, r.Body)
	if err != nil {
		fileError(w, r, err)
		return
	}
	writeUpload(w, http.StatusOK, u)
}

type completeReq struct {
	OnConflict string `json:"onConflict"`
}

func (a *API) uploadComplete(w http.ResponseWriter, r *http.Request) {
	var req completeReq
	if r.ContentLength != 0 && !decodeJSON(w, r, &req) {
		return
	}
	res, err := a.Files.CompleteUpload(r.Context(), actor(r), r.PathValue("id"), req.OnConflict)
	if err != nil {
		fileError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (a *API) uploadAbort(w http.ResponseWriter, r *http.Request) {
	if err := a.Files.AbortUpload(r.Context(), actor(r), r.PathValue("id")); err != nil {
		fileError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
