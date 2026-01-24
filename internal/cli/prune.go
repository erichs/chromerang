package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"github.com/erichs/chromerang/internal/config"
	"github.com/spf13/cobra"
)

var (
	pruneMaxAgeDays   int
	pruneMinFrecency  float64
	pruneMaxBytes     int64
	pruneDryRun       bool
)

var pruneCmd = &cobra.Command{
	Use:   "prune",
	Short: "Remove low-value entries from the index",
	Long:  `Enforce retention policies by removing old or low-frecency entries and compacting the database.`,
	RunE:  runPrune,
}

func init() {
	pruneCmd.Flags().IntVar(&pruneMaxAgeDays, "max-age-days", 90, "Remove entries older than this many days")
	pruneCmd.Flags().Float64Var(&pruneMinFrecency, "min-frecency", 0.05, "Remove entries below this frecency threshold")
	pruneCmd.Flags().Int64Var(&pruneMaxBytes, "max-bytes", 1073741824, "Maximum index size in bytes")
	pruneCmd.Flags().BoolVar(&pruneDryRun, "dry-run", false, "Show what would be removed without removing")
}

func runPrune(cmd *cobra.Command, args []string) error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("failed to load config: %w", err)
	}

	reqBody := struct {
		MaxAgeDays    int     `json:"max_age_days"`
		MaxIndexBytes int64   `json:"max_index_bytes"`
		MinFrecency   float64 `json:"min_frecency"`
		DryRun        bool    `json:"dry_run"`
	}{
		MaxAgeDays:    pruneMaxAgeDays,
		MaxIndexBytes: pruneMaxBytes,
		MinFrecency:   pruneMinFrecency,
		DryRun:        pruneDryRun,
	}

	bodyBytes, err := json.Marshal(reqBody)
	if err != nil {
		return fmt.Errorf("failed to marshal request: %w", err)
	}

	apiURL := fmt.Sprintf("http://%s/prune", cfg.APIBind)
	req, err := http.NewRequest(http.MethodPost, apiURL, bytes.NewReader(bodyBytes))
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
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

	if resp.StatusCode != http.StatusOK {
		var errResp struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal(body, &errResp); err == nil {
			return fmt.Errorf("%s: %s", errResp.Error.Code, errResp.Error.Message)
		}
		return fmt.Errorf("request failed with status %d: %s", resp.StatusCode, string(body))
	}

	var result struct {
		RemovedEntries int64 `json:"removed_entries"`
		ReclaimedBytes int64 `json:"reclaimed_bytes"`
		RanVacuum      bool  `json:"ran_vacuum"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return fmt.Errorf("failed to parse response: %w", err)
	}

	if pruneDryRun {
		fmt.Printf("Dry run: would remove %d entries, reclaiming ~%d bytes\n",
			result.RemovedEntries, result.ReclaimedBytes)
	} else {
		fmt.Printf("Removed %d entries, reclaimed %d bytes, vacuum: %v\n",
			result.RemovedEntries, result.ReclaimedBytes, result.RanVacuum)
	}

	return nil
}
