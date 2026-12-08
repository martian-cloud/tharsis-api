package commands

import (
	"context"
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
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

func TestStartApply_Prepare(t *testing.T) {
	ctx := context.Background()

	t.Run("no managed identities returns early without enforcing rules", func(t *testing.T) {
		// With no managed identities assigned, Prepare returns before fetching the
		// workspace or enforcing any rules. NewMock*(t) fail on unexpected calls, so
		// not stubbing those interfaces verifies they are never touched.
		mockRuns := db.NewMockRuns(t)
		mockRuns.On("GetRunByID", ctx, "run-1").Return(&models.Run{
			Metadata:    models.ResourceMetadata{ID: "run-1"},
			WorkspaceID: "ws-1",
		}, nil)

		mockManagedIdentities := db.NewMockManagedIdentities(t)
		mockManagedIdentities.On("GetManagedIdentitiesForWorkspace", ctx, "ws-1").
			Return([]models.ManagedIdentity{}, nil)

		cmd := &StartApply{
			dbClient:     &db.Client{Runs: mockRuns, ManagedIdentities: mockManagedIdentities},
			ruleEnforcer: rules.NewMockRuleEnforcer(t),
			in:           &StartApplyInput{RunID: "run-1"},
		}

		require.NoError(t, cmd.Prepare(ctx))
	})

	t.Run("enforces rules for each managed identity on the happy path", func(t *testing.T) {
		mockRuns := db.NewMockRuns(t)
		mockRuns.On("GetRunByID", ctx, "run-1").Return(&models.Run{
			Metadata:    models.ResourceMetadata{ID: "run-1"},
			WorkspaceID: "ws-1",
			// ModuleSource/ModuleDigest nil -> ParseModuleRegistrySource is not called.
		}, nil)

		mockManagedIdentities := db.NewMockManagedIdentities(t)
		mockManagedIdentities.On("GetManagedIdentitiesForWorkspace", ctx, "ws-1").Return([]models.ManagedIdentity{
			{Metadata: models.ResourceMetadata{ID: "mi-1"}},
			{Metadata: models.ResourceMetadata{ID: "mi-2"}},
		}, nil)

		mockWorkspaces := db.NewMockWorkspaces(t)
		mockWorkspaces.On("GetWorkspaceByID", ctx, "ws-1").
			Return(&models.Workspace{Metadata: models.ResourceMetadata{ID: "ws-1"}}, nil)

		mockRuleEnforcer := rules.NewMockRuleEnforcer(t)
		// Every assigned managed identity must be checked, with an apply-stage RunDetails.
		mockRuleEnforcer.On("EnforceRules", ctx, mock.MatchedBy(func(mis []models.ManagedIdentity) bool {
			return len(mis) == 2 && mis[0].Metadata.ID == "mi-1" && mis[1].Metadata.ID == "mi-2"
		}), mock.MatchedBy(func(d *rules.RunDetails) bool {
			return d.RunStage == models.JobApplyType
		})).Return([]string{"mi-1", "mi-2"}, nil)

		cmd := &StartApply{
			dbClient:     &db.Client{Runs: mockRuns, ManagedIdentities: mockManagedIdentities, Workspaces: mockWorkspaces},
			ruleEnforcer: mockRuleEnforcer,
			in:           &StartApplyInput{RunID: "run-1"},
		}

		require.NoError(t, cmd.Prepare(ctx))
		// The identities that passed are kept for Execute to record on the apply node.
		assert.Equal(t, []string{"mi-1", "mi-2"}, cmd.managedIdentityIDs)
	})

	t.Run("rule enforcement denial is returned", func(t *testing.T) {
		mockRuns := db.NewMockRuns(t)
		mockRuns.On("GetRunByID", ctx, "run-1").Return(&models.Run{
			Metadata:    models.ResourceMetadata{ID: "run-1"},
			WorkspaceID: "ws-1",
		}, nil)

		mockManagedIdentities := db.NewMockManagedIdentities(t)
		mockManagedIdentities.On("GetManagedIdentitiesForWorkspace", ctx, "ws-1").Return([]models.ManagedIdentity{
			{Metadata: models.ResourceMetadata{ID: "mi-1"}},
		}, nil)

		mockWorkspaces := db.NewMockWorkspaces(t)
		mockWorkspaces.On("GetWorkspaceByID", ctx, "ws-1").
			Return(&models.Workspace{Metadata: models.ResourceMetadata{ID: "ws-1"}}, nil)

		mockRuleEnforcer := rules.NewMockRuleEnforcer(t)
		mockRuleEnforcer.On("EnforceRules", ctx, mock.Anything, mock.Anything).
			Return(nil, errors.New("rule denied", errors.WithErrorCode(errors.EForbidden)))

		cmd := &StartApply{
			dbClient:     &db.Client{Runs: mockRuns, ManagedIdentities: mockManagedIdentities, Workspaces: mockWorkspaces},
			ruleEnforcer: mockRuleEnforcer,
			in:           &StartApplyInput{RunID: "run-1"},
		}

		err := cmd.Prepare(ctx)
		require.Error(t, err)
		assert.Equal(t, errors.EForbidden, errors.ErrorCode(err))
	})

	t.Run("missing run yields not found", func(t *testing.T) {
		mockRuns := db.NewMockRuns(t)
		mockRuns.On("GetRunByID", ctx, "run-1").Return(nil, nil)

		cmd := &StartApply{
			dbClient: &db.Client{Runs: mockRuns},
			in:       &StartApplyInput{RunID: "run-1"},
		}

		err := cmd.Prepare(ctx)
		require.Error(t, err)
		assert.Equal(t, errors.ENotFound, errors.ErrorCode(err))
	})
}

func TestStartApply_Execute(t *testing.T) {
	// The audit write resolves the actor from the context's caller.
	ctx := auth.WithCaller(context.Background(), auth.NewServiceAccountCaller(auditTestServiceAccountID, "sa/path", nil, nil, nil))

	tests := []struct {
		name      string
		run       *models.Run
		wantCode  errors.CodeType
		wantApply models.ApplyStatus // expected apply status on success
	}{
		{
			name: "no apply node yields conflict",
			run: &models.Run{
				Metadata: models.ResourceMetadata{ID: auditTestRunID},
				Status:   models.RunPlanned,
				Apply:    nil,
			},
			wantCode: errors.EConflict,
		},
		{
			name: "apply not in created state yields conflict",
			run: &models.Run{
				Metadata: models.ResourceMetadata{ID: auditTestRunID},
				Status:   models.RunPlanned,
				Apply:    &models.Apply{ID: "apply-1", Status: models.ApplyPending},
			},
			wantCode: errors.EConflict,
		},
		{
			name: "run not in planned state yields conflict",
			run: &models.Run{
				Metadata: models.ResourceMetadata{ID: auditTestRunID},
				Status:   models.RunPlanning,
				Apply:    &models.Apply{ID: "apply-1", Status: models.ApplyCreated},
			},
			wantCode: errors.EConflict,
		},
		{
			name: "planned run with created apply transitions apply to pending",
			run: &models.Run{
				Metadata: models.ResourceMetadata{ID: auditTestRunID, TRN: trn.TypeRun.Build("groupA", "ws", auditTestRunID)},
				Status:   models.RunPlanned,
				Plan: models.Plan{ID: "plan-1", Status: models.PlanFinished, HasChanges: true,
					Summary: models.PlanSummary{ResourceAdditions: 2, ResourceDestructions: 1}},
				Apply: &models.Apply{ID: "apply-1", Status: models.ApplyCreated},
			},
			wantApply: models.ApplyPending,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runStore := store.NewRunStore(&db.Client{})
			runStore.AddRun(tt.run)

			dbClient := &db.Client{}
			rec := audittest.Stub(t, dbClient)

			cmd := &StartApply{
				dbClient: dbClient,
				in: &StartApplyInput{
					RunID:       auditTestRunID,
					TriggeredBy: models.Actor{Subject: "user@example.com"},
					Comment:     "go",
				},
				managedIdentityIDs: []string{"mi-1"},
			}

			err := cmd.Execute(ctx, &types.ExecuteInput{RunStore: runStore})

			if tt.wantCode != "" {
				require.Error(t, err)
				assert.Equal(t, tt.wantCode, errors.ErrorCode(err))
				assert.Nil(t, cmd.Updated)
				assert.Empty(t, rec.Actions())
				return
			}

			require.NoError(t, err)
			require.NotNil(t, cmd.Updated)
			assert.Equal(t, tt.wantApply, cmd.Updated.Apply.Status)
			assert.Equal(t, &models.Actor{Subject: "user@example.com"}, cmd.Updated.Apply.TriggeredBy)
			assert.Equal(t, "go", cmd.Updated.Apply.Comment)
			assert.Equal(t, []string{"mi-1"}, cmd.Updated.Apply.ManagedIdentityIDs)

			require.Equal(t, []audit.Action{audit.ActionRunApply}, rec.Actions())
			event := rec.Event(audit.ActionRunApply)
			assert.Equal(t, []audit.Target{{Type: trn.TypeRun, ID: auditTestRunID}}, event.Targets)
			assert.Equal(t, "groupA/ws", event.NamespacePathSnapshot)
			// The event records what the approval allowed: the identities and the plan it applies.
			assert.JSONEq(t, `{"managed_identity_ids":["mi-1"],"resource_additions":2,"resource_changes":0,`+
				`"resource_destructions":1,"resource_imports":0}`, string(event.Details))
		})
	}
}
