package middleware

import (
	"net/http"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
)

const (
	userAgentHeader = "User-Agent"
)

// NewUserAgentMiddleware adds user agent to the request and logger contexts if header is present
func NewUserAgentMiddleware() Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			userAgent := r.Header.Get(userAgentHeader)
			if userAgent != "" {
				// First add user agent to context
				ctx := auth.WithUserAgent(r.Context(), userAgent)
				// Then add user agent to logger context
				ctx = logger.WithUserAgent(ctx, userAgent)
				next.ServeHTTP(w, r.WithContext(ctx))
			} else {
				next.ServeHTTP(w, r)
			}
		})
	}
}
