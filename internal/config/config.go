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
	ChromeProfilePath    string  `json:"chrome_profile_path"`
	WeightFTS            float64 `json:"weight_fts"`
	WeightVec            float64 `json:"weight_vec"`
	WeightFrecency       float64 `json:"weight_frecency"`
	ModelPath            string  `json:"model_path"`
	ModelURL             string  `json:"model_url"`
	ModelDownload        bool    `json:"model_download"`
	EnableHTTPFetch      bool    `json:"enable_http_fetch"`
	EnableCacheRead      bool    `json:"enable_cache_read"`
	FrecencyScale        float64 `json:"frecency_scale"`
	PerDomainRPS         float64 `json:"per_domain_rps"`
	ContentRefreshHours  int     `json:"content_refresh_hours"`
}

const (
	// DefaultModelFilename is the default GGUF model file.
	DefaultModelFilename = "bge-small-en-v1.5-q4_k_m.gguf"
	// DefaultModelURL is the default download URL for the GGUF model file.
	DefaultModelURL = "https://huggingface.co/CompendiumLabs/bge-small-en-v1.5-gguf/resolve/main/bge-small-en-v1.5-q4_k_m.gguf"
)

// DefaultConfig returns a Config with all default values.
func DefaultConfig() *Config {
	modelPath, _ := DefaultModelPath()
	return &Config{
		APIBind:              "127.0.0.1:17381",
		PollIntervalMinutes:  10,
		MaxConcurrentFetches: 3,
		MaxIndexBytes:        1073741824, // 1 GB
		MaxAgeDays:           90,
		ChromeProfilePath:    "",
		WeightFTS:            0.65,
		WeightVec:            0.25,
		WeightFrecency:       0.10,
		ModelPath:            modelPath,
		ModelURL:             DefaultModelURL,
		ModelDownload:        true,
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

// DefaultModelPath returns the default model location under the data directory.
func DefaultModelPath() (string, error) {
	dataDir, err := DataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dataDir, "models", DefaultModelFilename), nil
}

// ResolveModelPath returns the configured model path or the default path.
func ResolveModelPath(cfg *Config) string {
	if cfg == nil {
		return ""
	}
	if cfg.ModelPath != "" {
		return cfg.ModelPath
	}
	path, err := DefaultModelPath()
	if err != nil {
		return ""
	}
	return path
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

	// #nosec G304 -- config path is derived from the user's home directory.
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
