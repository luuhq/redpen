// Package config loads the Redpen server configuration from command-line
// flags and environment variables.
package config

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	// DefaultAddr is the address the Redpen HTTP server listens on by default.
	DefaultAddr = "127.0.0.1:9991"
	// DefaultJJBin is the jj executable used by default.
	DefaultJJBin = "jj"

	envAddr   = "REDPEN_ADDR"
	envDBPath = "REDPEN_DB_PATH"
	envJJBin  = "REDPEN_JJ_BIN"
)

// Config holds the runtime configuration for Redpen.
type Config struct {
	// Addr is the host:port the HTTP server binds to.
	Addr string
	// DBPath is the filesystem path of the SQLite database.
	DBPath string
	// JJBin is the path or name of the jj executable.
	JJBin string
}

// Load parses configuration from args (typically os.Args[1:]), applying
// environment variables as defaults and built-in defaults as the final
// fallback. Flags take precedence over environment variables, which take
// precedence over built-in defaults.
func Load(args []string) (*Config, error) {
	return load(args, os.Stderr)
}

// LoadWithOutput behaves like Load but writes flag errors to output. It is
// primarily useful for tests that want to keep flag parsing quiet.
func LoadWithOutput(args []string, output io.Writer) (*Config, error) {
	return load(args, output)
}

func load(args []string, output io.Writer) (*Config, error) {
	defaultDBPath, err := DefaultDBPath()
	if err != nil {
		return nil, err
	}

	cfg := &Config{
		Addr:   envOr(envAddr, DefaultAddr),
		DBPath: envOr(envDBPath, defaultDBPath),
		JJBin:  envOr(envJJBin, DefaultJJBin),
	}

	fs := flag.NewFlagSet("redpen", flag.ContinueOnError)
	fs.SetOutput(output)
	fs.StringVar(&cfg.Addr, "addr", cfg.Addr, "HTTP listen address (env REDPEN_ADDR)")
	fs.StringVar(&cfg.DBPath, "db", cfg.DBPath, "path to the SQLite database (env REDPEN_DB_PATH)")
	fs.StringVar(&cfg.JJBin, "jj-bin", cfg.JJBin, "path to the jj executable (env REDPEN_JJ_BIN)")

	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if fs.NArg() > 0 {
		return nil, fmt.Errorf("unexpected arguments: %s", strings.Join(fs.Args(), " "))
	}

	cfg.Addr = strings.TrimSpace(cfg.Addr)
	cfg.DBPath = strings.TrimSpace(cfg.DBPath)
	cfg.JJBin = strings.TrimSpace(cfg.JJBin)
	if cfg.Addr == "" {
		return nil, fmt.Errorf("addr must not be empty")
	}
	if cfg.DBPath == "" {
		return nil, fmt.Errorf("db path must not be empty")
	}
	if cfg.JJBin == "" {
		return nil, fmt.Errorf("jj binary must not be empty")
	}

	return cfg, nil
}

// DefaultDBPath returns the default SQLite database path. It honours
// XDG_DATA_HOME and falls back to ~/.local/share/redpen/redpen.db.
func DefaultDBPath() (string, error) {
	if xdg := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); xdg != "" {
		return filepath.Join(xdg, "redpen", "redpen.db"), nil
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("determine home directory: %w", err)
	}
	if home == "" {
		return "", fmt.Errorf("determine home directory: empty result")
	}
	return filepath.Join(home, ".local", "share", "redpen", "redpen.db"), nil
}

func envOr(key, fallback string) string {
	if value, ok := os.LookupEnv(key); ok && strings.TrimSpace(value) != "" {
		return value
	}
	return fallback
}
