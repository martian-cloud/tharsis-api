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
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/run/rules"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
)

func TestSetRunAutoApply_Prepare(t *testing.T) {
	ctx := context.Background()

	t.Run("resolves the workspace namespace path", func(t *testing.T) {
		mockRuns := db.NewMockRuns(t)
		mockRuns.On("GetRunByID", ctx, auditTestRunID).
			Return(&models.Run{Metadata: models.ResourceMetadata{ID: auditTestRunID}, WorkspaceID: "ws-1"}, nil)

		mockWorkspaces := db.NewMockWorkspaces(t)
		mockWorkspaces.On("GetWorkspaceByID", ctx, "ws-1").Return(&models.Workspace{FullPath: "groupA/ws"}, nil)

		cmd := &SetRunAutoApply{
			dbClient: &db.Client{Runs: mockRuns, Workspaces: mockWorkspaces},
			in:       &SetRunAutoApplyInput{RunID: auditTestRunID},
		}

		require.NoError(t, cmd.Prepare(ctx))
		assert.Equal(t, "groupA/ws", cmd.namespacePath)
	})

	t.Run("enabling auto-apply enforces apply-stage rules", func(t *testing.T) {
		mockRuns := db.NewMockRuns(t)
		mockRuns.On("GetRunByID", ctx, auditTestRunID).Return(&models.Run{
			Metadata:    models.ResourceMetadata{ID: auditTestRunID},
			WorkspaceID: "ws-1",
			Apply:       &models.Apply{Status: models.ApplyCreated},
		}, nil)

		mockWorkspaces := db.NewMockWorkspaces(t)
		mockWorkspaces.On("GetWorkspaceByID", ctx, "ws-1").Return(&models.Workspace{FullPath: "groupA/ws"}, nil)

		mockManagedIdentities := db.NewMockManagedIdentities(t)
		mockManagedIdentities.On("GetManagedIdentitiesForWorkspace", ctx, "ws-1").
			Return([]models.ManagedIdentity{{Metadata: models.ResourceMetadata{ID: "mi-1"}}}, nil)

		mockRuleEnforcer := rules.NewMockRuleEnforcer(t)
		mockRuleEnforcer.On("EnforceRules", ctx, mock.Anything, mock.MatchedBy(func(d *rules.RunDetails) bool {
			return d.RunStage == models.JobApplyType
		})).Return(nil, errors.New("rule violation", errors.WithErrorCode(errors.EForbidden)))

		cmd := &SetRunAutoApply{
			dbClient:     &db.Client{Runs: mockRuns, Workspaces: mockWorkspaces, ManagedIdentities: mockManagedIdentities},
			ruleEnforcer: mockRuleEnforcer,
			in:           &SetRunAutoApplyInput{RunID: auditTestRunID, AutoApply: true},
		}

		err := cmd.Prepare(ctx)
		require.Error(t, err)
		assert.Equal(t, errors.EForbidden, errors.ErrorCode(err))
	})

	t.Run("enabling auto-apply records the identities that passed the apply-stage rules", func(t *testing.T) {
		mockRuns := db.NewMockRuns(t)
		mockRuns.On("GetRunByID", ctx, auditTestRunID).Return(&models.Run{
			Metadata:    models.ResourceMetadata{ID: auditTestRunID},
			WorkspaceID: "ws-1",
			Apply:       &models.Apply{Status: models.ApplyCreated},
		}, nil)

		mockWorkspaces := db.NewMockWorkspaces(t)
		mockWorkspaces.On("GetWorkspaceByID", ctx, "ws-1").Return(&models.Workspace{FullPath: "groupA/ws"}, nil)

		mockManagedIdentities := db.NewMockManagedIdentities(t)
		mockManagedIdentities.On("GetManagedIdentitiesForWorkspace", ctx, "ws-1").Return([]models.ManagedIdentity{
			{Metadata: models.ResourceMetadata{ID: "mi-1"}},
			{Metadata: models.ResourceMetadata{ID: "mi-2"}},
		}, nil)

		mockRuleEnforcer := rules.NewMockRuleEnforcer(t)
		mockRuleEnforcer.On("EnforceRules", ctx, mock.Anything, mock.Anything).Return([]string{"mi-1", "mi-2"}, nil)

		cmd := &SetRunAutoApply{
			dbClient:     &db.Client{Runs: mockRuns, Workspaces: mockWorkspaces, ManagedIdentities: mockManagedIdentities},
			ruleEnforcer: mockRuleEnforcer,
			in:           &SetRunAutoApplyInput{RunID: auditTestRunID, AutoApply: true},
		}

		require.NoError(t, cmd.Prepare(ctx))
		assert.Equal(t, []string{"mi-1", "mi-2"}, cmd.managedIdentityIDs)
	})

	t.Run("enforcement is skipped when auto-apply is already enabled or being disabled", func(t *testing.T) {
		for _, tc := range []struct {
			name      string
			current   bool
			requested bool
		}{
			{name: "already enabled", current: true, requested: true},
			{name: "disabling", current: true, requested: false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				mockRuns := db.NewMockRuns(t)
				mockRuns.On("GetRunByID", ctx, auditTestRunID).Return(&models.Run{
					Metadata:    models.ResourceMetadata{ID: auditTestRunID},
					WorkspaceID: "ws-1",
					AutoApply:   tc.current,
					Apply:       &models.Apply{Status: models.ApplyCreated},
				}, nil)

				mockWorkspaces := db.NewMockWorkspaces(t)
				mockWorkspaces.On("GetWorkspaceByID", ctx, "ws-1").Return(&models.Workspace{FullPath: "groupA/ws"}, nil)

				// ManagedIdentities and the rule enforcer are not stubbed, so any enforcement fails the test.
				cmd := &SetRunAutoApply{
					dbClient:     &db.Client{Runs: mockRuns, Workspaces: mockWorkspaces},
					ruleEnforcer: rules.NewMockRuleEnforcer(t),
					in:           &SetRunAutoApplyInput{RunID: auditTestRunID, AutoApply: tc.requested},
				}

				require.NoError(t, cmd.Prepare(ctx))
			})
		}
	})

	t.Run("missing run yields not found", func(t *testing.T) {
		mockRuns := db.NewMockRuns(t)
		mockRuns.On("GetRunByID", ctx, auditTestRunID).Return(nil, nil)

		cmd := &SetRunAutoApply{
			dbClient: &db.Client{Runs: mockRuns},
			in:       &SetRunAutoApplyInput{RunID: auditTestRunID},
		}

		err := cmd.Prepare(ctx)
		require.Error(t, err)
		assert.Equal(t, errors.ENotFound, errors.ErrorCode(err))
	})

	t.Run("missing workspace yields not found", func(t *testing.T) {
		mockRuns := db.NewMockRuns(t)
		mockRuns.On("GetRunByID", ctx, auditTestRunID).
			Return(&models.Run{Metadata: models.ResourceMetadata{ID: auditTestRunID}, WorkspaceID: "ws-1"}, nil)

		mockWorkspaces := db.NewMockWorkspaces(t)
		mockWorkspaces.On("GetWorkspaceByID", ctx, "ws-1").Return(nil, nil)

		cmd := &SetRunAutoApply{
			dbClient: &db.Client{Runs: mockRuns, Workspaces: mockWorkspaces},
			in:       &SetRunAutoApplyInput{RunID: auditTestRunID},
		}

		err := cmd.Prepare(ctx)
		require.Error(t, err)
		assert.Equal(t, errors.ENotFound, errors.ErrorCode(err))
	})
}

func TestSetRunAutoApply_Execute(t *testing.T) {
	ctx := auth.WithCaller(context.Background(), auth.NewServiceAccountCaller(auditTestServiceAccountID, "sa/path", nil, nil, nil))

	t.Run("enables auto-apply on a planning run and records an enable activity event", func(t *testing.T) {
		mockActivityEvents := db.NewMockActivityEvents(t)
		mockActivityEvents.On("CreateActivityEvent", mock.Anything, mock.MatchedBy(func(in *models.ActivityEvent) bool {
			var payload models.ActivityEventUpdateRunPayload
			if err := json.Unmarshal(in.Payload, &payload); err != nil {
				return false
			}
			return in.Action == models.ActionUpdate &&
				in.TargetType == models.TargetRun &&
				payload.Type == string(models.RunUpdateTypeEnableAutoApply)
		})).Return(&models.ActivityEvent{}, nil)

		run := &models.Run{
			Metadata:  models.ResourceMetadata{ID: auditTestRunID},
			Status:    models.RunPlanning,
			AutoApply: false,
			Plan:      models.Plan{ID: "plan-1", Status: models.PlanRunning},
			Apply:     &models.Apply{ID: "apply-1", Status: models.ApplyCreated},
		}
		runStore := store.NewRunStore(&db.Client{})
		runStore.AddRun(run)

		dbClient := &db.Client{ActivityEvents: mockActivityEvents}
		rec := audittest.Stub(t, dbClient)

		cmd := &SetRunAutoApply{
			dbClient:      dbClient,
			in:            &SetRunAutoApplyInput{RunID: auditTestRunID, AutoApply: true, Actor: models.NewUserActor("user-1")},
			namespacePath: "groupA/ws",
			// As set by Prepare after the apply-stage rules passed.
			managedIdentityIDs: []string{"mi-1"},
		}

		require.NoError(t, cmd.Execute(ctx, &types.ExecuteInput{RunStore: runStore}))
		require.NotNil(t, cmd.Updated)
		assert.True(t, cmd.Updated.AutoApply)
		// The apply job may only use the identities the rule check authorized.
		assert.Equal(t, []string{"mi-1"}, cmd.Updated.Apply.ManagedIdentityIDs)
		// The rules were checked against the caller, so the caller authorized the apply.
		assert.Equal(t, new(models.NewUserActor("user-1")), cmd.Updated.Apply.TriggeredBy)

		require.Equal(t, []audit.Action{audit.ActionRunAutoApplySet}, rec.Actions())
		assert.JSONEq(t, `{"enabled":true,"managed_identity_ids":["mi-1"],"previous":{"enabled":false}}`, string(rec.Event(audit.ActionRunAutoApplySet).Details))
	})

	t.Run("enabling auto-apply without a rule check from Prepare is refused", func(t *testing.T) {
		// Prepare read auto-apply as already enabled and skipped the check, but it was disabled
		// before Execute ran.
		run := &models.Run{
			Metadata: models.ResourceMetadata{ID: auditTestRunID},
			Status:   models.RunPlanning,
			Plan:     models.Plan{ID: "plan-1", Status: models.PlanRunning},
			Apply:    &models.Apply{ID: "apply-1", Status: models.ApplyCreated},
		}
		runStore := store.NewRunStore(&db.Client{})
		runStore.AddRun(run)

		cmd := &SetRunAutoApply{
			dbClient: &db.Client{},
			in:       &SetRunAutoApplyInput{RunID: auditTestRunID, AutoApply: true},
		}

		err := cmd.Execute(ctx, &types.ExecuteInput{RunStore: runStore})
		require.Error(t, err)
		assert.Equal(t, errors.EConflict, errors.ErrorCode(err))
	})

	t.Run("disabling auto-apply records a disable activity event and clears the apply's identities and trigger", func(t *testing.T) {
		mockActivityEvents := db.NewMockActivityEvents(t)
		mockActivityEvents.On("CreateActivityEvent", mock.Anything, mock.MatchedBy(func(in *models.ActivityEvent) bool {
			var payload models.ActivityEventUpdateRunPayload
			if err := json.Unmarshal(in.Payload, &payload); err != nil {
				return false
			}
			return payload.Type == string(models.RunUpdateTypeDisableAutoApply)
		})).Return(&models.ActivityEvent{}, nil)

		run := &models.Run{
			Metadata:  models.ResourceMetadata{ID: auditTestRunID},
			Status:    models.RunPlanning,
			AutoApply: true,
			Plan:      models.Plan{ID: "plan-1", Status: models.PlanRunning},
			Apply: &models.Apply{
				ID:                 "apply-1",
				Status:             models.ApplyCreated,
				ManagedIdentityIDs: []string{"mi-1"},
				TriggeredBy:        new(models.NewUserActor("user-1")),
			},
		}
		runStore := store.NewRunStore(&db.Client{})
		runStore.AddRun(run)

		dbClient := &db.Client{ActivityEvents: mockActivityEvents}
		rec := audittest.Stub(t, dbClient)

		cmd := &SetRunAutoApply{
			dbClient:      dbClient,
			in:            &SetRunAutoApplyInput{RunID: auditTestRunID, AutoApply: false, Actor: models.NewUserActor("user-2")},
			namespacePath: "groupA/ws",
		}

		require.NoError(t, cmd.Execute(ctx, &types.ExecuteInput{RunStore: runStore}))
		assert.JSONEq(t, `{"enabled":false,"previous":{"enabled":true}}`, string(rec.Event(audit.ActionRunAutoApplySet).Details))
		require.NotNil(t, cmd.Updated)
		assert.False(t, cmd.Updated.AutoApply)
		assert.Nil(t, cmd.Updated.Apply.ManagedIdentityIDs, "a manual apply is authorized when it is started")
		assert.Nil(t, cmd.Updated.Apply.TriggeredBy, "a manual apply records its trigger when it is started")
	})

	t.Run("no-op when the setting already matches and records no activity event", func(t *testing.T) {
		// NewMockActivityEvents(t) asserts no unexpected calls, so a CreateActivityEvent would fail.
		mockActivityEvents := db.NewMockActivityEvents(t)

		run := &models.Run{
			Metadata:  models.ResourceMetadata{ID: auditTestRunID},
			Status:    models.RunPlanning,
			AutoApply: true,
			Plan:      models.Plan{ID: "plan-1", Status: models.PlanRunning},
			Apply:     &models.Apply{ID: "apply-1", Status: models.ApplyCreated, TriggeredBy: new(models.NewUserActor("user-1"))},
		}
		runStore := store.NewRunStore(&db.Client{})
		runStore.AddRun(run)

		cmd := &SetRunAutoApply{
			dbClient: auditedDBClient(t, &db.Client{ActivityEvents: mockActivityEvents}),
			in:       &SetRunAutoApplyInput{RunID: auditTestRunID, AutoApply: true, Actor: models.NewUserActor("user-2")},
		}

		require.NoError(t, cmd.Execute(ctx, &types.ExecuteInput{RunStore: runStore}))
		require.NotNil(t, cmd.Updated)
		assert.True(t, cmd.Updated.AutoApply)
		// Re-enabling doesn't authorize anything new, so whoever enabled it first stays recorded.
		assert.Equal(t, new(models.NewUserActor("user-1")), cmd.Updated.Apply.TriggeredBy)
	})

	t.Run("rejects a speculative run with no apply node", func(t *testing.T) {
		mockActivityEvents := db.NewMockActivityEvents(t)

		run := &models.Run{
			Metadata: models.ResourceMetadata{ID: auditTestRunID},
			Status:   models.RunPlanning,
			Plan:     models.Plan{ID: "plan-1", Status: models.PlanRunning},
		}
		runStore := store.NewRunStore(&db.Client{})
		runStore.AddRun(run)

		cmd := &SetRunAutoApply{
			dbClient: auditedDBClient(t, &db.Client{ActivityEvents: mockActivityEvents}),
			in:       &SetRunAutoApplyInput{RunID: auditTestRunID, AutoApply: true},
		}

		err := cmd.Execute(ctx, &types.ExecuteInput{RunStore: runStore})
		require.Error(t, err)
		assert.Equal(t, errors.EInvalid, errors.ErrorCode(err))
		assert.Nil(t, cmd.Updated)
	})

	t.Run("rejects when the apply has already started", func(t *testing.T) {
		mockActivityEvents := db.NewMockActivityEvents(t)

		run := &models.Run{
			Metadata: models.ResourceMetadata{ID: auditTestRunID},
			Status:   models.RunApplying,
			Plan:     models.Plan{ID: "plan-1", Status: models.PlanFinished, HasChanges: true},
			Apply:    &models.Apply{ID: "apply-1", Status: models.ApplyRunning},
		}
		runStore := store.NewRunStore(&db.Client{})
		runStore.AddRun(run)

		cmd := &SetRunAutoApply{
			dbClient: auditedDBClient(t, &db.Client{ActivityEvents: mockActivityEvents}),
			in:       &SetRunAutoApplyInput{RunID: auditTestRunID, AutoApply: true},
		}

		err := cmd.Execute(ctx, &types.ExecuteInput{RunStore: runStore})
		require.Error(t, err)
		assert.Equal(t, errors.EConflict, errors.ErrorCode(err))
		assert.Nil(t, cmd.Updated)
	})

	t.Run("rejects once the plan has completed (planned)", func(t *testing.T) {
		mockActivityEvents := db.NewMockActivityEvents(t)

		run := &models.Run{
			Metadata: models.ResourceMetadata{ID: auditTestRunID},
			Status:   models.RunPlanned,
			Plan:     models.Plan{ID: "plan-1", Status: models.PlanFinished, HasChanges: true},
			Apply:    &models.Apply{ID: "apply-1", Status: models.ApplyCreated},
		}
		runStore := store.NewRunStore(&db.Client{})
		runStore.AddRun(run)

		cmd := &SetRunAutoApply{
			dbClient: auditedDBClient(t, &db.Client{ActivityEvents: mockActivityEvents}),
			in:       &SetRunAutoApplyInput{RunID: auditTestRunID, AutoApply: true},
		}

		err := cmd.Execute(ctx, &types.ExecuteInput{RunStore: runStore})
		require.Error(t, err)
		assert.Equal(t, errors.EConflict, errors.ErrorCode(err))
		assert.Nil(t, cmd.Updated)
	})
}
