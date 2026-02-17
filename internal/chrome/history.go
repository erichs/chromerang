package chrome

import (
	"database/sql"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

// Chrome epoch offset: microseconds between 1601-01-01 and 1970-01-01
const chromeEpochOffset = 11644473600

// HistoryPath returns the platform-specific Chrome History database path.
func HistoryPath() (string, error) {
	return HistoryPathForProfile("")
}

// HistoryPathForProfile returns the Chrome History path for a profile directory or file path.
func HistoryPathForProfile(profilePath string) (string, error) {
	if profilePath != "" {
		if strings.HasSuffix(profilePath, string(os.PathSeparator)+"History") || filepath.Base(profilePath) == "History" {
			return profilePath, nil
		}
		return filepath.Join(profilePath, "History"), nil
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}

	var path string
	switch runtime.GOOS {
	case "darwin":
		path = filepath.Join(home, "Library", "Application Support", "Google", "Chrome", "Default", "History")
	case "linux":
		path = filepath.Join(home, ".config", "google-chrome", "Default", "History")
	case "windows":
		localAppData := os.Getenv("LOCALAPPDATA")
		if localAppData == "" {
			localAppData = filepath.Join(home, "AppData", "Local")
		}
		path = filepath.Join(localAppData, "Google", "Chrome", "User Data", "Default", "History")
	default:
		return "", fmt.Errorf("unsupported platform: %s", runtime.GOOS)
	}

	return path, nil
}

// SafeCopy copies the Chrome History database to a temp file.
// Returns the temp path and a cleanup function.
func SafeCopy() (string, func(), error) {
	return SafeCopyForProfile("")
}

// SafeCopyForProfile copies the Chrome History database for a profile to a temp file.
func SafeCopyForProfile(profilePath string) (string, func(), error) {
	srcPath, err := HistoryPathForProfile(profilePath)
	if err != nil {
		return "", nil, err
	}

	// Create temp file
	tmpFile, err := os.CreateTemp("", fmt.Sprintf("History_copy_%d_*", time.Now().UnixNano()))
	if err != nil {
		return "", nil, fmt.Errorf("failed to create temp file: %w", err)
	}
	tmpPath := tmpFile.Name()

	// Copy the file
	// #nosec G304 -- srcPath is the Chrome History path derived from the OS profile.
	src, err := os.Open(srcPath)
	if err != nil {
		_ = tmpFile.Close()
		_ = os.Remove(tmpPath)
		return "", nil, fmt.Errorf("failed to open Chrome History: %w", err)
	}
	defer src.Close()

	if _, err := io.Copy(tmpFile, src); err != nil {
		_ = tmpFile.Close()
		_ = os.Remove(tmpPath)
		return "", nil, fmt.Errorf("failed to copy History: %w", err)
	}
	_ = tmpFile.Close()

	cleanup := func() {
		_ = os.Remove(tmpPath)
	}

	return tmpPath, cleanup, nil
}

// QueryRecentEntries queries recent history entries from a Chrome History database copy.
// sinceTS is a Unix timestamp; entries with last_visit_time after this time are returned.
func QueryRecentEntries(dbPath string, sinceTS int64) ([]HistoryEntry, error) {
	// Convert Unix timestamp to Chrome timestamp (microseconds since 1601)
	chromeSinceTS := (sinceTS + chromeEpochOffset) * 1000000

	// Open in read-only mode
	db, err := sql.Open("sqlite3", fmt.Sprintf("file:%s?mode=ro", dbPath))
	if err != nil {
		return nil, fmt.Errorf("failed to open database: %w", err)
	}
	defer db.Close()

	rows, err := db.Query(`
		SELECT
			urls.url,
			urls.title,
			urls.visit_count,
			urls.last_visit_time,
			COALESCE((SELECT MIN(visit_time) FROM visits WHERE visits.url = urls.id), urls.last_visit_time) AS first_visit_time,
			COALESCE((SELECT GROUP_CONCAT(term, ' ') FROM keyword_search_terms WHERE keyword_search_terms.url_id = urls.id), '') AS typed_terms
		FROM urls
		WHERE urls.last_visit_time > ?
		ORDER BY urls.last_visit_time ASC`,
		chromeSinceTS)
	if err != nil {
		if strings.Contains(err.Error(), "no such table: keyword_search_terms") {
			rows, err = db.Query(`
				SELECT
					urls.url,
					urls.title,
					urls.visit_count,
					urls.last_visit_time,
					COALESCE((SELECT MIN(visit_time) FROM visits WHERE visits.url = urls.id), urls.last_visit_time) AS first_visit_time,
					'' AS typed_terms
				FROM urls
				WHERE urls.last_visit_time > ?
				ORDER BY urls.last_visit_time ASC`,
				chromeSinceTS)
		}
	}
	if err != nil {
		return nil, fmt.Errorf("failed to query history entries: %w", err)
	}
	defer rows.Close()

	var entries []HistoryEntry
	for rows.Next() {
		var entry HistoryEntry
		var lastChromeTS int64
		var firstChromeTS int64

		if err := rows.Scan(&entry.URL, &entry.Title, &entry.VisitCount, &lastChromeTS, &firstChromeTS, &entry.TypedTerms); err != nil {
			return nil, fmt.Errorf("failed to scan row: %w", err)
		}

		entry.LastVisitTS = (lastChromeTS / 1000000) - chromeEpochOffset
		entry.FirstVisitTS = (firstChromeTS / 1000000) - chromeEpochOffset
		if entry.FirstVisitTS == 0 {
			entry.FirstVisitTS = entry.LastVisitTS
		}

		entries = append(entries, entry)
	}

	return entries, rows.Err()
}

// GetRecentEntries is a convenience function that safely copies and queries.
func GetRecentEntries(sinceTS int64) ([]HistoryEntry, error) {
	return GetRecentEntriesForProfile(sinceTS, "")
}

// GetRecentEntriesForProfile safely copies and queries a Chrome profile.
func GetRecentEntriesForProfile(sinceTS int64, profilePath string) ([]HistoryEntry, error) {
	tmpPath, cleanup, err := SafeCopyForProfile(profilePath)
	if err != nil {
		return nil, err
	}
	defer cleanup()

	return QueryRecentEntries(tmpPath, sinceTS)
}
