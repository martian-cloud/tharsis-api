package namespacemembership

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
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/email"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/email/builder"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/maintenance"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models/types"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/namespace"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

func TestGetNamespaceMembershipByID(t *testing.T) {
	sampleMembership := &models.NamespaceMembership{
		Metadata: models.ResourceMetadata{
			ID:  "membership-1",
			TRN: trn.TypeNamespaceMembership.Build("group-1/membership-1"),
		},
		Namespace: models.MembershipNamespace{
			Path:    "group-1",
			GroupID: ptr.String("group-1"),
		},
		RoleID: models.OwnerRoleID.String(),
		UserID: ptr.String("0193a1b2-0000-7000-8000-00000000e002"),
	}

	type testCase struct {
		name          string
		membership    *models.NamespaceMembership
		authError     error
		expectErrCode errors.CodeType
	}

	testCases := []testCase{
		{
			name:       "get namespace membership by ID",
			membership: sampleMembership,
		},
		{
			name:          "subject does not have access to namespace membership",
			membership:    sampleMembership,
			authError:     errors.New("Forbidden", errors.WithErrorCode(errors.EForbidden)),
			expectErrCode: errors.EForbidden,
		},
		{
			name:          "namespace membership not found",
			expectErrCode: errors.ENotFound,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx := t.Context()

			mockCaller := auth.NewMockCaller(t)
			mockCaller.On("UnauthorizedError", mock.Anything, false).Return(errors.New("not found", errors.WithErrorCode(errors.ENotFound))).Maybe()
			mockNamespaceMemberships := db.NewMockNamespaceMemberships(t)

			mockNamespaceMemberships.On("GetNamespaceMembershipByID", mock.Anything, sampleMembership.Metadata.ID).Return(test.membership, nil)

			if test.membership != nil {
				mockCaller.On("RequirePermission", mock.Anything, models.ViewNamespaceMembershipPermission, mock.Anything).Return(test.authError)
			}

			dbClient := &db.Client{
				NamespaceMemberships: mockNamespaceMemberships,
			}

			service := &service{
				dbClient: dbClient,
			}

			membership, err := service.GetNamespaceMembershipByID(auth.WithCaller(ctx, mockCaller), sampleMembership.Metadata.ID)

			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err))
				return
			}

			require.NoError(t, err)
			assert.Equal(t, test.membership, membership)
		})
	}
}

func TestCreateNamespaceMembership(t *testing.T) {
	// Test cases
	tests := []struct {
		expectNamespaceMembership *models.NamespaceMembership
		input                     CreateNamespaceMembershipInput
		name                      string
		expectErrorCode           errors.CodeType
		hasOwnerRole              bool
	}{
		{
			name: "create user namespace membership with owner role in top level namespace",
			input: CreateNamespaceMembershipInput{
				NamespacePath: "ns1",
				RoleID:        models.OwnerRoleID.String(),
				User:          &models.User{Metadata: models.ResourceMetadata{ID: "0193a1b2-0000-7000-8000-00000000e001"}},
			},
			expectNamespaceMembership: &models.NamespaceMembership{
				Metadata: models.ResourceMetadata{ID: "0193a1b2-0000-7000-8000-000000000101"},
				Namespace: models.MembershipNamespace{
					Path:    "ns1",
					GroupID: ptr.String("0193a1b2-0000-7000-8000-000000000201"),
				},
				RoleID: models.OwnerRoleID.String(),
				UserID: ptr.String("0193a1b2-0000-7000-8000-00000000e001"),
			},
			hasOwnerRole: true,
		},
		{
			name: "create service account namespace membership with owner role in nested namespace",
			input: CreateNamespaceMembershipInput{
				NamespacePath: "ns1/ns11/ns111",
				RoleID:        models.OwnerRoleID.String(),
				ServiceAccount: &models.ServiceAccount{
					Metadata: models.ResourceMetadata{
						ID:  "0193a1b2-0000-7000-8000-00000000e003",
						TRN: trn.TypeServiceAccount.Build("ns1/ns11/serviceAccount"),
					},
				},
			},
			expectNamespaceMembership: &models.NamespaceMembership{
				Metadata: models.ResourceMetadata{ID: "0193a1b2-0000-7000-8000-000000000101"},
				Namespace: models.MembershipNamespace{
					Path:    "ns1/ns11/ns111",
					GroupID: ptr.String("0193a1b2-0000-7000-8000-000000000201"),
				},
				RoleID:           models.OwnerRoleID.String(),
				ServiceAccountID: ptr.String("0193a1b2-0000-7000-8000-00000000e003"),
			},
			hasOwnerRole: true,
		},
		{
			name: "create service account namespace membership with owner role in top-level namespace",
			input: CreateNamespaceMembershipInput{
				NamespacePath: "ns1",
				RoleID:        models.OwnerRoleID.String(),
				ServiceAccount: &models.ServiceAccount{
					Metadata: models.ResourceMetadata{
						ID:  "0193a1b2-0000-7000-8000-00000000e003",
						TRN: trn.TypeServiceAccount.Build("ns1/serviceAccount"),
					},
				},
			},
			expectNamespaceMembership: &models.NamespaceMembership{
				Metadata: models.ResourceMetadata{ID: "0193a1b2-0000-7000-8000-000000000101"},
				Namespace: models.MembershipNamespace{
					Path:    "ns1",
					GroupID: ptr.String("0193a1b2-0000-7000-8000-000000000201"),
				},
				RoleID:           models.OwnerRoleID.String(),
				ServiceAccountID: ptr.String("0193a1b2-0000-7000-8000-00000000e003"),
			},
			hasOwnerRole: true,
		},
		{
			name: "no owner role",
			input: CreateNamespaceMembershipInput{
				NamespacePath: "ns1",
				RoleID:        models.OwnerRoleID.String(),
				User:          &models.User{Metadata: models.ResourceMetadata{ID: "0193a1b2-0000-7000-8000-00000000e001"}},
			},
			hasOwnerRole:    false,
			expectErrorCode: errors.EForbidden,
		},
		{
			name: "missing user and service account",
			input: CreateNamespaceMembershipInput{
				NamespacePath: "ns1",
				RoleID:        models.OwnerRoleID.String(),
			},
			hasOwnerRole:    true,
			expectErrorCode: errors.EInvalid,
		},
		{
			name: "user and service account can't both be defined",
			input: CreateNamespaceMembershipInput{
				NamespacePath:  "ns1",
				RoleID:         models.OwnerRoleID.String(),
				User:           &models.User{Metadata: models.ResourceMetadata{ID: "0193a1b2-0000-7000-8000-00000000e001"}},
				ServiceAccount: &models.ServiceAccount{Metadata: models.ResourceMetadata{ID: "0193a1b2-0000-7000-8000-00000000e003"}},
			},
			hasOwnerRole:    true,
			expectErrorCode: errors.EInvalid,
		},
		{
			name: "should not be able to create service account namespace membership in a namespace it doesn't exist in",
			input: CreateNamespaceMembershipInput{
				NamespacePath: "ns1",
				RoleID:        models.OwnerRoleID.String(),
				ServiceAccount: &models.ServiceAccount{
					Metadata: models.ResourceMetadata{
						ID:  "0193a1b2-0000-7000-8000-00000000e003",
						TRN: trn.TypeServiceAccount.Build("ns2/serviceAccount"),
					},
				},
			},
			hasOwnerRole:    true,
			expectErrorCode: errors.EInvalid,
		},
		{
			name: "should not be able to create service account namespace membership in a nested namespace it doesn't exist in",
			input: CreateNamespaceMembershipInput{
				NamespacePath: "ns1",
				RoleID:        models.OwnerRoleID.String(),
				ServiceAccount: &models.ServiceAccount{
					Metadata: models.ResourceMetadata{
						ID:  "0193a1b2-0000-7000-8000-00000000e003",
						TRN: trn.TypeServiceAccount.Build("ns1/ns11/serviceAccount"),
					},
				},
			},
			hasOwnerRole:    true,
			expectErrorCode: errors.EInvalid,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockNamespaceMemberships := db.MockNamespaceMemberships{}
			mockNamespaceMemberships.Test(t)

			mockCaller := auth.MockCaller{}
			mockCaller.Test(t)

			var authError error
			if !test.hasOwnerRole {
				authError = errors.New("not authorized", errors.WithErrorCode(errors.EForbidden))
			}
			mockCaller.On("RequirePermission", mock.Anything, models.CreateNamespaceMembershipPermission, mock.Anything).Return(authError)

			var userID, serviceAccountID *string
			if test.input.User != nil {
				userID = &test.input.User.Metadata.ID
			} else if test.input.ServiceAccount != nil {
				serviceAccountID = &test.input.ServiceAccount.Metadata.ID
			}

			mockNamespaceMemberships.On("CreateNamespaceMembership", mock.Anything, &db.CreateNamespaceMembershipInput{
				NamespacePath:    test.input.NamespacePath,
				RoleID:           test.input.RoleID,
				UserID:           userID,
				ServiceAccountID: serviceAccountID,
			}).Return(test.expectNamespaceMembership, nil)

			mockTransactions := db.MockTransactions{}
			mockTransactions.Test(t)
			// The mocks are enabled by the above function.

			mockUsers := db.MockUsers{}
			mockTransactions.Test(t)

			mockServiceAccounts := db.MockServiceAccounts{}
			mockServiceAccounts.Test(t)

			mockRoles := db.MockRoles{}
			mockRoles.Test(t)

			dbClient := db.Client{
				NamespaceMemberships: &mockNamespaceMemberships,
				Transactions:         &mockTransactions,
				Users:                &mockUsers,
				ServiceAccounts:      &mockServiceAccounts,
				Roles:                &mockRoles,
			}
			rec := audittest.Stub(t, &dbClient)

			mockRoles.On("GetRoleByID", mock.Anything, test.input.RoleID).Return(&models.Role{Name: "role-1"}, nil)

			// A concrete caller the audit log can record; a system caller writes no activity event.
			mockTransactions.On("BeginTx", mock.Anything).Return(auth.WithCaller(ctx, &auth.SystemCaller{}), nil)
			mockTransactions.On("RollbackTx", mock.Anything).Return(nil)
			mockTransactions.On("CommitTx", mock.Anything).Return(nil)

			mockUsers.On("GetUserByID", mock.Anything, mock.Anything).Return(&models.User{
				Username: "mock-user",
				Email:    "mock-user@example.invalid",
			}, nil)

			mockServiceAccounts.On("GetServiceAccountByID", mock.Anything, mock.Anything).Return(&models.ServiceAccount{
				Metadata: models.ResourceMetadata{TRN: trn.TypeServiceAccount.Build("ns1/mock-service-account-name")},
			}, nil)

			// If a new test case is added that uses a team principal, will need to mock GetTeamByID here.

			mockNamespaceMemberships.On("GetNamespaceMemberships", mock.Anything, mock.Anything).
				Return(&db.NamespaceMembershipResult{}, nil).Maybe()

			mockEmailClient := email.NewMockEnqueuer(t)

			mockNotifMgr := namespace.MockNotificationManager{}
			mockNotifMgr.Test(t)
			// Membership emails now send synchronously; resolve to no users so no email is enqueued.
			mockNotifMgr.On("GetNamespaceMembersWithRole", mock.Anything, mock.Anything, mock.Anything).Return([]string{}, nil).Maybe()
			mockNotifMgr.On("GetUsersToNotify", mock.Anything, mock.Anything).Return([]string{}, nil).Maybe()

			logger, _ := logger.NewForTest()
			service := NewService(logger, &dbClient, mockEmailClient, &mockNotifMgr)

			namespaceMembership, err := service.CreateNamespaceMembership(auth.WithCaller(ctx, &mockCaller), &test.input)
			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				assert.Empty(t, rec.Actions())
				return
			} else if err != nil {
				t.Fatal(err)
			}

			assert.Equal(t, test.expectNamespaceMembership, namespaceMembership)
			assert.Equal(t, []audit.Action{audit.ActionNamespaceMembershipCreate}, rec.Actions())
		})
	}
}

func TestUpdateNamespaceMembership(t *testing.T) {
	// Test cases
	tests := []struct {
		input                *models.NamespaceMembership
		current              *models.NamespaceMembership
		name                 string
		expectErrorCode      errors.CodeType
		namespaceMemberships []models.NamespaceMembership
		hasOwnerRole         bool
	}{
		{
			name: "update namespace membership by reducing role from owner to deployer",
			input: &models.NamespaceMembership{
				Metadata: models.ResourceMetadata{ID: "0193a1b2-0000-7000-8000-0000000000aa"},
				Namespace: models.MembershipNamespace{
					Path: "ns1",
				},
				RoleID: models.DeployerRoleID.String(),
				UserID: ptr.String("0193a1b2-0000-7000-8000-00000000e001"),
			},
			current: &models.NamespaceMembership{
				Metadata: models.ResourceMetadata{ID: "0193a1b2-0000-7000-8000-0000000000aa"},
				Namespace: models.MembershipNamespace{
					Path: "ns1",
				},
				RoleID: models.OwnerRoleID.String(),
				UserID: ptr.String("0193a1b2-0000-7000-8000-00000000e001"),
			},
			namespaceMemberships: []models.NamespaceMembership{
				{Metadata: models.ResourceMetadata{ID: "0193a1b2-0000-7000-8000-0000000000aa"}, RoleID: models.OwnerRoleID.String()},
				{Metadata: models.ResourceMetadata{ID: "2"}, RoleID: models.OwnerRoleID.String()},
			},
			hasOwnerRole: true,
		},
		{
			name: "update namespace membership by reducing role from owner to deployer in nested group",
			input: &models.NamespaceMembership{
				Metadata: models.ResourceMetadata{ID: "0193a1b2-0000-7000-8000-0000000000aa"},
				Namespace: models.MembershipNamespace{
					Path: "ns1/ns11",
				},
				RoleID: models.DeployerRoleID.String(),
				UserID: ptr.String("0193a1b2-0000-7000-8000-00000000e001"),
			},
			current: &models.NamespaceMembership{
				Metadata: models.ResourceMetadata{ID: "0193a1b2-0000-7000-8000-0000000000aa"},
				Namespace: models.MembershipNamespace{
					Path: "ns1/ns11",
				},
				RoleID: models.OwnerRoleID.String(),
				UserID: ptr.String("0193a1b2-0000-7000-8000-00000000e001"),
			},
			hasOwnerRole: true,
		},
		{
			name: "should not be able to update namespace membership because only one owner exists",
			input: &models.NamespaceMembership{
				Metadata: models.ResourceMetadata{ID: "0193a1b2-0000-7000-8000-0000000000aa"},
				Namespace: models.MembershipNamespace{
					Path: "ns1",
				},
				RoleID: models.DeployerRoleID.String(),
				UserID: ptr.String("0193a1b2-0000-7000-8000-00000000e001"),
			},
			current: &models.NamespaceMembership{
				Metadata: models.ResourceMetadata{ID: "0193a1b2-0000-7000-8000-0000000000aa"},
				Namespace: models.MembershipNamespace{
					Path: "ns1",
				},
				RoleID: models.OwnerRoleID.String(),
				UserID: ptr.String("0193a1b2-0000-7000-8000-00000000e001"),
			},
			namespaceMemberships: []models.NamespaceMembership{
				{Metadata: models.ResourceMetadata{ID: "0193a1b2-0000-7000-8000-0000000000aa"}, RoleID: models.OwnerRoleID.String()},
			},
			hasOwnerRole:    true,
			expectErrorCode: errors.EInvalid,
		},
		{
			name: "current namespace membership not found",
			input: &models.NamespaceMembership{
				Metadata: models.ResourceMetadata{ID: "0193a1b2-0000-7000-8000-0000000000aa"},
				Namespace: models.MembershipNamespace{
					Path: "ns1",
				},
				RoleID: models.DeployerRoleID.String(),
				UserID: ptr.String("0193a1b2-0000-7000-8000-00000000e001"),
			},
			hasOwnerRole:    true,
			expectErrorCode: errors.ENotFound,
		},
		{
			name: "should not be able to update namespace membership because caller doesn't have owner role",
			input: &models.NamespaceMembership{
				Metadata: models.ResourceMetadata{ID: "0193a1b2-0000-7000-8000-0000000000aa"},
				Namespace: models.MembershipNamespace{
					Path: "ns1",
				},
				RoleID: models.DeployerRoleID.String(),
				UserID: ptr.String("0193a1b2-0000-7000-8000-00000000e001"),
			},
			hasOwnerRole:    false,
			expectErrorCode: errors.EForbidden,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockNamespaceMemberships := db.MockNamespaceMemberships{}
			mockNamespaceMemberships.Test(t)

			mockCaller := auth.MockCaller{}
			mockCaller.Test(t)

			mockRoles := db.MockRoles{}
			mockRoles.Test(t)

			var authError error
			if !test.hasOwnerRole {
				authError = errors.New("not authorized", errors.WithErrorCode(errors.EForbidden))
			}

			mockCaller.On("RequirePermission", mock.Anything, models.UpdateNamespaceMembershipPermission, mock.Anything).Return(authError)

			mockNamespaceMemberships.On("GetNamespaceMembershipByID", mock.Anything, test.input.Metadata.ID).Return(test.current, nil)

			getNamespaceMembershipsInput := &db.GetNamespaceMembershipsInput{
				Filter: &db.NamespaceMembershipFilter{
					NamespacePaths: []string{test.input.Namespace.Path},
				},
			}
			mockNamespaceMemberships.On("GetNamespaceMemberships", mock.Anything,
				getNamespaceMembershipsInput).Return(&db.NamespaceMembershipResult{
				NamespaceMemberships: test.namespaceMemberships,
			}, nil)

			mockNamespaceMemberships.On("UpdateNamespaceMembership", mock.Anything, test.input).Return(test.input, nil)

			mockRoles.On("GetRoleByID", mock.Anything, test.input.RoleID).Return(&models.Role{
				Metadata: models.ResourceMetadata{ID: test.input.RoleID},
				Name:     "role-1",
			}, nil)

			if test.current != nil {
				mockRoles.On("GetRoleByID", mock.Anything, test.current.RoleID).Return(&models.Role{
					Metadata: models.ResourceMetadata{ID: test.current.RoleID},
					Name:     "role-2",
				}, nil)
			}

			mockTransactions := db.MockTransactions{}
			mockTransactions.Test(t)
			// The mocks are enabled by the above function.

			mockNamespaces := db.NewMockNamespaces(t)
			mockAuditOutbox := db.NewMockAuditEventOutbox(t)

			dbClient := db.Client{
				NamespaceMemberships: &mockNamespaceMemberships,
				Transactions:         &mockTransactions,
				Roles:                &mockRoles,
				Namespaces:           mockNamespaces,
				AuditEventOutbox:     mockAuditOutbox,
			}

			if test.expectErrorCode == "" {
				// The audit event is written in the transaction, stamped with the namespace's root group.
				lineage := []db.NamespaceRef{{ID: "ns-root", Path: "ns1", GroupID: ptr.String("0193a1b2-0000-7000-8000-000000000001")}}
				if test.input.Namespace.Path == "ns1/ns11" {
					lineage = append(lineage, db.NamespaceRef{ID: "ns-sub", Path: "ns1/ns11", GroupID: ptr.String("0193a1b2-0000-7000-8000-000000000011")})
				}
				mockNamespaces.On("GetNamespaceLineage", mock.Anything, test.input.Namespace.Path).Return(lineage, nil)

				mockAuditOutbox.On("CreateOutboxEvent", mock.Anything, mock.MatchedBy(func(event *db.AuditOutboxEvent) bool {
					return strings.Contains(string(event.Payload), `"action":"namespace_membership.update"`) &&
						event.RootGroupID != nil && *event.RootGroupID == "0193a1b2-0000-7000-8000-000000000001" &&
						strings.Contains(string(event.Payload), `"previous":{"role_id":"`+test.current.RoleID+`"}`) &&
						strings.Contains(string(event.Payload), `"role_id":"`+test.input.RoleID+`"`)
				})).Return(&db.AuditOutboxEvent{}, nil)
			}

			// The transaction's caller is a concrete type the audit log can record. A system caller writes no
			// activity event, as the mock caller didn't before.
			mockTransactions.On("BeginTx", mock.Anything).Return(auth.WithCaller(ctx, &auth.SystemCaller{}), nil)
			mockTransactions.On("RollbackTx", mock.Anything).Return(nil)
			mockTransactions.On("CommitTx", mock.Anything).Return(nil)

			mockEmailClient := email.NewMockEnqueuer(t)

			mockNotifMgr := namespace.MockNotificationManager{}
			mockNotifMgr.Test(t)
			// Membership emails now send synchronously; resolve to no users so no email is enqueued.
			mockNotifMgr.On("GetNamespaceMembersWithRole", mock.Anything, mock.Anything, mock.Anything).Return([]string{}, nil).Maybe()
			mockNotifMgr.On("GetUsersToNotify", mock.Anything, mock.Anything).Return([]string{}, nil).Maybe()

			logger, _ := logger.NewForTest()
			service := NewService(logger, &dbClient, mockEmailClient, &mockNotifMgr)

			namespaceMembership, err := service.UpdateNamespaceMembership(auth.WithCaller(ctx, &mockCaller), test.input)
			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				return
			} else if err != nil {
				t.Fatal(err)
			}

			assert.Equal(t, test.input, namespaceMembership)
		})
	}
}

func TestSendMembershipChangeEmail(t *testing.T) {
	const (
		namespacePath = "parent/child"
		userID        = "0193a1b2-0000-7000-8000-00000000e002"
		teamID        = "team-1"
		saID          = "sa-1"
		ownerUserID   = "owner-1"
		performedBy   = "caller@example.com"
	)

	baseMembership := func() *models.NamespaceMembership {
		return &models.NamespaceMembership{
			Namespace: models.MembershipNamespace{
				Path:    namespacePath,
				GroupID: ptr.String("group-1"),
			},
			RoleID: models.DeployerRoleID.String(),
		}
	}

	type testCase struct {
		name            string
		membership      func() *models.NamespaceMembership
		setupMocks      func(_ *testing.T, mockSAs *db.MockServiceAccounts, mockTeams *db.MockTeams, mockTeamMembers *db.MockTeamMembers, mockNotifMgr *namespace.MockNotificationManager, mockEmail *email.MockEnqueuer)
		expectError     bool
		expectEmailSent bool
	}

	tests := []testCase{
		{
			name: "user membership - email sent",
			membership: func() *models.NamespaceMembership {
				m := baseMembership()
				m.UserID = ptr.String(userID)
				return m
			},
			setupMocks: func(_ *testing.T, _ *db.MockServiceAccounts, _ *db.MockTeams, _ *db.MockTeamMembers, mockNotifMgr *namespace.MockNotificationManager, mockEmail *email.MockEnqueuer) {
				mockNotifMgr.On("GetUsersToNotify", mock.Anything, mock.MatchedBy(func(in *namespace.GetUsersToNotifyInput) bool {
					return in.NamespacePath == namespacePath && len(in.ParticipantUserIDs) == 1 && in.ParticipantUserIDs[0] == userID
				})).Return([]string{userID}, nil)
				mockEmail.On("EnqueueEmail", mock.Anything, mock.Anything).Return(nil)
			},
			expectEmailSent: true,
		},
		{
			name: "user membership - GetUsersToNotify returns empty - no email",
			membership: func() *models.NamespaceMembership {
				m := baseMembership()
				m.UserID = ptr.String(userID)
				return m
			},
			setupMocks: func(_ *testing.T, _ *db.MockServiceAccounts, _ *db.MockTeams, _ *db.MockTeamMembers, mockNotifMgr *namespace.MockNotificationManager, _ *email.MockEnqueuer) {
				mockNotifMgr.On("GetUsersToNotify", mock.Anything, mock.Anything).Return([]string{}, nil)
			},
		},
		{
			name: "user membership - GetUsersToNotify error",
			membership: func() *models.NamespaceMembership {
				m := baseMembership()
				m.UserID = ptr.String(userID)
				return m
			},
			setupMocks: func(_ *testing.T, _ *db.MockServiceAccounts, _ *db.MockTeams, _ *db.MockTeamMembers, mockNotifMgr *namespace.MockNotificationManager, _ *email.MockEnqueuer) {
				mockNotifMgr.On("GetUsersToNotify", mock.Anything, mock.Anything).Return(nil, errors.New("db error"))
			},
			expectError: true,
		},
		{
			name: "team membership - team members notified",
			membership: func() *models.NamespaceMembership {
				m := baseMembership()
				m.TeamID = ptr.String(teamID)
				return m
			},
			setupMocks: func(_ *testing.T, _ *db.MockServiceAccounts, mockTeams *db.MockTeams, mockTeamMembers *db.MockTeamMembers, mockNotifMgr *namespace.MockNotificationManager, mockEmail *email.MockEnqueuer) {
				mockTeams.On("GetTeamByID", mock.Anything, teamID).Return(&models.Team{Name: "my-team"}, nil)
				mockTeamMembers.On("GetTeamMembers", mock.Anything, &db.GetTeamMembersInput{
					Filter: &db.TeamMemberFilter{TeamIDs: []string{teamID}},
				}).Return(&db.TeamMembersResult{TeamMembers: []models.TeamMember{{UserID: userID}}}, nil)
				mockNotifMgr.On("GetUsersToNotify", mock.Anything, mock.MatchedBy(func(in *namespace.GetUsersToNotifyInput) bool {
					return in.NamespacePath == namespacePath && len(in.ParticipantUserIDs) == 1 && in.ParticipantUserIDs[0] == userID
				})).Return([]string{userID}, nil)
				mockEmail.On("EnqueueEmail", mock.Anything, mock.Anything).Return(nil)
			},
			expectEmailSent: true,
		},
		{
			name: "team membership - team not found",
			membership: func() *models.NamespaceMembership {
				m := baseMembership()
				m.TeamID = ptr.String(teamID)
				return m
			},
			setupMocks: func(_ *testing.T, _ *db.MockServiceAccounts, mockTeams *db.MockTeams, _ *db.MockTeamMembers, _ *namespace.MockNotificationManager, _ *email.MockEnqueuer) {
				mockTeams.On("GetTeamByID", mock.Anything, teamID).Return(nil, nil)
			},
			expectError: true,
		},
		{
			name: "team membership - GetTeamMembers error",
			membership: func() *models.NamespaceMembership {
				m := baseMembership()
				m.TeamID = ptr.String(teamID)
				return m
			},
			setupMocks: func(_ *testing.T, _ *db.MockServiceAccounts, mockTeams *db.MockTeams, mockTeamMembers *db.MockTeamMembers, _ *namespace.MockNotificationManager, _ *email.MockEnqueuer) {
				mockTeams.On("GetTeamByID", mock.Anything, teamID).Return(&models.Team{Name: "my-team"}, nil)
				mockTeamMembers.On("GetTeamMembers", mock.Anything, mock.Anything).Return(nil, errors.New("db error"))
			},
			expectError: true,
		},
		{
			name: "SA membership - owners notified",
			membership: func() *models.NamespaceMembership {
				m := baseMembership()
				m.ServiceAccountID = ptr.String(saID)
				return m
			},
			setupMocks: func(_ *testing.T, mockSAs *db.MockServiceAccounts, _ *db.MockTeams, _ *db.MockTeamMembers, mockNotifMgr *namespace.MockNotificationManager, mockEmail *email.MockEnqueuer) {
				mockSAs.On("GetServiceAccountByID", mock.Anything, saID).Return(&models.ServiceAccount{
					Metadata: models.ResourceMetadata{TRN: trn.TypeServiceAccount.Build("parent/child/my-sa")},
				}, nil)
				mockNotifMgr.On("GetNamespaceMembersWithRole", mock.Anything, namespacePath, models.OwnerRoleID.String()).Return([]string{ownerUserID}, nil)
				mockNotifMgr.On("GetUsersToNotify", mock.Anything, mock.MatchedBy(func(in *namespace.GetUsersToNotifyInput) bool {
					return in.NamespacePath == namespacePath && len(in.ParticipantUserIDs) == 1 && in.ParticipantUserIDs[0] == ownerUserID
				})).Return([]string{ownerUserID}, nil)
				mockEmail.On("EnqueueEmail", mock.Anything, mock.Anything).Return(nil)
			},
			expectEmailSent: true,
		},
		{
			name: "SA membership - no owners found - no email",
			membership: func() *models.NamespaceMembership {
				m := baseMembership()
				m.ServiceAccountID = ptr.String(saID)
				return m
			},
			setupMocks: func(_ *testing.T, mockSAs *db.MockServiceAccounts, _ *db.MockTeams, _ *db.MockTeamMembers, mockNotifMgr *namespace.MockNotificationManager, _ *email.MockEnqueuer) {
				mockSAs.On("GetServiceAccountByID", mock.Anything, saID).Return(&models.ServiceAccount{
					Metadata: models.ResourceMetadata{TRN: trn.TypeServiceAccount.Build("parent/child/my-sa")},
				}, nil)
				mockNotifMgr.On("GetNamespaceMembersWithRole", mock.Anything, namespacePath, models.OwnerRoleID.String()).Return([]string{}, nil)
				mockNotifMgr.On("GetUsersToNotify", mock.Anything, mock.Anything).Return([]string{}, nil)
			},
		},
		{
			name: "SA membership - SA not found",
			membership: func() *models.NamespaceMembership {
				m := baseMembership()
				m.ServiceAccountID = ptr.String(saID)
				return m
			},
			setupMocks: func(_ *testing.T, mockSAs *db.MockServiceAccounts, _ *db.MockTeams, _ *db.MockTeamMembers, _ *namespace.MockNotificationManager, _ *email.MockEnqueuer) {
				mockSAs.On("GetServiceAccountByID", mock.Anything, saID).Return(nil, nil)
			},
			expectError: true,
		},
		{
			name: "SA membership - GetServiceAccountByID error",
			membership: func() *models.NamespaceMembership {
				m := baseMembership()
				m.ServiceAccountID = ptr.String(saID)
				return m
			},
			setupMocks: func(_ *testing.T, mockSAs *db.MockServiceAccounts, _ *db.MockTeams, _ *db.MockTeamMembers, _ *namespace.MockNotificationManager, _ *email.MockEnqueuer) {
				mockSAs.On("GetServiceAccountByID", mock.Anything, saID).Return(nil, errors.New("db error"))
			},
			expectError: true,
		},
		{
			name: "SA membership - GetNamespaceMembersWithRole error",
			membership: func() *models.NamespaceMembership {
				m := baseMembership()
				m.ServiceAccountID = ptr.String(saID)
				return m
			},
			setupMocks: func(_ *testing.T, mockSAs *db.MockServiceAccounts, _ *db.MockTeams, _ *db.MockTeamMembers, mockNotifMgr *namespace.MockNotificationManager, _ *email.MockEnqueuer) {
				mockSAs.On("GetServiceAccountByID", mock.Anything, saID).Return(&models.ServiceAccount{
					Metadata: models.ResourceMetadata{TRN: trn.TypeServiceAccount.Build("parent/child/my-sa")},
				}, nil)
				mockNotifMgr.On("GetNamespaceMembersWithRole", mock.Anything, namespacePath, models.OwnerRoleID.String()).Return(nil, errors.New("db error"))
			},
			expectError: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx := t.Context()

			mockSAs := db.NewMockServiceAccounts(t)
			mockTeams := db.NewMockTeams(t)
			mockTeamMembers := db.NewMockTeamMembers(t)
			mockNotifMgr := namespace.NewMockNotificationManager(t)
			mockEmail := email.NewMockEnqueuer(t)

			test.setupMocks(t, mockSAs, mockTeams, mockTeamMembers, mockNotifMgr, mockEmail)

			mockCaller := auth.NewMockCaller(t)
			mockCaller.On("GetSubject").Return(performedBy).Maybe()

			testLogger, _ := logger.NewForTest()
			svc := &service{
				dbClient: &db.Client{
					ServiceAccounts: mockSAs,
					Teams:           mockTeams,
					TeamMembers:     mockTeamMembers,
				},
				notificationManager: mockNotifMgr,
				emailEnqueuer:       mockEmail,
				logger:              testLogger,
			}

			err := svc.sendMembershipChangeEmail(ctx, &sendMembershipChangeEmailInput{
				membership: test.membership(),
				action:     builder.MembershipChangeActionCreated,
				roleName:   "deployer",
				caller:     mockCaller,
			})

			if test.expectError {
				require.Error(t, err)
				return
			}

			require.NoError(t, err)

			if test.expectEmailSent {
				mockEmail.AssertCalled(t, "EnqueueEmail", mock.Anything, mock.Anything)
			} else {
				mockEmail.AssertNotCalled(t, "EnqueueEmail", mock.Anything, mock.Anything)
			}
		})
	}
}

func TestCreateNamespaceMembership_SkipNotification(t *testing.T) {
	// When SkipNotification=true, CreateNamespaceMembership must not kick off an email task.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	const userID = "0193a1b2-0000-7000-8000-00000000e001"

	mockNamespaceMemberships := db.MockNamespaceMemberships{}
	mockNamespaceMemberships.Test(t)
	mockTransactions := db.MockTransactions{}
	mockTransactions.Test(t)
	mockRoles := db.MockRoles{}
	mockRoles.Test(t)
	mockUsers := db.MockUsers{}
	mockUsers.Test(t)
	mockServiceAccounts := db.MockServiceAccounts{}
	mockServiceAccounts.Test(t)

	mockCaller := auth.MockCaller{}
	mockCaller.Test(t)
	mockCaller.On("RequirePermission", mock.Anything, models.CreateNamespaceMembershipPermission, mock.Anything).Return(nil)

	expectedMembership := &models.NamespaceMembership{
		Metadata:  models.ResourceMetadata{ID: "0193a1b2-0000-7000-8000-000000000101"},
		Namespace: models.MembershipNamespace{Path: "ns1", GroupID: ptr.String("0193a1b2-0000-7000-8000-000000000201")},
		RoleID:    models.DeployerRoleID.String(),
		UserID:    ptr.String(userID),
	}

	mockNamespaceMemberships.On("CreateNamespaceMembership", mock.Anything, mock.Anything).Return(expectedMembership, nil)
	mockNamespaceMemberships.On("GetNamespaceMemberships", mock.Anything, mock.Anything).
		Return(&db.NamespaceMembershipResult{}, nil).Maybe()
	mockRoles.On("GetRoleByID", mock.Anything, models.DeployerRoleID.String()).Return(&models.Role{Name: "deployer"}, nil)
	mockTransactions.On("BeginTx", mock.Anything).Return(auth.WithCaller(ctx, &auth.SystemCaller{}), nil)
	mockTransactions.On("RollbackTx", mock.Anything).Return(nil)
	mockTransactions.On("CommitTx", mock.Anything).Return(nil)
	mockUsers.On("GetUserByID", mock.Anything, mock.Anything).Return(&models.User{Username: "u", Email: "u@example.invalid"}, nil)
	mockServiceAccounts.On("GetServiceAccountByID", mock.Anything, mock.Anything).
		Return(&models.ServiceAccount{Metadata: models.ResourceMetadata{TRN: trn.TypeServiceAccount.Build("ns1/sa")}}, nil)

	mockEmailClient := email.NewMockEnqueuer(t)
	mockNotifMgr := namespace.MockNotificationManager{}
	mockNotifMgr.Test(t)

	dbClient := db.Client{
		NamespaceMemberships: &mockNamespaceMemberships,
		Transactions:         &mockTransactions,
		Roles:                &mockRoles,
		Users:                &mockUsers,
		ServiceAccounts:      &mockServiceAccounts,
	}
	rec := audittest.Stub(t, &dbClient)

	testLogger, _ := logger.NewForTest()
	svc := NewService(testLogger, &dbClient, mockEmailClient, &mockNotifMgr)

	_, err := svc.CreateNamespaceMembership(auth.WithCaller(ctx, &mockCaller), &CreateNamespaceMembershipInput{
		NamespacePath:    "ns1",
		RoleID:           models.DeployerRoleID.String(),
		User:             &models.User{Metadata: models.ResourceMetadata{ID: userID}},
		SkipNotification: true,
	})
	require.NoError(t, err)
	assert.Equal(t, []audit.Action{audit.ActionNamespaceMembershipCreate}, rec.Actions())
}

func TestCreateNamespaceMembership_CallerIsSubject(t *testing.T) {
	// When the caller's user ID matches the membership subject, no email task should be started.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	const userID = "0193a1b2-0000-7000-8000-000000000401"

	mockNamespaceMemberships := db.MockNamespaceMemberships{}
	mockNamespaceMemberships.Test(t)
	mockTransactions := db.MockTransactions{}
	mockTransactions.Test(t)
	mockRoles := db.MockRoles{}
	mockRoles.Test(t)
	mockUsers := db.MockUsers{}
	mockUsers.Test(t)
	mockServiceAccounts := db.MockServiceAccounts{}
	mockServiceAccounts.Test(t)

	expectedMembership := &models.NamespaceMembership{
		Metadata:  models.ResourceMetadata{ID: "0193a1b2-0000-7000-8000-000000000101"},
		Namespace: models.MembershipNamespace{Path: "ns1", GroupID: ptr.String("0193a1b2-0000-7000-8000-000000000201")},
		RoleID:    models.DeployerRoleID.String(),
		UserID:    ptr.String(userID),
	}

	mockNamespaceMemberships.On("CreateNamespaceMembership", mock.Anything, mock.Anything).Return(expectedMembership, nil)
	mockNamespaceMemberships.On("GetNamespaceMemberships", mock.Anything, mock.Anything).
		Return(&db.NamespaceMembershipResult{}, nil).Maybe()
	mockRoles.On("GetRoleByID", mock.Anything, models.DeployerRoleID.String()).Return(&models.Role{Name: "deployer"}, nil)
	mockTransactions.On("RollbackTx", mock.Anything).Return(nil)
	mockTransactions.On("CommitTx", mock.Anything).Return(nil)
	mockUsers.On("GetUserByID", mock.Anything, mock.Anything).Return(&models.User{Username: "u", Email: "u@example.invalid"}, nil)
	mockServiceAccounts.On("GetServiceAccountByID", mock.Anything, mock.Anything).
		Return(&models.ServiceAccount{Metadata: models.ResourceMetadata{TRN: trn.TypeServiceAccount.Build("ns1/sa")}}, nil)

	mockAuthorizer := auth.NewMockAuthorizer(t)
	mockAuthorizer.On("RequireAccess", mock.Anything, mock.Anything, mock.Anything).Return(nil)
	mockMaintenanceMonitor := maintenance.NewMockMonitor(t)
	mockMaintenanceMonitor.On("InMaintenanceMode", mock.Anything).Return(false, nil)

	// Caller's user ID matches the membership subject.
	userCaller := auth.NewUserCaller(
		&models.User{Metadata: models.ResourceMetadata{ID: userID}},
		mockAuthorizer,
		&db.Client{},
		mockMaintenanceMonitor,
		nil,
	)
	callerCtx := auth.WithCaller(ctx, userCaller)

	mockTransactions.On("BeginTx", mock.Anything).Return(callerCtx, nil)

	mockEmailClient := email.NewMockEnqueuer(t)
	mockNotifMgr := namespace.MockNotificationManager{}
	mockNotifMgr.Test(t)

	dbClient := db.Client{
		NamespaceMemberships: &mockNamespaceMemberships,
		Transactions:         &mockTransactions,
		Roles:                &mockRoles,
		Users:                &mockUsers,
		ServiceAccounts:      &mockServiceAccounts,
	}
	rec := audittest.Stub(t, &dbClient)

	testLogger, _ := logger.NewForTest()
	svc := NewService(testLogger, &dbClient, mockEmailClient, &mockNotifMgr)

	_, err := svc.CreateNamespaceMembership(callerCtx, &CreateNamespaceMembershipInput{
		NamespacePath: "ns1",
		RoleID:        models.DeployerRoleID.String(),
		User:          &models.User{Metadata: models.ResourceMetadata{ID: userID}},
	})
	require.NoError(t, err)
	assert.Equal(t, []audit.Action{audit.ActionNamespaceMembershipCreate}, rec.Actions())

	// A user caller still gets the membership's activity event on the group.
	activityEvents := rec.ActivityEvents()
	require.Len(t, activityEvents, 1)
	assert.Equal(t, models.ActionCreateMembership, activityEvents[0].Action)
	assert.Equal(t, models.TargetGroup, activityEvents[0].TargetType)
	assert.Equal(t, "0193a1b2-0000-7000-8000-000000000201", activityEvents[0].TargetID)
	assert.Equal(t, "ns1", *activityEvents[0].NamespacePath)
	assert.JSONEq(t, `{"userId":"0193a1b2-0000-7000-8000-000000000401","serviceAccountId":null,"teamId":null,"role":"deployer"}`, string(activityEvents[0].Payload))
}

func TestDeleteNamespaceMembership(t *testing.T) {
	// Test cases
	tests := []struct {
		input                *models.NamespaceMembership
		name                 string
		expectErrorCode      errors.CodeType
		namespaceMemberships []models.NamespaceMembership
		hasOwnerRole         bool
	}{
		{
			name: "delete namespace membership",
			input: &models.NamespaceMembership{
				Metadata: models.ResourceMetadata{ID: "0193a1b2-0000-7000-8000-000000000101"},
				Namespace: models.MembershipNamespace{
					Path:    "ns1",
					GroupID: ptr.String("0193a1b2-0000-7000-8000-000000000201"),
				},
				RoleID: models.OwnerRoleID.String(),
				UserID: ptr.String("0193a1b2-0000-7000-8000-00000000e001"),
			},
			namespaceMemberships: []models.NamespaceMembership{
				{Metadata: models.ResourceMetadata{ID: "0193a1b2-0000-7000-8000-000000000101"}, RoleID: models.OwnerRoleID.String()},
				{Metadata: models.ResourceMetadata{ID: "2"}, RoleID: models.OwnerRoleID.String()},
			},
			hasOwnerRole: true,
		},
		{
			name: "delete namespace membership in nested group",
			input: &models.NamespaceMembership{
				Metadata: models.ResourceMetadata{ID: "0193a1b2-0000-7000-8000-000000000101"},
				Namespace: models.MembershipNamespace{
					Path:    "ns1/ns11",
					GroupID: ptr.String("0193a1b2-0000-7000-8000-000000000201"),
				},
				RoleID: models.OwnerRoleID.String(),
				UserID: ptr.String("0193a1b2-0000-7000-8000-00000000e001"),
			},
			hasOwnerRole: true,
		},
		{
			name: "should not be able to delete namespace membership because only one owner exists",
			input: &models.NamespaceMembership{
				Metadata: models.ResourceMetadata{ID: "0193a1b2-0000-7000-8000-000000000101"},
				Namespace: models.MembershipNamespace{
					Path:        "ns1",
					WorkspaceID: ptr.String("0193a1b2-0000-7000-8000-000000000301"),
				},
				RoleID: models.OwnerRoleID.String(),
				UserID: ptr.String("0193a1b2-0000-7000-8000-00000000e001"),
			},
			namespaceMemberships: []models.NamespaceMembership{
				{Metadata: models.ResourceMetadata{ID: "0193a1b2-0000-7000-8000-000000000101"}, RoleID: models.OwnerRoleID.String()},
			},
			hasOwnerRole:    true,
			expectErrorCode: errors.EInvalid,
		},
		{
			name: "should not be able to delete namespace membership because caller doesn't have owner role",
			input: &models.NamespaceMembership{
				Metadata: models.ResourceMetadata{ID: "0193a1b2-0000-7000-8000-000000000101"},
				Namespace: models.MembershipNamespace{
					Path:        "ns1",
					WorkspaceID: ptr.String("0193a1b2-0000-7000-8000-000000000301"),
				},
				RoleID: models.DeployerRoleID.String(),
				UserID: ptr.String("0193a1b2-0000-7000-8000-00000000e001"),
			},
			hasOwnerRole:    false,
			expectErrorCode: errors.EForbidden,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockNamespaceMemberships := db.MockNamespaceMemberships{}
			mockNamespaceMemberships.Test(t)

			mockCaller := auth.MockCaller{}
			mockCaller.Test(t)

			var authError error
			if !test.hasOwnerRole {
				authError = errors.New("not authorized", errors.WithErrorCode(errors.EForbidden))
			}

			mockCaller.On("RequirePermission", mock.Anything, models.DeleteNamespaceMembershipPermission, mock.Anything).Return(authError)

			getNamespaceMembershipsInput := &db.GetNamespaceMembershipsInput{
				Filter: &db.NamespaceMembershipFilter{
					NamespacePaths: []string{test.input.Namespace.Path},
				},
			}
			mockNamespaceMemberships.On("GetNamespaceMemberships", mock.Anything,
				getNamespaceMembershipsInput).Return(&db.NamespaceMembershipResult{
				NamespaceMemberships: test.namespaceMemberships,
			}, nil)

			mockNamespaceMemberships.On("DeleteNamespaceMembership", mock.Anything, test.input).Return(nil)

			mockTransactions := db.MockTransactions{}
			mockTransactions.Test(t)
			// The mocks are enabled by the above function.

			dbClient := db.Client{
				NamespaceMemberships: &mockNamespaceMemberships,
				Transactions:         &mockTransactions,
			}
			rec := audittest.Stub(t, &dbClient)

			mockEmailClient := email.NewMockEnqueuer(t)

			mockNotifMgr := namespace.MockNotificationManager{}
			mockNotifMgr.Test(t)
			// Membership emails now send synchronously; resolve to no users so no email is enqueued.
			mockNotifMgr.On("GetNamespaceMembersWithRole", mock.Anything, mock.Anything, mock.Anything).Return([]string{}, nil).Maybe()
			mockNotifMgr.On("GetUsersToNotify", mock.Anything, mock.Anything).Return([]string{}, nil).Maybe()

			logger, _ := logger.NewForTest()
			service := NewService(logger, &dbClient, mockEmailClient, &mockNotifMgr)

			mockTransactions.On("BeginTx", mock.Anything).Return(auth.WithCaller(ctx, &auth.SystemCaller{}), nil)
			mockTransactions.On("RollbackTx", mock.Anything).Return(nil)
			mockTransactions.On("CommitTx", mock.Anything).Return(nil)

			err := service.DeleteNamespaceMembership(auth.WithCaller(ctx, &mockCaller), test.input)
			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				assert.Empty(t, rec.Actions())
				return
			} else if err != nil {
				t.Fatal(err)
			}

			assert.Equal(t, []audit.Action{audit.ActionNamespaceMembershipDelete}, rec.Actions())
		})
	}
}

func TestGetNamespaceMembershipsByIDs(t *testing.T) {
	forbidden := errors.New("Forbidden", errors.WithErrorCode(errors.EForbidden))

	mockCaller := auth.NewMockCaller(t)
	// The check covering both fails, then each membership is checked on its own: one is viewable.
	mockCaller.On("RequireAccessToInheritableResource", mock.Anything, types.NamespaceMembershipModelType, mock.Anything).Return(forbidden).Once()
	mockCaller.On("RequireAccessToInheritableResource", mock.Anything, types.NamespaceMembershipModelType, mock.Anything).Return(nil).Once()
	mockCaller.On("RequireAccessToInheritableResource", mock.Anything, types.NamespaceMembershipModelType, mock.Anything).Return(forbidden).Once()

	mockMemberships := db.NewMockNamespaceMemberships(t)
	mockMemberships.On("GetNamespaceMemberships", mock.Anything, mock.Anything).Return(&db.NamespaceMembershipResult{NamespaceMemberships: []models.NamespaceMembership{
		{Metadata: models.ResourceMetadata{ID: "membership-1"}, Namespace: models.MembershipNamespace{Path: "group-a"}},
		{Metadata: models.ResourceMetadata{ID: "membership-2"}, Namespace: models.MembershipNamespace{Path: "group-b"}},
	}}, nil)

	svc := &service{dbClient: &db.Client{NamespaceMemberships: mockMemberships}}

	memberships, err := svc.GetNamespaceMembershipsByIDs(auth.WithCaller(t.Context(), mockCaller), []string{"membership-1", "membership-2"})
	require.NoError(t, err)
	require.Len(t, memberships, 1, "the membership the caller can't view is left out")
	assert.Equal(t, "membership-1", memberships[0].Metadata.ID)
}

// A caller with no access to a resource gets the caller's denial for a missing ID and for an existing
// one, so the response does not say which IDs exist.
func TestNamespaceMembershipIDMethodsMissingMatchesDenied(t *testing.T) {
	const membershipID = "membership-1"

	existing := &models.NamespaceMembership{
		Metadata:  models.ResourceMetadata{ID: membershipID},
		Namespace: models.MembershipNamespace{Path: "group-1"},
	}

	tests := []struct {
		name string
		call func(ctx context.Context, svc *service) error
	}{
		{
			name: "GetNamespaceMembershipByID",
			call: func(ctx context.Context, svc *service) error {
				_, err := svc.GetNamespaceMembershipByID(ctx, membershipID)

				return err
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			run := func(exists bool) error {
				mockMemberships := db.NewMockNamespaceMemberships(t)
				mockAuthorizer := auth.NewMockAuthorizer(t)
				mockMonitor := maintenance.NewMockMonitor(t)

				mockMonitor.On("InMaintenanceMode", mock.Anything).Return(false, nil).Maybe()

				var found *models.NamespaceMembership
				if exists {
					found = existing
				}

				mockMemberships.On("GetNamespaceMembershipByID", mock.Anything, membershipID).Return(found, nil)

				caller := auth.NewUserCaller(&models.User{Username: "no-access"}, mockAuthorizer, nil, mockMonitor, nil)
				denied := caller.UnauthorizedError(t.Context(), false)
				mockAuthorizer.On("RequireAccess", mock.Anything, mock.Anything, mock.Anything).Return(denied).Maybe()
				mockAuthorizer.On("RequireAccessToInheritableResource", mock.Anything, mock.Anything, mock.Anything).Return(denied).Maybe()

				svc := &service{dbClient: &db.Client{NamespaceMemberships: mockMemberships}}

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
