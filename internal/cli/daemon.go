package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/erichs/chromerang/internal/config"
	"github.com/erichs/chromerang/internal/daemon"
	"github.com/spf13/cobra"
)

var daemonForeground bool

var daemonCmd = &cobra.Command{
	Use:   "daemon",
	Short: "Manage the chromerang daemon",
	Long:  `Start, stop, or check the status of the chromerang background daemon.`,
}

var daemonStartCmd = &cobra.Command{
	Use:   "start",
	Short: "Start the daemon",
	RunE:  runDaemonStart,
}

var daemonStopCmd = &cobra.Command{
	Use:   "stop",
	Short: "Stop the daemon",
	RunE:  runDaemonStop,
}

var daemonStatusCmd = &cobra.Command{
	Use:   "status",
	Short: "Show daemon status",
	RunE:  runDaemonStatus,
}

var daemonRestartCmd = &cobra.Command{
	Use:   "restart",
	Short: "Restart the daemon",
	RunE:  runDaemonRestart,
}

func init() {
	daemonStartCmd.Flags().BoolVar(&daemonForeground, "foreground", false, "Run in foreground instead of background")

	daemonCmd.AddCommand(daemonStartCmd)
	daemonCmd.AddCommand(daemonStopCmd)
	daemonCmd.AddCommand(daemonStatusCmd)
	daemonCmd.AddCommand(daemonRestartCmd)
}

func runDaemonStart(cmd *cobra.Command, args []string) error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("failed to load config: %w", err)
	}

	if daemonForeground {
		return runForeground(cfg)
	}

	return daemon.Start(cfg)
}

func runForeground(cfg *config.Config) error {
	d, err := daemon.New(cfg)
	if err != nil {
		return fmt.Errorf("failed to create daemon: %w", err)
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		<-sigCh
		fmt.Println("\nShutting down...")
		d.Stop()
	}()

	fmt.Printf("Starting chromerang daemon on %s\n", cfg.APIBind)
	return d.Run()
}

func runDaemonStop(cmd *cobra.Command, args []string) error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("failed to load config: %w", err)
	}

	if err := daemon.Stop(cfg); err != nil {
		return fmt.Errorf("failed to stop daemon: %w", err)
	}

	fmt.Println("Daemon stopped")
	return nil
}

func runDaemonStatus(cmd *cobra.Command, args []string) error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("failed to load config: %w", err)
	}

	apiURL := fmt.Sprintf("http://%s/health", cfg.APIBind)
	req, err := http.NewRequest(http.MethodGet, apiURL, nil)
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}

	if cfg.APIAuthToken != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.APIAuthToken)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		fmt.Println("Daemon is not running")
		return nil
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("failed to read response: %w", err)
	}

	var health struct {
		Status         string `json:"status"`
		Version        string `json:"version"`
		IndexSizeBytes int64  `json:"index_size_bytes"`
		Entries        int64  `json:"entries"`
		LastIndexTS    int64  `json:"last_index_ts"`
	}
	if err := json.Unmarshal(body, &health); err != nil {
		return fmt.Errorf("failed to parse response: %w", err)
	}

	fmt.Printf("Status: %s\n", health.Status)
	fmt.Printf("Version: %s\n", health.Version)
	fmt.Printf("Index size: %d bytes\n", health.IndexSizeBytes)
	fmt.Printf("Entries: %d\n", health.Entries)
	fmt.Printf("Last indexed: %d\n", health.LastIndexTS)

	return nil
}

func runDaemonRestart(cmd *cobra.Command, args []string) error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("failed to load config: %w", err)
	}

	_ = daemon.Stop(cfg)
	return daemon.Start(cfg)
}
