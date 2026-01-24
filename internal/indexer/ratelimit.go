package indexer

import (
	"context"
	"math"
	"sync"
	"time"
)

type domainLimiter struct {
	mu      sync.Mutex
	buckets map[string]*tokenBucket
	rate    float64
	burst   int
}

func newDomainLimiter(rate float64, burst int) *domainLimiter {
	if rate <= 0 {
		return nil
	}
	return &domainLimiter{
		buckets: make(map[string]*tokenBucket),
		rate:    rate,
		burst:   burst,
	}
}

func (dl *domainLimiter) wait(ctx context.Context, host string) error {
	if dl == nil || dl.rate <= 0 {
		return nil
	}
	if host == "" {
		host = "unknown"
	}

	dl.mu.Lock()
	bucket := dl.buckets[host]
	if bucket == nil {
		bucket = newTokenBucket(dl.rate, dl.burst)
		dl.buckets[host] = bucket
	}
	dl.mu.Unlock()

	return bucket.wait(ctx)
}

type tokenBucket struct {
	mu     sync.Mutex
	tokens float64
	last   time.Time
	rate   float64
	burst  float64
}

func newTokenBucket(rate float64, burst int) *tokenBucket {
	return &tokenBucket{
		tokens: float64(burst),
		last:   time.Now(),
		rate:   rate,
		burst:  float64(burst),
	}
}

func (tb *tokenBucket) wait(ctx context.Context) error {
	for {
		tb.mu.Lock()
		now := time.Now()
		elapsed := now.Sub(tb.last).Seconds()
		tb.tokens = math.Min(tb.burst, tb.tokens+elapsed*tb.rate)
		tb.last = now

		if tb.tokens >= 1 {
			tb.tokens -= 1
			tb.mu.Unlock()
			return nil
		}

		waitSeconds := (1 - tb.tokens) / tb.rate
		if waitSeconds < 0 {
			waitSeconds = 0
		}
		tb.mu.Unlock()

		timer := time.NewTimer(time.Duration(waitSeconds * float64(time.Second)))
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}
