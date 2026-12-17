package middleware

import (
	"math"
	"net/http"
	"strconv"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/api/response"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/metric"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/ratelimit"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
)

const (
	headerRateLimit     = "X-RateLimit-Limit"
	headerRateRemaining = "X-RateLimit-Remaining"
	headerRateReset     = "X-RateLimit-Reset"
	headerRetryAfter    = "Retry-After"
)

var (
	httpRateLimitTokens = metric.NewHistogram("http_rate_limit_tokens", "Amount of tokens used.", 1, 2, 8)
)

// HTTPRateLimiterMiddleware creates a handler for HTTP rate limiting.
func HTTPRateLimiterMiddleware(
	logger logger.Logger,
	respWriter response.Writer,
	limiter ratelimit.Limiter,
) Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()
			key, ok := ratelimit.RequestKey(ctx)
			if !ok {
				logger.WithContextFields(ctx).Errorf("No subject string in context")
				respWriter.RespondWithError(r.Context(), w, errors.New("No subject string in context"))

				return
			}

			result := limiter.Take(ctx, ratelimit.HTTP, key, 1)
			if result.Limit == 0 {
				// Not checked against a limit, as when the store is down, so there's no status to report.
				next.ServeHTTP(w, r)
				return
			}

			usedTokens := result.Limit - result.Remaining

			httpRateLimitTokens.Observe(float64(usedTokens))

			logger.With("subject", key, "tokens_used", usedTokens).Debug("http request")

			// Tell the requester the current rate limit status.
			w.Header().Add(headerRateLimit, strconv.FormatUint(result.Limit, 10))
			w.Header().Add(headerRateRemaining, strconv.FormatUint(result.Remaining, 10))
			w.Header().Add(headerRateReset, strconv.FormatInt(int64(math.Ceil(result.ResetAfter.Seconds())), 10))

			if !result.Allowed {
				// Tell the requester how long to wait before trying again. Headers must be set before the body is written.
				w.Header().Add(headerRetryAfter, strconv.FormatInt(int64(math.Ceil(result.RetryAfter.Seconds())), 10))

				respWriter.RespondWithError(r.Context(), w, errors.New("request rate limit exceeded", errors.WithErrorCode(errors.ETooManyRequests)))

				return
			}

			// If the limit was not exceeded, invoke the next handler.
			next.ServeHTTP(w, r)
		})
	}
}
