package cache

import (
	"os"
	"path/filepath"
	"testing"
)

func TestHashKey(t *testing.T) {
	tests := []struct {
		url  string
		want string // We just check format, not exact value
	}{
		{"https://example.com", ""},
		{"https://test.com/path?query=1", ""},
		{"http://localhost:8080", ""},
	}

	for _, tt := range tests {
		t.Run(tt.url, func(t *testing.T) {
			result := hashKey(tt.url)

			// Should return a 16-char hex + "_0" suffix
			if len(result) != 18 {
				t.Errorf("hashKey(%q) length = %d, want 18", tt.url, len(result))
			}

			if result[len(result)-2:] != "_0" {
				t.Errorf("hashKey(%q) should end with '_0', got %q", tt.url, result[len(result)-2:])
			}
		})
	}
}

func TestHashKeyDeterministic(t *testing.T) {
	url := "https://example.com/test"
	hash1 := hashKey(url)
	hash2 := hashKey(url)

	if hash1 != hash2 {
		t.Errorf("hashKey should be deterministic: got %q and %q", hash1, hash2)
	}
}

func TestHashKeyDifferentInputs(t *testing.T) {
	url1 := "https://example.com/page1"
	url2 := "https://example.com/page2"

	hash1 := hashKey(url1)
	hash2 := hashKey(url2)

	if hash1 == hash2 {
		t.Errorf("Different URLs should have different hashes")
	}
}

func TestEntryStruct(t *testing.T) {
	entry := &Entry{
		Key:     "https://example.com",
		Headers: map[string]string{"Content-Type": "text/html"},
		Body:    []byte("<html>test</html>"),
	}

	if entry.Key != "https://example.com" {
		t.Errorf("Key = %q, want %q", entry.Key, "https://example.com")
	}

	if entry.Headers["Content-Type"] != "text/html" {
		t.Errorf("Headers[Content-Type] = %q, want %q", entry.Headers["Content-Type"], "text/html")
	}

	if string(entry.Body) != "<html>test</html>" {
		t.Errorf("Body = %q, want %q", string(entry.Body), "<html>test</html>")
	}
}

func TestParseEntry_TooSmall(t *testing.T) {
	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "small_entry")

	// Create a file that's too small
	if err := os.WriteFile(path, []byte("small"), 0644); err != nil {
		t.Fatalf("Failed to create test file: %v", err)
	}

	_, err := parseEntry(path)
	if err == nil {
		t.Error("Expected error for file too small")
	}
}

func TestParseEntry_NonExistent(t *testing.T) {
	_, err := parseEntry("/nonexistent/cache/entry")
	if err == nil {
		t.Error("Expected error for non-existent file")
	}
}

func TestExtractBodyHeuristic_NoBody(t *testing.T) {
	// Data without HTTP header pattern
	data := []byte("random binary data without headers")
	entry, err := extractBodyHeuristic(data)

	if err != nil {
		t.Fatalf("extractBodyHeuristic() error = %v", err)
	}

	if entry.Body != nil && len(entry.Body) > 0 {
		t.Errorf("Expected empty body, got %d bytes", len(entry.Body))
	}
}

func TestExtractBodyHeuristic_WithBody(t *testing.T) {
	// Simulate HTTP response with body
	data := []byte("HTTP/1.1 200 OK\r\nContent-Type: text/html\r\n\r\n<html>body content</html>")
	entry, err := extractBodyHeuristic(data)

	if err != nil {
		t.Fatalf("extractBodyHeuristic() error = %v", err)
	}

	if entry.Body == nil {
		t.Fatal("Expected non-nil body")
	}

	if string(entry.Body) != "<html>body content</html>" {
		t.Errorf("Body = %q, want %q", string(entry.Body), "<html>body content</html>")
	}
}

func TestExtractBodyFromStreams_Empty(t *testing.T) {
	body, err := extractBodyFromStreams([]byte{})
	if err != nil {
		t.Fatalf("extractBodyFromStreams() error = %v", err)
	}
	if body != nil {
		t.Errorf("Expected nil body for empty data")
	}
}

func TestExtractBodyFromStreams_TooShort(t *testing.T) {
	body, err := extractBodyFromStreams([]byte{1, 2, 3, 4})
	if err != nil {
		t.Fatalf("extractBodyFromStreams() error = %v", err)
	}
	if body != nil {
		t.Errorf("Expected nil body for short data")
	}
}

func TestExtractBodyFromStreams_WithContent(t *testing.T) {
	// Simulate stream data with headers and body
	data := []byte("Some header data\r\n\r\nThis is the body content")
	body, err := extractBodyFromStreams(data)

	if err != nil {
		t.Fatalf("extractBodyFromStreams() error = %v", err)
	}

	if body == nil {
		t.Fatal("Expected non-nil body")
	}

	expectedBody := "This is the body content"
	if string(body) != expectedBody {
		t.Errorf("Body = %q, want %q", string(body), expectedBody)
	}
}

func TestCachePath(t *testing.T) {
	path, err := CachePath()
	if err != nil {
		t.Fatalf("CachePath() error = %v", err)
	}

	if path == "" {
		t.Error("CachePath() returned empty string")
	}

	// Should contain Cache
	if !contains(path, "Cache") {
		t.Errorf("Path should contain 'Cache', got: %s", path)
	}
}

func contains(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}

func TestReaderGet_NonExistentCache(t *testing.T) {
	tmpDir := t.TempDir()

	// Create a cache directory
	cacheDir := filepath.Join(tmpDir, "Cache_Data")
	if err := os.MkdirAll(cacheDir, 0755); err != nil {
		t.Fatalf("Failed to create cache dir: %v", err)
	}

	reader, err := New(cacheDir)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	// Should return nil for non-existent URL
	content, err := reader.Get("https://example.com")
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if content != nil {
		t.Errorf("Expected nil content for non-existent cache, got: %d bytes", len(content))
	}
}

func TestNew_NonExistentPath(t *testing.T) {
	_, err := New("/nonexistent/cache/path")
	if err == nil {
		t.Error("Expected error for non-existent path")
	}
}

func TestNew_ValidPath(t *testing.T) {
	tmpDir := t.TempDir()

	reader, err := New(tmpDir)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if reader == nil {
		t.Error("New() returned nil reader")
	}
}
