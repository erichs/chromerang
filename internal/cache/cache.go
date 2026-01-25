package cache

import (
	"encoding/binary"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

// Reader reads from Chrome's Simple Cache.
type Reader struct {
	cachePath string
	indexOnce sync.Once
	index     map[string]string
	indexErr  error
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
			filepath.Join(home, "Library", "Caches", "Google", "Chrome", profileName, "Cache", "Cache_Data"),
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
	resolved := resolveCacheDataDir(cachePath)
	return &Reader{cachePath: resolved}, nil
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
			return New(resolveCacheDataDir(candidate))
		}
	}
	return nil, fmt.Errorf("cache path does not exist: %s", paths[0])
}

// Get retrieves the response body for a URL from the cache.
// Returns nil, nil if the URL is not in the cache.
func (r *Reader) Get(url string) ([]byte, error) {
	if err := r.ensureIndex(); err == nil {
		if path, ok := r.index[url]; ok {
			entry, err := parseEntry(path)
			if err == nil && entry != nil {
				return entry.Body, nil
			}
		}
	}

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

func (r *Reader) ensureIndex() error {
	r.indexOnce.Do(func() {
		r.index = make(map[string]string)
		entries, err := os.ReadDir(r.cachePath)
		if err != nil {
			r.indexErr = err
			return
		}
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			name := entry.Name()
			if !strings.HasSuffix(name, "_0") {
				continue
			}
			path := filepath.Join(r.cachePath, name)
			key, err := readCacheKey(path)
			if err != nil || key == "" {
				continue
			}
			resourceURL := extractResourceURL(key)
			if resourceURL == "" {
				continue
			}
			if _, exists := r.index[resourceURL]; !exists {
				r.index[resourceURL] = path
			}
		}
		log.Printf("cache index loaded: %d entries", len(r.index))
	})

	return r.indexErr
}

func resolveCacheDataDir(path string) string {
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		return path
	}
	cacheData := filepath.Join(path, "Cache_Data")
	if info, err := os.Stat(cacheData); err == nil && info.IsDir() {
		return cacheData
	}
	return path
}

func readCacheKey(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()

	header := make([]byte, 20)
	if _, err := io.ReadFull(file, header); err != nil {
		return "", err
	}
	keyLen := int(binary.LittleEndian.Uint32(header[12:16]))
	if keyLen <= 0 || keyLen > 8192 {
		return "", fmt.Errorf("invalid key length")
	}
	keyBytes := make([]byte, keyLen)
	if _, err := io.ReadFull(file, keyBytes); err != nil {
		return "", err
	}
	return strings.TrimRight(string(keyBytes), "\x00"), nil
}

func extractResourceURL(key string) string {
	fields := strings.Fields(key)
	for i := len(fields) - 1; i >= 0; i-- {
		field := fields[i]
		if strings.HasPrefix(field, "http://") || strings.HasPrefix(field, "https://") {
			return field
		}
	}
	return ""
}
