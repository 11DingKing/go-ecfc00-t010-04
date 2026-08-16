package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLoadDefaults(t *testing.T) {
	cfg, err := Load(filepath.Join(t.TempDir(), "missing.json"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Port != "58538" {
		t.Fatalf("expected default port 58538, got %s", cfg.Port)
	}
	if cfg.SweepInterval != 30*time.Second {
		t.Fatalf("expected 30s sweep, got %v", cfg.SweepInterval)
	}
}

func TestLoadFromFileAndEnv(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	content := `{"port":"9090","sweep_interval":"10s","snapshot_path":"` + dir + `/state.json","snapshot_interval":"2s"}`
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATROL_PORT", "7070") // env overrides file
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Port != "7070" {
		t.Fatalf("env should override file: got %s", cfg.Port)
	}
	if cfg.SweepInterval != 10*time.Second {
		t.Fatalf("expected 10s from file, got %v", cfg.SweepInterval)
	}
	if cfg.SnapshotInterval != 2*time.Second {
		t.Fatalf("expected 2s snapshot, got %v", cfg.SnapshotInterval)
	}
	if cfg.SnapshotPath != dir+"/state.json" {
		t.Fatalf("unexpected snapshot path %s", cfg.SnapshotPath)
	}
}

func TestLoadInvalidDuration(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	os.WriteFile(path, []byte(`{"sweep_interval":"not-a-duration"}`), 0o644)
	if _, err := Load(path); err == nil {
		t.Fatal("expected error for invalid duration")
	}
}
