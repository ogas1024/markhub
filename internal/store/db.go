package store

import (
	"context"
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ogas1024/markhub/internal/domain"
	"github.com/ogas1024/markhub/internal/store/sqlcgen"
	"github.com/pressly/goose/v3"
	sqlite "modernc.org/sqlite" // Pure-Go SQLite driver (WAL + FTS5 trigram built-in).
	sqlite3 "modernc.org/sqlite/lib"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// Store is the deep SQLite persistence adapter behind core storage seams.
// It separates serialized write traffic (MaxOpenConns=1) from concurrent WAL reads.
type Store struct {
	writeDB *sql.DB
	readDB  *sql.DB
	writeQ  *sqlcgen.Queries
	readQ   *sqlcgen.Queries
}

// Open initializes a SQLite database at dbPath, applies embedded migrations,
// and ensures baseline app settings exist.
func Open(ctx context.Context, dbPath string) (*Store, error) {
	if dbPath == "" {
		return nil, errors.New("database path is required")
	}
	if dbPath != ":memory:" && !strings.HasPrefix(dbPath, "file:") {
		if err := os.MkdirAll(filepath.Dir(dbPath), 0o750); err != nil {
			return nil, fmt.Errorf("create db dir: %w", err)
		}
	}

	writeDSN := buildDSN(dbPath, false)
	writeDB, err := sql.Open("sqlite", writeDSN)
	if err != nil {
		return nil, fmt.Errorf("open sqlite write pool: %w", err)
	}
	writeDB.SetMaxOpenConns(1)
	writeDB.SetMaxIdleConns(1)

	if err := applyPragmas(ctx, writeDB, false); err != nil {
		_ = writeDB.Close()
		return nil, fmt.Errorf("configure sqlite write pool: %w", err)
	}

	if err := runMigrations(ctx, writeDB, dbPath); err != nil {
		_ = writeDB.Close()
		return nil, fmt.Errorf("run migrations: %w", err)
	}

	readDB := writeDB
	if dbPath != ":memory:" {
		readDSN := buildDSN(dbPath, true)
		readDB, err = sql.Open("sqlite", readDSN)
		if err != nil {
			_ = writeDB.Close()
			return nil, fmt.Errorf("open sqlite read pool: %w", err)
		}
		readDB.SetMaxOpenConns(4)
		readDB.SetMaxIdleConns(4)
		if err := applyPragmas(ctx, readDB, true); err != nil {
			_ = readDB.Close()
			_ = writeDB.Close()
			return nil, fmt.Errorf("configure sqlite read pool: %w", err)
		}
	}

	s := &Store{
		writeDB: writeDB,
		readDB:  readDB,
		writeQ:  sqlcgen.New(writeDB),
		readQ:   sqlcgen.New(readDB),
	}

	if err := s.ensureBaselineSettings(ctx); err != nil {
		_ = s.Close()
		return nil, err
	}
	if err := s.ensureSearchIndexPopulated(ctx); err != nil {
		_ = s.Close()
		return nil, err
	}

	return s, nil
}

// Close closes both read and write SQLite pools.
func (s *Store) Close() error {
	var errs []error
	if s.readDB != nil && s.readDB != s.writeDB {
		if err := s.readDB.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	if s.writeDB != nil {
		if err := s.writeDB.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// Ping verifies database connectivity.
func (s *Store) Ping(ctx context.Context) error {
	return s.readDB.PingContext(ctx)
}

func buildDSN(dbPath string, readOnly bool) string {
	if dbPath == ":memory:" {
		return ":memory:"
	}
	if strings.HasPrefix(dbPath, "file:") {
		return dbPath
	}
	q := url.Values{}
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "foreign_keys(ON)")
	if readOnly {
		q.Add("mode", "ro")
	} else {
		q.Add("_txlock", "immediate")
	}
	return "file:" + dbPath + "?" + q.Encode()
}

func applyPragmas(ctx context.Context, db *sql.DB, readOnly bool) error {
	pragmas := []string{
		"PRAGMA busy_timeout = 5000;",
		"PRAGMA foreign_keys = ON;",
		"PRAGMA temp_store = MEMORY;",
	}
	if !readOnly {
		pragmas = append([]string{
			"PRAGMA journal_mode = WAL;",
			"PRAGMA synchronous = NORMAL;",
		}, pragmas...)
	} else {
		pragmas = append(pragmas, "PRAGMA query_only = ON;")
	}
	for _, stmt := range pragmas {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("%s: %w", stmt, err)
		}
	}
	return nil
}

const (
	preMigrateBackupDir    = "pre-migrate-backups"
	preMigrateBackupPrefix = "markhub-pre-migrate-"
	preMigrateBackupKeep   = 5
)

func isFileBackedDB(dbPath string) bool {
	return dbPath != "" && dbPath != ":memory:" && !strings.HasPrefix(dbPath, "file:")
}

func runMigrations(ctx context.Context, db *sql.DB, dbPath string) error {
	subFS, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		return fmt.Errorf("sub migrations fs: %w", err)
	}
	return runMigrationsFS(ctx, db, dbPath, subFS)
}

func runMigrationsFS(ctx context.Context, db *sql.DB, dbPath string, fsys fs.FS) error {
	provider, err := goose.NewProvider(goose.DialectSQLite3, db, fsys,
		goose.WithVerbose(false),
	)
	if err != nil {
		return fmt.Errorf("create goose provider: %w", err)
	}

	pending, err := provider.HasPending(ctx)
	if err != nil {
		return fmt.Errorf("check pending migrations: %w", err)
	}
	if !pending {
		return nil
	}

	if isFileBackedDB(dbPath) {
		curVer, err := provider.GetDBVersion(ctx)
		if err != nil {
			return fmt.Errorf("get db migration version: %w", err)
		}
		if curVer > 0 {
			backupPath, err := backupBeforeMigration(ctx, db, dbPath, curVer)
			if err != nil {
				return fmt.Errorf("pre-migration backup: %w", err)
			}
			slog.Info("created pre-migration sqlite backup", "path", backupPath, "from_version", curVer)
		}
	}

	if _, err := provider.Up(ctx); err != nil {
		return fmt.Errorf("apply migrations: %w", err)
	}
	return nil
}

func backupBeforeMigration(ctx context.Context, db *sql.DB, dbPath string, curVer int64) (string, error) {
	backupDir := filepath.Join(filepath.Dir(dbPath), preMigrateBackupDir)
	if err := os.MkdirAll(backupDir, 0o750); err != nil {
		return "", fmt.Errorf("create backup dir: %w", err)
	}
	stamp := time.Now().UTC().Format("20060102-150405.000000Z")
	base := fmt.Sprintf("%s%s-v%d", preMigrateBackupPrefix, stamp, curVer)
	destPath := filepath.Join(backupDir, base+".db")
	for i := 1; ; i++ {
		if _, err := os.Stat(destPath); errors.Is(err, os.ErrNotExist) {
			break
		}
		destPath = filepath.Join(backupDir, fmt.Sprintf("%s-%02d.db", base, i))
	}

	if _, err := db.ExecContext(ctx, "VACUUM INTO ?", destPath); err != nil {
		return "", fmt.Errorf("vacuum into %s: %w", destPath, err)
	}
	if err := os.Chmod(destPath, 0o600); err != nil {
		return "", fmt.Errorf("chmod backup %s: %w", destPath, err)
	}
	prunePreMigrateBackups(backupDir, preMigrateBackupKeep)
	return destPath, nil
}

func prunePreMigrateBackups(backupDir string, keep int) {
	if keep <= 0 {
		return
	}
	entries, err := os.ReadDir(backupDir)
	if err != nil {
		return
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if strings.HasPrefix(name, preMigrateBackupPrefix) && strings.HasSuffix(name, ".db") {
			names = append(names, name)
		}
	}
	if len(names) <= keep {
		return
	}
	slices.Sort(names)
	for _, oldName := range names[:len(names)-keep] {
		_ = os.Remove(filepath.Join(backupDir, oldName))
	}
}

func (s *Store) ensureBaselineSettings(ctx context.Context) error {
	_, err := s.readQ.GetAppSetting(ctx, "structure_version")
	if err == nil {
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("check structure_version: %w", err)
	}
	now := formatTime(time.Now().UTC())
	return s.writeQ.UpsertAppSetting(ctx, sqlcgen.UpsertAppSettingParams{
		Key:       "structure_version",
		ValueJson: "1",
		UpdatedAt: now,
	})
}

func formatTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339Nano)
}

func parseTime(s string) (time.Time, error) {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}, fmt.Errorf("parse time %q: %w", s, err)
	}
	return t, nil
}

func parseNullTime(ns sql.NullString) (*time.Time, error) {
	if !ns.Valid || ns.String == "" {
		return nil, nil
	}
	t, err := parseTime(ns.String)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func nullString(s *string) sql.NullString {
	if s == nil {
		return sql.NullString{}
	}
	return sql.NullString{String: *s, Valid: true}
}

func nullStringPtr(ns sql.NullString) *string {
	if !ns.Valid {
		return nil
	}
	v := ns.String
	return &v
}

func nullTimeString(t *time.Time) sql.NullString {
	if t == nil {
		return sql.NullString{}
	}
	return sql.NullString{String: formatTime(*t), Valid: true}
}

func (s *Store) withWriteTx(ctx context.Context, fn func(q *sqlcgen.Queries) error) error {
	return s.withWriteTxExec(ctx, func(_ *sql.Tx, q *sqlcgen.Queries) error {
		return fn(q)
	})
}

func (s *Store) withWriteTxExec(ctx context.Context, fn func(tx *sql.Tx, q *sqlcgen.Queries) error) error {
	tx, err := s.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin write tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()
	q := sqlcgen.New(tx)
	if err := fn(tx, q); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit write tx: %w", err)
	}
	return nil
}

// GetProxyConfig loads outbound proxy configuration from app_settings["proxy_config"].
// Returns an empty ProxyConfig when unset.
func (s *Store) GetProxyConfig(ctx context.Context) (domain.ProxyConfig, error) {
	row, err := s.readQ.GetAppSetting(ctx, "proxy_config")
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.ProxyConfig{}, nil
		}
		return domain.ProxyConfig{}, fmt.Errorf("get proxy_config: %w", err)
	}
	if strings.TrimSpace(row.ValueJson) == "" {
		return domain.ProxyConfig{}, nil
	}
	var cfg domain.ProxyConfig
	if err := json.Unmarshal([]byte(row.ValueJson), &cfg); err != nil {
		return domain.ProxyConfig{}, fmt.Errorf("unmarshal proxy_config: %w", err)
	}
	return cfg, nil
}

func bumpStructureVersionTx(ctx context.Context, q *sqlcgen.Queries, now time.Time) (int64, error) {
	var cur int64 = 1
	setting, err := q.GetAppSetting(ctx, "structure_version")
	if err == nil {
		parsed, parseErr := strconv.ParseInt(strings.TrimSpace(setting.ValueJson), 10, 64)
		if parseErr != nil {
			return 0, fmt.Errorf("parse structure_version %q: %w", setting.ValueJson, parseErr)
		}
		cur = parsed
	} else if !errors.Is(err, sql.ErrNoRows) {
		return 0, fmt.Errorf("read structure_version: %w", err)
	}
	next := cur + 1
	if err := q.UpsertAppSetting(ctx, sqlcgen.UpsertAppSettingParams{
		Key:       "structure_version",
		ValueJson: strconv.FormatInt(next, 10),
		UpdatedAt: formatTime(now),
	}); err != nil {
		return 0, fmt.Errorf("update structure_version: %w", err)
	}
	return next, nil
}

func isUniqueConstraintErr(err error) bool {
	var se *sqlite.Error
	if errors.As(err, &se) {
		code := se.Code()
		return code == sqlite3.SQLITE_CONSTRAINT_UNIQUE || code == sqlite3.SQLITE_CONSTRAINT_PRIMARYKEY
	}
	return false
}

func isForeignKeyConstraintErr(err error) bool {
	var se *sqlite.Error
	if errors.As(err, &se) {
		return se.Code() == sqlite3.SQLITE_CONSTRAINT_FOREIGNKEY
	}
	return false
}
