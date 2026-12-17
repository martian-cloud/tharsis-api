// Package usersession manages user sessions: logging in, refreshing, logging out and the CLI OAuth code flow.
package usersession

//go:generate go tool mockery --name Manager --inpackage --case underscore

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	goerrors "errors"

	"github.com/aws/smithy-go/ptr"
	"github.com/google/uuid"
	"github.com/lestrrat-go/jwx/v2/jwt"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/sign"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/gid"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models/types"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/ratelimit"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/pagination"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

// ErrSessionAlreadyExists is returned when trying to create a session while one already exists
var ErrSessionAlreadyExists = errors.New("an active session already exists for this user", errors.WithErrorCode(errors.EConflict))

// ErrInvalidLoginCredentials is returned when the provided login credentials are invalid
var ErrInvalidLoginCredentials = errors.New("invalid username or password", errors.WithErrorCode(errors.EUnauthorized))

// CSRFTokenHeader is the header used to pass the CSRF token
const CSRFTokenHeader = "X-Csrf-Token"

const (
	refreshTokenType       = "user_session_refresh"
	tokenAudience          = "tharsis"
	accessTokenCookieName  = "tharsis_access_token"
	refreshTokenCookieName = "tharsis_refresh_token"
	csrfTokenCookieName    = "tharsis_csrf_token"
	// CookieHostPrefix is the cookie prefix used to restrict the cookie to the exact domain that sets it
	cookieHostPrefix           = "__Host-"
	emptyCookieValue           = ""
	maxRetryAttemptsOnOLEError = 5
	validRedirectURL           = "http://localhost"
	validCodeChallengeMethod   = "S256"
)

// CreateSessionInput is the input for creating a session
type CreateSessionInput struct {
	Token     *string
	Username  *string
	Password  *string
	UserAgent string
}

// CreateSessionResponse is the response for creating a session
type CreateSessionResponse struct {
	AccessToken  string
	RefreshToken string
	CSRFToken    string
	Session      *models.UserSession
	ExpiresIn    int
}

// RefreshSessionResponse is the response for updating a session
type RefreshSessionResponse struct {
	AccessToken  string
	RefreshToken string
	Session      *models.UserSession
}

// ExchangeOAuthCodeForSessionTokenInput is the input for exchanging an OAuth code for a session token
type ExchangeOAuthCodeForSessionTokenInput struct {
	OAuthCode         string
	OAuthCodeVerifier string
	RedirectURI       string
}

// ExchangeOAuthCodeForSessionTokenResponse is the response for exchanging an OAuth code for a session token
type ExchangeOAuthCodeForSessionTokenResponse struct {
	AccessToken string
	ExpiresIn   int
}

// SetUserSessionCookiesInput is the input for setting user session cookies
type SetUserSessionCookiesInput struct {
	AccessToken       string
	RefreshToken      string
	CsrfToken         *string
	SessionExpiration time.Time
}

// InitiateSessionOauthCodeFlowInput is the input for initiating an OAuth code flow
type InitiateSessionOauthCodeFlowInput struct {
	CodeChallenge       string
	CodeChallengeMethod string
	RedirectURI         string
	UserSessionID       string
}

// Manager interface defines the operations for managing user sessions
type Manager interface {
	GetCurrentSession(ctx context.Context) (*models.UserSession, error)
	CreateSession(ctx context.Context, input *CreateSessionInput) (*CreateSessionResponse, error)
	RefreshSession(ctx context.Context, refreshToken string) (*RefreshSessionResponse, error)
	InvalidateSession(ctx context.Context, accessToken, refreshToken string) error
	VerifyCSRFToken(ctx context.Context, requestSessionID string, csrfToken string) error
	ExchangeOAuthCodeForSessionToken(ctx context.Context, input *ExchangeOAuthCodeForSessionTokenInput) (*ExchangeOAuthCodeForSessionTokenResponse, error)
	InitiateSessionOauthCodeFlow(ctx context.Context, input *InitiateSessionOauthCodeFlowInput) (string, error)
	SetUserSessionCookies(w http.ResponseWriter, input *SetUserSessionCookiesInput)
	ClearUserSessionCookies(w http.ResponseWriter)
	GetUserSessionAccessTokenCookieName() string
	GetUserSessionRefreshTokenCookieName() string
	GetUserSessionCSRFTokenCookieName() string
}

// sessionManager implements the Manager interface
type sessionManager struct {
	dbClient                      *db.Client
	jwtKeyManager                 sign.JWTKeyManager
	authenticator                 auth.Authenticator
	logger                        logger.Logger
	accessTokenExpirationMinutes  time.Duration
	refreshTokenExpirationMinutes time.Duration
	maxSessionsPerUser            int
	enableSecureCookies           bool
	tharsisUIDomain               string
	userCredentialLoginEnabled    bool
	failedLoginLimiter            ratelimit.FailedLoginLimiter
}

// NewManager creates a new Manager instance
func NewManager(
	dbClient *db.Client,
	jwtKeyManager sign.JWTKeyManager,
	authenticator auth.Authenticator,
	logger logger.Logger,
	accessTokenExpirationMinutes int,
	refreshTokenExpirationMinutes int,
	maxSessionsPerUser int,
	tharsisAPIURL string,
	tharsisUIURL string,
	userCredentialLoginEnabled bool,
	failedLoginLimiter ratelimit.FailedLoginLimiter,
) (Manager, error) {
	parsedUIURL, err := url.Parse(tharsisUIURL)
	if err != nil {
		return nil, fmt.Errorf("failed to parse tharsis ui url: %v", err)
	}

	return &sessionManager{
		dbClient:                      dbClient,
		jwtKeyManager:                 jwtKeyManager,
		authenticator:                 authenticator,
		logger:                        logger,
		accessTokenExpirationMinutes:  time.Duration(accessTokenExpirationMinutes) * time.Minute,
		refreshTokenExpirationMinutes: time.Duration(refreshTokenExpirationMinutes) * time.Minute,
		maxSessionsPerUser:            maxSessionsPerUser,
		enableSecureCookies:           SecureCookiesEnabled(tharsisAPIURL),
		tharsisUIDomain:               parsedUIURL.Hostname(),
		userCredentialLoginEnabled:    userCredentialLoginEnabled,
		failedLoginLimiter:            failedLoginLimiter,
	}, nil
}

func (u *sessionManager) GetCurrentSession(ctx context.Context) (*models.UserSession, error) {
	if sessionID, ok := auth.GetRequestUserSessionID(ctx); ok {
		session, err := u.dbClient.UserSessions.GetUserSessionByID(ctx, sessionID)
		if err != nil {
			return nil, errors.Wrap(err, "failed to get user session by id")
		}
		if session == nil || session.IsExpired() {
			return nil, nil
		}
		return session, nil
	}
	return nil, nil
}

func (u *sessionManager) ExchangeOAuthCodeForSessionToken(ctx context.Context, input *ExchangeOAuthCodeForSessionTokenInput) (*ExchangeOAuthCodeForSessionTokenResponse, error) {
	if input.OAuthCode == "" || input.OAuthCodeVerifier == "" || input.RedirectURI == "" {
		return nil, errors.New("missing required fields in input", errors.WithErrorCode(errors.EInvalid))
	}

	var (
		token      string
		expiration time.Time
	)
	if err := u.dbClient.RetryOnOLE(ctx, func() error {
		// Find session using auth code
		sessions, err := u.dbClient.UserSessions.GetUserSessions(ctx, &db.GetUserSessionsInput{
			Filter: &db.UserSessionFilter{
				OAuthCode: &input.OAuthCode,
			},
		})
		if err != nil {
			return fmt.Errorf("error retrieving user session: %w", err)
		}

		if len(sessions.UserSessions) > 0 {
			session := sessions.UserSessions[0]

			if session.OAuthRedirectURI == nil || *session.OAuthRedirectURI != input.RedirectURI {
				return errors.New("invalid redirect uri", errors.WithErrorCode(errors.EUnauthorized))
			}

			if session.OAuthCodeExpiration == nil || time.Now().After(*session.OAuthCodeExpiration) {
				return errors.New("auth code has expired", errors.WithErrorCode(errors.EUnauthorized))
			}

			if session.IsExpired() {
				return errors.New("session has expired", errors.WithErrorCode(errors.EUnauthorized))
			}

			// Create sha 256 hash of code verifier
			hash := sha256.Sum256([]byte(input.OAuthCodeVerifier))
			// Perform base64url encoding without padding
			hashedVerifier := base64.RawURLEncoding.EncodeToString(hash[:])
			if session.OAuthCodeChallenge == nil || hashedVerifier != *session.OAuthCodeChallenge {
				return errors.New("code verifier does not match code challenge", errors.WithErrorCode(errors.EUnauthorized))
			}

			// Remove oauth code and related fields from session because it's a one-time use code
			session.OAuthCode = nil
			session.OAuthCodeChallenge = nil
			session.OAuthCodeChallengeMethod = nil
			session.OAuthCodeExpiration = nil
			session.OAuthRedirectURI = nil

			token, expiration, err = u.exchangeOAuthCode(ctx, &session)
			if err != nil {
				return err
			}
		}

		return nil
	}, db.WithRetryOnOLEAttempts(maxRetryAttemptsOnOLEError)); err != nil {
		return nil, err
	}

	if token != "" {
		return &ExchangeOAuthCodeForSessionTokenResponse{
			AccessToken: string(token),
			ExpiresIn:   expiresIn(expiration),
		}, nil
	}

	return nil, errors.New("no user session found for auth code", errors.WithErrorCode(errors.EUnauthorized))
}

// exchangeOAuthCode clears the session's spent OAuth code and issues the CLI's access token for it, recording
// the login in the same transaction.
func (u *sessionManager) exchangeOAuthCode(ctx context.Context, session *models.UserSession) (string, time.Time, error) {
	// Signed before the transaction, as signing can call the signing plugin; clearing the code doesn't change the
	// session fields the token holds. A token from a failed transaction is never returned.
	token, expiration, err := u.generateAccessToken(ctx, session)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("error generating access token: %w", err)
	}

	txContext, err := u.dbClient.Transactions.BeginTx(ctx)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("failed to begin transaction: %w", err)
	}

	defer func() {
		if rollbackErr := u.dbClient.Transactions.RollbackTx(txContext); rollbackErr != nil {
			u.logger.WithContextFields(ctx).Errorf("failed to rollback transaction: %v", rollbackErr)
		}
	}()

	updatedSession, err := u.dbClient.UserSessions.UpdateUserSession(txContext, session)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("error updating user session: %w", err)
	}

	user, err := u.dbClient.Users.GetUserByID(txContext, updatedSession.UserID)
	if err != nil {
		return "", time.Time{}, errors.Wrap(err, "failed to get user by id")
	}

	if user == nil {
		return "", time.Time{}, errors.New("user session's user not found", errors.WithErrorCode(errors.EUnauthorized))
	}

	if err = u.recordUserEvent(txContext, user, updatedSession,
		audit.UserLogin(user, updatedSession, audit.UserLoginMethodOAuthCode, "", expiration)); err != nil {
		return "", time.Time{}, errors.Wrap(err, "failed to create audit event")
	}

	if err = u.dbClient.Transactions.CommitTx(txContext); err != nil {
		return "", time.Time{}, errors.Wrap(err, "failed to commit tx")
	}

	return token, expiration, nil
}

// SecureCookiesEnabled returns whether the API's cookies are marked Secure, which is when the API is served
// over https. Cookies that must only be set by the API's exact host also use the __Host- prefix then.
func SecureCookiesEnabled(apiURL string) bool {
	parsedAPIURL, err := url.Parse(apiURL)
	return err == nil && parsedAPIURL.Scheme == "https"
}

// ValidateOAuthRedirectURI checks that an OAuth redirect URI points at the local machine, which is
// the only redirect target the built-in OAuth provider supports (the CLI listens on localhost). The
// URI is parsed rather than prefix-matched: "http://localhost:@evil.com" starts with
// "http://localhost:" but its host is evil.com, with "localhost:" as userinfo.
func ValidateOAuthRedirectURI(redirectURI string) error {
	invalid := errors.New("invalid redirect uri %s, only redirects to %s are supported", redirectURI, validRedirectURL, errors.WithErrorCode(errors.EInvalid))

	u, err := url.Parse(redirectURI)
	if err != nil {
		return invalid
	}
	if u.Scheme != "http" || u.Opaque != "" || u.User != nil || u.Fragment != "" || u.Hostname() != "localhost" {
		return invalid
	}
	if port := u.Port(); port != "" {
		if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
			return invalid
		}
	}
	return nil
}

func (u *sessionManager) InitiateSessionOauthCodeFlow(ctx context.Context, input *InitiateSessionOauthCodeFlowInput) (string, error) {
	if err := ValidateOAuthRedirectURI(input.RedirectURI); err != nil {
		return "", err
	}

	if input.CodeChallengeMethod != validCodeChallengeMethod {
		return "", errors.New("invalid code challenge method", errors.WithErrorCode(errors.EInvalid))
	}

	// Generate a 32-byte random value for the authorization code
	codeBytes := make([]byte, 32)
	_, err := rand.Read(codeBytes)
	if err != nil {
		return "", errors.New("failed to generate auth code")
	}

	// Encode to URL-safe base64 without padding
	authCode := base64.RawURLEncoding.EncodeToString(codeBytes)

	if err := u.dbClient.RetryOnOLE(ctx, func() error {
		// Find the user session
		session, err := u.dbClient.UserSessions.GetUserSessionByID(ctx, input.UserSessionID)
		if err != nil {
			return errors.Wrap(err, "failed to get user session by id")
		}
		if session == nil || session.IsExpired() {
			return errors.New("user session not found or has expired", errors.WithErrorCode(errors.EUnauthorized))
		}

		session.OAuthCode = &authCode
		session.OAuthCodeChallenge = &input.CodeChallenge
		session.OAuthCodeChallengeMethod = &input.CodeChallengeMethod
		session.OAuthCodeExpiration = ptr.Time(time.Now().Add(time.Minute).UTC())
		session.OAuthRedirectURI = &input.RedirectURI

		_, err = u.dbClient.UserSessions.UpdateUserSession(ctx, session)
		if err != nil {
			return errors.Wrap(err, "failed to update user session with oauth code")
		}
		return nil
	}, db.WithRetryOnOLEAttempts(maxRetryAttemptsOnOLEError)); err != nil {
		return "", err
	}

	return authCode, nil
}

// CreateSession creates a new user session and returns the access and refresh tokens
func (u *sessionManager) CreateSession(ctx context.Context, input *CreateSessionInput) (*CreateSessionResponse, error) {
	var (
		user        *models.User
		loginMethod audit.UserLoginMethod
		idpIssuer   string
	)

	if input.Token != nil {
		// Verify the token and get user information
		caller, err := u.authenticator.Authenticate(ctx, *input.Token, false)
		if err != nil {
			return nil, errors.Wrap(err, "oidc token is invalid")
		}

		userCaller, ok := caller.(*auth.UserCaller)
		if !ok {
			return nil, errors.New("invalid caller type", errors.WithErrorCode(errors.EUnauthorized))
		}

		// The token was verified above; it is parsed again only to record its issuer.
		parsedToken, err := jwt.ParseString(*input.Token, jwt.WithVerify(false), jwt.WithValidate(false))
		if err != nil {
			return nil, errors.Wrap(err, "failed to parse token", errors.WithErrorCode(errors.EUnauthorized))
		}

		user = userCaller.User
		loginMethod = audit.UserLoginMethodIDPToken
		idpIssuer = parsedToken.Issuer()
	} else if input.Username != nil && input.Password != nil {
		if !u.userCredentialLoginEnabled {
			return nil, errors.New("user credential login is disabled", errors.WithErrorCode(errors.EInvalid))
		}

		passwordUser, err := u.verifyPasswordLogin(ctx, *input.Username, *input.Password)
		if err != nil {
			return nil, err
		}

		user = passwordUser
		loginMethod = audit.UserLoginMethodPassword
	} else {
		return nil, errors.New("either token or username and password must be provided", errors.WithErrorCode(errors.EInvalid))
	}

	// Check if active session already exists
	caller := auth.GetCaller(ctx)
	if caller != nil {
		if userCaller, ok := caller.(*auth.UserCaller); ok && userCaller.UserSessionID != nil && userCaller.User.Metadata.ID == user.Metadata.ID {
			return nil, ErrSessionAlreadyExists
		}
	}

	// Create user session
	session := &models.UserSession{
		UserID:         user.Metadata.ID,
		RefreshTokenID: uuid.New().String(), // Create uuid for the session
		Expiration:     time.Now().Add(u.refreshTokenExpirationMinutes).UTC(),
		UserAgent:      input.UserAgent,
	}

	txContext, err := u.dbClient.Transactions.BeginTx(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to begin transaction: %w", err)
	}

	defer func() {
		if rollbackErr := u.dbClient.Transactions.RollbackTx(txContext); rollbackErr != nil {
			u.logger.WithContextFields(ctx).Errorf("failed to rollback transaction: %v", rollbackErr)
		}
	}()

	session, err = u.dbClient.UserSessions.CreateUserSession(txContext, session)
	if err != nil {
		return nil, errors.Wrap(err, "failed to create user session")
	}

	// Find the oldest session for the user and clean up if necessary
	if err = u.cleanupOldSessions(txContext, session.UserID); err != nil {
		return nil, errors.Wrap(err, "failed to cleanup old user sessions")
	}

	if err = u.recordUserEvent(txContext, user, session,
		audit.UserLogin(user, session, loginMethod, idpIssuer, session.Expiration)); err != nil {
		return nil, errors.Wrap(err, "failed to create audit event")
	}

	if err = u.dbClient.Transactions.CommitTx(txContext); err != nil {
		return nil, errors.Wrap(err, "failed to commit tx")
	}

	// Generate tokens
	accessToken, accessTokenExpiration, err := u.generateAccessToken(ctx, session)
	if err != nil {
		return nil, errors.Wrap(err, "failed to generate access token for user session")
	}

	refreshToken, err := u.generateRefreshToken(ctx, session)
	if err != nil {
		return nil, errors.Wrap(err, "failed to generate refresh token for user session")
	}

	csrfToken, err := u.generateCSRFToken(ctx, session)
	if err != nil {
		return nil, errors.Wrap(err, "failed to generate csrf token for user session")
	}

	return &CreateSessionResponse{
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		CSRFToken:    csrfToken,
		Session:      session,
		ExpiresIn:    expiresIn(accessTokenExpiration),
	}, nil
}

// verifyPasswordLogin returns the user a username or email and password log in as.
func (u *sessionManager) verifyPasswordLogin(ctx context.Context, login string, password string) (*models.User, error) {
	var user *models.User
	err := u.failedLoginLimiter.Do(ctx, ratelimit.UserLoginKey(login), func() error {
		found, err := u.dbClient.Users.GetUserByTRN(ctx, trn.TypeUser.Build(auth.ParseUsername(login)))
		if err != nil {
			return err
		}

		var reason string
		switch {
		case found == nil:
			reason = "user not found"
		// ParseUsername lowercases, so email logins are detected by their "@".
		case strings.Contains(login, "@") && found.Email != login:
			reason = "email does not match"
		case !found.VerifyPassword(password):
			reason = "invalid password"
		default:
			user = found
			return nil
		}

		// Never logs what was typed, which may be a password entered as the username.
		fields := []any{"reason", reason, "clientIP", auth.GetClientIP(ctx)}
		if found != nil {
			fields = append(fields, "userID", found.Metadata.ID)
		}
		u.logger.WithContextFields(ctx).Infow("Failed login attempt", fields...)
		return ErrInvalidLoginCredentials
	})
	// A block looks like a wrong password, so it doesn't reveal the account.
	if goerrors.Is(err, ratelimit.ErrLoginBlocked) {
		return nil, ErrInvalidLoginCredentials
	}
	if err != nil {
		return nil, err
	}

	return user, nil
}

// RefreshSession validates a refresh token and returns new tokens
func (u *sessionManager) RefreshSession(ctx context.Context, refreshToken string) (*RefreshSessionResponse, error) {
	// Decode and validate the jwt refresh token
	verifyOutput, err := u.jwtKeyManager.VerifyToken(ctx, refreshToken)
	if err != nil {
		return nil, errors.Wrap(err, "refresh token is invalid", errors.WithErrorCode(errors.EUnauthorized))
	}

	// Verify this is a session refresh token
	if tokenType, ok := verifyOutput.PrivateClaims["type"]; !ok || tokenType != refreshTokenType {
		return nil, errors.New("token is not a refresh token", errors.WithErrorCode(errors.EUnauthorized))
	}

	// At this point we have a valid token, now we can extract the fields to check if a session still exists
	sessionID := gid.FromGlobalID(verifyOutput.PrivateClaims[auth.SessionIDClaim])

	// Get user session from db
	sessionResult, err := u.dbClient.UserSessions.GetUserSessions(ctx, &db.GetUserSessionsInput{
		Filter: &db.UserSessionFilter{
			UserSessionIDs: []string{sessionID},
			RefreshTokenID: ptr.String(verifyOutput.Token.JwtID()),
		},
	})
	if err != nil {
		return nil, fmt.Errorf("failed to get user session: %w", err)
	}

	if len(sessionResult.UserSessions) == 0 {
		return nil, errors.New("no user session found for refresh token", errors.WithErrorCode(errors.EUnauthorized))
	}

	// Find session that is not expired
	var validSession *models.UserSession
	for _, s := range sessionResult.UserSessions {
		if !s.IsExpired() {
			validSession = &s
			break
		}
	}

	if validSession == nil {
		return nil, errors.New("no valid user session found for refresh token", errors.WithErrorCode(errors.EUnauthorized))
	}

	// Update session with new refresh token ID
	validSession.RefreshTokenID = uuid.New().String()

	updatedSession, err := u.dbClient.UserSessions.UpdateUserSession(ctx, validSession)
	if err != nil {
		return nil, errors.Wrap(err, "failed to update user session")
	}

	// Generate new tokens
	accessToken, _, err := u.generateAccessToken(ctx, updatedSession)
	if err != nil {
		return nil, errors.Wrap(err, "failed to generate access token for user session")
	}

	newRefreshToken, err := u.generateRefreshToken(ctx, updatedSession)
	if err != nil {
		return nil, errors.Wrap(err, "failed to generate refresh token for user session")
	}

	return &RefreshSessionResponse{
		AccessToken:  accessToken,
		RefreshToken: newRefreshToken,
		Session:      updatedSession,
	}, nil
}

// InvalidateSession invalidates a user session using either access or refresh token
func (u *sessionManager) InvalidateSession(ctx context.Context, accessToken, refreshToken string) error {
	var sessionID string

	// Check refresh token first if it's provided
	if refreshToken != "" {
		verifyOutput, err := u.jwtKeyManager.VerifyToken(ctx, refreshToken)
		if err != nil {
			// Check if the returned error is because the token is expired
			if goerrors.Is(err, jwt.ErrTokenExpired()) {
				// Token is expired, so we can consider the user logged out
				return nil
			}
			return errors.New("failed to verify refresh token", errors.WithErrorCode(errors.EUnauthorized))
		}

		// Verify this is a session refresh token
		if tokenType, ok := verifyOutput.PrivateClaims["type"]; !ok || tokenType != refreshTokenType {
			return errors.New("token is not a refresh token", errors.WithErrorCode(errors.EUnauthorized))
		}

		sessionID = verifyOutput.PrivateClaims[auth.SessionIDClaim]
	} else if accessToken != "" {
		// Decode and validate the jwt access token
		verifyOutput, err := u.jwtKeyManager.VerifyToken(ctx, accessToken)
		if err != nil {
			return errors.New("failed to verify access token", errors.WithErrorCode(errors.EUnauthorized))
		}

		// Verify this is a session access token
		if tokenType, ok := verifyOutput.PrivateClaims["type"]; !ok || tokenType != auth.UserSessionAccessTokenType {
			return errors.New("token is not an access token", errors.WithErrorCode(errors.EUnauthorized))
		}

		sessionID = verifyOutput.PrivateClaims[auth.SessionIDClaim]
	} else {
		// No tokens provided
		return nil
	}

	// The session id should never be empty at this point because the token type is checked above so we
	// will return an internal server error if it is
	if sessionID == "" {
		return errors.New("token is missing %s claim", auth.SessionIDClaim)
	}

	// Get user session from db
	session, err := u.dbClient.UserSessions.GetUserSessionByID(ctx, gid.FromGlobalID(sessionID))
	if err != nil {
		return errors.Wrap(err, "failed to get user sessions by session id")
	}

	if session == nil {
		// User is already logged out
		return nil
	}

	txContext, err := u.dbClient.Transactions.BeginTx(ctx)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}

	defer func() {
		if rollbackErr := u.dbClient.Transactions.RollbackTx(txContext); rollbackErr != nil {
			u.logger.WithContextFields(ctx).Errorf("failed to rollback transaction: %v", rollbackErr)
		}
	}()

	user, err := u.dbClient.Users.GetUserByID(txContext, session.UserID)
	if err != nil {
		return errors.Wrap(err, "failed to get user by id")
	}

	// A user deleted alongside the logout, such as by SCIM, leaves no actor for the event, but the session is still
	// deleted so the logout succeeds.
	if user == nil {
		u.logger.WithContextFields(ctx).Warnf("user %s of session %s not found; deleting the session without a logout event", session.UserID, session.Metadata.ID)
	} else if err = u.recordUserEvent(txContext, user, session, audit.UserLogout(user, session)); err != nil {
		return errors.Wrap(err, "failed to create audit event")
	}

	// Delete the session
	if err = u.dbClient.UserSessions.DeleteUserSession(txContext, session); err != nil {
		return errors.Wrap(err, "failed to delete user session")
	}

	if err = u.dbClient.Transactions.CommitTx(txContext); err != nil {
		return errors.Wrap(err, "failed to commit tx")
	}

	return nil
}

// VerifyCSRFToken verifies that the CSRF token is valid and matches the specified session ID
func (u *sessionManager) VerifyCSRFToken(ctx context.Context, requestSessionID string, csrfToken string) error {
	// Decode and validate the jwt access token
	verifyOutput, err := u.jwtKeyManager.VerifyToken(ctx, csrfToken)
	if err != nil {
		return errors.New("csrf token is invalid %v", err, errors.WithErrorCode(errors.EUnauthorized))
	}

	// Verify this is a csrf token
	if tokenType, ok := verifyOutput.PrivateClaims["type"]; !ok || tokenType != auth.UserSessionCSRFTokenType {
		return errors.New("csrf token has an invalid type %s", tokenType, errors.WithErrorCode(errors.EUnauthorized))
	}

	// Verify session matches current session
	sessionID := verifyOutput.PrivateClaims[auth.SessionIDClaim]
	if sessionID == "" {
		return errors.New("csrf token is missing session id claim", errors.WithErrorCode(errors.EUnauthorized))
	}

	if gid.ToGlobalID(types.UserSessionModelType, requestSessionID) != sessionID {
		return errors.New("csrf token session id does not match current session", errors.WithErrorCode(errors.EUnauthorized))
	}

	return nil
}

// setTokenCookies sets the access and refresh token cookies
func (u *sessionManager) SetUserSessionCookies(w http.ResponseWriter, input *SetUserSessionCookiesInput) {
	accessExpiration := time.Now().Add(u.accessTokenExpirationMinutes)
	// The access token cookie must not outlive the session. The CSRF cookie expires with the session
	// and is not re-issued on refresh, so an access cookie that outlasted it would arrive without a
	// CSRF cookie and be rejected.
	if !input.SessionExpiration.IsZero() && input.SessionExpiration.Before(accessExpiration) {
		accessExpiration = input.SessionExpiration
	}

	http.SetCookie(w, &http.Cookie{
		Name:     u.GetUserSessionAccessTokenCookieName(),
		Value:    input.AccessToken,
		HttpOnly: true,
		Secure:   u.enableSecureCookies,
		SameSite: http.SameSiteStrictMode,
		Path:     "/",
		Expires:  accessExpiration,
	})

	http.SetCookie(w, &http.Cookie{
		Name:     u.GetUserSessionRefreshTokenCookieName(),
		Value:    input.RefreshToken,
		HttpOnly: true,
		Secure:   u.enableSecureCookies,
		SameSite: http.SameSiteStrictMode,
		Path:     "/",
		Expires:  input.SessionExpiration,
	})

	if input.CsrfToken != nil {
		http.SetCookie(w, &http.Cookie{
			Name:     u.GetUserSessionCSRFTokenCookieName(),
			Value:    *input.CsrfToken,
			HttpOnly: false, // http only is false here to support the double submit cookie for csrf token
			Secure:   u.enableSecureCookies,
			SameSite: http.SameSiteStrictMode,
			Path:     "/",
			Expires:  input.SessionExpiration,
			Domain:   u.tharsisUIDomain,
		})
	}
}

// clearTokenCookies clears the token cookies
func (u *sessionManager) ClearUserSessionCookies(w http.ResponseWriter) {
	// Set cookies with empty value and past expiration date to clear them
	expiredTime := time.Now().Add(-24 * time.Hour)

	http.SetCookie(w, &http.Cookie{
		Name:     u.GetUserSessionAccessTokenCookieName(),
		Value:    emptyCookieValue,
		HttpOnly: true,
		Secure:   u.enableSecureCookies,
		SameSite: http.SameSiteStrictMode,
		Path:     "/",
		Expires:  expiredTime,
	})

	http.SetCookie(w, &http.Cookie{
		Name:     u.GetUserSessionRefreshTokenCookieName(),
		Value:    emptyCookieValue,
		HttpOnly: true,
		Secure:   u.enableSecureCookies,
		SameSite: http.SameSiteStrictMode,
		Path:     "/",
		Expires:  expiredTime,
	})

	http.SetCookie(w, &http.Cookie{
		Name:     u.GetUserSessionCSRFTokenCookieName(),
		Value:    emptyCookieValue,
		HttpOnly: false,
		Secure:   u.enableSecureCookies,
		SameSite: http.SameSiteStrictMode,
		Path:     "/",
		Expires:  expiredTime,
		Domain:   u.tharsisUIDomain,
	})
}

// cleanupOldSessions removes expired sessions and enforces session limits per user
func (u *sessionManager) cleanupOldSessions(ctx context.Context, userID string) error {
	// Find the oldest session for the user
	sortBy := db.UserSessionSortableFieldExpirationAsc
	oldestSessionResponse, err := u.dbClient.UserSessions.GetUserSessions(ctx, &db.GetUserSessionsInput{
		Sort: &sortBy,
		Filter: &db.UserSessionFilter{
			UserID: &userID,
		},
		PaginationOptions: &pagination.Options{
			First: ptr.Int32(1),
		},
	})
	if err != nil {
		return errors.Wrap(err, "failed to get user sessions")
	}

	if len(oldestSessionResponse.UserSessions) > 0 {
		oldestSession := &oldestSessionResponse.UserSessions[0]
		totalCount, cErr := oldestSessionResponse.PageInfo.TotalCount(ctx)
		if cErr != nil {
			return errors.Wrap(cErr, "failed to get user session count")
		}
		if oldestSession.IsExpired() || int(totalCount) > u.maxSessionsPerUser {
			// Delete the oldest session if it is expired or if there are more than max number of sessions
			if err := u.dbClient.UserSessions.DeleteUserSession(ctx, oldestSession); err != nil {
				return fmt.Errorf("failed to delete oldest user session: %w", err)
			}
		}
	}

	return nil
}

// generateCSRFToken creates a CSRF token
func (u *sessionManager) generateCSRFToken(ctx context.Context, session *models.UserSession) (string, error) {
	token, err := u.jwtKeyManager.GenerateToken(ctx, &sign.TokenInput{
		Expiration: &session.Expiration,
		Subject:    gid.ToGlobalID(types.UserModelType, session.UserID),
		Audience:   tokenAudience,
		Claims: map[string]string{
			"type":              auth.UserSessionCSRFTokenType,
			auth.SessionIDClaim: session.GetGlobalID(),
		},
	})
	if err != nil {
		return "", fmt.Errorf("failed to generate csrf token: %w", err)
	}

	return string(token), nil
}

// generateAccessToken creates a short-lived access token and returns it with its expiration. The token
// never outlives its session: a refresh near the end of the session gets a token that expires with it,
// since authenticating an access token doesn't check the session.
func (u *sessionManager) generateAccessToken(ctx context.Context, session *models.UserSession) (string, time.Time, error) {
	expiration := time.Now().Add(u.accessTokenExpirationMinutes).UTC()
	if session.Expiration.Before(expiration) {
		expiration = session.Expiration.UTC()
	}
	token, err := u.jwtKeyManager.GenerateToken(ctx, &sign.TokenInput{
		Expiration: &expiration,
		Subject:    gid.ToGlobalID(types.UserModelType, session.UserID),
		Audience:   tokenAudience,
		Claims: map[string]string{
			"type":              auth.UserSessionAccessTokenType,
			auth.SessionIDClaim: session.GetGlobalID(),
		},
	})
	if err != nil {
		return "", time.Time{}, fmt.Errorf("failed to generate access token: %w", err)
	}

	return string(token), expiration, nil
}

// expiresIn returns the seconds left until expiration, for an OAuth expires_in field. It rounds so a
// token issued just now reports its full lifetime.
func expiresIn(expiration time.Time) int {
	return max(0, int(time.Until(expiration).Round(time.Second).Seconds()))
}

// generateRefreshToken creates a long-lived refresh token
func (u *sessionManager) generateRefreshToken(ctx context.Context, session *models.UserSession) (string, error) {
	token, err := u.jwtKeyManager.GenerateToken(ctx, &sign.TokenInput{
		Expiration: &session.Expiration,
		JwtID:      session.RefreshTokenID,
		Subject:    gid.ToGlobalID(types.UserModelType, session.UserID),
		Audience:   tokenAudience,
		Claims: map[string]string{
			"type":              refreshTokenType,
			auth.SessionIDClaim: session.GetGlobalID(),
		},
	})
	if err != nil {
		return "", fmt.Errorf("failed to generate refresh token: %w", err)
	}

	return string(token), nil
}

// GetUserSessionAccessTokenCookieName returns the cookie name for user session access token cookie
func (u *sessionManager) GetUserSessionAccessTokenCookieName() string {
	if u.enableSecureCookies {
		return cookieHostPrefix + accessTokenCookieName
	}
	return accessTokenCookieName
}

// GetUserSessionRefreshTokenCookieName returns the cookie name for user session refresh token cookie
func (u *sessionManager) GetUserSessionRefreshTokenCookieName() string {
	if u.enableSecureCookies {
		return cookieHostPrefix + refreshTokenCookieName
	}
	return refreshTokenCookieName
}

// GetUserSessionCSRFTokenCookieName returns the cookie name for user session csrf token cookie
func (u *sessionManager) GetUserSessionCSRFTokenCookieName() string {
	// CSRF cookie doesn't use the "__Host-" prefix because it needs to be accessed by the UI javascript for the double submit cookie pattern
	return csrfTokenCookieName
}

// recordUserEvent records an audit event of the user acting through session. Logging in runs before the user is the
// caller on the context, and logging out may use only the refresh token, so the user is put on it as the caller.
func (u *sessionManager) recordUserEvent(ctx context.Context, user *models.User, session *models.UserSession, input *audit.CreateAuditEventInput) error {
	ctx = auth.WithCaller(ctx, auth.NewUserCaller(user, nil, u.dbClient, nil, &session.Metadata.ID))
	return audit.CreateAuditEvent(ctx, u.dbClient, input)
}

// FindToken returns the bearer token from an HTTP request or from the cookie.
func FindToken(r *http.Request, userSessionManager Manager) (string, error) {
	var tokenFromHeader, tokenFromCookie string
	// Get token from authorization header.
	bearer := r.Header.Get("Authorization")
	if len(bearer) > 7 && strings.ToUpper(bearer[0:6]) == "BEARER" {
		tokenFromHeader = bearer[7:]
	}

	// Check for token stored in request cookie
	accessTokenCookie, _ := r.Cookie(userSessionManager.GetUserSessionAccessTokenCookieName())
	if accessTokenCookie != nil {
		tokenFromCookie = accessTokenCookie.Value
	}

	if tokenFromCookie != "" && tokenFromHeader != "" {
		return "", errors.New("token cannot be set in both cookie and authorization header", errors.WithErrorCode(errors.EInvalid))
	} else if tokenFromCookie != "" {
		return tokenFromCookie, nil
	} else if tokenFromHeader != "" {
		return tokenFromHeader, nil
	}

	// No token found in header or cookie
	return "", nil
}
