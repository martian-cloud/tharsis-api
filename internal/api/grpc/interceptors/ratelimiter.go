package interceptors

import (
	"context"
	"math"
	"strconv"
	"time"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/ratelimit"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
)

// retryPushbackTrailer tells gRPC clients with a retry policy how long to wait before retrying.
const retryPushbackTrailer = "grpc-retry-pushback-ms"

// RateLimiterUnary enforces rate limiting for unary requests
func RateLimiterUnary(limiter ratelimit.Limiter) grpc.UnaryServerInterceptor {
	return func(
		ctx context.Context,
		req interface{},
		_ *grpc.UnaryServerInfo,
		handler grpc.UnaryHandler,
	) (interface{}, error) {
		// SetTrailer only fails when ctx has no stream, which a server interceptor's ctx always has.
		setTrailer := func(md metadata.MD) { _ = grpc.SetTrailer(ctx, md) }
		if err := rateLimit(ctx, limiter, setTrailer); err != nil {
			return nil, err
		}
		return handler(ctx, req)
	}
}

// RateLimiterStream enforces rate limiting for stream requests
func RateLimiterStream(limiter ratelimit.Limiter) grpc.StreamServerInterceptor {
	return func(srv interface{}, ss grpc.ServerStream, _ *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
		if err := rateLimit(ss.Context(), limiter, ss.SetTrailer); err != nil {
			return err
		}
		return handler(srv, ss)
	}
}

func rateLimit(ctx context.Context, limiter ratelimit.Limiter, setTrailer func(metadata.MD)) error {
	key, ok := ratelimit.RequestKey(ctx)
	if !ok {
		return errors.New("subject not found for grpc request", errors.WithErrorCode(errors.EInvalid))
	}

	result := limiter.Take(ctx, ratelimit.HTTP, key, 1)
	if result.Allowed {
		return nil
	}

	retryAfter := result.RetryAfter
	setTrailer(metadata.Pairs(retryPushbackTrailer,
		strconv.FormatInt(int64(math.Ceil(float64(retryAfter)/float64(time.Millisecond))), 10)))

	return &retryAfterError{
		err: errors.New("rate limit exceeded: retry after %d seconds",
			int64(math.Ceil(retryAfter.Seconds())), errors.WithErrorCode(errors.ETooManyRequests)),
		retryAfter: retryAfter,
	}
}
