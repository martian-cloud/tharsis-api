package ratelimit

import (
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestLimitValidate(t *testing.T) {
	tests := []struct {
		name      string
		limit     Limit
		expectErr string
	}{
		{name: "valid", limit: Limit{Capacity: 90, RefillRate: 30}},
		{name: "fractional refill rate", limit: Limit{Capacity: 5, RefillRate: 0.1}},
		{name: "zero capacity", limit: Limit{Capacity: 0, RefillRate: 30}, expectErr: "capacity"},
		{name: "zero refill rate", limit: Limit{Capacity: 90}, expectErr: "refill rate"},
		{name: "negative refill rate", limit: Limit{Capacity: 90, RefillRate: -1}, expectErr: "refill rate"},
		{name: "NaN refill rate", limit: Limit{Capacity: 90, RefillRate: math.NaN()}, expectErr: "refill rate"},
		{name: "infinite refill rate", limit: Limit{Capacity: 90, RefillRate: math.Inf(1)}, expectErr: "refill rate"},
		{name: "refill too slow", limit: Limit{Capacity: 5, RefillRate: 1e-9}, expectErr: "too low"},
		{name: "huge capacity", limit: Limit{Capacity: math.MaxUint64, RefillRate: 30}, expectErr: "too low"},
		{name: "slowest allowed refill", limit: Limit{Capacity: 1, RefillRate: 1.0 / (99 * 365 * 24 * 3600)}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := test.limit.Validate()
			if test.expectErr != "" {
				assert.ErrorContains(t, err, test.expectErr)
				return
			}
			assert.NoError(t, err)
		})
	}
}

func TestLimitTimeToRefill(t *testing.T) {
	tests := []struct {
		name   string
		limit  Limit
		tokens float64
		expect time.Duration
	}{
		{name: "no tokens", limit: testHTTPLimit, tokens: 0, expect: 0},
		{name: "negative tokens", limit: testHTTPLimit, tokens: -5, expect: 0},
		{name: "one second of refill", limit: testHTTPLimit, tokens: 30, expect: time.Second},
		{name: "rounded up to the nanosecond", limit: testHTTPLimit, tokens: 1, expect: 33333334 * time.Nanosecond},
		{name: "slow refill", limit: testLoginLimit, tokens: 5, expect: 50 * time.Second},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			assert.Equal(t, test.expect, test.limit.TimeToRefill(test.tokens))
		})
	}
}

var (
	testHTTPLimit  = Limit{Capacity: 90, RefillRate: 30}
	testLoginLimit = Limit{Capacity: 5, RefillRate: 0.1}
)
