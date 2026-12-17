// Package ratelimit provides per-key token bucket rate limiting on a Store.
package ratelimit

//go:generate go tool mockery --name Store --inpackage --case underscore

import (
	"context"
	"errors"
	"math"
	"time"
)

// maxFullRefillTime keeps refill times within a time.Duration, which overflows after about 292 years.
const maxFullRefillTime = 100 * 365 * 24 * time.Hour

// Limit configures a token bucket: Capacity is the largest burst, RefillRate the tokens added per second.
type Limit struct {
	Capacity   uint64
	RefillRate float64
}

// Validate returns an error if the limit cannot be enforced.
func (l Limit) Validate() error {
	if l.Capacity == 0 {
		return errors.New("rate limit capacity must be greater than 0")
	}
	if !(l.RefillRate > 0) || math.IsInf(l.RefillRate, 1) {
		return errors.New("rate limit refill rate must be a positive number")
	}
	if float64(l.Capacity)/l.RefillRate > maxFullRefillTime.Seconds() {
		return errors.New("rate limit refill rate is too low: an empty bucket would take over 100 years to refill")
	}
	return nil
}

// TimeToRefill returns how long a bucket takes to gain the given number of tokens.
func (l Limit) TimeToRefill(tokens float64) time.Duration {
	if tokens <= 0 {
		return 0
	}
	return time.Duration(math.Ceil(tokens / l.RefillRate * float64(time.Second)))
}

// Result is the outcome of taking tokens from a bucket.
type Result struct {
	Allowed   bool
	Limit     uint64
	Remaining uint64
	// RetryAfter is zero when the take was allowed or the cost exceeds the capacity.
	RetryAfter time.Duration
	ResetAfter time.Duration
}

// Store holds per-key token buckets.
type Store interface {
	// Take removes cost tokens from the key's bucket if it holds enough; a rejected take removes nothing.
	Take(ctx context.Context, key string, limit Limit, cost uint64) (*Result, error)
	// Peek returns the key's bucket without changing or creating it: Allowed is whether it holds a token,
	// Remaining its whole tokens, and RetryAfter the wait for one.
	Peek(ctx context.Context, key string, limit Limit) (*Result, error)
	// Refund adds tokens back to the key's bucket, up to its capacity, without creating a bucket.
	Refund(ctx context.Context, key string, limit Limit, tokens uint64) error
	Close() error
}
