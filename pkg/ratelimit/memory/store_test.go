package memory

import (
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/ratelimit"
)

var (
	httpLimit  = ratelimit.Limit{Capacity: 90, RefillRate: 30}
	loginLimit = ratelimit.Limit{Capacity: 5, RefillRate: 0.1}
)

// newTestStore returns a store whose clock only moves when the test advances it.
func newTestStore(t *testing.T) (*store, *time.Time) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	s := New(t.Context()).(*store)
	s.now = func() time.Time { return now }
	t.Cleanup(func() { _ = s.Close() })
	return s, &now
}

func take(t *testing.T, s *store, key string, limit ratelimit.Limit, cost uint64) *ratelimit.Result {
	t.Helper()
	result, err := s.Take(t.Context(), key, limit, cost)
	require.NoError(t, err)
	return result
}

func TestTake(t *testing.T) {
	tests := []struct {
		name string
		// taken is the cost taken with httpLimit before the checked take.
		taken   uint64
		advance time.Duration
		// limit is the checked take's limit; httpLimit if unset.
		limit     ratelimit.Limit
		cost      uint64
		expect    ratelimit.Result
		expectErr string
	}{
		{
			name:   "full bucket allows",
			cost:   1,
			expect: ratelimit.Result{Allowed: true, Limit: 90, Remaining: 89, ResetAfter: httpLimit.TimeToRefill(1)},
		},
		{
			name:   "empty bucket rejects",
			taken:  90,
			cost:   1,
			expect: ratelimit.Result{Limit: 90, RetryAfter: httpLimit.TimeToRefill(1), ResetAfter: 3 * time.Second},
		},
		{
			name:    "refill is lazy",
			taken:   90,
			advance: 500 * time.Millisecond,
			cost:    15,
			expect:  ratelimit.Result{Allowed: true, Limit: 90, ResetAfter: 3 * time.Second},
		},
		{
			name:    "refill stops at the capacity",
			taken:   90,
			advance: time.Hour,
			cost:    1,
			expect:  ratelimit.Result{Allowed: true, Limit: 90, Remaining: 89, ResetAfter: httpLimit.TimeToRefill(1)},
		},
		{
			name:  "rejected take removes nothing",
			taken: 80,
			cost:  20,
			expect: ratelimit.Result{
				Limit: 90, Remaining: 10, RetryAfter: httpLimit.TimeToRefill(10), ResetAfter: httpLimit.TimeToRefill(80),
			},
		},
		{
			name:   "cost above the capacity has no retry time",
			cost:   91,
			expect: ratelimit.Result{Limit: 90, Remaining: 90},
		},
		{
			name:   "a lowered capacity applies at once",
			taken:  5,
			limit:  ratelimit.Limit{Capacity: 10, RefillRate: 1},
			cost:   1,
			expect: ratelimit.Result{Allowed: true, Limit: 10, Remaining: 9, ResetAfter: time.Second},
		},
		{
			name:      "invalid limit",
			limit:     ratelimit.Limit{Capacity: 90},
			cost:      1,
			expectErr: "refill rate",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			s, now := newTestStore(t)
			if test.taken > 0 {
				take(t, s, "k", httpLimit, test.taken)
			}
			*now = now.Add(test.advance)

			limit := test.limit
			if limit == (ratelimit.Limit{}) {
				limit = httpLimit
			}

			result, err := s.Take(t.Context(), "k", limit, test.cost)
			if test.expectErr != "" {
				assert.ErrorContains(t, err, test.expectErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, test.expect, *result)
		})
	}
}

func TestTakeKeysAreIndependent(t *testing.T) {
	s, _ := newTestStore(t)

	take(t, s, "http:alice", httpLimit, 90)
	assert.False(t, take(t, s, "http:alice", httpLimit, 1).Allowed)
	assert.True(t, take(t, s, "http:bob", httpLimit, 1).Allowed)
	assert.Equal(t, uint64(4), take(t, s, "failed-login:alice", loginLimit, 1).Remaining)
}

func TestTakeConcurrent(t *testing.T) {
	s, _ := newTestStore(t)

	var allowed atomic.Int64
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 10; j++ {
				result, err := s.Take(t.Context(), "k", httpLimit, 1)
				if err == nil && result.Allowed {
					allowed.Add(1)
				}
			}
		}()
	}
	wg.Wait()

	// The clock doesn't move, so exactly the capacity is allowed.
	assert.Equal(t, int64(90), allowed.Load())
}

func TestRefund(t *testing.T) {
	tests := []struct {
		name string
		// taken is the cost taken before the refund; 0 leaves the key without a bucket.
		taken   uint64
		advance time.Duration
		// limit is the refund's limit; loginLimit if unset.
		limit  ratelimit.Limit
		refund uint64
		// expectRemaining is what a take of 1 leaves after the refund.
		expectRemaining uint64
		expectNoBucket  bool
		expectErr       string
	}{
		{name: "adds tokens back", taken: 3, refund: 1, expectRemaining: 2},
		{name: "stops at the capacity", taken: 3, refund: 10, expectRemaining: 4},
		{name: "includes refill since the last update", taken: 5, advance: 10 * time.Second, refund: 1, expectRemaining: 1},
		{name: "missing bucket isn't created", refund: 1, expectNoBucket: true},
		{name: "invalid limit", limit: ratelimit.Limit{Capacity: 5}, refund: 1, expectErr: "refill rate"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			s, now := newTestStore(t)
			if test.taken > 0 {
				take(t, s, "k", loginLimit, test.taken)
			}
			*now = now.Add(test.advance)

			limit := test.limit
			if limit == (ratelimit.Limit{}) {
				limit = loginLimit
			}

			err := s.Refund(t.Context(), "k", limit, test.refund)
			if test.expectErr != "" {
				assert.ErrorContains(t, err, test.expectErr)
				return
			}
			require.NoError(t, err)

			if test.expectNoBucket {
				assert.NotContains(t, s.buckets, "k")
				return
			}
			assert.Equal(t, test.expectRemaining, take(t, s, "k", loginLimit, 1).Remaining)
		})
	}
}

func TestPeek(t *testing.T) {
	tests := []struct {
		name string
		// taken is the cost taken before the peek; 0 leaves the key without a bucket.
		taken   uint64
		advance time.Duration
		limit   ratelimit.Limit
		expect  *ratelimit.Result
		// expectNoBucket is true if the key has no bucket after the peek.
		expectNoBucket bool
		expectErr      string
	}{
		{
			name:           "missing bucket is full and isn't created",
			limit:          loginLimit,
			expect:         &ratelimit.Result{Allowed: true, Limit: 5, Remaining: 5},
			expectNoBucket: true,
		},
		{
			name:   "reads tokens left",
			taken:  3,
			limit:  loginLimit,
			expect: &ratelimit.Result{Allowed: true, Limit: 5, Remaining: 2, ResetAfter: 30 * time.Second},
		},
		{
			name:   "empty bucket",
			taken:  5,
			limit:  loginLimit,
			expect: &ratelimit.Result{Limit: 5, RetryAfter: 10 * time.Second, ResetAfter: 50 * time.Second},
		},
		{
			name:    "includes refill since the last update",
			taken:   5,
			advance: 15 * time.Second,
			limit:   loginLimit,
			expect:  &ratelimit.Result{Allowed: true, Limit: 5, Remaining: 1, ResetAfter: 35 * time.Second},
		},
		{name: "invalid limit", limit: ratelimit.Limit{Capacity: 5}, expectErr: "refill rate"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			s, now := newTestStore(t)
			if test.taken > 0 {
				take(t, s, "k", loginLimit, test.taken)
			}
			type snapshot struct {
				tokens          float64
				updated, fullAt time.Time
			}
			var before snapshot
			if b, ok := s.buckets["k"]; ok {
				before = snapshot{b.tokens, b.updated, b.fullAt}
			}
			*now = now.Add(test.advance)

			result, err := s.Peek(t.Context(), "k", test.limit)
			if test.expectErr != "" {
				assert.ErrorContains(t, err, test.expectErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, test.expect, result)

			if test.expectNoBucket {
				assert.NotContains(t, s.buckets, "k")
				return
			}
			b := s.buckets["k"]
			assert.Equal(t, before, snapshot{b.tokens, b.updated, b.fullAt}, "the bucket isn't changed")
		})
	}
}

func TestPeekSweptBucket(t *testing.T) {
	s, _ := newTestStore(t)
	take(t, s, "k", loginLimit, 1)
	b := s.buckets["k"]
	b.tokens = 0
	b.removed = true

	result, err := s.Peek(t.Context(), "k", loginLimit)
	require.NoError(t, err)
	assert.Equal(t, uint64(5), result.Remaining, "a swept bucket was full")
}

// sweepStep takes or refunds tokens on a key, after moving the clock forward.
type sweepStep struct {
	key     string
	limit   ratelimit.Limit
	advance time.Duration
	take    uint64
	refund  uint64
}

func TestSweep(t *testing.T) {
	tests := []struct {
		name string
		// steps run in order, then the clock moves by advance and the sweep runs.
		steps       []sweepStep
		advance     time.Duration
		expectKept  []string
		expectSwept []string
		// expectRebuilt is whether the sweep removed more than half the buckets and moved the rest to a new map.
		expectRebuilt bool
	}{
		{
			name: "each bucket is swept on its own refill time",
			steps: []sweepStep{
				{key: "http:alice", limit: httpLimit, take: 90},
				{key: "failed-login:alice", limit: loginLimit, take: 5},
			},
			advance:     10 * time.Second,
			expectKept:  []string{"failed-login:alice"},
			expectSwept: []string{"http:alice"},
		},
		{
			name: "every bucket is swept once full",
			steps: []sweepStep{
				{key: "http:alice", limit: httpLimit, take: 90},
				{key: "failed-login:alice", limit: loginLimit, take: 5},
			},
			advance:       50 * time.Second,
			expectSwept:   []string{"http:alice", "failed-login:alice"},
			expectRebuilt: true,
		},
		{
			name: "survivors move to a new map when most buckets are swept",
			steps: []sweepStep{
				{key: "a", limit: httpLimit, take: 1},
				{key: "b", limit: httpLimit, take: 1},
				{key: "c", limit: httpLimit, take: 1},
				{key: "kept", limit: loginLimit, take: 1},
			},
			advance:       time.Second,
			expectKept:    []string{"kept"},
			expectSwept:   []string{"a", "b", "c"},
			expectRebuilt: true,
		},
		{
			name: "the map is kept when half the buckets are swept",
			steps: []sweepStep{
				{key: "a", limit: httpLimit, take: 1},
				{key: "b", limit: httpLimit, take: 1},
				{key: "kept-1", limit: loginLimit, take: 1},
				{key: "kept-2", limit: loginLimit, take: 1},
			},
			advance:     time.Second,
			expectKept:  []string{"kept-1", "kept-2"},
			expectSwept: []string{"a", "b"},
		},
		{
			name: "a bucket used again isn't full yet",
			steps: []sweepStep{
				{key: "k", limit: httpLimit, take: 90},
				{key: "k", limit: httpLimit, advance: 10 * time.Second, take: 1},
			},
			expectKept: []string{"k"},
		},
		{
			name:       "a bucket one token short of full is kept",
			steps:      []sweepStep{{key: "failed-login:alice", limit: loginLimit, take: 1}},
			expectKept: []string{"failed-login:alice"},
		},
		{
			name: "a bucket refunded to full is swept",
			steps: []sweepStep{
				{key: "failed-login:alice", limit: loginLimit, take: 1},
				{key: "failed-login:alice", limit: loginLimit, refund: 1},
			},
			expectSwept: []string{"failed-login:alice"},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			s, now := newTestStore(t)
			limits := map[string]ratelimit.Limit{}
			for _, step := range test.steps {
				*now = now.Add(step.advance)
				limits[step.key] = step.limit
				if step.take > 0 {
					take(t, s, step.key, step.limit, step.take)
				}
				if step.refund > 0 {
					require.NoError(t, s.Refund(t.Context(), step.key, step.limit, step.refund))
				}
			}

			kept := map[string]*bucket{}
			for _, key := range test.expectKept {
				kept[key] = s.buckets[key]
			}
			before := reflect.ValueOf(s.buckets).UnsafePointer()

			*now = now.Add(test.advance)
			s.sweep()

			assert.Equal(t, test.expectRebuilt, reflect.ValueOf(s.buckets).UnsafePointer() != before)
			for key, b := range kept {
				assert.Same(t, b, s.buckets[key], "kept buckets keep their state")
			}
			for _, key := range test.expectSwept {
				assert.NotContains(t, s.buckets, key)
				// A swept key starts again with a full bucket.
				assert.Equal(t, limits[key].Capacity-1, take(t, s, key, limits[key], 1).Remaining, key)
			}
		})
	}
}

func TestTakeRetriesSweptBucket(t *testing.T) {
	s, _ := newTestStore(t)

	take(t, s, "k", httpLimit, 1)

	// Simulate a take that looked the bucket up just before the sweep removed it.
	stale := s.buckets["k"]
	stale.removed = true
	delete(s.buckets, "k")

	result := take(t, s, "k", httpLimit, 1)
	assert.True(t, result.Allowed)
	assert.Equal(t, uint64(89), result.Remaining)
	assert.NotSame(t, stale, s.buckets["k"])
}

func TestClose(t *testing.T) {
	s := New(t.Context()).(*store)

	require.NoError(t, s.Close())
	_, open := <-s.sweepDone
	assert.False(t, open)
	require.NoError(t, s.Close())
}
