package federatedregistry

import (
	"context"
	"testing"
	"time"

	"github.com/aws/smithy-go/ptr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit/audittest"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/sign"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/limits"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/maintenance"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models/types"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/namespace/utils"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/pagination"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

type mockDBClient struct {
	*db.Client
	MockTransactions        *db.MockTransactions
	MockResourceLimits      *db.MockResourceLimits
	MockGroups              *db.MockGroups
	MockFederatedRegistries *db.MockFederatedRegistries
	MockWorkspaces          *db.MockWorkspaces
	MockUsers               *db.MockUsers
}

func buildDBClientWithMocks(t *testing.T) *mockDBClient {
	mockTransactions := db.MockTransactions{}
	mockTransactions.Test(t)
	// The mocks are enabled by the above function.

	mockResourceLimits := db.MockResourceLimits{}
	mockResourceLimits.Test(t)

	mockGroups := db.MockGroups{}
	mockGroups.Test(t)

	mockFederatedRegistries := db.MockFederatedRegistries{}
	mockFederatedRegistries.Test(t)

	mockWorkspaces := db.MockWorkspaces{}
	mockWorkspaces.Test(t)

	mockUsers := db.MockUsers{}
	mockUsers.Test(t)

	return &mockDBClient{
		Client: &db.Client{
			Transactions:        &mockTransactions,
			ResourceLimits:      &mockResourceLimits,
			Groups:              &mockGroups,
			FederatedRegistries: &mockFederatedRegistries,
			Workspaces:          &mockWorkspaces,
			Users:               &mockUsers,
		},
		MockTransactions:        &mockTransactions,
		MockResourceLimits:      &mockResourceLimits,
		MockGroups:              &mockGroups,
		MockFederatedRegistries: &mockFederatedRegistries,
		MockWorkspaces:          &mockWorkspaces,
		MockUsers:               &mockUsers,
	}
}

func TestGetFederatedRegistriesByIDs(t *testing.T) {
	groupID := "group-1"
	groupPath := "group/path"
	otherGroupPath := "other/group/path"
	registryID := "federated-registry-1"
	otherRegistryID := "registry-that-does-not-exist"
	hostname := "test.example.invalid"

	testRegistry := &models.FederatedRegistry{
		Metadata: models.ResourceMetadata{
			ID: registryID,
		},
		Hostname:  hostname,
		GroupID:   groupID,
		Audience:  "test-audience",
		CreatedBy: models.Actor{Subject: "test-user"},
	}

	type testCase struct {
		name                      string
		ids                       []string
		authError                 error
		injectGroupAccessError    error
		injectFederatedRegistries []*models.FederatedRegistry
		expectFederatedRegistries []*models.FederatedRegistry
		expectErrCode             errors.CodeType
	}

	tests := []testCase{
		{
			name:          "subject is not authorized",
			ids:           []string{},
			authError:     errors.New("Unauthorized", errors.WithErrorCode(errors.EForbidden)),
			expectErrCode: errors.EUnauthorized,
		},
		{
			name:                      "a registry the caller can't view is left out",
			ids:                       []string{registryID},
			injectFederatedRegistries: []*models.FederatedRegistry{testRegistry},
			injectGroupAccessError:    errors.New("no permission to access group", errors.WithErrorCode(errors.EForbidden)),
		},
		{
			name: "by registry IDs, neg",
			ids:  []string{otherRegistryID},
		},
		{
			name:                      "by registry IDs, pos",
			ids:                       []string{registryID},
			injectFederatedRegistries: []*models.FederatedRegistry{testRegistry},
			expectFederatedRegistries: []*models.FederatedRegistry{testRegistry},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockAuthorizer := auth.MockAuthorizer{}
			mockAuthorizer.Test(t)
			mockMaintenanceMonitor := maintenance.NewMockMonitor(t)
			mockCaller := auth.NewMockCaller(t)

			mockLimits := limits.NewMockLimitChecker(t)

			mockDBClient := buildDBClientWithMocks(t)

			mockDBClient.MockGroups.On("GetGroups", mock.Anything, &db.GetGroupsInput{
				Filter: &db.GroupFilter{
					GroupPaths: []string{groupPath},
				},
			}).
				Return(&db.GroupsResult{
					Groups: []models.Group{
						{
							Metadata: models.ResourceMetadata{
								ID: groupID,
							},
						},
					},
				}, nil).Maybe()

			mockDBClient.MockGroups.On("GetGroups", mock.Anything, &db.GetGroupsInput{
				Filter: &db.GroupFilter{
					GroupPaths: []string{otherGroupPath},
				},
			}).
				Return(&db.GroupsResult{
					Groups: []models.Group{},
				}, nil).Maybe()

			mockCaller.On("RequireAccessToInheritableResource", mock.Anything,
				types.FederatedRegistryModelType, mock.Anything).
				Return(test.injectGroupAccessError).Maybe()

			testLogger, _ := logger.NewForTest()
			service := &service{
				logger:       testLogger,
				dbClient:     mockDBClient.Client,
				limitChecker: mockLimits,
			}

			mockDBClient.MockFederatedRegistries.On("GetFederatedRegistries", mock.Anything,
				&db.GetFederatedRegistriesInput{
					Filter: &db.FederatedRegistryFilter{
						FederatedRegistryIDs: test.ids,
					},
				}).
				Return(&db.FederatedRegistriesResult{
					FederatedRegistries: test.injectFederatedRegistries,
				}, nil).Maybe()

			mockMaintenanceMonitor.On("InMaintenanceMode", mock.Anything).Return(false, nil).Maybe()

			testCtx := ctx
			if test.authError == nil {
				testCtx = auth.WithCaller(ctx, mockCaller)
			}
			actualRegistry, err := service.GetFederatedRegistriesByIDs(testCtx, test.ids)

			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err))
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			assert.Equal(t, test.expectFederatedRegistries, actualRegistry)
		})
	}
}

func TestGetFederatedRegistryByID(t *testing.T) {
	groupID := "group-1"
	registryID := "federated-registry-1"
	otherRegistryID := "registry-that-does-not-exist"
	hostname := "test.example.invalid"

	testRegistry := &models.FederatedRegistry{
		Metadata: models.ResourceMetadata{
			ID: registryID,
		},
		Hostname:  hostname,
		GroupID:   groupID,
		Audience:  "test-audience",
		CreatedBy: models.Actor{Subject: "test-user"},
	}

	type testCase struct {
		name                          string
		requestID                     string
		authError                     error
		injectGroupAccessError        error
		injectRegistryPermissionError error
		expectFederatedRegistry       *models.FederatedRegistry
		expectErrCode                 errors.CodeType
	}

	tests := []testCase{
		{
			name:          "subject is not authorized",
			requestID:     registryID,
			authError:     errors.New("Unauthorized", errors.WithErrorCode(errors.EForbidden)),
			expectErrCode: errors.EUnauthorized,
		},
		{
			name:                   "caller lacks permission to access the group",
			requestID:              registryID,
			injectGroupAccessError: errors.New("no permission to access the group", errors.WithErrorCode(errors.EForbidden)),
			expectErrCode:          errors.EForbidden,
		},
		{
			name:          "ID not found",
			requestID:     otherRegistryID,
			expectErrCode: errors.ENotFound,
		},
		{
			name:                    "success",
			requestID:               registryID,
			expectFederatedRegistry: testRegistry,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockCaller := auth.NewMockCaller(t)
			mockLimits := limits.NewMockLimitChecker(t)

			mockDBClient := buildDBClientWithMocks(t)

			mockCaller.On("RequireAccessToInheritableResource", mock.Anything,
				types.FederatedRegistryModelType, mock.Anything).
				Return(test.injectGroupAccessError).Maybe()

			mockCaller.On("RequirePermission", mock.Anything,
				models.ViewFederatedRegistryPermission, mock.Anything).
				Return(test.injectRegistryPermissionError).Maybe()

			testLogger, _ := logger.NewForTest()
			service := &service{
				logger:       testLogger,
				dbClient:     mockDBClient.Client,
				limitChecker: mockLimits,
			}

			mockDBClient.MockFederatedRegistries.On("GetFederatedRegistryByID", mock.Anything, registryID).
				Return(testRegistry, nil).Maybe()
			mockDBClient.MockFederatedRegistries.On("GetFederatedRegistryByID", mock.Anything, otherRegistryID).
				Return(nil, errors.New("registry not found by ID", errors.WithErrorCode(errors.ENotFound))).Maybe()

			testCtx := ctx
			if test.authError == nil {
				testCtx = auth.WithCaller(ctx, mockCaller)
			}

			actualRegistry, err := service.GetFederatedRegistryByID(testCtx, test.requestID)

			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err))
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			assert.Equal(t, test.expectFederatedRegistry, actualRegistry)
		})
	}
}

func TestGetFederatedRegistries(t *testing.T) {
	groupID := "group-1"
	groupPath := "group/path"
	otherGroupPath := "other/group/path"
	registryID := "federated-registry-1"
	hostname := "test.example.invalid"
	otherHostname := "other.test.example.invalid"
	sortAsc := db.FederatedRegistrySortableFieldUpdatedAtAsc
	sortDesc := db.FederatedRegistrySortableFieldUpdatedAtDesc

	testRegistry := &models.FederatedRegistry{
		Metadata: models.ResourceMetadata{
			ID: registryID,
		},
		Hostname:  hostname,
		GroupID:   groupID,
		Audience:  "test-audience",
		CreatedBy: models.Actor{Subject: "test-user"},
	}

	type testCase struct {
		name                          string
		input                         *GetFederatedRegistriesInput
		userCaller                    bool
		isAdmin                       bool
		authError                     error
		injectGroupAccessError        error
		injectRegistryPermissionError error
		expectFederatedRegistries     []*models.FederatedRegistry
		expectErrCode                 errors.CodeType
	}

	tests := []testCase{
		{
			name:          "subject is not authorized",
			input:         &GetFederatedRegistriesInput{},
			userCaller:    true,
			authError:     errors.New("Unauthorized", errors.WithErrorCode(errors.EForbidden)),
			expectErrCode: errors.EUnauthorized,
		},
		{
			name:                   "caller lacks permission to access the group",
			input:                  &GetFederatedRegistriesInput{},
			userCaller:             true,
			injectGroupAccessError: errors.New("no permission to access group", errors.WithErrorCode(errors.EForbidden)),
			expectErrCode:          errors.EForbidden,
		},
		{
			name:                          "caller lacks permission to view the registry",
			input:                         &GetFederatedRegistriesInput{},
			userCaller:                    true,
			injectRegistryPermissionError: errors.New("no permission to view registry", errors.WithErrorCode(errors.EForbidden)),
			expectErrCode:                 errors.EForbidden,
		},
		{
			name:          "no filtering, non-admin, neg",
			input:         &GetFederatedRegistriesInput{},
			userCaller:    true,
			expectErrCode: errors.EForbidden,
		},
		{
			name:                      "no filtering, admin, pos",
			input:                     &GetFederatedRegistriesInput{},
			userCaller:                true,
			isAdmin:                   true,
			expectFederatedRegistries: []*models.FederatedRegistry{testRegistry},
		},
		{
			name: "by registry endpoint, neg",
			input: &GetFederatedRegistriesInput{
				Hostname: &otherHostname,
			},
			userCaller: true,
			isAdmin:    true,
		},
		{
			name: "by registry endpoint, pos",
			input: &GetFederatedRegistriesInput{
				Hostname: &hostname,
			},
			userCaller:                true,
			isAdmin:                   true,
			expectFederatedRegistries: []*models.FederatedRegistry{testRegistry},
		},
		{
			name: "by group ID, neg",
			input: &GetFederatedRegistriesInput{
				GroupPath: &otherGroupPath,
			},
		},
		{
			name: "by group ID, pos",
			input: &GetFederatedRegistriesInput{
				GroupPath: &groupPath,
			},
			expectFederatedRegistries: []*models.FederatedRegistry{testRegistry},
		},
		{
			name: "sort by asc",
			input: &GetFederatedRegistriesInput{
				Sort: &sortAsc,
			},
			userCaller:                true,
			isAdmin:                   true,
			expectFederatedRegistries: []*models.FederatedRegistry{testRegistry},
		},
		{
			name: "sort by desc",
			input: &GetFederatedRegistriesInput{
				Sort: &sortDesc,
			},
			userCaller:                true,
			isAdmin:                   true,
			expectFederatedRegistries: []*models.FederatedRegistry{testRegistry},
		},
		{
			name: "paginate",
			input: &GetFederatedRegistriesInput{
				PaginationOptions: &pagination.Options{
					First: ptr.Int32(5),
				},
			},
			userCaller:                true,
			isAdmin:                   true,
			expectFederatedRegistries: []*models.FederatedRegistry{testRegistry},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockAuthorizer := auth.MockAuthorizer{}
			mockAuthorizer.Test(t)
			mockMaintenanceMonitor := maintenance.NewMockMonitor(t)
			mockCaller := auth.NewMockCaller(t)

			mockLimits := limits.NewMockLimitChecker(t)

			mockDBClient := buildDBClientWithMocks(t)

			mockDBClient.MockGroups.On("GetGroups", mock.Anything, &db.GetGroupsInput{
				Filter: &db.GroupFilter{
					GroupPaths: []string{groupPath},
				},
			}).
				Return(&db.GroupsResult{
					Groups: []models.Group{
						{
							Metadata: models.ResourceMetadata{
								ID: groupID,
							},
						},
					},
				}, nil).Maybe()

			mockDBClient.MockGroups.On("GetGroups", mock.Anything, &db.GetGroupsInput{
				Filter: &db.GroupFilter{
					GroupPaths: []string{otherGroupPath},
				},
			}).
				Return(&db.GroupsResult{
					Groups: []models.Group{},
				}, nil).Maybe()

			mockCaller.On("RequireAccessToInheritableResource", mock.Anything,
				types.FederatedRegistryModelType, mock.Anything).
				Return(test.injectGroupAccessError).Maybe()

			mockCaller.On("RequirePermission", mock.Anything,
				models.ViewFederatedRegistryPermission, mock.Anything).
				Return(test.injectRegistryPermissionError).Maybe()

			testUser := &models.User{
				Metadata: models.ResourceMetadata{
					ID: "user-1-id",
				},
				Admin: test.isAdmin,
				AdminModeExpiration: func() *time.Time {
					if test.isAdmin {
						t := time.Now().Add(time.Hour)
						return &t
					}
					return nil
				}(),
				Username: "user1",
			}

			mockDBClient.MockUsers.On("GetUserByID", mock.Anything, testUser.Metadata.ID).Return(testUser, nil).Maybe()

			testCaller := auth.NewUserCaller(
				testUser,
				&mockAuthorizer,
				mockDBClient.Client,
				mockMaintenanceMonitor,
				nil,
			)

			testLogger, _ := logger.NewForTest()
			service := &service{
				logger:       testLogger,
				dbClient:     mockDBClient.Client,
				limitChecker: mockLimits,
			}

			var wantGroupPaths []string
			if test.input.GroupPath != nil {
				wantGroupPaths = []string{*test.input.GroupPath}
			}
			mockDBClient.MockFederatedRegistries.On("GetFederatedRegistries", mock.Anything,
				&db.GetFederatedRegistriesInput{
					Sort:              test.input.Sort,
					PaginationOptions: test.input.PaginationOptions,
					Filter: &db.FederatedRegistryFilter{
						Hostname:   test.input.Hostname,
						GroupPaths: wantGroupPaths,
					},
				}).
				Return(&db.FederatedRegistriesResult{
					FederatedRegistries: test.expectFederatedRegistries,
				}, nil).Maybe()

			mockMaintenanceMonitor.On("InMaintenanceMode", mock.Anything).Return(false, nil).Maybe()

			testCtx := ctx
			if test.authError == nil {
				if test.userCaller {
					// User caller for testing admin vs. non-admin.
					testCtx = auth.WithCaller(ctx, testCaller)
				} else {
					// Mock non-user caller for testing permissions.
					testCtx = auth.WithCaller(ctx, mockCaller)
				}
			}

			actualRegistry, err := service.GetFederatedRegistries(testCtx, test.input)

			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err))
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			assert.Equal(t, test.expectFederatedRegistries, actualRegistry.FederatedRegistries)
		})
	}
}

func TestCreateFederatedRegistry(t *testing.T) {
	groupID := "12345678-1234-1234-1234-123456789abc"
	groupPath := "test-group"
	registryID := "0193a1b2-0000-7000-8000-000000000001"
	hostname := "test.example.invalid"

	testRegistry := models.FederatedRegistry{
		Metadata: models.ResourceMetadata{
			ID: registryID,
		},
		Hostname:  hostname,
		GroupID:   groupID,
		Audience:  "test-audience",
		CreatedBy: models.Actor{Subject: "test-user"},
	}

	type testCase struct {
		name                          string
		input                         models.FederatedRegistry
		authError                     error
		injectGroupAccessError        error
		injectRegistryPermissionError error
		exceedsLimitError             error
		expectFederatedRegistry       models.FederatedRegistry
		expectErrCode                 errors.CodeType
	}

	tests := []testCase{
		{
			name:          "subject is not authorized",
			input:         testRegistry,
			authError:     errors.New("Unauthorized", errors.WithErrorCode(errors.EForbidden)),
			expectErrCode: errors.EUnauthorized,
		},
		{
			name:                          "caller lacks permission to create the registry",
			input:                         testRegistry,
			injectRegistryPermissionError: errors.New("no permission to create registry", errors.WithErrorCode(errors.EForbidden)),
			expectErrCode:                 errors.EForbidden,
		},
		{
			name:              "exceeds limit",
			input:             testRegistry,
			exceedsLimitError: errors.New("limit exceeded", errors.WithErrorCode(errors.EInvalid)),
			expectErrCode:     errors.EInvalid,
		},
		{
			name:                    "success",
			input:                   testRegistry,
			expectFederatedRegistry: testRegistry,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockCaller := auth.NewMockCaller(t)
			mockLimits := limits.NewMockLimitChecker(t)

			mockDBClient := buildDBClientWithMocks(t)
			rec := audittest.Stub(t, mockDBClient.Client)

			mockCaller.On("GetActor").Return(mockCallerActor().WithSubject("test-subject")).Maybe()

			mockCaller.On("RequireAccessToInheritableResource", mock.Anything,
				types.FederatedRegistryModelType, mock.Anything).
				Return(test.injectGroupAccessError).Maybe()

			mockCaller.On("RequirePermission", mock.Anything,
				models.CreateFederatedRegistryPermission, mock.Anything).
				Return(test.injectRegistryPermissionError).Maybe()

			testLogger, _ := logger.NewForTest()
			service := &service{
				logger:       testLogger,
				dbClient:     mockDBClient.Client,
				limitChecker: mockLimits,
			}

			// The audit write runs on the transaction's context, so it carries a caller it can record.
			mockDBClient.MockTransactions.On("BeginTx", mock.Anything).Return(auth.WithCaller(ctx, federatedRegistryTestUserCaller()), nil).Maybe()
			mockDBClient.MockTransactions.On("RollbackTx", mock.Anything).Return(nil).Maybe()
			mockDBClient.MockTransactions.On("CommitTx", mock.Anything).Return(nil).Maybe()

			mockDBClient.MockFederatedRegistries.On("CreateFederatedRegistry", mock.Anything, mock.MatchedBy(func(input *models.FederatedRegistry) bool {
				// Only match on the fields we care about, ignoring CreatedBy which is set by the service
				return input.Hostname == test.input.Hostname &&
					input.GroupID == test.input.GroupID &&
					input.Audience == test.input.Audience
			})).
				Return(&test.expectFederatedRegistry, nil).Maybe()

			mockDBClient.MockFederatedRegistries.On("GetFederatedRegistries", mock.Anything,
				&db.GetFederatedRegistriesInput{
					Filter: &db.FederatedRegistryFilter{
						GroupID: &test.input.GroupID,
					},
				}).
				Return(&db.FederatedRegistriesResult{
					PageInfo: &pagination.PageInfo{
						TotalCount: pagination.StaticCount(1),
					},
					FederatedRegistries: []*models.FederatedRegistry{&testRegistry},
				}, nil).Maybe()

			mockLimits.On("CheckLimit", mock.Anything, mock.Anything, mock.Anything).
				Return(test.exceedsLimitError).Maybe()

			mockDBClient.MockGroups.On("GetGroupByID", mock.Anything, groupID).
				Return(&models.Group{
					Metadata: models.ResourceMetadata{
						ID: groupID,
					},
					FullPath: groupPath,
				}, nil).Maybe()

			testCtx := ctx
			if test.authError == nil {
				testCtx = auth.WithCaller(ctx, mockCaller)
			}

			inputCopy := test.input
			actualRegistry, err := service.CreateFederatedRegistry(testCtx, &inputCopy)

			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err))
				assert.Empty(t, rec.Actions())
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			require.NotNil(t, actualRegistry)
			assert.Equal(t, test.expectFederatedRegistry, *actualRegistry)

			require.Equal(t, []audit.Action{audit.ActionFederatedRegistryCreate}, rec.Actions())
			event := rec.Event(audit.ActionFederatedRegistryCreate)
			assert.Equal(t, []audit.Target{{
				Type: trn.TypeFederatedRegistry, ID: registryID, Name: hostname, GroupPath: groupPath,
			}}, event.Targets)
			assert.JSONEq(t, `{"hostname":"`+hostname+`","audience":"test-audience"}`, string(event.Details))

			activityEvents := rec.ActivityEvents()
			require.Len(t, activityEvents, 1)
			assert.Equal(t, models.ActionCreate, activityEvents[0].Action)
			assert.Equal(t, models.TargetFederatedRegistry, activityEvents[0].TargetType)
			assert.Equal(t, registryID, activityEvents[0].TargetID)
			assert.Equal(t, &groupPath, activityEvents[0].NamespacePath)
		})
	}
}

func TestUpdateFederatedRegistry(t *testing.T) {
	groupID := "12345678-1234-1234-1234-123456789abc"
	groupPath := "test-group"
	registryID := "0193a1b2-0000-7000-8000-000000000001"
	otherRegistryID := "0193a1b2-0000-7000-8000-000000000002"
	hostname := "test.example.invalid"

	testRegistry := models.FederatedRegistry{
		Metadata: models.ResourceMetadata{
			ID: registryID,
		},
		Hostname:  hostname,
		GroupID:   groupID,
		Audience:  "test-audience",
		CreatedBy: models.Actor{Subject: "test-user"},
	}

	type testCase struct {
		name                          string
		input                         models.FederatedRegistry
		authError                     error
		injectRegistryPermissionError error
		expectFederatedRegistry       models.FederatedRegistry
		expectErrCode                 errors.CodeType
	}

	tests := []testCase{
		{
			name:          "subject is not authorized",
			input:         testRegistry,
			authError:     errors.New("Unauthorized", errors.WithErrorCode(errors.EForbidden)),
			expectErrCode: errors.EUnauthorized,
		},
		{
			name:                          "caller lacks permission to update the registry",
			input:                         testRegistry,
			injectRegistryPermissionError: errors.New("no permission to update registry", errors.WithErrorCode(errors.EForbidden)),
			expectErrCode:                 errors.EForbidden,
		},
		{
			name: "registry not found",
			input: models.FederatedRegistry{
				Metadata: models.ResourceMetadata{
					ID: otherRegistryID,
				},
				Hostname:  hostname,
				GroupID:   groupID,
				Audience:  "test-audience",
				CreatedBy: models.Actor{Subject: "test-user"},
			},
			expectErrCode: errors.ENotFound,
		},
		{
			name:                    "success",
			input:                   testRegistry,
			expectFederatedRegistry: testRegistry,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockCaller := auth.NewMockCaller(t)
			mockLimits := limits.NewMockLimitChecker(t)

			mockDBClient := buildDBClientWithMocks(t)
			rec := audittest.Stub(t, mockDBClient.Client)

			mockCaller.On("GetSubject").Return("test-subject").Maybe()

			mockCaller.On("RequirePermission", mock.Anything,
				models.UpdateFederatedRegistryPermission, mock.Anything).
				Return(test.injectRegistryPermissionError).Maybe()

			testLogger, _ := logger.NewForTest()
			service := &service{
				logger:       testLogger,
				dbClient:     mockDBClient.Client,
				limitChecker: mockLimits,
			}

			// The audit write runs on the transaction's context, so it carries a caller it can record.
			mockDBClient.MockTransactions.On("BeginTx", mock.Anything).Return(auth.WithCaller(ctx, federatedRegistryTestUserCaller()), nil).Maybe()
			mockDBClient.MockTransactions.On("RollbackTx", mock.Anything).Return(nil).Maybe()
			mockDBClient.MockTransactions.On("CommitTx", mock.Anything).Return(nil).Maybe()

			previous := testRegistry
			previous.Audience = "previous-audience"
			mockDBClient.MockFederatedRegistries.On("GetFederatedRegistryByID", mock.Anything, registryID).Return(&previous, nil).Maybe()
			mockDBClient.MockFederatedRegistries.On("GetFederatedRegistryByID", mock.Anything, otherRegistryID).Return(nil, nil).Maybe()

			mockDBClient.MockFederatedRegistries.On("UpdateFederatedRegistry", mock.Anything, mock.MatchedBy(func(input *models.FederatedRegistry) bool {
				return input.Metadata.ID == registryID
			})).
				Return(&test.expectFederatedRegistry, nil).Maybe()
			mockDBClient.MockFederatedRegistries.On("UpdateFederatedRegistry", mock.Anything, mock.MatchedBy(func(input *models.FederatedRegistry) bool {
				return input.Metadata.ID == otherRegistryID
			})).
				Return(nil, errors.New("test registry not found", errors.WithErrorCode(errors.ENotFound))).Maybe()

			mockDBClient.MockFederatedRegistries.On("GetFederatedRegistries", mock.Anything,
				&db.GetFederatedRegistriesInput{
					Filter: &db.FederatedRegistryFilter{
						GroupID: &test.input.GroupID,
					},
				}).
				Return(&db.FederatedRegistriesResult{
					PageInfo: &pagination.PageInfo{
						TotalCount: pagination.StaticCount(1),
					},
					FederatedRegistries: []*models.FederatedRegistry{&testRegistry},
				}, nil).Maybe()

			mockDBClient.MockGroups.On("GetGroupByID", mock.Anything, groupID).
				Return(&models.Group{
					Metadata: models.ResourceMetadata{
						ID: groupID,
					},
					FullPath: groupPath,
				}, nil).Maybe()

			testCtx := ctx
			if test.authError == nil {
				testCtx = auth.WithCaller(ctx, mockCaller)
			}

			inputCopy := test.input
			actualRegistry, err := service.UpdateFederatedRegistry(testCtx, &inputCopy)

			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err))
				assert.Empty(t, rec.Actions())
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			require.NotNil(t, actualRegistry)
			assert.Equal(t, test.expectFederatedRegistry, *actualRegistry)

			require.Equal(t, []audit.Action{audit.ActionFederatedRegistryUpdate}, rec.Actions())
			assert.JSONEq(t, `{"changed_fields":["audience"],"audience":"test-audience"}`, string(rec.Event(audit.ActionFederatedRegistryUpdate).Details))

			activityEvents := rec.ActivityEvents()
			require.Len(t, activityEvents, 1)
			assert.Equal(t, models.ActionUpdate, activityEvents[0].Action)
			assert.Equal(t, models.TargetFederatedRegistry, activityEvents[0].TargetType)
			assert.Equal(t, registryID, activityEvents[0].TargetID)
			assert.Equal(t, &groupPath, activityEvents[0].NamespacePath)
		})
	}
}

func TestDeleteFederatedRegistry(t *testing.T) {
	groupID := "12345678-1234-1234-1234-123456789abc"
	groupPath := "test-group"
	registryID := "0193a1b2-0000-7000-8000-000000000001"
	otherRegistryID := "0193a1b2-0000-7000-8000-000000000002"
	hostname := "test.example.invalid"

	testRegistry := models.FederatedRegistry{
		Metadata: models.ResourceMetadata{
			ID: registryID,
		},
		Hostname:  hostname,
		GroupID:   groupID,
		Audience:  "test-audience",
		CreatedBy: models.Actor{Subject: "test-user"},
	}

	type testCase struct {
		name                          string
		input                         models.FederatedRegistry
		authError                     error
		injectRegistryPermissionError error
		expectErrCode                 errors.CodeType
	}

	tests := []testCase{
		{
			name:          "subject is not authorized",
			input:         testRegistry,
			authError:     errors.New("Unauthorized", errors.WithErrorCode(errors.EForbidden)),
			expectErrCode: errors.EUnauthorized,
		},
		{
			name:                          "caller lacks permission to delete the registry",
			input:                         testRegistry,
			injectRegistryPermissionError: errors.New("no permission to delete registry", errors.WithErrorCode(errors.EForbidden)),
			expectErrCode:                 errors.EForbidden,
		},
		{
			name:  "success",
			input: testRegistry,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockCaller := auth.NewMockCaller(t)
			mockLimits := limits.NewMockLimitChecker(t)

			mockDBClient := buildDBClientWithMocks(t)
			rec := audittest.Stub(t, mockDBClient.Client)

			mockCaller.On("GetSubject").Return("test-subject").Maybe()

			mockCaller.On("RequirePermission", mock.Anything,
				models.DeleteFederatedRegistryPermission, mock.Anything).
				Return(test.injectRegistryPermissionError).Maybe()

			testLogger, _ := logger.NewForTest()
			service := &service{
				logger:       testLogger,
				dbClient:     mockDBClient.Client,
				limitChecker: mockLimits,
			}

			// The audit write runs on the transaction's context, so it carries a caller it can record.
			mockDBClient.MockTransactions.On("BeginTx", mock.Anything).Return(auth.WithCaller(ctx, federatedRegistryTestUserCaller()), nil).Maybe()
			mockDBClient.MockTransactions.On("RollbackTx", mock.Anything).Return(nil).Maybe()
			mockDBClient.MockTransactions.On("CommitTx", mock.Anything).Return(nil).Maybe()

			mockDBClient.MockFederatedRegistries.On("DeleteFederatedRegistry", mock.Anything, &testRegistry).
				Return(nil).Maybe()
			mockDBClient.MockFederatedRegistries.On("DeleteFederatedRegistry", mock.Anything,
				&models.FederatedRegistry{
					Metadata: models.ResourceMetadata{
						ID: otherRegistryID,
					},
					Hostname:  hostname,
					GroupID:   groupID,
					Audience:  "test-audience",
					CreatedBy: models.Actor{Subject: "test-user"},
				}).
				Return(nil, errors.New("test registry not found", errors.WithErrorCode(errors.ENotFound))).Maybe()

			mockDBClient.MockFederatedRegistries.On("GetFederatedRegistries", mock.Anything,
				&db.GetFederatedRegistriesInput{
					Filter: &db.FederatedRegistryFilter{
						GroupID: &test.input.GroupID,
					},
				}).
				Return(&db.FederatedRegistriesResult{
					PageInfo: &pagination.PageInfo{
						TotalCount: pagination.StaticCount(1),
					},
					FederatedRegistries: []*models.FederatedRegistry{&testRegistry},
				}, nil).Maybe()

			mockDBClient.MockGroups.On("GetGroupByID", mock.Anything, groupID).
				Return(&models.Group{
					Metadata: models.ResourceMetadata{
						ID: groupID,
					},
					FullPath: groupPath,
				}, nil).Maybe()

			testCtx := ctx
			if test.authError == nil {
				testCtx = auth.WithCaller(ctx, mockCaller)
			}

			inputCopy := test.input
			err := service.DeleteFederatedRegistry(testCtx, &inputCopy)

			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err))
				assert.Empty(t, rec.Actions())
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			require.Equal(t, []audit.Action{audit.ActionFederatedRegistryDelete}, rec.Actions())

			activityEvents := rec.ActivityEvents()
			require.Len(t, activityEvents, 1)
			assert.Equal(t, models.ActionDeleteChildResource, activityEvents[0].Action)
			assert.Equal(t, models.TargetGroup, activityEvents[0].TargetType)
			assert.Equal(t, groupID, activityEvents[0].TargetID)
			assert.Equal(t, &groupPath, activityEvents[0].NamespacePath)
			assert.JSONEq(t, `{"name":"`+hostname+`","id":"`+registryID+`","type":"FEDERATED_REGISTRY"}`,
				string(activityEvents[0].Payload))
		})
	}
}

func TestCreateFederatedRegistryTokensForJob(t *testing.T) {
	jobID := "0193a1b2-0000-7000-8000-000000000003"
	runID := "0193a1b2-0000-7000-8000-000000000004"
	workspaceID := "0193a1b2-0000-7000-8000-000000000004"
	registryID := "0193a1b2-0000-7000-8000-000000000005"
	groupPath := "group/path"
	workspacePath := groupPath + "/workspace-name"
	hostname1 := "registry1.example.com"

	testCases := []struct {
		name            string
		setupMocks      func(*auth.MockCaller, *db.MockJobs, *db.MockWorkspaces, *db.MockFederatedRegistries, *sign.MockJWTKeyManager)
		expectTokens    []*Token
		expectErrorCode errors.CodeType
		auditFails      bool
	}{
		{
			name: "authorization fails",
			setupMocks: func(mockCaller *auth.MockCaller, _ *db.MockJobs, _ *db.MockWorkspaces, _ *db.MockFederatedRegistries, _ *sign.MockJWTKeyManager) {
				mockCaller.On("RequirePermission", mock.Anything, models.IssueFederatedRegistryTokenPermission, mock.Anything).
					Return(errors.New("caller lacks permission", errors.WithErrorCode(errors.EForbidden)))
			},
			expectErrorCode: errors.EForbidden,
		},
		{
			name: "successful token creation",
			setupMocks: func(mockCaller *auth.MockCaller, mockJobs *db.MockJobs, mockWorkspaces *db.MockWorkspaces, mockFederatedRegistries *db.MockFederatedRegistries, mockIDP *sign.MockJWTKeyManager) {
				mockCaller.On("RequirePermission", mock.Anything, models.IssueFederatedRegistryTokenPermission, mock.Anything).
					Return(nil)
				mockJobs.On("GetJobByID", mock.Anything, jobID).Return(&models.Job{
					Metadata:    models.ResourceMetadata{ID: jobID},
					WorkspaceID: workspaceID,
					RunID:       runID,
					Type:        models.JobPlanType,
				}, nil)
				mockWorkspaces.On("GetWorkspaceByID", mock.Anything, workspaceID).Return(&models.Workspace{
					FullPath: workspacePath,
				}, nil)

				mockFederatedRegistries.On("GetFederatedRegistries", mock.Anything, &db.GetFederatedRegistriesInput{
					Filter: &db.FederatedRegistryFilter{
						GroupPaths: utils.ExpandPath(groupPath),
					},
				}).Return(&db.FederatedRegistriesResult{
					FederatedRegistries: []*models.FederatedRegistry{
						{
							Metadata: models.ResourceMetadata{
								ID: registryID,
							},
							Hostname:  hostname1,
							GroupID:   "group-1",
							Audience:  "test-audience",
							CreatedBy: models.Actor{Subject: "test-user"},
						},
					},
				}, nil)

				// Mock the token creation for two registries
				mockIDP.On("GenerateToken", mock.Anything, mock.Anything).Return([]byte("token1"), nil).Once()
			},
			expectTokens: []*Token{
				{Token: "token1", Hostname: hostname1},
			},
		},
		{
			name: "no federated registries issues no tokens and records nothing",
			setupMocks: func(mockCaller *auth.MockCaller, mockJobs *db.MockJobs, mockWorkspaces *db.MockWorkspaces, mockFederatedRegistries *db.MockFederatedRegistries, _ *sign.MockJWTKeyManager) {
				mockCaller.On("RequirePermission", mock.Anything, models.IssueFederatedRegistryTokenPermission, mock.Anything).
					Return(nil)
				mockJobs.On("GetJobByID", mock.Anything, jobID).Return(&models.Job{
					Metadata:    models.ResourceMetadata{ID: jobID},
					WorkspaceID: workspaceID,
					RunID:       runID,
					Type:        models.JobPlanType,
				}, nil)
				mockWorkspaces.On("GetWorkspaceByID", mock.Anything, workspaceID).Return(&models.Workspace{
					FullPath: workspacePath,
				}, nil)
				mockFederatedRegistries.On("GetFederatedRegistries", mock.Anything, mock.Anything).
					Return(&db.FederatedRegistriesResult{}, nil)
			},
			expectTokens: []*Token{},
		},
		{
			name: "tokens are not returned when the audit event fails",
			setupMocks: func(mockCaller *auth.MockCaller, mockJobs *db.MockJobs, mockWorkspaces *db.MockWorkspaces, mockFederatedRegistries *db.MockFederatedRegistries, mockIDP *sign.MockJWTKeyManager) {
				mockCaller.On("RequirePermission", mock.Anything, models.IssueFederatedRegistryTokenPermission, mock.Anything).
					Return(nil)
				mockJobs.On("GetJobByID", mock.Anything, jobID).Return(&models.Job{
					Metadata:    models.ResourceMetadata{ID: jobID},
					WorkspaceID: workspaceID,
					RunID:       runID,
					Type:        models.JobPlanType,
				}, nil)
				mockWorkspaces.On("GetWorkspaceByID", mock.Anything, workspaceID).Return(&models.Workspace{
					FullPath: workspacePath,
				}, nil)
				mockFederatedRegistries.On("GetFederatedRegistries", mock.Anything, mock.Anything).
					Return(&db.FederatedRegistriesResult{
						FederatedRegistries: []*models.FederatedRegistry{{
							Metadata: models.ResourceMetadata{ID: registryID},
							Hostname: hostname1,
							GroupID:  "group-1",
						}},
					}, nil)
				mockIDP.On("GenerateToken", mock.Anything, mock.Anything).Return([]byte("token1"), nil).Once()
			},
			auditFails:      true,
			expectErrorCode: errors.EInternal,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()

			mockCaller := auth.NewMockCaller(t)
			mockJobs := db.NewMockJobs(t)
			mockWorkspaces := db.NewMockWorkspaces(t)
			mockFederatedRegistries := db.NewMockFederatedRegistries(t)
			mockIDP := sign.NewMockJWTKeyManager(t)

			job := &models.Job{Metadata: models.ResourceMetadata{ID: jobID, TRN: "trn:job:" + workspacePath + "/job-1"}}
			mockTransactions := db.NewMockTransactions(t)
			// The audit write records the job the tokens are issued to as the actor.
			mockTransactions.On("BeginTx", mock.Anything).Return(auth.WithCaller(ctx, &auth.JobCaller{Job: job, JobTRN: job.Metadata.TRN}), nil).Maybe()
			mockTransactions.On("RollbackTx", mock.Anything).Return(nil).Maybe()
			mockTransactions.On("CommitTx", mock.Anything).Return(nil).Maybe()

			mockDBClient := &db.Client{
				Jobs:                mockJobs,
				Workspaces:          mockWorkspaces,
				FederatedRegistries: mockFederatedRegistries,
				Transactions:        mockTransactions,
			}

			if tc.auditFails {
				outbox := db.NewMockAuditEventOutbox(t)
				outbox.On("CreateOutboxEvent", mock.Anything, mock.Anything).Return(nil, errors.New("outbox unavailable"))
				mockDBClient.AuditEventOutbox = outbox
			}
			rec := audittest.Stub(t, mockDBClient)

			logger, _ := logger.NewForTest()
			mockLimits := limits.NewMockLimitChecker(t)

			service := &service{
				logger:           logger,
				dbClient:         mockDBClient,
				limitChecker:     mockLimits,
				identityProvider: mockIDP,
			}

			// Setup mocks
			tc.setupMocks(mockCaller, mockJobs, mockWorkspaces, mockFederatedRegistries, mockIDP)

			// Call the function with the mocked caller
			testCtx := auth.WithCaller(ctx, mockCaller)
			tokens, err := service.CreateFederatedRegistryTokensForJob(testCtx, jobID)

			// Verify results
			if tc.expectErrorCode != "" {
				require.Error(t, err)
				assert.Equal(t, tc.expectErrorCode, errors.ErrorCode(err))
				assert.Nil(t, tokens)
				assert.Empty(t, rec.Actions())
			} else {
				require.NoError(t, err)
				require.Equal(t, len(tc.expectTokens), len(tokens))

				// Create maps for easier comparison
				actualMap := make(map[string]string)
				expectedMap := make(map[string]string)

				for _, token := range tokens {
					actualMap[token.Hostname] = token.Token
				}

				for _, token := range tc.expectTokens {
					expectedMap[token.Hostname] = token.Token
				}

				assert.Equal(t, expectedMap, actualMap)

				if len(tc.expectTokens) == 0 {
					assert.Empty(t, rec.Actions())
					return
				}

				require.Equal(t, []audit.Action{audit.ActionFederatedRegistryTokensIssue}, rec.Actions())
				event := rec.Event(audit.ActionFederatedRegistryTokensIssue)
				assert.Equal(t, []audit.Target{{Type: trn.TypeJob, ID: jobID}, {Type: trn.TypeRun, ID: runID}}, event.Targets)
				assert.Equal(t, audit.ActorTypeJob, event.Actor.Type)
				assert.Equal(t, workspacePath, event.NamespacePathSnapshot)
				assert.JSONEq(t, `{"federated_registry_ids":["`+registryID+`"],"job_type":"plan"}`, string(event.Details))
			}
		})
	}
}

// federatedRegistryTestUserCaller returns a concrete user caller, which the audit write can record.
func federatedRegistryTestUserCaller() *auth.UserCaller {
	return auth.NewUserCaller(&models.User{
		Metadata: models.ResourceMetadata{ID: "0193a1b2-0000-7000-8000-0000000000ff"},
		Username: "user1",
	}, nil, nil, nil, nil)
}

// mockCallerActor returns a valid user actor for mock caller GetActor stubs.
func mockCallerActor() models.Actor {
	return models.NewUserActor("9c8b7a6d-5e4f-3a2b-1c0d-9e8f7a6b5c4d")
}

// A caller with no access to a resource gets the caller's denial for a missing ID and for an existing
// one, so the response does not say which IDs exist.
func TestFederatedRegistryIDMethodsMissingMatchesDenied(t *testing.T) {
	const registryID = "registry-1"

	existing := &models.FederatedRegistry{
		Metadata: models.ResourceMetadata{ID: registryID},
		GroupID:  "group-1",
	}

	tests := []struct {
		name string
		call func(ctx context.Context, svc *service) error
	}{
		{
			name: "GetFederatedRegistryByID",
			call: func(ctx context.Context, svc *service) error {
				_, err := svc.GetFederatedRegistryByID(ctx, registryID)

				return err
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			run := func(exists bool) error {
				mockRegistries := db.NewMockFederatedRegistries(t)
				mockAuthorizer := auth.NewMockAuthorizer(t)
				mockMonitor := maintenance.NewMockMonitor(t)

				mockMonitor.On("InMaintenanceMode", mock.Anything).Return(false, nil).Maybe()

				var found *models.FederatedRegistry
				if exists {
					found = existing
				}

				mockRegistries.On("GetFederatedRegistryByID", mock.Anything, registryID).Return(found, nil)

				caller := auth.NewUserCaller(&models.User{Username: "no-access"}, mockAuthorizer, nil, mockMonitor, nil)
				denied := caller.UnauthorizedError(t.Context(), false)
				mockAuthorizer.On("RequireAccess", mock.Anything, mock.Anything, mock.Anything).Return(denied).Maybe()
				mockAuthorizer.On("RequireAccessToInheritableResource", mock.Anything, mock.Anything, mock.Anything).Return(denied).Maybe()

				svc := &service{dbClient: &db.Client{FederatedRegistries: mockRegistries}}

				return test.call(auth.WithCaller(t.Context(), caller), svc)
			}

			missingErr := run(false)
			deniedErr := run(true)

			require.Error(t, missingErr)
			require.Error(t, deniedErr)
			assert.Equal(t, errors.ENotFound, errors.ErrorCode(missingErr))
			assert.Equal(t, errors.ErrorCode(deniedErr), errors.ErrorCode(missingErr))
			assert.Equal(t, deniedErr.Error(), missingErr.Error())
		})
	}
}
