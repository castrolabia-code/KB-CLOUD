package httpapi

import (
	"errors"
	"mime"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/apierr"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/drops"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/files"
)

// File request links ("buzón", ADR-0031). The public side needs no account:
// the token travels in the X-KB-Drop-Token header (never in the URL, so it
// stays out of logs) and is the only credential.

const dropTokenHeader = "X-KB-Drop-Token"

// failLimiter counts failed token lookups per address in a sliding window.
type failLimiter struct {
	mu   sync.Mutex
	hits map[string][]time.Time
}

const (
	dropFailMax    = 20
	dropFailWindow = 10 * time.Minute
)

func (l *failLimiter) blocked(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.prune(ip, time.Now())) >= dropFailMax
}

func (l *failLimiter) fail(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	if l.hits == nil {
		l.hits = map[string][]time.Time{}
	}
	if len(l.hits) > 10_000 { // bound memory: forget every address
		clear(l.hits)
	}
	l.hits[ip] = append(l.prune(ip, now), now)
}

func (l *failLimiter) prune(ip string, now time.Time) []time.Time {
	h := l.hits[ip]
	i := 0
	for i < len(h) && now.Sub(h[i]) > dropFailWindow {
		i++
	}
	h = h[i:]
	if len(h) == 0 {
		delete(l.hits, ip)
	} else {
		l.hits[ip] = h
	}
	return h
}

func (a *API) dropPublicRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/drop/info", a.dropInfo)
	mux.HandleFunc("POST /api/v1/drop/uploads", a.dropUploadCreate)
	mux.HandleFunc("GET /api/v1/drop/uploads/{id}", a.dropUploadGet)
	mux.HandleFunc("PUT /api/v1/drop/uploads/{id}", a.dropUploadChunk)
	mux.HandleFunc("POST /api/v1/drop/uploads/{id}/complete", a.dropUploadComplete)
	mux.HandleFunc("DELETE /api/v1/drop/uploads/{id}", a.dropUploadAbort)
}

func (a *API) dropOwnerRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/files/requests", a.listDrops)
	mux.HandleFunc("POST /api/v1/files/requests", a.createDrop)
	mux.HandleFunc("DELETE /api/v1/files/requests/{id}", a.revokeDrop)
}

// dropToken returns the request's token, or answers 429 when the address
// failed too many lookups.
func (a *API) dropToken(w http.ResponseWriter, r *http.Request) (string, bool) {
	if a.dropFails.blocked(remoteIP(r)) {
		w.Header().Set("Retry-After", strconv.Itoa(int(dropFailWindow.Seconds())))
		apierr.Write(w, r, http.StatusTooManyRequests, apierr.DropThrottled, "too many invalid links, try again later")
		return "", false
	}
	return r.Header.Get(dropTokenHeader), true
}

// dropError answers for the public side, revealing nothing about the folder:
// only quota, size, offset and link errors are told apart.
func (a *API) dropError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, drops.ErrNotFound):
		a.dropFails.fail(remoteIP(r))
		apierr.Write(w, r, http.StatusNotFound, apierr.DropNotFound, "this link does not exist or is no longer valid")
	case errors.Is(err, drops.ErrUpload), errors.Is(err, files.ErrUploadNotFound):
		apierr.Write(w, r, http.StatusNotFound, apierr.UploadNotFound, "upload not found")
	case errors.Is(err, drops.ErrLimit):
		apierr.Write(w, r, http.StatusRequestEntityTooLarge, apierr.DropLimit, err.Error())
	case errors.Is(err, files.ErrAccessDenied), errors.Is(err, files.ErrNotFound), errors.Is(err, files.ErrNotDirectory):
		// The owner lost access or the folder is gone: the link no longer works.
		apierr.Write(w, r, http.StatusNotFound, apierr.DropNotFound, "this link does not exist or is no longer valid")
	default:
		if x, ok := fileErrCode(err); ok {
			switch x.code {
			case apierr.QuotaDiskFull, apierr.QuotaAreaExceeded, apierr.QuotaUserExceeded, apierr.UploadBusy,
				apierr.UploadIncomplete, apierr.UploadSizeExceeded, apierr.BadRequest, apierr.InvalidPath,
				apierr.PathTraversal, apierr.StorageAreaUnavailable:
				apierr.Write(w, r, x.status, x.code, x.err.Error())
				return
			}
		}
		var oe *files.OffsetError
		var mbe *http.MaxBytesError
		if errors.As(err, &oe) || errors.As(err, &mbe) {
			fileError(w, r, err)
			return
		}
		if r.Context().Err() != nil {
			return
		}
		a.Log.Warn("file request upload failed", "err", err)
		apierr.Write(w, r, http.StatusInternalServerError, apierr.Internal, "internal error")
	}
}

// dropUpload is the public view of an upload: no area, folder or final name.
type dropUpload struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	Received  int64  `json:"received"`
	ChunkSize int64  `json:"chunkSize"`
}

func writeDropUpload(w http.ResponseWriter, status int, u *files.Upload) {
	w.Header().Set("Upload-Offset", strconv.FormatInt(u.Received, 10))
	writeJSON(w, status, dropUpload{ID: u.ID, Name: u.Name, Size: u.Size, Received: u.Received, ChunkSize: u.ChunkSize})
}

func (a *API) dropInfo(w http.ResponseWriter, r *http.Request) {
	tok, ok := a.dropToken(w, r)
	if !ok {
		return
	}
	info, err := a.Drops.Info(r.Context(), tok)
	if err != nil {
		a.dropError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, info)
}

type dropUploadReq struct {
	Name     string `json:"name"`
	Size     *int64 `json:"size"`
	Modified string `json:"modified"`
}

func (a *API) dropUploadCreate(w http.ResponseWriter, r *http.Request) {
	tok, ok := a.dropToken(w, r)
	if !ok {
		return
	}
	var req dropUploadReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Size == nil {
		apierr.Write(w, r, http.StatusBadRequest, apierr.BadRequest, "size is required")
		return
	}
	u, err := a.Drops.StartUpload(r.Context(), tok, req.Name, *req.Size, req.Modified)
	if err != nil {
		a.dropError(w, r, err)
		return
	}
	writeDropUpload(w, http.StatusCreated, u)
}

func (a *API) dropUploadGet(w http.ResponseWriter, r *http.Request) {
	tok, ok := a.dropToken(w, r)
	if !ok {
		return
	}
	u, err := a.Drops.UploadState(r.Context(), tok, r.PathValue("id"))
	if err != nil {
		a.dropError(w, r, err)
		return
	}
	writeDropUpload(w, http.StatusOK, u)
}

func (a *API) dropUploadChunk(w http.ResponseWriter, r *http.Request) {
	tok, ok := a.dropToken(w, r)
	if !ok {
		return
	}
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
	u, err := a.Drops.PutChunk(r.Context(), tok, r.PathValue("id"), offset, r.ContentLength, r.Body)
	if err != nil {
		a.dropError(w, r, err)
		return
	}
	writeDropUpload(w, http.StatusOK, u)
}

func (a *API) dropUploadComplete(w http.ResponseWriter, r *http.Request) {
	tok, ok := a.dropToken(w, r)
	if !ok {
		return
	}
	if err := a.Drops.Complete(r.Context(), tok, r.PathValue("id")); err != nil {
		a.dropError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) dropUploadAbort(w http.ResponseWriter, r *http.Request) {
	tok, ok := a.dropToken(w, r)
	if !ok {
		return
	}
	if err := a.Drops.Abort(r.Context(), tok, r.PathValue("id")); err != nil {
		a.dropError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Owner side.

func (a *API) listDrops(w http.ResponseWriter, r *http.Request) {
	items, err := a.Drops.List(r.Context(), actor(r))
	if err != nil {
		fileError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (a *API) createDrop(w http.ResponseWriter, r *http.Request) {
	var req drops.New
	if !decodeJSON(w, r, &req) {
		return
	}
	d, tok, err := a.Drops.Create(r.Context(), actor(r), req)
	if errors.Is(err, drops.ErrInvalid) {
		apierr.Write(w, r, http.StatusBadRequest, apierr.BadRequest, err.Error())
		return
	}
	if err != nil {
		fileError(w, r, err)
		return
	}
	// The token is shown once: only its hash is kept.
	writeJSON(w, http.StatusCreated, map[string]any{"request": d, "token": tok})
}

func (a *API) revokeDrop(w http.ResponseWriter, r *http.Request) {
	err := a.Drops.Revoke(r.Context(), actor(r), r.PathValue("id"))
	if errors.Is(err, drops.ErrNotFound) {
		apierr.Write(w, r, http.StatusNotFound, apierr.DropNotFound, err.Error())
		return
	}
	if err != nil {
		fileError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
