package vcs

import (
	"archive/tar"
	"compress/gzip"
	context "context"
	"encoding/json"
	"fmt"
	"io"
	http "net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aws/smithy-go/ptr"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	mock "github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/asynctask"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit/audittest"
	runvariables "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/run/variables"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/limits"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/maintenance"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	mtypes "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models/types"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/run"
	types "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/vcs/types"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/workspace"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/pagination"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

const (
	// Used for ResourceMetadata.ID by several test resources.
	resourceUUID = "0e8408de-a2ff-4194-8481-d0bbb0874037"

	// vcsTestProviderUUID is the ID of the VCS provider a test workspace link targets.
	vcsTestProviderUUID = "0193a1b2-0000-7000-8000-000000000001"

	tharsisURL          = "https://tharsis.domain"
	vcsOAuthCallbackURL = "https://tharsis.domain/v1/vcs/auth/callback"
)

var (
	sampleProviderURL = url.URL{Scheme: "http", Host: "example.com:8080", Path: "/some/instance"}
	sampleTagRegex    = "\\d+.\\d+$"

	groupPath = "a/resource"

	// Random commit IDs for testing processingWebhook logic.
	sampleBeforeCommit = "64b317c5bcfc637cca23b25f38501571f2a02b21"
	sampleAfterCommit  = "64b317c5bcfc637cca80b25f38501571f2a02b21"

	// OAuth token fields for a vcs provider.
	sampleOAuthAccessToken                    = "an-access-token"
	sampleOAuthRefreshToken                   = "a-refresh-token"
	sampleOAuthAccessTokenExpirationTimestamp = time.Now()
)

func TestGetVCSProviderByID(t *testing.T) {
	sampleProvider := &models.VCSProvider{
		Metadata: models.ResourceMetadata{
			ID: resourceUUID,
		},
		Name: "expected-name",
	}

	testCases := []struct {
		caller            auth.Caller
		expectedProvider  *models.VCSProvider
		name              string
		inputID           string
		expectedErrorCode errors.CodeType
	}{
		{
			name:             "positive: with caller; expect a vcs provider",
			inputID:          resourceUUID,
			caller:           &auth.SystemCaller{},
			expectedProvider: sampleProvider,
		},
		{
			name:              "negative: with caller, no such provider; expect the caller's denial",
			inputID:           resourceUUID,
			caller:            &auth.SystemCaller{},
			expectedErrorCode: errors.ENotFound,
		},
		{
			name:              "negative: without caller; expect error EUnauthorized",
			inputID:           resourceUUID,
			expectedErrorCode: errors.EUnauthorized,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx := auth.WithCaller(context.Background(), test.caller)

			mockVCSProviders := db.MockVCSProviders{}
			mockVCSProviders.Test(t)

			// VCSProvider mocks.
			mockVCSProviders.On("GetProviderByID", mock.Anything, test.inputID).Return(test.expectedProvider, nil)

			dbClient := &db.Client{
				VCSProviders: &mockVCSProviders,
			}

			logger, _ := logger.NewForTest()
			service := newService(logger, dbClient, nil, nil, nil, nil, nil, nil, "", 0)

			provider, err := service.GetVCSProviderByID(ctx, test.inputID)
			if test.expectedErrorCode != "" {
				assert.Equal(t, test.expectedErrorCode, errors.ErrorCode(err))
			} else if err != nil {
				t.Fatal(err)
			} else {
				assert.Equal(t, test.expectedProvider, provider)
			}
		})
	}
}

func TestGetVCSProviders(t *testing.T) {
	sampleProvider := models.VCSProvider{
		Metadata: models.ResourceMetadata{
			ID: resourceUUID,
		},
		Name: "sample-vcs-provider",
	}

	// a sample DB result object.
	sampleResult := &db.VCSProvidersResult{
		PageInfo: &pagination.PageInfo{
			TotalCount:      pagination.StaticCount(1),
			HasNextPage:     false,
			HasPreviousPage: false,
		},
		VCSProviders: []models.VCSProvider{sampleProvider},
	}

	testCases := []struct {
		name              string
		input             *GetVCSProvidersInput
		dbInput           *db.GetVCSProvidersInput
		expectedResult    *db.VCSProvidersResult
		caller            auth.Caller
		expectedErrorCode errors.CodeType
	}{
		{
			name:  "positive: nearly empty input and with caller; expect result object",
			input: &GetVCSProvidersInput{},
			dbInput: &db.GetVCSProvidersInput{
				Filter: &db.VCSProviderFilter{
					NamespacePaths: []string{""},
				},
			},
			caller:         &auth.SystemCaller{},
			expectedResult: sampleResult,
		},
		{
			name: "negative: search for provider that doesn't exist; expect empty result object",
			input: &GetVCSProvidersInput{
				Search: ptr.String("non-existent-provider"),
			},
			dbInput: &db.GetVCSProvidersInput{
				Filter: &db.VCSProviderFilter{
					Search:         ptr.String("non-existent-provider"),
					NamespacePaths: []string{""},
				},
			},
			caller:         &auth.SystemCaller{},
			expectedResult: &db.VCSProvidersResult{},
		},
		{
			name:              "negative: without caller; expect error EUnauthorized",
			expectedErrorCode: errors.EUnauthorized,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx := auth.WithCaller(context.Background(), test.caller)

			mockVCSProviders := db.MockVCSProviders{}
			mockVCSProviders.Test(t)

			// VCSProvider mocks.
			mockVCSProviders.On("GetProviders", mock.Anything, test.dbInput).Return(test.expectedResult, nil)

			dbClient := &db.Client{
				VCSProviders: &mockVCSProviders,
			}

			logger, _ := logger.NewForTest()
			service := newService(logger, dbClient, nil, nil, nil, nil, nil, nil, "", 0)

			result, err := service.GetVCSProviders(ctx, test.input)
			if test.expectedErrorCode != "" {
				assert.Equal(t, test.expectedErrorCode, errors.ErrorCode(err))
			} else if err != nil {
				t.Fatal(err)
			} else if test.expectedResult != nil {
				assert.NotNil(t, test.expectedResult, result)
				assert.Equal(t, test.expectedResult, result)
			}
		})
	}
}

// TestGetVCSProvidersByIDs_FiltersInaccessible verifies that providers the caller cannot view are
// left out of the result instead of failing the whole batch.
func TestGetVCSProvidersByIDs_FiltersInaccessible(t *testing.T) {
	visible := models.VCSProvider{
		Metadata: models.ResourceMetadata{ID: uuid.NewString(), TRN: trn.TypeVCSProvider.Build("group-a/provider-1")},
	}
	hidden := models.VCSProvider{
		Metadata: models.ResourceMetadata{ID: uuid.NewString(), TRN: trn.TypeVCSProvider.Build("group-b/provider-2")},
	}

	tests := []struct {
		name string
		// The batched check covering every group first, then, only if it is denied, one per
		// distinct group path in order of first appearance.
		accessResults []error
		expectResult  []models.VCSProvider
		expectErrCode errors.CodeType
	}{
		{
			name:          "a single check covers every group when all are visible",
			accessResults: []error{nil},
			expectResult:  []models.VCSProvider{visible, hidden},
		},
		{
			name: "providers the caller cannot view are left out",
			accessResults: []error{
				errors.New("forbidden", errors.WithErrorCode(errors.EForbidden)),
				nil,
				errors.New("forbidden", errors.WithErrorCode(errors.EForbidden)),
			},
			expectResult: []models.VCSProvider{visible},
		},
		{
			name: "a namespace the caller cannot see is treated as denied",
			accessResults: []error{
				errors.New("not found", errors.WithErrorCode(errors.ENotFound)),
				nil,
				errors.New("not found", errors.WithErrorCode(errors.ENotFound)),
			},
			expectResult: []models.VCSProvider{visible},
		},
		{
			name:          "an error other than access denied fails the request",
			accessResults: []error{errors.New("db down", errors.WithErrorCode(errors.EInternal))},
			expectErrCode: errors.EInternal,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			mockCaller := auth.NewMockCaller(t)
			for _, accessErr := range test.accessResults {
				mockCaller.On("RequireAccessToInheritableResource", mock.Anything, mock.Anything, mock.Anything).
					Return(accessErr).Once()
			}

			mockVCSProviders := db.NewMockVCSProviders(t)
			mockVCSProviders.On("GetProviders", mock.Anything, mock.Anything).
				Return(&db.VCSProvidersResult{VCSProviders: []models.VCSProvider{visible, hidden}}, nil)

			logger, _ := logger.NewForTest()
			service := newService(logger, &db.Client{VCSProviders: mockVCSProviders}, nil, nil, nil, nil, nil, nil, "", 0)

			providers, err := service.GetVCSProvidersByIDs(auth.WithCaller(context.Background(), mockCaller),
				[]string{visible.Metadata.ID, hidden.Metadata.ID})

			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err))
				return
			}

			require.NoError(t, err)
			assert.Equal(t, test.expectResult, providers)
		})
	}
}

func TestGetVCSProvidersByIDs(t *testing.T) {
	sampleProvider := models.VCSProvider{
		Metadata: models.ResourceMetadata{
			ID:  resourceUUID,
			TRN: trn.TypeVCSProvider.Build("some-group/expected-name"),
		},
		Name: "expected-name",
	}

	// a sample DB result object.
	sampleResult := &db.VCSProvidersResult{
		PageInfo: &pagination.PageInfo{
			TotalCount:      pagination.StaticCount(1),
			HasNextPage:     false,
			HasPreviousPage: false,
		},
		VCSProviders: []models.VCSProvider{sampleProvider},
	}

	testCases := []struct {
		caller               auth.Caller
		dbInput              *db.GetVCSProvidersInput
		name                 string
		expectedErrorCode    errors.CodeType
		expectedProviderList []models.VCSProvider
		inputIDList          []string
	}{
		{
			name:        "positive: with caller; expect a vcs provider list",
			inputIDList: []string{resourceUUID},
			dbInput: &db.GetVCSProvidersInput{
				Filter: &db.VCSProviderFilter{
					VCSProviderIDs: []string{resourceUUID},
				},
			},
			caller:               &auth.SystemCaller{},
			expectedProviderList: []models.VCSProvider{sampleProvider},
		},
		{
			name:              "negative: without caller; expect error EUnauthorized",
			expectedErrorCode: errors.EUnauthorized,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx := auth.WithCaller(context.Background(), test.caller)

			mockVCSProviders := db.MockVCSProviders{}
			mockVCSProviders.Test(t)

			// VCSProvider mocks.
			mockVCSProviders.On("GetProviders", mock.Anything, test.dbInput).Return(sampleResult, nil)

			dbClient := &db.Client{
				VCSProviders: &mockVCSProviders,
			}

			logger, _ := logger.NewForTest()
			service := newService(logger, dbClient, nil, nil, nil, nil, nil, nil, "", 0)

			providerList, err := service.GetVCSProvidersByIDs(ctx, test.inputIDList)
			if test.expectedErrorCode != "" {
				assert.Equal(t, test.expectedErrorCode, errors.ErrorCode(err))
			} else if err != nil {
				t.Fatal(err)
			} else {
				assert.Equal(t, test.expectedProviderList, providerList)
			}
		})
	}
}

func TestGetVCSEventByID(t *testing.T) {
	sampleEvent := &models.VCSEvent{
		Metadata: models.ResourceMetadata{
			ID:  "event-1",
			TRN: trn.TypeVCSEvent.Build("event-gid-1"),
		},
		WorkspaceID: "workspace-1",
	}

	type testCase struct {
		name            string
		authError       error
		event           *models.VCSEvent
		expectErrorCode errors.CodeType
	}

	testCases := []testCase{
		{
			name:  "successfully get event by id",
			event: sampleEvent,
		},
		{
			name:            "event not found",
			expectErrorCode: errors.ENotFound,
		},
		{
			name: "subject is not authorized to view event",
			event: &models.VCSEvent{
				Metadata:    sampleEvent.Metadata,
				WorkspaceID: sampleEvent.WorkspaceID,
				Type:        sampleEvent.Type,
			},
			authError:       errors.New("Forbidden", errors.WithErrorCode(errors.EForbidden)),
			expectErrorCode: errors.EForbidden,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx := t.Context()

			mockCaller := auth.NewMockCaller(t)
			mockCaller.On("UnauthorizedError", mock.Anything, false).Return(errors.New("not found", errors.WithErrorCode(errors.ENotFound))).Maybe()
			mockVCSEvents := db.NewMockVCSEvents(t)

			mockVCSEvents.On("GetEventByID", mock.Anything, sampleEvent.Metadata.ID).Return(test.event, nil)

			if test.event != nil {
				mockCaller.On("RequirePermission", mock.Anything, models.ViewVCSProviderPermission, mock.Anything).Return(test.authError)
			}

			dbClient := &db.Client{
				VCSEvents: mockVCSEvents,
			}

			service := &service{
				dbClient: dbClient,
			}

			actualEvent, err := service.GetVCSEventByID(auth.WithCaller(ctx, mockCaller), sampleEvent.Metadata.ID)

			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				return
			}

			require.NoError(t, err)
			assert.Equal(t, test.event, actualEvent)
		})
	}
}

func TestCreateVCSProvider(t *testing.T) {
	sampleOAuthState, err := uuid.NewRandom()
	assert.Nil(t, err)

	testCases := []struct {
		caller                auth.Caller
		input                 *CreateVCSProviderInput
		toCreate              *models.VCSProvider
		buildAuthCodeURLInput *types.BuildOAuthAuthorizationURLInput
		expectedProvider      *models.VCSProvider
		name                  string
		expectedErrorCode     errors.CodeType
		limit                 int
		injectProviders       int32
		exceedsLimit          bool
	}{
		{
			name:   "positive: GitLab provider with URL, manual; expect provider created with values",
			caller: &auth.SystemCaller{},
			input: &CreateVCSProviderInput{
				Name:               "a-sample-gitlab-provider",
				Description:        "",
				GroupID:            "group-id",
				OAuthClientID:      "a-sample-client-id",
				OAuthClientSecret:  "a-sample-client-secret",
				Type:               models.GitLabProviderType,
				URL:                ptr.String(sampleProviderURL.String()),
				AutoCreateWebhooks: false,
			},
			buildAuthCodeURLInput: &types.BuildOAuthAuthorizationURLInput{
				ProviderURL:        sampleProviderURL,
				OAuthClientID:      "a-sample-client-id",
				OAuthState:         sampleOAuthState.String(),
				RedirectURL:        oAuthCallBackEndpoint,
				UseReadWriteScopes: false,
			},
			toCreate: &models.VCSProvider{
				Name:               "a-sample-gitlab-provider",
				Description:        "",
				GroupID:            "group-id",
				OAuthClientID:      "a-sample-client-id",
				OAuthClientSecret:  "a-sample-client-secret",
				OAuthState:         ptr.String(sampleOAuthState.String()),
				Type:               models.GitLabProviderType,
				URL:                sampleProviderURL,
				CreatedBy:          mockCallerActor().WithSubject("system"),
				AutoCreateWebhooks: false,
			},
			expectedProvider: &models.VCSProvider{
				Metadata: models.ResourceMetadata{
					ID:  resourceUUID,
					TRN: trn.TypeVCSProvider.Build("a/resource/path"),
				},
				Name:               "a-sample-gitlab-provider",
				Description:        "",
				GroupID:            "group-id",
				OAuthClientID:      "a-sample-client-id",
				OAuthClientSecret:  "a-sample-client-secret",
				OAuthState:         ptr.String(sampleOAuthState.String()),
				Type:               models.GitLabProviderType,
				URL:                sampleProviderURL,
				CreatedBy:          mockCallerActor().WithSubject("sample@sample-email"),
				AutoCreateWebhooks: false,
			},
			limit:           5,
			injectProviders: 5,
		},
		{
			name:   "positive: GitHub provider, no URL, manual; expect provider created with defaults",
			caller: &auth.SystemCaller{},
			input: &CreateVCSProviderInput{
				Name:               "a-sample-github-provider",
				Description:        "",
				GroupID:            "group-id",
				OAuthClientID:      "a-sample-client-id",
				OAuthClientSecret:  "a-sample-client-secret",
				Type:               models.GitHubProviderType,
				AutoCreateWebhooks: false,
			},
			toCreate: &models.VCSProvider{
				Name:               "a-sample-github-provider",
				Description:        "",
				GroupID:            "group-id",
				OAuthClientID:      "a-sample-client-id",
				OAuthClientSecret:  "a-sample-client-secret",
				OAuthState:         ptr.String(sampleOAuthState.String()),
				URL:                sampleProviderURL,
				CreatedBy:          mockCallerActor().WithSubject("system"),
				Type:               models.GitHubProviderType,
				AutoCreateWebhooks: false,
			},
			buildAuthCodeURLInput: &types.BuildOAuthAuthorizationURLInput{
				ProviderURL:        sampleProviderURL,
				OAuthClientID:      "a-sample-client-id",
				OAuthState:         sampleOAuthState.String(),
				RedirectURL:        oAuthCallBackEndpoint,
				UseReadWriteScopes: false,
			},
			expectedProvider: &models.VCSProvider{
				Metadata: models.ResourceMetadata{
					ID:  resourceUUID,
					TRN: trn.TypeVCSProvider.Build("a/resource/path"),
				},
				Name:               "a-sample-github-provider",
				Description:        "",
				GroupID:            "group-id",
				OAuthClientID:      "a-sample-client-id",
				OAuthClientSecret:  "a-sample-client-secret",
				OAuthState:         ptr.String(sampleOAuthState.String()),
				Type:               models.GitHubProviderType,
				URL:                sampleProviderURL,
				CreatedBy:          mockCallerActor().WithSubject("system"),
				AutoCreateWebhooks: false,
			},
			limit:           5,
			injectProviders: 5,
		},
		{
			name:   "negative: unsupported provider type; expect error EInvalid",
			caller: &auth.SystemCaller{},
			input: &CreateVCSProviderInput{
				Name:               "an-unsupported-provider",
				Description:        "",
				GroupID:            "group-id",
				OAuthClientID:      "a-sample-client-id",
				OAuthClientSecret:  "a-sample-client-secret",
				Type:               "unsupported",
				AutoCreateWebhooks: true,
			},
			expectedErrorCode: errors.EInvalid,
		},
		{
			name:   "negative: not a valid URL; expect error EInvalid",
			caller: &auth.SystemCaller{},
			input: &CreateVCSProviderInput{
				Type: models.GitHubProviderType,
				URL:  ptr.String("not-valid"),
			},
			expectedErrorCode: errors.EInvalid,
		},
		{
			name:              "negative: without caller; expect error EUnauthorized",
			input:             &CreateVCSProviderInput{},
			expectedErrorCode: errors.EUnauthorized,
		},
		{
			name:   "negative - exceeds limit",
			caller: &auth.SystemCaller{},
			input: &CreateVCSProviderInput{
				Name:               "a-sample-gitlab-provider",
				Description:        "",
				GroupID:            "group-id",
				OAuthClientID:      "a-sample-client-id",
				OAuthClientSecret:  "a-sample-client-secret",
				Type:               models.GitLabProviderType,
				URL:                ptr.String(sampleProviderURL.String()),
				AutoCreateWebhooks: false,
			},
			buildAuthCodeURLInput: &types.BuildOAuthAuthorizationURLInput{
				ProviderURL:        sampleProviderURL,
				OAuthClientID:      "a-sample-client-id",
				OAuthState:         sampleOAuthState.String(),
				RedirectURL:        oAuthCallBackEndpoint,
				UseReadWriteScopes: false,
			},
			toCreate: &models.VCSProvider{
				Name:               "a-sample-gitlab-provider",
				Description:        "",
				GroupID:            "group-id",
				OAuthClientID:      "a-sample-client-id",
				OAuthClientSecret:  "a-sample-client-secret",
				OAuthState:         ptr.String(sampleOAuthState.String()),
				Type:               models.GitLabProviderType,
				URL:                sampleProviderURL,
				CreatedBy:          mockCallerActor().WithSubject("system"),
				AutoCreateWebhooks: false,
			},
			expectedProvider: &models.VCSProvider{
				Metadata: models.ResourceMetadata{
					ID:  resourceUUID,
					TRN: trn.TypeVCSProvider.Build("a/resource/path"),
				},
				Name:               "a-sample-gitlab-provider",
				Description:        "",
				GroupID:            "group-id",
				OAuthClientID:      "a-sample-client-id",
				OAuthClientSecret:  "a-sample-client-secret",
				OAuthState:         ptr.String(sampleOAuthState.String()),
				Type:               models.GitLabProviderType,
				URL:                sampleProviderURL,
				CreatedBy:          mockCallerActor().WithSubject("sample@sample-email"),
				AutoCreateWebhooks: false,
			},
			limit:             5,
			injectProviders:   6,
			exceedsLimit:      true,
			expectedErrorCode: errors.EInvalid,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx := auth.WithCaller(context.Background(), test.caller)

			mockProviders := MockProvider{}
			mockVCSProviders := db.MockVCSProviders{}
			mockTransactions := db.MockTransactions{}

			mockProviders.Test(t)
			mockVCSProviders.Test(t)
			mockTransactions.Test(t)
			mockResourceLimits := db.NewMockResourceLimits(t)

			mockProviders.On("DefaultURL").Return(sampleProviderURL)
			mockProviders.On("BuildOAuthAuthorizationURL", mock.Anything).Return("https://redirect-url", nil)

			// A user caller in the transaction, so the audit write also writes the activity event.
			mockTransactions.On("BeginTx", mock.Anything).Return(auth.WithCaller(ctx, vcsTestUserCaller()), nil)
			mockTransactions.On("RollbackTx", mock.Anything).Return(nil)

			if (test.expectedErrorCode == "") || test.exceedsLimit {
				mockVCSProviders.On("CreateProvider", mock.Anything, test.toCreate).Return(test.expectedProvider, nil)

				mockTransactions.On("CommitTx", mock.Anything).Return(nil)
			}

			// Called inside transaction to check resource limits.
			if test.limit > 0 {
				mockVCSProviders.On("GetProviders", mock.Anything, mock.Anything).Return(&db.GetVCSProvidersInput{
					Filter: &db.VCSProviderFilter{
						// empty
					},
					PaginationOptions: &pagination.Options{
						First: ptr.Int32(0),
					},
				}).Return(func(ctx context.Context, input *db.GetVCSProvidersInput) *db.VCSProvidersResult {
					_ = ctx
					_ = input

					return &db.VCSProvidersResult{
						PageInfo: &pagination.PageInfo{
							TotalCount: pagination.StaticCount(test.injectProviders),
						},
					}
				}, nil)

				mockResourceLimits.On("GetResourceLimit", mock.Anything, mock.Anything).
					Return(&models.ResourceLimit{Value: test.limit}, nil)
			}

			dbClient := &db.Client{
				VCSProviders:   &mockVCSProviders,
				Transactions:   &mockTransactions,
				ResourceLimits: mockResourceLimits,
			}
			rec := audittest.Stub(t, dbClient)

			logger, _ := logger.NewForTest()

			providerMap := map[models.VCSProviderType]Provider{
				models.GitLabProviderType: &mockProviders,
				models.GitHubProviderType: &mockProviders,
			}

			// Override state generator.
			stateGeneratorFunc := func() (uuid.UUID, error) {
				return sampleOAuthState, nil
			}

			service := newService(logger, dbClient, limits.NewLimitChecker(dbClient), providerMap, nil, nil, nil, stateGeneratorFunc, "", 0)

			response, err := service.CreateVCSProvider(ctx, test.input)
			if test.expectedErrorCode != "" {
				assert.Equal(t, test.expectedErrorCode, errors.ErrorCode(err))
				assert.Empty(t, rec.Actions())
			} else if err != nil {
				t.Fatal(err)
			} else {
				assert.NotNil(t, response)
				assert.Equal(t, test.expectedProvider, response.VCSProvider)

				require.Equal(t, []audit.Action{audit.ActionVCSProviderCreate}, rec.Actions())
				event := rec.Event(audit.ActionVCSProviderCreate)
				assert.Equal(t, []audit.Target{{
					Type:      trn.TypeVCSProvider,
					ID:        resourceUUID,
					Name:      test.expectedProvider.Name,
					GroupPath: "a/resource",
				}}, event.Targets)
				assert.JSONEq(t, `{"type":"`+string(test.input.Type)+`","url":"http://example.com:8080/some/instance"}`, string(event.Details))
				vcsTestAssertActivity(t, rec, models.ActionCreate, models.TargetVCSProvider, resourceUUID, "a/resource")
			}
		})
	}
}

func TestUpdateVCSProvider(t *testing.T) {
	testCases := []struct {
		caller            auth.Caller
		input             *UpdateVCSProviderInput
		name              string
		expectedErrorCode errors.CodeType
	}{
		{
			name:   "positive: update description; expect updated provider",
			caller: &auth.SystemCaller{},
			input: &UpdateVCSProviderInput{
				&models.VCSProvider{
					Metadata: models.ResourceMetadata{
						ID:  resourceUUID,
						TRN: trn.TypeVCSProvider.Build("a/resource/path"),
					},
					Name:               "a-sample-github-provider",
					Description:        "this-is-the-new-description",
					GroupID:            "group-id",
					OAuthClientID:      "a-sample-client-id",
					OAuthClientSecret:  "a-sample-client-secret",
					OAuthState:         ptr.String("sample-state"),
					Type:               models.GitHubProviderType,
					URL:                sampleProviderURL,
					CreatedBy:          models.Actor{Subject: "sample@sample-email"},
					AutoCreateWebhooks: true,
				},
			},
		},
		{
			name:              "negative: without caller; expect error EUnauthorized",
			input:             &UpdateVCSProviderInput{},
			expectedErrorCode: errors.EUnauthorized,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx := auth.WithCaller(context.Background(), test.caller)

			mockVCSProviders := db.MockVCSProviders{}
			mockTransactions := db.MockTransactions{}

			mockVCSProviders.Test(t)
			mockTransactions.Test(t)

			mockVCSProviders.On("UpdateProvider", mock.Anything, test.input.Provider).Return(test.input.Provider, nil)
			if test.input.Provider != nil {
				previous := *test.input.Provider
				previous.Description = "the-old-description"
				mockVCSProviders.On("GetProviderByID", mock.Anything, test.input.Provider.Metadata.ID).Return(&previous, nil)
			}

			// A user caller in the transaction, so the audit write also writes the activity event.
			mockTransactions.On("BeginTx", mock.Anything).Return(auth.WithCaller(ctx, vcsTestUserCaller()), nil)
			mockTransactions.On("RollbackTx", mock.Anything).Return(nil)
			mockTransactions.On("CommitTx", mock.Anything).Return(nil)

			dbClient := &db.Client{
				VCSProviders: &mockVCSProviders,
				Transactions: &mockTransactions,
			}
			rec := audittest.Stub(t, dbClient)

			logger, _ := logger.NewForTest()

			service := newService(logger, dbClient, nil, nil, nil, nil, nil, nil, "", 0)

			provider, err := service.UpdateVCSProvider(ctx, test.input)
			if test.expectedErrorCode != "" {
				assert.Equal(t, test.expectedErrorCode, errors.ErrorCode(err))
				assert.Empty(t, rec.Actions())
			} else if err != nil {
				t.Fatal(err)
			} else {
				assert.NotNil(t, provider)
				assert.Equal(t, test.input.Provider, provider)

				require.Equal(t, []audit.Action{audit.ActionVCSProviderUpdate}, rec.Actions())
				assert.JSONEq(t, `{"changed_fields":["description"]}`, string(rec.Event(audit.ActionVCSProviderUpdate).Details))
				vcsTestAssertActivity(t, rec, models.ActionUpdate, models.TargetVCSProvider, resourceUUID, "a/resource")
			}
		})
	}
}

func TestDeleteVCSProvider(t *testing.T) {
	sampleOAuthState, err := uuid.NewRandom()
	assert.Nil(t, err)

	sampleAutomaticProvider := &models.VCSProvider{
		Name: "some-provider",
		Metadata: models.ResourceMetadata{
			ID:      resourceUUID,
			Version: 1,
			TRN:     trn.TypeVCSProvider.Build(groupPath + "/some-provider"),
		},
		URL:                sampleProviderURL,
		OAuthClientID:      "a-sample-client-id",
		OAuthClientSecret:  "a-sample-client-secret",
		OAuthState:         ptr.String(sampleOAuthState.String()),
		OAuthAccessToken:   &sampleOAuthAccessToken, // GitHub only supports AccessToken.
		Type:               models.GitHubProviderType,
		GroupID:            "group-id",
		AutoCreateWebhooks: true, // Automatically configured.
	}

	sampleManualProvider := &models.VCSProvider{
		Name: "some-provider",
		Metadata: models.ResourceMetadata{
			ID:      resourceUUID,
			Version: 1,
			TRN:     trn.TypeVCSProvider.Build(groupPath + "/some-provider"),
		},
		URL:                sampleProviderURL,
		OAuthClientID:      "a-sample-client-id",
		OAuthClientSecret:  "a-sample-client-secret",
		OAuthState:         ptr.String(sampleOAuthState.String()),
		OAuthAccessToken:   &sampleOAuthAccessToken,
		Type:               models.GitHubProviderType,
		GroupID:            "group-id",
		AutoCreateWebhooks: false, // Manually configured.
	}

	testCases := []struct {
		caller             auth.Caller
		input              *DeleteVCSProviderInput
		deleteWebhookInput *types.DeleteWebhookInput
		name               string
		expectedErrorCode  errors.CodeType
		links              []models.WorkspaceVCSProviderLink
	}{
		{
			name:   "positive: provider is not linked to any workspaces; expect no errors",
			caller: &auth.SystemCaller{},
			input: &DeleteVCSProviderInput{
				Provider: sampleAutomaticProvider,
			},
			links: []models.WorkspaceVCSProviderLink{},
		},
		{
			name:   "positive: provider is linked to workspaces(s), automatically configured, force option is used; expect no errors",
			caller: &auth.SystemCaller{},
			input: &DeleteVCSProviderInput{
				Provider: sampleAutomaticProvider,
				Force:    true,
			},
			deleteWebhookInput: &types.DeleteWebhookInput{
				ProviderURL:    sampleProviderURL,
				AccessToken:    "an-access-token",
				RepositoryPath: "owner/repository",
				WebhookID:      "webhook-id",
			},
			links: []models.WorkspaceVCSProviderLink{
				{
					RepositoryPath: "owner/repository",
					WebhookID:      "webhook-id",
				},
			},
		},
		{
			name:   "positive: provider is linked to workspaces(s), manually configured and force option is used; expect no errors",
			caller: &auth.SystemCaller{},
			input: &DeleteVCSProviderInput{
				Provider: sampleManualProvider,
				Force:    true,
			},
			links: []models.WorkspaceVCSProviderLink{
				{},
			},
		},
		{
			name:   "negative: provider is linked to workspace(s) and force option is not used; expect error EConflict",
			caller: &auth.SystemCaller{},
			input: &DeleteVCSProviderInput{
				Provider: sampleAutomaticProvider,
			},
			links: []models.WorkspaceVCSProviderLink{
				{},
			},
			expectedErrorCode: errors.EConflict,
		},
		{
			name: "negative: without caller; expect error EUnauthorized",
			input: &DeleteVCSProviderInput{
				Provider: sampleAutomaticProvider,
			},
			expectedErrorCode: errors.EUnauthorized,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx := auth.WithCaller(context.Background(), test.caller)

			mockProviders := MockProvider{}
			mockVCSProviders := db.MockVCSProviders{}
			mockTransactions := db.MockTransactions{}
			mockWorkspaceVCSProviderLinks := db.MockWorkspaceVCSProviderLinks{}

			mockProviders.Test(t)
			mockVCSProviders.Test(t)
			mockTransactions.Test(t)
			mockWorkspaceVCSProviderLinks.Test(t)

			createAccessTokenInput := &types.CreateAccessTokenInput{
				ProviderURL:  test.input.Provider.URL,
				ClientID:     test.input.Provider.OAuthClientID,
				ClientSecret: test.input.Provider.OAuthClientSecret,
				RedirectURI:  vcsOAuthCallbackURL,
			}

			createAccessTokenPayload := &types.AccessTokenPayload{AccessToken: "an-access-token"}

			mockProviders.On("CreateAccessToken", mock.Anything, createAccessTokenInput).Return(createAccessTokenPayload, nil)
			mockProviders.On("DeleteWebhook", mock.Anything, test.deleteWebhookInput).Return(nil)

			mockVCSProviders.On("UpdateProvider", mock.Anything, test.input.Provider).Return(&models.VCSProvider{}, nil)
			mockVCSProviders.On("DeleteProvider", mock.Anything, test.input.Provider).Return(nil)

			mockWorkspaceVCSProviderLinks.On("GetLinksByProviderID", mock.Anything, resourceUUID).Return(test.links, nil)

			// A user caller in the transaction, so the audit write also writes the activity event.
			mockTransactions.On("BeginTx", mock.Anything).Return(auth.WithCaller(ctx, vcsTestUserCaller()), nil)
			mockTransactions.On("RollbackTx", mock.Anything).Return(nil)
			mockTransactions.On("CommitTx", mock.Anything).Return(nil)

			dbClient := &db.Client{
				VCSProviders:              &mockVCSProviders,
				WorkspaceVCSProviderLinks: &mockWorkspaceVCSProviderLinks,
				Transactions:              &mockTransactions,
			}
			rec := audittest.Stub(t, dbClient)

			providerMap := map[models.VCSProviderType]Provider{
				models.GitLabProviderType: &mockProviders,
				models.GitHubProviderType: &mockProviders,
			}

			// Override state generator.
			stateGeneratorFunc := func() (uuid.UUID, error) {
				return sampleOAuthState, nil
			}

			logger, _ := logger.NewForTest()
			service := newService(logger, dbClient, nil, providerMap, nil, nil, nil, stateGeneratorFunc, tharsisURL, 0)

			err := service.DeleteVCSProvider(ctx, test.input)
			if test.expectedErrorCode != "" {
				assert.Equal(t, test.expectedErrorCode, errors.ErrorCode(err))
				assert.Empty(t, rec.Actions())
			} else if err != nil {
				t.Fatal(err)
			} else {
				require.Equal(t, []audit.Action{audit.ActionVCSProviderDelete}, rec.Actions())
				expectDetails := `{}`
				if test.input.Force {
					expectDetails = `{"force":true}`
				}
				assert.JSONEq(t, expectDetails, string(rec.Event(audit.ActionVCSProviderDelete).Details))

				activityEvents := vcsTestAssertActivity(t, rec, models.ActionDeleteChildResource, models.TargetGroup, "group-id", groupPath)
				assert.JSONEq(t, `{"name":"some-provider","id":"`+resourceUUID+`","type":"VCS_PROVIDER"}`, string(activityEvents[0].Payload))
			}
		})
	}
}

func TestGetVCSProviderLinkByWorkspaceID(t *testing.T) {
	sampleProviderLink := &models.WorkspaceVCSProviderLink{
		Metadata: models.ResourceMetadata{
			ID: resourceUUID,
		},
	}

	testCases := []struct {
		caller            auth.Caller
		expectedLink      *models.WorkspaceVCSProviderLink
		name              string
		workspaceID       string
		expectedErrorCode errors.CodeType
	}{
		{
			name:         "positive: with caller; expect a vcs provider",
			workspaceID:  resourceUUID,
			caller:       &auth.SystemCaller{},
			expectedLink: sampleProviderLink,
		},
		{
			name:              "negative: with caller, workspace is not linked; expect ENotFound",
			workspaceID:       resourceUUID,
			caller:            &auth.SystemCaller{},
			expectedErrorCode: errors.ENotFound,
		},
		{
			name:              "negative: without caller; expect error EUnauthorized",
			workspaceID:       resourceUUID,
			expectedErrorCode: errors.EUnauthorized,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx := auth.WithCaller(context.Background(), test.caller)

			mockWorkspaceVCSProviderLinks := db.MockWorkspaceVCSProviderLinks{}
			mockWorkspaceVCSProviderLinks.Test(t)

			// VCSProvider mocks.
			mockWorkspaceVCSProviderLinks.On("GetLinkByWorkspaceID", mock.Anything, test.workspaceID).Return(test.expectedLink, nil)

			dbClient := &db.Client{
				WorkspaceVCSProviderLinks: &mockWorkspaceVCSProviderLinks,
			}

			logger, _ := logger.NewForTest()
			service := newService(logger, dbClient, nil, nil, nil, nil, nil, nil, "", 0)

			link, err := service.GetWorkspaceVCSProviderLinkByWorkspaceID(ctx, test.workspaceID)
			if test.expectedErrorCode != "" {
				assert.Equal(t, test.expectedErrorCode, errors.ErrorCode(err))
			} else if err != nil {
				t.Fatal(err)
			} else {
				assert.Equal(t, test.expectedLink, link)
			}
		})
	}
}

func TestGetWorkspaceVCSProviderLinkByID(t *testing.T) {
	sampleProviderLink := &models.WorkspaceVCSProviderLink{
		Metadata: models.ResourceMetadata{
			ID: resourceUUID,
		},
	}

	testCases := []struct {
		caller            auth.Caller
		expectedLink      *models.WorkspaceVCSProviderLink
		name              string
		inputID           string
		expectedErrorCode errors.CodeType
	}{
		{
			name:         "positive: with caller; expect a vcs provider",
			inputID:      resourceUUID,
			caller:       &auth.SystemCaller{},
			expectedLink: sampleProviderLink,
		},
		{
			name:              "negative: with caller, no such link; expect the caller's denial",
			inputID:           resourceUUID,
			caller:            &auth.SystemCaller{},
			expectedErrorCode: errors.ENotFound,
		},
		{
			name:              "negative: without caller; expect error EUnauthorized",
			inputID:           resourceUUID,
			expectedErrorCode: errors.EUnauthorized,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx := auth.WithCaller(context.Background(), test.caller)

			mockWorkspaceVCSProviderLinks := db.MockWorkspaceVCSProviderLinks{}
			mockWorkspaceVCSProviderLinks.Test(t)

			// VCSProvider mocks.
			mockWorkspaceVCSProviderLinks.On("GetLinkByID", mock.Anything, test.inputID).Return(test.expectedLink, nil)

			dbClient := &db.Client{
				WorkspaceVCSProviderLinks: &mockWorkspaceVCSProviderLinks,
			}

			logger, _ := logger.NewForTest()
			service := newService(logger, dbClient, nil, nil, nil, nil, nil, nil, "", 0)

			link, err := service.GetWorkspaceVCSProviderLinkByID(ctx, test.inputID)
			if test.expectedErrorCode != "" {
				assert.Equal(t, test.expectedErrorCode, errors.ErrorCode(err))
			} else if err != nil {
				t.Fatal(err)
			} else {
				assert.Equal(t, test.expectedLink, link)
			}
		})
	}
}

func TestCreateWorkspaceVCSProviderLink(t *testing.T) {
	sampleOAuthState, err := uuid.NewRandom()
	assert.Nil(t, err)

	sampleProjectPayload := &types.GetProjectPayload{
		DefaultBranch: "main",
	}

	sampleWebhookPayload := &types.WebhookPayload{
		WebhookID: "webhook-id",
	}

	sampleWorkspace := &models.Workspace{
		Metadata: models.ResourceMetadata{
			ID: "workspace-id",
		},
		FullPath: "full/path/to/workspace",
	}

	testCases := []struct {
		input               *CreateWorkspaceVCSProviderLinkInput
		getProjectInput     *types.GetProjectInput
		createWebhookInput  *types.CreateWebhookInput
		createdLink         *models.WorkspaceVCSProviderLink
		existingLink        *models.WorkspaceVCSProviderLink
		createLinkErr       error
		expectWebhookDelete bool
		expectedResponse    *CreateWorkspaceVCSProviderLinkResponse
		existingProvider    *models.VCSProvider
		name                string
		expectedErrorCode   errors.CodeType
	}{
		{
			name: "positive: AutoCreateWebhooks is true; expect Tharsis configures webhook, no url in response",
			input: &CreateWorkspaceVCSProviderLinkInput{
				Workspace:       sampleWorkspace,
				ProviderID:      "provider-id",
				RepositoryPath:  "owner/repository",
				Branch:          ptr.String("main"),
				ModuleDirectory: ptr.String("hidden/../path"),
				GlobPatterns:    []string{"/**/directory/*"},
				WebhookDisabled: true, // Tharsis should still configure the webhook.
			},
			getProjectInput: &types.GetProjectInput{
				ProviderURL:    sampleProviderURL,
				AccessToken:    "an-access-token",
				RepositoryPath: "owner/repository",
			},
			createWebhookInput: &types.CreateWebhookInput{
				ProviderURL:    sampleProviderURL,
				AccessToken:    "an-access-token",
				RepositoryPath: "owner/repository",
			},
			existingProvider: &models.VCSProvider{
				Metadata: models.ResourceMetadata{
					ID:  vcsTestProviderUUID,
					TRN: trn.TypeVCSEvent.Build("full/path/to/provider"),
				},
				URL:                sampleProviderURL,
				OAuthClientID:      "a-sample-client-id",
				OAuthClientSecret:  "a-sample-client-secret",
				OAuthState:         ptr.String(sampleOAuthState.String()),
				OAuthAccessToken:   &sampleOAuthAccessToken,
				Type:               models.GitHubProviderType,
				AutoCreateWebhooks: true, // Tharsis configures the Git provider.
			},
			// The webhook is created first, so the link is created with its ID.
			createdLink: &models.WorkspaceVCSProviderLink{
				Metadata: models.ResourceMetadata{
					ID: resourceUUID,
				},
				WorkspaceID:     sampleWorkspace.Metadata.ID,
				ProviderID:      "provider-id",
				RepositoryPath:  "owner/repository",
				Branch:          "main",
				CreatedBy:       models.Actor{Subject: "some@some-email"},
				WebhookID:       "webhook-id", // Only present if Tharsis configures Git provider.
				TokenHash:       new("some-token-hash"),
				ModuleDirectory: ptr.String("path"), // Should be cleaned.
				GlobPatterns:    []string{"/**/directory/*"},
				WebhookDisabled: true,
				// Other fields should remain unchanged.
			},
			expectedResponse: &CreateWorkspaceVCSProviderLinkResponse{
				Link: &models.WorkspaceVCSProviderLink{
					Metadata: models.ResourceMetadata{
						ID: resourceUUID,
					},
					WorkspaceID:     sampleWorkspace.Metadata.ID,
					ProviderID:      "provider-id",
					RepositoryPath:  "owner/repository",
					Branch:          "main",
					CreatedBy:       models.Actor{Subject: "some@some-email"},
					WebhookID:       "webhook-id", // Only present if Tharsis configures Git provider.
					TokenHash:       new("some-token-hash"),
					ModuleDirectory: ptr.String("path"), // Should be cleaned.
					GlobPatterns:    []string{"/**/directory/*"},
					WebhookDisabled: true,
					// Other fields should remain unchanged.
				},
			},
		},
		{
			name: "negative: workspace already linked; expect conflict before any webhook is created",
			input: &CreateWorkspaceVCSProviderLinkInput{
				Workspace:       sampleWorkspace,
				ProviderID:      "provider-id",
				RepositoryPath:  "owner/repository",
				Branch:          ptr.String("main"),
				ModuleDirectory: ptr.String("hidden/../path"),
				GlobPatterns:    []string{"/**/directory/*"},
				WebhookDisabled: true, // Tharsis should still configure the webhook.
			},
			getProjectInput: &types.GetProjectInput{
				ProviderURL:    sampleProviderURL,
				AccessToken:    "an-access-token",
				RepositoryPath: "owner/repository",
			},
			createWebhookInput: &types.CreateWebhookInput{
				ProviderURL:    sampleProviderURL,
				AccessToken:    "an-access-token",
				RepositoryPath: "owner/repository",
			},
			existingProvider: &models.VCSProvider{
				Metadata: models.ResourceMetadata{
					ID:  vcsTestProviderUUID,
					TRN: trn.TypeVCSEvent.Build("full/path/to/provider"),
				},
				URL:                sampleProviderURL,
				OAuthClientID:      "a-sample-client-id",
				OAuthClientSecret:  "a-sample-client-secret",
				OAuthState:         ptr.String(sampleOAuthState.String()),
				OAuthAccessToken:   &sampleOAuthAccessToken,
				Type:               models.GitHubProviderType,
				AutoCreateWebhooks: true, // Tharsis configures the Git provider.
			},
			// The webhook is created first, so the link is created with its ID.
			createdLink: &models.WorkspaceVCSProviderLink{
				Metadata: models.ResourceMetadata{
					ID: resourceUUID,
				},
				WorkspaceID:     sampleWorkspace.Metadata.ID,
				ProviderID:      "provider-id",
				RepositoryPath:  "owner/repository",
				Branch:          "main",
				CreatedBy:       models.Actor{Subject: "some@some-email"},
				WebhookID:       "webhook-id", // Only present if Tharsis configures Git provider.
				TokenHash:       new("some-token-hash"),
				ModuleDirectory: ptr.String("path"), // Should be cleaned.
				GlobPatterns:    []string{"/**/directory/*"},
				WebhookDisabled: true,
				// Other fields should remain unchanged.
			},
			existingLink:      &models.WorkspaceVCSProviderLink{Metadata: models.ResourceMetadata{ID: "existing-link"}},
			expectedErrorCode: errors.EConflict,
		},
		{
			name: "negative: link create fails after the webhook is created; expect the webhook deleted",
			input: &CreateWorkspaceVCSProviderLinkInput{
				Workspace:       sampleWorkspace,
				ProviderID:      "provider-id",
				RepositoryPath:  "owner/repository",
				Branch:          ptr.String("main"),
				ModuleDirectory: ptr.String("hidden/../path"),
				GlobPatterns:    []string{"/**/directory/*"},
				WebhookDisabled: true, // Tharsis should still configure the webhook.
			},
			getProjectInput: &types.GetProjectInput{
				ProviderURL:    sampleProviderURL,
				AccessToken:    "an-access-token",
				RepositoryPath: "owner/repository",
			},
			createWebhookInput: &types.CreateWebhookInput{
				ProviderURL:    sampleProviderURL,
				AccessToken:    "an-access-token",
				RepositoryPath: "owner/repository",
			},
			existingProvider: &models.VCSProvider{
				Metadata: models.ResourceMetadata{
					ID:  vcsTestProviderUUID,
					TRN: trn.TypeVCSEvent.Build("full/path/to/provider"),
				},
				URL:                sampleProviderURL,
				OAuthClientID:      "a-sample-client-id",
				OAuthClientSecret:  "a-sample-client-secret",
				OAuthState:         ptr.String(sampleOAuthState.String()),
				OAuthAccessToken:   &sampleOAuthAccessToken,
				Type:               models.GitHubProviderType,
				AutoCreateWebhooks: true, // Tharsis configures the Git provider.
			},
			// The webhook is created first, so the link is created with its ID.
			createdLink: &models.WorkspaceVCSProviderLink{
				Metadata: models.ResourceMetadata{
					ID: resourceUUID,
				},
				WorkspaceID:     sampleWorkspace.Metadata.ID,
				ProviderID:      "provider-id",
				RepositoryPath:  "owner/repository",
				Branch:          "main",
				CreatedBy:       models.Actor{Subject: "some@some-email"},
				WebhookID:       "webhook-id", // Only present if Tharsis configures Git provider.
				TokenHash:       new("some-token-hash"),
				ModuleDirectory: ptr.String("path"), // Should be cleaned.
				GlobPatterns:    []string{"/**/directory/*"},
				WebhookDisabled: true,
				// Other fields should remain unchanged.
			},
			createLinkErr:       errors.New("workspace is already linked with a vcs provider", errors.WithErrorCode(errors.EConflict)),
			expectWebhookDelete: true,
			expectedErrorCode:   errors.EConflict,
		},
		{
			name: "positive: valid link, no branch, AutoCreateWebhooks is false; expect webhook url in response",
			input: &CreateWorkspaceVCSProviderLinkInput{
				Workspace:       sampleWorkspace,
				ProviderID:      "provider-id",
				RepositoryPath:  "owner/repository",
				TagRegex:        &sampleTagRegex,
				WebhookDisabled: false,
				// No branch here means, Tharsis should use the default
				// branch from the projectPayload.
			},
			getProjectInput: &types.GetProjectInput{
				ProviderURL:    sampleProviderURL,
				AccessToken:    "an-access-token",
				RepositoryPath: "owner/repository",
			},
			existingProvider: &models.VCSProvider{
				Metadata: models.ResourceMetadata{
					ID:  vcsTestProviderUUID,
					TRN: trn.TypeVCSEvent.Build("full/path/to/provider"),
				},
				URL:                sampleProviderURL,
				OAuthClientID:      "a-sample-client-id",
				OAuthClientSecret:  "a-sample-client-secret",
				OAuthState:         ptr.String(sampleOAuthState.String()),
				OAuthAccessToken:   &sampleOAuthAccessToken,
				Type:               models.GitHubProviderType,
				AutoCreateWebhooks: false, // User configures the Git provider.
			},
			createdLink: &models.WorkspaceVCSProviderLink{
				Metadata: models.ResourceMetadata{
					ID: resourceUUID,
				},
				WorkspaceID:    sampleWorkspace.Metadata.ID,
				ProviderID:     "provider-id",
				RepositoryPath: "owner/repository",
				Branch:         "main", // Default branch.
				CreatedBy:      models.Actor{Subject: "some@some-email"},
				TokenHash:      new("some-token-hash"),
				TagRegex:       &sampleTagRegex,
				// Other fields should remain unchanged.
			},
			expectedResponse: &CreateWorkspaceVCSProviderLinkResponse{
				Link: &models.WorkspaceVCSProviderLink{
					Metadata: models.ResourceMetadata{
						ID: resourceUUID,
					},
					WorkspaceID:    sampleWorkspace.Metadata.ID,
					ProviderID:     "provider-id",
					RepositoryPath: "owner/repository",
					Branch:         "main",
					CreatedBy:      models.Actor{Subject: "some@some-email"},
					TokenHash:      new("some-token-hash"),
					TagRegex:       &sampleTagRegex,
				},
				WebhookURL: ptr.String("https://tharsis.domain/v1/vcs/events?token=signed-token"),
				// No token for GitHub.
			},
		},
		{
			name: "negative: vcs provider is not in the same group hierarchy; expect error EInvalid",
			input: &CreateWorkspaceVCSProviderLinkInput{
				Workspace:  sampleWorkspace,
				ProviderID: "provider-id",
			},
			existingProvider: &models.VCSProvider{
				Metadata: models.ResourceMetadata{
					ID:  "provider-id",
					TRN: trn.TypeVCSProvider.Build("some/resource/path"), // Different from workspace.
				},
			},
			expectedErrorCode: errors.EInvalid,
		},
		{
			name: "negative: OAuth flow hasn't been completed; expect error EInvalid",
			input: &CreateWorkspaceVCSProviderLinkInput{
				Workspace:  sampleWorkspace,
				ProviderID: "provider-id",
			},
			existingProvider: &models.VCSProvider{
				Metadata: models.ResourceMetadata{
					ID:  "provider-id",
					TRN: trn.TypeVCSEvent.Build("path/provider"),
				},
			},
			expectedErrorCode: errors.EInvalid,
		},
		{
			name: "negative: no such provider; expect error EInvalid",
			input: &CreateWorkspaceVCSProviderLinkInput{
				Workspace:      sampleWorkspace,
				ProviderID:     "provider-id",
				RepositoryPath: "owner/repository",
			},
			existingProvider: &models.VCSProvider{
				Metadata: models.ResourceMetadata{
					ID:  "provider-id",
					TRN: trn.TypeVCSEvent.Build("path/provider"),
				},
			},
			expectedErrorCode: errors.EInvalid,
		},
		{
			name: "negative: invalid repository path; expect error EInvalid",
			input: &CreateWorkspaceVCSProviderLinkInput{
				Workspace:      sampleWorkspace,
				ProviderID:     "provider-id",
				RepositoryPath: "owner",
			},
			existingProvider: &models.VCSProvider{
				Metadata: models.ResourceMetadata{
					ID:  "provider-id",
					TRN: trn.TypeVCSEvent.Build("path/provider"),
				},
			},
			expectedErrorCode: errors.EInvalid,
		},
		{
			name: "negative: invalid glob pattern; expect error EInvalid",
			input: &CreateWorkspaceVCSProviderLinkInput{
				Workspace:      sampleWorkspace,
				ProviderID:     "provider-id",
				RepositoryPath: "owner/repository",
				GlobPatterns:   []string{"[invalid"},
			},
			existingProvider: &models.VCSProvider{
				Metadata: models.ResourceMetadata{
					ID:  "provider-id",
					TRN: trn.TypeVCSEvent.Build("path/provider"),
				},
			},
			expectedErrorCode: errors.EInvalid,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			mockCaller := auth.MockCaller{}
			mockProviders := MockProvider{}
			mockTransactions := db.MockTransactions{}
			mockVCSProviders := db.MockVCSProviders{}

			mockWorkspaceVCSProviderLinks := db.MockWorkspaceVCSProviderLinks{}

			mockCaller.Test(t)
			mockProviders.Test(t)
			mockTransactions.Test(t)
			mockVCSProviders.Test(t)
			mockWorkspaceVCSProviderLinks.Test(t)
			mockCaller.On("GetActor").Return(mockCallerActor().WithSubject("testsubject"))
			mockCaller.On("RequirePermission", mock.Anything, models.CreateRunPermission, mock.Anything).Return(nil)
			mockCaller.On("RequireAccessToInheritableResource", mock.Anything, mtypes.VCSProviderModelType, mock.Anything).Return(nil).Maybe()
			mockCaller.On("UnauthorizedError", mock.Anything, false).Return(errors.New("not found", errors.WithErrorCode(errors.ENotFound))).Maybe()
			ctx := auth.WithCaller(context.Background(), &mockCaller)
			// The audit write can't record a mock caller, so the transaction carries a user caller.
			txCtx := auth.WithCaller(ctx, vcsTestUserCaller())

			createAccessTokenInput := &types.CreateAccessTokenInput{
				ProviderURL:  test.existingProvider.URL,
				ClientID:     test.existingProvider.OAuthClientID,
				ClientSecret: test.existingProvider.OAuthClientSecret,
				RedirectURI:  vcsOAuthCallbackURL,
			}

			createAccessTokenPayload := &types.AccessTokenPayload{AccessToken: "an-access-token"}

			mockTransactions.On("BeginTx", mock.Anything).Return(txCtx, nil)
			mockTransactions.On("RollbackTx", mock.Anything).Return(nil)
			mockTransactions.On("CommitTx", mock.Anything).Return(nil)

			mockProviders.On("CreateAccessToken", mock.Anything, createAccessTokenInput).Return(createAccessTokenPayload, nil)
			mockProviders.On("GetProject", mock.Anything, test.getProjectInput).Return(sampleProjectPayload, nil)
			mockProviders.On("CreateWebhook", mock.Anything, mock.MatchedBy(func(input *types.CreateWebhookInput) bool {
				got := *input
				validToken := strings.HasPrefix(string(got.WebhookToken), "tsv_")
				got.WebhookToken = nil

				return validToken && assert.ObjectsAreEqual(*test.createWebhookInput, got)
			})).Return(sampleWebhookPayload, nil)

			mockVCSProviders.On("GetProviderByID", mock.Anything, "provider-id").Return(test.existingProvider, nil)

			mockProviders.On("DeleteWebhook", mock.Anything, mock.Anything).Return(nil)

			mockWorkspaceVCSProviderLinks.On("GetLinkByWorkspaceID", mock.Anything, sampleWorkspace.Metadata.ID).Return(test.existingLink, nil)
			mockWorkspaceVCSProviderLinks.On("CreateLink", mock.Anything, mock.MatchedBy(func(link *models.WorkspaceVCSProviderLink) bool {
				return link.TokenNonce == nil && link.TokenHash != nil
			})).Return(test.createdLink, test.createLinkErr)

			dbClient := &db.Client{
				VCSProviders:              &mockVCSProviders,
				WorkspaceVCSProviderLinks: &mockWorkspaceVCSProviderLinks,
				Transactions:              &mockTransactions,
			}
			rec := audittest.Stub(t, dbClient)

			providerMap := map[models.VCSProviderType]Provider{
				models.GitLabProviderType: &mockProviders,
				models.GitHubProviderType: &mockProviders,
			}

			// Override state generator.
			stateGeneratorFunc := func() (uuid.UUID, error) {
				return sampleOAuthState, nil
			}

			logger, _ := logger.NewForTest()
			service := newService(logger, dbClient, nil, providerMap, nil, nil, nil, stateGeneratorFunc, tharsisURL, 0)

			response, err := service.CreateWorkspaceVCSProviderLink(ctx, test.input)
			if test.expectWebhookDelete {
				mockProviders.AssertCalled(t, "DeleteWebhook", mock.Anything, &types.DeleteWebhookInput{
					ProviderURL:    sampleProviderURL,
					AccessToken:    "an-access-token",
					RepositoryPath: "owner/repository",
					WebhookID:      sampleWebhookPayload.WebhookID,
				})
			} else {
				mockProviders.AssertNotCalled(t, "DeleteWebhook", mock.Anything, mock.Anything)
			}
			if test.expectedErrorCode != "" {
				assert.Equal(t, test.expectedErrorCode, errors.ErrorCode(err))
				assert.Empty(t, rec.Actions())
				if test.existingLink != nil {
					mockProviders.AssertNotCalled(t, "CreateWebhook", mock.Anything, mock.Anything)
				}
			} else if err != nil {
				t.Fatal(err)
			} else {
				// The webhook token is random, so check its format and swap in a fixed value for the comparison.
				if response.WebhookURL != nil {
					webhookURL, pErr := url.Parse(*response.WebhookURL)
					require.NoError(t, pErr)

					token := webhookURL.Query().Get("token")
					require.True(t, strings.HasPrefix(token, "tsv_"))
					response.WebhookURL = ptr.String(strings.Replace(*response.WebhookURL, token, "signed-token", 1))
				}

				if response.WebhookToken != nil {
					require.True(t, strings.HasPrefix(string(response.WebhookToken), "tsv_"))
					response.WebhookToken = []byte("signed-token")
				}

				assert.Equal(t, test.expectedResponse, response)

				require.Equal(t, []audit.Action{audit.ActionWorkspaceVCSProviderLinkCreate}, rec.Actions())
				event := rec.Event(audit.ActionWorkspaceVCSProviderLinkCreate)
				assert.Equal(t, sampleWorkspace.FullPath, event.NamespacePathSnapshot)
				assert.Equal(t, []audit.Target{
					{Type: trn.TypeWorkspaceVCSProviderLink, ID: resourceUUID},
					{Type: trn.TypeVCSProvider, ID: vcsTestProviderUUID, GroupPath: "full/path/to"},
				}, event.Targets)
				var details audit.VCSLinkDetails
				require.NoError(t, json.Unmarshal(event.Details, &details))
				assert.Equal(t, response.Link.WebhookDisabled, details.WebhookDisabled)
				assert.Equal(t, response.Link.RepositoryPath, details.RepositoryPath)
				assert.Equal(t, response.Link.Branch, details.Branch)
				assert.Equal(t, response.Link.GlobPatterns, details.GlobPatterns)
				// Linking writes no activity event.
				assert.Empty(t, rec.ActivityEvents())
			}
		})
	}
}

func TestUpdateWorkspaceVCSProviderLink(t *testing.T) {
	testCases := []struct {
		name              string
		caller            auth.Caller
		input             *UpdateWorkspaceVCSProviderLinkInput
		existingLink      *models.WorkspaceVCSProviderLink
		expectedLink      *models.WorkspaceVCSProviderLink
		expectedModuleDir *string
		expectedErrorCode errors.CodeType
		// expectedChangedFields are the fields the audit event names.
		expectedChangedFields string
	}{
		{
			name:   "positive: module directory is cleaned before update; expect no errors",
			caller: &auth.SystemCaller{},
			input: &UpdateWorkspaceVCSProviderLinkInput{
				Link: &models.WorkspaceVCSProviderLink{
					Metadata: models.ResourceMetadata{
						ID: resourceUUID,
					},
					TokenHash:       new("hash"),
					RepositoryPath:  "owner/repository",
					Branch:          "main",
					ModuleDirectory: ptr.String("./modules/../modules/network/"),
				},
			},
			existingLink: &models.WorkspaceVCSProviderLink{
				Metadata: models.ResourceMetadata{
					ID:  resourceUUID,
					TRN: trn.TypeWorkspaceVCSProviderLink.Build("full/path/to/workspace", "link-gid"),
				},
				RepositoryPath: "owner/repository",
				Branch:         "main",
			},
			expectedLink: &models.WorkspaceVCSProviderLink{
				Metadata: models.ResourceMetadata{
					ID: resourceUUID,
				},
				RepositoryPath:  "owner/repository",
				Branch:          "main",
				ModuleDirectory: ptr.String("modules/network"),
			},
			expectedModuleDir:     ptr.String("modules/network"),
			expectedChangedFields: `["module_directory"]`,
		},
		{
			name:   "positive: valid update input; expect no errors",
			caller: &auth.SystemCaller{},
			input: &UpdateWorkspaceVCSProviderLinkInput{
				Link: &models.WorkspaceVCSProviderLink{
					Metadata: models.ResourceMetadata{
						ID: resourceUUID,
					},
					TokenHash:      new("hash"),
					RepositoryPath: "owner/repository",
					Branch:         "main",
				},
			},
			existingLink: &models.WorkspaceVCSProviderLink{
				Metadata: models.ResourceMetadata{
					ID:  resourceUUID,
					TRN: trn.TypeWorkspaceVCSProviderLink.Build("full/path/to/workspace", "link-gid"),
				},
				TokenHash:      new("hash"),
				RepositoryPath: "owner/repository",
				Branch:         "feature/branch",
			},
			expectedLink: &models.WorkspaceVCSProviderLink{
				Metadata: models.ResourceMetadata{
					ID: resourceUUID,
				},
				TokenHash:      new("hash"),
				RepositoryPath: "owner/repository",
				Branch:         "main",
			},
			expectedChangedFields: `["branch"]`,
		},
		{
			name:   "negative: invalid glob pattern; expect error EInvalid",
			caller: &auth.SystemCaller{},
			input: &UpdateWorkspaceVCSProviderLinkInput{
				&models.WorkspaceVCSProviderLink{
					Metadata: models.ResourceMetadata{
						ID: resourceUUID,
					},
					TokenHash:      new("hash"),
					RepositoryPath: "owner/repository",
					GlobPatterns:   []string{"[invalid"},
				},
			},
			expectedErrorCode: errors.EInvalid,
		},
		{
			name:              "negative: without caller; expect error EUnauthorized",
			input:             &UpdateWorkspaceVCSProviderLinkInput{},
			expectedErrorCode: errors.EUnauthorized,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx := auth.WithCaller(context.Background(), test.caller)

			mockWorkspaceVCSProviderLinks := db.MockWorkspaceVCSProviderLinks{}
			mockTransactions := db.MockTransactions{}

			mockWorkspaceVCSProviderLinks.Test(t)
			mockTransactions.Test(t)

			mockWorkspaceVCSProviderLinks.On("UpdateLink", mock.Anything, test.input.Link).Return(test.expectedLink, nil)
			if test.existingLink != nil {
				mockWorkspaceVCSProviderLinks.On("GetLinkByID", mock.Anything, test.existingLink.Metadata.ID).Return(test.existingLink, nil)
			}

			mockTransactions.On("BeginTx", mock.Anything).Return(ctx, nil)
			mockTransactions.On("RollbackTx", mock.Anything).Return(nil)
			mockTransactions.On("CommitTx", mock.Anything).Return(nil)

			dbClient := &db.Client{
				WorkspaceVCSProviderLinks: &mockWorkspaceVCSProviderLinks,
				Transactions:              &mockTransactions,
			}
			rec := audittest.Stub(t, dbClient)

			logger, _ := logger.NewForTest()
			service := newService(logger, dbClient, nil, nil, nil, nil, nil, nil, "", 0)

			link, err := service.UpdateWorkspaceVCSProviderLink(ctx, test.input)
			if test.expectedErrorCode != "" {
				assert.Equal(t, test.expectedErrorCode, errors.ErrorCode(err))
				assert.Empty(t, rec.Actions())
			} else if err != nil {
				t.Fatal(err)
			} else {
				assert.Equal(t, test.expectedLink, link)

				require.Equal(t, []audit.Action{audit.ActionWorkspaceVCSProviderLinkUpdate}, rec.Actions())
				event := rec.Event(audit.ActionWorkspaceVCSProviderLinkUpdate)
				assert.Equal(t, "full/path/to/workspace", event.NamespacePathSnapshot)
				assert.JSONEq(t, fmt.Sprintf(`{"changed_fields":%s,"repository_path":%q,"branch":%q}`,
					test.expectedChangedFields, link.RepositoryPath, link.Branch), string(event.Details))
			}

			if test.expectedModuleDir != nil {
				assert.Equal(t, test.expectedModuleDir, test.input.Link.ModuleDirectory)
			}
		})
	}
}

func TestDeleteWorkspaceVCSProviderLink(t *testing.T) {
	sampleOAuthState, err := uuid.NewRandom()
	assert.Nil(t, err)

	testCases := []struct {
		caller             auth.Caller
		name               string
		input              *DeleteWorkspaceVCSProviderLinkInput
		deleteWebhookInput *types.DeleteWebhookInput
		deleteWebhookErr   error
		existingProvider   *models.VCSProvider
		expectedErrorCode  errors.CodeType
	}{
		{
			name:   "positive: valid input, manually configured provider; expect no errors",
			caller: &auth.SystemCaller{},
			input: &DeleteWorkspaceVCSProviderLinkInput{
				Link: &models.WorkspaceVCSProviderLink{
					Metadata: models.ResourceMetadata{
						ID:  resourceUUID,
						TRN: trn.TypeWorkspaceVCSProviderLink.Build("full/path/to/workspace", "link-gid"),
					},
					ProviderID:  "provider-id",
					WorkspaceID: "workspace-id",
				},
				Force: true,
			},
			existingProvider: &models.VCSProvider{
				AutoCreateWebhooks: false, // Manually configured provider.
			},
		},
		{
			name:   "positive: valid input, automatically configured provider; expect no errors",
			caller: &auth.SystemCaller{},
			input: &DeleteWorkspaceVCSProviderLinkInput{
				Link: &models.WorkspaceVCSProviderLink{
					Metadata: models.ResourceMetadata{
						ID:  resourceUUID,
						TRN: trn.TypeWorkspaceVCSProviderLink.Build("full/path/to/workspace", "link-gid"),
					},
					ProviderID:     "provider-id",
					WorkspaceID:    "workspace-id",
					RepositoryPath: "owner/repository",
					WebhookID:      "webhook-id",
				},
				Force: false,
			},
			deleteWebhookInput: &types.DeleteWebhookInput{
				ProviderURL:    sampleProviderURL,
				AccessToken:    "an-access-token",
				RepositoryPath: "owner/repository",
				WebhookID:      "webhook-id",
			},
			existingProvider: &models.VCSProvider{
				URL:                sampleProviderURL,
				OAuthClientID:      "a-sample-client-id",
				OAuthClientSecret:  "a-sample-client-secret",
				OAuthState:         ptr.String(sampleOAuthState.String()),
				OAuthAccessToken:   &sampleOAuthAccessToken,
				Type:               models.GitHubProviderType,
				AutoCreateWebhooks: true, // Automatically configured provider.
			},
		},
		{
			name:   "negative: the webhook fails to delete without force; expect the link kept",
			caller: &auth.SystemCaller{},
			input: &DeleteWorkspaceVCSProviderLinkInput{
				Link: &models.WorkspaceVCSProviderLink{
					Metadata: models.ResourceMetadata{
						ID:  resourceUUID,
						TRN: trn.TypeWorkspaceVCSProviderLink.Build("full/path/to/workspace", "link-gid"),
					},
					ProviderID:     "provider-id",
					WorkspaceID:    "workspace-id",
					RepositoryPath: "owner/repository",
					WebhookID:      "webhook-id",
				},
				Force: false,
			},
			deleteWebhookInput: &types.DeleteWebhookInput{
				ProviderURL:    sampleProviderURL,
				AccessToken:    "an-access-token",
				RepositoryPath: "owner/repository",
				WebhookID:      "webhook-id",
			},
			deleteWebhookErr: errors.New("provider unavailable"),
			existingProvider: &models.VCSProvider{
				URL:                sampleProviderURL,
				OAuthClientID:      "a-sample-client-id",
				OAuthClientSecret:  "a-sample-client-secret",
				OAuthState:         ptr.String(sampleOAuthState.String()),
				OAuthAccessToken:   &sampleOAuthAccessToken,
				Type:               models.GitHubProviderType,
				AutoCreateWebhooks: true, // Automatically configured provider.
			},
			expectedErrorCode: errors.EInternal,
		},
		{
			name:   "positive: the webhook fails to delete with force; expect the link deleted",
			caller: &auth.SystemCaller{},
			input: &DeleteWorkspaceVCSProviderLinkInput{
				Link: &models.WorkspaceVCSProviderLink{
					Metadata: models.ResourceMetadata{
						ID:  resourceUUID,
						TRN: trn.TypeWorkspaceVCSProviderLink.Build("full/path/to/workspace", "link-gid"),
					},
					ProviderID:     "provider-id",
					WorkspaceID:    "workspace-id",
					RepositoryPath: "owner/repository",
					WebhookID:      "webhook-id",
				},
				Force: true,
			},
			deleteWebhookInput: &types.DeleteWebhookInput{
				ProviderURL:    sampleProviderURL,
				AccessToken:    "an-access-token",
				RepositoryPath: "owner/repository",
				WebhookID:      "webhook-id",
			},
			deleteWebhookErr: errors.New("provider unavailable"),
			existingProvider: &models.VCSProvider{
				URL:                sampleProviderURL,
				OAuthClientID:      "a-sample-client-id",
				OAuthClientSecret:  "a-sample-client-secret",
				OAuthState:         ptr.String(sampleOAuthState.String()),
				OAuthAccessToken:   &sampleOAuthAccessToken,
				Type:               models.GitHubProviderType,
				AutoCreateWebhooks: true, // Automatically configured provider.
			},
		},
		{
			name:              "negative: without caller; expect error EUnauthorized",
			input:             &DeleteWorkspaceVCSProviderLinkInput{Link: &models.WorkspaceVCSProviderLink{}},
			existingProvider:  &models.VCSProvider{},
			expectedErrorCode: errors.EUnauthorized,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx := auth.WithCaller(context.Background(), test.caller)

			mockProviders := MockProvider{}
			mockVCSProviders := db.MockVCSProviders{}
			mockWorkspaceVCSProviderLinks := db.MockWorkspaceVCSProviderLinks{}

			mockProviders.Test(t)
			mockVCSProviders.Test(t)
			mockWorkspaceVCSProviderLinks.Test(t)

			createAccessTokenInput := &types.CreateAccessTokenInput{
				ProviderURL:  test.existingProvider.URL,
				ClientID:     test.existingProvider.OAuthClientID,
				ClientSecret: test.existingProvider.OAuthClientSecret,
				RedirectURI:  oAuthCallBackEndpoint,
			}

			createAccessTokenPayload := &types.AccessTokenPayload{AccessToken: "an-access-token"}

			mockProviders.On("CreateAccessToken", mock.Anything, createAccessTokenInput).Return(createAccessTokenPayload, nil)
			mockProviders.On("DeleteWebhook", mock.Anything, test.deleteWebhookInput).Return(test.deleteWebhookErr)

			mockVCSProviders.On("GetProviderByID", mock.Anything, test.input.Link.ProviderID).Return(test.existingProvider, nil)
			mockVCSProviders.On("UpdateProvider", mock.Anything, test.existingProvider).Return(&models.VCSProvider{}, nil)

			mockWorkspaceVCSProviderLinks.On("DeleteLink", mock.Anything, test.input.Link).Return(nil)

			mockTransactions := db.MockTransactions{}
			mockTransactions.Test(t)
			mockTransactions.On("BeginTx", mock.Anything).Return(ctx, nil)
			mockTransactions.On("RollbackTx", mock.Anything).Return(nil)
			mockTransactions.On("CommitTx", mock.Anything).Return(nil)

			dbClient := &db.Client{
				VCSProviders:              &mockVCSProviders,
				WorkspaceVCSProviderLinks: &mockWorkspaceVCSProviderLinks,
				Transactions:              &mockTransactions,
			}
			rec := audittest.Stub(t, dbClient)

			providerMap := map[models.VCSProviderType]Provider{
				models.GitLabProviderType: &mockProviders,
				models.GitHubProviderType: &mockProviders,
			}

			oAuthStateGenerator := func() (uuid.UUID, error) {
				return sampleOAuthState, nil
			}

			logger, _ := logger.NewForTest()
			service := newService(logger, dbClient, nil, providerMap, nil, nil, nil, oAuthStateGenerator, "", 0)

			err := service.DeleteWorkspaceVCSProviderLink(ctx, test.input)
			if test.expectedErrorCode != "" {
				assert.Equal(t, test.expectedErrorCode, errors.ErrorCode(err))
				assert.Empty(t, rec.Actions())
			} else if err != nil {
				t.Fatal(err)
			} else {
				require.Equal(t, []audit.Action{audit.ActionWorkspaceVCSProviderLinkDelete}, rec.Actions())
				event := rec.Event(audit.ActionWorkspaceVCSProviderLinkDelete)
				assert.Equal(t, "full/path/to/workspace", event.NamespacePathSnapshot)
				assert.Equal(t, []audit.Target{{Type: trn.TypeWorkspaceVCSProviderLink, ID: resourceUUID}}, event.Targets)
				expectDetails := `{}`
				if test.input.Force {
					expectDetails = `{"force":true}`
				}
				assert.JSONEq(t, expectDetails, string(event.Details))
			}
		})
	}
}

func TestCreateVCSRun(t *testing.T) {
	sampleOAuthState, err := uuid.NewRandom()
	assert.Nil(t, err)

	sampleRepositoryURL := "https://some.gitlab.instance.com/owner/repository"

	sampleWorkspace := &models.Workspace{
		Metadata: models.ResourceMetadata{
			ID: "workspace-id",
		},
		FullPath: "path/to/workspace",
	}

	sampleLink := &models.WorkspaceVCSProviderLink{
		Metadata: models.ResourceMetadata{
			ID: "link-id",
		},
		Branch:         "feature/another-branch", // API should default to this, when referenceName is nil.
		RepositoryPath: "owner/repository",
		WorkspaceID:    "workspace-id",
	}

	sampleVCSProvider := &models.VCSProvider{
		URL:               sampleProviderURL,
		OAuthClientID:     "a-sample-client-id",
		OAuthClientSecret: "a-sample-client-secret",
		OAuthState:        ptr.String(sampleOAuthState.String()),
		OAuthAccessToken:  &sampleOAuthAccessToken,
		Type:              models.GitLabProviderType,
	}

	testCases := []struct {
		caller            auth.Caller
		input             *CreateVCSRunInput
		existingLink      *models.WorkspaceVCSProviderLink
		name              string
		expectedErrorCode errors.CodeType
	}{
		{
			name:   "positive: no referenceName, not destroy; expect no errors",
			caller: &auth.SystemCaller{},
			input: &CreateVCSRunInput{
				Workspace: sampleWorkspace,
				// ReferenceName will be nil and isDestroy false.
			},
			existingLink: sampleLink,
		},
		{
			name:   "positive: referenceName, not destroy; expect no errors",
			caller: &auth.SystemCaller{},
			input: &CreateVCSRunInput{
				Workspace:     sampleWorkspace,
				ReferenceName: ptr.String("feature/branch"),
				// IsDestroy is false here.
			},
			existingLink: sampleLink,
		},
		{
			name:   "positive: referenceName, is destroy; expect no errors",
			caller: &auth.SystemCaller{},
			input: &CreateVCSRunInput{
				Workspace:     sampleWorkspace,
				ReferenceName: ptr.String("feature/branch"),
				IsDestroy:     true,
			},
			existingLink: sampleLink,
		},
		{
			name:   "positive: plan with run options; expect no errors",
			caller: &auth.SystemCaller{},
			input: &CreateVCSRunInput{
				Workspace:        sampleWorkspace,
				Speculative:      true,
				TerraformVersion: "1.5.0",
				TargetAddresses:  []string{"aws_instance.web"},
				Refresh:          ptr.Bool(false),
			},
			existingLink: sampleLink,
		},
		{
			name:   "negative: refresh only with destroy; expect error EInvalid",
			caller: &auth.SystemCaller{},
			input: &CreateVCSRunInput{
				Workspace:   sampleWorkspace,
				IsDestroy:   true,
				RefreshOnly: true,
			},
			existingLink:      sampleLink,
			expectedErrorCode: errors.EInvalid,
		},
		{
			name:   "negative: destroy run on a workspace that prevents destroy plans; expect error EForbidden",
			caller: &auth.SystemCaller{},
			input: &CreateVCSRunInput{
				Workspace: &models.Workspace{
					Metadata:           sampleWorkspace.Metadata,
					FullPath:           sampleWorkspace.FullPath,
					PreventDestroyPlan: true,
				},
				IsDestroy: true,
			},
			existingLink:      sampleLink,
			expectedErrorCode: errors.EForbidden,
		},
		{
			name:   "positive: plan on a workspace that prevents destroy plans; expect no errors",
			caller: &auth.SystemCaller{},
			input: &CreateVCSRunInput{
				Workspace: &models.Workspace{
					Metadata:           sampleWorkspace.Metadata,
					FullPath:           sampleWorkspace.FullPath,
					PreventDestroyPlan: true,
				},
				Speculative: true,
			},
			existingLink: sampleLink,
		},
		{
			name:   "negative: annotation without a value; expect error EInvalid",
			caller: &auth.SystemCaller{},
			input: &CreateVCSRunInput{
				Workspace:   sampleWorkspace,
				Annotations: []*models.RunAnnotation{{Key: "ticket"}},
			},
			existingLink:      sampleLink,
			expectedErrorCode: errors.EInvalid,
		},
		{
			name:   "negative: workspace is not linked to a VCS provider; expect error EInvalid",
			caller: &auth.SystemCaller{},
			input: &CreateVCSRunInput{
				Workspace: sampleWorkspace,
				// Other fields won't matter.
			},
			expectedErrorCode: errors.EInvalid,
			// existingLink will be nil.
		},
		{
			name:              "negative: without caller; expect error EUnauthorized",
			input:             &CreateVCSRunInput{},
			expectedErrorCode: errors.EUnauthorized,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx := auth.WithCaller(context.Background(), test.caller)

			mockProviders := MockProvider{}
			mockVCSEvents := db.MockVCSEvents{}
			mockManager := asynctask.MockManager{}
			mockVCSProviders := db.MockVCSProviders{}
			mockWorkspaceVCSProviderLinks := db.MockWorkspaceVCSProviderLinks{}

			mockProviders.Test(t)
			mockVCSEvents.Test(t)
			mockManager.Test(t)
			mockVCSProviders.Test(t)
			mockWorkspaceVCSProviderLinks.Test(t)

			referenceName := sampleLink.Branch
			if test.input.ReferenceName != nil {
				referenceName = *test.input.ReferenceName
			}

			createEventInput := &models.VCSEvent{
				SourceReferenceName: &referenceName,
				WorkspaceID:         sampleWorkspace.Metadata.ID,
				Type:                models.ManualEventType,
				Status:              models.VCSEventPending,
				RepositoryURL:       sampleRepositoryURL,
			}

			createAccessTokenInput := &types.CreateAccessTokenInput{
				ProviderURL:  sampleVCSProvider.URL,
				ClientID:     sampleVCSProvider.OAuthClientID,
				ClientSecret: sampleVCSProvider.OAuthClientSecret,
				RedirectURI:  oAuthCallBackEndpoint,
			}

			buildRepositoryURLInput := &types.BuildRepositoryURLInput{
				ProviderURL:    sampleVCSProvider.URL,
				RepositoryPath: sampleLink.RepositoryPath,
			}

			createAccessTokenPayload := &types.AccessTokenPayload{AccessToken: "an-access-token"}

			mockProviders.On("CreateAccessToken", mock.Anything, createAccessTokenInput).Return(createAccessTokenPayload, nil)
			mockProviders.On("BuildRepositoryURL", buildRepositoryURLInput).Return(sampleRepositoryURL, nil)

			mockVCSEvents.On("CreateEvent", mock.Anything, createEventInput).Return(&models.VCSEvent{}, nil)

			mockVCSProviders.On("GetProviderByID", mock.Anything, mock.Anything).Return(sampleVCSProvider, nil)
			mockVCSProviders.On("UpdateProvider", mock.Anything, sampleVCSProvider).Return(&models.VCSProvider{}, nil)

			mockWorkspaceVCSProviderLinks.On("GetLinkByWorkspaceID", mock.Anything, mock.Anything).Return(test.existingLink, nil)

			mockManager.On("StartTask", mock.Anything)

			dbClient := &db.Client{
				VCSProviders:              &mockVCSProviders,
				WorkspaceVCSProviderLinks: &mockWorkspaceVCSProviderLinks,
				VCSEvents:                 &mockVCSEvents,
			}

			providerMap := map[models.VCSProviderType]Provider{
				models.GitLabProviderType: &mockProviders,
				models.GitHubProviderType: &mockProviders,
			}

			oAuthStateGenerator := func() (uuid.UUID, error) {
				return sampleOAuthState, nil
			}

			logger, _ := logger.NewForTest()
			service := newService(logger, dbClient, nil, providerMap, nil, nil, &mockManager, oAuthStateGenerator, "", 5000)

			err := service.CreateVCSRun(ctx, test.input)
			if test.expectedErrorCode != "" {
				assert.Equal(t, test.expectedErrorCode, errors.ErrorCode(err))
				// Invalid run options are rejected before any work is queued.
				mockManager.AssertNotCalled(t, "StartTask", mock.Anything)
			} else if err != nil {
				t.Fatal(err)
			} else {
				assert.Nil(t, err)
			}
		})
	}
}

func Test_handleVCSRun(t *testing.T) {
	ctx := context.Background()

	link := &models.WorkspaceVCSProviderLink{
		Metadata:       models.ResourceMetadata{ID: "link-id"},
		RepositoryPath: "owner/repository",
		WorkspaceID:    "workspace-id",
		Branch:         "main",
	}

	vcsEvent := &models.VCSEvent{
		Metadata: models.ResourceMetadata{ID: "event-id"},
		Type:     models.ManualEventType,
	}

	createdCV := &models.ConfigurationVersion{
		Metadata: models.ResourceMetadata{ID: "cv-id"},
		Status:   models.ConfigurationUploaded,
	}

	variables := []runvariables.Variable{
		{Key: "region", Value: ptr.String("us-east-1"), Category: models.TerraformVariableCategory},
	}
	annotations := []*models.RunAnnotation{{Key: "ticket", Value: "abc123"}}
	// Annotations generated from the VCS event, which every manual run gets.
	generatedAnnotations := []*models.RunAnnotation{
		{Key: "vcs-event", Value: "manual"},
		{Key: "repository", Value: "owner/repository"},
	}

	testCases := []struct {
		name             string
		runOptions       *CreateVCSRunInput
		expectedRunInput *run.CreateRunInput
	}{
		{
			name:       "positive: default options; expect the same run input as before the options existed",
			runOptions: &CreateVCSRunInput{},
			expectedRunInput: &run.CreateRunInput{
				ConfigurationVersionID: &createdCV.Metadata.ID,
				WorkspaceID:            link.WorkspaceID,
				Speculative:            ptr.Bool(false),
				Annotations:            generatedAnnotations,
			},
		},
		{
			name: "positive: plan with every option; expect each option passed to run creation",
			runOptions: &CreateVCSRunInput{
				Speculative:      true,
				TerraformVersion: "1.5.0",
				Variables:        variables,
				TargetAddresses:  []string{"aws_instance.web"},
				Annotations:      annotations,
				Refresh:          ptr.Bool(false),
			},
			expectedRunInput: &run.CreateRunInput{
				ConfigurationVersionID: &createdCV.Metadata.ID,
				WorkspaceID:            link.WorkspaceID,
				Speculative:            ptr.Bool(true),
				TerraformVersion:       "1.5.0",
				Variables:              variables,
				TargetAddresses:        []string{"aws_instance.web"},
				Annotations:            append(append([]*models.RunAnnotation{}, annotations...), generatedAnnotations...),
				Refresh:                ptr.Bool(false),
			},
		},
		{
			name:       "positive: destroy with auto apply; expect destroy and auto apply passed to run creation",
			runOptions: &CreateVCSRunInput{IsDestroy: true, AutoApply: true},
			expectedRunInput: &run.CreateRunInput{
				ConfigurationVersionID: &createdCV.Metadata.ID,
				WorkspaceID:            link.WorkspaceID,
				Speculative:            ptr.Bool(false),
				Annotations:            generatedAnnotations,
				IsDestroy:              true,
				AutoApply:              true,
			},
		},
		{
			name:       "positive: apply with refresh only; expect refresh only passed to run creation",
			runOptions: &CreateVCSRunInput{RefreshOnly: true},
			expectedRunInput: &run.CreateRunInput{
				ConfigurationVersionID: &createdCV.Metadata.ID,
				WorkspaceID:            link.WorkspaceID,
				Speculative:            ptr.Bool(false),
				Annotations:            generatedAnnotations,
				RefreshOnly:            true,
			},
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			mockProvider := MockProvider{}
			mockRunService := run.MockService{}
			mockWorkspaceService := workspace.MockService{}

			mockProvider.Test(t)
			mockRunService.Test(t)
			mockWorkspaceService.Test(t)

			tarFile, err := createRepositoryArchive()
			require.Nil(t, err)
			defer tarFile.Close()
			defer os.Remove(tarFile.Name())

			mockProvider.On("GetArchive", mock.Anything, &types.GetArchiveInput{
				ProviderURL:    sampleProviderURL,
				AccessToken:    "an-access-token",
				RepositoryPath: link.RepositoryPath,
				Ref:            "main",
			}).Return(&http.Response{Body: io.NopCloser(tarFile)}, nil)

			mockWorkspaceService.On("CreateConfigurationVersion", mock.Anything, &workspace.CreateConfigurationVersionInput{
				WorkspaceID: link.WorkspaceID,
				Speculative: false, // Only merge request events create speculative configuration versions.
				VCSEventID:  &vcsEvent.Metadata.ID,
			}).Return(createdCV, nil)
			mockWorkspaceService.On("UploadConfigurationVersion", mock.Anything, createdCV.Metadata.ID, mock.Anything).Return(nil)
			mockWorkspaceService.On("GetConfigurationVersionByID", mock.Anything, createdCV.Metadata.ID).Return(createdCV, nil)

			mockRunService.On("CreateRun", mock.Anything, test.expectedRunInput).Return(&models.Run{}, nil)

			logger, _ := logger.NewForTest()
			s := service{
				logger:           logger,
				runService:       &mockRunService,
				workspaceService: &mockWorkspaceService,
			}

			err = s.handleVCSRun(ctx, &handleVCSRunInput{
				link:          link,
				workspace:     &models.Workspace{FullPath: "path/to/workspace"},
				vcsEvent:      vcsEvent,
				provider:      &mockProvider,
				accessToken:   "an-access-token",
				providerURL:   sampleProviderURL,
				referenceName: "main",
				runOptions:    test.runOptions,
			})
			require.Nil(t, err)

			mockRunService.AssertExpectations(t)
			mockWorkspaceService.AssertExpectations(t)
		})
	}
}

func TestProcessWebhookEvent(t *testing.T) {
	sampleRepositoryURL := "https://github.com/owner/repository"

	sampleWorkspace := &models.Workspace{
		Metadata: models.ResourceMetadata{
			ID: "workspace-id",
		},
		FullPath: "path/to/workspace",
	}

	sampleOAuthState, err := uuid.NewRandom()
	assert.Nil(t, err)

	sampleVCSProvider := &models.VCSProvider{
		Type:              models.GitHubProviderType,
		URL:               sampleProviderURL,
		OAuthClientID:     "a-sample-client-id",
		OAuthClientSecret: "a-sample-client-secret",
		OAuthState:        ptr.String(sampleOAuthState.String()),
		OAuthAccessToken:  &sampleOAuthAccessToken,
	}

	// SourceReferenceName for VCS events.
	sampleReferenceNames := []string{
		"refs/heads/main",
		"refs/tags/v0.1",
		"feature/branch",
	}

	testCases := []struct {
		link                *models.WorkspaceVCSProviderLink
		input               *ProcessWebhookEventInput
		createEventInput    *models.VCSEvent
		equivalentEventType models.VCSEventType
		name                string
		expectedErrorCode   errors.CodeType
	}{
		{
			name: "positive: valid branch push event, mostly empty link and provider setup; expect no errors",
			link: &models.WorkspaceVCSProviderLink{
				RepositoryPath:      "owner/repository",
				WorkspaceID:         "workspace-id",
				Branch:              "main", // Only allow events for main branch.
				AutoSpeculativePlan: false,
			},
			input: &ProcessWebhookEventInput{
				EventHeader: "push",                     // Corresponds to a GitHub push event.
				Before:      plumbing.ZeroHash.String(), // Represents an empty hash.
				After:       sampleAfterCommit,
				Ref:         "refs/heads/main", // Happening on the main branch.
			},
			equivalentEventType: models.BranchEventType,
			createEventInput: &models.VCSEvent{
				SourceReferenceName: &sampleReferenceNames[0],
				CommitID:            &sampleAfterCommit,
				WorkspaceID:         sampleWorkspace.Metadata.ID,
				Type:                models.BranchEventType,
				Status:              models.VCSEventPending,
				RepositoryURL:       sampleRepositoryURL,
			},
		},
		{
			name: "positive: valid branch push event, mostly empty link and provider setup; expect no errors",
			link: &models.WorkspaceVCSProviderLink{
				RepositoryPath:      "owner/repository",
				WorkspaceID:         "workspace-id",
				Branch:              "main", // Only allow events for main branch.
				AutoSpeculativePlan: false,
			},
			input: &ProcessWebhookEventInput{
				EventHeader: "push", // Corresponds to a GitHub push event.
				Before:      sampleBeforeCommit,
				After:       sampleAfterCommit,
				Ref:         "refs/heads/main", // Happening on the main branch.
			},
			equivalentEventType: models.BranchEventType,
			createEventInput: &models.VCSEvent{
				SourceReferenceName: &sampleReferenceNames[0],
				CommitID:            &sampleAfterCommit,
				WorkspaceID:         sampleWorkspace.Metadata.ID,
				Type:                models.BranchEventType,
				Status:              models.VCSEventPending,
				RepositoryURL:       sampleRepositoryURL,
			},
		},
		{
			name: "positive: valid tag event, no tag regex defined on link; expect no errors",
			link: &models.WorkspaceVCSProviderLink{
				RepositoryPath:      "owner/repository",
				WorkspaceID:         "workspace-id",
				Branch:              "main",
				AutoSpeculativePlan: false,
				// No tag regex, meaning no run.
			},
			input: &ProcessWebhookEventInput{
				EventHeader: "push", // Corresponds to a GitHub push event.
				Ref:         "refs/tags/v0.1",
				After:       sampleAfterCommit,
			},
			equivalentEventType: models.TagEventType,
			createEventInput: &models.VCSEvent{
				SourceReferenceName: &sampleReferenceNames[1],
				CommitID:            &sampleAfterCommit,
				WorkspaceID:         sampleWorkspace.Metadata.ID,
				Type:                models.TagEventType,
				Status:              models.VCSEventPending,
				RepositoryURL:       sampleRepositoryURL,
			},
		},
		{
			name: "positive: valid tag event, with tag regex defined on link; expect no errors",
			link: &models.WorkspaceVCSProviderLink{
				RepositoryPath:      "owner/repository",
				WorkspaceID:         "workspace-id",
				Branch:              "main",
				AutoSpeculativePlan: false,
				TagRegex:            &sampleTagRegex,
			},
			input: &ProcessWebhookEventInput{
				EventHeader: "push", // Corresponds to a GitHub push event.
				Ref:         "refs/tags/v0.1",
				After:       sampleAfterCommit,
			},
			equivalentEventType: models.TagEventType,
			createEventInput: &models.VCSEvent{
				SourceReferenceName: &sampleReferenceNames[1],
				CommitID:            &sampleAfterCommit,
				WorkspaceID:         sampleWorkspace.Metadata.ID,
				Type:                models.TagEventType,
				Status:              models.VCSEventPending,
				RepositoryURL:       sampleRepositoryURL,
			},
		},
		{
			name: "positive: valid PR event, auto-speculative is false on link; expect no errors",
			link: &models.WorkspaceVCSProviderLink{
				RepositoryPath:      "owner/repository",
				WorkspaceID:         "workspace-id",
				Branch:              "main",
				AutoSpeculativePlan: false, // No PR's allowed here.
				TagRegex:            &sampleTagRegex,
			},
			input: &ProcessWebhookEventInput{
				EventHeader:      "pull_request", // Corresponds to a GitHub PR event.
				SourceRepository: "owner/repository",
				SourceBranch:     "feature/branch",
				TargetBranch:     "main",
				Action:           "opened",
				HeadCommitID:     sampleAfterCommit,
			},
			equivalentEventType: models.MergeRequestEventType,
			createEventInput: &models.VCSEvent{
				SourceReferenceName: &sampleReferenceNames[2],
				CommitID:            &sampleAfterCommit,
				WorkspaceID:         sampleWorkspace.Metadata.ID,
				Type:                models.MergeRequestEventType,
				Status:              models.VCSEventPending,
				RepositoryURL:       sampleRepositoryURL,
			},
		},
		{
			name: "positive: valid PR event, auto-speculative is true on link; expect no errors",
			link: &models.WorkspaceVCSProviderLink{
				RepositoryPath:      "owner/repository",
				WorkspaceID:         "workspace-id",
				Branch:              "main",
				AutoSpeculativePlan: true, // PR's allowed here.
				TagRegex:            &sampleTagRegex,
			},
			input: &ProcessWebhookEventInput{
				EventHeader:      "pull_request", // Corresponds to a GitHub PR event.
				SourceRepository: "owner/repository",
				SourceBranch:     "feature/branch",
				TargetBranch:     "main",
				Action:           "opened",
				HeadCommitID:     sampleAfterCommit,
			},
			equivalentEventType: models.MergeRequestEventType,
			createEventInput: &models.VCSEvent{
				SourceReferenceName: &sampleReferenceNames[2],
				CommitID:            &sampleAfterCommit,
				WorkspaceID:         sampleWorkspace.Metadata.ID,
				Type:                models.MergeRequestEventType,
				Status:              models.VCSEventPending,
				RepositoryURL:       sampleRepositoryURL,
			},
		},
		{
			name: "after commit is not a full hex hash; expect an errored event",
			link: &models.WorkspaceVCSProviderLink{
				RepositoryPath: "owner/repository",
				WorkspaceID:    "workspace-id",
				Branch:         "main",
			},
			input: &ProcessWebhookEventInput{
				EventHeader: "push",
				Ref:         "refs/heads/main",
				After:       "abc123-not-a-hash",
			},
			equivalentEventType: models.BranchEventType,
			createEventInput: &models.VCSEvent{
				SourceReferenceName: &sampleReferenceNames[0],
				WorkspaceID:         sampleWorkspace.Metadata.ID,
				Type:                models.BranchEventType,
				Status:              models.VCSEventErrored,
				ErrorMessage:        ptr.String("after commit ID must be a full hex git commit hash"),
				RepositoryURL:       sampleRepositoryURL,
			},
		},
		{
			name: "head commit is not a full hex hash; expect an errored event",
			link: &models.WorkspaceVCSProviderLink{
				RepositoryPath:      "owner/repository",
				WorkspaceID:         "workspace-id",
				Branch:              "main",
				AutoSpeculativePlan: true,
			},
			input: &ProcessWebhookEventInput{
				EventHeader:      "pull_request",
				SourceRepository: "owner/repository",
				SourceBranch:     "feature/branch",
				TargetBranch:     "main",
				Action:           "opened",
				HeadCommitID:     "sample-commit-id",
			},
			equivalentEventType: models.MergeRequestEventType,
			createEventInput: &models.VCSEvent{
				SourceReferenceName: &sampleReferenceNames[2],
				WorkspaceID:         sampleWorkspace.Metadata.ID,
				Type:                models.MergeRequestEventType,
				Status:              models.VCSEventErrored,
				ErrorMessage:        ptr.String("head commit ID must be a full hex git commit hash"),
				RepositoryURL:       sampleRepositoryURL,
			},
		},
		{
			name: "positive: webhook is disabled on the link; expect no errors",
			link: &models.WorkspaceVCSProviderLink{
				WorkspaceID:     "workspace-id",
				WebhookDisabled: true, // Webhook is disabled.
			},
			input: &ProcessWebhookEventInput{},
		},
		{
			name: "negative: invalid webhook event; expect no errors",
			link: &models.WorkspaceVCSProviderLink{
				WorkspaceID: "workspace-id",
			},
			input: &ProcessWebhookEventInput{
				EventHeader: "unknown", // An event not supported.
			},
			// Expect error to be nil.
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			mockProviders := MockProvider{}
			mockVCSProviders := db.MockVCSProviders{}
			mockVCSEvents := db.MockVCSEvents{}
			mockManager := asynctask.MockManager{}
			mockWorkspaceService := workspace.MockService{}
			mockMaintenanceMonitor := maintenance.MockMonitor{}

			mockProviders.Test(t)
			mockVCSProviders.Test(t)
			mockVCSEvents.Test(t)
			mockWorkspaceService.Test(t)
			mockManager.Test(t)
			mockMaintenanceMonitor.Test(t)

			createAccessTokenInput := &types.CreateAccessTokenInput{
				ProviderURL:  sampleVCSProvider.URL,
				ClientID:     sampleVCSProvider.OAuthClientID,
				ClientSecret: sampleVCSProvider.OAuthClientSecret,
				RedirectURI:  oAuthCallBackEndpoint,
			}

			createAccessTokenPayload := &types.AccessTokenPayload{AccessToken: "an-access-token"}

			toVCSEventInput := &types.ToVCSEventTypeInput{
				EventHeader: test.input.EventHeader,
				Ref:         test.input.Ref,
			}

			buildRepositoryURLInput := &types.BuildRepositoryURLInput{
				ProviderURL:    sampleVCSProvider.URL,
				RepositoryPath: "owner/repository",
			}

			mockProviders.On("ToVCSEventType", toVCSEventInput).Return(test.equivalentEventType)
			mockProviders.On("MergeRequestActionIsSupported", test.input.Action).Return(test.input.Action == "opened")
			mockProviders.On("CreateAccessToken", mock.Anything, createAccessTokenInput).Return(createAccessTokenPayload, nil)
			mockProviders.On("BuildRepositoryURL", buildRepositoryURLInput).Return(sampleRepositoryURL, nil)

			mockVCSProviders.On("UpdateProvider", mock.Anything, sampleVCSProvider).Return(&models.VCSProvider{}, nil)

			mockWorkspaceService.On("GetWorkspaceByID", mock.Anything, mock.Anything).Return(sampleWorkspace, nil)
			mockVCSEvents.On("CreateEvent", mock.Anything, test.createEventInput).Return(&models.VCSEvent{}, nil)

			mockMaintenanceMonitor.On("InMaintenanceMode", mock.Anything).Return(false, nil)

			mockManager.On("StartTask", mock.Anything)

			dbClient := &db.Client{
				VCSEvents:    &mockVCSEvents,
				VCSProviders: &mockVCSProviders,
			}

			caller := auth.NewVCSWorkspaceLinkCaller(sampleVCSProvider, test.link, dbClient, &mockMaintenanceMonitor)

			providerMap := map[models.VCSProviderType]Provider{
				models.GitLabProviderType: &mockProviders,
				models.GitHubProviderType: &mockProviders,
			}

			oAuthStateGenerator := func() (uuid.UUID, error) {
				return sampleOAuthState, nil
			}

			logger, _ := logger.NewForTest()
			service := newService(logger, dbClient, nil, providerMap, nil, &mockWorkspaceService, &mockManager, oAuthStateGenerator, "", 5000)

			err := service.ProcessWebhookEvent(auth.WithCaller(context.Background(), caller), test.input)
			if test.expectedErrorCode != "" {
				assert.Equal(t, test.expectedErrorCode, errors.ErrorCode(err))
			} else if err != nil {
				t.Fatal(err)
			}

			if test.createEventInput != nil && test.createEventInput.Status == models.VCSEventErrored {
				mockVCSEvents.AssertCalled(t, "CreateEvent", mock.Anything, test.createEventInput)
				mockManager.AssertNotCalled(t, "StartTask", mock.Anything)
			}
		})
	}
}

func TestResetVCSProviderOAuthToken(t *testing.T) {
	sampleOAuthState, err := uuid.NewRandom()
	assert.Nil(t, err)

	sampleVCSProvider := &models.VCSProvider{
		Type:              models.GitHubProviderType,
		URL:               sampleProviderURL,
		OAuthClientID:     "a-sample-client-id",
		OAuthClientSecret: "a-sample-client-secret",
		OAuthState:        ptr.String("sample-state"),
	}

	testCases := []struct {
		expectedResponse  *ResetVCSProviderOAuthTokenResponse
		input             *ResetVCSProviderOAuthTokenInput
		caller            auth.Caller
		name              string
		expectedErrorCode errors.CodeType
	}{
		{
			name:   "positive: with caller; expect no errors",
			caller: &auth.SystemCaller{},
			input: &ResetVCSProviderOAuthTokenInput{
				VCSProvider: sampleVCSProvider,
			},
			expectedResponse: &ResetVCSProviderOAuthTokenResponse{
				VCSProvider: &models.VCSProvider{
					Metadata: models.ResourceMetadata{
						ID:  resourceUUID,
						TRN: trn.TypeVCSProvider.Build(groupPath + "/some-provider"),
					},
					Name:       "some-provider",
					Type:       models.GitHubProviderType,
					URL:        sampleProviderURL,
					OAuthState: ptr.String("a-new-state"),
				},
				OAuthAuthorizationURL: "expected-url",
			},
		},
		{
			name: "negative: without caller; expect error EUnauthorized",
			input: &ResetVCSProviderOAuthTokenInput{
				VCSProvider: sampleVCSProvider,
			},
			expectedResponse:  &ResetVCSProviderOAuthTokenResponse{},
			expectedErrorCode: errors.EUnauthorized,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx := auth.WithCaller(context.Background(), test.caller)

			mockVCSProviders := db.MockVCSProviders{}
			mockVCSProviders.Test(t)

			mockVCSProviders.On("UpdateProvider", mock.Anything, sampleVCSProvider).Return(test.expectedResponse.VCSProvider, nil)

			mockProviders := MockProvider{}
			mockProviders.Test(t)

			mockProviders.On("BuildOAuthAuthorizationURL", mock.Anything).Return("expected-url", nil)

			providerMap := map[models.VCSProviderType]Provider{
				models.GitLabProviderType: &mockProviders,
				models.GitHubProviderType: &mockProviders,
			}

			mockTransactions := db.MockTransactions{}
			mockTransactions.Test(t)
			mockTransactions.On("BeginTx", mock.Anything).Return(ctx, nil)
			mockTransactions.On("RollbackTx", mock.Anything).Return(nil)
			mockTransactions.On("CommitTx", mock.Anything).Return(nil)

			dbClient := &db.Client{
				VCSProviders: &mockVCSProviders,
				Transactions: &mockTransactions,
			}
			rec := audittest.Stub(t, dbClient)

			oAuthStateGenerator := func() (uuid.UUID, error) {
				return sampleOAuthState, nil
			}

			logger, _ := logger.NewForTest()
			service := newService(logger, dbClient, nil, providerMap, nil, nil, nil, oAuthStateGenerator, "", 5000)

			response, err := service.ResetVCSProviderOAuthToken(ctx, test.input)
			if test.expectedErrorCode != "" {
				assert.Equal(t, test.expectedErrorCode, errors.ErrorCode(err))
				assert.Empty(t, rec.Actions())
			} else if err != nil {
				t.Fatal(err)
			} else {
				assert.Equal(t, test.expectedResponse, response)

				require.Equal(t, []audit.Action{audit.ActionVCSProviderOAuthTokenReset}, rec.Actions())
				event := rec.Event(audit.ActionVCSProviderOAuthTokenReset)
				assert.Equal(t, []audit.Target{{
					Type: trn.TypeVCSProvider, ID: resourceUUID, Name: "some-provider", GroupPath: groupPath,
				}}, event.Targets)
				assert.JSONEq(t, `{}`, string(event.Details))
			}
		})
	}
}

func TestGetOAuthAuthorizationURL(t *testing.T) {
	testCases := []struct {
		caller            auth.Caller
		input             *models.VCSProvider
		expectedURL       string
		name              string
		expectedErrorCode errors.CodeType
	}{
		{
			name:   "positive: vcs provider has a non-nil state value; expect no errors",
			caller: &auth.SystemCaller{},
			input: &models.VCSProvider{
				URL:               sampleProviderURL,
				OAuthClientID:     "sample-client-id",
				OAuthClientSecret: "sample-client-secret",
				GroupID:           "group-id",
				OAuthState:        ptr.String("a-state-value"),
				Type:              models.GitLabProviderType,
			},
			expectedURL: "expected-url",
		},
		{
			name:   "positive: vcs provider has a nil state value; expect no errors",
			caller: &auth.SystemCaller{},
			input: &models.VCSProvider{
				GroupID: "group-id",
			},
			expectedErrorCode: errors.EInternal,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx := auth.WithCaller(context.Background(), test.caller)

			mockProviders := MockProvider{}
			mockProviders.Test(t)

			buildAuthURLInput := &types.BuildOAuthAuthorizationURLInput{
				ProviderURL:        test.input.URL,
				OAuthClientID:      test.input.OAuthClientID,
				OAuthState:         "a-state-value",
				RedirectURL:        vcsOAuthCallbackURL,
				UseReadWriteScopes: false,
			}

			mockProviders.On("BuildOAuthAuthorizationURL", buildAuthURLInput).Return("expected-url", nil)

			providerMap := map[models.VCSProviderType]Provider{
				models.GitLabProviderType: &mockProviders,
				models.GitHubProviderType: &mockProviders,
			}

			service := &service{
				vcsProviderMap:      providerMap,
				tharsisURL:          tharsisURL,
				repositorySizeLimit: 5000,
			}

			authURL, err := service.getOAuthAuthorizationURL(ctx, test.input)
			if test.expectedErrorCode != "" {
				assert.Equal(t, test.expectedErrorCode, errors.ErrorCode(err))
			} else if err != nil {
				t.Fatal(err)
			} else {
				assert.Equal(t, test.expectedURL, authURL)
			}
		})
	}
}

func TestProcessOAuth(t *testing.T) {
	sampleOAuthOldState, err := uuid.NewRandom()
	assert.Nil(t, err)

	testCases := []struct {
		caller                   auth.Caller
		input                    *ProcessOAuthInput
		existingProvider         *models.VCSProvider
		createAccessTokenPayload *types.AccessTokenPayload
		toUpdateInput            *models.VCSProvider
		name                     string
		expectedErrorCode        errors.CodeType
	}{
		{
			name:   "positive: provider returns both access and refresh token; expect both stored",
			caller: &auth.SystemCaller{},
			input: &ProcessOAuthInput{
				AuthorizationCode: "an-authorization-code",
				State:             sampleOAuthOldState.String(),
			},
			existingProvider: &models.VCSProvider{
				Type:              models.GitLabProviderType,
				URL:               sampleProviderURL,
				OAuthClientID:     "a-sample-client-id",
				OAuthClientSecret: "a-sample-client-secret",
				OAuthState:        ptr.String("sample-state"),
			},
			createAccessTokenPayload: &types.AccessTokenPayload{
				AccessToken:         sampleOAuthAccessToken,
				RefreshToken:        sampleOAuthRefreshToken,
				ExpirationTimestamp: &sampleOAuthAccessTokenExpirationTimestamp,
			},
			toUpdateInput: &models.VCSProvider{
				Type:                      models.GitLabProviderType,
				URL:                       sampleProviderURL,
				OAuthClientID:             "a-sample-client-id",
				OAuthClientSecret:         "a-sample-client-secret",
				OAuthAccessToken:          &sampleOAuthAccessToken,
				OAuthRefreshToken:         &sampleOAuthRefreshToken,
				OAuthAccessTokenExpiresAt: &sampleOAuthAccessTokenExpirationTimestamp,
			},
		},
		{
			name:   "positive: provider returns only access token; expect only access token stored",
			caller: &auth.SystemCaller{},
			input: &ProcessOAuthInput{
				AuthorizationCode: "an-authorization-code",
				State:             sampleOAuthOldState.String(),
			},
			existingProvider: &models.VCSProvider{
				Type:              models.GitLabProviderType,
				URL:               sampleProviderURL,
				OAuthClientID:     "a-sample-client-id",
				OAuthClientSecret: "a-sample-client-secret",
				OAuthState:        ptr.String("sample-state"),
			},
			createAccessTokenPayload: &types.AccessTokenPayload{
				AccessToken: sampleOAuthAccessToken,
				// No refresh token here.
			},
			toUpdateInput: &models.VCSProvider{
				Type:              models.GitLabProviderType,
				URL:               sampleProviderURL,
				OAuthClientID:     "a-sample-client-id",
				OAuthClientSecret: "a-sample-client-secret",
				OAuthAccessToken:  &sampleOAuthAccessToken,
			},
		},
		{
			name: "negative: without caller; expect error EUnauthorized",
			input: &ProcessOAuthInput{
				AuthorizationCode: "an-authorization-code",
				State:             sampleOAuthOldState.String(),
			},
			existingProvider:         &models.VCSProvider{},
			createAccessTokenPayload: &types.AccessTokenPayload{},
			expectedErrorCode:        errors.EUnauthorized,
		},
	}

	// The provider as stored, which the audit event names.
	updatedProvider := &models.VCSProvider{
		Metadata: models.ResourceMetadata{ID: "0193a1b2-0000-7000-8000-0000000000c1", TRN: trn.TypeVCSProvider.Build("acme/gitlab")},
		Name:     "gitlab",
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx := auth.WithCaller(context.Background(), test.caller)

			mockProviders := MockProvider{}
			mockVCSProviders := db.MockVCSProviders{}

			mockProviders.Test(t)
			mockVCSProviders.Test(t)

			createAccessTokenInput := &types.CreateAccessTokenInput{
				ProviderURL:       test.existingProvider.URL,
				ClientID:          test.existingProvider.OAuthClientID,
				ClientSecret:      test.existingProvider.OAuthClientSecret,
				AuthorizationCode: test.input.AuthorizationCode,
				RedirectURI:       vcsOAuthCallbackURL,
			}

			testConnectionInput := &types.TestConnectionInput{
				ProviderURL: test.existingProvider.URL,
				AccessToken: test.createAccessTokenPayload.AccessToken,
			}

			mockProviders.On("CreateAccessToken", mock.Anything, createAccessTokenInput).Return(test.createAccessTokenPayload, nil)
			mockProviders.On("TestConnection", mock.Anything, testConnectionInput).Return(nil)

			mockVCSProviders.On("GetProviderByOAuthState", mock.Anything, test.input.State).Return(test.existingProvider, nil)
			mockVCSProviders.On("UpdateProvider", mock.Anything, test.toUpdateInput).Return(updatedProvider, nil)

			mockTransactions := db.NewMockTransactions(t)
			mockTransactions.On("BeginTx", mock.Anything).Return(ctx, nil).Maybe()
			mockTransactions.On("RollbackTx", mock.Anything).Return(nil).Maybe()
			mockTransactions.On("CommitTx", mock.Anything).Return(nil).Maybe()

			dbClient := &db.Client{
				VCSProviders: &mockVCSProviders,
				Transactions: mockTransactions,
			}
			rec := audittest.Stub(t, dbClient)

			providerMap := map[models.VCSProviderType]Provider{
				models.GitLabProviderType: &mockProviders,
				models.GitHubProviderType: &mockProviders,
			}

			logger, _ := logger.NewForTest()
			service := newService(logger, dbClient, nil, providerMap, nil, nil, nil, nil, tharsisURL, 5000)

			err := service.ProcessOAuth(ctx, test.input)
			if test.expectedErrorCode != "" {
				assert.Equal(t, test.expectedErrorCode, errors.ErrorCode(err))
				assert.Empty(t, rec.Actions())
				return
			}

			require.NoError(t, err)
			require.Equal(t, []audit.Action{audit.ActionVCSProviderOAuthAuthorize}, rec.Actions())
			assert.Equal(t, []audit.Target{{
				Type:      trn.TypeVCSProvider,
				ID:        updatedProvider.Metadata.ID,
				Name:      "gitlab",
				GroupPath: "acme",
			}}, rec.Event(audit.ActionVCSProviderOAuthAuthorize).Targets)
			assert.Empty(t, rec.ActivityEvents())
		})
	}
}

func Test_handleEvent(t *testing.T) {
	ctx := context.Background()

	sampleWorkspace := &models.Workspace{
		FullPath: "path/to/workspace",
	}

	sampleDiffsPayload := &types.GetDiffsPayload{
		AlteredFiles: map[string]struct{}{
			"file.txt":    {},
			"changed.txt": {},
		},
	}

	createdCV := &models.ConfigurationVersion{
		Metadata: models.ResourceMetadata{
			ID: "cv-id",
		},
		Status: models.ConfigurationUploaded,
	}

	testCases := []struct {
		updatedCV       *models.ConfigurationVersion
		getDiffsPayload *types.GetDiffsPayload
		input           *handleEventInput
		name            string
		expectedError   string
	}{
		{
			name: "positive: valid branch push event, mostly empty link and provider setup; expect no errors",
			input: &handleEventInput{
				providerURL: sampleProviderURL,
				accessToken: "an-access-token",
				link: &models.WorkspaceVCSProviderLink{
					RepositoryPath:      "owner/repository",
					WorkspaceID:         "workspace-id",
					Branch:              "main", // Only allow events for main branch.
					AutoSpeculativePlan: false,
				},
				processInput: &ProcessWebhookEventInput{
					EventHeader: "push",                     // Corresponds to a GitHub push event.
					Before:      plumbing.ZeroHash.String(), // Represents an empty hash.
					After:       sampleAfterCommit,
					Ref:         "refs/heads/main", // Happening on the main branch.
				},
				workspace: sampleWorkspace,
				vcsEvent: &models.VCSEvent{
					Metadata: models.ResourceMetadata{
						ID: "event-id",
					},
					Type: models.BranchEventType,
				},
				repositorySizeLimit: 5000,
			},
			updatedCV:       createdCV,
			getDiffsPayload: sampleDiffsPayload,
		},
		{
			name: "positive: valid branch push event, mostly empty link and provider setup; expect no errors",
			input: &handleEventInput{
				providerURL: sampleProviderURL,
				accessToken: "an-access-token",
				link: &models.WorkspaceVCSProviderLink{
					RepositoryPath:      "owner/repository",
					WorkspaceID:         "workspace-id",
					Branch:              "main", // Only allow events for main branch.
					AutoSpeculativePlan: false,
				},
				processInput: &ProcessWebhookEventInput{
					EventHeader: "push", // Corresponds to a GitHub push event.
					Before:      sampleBeforeCommit,
					After:       sampleAfterCommit,
					Ref:         "refs/heads/main", // Happening on the main branch.
				},
				workspace: sampleWorkspace,
				vcsEvent: &models.VCSEvent{
					Metadata: models.ResourceMetadata{
						ID: "event-id",
					},
					Type: models.BranchEventType,
				},
				repositorySizeLimit: 5000,
			},
			updatedCV:       createdCV,
			getDiffsPayload: sampleDiffsPayload,
		},
		{
			name: "positive: valid tag event, no tag regex defined on link; expect no errors",
			input: &handleEventInput{
				providerURL: sampleProviderURL,
				accessToken: "an-access-token",
				link: &models.WorkspaceVCSProviderLink{
					RepositoryPath:      "owner/repository",
					WorkspaceID:         "workspace-id",
					Branch:              "main",
					AutoSpeculativePlan: false,
					// No tag regex, meaning no run.
				},
				processInput: &ProcessWebhookEventInput{
					EventHeader: "push", // Corresponds to a GitHub push event.
					Ref:         "refs/tags/v0.1",
				},
				workspace: sampleWorkspace,
				vcsEvent: &models.VCSEvent{
					Metadata: models.ResourceMetadata{
						ID: "event-id",
					},
					Type: models.TagEventType,
				},
				repositorySizeLimit: 5000,
			},
			updatedCV:       createdCV,
			getDiffsPayload: sampleDiffsPayload,
		},
		{
			name: "positive: valid tag event, with tag regex defined on link; expect no errors",
			input: &handleEventInput{
				providerURL: sampleProviderURL,
				accessToken: "an-access-token",
				link: &models.WorkspaceVCSProviderLink{
					RepositoryPath:      "owner/repository",
					WorkspaceID:         "workspace-id",
					Branch:              "main",
					AutoSpeculativePlan: false,
					TagRegex:            &sampleTagRegex,
				},
				processInput: &ProcessWebhookEventInput{
					EventHeader: "push", // Corresponds to a GitHub push event.
					Ref:         "refs/tags/v0.1",
				},
				workspace: sampleWorkspace,
				vcsEvent: &models.VCSEvent{
					Metadata: models.ResourceMetadata{
						ID: "event-id",
					},
					Type: models.TagEventType,
				},
				repositorySizeLimit: 5000,
			},
			updatedCV:       createdCV,
			getDiffsPayload: sampleDiffsPayload,
		},
		{
			name: "positive: valid PR event, auto-speculative is false on link; expect no errors",
			input: &handleEventInput{
				providerURL: sampleProviderURL,
				accessToken: "an-access-token",
				link: &models.WorkspaceVCSProviderLink{
					RepositoryPath:      "owner/repository",
					WorkspaceID:         "workspace-id",
					Branch:              "main",
					AutoSpeculativePlan: false, // No PR's allowed here.
					TagRegex:            &sampleTagRegex,
				},
				processInput: &ProcessWebhookEventInput{
					EventHeader:      "pull_request", // Corresponds to a GitHub PR event.
					SourceRepository: "owner/repository",
					SourceBranch:     "feature/branch",
					TargetBranch:     "main",
					Action:           "opened",
					HeadCommitID:     "some-commit-id",
				},
				workspace: sampleWorkspace,
				vcsEvent: &models.VCSEvent{
					Metadata: models.ResourceMetadata{
						ID: "event-id",
					},
					Type: models.MergeRequestEventType,
				},
				repositorySizeLimit: 5000,
			},
			updatedCV:       createdCV,
			getDiffsPayload: sampleDiffsPayload,
		},
		{
			name: "positive: valid PR event, auto-speculative is true on link; expect no errors",
			input: &handleEventInput{
				providerURL: sampleProviderURL,
				accessToken: "an-access-token",
				link: &models.WorkspaceVCSProviderLink{
					RepositoryPath:      "owner/repository",
					WorkspaceID:         "workspace-id",
					Branch:              "main",
					AutoSpeculativePlan: true, // PR's allowed here.
					TagRegex:            &sampleTagRegex,
				},
				processInput: &ProcessWebhookEventInput{
					EventHeader:      "pull_request", // Corresponds to a GitHub PR event.
					SourceRepository: "owner/repository",
					SourceBranch:     "feature/branch",
					TargetBranch:     "main",
					Action:           "opened",
					HeadCommitID:     "some-commit-id",
				},
				workspace: sampleWorkspace,
				vcsEvent: &models.VCSEvent{
					Metadata: models.ResourceMetadata{
						ID: "event-id",
					},
					Type: models.MergeRequestEventType,
				},
				repositorySizeLimit: 5000,
			},
			updatedCV:       createdCV,
			getDiffsPayload: sampleDiffsPayload,
		},
		{
			// Just to test the for-loop logic.
			name: "negative: configuration version failed to upload; expect error",
			input: &handleEventInput{
				providerURL: sampleProviderURL,
				accessToken: "an-access-token",
				link: &models.WorkspaceVCSProviderLink{
					RepositoryPath:      "owner/repository",
					WorkspaceID:         "workspace-id",
					Branch:              "main",
					AutoSpeculativePlan: true, // PR's allowed here.
					TagRegex:            &sampleTagRegex,
				},
				processInput: &ProcessWebhookEventInput{
					EventHeader:      "pull_request", // Corresponds to a GitHub PR event.
					SourceRepository: "owner/repository",
					SourceBranch:     "feature/branch",
					TargetBranch:     "main",
					Action:           "opened",
					HeadCommitID:     "some-commit-id",
				},
				workspace: sampleWorkspace,
				vcsEvent: &models.VCSEvent{
					Metadata: models.ResourceMetadata{
						ID: "event-id",
					},
					Type: models.MergeRequestEventType,
				},
				repositorySizeLimit: 5000,
			},
			updatedCV: &models.ConfigurationVersion{
				Status: models.ConfigurationErrored,
				// Other fields won't matter.
			},
			getDiffsPayload: sampleDiffsPayload,
			expectedError:   "failed to create and upload configuration version for repository owner/repository for workspace path/to/workspace and workspace vcs provider link ID : configuration upload failed; status is errored",
		},
		{
			// Run should still be created regardless.
			name: "negative: unable to get altered files; expect no errors",
			input: &handleEventInput{
				providerURL: sampleProviderURL,
				accessToken: "an-access-token",
				link: &models.WorkspaceVCSProviderLink{
					RepositoryPath:      "owner/repository",
					WorkspaceID:         "workspace-id",
					Branch:              "main",
					AutoSpeculativePlan: true, // PR's allowed here.
					TagRegex:            &sampleTagRegex,
				},
				processInput: &ProcessWebhookEventInput{
					EventHeader:      "pull_request", // Corresponds to a GitHub PR event.
					SourceRepository: "owner/repository",
					SourceBranch:     "feature/branch",
					TargetBranch:     "main",
					Action:           "opened",
					HeadCommitID:     "some-commit-id",
				},
				workspace: sampleWorkspace,
				vcsEvent: &models.VCSEvent{
					Metadata: models.ResourceMetadata{
						ID: "event-id",
					},
					Type: models.MergeRequestEventType,
				},
				repositorySizeLimit: 5000,
			},
			updatedCV: createdCV,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			mockProvider := MockProvider{}
			mockRunService := run.MockService{}
			mockWorkspaceService := workspace.MockService{}

			mockProvider.Test(t)
			mockRunService.Test(t)
			mockWorkspaceService.Test(t)

			runInput := &run.CreateRunInput{
				ConfigurationVersionID: &createdCV.Metadata.ID,
				WorkspaceID:            test.input.link.WorkspaceID,
				Annotations: []*models.RunAnnotation{
					{Key: "vcs-event", Value: runAnnotationEventNames[test.input.vcsEvent.Type]},
					{Key: "repository", Value: test.input.link.RepositoryPath},
				},
			}

			cvInput := &workspace.CreateConfigurationVersionInput{
				WorkspaceID: test.input.link.WorkspaceID,
				Speculative: test.input.vcsEvent.Type.Equals(models.MergeRequestEventType),
				VCSEventID:  &test.input.vcsEvent.Metadata.ID,
			}

			getDiffsInput := &types.GetDiffsInput{
				ProviderURL:    test.input.providerURL,
				AccessToken:    test.input.accessToken,
				RepositoryPath: test.input.link.RepositoryPath,
				BaseRef:        test.input.processInput.Before,
				HeadRef:        test.input.processInput.After,
			}

			getDiffInput := &types.GetDiffInput{
				ProviderURL:    test.input.providerURL,
				AccessToken:    test.input.accessToken,
				RepositoryPath: test.input.link.RepositoryPath,
				Ref:            test.input.processInput.After,
			}

			if test.input.vcsEvent.Type.Equals(models.MergeRequestEventType) {
				getDiffInput.Ref = test.input.processInput.HeadCommitID
			}

			getArchiveInput := &types.GetArchiveInput{
				ProviderURL:    test.input.providerURL,
				AccessToken:    test.input.accessToken,
				RepositoryPath: test.input.link.RepositoryPath,
				Ref:            test.input.processInput.Ref,
			}

			if test.input.vcsEvent.Type.Equals(models.MergeRequestEventType) {
				getArchiveInput.Ref = test.input.processInput.SourceBranch
			}

			tarFile, err := createRepositoryArchive()
			require.Nil(t, err)
			defer tarFile.Close()
			defer os.Remove(tarFile.Name())

			sampleGetArchiveResponse := &http.Response{
				Body: io.NopCloser(tarFile),
			}

			mockProvider.On("GetArchive", mock.Anything, getArchiveInput).Return(sampleGetArchiveResponse, nil)
			mockProvider.On("GetDiffs", mock.Anything, getDiffsInput).Return(test.getDiffsPayload, nil)
			mockProvider.On("GetDiff", mock.Anything, getDiffInput).Return(test.getDiffsPayload, nil)

			mockRunService.On("CreateRun", mock.Anything, runInput).Return(&models.Run{}, nil)

			mockWorkspaceService.On("GetConfigurationVersionByID", mock.Anything, createdCV.Metadata.ID).Return(test.updatedCV, nil)
			mockWorkspaceService.On("CreateConfigurationVersion", mock.Anything, cvInput).Return(createdCV, nil)
			mockWorkspaceService.On("UploadConfigurationVersion", mock.Anything, createdCV.Metadata.ID, mock.Anything).Return(nil)

			// Update input with mocks.
			test.input.provider = &mockProvider
			logger, _ := logger.NewForTest()
			s := service{
				logger:              logger,
				dbClient:            nil,
				vcsProviderMap:      nil,
				runService:          &mockRunService,
				workspaceService:    &mockWorkspaceService,
				taskManager:         nil,
				oAuthStateGenerator: nil,
				tharsisURL:          "",
				repositorySizeLimit: 0,
			}

			err = s.handleEvent(ctx, test.input)
			if test.expectedError != "" {
				assert.Equal(t, test.expectedError, err.Error())
			} else if err != nil {
				t.Fatal(err)
			}
		})
	}
}

// createRepositoryArchive creates a sample tar.gz file which is used
// as the GetArchive response payload.
func createRepositoryArchive() (*os.File, error) {
	// Create temp directory and file so we can test tar.gz functionality.
	// This will be used as a mock tar.gz archive returned by a vcs provider.
	parentDir, err := os.MkdirTemp("", "parent-test-dir")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(parentDir)

	// Create at least one file to be compressed otherwise,
	// decompression will fail later on.
	tempFile, err := os.CreateTemp(parentDir, "sample-file")
	if err != nil {
		return nil, err
	}
	defer tempFile.Close()

	// Make the tar.gz file.
	tarFilePath, err := makeModuleTar(parentDir)
	if err != nil {
		return nil, err
	}

	return os.Open(tarFilePath)
}

func TestResolveModulePath(t *testing.T) {
	repo := t.TempDir()
	outside := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(repo, "modules", "network"), 0o700))
	// A symlink committed to the repository that points outside the checkout.
	require.NoError(t, os.Symlink(outside, filepath.Join(repo, "escape")))

	tests := []struct {
		name            string
		moduleDirectory string
		expectErr       bool
	}{
		{name: "repository root", moduleDirectory: ""},
		{name: "subdirectory", moduleDirectory: "modules/network"},
		{name: "parent traversal", moduleDirectory: "../", expectErr: true},
		{name: "nested parent traversal", moduleDirectory: "modules/../../", expectErr: true},
		{name: "symlink out of the repository", moduleDirectory: "escape", expectErr: true},
		{name: "missing directory", moduleDirectory: "missing", expectErr: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			modulePath, err := resolveModulePath(repo, test.moduleDirectory)
			if test.expectErr {
				assert.Equal(t, errors.EInvalid, errors.ErrorCode(err))
				return
			}
			require.NoError(t, err)
			root, err := filepath.EvalSymlinks(repo)
			require.NoError(t, err)
			assert.Equal(t, filepath.Join(root, test.moduleDirectory), modulePath)
		})
	}
}

func TestRepositoryDecompressorLimits(t *testing.T) {
	// The repository size limit only caps the compressed download, so extraction must be capped too,
	// in proportion to it.
	tgz := newRepositoryDecompressor(5 * 1024 * 1024)
	assert.Equal(t, int64(100*1024*1024), tgz.FileSizeLimit)
	assert.Equal(t, maxRepositoryFiles, tgz.FilesLimit)

	// go-getter treats a zero limit as unlimited, so a zero repository size limit must not produce one.
	assert.Positive(t, newRepositoryDecompressor(0).FileSizeLimit)
}

func TestRepositoryDecompressorRejectsExpansion(t *testing.T) {
	const repositorySizeLimit = 1024 // extracted cap: 20 KiB

	// writeArchive builds a repository-style archive holding one file of the given size. Zeros
	// compress to almost nothing, like a decompression bomb.
	writeArchive := func(t *testing.T, fileSize int) string {
		path := filepath.Join(t.TempDir(), "repo.tar.gz")
		f, err := os.Create(path)
		require.NoError(t, err)
		defer f.Close()

		gz := gzip.NewWriter(f)
		tw := tar.NewWriter(gz)
		require.NoError(t, tw.WriteHeader(&tar.Header{Name: "owner-repo-sha/", Typeflag: tar.TypeDir, Mode: 0o755}))
		require.NoError(t, tw.WriteHeader(&tar.Header{Name: "owner-repo-sha/main.tf", Typeflag: tar.TypeReg, Mode: 0o644, Size: int64(fileSize)}))
		_, err = tw.Write(make([]byte, fileSize))
		require.NoError(t, err)
		require.NoError(t, tw.Close())
		require.NoError(t, gz.Close())
		return path
	}

	t.Run("within the extracted cap", func(t *testing.T) {
		err := newRepositoryDecompressor(repositorySizeLimit).Decompress(t.TempDir(), writeArchive(t, 10*1024), true, 0o000)
		assert.NoError(t, err)
	})

	t.Run("beyond the extracted cap", func(t *testing.T) {
		archive := writeArchive(t, 30*1024)
		info, err := os.Stat(archive)
		require.NoError(t, err)
		require.Less(t, info.Size(), int64(repositorySizeLimit), "the archive must fit the compressed download limit")

		err = newRepositoryDecompressor(repositorySizeLimit).Decompress(t.TempDir(), archive, true, 0o000)
		assert.ErrorContains(t, err, "larger than limit")
	})
}

// mockCallerActor returns the actor reported by the system caller these tests use.
func mockCallerActor() models.Actor {
	return models.SystemActor()
}

// TestRefMatchesInvalidTagRegex verifies a link whose stored tag regex does not compile (saved before
// validation existed) never matches a tag, rather than panicking on the nil regex.
func TestRefMatchesInvalidTagRegex(t *testing.T) {
	invalidRegex := "v(1"
	link := &models.WorkspaceVCSProviderLink{TagRegex: &invalidRegex}

	// A tag event never consults the provider.
	assert.False(t, refMatches(&ProcessWebhookEventInput{Ref: "refs/tags/v1"}, models.TagEventType, link, nil))
}

// fuzzRepoPaths are the paths (relative to the repository root, slash separated) created by newFuzzRepo.
var fuzzRepoPaths = map[string]struct{}{
	"main.tf":                    {},
	"modules":                    {},
	"modules/network":            {},
	"modules/network/network.tf": {},
	"docs":                       {},
	"docs/README.md":             {},
}

// newFuzzRepo creates a small repository checkout plus a sibling directory outside of it. The
// checkout contains a symlink pointing outside of it, a symlink pointing to its own parent and an
// in-repository symlink.
func newFuzzRepo(f *testing.F) (string, string) {
	base := f.TempDir()
	repo := filepath.Join(base, "repo")
	outside := filepath.Join(base, "outside")

	require.NoError(f, os.MkdirAll(filepath.Join(repo, "modules", "network"), 0o700))
	require.NoError(f, os.MkdirAll(filepath.Join(repo, "docs"), 0o700))
	require.NoError(f, os.MkdirAll(outside, 0o700))
	for _, file := range []string{"main.tf", "modules/network/network.tf", "docs/README.md"} {
		require.NoError(f, os.WriteFile(filepath.Join(repo, filepath.FromSlash(file)), []byte("x"), 0o600))
	}
	require.NoError(f, os.WriteFile(filepath.Join(outside, "secret.tf"), []byte("x"), 0o600))

	return repo, outside
}

func FuzzResolveModulePath(f *testing.F) {
	repo, outside := newFuzzRepo(f)
	require.NoError(f, os.Symlink(outside, filepath.Join(repo, "escape")))
	require.NoError(f, os.Symlink("..", filepath.Join(repo, "up")))
	require.NoError(f, os.Symlink("modules/network", filepath.Join(repo, "inner")))
	require.NoError(f, os.Symlink("loop", filepath.Join(repo, "loop")))

	root, err := filepath.EvalSymlinks(repo)
	require.NoError(f, err)

	f.Add("")
	f.Add(".")
	f.Add("modules/network")
	f.Add("modules//network/")
	f.Add("./modules/./network")
	f.Add("inner")
	f.Add("main.tf")
	f.Add("../")
	f.Add("..")
	f.Add("modules/../../")
	f.Add("../outside")
	f.Add("../repo/modules")
	f.Add("/etc")
	f.Add("escape")
	f.Add("escape/secret.tf")
	f.Add("up")
	f.Add("up/outside")
	f.Add("up/repo/modules")
	f.Add("loop")
	f.Add("missing")
	f.Add("modules/network\x00")

	f.Fuzz(func(t *testing.T, moduleDirectory string) {
		modulePath, err := resolveModulePath(repo, moduleDirectory)
		if err != nil {
			assert.Empty(t, modulePath)
			assert.Equal(t, errors.EInvalid, errors.ErrorCode(err))
			return
		}

		// An accepted module path must be inside the (symlink-resolved) repository checkout.
		rel, err := filepath.Rel(root, modulePath)
		require.NoError(t, err)
		assert.True(t, filepath.IsLocal(rel), "module directory %q resolved outside of the repository: %q", moduleDirectory, modulePath)

		// The returned path is fully resolved, so following it again cannot leave the checkout.
		resolved, err := filepath.EvalSymlinks(modulePath)
		require.NoError(t, err)
		assert.Equal(t, modulePath, resolved)
	})
}

func FuzzGlobsMatch(f *testing.F) {
	repo, _ := newFuzzRepo(f)

	f.Add("**", "main.tf")
	f.Add("*.tf", "main.tf")
	f.Add("/*.tf", "main.tf")
	f.Add("modules/**/*.tf", "modules/network/network.tf")
	f.Add("modules/*", "modules/network")
	f.Add("**/*.md", "docs/README.md")
	f.Add("{docs,modules}/**", "docs/README.md")
	f.Add("[", "main.tf")
	f.Add("**", "")
	f.Add("**", "missing.tf")
	f.Add("*.tf", "MAIN.TF")
	f.Add("*.tf", "./main.tf")
	f.Add("modules/network/network.tf", "modules//network/network.tf")
	f.Add("../../../../**", "main.tf")
	f.Add("modules/../main.tf", "main.tf")
	f.Add("{,.}./**", "main.tf")
	f.Add("a..b/*.tf", "main.tf")

	f.Fuzz(func(t *testing.T, glob, alteredFile string) {
		alteredFiles := map[string]struct{}{alteredFile: {}}
		_, inRepo := fuzzRepoPaths[alteredFile]

		matches := globsMatch(repo, alteredFiles, []string{glob})

		// A match always means the altered file is a real path in the checkout.
		if matches {
			assert.True(t, inRepo, "glob %q matched altered file %q which is not in the repository", glob, alteredFile)
		}

		// Globs with a ".." segment are never evaluated, so they never match.
		if slices.Contains(strings.Split(glob, "/"), "..") {
			assert.False(t, matches, "glob %q with a '..' segment matched", glob)
		}

		// "**" matches every path in the checkout and nothing else.
		assert.Equal(t, inRepo, globsMatch(repo, alteredFiles, []string{"**"}))

		// No globs or no altered files never match.
		assert.False(t, globsMatch(repo, alteredFiles, nil))
		assert.False(t, globsMatch(repo, map[string]struct{}{}, []string{glob}))
	})
}

func FuzzValidateWebhookEventInput(f *testing.F) {
	sha1 := strings.Repeat("a", 40)
	sha256 := strings.Repeat("F", 64)
	zero := strings.Repeat("0", 40)

	f.Add(sha1, sha1, sha1)
	f.Add("", zero, sha1)
	f.Add(sha256, "", "")
	f.Add("", "", "")
	f.Add(strings.Repeat("a", 39), "", "")
	f.Add(strings.Repeat("a", 41), "", "")
	f.Add("", strings.Repeat("g", 40), "")
	f.Add("", "", sha1+"\n")
	f.Add("", "", "../../"+sha1)
	f.Add("main", "", "")

	isCommitID := func(s string) bool {
		if len(s) != 40 && len(s) != 64 {
			return false
		}
		for _, c := range s {
			if !strings.ContainsRune("0123456789abcdefABCDEF", c) {
				return false
			}
		}
		return true
	}

	f.Fuzz(func(t *testing.T, headCommitID, before, after string) {
		err := validateWebhookEventInput(&ProcessWebhookEventInput{
			HeadCommitID: headCommitID,
			Before:       before,
			After:        after,
		})

		// Every commit ID is optional but must be a full hex hash when present.
		valid := true
		for _, id := range []string{headCommitID, before, after} {
			if id != "" && !isCommitID(id) {
				valid = false
			}
		}

		if valid {
			assert.NoError(t, err)
		} else {
			assert.Equal(t, errors.EInvalid, errors.ErrorCode(err))
		}
	})
}

func TestResetWorkspaceVCSProviderLinkWebhookToken(t *testing.T) {
	errWebhook := errors.New("webhook failure")

	newLink := func() *models.WorkspaceVCSProviderLink {
		return &models.WorkspaceVCSProviderLink{
			Metadata: models.ResourceMetadata{
				ID:  resourceUUID,
				TRN: trn.TypeWorkspaceVCSProviderLink.Build("full/path/to/workspace", "link-gid"),
			},
			WorkspaceID:    "workspace-id",
			ProviderID:     "provider-id",
			RepositoryPath: "owner/repository",
			Branch:         "main",
			TokenNonce:     new("legacy-nonce"),
			WebhookID:      "old-webhook-id",
		}
	}

	newProvider := func(providerType models.VCSProviderType, autoCreateWebhooks bool) *models.VCSProvider {
		return &models.VCSProvider{
			Metadata:           models.ResourceMetadata{ID: "provider-id"},
			URL:                sampleProviderURL,
			Type:               providerType,
			OAuthAccessToken:   &sampleOAuthAccessToken,
			AutoCreateWebhooks: autoCreateWebhooks,
		}
	}

	// The update returns the link it was given so the audit event sees exactly what the reset changed.
	updatedLink := func(_ context.Context, link *models.WorkspaceVCSProviderLink) *models.WorkspaceVCSProviderLink {
		return link
	}

	isTokenLink := func(link *models.WorkspaceVCSProviderLink, webhookID string) bool {
		return link.TokenNonce == nil && link.TokenHash != nil && link.WebhookID == webhookID
	}

	type mocks struct {
		caller       *auth.MockCaller
		providers    *db.MockVCSProviders
		links        *db.MockWorkspaceVCSProviderLinks
		transactions *db.MockTransactions
		provider     *MockProvider
	}

	linkFound := func(m *mocks) {
		m.links.On("GetLinkByID", mock.Anything, resourceUUID).Return(newLink(), nil)
	}

	allowed := func(m *mocks) {
		linkFound(m)
		m.caller.On("RequirePermission", mock.Anything, models.UpdateWorkspacePermission, mock.Anything).Return(nil)
	}

	updateWebhookMatcher := mock.MatchedBy(func(input *types.UpdateWebhookInput) bool {
		return strings.HasPrefix(string(input.WebhookToken), "tsv_") &&
			input.RepositoryPath == "owner/repository" &&
			input.WebhookID == "old-webhook-id" &&
			input.AccessToken == sampleOAuthAccessToken
	})

	testCases := []struct {
		name                   string
		withCaller             bool
		setup                  func(*mocks)
		expectErrorCode        errors.CodeType
		expectWebhookURL       string
		expectGitLabToken      bool
		expectNoWebhookDetails bool
	}{
		{
			name:            "unauthenticated caller",
			expectErrorCode: errors.EUnauthorized,
			setup:           func(*mocks) {},
		},
		{
			name:       "link lookup fails",
			withCaller: true,
			setup: func(m *mocks) {
				m.links.On("GetLinkByID", mock.Anything, resourceUUID).Return(nil, errors.New("db error"))
			},
			expectErrorCode: errors.EInternal,
		},
		{
			name:       "link not found",
			withCaller: true,
			setup: func(m *mocks) {
				m.links.On("GetLinkByID", mock.Anything, resourceUUID).Return(nil, nil)
			},
			expectErrorCode: errors.ENotFound,
		},
		{
			name:       "permission denied",
			withCaller: true,
			setup: func(m *mocks) {
				linkFound(m)
				m.caller.On("RequirePermission", mock.Anything, models.UpdateWorkspacePermission, mock.Anything).Return(errors.New("denied", errors.WithErrorCode(errors.EForbidden)))
			},
			expectErrorCode: errors.EForbidden,
		},
		{
			name:       "provider lookup fails",
			withCaller: true,
			setup: func(m *mocks) {
				allowed(m)
				m.providers.On("GetProviderByID", mock.Anything, "provider-id").Return(nil, errors.New("db error"))
			},
			expectErrorCode: errors.EInternal,
		},
		{
			name:       "provider not found",
			withCaller: true,
			setup: func(m *mocks) {
				allowed(m)
				m.providers.On("GetProviderByID", mock.Anything, "provider-id").Return(nil, nil)
			},
			expectErrorCode: errors.ENotFound,
		},
		{
			name:       "auto create provider updates the existing webhook in place",
			withCaller: true,
			setup: func(m *mocks) {
				allowed(m)
				m.providers.On("GetProviderByID", mock.Anything, "provider-id").Return(newProvider(models.GitHubProviderType, true), nil)
				m.transactions.On("BeginTx", mock.Anything).Return(auth.WithCaller(t.Context(), vcsTestUserCaller()), nil)
				m.transactions.On("RollbackTx", mock.Anything).Return(nil)
				m.transactions.On("CommitTx", mock.Anything).Return(nil)
				m.links.On("UpdateLink", mock.Anything, mock.MatchedBy(func(link *models.WorkspaceVCSProviderLink) bool {
					return isTokenLink(link, "old-webhook-id")
				})).Return(updatedLink, nil)
				m.provider.On("UpdateWebhook", mock.Anything, updateWebhookMatcher).Return(nil)
			},
			expectNoWebhookDetails: true,
		},
		{
			// The webhook is updated before the transaction, so a failure leaves the link unchanged.
			name:       "webhook update failure doesn't update the link",
			withCaller: true,
			setup: func(m *mocks) {
				allowed(m)
				m.providers.On("GetProviderByID", mock.Anything, "provider-id").Return(newProvider(models.GitHubProviderType, true), nil)
				m.provider.On("UpdateWebhook", mock.Anything, updateWebhookMatcher).Return(errWebhook)
			},
			expectErrorCode: errors.EInternal,
		},
		{
			name:       "webhook deleted at the provider returns not found without updating the link",
			withCaller: true,
			setup: func(m *mocks) {
				allowed(m)
				m.providers.On("GetProviderByID", mock.Anything, "provider-id").Return(newProvider(models.GitHubProviderType, true), nil)
				m.provider.On("UpdateWebhook", mock.Anything, updateWebhookMatcher).Return(errors.New("gone", errors.WithErrorCode(errors.ENotFound)))
			},
			expectErrorCode: errors.ENotFound,
		},
		{
			name:       "link update failure after the webhook update returns an error",
			withCaller: true,
			setup: func(m *mocks) {
				allowed(m)
				m.providers.On("GetProviderByID", mock.Anything, "provider-id").Return(newProvider(models.GitHubProviderType, true), nil)
				m.provider.On("UpdateWebhook", mock.Anything, updateWebhookMatcher).Return(nil)
				m.transactions.On("BeginTx", mock.Anything).Return(auth.WithCaller(t.Context(), vcsTestUserCaller()), nil)
				m.transactions.On("RollbackTx", mock.Anything).Return(nil)
				m.links.On("UpdateLink", mock.Anything, mock.Anything).Return(nil, errors.New("db error"))
			},
			expectErrorCode: errors.EInternal,
		},
		{
			name:       "commit failure after the webhook update returns an error",
			withCaller: true,
			setup: func(m *mocks) {
				allowed(m)
				m.providers.On("GetProviderByID", mock.Anything, "provider-id").Return(newProvider(models.GitHubProviderType, true), nil)
				m.transactions.On("BeginTx", mock.Anything).Return(auth.WithCaller(t.Context(), vcsTestUserCaller()), nil)
				m.transactions.On("RollbackTx", mock.Anything).Return(nil)
				m.transactions.On("CommitTx", mock.Anything).Return(errors.New("commit failed"))
				m.links.On("UpdateLink", mock.Anything, mock.Anything).Return(updatedLink, nil)
				m.provider.On("UpdateWebhook", mock.Anything, updateWebhookMatcher).Return(nil)
			},
			expectErrorCode: errors.EInternal,
		},
		{
			name:       "manual webhook for GitHub returns a url containing the token",
			withCaller: true,
			setup: func(m *mocks) {
				allowed(m)
				m.providers.On("GetProviderByID", mock.Anything, "provider-id").Return(newProvider(models.GitHubProviderType, false), nil)
				m.transactions.On("BeginTx", mock.Anything).Return(auth.WithCaller(t.Context(), vcsTestUserCaller()), nil)
				m.transactions.On("RollbackTx", mock.Anything).Return(nil)
				m.transactions.On("CommitTx", mock.Anything).Return(nil)
				m.links.On("UpdateLink", mock.Anything, mock.MatchedBy(func(link *models.WorkspaceVCSProviderLink) bool {
					return isTokenLink(link, "old-webhook-id")
				})).Return(updatedLink, nil)
			},
			expectWebhookURL: "token=tsv_",
		},
		{
			name:       "manual webhook for GitLab returns the token separately",
			withCaller: true,
			setup: func(m *mocks) {
				allowed(m)
				m.providers.On("GetProviderByID", mock.Anything, "provider-id").Return(newProvider(models.GitLabProviderType, false), nil)
				m.transactions.On("BeginTx", mock.Anything).Return(auth.WithCaller(t.Context(), vcsTestUserCaller()), nil)
				m.transactions.On("RollbackTx", mock.Anything).Return(nil)
				m.transactions.On("CommitTx", mock.Anything).Return(nil)
				m.links.On("UpdateLink", mock.Anything, mock.Anything).Return(updatedLink, nil)
			},
			expectGitLabToken: true,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			m := &mocks{
				caller:       auth.NewMockCaller(t),
				providers:    db.NewMockVCSProviders(t),
				links:        db.NewMockWorkspaceVCSProviderLinks(t),
				transactions: db.NewMockTransactions(t),
				provider:     NewMockProvider(t),
			}
			m.caller.On("UnauthorizedError", mock.Anything, false).Return(errors.New("not found", errors.WithErrorCode(errors.ENotFound))).Maybe()
			test.setup(m)

			dbClient := &db.Client{VCSProviders: m.providers, WorkspaceVCSProviderLinks: m.links, Transactions: m.transactions}
			rec := audittest.Stub(t, dbClient)

			testLogger, _ := logger.NewForTest()
			service := newService(
				testLogger,
				dbClient,
				nil,
				map[models.VCSProviderType]Provider{models.GitHubProviderType: m.provider, models.GitLabProviderType: m.provider},
				nil, nil, nil, nil, "https://tharsis.domain", 0,
			)

			ctx := t.Context()
			if test.withCaller {
				ctx = auth.WithCaller(ctx, m.caller)
			}

			response, err := service.ResetWorkspaceVCSProviderLinkWebhookToken(ctx, &ResetWorkspaceVCSProviderLinkWebhookTokenInput{LinkID: resourceUUID})
			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				return
			}

			require.NoError(t, err)
			require.NotNil(t, response.Link)

			assert.Equal(t, []audit.Action{audit.ActionWorkspaceVCSProviderLinkUpdate}, rec.Actions())
			assert.JSONEq(t, fmt.Sprintf(`{"changed_fields":["webhook_token"],"repository_path":%q,"branch":%q}`,
				response.Link.RepositoryPath, response.Link.Branch), string(rec.Event(audit.ActionWorkspaceVCSProviderLinkUpdate).Details))

			if test.expectNoWebhookDetails {
				assert.Nil(t, response.WebhookURL)
				assert.Nil(t, response.WebhookToken)
			}

			if test.expectWebhookURL != "" {
				require.NotNil(t, response.WebhookURL)
				assert.Contains(t, *response.WebhookURL, test.expectWebhookURL)
				assert.Nil(t, response.WebhookToken)
			}

			if test.expectGitLabToken {
				require.NotNil(t, response.WebhookURL)
				assert.NotContains(t, *response.WebhookURL, "token=")
				assert.True(t, strings.HasPrefix(string(response.WebhookToken), "tsv_"))
			}
		})
	}
}

func TestBuildRunAnnotations(t *testing.T) {
	repositoryURL := "https://github.com/owner/repository"
	commitURL := repositoryURL + "/commit/" + sampleAfterCommit
	mergeRequestURL := repositoryURL + "/pull/12"
	branchRef := "refs/heads/feature/branch"
	tagRef := "refs/tags/v0.1"
	manualRef := "main"
	commitID := sampleAfterCommit
	longRef := strings.Repeat("a", 760)

	link := &models.WorkspaceVCSProviderLink{RepositoryPath: "owner/repository"}

	type testCase struct {
		name                string
		vcsEvent            *models.VCSEvent
		webhookInput        *ProcessWebhookEventInput
		commitURLErr        error
		expectBuildCommit   bool
		expectedAnnotations []*models.RunAnnotation
	}

	testCases := []testCase{
		{
			name: "branch push",
			vcsEvent: &models.VCSEvent{
				Type:                models.BranchEventType,
				SourceReferenceName: &branchRef,
				CommitID:            &commitID,
				RepositoryURL:       repositoryURL,
			},
			webhookInput: &ProcessWebhookEventInput{
				Sender: "jane",
			},
			expectBuildCommit: true,
			expectedAnnotations: []*models.RunAnnotation{
				{Key: "vcs-event", Value: "push"},
				{Key: "repository", Value: "owner/repository", Link: &repositoryURL},
				{Key: "ref", Value: "feature/branch"},
				{Key: "commit", Value: commitID, Link: &commitURL},
			},
		},
		{
			name: "tag push without a sender",
			vcsEvent: &models.VCSEvent{
				Type:                models.TagEventType,
				SourceReferenceName: &tagRef,
				CommitID:            &commitID,
				RepositoryURL:       repositoryURL,
			},
			webhookInput:      &ProcessWebhookEventInput{},
			expectBuildCommit: true,
			expectedAnnotations: []*models.RunAnnotation{
				{Key: "vcs-event", Value: "tag"},
				{Key: "repository", Value: "owner/repository", Link: &repositoryURL},
				{Key: "ref", Value: "v0.1"},
				{Key: "commit", Value: commitID, Link: &commitURL},
			},
		},
		{
			name: "merge request",
			vcsEvent: &models.VCSEvent{
				Type:                models.MergeRequestEventType,
				SourceReferenceName: new("feature/branch"),
				CommitID:            &commitID,
				RepositoryURL:       repositoryURL,
			},
			webhookInput: &ProcessWebhookEventInput{
				MergeRequestNumber: 12,
				MergeRequestURL:    mergeRequestURL,
				TargetBranch:       "main",
				Sender:             "jane",
			},
			expectBuildCommit: true,
			expectedAnnotations: []*models.RunAnnotation{
				{Key: "vcs-event", Value: "merge-request"},
				{Key: "repository", Value: "owner/repository", Link: &repositoryURL},
				{Key: "ref", Value: "feature/branch"},
				{Key: "commit", Value: commitID, Link: &commitURL},
				{Key: "merge-request", Value: "12", Link: &mergeRequestURL},
				{Key: "target-branch", Value: "main"},
			},
		},
		{
			name: "merge request with a non-web URL drops the link",
			vcsEvent: &models.VCSEvent{
				Type:          models.MergeRequestEventType,
				RepositoryURL: repositoryURL,
			},
			webhookInput: &ProcessWebhookEventInput{
				MergeRequestNumber: 12,
				MergeRequestURL:    "javascript:alert(1)",
				TargetBranch:       "main",
			},
			expectedAnnotations: []*models.RunAnnotation{
				{Key: "vcs-event", Value: "merge-request"},
				{Key: "repository", Value: "owner/repository", Link: &repositoryURL},
				{Key: "merge-request", Value: "12"},
				{Key: "target-branch", Value: "main"},
			},
		},
		{
			name: "manual run of a ref",
			vcsEvent: &models.VCSEvent{
				Type:                models.ManualEventType,
				SourceReferenceName: &manualRef,
				RepositoryURL:       repositoryURL,
			},
			expectedAnnotations: []*models.RunAnnotation{
				{Key: "vcs-event", Value: "manual"},
				{Key: "repository", Value: "owner/repository", Link: &repositoryURL},
				{Key: "ref", Value: "main"},
			},
		},
		{
			name: "manual run of a commit whose URL can't be built",
			vcsEvent: &models.VCSEvent{
				Type:          models.ManualEventType,
				CommitID:      &commitID,
				RepositoryURL: repositoryURL,
			},
			commitURLErr:      errors.New("bad url"),
			expectBuildCommit: true,
			expectedAnnotations: []*models.RunAnnotation{
				{Key: "vcs-event", Value: "manual"},
				{Key: "repository", Value: "owner/repository", Link: &repositoryURL},
				{Key: "commit", Value: commitID},
			},
		},
		{
			name: "annotations that don't fit within the size limit are skipped",
			vcsEvent: &models.VCSEvent{
				Type:          models.MergeRequestEventType,
				CommitID:      &commitID,
				RepositoryURL: repositoryURL,
			},
			webhookInput: &ProcessWebhookEventInput{
				MergeRequestNumber: 12,
				TargetBranch:       longRef,
			},
			expectBuildCommit: true,
			expectedAnnotations: []*models.RunAnnotation{
				{Key: "vcs-event", Value: "merge-request"},
				{Key: "repository", Value: "owner/repository", Link: &repositoryURL},
				{Key: "commit", Value: commitID, Link: &commitURL},
				{Key: "merge-request", Value: "12"},
			},
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			mockProvider := NewMockProvider(t)

			if test.expectBuildCommit {
				builtURL := commitURL
				if test.commitURLErr != nil {
					builtURL = ""
				}

				mockProvider.On("BuildCommitURL", &types.BuildCommitURLInput{
					RepositoryURL: repositoryURL,
					CommitID:      commitID,
				}).Return(builtURL, test.commitURLErr)
			}

			annotations := buildRunAnnotations(mockProvider, link, test.vcsEvent, test.webhookInput, nil)

			assert.Equal(t, test.expectedAnnotations, annotations)
			assert.Nil(t, (&models.Run{Annotations: annotations}).Validate())
		})
	}
}

// vcsTestUserCaller returns a concrete user caller, which the audit write records and writes activity events for.
func vcsTestUserCaller() *auth.UserCaller {
	return auth.NewUserCaller(&models.User{
		Metadata: models.ResourceMetadata{ID: "0193a1b2-0000-7000-8000-0000000000ff"},
		Username: "user1",
	}, nil, nil, nil, nil)
}

// vcsTestAssertActivity asserts that one activity event was written, with these fields, and returns it.
func vcsTestAssertActivity(
	t *testing.T,
	rec *audittest.Recorder,
	action models.ActivityEventAction,
	targetType models.ActivityEventTargetType,
	targetID string,
	namespacePath string,
) []*models.ActivityEvent {
	t.Helper()

	activityEvents := rec.ActivityEvents()
	require.Len(t, activityEvents, 1)
	assert.Equal(t, action, activityEvents[0].Action)
	assert.Equal(t, targetType, activityEvents[0].TargetType)
	assert.Equal(t, targetID, activityEvents[0].TargetID)
	assert.Equal(t, &namespacePath, activityEvents[0].NamespacePath)
	return activityEvents
}

func TestBuildRunAnnotationsWithUserAnnotations(t *testing.T) {
	repositoryURL := "https://github.com/owner/repository"
	manualRef := "main"
	link := &models.WorkspaceVCSProviderLink{RepositoryPath: "owner/repository"}
	vcsEvent := &models.VCSEvent{
		Type:                models.ManualEventType,
		SourceReferenceName: &manualRef,
		RepositoryURL:       repositoryURL,
	}

	userAnnotations := func(count int) []*models.RunAnnotation {
		annotations := []*models.RunAnnotation{}
		for i := 0; i < count; i++ {
			annotations = append(annotations, &models.RunAnnotation{Key: fmt.Sprintf("key%d", i), Value: "value"})
		}
		return annotations
	}

	testCases := []struct {
		name            string
		userAnnotations []*models.RunAnnotation
		expectedVCSKeys []string
	}{
		{
			name:            "room for every VCS annotation",
			userAnnotations: userAnnotations(2),
			expectedVCSKeys: []string{"vcs-event", "repository", "ref"},
		},
		{
			name:            "room for only some VCS annotations",
			userAnnotations: userAnnotations(models.MaxRunAnnotations - 1),
			expectedVCSKeys: []string{"vcs-event"},
		},
		{
			name:            "user annotations fill every slot",
			userAnnotations: userAnnotations(models.MaxRunAnnotations),
			expectedVCSKeys: []string{},
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			annotations := buildRunAnnotations(NewMockProvider(t), link, vcsEvent, nil, test.userAnnotations)

			// The user's annotations are always kept, first and unchanged.
			require.GreaterOrEqual(t, len(annotations), len(test.userAnnotations))
			assert.Equal(t, test.userAnnotations, annotations[:len(test.userAnnotations)])

			vcsKeys := []string{}
			for _, annotation := range annotations[len(test.userAnnotations):] {
				vcsKeys = append(vcsKeys, annotation.Key)
			}
			assert.Equal(t, test.expectedVCSKeys, vcsKeys)

			// The run is never rejected for having too many annotations.
			assert.Nil(t, (&models.Run{Annotations: annotations}).Validate())
		})
	}
}
