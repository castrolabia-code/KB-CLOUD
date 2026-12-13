package config

import (
	"os"
	"path/filepath"
	"runtime"
)

// DefaultDataDir returns the platform default data directory:
//   - Windows: %ProgramData%\KB-CLOUD
//   - Other:   /var/lib/kbcloud
//
// It can always be overridden with --data-dir or KBCLOUD_DATA_DIR.
func DefaultDataDir() string {
	if d := os.Getenv("KBCLOUD_DATA_DIR"); d != "" {
		return d
	}
	if runtime.GOOS == "windows" {
		pd := os.Getenv("ProgramData")
		if pd == "" {
			pd = `C:\ProgramData`
		}
		return filepath.Join(pd, "KB-CLOUD")
	}
	return "/var/lib/kbcloud"
}

// Subdirectories of the data directory.
const (
	DirLogs     = "logs"
	DirDB       = "db"
	DirIdentity = "identity"
	DirBackups  = "backups"
)
