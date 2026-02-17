package search

import (
	"context"
	"math"
	"sort"
	"time"

	"github.com/erichs/chromerang/internal/db"
	"github.com/erichs/chromerang/internal/urlutil"
)

// Weights for scoring
const (
	DefaultWeightTitle      = 0.55
	DefaultWeightURL        = 0.25
	DefaultWeightTypedTerms = 0.10
	DefaultWeightFrecency   = 0.10
	DefaultFrecencyScale    = 2.0
)

// Config holds search configuration.
type Config struct {
	WeightTitle    float64
	WeightURL      float64
	WeightTyped    float64
	WeightFrecency float64
	FrecencyScale  float64
}

// DefaultConfig returns default search configuration.
func DefaultConfig() *Config {
	return &Config{
		WeightTitle:    DefaultWeightTitle,
		WeightURL:      DefaultWeightURL,
		WeightTyped:    DefaultWeightTypedTerms,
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
	Frecency    float64
	LastVisitTS int64
}

// Searcher performs FTS + frecency search.
type Searcher struct {
	db  *db.DB
	cfg *Config
}

// New creates a new Searcher.
func New(database *db.DB, cfg *Config) *Searcher {
	if cfg == nil {
		cfg = DefaultConfig()
	}
	return &Searcher{
		db:  database,
		cfg: cfg,
	}
}

// Search performs a search and returns ranked results.
func (s *Searcher) Search(ctx context.Context, query string, limit int) ([]Result, error) {
	_ = ctx
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}

	fts, err := s.searchFTS(query, limit*3)
	if err != nil {
		return nil, err
	}

	results := s.scoreFTS(fts, limit)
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

func (s *Searcher) searchFTS(query string, limit int) (map[int64]*ftsCandidate, error) {
	rows, err := s.db.Reader().Query(`
		SELECT
			e.id,
			e.url,
			e.title,
			snippet(fts_idx, 0, '', '', '...', 10) as snippet,
			bm25(fts_idx, ?, ?, ?, ?) as score,
			e.last_visit_ts,
			e.visit_count
		FROM fts_idx
		JOIN entries e ON fts_idx.rowid = e.id
		WHERE fts_idx MATCH ?
		ORDER BY score
		LIMIT ?`,
		s.cfg.WeightTitle,
		s.cfg.WeightURL,
		s.cfg.WeightURL,
		s.cfg.WeightTyped,
		query,
		limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	results := make(map[int64]*ftsCandidate)
	for rows.Next() {
		var c ftsCandidate
		if err := rows.Scan(&c.id, &c.url, &c.title, &c.snippet, &c.bm25, &c.lastVisit, &c.visitCount); err != nil {
			return nil, err
		}
		results[c.id] = &c
	}

	return results, rows.Err()
}

func (s *Searcher) scoreFTS(fts map[int64]*ftsCandidate, limit int) []Result {
	ftsMin, ftsMax, hasFTS := ftsRange(fts)

	now := time.Now().Unix()
	results := make([]Result, 0, len(fts))

	for _, fc := range fts {
		var ftsNorm float64
		if hasFTS && ftsMax > ftsMin {
			ftsNorm = (ftsMax - fc.bm25) / (ftsMax - ftsMin)
		} else {
			ftsNorm = 1.0
		}

		hoursSinceVisit := float64(now-fc.lastVisit) / 3600.0
		frecency := math.Log(1+float64(fc.visitCount)) / (1 + math.Log(1+hoursSinceVisit))
		frecNorm := 1.0 - math.Exp(-frecency/s.cfg.FrecencyScale)

		score := s.cfg.WeightFrecency*frecNorm + (1.0-s.cfg.WeightFrecency)*ftsNorm

		results = append(results, Result{
			URL:         fc.url,
			Title:       fc.title,
			Snippet:     fc.snippet,
			Score:       score,
			FTSScore:    ftsNorm,
			Frecency:    frecNorm,
			LastVisitTS: fc.lastVisit,
		})
	}

	sort.Slice(results, func(i, j int) bool {
		return results[i].Score > results[j].Score
	})

	return dedupeResults(results, limit)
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
