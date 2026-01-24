package main

import (
	"flag"
	"fmt"
	"log"
	"runtime"
	"strings"

	"github.com/ollama/ollama/llama"
)

func main() {
	modelPath := flag.String("model", "", "Path to GGUF model file")
	text := flag.String("text", "", "Text to embed")
	ctxSize := flag.Int("ctx-size", 2048, "Context size (KV cache)")
	batchSize := flag.Int("batch-size", 512, "Batch size")
	threads := flag.Int("threads", runtime.NumCPU(), "Number of CPU threads")
	nGpuLayers := flag.Int("n-gpu-layers", 0, "Number of layers to offload to GPU")
	mainGpu := flag.Int("main-gpu", 0, "Main GPU index")
	flashAttention := flag.Bool("flash-attn", false, "Enable flash attention")
	noMmap := flag.Bool("no-mmap", false, "Disable mmap (slower load)")
	mlock := flag.Bool("mlock", false, "Force model to stay in RAM")
	flag.Parse()

	if strings.TrimSpace(*modelPath) == "" {
		log.Fatal("missing -model")
	}
	if strings.TrimSpace(*text) == "" {
		log.Fatal("missing -text")
	}

	llama.BackendInit()

	model, err := llama.LoadModelFromFile(*modelPath, llama.ModelParams{
		NumGpuLayers: *nGpuLayers,
		MainGpu:      *mainGpu,
		UseMmap:      !*noMmap,
		UseMlock:     *mlock,
	})
	if err != nil {
		log.Fatalf("load model: %v", err)
	}
	defer llama.FreeModel(model)

	ctxParams := llama.NewContextParams(*ctxSize, *batchSize, 1, *threads, *flashAttention)
	ctx, err := llama.NewContextWithModel(model, ctxParams)
	if err != nil {
		log.Fatalf("create context: %v", err)
	}

	tokens, err := model.Tokenize(*text, true, true)
	if err != nil {
		log.Fatalf("tokenize: %v", err)
	}
	if len(tokens) == 0 {
		log.Fatal("tokenize: no tokens produced")
	}

	batch, err := llama.NewBatch(len(tokens), 1, 0)
	if err != nil {
		log.Fatalf("new batch: %v", err)
	}
	defer batch.Free()

	for i, token := range tokens {
		logits := i == len(tokens)-1
		batch.Add(token, nil, i, logits, 0)
	}

	if err := ctx.Decode(batch); err != nil {
		log.Fatalf("decode: %v", err)
	}

	embedding := ctx.GetEmbeddingsSeq(0)
	if embedding == nil {
		embedding = ctx.GetEmbeddingsIth(batch.NumTokens() - 1)
	}
	if embedding == nil {
		log.Fatal("no embedding returned")
	}

	fmt.Printf("embedding_len=%d\n", len(embedding))
	max := 8
	if len(embedding) < max {
		max = len(embedding)
	}
	fmt.Printf("embedding_head=%v\n", embedding[:max])
}
