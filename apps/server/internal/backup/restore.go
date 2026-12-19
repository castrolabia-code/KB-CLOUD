package backup

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/config"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/db"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/storage"
)

// RestoreOptions describe a full server restore (disaster recovery or moving
// KB-CLOUD to another computer). It runs offline, with the service stopped,
// into a data folder that holds no server yet: a live server is never
// overwritten.
type RestoreOptions struct {
	Snapshot string            // snapshot folder
	DataDir  string            // target data folder (empty or missing)
	Password string            // backup password; "" = do not restore the identity
	Map      map[string]string // area ID or name -> new folder; others keep their path
	// CopyFiles copies each area's files from the snapshot into its (mapped)
	// folder, which must exist and be empty. Without it the areas are expected
	// to be already there (same disks moved to the new computer).
	CopyFiles    bool
	KeepSessions bool // keep signed-in devices (only with the identity restored)
	Progress     func(Progress)
}

// RestoreReport says what was restored and what needs attention.
type RestoreReport struct {
	Snapshot         string       `json:"snapshot"`
	ServerName       string       `json:"serverName"`
	Identity         string       `json:"identity"` // restored | new
	SessionsKept     bool         `json:"sessionsKept"`
	TwoFactorCleared bool         `json:"twoFactorCleared"`
	Areas            []AreaResult `json:"areas"`
	Notes            []string     `json:"notes"`
}

// AreaResult is the outcome for one storage area.
type AreaResult struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Path   string `json:"path"`
	Status string `json:"status"` // copied | in-place | missing
	Files  int64  `json:"files"`
}

// Restore errors.
var (
	ErrTargetInUse = errors.New("the target data folder already holds a KB-CLOUD server")
	ErrAreaTarget  = errors.New("an area destination folder must exist and be empty")
)

// Restore rebuilds a server data folder from a snapshot.
func Restore(ctx context.Context, o RestoreOptions) (*RestoreReport, error) {
	rep, err := ReadReport(o.Snapshot)
	if err != nil {
		return nil, err
	}
	if rep.Schema > db.LatestVersion() {
		return nil, fmt.Errorf("%w (schema %d, this version knows %d): install the newer KB-CLOUD first", ErrIncompatible, rep.Schema, db.LatestVersion())
	}
	if !filepath.IsAbs(o.DataDir) {
		return nil, fmt.Errorf("the data folder must be an absolute path")
	}
	for _, p := range []string{config.Path(o.DataDir), filepath.Join(o.DataDir, config.DirDB, db.FileName)} {
		if _, err := os.Stat(p); err == nil {
			return nil, ErrTargetInUse
		}
	}
	out := &RestoreReport{Snapshot: rep.Name, ServerName: rep.ServerName, Identity: "new"}

	// Check everything before writing anything.
	var identity map[string][]byte
	srv := filepath.Join(o.Snapshot, "server")
	if o.Password != "" {
		raw, err := os.ReadFile(filepath.Join(srv, identityFn))
		if err != nil {
			return nil, fmt.Errorf("this backup does not contain the encrypted identity")
		}
		if identity, err = openIdentity(raw, o.Password); err != nil {
			return nil, err
		}
	}
	targets := map[string]string{}
	for _, s := range rep.Sources {
		t := s.Path
		if v, ok := o.Map[s.AreaID]; ok {
			t = v
		} else if v, ok := o.Map[s.Name]; ok {
			t = v
		}
		if !filepath.IsAbs(t) {
			return nil, fmt.Errorf("area %q: the new folder must be an absolute path", s.Name)
		}
		t = filepath.Clean(t)
		if storage.IsProtected(t) {
			return nil, fmt.Errorf("area %q: %w", s.Name, storage.ErrForbiddenPath)
		}
		if storage.Overlaps(t, o.DataDir) {
			return nil, fmt.Errorf("area %q: %w", s.Name, storage.ErrAreaOverlap)
		}
		if o.CopyFiles {
			ents, err := os.ReadDir(t)
			if err != nil || len(ents) > 0 {
				return nil, fmt.Errorf("area %q (%s): %w", s.Name, t, ErrAreaTarget)
			}
		}
		targets[s.AreaID] = t
	}

	// Server data.
	for _, d := range []string{"", config.DirLogs, config.DirDB, config.DirIdentity, config.DirBackups} {
		if err := os.MkdirAll(filepath.Join(o.DataDir, d), 0o700); err != nil {
			return nil, err
		}
	}
	dbPath := filepath.Join(o.DataDir, config.DirDB, db.FileName)
	if err := copyStream(filepath.Join(srv, "kbcloud.db"), dbPath); err != nil {
		return nil, fmt.Errorf("database: %w", err)
	}
	if err := copyStream(filepath.Join(srv, "config.json"), config.Path(o.DataDir)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("config: %w", err)
	}
	idDir := filepath.Join(o.DataDir, config.DirIdentity)
	if identity != nil {
		for n, b := range identity {
			if strings.ContainsAny(n, `/\`) {
				continue
			}
			if err := os.WriteFile(filepath.Join(idDir, n), b, 0o600); err != nil {
				return nil, err
			}
		}
		out.Identity = "restored"
	} else {
		// Keep the server ID so the area markers still match; a new key and
		// certificate are created at first start: devices must pair again.
		_ = copyStream(filepath.Join(srv, "identity-public", "server-id"), filepath.Join(idDir, "server-id"))
		if _, err := os.Stat(filepath.Join(srv, identityFn)); err == nil {
			out.Notes = append(out.Notes, "the backup has the encrypted identity but no password was given: a new one is created")
		}
	}

	// Files.
	if o.CopyFiles {
		for _, s := range rep.Sources {
			n, err := copyTree(ctx, filepath.Join(o.Snapshot, "files", s.Dir), targets[s.AreaID], o.Progress)
			if err != nil {
				return nil, fmt.Errorf("area %q: %w", s.Name, err)
			}
			out.Areas = append(out.Areas, AreaResult{ID: s.AreaID, Name: s.Name, Path: targets[s.AreaID], Status: "copied", Files: n})
		}
	} else {
		for _, s := range rep.Sources {
			st := "in-place"
			if b, err := os.ReadFile(filepath.Join(targets[s.AreaID], storage.MarkerName)); err != nil || !strings.Contains(string(b), s.AreaID) {
				st = "missing"
				out.Notes = append(out.Notes, fmt.Sprintf("area %q: %s does not hold its files; connect that disk or use 'storage relocate'", s.Name, targets[s.AreaID]))
			}
			out.Areas = append(out.Areas, AreaResult{ID: s.AreaID, Name: s.Name, Path: targets[s.AreaID], Status: st})
		}
	}

	// Fix the restored database.
	if err := fixDatabase(ctx, dbPath, rep, targets, o, out); err != nil {
		return nil, err
	}
	_ = writeJSON(filepath.Join(o.DataDir, config.DirLogs, "restore-"+time.Now().UTC().Format("20060102T150405Z")+".json"), out)
	return out, nil
}

func fixDatabase(ctx context.Context, dbPath string, rep *Report, targets map[string]string, o RestoreOptions, out *RestoreReport) error {
	d, err := sql.Open("sqlite", "file:"+filepath.ToSlash(dbPath)+"?_pragma=foreign_keys(1)")
	if err != nil {
		return err
	}
	defer d.Close()
	d.SetMaxOpenConns(1)
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	exec := func(q string, args ...any) error {
		_, err := tx.ExecContext(ctx, q, args...)
		return err
	}
	for id, p := range targets {
		if err := exec(`UPDATE storage_areas SET path=?, volume_hint=NULL WHERE id=?`, p, id); err != nil {
			return err
		}
	}
	// Unfinished uploads were not copied.
	if err := exec(`DELETE FROM uploads`); err != nil {
		return err
	}
	if o.CopyFiles {
		var inc struct{ trash, versions bool }
		for _, s := range rep.Sources {
			_, errT := os.Stat(filepath.Join(o.Snapshot, "files", s.Dir, storage.TrashDirName))
			_, errV := os.Stat(filepath.Join(o.Snapshot, "files", s.Dir, storage.VersionsDirName))
			inc.trash, inc.versions = errT == nil, errV == nil
			if !inc.trash {
				if err := exec(`DELETE FROM trash_items WHERE area_id=?`, s.AreaID); err != nil {
					return err
				}
				if err := exec(`DELETE FROM file_usage WHERE area_id=? AND path_key LIKE ?`, s.AreaID, storage.TrashDirName+"/%"); err != nil {
					return err
				}
			}
			if !inc.versions {
				if err := exec(`DELETE FROM file_versions WHERE area_id=?`, s.AreaID); err != nil {
					return err
				}
				if err := exec(`DELETE FROM file_usage WHERE area_id=? AND path_key LIKE ?`, s.AreaID, storage.VersionsDirName+"/%"); err != nil {
					return err
				}
			}
			// Measure the copied area again at first start.
			if err := exec(`UPDATE area_usage SET scanned_bytes=NULL, file_count=NULL, delta_bytes=0, scanned_at=NULL WHERE area_id=?`, s.AreaID); err != nil {
				return err
			}
		}
	}
	if out.Identity != "restored" {
		// Without the server secret the TOTP secrets cannot be opened.
		var n int
		_ = tx.QueryRowContext(ctx, `SELECT count(*) FROM users WHERE totp_enabled=1`).Scan(&n)
		if err := exec(`UPDATE users SET totp_secret_enc=NULL, totp_enabled=0, totp_last_step=0`); err != nil {
			return err
		}
		if err := exec(`DELETE FROM recovery_codes`); err != nil {
			return err
		}
		if n > 0 {
			out.TwoFactorCleared = true
			out.Notes = append(out.Notes, fmt.Sprintf("two-step verification was turned off for %d user(s): turn it on again", n))
		}
	}
	out.SessionsKept = o.KeepSessions && out.Identity == "restored"
	if !out.SessionsKept {
		if err := exec(`DELETE FROM access_tokens`); err != nil {
			return err
		}
		if err := exec(`DELETE FROM sessions`); err != nil {
			return err
		}
	}
	details, _ := json.Marshal(map[string]any{"snapshot": rep.Name, "identity": out.Identity, "sessionsKept": out.SessionsKept})
	if err := exec(`INSERT INTO activity_log(actor, action, target, outcome, details) VALUES ('cli-admin','server.restored',?,'success',?)`, rep.Name, string(details)); err != nil {
		return err
	}
	return tx.Commit()
}

func copyStream(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// copyTree copies a snapshot area folder into an empty destination folder.
func copyTree(ctx context.Context, src, dst string, progress func(Progress)) (int64, error) {
	in, err := os.OpenRoot(src)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return 0, nil // the area was empty or unavailable at backup time
		}
		return 0, err
	}
	defer in.Close()
	out, err := os.OpenRoot(dst)
	if err != nil {
		return 0, err
	}
	defer out.Close()
	var n int64
	pr := Progress{Phase: "restore"}
	buf := make([]byte, 1<<20)
	err = fs.WalkDir(in.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if cerr := ctx.Err(); cerr != nil {
			return cerr
		}
		if p == "." {
			return nil
		}
		op := filepath.FromSlash(p)
		if d.IsDir() {
			return out.MkdirAll(op, 0o755)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		r, err := in.Open(op)
		if err != nil {
			return err
		}
		defer r.Close()
		w, err := out.OpenFile(op, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err != nil {
			return err
		}
		k, err := io.CopyBuffer(w, r, buf)
		if err == nil {
			err = w.Sync()
		}
		if cerr := w.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return err
		}
		_ = out.Chtimes(op, fi.ModTime(), fi.ModTime())
		n++
		pr.Files, pr.Bytes = n, pr.Bytes+k
		if progress != nil && n%200 == 0 {
			progress(pr)
		}
		return nil
	})
	return n, err
}
