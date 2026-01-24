package search

import (
	"math"
	"testing"
)

func TestDefaultConfig(t *testing.T) {
	cfg := DefaultConfig()

	if cfg.WeightFTS != DefaultWeightFTS {
		t.Errorf("WeightFTS = %v, want %v", cfg.WeightFTS, DefaultWeightFTS)
	}
	if cfg.WeightVec != DefaultWeightVec {
		t.Errorf("WeightVec = %v, want %v", cfg.WeightVec, DefaultWeightVec)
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
	sum := cfg.WeightFTS + cfg.WeightVec + cfg.WeightFrecency

	// Weights should sum to 1.0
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
		VecScore:    0.8,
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
	// Test with nil config - should use defaults
	s := New(nil, nil, nil)

	if s.cfg == nil {
		t.Fatal("Searcher config should not be nil")
	}

	if s.cfg.WeightFTS != DefaultWeightFTS {
		t.Errorf("WeightFTS = %v, want default %v", s.cfg.WeightFTS, DefaultWeightFTS)
	}
}

func TestNewSearcherWithCustomConfig(t *testing.T) {
	cfg := &Config{
		WeightFTS:      0.6,
		WeightVec:      0.3,
		WeightFrecency: 0.1,
		FrecencyScale:  3.0,
	}

	s := New(nil, nil, cfg)

	if s.cfg.WeightFTS != 0.6 {
		t.Errorf("WeightFTS = %v, want %v", s.cfg.WeightFTS, 0.6)
	}
	if s.cfg.FrecencyScale != 3.0 {
		t.Errorf("FrecencyScale = %v, want %v", s.cfg.FrecencyScale, 3.0)
	}
}

func TestConstants(t *testing.T) {
	// Verify default weights are reasonable
	if DefaultWeightFTS <= 0 || DefaultWeightFTS > 1 {
		t.Errorf("DefaultWeightFTS = %v, should be in (0, 1]", DefaultWeightFTS)
	}
	if DefaultWeightVec < 0 || DefaultWeightVec > 1 {
		t.Errorf("DefaultWeightVec = %v, should be in [0, 1]", DefaultWeightVec)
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
		WeightFTS:      0.5,
		WeightVec:      0.3,
		WeightFrecency: 0.2,
		FrecencyScale:  2.5,
	}

	if cfg.WeightFTS != 0.5 {
		t.Errorf("WeightFTS = %v, want %v", cfg.WeightFTS, 0.5)
	}
	if cfg.FrecencyScale != 2.5 {
		t.Errorf("FrecencyScale = %v, want %v", cfg.FrecencyScale, 2.5)
	}
}

// Benchmark for scoring calculations
func BenchmarkFrecencyCalculation(b *testing.B) {
	// Simulate frecency calculation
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
	// Simulate BM25 normalization
	bm25Scores := []float64{-5.2, -3.1, -7.8, -2.5, -4.0}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for _, score := range bm25Scores {
			_ = 1.0 / (1.0 + math.Abs(score))
		}
	}
}
