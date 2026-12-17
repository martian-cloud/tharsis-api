package ratelimit

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/apiserver/config"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/ratelimit"
)

var (
	testHTTPLimit    = ratelimit.Limit{Capacity: 90, RefillRate: 30}
	testGraphQLLimit = ratelimit.Limit{Capacity: 5, RefillRate: 0.1}
	errStore         = errors.New("redis unavailable")
)

// newTestLimiter creates a limiter whose store errors go to reportError, if set.
func newTestLimiter(t *testing.T, store ratelimit.Store, reportError func(context.Context, BucketType, error)) Limiter {
	log, _ := logger.NewForTest()
	l, err := newLimiter(store, map[BucketType]ratelimit.Limit{HTTP: testHTTPLimit, GraphQL: testGraphQLLimit}, log)
	require.NoError(t, err)
	if reportError != nil {
		l.reportError = reportError
	}
	return l
}

func TestNewLimiter(t *testing.T) {
	tests := []struct {
		name      string
		store     ratelimit.Store
		limits    map[BucketType]ratelimit.Limit
		expectErr string
	}{
		{name: "valid", store: ratelimit.NewMockStore(t), limits: map[BucketType]ratelimit.Limit{HTTP: testHTTPLimit}},
		{name: "no bucket types", store: ratelimit.NewMockStore(t)},
		{name: "missing store", limits: map[BucketType]ratelimit.Limit{HTTP: testHTTPLimit}, expectErr: "store is required"},
		{
			name:      "invalid limit",
			store:     ratelimit.NewMockStore(t),
			limits:    map[BucketType]ratelimit.Limit{HTTP: {RefillRate: 30}},
			expectErr: `invalid limit for rate limit bucket "http": rate limit capacity must be greater than 0`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			log, _ := logger.NewForTest()
			limiter, err := newLimiter(test.store, test.limits, log)
			if test.expectErr != "" {
				assert.ErrorContains(t, err, test.expectErr)
				assert.Nil(t, limiter)
				return
			}
			require.NoError(t, err)
			assert.NotNil(t, limiter)
		})
	}
}

func TestLimiterTake(t *testing.T) {
	tests := []struct {
		name string
		// setup sets the store's expectations; the mock fails the test on any other call.
		setup        func(store *ratelimit.MockStore)
		bucket       BucketType
		cost         uint64
		expect       *ratelimit.Result
		expectReport bool
	}{
		{
			name: "key is prefixed with the bucket type and uses its limit",
			setup: func(store *ratelimit.MockStore) {
				store.On("Take", mock.Anything, "graphql:alice", testGraphQLLimit, uint64(1)).Return(&ratelimit.Result{Allowed: true, Limit: 5, Remaining: 4}, nil)
			},
			bucket: GraphQL,
			cost:   1,
			expect: &ratelimit.Result{Allowed: true, Limit: 5, Remaining: 4},
		},
		{
			name: "store error is reported and allowed",
			setup: func(store *ratelimit.MockStore) {
				store.On("Take", mock.Anything, "http:alice", testHTTPLimit, uint64(1)).Return(nil, errStore)
			},
			bucket:       HTTP,
			cost:         1,
			expect:       &ratelimit.Result{Allowed: true},
			expectReport: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			store := ratelimit.NewMockStore(t)
			test.setup(store)

			var reported []BucketType
			limiter := newTestLimiter(t, store, func(_ context.Context, bucket BucketType, err error) {
				assert.Equal(t, errStore, err)
				reported = append(reported, bucket)
			})

			assert.Equal(t, test.expect, limiter.Take(t.Context(), test.bucket, "alice", test.cost))
			if test.expectReport {
				assert.Equal(t, []BucketType{test.bucket}, reported)
			} else {
				assert.Empty(t, reported)
			}
		})
	}
}

func TestLimiterTakesTotal(t *testing.T) {
	store := ratelimit.NewMockStore(t)
	store.On("Take", mock.Anything, "http:allowed", testHTTPLimit, uint64(1)).Return(&ratelimit.Result{Allowed: true, Limit: 90}, nil)
	store.On("Take", mock.Anything, "http:denied", testHTTPLimit, uint64(1)).Return(&ratelimit.Result{Limit: 90}, nil)
	store.On("Take", mock.Anything, "http:broken", testHTTPLimit, uint64(1)).Return(nil, errStore)
	limiter := newTestLimiter(t, store, func(context.Context, BucketType, error) {})

	allowed := takesTotal.WithLabelValues("http", "true")
	denied := takesTotal.WithLabelValues("http", "false")
	allowedBefore, deniedBefore := counterValue(t, allowed), counterValue(t, denied)

	limiter.Take(t.Context(), HTTP, "allowed", 1)
	limiter.Take(t.Context(), HTTP, "denied", 1)
	limiter.Take(t.Context(), HTTP, "broken", 1)

	assert.Equal(t, float64(1), counterValue(t, allowed)-allowedBefore)
	assert.Equal(t, float64(1), counterValue(t, denied)-deniedBefore, "store errors aren't counted")
}

func TestRequestKey(t *testing.T) {
	tests := []struct {
		name        string
		subject     string
		clientIP    string
		expect      string
		expectNoKey bool
	}{
		{name: "caller's subject", subject: "user:alice", clientIP: "10.0.0.1", expect: "user:alice"},
		{name: "anonymous IPv4", clientIP: "10.0.0.1", expect: "anonymous-10.0.0.1"},
		{name: "anonymous IPv6 grouped by /64", clientIP: "2001:db8:1:2:aaaa::1", expect: "anonymous-2001:db8:1:2::/64"},
		{name: "anonymous IPv6 elsewhere in the /64 shares the key", clientIP: "2001:db8:1:2:ffff::9", expect: "anonymous-2001:db8:1:2::/64"},
		{name: "neither caller nor client IP", expectNoKey: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx := t.Context()
			if test.subject != "" {
				caller := auth.NewMockCaller(t)
				caller.On("GetSubject").Return(test.subject)
				ctx = auth.WithCaller(ctx, caller)
			}
			if test.clientIP != "" {
				ctx = auth.WithClientIP(ctx, test.clientIP)
			}

			key, ok := RequestKey(ctx)
			assert.Equal(t, !test.expectNoKey, ok)
			assert.Equal(t, test.expect, key)
		})
	}
}

// rateLimitConfig returns a config with every rate limit set, so each case changes only the setting it covers.
func rateLimitConfig() *config.Config {
	return &config.Config{
		HTTPRateLimitCapacity:                     90,
		HTTPRateLimitRefillRate:                   30,
		GraphQLRateLimitCapacity:                  4000,
		GraphQLRateLimitRefillRate:                2000,
		FailedLoginCredentialsRateLimitCapacity:   5,
		FailedLoginCredentialsRateLimitRefillRate: 0.5,
		FailedLoginOIDCRateLimitCapacity:          30,
		FailedLoginOIDCRateLimitRefillRate:        0.1,
		FailedLoginIPRateLimitCapacity:            20,
		FailedLoginIPRateLimitRefillRate:          0.25,
	}
}

func TestRequestLimits(t *testing.T) {
	assert.Equal(t, map[BucketType]ratelimit.Limit{
		HTTP:    {Capacity: 90, RefillRate: 30},
		GraphQL: {Capacity: 4000, RefillRate: 2000},
	}, requestLimits(rateLimitConfig()))
}

func TestNew(t *testing.T) {
	tests := []struct {
		name      string
		modify    func(cfg *config.Config)
		expectErr string
	}{
		{name: "valid", modify: func(*config.Config) {}},
		{
			name:      "invalid http limit",
			modify:    func(cfg *config.Config) { cfg.HTTPRateLimitCapacity = 0 },
			expectErr: `failed to create rate limiter: invalid limit for rate limit bucket "http": rate limit capacity must be greater than 0`,
		},
		{
			// The failed login limits belong to NewFailedLoginLimiter.
			name:   "failed login limits are ignored",
			modify: func(cfg *config.Config) { cfg.FailedLoginCredentialsRateLimitCapacity = 0 },
		},
		{
			name:      "invalid GraphQL limit",
			modify:    func(cfg *config.Config) { cfg.GraphQLRateLimitRefillRate = 0 },
			expectErr: `failed to create rate limiter: invalid limit for rate limit bucket "graphql": rate limit refill rate must be a positive number`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			cfg := rateLimitConfig()
			test.modify(cfg)
			log, _ := logger.NewForTest()

			limiter, err := New(cfg, ratelimit.NewMockStore(t), log)
			if test.expectErr != "" {
				assert.EqualError(t, err, test.expectErr)
				assert.Nil(t, limiter)
				return
			}
			require.NoError(t, err)
			assert.NotNil(t, limiter)
		})
	}
}

// counterValue reads a counter without prometheus/testutil, which would add modules to go.mod.
func counterValue(t *testing.T, c prometheus.Counter) float64 {
	t.Helper()
	var m dto.Metric
	require.NoError(t, c.Write(&m))
	return m.GetCounter().GetValue()
}

func TestStoreErrorReporter(t *testing.T) {
	start := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

	tests := []struct {
		name string
		// offsets are when each error is reported, relative to start.
		offsets []time.Duration
		// requestEnded reports the errors on a cancelled request context.
		requestEnded     bool
		expectCounted    int
		expectLogs       int
		expectSuppressed []int64
	}{
		{name: "first error is logged", offsets: []time.Duration{0}, expectCounted: 1, expectLogs: 1, expectSuppressed: []int64{0}},
		{
			name:             "errors within the interval are suppressed",
			offsets:          []time.Duration{0, time.Second, 9 * time.Second},
			expectCounted:    3,
			expectLogs:       1,
			expectSuppressed: []int64{0},
		},
		{
			name:             "next log after the interval reports the suppressed count",
			offsets:          []time.Duration{0, time.Second, 2 * time.Second, storeErrorLogInterval},
			expectCounted:    4,
			expectLogs:       2,
			expectSuppressed: []int64{0, 2},
		},
		{
			// A client that disconnects mid-check cancels the store call; Redis didn't fail.
			name:         "errors on an ended request are neither counted nor logged",
			offsets:      []time.Duration{0, storeErrorLogInterval},
			requestEnded: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			log, observed := logger.NewForTest()
			reporter := newStoreErrorReporter(log)
			counter := storeErrorsTotal.WithLabelValues(string(GraphQL))
			before := counterValue(t, counter)

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if test.requestEnded {
				cancel()
			}

			for _, offset := range test.offsets {
				reporter.now = func() time.Time { return start.Add(offset) }
				reporter.report(ctx, GraphQL, errors.New("redis unavailable"))
			}

			assert.Equal(t, float64(test.expectCounted), counterValue(t, counter)-before)

			entries := observed.All()
			require.Len(t, entries, test.expectLogs)
			for i, entry := range entries {
				fields := entry.ContextMap()
				assert.Equal(t, "Rate limit store failed, so rate limits are not being enforced", entry.Message)
				assert.Equal(t, "graphql", fields["bucket"])
				assert.Equal(t, "redis unavailable", fields["error"])
				assert.Equal(t, test.expectSuppressed[i], fields["suppressedErrors"])
			}
		})
	}
}

func TestClientIPKey(t *testing.T) {
	tests := []struct {
		name   string
		ip     string
		expect string
	}{
		{name: "IPv4 is unchanged", ip: "203.0.113.7", expect: "203.0.113.7"},
		{name: "IPv6 is grouped by /64", ip: "2001:db8:1:2:aaaa:bbbb:cccc:dddd", expect: "2001:db8:1:2::/64"},
		{name: "IPv6 in another /64 is another group", ip: "2001:db8:1:3::1", expect: "2001:db8:1:3::/64"},
		{name: "IPv6 written in full gets the same group", ip: "2001:0db8:0001:0002:0000:0000:0000:0001", expect: "2001:db8:1:2::/64"},
		{name: "IPv4-mapped IPv6 is the IPv4 address", ip: "::ffff:203.0.113.7", expect: "203.0.113.7"},
		{name: "IPv6 zone is dropped", ip: "fe80::1%eth0", expect: "fe80::/64"},
		{name: "unparsable value is unchanged", ip: "not-an-ip", expect: "not-an-ip"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			assert.Equal(t, test.expect, clientIPKey(test.ip))
		})
	}
}
