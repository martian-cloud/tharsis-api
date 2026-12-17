package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/api/response"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/apiserver/config"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/ratelimit"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
	pkgratelimit "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/ratelimit"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/ratelimit/memory"
)

func TestHTTPRateLimiterMiddleware(t *testing.T) {
	tests := []struct {
		name string
		// result is what the limiter returns.
		result           *pkgratelimit.Result
		noKey            bool
		expectStatus     int
		expectNextCalled bool
		expectHeaders    map[string]string
	}{
		{
			name:             "allowed",
			result:           &pkgratelimit.Result{Allowed: true, Limit: 2, Remaining: 1, ResetAfter: 2 * time.Second},
			expectStatus:     http.StatusOK,
			expectNextCalled: true,
			expectHeaders: map[string]string{
				headerRateLimit: "2", headerRateRemaining: "1", headerRateReset: "2", headerRetryAfter: "",
			},
		},
		{
			name:         "rate limited",
			result:       &pkgratelimit.Result{Limit: 2, RetryAfter: 1500 * time.Millisecond, ResetAfter: 3500 * time.Millisecond},
			expectStatus: http.StatusTooManyRequests,
			expectHeaders: map[string]string{
				headerRateLimit: "2", headerRateRemaining: "0", headerRateReset: "4", headerRetryAfter: "2",
			},
		},
		{
			// As when the store is down.
			name:             "unchecked result sends no rate limit headers",
			result:           &pkgratelimit.Result{Allowed: true},
			expectStatus:     http.StatusOK,
			expectNextCalled: true,
			expectHeaders:    map[string]string{headerRateLimit: "", headerRetryAfter: ""},
		},
		{
			name:         "no rate limit key",
			noKey:        true,
			expectStatus: http.StatusInternalServerError,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			log, _ := logger.NewForTest()

			limiter := ratelimit.NewMockLimiter(t)
			if !test.noKey {
				limiter.On("Take", mock.Anything, ratelimit.HTTP, "anonymous-10.0.0.1", uint64(1)).Return(test.result)
			}

			nextCalled := false
			next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				nextCalled = true
				w.WriteHeader(http.StatusOK)
			})

			ctx := context.Background()
			if !test.noKey {
				ctx = auth.WithClientIP(ctx, "10.0.0.1")
			}
			req := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(ctx)
			rec := httptest.NewRecorder()

			HTTPRateLimiterMiddleware(log, response.NewWriter(log), limiter)(next).ServeHTTP(rec, req)

			assert.Equal(t, test.expectStatus, rec.Code)
			assert.Equal(t, test.expectNextCalled, nextCalled)
			for header, value := range test.expectHeaders {
				assert.Equal(t, value, rec.Header().Get(header), header)
			}
		})
	}
}

func TestHTTPRateLimiterMiddlewareWithStore(t *testing.T) {
	log, _ := logger.NewForTest()
	limiter, err := ratelimit.New(&config.Config{
		HTTPRateLimitCapacity:      2,
		HTTPRateLimitRefillRate:    0.5,
		GraphQLRateLimitCapacity:   4000,
		GraphQLRateLimitRefillRate: 4000,
	}, memory.New(t.Context()), log)
	require.NoError(t, err)

	handler := HTTPRateLimiterMiddleware(log, response.NewWriter(log), limiter)(
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))

	// Anonymous IPv6 clients in one /64 share a bucket.
	ips := []string{"2001:db8:1:2::1", "2001:db8:1:2::2", "2001:db8:1:2:ffff::3"}
	statuses := []int{}
	for _, ip := range ips {
		req := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(auth.WithClientIP(context.Background(), ip))
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		statuses = append(statuses, rec.Code)
	}

	assert.Equal(t, []int{http.StatusOK, http.StatusOK, http.StatusTooManyRequests}, statuses)
}
