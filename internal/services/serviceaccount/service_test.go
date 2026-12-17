package serviceaccount

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strconv"
	"testing"
	"time"

	"github.com/aws/smithy-go/ptr"
	"github.com/lestrrat-go/jwx/v2/jwa"
	"github.com/lestrrat-go/jwx/v2/jwk"
	"github.com/lestrrat-go/jwx/v2/jws"
	"github.com/lestrrat-go/jwx/v2/jwt"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/apiserver/config"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit/audittest"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/sign"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/gid"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/limits"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/maintenance"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models/types"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/ratelimit"
	terrs "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/pagination"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/ratelimit/memory"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

type keyPair struct {
	priv jwk.Key
	pub  jwk.Key
}

type serviceAccountMocks struct {
	caller               *auth.MockCaller
	serviceAccounts      *db.MockServiceAccounts
	namespaceMemberships *db.MockNamespaceMemberships
	transactions         *db.MockTransactions
	limitChecker         *limits.MockLimitChecker
	signingKeyMgr        *sign.MockJWTKeyManager
	configFetcher        *auth.MockOpenIDConfigFetcher
	tokenVerifier        *auth.MockOIDCTokenVerifier
}

func newServiceAccountMocks(t *testing.T) *serviceAccountMocks {
	m := &serviceAccountMocks{
		caller:               auth.NewMockCaller(t),
		serviceAccounts:      db.NewMockServiceAccounts(t),
		namespaceMemberships: db.NewMockNamespaceMemberships(t),
		transactions:         db.NewMockTransactions(t),
		limitChecker:         limits.NewMockLimitChecker(t),
		signingKeyMgr:        sign.NewMockJWTKeyManager(t),
		configFetcher:        auth.NewMockOpenIDConfigFetcher(t),
		tokenVerifier:        auth.NewMockOIDCTokenVerifier(t),
	}

	m.caller.On("UnauthorizedError", mock.Anything, false).Return(terrs.New("not found", terrs.WithErrorCode(terrs.ENotFound))).Maybe()

	return m
}

// serviceAccountTestUserContext returns a context whose caller is a user, which the audit log records and which
// gets activity events.
func serviceAccountTestUserContext(t *testing.T) context.Context {
	user := &models.User{Metadata: models.ResourceMetadata{ID: "0193a1b2-0000-7000-8000-000000000401"}}
	return auth.WithCaller(t.Context(), auth.NewUserCaller(user, nil, nil, nil, nil))
}

func (m *serviceAccountMocks) dbClient() *db.Client {
	return &db.Client{
		ServiceAccounts:      m.serviceAccounts,
		NamespaceMemberships: m.namespaceMemberships,
		Transactions:         m.transactions,
	}
}

func TestGetServiceAccountByID(t *testing.T) {
	sampleServiceAccount := &models.ServiceAccount{
		Metadata: models.ResourceMetadata{
			ID:  "service-account-id-1",
			TRN: trn.TypeServiceAccount.Build("my-group/service-account-1"),
		},
		Name:        "service-account-1",
		GroupID:     "group-1",
		Description: "test service account",
	}

	type testCase struct {
		name            string
		setupMocks      func(*serviceAccountMocks)
		expectErrorCode terrs.CodeType
	}

	testCases := []testCase{
		{
			name: "successfully get service account by ID",
			setupMocks: func(m *serviceAccountMocks) {
				m.serviceAccounts.On("GetServiceAccountByID", mock.Anything, sampleServiceAccount.Metadata.ID).Return(sampleServiceAccount, nil)
				m.caller.On("RequireAccessToInheritableResource", mock.Anything, types.ServiceAccountModelType, mock.Anything, mock.Anything).Return(nil)
			},
		},
		{
			name: "service account not found",
			setupMocks: func(m *serviceAccountMocks) {
				m.serviceAccounts.On("GetServiceAccountByID", mock.Anything, sampleServiceAccount.Metadata.ID).Return(nil, nil)
			},
			expectErrorCode: terrs.ENotFound,
		},
		{
			name: "subject is not authorized to view service account",
			setupMocks: func(m *serviceAccountMocks) {
				m.serviceAccounts.On("GetServiceAccountByID", mock.Anything, sampleServiceAccount.Metadata.ID).Return(sampleServiceAccount, nil)
				m.caller.On("RequireAccessToInheritableResource", mock.Anything, types.ServiceAccountModelType, mock.Anything, mock.Anything).Return(terrs.New("Forbidden", terrs.WithErrorCode(terrs.EForbidden)))
			},
			expectErrorCode: terrs.EForbidden,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			m := newServiceAccountMocks(t)
			test.setupMocks(m)

			service := &service{dbClient: m.dbClient()}

			actualServiceAccount, err := service.GetServiceAccountByID(auth.WithCaller(t.Context(), m.caller), sampleServiceAccount.Metadata.ID)

			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, terrs.ErrorCode(err))
				return
			}

			require.NoError(t, err)
			assert.Equal(t, sampleServiceAccount, actualServiceAccount)
		})
	}
}

func TestDeleteServiceAccount(t *testing.T) {
	serviceAccountID := "12345678-1234-1234-1234-123456789012"
	groupID := "0193a1b2-0000-7000-8000-000000000201"
	resourcePath := "group-name/test-sa"

	existingSA := &models.ServiceAccount{
		Metadata: models.ResourceMetadata{ID: serviceAccountID, TRN: trn.TypeServiceAccount.Build(resourcePath), Version: 1},
		Name:     "test-sa",
		GroupID:  groupID,
	}

	tests := []struct {
		name          string
		setupMocks    func(*serviceAccountMocks)
		expectErrCode terrs.CodeType
	}{
		{
			name: "delete service account",
			setupMocks: func(m *serviceAccountMocks) {
				m.serviceAccounts.On("GetServiceAccountByID", mock.Anything, serviceAccountID).Return(existingSA, nil)
				m.caller.On("RequirePermission", mock.Anything, models.DeleteServiceAccountPermission, mock.Anything).Return(nil)
				m.transactions.On("BeginTx", mock.Anything).Return(serviceAccountTestUserContext(t), nil)
				m.transactions.On("RollbackTx", mock.Anything).Return(nil)
				m.transactions.On("CommitTx", mock.Anything).Return(nil)
				m.serviceAccounts.On("DeleteServiceAccount", mock.Anything, existingSA).Return(nil)
			},
		},
		{
			name: "not found",
			setupMocks: func(m *serviceAccountMocks) {
				m.serviceAccounts.On("GetServiceAccountByID", mock.Anything, serviceAccountID).Return(nil, nil)
			},
			expectErrCode: terrs.ENotFound,
		},
		{
			name: "permission denied",
			setupMocks: func(m *serviceAccountMocks) {
				m.serviceAccounts.On("GetServiceAccountByID", mock.Anything, serviceAccountID).Return(existingSA, nil)
				m.caller.On("RequirePermission", mock.Anything, models.DeleteServiceAccountPermission, mock.Anything).Return(terrs.New("forbidden", terrs.WithErrorCode(terrs.EForbidden)))
			},
			expectErrCode: terrs.EForbidden,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			m := newServiceAccountMocks(t)
			test.setupMocks(m)

			dbClient := m.dbClient()
			rec := audittest.Stub(t, dbClient)

			testLogger, _ := logger.NewForTest()
			service := &service{
				logger:                  testLogger,
				dbClient:                dbClient,
				secretMaxExpirationDays: 90,
			}

			err := service.DeleteServiceAccount(auth.WithCaller(t.Context(), m.caller), &DeleteServiceAccountInput{ID: serviceAccountID})

			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, terrs.ErrorCode(err))
				assert.Empty(t, rec.Actions())
				return
			}

			require.NoError(t, err)
			assert.Equal(t, []audit.Action{audit.ActionServiceAccountDelete}, rec.Actions())

			activityEvents := rec.ActivityEvents()
			require.Len(t, activityEvents, 1)
			assert.Equal(t, models.ActionDeleteChildResource, activityEvents[0].Action)
			assert.Equal(t, models.TargetGroup, activityEvents[0].TargetType)
			assert.Equal(t, groupID, activityEvents[0].TargetID)
			assert.Equal(t, "group-name", *activityEvents[0].NamespacePath)
			assert.JSONEq(t, `{"name":"test-sa","id":"`+serviceAccountID+`","type":"SERVICE_ACCOUNT"}`, string(activityEvents[0].Payload))
		})
	}
}

func TestGetServiceAccounts(t *testing.T) {
	groupPath := "group-name"

	tests := []struct {
		name          string
		setupMocks    func(*serviceAccountMocks)
		expectErrCode terrs.CodeType
	}{
		{
			name: "get service accounts",
			setupMocks: func(m *serviceAccountMocks) {
				m.caller.On("RequirePermission", mock.Anything, models.ViewServiceAccountPermission, mock.Anything).Return(nil)
				m.serviceAccounts.On("GetServiceAccounts", mock.Anything, mock.Anything).Return(&db.ServiceAccountsResult{}, nil)
			},
		},
		{
			name: "permission denied",
			setupMocks: func(m *serviceAccountMocks) {
				m.caller.On("RequirePermission", mock.Anything, models.ViewServiceAccountPermission, mock.Anything).Return(terrs.New("forbidden", terrs.WithErrorCode(terrs.EForbidden)))
			},
			expectErrCode: terrs.EForbidden,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			m := newServiceAccountMocks(t)
			test.setupMocks(m)

			testLogger, _ := logger.NewForTest()
			service := &service{logger: testLogger, dbClient: m.dbClient()}

			_, err := service.GetServiceAccounts(auth.WithCaller(t.Context(), m.caller), &GetServiceAccountsInput{NamespacePath: groupPath})

			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, terrs.ErrorCode(err))
				return
			}

			require.NoError(t, err)
		})
	}
}

func TestGetServiceAccountsByIDs(t *testing.T) {
	visible := models.ServiceAccount{
		Metadata: models.ResourceMetadata{ID: "12345678-1234-1234-1234-123456789012", TRN: trn.TypeServiceAccount.Build("group-a/sa-1")},
		Name:     "sa-1",
	}
	visibleSibling := models.ServiceAccount{
		Metadata: models.ResourceMetadata{ID: "22345678-1234-1234-1234-123456789012", TRN: trn.TypeServiceAccount.Build("group-a/sa-2")},
		Name:     "sa-2",
	}
	hidden := models.ServiceAccount{
		Metadata: models.ResourceMetadata{ID: "32345678-1234-1234-1234-123456789012", TRN: trn.TypeServiceAccount.Build("group-b/sa-3")},
		Name:     "sa-3",
	}

	tests := []struct {
		name  string
		found []models.ServiceAccount
		// The batched check covering every group first, then, only if it is denied, one per
		// distinct group path in order of first appearance.
		accessResults []error
		expectResult  []models.ServiceAccount
		expectErrCode terrs.CodeType
	}{
		{
			// A single check covers every group when the caller can view all of them.
			name:          "all service accounts are visible",
			found:         []models.ServiceAccount{visible, hidden},
			accessResults: []error{nil},
			expectResult:  []models.ServiceAccount{visible, hidden},
		},
		{
			// Access is then checked once per group, and a denied group drops only its own
			// service accounts.
			name:  "service accounts the caller cannot view are left out",
			found: []models.ServiceAccount{visible, hidden, visibleSibling},
			accessResults: []error{
				terrs.New("forbidden", terrs.WithErrorCode(terrs.EForbidden)),
				nil,
				terrs.New("forbidden", terrs.WithErrorCode(terrs.EForbidden)),
			},
			expectResult: []models.ServiceAccount{visible, visibleSibling},
		},
		{
			name:  "a namespace the caller cannot see is treated as denied",
			found: []models.ServiceAccount{hidden},
			accessResults: []error{
				terrs.New("not found", terrs.WithErrorCode(terrs.ENotFound)),
				terrs.New("not found", terrs.WithErrorCode(terrs.ENotFound)),
			},
			expectResult: []models.ServiceAccount{},
		},
		{
			name:          "an error other than access denied fails the request",
			found:         []models.ServiceAccount{visible},
			accessResults: []error{terrs.New("db down", terrs.WithErrorCode(terrs.EInternal))},
			expectErrCode: terrs.EInternal,
		},
		{
			name:  "an error other than access denied in a per-group check fails the request",
			found: []models.ServiceAccount{visible, hidden},
			accessResults: []error{
				terrs.New("forbidden", terrs.WithErrorCode(terrs.EForbidden)),
				terrs.New("db down", terrs.WithErrorCode(terrs.EInternal)),
			},
			expectErrCode: terrs.EInternal,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			m := newServiceAccountMocks(t)
			m.serviceAccounts.On("GetServiceAccounts", mock.Anything, mock.Anything).
				Return(&db.ServiceAccountsResult{ServiceAccounts: test.found}, nil)
			for _, accessErr := range test.accessResults {
				m.caller.On("RequireAccessToInheritableResource", mock.Anything, types.ServiceAccountModelType, mock.Anything).
					Return(accessErr).Once()
			}

			testLogger, _ := logger.NewForTest()
			service := &service{logger: testLogger, dbClient: m.dbClient()}

			ids := []string{}
			for _, sa := range test.found {
				ids = append(ids, sa.Metadata.ID)
			}
			result, err := service.GetServiceAccountsByIDs(auth.WithCaller(t.Context(), m.caller), ids)

			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, terrs.ErrorCode(err))
				return
			}

			require.NoError(t, err)
			assert.Equal(t, test.expectResult, result)
		})
	}
}

func TestCreateServiceAccount(t *testing.T) {
	serviceAccountName := "test-service-account"
	serviceAccountDescription := "test service account description"
	groupName := "group-name"
	groupID := "group123"
	resourcePath := groupName + "/" + serviceAccountName
	issuer := "http://some/identity/issuer"
	claimKey := "bound-claim-key"
	claimVal := "bound-claim-value"

	clientSecretExpiry := time.Now().Add(48 * time.Hour)

	sampleOIDCTrustPolicy := []models.OIDCTrustPolicy{
		{
			Issuer:          issuer,
			BoundClaimsType: models.BoundClaimsTypeString,
			BoundClaims:     map[string]string{claimKey: claimVal},
		},
	}

	createdSA := &models.ServiceAccount{
		Metadata: models.ResourceMetadata{
			ID:  "0193a1b2-0000-7000-8000-000000000501",
			TRN: trn.TypeServiceAccount.Build(resourcePath),
		},
		Name:              serviceAccountName,
		Description:       serviceAccountDescription,
		GroupID:           groupID,
		CreatedBy:         models.Actor{Subject: "mockSubject"},
		OIDCTrustPolicies: sampleOIDCTrustPolicy,
	}

	tests := []struct {
		name                           string
		input                          CreateServiceAccountInput
		setupMocks                     func(*serviceAccountMocks)
		expectErrCode                  terrs.CodeType
		expectClientCredentialsEnabled bool
		expectDetails                  string
	}{
		{
			name: "create service account",
			input: CreateServiceAccountInput{
				Name:              serviceAccountName,
				Description:       serviceAccountDescription,
				GroupID:           groupID,
				OIDCTrustPolicies: sampleOIDCTrustPolicy,
			},
			setupMocks: func(m *serviceAccountMocks) {
				m.caller.On("RequirePermission", mock.Anything, models.CreateServiceAccountPermission, mock.Anything).Return(nil)
				m.caller.On("GetActor").Return(mockCallerActor().WithSubject("mockSubject"))
				m.transactions.On("BeginTx", mock.Anything).Return(serviceAccountTestUserContext(t), nil)
				m.transactions.On("RollbackTx", mock.Anything).Return(nil)
				m.transactions.On("CommitTx", mock.Anything).Return(nil)
				m.serviceAccounts.On("CreateServiceAccount", mock.Anything, mock.Anything).Return(createdSA, nil)
				m.serviceAccounts.On("GetServiceAccounts", mock.Anything, mock.Anything).Return(&db.ServiceAccountsResult{
					PageInfo: &pagination.PageInfo{TotalCount: pagination.StaticCount(5)},
				}, nil)
				m.limitChecker.On("CheckLimit", mock.Anything, mock.Anything, mock.MatchedBy(func(c pagination.CountFunc) bool { v, _ := c(context.Background()); return v == 5 })).Return(nil)
			},
			expectDetails: `{"oidc_trust_policy_issuers":["http://some/identity/issuer"]}`,
		},
		{
			name: "create service account with client credentials",
			input: CreateServiceAccountInput{
				Name:                    serviceAccountName,
				Description:             serviceAccountDescription,
				GroupID:                 groupID,
				EnableClientCredentials: true,
				ClientSecretExpiresAt:   &clientSecretExpiry,
			},
			setupMocks: func(m *serviceAccountMocks) {
				m.caller.On("RequirePermission", mock.Anything, models.CreateServiceAccountPermission, mock.Anything).Return(nil)
				m.caller.On("GetActor").Return(mockCallerActor().WithSubject("mockSubject"))
				m.transactions.On("BeginTx", mock.Anything).Return(serviceAccountTestUserContext(t), nil)
				m.transactions.On("RollbackTx", mock.Anything).Return(nil)
				m.transactions.On("CommitTx", mock.Anything).Return(nil)
				m.serviceAccounts.On("CreateServiceAccount", mock.Anything, mock.Anything).Return(&models.ServiceAccount{
					Metadata:              createdSA.Metadata,
					Name:                  serviceAccountName,
					Description:           serviceAccountDescription,
					GroupID:               groupID,
					CreatedBy:             models.Actor{Subject: "mockSubject"},
					ClientSecretHash:      ptr.String("hash"),
					ClientSecretExpiresAt: &clientSecretExpiry,
				}, nil)
				m.serviceAccounts.On("GetServiceAccounts", mock.Anything, mock.Anything).Return(&db.ServiceAccountsResult{
					PageInfo: &pagination.PageInfo{TotalCount: pagination.StaticCount(5)},
				}, nil)
				m.limitChecker.On("CheckLimit", mock.Anything, mock.Anything, mock.MatchedBy(func(c pagination.CountFunc) bool { v, _ := c(context.Background()); return v == 5 })).Return(nil)
			},
			expectClientCredentialsEnabled: true,
			expectDetails:                  `{"client_credentials_enabled":true}`,
		},
		{
			name: "subject does not have permission",
			input: CreateServiceAccountInput{
				Name:              serviceAccountName,
				Description:       serviceAccountDescription,
				GroupID:           groupID,
				OIDCTrustPolicies: sampleOIDCTrustPolicy,
			},
			setupMocks: func(m *serviceAccountMocks) {
				m.caller.On("RequirePermission", mock.Anything, models.CreateServiceAccountPermission, mock.Anything).Return(terrs.New("Unauthorized", terrs.WithErrorCode(terrs.EForbidden)))
			},
			expectErrCode: terrs.EForbidden,
		},
		{
			name: "exceeds limit",
			input: CreateServiceAccountInput{
				Name:              serviceAccountName,
				Description:       serviceAccountDescription,
				GroupID:           groupID,
				OIDCTrustPolicies: sampleOIDCTrustPolicy,
			},
			setupMocks: func(m *serviceAccountMocks) {
				m.caller.On("RequirePermission", mock.Anything, models.CreateServiceAccountPermission, mock.Anything).Return(nil)
				m.caller.On("GetActor").Return(mockCallerActor().WithSubject("mockSubject"))
				m.transactions.On("BeginTx", mock.Anything).Return(t.Context(), nil)
				m.transactions.On("RollbackTx", mock.Anything).Return(nil)
				m.serviceAccounts.On("CreateServiceAccount", mock.Anything, mock.Anything).Return(createdSA, nil)
				m.serviceAccounts.On("GetServiceAccounts", mock.Anything, mock.Anything).Return(&db.ServiceAccountsResult{
					PageInfo: &pagination.PageInfo{TotalCount: pagination.StaticCount(6)},
				}, nil)
				m.limitChecker.On("CheckLimit", mock.Anything, mock.Anything, mock.MatchedBy(func(c pagination.CountFunc) bool { v, _ := c(context.Background()); return v == 6 })).Return(terrs.New("limit exceeded", terrs.WithErrorCode(terrs.EInvalid)))
			},
			expectErrCode: terrs.EInvalid,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			m := newServiceAccountMocks(t)
			test.setupMocks(m)

			dbClient := m.dbClient()
			rec := audittest.Stub(t, dbClient)

			testLogger, _ := logger.NewForTest()
			service := &service{
				logger:                  testLogger,
				dbClient:                dbClient,
				limitChecker:            m.limitChecker,
				secretMaxExpirationDays: 90,
			}

			response, err := service.CreateServiceAccount(auth.WithCaller(t.Context(), m.caller), &test.input)

			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, terrs.ErrorCode(err))
				assert.Empty(t, rec.Actions())
				return
			}

			require.NoError(t, err)
			assert.Equal(t, serviceAccountName, response.ServiceAccount.Name)
			assert.Equal(t, serviceAccountDescription, response.ServiceAccount.Description)
			assert.Equal(t, groupID, response.ServiceAccount.GroupID)

			if test.expectClientCredentialsEnabled {
				assert.True(t, response.ServiceAccount.ClientCredentialsEnabled())
				assert.NotNil(t, response.ClientSecret)
			}

			event := rec.Event(audit.ActionServiceAccountCreate)
			require.NotNil(t, event)
			assert.JSONEq(t, test.expectDetails, string(event.Details))
			assert.Equal(t, []audit.Target{{
				Type:      trn.TypeServiceAccount,
				ID:        response.ServiceAccount.Metadata.ID,
				Name:      serviceAccountName,
				GroupPath: groupName,
			}}, event.Targets)

			activityEvents := rec.ActivityEvents()
			require.Len(t, activityEvents, 1)
			assert.Equal(t, models.ActionCreate, activityEvents[0].Action)
			assert.Equal(t, models.TargetServiceAccount, activityEvents[0].TargetType)
			assert.Equal(t, response.ServiceAccount.Metadata.ID, activityEvents[0].TargetID)
			assert.Equal(t, groupName, *activityEvents[0].NamespacePath)
		})
	}
}

func TestUpdateServiceAccount(t *testing.T) {
	serviceAccountID := "12345678-1234-1234-1234-123456789012"
	groupID := "group-123"
	groupPath := "group-name"
	resourcePath := groupPath + "/test-sa"
	updatedDescription := "updated"
	clientSecretExpiry := time.Now().Add(48 * time.Hour)

	existingSA := &models.ServiceAccount{
		Metadata: models.ResourceMetadata{
			ID:      serviceAccountID,
			TRN:     trn.TypeServiceAccount.Build(resourcePath),
			Version: 1,
		},
		Name:        "test-sa",
		Description: "original",
		GroupID:     groupID,
		OIDCTrustPolicies: []models.OIDCTrustPolicy{
			{Issuer: "https://issuer.example.com", BoundClaimsType: models.BoundClaimsTypeString, BoundClaims: map[string]string{"sub": "test"}},
		},
	}

	// The service updates the model it reads in place, so every read returns a fresh copy.
	readExistingSA := func() *models.ServiceAccount {
		sa := *existingSA
		return &sa
	}

	type testCase struct {
		name                           string
		expectChangedFields            []string
		input                          *UpdateServiceAccountInput
		setupMocks                     func(*serviceAccountMocks)
		expectErrCode                  terrs.CodeType
		expectClientCredentialsEnabled bool
	}

	tests := []testCase{
		{
			name:                "update description with no memberships",
			expectChangedFields: []string{"description"},
			input: &UpdateServiceAccountInput{
				ID:          serviceAccountID,
				Description: &updatedDescription,
			},
			setupMocks: func(m *serviceAccountMocks) {
				m.serviceAccounts.On("GetServiceAccountByID", mock.Anything, serviceAccountID).Return(readExistingSA(), nil)
				m.caller.On("RequirePermission", mock.Anything, models.UpdateServiceAccountPermission, mock.Anything).Return(nil)
				m.caller.On("IsAdminModeActivated", mock.Anything).Return(false)
				m.namespaceMemberships.On("GetNamespaceMemberships", mock.Anything, &db.GetNamespaceMembershipsInput{
					Filter: &db.NamespaceMembershipFilter{
						ServiceAccountID: &serviceAccountID,
					},
				}).Return(&db.NamespaceMembershipResult{
					PageInfo: &pagination.PageInfo{TotalCount: pagination.StaticCount(0)},
				}, nil)

				updated := *existingSA
				updated.Description = updatedDescription
				m.serviceAccounts.On("UpdateServiceAccount", mock.Anything, &updated).Return(&updated, nil)
				m.transactions.On("BeginTx", mock.Anything).Return(serviceAccountTestUserContext(t), nil)
				m.transactions.On("RollbackTx", mock.Anything).Return(nil)
				m.transactions.On("CommitTx", mock.Anything).Return(nil)
			},
		},
		{
			name:                "update with memberships when caller is owner",
			expectChangedFields: []string{"description"},
			input: &UpdateServiceAccountInput{
				ID:          serviceAccountID,
				Description: &updatedDescription,
			},
			setupMocks: func(m *serviceAccountMocks) {
				m.serviceAccounts.On("GetServiceAccountByID", mock.Anything, serviceAccountID).Return(readExistingSA(), nil)
				m.caller.On("RequirePermission", mock.Anything, models.UpdateServiceAccountPermission, mock.Anything).Return(nil)
				m.caller.On("IsAdminModeActivated", mock.Anything).Return(false)
				m.namespaceMemberships.On("GetNamespaceMemberships", mock.Anything, &db.GetNamespaceMembershipsInput{
					Filter: &db.NamespaceMembershipFilter{
						ServiceAccountID: &serviceAccountID,
					},
				}).Return(&db.NamespaceMembershipResult{
					NamespaceMemberships: []models.NamespaceMembership{
						{Namespace: models.MembershipNamespace{Path: "other-group"}},
					},
					PageInfo: &pagination.PageInfo{TotalCount: pagination.StaticCount(1)},
				}, nil)
				m.caller.On("RequirePermission", mock.Anything, models.UpdateNamespaceMembershipPermission, mock.Anything).Return(nil)

				updated := *existingSA
				updated.Description = updatedDescription
				m.serviceAccounts.On("UpdateServiceAccount", mock.Anything, &updated).Return(&updated, nil)
				m.transactions.On("BeginTx", mock.Anything).Return(serviceAccountTestUserContext(t), nil)
				m.transactions.On("RollbackTx", mock.Anything).Return(nil)
				m.transactions.On("CommitTx", mock.Anything).Return(nil)
			},
		},
		{
			name:                "admin bypasses ownership check on service account with memberships",
			expectChangedFields: []string{"description"},
			input: &UpdateServiceAccountInput{
				ID:          serviceAccountID,
				Description: &updatedDescription,
			},
			setupMocks: func(m *serviceAccountMocks) {
				m.serviceAccounts.On("GetServiceAccountByID", mock.Anything, serviceAccountID).Return(readExistingSA(), nil)
				m.caller.On("RequirePermission", mock.Anything, models.UpdateServiceAccountPermission, mock.Anything).Return(nil)
				m.caller.On("IsAdminModeActivated", mock.Anything).Return(true)

				updated := *existingSA
				updated.Description = updatedDescription
				m.serviceAccounts.On("UpdateServiceAccount", mock.Anything, &updated).Return(&updated, nil)
				m.transactions.On("BeginTx", mock.Anything).Return(serviceAccountTestUserContext(t), nil)
				m.transactions.On("RollbackTx", mock.Anything).Return(nil)
				m.transactions.On("CommitTx", mock.Anything).Return(nil)
			},
		},
		{
			name: "non-owner cannot update service account with memberships",
			input: &UpdateServiceAccountInput{
				ID:          serviceAccountID,
				Description: &updatedDescription,
			},
			setupMocks: func(m *serviceAccountMocks) {
				m.serviceAccounts.On("GetServiceAccountByID", mock.Anything, serviceAccountID).Return(readExistingSA(), nil)
				m.caller.On("RequirePermission", mock.Anything, models.UpdateServiceAccountPermission, mock.Anything).Return(nil)
				m.caller.On("IsAdminModeActivated", mock.Anything).Return(false)
				m.namespaceMemberships.On("GetNamespaceMemberships", mock.Anything, &db.GetNamespaceMembershipsInput{
					Filter: &db.NamespaceMembershipFilter{
						ServiceAccountID: &serviceAccountID,
					},
				}).Return(&db.NamespaceMembershipResult{
					NamespaceMemberships: []models.NamespaceMembership{
						{Namespace: models.MembershipNamespace{Path: "other-group"}},
					},
					PageInfo: &pagination.PageInfo{TotalCount: pagination.StaticCount(1)},
				}, nil)
				m.caller.On("RequirePermission", mock.Anything, models.UpdateNamespaceMembershipPermission, mock.Anything).
					Return(terrs.New("forbidden", terrs.WithErrorCode(terrs.EForbidden)))
			},
			expectErrCode: terrs.EForbidden,
		},
		{
			name:                "enable client credentials",
			expectChangedFields: []string{"client_credentials_enabled"},
			input: &UpdateServiceAccountInput{
				ID:                      serviceAccountID,
				EnableClientCredentials: ptr.Bool(true),
				ClientSecretExpiresAt:   &clientSecretExpiry,
			},
			setupMocks: func(m *serviceAccountMocks) {
				m.serviceAccounts.On("GetServiceAccountByID", mock.Anything, serviceAccountID).Return(readExistingSA(), nil)
				m.caller.On("RequirePermission", mock.Anything, models.UpdateServiceAccountPermission, mock.Anything).Return(nil)
				m.caller.On("IsAdminModeActivated", mock.Anything).Return(false)
				m.namespaceMemberships.On("GetNamespaceMemberships", mock.Anything, &db.GetNamespaceMembershipsInput{
					Filter: &db.NamespaceMembershipFilter{
						ServiceAccountID: &serviceAccountID,
					},
				}).Return(&db.NamespaceMembershipResult{
					PageInfo: &pagination.PageInfo{TotalCount: pagination.StaticCount(0)},
				}, nil)

				// Can't match exact model since client secret hash is generated
				m.serviceAccounts.On("UpdateServiceAccount", mock.Anything, mock.Anything).Return(&models.ServiceAccount{
					Metadata:              existingSA.Metadata,
					Name:                  existingSA.Name,
					GroupID:               existingSA.GroupID,
					Description:           existingSA.Description,
					OIDCTrustPolicies:     existingSA.OIDCTrustPolicies,
					ClientSecretHash:      ptr.String("hash"),
					ClientSecretExpiresAt: &clientSecretExpiry,
				}, nil)
				m.transactions.On("BeginTx", mock.Anything).Return(serviceAccountTestUserContext(t), nil)
				m.transactions.On("RollbackTx", mock.Anything).Return(nil)
				m.transactions.On("CommitTx", mock.Anything).Return(nil)
			},
			expectClientCredentialsEnabled: true,
		},
		{
			name: "permission denied",
			input: &UpdateServiceAccountInput{
				ID:          serviceAccountID,
				Description: &updatedDescription,
			},
			setupMocks: func(m *serviceAccountMocks) {
				m.serviceAccounts.On("GetServiceAccountByID", mock.Anything, serviceAccountID).Return(readExistingSA(), nil)
				m.caller.On("RequirePermission", mock.Anything, models.UpdateServiceAccountPermission, mock.Anything).
					Return(terrs.New("forbidden", terrs.WithErrorCode(terrs.EForbidden)))
			},
			expectErrCode: terrs.EForbidden,
		},
		{
			name: "not found",
			input: &UpdateServiceAccountInput{
				ID:          serviceAccountID,
				Description: &updatedDescription,
			},
			setupMocks: func(m *serviceAccountMocks) {
				m.serviceAccounts.On("GetServiceAccountByID", mock.Anything, serviceAccountID).Return(nil, nil)
			},
			expectErrCode: terrs.ENotFound,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			m := newServiceAccountMocks(t)
			test.setupMocks(m)

			dbClient := m.dbClient()
			rec := audittest.Stub(t, dbClient)

			testLogger, _ := logger.NewForTest()
			service := &service{
				logger:                  testLogger,
				dbClient:                dbClient,
				secretMaxExpirationDays: 90,
			}

			response, err := service.UpdateServiceAccount(auth.WithCaller(t.Context(), m.caller), test.input)

			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, terrs.ErrorCode(err))
				assert.Empty(t, rec.Actions())
				return
			}

			require.NoError(t, err)
			assert.NotNil(t, response.ServiceAccount)

			if test.expectClientCredentialsEnabled {
				assert.True(t, response.ServiceAccount.ClientCredentialsEnabled())
				assert.NotNil(t, response.ClientSecret)
			}

			event := rec.Event(audit.ActionServiceAccountUpdate)
			require.NotNil(t, event)
			var details audit.ServiceAccountUpdateDetails
			require.NoError(t, json.Unmarshal(event.Details, &details))
			assert.Equal(t, test.expectChangedFields, details.ChangedFields)
			assert.Equal(t, []string{"https://issuer.example.com"}, details.OIDCTrustPolicyIssuers)

			activityEvents := rec.ActivityEvents()
			require.Len(t, activityEvents, 1)
			assert.Equal(t, models.ActionUpdate, activityEvents[0].Action)
			assert.Equal(t, models.TargetServiceAccount, activityEvents[0].TargetType)
			assert.Equal(t, serviceAccountID, activityEvents[0].TargetID)
			assert.Equal(t, groupPath, *activityEvents[0].NamespacePath)
		})
	}
}

func TestCreateOIDCToken(t *testing.T) {
	validKeyPair := createKeyPair(t)

	keyID := validKeyPair.pub.KeyID()
	serviceAccountID := "d4a94ff5-154e-4758-8039-55e2147fa154"
	serviceAccountGID := gid.ToGlobalID(types.ServiceAccountModelType, serviceAccountID)
	serviceAccountTRN := trn.TypeServiceAccount.Build("groupA/serviceAccount1")
	issuer := "https://test.tharsis"
	sub := "testSubject1"

	basicPolicy := []models.OIDCTrustPolicy{
		{
			Issuer: issuer,
			BoundClaims: map[string]string{
				"sub": sub,
				"aud": "tharsis",
			},
		},
	}

	genericErrPrefix := fmt.Sprintf(
		"failed to create service account token for service account %q due to one of the following reasons: "+
			"the service account does not exist; the JWT token used as input is invalid; "+
			"the issuer for the token is not a valid issuer; "+
			"the claims in the token do not satisfy the trust policy requirements",
		serviceAccountTRN,
	)

	// Test cases
	tests := []struct {
		expectErr      error
		verifyErr      error
		name           string
		serviceAccount string
		policy         []models.OIDCTrustPolicy
		token          []byte
		isTRN          bool
	}{
		{
			name:           "empty token",
			serviceAccount: serviceAccountID,
			token:          []byte(""),
			policy:         basicPolicy,
			expectErr:      errors.New("service account token is empty"),
		},
		{
			name:           "whitespace-only token",
			serviceAccount: serviceAccountID,
			token:          []byte("   \t\n  "),
			policy:         basicPolicy,
			expectErr:      errors.New("service account token is empty"),
		},
		{
			name:           "extremely long invalid token",
			serviceAccount: serviceAccountTRN,
			token:          []byte(string(make([]byte, 10000)) + "invalidtoken"),
			policy:         basicPolicy,
			expectErr:      errors.New("failed to create token for service account trn:service_account:groupA/serviceAccount1 - token is not a valid JWT"),
			isTRN:          true,
		},
		{
			name:           "subject claim doesn't match",
			serviceAccount: serviceAccountTRN,
			token:          createJWT(t, validKeyPair.priv, keyID, issuer, "invalidsubject", time.Now().Add(time.Minute)),
			policy:         basicPolicy,
			expectErr:      errors.New(genericErrPrefix),
			isTRN:          true,
		},
		{
			name:           "no matching trust policy",
			serviceAccount: serviceAccountTRN,
			token:          createJWT(t, validKeyPair.priv, keyID, issuer, sub, time.Now().Add(time.Minute)),
			policy: []models.OIDCTrustPolicy{
				{
					Issuer:      "https://notavalidissuer",
					BoundClaims: map[string]string{},
				},
			},
			expectErr: errors.New(genericErrPrefix),
			isTRN:     true,
		},
		{
			name:           "empty trust policy",
			serviceAccount: serviceAccountTRN,
			token:          createJWT(t, validKeyPair.priv, keyID, issuer, sub, time.Now().Add(time.Minute)),
			policy:         []models.OIDCTrustPolicy{},
			expectErr:      errors.New(genericErrPrefix),
			isTRN:          true,
		},
		{
			name:           "invalid token",
			serviceAccount: serviceAccountTRN,
			token:          []byte("invalidtoken"),
			policy:         basicPolicy,
			expectErr:      errors.New("failed to create token for service account trn:service_account:groupA/serviceAccount1 - token is not a valid JWT"),
			isTRN:          true,
		},
		{
			name:           "missing issuer",
			serviceAccount: serviceAccountTRN,
			token:          createJWT(t, validKeyPair.priv, keyID, "", sub, time.Now().Add(time.Minute)),
			policy:         basicPolicy,
			expectErr:      errors.New("failed to create token for service account trn:service_account:groupA/serviceAccount1 - issuer claim in token is empty"),
			isTRN:          true,
		},
		{
			name:           "empty service account ID",
			serviceAccount: "",
			token:          createJWT(t, validKeyPair.priv, keyID, issuer, sub, time.Now().Add(time.Minute)),
			policy:         basicPolicy,
			expectErr:      errors.New("service account ID is empty"),
		},
		{
			name:           "whitespace-only service account path",
			serviceAccount: "   ",
			token:          createJWT(t, validKeyPair.priv, keyID, issuer, sub, time.Now().Add(time.Minute)),
			policy:         basicPolicy,
			expectErr:      errors.New("service account ID is empty"),
		},
		{
			name:           "using TRN as service account ID",
			serviceAccount: serviceAccountTRN,
			token:          createJWT(t, validKeyPair.priv, keyID, issuer, sub, time.Now().Add(time.Minute)),
			policy:         basicPolicy,
			isTRN:          true,
		},
		{
			name:           "using GID as service account ID",
			serviceAccount: serviceAccountGID,
			token:          createJWT(t, validKeyPair.priv, keyID, issuer, sub, time.Now().Add(time.Minute)),
			policy:         basicPolicy,
		},
		{
			name:           "negative: multiple trust policies with same issuer: all mismatch",
			serviceAccount: serviceAccountTRN,
			token:          createJWT(t, validKeyPair.priv, keyID, issuer, "noMatchSubject", time.Now().Add(time.Minute)),
			policy: []models.OIDCTrustPolicy{
				{
					Issuer:      issuer,
					BoundClaims: map[string]string{"sub": "firstSubject"},
				},
				{
					Issuer:      issuer,
					BoundClaims: map[string]string{"sub": "secondSubject"},
				},
			},
			expectErr: errors.New(genericErrPrefix),
			isTRN:     true,
		},
		{
			name:           "positive: multiple trust policies with same issuer: match first",
			serviceAccount: serviceAccountTRN,
			token:          createJWT(t, validKeyPair.priv, keyID, issuer, "firstSubject", time.Now().Add(time.Minute)),
			policy: []models.OIDCTrustPolicy{
				{
					Issuer:      issuer,
					BoundClaims: map[string]string{"sub": "firstSubject"},
				},
				{
					Issuer:      issuer,
					BoundClaims: map[string]string{"sub": "secondSubject"},
				},
			},
			isTRN: true,
		},
		{
			name:           "positive: multiple trust policies with same issuer: match second",
			serviceAccount: serviceAccountTRN,
			token:          createJWT(t, validKeyPair.priv, keyID, issuer, "secondSubject", time.Now().Add(time.Minute)),
			policy: []models.OIDCTrustPolicy{
				{
					Issuer:      issuer,
					BoundClaims: map[string]string{"sub": "firstSubject"},
				},
				{
					Issuer:      issuer,
					BoundClaims: map[string]string{"sub": "secondSubject"},
				},
			},
			isTRN: true,
		},
		{
			name:           "positive: trust policy issuer has forward slash, token issuer does not",
			serviceAccount: serviceAccountTRN,
			token:          createJWT(t, validKeyPair.priv, keyID, "https://test.tharsis", sub, time.Now().Add(time.Minute)),
			policy: []models.OIDCTrustPolicy{
				{
					Issuer:      "https://test.tharsis/",
					BoundClaims: map[string]string{},
				},
			},
			isTRN: true,
		},
		{
			name:           "positive: token issuer has forward slash, trust policy issuer does not",
			serviceAccount: serviceAccountTRN,
			token:          createJWT(t, validKeyPair.priv, keyID, "https://test.tharsis/", sub, time.Now().Add(time.Minute)),
			policy: []models.OIDCTrustPolicy{
				{
					Issuer:      "https://test.tharsis",
					BoundClaims: map[string]string{},
				},
			},
			isTRN: true,
		},
		{
			name:           "negative: expired token",
			serviceAccount: serviceAccountTRN,
			token:          createJWT(t, validKeyPair.priv, keyID, issuer, sub, time.Now().Add(-time.Minute)),
			policy:         basicPolicy,
			expectErr:      errors.New("failed to create token for service account trn:service_account:groupA/serviceAccount1 - token is expired"),
			isTRN:          true,
		},
		{
			name:           "negative: invalid signature",
			serviceAccount: serviceAccountTRN,
			token:          createJWT(t, validKeyPair.priv, keyID, issuer, sub, time.Now().Add(time.Minute)),
			policy:         basicPolicy,
			verifyErr:      terrs.New(failedToVerifyJWSSignature, terrs.WithErrorCode(terrs.EUnauthorized)),
			expectErr:      errors.New(genericErrPrefix),
			isTRN:          true,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			sa := models.ServiceAccount{
				Metadata: models.ResourceMetadata{
					ID:  serviceAccountID,
					TRN: serviceAccountTRN,
				},
				Name:              "serviceAccount1",
				OIDCTrustPolicies: test.policy,
			}

			mockServiceAccounts := db.NewMockServiceAccounts(t)

			// Set up the appropriate mock based on whether we're testing with a TRN or GID
			if test.serviceAccount != "" {
				if test.isTRN {
					mockServiceAccounts.On("GetServiceAccountByTRN", mock.Anything, test.serviceAccount).Return(&sa, nil).Maybe()
				} else {
					mockServiceAccounts.On("GetServiceAccountByID", mock.Anything, mock.Anything).Return(&sa, nil).Maybe()
				}
			}

			mockJWTKeyManager := sign.NewMockJWTKeyManager(t)

			mockJWTKeyManager.On("GenerateToken", mock.Anything, mock.MatchedBy(func(input *sign.TokenInput) bool {

				if input.Subject != sa.GetResourcePath() {
					return false
				}
				privClaims := input.Claims

				return privClaims["service_account_id"] == gid.ToGlobalID(types.ServiceAccountModelType, sa.Metadata.ID) &&
					privClaims["service_account_name"] == sa.Name &&
					privClaims["service_account_path"] == sa.GetResourcePath()
			})).Return([]byte("signedtoken"), nil).Maybe()

			mockResourceLimits := db.NewMockResourceLimits(t)
			mockNamespaces := db.NewMockNamespaces(t)
			mockAuditOutbox := db.NewMockAuditEventOutbox(t)

			if test.expectErr == nil {
				expectLoginAuditEvent(t, mockNamespaces, mockAuditOutbox, serviceAccountID, "groupA", "oidc_token")
			}

			dbClient := db.Client{
				ServiceAccounts:  mockServiceAccounts,
				ResourceLimits:   mockResourceLimits,
				Namespaces:       mockNamespaces,
				AuditEventOutbox: mockAuditOutbox,
			}

			mockConfigFetcher := auth.NewMockOpenIDConfigFetcher(t)

			mockTokenVerifier := auth.NewMockOIDCTokenVerifier(t)

			mockTokenVerifier.On("VerifyToken", mock.Anything, string(test.token), mock.Anything).Return(
				nil,
				func(_ context.Context, token string, validationOptions []jwt.ValidateOption) error {
					if test.verifyErr != nil {
						return test.verifyErr
					}

					// Validate JWT claims (expiration, etc.)
					parseOptions := []jwt.ParseOption{
						jwt.WithVerify(false),
						jwt.WithValidate(true),
					}
					for _, o := range validationOptions {
						parseOptions = append(parseOptions, o)
					}
					_, err := jwt.Parse([]byte(token), parseOptions...)
					return err
				},
			).Maybe()

			testLogger, _ := logger.NewForTest()

			service := &service{
				logger:              testLogger,
				dbClient:            &dbClient,
				limitChecker:        limits.NewLimitChecker(&dbClient),
				jwtKeyManager:       mockJWTKeyManager,
				openIDConfigFetcher: mockConfigFetcher,
				buildOIDCTokenVerifier: func(_ context.Context, _ []string, _ auth.OpenIDConfigFetcher) auth.OIDCTokenVerifier {
					return mockTokenVerifier
				},
				secretMaxExpirationDays: 90,
				failedLoginLimiter:      newDisabledFailedLoginLimiter(t),
			}

			resp, err := service.CreateOIDCToken(ctx, &CreateOIDCTokenInput{ServiceAccountPublicID: test.serviceAccount, Token: test.token})
			if err != nil && test.expectErr == nil {
				t.Fatal(err)
			}

			if test.expectErr == nil {
				expected := CreateTokenResponse{
					Token:     []byte("signedtoken"),
					ExpiresIn: int32(serviceAccountLoginDuration / time.Second),
				}

				assert.Equal(t, &expected, resp)
			} else {
				assert.Contains(t, err.Error(), test.expectErr.Error())
			}
		})
	}
}

func TestCreateOIDCTokenFailedLoginLimit(t *testing.T) {
	keys := createKeyPair(t)
	issuer := "https://test.tharsis"
	serviceAccountID := "d4a94ff5-154e-4758-8039-55e2147fa154"
	serviceAccount := &models.ServiceAccount{
		Metadata:          models.ResourceMetadata{ID: serviceAccountID, TRN: trn.TypeServiceAccount.Build("groupA/sa")},
		Name:              "sa",
		OIDCTrustPolicies: []models.OIDCTrustPolicy{{Issuer: issuer, BoundClaims: map[string]string{"sub": "good"}}},
	}
	goodToken := createJWT(t, keys.priv, keys.pub.KeyID(), issuer, "good", time.Now().Add(time.Minute))
	badToken := createJWT(t, keys.priv, keys.pub.KeyID(), issuer, "bad", time.Now().Add(time.Minute))
	expiredToken := createJWT(t, keys.priv, keys.pub.KeyID(), issuer, "good", time.Now().Add(-time.Minute))
	// outageToken can't be checked, as when the issuer's keys can't be fetched.
	outageToken := createJWT(t, keys.priv, keys.pub.KeyID(), issuer, "outage", time.Now().Add(time.Minute))

	// newService limits OIDC logins to 2 failures; its verifier accepts only goodToken.
	newService := func(t *testing.T, dbClient *db.Client, jwtKeyManager sign.JWTKeyManager) *service {
		testLogger, _ := logger.NewForTest()
		failedLoginLimiter, err := ratelimit.NewFailedLoginLimiter(&config.Config{
			FailedLoginCredentialsRateLimitCapacity:   20,
			FailedLoginCredentialsRateLimitRefillRate: 1.0 / 60,
			FailedLoginOIDCRateLimitCapacity:          2,
			FailedLoginOIDCRateLimitRefillRate:        1.0 / 60,
			FailedLoginIPRateLimitCapacity:            20,
			FailedLoginIPRateLimitRefillRate:          1.0 / 30,
		}, memory.New(t.Context()), testLogger)
		require.NoError(t, err)

		verifier := auth.NewMockOIDCTokenVerifier(t)
		verifier.On("VerifyToken", mock.Anything, string(goodToken), mock.Anything).Return(nil, nil).Maybe()
		verifier.On("VerifyToken", mock.Anything, string(badToken), mock.Anything).
			Return(nil, terrs.New("sub claim does not match", terrs.WithErrorCode(terrs.EUnauthorized))).Maybe()
		verifier.On("VerifyToken", mock.Anything, string(outageToken), mock.Anything).
			Return(nil, errors.New("failed to load key set for issuer")).Maybe()

		return &service{
			logger:        testLogger,
			dbClient:      dbClient,
			jwtKeyManager: jwtKeyManager,
			buildOIDCTokenVerifier: func(context.Context, []string, auth.OpenIDConfigFetcher) auth.OIDCTokenVerifier {
				return verifier
			},
			failedLoginLimiter: failedLoginLimiter,
		}
	}
	loginFrom := func(ctx context.Context, svc *service, token []byte) error {
		_, err := svc.CreateOIDCToken(ctx, &CreateOIDCTokenInput{
			ServiceAccountPublicID: gid.ToGlobalID(types.ServiceAccountModelType, serviceAccountID),
			Token:                  token,
		})
		return err
	}
	login := func(svc *service, token []byte) error {
		return loginFrom(t.Context(), svc, token)
	}

	t.Run("blocks after failed attempts, even with a valid token", func(t *testing.T) {
		mockServiceAccounts := db.NewMockServiceAccounts(t)
		mockServiceAccounts.On("GetServiceAccountByID", mock.Anything, serviceAccountID).Return(serviceAccount, nil)
		// The mock fails the test if a token is generated for the blocked attempt.
		svc := newService(t, &db.Client{ServiceAccounts: mockServiceAccounts}, sign.NewMockJWTKeyManager(t))

		invalid := login(svc, badToken)
		require.Error(t, invalid)
		require.Error(t, login(svc, badToken))

		require.Error(t, login(svc, goodToken))
		// The error echoes the token's claims, so the same token is compared.
		blocked := login(svc, badToken)
		assert.Equal(t, invalid.Error(), blocked.Error(), "a block looks the same as an invalid token")
		assert.Equal(t, terrs.EUnauthorized, terrs.ErrorCode(blocked))
	})

	t.Run("untrusted issuers count", func(t *testing.T) {
		untrusted := createJWT(t, keys.priv, keys.pub.KeyID(), "https://other.issuer", "good", time.Now().Add(time.Minute))
		mockServiceAccounts := db.NewMockServiceAccounts(t)
		mockServiceAccounts.On("GetServiceAccountByID", mock.Anything, serviceAccountID).Return(serviceAccount, nil)
		// The mock fails the test if a token is generated for the blocked attempt.
		svc := newService(t, &db.Client{ServiceAccounts: mockServiceAccounts}, sign.NewMockJWTKeyManager(t))

		require.Error(t, login(svc, untrusted))
		require.Error(t, login(svc, untrusted))
		require.Error(t, login(svc, goodToken))
	})

	t.Run("unknown service accounts share one bucket per IP", func(t *testing.T) {
		mockServiceAccounts := db.NewMockServiceAccounts(t)
		mockServiceAccounts.On("GetServiceAccountByID", mock.Anything, mock.Anything).Return(nil, nil)
		svc := newService(t, &db.Client{ServiceAccounts: mockServiceAccounts}, sign.NewMockJWTKeyManager(t))
		attacker := auth.WithClientIP(t.Context(), "10.0.0.1")

		for i := 0; i < 3; i++ {
			_, err := svc.CreateOIDCToken(attacker, &CreateOIDCTokenInput{
				ServiceAccountPublicID: gid.ToGlobalID(types.ServiceAccountModelType, fmt.Sprintf("missing-%d", i)),
				Token:                  goodToken,
			})
			require.Error(t, err)
		}
		mockServiceAccounts.AssertNumberOfCalls(t, "GetServiceAccountByID", 3)
	})

	t.Run("failures from another IP don't block the owner", func(t *testing.T) {
		mockServiceAccounts := db.NewMockServiceAccounts(t)
		mockServiceAccounts.On("GetServiceAccountByID", mock.Anything, serviceAccountID).Return(serviceAccount, nil)
		mockJWTKeyManager := sign.NewMockJWTKeyManager(t)
		mockJWTKeyManager.On("GenerateToken", mock.Anything, mock.Anything).Return([]byte("signedtoken"), nil).Once()
		mockNamespaces := db.NewMockNamespaces(t)
		mockAuditOutbox := db.NewMockAuditEventOutbox(t)
		expectLoginAuditEvent(t, mockNamespaces, mockAuditOutbox, serviceAccountID, "groupA", "oidc_token")
		svc := newService(t, &db.Client{
			ServiceAccounts:  mockServiceAccounts,
			Namespaces:       mockNamespaces,
			AuditEventOutbox: mockAuditOutbox,
		}, mockJWTKeyManager)

		for i := 0; i < 3; i++ {
			require.Error(t, loginFrom(auth.WithClientIP(t.Context(), "10.0.0.1"), svc, badToken))
		}
		require.NoError(t, loginFrom(auth.WithClientIP(t.Context(), "10.0.0.2"), svc, goodToken))
	})

	t.Run("lookup errors, expired tokens and issuer outages don't count", func(t *testing.T) {
		mockServiceAccounts := db.NewMockServiceAccounts(t)
		mockServiceAccounts.On("GetServiceAccountByID", mock.Anything, serviceAccountID).Return(nil, errors.New("db down")).Times(3)
		mockServiceAccounts.On("GetServiceAccountByID", mock.Anything, serviceAccountID).Return(serviceAccount, nil).Times(4)
		mockJWTKeyManager := sign.NewMockJWTKeyManager(t)
		mockJWTKeyManager.On("GenerateToken", mock.Anything, mock.Anything).Return([]byte("signedtoken"), nil).Once()
		mockNamespaces := db.NewMockNamespaces(t)
		mockAuditOutbox := db.NewMockAuditEventOutbox(t)
		expectLoginAuditEvent(t, mockNamespaces, mockAuditOutbox, serviceAccountID, "groupA", "oidc_token")
		svc := newService(t, &db.Client{
			ServiceAccounts:  mockServiceAccounts,
			Namespaces:       mockNamespaces,
			AuditEventOutbox: mockAuditOutbox,
		}, mockJWTKeyManager)

		// More than the limit of 2 of each.
		for i := 0; i < 3; i++ {
			require.Error(t, login(svc, goodToken), "lookup error %d", i+1)
			require.Error(t, login(svc, expiredToken), "expired token %d", i+1)
		}
		for i := 0; i < 3; i++ {
			require.Error(t, login(svc, outageToken), "issuer outage %d", i+1)
		}
		require.NoError(t, login(svc, goodToken))
	})
}

func TestCreateClientCredentialsToken(t *testing.T) {
	serviceAccountID := "12345678-1234-1234-1234-123456789012"
	serviceAccountGID := gid.ToGlobalID(types.ServiceAccountModelType, serviceAccountID)
	serviceAccountTRN := trn.TypeServiceAccount.Build("group-123/test-sa")
	clientSecret := "test-secret"
	resourcePath := "group-123/test-sa"

	// Create a service account with client credentials enabled
	saWithClientCreds := &models.ServiceAccount{
		Metadata: models.ResourceMetadata{
			ID:  serviceAccountID,
			TRN: trn.TypeServiceAccount.Build(resourcePath),
		},
		Name:    "test-sa",
		GroupID: "group-123",
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte(clientSecret), bcrypt.DefaultCost)
	saWithClientCreds.ClientSecretHash = ptr.String(string(hash))

	saWithoutClientCreds := &models.ServiceAccount{
		Metadata: models.ResourceMetadata{
			ID:  serviceAccountID,
			TRN: trn.TypeServiceAccount.Build(resourcePath),
		},
		Name:    "test-sa-no-client-creds",
		GroupID: "group-123",
	}

	tests := []struct {
		name           string
		input          *CreateClientCredentialsTokenInput
		serviceAccount *models.ServiceAccount
		useTRN         bool
		expectErrCode  terrs.CodeType
	}{
		{
			name: "successful token creation with GID",
			input: &CreateClientCredentialsTokenInput{
				ClientID:     serviceAccountGID,
				ClientSecret: clientSecret,
			},
			serviceAccount: saWithClientCreds,
		},
		{
			name: "successful token creation with TRN",
			input: &CreateClientCredentialsTokenInput{
				ClientID:     serviceAccountTRN,
				ClientSecret: clientSecret,
			},
			serviceAccount: saWithClientCreds,
			useTRN:         true,
		},
		{
			name: "empty client ID",
			input: &CreateClientCredentialsTokenInput{
				ClientID:     "",
				ClientSecret: clientSecret,
			},
			expectErrCode: terrs.EUnauthorized,
		},
		{
			name: "empty client secret",
			input: &CreateClientCredentialsTokenInput{
				ClientID:     serviceAccountGID,
				ClientSecret: "",
			},
			expectErrCode: terrs.EUnauthorized,
		},
		{
			name: "service account not found",
			input: &CreateClientCredentialsTokenInput{
				ClientID:     serviceAccountGID,
				ClientSecret: clientSecret,
			},
			serviceAccount: nil,
			expectErrCode:  terrs.EUnauthorized,
		},
		{
			name: "client credentials not enabled",
			input: &CreateClientCredentialsTokenInput{
				ClientID:     serviceAccountGID,
				ClientSecret: clientSecret,
			},
			serviceAccount: saWithoutClientCreds,
			expectErrCode:  terrs.EUnauthorized,
		},
		{
			name: "invalid client secret",
			input: &CreateClientCredentialsTokenInput{
				ClientID:     serviceAccountGID,
				ClientSecret: "wrong-secret",
			},
			serviceAccount: saWithClientCreds,
			expectErrCode:  terrs.EUnauthorized,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx := t.Context()

			mockServiceAccounts := db.NewMockServiceAccounts(t)
			mockJWTKeyManager := sign.NewMockJWTKeyManager(t)

			if test.input.ClientID != "" && test.input.ClientSecret != "" {
				if test.useTRN {
					mockServiceAccounts.On("GetServiceAccountByTRN", mock.Anything, serviceAccountTRN).
						Return(test.serviceAccount, nil)
				} else {
					mockServiceAccounts.On("GetServiceAccountByID", mock.Anything, serviceAccountID).
						Return(test.serviceAccount, nil)
				}
			}

			if test.expectErrCode == "" {
				mockJWTKeyManager.On("GenerateToken", mock.Anything, mock.Anything).
					Return([]byte("test-token"), nil)
			}

			mockNamespaces := db.NewMockNamespaces(t)
			mockAuditOutbox := db.NewMockAuditEventOutbox(t)

			if test.expectErrCode == "" {
				expectLoginAuditEvent(t, mockNamespaces, mockAuditOutbox, serviceAccountID, "group-123", "client_secret")
			}

			testLogger, _ := logger.NewForTest()
			dbClient := &db.Client{
				ServiceAccounts:  mockServiceAccounts,
				Namespaces:       mockNamespaces,
				AuditEventOutbox: mockAuditOutbox,
			}

			service := &service{
				logger:             testLogger,
				dbClient:           dbClient,
				jwtKeyManager:      mockJWTKeyManager,
				failedLoginLimiter: newDisabledFailedLoginLimiter(t),
			}

			response, err := service.CreateClientCredentialsToken(ctx, test.input)

			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, terrs.ErrorCode(err))
				return
			}

			require.NoError(t, err)
			assert.NotEmpty(t, response.Token)
			assert.Equal(t, int32(serviceAccountLoginDuration.Seconds()), response.ExpiresIn)
		})
	}
}

func TestCreateClientCredentialsTokenFailedLoginLimit(t *testing.T) {
	serviceAccountID := "12345678-1234-1234-1234-123456789012"
	serviceAccountGID := gid.ToGlobalID(types.ServiceAccountModelType, serviceAccountID)
	serviceAccountTRN := trn.TypeServiceAccount.Build("group-123/test-sa")
	clientSecret := "test-secret"

	serviceAccount := &models.ServiceAccount{
		Metadata: models.ResourceMetadata{ID: serviceAccountID, TRN: serviceAccountTRN},
		Name:     "test-sa",
		GroupID:  "group-123",
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(clientSecret), bcrypt.MinCost)
	require.NoError(t, err)
	serviceAccount.ClientSecretHash = ptr.String(string(hash))

	newService := func(t *testing.T, dbClient *db.Client, jwtKeyManager sign.JWTKeyManager) *service {
		testLogger, _ := logger.NewForTest()
		failedLoginLimiter, err := ratelimit.NewFailedLoginLimiter(&config.Config{
			FailedLoginCredentialsRateLimitCapacity:   2,
			FailedLoginCredentialsRateLimitRefillRate: 1.0 / 60,
			FailedLoginOIDCRateLimitCapacity:          2,
			FailedLoginOIDCRateLimitRefillRate:        1.0 / 60,
			FailedLoginIPRateLimitCapacity:            20,
			FailedLoginIPRateLimitRefillRate:          1.0 / 30,
		}, memory.New(t.Context()), testLogger)
		require.NoError(t, err)
		return &service{
			logger:             testLogger,
			dbClient:           dbClient,
			jwtKeyManager:      jwtKeyManager,
			failedLoginLimiter: failedLoginLimiter,
		}
	}

	t.Run("blocks after failed attempts, even with the right secret", func(t *testing.T) {
		mockServiceAccounts := db.NewMockServiceAccounts(t)
		mockServiceAccounts.On("GetServiceAccountByID", mock.Anything, serviceAccountID).Return(serviceAccount, nil)
		mockServiceAccounts.On("GetServiceAccountByTRN", mock.Anything, serviceAccountTRN).Return(serviceAccount, nil)
		// The mock fails the test if a token is generated for the blocked attempt.
		svc := newService(t, &db.Client{ServiceAccounts: mockServiceAccounts}, sign.NewMockJWTKeyManager(t))

		attempts := []CreateClientCredentialsTokenInput{
			{ClientID: serviceAccountGID, ClientSecret: "wrong"},
			// The TRN counts against the same service account as the global ID.
			{ClientID: serviceAccountTRN, ClientSecret: "wrong"},
			{ClientID: serviceAccountGID, ClientSecret: clientSecret},
		}
		for _, input := range attempts {
			_, err := svc.CreateClientCredentialsToken(t.Context(), &input)
			assert.Equal(t, errFailedCreateClientCredentialsToken, err)
		}
	})

	t.Run("failures from another IP don't block the owner", func(t *testing.T) {
		mockServiceAccounts := db.NewMockServiceAccounts(t)
		mockServiceAccounts.On("GetServiceAccountByID", mock.Anything, serviceAccountID).Return(serviceAccount, nil)
		mockJWTKeyManager := sign.NewMockJWTKeyManager(t)
		mockJWTKeyManager.On("GenerateToken", mock.Anything, mock.Anything).Return([]byte("test-token"), nil).Once()
		mockNamespaces := db.NewMockNamespaces(t)
		mockAuditOutbox := db.NewMockAuditEventOutbox(t)
		expectLoginAuditEvent(t, mockNamespaces, mockAuditOutbox, serviceAccountID, "group-123", "client_secret")

		svc := newService(t, &db.Client{
			ServiceAccounts:  mockServiceAccounts,
			Namespaces:       mockNamespaces,
			AuditEventOutbox: mockAuditOutbox,
		}, mockJWTKeyManager)
		attacker := auth.WithClientIP(t.Context(), "10.0.0.1")
		owner := auth.WithClientIP(t.Context(), "10.0.0.2")

		for i := 0; i < 3; i++ {
			_, err := svc.CreateClientCredentialsToken(attacker,
				&CreateClientCredentialsTokenInput{ClientID: serviceAccountGID, ClientSecret: "wrong"})
			assert.Equal(t, errFailedCreateClientCredentialsToken, err)
		}
		_, err := svc.CreateClientCredentialsToken(owner,
			&CreateClientCredentialsTokenInput{ClientID: serviceAccountGID, ClientSecret: clientSecret})
		require.NoError(t, err)
	})

	t.Run("client secret failures don't use up the IP's limit", func(t *testing.T) {
		mockServiceAccounts := db.NewMockServiceAccounts(t)
		mockServiceAccounts.On("GetServiceAccountByTRN", mock.Anything, mock.Anything).Return(nil, nil)
		mockServiceAccounts.On("GetServiceAccountByID", mock.Anything, serviceAccountID).Return(serviceAccount, nil)
		mockJWTKeyManager := sign.NewMockJWTKeyManager(t)
		mockJWTKeyManager.On("GenerateToken", mock.Anything, mock.Anything).Return([]byte("test-token"), nil).Once()
		mockNamespaces := db.NewMockNamespaces(t)
		mockAuditOutbox := db.NewMockAuditEventOutbox(t)
		expectLoginAuditEvent(t, mockNamespaces, mockAuditOutbox, serviceAccountID, "group-123", "client_secret")

		svc := newService(t, &db.Client{
			ServiceAccounts:  mockServiceAccounts,
			Namespaces:       mockNamespaces,
			AuditEventOutbox: mockAuditOutbox,
		}, mockJWTKeyManager)
		ctx := auth.WithClientIP(t.Context(), "10.0.0.1")

		// More failures from one IP, across client IDs, than the IP limit of 20 allows.
		for i := 0; i < 25; i++ {
			_, err := svc.CreateClientCredentialsToken(ctx, &CreateClientCredentialsTokenInput{
				ClientID: trn.TypeServiceAccount.Build(fmt.Sprintf("group-123/missing-%d", i)), ClientSecret: "wrong",
			})
			assert.Equal(t, errFailedCreateClientCredentialsToken, err)
		}

		_, err := svc.CreateClientCredentialsToken(ctx,
			&CreateClientCredentialsTokenInput{ClientID: serviceAccountGID, ClientSecret: clientSecret})
		require.NoError(t, err)
	})

	t.Run("disabled client credentials count", func(t *testing.T) {
		disabled := *serviceAccount
		disabled.ClientSecretHash = nil
		mockServiceAccounts := db.NewMockServiceAccounts(t)
		mockServiceAccounts.On("GetServiceAccountByID", mock.Anything, serviceAccountID).Return(&disabled, nil).Times(3)
		mockServiceAccounts.On("GetServiceAccountByID", mock.Anything, serviceAccountID).Return(serviceAccount, nil).Once()
		// The mock fails the test if a token is generated for the blocked attempt.
		svc := newService(t, &db.Client{ServiceAccounts: mockServiceAccounts}, sign.NewMockJWTKeyManager(t))

		for i := 0; i < 2; i++ {
			_, err := svc.CreateClientCredentialsToken(t.Context(),
				&CreateClientCredentialsTokenInput{ClientID: serviceAccountGID, ClientSecret: clientSecret})
			assert.Equal(t, errFailedCreateClientCredentialsToken, err)
		}
		// Blocked, even once the credentials are enabled.
		for i := 0; i < 2; i++ {
			_, err := svc.CreateClientCredentialsToken(t.Context(),
				&CreateClientCredentialsTokenInput{ClientID: serviceAccountGID, ClientSecret: clientSecret})
			assert.Equal(t, errFailedCreateClientCredentialsToken, err)
		}
	})

	t.Run("blocks unknown client IDs the same way", func(t *testing.T) {
		mockServiceAccounts := db.NewMockServiceAccounts(t)
		mockServiceAccounts.On("GetServiceAccountByTRN", mock.Anything, serviceAccountTRN).Return(nil, nil).Times(3)
		svc := newService(t, &db.Client{ServiceAccounts: mockServiceAccounts}, sign.NewMockJWTKeyManager(t))

		for i := 0; i < 3; i++ {
			_, err := svc.CreateClientCredentialsToken(t.Context(),
				&CreateClientCredentialsTokenInput{ClientID: serviceAccountTRN, ClientSecret: "wrong"})
			assert.Equal(t, errFailedCreateClientCredentialsToken, err)
		}
	})

	t.Run("successful logins do not count", func(t *testing.T) {
		mockServiceAccounts := db.NewMockServiceAccounts(t)
		mockServiceAccounts.On("GetServiceAccountByID", mock.Anything, serviceAccountID).Return(serviceAccount, nil)
		mockJWTKeyManager := sign.NewMockJWTKeyManager(t)
		mockJWTKeyManager.On("GenerateToken", mock.Anything, mock.Anything).Return([]byte("test-token"), nil)
		mockNamespaces := db.NewMockNamespaces(t)
		mockAuditOutbox := db.NewMockAuditEventOutbox(t)
		expectLoginAuditEvent(t, mockNamespaces, mockAuditOutbox, serviceAccountID, "group-123", "client_secret")

		svc := newService(t, &db.Client{
			ServiceAccounts:  mockServiceAccounts,
			Namespaces:       mockNamespaces,
			AuditEventOutbox: mockAuditOutbox,
		}, mockJWTKeyManager)

		for i := 0; i < 3; i++ {
			_, err := svc.CreateClientCredentialsToken(t.Context(),
				&CreateClientCredentialsTokenInput{ClientID: serviceAccountGID, ClientSecret: clientSecret})
			require.NoError(t, err, "login %d", i+1)
		}
	})
}

func TestCreateClientCredentialsTokenFailsWhenLoginIsNotAudited(t *testing.T) {
	serviceAccount := &models.ServiceAccount{
		Metadata: models.ResourceMetadata{ID: "12345678-1234-1234-1234-123456789012", TRN: trn.TypeServiceAccount.Build("group-123/test-sa")},
		Name:     "test-sa",
	}
	hash, err := bcrypt.GenerateFromPassword([]byte("test-secret"), bcrypt.MinCost)
	require.NoError(t, err)
	serviceAccount.ClientSecretHash = ptr.String(string(hash))

	mockServiceAccounts := db.NewMockServiceAccounts(t)
	mockServiceAccounts.On("GetServiceAccountByID", mock.Anything, serviceAccount.Metadata.ID).Return(serviceAccount, nil)

	mockJWTKeyManager := sign.NewMockJWTKeyManager(t)
	mockJWTKeyManager.On("GenerateToken", mock.Anything, mock.Anything).Return([]byte("test-token"), nil)

	// The audit write fails, so no token is returned.
	mockNamespaces := db.NewMockNamespaces(t)
	mockNamespaces.On("GetNamespaceLineage", mock.Anything, "group-123").Return(nil, errors.New("db down"))

	testLogger, _ := logger.NewForTest()
	service := &service{
		logger: testLogger,
		dbClient: &db.Client{
			ServiceAccounts: mockServiceAccounts,
			Namespaces:      mockNamespaces,
		},
		jwtKeyManager:      mockJWTKeyManager,
		failedLoginLimiter: newDisabledFailedLoginLimiter(t),
	}

	response, err := service.CreateClientCredentialsToken(t.Context(), &CreateClientCredentialsTokenInput{
		ClientID:     gid.ToGlobalID(types.ServiceAccountModelType, serviceAccount.Metadata.ID),
		ClientSecret: "test-secret",
	})
	require.Error(t, err)
	assert.Nil(t, response)
}

// expectLoginAuditEvent expects a login to record its service_account.login audit event in the group's log, with
// the service account as the actor authenticated by authMethod.
func expectLoginAuditEvent(
	t *testing.T,
	mockNamespaces *db.MockNamespaces,
	mockAuditOutbox *db.MockAuditEventOutbox,
	serviceAccountID string,
	groupPath string,
	authMethod string,
) {
	t.Helper()

	groupID := "8c1f6a2e-3b4d-4e5f-9a6b-7c8d9e0f1a2b"

	mockNamespaces.On("GetNamespaceLineage", mock.Anything, groupPath).
		Return([]db.NamespaceRef{{ID: "namespace-1", Path: groupPath, GroupID: &groupID}}, nil)

	mockAuditOutbox.On("CreateOutboxEvent", mock.Anything, mock.MatchedBy(func(event *db.AuditOutboxEvent) bool {
		var payload struct {
			Action string `json:"action"`
			Actor  struct {
				Type string `json:"type"`
				ID   string `json:"id"`
				Auth struct {
					Method string `json:"method"`
				} `json:"auth"`
			} `json:"actor"`
		}
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return false
		}
		return payload.Action == "service_account.login" &&
			event.RootGroupID != nil && *event.RootGroupID == groupID &&
			payload.Actor.Type == "service_account" && payload.Actor.ID == serviceAccountID &&
			payload.Actor.Auth.Method == authMethod
	})).Return(&db.AuditOutboxEvent{}, nil)
}

func TestResetClientCredentials(t *testing.T) {
	serviceAccountID := "12345678-1234-1234-1234-123456789012"
	groupID := "group-123"
	resourcePath := groupID + "/test-sa"

	saWithClientCreds := &models.ServiceAccount{
		Metadata: models.ResourceMetadata{
			ID:      serviceAccountID,
			TRN:     trn.TypeServiceAccount.Build(resourcePath),
			Version: 1,
		},
		Name:             "test-sa",
		GroupID:          groupID,
		ClientSecretHash: ptr.String("existing-hash"),
	}

	saWithoutClientCreds := &models.ServiceAccount{
		Metadata: models.ResourceMetadata{
			ID:  serviceAccountID,
			TRN: trn.TypeServiceAccount.Build(resourcePath),
		},
		Name:    "test-sa-no-client-creds",
		GroupID: groupID,
	}

	tests := []struct {
		name          string
		input         *ResetClientCredentialsInput
		setupMocks    func(*serviceAccountMocks)
		expectErrCode terrs.CodeType
	}{
		{
			name: "successful reset",
			input: &ResetClientCredentialsInput{
				ID: serviceAccountID,
			},
			setupMocks: func(m *serviceAccountMocks) {
				m.serviceAccounts.On("GetServiceAccountByID", mock.Anything, serviceAccountID).Return(saWithClientCreds, nil)
				m.caller.On("RequirePermission", mock.Anything, models.UpdateServiceAccountPermission, mock.Anything).Return(nil)
				m.caller.On("IsAdminModeActivated", mock.Anything).Return(false)
				m.namespaceMemberships.On("GetNamespaceMemberships", mock.Anything, &db.GetNamespaceMembershipsInput{
					Filter: &db.NamespaceMembershipFilter{
						ServiceAccountID: &serviceAccountID,
					},
				}).Return(&db.NamespaceMembershipResult{
					PageInfo: &pagination.PageInfo{TotalCount: pagination.StaticCount(0)},
				}, nil)
				m.serviceAccounts.On("UpdateServiceAccount", mock.Anything, mock.Anything).Return(saWithClientCreds, nil)
				m.transactions.On("BeginTx", mock.Anything).Return(serviceAccountTestUserContext(t), nil)
				m.transactions.On("RollbackTx", mock.Anything).Return(nil)
				m.transactions.On("CommitTx", mock.Anything).Return(nil)
			},
		},
		{
			name: "service account not found",
			input: &ResetClientCredentialsInput{
				ID: serviceAccountID,
			},
			setupMocks: func(m *serviceAccountMocks) {
				m.serviceAccounts.On("GetServiceAccountByID", mock.Anything, serviceAccountID).Return(nil, nil)
			},
			expectErrCode: terrs.ENotFound,
		},
		{
			name: "permission denied",
			input: &ResetClientCredentialsInput{
				ID: serviceAccountID,
			},
			setupMocks: func(m *serviceAccountMocks) {
				m.serviceAccounts.On("GetServiceAccountByID", mock.Anything, serviceAccountID).Return(saWithClientCreds, nil)
				m.caller.On("RequirePermission", mock.Anything, models.UpdateServiceAccountPermission, mock.Anything).
					Return(terrs.New("forbidden", terrs.WithErrorCode(terrs.EForbidden)))
			},
			expectErrCode: terrs.EForbidden,
		},
		{
			name: "non-owner cannot reset with memberships",
			input: &ResetClientCredentialsInput{
				ID: serviceAccountID,
			},
			setupMocks: func(m *serviceAccountMocks) {
				m.serviceAccounts.On("GetServiceAccountByID", mock.Anything, serviceAccountID).Return(saWithClientCreds, nil)
				m.caller.On("RequirePermission", mock.Anything, models.UpdateServiceAccountPermission, mock.Anything).Return(nil)
				m.caller.On("IsAdminModeActivated", mock.Anything).Return(false)
				m.namespaceMemberships.On("GetNamespaceMemberships", mock.Anything, &db.GetNamespaceMembershipsInput{
					Filter: &db.NamespaceMembershipFilter{
						ServiceAccountID: &serviceAccountID,
					},
				}).Return(&db.NamespaceMembershipResult{
					NamespaceMemberships: []models.NamespaceMembership{
						{Namespace: models.MembershipNamespace{Path: "other-group"}},
					},
					PageInfo: &pagination.PageInfo{TotalCount: pagination.StaticCount(1)},
				}, nil)
				m.caller.On("RequirePermission", mock.Anything, models.UpdateNamespaceMembershipPermission, mock.Anything).
					Return(terrs.New("forbidden", terrs.WithErrorCode(terrs.EForbidden)))
			},
			expectErrCode: terrs.EForbidden,
		},
		{
			name: "client credentials not enabled",
			input: &ResetClientCredentialsInput{
				ID: serviceAccountID,
			},
			setupMocks: func(m *serviceAccountMocks) {
				m.serviceAccounts.On("GetServiceAccountByID", mock.Anything, serviceAccountID).Return(saWithoutClientCreds, nil)
				m.caller.On("RequirePermission", mock.Anything, models.UpdateServiceAccountPermission, mock.Anything).Return(nil)
				m.caller.On("IsAdminModeActivated", mock.Anything).Return(false)
				m.namespaceMemberships.On("GetNamespaceMemberships", mock.Anything, &db.GetNamespaceMembershipsInput{
					Filter: &db.NamespaceMembershipFilter{
						ServiceAccountID: &serviceAccountID,
					},
				}).Return(&db.NamespaceMembershipResult{
					PageInfo: &pagination.PageInfo{TotalCount: pagination.StaticCount(0)},
				}, nil)
			},
			expectErrCode: terrs.EInvalid,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			m := newServiceAccountMocks(t)
			test.setupMocks(m)

			dbClient := m.dbClient()
			rec := audittest.Stub(t, dbClient)

			testLogger, _ := logger.NewForTest()
			service := &service{
				logger:                  testLogger,
				dbClient:                dbClient,
				secretMaxExpirationDays: 90,
			}

			response, err := service.ResetClientCredentials(auth.WithCaller(t.Context(), m.caller), test.input)

			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, terrs.ErrorCode(err))
				assert.Empty(t, rec.Actions())
				return
			}

			require.NoError(t, err)
			assert.NotNil(t, response.ServiceAccount)
			assert.NotNil(t, response.ClientSecret)

			event := rec.Event(audit.ActionServiceAccountClientCredentialsReset)
			require.NotNil(t, event)
			var details audit.ExpiryDetails
			require.NoError(t, json.Unmarshal(event.Details, &details))
			assert.NotEmpty(t, details.ExpiresAt)
			// The reset has no activity event.
			assert.Empty(t, rec.ActivityEvents())
		})
	}
}

func createKeyPair(t *testing.T) keyPair {
	rsaPrivKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}

	privKey, err := jwk.FromRaw(rsaPrivKey)
	if err != nil {
		t.Fatal(err)
	}

	pubKey, err := jwk.FromRaw(rsaPrivKey.PublicKey)
	if err != nil {
		t.Fatal(err)
	}

	if err := jwk.AssignKeyID(pubKey); err != nil {
		t.Fatal(err)
	}

	return keyPair{priv: privKey, pub: pubKey}
}

func createJWT(t *testing.T, key jwk.Key, keyID string, issuer string, sub string, exp time.Time) []byte {
	token := jwt.New()

	_ = token.Set(jwt.ExpirationKey, exp.Unix())
	_ = token.Set(jwt.SubjectKey, sub)
	_ = token.Set(jwt.AudienceKey, "tharsis")
	if issuer != "" {
		_ = token.Set(jwt.IssuerKey, issuer)
	}

	hdrs := jws.NewHeaders()
	_ = hdrs.Set(jws.TypeKey, "JWT")
	_ = hdrs.Set(jws.KeyIDKey, keyID)

	signed, err := jwt.Sign(token, jwt.WithKey(jwa.RS256, key, jws.WithProtectedHeaders(hdrs)))
	if err != nil {
		t.Fatal(err)
	}

	return signed
}

// mockCallerActor returns a valid user actor for mock caller GetActor stubs.
func mockCallerActor() models.Actor {
	return models.NewUserActor("9c8b7a6d-5e4f-3a2b-1c0d-9e8f7a6b5c4d")
}

func FuzzExtractClaimsFromToken(f *testing.F) {
	f.Add([]byte(`{"iss":"https://issuer.example","sub":"subject","aud":["a","b"],"exp":1700000000,"nbf":1600000000,"iat":1600000000,"jti":"id-1","custom":{"nested":[1,true,null]}}`))
	f.Add([]byte(`{"aud":"single"}`))
	f.Add([]byte(`{}`))
	f.Add([]byte(`{"exp":1e30}`))
	f.Add([]byte(`{"exp":-1}`))
	f.Add([]byte(`{"custom":"value"}`))
	f.Add([]byte(`eyJhbGciOiJub25lIn0.eyJpc3MiOiJodHRwczovL2lzc3Vlci5leGFtcGxlIn0.`))
	f.Add([]byte(`not a token`))

	f.Fuzz(func(t *testing.T, payload []byte) {
		token, err := jwt.Parse(payload, jwt.WithVerify(false), jwt.WithValidate(false))
		if err != nil {
			t.Skip()
		}

		privateClaims := maps.Clone(token.PrivateClaims())

		claimsJSON, err := extractClaimsFromToken(token)
		require.NoError(t, err)

		// The token itself must not be modified.
		assert.Equal(t, privateClaims, token.PrivateClaims())

		decoder := json.NewDecoder(bytes.NewReader([]byte(claimsJSON)))
		decoder.UseNumber()
		claims := map[string]any{}
		require.NoError(t, decoder.Decode(&claims))

		for k := range privateClaims {
			assert.Contains(t, claims, k)
		}

		for key, expected := range map[string]string{
			"iss": token.Issuer(),
			"sub": token.Subject(),
			"jti": token.JwtID(),
		} {
			if expected != "" {
				assert.Equal(t, expected, claims[key])
			}
		}

		if aud := token.Audience(); len(aud) > 0 {
			actual, ok := claims["aud"].([]any)
			require.True(t, ok)
			require.Len(t, actual, len(aud))
			for i := range aud {
				assert.Equal(t, aud[i], actual[i])
			}
		}

		if exp := token.Expiration(); !exp.IsZero() {
			assert.Equal(t, json.Number(strconv.FormatInt(exp.Unix(), 10)), claims["exp"])
		}
	})
}

// newDisabledFailedLoginLimiter allows every login and runs its credential check.
func newDisabledFailedLoginLimiter(t *testing.T) ratelimit.FailedLoginLimiter {
	limiter := ratelimit.NewMockFailedLoginLimiter(t)
	limiter.On("Do", mock.Anything, mock.Anything, mock.Anything).
		Return(func(_ context.Context, _ ratelimit.LoginKey, fn func() error) error { return fn() }).Maybe()
	return limiter
}

// A caller with no access to a resource gets the caller's denial for a missing ID and for an existing
// one, so the response does not say which IDs exist.
func TestServiceAccountIDMethodsMissingMatchesDenied(t *testing.T) {
	const serviceAccountID = "sa-1"

	existing := &models.ServiceAccount{
		Metadata: models.ResourceMetadata{ID: serviceAccountID},
		GroupID:  "group-1",
	}

	tests := []struct {
		name string
		call func(ctx context.Context, svc *service) error
	}{
		{
			name: "GetServiceAccountByID",
			call: func(ctx context.Context, svc *service) error {
				_, err := svc.GetServiceAccountByID(ctx, serviceAccountID)

				return err
			},
		},
		{
			name: "UpdateServiceAccount",
			call: func(ctx context.Context, svc *service) error {
				_, err := svc.UpdateServiceAccount(ctx, &UpdateServiceAccountInput{ID: serviceAccountID})

				return err
			},
		},
		{
			name: "DeleteServiceAccount",
			call: func(ctx context.Context, svc *service) error {
				return svc.DeleteServiceAccount(ctx, &DeleteServiceAccountInput{ID: serviceAccountID})
			},
		},
		{
			name: "ResetClientCredentials",
			call: func(ctx context.Context, svc *service) error {
				_, err := svc.ResetClientCredentials(ctx, &ResetClientCredentialsInput{ID: serviceAccountID})

				return err
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			run := func(exists bool) error {
				mockServiceAccounts := db.NewMockServiceAccounts(t)
				mockAuthorizer := auth.NewMockAuthorizer(t)
				mockMonitor := maintenance.NewMockMonitor(t)

				mockMonitor.On("InMaintenanceMode", mock.Anything).Return(false, nil).Maybe()

				var found *models.ServiceAccount
				if exists {
					found = existing
				}

				mockServiceAccounts.On("GetServiceAccountByID", mock.Anything, serviceAccountID).Return(found, nil)

				caller := auth.NewUserCaller(&models.User{Username: "no-access"}, mockAuthorizer, nil, mockMonitor, nil)
				denied := caller.UnauthorizedError(t.Context(), false)
				mockAuthorizer.On("RequireAccess", mock.Anything, mock.Anything, mock.Anything).Return(denied).Maybe()
				mockAuthorizer.On("RequireAccessToInheritableResource", mock.Anything, mock.Anything, mock.Anything).Return(denied).Maybe()

				svc := &service{dbClient: &db.Client{ServiceAccounts: mockServiceAccounts}}

				return test.call(auth.WithCaller(t.Context(), caller), svc)
			}

			missingErr := run(false)
			deniedErr := run(true)

			require.Error(t, missingErr)
			require.Error(t, deniedErr)
			assert.Equal(t, terrs.ENotFound, terrs.ErrorCode(missingErr))
			assert.Equal(t, terrs.ErrorCode(deniedErr), terrs.ErrorCode(missingErr))
			assert.Equal(t, deniedErr.Error(), missingErr.Error())
		})
	}
}
