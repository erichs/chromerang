package ggml

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEmbed(t *testing.T) {
	modelPath := resolveModelPath(os.Getenv("CHROMERANG_GGML_MODEL"))
	if modelPath == "" || os.Getenv("CHROMERANG_GGML_TEST") == "" {
		t.Skip("set CHROMERANG_GGML_TEST=1 and CHROMERANG_GGML_MODEL=/path/to/model.gguf")
	}

	restore := quietStderr(os.Getenv("CHROMERANG_GGML_QUIET") == "1")
	defer restore()

	embedder, err := New(Config{ModelPath: modelPath})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer embedder.Close()

	emb, err := embedder.Embed("hello from chromerang")
	if err != nil {
		t.Fatalf("Embed() error = %v", err)
	}
	if len(emb) == 0 {
		t.Fatal("Embed() returned empty embedding")
	}
}

func resolveModelPath(path string) string {
	if path == "" {
		return ""
	}
	if filepath.IsAbs(path) {
		return path
	}
	if _, err := os.Stat(path); err == nil {
		return path
	}
	wd, err := os.Getwd()
	if err == nil {
		candidate := filepath.Join(wd, path)
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
		candidate = filepath.Join(wd, "models", path)
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	return path
}

func quietStderr(enabled bool) func() {
	if !enabled {
		return func() {}
	}
	devNull, err := os.OpenFile("/dev/null", os.O_WRONLY, 0)
	if err != nil {
		return func() {}
	}
	orig := os.Stderr
	os.Stderr = devNull
	return func() {
		_ = devNull.Close()
		os.Stderr = orig
	}
}
