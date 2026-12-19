package httpapi

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/apierr"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/audit"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/config"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/files"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/protect"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/storage"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/thumbs"
)

// fileRoutes mounts the explorer API (ADR-0014) for any signed-in user;
// access is decided per path by the files service.
func (a *API) fileRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/files/roots", a.fileRoots)
	mux.HandleFunc("GET /api/v1/files/list", a.fileList)
	mux.HandleFunc("GET /api/v1/files/stat", a.fileStat)
	mux.HandleFunc("GET /api/v1/files/download", a.fileDownload)
	mux.HandleFunc("GET /api/v1/files/view", a.fileView)
	mux.HandleFunc("GET /api/v1/files/thumbnail", a.fileThumbnail)
	mux.HandleFunc("GET /api/v1/files/media", a.fileMedia)
	mux.HandleFunc("GET /api/v1/files/search", a.fileSearch)
	mux.HandleFunc("POST /api/v1/files/zip", a.zipCreate)
	mux.HandleFunc("GET /api/v1/files/versions", a.listVersions)
	mux.HandleFunc("GET /api/v1/files/versions/{id}/download", a.downloadVersion)
	mux.HandleFunc("POST /api/v1/files/versions/{id}/restore", a.restoreVersion)
	mux.HandleFunc("DELETE /api/v1/files/versions/{id}", a.deleteVersion)
	mux.HandleFunc("POST /api/v1/files/unzip", a.zipExtract)
	mux.HandleFunc("GET /api/v1/files/archive-job", a.archiveStatus)
	mux.HandleFunc("DELETE /api/v1/files/archive-job", a.archiveCancel)
	mux.HandleFunc("POST /api/v1/files/duplicates", a.dupStart)
	mux.HandleFunc("GET /api/v1/files/duplicates", a.dupStatus)
	mux.HandleFunc("DELETE /api/v1/files/duplicates", a.dupCancel)
	mux.HandleFunc("POST /api/v1/files/mkdir", a.fileMkdir)
	mux.HandleFunc("POST /api/v1/files/rename", a.fileRename)
	mux.HandleFunc("POST /api/v1/files/copy", a.fileCopy)
	mux.HandleFunc("POST /api/v1/files/move", a.fileMove)
	mux.HandleFunc("POST /api/v1/files/trash", a.fileTrash)
	mux.HandleFunc("GET /api/v1/files/trash", a.trashList)
	mux.HandleFunc("POST /api/v1/files/trash/{id}/restore", a.trashRestore)
	mux.HandleFunc("DELETE /api/v1/files/trash/{id}", a.trashPurge)
	mux.HandleFunc("DELETE /api/v1/files/trash", a.trashEmpty)
	mux.HandleFunc("GET /api/v1/files/usage", a.myUsage)
	mux.HandleFunc("POST /api/v1/files/uploads", a.uploadCreate)
	mux.HandleFunc("GET /api/v1/files/uploads", a.uploadList)
	mux.HandleFunc("GET /api/v1/files/uploads/{id}", a.uploadGet)
	mux.HandleFunc("PUT /api/v1/files/uploads/{id}", a.uploadChunk)
	mux.HandleFunc("POST /api/v1/files/uploads/{id}/complete", a.uploadComplete)
	mux.HandleFunc("DELETE /api/v1/files/uploads/{id}", a.uploadAbort)
}

func (a *API) myUsage(w http.ResponseWriter, r *http.Request) {
	u, err := a.Files.MyUsage(r.Context(), principal(r).User.ID)
	if err != nil {
		fileError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, u)
}

func (a *API) storageUsage(w http.ResponseWriter, r *http.Request) {
	us, err := a.Files.Usage(r.Context())
	if err != nil {
		fileError(w, r, err)
		return
	}
	users, err := a.Files.UsersUsage(r.Context())
	if err != nil {
		fileError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": us, "users": users})
}

// scanUsage starts a measurement of one area in the background (it can take
// minutes on a large disk) and returns at once.
func (a *API) scanUsage(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, err := a.Storage.Get(r.Context(), id); err != nil {
		storageError(w, r, err)
		return
	}
	if a.Files.IsScanning(id) {
		fileError(w, r, files.ErrScanRunning)
		return
	}
	run := a.Go
	if run == nil {
		run = func(f func(context.Context)) { go f(context.Background()) }
	}
	run(func(parent context.Context) {
		ctx, cancel := context.WithTimeout(parent, 6*time.Hour)
		defer cancel()
		if err := a.Files.ScanArea(ctx, id); err != nil && !errors.Is(err, files.ErrScanRunning) && ctx.Err() == nil {
			a.Log.Warn("usage scan failed", "area", id, "err", err)
		}
	})
	writeJSON(w, http.StatusAccepted, map[string]any{"started": true})
}

func (a *API) setAreaQuota(w http.ResponseWriter, r *http.Request) {
	var req struct {
		QuotaBytes optionalInt64 `json:"quotaBytes"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if !req.QuotaBytes.Set {
		apierr.Write(w, r, http.StatusBadRequest, apierr.BadRequest, "quotaBytes is required (number or null)")
		return
	}
	area, err := a.Storage.SetQuota(r.Context(), principal(r).User.ID, r.PathValue("id"), req.QuotaBytes.Value)
	if err != nil {
		storageError(w, r, err)
		return
	}
	a.publishStorage()
	writeJSON(w, http.StatusOK, area)
}

func actor(r *http.Request) files.Actor {
	return actorFor(principal(r))
}

type fileErrMap struct {
	err    error
	status int
	code   apierr.Code
}

// fileErrors maps service errors to HTTP status and stable codes.
var fileErrors = []fileErrMap{
	{protect.ErrPaused, http.StatusLocked, apierr.ProtectPaused},
	{files.ErrNotFound, http.StatusNotFound, apierr.FileNotFound},
	{files.ErrExists, http.StatusConflict, apierr.FileExists},
	{files.ErrNotDirectory, http.StatusUnprocessableEntity, apierr.FileNotDirectory},
	{files.ErrIsDirectory, http.StatusUnprocessableEntity, apierr.FileIsDirectory},
	{files.ErrInvalidMove, http.StatusUnprocessableEntity, apierr.FileInvalidMove},
	{files.ErrAccessDenied, http.StatusForbidden, apierr.FileAccessDenied},
	{files.ErrTooDeep, http.StatusUnprocessableEntity, apierr.FileTooDeep},
	{files.ErrInvalidGrant, http.StatusBadRequest, apierr.FileInvalidGrant},
	{files.ErrTrashNotFound, http.StatusNotFound, apierr.TrashNotFound},
	{files.ErrDiskFull, http.StatusInsufficientStorage, apierr.QuotaDiskFull},
	{files.ErrAreaQuota, http.StatusInsufficientStorage, apierr.QuotaAreaExceeded},
	{files.ErrUserQuota, http.StatusInsufficientStorage, apierr.QuotaUserExceeded},
	{files.ErrScanRunning, http.StatusConflict, apierr.Conflict},
	{files.ErrUploadNotFound, http.StatusNotFound, apierr.UploadNotFound},
	{files.ErrUploadBusy, http.StatusConflict, apierr.UploadBusy},
	{files.ErrUploadIncomplete, http.StatusConflict, apierr.UploadIncomplete},
	{files.ErrHashMismatch, http.StatusUnprocessableEntity, apierr.UploadHashMismatch},
	{files.ErrSizeExceeded, http.StatusRequestEntityTooLarge, apierr.UploadSizeExceeded},
	{files.ErrUploadInvalid, http.StatusBadRequest, apierr.BadRequest},
	{storage.ErrAreaUnavailable, http.StatusServiceUnavailable, apierr.StorageAreaUnavailable},
	{storage.ErrPathTraversal, http.StatusBadRequest, apierr.PathTraversal},
	{storage.ErrInvalidPath, http.StatusBadRequest, apierr.InvalidPath},
	{files.ErrArchiveInvalid, http.StatusUnprocessableEntity, apierr.ArchiveInvalid},
	{files.ErrArchiveUnsafe, http.StatusUnprocessableEntity, apierr.ArchiveUnsafe},
	{files.ErrArchiveLarge, http.StatusUnprocessableEntity, apierr.ArchiveTooLarge},
	{storage.ErrLinkNotAllowed, http.StatusUnprocessableEntity, apierr.LinkNotAllowed},
	{files.ErrVersionNotFound, http.StatusNotFound, apierr.VersionNotFound},
	{files.ErrInvalidPolicy, http.StatusBadRequest, apierr.BadRequest},
}

// fileErrCode returns the status and code for a known service error.
func fileErrCode(err error) (fileErrMap, bool) {
	for _, x := range fileErrors {
		if errors.Is(err, x.err) {
			return x, true
		}
	}
	return fileErrMap{}, false
}

func fileError(w http.ResponseWriter, r *http.Request, err error) {
	if x, ok := fileErrCode(err); ok {
		apierr.Write(w, r, x.status, x.code, x.err.Error())
		return
	}
	var oe *files.OffsetError
	if errors.As(err, &oe) {
		w.Header().Set("Upload-Offset", strconv.FormatInt(oe.Expected, 10))
		apierr.Write(w, r, http.StatusConflict, apierr.UploadOffsetMismatch, oe.Error())
		return
	}
	if errors.Is(err, io.ErrUnexpectedEOF) {
		apierr.Write(w, r, http.StatusBadRequest, apierr.BadRequest, "body shorter than Content-Length")
		return
	}
	var mbe *http.MaxBytesError
	if errors.As(err, &mbe) {
		apierr.Write(w, r, http.StatusRequestEntityTooLarge, apierr.PayloadTooLarge, "request body too large")
		return
	}
	if errors.Is(err, r.Context().Err()) && r.Context().Err() != nil {
		return // client went away
	}
	storageError(w, r, err)
}

func policy(w http.ResponseWriter, r *http.Request, s string) (files.Policy, bool) {
	p, ok := files.ParsePolicy(s)
	if !ok {
		apierr.Write(w, r, http.StatusBadRequest, apierr.BadRequest, `onConflict must be "fail" or "rename"`)
	}
	return p, ok
}

func (a *API) fileRoots(w http.ResponseWriter, r *http.Request) {
	roots, err := a.Files.Roots(r.Context(), actor(r))
	if err != nil {
		fileError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": roots})
}

func (a *API) fileList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	offset, _ := strconv.Atoi(q.Get("offset"))
	limit, _ := strconv.Atoi(q.Get("limit"))
	l, err := a.Files.List(r.Context(), actor(r), q.Get("area"), q.Get("path"), offset, limit)
	if err != nil {
		fileError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, l)
}

func (a *API) fileStat(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	e, err := a.Files.Stat(r.Context(), actor(r), q.Get("area"), q.Get("path"))
	if err != nil {
		fileError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, e)
}

// fileDownload streams a file with range support. It is always served as an
// attachment with a neutral type, so the browser never renders user content
// in the panel's origin.
func (a *API) fileDownload(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f, fi, err := a.Files.Open(r.Context(), actor(r), q.Get("area"), q.Get("path"))
	if err != nil {
		fileError(w, r, err)
		return
	}
	defer f.Close()
	serveDownload(w, r, f, fi)
}

// serveDownload sends an opened file as an attachment, resumable with Range.
func serveDownload(w http.ResponseWriter, r *http.Request, f *os.File, fi fs.FileInfo) {
	serveDownloadAs(w, r, f, fi, fi.Name())
}

func serveDownloadAs(w http.ResponseWriter, r *http.Request, f *os.File, fi fs.FileInfo, name string) {
	h := w.Header()
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	h.Set("Cache-Control", "private, no-store")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	http.ServeContent(w, r, "", fi.ModTime(), f)
}

// viewTypes are the only types served inline (ADR-0025): documents the browser
// shows by itself and audio for the player. Text of any kind is plain text, so
// HTML or SVG are never rendered; anything else is downloaded instead.
var viewTypes = map[string]string{
	".pdf":  "application/pdf",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".png":  "image/png",
	".gif":  "image/gif",
	".webp": "image/webp",
	".txt":  "text/plain; charset=utf-8",
	".md":   "text/plain; charset=utf-8",
	".csv":  "text/plain; charset=utf-8",
	".log":  "text/plain; charset=utf-8",
	".json": "text/plain; charset=utf-8",
	".xml":  "text/plain; charset=utf-8",
	".ini":  "text/plain; charset=utf-8",
	".yaml": "text/plain; charset=utf-8",
	".yml":  "text/plain; charset=utf-8",
	".mp3":  "audio/mpeg",
	".m4a":  "audio/mp4",
	".aac":  "audio/aac",
	".ogg":  "audio/ogg",
	".oga":  "audio/ogg",
	".opus": "audio/ogg",
	".flac": "audio/flac",
	".wav":  "audio/wav",
}

// viewType is the inline content type for a file name, or "" when it is only downloadable.
func viewType(name string) string { return viewTypes[strings.ToLower(path.Ext(name))] }

// fileView serves a file inline for the panel's viewer and music player: same
// permission checks as a download, a fixed type from the allow-list (never
// sniffed), framable only by the panel itself, and sandboxed except for PDF,
// which the browser's own viewer cannot show inside a sandbox.
func (a *API) fileView(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f, fi, err := a.Files.Open(r.Context(), actor(r), q.Get("area"), q.Get("path"))
	if err != nil {
		fileError(w, r, err)
		return
	}
	defer f.Close()
	ct := viewType(fi.Name())
	if ct == "" {
		noPreview(w, r)
		return
	}
	h := w.Header()
	h.Set("Content-Type", ct)
	h.Set("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": fi.Name()}))
	h.Set("Cache-Control", "private, no-store")
	h.Set("X-Frame-Options", "SAMEORIGIN")
	if ct == "application/pdf" {
		h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'self'")
	} else {
		h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'self'; sandbox")
	}
	http.ServeContent(w, r, "", fi.ModTime(), f)
}

// fileThumbnail serves a JPEG thumbnail of a photo (256 or 1024 px), made on demand and cached.
func (a *API) fileThumbnail(w http.ResponseWriter, r *http.Request) {
	size, ok := thumbSize(w, r)
	if !ok {
		return
	}
	area, rel := r.URL.Query().Get("area"), r.URL.Query().Get("path")
	f, fi, err := a.Files.Open(r.Context(), actor(r), area, rel) // permission, link and folder checks
	if err != nil {
		fileError(w, r, err)
		return
	}
	defer f.Close()
	a.serveThumb(w, r, area+"\x00"+rel, f, fi, size)
}

// thumbSize reads the size parameter (256 by default, or 1024).
func thumbSize(w http.ResponseWriter, r *http.Request) (int, bool) {
	s := r.URL.Query().Get("size")
	if s == "" {
		return 256, true
	}
	n, err := strconv.Atoi(s)
	if err != nil || !thumbs.Sizes[n] {
		apierr.Write(w, r, http.StatusBadRequest, apierr.BadRequest, "size must be 256 or 1024")
		return 0, false
	}
	return n, true
}

// serveThumb answers with the cached (or freshly made) thumbnail of an opened
// file; key names the file in the cache, whoever reaches it (files or album).
func (a *API) serveThumb(w http.ResponseWriter, r *http.Request, key string, f *os.File, fi fs.FileInfo, size int) {
	if a.Thumbs == nil {
		noPreview(w, r)
		return
	}
	path, etag, err := a.Thumbs.Get(r.Context(), key, fi, size, func() (io.ReadCloser, error) { return io.NopCloser(f), nil })
	switch {
	case errors.Is(err, thumbs.ErrUnsupported):
		noPreview(w, r)
		return
	case err != nil:
		if r.Context().Err() == nil {
			a.Log.Warn("thumbnail failed", "err", err)
			apierr.Write(w, r, http.StatusInternalServerError, apierr.Internal, "thumbnail failed")
		}
		return
	}
	t, err := os.Open(path)
	if err != nil {
		apierr.Write(w, r, http.StatusInternalServerError, apierr.Internal, "thumbnail failed")
		return
	}
	defer t.Close()
	h := w.Header()
	h.Set("Content-Type", "image/jpeg")
	h.Set("ETag", etag)
	h.Set("Cache-Control", "private, max-age=604800")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	http.ServeContent(w, r, "", time.Time{}, t)
}

func noPreview(w http.ResponseWriter, r *http.Request) {
	apierr.Write(w, r, http.StatusUnsupportedMediaType, apierr.FileNoPreview, "no preview for this file")
}

// fileMedia lists photos and videos under a folder and its subfolders, newest first (gallery).
func (a *API) fileMedia(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	offset, _ := strconv.Atoi(q.Get("offset"))
	limit, _ := strconv.Atoi(q.Get("limit"))
	p, err := a.Files.Media(r.Context(), actor(r), q.Get("area"), q.Get("path"), offset, limit)
	if err != nil {
		if r.Context().Err() == nil {
			fileError(w, r, err)
		}
		return
	}
	writeJSON(w, http.StatusOK, p)
}

type mkdirReq struct {
	Area       string `json:"area"`
	Path       string `json:"path"`
	Name       string `json:"name"`
	OnConflict string `json:"onConflict"`
}

func (a *API) fileMkdir(w http.ResponseWriter, r *http.Request) {
	var req mkdirReq
	if !decodeJSON(w, r, &req) {
		return
	}
	p, ok := policy(w, r, req.OnConflict)
	if !ok {
		return
	}
	e, err := a.Files.Mkdir(r.Context(), actor(r), req.Area, req.Path, req.Name, p)
	if err != nil {
		fileError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, e)
}

type renameReq struct {
	Area       string `json:"area"`
	Path       string `json:"path"`
	NewName    string `json:"newName"`
	OnConflict string `json:"onConflict"`
}

func (a *API) fileRename(w http.ResponseWriter, r *http.Request) {
	var req renameReq
	if !decodeJSON(w, r, &req) {
		return
	}
	p, ok := policy(w, r, req.OnConflict)
	if !ok {
		return
	}
	e, err := a.Files.Rename(r.Context(), actor(r), req.Area, req.Path, req.NewName, p)
	if err != nil {
		fileError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, e)
}

type transferReq struct {
	Area       string `json:"area"`
	Path       string `json:"path"`
	ToArea     string `json:"toArea"`
	ToPath     string `json:"toPath"`
	OnConflict string `json:"onConflict"`
}

func (a *API) transfer(w http.ResponseWriter, r *http.Request, move bool) {
	var req transferReq
	if !decodeJSON(w, r, &req) {
		return
	}
	p, ok := policy(w, r, req.OnConflict)
	if !ok {
		return
	}
	if req.ToArea == "" {
		req.ToArea = req.Area
	}
	op := a.Files.Copy
	if move {
		op = a.Files.Move
	}
	res, err := op(r.Context(), actor(r), req.Area, req.Path, req.ToArea, req.ToPath, p)
	if err != nil {
		if res != nil {
			// Cross-area move: the copy succeeded but the source could not be
			// moved to the trash. Both exist; report it, nothing was lost.
			a.Log.Warn("move: source kept after copy", "err", err)
			writeJSON(w, http.StatusOK, map[string]any{"entry": res.Entry, "skippedLinks": res.SkippedLinks, "sourceKept": true})
			return
		}
		fileError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"entry": res.Entry, "skippedLinks": res.SkippedLinks, "sourceKept": false})
}

func (a *API) fileCopy(w http.ResponseWriter, r *http.Request) { a.transfer(w, r, false) }
func (a *API) fileMove(w http.ResponseWriter, r *http.Request) { a.transfer(w, r, true) }

type pathReq struct {
	Area string `json:"area"`
	Path string `json:"path"`
}

func (a *API) fileTrash(w http.ResponseWriter, r *http.Request) {
	var req pathReq
	if !decodeJSON(w, r, &req) {
		return
	}
	t, err := a.Files.Trash(r.Context(), actor(r), req.Area, req.Path)
	if err != nil {
		fileError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, t)
}

func (a *API) trashList(w http.ResponseWriter, r *http.Request) {
	items, err := a.Files.ListTrash(r.Context(), actor(r), r.URL.Query().Get("area"))
	if err != nil {
		fileError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "retentionDays": a.TrashRetentionDays()})
}

type restoreReq struct {
	OnConflict string `json:"onConflict"`
}

func (a *API) trashRestore(w http.ResponseWriter, r *http.Request) {
	var req restoreReq
	if r.ContentLength != 0 && !decodeJSON(w, r, &req) {
		return
	}
	p, ok := policy(w, r, req.OnConflict)
	if !ok {
		return
	}
	e, err := a.Files.Restore(r.Context(), actor(r), r.PathValue("id"), p)
	if err != nil {
		fileError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, e)
}

func (a *API) trashPurge(w http.ResponseWriter, r *http.Request) {
	if !principal(r).IsAdmin() {
		apierr.Write(w, r, http.StatusForbidden, apierr.Forbidden, "administrator role required")
		return
	}
	if err := a.Files.Purge(r.Context(), actor(r), r.PathValue("id")); err != nil {
		fileError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// trashEmpty permanently deletes the trash of one area, or of all (admin, on request).
func (a *API) trashEmpty(w http.ResponseWriter, r *http.Request) {
	if !principal(r).IsAdmin() {
		apierr.Write(w, r, http.StatusForbidden, apierr.Forbidden, "administrator role required")
		return
	}
	n, freed, err := a.Files.EmptyTrash(r.Context(), actor(r), r.URL.Query().Get("area"))
	if err != nil && n == 0 {
		fileError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"purged": n, "freedBytes": freed})
}

// TrashRetentionDays is the current trash policy (0 = never delete automatically).
func (a *API) TrashRetentionDays() int { return int(a.trashDays.Load()) }

func (a *API) getTrashPolicy(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]int{"retentionDays": a.TrashRetentionDays()})
}

func (a *API) setTrashPolicy(w http.ResponseWriter, r *http.Request) {
	var req struct {
		RetentionDays *int `json:"retentionDays"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.RetentionDays == nil || *req.RetentionDays < 0 || *req.RetentionDays > config.MaxTrashRetentionDays {
		apierr.Write(w, r, http.StatusBadRequest, apierr.BadRequest, "retentionDays must be 0-3650")
		return
	}
	d := *req.RetentionDays
	// The configuration is saved under the same lock as the other settings, so no change is lost.
	a.remote.mu.Lock()
	next := *a.Cfg
	next.Trash.RetentionDays = d
	err := config.Save(a.Cfg.DataDir(), &next)
	if err == nil {
		a.Cfg.Trash.RetentionDays = d
	}
	a.remote.mu.Unlock()
	if err != nil {
		apierr.Write(w, r, http.StatusInternalServerError, apierr.Internal, "could not save the configuration")
		return
	}
	a.trashDays.Store(int64(d))
	_ = audit.Record(r.Context(), a.DB, audit.Entry{Actor: principal(r).User.ID, Action: "trash.policy_set", Target: strconv.Itoa(d), Success: true, RemoteIP: remoteIP(r)})
	writeJSON(w, http.StatusOK, map[string]int{"retentionDays": d})
}

func (a *API) listGrants(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	gs, err := a.Files.ListGrants(r.Context(), q.Get("area"), q.Get("user"))
	if err != nil {
		fileError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": gs})
}

type grantReq struct {
	AreaID string `json:"areaId"`
	UserID string `json:"userId"`
	Path   string `json:"path"`
	Access string `json:"access"`
}

func (a *API) setGrant(w http.ResponseWriter, r *http.Request) {
	var req grantReq
	if !decodeJSON(w, r, &req) {
		return
	}
	g, err := a.Files.SetGrant(r.Context(), actor(r), req.AreaID, req.UserID, req.Path, req.Access)
	if err != nil {
		fileError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, g)
}

func (a *API) deleteGrant(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if err := a.Files.DeleteGrant(r.Context(), actor(r), q.Get("area"), q.Get("user"), q.Get("path")); err != nil {
		fileError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
