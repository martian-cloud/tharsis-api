package middleware

import (
	"context"
	"net/http"

	"github.com/aws/smithy-go/ptr"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/api/response"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth/usersession"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
)

func validateCSRFToken(ctx context.Context, r *http.Request, requestSessionID string, sessionManager usersession.Manager) (bool, error) {
	csrfTokenCookie, _ := r.Cookie(sessionManager.GetUserSessionCSRFTokenCookieName())
	if csrfTokenCookie == nil {
		// A request authenticated by the session cookie must always carry the CSRF token: the browser
		// attaches that cookie automatically, which is exactly what CSRF exploits, so a missing CSRF
		// cookie fails closed. A session token sent in the Authorization header (the CLI/SDK) is never
		// attached by a browser on its own, so those requests do not need one. FindToken rejects a
		// request carrying both, so a present access token cookie means the cookie authenticated it.
		if accessTokenCookie, _ := r.Cookie(sessionManager.GetUserSessionAccessTokenCookieName()); accessTokenCookie != nil {
			return true, errors.New("csrf token cookie is missing in request", errors.WithErrorCode(errors.EUnauthorized))
		}
		return false, nil
	}

	csrfTokenHeader := r.Header.Get(usersession.CSRFTokenHeader)
	if csrfTokenHeader == "" {
		return false, errors.New("csrf token header is missing in request", errors.WithErrorCode(errors.EUnauthorized))
	}

	if csrfTokenCookie.Value != csrfTokenHeader {
		return false, errors.New("csrf token header does not match cookie value", errors.WithErrorCode(errors.EUnauthorized))
	}

	if err := sessionManager.VerifyCSRFToken(ctx, requestSessionID, csrfTokenHeader); err != nil {
		return true, err
	}
	return false, nil
}

// NewCSRFMiddleware checks if this is a user session and verifies the CSRF token
func NewCSRFMiddleware(
	respWriter response.Writer,
	sessionManager usersession.Manager,
	logger logger.Logger,
) Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()

			// Only check CSRF token if this is a user session authenticated request and if it's not a graphql subscription websocket request
			if requestSessionID, ok := auth.GetRequestUserSessionID(r.Context()); ok && !isGraphqlSubscriptionRequest(r) {
				if clearCookies, err := validateCSRFToken(ctx, r, requestSessionID, sessionManager); err != nil {
					logger.WithContextFields(ctx).Infow("Request has invalid CSRF token",
						"error", err,
						"subject", ptr.ToString(auth.GetSubject(r.Context())),
					)
					// Clear cookies so the browser starts a clean login flow rather than looping.
					// Not done for a missing or mismatched header, which a page on the same site can trigger to log the user out.
					if clearCookies {
						sessionManager.ClearUserSessionCookies(w)
					}
					respWriter.RespondWithError(r.Context(), w, err)
					return
				}
			}

			next.ServeHTTP(w, r)
		})
	}
}
