package db

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func openTemp(t *testing.T) *DB {
	t.Helper()
	d, err := Open(context.Background(), filepath.Join(t.TempDir(), FileName))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return d
}

func TestMigrateIsIdempotent(t *testing.T) {
	ctx := context.Background()
	d := openTemp(t)
	applied, err := d.Migrate(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(applied) == 0 {
		t.Fatal("expected migrations to be applied")
	}
	again, err := d.Migrate(ctx)
	if err != nil || len(again) != 0 {
		t.Fatalf("second migrate applied %v, err %v", again, err)
	}
	v, _ := d.SchemaVersion(ctx)
	if v != LatestVersion() {
		t.Fatalf("schema version %d != latest %d", v, LatestVersion())
	}
	if err := d.QuickCheck(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestRefusesNewerSchema(t *testing.T) {
	ctx := context.Background()
	d := openTemp(t)
	if _, err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	d.Exec(`INSERT INTO schema_migrations(version,name) VALUES (9999,'future.sql')`)
	if _, err := d.Migrate(ctx); !errors.Is(err, ErrNewerSchema) {
		t.Fatalf("expected ErrNewerSchema, got %v", err)
	}
}

func TestForeignKeysAndChecksEnforced(t *testing.T) {
	ctx := context.Background()
	d := openTemp(t)
	d.Migrate(ctx)
	_, err := d.Exec(`INSERT INTO storage_areas(id,name,path,kind,status) VALUES ('a','n','p','floppy','available')`)
	if err == nil {
		t.Fatal("CHECK constraint not enforced")
	}
}

func TestBackupIncludesUncheckpointedWAL(t *testing.T) {
	ctx := context.Background()
	d := openTemp(t)
	d.Migrate(ctx)
	// Write rows that live only in the WAL (no checkpoint).
	for i := range 50 {
		if _, err := d.Exec(`INSERT INTO activity_log(action, outcome, target) VALUES ('test.write','success', ?)`, i); err != nil {
			t.Fatal(err)
		}
	}
	dest := filepath.Join(t.TempDir(), "backup.db")
	if err := d.BackupTo(ctx, dest); err != nil {
		t.Fatal(err)
	}
	cp, err := sql.Open("sqlite", "file:"+dest+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer cp.Close()
	var n int
	if err := cp.QueryRow(`SELECT COUNT(*) FROM activity_log WHERE action='test.write'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 50 {
		t.Fatalf("backup has %d rows, want 50", n)
	}
	if err := d.BackupTo(ctx, dest); err == nil {
		t.Fatal("backup must refuse to overwrite an existing file")
	}
}

func TestPreMigrationBackup(t *testing.T) {
	ctx := context.Background()
	d := openTemp(t)
	dir := filepath.Join(t.TempDir(), "pre-update")
	// New and up-to-date databases: nothing to copy.
	if p, err := d.PreMigrationBackup(ctx, dir, 2); err != nil || p != "" {
		t.Fatalf("fresh: %q %v", p, err)
	}
	if _, err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if p, err := d.PreMigrationBackup(ctx, dir, 2); err != nil || p != "" {
		t.Fatalf("current: %q %v", p, err)
	}
	// Pretend the last migration is pending, as after installing a newer build.
	if _, err := d.ExecContext(ctx, `DELETE FROM schema_migrations WHERE version = ?`, LatestVersion()); err != nil {
		t.Fatal(err)
	}
	var made []string
	for i := 0; i < 3; i++ {
		p, err := d.PreMigrationBackup(ctx, dir, 2)
		if err != nil || p == "" {
			t.Fatalf("pending: %q %v", p, err)
		}
		made = append(made, p)
		time.Sleep(20 * time.Millisecond)
	}
	left, _ := filepath.Glob(filepath.Join(dir, "*.db"))
	if len(left) != 2 {
		t.Fatalf("kept %v", left)
	}
	if _, err := os.Stat(made[0]); !os.IsNotExist(err) {
		t.Fatal("oldest copy kept")
	}
}
