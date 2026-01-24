package cache

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

// Reader reads from Chrome's Simple Cache.
type Reader struct {
	cachePath string
}

// CachePath returns the platform-specific Chrome Cache path.
func CachePath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}

	var path string
	switch runtime.GOOS {
	case "darwin":
		path = filepath.Join(home, "Library", "Application Support", "Google", "Chrome", "Default", "Cache", "Cache_Data")
	case "linux":
		path = filepath.Join(home, ".config", "google-chrome", "Default", "Cache", "Cache_Data")
	case "windows":
		localAppData := os.Getenv("LOCALAPPDATA")
		if localAppData == "" {
			localAppData = filepath.Join(home, "AppData", "Local")
		}
		path = filepath.Join(localAppData, "Google", "Chrome", "User Data", "Default", "Cache", "Cache_Data")
	default:
		return "", fmt.Errorf("unsupported platform: %s", runtime.GOOS)
	}

	return path, nil
}

// New creates a new cache Reader.
func New(cachePath string) (*Reader, error) {
	if _, err := os.Stat(cachePath); os.IsNotExist(err) {
		return nil, fmt.Errorf("cache path does not exist: %s", cachePath)
	}
	return &Reader{cachePath: cachePath}, nil
}

// NewDefault creates a Reader for the default Chrome cache path.
func NewDefault() (*Reader, error) {
	path, err := CachePath()
	if err != nil {
		return nil, err
	}
	return New(path)
}

// Get retrieves the response body for a URL from the cache.
// Returns nil, nil if the URL is not in the cache.
func (r *Reader) Get(url string) ([]byte, error) {
	hash := hashKey(url)

	// Try to find the entry file
	entryPath := filepath.Join(r.cachePath, hash+"_0")
	if _, err := os.Stat(entryPath); os.IsNotExist(err) {
		// Also try without the _0 suffix
		entryPath = filepath.Join(r.cachePath, hash)
		if _, err := os.Stat(entryPath); os.IsNotExist(err) {
			return nil, nil // Cache miss
		}
	}

	entry, err := parseEntry(entryPath)
	if err != nil {
		return nil, nil // Parse error, treat as cache miss
	}

	return entry.Body, nil
}
