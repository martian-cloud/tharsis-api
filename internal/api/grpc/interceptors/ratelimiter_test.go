package interceptors

import (
	"context"
	stderrors "errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/ratelimit"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	pkgratelimit "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/ratelimit"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
)

// trailerStream records the trailers a stream interceptor sets.
type trailerStream struct {
	grpc.ServerStream
	ctx     context.Context
	trailer metadata.MD
}

func (s *trailerStream) Context() context.Context  { return s.ctx }
func (s *trailerStream) SetTrailer(md metadata.MD) { s.trailer = metadata.Join(s.trailer, md) }

// transportStream records the trailers a unary interceptor sets with grpc.SetTrailer.
type transportStream struct {
	stream *trailerStream
}

func (s transportStream) Method() string               { return "/test/Method" }
func (s transportStream) SetHeader(metadata.MD) error  { return nil }
func (s transportStream) SendHeader(metadata.MD) error { return nil }
func (s transportStream) SetTrailer(md metadata.MD) error {
	s.stream.SetTrailer(md)
	return nil
}

func TestRateLimiter(t *testing.T) {
	tests := []struct {
		name     string
		clientIP string
		result   *pkgratelimit.Result
		// expectTharsisErr is empty when the call goes through.
		expectTharsisErr errors.CodeType
		expectMessage    string
		expectRetryDelay time.Duration
		expectPushback   []string
	}{
		{
			name:     "passes when under limit",
			clientIP: "10.0.0.1",
			result:   &pkgratelimit.Result{Allowed: true, Limit: 100, Remaining: 99},
		},
		{
			name:             "no rate limit key returns invalid",
			expectTharsisErr: errors.EInvalid,
		},
		{
			name:             "rate limited returns too many requests with the retry delay",
			clientIP:         "10.0.0.1",
			result:           &pkgratelimit.Result{Limit: 100, RetryAfter: 1500 * time.Millisecond},
			expectTharsisErr: errors.ETooManyRequests,
			expectMessage:    "rate limit exceeded: retry after 2 seconds",
			expectRetryDelay: 1500 * time.Millisecond,
			expectPushback:   []string{"1500"},
		},
		{
			name:             "pushback is rounded up to the millisecond",
			clientIP:         "10.0.0.1",
			result:           &pkgratelimit.Result{Limit: 100, RetryAfter: 33334 * time.Microsecond},
			expectTharsisErr: errors.ETooManyRequests,
			expectMessage:    "rate limit exceeded: retry after 1 seconds",
			expectRetryDelay: 33334 * time.Microsecond,
			expectPushback:   []string{"34"},
		},
	}

	calls := map[string]func(limiter ratelimit.Limiter, stream *trailerStream) error{
		"unary": func(limiter ratelimit.Limiter, stream *trailerStream) error {
			ctx := grpc.NewContextWithServerTransportStream(stream.ctx, transportStream{stream: stream})
			_, err := RateLimiterUnary(limiter)(ctx, nil, &grpc.UnaryServerInfo{},
				func(context.Context, interface{}) (interface{}, error) { return "ok", nil })
			return err
		},
		"stream": func(limiter ratelimit.Limiter, stream *trailerStream) error {
			return RateLimiterStream(limiter)(nil, stream, &grpc.StreamServerInfo{},
				func(interface{}, grpc.ServerStream) error { return nil })
		},
	}

	for _, test := range tests {
		for kind, call := range calls {
			t.Run(test.name+"/"+kind, func(t *testing.T) {
				limiter := ratelimit.NewMockLimiter(t)
				ctx := t.Context()
				if test.clientIP != "" {
					limiter.On("Take", mock.Anything, ratelimit.HTTP, "anonymous-"+test.clientIP, uint64(1)).Return(test.result)
					ctx = auth.WithClientIP(ctx, test.clientIP)
				}
				stream := &trailerStream{ctx: ctx}

				err := call(limiter, stream)

				if test.expectTharsisErr == "" {
					require.NoError(t, err)
					assert.Empty(t, stream.trailer)
					return
				}
				assert.Equal(t, test.expectTharsisErr, errors.ErrorCode(err))
				if test.expectMessage != "" {
					assert.Equal(t, test.expectMessage, errors.ErrorMessage(err))
				}
				// ErrorHandler turns the delay into RetryInfo.
				var retryErr *retryAfterError
				assert.Equal(t, test.expectRetryDelay != 0, stderrors.As(err, &retryErr))
				if retryErr != nil {
					assert.Equal(t, test.expectRetryDelay, retryErr.retryAfter)
				}
				assert.Equal(t, test.expectPushback, stream.trailer.Get(retryPushbackTrailer))
			})
		}
	}
}
