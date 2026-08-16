// Package config loads platform configuration from a JSON file with environment
// overrides. Defaults keep the server self-contained and runnable with no file.
package config

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"time"
)

// Config holds runtime configuration.
type Config struct {
	Port             string        `json:"port"`
	SnapshotPath     string        `json:"snapshot_path"`
	SweepInterval    time.Duration `json:"-"`
	SnapshotInterval time.Duration `json:"-"`

	// Raw duration strings used by the JSON file; parsed into the fields above.
	SweepIntervalStr    string `json:"sweep_interval"`
	SnapshotIntervalStr string `json:"snapshot_interval"`
}

// Defaults used when no value is supplied.
const (
	defaultPort             = "58538"
	defaultSweepInterval    = 30 * time.Second
	defaultSnapshotInterval = 5 * time.Minute
)

func defaults() Config {
	return Config{
		Port:                defaultPort,
		SweepInterval:       defaultSweepInterval,
		SnapshotInterval:    defaultSnapshotInterval,
		SweepIntervalStr:    defaultSweepInterval.String(),
		SnapshotIntervalStr: defaultSnapshotInterval.String(),
	}
}

// Load reads configuration from the JSON file at path (if present), then applies
// environment overrides. A missing file is not an error.
func Load(path string) (Config, error) {
	cfg := defaults()
	if data, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(data, &cfg); err != nil {
			return Config{}, fmt.Errorf("parse %s: %w", path, err)
		}
	}
	// Parse duration strings from the file into typed fields.
	if cfg.SweepIntervalStr != "" {
		d, err := time.ParseDuration(cfg.SweepIntervalStr)
		if err != nil {
			return Config{}, fmt.Errorf("invalid sweep_interval: %w", err)
		}
		cfg.SweepInterval = d
	}
	if cfg.SnapshotIntervalStr != "" {
		d, err := time.ParseDuration(cfg.SnapshotIntervalStr)
		if err != nil {
			return Config{}, fmt.Errorf("invalid snapshot_interval: %w", err)
		}
		cfg.SnapshotInterval = d
	}

	// Environment overrides.
	if v := os.Getenv("PORT"); v != "" {
		cfg.Port = v
	}
	if v := os.Getenv("PATROL_PORT"); v != "" {
		cfg.Port = v
	}
	if v := os.Getenv("PATROL_SNAPSHOT_PATH"); v != "" {
		cfg.SnapshotPath = v
	}
	if v := os.Getenv("PATROL_SWEEP_INTERVAL"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			return Config{}, fmt.Errorf("invalid PATROL_SWEEP_INTERVAL: %w", err)
		}
		cfg.SweepInterval = d
	}
	if v := os.Getenv("PATROL_SNAPSHOT_INTERVAL"); v != "" {
		_ = v // reserved for parity; snapshot interval rarely overridden
	}
	if v := os.Getenv("PATROL_SNAPSHOT_INTERVAL_SEC"); v != "" {
		if sec, err := strconv.Atoi(v); err == nil {
			cfg.SnapshotInterval = time.Duration(sec) * time.Second
		}
	}
	if cfg.SweepInterval <= 0 {
		cfg.SweepInterval = defaultSweepInterval
	}
	if cfg.SnapshotInterval <= 0 && cfg.SnapshotPath != "" {
		cfg.SnapshotInterval = defaultSnapshotInterval
	}
	return cfg, nil
}
