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
	teamTestCallerID = "0193a1b2-0000-7000-8000-0000000004a1"
	teamTestTeamID   = "0193a1b2-0000-7000-8000-0000000004a2"
	teamTestUserID   = "0193a1b2-0000-7000-8000-0000000004a3"
)

func TestTeamConstructors(t *testing.T) {
	team := &models.Team{Metadata: models.ResourceMetadata{ID: teamTestTeamID}, Name: "platform", Description: "old"}
	updated := *team
	updated.Name, updated.Description, updated.SCIMExternalID = "platform-eng", "new", "ext-1"
	member := &models.TeamMember{UserID: teamTestUserID, TeamID: teamTestTeamID, IsMaintainer: true}

	teamTarget := audit.Target{Type: trn.TypeTeam, ID: teamTestTeamID, Name: "platform"}
	userTarget := audit.Target{Type: trn.TypeUser, ID: teamTestUserID}

	tests := []struct {
		input           *audit.CreateAuditEventInput
		name            string
		action          audit.Action
		details         string
		activityAction  models.ActivityEventAction
		activityPayload string
		targets         []audit.Target
	}{
		{
			name:           "create",
			input:          audit.TeamCreate(team),
			action:         audit.ActionTeamCreate,
			targets:        []audit.Target{teamTarget},
			details:        `{}`,
			activityAction: models.ActionCreate,
		},
		{
			name:           "update records the changed fields, never the description",
			input:          audit.TeamUpdate(team, &updated),
			action:         audit.ActionTeamUpdate,
			targets:        []audit.Target{{Type: trn.TypeTeam, ID: teamTestTeamID, Name: "platform-eng"}},
			details:        `{"changed_fields":["name","description","scim_external_id"]}`,
			activityAction: models.ActionUpdate,
		},
		{
			name:           "update with no change",
			input:          audit.TeamUpdate(team, team),
			action:         audit.ActionTeamUpdate,
			targets:        []audit.Target{teamTarget},
			details:        `{"changed_fields":[]}`,
			activityAction: models.ActionUpdate,
		},
		{
			name:    "delete writes no activity event",
			input:   audit.TeamDelete(team),
			action:  audit.ActionTeamDelete,
			targets: []audit.Target{teamTarget},
			details: `{}`,
		},
		{
			name:            "member add",
			input:           audit.TeamMemberAdd(team, member),
			action:          audit.ActionTeamMemberAdd,
			targets:         []audit.Target{teamTarget, userTarget},
			details:         `{"user_id":"` + teamTestUserID + `","maintainer":true}`,
			activityAction:  models.ActionAddMember,
			activityPayload: `{"userId":"` + teamTestUserID + `","maintainer":true}`,
		},
		{
			name:            "member update records a maintainer change to false",
			input:           audit.TeamMemberUpdate(team, &models.TeamMember{UserID: teamTestUserID, TeamID: teamTestTeamID}, true),
			action:          audit.ActionTeamMemberUpdate,
			targets:         []audit.Target{teamTarget, userTarget},
			details:         `{"user_id":"` + teamTestUserID + `","maintainer":false,"previous":{"maintainer":true}}`,
			activityAction:  models.ActionUpdateMember,
			activityPayload: `{"userId":"` + teamTestUserID + `","maintainer":false}`,
		},
		{
			name:            "member update that leaves the role as it was records no change",
			input:           audit.TeamMemberUpdate(team, &models.TeamMember{UserID: teamTestUserID, TeamID: teamTestTeamID, IsMaintainer: true}, true),
			action:          audit.ActionTeamMemberUpdate,
			targets:         []audit.Target{teamTarget, userTarget},
			details:         `{"user_id":"` + teamTestUserID + `","maintainer":true}`,
			activityAction:  models.ActionUpdateMember,
			activityPayload: `{"userId":"` + teamTestUserID + `","maintainer":true}`,
		},
		{
			name:            "member remove",
			input:           audit.TeamMemberRemove(team, member),
			action:          audit.ActionTeamMemberRemove,
			targets:         []audit.Target{teamTarget, userTarget},
			details:         `{"user_id":"` + teamTestUserID + `"}`,
			activityAction:  models.ActionRemoveMember,
			activityPayload: `{"userId":"` + teamTestUserID + `"}`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			// A user caller gets the activity event; the system doesn't.
			for _, isUser := range []bool{true, false} {
				event, activityEvents := teamTestWrite(t, isUser, test.input)

				assert.Equal(t, test.action, event.Action)
				// Teams have no namespace, so their events go to the system log.
				assert.Empty(t, event.RootGroupID)
				assert.Empty(t, event.NamespacePathSnapshot)
				assert.Equal(t, test.targets, event.Targets)
				assert.JSONEq(t, test.details, string(event.Details))

				if !isUser || test.activityAction == "" {
					assert.Empty(t, activityEvents)
					continue
				}
				require.Len(t, activityEvents, 1)
				assert.Equal(t, test.activityAction, activityEvents[0].Action)
				assert.Equal(t, models.TargetTeam, activityEvents[0].TargetType)
				assert.Equal(t, teamTestTeamID, activityEvents[0].TargetID)
				assert.Nil(t, activityEvents[0].NamespacePath)
				assert.Equal(t, teamTestCallerID, *activityEvents[0].UserID)
				if test.activityPayload == "" {
					assert.Nil(t, activityEvents[0].Payload)
				} else {
					assert.JSONEq(t, test.activityPayload, string(activityEvents[0].Payload))
				}
			}
		})
	}
}

func TestTeamConstructorsSCIMCaller(t *testing.T) {
	team := &models.Team{Metadata: models.ResourceMetadata{ID: teamTestTeamID}, Name: "platform"}

	dbClient := db.Client{}
	recorder := audittest.Stub(t, &dbClient)
	ctx := auth.WithCaller(context.Background(), auth.NewSCIMCaller(nil, "https://idp.example.com"))

	// SCIM group provisioning is recorded as team actions by the scim actor, with no activity event.
	require.NoError(t, audit.CreateAuditEvent(ctx, &dbClient, audit.TeamCreate(team)))
	require.Len(t, recorder.Events(), 1)
	assert.Equal(t, audit.ActorTypeSCIM, recorder.Events()[0].Actor.Type)
	assert.Empty(t, recorder.ActivityEvents())
}

// teamTestWrite writes input as a user or the system, and returns the event and activity events written.
func teamTestWrite(t *testing.T, isUser bool, input *audit.CreateAuditEventInput) (*audit.Event, []*models.ActivityEvent) {
	t.Helper()

	var caller auth.Caller = &auth.SystemCaller{}
	if isUser {
		caller = auth.NewUserCaller(&models.User{Metadata: models.ResourceMetadata{ID: teamTestCallerID}}, nil, nil, nil, nil)
	}

	dbClient := db.Client{}
	recorder := audittest.Stub(t, &dbClient)
	require.NoError(t, audit.CreateAuditEvent(auth.WithCaller(context.Background(), caller), &dbClient, input))
	require.Len(t, recorder.Events(), 1)

	return recorder.Events()[0], recorder.ActivityEvents()
}
