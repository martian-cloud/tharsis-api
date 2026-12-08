package audit_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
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
	managedIdentityTestIdentityID  = "0193a1b2-0000-7000-8000-000000000101"
	managedIdentityTestAliasID     = "0193a1b2-0000-7000-8000-000000000102"
	managedIdentityTestRuleID      = "0193a1b2-0000-7000-8000-000000000103"
	managedIdentityTestWorkspaceID = "0193a1b2-0000-7000-8000-000000000104"
	managedIdentityTestJobID       = "0193a1b2-0000-7000-8000-000000000105"
	managedIdentityTestGroupID     = "0193a1b2-0000-7000-8000-000000000106"
	managedIdentityTestRunID       = "0193a1b2-0000-7000-8000-000000000107"
)

var (
	managedIdentityTestIdentity = &models.ManagedIdentity{
		Metadata: models.ResourceMetadata{
			ID:  managedIdentityTestIdentityID,
			TRN: trn.TypeManagedIdentity.Build("acme/prod/deployer"),
		},
		Type:    models.ManagedIdentityAWSFederated,
		Name:    "deployer",
		GroupID: managedIdentityTestGroupID,
		// The data the AWS delegate stores, base64-encoded JSON. The derived subject isn't recorded.
		Data: []byte(base64.StdEncoding.EncodeToString(
			[]byte(`{"subject":"trn:managed_identity:acme/prod/deployer","role":"arn:aws:iam::123456789012:role/deployer"}`))),
	}

	managedIdentityTestAlias = &models.ManagedIdentity{
		Metadata: models.ResourceMetadata{
			ID:  managedIdentityTestAliasID,
			TRN: trn.TypeManagedIdentity.Build("acme/dev/deployer-alias"),
		},
		Type:          models.ManagedIdentityAWSFederated,
		Name:          "deployer-alias",
		GroupID:       "0193a1b2-0000-7000-8000-000000000107",
		AliasSourceID: ptr.String(managedIdentityTestIdentityID),
	}

	managedIdentityTestRule = &models.ManagedIdentityAccessRule{
		Metadata:                 models.ResourceMetadata{ID: managedIdentityTestRuleID},
		Type:                     models.ManagedIdentityAccessRuleEligiblePrincipals,
		RunStage:                 models.JobApplyType,
		ManagedIdentityID:        managedIdentityTestIdentityID,
		AllowedUserIDs:           []string{"user-1"},
		AllowedServiceAccountIDs: []string{"sa-1", "sa-2"},
		AllowedTeamIDs:           []string{"team-1"},
		VerifyStateLineage:       true,
	}

	managedIdentityTestWorkspace = &models.Workspace{
		Metadata: models.ResourceMetadata{ID: managedIdentityTestWorkspaceID},
		Name:     "network",
		FullPath: "acme/prod/network",
	}

	managedIdentityTestIdentityTarget = audit.Target{
		Type:      trn.TypeManagedIdentity,
		ID:        managedIdentityTestIdentityID,
		Name:      "deployer",
		GroupPath: "acme/prod",
	}

	managedIdentityTestRuleTarget = audit.Target{
		Type:      trn.TypeManagedIdentityAccessRule,
		ID:        managedIdentityTestRuleID,
		GroupPath: "acme/prod",
	}
)

// managedIdentityTestIDs returns n distinct principal IDs.
func managedIdentityTestIDs(n int) []string {
	ids := make([]string, n)
	for i := range ids {
		ids[i] = fmt.Sprintf("principal-%d", i)
	}
	return ids
}

func TestManagedIdentityEvents(t *testing.T) {
	userCaller := auth.NewUserCaller(&models.User{
		Metadata: models.ResourceMetadata{ID: "0193a1b2-0000-7000-8000-0000000001aa"},
		Username: "jdoe",
		Email:    "jdoe@example.com",
	}, nil, nil, nil, nil)

	planJob := &models.Job{Metadata: models.ResourceMetadata{ID: managedIdentityTestJobID}, Type: models.JobPlanType, RunID: managedIdentityTestRunID}
	jobCaller := &auth.JobCaller{Job: planJob, JobTRN: trn.TypeJob.Build("acme/prod/network", "job-gid")}

	truncatedRule := &models.ManagedIdentityAccessRule{
		Metadata:          models.ResourceMetadata{ID: managedIdentityTestRuleID},
		Type:              models.ManagedIdentityAccessRuleEligiblePrincipals,
		RunStage:          models.JobPlanType,
		ManagedIdentityID: managedIdentityTestIdentityID,
		AllowedUserIDs:    managedIdentityTestIDs(audit.MaxAccessRulePrincipals + 2),
		AllowedTeamIDs:    []string{"team-1"},
	}
	truncatedDetails, err := json.Marshal(map[string]any{
		"type":                 "eligible_principals",
		"run_stage":            "plan",
		"allowed_user_ids":     managedIdentityTestIDs(audit.MaxAccessRulePrincipals),
		"allowed_team_ids":     []string{"team-1"},
		"principals_truncated": true,
	})
	require.NoError(t, err)

	ruleDetails := `{"type":"eligible_principals","run_stage":"apply","allowed_user_ids":["user-1"],` +
		`"allowed_service_account_ids":["sa-1","sa-2"],"allowed_team_ids":["team-1"],"verify_state_lineage":true}`

	tharsisIdentity := *managedIdentityTestIdentity
	tharsisIdentity.Type = models.ManagedIdentityTharsisFederated
	tharsisIdentity.Data = []byte(base64.StdEncoding.EncodeToString(
		[]byte(`{"subject":"s","serviceAccountPath":"acme/deployer","useServiceAccountForTerraformCLI":true}`)))
	undecodableIdentity := *managedIdentityTestIdentity
	undecodableIdentity.Type = models.ManagedIdentityAzureFederated
	undecodableIdentity.Data = []byte("not base64!")
	// managedIdentityTestPrevious had another description and data before the update.
	managedIdentityTestPrevious := *managedIdentityTestIdentity
	managedIdentityTestPrevious.Description = "old"
	managedIdentityTestPrevious.Data = []byte("old")

	type testCase struct {
		name            string
		caller          auth.Caller
		input           *audit.CreateAuditEventInput
		expectAction    audit.Action
		expectNamespace string
		expectTargets   []audit.Target
		expectDetails   string
		// expectActivity is the feed item written; nil means none.
		expectActivity *models.ActivityEvent
	}

	testCases := []testCase{
		{
			name:            "create",
			caller:          userCaller,
			input:           audit.ManagedIdentityCreate(managedIdentityTestIdentity),
			expectAction:    audit.ActionManagedIdentityCreate,
			expectNamespace: "acme/prod",
			expectTargets:   []audit.Target{managedIdentityTestIdentityTarget},
			expectDetails:   `{"type":"aws_federated","role":"arn:aws:iam::123456789012:role/deployer"}`,
			expectActivity: &models.ActivityEvent{
				Action:     models.ActionCreate,
				TargetType: models.TargetManagedIdentity,
				TargetID:   managedIdentityTestIdentityID,
			},
		},
		{
			name:            "create by the system writes no activity event",
			caller:          &auth.SystemCaller{},
			input:           audit.ManagedIdentityCreate(managedIdentityTestIdentity),
			expectAction:    audit.ActionManagedIdentityCreate,
			expectNamespace: "acme/prod",
			expectTargets:   []audit.Target{managedIdentityTestIdentityTarget},
			expectDetails:   `{"type":"aws_federated","role":"arn:aws:iam::123456789012:role/deployer"}`,
		},
		{
			name:            "update",
			caller:          userCaller,
			input:           audit.ManagedIdentityUpdate(&managedIdentityTestPrevious, managedIdentityTestIdentity),
			expectAction:    audit.ActionManagedIdentityUpdate,
			expectNamespace: "acme/prod",
			expectTargets:   []audit.Target{managedIdentityTestIdentityTarget},
			expectDetails:   `{"changed_fields":["description","data"],"type":"aws_federated","role":"arn:aws:iam::123456789012:role/deployer"}`,
			expectActivity: &models.ActivityEvent{
				Action:     models.ActionUpdate,
				TargetType: models.TargetManagedIdentity,
				TargetID:   managedIdentityTestIdentityID,
			},
		},
		{
			name:            "create a tharsis federated identity",
			caller:          &auth.SystemCaller{},
			input:           audit.ManagedIdentityCreate(&tharsisIdentity),
			expectAction:    audit.ActionManagedIdentityCreate,
			expectNamespace: "acme/prod",
			expectTargets:   []audit.Target{managedIdentityTestIdentityTarget},
			expectDetails: `{"type":"tharsis_federated","service_account_path":"acme/deployer",` +
				`"use_service_account_for_terraform_cli":true}`,
		},
		{
			// Data that doesn't decode records no trust fields rather than failing the create.
			name:            "create with undecodable data",
			caller:          &auth.SystemCaller{},
			input:           audit.ManagedIdentityCreate(&undecodableIdentity),
			expectAction:    audit.ActionManagedIdentityCreate,
			expectNamespace: "acme/prod",
			expectTargets:   []audit.Target{managedIdentityTestIdentityTarget},
			expectDetails:   `{"type":"azure_federated"}`,
		},
		{
			name:            "update with no changed fields",
			caller:          userCaller,
			input:           audit.ManagedIdentityUpdate(managedIdentityTestIdentity, managedIdentityTestIdentity),
			expectAction:    audit.ActionManagedIdentityUpdate,
			expectNamespace: "acme/prod",
			expectTargets:   []audit.Target{managedIdentityTestIdentityTarget},
			expectDetails:   `{"changed_fields":[]}`,
			expectActivity: &models.ActivityEvent{
				Action:     models.ActionUpdate,
				TargetType: models.TargetManagedIdentity,
				TargetID:   managedIdentityTestIdentityID,
			},
		},
		{
			name:            "delete with force",
			caller:          userCaller,
			input:           audit.ManagedIdentityDelete(managedIdentityTestIdentity, true),
			expectAction:    audit.ActionManagedIdentityDelete,
			expectNamespace: "acme/prod",
			expectTargets:   []audit.Target{managedIdentityTestIdentityTarget},
			expectDetails:   `{"force":true}`,
			expectActivity: &models.ActivityEvent{
				Action:     models.ActionDeleteChildResource,
				TargetType: models.TargetGroup,
				TargetID:   managedIdentityTestGroupID,
				Payload:    []byte(`{"name":"deployer","id":"` + managedIdentityTestIdentityID + `","type":"MANAGED_IDENTITY"}`),
			},
		},
		{
			name:            "alias create",
			caller:          userCaller,
			input:           audit.ManagedIdentityAliasCreate(managedIdentityTestAlias, managedIdentityTestIdentity),
			expectAction:    audit.ActionManagedIdentityAliasCreate,
			expectNamespace: "acme/dev",
			expectTargets: []audit.Target{
				{Type: trn.TypeManagedIdentity, ID: managedIdentityTestAliasID, Name: "deployer-alias", GroupPath: "acme/dev"},
				managedIdentityTestIdentityTarget,
			},
			expectDetails: `{}`,
			expectActivity: &models.ActivityEvent{
				Action:     models.ActionCreate,
				TargetType: models.TargetManagedIdentity,
				TargetID:   managedIdentityTestAliasID,
			},
		},
		{
			name:            "alias delete",
			caller:          userCaller,
			input:           audit.ManagedIdentityAliasDelete(managedIdentityTestAlias, false),
			expectAction:    audit.ActionManagedIdentityAliasDelete,
			expectNamespace: "acme/dev",
			expectTargets: []audit.Target{
				{Type: trn.TypeManagedIdentity, ID: managedIdentityTestAliasID, Name: "deployer-alias", GroupPath: "acme/dev"},
			},
			expectDetails: `{}`,
			expectActivity: &models.ActivityEvent{
				Action:     models.ActionDeleteChildResource,
				TargetType: models.TargetGroup,
				TargetID:   managedIdentityTestAlias.GroupID,
				Payload:    []byte(`{"name":"deployer-alias","id":"` + managedIdentityTestAliasID + `","type":"MANAGED_IDENTITY"}`),
			},
		},
		{
			name:   "move",
			caller: userCaller,
			input: audit.ManagedIdentityMove(managedIdentityTestIdentity,
				&models.Group{Metadata: models.ResourceMetadata{ID: "0193a1b2-0000-7000-8000-000000000108"}, FullPath: "acme/shared"},
				managedIdentityTestGroupID, "acme/prod"),
			expectAction:    audit.ActionManagedIdentityMove,
			expectNamespace: "acme/shared",
			expectTargets: []audit.Target{
				{Type: trn.TypeManagedIdentity, ID: managedIdentityTestIdentityID, Name: "deployer", GroupPath: "acme/shared"},
			},
			expectDetails: `{"parent_path":"acme/shared","parent_id":"0193a1b2-0000-7000-8000-000000000108",` +
				`"previous":{"parent_path":"acme/prod","parent_id":"` + managedIdentityTestGroupID + `"}}`,
			expectActivity: &models.ActivityEvent{
				Action:     models.ActionMigrate,
				TargetType: models.TargetManagedIdentity,
				TargetID:   managedIdentityTestIdentityID,
				Payload:    []byte(`{"previousGroupPath":"acme/prod"}`),
			},
		},
		{
			// The tenant it leaves records where it went, and its feed item is written only by the move itself.
			name:   "move to another tenant, in the tenant it leaves",
			caller: userCaller,
			input: audit.ManagedIdentityMoveSource(managedIdentityTestIdentity,
				&models.Group{Metadata: models.ResourceMetadata{ID: "0193a1b2-0000-7000-8000-000000000109"}, FullPath: "globex/shared"}),
			expectAction:    audit.ActionManagedIdentityMove,
			expectNamespace: "acme/prod",
			expectTargets:   []audit.Target{managedIdentityTestIdentityTarget},
			expectDetails: `{"parent_path":"globex/shared","parent_id":"0193a1b2-0000-7000-8000-000000000109",` +
				`"previous":{"parent_path":"acme/prod","parent_id":"` + managedIdentityTestGroupID + `"}}`,
		},
		{
			name:            "assign",
			caller:          userCaller,
			input:           audit.ManagedIdentityAssign(managedIdentityTestIdentity, managedIdentityTestWorkspace),
			expectAction:    audit.ActionManagedIdentityAssign,
			expectNamespace: "acme/prod/network",
			expectTargets: []audit.Target{
				managedIdentityTestIdentityTarget,
				{Type: trn.TypeWorkspace, ID: managedIdentityTestWorkspaceID, Name: "network", GroupPath: "acme/prod"},
			},
			expectDetails: `{}`,
			expectActivity: &models.ActivityEvent{
				Action:     models.ActionAdd,
				TargetType: models.TargetManagedIdentity,
				TargetID:   managedIdentityTestIdentityID,
			},
		},
		{
			name:            "unassign",
			caller:          userCaller,
			input:           audit.ManagedIdentityUnassign(managedIdentityTestIdentity, managedIdentityTestWorkspace),
			expectAction:    audit.ActionManagedIdentityUnassign,
			expectNamespace: "acme/prod/network",
			expectTargets: []audit.Target{
				managedIdentityTestIdentityTarget,
				{Type: trn.TypeWorkspace, ID: managedIdentityTestWorkspaceID, Name: "network", GroupPath: "acme/prod"},
			},
			expectDetails: `{}`,
			expectActivity: &models.ActivityEvent{
				Action:     models.ActionRemove,
				TargetType: models.TargetManagedIdentity,
				TargetID:   managedIdentityTestIdentityID,
			},
		},
		{
			name:            "credentials issue by a job",
			caller:          jobCaller,
			input:           audit.ManagedIdentityCredentialsIssue(managedIdentityTestIdentity, planJob, "acme/prod/network"),
			expectAction:    audit.ActionManagedIdentityCredentialsIssue,
			expectNamespace: "acme/prod/network",
			expectTargets: []audit.Target{
				managedIdentityTestIdentityTarget,
				{Type: trn.TypeJob, ID: managedIdentityTestJobID},
				{Type: trn.TypeRun, ID: managedIdentityTestRunID},
			},
			expectDetails: `{"job_type":"plan"}`,
		},
		{
			name:            "access rule create",
			caller:          userCaller,
			input:           audit.ManagedIdentityAccessRuleCreate(managedIdentityTestRule, managedIdentityTestIdentity, false),
			expectAction:    audit.ActionManagedIdentityAccessRuleCreate,
			expectNamespace: "acme/prod",
			expectTargets:   []audit.Target{managedIdentityTestRuleTarget, managedIdentityTestIdentityTarget},
			expectDetails:   ruleDetails,
			expectActivity: &models.ActivityEvent{
				Action:     models.ActionCreate,
				TargetType: models.TargetManagedIdentityAccessRule,
				TargetID:   managedIdentityTestRuleID,
			},
		},
		{
			name:            "access rule create with its identity writes no activity event",
			caller:          userCaller,
			input:           audit.ManagedIdentityAccessRuleCreate(managedIdentityTestRule, managedIdentityTestIdentity, true),
			expectAction:    audit.ActionManagedIdentityAccessRuleCreate,
			expectNamespace: "acme/prod",
			expectTargets:   []audit.Target{managedIdentityTestRuleTarget, managedIdentityTestIdentityTarget},
			expectDetails:   ruleDetails,
		},
		{
			name:            "access rule create truncates long allowed lists",
			caller:          userCaller,
			input:           audit.ManagedIdentityAccessRuleCreate(truncatedRule, managedIdentityTestIdentity, true),
			expectAction:    audit.ActionManagedIdentityAccessRuleCreate,
			expectNamespace: "acme/prod",
			expectTargets:   []audit.Target{managedIdentityTestRuleTarget, managedIdentityTestIdentityTarget},
			expectDetails:   string(truncatedDetails),
		},
		{
			name:            "access rule update",
			caller:          userCaller,
			input:           audit.ManagedIdentityAccessRuleUpdate(managedIdentityTestRule, managedIdentityTestIdentity),
			expectAction:    audit.ActionManagedIdentityAccessRuleUpdate,
			expectNamespace: "acme/prod",
			expectTargets:   []audit.Target{managedIdentityTestRuleTarget},
			expectDetails:   ruleDetails,
			expectActivity: &models.ActivityEvent{
				Action:     models.ActionUpdate,
				TargetType: models.TargetManagedIdentityAccessRule,
				TargetID:   managedIdentityTestRuleID,
			},
		},
		{
			name:            "access rule delete",
			caller:          userCaller,
			input:           audit.ManagedIdentityAccessRuleDelete(managedIdentityTestRule, managedIdentityTestIdentity),
			expectAction:    audit.ActionManagedIdentityAccessRuleDelete,
			expectNamespace: "acme/prod",
			expectTargets:   []audit.Target{managedIdentityTestRuleTarget},
			expectDetails:   `{}`,
			expectActivity: &models.ActivityEvent{
				Action:     models.ActionDeleteChildResource,
				TargetType: models.TargetManagedIdentity,
				TargetID:   managedIdentityTestIdentityID,
				Payload:    []byte(`{"name":"apply","id":"` + managedIdentityTestRuleID + `","type":"MANAGED_IDENTITY_ACCESS_RULE"}`),
			},
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			dbClient := db.Client{}
			rec := audittest.Stub(t, &dbClient)

			ctx := auth.WithCaller(context.Background(), test.caller)
			require.NoError(t, audit.CreateAuditEvent(ctx, &dbClient, test.input))

			require.Equal(t, []audit.Action{test.expectAction}, rec.Actions())
			event := rec.Event(test.expectAction)
			assert.Equal(t, test.expectNamespace, event.NamespacePathSnapshot)
			assert.Equal(t, audittest.GroupID(test.expectNamespace), event.GroupID)
			assert.Equal(t, test.expectTargets, event.Targets)
			assert.JSONEq(t, test.expectDetails, string(event.Details))

			activity := rec.ActivityEvents()
			if test.expectActivity == nil {
				assert.Empty(t, activity)
				return
			}

			require.Len(t, activity, 1)
			assert.Equal(t, test.expectActivity.Action, activity[0].Action)
			assert.Equal(t, test.expectActivity.TargetType, activity[0].TargetType)
			assert.Equal(t, test.expectActivity.TargetID, activity[0].TargetID)
			assert.Equal(t, &test.expectNamespace, activity[0].NamespacePath)
			if test.expectActivity.Payload == nil {
				assert.Nil(t, activity[0].Payload)
			} else {
				assert.JSONEq(t, string(test.expectActivity.Payload), string(activity[0].Payload))
			}
		})
	}
}
