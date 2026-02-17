package search

import (
	"math"
	"testing"
)

func TestDefaultConfig(t *testing.T) {
	cfg := DefaultConfig()

	if cfg.WeightTitle != DefaultWeightTitle {
		t.Errorf("WeightTitle = %v, want %v", cfg.WeightTitle, DefaultWeightTitle)
	}
	if cfg.WeightURL != DefaultWeightURL {
		t.Errorf("WeightURL = %v, want %v", cfg.WeightURL, DefaultWeightURL)
	}
	if cfg.WeightTyped != DefaultWeightTypedTerms {
		t.Errorf("WeightTyped = %v, want %v", cfg.WeightTyped, DefaultWeightTypedTerms)
	}
	if cfg.WeightFrecency != DefaultWeightFrecency {
		t.Errorf("WeightFrecency = %v, want %v", cfg.WeightFrecency, DefaultWeightFrecency)
	}
	if cfg.FrecencyScale != DefaultFrecencyScale {
		t.Errorf("FrecencyScale = %v, want %v", cfg.FrecencyScale, DefaultFrecencyScale)
	}
}

func TestDefaultConfigWeightsSum(t *testing.T) {
	cfg := DefaultConfig()
	sum := cfg.WeightTitle + cfg.WeightURL + cfg.WeightTyped + cfg.WeightFrecency

	if math.Abs(sum-1.0) > 0.001 {
		t.Errorf("Weights sum = %v, want 1.0", sum)
	}
}

func TestResultStruct(t *testing.T) {
	r := Result{
		URL:         "https://example.com",
		Title:       "Example",
		Snippet:     "...content...",
		Score:       0.85,
		FTSScore:    0.9,
		Frecency:    0.75,
		LastVisitTS: 1704067200,
	}

	if r.URL != "https://example.com" {
		t.Errorf("URL = %q, want %q", r.URL, "https://example.com")
	}
	if r.Title != "Example" {
		t.Errorf("Title = %q, want %q", r.Title, "Example")
	}
	if r.Score != 0.85 {
		t.Errorf("Score = %v, want %v", r.Score, 0.85)
	}
}

func TestNewSearcher(t *testing.T) {
	s := New(nil, nil)

	if s.cfg == nil {
		t.Fatal("Searcher config should not be nil")
	}

	if s.cfg.WeightTitle != DefaultWeightTitle {
		t.Errorf("WeightTitle = %v, want default %v", s.cfg.WeightTitle, DefaultWeightTitle)
	}
}

func TestNewSearcherWithCustomConfig(t *testing.T) {
	cfg := &Config{
		WeightTitle:    0.6,
		WeightURL:      0.2,
		WeightTyped:    0.1,
		WeightFrecency: 0.1,
		FrecencyScale:  3.0,
	}

	s := New(nil, cfg)

	if s.cfg.WeightTitle != 0.6 {
		t.Errorf("WeightTitle = %v, want %v", s.cfg.WeightTitle, 0.6)
	}
	if s.cfg.FrecencyScale != 3.0 {
		t.Errorf("FrecencyScale = %v, want %v", s.cfg.FrecencyScale, 3.0)
	}
}

func TestConstants(t *testing.T) {
	if DefaultWeightTitle <= 0 || DefaultWeightTitle > 1 {
		t.Errorf("DefaultWeightTitle = %v, should be in (0, 1]", DefaultWeightTitle)
	}
	if DefaultWeightURL < 0 || DefaultWeightURL > 1 {
		t.Errorf("DefaultWeightURL = %v, should be in [0, 1]", DefaultWeightURL)
	}
	if DefaultWeightTypedTerms < 0 || DefaultWeightTypedTerms > 1 {
		t.Errorf("DefaultWeightTypedTerms = %v, should be in [0, 1]", DefaultWeightTypedTerms)
	}
	if DefaultWeightFrecency < 0 || DefaultWeightFrecency > 1 {
		t.Errorf("DefaultWeightFrecency = %v, should be in [0, 1]", DefaultWeightFrecency)
	}
	if DefaultFrecencyScale <= 0 {
		t.Errorf("DefaultFrecencyScale = %v, should be positive", DefaultFrecencyScale)
	}
}

func TestConfigStruct(t *testing.T) {
	cfg := Config{
		WeightTitle:    0.5,
		WeightURL:      0.2,
		WeightTyped:    0.1,
		WeightFrecency: 0.2,
		FrecencyScale:  2.5,
	}

	if cfg.WeightTitle != 0.5 {
		t.Errorf("WeightTitle = %v, want %v", cfg.WeightTitle, 0.5)
	}
	if cfg.FrecencyScale != 2.5 {
		t.Errorf("FrecencyScale = %v, want %v", cfg.FrecencyScale, 2.5)
	}
}

func BenchmarkFrecencyCalculation(b *testing.B) {
	visitCount := 10
	hoursSinceVisit := 24.0
	frecencyScale := 2.0

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		frecency := math.Log(1+float64(visitCount)) / (1 + math.Log(1+hoursSinceVisit))
		_ = 1.0 - math.Exp(-frecency/frecencyScale)
	}
}

func BenchmarkBM25Normalization(b *testing.B) {
	bm25Scores := []float64{-5.2, -3.1, -7.8, -2.5, -4.0}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for _, score := range bm25Scores {
			_ = 1.0 / (1.0 + math.Abs(score))
		}
	}
}
