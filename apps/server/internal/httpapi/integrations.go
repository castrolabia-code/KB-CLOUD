package httpapi

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/apierr"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/audit"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/auth"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/files"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/protect"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/storage"
)

// Integration credentials and preventive protection (ADR-0036).

// integrationRoutes lists what an integration credential may call: files inside
// its folder and nothing else (no administration, sharing, vault, downloads…).
var integrationRoutes = map[string]bool{
	"GET /api/v1/integration":               true,
	"GET /api/v1/files/roots":               true,
	"GET /api/v1/files/list":                true,
	"GET /api/v1/files/stat":                true,
	"GET /api/v1/files/download":            true,
	"GET /api/v1/files/view":                true,
	"GET /api/v1/files/thumbnail":           true,
	"GET /api/v1/files/media":               true,
	"POST /api/v1/files/mkdir":              true,
	"POST /api/v1/files/rename":             true,
	"POST /api/v1/files/copy":               true,
	"POST /api/v1/files/move":               true,
	"POST /api/v1/files/trash":              true,
	"POST /api/v1/files/uploads":            true,
	"GET /api/v1/files/uploads":             true,
	"GET /api/v1/files/uploads/*":           true,
	"PUT /api/v1/files/uploads/*":           true,
	"DELETE /api/v1/files/uploads/*":        true,
	"POST /api/v1/files/uploads/*/complete": true,
}

func integrationAllowed(r *http.Request) bool {
	p := strings.TrimSuffix(r.URL.Path, "/")
	if integrationRoutes[r.Method+" "+p] {
		return true
	}
	const up = "/api/v1/files/uploads/"
	if rest, ok := strings.CutPrefix(p, up); ok && rest != "" {
		id, tail, _ := strings.Cut(rest, "/")
		if id == "" || strings.Contains(tail, "/") {
			return false
		}
		key := r.Method + " " + up + "*"
		if tail != "" {
			key += "/" + tail
		}
		return integrationRoutes[key]
	}
	return false
}

// actorFor builds the files actor of a principal: integrations get their folder
// scope, devices other than the browser are watched by preventive protection.
func actorFor(p *auth.Principal) files.Actor {
	a := files.Actor{ID: p.User.ID, Role: p.User.Role}
	if in := p.Integration; in != nil {
		parts, err := storage.CleanRelative(in.Path)
		if err != nil {
			parts = []string{"\x00"} // unreachable: stored paths are validated
		}
		acc := files.Read
		if in.Write {
			acc = files.Write
		}
		a.Scope = &files.Scope{AreaID: in.AreaID, Parts: parts, Access: acc}
		a.Client, a.ClientLabel = "integration:"+in.ID, in.Name
		return a
	}
	if p.SessionID != "" && p.DeviceKind != "web" {
		a.Client, a.ClientLabel = "session:"+p.SessionID, p.DeviceName+" ("+p.User.Username+")"
	}
	return a
}

func (a *API) integrationAdminRoutes(admin *http.ServeMux) {
	admin.HandleFunc("GET /api/v1/admin/integrations", a.listIntegrations)
	admin.HandleFunc("POST /api/v1/admin/integrations", a.createIntegration)
	admin.HandleFunc("POST /api/v1/admin/integrations/{id}/revoke", a.revokeIntegration)
	admin.HandleFunc("DELETE /api/v1/admin/integrations/{id}", a.deleteIntegration)
	admin.HandleFunc("GET /api/v1/admin/protection", a.listPauses)
	admin.HandleFunc("POST /api/v1/admin/protection/resume", a.resumePaused)
}

// whoAmI tells an integration what it may reach. Mounted for all
// authenticated callers; only integrations get a result.
func (a *API) whoAmI(w http.ResponseWriter, r *http.Request) {
	in := principal(r).Integration
	if in == nil {
		apierr.Write(w, r, http.StatusNotFound, apierr.IntegrationNotFound, "not an integration credential")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": in.ID, "name": in.Name, "areaId": in.AreaID, "path": in.Path, "write": in.Write, "apiVersion": "v1"})
}

func (a *API) listIntegrations(w http.ResponseWriter, r *http.Request) {
	list, err := a.Auth.ListIntegrations(r.Context())
	if err != nil {
		apierr.Write(w, r, http.StatusInternalServerError, apierr.Internal, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

func (a *API) createIntegration(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name        string `json:"name"`
		AreaID      string `json:"areaId"`
		Path        string `json:"path"`
		Write       bool   `json:"write"`
		ExpiresDays int    `json:"expiresDays"` // 0 = no expiry
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || len([]rune(name)) > 80 || in.ExpiresDays < 0 || in.ExpiresDays > 3650 {
		apierr.Write(w, r, http.StatusBadRequest, apierr.BadRequest, "invalid name or expiry")
		return
	}
	if _, err := a.Storage.Get(r.Context(), in.AreaID); err != nil {
		storageError(w, r, err)
		return
	}
	parts, err := storage.CleanRelative(in.Path)
	if err != nil {
		apierr.Write(w, r, http.StatusBadRequest, apierr.InvalidPath, err.Error())
		return
	}
	var exp time.Time
	if in.ExpiresDays > 0 {
		exp = time.Now().Add(time.Duration(in.ExpiresDays) * 24 * time.Hour)
	}
	c, tok, err := a.Auth.CreateIntegration(r.Context(), principal(r).User.ID, name, in.AreaID, strings.Join(parts, "/"), in.Write, exp)
	if err != nil {
		apierr.Write(w, r, http.StatusInternalServerError, apierr.Internal, "internal error")
		return
	}
	_ = audit.Record(r.Context(), a.DB, audit.Entry{Actor: principal(r).User.ID, Action: "integration.created", Target: c.ID, Success: true, RemoteIP: remoteIP(r),
		Details: map[string]any{"name": c.Name, "areaId": c.AreaID, "path": c.Path, "write": c.Write}})
	// The token is returned once and never stored in clear.
	writeJSON(w, http.StatusCreated, map[string]any{"credential": c, "token": tok})
}

func (a *API) revokeIntegration(w http.ResponseWriter, r *http.Request) {
	if err := a.Auth.RevokeIntegration(r.Context(), r.PathValue("id")); err != nil {
		integrationError(w, r, err)
		return
	}
	_ = audit.Record(r.Context(), a.DB, audit.Entry{Actor: principal(r).User.ID, Action: "integration.revoked", Target: r.PathValue("id"), Success: true, RemoteIP: remoteIP(r)})
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) deleteIntegration(w http.ResponseWriter, r *http.Request) {
	if err := a.Auth.DeleteIntegration(r.Context(), r.PathValue("id")); err != nil {
		integrationError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func integrationError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, auth.ErrIntegrationNotFound) {
		apierr.Write(w, r, http.StatusNotFound, apierr.IntegrationNotFound, "credential not found (or still active)")
		return
	}
	apierr.Write(w, r, http.StatusInternalServerError, apierr.Internal, "internal error")
}

func (a *API) listPauses(w http.ResponseWriter, r *http.Request) {
	list, err := a.Guard.List(r.Context())
	if err != nil {
		apierr.Write(w, r, http.StatusInternalServerError, apierr.Internal, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list, "limit": a.Guard.Limit, "windowMinutes": int(a.Guard.Window / time.Minute)})
}

func (a *API) resumePaused(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Key string `json:"key"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	if err := a.Guard.Resume(r.Context(), principal(r).User.ID, in.Key); err != nil {
		if errors.Is(err, protect.ErrNotPaused) {
			apierr.Write(w, r, http.StatusNotFound, apierr.NotFound, err.Error())
			return
		}
		apierr.Write(w, r, http.StatusInternalServerError, apierr.Internal, "internal error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
