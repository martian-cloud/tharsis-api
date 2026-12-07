package audit_test

import (
	"testing"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

const (
	cleanupPolicyTestPolicyID    = "0193a1b2-0000-7000-8000-0000000003b1"
	cleanupPolicyTestGroupID     = "0193a1b2-0000-7000-8000-0000000003b2"
	cleanupPolicyTestWorkspaceID = "0193a1b2-0000-7000-8000-0000000003b3"
)

func cleanupPolicyTestRunsPolicy(groupID, workspaceID *string, keepMin int32) *models.CleanupPolicy {
	return &models.CleanupPolicy{
		Metadata:      models.ResourceMetadata{ID: cleanupPolicyTestPolicyID},
		GroupID:       groupID,
		WorkspaceID:   workspaceID,
		Kind:          models.CleanupRuleKindRuns,
		RunPolicyData: &models.RunCleanupPolicyData{Rules: []*models.RunCleanupRule{{Strategy: models.StrategyCount, KeepMin: keepMin}}},
	}
}

func TestCleanupPolicyConstructors(t *testing.T) {
	groupID, workspaceID := new(cleanupPolicyTestGroupID), new(cleanupPolicyTestWorkspaceID)
	groupPolicy := cleanupPolicyTestRunsPolicy(groupID, nil, 5)
	workspacePolicy := cleanupPolicyTestRunsPolicy(nil, workspaceID, 5)

	disabled := cleanupPolicyTestRunsPolicy(groupID, nil, 5)
	disabled.Disabled = true
	newRules := cleanupPolicyTestRunsPolicy(groupID, nil, 10)
	modulePolicy := &models.CleanupPolicy{
		Metadata:    models.ResourceMetadata{ID: cleanupPolicyTestPolicyID},
		WorkspaceID: workspaceID,
		Kind:        models.CleanupRuleKindTerraformModules,
		TerraformModulePolicyData: &models.TerraformModuleCleanupPolicyData{Rules: []*models.TerraformModuleCleanupRule{
			{Strategy: models.StrategyAge, Description: "old prereleases", NameGlob: "vpc-*", SystemGlob: "aws", VersionGlob: "0.*", DeleteAfterDays: 30},
			{Strategy: models.StrategyProtect, NameGlob: "*"},
		}},
	}

	groupTarget := audit.Target{Type: trn.TypeCleanupPolicy, ID: cleanupPolicyTestPolicyID, GroupPath: "acme/team"}
	workspaceTarget := audit.Target{Type: trn.TypeCleanupPolicy, ID: cleanupPolicyTestPolicyID}
	updated := &policyTestActivity{
		action: models.ActionUpdate, targetType: models.TargetCleanupPolicy, targetID: cleanupPolicyTestPolicyID,
		namespacePath: "acme/team",
	}

	tests := []policyTestCase{
		{
			name:      "cleanup_policy.create on a group",
			input:     audit.CleanupPolicyCreate(disabled, "acme/team"),
			action:    audit.ActionCleanupPolicyCreate,
			namespace: "acme/team",
			targets:   []audit.Target{groupTarget},
			details:   `{"kind":"runs","disabled":true,"rules":[{"strategy":"count","keep_min":5}]}`,
			expect: &policyTestActivity{
				action: models.ActionCreate, targetType: models.TargetCleanupPolicy, targetID: cleanupPolicyTestPolicyID,
				namespacePath: "acme/team",
			},
		},
		{
			name:      "cleanup_policy.create on a workspace",
			input:     audit.CleanupPolicyCreate(workspacePolicy, "acme/team/ws"),
			action:    audit.ActionCleanupPolicyCreate,
			namespace: "acme/team/ws",
			targets:   []audit.Target{workspaceTarget},
			details:   `{"kind":"runs","rules":[{"strategy":"count","keep_min":5}]}`,
			expect: &policyTestActivity{
				action: models.ActionCreate, targetType: models.TargetCleanupPolicy, targetID: cleanupPolicyTestPolicyID,
				namespacePath: "acme/team/ws",
			},
		},
		{
			// A rule's description is free text, so it isn't recorded.
			name:      "cleanup_policy.create of module rules",
			input:     audit.CleanupPolicyCreate(modulePolicy, "acme/team/ws"),
			action:    audit.ActionCleanupPolicyCreate,
			namespace: "acme/team/ws",
			targets:   []audit.Target{workspaceTarget},
			details: `{"kind":"terraform_modules","rules":[{"strategy":"age","name_glob":"vpc-*","system_glob":"aws",` +
				`"version_glob":"0.*","delete_after_days":30},{"strategy":"protect","name_glob":"*"}]}`,
			expect: &policyTestActivity{
				action: models.ActionCreate, targetType: models.TargetCleanupPolicy, targetID: cleanupPolicyTestPolicyID,
				namespacePath: "acme/team/ws",
			},
		},
		{
			name:      "cleanup_policy.update of disabled",
			input:     audit.CleanupPolicyUpdate(groupPolicy, disabled, "acme/team"),
			action:    audit.ActionCleanupPolicyUpdate,
			namespace: "acme/team",
			targets:   []audit.Target{groupTarget},
			details:   `{"changed_fields":["disabled"],"disabled":true,"rules":[{"strategy":"count","keep_min":5}]}`,
			expect:    updated,
		},
		{
			name:      "cleanup_policy.update of rules",
			input:     audit.CleanupPolicyUpdate(groupPolicy, newRules, "acme/team"),
			action:    audit.ActionCleanupPolicyUpdate,
			namespace: "acme/team",
			targets:   []audit.Target{groupTarget},
			details:   `{"changed_fields":["rules"],"disabled":false,"rules":[{"strategy":"count","keep_min":10}]}`,
			expect:    updated,
		},
		{
			name:      "cleanup_policy.update with no change",
			input:     audit.CleanupPolicyUpdate(groupPolicy, cleanupPolicyTestRunsPolicy(groupID, nil, 5), "acme/team"),
			action:    audit.ActionCleanupPolicyUpdate,
			namespace: "acme/team",
			targets:   []audit.Target{groupTarget},
			details:   `{"changed_fields":[],"disabled":false,"rules":[{"strategy":"count","keep_min":5}]}`,
			expect:    updated,
		},
		{
			name:      "cleanup_policy.delete from a group",
			input:     audit.CleanupPolicyDelete(groupPolicy, "acme/team"),
			action:    audit.ActionCleanupPolicyDelete,
			namespace: "acme/team",
			targets:   []audit.Target{groupTarget},
			details:   `{}`,
			expect: &policyTestActivity{
				action: models.ActionDeleteChildResource, targetType: models.TargetGroup, targetID: cleanupPolicyTestGroupID,
				namespacePath: "acme/team",
				payload:       `{"name":"runs","id":"` + cleanupPolicyTestPolicyID + `","type":"CLEANUP_POLICY"}`,
			},
		},
		{
			name:      "cleanup_policy.delete from a workspace",
			input:     audit.CleanupPolicyDelete(workspacePolicy, "acme/team/ws"),
			action:    audit.ActionCleanupPolicyDelete,
			namespace: "acme/team/ws",
			targets:   []audit.Target{workspaceTarget},
			details:   `{}`,
			expect: &policyTestActivity{
				action: models.ActionDeleteChildResource, targetType: models.TargetWorkspace, targetID: cleanupPolicyTestWorkspaceID,
				namespacePath: "acme/team/ws",
				payload:       `{"name":"runs","id":"` + cleanupPolicyTestPolicyID + `","type":"CLEANUP_POLICY"}`,
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			policyTestRun(t, test)
		})
	}
}
