package indexer

import (
	"context"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/erichs/chromerang/internal/chrome"
	"github.com/erichs/chromerang/internal/config"
	"github.com/erichs/chromerang/internal/db"
	"github.com/erichs/chromerang/internal/urlutil"
)

// Indexer handles the indexing pipeline.
type Indexer struct {
	cfg *config.Config
	db  *db.DB

	mu      sync.Mutex
	running bool
	stopCh  chan struct{}
	writeCh chan writeRequest

	// Counters for observability
	stats Stats
}

// Stats holds indexing statistics.
type Stats struct {
	mu                sync.RWMutex
	PagesDiscovered   int64
	PagesIndexed      int64
	TypedTermsIndexed int64
}

// New creates a new Indexer.
func New(cfg *config.Config, database *db.DB) (*Indexer, error) {
	return &Indexer{
		cfg:     cfg,
		db:      database,
		stopCh:  make(chan struct{}),
		writeCh: make(chan writeRequest),
	}, nil
}

// Start begins the indexing background loop.
func (idx *Indexer) Start() {
	idx.mu.Lock()
	if idx.running {
		idx.mu.Unlock()
		return
	}
	idx.running = true
	idx.mu.Unlock()

	go idx.writeLoop()
	go idx.loop()
}

// Stop stops the indexing loop.
func (idx *Indexer) Stop() {
	idx.mu.Lock()
	if !idx.running {
		idx.mu.Unlock()
		return
	}
	idx.running = false
	idx.mu.Unlock()

	close(idx.stopCh)
}

// GetStats returns current statistics.
func (idx *Indexer) GetStats() Stats {
	idx.stats.mu.RLock()
	defer idx.stats.mu.RUnlock()
	return Stats{
		PagesDiscovered:   idx.stats.PagesDiscovered,
		PagesIndexed:      idx.stats.PagesIndexed,
		TypedTermsIndexed: idx.stats.TypedTermsIndexed,
	}
}

// RunOnce performs a single indexing cycle.
func (idx *Indexer) RunOnce(ctx context.Context) error {
	runTS := time.Now().Unix()

	lastSyncTS, err := db.GetLastSyncTS(idx.db)
	if err != nil {
		return fmt.Errorf("failed to get last sync timestamp: %w", err)
	}

	entries, err := chrome.GetRecentEntriesForProfile(lastSyncTS, idx.cfg.ChromeProfilePath)
	if err != nil {
		return fmt.Errorf("failed to get recent history entries: %w", err)
	}

	idx.stats.mu.Lock()
	idx.stats.PagesDiscovered += int64(len(entries))
	idx.stats.mu.Unlock()

	if len(entries) == 0 {
		if err := idx.withWrite(func() error {
			return db.SetLastIndexTS(idx.db, runTS)
		}); err != nil {
			return fmt.Errorf("failed to update last index timestamp: %w", err)
		}
		return nil
	}

	var maxVisitTS int64
	for _, entry := range entries {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		if entry.LastVisitTS > maxVisitTS {
			maxVisitTS = entry.LastVisitTS
		}

		canonicalURL := urlutil.Canonicalize(entry.URL)
		if canonicalURL == "" {
			canonicalURL = entry.URL
		}
		urlTokens := urlutil.Tokens(entry.URL)
		firstVisit := entry.FirstVisitTS
		if firstVisit == 0 {
			firstVisit = entry.LastVisitTS
		}

		typedTerms := strings.TrimSpace(entry.TypedTerms)
		if err := idx.withWrite(func() error {
			_, err := db.UpsertEntry(
				idx.db,
				canonicalURL,
				entry.Title,
				entry.VisitCount,
				entry.LastVisitTS,
				firstVisit,
				runTS,
				urlTokens,
				typedTerms,
			)
			return err
		}); err != nil {
			log.Printf("Error indexing %s: %v", entry.URL, err)
			continue
		}

		idx.stats.mu.Lock()
		idx.stats.PagesIndexed++
		if typedTerms != "" {
			idx.stats.TypedTermsIndexed += int64(len(strings.Fields(typedTerms)))
		}
		idx.stats.mu.Unlock()
	}

	if maxVisitTS > 0 {
		if err := idx.withWrite(func() error {
			return db.SetLastSyncTS(idx.db, maxVisitTS)
		}); err != nil {
			return fmt.Errorf("failed to update last sync timestamp: %w", err)
		}
	}

	if err := idx.withWrite(func() error {
		return db.SetLastIndexTS(idx.db, runTS)
	}); err != nil {
		return fmt.Errorf("failed to update last index timestamp: %w", err)
	}

	return nil
}

func (idx *Indexer) loop() {
	ticker := time.NewTicker(time.Duration(idx.cfg.PollIntervalMinutes) * time.Minute)
	defer ticker.Stop()

	ctx := context.Background()
	if err := idx.RunOnce(ctx); err != nil {
		log.Printf("Indexing error: %v", err)
	}

	for {
		select {
		case <-idx.stopCh:
			return
		case <-ticker.C:
			if err := idx.RunOnce(ctx); err != nil {
				log.Printf("Indexing error: %v", err)
			}
		}
	}
}

type writeRequest struct {
	fn   func() error
	resp chan error
}

func (idx *Indexer) writeLoop() {
	for req := range idx.writeCh {
		err := req.fn()
		req.resp <- err
		close(req.resp)
	}
}

func (idx *Indexer) withWrite(fn func() error) error {
	if idx.writeCh == nil {
		return fn()
	}
	req := writeRequest{
		fn:   fn,
		resp: make(chan error, 1),
	}
	idx.writeCh <- req
	return <-req.resp
}
