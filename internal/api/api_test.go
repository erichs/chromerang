package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/erichs/chromerang/internal/config"
)

func TestVersion(t *testing.T) {
	if Version == "" {
		t.Error("Version should not be empty")
	}
}

func TestHealthResponseStruct(t *testing.T) {
	resp := HealthResponse{
		Status:         "ok",
		Version:        Version,
		IndexSizeBytes: 1024,
		Entries:        100,
		LastIndexTS:    1704067200,
	}

	if resp.Status != "ok" {
		t.Errorf("Status = %q, want %q", resp.Status, "ok")
	}
	if resp.Entries != 100 {
		t.Errorf("Entries = %d, want %d", resp.Entries, 100)
	}
}

func TestSearchResponseStruct(t *testing.T) {
	resp := SearchResponse{
		Query: "test",
		Results: []SearchResult{
			{
				URL:      "https://example.com",
				Title:    "Example",
				Snippet:  "...test...",
				Score:    0.85,
				FTSScore: 0.9,
				VecScore: 0.8,
				Frecency: 0.75,
			},
		},
	}

	if resp.Query != "test" {
		t.Errorf("Query = %q, want %q", resp.Query, "test")
	}
	if len(resp.Results) != 1 {
		t.Errorf("Results length = %d, want %d", len(resp.Results), 1)
	}
}

func TestSearchResultStruct(t *testing.T) {
	r := SearchResult{
		URL:         "https://example.com/page",
		Title:       "Test Page",
		Snippet:     "...content...",
		Score:       0.92,
		FTSScore:    0.95,
		VecScore:    0.88,
		Frecency:    0.80,
		LastVisitTS: 1704067200,
	}

	if r.URL != "https://example.com/page" {
		t.Errorf("URL = %q, want %q", r.URL, "https://example.com/page")
	}
	if r.Score != 0.92 {
		t.Errorf("Score = %v, want %v", r.Score, 0.92)
	}
}

func TestPruneRequestStruct(t *testing.T) {
	req := PruneRequest{
		MaxAgeDays:    60,
		MaxIndexBytes: 500000000,
		MinFrecency:   0.1,
		DryRun:        true,
	}

	if req.MaxAgeDays != 60 {
		t.Errorf("MaxAgeDays = %d, want %d", req.MaxAgeDays, 60)
	}
	if !req.DryRun {
		t.Error("DryRun should be true")
	}
}

func TestPruneResponseStruct(t *testing.T) {
	resp := PruneResponse{
		RemovedEntries: 50,
		ReclaimedBytes: 10240,
		RanVacuum:      true,
	}

	if resp.RemovedEntries != 50 {
		t.Errorf("RemovedEntries = %d, want %d", resp.RemovedEntries, 50)
	}
	if !resp.RanVacuum {
		t.Error("RanVacuum should be true")
	}
}

func TestErrorResponseStruct(t *testing.T) {
	resp := ErrorResponse{
		Error: ErrorDetail{
			Code:    "test_error",
			Message: "Test error message",
			Details: map[string]interface{}{"field": "value"},
		},
	}

	if resp.Error.Code != "test_error" {
		t.Errorf("Error.Code = %q, want %q", resp.Error.Code, "test_error")
	}
	if resp.Error.Message != "Test error message" {
		t.Errorf("Error.Message = %q, want %q", resp.Error.Message, "Test error message")
	}
}

func TestRateLimiter(t *testing.T) {
	rl := newRateLimiter(120, 5)

	// Should allow burst requests
	for i := 0; i < 5; i++ {
		if !rl.allow() {
			t.Errorf("Request %d should be allowed", i+1)
		}
	}

	// Next request should be denied
	if rl.allow() {
		t.Error("Request after burst exhausted should be denied")
	}
}

func TestRateLimiterRefill(t *testing.T) {
	rl := newRateLimiter(60, 2) // 1 per second

	// Exhaust tokens
	rl.allow()
	rl.allow()

	// Should be denied
	if rl.allow() {
		t.Error("Should be denied after burst exhausted")
	}

	// Manually advance time
	rl.lastFill = time.Now().Add(-2 * time.Minute)

	// Should be allowed after refill
	if !rl.allow() {
		t.Error("Should be allowed after time-based refill")
	}
}

func TestMinFunc(t *testing.T) {
	tests := []struct {
		a, b, want int
	}{
		{1, 2, 1},
		{2, 1, 1},
		{5, 5, 5},
		{-1, 0, -1},
		{0, -1, -1},
	}

	for _, tt := range tests {
		got := min(tt.a, tt.b)
		if got != tt.want {
			t.Errorf("min(%d, %d) = %d, want %d", tt.a, tt.b, got, tt.want)
		}
	}
}

func TestNewServer(t *testing.T) {
	cfg := config.DefaultConfig()
	s := New(cfg, nil, nil, nil)

	if s == nil {
		t.Fatal("New() returned nil")
	}
	if s.cfg != cfg {
		t.Error("Server config not set correctly")
	}
	if s.rateLimiter == nil {
		t.Error("Rate limiter should be initialized")
	}
}

func TestHealthEndpoint_WrongMethod(t *testing.T) {
	cfg := config.DefaultConfig()
	s := New(cfg, nil, nil, nil)

	req := httptest.NewRequest(http.MethodPost, "/health", nil)
	w := httptest.NewRecorder()

	s.handleHealth(w, req)

	if w.Code != http.StatusMethodNotAllowed {
		t.Errorf("Status = %d, want %d", w.Code, http.StatusMethodNotAllowed)
	}
}

func TestSearchEndpoint_MissingQuery(t *testing.T) {
	cfg := config.DefaultConfig()
	s := New(cfg, nil, nil, nil)

	req := httptest.NewRequest(http.MethodGet, "/search", nil)
	w := httptest.NewRecorder()

	s.handleSearch(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("Status = %d, want %d", w.Code, http.StatusBadRequest)
	}

	var resp ErrorResponse
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("Failed to decode response: %v", err)
	}

	if resp.Error.Code != "invalid_request" {
		t.Errorf("Error.Code = %q, want %q", resp.Error.Code, "invalid_request")
	}
}

func TestSearchEndpoint_WrongMethod(t *testing.T) {
	cfg := config.DefaultConfig()
	s := New(cfg, nil, nil, nil)

	req := httptest.NewRequest(http.MethodPost, "/search", nil)
	w := httptest.NewRecorder()

	s.handleSearch(w, req)

	if w.Code != http.StatusMethodNotAllowed {
		t.Errorf("Status = %d, want %d", w.Code, http.StatusMethodNotAllowed)
	}
}

func TestPruneEndpoint_WrongMethod(t *testing.T) {
	cfg := config.DefaultConfig()
	s := New(cfg, nil, nil, nil)

	req := httptest.NewRequest(http.MethodGet, "/prune", nil)
	w := httptest.NewRecorder()

	s.handlePrune(w, req)

	if w.Code != http.StatusMethodNotAllowed {
		t.Errorf("Status = %d, want %d", w.Code, http.StatusMethodNotAllowed)
	}
}

func TestMiddleware_AuthCheck(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.APIAuthToken = "secret-token"
	s := New(cfg, nil, nil, nil)

	handler := s.withMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	// Without token
	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Errorf("Without token: Status = %d, want %d", w.Code, http.StatusUnauthorized)
	}

	// With wrong token
	req = httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set("Authorization", "Bearer wrong-token")
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Errorf("Wrong token: Status = %d, want %d", w.Code, http.StatusUnauthorized)
	}

	// With correct token
	req = httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set("Authorization", "Bearer secret-token")
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("Correct token: Status = %d, want %d", w.Code, http.StatusOK)
	}
}

func TestMiddleware_NoAuth(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.APIAuthToken = ""
	s := New(cfg, nil, nil, nil)

	handler := s.withMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("Status = %d, want %d", w.Code, http.StatusOK)
	}
}

func TestWriteError(t *testing.T) {
	cfg := config.DefaultConfig()
	s := New(cfg, nil, nil, nil)

	w := httptest.NewRecorder()
	s.writeError(w, http.StatusBadRequest, "test_code", "test message")

	if w.Code != http.StatusBadRequest {
		t.Errorf("Status = %d, want %d", w.Code, http.StatusBadRequest)
	}

	contentType := w.Header().Get("Content-Type")
	if !strings.Contains(contentType, "application/json") {
		t.Errorf("Content-Type = %q, want application/json", contentType)
	}

	var resp ErrorResponse
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("Failed to decode response: %v", err)
	}

	if resp.Error.Code != "test_code" {
		t.Errorf("Error.Code = %q, want %q", resp.Error.Code, "test_code")
	}
}

func TestWriteJSON(t *testing.T) {
	cfg := config.DefaultConfig()
	s := New(cfg, nil, nil, nil)

	w := httptest.NewRecorder()
	data := map[string]string{"key": "value"}
	s.writeJSON(w, http.StatusOK, data)

	if w.Code != http.StatusOK {
		t.Errorf("Status = %d, want %d", w.Code, http.StatusOK)
	}

	contentType := w.Header().Get("Content-Type")
	if !strings.Contains(contentType, "application/json") {
		t.Errorf("Content-Type = %q, want application/json", contentType)
	}

	var resp map[string]string
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("Failed to decode response: %v", err)
	}

	if resp["key"] != "value" {
		t.Errorf("Response key = %q, want %q", resp["key"], "value")
	}
}
