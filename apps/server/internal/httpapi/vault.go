package httpapi

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"time"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/apierr"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/files"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/vault"
)

// Encrypted vault (ADR-0033). An open vault is bound to the login session.

func (a *API) vaultRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/vault", a.vaultStatus)
	mux.HandleFunc("POST /api/v1/vault", a.vaultCreate)
	mux.HandleFunc("POST /api/v1/vault/open", a.vaultOpen)
	mux.HandleFunc("POST /api/v1/vault/close", a.vaultClose)
	mux.HandleFunc("POST /api/v1/vault/passphrase", a.vaultPassphrase)
	mux.HandleFunc("POST /api/v1/vault/recover", a.vaultRecover)
	mux.HandleFunc("GET /api/v1/vault/files", a.vaultList)
	mux.HandleFunc("POST /api/v1/vault/files", a.vaultUpload)
	mux.HandleFunc("PUT /api/v1/vault/files/{id}/content", a.vaultChunk)
	mux.HandleFunc("POST /api/v1/vault/files/{id}/complete", a.vaultComplete)
	mux.HandleFunc("GET /api/v1/vault/files/{id}/content", a.vaultDownload)
	mux.HandleFunc("PATCH /api/v1/vault/files/{id}", a.vaultRename)
	mux.HandleFunc("DELETE /api/v1/vault/files/{id}", a.vaultDelete)
}

func session(r *http.Request) string { return principal(r).SessionID }

func (a *API) vaultError(w http.ResponseWriter, r *http.Request, err error) {
	w.Header().Set("Cache-Control", "no-store")
	var te *vault.ThrottledError
	if errors.As(err, &te) {
		w.Header().Set("Retry-After", strconv.Itoa(max(1, int(time.Until(te.Until).Seconds()))))
		apierr.Write(w, r, http.StatusTooManyRequests, apierr.VaultPaused, err.Error())
		return
	}
	for _, x := range []struct {
		err    error
		status int
		code   apierr.Code
	}{
		{vault.ErrNoVault, http.StatusNotFound, apierr.VaultNone},
		{vault.ErrExists, http.StatusConflict, apierr.VaultExists},
		{vault.ErrLocked, http.StatusForbidden, apierr.VaultLocked},
		{vault.ErrWrongSecret, http.StatusForbidden, apierr.VaultWrongSecret},
		{vault.ErrSameAsLogin, http.StatusBadRequest, apierr.VaultSameAsLogin},
		{vault.ErrNotFound, http.StatusNotFound, apierr.VaultNotFound},
		{vault.ErrDamaged, http.StatusUnprocessableEntity, apierr.VaultDamaged},
		{files.ErrVaultBlob, http.StatusUnprocessableEntity, apierr.VaultDamaged},
		{vault.ErrIncomplete, http.StatusConflict, apierr.VaultIncomplete},
		{vault.ErrNotConfirmed, http.StatusBadRequest, apierr.VaultNotConfirmed},
		{vault.ErrBusy, http.StatusConflict, apierr.UploadBusy},
		{vault.ErrInvalid, http.StatusBadRequest, apierr.BadRequest},
	} {
		if errors.Is(err, x.err) {
			apierr.Write(w, r, x.status, x.code, x.err.Error())
			return
		}
	}
	if _, ok := fileErrCode(err); ok {
		fileError(w, r, err)
		return
	}
	var oe *files.OffsetError
	if errors.As(err, &oe) || errors.Is(err, io.ErrUnexpectedEOF) {
		fileError(w, r, err)
		return
	}
	a.authError(w, r, err) // password policy errors, then internal
}

func (a *API) vaultStatus(w http.ResponseWriter, r *http.Request) {
	st, err := a.Vault.Status(r.Context(), actor(r), session(r))
	if err != nil {
		a.vaultError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, st)
}

type vaultCreateReq struct {
	AreaID     string `json:"areaId"`
	Path       string `json:"path"`
	Passphrase string `json:"passphrase"`
	Accept     bool   `json:"acceptLossRisk"`
}

func (a *API) vaultCreate(w http.ResponseWriter, r *http.Request) {
	var req vaultCreateReq
	if !decodeJSON(w, r, &req) {
		return
	}
	rec, err := a.Vault.Create(r.Context(), actor(r), session(r), req.AreaID, req.Path, req.Passphrase, req.Accept)
	if err != nil {
		a.vaultError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, map[string]string{"recoveryKey": rec})
}

type vaultSecretReq struct {
	Passphrase    string `json:"passphrase"`
	NewPassphrase string `json:"newPassphrase"`
	RecoveryKey   string `json:"recoveryKey"`
}

func (a *API) vaultOpen(w http.ResponseWriter, r *http.Request) {
	var req vaultSecretReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := a.Vault.Open(r.Context(), actor(r), session(r), req.Passphrase); err != nil {
		a.vaultError(w, r, err)
		return
	}
	a.vaultStatus(w, r)
}

func (a *API) vaultClose(w http.ResponseWriter, r *http.Request) {
	a.Vault.LockSession(session(r))
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) vaultPassphrase(w http.ResponseWriter, r *http.Request) {
	var req vaultSecretReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := a.Vault.ChangePassphrase(r.Context(), actor(r), req.Passphrase, req.NewPassphrase); err != nil {
		a.vaultError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) vaultRecover(w http.ResponseWriter, r *http.Request) {
	var req vaultSecretReq
	if !decodeJSON(w, r, &req) {
		return
	}
	rec, err := a.Vault.Recover(r.Context(), actor(r), session(r), req.RecoveryKey, req.NewPassphrase)
	if err != nil {
		a.vaultError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]string{"recoveryKey": rec})
}

func (a *API) vaultList(w http.ResponseWriter, r *http.Request) {
	items, err := a.Vault.List(r.Context(), actor(r), session(r))
	if err != nil {
		a.vaultError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "maxChunk": vault.MaxChunk})
}

type vaultUploadReq struct {
	Name     string `json:"name"`
	Size     *int64 `json:"size"`
	Modified string `json:"modified"`
}

func (a *API) vaultUpload(w http.ResponseWriter, r *http.Request) {
	var req vaultUploadReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Size == nil {
		apierr.Write(w, r, http.StatusBadRequest, apierr.BadRequest, "size is required")
		return
	}
	f, err := a.Vault.StartUpload(r.Context(), actor(r), session(r), req.Name, *req.Size, req.Modified)
	if err != nil {
		a.vaultError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, f)
}

func (a *API) vaultChunk(w http.ResponseWriter, r *http.Request) {
	if ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); ct != "application/octet-stream" {
		apierr.Write(w, r, http.StatusUnsupportedMediaType, apierr.UnsupportedMedia, "Content-Type must be application/octet-stream")
		return
	}
	offset, err := strconv.ParseInt(r.URL.Query().Get("offset"), 10, 64)
	if err != nil || offset < 0 {
		apierr.Write(w, r, http.StatusBadRequest, apierr.BadRequest, "offset query parameter is required")
		return
	}
	if r.ContentLength <= 0 {
		apierr.Write(w, r, http.StatusLengthRequired, apierr.BadRequest, "Content-Length is required")
		return
	}
	f, err := a.Vault.PutChunk(r.Context(), actor(r), session(r), r.PathValue("id"), offset, r.ContentLength, r.Body)
	if err != nil {
		a.vaultError(w, r, err)
		return
	}
	w.Header().Set("Upload-Offset", strconv.FormatInt(f.Received, 10))
	writeJSON(w, http.StatusOK, f)
}

func (a *API) vaultComplete(w http.ResponseWriter, r *http.Request) {
	f, err := a.Vault.Complete(r.Context(), actor(r), session(r), r.PathValue("id"))
	if err != nil {
		a.vaultError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, f)
}

// vaultDownload streams a decrypted file. It is always an attachment, never
// cached, never previewed; damage found mid-way aborts the connection so a
// truncated copy cannot pass for a complete one.
func (a *API) vaultDownload(w http.ResponseWriter, r *http.Request) {
	f, rd, err := a.Vault.OpenFile(r.Context(), actor(r), session(r), r.PathValue("id"))
	if err != nil {
		a.vaultError(w, r, err)
		return
	}
	defer rd.Close()
	h := w.Header()
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": f.Name}))
	h.Set("Content-Length", strconv.FormatInt(f.Size, 10))
	h.Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead {
		return
	}
	if n, err := io.Copy(w, rd); err != nil || n != f.Size {
		if errors.Is(err, vault.ErrDamaged) {
			a.Log.Warn("vault file damaged", "fileId", f.ID)
		}
		panic(http.ErrAbortHandler)
	}
}

type vaultRenameReq struct {
	Name string `json:"name"`
}

func (a *API) vaultRename(w http.ResponseWriter, r *http.Request) {
	var req vaultRenameReq
	if !decodeJSON(w, r, &req) {
		return
	}
	f, err := a.Vault.Rename(r.Context(), actor(r), session(r), r.PathValue("id"), req.Name)
	if err != nil {
		a.vaultError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, f)
}

func (a *API) vaultDelete(w http.ResponseWriter, r *http.Request) {
	if err := a.Vault.Delete(r.Context(), actor(r), session(r), r.PathValue("id")); err != nil {
		a.vaultError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
