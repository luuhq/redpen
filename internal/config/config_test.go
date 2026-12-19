package config

import (
	"bytes"
	"path/filepath"
	"testing"
)

func clearConfigEnv(t *testing.T) {
	t.Helper()
	t.Setenv("REDPEN_ADDR", "")
	t.Setenv("REDPEN_DB_PATH", "")
	t.Setenv("REDPEN_JJ_BIN", "")
	t.Setenv("XDG_DATA_HOME", "")
}

func TestLoadDefaults(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	clearConfigEnv(t)

	cfg, err := LoadWithOutput(nil, &bytes.Buffer{})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Addr != "127.0.0.1:9991" {
		t.Errorf("Addr = %q, want %q", cfg.Addr, "127.0.0.1:9991")
	}
	if DefaultAddr != "127.0.0.1:9991" {
		t.Errorf("DefaultAddr = %q, want %q", DefaultAddr, "127.0.0.1:9991")
	}
	wantDB := filepath.Join(home, ".local", "share", "redpen", "redpen.db")
	if cfg.DBPath != wantDB {
		t.Errorf("DBPath = %q, want %q", cfg.DBPath, wantDB)
	}
	if cfg.JJBin != DefaultJJBin {
		t.Errorf("JJBin = %q, want %q", cfg.JJBin, DefaultJJBin)
	}
}

func TestLoadXDGDataHome(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	clearConfigEnv(t)
	xdg := filepath.Join(t.TempDir(), "xdg-data")
	t.Setenv("XDG_DATA_HOME", xdg)

	cfg, err := LoadWithOutput(nil, &bytes.Buffer{})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	wantDB := filepath.Join(xdg, "redpen", "redpen.db")
	if cfg.DBPath != wantDB {
		t.Errorf("DBPath = %q, want %q", cfg.DBPath, wantDB)
	}
}

func TestLoadEnvironmentVariables(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	clearConfigEnv(t)
	t.Setenv("REDPEN_ADDR", "0.0.0.0:8080")
	t.Setenv("REDPEN_DB_PATH", "/tmp/redpen-env.db")
	t.Setenv("REDPEN_JJ_BIN", "/opt/jj")

	cfg, err := LoadWithOutput(nil, &bytes.Buffer{})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Addr != "0.0.0.0:8080" {
		t.Errorf("Addr = %q", cfg.Addr)
	}
	if cfg.DBPath != "/tmp/redpen-env.db" {
		t.Errorf("DBPath = %q", cfg.DBPath)
	}
	if cfg.JJBin != "/opt/jj" {
		t.Errorf("JJBin = %q", cfg.JJBin)
	}
}

func TestLoadFlagsOverrideEnvironment(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	clearConfigEnv(t)
	t.Setenv("REDPEN_ADDR", "0.0.0.0:8080")
	t.Setenv("REDPEN_DB_PATH", "/tmp/env.db")
	t.Setenv("REDPEN_JJ_BIN", "/opt/env-jj")

	cfg, err := LoadWithOutput([]string{
		"--addr", "127.0.0.1:7777",
		"--db", "/tmp/flag.db",
		"--jj-bin", "/usr/local/bin/jj",
	}, &bytes.Buffer{})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Addr != "127.0.0.1:7777" {
		t.Errorf("Addr = %q", cfg.Addr)
	}
	if cfg.DBPath != "/tmp/flag.db" {
		t.Errorf("DBPath = %q", cfg.DBPath)
	}
	if cfg.JJBin != "/usr/local/bin/jj" {
		t.Errorf("JJBin = %q", cfg.JJBin)
	}
}

func TestLoadErrors(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	clearConfigEnv(t)

	if _, err := LoadWithOutput([]string{"--unknown"}, &bytes.Buffer{}); err == nil {
		t.Error("unknown flag succeeded, want error")
	}
	if _, err := LoadWithOutput([]string{"serve"}, &bytes.Buffer{}); err == nil {
		t.Error("extra positional argument succeeded, want error")
	}
	if _, err := LoadWithOutput([]string{"--addr="}, &bytes.Buffer{}); err == nil {
		t.Error("empty --addr succeeded, want error")
	}
}
