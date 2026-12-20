// Package db opens the SQLite metadata database in WAL mode, applies embedded
// migrations and provides consistent online backups.
package db

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite" // pure-Go SQLite driver (no CGO), BSD-3-Clause
)

//go:embed migrations/*.sql
var migrationFS embed.FS

// FileName is the database file name inside the db directory.
const FileName = "kbcloud.db"

// DB wraps *sql.DB with the path it was opened from.
type DB struct {
	*sql.DB
	Path string
}

// Open opens (creating if needed) the database at path with the pragmas the
// server relies on: WAL journaling, foreign keys, a busy timeout and
// synchronous=FULL for durability of metadata on power loss.
func Open(ctx context.Context, path string) (*DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	q := url.Values{}
	for _, p := range []string{
		"journal_mode(WAL)",
		"foreign_keys(1)",
		"busy_timeout(5000)",
		"synchronous(FULL)",
		"trusted_schema(0)",
	} {
		q.Add("_pragma", p)
	}
	q.Set("_txlock", "immediate")
	dsn := "file:" + filepath.ToSlash(path) + "?" + q.Encode()
	sqldb, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	// SQLite allows one writer; a small pool keeps memory low on 4 GB hosts.
	sqldb.SetMaxOpenConns(4)
	sqldb.SetMaxIdleConns(2)
	d := &DB{DB: sqldb, Path: path}
	if err := d.PingContext(ctx); err != nil {
		sqldb.Close()
		return nil, fmt.Errorf("open database: %w", err)
	}
	var mode string
	if err := d.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&mode); err != nil || !strings.EqualFold(mode, "wal") {
		sqldb.Close()
		return nil, fmt.Errorf("database is not in WAL mode (got %q): %v", mode, err)
	}
	_ = os.Chmod(path, 0o600)
	return d, nil
}

type migration struct {
	version int
	name    string
	sql     string
}

func loadMigrations() ([]migration, error) {
	entries, err := fs.ReadDir(migrationFS, "migrations")
	if err != nil {
		return nil, err
	}
	var ms []migration
	seen := map[int]bool{}
	for _, e := range entries {
		n := e.Name()
		if !strings.HasSuffix(n, ".sql") {
			continue
		}
		prefix, _, ok := strings.Cut(n, "_")
		if !ok {
			return nil, fmt.Errorf("migration %q: name must be NNNN_description.sql", n)
		}
		v, err := strconv.Atoi(prefix)
		if err != nil || v <= 0 {
			return nil, fmt.Errorf("migration %q: invalid version", n)
		}
		if seen[v] {
			return nil, fmt.Errorf("duplicate migration version %d", v)
		}
		seen[v] = true
		b, err := migrationFS.ReadFile("migrations/" + n)
		if err != nil {
			return nil, err
		}
		ms = append(ms, migration{version: v, name: n, sql: string(b)})
	}
	sort.Slice(ms, func(i, j int) bool { return ms[i].version < ms[j].version })
	return ms, nil
}

// LatestVersion returns the highest embedded migration version.
func LatestVersion() int {
	ms, err := loadMigrations()
	if err != nil || len(ms) == 0 {
		return 0
	}
	return ms[len(ms)-1].version
}

// ErrNewerSchema is returned when the database was created by a newer build.
var ErrNewerSchema = errors.New("database schema is newer than this server build; refusing to start to avoid data loss")

// Migrate applies pending migrations, each inside its own transaction.
func (d *DB) Migrate(ctx context.Context) (applied []string, err error) {
	if _, err := d.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version    INTEGER PRIMARY KEY,
		name       TEXT NOT NULL,
		applied_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
	) STRICT`); err != nil {
		return nil, err
	}
	current, err := d.SchemaVersion(ctx)
	if err != nil {
		return nil, err
	}
	ms, err := loadMigrations()
	if err != nil {
		return nil, err
	}
	if len(ms) > 0 && current > ms[len(ms)-1].version {
		return nil, ErrNewerSchema
	}
	for _, m := range ms {
		if m.version <= current {
			continue
		}
		tx, err := d.BeginTx(ctx, nil)
		if err != nil {
			return applied, err
		}
		if _, err := tx.ExecContext(ctx, m.sql); err != nil {
			tx.Rollback()
			return applied, fmt.Errorf("migration %s: %w", m.name, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations(version, name) VALUES (?, ?)`, m.version, m.name); err != nil {
			tx.Rollback()
			return applied, err
		}
		if err := tx.Commit(); err != nil {
			return applied, fmt.Errorf("commit migration %s: %w", m.name, err)
		}
		applied = append(applied, m.name)
	}
	return applied, nil
}

// SchemaVersion returns the highest applied migration version (0 if none).
func (d *DB) SchemaVersion(ctx context.Context) (int, error) {
	var v sql.NullInt64
	err := d.QueryRowContext(ctx, `SELECT MAX(version) FROM schema_migrations`).Scan(&v)
	if err != nil {
		if strings.Contains(err.Error(), "no such table") {
			return 0, nil
		}
		return 0, err
	}
	return int(v.Int64), nil
}

// QuickCheck runs PRAGMA quick_check and returns an error describing any problem.
func (d *DB) QuickCheck(ctx context.Context) error {
	rows, err := d.QueryContext(ctx, "PRAGMA quick_check")
	if err != nil {
		return err
	}
	defer rows.Close()
	var problems []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return err
		}
		if s != "ok" {
			problems = append(problems, s)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if len(problems) > 0 {
		return fmt.Errorf("database integrity problems: %s", strings.Join(problems, "; "))
	}
	return nil
}

// BackupTo writes a transactionally consistent copy of the live database to
// dest using VACUUM INTO, which includes committed WAL content. dest must not
// exist. The copy is verified with quick_check before returning.
func (d *DB) BackupTo(ctx context.Context, dest string) error {
	if _, err := os.Stat(dest); err == nil {
		return fmt.Errorf("backup destination %s already exists", dest)
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
		return err
	}
	tmp := dest + ".partial"
	_ = os.Remove(tmp)
	if _, err := d.ExecContext(ctx, `VACUUM INTO ?`, tmp); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("vacuum into: %w", err)
	}
	// Verify the copy before publishing it.
	cp, err := sql.Open("sqlite", "file:"+filepath.ToSlash(tmp)+"?mode=ro")
	if err != nil {
		_ = os.Remove(tmp)
		return err
	}
	var res string
	err = cp.QueryRowContext(ctx, "PRAGMA quick_check").Scan(&res)
	cp.Close()
	if err != nil || res != "ok" {
		_ = os.Remove(tmp)
		return fmt.Errorf("backup verification failed: %v %s", err, res)
	}
	_ = os.Chmod(tmp, 0o600)
	return os.Rename(tmp, dest)
}

// Checkpoint truncates the WAL; called on clean shutdown.
func (d *DB) Checkpoint(ctx context.Context) error {
	_, err := d.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)")
	return err
}

// PreMigrationBackup copies the database into dir before pending migrations
// change it (spec §21: backup before an update that migrates). It does nothing
// on a new database or when nothing is pending. The newest keep copies stay;
// older ones made by this function are removed. Returns the copy's path or "".
func (d *DB) PreMigrationBackup(ctx context.Context, dir string, keep int) (string, error) {
	current, err := d.SchemaVersion(ctx)
	if err != nil || current == 0 || current >= LatestVersion() {
		return "", err
	}
	dest := filepath.Join(dir, fmt.Sprintf("kbcloud-schema%04d-%s.db", current, time.Now().UTC().Format("20060102T150405.000Z")))
	if err := d.BackupTo(ctx, dest); err != nil {
		return "", err
	}
	old, _ := filepath.Glob(filepath.Join(dir, "kbcloud-schema*.db"))
	if keep > 0 && len(old) > keep {
		sort.Slice(old, func(i, j int) bool { return modTime(old[i]).Before(modTime(old[j])) })
		for _, p := range old[:len(old)-keep] {
			_ = os.Remove(p)
		}
	}
	return dest, nil
}

func modTime(p string) time.Time {
	fi, err := os.Stat(p)
	if err != nil {
		return time.Time{}
	}
	return fi.ModTime()
}
