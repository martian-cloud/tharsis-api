package providerregistry

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/packet"
	"github.com/aws/smithy-go/ptr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit/audittest"
	coreprovider "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/providerregistry"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/limits"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models/types"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/pagination"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

func TestGetProviderByID(t *testing.T) {
	providerID := "provider-1"
	groupID := "group-1"

	type testCase struct {
		name          string
		provider      *models.TerraformProvider
		authError     error
		expectErrCode errors.CodeType
	}

	testCases := []testCase{
		{
			name: "get private provider by ID",
			provider: &models.TerraformProvider{
				Metadata: models.ResourceMetadata{
					ID: providerID,
				},
				GroupID: groupID,
				Private: true,
			},
		},
		{
			name: "get public provider by ID",
			provider: &models.TerraformProvider{
				Metadata: models.ResourceMetadata{
					ID: providerID,
				},
				GroupID: groupID,
			},
		},
		{
			name: "subject does not have access to private provider",
			provider: &models.TerraformProvider{
				Metadata: models.ResourceMetadata{
					ID: providerID,
				},
				GroupID: groupID,
				Private: true,
			},
			authError:     errors.New("Forbidden", errors.WithErrorCode(errors.EForbidden)),
			expectErrCode: errors.EForbidden,
		},
		{
			name:          "provider not found",
			expectErrCode: errors.ENotFound,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx := t.Context()

			mockCaller := auth.NewMockCaller(t)
			mockProviders := db.NewMockTerraformProviders(t)

			mockProviders.On("GetProviderByID", mock.Anything, providerID).Return(test.provider, nil)

			if test.provider != nil && test.provider.Private {
				mockCaller.On("RequireAccessToInheritableResource", mock.Anything, types.TerraformProviderModelType, mock.Anything).Return(test.authError)
			}

			dbClient := &db.Client{
				TerraformProviders: mockProviders,
			}

			service := &service{
				dbClient: dbClient,
			}

			provider, err := service.GetProviderByID(auth.WithCaller(ctx, mockCaller), providerID)

			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err))
				return
			}

			require.NoError(t, err)
			assert.Equal(t, test.provider, provider)
		})
	}
}

func TestGetProviderByTRN(t *testing.T) {
	providerTRN := trn.TypeTerraformProvider.Build("group/provider")
	providerID := "provider-1"
	groupID := "group-1"

	type testCase struct {
		name          string
		provider      *models.TerraformProvider
		authError     error
		expectErrCode errors.CodeType
	}

	testCases := []testCase{
		{
			name: "get private provider by TRN",
			provider: &models.TerraformProvider{
				Metadata: models.ResourceMetadata{
					ID:  providerID,
					TRN: providerTRN,
				},
				GroupID: groupID,
				Private: true,
			},
		},
		{
			name: "get public provider by TRN",
			provider: &models.TerraformProvider{
				Metadata: models.ResourceMetadata{
					ID:  providerID,
					TRN: providerTRN,
				},
				GroupID: groupID,
			},
		},
		{
			name: "subject does not have access to private provider",
			provider: &models.TerraformProvider{
				Metadata: models.ResourceMetadata{
					ID:  providerID,
					TRN: providerTRN,
				},
				GroupID: groupID,
				Private: true,
			},
			authError:     errors.New("Forbidden", errors.WithErrorCode(errors.EForbidden)),
			expectErrCode: errors.EForbidden,
		},
		{
			name:          "provider not found",
			expectErrCode: errors.ENotFound,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx := t.Context()

			mockCaller := auth.NewMockCaller(t)
			mockProviders := db.NewMockTerraformProviders(t)

			mockProviders.On("GetProviderByTRN", mock.Anything, providerTRN).Return(test.provider, nil)

			if test.provider != nil && test.provider.Private {
				mockCaller.On("RequireAccessToInheritableResource", mock.Anything, types.TerraformProviderModelType, mock.Anything).Return(test.authError)
			}

			dbClient := &db.Client{
				TerraformProviders: mockProviders,
			}

			service := &service{
				dbClient: dbClient,
			}

			provider, err := service.GetProviderByTRN(auth.WithCaller(ctx, mockCaller), providerTRN)

			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err))
				return
			}

			require.NoError(t, err)
			assert.Equal(t, test.provider, provider)
		})
	}
}

func TestGetProviderVersionByID(t *testing.T) {
	versionID := "version-1"
	providerID := "provider-1"
	groupID := "group-1"

	type testCase struct {
		name          string
		version       *models.TerraformProviderVersion
		isPrivate     bool
		authError     error
		expectErrCode errors.CodeType
	}

	testCases := []testCase{
		{
			name: "get version for private provider by ID",
			version: &models.TerraformProviderVersion{
				Metadata: models.ResourceMetadata{
					ID: versionID,
				},
				ProviderID: providerID,
			},
			isPrivate: true,
		},
		{
			name: "get version for public provider by ID",
			version: &models.TerraformProviderVersion{
				Metadata: models.ResourceMetadata{
					ID: versionID,
				},
				ProviderID: providerID,
			},
		},
		{
			name: "subject does not have access to private provider version",
			version: &models.TerraformProviderVersion{
				Metadata: models.ResourceMetadata{
					ID: versionID,
				},
				ProviderID: providerID,
			},
			isPrivate:     true,
			authError:     errors.New("Forbidden", errors.WithErrorCode(errors.EForbidden)),
			expectErrCode: errors.EForbidden,
		},
		{
			name:          "provider version not found",
			expectErrCode: errors.ENotFound,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx := t.Context()

			mockCaller := auth.NewMockCaller(t)
			mockProviders := db.NewMockTerraformProviders(t)
			mockProviderVersions := db.NewMockTerraformProviderVersions(t)

			mockProviderVersions.On("GetProviderVersionByID", mock.Anything, versionID).Return(test.version, nil)

			if test.version != nil {
				mockProviders.On("GetProviderByID", mock.Anything, test.version.ProviderID).Return(&models.TerraformProvider{
					Metadata: models.ResourceMetadata{ID: test.version.ProviderID},
					GroupID:  groupID,
					Private:  test.isPrivate,
				}, nil)
			}

			if test.isPrivate {
				mockCaller.On("RequireAccessToInheritableResource", mock.Anything, types.TerraformProviderModelType, mock.Anything).Return(test.authError)
			}

			dbClient := &db.Client{
				TerraformProviders:        mockProviders,
				TerraformProviderVersions: mockProviderVersions,
			}

			service := &service{
				dbClient: dbClient,
			}

			version, err := service.GetProviderVersionByID(auth.WithCaller(ctx, mockCaller), versionID)

			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err))
				return
			}

			require.NoError(t, err)
			assert.Equal(t, test.version, version)
		})
	}
}

func TestGetProviderVersionByTRN(t *testing.T) {
	sampleVersion := &models.TerraformProviderVersion{
		Metadata: models.ResourceMetadata{
			ID:  "version-1",
			TRN: trn.TypeTerraformProviderVersion.Build("group/provider/0.1.0"),
		},
		ProviderID: "provider-1",
	}

	groupID := "group-1"

	type testCase struct {
		name          string
		version       *models.TerraformProviderVersion
		isPrivate     bool
		authError     error
		expectErrCode errors.CodeType
	}

	testCases := []testCase{
		{
			name:      "get version for private provider by TRN",
			isPrivate: true,
			version:   sampleVersion,
		},
		{
			name:    "get version for public provider by TRN",
			version: sampleVersion,
		},
		{
			name:          "subject does not have access to private provider version",
			isPrivate:     true,
			version:       sampleVersion,
			authError:     errors.New("Forbidden", errors.WithErrorCode(errors.EForbidden)),
			expectErrCode: errors.EForbidden,
		},
		{
			name:          "provider version not found",
			expectErrCode: errors.ENotFound,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx := t.Context()

			mockCaller := auth.NewMockCaller(t)
			mockProviders := db.NewMockTerraformProviders(t)
			mockProviderVersions := db.NewMockTerraformProviderVersions(t)

			mockProviderVersions.On("GetProviderVersionByTRN", mock.Anything, sampleVersion.Metadata.TRN).Return(test.version, nil)

			if test.version != nil {
				mockProviders.On("GetProviderByID", mock.Anything, sampleVersion.ProviderID).Return(&models.TerraformProvider{
					Metadata: models.ResourceMetadata{ID: sampleVersion.ProviderID},
					GroupID:  groupID,
					Private:  test.isPrivate,
				}, nil)
			}

			if test.isPrivate {
				mockCaller.On("RequireAccessToInheritableResource", mock.Anything, types.TerraformProviderModelType, mock.Anything).Return(test.authError)
			}

			dbClient := &db.Client{
				TerraformProviders:        mockProviders,
				TerraformProviderVersions: mockProviderVersions,
			}

			service := &service{
				dbClient: dbClient,
			}

			providerVersion, err := service.GetProviderVersionByTRN(auth.WithCaller(ctx, mockCaller), sampleVersion.Metadata.TRN)

			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err))
				return
			}

			require.NoError(t, err)
			assert.Equal(t, test.version, providerVersion)
		})
	}
}

func TestGetProviderPlatformByID(t *testing.T) {
	platformID := "platform-1"
	versionID := "version-1"
	providerID := "provider-1"
	groupID := "group-1"

	type testCase struct {
		name          string
		platform      *models.TerraformProviderPlatform
		isPrivate     bool
		authError     error
		expectErrCode errors.CodeType
	}

	testCases := []testCase{
		{
			name: "get platform for private provider by ID",
			platform: &models.TerraformProviderPlatform{
				Metadata: models.ResourceMetadata{
					ID: platformID,
				},
				ProviderVersionID: versionID,
			},
			isPrivate: true,
		},
		{
			name: "get platform for public provider by ID",
			platform: &models.TerraformProviderPlatform{
				Metadata: models.ResourceMetadata{
					ID: platformID,
				},
				ProviderVersionID: versionID,
			},
		},
		{
			name: "subject does not have access to private provider platform",
			platform: &models.TerraformProviderPlatform{
				Metadata: models.ResourceMetadata{
					ID: platformID,
				},
				ProviderVersionID: versionID,
			},
			isPrivate:     true,
			authError:     errors.New("Forbidden", errors.WithErrorCode(errors.EForbidden)),
			expectErrCode: errors.EForbidden,
		},
		{
			name:          "provider platform not found",
			expectErrCode: errors.ENotFound,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx := t.Context()

			mockCaller := auth.NewMockCaller(t)
			mockProviders := db.NewMockTerraformProviders(t)
			mockProviderVersions := db.NewMockTerraformProviderVersions(t)
			mockProviderPlatforms := db.NewMockTerraformProviderPlatforms(t)

			mockProviderPlatforms.On("GetProviderPlatformByID", mock.Anything, platformID).Return(test.platform, nil)

			if test.platform != nil {
				mockProviderVersions.On("GetProviderVersionByID", mock.Anything, test.platform.ProviderVersionID).Return(&models.TerraformProviderVersion{
					Metadata:   models.ResourceMetadata{ID: test.platform.ProviderVersionID},
					ProviderID: providerID,
				}, nil)

				mockProviders.On("GetProviderByID", mock.Anything, providerID).Return(&models.TerraformProvider{
					Metadata: models.ResourceMetadata{ID: providerID},
					GroupID:  groupID,
					Private:  test.isPrivate,
				}, nil)
			}

			if test.isPrivate {
				mockCaller.On("RequireAccessToInheritableResource", mock.Anything, types.TerraformProviderModelType, mock.Anything).Return(test.authError)
			}

			dbClient := &db.Client{
				TerraformProviders:         mockProviders,
				TerraformProviderVersions:  mockProviderVersions,
				TerraformProviderPlatforms: mockProviderPlatforms,
			}

			service := &service{
				dbClient: dbClient,
			}

			platform, err := service.GetProviderPlatformByID(auth.WithCaller(ctx, mockCaller), platformID)

			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err))
				return
			}

			require.NoError(t, err)
			assert.Equal(t, test.platform, platform)
		})
	}
}

func TestGetProviderPlatformByTRN(t *testing.T) {
	samplePlatform := &models.TerraformProviderPlatform{
		Metadata: models.ResourceMetadata{
			ID:  "platform-1",
			TRN: trn.TypeTerraformProviderPlatform.Build("group/provider/0.1.0/terraform/aws"),
		},
		ProviderVersionID: "version-1",
	}

	groupID := "group-1"

	type testCase struct {
		name          string
		platform      *models.TerraformProviderPlatform
		isPrivate     bool
		authError     error
		expectErrCode errors.CodeType
	}

	testCases := []testCase{
		{
			name:      "get platform for private provider by TRN",
			isPrivate: true,
			platform:  samplePlatform,
		},
		{
			name:     "get platform for public provider by TRN",
			platform: samplePlatform,
		},
		{
			name:          "subject does not have access to private provider platform",
			isPrivate:     true,
			platform:      samplePlatform,
			authError:     errors.New("Forbidden", errors.WithErrorCode(errors.EForbidden)),
			expectErrCode: errors.EForbidden,
		},
		{
			name:          "provider platform not found",
			expectErrCode: errors.ENotFound,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx := t.Context()

			mockCaller := auth.NewMockCaller(t)
			mockProviders := db.NewMockTerraformProviders(t)
			mockProviderVersions := db.NewMockTerraformProviderVersions(t)
			mockProviderPlatforms := db.NewMockTerraformProviderPlatforms(t)

			mockProviderPlatforms.On("GetProviderPlatformByTRN", mock.Anything, samplePlatform.Metadata.TRN).Return(test.platform, nil)

			if test.platform != nil {
				mockProviderVersions.On("GetProviderVersionByID", mock.Anything, samplePlatform.ProviderVersionID).Return(&models.TerraformProviderVersion{
					Metadata:   models.ResourceMetadata{ID: samplePlatform.ProviderVersionID},
					ProviderID: "provider-1",
				}, nil)

				mockProviders.On("GetProviderByID", mock.Anything, "provider-1").Return(&models.TerraformProvider{
					Metadata: models.ResourceMetadata{ID: "provider-1"},
					GroupID:  groupID,
					Private:  test.isPrivate,
				}, nil)
			}

			if test.isPrivate {
				mockCaller.On("RequireAccessToInheritableResource", mock.Anything, types.TerraformProviderModelType, mock.Anything).Return(test.authError)
			}

			dbClient := &db.Client{
				TerraformProviders:         mockProviders,
				TerraformProviderVersions:  mockProviderVersions,
				TerraformProviderPlatforms: mockProviderPlatforms,
			}

			service := &service{
				dbClient: dbClient,
			}

			providerPlatform, err := service.GetProviderPlatformByTRN(auth.WithCaller(ctx, mockCaller), samplePlatform.Metadata.TRN)

			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err))
				return
			}

			require.NoError(t, err)
			assert.Equal(t, test.platform, providerPlatform)
		})
	}
}

func TestCreateProvider(t *testing.T) {
	groupID := "group123"

	// Test cases
	tests := []struct {
		authError               error
		group                   *models.Group
		expectCreatedProvider   *models.TerraformProvider
		name                    string
		expectErrCode           errors.CodeType
		input                   CreateProviderInput
		limit                   int
		injectProvidersPerGroup int32
		exceedsLimit            bool
	}{
		{
			name: "create provider in root group",
			input: CreateProviderInput{
				Name:          "test-provider",
				RepositoryURL: "https://github.com/owner/repository",
				GroupID:       groupID,
				Private:       true,
			},
			group: &models.Group{
				ParentID: "",
				FullPath: "root-group",
			},
			expectCreatedProvider: &models.TerraformProvider{
				Name:          "test-provider",
				RepositoryURL: "https://github.com/owner/repository",
				GroupID:       groupID,
				RootGroupID:   groupID,
				Private:       true,
				CreatedBy:     mockCallerActor().WithSubject("mockSubject"),
			},
			limit:                   5,
			injectProvidersPerGroup: 5,
		},
		{
			name: "create provider in nested group",
			input: CreateProviderInput{
				Name:          "test-provider",
				RepositoryURL: "https://github.com/owner/repository",
				GroupID:       groupID,
				Private:       true,
			},
			group: &models.Group{
				ParentID: "root-group",
				FullPath: "root-group/group-1",
			},
			expectCreatedProvider: &models.TerraformProvider{
				Name:          "test-provider",
				RepositoryURL: "https://github.com/owner/repository",
				GroupID:       groupID,
				RootGroupID:   "root-group",
				Private:       true,
				CreatedBy:     mockCallerActor().WithSubject("mockSubject"),
			},
			limit:                   5,
			injectProvidersPerGroup: 5,
		},
		{
			name: "subject does not have deployer role",
			input: CreateProviderInput{
				Name:          "test-provider",
				RepositoryURL: "https://github.com/owner/repository",
				GroupID:       groupID,
				Private:       true,
			},
			authError:     errors.New("Unauthorized", errors.WithErrorCode(errors.EForbidden)),
			expectErrCode: errors.EForbidden,
		},
		{
			name: "exceeds limit",
			input: CreateProviderInput{
				Name:          "test-provider",
				RepositoryURL: "https://github.com/owner/repository",
				GroupID:       groupID,
				Private:       true,
			},
			group: &models.Group{
				ParentID: "",
			},
			expectCreatedProvider: &models.TerraformProvider{
				Name:          "test-provider",
				RepositoryURL: "https://github.com/owner/repository",
				GroupID:       groupID,
				RootGroupID:   groupID,
				Private:       true,
				CreatedBy:     mockCallerActor().WithSubject("mockSubject"),
			},
			limit:                   5,
			injectProvidersPerGroup: 6,
			exceedsLimit:            true,
			expectErrCode:           errors.EInvalid,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockCaller := auth.MockCaller{}
			mockCaller.Test(t)

			mockCaller.On("RequirePermission", mock.Anything, models.CreateTerraformProviderPermission, mock.Anything).Return(test.authError)
			mockCaller.On("GetActor").Return(mockCallerActor().WithSubject("mockSubject"))

			mockTransactions := db.NewMockTransactions(t)
			mockProviders := db.NewMockTerraformProviders(t)
			mockGroups := db.NewMockGroups(t)
			mockResourceLimits := db.NewMockResourceLimits(t)

			if test.authError == nil {
				mockTransactions.On("BeginTx", mock.Anything).Return(auth.WithCaller(ctx, testUserCaller()), nil)
				mockTransactions.On("RollbackTx", mock.Anything).Return(nil)
				if !test.exceedsLimit {
					mockTransactions.On("CommitTx", mock.Anything).Return(nil)
				}
			}

			if test.expectCreatedProvider != nil {
				mockProviders.On("CreateProvider", mock.Anything, test.expectCreatedProvider).
					Return(func(_ context.Context, p *models.TerraformProvider) (*models.TerraformProvider, error) {
						created := *p
						created.Metadata.ID = testProviderID
						return &created, nil
					})
			}

			if test.group != nil {
				mockGroups.On("GetGroupByID", mock.Anything, mock.Anything).Return(test.group, nil)
			}

			if test.group != nil && test.group.ParentID != "" {
				mockGroups.On("GetGroupByTRN", mock.Anything, trn.TypeGroup.Build(test.group.GetRootGroupPath())).Return(&models.Group{
					Metadata: models.ResourceMetadata{ID: "root-group"},
				}, nil)
			}

			dbClient := db.Client{
				Transactions:       mockTransactions,
				TerraformProviders: mockProviders,
				Groups:             mockGroups,
				ResourceLimits:     mockResourceLimits,
			}
			rec := audittest.Stub(t, &dbClient)

			// Called inside transaction to check resource limits.
			if test.limit > 0 {
				mockProviders.On("GetProviders", mock.Anything, mock.Anything).Return(&db.GetProvidersInput{
					Filter: &db.TerraformProviderFilter{
						GroupID: &groupID,
					},
					PaginationOptions: &pagination.Options{
						First: ptr.Int32(0),
					},
				}).Return(func(ctx context.Context, input *db.GetProvidersInput) *db.ProvidersResult {
					_ = ctx
					_ = input

					return &db.ProvidersResult{
						PageInfo: &pagination.PageInfo{
							TotalCount: pagination.StaticCount(test.injectProvidersPerGroup),
						},
					}
				}, nil)

				mockResourceLimits.On("GetResourceLimit", mock.Anything, mock.Anything).
					Return(&models.ResourceLimit{Value: test.limit}, nil)
			}

			testLogger, _ := logger.NewForTest()

			service := NewService(testLogger, &dbClient, limits.NewLimitChecker(&dbClient), nil)

			provider, err := service.CreateProvider(auth.WithCaller(ctx, &mockCaller), &test.input)
			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err))
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			expected := *test.expectCreatedProvider
			expected.Metadata.ID = testProviderID
			assert.Equal(t, &expected, provider)

			require.Equal(t, []audit.Action{audit.ActionTerraformProviderCreate}, rec.Actions())
			assert.JSONEq(t, `{"private":true}`, string(rec.Event(audit.ActionTerraformProviderCreate).Details))
			testRequireActivity(t, rec, models.ActionCreate, models.TargetTerraformProvider, testProviderID, test.group.FullPath)
		})
	}
}

func TestCreateProviderVersion(t *testing.T) {
	providerID := testProviderID
	groupID := "group123"
	currentTime := time.Now().UTC()

	// Test cases
	tests := []struct {
		latestProviderVersion        *models.TerraformProviderVersion
		expectUpdatedProviderVersion *models.TerraformProviderVersion
		expectCreatedProviderVersion *models.TerraformProviderVersion
		name                         string
		expectErrorCode              errors.CodeType
		input                        CreateProviderVersionInput
		limit                        int
		injectVersionsPerProvider    int32
		exceedsLimit                 bool
	}{
		{
			name: "existing latest is a pre-release and new version is not a pre-release",
			input: CreateProviderVersionInput{
				SemanticVersion: "0.1.0",
				ProviderID:      providerID,
			},
			latestProviderVersion: &models.TerraformProviderVersion{
				SemanticVersion: "1.0.0-pre",
				Latest:          true,
			},
			expectUpdatedProviderVersion: &models.TerraformProviderVersion{
				SemanticVersion: "1.0.0-pre",
				Latest:          false,
			},
			expectCreatedProviderVersion: &models.TerraformProviderVersion{
				Metadata: models.ResourceMetadata{
					CreationTimestamp: &currentTime,
				},
				SemanticVersion: "0.1.0",
				Latest:          true,
			},
			limit:                     5,
			injectVersionsPerProvider: 5,
		},
		{
			name: "existing latest is not a pre-release and new version is a pre-release",
			input: CreateProviderVersionInput{
				SemanticVersion: "1.0.0-pre",
				ProviderID:      providerID,
			},
			latestProviderVersion: &models.TerraformProviderVersion{
				SemanticVersion: "0.0.1",
				Latest:          true,
			},
			expectCreatedProviderVersion: &models.TerraformProviderVersion{
				Metadata: models.ResourceMetadata{
					CreationTimestamp: &currentTime,
				},
				SemanticVersion: "1.0.0-pre",
				Latest:          false,
			},
			limit:                     5,
			injectVersionsPerProvider: 5,
		},
		{
			name: "existing latest is a pre-release and new version is a pre-release",
			input: CreateProviderVersionInput{
				SemanticVersion: "1.0.0-pre",
				ProviderID:      providerID,
			},
			latestProviderVersion: &models.TerraformProviderVersion{
				SemanticVersion: "0.0.1-pre",
				Latest:          true,
			},
			expectUpdatedProviderVersion: &models.TerraformProviderVersion{
				SemanticVersion: "0.0.1-pre",
				Latest:          false,
			},
			expectCreatedProviderVersion: &models.TerraformProviderVersion{
				Metadata: models.ResourceMetadata{
					CreationTimestamp: &currentTime,
				},
				SemanticVersion: "1.0.0-pre",
				Latest:          true,
			},
			limit:                     5,
			injectVersionsPerProvider: 5,
		},
		{
			name: "existing latest is not a pre-release and new version is not a pre-release",
			input: CreateProviderVersionInput{
				SemanticVersion: "1.0.0",
				ProviderID:      providerID,
			},
			latestProviderVersion: &models.TerraformProviderVersion{
				SemanticVersion: "0.0.1",
				Latest:          true,
			},
			expectUpdatedProviderVersion: &models.TerraformProviderVersion{
				SemanticVersion: "0.0.1",
				Latest:          false,
			},
			expectCreatedProviderVersion: &models.TerraformProviderVersion{
				Metadata: models.ResourceMetadata{
					CreationTimestamp: &currentTime,
				},
				SemanticVersion: "1.0.0",
				Latest:          true,
			},
			limit:                     5,
			injectVersionsPerProvider: 5,
		},
		{
			name: "no current latest and new version is not a pre-release",
			input: CreateProviderVersionInput{
				SemanticVersion: "1.0.0",
				ProviderID:      providerID,
			},
			expectCreatedProviderVersion: &models.TerraformProviderVersion{
				Metadata: models.ResourceMetadata{
					CreationTimestamp: &currentTime,
				},
				SemanticVersion: "1.0.0",
				Latest:          true,
			},
			limit:                     5,
			injectVersionsPerProvider: 5,
		},
		{
			name: "no current latest and new version is a pre-release",
			input: CreateProviderVersionInput{
				SemanticVersion: "1.0.0-pre",
				ProviderID:      providerID,
			},
			expectCreatedProviderVersion: &models.TerraformProviderVersion{
				Metadata: models.ResourceMetadata{
					CreationTimestamp: &currentTime,
				},
				SemanticVersion: "1.0.0-pre",
				Latest:          true,
			},
			limit:                     5,
			injectVersionsPerProvider: 5,
		},
		{
			name: "exceeds limit",
			input: CreateProviderVersionInput{
				SemanticVersion: "1.0.0-pre",
				ProviderID:      providerID,
			},
			expectCreatedProviderVersion: &models.TerraformProviderVersion{
				Metadata: models.ResourceMetadata{
					CreationTimestamp: &currentTime,
				},
				SemanticVersion: "1.0.0-pre",
				Latest:          true,
			},
			limit:                     5,
			injectVersionsPerProvider: 6,
			exceedsLimit:              true,
			expectErrorCode:           errors.EInvalid,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockCaller := auth.MockCaller{}
			mockCaller.Test(t)

			mockCaller.On("RequirePermission", mock.Anything, models.UpdateTerraformProviderPermission, mock.Anything).Return(nil)
			mockCaller.On("GetActor").Return(mockCallerActor().WithSubject("mockSubject"))

			mockTransactions := db.MockTransactions{}
			mockTransactions.Test(t)

			mockProviders := db.MockTerraformProviders{}
			mockProviders.Test(t)

			mockProviderVersions := db.MockTerraformProviderVersions{}
			mockProviderVersions.Test(t)

			mockGroups := db.MockGroups{}
			mockGroups.Test(t)

			mockResourceLimits := db.NewMockResourceLimits(t)

			mockTransactions.On("BeginTx", mock.Anything).Return(auth.WithCaller(ctx, testUserCaller()), nil)
			mockTransactions.On("RollbackTx", mock.Anything).Return(nil)
			mockTransactions.On("CommitTx", mock.Anything).Return(nil)

			mockProviders.On("GetProviderByID", mock.Anything, providerID).Return(&models.TerraformProvider{
				Metadata: models.ResourceMetadata{
					ID:  providerID,
					TRN: trn.TypeTerraformProvider.Build("testgroup/testprovider"),
				},
				GroupID: groupID,
			}, nil)

			providerVersionsResult := db.ProviderVersionsResult{
				ProviderVersions: []models.TerraformProviderVersion{},
			}

			if test.latestProviderVersion != nil {
				providerVersionsResult.ProviderVersions = append(providerVersionsResult.ProviderVersions, *test.latestProviderVersion)
			}

			mockProviderVersions.On("GetProviderVersions", mock.Anything, &db.GetProviderVersionsInput{
				PaginationOptions: &pagination.Options{
					First: ptr.Int32(1),
				},
				Filter: &db.TerraformProviderVersionFilter{
					ProviderID: &providerID,
					Latest:     ptr.Bool(true),
				},
			}).Return(&providerVersionsResult, nil)

			if test.expectUpdatedProviderVersion != nil {
				mockProviderVersions.On("UpdateProviderVersion", mock.Anything, test.expectUpdatedProviderVersion).
					Return(test.expectUpdatedProviderVersion, nil)
			}

			// Verify the service sets the initial doc_processing_status
			//so the version is never persisted with an empty docs_processing_status.
			mockProviderVersions.On("CreateProviderVersion", mock.Anything, mock.MatchedBy(func(pv *models.TerraformProviderVersion) bool {
				return pv.DocsProcessingStatus == models.TerraformProviderVersionDocsProcessingStatusNotStarted
			})).
				Return(func(_ context.Context, _ *models.TerraformProviderVersion) (*models.TerraformProviderVersion, error) {
					created := *test.expectCreatedProviderVersion
					created.Metadata.ID = testProviderVersionID
					return &created, nil
				})

			mockGroups.On("GetGroupByID", mock.Anything, mock.Anything).Return(&models.Group{
				FullPath: "testGroupFullPath",
			}, nil)

			dbClient := db.Client{
				Transactions:              &mockTransactions,
				TerraformProviders:        &mockProviders,
				TerraformProviderVersions: &mockProviderVersions,
				Groups:                    &mockGroups,
				ResourceLimits:            mockResourceLimits,
			}
			rec := audittest.Stub(t, &dbClient)

			// Called inside transaction to check resource limits.
			if test.limit > 0 {
				mockProviderVersions.On("GetProviderVersions", mock.Anything, mock.Anything).Return(&db.GetProviderVersionsInput{
					Filter: &db.TerraformProviderVersionFilter{
						ProviderID: &test.input.ProviderID,
					},
					PaginationOptions: &pagination.Options{
						First: ptr.Int32(0),
					},
				}).Return(func(ctx context.Context, input *db.GetProviderVersionsInput) *db.ProviderVersionsResult {
					_ = ctx
					_ = input

					return &db.ProviderVersionsResult{PageInfo: &pagination.PageInfo{
						TotalCount: pagination.StaticCount(test.injectVersionsPerProvider),
					},
					}
				}, nil)

				mockResourceLimits.On("GetResourceLimit", mock.Anything, mock.Anything).
					Return(&models.ResourceLimit{Value: test.limit}, nil)
			}

			testLogger, _ := logger.NewForTest()

			service := NewService(testLogger, &dbClient, limits.NewLimitChecker(&dbClient), nil)

			providerVersion, err := service.CreateProviderVersion(auth.WithCaller(ctx, &mockCaller), &test.input)
			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			assert.Equal(t, test.expectCreatedProviderVersion.SemanticVersion, providerVersion.SemanticVersion)
			assert.Equal(t, test.expectCreatedProviderVersion.Latest, providerVersion.Latest)

			require.Equal(t, []audit.Action{audit.ActionTerraformProviderVersionCreate}, rec.Actions())
			event := rec.Event(audit.ActionTerraformProviderVersionCreate)
			assert.Equal(t, []string{testProviderVersionID, providerID}, testTargetIDs(event))
			assert.JSONEq(t, `{"version":"`+test.expectCreatedProviderVersion.SemanticVersion+`"}`, string(event.Details))
			testRequireActivity(t, rec, models.ActionCreate, models.TargetTerraformProviderVersion, testProviderVersionID, "testgroup")
		})
	}
}

func TestDeleteProviderVersion(t *testing.T) {
	providerID := testProviderID
	groupID := "group123"

	// Test cases
	tests := []struct {
		expectUpdatedProviderVersion *models.TerraformProviderVersion
		name                         string
		existingProviderVersions     []models.TerraformProviderVersion
		providerVersionToDelete      models.TerraformProviderVersion
	}{
		{
			name: "version to delete is the latest version",
			providerVersionToDelete: models.TerraformProviderVersion{
				Metadata:        models.ResourceMetadata{ID: testProviderVersionID},
				ProviderID:      providerID,
				SemanticVersion: "1.0.0",
				Latest:          true,
			},
			existingProviderVersions: []models.TerraformProviderVersion{
				{
					Metadata:        models.ResourceMetadata{ID: testProviderVersionID},
					ProviderID:      providerID,
					SemanticVersion: "1.0.0",
					Latest:          true,
				},
				{
					Metadata:        models.ResourceMetadata{ID: "2"},
					ProviderID:      providerID,
					SemanticVersion: "1.0.0-pre",
					Latest:          false,
				},
				{
					Metadata:        models.ResourceMetadata{ID: "2"},
					ProviderID:      providerID,
					SemanticVersion: "0.9.0",
					Latest:          false,
				},
			},
			expectUpdatedProviderVersion: &models.TerraformProviderVersion{
				Metadata:        models.ResourceMetadata{ID: "2"},
				ProviderID:      providerID,
				SemanticVersion: "0.9.0",
				Latest:          true,
			},
		},
		{
			name: "version to delete is not the latest version",
			providerVersionToDelete: models.TerraformProviderVersion{
				Metadata:        models.ResourceMetadata{ID: testProviderVersionID},
				ProviderID:      providerID,
				SemanticVersion: "1.0.0",
				Latest:          false,
			},
			existingProviderVersions: []models.TerraformProviderVersion{
				{
					Metadata:        models.ResourceMetadata{ID: testProviderVersionID},
					ProviderID:      providerID,
					SemanticVersion: "1.0.0",
					Latest:          false,
				},
				{
					Metadata:        models.ResourceMetadata{ID: "2"},
					ProviderID:      providerID,
					SemanticVersion: "1.0.1",
					Latest:          true,
				},
				{
					Metadata:        models.ResourceMetadata{ID: "2"},
					ProviderID:      providerID,
					SemanticVersion: "0.9.0",
					Latest:          false,
				},
			},
		},
		{
			name: "version to delete is the latest version and a pre-release",
			providerVersionToDelete: models.TerraformProviderVersion{
				Metadata:        models.ResourceMetadata{ID: testProviderVersionID},
				ProviderID:      providerID,
				SemanticVersion: "1.0.0-pre.2",
				Latest:          true,
			},
			existingProviderVersions: []models.TerraformProviderVersion{
				{
					Metadata:        models.ResourceMetadata{ID: testProviderVersionID},
					ProviderID:      providerID,
					SemanticVersion: "1.0.0-pre.2",
					Latest:          true,
				},
				{
					Metadata:        models.ResourceMetadata{ID: "2"},
					ProviderID:      providerID,
					SemanticVersion: "1.0.0-pre.1",
					Latest:          false,
				},
			},
			expectUpdatedProviderVersion: &models.TerraformProviderVersion{
				Metadata:        models.ResourceMetadata{ID: "2"},
				ProviderID:      providerID,
				SemanticVersion: "1.0.0-pre.1",
				Latest:          true,
			},
		},
		{
			name: "version to delete is the only version",
			providerVersionToDelete: models.TerraformProviderVersion{
				Metadata:        models.ResourceMetadata{ID: testProviderVersionID},
				ProviderID:      providerID,
				SemanticVersion: "1.0.0",
				Latest:          true,
			},
			existingProviderVersions: []models.TerraformProviderVersion{
				{
					Metadata:        models.ResourceMetadata{ID: testProviderVersionID},
					ProviderID:      providerID,
					SemanticVersion: "1.0.0",
					Latest:          true,
				},
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockCaller := auth.MockCaller{}
			mockCaller.Test(t)

			mockCaller.On("RequirePermission", mock.Anything, models.UpdateTerraformProviderPermission, mock.Anything).Return(nil)
			mockCaller.On("GetSubject").Return("mockSubject")

			mockTransactions := db.MockTransactions{}
			mockTransactions.Test(t)

			mockProviders := db.MockTerraformProviders{}
			mockProviders.Test(t)

			mockProviderVersions := db.MockTerraformProviderVersions{}
			mockProviderVersions.Test(t)

			mockTransactions.On("BeginTx", mock.Anything).Return(auth.WithCaller(ctx, &auth.SystemCaller{}), nil)
			mockTransactions.On("RollbackTx", mock.Anything).Return(nil)
			mockTransactions.On("CommitTx", mock.Anything).Return(nil)

			mockProviders.On("GetProviderByID", mock.Anything, providerID).Return(&models.TerraformProvider{
				Metadata: models.ResourceMetadata{
					ID:  providerID,
					TRN: trn.TypeTerraformProvider.Build("testgroup/testprovider"),
				},
				GroupID: groupID,
			}, nil)

			providerVersionsResult := db.ProviderVersionsResult{
				ProviderVersions: test.existingProviderVersions,
			}

			mockProviderVersions.On("GetProviderVersions", mock.Anything, &db.GetProviderVersionsInput{
				Filter: &db.TerraformProviderVersionFilter{
					ProviderID: &providerID,
				},
			}).Return(&providerVersionsResult, nil)

			if test.expectUpdatedProviderVersion != nil {
				mockProviderVersions.On("UpdateProviderVersion", mock.Anything, test.expectUpdatedProviderVersion).
					Return(test.expectUpdatedProviderVersion, nil)
			}

			mockProviderVersions.On("DeleteProviderVersion", mock.Anything, &test.providerVersionToDelete).Return(nil)

			dbClient := db.Client{
				Transactions:              &mockTransactions,
				TerraformProviders:        &mockProviders,
				TerraformProviderVersions: &mockProviderVersions,
			}
			rec := audittest.Stub(t, &dbClient)

			testLogger, _ := logger.NewForTest()

			service := NewService(testLogger, &dbClient, limits.NewLimitChecker(&dbClient), nil)

			err := service.DeleteProviderVersion(auth.WithCaller(ctx, &mockCaller), &test.providerVersionToDelete)
			if err != nil {
				t.Fatal(err)
			}

			require.Equal(t, []audit.Action{audit.ActionTerraformProviderVersionDelete}, rec.Actions())
			event := rec.Event(audit.ActionTerraformProviderVersionDelete)
			assert.Equal(t, []string{testProviderVersionID, testProviderID}, testTargetIDs(event))
			assert.JSONEq(t, `{"version":"`+test.providerVersionToDelete.SemanticVersion+`"}`, string(event.Details))
			assert.Empty(t, rec.ActivityEvents())
		})
	}
}

func TestCreateProviderPlatform(t *testing.T) {
	providerID := testProviderID
	providerVersionID := testProviderVersionID
	groupID := "group123"

	// Test cases
	tests := []struct {
		authError                     error
		expectCreatedProviderPlatform *models.TerraformProviderPlatform
		name                          string
		expectErrCode                 errors.CodeType
		input                         CreateProviderPlatformInput
		limit                         int
		injectPlatformsPerProvider    int32
		shouldDoTx                    bool
		exceedsLimit                  bool
	}{
		{
			name: "subject does not have deployer role",
			input: CreateProviderPlatformInput{
				ProviderVersionID: providerID,
			},
			authError:     errors.New("Unauthorized", errors.WithErrorCode(errors.EForbidden)),
			expectErrCode: errors.EForbidden,
		},
		{
			name: "should create provider platform",
			input: CreateProviderPlatformInput{
				ProviderVersionID: providerID,
				OperatingSystem:   "linux",
				Architecture:      "amd64",
				SHASum:            "some-sum",
				Filename:          "some-filename",
			},
			expectCreatedProviderPlatform: &models.TerraformProviderPlatform{
				ProviderVersionID: providerID,
				OperatingSystem:   "linux",
				Architecture:      "amd64",
				SHASum:            "some-sum",
				Filename:          "some-filename",
				CreatedBy:         mockCallerActor().WithSubject("mockSubject"),
				BinaryUploaded:    false,
			},
			limit:                      5,
			injectPlatformsPerProvider: 5,
			shouldDoTx:                 true,
		},
		{
			name: "invalid operating system",
			input: CreateProviderPlatformInput{
				ProviderVersionID: providerID,
				OperatingSystem:   "..",
				Architecture:      "amd64",
				SHASum:            "some-sum",
				Filename:          "some-filename",
			},
			expectErrCode: errors.EInvalid,
		},
		{
			name: "exceeds limit",
			input: CreateProviderPlatformInput{
				ProviderVersionID: providerID,
				OperatingSystem:   "linux",
				Architecture:      "amd64",
				SHASum:            "some-sum",
				Filename:          "some-filename",
			},
			expectCreatedProviderPlatform: &models.TerraformProviderPlatform{
				ProviderVersionID: providerID,
				OperatingSystem:   "linux",
				Architecture:      "amd64",
				SHASum:            "some-sum",
				Filename:          "some-filename",
				CreatedBy:         mockCallerActor().WithSubject("mockSubject"),
				BinaryUploaded:    false,
			},
			limit:                      5,
			injectPlatformsPerProvider: 6,
			shouldDoTx:                 true,
			exceedsLimit:               true,
			expectErrCode:              errors.EInvalid,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockCaller := auth.MockCaller{}
			mockCaller.Test(t)

			mockCaller.On("RequirePermission", mock.Anything, models.UpdateTerraformProviderPermission, mock.Anything).Return(test.authError)
			mockCaller.On("GetActor").Return(mockCallerActor().WithSubject("mockSubject"))

			mockProviders := db.NewMockTerraformProviders(t)
			mockProviderVersions := db.NewMockTerraformProviderVersions(t)
			mockProviderPlatforms := db.NewMockTerraformProviderPlatforms(t)
			mockTransactions := db.NewMockTransactions(t)
			mockResourceLimits := db.NewMockResourceLimits(t)

			mockProviders.On("GetProviderByID", mock.Anything, providerID).Return(&models.TerraformProvider{
				Metadata: models.ResourceMetadata{
					ID:  providerID,
					TRN: trn.TypeTerraformProvider.Build("testgroup/testprovider"),
				},
				GroupID: groupID,
			}, nil)

			mockProviderVersions.On("GetProviderVersionByID", mock.Anything, mock.Anything).Return(&models.TerraformProviderVersion{
				Metadata: models.ResourceMetadata{
					ID: providerVersionID,
				},
				ProviderID: providerID,
			}, nil)

			if test.expectErrCode == "" || test.exceedsLimit {
				mockProviderPlatforms.On("CreateProviderPlatform", mock.Anything, test.expectCreatedProviderPlatform).
					Return(func(_ context.Context, p *models.TerraformProviderPlatform) (*models.TerraformProviderPlatform, error) {
						created := *p
						created.Metadata.ID = testProviderPlatformID
						return &created, nil
					})
			}

			if test.shouldDoTx {
				mockTransactions.On("BeginTx", mock.Anything).Return(auth.WithCaller(ctx, &auth.SystemCaller{}), nil)
				mockTransactions.On("RollbackTx", mock.Anything).Return(nil)
				if !test.exceedsLimit {
					mockTransactions.On("CommitTx", mock.Anything).Return(nil)
				}
			}

			// Called inside transaction to check resource limits.
			if test.limit > 0 {
				mockProviderPlatforms.On("GetProviderPlatforms", mock.Anything, mock.Anything).Return(&db.GetProviderPlatformsInput{
					Filter: &db.TerraformProviderPlatformFilter{
						ProviderVersionID: &test.input.ProviderVersionID,
					},
					PaginationOptions: &pagination.Options{
						First: ptr.Int32(0),
					},
				}).Return(func(ctx context.Context, input *db.GetProviderPlatformsInput) *db.ProviderPlatformsResult {
					_ = ctx
					_ = input

					return &db.ProviderPlatformsResult{
						PageInfo: &pagination.PageInfo{
							TotalCount: pagination.StaticCount(test.injectPlatformsPerProvider),
						},
					}
				}, nil)

				mockResourceLimits.On("GetResourceLimit", mock.Anything, mock.Anything).
					Return(&models.ResourceLimit{Value: test.limit}, nil)
			}

			dbClient := db.Client{
				TerraformProviders:         mockProviders,
				TerraformProviderVersions:  mockProviderVersions,
				TerraformProviderPlatforms: mockProviderPlatforms,
				Transactions:               mockTransactions,
				ResourceLimits:             mockResourceLimits,
			}
			rec := audittest.Stub(t, &dbClient)

			testLogger, _ := logger.NewForTest()

			service := NewService(testLogger, &dbClient, limits.NewLimitChecker(&dbClient), nil)

			providerPlatform, err := service.CreateProviderPlatform(auth.WithCaller(ctx, &mockCaller), &test.input)
			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err))
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			assert.Equal(t, test.expectCreatedProviderPlatform.ProviderVersionID, providerPlatform.ProviderVersionID)
			assert.Equal(t, test.expectCreatedProviderPlatform.OperatingSystem, providerPlatform.OperatingSystem)
			assert.Equal(t, test.expectCreatedProviderPlatform.Architecture, providerPlatform.Architecture)
			assert.Equal(t, test.expectCreatedProviderPlatform.SHASum, providerPlatform.SHASum)
			assert.Equal(t, test.expectCreatedProviderPlatform.Filename, providerPlatform.Filename)
			assert.Equal(t, test.expectCreatedProviderPlatform.CreatedBy, providerPlatform.CreatedBy)
			assert.Equal(t, test.expectCreatedProviderPlatform.BinaryUploaded, providerPlatform.BinaryUploaded)

			require.Equal(t, []audit.Action{audit.ActionTerraformProviderPlatformCreate}, rec.Actions())
			event := rec.Event(audit.ActionTerraformProviderPlatformCreate)
			assert.Equal(t, []string{testProviderPlatformID, providerVersionID, testProviderID}, testTargetIDs(event))
			assert.JSONEq(t, `{"os":"linux","arch":"amd64","filename":"some-filename"}`, string(event.Details))
		})
	}
}

func TestUpdateProvider(t *testing.T) {
	type testCase struct {
		authError     error
		name          string
		expectErrCode errors.CodeType
	}

	testCases := []testCase{
		{
			name:          "subject is not authorized",
			authError:     errors.New("Forbidden", errors.WithErrorCode(errors.EForbidden)),
			expectErrCode: errors.EForbidden,
		},
		{
			name: "subject is authorized",
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			previous := &models.TerraformProvider{
				Metadata: models.ResourceMetadata{
					ID:  testProviderID,
					TRN: trn.TypeTerraformProvider.Build("group-1/test-provider"),
				},
				Name:    "test-provider",
				GroupID: "group-1",
			}
			provider := *previous
			provider.Private = true

			mockCaller := auth.NewMockCaller(t)
			mockCaller.On("RequirePermission", mock.Anything, models.UpdateTerraformProviderPermission, mock.Anything).Return(test.authError)

			mockTransactions := db.NewMockTransactions(t)
			mockProviders := db.NewMockTerraformProviders(t)

			if test.authError == nil {
				mockTransactions.On("BeginTx", mock.Anything).Return(auth.WithCaller(ctx, testUserCaller()), nil)
				mockTransactions.On("RollbackTx", mock.Anything).Return(nil)
				mockTransactions.On("CommitTx", mock.Anything).Return(nil)
				mockProviders.On("GetProviderByID", mock.Anything, testProviderID).Return(previous, nil)
				mockProviders.On("UpdateProvider", mock.Anything, &provider).Return(&provider, nil)
			}

			dbClient := &db.Client{
				Transactions:       mockTransactions,
				TerraformProviders: mockProviders,
			}
			rec := audittest.Stub(t, dbClient)

			testLogger, _ := logger.NewForTest()
			service := &service{
				dbClient: dbClient,
				logger:   testLogger,
			}

			_, err := service.UpdateProvider(auth.WithCaller(ctx, mockCaller), &provider)

			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err))
				return
			}

			require.NoError(t, err)

			require.Equal(t, []audit.Action{audit.ActionTerraformProviderUpdate}, rec.Actions())
			assert.JSONEq(t, `{"changed_fields":["private"],"private":true}`, string(rec.Event(audit.ActionTerraformProviderUpdate).Details))
			testRequireActivity(t, rec, models.ActionUpdate, models.TargetTerraformProvider, testProviderID, "group-1")
		})
	}
}

func TestDeleteProvider(t *testing.T) {
	type testCase struct {
		authError     error
		name          string
		expectErrCode errors.CodeType
	}

	testCases := []testCase{
		{
			name:          "subject is not authorized",
			authError:     errors.New("Forbidden", errors.WithErrorCode(errors.EForbidden)),
			expectErrCode: errors.EForbidden,
		},
		{
			name: "subject is authorized",
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			provider := &models.TerraformProvider{
				Metadata: models.ResourceMetadata{
					ID:  testProviderID,
					TRN: trn.TypeTerraformProvider.Build("group-1/test-provider"),
				},
				Name:    "test-provider",
				GroupID: "group-1",
			}

			mockCaller := auth.NewMockCaller(t)
			mockCaller.On("RequirePermission", mock.Anything, models.DeleteTerraformProviderPermission, mock.Anything).Return(test.authError)

			mockTransactions := db.NewMockTransactions(t)
			mockProviders := db.NewMockTerraformProviders(t)

			if test.authError == nil {
				mockTransactions.On("BeginTx", mock.Anything).Return(auth.WithCaller(ctx, testUserCaller()), nil)
				mockTransactions.On("RollbackTx", mock.Anything).Return(nil)
				mockTransactions.On("CommitTx", mock.Anything).Return(nil)
				mockProviders.On("DeleteProvider", mock.Anything, provider).Return(nil)
			}

			dbClient := &db.Client{
				Transactions:       mockTransactions,
				TerraformProviders: mockProviders,
			}
			rec := audittest.Stub(t, dbClient)

			testLogger, _ := logger.NewForTest()
			service := &service{
				dbClient: dbClient,
				logger:   testLogger,
			}

			err := service.DeleteProvider(auth.WithCaller(ctx, mockCaller), provider)

			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err))
				return
			}

			require.NoError(t, err)

			require.Equal(t, []audit.Action{audit.ActionTerraformProviderDelete}, rec.Actions())
			activity := testRequireActivity(t, rec, models.ActionDeleteChildResource, models.TargetGroup, "group-1", "group-1")
			assert.JSONEq(t, `{"name":"test-provider","id":"`+testProviderID+`","type":"TERRAFORM_PROVIDER"}`, string(activity.Payload))
		})
	}
}

// mockCallerActor returns a valid user actor for mock caller GetActor stubs.
func mockCallerActor() models.Actor {
	return models.NewUserActor("9c8b7a6d-5e4f-3a2b-1c0d-9e8f7a6b5c4d")
}

// IDs that end up as audit event targets, which must be UUIDs.
const (
	testProviderID         = "0193a1b2-0000-7000-8000-000000000101"
	testProviderVersionID  = "0193a1b2-0000-7000-8000-000000000102"
	testProviderPlatformID = "0193a1b2-0000-7000-8000-000000000103"
	testUserID             = "0193a1b2-0000-7000-8000-000000000104"
)

// testUserCaller is a user caller for transactions, so audit events also write their activity events.
func testUserCaller() *auth.UserCaller {
	return auth.NewUserCaller(&models.User{Metadata: models.ResourceMetadata{ID: testUserID}, Username: "test-user"},
		nil, nil, nil, nil)
}

// testRequireActivity requires that one activity event, attributed to testUserCaller, was written with the given
// fields, and returns it.
func testRequireActivity(
	t *testing.T,
	rec *audittest.Recorder,
	action models.ActivityEventAction,
	targetType models.ActivityEventTargetType,
	targetID string,
	namespacePath string,
) *models.ActivityEvent {
	t.Helper()
	activityEvents := rec.ActivityEvents()
	require.Len(t, activityEvents, 1)
	activity := activityEvents[0]
	assert.Equal(t, action, activity.Action)
	assert.Equal(t, targetType, activity.TargetType)
	assert.Equal(t, targetID, activity.TargetID)
	require.NotNil(t, activity.NamespacePath)
	assert.Equal(t, namespacePath, *activity.NamespacePath)
	require.NotNil(t, activity.UserID)
	assert.Equal(t, testUserID, *activity.UserID)
	return activity
}

// testTargetIDs returns the IDs of an audit event's targets, in order.
func testTargetIDs(event *audit.Event) []string {
	ids := []string{}
	for _, target := range event.Targets {
		ids = append(ids, target.ID)
	}
	return ids
}

func TestGetProviderVersionDocItemData(t *testing.T) {
	providerID := "provider-1"
	versionID := "version-1"
	groupID := "group-1"

	type testCase struct {
		name               string
		category           models.TerraformProviderDocItemCategory
		filename           string
		private            bool
		docItems           []models.TerraformProviderDocItem
		docFileContent     string
		expectContent      string
		expectDocFileFetch bool
		docFileFetchFails  bool
		withoutCaller      bool
		authError          error
		providerError      error
		expectErrCode      errors.CodeType
	}

	testCases := []testCase{
		{
			name:          "overview returns not found when no docs/index exists",
			category:      models.TerraformProviderDocItemCategoryOverview,
			filename:      "index",
			docItems:      nil,
			expectErrCode: errors.ENotFound,
		},
		{
			name:               "overview serves docs/index doc file when present",
			category:           models.TerraformProviderDocItemCategoryOverview,
			filename:           "index",
			docItems:           []models.TerraformProviderDocItem{{Filename: "index", Category: models.TerraformProviderDocItemCategoryOverview}},
			docFileContent:     "index doc file content",
			expectContent:      "index doc file content",
			expectDocFileFetch: true,
		},
		{
			name:               "resource doc file is served",
			category:           models.TerraformProviderDocItemCategoryResources,
			filename:           "instance",
			docItems:           []models.TerraformProviderDocItem{{Filename: "instance", Category: models.TerraformProviderDocItemCategoryResources}},
			docFileContent:     "resource doc file content",
			expectContent:      "resource doc file content",
			expectDocFileFetch: true,
		},
		{
			name:              "returns an internal error when the doc file content cannot be read from the store",
			category:          models.TerraformProviderDocItemCategoryResources,
			filename:          "instance",
			docItems:          []models.TerraformProviderDocItem{{Filename: "instance", Category: models.TerraformProviderDocItemCategoryResources}},
			docFileFetchFails: true,
			expectErrCode:     errors.EInternal,
		},
		{
			name:          "filename with no matching catalog item is rejected",
			category:      models.TerraformProviderDocItemCategoryResources,
			filename:      "../../docs-package.tar.gz",
			docItems:      []models.TerraformProviderDocItem{{Filename: "instance", Category: models.TerraformProviderDocItemCategoryResources}},
			expectErrCode: errors.ENotFound,
		},
		{
			name:          "unauthenticated caller is rejected",
			category:      models.TerraformProviderDocItemCategoryResources,
			filename:      "instance",
			withoutCaller: true,
			expectErrCode: errors.EUnauthorized,
		},
		{
			name:          "caller without access to private provider is forbidden",
			category:      models.TerraformProviderDocItemCategoryResources,
			filename:      "instance",
			private:       true,
			authError:     errors.New("forbidden", errors.WithErrorCode(errors.EForbidden)),
			expectErrCode: errors.EForbidden,
		},
		{
			name:          "provider not found",
			category:      models.TerraformProviderDocItemCategoryResources,
			filename:      "instance",
			providerError: errors.New("not found", errors.WithErrorCode(errors.ENotFound)),
			expectErrCode: errors.ENotFound,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx := t.Context()

			providerVersion := &models.TerraformProviderVersion{
				Metadata:   models.ResourceMetadata{ID: versionID},
				ProviderID: providerID,
			}

			provider := &models.TerraformProvider{
				Metadata: models.ResourceMetadata{ID: providerID},
				GroupID:  groupID,
				Private:  test.private,
			}

			mockCaller := auth.NewMockCaller(t)
			mockProviders := db.NewMockTerraformProviders(t)
			mockDocItems := db.NewMockTerraformProviderDocItems(t)
			mockRegistryStore := coreprovider.NewMockRegistryStore(t)

			if !test.withoutCaller {
				if test.providerError != nil {
					mockProviders.On("GetProviderByID", mock.Anything, providerID).Return(nil, test.providerError)
				} else {
					mockProviders.On("GetProviderByID", mock.Anything, providerID).Return(provider, nil)
				}
			}

			if test.private {
				mockCaller.On("RequireAccessToInheritableResource", mock.Anything, types.TerraformProviderModelType, mock.Anything).Return(test.authError)
			}

			// GetProviderVersionDocItemData resolves the doc file via a point lookup on (category, filename),
			// reached only once the caller and provider checks pass.
			if !test.withoutCaller && test.providerError == nil && test.authError == nil {
				var matched *models.TerraformProviderDocItem
				for i := range test.docItems {
					if test.docItems[i].Filename == test.filename {
						matched = &test.docItems[i]
						break
					}
				}
				mockDocItems.On("GetProviderDocItemByFilename", mock.Anything, &db.GetProviderDocItemByFilenameInput{
					ProviderVersionID: versionID,
					Category:          test.category,
					Filename:          test.filename,
				}).
					Return(matched, nil)
			}

			if test.expectDocFileFetch {
				mockRegistryStore.On("GetProviderVersionDocFile", mock.Anything, providerVersion, provider, test.category, mock.Anything).
					Return(io.NopCloser(strings.NewReader(test.docFileContent)), nil)
			}

			if test.docFileFetchFails {
				mockRegistryStore.On("GetProviderVersionDocFile", mock.Anything, providerVersion, provider, test.category, mock.Anything).
					Return(nil, errors.New("object store unavailable", errors.WithErrorCode(errors.EInternal)))
			}

			dbClient := &db.Client{
				TerraformProviders:        mockProviders,
				TerraformProviderDocItems: mockDocItems,
			}

			service := &service{
				dbClient:      dbClient,
				registryStore: mockRegistryStore,
			}

			callerCtx := ctx
			if !test.withoutCaller {
				callerCtx = auth.WithCaller(ctx, mockCaller)
			}

			content, err := service.GetProviderVersionDocItemData(callerCtx, &GetProviderVersionDocItemDataInput{
				ProviderVersion: providerVersion,
				Category:        test.category,
				Filename:        test.filename,
			})

			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err))
				return
			}

			require.NoError(t, err)
			assert.Equal(t, test.expectContent, content)
		})
	}
}

func TestGetProviderVersionDocItems(t *testing.T) {
	providerID := "provider-1"
	versionID := "version-1"
	groupID := "group-1"

	type testCase struct {
		name          string
		private       bool
		withoutCaller bool
		authError     error
		providerError error
		docItems      []*models.TerraformProviderDocItem
		listError     error
		expectErrCode errors.CodeType
	}

	testCases := []testCase{
		{
			name: "returns doc items for a public provider",
			docItems: []*models.TerraformProviderDocItem{
				{Filename: "instance", Category: models.TerraformProviderDocItemCategoryResources},
			},
		},
		{
			name:     "returns doc items for a private provider the caller can access",
			private:  true,
			docItems: []*models.TerraformProviderDocItem{},
		},
		{
			name:          "returns an internal error when the doc items query fails",
			listError:     errors.New("db unavailable", errors.WithErrorCode(errors.EInternal)),
			expectErrCode: errors.EInternal,
		},
		{
			name:          "unauthenticated caller is rejected",
			withoutCaller: true,
			expectErrCode: errors.EUnauthorized,
		},
		{
			name:          "caller without access to private provider is forbidden",
			private:       true,
			authError:     errors.New("forbidden", errors.WithErrorCode(errors.EForbidden)),
			expectErrCode: errors.EForbidden,
		},
		{
			name:          "provider not found",
			providerError: errors.New("not found", errors.WithErrorCode(errors.ENotFound)),
			expectErrCode: errors.ENotFound,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx := t.Context()

			providerVersion := &models.TerraformProviderVersion{
				Metadata:   models.ResourceMetadata{ID: versionID},
				ProviderID: providerID,
			}

			provider := &models.TerraformProvider{
				Metadata: models.ResourceMetadata{ID: providerID},
				GroupID:  groupID,
				Private:  test.private,
			}

			mockCaller := auth.NewMockCaller(t)
			mockProviders := db.NewMockTerraformProviders(t)
			mockDocItems := db.NewMockTerraformProviderDocItems(t)

			if !test.withoutCaller {
				if test.providerError != nil {
					mockProviders.On("GetProviderByID", mock.Anything, providerID).Return(nil, test.providerError)
				} else {
					mockProviders.On("GetProviderByID", mock.Anything, providerID).Return(provider, nil)
				}
			}

			if test.private {
				mockCaller.On("RequireAccessToInheritableResource", mock.Anything, types.TerraformProviderModelType, mock.Anything).Return(test.authError)
			}

			if test.listError != nil {
				mockDocItems.On("GetProviderDocItems", mock.Anything, &db.GetProviderDocItemsInput{
					ProviderVersionID: versionID,
				}).Return(nil, test.listError)
			} else if test.expectErrCode == "" {
				mockDocItems.On("GetProviderDocItems", mock.Anything, &db.GetProviderDocItemsInput{
					ProviderVersionID: versionID,
				}).Return(test.docItems, nil)
			}

			dbClient := &db.Client{
				TerraformProviders:        mockProviders,
				TerraformProviderDocItems: mockDocItems,
			}

			service := &service{
				dbClient: dbClient,
			}

			callerCtx := ctx
			if !test.withoutCaller {
				callerCtx = auth.WithCaller(ctx, mockCaller)
			}

			docItems, err := service.GetProviderVersionDocItems(callerCtx, providerVersion)

			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err))
				return
			}

			require.NoError(t, err)
			assert.Equal(t, test.docItems, docItems)
		})
	}
}

func TestUploadProviderVersionDocs(t *testing.T) {
	// Audit event targets must be record IDs.
	providerID := testProviderID
	versionID := testProviderVersionID
	groupID := "group-1"

	type testCase struct {
		name           string
		docStatus      models.TerraformProviderVersionDocsProcessingStatus
		expectErrCode  errors.CodeType
		expectEnqueue  bool
		withoutCaller  bool
		versionMissing bool
		permissionErr  error
		uploadFails    bool
		claimConflict  bool
		exceedsLimit   bool
		atLimit        bool
	}

	testCases := []testCase{
		{
			name:          "uploads docs and enqueues processing when not started",
			docStatus:     models.TerraformProviderVersionDocsProcessingStatusNotStarted,
			expectEnqueue: true,
		},
		{
			name:          "accepts an upload exactly at the max size",
			docStatus:     models.TerraformProviderVersionDocsProcessingStatusNotStarted,
			atLimit:       true,
			expectEnqueue: true,
		},
		{
			name:          "rejects upload when docs are already pending",
			docStatus:     models.TerraformProviderVersionDocsProcessingStatusPending,
			expectErrCode: errors.EConflict,
		},
		{
			name:          "rejects upload when docs are already completed",
			docStatus:     models.TerraformProviderVersionDocsProcessingStatusCompleted,
			expectErrCode: errors.EConflict,
		},
		{
			name:          "rejects upload when a previous run failed",
			docStatus:     models.TerraformProviderVersionDocsProcessingStatusFailed,
			expectErrCode: errors.EConflict,
		},
		{
			name:          "returns an error when the upload fails",
			docStatus:     models.TerraformProviderVersionDocsProcessingStatusNotStarted,
			uploadFails:   true,
			expectErrCode: errors.EInternal,
		},
		{
			name:          "rejects a concurrent upload that loses the pending claim",
			docStatus:     models.TerraformProviderVersionDocsProcessingStatusNotStarted,
			claimConflict: true,
			expectErrCode: errors.EConflict,
		},
		{
			name:          "rejects an upload that exceeds the max size",
			docStatus:     models.TerraformProviderVersionDocsProcessingStatusNotStarted,
			exceedsLimit:  true,
			expectErrCode: errors.ETooLarge,
		},
		{
			name:          "unauthenticated caller is rejected",
			withoutCaller: true,
			expectErrCode: errors.EUnauthorized,
		},
		{
			name:           "provider version not found",
			versionMissing: true,
			expectErrCode:  errors.ENotFound,
		},
		{
			name:          "caller without update permission is forbidden",
			docStatus:     models.TerraformProviderVersionDocsProcessingStatusNotStarted,
			permissionErr: errors.New("forbidden", errors.WithErrorCode(errors.EForbidden)),
			expectErrCode: errors.EForbidden,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx := t.Context()

			providerVersion := &models.TerraformProviderVersion{
				Metadata:             models.ResourceMetadata{ID: versionID},
				ProviderID:           providerID,
				DocsProcessingStatus: test.docStatus,
			}

			provider := &models.TerraformProvider{
				Metadata: models.ResourceMetadata{ID: providerID, TRN: trn.TypeTerraformProvider.Build("testgroup/testprovider")},
				GroupID:  groupID,
			}

			mockCaller := auth.NewMockCaller(t)
			mockProviders := db.NewMockTerraformProviders(t)
			mockProviderVersions := db.NewMockTerraformProviderVersions(t)
			mockRegistryStore := coreprovider.NewMockRegistryStore(t)
			mockTransactions := db.NewMockTransactions(t)
			mockWorkItems := db.NewMockWorkItemsQueue(t)

			if !test.withoutCaller {
				if test.versionMissing {
					mockProviderVersions.On("GetProviderVersionByID", mock.Anything, versionID).Return(nil, nil)
				} else {
					mockProviderVersions.On("GetProviderVersionByID", mock.Anything, versionID).Return(providerVersion, nil)
					mockProviders.On("GetProviderByID", mock.Anything, providerID).Return(provider, nil)
					mockCaller.On("RequirePermission", mock.Anything, models.UpdateTerraformProviderPermission, mock.Anything).Return(test.permissionErr)
				}
			}

			reachesUpload := !test.withoutCaller && !test.versionMissing && test.permissionErr == nil &&
				test.docStatus == models.TerraformProviderVersionDocsProcessingStatusNotStarted && !test.exceedsLimit

			if reachesUpload {
				flipUpdate := mockProviderVersions.On("UpdateProviderVersion", mock.Anything,
					mock.MatchedBy(func(pv *models.TerraformProviderVersion) bool {
						return pv.DocsProcessingStatus == models.TerraformProviderVersionDocsProcessingStatusPending
					}))

				switch {
				case test.claimConflict:
					flipUpdate.Return(nil, db.ErrOptimisticLockError)
				case test.uploadFails:
					flipUpdate.Return(providerVersion, nil)
					mockRegistryStore.On("UploadProviderVersionDocsPackage", mock.Anything, providerVersion, provider, mock.Anything).
						Return(db.RetainObjectRefFunc(nil), "", errors.New("object store unavailable"))
					mockProviderVersions.On("UpdateProviderVersion", mock.Anything,
						mock.MatchedBy(func(pv *models.TerraformProviderVersion) bool {
							return pv.DocsProcessingStatus == models.TerraformProviderVersionDocsProcessingStatusNotStarted
						})).Return(providerVersion, nil)
				default:
					flipUpdate.Return(providerVersion, nil)
					retainFn := func(_ context.Context, _ string) error { return nil }
					mockRegistryStore.On("UploadProviderVersionDocsPackage", mock.Anything, providerVersion, provider, mock.Anything).
						Return(db.RetainObjectRefFunc(retainFn), "docs-key", nil)
					mockTransactions.On("BeginTx", mock.Anything).Return(auth.WithCaller(ctx, &auth.SystemCaller{}), nil)
					mockTransactions.On("RollbackTx", mock.Anything).Return(nil)
					mockTransactions.On("CommitTx", mock.Anything).Return(nil)
					mockWorkItems.On("AddWorkItemToQueue", mock.Anything, mock.MatchedBy(func(input *db.AddWorkItemToQueueInput) bool {
						return input.Type == db.ProcessTFProviderDocsType
					})).Return(&db.WorkItem{}, nil)
				}
			}

			dbClient := &db.Client{
				TerraformProviders:        mockProviders,
				TerraformProviderVersions: mockProviderVersions,
				Transactions:              mockTransactions,
				WorkItemsQueue:            mockWorkItems,
			}
			rec := audittest.Stub(t, dbClient)

			testLogger, _ := logger.NewForTest()

			service := &service{
				logger:        testLogger,
				dbClient:      dbClient,
				registryStore: mockRegistryStore,
			}

			callerCtx := ctx
			if !test.withoutCaller {
				callerCtx = auth.WithCaller(ctx, mockCaller)
			}

			// The size cases send a body exactly at or one byte past the limit; every other case uses a small placeholder.
			uploadBody := io.Reader(strings.NewReader("docs tar.gz"))
			switch {
			case test.exceedsLimit:
				uploadBody = strings.NewReader(strings.Repeat("a", maxDocsUploadSize+1))
			case test.atLimit:
				uploadBody = strings.NewReader(strings.Repeat("a", maxDocsUploadSize))
			}

			// The event's hash is of the bytes received.
			uploadBytes, err := io.ReadAll(uploadBody)
			require.NoError(t, err)
			uploadSHA256 := sha256.Sum256(uploadBytes)

			err = service.UploadProviderVersionDocs(callerCtx, versionID, bytes.NewReader(uploadBytes))

			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err))
				assert.Empty(t, rec.Actions())
				return
			}

			require.NoError(t, err)
			require.Equal(t, []audit.Action{audit.ActionTerraformProviderVersionUpload}, rec.Actions())
			event := rec.Event(audit.ActionTerraformProviderVersionUpload)
			assert.Equal(t, []string{versionID, testProviderID}, testTargetIDs(event))
			assert.JSONEq(t, fmt.Sprintf(`{"sha256":"%x","size_bytes":%d,"file":"docs"}`, uploadSHA256, len(uploadBytes)), string(event.Details))
		})
	}
}

func TestUploadProviderVersionReadmeAndSHA256Sums(t *testing.T) {
	type upload func(s *service, ctx context.Context, versionID string, body io.Reader) error

	readme := func(s *service, ctx context.Context, versionID string, body io.Reader) error {
		return s.UploadProviderVersionReadme(ctx, versionID, body)
	}
	shasums := func(s *service, ctx context.Context, versionID string, body io.Reader) error {
		return s.UploadProviderVersionSHA256Sums(ctx, versionID, body)
	}

	tests := []struct {
		name          string
		upload        upload
		storeMethod   string
		file          string
		authError     error
		expectErrCode errors.CodeType
	}{
		{name: "README is uploaded", upload: readme, storeMethod: "UploadProviderVersionReadme", file: "readme"},
		{name: "SHA256SUMS is uploaded", upload: shasums, storeMethod: "UploadProviderVersionSHASums", file: "shasums"},
		{
			name:          "README upload is forbidden",
			upload:        readme,
			authError:     errors.New("Forbidden", errors.WithErrorCode(errors.EForbidden)),
			expectErrCode: errors.EForbidden,
		},
		{
			name:          "SHA256SUMS upload is forbidden",
			upload:        shasums,
			authError:     errors.New("Forbidden", errors.WithErrorCode(errors.EForbidden)),
			expectErrCode: errors.EForbidden,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx := t.Context()
			body := []byte("file contents")

			providerVersion := &models.TerraformProviderVersion{
				Metadata:   models.ResourceMetadata{ID: testProviderVersionID},
				ProviderID: testProviderID,
			}
			provider := &models.TerraformProvider{
				Metadata: models.ResourceMetadata{ID: testProviderID, TRN: trn.TypeTerraformProvider.Build("testgroup/testprovider")},
				GroupID:  "group-1",
			}

			mockCaller := auth.NewMockCaller(t)
			mockCaller.On("RequirePermission", mock.Anything, models.UpdateTerraformProviderPermission, mock.Anything).Return(test.authError)

			mockProviders := db.NewMockTerraformProviders(t)
			mockProviders.On("GetProviderByID", mock.Anything, testProviderID).Return(provider, nil)
			mockProviderVersions := db.NewMockTerraformProviderVersions(t)
			mockProviderVersions.On("GetProviderVersionByID", mock.Anything, testProviderVersionID).Return(providerVersion, nil)
			mockRegistryStore := coreprovider.NewMockRegistryStore(t)
			mockTransactions := db.NewMockTransactions(t)

			if test.authError == nil {
				// The store reads the body, which is what the event's hash is taken from.
				mockRegistryStore.On(test.storeMethod, mock.Anything, providerVersion, provider, mock.Anything).
					Run(func(args mock.Arguments) {
						_, err := io.ReadAll(args.Get(3).(io.Reader))
						require.NoError(t, err)
					}).
					Return(db.RetainObjectRefFunc(func(context.Context, string) error { return nil }), "key", nil)
				mockProviderVersions.On("UpdateProviderVersion", mock.Anything, providerVersion).Return(providerVersion, nil)
				mockTransactions.On("BeginTx", mock.Anything).Return(auth.WithCaller(ctx, &auth.SystemCaller{}), nil)
				mockTransactions.On("RollbackTx", mock.Anything).Return(nil)
				mockTransactions.On("CommitTx", mock.Anything).Return(nil)
			}

			dbClient := &db.Client{
				TerraformProviders:        mockProviders,
				TerraformProviderVersions: mockProviderVersions,
				Transactions:              mockTransactions,
			}
			rec := audittest.Stub(t, dbClient)

			testLogger, _ := logger.NewForTest()
			service := &service{logger: testLogger, dbClient: dbClient, registryStore: mockRegistryStore}

			err := test.upload(service, auth.WithCaller(ctx, mockCaller), testProviderVersionID, bytes.NewReader(body))
			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err))
				assert.Empty(t, rec.Actions())
				return
			}

			require.NoError(t, err)
			require.Equal(t, []audit.Action{audit.ActionTerraformProviderVersionUpload}, rec.Actions())
			event := rec.Event(audit.ActionTerraformProviderVersionUpload)
			assert.Equal(t, []string{testProviderVersionID, testProviderID}, testTargetIDs(event))
			assert.JSONEq(t, fmt.Sprintf(`{"sha256":"%x","size_bytes":%d,"file":%q}`, sha256.Sum256(body), len(body), test.file),
				string(event.Details))
		})
	}
}

func TestUploadProviderVersionSHA256SumsSignature(t *testing.T) {
	const gpgKeyRecordID = "0193a1b2-0000-7000-8000-000000000104"

	entity, err := openpgp.NewEntity("test", "", "test@invalid.example", &packet.Config{Algorithm: packet.PubKeyAlgoEdDSA})
	require.NoError(t, err)

	var signature bytes.Buffer
	require.NoError(t, openpgp.DetachSign(&signature, entity, strings.NewReader("shasums"), nil))

	ctx := t.Context()

	providerVersion := &models.TerraformProviderVersion{
		Metadata:   models.ResourceMetadata{ID: testProviderVersionID},
		ProviderID: testProviderID,
	}
	provider := &models.TerraformProvider{
		Metadata: models.ResourceMetadata{ID: testProviderID, TRN: trn.TypeTerraformProvider.Build("testgroup/testprovider")},
		GroupID:  "group-1",
	}
	// The trusted key is in the parent of the provider's group.
	gpgKey := models.GPGKey{
		Metadata:   models.ResourceMetadata{ID: gpgKeyRecordID, TRN: trn.TypeGPGKey.Build("testgroup", gpgKeyRecordID)},
		GPGKeyID:   entity.PrimaryKey.KeyId,
		ASCIIArmor: "armor",
	}

	mockCaller := auth.NewMockCaller(t)
	mockCaller.On("RequirePermission", mock.Anything, models.UpdateTerraformProviderPermission, mock.Anything).Return(nil)

	mockProviders := db.NewMockTerraformProviders(t)
	mockProviders.On("GetProviderByID", mock.Anything, testProviderID).Return(provider, nil)
	mockProviderVersions := db.NewMockTerraformProviderVersions(t)
	mockProviderVersions.On("GetProviderVersionByID", mock.Anything, testProviderVersionID).Return(providerVersion, nil)
	mockProviderVersions.On("UpdateProviderVersion", mock.Anything, mock.MatchedBy(func(pv *models.TerraformProviderVersion) bool {
		return pv.SHASumsSignatureUploaded && *pv.GPGKeyID == entity.PrimaryKey.KeyId
	})).Return(providerVersion, nil)
	mockGroups := db.NewMockGroups(t)
	mockGroups.On("GetGroupByID", mock.Anything, "group-1").Return(&models.Group{FullPath: "testgroup/testprovider-group"}, nil)
	mockGPGKeys := db.NewMockGPGKeys(t)
	mockGPGKeys.On("GetGPGKeys", mock.Anything, mock.Anything).Return(&db.GPGKeysResult{GPGKeys: []models.GPGKey{gpgKey}}, nil)
	mockRegistryStore := coreprovider.NewMockRegistryStore(t)
	mockRegistryStore.On("UploadProviderVersionSHASumsSignature", mock.Anything, providerVersion, provider, mock.Anything).
		Return(db.RetainObjectRefFunc(func(context.Context, string) error { return nil }), "key", nil)
	mockTransactions := db.NewMockTransactions(t)
	mockTransactions.On("BeginTx", mock.Anything).Return(auth.WithCaller(ctx, &auth.SystemCaller{}), nil)
	mockTransactions.On("RollbackTx", mock.Anything).Return(nil)
	mockTransactions.On("CommitTx", mock.Anything).Return(nil)

	dbClient := &db.Client{
		TerraformProviders:        mockProviders,
		TerraformProviderVersions: mockProviderVersions,
		Groups:                    mockGroups,
		GPGKeys:                   mockGPGKeys,
		Transactions:              mockTransactions,
	}
	rec := audittest.Stub(t, dbClient)

	testLogger, _ := logger.NewForTest()
	service := &service{logger: testLogger, dbClient: dbClient, registryStore: mockRegistryStore}

	require.NoError(t, service.UploadProviderVersionSHA256SumsSignature(auth.WithCaller(ctx, mockCaller), testProviderVersionID,
		bytes.NewReader(signature.Bytes())))

	// The event names the trusted key the signature matched, and hashes the signature that was stored.
	require.Equal(t, []audit.Action{audit.ActionTerraformProviderVersionUpload}, rec.Actions())
	event := rec.Event(audit.ActionTerraformProviderVersionUpload)
	assert.Equal(t, []string{testProviderVersionID, testProviderID, gpgKeyRecordID}, testTargetIDs(event))
	assert.Equal(t, "testgroup", event.Targets[1].GroupPath)
	assert.JSONEq(t, fmt.Sprintf(`{"sha256":"%x","size_bytes":%d,"file":"shasums_signature"}`,
		sha256.Sum256(signature.Bytes()), signature.Len()), string(event.Details))
}

func TestDeleteProviderPlatform(t *testing.T) {
	platform := &models.TerraformProviderPlatform{
		Metadata:          models.ResourceMetadata{ID: testProviderPlatformID},
		ProviderVersionID: testProviderVersionID,
		OperatingSystem:   "linux",
		Architecture:      "amd64",
	}

	tests := []struct {
		authError     error
		name          string
		expectErrCode errors.CodeType
	}{
		{
			name:          "subject is not authorized",
			authError:     errors.New("Forbidden", errors.WithErrorCode(errors.EForbidden)),
			expectErrCode: errors.EForbidden,
		},
		{
			name: "subject is authorized",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockCaller := auth.NewMockCaller(t)
			mockCaller.On("RequirePermission", mock.Anything, models.UpdateTerraformProviderPermission, mock.Anything).Return(test.authError)

			mockTransactions := db.NewMockTransactions(t)
			mockProviders := db.NewMockTerraformProviders(t)
			mockProviderVersions := db.NewMockTerraformProviderVersions(t)
			mockProviderPlatforms := db.NewMockTerraformProviderPlatforms(t)

			mockProviderVersions.On("GetProviderVersionByID", mock.Anything, testProviderVersionID).Return(&models.TerraformProviderVersion{
				Metadata:   models.ResourceMetadata{ID: testProviderVersionID},
				ProviderID: testProviderID,
			}, nil)
			mockProviders.On("GetProviderByID", mock.Anything, testProviderID).Return(&models.TerraformProvider{
				Metadata: models.ResourceMetadata{ID: testProviderID, TRN: trn.TypeTerraformProvider.Build("testgroup/testprovider")},
				GroupID:  "group-1",
			}, nil)

			if test.authError == nil {
				mockTransactions.On("BeginTx", mock.Anything).Return(auth.WithCaller(ctx, &auth.SystemCaller{}), nil)
				mockTransactions.On("RollbackTx", mock.Anything).Return(nil)
				mockTransactions.On("CommitTx", mock.Anything).Return(nil)
				mockProviderPlatforms.On("DeleteProviderPlatform", mock.Anything, platform).Return(nil)
			}

			dbClient := &db.Client{
				Transactions:               mockTransactions,
				TerraformProviders:         mockProviders,
				TerraformProviderVersions:  mockProviderVersions,
				TerraformProviderPlatforms: mockProviderPlatforms,
			}
			rec := audittest.Stub(t, dbClient)

			testLogger, _ := logger.NewForTest()
			service := &service{dbClient: dbClient, logger: testLogger}

			err := service.DeleteProviderPlatform(auth.WithCaller(ctx, mockCaller), platform)
			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err))
				assert.Empty(t, rec.Actions())
				return
			}

			require.NoError(t, err)
			require.Equal(t, []audit.Action{audit.ActionTerraformProviderPlatformDelete}, rec.Actions())
			event := rec.Event(audit.ActionTerraformProviderPlatformDelete)
			assert.Equal(t, []string{testProviderPlatformID, testProviderVersionID, testProviderID}, testTargetIDs(event))
			assert.JSONEq(t, `{"os":"linux","arch":"amd64"}`, string(event.Details))
		})
	}
}

func TestUploadProviderPlatformBinary(t *testing.T) {
	binary := "provider binary"
	// sha256 of binary.
	binarySHA256 := "2c45057ea2fd0ced9eb3794f5c5e90e089b0dd4d4840f220b7c7c532a97c380c"

	tests := []struct {
		name           string
		expectErrCode  errors.CodeType
		binaryUploaded bool
	}{
		{
			name:           "binary already uploaded",
			binaryUploaded: true,
			expectErrCode:  errors.EConflict,
		},
		{
			name: "uploads the binary",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			platform := &models.TerraformProviderPlatform{
				Metadata:          models.ResourceMetadata{ID: testProviderPlatformID},
				ProviderVersionID: testProviderVersionID,
				OperatingSystem:   "linux",
				Architecture:      "amd64",
				BinaryUploaded:    test.binaryUploaded,
			}
			providerVersion := &models.TerraformProviderVersion{
				Metadata:   models.ResourceMetadata{ID: testProviderVersionID},
				ProviderID: testProviderID,
			}
			provider := &models.TerraformProvider{
				Metadata: models.ResourceMetadata{ID: testProviderID, TRN: trn.TypeTerraformProvider.Build("testgroup/testprovider")},
				GroupID:  "group-1",
			}

			mockCaller := auth.NewMockCaller(t)
			mockCaller.On("RequirePermission", mock.Anything, models.UpdateTerraformProviderPermission, mock.Anything).Return(nil)

			mockTransactions := db.NewMockTransactions(t)
			mockProviders := db.NewMockTerraformProviders(t)
			mockProviderVersions := db.NewMockTerraformProviderVersions(t)
			mockProviderPlatforms := db.NewMockTerraformProviderPlatforms(t)
			mockRegistryStore := coreprovider.NewMockRegistryStore(t)

			mockProviderPlatforms.On("GetProviderPlatformByID", mock.Anything, testProviderPlatformID).Return(platform, nil)
			mockProviderVersions.On("GetProviderVersionByID", mock.Anything, testProviderVersionID).Return(providerVersion, nil)
			mockProviders.On("GetProviderByID", mock.Anything, testProviderID).Return(provider, nil)

			if !test.binaryUploaded {
				mockRegistryStore.On("UploadProviderPlatformBinary", mock.Anything, platform, providerVersion, provider, mock.Anything).
					Return(func(_ context.Context, _ *models.TerraformProviderPlatform, _ *models.TerraformProviderVersion,
						_ *models.TerraformProvider, body io.Reader,
					) (db.RetainObjectRefFunc, string, error) {
						if _, err := io.ReadAll(body); err != nil {
							return nil, "", err
						}
						return func(_ context.Context, _ string) error { return nil }, "binary-key", nil
					})
				mockTransactions.On("BeginTx", mock.Anything).Return(auth.WithCaller(ctx, &auth.SystemCaller{}), nil)
				mockTransactions.On("RollbackTx", mock.Anything).Return(nil)
				mockTransactions.On("CommitTx", mock.Anything).Return(nil)
				mockProviderPlatforms.On("UpdateProviderPlatform", mock.Anything, mock.MatchedBy(func(p *models.TerraformProviderPlatform) bool {
					return p.BinaryUploaded && ptr.ToString(p.BinaryObjectStoreKey) == "binary-key"
				})).Return(platform, nil)
			}

			dbClient := &db.Client{
				Transactions:               mockTransactions,
				TerraformProviders:         mockProviders,
				TerraformProviderVersions:  mockProviderVersions,
				TerraformProviderPlatforms: mockProviderPlatforms,
			}
			rec := audittest.Stub(t, dbClient)

			testLogger, _ := logger.NewForTest()
			service := &service{dbClient: dbClient, logger: testLogger, registryStore: mockRegistryStore}

			err := service.UploadProviderPlatformBinary(auth.WithCaller(ctx, mockCaller), testProviderPlatformID, strings.NewReader(binary))
			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err))
				assert.Empty(t, rec.Actions())
				return
			}

			require.NoError(t, err)
			require.Equal(t, []audit.Action{audit.ActionTerraformProviderPlatformUpload}, rec.Actions())
			event := rec.Event(audit.ActionTerraformProviderPlatformUpload)
			assert.Equal(t, []string{testProviderPlatformID, testProviderVersionID, testProviderID}, testTargetIDs(event))
			assert.JSONEq(t, `{"sha256":"`+binarySHA256+`","size_bytes":15}`, string(event.Details))
		})
	}
}

func TestGetProviderVersionsByIDs(t *testing.T) {
	forbidden := errors.New("Forbidden", errors.WithErrorCode(errors.EForbidden))

	mockCaller := auth.NewMockCaller(t)
	// The check covering both providers fails, then each is checked on its own: one is viewable.
	mockCaller.On("RequireAccessToInheritableResource", mock.Anything, types.TerraformProviderModelType, mock.Anything).Return(forbidden).Once()
	mockCaller.On("RequireAccessToInheritableResource", mock.Anything, types.TerraformProviderModelType, mock.Anything).Return(nil).Once()
	mockCaller.On("RequireAccessToInheritableResource", mock.Anything, types.TerraformProviderModelType, mock.Anything).Return(forbidden).Once()

	mockProviders := db.NewMockTerraformProviders(t)
	mockProviders.On("GetProviders", mock.Anything, mock.Anything).Return(&db.ProvidersResult{Providers: []models.TerraformProvider{
		{Metadata: models.ResourceMetadata{ID: "viewable", TRN: trn.TypeTerraformProvider.Build("group-a/viewable")}, Private: true},
		{Metadata: models.ResourceMetadata{ID: "hidden", TRN: trn.TypeTerraformProvider.Build("group-b/hidden")}, Private: true},
	}}, nil)

	mockVersions := db.NewMockTerraformProviderVersions(t)
	mockVersions.On("GetProviderVersions", mock.Anything, mock.Anything).Return(&db.ProviderVersionsResult{ProviderVersions: []models.TerraformProviderVersion{
		{Metadata: models.ResourceMetadata{ID: "version-1"}, ProviderID: "viewable"},
		{Metadata: models.ResourceMetadata{ID: "version-2"}, ProviderID: "hidden"},
	}}, nil)

	svc := &service{dbClient: &db.Client{TerraformProviders: mockProviders, TerraformProviderVersions: mockVersions}}

	versions, err := svc.GetProviderVersionsByIDs(auth.WithCaller(t.Context(), mockCaller), []string{"version-1", "version-2"})
	require.NoError(t, err)
	require.Len(t, versions, 1, "the hidden provider's version is left out")
	assert.Equal(t, "version-1", versions[0].Metadata.ID)
}
