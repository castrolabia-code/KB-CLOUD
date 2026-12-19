package httpapi

import (
	"errors"
	"net/http"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/apierr"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/audit"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/fbimport"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/storage"
)

// Bringing folders over from FileBrowser Quantum (ADR-0035), administrators only.
// Detection only reads FileBrowser's config.yaml; nothing of FileBrowser is changed.
func (a *API) importRoutes(admin *http.ServeMux) {
	admin.HandleFunc("GET /api/v1/admin/import/filebrowser", a.detectFileBrowser)
	admin.HandleFunc("POST /api/v1/admin/import/filebrowser/copy", a.copyFromFileBrowser)
}

func importError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, fbimport.ErrNotFound):
		apierr.Write(w, r, http.StatusNotFound, apierr.ImportNotFound, err.Error())
	case errors.Is(err, fbimport.ErrSource):
		apierr.Write(w, r, http.StatusUnprocessableEntity, apierr.ImportInvalidSource, err.Error())
	case errors.Is(err, fbimport.ErrBusy):
		apierr.Write(w, r, http.StatusConflict, apierr.ImportBusy, err.Error())
	case errors.Is(err, storage.ErrInvalidPath):
		apierr.Write(w, r, http.StatusBadRequest, apierr.BadRequest, err.Error())
	default:
		apierr.Write(w, r, http.StatusInternalServerError, apierr.Internal, "internal error")
	}
}

func (a *API) fbReport(r *http.Request, dir string) (*fbimport.Report, error) {
	if dir == "" {
		dir = fbimport.DefaultDir()
	}
	areas, err := a.Storage.List(r.Context())
	if err != nil {
		return nil, err
	}
	return fbimport.Detect(dir, areas, a.Cfg.Port)
}

func (a *API) detectFileBrowser(w http.ResponseWriter, r *http.Request) {
	active, last := a.Import.Status()
	out := map[string]any{"defaultDir": fbimport.DefaultDir(), "report": nil, "active": active, "last": last}
	rep, err := a.fbReport(r, r.URL.Query().Get("dir"))
	if err != nil && !errors.Is(err, fbimport.ErrNotFound) {
		importError(w, r, err)
		return
	}
	if err != nil {
		msg := err.Error()
		out["problem"] = msg
	} else {
		out["report"] = rep
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *API) copyFromFileBrowser(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Dir          string `json:"dir"`
		Source       int    `json:"source"`
		TargetAreaID string `json:"targetAreaId"`
		TargetPath   string `json:"targetPath"`
		Name         string `json:"name"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	// The source is always re-read from FileBrowser's own configuration: the
	// client cannot name an arbitrary server folder.
	rep, err := a.fbReport(r, in.Dir)
	if err != nil {
		importError(w, r, err)
		return
	}
	if in.Source < 0 || in.Source >= len(rep.Sources) || !rep.Sources[in.Source].Exists {
		importError(w, r, fbimport.ErrSource)
		return
	}
	target, err := a.Storage.Get(r.Context(), in.TargetAreaID)
	if err != nil {
		storageError(w, r, err)
		return
	}
	src := rep.Sources[in.Source].Path
	if err := a.Import.Copy(r.Context(), actor(r), src, *target, in.TargetPath, in.Name); err != nil {
		importError(w, r, err)
		return
	}
	_ = audit.Record(r.Context(), a.DB, audit.Entry{Actor: principal(r).User.ID, Action: "import.filebrowser_started", Target: target.ID, Success: true,
		Details: map[string]any{"source": src, "name": in.Name}})
	w.WriteHeader(http.StatusAccepted)
}
