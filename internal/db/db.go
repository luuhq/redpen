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

	return database, nil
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
