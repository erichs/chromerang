package search

import (
	"context"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/erichs/chromerang/internal/db"
	"github.com/erichs/chromerang/internal/embed"
	"github.com/erichs/chromerang/internal/urlutil"
)

// Weights for hybrid scoring
const (
	DefaultWeightFTS      = 0.65
	DefaultWeightVec      = 0.25
	DefaultWeightFrecency = 0.10
	DefaultFrecencyScale  = 2.0
)

// Config holds search configuration.
type Config struct {
	WeightFTS      float64
	WeightVec      float64
	WeightFrecency float64
	FrecencyScale  float64
}

// DefaultConfig returns default search configuration.
func DefaultConfig() *Config {
	return &Config{
		WeightFTS:      DefaultWeightFTS,
		WeightVec:      DefaultWeightVec,
		WeightFrecency: DefaultWeightFrecency,
		FrecencyScale:  DefaultFrecencyScale,
	}
}

// Result represents a search result.
type Result struct {
	URL         string
	Title       string
	Snippet     string
	Score       float64
	FTSScore    float64
	VecScore    float64
	Frecency    float64
	LastVisitTS int64
}

// Searcher performs hybrid search.
type Searcher struct {
	db       *db.DB
	embedder *embed.Embedder
	cfg      *Config
}

// New creates a new Searcher.
func New(database *db.DB, embedder *embed.Embedder, cfg *Config) *Searcher {
	if cfg == nil {
		cfg = DefaultConfig()
	}
	return &Searcher{
		db:       database,
		embedder: embedder,
		cfg:      cfg,
	}
}

// Search performs a hybrid search and returns ranked results.
func (s *Searcher) Search(ctx context.Context, query string, limit int) ([]Result, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}

	// Run FTS and vector searches in parallel
	ftsResults := make(chan map[int64]*ftsCandidate)
	vecResults := make(chan map[int64]*vecCandidate)
	ftsErr := make(chan error, 1)
	vecErr := make(chan error, 1)

	// FTS search
	go func() {
		results, err := s.searchFTS(query, limit*3)
		if err != nil {
			ftsErr <- err
			ftsResults <- nil
			return
		}
		ftsErr <- nil
		ftsResults <- results
	}()

	// Vector search (if embedder available)
	go func() {
		if s.embedder == nil || !s.db.HasVecSupport() {
			vecErr <- nil
			vecResults <- nil
			return
		}
		results, err := s.searchVec(query, limit*3)
		if err != nil {
			vecErr <- err
			vecResults <- nil
			return
		}
		vecErr <- nil
		vecResults <- results
	}()

	// Collect results
	fts := <-ftsResults
	if err := <-ftsErr; err != nil {
		return nil, err
	}

	vec := <-vecResults
	if err := <-vecErr; err != nil {
		// Vector error is not fatal, continue with FTS only
		vec = nil
	}

	// Merge and score candidates
	results := s.mergeAndScore(fts, vec, limit)

	return results, nil
}

type ftsCandidate struct {
	id         int64
	url        string
	title      string
	snippet    string
	bm25       float64
	lastVisit  int64
	visitCount int
}

type vecCandidate struct {
	id       int64
	distance float64
}

func (s *Searcher) searchFTS(query string, limit int) (map[int64]*ftsCandidate, error) {
	// Search FTS5 with BM25 scoring
	// bm25(fts_idx, 2.0, 1.0) weights title higher than body
	rows, err := s.db.Reader().Query(`
		SELECT
			e.id, e.url, e.title,
			e.body,
			bm25(fts_idx, 2.0, 1.0) as score,
			e.last_visit_ts, e.visit_count
		FROM fts_idx
		JOIN entries e ON fts_idx.rowid = e.id
		WHERE fts_idx MATCH ?
		ORDER BY score
		LIMIT ?`,
		query, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	results := make(map[int64]*ftsCandidate)
	for rows.Next() {
		var c ftsCandidate
		var body string
		if err := rows.Scan(&c.id, &c.url, &c.title, &body, &c.bm25, &c.lastVisit, &c.visitCount); err != nil {
			return nil, err
		}
		c.snippet = snippetFromBody(body)
		results[c.id] = &c
	}

	return results, rows.Err()
}

func snippetFromBody(body string) string {
	if body == "" {
		return ""
	}
	trimmed := strings.Join(strings.Fields(body), " ")
	const maxLen = 200
	if len(trimmed) <= maxLen {
		return trimmed
	}
	return trimmed[:maxLen] + "..."
}

func (s *Searcher) searchVec(query string, limit int) (map[int64]*vecCandidate, error) {
	// Generate query embedding
	queryVec, err := s.embedder.Embed(query)
	if err != nil {
		return nil, err
	}

	// Search vector index
	vecResults, err := db.SearchVec(s.db, queryVec, limit)
	if err != nil {
		return nil, err
	}

	results := make(map[int64]*vecCandidate)
	for _, r := range vecResults {
		results[r.RowID] = &vecCandidate{
			id:       r.RowID,
			distance: r.Distance,
		}
	}

	return results, nil
}

func (s *Searcher) mergeAndScore(fts map[int64]*ftsCandidate, vec map[int64]*vecCandidate, limit int) []Result {
	// Collect all candidate IDs
	candidates := make(map[int64]bool)
	for id := range fts {
		candidates[id] = true
	}
	for id := range vec {
		candidates[id] = true
	}

	ftsMin, ftsMax, hasFTS := ftsRange(fts)
	vecMin, vecMax, hasVec := vecRange(vec)

	// Calculate normalized scores and final score
	now := time.Now().Unix()
	var results []Result

	for id := range candidates {
		var result Result

		// Get FTS score
		var ftsNorm float64
		var snippet string
		var lastVisit int64
		var visitCount int

		if fc, ok := fts[id]; ok {
			// Normalize BM25 into [0,1] per-query (more negative = better match).
			if hasFTS && ftsMax > ftsMin {
				ftsNorm = (ftsMax - fc.bm25) / (ftsMax - ftsMin)
			} else {
				ftsNorm = 1.0
			}
			result.URL = fc.url
			result.Title = fc.title
			snippet = fc.snippet
			lastVisit = fc.lastVisit
			visitCount = fc.visitCount
		}

		// Get vector score
		var vecNorm float64
		if vc, ok := vec[id]; ok {
			// Normalize distances into [0,1] per-query (lower distance = better).
			if hasVec && vecMax > vecMin {
				vecNorm = (vecMax - vc.distance) / (vecMax - vecMin)
			} else {
				vecNorm = 1.0
			}
			vecNorm = math.Max(0, math.Min(1, vecNorm))

			// If we don't have FTS data, fetch entry info
			if result.URL == "" {
				entry, err := db.GetEntryByID(s.db, id)
				if err == nil && entry != nil {
					result.URL = entry.URL
					result.Title = entry.Title
					lastVisit = entry.LastVisitTS
					visitCount = entry.VisitCount
				}
			}
		}

		// Calculate frecency
		hoursSinceVisit := float64(now-lastVisit) / 3600.0
		frecency := math.Log(1+float64(visitCount)) / (1 + math.Log(1+hoursSinceVisit))

		// Normalize frecency to [0,1]
		frecNorm := 1.0 - math.Exp(-frecency/s.cfg.FrecencyScale)

		// Calculate final score
		score := s.cfg.WeightFTS*ftsNorm + s.cfg.WeightVec*vecNorm + s.cfg.WeightFrecency*frecNorm

		result.Snippet = snippet
		result.Score = score
		result.FTSScore = ftsNorm
		result.VecScore = vecNorm
		result.Frecency = frecNorm
		result.LastVisitTS = lastVisit

		results = append(results, result)
	}

	// Sort by score descending
	sort.Slice(results, func(i, j int) bool {
		return results[i].Score > results[j].Score
	})

	results = dedupeResults(results, limit)

	return results
}

func dedupeResults(results []Result, limit int) []Result {
	seen := make(map[string]struct{}, len(results))
	deduped := make([]Result, 0, len(results))
	for _, result := range results {
		key := urlutil.Canonicalize(result.URL)
		if key == "" {
			key = result.URL
		}
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		deduped = append(deduped, result)
		if len(deduped) >= limit {
			break
		}
	}
	return deduped
}

func ftsRange(fts map[int64]*ftsCandidate) (float64, float64, bool) {
	if len(fts) == 0 {
		return 0, 0, false
	}
	minVal := math.Inf(1)
	maxVal := math.Inf(-1)
	for _, fc := range fts {
		if fc.bm25 < minVal {
			minVal = fc.bm25
		}
		if fc.bm25 > maxVal {
			maxVal = fc.bm25
		}
	}
	return minVal, maxVal, true
}

func vecRange(vec map[int64]*vecCandidate) (float64, float64, bool) {
	if len(vec) == 0 {
		return 0, 0, false
	}
	minVal := math.Inf(1)
	maxVal := math.Inf(-1)
	for _, vc := range vec {
		if vc.distance < minVal {
			minVal = vc.distance
		}
		if vc.distance > maxVal {
			maxVal = vc.distance
		}
	}
	return minVal, maxVal, true
}
