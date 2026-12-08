package audit_test

import (
	"context"
	"testing"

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
	roleTestCallerID = "0193a1b2-0000-7000-8000-0000000004b1"
	roleTestRoleID   = "0193a1b2-0000-7000-8000-0000000004b2"
)

func TestRoleConstructors(t *testing.T) {
	roleTestNew := func(description string, permissions ...models.Permission) *models.Role {
		role := &models.Role{Metadata: models.ResourceMetadata{ID: roleTestRoleID}, Name: "deployer", Description: description}
		role.SetPermissions(permissions)
		return role
	}

	role := roleTestNew("old", models.ViewWorkspacePermission, models.CreateRunPermission, models.ViewWorkspacePermission)
	target := audit.Target{Type: trn.TypeRole, ID: roleTestRoleID, Name: "deployer"}

	tests := []struct {
		input          *audit.CreateAuditEventInput
		name           string
		action         audit.Action
		details        string
		activityAction models.ActivityEventAction
	}{
		{
			name:           "create records the distinct permissions, sorted",
			input:          audit.RoleCreate(role),
			action:         audit.ActionRoleCreate,
			details:        `{"permissions":["run:create","workspace:view"]}`,
			activityAction: models.ActionCreate,
		},
		{
			name:           "create with no permissions",
			input:          audit.RoleCreate(roleTestNew("")),
			action:         audit.ActionRoleCreate,
			details:        `{"permissions":[]}`,
			activityAction: models.ActionCreate,
		},
		{
			name:   "update records the changed fields and the permissions added and removed",
			input:  audit.RoleUpdate(role, roleTestNew("new", models.CreateRunPermission, models.ViewGroupPermission)),
			action: audit.ActionRoleUpdate,
			details: `{"changed_fields":["description","permissions"],` +
				`"permissions_added":["group:view"],"permissions_removed":["workspace:view"]}`,
			activityAction: models.ActionUpdate,
		},
		{
			name:           "update of the description only",
			input:          audit.RoleUpdate(role, roleTestNew("new", models.CreateRunPermission, models.ViewWorkspacePermission)),
			action:         audit.ActionRoleUpdate,
			details:        `{"changed_fields":["description"]}`,
			activityAction: models.ActionUpdate,
		},
		{
			name:    "delete writes no activity event",
			input:   audit.RoleDelete(role, false, 0),
			action:  audit.ActionRoleDelete,
			details: `{}`,
		},
		{
			name:    "forced delete counts the memberships it removed",
			input:   audit.RoleDelete(role, true, 3),
			action:  audit.ActionRoleDelete,
			details: `{"force":true,"deleted_membership_count":3}`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			// A user caller gets the activity event; the system doesn't.
			for _, isUser := range []bool{true, false} {
				event, activityEvents := roleTestWrite(t, isUser, test.input)

				assert.Equal(t, test.action, event.Action)
				// Roles have no namespace, so their events go to the system log.
				assert.Empty(t, event.RootGroupID)
				assert.Equal(t, []audit.Target{target}, event.Targets)
				assert.JSONEq(t, test.details, string(event.Details))

				if !isUser || test.activityAction == "" {
					assert.Empty(t, activityEvents)
					continue
				}
				require.Len(t, activityEvents, 1)
				assert.Equal(t, test.activityAction, activityEvents[0].Action)
				assert.Equal(t, models.TargetRole, activityEvents[0].TargetType)
				assert.Equal(t, roleTestRoleID, activityEvents[0].TargetID)
				assert.Nil(t, activityEvents[0].NamespacePath)
				assert.Nil(t, activityEvents[0].Payload)
				assert.Equal(t, roleTestCallerID, *activityEvents[0].UserID)
			}
		})
	}
}

// roleTestWrite writes input as a user or the system, and returns the event and activity events written.
func roleTestWrite(t *testing.T, isUser bool, input *audit.CreateAuditEventInput) (*audit.Event, []*models.ActivityEvent) {
	t.Helper()

	var caller auth.Caller = &auth.SystemCaller{}
	if isUser {
		caller = auth.NewUserCaller(&models.User{Metadata: models.ResourceMetadata{ID: roleTestCallerID}}, nil, nil, nil, nil)
	}

	dbClient := db.Client{}
	recorder := audittest.Stub(t, &dbClient)
	require.NoError(t, audit.CreateAuditEvent(auth.WithCaller(context.Background(), caller), &dbClient, input))
	require.Len(t, recorder.Events(), 1)

	return recorder.Events()[0], recorder.ActivityEvents()
}
