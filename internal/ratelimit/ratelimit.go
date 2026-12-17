// Package ratelimit applies the API's rate limits: its bucket types, their limits from the config, and how store
// errors and failed logins are handled.
package ratelimit

//go:generate go tool mockery --name Limiter --inpackage --case underscore

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strconv"
	"sync"
	"time"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/apiserver/config"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/metric"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/ratelimit"
)

// BucketType names one use of rate limiting; each has its own limit and key prefix.
type BucketType string

const (
	// HTTP limits HTTP and gRPC requests together, keyed by RequestKey.
	HTTP BucketType = "http"
	// GraphQL limits GraphQL query cost, keyed by RequestKey.
	GraphQL BucketType = "graphql"
)

// ipv6PrefixBits is the IPv6 prefix one client controls; ISPs and cloud hosts hand out /64s.
const ipv6PrefixBits = 64

// storeErrorLogInterval caps store error logs, since an outage would otherwise log on every request.
const storeErrorLogInterval = time.Minute

var storeErrorsTotal = metric.NewCounterVec(
	"rate_limit_store_errors_total",
	"Rate limit store errors. Rate limit checks fail open, so these checks were not enforced.",
	[]string{"bucket"},
)

var takesTotal = metric.NewCounterVec(
	"rate_limit_takes_total",
	"Rate limit checks the store answered, by bucket and whether they were allowed.",
	[]string{"bucket", "allowed"},
)

// Limiter rate limits requests by bucket type.
//
// Store errors are reported and the check allowed, so the API stays available when the store is down. A result
// with a zero Limit wasn't checked against a limit.
type Limiter interface {
	Take(ctx context.Context, bucket BucketType, key string, cost uint64) *ratelimit.Result
}

// limiter takes tokens from a store for several bucket types. The request and failed login limiters share it.
type limiter struct {
	store  ratelimit.Store
	limits map[BucketType]ratelimit.Limit
	// reportError is called with every error the store returns.
	reportError func(ctx context.Context, bucket BucketType, err error)
}

// storeErrorReporter counts rate limit store errors and logs them at most once per interval.
type storeErrorReporter struct {
	logger     logger.Logger
	now        func() time.Time
	mu         sync.Mutex
	lastLog    time.Time
	suppressed int
}

// New creates the API's request rate limiter from the configured limits.
func New(cfg *config.Config, store ratelimit.Store, logger logger.Logger) (Limiter, error) {
	limiter, err := newLimiter(store, requestLimits(cfg), logger)
	if err != nil {
		return nil, fmt.Errorf("failed to create rate limiter: %w", err)
	}
	return limiter, nil
}

// RequestKey returns the key for a request's HTTP and GraphQL buckets: the caller's subject, or "anonymous-" and
// the client's IP group for anonymous requests. It returns false if there's neither a caller nor a client IP.
func RequestKey(ctx context.Context) (string, bool) {
	if caller := auth.GetCaller(ctx); caller != nil {
		return caller.GetSubject(), true
	}
	if ip := auth.GetClientIP(ctx); ip != "" {
		// Grouped, since a client can rotate through the addresses of its IPv6 /64 to get fresh buckets.
		return "anonymous-" + clientIPKey(ip), true
	}
	return "", false
}

func (l *limiter) Take(ctx context.Context, bucket BucketType, key string, cost uint64) *ratelimit.Result {
	result, _ := l.take(ctx, bucket, key, cost)
	return result
}

// take returns false as its second value if the store failed, so the result holds no tokens.
func (l *limiter) take(ctx context.Context, bucket BucketType, key string, cost uint64) (*ratelimit.Result, bool) {
	result, err := l.store.Take(ctx, string(bucket)+":"+key, l.limits[bucket], cost)
	if err != nil {
		l.reportError(ctx, bucket, err)
		return &ratelimit.Result{Allowed: true}, false
	}

	takesTotal.WithLabelValues(string(bucket), strconv.FormatBool(result.Allowed)).Inc()
	return result, true
}

// peek reads a bucket without using it, so it isn't counted as a take. It returns false as its second value if the
// store failed.
func (l *limiter) peek(ctx context.Context, bucket BucketType, key string) (*ratelimit.Result, bool) {
	result, err := l.store.Peek(ctx, string(bucket)+":"+key, l.limits[bucket])
	if err != nil {
		l.reportError(ctx, bucket, err)
		return &ratelimit.Result{Allowed: true}, false
	}
	return result, true
}

func (l *limiter) refund(ctx context.Context, bucket BucketType, key string, tokens uint64) {
	if err := l.store.Refund(ctx, string(bucket)+":"+key, l.limits[bucket], tokens); err != nil {
		l.reportError(ctx, bucket, err)
	}
}

func newStoreErrorReporter(logger logger.Logger) *storeErrorReporter {
	return &storeErrorReporter{logger: logger, now: time.Now}
}

// report counts the error and logs it, unless an error was logged within the interval.
func (r *storeErrorReporter) report(ctx context.Context, bucket BucketType, err error) {
	// The request ended, usually because the client disconnected; that isn't a store failure.
	if ctx.Err() != nil {
		return
	}

	storeErrorsTotal.WithLabelValues(string(bucket)).Inc()

	r.mu.Lock()
	now := r.now()
	if !r.lastLog.IsZero() && now.Sub(r.lastLog) < storeErrorLogInterval {
		r.suppressed++
		r.mu.Unlock()
		return
	}
	suppressed := r.suppressed
	r.lastLog = now
	r.suppressed = 0
	r.mu.Unlock()

	r.logger.WithContextFields(ctx).Errorw("Rate limit store failed, so rate limits are not being enforced",
		"bucket", string(bucket),
		"error", err,
		"suppressedErrors", suppressed,
	)
}

// newLimiter creates a limiter with a limit per bucket type. Store errors are logged and counted.
func newLimiter(store ratelimit.Store, limits map[BucketType]ratelimit.Limit, logger logger.Logger) (*limiter, error) {
	if store == nil {
		return nil, errors.New("rate limiter store is required")
	}

	for bucket, limit := range limits {
		if err := limit.Validate(); err != nil {
			return nil, fmt.Errorf("invalid limit for rate limit bucket %q: %w", bucket, err)
		}
	}

	return &limiter{store: store, limits: limits, reportError: newStoreErrorReporter(logger).report}, nil
}

// requestLimits returns the configured limit for each request bucket type.
func requestLimits(cfg *config.Config) map[BucketType]ratelimit.Limit {
	return map[BucketType]ratelimit.Limit{
		HTTP: {
			Capacity:   uint64(cfg.HTTPRateLimitCapacity),
			RefillRate: cfg.HTTPRateLimitRefillRate,
		},
		GraphQL: {
			Capacity:   uint64(cfg.GraphQLRateLimitCapacity),
			RefillRate: cfg.GraphQLRateLimitRefillRate,
		},
	}
}

// clientIPKey returns the rate limit key for a client IP, grouping IPv6 addresses by /64.
func clientIPKey(ip string) string {
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return ip
	}

	addr = addr.Unmap().WithZone("")
	if addr.Is4() {
		return addr.String()
	}

	prefix, err := addr.Prefix(ipv6PrefixBits)
	if err != nil {
		return ip
	}
	return prefix.String()
}
