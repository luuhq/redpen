// Package db provides SQLite persistence for Redpen repositories, comment
// threads, and comments.
package db

import (
	"database/sql"
	_ "embed"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"redpen/internal/repoinfo"
)

//go:embed schema.sql
var schemaSQL string

// Store wraps a SQLite database connection and provides the Redpen data
// access methods.
type Store struct {
	*sql.DB
}

// DB is an alias for Store, for callers that prefer a shorter name.
type DB = Store

// New wraps an existing database handle in a Store.
func New(database *sql.DB) *Store {
	return &Store{DB: database}
}

// Open opens (creating if necessary) the SQLite database at path, enables
// WAL mode, foreign keys, and a busy timeout, and applies the embedded
// schema. Parent directories are created automatically.
func Open(path string) (*Store, error) {
	database, err := OpenDB(path)
	if err != nil {
		return nil, err
	}
	return New(database), nil
}

// OpenDB opens the SQLite database at path and returns the raw *sql.DB.
func OpenDB(path string) (*sql.DB, error) {
	if strings.TrimSpace(path) == "" {
		return nil, fmt.Errorf("database path must not be empty")
	}

	absPath, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve database path %q: %w", path, err)
	}
	if err := os.MkdirAll(filepath.Dir(absPath), 0o755); err != nil {
		return nil, fmt.Errorf("create database directory: %w", err)
	}

	database, err := sql.Open("sqlite", dataSourceName(absPath))
	if err != nil {
		return nil, fmt.Errorf("open sqlite database: %w", err)
	}

	// Keep a single connection so connection-scoped pragmas always apply.
	// WAL still allows other Redpen processes (for example `redpen mcp`) to
	// access the same database concurrently.
	database.SetMaxOpenConns(1)
	database.SetMaxIdleConns(1)

	if err := database.Ping(); err != nil {
		_ = database.Close()
		return nil, fmt.Errorf("connect to sqlite database: %w", err)
	}

	pragmas := []string{
		"PRAGMA journal_mode = WAL;",
		"PRAGMA foreign_keys = ON;",
		"PRAGMA busy_timeout = 5000;",
	}
	for _, pragma := range pragmas {
		if _, err := database.Exec(pragma); err != nil {
			_ = database.Close()
			return nil, fmt.Errorf("apply %q: %w", pragma, err)
		}
	}

	if _, err := database.Exec(schemaSQL); err != nil {
		_ = database.Close()
		return nil, fmt.Errorf("apply database schema: %w", err)
	}
	if err := migrateSchema(database); err != nil {
		_ = database.Close()
		return nil, fmt.Errorf("migrate database schema: %w", err)
	}

	return database, nil
}

// migrateSchema upgrades databases created by older Redpen versions in place.
func migrateSchema(database *sql.DB) error {
	columns, err := tableColumnSet(database, "repositories")
	if err != nil {
		return err
	}
	if !columns["shared_repo_path"] {
		if _, err := database.Exec(`ALTER TABLE repositories ADD COLUMN shared_repo_path TEXT NOT NULL DEFAULT ''`); err != nil {
			return fmt.Errorf("add repositories.shared_repo_path: %w", err)
		}
	}
	if !columns["workspace_name"] {
		if _, err := database.Exec(`ALTER TABLE repositories ADD COLUMN workspace_name TEXT NOT NULL DEFAULT ''`); err != nil {
			return fmt.Errorf("add repositories.workspace_name: %w", err)
		}
	}
	if err := backfillSharedRepoPaths(database); err != nil {
		return err
	}
	if _, err := database.Exec(`CREATE INDEX IF NOT EXISTS idx_repositories_shared_repo ON repositories(shared_repo_path)`); err != nil {
		return fmt.Errorf("create repositories.shared_repo_path index: %w", err)
	}
	return nil
}

// backfillSharedRepoPaths populates shared_repo_path for legacy rows. When
// the registered path is a real jj workspace, resolve its .jj/repo pointer so
// separately registered workspaces of the same repository group together.
func backfillSharedRepoPaths(database *sql.DB) error {
	rows, err := database.Query(`SELECT id, path FROM repositories WHERE TRIM(shared_repo_path) = ''`)
	if err != nil {
		return fmt.Errorf("list repositories needing shared path backfill: %w", err)
	}
	type legacyRepo struct {
		id   string
		path string
	}
	var legacy []legacyRepo
	for rows.Next() {
		var repo legacyRepo
		if err := rows.Scan(&repo.id, &repo.path); err != nil {
			rows.Close()
			return fmt.Errorf("scan repository needing shared path backfill: %w", err)
		}
		legacy = append(legacy, repo)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("iterate repositories needing shared path backfill: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close repositories needing shared path backfill: %w", err)
	}

	for _, repo := range legacy {
		sharedPath := repo.path
		if resolved, err := repoinfo.SharedRepoPath(repo.path); err == nil && resolved != "" {
			sharedPath = resolved
		}
		if _, err := database.Exec(`UPDATE repositories SET shared_repo_path = ? WHERE id = ?`, sharedPath, repo.id); err != nil {
			return fmt.Errorf("backfill repositories.shared_repo_path for %s: %w", repo.id, err)
		}
	}
	return nil
}

func tableColumnSet(database *sql.DB, table string) (map[string]bool, error) {
	rows, err := database.Query("PRAGMA table_info(" + table + ")")
	if err != nil {
		return nil, fmt.Errorf("inspect %s columns: %w", table, err)
	}
	defer rows.Close()

	columns := make(map[string]bool)
	for rows.Next() {
		var (
			cid        int
			name       string
			columnType string
			notNull    int
			defaultVal any
			primaryKey int
		)
		if err := rows.Scan(&cid, &name, &columnType, &notNull, &defaultVal, &primaryKey); err != nil {
			return nil, fmt.Errorf("scan %s column: %w", table, err)
		}
		columns[name] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate %s columns: %w", table, err)
	}
	return columns, nil
}

func dataSourceName(absPath string) string {
	u := &url.URL{Scheme: "file", Path: filepath.ToSlash(absPath)}
	query := u.Query()
	// Apply pragmas to every connection the driver opens, in addition to the
	// explicit statements in OpenDB.
	query.Add("_pragma", "journal_mode(WAL)")
	query.Add("_pragma", "foreign_keys(ON)")
	query.Add("_pragma", "busy_timeout(5000)")
	u.RawQuery = query.Encode()
	return u.String()
}

func nowString() string {
	return time.Now().UTC().Format(time.RFC3339Nano)
}
