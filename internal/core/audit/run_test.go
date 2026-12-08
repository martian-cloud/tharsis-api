package audit_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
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
	runTestCallerID      = "0193a1b2-0000-7000-8000-0000000004a1"
	runTestRunID         = "0193a1b2-0000-7000-8000-0000000004a2"
	runTestWorkspaceID   = "0193a1b2-0000-7000-8000-0000000004a3"
	runTestConfigID      = "0193a1b2-0000-7000-8000-0000000004a4"
	runTestGateID        = "0193a1b2-0000-7000-8000-0000000004a5"
	runTestWorkspacePath = "acme/team/ws"
	runTestIdentityID    = "0193a1b2-0000-7000-8000-0000000004a6"
	runTestCheckID       = "0193a1b2-0000-7000-8000-0000000004a7"
	runTestPolicyID      = "0193a1b2-0000-7000-8000-0000000004a8"
	runTestOtherPolicyID = "0193a1b2-0000-7000-8000-0000000004a9"
)

func TestRunConstructors(t *testing.T) {
	workspace := &models.Workspace{
		Metadata: models.ResourceMetadata{ID: runTestWorkspaceID},
		Name:     "ws",
		FullPath: runTestWorkspacePath,
	}
	standardRun := &models.Run{
		Metadata:               models.ResourceMetadata{ID: runTestRunID},
		ConfigurationVersionID: new(runTestConfigID),
		Apply:                  &models.Apply{ManagedIdentityIDs: []string{runTestIdentityID}},
		Plan:                   models.Plan{Summary: models.PlanSummary{ResourceAdditions: 3, ResourceChanges: 2, ResourceDestructions: 1}},
		TerraformVersion:       "1.9.0",
		Refresh:                true,
		AutoApply:              true,
		TargetAddresses:        []string{"aws_instance.web", "module.vpc"},
	}
	moduleSource := "tharsis.example.com/acme/vpc/aws"
	assessmentRun := &models.Run{
		Metadata:        models.ResourceMetadata{ID: runTestRunID},
		IsAssessmentRun: true,
		Refresh:         true,
		ModuleSource:    &moduleSource,
		ModuleVersion:   new("1.2.0"),
		ModuleDigest:    bytes.Repeat([]byte{0xab}, 32),
	}
	remoteModuleRun := &models.Run{
		Metadata:     models.ResourceMetadata{ID: runTestRunID},
		IsDestroy:    true,
		ModuleSource: new("git::https://user:token@example.com/vpc.git"),
		Apply:        &models.Apply{},
	}
	identityIDs := make([]string, audit.MaxRunManagedIdentities+1)
	for i := range identityIDs {
		identityIDs[i] = fmt.Sprintf("0193a1b2-0000-7000-8000-%012d", i)
	}
	manyIdentitiesRun := &models.Run{Metadata: models.ResourceMetadata{ID: runTestRunID}, Apply: &models.Apply{ManagedIdentityIDs: identityIDs}}
	firstIdentities, err := json.Marshal(identityIDs[:audit.MaxRunManagedIdentities])
	require.NoError(t, err)

	gate := &models.RunGate{
		Metadata:      models.ResourceMetadata{ID: runTestGateID},
		RunID:         runTestRunID,
		Type:          models.RunGateTypeOPAPolicy,
		PolicyCheckID: runTestCheckID,
		Status:        models.RunGatePending,
		ApprovalRules: []*models.RunGateApprovalRule{{Name: runTestPolicyID}, {Name: runTestOtherPolicyID}},
	}
	approvedGate := *gate
	approvedGate.Status = models.RunGateApproved
	overriddenGate := *gate
	overriddenGate.Status = models.RunGateOverridden
	comment := "ship it"

	runTarget := audit.Target{Type: trn.TypeRun, ID: runTestRunID}
	workspaceTarget := audit.Target{Type: trn.TypeWorkspace, ID: runTestWorkspaceID, Name: "ws", GroupPath: "acme/team"}
	gateTargets := []audit.Target{{Type: trn.TypeRunGate, ID: runTestGateID}, runTarget}

	tests := []struct {
		input           *audit.CreateAuditEventInput
		name            string
		action          audit.Action
		details         string
		activityType    models.ActivityEventTargetType
		activityID      string
		activityPayload string
		targets         []audit.Target
		activityAction  models.ActivityEventAction
	}{
		{
			name:    "create a run from a configuration version",
			input:   audit.RunCreate(standardRun, workspace, false),
			action:  audit.ActionRunCreate,
			targets: []audit.Target{runTarget, workspaceTarget},
			details: `{"speculative":false,"refresh":true,"auto_apply":true,"target_address_count":2,"terraform_version":"1.9.0",` +
				`"configuration_version_id":"` + runTestConfigID + `"}`,
			activityAction: models.ActionCreate,
			activityType:   models.TargetRun,
			activityID:     runTestRunID,
		},
		{
			name:    "create an assessment run from a registry module",
			input:   audit.RunCreate(assessmentRun, workspace, true),
			action:  audit.ActionRunCreate,
			targets: []audit.Target{runTarget, workspaceTarget},
			details: `{"speculative":true,"assessment":true,"refresh":true,` +
				`"module_source":"tharsis.example.com/acme/vpc/aws","module_version":"1.2.0","module_digest":"` + strings.Repeat("ab", 32) + `"}`,
			activityAction: models.ActionCreate,
			activityType:   models.TargetRun,
			activityID:     runTestRunID,
		},
		{
			// A remote source URL can hold credentials, so it isn't recorded.
			name:           "create a destroy run from a remote module",
			input:          audit.RunCreate(remoteModuleRun, workspace, false),
			action:         audit.ActionRunCreate,
			targets:        []audit.Target{runTarget, workspaceTarget},
			details:        `{"speculative":false,"destroy":true,"refresh":false}`,
			activityAction: models.ActionCreate,
			activityType:   models.TargetRun,
			activityID:     runTestRunID,
		},
		{
			name:    "apply a run",
			input:   audit.RunApply(standardRun, runTestWorkspacePath),
			action:  audit.ActionRunApply,
			targets: []audit.Target{runTarget},
			details: `{"managed_identity_ids":["` + runTestIdentityID + `"],"resource_additions":3,"resource_changes":2,` +
				`"resource_destructions":1,"resource_imports":0}`,
		},
		{
			name:    "apply a run with more managed identities than are recorded",
			input:   audit.RunApply(manyIdentitiesRun, runTestWorkspacePath),
			action:  audit.ActionRunApply,
			targets: []audit.Target{runTarget},
			details: `{"managed_identity_ids":` + string(firstIdentities) + `,"managed_identities_truncated":true,` +
				`"resource_additions":0,"resource_changes":0,"resource_destructions":0,"resource_imports":0}`,
		},
		{
			name:            "force cancel a run",
			input:           audit.RunCancel(standardRun, runTestWorkspacePath, true, models.RunApplying),
			action:          audit.ActionRunCancel,
			targets:         []audit.Target{runTarget},
			details:         `{"force":true,"run_status":"applying"}`,
			activityAction:  models.ActionUpdate,
			activityType:    models.TargetRun,
			activityID:      runTestRunID,
			activityPayload: `{"type":"cancel"}`,
		},
		{
			name:            "discard a run",
			input:           audit.RunDiscard(standardRun, runTestWorkspacePath, false),
			action:          audit.ActionRunDiscard,
			targets:         []audit.Target{runTarget},
			details:         `{}`,
			activityAction:  models.ActionUpdate,
			activityType:    models.TargetRun,
			activityID:      runTestRunID,
			activityPayload: `{"type":"discard"}`,
		},
		{
			name:    "discard a stale run without its activity event",
			input:   audit.RunDiscard(standardRun, runTestWorkspacePath, true),
			action:  audit.ActionRunDiscard,
			targets: []audit.Target{runTarget},
			details: `{}`,
		},
		{
			name:            "undiscard a run",
			input:           audit.RunUndiscard(standardRun, runTestWorkspacePath),
			action:          audit.ActionRunUndiscard,
			targets:         []audit.Target{runTarget},
			details:         `{}`,
			activityAction:  models.ActionUpdate,
			activityType:    models.TargetRun,
			activityID:      runTestRunID,
			activityPayload: `{"type":"undiscard"}`,
		},
		{
			name:            "enable auto-apply",
			input:           audit.RunAutoApplySet(standardRun, runTestWorkspacePath, true),
			action:          audit.ActionRunAutoApplySet,
			targets:         []audit.Target{runTarget},
			details:         `{"enabled":true,"managed_identity_ids":["` + runTestIdentityID + `"],"previous":{"enabled":false}}`,
			activityAction:  models.ActionUpdate,
			activityType:    models.TargetRun,
			activityID:      runTestRunID,
			activityPayload: `{"type":"enable_auto_apply"}`,
		},
		{
			name:            "disable auto-apply",
			input:           audit.RunAutoApplySet(standardRun, runTestWorkspacePath, false),
			action:          audit.ActionRunAutoApplySet,
			targets:         []audit.Target{runTarget},
			details:         `{"enabled":false,"previous":{"enabled":true}}`,
			activityAction:  models.ActionUpdate,
			activityType:    models.TargetRun,
			activityID:      runTestRunID,
			activityPayload: `{"type":"disable_auto_apply"}`,
		},
		{
			name:            "retry a run node",
			input:           audit.RunNodeRetry(standardRun, runTestWorkspacePath, "post_plan.opa", "soft_failed"),
			action:          audit.ActionRunNodeRetry,
			targets:         []audit.Target{runTarget},
			details:         `{"node_path":"post_plan.opa","previous":{"status":"soft_failed"}}`,
			activityAction:  models.ActionUpdate,
			activityType:    models.TargetRun,
			activityID:      runTestRunID,
			activityPayload: `{"type":"retry","nodePath":"post_plan.opa"}`,
		},
		{
			name:    "approve a run gate keeps the comment out of the audit event",
			input:   audit.RunGateApprove(&approvedGate, runTestWorkspacePath, &comment, []string{runTestPolicyID}),
			action:  audit.ActionRunGateApprove,
			targets: gateTargets,
			details: `{"gate_type":"opa_policy","policy_check_id":"` + runTestCheckID + `","status":"approved",` +
				`"policy_ids":["` + runTestPolicyID + `"]}`,
			activityAction:  models.ActionUpdate,
			activityType:    models.TargetRunGate,
			activityID:      runTestGateID,
			activityPayload: `{"type":"approve","comment":"ship it"}`,
		},
		{
			name:    "reject a run gate",
			input:   audit.RunGateReject(gate, runTestWorkspacePath, &comment, []string{runTestPolicyID}),
			action:  audit.ActionRunGateReject,
			targets: gateTargets,
			details: `{"gate_type":"opa_policy","policy_check_id":"` + runTestCheckID + `","status":"pending",` +
				`"policy_ids":["` + runTestPolicyID + `"]}`,
			activityAction:  models.ActionUpdate,
			activityType:    models.TargetRunGate,
			activityID:      runTestGateID,
			activityPayload: `{"type":"reject","comment":"ship it"}`,
		},
		{
			name:    "override a run gate bypasses every policy on it",
			input:   audit.RunGateOverride(&overriddenGate, runTestWorkspacePath, nil),
			action:  audit.ActionRunGateOverride,
			targets: gateTargets,
			details: `{"gate_type":"opa_policy","policy_check_id":"` + runTestCheckID + `","status":"overridden",` +
				`"policy_ids":["` + runTestPolicyID + `","` + runTestOtherPolicyID + `"]}`,
			activityAction:  models.ActionUpdate,
			activityType:    models.TargetRunGate,
			activityID:      runTestGateID,
			activityPayload: `{"type":"override"}`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			// A user caller gets the activity event, if the action has one; the system doesn't.
			for _, isUser := range []bool{true, false} {
				event, activityEvents := runTestWrite(t, isUser, test.input)

				assert.Equal(t, test.action, event.Action)
				assert.Equal(t, runTestWorkspacePath, event.NamespacePathSnapshot)
				assert.Equal(t, audittest.GroupID("acme"), event.RootGroupID)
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
				assert.Equal(t, runTestWorkspacePath, *activityEvents[0].NamespacePath)
				assert.Equal(t, runTestCallerID, *activityEvents[0].UserID)
				if test.activityPayload == "" {
					assert.Empty(t, activityEvents[0].Payload)
				} else {
					assert.JSONEq(t, test.activityPayload, string(activityEvents[0].Payload))
				}
			}
		})
	}
}

// runTestWrite writes input as a user or the system, and returns the event and activity events written.
func runTestWrite(t *testing.T, isUser bool, input *audit.CreateAuditEventInput) (*audit.Event, []*models.ActivityEvent) {
	t.Helper()

	var caller auth.Caller = &auth.SystemCaller{}
	if isUser {
		caller = auth.NewUserCaller(&models.User{Metadata: models.ResourceMetadata{ID: runTestCallerID}}, nil, nil, nil, nil)
	}

	dbClient := db.Client{}
	recorder := audittest.Stub(t, &dbClient)
	require.NoError(t, audit.CreateAuditEvent(auth.WithCaller(context.Background(), caller), &dbClient, input))
	require.Len(t, recorder.Events(), 1)

	return recorder.Events()[0], recorder.ActivityEvents()
}
