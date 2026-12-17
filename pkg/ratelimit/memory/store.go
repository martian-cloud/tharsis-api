// Package memory provides an in-process token bucket rate limit store; each process keeps its own buckets.
package memory

import (
	"context"
	"math"
	"sync"
	"time"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/ratelimit"
)

const sweepInterval = time.Minute

var _ ratelimit.Store = (*store)(nil)

type store struct {
	now     func() time.Time
	mu      sync.RWMutex
	buckets map[string]*bucket

	stopSweep context.CancelFunc
	sweepDone chan struct{}
	closeOnce sync.Once
}

type bucket struct {
	mu      sync.Mutex
	tokens  float64
	updated time.Time
	// fullAt is when the bucket will be full again, so the sweep can forget it.
	fullAt time.Time
	// removed tells a take still holding a swept bucket to retry with the key's current one.
	removed bool
}

// New creates an in-memory store that removes refilled buckets until ctx is done or the store is closed.
func New(ctx context.Context) ratelimit.Store {
	ctx, cancel := context.WithCancel(ctx)
	s := &store{
		now:       time.Now,
		buckets:   make(map[string]*bucket),
		stopSweep: cancel,
		sweepDone: make(chan struct{}),
	}

	go s.sweepLoop(ctx)

	return s
}

func (s *store) Take(_ context.Context, key string, limit ratelimit.Limit, cost uint64) (*ratelimit.Result, error) {
	if err := limit.Validate(); err != nil {
		return nil, err
	}

	for {
		b := s.getBucket(key, limit)

		b.mu.Lock()
		if b.removed {
			b.mu.Unlock()
			continue
		}
		result := b.take(s.now(), limit, cost)
		b.mu.Unlock()

		return result, nil
	}
}

func (s *store) Peek(_ context.Context, key string, limit ratelimit.Limit) (*ratelimit.Result, error) {
	if err := limit.Validate(); err != nil {
		return nil, err
	}

	// A missing or swept bucket is full.
	tokens := float64(limit.Capacity)

	s.mu.RLock()
	b, ok := s.buckets[key]
	s.mu.RUnlock()
	if ok {
		b.mu.Lock()
		if !b.removed {
			tokens = b.refilledTokens(s.now(), limit)
		}
		b.mu.Unlock()
	}

	result := &ratelimit.Result{
		Allowed:    tokens >= 1,
		Limit:      limit.Capacity,
		Remaining:  uint64(math.Floor(tokens)),
		ResetAfter: limit.TimeToRefill(float64(limit.Capacity) - tokens),
	}
	if !result.Allowed {
		result.RetryAfter = limit.TimeToRefill(1 - tokens)
	}
	return result, nil
}

func (s *store) Refund(_ context.Context, key string, limit ratelimit.Limit, tokens uint64) error {
	if err := limit.Validate(); err != nil {
		return err
	}

	s.mu.RLock()
	b, ok := s.buckets[key]
	s.mu.RUnlock()
	if !ok {
		return nil
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	// A swept bucket was full, and the key's next take starts a full one.
	if !b.removed {
		now := s.now()
		b.refill(now, limit)
		b.tokens = math.Min(float64(limit.Capacity), b.tokens+float64(tokens))
		b.fullAt = now.Add(limit.TimeToRefill(float64(limit.Capacity) - b.tokens))
	}

	return nil
}

// Close stops the background sweep and waits for it to finish.
func (s *store) Close() error {
	s.closeOnce.Do(func() {
		s.stopSweep()
		<-s.sweepDone
	})
	return nil
}

func (s *store) getBucket(key string, limit ratelimit.Limit) *bucket {
	s.mu.RLock()
	b, ok := s.buckets[key]
	s.mu.RUnlock()
	if ok {
		return b
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if b, ok = s.buckets[key]; ok {
		return b
	}

	now := s.now()
	b = &bucket{tokens: float64(limit.Capacity), updated: now, fullAt: now}
	s.buckets[key] = b
	return b
}

func (b *bucket) take(now time.Time, limit ratelimit.Limit, cost uint64) *ratelimit.Result {
	b.refill(now, limit)

	result := &ratelimit.Result{Limit: limit.Capacity}

	requested := float64(cost)
	switch {
	case requested <= b.tokens:
		b.tokens -= requested
		result.Allowed = true
	case cost <= limit.Capacity:
		result.RetryAfter = limit.TimeToRefill(requested - b.tokens)
	}

	result.Remaining = uint64(math.Floor(b.tokens))
	result.ResetAfter = limit.TimeToRefill(float64(limit.Capacity) - b.tokens)
	b.fullAt = now.Add(result.ResetAfter)

	return result
}

func (b *bucket) refill(now time.Time, limit ratelimit.Limit) {
	b.tokens = b.refilledTokens(now, limit)
	if now.After(b.updated) {
		b.updated = now
	}
}

// refilledTokens returns the bucket's tokens at now without changing it. They are capped on every call, so a
// lowered capacity applies at once.
func (b *bucket) refilledTokens(now time.Time, limit ratelimit.Limit) float64 {
	tokens := b.tokens
	if elapsed := now.Sub(b.updated); elapsed > 0 {
		tokens += elapsed.Seconds() * limit.RefillRate
	}
	return math.Min(float64(limit.Capacity), tokens)
}

func (s *store) sweepLoop(ctx context.Context) {
	defer close(s.sweepDone)

	ticker := time.NewTicker(sweepInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.sweep()
		}
	}
}

// sweep removes full buckets. The scan holds the read lock, which still stalls takes: a take for a new key needs
// the write lock, and once a writer waits, Go's RWMutex queues new readers behind it.
func (s *store) sweep() {
	now := s.now()

	var full []string
	s.mu.RLock()
	for key, b := range s.buckets {
		b.mu.Lock()
		if !now.Before(b.fullAt) {
			full = append(full, key)
		}
		b.mu.Unlock()
	}
	s.mu.RUnlock()

	if len(full) == 0 {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	before := len(s.buckets)
	for _, key := range full {
		b, ok := s.buckets[key]
		if !ok {
			continue
		}
		b.mu.Lock()
		// Checked again, since a take may have used the bucket after the scan.
		if !now.Before(b.fullAt) {
			b.removed = true
			delete(s.buckets, key)
		}
		b.mu.Unlock()
	}

	// Go maps never shrink, so after a flood of keys the survivors move to a new map to free the memory.
	if len(s.buckets) < before/2 {
		buckets := make(map[string]*bucket, len(s.buckets))
		for key, b := range s.buckets {
			buckets[key] = b
		}
		s.buckets = buckets
	}
}
