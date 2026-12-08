package audit_test

import (
	"context"
	"strings"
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
	variableTestCallerID    = "0193a1b2-0000-7000-8000-0000000003a1"
	variableTestVariableID  = "0193a1b2-0000-7000-8000-0000000003a2"
	variableTestGroupID     = "0193a1b2-0000-7000-8000-0000000003a3"
	variableTestWorkspaceID = "0193a1b2-0000-7000-8000-0000000003a4"
)

func TestVariableConstructors(t *testing.T) {
	group := &models.Group{
		Metadata: models.ResourceMetadata{ID: variableTestGroupID},
		Name:     "team",
		FullPath: "acme/team",
		ParentID: "0193a1b2-0000-7000-8000-0000000003a5",
	}
	workspace := &models.Workspace{
		Metadata: models.ResourceMetadata{ID: variableTestWorkspaceID},
		Name:     "ws",
		FullPath: "acme/team/ws",
	}
	variable := func(namespacePath string, sensitive bool) *models.Variable {
		return &models.Variable{
			Metadata:      models.ResourceMetadata{ID: variableTestVariableID},
			Key:           "region",
			Value:         new("us-east-1"),
			Category:      models.TerraformVariableCategory,
			NamespacePath: namespacePath,
			Hcl:           true,
			Sensitive:     sensitive,
		}
	}
	// renamed is a variable that previously had another key, value and hcl setting.
	renamed := func(v *models.Variable) *models.Variable {
		previous := *v
		previous.Key, previous.Value, previous.Hcl = "old-region", new("us-west-2"), false
		return &previous
	}
	variableTarget := audit.Target{Type: trn.TypeVariable, ID: variableTestVariableID, Name: "region"}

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
			name:           "create a variable",
			input:          audit.VariableCreate(variable("acme/team", false)),
			action:         audit.ActionVariableCreate,
			namespace:      "acme/team",
			targets:        []audit.Target{variableTarget},
			details:        `{"category":"terraform","sensitive":false,"hcl":true}`,
			activityAction: models.ActionCreate,
			activityType:   models.TargetVariable,
			activityID:     variableTestVariableID,
		},
		{
			name:           "update records the names of the fields that changed, never their values",
			input:          audit.VariableUpdate(renamed(variable("acme/team", false)), variable("acme/team", false)),
			action:         audit.ActionVariableUpdate,
			namespace:      "acme/team",
			targets:        []audit.Target{variableTarget},
			details:        `{"changed_fields":["key","value","hcl"]}`,
			activityAction: models.ActionUpdate,
			activityType:   models.TargetVariable,
			activityID:     variableTestVariableID,
		},
		{
			name:           "a sensitive variable's value always counts as changed",
			input:          audit.VariableUpdate(variable("acme/team/ws", true), variable("acme/team/ws", true)),
			action:         audit.ActionVariableUpdate,
			namespace:      "acme/team/ws",
			targets:        []audit.Target{variableTarget},
			details:        `{"changed_fields":["value"],"sensitive":true}`,
			activityAction: models.ActionUpdate,
			activityType:   models.TargetVariable,
			activityID:     variableTestVariableID,
		},
		{
			name:           "update with no changed fields",
			input:          audit.VariableUpdate(variable("acme/team", false), variable("acme/team", false)),
			action:         audit.ActionVariableUpdate,
			namespace:      "acme/team",
			targets:        []audit.Target{variableTarget},
			details:        `{"changed_fields":[]}`,
			activityAction: models.ActionUpdate,
			activityType:   models.TargetVariable,
			activityID:     variableTestVariableID,
		},
		{
			name:            "delete a workspace variable",
			input:           audit.VariableDelete(variable("acme/team/ws", false), audit.VariableNamespace{Workspace: workspace}),
			action:          audit.ActionVariableDelete,
			namespace:       "acme/team/ws",
			targets:         []audit.Target{variableTarget},
			details:         `{}`,
			activityAction:  models.ActionDeleteChildResource,
			activityType:    models.TargetWorkspace,
			activityID:      variableTestWorkspaceID,
			activityPayload: `{"name":"region","id":"` + variableTestVariableID + `","type":"VARIABLE"}`,
		},
		{
			name:            "delete a group variable",
			input:           audit.VariableDelete(variable("acme/team", false), audit.VariableNamespace{Group: group}),
			action:          audit.ActionVariableDelete,
			namespace:       "acme/team",
			targets:         []audit.Target{variableTarget},
			details:         `{}`,
			activityAction:  models.ActionDeleteChildResource,
			activityType:    models.TargetGroup,
			activityID:      variableTestGroupID,
			activityPayload: `{"name":"region","id":"` + variableTestVariableID + `","type":"VARIABLE"}`,
		},
		{
			name:      "set a group's variables",
			input:     audit.VariableSet(audit.VariableNamespace{Group: group}, models.EnvironmentVariableCategory, 2, 1, 0),
			action:    audit.ActionVariableSet,
			namespace: "acme/team",
			targets: []audit.Target{
				{Type: trn.TypeGroup, ID: variableTestGroupID, Name: "team", GroupPath: "acme"},
			},
			details:        `{"category":"environment","created_count":2,"updated_count":1,"deleted_count":0}`,
			activityAction: models.ActionSetVariables,
			activityType:   models.TargetGroup,
			activityID:     variableTestGroupID,
		},
		{
			name:      "set a workspace's variables",
			input:     audit.VariableSet(audit.VariableNamespace{Workspace: workspace}, models.TerraformVariableCategory, 0, 0, 3),
			action:    audit.ActionVariableSet,
			namespace: "acme/team/ws",
			targets: []audit.Target{
				{Type: trn.TypeWorkspace, ID: variableTestWorkspaceID, Name: "ws", GroupPath: "acme/team"},
			},
			details:        `{"category":"terraform","created_count":0,"updated_count":0,"deleted_count":3}`,
			activityAction: models.ActionSetVariables,
			activityType:   models.TargetWorkspace,
			activityID:     variableTestWorkspaceID,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			// A user caller gets the activity event; the system doesn't.
			for _, isUser := range []bool{true, false} {
				event, activityEvents := variableTestWrite(t, isUser, test.input)

				assert.Equal(t, test.action, event.Action)
				assert.Equal(t, test.namespace, event.NamespacePathSnapshot)
				assert.Equal(t, test.targets, event.Targets)
				assert.JSONEq(t, test.details, string(event.Details))
				assert.NotContains(t, string(event.Details), "us-east-1")

				if !isUser {
					assert.Empty(t, activityEvents)
					continue
				}
				require.Len(t, activityEvents, 1)
				assert.Equal(t, test.activityAction, activityEvents[0].Action)
				assert.Equal(t, test.activityType, activityEvents[0].TargetType)
				assert.Equal(t, test.activityID, activityEvents[0].TargetID)
				assert.Equal(t, test.namespace, *activityEvents[0].NamespacePath)
				assert.Equal(t, variableTestCallerID, *activityEvents[0].UserID)
				if test.activityPayload == "" {
					assert.Empty(t, activityEvents[0].Payload)
				} else {
					assert.JSONEq(t, test.activityPayload, string(activityEvents[0].Payload))
				}
			}
		})
	}
}

func TestVariableLongKeyIsTruncated(t *testing.T) {
	key := strings.Repeat("k", 300)
	input := audit.VariableCreate(&models.Variable{
		Metadata:      models.ResourceMetadata{ID: variableTestVariableID},
		Key:           key,
		Category:      models.TerraformVariableCategory,
		NamespacePath: "acme",
	})

	event, _ := variableTestWrite(t, false, input)
	assert.Equal(t, key[:256], event.Targets[0].Name)
}

func TestVariableSetWithoutNamespaceIsRejected(t *testing.T) {
	dbClient := db.Client{}
	recorder := audittest.Stub(t, &dbClient)
	ctx := auth.WithCaller(context.Background(), &auth.SystemCaller{})

	input := audit.VariableSet(audit.VariableNamespace{}, models.TerraformVariableCategory, 1, 0, 0)
	assert.Error(t, audit.CreateAuditEvent(ctx, &dbClient, input))
	assert.Empty(t, recorder.Actions())
}

// variableTestWrite writes input as a user or the system, and returns the event and activity events written.
func variableTestWrite(t *testing.T, isUser bool, input *audit.CreateAuditEventInput) (*audit.Event, []*models.ActivityEvent) {
	t.Helper()

	var caller auth.Caller = &auth.SystemCaller{}
	if isUser {
		caller = auth.NewUserCaller(&models.User{Metadata: models.ResourceMetadata{ID: variableTestCallerID}}, nil, nil, nil, nil)
	}

	dbClient := db.Client{}
	recorder := audittest.Stub(t, &dbClient)
	require.NoError(t, audit.CreateAuditEvent(auth.WithCaller(context.Background(), caller), &dbClient, input))
	require.Len(t, recorder.Events(), 1)

	return recorder.Events()[0], recorder.ActivityEvents()
}
