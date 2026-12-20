package httpapi

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/apierr"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/audit"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/auth"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/buildinfo"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/config"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/updates"
)

// New-version notifications (spec §21, ADR-0038). The administrator chooses the
// source and the trusted keys and decides when to install; the server only
// verifies and keeps the packages and hands the app packages to the clients.
func (a *API) updateRoutes(admin, user *http.ServeMux) {
	admin.HandleFunc("GET /api/v1/admin/updates", a.updateStatus)
	admin.HandleFunc("PUT /api/v1/admin/updates/settings", a.setUpdateSettings)
	admin.HandleFunc("POST /api/v1/admin/updates/check", a.checkUpdates)
	admin.HandleFunc("POST /api/v1/admin/updates/manifest", a.importUpdateManifest)
	admin.HandleFunc("POST /api/v1/admin/updates/download", a.downloadUpdate)
	user.HandleFunc("GET /api/v1/updates", a.clientUpdates)
	user.HandleFunc("GET /api/v1/updates/files/{name}", a.updateFile)
}

// UpdateSettings returns the administrator's update settings (used by the
// updates service; read under the configuration lock).
func (a *API) UpdateSettings() updates.Settings {
	a.remote.mu.Lock()
	defer a.remote.mu.Unlock()
	u := a.Cfg.Updates
	return updates.Settings{Source: u.Source, TrustedKeys: append([]string(nil), u.TrustedKeys...), AutoCheck: u.AutoCheck}
}

func updateError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, updates.ErrNoKeys):
		apierr.Write(w, r, http.StatusConflict, apierr.UpdateNoKeys, err.Error())
	case errors.Is(err, updates.ErrBadSignature):
		apierr.Write(w, r, http.StatusUnprocessableEntity, apierr.UpdateBadSignature, err.Error())
	case errors.Is(err, updates.ErrInvalid):
		apierr.Write(w, r, http.StatusUnprocessableEntity, apierr.UpdateInvalid, err.Error())
	case errors.Is(err, updates.ErrNoSource):
		apierr.Write(w, r, http.StatusConflict, apierr.UpdateNoSource, err.Error())
	case errors.Is(err, updates.ErrNotAvailable):
		apierr.Write(w, r, http.StatusNotFound, apierr.UpdateNotAvailable, err.Error())
	case errors.Is(err, updates.ErrBusy):
		apierr.Write(w, r, http.StatusConflict, apierr.UpdateBusy, err.Error())
	default:
		apierr.Write(w, r, http.StatusBadGateway, apierr.UpdateFetchFailed, "the update source could not be read")
	}
}

type preUpdateCopy struct {
	Name    string    `json:"name"`
	Size    int64     `json:"size"`
	Created time.Time `json:"created"`
}

func (a *API) preUpdateCopies() []preUpdateCopy {
	out := []preUpdateCopy{}
	paths, _ := filepath.Glob(filepath.Join(a.Cfg.DataDir(), config.DirBackups, "pre-update", "kbcloud-schema*.db"))
	for _, p := range paths {
		if fi, err := os.Stat(p); err == nil {
			out = append(out, preUpdateCopy{Name: filepath.Base(p), Size: fi.Size(), Created: fi.ModTime().UTC()})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Created.After(out[j].Created) })
	return out
}

func (a *API) updateStatusBody() map[string]any {
	set := a.UpdateSettings()
	return map[string]any{
		"status": a.Updates.Status(),
		"settings": map[string]any{
			"source":      set.Source,
			"trustedKeys": append([]string{}, set.TrustedKeys...),
			"autoCheck":   set.AutoCheck,
			"builtinKeys": append([]string{}, a.Updates.BuiltinKeys...),
		},
		"preUpdateCopies": a.preUpdateCopies(),
	}
}

func (a *API) updateStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, a.updateStatusBody())
}

func (a *API) setUpdateSettings(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Source      string   `json:"source"`
		TrustedKeys []string `json:"trustedKeys"`
		AutoCheck   bool     `json:"autoCheck"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	src := strings.TrimSpace(req.Source)
	if err := updates.CheckSource(src); err != nil {
		apierr.Write(w, r, http.StatusBadRequest, apierr.UpdateInvalidSource, err.Error())
		return
	}
	keys := []string{}
	seen := map[string]bool{}
	for _, k := range req.TrustedKeys {
		pk, err := updates.ParseKey(k)
		if err != nil {
			apierr.Write(w, r, http.StatusBadRequest, apierr.UpdateInvalidKey, err.Error())
			return
		}
		if s := updates.FormatKey(pk); !seen[s] {
			seen[s] = true
			keys = append(keys, s)
		}
	}
	if len(keys) > 8 {
		apierr.Write(w, r, http.StatusBadRequest, apierr.UpdateInvalidKey, "at most 8 keys")
		return
	}
	a.remote.mu.Lock()
	next := *a.Cfg
	next.Updates = config.UpdatesConfig{Source: src, TrustedKeys: keys, AutoCheck: req.AutoCheck && src != ""}
	err := config.Save(a.Cfg.DataDir(), &next)
	if err == nil {
		a.Cfg.Updates = next.Updates
	}
	a.remote.mu.Unlock()
	if err != nil {
		apierr.Write(w, r, http.StatusInternalServerError, apierr.Internal, "could not save the configuration")
		return
	}
	_ = audit.Record(r.Context(), a.DB, audit.Entry{Actor: principal(r).User.ID, Action: "updates.settings_set", Target: src, Success: true, RemoteIP: remoteIP(r),
		Details: map[string]any{"trustedKeys": keys, "autoCheck": next.Updates.AutoCheck}})
	writeJSON(w, http.StatusOK, a.updateStatusBody())
}

func (a *API) checkUpdates(w http.ResponseWriter, r *http.Request) {
	_, err := a.Updates.Check(r.Context())
	_ = audit.Record(r.Context(), a.DB, audit.Entry{Actor: principal(r).User.ID, Action: "updates.check", Success: err == nil, RemoteIP: remoteIP(r)})
	if err != nil {
		updateError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, a.updateStatusBody())
}

func (a *API) importUpdateManifest(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, updates.MaxManifestBytes+1))
	if err != nil || len(raw) > updates.MaxManifestBytes {
		apierr.Write(w, r, http.StatusRequestEntityTooLarge, apierr.PayloadTooLarge, "manifest too large")
		return
	}
	_, err = a.Updates.Import(raw)
	_ = audit.Record(r.Context(), a.DB, audit.Entry{Actor: principal(r).User.ID, Action: "updates.import", Success: err == nil, RemoteIP: remoteIP(r)})
	if err != nil {
		updateError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, a.updateStatusBody())
}

func (a *API) downloadUpdate(w http.ResponseWriter, r *http.Request) {
	if err := a.Updates.StartDownload(); err != nil {
		updateError(w, r, err)
		return
	}
	_ = audit.Record(r.Context(), a.DB, audit.Entry{Actor: principal(r).User.ID, Action: "updates.download", Success: true, RemoteIP: remoteIP(r)})
	run := func(ctx context.Context) { _ = a.Updates.Download(ctx) }
	if a.Go != nil {
		a.Go(run)
	} else {
		go run(context.Background())
	}
	writeJSON(w, http.StatusAccepted, a.updateStatusBody())
}

// clientArtifact is what an app needs to offer its own update.
type clientArtifact struct {
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	SHA256    string `json:"sha256"`
	Available bool   `json:"available"` // downloaded and verified on this server
}

// clientUpdates tells an app the server's version, the oldest app version it
// accepts and, when the administrator has a verified manifest, the app packages.
func (a *API) clientUpdates(w http.ResponseWriter, r *http.Request) {
	body := map[string]any{"serverVersion": buildinfo.Version, "minClientVersion": buildinfo.MinClientVersion, "latest": nil}
	if m := a.Updates.Manifest(); m != nil {
		st := a.Updates.Status()
		have := map[string]bool{}
		for _, n := range st.Downloaded {
			have[n] = true
		}
		arts := []clientArtifact{}
		for _, x := range m.Artifacts {
			if x.Kind == updates.KindServerInstaller && principal(r).User.Role != auth.RoleAdmin {
				continue
			}
			arts = append(arts, clientArtifact{Kind: x.Kind, Name: x.Name, Size: x.Size, SHA256: x.SHA256, Available: have[x.Name]})
		}
		body["latest"] = map[string]any{"version": m.Version, "released": m.Released, "notes": m.Notes, "minClientVersion": m.MinClientVersion, "artifacts": arts}
	}
	writeJSON(w, http.StatusOK, body)
}

func (a *API) updateFile(w http.ResponseWriter, r *http.Request) {
	f, art, m, err := a.Updates.Open(r.PathValue("name"))
	if err == nil && art.Kind == updates.KindServerInstaller && principal(r).User.Role != auth.RoleAdmin {
		f.Close()
		err = updates.ErrNotAvailable
	}
	if err != nil {
		updateError(w, r, err)
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="`+art.Name+`"`)
	w.Header().Set("X-Content-SHA256", art.SHA256)
	w.Header().Set("X-Update-Version", m.Version)
	http.ServeContent(w, r, art.Name, m.Released, f)
}
