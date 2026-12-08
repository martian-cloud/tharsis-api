package commands

import (
	"context"
	"testing"

	"github.com/aws/smithy-go/ptr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit/audittest"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/run/engine/store"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/run/engine/types"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

const (
	approverID = "11111111-1111-1111-1111-111111111111"
	outsiderID = "22222222-2222-2222-2222-222222222222"
	gateTestID = "0193a1b2-0000-7000-8000-000000000002"
)

// eligibleUserCtx returns a context whose caller is a user with the given ID.
func eligibleUserCtx(dbClient *db.Client, userID string) context.Context {
	caller := auth.NewUserCaller(
		&models.User{Metadata: models.ResourceMetadata{ID: userID}, Email: "user@example.com"},
		nil,
		dbClient,
		nil,
		nil,
	)
	return auth.WithCaller(context.Background(), caller)
}

// awaitingOverrideRun returns a run parked at the post-plan decision point with one soft-failed
// policy check, the state every gate decision acts on.
func awaitingOverrideRun() *models.Run {
	return &models.Run{
		Metadata: models.ResourceMetadata{ID: auditTestRunID, TRN: trn.TypeRun.Build("groupA", "ws", auditTestRunID)},
		Status:   models.RunPostPlanAwaitingDecision,
		Plan:     models.Plan{ID: "plan-1", Status: models.PlanFinished, HasChanges: true},
		Apply:    &models.Apply{ID: "apply-1", Status: models.ApplyCreated},
		TaskStages: []*models.RunTaskStage{{
			ID:           "ts-post",
			StageName:    models.RunTaskStageNamePostPlan,
			Status:       models.RunTaskStageAwaitingOverride,
			PolicyChecks: []*models.PolicyCheck{{ID: "stage-1", StageName: models.RunTaskStageNamePostPlan, CheckType: models.PolicyKindOPA, Status: models.PolicyCheckSoftFailed}},
		}},
	}
}

// pendingGateWith returns a pending gate with a single approval rule allowing the given user.
func pendingGateWith(ruleName, userID string, requiredApprovals int) *models.RunGate {
	return &models.RunGate{
		Metadata:      models.ResourceMetadata{ID: gateTestID},
		RunID:         auditTestRunID,
		PolicyCheckID: "stage-1",
		Type:          models.RunGateTypeOPAPolicy,
		Status:        models.RunGatePending,
		ApprovalRules: []*models.RunGateApprovalRule{
			{
				Name:              ruleName,
				RequiredApprovals: requiredApprovals,
				AllowedSubjects: []*models.RunGateAllowedSubject{
					{ID: userID, Type: models.RunGateSubjectUser},
				},
			},
		},
	}
}

// --- Approve tests ---

func TestSetRunGateDecision_Approve_GateSatisfied(t *testing.T) {
	ctx := eligibleUserCtx(&db.Client{}, approverID)
	gate := pendingGateWith("p1", approverID, 1)
	run := awaitingOverrideRun()

	approvedGate := &models.RunGate{
		Metadata:      models.ResourceMetadata{ID: gateTestID},
		RunID:         auditTestRunID,
		PolicyCheckID: "stage-1",
		Type:          models.RunGateTypeOPAPolicy,
		Status:        models.RunGateApproved,
	}

	mockGates := db.NewMockRunGates(t)
	mockGates.On("GetRunGateByID", mock.Anything, gateTestID).Return(gate, nil)
	mockGates.On("UpdateRunGate", mock.Anything, mock.MatchedBy(func(g *models.RunGate) bool {
		// A gate cleared by collecting its approvals was overridden by nobody — that distinction is
		// what the run screen keys on to tell an approved gate from a bypassed one.
		return g.Status == models.RunGateApproved && g.OverriddenBy == nil && g.OverrideComment == nil
	})).Return(approvedGate, nil)

	mockApprovals := db.NewMockRunGateApprovals(t)
	mockApprovals.On("GetRunGateApprovalsByGateID", mock.Anything, gateTestID).Return([]models.RunGateApproval{}, nil).Once()
	mockApprovals.On("CreateRunGateApproval", mock.Anything, mock.MatchedBy(func(a *models.RunGateApproval) bool {
		return a.Decision == models.RunGateDecisionApprove && contains(a.CoveredRules, "p1")
	})).Return(&models.RunGateApproval{}, nil)
	mockApprovals.On("GetRunGateApprovalsByGateID", mock.Anything, gateTestID).Return([]models.RunGateApproval{
		{Decision: models.RunGateDecisionApprove, CoveredRules: []string{"p1"}},
	}, nil)

	dbClient := &db.Client{RunGates: mockGates, RunGateApprovals: mockApprovals}
	rec := audittest.Stub(t, dbClient)
	runStore := store.NewRunStore(&db.Client{})
	runStore.AddRun(run)

	cmd := &SetRunGateDecision{dbClient: dbClient, in: &SetRunGateDecisionInput{
		GateID:   gateTestID,
		Decision: GateDecisionApprove,
		Comment:  ptr.String("lgtm"),
		Caller:   callerFromCtx(ctx),
	}}
	require.NoError(t, cmd.Execute(ctx, &types.ExecuteInput{RunStore: runStore}))

	require.NotNil(t, cmd.UpdatedGate)
	assert.Equal(t, models.RunGateApproved, cmd.UpdatedGate.Status)
	assert.Equal(t, models.PolicyCheckOverridden, run.AllPolicyChecks()[0].Status)
	assert.Equal(t, models.RunPlanned, run.Status)
	assertGateEvent(t, rec, audit.ActionRunGateApprove, `{"type":"approve","comment":"lgtm"}`,
		`{"gate_type":"opa_policy","policy_check_id":"stage-1","status":"approved","policy_ids":["p1"]}`)
}

func TestSetRunGateDecision_Approve_GateNotSatisfied(t *testing.T) {
	ctx := eligibleUserCtx(&db.Client{}, approverID)
	gate := pendingGateWith("p1", approverID, 2) // needs 2 approvals
	run := awaitingOverrideRun()

	mockGates := db.NewMockRunGates(t)
	mockGates.On("GetRunGateByID", mock.Anything, gateTestID).Return(gate, nil)

	mockApprovals := db.NewMockRunGateApprovals(t)
	mockApprovals.On("GetRunGateApprovalsByGateID", mock.Anything, gateTestID).Return([]models.RunGateApproval{}, nil).Once()
	mockApprovals.On("CreateRunGateApproval", mock.Anything, mock.Anything).Return(&models.RunGateApproval{}, nil)
	mockApprovals.On("GetRunGateApprovalsByGateID", mock.Anything, gateTestID).Return([]models.RunGateApproval{
		{Decision: models.RunGateDecisionApprove, CoveredRules: []string{"p1"}},
	}, nil)

	dbClient := &db.Client{RunGates: mockGates, RunGateApprovals: mockApprovals}
	rec := audittest.Stub(t, dbClient)
	runStore := store.NewRunStore(&db.Client{})
	runStore.AddRun(run)

	cmd := &SetRunGateDecision{dbClient: dbClient, in: &SetRunGateDecisionInput{
		GateID: gateTestID, Decision: GateDecisionApprove, Caller: callerFromCtx(ctx),
	}}
	require.NoError(t, cmd.Execute(ctx, &types.ExecuteInput{RunStore: runStore}))

	require.NotNil(t, cmd.UpdatedGate)
	assert.Equal(t, models.RunGatePending, cmd.UpdatedGate.Status)
	assert.Equal(t, models.PolicyCheckSoftFailed, run.AllPolicyChecks()[0].Status)
	assertGateEvent(t, rec, audit.ActionRunGateApprove, `{"type":"approve"}`,
		`{"gate_type":"opa_policy","policy_check_id":"stage-1","status":"pending","policy_ids":["p1"]}`)
}

func TestSetRunGateDecision_Approve_IneligibleCaller(t *testing.T) {
	ctx := eligibleUserCtx(&db.Client{}, outsiderID) // outsider not in allowed subjects
	gate := pendingGateWith("p1", approverID, 1)
	run := awaitingOverrideRun()

	mockGates := db.NewMockRunGates(t)
	mockGates.On("GetRunGateByID", mock.Anything, gateTestID).Return(gate, nil)

	dbClient := &db.Client{RunGates: mockGates}
	runStore := store.NewRunStore(&db.Client{})
	runStore.AddRun(run)

	cmd := &SetRunGateDecision{dbClient: dbClient, in: &SetRunGateDecisionInput{
		GateID: gateTestID, Decision: GateDecisionApprove, Caller: callerFromCtx(ctx),
	}}
	err := cmd.Execute(ctx, &types.ExecuteInput{RunStore: runStore})
	require.Error(t, err)
	assert.Equal(t, errors.EForbidden, errors.ErrorCode(err))
}

// --- Reject tests ---

func TestSetRunGateDecision_Reject_RecordedGateStaysPending(t *testing.T) {
	ctx := eligibleUserCtx(&db.Client{}, approverID)
	gate := pendingGateWith("p1", approverID, 1)
	run := awaitingOverrideRun()

	mockGates := db.NewMockRunGates(t)
	mockGates.On("GetRunGateByID", mock.Anything, gateTestID).Return(gate, nil)

	mockApprovals := db.NewMockRunGateApprovals(t)
	mockApprovals.On("GetRunGateApprovalsByGateID", mock.Anything, gateTestID).Return([]models.RunGateApproval{}, nil)
	mockApprovals.On("CreateRunGateApproval", mock.Anything, mock.MatchedBy(func(a *models.RunGateApproval) bool {
		return a.Decision == models.RunGateDecisionReject
	})).Return(&models.RunGateApproval{}, nil)

	dbClient := &db.Client{RunGates: mockGates, RunGateApprovals: mockApprovals}
	rec := audittest.Stub(t, dbClient)
	runStore := store.NewRunStore(&db.Client{})
	runStore.AddRun(run)

	cmd := &SetRunGateDecision{dbClient: dbClient, in: &SetRunGateDecisionInput{
		GateID: gateTestID, Decision: GateDecisionReject, Comment: ptr.String("nope"), Caller: callerFromCtx(ctx),
	}}
	require.NoError(t, cmd.Execute(ctx, &types.ExecuteInput{RunStore: runStore}))

	require.NotNil(t, cmd.UpdatedGate)
	assert.Equal(t, models.RunGatePending, cmd.UpdatedGate.Status)
	assert.Equal(t, models.PolicyCheckSoftFailed, run.AllPolicyChecks()[0].Status)
	assertGateEvent(t, rec, audit.ActionRunGateReject, `{"type":"reject","comment":"nope"}`,
		`{"gate_type":"opa_policy","policy_check_id":"stage-1","status":"pending","policy_ids":["p1"]}`)
}

func TestSetRunGateDecision_Reject_IneligibleCaller(t *testing.T) {
	ctx := eligibleUserCtx(&db.Client{}, outsiderID)
	gate := pendingGateWith("p1", approverID, 1)
	run := awaitingOverrideRun()

	mockGates := db.NewMockRunGates(t)
	mockGates.On("GetRunGateByID", mock.Anything, gateTestID).Return(gate, nil)

	dbClient := &db.Client{RunGates: mockGates}
	runStore := store.NewRunStore(&db.Client{})
	runStore.AddRun(run)

	cmd := &SetRunGateDecision{dbClient: dbClient, in: &SetRunGateDecisionInput{
		GateID: gateTestID, Decision: GateDecisionReject, Caller: callerFromCtx(ctx),
	}}
	err := cmd.Execute(ctx, &types.ExecuteInput{RunStore: runStore})
	require.Error(t, err)
	assert.Equal(t, errors.EForbidden, errors.ErrorCode(err))
}

// --- Override tests ---

// TestSetRunGateDecision_Override verifies the command sets the gate to overridden, records who
// overrode it and why, and advances the blocked policy check. An override writes no approval row, so
// the gate is the only durable trace of the decision. Authorization is the caller's responsibility
// and happens before the command is dispatched; the command does not check permissions.
func TestSetRunGateDecision_Override(t *testing.T) {
	tests := []struct {
		name         string
		comment      *string
		wantComment  *string
		wantActivity string
	}{
		{
			name:         "with a reason",
			comment:      ptr.String("hotfix window"),
			wantComment:  ptr.String("hotfix window"),
			wantActivity: `{"type":"override","comment":"hotfix window"}`,
		},
		{
			name:         "without a reason",
			comment:      nil,
			wantComment:  nil,
			wantActivity: `{"type":"override"}`,
		},
	}

	const overriderID = "8f9a0b1c-2d3e-4f5a-6b7c-8d9e0f1a2b3c"

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gate := &models.RunGate{
				Metadata:      models.ResourceMetadata{ID: gateTestID},
				RunID:         auditTestRunID,
				Type:          models.RunGateTypeOPAPolicy,
				PolicyCheckID: "stage-1",
				Status:        models.RunGatePending,
			}
			run := awaitingOverrideRun()

			overriddenGate := &models.RunGate{
				Metadata:        models.ResourceMetadata{ID: gateTestID},
				RunID:           auditTestRunID,
				Type:            models.RunGateTypeOPAPolicy,
				PolicyCheckID:   "stage-1",
				ApprovalRules:   []*models.RunGateApprovalRule{{Name: "p1"}, {Name: "p2"}},
				Status:          models.RunGateOverridden,
				OverriddenBy:    new(models.NewUserActor(overriderID).WithSubject("admin@example.com")),
				OverrideComment: tt.wantComment,
			}

			mockCaller := auth.NewMockCaller(t)
			mockCaller.On("GetActor").Return(models.NewUserActor(overriderID).WithSubject("admin@example.com"))

			mockGates := db.NewMockRunGates(t)
			mockGates.On("GetRunGateByID", mock.Anything, gateTestID).Return(gate, nil)
			mockGates.On("UpdateRunGate", mock.Anything, mock.MatchedBy(func(g *models.RunGate) bool {
				return g.Status == models.RunGateOverridden &&
					assert.ObjectsAreEqual(new(models.NewUserActor(overriderID).WithSubject("admin@example.com")), g.OverriddenBy) &&
					assert.ObjectsAreEqual(tt.wantComment, g.OverrideComment)
			})).Return(overriddenGate, nil)

			dbClient := &db.Client{RunGates: mockGates}
			rec := audittest.Stub(t, dbClient)
			runStore := store.NewRunStore(&db.Client{})
			runStore.AddRun(run)

			cmd := &SetRunGateDecision{dbClient: dbClient, in: &SetRunGateDecisionInput{
				GateID: gateTestID, Decision: GateDecisionOverride, Comment: tt.comment, Caller: mockCaller,
			}}
			// The audit write resolves the actor from the context's caller.
			ctx := eligibleUserCtx(&db.Client{}, overriderID)
			require.NoError(t, cmd.Execute(ctx, &types.ExecuteInput{RunStore: runStore}))

			require.NotNil(t, cmd.UpdatedGate)
			assert.Equal(t, models.RunGateOverridden, cmd.UpdatedGate.Status)
			assert.Equal(t, new(models.NewUserActor(overriderID).WithSubject("admin@example.com")), cmd.UpdatedGate.OverriddenBy)
			assert.Equal(t, tt.wantComment, cmd.UpdatedGate.OverrideComment)
			assert.Equal(t, models.PolicyCheckOverridden, run.AllPolicyChecks()[0].Status)
			// An override bypasses the approvals of every policy on the gate.
			assertGateEvent(t, rec, audit.ActionRunGateOverride, tt.wantActivity,
				`{"gate_type":"opa_policy","policy_check_id":"stage-1","status":"overridden","policy_ids":["p1","p2"]}`)
		})
	}
}

// --- Gate not pending ---

func TestSetRunGateDecision_NotPending(t *testing.T) {
	for _, decision := range []GateDecision{GateDecisionApprove, GateDecisionReject, GateDecisionOverride} {
		t.Run(string(decision), func(t *testing.T) {
			mockCaller := auth.NewMockCaller(t)

			gate := &models.RunGate{
				Metadata: models.ResourceMetadata{ID: gateTestID},
				Status:   models.RunGateApproved,
			}

			mockGates := db.NewMockRunGates(t)
			mockGates.On("GetRunGateByID", mock.Anything, gateTestID).Return(gate, nil)

			cmd := &SetRunGateDecision{
				dbClient: &db.Client{RunGates: mockGates},
				in: &SetRunGateDecisionInput{
					GateID: gateTestID, Decision: decision, Caller: mockCaller,
				},
			}
			err := cmd.Execute(context.Background(), &types.ExecuteInput{RunStore: store.NewRunStore(&db.Client{})})
			require.Error(t, err)
			assert.Equal(t, errors.EConflict, errors.ErrorCode(err))
		})
	}
}

// assertGateEvent asserts the command recorded exactly one audit event, the given gate decision with its details,
// and its activity event, whose payload is the only place the comment is kept.
func assertGateEvent(t *testing.T, rec *audittest.Recorder, action audit.Action, activityPayload, details string) {
	t.Helper()
	require.Equal(t, []audit.Action{action}, rec.Actions())
	event := rec.Event(action)
	assert.Equal(t, []audit.Target{
		{Type: trn.TypeRunGate, ID: gateTestID},
		{Type: trn.TypeRun, ID: auditTestRunID},
	}, event.Targets)
	assert.Equal(t, "groupA/ws", event.NamespacePathSnapshot)
	assert.JSONEq(t, details, string(event.Details))

	activityEvents := rec.ActivityEvents()
	require.Len(t, activityEvents, 1)
	assert.Equal(t, models.ActionUpdate, activityEvents[0].Action)
	assert.Equal(t, models.TargetRunGate, activityEvents[0].TargetType)
	assert.Equal(t, gateTestID, activityEvents[0].TargetID)
	assert.Equal(t, "groupA/ws", *activityEvents[0].NamespacePath)
	assert.JSONEq(t, activityPayload, string(activityEvents[0].Payload))
}

func callerFromCtx(ctx context.Context) auth.Caller {
	caller, _ := auth.AuthorizeCaller(ctx)
	return caller
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}
