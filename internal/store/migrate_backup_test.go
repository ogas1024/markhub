package store

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"testing/fstest"
)

func openTestSQLiteForMigrate(t *testing.T, dbPath string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", buildDSN(dbPath, false))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	db.SetMaxOpenConns(1)
	if err := applyPragmas(context.Background(), db, false); err != nil {
		_ = db.Close()
		t.Fatalf("apply pragmas: %v", err)
	}
	return db
}

func listPreMigrateBackups(t *testing.T, dbPath string) []string {
	t.Helper()
	dir := filepath.Join(filepath.Dir(dbPath), preMigrateBackupDir)
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatalf("readdir %s: %v", dir, err)
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() {
			names = append(names, e.Name())
		}
	}
	slices.Sort(names)
	return names
}

func TestPreMigrationAutoBackupAndRetention(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "markhub.db")

	migrations := fstest.MapFS{
		"0001_init.sql": &fstest.MapFile{
			Data: []byte(`-- +goose Up
CREATE TABLE notes (id INTEGER PRIMARY KEY, body TEXT NOT NULL);
`),
		},
	}

	// 1. Fresh DB (version 0 -> 1) should NOT create a pre-migration backup.
	db := openTestSQLiteForMigrate(t, dbPath)
	if err := runMigrationsFS(ctx, db, dbPath, migrations); err != nil {
		_ = db.Close()
		t.Fatalf("initial migrate: %v", err)
	}
	if got := listPreMigrateBackups(t, dbPath); len(got) != 0 {
		_ = db.Close()
		t.Fatalf("expected 0 backups on initial DB bootstrap, got %v", got)
	}

	if _, err := db.ExecContext(ctx, `INSERT INTO notes (id, body) VALUES (1, 'keep-me')`); err != nil {
		_ = db.Close()
		t.Fatalf("seed row: %v", err)
	}

	// 2. Re-running with no pending migrations should NOT create a backup.
	if err := runMigrationsFS(ctx, db, dbPath, migrations); err != nil {
		_ = db.Close()
		t.Fatalf("noop migrate: %v", err)
	}
	if got := listPreMigrateBackups(t, dbPath); len(got) != 0 {
		_ = db.Close()
		t.Fatalf("expected 0 backups when no pending migrations, got %v", got)
	}

	// 3. Adding migration 2 MUST create a valid backup containing v1 data before applying v2.
	migrations["0002_add_tag.sql"] = &fstest.MapFile{
		Data: []byte(`-- +goose Up
ALTER TABLE notes ADD COLUMN tag TEXT NOT NULL DEFAULT '';
`),
	}
	if err := runMigrationsFS(ctx, db, dbPath, migrations); err != nil {
		_ = db.Close()
		t.Fatalf("migrate v1->v2: %v", err)
	}

	backups := listPreMigrateBackups(t, dbPath)
	if len(backups) != 1 {
		_ = db.Close()
		t.Fatalf("expected 1 backup after v1->v2, got %v", backups)
	}

	// Verify the backup file is a consistent standalone SQLite DB holding v1 data (without v2 column).
	backupPath := filepath.Join(filepath.Dir(dbPath), preMigrateBackupDir, backups[0])
	backupDB := openTestSQLiteForMigrate(t, backupPath)
	var body string
	if err := backupDB.QueryRowContext(ctx, `SELECT body FROM notes WHERE id = 1`).Scan(&body); err != nil {
		_ = backupDB.Close()
		_ = db.Close()
		t.Fatalf("read row from backup DB: %v", err)
	}
	if body != "keep-me" {
		_ = backupDB.Close()
		_ = db.Close()
		t.Fatalf("backup DB row mismatch: got %q, want keep-me", body)
	}
	if _, err := backupDB.ExecContext(ctx, `SELECT tag FROM notes`); err == nil {
		_ = backupDB.Close()
		_ = db.Close()
		t.Fatalf("expected backup DB to reflect pre-v2 schema (no tag column)")
	}
	_ = backupDB.Close()

	// 4. A failing migration must still leave a pre-migration backup intact.
	migrations["0003_broken.sql"] = &fstest.MapFile{
		Data: []byte(`-- +goose Up
THIS IS NOT VALID SQL;
`),
	}
	if err := runMigrationsFS(ctx, db, dbPath, migrations); err == nil {
		_ = db.Close()
		t.Fatalf("expected broken migration 0003 to fail")
	}
	backups = listPreMigrateBackups(t, dbPath)
	if len(backups) != 2 {
		_ = db.Close()
		t.Fatalf("expected backup to be created before failing migration, got %v", backups)
	}

	// 5. Replace broken 0003 and apply migrations 0003..0008 to verify retention caps at preMigrateBackupKeep (5).
	delete(migrations, "0003_broken.sql")
	for v := 3; v <= 8; v++ {
		name := fmt.Sprintf("%04d_step_%d.sql", v, v)
		migrations[name] = &fstest.MapFile{
			Data: []byte(fmt.Sprintf("-- +goose Up\nCREATE TABLE step_%d (id INTEGER PRIMARY KEY);\n", v)),
		}
		if err := runMigrationsFS(ctx, db, dbPath, migrations); err != nil {
			_ = db.Close()
			t.Fatalf("migrate step %d: %v", v, err)
		}
	}
	_ = db.Close()

	backups = listPreMigrateBackups(t, dbPath)
	if len(backups) != preMigrateBackupKeep {
		t.Fatalf("expected retention to keep %d backups, got %d (%v)", preMigrateBackupKeep, len(backups), backups)
	}
}
