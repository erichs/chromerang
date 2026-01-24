package embed

import (
	"os"
	"testing"

	"github.com/erichs/chromerang/internal/config"
)

func TestConstants(t *testing.T) {
	if EmbeddingDimension != 384 {
		t.Errorf("EmbeddingDimension = %d, want %d", EmbeddingDimension, 384)
	}
}

func TestEmbed(t *testing.T) {
	modelPath := os.Getenv("CHROMERANG_GGML_MODEL")
	if os.Getenv("CHROMERANG_GGML_TEST") == "" || modelPath == "" {
		t.Skip("set CHROMERANG_GGML_TEST=1 and CHROMERANG_GGML_MODEL=/path/to/model.gguf")
	}

	cfg := config.DefaultConfig()
	cfg.ModelDownload = false
	cfg.ModelPath = modelPath

	e, err := New(cfg)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer e.Close()

	embedding, err := e.Embed("This is a test sentence for embedding.")
	if err != nil {
		t.Fatalf("Embed() error = %v", err)
	}

	if len(embedding) != EmbeddingDimension {
		t.Errorf("Embedding length = %d, want %d", len(embedding), EmbeddingDimension)
	}

	// Embedding should not be all zeros
	allZero := true
	for _, v := range embedding {
		if v != 0 {
			allZero = false
			break
		}
	}
	if allZero {
		t.Error("Embedding should not be all zeros")
	}
}

func TestEmbedDeterministic(t *testing.T) {
	modelPath := os.Getenv("CHROMERANG_GGML_MODEL")
	if os.Getenv("CHROMERANG_GGML_TEST") == "" || modelPath == "" {
		t.Skip("set CHROMERANG_GGML_TEST=1 and CHROMERANG_GGML_MODEL=/path/to/model.gguf")
	}

	cfg := config.DefaultConfig()
	cfg.ModelDownload = false
	cfg.ModelPath = modelPath

	e, err := New(cfg)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer e.Close()

	text := "Same text should produce same embedding"

	emb1, err := e.Embed(text)
	if err != nil {
		t.Fatalf("Embed() first call error = %v", err)
	}

	emb2, err := e.Embed(text)
	if err != nil {
		t.Fatalf("Embed() second call error = %v", err)
	}

	// Embeddings should be identical
	for i := range emb1 {
		if emb1[i] != emb2[i] {
			t.Errorf("Embeddings differ at index %d: %v vs %v", i, emb1[i], emb2[i])
			break
		}
	}
}

func TestEmbedDifferentText(t *testing.T) {
	modelPath := os.Getenv("CHROMERANG_GGML_MODEL")
	if os.Getenv("CHROMERANG_GGML_TEST") == "" || modelPath == "" {
		t.Skip("set CHROMERANG_GGML_TEST=1 and CHROMERANG_GGML_MODEL=/path/to/model.gguf")
	}

	cfg := config.DefaultConfig()
	cfg.ModelDownload = false
	cfg.ModelPath = modelPath

	e, err := New(cfg)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer e.Close()

	emb1, err := e.Embed("This is about cats and dogs")
	if err != nil {
		t.Fatalf("Embed() error = %v", err)
	}

	emb2, err := e.Embed("This is about physics and mathematics")
	if err != nil {
		t.Fatalf("Embed() error = %v", err)
	}

	// Embeddings should be different
	different := false
	for i := range emb1 {
		if emb1[i] != emb2[i] {
			different = true
			break
		}
	}
	if !different {
		t.Error("Different texts should produce different embeddings")
	}
}

func TestEmbedBatch(t *testing.T) {
	modelPath := os.Getenv("CHROMERANG_GGML_MODEL")
	if os.Getenv("CHROMERANG_GGML_TEST") == "" || modelPath == "" {
		t.Skip("set CHROMERANG_GGML_TEST=1 and CHROMERANG_GGML_MODEL=/path/to/model.gguf")
	}

	cfg := config.DefaultConfig()
	cfg.ModelDownload = false
	cfg.ModelPath = modelPath

	e, err := New(cfg)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer e.Close()

	texts := []string{
		"First sentence about technology.",
		"Second sentence about nature.",
		"Third sentence about music.",
	}

	embeddings, err := e.EmbedBatch(texts)
	if err != nil {
		t.Fatalf("EmbedBatch() error = %v", err)
	}

	if len(embeddings) != len(texts) {
		t.Errorf("EmbedBatch() returned %d embeddings, want %d", len(embeddings), len(texts))
	}

	for i, emb := range embeddings {
		if len(emb) != EmbeddingDimension {
			t.Errorf("Embedding %d length = %d, want %d", i, len(emb), EmbeddingDimension)
		}
	}
}

func TestNewMissingModel(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.ModelDownload = false
	cfg.ModelPath = "nonexistent.gguf"

	e, err := New(cfg)
	if err == nil {
		defer e.Close()
		t.Fatal("New() expected error for missing model")
	}
}

func TestEmbedAfterClose(t *testing.T) {
	modelPath := os.Getenv("CHROMERANG_GGML_MODEL")
	if os.Getenv("CHROMERANG_GGML_TEST") == "" || modelPath == "" {
		t.Skip("set CHROMERANG_GGML_TEST=1 and CHROMERANG_GGML_MODEL=/path/to/model.gguf")
	}

	cfg := config.DefaultConfig()
	cfg.ModelDownload = false
	cfg.ModelPath = modelPath

	e, err := New(cfg)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	e.Close()

	_, err = e.Embed("test")
	if err == nil {
		t.Error("Embed after Close should return error")
	}
}

func TestEmbedBatchAfterClose(t *testing.T) {
	modelPath := os.Getenv("CHROMERANG_GGML_MODEL")
	if os.Getenv("CHROMERANG_GGML_TEST") == "" || modelPath == "" {
		t.Skip("set CHROMERANG_GGML_TEST=1 and CHROMERANG_GGML_MODEL=/path/to/model.gguf")
	}

	cfg := config.DefaultConfig()
	cfg.ModelDownload = false
	cfg.ModelPath = modelPath

	e, err := New(cfg)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	e.Close()

	_, err = e.EmbedBatch([]string{"test"})
	if err == nil {
		t.Error("EmbedBatch after Close should return error")
	}
}

func TestEmbedEmptyText(t *testing.T) {
	modelPath := os.Getenv("CHROMERANG_GGML_MODEL")
	if os.Getenv("CHROMERANG_GGML_TEST") == "" || modelPath == "" {
		t.Skip("set CHROMERANG_GGML_TEST=1 and CHROMERANG_GGML_MODEL=/path/to/model.gguf")
	}

	cfg := config.DefaultConfig()
	cfg.ModelDownload = false
	cfg.ModelPath = modelPath

	e, err := New(cfg)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer e.Close()

	if _, err := e.Embed(""); err == nil {
		t.Fatal("Embed() expected error for empty text")
	}
}

func BenchmarkEmbed(b *testing.B) {
	modelPath := os.Getenv("CHROMERANG_GGML_MODEL")
	if os.Getenv("CHROMERANG_GGML_TEST") == "" || modelPath == "" {
		b.Skip("set CHROMERANG_GGML_TEST=1 and CHROMERANG_GGML_MODEL=/path/to/model.gguf")
	}

	cfg := config.DefaultConfig()
	cfg.ModelDownload = false
	cfg.ModelPath = modelPath

	e, err := New(cfg)
	if err != nil {
		b.Fatalf("New() error = %v", err)
	}
	defer e.Close()

	text := "This is a sample text for benchmarking the embedding generation performance."

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, err := e.Embed(text)
		if err != nil {
			b.Fatalf("Embed() error = %v", err)
		}
	}
}

func BenchmarkEmbedBatch(b *testing.B) {
	modelPath := os.Getenv("CHROMERANG_GGML_MODEL")
	if os.Getenv("CHROMERANG_GGML_TEST") == "" || modelPath == "" {
		b.Skip("set CHROMERANG_GGML_TEST=1 and CHROMERANG_GGML_MODEL=/path/to/model.gguf")
	}

	cfg := config.DefaultConfig()
	cfg.ModelDownload = false
	cfg.ModelPath = modelPath

	e, err := New(cfg)
	if err != nil {
		b.Fatalf("New() error = %v", err)
	}
	defer e.Close()

	texts := []string{
		"First sample text for benchmarking.",
		"Second sample text for benchmarking.",
		"Third sample text for benchmarking.",
		"Fourth sample text for benchmarking.",
		"Fifth sample text for benchmarking.",
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, err := e.EmbedBatch(texts)
		if err != nil {
			b.Fatalf("EmbedBatch() error = %v", err)
		}
	}
}
