package indexer

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/erichs/chromerang/internal/cache"
	"github.com/erichs/chromerang/internal/chrome"
	"github.com/erichs/chromerang/internal/config"
	"github.com/erichs/chromerang/internal/db"
	"github.com/erichs/chromerang/internal/embed"
	"github.com/erichs/chromerang/internal/extract"
	"github.com/erichs/chromerang/internal/urlutil"
)

// Indexer handles the indexing pipeline.
type Indexer struct {
	cfg         *config.Config
	db          *db.DB
	embedder    *embed.Embedder
	cache       *cache.Reader
	httpClient  *http.Client
	domainLimit *domainLimiter

	mu      sync.Mutex
	running bool
	stopCh  chan struct{}
	writeCh chan writeRequest

	// Counters for observability
	stats Stats
}

// Stats holds indexing statistics.
type Stats struct {
	mu              sync.RWMutex
	PagesDiscovered int64
	PagesIndexed    int64
	EmbeddingErrors int64
	CacheHits       int64
	CacheMisses     int64
	HTTPFetches     int64
}

// New creates a new Indexer.
func New(cfg *config.Config, database *db.DB, embedder *embed.Embedder) (*Indexer, error) {
	var cacheReader *cache.Reader
	if cfg.EnableCacheRead {
		var err error
		cacheReader, err = cache.NewFromProfilePath(cfg.ChromeProfilePath)
		if err != nil {
			log.Printf("Cache reader disabled: %v", err)
		}
	}

	return &Indexer{
		cfg:      cfg,
		db:       database,
		embedder: embedder,
		cache:    cacheReader,
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
		},
		domainLimit: newDomainLimiter(cfg.PerDomainRPS, 2),
		stopCh:      make(chan struct{}),
		writeCh:     make(chan writeRequest),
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
		PagesDiscovered: idx.stats.PagesDiscovered,
		PagesIndexed:    idx.stats.PagesIndexed,
		EmbeddingErrors: idx.stats.EmbeddingErrors,
		CacheHits:       idx.stats.CacheHits,
		CacheMisses:     idx.stats.CacheMisses,
		HTTPFetches:     idx.stats.HTTPFetches,
	}
}

// RunOnce performs a single indexing cycle.
func (idx *Indexer) RunOnce(ctx context.Context) error {
	runTS := time.Now().Unix()

	// Get last sync timestamp
	lastSyncTS, err := db.GetLastSyncTS(idx.db)
	if err != nil {
		return fmt.Errorf("failed to get last sync timestamp: %w", err)
	}

	// Discover recent visits
	visits, err := chrome.GetRecentVisitsForProfile(lastSyncTS, idx.cfg.ChromeProfilePath)
	if err != nil {
		return fmt.Errorf("failed to get recent visits: %w", err)
	}

	idx.stats.mu.Lock()
	idx.stats.PagesDiscovered += int64(len(visits))
	idx.stats.mu.Unlock()

	if len(visits) == 0 {
		if err := idx.withWrite(func() error {
			return db.SetLastIndexTS(idx.db, runTS)
		}); err != nil {
			return fmt.Errorf("failed to update last index timestamp: %w", err)
		}
		return nil
	}

	// Process visits with concurrency limit
	sem := make(chan struct{}, idx.cfg.MaxConcurrentFetches)
	var wg sync.WaitGroup
	var maxVisitTS int64

	for _, visit := range visits {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		if visit.VisitedTS > maxVisitTS {
			maxVisitTS = visit.VisitedTS
		}

		wg.Add(1)
		sem <- struct{}{}

		go func(v chrome.Visit) {
			defer wg.Done()
			defer func() { <-sem }()

			if err := idx.indexVisit(ctx, v); err != nil {
				log.Printf("Error indexing %s: %v", v.URL, err)
			}
		}(visit)
	}

	wg.Wait()

	// Update last sync timestamp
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

	// Run immediately on start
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

func (idx *Indexer) indexVisit(ctx context.Context, visit chrome.Visit) error {
	now := time.Now().Unix()
	canonicalURL := urlutil.Canonicalize(visit.URL)
	if canonicalURL == "" {
		canonicalURL = visit.URL
	}

	// Check if entry exists and if refresh is needed
	entry, err := db.GetEntryByURL(idx.db, canonicalURL)
	if err != nil {
		return err
	}

	refreshHours := int64(idx.cfg.ContentRefreshHours) * 3600
	needsRefresh := entry == nil || (now-entry.LastIndexTS) > refreshHours

	var body, contentHash string
	var title string = visit.Title

	if needsRefresh {
		// Try to fetch content
		html, err := idx.fetchContent(ctx, visit.URL)
		if err == nil && html != "" {
			extractedTitle, extractedBody, _ := extract.Extract(html, visit.URL)
			if extractedTitle != "" {
				title = extractedTitle
			}
			body = extractedBody
		}

		// Calculate content hash
		if body != "" {
			hash := sha256.Sum256([]byte(body))
			contentHash = hex.EncodeToString(hash[:])
		} else {
			hash := sha256.Sum256([]byte(""))
			contentHash = hex.EncodeToString(hash[:])
		}
	} else {
		// Reuse existing body and hash
		body = entry.Body
		contentHash = entry.ContentHash
	}

	// Upsert entry
	var entryID int64
	err = idx.withWrite(func() error {
		id, err := db.UpsertEntry(idx.db, canonicalURL, title, body, contentHash, visit.VisitedTS)
		if err != nil {
			return err
		}
		entryID = id
		return nil
	})
	if err != nil {
		return fmt.Errorf("failed to upsert entry: %w", err)
	}

	idx.stats.mu.Lock()
	idx.stats.PagesIndexed++
	idx.stats.mu.Unlock()

	// Generate embedding if body is non-empty and (hash changed or refresh due)
	hashChanged := entry == nil || entry.ContentHash != contentHash
	if body != "" && (hashChanged || needsRefresh) && idx.embedder != nil && idx.db.HasVecSupport() {
		embedding, err := idx.embedder.Embed(body)
		if err != nil {
			idx.stats.mu.Lock()
			idx.stats.EmbeddingErrors++
			idx.stats.mu.Unlock()
			log.Printf("Embedding error for %s: %v", visit.URL, err)
			if err := idx.withWrite(func() error {
				return db.SetHasEmbedding(idx.db, entryID, false)
			}); err != nil {
				log.Printf("SetHasEmbedding(false) error for %s: %v", visit.URL, err)
			}
		} else {
			if err := idx.withWrite(func() error {
				return db.UpsertVec(idx.db, entryID, embedding)
			}); err != nil {
				log.Printf("Vector insert error for %s: %v", visit.URL, err)
				if err := idx.withWrite(func() error {
					return db.SetHasEmbedding(idx.db, entryID, false)
				}); err != nil {
					log.Printf("SetHasEmbedding(false) error for %s: %v", visit.URL, err)
				}
			} else {
				if err := idx.withWrite(func() error {
					return db.SetHasEmbedding(idx.db, entryID, true)
				}); err != nil {
					log.Printf("SetHasEmbedding(true) error for %s: %v", visit.URL, err)
				}
			}
		}
	} else if body == "" || !idx.db.HasVecSupport() {
		if err := idx.withWrite(func() error {
			return db.SetHasEmbedding(idx.db, entryID, false)
		}); err != nil {
			log.Printf("SetHasEmbedding(false) error for %s: %v", visit.URL, err)
		}
	}

	return nil
}

func (idx *Indexer) fetchContent(ctx context.Context, targetURL string) (string, error) {
	// Try cache first
	if idx.cache != nil {
		data, err := idx.cache.Get(targetURL)
		if err == nil && data != nil {
			idx.stats.mu.Lock()
			idx.stats.CacheHits++
			idx.stats.mu.Unlock()
			return string(data), nil
		}
		idx.stats.mu.Lock()
		idx.stats.CacheMisses++
		idx.stats.mu.Unlock()
	}

	// Fall back to HTTP if enabled
	if idx.cfg.EnableHTTPFetch {
		return idx.httpFetch(ctx, targetURL)
	}

	return "", nil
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

func (idx *Indexer) httpFetch(ctx context.Context, targetURL string) (string, error) {
	parsed, err := url.Parse(targetURL)
	if err != nil {
		return "", err
	}
	if idx.domainLimit != nil {
		if err := idx.domainLimit.wait(ctx, parsed.Hostname()); err != nil {
			return "", err
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return "", err
	}

	req.Header.Set("User-Agent", "Chromerang/0.1")

	resp, err := idx.httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}

	idx.stats.mu.Lock()
	idx.stats.HTTPFetches++
	idx.stats.mu.Unlock()

	return string(body), nil
}
