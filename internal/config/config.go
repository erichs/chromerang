package config

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// Config holds the chromerang configuration.
type Config struct {
	APIBind              string  `json:"api_bind"`
	APIAuthToken         string  `json:"api_auth_token,omitempty"`
	PollIntervalMinutes  int     `json:"poll_interval_minutes"`
	MaxConcurrentFetches int     `json:"max_concurrent_fetches"`
	MaxIndexBytes        int64   `json:"max_index_bytes"`
	MaxAgeDays           int     `json:"max_age_days"`
	ModelName            string  `json:"model_name"`
	EnableHTTPFetch      bool    `json:"enable_http_fetch"`
	EnableCacheRead      bool    `json:"enable_cache_read"`
	FrecencyScale        float64 `json:"frecency_scale"`
	PerDomainRPS         float64 `json:"per_domain_rps"`
	ContentRefreshHours  int     `json:"content_refresh_hours"`
}

// DefaultConfig returns a Config with all default values.
func DefaultConfig() *Config {
	return &Config{
		APIBind:              "127.0.0.1:17381",
		PollIntervalMinutes:  10,
		MaxConcurrentFetches: 3,
		MaxIndexBytes:        1073741824, // 1 GB
		MaxAgeDays:           90,
		ModelName:            "all-MiniLM-L6-v2",
		EnableHTTPFetch:      false,
		EnableCacheRead:      true,
		FrecencyScale:        2.0,
		PerDomainRPS:         1.0,
		ContentRefreshHours:  168,
	}
}

// DataDir returns the chromerang data directory path.
func DataDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".chromerang"), nil
}

// ConfigPath returns the config file path.
func ConfigPath() (string, error) {
	dataDir, err := DataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dataDir, "config.json"), nil
}

// DBPath returns the database file path.
func DBPath() (string, error) {
	dataDir, err := DataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dataDir, "index.db"), nil
}

// PidPath returns the pidfile path.
func PidPath() (string, error) {
	dataDir, err := DataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dataDir, "daemon.pid"), nil
}

// Load reads the config file or returns defaults if it doesn't exist.
func Load() (*Config, error) {
	cfg := DefaultConfig()

	configPath, err := ConfigPath()
	if err != nil {
		return cfg, nil
	}

	data, err := os.ReadFile(configPath)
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

// EnsureDataDir creates the data directory if it doesn't exist.
func EnsureDataDir() error {
	dataDir, err := DataDir()
	if err != nil {
		return err
	}
	return os.MkdirAll(dataDir, 0700)
}
