package embed

import (
	"testing"
)

func TestConstants(t *testing.T) {
	if DefaultModel == "" {
		t.Error("DefaultModel should not be empty")
	}

	if DefaultModel != "all-MiniLM-L6-v2" {
		t.Errorf("DefaultModel = %q, want %q", DefaultModel, "all-MiniLM-L6-v2")
	}

	if EmbeddingDimension != 384 {
		t.Errorf("EmbeddingDimension = %d, want %d", EmbeddingDimension, 384)
	}
}

func TestNew(t *testing.T) {
	e, err := New(DefaultModel)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer e.Close()

	if e.ModelName() != DefaultModel {
		t.Errorf("ModelName() = %q, want %q", e.ModelName(), DefaultModel)
	}
}

func TestNewWithCustomModel(t *testing.T) {
	// Note: The library only supports all-MiniLM-L6-v2, but we store the name
	customModel := "custom-model"
	e, err := New(customModel)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer e.Close()

	if e.ModelName() != customModel {
		t.Errorf("ModelName() = %q, want %q", e.ModelName(), customModel)
	}
}

func TestEmbed(t *testing.T) {
	e, err := New(DefaultModel)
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
	e, err := New(DefaultModel)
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
	e, err := New(DefaultModel)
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
	e, err := New(DefaultModel)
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

func TestClose(t *testing.T) {
	e, err := New(DefaultModel)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	// First close should succeed
	if err := e.Close(); err != nil {
		t.Errorf("Close() error = %v", err)
	}

	// Second close should be idempotent
	if err := e.Close(); err != nil {
		t.Errorf("Second Close() error = %v", err)
	}
}

func TestEmbedAfterClose(t *testing.T) {
	e, err := New(DefaultModel)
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
	e, err := New(DefaultModel)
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
	e, err := New(DefaultModel)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer e.Close()

	// Empty text should still produce an embedding
	embedding, err := e.Embed("")
	if err != nil {
		t.Fatalf("Embed() error = %v", err)
	}

	if len(embedding) != EmbeddingDimension {
		t.Errorf("Embedding length = %d, want %d", len(embedding), EmbeddingDimension)
	}
}

func BenchmarkEmbed(b *testing.B) {
	e, err := New(DefaultModel)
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
	e, err := New(DefaultModel)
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
