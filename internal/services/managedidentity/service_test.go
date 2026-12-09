package managedidentity

import (
	"context"
	"strings"
	"testing"

	"github.com/aws/smithy-go/ptr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit/audittest"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/limits"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/maintenance"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models/types"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/namespace/utils"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/workspace"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/pagination"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

// Audit event targets must be record IDs, so the IDs the tests' events record are UUIDs.
const (
	testManagedIdentityID       = "0193a1b2-0000-7000-8000-000000000001"
	testWorkspaceID             = "0193a1b2-0000-7000-8000-000000000002"
	testNewAliasID              = "0193a1b2-0000-7000-8000-000000000003"
	testAliasID                 = "0193a1b2-0000-7000-8000-000000000004"
	testSourceManagedIdentityID = "0193a1b2-0000-7000-8000-000000000005"
	testAccessRuleID            = "0193a1b2-0000-7000-8000-000000000006"
	testJobID                   = "0193a1b2-0000-7000-8000-000000000007"
	testMovedManagedIdentityID  = "0193a1b2-0000-7000-8000-000000000008"
)

// testUserCaller is the caller the tests' transactions run as: audit events can't record a mock caller, and a
// user caller also writes the activity event.
func testUserCaller() *auth.UserCaller {
	return auth.NewUserCaller(&models.User{
		Metadata: models.ResourceMetadata{ID: "0193a1b2-0000-7000-8000-0000000000aa"},
		Username: "test-user",
		Email:    "test-user@example.com",
	}, nil, nil, nil, nil)
}

// requireActivityEvent asserts that the one activity event written is the expected feed item.
func requireActivityEvent(t *testing.T, rec *audittest.Recorder, expect *models.ActivityEvent) {
	t.Helper()
	events := rec.ActivityEvents()
	require.Len(t, events, 1)
	assert.Equal(t, expect.Action, events[0].Action)
	assert.Equal(t, expect.TargetType, events[0].TargetType)
	assert.Equal(t, expect.TargetID, events[0].TargetID)
	assert.Equal(t, expect.NamespacePath, events[0].NamespacePath)
	if expect.Payload == nil {
		assert.Nil(t, events[0].Payload)
	} else {
		assert.JSONEq(t, string(expect.Payload), string(events[0].Payload))
	}
}

func TestGetManagedIdentities(t *testing.T) {
	nonExistentID := "does_not_exist"
	idOfManagedIdentity := "101"
	sampleManagedIdentity := models.ManagedIdentity{
		Metadata: models.ResourceMetadata{ID: idOfManagedIdentity},
		Name:     "a-sample-managed-identity",
	}

	sampleResult := &db.ManagedIdentitiesResult{
		PageInfo: &pagination.PageInfo{
			Cursor: func(_ pagination.CursorPaginatable) (*string, error) {
				return nil, nil
			},
			TotalCount:      pagination.StaticCount(1),
			HasNextPage:     false,
			HasPreviousPage: false,
		},
		ManagedIdentities: []models.ManagedIdentity{
			sampleManagedIdentity,
		},
	}

	type testCase struct {
		authError        error
		input            *GetManagedIdentitiesInput
		dbInput          *db.GetManagedIdentitiesInput
		expectByIDResult *models.ManagedIdentity
		expectByIDError  error
		expectResult     *db.ManagedIdentitiesResult
		expectErrorCode  errors.CodeType
		name             string
	}

	testCases := []testCase{
		{
			name: "positive: mostly empty input",
			input: &GetManagedIdentitiesInput{
				NamespacePath: "a-namespace",
			},
			dbInput: &db.GetManagedIdentitiesInput{
				Filter: &db.ManagedIdentityFilter{
					NamespacePaths: []string{"a-namespace"},
				},
			},
			expectResult: sampleResult,
		},
		{
			name: "positive: mostly empty input with include inherited",
			input: &GetManagedIdentitiesInput{
				NamespacePath:    "a-namespace/a-workspace",
				IncludeInherited: true,
			},
			dbInput: &db.GetManagedIdentitiesInput{
				Filter: &db.ManagedIdentityFilter{
					NamespacePaths: []string{"a-namespace/a-workspace", "a-namespace"},
				},
			},
			expectResult: sampleResult,
		},
		{
			name: "positive: input with search field populated",
			input: &GetManagedIdentitiesInput{
				NamespacePath:    "a-namespace/a-workspace",
				IncludeInherited: true,
				Search:           ptr.String("a-sample"),
			},
			dbInput: &db.GetManagedIdentitiesInput{
				Filter: &db.ManagedIdentityFilter{
					NamespacePaths: []string{"a-namespace/a-workspace", "a-namespace"},
					Search:         ptr.String("a-sample"),
				},
			},
			expectResult: sampleResult,
		},
		{
			name: "negative: subject does not have viewer access to namespace",
			input: &GetManagedIdentitiesInput{
				NamespacePath: "a-namespace/a-workspace",
			},
			authError:       errors.New("Forbidden", errors.WithErrorCode(errors.EForbidden)),
			expectErrorCode: errors.EForbidden,
		},
		{
			name: "positive: input with alias source id",
			input: &GetManagedIdentitiesInput{
				AliasSourceID: &idOfManagedIdentity,
			},
			dbInput: &db.GetManagedIdentitiesInput{
				Filter: &db.ManagedIdentityFilter{
					AliasSourceID: &idOfManagedIdentity,
				},
			},
			expectByIDResult: &sampleManagedIdentity,
			expectResult:     sampleResult,
		},
		{
			name: "negative: subject does not have access to inheritable managed identity",
			input: &GetManagedIdentitiesInput{
				AliasSourceID: &idOfManagedIdentity,
			},
			expectByIDResult: &sampleManagedIdentity,
			authError:        errors.New("Forbidden", errors.WithErrorCode(errors.EForbidden)),
			expectErrorCode:  errors.EForbidden,
		},
		{
			name: "negative: the source does not exist",
			input: &GetManagedIdentitiesInput{
				AliasSourceID: &nonExistentID,
			},
			expectErrorCode: errors.ENotFound,
		},
		{
			name: "negative: failed to retrieve source",
			input: &GetManagedIdentitiesInput{
				AliasSourceID: &idOfManagedIdentity,
			},
			expectByIDError: errors.New("failure", errors.WithErrorCode(errors.EInvalid)),
			expectErrorCode: errors.EInvalid,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockCaller := auth.NewMockCaller(t)
			mockCaller.On("UnauthorizedError", mock.Anything, false).Return(errors.New("not found", errors.WithErrorCode(errors.ENotFound))).Maybe()
			mockManagedIdentities := db.NewMockManagedIdentities(t)

			if test.input.NamespacePath != "" {
				mockCaller.On("RequirePermission", mock.Anything, models.ViewManagedIdentityPermission, mock.Anything).Return(test.authError)
			}

			if test.input.AliasSourceID != nil {
				mockManagedIdentities.On("GetManagedIdentityByID", mock.Anything, *test.input.AliasSourceID).Return(test.expectByIDResult, test.expectByIDError)

				if test.expectByIDResult != nil {
					mockCaller.On("RequireAccessToInheritableResource", mock.Anything, types.ManagedIdentityModelType, mock.Anything).Return(test.authError)
				}
			}

			mockManagedIdentities.On("GetManagedIdentities", mock.Anything, test.dbInput).Return(test.expectResult, nil).Maybe()

			dbClient := &db.Client{
				ManagedIdentities: mockManagedIdentities,
			}

			service := NewService(nil, dbClient, nil, nil, nil)

			result, err := service.GetManagedIdentities(auth.WithCaller(ctx, mockCaller), test.input)

			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			assert.Equal(t, test.expectResult, result)
		})
	}
}

func TestDeleteManagedIdentity(t *testing.T) {
	sampleManagedIdentity := &models.ManagedIdentity{
		Metadata: models.ResourceMetadata{
			ID:  testManagedIdentityID,
			TRN: trn.TypeManagedIdentity.Build("some/resource/path"),
		},
		Name:    "a-managed-identity-to-delete",
		GroupID: "some-group-id",
	}

	type testCase struct {
		input                     *DeleteManagedIdentityInput
		authError                 error
		expectErrorCode           errors.CodeType
		name                      string
		managedIdentityWorkspaces []models.Workspace
	}

	testCases := []testCase{
		{
			name: "positive: successfully delete a managed identity",
			input: &DeleteManagedIdentityInput{
				ManagedIdentity: sampleManagedIdentity,
			},
		},
		{
			name: "positive: successfully delete a managed identity with force option",
			input: &DeleteManagedIdentityInput{
				ManagedIdentity: sampleManagedIdentity,
				Force:           true,
			},
		},
		{
			name: "negative: no force option and managed identity is assigned to a workspace",
			input: &DeleteManagedIdentityInput{
				ManagedIdentity: sampleManagedIdentity,
			},
			managedIdentityWorkspaces: []models.Workspace{
				{
					FullPath: "some/associated/workspace",
				},
			},
			expectErrorCode: errors.EConflict,
		},
		{
			name: "negative: attempting to delete a managed identity alias",
			input: &DeleteManagedIdentityInput{
				ManagedIdentity: &models.ManagedIdentity{
					AliasSourceID: &sampleManagedIdentity.Metadata.ID,
				},
			},
			expectErrorCode: errors.EInvalid,
		},
		{
			name:      "negative: subject does not have permissions in group",
			authError: errors.New("Forbidden", errors.WithErrorCode(errors.EForbidden)),
			input: &DeleteManagedIdentityInput{
				ManagedIdentity: sampleManagedIdentity,
			},
			expectErrorCode: errors.EForbidden,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockManagedIdentities := db.NewMockManagedIdentities(t)
			mockWorkspaces := db.NewMockWorkspaces(t)
			mockTransactions := db.NewMockTransactions(t)
			mockCaller := auth.NewMockCaller(t)

			if !test.input.ManagedIdentity.IsAlias() {
				mockCaller.On("RequirePermission", mock.Anything, models.DeleteManagedIdentityPermission, mock.Anything).Return(test.authError)
			}

			mockCaller.On("GetSubject").Return("mockSubject").Maybe()

			mockWorkspaces.On("GetWorkspacesForManagedIdentity", mock.Anything, sampleManagedIdentity.Metadata.ID).Return(test.managedIdentityWorkspaces, nil).Maybe()

			if test.expectErrorCode == "" {
				mockManagedIdentities.On("DeleteManagedIdentity", mock.Anything, test.input.ManagedIdentity).Return(nil)

				mockTransactions.On("BeginTx", mock.Anything).Return(auth.WithCaller(ctx, testUserCaller()), nil)
				mockTransactions.On("RollbackTx", mock.Anything).Return(nil)
				mockTransactions.On("CommitTx", mock.Anything).Return(nil)
			}

			dbClient := &db.Client{
				ManagedIdentities: mockManagedIdentities,
				Workspaces:        mockWorkspaces,
				Transactions:      mockTransactions,
			}

			rec := audittest.Stub(t, dbClient)

			logger, _ := logger.NewForTest()
			service := NewService(logger, dbClient, nil, nil, nil)

			err := service.DeleteManagedIdentity(auth.WithCaller(ctx, mockCaller), test.input)

			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			require.Equal(t, []audit.Action{audit.ActionManagedIdentityDelete}, rec.Actions())
			assert.JSONEq(t, map[bool]string{false: `{}`, true: `{"force":true}`}[test.input.Force],
				string(rec.Event(audit.ActionManagedIdentityDelete).Details))
			requireActivityEvent(t, rec, &models.ActivityEvent{
				Action:        models.ActionDeleteChildResource,
				TargetType:    models.TargetGroup,
				TargetID:      "some-group-id",
				NamespacePath: ptr.String("some/resource"),
				Payload:       []byte(`{"name":"a-managed-identity-to-delete","id":"` + testManagedIdentityID + `","type":"MANAGED_IDENTITY"}`),
			})
		})
	}
}

func TestGetManagedIdentitiesForWorkspace(t *testing.T) {
	sampleManagedIdentity := models.ManagedIdentity{
		Metadata: models.ResourceMetadata{
			ID:  testManagedIdentityID,
			TRN: trn.TypeManagedIdentity.Build("some/resource/path"),
		},
		Name:    "a-managed-identity",
		GroupID: "some-group-id",
	}

	type testCase struct {
		name            string
		workspaceID     string
		expectErrorCode errors.CodeType
		authError       error
		expectResult    []models.ManagedIdentity
	}

	testCases := []testCase{
		{
			name:        "positive: successfully returns managed identities for a workspace",
			workspaceID: testWorkspaceID,
			expectResult: []models.ManagedIdentity{
				sampleManagedIdentity,
			},
		},
		{
			name:            "negative: subject does not have viewer access to workspace",
			workspaceID:     testWorkspaceID,
			authError:       errors.New("Forbidden", errors.WithErrorCode(errors.EForbidden)),
			expectErrorCode: errors.EForbidden,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockManagedIdentities := db.NewMockManagedIdentities(t)
			mockCaller := auth.NewMockCaller(t)

			if test.expectErrorCode == "" {
				mockManagedIdentities.On("GetManagedIdentitiesForWorkspace", mock.Anything, test.workspaceID).Return(test.expectResult, nil)
			}

			mockCaller.On("RequirePermission", mock.Anything, models.ViewManagedIdentityPermission, mock.Anything).Return(test.authError)

			dbClient := &db.Client{
				ManagedIdentities: mockManagedIdentities,
			}

			service := NewService(nil, dbClient, nil, nil, nil)

			result, err := service.GetManagedIdentitiesForWorkspace(auth.WithCaller(ctx, mockCaller), test.workspaceID)

			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			assert.Equal(t, test.expectResult, result)
		})
	}
}

func TestAddManagedIdentityToWorkspace(t *testing.T) {
	awsManagedIdentity := &models.ManagedIdentity{
		Metadata: models.ResourceMetadata{
			ID:  testManagedIdentityID,
			TRN: trn.TypeManagedIdentity.Build("some/resource/path"),
		},
		Name:    "a-managed-identity",
		GroupID: "some-group-id",
		Type:    models.ManagedIdentityAWSFederated,
	}

	sampleWorkspace := &models.Workspace{
		Metadata: models.ResourceMetadata{ID: testWorkspaceID},
		Name:     "path",
		FullPath: "some/resource/path",
	}

	type testCase struct {
		authError                           error
		existingManagedIdentity             *models.ManagedIdentity
		existingWorkspace                   *models.Workspace
		name                                string
		managedIdentityID                   string
		workspaceID                         string
		expectErrorCode                     errors.CodeType
		identitiesInWorkspace               []models.ManagedIdentity
		limit                               int
		injectManagedIdentitiesPerWorkspace int32
		exceedsLimit                        bool
	}

	testCases := []testCase{
		{
			name:                                "positive: successfully add managed identity to workspace",
			existingManagedIdentity:             awsManagedIdentity,
			existingWorkspace:                   sampleWorkspace,
			identitiesInWorkspace:               []models.ManagedIdentity{},
			managedIdentityID:                   testManagedIdentityID,
			workspaceID:                         testWorkspaceID,
			limit:                               5,
			injectManagedIdentitiesPerWorkspace: 5,
		},
		{
			name:              "negative: managed identity being added doesn't exist",
			managedIdentityID: testManagedIdentityID,
			workspaceID:       testWorkspaceID,
			expectErrorCode:   errors.ENotFound,
		},
		{
			name:                    "negative: managed identity is not under the same group hierarchy",
			existingManagedIdentity: awsManagedIdentity,
			existingWorkspace: &models.Workspace{
				FullPath: "another/path",
			},
			managedIdentityID: testManagedIdentityID,
			workspaceID:       testWorkspaceID,
			expectErrorCode:   errors.EInvalid,
		},
		{
			name:                    "can assign more than one aws managed identity",
			existingManagedIdentity: awsManagedIdentity,
			existingWorkspace:       sampleWorkspace,
			identitiesInWorkspace: []models.ManagedIdentity{
				*awsManagedIdentity,
			},
			managedIdentityID:                   testManagedIdentityID,
			workspaceID:                         testWorkspaceID,
			limit:                               5,
			injectManagedIdentitiesPerWorkspace: 5,
		},
		{
			name: "cannot assign more than one non-aws managed identity",
			existingManagedIdentity: &models.ManagedIdentity{
				Metadata: models.ResourceMetadata{
					ID:  testManagedIdentityID,
					TRN: trn.TypeManagedIdentity.Build("some/resource/path"),
				},
				Name:    "a-managed-identity",
				GroupID: "some-group-id",
				Type:    models.ManagedIdentityAzureFederated,
			},
			existingWorkspace: sampleWorkspace,
			identitiesInWorkspace: []models.ManagedIdentity{
				{
					Metadata: models.ResourceMetadata{
						ID:  "some-managed-identity-id-1",
						TRN: trn.TypeManagedIdentity.Build("some/resource/path"),
					},
					Name:    "a-managed-identity",
					GroupID: "some-group-id",
					Type:    models.ManagedIdentityAzureFederated,
				},
			},
			managedIdentityID: testManagedIdentityID,
			workspaceID:       testWorkspaceID,
			expectErrorCode:   errors.EInvalid,
		},
		{
			name:              "negative: subject does not have permissions for workspace",
			managedIdentityID: testManagedIdentityID,
			workspaceID:       testWorkspaceID,
			authError:         errors.New("Forbidden", errors.WithErrorCode(errors.EForbidden)),
			expectErrorCode:   errors.EForbidden,
		},
		{
			name:                                "exceeds limit",
			existingManagedIdentity:             awsManagedIdentity,
			existingWorkspace:                   sampleWorkspace,
			identitiesInWorkspace:               []models.ManagedIdentity{},
			managedIdentityID:                   testManagedIdentityID,
			workspaceID:                         testWorkspaceID,
			limit:                               5,
			injectManagedIdentitiesPerWorkspace: 6,
			exceedsLimit:                        true,
			expectErrorCode:                     errors.EInvalid,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockManagedIdentities := db.NewMockManagedIdentities(t)
			mockWorkspaces := workspace.NewMockService(t)
			mockTransactions := db.NewMockTransactions(t)
			mockCaller := auth.NewMockCaller(t)
			mockCaller.On("UnauthorizedError", mock.Anything, false).Return(errors.New("not found", errors.WithErrorCode(errors.ENotFound))).Maybe()
			mockCaller.On("RequireAccessToInheritableResource", mock.Anything, types.ManagedIdentityModelType, mock.Anything).Return(nil).Maybe()
			mockResourceLimits := db.NewMockResourceLimits(t)

			mockCaller.On("RequirePermission", mock.Anything, models.UpdateWorkspacePermission, mock.Anything).Return(test.authError)

			if test.identitiesInWorkspace != nil {
				mockCaller.On("RequirePermission", mock.Anything, models.ViewManagedIdentityPermission, mock.Anything).Return(test.authError)

				// This mock On is hit by both the initial check before doing the assignment and for the later check afterward.
				// To get past the initial check but still allow a non-trivial limit value,
				// the ones it returns are all of a type different from the one being assigned in this test.
				// Also, please note that this is not a paginated return, so ...PageInfo.TotalCount is not an option.
				mockManagedIdentities.On("GetManagedIdentitiesForWorkspace", mock.Anything, test.workspaceID).
					Return(

						func(ctx context.Context, workspaceID string) []models.ManagedIdentity {
							_ = ctx
							_ = workspaceID

							// For the 'already assigned' test case, use the slice supplied by the test case.
							if len(test.identitiesInWorkspace) > 0 {
								return test.identitiesInWorkspace
							}

							result := []models.ManagedIdentity{}
							for len(result) < int(test.injectManagedIdentitiesPerWorkspace) {
								result = append(result, models.ManagedIdentity{Type: models.ManagedIdentityAzureFederated})
							}

							return result
						}, nil)
			}

			mockManagedIdentities.On("GetManagedIdentityByID", mock.Anything, test.managedIdentityID).Return(test.existingManagedIdentity, nil).Maybe()

			mockWorkspaces.On("GetWorkspaceByID", mock.Anything, test.workspaceID).Return(test.existingWorkspace, nil).Maybe()

			if (test.expectErrorCode == "") || test.exceedsLimit {
				mockManagedIdentities.On("AddManagedIdentityToWorkspace", mock.Anything, test.managedIdentityID, test.workspaceID).Return(nil)

				mockTransactions.On("BeginTx", mock.Anything).Return(auth.WithCaller(ctx, testUserCaller()), nil)
				mockTransactions.On("RollbackTx", mock.Anything).Return(nil)
				if !test.exceedsLimit {
					mockTransactions.On("CommitTx", mock.Anything).Return(nil)
					mockCaller.On("GetSubject").Return("mockSubject").Maybe()
				}
			}

			// Called inside transaction to check resource limits.
			if test.limit > 0 {
				// The mock On of GetManagedIdentitiesForWorkspace is done above.

				mockResourceLimits.On("GetResourceLimit", mock.Anything, mock.Anything).
					Return(&models.ResourceLimit{Value: test.limit}, nil)
			}

			dbClient := &db.Client{
				ManagedIdentities: mockManagedIdentities,
				Transactions:      mockTransactions,
				ResourceLimits:    mockResourceLimits,
			}

			rec := audittest.Stub(t, dbClient)

			logger, _ := logger.NewForTest()
			service := NewService(logger, dbClient, limits.NewLimitChecker(dbClient), nil, mockWorkspaces)

			err := service.AddManagedIdentityToWorkspace(auth.WithCaller(ctx, mockCaller), test.managedIdentityID, test.workspaceID)

			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			require.Equal(t, []audit.Action{audit.ActionManagedIdentityAssign}, rec.Actions())
			assert.Equal(t, []audit.Target{
				{Type: trn.TypeManagedIdentity, ID: testManagedIdentityID, Name: "a-managed-identity", GroupPath: "some/resource"},
				{Type: trn.TypeWorkspace, ID: testWorkspaceID, Name: "path", GroupPath: "some/resource"},
			}, rec.Event(audit.ActionManagedIdentityAssign).Targets)
			requireActivityEvent(t, rec, &models.ActivityEvent{
				Action:        models.ActionAdd,
				TargetType:    models.TargetManagedIdentity,
				TargetID:      testManagedIdentityID,
				NamespacePath: ptr.String("some/resource/path"),
			})
		})
	}
}

func TestRemoveManagedIdentityFromWorkspace(t *testing.T) {
	sampleManagedIdentity := &models.ManagedIdentity{
		Metadata: models.ResourceMetadata{
			ID:  testManagedIdentityID,
			TRN: trn.TypeManagedIdentity.Build("some/resource/path"),
		},
		Name:    "a-managed-identity",
		GroupID: "some-group-id",
		Type:    models.ManagedIdentityAWSFederated,
	}

	sampleWorkspace := &models.Workspace{
		Metadata: models.ResourceMetadata{ID: testWorkspaceID},
		Name:     "path",
		FullPath: "some/resource/path",
	}

	type testCase struct {
		authError               error
		existingManagedIdentity *models.ManagedIdentity
		name                    string
		managedIdentityID       string
		workspaceID             string
		expectErrorCode         errors.CodeType
	}

	testCases := []testCase{
		{
			name:                    "positive: successfully remove managed identity from workspace",
			existingManagedIdentity: sampleManagedIdentity,
			managedIdentityID:       testManagedIdentityID,
			workspaceID:             testWorkspaceID,
		},
		{
			name:              "negative: managed identity being removed doesn't exist",
			managedIdentityID: testManagedIdentityID,
			workspaceID:       testWorkspaceID,
			expectErrorCode:   errors.ENotFound,
		},
		{
			name:              "negative: subject does not have permissions for workspace",
			managedIdentityID: testManagedIdentityID,
			workspaceID:       testWorkspaceID,
			authError:         errors.New("Forbidden", errors.WithErrorCode(errors.EForbidden)),
			expectErrorCode:   errors.EForbidden,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockManagedIdentities := db.NewMockManagedIdentities(t)
			mockWorkspaces := workspace.NewMockService(t)
			mockTransactions := db.NewMockTransactions(t)
			mockCaller := auth.NewMockCaller(t)
			mockCaller.On("UnauthorizedError", mock.Anything, false).Return(errors.New("not found", errors.WithErrorCode(errors.ENotFound))).Maybe()

			mockCaller.On("RequirePermission", mock.Anything, models.UpdateWorkspacePermission, mock.Anything).Return(test.authError)

			if test.authError == nil {
				mockManagedIdentities.On("GetManagedIdentityByID", mock.Anything, test.managedIdentityID).Return(test.existingManagedIdentity, nil)
			}

			if test.expectErrorCode == "" {
				mockManagedIdentities.On("RemoveManagedIdentityFromWorkspace", mock.Anything, test.managedIdentityID, test.workspaceID).Return(nil)

				mockWorkspaces.On("GetWorkspaceByID", mock.Anything, test.workspaceID).Return(sampleWorkspace, nil)

				mockTransactions.On("BeginTx", mock.Anything).Return(auth.WithCaller(ctx, testUserCaller()), nil)
				mockTransactions.On("RollbackTx", mock.Anything).Return(nil)
				mockTransactions.On("CommitTx", mock.Anything).Return(nil)

				mockCaller.On("GetSubject").Return("mockSubject").Maybe()
			}

			dbClient := &db.Client{
				ManagedIdentities: mockManagedIdentities,
				Transactions:      mockTransactions,
			}

			rec := audittest.Stub(t, dbClient)

			logger, _ := logger.NewForTest()
			service := NewService(logger, dbClient, nil, nil, mockWorkspaces)

			err := service.RemoveManagedIdentityFromWorkspace(auth.WithCaller(ctx, mockCaller), test.managedIdentityID, test.workspaceID)

			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			require.Equal(t, []audit.Action{audit.ActionManagedIdentityUnassign}, rec.Actions())
			assert.Equal(t, testWorkspaceID, rec.Event(audit.ActionManagedIdentityUnassign).Targets[1].ID)
			requireActivityEvent(t, rec, &models.ActivityEvent{
				Action:        models.ActionRemove,
				TargetType:    models.TargetManagedIdentity,
				TargetID:      testManagedIdentityID,
				NamespacePath: ptr.String("some/resource/path"),
			})
		})
	}
}

func TestGetManagedIdentityByID(t *testing.T) {
	sampleManagedIdentity := &models.ManagedIdentity{
		Metadata: models.ResourceMetadata{
			ID:  testManagedIdentityID,
			TRN: trn.TypeManagedIdentity.Build("some/resource/path"),
		},
		Name:    "a-managed-identity",
		GroupID: "some-group-id",
		Type:    models.ManagedIdentityAWSFederated,
	}

	type testCase struct {
		authError             error
		expectManagedIdentity *models.ManagedIdentity
		name                  string
		searchID              string
		expectErrorCode       errors.CodeType
	}

	testCases := []testCase{
		{
			name:                  "positive: successfully return a managed identity",
			expectManagedIdentity: sampleManagedIdentity,
			searchID:              testManagedIdentityID,
		},
		{
			name:            "negative: managed identity doesn't exist",
			searchID:        testManagedIdentityID,
			expectErrorCode: errors.ENotFound,
		},
		{
			name:                  "negative: subject does not have access to resource",
			searchID:              testManagedIdentityID,
			expectManagedIdentity: sampleManagedIdentity,
			authError:             errors.New("Forbidden", errors.WithErrorCode(errors.EForbidden)),
			expectErrorCode:       errors.EForbidden,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockManagedIdentities := db.NewMockManagedIdentities(t)
			mockCaller := auth.NewMockCaller(t)
			mockCaller.On("UnauthorizedError", mock.Anything, false).Return(errors.New("not found", errors.WithErrorCode(errors.ENotFound))).Maybe()

			mockManagedIdentities.On("GetManagedIdentityByID", mock.Anything, test.searchID).Return(test.expectManagedIdentity, nil)

			mockCaller.On("RequireAccessToInheritableResource", mock.Anything, types.ManagedIdentityModelType, mock.Anything).Return(test.authError).Maybe()

			dbClient := &db.Client{
				ManagedIdentities: mockManagedIdentities,
			}

			service := NewService(nil, dbClient, nil, nil, nil)

			identity, err := service.GetManagedIdentityByID(auth.WithCaller(ctx, mockCaller), test.searchID)

			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			assert.Equal(t, test.expectManagedIdentity, identity)
		})
	}
}

func TestCreateManagedIdentityAlias(t *testing.T) {
	mockSubject := "mockSubject"

	sampleManagedIdentity := &models.ManagedIdentity{
		Metadata: models.ResourceMetadata{
			ID:  testManagedIdentityID,
			TRN: trn.TypeManagedIdentity.Build("some/resource/path"),
		},
		Name:        "a-managed-identity",
		Description: "this is a managed identity being created",
		GroupID:     "some-group-id",
		Data:        []byte("some-data"),
		CreatedBy:   mockCallerActor().WithSubject(mockSubject),
		Type:        models.ManagedIdentityAWSFederated,
	}

	sampleGroup := &models.Group{
		Metadata: models.ResourceMetadata{
			ID: "some-group-id",
		},
		FullPath: "some/resource",
	}

	sampleAliasGroup := &models.Group{
		Metadata: models.ResourceMetadata{
			ID: "some-other-group-id",
		},
		FullPath: "some/sibling",
	}

	sampleAliasName := "some-managed-identity-alias"

	type testCase struct {
		authError               error
		existingManagedIdentity *models.ManagedIdentity
		aliasGroup              *models.Group
		sourceIdentityGroup     *models.Group
		expectCreatedAlias      *models.ManagedIdentity
		createInput             *models.ManagedIdentity
		input                   *CreateManagedIdentityAliasInput
		name                    string
		expectErrorCode         errors.CodeType
		limit                   int
		injectAliasesPerGroup   int32
		injectAliasesPerMI      int32
		exceedsLimit            bool
		exceedsGroupLimit       bool
	}

	testCases := []testCase{
		{
			name: "positive: successfully create a managed identity alias in a sibling group",
			input: &CreateManagedIdentityAliasInput{
				GroupID:       sampleAliasGroup.Metadata.ID,
				AliasSourceID: sampleManagedIdentity.Metadata.ID,
				Name:          sampleAliasName,
			},
			createInput: &models.ManagedIdentity{
				GroupID:       sampleAliasGroup.Metadata.ID,
				AliasSourceID: &sampleManagedIdentity.Metadata.ID,
				Name:          sampleAliasName,
				CreatedBy:     mockCallerActor().WithSubject(mockSubject),
			},
			existingManagedIdentity: sampleManagedIdentity,
			aliasGroup:              sampleAliasGroup,
			sourceIdentityGroup:     sampleGroup,
			expectCreatedAlias: &models.ManagedIdentity{
				Metadata: models.ResourceMetadata{
					ID: testNewAliasID,
					TRN: trn.TypeManagedIdentity.Build(
						sampleAliasGroup.FullPath + "/some-managed-identity-alias",
					),
				},
				Type:          sampleManagedIdentity.Type,
				Name:          sampleAliasName,
				Description:   sampleManagedIdentity.Description,
				GroupID:       sampleAliasGroup.Metadata.ID,
				CreatedBy:     mockCallerActor().WithSubject(mockSubject),
				AliasSourceID: &sampleManagedIdentity.Metadata.ID,
				Data:          sampleManagedIdentity.Data,
			},
			limit:                 5,
			injectAliasesPerGroup: 5,
			injectAliasesPerMI:    5,
		},
		{
			name: "negative: source managed identity doesn't exist",
			input: &CreateManagedIdentityAliasInput{
				GroupID:       sampleAliasGroup.Metadata.ID,
				AliasSourceID: sampleManagedIdentity.Metadata.ID,
				Name:          sampleAliasName,
			},
			expectErrorCode: errors.ENotFound,
		},
		{
			// Shouldn't happen.
			name: "negative: group associated with source managed identity doesn't exist",
			input: &CreateManagedIdentityAliasInput{
				GroupID:       sampleAliasGroup.Metadata.ID,
				AliasSourceID: sampleManagedIdentity.Metadata.ID,
				Name:          sampleAliasName,
			},
			existingManagedIdentity: sampleManagedIdentity,
			expectErrorCode:         errors.EInternal,
		},
		{
			// Shouldn't happen.
			name: "negative: alias group doesn't exist",
			input: &CreateManagedIdentityAliasInput{
				GroupID:       sampleAliasGroup.Metadata.ID,
				AliasSourceID: sampleManagedIdentity.Metadata.ID,
				Name:          sampleAliasName,
			},
			existingManagedIdentity: sampleManagedIdentity,
			sourceIdentityGroup:     sampleGroup,
			expectErrorCode:         errors.EInternal,
		},
		{
			name: "negative: source managed identity is already available for namespace",
			input: &CreateManagedIdentityAliasInput{
				GroupID:       sampleGroup.Metadata.ID, // Using the same group here.
				AliasSourceID: sampleManagedIdentity.Metadata.ID,
				Name:          sampleAliasName,
			},
			existingManagedIdentity: sampleManagedIdentity,
			aliasGroup:              sampleAliasGroup,
			sourceIdentityGroup:     sampleGroup,
			expectErrorCode:         errors.EInvalid,
		},
		{
			name: "negative: attempting to alias another alias",
			input: &CreateManagedIdentityAliasInput{
				GroupID:       sampleAliasGroup.Metadata.ID,
				AliasSourceID: testAliasID,
				Name:          sampleAliasName,
			},
			existingManagedIdentity: &models.ManagedIdentity{
				GroupID:       sampleGroup.Metadata.ID,
				AliasSourceID: &sampleManagedIdentity.Metadata.ID, // Only populated for aliases.
			},
			aliasGroup:          sampleAliasGroup,
			sourceIdentityGroup: sampleGroup,
			expectErrorCode:     errors.EInvalid,
		},
		{
			name: "negative: invalid name",
			input: &CreateManagedIdentityAliasInput{
				GroupID:       sampleGroup.Metadata.ID, // Using the same group here.
				AliasSourceID: sampleManagedIdentity.Metadata.ID,
				Name:          "some/invalid/name",
			},
			createInput: &models.ManagedIdentity{
				GroupID:       sampleAliasGroup.Metadata.ID,
				AliasSourceID: &sampleManagedIdentity.Metadata.ID,
				Name:          "some/invalid/name",
				CreatedBy:     mockCallerActor().WithSubject(mockSubject),
			},
			existingManagedIdentity: sampleManagedIdentity,
			aliasGroup:              sampleAliasGroup,
			sourceIdentityGroup:     sampleGroup,
			expectErrorCode:         errors.EInvalid,
		},
		{
			name: "negative: subject does not have owner role in target group",
			input: &CreateManagedIdentityAliasInput{
				GroupID:       sampleGroup.Metadata.ID, // Using the same group here.
				AliasSourceID: sampleManagedIdentity.Metadata.ID,
				Name:          sampleAliasName,
			},
			aliasGroup:      sampleAliasGroup,
			authError:       errors.New("Forbidden", errors.WithErrorCode(errors.EForbidden)),
			expectErrorCode: errors.EForbidden,
		},
		{
			name: "negative: subject does not have owner role in source group",
			input: &CreateManagedIdentityAliasInput{
				GroupID:       sampleGroup.Metadata.ID, // Using the same group here.
				AliasSourceID: sampleManagedIdentity.Metadata.ID,
				Name:          sampleAliasName,
			},
			existingManagedIdentity: sampleManagedIdentity,
			aliasGroup:              sampleAliasGroup,
			sourceIdentityGroup:     sampleGroup,
			authError:               errors.New("Forbidden", errors.WithErrorCode(errors.EForbidden)),
			expectErrorCode:         errors.EForbidden,
		},
		{
			name: "exceeds limit for aliases in group",
			input: &CreateManagedIdentityAliasInput{
				GroupID:       sampleAliasGroup.Metadata.ID,
				AliasSourceID: sampleManagedIdentity.Metadata.ID,
				Name:          sampleAliasName,
			},
			createInput: &models.ManagedIdentity{
				GroupID:       sampleAliasGroup.Metadata.ID,
				AliasSourceID: &sampleManagedIdentity.Metadata.ID,
				Name:          sampleAliasName,
				CreatedBy:     mockCallerActor().WithSubject(mockSubject),
			},
			existingManagedIdentity: sampleManagedIdentity,
			aliasGroup:              sampleAliasGroup,
			sourceIdentityGroup:     sampleGroup,
			expectCreatedAlias: &models.ManagedIdentity{
				Metadata: models.ResourceMetadata{
					ID: testNewAliasID,
					TRN: trn.TypeManagedIdentity.Build(
						sampleAliasGroup.FullPath + "/some-managed-identity-alias",
					),
				},
				Type:          sampleManagedIdentity.Type,
				Name:          sampleAliasName,
				Description:   sampleManagedIdentity.Description,
				GroupID:       sampleAliasGroup.Metadata.ID,
				CreatedBy:     mockCallerActor().WithSubject(mockSubject),
				AliasSourceID: &sampleManagedIdentity.Metadata.ID,
				Data:          sampleManagedIdentity.Data,
			},
			expectErrorCode:       errors.EInvalid,
			limit:                 5,
			injectAliasesPerGroup: 6,
			injectAliasesPerMI:    5,
			exceedsLimit:          true,
			exceedsGroupLimit:     true,
		},
		{
			name: "exceeds limit for aliases per source MI",
			input: &CreateManagedIdentityAliasInput{
				GroupID:       sampleAliasGroup.Metadata.ID,
				AliasSourceID: sampleManagedIdentity.Metadata.ID,
				Name:          sampleAliasName,
			},
			createInput: &models.ManagedIdentity{
				GroupID:       sampleAliasGroup.Metadata.ID,
				AliasSourceID: &sampleManagedIdentity.Metadata.ID,
				Name:          sampleAliasName,
				CreatedBy:     mockCallerActor().WithSubject(mockSubject),
			},
			existingManagedIdentity: sampleManagedIdentity,
			aliasGroup:              sampleAliasGroup,
			sourceIdentityGroup:     sampleGroup,
			expectCreatedAlias: &models.ManagedIdentity{
				Metadata: models.ResourceMetadata{
					ID: testNewAliasID,
					TRN: trn.TypeManagedIdentity.Build(
						sampleAliasGroup.FullPath + "/some-managed-identity-alias",
					),
				},
				Type:          sampleManagedIdentity.Type,
				Name:          sampleAliasName,
				Description:   sampleManagedIdentity.Description,
				GroupID:       sampleAliasGroup.Metadata.ID,
				CreatedBy:     mockCallerActor().WithSubject(mockSubject),
				AliasSourceID: &sampleManagedIdentity.Metadata.ID,
				Data:          sampleManagedIdentity.Data,
			},
			expectErrorCode:       errors.EInvalid,
			limit:                 5,
			injectAliasesPerGroup: 5,
			injectAliasesPerMI:    6,
			exceedsLimit:          true,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockManagedIdentities := db.NewMockManagedIdentities(t)
			mockGroups := db.NewMockGroups(t)
			mockTransactions := db.NewMockTransactions(t)
			mockCaller := auth.NewMockCaller(t)
			mockCaller.On("UnauthorizedError", mock.Anything, false).Return(errors.New("not found", errors.WithErrorCode(errors.ENotFound))).Maybe()
			mockResourceLimits := db.NewMockResourceLimits(t)

			if test.authError == nil {
				mockManagedIdentities.On("GetManagedIdentityByID", mock.Anything, mock.Anything).Return(test.existingManagedIdentity, nil)
			}

			mockGroups.On("GetGroupByID", mock.Anything, sampleAliasGroup.Metadata.ID).Return(test.aliasGroup, nil).Maybe()
			mockGroups.On("GetGroupByID", mock.Anything, sampleGroup.Metadata.ID).Return(test.sourceIdentityGroup, nil).Maybe()

			if (test.expectErrorCode == "") || test.exceedsLimit {
				mockCaller.On("GetActor").Return(mockCallerActor().WithSubject("mockSubject"))

				mockManagedIdentities.On("CreateManagedIdentity", mock.Anything, test.createInput).Return(test.expectCreatedAlias, nil)

				mockTransactions.On("BeginTx", mock.Anything).Return(auth.WithCaller(ctx, testUserCaller()), nil)
				mockTransactions.On("RollbackTx", mock.Anything).Return(nil)
				if !test.exceedsLimit {
					mockTransactions.On("CommitTx", mock.Anything).Return(nil)
				}
			}

			if test.sourceIdentityGroup != nil {
				mockCaller.On("RequirePermission", mock.Anything, models.CreateManagedIdentityPermission, mock.Anything).Return(test.authError)
			}

			mockCaller.On("RequirePermission", mock.Anything, models.CreateManagedIdentityPermission, mock.Anything).Return(test.authError)

			// Called inside transaction to check resource limits.
			if test.limit > 0 {
				mockManagedIdentities.On("GetManagedIdentities", mock.Anything, &db.GetManagedIdentitiesInput{
					Filter: &db.ManagedIdentityFilter{
						NamespacePaths: []string{"some/sibling"},
					},
					PaginationOptions: &pagination.Options{
						First: ptr.Int32(0),
					},
				}).Return(func(ctx context.Context, input *db.GetManagedIdentitiesInput) *db.ManagedIdentitiesResult {
					_ = ctx
					_ = input

					return &db.ManagedIdentitiesResult{
						PageInfo: &pagination.PageInfo{
							TotalCount: pagination.StaticCount(test.injectAliasesPerGroup),
						},
					}
				}, nil)

				if !test.exceedsGroupLimit {
					mockManagedIdentities.On("GetManagedIdentities", mock.Anything, &db.GetManagedIdentitiesInput{
						Filter: &db.ManagedIdentityFilter{
							AliasSourceID: &test.existingManagedIdentity.Metadata.ID,
						},
						PaginationOptions: &pagination.Options{
							First: ptr.Int32(0),
						},
					}).Return(func(ctx context.Context, input *db.GetManagedIdentitiesInput) *db.ManagedIdentitiesResult {
						_ = ctx
						_ = input

						return &db.ManagedIdentitiesResult{
							PageInfo: &pagination.PageInfo{
								TotalCount: pagination.StaticCount(test.injectAliasesPerMI),
							},
						}
					}, nil)
				}

				mockResourceLimits.On("GetResourceLimit", mock.Anything, mock.Anything).
					Return(&models.ResourceLimit{Value: test.limit}, nil)
			}

			dbClient := &db.Client{
				ManagedIdentities: mockManagedIdentities,
				Transactions:      mockTransactions,
				Groups:            mockGroups,
				ResourceLimits:    mockResourceLimits,
			}

			rec := audittest.Stub(t, dbClient)

			logger, _ := logger.NewForTest()
			service := NewService(logger, dbClient, limits.NewLimitChecker(dbClient), nil, nil)

			alias, err := service.CreateManagedIdentityAlias(auth.WithCaller(ctx, mockCaller), test.input)

			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			assert.Equal(t, test.expectCreatedAlias, alias)

			require.Equal(t, []audit.Action{audit.ActionManagedIdentityAliasCreate}, rec.Actions())
			assert.Equal(t, []audit.Target{
				{Type: trn.TypeManagedIdentity, ID: testNewAliasID, Name: sampleAliasName, GroupPath: "some/sibling"},
				{Type: trn.TypeManagedIdentity, ID: testManagedIdentityID, Name: "a-managed-identity", GroupPath: "some/resource"},
			}, rec.Event(audit.ActionManagedIdentityAliasCreate).Targets)
			requireActivityEvent(t, rec, &models.ActivityEvent{
				Action:        models.ActionCreate,
				TargetType:    models.TargetManagedIdentity,
				TargetID:      testNewAliasID,
				NamespacePath: ptr.String("some/sibling"),
			})
		})
	}
}

func TestDeleteManagedIdentityAlias(t *testing.T) {
	sampleManagedIdentityAlias := &models.ManagedIdentity{
		Metadata: models.ResourceMetadata{
			ID:  testAliasID,
			TRN: trn.TypeManagedIdentity.Build("some/resource/path"),
		},
		Name:          "a-managed-identity-alias-to-delete",
		GroupID:       "some-group-id",
		AliasSourceID: ptr.String(testSourceManagedIdentityID),
	}

	sampleSourceIdentity := &models.ManagedIdentity{
		Metadata: models.ResourceMetadata{
			ID: testSourceManagedIdentityID,
		},
		GroupID: "some-group-id",
	}

	type testCase struct {
		authError                 error
		input                     *DeleteManagedIdentityInput
		sourceIdentity            *models.ManagedIdentity
		expectErrorCode           errors.CodeType
		name                      string
		managedIdentityWorkspaces []models.Workspace
	}

	testCases := []testCase{
		{
			name: "positive: successfully delete a managed identity alias",
			input: &DeleteManagedIdentityInput{
				ManagedIdentity: sampleManagedIdentityAlias,
			},
		},
		{
			name: "positive: successfully delete a managed identity alias with force option",
			input: &DeleteManagedIdentityInput{
				ManagedIdentity: sampleManagedIdentityAlias,
				Force:           true,
			},
		},
		{
			name: "negative: no force option and managed identity alias is assigned to a workspace",
			input: &DeleteManagedIdentityInput{
				ManagedIdentity: sampleManagedIdentityAlias,
			},
			managedIdentityWorkspaces: []models.Workspace{{}},
			expectErrorCode:           errors.EConflict,
		},
		{
			name: "negative: attempting to delete a source managed identity",
			input: &DeleteManagedIdentityInput{
				ManagedIdentity: sampleSourceIdentity,
			},
			expectErrorCode: errors.EInvalid,
		},
		{
			name: "negative: subject does not have owner role in alias' group",
			input: &DeleteManagedIdentityInput{
				ManagedIdentity: sampleManagedIdentityAlias,
			},
			sourceIdentity: sampleSourceIdentity,
		},
		{
			name: "negative: subject does not have owner role in source group",
			input: &DeleteManagedIdentityInput{
				ManagedIdentity: sampleManagedIdentityAlias,
			},
			sourceIdentity:  sampleSourceIdentity,
			authError:       errors.New("Forbidden", errors.WithErrorCode(errors.EForbidden)),
			expectErrorCode: errors.EForbidden,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockManagedIdentities := db.NewMockManagedIdentities(t)
			mockWorkspaces := db.NewMockWorkspaces(t)
			mockTransactions := db.NewMockTransactions(t)
			mockCaller := auth.NewMockCaller(t)

			mockManagedIdentities.On("GetManagedIdentityByID", mock.Anything, sampleSourceIdentity.Metadata.ID).Return(test.sourceIdentity, nil).Maybe()

			mockCaller.On("GetSubject").Return("mockSubject").Maybe()

			if test.expectErrorCode == "" {

				mockManagedIdentities.On("DeleteManagedIdentity", mock.Anything, test.input.ManagedIdentity).Return(nil)

				mockTransactions.On("BeginTx", mock.Anything).Return(auth.WithCaller(ctx, testUserCaller()), nil)
				mockTransactions.On("RollbackTx", mock.Anything).Return(nil)
				mockTransactions.On("CommitTx", mock.Anything).Return(nil)
			}

			if !test.input.Force {
				mockWorkspaces.On("GetWorkspacesForManagedIdentity", mock.Anything, sampleManagedIdentityAlias.Metadata.ID).Return(test.managedIdentityWorkspaces, nil).Maybe()
			}

			if test.sourceIdentity != nil {
				mockCaller.On("RequirePermission", mock.Anything, models.DeleteManagedIdentityPermission, mock.Anything).Return(test.authError).Maybe()
			}

			mockCaller.On("RequirePermission", mock.Anything, models.DeleteManagedIdentityPermission, mock.Anything).Return(test.authError).Maybe()

			dbClient := &db.Client{
				ManagedIdentities: mockManagedIdentities,
				Workspaces:        mockWorkspaces,
				Transactions:      mockTransactions,
			}

			rec := audittest.Stub(t, dbClient)

			logger, _ := logger.NewForTest()
			service := NewService(logger, dbClient, nil, nil, nil)

			err := service.DeleteManagedIdentityAlias(auth.WithCaller(ctx, mockCaller), test.input)

			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			require.Equal(t, []audit.Action{audit.ActionManagedIdentityAliasDelete}, rec.Actions())
			requireActivityEvent(t, rec, &models.ActivityEvent{
				Action:        models.ActionDeleteChildResource,
				TargetType:    models.TargetGroup,
				TargetID:      "some-group-id",
				NamespacePath: ptr.String("some/resource"),
				Payload:       []byte(`{"name":"a-managed-identity-alias-to-delete","id":"` + testAliasID + `","type":"MANAGED_IDENTITY"}`),
			})
		})
	}
}

func TestCreateManagedIdentity(t *testing.T) {
	mockSubject := "mockSubject"

	sampleManagedIdentity := &models.ManagedIdentity{
		Metadata: models.ResourceMetadata{
			ID:  testManagedIdentityID,
			TRN: trn.TypeManagedIdentity.Build("some/resource/path"),
		},
		Name:        "a-managed-identity",
		Description: "this is a managed identity being created",
		GroupID:     "some-group-id",
		Data:        []byte("some-data"),
		CreatedBy:   mockCallerActor().WithSubject(mockSubject),
		Type:        models.ManagedIdentityAWSFederated,
	}

	sampleServiceAccount := &models.ServiceAccount{
		Metadata: models.ResourceMetadata{
			ID:  "some-service-account-id",
			TRN: trn.TypeServiceAccount.Build("some/resource/service-account"),
		},
	}

	createIdentityInput := &models.ManagedIdentity{
		Name:        "a-managed-identity",
		Description: "this is a managed identity being created",
		GroupID:     "some-group-id",
		CreatedBy:   mockCallerActor().WithSubject(mockSubject),
		Type:        models.ManagedIdentityAWSFederated,
		Data:        []byte{},
	}

	createAccessRuleInput := &models.ManagedIdentityAccessRule{
		ManagedIdentityID:        sampleManagedIdentity.Metadata.ID,
		Type:                     models.ManagedIdentityAccessRuleEligiblePrincipals,
		RunStage:                 models.JobPlanType,
		AllowedUserIDs:           []string{"user-1-id", "user-2-id"},
		AllowedServiceAccountIDs: []string{"service-account-1-id"},
		AllowedTeamIDs:           []string{"team-1-id"},
	}

	type testCase struct {
		authError                   error
		input                       *CreateManagedIdentityInput
		existingServiceAccount      *models.ServiceAccount
		name                        string
		expectErrorCode             errors.CodeType
		expectError                 string
		limit                       int
		injectMIPerGroup            int32
		exceedsLimit                bool
		setManagedIdentityDataError error
	}

	testCases := []testCase{
		{
			name: "positive: successfully create a managed identity",
			input: &CreateManagedIdentityInput{
				Type:        models.ManagedIdentityAWSFederated,
				Name:        "a-managed-identity",
				Description: "this is a managed identity being created",
				GroupID:     "some-group-id",
				Data:        []byte("some-data"),
				AccessRules: []struct {
					Type                      models.ManagedIdentityAccessRuleType
					RunStage                  models.JobType
					ModuleAttestationPolicies []models.ManagedIdentityAccessRuleModuleAttestationPolicy
					AllowedUserIDs            []string
					AllowedServiceAccountIDs  []string
					AllowedTeamIDs            []string
					VerifyStateLineage        bool
				}{
					{
						Type:                     models.ManagedIdentityAccessRuleEligiblePrincipals,
						RunStage:                 models.JobPlanType,
						AllowedUserIDs:           []string{"user-1-id", "user-2-id"},
						AllowedServiceAccountIDs: []string{"service-account-1-id"},
						AllowedTeamIDs:           []string{"team-1-id"},
					},
				},
			},
			existingServiceAccount: sampleServiceAccount,
			limit:                  5,
			injectMIPerGroup:       5,
		},
		{
			name: "negative: service account in access policy does not exist",
			input: &CreateManagedIdentityInput{
				Type:        models.ManagedIdentityAWSFederated,
				Name:        "a-managed-identity",
				Description: "this is a managed identity being created",
				GroupID:     "some-group-id",
				Data:        []byte("some-data"),
				AccessRules: []struct {
					Type                      models.ManagedIdentityAccessRuleType
					RunStage                  models.JobType
					ModuleAttestationPolicies []models.ManagedIdentityAccessRuleModuleAttestationPolicy
					AllowedUserIDs            []string
					AllowedServiceAccountIDs  []string
					AllowedTeamIDs            []string
					VerifyStateLineage        bool
				}{
					{
						Type:                     models.ManagedIdentityAccessRuleEligiblePrincipals,
						RunStage:                 models.JobPlanType,
						AllowedUserIDs:           []string{"user-1-id", "user-2-id"},
						AllowedServiceAccountIDs: []string{"non-existent-service-account"},
						AllowedTeamIDs:           []string{"team-1-id"},
					},
				},
			},
			expectErrorCode:  errors.ENotFound,
			expectError:      "service account with ID non-existent-service-account not found in group some/resource or its parent groups",
			limit:            5, // enables mock On calls
			injectMIPerGroup: 5,
		},
		{
			name: "negative: service account in access policy is outside group scope",
			input: &CreateManagedIdentityInput{
				Type:        models.ManagedIdentityAWSFederated,
				Name:        "a-managed-identity",
				Description: "this is a managed identity being created",
				GroupID:     "some-group-id",
				Data:        []byte("some-data"),
				AccessRules: []struct {
					Type                      models.ManagedIdentityAccessRuleType
					RunStage                  models.JobType
					ModuleAttestationPolicies []models.ManagedIdentityAccessRuleModuleAttestationPolicy
					AllowedUserIDs            []string
					AllowedServiceAccountIDs  []string
					AllowedTeamIDs            []string
					VerifyStateLineage        bool
				}{
					{
						Type:                     models.ManagedIdentityAccessRuleEligiblePrincipals,
						RunStage:                 models.JobPlanType,
						AllowedUserIDs:           []string{"user-1-id", "user-2-id"},
						AllowedServiceAccountIDs: []string{"outside-scope-1"},
						AllowedTeamIDs:           []string{"team-1-id"},
					},
				},
			},
			existingServiceAccount: &models.ServiceAccount{
				Metadata: models.ResourceMetadata{
					ID:  "outside-scope-1",
					TRN: trn.TypeServiceAccount.Build("outside/scope/service-account"),
				},
			},
			expectErrorCode:  errors.ENotFound,
			expectError:      "service account with ID outside-scope-1 not found in group some/resource or its parent groups",
			limit:            5, // enables mock On calls
			injectMIPerGroup: 5,
		},
		{
			name: "negative: unsupported managed identity type",
			input: &CreateManagedIdentityInput{
				Type:    "unknown-type",
				GroupID: "some-group-id",
			},
			expectErrorCode: errors.EInvalid,
			expectError:     "managed identity with type unknown-type is not supported",
		},
		{
			name: "negative: managed identity has an invalid name",
			input: &CreateManagedIdentityInput{
				Type:    models.ManagedIdentityAWSFederated,
				Name:    "-invalid-name-",
				GroupID: "some-group-id",
			},
			expectErrorCode: errors.EInvalid,
			expectError:     "Invalid name, name can only include lowercase letters and numbers with - and _ supported in non leading or trailing positions. Max length is 64 characters.",
		},
		{
			name: "negative: managed identity has an invalid host",
			input: &CreateManagedIdentityInput{
				Type:        models.ManagedIdentityAWSFederated,
				Name:        "a-managed-identity",
				Description: "this is a managed identity being created",
				GroupID:     "some-group-id",
				Data:        []byte("some-data"),
			},
			existingServiceAccount: sampleServiceAccount,
			//limit:                       5,
			injectMIPerGroup:            5,
			setManagedIdentityDataError: errors.New("host invalid", errors.WithErrorCode(errors.EInvalid)),
			expectErrorCode:             errors.EInvalid,
			expectError:                 "failed to set managed identity data: host invalid",
		},
		{
			name: "negative: subject does not have perms for group",
			input: &CreateManagedIdentityInput{
				Type:    models.ManagedIdentityAWSFederated,
				Name:    "a-managed-identity",
				GroupID: "some-group-id",
			},
			authError:       errors.New("Forbidden", errors.WithErrorCode(errors.EForbidden)),
			expectErrorCode: errors.EForbidden,
			expectError:     "Forbidden",
		},
		{
			name: "exceeds limit",
			input: &CreateManagedIdentityInput{
				Type:        models.ManagedIdentityAWSFederated,
				Name:        "a-managed-identity",
				Description: "this is a managed identity being created",
				GroupID:     "some-group-id",
				Data:        []byte("some-data"),
				AccessRules: []struct {
					Type                      models.ManagedIdentityAccessRuleType
					RunStage                  models.JobType
					ModuleAttestationPolicies []models.ManagedIdentityAccessRuleModuleAttestationPolicy
					AllowedUserIDs            []string
					AllowedServiceAccountIDs  []string
					AllowedTeamIDs            []string
					VerifyStateLineage        bool
				}{
					{
						Type:                     models.ManagedIdentityAccessRuleEligiblePrincipals,
						RunStage:                 models.JobPlanType,
						AllowedUserIDs:           []string{"user-1-id", "user-2-id"},
						AllowedServiceAccountIDs: []string{"service-account-1-id"},
						AllowedTeamIDs:           []string{"team-1-id"},
					},
				},
			},
			existingServiceAccount: sampleServiceAccount,
			limit:                  5,
			injectMIPerGroup:       6,
			exceedsLimit:           true,
			expectErrorCode:        errors.EInvalid,
			expectError:            "for limit ResourceLimitManagedIdentitiesPerGroup: value 6 exceeds limit of 5",
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockManagedIdentities := db.NewMockManagedIdentities(t)
			mockServiceAccounts := db.NewMockServiceAccounts(t)
			mockTransactions := db.NewMockTransactions(t)
			mockDelegate := NewMockDelegate(t)
			mockCaller := auth.NewMockCaller(t)
			mockCaller.On("UnauthorizedError", mock.Anything, false).Return(errors.New("not found", errors.WithErrorCode(errors.ENotFound))).Maybe()
			mockCaller.On("RequireAccessToInheritableResource", mock.Anything, types.ServiceAccountModelType, mock.Anything).Return(nil).Maybe()
			mockResourceLimits := db.NewMockResourceLimits(t)

			mockManagedIdentities.On("CreateManagedIdentity", mock.Anything, createIdentityInput).Return(sampleManagedIdentity, nil).Maybe()
			mockManagedIdentities.On("UpdateManagedIdentity", mock.Anything, sampleManagedIdentity).Return(sampleManagedIdentity, nil).Maybe()
			createdAccessRule := *createAccessRuleInput
			createdAccessRule.Metadata.ID = testAccessRuleID
			mockManagedIdentities.On("CreateManagedIdentityAccessRule", mock.Anything, createAccessRuleInput).Return(&createdAccessRule, nil).Maybe()

			mockServiceAccounts.On("GetServiceAccountByID", mock.Anything, mock.Anything).Return(test.existingServiceAccount, nil).Maybe()

			mockTransactions.On("BeginTx", mock.Anything).Return(auth.WithCaller(ctx, testUserCaller()), nil).Maybe()
			mockTransactions.On("RollbackTx", mock.Anything).Return(nil).Maybe()
			mockTransactions.On("CommitTx", mock.Anything).Return(nil).Maybe()

			mockDelegate.On("SetManagedIdentityData", mock.Anything, sampleManagedIdentity, sampleManagedIdentity.Data).Return(test.setManagedIdentityDataError).Maybe()

			mockCaller.On("RequirePermission", mock.Anything, models.CreateManagedIdentityPermission, mock.Anything).Return(test.authError)

			mockCaller.On("GetActor").Return(mockCallerActor().WithSubject("mockSubject")).Maybe()

			// Called inside transaction to check resource limits.
			if test.limit > 0 {
				mockManagedIdentities.On("GetManagedIdentities", mock.Anything, &db.GetManagedIdentitiesInput{
					Filter: &db.ManagedIdentityFilter{
						NamespacePaths: []string{"some/resource"},
					},
					PaginationOptions: &pagination.Options{
						First: ptr.Int32(0),
					},
				}).Return(func(ctx context.Context, input *db.GetManagedIdentitiesInput) *db.ManagedIdentitiesResult {
					_ = ctx
					_ = input

					return &db.ManagedIdentitiesResult{
						PageInfo: &pagination.PageInfo{
							TotalCount: pagination.StaticCount(test.injectMIPerGroup),
						},
					}
				}, nil)

				mockResourceLimits.On("GetResourceLimit", mock.Anything, mock.Anything).
					Return(&models.ResourceLimit{Value: test.limit}, nil)
			}

			dbClient := &db.Client{
				ManagedIdentities: mockManagedIdentities,
				ServiceAccounts:   mockServiceAccounts,
				Transactions:      mockTransactions,
				ResourceLimits:    mockResourceLimits,
			}

			delegateMap := map[models.ManagedIdentityType]Delegate{
				models.ManagedIdentityAWSFederated:     mockDelegate,
				models.ManagedIdentityAzureFederated:   mockDelegate,
				models.ManagedIdentityTharsisFederated: mockDelegate,
			}

			rec := audittest.Stub(t, dbClient)

			logger, _ := logger.NewForTest()
			service := NewService(logger, dbClient, limits.NewLimitChecker(dbClient), delegateMap, nil)

			identity, err := service.CreateManagedIdentity(auth.WithCaller(ctx, mockCaller), test.input)

			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				assert.Equal(t, test.expectError, errors.ErrorMessage(err))
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			assert.Equal(t, sampleManagedIdentity, identity)

			// The rules created with the identity are audited, but have no activity event of their own.
			require.Equal(t, []audit.Action{audit.ActionManagedIdentityCreate, audit.ActionManagedIdentityAccessRuleCreate}, rec.Actions())
			assert.JSONEq(t, `{"type":"aws_federated"}`, string(rec.Event(audit.ActionManagedIdentityCreate).Details))
			assert.JSONEq(t, `{"type":"eligible_principals","run_stage":"plan","allowed_user_ids":["user-1-id","user-2-id"],`+
				`"allowed_service_account_ids":["service-account-1-id"],"allowed_team_ids":["team-1-id"]}`,
				string(rec.Event(audit.ActionManagedIdentityAccessRuleCreate).Details))
			requireActivityEvent(t, rec, &models.ActivityEvent{
				Action:        models.ActionCreate,
				TargetType:    models.TargetManagedIdentity,
				TargetID:      testManagedIdentityID,
				NamespacePath: ptr.String("some/resource"),
			})
		})
	}
}

func TestGetManagedIdentitiesByIDs(t *testing.T) {
	sampleManagedIdentity := models.ManagedIdentity{
		Metadata: models.ResourceMetadata{
			ID:  testManagedIdentityID,
			TRN: trn.TypeManagedIdentity.Build("some-group/some-identity"),
		},
		GroupID: "some-group-id",
	}

	inputList := []string{
		testManagedIdentityID,
	}

	type testCase struct {
		authError       error
		dbInput         *db.GetManagedIdentitiesInput
		expectResult    *db.ManagedIdentitiesResult
		name            string
		expectErrorCode errors.CodeType
		inputIDList     []string
		// expectHidden is set when the caller can't view the identities, which are left out.
		expectHidden bool
	}

	testCases := []testCase{
		{
			name:        "positive: successfully return a list of managed identities",
			inputIDList: inputList,
			dbInput: &db.GetManagedIdentitiesInput{
				Filter: &db.ManagedIdentityFilter{
					ManagedIdentityIDs: inputList,
				},
			},
			expectResult: &db.ManagedIdentitiesResult{
				ManagedIdentities: []models.ManagedIdentity{sampleManagedIdentity},
			},
		},
		{
			name:        "an identity the caller can't view is left out",
			inputIDList: inputList,
			dbInput: &db.GetManagedIdentitiesInput{
				Filter: &db.ManagedIdentityFilter{
					ManagedIdentityIDs: inputList,
				},
			},
			expectResult: &db.ManagedIdentitiesResult{
				ManagedIdentities: []models.ManagedIdentity{sampleManagedIdentity},
			},
			authError:    errors.New("Forbidden", errors.WithErrorCode(errors.EForbidden)),
			expectHidden: true,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockManagedIdentities := db.NewMockManagedIdentities(t)
			mockCaller := auth.NewMockCaller(t)

			mockManagedIdentities.On("GetManagedIdentities", mock.Anything, test.dbInput).Return(test.expectResult, nil)

			mockCaller.On("RequireAccessToInheritableResource", mock.Anything, types.ManagedIdentityModelType, mock.Anything).Return(test.authError)

			dbClient := &db.Client{
				ManagedIdentities: mockManagedIdentities,
			}

			service := NewService(nil, dbClient, nil, nil, nil)

			result, err := service.GetManagedIdentitiesByIDs(auth.WithCaller(ctx, mockCaller), test.inputIDList)

			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if test.expectHidden {
				assert.Empty(t, result)
				return
			}
			assert.Equal(t, test.expectResult.ManagedIdentities, result)
		})
	}
}

func TestUpdateManagedIdentity(t *testing.T) {
	sampleManagedIdentity := &models.ManagedIdentity{
		Metadata: models.ResourceMetadata{
			ID:  testManagedIdentityID,
			TRN: trn.TypeManagedIdentity.Build("some/resource/path"),
		},
		Name:        "a-managed-identity",
		Description: "old-description",
		GroupID:     "some-group-id",
		Data:        []byte("this is old data"),
		Type:        models.ManagedIdentityAWSFederated,
	}

	type testCase struct {
		authError                   error
		setManagedIdentityDataError error
		existingManagedIdentity     *models.ManagedIdentity
		expectManagedIdentity       *models.ManagedIdentity
		input                       *UpdateManagedIdentityInput
		name                        string
		expectErrorCode             errors.CodeType
		expectError                 string
	}

	testCases := []testCase{
		{
			name: "positive: successfully update a managed identity",
			input: &UpdateManagedIdentityInput{
				ID:          testManagedIdentityID,
				Description: ptr.String("This is an updated description"),
				Data:        []byte("this is new data"),
			},
			existingManagedIdentity: sampleManagedIdentity,
			expectManagedIdentity: &models.ManagedIdentity{
				Metadata: models.ResourceMetadata{
					ID:  testManagedIdentityID,
					TRN: trn.TypeManagedIdentity.Build("some/resource/path"),
				},
				Name:        "a-managed-identity",
				Description: "This is an updated description",
				GroupID:     "some-group-id",
				Data:        []byte("this is new data"),
				Type:        models.ManagedIdentityAWSFederated,
			},
		},
		{
			name: "negative: set managed identity data fails validation",
			input: &UpdateManagedIdentityInput{
				ID:          testManagedIdentityID,
				Description: ptr.String("This is an updated description"),
				Data:        []byte("this is new data"),
			},
			setManagedIdentityDataError: errors.New("host invalid", errors.WithErrorCode(errors.EInvalid)),
			expectErrorCode:             errors.EInvalid,
			expectError:                 "failed to set managed identity data: host invalid",
			existingManagedIdentity:     sampleManagedIdentity,
		},
		{
			name: "negative: updated description is too long",
			input: &UpdateManagedIdentityInput{
				ID:          testManagedIdentityID,
				Description: ptr.String(strings.Repeat("really long description", 20)),
				Data:        []byte("this is new data"),
			},
			expectErrorCode:         errors.EInvalid,
			expectError:             "invalid description, cannot be greater than 100 characters",
			existingManagedIdentity: sampleManagedIdentity,
		},
		{
			name: "negative: managed identity being updated doesn't exist",
			input: &UpdateManagedIdentityInput{
				ID:          "non-existent-id",
				Description: ptr.String("This is an updated description"),
				Data:        []byte("this is new data"),
			},
			expectErrorCode: errors.ENotFound,
			expectError:     "not found",
		},
		{
			name: "negative: attempting to update a managed identity alias",
			input: &UpdateManagedIdentityInput{
				ID:          testManagedIdentityID,
				Description: ptr.String("This is an updated description"),
				Data:        []byte("this is new data"),
			},
			existingManagedIdentity: &models.ManagedIdentity{
				AliasSourceID: &sampleManagedIdentity.Metadata.ID,
			},
			expectErrorCode: errors.EInvalid,
			expectError:     "Only a source managed identity can be updated, not an alias",
		},
		{
			name: "negative: subject does not have access to group",
			input: &UpdateManagedIdentityInput{
				ID:          testManagedIdentityID,
				Description: ptr.String("This is an updated description"),
				Data:        []byte("this is new data"),
			},
			existingManagedIdentity: sampleManagedIdentity,
			authError:               errors.New("Forbidden", errors.WithErrorCode(errors.EForbidden)),
			expectErrorCode:         errors.EForbidden,
			expectError:             "Forbidden",
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockManagedIdentities := db.NewMockManagedIdentities(t)
			mockTransactions := db.NewMockTransactions(t)
			mockDelegate := NewMockDelegate(t)
			mockCaller := auth.NewMockCaller(t)
			mockCaller.On("UnauthorizedError", mock.Anything, false).Return(errors.New("not found", errors.WithErrorCode(errors.ENotFound))).Maybe()

			if test.expectErrorCode == "" || test.setManagedIdentityDataError != nil {
				mockDelegate.On("SetManagedIdentityData", mock.Anything, test.existingManagedIdentity, test.input.Data).
					Run(func(args mock.Arguments) {
						if test.setManagedIdentityDataError == nil {
							args.Get(1).(*models.ManagedIdentity).Data = args.Get(2).([]byte)
						}
					}).
					Return(test.setManagedIdentityDataError)
			}

			if test.expectErrorCode == "" {
				mockManagedIdentities.On("UpdateManagedIdentity", mock.Anything, test.existingManagedIdentity).Return(test.expectManagedIdentity, nil)

				mockCaller.On("GetSubject").Return("mockSubject").Maybe()

				mockTransactions.On("BeginTx", mock.Anything).Return(auth.WithCaller(ctx, testUserCaller()), nil)
				mockTransactions.On("RollbackTx", mock.Anything).Return(nil)
				mockTransactions.On("CommitTx", mock.Anything).Return(nil)
			}

			mockManagedIdentities.On("GetManagedIdentityByID", mock.Anything, test.input.ID).Return(test.existingManagedIdentity, nil)

			if test.existingManagedIdentity != nil {
				mockCaller.On("RequirePermission", mock.Anything, models.UpdateManagedIdentityPermission, mock.Anything).Return(test.authError)
			}

			dbClient := &db.Client{
				ManagedIdentities: mockManagedIdentities,
				Transactions:      mockTransactions,
			}

			delegateMap := map[models.ManagedIdentityType]Delegate{
				models.ManagedIdentityAWSFederated:     mockDelegate,
				models.ManagedIdentityAzureFederated:   mockDelegate,
				models.ManagedIdentityTharsisFederated: mockDelegate,
			}

			rec := audittest.Stub(t, dbClient)

			logger, _ := logger.NewForTest()
			service := NewService(logger, dbClient, nil, delegateMap, nil)

			identity, err := service.UpdateManagedIdentity(auth.WithCaller(ctx, mockCaller), test.input)

			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				assert.Equal(t, test.expectError, errors.ErrorMessage(err))
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			assert.Equal(t, test.expectManagedIdentity, identity)

			require.Equal(t, []audit.Action{audit.ActionManagedIdentityUpdate}, rec.Actions())
			// The mock delegate's data isn't base64 JSON, so only the type is recorded alongside the changed fields.
			assert.JSONEq(t, `{"changed_fields":["description","data"],"type":"aws_federated"}`, string(rec.Event(audit.ActionManagedIdentityUpdate).Details))
			requireActivityEvent(t, rec, &models.ActivityEvent{
				Action:        models.ActionUpdate,
				TargetType:    models.TargetManagedIdentity,
				TargetID:      testManagedIdentityID,
				NamespacePath: ptr.String("some/resource"),
			})
		})
	}
}

func TestGetManagedIdentityAccessRules(t *testing.T) {
	sampleManagedIdentity := &models.ManagedIdentity{
		Metadata: models.ResourceMetadata{
			ID:  testManagedIdentityID,
			TRN: trn.TypeManagedIdentity.Build("some/resource/path"),
		},
		Name:        "a-managed-identity",
		Description: "old-description",
		GroupID:     "some-group-id",
		Data:        []byte("this is old data"),
		Type:        models.ManagedIdentityAWSFederated,
	}

	sampleAccessRules := []models.ManagedIdentityAccessRule{
		{
			Metadata: models.ResourceMetadata{
				ID: "some-access-rule",
			},
			Type:                     models.ManagedIdentityAccessRuleEligiblePrincipals,
			RunStage:                 models.JobPlanType,
			ManagedIdentityID:        sampleManagedIdentity.Metadata.ID,
			AllowedUserIDs:           []string{"user-id-1"},
			AllowedServiceAccountIDs: []string{"service-account-id-1"},
			AllowedTeamIDs:           []string{"team-id-1"},
		},
	}

	type testCase struct {
		authError         error
		input             *models.ManagedIdentity
		dbInput           *db.GetManagedIdentityAccessRulesInput
		dbResult          *db.ManagedIdentityAccessRulesResult
		name              string
		expectErrorCode   errors.CodeType
		expectAccessRules []models.ManagedIdentityAccessRule
	}

	testCases := []testCase{
		{
			name:  "positive: successfully return managed identity access rules",
			input: sampleManagedIdentity,
			dbInput: &db.GetManagedIdentityAccessRulesInput{
				Filter: &db.ManagedIdentityAccessRuleFilter{
					ManagedIdentityIDs: []string{sampleManagedIdentity.Metadata.ID},
				},
			},
			expectAccessRules: sampleAccessRules,
			dbResult: &db.ManagedIdentityAccessRulesResult{
				ManagedIdentityAccessRules: sampleAccessRules,
			},
		},
		{
			name:  "negative: subject does have access to group resource",
			input: sampleManagedIdentity,
			dbInput: &db.GetManagedIdentityAccessRulesInput{
				Filter: &db.ManagedIdentityAccessRuleFilter{
					ManagedIdentityIDs: []string{sampleManagedIdentity.Metadata.ID},
				},
			},
			authError: errors.New("Forbidden", errors.WithErrorCode(errors.EForbidden)),
			dbResult: &db.ManagedIdentityAccessRulesResult{
				ManagedIdentityAccessRules: sampleAccessRules,
			},
			expectErrorCode: errors.EForbidden,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockManagedIdentities := db.NewMockManagedIdentities(t)
			mockCaller := auth.NewMockCaller(t)

			mockManagedIdentities.On("GetManagedIdentityAccessRules", mock.Anything, test.dbInput).Return(test.dbResult, nil).Maybe()

			mockCaller.On("RequireAccessToInheritableResource", mock.Anything, types.ManagedIdentityModelType, mock.Anything).Return(test.authError)

			dbClient := &db.Client{
				ManagedIdentities: mockManagedIdentities,
			}

			service := NewService(nil, dbClient, nil, nil, nil)

			rules, err := service.GetManagedIdentityAccessRules(auth.WithCaller(ctx, mockCaller), test.input)

			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			assert.Equal(t, test.expectAccessRules, rules)
		})
	}
}

func TestGetManagedIdentityAccessRulesByIDs(t *testing.T) {
	sampleAccessRules := []models.ManagedIdentityAccessRule{
		{
			Metadata: models.ResourceMetadata{
				ID: "an-access-rule-1",
			},
			Type:              models.ManagedIdentityAccessRuleEligiblePrincipals,
			RunStage:          models.JobApplyType,
			ManagedIdentityID: testManagedIdentityID,
			AllowedUserIDs:    []string{"some-user-1"},
		},
	}

	sampleIdentitiesResult := &db.ManagedIdentitiesResult{
		ManagedIdentities: []models.ManagedIdentity{
			{
				Metadata: models.ResourceMetadata{
					ID:  testManagedIdentityID,
					TRN: trn.TypeManagedIdentity.Build("some-group/some-identity"),
				},
				GroupID: "some-group-id",
			},
		},
	}

	idList := []string{"access-rule-id-1", "access-rule-id-2"}

	type testCase struct {
		authError         error
		name              string
		expectErrorCode   errors.CodeType
		inputIDList       []string
		ruleDBInput       *db.GetManagedIdentityAccessRulesInput
		identityDBInput   *db.GetManagedIdentitiesInput
		dbResult          *db.ManagedIdentityAccessRulesResult
		expectAccessRules []models.ManagedIdentityAccessRule
	}

	testCases := []testCase{
		{
			name:        "positive: successfully return managed identity access rules",
			inputIDList: idList,
			ruleDBInput: &db.GetManagedIdentityAccessRulesInput{
				Filter: &db.ManagedIdentityAccessRuleFilter{
					ManagedIdentityAccessRuleIDs: idList,
				},
			},
			identityDBInput: &db.GetManagedIdentitiesInput{
				Filter: &db.ManagedIdentityFilter{
					ManagedIdentityIDs: []string{sampleAccessRules[0].ManagedIdentityID},
				},
			},
			dbResult: &db.ManagedIdentityAccessRulesResult{
				ManagedIdentityAccessRules: sampleAccessRules,
			},
			expectAccessRules: sampleAccessRules,
		},
		{
			name:        "the rules of an identity the caller can't view are left out",
			inputIDList: idList,
			ruleDBInput: &db.GetManagedIdentityAccessRulesInput{
				Filter: &db.ManagedIdentityAccessRuleFilter{
					ManagedIdentityAccessRuleIDs: idList,
				},
			},
			identityDBInput: &db.GetManagedIdentitiesInput{
				Filter: &db.ManagedIdentityFilter{
					ManagedIdentityIDs: []string{sampleAccessRules[0].ManagedIdentityID},
				},
			},
			dbResult: &db.ManagedIdentityAccessRulesResult{
				ManagedIdentityAccessRules: sampleAccessRules,
			},
			authError: errors.New("Forbidden", errors.WithErrorCode(errors.EForbidden)),
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockManagedIdentities := db.NewMockManagedIdentities(t)
			mockCaller := auth.NewMockCaller(t)

			mockManagedIdentities.On("GetManagedIdentityAccessRules", mock.Anything, test.ruleDBInput).Return(test.dbResult, nil)
			mockManagedIdentities.On("GetManagedIdentities", mock.Anything, test.identityDBInput).Return(sampleIdentitiesResult, nil)

			mockCaller.On("RequireAccessToInheritableResource", mock.Anything, types.ManagedIdentityModelType, mock.Anything).Return(test.authError)

			dbClient := &db.Client{
				ManagedIdentities: mockManagedIdentities,
			}

			service := NewService(nil, dbClient, nil, nil, nil)

			rules, err := service.GetManagedIdentityAccessRulesByIDs(auth.WithCaller(ctx, mockCaller), test.inputIDList)

			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			assert.Equal(t, test.expectAccessRules, rules)
		})
	}
}

func TestGetManagedIdentityAccessRule(t *testing.T) {
	sampleManagedIdentity := &models.ManagedIdentity{
		Metadata: models.ResourceMetadata{
			ID: testManagedIdentityID,
		},
		GroupID: "some-group-id",
		Type:    models.ManagedIdentityAWSFederated,
	}

	sampleAccessRule := &models.ManagedIdentityAccessRule{
		Metadata: models.ResourceMetadata{
			ID: "some-access-rule",
		},
		Type:              models.ManagedIdentityAccessRuleEligiblePrincipals,
		RunStage:          models.JobPlanType,
		ManagedIdentityID: sampleManagedIdentity.Metadata.ID,
		AllowedUserIDs:    []string{"user-id-1"},
	}

	type testCase struct {
		authError        error
		expectAccessRule *models.ManagedIdentityAccessRule
		searchID         string
		name             string
		expectErrorCode  errors.CodeType
	}

	testCases := []testCase{
		{
			name:             "positive: successfully return a managed identity access rule",
			expectAccessRule: sampleAccessRule,
			searchID:         sampleAccessRule.Metadata.ID,
		},
		{
			name:            "negative: access rule doesn't exist",
			expectErrorCode: errors.ENotFound,
			searchID:        "unknown-access-rule-id",
		},
		{
			name:             "negative: subject does not have access to group resource",
			searchID:         sampleAccessRule.Metadata.ID,
			expectAccessRule: sampleAccessRule,
			authError:        errors.New("Forbidden", errors.WithErrorCode(errors.EForbidden)),
			expectErrorCode:  errors.EForbidden,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockManagedIdentities := db.NewMockManagedIdentities(t)
			mockCaller := auth.NewMockCaller(t)
			mockCaller.On("UnauthorizedError", mock.Anything, false).Return(errors.New("not found", errors.WithErrorCode(errors.ENotFound))).Maybe()

			mockManagedIdentities.On("GetManagedIdentityAccessRuleByID", mock.Anything, test.searchID).Return(test.expectAccessRule, nil)
			mockManagedIdentities.On("GetManagedIdentityByID", mock.Anything, sampleManagedIdentity.Metadata.ID).Return(sampleManagedIdentity, nil).Maybe()

			mockCaller.On("RequireAccessToInheritableResource", mock.Anything, types.ManagedIdentityModelType, mock.Anything).Return(test.authError).Maybe()

			dbClient := &db.Client{
				ManagedIdentities: mockManagedIdentities,
			}

			service := NewService(nil, dbClient, nil, nil, nil)

			rule, err := service.GetManagedIdentityAccessRuleByID(auth.WithCaller(ctx, mockCaller), test.searchID)

			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			assert.Equal(t, test.expectAccessRule, rule)
		})
	}
}

func TestCreateManagedIdentityAccessRule(t *testing.T) {
	sampleManagedIdentity := &models.ManagedIdentity{
		Metadata: models.ResourceMetadata{
			ID:  testManagedIdentityID,
			TRN: trn.TypeManagedIdentity.Build("some/resource/path"),
		},
		GroupID: "some-group-id",
		Type:    models.ManagedIdentityAWSFederated,
	}

	sampleAccessRule := &models.ManagedIdentityAccessRule{
		Metadata: models.ResourceMetadata{
			ID: testAccessRuleID,
		},
		Type:                     models.ManagedIdentityAccessRuleEligiblePrincipals,
		RunStage:                 models.JobApplyType,
		ManagedIdentityID:        sampleManagedIdentity.Metadata.ID,
		AllowedUserIDs:           []string{"user-id-1"},
		AllowedServiceAccountIDs: []string{"service-account-id-1"},
		AllowedTeamIDs:           []string{"team-id-1"},
	}

	sampleServiceAccount := &models.ServiceAccount{
		Metadata: models.ResourceMetadata{
			ID:  "service-account-id-1",
			TRN: trn.TypeServiceAccount.Build("some/resource/service-account"),
		},
	}

	type testCase struct {
		authError               error
		expectAccessRule        *models.ManagedIdentityAccessRule
		existingServiceAccount  *models.ServiceAccount
		existingManagedIdentity *models.ManagedIdentity
		input                   *models.ManagedIdentityAccessRule
		name                    string
		expectErrorCode         errors.CodeType
		limit                   int
		injectRulesPerMI        int32
		exceedsLimit            bool
	}

	testCases := []testCase{
		{
			name:                    "positive: successfully create a managed identity access rule",
			existingManagedIdentity: sampleManagedIdentity,
			existingServiceAccount:  sampleServiceAccount,
			expectAccessRule:        sampleAccessRule,
			input:                   sampleAccessRule,
			limit:                   5,
			injectRulesPerMI:        5,
		},
		{
			name:                    "negative: allowed service account doesn't exist",
			existingManagedIdentity: sampleManagedIdentity,
			input:                   sampleAccessRule,
			expectErrorCode:         errors.ENotFound,
		},
		{
			name:            "negative: managed identity associated with rules doesn't exist",
			input:           sampleAccessRule,
			expectErrorCode: errors.ENotFound,
		},
		{
			name:                    "negative: service account is out of group scope",
			input:                   sampleAccessRule,
			existingManagedIdentity: sampleManagedIdentity,
			existingServiceAccount: &models.ServiceAccount{
				Metadata: models.ResourceMetadata{
					ID:  "service-account-id-1",
					TRN: trn.TypeServiceAccount.Build("out/of/scope/service-account"),
				},
			},
			expectErrorCode: errors.ENotFound,
		},
		{
			name:  "negative: attempting to create access rule for a managed identity alias",
			input: sampleAccessRule,
			existingManagedIdentity: &models.ManagedIdentity{
				AliasSourceID: &sampleManagedIdentity.Metadata.ID,
			},
			expectErrorCode: errors.EInvalid,
		},
		{
			name:                    "negative: subject does not have owner role for group",
			input:                   sampleAccessRule,
			existingManagedIdentity: sampleManagedIdentity,
			authError:               errors.New("Forbidden", errors.WithErrorCode(errors.EForbidden)),
			expectErrorCode:         errors.EForbidden,
		},
		{
			name:                    "exceeds limit",
			existingManagedIdentity: sampleManagedIdentity,
			existingServiceAccount:  sampleServiceAccount,
			expectAccessRule:        sampleAccessRule,
			input:                   sampleAccessRule,
			limit:                   5,
			injectRulesPerMI:        6,
			exceedsLimit:            true,
			expectErrorCode:         errors.EInvalid,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockManagedIdentities := db.NewMockManagedIdentities(t)
			mockServiceAccounts := db.NewMockServiceAccounts(t)
			mockTransactions := db.NewMockTransactions(t)
			mockCaller := auth.NewMockCaller(t)
			mockCaller.On("UnauthorizedError", mock.Anything, false).Return(errors.New("not found", errors.WithErrorCode(errors.ENotFound))).Maybe()
			mockCaller.On("RequireAccessToInheritableResource", mock.Anything, types.ServiceAccountModelType, mock.Anything).Return(nil).Maybe()
			mockResourceLimits := db.NewMockResourceLimits(t)

			if (test.expectErrorCode == "") || test.exceedsLimit {
				mockManagedIdentities.On("CreateManagedIdentityAccessRule", mock.Anything, test.input).Return(test.expectAccessRule, nil)

				mockTransactions.On("BeginTx", mock.Anything).Return(auth.WithCaller(ctx, testUserCaller()), nil)
				mockTransactions.On("RollbackTx", mock.Anything).Return(nil)
				if !test.exceedsLimit {
					mockTransactions.On("CommitTx", mock.Anything).Return(nil)
				}
			}

			mockManagedIdentities.On("GetManagedIdentityByID", mock.Anything, test.input.ManagedIdentityID).Return(test.existingManagedIdentity, nil)

			mockServiceAccounts.On("GetServiceAccountByID", mock.Anything, sampleServiceAccount.Metadata.ID).Return(test.existingServiceAccount, nil).Maybe()

			if test.existingManagedIdentity != nil {
				mockCaller.On("RequirePermission", mock.Anything, models.UpdateManagedIdentityPermission, mock.Anything).Return(test.authError)
			}

			// Called inside transaction to check resource limits.
			if test.limit > 0 {
				mockManagedIdentities.On("GetManagedIdentityAccessRules", mock.Anything, &db.GetManagedIdentityAccessRulesInput{
					Filter: &db.ManagedIdentityAccessRuleFilter{
						ManagedIdentityIDs: []string{sampleManagedIdentity.Metadata.ID},
					},
					PaginationOptions: &pagination.Options{
						First: ptr.Int32(0),
					},
				}).Return(func(ctx context.Context, input *db.GetManagedIdentityAccessRulesInput) *db.ManagedIdentityAccessRulesResult {
					_ = ctx
					_ = input

					return &db.ManagedIdentityAccessRulesResult{
						PageInfo: &pagination.PageInfo{
							TotalCount: pagination.StaticCount(test.injectRulesPerMI),
						},
					}
				}, nil)

				mockResourceLimits.On("GetResourceLimit", mock.Anything, mock.Anything).
					Return(&models.ResourceLimit{Value: test.limit}, nil)
			}

			dbClient := &db.Client{
				ManagedIdentities: mockManagedIdentities,
				ServiceAccounts:   mockServiceAccounts,
				Transactions:      mockTransactions,
				ResourceLimits:    mockResourceLimits,
			}

			rec := audittest.Stub(t, dbClient)

			logger, _ := logger.NewForTest()
			service := NewService(logger, dbClient, limits.NewLimitChecker(dbClient), nil, nil)

			accessRule, err := service.CreateManagedIdentityAccessRule(auth.WithCaller(ctx, mockCaller), test.input)

			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			assert.Equal(t, test.expectAccessRule, accessRule)

			require.Equal(t, []audit.Action{audit.ActionManagedIdentityAccessRuleCreate}, rec.Actions())
			assert.Equal(t, []audit.Target{
				{Type: trn.TypeManagedIdentityAccessRule, ID: testAccessRuleID, GroupPath: "some/resource"},
				{Type: trn.TypeManagedIdentity, ID: testManagedIdentityID, GroupPath: "some/resource"},
			}, rec.Event(audit.ActionManagedIdentityAccessRuleCreate).Targets)
			requireActivityEvent(t, rec, &models.ActivityEvent{
				Action:        models.ActionCreate,
				TargetType:    models.TargetManagedIdentityAccessRule,
				TargetID:      testAccessRuleID,
				NamespacePath: ptr.String("some/resource"),
			})
		})
	}
}

func TestUpdateManagedIdentityAccessRule(t *testing.T) {
	sampleManagedIdentity := &models.ManagedIdentity{
		Metadata: models.ResourceMetadata{
			ID:  testManagedIdentityID,
			TRN: trn.TypeManagedIdentity.Build("some/resource/path"),
		},
		GroupID: "some-group-id",
		Type:    models.ManagedIdentityAWSFederated,
	}

	sampleAccessRule := &models.ManagedIdentityAccessRule{
		Metadata: models.ResourceMetadata{
			ID: testAccessRuleID,
		},
		Type:                     models.ManagedIdentityAccessRuleEligiblePrincipals,
		RunStage:                 models.JobApplyType,
		ManagedIdentityID:        sampleManagedIdentity.Metadata.ID,
		AllowedUserIDs:           []string{"user-id-1"},
		AllowedServiceAccountIDs: []string{"service-account-id-1"},
		AllowedTeamIDs:           []string{"team-id-1"},
	}

	sampleServiceAccount := &models.ServiceAccount{
		Metadata: models.ResourceMetadata{
			ID:  "service-account-id-1",
			TRN: trn.TypeServiceAccount.Build("some/resource/service-account"),
		},
	}

	type testCase struct {
		authError               error
		expectAccessRule        *models.ManagedIdentityAccessRule
		existingServiceAccount  *models.ServiceAccount
		existingManagedIdentity *models.ManagedIdentity
		input                   *models.ManagedIdentityAccessRule
		name                    string
		expectErrorCode         errors.CodeType
	}

	testCases := []testCase{
		{
			name:                    "positive: successfully update a managed identity access rule",
			existingManagedIdentity: sampleManagedIdentity,
			existingServiceAccount:  sampleServiceAccount,
			expectAccessRule:        sampleAccessRule,
			input:                   sampleAccessRule,
		},
		{
			name:                    "negative: allowed service account doesn't exist",
			existingManagedIdentity: sampleManagedIdentity,
			input:                   sampleAccessRule,
			expectErrorCode:         errors.ENotFound,
		},
		{
			name:                    "negative: service account is out of group scope",
			input:                   sampleAccessRule,
			existingManagedIdentity: sampleManagedIdentity,
			existingServiceAccount: &models.ServiceAccount{
				Metadata: models.ResourceMetadata{
					ID:  "service-account-id-1",
					TRN: trn.TypeServiceAccount.Build("out/of/scope/service-account"),
				},
			},
			expectErrorCode: errors.ENotFound,
		},
		{
			name:  "negative: attempting to update access rules for a managed identity alias",
			input: sampleAccessRule,
			existingManagedIdentity: &models.ManagedIdentity{
				AliasSourceID: &sampleManagedIdentity.Metadata.ID,
			},
			expectErrorCode: errors.EInvalid,
		},
		{
			name:                    "negative: subject does not have owner role for group",
			input:                   sampleAccessRule,
			existingManagedIdentity: sampleManagedIdentity,
			authError:               errors.New("Forbidden", errors.WithErrorCode(errors.EForbidden)),
			expectErrorCode:         errors.EForbidden,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockManagedIdentities := db.NewMockManagedIdentities(t)
			mockServiceAccounts := db.NewMockServiceAccounts(t)
			mockTransactions := db.NewMockTransactions(t)
			mockCaller := auth.NewMockCaller(t)
			mockCaller.On("UnauthorizedError", mock.Anything, false).Return(errors.New("not found", errors.WithErrorCode(errors.ENotFound))).Maybe()
			mockCaller.On("RequireAccessToInheritableResource", mock.Anything, types.ServiceAccountModelType, mock.Anything).Return(nil).Maybe()

			if test.expectErrorCode == "" {
				mockManagedIdentities.On("UpdateManagedIdentityAccessRule", mock.Anything, test.input).Return(test.expectAccessRule, nil)

				mockTransactions.On("BeginTx", mock.Anything).Return(auth.WithCaller(ctx, testUserCaller()), nil)
				mockTransactions.On("RollbackTx", mock.Anything).Return(nil)
				mockTransactions.On("CommitTx", mock.Anything).Return(nil)
			}

			mockManagedIdentities.On("GetManagedIdentityByID", mock.Anything, test.input.ManagedIdentityID).Return(test.existingManagedIdentity, nil)

			mockServiceAccounts.On("GetServiceAccountByID", mock.Anything, sampleServiceAccount.Metadata.ID).Return(test.existingServiceAccount, nil).Maybe()

			if test.existingManagedIdentity != nil {
				mockCaller.On("RequirePermission", mock.Anything, models.UpdateManagedIdentityPermission, mock.Anything).Return(test.authError)
			}

			dbClient := &db.Client{
				ManagedIdentities: mockManagedIdentities,
				ServiceAccounts:   mockServiceAccounts,
				Transactions:      mockTransactions,
			}

			rec := audittest.Stub(t, dbClient)

			logger, _ := logger.NewForTest()
			service := NewService(logger, dbClient, nil, nil, nil)

			accessRule, err := service.UpdateManagedIdentityAccessRule(auth.WithCaller(ctx, mockCaller), test.input)

			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			assert.Equal(t, test.expectAccessRule, accessRule)

			require.Equal(t, []audit.Action{audit.ActionManagedIdentityAccessRuleUpdate}, rec.Actions())
			assert.JSONEq(t, `{"type":"eligible_principals","run_stage":"apply","allowed_user_ids":["user-id-1"],`+
				`"allowed_service_account_ids":["service-account-id-1"],"allowed_team_ids":["team-id-1"]}`,
				string(rec.Event(audit.ActionManagedIdentityAccessRuleUpdate).Details))
			requireActivityEvent(t, rec, &models.ActivityEvent{
				Action:        models.ActionUpdate,
				TargetType:    models.TargetManagedIdentityAccessRule,
				TargetID:      testAccessRuleID,
				NamespacePath: ptr.String("some/resource"),
			})
		})
	}
}

func TestDeleteManagedIdentityAccessRule(t *testing.T) {
	sampleManagedIdentity := &models.ManagedIdentity{
		Metadata: models.ResourceMetadata{
			ID:  testManagedIdentityID,
			TRN: trn.TypeManagedIdentity.Build("some/resource/path"),
		},
		GroupID: "some-group-id",
		Type:    models.ManagedIdentityAWSFederated,
	}

	sampleAccessRule := &models.ManagedIdentityAccessRule{
		Metadata: models.ResourceMetadata{
			ID: testAccessRuleID,
		},
		Type:                     models.ManagedIdentityAccessRuleEligiblePrincipals,
		RunStage:                 models.JobApplyType,
		ManagedIdentityID:        sampleManagedIdentity.Metadata.ID,
		AllowedUserIDs:           []string{"user-id-1"},
		AllowedServiceAccountIDs: []string{"service-account-id-1"},
		AllowedTeamIDs:           []string{"team-id-1"},
	}

	type testCase struct {
		authError               error
		existingManagedIdentity *models.ManagedIdentity
		input                   *models.ManagedIdentityAccessRule
		name                    string
		expectErrorCode         errors.CodeType
	}

	testCases := []testCase{
		{
			name:                    "positive: successfully delete a managed identity access rule",
			existingManagedIdentity: sampleManagedIdentity,
			input:                   sampleAccessRule,
		},
		{
			name:            "negative: managed identity associated with access rule doesn't exist",
			input:           sampleAccessRule,
			expectErrorCode: errors.ENotFound,
		},
		{
			name:  "negative: attempting to delete access rule for a managed identity alias",
			input: sampleAccessRule,
			existingManagedIdentity: &models.ManagedIdentity{
				AliasSourceID: &sampleManagedIdentity.Metadata.ID,
			},
			expectErrorCode: errors.EInvalid,
		},
		{
			name:                    "negative: subject does not have owner role for group",
			input:                   sampleAccessRule,
			existingManagedIdentity: sampleManagedIdentity,
			authError:               errors.New("Forbidden", errors.WithErrorCode(errors.EForbidden)),
			expectErrorCode:         errors.EForbidden,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockManagedIdentities := db.NewMockManagedIdentities(t)
			mockTransactions := db.NewMockTransactions(t)
			mockCaller := auth.NewMockCaller(t)
			mockCaller.On("UnauthorizedError", mock.Anything, false).Return(errors.New("not found", errors.WithErrorCode(errors.ENotFound))).Maybe()

			if test.expectErrorCode == "" {
				mockManagedIdentities.On("DeleteManagedIdentityAccessRule", mock.Anything, test.input).Return(nil)

				mockTransactions.On("BeginTx", mock.Anything).Return(auth.WithCaller(ctx, testUserCaller()), nil)
				mockTransactions.On("RollbackTx", mock.Anything).Return(nil)
				mockTransactions.On("CommitTx", mock.Anything).Return(nil)
			}

			mockManagedIdentities.On("GetManagedIdentityByID", mock.Anything, test.input.ManagedIdentityID).Return(test.existingManagedIdentity, nil)

			if test.existingManagedIdentity != nil && !test.existingManagedIdentity.IsAlias() {
				mockCaller.On("RequirePermission", mock.Anything, models.UpdateManagedIdentityPermission, mock.Anything).Return(test.authError)
			}

			dbClient := &db.Client{
				ManagedIdentities: mockManagedIdentities,
				Transactions:      mockTransactions,
			}

			rec := audittest.Stub(t, dbClient)

			logger, _ := logger.NewForTest()
			service := NewService(logger, dbClient, nil, nil, nil)

			err := service.DeleteManagedIdentityAccessRule(auth.WithCaller(ctx, mockCaller), test.input)

			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			require.Equal(t, []audit.Action{audit.ActionManagedIdentityAccessRuleDelete}, rec.Actions())
			requireActivityEvent(t, rec, &models.ActivityEvent{
				Action:        models.ActionDeleteChildResource,
				TargetType:    models.TargetManagedIdentity,
				TargetID:      testManagedIdentityID,
				NamespacePath: ptr.String("some/resource"),
				Payload:       []byte(`{"name":"apply","id":"` + testAccessRuleID + `","type":"MANAGED_IDENTITY_ACCESS_RULE"}`),
			})
		})
	}
}

func TestCreateCredentials(t *testing.T) {
	sampleManagedIdentity := &models.ManagedIdentity{
		Metadata: models.ResourceMetadata{
			ID:  testManagedIdentityID,
			TRN: trn.TypeManagedIdentity.Build("some/resource/path"),
		},
		GroupID: "some-group-id",
		Type:    models.ManagedIdentityAWSFederated,
	}

	// runWith returns a run whose plan and apply nodes were authorized for the given identities.
	runWith := func(planIDs, applyIDs []string) *models.Run {
		return &models.Run{
			Metadata: models.ResourceMetadata{ID: "0193a1b2-0000-7000-8000-00000000e101"},
			Plan:     models.Plan{ManagedIdentityIDs: planIDs},
			Apply:    &models.Apply{ManagedIdentityIDs: applyIDs},
		}
	}
	authorized := []string{sampleManagedIdentity.Metadata.ID}
	// Recorded, but the identity was not among those that passed the rules.
	noneAuthorized := []string{}

	type testCase struct {
		caller                    auth.Caller
		input                     *models.ManagedIdentity
		existingManagedIdentities []models.ManagedIdentity
		jobType                   models.JobType
		jobStatus                 models.JobStatus
		run                       *models.Run
		auditError                error
		name                      string
		expectErrorCode           errors.CodeType
		expectCredentials         []byte
	}

	testCases := []testCase{
		{
			name:                      "positive: plan job creates credentials for an identity authorized on the plan",
			jobType:                   models.JobPlanType,
			run:                       runWith(authorized, nil),
			input:                     sampleManagedIdentity,
			existingManagedIdentities: []models.ManagedIdentity{*sampleManagedIdentity},
			expectCredentials:         []byte("some-credentials"),
		},
		{
			name:                      "positive: apply job creates credentials for an identity authorized on the apply",
			jobType:                   models.JobApplyType,
			run:                       runWith(nil, authorized),
			input:                     sampleManagedIdentity,
			existingManagedIdentities: []models.ManagedIdentity{*sampleManagedIdentity},
			expectCredentials:         []byte("some-credentials"),
		},
		{
			// The credentials are issued, but must not be returned when their audit event can't be written.
			name:                      "negative: audit event fails",
			jobType:                   models.JobPlanType,
			run:                       runWith(authorized, nil),
			input:                     sampleManagedIdentity,
			existingManagedIdentities: []models.ManagedIdentity{*sampleManagedIdentity},
			expectCredentials:         []byte("some-credentials"),
			auditError:                errors.New("outbox unavailable"),
			expectErrorCode:           errors.EInternal,
		},
		{
			// Assigned to the workspace after the run passed its rules.
			name:                      "negative: identity assigned but not authorized on the plan",
			jobType:                   models.JobPlanType,
			run:                       runWith(noneAuthorized, authorized),
			input:                     sampleManagedIdentity,
			existingManagedIdentities: []models.ManagedIdentity{*sampleManagedIdentity},
			expectErrorCode:           errors.EForbidden,
		},
		{
			// Authorized for the plan only: the apply's own authorization is what counts.
			name:                      "negative: identity assigned but not authorized on the apply",
			jobType:                   models.JobApplyType,
			run:                       runWith(authorized, noneAuthorized),
			input:                     sampleManagedIdentity,
			existingManagedIdentities: []models.ManagedIdentity{*sampleManagedIdentity},
			expectErrorCode:           errors.EForbidden,
		},
		{
			// Never recorded: treated as none authorized, even though the identity is assigned.
			name:                      "negative: plan with no recorded identities",
			jobType:                   models.JobPlanType,
			run:                       runWith(nil, nil),
			input:                     sampleManagedIdentity,
			existingManagedIdentities: []models.ManagedIdentity{*sampleManagedIdentity},
			expectErrorCode:           errors.EForbidden,
		},
		{
			name:                      "negative: apply with no recorded identities",
			jobType:                   models.JobApplyType,
			run:                       runWith(nil, nil),
			input:                     sampleManagedIdentity,
			existingManagedIdentities: []models.ManagedIdentity{*sampleManagedIdentity},
			expectErrorCode:           errors.EForbidden,
		},

		{
			// Removed from the workspace mid-run: the authorization no longer applies.
			name:                      "negative: identity authorized but no longer assigned to the workspace",
			jobType:                   models.JobPlanType,
			input:                     sampleManagedIdentity,
			existingManagedIdentities: []models.ManagedIdentity{},
			expectErrorCode:           errors.EUnauthorized,
		},
		{
			// The token outlives the job, but a finished job has no use for credentials.
			name:            "negative: finished job",
			jobType:         models.JobApplyType,
			jobStatus:       models.JobFinished,
			input:           sampleManagedIdentity,
			expectErrorCode: errors.EUnauthorized,
		},
		{
			// An OPA job evaluates policies and never runs Terraform, so it never needs cloud credentials.
			name:            "negative: OPA job",
			jobType:         models.JobOPAType,
			input:           sampleManagedIdentity,
			expectErrorCode: errors.EForbidden,
		},
		{
			name:            "negative: not a job caller",
			caller:          &auth.UserCaller{},
			input:           sampleManagedIdentity,
			expectErrorCode: errors.EForbidden,
		},
		{
			name:            "negative: no caller",
			input:           sampleManagedIdentity,
			expectErrorCode: errors.EUnauthorized,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			sampleJob := &models.Job{
				Metadata: models.ResourceMetadata{
					ID:  testJobID,
					TRN: trn.TypeJob.Build("some/resource/workspace", "some-job-gid"),
				},
				Type:        test.jobType,
				RunID:       "0193a1b2-0000-7000-8000-00000000e101",
				WorkspaceID: testWorkspaceID,
			}
			jobStatus := test.jobStatus
			if jobStatus == "" {
				jobStatus = models.JobRunning
			}
			require.NoError(t, sampleJob.SetStatus(jobStatus))

			caller := test.caller
			if test.jobType != "" {
				caller = &auth.JobCaller{
					Job:         sampleJob,
					JobTRN:      sampleJob.Metadata.TRN,
					RunID:       sampleJob.RunID,
					WorkspaceID: sampleJob.WorkspaceID,
				}
			}
			ctx := auth.WithCaller(context.Background(), caller)

			mockManagedIdentities := db.NewMockManagedIdentities(t)
			mockRuns := db.NewMockRuns(t)
			mockDelegate := NewMockDelegate(t)
			mockTransactions := db.NewMockTransactions(t)
			mockOutbox := db.NewMockAuditEventOutbox(t)

			if test.existingManagedIdentities != nil {
				mockManagedIdentities.On("GetManagedIdentitiesForWorkspace", mock.Anything, sampleJob.WorkspaceID).Return(test.existingManagedIdentities, nil)
			}

			if test.run != nil {
				mockRuns.On("GetRunByID", mock.Anything, sampleJob.RunID).Return(test.run, nil)
			}

			if test.expectCredentials != nil {
				mockDelegate.On("CreateCredentials", mock.Anything, test.input, sampleJob).Return([]byte("some-credentials"), nil)

				mockTransactions.On("BeginTx", mock.Anything).Return(ctx, nil)
				mockTransactions.On("RollbackTx", mock.Anything).Return(nil)
				if test.auditError == nil {
					mockTransactions.On("CommitTx", mock.Anything).Return(nil)
				} else {
					mockOutbox.On("CreateOutboxEvent", mock.Anything, mock.Anything).Return(nil, test.auditError)
				}
			}

			dbClient := &db.Client{
				ManagedIdentities: mockManagedIdentities,
				Runs:              mockRuns,
				Transactions:      mockTransactions,
				AuditEventOutbox:  mockOutbox,
			}

			rec := audittest.Stub(t, dbClient)

			delegateMap := map[models.ManagedIdentityType]Delegate{
				models.ManagedIdentityAWSFederated:     mockDelegate,
				models.ManagedIdentityAzureFederated:   mockDelegate,
				models.ManagedIdentityTharsisFederated: mockDelegate,
			}

			logger, _ := logger.NewForTest()
			service := NewService(logger, dbClient, nil, delegateMap, nil)

			credentials, err := service.CreateCredentials(ctx, test.input)

			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				assert.Nil(t, credentials)
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			assert.Equal(t, test.expectCredentials, credentials)

			require.Equal(t, []audit.Action{audit.ActionManagedIdentityCredentialsIssue}, rec.Actions())
			event := rec.Event(audit.ActionManagedIdentityCredentialsIssue)
			assert.Equal(t, "some/resource/workspace", event.NamespacePathSnapshot)
			assert.Equal(t, audit.ActorTypeJob, event.Actor.Type)
			assert.Equal(t, []audit.Target{
				{Type: trn.TypeManagedIdentity, ID: testManagedIdentityID, GroupPath: "some/resource"},
				{Type: trn.TypeJob, ID: testJobID},
				{Type: trn.TypeRun, ID: "0193a1b2-0000-7000-8000-00000000e101"},
			}, event.Targets)
			assert.JSONEq(t, `{"job_type":"`+string(test.jobType)+`"}`, string(event.Details))
			assert.Empty(t, rec.ActivityEvents())
		})
	}
}

func TestMoveManagedIdentity(t *testing.T) {

	oldParentGroup := &models.Group{
		Metadata: models.ResourceMetadata{
			ID: "old-group-id",
		},
	}

	candidateParentGroup := &models.Group{
		Metadata: models.ResourceMetadata{
			ID: "target-group-id",
		},
	}

	sampleManagedIdentity := &models.ManagedIdentity{
		Metadata: models.ResourceMetadata{
			ID:  testManagedIdentityID,
			TRN: trn.TypeManagedIdentity.Build("some/resource/path"),
		},
		Name:        "a-managed-identity",
		Description: "some-description",
		GroupID:     oldParentGroup.Metadata.ID,
		Data:        []byte("this is some data"),
		Type:        models.ManagedIdentityAWSFederated,
	}

	type testCase struct {
		name                       string
		authError                  error
		targetGroupID              string
		targetGroup                *models.Group
		mover                      *models.ManagedIdentity
		injectMoved                *models.ManagedIdentity
		injectGetManagedIdentities *db.ManagedIdentitiesResult
		injectWorkspacesForMI      []models.Workspace
		limitError                 error
		injectMoveError            error
		expectErrorCode            errors.CodeType
	}

	testCases := []testCase{
		{
			name:          "positive, successfully move a managed identity, no problematic aliases",
			targetGroupID: "target-group-id",
			targetGroup: &models.Group{
				Metadata: models.ResourceMetadata{
					ID: "target-group-id",
				},
				FullPath: "target/group/path",
			},
			mover: &models.ManagedIdentity{
				Metadata: models.ResourceMetadata{
					ID:  testMovedManagedIdentityID,
					TRN: trn.TypeManagedIdentity.Build("old-group-path/mover-name"),
				},
				GroupID: "old-group-id",
			},
			injectWorkspacesForMI: []models.Workspace{
				{
					Metadata: models.ResourceMetadata{
						ID: "workspace-id",
					},
					FullPath: "target/group/path/workspace/path",
				},
			},
			injectMoved: &models.ManagedIdentity{
				Metadata: models.ResourceMetadata{
					ID:  testMovedManagedIdentityID,
					TRN: trn.TypeManagedIdentity.Build("target-group-id/moved-id"),
				},
			},
			// For the positive test case, GetManagedIdentities is hit when checking the resource limit and for aliases.
			injectGetManagedIdentities: &db.ManagedIdentitiesResult{
				PageInfo: &pagination.PageInfo{
					TotalCount: pagination.StaticCount(0),
				},
			},
		},
		{
			name:          "positive, move a managed identity within its tenant",
			targetGroupID: "target-group-id",
			targetGroup: &models.Group{
				Metadata: models.ResourceMetadata{
					ID: "target-group-id",
				},
				FullPath: "old-group-path/target",
			},
			mover: &models.ManagedIdentity{
				Metadata: models.ResourceMetadata{
					ID:  testMovedManagedIdentityID,
					TRN: trn.TypeManagedIdentity.Build("old-group-path/mover-name"),
				},
				GroupID: "old-group-id",
			},
			injectWorkspacesForMI: []models.Workspace{
				{
					Metadata: models.ResourceMetadata{
						ID: "workspace-id",
					},
					FullPath: "old-group-path/target/workspace/path",
				},
			},
			injectMoved: &models.ManagedIdentity{
				Metadata: models.ResourceMetadata{
					ID:  testMovedManagedIdentityID,
					TRN: trn.TypeManagedIdentity.Build("target-group-id/moved-id"),
				},
			},
			// For the positive test case, GetManagedIdentities is hit when checking the resource limit and for aliases.
			injectGetManagedIdentities: &db.ManagedIdentitiesResult{
				PageInfo: &pagination.PageInfo{
					TotalCount: pagination.StaticCount(0),
				},
			},
		},
		{
			name:          "negative: violates limit in new group",
			targetGroupID: "target-group-id",
			targetGroup: &models.Group{
				Metadata: models.ResourceMetadata{
					ID: "target-group-id",
				},
			},
			mover: &models.ManagedIdentity{
				Metadata: models.ResourceMetadata{
					ID:  testMovedManagedIdentityID,
					TRN: trn.TypeManagedIdentity.Build("old-group-path/mover-name"),
				},
				GroupID: "old-group-id",
			},
			injectMoved: &models.ManagedIdentity{
				Metadata: models.ResourceMetadata{
					ID:  testMovedManagedIdentityID,
					TRN: trn.TypeManagedIdentity.Build("target-group-id/moved-id"),
				},
			},
			injectGetManagedIdentities: &db.ManagedIdentitiesResult{
				PageInfo: &pagination.PageInfo{
					TotalCount: pagination.StaticCount(0),
				},
			},
			expectErrorCode: errors.EInvalid,
			limitError:      errors.New("limit exceeded", errors.WithErrorCode(errors.EInvalid)),
		},
		{
			name:          "negative: managed identity being moved doesn't exist",
			targetGroup:   candidateParentGroup,
			targetGroupID: "target-group-id",
			mover: &models.ManagedIdentity{
				Metadata: models.ResourceMetadata{
					ID:  testMovedManagedIdentityID,
					TRN: trn.TypeManagedIdentity.Build("old-group-path/mover-name"),
				},
				GroupID: "old-group-id",
			},
			injectGetManagedIdentities: &db.ManagedIdentitiesResult{
				PageInfo: &pagination.PageInfo{
					TotalCount: pagination.StaticCount(0),
				},
			},
			injectMoveError: errors.New("Not found", errors.WithErrorCode(errors.ENotFound)),
			expectErrorCode: errors.ENotFound,
		},
		{
			name:        "negative: attempting to move a managed identity alias",
			targetGroup: candidateParentGroup,
			mover: &models.ManagedIdentity{
				Metadata: models.ResourceMetadata{
					ID:  testMovedManagedIdentityID,
					TRN: trn.TypeManagedIdentity.Build("some/resource/pat"),
				},
				AliasSourceID: &sampleManagedIdentity.Metadata.ID,
			},
			injectMoved: &models.ManagedIdentity{
				Metadata: models.ResourceMetadata{
					ID:  testMovedManagedIdentityID,
					TRN: trn.TypeManagedIdentity.Build("target-group-id/moved-id"),
				},
			},
			expectErrorCode: errors.EInvalid,
		},
		{
			name:            "negative: subject does not have access to the old group",
			targetGroup:     candidateParentGroup,
			targetGroupID:   "target-group-id",
			mover:           sampleManagedIdentity,
			authError:       errors.New("Forbidden", errors.WithErrorCode(errors.EForbidden)),
			expectErrorCode: errors.EForbidden,
		},
		{
			name:            "negative: subject does not have access to the new group",
			targetGroup:     candidateParentGroup,
			targetGroupID:   "target-group-id",
			mover:           sampleManagedIdentity,
			authError:       errors.New("Forbidden", errors.WithErrorCode(errors.EForbidden)),
			expectErrorCode: errors.EForbidden,
		},
		{
			name:          "a problematic alias in a descendant group",
			targetGroupID: "target-group-id",
			targetGroup: &models.Group{
				Metadata: models.ResourceMetadata{
					ID: "target-group-id",
				},
				FullPath: "target-parent-path/target-group-name",
			},
			mover: &models.ManagedIdentity{
				Metadata: models.ResourceMetadata{
					ID:  testMovedManagedIdentityID,
					TRN: trn.TypeManagedIdentity.Build("old-group-path/mover-name"),
				},
				GroupID: "old-group-id",
			},
			// For negative test cases, GetManagedIdentities is hit when checking for aliases.
			injectGetManagedIdentities: &db.ManagedIdentitiesResult{
				ManagedIdentities: []models.ManagedIdentity{
					{
						Metadata: models.ResourceMetadata{
							ID:  "alias in a descendant group",
							TRN: trn.TypeManagedIdentity.Build("target-parent-path/target-group-name/descendant-name/alias-name"),
						},
						AliasSourceID: ptr.String(testMovedManagedIdentityID),
						GroupID:       "alias-group-id",
					},
				},
			},
			expectErrorCode: errors.EInvalid,
		},
		{
			name:          "a problematic alias in an ancestor group",
			targetGroupID: "target-group-id",
			targetGroup: &models.Group{
				Metadata: models.ResourceMetadata{
					ID: "target-group-id",
				},
				ParentID: "ancestor-group-id",
				FullPath: "ancestor-path/target-group-name",
			},
			mover: &models.ManagedIdentity{
				Metadata: models.ResourceMetadata{
					ID:  testMovedManagedIdentityID,
					TRN: trn.TypeManagedIdentity.Build("old-group-path/mover-name"),
				},
				GroupID: "old-group-id",
			},
			// For negative test cases, GetManagedIdentities is hit when checking for aliases.
			injectGetManagedIdentities: &db.ManagedIdentitiesResult{
				ManagedIdentities: []models.ManagedIdentity{
					{
						Metadata: models.ResourceMetadata{
							ID:  "alias in an ancestor group",
							TRN: trn.TypeManagedIdentity.Build("ancestor-path/alias-name"),
						},
						AliasSourceID: ptr.String(testMovedManagedIdentityID),
						GroupID:       "alias-group-id",
					},
				},
			},
			expectErrorCode: errors.EInvalid,
		},
		{
			name:          "a problematic assignment outside the target group",
			targetGroupID: "target-group-id",
			targetGroup: &models.Group{
				Metadata: models.ResourceMetadata{
					ID: "target-group-id",
				},
				ParentID: "ancestor-group-id",
				FullPath: "ancestor-path/old-group-name",
			},
			mover: &models.ManagedIdentity{
				Metadata: models.ResourceMetadata{
					ID:  testMovedManagedIdentityID,
					TRN: trn.TypeManagedIdentity.Build("old-group-path/mover-name"),
				},
				GroupID: "old-group-id",
			},
			injectWorkspacesForMI: []models.Workspace{
				{
					Metadata: models.ResourceMetadata{
						ID: "workspace-id",
					},
					FullPath: "workspace/outside/target/group",
				},
			},
			// For negative test cases, GetManagedIdentities is hit when checking for aliases.
			injectGetManagedIdentities: &db.ManagedIdentitiesResult{
				ManagedIdentities: []models.ManagedIdentity{},
			},
			expectErrorCode: errors.EInvalid,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockManagedIdentities := db.NewMockManagedIdentities(t)
			mockTransactions := db.NewMockTransactions(t)
			mockCaller := auth.NewMockCaller(t)
			mockLimitChecker := limits.NewMockLimitChecker(t)
			mockGroups := db.NewMockGroups(t)
			mockWorkspaces := db.NewMockWorkspaces(t)

			mockGroups.On("GetGroupByID", mock.Anything, test.targetGroupID).Return(test.targetGroup, nil).Maybe()

			mockWorkspaces.On("GetWorkspacesForManagedIdentity", mock.Anything, mock.Anything).
				Return(test.injectWorkspacesForMI, nil).Maybe()

			mockCaller.On("GetSubject").Return("mockSubject").Maybe()
			mockCaller.On("RequirePermission", mock.Anything, models.DeleteManagedIdentityPermission, mock.Anything).
				Return(test.authError)
			mockCaller.On("RequirePermission", mock.Anything, models.CreateManagedIdentityPermission, mock.Anything).
				Return(test.authError).Maybe()

			mockTransactions.On("CommitTx", mock.Anything).Return(nil).Maybe()
			mockTransactions.On("BeginTx", mock.Anything).Return(auth.WithCaller(ctx, testUserCaller()), nil).Maybe()
			mockTransactions.On("RollbackTx", mock.Anything).Return(nil).Maybe()

			mockManagedIdentities.On("GetManagedIdentityByID", mock.Anything, mock.Anything).
				Return(test.mover, nil).Maybe()

			mockManagedIdentities.On("UpdateManagedIdentity", mock.Anything, mock.Anything).
				Return(
					func(_ context.Context, managedIdentity *models.ManagedIdentity) (*models.ManagedIdentity, error) {

						// Check that the correct group ID is being passed in.
						if managedIdentity.GroupID != test.targetGroupID {
							return nil, errors.New("incorrect group id")
						}

						return test.injectMoved, test.injectMoveError
					},
				).Maybe()

			mockManagedIdentities.On("GetManagedIdentities", mock.Anything, mock.Anything).
				Return(test.injectGetManagedIdentities, nil).Maybe()

			mockLimitChecker.On("CheckLimit", mock.Anything, limits.ResourceLimitManagedIdentitiesPerGroup, mock.Anything).
				Return(test.limitError).Maybe()

			dbClient := &db.Client{
				ManagedIdentities: mockManagedIdentities,
				Groups:            mockGroups,
				Workspaces:        mockWorkspaces,
				Transactions:      mockTransactions,
			}

			rec := audittest.Stub(t, dbClient)

			logger, _ := logger.NewForTest()
			service := NewService(logger, dbClient, mockLimitChecker, nil, nil)

			_, err := service.MoveManagedIdentity(auth.WithCaller(ctx, mockCaller), &MoveManagedIdentityInput{
				ManagedIdentityID: test.mover.Metadata.ID,
				NewGroupID:        test.targetGroup.Metadata.ID,
			})

			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			// A move to another tenant is first recorded in the tenant it leaves, naming where it went.
			events := rec.Events()
			if utils.RootGroupPath(test.targetGroup.FullPath) != "old-group-path" {
				require.Len(t, events, 2)
				source := events[0]
				assert.Equal(t, audit.ActionManagedIdentityMove, source.Action)
				assert.Equal(t, "old-group-path", source.NamespacePathSnapshot)
				assert.JSONEq(t, `{"parent_path":"`+test.targetGroup.FullPath+`","parent_id":"target-group-id",`+
					`"previous":{"parent_path":"old-group-path","parent_id":"old-group-id"}}`, string(source.Details))
				events = events[1:]
			}
			require.Len(t, events, 1)
			event := events[0]
			assert.Equal(t, audit.ActionManagedIdentityMove, event.Action)
			assert.Equal(t, test.targetGroup.FullPath, event.NamespacePathSnapshot)
			assert.Equal(t, test.targetGroup.FullPath, event.Targets[0].GroupPath)
			assert.JSONEq(t, `{"parent_path":"`+test.targetGroup.FullPath+`","parent_id":"target-group-id",`+
				`"previous":{"parent_path":"old-group-path","parent_id":"old-group-id"}}`,
				string(event.Details))
			requireActivityEvent(t, rec, &models.ActivityEvent{
				Action:        models.ActionMigrate,
				TargetType:    models.TargetManagedIdentity,
				TargetID:      testMovedManagedIdentityID,
				NamespacePath: ptr.String(test.targetGroup.FullPath),
				Payload:       []byte(`{"previousGroupPath":"old-group-path"}`),
			})
		})
	}
}

// mockCallerActor returns a valid user actor for mock caller GetActor stubs.
func mockCallerActor() models.Actor {
	return models.NewUserActor("9c8b7a6d-5e4f-3a2b-1c0d-9e8f7a6b5c4d")
}

// A caller with no access to a managed identity gets the caller's denial for a missing ID and for an
// existing one.
func TestManagedIdentityIDMethodsMissingMatchesDenied(t *testing.T) {
	const (
		identityID  = "identity-1"
		workspaceID = "workspace-1"
	)

	existingIdentity := &models.ManagedIdentity{
		Metadata:      models.ResourceMetadata{ID: identityID},
		GroupID:       "group-1",
		AliasSourceID: ptr.String("source-identity"),
	}

	tests := []struct {
		name string
		call func(ctx context.Context, svc *service) error
	}{
		{
			name: "GetManagedIdentityByID",
			call: func(ctx context.Context, svc *service) error {
				_, err := svc.GetManagedIdentityByID(ctx, identityID)

				return err
			},
		},
		{
			name: "UpdateManagedIdentity",
			call: func(ctx context.Context, svc *service) error {
				_, err := svc.UpdateManagedIdentity(ctx, &UpdateManagedIdentityInput{ID: identityID})

				return err
			},
		},
		{
			name: "MoveManagedIdentity",
			call: func(ctx context.Context, svc *service) error {
				_, err := svc.MoveManagedIdentity(ctx, &MoveManagedIdentityInput{ManagedIdentityID: identityID, NewGroupID: "group-2"})

				return err
			},
		},
		{
			name: "CreateManagedIdentityAccessRule",
			call: func(ctx context.Context, svc *service) error {
				_, err := svc.CreateManagedIdentityAccessRule(ctx, &models.ManagedIdentityAccessRule{
					ManagedIdentityID: identityID,
					Type:              models.ManagedIdentityAccessRuleEligiblePrincipals,
					RunStage:          models.JobPlanType,
				})
				return err
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			run := func(exists bool) error {
				mockIdentities := db.NewMockManagedIdentities(t)
				mockAuthorizer := auth.NewMockAuthorizer(t)
				mockMonitor := maintenance.NewMockMonitor(t)

				mockMonitor.On("InMaintenanceMode", mock.Anything).Return(false, nil).Maybe()

				var found *models.ManagedIdentity
				if exists {
					found = existingIdentity
				}

				mockIdentities.On("GetManagedIdentityByID", mock.Anything, identityID).Return(found, nil)

				caller := auth.NewUserCaller(&models.User{Username: "no-access"}, mockAuthorizer, nil, mockMonitor, nil)
				denied := caller.UnauthorizedError(t.Context(), false)

				// The caller can update the target workspace, but nothing else.
				mockAuthorizer.On("RequireAccess", mock.Anything, []models.Permission{models.UpdateWorkspacePermission}, mock.Anything).Return(nil).Maybe()
				mockAuthorizer.On("RequireAccess", mock.Anything, mock.Anything, mock.Anything).Return(denied).Maybe()
				mockAuthorizer.On("RequireAccessToInheritableResource", mock.Anything, mock.Anything, mock.Anything).Return(denied).Maybe()

				svc := &service{dbClient: &db.Client{ManagedIdentities: mockIdentities}}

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
