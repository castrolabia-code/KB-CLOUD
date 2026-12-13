package server

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/auth"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/config"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/db"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/identity"
)

// ErrAlreadyInitialized is returned by Initialize when config.json exists.
var ErrAlreadyInitialized = errors.New("data directory is already initialized")

// Initialize prepares a fresh data directory: configuration, database schema,
// server identity and, when admin is non-nil, the initial administrator. It
// never overwrites an existing installation and never creates default
// accounts or passwords.
func Initialize(ctx context.Context, dataDir string, cfg config.Config, admin *auth.NewUser) (*identity.Identity, error) {
	if _, err := os.Stat(config.Path(dataDir)); err == nil {
		return nil, ErrAlreadyInitialized
	}
	for _, d := range []string{"", config.DirLogs, config.DirDB, config.DirIdentity, config.DirBackups} {
		if err := os.MkdirAll(filepath.Join(dataDir, d), 0o700); err != nil {
			return nil, fmt.Errorf("create data directory: %w", err)
		}
	}
	database, err := db.Open(ctx, filepath.Join(dataDir, config.DirDB, db.FileName))
	if err != nil {
		return nil, err
	}
	defer database.Close()
	if _, err := database.Migrate(ctx); err != nil {
		return nil, err
	}
	id, _, err := identity.LoadOrCreate(dataDir, cfg.ServerName)
	if err != nil {
		return nil, err
	}
	if _, err := database.ExecContext(ctx, `INSERT INTO server_meta(key,value) VALUES ('server_id',?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, id.ServerID); err != nil {
		return nil, err
	}
	if admin != nil {
		secret, err := auth.LoadOrCreateSecret(dataDir)
		if err != nil {
			return nil, err
		}
		svc, err := auth.NewService(database.DB, secret, "KB-CLOUD "+cfg.ServerName)
		if err != nil {
			return nil, err
		}
		admin.Role = auth.RoleAdmin
		if _, err := svc.CreateUser(ctx, "setup", *admin); err != nil {
			return nil, fmt.Errorf("create administrator: %w", err)
		}
	}
	// Config is written last: its presence marks a completed initialization.
	if err := config.Save(dataDir, &cfg); err != nil {
		return nil, err
	}
	return id, nil
}
