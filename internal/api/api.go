package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/erichs/chromerang/internal/config"
	"github.com/erichs/chromerang/internal/db"
	"github.com/erichs/chromerang/internal/embed"
	"github.com/erichs/chromerang/internal/search"
)

const Version = "0.1.0"

// Server is the REST API server.
type Server struct {
	cfg      *config.Config
	db       *db.DB
	searcher *search.Searcher
	server   *http.Server
	mu       sync.RWMutex

	// Rate limiting
	rateLimiter *rateLimiter
}

// New creates a new API server.
func New(cfg *config.Config, database *db.DB, embedder *embed.Embedder) *Server {
	searchCfg := &search.Config{
		WeightFTS:     0.55,
		WeightVec:     0.30,
		WeightFrecency: 0.15,
		FrecencyScale: cfg.FrecencyScale,
	}

	return &Server{
		cfg:         cfg,
		db:          database,
		searcher:    search.New(database, embedder, searchCfg),
		rateLimiter: newRateLimiter(120, 20), // 120 req/min, burst 20
	}
}

// Start starts the HTTP server.
func (s *Server) Start() error {
	mux := http.NewServeMux()
	mux.HandleFunc("/health", s.handleHealth)
	mux.HandleFunc("/search", s.handleSearch)
	mux.HandleFunc("/prune", s.handlePrune)

	s.server = &http.Server{
		Addr:    s.cfg.APIBind,
		Handler: s.withMiddleware(mux),
	}

	return s.server.ListenAndServe()
}

// Stop gracefully stops the server.
func (s *Server) Stop(ctx context.Context) error {
	if s.server == nil {
		return nil
	}
	return s.server.Shutdown(ctx)
}

func (s *Server) withMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Auth check
		if s.cfg.APIAuthToken != "" {
			token := r.Header.Get("Authorization")
			if token != "Bearer "+s.cfg.APIAuthToken {
				s.writeError(w, http.StatusUnauthorized, "unauthorized", "invalid or missing auth token")
				return
			}
		}

		// Rate limiting
		if !s.rateLimiter.allow() {
			w.Header().Set("Retry-After", "60")
			w.Header().Set("X-RateLimit-Limit", "120")
			w.Header().Set("X-RateLimit-Remaining", "0")
			s.writeError(w, http.StatusTooManyRequests, "rate_limited", "too many requests")
			return
		}

		next.ServeHTTP(w, r)
	})
}

// HealthResponse is the /health response.
type HealthResponse struct {
	Status         string `json:"status"`
	Version        string `json:"version"`
	IndexSizeBytes int64  `json:"index_size_bytes"`
	Entries        int64  `json:"entries"`
	LastIndexTS    int64  `json:"last_index_ts"`
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use GET")
		return
	}

	entries, _ := db.CountEntries(s.db)
	size, _ := db.GetIndexSize(s.db)
	lastTS, _ := db.GetLastIndexTS(s.db)

	resp := HealthResponse{
		Status:         "ok",
		Version:        Version,
		IndexSizeBytes: size,
		Entries:        entries,
		LastIndexTS:    lastTS,
	}

	s.writeJSON(w, http.StatusOK, resp)
}

// SearchResponse is the /search response.
type SearchResponse struct {
	Query   string         `json:"query"`
	Results []SearchResult `json:"results"`
}

// SearchResult is a single search result.
type SearchResult struct {
	URL         string  `json:"url"`
	Title       string  `json:"title"`
	Snippet     string  `json:"snippet"`
	Score       float64 `json:"score"`
	FTSScore    float64 `json:"fts_score"`
	VecScore    float64 `json:"vec_score"`
	Frecency    float64 `json:"frecency"`
	LastVisitTS int64   `json:"last_visit_ts"`
}

func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use GET")
		return
	}

	query := r.URL.Query().Get("q")
	if query == "" {
		s.writeError(w, http.StatusBadRequest, "invalid_request", "missing query parameter: q")
		return
	}

	limit := 20
	if l := r.URL.Query().Get("limit"); l != "" {
		if parsed, err := strconv.Atoi(l); err == nil && parsed > 0 && parsed <= 100 {
			limit = parsed
		}
	}

	format := r.URL.Query().Get("format")
	if format == "" {
		format = "json"
	}

	results, err := s.searcher.Search(r.Context(), query, limit)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, "search_error", err.Error())
		return
	}

	if format == "human" {
		s.writeHumanResults(w, query, results)
		return
	}

	resp := SearchResponse{
		Query:   query,
		Results: make([]SearchResult, len(results)),
	}
	for i, r := range results {
		resp.Results[i] = SearchResult{
			URL:         r.URL,
			Title:       r.Title,
			Snippet:     r.Snippet,
			Score:       r.Score,
			FTSScore:    r.FTSScore,
			VecScore:    r.VecScore,
			Frecency:    r.Frecency,
			LastVisitTS: r.LastVisitTS,
		}
	}

	s.writeJSON(w, http.StatusOK, resp)
}

func (s *Server) writeHumanResults(w http.ResponseWriter, query string, results []search.Result) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)

	fmt.Fprintf(w, "Chromerang results for %q (%d)\n\n", query, len(results))
	for _, r := range results {
		fmt.Fprintf(w, "%s\n", r.Title)
		fmt.Fprintf(w, "%s\n", r.URL)
		fmt.Fprintf(w, "%s\n", r.Snippet)
		fmt.Fprintf(w, "score=%.3f fts=%.2f vec=%.2f frec=%.2f\n\n", r.Score, r.FTSScore, r.VecScore, r.Frecency)
	}
}

// PruneRequest is the /prune request body.
type PruneRequest struct {
	MaxAgeDays    int     `json:"max_age_days"`
	MaxIndexBytes int64   `json:"max_index_bytes"`
	MinFrecency   float64 `json:"min_frecency"`
	DryRun        bool    `json:"dry_run"`
}

// PruneResponse is the /prune response.
type PruneResponse struct {
	RemovedEntries int64 `json:"removed_entries"`
	ReclaimedBytes int64 `json:"reclaimed_bytes"`
	RanVacuum      bool  `json:"ran_vacuum"`
}

func (s *Server) handlePrune(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use POST")
		return
	}

	var req PruneRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		// Use defaults
		req = PruneRequest{
			MaxAgeDays:    90,
			MaxIndexBytes: 1073741824,
			MinFrecency:   0.05,
		}
	}

	if req.MaxAgeDays == 0 {
		req.MaxAgeDays = 90
	}

	sizeBefore, _ := db.GetIndexSize(s.db)

	ids, err := db.GetEntriesForPrune(s.db, req.MaxAgeDays, req.MinFrecency)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, "prune_error", err.Error())
		return
	}

	if !req.DryRun && len(ids) > 0 {
		if err := db.DeleteEntries(s.db, ids); err != nil {
			s.writeError(w, http.StatusInternalServerError, "delete_error", err.Error())
			return
		}

		// Run vacuum
		s.db.Writer().Exec("VACUUM")
	}

	sizeAfter, _ := db.GetIndexSize(s.db)
	reclaimed := sizeBefore - sizeAfter
	if reclaimed < 0 {
		reclaimed = 0
	}

	resp := PruneResponse{
		RemovedEntries: int64(len(ids)),
		ReclaimedBytes: reclaimed,
		RanVacuum:      !req.DryRun && len(ids) > 0,
	}

	s.writeJSON(w, http.StatusOK, resp)
}

// ErrorResponse is the error response format.
type ErrorResponse struct {
	Error ErrorDetail `json:"error"`
}

// ErrorDetail contains error details.
type ErrorDetail struct {
	Code    string                 `json:"code"`
	Message string                 `json:"message"`
	Details map[string]interface{} `json:"details"`
}

func (s *Server) writeError(w http.ResponseWriter, status int, code, message string) {
	resp := ErrorResponse{
		Error: ErrorDetail{
			Code:    code,
			Message: message,
			Details: map[string]interface{}{},
		},
	}
	s.writeJSON(w, status, resp)
}

func (s *Server) writeJSON(w http.ResponseWriter, status int, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(data)
}

// Simple token bucket rate limiter
type rateLimiter struct {
	mu       sync.Mutex
	tokens   int
	max      int
	lastFill time.Time
	rate     int // tokens per minute
}

func newRateLimiter(ratePerMinute, burst int) *rateLimiter {
	return &rateLimiter{
		tokens:   burst,
		max:      burst,
		rate:     ratePerMinute,
		lastFill: time.Now(),
	}
}

func (rl *rateLimiter) allow() bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	// Refill tokens
	now := time.Now()
	elapsed := now.Sub(rl.lastFill).Minutes()
	refill := int(elapsed * float64(rl.rate))
	if refill > 0 {
		rl.tokens = min(rl.max, rl.tokens+refill)
		rl.lastFill = now
	}

	if rl.tokens > 0 {
		rl.tokens--
		return true
	}
	return false
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
