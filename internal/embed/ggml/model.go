package ggml

import (
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/erichs/chromerang/internal/config"
)

// EnsureModelFile ensures the GGUF model is present locally, downloading if needed.
func EnsureModelFile(cfg *config.Config) (string, error) {
	if cfg == nil {
		return "", errors.New("config is required")
	}

	modelPath := config.ResolveModelPath(cfg)
	if modelPath == "" {
		return "", errors.New("model path is empty")
	}
	if _, err := os.Stat(modelPath); err == nil {
		return modelPath, nil
	}

	if !cfg.ModelDownload {
		return "", fmt.Errorf("model missing at %s and download disabled", modelPath)
	}
	if cfg.ModelURL == "" {
		return "", errors.New("model URL is empty")
	}

	if err := os.MkdirAll(filepath.Dir(modelPath), 0700); err != nil {
		return "", fmt.Errorf("create model dir: %w", err)
	}

	tmpPath := modelPath + ".tmp"
	log.Printf("Downloading embedding model from %s", cfg.ModelURL)
	if err := downloadFile(tmpPath, cfg.ModelURL); err != nil {
		_ = os.Remove(tmpPath)
		log.Printf("Model download failed: %v", err)
		return "", err
	}

	if err := os.Rename(tmpPath, modelPath); err != nil {
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("finalize model file: %w", err)
	}

	log.Printf("Model download complete: %s", modelPath)
	return modelPath, nil
}

func downloadFile(destPath, url string) error {
	client := &http.Client{
		Timeout: 10 * time.Minute,
	}

	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("download model: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download model: unexpected status %s", resp.Status)
	}

	// #nosec G304 -- destPath is derived from the configured model path.
	out, err := os.Create(destPath)
	if err != nil {
		return fmt.Errorf("create temp model file: %w", err)
	}
	defer out.Close()

	progress := &progressWriter{
		total:    resp.ContentLength,
		interval: 10 * 1024 * 1024,
		nextLog:  10 * 1024 * 1024,
	}
	reader := io.TeeReader(resp.Body, progress)
	if _, err := io.Copy(out, reader); err != nil {
		return fmt.Errorf("write model file: %w", err)
	}
	progress.finish()

	return nil
}

type progressWriter struct {
	total    int64
	written  int64
	interval int64
	nextLog  int64
}

func (pw *progressWriter) Write(p []byte) (int, error) {
	n := len(p)
	pw.written += int64(n)
	if pw.interval > 0 && pw.written >= pw.nextLog {
		if pw.total > 0 {
			log.Printf("Model download progress: %d/%d bytes", pw.written, pw.total)
		} else {
			log.Printf("Model download progress: %d bytes", pw.written)
		}
		pw.nextLog = pw.written + pw.interval
	}
	return n, nil
}

func (pw *progressWriter) finish() {
	if pw.written == 0 {
		return
	}
	if pw.total > 0 {
		log.Printf("Model download finished: %d/%d bytes", pw.written, pw.total)
	} else {
		log.Printf("Model download finished: %d bytes", pw.written)
	}
}
