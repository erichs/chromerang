package embed

import (
	"errors"
	"sync"

	minilm "github.com/clems4ever/all-minilm-l6-v2-go/all_minilm_l6_v2"
)

const (
	// DefaultModel is the default embedding model.
	DefaultModel = "all-MiniLM-L6-v2"

	// EmbeddingDimension is the output dimension for all-MiniLM-L6-v2.
	EmbeddingDimension = 384
)

// Embedder generates text embeddings using a local all-MiniLM-L6-v2 model.
// All processing happens locally - no external API calls.
type Embedder struct {
	mu        sync.RWMutex
	model     *minilm.Model
	closed    bool
	modelName string
}

// New creates a new Embedder with the specified model.
// Currently only supports all-MiniLM-L6-v2 (the default).
func New(modelName string) (*Embedder, error) {
	model, err := minilm.NewModel()
	if err != nil {
		return nil, err
	}

	return &Embedder{
		model:     model,
		modelName: modelName,
	}, nil
}

// Embed generates an embedding for the given text.
// Processing is done entirely locally with no network calls.
func (e *Embedder) Embed(text string) ([]float32, error) {
	e.mu.RLock()
	if e.closed {
		e.mu.RUnlock()
		return nil, errors.New("embedder is closed")
	}
	model := e.model
	e.mu.RUnlock()

	embedding, err := model.Compute(text)
	if err != nil {
		return nil, err
	}

	return embedding, nil
}

// EmbedBatch generates embeddings for multiple texts efficiently.
// Uses batch processing for better performance.
func (e *Embedder) EmbedBatch(texts []string) ([][]float32, error) {
	e.mu.RLock()
	if e.closed {
		e.mu.RUnlock()
		return nil, errors.New("embedder is closed")
	}
	model := e.model
	e.mu.RUnlock()

	embeddings, err := model.ComputeBatch(texts)
	if err != nil {
		return nil, err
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
	if e.model != nil {
		e.model.Destroy()
	}
	return nil
}

// ModelName returns the model name.
func (e *Embedder) ModelName() string {
	return e.modelName
}
