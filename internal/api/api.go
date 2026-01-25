package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math"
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
const defaultMinFrecency = 0.05

// Server is the REST API server.
type Server struct {
	cfg      *config.Config
	db       *db.DB
	searcher *search.Searcher
	embedder *embed.Embedder
	server   *http.Server
	started  time.Time
	mu       sync.RWMutex

	// Rate limiting
	rateLimiter   *rateLimiter
	statsProvider StatsProvider
}

// IndexerStats captures indexing progress metrics.
type IndexerStats struct {
	PagesDiscovered int64 `json:"pages_discovered"`
	PagesIndexed    int64 `json:"pages_indexed"`
	EmbeddingErrors int64 `json:"embedding_errors"`
	CacheHits       int64 `json:"cache_hits"`
	CacheMisses     int64 `json:"cache_misses"`
	HTTPFetches     int64 `json:"http_fetches"`
}

// StatsProvider returns current indexing statistics.
type StatsProvider func() IndexerStats

// New creates a new API server.
func New(cfg *config.Config, database *db.DB, embedder *embed.Embedder, statsProvider StatsProvider) *Server {
	weightFTS := cfg.WeightFTS
	weightVec := cfg.WeightVec
	weightFrec := cfg.WeightFrecency
	if weightFTS == 0 && weightVec == 0 && weightFrec == 0 {
		weightFTS = search.DefaultWeightFTS
		weightVec = search.DefaultWeightVec
		weightFrec = search.DefaultWeightFrecency
	}
	sum := weightFTS + weightVec + weightFrec
	if sum > 0 {
		weightFTS /= sum
		weightVec /= sum
		weightFrec /= sum
	}

	searchCfg := &search.Config{
		WeightFTS:      weightFTS,
		WeightVec:      weightVec,
		WeightFrecency: weightFrec,
		FrecencyScale:  cfg.FrecencyScale,
	}

	return &Server{
		cfg:           cfg,
		db:            database,
		searcher:      search.New(database, embedder, searchCfg),
		embedder:      embedder,
		started:       time.Now(),
		rateLimiter:   newRateLimiter(120, 20), // 120 req/min, burst 20
		statsProvider: statsProvider,
	}
}

// Start starts the HTTP server.
func (s *Server) Start() error {
	mux := http.NewServeMux()
	mux.HandleFunc("/health", s.handleHealth)
	mux.HandleFunc("/stats", s.handleStats)
	mux.HandleFunc("/search", s.handleSearch)
	mux.HandleFunc("/prune", s.handlePrune)
	mux.HandleFunc("/debug/vector", s.handleVectorDebug)

	s.server = &http.Server{
		Addr:              s.cfg.APIBind,
		Handler:           s.withMiddleware(mux),
		ReadHeaderTimeout: 5 * time.Second,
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

// StatsResponse is the /stats response.
type StatsResponse struct {
	Status          string       `json:"status"`
	Version         string       `json:"version"`
	IndexSizeBytes  int64        `json:"index_size_bytes"`
	Entries         int64        `json:"entries"`
	EntriesEmbedded int64        `json:"entries_embedded"`
	VectorRows      int64        `json:"vector_rows"`
	VectorEnabled   bool         `json:"vector_enabled"`
	VectorTable     bool         `json:"vector_table"`
	VectorError     string       `json:"vector_error,omitempty"`
	LastIndexTS     int64        `json:"last_index_ts"`
	LastSyncTS      int64        `json:"last_sync_ts"`
	UptimeSeconds   int64        `json:"uptime_seconds"`
	Indexer         IndexerStats `json:"indexer"`
}

func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use GET")
		return
	}

	entries, _ := db.CountEntries(s.db)
	size, _ := db.GetIndexSize(s.db)
	lastIndexTS, _ := db.GetLastIndexTS(s.db)
	lastSyncTS, _ := db.GetLastSyncTS(s.db)
	entriesEmbedded := int64(0)
	vectorRows := int64(0)
	vectorEnabled := s.db.HasVecSupport()
	vectorTable := false
	vectorError := ""
	if vectorEnabled {
		if err := s.db.Writer().QueryRow("SELECT COUNT(*) FROM entries WHERE has_embedding = 1").Scan(&entriesEmbedded); err != nil {
			vectorError = err.Error()
		}
		if err := s.db.Writer().QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'vec_idx'").Scan(&vectorRows); err != nil {
			vectorError = err.Error()
		} else {
			vectorTable = vectorRows > 0
		}
		if vectorTable {
			if err := s.db.Writer().QueryRow("SELECT COUNT(*) FROM vec_idx").Scan(&vectorRows); err != nil {
				vectorError = err.Error()
			}
		}
	}

	stats := IndexerStats{}
	if s.statsProvider != nil {
		stats = s.statsProvider()
	}

	resp := StatsResponse{
		Status:          "ok",
		Version:         Version,
		IndexSizeBytes:  size,
		Entries:         entries,
		EntriesEmbedded: entriesEmbedded,
		VectorRows:      vectorRows,
		VectorEnabled:   vectorEnabled,
		VectorTable:     vectorTable,
		VectorError:     vectorError,
		LastIndexTS:     lastIndexTS,
		LastSyncTS:      lastSyncTS,
		UptimeSeconds:   int64(time.Since(s.started).Seconds()),
		Indexer:         stats,
	}

	s.writeJSON(w, http.StatusOK, resp)
}

// VectorDebugResponse is the /debug/vector response.
type VectorDebugResponse struct {
	Query   string              `json:"query"`
	Results []VectorDebugResult `json:"results"`
}

// VectorDebugResult is a vector search debug result.
type VectorDebugResult struct {
	RowID    int64   `json:"row_id"`
	URL      string  `json:"url"`
	Title    string  `json:"title"`
	Distance float64 `json:"distance"`
}

func (s *Server) handleVectorDebug(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use GET")
		return
	}

	query := r.URL.Query().Get("q")
	if query == "" {
		s.writeError(w, http.StatusBadRequest, "invalid_request", "missing query parameter: q")
		return
	}

	limit := 5
	if l := r.URL.Query().Get("limit"); l != "" {
		if parsed, err := strconv.Atoi(l); err == nil && parsed > 0 && parsed <= 50 {
			limit = parsed
		}
	}

	if s.embedder == nil || !s.db.HasVecSupport() {
		s.writeError(w, http.StatusBadRequest, "vector_unavailable", "vector search is not available")
		return
	}

	queryVec, err := s.embedder.Embed(query)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, "vector_error", err.Error())
		return
	}

	vecResults, err := db.SearchVec(s.db, queryVec, limit)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, "vector_error", err.Error())
		return
	}

	results := make([]VectorDebugResult, 0, len(vecResults))
	for _, vr := range vecResults {
		entry, err := db.GetEntryByID(s.db, vr.RowID)
		if err != nil || entry == nil {
			continue
		}
		results = append(results, VectorDebugResult{
			RowID:    vr.RowID,
			URL:      entry.URL,
			Title:    entry.Title,
			Distance: vr.Distance,
		})
	}

	resp := VectorDebugResponse{
		Query:   query,
		Results: results,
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
	var raw map[string]json.RawMessage
	if err := json.NewDecoder(r.Body).Decode(&raw); err != nil && err != io.EOF {
		raw = nil
	}

	hasMaxAge := false
	hasMaxBytes := false
	hasMinFrecency := false
	hasDryRun := false
	if raw != nil {
		if value, ok := raw["max_age_days"]; ok {
			_ = json.Unmarshal(value, &req.MaxAgeDays)
			hasMaxAge = true
		}
		if value, ok := raw["max_index_bytes"]; ok {
			_ = json.Unmarshal(value, &req.MaxIndexBytes)
			hasMaxBytes = true
		}
		if value, ok := raw["min_frecency"]; ok {
			_ = json.Unmarshal(value, &req.MinFrecency)
			hasMinFrecency = true
		}
		if value, ok := raw["dry_run"]; ok {
			_ = json.Unmarshal(value, &req.DryRun)
			hasDryRun = true
		}
	}

	if !hasMaxAge || req.MaxAgeDays <= 0 {
		req.MaxAgeDays = s.cfg.MaxAgeDays
	}
	if !hasMaxBytes || req.MaxIndexBytes <= 0 {
		req.MaxIndexBytes = s.cfg.MaxIndexBytes
	}
	if !hasMinFrecency {
		req.MinFrecency = defaultMinFrecency
	} else if req.MinFrecency < 0 {
		req.MinFrecency = defaultMinFrecency
	}
	if !hasDryRun {
		req.DryRun = false
	}

	sizeBefore, _ := db.GetIndexSize(s.db)

	ids, err := db.GetEntriesForPrune(s.db, req.MaxAgeDays, req.MinFrecency, s.cfg.FrecencyScale)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, "prune_error", err.Error())
		return
	}

	removedEntries := len(ids)
	if !req.DryRun && len(ids) > 0 {
		if err := db.DeleteEntries(s.db, ids); err != nil {
			s.writeError(w, http.StatusInternalServerError, "delete_error", err.Error())
			return
		}
	}

	ranVacuum := false
	sizeAfter := sizeBefore
	if !req.DryRun && removedEntries > 0 {
		if _, err := s.db.Writer().Exec("VACUUM"); err != nil {
			s.writeError(w, http.StatusInternalServerError, "prune_error", err.Error())
			return
		}
		ranVacuum = true
		sizeAfter, _ = db.GetIndexSize(s.db)
	}

	if req.DryRun && removedEntries > 0 {
		entryCount, _ := db.CountEntries(s.db)
		if entryCount > 0 {
			bytesPerEntry := float64(sizeBefore) / float64(entryCount)
			sizeAfter = sizeBefore - int64(math.Round(bytesPerEntry*float64(removedEntries)))
			if sizeAfter < 0 {
				sizeAfter = 0
			}
		}
	}

	if req.MaxIndexBytes > 0 && sizeAfter > req.MaxIndexBytes {
		if req.DryRun {
			exclude := make(map[int64]struct{}, len(ids))
			for _, id := range ids {
				exclude[id] = struct{}{}
			}
			candidates, err := db.ListEntriesByFrecency(s.db, s.cfg.FrecencyScale)
			if err != nil {
				s.writeError(w, http.StatusInternalServerError, "prune_error", err.Error())
				return
			}
			filtered := make([]db.EntryFrecency, 0, len(candidates))
			for _, entry := range candidates {
				if _, ok := exclude[entry.ID]; ok {
					continue
				}
				filtered = append(filtered, entry)
			}
			if len(filtered) > 0 {
				bytesPerEntry := float64(sizeAfter) / float64(len(filtered))
				if bytesPerEntry <= 0 {
					bytesPerEntry = 1
				}
				bytesToFree := sizeAfter - req.MaxIndexBytes
				target := int(math.Ceil(float64(bytesToFree) / bytesPerEntry))
				if target > len(filtered) {
					target = len(filtered)
				}
				if target > 0 {
					removedEntries += target
				}
			}
		} else {
			for sizeAfter > req.MaxIndexBytes {
				candidates, err := db.ListEntriesByFrecency(s.db, s.cfg.FrecencyScale)
				if err != nil {
					s.writeError(w, http.StatusInternalServerError, "prune_error", err.Error())
					return
				}
				if len(candidates) == 0 {
					break
				}
				bytesPerEntry := float64(sizeAfter) / float64(len(candidates))
				if bytesPerEntry <= 0 {
					bytesPerEntry = 1
				}
				bytesToFree := sizeAfter - req.MaxIndexBytes
				target := int(math.Ceil(float64(bytesToFree) / bytesPerEntry))
				if target < 1 {
					target = 1
				}
				if target > len(candidates) {
					target = len(candidates)
				}
				sizeIDs := make([]int64, 0, target)
				for i := 0; i < target; i++ {
					sizeIDs = append(sizeIDs, candidates[i].ID)
				}
				if err := db.DeleteEntries(s.db, sizeIDs); err != nil {
					s.writeError(w, http.StatusInternalServerError, "delete_error", err.Error())
					return
				}
				removedEntries += len(sizeIDs)
				if _, err := s.db.Writer().Exec("VACUUM"); err != nil {
					s.writeError(w, http.StatusInternalServerError, "prune_error", err.Error())
					return
				}
				ranVacuum = true
				sizeAfter, _ = db.GetIndexSize(s.db)
				if target == len(candidates) {
					break
				}
			}
		}
	}

	reclaimed := sizeBefore - sizeAfter
	if reclaimed < 0 {
		reclaimed = 0
	}

	resp := PruneResponse{
		RemovedEntries: int64(removedEntries),
		ReclaimedBytes: reclaimed,
		RanVacuum:      ranVacuum,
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
	if err := json.NewEncoder(w).Encode(data); err != nil {
		log.Printf("failed to write JSON response: %v", err)
	}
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
