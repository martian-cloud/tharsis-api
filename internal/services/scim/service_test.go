package scim

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/aws/smithy-go/ptr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/apiserver/config"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth/apikey"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit/audittest"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/gid"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/maintenance"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models/types"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

const (
	// Used for ResourceMetadata.ID by several test resources.
	resourceUUID = "0e8408de-a2ff-4194-8481-d0bbb0874037"

	// Used as SCIMExternalID.
	externalID = "a1ef8922-aa06-4445-8d1e-9957e6c90ace"

	// scimTestAdminID is the admin who creates SCIM tokens.
	scimTestAdminID = "0193a1b2-0000-7000-8000-000000000401"
)

// scimTestBeginTx begins a mocked transaction on the caller's context, so the audit writer sees the caller.
func scimTestBeginTx(ctx context.Context) (context.Context, error) {
	return ctx, nil
}

// scimTestTransactions returns transactions on the caller's context, for tests that may not reach them.
func scimTestTransactions(t *testing.T) *db.MockTransactions {
	mockTransactions := db.NewMockTransactions(t)
	mockTransactions.On("BeginTx", mock.Anything).Return(scimTestBeginTx).Maybe()
	mockTransactions.On("RollbackTx", mock.Anything).Return(nil).Maybe()
	mockTransactions.On("CommitTx", mock.Anything).Return(nil).Maybe()
	return mockTransactions
}

func TestGetSCIMToken(t *testing.T) {
	existingToken := models.SCIMToken{CreatedBy: models.Actor{Subject: "test-user"}, Metadata: models.ResourceMetadata{ID: resourceUUID}}
	testCases := []struct {
		name            string
		admin           bool
		existingTokens  []models.SCIMToken
		expected        *models.SCIMToken
		expectErrorCode errors.CodeType
	}{
		{
			name:           "token record exists",
			admin:          true,
			existingTokens: []models.SCIMToken{existingToken},
			expected:       &existingToken,
		},
		{
			name:            "token record does not exist",
			admin:           true,
			expectErrorCode: errors.ENotFound,
		},
		{
			name:            "non-admin cannot view token details",
			expectErrorCode: errors.EForbidden,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			mockSCIMTokens := db.NewMockSCIMTokens(t)
			if test.admin {
				mockSCIMTokens.On("GetTokens", mock.Anything).Return(test.existingTokens, nil)
			}
			user := &models.User{Metadata: models.ResourceMetadata{ID: "user-1"}, Admin: test.admin}
			if test.admin {
				expiration := time.Now().Add(time.Hour)
				user.AdminModeExpiration = &expiration
			}
			mockUsers := db.NewMockUsers(t)
			mockUsers.On("GetUserByID", mock.Anything, user.Metadata.ID).Return(user, nil).Maybe()
			dbClient := &db.Client{SCIMTokens: mockSCIMTokens, Users: mockUsers}
			caller := auth.NewUserCaller(user, nil, dbClient, nil, nil)
			logger, _ := logger.NewForTest()
			service := NewService(logger, dbClient, nil, 0)

			actual, err := service.GetSCIMToken(auth.WithCaller(context.Background(), caller))
			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				assert.Nil(t, actual)
				return
			}
			assert.NoError(t, err)
			assert.Equal(t, test.expected, actual)
		})
	}
}

func TestCreateSCIMToken(t *testing.T) {
	existingToken := models.SCIMToken{
		TokenHash: "existing-hash",
		Metadata: models.ResourceMetadata{
			ID: resourceUUID,
		},
	}

	testCases := []struct {
		caller            *auth.UserCaller
		inputToken        *models.SCIMToken
		name              string
		expectErrorCode   errors.CodeType
		existingTokens    []models.SCIMToken
		expiresAt         *time.Time
		idpIssuerURL      string
		maxExpirationDays int
	}{
		{
			name: "positive: caller is admin; expect signed token.",
			caller: &auth.UserCaller{
				User: &models.User{
					Metadata: models.ResourceMetadata{
						ID: scimTestAdminID,
					},
					Email:               "user-1@example.com",
					Admin:               true,
					AdminModeExpiration: func() *time.Time { t := time.Now().Add(time.Hour); return &t }(),
				},
			},
			existingTokens: []models.SCIMToken{existingToken},
			idpIssuerURL:   "https://example.com/scim",
		},
		{
			name: "negative: caller is not admin; expect error EForbidden.",
			caller: &auth.UserCaller{
				User: &models.User{
					Metadata: models.ResourceMetadata{
						ID: "user-2",
					},
					Email: "user-2@example.com",
					Admin: false,
				},
			},
			existingTokens:  []models.SCIMToken{existingToken},
			expectErrorCode: errors.EForbidden,
			idpIssuerURL:    "https://example.com/scim",
		},
		{
			name: "negative: invalid IDP issuer URL",
			caller: &auth.UserCaller{
				User: &models.User{
					Metadata: models.ResourceMetadata{
						ID: resourceUUID,
					},
					Email:               "admin@example.com",
					Admin:               true,
					AdminModeExpiration: func() *time.Time { t := time.Now().Add(time.Hour); return &t }(),
				},
			},
			existingTokens:  []models.SCIMToken{},
			expectErrorCode: errors.EInvalid,
			idpIssuerURL:    "https://invalid-idp.com",
		},
		{
			name: "positive: expiry within the maximum",
			caller: &auth.UserCaller{
				User: &models.User{
					Metadata: models.ResourceMetadata{
						ID: scimTestAdminID,
					},
					Email:               "user-1@example.com",
					Admin:               true,
					AdminModeExpiration: func() *time.Time { t := time.Now().Add(time.Hour); return &t }(),
				},
			},
			existingTokens:    []models.SCIMToken{},
			idpIssuerURL:      "https://example.com/scim",
			expiresAt:         func() *time.Time { t := time.Now().Add(48 * time.Hour); return &t }(),
			maxExpirationDays: 30,
		},
		{
			name: "positive: no expiry is allowed even when a maximum is configured",
			caller: &auth.UserCaller{
				User: &models.User{
					Metadata: models.ResourceMetadata{
						ID: scimTestAdminID,
					},
					Email:               "user-1@example.com",
					Admin:               true,
					AdminModeExpiration: func() *time.Time { t := time.Now().Add(time.Hour); return &t }(),
				},
			},
			existingTokens:    []models.SCIMToken{},
			idpIssuerURL:      "https://example.com/scim",
			maxExpirationDays: 30,
		},
		{
			name: "negative: expiry in the past",
			caller: &auth.UserCaller{
				User: &models.User{
					Metadata: models.ResourceMetadata{
						ID: scimTestAdminID,
					},
					Email:               "user-1@example.com",
					Admin:               true,
					AdminModeExpiration: func() *time.Time { t := time.Now().Add(time.Hour); return &t }(),
				},
			},
			existingTokens:  []models.SCIMToken{},
			idpIssuerURL:    "https://example.com/scim",
			expiresAt:       func() *time.Time { t := time.Now().Add(-time.Hour); return &t }(),
			expectErrorCode: errors.EInvalid,
		},
		{
			name: "negative: expiry under 1 day",
			caller: &auth.UserCaller{
				User: &models.User{
					Metadata: models.ResourceMetadata{
						ID: scimTestAdminID,
					},
					Email:               "user-1@example.com",
					Admin:               true,
					AdminModeExpiration: func() *time.Time { t := time.Now().Add(time.Hour); return &t }(),
				},
			},
			existingTokens:  []models.SCIMToken{},
			idpIssuerURL:    "https://example.com/scim",
			expiresAt:       func() *time.Time { t := time.Now().Add(12 * time.Hour); return &t }(),
			expectErrorCode: errors.EInvalid,
		},
		{
			name: "negative: expiry past the maximum",
			caller: &auth.UserCaller{
				User: &models.User{
					Metadata: models.ResourceMetadata{
						ID: scimTestAdminID,
					},
					Email:               "user-1@example.com",
					Admin:               true,
					AdminModeExpiration: func() *time.Time { t := time.Now().Add(time.Hour); return &t }(),
				},
			},
			existingTokens:    []models.SCIMToken{},
			idpIssuerURL:      "https://example.com/scim",
			expiresAt:         func() *time.Time { t := time.Now().Add(31 * 24 * time.Hour); return &t }(),
			maxExpirationDays: 30,
			expectErrorCode:   errors.EInvalid,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockScimTokens := db.MockSCIMTokens{}
			mockScimTokens.Test(t)

			mockTransactions := db.MockTransactions{}
			mockTransactions.Test(t)

			mockScimTokens.On("GetTokens", mock.Anything).Return(test.existingTokens, nil)
			if len(test.existingTokens) > 0 {
				mockScimTokens.On("DeleteToken", mock.Anything, &test.existingTokens[0]).Return(nil)
			}
			// Echo the input so the assertion below checks the creator the service recorded.
			mockScimTokens.On("CreateToken", mock.Anything, mock.Anything).Return(func(_ context.Context, token *models.SCIMToken) *models.SCIMToken {
				token.Metadata.ID = "scim-token-1"
				return token
			}, nil)

			mockTransactions.On("BeginTx", mock.Anything).Return(scimTestBeginTx)
			mockTransactions.On("RollbackTx", mock.Anything).Return(nil)
			mockTransactions.On("CommitTx", mock.Anything).Return(nil)

			mockUsers := db.NewMockUsers(t)
			mockUsers.On("GetUserByID", mock.Anything, test.caller.User.Metadata.ID).Return(test.caller.User, nil).Maybe()

			dbClient := &db.Client{
				SCIMTokens:   &mockScimTokens,
				Transactions: &mockTransactions,
				Users:        mockUsers,
			}

			rec := audittest.Stub(t, dbClient)

			caller := auth.NewUserCaller(test.caller.User, nil, dbClient, nil, nil)

			logger, _ := logger.NewForTest()

			cfg := &config.Config{OauthProviders: []config.IdpConfig{{IssuerURL: "https://example.com/scim"}}}
			service := NewService(logger, dbClient, cfg.OauthProviders, test.maxExpirationDays)

			output, err := service.CreateSCIMToken(auth.WithCaller(ctx, caller), &CreateSCIMTokenInput{IDPIssuerURL: test.idpIssuerURL, ExpiresAt: test.expiresAt})
			if test.expectErrorCode != "" {
				// Negative case.
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				assert.Empty(t, rec.Actions())
			} else if err != nil {
				t.Fatal(err)
			} else {
				// Positive case.
				require.True(t, strings.HasPrefix(output.PlaintextToken, "tsc_"))
				assert.Equal(t, apikey.GetHash(output.PlaintextToken), output.SCIMToken.TokenHash)
				assert.Equal(t, test.idpIssuerURL, output.SCIMToken.IDPIssuerURL)
				assert.Equal(t, test.expiresAt, output.SCIMToken.ExpiresAt)
				assert.Equal(t, models.NewUserActor(test.caller.User.Metadata.ID).WithSubject(test.caller.User.Email), output.SCIMToken.CreatedBy)

				expectDetails := `{"token_id":"scim-token-1"}`
				if test.expiresAt != nil {
					expectDetails = `{"token_id":"scim-token-1","expires_at":"` + test.expiresAt.UTC().Format("2006-01-02T15:04:05.000000Z") + `"}`
				}
				assert.Equal(t, []audit.Action{audit.ActionSCIMTokenCreate}, rec.Actions())
				assert.JSONEq(t, expectDetails, string(rec.Event(audit.ActionSCIMTokenCreate).Details))
			}
		})
	}
}

func TestGetSCIMUser(t *testing.T) {
	issuer := "https://test-idp.example.com"

	testCases := []struct {
		name              string
		existingUser      *models.User
		expectedErrorCode errors.CodeType
	}{
		{
			name: "positive: user is managed by the caller's IDP; expect user returned.",
			existingUser: &models.User{
				Metadata:         models.ResourceMetadata{ID: resourceUUID},
				SCIMExternalID:   externalID,
				SCIMIDPIssuerURL: issuer,
			},
		},
		{
			name: "negative: user is managed by another IDP; expect error ENotFound.",
			existingUser: &models.User{
				Metadata:         models.ResourceMetadata{ID: resourceUUID},
				SCIMExternalID:   externalID,
				SCIMIDPIssuerURL: "https://other-idp.example.com",
			},
			expectedErrorCode: errors.ENotFound,
		},
		{
			name: "negative: user was not created via SCIM; expect error ENotFound.",
			existingUser: &models.User{
				Metadata: models.ResourceMetadata{ID: resourceUUID},
			},
			expectedErrorCode: errors.ENotFound,
		},
		{
			name:              "negative: user does not exist; expect error ENotFound.",
			expectedErrorCode: errors.ENotFound,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			mockUsers := db.NewMockUsers(t)
			mockUsers.On("GetUserByID", mock.Anything, resourceUUID).Return(test.existingUser, nil)

			ctx := auth.WithCaller(context.Background(), auth.NewSCIMCaller(maintenance.NewMockMonitor(t), issuer))

			logger, _ := logger.NewForTest()
			service := NewService(logger, &db.Client{Users: mockUsers}, []config.IdpConfig{}, 0)

			actual, err := service.GetSCIMUser(ctx, resourceUUID)
			if test.expectedErrorCode != "" {
				assert.Equal(t, test.expectedErrorCode, errors.ErrorCode(err))
				assert.Nil(t, actual)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, test.existingUser, actual)
		})
	}
}

func TestGetSCIMUsers(t *testing.T) {
	issuerURL := "https://test-idp.example.com"
	scimCaller := auth.NewSCIMCaller(nil, issuerURL)
	ctx := auth.WithCaller(context.Background(), scimCaller)

	expectedUser := models.User{
		Username:         "expected-user-name",
		Email:            "expected-user-email",
		SCIMExternalID:   externalID,
		SCIMIDPIssuerURL: issuerURL,
		Metadata: models.ResourceMetadata{
			ID: resourceUUID,
		},
		Admin:  false,
		Active: false,
	}

	expectedUsersList := []models.User{expectedUser}

	// The same user, but managed by another IDP's SCIM client.
	otherIDPUser := expectedUser
	otherIDPUser.SCIMIDPIssuerURL = "https://other-idp.example.com"

	userWithoutSCIMID := models.User{
		Username:       "user-no-scim",
		Email:          "user-no-scim@example.com",
		SCIMExternalID: "",
		Metadata: models.ResourceMetadata{
			ID: "no-scim-uuid",
		},
		Admin:  false,
		Active: true,
	}

	testCases := []struct {
		name          string
		input         *GetSCIMUsersInput
		expectedError string
		expectedUsers []models.User
		mockUser      *models.User
	}{
		{
			name: "positive: SCIMExternalID is valid; expect a slice of users.",
			input: &GetSCIMUsersInput{
				SCIMExternalID: ptr.String(externalID),
			},
			expectedUsers: expectedUsersList,
			// expect nil errors
		},
		{
			// The external ID only exists for another IDP; the lookup is scoped to the caller's IDP.
			name: "negative: SCIMExternalID of a user managed by another IDP; expect empty slice",
			input: &GetSCIMUsersInput{
				SCIMExternalID: ptr.String(externalID),
			},
			expectedUsers: []models.User{}, // not nil
		},
		{
			name:          "positive: input is empty; expect a slice of all users.",
			input:         &GetSCIMUsersInput{},
			expectedUsers: expectedUsersList,
		},
		{
			name: "negative: input has an invalid scimExternalID; expect a empty slice of users.",
			input: &GetSCIMUsersInput{
				SCIMExternalID: ptr.String("invalid-id"),
			},
			expectedUsers: []models.User{},
		},
		{
			name: "positive: username with matching issuer URL",
			input: &GetSCIMUsersInput{
				Username: ptr.String("expected-user-name"),
			},
			mockUser:      &expectedUser,
			expectedUsers: []models.User{expectedUser},
		},
		{
			name: "negative: username not found; expect empty slice",
			input: &GetSCIMUsersInput{
				Username: ptr.String("invalid-username"),
			},
			mockUser:      nil,
			expectedUsers: []models.User{}, // not nil
		},
		{
			name: "negative: user has no SCIM external ID; expect empty slice",
			input: &GetSCIMUsersInput{
				Username: ptr.String("user-no-scim"),
			},
			mockUser:      &userWithoutSCIMID,
			expectedUsers: []models.User{}, // not nil
		},
		{
			name: "negative: user managed by another IDP; expect empty slice",
			input: &GetSCIMUsersInput{
				Username: ptr.String("expected-user-name"),
			},
			mockUser:      &otherIDPUser,
			expectedUsers: []models.User{}, // not nil
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			mockUsers := db.MockUsers{}
			mockUsers.Test(t)

			// The list is scoped to the caller's IDP.
			getUsersInput := &db.GetUsersInput{
				Filter: &db.UserFilter{
					SCIMIDPIssuerURL: &issuerURL,
				}}

			if test.input.SCIMExternalID != nil && *test.input.SCIMExternalID != "" {
				externalIDUser := test.mockUser
				if externalIDUser == nil && len(test.expectedUsers) > 0 {
					externalIDUser = &expectedUser
				}
				mockUsers.On("GetUserBySCIMExternalID", mock.Anything, issuerURL, *test.input.SCIMExternalID).Return(externalIDUser, nil)
			} else if test.input.Username != nil && *test.input.Username != "" {
				mockUsers.On("GetUserByTRN", mock.Anything, trn.TypeUser.Build(*test.input.Username)).Return(test.mockUser, nil)
			} else {
				mockUsers.On("GetUsers", mock.Anything, getUsersInput).Return(&db.UsersResult{Users: expectedUsersList}, nil)
			}

			dbClient := &db.Client{
				Users: &mockUsers,
			}

			logger, _ := logger.NewForTest()
			service := NewService(logger, dbClient, []config.IdpConfig{}, 0)

			users, err := service.GetSCIMUsers(ctx, test.input)
			if test.expectedError != "" {
				// Negative invalid filter.
				assert.Equal(t, test.expectedError, errors.ErrorMessage(err))
			} else if err != nil {
				t.Fatal(err)
			} else {
				assert.Equal(t, test.expectedUsers, users)
			}
		})
	}
}

func TestCreateSCIMUser(t *testing.T) {
	issuer := "https://example.com/scim"

	sampleUser := &models.User{
		Username:         "input-user",
		Email:            "input-user@example.com",
		SCIMExternalID:   externalID,
		SCIMIDPIssuerURL: issuer,
		Admin:            false,
		Active:           true,
	}

	input := &CreateSCIMUserInput{
		Email:          "input-user@example.com",
		SCIMExternalID: externalID,
		Active:         true,
	}

	// storedUser is sampleUser as the database returns it, with its ID.
	storedUser := *sampleUser
	storedUser.Metadata.ID = resourceUUID

	testCases := []struct {
		input                  *CreateSCIMUserInput
		existingEmailUser      *models.User
		existingExternalIDUser *models.User
		returnedSCIMUser       *models.User
		name                   string
		userLinked             bool
		expectLink             bool
		expectedErrorCode      errors.CodeType
		expectAction           audit.Action
		expectDetails          string
	}{
		{
			name:  "positive: user signed in through this IDP exists without a scimExternalID; expect adopted user without a new login link.",
			input: input,
			existingEmailUser: &models.User{
				Metadata: models.ResourceMetadata{ID: resourceUUID},
				Username: "input-user",
				Email:    "input-user@example.com",
				Admin:    false,
				Active:   true,
			},
			userLinked:       true,
			returnedSCIMUser: &storedUser,
			expectAction:     audit.ActionUserUpdate,
			expectDetails:    `{"changed_fields":["scim_external_id","scim_idp_issuer_url"],"active":true}`,
		},
		{
			name:  "negative: user exists but has not signed in through this IDP; expect EConflict.",
			input: input,
			existingEmailUser: &models.User{
				Metadata: models.ResourceMetadata{ID: resourceUUID},
				Username: "input-user",
				Email:    "input-user@example.com",
				Active:   true,
			},
			expectedErrorCode: errors.EConflict,
		},
		{
			name:  "negative: user is already managed by SCIM under a different external id; expect EConflict.",
			input: input,
			existingEmailUser: &models.User{
				Metadata:       models.ResourceMetadata{ID: resourceUUID},
				Username:       "input-user",
				Email:          "input-user@example.com",
				SCIMExternalID: "other-external-id",
				Active:         true,
			},
			userLinked:        true,
			expectedErrorCode: errors.EConflict,
		},
		{
			name:  "positive: user exists with external ID but no SCIMExternalID; expect updated user.",
			input: input,
			existingExternalIDUser: &models.User{
				Metadata: models.ResourceMetadata{ID: resourceUUID},
				Username: "input-user",
				Email:    "input-user@example.com",
				Admin:    false,
				Active:   true,
			},
			userLinked:       true,
			returnedSCIMUser: &storedUser,
			expectAction:     audit.ActionUserUpdate,
			expectDetails:    `{"changed_fields":["scim_external_id","scim_idp_issuer_url"],"active":true}`,
		},
		{
			name:  "negative: user linked by external ID is managed by another IDP's SCIM client; expect EConflict.",
			input: input,
			existingExternalIDUser: &models.User{
				Metadata:         models.ResourceMetadata{ID: resourceUUID},
				Username:         "input-user",
				Email:            "input-user@example.com",
				SCIMExternalID:   "other-external-id",
				SCIMIDPIssuerURL: "https://other-idp.example.com",
				Active:           true,
			},
			userLinked:        true,
			expectedErrorCode: errors.EConflict,
		},
		{
			name:  "negative: user linked by external ID is managed by this IDP under another external id; expect EConflict.",
			input: input,
			existingExternalIDUser: &models.User{
				Metadata:         models.ResourceMetadata{ID: resourceUUID},
				Username:         "input-user",
				Email:            "input-user@example.com",
				SCIMExternalID:   "other-external-id",
				SCIMIDPIssuerURL: issuer,
				Active:           true,
			},
			userLinked:        true,
			expectedErrorCode: errors.EConflict,
		},
		{
			name: "negative: empty external id; expect EInvalid.",
			input: &CreateSCIMUserInput{
				Email:  "input-user@example.com",
				Active: true,
			},
			expectedErrorCode: errors.EInvalid,
		},
		{
			name: "negative: external id too long; expect EInvalid.",
			input: &CreateSCIMUserInput{
				Email:          "input-user@example.com",
				SCIMExternalID: strings.Repeat("a", maxSCIMExternalIDLength+1),
				Active:         true,
			},
			expectedErrorCode: errors.EInvalid,
		},
		{
			name:             "positive: user does not already exist in the system; expect user to be created and linked.",
			input:            input,
			returnedSCIMUser: &storedUser,
			expectLink:       true,
			expectAction:     audit.ActionUserCreate,
			expectDetails:    `{"source":"scim","admin":false}`,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockUsers := db.MockUsers{}
			mockUsers.Test(t)

			mockTransactions := db.MockTransactions{}
			mockTransactions.Test(t)

			mockMaintenanceMonitor := maintenance.NewMockMonitor(t)
			mockMaintenanceMonitor.On("InMaintenanceMode", mock.Anything).Return(false, nil)

			mockUsers.On("GetUserBySCIMExternalID", mock.Anything, issuer, externalID).Return(nil, nil).Maybe()
			mockUsers.On("GetUserByExternalID", mock.Anything, issuer, externalID).Return(test.existingExternalIDUser, nil).Maybe()
			mockUsers.On("GetUserByEmail", mock.Anything, test.input.Email).Return(test.existingEmailUser, nil).Maybe()
			mockUsers.On("HasExternalIdentity", mock.Anything, resourceUUID, &issuer).Return(test.userLinked, nil).Maybe()
			mockUsers.On("UpdateUser", mock.Anything, mock.Anything).Return(test.returnedSCIMUser, nil).Maybe()
			mockUsers.On("CreateUser", mock.Anything, sampleUser).Return(test.returnedSCIMUser, nil).Maybe()
			mockUsers.On("LinkUserWithExternalID", mock.Anything, issuer, externalID, mock.AnythingOfType("string")).Return(nil).Maybe()

			mockTransactions.On("BeginTx", mock.Anything).Return(scimTestBeginTx).Maybe()
			mockTransactions.On("RollbackTx", mock.Anything).Return(nil).Maybe()
			mockTransactions.On("CommitTx", mock.Anything).Return(nil).Maybe()

			dbClient := &db.Client{
				Users:        &mockUsers,
				Transactions: &mockTransactions,
			}
			rec := audittest.Stub(t, dbClient)

			scimCaller := auth.NewSCIMCaller(mockMaintenanceMonitor, issuer)

			logger, _ := logger.NewForTest()
			service := NewService(logger, dbClient, []config.IdpConfig{}, 0)

			user, err := service.CreateSCIMUser(auth.WithCaller(ctx, scimCaller), test.input)

			if test.expectLink {
				mockUsers.AssertCalled(t, "LinkUserWithExternalID", mock.Anything, issuer, externalID, mock.AnythingOfType("string"))
			} else {
				mockUsers.AssertNotCalled(t, "LinkUserWithExternalID", mock.Anything, mock.Anything, mock.Anything, mock.Anything)
			}

			if test.expectedErrorCode != "" {
				assert.Equal(t, test.expectedErrorCode, errors.ErrorCode(err))
				mockUsers.AssertNotCalled(t, "UpdateUser", mock.Anything, mock.Anything)
				assert.Empty(t, rec.Actions())
				return
			}

			require.Nil(t, err)
			assert.Equal(t, test.returnedSCIMUser, user)

			// The SCIM caller is the actor, and writes no activity event.
			assert.Equal(t, []audit.Action{test.expectAction}, rec.Actions())
			event := rec.Event(test.expectAction)
			assert.Equal(t, audit.ActorTypeSCIM, event.Actor.Type)
			assert.Equal(t, []audit.Target{{Type: trn.TypeUser, ID: resourceUUID}}, event.Targets)
			assert.JSONEq(t, test.expectDetails, string(event.Details))
			assert.Empty(t, rec.ActivityEvents())

			// Whichever path the user took (linked, adopted or created), it is now managed by this IDP.
			if test.existingEmailUser != nil || test.existingExternalIDUser != nil {
				mockUsers.AssertCalled(t, "UpdateUser", mock.Anything, mock.MatchedBy(func(u *models.User) bool {
					return u.SCIMIDPIssuerURL == issuer && u.SCIMExternalID == externalID
				}))
			}
		})
	}
}

func TestUpdateSCIMUser(t *testing.T) {
	// sampleUser is the model for several user inputs.
	sampleUser := &models.User{
		Metadata: models.ResourceMetadata{
			ID: resourceUUID,
		},
		Username:       "input-user",
		SCIMExternalID: externalID,
	}

	testCases := []struct {
		input               *UpdateResourceInput
		existingUser        *models.User // User already in the system.
		expectedSCIMUser    *models.User // Updates user.
		name                string
		notLinked           bool // User is managed by another IDP's SCIM client.
		expectedErrorCode   errors.CodeType
		expectChangedFields string
	}{
		{
			// Only the SCIM external ID changes; the login identity stays linked (asserted below).
			name: "positive: 'replace' operation changing the externalId; expect it to be updated.",
			input: &UpdateResourceInput{
				ID: resourceUUID,
				Operations: []Operation{
					{
						OP:    replaceOPType, // This must be lowercase for tests (handled in controller, otherwise).
						Path:  "externalId",  // This, however, is case-sensitive.
						Value: "new-external-id",
					},
				},
			},
			existingUser: sampleUser,
			expectedSCIMUser: &models.User{
				Metadata:       models.ResourceMetadata{ID: resourceUUID},
				Username:       "input-user",
				SCIMExternalID: "new-external-id",
			},
			expectChangedFields: `["scim_external_id"]`,
		},
		{
			name: "positive: 'replace' operation with the current externalId; expect no change.",
			input: &UpdateResourceInput{
				ID: resourceUUID,
				Operations: []Operation{
					{
						OP:    replaceOPType,
						Path:  "externalId",
						Value: externalID,
					},
				},
			},
			existingUser:        sampleUser,
			expectedSCIMUser:    sampleUser,
			expectChangedFields: `[]`,
		},
		{
			name: "positive: valid 'replace' operation on email; expect email and username to be updated.",
			input: &UpdateResourceInput{
				ID: resourceUUID,
				Operations: []Operation{
					{
						OP:    replaceOPType,
						Path:  "emails[type eq \"work\"].value",
						Value: "new.user@example.com",
					},
				},
			},
			existingUser: &models.User{
				Metadata: models.ResourceMetadata{
					ID: resourceUUID,
				},
				Username:       "input-user",
				Email:          "input-user@example.com",
				SCIMExternalID: externalID,
			},
			expectedSCIMUser: &models.User{
				Metadata: models.ResourceMetadata{
					ID: resourceUUID,
				},
				Username:       "input-user", // Username should NOT change
				Email:          "new.user@example.com",
				SCIMExternalID: externalID,
			},
			expectChangedFields: `["email"]`,
		},
		{
			name: "negative: user not managed by SCIM; expect error ENotFound",
			input: &UpdateResourceInput{
				ID:         resourceUUID,
				Operations: []Operation{},
			},
			existingUser: &models.User{
				Metadata: models.ResourceMetadata{
					ID: resourceUUID,
				},
				Username: "input-user",
			},
			expectedErrorCode: errors.ENotFound,
		},
		{
			name: "negative: SCIM user not linked to the caller's IDP; expect error ENotFound",
			input: &UpdateResourceInput{
				ID:         resourceUUID,
				Operations: []Operation{},
			},
			existingUser:      sampleUser,
			notLinked:         true,
			expectedErrorCode: errors.ENotFound,
		},
		{
			name: "negative: 'replace' operation with an empty externalId; expect error EInvalid.",
			input: &UpdateResourceInput{
				ID: resourceUUID,
				Operations: []Operation{
					{
						OP:    replaceOPType,
						Path:  "externalId",
						Value: "",
					},
				},
			},
			existingUser:      sampleUser,
			expectedErrorCode: errors.EInvalid,
		},
		{
			name: "negative: invalid Metadata ID; expect error ENotFound",
			input: &UpdateResourceInput{
				ID:         "bogus-id",
				Operations: []Operation{}, // Operation won't matter for this.
			},
			expectedErrorCode: errors.ENotFound,
		},
		{
			name: "negative: invalid operation OP; expect error EInvalid.",
			input: &UpdateResourceInput{
				ID: resourceUUID,
				Operations: []Operation{
					{
						OP: "invalid-op",
						// Rest of the fields should not matter.
					},
				},
			},
			existingUser:      sampleUser,
			expectedErrorCode: errors.EInvalid,
		},
		{
			name: "negative: invalid operation path; expect error EInvalid.",
			input: &UpdateResourceInput{
				ID: resourceUUID,
				Operations: []Operation{
					{
						OP:   replaceOPType,
						Path: "invalid-path",
						// Value does not matter here.
					},
				},
			},
			existingUser:      sampleUser,
			expectedErrorCode: errors.EInvalid,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockUsers := db.MockUsers{}
			mockUsers.Test(t)

			mockTransactions := db.MockTransactions{}
			mockTransactions.Test(t)

			mockMaintenanceMonitor := maintenance.NewMockMonitor(t)
			mockMaintenanceMonitor.On("InMaintenanceMode", mock.Anything).Return(false, nil)

			issuer := "https://example.com/scim"

			// SCIM users are managed by the caller's IDP, or by another one when notLinked; a user without a
			// SCIM external ID has no issuer. Copies, since the cases share user models.
			existingUser, expectedSCIMUser := test.existingUser, test.expectedSCIMUser
			if existingUser != nil && existingUser.SCIMExternalID != "" {
				u := *existingUser
				u.SCIMIDPIssuerURL = issuer
				if test.notLinked {
					u.SCIMIDPIssuerURL = "https://other-idp.example.com"
				}
				existingUser = &u
			}
			if expectedSCIMUser != nil {
				u := *expectedSCIMUser
				u.SCIMIDPIssuerURL = issuer
				expectedSCIMUser = &u
			}

			// This function just updates the user in the db layer.
			// Actual fields are updated via a private func.
			mockUsers.On("UpdateUser", mock.Anything, expectedSCIMUser).Return(expectedSCIMUser, nil).Maybe()
			mockUsers.On("GetUserByID", mock.Anything, test.input.ID).Return(existingUser, nil).Maybe()

			mockTransactions.On("BeginTx", mock.Anything).Return(scimTestBeginTx).Maybe()
			mockTransactions.On("RollbackTx", mock.Anything).Return(nil).Maybe()
			mockTransactions.On("CommitTx", mock.Anything).Return(nil).Maybe()

			dbClient := &db.Client{
				Users:        &mockUsers,
				Transactions: &mockTransactions,
			}
			rec := audittest.Stub(t, dbClient)

			scimCaller := auth.NewSCIMCaller(mockMaintenanceMonitor, issuer)

			logger, _ := logger.NewForTest()
			service := NewService(logger, dbClient, []config.IdpConfig{}, 0)

			user, err := service.UpdateSCIMUser(auth.WithCaller(ctx, scimCaller), test.input)

			// Login identities must never change through a SCIM update.
			mockUsers.AssertNotCalled(t, "LinkUserWithExternalID", mock.Anything, mock.Anything, mock.Anything, mock.Anything)

			if test.expectedErrorCode != "" {
				// Negative cases.
				assert.Equal(t, test.expectedErrorCode, errors.ErrorCode(err))
				assert.Empty(t, rec.Actions())
			} else if err != nil {
				t.Fatal(err)
			} else {
				// Positive case.
				assert.Equal(t, expectedSCIMUser, user)
				assert.Equal(t, []audit.Action{audit.ActionUserUpdate}, rec.Actions())
				assert.JSONEq(t, `{"active":false,"changed_fields":`+test.expectChangedFields+`}`, string(rec.Event(audit.ActionUserUpdate).Details))
			}
		})
	}
}

func TestDeleteSCIMUser(t *testing.T) {
	issuer := "https://test-idp.example.com"

	testCases := []struct {
		name              string
		existingUser      *models.User
		expectedErrorCode errors.CodeType
	}{
		{
			name: "positive: user is managed by the caller's IDP; expect no error.",
			existingUser: &models.User{
				Metadata:         models.ResourceMetadata{ID: resourceUUID},
				SCIMExternalID:   externalID,
				SCIMIDPIssuerURL: issuer,
			},
		},
		{
			name: "negative: user is managed by another IDP; expect error ENotFound.",
			existingUser: &models.User{
				Metadata:         models.ResourceMetadata{ID: resourceUUID},
				SCIMExternalID:   externalID,
				SCIMIDPIssuerURL: "https://other-idp.example.com",
			},
			expectedErrorCode: errors.ENotFound,
		},
		{
			name: "negative: user being deleted was not created via SCIM; expect error ENotFound.",
			existingUser: &models.User{
				Metadata: models.ResourceMetadata{ID: resourceUUID},
			},
			expectedErrorCode: errors.ENotFound,
		},
		{
			name:              "negative: user does not exist; expect error ENotFound.",
			expectedErrorCode: errors.ENotFound,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			mockUsers := db.NewMockUsers(t)

			mockMaintenanceMonitor := maintenance.NewMockMonitor(t)
			mockMaintenanceMonitor.On("InMaintenanceMode", mock.Anything).Return(false, nil)

			ctx := auth.WithCaller(context.Background(), auth.NewSCIMCaller(mockMaintenanceMonitor, issuer))

			mockUsers.On("GetUserByID", mock.Anything, resourceUUID).Return(test.existingUser, nil)
			if test.expectedErrorCode == "" {
				mockUsers.On("DeleteUser", mock.Anything, test.existingUser).Return(nil)
			}

			dbClient := &db.Client{Users: mockUsers, Transactions: scimTestTransactions(t)}
			rec := audittest.Stub(t, dbClient)

			logger, _ := logger.NewForTest()
			service := NewService(logger, dbClient, []config.IdpConfig{}, 0)

			err := service.DeleteSCIMUser(ctx, &DeleteSCIMResourceInput{ID: resourceUUID})
			if test.expectedErrorCode != "" {
				assert.Equal(t, test.expectedErrorCode, errors.ErrorCode(err))
				assert.Empty(t, rec.Actions())
				return
			}
			assert.Nil(t, err)
			assert.Equal(t, []audit.Action{audit.ActionUserDelete}, rec.Actions())
		})
	}
}

func TestGetSCIMGroup(t *testing.T) {
	issuer := "https://test-idp.example.com"

	testCases := []struct {
		name              string
		existingGroup     *models.Team
		expectedErrorCode errors.CodeType
	}{
		{
			name: "positive: team is managed by the caller's IDP; expect team returned.",
			existingGroup: &models.Team{
				Metadata:         models.ResourceMetadata{ID: resourceUUID},
				SCIMExternalID:   externalID,
				SCIMIDPIssuerURL: issuer,
			},
		},
		{
			name: "negative: team is managed by another IDP; expect error ENotFound.",
			existingGroup: &models.Team{
				Metadata:         models.ResourceMetadata{ID: resourceUUID},
				SCIMExternalID:   externalID,
				SCIMIDPIssuerURL: "https://other-idp.example.com",
			},
			expectedErrorCode: errors.ENotFound,
		},
		{
			name: "negative: team was not created via SCIM; expect error ENotFound.",
			existingGroup: &models.Team{
				Metadata: models.ResourceMetadata{ID: resourceUUID},
			},
			expectedErrorCode: errors.ENotFound,
		},
		{
			name:              "negative: team does not exist; expect error ENotFound.",
			expectedErrorCode: errors.ENotFound,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			mockTeams := db.NewMockTeams(t)
			mockTeams.On("GetTeamByID", mock.Anything, resourceUUID).Return(test.existingGroup, nil)

			ctx := auth.WithCaller(context.Background(), auth.NewSCIMCaller(maintenance.NewMockMonitor(t), issuer))

			logger, _ := logger.NewForTest()
			service := NewService(logger, &db.Client{Teams: mockTeams}, []config.IdpConfig{}, 0)

			actual, err := service.GetSCIMGroup(ctx, resourceUUID)
			if test.expectedErrorCode != "" {
				assert.Equal(t, test.expectedErrorCode, errors.ErrorCode(err))
				assert.Nil(t, actual)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, test.existingGroup, actual)
		})
	}
}

func TestGetSCIMGroups(t *testing.T) {
	issuerURL := "https://test-idp.example.com"
	ctx := auth.WithCaller(context.Background(), auth.NewSCIMCaller(nil, issuerURL))

	expectedSCIMGroup := models.Team{
		Name:             "expected-scim-group",
		SCIMExternalID:   externalID,
		SCIMIDPIssuerURL: issuerURL,
		Metadata: models.ResourceMetadata{
			ID: resourceUUID,
		},
	}
	expectedSCIMGroupsList := []models.Team{expectedSCIMGroup}

	testCases := []struct {
		name               string
		input              *GetSCIMGroupsInput
		expectedError      string
		expectedSCIMGroups []models.Team
	}{
		{
			// The external ID only exists for another IDP; the lookup is scoped to the caller's IDP.
			name: "negative: SCIMExternalID of another IDP's team; expect no groups.",
			input: &GetSCIMGroupsInput{
				SCIMExternalID: getFilter("externalId", expectedSCIMGroup.SCIMExternalID),
			},
		},
		{
			name: "positive: SCIMExternalID is valid; expect a slice of SCIM groups (teams).",
			input: &GetSCIMGroupsInput{
				SCIMExternalID: getFilter("externalId", expectedSCIMGroup.SCIMExternalID),
			},
			expectedSCIMGroups: expectedSCIMGroupsList,
			// expect nil errors
		},
		{
			name:               "positive: SCIMExternalID is empty; expect a slice of all SCIM groups (teams).",
			input:              &GetSCIMGroupsInput{},
			expectedSCIMGroups: expectedSCIMGroupsList,
		},
		{
			name: "negative: input has an invalid scimExternalID; expect a nil slice of users.",
			input: &GetSCIMGroupsInput{
				SCIMExternalID: "invalid-id",
			},
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			mockTeams := db.MockTeams{}
			mockTeams.Test(t)

			// The list is scoped to the caller's IDP.
			getTeamsInput := &db.GetTeamsInput{
				Filter: &db.TeamFilter{
					SCIMIDPIssuerURL: &issuerURL,
				},
			}

			var returnedSCIMGroup *models.Team
			if len(test.expectedSCIMGroups) > 0 {
				returnedSCIMGroup = &expectedSCIMGroup
			}

			mockTeams.On("GetTeamBySCIMExternalID", mock.Anything, issuerURL, test.input.SCIMExternalID).Return(returnedSCIMGroup, nil).Maybe()
			mockTeams.On("GetTeams", mock.Anything, getTeamsInput).Return(&db.TeamsResult{Teams: expectedSCIMGroupsList}, nil).Maybe()

			dbClient := &db.Client{
				Teams: &mockTeams,
			}

			logger, _ := logger.NewForTest()
			service := NewService(logger, dbClient, []config.IdpConfig{}, 0)

			groups, err := service.GetSCIMGroups(ctx, test.input)
			if test.expectedError != "" {
				// Negative invalid filter.
				assert.Equal(t, test.expectedError, errors.ErrorMessage(err))
			} else if err != nil {
				t.Fatal(err)
			} else {
				assert.Equal(t, test.expectedSCIMGroups, groups)
			}
		})
	}
}

func TestCreateSCIMGroup(t *testing.T) {
	issuerURL := "https://test-idp.example.com"
	sampleSCIMGroup := &models.Team{
		Name:             "input-team",
		SCIMExternalID:   externalID,
		SCIMIDPIssuerURL: issuerURL,
	}

	// storedSCIMGroup is sampleSCIMGroup as the database returns it, with its ID.
	storedSCIMGroup := *sampleSCIMGroup
	storedSCIMGroup.Metadata.ID = resourceUUID

	testCases := []struct {
		input             *CreateSCIMGroupInput
		existingSCIMGroup *models.Team
		returnedSCIMGroup *models.Team
		name              string
		expectedErrorCode errors.CodeType
		expectAction      audit.Action
		expectDetails     string
	}{
		{
			name: "negative: empty external id; expect EInvalid.",
			input: &CreateSCIMGroupInput{
				Name: sampleSCIMGroup.Name,
			},
			expectedErrorCode: errors.EInvalid,
		},
		{
			name: "negative: external id too long; expect EInvalid.",
			input: &CreateSCIMGroupInput{
				Name:           sampleSCIMGroup.Name,
				SCIMExternalID: strings.Repeat("a", maxSCIMExternalIDLength+1),
			},
			expectedErrorCode: errors.EInvalid,
		},
		{
			name: "negative: manually managed team with the same name exists; expect EConflict.",
			input: &CreateSCIMGroupInput{
				Name:           sampleSCIMGroup.Name,
				SCIMExternalID: sampleSCIMGroup.SCIMExternalID,
			},
			existingSCIMGroup: &models.Team{
				Name: sampleSCIMGroup.Name,
			},
			expectedErrorCode: errors.EConflict,
		},
		{
			name: "positive: SCIM-managed team with the same name exists; expect updated SCIM group.",
			input: &CreateSCIMGroupInput{
				Name:           sampleSCIMGroup.Name,
				SCIMExternalID: sampleSCIMGroup.SCIMExternalID,
			},
			existingSCIMGroup: &models.Team{
				Metadata:         models.ResourceMetadata{ID: resourceUUID},
				Name:             sampleSCIMGroup.Name,
				SCIMExternalID:   "previous-external-id",
				SCIMIDPIssuerURL: issuerURL,
			},
			returnedSCIMGroup: &storedSCIMGroup,
			expectAction:      audit.ActionTeamUpdate,
			expectDetails:     `{"changed_fields":["scim_external_id"]}`,
		},
		{
			name: "negative: another IDP's team with the same name exists; expect EConflict.",
			input: &CreateSCIMGroupInput{
				Name:           sampleSCIMGroup.Name,
				SCIMExternalID: sampleSCIMGroup.SCIMExternalID,
			},
			existingSCIMGroup: &models.Team{
				Name:             sampleSCIMGroup.Name,
				SCIMExternalID:   "previous-external-id",
				SCIMIDPIssuerURL: "https://other-idp.example.com",
			},
			expectedErrorCode: errors.EConflict,
		},
		{
			// Existing SCIM teams have no issuer until they're backfilled, so none is adopted.
			name: "negative: SCIM team with no IDP recorded exists; expect EConflict.",
			input: &CreateSCIMGroupInput{
				Name:           sampleSCIMGroup.Name,
				SCIMExternalID: sampleSCIMGroup.SCIMExternalID,
			},
			existingSCIMGroup: &models.Team{
				Name:           sampleSCIMGroup.Name,
				SCIMExternalID: "previous-external-id",
			},
			expectedErrorCode: errors.EConflict,
		},
		{
			name: "positive: SCIM group does not already exist in the system; expect SCIM group to be created.",
			input: &CreateSCIMGroupInput{
				Name:           sampleSCIMGroup.Name,
				SCIMExternalID: sampleSCIMGroup.SCIMExternalID,
			},
			returnedSCIMGroup: &storedSCIMGroup,
			expectAction:      audit.ActionTeamCreate,
			expectDetails:     `{}`,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockTeams := db.MockTeams{}
			mockTeams.Test(t)

			maintenanceMonitor := maintenance.NewMockMonitor(t)
			maintenanceMonitor.On("InMaintenanceMode", mock.Anything).Return(false, nil)
			scimCaller := auth.NewSCIMCaller(maintenanceMonitor, issuerURL)

			mockTeams.On("GetTeamByTRN", mock.Anything, trn.TypeTeam.Build(test.input.Name)).Return(test.existingSCIMGroup, nil).Maybe()
			mockTeams.On("UpdateTeam", mock.Anything, test.existingSCIMGroup).Return(test.returnedSCIMGroup, nil).Maybe()
			mockTeams.On("CreateTeam", mock.Anything, sampleSCIMGroup).Return(test.returnedSCIMGroup, nil).Maybe()

			dbClient := &db.Client{
				Teams:        &mockTeams,
				Transactions: scimTestTransactions(t),
			}
			rec := audittest.Stub(t, dbClient)

			logger, _ := logger.NewForTest()
			service := NewService(logger, dbClient, []config.IdpConfig{}, 0)

			group, err := service.CreateSCIMGroup(auth.WithCaller(ctx, scimCaller), test.input)
			if test.expectedErrorCode != "" {
				assert.Equal(t, test.expectedErrorCode, errors.ErrorCode(err))
				mockTeams.AssertNotCalled(t, "UpdateTeam", mock.Anything, mock.Anything)
				assert.Empty(t, rec.Actions())
				return
			}

			require.Nil(t, err)
			assert.Equal(t, test.returnedSCIMGroup, group)

			// The SCIM caller is the actor, and writes no activity event.
			assert.Equal(t, []audit.Action{test.expectAction}, rec.Actions())
			event := rec.Event(test.expectAction)
			assert.Equal(t, audit.ActorTypeSCIM, event.Actor.Type)
			assert.JSONEq(t, test.expectDetails, string(event.Details))
			assert.Empty(t, rec.ActivityEvents())
		})
	}
}

func TestUpdateSCIMGroup(t *testing.T) {
	scimGroupID := "663a2ffa-5e95-41fa-9119-c7bcad3d775e"
	issuerURL := "https://test-idp.example.com"

	// sampleSCIMGroup is the model for several user inputs.
	sampleSCIMGroup := &models.Team{
		Metadata: models.ResourceMetadata{
			ID: scimGroupID,
		},
		Name:             "input-team",
		SCIMExternalID:   externalID,
		SCIMIDPIssuerURL: issuerURL,
	}

	// sampleUser is used when adding or removing SCIM group (team) member.
	sampleUser := &models.User{
		Username: "sample-users-name",
		Metadata: models.ResourceMetadata{
			ID: resourceUUID,
		},
		SCIMExternalID:   "user-external-id",
		SCIMIDPIssuerURL: issuerURL,
	}

	// unmanagedUser is not managed by the group's IDP.
	unmanagedUser := &models.User{
		Username: "sample-users-name",
		Metadata: models.ResourceMetadata{
			ID: resourceUUID,
		},
	}

	// sampleSCIMGroupMember is used for adding, removing team members.
	sampleSCIMGroupMember := &models.TeamMember{
		UserID: resourceUUID,
		TeamID: scimGroupID,
	}

	testCases := []struct {
		inputID                 string
		existingSCIMGroup       *models.Team       // SCIM Group (team) already in system.
		existingSCIMGroupMember *models.TeamMember // SCIM Group (team) member already in system.
		memberUser              *models.User       // User the member operation refers to; sampleUser if nil.
		expectedSCIMGroup       *models.Team       // Updated SCIM Group (team).
		name                    string
		expectedErrorCode       errors.CodeType
		operations              []Operation
		expectActions           []audit.Action
	}{
		{
			name:              "positive: valid 'replace' operation; expect SCIM group name to be updated.",
			inputID:           scimGroupID,
			existingSCIMGroup: sampleSCIMGroup,
			operations: []Operation{
				{
					OP:    replaceOPType,
					Path:  "displayName", // This, however, is case-sensitive.
					Value: "new-display-name",
				},
			},
			expectedSCIMGroup: &models.Team{
				Name: "new-display-name",
				Metadata: models.ResourceMetadata{
					ID: scimGroupID,
				},
				SCIMExternalID:   externalID,
				SCIMIDPIssuerURL: issuerURL,
			},
			expectActions: []audit.Action{audit.ActionTeamUpdate},
			// We expect no error from this.
		},
		{
			name:              "positive: valid 'add' operation for a new member; expect SCIM group member to be added.",
			inputID:           scimGroupID,
			existingSCIMGroup: sampleSCIMGroup,
			operations: []Operation{
				{
					OP:   addOPType,
					Path: "members",
					Value: []interface{}{
						map[string]interface{}{
							"value": gid.ToGlobalID(types.UserModelType, resourceUUID),
						},
					},
				},
			},
			expectedSCIMGroup: sampleSCIMGroup,
			expectActions:     []audit.Action{audit.ActionTeamMemberAdd},
		},
		{
			name:                    "positive: valid 'add' operation; expect SCIM group member to be added to SCIM group.",
			inputID:                 scimGroupID,
			existingSCIMGroup:       sampleSCIMGroup,
			existingSCIMGroupMember: sampleSCIMGroupMember,
			operations: []Operation{
				{
					OP:   addOPType,
					Path: "members",
					Value: []interface{}{
						map[string]interface{}{
							"value": gid.ToGlobalID(types.UserModelType, resourceUUID),
						},
					},
				},
			},
			expectedSCIMGroup: sampleSCIMGroup, // Team model does not update for modifying team members.
		},
		{
			name:              "negative: 'add' operation for a user not managed by the group's IDP; expect ENotFound.",
			inputID:           scimGroupID,
			existingSCIMGroup: sampleSCIMGroup,
			memberUser:        unmanagedUser,
			operations: []Operation{
				{
					OP:   addOPType,
					Path: "members",
					Value: []interface{}{
						map[string]interface{}{
							"value": gid.ToGlobalID(types.UserModelType, resourceUUID),
						},
					},
				},
			},
			expectedErrorCode: errors.ENotFound,
		},
		{
			name:              "negative: 'replace' operation with an empty externalId; expect EInvalid.",
			inputID:           scimGroupID,
			existingSCIMGroup: sampleSCIMGroup,
			operations: []Operation{
				{
					OP:    replaceOPType,
					Path:  "externalId",
					Value: "",
				},
			},
			expectedErrorCode: errors.EInvalid,
		},
		{
			name:                    "positive: SCIM group member is already added to the SCIM group; expect no updates.",
			inputID:                 scimGroupID,
			existingSCIMGroup:       sampleSCIMGroup,
			existingSCIMGroupMember: sampleSCIMGroupMember,
			operations: []Operation{
				{
					OP:   addOPType,
					Path: "members",
					Value: []interface{}{
						map[string]interface{}{
							"value": gid.ToGlobalID(types.UserModelType, resourceUUID),
						},
					},
				},
			},
			expectedSCIMGroup: sampleSCIMGroup,
			// Normally, this would produce an EConflict since the SCIM group member
			// is already part of the SCIM group, but with the new update logic,
			// nothing should happen and the team will get returned back.
		},
		{
			name:                    "positive: valid 'remove' operation; expect SCIM group member to be removed from SCIM group.",
			inputID:                 scimGroupID,
			existingSCIMGroup:       sampleSCIMGroup,
			existingSCIMGroupMember: sampleSCIMGroupMember,
			operations: []Operation{
				{
					OP:   removeOPType,
					Path: "members",
					Value: []interface{}{
						map[string]interface{}{
							"value": gid.ToGlobalID(types.UserModelType, resourceUUID),
						},
					},
				},
			},
			expectedSCIMGroup: sampleSCIMGroup, // Team model does not update for modifying team members.
			expectActions:     []audit.Action{audit.ActionTeamMemberRemove},
		},
		{
			name:                    "positive: valid 'remove' operation with no value; expect ALL SCIM group member to be removed from SCIM group.",
			inputID:                 scimGroupID,
			existingSCIMGroup:       sampleSCIMGroup,
			existingSCIMGroupMember: sampleSCIMGroupMember,
			operations: []Operation{
				{
					OP:   removeOPType,
					Path: "members",
					// No value means remove ALL members.
				},
			},
			expectedSCIMGroup: sampleSCIMGroup, // Team model does not update for modifying team members.
			expectActions:     []audit.Action{audit.ActionTeamMemberRemove},
		},
		{
			name:              "negative: invalid Metadata ID; expect error ENotFound",
			inputID:           "bogus-id",
			operations:        []Operation{}, // Operation won't matter for this.
			expectedErrorCode: errors.ENotFound,
		},
		{
			name:    "negative: team is managed by another IDP; expect error ENotFound",
			inputID: scimGroupID,
			existingSCIMGroup: &models.Team{
				Metadata:         models.ResourceMetadata{ID: scimGroupID},
				Name:             "input-team",
				SCIMExternalID:   externalID,
				SCIMIDPIssuerURL: "https://other-idp.example.com",
			},
			operations: []Operation{
				{
					OP:    replaceOPType,
					Path:  "externalId",
					Value: "new-external-id",
				},
			},
			expectedErrorCode: errors.ENotFound,
		},
		{
			name:    "negative: team is not managed by SCIM; expect error ENotFound",
			inputID: scimGroupID,
			existingSCIMGroup: &models.Team{
				Metadata: models.ResourceMetadata{ID: scimGroupID},
				Name:     "input-team",
			},
			operations: []Operation{
				{
					OP:    replaceOPType,
					Path:  "externalId",
					Value: "new-external-id",
				},
			},
			expectedErrorCode: errors.ENotFound,
		},
		{
			name:              "negative: invalid operation OP; expect error EInvalid.",
			inputID:           scimGroupID,
			existingSCIMGroup: sampleSCIMGroup,
			operations: []Operation{
				{
					OP: "invalid-op",
					// Rest of the fields should not matter.
				},
			},
			expectedErrorCode: errors.EInvalid,
		},
		{
			name:              "negative: invalid operation path; expect error EInvalid.",
			inputID:           scimGroupID,
			existingSCIMGroup: sampleSCIMGroup,
			operations: []Operation{
				{
					OP:   replaceOPType,
					Path: "invalid-path",
					// Value does not matter here.
				},
			},
			expectedErrorCode: errors.EInvalid,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockTeams := db.MockTeams{}
			mockTeams.Test(t)

			mockTeamMembers := db.MockTeamMembers{}
			mockTeamMembers.Test(t)

			mockUsers := db.MockUsers{}
			mockUsers.Test(t)

			mockTransactions := db.MockTransactions{}
			mockTransactions.Test(t)

			mockMaintenanceMonitor := maintenance.NewMockMonitor(t)
			mockMaintenanceMonitor.On("InMaintenanceMode", mock.Anything).Return(false, nil)

			scimCaller := auth.NewSCIMCaller(mockMaintenanceMonitor, issuerURL)

			mockTransactions.On("BeginTx", mock.Anything).Return(scimTestBeginTx)
			mockTransactions.On("RollbackTx", mock.Anything).Return(nil)
			mockTransactions.On("CommitTx", mock.Anything).Return(nil)

			// Team function mocks.
			mockTeams.On("UpdateTeam", mock.Anything, test.expectedSCIMGroup).Return(test.expectedSCIMGroup, nil)
			// A copy, since the update changes the team in place and the cases share team models.
			var existingSCIMGroup *models.Team
			if test.existingSCIMGroup != nil {
				teamCopy := *test.existingSCIMGroup
				existingSCIMGroup = &teamCopy
			}
			mockTeams.On("GetTeamByID", mock.Anything, test.inputID).Return(existingSCIMGroup, nil)

			getTeamMembersInput := &db.GetTeamMembersInput{
				Filter: &db.TeamMemberFilter{
					TeamIDs: []string{test.inputID},
				},
			}

			addTeamMemberInput := &models.TeamMember{
				UserID: resourceUUID,
				TeamID: test.inputID,
			}

			sampleSCIMGroupMembers := &db.TeamMembersResult{}
			if test.existingSCIMGroupMember != nil {
				sampleSCIMGroupMembers = &db.TeamMembersResult{
					TeamMembers: []models.TeamMember{
						*test.existingSCIMGroupMember,
					},
				}
			}

			// TeamMember function mocks.
			mockTeamMembers.On("GetTeamMember", mock.Anything, sampleUser.Metadata.ID, test.inputID).Return(sampleSCIMGroupMember, nil)
			mockTeamMembers.On("GetTeamMembers", mock.Anything, getTeamMembersInput).Return(sampleSCIMGroupMembers, nil)
			mockTeamMembers.On("AddUserToTeam", mock.Anything, addTeamMemberInput).Return(addTeamMemberInput, nil)
			mockTeamMembers.On("RemoveUserFromTeam", mock.Anything, test.existingSCIMGroupMember).Return(nil)

			// User function mocks.
			memberUser := test.memberUser
			if memberUser == nil {
				memberUser = sampleUser
			}
			mockUsers.On("GetUserByID", mock.Anything, sampleUser.Metadata.ID).Return(memberUser, nil)

			dbClient := &db.Client{
				Teams:        &mockTeams,
				TeamMembers:  &mockTeamMembers,
				Users:        &mockUsers,
				Transactions: &mockTransactions,
			}
			rec := audittest.Stub(t, dbClient)

			logger, _ := logger.NewForTest()
			service := NewService(logger, dbClient, []config.IdpConfig{}, 0)

			input := &UpdateResourceInput{
				ID:         test.inputID,
				Operations: test.operations,
			}

			group, err := service.UpdateSCIMGroup(auth.WithCaller(ctx, scimCaller), input)
			if test.expectedErrorCode != "" {
				assert.Equal(t, test.expectedErrorCode, errors.ErrorCode(err))
				mockTeamMembers.AssertNotCalled(t, "AddUserToTeam", mock.Anything, mock.Anything)
			} else if err != nil {
				t.Fatal(err)
			} else {
				assert.Equal(t, test.expectedSCIMGroup, group)
			}

			// A failed or no-op update records nothing.
			if test.expectActions == nil {
				assert.Empty(t, rec.Actions())
			} else {
				assert.Equal(t, test.expectActions, rec.Actions())
			}
			for _, action := range test.expectActions {
				if action == audit.ActionTeamUpdate {
					assert.JSONEq(t, `{"changed_fields":["name"]}`, string(rec.Event(action).Details))
					continue
				}
				// Member events name the team and the user.
				assert.Equal(t, []audit.Target{
					{Type: trn.TypeTeam, ID: scimGroupID, Name: "input-team"},
					{Type: trn.TypeUser, ID: resourceUUID},
				}, rec.Event(action).Targets)
			}
		})
	}
}

func TestDeleteSCIMGroup(t *testing.T) {
	issuer := "https://test-idp.example.com"

	testCases := []struct {
		name              string
		existingSCIMGroup *models.Team
		expectedErrorCode errors.CodeType
	}{
		{
			name: "positive: team is managed by the caller's IDP; expect no error.",
			existingSCIMGroup: &models.Team{
				Metadata:         models.ResourceMetadata{ID: resourceUUID},
				SCIMExternalID:   externalID,
				SCIMIDPIssuerURL: issuer,
			},
		},
		{
			name: "negative: team is managed by another IDP; expect error ENotFound.",
			existingSCIMGroup: &models.Team{
				Metadata:         models.ResourceMetadata{ID: resourceUUID},
				SCIMExternalID:   externalID,
				SCIMIDPIssuerURL: "https://other-idp.example.com",
			},
			expectedErrorCode: errors.ENotFound,
		},
		{
			name: "negative: team being deleted was not created via SCIM; expect error ENotFound.",
			existingSCIMGroup: &models.Team{
				Metadata: models.ResourceMetadata{ID: resourceUUID},
			},
			expectedErrorCode: errors.ENotFound,
		},
		{
			name:              "negative: team does not exist; expect error ENotFound.",
			expectedErrorCode: errors.ENotFound,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			mockTeams := db.NewMockTeams(t)

			mockMaintenanceMonitor := maintenance.NewMockMonitor(t)
			mockMaintenanceMonitor.On("InMaintenanceMode", mock.Anything).Return(false, nil)

			ctx := auth.WithCaller(context.Background(), auth.NewSCIMCaller(mockMaintenanceMonitor, issuer))

			mockTeams.On("GetTeamByID", mock.Anything, resourceUUID).Return(test.existingSCIMGroup, nil)
			if test.expectedErrorCode == "" {
				mockTeams.On("DeleteTeam", mock.Anything, test.existingSCIMGroup).Return(nil)
			}

			dbClient := &db.Client{Teams: mockTeams, Transactions: scimTestTransactions(t)}
			rec := audittest.Stub(t, dbClient)

			logger, _ := logger.NewForTest()
			service := NewService(logger, dbClient, []config.IdpConfig{}, 0)

			err := service.DeleteSCIMGroup(ctx, &DeleteSCIMResourceInput{ID: resourceUUID})
			if test.expectedErrorCode != "" {
				assert.Equal(t, test.expectedErrorCode, errors.ErrorCode(err))
				assert.Empty(t, rec.Actions())
				return
			}
			assert.Nil(t, err)
			assert.Equal(t, []audit.Action{audit.ActionTeamDelete}, rec.Actions())
		})
	}
}

// getFilter is a helper function to prepare a SCIM resource filter.
func getFilter(attribute, value string) string {
	return attribute + " Eq \"" + value + "\""
}

// TestSCIMListsRequireSCIMCaller checks that only the IDP's SCIM client can list or get SCIM users and
// groups: the results include every provisioned user and team and their SCIM external IDs, while the
// SCIM routes only require an authenticated caller. The empty DB client fails the test on any query,
// so a refused caller is refused before anything is read.
func TestSCIMListsRequireSCIMCaller(t *testing.T) {
	callers := map[string]auth.Caller{
		"user":            &auth.UserCaller{User: &models.User{Username: "someone"}},
		"service account": &auth.ServiceAccountCaller{ServiceAccountPath: "group/sa"},
		"job":             &auth.JobCaller{Job: &models.Job{Metadata: models.ResourceMetadata{ID: "job-1"}}},
	}

	for name, caller := range callers {
		t.Run(name, func(t *testing.T) {
			ctx := auth.WithCaller(context.Background(), caller)
			service := &service{dbClient: &db.Client{}}

			for _, input := range []*GetSCIMUsersInput{{}, {SCIMExternalID: ptr.String(externalID)}, {Username: ptr.String("someone")}} {
				_, err := service.GetSCIMUsers(ctx, input)
				assert.Equal(t, errors.EForbidden, errors.ErrorCode(err))
			}

			for _, input := range []*GetSCIMGroupsInput{{}, {SCIMExternalID: externalID}} {
				_, err := service.GetSCIMGroups(ctx, input)
				assert.Equal(t, errors.EForbidden, errors.ErrorCode(err))
			}

			_, err := service.GetSCIMUser(ctx, resourceUUID)
			assert.Equal(t, errors.EForbidden, errors.ErrorCode(err))

			_, err = service.GetSCIMGroup(ctx, resourceUUID)
			assert.Equal(t, errors.EForbidden, errors.ErrorCode(err))
		})
	}
}

// TestSCIMMutationsRequireSCIMCaller checks that a caller other than the IDP's SCIM client, such as an admin
// user who has the permission, can't update or delete users or teams through SCIM: only a SCIM caller has an
// IDP to check ownership against. The empty DB client fails the test on any query, so a refused caller is
// refused before anything is read.
func TestSCIMMutationsRequireSCIMCaller(t *testing.T) {
	mockCaller := auth.NewMockCaller(t)
	mockCaller.On("RequirePermission", mock.Anything, mock.Anything, mock.Anything).Return(nil)

	ctx := auth.WithCaller(context.Background(), mockCaller)
	service := &service{dbClient: &db.Client{}}

	_, err := service.UpdateSCIMUser(ctx, &UpdateResourceInput{ID: resourceUUID})
	assert.Equal(t, errors.EForbidden, errors.ErrorCode(err), "UpdateSCIMUser")

	err = service.DeleteSCIMUser(ctx, &DeleteSCIMResourceInput{ID: resourceUUID})
	assert.Equal(t, errors.EForbidden, errors.ErrorCode(err), "DeleteSCIMUser")

	_, err = service.UpdateSCIMGroup(ctx, &UpdateResourceInput{ID: resourceUUID})
	assert.Equal(t, errors.EForbidden, errors.ErrorCode(err), "UpdateSCIMGroup")

	err = service.DeleteSCIMGroup(ctx, &DeleteSCIMResourceInput{ID: resourceUUID})
	assert.Equal(t, errors.EForbidden, errors.ErrorCode(err), "DeleteSCIMGroup")
}

func FuzzIsSCIMGroupMemberUpdateRequired(f *testing.F) {
	f.Add("add", `[{"value":"user-1"}]`, "user-1")
	f.Add("remove", `[{"value":"user-1"}]`, "user-1")
	f.Add("remove", `null`, "user-1")
	f.Add("replace", `[]`, "")
	f.Add("add", `[1]`, "")
	f.Add("add", `[{"value":5}]`, "")
	f.Add("add", `"user-1"`, "")

	f.Fuzz(func(t *testing.T, op, valueJSON, memberID string) {
		// The operation value arrives as decoded JSON from a SCIM PATCH request body.
		var value any
		if err := json.Unmarshal([]byte(valueJSON), &value); err != nil {
			t.Skip()
		}

		operation := &Operation{OP: OP(op), Value: value}
		members := []models.TeamMember{{UserID: memberID}}

		// Must never panic on arbitrary input.
		required, err := isSCIMGroupMemberUpdateRequired(operation, members)
		if err != nil {
			assert.False(t, required)
		}
	})
}

func FuzzParseSCIMGroupMemberID(f *testing.F) {
	f.Add(`[{"value":"user-1"}]`)
	f.Add(`[]`)
	f.Add(`[null]`)
	f.Add(`{}`)

	f.Fuzz(func(t *testing.T, valueJSON string) {
		var value any
		if err := json.Unmarshal([]byte(valueJSON), &value); err != nil {
			t.Skip()
		}

		userID, err := parseSCIMGroupMemberID(&Operation{Value: value})
		if err != nil {
			assert.Empty(t, userID)
		}
	})
}
