// Package server wires the engine together and manages its lifecycle.
package server

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/backup"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/events"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/fbimport"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/files"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/protect"
	"log/slog"
	"net"
	"net/http"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/albums"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/audit"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/auth"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/buildinfo"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/config"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/db"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/downloads"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/drops"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/httpapi"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/identity"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/lock"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/logging"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/storage"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/thumbs"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/updates"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/vault"
)

// Options tune a server run.
type Options struct {
	DataDir      string
	MirrorStderr bool
	// Listener, if set, is used instead of binding cfg address/port (tests).
	Listener net.Listener
	// Ready, if set, is called once the server accepts connections.
	Ready func(addr string, id *identity.Identity)
	// EventHeartbeat overrides the event-stream heartbeat / token re-check
	// interval (tests); zero uses the default.
	EventHeartbeat time.Duration
}

// ShutdownTimeout bounds graceful shutdown.
const ShutdownTimeout = 20 * time.Second

// OpenLog opens the rotating server log for a configuration.
func OpenLog(cfg *config.Config, dataDir string, mirror bool) (*slog.Logger, func(), error) {
	rf, err := logging.OpenRotating(filepath.Join(dataDir, config.DirLogs, "server.log"),
		int64(cfg.Log.MaxSizeMB)<<20, cfg.Log.MaxFiles, time.Duration(cfg.Log.RetainDays)*24*time.Hour)
	if err != nil {
		return nil, nil, err
	}
	return logging.New(rf, logging.ParseLevel(cfg.Log.Level), mirror), func() { rf.Close() }, nil
}

// Run starts the server and blocks until ctx is cancelled or a fatal error
// occurs. All resources are released before it returns.
func Run(ctx context.Context, opts Options) (err error) {
	lk, err := lock.Acquire(opts.DataDir)
	if err != nil {
		return err
	}
	defer lk.Release()

	cfg, err := config.Load(opts.DataDir)
	if err != nil {
		return err
	}
	log, closeLog, err := OpenLog(cfg, opts.DataDir, opts.MirrorStderr)
	if err != nil {
		return fmt.Errorf("open log: %w", err)
	}
	defer closeLog()
	bi := buildinfo.Get()
	log.Info("starting", "product", bi.Product, "version", bi.Version, "commit", bi.Commit, "os", bi.OS, "arch", bi.Arch, "dataDir", opts.DataDir)
	defer func() {
		if err != nil {
			log.Error("server stopped with error", "err", err)
		} else {
			log.Info("server stopped cleanly")
		}
	}()

	database, err := db.Open(ctx, filepath.Join(opts.DataDir, config.DirDB, db.FileName))
	if err != nil {
		return err
	}
	defer func() {
		cctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if cerr := database.Checkpoint(cctx); cerr != nil {
			log.Warn("wal checkpoint failed", "err", cerr)
		}
		database.Close()
	}()
	if err := database.QuickCheck(ctx); err != nil {
		return fmt.Errorf("database integrity check failed; restore from backup (see docs/user-guides/backups.md): %w", err)
	}
	// Spec §21: a copy of the database before an update changes it.
	if pre, err := database.PreMigrationBackup(ctx, filepath.Join(opts.DataDir, config.DirBackups, "pre-update"), 3); err != nil {
		return fmt.Errorf("could not copy the database before updating it; nothing was changed: %w", err)
	} else if pre != "" {
		log.Info("database copied before migrating", "file", pre)
	}
	applied, err := database.Migrate(ctx)
	if err != nil {
		return err
	}
	if len(applied) > 0 {
		log.Info("database migrated", "applied", applied)
	}

	id, created, err := identity.LoadOrCreate(opts.DataDir, cfg.ServerName)
	if err != nil {
		return fmt.Errorf("server identity: %w", err)
	}
	if created {
		log.Info("server identity created", "serverId", id.ServerID)
	}
	log.Info("server identity", "serverId", id.ServerID, "spkiSha256", id.Fingerprint, "certExpiry", id.Cert.NotAfter)

	secret, err := auth.LoadOrCreateSecret(opts.DataDir)
	if err != nil {
		return fmt.Errorf("server secret: %w", err)
	}
	authSvc, err := auth.NewService(database.DB, secret, "KB-CLOUD "+cfg.ServerName)
	if err != nil {
		return err
	}
	if n, err := authSvc.CountUsers(ctx); err == nil && n == 0 {
		log.Warn("no user accounts exist: create an administrator with 'kbcloud-server user add --role admin'")
	}

	var certPtr atomic.Pointer[tls.Certificate]
	certPtr.Store(&id.TLS)

	sm := &storage.Manager{DB: database.DB, DataDir: opts.DataDir, ServerID: id.ServerID, Log: log}
	if _, err := sm.CheckAll(ctx); err != nil {
		log.Warn("initial storage check failed", "err", err)
	}

	metrics := &httpapi.MetricsCache{DiskPath: opts.DataDir}
	metrics.Refresh()
	hub := events.NewHub(maxEventStreams)
	api := &httpapi.API{Cfg: cfg, DB: database, ID: id, Storage: sm, Files: &files.Service{DB: database.DB, Storage: sm, Log: log, MaxTransfers: cfg.Limits.MaxConcurrentTransfers}, Auth: authSvc, Log: log, Started: time.Now(), Metrics: metrics, Events: hub, StreamHeartbeat: opts.EventHeartbeat,
		// Thumbnails: half the cores at most (one on the N4020), 512 MiB of cache inside the data directory.
		Thumbs: thumbs.New(filepath.Join(cfg.DataDir(), "cache", "thumbs"), 512<<20, runtime.NumCPU()/2)}

	api.Albums = &albums.Service{DB: database.DB, Files: api.Files}
	api.Drops = &drops.Service{DB: database.DB, Files: api.Files}
	api.Vault = &vault.Service{DB: database.DB, Files: api.Files, Log: log}
	api.Downloads = &downloads.Service{DB: database.DB, Files: api.Files, DataDir: cfg.DataDir(), Log: log, AllowPrivate: cfg.Downloads.AllowPrivateNetworks}
	api.Backups = &backup.Service{DB: database, DataDir: cfg.DataDir(), Storage: sm, Files: api.Files, ServerID: id.ServerID,
		ServerName: func() string { return cfg.ServerName }, Version: bi.Version, Log: log,
		Notify: func(typ string, v any) { _ = hub.Publish(typ, v) }}

	api.Guard = &protect.Guard{DB: database.DB, Limit: 200, Window: 10 * time.Minute, Notify: func(typ string, v any) { _ = hub.Publish(typ, v) }}
	api.Files.Guard = api.Guard
	schema, _ := database.SchemaVersion(ctx)
	api.Updates = &updates.Service{DataDir: cfg.DataDir(), Version: bi.Version, Schema: schema, BuiltinKeys: splitKeys(buildinfo.UpdateKeys),
		Settings: api.UpdateSettings, Log: log, Notify: func(typ string, v any) { _ = hub.Publish(typ, v) },
		// Same protections as the download centre: no internal addresses unless allowed, full TLS validation.
		Client: func() *http.Client { return downloads.NewSafeClient(cfg.Downloads.AllowPrivateNetworks) }}
	api.Import = &fbimport.Importer{Files: api.Files, Notify: func(typ string, v any) { _ = hub.Publish(typ, v) }}

	// Align partial uploads with what the database confirmed (ADR-0016).
	api.Files.RecoverUploads(context.Background())

	ln := opts.Listener
	if ln == nil {
		addr := net.JoinHostPort(cfg.ListenAddress, strconv.Itoa(cfg.Port))
		ln, err = net.Listen("tcp", addr)
		if err != nil {
			return fmt.Errorf("listen on %s (is the port in use? run 'kbcloud-server diagnose'): %w", addr, err)
		}
	}
	srv := &http.Server{
		Handler: api.Handler(),
		TLSConfig: &tls.Config{
			MinVersion: tls.VersionTLS12,
			GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
				return certPtr.Load(), nil
			},
		},
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       0, // uploads stream; per-handler deadlines apply (Phase 05)
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    64 << 10,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}

	_ = audit.Record(ctx, database, audit.Entry{Actor: "system", Action: "server.started", Success: true, Details: map[string]any{"version": bi.Version}})

	bgCtx, stopBG := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	api.Go = func(f func(context.Context)) {
		wg.Add(1)
		go func() { defer wg.Done(); f(bgCtx) }()
	}
	startBackground(bgCtx, &wg, log, database, sm, authSvc, api, cfg, id, &certPtr)
	api.Go(api.Downloads.Run) // download centre queue (ADR-0032)
	api.Backups.Go = api.Go
	api.Import.Go = api.Go
	api.Go(api.Backups.Run) // scheduled server backups (ADR-0034)
	api.Go(api.Updates.Run) // daily update check when the administrator turned it on (ADR-0038)

	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.ServeTLS(ln, "", "") }()
	log.Info("listening", "addr", ln.Addr().String())
	if opts.Ready != nil {
		opts.Ready(ln.Addr().String(), id)
	}

	select {
	case <-ctx.Done():
		log.Info("shutdown requested")
	case err = <-serveErr:
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
	}
	sctx, cancel := context.WithTimeout(context.Background(), ShutdownTimeout)
	defer cancel()
	hub.Close() // end live event streams so Shutdown does not wait for them
	if serr := srv.Shutdown(sctx); serr != nil {
		log.Warn("graceful shutdown incomplete", "err", serr)
	}
	stopBG()
	wg.Wait()
	_ = audit.Record(context.Background(), database, audit.Entry{Actor: "system", Action: "server.stopped", Success: err == nil})
	return err
}

// maxEventStreams caps concurrent live event streams (ADR-0013).
const maxEventStreams = 32

func startBackground(ctx context.Context, wg *sync.WaitGroup, log *slog.Logger, database *db.DB, sm *storage.Manager, authSvc *auth.Service,
	api *httpapi.API, cfg *config.Config, id *identity.Identity, certPtr *atomic.Pointer[tls.Certificate]) {
	every := func(name string, d time.Duration, f func()) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			t := time.NewTicker(d)
			defer t.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-t.C:
					func() {
						defer func() {
							if v := recover(); v != nil {
								log.Error("background task panicked", "task", name, "panic", v)
							}
						}()
						f()
					}()
				}
			}
		}()
	}
	every("metrics", 5*time.Second, func() {
		api.Metrics.Refresh()
		api.PublishMetrics()
	})
	every("storage-check", 30*time.Second, func() {
		changed, err := sm.CheckAll(ctx)
		if err != nil && ctx.Err() == nil {
			log.Warn("storage check failed", "err", err)
		}
		if len(changed) > 0 {
			api.PublishStorageChanged()
		}
	})
	every("auth-cleanup", 15*time.Minute, func() {
		if err := authSvc.Cleanup(ctx); err != nil && ctx.Err() == nil {
			log.Warn("auth cleanup failed", "err", err)
		}
	})
	every("maintenance", 6*time.Hour, func() {
		api.Files.ExpireUploads(ctx)
		api.Vault.ExpirePartial(ctx)
		// Trash retention (ADR-0027): only when the administrator set a policy.
		if n, freed, err := api.Files.PurgeExpired(ctx, api.TrashRetentionDays()); n > 0 || err != nil {
			log.Info("trash retention applied", "items", n, "bytes", freed, "err", err)
		}
		// Version history limits (ADR-0030).
		if n, err := api.Files.PruneVersions(ctx); n > 0 || err != nil {
			log.Info("version retention applied", "versions", n, "err", err)
		}
		n, err := audit.Prune(ctx, database, time.Duration(cfg.Log.RetainDays)*24*time.Hour)
		if err != nil {
			log.Warn("activity log prune failed", "err", err)
		} else if n > 0 {
			log.Info("activity log pruned", "rows", n)
		}
		if time.Until(id.Cert.NotAfter) < identity.RenewBefore {
			if err := id.Renew(cfg.ServerName); err != nil {
				log.Error("certificate renewal failed", "err", err)
			} else {
				certPtr.Store(&id.TLS)
				log.Info("certificate renewed (same key, pairing preserved)", "expiry", id.Cert.NotAfter)
			}
		}
	})
	// Space accounting (ADR-0015): measure areas shortly after start, then every 6 h.
	scan := func() { api.Files.ScanAll(ctx) }
	wg.Add(1)
	go func() {
		defer wg.Done()
		select {
		case <-ctx.Done():
			return
		case <-time.After(usageScanDelay):
			scan()
		}
	}()
	every("usage-scan", 6*time.Hour, scan)
}

// usageScanDelay lets the server settle before the first measurement.
var usageScanDelay = time.Minute

// splitKeys reads the comma-separated keys compiled into the build.
func splitKeys(s string) []string {
	var out []string
	for _, k := range strings.Split(s, ",") {
		if k = strings.TrimSpace(k); k != "" {
			out = append(out, k)
		}
	}
	return out
}
