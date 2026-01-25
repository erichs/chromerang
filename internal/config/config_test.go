package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultConfig(t *testing.T) {
	cfg := DefaultConfig()

	tests := []struct {
		name     string
		got      interface{}
		expected interface{}
	}{
		{"APIBind", cfg.APIBind, "127.0.0.1:17381"},
		{"PollIntervalMinutes", cfg.PollIntervalMinutes, 10},
		{"MaxConcurrentFetches", cfg.MaxConcurrentFetches, 3},
		{"MaxIndexBytes", cfg.MaxIndexBytes, int64(1073741824)},
		{"MaxAgeDays", cfg.MaxAgeDays, 90},
		{"ChromeProfilePath", cfg.ChromeProfilePath, ""},
		{"WeightFTS", cfg.WeightFTS, 0.65},
		{"WeightVec", cfg.WeightVec, 0.25},
		{"WeightFrecency", cfg.WeightFrecency, 0.10},
		{"ModelURL", cfg.ModelURL, DefaultModelURL},
		{"ModelDownload", cfg.ModelDownload, true},
		{"EnableHTTPFetch", cfg.EnableHTTPFetch, false},
		{"EnableCacheRead", cfg.EnableCacheRead, true},
		{"FrecencyScale", cfg.FrecencyScale, 2.0},
		{"PerDomainRPS", cfg.PerDomainRPS, 1.0},
		{"ContentRefreshHours", cfg.ContentRefreshHours, 168},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.got != tt.expected {
				t.Errorf("%s = %v, want %v", tt.name, tt.got, tt.expected)
			}
		})
	}
}

func TestDefaultModelPath(t *testing.T) {
	path, err := DefaultModelPath()
	if err != nil {
		t.Fatalf("DefaultModelPath() error = %v", err)
	}
	if path == "" {
		t.Fatal("DefaultModelPath() returned empty path")
	}

	cfg := DefaultConfig()
	if cfg.ModelPath != path {
		t.Errorf("ModelPath = %q, want %q", cfg.ModelPath, path)
	}
}

func TestDefaultConfig_APIAuthTokenEmpty(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.APIAuthToken != "" {
		t.Errorf("APIAuthToken = %q, want empty string", cfg.APIAuthToken)
	}
}

func TestDataDir(t *testing.T) {
	dataDir, err := DataDir()
	if err != nil {
		t.Fatalf("DataDir() error = %v", err)
	}

	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatalf("UserHomeDir() error = %v", err)
	}

	expected := filepath.Join(home, ".chromerang")
	if dataDir != expected {
		t.Errorf("DataDir() = %q, want %q", dataDir, expected)
	}
}

func TestConfigPath(t *testing.T) {
	configPath, err := ConfigPath()
	if err != nil {
		t.Fatalf("ConfigPath() error = %v", err)
	}

	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatalf("UserHomeDir() error = %v", err)
	}

	expected := filepath.Join(home, ".chromerang", "config.json")
	if configPath != expected {
		t.Errorf("ConfigPath() = %q, want %q", configPath, expected)
	}
}

func TestDBPath(t *testing.T) {
	dbPath, err := DBPath()
	if err != nil {
		t.Fatalf("DBPath() error = %v", err)
	}

	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatalf("UserHomeDir() error = %v", err)
	}

	expected := filepath.Join(home, ".chromerang", "index.db")
	if dbPath != expected {
		t.Errorf("DBPath() = %q, want %q", dbPath, expected)
	}
}

func TestPidPath(t *testing.T) {
	pidPath, err := PidPath()
	if err != nil {
		t.Fatalf("PidPath() error = %v", err)
	}

	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatalf("UserHomeDir() error = %v", err)
	}

	expected := filepath.Join(home, ".chromerang", "daemon.pid")
	if pidPath != expected {
		t.Errorf("PidPath() = %q, want %q", pidPath, expected)
	}
}

func TestLoad_FileNotExists(t *testing.T) {
	// Load returns defaults when config doesn't exist
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	defaults := DefaultConfig()
	if cfg.APIBind != defaults.APIBind {
		t.Errorf("APIBind = %q, want default %q", cfg.APIBind, defaults.APIBind)
	}
}

func TestLoadFromPath_ValidJSON(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "config.json")

	customConfig := map[string]interface{}{
		"api_bind":              "0.0.0.0:8080",
		"poll_interval_minutes": 5,
		"api_auth_token":        "secret-token",
	}

	data, err := json.Marshal(customConfig)
	if err != nil {
		t.Fatalf("json.Marshal error = %v", err)
	}

	if err := os.WriteFile(configPath, data, 0644); err != nil {
		t.Fatalf("WriteFile error = %v", err)
	}

	cfg, err := loadFromPath(configPath)
	if err != nil {
		t.Fatalf("loadFromPath() error = %v", err)
	}

	if cfg.APIBind != "0.0.0.0:8080" {
		t.Errorf("APIBind = %q, want %q", cfg.APIBind, "0.0.0.0:8080")
	}
	if cfg.PollIntervalMinutes != 5 {
		t.Errorf("PollIntervalMinutes = %d, want %d", cfg.PollIntervalMinutes, 5)
	}
	if cfg.APIAuthToken != "secret-token" {
		t.Errorf("APIAuthToken = %q, want %q", cfg.APIAuthToken, "secret-token")
	}

	// Verify non-overridden values remain at defaults
	if cfg.MaxAgeDays != 90 {
		t.Errorf("MaxAgeDays = %d, want %d (default)", cfg.MaxAgeDays, 90)
	}
}

func TestLoadFromPath_InvalidJSON(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "config.json")

	if err := os.WriteFile(configPath, []byte("{ invalid json }"), 0644); err != nil {
		t.Fatalf("WriteFile error = %v", err)
	}

	_, err := loadFromPath(configPath)
	if err == nil {
		t.Error("loadFromPath() expected error for invalid JSON, got nil")
	}
}

func TestLoadFromPath_NotExists(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "nonexistent.json")

	cfg, err := loadFromPath(configPath)
	if err != nil {
		t.Fatalf("loadFromPath() error = %v, want nil for non-existent file", err)
	}

	defaults := DefaultConfig()
	if cfg.APIBind != defaults.APIBind {
		t.Errorf("APIBind = %q, want default %q", cfg.APIBind, defaults.APIBind)
	}
}

func TestEnsureDataDir(t *testing.T) {
	// This test uses the actual data directory
	err := EnsureDataDir()
	if err != nil {
		t.Fatalf("EnsureDataDir() error = %v", err)
	}

	dataDir, _ := DataDir()
	info, err := os.Stat(dataDir)
	if err != nil {
		t.Fatalf("os.Stat(%q) error = %v", dataDir, err)
	}
	if !info.IsDir() {
		t.Errorf("%q is not a directory", dataDir)
	}
}

// loadFromPath is a helper for testing that loads from a specific path.
func loadFromPath(path string) (*Config, error) {
	cfg := DefaultConfig()

	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil
		}
		return nil, err
	}

	if err := json.Unmarshal(data, cfg); err != nil {
		return nil, err
	}

	return cfg, nil
}
