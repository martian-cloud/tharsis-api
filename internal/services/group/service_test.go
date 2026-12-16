package group

import (
	"context"
	"encoding/json"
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
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/email"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/limits"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/maintenance"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/namespace"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/namespacemembership"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/pagination"
)

// testGroupCreatorUserID is the ID of the user the mock caller reports as the
// creator in tests that exercise a create path.
const testGroupCreatorUserID = "8a1b2c3d-4e5f-6a7b-8c9d-0e1f2a3b4c5d"

// Group IDs recorded as audit event targets, which must be UUIDs.
const (
	testGroupUUID       = "0193a1b2-0000-7000-8000-000000000001"
	testParentGroupUUID = "0193a1b2-0000-7000-8000-000000000002"
	testNewParentUUID   = "0193a1b2-0000-7000-8000-000000000003"
	testAuditLogUUID    = "0193a1b2-0000-7000-8000-000000000004"
)

type mockDBClient struct {
	*db.Client
	MockTransactions   *db.MockTransactions
	MockResourceLimits *db.MockResourceLimits
	MockGroups         *db.MockGroups
	MockUsers          *db.MockUsers
}

func buildDBClientWithMocks(t *testing.T) *mockDBClient {
	mockTransactions := db.MockTransactions{}
	mockTransactions.Test(t)

	mockResourceLimits := db.MockResourceLimits{}
	mockResourceLimits.Test(t)

	mockGroups := db.MockGroups{}
	mockGroups.Test(t)

	mockUsers := db.MockUsers{}
	mockUsers.Test(t)

	return &mockDBClient{
		Client: &db.Client{
			Transactions:   &mockTransactions,
			ResourceLimits: &mockResourceLimits,
			Groups:         &mockGroups,
			Users:          &mockUsers,
		},
		MockTransactions:   &mockTransactions,
		MockResourceLimits: &mockResourceLimits,
		MockGroups:         &mockGroups,
		MockUsers:          &mockUsers,
	}
}

func TestGetGroupByID(t *testing.T) {
	sampleGroup := &models.Group{
		Metadata: models.ResourceMetadata{
			ID: "group-id-1",
		},
		Name:     "group-1",
		FullPath: "my-group/group-1",
	}

	type testCase struct {
		name            string
		authError       error
		group           *models.Group
		expectErrorCode errors.CodeType
	}

	testCases := []testCase{
		{
			name:  "successfully get group by ID",
			group: sampleGroup,
		},
		{
			name:            "group not found",
			expectErrorCode: errors.ENotFound,
		},
		{
			name:            "subject is not authorized to view group",
			group:           sampleGroup,
			authError:       errors.New("Forbidden", errors.WithErrorCode(errors.EForbidden)),
			expectErrorCode: errors.EForbidden,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx := t.Context()

			mockCaller := auth.NewMockCaller(t)
			mockCaller.On("UnauthorizedError", mock.Anything, false).Return(errors.New("not found", errors.WithErrorCode(errors.ENotFound))).Maybe()
			mockGroups := db.NewMockGroups(t)

			mockGroups.On("GetGroupByID", mock.Anything, sampleGroup.Metadata.ID).Return(test.group, nil)

			if test.group != nil {
				mockCaller.On("RequirePermission", mock.Anything, models.ViewGroupPermission, mock.Anything).Return(test.authError)
			}

			dbClient := &db.Client{
				Groups: mockGroups,
			}

			service := &service{
				dbClient: dbClient,
			}

			actualGroup, err := service.GetGroupByID(auth.WithCaller(ctx, mockCaller), sampleGroup.Metadata.ID)

			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				return
			}

			require.NoError(t, err)
			require.NotNil(t, actualGroup)
			assert.Equal(t, test.group, actualGroup)
		})
	}
}

func TestGetHasChildrenByGroupIDs(t *testing.T) {
	dbResults := []db.GroupHasChildren{
		{GroupID: "group-1", FullPath: "root/group-1", HasChildren: true},
		{GroupID: "group-2", FullPath: "root/group-2", HasChildren: false},
	}

	type testCase struct {
		name            string
		idList          []string
		dbResults       []db.GroupHasChildren
		authError       error
		expectResult    map[string]bool
		expectErrorCode errors.CodeType
	}

	testCases := []testCase{
		{
			name:         "returns whether each group has children",
			idList:       []string{"group-1", "group-2"},
			dbResults:    dbResults,
			expectResult: map[string]bool{"group-1": true, "group-2": false},
		},
		{
			name:         "no matching groups skips the permission check",
			idList:       []string{"missing"},
			dbResults:    []db.GroupHasChildren{},
			expectResult: map[string]bool{},
		},
		{
			name:            "subject is not authorized to view every group",
			idList:          []string{"group-1", "group-2"},
			dbResults:       dbResults,
			authError:       errors.New("Forbidden", errors.WithErrorCode(errors.EForbidden)),
			expectErrorCode: errors.EForbidden,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx := t.Context()

			mockCaller := auth.NewMockCaller(t)
			mockGroups := db.NewMockGroups(t)

			mockGroups.On("GetHasChildrenByGroupIDs", mock.Anything, test.idList).Return(test.dbResults, nil)

			if len(test.dbResults) > 0 {
				// One permission check covers every group in the batch
				mockCaller.On("RequirePermission", mock.Anything, models.ViewGroupPermission, mock.Anything).Return(test.authError).Once()
			}

			service := &service{
				dbClient: &db.Client{Groups: mockGroups},
			}

			result, err := service.GetHasChildrenByGroupIDs(auth.WithCaller(ctx, mockCaller), test.idList)

			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				return
			}

			require.NoError(t, err)
			assert.Equal(t, test.expectResult, result)
		})
	}
}

func TestCreateTopLevelGroup(t *testing.T) {
	// Test cases
	tests := []struct {
		user            *models.User
		name            string
		expectErrorCode errors.CodeType
		input           models.Group
	}{
		{
			name: "create group",
			input: models.Group{
				Name:       "group1",
				FullPath:   "group1",
				Metadata:   models.ResourceMetadata{ID: testGroupUUID},
				RunnerTags: []string{"tag1"},
			},
			user: &models.User{Metadata: models.ResourceMetadata{ID: testGroupCreatorUserID}, Admin: true, AdminModeExpiration: func() *time.Time { t := time.Now().Add(time.Hour); return &t }()},
		},
		{
			name: "cannot create top-level group because caller is not an admin",
			input: models.Group{
				Name:     "group1",
				Metadata: models.ResourceMetadata{ID: "group1"},
			},
			user:            &models.User{Metadata: models.ResourceMetadata{ID: testGroupCreatorUserID}, Admin: false},
			expectErrorCode: errors.EForbidden,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockNamespaceMemberships := namespacemembership.NewMockService(t)
			mockGroups := db.NewMockGroups(t)
			mockTransactions := db.NewMockTransactions(t)
			mockUsers := db.NewMockUsers(t)
			mockAuditLogs := db.NewMockAuditLogs(t)

			// IsAdminModeActivated fetches the latest user from the DB.
			mockUsers.On("GetUserByID", mock.Anything, test.user.Metadata.ID).Return(test.user, nil).Maybe()

			dbClient := &db.Client{
				Groups:       mockGroups,
				Transactions: mockTransactions,
				Users:        mockUsers,
				AuditLogs:    mockAuditLogs,
			}
			recorder := audittest.Stub(t, dbClient)

			caller := auth.NewUserCaller(test.user, nil, dbClient, nil, nil)

			createNamespaceMembershipInput := &namespacemembership.CreateNamespaceMembershipInput{
				NamespacePath:    test.input.FullPath,
				RoleID:           models.OwnerRoleID.String(),
				User:             test.user,
				SkipNotification: true,
			}

			if test.expectErrorCode == "" {
				mockGroups.On("CreateGroup", mock.Anything, &test.input).Return(&test.input, nil)

				// A root group gets its audit log in its creation transaction.
				mockAuditLogs.On("CreateAuditLog", mock.Anything, test.input.Metadata.ID).Return(&models.AuditLog{}, nil)

				mockNamespaceMemberships.On("CreateNamespaceMembership", mock.Anything, createNamespaceMembershipInput).Return(nil, nil)

				mockTransactions.On("BeginTx", mock.Anything).Return(auth.WithCaller(ctx, caller), nil)
				mockTransactions.On("RollbackTx", mock.Anything).Return(nil)
				mockTransactions.On("CommitTx", mock.Anything).Return(nil)
			}

			limiter := limits.NewLimitChecker(dbClient)

			logger, _ := logger.NewForTest()
			service := NewService(logger, dbClient, limiter, mockNamespaceMemberships, nil)

			group, err := service.CreateGroup(auth.WithCaller(ctx, caller), &test.input)
			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
			} else if err != nil {
				t.Fatal(err)
			} else {
				assert.Equal(t, &test.input, group)
				// Verify namespace membership is created
				mockNamespaceMemberships.AssertCalled(t, "CreateNamespaceMembership", mock.Anything, createNamespaceMembershipInput)

				assert.Equal(t, []audit.Action{audit.ActionGroupCreate}, recorder.Actions())
				activityEvents := recorder.ActivityEvents()
				require.Len(t, activityEvents, 1)
				assert.Equal(t, models.ActionCreate, activityEvents[0].Action)
				assert.Equal(t, models.TargetGroup, activityEvents[0].TargetType)
				assert.Equal(t, testGroupUUID, activityEvents[0].TargetID)
				assert.Equal(t, "group1", *activityEvents[0].NamespacePath)
			}
		})
	}
}

func TestCreateNestedGroup(t *testing.T) {
	// Test cases
	tests := []struct {
		authError       error
		name            string
		expectErrorCode errors.CodeType
		input           models.Group
		limit           int // same for both siblings and depth
		parentChildren  int32
		exceedsDepth    bool
	}{
		{
			name: "create group",
			input: models.Group{
				Name:       "group1",
				Metadata:   models.ResourceMetadata{ID: testGroupUUID},
				ParentID:   "group0",
				FullPath:   "a/b/c/group0/group1",
				RunnerTags: []string{"tag2", "tag3"},
			},
			limit:          5,
			parentChildren: 5,
		},
		{
			name: "caller is not authorized to create group",
			input: models.Group{
				Name:     "group1",
				Metadata: models.ResourceMetadata{ID: "group1"},
				ParentID: "group0",
				FullPath: "a/b/c/group0/group1",
			},
			limit:           5,
			parentChildren:  5,
			authError:       errors.New("Forbidden", errors.WithErrorCode(errors.EForbidden)),
			expectErrorCode: errors.EForbidden,
		},
		{
			name: "exceeds sibling limit",
			input: models.Group{
				Name:     "group1",
				Metadata: models.ResourceMetadata{ID: "group1"},
				ParentID: "group0-sibling-limit",
				FullPath: "a/b/c/group0/group1",
			},
			limit:           5,
			parentChildren:  6,
			expectErrorCode: errors.EInvalid,
		},
		{
			name: "exceeds depth limit",
			input: models.Group{
				Name:     "group1",
				Metadata: models.ResourceMetadata{ID: "group1"},
				ParentID: "group-too-deep",
				FullPath: "a/b/c/d/group-too-deep/group1",
			},
			limit:           5,
			parentChildren:  4,
			exceedsDepth:    true,
			expectErrorCode: errors.EInvalid,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockGroups := db.NewMockGroups(t)
			mockTransactions := db.NewMockTransactions(t)
			mockResourceLimits := db.NewMockResourceLimits(t)

			dbClient := db.Client{
				Groups:         mockGroups,
				Transactions:   mockTransactions,
				ResourceLimits: mockResourceLimits,
			}
			recorder := audittest.Stub(t, &dbClient)

			limiter := limits.NewLimitChecker(&dbClient)

			mockCaller := auth.NewMockCaller(t)

			mockCaller.On("RequirePermission", mock.Anything, models.CreateGroupPermission, mock.Anything).Return(test.authError)

			if test.authError == nil {
				mockCaller.On("GetActor").Return(models.NewUserActor(testGroupCreatorUserID).WithSubject("testsubject"))

				mockGroups.On("CreateGroup", mock.Anything, &test.input).Return(&test.input, nil)

				// A mock caller can't be recorded as an audit actor.
				mockTransactions.On("BeginTx", mock.Anything).Return(auth.WithCaller(ctx, &auth.SystemCaller{}), nil)
				mockTransactions.On("RollbackTx", mock.Anything).Return(nil)

				if test.expectErrorCode == "" {
					mockTransactions.On("CommitTx", mock.Anything).Return(nil)
				}

				// called from inside checkParentSubgroupLimit
				mockGroups.On("GetGroups", mock.Anything, mock.Anything).
					Return(func(ctx context.Context, input *db.GetGroupsInput) *db.GroupsResult {
						_ = ctx
						_ = input

						return &db.GroupsResult{
							PageInfo: &pagination.PageInfo{
								TotalCount: pagination.StaticCount(test.parentChildren),
							},
						}
					}, nil)

				// called from inside checkParentSubgroupLimit
				mockResourceLimits.On("GetResourceLimit", mock.Anything, mock.Anything).Return(&models.ResourceLimit{Value: test.limit}, nil)
			}

			logger, _ := logger.NewForTest()
			service := NewService(logger, &dbClient, limiter, nil, nil)

			group, err := service.CreateGroup(auth.WithCaller(ctx, mockCaller), &test.input)
			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
			} else if err != nil {
				t.Fatal(err)
			} else {
				assert.Equal(t, &test.input, group)
				// The creator is recorded as the caller's typed actor, carrying the
				// caller's subject for the legacy created_by column.
				assert.Equal(t, models.NewUserActor(testGroupCreatorUserID).WithSubject("testsubject"), group.CreatedBy)
				assert.Equal(t, []audit.Action{audit.ActionGroupCreate}, recorder.Actions())
			}
		})
	}
}

// TestGetGroups verifies that the auth filters are correctly passed to the DB layer for various conditions.
// This test currently mainly exercises the search feature.
func TestGetGroups(t *testing.T) {
	rootNamespaceID := "root-namespace-1"
	rootNamespacePath := "root-namespace-path"
	parentGroupID := "this-is-a-fake-parent-group-ID"
	emptySearch := ""
	nonEmptySearch := "non-empty-search-string"
	userMemberID := "this-is-a-fake-user-member-ID"
	serviceAccountMemberID := "this is a fake-service-account-member-ID"
	serviceAccountPath := "this/is/a/fake/service/account/path"

	// Because this test focuses only on the filters passed to the DB layer, don't worry about end-to-end errors and such.
	type testCase struct {
		svcInput        *GetGroupsInput
		dbInput         *db.GetGroupsInput
		name            string
		callerType      string // "admin", "user", "service-account"
		expectErrorCode errors.CodeType
	}

	// Test cases
	testCases := []testCase{
		{
			name:       "admin caller, no parent group, search absent/nil, no root-only",
			callerType: "admin",
			svcInput:   &GetGroupsInput{
				// everything nil/false
			},
			dbInput: &db.GetGroupsInput{
				Filter: &db.GroupFilter{
					// everything nil/false
				},
			},
		},
		{
			name:       "admin caller, no parent group, search absent/nil, with root-only",
			callerType: "admin",
			svcInput: &GetGroupsInput{
				RootOnly: true,
			},
			dbInput: &db.GetGroupsInput{
				Filter: &db.GroupFilter{
					RootOnly: true,
				},
			},
		},
		{
			name:       "admin caller, no parent group, search empty, no root-only",
			callerType: "admin",
			svcInput: &GetGroupsInput{
				Search: &emptySearch,
			},
			dbInput: &db.GetGroupsInput{
				Filter: &db.GroupFilter{
					Search: &emptySearch,
				},
			},
		},
		{
			name:       "admin caller, no parent group, search empty, with root-only",
			callerType: "admin",
			svcInput: &GetGroupsInput{
				Search:   &emptySearch,
				RootOnly: true,
			},
			dbInput: &db.GetGroupsInput{
				Filter: &db.GroupFilter{
					Search:   &emptySearch,
					RootOnly: true,
				},
			},
		},
		{
			name:       "admin caller, no parent group, search non-empty, no root-only",
			callerType: "admin",
			svcInput: &GetGroupsInput{
				Search: &nonEmptySearch,
			},
			dbInput: &db.GetGroupsInput{
				Filter: &db.GroupFilter{
					Search: &nonEmptySearch,
				},
			},
		},
		{
			name:       "admin caller, no parent group, search non-empty, with root-only",
			callerType: "admin",
			svcInput: &GetGroupsInput{
				Search:   &nonEmptySearch,
				RootOnly: true,
			},
			dbInput: &db.GetGroupsInput{
				Filter: &db.GroupFilter{
					Search:   &nonEmptySearch,
					RootOnly: true,
				},
			},
		},
		{
			name:       "admin caller, with parent group, search absent/nil, no root-only",
			callerType: "admin",
			svcInput: &GetGroupsInput{
				ParentGroupID: &parentGroupID,
			},
			dbInput: &db.GetGroupsInput{
				Filter: &db.GroupFilter{
					ParentID: &parentGroupID,
				},
			},
		},
		{
			name:       "admin caller, with parent group, search empty, no root-only",
			callerType: "admin",
			svcInput: &GetGroupsInput{
				ParentGroupID: &parentGroupID,
				Search:        &emptySearch,
			},
			dbInput: &db.GetGroupsInput{
				Filter: &db.GroupFilter{
					ParentID: &parentGroupID,
					Search:   &emptySearch,
				},
			},
		},
		{
			name:       "admin caller, with parent group, search non-empty, no root-only",
			callerType: "admin",
			svcInput: &GetGroupsInput{
				ParentGroupID: &parentGroupID,
				Search:        &nonEmptySearch,
			},
			dbInput: &db.GetGroupsInput{
				Filter: &db.GroupFilter{
					ParentID: &parentGroupID,
					Search:   &nonEmptySearch,
				},
			},
		},
		{
			name:       "user member caller, no parent group, search absent/nil, no root-only",
			callerType: "user",
			svcInput:   &GetGroupsInput{
				// everything nil/false
			},
			dbInput: &db.GetGroupsInput{
				Filter: &db.GroupFilter{
					RootNamespaceMemberships: []models.MembershipNamespace{
						{ID: rootNamespaceID, Path: rootNamespacePath},
					},
				},
			},
		},
		{
			name:       "user member caller, no parent group, search absent/nil, with root-only",
			callerType: "user",
			svcInput: &GetGroupsInput{
				RootOnly: true,
			},
			dbInput: &db.GetGroupsInput{
				Filter: &db.GroupFilter{
					RootNamespaceMemberships: []models.MembershipNamespace{{ID: rootNamespaceID, Path: rootNamespacePath}},
					RootOnly:                 true,
				},
			},
		},
		{
			name:       "user member caller, no parent group, search empty, no root-only",
			callerType: "user",
			svcInput: &GetGroupsInput{
				Search: &emptySearch,
			},
			dbInput: &db.GetGroupsInput{
				Filter: &db.GroupFilter{
					RootNamespaceMemberships: []models.MembershipNamespace{
						{ID: rootNamespaceID, Path: rootNamespacePath},
					},
					Search: &emptySearch,
				},
			},
		},
		{
			name:       "user member caller, no parent group, search empty, with root-only",
			callerType: "user",
			svcInput: &GetGroupsInput{
				Search:   &emptySearch,
				RootOnly: true,
			},
			dbInput: &db.GetGroupsInput{
				Filter: &db.GroupFilter{
					Search:                   &emptySearch,
					RootNamespaceMemberships: []models.MembershipNamespace{{ID: rootNamespaceID, Path: rootNamespacePath}},
					RootOnly:                 true,
				},
			},
		},
		{
			name:       "user member caller, no parent group, search non-empty, no root-only",
			callerType: "user",
			svcInput: &GetGroupsInput{
				Search: &nonEmptySearch,
			},
			dbInput: &db.GetGroupsInput{
				Filter: &db.GroupFilter{
					RootNamespaceMemberships: []models.MembershipNamespace{
						{ID: rootNamespaceID, Path: rootNamespacePath},
					},
					Search: &nonEmptySearch,
				},
			},
		},
		{
			name:       "user member caller, no parent group, search non-empty, with root-only",
			callerType: "user",
			svcInput: &GetGroupsInput{
				Search:   &nonEmptySearch,
				RootOnly: true,
			},
			dbInput: &db.GetGroupsInput{
				Filter: &db.GroupFilter{
					Search:                   &nonEmptySearch,
					RootNamespaceMemberships: []models.MembershipNamespace{{ID: rootNamespaceID, Path: rootNamespacePath}},
					RootOnly:                 true,
				},
			},
		},
		{
			name:       "user member caller, with parent group, search absent/nil, no root-only",
			callerType: "user",
			svcInput: &GetGroupsInput{
				ParentGroupID: &parentGroupID,
			},
			dbInput: &db.GetGroupsInput{
				Filter: &db.GroupFilter{
					ParentID: &parentGroupID,
				},
			},
		},
		{
			name:       "user member caller, with parent group, search empty, no root-only",
			callerType: "user",
			svcInput: &GetGroupsInput{
				ParentGroupID: &parentGroupID,
				Search:        &emptySearch,
			},
			dbInput: &db.GetGroupsInput{
				Filter: &db.GroupFilter{
					ParentID: &parentGroupID,
					Search:   &emptySearch,
				},
			},
		},
		{
			name:       "user member caller, with parent group, search non-empty, no root-only",
			callerType: "user",
			svcInput: &GetGroupsInput{
				ParentGroupID: &parentGroupID,
				Search:        &nonEmptySearch,
			},
			dbInput: &db.GetGroupsInput{
				Filter: &db.GroupFilter{
					ParentID: &parentGroupID,
					Search:   &nonEmptySearch,
				},
			},
		},
		{
			name:       "service account member caller, no parent group, search absent/nil, no root-only",
			callerType: "service-account",
			svcInput:   &GetGroupsInput{
				// everything nil/false
			},
			dbInput: &db.GetGroupsInput{
				Filter: &db.GroupFilter{
					RootNamespaceMemberships: []models.MembershipNamespace{
						{ID: rootNamespaceID, Path: rootNamespacePath},
					},
				},
			},
		},
		{
			name:       "service account member caller, no parent group, search absent/nil, with root-only",
			callerType: "service-account",
			svcInput: &GetGroupsInput{
				RootOnly: true,
			},
			dbInput: &db.GetGroupsInput{
				Filter: &db.GroupFilter{
					RootNamespaceMemberships: []models.MembershipNamespace{{ID: rootNamespaceID, Path: rootNamespacePath}},
					RootOnly:                 true,
				},
			},
		},
		{
			name:       "service account member caller, no parent group, search empty, no root-only",
			callerType: "service-account",
			svcInput: &GetGroupsInput{
				Search: &emptySearch,
			},
			dbInput: &db.GetGroupsInput{
				Filter: &db.GroupFilter{
					RootNamespaceMemberships: []models.MembershipNamespace{
						{ID: rootNamespaceID, Path: rootNamespacePath},
					},
					Search: &emptySearch,
				},
			},
		},
		{
			name:       "service account member caller, no parent group, search empty, with root-only",
			callerType: "service-account",
			svcInput: &GetGroupsInput{
				Search:   &emptySearch,
				RootOnly: true,
			},
			dbInput: &db.GetGroupsInput{
				Filter: &db.GroupFilter{
					Search:                   &emptySearch,
					RootNamespaceMemberships: []models.MembershipNamespace{{ID: rootNamespaceID, Path: rootNamespacePath}},
					RootOnly:                 true,
				},
			},
		},
		{
			name:       "service account member caller, no parent group, search non-empty, no root-only",
			callerType: "service-account",
			svcInput: &GetGroupsInput{
				Search: &nonEmptySearch,
			},
			dbInput: &db.GetGroupsInput{
				Filter: &db.GroupFilter{
					RootNamespaceMemberships: []models.MembershipNamespace{
						{ID: rootNamespaceID, Path: rootNamespacePath},
					},
					Search: &nonEmptySearch,
				},
			},
		},
		{
			name:       "service account member caller, no parent group, search non-empty, with root-only",
			callerType: "service-account",
			svcInput: &GetGroupsInput{
				Search:   &nonEmptySearch,
				RootOnly: true,
			},
			dbInput: &db.GetGroupsInput{
				Filter: &db.GroupFilter{
					Search:                   &nonEmptySearch,
					RootNamespaceMemberships: []models.MembershipNamespace{{ID: rootNamespaceID, Path: rootNamespacePath}},
					RootOnly:                 true,
				},
			},
		},
		{
			name:       "service account member caller, with parent group, search absent/nil, no root-only",
			callerType: "service-account",
			svcInput: &GetGroupsInput{
				ParentGroupID: &parentGroupID,
			},
			dbInput: &db.GetGroupsInput{
				Filter: &db.GroupFilter{
					ParentID: &parentGroupID,
				},
			},
		},
		{
			name:       "service account member caller, with parent group, search empty, no root-only",
			callerType: "service-account",
			svcInput: &GetGroupsInput{
				ParentGroupID: &parentGroupID,
				Search:        &emptySearch,
			},
			dbInput: &db.GetGroupsInput{
				Filter: &db.GroupFilter{
					ParentID: &parentGroupID,
					Search:   &emptySearch,
				},
			},
		},
		{
			name:       "service account member caller, with parent group, search non-empty, no root-only",
			callerType: "service-account",
			svcInput: &GetGroupsInput{
				ParentGroupID: &parentGroupID,
				Search:        &nonEmptySearch,
			},
			dbInput: &db.GetGroupsInput{
				Filter: &db.GroupFilter{
					ParentID: &parentGroupID,
					Search:   &nonEmptySearch,
				},
			},
		},
		{
			name:       "user caller with favorites filter",
			callerType: "user",
			svcInput: &GetGroupsInput{
				Favorites: ptr.Bool(true),
			},
			dbInput: &db.GetGroupsInput{
				Filter: &db.GroupFilter{
					RootNamespaceMemberships: []models.MembershipNamespace{
						{ID: rootNamespaceID, Path: rootNamespacePath},
					},
					FavoriteUserID: &userMemberID,
				},
			},
		},
		{
			name:       "negative: service account cannot filter by favorites",
			callerType: "service-account",
			svcInput: &GetGroupsInput{
				Favorites: ptr.Bool(true),
			},
			expectErrorCode: errors.EInvalid,
		},
		{
			name:       "user caller with exclude favorites filter",
			callerType: "user",
			svcInput: &GetGroupsInput{
				ExcludeFavorites: ptr.Bool(true),
			},
			dbInput: &db.GetGroupsInput{
				Filter: &db.GroupFilter{
					RootNamespaceMemberships: []models.MembershipNamespace{
						{ID: rootNamespaceID, Path: rootNamespacePath},
					},
					ExcludeFavoriteUserID: &userMemberID,
				},
			},
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			dbClient := buildDBClientWithMocks(t)

			limiter := limits.NewLimitChecker(dbClient.Client)

			mockAuthorizer := auth.MockAuthorizer{}
			mockAuthorizer.Test(t)

			mockMaintenanceMonitor := maintenance.NewMockMonitor(t)

			mockMaintenanceMonitor.On("InMaintenanceMode", mock.Anything).Return(false, nil).Maybe()

			mockAuthorizer.On("GetRootNamespaces", mock.Anything).Return([]models.MembershipNamespace{
				{ID: rootNamespaceID, Path: rootNamespacePath},
			}, nil).Maybe()

			mockAuthorizer.On("RequireAccess", mock.Anything, mock.Anything, mock.Anything).Return(nil)

			adminUser := &models.User{
				Metadata: models.ResourceMetadata{
					ID: userMemberID,
				},
				Admin:               true,
				AdminModeExpiration: func() *time.Time { t := time.Now().Add(time.Hour); return &t }(),
				Username:            "user1",
			}

			var testCaller auth.Caller
			switch test.callerType {
			case "admin":
				// IsAdminModeActivated re-fetches the user from the DB to verify admin mode.
				dbClient.MockUsers.On("GetUserByID", mock.Anything, userMemberID).Return(adminUser, nil).Maybe()
				testCaller = auth.NewUserCaller(
					adminUser,
					&mockAuthorizer,
					dbClient.Client,
					mockMaintenanceMonitor,
					nil,
				)
			case "user":
				testCaller = auth.NewUserCaller(
					&models.User{
						Metadata: models.ResourceMetadata{
							ID: userMemberID,
						},
						Admin:    false,
						Username: "user1",
					},
					&mockAuthorizer,
					dbClient.Client,
					mockMaintenanceMonitor,
					nil,
				)
			case "service-account":
				testCaller = auth.NewServiceAccountCaller(
					serviceAccountMemberID,
					serviceAccountPath,
					&mockAuthorizer,
					dbClient.Client,
					mockMaintenanceMonitor,
				)
			default:
				assert.Fail(t, "invalid caller type in test")
			}

			// If the service layer sends wrong/unexpected auth values, the last argument will prevent the
			// mocking of the function from taking effect.  Because the mock state is cleared between test
			// cases, an earlier .On(...) won't mask an error by the service layer.
			dbClient.MockGroups.On("GetGroups", mock.Anything, test.dbInput).
				Return(func(_ context.Context, _ *db.GetGroupsInput) *db.GroupsResult {
					return &db.GroupsResult{
						Groups: []models.Group{},
					}
				}, nil,
				)

			logger, _ := logger.NewForTest()
			mockEmailClient := email.NewMockEnqueuer(t)
			mockNotifMgr := namespace.MockNotificationManager{}
			mockNotifMgr.Test(t)
			mockTaskManager := asynctask.MockManager{}
			mockTaskManager.Test(t)
			mockTaskManager.On("StartTask", mock.Anything).Maybe()
			namespaceMembershipService := namespacemembership.NewService(logger, dbClient.Client, mockEmailClient, &mockNotifMgr)
			service := NewService(logger, dbClient.Client, limiter, namespaceMembershipService, nil)

			// Call the service function.
			actualOutput, actualError := service.GetGroups(auth.WithCaller(ctx, testCaller), test.svcInput)
			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(actualError))
			} else if actualError != nil {
				t.Fatal(actualError)
			} else {
				assert.Equal(t, &db.GroupsResult{
					Groups: []models.Group{},
				}, actualOutput)
			}

		})
	}
}

func TestUpdateGroup(t *testing.T) {

	originalGroup := &models.Group{
		Metadata: models.ResourceMetadata{
			ID: testGroupUUID,
		},
		Name:        "group-name",
		ParentID:    testParentGroupUUID,
		FullPath:    "root-group/group-name",
		Description: "This is the old description",
		RunnerTags:  []string{"tag1"},
	}

	updatedGroup := &models.Group{
		Metadata: models.ResourceMetadata{
			ID: testGroupUUID,
		},
		Name:        "group-name",
		ParentID:    testParentGroupUUID,
		FullPath:    "root-group/group-name",
		Description: "This is the new description",
		RunnerTags:  []string{"tag2", "tag3"},
	}

	type testCase struct {
		name            string
		foundGroup      *models.Group
		authError       error
		updateError     error
		expectGroup     *models.Group
		expectErrorCode errors.CodeType
	}

	testCases := []testCase{
		{
			name:        "successfully update a group",
			foundGroup:  originalGroup,
			expectGroup: updatedGroup,
		},
		{
			name:            "group does not exist",
			expectErrorCode: errors.ENotFound,
		},
		{
			name:            "update fails",
			foundGroup:      originalGroup,
			updateError:     errors.New("resource version does not match", errors.WithErrorCode(errors.EOptimisticLock)),
			expectErrorCode: errors.EOptimisticLock,
		},
		{
			name:            "caller does not have permission",
			authError:       errors.New("Forbidden", errors.WithErrorCode(errors.EForbidden)),
			expectErrorCode: errors.EForbidden,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockCaller := auth.NewMockCaller(t)

			mockGroups := db.NewMockGroups(t)
			mockTransactions := db.NewMockTransactions(t)

			mockCaller.On("RequirePermission", mock.Anything, models.UpdateGroupPermission, mock.Anything).
				Return(test.authError)

			mockCaller.On("GetSubject").Return("testsubject").Maybe()

			// A mock caller can't be recorded as an audit actor.
			mockTransactions.On("BeginTx", mock.Anything).
				Return(auth.WithCaller(ctx, &auth.SystemCaller{}), nil).Maybe()
			mockTransactions.On("RollbackTx", mock.Anything).
				Return(nil).Maybe()
			mockTransactions.On("CommitTx", mock.Anything).
				Return(nil).Maybe()

			mockGroups.On("GetGroupByID", mock.Anything, testGroupUUID).
				Return(test.foundGroup, nil).Maybe()

			mockGroups.On("UpdateGroup", mock.Anything, updatedGroup).
				Return(updatedGroup, test.updateError).Maybe()

			dbClient := &db.Client{
				Groups:       mockGroups,
				Transactions: mockTransactions,
			}
			recorder := audittest.Stub(t, dbClient)

			logger, _ := logger.NewForTest()
			service := &service{
				dbClient: dbClient,
				logger:   logger,
			}

			actualUpdated, err := service.UpdateGroup(auth.WithCaller(ctx, mockCaller), updatedGroup)
			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			assert.Equal(t, updatedGroup, actualUpdated)

			event := recorder.Event(audit.ActionGroupUpdate)
			require.NotNil(t, event)
			assert.JSONEq(t, `{"changed_fields":["description","runner_tags"],"runner_tags":["tag2","tag3"],`+
				`"drift_detection_enabled":null,"provider_mirror_enabled":null,"output_visibility":null,"dependency_lock_file_precedence":null}`, string(event.Details))
		})
	}
}

func TestMigrateGroup(t *testing.T) {
	testGroupID := testGroupUUID
	testGroupName := "test-group-name"
	oldParentID := testParentGroupUUID
	testGroupOldPath := "old-parent-path/" + testGroupName

	testGroup := models.Group{
		Metadata: models.ResourceMetadata{ID: testGroupID},
		Name:     testGroupName,
		ParentID: oldParentID,
		FullPath: testGroupOldPath,
	}

	// The same group as a root, which owns an open audit log.
	testRootGroup := models.Group{
		Metadata: models.ResourceMetadata{ID: testGroupID},
		Name:     testGroupName,
		FullPath: testGroupName,
	}

	newParentID := testNewParentUUID
	newParentName := "new-parent-name"
	newParentPath := "new-grandparent-name/" + newParentName

	// The new parent is in another tenant than the group's old parent.
	testNewParent := models.Group{
		Metadata: models.ResourceMetadata{ID: newParentID},
		Name:     newParentName,
		ParentID: "new-grandparent-id",
		FullPath: newParentPath,
	}

	sameTenantParentID := "0193a1b2-0000-7000-8000-000000000005"
	sameTenantParent := models.Group{
		Metadata: models.ResourceMetadata{ID: sameTenantParentID},
		Name:     "sibling",
		ParentID: "old-grandparent-id",
		FullPath: "old-parent-path/sibling",
	}

	loopParentID := "loop-parent-id"
	loopParentName := "loop-parent-name"
	loopParentPath := testGroupOldPath + "/something/" + loopParentName

	loopParent := models.Group{
		Metadata: models.ResourceMetadata{ID: loopParentID},
		Name:     loopParentName,
		FullPath: loopParentPath,
	}

	// Test cases
	tests := []struct {
		newParentID              *string
		expectGroup              *models.Group
		name                     string
		expectErrorCode          errors.CodeType
		inputGroup               models.Group
		limit                    int // same for both siblings and depth
		newParentChildren        int32
		injectChildDepth         int // set to -1 to NOT do a mock.On GetChildDepth
		exceedsDepthFromRoot     bool
		exceedsChildDepth        bool
		isUserAdmin              bool
		isGroupOwner             bool
		isCallerDeployerOfParent bool
		isCallerOwnerOfParent    bool
		// expectAuditLogChange is the change the move makes to the group's audit logs, in the migration's
		// transaction: auditLogOpened for a subgroup that becomes a root, auditLogClosed for a root moved under a
		// group. Any other move, and any move that fails before its transaction, must not touch a log.
		expectAuditLogChange auditLogChange
		// auditLogErr fails the audit log change, which must fail the move.
		auditLogErr error
		// expectActions are the audit events a successful move records, in order.
		expectActions []audit.Action
	}{
		{
			name:                 "successful move to root",
			inputGroup:           testGroup,
			newParentID:          nil,
			isUserAdmin:          true,
			isGroupOwner:         true,
			injectChildDepth:     4,
			expectAuditLogChange: auditLogOpened,
			expectGroup: &models.Group{
				Metadata: models.ResourceMetadata{ID: testGroupID},
				Name:     testGroupName,
				ParentID: "",
				FullPath: testGroupName,
			},
			expectActions: []audit.Action{audit.ActionGroupMigratedOut, audit.ActionGroupMigratedIn},
		},
		{
			name:                     "successful move within the tenant",
			inputGroup:               testGroup,
			newParentID:              &sameTenantParentID,
			isGroupOwner:             true,
			isCallerDeployerOfParent: true,
			isCallerOwnerOfParent:    true,
			limit:                    5,
			newParentChildren:        5,
			injectChildDepth:         2,
			expectGroup: &models.Group{
				Metadata: models.ResourceMetadata{ID: testGroupID},
				Name:     testGroupName,
				ParentID: sameTenantParentID,
				FullPath: sameTenantParent.FullPath + "/" + testGroupName,
			},
			expectActions: []audit.Action{audit.ActionGroupMigrate},
		},
		{
			name:                     "successful move to another tenant",
			inputGroup:               testGroup,
			newParentID:              &newParentID,
			isGroupOwner:             true,
			isCallerDeployerOfParent: true,
			isCallerOwnerOfParent:    true,
			limit:                    5,
			newParentChildren:        5,
			injectChildDepth:         2, // new grandparent, new parent, nomad, two levels of descendants
			// A subgroup moved under another group, in its tenant or another, keeps every log as it is.
			expectGroup: &models.Group{
				Metadata: models.ResourceMetadata{ID: testGroupID},
				Name:     testGroupName,
				ParentID: newParentID,
				FullPath: newParentPath + "/" + testGroupName,
			},
			expectActions: []audit.Action{audit.ActionGroupMigratedOut, audit.ActionGroupMigratedIn},
		},
		{
			name:                     "successful move of a root under a group",
			inputGroup:               testRootGroup,
			newParentID:              &newParentID,
			isGroupOwner:             true,
			isCallerDeployerOfParent: true,
			isCallerOwnerOfParent:    true,
			limit:                    5,
			newParentChildren:        5,
			injectChildDepth:         2,
			expectAuditLogChange:     auditLogClosed,
			expectGroup: &models.Group{
				Metadata: models.ResourceMetadata{ID: testGroupID},
				Name:     testGroupName,
				ParentID: newParentID,
				FullPath: newParentPath + "/" + testGroupName,
			},
			// The root's log ends with its migrated_out and audit_log.closed, written before the move.
			expectActions: []audit.Action{audit.ActionGroupMigratedOut, audit.ActionAuditLogClosed, audit.ActionGroupMigratedIn},
		},
		{
			// The log is closed before the move, so the move stops before it runs.
			name:                     "a failure to close the root's audit log fails the move",
			inputGroup:               testRootGroup,
			newParentID:              &newParentID,
			isGroupOwner:             true,
			isCallerDeployerOfParent: true,
			isCallerOwnerOfParent:    true,
			injectChildDepth:         2,
			expectAuditLogChange:     auditLogClosed,
			auditLogErr:              errors.New("database unavailable", errors.WithErrorCode(errors.EInternal)),
			expectGroup: &models.Group{
				Metadata: models.ResourceMetadata{ID: testGroupID},
				Name:     testGroupName,
				ParentID: newParentID,
				FullPath: newParentPath + "/" + testGroupName,
			},
			expectErrorCode: errors.EInternal,
		},
		{
			name:                 "a failure to open the new root's audit log fails the move",
			inputGroup:           testGroup,
			newParentID:          nil,
			isUserAdmin:          true,
			isGroupOwner:         true,
			injectChildDepth:     4,
			expectAuditLogChange: auditLogOpened,
			auditLogErr:          errors.New("database unavailable", errors.WithErrorCode(errors.EInternal)),
			expectGroup: &models.Group{
				Metadata: models.ResourceMetadata{ID: testGroupID},
				Name:     testGroupName,
				ParentID: "",
				FullPath: testGroupName,
			},
			expectErrorCode: errors.EInternal,
		},
		{
			name:             "a root can't be moved to the top level",
			inputGroup:       testRootGroup,
			newParentID:      nil,
			isUserAdmin:      true,
			isGroupOwner:     true,
			injectChildDepth: -1,
			expectErrorCode:  errors.EInvalid,
		},
		{
			name:             "caller is not owner of group to be moved",
			inputGroup:       testGroup,
			newParentID:      nil,
			isGroupOwner:     false,
			injectChildDepth: -1,
			expectErrorCode:  errors.EForbidden,
		},
		{
			name:                     "new parent group is the same as the group to be moved",
			inputGroup:               testGroup,
			newParentID:              &testGroupID,
			isGroupOwner:             true,
			isCallerDeployerOfParent: true,
			isCallerOwnerOfParent:    true,
			injectChildDepth:         -1,
			expectErrorCode:          errors.EInvalid,
		},
		{
			name:                     "new parent group is descendant of group to be moved",
			inputGroup:               testGroup,
			newParentID:              &loopParentID,
			isGroupOwner:             true,
			isCallerDeployerOfParent: true,
			isCallerOwnerOfParent:    true,
			injectChildDepth:         -1,
			expectErrorCode:          errors.EInvalid,
		},
		{
			name:                     "caller is not deployer (or better) of new parent group",
			inputGroup:               testGroup,
			newParentID:              &newParentID,
			isGroupOwner:             true,
			isCallerDeployerOfParent: false,
			injectChildDepth:         -1,
			expectErrorCode:          errors.EForbidden,
		},
		{
			// Migrating a subtree in introduces principals the destination's administrator never
			// approved and changes path-derived output visibility, so it requires the permission that
			// governs conferring access at the destination.
			name:                     "caller cannot create namespace memberships in new parent group",
			inputGroup:               testGroup,
			newParentID:              &newParentID,
			isGroupOwner:             true,
			isCallerDeployerOfParent: true,
			isCallerOwnerOfParent:    false,
			injectChildDepth:         -1,
			expectErrorCode:          errors.EForbidden,
		},
		{
			name:             "caller is not admin but tried to move group to root",
			inputGroup:       testGroup,
			newParentID:      nil,
			isGroupOwner:     true,
			injectChildDepth: -1,
			expectErrorCode:  errors.EForbidden,
		},
		{
			name:                     "exceeds limit on subgroups within direct parent",
			inputGroup:               testGroup,
			newParentID:              &newParentID,
			isGroupOwner:             true,
			isCallerDeployerOfParent: true,
			isCallerOwnerOfParent:    true,
			limit:                    5,
			newParentChildren:        6,
			injectChildDepth:         1,
			expectGroup: &models.Group{ // to avoid GetDepth seeing a nil group
				Metadata: models.ResourceMetadata{ID: testGroupID},
				Name:     testGroupName,
				ParentID: "",
				FullPath: testGroupName,
			},
			expectErrorCode: errors.EInvalid,
		},
		{
			name:                     "exceeds limit on depth due to ancestors",
			inputGroup:               testGroup,
			newParentID:              &newParentID,
			isGroupOwner:             true,
			isCallerDeployerOfParent: true,
			isCallerOwnerOfParent:    true,
			limit:                    5,
			newParentChildren:        5,
			injectChildDepth:         1, // the group and one child level
			exceedsDepthFromRoot:     true,
			expectGroup: &models.Group{ // to avoid GetDepth seeing a nil group
				Metadata: models.ResourceMetadata{ID: testGroupID},
				Name:     testGroupName,
				FullPath: "a/b/c/d/e", // just exceeds depth limit: 5 + 2 - 1
			},
			expectErrorCode: errors.EInvalid,
		},
		{
			name:                     "exceeds limit on depth due to descendants",
			inputGroup:               testGroup,
			newParentID:              &newParentID,
			isGroupOwner:             true,
			isCallerDeployerOfParent: true,
			isCallerOwnerOfParent:    true,
			limit:                    5,
			newParentChildren:        5,
			injectChildDepth:         4, // just exceeds limit: 2 + 4
			exceedsChildDepth:        true,
			expectGroup: &models.Group{ // to avoid GetDepth seeing a nil group
				Metadata: models.ResourceMetadata{ID: testGroupID},
				Name:     testGroupName,
				FullPath: "a/b",
			},
			expectErrorCode: errors.EInvalid,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			var groupAccessError, parentAccessError, parentMembershipAccessError error
			if !test.isGroupOwner {
				groupAccessError = errors.New("test user is not owner of group being moved", errors.WithErrorCode(errors.EForbidden))
			}
			if !test.isCallerDeployerOfParent {
				parentAccessError = errors.New("test user is not deployer of new parent", errors.WithErrorCode(errors.EForbidden))
			}
			if !test.isCallerOwnerOfParent {
				parentMembershipAccessError = errors.New("test user cannot create namespace memberships in new parent", errors.WithErrorCode(errors.EForbidden))
			}

			mockAuthorizer := auth.MockAuthorizer{}
			mockAuthorizer.Test(t)

			mockResourceLimits := db.NewMockResourceLimits(t)

			perms := []models.Permission{models.DeleteGroupPermission}
			mockAuthorizer.On("RequireAccess", mock.Anything, perms, mock.Anything).Return(groupAccessError)

			mockAuthorizer.On("RequireAccess", mock.Anything, perms, mock.Anything).Return(nil)

			perms = []models.Permission{models.CreateGroupPermission}
			mockAuthorizer.On("RequireAccess", mock.Anything, perms, mock.Anything).Return(parentAccessError)

			perms = []models.Permission{models.CreateNamespaceMembershipPermission}
			mockAuthorizer.On("RequireAccess", mock.Anything, perms, mock.Anything).Return(parentMembershipAccessError)

			mockGroups := db.MockGroups{}
			mockGroups.Test(t)

			parents := map[string]*models.Group{
				newParentID:        &testNewParent,
				sameTenantParentID: &sameTenantParent,
				loopParentID:       &loopParent,
			}

			mockGroups.On("GetGroupByID", mock.Anything, test.inputGroup.Metadata.ID).Return(&test.inputGroup, nil)
			for id, parent := range parents {
				mockGroups.On("GetGroupByID", mock.Anything, id).Return(parent, nil)
			}

			if test.injectChildDepth >= 0 {
				mockGroups.On("GetChildDepth", mock.Anything, mock.Anything).Return(test.injectChildDepth, nil)
			}

			var newParent *models.Group
			if test.newParentID != nil {
				newParent = parents[*test.newParentID]

				// called from inside checkParentSubgroupLimit
				mockGroups.On("GetGroups", mock.Anything, mock.Anything).Return(
					&db.GroupsResult{
						PageInfo: &pagination.PageInfo{
							TotalCount: pagination.StaticCount(test.newParentChildren),
						},
					}, nil)

				if test.limit > 0 {
					mockResourceLimits.On("GetResourceLimit", mock.Anything, mock.Anything).
						Return(&models.ResourceLimit{Value: test.limit}, nil)
				}

				// called from inside getChildDepth
				mockGroups.On("GetGroups", mock.Anything, &db.GetGroupsInput{
					Filter: &db.GroupFilter{
						ParentID: &testGroupID,
					},
				}).Return(&db.GroupsResult{Groups: []models.Group{}}, nil)
			}

			mockGroups.On("MigrateGroup", mock.Anything, &test.inputGroup, newParent).Return(test.expectGroup, nil)

			mockTransactions := db.MockTransactions{}
			mockTransactions.Test(t)

			mockTransactions.On("RollbackTx", mock.Anything).Return(nil)
			mockTransactions.On("CommitTx", mock.Anything).Return(nil)

			mockMaintenanceMonitor := maintenance.NewMockMonitor(t)

			mockMaintenanceMonitor.On("InMaintenanceMode", mock.Anything).Return(false, nil).Maybe()

			mockUsers := db.NewMockUsers(t)

			callerUser := &models.User{
				Metadata: models.ResourceMetadata{
					ID: testGroupCreatorUserID,
				},
				Admin: test.isUserAdmin,
				AdminModeExpiration: func() *time.Time {
					if test.isUserAdmin {
						t := time.Now().Add(time.Hour)
						return &t
					}
					return nil
				}(),
				Username: "user1",
			}

			mockUsers.On("GetUserByID", mock.Anything, callerUser.Metadata.ID).Return(callerUser, nil).Maybe()

			// A subgroup moved to the top level gets a new audit log; a root moved under a group closes its log.
			// The mock fails the test on any call that isn't expected, and on an expected one that isn't made.
			mockAuditLogs := db.NewMockAuditLogs(t)
			switch test.expectAuditLogChange {
			case auditLogOpened:
				var created *models.AuditLog
				if test.auditLogErr == nil {
					created = &models.AuditLog{}
				}
				mockAuditLogs.On("CreateAuditLog", mock.Anything, test.inputGroup.Metadata.ID).Return(created, test.auditLogErr).Once()
			case auditLogClosed:
				mockAuditLogs.On("GetAuditLogForRoot", mock.Anything, &test.inputGroup.Metadata.ID).
					Return(&models.AuditLog{Metadata: models.ResourceMetadata{ID: testAuditLogUUID}}, nil).Once()
				mockAuditLogs.On("CloseAuditLog", mock.Anything, test.inputGroup.Metadata.ID).Return(test.auditLogErr).Once()
			}

			dbClient := db.Client{
				Groups:         &mockGroups,
				Transactions:   &mockTransactions,
				ResourceLimits: mockResourceLimits,
				Users:          mockUsers,
				AuditLogs:      mockAuditLogs,
			}
			recorder := audittest.Stub(t, &dbClient)

			limiter := limits.NewLimitChecker(&dbClient)

			testCaller := auth.NewUserCaller(
				callerUser,
				&mockAuthorizer,
				&dbClient,
				mockMaintenanceMonitor,
				nil,
			)

			mockTransactions.On("BeginTx", mock.Anything).Return(auth.WithCaller(ctx, testCaller), nil)

			logger, _ := logger.NewForTest()
			service := NewService(logger, &dbClient, limiter, nil, nil)

			migrated, err := service.MigrateGroup(auth.WithCaller(ctx, testCaller),
				test.inputGroup.Metadata.ID, test.newParentID)
			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				if test.auditLogErr != nil {
					mockTransactions.AssertNotCalled(t, "CommitTx", mock.Anything)
				}
			} else if err != nil {
				t.Fatal(err)
			} else {
				assert.Equal(t, test.expectGroup, migrated)
				assert.Equal(t, test.expectActions, recorder.Actions())

				// Every move writes the one MIGRATE activity event it wrote before, in the group's new namespace.
				activityEvents := recorder.ActivityEvents()
				require.Len(t, activityEvents, 1)
				assert.Equal(t, models.ActionMigrate, activityEvents[0].Action)
				assert.Equal(t, test.expectGroup.FullPath, *activityEvents[0].NamespacePath)
				assert.JSONEq(t, `{"previousGroupPath":"`+test.inputGroup.FullPath+`"}`, string(activityEvents[0].Payload))

				if out := recorder.Event(audit.ActionGroupMigratedOut); out != nil {
					assert.Equal(t, test.inputGroup.FullPath, out.NamespacePathSnapshot)
					in := recorder.Event(audit.ActionGroupMigratedIn)
					require.NotNil(t, in)
					assert.Equal(t, test.expectGroup.FullPath, in.NamespacePathSnapshot)

					var outDetails, inDetails audit.MoveDetails
					require.NoError(t, json.Unmarshal(out.Details, &outDetails))
					require.NoError(t, json.Unmarshal(in.Details, &inDetails))
					assert.NotEmpty(t, outDetails.MigrationID)
					assert.Equal(t, outDetails.MigrationID, inDetails.MigrationID)
					assert.Equal(t, test.inputGroup.GetParentPath(), inDetails.Previous.ParentPath)
					assert.Equal(t, test.expectGroup.ParentID, inDetails.ParentID)

					if closed := recorder.Event(audit.ActionAuditLogClosed); closed != nil {
						var closedDetails audit.LogClosedDetails
						require.NoError(t, json.Unmarshal(closed.Details, &closedDetails))
						assert.Equal(t, audit.LogClosedReasonRootDemoted, closedDetails.Reason)
						assert.Equal(t, outDetails.MigrationID, closedDetails.MigrationID)
					}
				}
			}
		})
	}
}

// auditLogChange is a change a group migration makes to the group's audit logs.
type auditLogChange int

const (
	auditLogUnchanged auditLogChange = iota
	auditLogOpened
	auditLogClosed
)

func TestGetDriftDetectionEnabledSetting(t *testing.T) {
	group := models.Group{
		Metadata: models.ResourceMetadata{ID: "group-1"},
	}
	// Test cases
	tests := []struct {
		expectSetting *namespace.DriftDetectionEnabledSetting
		name          string
		authError     error
		expectErrCode errors.CodeType
	}{
		{
			name: "get setting",
			expectSetting: &namespace.DriftDetectionEnabledSetting{
				Value: true,
			},
		},
		{
			name:          "unauthorized",
			authError:     errors.New("Unauthorized", errors.WithErrorCode(errors.EForbidden)),
			expectErrCode: errors.EForbidden,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockCaller := auth.NewMockCaller(t)
			mockInheritedSettingsResolver := namespace.NewMockInheritedSettingResolver(t)
			testLogger, _ := logger.NewForTest()

			mockCaller.On("RequirePermission", mock.Anything, models.ViewGroupPermission, mock.Anything).Return(test.authError)

			mockInheritedSettingsResolver.On("GetDriftDetectionEnabled", mock.Anything, &group).Return(test.expectSetting, nil).Maybe()

			service := NewService(testLogger, nil, nil, nil, mockInheritedSettingsResolver)

			setting, err := service.GetDriftDetectionEnabledSetting(auth.WithCaller(ctx, mockCaller), &group)

			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err))
				return
			}

			require.NoError(t, err)

			assert.Equal(t, test.expectSetting, setting)
		})
	}
}

func TestGetProviderMirrorEnabledSetting(t *testing.T) {
	group := models.Group{
		FullPath: "group1",
	}

	tests := []struct {
		name          string
		expectSetting *namespace.ProviderMirrorEnabledSetting
		authError     error
		expectErrCode errors.CodeType
	}{
		{
			name: "get setting",
			expectSetting: &namespace.ProviderMirrorEnabledSetting{
				Value: true,
			},
		},
		{
			name:          "unauthorized",
			authError:     errors.New("Unauthorized", errors.WithErrorCode(errors.EForbidden)),
			expectErrCode: errors.EForbidden,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockCaller := auth.NewMockCaller(t)
			mockInheritedSettingsResolver := namespace.NewMockInheritedSettingResolver(t)
			testLogger, _ := logger.NewForTest()

			mockCaller.On("RequirePermission", mock.Anything, models.ViewGroupPermission, mock.Anything).Return(test.authError)

			mockInheritedSettingsResolver.On("GetProviderMirrorEnabled", mock.Anything, &group).Return(test.expectSetting, nil).Maybe()

			service := NewService(testLogger, nil, nil, nil, mockInheritedSettingsResolver)

			setting, err := service.GetProviderMirrorEnabledSetting(auth.WithCaller(ctx, mockCaller), &group)

			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err))
				return
			}

			require.NoError(t, err)

			assert.Equal(t, test.expectSetting, setting)
		})
	}
}

func TestDeleteGroup(t *testing.T) {
	rootGroup := &models.Group{
		Metadata: models.ResourceMetadata{ID: testGroupUUID},
		Name:     "group-1",
		FullPath: "group-1",
	}

	subgroup := &models.Group{
		Metadata: models.ResourceMetadata{ID: testGroupUUID},
		Name:     "group-2",
		ParentID: testParentGroupUUID,
		FullPath: "group-1/group-2",
	}

	type testCase struct {
		authError       error
		group           *models.Group
		name            string
		expectErrorCode errors.CodeType
		expectActions   []audit.Action
	}

	// Both groups are deleted with force so the subgroup/workspace checks are skipped.
	testCases := []testCase{
		{
			name:            "subject is not authorized",
			group:           rootGroup,
			authError:       errors.New("Forbidden", errors.WithErrorCode(errors.EForbidden)),
			expectErrorCode: errors.EForbidden,
		},
		{
			// The root's log is closed with audit_log.closed, and its delete goes to the system log.
			name:          "delete a root group",
			group:         rootGroup,
			expectActions: []audit.Action{audit.ActionAuditLogClosed, audit.ActionGroupDelete},
		},
		{
			name:          "delete a subgroup",
			group:         subgroup,
			expectActions: []audit.Action{audit.ActionGroupDelete},
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockCaller := auth.NewMockCaller(t)
			mockCaller.On("RequirePermission", mock.Anything, models.DeleteGroupPermission, mock.Anything).Return(test.authError)

			mockTransactions := db.NewMockTransactions(t)
			mockGroups := db.NewMockGroups(t)
			mockAuditLogs := db.NewMockAuditLogs(t)

			dbClient := &db.Client{
				Transactions: mockTransactions,
				Groups:       mockGroups,
				AuditLogs:    mockAuditLogs,
			}
			recorder := audittest.Stub(t, dbClient)

			if test.authError == nil {
				// A user in the transaction, so the activity event is written.
				userCaller := auth.NewUserCaller(&models.User{Metadata: models.ResourceMetadata{ID: testGroupCreatorUserID}}, nil, nil, nil, nil)
				mockTransactions.On("BeginTx", mock.Anything).Return(auth.WithCaller(ctx, userCaller), nil)
				mockTransactions.On("RollbackTx", mock.Anything).Return(nil)
				mockTransactions.On("CommitTx", mock.Anything).Return(nil)

				// The events are written while the group still exists.
				mockGroups.On("DeleteGroup", mock.Anything, test.group).Return(nil).Run(func(mock.Arguments) {
					assert.Equal(t, test.expectActions, recorder.Actions())
				})

				if test.group.ParentID == "" {
					// Deleting a root closes its audit log in the same transaction.
					mockAuditLogs.On("GetAuditLogForRoot", mock.Anything, &test.group.Metadata.ID).
						Return(&models.AuditLog{Metadata: models.ResourceMetadata{ID: testAuditLogUUID}}, nil)
					mockAuditLogs.On("CloseAuditLog", mock.Anything, test.group.Metadata.ID).Return(nil)
				}
			}

			logger, _ := logger.NewForTest()
			service := &service{
				dbClient: dbClient,
				logger:   logger,
			}

			err := service.DeleteGroup(auth.WithCaller(ctx, mockCaller), &DeleteGroupInput{
				Group: test.group,
				Force: true,
			})

			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				assert.Empty(t, recorder.Actions())
				return
			}

			require.NoError(t, err)
			assert.Equal(t, test.expectActions, recorder.Actions())

			deleteEvent := recorder.Event(audit.ActionGroupDelete)
			require.NotNil(t, deleteEvent)
			activityEvents := recorder.ActivityEvents()

			if test.group.ParentID == "" {
				assert.Empty(t, deleteEvent.NamespacePathSnapshot, "a root's delete goes to the system log")
				assert.JSONEq(t, `{"force":true,"closed_log_id":"`+testAuditLogUUID+`"}`, string(deleteEvent.Details))
				assert.Empty(t, activityEvents)
				return
			}

			assert.Equal(t, "group-1", deleteEvent.NamespacePathSnapshot)
			assert.JSONEq(t, `{"force":true}`, string(deleteEvent.Details))
			require.Len(t, activityEvents, 1)
			assert.Equal(t, models.ActionDeleteChildResource, activityEvents[0].Action)
			assert.Equal(t, models.TargetGroup, activityEvents[0].TargetType)
			assert.Equal(t, testParentGroupUUID, activityEvents[0].TargetID)
			assert.Equal(t, "group-1", *activityEvents[0].NamespacePath)
			assert.JSONEq(t, `{"name":"group-2","id":"`+testGroupUUID+`","type":"GROUP"}`, string(activityEvents[0].Payload))
		})
	}
}

func TestGetOutputVisibilitySetting(t *testing.T) {
	group := models.Group{
		FullPath: "group1",
	}

	tests := []struct {
		name          string
		expectSetting *namespace.OutputVisibilitySetting
		authError     error
		expectErrCode errors.CodeType
	}{
		{
			name: "get setting",
			expectSetting: &namespace.OutputVisibilitySetting{
				Value: models.OutputVisibilityDirectGroupOnly,
			},
		},
		{
			name:          "unauthorized",
			authError:     errors.New("Unauthorized", errors.WithErrorCode(errors.EForbidden)),
			expectErrCode: errors.EForbidden,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockCaller := auth.NewMockCaller(t)
			mockInheritedSettingsResolver := namespace.NewMockInheritedSettingResolver(t)
			testLogger, _ := logger.NewForTest()

			mockCaller.On("RequirePermission", mock.Anything, models.ViewGroupPermission, mock.Anything).Return(test.authError)

			mockInheritedSettingsResolver.On("GetOutputVisibility", mock.Anything, &group).Return(test.expectSetting, nil).Maybe()

			service := NewService(testLogger, nil, nil, nil, mockInheritedSettingsResolver)

			setting, err := service.GetOutputVisibilitySetting(auth.WithCaller(ctx, mockCaller), &group)

			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err))
				return
			}

			require.NoError(t, err)

			assert.Equal(t, test.expectSetting, setting)
		})
	}
}

// A caller who owns the group being moved gets the caller's denial for a missing destination and for
// an existing one it cannot create groups in, so the response says nothing about the destination.
func TestMigrateGroupDestinationMissingMatchesDenied(t *testing.T) {
	const (
		groupID       = "group-1"
		newParentID   = "group-2"
		currentParent = "group-3"
	)

	source := &models.Group{Metadata: models.ResourceMetadata{ID: groupID}, ParentID: currentParent, FullPath: "root/source"}

	tests := []struct {
		name   string
		parent *models.Group
	}{
		{
			name:   "destination is an unrelated group",
			parent: &models.Group{Metadata: models.ResourceMetadata{ID: newParentID}, FullPath: "other/destination"},
		},
		{
			name:   "destination is the current parent",
			parent: &models.Group{Metadata: models.ResourceMetadata{ID: currentParent}, FullPath: "root"},
		},
		{
			name:   "destination is a descendant of the group",
			parent: &models.Group{Metadata: models.ResourceMetadata{ID: newParentID}, FullPath: "root/source/child"},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			run := func(destinationExists bool) error {
				mockGroups := db.NewMockGroups(t)
				mockAuthorizer := auth.NewMockAuthorizer(t)
				mockMonitor := maintenance.NewMockMonitor(t)

				mockMonitor.On("InMaintenanceMode", mock.Anything).Return(false, nil).Maybe()

				mockGroups.On("GetGroupByID", mock.Anything, groupID).Return(source, nil)

				var destination *models.Group
				if destinationExists {
					destination = test.parent
				}
				mockGroups.On("GetGroupByID", mock.Anything, newParentID).Return(destination, nil)

				caller := auth.NewUserCaller(&models.User{Username: "source-owner"}, mockAuthorizer, nil, mockMonitor, nil)
				denied := caller.UnauthorizedError(t.Context(), false)

				mockAuthorizer.On("RequireAccess", mock.Anything, []models.Permission{models.DeleteGroupPermission}, mock.Anything).Return(nil)
				mockAuthorizer.On("RequireAccess", mock.Anything, []models.Permission{models.CreateGroupPermission}, mock.Anything).Return(denied).Maybe()

				logger, _ := logger.NewForTest()
				svc := &service{dbClient: &db.Client{Groups: mockGroups}, logger: logger}

				_, err := svc.MigrateGroup(auth.WithCaller(t.Context(), caller), groupID, ptr.String(newParentID))

				return err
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
