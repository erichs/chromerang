package cache

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Reader reads from Chrome's Simple Cache.
type Reader struct {
	cachePath string
}

// CachePath returns the platform-specific Chrome Cache path.
func CachePath() (string, error) {
	candidates, err := CachePathCandidates("")
	if err != nil {
		return "", err
	}
	return candidates[0], nil
}

// CachePathCandidates returns candidate cache paths for a profile.
func CachePathCandidates(profilePath string) ([]string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}

	profileName := "Default"
	if profilePath != "" {
		profileDir := profilePath
		if strings.HasSuffix(profilePath, string(os.PathSeparator)+"History") || filepath.Base(profilePath) == "History" {
			profileDir = filepath.Dir(profilePath)
		}
		if base := filepath.Base(profileDir); base != "" {
			profileName = base
		}
	}

	var paths []string
	switch runtime.GOOS {
	case "darwin":
		paths = []string{
			filepath.Join(home, "Library", "Application Support", "Google", "Chrome", profileName, "Cache", "Cache_Data"),
			filepath.Join(home, "Library", "Caches", "Google", "Chrome", profileName, "Cache"),
			filepath.Join(home, "Library", "Caches", "Google", "Chrome", profileName, "Cache_Data"),
		}
	case "linux":
		paths = []string{
			filepath.Join(home, ".config", "google-chrome", profileName, "Cache", "Cache_Data"),
		}
	case "windows":
		localAppData := os.Getenv("LOCALAPPDATA")
		if localAppData == "" {
			localAppData = filepath.Join(home, "AppData", "Local")
		}
		paths = []string{
			filepath.Join(localAppData, "Google", "Chrome", "User Data", profileName, "Cache", "Cache_Data"),
		}
	default:
		return nil, fmt.Errorf("unsupported platform: %s", runtime.GOOS)
	}

	return paths, nil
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
	return NewFromProfilePath("")
}

// NewFromProfilePath creates a Reader using a Chrome profile path.
func NewFromProfilePath(profilePath string) (*Reader, error) {
	paths, err := CachePathCandidates(profilePath)
	if err != nil {
		return nil, err
	}
	for _, candidate := range paths {
		if _, err := os.Stat(candidate); err == nil {
			return New(candidate)
		}
	}
	return nil, fmt.Errorf("cache path does not exist: %s", paths[0])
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
