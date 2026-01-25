package daemon

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"strconv"
	"syscall"
	"time"

	"github.com/erichs/chromerang/internal/api"
	"github.com/erichs/chromerang/internal/config"
	"github.com/erichs/chromerang/internal/db"
	"github.com/erichs/chromerang/internal/embed"
	"github.com/erichs/chromerang/internal/indexer"
)

// Daemon represents the chromerang background service.
type Daemon struct {
	cfg      *config.Config
	ctx      context.Context
	cancel   context.CancelFunc
	db       *db.DB
	embedder *embed.Embedder
	indexer  *indexer.Indexer
	api      *api.Server
}

// New creates a new daemon instance.
func New(cfg *config.Config) (*Daemon, error) {
	if err := config.EnsureDataDir(); err != nil {
		return nil, fmt.Errorf("failed to create data directory: %w", err)
	}

	// Open database
	database, err := db.OpenDefault()
	if err != nil {
		return nil, fmt.Errorf("failed to open database: %w", err)
	}

	// Initialize schema
	if err := db.Migrate(database); err != nil {
		if closeErr := database.Close(); closeErr != nil {
			log.Printf("failed to close database after migrate error: %v", closeErr)
		}
		return nil, fmt.Errorf("failed to migrate database: %w", err)
	}

	if database.HasVecSupport() {
		log.Printf("sqlite-vec enabled")
	} else {
		log.Printf("sqlite-vec disabled (extension not loaded)")
	}

	// Initialize embedder (may fail if model not available)
	var embedder *embed.Embedder
	embedder, err = embed.New(cfg)
	if err != nil {
		log.Printf("Embedding disabled: %v", err)
	}

	// Create indexer
	idx, err := indexer.New(cfg, database, embedder)
	if err != nil {
		if closeErr := database.Close(); closeErr != nil {
			log.Printf("failed to close database after indexer error: %v", closeErr)
		}
		return nil, fmt.Errorf("failed to create indexer: %w", err)
	}

	// Create API server
	statsProvider := func() api.IndexerStats {
		if idx == nil {
			return api.IndexerStats{}
		}
		stats := idx.GetStats()
		return api.IndexerStats{
			PagesDiscovered: stats.PagesDiscovered,
			PagesIndexed:    stats.PagesIndexed,
			EmbeddingErrors: stats.EmbeddingErrors,
			CacheHits:       stats.CacheHits,
			CacheMisses:     stats.CacheMisses,
			HTTPFetches:     stats.HTTPFetches,
		}
	}

	apiServer := api.New(cfg, database, embedder, statsProvider)

	ctx, cancel := context.WithCancel(context.Background())
	return &Daemon{
		cfg:      cfg,
		ctx:      ctx,
		cancel:   cancel,
		db:       database,
		embedder: embedder,
		indexer:  idx,
		api:      apiServer,
	}, nil
}

// Run starts the daemon and blocks until stopped.
func (d *Daemon) Run() error {
	// Start indexer
	d.indexer.Start()

	// Start API server in goroutine
	errCh := make(chan error, 1)
	go func() {
		if err := d.api.Start(); err != nil {
			errCh <- err
		}
	}()

	// Wait for shutdown or error
	select {
	case <-d.ctx.Done():
		// Graceful shutdown
		log.Println("Shutting down daemon...")
		d.indexer.Stop()

		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := d.api.Stop(shutdownCtx); err != nil {
			log.Printf("API shutdown error: %v", err)
		}

		if d.embedder != nil {
			if err := d.embedder.Close(); err != nil {
				log.Printf("embedder shutdown error: %v", err)
			}
		}
		if err := d.db.Close(); err != nil {
			log.Printf("database close error: %v", err)
		}
		return nil

	case err := <-errCh:
		return fmt.Errorf("API server error: %w", err)
	}
}

// Stop gracefully shuts down the daemon.
func (d *Daemon) Stop() {
	d.cancel()
}

// Start launches the daemon in the background.
func Start(cfg *config.Config) error {
	pidPath, err := config.PidPath()
	if err != nil {
		return err
	}

	// Check if already running
	if pid, err := readPid(pidPath); err == nil {
		if processExists(pid) {
			return fmt.Errorf("daemon already running (pid %d)", pid)
		}
	}

	// Launch background process
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("failed to get executable path: %w", err)
	}

	// #nosec G204 -- executable path is resolved from os.Executable.
	cmd := exec.Command(exe, "daemon", "start", "--foreground")
	cmd.Stdout = nil
	cmd.Stderr = nil
	cmd.Stdin = nil
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setsid: true,
	}

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("failed to start daemon: %w", err)
	}

	// Write pidfile
	if err := os.WriteFile(pidPath, []byte(strconv.Itoa(cmd.Process.Pid)), 0600); err != nil {
		return fmt.Errorf("failed to write pidfile: %w", err)
	}

	fmt.Printf("Daemon started (pid %d)\n", cmd.Process.Pid)
	return nil
}

// Stop sends SIGTERM to the running daemon.
func Stop(cfg *config.Config) error {
	pidPath, err := config.PidPath()
	if err != nil {
		return err
	}

	pid, err := readPid(pidPath)
	if err != nil {
		return fmt.Errorf("daemon not running: %w", err)
	}

	proc, err := os.FindProcess(pid)
	if err != nil {
		return fmt.Errorf("failed to find process: %w", err)
	}

	if err := proc.Signal(syscall.SIGTERM); err != nil {
		return fmt.Errorf("failed to send signal: %w", err)
	}

	_ = os.Remove(pidPath)
	return nil
}

func readPid(path string) (int, error) {
	// #nosec G304 -- pid path is controlled by config.PidPath().
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(string(data))
}

func processExists(pid int) bool {
	proc, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	// Signal 0 checks if process exists
	return proc.Signal(syscall.Signal(0)) == nil
}
