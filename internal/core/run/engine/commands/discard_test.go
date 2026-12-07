package commands

import (
	"context"
	"encoding/json"
	"testing"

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

func TestDiscardRun_Prepare(t *testing.T) {
	bg := context.Background()

	t.Run("resolves the workspace namespace path", func(t *testing.T) {
		mockRuns := db.NewMockRuns(t)
		mockRuns.On("GetRunByID", bg, auditTestRunID).
			Return(&models.Run{Metadata: models.ResourceMetadata{ID: auditTestRunID}, WorkspaceID: "ws-1"}, nil)

		mockWorkspaces := db.NewMockWorkspaces(t)
		mockWorkspaces.On("GetWorkspaceByID", bg, "ws-1").Return(&models.Workspace{FullPath: "groupA/ws"}, nil)

		cmd := &DiscardRun{
			dbClient: &db.Client{Runs: mockRuns, Workspaces: mockWorkspaces},
			in:       &DiscardRunInput{RunID: auditTestRunID},
		}

		require.NoError(t, cmd.Prepare(bg))
		assert.Equal(t, "groupA/ws", cmd.namespacePath)
	})

	t.Run("SkipActivityEvent still resolves the namespace path for the audit event", func(t *testing.T) {
		mockRuns := db.NewMockRuns(t)
		mockRuns.On("GetRunByID", bg, auditTestRunID).
			Return(&models.Run{Metadata: models.ResourceMetadata{ID: auditTestRunID}, WorkspaceID: "ws-1"}, nil)

		mockWorkspaces := db.NewMockWorkspaces(t)
		mockWorkspaces.On("GetWorkspaceByID", bg, "ws-1").Return(&models.Workspace{FullPath: "groupA/ws"}, nil)

		cmd := &DiscardRun{
			dbClient: &db.Client{Runs: mockRuns, Workspaces: mockWorkspaces},
			in:       &DiscardRunInput{RunID: auditTestRunID, SkipActivityEvent: true},
		}

		require.NoError(t, cmd.Prepare(bg))
		assert.Equal(t, "groupA/ws", cmd.namespacePath)
	})

	t.Run("missing run yields not found", func(t *testing.T) {
		mockRuns := db.NewMockRuns(t)
		mockRuns.On("GetRunByID", bg, auditTestRunID).Return(nil, nil)

		cmd := &DiscardRun{
			dbClient: &db.Client{Runs: mockRuns},
			in:       &DiscardRunInput{RunID: auditTestRunID},
		}

		err := cmd.Prepare(bg)
		require.Error(t, err)
		assert.Equal(t, errors.ENotFound, errors.ErrorCode(err))
	})

	t.Run("missing workspace yields not found", func(t *testing.T) {
		mockRuns := db.NewMockRuns(t)
		mockRuns.On("GetRunByID", bg, auditTestRunID).
			Return(&models.Run{Metadata: models.ResourceMetadata{ID: auditTestRunID}, WorkspaceID: "ws-1"}, nil)

		mockWorkspaces := db.NewMockWorkspaces(t)
		mockWorkspaces.On("GetWorkspaceByID", bg, "ws-1").Return(nil, nil)

		cmd := &DiscardRun{
			dbClient: &db.Client{Runs: mockRuns, Workspaces: mockWorkspaces},
			in:       &DiscardRunInput{RunID: auditTestRunID},
		}

		err := cmd.Prepare(bg)
		require.Error(t, err)
		assert.Equal(t, errors.ENotFound, errors.ErrorCode(err))
	})
}

func TestDiscardRun_Execute(t *testing.T) {
	ctx := auth.WithCaller(context.Background(), auth.NewServiceAccountCaller(auditTestServiceAccountID, "sa/path", nil, nil, nil))

	t.Run("discards a planned run and records an activity event", func(t *testing.T) {
		mockActivityEvents := db.NewMockActivityEvents(t)
		// The discard is recorded as an UPDATE activity event whose payload identifies
		// the run-update sub-action (discard).
		mockActivityEvents.On("CreateActivityEvent", mock.Anything, mock.MatchedBy(func(in *models.ActivityEvent) bool {
			var payload models.ActivityEventUpdateRunPayload
			if err := json.Unmarshal(in.Payload, &payload); err != nil {
				return false
			}
			return in.Action == models.ActionUpdate &&
				in.TargetType == models.TargetRun &&
				payload.Type == string(models.RunUpdateTypeDiscard)
		})).Return(&models.ActivityEvent{}, nil)

		run := &models.Run{
			Metadata: models.ResourceMetadata{ID: auditTestRunID},
			Status:   models.RunPlanned,
			Plan:     models.Plan{ID: "plan-1", Status: models.PlanFinished, HasChanges: true},
			Apply:    &models.Apply{ID: "apply-1", Status: models.ApplyCreated},
		}
		runStore := store.NewRunStore(&db.Client{})
		runStore.AddRun(run)

		dbClient := &db.Client{ActivityEvents: mockActivityEvents}
		rec := audittest.Stub(t, dbClient)

		cmd := &DiscardRun{
			dbClient:      dbClient,
			in:            &DiscardRunInput{RunID: auditTestRunID},
			namespacePath: "groupA/ws",
		}

		require.NoError(t, cmd.Execute(ctx, &types.ExecuteInput{RunStore: runStore}))
		require.NotNil(t, cmd.Updated)
		assert.Equal(t, models.RunDiscarded, cmd.Updated.Status)
		// The never-started apply node is marked skipped.
		assert.Equal(t, models.ApplySkipped, cmd.Updated.Apply.Status)

		require.Equal(t, []audit.Action{audit.ActionRunDiscard}, rec.Actions())
		assert.Equal(t, []audit.Target{{Type: trn.TypeRun, ID: auditTestRunID}}, rec.Event(audit.ActionRunDiscard).Targets)
	})

	t.Run("discards a run awaiting a pre-plan override", func(t *testing.T) {
		mockActivityEvents := db.NewMockActivityEvents(t)
		mockActivityEvents.On("CreateActivityEvent", mock.Anything, mock.Anything).Return(&models.ActivityEvent{}, nil)

		// A run blocked awaiting a pre-plan policy override (the plan has not run) is discardable —
		// declining the override abandons the run, which is what the terraform CLI does.
		run := &models.Run{
			Metadata: models.ResourceMetadata{ID: auditTestRunID},
			Status:   models.RunPrePlanAwaitingDecision,
			Plan:     models.Plan{ID: "plan-1", Status: models.PlanCreated, HasChanges: true},
			Apply:    &models.Apply{ID: "apply-1", Status: models.ApplyCreated},
			TaskStages: []*models.RunTaskStage{
				{ID: "stage-pre", StageName: models.RunTaskStageNamePrePlan, Status: models.RunTaskStageAwaitingOverride, PolicyChecks: []*models.PolicyCheck{
					{ID: "check-1", StageName: models.RunTaskStageNamePrePlan, CheckType: models.PolicyKindOPA, Status: models.PolicyCheckSoftFailed},
				}},
			},
		}
		runStore := store.NewRunStore(&db.Client{})
		runStore.AddRun(run)

		cmd := &DiscardRun{
			dbClient:      auditedDBClient(t, &db.Client{ActivityEvents: mockActivityEvents}),
			in:            &DiscardRunInput{RunID: auditTestRunID},
			namespacePath: "groupA/ws",
		}

		require.NoError(t, cmd.Execute(ctx, &types.ExecuteInput{RunStore: runStore}))
		require.NotNil(t, cmd.Updated)
		assert.Equal(t, models.RunDiscarded, cmd.Updated.Status)
		// The abandoned pre-plan gate is canceled, stage and check alike, so nothing is left reporting a
		// decision the discard just gave up on; the never-run plan and the never-started apply are both
		// skipped.
		assert.Equal(t, models.RunTaskStageCanceled, cmd.Updated.TaskStages[0].Status)
		assert.Equal(t, models.PolicyCheckCanceled, cmd.Updated.TaskStages[0].PolicyChecks[0].Status)
		assert.Equal(t, models.PlanSkipped, cmd.Updated.Plan.Status)
		assert.Equal(t, models.ApplySkipped, cmd.Updated.Apply.Status)
	})

	t.Run("discards a run awaiting a pre-apply override", func(t *testing.T) {
		mockActivityEvents := db.NewMockActivityEvents(t)
		mockActivityEvents.On("CreateActivityEvent", mock.Anything, mock.Anything).Return(&models.ActivityEvent{}, nil)

		// A run blocked awaiting a pre-apply policy override (the plan has finished, the apply has not
		// started) is discardable, the same as one blocked at a pre-plan or post-plan gate.
		run := &models.Run{
			Metadata: models.ResourceMetadata{ID: auditTestRunID},
			Status:   models.RunPreApplyAwaitingDecision,
			Plan:     models.Plan{ID: "plan-1", Status: models.PlanFinished, HasChanges: true},
			Apply:    &models.Apply{ID: "apply-1", Status: models.ApplyCreated},
			TaskStages: []*models.RunTaskStage{
				{ID: "stage-pre-apply", StageName: models.RunTaskStageNamePreApply, Status: models.RunTaskStageAwaitingOverride, PolicyChecks: []*models.PolicyCheck{
					{ID: "check-1", StageName: models.RunTaskStageNamePreApply, CheckType: models.PolicyKindOPA, Status: models.PolicyCheckSoftFailed},
				}},
			},
		}
		runStore := store.NewRunStore(&db.Client{})
		runStore.AddRun(run)

		cmd := &DiscardRun{
			dbClient:      auditedDBClient(t, &db.Client{ActivityEvents: mockActivityEvents}),
			in:            &DiscardRunInput{RunID: auditTestRunID},
			namespacePath: "groupA/ws",
		}

		require.NoError(t, cmd.Execute(ctx, &types.ExecuteInput{RunStore: runStore}))
		require.NotNil(t, cmd.Updated)
		assert.Equal(t, models.RunDiscarded, cmd.Updated.Status)
		// The abandoned pre-apply gate is canceled, stage and check alike; the finished plan is left
		// alone and the never-started apply is skipped.
		assert.Equal(t, models.RunTaskStageCanceled, cmd.Updated.TaskStages[0].Status)
		assert.Equal(t, models.PolicyCheckCanceled, cmd.Updated.TaskStages[0].PolicyChecks[0].Status)
		assert.Equal(t, models.PlanFinished, cmd.Updated.Plan.Status)
		assert.Equal(t, models.ApplySkipped, cmd.Updated.Apply.Status)
	})

	t.Run("discarding a non-planned run is a conflict and records no activity event", func(t *testing.T) {
		// NewMockActivityEvents(t) asserts no unexpected calls, so a CreateActivityEvent
		// here would fail the test.
		mockActivityEvents := db.NewMockActivityEvents(t)

		run := &models.Run{
			Metadata: models.ResourceMetadata{ID: auditTestRunID},
			Status:   models.RunApplying,
			Plan:     models.Plan{ID: "plan-1", Status: models.PlanFinished, HasChanges: true},
			Apply:    &models.Apply{ID: "apply-1", Status: models.ApplyRunning},
		}
		runStore := store.NewRunStore(&db.Client{})
		runStore.AddRun(run)

		cmd := &DiscardRun{
			dbClient:      auditedDBClient(t, &db.Client{ActivityEvents: mockActivityEvents}),
			in:            &DiscardRunInput{RunID: auditTestRunID},
			namespacePath: "groupA/ws",
		}

		err := cmd.Execute(ctx, &types.ExecuteInput{RunStore: runStore})
		require.Error(t, err)
		assert.Equal(t, errors.EConflict, errors.ErrorCode(err))
		assert.Nil(t, cmd.Updated)
	})

	t.Run("SkipActivityEvent discards without recording an activity event", func(t *testing.T) {
		mockActivityEvents := db.NewMockActivityEvents(t)

		run := &models.Run{
			Metadata: models.ResourceMetadata{ID: auditTestRunID},
			Status:   models.RunPlanned,
			Plan:     models.Plan{ID: "plan-1", Status: models.PlanFinished, HasChanges: true},
			Apply:    &models.Apply{ID: "apply-1", Status: models.ApplyCreated},
		}
		runStore := store.NewRunStore(&db.Client{})
		runStore.AddRun(run)

		dbClient := &db.Client{ActivityEvents: mockActivityEvents}
		rec := audittest.Stub(t, dbClient)

		cmd := &DiscardRun{
			dbClient:      dbClient,
			in:            &DiscardRunInput{RunID: auditTestRunID, SkipActivityEvent: true},
			namespacePath: "groupA/ws",
		}

		require.NoError(t, cmd.Execute(ctx, &types.ExecuteInput{RunStore: runStore}))
		require.NotNil(t, cmd.Updated)
		assert.Equal(t, models.RunDiscarded, cmd.Updated.Status)
		mockActivityEvents.AssertNotCalled(t, "CreateActivityEvent", mock.Anything, mock.Anything)
		// Only the activity event is suppressed.
		assert.Equal(t, []audit.Action{audit.ActionRunDiscard}, rec.Actions())
	})

	t.Run("a system caller's discard is recorded as the system's", func(t *testing.T) {
		run := &models.Run{
			Metadata: models.ResourceMetadata{ID: auditTestRunID},
			Status:   models.RunPlanned,
			Plan:     models.Plan{ID: "plan-1", Status: models.PlanFinished, HasChanges: true},
			Apply:    &models.Apply{ID: "apply-1", Status: models.ApplyCreated},
		}
		runStore := store.NewRunStore(&db.Client{})
		runStore.AddRun(run)

		dbClient := &db.Client{}
		rec := audittest.Stub(t, dbClient)

		cmd := &DiscardRun{
			dbClient:      dbClient,
			in:            &DiscardRunInput{RunID: auditTestRunID, SkipActivityEvent: true},
			namespacePath: "groupA/ws",
		}

		require.NoError(t, cmd.Execute(auth.WithCaller(context.Background(), &auth.SystemCaller{}), &types.ExecuteInput{RunStore: runStore}))
		event := rec.Event(audit.ActionRunDiscard)
		require.NotNil(t, event)
		assert.Equal(t, audit.ActorTypeSystem, event.Actor.Type)
		assert.Empty(t, rec.ActivityEvents())
	})
}
