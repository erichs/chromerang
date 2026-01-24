package ggml

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"

	"github.com/ollama/ollama/llama"
)

// Config controls the GGUF embedding runtime.
type Config struct {
	ModelPath      string
	ContextSize    int
	BatchSize      int
	Threads        int
	FlashAttention bool
	UseMmap        bool
	UseMlock       bool
	NumGpuLayers   int
	MainGpu        int
}

// Embedder provides in-process embeddings via ggml/llama.cpp.
type Embedder struct {
	model *llama.Model
	ctx   *llama.Context
	cfg   Config
	mu    sync.Mutex
}

var backendOnce sync.Once

// New creates a new GGUF embedder for the given model file.
func New(cfg Config) (*Embedder, error) {
	if strings.TrimSpace(cfg.ModelPath) == "" {
		return nil, errors.New("model path is required")
	}
	if cfg.ContextSize == 0 {
		cfg.ContextSize = 512
	}
	if cfg.BatchSize == 0 {
		cfg.BatchSize = 512
	}
	if cfg.Threads == 0 {
		cfg.Threads = runtime.NumCPU()
	}

	backendOnce.Do(func() { llama.BackendInit() })

	model, err := llama.LoadModelFromFile(cfg.ModelPath, llama.ModelParams{
		NumGpuLayers: cfg.NumGpuLayers,
		MainGpu:      cfg.MainGpu,
		UseMmap:      cfg.UseMmap,
		UseMlock:     cfg.UseMlock,
	})
	if err != nil {
		return nil, fmt.Errorf("load model: %w", err)
	}

	ctxParams := llama.NewContextParams(cfg.ContextSize, cfg.BatchSize, 1, cfg.Threads, cfg.FlashAttention)
	ctx, err := llama.NewContextWithModel(model, ctxParams)
	if err != nil {
		llama.FreeModel(model)
		return nil, fmt.Errorf("create context: %w", err)
	}

	return &Embedder{
		model: model,
		ctx:   ctx,
		cfg:   cfg,
	}, nil
}

// Embed tokenizes text, runs a decode pass, and returns the pooled embedding.
func (e *Embedder) Embed(text string) ([]float32, error) {
	if strings.TrimSpace(text) == "" {
		return nil, errors.New("text is empty")
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	e.ctx.KvCacheClear()

	tokens, err := e.model.Tokenize(text, true, true)
	if err != nil {
		return nil, fmt.Errorf("tokenize: %w", err)
	}
	if len(tokens) == 0 {
		return nil, errors.New("tokenize: no tokens produced")
	}
	if len(tokens) > e.cfg.ContextSize {
		tokens = tokens[len(tokens)-e.cfg.ContextSize:]
	}

	batchSize := e.cfg.BatchSize
	if len(tokens) > batchSize {
		batchSize = len(tokens)
	}

	batch, err := llama.NewBatch(batchSize, 1, 0)
	if err != nil {
		return nil, fmt.Errorf("new batch: %w", err)
	}
	defer batch.Free()

	for i, token := range tokens {
		logits := i == len(tokens)-1
		batch.Add(token, nil, i, logits, 0)
	}

	if err := e.ctx.Decode(batch); err != nil {
		return nil, fmt.Errorf("decode: %w", err)
	}

	embedding := e.ctx.GetEmbeddingsSeq(0)
	if embedding == nil {
		embedding = e.ctx.GetEmbeddingsIth(batch.NumTokens() - 1)
	}
	if embedding == nil {
		return nil, errors.New("no embedding returned")
	}

	out := make([]float32, len(embedding))
	copy(out, embedding)
	return out, nil
}

// Close releases model resources. Context memory is reclaimed on process exit.
func (e *Embedder) Close() error {
	e.mu.Lock()
	defer e.mu.Unlock()

	if e.model != nil {
		llama.FreeModel(e.model)
		e.model = nil
	}
	e.ctx = nil
	return nil
}
