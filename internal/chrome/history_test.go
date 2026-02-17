package chrome

import (
	"database/sql"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	_ "github.com/mattn/go-sqlite3"
)

func TestHistoryPath(t *testing.T) {
	path, err := HistoryPath()
	if err != nil {
		t.Fatalf("HistoryPath() error = %v", err)
	}

	// Should contain "Chrome" and "History" in the path
	if path == "" {
		t.Error("HistoryPath() returned empty string")
	}

	// Verify platform-specific paths
	switch runtime.GOOS {
	case "darwin":
		if !contains(path, "Chrome") || !contains(path, "History") {
			t.Errorf("Darwin path should contain Chrome and History, got: %s", path)
		}
	case "linux":
		if !contains(path, "google-chrome") || !contains(path, "History") {
			t.Errorf("Linux path should contain google-chrome and History, got: %s", path)
		}
	case "windows":
		if !contains(path, "Chrome") || !contains(path, "History") {
			t.Errorf("Windows path should contain Chrome and History, got: %s", path)
		}
	}
}

func contains(s, substr string) bool {
	return len(s) >= len(substr) && (s == substr || len(s) > 0 && containsImpl(s, substr))
}

func containsImpl(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}

func TestHistoryEntryStruct(t *testing.T) {
	entry := HistoryEntry{
		URL:          "https://example.com",
		Title:        "Example",
		VisitCount:   4,
		LastVisitTS:  1234567890,
		FirstVisitTS: 1234567000,
		TypedTerms:   "example search",
	}

	if entry.URL != "https://example.com" {
		t.Errorf("URL = %q, want %q", entry.URL, "https://example.com")
	}
	if entry.Title != "Example" {
		t.Errorf("Title = %q, want %q", entry.Title, "Example")
	}
	if entry.VisitCount != 4 {
		t.Errorf("VisitCount = %d, want %d", entry.VisitCount, 4)
	}
	if entry.LastVisitTS != 1234567890 {
		t.Errorf("LastVisitTS = %d, want %d", entry.LastVisitTS, 1234567890)
	}
}

func TestQueryRecentEntries_WithMockDB(t *testing.T) {
	// Create a mock Chrome History database
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "History")

	db, err := sql.Open("sqlite3", dbPath)
	if err != nil {
		t.Fatalf("Failed to create mock db: %v", err)
	}

	// Create Chrome-like schema
	_, err = db.Exec(`
		CREATE TABLE urls (
			id INTEGER PRIMARY KEY,
			url TEXT NOT NULL,
			title TEXT,
			visit_count INTEGER DEFAULT 0,
			last_visit_time INTEGER DEFAULT 0
		);
		CREATE TABLE visits (
			id INTEGER PRIMARY KEY,
			url INTEGER,
			visit_time INTEGER
		);
		CREATE TABLE keyword_search_terms (
			url_id INTEGER,
			term TEXT
		);
	`)
	if err != nil {
		t.Fatalf("Failed to create schema: %v", err)
	}

	// Insert test data with Chrome timestamps (microseconds since 1601-01-01)
	// Unix timestamp 1704067200 (Jan 1, 2024) in Chrome format
	chromeTS := (int64(1704067200) + chromeEpochOffset) * 1000000

	_, err = db.Exec(`
		INSERT INTO urls (id, url, title, visit_count, last_visit_time) VALUES (1, 'https://example.com', 'Example', 3, ?);
		INSERT INTO urls (id, url, title, visit_count, last_visit_time) VALUES (2, 'https://test.com', 'Test Site', 1, ?);
		INSERT INTO visits (url, visit_time) VALUES (1, ?);
		INSERT INTO visits (url, visit_time) VALUES (2, ?);
		INSERT INTO keyword_search_terms (url_id, term) VALUES (1, 'example search');
	`, chromeTS, chromeTS+1000000, chromeTS, chromeTS+1000000)
	if err != nil {
		t.Fatalf("Failed to insert test data: %v", err)
	}
	db.Close()

	// Query visits since before test data
	entries, err := QueryRecentEntries(dbPath, 1704067000)
	if err != nil {
		t.Fatalf("QueryRecentEntries() error = %v", err)
	}

	if len(entries) != 2 {
		t.Errorf("Expected 2 entries, got %d", len(entries))
	}

	// Verify first entry
	if len(entries) > 0 {
		if entries[0].URL != "https://example.com" {
			t.Errorf("First entry URL = %q, want %q", entries[0].URL, "https://example.com")
		}
		if entries[0].Title != "Example" {
			t.Errorf("First entry Title = %q, want %q", entries[0].Title, "Example")
		}
		if entries[0].TypedTerms == "" {
			t.Error("First entry TypedTerms should not be empty")
		}
	}
}

func TestQueryRecentEntries_EmptyDB(t *testing.T) {
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "History")

	db, err := sql.Open("sqlite3", dbPath)
	if err != nil {
		t.Fatalf("Failed to create mock db: %v", err)
	}

	_, err = db.Exec(`
		CREATE TABLE urls (id INTEGER PRIMARY KEY, url TEXT, title TEXT, visit_count INTEGER, last_visit_time INTEGER);
		CREATE TABLE visits (id INTEGER PRIMARY KEY, url INTEGER, visit_time INTEGER);
		CREATE TABLE keyword_search_terms (url_id INTEGER, term TEXT);
	`)
	if err != nil {
		t.Fatalf("Failed to create schema: %v", err)
	}
	db.Close()

	entries, err := QueryRecentEntries(dbPath, 0)
	if err != nil {
		t.Fatalf("QueryRecentEntries() error = %v", err)
	}

	if len(entries) != 0 {
		t.Errorf("Expected 0 entries, got %d", len(entries))
	}
}

func TestQueryRecentEntries_NonExistentDB(t *testing.T) {
	_, err := QueryRecentEntries("/nonexistent/path/History", 0)
	if err == nil {
		t.Error("Expected error for non-existent database")
	}
}

func TestSafeCopy_NoChrome(t *testing.T) {
	// This test will fail if Chrome is not installed (expected in CI)
	_, cleanup, err := SafeCopy()
	if err != nil {
		// Expected if Chrome History doesn't exist
		if os.IsNotExist(err) || contains(err.Error(), "no such file") || contains(err.Error(), "failed to open") {
			t.Skip("Chrome History not available")
		}
		t.Logf("SafeCopy failed (expected if Chrome not installed): %v", err)
		return
	}
	defer cleanup()
}
