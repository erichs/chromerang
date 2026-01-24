package embed

import (
	"errors"
	"fmt"
	"sync"

	"github.com/erichs/chromerang/internal/config"
	"github.com/erichs/chromerang/internal/embed/ggml"
)

const (
	// EmbeddingDimension is the output dimension for bge-small-en-v1.5.
	EmbeddingDimension = 384
)

// Embedder generates text embeddings using ggml/llama.cpp.
type Embedder struct {
	mu        sync.RWMutex
	impl      *ggml.Embedder
	closed    bool
	modelPath string
}

// New creates a new Embedder using the provided config.
func New(cfg *config.Config) (*Embedder, error) {
	if cfg == nil {
		return nil, errors.New("config is required")
	}

	modelPath, err := ggml.EnsureModelFile(cfg)
	if err != nil {
		return nil, err
	}

	impl, err := ggml.New(ggml.Config{
		ModelPath:    modelPath,
		UseMmap:      true,
		UseMlock:     false,
		NumGpuLayers: 0,
		MainGpu:      0,
	})
	if err != nil {
		return nil, fmt.Errorf("init ggml embedder: %w", err)
	}

	return &Embedder{
		impl:      impl,
		modelPath: modelPath,
	}, nil
}

// Embed generates an embedding for the given text.
func (e *Embedder) Embed(text string) ([]float32, error) {
	e.mu.RLock()
	if e.closed {
		e.mu.RUnlock()
		return nil, errors.New("embedder is closed")
	}
	impl := e.impl
	e.mu.RUnlock()

	embedding, err := impl.Embed(text)
	if err != nil {
		return nil, err
	}
	return embedding, nil
}

// EmbedBatch generates embeddings for multiple texts.
func (e *Embedder) EmbedBatch(texts []string) ([][]float32, error) {
	e.mu.RLock()
	if e.closed {
		e.mu.RUnlock()
		return nil, errors.New("embedder is closed")
	}
	impl := e.impl
	e.mu.RUnlock()

	embeddings := make([][]float32, 0, len(texts))
	for _, text := range texts {
		embedding, err := impl.Embed(text)
		if err != nil {
			return nil, err
		}
		embeddings = append(embeddings, embedding)
	}
	return embeddings, nil
}

// Close releases resources.
func (e *Embedder) Close() error {
	e.mu.Lock()
	defer e.mu.Unlock()

	if e.closed {
		return nil
	}
	e.closed = true

	if e.impl != nil {
		if err := e.impl.Close(); err != nil {
			return err
		}
		e.impl = nil
	}
	return nil
}

// ModelPath returns the GGUF model path in use.
func (e *Embedder) ModelPath() string {
	return e.modelPath
}
