package middleware

import (
	"fmt"
	"net/http"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/api/response"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	log "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
)

// NewSubjectMiddleware creates a middleware that sets the subject in the context.
// If the request is authenticated, the subject is taken from the Caller.
// If not authenticated, the subject is set to "anonymous-<IP_ADDRESS>".
func NewSubjectMiddleware(
	logger log.Logger,
	respWriter response.Writer,
) Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()
			var subject string

			caller := auth.GetCaller(ctx)
			ip, ipErr := auth.SourceIP(r.Header.Values("X-Forwarded-For"), r.RemoteAddr)

			if caller == nil {
				// This request is NOT authenticated, so use the requester's IP address as the subject
				if ipErr != nil {
					logger.WithContextFields(ctx).Errorf("Error finding client IP: %v", ipErr)
					respWriter.RespondWithError(r.Context(), w, errors.Wrap(ipErr, "Error finding client IP", errors.WithErrorCode(errors.EInvalid)))
					return
				}
				subject = fmt.Sprintf("anonymous-%s", ip)
			} else {
				subject = caller.GetSubject()
			}

			// The audit log records the IP of machine actors.
			if ipErr == nil {
				ctx = auth.WithClientIP(ctx, ip)
			}

			// Add subject to auth context
			ctx = auth.WithSubject(ctx, subject)
			// Add subject to logger context
			ctx = log.WithSubject(ctx, subject)

			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}
