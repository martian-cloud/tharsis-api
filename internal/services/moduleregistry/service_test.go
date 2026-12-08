package moduleregistry

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"fmt"
	io "io"
	"path"
	"strings"
	"testing"
	"time"

	"github.com/aws/smithy-go/ptr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/asynctask"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit/audittest"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/limits"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models/types"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/pagination"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

func TestGetModuleByID(t *testing.T) {
	moduleID := "module-1"
	groupID := "group-1"
	// Test cases
	tests := []struct {
		expectModule  *models.TerraformModule
		name          string
		authError     error
		expectErrCode errors.CodeType
	}{
		{
			name: "get private module by ID",
			expectModule: &models.TerraformModule{
				Metadata: models.ResourceMetadata{ID: moduleID},
				GroupID:  groupID,
				Name:     "test-module",
				Private:  true,
			},
		},
		{
			name: "get public module by ID",
			expectModule: &models.TerraformModule{
				Metadata: models.ResourceMetadata{ID: moduleID},
				GroupID:  groupID,
				Name:     "test-module",
				Private:  false,
			},
		},
		{
			name: "subject does not have access to private module",
			expectModule: &models.TerraformModule{
				Metadata: models.ResourceMetadata{ID: moduleID},
				GroupID:  groupID,
				Name:     "test-module",
				Private:  true,
			},
			authError:     errors.New("Unauthorized", errors.WithErrorCode(errors.EForbidden)),
			expectErrCode: errors.EForbidden,
		},
		{
			name:          "module not found",
			expectErrCode: errors.ENotFound,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockCaller := auth.NewMockCaller(t)

			if test.expectModule != nil && test.expectModule.Private {
				mockCaller.On("RequireAccessToInheritableResource", mock.Anything, types.TerraformModuleModelType, mock.Anything).Return(test.authError)
			}

			mockModules := db.NewMockTerraformModules(t)

			mockModules.On("GetModuleByID", mock.Anything, moduleID).Return(test.expectModule, nil)

			dbClient := db.Client{
				TerraformModules: mockModules,
			}

			testLogger, _ := logger.NewForTest()

			service := NewService(testLogger, &dbClient, nil, nil, nil, testMaxUploadSize)

			module, err := service.GetModuleByID(auth.WithCaller(ctx, mockCaller), moduleID)

			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err))
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			assert.Equal(t, test.expectModule, module)
		})
	}
}

func TestGetModuleByTRN(t *testing.T) {
	groupID := "group-1"
	moduleID := "module-1"
	moduleTRN := trn.TypeTerraformModule.Build("group/test-module/aws")

	type testCase struct {
		module          *models.TerraformModule
		name            string
		authError       error
		expectErrorCode errors.CodeType
	}

	tests := []testCase{
		{
			name: "get private module by TRN",
			module: &models.TerraformModule{
				Metadata: models.ResourceMetadata{
					ID:  moduleID,
					TRN: moduleTRN,
				},
				GroupID: groupID,
				Name:    "test-module",
				Private: true,
			},
		},
		{
			name: "get public module by TRN",
			module: &models.TerraformModule{
				Metadata: models.ResourceMetadata{
					ID:  moduleID,
					TRN: moduleTRN,
				},
				GroupID: groupID,
				Name:    "test-module",
			},
		},
		{
			name: "subject does not have access to private module",
			module: &models.TerraformModule{
				Metadata: models.ResourceMetadata{
					ID:  moduleID,
					TRN: moduleTRN,
				},
				GroupID: groupID,
				Name:    "test-module",
				Private: true,
			},
			authError:       errors.New("Forbidden", errors.WithErrorCode(errors.EForbidden)),
			expectErrorCode: errors.EForbidden,
		},
		{
			name:            "module not found",
			expectErrorCode: errors.ENotFound,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx := t.Context()

			mockCaller := auth.NewMockCaller(t)
			mockModules := db.NewMockTerraformModules(t)

			mockModules.On("GetModuleByTRN", mock.Anything, moduleTRN).Return(test.module, nil)

			if test.module != nil && test.module.Private {
				mockCaller.On("RequireAccessToInheritableResource", mock.Anything, types.TerraformModuleModelType, mock.Anything).Return(test.authError)
			}

			dbClient := &db.Client{
				TerraformModules: mockModules,
			}

			service := &service{
				dbClient: dbClient,
			}

			module, err := service.GetModuleByTRN(auth.WithCaller(ctx, mockCaller), moduleTRN)

			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				return
			}

			require.NoError(t, err)
			assert.Equal(t, test.module, module)
		})
	}
}

func TestGetModuleByAddress(t *testing.T) {
	namespace := "group-1"
	moduleName := "module-1"
	system := "aws"
	moduleID := "module-1"
	groupID := "group-1"
	// Test cases
	tests := []struct {
		expectModule  *models.TerraformModule
		rootGroup     *models.Group
		name          string
		authError     error
		expectErrCode errors.CodeType
	}{
		{
			name: "get private module by ID",
			rootGroup: &models.Group{
				Metadata: models.ResourceMetadata{
					ID: groupID,
				},
			},
			expectModule: &models.TerraformModule{
				Metadata: models.ResourceMetadata{ID: moduleID},
				GroupID:  groupID,
				Name:     "test-module",
				Private:  true,
			},
		},
		{
			name: "get public module by ID",
			rootGroup: &models.Group{
				Metadata: models.ResourceMetadata{
					ID: groupID,
				},
			},
			expectModule: &models.TerraformModule{
				Metadata: models.ResourceMetadata{ID: moduleID},
				GroupID:  groupID,
				Name:     "test-module",
				Private:  false,
			},
		},
		{
			name: "subject does not have access to private module",
			rootGroup: &models.Group{
				Metadata: models.ResourceMetadata{
					ID: groupID,
				},
			},
			expectModule: &models.TerraformModule{
				Metadata: models.ResourceMetadata{ID: moduleID},
				GroupID:  groupID,
				Name:     "test-module",
				Private:  true,
			},
			authError:     errors.New("Unauthorized", errors.WithErrorCode(errors.EForbidden)),
			expectErrCode: errors.EForbidden,
		},
		{
			name: "module not found",
			rootGroup: &models.Group{
				Metadata: models.ResourceMetadata{
					ID: groupID,
				},
			},
			expectErrCode: errors.ENotFound,
		},
		{
			name:          "namespace not found",
			expectErrCode: errors.ENotFound,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockCaller := auth.NewMockCaller(t)

			if test.expectModule != nil && test.expectModule.Private {
				mockCaller.On("RequireAccessToInheritableResource", mock.Anything, types.TerraformModuleModelType, mock.Anything).Return(test.authError)
			}

			mockGroups := db.NewMockGroups(t)

			mockGroups.On("GetGroupByTRN", mock.Anything, trn.TypeGroup.Build(namespace)).Return(test.rootGroup, nil)

			mockModules := db.NewMockTerraformModules(t)

			getModulesResponse := db.ModulesResult{
				Modules: []models.TerraformModule{},
			}

			if test.expectModule != nil {
				getModulesResponse.Modules = append(getModulesResponse.Modules, *test.expectModule)
			}

			if test.rootGroup != nil {
				mockModules.On("GetModules", mock.Anything, &db.GetModulesInput{
					PaginationOptions: &pagination.Options{First: ptr.Int32(1)},
					Filter: &db.TerraformModuleFilter{
						RootGroupID: &groupID,
						Name:        &moduleName,
						System:      &system,
					},
				}).Return(&getModulesResponse, nil)
			}

			dbClient := db.Client{
				Groups:           mockGroups,
				TerraformModules: mockModules,
			}

			testLogger, _ := logger.NewForTest()

			service := NewService(testLogger, &dbClient, nil, nil, nil, testMaxUploadSize)

			module, err := service.GetModuleByAddress(auth.WithCaller(ctx, mockCaller), namespace, moduleName, system)

			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err))
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			assert.Equal(t, test.expectModule, module)
		})
	}
}

func TestGetModulesByIDs(t *testing.T) {
	moduleID := "module-1"
	groupID := "group-1"
	// Test cases
	tests := []struct {
		expectModule  *models.TerraformModule
		name          string
		authError     error
		expectErrCode errors.CodeType
		// expectHidden is set when the caller can't view the module, which is left out.
		expectHidden bool
	}{
		{
			name: "get private module by ID",
			expectModule: &models.TerraformModule{
				Metadata: models.ResourceMetadata{
					ID:  moduleID,
					TRN: trn.TypeTerraformModule.Build("some-group/test-module"),
				},
				GroupID: groupID,
				Name:    "test-module",
				Private: true,
			},
		},
		{
			name: "get public module by ID",
			expectModule: &models.TerraformModule{
				Metadata: models.ResourceMetadata{
					ID:  moduleID,
					TRN: trn.TypeTerraformModule.Build("some-group/test-module"),
				},
				GroupID: groupID,
				Name:    "test-module",
				Private: false,
			},
		},
		{
			name: "subject does not have access to private module",
			expectModule: &models.TerraformModule{
				Metadata: models.ResourceMetadata{
					ID:  moduleID,
					TRN: trn.TypeTerraformModule.Build("some-group/test-module"),
				},
				GroupID: groupID,
				Name:    "test-module",
				Private: true,
			},
			authError:    errors.New("Unauthorized", errors.WithErrorCode(errors.EForbidden)),
			expectHidden: true,
		},
		{
			name: "an authorization failure other than forbidden fails the request",
			expectModule: &models.TerraformModule{
				Metadata: models.ResourceMetadata{
					ID:  moduleID,
					TRN: trn.TypeTerraformModule.Build("some-group/test-module"),
				},
				GroupID: groupID,
				Name:    "test-module",
				Private: true,
			},
			authError:     errors.New("failed", errors.WithErrorCode(errors.EInternal)),
			expectErrCode: errors.EInternal,
		},
		{
			name: "module not found",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockCaller := auth.NewMockCaller(t)

			if test.expectModule != nil && test.expectModule.Private {
				mockCaller.On("RequireAccessToInheritableResource", mock.Anything, types.TerraformModuleModelType, mock.Anything).Return(test.authError)
			}

			mockModules := db.NewMockTerraformModules(t)

			getModulesResponse := db.ModulesResult{
				Modules: []models.TerraformModule{},
			}

			if test.expectModule != nil {
				getModulesResponse.Modules = append(getModulesResponse.Modules, *test.expectModule)
			}

			mockModules.On("GetModules", mock.Anything, &db.GetModulesInput{
				Filter: &db.TerraformModuleFilter{
					TerraformModuleIDs: []string{moduleID},
				},
			}).Return(&getModulesResponse, nil)

			dbClient := db.Client{
				TerraformModules: mockModules,
			}

			testLogger, _ := logger.NewForTest()

			service := NewService(testLogger, &dbClient, nil, nil, nil, testMaxUploadSize)

			modules, err := service.GetModulesByIDs(auth.WithCaller(ctx, mockCaller), []string{moduleID})

			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err))
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if test.expectModule != nil && !test.expectHidden {
				assert.Equal(t, 1, len(modules))
				assert.Equal(t, test.expectModule, &modules[0])
			} else {
				assert.Equal(t, 0, len(modules))
			}
		})
	}
}

func TestGetModules(t *testing.T) {
	groupID := "group-1"
	// Test cases
	tests := []struct {
		input              *GetModulesInput
		expectModule       *models.TerraformModule
		handleCaller       handleCallerFunc
		name               string
		authError          error
		expectErrCode      errors.CodeType
		rootNamespacePaths []string
		nonGroupFilter     bool
		adminMode          bool
	}{
		{
			name: "filter modules by group and allow access",
			input: &GetModulesInput{
				Group: &models.Group{
					Metadata: models.ResourceMetadata{ID: groupID},
					FullPath: "group-1",
				},
			},
			expectModule: &models.TerraformModule{
				Metadata: models.ResourceMetadata{ID: groupID},
				GroupID:  groupID,
				Name:     "test-module",
				Private:  true,
			},
		},
		{
			name: "subject does not have viewer role for group",
			input: &GetModulesInput{
				Group: &models.Group{
					Metadata: models.ResourceMetadata{ID: groupID},
					FullPath: "group-1",
				},
			},
			authError:     errors.New("Unauthorized", errors.WithErrorCode(errors.EForbidden)),
			expectErrCode: errors.EForbidden,
		},
		{
			name: "no modules matching filters",
			input: &GetModulesInput{
				Group: &models.Group{
					Metadata: models.ResourceMetadata{ID: groupID},
					FullPath: "group-1",
				},
			},
		},
		{
			name:           "subject has admin mode activated",
			input:          &GetModulesInput{},
			nonGroupFilter: true,
			adminMode:      true,
			expectModule: &models.TerraformModule{
				Metadata: models.ResourceMetadata{ID: groupID},
				GroupID:  groupID,
				Name:     "test-module",
				Private:  true,
			},
		},
		{
			name:               "subject does not have admin mode activated and has root namespace memberships",
			input:              &GetModulesInput{},
			nonGroupFilter:     true,
			rootNamespacePaths: []string{"group-1", "group-2"},
			expectModule: &models.TerraformModule{
				Metadata: models.ResourceMetadata{ID: groupID},
				GroupID:  groupID,
				Name:     "test-module",
				Private:  true,
			},
		},
		{
			name:               "subject does not have admin mode activated and has no root namespace memberships",
			input:              &GetModulesInput{},
			nonGroupFilter:     true,
			rootNamespacePaths: []string{},
			expectModule: &models.TerraformModule{
				Metadata: models.ResourceMetadata{ID: groupID},
				GroupID:  groupID,
				Name:     "test-module",
				Private:  true,
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockCaller := auth.NewMockCaller(t)

			if test.input.Group != nil {
				mockCaller.On("RequirePermission", mock.Anything, models.ViewTerraformModulePermission, mock.Anything).Return(test.authError)
			}

			if test.nonGroupFilter {
				mockCaller.On("IsAdminModeActivated", mock.Anything).Return(test.adminMode)

				if !test.adminMode {
					rootNamespaces := make([]models.MembershipNamespace, len(test.rootNamespacePaths))
					for i, p := range test.rootNamespacePaths {
						rootNamespaces[i] = models.MembershipNamespace{Path: p}
					}
					mockCaller.On("GetRootNamespaceMemberships", mock.Anything).Return(rootNamespaces, nil)
				}
			}

			mockModules := db.NewMockTerraformModules(t)

			getModulesResponse := db.ModulesResult{
				Modules: []models.TerraformModule{},
			}

			if test.expectModule != nil {
				getModulesResponse.Modules = append(getModulesResponse.Modules, *test.expectModule)
			}

			if test.input.Group != nil && test.authError == nil {
				mockModules.On("GetModules", mock.Anything, &db.GetModulesInput{
					Sort:              test.input.Sort,
					PaginationOptions: test.input.PaginationOptions,
					Filter: &db.TerraformModuleFilter{
						Search:  test.input.Search,
						GroupID: &test.input.Group.Metadata.ID,
					},
				}).Return(&getModulesResponse, nil)
			}

			if test.nonGroupFilter {
				expectedFilter := &db.TerraformModuleFilter{}
				if !test.adminMode {
					rootNamespaces := make([]models.MembershipNamespace, len(test.rootNamespacePaths))
					for i, p := range test.rootNamespacePaths {
						rootNamespaces[i] = models.MembershipNamespace{Path: p}
					}
					expectedFilter.RootNamespaceMemberships = rootNamespaces
				}

				mockModules.On("GetModules", mock.Anything, &db.GetModulesInput{
					Filter: expectedFilter,
				}).Return(&getModulesResponse, nil)
			}

			dbClient := db.Client{
				TerraformModules: mockModules,
			}

			testLogger, _ := logger.NewForTest()

			service := newService(testLogger, &dbClient, nil, nil, nil, test.handleCaller, testMaxUploadSize)

			resp, err := service.GetModules(auth.WithCaller(ctx, mockCaller), test.input)

			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err))
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if test.expectModule != nil {
				assert.Equal(t, 1, len(resp.Modules))
				assert.Equal(t, test.expectModule, &resp.Modules[0])
			} else {
				assert.Equal(t, 0, len(resp.Modules))
			}
		})
	}
}

func TestCreateModule(t *testing.T) {
	groupID := "group123"

	// Test cases
	tests := []struct {
		authError             error
		group                 *models.Group
		expectCreatedModule   *models.TerraformModule
		name                  string
		expectErrCode         errors.CodeType
		input                 CreateModuleInput
		limit                 int
		injectModulesPerGroup int32
		exceedsLimit          bool
	}{
		{
			name: "create module in root group",
			input: CreateModuleInput{
				Name:    "test-module",
				System:  "aws",
				GroupID: groupID,
				Private: true,
			},
			group: &models.Group{
				ParentID: "",
				FullPath: "root-group",
			},
			expectCreatedModule: &models.TerraformModule{
				Name:        "test-module",
				System:      "aws",
				GroupID:     groupID,
				RootGroupID: groupID,
				Private:     true,
				CreatedBy:   mockCallerActor().WithSubject("mockSubject"),
			},
			limit:                 5,
			injectModulesPerGroup: 5,
		},
		{
			name: "create module in nested group",
			input: CreateModuleInput{
				Name:    "test-module",
				System:  "aws",
				GroupID: groupID,
				Private: true,
			},
			group: &models.Group{
				ParentID: "root-group",
				FullPath: "root-group/group-1",
			},
			expectCreatedModule: &models.TerraformModule{
				Name:        "test-module",
				System:      "aws",
				GroupID:     groupID,
				RootGroupID: "root-group",
				Private:     true,
				CreatedBy:   mockCallerActor().WithSubject("mockSubject"),
			},
			limit:                 5,
			injectModulesPerGroup: 5,
		},
		{
			name: "subject does not have deployer role",
			input: CreateModuleInput{
				Name:    "test-module",
				System:  "aws",
				GroupID: groupID,
				Private: true,
			},
			authError:     errors.New("Unauthorized", errors.WithErrorCode(errors.EForbidden)),
			expectErrCode: errors.EForbidden,
		},
		{
			name: "exceeds limit",
			input: CreateModuleInput{
				Name:    "test-module",
				System:  "aws",
				GroupID: groupID,
				Private: true,
			},
			group: &models.Group{
				ParentID: "",
				FullPath: "root-group",
			},
			expectCreatedModule: &models.TerraformModule{
				Name:        "test-module",
				System:      "aws",
				GroupID:     groupID,
				RootGroupID: groupID,
				Private:     true,
				CreatedBy:   mockCallerActor().WithSubject("mockSubject"),
			},
			limit:                 5,
			injectModulesPerGroup: 6,
			exceedsLimit:          true,
			expectErrCode:         errors.EInvalid,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockCaller := auth.MockCaller{}
			mockCaller.Test(t)

			mockCaller.On("RequirePermission", mock.Anything, models.CreateTerraformModulePermission, mock.Anything).Return(test.authError)
			mockCaller.On("GetActor").Return(mockCallerActor().WithSubject("mockSubject"))

			mockTransactions := db.NewMockTransactions(t)
			mockModules := db.NewMockTerraformModules(t)
			mockGroups := db.NewMockGroups(t)
			mockResourceLimits := db.NewMockResourceLimits(t)

			if test.authError == nil {
				mockTransactions.On("BeginTx", mock.Anything).Return(auth.WithCaller(ctx, testUserCaller()), nil)
				mockTransactions.On("RollbackTx", mock.Anything).Return(nil)
				if !test.exceedsLimit {
					mockTransactions.On("CommitTx", mock.Anything).Return(nil)
				}
			}

			if test.expectCreatedModule != nil {
				mockModules.On("CreateModule", mock.Anything, test.expectCreatedModule).
					Return(func(_ context.Context, m *models.TerraformModule) (*models.TerraformModule, error) {
						created := *m
						created.Metadata.ID = testModuleID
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
				Transactions:     mockTransactions,
				TerraformModules: mockModules,
				Groups:           mockGroups,
				ResourceLimits:   mockResourceLimits,
			}
			rec := audittest.Stub(t, &dbClient)

			// Called inside transaction to check resource limits.
			if test.limit > 0 {
				mockModules.On("GetModules", mock.Anything, mock.Anything).Return(&db.GetModulesInput{
					Filter: &db.TerraformModuleFilter{
						GroupID: &groupID,
					},
					PaginationOptions: &pagination.Options{
						First: ptr.Int32(0),
					},
				}).Return(func(ctx context.Context, input *db.GetModulesInput) *db.ModulesResult {
					_ = ctx
					_ = input

					return &db.ModulesResult{
						PageInfo: &pagination.PageInfo{
							TotalCount: pagination.StaticCount(test.injectModulesPerGroup),
						},
					}
				}, nil)

				mockResourceLimits.On("GetResourceLimit", mock.Anything, mock.Anything).
					Return(&models.ResourceLimit{Value: test.limit}, nil)
			}

			testLogger, _ := logger.NewForTest()

			service := NewService(testLogger, &dbClient, limits.NewLimitChecker(&dbClient), nil, asynctask.NewMockManager(t), testMaxUploadSize)

			module, err := service.CreateModule(auth.WithCaller(ctx, &mockCaller), &test.input)
			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err))
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			expected := *test.expectCreatedModule
			expected.Metadata.ID = testModuleID
			assert.Equal(t, &expected, module)

			require.Equal(t, []audit.Action{audit.ActionTerraformModuleCreate}, rec.Actions())
			assert.JSONEq(t, `{"private":true}`, string(rec.Event(audit.ActionTerraformModuleCreate).Details))
			activity := testRequireActivity(t, rec, models.ActionCreate, models.TargetTerraformModule, testModuleID, test.group.FullPath)
			assert.JSONEq(t, `{}`, string(activity.Payload))
		})
	}
}

func TestUpdateModule(t *testing.T) {
	groupID := "group123"

	// Test cases
	tests := []struct {
		authError     error
		input         *models.TerraformModule
		name          string
		expectErrCode errors.CodeType
	}{
		{
			name: "update module",
			input: &models.TerraformModule{
				Metadata: models.ResourceMetadata{
					ID:  testModuleID,
					TRN: trn.TypeTerraformModule.Build("group123/test-module/aws"),
				},
				Name:    "test-module",
				System:  "aws",
				GroupID: groupID,
				Private: true,
				Labels:  map[string]string{"env": "prod"},
			},
		},
		{
			name: "subject does not have deployer role",
			input: &models.TerraformModule{
				Metadata: models.ResourceMetadata{
					ID:  "module123",
					TRN: trn.TypeTerraformModule.Build("group123/test-module/aws"),
				},
				Name:    "test-module",
				System:  "aws",
				GroupID: groupID,
			},
			authError:     errors.New("Unauthorized", errors.WithErrorCode(errors.EForbidden)),
			expectErrCode: errors.EForbidden,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockCaller := auth.MockCaller{}
			mockCaller.Test(t)

			mockCaller.On("RequirePermission", mock.Anything, models.UpdateTerraformModulePermission, mock.Anything).Return(test.authError)
			mockCaller.On("GetSubject").Return("mockSubject")

			mockTransactions := db.NewMockTransactions(t)
			mockModules := db.NewMockTerraformModules(t)

			if test.authError == nil {
				previous := *test.input
				previous.Private = false
				previous.Labels = map[string]string{"env": "dev"}
				mockModules.On("GetModuleByID", mock.Anything, test.input.Metadata.ID).
					Return(&previous, nil)

				mockTransactions.On("BeginTx", mock.Anything).Return(auth.WithCaller(ctx, testUserCaller()), nil)
				mockTransactions.On("RollbackTx", mock.Anything).Return(nil)
				mockTransactions.On("CommitTx", mock.Anything).Return(nil)

				mockModules.On("UpdateModule", mock.Anything, test.input).
					Return(test.input, nil)
			}

			dbClient := db.Client{
				Transactions:     mockTransactions,
				TerraformModules: mockModules,
			}
			rec := audittest.Stub(t, &dbClient)

			testLogger, _ := logger.NewForTest()

			service := NewService(testLogger, &dbClient, nil, nil, asynctask.NewMockManager(t), testMaxUploadSize)

			module, err := service.UpdateModule(auth.WithCaller(ctx, &mockCaller), test.input)
			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err))
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			assert.Equal(t, test.input, module)

			require.Equal(t, []audit.Action{audit.ActionTerraformModuleUpdate}, rec.Actions())
			assert.JSONEq(t, `{"changed_fields":["private","labels"],"label_changes":{"updated":{"env":"prod"}},"private":true}`,
				string(rec.Event(audit.ActionTerraformModuleUpdate).Details))
			activity := testRequireActivity(t, rec, models.ActionUpdate, models.TargetTerraformModule, testModuleID, "group123")
			assert.JSONEq(t, `{"labelChanges":{"updated":{"env":"prod"}}}`, string(activity.Payload))
		})
	}
}

func TestDeleteModule(t *testing.T) {
	groupID := "group123"

	// Test cases
	tests := []struct {
		authError     error
		input         *models.TerraformModule
		name          string
		expectErrCode errors.CodeType
	}{
		{
			name: "delete module",
			input: &models.TerraformModule{
				Metadata: models.ResourceMetadata{
					ID:  testModuleID,
					TRN: trn.TypeTerraformModule.Build("group123/test-module/aws"),
				},
				Name:    "test-module",
				System:  "aws",
				GroupID: groupID,
			},
		},
		{
			name: "subject does not have deployer role",
			input: &models.TerraformModule{
				Metadata: models.ResourceMetadata{
					ID:  testModuleID,
					TRN: trn.TypeTerraformModule.Build("group123/test-module/aws"),
				},
				Name:    "test-module",
				System:  "aws",
				GroupID: groupID,
			},
			authError:     errors.New("Unauthorized", errors.WithErrorCode(errors.EForbidden)),
			expectErrCode: errors.EForbidden,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockCaller := auth.MockCaller{}
			mockCaller.Test(t)

			mockCaller.On("RequirePermission", mock.Anything, models.DeleteTerraformModulePermission, mock.Anything).Return(test.authError)
			mockCaller.On("GetSubject").Return("mockSubject")

			mockTransactions := db.NewMockTransactions(t)
			mockModules := db.NewMockTerraformModules(t)

			if test.authError == nil {
				mockTransactions.On("BeginTx", mock.Anything).Return(auth.WithCaller(ctx, testUserCaller()), nil)
				mockTransactions.On("RollbackTx", mock.Anything).Return(nil)
				mockTransactions.On("CommitTx", mock.Anything).Return(nil)

				mockModules.On("DeleteModule", mock.Anything, test.input).
					Return(nil)
			}

			dbClient := db.Client{
				Transactions:     mockTransactions,
				TerraformModules: mockModules,
			}
			rec := audittest.Stub(t, &dbClient)

			testLogger, _ := logger.NewForTest()

			service := NewService(testLogger, &dbClient, nil, nil, asynctask.NewMockManager(t), testMaxUploadSize)

			err := service.DeleteModule(auth.WithCaller(ctx, &mockCaller), test.input)
			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err))
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			require.Equal(t, []audit.Action{audit.ActionTerraformModuleDelete}, rec.Actions())
			activity := testRequireActivity(t, rec, models.ActionDeleteChildResource, models.TargetGroup, groupID, "group123")
			assert.JSONEq(t, `{"name":"test-module","id":"`+testModuleID+`","type":"TERRAFORM_MODULE"}`, string(activity.Payload))
		})
	}
}

func TestGetModuleVersionByID(t *testing.T) {
	moduleVersionID := "module-version-1"
	moduleID := "module-1"
	groupID := "group-1"
	// Test cases
	tests := []struct {
		expectModuleVersion *models.TerraformModuleVersion
		expectModule        *models.TerraformModule
		name                string
		authError           error
		expectErrCode       errors.CodeType
	}{
		{
			name: "get private module version by ID",
			expectModule: &models.TerraformModule{
				Metadata: models.ResourceMetadata{ID: moduleID},
				GroupID:  groupID,
				Name:     "test-module",
				Private:  true,
			},
			expectModuleVersion: &models.TerraformModuleVersion{
				Metadata:        models.ResourceMetadata{ID: moduleVersionID},
				SemanticVersion: "1.0.0",
				ModuleID:        moduleID,
			},
		},
		{
			name: "get public module version by ID",
			expectModule: &models.TerraformModule{
				Metadata: models.ResourceMetadata{ID: moduleID},
				GroupID:  groupID,
				Name:     "test-module",
				Private:  false,
			},
			expectModuleVersion: &models.TerraformModuleVersion{
				Metadata:        models.ResourceMetadata{ID: moduleVersionID},
				SemanticVersion: "1.0.0",
				ModuleID:        moduleID,
			},
		},
		{
			name: "subject does not have access to private module version",
			expectModule: &models.TerraformModule{
				Metadata: models.ResourceMetadata{ID: moduleID},
				GroupID:  groupID,
				Name:     "test-module",
				Private:  true,
			},
			expectModuleVersion: &models.TerraformModuleVersion{
				Metadata:        models.ResourceMetadata{ID: moduleVersionID},
				SemanticVersion: "1.0.0",
				ModuleID:        moduleID,
			},
			authError:     errors.New("Unauthorized", errors.WithErrorCode(errors.EForbidden)),
			expectErrCode: errors.EForbidden,
		},
		{
			name:          "module version not found",
			expectErrCode: errors.ENotFound,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockCaller := auth.NewMockCaller(t)

			if test.expectModule != nil && test.expectModule.Private {
				mockCaller.On("RequireAccessToInheritableResource", mock.Anything, types.TerraformModuleModelType, mock.Anything).Return(test.authError)
			}

			mockModules := db.NewMockTerraformModules(t)
			mockModuleVersions := db.NewMockTerraformModuleVersions(t)

			if test.expectModule != nil {
				mockModules.On("GetModuleByID", mock.Anything, moduleID).Return(test.expectModule, nil)
			}

			mockModuleVersions.On("GetModuleVersionByID", mock.Anything, moduleVersionID).Return(test.expectModuleVersion, nil)

			dbClient := db.Client{
				TerraformModules:        mockModules,
				TerraformModuleVersions: mockModuleVersions,
			}

			testLogger, _ := logger.NewForTest()

			service := NewService(testLogger, &dbClient, nil, nil, nil, testMaxUploadSize)

			moduleVersion, err := service.GetModuleVersionByID(auth.WithCaller(ctx, mockCaller), moduleVersionID)

			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err))
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			assert.Equal(t, test.expectModuleVersion, moduleVersion)
		})
	}
}

func TestGetModuleVersionByTRN(t *testing.T) {
	sampleVersion := &models.TerraformModuleVersion{
		Metadata: models.ResourceMetadata{
			ID:  "version-1",
			TRN: trn.TypeTerraformModuleVersion.Build("group-1/module-1/version-1"),
		},
		ModuleID: "module-1",
	}

	groupID := "group-1"

	type testCase struct {
		name          string
		version       *models.TerraformModuleVersion
		isPrivate     bool
		authError     error
		expectErrCode errors.CodeType
	}

	testCases := []testCase{
		{
			name:      "get version for private module by TRN",
			isPrivate: true,
			version:   sampleVersion,
		},
		{
			name:    "get version for public module by TRN",
			version: sampleVersion,
		},
		{
			name:          "subject does not have access to private module version",
			isPrivate:     true,
			version:       sampleVersion,
			authError:     errors.New("Forbidden", errors.WithErrorCode(errors.EForbidden)),
			expectErrCode: errors.EForbidden,
		},
		{
			name:          "module version not found",
			expectErrCode: errors.ENotFound,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx := t.Context()

			mockCaller := auth.NewMockCaller(t)
			mockModules := db.NewMockTerraformModules(t)
			mockModuleVersions := db.NewMockTerraformModuleVersions(t)

			mockModuleVersions.On("GetModuleVersionByTRN", mock.Anything, sampleVersion.Metadata.TRN).Return(test.version, nil)

			if test.version != nil {
				mockModules.On("GetModuleByID", mock.Anything, sampleVersion.ModuleID).Return(&models.TerraformModule{
					Metadata: models.ResourceMetadata{ID: sampleVersion.ModuleID},
					GroupID:  groupID,
					Private:  test.isPrivate,
				}, nil)
			}

			if test.isPrivate {
				mockCaller.On("RequireAccessToInheritableResource", mock.Anything, types.TerraformModuleModelType, mock.Anything).Return(test.authError)
			}

			dbClient := &db.Client{
				TerraformModules:        mockModules,
				TerraformModuleVersions: mockModuleVersions,
			}

			service := &service{
				dbClient: dbClient,
			}

			moduleVersion, err := service.GetModuleVersionByTRN(auth.WithCaller(ctx, mockCaller), sampleVersion.Metadata.TRN)

			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err))
				return
			}

			require.NoError(t, err)
			assert.Equal(t, test.version, moduleVersion)
		})
	}
}

func TestGetModuleVersions(t *testing.T) {
	moduleVersionID := "module-version-1"
	moduleID := "module-1"
	groupID := "group-1"
	// Test cases
	tests := []struct {
		expectModuleVersion *models.TerraformModuleVersion
		expectModule        *models.TerraformModule
		name                string
		authError           error
		expectErrCode       errors.CodeType
	}{
		{
			name: "get versions for private module",
			expectModule: &models.TerraformModule{
				Metadata: models.ResourceMetadata{ID: moduleID},
				GroupID:  groupID,
				Name:     "test-module",
				Private:  true,
			},
			expectModuleVersion: &models.TerraformModuleVersion{
				Metadata:        models.ResourceMetadata{ID: moduleVersionID},
				SemanticVersion: "1.0.0",
				ModuleID:        moduleID,
			},
		},
		{
			name: "get versions for public module",
			expectModule: &models.TerraformModule{
				Metadata: models.ResourceMetadata{ID: moduleID},
				GroupID:  groupID,
				Name:     "test-module",
				Private:  false,
			},
			expectModuleVersion: &models.TerraformModuleVersion{
				Metadata:        models.ResourceMetadata{ID: moduleVersionID},
				SemanticVersion: "1.0.0",
				ModuleID:        moduleID,
			},
		},
		{
			name: "subject does not have access to private module",
			expectModule: &models.TerraformModule{
				Metadata: models.ResourceMetadata{ID: moduleID},
				GroupID:  groupID,
				Name:     "test-module",
				Private:  true,
			},
			expectModuleVersion: &models.TerraformModuleVersion{
				Metadata:        models.ResourceMetadata{ID: moduleVersionID},
				SemanticVersion: "1.0.0",
				ModuleID:        moduleID,
			},
			authError:     errors.New("Unauthorized", errors.WithErrorCode(errors.EForbidden)),
			expectErrCode: errors.EForbidden,
		},
		{
			name: "module doesn't have any versions",
			expectModule: &models.TerraformModule{
				Metadata: models.ResourceMetadata{ID: moduleID},
				GroupID:  groupID,
				Name:     "test-module",
				Private:  true,
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockCaller := auth.NewMockCaller(t)

			if test.expectModule != nil && test.expectModule.Private {
				mockCaller.On("RequireAccessToInheritableResource", mock.Anything, types.TerraformModuleModelType, mock.Anything).Return(test.authError)
			}

			mockModules := db.NewMockTerraformModules(t)
			mockModuleVersions := db.NewMockTerraformModuleVersions(t)

			if test.expectModule != nil {
				mockModules.On("GetModuleByID", mock.Anything, moduleID).Return(test.expectModule, nil)
			}

			getModuleVersionsResponse := db.ModuleVersionsResult{
				ModuleVersions: []models.TerraformModuleVersion{},
			}

			if test.expectModuleVersion != nil {
				getModuleVersionsResponse.ModuleVersions = append(getModuleVersionsResponse.ModuleVersions, *test.expectModuleVersion)
			}

			if test.authError == nil {
				mockModuleVersions.On("GetModuleVersions", mock.Anything, &db.GetModuleVersionsInput{
					Filter: &db.TerraformModuleVersionFilter{
						ModuleID: &moduleID,
					},
				}).Return(&getModuleVersionsResponse, nil)
			}

			dbClient := db.Client{
				TerraformModules:        mockModules,
				TerraformModuleVersions: mockModuleVersions,
			}

			testLogger, _ := logger.NewForTest()

			service := NewService(testLogger, &dbClient, nil, nil, nil, testMaxUploadSize)

			response, err := service.GetModuleVersions(auth.WithCaller(ctx, mockCaller), &GetModuleVersionsInput{
				ModuleID: moduleID,
			})

			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err))
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if test.expectModuleVersion != nil {
				assert.Equal(t, 1, len(response.ModuleVersions))
				assert.Equal(t, test.expectModuleVersion, &response.ModuleVersions[0])
			} else {
				assert.Equal(t, 0, len(response.ModuleVersions))
			}
		})
	}
}

func TestGetModuleVersionsByIDs(t *testing.T) {
	moduleVersionID := "module-version-1"
	moduleID := "module-1"
	groupID := "group-1"
	// Test cases
	tests := []struct {
		expectModuleVersion *models.TerraformModuleVersion
		expectModule        *models.TerraformModule
		name                string
		authError           error
		expectErrCode       errors.CodeType
		// expectHidden is set when the caller can't view the module, whose versions are left out.
		expectHidden bool
	}{
		{
			name: "get module version by ID for private module",
			expectModule: &models.TerraformModule{
				Metadata: models.ResourceMetadata{
					ID:  moduleID,
					TRN: trn.TypeTerraformModule.Build("some-group/test-module"),
				},
				GroupID: groupID,
				Name:    "test-module",
				Private: true,
			},
			expectModuleVersion: &models.TerraformModuleVersion{
				Metadata:        models.ResourceMetadata{ID: moduleVersionID},
				SemanticVersion: "1.0.0",
				ModuleID:        moduleID,
			},
		},
		{
			name: "get module version by ID for public module",
			expectModule: &models.TerraformModule{
				Metadata: models.ResourceMetadata{
					ID:  moduleID,
					TRN: trn.TypeTerraformModule.Build("some-group/test-module"),
				},
				GroupID: groupID,
				Name:    "test-module",
				Private: false,
			},
			expectModuleVersion: &models.TerraformModuleVersion{
				Metadata:        models.ResourceMetadata{ID: moduleVersionID},
				SemanticVersion: "1.0.0",
				ModuleID:        moduleID,
			},
		},
		{
			name: "subject does not have access to private module",
			expectModule: &models.TerraformModule{
				Metadata: models.ResourceMetadata{
					ID:  moduleID,
					TRN: trn.TypeTerraformModule.Build("some-group/test-module"),
				},
				GroupID: groupID,
				Name:    "test-module",
				Private: true,
			},
			expectModuleVersion: &models.TerraformModuleVersion{
				Metadata:        models.ResourceMetadata{ID: moduleVersionID},
				SemanticVersion: "1.0.0",
				ModuleID:        moduleID,
			},
			authError:    errors.New("Unauthorized", errors.WithErrorCode(errors.EForbidden)),
			expectHidden: true,
		},
		{
			name: "an authorization failure other than forbidden fails the request",
			expectModule: &models.TerraformModule{
				Metadata: models.ResourceMetadata{
					ID:  moduleID,
					TRN: trn.TypeTerraformModule.Build("some-group/test-module"),
				},
				GroupID: groupID,
				Name:    "test-module",
				Private: true,
			},
			expectModuleVersion: &models.TerraformModuleVersion{
				Metadata:        models.ResourceMetadata{ID: moduleVersionID},
				SemanticVersion: "1.0.0",
				ModuleID:        moduleID,
			},
			authError:     errors.New("failed", errors.WithErrorCode(errors.EInternal)),
			expectErrCode: errors.EInternal,
		},
		{
			name: "module version not found",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockCaller := auth.NewMockCaller(t)

			if test.expectModule != nil && test.expectModule.Private {
				mockCaller.On("RequireAccessToInheritableResource", mock.Anything, types.TerraformModuleModelType, mock.Anything).Return(test.authError)
			}

			mockModules := db.NewMockTerraformModules(t)
			mockModuleVersions := db.NewMockTerraformModuleVersions(t)

			if test.expectModuleVersion != nil {
				getModulesResponse := db.ModulesResult{
					Modules: []models.TerraformModule{},
				}

				if test.expectModule != nil {
					getModulesResponse.Modules = append(getModulesResponse.Modules, *test.expectModule)
				}

				mockModules.On("GetModules", mock.Anything, &db.GetModulesInput{
					Filter: &db.TerraformModuleFilter{
						TerraformModuleIDs: []string{moduleID},
					},
				}).Return(&getModulesResponse, nil)
			}

			getModuleVersionsResponse := db.ModuleVersionsResult{
				ModuleVersions: []models.TerraformModuleVersion{},
			}

			if test.expectModuleVersion != nil {
				getModuleVersionsResponse.ModuleVersions = append(getModuleVersionsResponse.ModuleVersions, *test.expectModuleVersion)
			}

			mockModuleVersions.On("GetModuleVersions", mock.Anything, &db.GetModuleVersionsInput{
				Filter: &db.TerraformModuleVersionFilter{
					ModuleVersionIDs: []string{moduleVersionID},
				},
			}).Return(&getModuleVersionsResponse, nil)

			dbClient := db.Client{
				TerraformModules:        mockModules,
				TerraformModuleVersions: mockModuleVersions,
			}

			testLogger, _ := logger.NewForTest()

			service := NewService(testLogger, &dbClient, nil, nil, nil, testMaxUploadSize)

			moduleVersions, err := service.GetModuleVersionsByIDs(auth.WithCaller(ctx, mockCaller), []string{moduleVersionID})

			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err))
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if test.expectModuleVersion != nil && !test.expectHidden {
				assert.Equal(t, 1, len(moduleVersions))
				assert.Equal(t, test.expectModuleVersion, &moduleVersions[0])
			} else {
				assert.Equal(t, 0, len(moduleVersions))
			}
		})
	}
}

func TestCreateModuleVersion(t *testing.T) {
	moduleID := testModuleID
	groupID := "group123"
	currentTime := time.Now().UTC()

	// Test cases
	tests := []struct {
		authError                  error
		latestModuleVersion        *models.TerraformModuleVersion
		expectUpdatedModuleVersion *models.TerraformModuleVersion
		expectCreatedModuleVersion *models.TerraformModuleVersion
		name                       string
		expectErrCode              errors.CodeType
		input                      CreateModuleVersionInput
		limit                      int
		injectVersionsPerModule    int32
		exceedsLimit               bool
	}{
		{
			name: "subject does not have deployer role",
			input: CreateModuleVersionInput{
				SemanticVersion: "0.1.0",
				ModuleID:        moduleID,
			},
			authError:     errors.New("Unauthorized", errors.WithErrorCode(errors.EForbidden)),
			expectErrCode: errors.EForbidden,
		},
		{
			name: "existing latest is a pre-release and new version is not a pre-release",
			input: CreateModuleVersionInput{
				SemanticVersion: "0.1.0",
				ModuleID:        moduleID,
			},
			latestModuleVersion: &models.TerraformModuleVersion{
				SemanticVersion: "1.0.0-pre",
				Latest:          true,
			},
			expectUpdatedModuleVersion: &models.TerraformModuleVersion{
				SemanticVersion: "1.0.0-pre",
				Latest:          false,
			},
			expectCreatedModuleVersion: &models.TerraformModuleVersion{
				Metadata: models.ResourceMetadata{
					CreationTimestamp: &currentTime,
				},
				SemanticVersion: "0.1.0",
				Latest:          true,
			},
			limit:                   5,
			injectVersionsPerModule: 5,
		},
		{
			name: "existing latest is not a pre-release and new version is a pre-release",
			input: CreateModuleVersionInput{
				SemanticVersion: "1.0.0-pre",
				ModuleID:        moduleID,
			},
			latestModuleVersion: &models.TerraformModuleVersion{
				SemanticVersion: "0.0.1",
				Latest:          true,
			},
			expectCreatedModuleVersion: &models.TerraformModuleVersion{
				Metadata: models.ResourceMetadata{
					CreationTimestamp: &currentTime,
				},
				SemanticVersion: "1.0.0-pre",
				Latest:          false,
			},
			limit:                   5,
			injectVersionsPerModule: 5,
		},
		{
			name: "existing latest is a pre-release and new version is a pre-release",
			input: CreateModuleVersionInput{
				SemanticVersion: "1.0.0-pre",
				ModuleID:        moduleID,
			},
			latestModuleVersion: &models.TerraformModuleVersion{
				SemanticVersion: "0.0.1-pre",
				Latest:          true,
			},
			expectUpdatedModuleVersion: &models.TerraformModuleVersion{
				SemanticVersion: "0.0.1-pre",
				Latest:          false,
			},
			expectCreatedModuleVersion: &models.TerraformModuleVersion{
				Metadata: models.ResourceMetadata{
					CreationTimestamp: &currentTime,
				},
				SemanticVersion: "1.0.0-pre",
				Latest:          true,
			},
			limit:                   5,
			injectVersionsPerModule: 5,
		},
		{
			name: "existing latest is not a pre-release and new version is not a pre-release",
			input: CreateModuleVersionInput{
				SemanticVersion: "1.0.0",
				ModuleID:        moduleID,
			},
			latestModuleVersion: &models.TerraformModuleVersion{
				SemanticVersion: "0.0.1",
				Latest:          true,
			},
			expectUpdatedModuleVersion: &models.TerraformModuleVersion{
				SemanticVersion: "0.0.1",
				Latest:          false,
			},
			expectCreatedModuleVersion: &models.TerraformModuleVersion{
				Metadata: models.ResourceMetadata{
					CreationTimestamp: &currentTime,
				},
				SemanticVersion: "1.0.0",
				Latest:          true,
			},
			limit:                   5,
			injectVersionsPerModule: 5,
		},
		{
			name: "no current latest and new version is not a pre-release",
			input: CreateModuleVersionInput{
				SemanticVersion: "1.0.0",
				ModuleID:        moduleID,
			},
			expectCreatedModuleVersion: &models.TerraformModuleVersion{
				Metadata: models.ResourceMetadata{
					CreationTimestamp: &currentTime,
				},
				SemanticVersion: "1.0.0",
				Latest:          true,
				Status:          models.TerraformModuleVersionStatusPending,
			},
			limit:                   5,
			injectVersionsPerModule: 5,
		},
		{
			name: "no current latest and new version is a pre-release",
			input: CreateModuleVersionInput{
				SemanticVersion: "1.0.0-pre",
				ModuleID:        moduleID,
			},
			expectCreatedModuleVersion: &models.TerraformModuleVersion{
				Metadata: models.ResourceMetadata{
					CreationTimestamp: &currentTime,
				},
				SemanticVersion: "1.0.0-pre",
				Latest:          true,
			},
			limit:                   5,
			injectVersionsPerModule: 5,
		},
		{
			name: "exceeds limit",
			input: CreateModuleVersionInput{
				SemanticVersion: "1.0.0-pre",
				ModuleID:        moduleID,
			},
			expectCreatedModuleVersion: &models.TerraformModuleVersion{
				Metadata: models.ResourceMetadata{
					CreationTimestamp: &currentTime,
				},
				SemanticVersion: "1.0.0-pre",
				Latest:          true,
			},
			limit:                   5,
			injectVersionsPerModule: 6,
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

			mockCaller.On("RequirePermission", mock.Anything, models.UpdateTerraformModulePermission, mock.Anything).Return(test.authError)
			mockCaller.On("GetActor").Return(mockCallerActor().WithSubject("mockSubject"))

			mockTransactions := db.MockTransactions{}
			mockTransactions.Test(t)

			mockModules := db.MockTerraformModules{}
			mockModules.Test(t)

			mockModuleVersions := db.MockTerraformModuleVersions{}
			mockModuleVersions.Test(t)

			mockGroups := db.MockGroups{}
			mockGroups.Test(t)

			mockResourceLimits := db.NewMockResourceLimits(t)

			mockTransactions.On("BeginTx", mock.Anything).Return(auth.WithCaller(ctx, testUserCaller()), nil)
			mockTransactions.On("RollbackTx", mock.Anything).Return(nil)
			mockTransactions.On("CommitTx", mock.Anything).Return(nil)

			mockModules.On("GetModuleByID", mock.Anything, moduleID).Return(&models.TerraformModule{
				Metadata: models.ResourceMetadata{
					ID:  moduleID,
					TRN: trn.TypeTerraformModule.Build("testgroup/testmodule/aws"),
				},
				GroupID: groupID,
			}, nil)

			moduleVersionsResult := db.ModuleVersionsResult{
				ModuleVersions: []models.TerraformModuleVersion{},
			}

			if test.latestModuleVersion != nil {
				moduleVersionsResult.ModuleVersions = append(moduleVersionsResult.ModuleVersions, *test.latestModuleVersion)
			}

			if test.authError == nil {
				mockModuleVersions.On("GetModuleVersions", mock.Anything, &db.GetModuleVersionsInput{
					PaginationOptions: &pagination.Options{
						First: ptr.Int32(1),
					},
					Filter: &db.TerraformModuleVersionFilter{
						ModuleID: &moduleID,
						Latest:   ptr.Bool(true),
					},
				}).Return(&moduleVersionsResult, nil)

				if test.expectUpdatedModuleVersion != nil {
					mockModuleVersions.On("UpdateModuleVersion", mock.Anything, test.expectUpdatedModuleVersion).
						Return(test.expectUpdatedModuleVersion, nil)
				}

				mockModuleVersions.On("CreateModuleVersion", mock.Anything, &models.TerraformModuleVersion{
					ModuleID:        moduleID,
					SemanticVersion: test.expectCreatedModuleVersion.SemanticVersion,
					Latest:          test.expectCreatedModuleVersion.Latest,
					SHASum:          test.expectCreatedModuleVersion.SHASum,
					CreatedBy:       mockCallerActor().WithSubject("mockSubject"),
					Status:          models.TerraformModuleVersionStatusPending,
				}).
					Return(func(_ context.Context, _ *models.TerraformModuleVersion) (*models.TerraformModuleVersion, error) {
						created := *test.expectCreatedModuleVersion
						created.Metadata.ID = testModuleVersionID
						return &created, nil
					})

				mockGroups.On("GetGroupByID", mock.Anything, mock.Anything).Return(&models.Group{
					FullPath: "testGroupFullPath",
				}, nil)
			}

			// Called inside transaction to check resource limits.
			if test.limit > 0 {
				mockModuleVersions.On("GetModuleVersions", mock.Anything, mock.Anything).Return(&db.GetModuleVersionsInput{
					Filter: &db.TerraformModuleVersionFilter{
						ModuleID: &test.input.ModuleID,
					},
					PaginationOptions: &pagination.Options{
						First: ptr.Int32(0),
					},
				}).Return(func(ctx context.Context, input *db.GetModuleVersionsInput) *db.ModuleVersionsResult {
					_ = ctx
					_ = input

					return &db.ModuleVersionsResult{
						PageInfo: &pagination.PageInfo{
							TotalCount: pagination.StaticCount(test.injectVersionsPerModule),
						},
					}
				}, nil)

				mockResourceLimits.On("GetResourceLimit", mock.Anything, mock.Anything).
					Return(&models.ResourceLimit{Value: test.limit}, nil)
			}

			dbClient := db.Client{
				Transactions:            &mockTransactions,
				TerraformModules:        &mockModules,
				TerraformModuleVersions: &mockModuleVersions,
				Groups:                  &mockGroups,
				ResourceLimits:          mockResourceLimits,
			}
			rec := audittest.Stub(t, &dbClient)

			testLogger, _ := logger.NewForTest()

			service := NewService(testLogger, &dbClient, limits.NewLimitChecker(&dbClient), nil, asynctask.NewMockManager(t), testMaxUploadSize)

			moduleVersion, err := service.CreateModuleVersion(auth.WithCaller(ctx, &mockCaller), &test.input)
			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err))
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			assert.Equal(t, test.expectCreatedModuleVersion.SemanticVersion, moduleVersion.SemanticVersion)
			assert.Equal(t, test.expectCreatedModuleVersion.Latest, moduleVersion.Latest)

			require.Equal(t, []audit.Action{audit.ActionTerraformModuleVersionCreate}, rec.Actions())
			event := rec.Event(audit.ActionTerraformModuleVersionCreate)
			assert.Equal(t, []string{testModuleVersionID, moduleID}, testTargetIDs(event))
			assert.JSONEq(t, `{"version":"`+test.expectCreatedModuleVersion.SemanticVersion+`"}`, string(event.Details))
			testRequireActivity(t, rec, models.ActionCreate, models.TargetTerraformModuleVersion, testModuleVersionID, "testgroup")
		})
	}
}

func TestDeleteModuleVersion(t *testing.T) {
	moduleID := testModuleID
	groupID := "group123"

	// Test cases
	tests := []struct {
		authError                  error
		expectUpdatedModuleVersion *models.TerraformModuleVersion
		name                       string
		expectErrCode              errors.CodeType
		existingModuleVersions     []models.TerraformModuleVersion
		moduleVersionToDelete      models.TerraformModuleVersion
	}{
		{
			name: "subject does not have deployer role",
			moduleVersionToDelete: models.TerraformModuleVersion{
				Metadata:        models.ResourceMetadata{ID: testModuleVersionID},
				ModuleID:        moduleID,
				SemanticVersion: "1.0.0",
				Latest:          true,
			},
			authError:     errors.New("Forbidden", errors.WithErrorCode(errors.EForbidden)),
			expectErrCode: errors.EForbidden,
		},
		{
			name: "version to delete is the latest version",
			moduleVersionToDelete: models.TerraformModuleVersion{
				Metadata:        models.ResourceMetadata{ID: testModuleVersionID},
				ModuleID:        moduleID,
				SemanticVersion: "1.0.0",
				Latest:          true,
			},
			existingModuleVersions: []models.TerraformModuleVersion{
				{
					Metadata:        models.ResourceMetadata{ID: testModuleVersionID},
					ModuleID:        moduleID,
					SemanticVersion: "1.0.0",
					Latest:          true,
				},
				{
					Metadata:        models.ResourceMetadata{ID: "2"},
					ModuleID:        moduleID,
					SemanticVersion: "1.0.0-pre",
					Latest:          false,
				},
				{
					Metadata:        models.ResourceMetadata{ID: "2"},
					ModuleID:        moduleID,
					SemanticVersion: "0.9.0",
					Latest:          false,
				},
			},
			expectUpdatedModuleVersion: &models.TerraformModuleVersion{
				Metadata:        models.ResourceMetadata{ID: "2"},
				ModuleID:        moduleID,
				SemanticVersion: "0.9.0",
				Latest:          true,
			},
		},
		{
			name: "version to delete is not the latest version",
			moduleVersionToDelete: models.TerraformModuleVersion{
				Metadata:        models.ResourceMetadata{ID: testModuleVersionID},
				ModuleID:        moduleID,
				SemanticVersion: "1.0.0",
				Latest:          false,
			},
			existingModuleVersions: []models.TerraformModuleVersion{
				{
					Metadata:        models.ResourceMetadata{ID: testModuleVersionID},
					ModuleID:        moduleID,
					SemanticVersion: "1.0.0",
					Latest:          false,
				},
				{
					Metadata:        models.ResourceMetadata{ID: "2"},
					ModuleID:        moduleID,
					SemanticVersion: "1.0.1",
					Latest:          true,
				},
				{
					Metadata:        models.ResourceMetadata{ID: "2"},
					ModuleID:        moduleID,
					SemanticVersion: "0.9.0",
					Latest:          false,
				},
			},
		},
		{
			name: "version to delete is the latest version and a pre-release",
			moduleVersionToDelete: models.TerraformModuleVersion{
				Metadata:        models.ResourceMetadata{ID: testModuleVersionID},
				ModuleID:        moduleID,
				SemanticVersion: "1.0.0-pre.2",
				Latest:          true,
			},
			existingModuleVersions: []models.TerraformModuleVersion{
				{
					Metadata:        models.ResourceMetadata{ID: testModuleVersionID},
					ModuleID:        moduleID,
					SemanticVersion: "1.0.0-pre.2",
					Latest:          true,
				},
				{
					Metadata:        models.ResourceMetadata{ID: "2"},
					ModuleID:        moduleID,
					SemanticVersion: "1.0.0-pre.1",
					Latest:          false,
				},
			},
			expectUpdatedModuleVersion: &models.TerraformModuleVersion{
				Metadata:        models.ResourceMetadata{ID: "2"},
				ModuleID:        moduleID,
				SemanticVersion: "1.0.0-pre.1",
				Latest:          true,
			},
		},
		{
			name: "version to delete is the only version",
			moduleVersionToDelete: models.TerraformModuleVersion{
				Metadata:        models.ResourceMetadata{ID: testModuleVersionID},
				ModuleID:        moduleID,
				SemanticVersion: "1.0.0",
				Latest:          true,
			},
			existingModuleVersions: []models.TerraformModuleVersion{
				{
					Metadata:        models.ResourceMetadata{ID: testModuleVersionID},
					ModuleID:        moduleID,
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

			mockCaller.On("RequirePermission", mock.Anything, models.UpdateTerraformModulePermission, mock.Anything).Return(test.authError)
			mockCaller.On("GetSubject").Return("mockSubject")

			mockTransactions := db.MockTransactions{}
			mockTransactions.Test(t)

			mockModules := db.MockTerraformModules{}
			mockModules.Test(t)

			mockModuleVersions := db.MockTerraformModuleVersions{}
			mockModuleVersions.Test(t)

			mockTransactions.On("BeginTx", mock.Anything).Return(auth.WithCaller(ctx, &auth.SystemCaller{}), nil)
			mockTransactions.On("RollbackTx", mock.Anything).Return(nil)
			mockTransactions.On("CommitTx", mock.Anything).Return(nil)

			mockModules.On("GetModuleByID", mock.Anything, moduleID).Return(&models.TerraformModule{
				Metadata: models.ResourceMetadata{
					ID:  moduleID,
					TRN: trn.TypeTerraformModule.Build("group123/module123/aws"),
				},
				GroupID: groupID,
			}, nil)

			if test.authError == nil {
				moduleVersionsResult := db.ModuleVersionsResult{
					ModuleVersions: test.existingModuleVersions,
				}

				mockModuleVersions.On("GetModuleVersions", mock.Anything, &db.GetModuleVersionsInput{
					Filter: &db.TerraformModuleVersionFilter{
						ModuleID: &moduleID,
					},
				}).Return(&moduleVersionsResult, nil)

				if test.expectUpdatedModuleVersion != nil {
					mockModuleVersions.On("UpdateModuleVersion", mock.Anything, test.expectUpdatedModuleVersion).
						Return(test.expectUpdatedModuleVersion, nil)
				}

				mockModuleVersions.On("DeleteModuleVersion", mock.Anything, &test.moduleVersionToDelete).Return(nil)
			}

			dbClient := db.Client{
				Transactions:            &mockTransactions,
				TerraformModules:        &mockModules,
				TerraformModuleVersions: &mockModuleVersions,
			}
			rec := audittest.Stub(t, &dbClient)

			testLogger, _ := logger.NewForTest()

			service := NewService(testLogger, &dbClient, nil, nil, nil, testMaxUploadSize)

			err := service.DeleteModuleVersion(auth.WithCaller(ctx, &mockCaller), &test.moduleVersionToDelete)
			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err))
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			require.Equal(t, []audit.Action{audit.ActionTerraformModuleVersionDelete}, rec.Actions())
			event := rec.Event(audit.ActionTerraformModuleVersionDelete)
			assert.Equal(t, []string{testModuleVersionID, testModuleID}, testTargetIDs(event))
			assert.JSONEq(t, `{"version":"`+test.moduleVersionToDelete.SemanticVersion+`"}`, string(event.Details))
		})
	}
}

func TestGetModuleConfigurationDetails(t *testing.T) {
	moduleVersionID := "module-version-1"
	moduleID := "module-1"
	groupID := "group-1"
	// Test cases
	tests := []struct {
		input         *models.TerraformModuleVersion
		module        *models.TerraformModule
		expectDetails *ModuleConfigurationDetails
		path          string
		name          string
		authError     error
		expectErrCode errors.CodeType
	}{
		{
			name: "get config details for private module",
			input: &models.TerraformModuleVersion{
				Metadata: models.ResourceMetadata{ID: moduleVersionID},
				ModuleID: moduleID,
			},
			module: &models.TerraformModule{
				Metadata: models.ResourceMetadata{ID: moduleID},
				GroupID:  groupID,
				Name:     "test-module",
				Private:  true,
			},
			path:          "root",
			expectDetails: &ModuleConfigurationDetails{},
		},
		{
			name: "get config details for public module",
			input: &models.TerraformModuleVersion{
				Metadata: models.ResourceMetadata{ID: moduleVersionID},
				ModuleID: moduleID,
			},
			module: &models.TerraformModule{
				Metadata: models.ResourceMetadata{ID: moduleID},
				GroupID:  groupID,
				Name:     "test-module",
				Private:  false,
			},
			path:          "examples/example1",
			expectDetails: &ModuleConfigurationDetails{},
		},
		{
			name: "path escapes the module version",
			input: &models.TerraformModuleVersion{
				Metadata: models.ResourceMetadata{ID: moduleVersionID},
				ModuleID: moduleID,
			},
			module: &models.TerraformModule{
				Metadata: models.ResourceMetadata{ID: moduleID},
				GroupID:  groupID,
				Name:     "test-module",
				Private:  true,
			},
			path:          "../../other-module/other-version/metadata/root",
			expectErrCode: errors.EInvalid,
		},
		{
			name: "absolute path",
			input: &models.TerraformModuleVersion{
				Metadata: models.ResourceMetadata{ID: moduleVersionID},
				ModuleID: moduleID,
			},
			module: &models.TerraformModule{
				Metadata: models.ResourceMetadata{ID: moduleID},
				GroupID:  groupID,
				Name:     "test-module",
				Private:  true,
			},
			path:          "/root",
			expectErrCode: errors.EInvalid,
		},
		{
			name: "path with a dot dot segment",
			input: &models.TerraformModuleVersion{
				Metadata: models.ResourceMetadata{ID: moduleVersionID},
				ModuleID: moduleID,
			},
			module: &models.TerraformModule{
				Metadata: models.ResourceMetadata{ID: moduleID},
				GroupID:  groupID,
				Name:     "test-module",
				Private:  true,
			},
			path:          "modules/../root",
			expectErrCode: errors.EInvalid,
		},
		{
			name: "path with a backslash",
			input: &models.TerraformModuleVersion{
				Metadata: models.ResourceMetadata{ID: moduleVersionID},
				ModuleID: moduleID,
			},
			module: &models.TerraformModule{
				Metadata: models.ResourceMetadata{ID: moduleID},
				GroupID:  groupID,
				Name:     "test-module",
				Private:  true,
			},
			path:          "modules\\network",
			expectErrCode: errors.EInvalid,
		},
		{
			name: "empty path",
			input: &models.TerraformModuleVersion{
				Metadata: models.ResourceMetadata{ID: moduleVersionID},
				ModuleID: moduleID,
			},
			module: &models.TerraformModule{
				Metadata: models.ResourceMetadata{ID: moduleID},
				GroupID:  groupID,
				Name:     "test-module",
				Private:  true,
			},
			path:          "",
			expectErrCode: errors.EInvalid,
		},
		{
			name: "subject does not have access to private module",
			input: &models.TerraformModuleVersion{
				Metadata: models.ResourceMetadata{ID: moduleVersionID},
				ModuleID: moduleID,
			},
			module: &models.TerraformModule{
				Metadata: models.ResourceMetadata{ID: moduleID},
				GroupID:  groupID,
				Name:     "test-module",
				Private:  true,
			},
			authError:     errors.New("Unauthorized", errors.WithErrorCode(errors.EForbidden)),
			expectErrCode: errors.EForbidden,
		},
		{
			name: "module not found",
			input: &models.TerraformModuleVersion{
				Metadata: models.ResourceMetadata{ID: moduleVersionID},
				ModuleID: moduleID,
			},
			expectErrCode: errors.ENotFound,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockCaller := auth.NewMockCaller(t)

			if test.module != nil && test.module.Private {
				mockCaller.On("RequireAccessToInheritableResource", mock.Anything, types.TerraformModuleModelType, mock.Anything).Return(test.authError)
			}

			mockRegistryStore := NewMockRegistryStore(t)

			mockModules := db.NewMockTerraformModules(t)

			mockModules.On("GetModuleByID", mock.Anything, test.input.ModuleID).Return(test.module, nil)

			if test.expectErrCode == "" {
				mockRegistryStore.
					On("GetModuleConfigurationDetails", mock.Anything, test.input, test.module, test.path).
					Return(io.NopCloser(strings.NewReader("{}")), nil)
			}

			dbClient := db.Client{
				TerraformModules: mockModules,
			}

			testLogger, _ := logger.NewForTest()

			service := NewService(testLogger, &dbClient, nil, mockRegistryStore, nil, testMaxUploadSize)

			details, err := service.GetModuleConfigurationDetails(auth.WithCaller(ctx, mockCaller), test.input, test.path)

			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err))
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			assert.Equal(t, test.expectDetails, details)
		})
	}
}

func TestUploadModuleVersionPackage(t *testing.T) {
	moduleID := testModuleID
	groupID := "group123"

	checksum := sha256.New()
	checksum.Write([]byte("test module"))
	shaSum := checksum.Sum(nil)

	// Test cases
	tests := []struct {
		authError     error
		input         *models.TerraformModuleVersion
		data          string
		name          string
		expectStatus  models.TerraformModuleVersionStatus
		expectErrCode errors.CodeType
		shaSum        []byte
	}{
		{
			name: "subject does not have deployer role",
			input: &models.TerraformModuleVersion{
				Metadata: models.ResourceMetadata{ID: testModuleVersionID},
				ModuleID: moduleID,
				Status:   models.TerraformModuleVersionStatusPending,
			},
			authError:     errors.New("Forbidden", errors.WithErrorCode(errors.EForbidden)),
			expectErrCode: errors.EForbidden,
		},
		{
			name: "module version upload is already in progress",
			input: &models.TerraformModuleVersion{
				Metadata: models.ResourceMetadata{ID: testModuleVersionID},
				ModuleID: moduleID,
				Status:   models.TerraformModuleVersionStatusUploadInProgress,
			},
			expectErrCode: errors.EConflict,
		},
		{
			name: "module version upload is already complete",
			input: &models.TerraformModuleVersion{
				Metadata: models.ResourceMetadata{ID: testModuleVersionID},
				ModuleID: moduleID,
				Status:   models.TerraformModuleVersionStatusUploaded,
			},
			expectErrCode: errors.EConflict,
		},
		{
			name: "module version upload has failed",
			input: &models.TerraformModuleVersion{
				Metadata: models.ResourceMetadata{ID: testModuleVersionID},
				ModuleID: moduleID,
				Status:   models.TerraformModuleVersionStatusErrored,
			},
			expectErrCode: errors.EConflict,
		},
		{
			name: "successsful module version upload",
			input: &models.TerraformModuleVersion{
				Metadata: models.ResourceMetadata{ID: testModuleVersionID},
				ModuleID: moduleID,
				Status:   models.TerraformModuleVersionStatusPending,
				SHASum:   shaSum,
			},
			data:         "test module",
			shaSum:       shaSum,
			expectStatus: models.TerraformModuleVersionStatusUploadInProgress,
		},
		{
			name: "checksum does not match expected",
			input: &models.TerraformModuleVersion{
				Metadata: models.ResourceMetadata{ID: testModuleVersionID},
				ModuleID: moduleID,
				Status:   models.TerraformModuleVersionStatusPending,
				SHASum:   []byte("invalid checksum"),
			},
			data:         "test module",
			shaSum:       []byte("invalid checksum"),
			expectStatus: models.TerraformModuleVersionStatusErrored,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockCaller := auth.NewMockCaller(t)

			mockCaller.On("RequirePermission", mock.Anything, models.UpdateTerraformModulePermission, mock.Anything).Return(test.authError)

			mockTransactions := db.NewMockTransactions(t)
			mockModules := db.NewMockTerraformModules(t)
			mockModuleVersions := db.NewMockTerraformModuleVersions(t)

			mockModules.On("GetModuleByID", mock.Anything, moduleID).Return(&models.TerraformModule{
				Metadata: models.ResourceMetadata{
					ID:  moduleID,
					TRN: trn.TypeTerraformModule.Build("group123/module123/aws"),
				},
				GroupID: groupID,
			}, nil)

			mockRegistryStore := NewMockRegistryStore(t)
			mockTaskManager := asynctask.NewMockManager(t)
			mockObjectStoreRefs := db.NewMockObjectStoreRefs(t)

			if test.expectErrCode == "" {
				mockRegistryStore.
					On(
						"UploadModulePackage",
						mock.Anything,
						mock.MatchedBy(func(mv *models.TerraformModuleVersion) bool {
							return mv.Metadata.ID == test.input.Metadata.ID
						}),
						mock.MatchedBy(func(m *models.TerraformModule) bool {
							return m.Metadata.ID == test.input.ModuleID
						}),
						mock.Anything,
					).
					Return(func(
						_ context.Context,
						_ *models.TerraformModuleVersion,
						_ *models.TerraformModule,
						body io.Reader,
					) (db.RetainObjectRefFunc, string, error) {
						// Read all input to calculate checksum
						_, err := io.ReadAll(body)
						return db.RetainObjectRefFunc(func(_ context.Context, _ string) error { return nil }), "registry/modules/module-1/1/package.tar.gz", err
					})

				if test.expectStatus != models.TerraformModuleVersionStatusErrored {
					mockTaskManager.On("StartTask", mock.Anything)
				}

				argMatcherFunc := mock.MatchedBy(func(mv *models.TerraformModuleVersion) bool {
					return mv.Status == test.expectStatus
				})
				mockModuleVersions.
					On("UpdateModuleVersion", mock.Anything, argMatcherFunc).
					Return(&models.TerraformModuleVersion{
						Metadata: models.ResourceMetadata{ID: testModuleVersionID},
						ModuleID: moduleID,
						Status:   test.expectStatus,
						SHASum:   test.shaSum,
					}, nil)

				mockTransactions.On("BeginTx", mock.Anything).Return(auth.WithCaller(ctx, &auth.SystemCaller{}), nil)
				mockTransactions.On("RollbackTx", mock.Anything).Return(nil)
				mockTransactions.On("CommitTx", mock.Anything).Return(nil)

			}

			dbClient := db.Client{
				Transactions:            mockTransactions,
				TerraformModules:        mockModules,
				TerraformModuleVersions: mockModuleVersions,
				ObjectStoreRefs:         mockObjectStoreRefs,
			}
			rec := audittest.Stub(t, &dbClient)

			testLogger, _ := logger.NewForTest()

			service := NewService(testLogger, &dbClient, nil, mockRegistryStore, mockTaskManager, testMaxUploadSize)

			err := service.UploadModuleVersionPackage(auth.WithCaller(ctx, mockCaller), test.input, strings.NewReader(test.data))
			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err))
				assert.Empty(t, rec.Actions())
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			// A package that doesn't match the expected checksum errors the version and isn't recorded as uploaded.
			if test.expectStatus == models.TerraformModuleVersionStatusErrored {
				assert.Empty(t, rec.Actions())
				return
			}

			require.Equal(t, []audit.Action{audit.ActionTerraformModuleVersionUpload}, rec.Actions())
			event := rec.Event(audit.ActionTerraformModuleVersionUpload)
			assert.Equal(t, []string{testModuleVersionID, testModuleID}, testTargetIDs(event))
			assert.JSONEq(t, fmt.Sprintf(`{"sha256":"%x","size_bytes":%d}`, shaSum, len(test.data)), string(event.Details))
		})
	}
}

func TestGetModuleVersionPackageDownloadURL(t *testing.T) {
	moduleVersionID := "module-version-1"
	moduleID := "module-1"
	groupID := "group-1"
	// Test cases
	tests := []struct {
		input         *models.TerraformModuleVersion
		module        *models.TerraformModule
		expectURL     string
		name          string
		authError     error
		expectErrCode errors.CodeType
	}{
		{
			name: "get download url for private module",
			input: &models.TerraformModuleVersion{
				Metadata:              models.ResourceMetadata{ID: moduleVersionID},
				ModuleID:              moduleID,
				PackageObjectStoreKey: ptr.String(fmt.Sprintf("registry/modules/%s/%s/package.tar.gz", moduleID, moduleVersionID)),
			},
			module: &models.TerraformModule{
				Metadata: models.ResourceMetadata{ID: moduleID},
				GroupID:  groupID,
				Name:     "test-module",
				Private:  true,
			},
			expectURL: "http://testdownload",
		},
		{
			name: "get download url for public module",
			input: &models.TerraformModuleVersion{
				Metadata:              models.ResourceMetadata{ID: moduleVersionID},
				ModuleID:              moduleID,
				PackageObjectStoreKey: ptr.String(fmt.Sprintf("registry/modules/%s/%s/package.tar.gz", moduleID, moduleVersionID)),
			},
			module: &models.TerraformModule{
				Metadata: models.ResourceMetadata{ID: moduleID},
				GroupID:  groupID,
				Name:     "test-module",
				Private:  false,
			},
			expectURL: "http://testdownload",
		},
		{
			name: "subject does not have access to private module",
			input: &models.TerraformModuleVersion{
				Metadata: models.ResourceMetadata{ID: moduleVersionID},
				ModuleID: moduleID,
			},
			module: &models.TerraformModule{
				Metadata: models.ResourceMetadata{ID: moduleID},
				GroupID:  groupID,
				Name:     "test-module",
				Private:  true,
			},
			authError:     errors.New("Unauthorized", errors.WithErrorCode(errors.EForbidden)),
			expectErrCode: errors.EForbidden,
		},
		{
			name: "module not found",
			input: &models.TerraformModuleVersion{
				Metadata: models.ResourceMetadata{ID: moduleVersionID},
				ModuleID: moduleID,
			},
			expectErrCode: errors.ENotFound,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockCaller := auth.NewMockCaller(t)

			if test.module != nil && test.module.Private {
				mockCaller.On("RequireAccessToInheritableResource", mock.Anything, types.TerraformModuleModelType, mock.Anything).Return(test.authError)
			}

			mockRegistryStore := NewMockRegistryStore(t)

			mockModules := db.NewMockTerraformModules(t)

			mockModules.On("GetModuleByID", mock.Anything, test.input.ModuleID).Return(test.module, nil)

			if test.expectErrCode == "" {
				mockRegistryStore.
					On("GetModulePackagePresignedURL", mock.Anything, ptr.ToString(test.input.PackageObjectStoreKey)).
					Return(test.expectURL, nil)
			}

			dbClient := db.Client{
				TerraformModules: mockModules,
			}

			testLogger, _ := logger.NewForTest()

			service := NewService(testLogger, &dbClient, nil, mockRegistryStore, nil, testMaxUploadSize)

			url, err := service.GetModuleVersionPackageDownloadURL(auth.WithCaller(ctx, mockCaller), test.input)

			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err))
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			assert.Equal(t, test.expectURL, url)
		})
	}
}

func TestCreateModuleAttestation(t *testing.T) {
	moduleID := testModuleID
	groupID := "group123"
	currentTime := time.Now().UTC()

	validAttestationData := "eyJwYXlsb2FkVHlwZSI6ImFwcGxpY2F0aW9uL3ZuZC5pbi10b3RvK2pzb24iLCJwYXlsb2FkIjoiZXlKZmRIbHdaU0k2SW1oMGRIQnpPaTh2YVc0dGRHOTBieTVwYnk5VGRHRjBaVzFsYm5RdmRqQXVNU0lzSW5CeVpXUnBZMkYwWlZSNWNHVWlPaUpqYjNOcFoyNHVjMmxuYzNSdmNtVXVaR1YyTDJGMGRHVnpkR0YwYVc5dUwzWXhJaXdpYzNWaWFtVmpkQ0k2VzNzaWJtRnRaU0k2SW1Kc2IySWlMQ0prYVdkbGMzUWlPbnNpYzJoaE1qVTJJam9pTjJGbE5EY3haV1F4T0RNNU5UTXpPVFUzTW1ZMU1qWTFZamd6TlRnMk1HVXlPR0V5WmpnMU1ERTJORFUxTWpFMFkySXlNVFJpWVdabE5EUXlNbU0zWkNKOWZWMHNJbkJ5WldScFkyRjBaU0k2ZXlKRVlYUmhJam9pZTF3aWRtVnlhV1pwWldSY0lqcDBjblZsZlZ4dUlpd2lWR2x0WlhOMFlXMXdJam9pTWpBeU1pMHhNaTB4TWxReE5EbzFOam8wTVZvaWZYMD0iLCJzaWduYXR1cmVzIjpbeyJrZXlpZCI6IiIsInNpZyI6Ik1FVUNJUURIZGk2UkI2YktESVlPZ3duZkwvaVU5UlQ2a2xyaGRUaEt1NHkzK29JZGNBSWdaVmRQeUczaGhsQTJNZnJxYTkvVUsrOFF4c2d4T2pYcGxGd2JxWW1nQnkwPSJ9XX0="

	hash := sha256.New()

	// Compute the checksum.
	_, err := io.Copy(hash, strings.NewReader(validAttestationData))
	if err != nil {
		t.Fatal(err)
	}

	// Test cases
	tests := []struct {
		authError                      error
		expectCreatedModuleAttestation *models.TerraformModuleAttestation
		name                           string
		expectErrCode                  errors.CodeType
		input                          CreateModuleAttestationInput
		limit                          int
		injectAttestationsPerModule    int32
		shouldDoTx                     bool
		exceedsLimit                   bool
	}{
		{
			name: "subject does not have deployer role",
			input: CreateModuleAttestationInput{
				ModuleID: moduleID,
			},
			authError:     errors.New("Unauthorized", errors.WithErrorCode(errors.EForbidden)),
			expectErrCode: errors.EForbidden,
		},
		{
			name: "should create module attestation",
			input: CreateModuleAttestationInput{
				ModuleID:        moduleID,
				Description:     "test",
				AttestationData: validAttestationData,
			},
			expectCreatedModuleAttestation: &models.TerraformModuleAttestation{
				CreatedBy:     mockCallerActor().WithSubject("mockSubject"),
				ModuleID:      moduleID,
				Description:   "test",
				SchemaType:    "https://in-toto.io/Statement/v0.1",
				PredicateType: "cosign.sigstore.dev/attestation/v1",
				DataSHASum:    hash.Sum(nil),
				Data:          validAttestationData,
				Digests:       []string{"7ae471ed18395339572f5265b835860e28a2f85016455214cb214bafe4422c7d"},
			},
			limit:                       5,
			injectAttestationsPerModule: 5,
			shouldDoTx:                  true,
		},
		{
			name: "invalid payload type",
			input: CreateModuleAttestationInput{
				ModuleID:        moduleID,
				AttestationData: "eyJwYXlsb2FkVHlwZSI6ImludmFsaWQiLCJwYXlsb2FkIjoiZXlKZmRIbHdaU0k2SW1oMGRIQnpPaTh2YVc0dGRHOTBieTVwYnk5VGRHRjBaVzFsYm5RdmRqQXVNU0lzSW5CeVpXUnBZMkYwWlZSNWNHVWlPaUpqYjNOcFoyNHVjMmxuYzNSdmNtVXVaR1YyTDJGMGRHVnpkR0YwYVc5dUwzWXhJaXdpYzNWaWFtVmpkQ0k2VzNzaWJtRnRaU0k2SW1Kc2IySWlMQ0prYVdkbGMzUWlPbnNpYzJoaE1qVTJJam9pTjJGbE5EY3haV1F4T0RNNU5UTXpPVFUzTW1ZMU1qWTFZamd6TlRnMk1HVXlPR0V5WmpnMU1ERTJORFUxTWpFMFkySXlNVFJpWVdabE5EUXlNbU0zWkNKOWZWMHNJbkJ5WldScFkyRjBaU0k2ZXlKRVlYUmhJam9pZTF3aWRtVnlhV1pwWldSY0lqcDBjblZsZlZ4dUlpd2lWR2x0WlhOMFlXMXdJam9pTWpBeU1pMHhNaTB4TWxReE5EbzFOam8wTVZvaWZYMD0iLCJzaWduYXR1cmVzIjpbeyJrZXlpZCI6IiIsInNpZyI6Ik1FVUNJUURIZGk2UkI2YktESVlPZ3duZkwvaVU5UlQ2a2xyaGRUaEt1NHkzK29JZGNBSWdaVmRQeUczaGhsQTJNZnJxYTkvVUsrOFF4c2d4T2pYcGxGd2JxWW1nQnkwPSJ9XX0",
			},
			expectErrCode: errors.EInvalid,
		},
		{
			name: "invalid dsse format",
			input: CreateModuleAttestationInput{
				ModuleID:        moduleID,
				AttestationData: "eyJwYXlsb2FkVHlwZSI6ImFwcGxpY2F0aW9uL3ZuZC5pbi10b3RvK2pzb24iLCJpbnZhbGlkRmllbGQiOiJleUpmZEhsd1pTSTZJbWgwZEhCek9pOHZhVzR0ZEc5MGJ5NXBieTlUZEdGMFpXMWxiblF2ZGpBdU1TSXNJbkJ5WldScFkyRjBaVlI1Y0dVaU9pSmpiM05wWjI0dWMybG5jM1J2Y21VdVpHVjJMMkYwZEdWemRHRjBhVzl1TDNZeElpd2ljM1ZpYW1WamRDSTZXM3NpYm1GdFpTSTZJbUpzYjJJaUxDSmthV2RsYzNRaU9uc2ljMmhoTWpVMklqb2lOMkZsTkRjeFpXUXhPRE01TlRNek9UVTNNbVkxTWpZMVlqZ3pOVGcyTUdVeU9HRXlaamcxTURFMk5EVTFNakUwWTJJeU1UUmlZV1psTkRReU1tTTNaQ0o5ZlYwc0luQnlaV1JwWTJGMFpTSTZleUpFWVhSaElqb2llMXdpZG1WeWFXWnBaV1JjSWpwMGNuVmxmVnh1SWl3aVZHbHRaWE4wWVcxd0lqb2lNakF5TWkweE1pMHhNbFF4TkRvMU5qbzBNVm9pZlgwPSIsInNpZ25hdHVyZXMiOlt7ImtleWlkIjoiIiwic2lnIjoiTUVVQ0lRREhkaTZSQjZiS0RJWU9nd25mTC9pVTlSVDZrbHJoZFRoS3U0eTMrb0lkY0FJZ1pWZFB5RzNoaGxBMk1mcnFhOS9VSys4UXhzZ3hPalhwbEZ3YnFZbWdCeTA9In1dfQ",
			},
			expectErrCode: errors.EInvalid,
		},
		{
			name: "exceeds limit",
			input: CreateModuleAttestationInput{
				ModuleID:        moduleID,
				Description:     "test",
				AttestationData: validAttestationData,
			},
			expectCreatedModuleAttestation: &models.TerraformModuleAttestation{
				CreatedBy:     mockCallerActor().WithSubject("mockSubject"),
				ModuleID:      moduleID,
				Description:   "test",
				SchemaType:    "https://in-toto.io/Statement/v0.1",
				PredicateType: "cosign.sigstore.dev/attestation/v1",
				DataSHASum:    hash.Sum(nil),
				Data:          validAttestationData,
				Digests:       []string{"7ae471ed18395339572f5265b835860e28a2f85016455214cb214bafe4422c7d"},
			},
			limit:                       5,
			injectAttestationsPerModule: 6,
			shouldDoTx:                  true,
			exceedsLimit:                true,
			expectErrCode:               errors.EInvalid,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockCaller := auth.MockCaller{}
			mockCaller.Test(t)

			mockCaller.On("RequirePermission", mock.Anything, models.UpdateTerraformModulePermission, mock.Anything).Return(test.authError)
			mockCaller.On("GetActor").Return(mockCallerActor().WithSubject("mockSubject"))

			mockModules := db.NewMockTerraformModules(t)
			mockModuleAttestations := db.NewMockTerraformModuleAttestations(t)
			mockTransactions := db.NewMockTransactions(t)
			mockResourceLimits := db.NewMockResourceLimits(t)

			mockModules.On("GetModuleByID", mock.Anything, moduleID).Return(&models.TerraformModule{
				Metadata: models.ResourceMetadata{
					ID:  moduleID,
					TRN: trn.TypeTerraformModule.Build("testgroup/testmodule/aws"),
				},
				GroupID: groupID,
			}, nil)

			if test.expectErrCode == "" || test.exceedsLimit {
				mockModuleAttestations.On("CreateModuleAttestation", mock.Anything, test.expectCreatedModuleAttestation).
					Return(func(ctx context.Context, input *models.TerraformModuleAttestation) (*models.TerraformModuleAttestation, error) {
						_ = ctx

						// Inject creation timestamp to avoid nil pointer access in main module.
						if input != nil {
							input.Metadata = models.ResourceMetadata{
								ID:                testAttestationID,
								CreationTimestamp: &currentTime,
							}
						}
						return input, nil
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
				mockModuleAttestations.On("GetModuleAttestations", mock.Anything, mock.Anything).Return(&db.GetModuleAttestationsInput{
					Filter: &db.TerraformModuleAttestationFilter{
						ModuleID: &test.input.ModuleID,
					},
					PaginationOptions: &pagination.Options{
						First: ptr.Int32(0),
					},
				}).Return(func(ctx context.Context, input *db.GetModuleAttestationsInput) *db.ModuleAttestationsResult {
					_ = ctx
					_ = input

					return &db.ModuleAttestationsResult{
						PageInfo: &pagination.PageInfo{
							TotalCount: pagination.StaticCount(test.injectAttestationsPerModule),
						},
					}
				}, nil)

				mockResourceLimits.On("GetResourceLimit", mock.Anything, mock.Anything).
					Return(&models.ResourceLimit{Value: test.limit}, nil)
			}

			dbClient := db.Client{
				TerraformModules:            mockModules,
				TerraformModuleAttestations: mockModuleAttestations,
				Transactions:                mockTransactions,
				ResourceLimits:              mockResourceLimits,
			}
			rec := audittest.Stub(t, &dbClient)

			testLogger, _ := logger.NewForTest()

			service := NewService(testLogger, &dbClient, limits.NewLimitChecker(&dbClient), nil, nil, testMaxUploadSize)

			moduleAttestation, err := service.CreateModuleAttestation(auth.WithCaller(ctx, &mockCaller), &test.input)
			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err))
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			assert.Equal(t, test.expectCreatedModuleAttestation.DataSHASum, moduleAttestation.DataSHASum)

			require.Equal(t, []audit.Action{audit.ActionTerraformModuleAttestationCreate}, rec.Actions())
			event := rec.Event(audit.ActionTerraformModuleAttestationCreate)
			assert.Equal(t, []string{testAttestationID, moduleID}, testTargetIDs(event))
			assert.JSONEq(t, `{"predicate_type":"cosign.sigstore.dev/attestation/v1",`+
				`"digests":["7ae471ed18395339572f5265b835860e28a2f85016455214cb214bafe4422c7d"]}`, string(event.Details))
		})
	}
}

func TestGetModuleAttestationByID(t *testing.T) {
	moduleAttestationID := "module-attestation-1"
	moduleID := "module-1"
	groupID := "group-1"
	// Test cases
	tests := []struct {
		expectModuleAttestation *models.TerraformModuleAttestation
		expectModule            *models.TerraformModule
		name                    string
		authError               error
		expectErrCode           errors.CodeType
	}{
		{
			name: "get attestation for private module",
			expectModule: &models.TerraformModule{
				Metadata: models.ResourceMetadata{ID: moduleID},
				GroupID:  groupID,
				Name:     "test-module",
				Private:  true,
			},
			expectModuleAttestation: &models.TerraformModuleAttestation{
				Metadata: models.ResourceMetadata{ID: moduleAttestationID},
				ModuleID: moduleID,
			},
		},
		{
			name: "get attestation for public module",
			expectModule: &models.TerraformModule{
				Metadata: models.ResourceMetadata{ID: moduleID},
				GroupID:  groupID,
				Name:     "test-module",
				Private:  false,
			},
			expectModuleAttestation: &models.TerraformModuleAttestation{
				Metadata: models.ResourceMetadata{ID: moduleAttestationID},
				ModuleID: moduleID,
			},
		},
		{
			name: "subject does not have access to private module version",
			expectModule: &models.TerraformModule{
				Metadata: models.ResourceMetadata{ID: moduleID},
				GroupID:  groupID,
				Name:     "test-module",
				Private:  true,
			},
			expectModuleAttestation: &models.TerraformModuleAttestation{
				Metadata: models.ResourceMetadata{ID: moduleAttestationID},
				ModuleID: moduleID,
			},
			authError:     errors.New("Unauthorized", errors.WithErrorCode(errors.EForbidden)),
			expectErrCode: errors.EForbidden,
		},
		{
			name:          "module attestation not found",
			expectErrCode: errors.ENotFound,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockCaller := auth.NewMockCaller(t)

			if test.expectModule != nil && test.expectModule.Private {
				mockCaller.On("RequireAccessToInheritableResource", mock.Anything, types.TerraformModuleModelType, mock.Anything).Return(test.authError)
			}

			mockModules := db.NewMockTerraformModules(t)
			mockModuleAttestations := db.NewMockTerraformModuleAttestations(t)

			if test.expectModule != nil {
				mockModules.On("GetModuleByID", mock.Anything, moduleID).Return(test.expectModule, nil)
			}

			mockModuleAttestations.On("GetModuleAttestationByID", mock.Anything, moduleAttestationID).Return(test.expectModuleAttestation, nil)

			dbClient := db.Client{
				TerraformModules:            mockModules,
				TerraformModuleAttestations: mockModuleAttestations,
			}

			testLogger, _ := logger.NewForTest()

			service := NewService(testLogger, &dbClient, nil, nil, nil, testMaxUploadSize)

			moduleAttestation, err := service.GetModuleAttestationByID(auth.WithCaller(ctx, mockCaller), moduleAttestationID)

			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err))
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			assert.Equal(t, test.expectModuleAttestation, moduleAttestation)
		})
	}
}

func TestGetModuleAttestationByTRN(t *testing.T) {
	sampleAttestation := &models.TerraformModuleAttestation{
		Metadata: models.ResourceMetadata{
			ID:  "attestation-1",
			TRN: trn.TypeTerraformModuleAttestation.Build("group-1/module-1/attestation-1"),
		},
		ModuleID: "module-1",
	}

	groupID := "group-1"

	type testCase struct {
		name          string
		attestation   *models.TerraformModuleAttestation
		isPrivate     bool
		authError     error
		expectErrCode errors.CodeType
	}

	testCases := []testCase{
		{
			name:        "get attestation for private module by TRN",
			isPrivate:   true,
			attestation: sampleAttestation,
		},
		{
			name:        "get attestation for public module by TRN",
			attestation: sampleAttestation,
		},
		{
			name:          "subject does not have access to private module attestation",
			isPrivate:     true,
			attestation:   sampleAttestation,
			authError:     errors.New("Forbidden", errors.WithErrorCode(errors.EForbidden)),
			expectErrCode: errors.EForbidden,
		},
		{
			name:          "module attestation not found",
			expectErrCode: errors.ENotFound,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx := t.Context()

			mockCaller := auth.NewMockCaller(t)
			mockModules := db.NewMockTerraformModules(t)
			mockModuleAttestations := db.NewMockTerraformModuleAttestations(t)

			mockModuleAttestations.On("GetModuleAttestationByTRN", mock.Anything, sampleAttestation.Metadata.TRN).Return(test.attestation, nil)

			if test.attestation != nil {
				mockModules.On("GetModuleByID", mock.Anything, sampleAttestation.ModuleID).Return(&models.TerraformModule{
					Metadata: models.ResourceMetadata{ID: sampleAttestation.ModuleID},
					GroupID:  groupID,
					Private:  test.isPrivate,
				}, nil)
			}

			if test.isPrivate {
				mockCaller.On("RequireAccessToInheritableResource", mock.Anything, types.TerraformModuleModelType, mock.Anything).Return(test.authError)
			}

			dbClient := &db.Client{
				TerraformModules:            mockModules,
				TerraformModuleAttestations: mockModuleAttestations,
			}

			service := &service{
				dbClient: dbClient,
			}

			moduleAttestation, err := service.GetModuleAttestationByTRN(auth.WithCaller(ctx, mockCaller), sampleAttestation.Metadata.TRN)

			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err))
				return
			}

			require.NoError(t, err)
			assert.Equal(t, test.attestation, moduleAttestation)
		})
	}
}

func TestGetModuleAttestations(t *testing.T) {
	moduleAttestationID := "module-attestation-1"
	moduleID := "module-1"
	groupID := "group-1"
	// Test cases
	tests := []struct {
		expectModuleAttestation *models.TerraformModuleAttestation
		expectModule            *models.TerraformModule
		name                    string
		authError               error
		expectErrCode           errors.CodeType
	}{
		{
			name: "get attestations for private module",
			expectModule: &models.TerraformModule{
				Metadata: models.ResourceMetadata{ID: moduleID},
				GroupID:  groupID,
				Name:     "test-module",
				Private:  true,
			},
			expectModuleAttestation: &models.TerraformModuleAttestation{
				Metadata: models.ResourceMetadata{ID: moduleAttestationID},
				ModuleID: moduleID,
			},
		},
		{
			name: "get attestations for public module",
			expectModule: &models.TerraformModule{
				Metadata: models.ResourceMetadata{ID: moduleID},
				GroupID:  groupID,
				Name:     "test-module",
				Private:  false,
			},
			expectModuleAttestation: &models.TerraformModuleAttestation{
				Metadata: models.ResourceMetadata{ID: moduleAttestationID},
				ModuleID: moduleID,
			},
		},
		{
			name: "subject does not have access to private module",
			expectModule: &models.TerraformModule{
				Metadata: models.ResourceMetadata{ID: moduleID},
				GroupID:  groupID,
				Name:     "test-module",
				Private:  true,
			},
			expectModuleAttestation: &models.TerraformModuleAttestation{
				Metadata: models.ResourceMetadata{ID: moduleAttestationID},
				ModuleID: moduleID,
			},
			authError:     errors.New("Unauthorized", errors.WithErrorCode(errors.EForbidden)),
			expectErrCode: errors.EForbidden,
		},
		{
			name: "module doesn't have any attestations",
			expectModule: &models.TerraformModule{
				Metadata: models.ResourceMetadata{ID: moduleID},
				GroupID:  groupID,
				Name:     "test-module",
				Private:  true,
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockCaller := auth.NewMockCaller(t)

			if test.expectModule != nil && test.expectModule.Private {
				mockCaller.On("RequireAccessToInheritableResource", mock.Anything, types.TerraformModuleModelType, mock.Anything).Return(test.authError)
			}

			mockModules := db.NewMockTerraformModules(t)
			mockModuleAttestations := db.NewMockTerraformModuleAttestations(t)

			if test.expectModule != nil {
				mockModules.On("GetModuleByID", mock.Anything, moduleID).Return(test.expectModule, nil)
			}

			getModuleAttestationsResponse := db.ModuleAttestationsResult{
				ModuleAttestations: []models.TerraformModuleAttestation{},
			}

			if test.expectModuleAttestation != nil {
				getModuleAttestationsResponse.ModuleAttestations = append(getModuleAttestationsResponse.ModuleAttestations, *test.expectModuleAttestation)
			}

			if test.authError == nil {
				mockModuleAttestations.On("GetModuleAttestations", mock.Anything, &db.GetModuleAttestationsInput{
					Filter: &db.TerraformModuleAttestationFilter{
						ModuleID: &moduleID,
					},
				}).Return(&getModuleAttestationsResponse, nil)
			}

			dbClient := db.Client{
				TerraformModules:            mockModules,
				TerraformModuleAttestations: mockModuleAttestations,
			}

			testLogger, _ := logger.NewForTest()

			service := NewService(testLogger, &dbClient, nil, nil, nil, testMaxUploadSize)

			response, err := service.GetModuleAttestations(auth.WithCaller(ctx, mockCaller), &GetModuleAttestationsInput{
				ModuleID: moduleID,
			})

			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err))
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if test.expectModuleAttestation != nil {
				assert.Equal(t, 1, len(response.ModuleAttestations))
				assert.Equal(t, test.expectModuleAttestation, &response.ModuleAttestations[0])
			} else {
				assert.Equal(t, 0, len(response.ModuleAttestations))
			}
		})
	}
}

func TestUpdateModuleAttestation(t *testing.T) {
	moduleID := testModuleID
	groupID := "group123"

	// Test cases
	tests := []struct {
		authError                 error
		name                      string
		expectErrCode             errors.CodeType
		moduleAttestationToUpdate models.TerraformModuleAttestation
	}{
		{
			name: "subject does not have deployer role",
			moduleAttestationToUpdate: models.TerraformModuleAttestation{
				Metadata: models.ResourceMetadata{ID: testAttestationID},
				ModuleID: moduleID,
			},
			authError:     errors.New("Forbidden", errors.WithErrorCode(errors.EForbidden)),
			expectErrCode: errors.EForbidden,
		},
		{
			name: "attestation should be updated",
			moduleAttestationToUpdate: models.TerraformModuleAttestation{
				Metadata:    models.ResourceMetadata{ID: testAttestationID},
				ModuleID:    moduleID,
				Description: "updated description",
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockCaller := auth.MockCaller{}
			mockCaller.Test(t)

			mockCaller.On("RequirePermission", mock.Anything, models.UpdateTerraformModulePermission, mock.Anything).Return(test.authError)
			mockCaller.On("GetSubject").Return("mockSubject")

			mockModules := db.MockTerraformModules{}
			mockModules.Test(t)

			mockModuleAttestations := db.MockTerraformModuleAttestations{}
			mockModuleAttestations.Test(t)

			mockModules.On("GetModuleByID", mock.Anything, moduleID).Return(&models.TerraformModule{
				Metadata: models.ResourceMetadata{
					ID:  moduleID,
					TRN: trn.TypeTerraformModule.Build("group123/module123/aws"),
				},
				GroupID: groupID,
			}, nil)

			mockTransactions := db.NewMockTransactions(t)

			if test.expectErrCode == "" {
				previous := test.moduleAttestationToUpdate
				previous.Description = "old description"
				mockTransactions.On("BeginTx", mock.Anything).Return(auth.WithCaller(ctx, &auth.SystemCaller{}), nil)
				mockTransactions.On("RollbackTx", mock.Anything).Return(nil)
				mockTransactions.On("CommitTx", mock.Anything).Return(nil)
				mockModuleAttestations.On("GetModuleAttestationByID", mock.Anything, testAttestationID).Return(&previous, nil)
				mockModuleAttestations.On("UpdateModuleAttestation", mock.Anything, &test.moduleAttestationToUpdate).Return(&test.moduleAttestationToUpdate, nil)
			}

			dbClient := db.Client{
				TerraformModules:            &mockModules,
				TerraformModuleAttestations: &mockModuleAttestations,
				Transactions:                mockTransactions,
			}
			rec := audittest.Stub(t, &dbClient)

			testLogger, _ := logger.NewForTest()

			service := NewService(testLogger, &dbClient, nil, nil, nil, testMaxUploadSize)

			updatedAttestation, err := service.UpdateModuleAttestation(auth.WithCaller(ctx, &mockCaller), &test.moduleAttestationToUpdate)
			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err))
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			assert.Equal(t, test.moduleAttestationToUpdate.Description, updatedAttestation.Description)

			require.Equal(t, []audit.Action{audit.ActionTerraformModuleAttestationUpdate}, rec.Actions())
			event := rec.Event(audit.ActionTerraformModuleAttestationUpdate)
			assert.Equal(t, []string{testAttestationID, testModuleID}, testTargetIDs(event))
			assert.JSONEq(t, `{"changed_fields":["description"]}`, string(event.Details))
		})
	}
}

func TestDeleteModuleAttestation(t *testing.T) {
	moduleID := testModuleID
	groupID := "group123"

	// Test cases
	tests := []struct {
		authError                 error
		name                      string
		expectErrCode             errors.CodeType
		moduleAttestationToDelete models.TerraformModuleAttestation
	}{
		{
			name: "subject does not have deployer role",
			moduleAttestationToDelete: models.TerraformModuleAttestation{
				Metadata: models.ResourceMetadata{ID: "1"},
				ModuleID: moduleID,
			},
			authError:     errors.New("Forbidden", errors.WithErrorCode(errors.EForbidden)),
			expectErrCode: errors.EForbidden,
		},
		{
			name: "attestation should be deleted",
			moduleAttestationToDelete: models.TerraformModuleAttestation{
				Metadata:      models.ResourceMetadata{ID: testAttestationID},
				ModuleID:      moduleID,
				PredicateType: "cosign.sigstore.dev/attestation/v1",
				Digests:       []string{"7AE471ED18395339572F5265B835860E28A2F85016455214CB214BAFE4422C7D", "not-a-digest"},
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockCaller := auth.MockCaller{}
			mockCaller.Test(t)

			mockCaller.On("RequirePermission", mock.Anything, models.UpdateTerraformModulePermission, mock.Anything).Return(test.authError)
			mockCaller.On("GetSubject").Return("mockSubject")

			mockModules := db.MockTerraformModules{}
			mockModules.Test(t)

			mockModuleAttestations := db.MockTerraformModuleAttestations{}
			mockModuleAttestations.Test(t)

			mockModules.On("GetModuleByID", mock.Anything, moduleID).Return(&models.TerraformModule{
				Metadata: models.ResourceMetadata{
					ID:  moduleID,
					TRN: trn.TypeTerraformModule.Build("group123/module123/aws"),
				},
				GroupID: groupID,
			}, nil)

			mockTransactions := db.NewMockTransactions(t)

			if test.expectErrCode == "" {
				mockTransactions.On("BeginTx", mock.Anything).Return(auth.WithCaller(ctx, &auth.SystemCaller{}), nil)
				mockTransactions.On("RollbackTx", mock.Anything).Return(nil)
				mockTransactions.On("CommitTx", mock.Anything).Return(nil)
				mockModuleAttestations.On("DeleteModuleAttestation", mock.Anything, &test.moduleAttestationToDelete).Return(nil)
			}

			dbClient := db.Client{
				TerraformModules:            &mockModules,
				TerraformModuleAttestations: &mockModuleAttestations,
				Transactions:                mockTransactions,
			}
			rec := audittest.Stub(t, &dbClient)

			testLogger, _ := logger.NewForTest()

			service := NewService(testLogger, &dbClient, nil, nil, nil, testMaxUploadSize)

			err := service.DeleteModuleAttestation(auth.WithCaller(ctx, &mockCaller), &test.moduleAttestationToDelete)
			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err))
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			// Digests are lower-cased, and ones that aren't SHA-256 hex dropped, to fit the details schema.
			require.Equal(t, []audit.Action{audit.ActionTerraformModuleAttestationDelete}, rec.Actions())
			event := rec.Event(audit.ActionTerraformModuleAttestationDelete)
			assert.Equal(t, []string{testAttestationID, testModuleID}, testTargetIDs(event))
			assert.JSONEq(t, `{"predicate_type":"cosign.sigstore.dev/attestation/v1",`+
				`"digests":["7ae471ed18395339572f5265b835860e28a2f85016455214cb214bafe4422c7d"]}`, string(event.Details))
		})
	}
}

// buildModulePackage builds a gzipped tar from headers. A header whose size is larger than its
// content is written without the content: the scan only reads headers, so the archive doesn't have
// to be complete for the limit to trip.
func buildModulePackage(t *testing.T, headers []*tar.Header, contents map[string]string) []byte {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, h := range headers {
		require.NoError(t, tw.WriteHeader(h))
		if c, ok := contents[h.Name]; ok {
			_, err := tw.Write([]byte(c))
			require.NoError(t, err)
		}
	}
	// Close errors when an entry's content was left out on purpose; the bytes are already written.
	_ = tw.Close()
	require.NoError(t, gz.Close())
	return buf.Bytes()
}

// testMaxUploadSize is the module upload size limit the tests build the service with (the default).
const testMaxUploadSize = 128 * 1024 * 1024

// IDs that end up as audit event targets, which must be UUIDs.
const (
	testModuleID        = "0193a1b2-0000-7000-8000-000000000201"
	testModuleVersionID = "0193a1b2-0000-7000-8000-000000000202"
	testAttestationID   = "0193a1b2-0000-7000-8000-000000000203"
	testUserID          = "0193a1b2-0000-7000-8000-000000000204"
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

func TestNewServiceExtractedSizeLimit(t *testing.T) {
	// The extracted cap scales with the upload limit: 256 MiB at the default 128 MiB.
	svc := newService(nil, nil, nil, nil, nil, nil, testMaxUploadSize).(*service)
	assert.Equal(t, int64(256*1024*1024), svc.maxExtractedSize)

	// A zero upload limit must not remove the cap.
	svc = newService(nil, nil, nil, nil, nil, nil, 0).(*service)
	assert.Positive(t, svc.maxExtractedSize)
}

func TestCheckModulePackageLimits(t *testing.T) {
	maxExtractedSize := int64(1024)

	t.Run("a package that unpacks to exactly the size limit passes", func(t *testing.T) {
		// Contents are written so the scan can skip past the first entry to the second header.
		half := strings.Repeat("x", int(maxExtractedSize/2))
		pkg := bytes.NewReader(buildModulePackage(t, []*tar.Header{
			{Name: "a", Mode: 0o600, Size: maxExtractedSize / 2, Typeflag: tar.TypeReg},
			{Name: "b", Mode: 0o600, Size: maxExtractedSize / 2, Typeflag: tar.TypeReg},
		}, map[string]string{"a": half, "b": half}))

		assert.NoError(t, checkModulePackageLimits(pkg, maxExtractedSize))
	})

	t.Run("a normal package passes and is rewound for unpacking", func(t *testing.T) {
		pkg := bytes.NewReader(buildModulePackage(t, []*tar.Header{
			{Name: "main.tf", Mode: 0o600, Size: 5, Typeflag: tar.TypeReg},
			{Name: "modules/", Mode: 0o700, Typeflag: tar.TypeDir},
		}, map[string]string{"main.tf": "hello"}))

		require.NoError(t, checkModulePackageLimits(pkg, maxExtractedSize))
		pos, err := pkg.Seek(0, io.SeekCurrent)
		require.NoError(t, err)
		assert.Equal(t, int64(0), pos)
	})

	t.Run("a package that unpacks past the size limit is rejected", func(t *testing.T) {
		pkg := bytes.NewReader(buildModulePackage(t, []*tar.Header{
			{Name: "bomb", Mode: 0o600, Size: maxExtractedSize + 1, Typeflag: tar.TypeReg},
		}, nil))

		err := checkModulePackageLimits(pkg, maxExtractedSize)
		require.Error(t, err)
		assert.Equal(t, errors.ETooLarge, errors.ErrorCode(err))
	})

	t.Run("a package with too many files is rejected", func(t *testing.T) {
		headers := make([]*tar.Header, maxModuleFiles+1)
		for i := range headers {
			headers[i] = &tar.Header{Name: fmt.Sprintf("d%d/", i), Mode: 0o700, Typeflag: tar.TypeDir}
		}
		pkg := bytes.NewReader(buildModulePackage(t, headers, nil))

		err := checkModulePackageLimits(pkg, maxExtractedSize)
		require.Error(t, err)
		assert.Equal(t, errors.ETooLarge, errors.ErrorCode(err))
	})

	t.Run("a package that isn't gzipped is rejected", func(t *testing.T) {
		err := checkModulePackageLimits(bytes.NewReader([]byte("not a package")), maxExtractedSize)
		require.Error(t, err)
		assert.Equal(t, errors.EInvalid, errors.ErrorCode(err))
	})
}

// mockCallerActor returns a valid user actor for mock caller GetActor stubs.
func mockCallerActor() models.Actor {
	return models.NewUserActor("9c8b7a6d-5e4f-3a2b-1c0d-9e8f7a6b5c4d")
}

// fuzzTar builds an uncompressed tar stream from the given headers, each regular file filled with
// Size zero bytes.
func fuzzTar(f *testing.F, headers ...*tar.Header) []byte {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, h := range headers {
		require.NoError(f, tw.WriteHeader(h))
		if h.Typeflag == tar.TypeReg {
			_, err := tw.Write(make([]byte, h.Size))
			require.NoError(f, err)
		}
	}
	require.NoError(f, tw.Close())
	return buf.Bytes()
}

func fuzzGzip(t testing.TB, data []byte) []byte {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	_, err := gz.Write(data)
	require.NoError(t, err)
	require.NoError(t, gz.Close())
	return buf.Bytes()
}

// negativeSizeDirTar returns a tar stream holding a directory entry whose header size field is
// base-256 encoded as negative, followed by a regular file of fileSize bytes. archive/tar accepts a
// negative size on header-only entries such as directories.
func negativeSizeDirTar(f *testing.F, fileSize int64) []byte {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	require.NoError(f, tw.WriteHeader(&tar.Header{Name: "d/", Typeflag: tar.TypeDir, Mode: 0o755}))
	require.NoError(f, tw.Flush())
	dirHeaderEnd := buf.Len()
	require.NoError(f, tw.WriteHeader(&tar.Header{Name: "d/f", Typeflag: tar.TypeReg, Mode: 0o644, Size: fileSize}))
	_, err := tw.Write(make([]byte, fileSize))
	require.NoError(f, err)
	require.NoError(f, tw.Close())

	b := buf.Bytes()
	hdr := b[dirHeaderEnd-512 : dirHeaderEnd]
	// Size field (offset 124, 12 bytes) as base-256 two's complement -2^40.
	for i := 124; i < 136; i++ {
		hdr[i] = 0xff
	}
	hdr[130] = 0x00
	for i := 131; i < 136; i++ {
		hdr[i] = 0x00
	}
	// Recompute the header checksum (offset 148, 8 bytes, computed with the field as spaces).
	for i := 148; i < 156; i++ {
		hdr[i] = ' '
	}
	var sum int64
	for _, c := range hdr {
		sum += int64(c)
	}
	copy(hdr[148:156], fmt.Sprintf("%06o\x00 ", sum))
	return b
}

func FuzzCheckModulePackageLimits(f *testing.F) {
	small := fuzzTar(f,
		&tar.Header{Name: "main.tf", Typeflag: tar.TypeReg, Mode: 0o644, Size: 10},
		&tar.Header{Name: "modules/", Typeflag: tar.TypeDir, Mode: 0o755},
		&tar.Header{Name: "modules/a.tf", Typeflag: tar.TypeReg, Mode: 0o644, Size: 20},
	)
	f.Add(small, true, int64(1024))
	f.Add(small, true, int64(29))
	f.Add(small, true, int64(30))
	f.Add(fuzzGzip(f, small), false, int64(1024))
	f.Add(fuzzTar(f), true, int64(0))
	f.Add([]byte{}, true, int64(1024))
	f.Add([]byte{}, false, int64(1024))
	f.Add([]byte("not a gzip stream"), false, int64(1024))
	f.Add([]byte("not a tar stream"), true, int64(1024))
	// A negative directory size must not offset a regular file's size against the limit.
	f.Add(negativeSizeDirTar(f, 100), true, int64(10))

	f.Fuzz(func(t *testing.T, data []byte, wrap bool, maxExtractedSize int64) {
		if wrap {
			data = fuzzGzip(t, data)
		}

		pkg := bytes.NewReader(data)
		err := checkModulePackageLimits(pkg, maxExtractedSize)
		if err != nil {
			code := errors.ErrorCode(err)
			assert.True(t, code == errors.EInvalid || code == errors.ETooLarge, "unexpected error code %s: %v", code, err)
			return
		}

		// An accepted package is rewound so the caller can unpack it from the start.
		pos, err := pkg.Seek(0, io.SeekCurrent)
		require.NoError(t, err)
		assert.Equal(t, int64(0), pos)

		// Re-read the archive independently: every entry's size is non-negative and the totals are
		// within the limits.
		gz, err := gzip.NewReader(pkg)
		require.NoError(t, err)
		var total int64
		entries := 0
		for tr := tar.NewReader(gz); ; {
			header, err := tr.Next()
			if err == io.EOF {
				break
			}
			require.NoError(t, err)
			entries++
			assert.GreaterOrEqual(t, header.Size, int64(0), "entry %q has negative size", header.Name)
			total += header.Size
		}
		assert.LessOrEqual(t, entries, maxModuleFiles)
		// An archive with no entries unpacks to nothing, so it is accepted whatever the limit.
		if entries > 0 {
			assert.LessOrEqual(t, total, maxExtractedSize)
		}
	})
}

func FuzzModuleObjectKeys(f *testing.F) {
	f.Add("root")
	f.Add("modules/network")
	f.Add("examples/basic")
	f.Add("")
	f.Add("/abs/path")
	f.Add("../other")
	f.Add(".")
	f.Add("modules/../root")

	module := &models.TerraformModule{Metadata: models.ResourceMetadata{ID: "8b1d3c4e-1f2a-4b3c-9d8e-7f6a5b4c3d2e"}}
	moduleVersion := &models.TerraformModuleVersion{Metadata: models.ResourceMetadata{ID: "2e3d4c5b-6a7f-4e8d-9c3b-4a2f1e3d2c1b"}}
	versionPrefix := fmt.Sprintf("registry/modules/%s/%s/", module.Metadata.ID, moduleVersion.Metadata.ID)
	packageKey := modulePackageObjectKey(moduleVersion, module)
	require.Equal(f, versionPrefix+"package.tar.gz", packageKey)

	f.Fuzz(func(t *testing.T, metadataPath string) {
		metadataKey := moduleConfigurationDetailsObjectKey(metadataPath, moduleVersion, module)

		assert.Equal(t, versionPrefix+"metadata/"+metadataPath, metadataKey)
		// No metadata path can name the module package object.
		assert.NotEqual(t, packageKey, metadataKey)

		// GetModuleConfigurationDetails only builds a key for a path that passes validation, and every
		// such key stays under this module version's metadata prefix: the filesystem object store's
		// cleaning leaves it unchanged.
		if isValidModuleMetadataPath(metadataPath) {
			assert.Equal(t, "/"+metadataKey, path.Clean("/"+metadataKey), metadataKey)
			assert.True(t, strings.HasPrefix(metadataKey, versionPrefix+"metadata/"), metadataKey)
			assert.NotContains(t, metadataKey, `\`)
		}
	})
}
