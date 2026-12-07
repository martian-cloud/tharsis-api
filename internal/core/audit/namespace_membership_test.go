package audit_test

import (
	"context"
	"testing"

	"github.com/aws/smithy-go/ptr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit/audittest"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

const (
	membershipTestCallerID       = "0193a1b2-0000-7000-8000-0000000001a1"
	membershipTestMembershipID   = "0193a1b2-0000-7000-8000-0000000001a2"
	membershipTestGroupID        = "0193a1b2-0000-7000-8000-0000000001a3"
	membershipTestWorkspaceID    = "0193a1b2-0000-7000-8000-0000000001a4"
	membershipTestUserID         = "0193a1b2-0000-7000-8000-0000000001a5"
	membershipTestTeamID         = "0193a1b2-0000-7000-8000-0000000001a6"
	membershipTestServiceAccount = "0193a1b2-0000-7000-8000-0000000001a7"
	membershipTestRoleID         = "0193a1b2-0000-7000-8000-0000000001a8"
)

func TestNamespaceMembershipConstructors(t *testing.T) {
	inGroup := func(member func(*models.NamespaceMembership)) *models.NamespaceMembership {
		membership := &models.NamespaceMembership{
			Metadata:  models.ResourceMetadata{ID: membershipTestMembershipID},
			Namespace: models.MembershipNamespace{Path: "acme/team/app", GroupID: ptr.String(membershipTestGroupID)},
			RoleID:    membershipTestRoleID,
		}
		member(membership)
		return membership
	}
	userMember := func(m *models.NamespaceMembership) { m.UserID = ptr.String(membershipTestUserID) }
	teamMember := func(m *models.NamespaceMembership) { m.TeamID = ptr.String(membershipTestTeamID) }

	inWorkspace := inGroup(func(m *models.NamespaceMembership) {
		m.ServiceAccountID = ptr.String(membershipTestServiceAccount)
		m.Namespace = models.MembershipNamespace{Path: "acme/ws", WorkspaceID: ptr.String(membershipTestWorkspaceID)}
	})

	role := &models.Role{Metadata: models.ResourceMetadata{ID: membershipTestRoleID}, Name: "deployer"}
	membershipTarget := audit.Target{Type: trn.TypeNamespaceMembership, ID: membershipTestMembershipID}
	groupTarget := audit.Target{Type: trn.TypeGroup, ID: membershipTestGroupID, Name: "app", GroupPath: "acme/team"}
	workspaceTarget := audit.Target{Type: trn.TypeWorkspace, ID: membershipTestWorkspaceID, Name: "ws", GroupPath: "acme"}
	// Members are recorded by ID only, never by a user's name.
	userTarget := audit.Target{Type: trn.TypeUser, ID: membershipTestUserID}
	serviceAccountTarget := audit.Target{Type: trn.TypeServiceAccount, ID: membershipTestServiceAccount}
	previousRole := &models.Role{Metadata: models.ResourceMetadata{ID: models.ViewerRoleID.String()}, Name: "viewer"}

	tests := []struct {
		input           *audit.CreateAuditEventInput
		name            string
		action          audit.Action
		namespace       string
		details         string
		activityAction  models.ActivityEventAction
		activityType    models.ActivityEventTargetType
		activityID      string
		activityPayload string
		targets         []audit.Target
	}{
		{
			name:            "create a user membership in a group",
			input:           audit.NamespaceMembershipCreate(inGroup(userMember), role),
			action:          audit.ActionNamespaceMembershipCreate,
			namespace:       "acme/team/app",
			targets:         []audit.Target{membershipTarget, groupTarget, userTarget},
			details:         `{"member_type":"user","member_id":"` + membershipTestUserID + `","role_id":"` + membershipTestRoleID + `"}`,
			activityAction:  models.ActionCreateMembership,
			activityType:    models.TargetGroup,
			activityID:      membershipTestGroupID,
			activityPayload: `{"userId":"` + membershipTestUserID + `","serviceAccountId":null,"teamId":null,"role":"deployer"}`,
		},
		{
			name:            "create a service account membership in a workspace",
			input:           audit.NamespaceMembershipCreate(inWorkspace, role),
			action:          audit.ActionNamespaceMembershipCreate,
			namespace:       "acme/ws",
			targets:         []audit.Target{membershipTarget, workspaceTarget, serviceAccountTarget},
			details:         `{"member_type":"service_account","member_id":"` + membershipTestServiceAccount + `","role_id":"` + membershipTestRoleID + `"}`,
			activityAction:  models.ActionCreateMembership,
			activityType:    models.TargetWorkspace,
			activityID:      membershipTestWorkspaceID,
			activityPayload: `{"userId":null,"serviceAccountId":"` + membershipTestServiceAccount + `","teamId":null,"role":"deployer"}`,
		},
		{
			name:      "update a user membership in a group",
			input:     audit.NamespaceMembershipUpdate(inGroup(userMember), previousRole, role),
			action:    audit.ActionNamespaceMembershipUpdate,
			namespace: "acme/team/app",
			targets:   []audit.Target{membershipTarget, groupTarget, userTarget},
			details: `{"member_type":"user","member_id":"` + membershipTestUserID + `","role_id":"` + membershipTestRoleID +
				`","previous":{"role_id":"` + models.ViewerRoleID.String() + `"}}`,
			activityAction:  models.ActionUpdate,
			activityType:    models.TargetNamespaceMembership,
			activityID:      membershipTestMembershipID,
			activityPayload: `{"prevRole":"viewer","newRole":"deployer"}`,
		},
		{
			name:            "delete a team membership from a group",
			input:           audit.NamespaceMembershipDelete(inGroup(teamMember)),
			action:          audit.ActionNamespaceMembershipDelete,
			namespace:       "acme/team/app",
			targets:         []audit.Target{membershipTarget, groupTarget, {Type: trn.TypeTeam, ID: membershipTestTeamID}},
			details:         `{"member_type":"team","member_id":"` + membershipTestTeamID + `","role_id":"` + membershipTestRoleID + `"}`,
			activityAction:  models.ActionRemoveMembership,
			activityType:    models.TargetGroup,
			activityID:      membershipTestGroupID,
			activityPayload: `{"userId":null,"serviceAccountId":null,"teamId":"` + membershipTestTeamID + `"}`,
		},
		{
			name:            "delete a service account membership from a workspace",
			input:           audit.NamespaceMembershipDelete(inWorkspace),
			action:          audit.ActionNamespaceMembershipDelete,
			namespace:       "acme/ws",
			targets:         []audit.Target{membershipTarget, workspaceTarget, serviceAccountTarget},
			details:         `{"member_type":"service_account","member_id":"` + membershipTestServiceAccount + `","role_id":"` + membershipTestRoleID + `"}`,
			activityAction:  models.ActionRemoveMembership,
			activityType:    models.TargetWorkspace,
			activityID:      membershipTestWorkspaceID,
			activityPayload: `{"userId":null,"serviceAccountId":"` + membershipTestServiceAccount + `","teamId":null}`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			// A user caller gets the activity event; the system doesn't.
			for _, isUser := range []bool{true, false} {
				event, activityEvents := membershipTestWrite(t, isUser, test.input)

				assert.Equal(t, test.action, event.Action)
				assert.Equal(t, test.namespace, event.NamespacePathSnapshot)
				assert.Equal(t, audittest.GroupID("acme"), event.RootGroupID)
				assert.Equal(t, test.targets, event.Targets)
				assert.JSONEq(t, test.details, string(event.Details))

				if !isUser {
					assert.Empty(t, activityEvents)
					continue
				}
				require.Len(t, activityEvents, 1)
				assert.Equal(t, test.activityAction, activityEvents[0].Action)
				assert.Equal(t, test.activityType, activityEvents[0].TargetType)
				assert.Equal(t, test.activityID, activityEvents[0].TargetID)
				assert.Equal(t, test.namespace, *activityEvents[0].NamespacePath)
				assert.Equal(t, membershipTestCallerID, *activityEvents[0].UserID)
				assert.JSONEq(t, test.activityPayload, string(activityEvents[0].Payload))
			}
		})
	}
}

func TestNamespaceMembershipWithoutNamespaceIsRejected(t *testing.T) {
	membership := &models.NamespaceMembership{
		Metadata:  models.ResourceMetadata{ID: membershipTestMembershipID},
		Namespace: models.MembershipNamespace{Path: "acme"},
		UserID:    ptr.String(membershipTestUserID),
	}

	dbClient := db.Client{}
	recorder := audittest.Stub(t, &dbClient)
	ctx := auth.WithCaller(context.Background(), &auth.SystemCaller{})

	assert.Error(t, audit.CreateAuditEvent(ctx, &dbClient, audit.NamespaceMembershipDelete(membership)))
	assert.Empty(t, recorder.Actions())
}

// membershipTestWrite writes input as a user or the system, and returns the event and activity events written.
func membershipTestWrite(t *testing.T, isUser bool, input *audit.CreateAuditEventInput) (*audit.Event, []*models.ActivityEvent) {
	t.Helper()

	var caller auth.Caller = &auth.SystemCaller{}
	if isUser {
		caller = auth.NewUserCaller(&models.User{Metadata: models.ResourceMetadata{ID: membershipTestCallerID}}, nil, nil, nil, nil)
	}

	dbClient := db.Client{}
	recorder := audittest.Stub(t, &dbClient)
	require.NoError(t, audit.CreateAuditEvent(auth.WithCaller(context.Background(), caller), &dbClient, input))
	require.Len(t, recorder.Events(), 1)

	return recorder.Events()[0], recorder.ActivityEvents()
}
