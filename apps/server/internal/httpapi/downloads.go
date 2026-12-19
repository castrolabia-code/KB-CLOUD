package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/apierr"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/downloads"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/files"
)

// Download centre (ADR-0032).

func (a *API) downloadRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/files/downloads", a.listDownloads)
	mux.HandleFunc("POST /api/v1/files/downloads", a.createDownload)
	mux.HandleFunc("DELETE /api/v1/files/downloads", a.clearDownloads)
	mux.HandleFunc("GET /api/v1/files/downloads/{id}", a.getDownload)
	mux.HandleFunc("PATCH /api/v1/files/downloads/{id}", a.updateDownload)
	mux.HandleFunc("DELETE /api/v1/files/downloads/{id}", a.removeDownload)
	mux.HandleFunc("POST /api/v1/files/downloads/{id}/pause", a.downloadAction((*downloads.Service).Pause))
	mux.HandleFunc("POST /api/v1/files/downloads/{id}/resume", a.downloadAction((*downloads.Service).Resume))
	mux.HandleFunc("POST /api/v1/files/downloads/{id}/cancel", a.downloadAction((*downloads.Service).Cancel))
}

func downloadError(w http.ResponseWriter, r *http.Request, err error) {
	var be *downloads.BlockedError
	switch {
	case errors.As(err, &be):
		apierr.Write(w, r, http.StatusUnprocessableEntity, apierr.DownloadBlocked, "destination not allowed (internal network or reserved address)")
	case errors.Is(err, downloads.ErrInvalidURL):
		apierr.Write(w, r, http.StatusBadRequest, apierr.DownloadInvalidURL, err.Error())
	case errors.Is(err, downloads.ErrNotFound):
		apierr.Write(w, r, http.StatusNotFound, apierr.DownloadNotFound, err.Error())
	case errors.Is(err, downloads.ErrQueueFull):
		apierr.Write(w, r, http.StatusTooManyRequests, apierr.DownloadQueueFull, err.Error())
	case errors.Is(err, downloads.ErrState):
		apierr.Write(w, r, http.StatusConflict, apierr.DownloadState, err.Error())
	case errors.Is(err, downloads.ErrInvalid):
		apierr.Write(w, r, http.StatusBadRequest, apierr.BadRequest, err.Error())
	default:
		fileError(w, r, err)
	}
}

func (a *API) listDownloads(w http.ResponseWriter, r *http.Request) {
	items, err := a.Downloads.List(r.Context(), actor(r))
	if err != nil {
		downloadError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "maxActive": downloads.MaxActive, "maxAttempts": downloads.MaxAttempts,
		"allowPrivateNetworks": a.Downloads.AllowPrivate})
}

func (a *API) createDownload(w http.ResponseWriter, r *http.Request) {
	var req downloads.New
	if !decodeJSON(w, r, &req) {
		return
	}
	d, err := a.Downloads.Create(r.Context(), actor(r), req)
	if err != nil {
		downloadError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, d)
}

func (a *API) getDownload(w http.ResponseWriter, r *http.Request) {
	d, err := a.Downloads.Get(r.Context(), actor(r), r.PathValue("id"))
	if err != nil {
		downloadError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (a *API) updateDownload(w http.ResponseWriter, r *http.Request) {
	var req downloads.Change
	if !decodeJSON(w, r, &req) {
		return
	}
	d, err := a.Downloads.Update(r.Context(), actor(r), r.PathValue("id"), req)
	if err != nil {
		downloadError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (a *API) downloadAction(f func(*downloads.Service, ctxT, actorT, string) (*downloads.Download, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		d, err := f(a.Downloads, r.Context(), actor(r), r.PathValue("id"))
		if err != nil {
			downloadError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, d)
	}
}

func (a *API) removeDownload(w http.ResponseWriter, r *http.Request) {
	if err := a.Downloads.Remove(r.Context(), actor(r), r.PathValue("id")); err != nil {
		downloadError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) clearDownloads(w http.ResponseWriter, r *http.Request) {
	n, err := a.Downloads.ClearFinished(r.Context(), actor(r))
	if err != nil {
		downloadError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"removed": n})
}

type (
	ctxT   = context.Context
	actorT = files.Actor
)
