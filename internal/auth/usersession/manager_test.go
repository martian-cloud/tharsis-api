package usersession

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/aws/smithy-go/ptr"
	"github.com/lestrrat-go/jwx/v2/jwt"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/apiserver/config"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit/audittest"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/sign"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/gid"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models/types"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/ratelimit"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/pagination"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/ratelimit/memory"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

func TestNewManager(t *testing.T) {
	tests := []struct {
		name                string
		tharsisAPIURL       string
		tharsisUIURL        string
		expectErrorMessage  string
		expectSecureCookies bool
		expectUIDomain      string
	}{
		{
			name:                "successful creation with https",
			tharsisAPIURL:       "https://api.example.com",
			tharsisUIURL:        "https://ui.example.com",
			expectSecureCookies: true,
			expectUIDomain:      "ui.example.com",
		},
		{
			name:                "successful creation with http",
			tharsisAPIURL:       "http://api.example.com",
			tharsisUIURL:        "http://ui.example.com",
			expectSecureCookies: false,
			expectUIDomain:      "ui.example.com",
		},
		{
			name:               "invalid ui url",
			tharsisAPIURL:      "https://api.example.com",
			tharsisUIURL:       "://invalid-url",
			expectErrorMessage: "failed to parse tharsis ui url",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			mockDBClient := &db.Client{}
			mockJWTKeyManager := &sign.MockJWTKeyManager{}
			mockAuthenticator := &auth.MockAuthenticator{}
			logger, _ := logger.NewForTest()

			manager, err := NewManager(
				mockDBClient,
				mockJWTKeyManager,
				mockAuthenticator,
				logger,
				15,
				60,
				5,
				test.tharsisAPIURL,
				test.tharsisUIURL,
				true,
				nil,
			)

			if test.expectErrorMessage != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), test.expectErrorMessage)
				assert.Nil(t, manager)
			} else {
				require.NoError(t, err)
				require.NotNil(t, manager)

				impl := manager.(*sessionManager)
				assert.Equal(t, test.expectSecureCookies, impl.enableSecureCookies)
				assert.Equal(t, test.expectUIDomain, impl.tharsisUIDomain)
			}
		})
	}
}

func TestManager_GetCurrentSession(t *testing.T) {
	sessionID := "01234567-89ab-cdef-0123-456789abcdef"
	userID := "11111111-2222-4333-8444-555555555555"

	tests := []struct {
		name               string
		setupContext       func() context.Context
		mockSetup          func(*db.MockUserSessions)
		expectSession      *models.UserSession
		expectErrorMessage string
	}{
		{
			name: "no session id in context",
			setupContext: func() context.Context {
				return context.Background()
			},
			expectSession: nil,
		},
		{
			name: "session found and not expired",
			setupContext: func() context.Context {
				caller := &auth.UserCaller{UserSessionID: &sessionID}
				return auth.WithCaller(context.Background(), caller)
			},
			mockSetup: func(m *db.MockUserSessions) {
				session := &models.UserSession{
					UserID:     userID,
					Expiration: time.Now().Add(time.Hour),
					Metadata:   models.ResourceMetadata{ID: sessionID},
				}
				m.On("GetUserSessionByID", mock.Anything, sessionID).Return(session, nil)
			},
			expectSession: &models.UserSession{
				UserID:     userID,
				Expiration: time.Now().Add(time.Hour),
				Metadata:   models.ResourceMetadata{ID: sessionID},
			},
		},
		{
			name: "session expired",
			setupContext: func() context.Context {
				caller := &auth.UserCaller{UserSessionID: &sessionID}
				return auth.WithCaller(context.Background(), caller)
			},
			mockSetup: func(m *db.MockUserSessions) {
				session := &models.UserSession{
					UserID:     userID,
					Expiration: time.Now().Add(-time.Hour),
					Metadata:   models.ResourceMetadata{ID: sessionID},
				}
				m.On("GetUserSessionByID", mock.Anything, sessionID).Return(session, nil)
			},
			expectSession: nil,
		},
		{
			name: "session not found",
			setupContext: func() context.Context {
				caller := &auth.UserCaller{UserSessionID: &sessionID}
				return auth.WithCaller(context.Background(), caller)
			},
			mockSetup: func(m *db.MockUserSessions) {
				m.On("GetUserSessionByID", mock.Anything, sessionID).Return(nil, nil)
			},
			expectSession: nil,
		},
		{
			name: "database error",
			setupContext: func() context.Context {
				caller := &auth.UserCaller{UserSessionID: &sessionID}
				return auth.WithCaller(context.Background(), caller)
			},
			mockSetup: func(m *db.MockUserSessions) {
				m.On("GetUserSessionByID", mock.Anything, sessionID).Return(nil, errors.New("db error"))
			},
			expectErrorMessage: "failed to get user session by id",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			mockUserSessions := db.NewMockUserSessions(t)
			mockDBClient := &db.Client{
				UserSessions: mockUserSessions,
			}

			if test.mockSetup != nil {
				test.mockSetup(mockUserSessions)
			}

			manager := &sessionManager{
				dbClient: mockDBClient,
			}

			ctx := test.setupContext()
			session, err := manager.GetCurrentSession(ctx)

			if test.expectErrorMessage != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), test.expectErrorMessage)
			} else {
				require.NoError(t, err)
				if test.expectSession != nil {
					require.NotNil(t, session)
					assert.Equal(t, test.expectSession.UserID, session.UserID)
					assert.Equal(t, test.expectSession.Metadata.ID, session.Metadata.ID)
				} else {
					assert.Nil(t, session)
				}
			}
		})
	}
}
func TestManager_CreateSession(t *testing.T) {
	userID := "11111111-2222-4333-8444-555555555555"
	sessionID := "01234567-89ab-cdef-0123-456789abcdef"
	idpIssuer := "https://idp.example.com"
	token := sessionTestIDPToken(t, idpIssuer)
	username := "testuser"
	password := "testpass"
	email := "testuser@example.com"
	mixedCaseUsername := "TestUser"
	mixedCaseEmail := "TestUser@Example.com"

	// passwordLogin mocks a password login that finds testuser.
	passwordLogin := func(mockUserSessions *db.MockUserSessions, mockUsers *db.MockUsers, mockTx *db.MockTransactions, mockSigning *sign.MockJWTKeyManager, succeeds bool) {
		user := &models.User{Metadata: models.ResourceMetadata{ID: userID}, Email: email}
		require.NoError(t, user.SetPassword(password))
		mockUsers.On("GetUserByTRN", mock.Anything, trn.TypeUser.Build(username)).Return(user, nil)
		if !succeeds {
			return
		}

		mockTx.On("BeginTx", mock.Anything).Return(context.Background(), nil)
		mockTx.On("CommitTx", mock.Anything).Return(nil)
		mockTx.On("RollbackTx", mock.Anything).Return(nil)
		mockUserSessions.On("CreateUserSession", mock.Anything, mock.AnythingOfType("*models.UserSession")).
			Return(&models.UserSession{UserID: userID, UserAgent: "test-agent", Metadata: models.ResourceMetadata{ID: sessionID}}, nil)
		mockUserSessions.On("GetUserSessions", mock.Anything, mock.AnythingOfType("*db.GetUserSessionsInput")).Return(&db.UserSessionsResult{
			UserSessions: []models.UserSession{},
			PageInfo:     &pagination.PageInfo{TotalCount: pagination.StaticCount(0)},
		}, nil)
		mockSigning.On("GenerateToken", mock.Anything, mock.AnythingOfType("*sign.TokenInput")).Return([]byte("access-token"), nil).Times(3)
	}

	tests := []struct {
		name               string
		input              *CreateSessionInput
		setupContext       func() context.Context
		mockSetup          func(*db.MockUserSessions, *db.MockUsers, *db.MockTransactions, *auth.MockAuthenticator, *sign.MockJWTKeyManager)
		auditErr           error
		expectLogin        *audit.UserLoginDetails
		expectErrorMessage string
	}{
		{
			name: "successful creation with token",
			input: &CreateSessionInput{
				Token:     &token,
				UserAgent: "test-agent",
			},
			expectLogin: &audit.UserLoginDetails{Method: audit.UserLoginMethodIDPToken, IDPIssuer: idpIssuer},
			setupContext: func() context.Context {
				return context.Background()
			},
			mockSetup: func(mockUserSessions *db.MockUserSessions, _ *db.MockUsers, mockTx *db.MockTransactions, mockAuth *auth.MockAuthenticator, mockSigning *sign.MockJWTKeyManager) {
				user := &models.User{
					Metadata: models.ResourceMetadata{ID: userID},
					Email:    email,
				}
				caller := &auth.UserCaller{User: user}
				mockAuth.On("Authenticate", mock.Anything, token, false).Return(caller, nil)

				mockTx.On("BeginTx", mock.Anything).Return(context.Background(), nil)
				mockTx.On("CommitTx", mock.Anything).Return(nil)
				mockTx.On("RollbackTx", mock.Anything).Return(nil)

				session := &models.UserSession{
					UserID:    userID,
					UserAgent: "test-agent",
					Metadata:  models.ResourceMetadata{ID: sessionID},
				}
				mockUserSessions.On("CreateUserSession", mock.Anything, mock.AnythingOfType("*models.UserSession")).Return(session, nil)
				mockUserSessions.On("GetUserSessions", mock.Anything, mock.AnythingOfType("*db.GetUserSessionsInput")).Return(&db.UserSessionsResult{
					UserSessions: []models.UserSession{},
					PageInfo:     &pagination.PageInfo{TotalCount: pagination.StaticCount(0)},
				}, nil)

				mockSigning.On("GenerateToken", mock.Anything, mock.AnythingOfType("*sign.TokenInput")).Return([]byte("access-token"), nil).Times(3)
			},
		},
		{
			name: "successful creation with username and password",
			input: &CreateSessionInput{
				Username:  &username,
				Password:  &password,
				UserAgent: "test-agent",
			},
			expectLogin: &audit.UserLoginDetails{Method: audit.UserLoginMethodPassword},
			setupContext: func() context.Context {
				return context.Background()
			},
			mockSetup: func(mockUserSessions *db.MockUserSessions, mockUsers *db.MockUsers, mockTx *db.MockTransactions, _ *auth.MockAuthenticator, mockSigning *sign.MockJWTKeyManager) {
				user := &models.User{
					Metadata: models.ResourceMetadata{ID: userID},
					Email:    email,
				}
				err := user.SetPassword(password)
				require.NoError(t, err)
				mockUsers.On("GetUserByTRN", mock.Anything, trn.TypeUser.Build(username)).Return(user, nil)

				mockTx.On("BeginTx", mock.Anything).Return(context.Background(), nil)
				mockTx.On("CommitTx", mock.Anything).Return(nil)
				mockTx.On("RollbackTx", mock.Anything).Return(nil)

				session := &models.UserSession{
					UserID:    userID,
					UserAgent: "test-agent",
					Metadata:  models.ResourceMetadata{ID: sessionID},
				}
				mockUserSessions.On("CreateUserSession", mock.Anything, mock.AnythingOfType("*models.UserSession")).Return(session, nil)
				mockUserSessions.On("GetUserSessions", mock.Anything, mock.AnythingOfType("*db.GetUserSessionsInput")).Return(&db.UserSessionsResult{
					UserSessions: []models.UserSession{},
					PageInfo:     &pagination.PageInfo{TotalCount: pagination.StaticCount(0)},
				}, nil)

				mockSigning.On("GenerateToken", mock.Anything, mock.AnythingOfType("*sign.TokenInput")).Return([]byte("access-token"), nil).Times(3)
			},
		},
		{
			// Usernames are stored lowercase, so a username login ignores case.
			name: "username login ignores case",
			input: &CreateSessionInput{
				Username:  &mixedCaseUsername,
				Password:  &password,
				UserAgent: "test-agent",
			},
			expectLogin: &audit.UserLoginDetails{Method: audit.UserLoginMethodPassword},
			setupContext: func() context.Context {
				return context.Background()
			},
			mockSetup: func(mockUserSessions *db.MockUserSessions, mockUsers *db.MockUsers, mockTx *db.MockTransactions, _ *auth.MockAuthenticator, mockSigning *sign.MockJWTKeyManager) {
				passwordLogin(mockUserSessions, mockUsers, mockTx, mockSigning, true)
			},
		},
		{
			name: "email login",
			input: &CreateSessionInput{
				Username:  &email,
				Password:  &password,
				UserAgent: "test-agent",
			},
			expectLogin: &audit.UserLoginDetails{Method: audit.UserLoginMethodPassword},
			setupContext: func() context.Context {
				return context.Background()
			},
			mockSetup: func(mockUserSessions *db.MockUserSessions, mockUsers *db.MockUsers, mockTx *db.MockTransactions, _ *auth.MockAuthenticator, mockSigning *sign.MockJWTKeyManager) {
				passwordLogin(mockUserSessions, mockUsers, mockTx, mockSigning, true)
			},
		},
		{
			name: "email login still matches the email exactly",
			input: &CreateSessionInput{
				Username:  &mixedCaseEmail,
				Password:  &password,
				UserAgent: "test-agent",
			},
			setupContext: func() context.Context {
				return context.Background()
			},
			mockSetup: func(mockUserSessions *db.MockUserSessions, mockUsers *db.MockUsers, mockTx *db.MockTransactions, _ *auth.MockAuthenticator, mockSigning *sign.MockJWTKeyManager) {
				passwordLogin(mockUserSessions, mockUsers, mockTx, mockSigning, false)
			},
			expectErrorMessage: ErrInvalidLoginCredentials.Error(),
		},
		{
			name: "audit event fails",
			input: &CreateSessionInput{
				Username:  &username,
				Password:  &password,
				UserAgent: "test-agent",
			},
			setupContext: func() context.Context {
				return context.Background()
			},
			mockSetup: func(mockUserSessions *db.MockUserSessions, mockUsers *db.MockUsers, mockTx *db.MockTransactions, _ *auth.MockAuthenticator, _ *sign.MockJWTKeyManager) {
				user := &models.User{Metadata: models.ResourceMetadata{ID: userID}, Email: email}
				require.NoError(t, user.SetPassword(password))
				mockUsers.On("GetUserByTRN", mock.Anything, trn.TypeUser.Build(username)).Return(user, nil)

				mockTx.On("BeginTx", mock.Anything).Return(context.Background(), nil)
				mockTx.On("RollbackTx", mock.Anything).Return(nil)

				mockUserSessions.On("CreateUserSession", mock.Anything, mock.AnythingOfType("*models.UserSession")).
					Return(&models.UserSession{UserID: userID, Metadata: models.ResourceMetadata{ID: sessionID}}, nil)
				mockUserSessions.On("GetUserSessions", mock.Anything, mock.AnythingOfType("*db.GetUserSessionsInput")).Return(&db.UserSessionsResult{
					UserSessions: []models.UserSession{},
					PageInfo:     &pagination.PageInfo{TotalCount: pagination.StaticCount(0)},
				}, nil)
			},
			auditErr:           errors.New("audit failed"),
			expectErrorMessage: "failed to create audit event",
		},
		{
			name: "invalid token",
			input: &CreateSessionInput{
				Token:     &token,
				UserAgent: "test-agent",
			},
			setupContext: func() context.Context {
				return context.Background()
			},
			mockSetup: func(_ *db.MockUserSessions, _ *db.MockUsers, _ *db.MockTransactions, mockAuth *auth.MockAuthenticator, _ *sign.MockJWTKeyManager) {
				mockAuth.On("Authenticate", mock.Anything, token, false).Return(nil, errors.New("invalid token"))
			},
			expectErrorMessage: "oidc token is invalid",
		},
		{
			name: "session already exists",
			input: &CreateSessionInput{
				Token:     &token,
				UserAgent: "test-agent",
			},
			setupContext: func() context.Context {
				user := &models.User{
					Metadata: models.ResourceMetadata{ID: userID},
				}
				caller := &auth.UserCaller{
					User:          user,
					UserSessionID: &sessionID,
				}
				return auth.WithCaller(context.Background(), caller)
			},
			mockSetup: func(_ *db.MockUserSessions, _ *db.MockUsers, _ *db.MockTransactions, mockAuth *auth.MockAuthenticator, _ *sign.MockJWTKeyManager) {
				user := &models.User{
					Metadata: models.ResourceMetadata{ID: userID},
				}
				caller := &auth.UserCaller{User: user}
				mockAuth.On("Authenticate", mock.Anything, token, false).Return(caller, nil)
			},
			expectErrorMessage: "an active session already exists for this user",
		},
		{
			name: "missing required fields",
			input: &CreateSessionInput{
				UserAgent: "test-agent",
			},
			setupContext: func() context.Context {
				return context.Background()
			},
			expectErrorMessage: "either token or username and password must be provided",
		},
		{
			name: "user credential login disabled",
			input: &CreateSessionInput{
				Username:  &username,
				Password:  &password,
				UserAgent: "test-agent",
			},
			setupContext: func() context.Context {
				return context.Background()
			},
			expectErrorMessage: "user credential login is disabled",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			mockUserSessions := db.NewMockUserSessions(t)
			mockUsers := db.NewMockUsers(t)
			mockTransactions := db.NewMockTransactions(t)
			mockDBClient := &db.Client{
				UserSessions: mockUserSessions,
				Users:        mockUsers,
				Transactions: mockTransactions,
			}
			mockAuthenticator := &auth.MockAuthenticator{}
			mockJWTKeyManager := &sign.MockJWTKeyManager{}
			logger, _ := logger.NewForTest()

			if test.mockSetup != nil {
				test.mockSetup(mockUserSessions, mockUsers, mockTransactions, mockAuthenticator, mockJWTKeyManager)
			}

			if test.auditErr != nil {
				outbox := db.NewMockAuditEventOutbox(t)
				outbox.On("CreateOutboxEvent", mock.Anything, mock.Anything).Return(nil, test.auditErr)
				mockDBClient.AuditEventOutbox = outbox
			}
			recorder := audittest.Stub(t, mockDBClient)
			manager := &sessionManager{
				dbClient:                      mockDBClient,
				jwtKeyManager:                 mockJWTKeyManager,
				authenticator:                 mockAuthenticator,
				logger:                        logger,
				accessTokenExpirationMinutes:  15 * time.Minute,
				refreshTokenExpirationMinutes: 60 * time.Minute,
				maxSessionsPerUser:            5,
				userCredentialLoginEnabled:    test.name != "user credential login disabled",
				failedLoginLimiter:            newDisabledFailedLoginLimiter(t),
			}

			ctx := test.setupContext()
			response, err := manager.CreateSession(ctx, test.input)

			if test.expectErrorMessage != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), test.expectErrorMessage)
				assert.Nil(t, response)
			} else {
				require.NoError(t, err)
				require.NotNil(t, response)
				assert.NotEmpty(t, response.AccessToken)
				assert.NotEmpty(t, response.RefreshToken)
				assert.NotEmpty(t, response.CSRFToken)
				assert.NotNil(t, response.Session)
			}

			if test.expectLogin == nil {
				assert.Empty(t, recorder.Actions())
				return
			}
			login := recordedLogin(t, recorder, userID, sessionID)
			assert.Equal(t, test.expectLogin.Method, login.Method)
			assert.Equal(t, test.expectLogin.IDPIssuer, login.IDPIssuer)
			assertTimestamp(t, response.Session.Expiration, login.ExpiresAt)
		})
	}
}
func TestManager_CreateSession_FailedLoginLimit(t *testing.T) {
	password := "testpass"
	user := &models.User{
		Metadata: models.ResourceMetadata{ID: "22222222-3333-4444-8555-666666666666"},
		Username: "testuser",
		Email:    "testuser@example.com",
	}
	require.NoError(t, user.SetPassword(password))

	newManager := func(t *testing.T, mockDBClient *db.Client, mockJWTKeyManager sign.JWTKeyManager) *sessionManager {
		log, _ := logger.NewForTest()
		failedLoginLimiter, err := ratelimit.NewFailedLoginLimiter(&config.Config{
			FailedLoginCredentialsRateLimitCapacity:   2,
			FailedLoginCredentialsRateLimitRefillRate: 1.0 / 60,
			FailedLoginOIDCRateLimitCapacity:          2,
			FailedLoginOIDCRateLimitRefillRate:        1.0 / 60,
			FailedLoginIPRateLimitCapacity:            20,
			FailedLoginIPRateLimitRefillRate:          1.0 / 30,
		}, memory.New(t.Context()), log)
		require.NoError(t, err)

		return &sessionManager{
			dbClient:                      mockDBClient,
			jwtKeyManager:                 mockJWTKeyManager,
			logger:                        log,
			accessTokenExpirationMinutes:  15 * time.Minute,
			refreshTokenExpirationMinutes: 60 * time.Minute,
			maxSessionsPerUser:            5,
			userCredentialLoginEnabled:    true,
			failedLoginLimiter:            failedLoginLimiter,
		}
	}

	loginFrom := func(ctx context.Context, manager *sessionManager, username, password string) error {
		_, err := manager.CreateSession(ctx, &CreateSessionInput{Username: &username, Password: &password})
		return err
	}
	login := func(manager *sessionManager, username, password string) error {
		return loginFrom(context.Background(), manager, username, password)
	}

	t.Run("blocks after failed attempts, even with the right password", func(t *testing.T) {
		mockUsers := db.NewMockUsers(t)
		// Only the two allowed attempts look the user up; the blocked one doesn't check the password.
		mockUsers.On("GetUserByTRN", mock.Anything, trn.TypeUser.Build("testuser")).Return(user, nil).Times(2)
		manager := newManager(t, &db.Client{Users: mockUsers}, &sign.MockJWTKeyManager{})

		assert.Equal(t, ErrInvalidLoginCredentials, login(manager, "testuser", "wrong"))
		// The email form of the username counts against the same account.
		assert.Equal(t, ErrInvalidLoginCredentials, login(manager, "testuser@example.com", "wrong"))
		assert.Equal(t, ErrInvalidLoginCredentials, login(manager, "testuser", password))
	})

	t.Run("failures from another IP don't block the owner", func(t *testing.T) {
		mockUsers := db.NewMockUsers(t)
		// Two lookups from the attacker's IP, none for its blocked attempt, and one from the owner's IP.
		mockUsers.On("GetUserByTRN", mock.Anything, trn.TypeUser.Build("testuser")).Return(user, nil).Times(3)
		manager := newManager(t, &db.Client{Users: mockUsers}, &sign.MockJWTKeyManager{})
		attacker := auth.WithClientIP(context.Background(), "10.0.0.1")
		owner := auth.WithClientIP(context.Background(), "10.0.0.2")

		for i := 0; i < 3; i++ {
			assert.Equal(t, ErrInvalidLoginCredentials, loginFrom(attacker, manager, "testuser", "wrong"))
		}
		// Not blocked, so the password is checked.
		assert.Equal(t, ErrInvalidLoginCredentials, loginFrom(owner, manager, "testuser", "wrong"))
	})

	t.Run("lookup errors don't count", func(t *testing.T) {
		mockUsers := db.NewMockUsers(t)
		dbErr := errors.New("db down")
		// More errors than the capacity of 2, then a wrong password that is still checked.
		mockUsers.On("GetUserByTRN", mock.Anything, trn.TypeUser.Build("testuser")).Return(nil, dbErr).Times(3)
		mockUsers.On("GetUserByTRN", mock.Anything, trn.TypeUser.Build("testuser")).Return(user, nil).Once()
		manager := newManager(t, &db.Client{Users: mockUsers}, &sign.MockJWTKeyManager{})

		for i := 0; i < 3; i++ {
			assert.Equal(t, dbErr, login(manager, "testuser", password))
		}
		assert.Equal(t, ErrInvalidLoginCredentials, login(manager, "testuser", "wrong"))
	})

	t.Run("failures are logged without what was typed", func(t *testing.T) {
		mockUsers := db.NewMockUsers(t)
		mockUsers.On("GetUserByTRN", mock.Anything, trn.TypeUser.Build("my-password")).Return(nil, nil).Once()
		mockUsers.On("GetUserByTRN", mock.Anything, trn.TypeUser.Build("testuser")).Return(user, nil).Once()
		manager := newManager(t, &db.Client{Users: mockUsers}, &sign.MockJWTKeyManager{})
		log, observed := logger.NewForTest()
		manager.logger = log
		ctx := auth.WithClientIP(context.Background(), "10.0.0.1")

		assert.Equal(t, ErrInvalidLoginCredentials, loginFrom(ctx, manager, "my-password", "wrong"))
		assert.Equal(t, ErrInvalidLoginCredentials, loginFrom(ctx, manager, "testuser", "wrong"))

		entries := observed.FilterMessage("Failed login attempt").All()
		require.Len(t, entries, 2)
		assert.Equal(t, map[string]any{"reason": "user not found", "clientIP": "10.0.0.1"}, entries[0].ContextMap())
		assert.Equal(t, map[string]any{"reason": "invalid password", "clientIP": "10.0.0.1", "userID": user.Metadata.ID}, entries[1].ContextMap())
	})

	t.Run("email mismatches count", func(t *testing.T) {
		mockUsers := db.NewMockUsers(t)
		// The two mismatches look the user up; the blocked login doesn't.
		mockUsers.On("GetUserByTRN", mock.Anything, trn.TypeUser.Build("testuser")).Return(user, nil).Times(2)
		manager := newManager(t, &db.Client{Users: mockUsers}, &sign.MockJWTKeyManager{})

		for i := 0; i < 3; i++ {
			assert.Equal(t, ErrInvalidLoginCredentials, login(manager, "testuser@other.com", password))
		}
	})

	t.Run("blocks unknown users the same way", func(t *testing.T) {
		mockUsers := db.NewMockUsers(t)
		mockUsers.On("GetUserByTRN", mock.Anything, trn.TypeUser.Build("nobody")).Return(nil, nil).Times(2)
		manager := newManager(t, &db.Client{Users: mockUsers}, &sign.MockJWTKeyManager{})

		for i := 0; i < 3; i++ {
			assert.Equal(t, ErrInvalidLoginCredentials, login(manager, "nobody", "wrong"))
		}
	})

	t.Run("successful logins do not count", func(t *testing.T) {
		mockUsers := db.NewMockUsers(t)
		mockUsers.On("GetUserByTRN", mock.Anything, trn.TypeUser.Build("testuser")).Return(user, nil)
		mockTransactions := db.NewMockTransactions(t)
		mockTransactions.On("BeginTx", mock.Anything).Return(context.Background(), nil)
		mockTransactions.On("CommitTx", mock.Anything).Return(nil)
		mockTransactions.On("RollbackTx", mock.Anything).Return(nil)
		mockUserSessions := db.NewMockUserSessions(t)
		mockUserSessions.On("CreateUserSession", mock.Anything, mock.Anything).
			Return(&models.UserSession{UserID: user.Metadata.ID, Metadata: models.ResourceMetadata{ID: "01234567-89ab-cdef-0123-456789abcdef"}}, nil)
		mockUserSessions.On("GetUserSessions", mock.Anything, mock.Anything).Return(&db.UserSessionsResult{
			PageInfo: &pagination.PageInfo{TotalCount: pagination.StaticCount(0)},
		}, nil)
		mockJWTKeyManager := &sign.MockJWTKeyManager{}
		mockJWTKeyManager.On("GenerateToken", mock.Anything, mock.Anything).Return([]byte("token"), nil)

		dbClient := &db.Client{Users: mockUsers, Transactions: mockTransactions, UserSessions: mockUserSessions}
		audittest.Stub(t, dbClient)
		manager := newManager(t, dbClient, mockJWTKeyManager)

		// More successful logins than the capacity, with one failure in between.
		require.NoError(t, login(manager, "testuser", password))
		assert.Equal(t, ErrInvalidLoginCredentials, login(manager, "testuser", "wrong"))
		for i := 0; i < 3; i++ {
			require.NoError(t, login(manager, "testuser", password), "login %d", i+1)
		}
	})
}

func TestManager_RefreshSession(t *testing.T) {
	sessionID := "01234567-89ab-cdef-0123-456789abcdef"
	userID := "11111111-2222-4333-8444-555555555555"
	refreshTokenID := "refresh-123"
	refreshToken := "valid-refresh-token"

	tests := []struct {
		name               string
		refreshToken       string
		mockSetup          func(*db.MockUserSessions, *sign.MockJWTKeyManager)
		expectErrorMessage string
	}{
		{
			name:         "successful refresh",
			refreshToken: refreshToken,
			mockSetup: func(mockUserSessions *db.MockUserSessions, mockSigning *sign.MockJWTKeyManager) {
				verifyOutput := &sign.VerifyTokenOutput{
					PrivateClaims: map[string]string{
						"type":              refreshTokenType,
						auth.SessionIDClaim: gid.ToGlobalID(types.UserSessionModelType, sessionID),
					},
					Token: &mockJWT{jwtID: refreshTokenID},
				}
				mockSigning.On("VerifyToken", mock.Anything, refreshToken).Return(verifyOutput, nil)

				session := &models.UserSession{
					UserID:         userID,
					RefreshTokenID: refreshTokenID,
					Expiration:     time.Now().Add(time.Hour),
					Metadata:       models.ResourceMetadata{ID: sessionID},
				}
				mockUserSessions.On("GetUserSessions", mock.Anything, mock.AnythingOfType("*db.GetUserSessionsInput")).Return(&db.UserSessionsResult{
					UserSessions: []models.UserSession{*session},
				}, nil)

				updatedSession := *session
				updatedSession.RefreshTokenID = "new-refresh-123"
				mockUserSessions.On("UpdateUserSession", mock.Anything, mock.AnythingOfType("*models.UserSession")).Return(&updatedSession, nil)

				mockSigning.On("GenerateToken", mock.Anything, mock.AnythingOfType("*sign.TokenInput")).Return([]byte("new-token"), nil).Times(2)
			},
		},
		{
			name:         "invalid refresh token",
			refreshToken: "invalid-token",
			mockSetup: func(_ *db.MockUserSessions, mockSigning *sign.MockJWTKeyManager) {
				mockSigning.On("VerifyToken", mock.Anything, "invalid-token").Return(nil, errors.New("invalid token"))
			},
			expectErrorMessage: "refresh token is invalid",
		},
		{
			name:         "wrong token type",
			refreshToken: refreshToken,
			mockSetup: func(_ *db.MockUserSessions, mockSigning *sign.MockJWTKeyManager) {
				verifyOutput := &sign.VerifyTokenOutput{
					PrivateClaims: map[string]string{
						"type":              "wrong-type",
						auth.SessionIDClaim: gid.ToGlobalID(types.UserSessionModelType, sessionID),
					},
					Token: &mockJWT{jwtID: refreshTokenID},
				}
				mockSigning.On("VerifyToken", mock.Anything, refreshToken).Return(verifyOutput, nil)
			},
			expectErrorMessage: "token is not a refresh token",
		},
		{
			name:         "no session found",
			refreshToken: refreshToken,
			mockSetup: func(mockUserSessions *db.MockUserSessions, mockSigning *sign.MockJWTKeyManager) {
				verifyOutput := &sign.VerifyTokenOutput{
					PrivateClaims: map[string]string{
						"type":              refreshTokenType,
						auth.SessionIDClaim: gid.ToGlobalID(types.UserSessionModelType, sessionID),
					},
					Token: &mockJWT{jwtID: refreshTokenID},
				}
				mockSigning.On("VerifyToken", mock.Anything, refreshToken).Return(verifyOutput, nil)

				mockUserSessions.On("GetUserSessions", mock.Anything, mock.AnythingOfType("*db.GetUserSessionsInput")).Return(&db.UserSessionsResult{
					UserSessions: []models.UserSession{},
				}, nil)
			},
			expectErrorMessage: "no user session found for refresh token",
		},
		{
			name:         "expired session",
			refreshToken: refreshToken,
			mockSetup: func(mockUserSessions *db.MockUserSessions, mockSigning *sign.MockJWTKeyManager) {
				verifyOutput := &sign.VerifyTokenOutput{
					PrivateClaims: map[string]string{
						"type":              refreshTokenType,
						auth.SessionIDClaim: gid.ToGlobalID(types.UserSessionModelType, sessionID),
					},
					Token: &mockJWT{jwtID: refreshTokenID},
				}
				mockSigning.On("VerifyToken", mock.Anything, refreshToken).Return(verifyOutput, nil)

				session := &models.UserSession{
					UserID:         userID,
					RefreshTokenID: refreshTokenID,
					Expiration:     time.Now().Add(-time.Hour),
					Metadata:       models.ResourceMetadata{ID: sessionID},
				}
				mockUserSessions.On("GetUserSessions", mock.Anything, mock.AnythingOfType("*db.GetUserSessionsInput")).Return(&db.UserSessionsResult{
					UserSessions: []models.UserSession{*session},
				}, nil)
			},
			expectErrorMessage: "no valid user session found for refresh token",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			mockUserSessions := db.NewMockUserSessions(t)
			mockDBClient := &db.Client{
				UserSessions: mockUserSessions,
			}
			mockJWTKeyManager := &sign.MockJWTKeyManager{}

			if test.mockSetup != nil {
				test.mockSetup(mockUserSessions, mockJWTKeyManager)
			}

			manager := &sessionManager{
				dbClient:      mockDBClient,
				jwtKeyManager: mockJWTKeyManager,
			}

			response, err := manager.RefreshSession(context.Background(), test.refreshToken)

			if test.expectErrorMessage != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), test.expectErrorMessage)
				assert.Nil(t, response)
			} else {
				require.NoError(t, err)
				require.NotNil(t, response)
				assert.NotEmpty(t, response.AccessToken)
				assert.NotEmpty(t, response.RefreshToken)
				assert.NotNil(t, response.Session)
			}
		})
	}
}
func TestManager_InvalidateSession(t *testing.T) {
	sessionID := "01234567-89ab-cdef-0123-456789abcdef"
	userID := "11111111-2222-4333-8444-555555555555"
	accessToken := "valid-access-token"
	refreshToken := "valid-refresh-token"

	tests := []struct {
		name         string
		accessToken  string
		refreshToken string
		mockSetup    func(*db.MockUserSessions, *sign.MockJWTKeyManager)
		expectLogout bool
		// userGone is set when the session's user no longer exists, so no logout event is recorded.
		userGone           bool
		expectErrorMessage string
	}{
		{
			name:         "the session of a user that no longer exists is deleted without an event",
			refreshToken: refreshToken,
			expectLogout: true,
			userGone:     true,
			mockSetup: func(mockUserSessions *db.MockUserSessions, mockSigning *sign.MockJWTKeyManager) {
				mockSigning.On("VerifyToken", mock.Anything, refreshToken).Return(&sign.VerifyTokenOutput{
					PrivateClaims: map[string]string{
						"type":              refreshTokenType,
						auth.SessionIDClaim: gid.ToGlobalID(types.UserSessionModelType, sessionID),
					},
				}, nil)
				session := &models.UserSession{UserID: userID, Metadata: models.ResourceMetadata{ID: sessionID}}
				mockUserSessions.On("GetUserSessionByID", mock.Anything, sessionID).Return(session, nil)
				mockUserSessions.On("DeleteUserSession", mock.Anything, session).Return(nil)
			},
		},
		{
			name:         "successful invalidation with refresh token",
			expectLogout: true,
			refreshToken: refreshToken,
			mockSetup: func(mockUserSessions *db.MockUserSessions, mockSigning *sign.MockJWTKeyManager) {
				verifyOutput := &sign.VerifyTokenOutput{
					PrivateClaims: map[string]string{
						"type":              refreshTokenType,
						auth.SessionIDClaim: gid.ToGlobalID(types.UserSessionModelType, sessionID),
					},
				}
				mockSigning.On("VerifyToken", mock.Anything, refreshToken).Return(verifyOutput, nil)

				session := &models.UserSession{
					UserID:   userID,
					Metadata: models.ResourceMetadata{ID: sessionID},
				}
				mockUserSessions.On("GetUserSessionByID", mock.Anything, sessionID).Return(session, nil)
				mockUserSessions.On("DeleteUserSession", mock.Anything, session).Return(nil)
			},
		},
		{
			name:         "successful invalidation with access token",
			accessToken:  accessToken,
			expectLogout: true,
			mockSetup: func(mockUserSessions *db.MockUserSessions, mockSigning *sign.MockJWTKeyManager) {
				verifyOutput := &sign.VerifyTokenOutput{
					PrivateClaims: map[string]string{
						"type":              auth.UserSessionAccessTokenType,
						auth.SessionIDClaim: gid.ToGlobalID(types.UserSessionModelType, sessionID),
					},
				}
				mockSigning.On("VerifyToken", mock.Anything, accessToken).Return(verifyOutput, nil)

				session := &models.UserSession{
					UserID:   userID,
					Metadata: models.ResourceMetadata{ID: sessionID},
				}
				mockUserSessions.On("GetUserSessionByID", mock.Anything, sessionID).Return(session, nil)
				mockUserSessions.On("DeleteUserSession", mock.Anything, session).Return(nil)
			},
		},
		{
			name: "no tokens provided",
		},
		{
			name:         "session not found",
			refreshToken: refreshToken,
			mockSetup: func(mockUserSessions *db.MockUserSessions, mockSigning *sign.MockJWTKeyManager) {
				verifyOutput := &sign.VerifyTokenOutput{
					PrivateClaims: map[string]string{
						"type":              refreshTokenType,
						auth.SessionIDClaim: gid.ToGlobalID(types.UserSessionModelType, sessionID),
					},
				}
				mockSigning.On("VerifyToken", mock.Anything, refreshToken).Return(verifyOutput, nil)
				mockUserSessions.On("GetUserSessionByID", mock.Anything, sessionID).Return(nil, nil)
			},
		},
		{
			name:         "invalid refresh token type",
			refreshToken: refreshToken,
			mockSetup: func(_ *db.MockUserSessions, mockSigning *sign.MockJWTKeyManager) {
				verifyOutput := &sign.VerifyTokenOutput{
					PrivateClaims: map[string]string{
						"type":              "wrong-type",
						auth.SessionIDClaim: gid.ToGlobalID(types.UserSessionModelType, sessionID),
					},
				}
				mockSigning.On("VerifyToken", mock.Anything, refreshToken).Return(verifyOutput, nil)
			},
			expectErrorMessage: "token is not a refresh token",
		},
		{
			name:        "invalid access token type",
			accessToken: accessToken,
			mockSetup: func(_ *db.MockUserSessions, mockSigning *sign.MockJWTKeyManager) {
				verifyOutput := &sign.VerifyTokenOutput{
					PrivateClaims: map[string]string{
						"type":              "wrong-type",
						auth.SessionIDClaim: gid.ToGlobalID(types.UserSessionModelType, sessionID),
					},
				}
				mockSigning.On("VerifyToken", mock.Anything, accessToken).Return(verifyOutput, nil)
			},
			expectErrorMessage: "token is not an access token",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			mockUserSessions := db.NewMockUserSessions(t)
			mockUsers := db.NewMockUsers(t)
			mockTransactions := db.NewMockTransactions(t)
			mockDBClient := &db.Client{
				UserSessions: mockUserSessions,
				Users:        mockUsers,
				Transactions: mockTransactions,
			}
			mockJWTKeyManager := &sign.MockJWTKeyManager{}

			if test.mockSetup != nil {
				test.mockSetup(mockUserSessions, mockJWTKeyManager)
			}

			if test.expectLogout {
				mockTransactions.On("BeginTx", mock.Anything).Return(context.Background(), nil)
				mockTransactions.On("CommitTx", mock.Anything).Return(nil)
				mockTransactions.On("RollbackTx", mock.Anything).Return(nil)
				if test.userGone {
					mockUsers.On("GetUserByID", mock.Anything, userID).Return(nil, nil)
				} else {
					mockUsers.On("GetUserByID", mock.Anything, userID).Return(&models.User{Metadata: models.ResourceMetadata{ID: userID}}, nil)
				}
			}

			testLogger, _ := logger.NewForTest()
			recorder := audittest.Stub(t, mockDBClient)
			manager := &sessionManager{
				dbClient:      mockDBClient,
				jwtKeyManager: mockJWTKeyManager,
				logger:        testLogger,
			}

			err := manager.InvalidateSession(context.Background(), test.accessToken, test.refreshToken)

			if test.expectErrorMessage != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), test.expectErrorMessage)
			} else {
				require.NoError(t, err)
			}

			if !test.expectLogout || test.userGone {
				assert.Empty(t, recorder.Actions())
				return
			}
			assert.Equal(t, []audit.Action{audit.ActionUserLogout}, recorder.Actions())
			assertSessionActor(t, recorder.Event(audit.ActionUserLogout), userID, sessionID)
		})
	}
}
func TestManager_VerifyCSRFToken(t *testing.T) {
	sessionID := "01234567-89ab-cdef-0123-456789abcdef"
	csrfToken := "valid-csrf-token"

	tests := []struct {
		name               string
		requestSessionID   string
		csrfToken          string
		mockSetup          func(*sign.MockJWTKeyManager)
		expectErrorMessage string
	}{
		{
			name:             "successful verification",
			requestSessionID: sessionID,
			csrfToken:        csrfToken,
			mockSetup: func(mockSigning *sign.MockJWTKeyManager) {
				verifyOutput := &sign.VerifyTokenOutput{
					PrivateClaims: map[string]string{
						"type":              auth.UserSessionCSRFTokenType,
						auth.SessionIDClaim: gid.ToGlobalID(types.UserSessionModelType, sessionID),
					},
				}
				mockSigning.On("VerifyToken", mock.Anything, csrfToken).Return(verifyOutput, nil)
			},
		},
		{
			name:             "invalid csrf token",
			requestSessionID: sessionID,
			csrfToken:        "invalid-token",
			mockSetup: func(mockSigning *sign.MockJWTKeyManager) {
				mockSigning.On("VerifyToken", mock.Anything, "invalid-token").Return(nil, errors.New("invalid token"))
			},
			expectErrorMessage: "csrf token is invalid",
		},
		{
			name:             "wrong token type",
			requestSessionID: sessionID,
			csrfToken:        csrfToken,
			mockSetup: func(mockSigning *sign.MockJWTKeyManager) {
				verifyOutput := &sign.VerifyTokenOutput{
					PrivateClaims: map[string]string{
						"type":              "wrong-type",
						auth.SessionIDClaim: gid.ToGlobalID(types.UserSessionModelType, sessionID),
					},
				}
				mockSigning.On("VerifyToken", mock.Anything, csrfToken).Return(verifyOutput, nil)
			},
			expectErrorMessage: "csrf token has an invalid type",
		},
		{
			name:             "missing session id claim",
			requestSessionID: sessionID,
			csrfToken:        csrfToken,
			mockSetup: func(mockSigning *sign.MockJWTKeyManager) {
				verifyOutput := &sign.VerifyTokenOutput{
					PrivateClaims: map[string]string{
						"type": auth.UserSessionCSRFTokenType,
					},
				}
				mockSigning.On("VerifyToken", mock.Anything, csrfToken).Return(verifyOutput, nil)
			},
			expectErrorMessage: "csrf token is missing session id claim",
		},
		{
			name:             "session id mismatch",
			requestSessionID: sessionID,
			csrfToken:        csrfToken,
			mockSetup: func(mockSigning *sign.MockJWTKeyManager) {
				verifyOutput := &sign.VerifyTokenOutput{
					PrivateClaims: map[string]string{
						"type":              auth.UserSessionCSRFTokenType,
						auth.SessionIDClaim: gid.ToGlobalID(types.UserSessionModelType, "different-session"),
					},
				}
				mockSigning.On("VerifyToken", mock.Anything, csrfToken).Return(verifyOutput, nil)
			},
			expectErrorMessage: "csrf token session id does not match current session",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			mockJWTKeyManager := &sign.MockJWTKeyManager{}

			if test.mockSetup != nil {
				test.mockSetup(mockJWTKeyManager)
			}

			manager := &sessionManager{
				jwtKeyManager: mockJWTKeyManager,
			}

			err := manager.VerifyCSRFToken(context.Background(), test.requestSessionID, test.csrfToken)

			if test.expectErrorMessage != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), test.expectErrorMessage)
			} else {
				require.NoError(t, err)
			}
		})
	}
}
func TestManager_ExchangeOAuthCodeForSessionToken(t *testing.T) {
	sessionID := "01234567-89ab-cdef-0123-456789abcdef"
	userID := "11111111-2222-4333-8444-555555555555"
	oauthCode := "valid-oauth-code"
	codeVerifier := "valid-code-verifier"
	redirectURI := "http://localhost:8080"

	tests := []struct {
		name               string
		input              *ExchangeOAuthCodeForSessionTokenInput
		mockSetup          func(*db.MockUserSessions, *sign.MockJWTKeyManager)
		expectLogin        bool
		expectErrorMessage string
	}{
		{
			name:        "successful exchange",
			expectLogin: true,
			input: &ExchangeOAuthCodeForSessionTokenInput{
				OAuthCode:         oauthCode,
				OAuthCodeVerifier: codeVerifier,
				RedirectURI:       redirectURI,
			},
			mockSetup: func(mockUserSessions *db.MockUserSessions, mockSigning *sign.MockJWTKeyManager) {
				// Create sha256 hash of code verifier for comparison
				hash := sha256.Sum256([]byte(codeVerifier))
				hashedVerifier := base64.RawURLEncoding.EncodeToString(hash[:])
				session := &models.UserSession{
					UserID:                   userID,
					Expiration:               time.Now().Add(time.Hour),
					OAuthCode:                &oauthCode,
					OAuthCodeChallenge:       &hashedVerifier,
					OAuthCodeChallengeMethod: ptr.String("S256"),
					OAuthCodeExpiration:      ptr.Time(time.Now().Add(time.Minute)),
					OAuthRedirectURI:         &redirectURI,
					Metadata:                 models.ResourceMetadata{ID: sessionID},
				}

				mockUserSessions.On("GetUserSessions", mock.Anything, mock.AnythingOfType("*db.GetUserSessionsInput")).Return(&db.UserSessionsResult{
					UserSessions: []models.UserSession{*session},
				}, nil)

				updatedSession := *session
				updatedSession.OAuthCode = nil
				updatedSession.OAuthCodeChallenge = nil
				updatedSession.OAuthCodeChallengeMethod = nil
				updatedSession.OAuthCodeExpiration = nil
				updatedSession.OAuthRedirectURI = nil
				mockUserSessions.On("UpdateUserSession", mock.Anything, mock.AnythingOfType("*models.UserSession")).Return(&updatedSession, nil)

				mockSigning.On("GenerateToken", mock.Anything, mock.AnythingOfType("*sign.TokenInput")).Return([]byte("access-token"), nil)
			},
		},
		{
			name: "missing oauth code",
			input: &ExchangeOAuthCodeForSessionTokenInput{
				OAuthCodeVerifier: codeVerifier,
				RedirectURI:       redirectURI,
			},
			expectErrorMessage: "missing required fields in input",
		},
		{
			name: "missing code verifier",
			input: &ExchangeOAuthCodeForSessionTokenInput{
				OAuthCode:   oauthCode,
				RedirectURI: redirectURI,
			},
			expectErrorMessage: "missing required fields in input",
		},
		{
			name: "missing redirect uri",
			input: &ExchangeOAuthCodeForSessionTokenInput{
				OAuthCode:         oauthCode,
				OAuthCodeVerifier: codeVerifier,
			},
			expectErrorMessage: "missing required fields in input",
		},
		{
			name: "no session found for auth code",
			input: &ExchangeOAuthCodeForSessionTokenInput{
				OAuthCode:         oauthCode,
				OAuthCodeVerifier: codeVerifier,
				RedirectURI:       redirectURI,
			},
			mockSetup: func(mockUserSessions *db.MockUserSessions, _ *sign.MockJWTKeyManager) {
				mockUserSessions.On("GetUserSessions", mock.Anything, mock.AnythingOfType("*db.GetUserSessionsInput")).Return(&db.UserSessionsResult{
					UserSessions: []models.UserSession{},
				}, nil)
			},
			expectErrorMessage: "no user session found for auth code",
		},
		{
			name: "invalid redirect uri",
			input: &ExchangeOAuthCodeForSessionTokenInput{
				OAuthCode:         oauthCode,
				OAuthCodeVerifier: codeVerifier,
				RedirectURI:       "http://different.com",
			},
			mockSetup: func(mockUserSessions *db.MockUserSessions, _ *sign.MockJWTKeyManager) {
				session := &models.UserSession{
					UserID:           userID,
					Expiration:       time.Now().Add(time.Hour),
					OAuthCode:        &oauthCode,
					OAuthRedirectURI: &redirectURI,
					Metadata:         models.ResourceMetadata{ID: sessionID},
				}

				mockUserSessions.On("GetUserSessions", mock.Anything, mock.AnythingOfType("*db.GetUserSessionsInput")).Return(&db.UserSessionsResult{
					UserSessions: []models.UserSession{*session},
				}, nil)
			},
			expectErrorMessage: "invalid redirect uri",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			mockUserSessions := db.NewMockUserSessions(t)
			mockUsers := db.NewMockUsers(t)
			mockTransactions := db.NewMockTransactions(t)
			mockDBClient := &db.Client{
				UserSessions: mockUserSessions,
				Users:        mockUsers,
				Transactions: mockTransactions,
			}
			mockJWTKeyManager := &sign.MockJWTKeyManager{}

			if test.mockSetup != nil {
				test.mockSetup(mockUserSessions, mockJWTKeyManager)
			}

			if test.expectLogin {
				mockTransactions.On("BeginTx", mock.Anything).Return(context.Background(), nil)
				mockTransactions.On("CommitTx", mock.Anything).Return(nil)
				mockTransactions.On("RollbackTx", mock.Anything).Return(nil)
				mockUsers.On("GetUserByID", mock.Anything, userID).Return(&models.User{Metadata: models.ResourceMetadata{ID: userID}}, nil)
			}

			testLogger, _ := logger.NewForTest()
			recorder := audittest.Stub(t, mockDBClient)
			manager := &sessionManager{
				dbClient:                     mockDBClient,
				jwtKeyManager:                mockJWTKeyManager,
				logger:                       testLogger,
				accessTokenExpirationMinutes: 15 * time.Minute,
			}

			response, err := manager.ExchangeOAuthCodeForSessionToken(context.Background(), test.input)

			if test.expectErrorMessage != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), test.expectErrorMessage)
				assert.Nil(t, response)
			} else {
				require.NoError(t, err)
				require.NotNil(t, response)
				assert.NotEmpty(t, response.AccessToken)
				assert.Equal(t, int((15 * time.Minute).Seconds()), response.ExpiresIn)
			}

			if !test.expectLogin {
				assert.Empty(t, recorder.Actions())
				return
			}
			login := recordedLogin(t, recorder, userID, sessionID)
			assert.Equal(t, audit.UserLoginMethodOAuthCode, login.Method)
			assert.Empty(t, login.IDPIssuer)
			expiresAt, err := time.Parse(time.RFC3339Nano, login.ExpiresAt)
			require.NoError(t, err)
			assert.WithinDuration(t, time.Now().Add(15*time.Minute), expiresAt, time.Minute)
		})
	}
}
func TestSecureCookiesEnabled(t *testing.T) {
	assert.True(t, SecureCookiesEnabled("https://api.example.com"))
	assert.False(t, SecureCookiesEnabled("http://api.example.com"))
	assert.False(t, SecureCookiesEnabled("http://localhost:8000"))
	assert.False(t, SecureCookiesEnabled("://invalid"))
}

func TestValidateOAuthRedirectURI(t *testing.T) {
	tests := []struct {
		uri   string
		valid bool
	}{
		{uri: "http://localhost", valid: true},
		{uri: "http://localhost:8080", valid: true},
		{uri: "http://localhost:8080/callback?x=1", valid: true},
		// Userinfo makes the real host evil.com while still matching a "http://localhost:" prefix.
		{uri: "http://localhost:@evil.com/cb", valid: false},
		{uri: "http://localhost:8080@evil.com", valid: false},
		{uri: "http://user:pass@localhost:8080", valid: false},
		{uri: "http://localhost.evil.com", valid: false},
		{uri: "http://localhost:8080#frag", valid: false},
		{uri: "http://localhost:0", valid: false},
		{uri: "http://localhost:70000", valid: false},
		{uri: "https://localhost:8080", valid: false},
		{uri: "http://example.com", valid: false},
		{uri: "http:localhost", valid: false},
		{uri: "//localhost:8080", valid: false},
		{uri: "", valid: false},
	}

	for _, test := range tests {
		t.Run(test.uri, func(t *testing.T) {
			err := ValidateOAuthRedirectURI(test.uri)
			if test.valid {
				assert.NoError(t, err)
			} else {
				assert.Equal(t, errors.EInvalid, errors.ErrorCode(err))
			}
		})
	}
}

func TestManager_InitiateSessionOauthCodeFlow(t *testing.T) {
	sessionID := "01234567-89ab-cdef-0123-456789abcdef"
	userID := "11111111-2222-4333-8444-555555555555"

	tests := []struct {
		name               string
		input              *InitiateSessionOauthCodeFlowInput
		mockSetup          func(*db.MockUserSessions)
		expectErrorMessage string
	}{
		{
			name: "successful initiation",
			input: &InitiateSessionOauthCodeFlowInput{
				CodeChallenge:       "test-challenge",
				CodeChallengeMethod: "S256",
				RedirectURI:         "http://localhost:8080",
				UserSessionID:       sessionID,
			},
			mockSetup: func(mockUserSessions *db.MockUserSessions) {
				session := &models.UserSession{
					UserID:     userID,
					Expiration: time.Now().Add(time.Hour),
					Metadata:   models.ResourceMetadata{ID: sessionID},
				}

				mockUserSessions.On("GetUserSessionByID", mock.Anything, sessionID).Return(session, nil)
				mockUserSessions.On("UpdateUserSession", mock.Anything, mock.AnythingOfType("*models.UserSession")).Return(session, nil)
			},
		},
		{
			name: "invalid redirect uri - localhost as userinfo",
			input: &InitiateSessionOauthCodeFlowInput{
				CodeChallenge:       "test-challenge",
				CodeChallengeMethod: "S256",
				RedirectURI:         "http://localhost:@evil.com",
				UserSessionID:       sessionID,
			},
			expectErrorMessage: "invalid redirect uri",
		},
		{
			name: "invalid redirect uri - not localhost",
			input: &InitiateSessionOauthCodeFlowInput{
				CodeChallenge:       "test-challenge",
				CodeChallengeMethod: "S256",
				RedirectURI:         "http://example.com",
				UserSessionID:       sessionID,
			},
			expectErrorMessage: "invalid redirect uri",
		},
		{
			name: "invalid code challenge method",
			input: &InitiateSessionOauthCodeFlowInput{
				CodeChallenge:       "test-challenge",
				CodeChallengeMethod: "plain",
				RedirectURI:         "http://localhost:8080",
				UserSessionID:       sessionID,
			},
			expectErrorMessage: "invalid code challenge method",
		},
		{
			name: "session not found",
			input: &InitiateSessionOauthCodeFlowInput{
				CodeChallenge:       "test-challenge",
				CodeChallengeMethod: "S256",
				RedirectURI:         "http://localhost:8080",
				UserSessionID:       sessionID,
			},
			mockSetup: func(mockUserSessions *db.MockUserSessions) {
				mockUserSessions.On("GetUserSessionByID", mock.Anything, sessionID).Return(nil, nil)
			},
			expectErrorMessage: "user session not found or has expired",
		},
		{
			name: "expired session",
			input: &InitiateSessionOauthCodeFlowInput{
				CodeChallenge:       "test-challenge",
				CodeChallengeMethod: "S256",
				RedirectURI:         "http://localhost:8080",
				UserSessionID:       sessionID,
			},
			mockSetup: func(mockUserSessions *db.MockUserSessions) {
				session := &models.UserSession{
					UserID:     userID,
					Expiration: time.Now().Add(-time.Hour),
					Metadata:   models.ResourceMetadata{ID: sessionID},
				}

				mockUserSessions.On("GetUserSessionByID", mock.Anything, sessionID).Return(session, nil)
			},
			expectErrorMessage: "user session not found or has expired",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			mockUserSessions := db.NewMockUserSessions(t)
			mockDBClient := &db.Client{
				UserSessions: mockUserSessions,
			}

			if test.mockSetup != nil {
				test.mockSetup(mockUserSessions)
			}

			manager := &sessionManager{
				dbClient: mockDBClient,
			}

			authCode, err := manager.InitiateSessionOauthCodeFlow(context.Background(), test.input)

			if test.expectErrorMessage != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), test.expectErrorMessage)
				assert.Empty(t, authCode)
			} else {
				require.NoError(t, err)
				assert.NotEmpty(t, authCode)
			}
		})
	}
}
func TestManager_SetUserSessionCookies(t *testing.T) {
	tests := []struct {
		name                string
		enableSecureCookies bool
		input               *SetUserSessionCookiesInput
		expectCookieCount   int
	}{
		{
			name:                "set cookies with csrf token and secure cookies enabled",
			enableSecureCookies: true,
			input: &SetUserSessionCookiesInput{
				AccessToken:       "access-token",
				RefreshToken:      "refresh-token",
				CsrfToken:         ptr.String("csrf-token"),
				SessionExpiration: time.Now().Add(time.Hour),
			},
			expectCookieCount: 3,
		},
		{
			name:                "set cookies without csrf token",
			enableSecureCookies: false,
			input: &SetUserSessionCookiesInput{
				AccessToken:       "access-token",
				RefreshToken:      "refresh-token",
				SessionExpiration: time.Now().Add(time.Hour),
			},
			expectCookieCount: 2,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			manager := &sessionManager{
				enableSecureCookies:           test.enableSecureCookies,
				tharsisUIDomain:               "ui.example.com",
				accessTokenExpirationMinutes:  15 * time.Minute,
				refreshTokenExpirationMinutes: 60 * time.Minute,
			}

			recorder := httptest.NewRecorder()
			manager.SetUserSessionCookies(recorder, test.input)

			cookies := recorder.Result().Cookies()
			assert.Len(t, cookies, test.expectCookieCount)

			// Verify access token cookie
			var accessCookie *http.Cookie
			for _, cookie := range cookies {
				if cookie.Name == manager.GetUserSessionAccessTokenCookieName() {
					accessCookie = cookie
					break
				}
			}
			require.NotNil(t, accessCookie)
			assert.Equal(t, test.input.AccessToken, accessCookie.Value)
			assert.True(t, accessCookie.HttpOnly)
			assert.Equal(t, test.enableSecureCookies, accessCookie.Secure)
		})
	}
}

func TestManager_GenerateAccessToken(t *testing.T) {
	tests := []struct {
		name              string
		sessionRemaining  time.Duration
		expectedExpiresIn time.Duration
	}{
		{name: "full lifetime when the session outlasts it", sessionRemaining: time.Hour, expectedExpiresIn: 15 * time.Minute},
		{name: "capped at the session expiration near its end", sessionRemaining: 2 * time.Minute, expectedExpiresIn: 2 * time.Minute},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			session := &models.UserSession{
				UserID:     "11111111-2222-4333-8444-555555555555",
				Expiration: time.Now().Add(test.sessionRemaining).UTC(),
				Metadata:   models.ResourceMetadata{ID: "01234567-89ab-cdef-0123-456789abcdef"},
			}

			mockSigning := sign.NewMockJWTKeyManager(t)
			// The JWT itself must not outlive the session: authenticating an access token doesn't check it.
			mockSigning.On("GenerateToken", mock.Anything, mock.MatchedBy(func(input *sign.TokenInput) bool {
				return !input.Expiration.After(session.Expiration)
			})).Return([]byte("access-token"), nil)

			manager := &sessionManager{
				jwtKeyManager:                mockSigning,
				accessTokenExpirationMinutes: 15 * time.Minute,
			}

			token, expiration, err := manager.generateAccessToken(context.Background(), session)
			require.NoError(t, err)
			assert.Equal(t, "access-token", token)
			assert.False(t, expiration.After(session.Expiration))
			assert.Equal(t, int(test.expectedExpiresIn.Seconds()), expiresIn(expiration))
		})
	}
}

func TestManager_SetUserSessionCookies_AccessCookieCappedAtSessionExpiration(t *testing.T) {
	manager := &sessionManager{
		tharsisUIDomain:              "ui.example.com",
		accessTokenExpirationMinutes: 15 * time.Minute,
	}

	// A refresh near the end of the session: the access token lifetime runs past the session.
	sessionExpiration := time.Now().Add(5 * time.Minute).UTC().Truncate(time.Second)

	recorder := httptest.NewRecorder()
	manager.SetUserSessionCookies(recorder, &SetUserSessionCookiesInput{
		AccessToken:       "access-token",
		RefreshToken:      "refresh-token",
		SessionExpiration: sessionExpiration,
	})

	for _, cookie := range recorder.Result().Cookies() {
		if cookie.Name == manager.GetUserSessionAccessTokenCookieName() {
			// The CSRF cookie expires with the session, so the access cookie must not outlive it.
			assert.True(t, cookie.Expires.Equal(sessionExpiration), "access cookie expires %v, session %v", cookie.Expires, sessionExpiration)
			return
		}
	}
	t.Fatal("access token cookie not set")
}

func TestManager_ClearUserSessionCookies(t *testing.T) {
	tests := []struct {
		name                string
		enableSecureCookies bool
	}{
		{
			name:                "clear cookies with secure cookies enabled",
			enableSecureCookies: true,
		},
		{
			name:                "clear cookies with secure cookies disabled",
			enableSecureCookies: false,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			manager := &sessionManager{
				enableSecureCookies: test.enableSecureCookies,
				tharsisUIDomain:     "ui.example.com",
			}

			recorder := httptest.NewRecorder()
			manager.ClearUserSessionCookies(recorder)

			cookies := recorder.Result().Cookies()
			assert.Len(t, cookies, 3)

			for _, cookie := range cookies {
				assert.Equal(t, emptyCookieValue, cookie.Value)
				assert.True(t, cookie.Expires.Before(time.Now()))
			}
		})
	}
}

func TestManager_GetUserSessionAccessTokenCookieName(t *testing.T) {
	tests := []struct {
		name                string
		enableSecureCookies bool
		expectedName        string
	}{
		{
			name:                "secure cookies enabled",
			enableSecureCookies: true,
			expectedName:        cookieHostPrefix + accessTokenCookieName,
		},
		{
			name:                "secure cookies disabled",
			enableSecureCookies: false,
			expectedName:        accessTokenCookieName,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			manager := &sessionManager{
				enableSecureCookies: test.enableSecureCookies,
			}

			name := manager.GetUserSessionAccessTokenCookieName()
			assert.Equal(t, test.expectedName, name)
		})
	}
}

func TestManager_GetUserSessionRefreshTokenCookieName(t *testing.T) {
	tests := []struct {
		name                string
		enableSecureCookies bool
		expectedName        string
	}{
		{
			name:                "secure cookies enabled",
			enableSecureCookies: true,
			expectedName:        cookieHostPrefix + refreshTokenCookieName,
		},
		{
			name:                "secure cookies disabled",
			enableSecureCookies: false,
			expectedName:        refreshTokenCookieName,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			manager := &sessionManager{
				enableSecureCookies: test.enableSecureCookies,
			}

			name := manager.GetUserSessionRefreshTokenCookieName()
			assert.Equal(t, test.expectedName, name)
		})
	}
}

func TestManager_GetUserSessionCSRFTokenCookieName(t *testing.T) {
	manager := &sessionManager{}
	name := manager.GetUserSessionCSRFTokenCookieName()
	assert.Equal(t, csrfTokenCookieName, name)
}

type mockJWT struct {
	jwtID string
}

func (m *mockJWT) JwtID() string                                         { return m.jwtID }
func (m *mockJWT) Subject() string                                       { return "" }
func (m *mockJWT) Audience() []string                                    { return nil }
func (m *mockJWT) Expiration() time.Time                                 { return time.Time{} }
func (m *mockJWT) IssuedAt() time.Time                                   { return time.Time{} }
func (m *mockJWT) Issuer() string                                        { return "" }
func (m *mockJWT) NotBefore() time.Time                                  { return time.Time{} }
func (m *mockJWT) PrivateClaims() map[string]interface{}                 { return nil }
func (m *mockJWT) Get(string) (interface{}, bool)                        { return nil, false }
func (m *mockJWT) Set(string, interface{}) error                         { return nil }
func (m *mockJWT) Remove(string) error                                   { return nil }
func (m *mockJWT) Options() *jwt.TokenOptionSet                          { return nil }
func (m *mockJWT) Clone() (jwt.Token, error)                             { return nil, nil }
func (m *mockJWT) Iterate(context.Context) jwt.Iterator                  { return nil }
func (m *mockJWT) Walk(context.Context, jwt.Visitor) error               { return nil }
func (m *mockJWT) AsMap(context.Context) (map[string]interface{}, error) { return nil, nil }

// newDisabledFailedLoginLimiter allows every login and runs its credential check.
func newDisabledFailedLoginLimiter(t *testing.T) ratelimit.FailedLoginLimiter {
	limiter := ratelimit.NewMockFailedLoginLimiter(t)
	limiter.On("Do", mock.Anything, mock.Anything, mock.Anything).
		Return(func(_ context.Context, _ ratelimit.LoginKey, fn func() error) error { return fn() }).Maybe()
	return limiter
}

// sessionTestIDPToken returns an unsigned JWT from issuer. CreateSession's authenticator is mocked, so only its
// issuer is read.
func sessionTestIDPToken(t *testing.T, issuer string) string {
	token, err := jwt.NewBuilder().Issuer(issuer).Subject("subject").Build()
	require.NoError(t, err)
	signed, err := jwt.Sign(token, jwt.WithInsecureNoSignature())
	require.NoError(t, err)
	return string(signed)
}

// recordedLogin returns the details of the one user.login event recorded, checking the user acted through session.
func recordedLogin(t *testing.T, recorder *audittest.Recorder, userID, sessionID string) audit.UserLoginDetails {
	t.Helper()
	require.Equal(t, []audit.Action{audit.ActionUserLogin}, recorder.Actions())
	event := recorder.Event(audit.ActionUserLogin)
	assertSessionActor(t, event, userID, sessionID)
	var details audit.UserLoginDetails
	require.NoError(t, json.Unmarshal(event.Details, &details))
	return details
}

// assertSessionActor checks the event's actor is the user acting through session.
func assertSessionActor(t *testing.T, event *audit.Event, userID, sessionID string) {
	t.Helper()
	assert.Equal(t, audit.ActorTypeUser, event.Actor.Type)
	assert.Equal(t, userID, event.Actor.ID)
	assert.Equal(t, audit.AuthMethodUserSession, event.Actor.Auth.Method)
	assert.Equal(t, sessionID, event.Actor.Auth.TokenID)
}

// assertTimestamp checks an event timestamp is the time, to the microsecond events record.
func assertTimestamp(t *testing.T, expected time.Time, actual string) {
	t.Helper()
	parsed, err := time.Parse(time.RFC3339Nano, actual)
	require.NoError(t, err)
	assert.WithinDuration(t, expected, parsed, time.Microsecond)
}
