package httpapi

import (
	"errors"
	"net/http"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/apierr"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/auth"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/backup"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/storage"
)

// Server backups (ADR-0034), administrators only.
func (a *API) backupRoutes(admin *http.ServeMux) {
	admin.HandleFunc("GET /api/v1/admin/backups", a.listBackups)
	admin.HandleFunc("POST /api/v1/admin/backups", a.createBackup)
	admin.HandleFunc("POST /api/v1/admin/backups/check", a.checkBackupDest)
	admin.HandleFunc("GET /api/v1/admin/backups/{id}", a.getBackup)
	admin.HandleFunc("PATCH /api/v1/admin/backups/{id}", a.updateBackup)
	admin.HandleFunc("DELETE /api/v1/admin/backups/{id}", a.deleteBackup)
	admin.HandleFunc("GET /api/v1/admin/backups/{id}/runs", a.backupRuns)
	admin.HandleFunc("POST /api/v1/admin/backups/{id}/run", a.runBackup)
	admin.HandleFunc("POST /api/v1/admin/backups/{id}/verify", a.verifyBackup)
	admin.HandleFunc("GET /api/v1/admin/backups/{id}/snapshots", a.backupSnapshots)
	admin.HandleFunc("GET /api/v1/admin/backups/{id}/snapshots/{name}/browse", a.browseSnapshot)
	admin.HandleFunc("POST /api/v1/admin/backups/{id}/snapshots/{name}/restore", a.restoreFromSnapshot)
}

func backupError(w http.ResponseWriter, r *http.Request, err error) {
	type m struct {
		err    error
		status int
		code   apierr.Code
	}
	for _, x := range []m{
		{backup.ErrPlanNotFound, http.StatusNotFound, apierr.BackupNotFound},
		{backup.ErrBusy, http.StatusConflict, apierr.BackupBusy},
		{backup.ErrNotWritable, http.StatusUnprocessableEntity, apierr.BackupDestNotWritable},
		{backup.ErrDest, http.StatusUnprocessableEntity, apierr.BackupInvalidDest},
		{backup.ErrNeedPassword, http.StatusUnprocessableEntity, apierr.BackupNeedPassword},
		{backup.ErrNoSnapshot, http.StatusNotFound, apierr.BackupSnapshotNotFound},
		{backup.ErrIncompatible, http.StatusConflict, apierr.BackupSnapshotNotFound},
		{backup.ErrInvalid, http.StatusBadRequest, apierr.BadRequest},
		{storage.ErrInvalidPath, http.StatusBadRequest, apierr.BadRequest},
		{auth.ErrPasswordTooShort, http.StatusBadRequest, apierr.AuthPasswordTooShort},
		{auth.ErrPasswordTooLong, http.StatusBadRequest, apierr.AuthPasswordTooLong},
		{auth.ErrPasswordWeak, http.StatusBadRequest, apierr.AuthPasswordWeak},
	} {
		if errors.Is(err, x.err) {
			apierr.Write(w, r, x.status, x.code, err.Error())
			return
		}
	}
	apierr.Write(w, r, http.StatusInternalServerError, apierr.Internal, "internal error")
}

func (a *API) listBackups(w http.ResponseWriter, r *http.Request) {
	plans, err := a.Backups.List(r.Context())
	if err != nil {
		backupError(w, r, err)
		return
	}
	active, last := a.Backups.Active()
	writeJSON(w, http.StatusOK, map[string]any{"items": plans, "active": active, "lastRestore": last})
}

func (a *API) createBackup(w http.ResponseWriter, r *http.Request) {
	var in backup.PlanInput
	if !decodeJSON(w, r, &in) {
		return
	}
	p, err := a.Backups.Create(r.Context(), principal(r).User.ID, in)
	if err != nil {
		backupError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, p)
}

func (a *API) checkBackupDest(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Dest  string   `json:"dest"`
		Areas []string `json:"areas"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	same, free, err := a.Backups.CheckDestination(r.Context(), in.Dest, in.Areas)
	if err != nil {
		backupError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sameDisk": same, "freeBytes": free})
}

func (a *API) getBackup(w http.ResponseWriter, r *http.Request) {
	p, err := a.Backups.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		backupError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (a *API) updateBackup(w http.ResponseWriter, r *http.Request) {
	var in backup.PlanInput
	if !decodeJSON(w, r, &in) {
		return
	}
	p, err := a.Backups.Update(r.Context(), principal(r).User.ID, r.PathValue("id"), in)
	if err != nil {
		backupError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (a *API) deleteBackup(w http.ResponseWriter, r *http.Request) {
	if err := a.Backups.Delete(r.Context(), principal(r).User.ID, r.PathValue("id")); err != nil {
		backupError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) backupRuns(w http.ResponseWriter, r *http.Request) {
	if _, err := a.Backups.Get(r.Context(), r.PathValue("id")); err != nil {
		backupError(w, r, err)
		return
	}
	runs, err := a.Backups.Runs(r.Context(), r.PathValue("id"), 50)
	if err != nil {
		backupError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": runs})
}

func (a *API) runBackup(w http.ResponseWriter, r *http.Request) {
	if err := a.Backups.RunNow(r.Context(), principal(r).User.ID, r.PathValue("id")); err != nil {
		backupError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (a *API) verifyBackup(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Snapshot string `json:"snapshot"`
	}
	if r.ContentLength > 0 && !decodeJSON(w, r, &in) {
		return
	}
	if err := a.Backups.VerifyNow(r.Context(), principal(r).User.ID, r.PathValue("id"), in.Snapshot); err != nil {
		backupError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (a *API) backupSnapshots(w http.ResponseWriter, r *http.Request) {
	list, err := a.Backups.Snapshots(r.Context(), r.PathValue("id"))
	if err != nil {
		backupError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

func (a *API) browseSnapshot(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	list, err := a.Backups.Browse(r.Context(), r.PathValue("id"), r.PathValue("name"), q.Get("areaId"), q.Get("path"))
	if err != nil {
		backupError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

func (a *API) restoreFromSnapshot(w http.ResponseWriter, r *http.Request) {
	var in struct {
		AreaID       string `json:"areaId"`
		Path         string `json:"path"`
		TargetAreaID string `json:"targetAreaId"`
		TargetPath   string `json:"targetPath"`
		Name         string `json:"name"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	if _, err := a.Storage.Get(r.Context(), in.TargetAreaID); err != nil {
		storageError(w, r, err)
		return
	}
	err := a.Backups.RestoreFiles(r.Context(), actor(r), r.PathValue("id"), r.PathValue("name"), in.AreaID, in.Path, in.TargetAreaID, in.TargetPath, in.Name)
	if err != nil {
		backupError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}
