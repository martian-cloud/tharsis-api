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
	runnerTestCallerID         = "0193a1b2-0000-7000-8000-0000000003a1"
	runnerTestRunnerID         = "0193a1b2-0000-7000-8000-0000000003a2"
	runnerTestGroupID          = "0193a1b2-0000-7000-8000-0000000003a3"
	runnerTestSharedRunnerID   = "0193a1b2-0000-7000-8000-0000000003a4"
	runnerTestServiceAccountID = "0193a1b2-0000-7000-8000-0000000003a5"
	runnerTestSessionID        = "0193a1b2-0000-7000-8000-0000000003a6"
)

func TestRunnerConstructors(t *testing.T) {
	groupRunner := &models.Runner{
		Metadata: models.ResourceMetadata{ID: runnerTestRunnerID, TRN: trn.TypeRunner.Build("acme/team/builder")},
		Type:     models.GroupRunnerType,
		Name:     "builder",
		GroupID:  ptr.String(runnerTestGroupID),
		Tags:     []string{"linux"},
		JobLimit: 2,
	}
	sharedRunner := &models.Runner{
		Metadata: models.ResourceMetadata{ID: runnerTestSharedRunnerID, TRN: trn.TypeRunner.Build("shared")},
		Type:     models.SharedRunnerType,
		Name:     "shared",
		Disabled: true,
	}

	updated := *groupRunner
	updated.Description = "new"
	updated.Disabled = true
	updated.Tags = []string{"linux", "arm"}
	updated.RunUntaggedJobs = true
	updated.JobLimit = 3

	sharedUpdated := *sharedRunner
	sharedUpdated.Disabled = false

	serviceAccount := &models.ServiceAccount{
		Metadata: models.ResourceMetadata{ID: runnerTestServiceAccountID, TRN: trn.TypeServiceAccount.Build("acme/deployer")},
		Name:     "deployer",
	}
	session := &models.RunnerSession{Metadata: models.ResourceMetadata{ID: runnerTestSessionID}, RunnerID: runnerTestRunnerID, Internal: true}

	groupTarget := audit.Target{Type: trn.TypeRunner, ID: runnerTestRunnerID, Name: "builder", GroupPath: "acme/team"}
	sharedTarget := audit.Target{Type: trn.TypeRunner, ID: runnerTestSharedRunnerID, Name: "shared"}

	tests := []struct {
		input   *audit.CreateAuditEventInput
		name    string
		action  audit.Action
		details string
		// namespace is empty for the system log.
		namespace       string
		activityAction  models.ActivityEventAction
		activityType    models.ActivityEventTargetType
		activityID      string
		activityPayload string
		targets         []audit.Target
	}{
		{
			name:           "create a group runner",
			input:          audit.RunnerCreate(groupRunner),
			action:         audit.ActionRunnerCreate,
			namespace:      "acme/team",
			targets:        []audit.Target{groupTarget},
			details:        `{"type":"group"}`,
			activityAction: models.ActionCreate,
			activityType:   models.TargetRunner,
			activityID:     runnerTestRunnerID,
		},
		{
			name:    "create a shared runner in the system log",
			input:   audit.RunnerCreate(sharedRunner),
			action:  audit.ActionRunnerCreate,
			targets: []audit.Target{sharedTarget},
			details: `{"type":"shared","disabled":true}`,
		},
		{
			name:           "update every field of a group runner",
			input:          audit.RunnerUpdate(groupRunner, &updated),
			action:         audit.ActionRunnerUpdate,
			namespace:      "acme/team",
			targets:        []audit.Target{groupTarget},
			details:        `{"changed_fields":["description","disabled","tags","run_untagged_jobs","job_limit"]}`,
			activityAction: models.ActionUpdate,
			activityType:   models.TargetRunner,
			activityID:     runnerTestRunnerID,
		},
		{
			name:      "update a group runner with nothing changed",
			input:     audit.RunnerUpdate(groupRunner, groupRunner),
			action:    audit.ActionRunnerUpdate,
			namespace: "acme/team",
			targets:   []audit.Target{groupTarget},
			details:   `{"changed_fields":[]}`,
			// The activity event is written as before, whatever changed.
			activityAction: models.ActionUpdate,
			activityType:   models.TargetRunner,
			activityID:     runnerTestRunnerID,
		},
		{
			name:    "update a shared runner in the system log",
			input:   audit.RunnerUpdate(sharedRunner, &sharedUpdated),
			action:  audit.ActionRunnerUpdate,
			targets: []audit.Target{sharedTarget},
			details: `{"changed_fields":["disabled"]}`,
		},
		{
			name:            "delete a group runner is recorded on its group",
			input:           audit.RunnerDelete(groupRunner),
			action:          audit.ActionRunnerDelete,
			namespace:       "acme/team",
			targets:         []audit.Target{groupTarget},
			details:         `{}`,
			activityAction:  models.ActionDeleteChildResource,
			activityType:    models.TargetGroup,
			activityID:      runnerTestGroupID,
			activityPayload: `{"name":"builder","id":"` + runnerTestRunnerID + `","type":"RUNNER"}`,
		},
		{
			name:    "delete a shared runner in the system log",
			input:   audit.RunnerDelete(sharedRunner),
			action:  audit.ActionRunnerDelete,
			targets: []audit.Target{sharedTarget},
			details: `{}`,
		},
		{
			name:      "assign a service account",
			input:     audit.RunnerServiceAccountAssign(groupRunner, serviceAccount),
			action:    audit.ActionRunnerServiceAccountAssign,
			namespace: "acme/team",
			targets: []audit.Target{groupTarget, {
				Type: trn.TypeServiceAccount, ID: runnerTestServiceAccountID, Name: "deployer", GroupPath: "acme",
			}},
			details: `{}`,
		},
		{
			name:      "unassign a service account",
			input:     audit.RunnerServiceAccountUnassign(groupRunner, runnerTestServiceAccountID),
			action:    audit.ActionRunnerServiceAccountUnassign,
			namespace: "acme/team",
			targets:   []audit.Target{groupTarget, {Type: trn.TypeServiceAccount, ID: runnerTestServiceAccountID}},
			details:   `{}`,
		},
		{
			name:      "create a session of a group runner",
			input:     audit.RunnerSessionCreate(session, groupRunner),
			action:    audit.ActionRunnerSessionCreate,
			namespace: "acme/team",
			targets:   []audit.Target{{Type: trn.TypeRunnerSession, ID: runnerTestSessionID}, groupTarget},
			details:   `{}`,
		},
		{
			name:    "create a session of a shared runner in the system log",
			input:   audit.RunnerSessionCreate(&models.RunnerSession{Metadata: session.Metadata}, sharedRunner),
			action:  audit.ActionRunnerSessionCreate,
			targets: []audit.Target{{Type: trn.TypeRunnerSession, ID: runnerTestSessionID}, sharedTarget},
			details: `{}`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			// A user caller gets the activity event; the system doesn't.
			for _, isUser := range []bool{true, false} {
				event, activityEvents := runnerTestWrite(t, isUser, test.input)

				assert.Equal(t, test.action, event.Action)
				assert.Equal(t, test.namespace, event.NamespacePathSnapshot)
				if test.namespace == "" {
					assert.Empty(t, event.RootGroupID)
				} else {
					assert.Equal(t, audittest.GroupID("acme"), event.RootGroupID)
				}
				assert.Equal(t, test.targets, event.Targets)
				assert.JSONEq(t, test.details, string(event.Details))

				if !isUser || test.activityAction == "" {
					assert.Empty(t, activityEvents)
					continue
				}
				require.Len(t, activityEvents, 1)
				assert.Equal(t, test.activityAction, activityEvents[0].Action)
				assert.Equal(t, test.activityType, activityEvents[0].TargetType)
				assert.Equal(t, test.activityID, activityEvents[0].TargetID)
				assert.Equal(t, test.namespace, *activityEvents[0].NamespacePath)
				if test.activityPayload == "" {
					assert.Nil(t, activityEvents[0].Payload)
				} else {
					assert.JSONEq(t, test.activityPayload, string(activityEvents[0].Payload))
				}
			}
		})
	}
}

// runnerTestWrite writes input as a user or the system, and returns the event and activity events written.
func runnerTestWrite(t *testing.T, isUser bool, input *audit.CreateAuditEventInput) (*audit.Event, []*models.ActivityEvent) {
	t.Helper()

	var caller auth.Caller = &auth.SystemCaller{}
	if isUser {
		caller = auth.NewUserCaller(&models.User{Metadata: models.ResourceMetadata{ID: runnerTestCallerID}}, nil, nil, nil, nil)
	}

	dbClient := db.Client{}
	recorder := audittest.Stub(t, &dbClient)
	require.NoError(t, audit.CreateAuditEvent(auth.WithCaller(context.Background(), caller), &dbClient, input))
	require.Len(t, recorder.Events(), 1)

	return recorder.Events()[0], recorder.ActivityEvents()
}
