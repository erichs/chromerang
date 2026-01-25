package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"github.com/erichs/chromerang/internal/config"
	"github.com/spf13/cobra"
)

var statsCmd = &cobra.Command{
	Use:   "stats",
	Short: "Show daemon indexer stats",
	RunE:  runStats,
}

func runStats(cmd *cobra.Command, args []string) error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("failed to load config: %w", err)
	}

	apiURL := fmt.Sprintf("http://%s/stats", cfg.APIBind)
	req, err := http.NewRequest(http.MethodGet, apiURL, nil)
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}

	if cfg.APIAuthToken != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.APIAuthToken)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("failed to connect to daemon: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("failed to read response: %w", err)
	}

	var stats struct {
		Status          string `json:"status"`
		Version         string `json:"version"`
		IndexSizeBytes  int64  `json:"index_size_bytes"`
		Entries         int64  `json:"entries"`
		EntriesEmbedded int64  `json:"entries_embedded"`
		VectorRows      int64  `json:"vector_rows"`
		VectorEnabled   bool   `json:"vector_enabled"`
		VectorTable     bool   `json:"vector_table"`
		VectorError     string `json:"vector_error"`
		LastIndexTS     int64  `json:"last_index_ts"`
		LastSyncTS      int64  `json:"last_sync_ts"`
		UptimeSeconds   int64  `json:"uptime_seconds"`
		Indexer         struct {
			PagesDiscovered int64 `json:"pages_discovered"`
			PagesIndexed    int64 `json:"pages_indexed"`
			EmbeddingErrors int64 `json:"embedding_errors"`
			CacheHits       int64 `json:"cache_hits"`
			CacheMisses     int64 `json:"cache_misses"`
			HTTPFetches     int64 `json:"http_fetches"`
		} `json:"indexer"`
	}
	if err := json.Unmarshal(body, &stats); err != nil {
		return fmt.Errorf("failed to parse response: %w", err)
	}

	fmt.Printf("Status: %s\n", stats.Status)
	fmt.Printf("Version: %s\n", stats.Version)
	fmt.Printf("Index size: %d bytes\n", stats.IndexSizeBytes)
	fmt.Printf("Entries: %d\n", stats.Entries)
	fmt.Printf("Entries embedded: %d\n", stats.EntriesEmbedded)
	fmt.Printf("Vector rows: %d\n", stats.VectorRows)
	fmt.Printf("Vector enabled: %t\n", stats.VectorEnabled)
	fmt.Printf("Vector table: %t\n", stats.VectorTable)
	if stats.VectorError != "" {
		fmt.Printf("Vector error: %s\n", stats.VectorError)
	}
	fmt.Printf("Last index ts: %d\n", stats.LastIndexTS)
	fmt.Printf("Last sync ts: %d\n", stats.LastSyncTS)
	fmt.Printf("Uptime seconds: %d\n", stats.UptimeSeconds)
	fmt.Printf("Pages discovered: %d\n", stats.Indexer.PagesDiscovered)
	fmt.Printf("Pages indexed: %d\n", stats.Indexer.PagesIndexed)
	fmt.Printf("Embedding errors: %d\n", stats.Indexer.EmbeddingErrors)
	fmt.Printf("Cache hits: %d\n", stats.Indexer.CacheHits)
	fmt.Printf("Cache misses: %d\n", stats.Indexer.CacheMisses)
	fmt.Printf("HTTP fetches: %d\n", stats.Indexer.HTTPFetches)

	return nil
}
