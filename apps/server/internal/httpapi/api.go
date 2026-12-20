// Package httpapi implements the REST API described in
// packages/api-contracts/openapi.yaml.
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/backup"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/events"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/fbimport"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/files"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/protect"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/albums"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/apierr"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/auth"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/buildinfo"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/config"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/db"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/downloads"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/drops"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/identity"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/storage"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/system"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/thumbs"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/updates"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/vault"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/webui"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/winsvc"
)

// API holds handler dependencies.
type API struct {
	Cfg       *config.Config
	DB        *db.DB
	ID        *identity.Identity
	Storage   *storage.Manager
	Files     *files.Service
	Albums    *albums.Service
	Auth      *auth.Service
	Log       *slog.Logger
	Started   time.Time
	Metrics   *MetricsCache
	Events    *events.Hub        // live events (ADR-0013); nil disables the stream
	Thumbs    *thumbs.Cache      // photo thumbnails (ADR-0024); nil: no previews
	Drops     *drops.Service     // file request links (ADR-0031)
	Downloads *downloads.Service // download centre (ADR-0032)
	Vault     *vault.Service     // encrypted vault (ADR-0033)
	Backups   *backup.Service    // server backups (ADR-0034)
	Import    *fbimport.Importer // copies from FileBrowser Quantum (ADR-0035)
	Guard     *protect.Guard     // preventive protection (ADR-0036)
	Updates   *updates.Service   // new-version notifications (ADR-0038)
	// Go runs long background work bound to the server's lifetime (cancelled
	// and awaited on shutdown). Nil runs it with a background context.
	Go func(func(ctx context.Context))
	// StreamHeartbeat overrides the event-stream heartbeat (tests); zero = default.
	StreamHeartbeat time.Duration

	remote    connState    // public URL and last reachability check (connectivity.go)
	trashDays atomic.Int64 // trash retention in days, 0 = keep (ADR-0027)
	dupes     dupJobs      // duplicate scans (ADR-0028)
	archives  archiveJobs  // ZIP creation and extraction (ADR-0029)
	dropFails failLimiter  // failed file-request token lookups per address (ADR-0031)
}

// MetricsCache holds the latest CPU and network samples, refreshed by a
// background loop so that requests never block on sampling.
type MetricsCache struct {
	// DiskPath selects the volume whose activity is reported (the data directory).
	DiskPath string

	mu  sync.RWMutex
	cpu *float64
	net *system.Network
	io  *system.DiskIO
	s   system.CPUSampler
	ns  system.NetSampler
	ds  system.DiskIOSampler
}

// Refresh takes new CPU and network samples. Only the background loop calls
// it, so the samplers themselves need no lock.
func (m *MetricsCache) Refresh() {
	m.ds.Path = m.DiskPath
	v, n, d := m.s.Sample(), m.ns.Sample(), m.ds.Sample()
	m.mu.Lock()
	m.cpu, m.net, m.io = v, n, d
	m.mu.Unlock()
}

// DiskIO returns the latest data-volume activity sample (nil when unavailable).
func (m *MetricsCache) DiskIO() *system.DiskIO {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.io
}

// Network returns the latest throughput sample (nil when unavailable).
func (m *MetricsCache) Network() *system.Network {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.net
}

// CPU returns the latest sample (nil when unavailable).
func (m *MetricsCache) CPU() *float64 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.cpu
}

// Handler builds the HTTP handler tree.
func (a *API) Handler() http.Handler {
	a.SyncRemote()
	a.trashDays.Store(int64(a.Cfg.Trash.RetentionDays))
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/health", a.health)
	mux.HandleFunc("GET /api/v1/server/info", a.serverInfo)
	mux.HandleFunc("GET /api/v1/server/proof", a.serverProof)

	mux.HandleFunc("POST /api/v1/auth/login", a.login)
	mux.HandleFunc("POST /api/v1/auth/refresh", a.refresh)
	a.dropPublicRoutes(mux) // file request links: the token is the credential (ADR-0031)

	user := http.NewServeMux()
	user.HandleFunc("POST /api/v1/auth/logout", a.logout)
	user.HandleFunc("GET /api/v1/auth/me", a.me)
	user.HandleFunc("POST /api/v1/auth/password", a.changePassword)
	user.HandleFunc("GET /api/v1/auth/sessions", a.mySessions)
	user.HandleFunc("DELETE /api/v1/auth/sessions/{id}", a.revokeMySession)
	user.HandleFunc("POST /api/v1/auth/totp/setup", a.totpSetup)
	user.HandleFunc("POST /api/v1/auth/totp/confirm", a.totpConfirm)
	user.HandleFunc("POST /api/v1/auth/totp/disable", a.totpDisable)
	a.fileRoutes(user)
	a.albumRoutes(user)
	a.dropOwnerRoutes(user)
	a.downloadRoutes(user)
	a.vaultRoutes(user)
	user.HandleFunc("GET /api/v1/integration", a.whoAmI)
	for _, p := range []string{"/api/v1/updates", "/api/v1/updates/", "/api/v1/integration", "/api/v1/files/", "/api/v1/vault", "/api/v1/vault/", "/api/v1/albums", "/api/v1/albums/", "/api/v1/auth/logout", "/api/v1/auth/me", "/api/v1/auth/password", "/api/v1/auth/sessions", "/api/v1/auth/sessions/", "/api/v1/auth/totp/"} {
		mux.Handle(p, a.requireAuth(user))
	}

	admin := http.NewServeMux()
	if a.Updates != nil {
		a.updateRoutes(admin, user)
	}
	admin.HandleFunc("GET /api/v1/admin/users", a.listUsers)
	admin.HandleFunc("POST /api/v1/admin/users", a.createUser)
	admin.HandleFunc("GET /api/v1/admin/users/{id}", a.getUser)
	admin.HandleFunc("PATCH /api/v1/admin/users/{id}", a.updateUser)
	admin.HandleFunc("DELETE /api/v1/admin/users/{id}", a.deleteUser)
	admin.HandleFunc("POST /api/v1/admin/users/{id}/password", a.resetUserPassword)
	admin.HandleFunc("POST /api/v1/admin/users/{id}/totp/reset", a.resetUserTOTP)
	admin.HandleFunc("GET /api/v1/admin/sessions", a.adminListSessions)
	admin.HandleFunc("DELETE /api/v1/admin/sessions/{id}", a.adminRevokeSession)
	admin.HandleFunc("GET /api/v1/admin/activity", a.activity)
	admin.HandleFunc("GET /api/v1/admin/system/metrics", a.metrics)
	admin.HandleFunc("GET /api/v1/admin/system/access", a.lanAccess)
	admin.HandleFunc("GET /api/v1/admin/connectivity", a.connectivity)
	admin.HandleFunc("PUT /api/v1/admin/connectivity/public-url", a.setPublicURL)
	admin.HandleFunc("POST /api/v1/admin/connectivity/check", a.checkPublicURL)
	admin.HandleFunc("PUT /api/v1/admin/connectivity/direct", a.setDirect)
	admin.HandleFunc("GET /api/v1/admin/connectivity/router", a.routerInfo)
	a.backupRoutes(admin)
	a.importRoutes(admin)
	a.integrationAdminRoutes(admin)
	admin.HandleFunc("GET /api/v1/admin/storage/areas", a.listAreas)
	admin.HandleFunc("POST /api/v1/admin/storage/areas", a.createArea)
	admin.HandleFunc("GET /api/v1/admin/storage/areas/{id}", a.getArea)
	admin.HandleFunc("DELETE /api/v1/admin/storage/areas/{id}", a.deleteArea)
	admin.HandleFunc("POST /api/v1/admin/storage/areas/{id}/relocate", a.relocateArea)
	admin.HandleFunc("POST /api/v1/admin/storage/check", a.checkAreas)
	admin.HandleFunc("GET /api/v1/admin/events", a.eventStream)
	admin.HandleFunc("PATCH /api/v1/admin/storage/areas/{id}", a.setAreaQuota)
	admin.HandleFunc("GET /api/v1/admin/storage/usage", a.storageUsage)
	admin.HandleFunc("POST /api/v1/admin/storage/areas/{id}/scan", a.scanUsage)
	admin.HandleFunc("GET /api/v1/admin/files/grants", a.listGrants)
	admin.HandleFunc("PUT /api/v1/admin/files/grants", a.setGrant)
	admin.HandleFunc("GET /api/v1/admin/files/trash-policy", a.getTrashPolicy)
	admin.HandleFunc("PUT /api/v1/admin/files/trash-policy", a.setTrashPolicy)
	admin.HandleFunc("GET /api/v1/admin/files/version-policies", a.listVersionPolicies)
	admin.HandleFunc("PUT /api/v1/admin/files/version-policies", a.setVersionPolicy)
	admin.HandleFunc("DELETE /api/v1/admin/files/version-policies", a.deleteVersionPolicy)
	admin.HandleFunc("DELETE /api/v1/admin/files/grants", a.deleteGrant)
	mux.Handle("/api/v1/admin/", a.requireAuth(requireAdmin(admin)))

	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		apierr.Write(w, r, http.StatusNotFound, apierr.NotFound, "not found")
	})
	mux.Handle("/", webui.Handler())

	maxBody := int64(a.Cfg.Limits.MaxRequestBodyMB) << 20
	return chain(mux, requestLog(a.Log), recoverer(a.Log), securityHeaders, a.directGate, limitBody(maxBody), csrfGuard)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func decodeJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			apierr.Write(w, r, http.StatusRequestEntityTooLarge, apierr.PayloadTooLarge, "request body too large")
		} else {
			apierr.Write(w, r, http.StatusBadRequest, apierr.BadRequest, "malformed JSON body")
		}
		return false
	}
	return true
}

func (a *API) health(w http.ResponseWriter, r *http.Request) {
	status, code := "ok", http.StatusOK
	if err := a.DB.PingContext(r.Context()); err != nil {
		status, code = "degraded", http.StatusServiceUnavailable
	}
	writeJSON(w, code, map[string]any{
		"status":     status,
		"apiVersion": buildinfo.APIVersion,
		"version":    buildinfo.Version,
		"time":       time.Now().UTC().Format(time.RFC3339),
	})
}

func (a *API) serverInfo(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"serverId":          a.ID.ServerID,
		"serverName":        a.Cfg.ServerName,
		"product":           buildinfo.ProductName,
		"version":           buildinfo.Version,
		"apiVersion":        buildinfo.APIVersion,
		"spkiSha256":        a.ID.Fingerprint,
		"certificateExpiry": a.ID.Cert.NotAfter.UTC().Format(time.RFC3339),
		"minClientVersion":  buildinfo.MinClientVersion,
	})
}

// lanAccess reports the addresses other devices of the home network can use,
// the Windows network category of each and whether the firewall rule exists.
func (a *API) lanAccess(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, system.ReadAccess(r.Context(), a.Cfg.ListenAddress, a.Cfg.Port, winsvc.DisplayName, winsvc.VPNRuleName, winsvc.InternetRuleName, r.URL.Query().Get("refresh") == "1"))
}

func (a *API) metrics(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, a.metricsSnapshot())
}

// metricsSnapshot is the SystemMetrics document, shared by the REST endpoint
// and the event stream.
func (a *API) metricsSnapshot() map[string]any {
	out := map[string]any{
		"collectedAt":   time.Now().UTC().Format(time.RFC3339),
		"cpuPercent":    a.Metrics.CPU(),
		"process":       system.ReadProcess(),
		"serverUptimeS": int64(time.Since(a.Started).Seconds()),
		"network":       a.Metrics.Network(),
		"dataDirIO":     a.Metrics.DiskIO(),
		// Not implemented; reported explicitly as unavailable rather than
		// invented (spec §6.4).
		"temperatureC": nil,
		"diskSmart":    nil,
	}
	if m, err := system.ReadMemory(); err == nil {
		out["memory"] = m
	} else {
		out["memory"] = nil
	}
	if d, err := system.ReadDisk(a.Cfg.DataDir()); err == nil {
		out["dataDirDisk"] = d
	} else {
		out["dataDirDisk"] = nil
	}
	if u := system.HostUptime(); u != nil {
		out["hostUptimeS"] = int64(u.Seconds())
	} else {
		out["hostUptimeS"] = nil
	}
	return out
}

func storageError(w http.ResponseWriter, r *http.Request, err error) {
	type m struct {
		err    error
		status int
		code   apierr.Code
	}
	for _, x := range []m{
		{storage.ErrAreaNotFound, http.StatusNotFound, apierr.NotFound},
		{storage.ErrAreaExists, http.StatusConflict, apierr.StorageAreaExists},
		{storage.ErrAreaOverlap, http.StatusConflict, apierr.StorageOverlap},
		{storage.ErrForbiddenPath, http.StatusForbidden, apierr.StorageForbiddenPath},
		{storage.ErrForeignMarker, http.StatusConflict, apierr.StorageForeignMarker},
		{storage.ErrMarkerMismatch, http.StatusConflict, apierr.StorageMarkerMismatch},
		{storage.ErrNotDirectory, http.StatusUnprocessableEntity, apierr.StorageNotDirectory},
		{storage.ErrLinkNotAllowed, http.StatusUnprocessableEntity, apierr.LinkNotAllowed},
		{storage.ErrInvalidAreaInput, http.StatusBadRequest, apierr.BadRequest},
	} {
		if errors.Is(err, x.err) {
			apierr.Write(w, r, x.status, x.code, x.err.Error())
			return
		}
	}
	apierr.Write(w, r, http.StatusInternalServerError, apierr.Internal, "internal error")
}

func (a *API) listAreas(w http.ResponseWriter, r *http.Request) {
	areas, err := a.Storage.List(r.Context())
	if err != nil {
		storageError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": areas})
}

func (a *API) getArea(w http.ResponseWriter, r *http.Request) {
	area, err := a.Storage.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		storageError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, area)
}

func (a *API) createArea(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
		Path string `json:"path"`
		Kind string `json:"kind"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	area, err := a.Storage.Register(r.Context(), principal(r).User.ID, req.Name, req.Path, req.Kind)
	if err != nil {
		storageError(w, r, err)
		return
	}
	a.publishStorage()
	writeJSON(w, http.StatusCreated, area)
}

func (a *API) relocateArea(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path string `json:"path"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	area, err := a.Storage.Relocate(r.Context(), principal(r).User.ID, r.PathValue("id"), req.Path)
	if err != nil {
		storageError(w, r, err)
		return
	}
	a.publishStorage()
	writeJSON(w, http.StatusOK, area)
}

func (a *API) deleteArea(w http.ResponseWriter, r *http.Request) {
	if err := a.Storage.Unregister(r.Context(), principal(r).User.ID, r.PathValue("id")); err != nil {
		storageError(w, r, err)
		return
	}
	a.publishStorage()
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) checkAreas(w http.ResponseWriter, r *http.Request) {
	changed, err := a.Storage.CheckAll(r.Context())
	if err != nil {
		storageError(w, r, err)
		return
	}
	if changed == nil {
		changed = []storage.Area{}
	}
	if len(changed) > 0 {
		a.publishStorage()
	}
	writeJSON(w, http.StatusOK, map[string]any{"changed": changed})
}
