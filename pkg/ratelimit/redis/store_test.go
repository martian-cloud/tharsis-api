package redis

import (
	"net"
	"strconv"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/ratelimit"
)

var (
	httpLimit  = ratelimit.Limit{Capacity: 90, RefillRate: 30}
	loginLimit = ratelimit.Limit{Capacity: 5, RefillRate: 0.1}
)

// newTestStore runs the store against an in-process Redis whose clock only moves when the test sets it.
func newTestStore(t *testing.T) (ratelimit.Store, *miniredis.Miniredis, time.Time) {
	server := miniredis.RunT(t)
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	server.SetTime(now)

	s, err := New("redis://" + server.Addr())
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })
	return s, server, now
}

func take(t *testing.T, s ratelimit.Store, key string, limit ratelimit.Limit, cost uint64) *ratelimit.Result {
	t.Helper()
	result, err := s.Take(t.Context(), key, limit, cost)
	require.NoError(t, err)
	return result
}

func TestNew(t *testing.T) {
	tests := []struct {
		name      string
		endpoint  string
		expectErr string
	}{
		// Connections are opened on first use, so an unreachable Redis doesn't fail New.
		{name: "redis URL", endpoint: "redis://127.0.0.1:1"},
		{name: "TLS URL with password", endpoint: "rediss://:secret@cache.example.com:6379/0"},
		{name: "empty", expectErr: "endpoint is required"},
		{name: "host and port without a scheme", endpoint: "cache.example.com:6379", expectErr: "must start with redis://"},
		{name: "other scheme", endpoint: "http://cache.example.com:6379", expectErr: "must start with redis://"},
		{name: "no host", endpoint: "redis://", expectErr: "must include a host"},
		{name: "unparsable", endpoint: "redis://:secret@[bad", expectErr: "not a valid URL"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			s, err := New(test.endpoint)
			if test.expectErr != "" {
				require.ErrorContains(t, err, test.expectErr)
				assert.NotContains(t, err.Error(), "secret", "errors must not include the endpoint's password")
				assert.Nil(t, s)
				return
			}
			require.NoError(t, err)
			assert.True(t, s.(*store).pool.Wait, "callers wait for a connection instead of failing open under load")
			require.NoError(t, s.Close())
		})
	}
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
		// expectUnchanged is set for denied takes, which must not write: same tokens, timestamp and TTL, and a
		// missing bucket stays missing.
		expectUnchanged bool
	}{
		{
			name:   "full bucket allows",
			cost:   1,
			expect: ratelimit.Result{Allowed: true, Limit: 90, Remaining: 89, ResetAfter: 33334 * time.Microsecond},
		},
		{
			// Times are rounded up to the microsecond.
			name:            "empty bucket rejects",
			taken:           90,
			cost:            1,
			expect:          ratelimit.Result{Limit: 90, RetryAfter: 33334 * time.Microsecond, ResetAfter: 3 * time.Second},
			expectUnchanged: true,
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
			expect:  ratelimit.Result{Allowed: true, Limit: 90, Remaining: 89, ResetAfter: 33334 * time.Microsecond},
		},
		{
			name:  "rejected take removes nothing",
			taken: 80,
			cost:  20,
			expect: ratelimit.Result{
				Limit: 90, Remaining: 10, RetryAfter: 333334 * time.Microsecond, ResetAfter: 2666667 * time.Microsecond,
			},
			expectUnchanged: true,
		},
		{
			// The refill since the last take would change the stored timestamp if a denied take wrote.
			name:    "rejected take after some refill writes nothing",
			taken:   80,
			advance: 10 * time.Millisecond,
			cost:    20,
			expect: ratelimit.Result{
				Limit: 90, Remaining: 10, RetryAfter: 323334 * time.Microsecond, ResetAfter: 2656667 * time.Microsecond,
			},
			expectUnchanged: true,
		},
		{
			name:            "cost above the capacity has no retry time",
			cost:            91,
			expect:          ratelimit.Result{Limit: 90, Remaining: 90},
			expectUnchanged: true,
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
			s, server, now := newTestStore(t)
			if test.taken > 0 {
				take(t, s, "k", httpLimit, test.taken)
			}
			server.SetTime(now.Add(test.advance))

			limit := test.limit
			if limit == (ratelimit.Limit{}) {
				limit = httpLimit
			}

			key := keyPrefix + "k"
			stored := func() []any {
				return []any{server.Exists(key), server.HGet(key, "tokens"), server.HGet(key, "updated"), server.TTL(key)}
			}
			before := stored()

			result, err := s.Take(t.Context(), "k", limit, test.cost)
			if test.expectErr != "" {
				assert.ErrorContains(t, err, test.expectErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, test.expect, *result)
			if test.expectUnchanged {
				assert.Equal(t, before, stored(), "a denied take writes nothing")
			}
		})
	}
}

func TestTakeKeysAndLimitsAreIndependent(t *testing.T) {
	s, _, _ := newTestStore(t)

	take(t, s, "http:alice", httpLimit, 90)
	assert.False(t, take(t, s, "http:alice", httpLimit, 1).Allowed)
	assert.True(t, take(t, s, "http:bob", httpLimit, 1).Allowed)
	assert.Equal(t, uint64(4), take(t, s, "failed-login:alice", loginLimit, 1).Remaining)
}

func TestTakeStoresBucket(t *testing.T) {
	s, server, now := newTestStore(t)

	take(t, s, "failed-login:alice", loginLimit, 2)

	key := keyPrefix + "failed-login:alice"
	assert.Equal(t, "3", server.HGet(key, "tokens"))
	assert.Equal(t, strconv.FormatInt(now.UnixMicro(), 10), server.HGet(key, "updated"))
	// The key lives until the bucket would be full again (2 tokens at 0.1/s = 20 s), plus a second.
	assert.Equal(t, 21*time.Second, server.TTL(key))

	server.FastForward(21 * time.Second)
	assert.False(t, server.Exists(key))
	assert.Equal(t, uint64(4), take(t, s, "failed-login:alice", loginLimit, 1).Remaining)
}

func TestPeek(t *testing.T) {
	tests := []struct {
		name string
		// taken is the cost taken before the peek; 0 leaves the key without a bucket.
		taken   uint64
		advance time.Duration
		limit   ratelimit.Limit
		expect  *ratelimit.Result
		// expectNoKey is true if the key has no bucket after the peek.
		expectNoKey bool
		expectErr   string
	}{
		{
			name:        "missing bucket is full and isn't created",
			limit:       loginLimit,
			expect:      &ratelimit.Result{Allowed: true, Limit: 5, Remaining: 5},
			expectNoKey: true,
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
			s, server, now := newTestStore(t)
			if test.taken > 0 {
				take(t, s, "k", loginLimit, test.taken)
			}
			key := keyPrefix + "k"
			tokens, ttl := server.HGet(key, "tokens"), server.TTL(key)
			server.SetTime(now.Add(test.advance))

			result, err := s.Peek(t.Context(), "k", test.limit)
			if test.expectErr != "" {
				assert.ErrorContains(t, err, test.expectErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, test.expect, result)

			if test.expectNoKey {
				assert.False(t, server.Exists(key))
				return
			}
			assert.Equal(t, tokens, server.HGet(key, "tokens"), "the bucket isn't changed")
			assert.Equal(t, ttl, server.TTL(key), "the key's lifetime isn't changed")
		})
	}
}

func TestTakeRedisUnavailable(t *testing.T) {
	s, server, _ := newTestStore(t)
	server.Close()

	_, err := s.Take(t.Context(), "k", httpLimit, 1)
	assert.Error(t, err)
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
		// expectTokens and expectTTL describe the stored bucket after the refund.
		expectTokens string
		expectTTL    time.Duration
		expectNoKey  bool
		expectErr    string
	}{
		{name: "adds tokens back", taken: 3, refund: 1, expectTokens: "3", expectTTL: 21 * time.Second},
		{name: "stops at the capacity", taken: 3, refund: 10, expectTokens: "5", expectTTL: time.Second},
		{
			// The key's lifetime shrinks to match: 3 tokens to refill at 0.1/s, plus a second.
			name: "includes refill since the last update", taken: 5, advance: 10 * time.Second, refund: 1,
			expectTokens: "2", expectTTL: 31 * time.Second,
		},
		{name: "missing bucket isn't created", refund: 1, expectNoKey: true},
		{name: "invalid limit", limit: ratelimit.Limit{Capacity: 5}, refund: 1, expectErr: "refill rate"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			s, server, now := newTestStore(t)
			if test.taken > 0 {
				take(t, s, "k", loginLimit, test.taken)
			}
			server.SetTime(now.Add(test.advance))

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

			if test.expectNoKey {
				assert.False(t, server.Exists(keyPrefix+"k"))
				return
			}
			assert.Equal(t, test.expectTokens, server.HGet(keyPrefix+"k", "tokens"))
			assert.Equal(t, test.expectTTL, server.TTL(keyPrefix+"k"))
		})
	}
}

func TestTakeUnresponsiveRedis(t *testing.T) {
	// Accepts connections and never answers, as a hung Redis would.
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			t.Cleanup(func() { _ = conn.Close() })
		}
	}()

	// TLS, since the handshake's own timeout is longer than callTimeout.
	s, err := New("rediss://" + listener.Addr().String())
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })

	for name, call := range map[string]func() error{
		"take": func() error {
			_, err := s.Take(t.Context(), "k", httpLimit, 1)
			return err
		},
		"refund": func() error { return s.Refund(t.Context(), "k", httpLimit, 1) },
		"peek": func() error {
			_, err := s.Peek(t.Context(), "k", httpLimit)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			start := time.Now()
			assert.Error(t, call())
			assert.Less(t, time.Since(start), callTimeout+100*time.Millisecond)
		})
	}
}
