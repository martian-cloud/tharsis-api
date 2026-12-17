// Package redis provides a token bucket rate limit store backed by Redis, shared by every replica.
//
// It needs Redis 5 or newer, which replicates a script's writes instead of the script, so the script can write
// after reading the non-deterministic TIME.
package redis

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"time"

	redigo "github.com/gomodule/redigo/redis"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/ratelimit"
)

const (
	keyPrefix = "ratelimit:"

	// Every request waits on Redis before failing open, so a slow or unreachable Redis must fail fast.
	dialTimeout = 500 * time.Millisecond
	ioTimeout   = 250 * time.Millisecond
	// callTimeout bounds a whole call, including the wait for a connection: request contexts have no deadline.
	callTimeout = 300 * time.Millisecond

	maxIdleConns   = 80
	maxActiveConns = 1000
	idleTimeout    = 5 * time.Minute
	pingAfterIdle  = time.Minute
)

var _ ratelimit.Store = (*store)(nil)

type store struct {
	pool         *redigo.Pool
	takeScript   *redigo.Script
	peekScript   *redigo.Script
	refundScript *redigo.Script
}

// New creates a store for the Redis at endpoint, a redis:// or rediss:// URL. Connections open on first use.
func New(endpoint string) (ratelimit.Store, error) {
	// Errors leave out the endpoint, which may hold a password.
	if endpoint == "" {
		return nil, errors.New("redis endpoint is required for the redis rate limit store")
	}
	u, err := url.Parse(endpoint)
	if err != nil {
		return nil, errors.New("redis endpoint for the redis rate limit store is not a valid URL")
	}
	if u.Scheme != "redis" && u.Scheme != "rediss" {
		return nil, errors.New("redis endpoint for the redis rate limit store must start with redis:// or rediss://")
	}
	if u.Host == "" {
		return nil, errors.New("redis endpoint for the redis rate limit store must include a host")
	}

	pool := &redigo.Pool{
		MaxIdle:     maxIdleConns,
		MaxActive:   maxActiveConns,
		IdleTimeout: idleTimeout,
		// Wait up to callTimeout for a free connection, so a busy pool doesn't fail open at once.
		Wait: true,
		DialContext: func(ctx context.Context) (redigo.Conn, error) {
			// redigo's TLS handshake ignores the context, so its timeout must fit the call's deadline.
			handshakeTimeout := dialTimeout
			if deadline, ok := ctx.Deadline(); ok {
				handshakeTimeout = min(handshakeTimeout, time.Until(deadline))
				if handshakeTimeout <= 0 {
					return nil, context.DeadlineExceeded
				}
			}
			return redigo.DialURLContext(ctx, endpoint,
				redigo.DialConnectTimeout(dialTimeout),
				redigo.DialTLSHandshakeTimeout(handshakeTimeout),
				redigo.DialReadTimeout(ioTimeout),
				redigo.DialWriteTimeout(ioTimeout),
			)
		},
		TestOnBorrow: func(conn redigo.Conn, lastUsed time.Time) error {
			if time.Since(lastUsed) < pingAfterIdle {
				return nil
			}
			_, err := conn.Do("PING")
			return err
		},
	}

	return &store{
		pool:         pool,
		takeScript:   redigo.NewScript(1, takeScript),
		peekScript:   redigo.NewScript(1, peekScript),
		refundScript: redigo.NewScript(1, refundScript),
	}, nil
}

func (s *store) Take(ctx context.Context, key string, limit ratelimit.Limit, cost uint64) (*ratelimit.Result, error) {
	return s.runResultScript(ctx, s.takeScript, key, limit, cost)
}

func (s *store) Peek(ctx context.Context, key string, limit ratelimit.Limit) (*ratelimit.Result, error) {
	return s.runResultScript(ctx, s.peekScript, key, limit, 1)
}

func (s *store) Refund(ctx context.Context, key string, limit ratelimit.Limit, tokens uint64) error {
	if err := limit.Validate(); err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	conn, err := s.pool.GetContext(ctx)
	if err != nil {
		return fmt.Errorf("failed to get redis connection: %w", err)
	}
	defer conn.Close()

	if _, err := s.refundScript.DoContext(ctx, conn, keyPrefix+key,
		strconv.FormatUint(limit.Capacity, 10), strconv.FormatFloat(limit.RefillRate, 'f', -1, 64), tokens); err != nil {
		return fmt.Errorf("failed to run rate limit refund script: %w", err)
	}

	return nil
}

func (s *store) Close() error {
	return s.pool.Close()
}

// runResultScript runs a script that returns {allowed, remaining, retry after µs, reset after µs} for cost tokens.
func (s *store) runResultScript(ctx context.Context, script *redigo.Script, key string, limit ratelimit.Limit, cost uint64) (*ratelimit.Result, error) {
	if err := limit.Validate(); err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	conn, err := s.pool.GetContext(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get redis connection: %w", err)
	}
	defer conn.Close()

	values, err := redigo.Int64s(script.DoContext(ctx, conn, keyPrefix+key,
		strconv.FormatUint(limit.Capacity, 10), strconv.FormatFloat(limit.RefillRate, 'f', -1, 64), cost))
	if err != nil {
		return nil, fmt.Errorf("failed to run rate limit script: %w", err)
	}
	if len(values) != 4 {
		return nil, fmt.Errorf("rate limit script returned %d values, expected 4", len(values))
	}

	return &ratelimit.Result{
		Allowed:    values[0] == 1,
		Limit:      limit.Capacity,
		Remaining:  uint64(values[1]),
		RetryAfter: time.Duration(values[2]) * time.Microsecond,
		ResetAfter: time.Duration(values[3]) * time.Microsecond,
	}, nil
}
