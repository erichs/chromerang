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

// QueryRecentVisits queries recent visits from a Chrome History database copy.
// sinceTS is a Unix timestamp; visits after this time are returned.
func QueryRecentVisits(dbPath string, sinceTS int64) ([]Visit, error) {
	// Convert Unix timestamp to Chrome timestamp (microseconds since 1601)
	chromeSinceTS := (sinceTS + chromeEpochOffset) * 1000000

	// Open in read-only mode
	db, err := sql.Open("sqlite3", fmt.Sprintf("file:%s?mode=ro", dbPath))
	if err != nil {
		return nil, fmt.Errorf("failed to open database: %w", err)
	}
	defer db.Close()

	rows, err := db.Query(`
		SELECT urls.url, urls.title, visits.visit_time
		FROM urls
		JOIN visits ON urls.id = visits.url
		WHERE visits.visit_time > ?
		ORDER BY visits.visit_time ASC`,
		chromeSinceTS)
	if err != nil {
		return nil, fmt.Errorf("failed to query visits: %w", err)
	}
	defer rows.Close()

	var visits []Visit
	for rows.Next() {
		var url, title string
		var chromeTS int64

		if err := rows.Scan(&url, &title, &chromeTS); err != nil {
			return nil, fmt.Errorf("failed to scan row: %w", err)
		}

		// Convert Chrome timestamp to Unix timestamp
		unixTS := (chromeTS / 1000000) - chromeEpochOffset

		visits = append(visits, Visit{
			URL:       url,
			Title:     title,
			VisitedTS: unixTS,
		})
	}

	return visits, rows.Err()
}

// GetRecentVisits is a convenience function that safely copies and queries.
func GetRecentVisits(sinceTS int64) ([]Visit, error) {
	return GetRecentVisitsForProfile(sinceTS, "")
}

// GetRecentVisitsForProfile safely copies and queries a Chrome profile.
func GetRecentVisitsForProfile(sinceTS int64, profilePath string) ([]Visit, error) {
	tmpPath, cleanup, err := SafeCopyForProfile(profilePath)
	if err != nil {
		return nil, err
	}
	defer cleanup()

	return QueryRecentVisits(tmpPath, sinceTS)
}
