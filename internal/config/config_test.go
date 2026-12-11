package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestConfigPathHonorsXDGConfigHome(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)

	path, err := ConfigPath()
	if err != nil {
		t.Fatalf("ConfigPath: %v", err)
	}
	want := filepath.Join(dir, "peony", "config.json")
	if path != want {
		t.Fatalf("ConfigPath() = %q, want %q", path, want)
	}
}

func TestLoadMissingFileReturnsDefaults(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.SettleDuration != DefaultSettleDuration.String() {
		t.Fatalf("SettleDuration = %q, want %q", cfg.SettleDuration, DefaultSettleDuration)
	}
}

func TestSaveAndLoadRoundTrip(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	want := Config{Editor: "vim", SettleDuration: "2h30m0s"}
	if err := Save(want); err != nil {
		t.Fatalf("Save: %v", err)
	}

	got, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got != want {
		t.Fatalf("Load() = %+v, want %+v", got, want)
	}
}

func TestNormalizeAndSettleDurationFallbacks(t *testing.T) {
	for _, value := range []string{"", "not-a-duration", "0s", "-1h"} {
		cfg := Normalize(Config{SettleDuration: value})
		if cfg.SettleDuration != DefaultSettleDuration.String() {
			t.Fatalf("Normalize(%q) = %q, want default", value, cfg.SettleDuration)
		}
		if got := SettleDuration(cfg); got != DefaultSettleDuration {
			t.Fatalf("SettleDuration(%q) = %s, want default", value, got)
		}
	}

	cfg := Normalize(Config{Editor: "  vim  ", SettleDuration: " 45m "})
	if cfg.Editor != "vim" || cfg.SettleDuration != "45m0s" {
		t.Fatalf("Normalize() = %+v, want trimmed vim/45m0s", cfg)
	}
	if got := SettleDuration(cfg); got != 45*time.Minute {
		t.Fatalf("SettleDuration() = %s, want 45m", got)
	}
}

func TestInvalidConfigFileFallsBackToDefaults(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	path := filepath.Join(dir, "peony", "config.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(path, []byte("{not json"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	cfg, err := Load()
	if err == nil {
		t.Fatal("Load() error = nil, want parse error")
	}
	if cfg.SettleDuration != DefaultSettleDuration.String() {
		t.Fatalf("fallback SettleDuration = %q, want default", cfg.SettleDuration)
	}
}
