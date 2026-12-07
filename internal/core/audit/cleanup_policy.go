package audit

import (
	"reflect"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

// CleanupPolicyCreate records a cleanup policy's creation in namespacePath, the group or workspace it is set on.
func CleanupPolicyCreate(policy *models.CleanupPolicy, namespacePath string) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:        ActionCleanupPolicyCreate,
		namespacePath: namespacePath,
		targets:       []Target{cleanupPolicyTarget(policy, namespacePath)},
		details: &CleanupPolicyDetails{
			Kind:     string(policy.Kind),
			Disabled: policy.Disabled,
			Rules:    cleanupRuleDetails(policy),
		},
		activity: &activityEvent{
			action:     models.ActionCreate,
			targetType: models.TargetCleanupPolicy,
			targetID:   policy.Metadata.ID,
		},
	}
}

// CleanupPolicyUpdate records a change to a cleanup policy: the fields that differ between previous and updated,
// and the policy's state and rules after the update.
func CleanupPolicyUpdate(previous, updated *models.CleanupPolicy, namespacePath string) *CreateAuditEventInput {
	var fields []string
	if previous.Disabled != updated.Disabled {
		fields = append(fields, "disabled")
	}
	if !reflect.DeepEqual(cleanupPolicyRules(previous), cleanupPolicyRules(updated)) {
		fields = append(fields, "rules")
	}

	return &CreateAuditEventInput{
		action:        ActionCleanupPolicyUpdate,
		namespacePath: namespacePath,
		targets:       []Target{cleanupPolicyTarget(updated, namespacePath)},
		details: &CleanupPolicyUpdateDetails{
			ChangedFields: nonNilFields(fields),
			Disabled:      updated.Disabled,
			Rules:         cleanupRuleDetails(updated),
		},
		activity: &activityEvent{
			action:     models.ActionUpdate,
			targetType: models.TargetCleanupPolicy,
			targetID:   updated.Metadata.ID,
		},
	}
}

// CleanupPolicyDelete records a cleanup policy's delete on the group or workspace it was set on, whose feed shows
// the deletion under the policy's kind.
func CleanupPolicyDelete(policy *models.CleanupPolicy, namespacePath string) *CreateAuditEventInput {
	parentType, parentID := models.TargetWorkspace, ""
	switch {
	case policy.GroupID != nil:
		parentType, parentID = models.TargetGroup, *policy.GroupID
	case policy.WorkspaceID != nil:
		parentID = *policy.WorkspaceID
	}

	return &CreateAuditEventInput{
		action:        ActionCleanupPolicyDelete,
		namespacePath: namespacePath,
		targets:       []Target{cleanupPolicyTarget(policy, namespacePath)},
		details:       &DeleteDetails{},
		activity: deleteChildActivity(parentType, parentID, models.TargetCleanupPolicy, policy.Metadata.ID,
			string(policy.Kind)),
	}
}

// cleanupPolicyTarget has no name, since a cleanup policy has none, and a group path only for a policy set on a
// group.
func cleanupPolicyTarget(policy *models.CleanupPolicy, namespacePath string) Target {
	target := Target{Type: trn.TypeCleanupPolicy, ID: policy.Metadata.ID}
	if policy.GroupID != nil {
		target.GroupPath = namespacePath
	}
	return target
}

// cleanupRuleDetails returns the policy's rules without their descriptions, which are free text.
func cleanupRuleDetails(policy *models.CleanupPolicy) []CleanupRuleDetail {
	var rules []CleanupRuleDetail
	switch {
	case policy.Kind == models.CleanupRuleKindTerraformModules && policy.TerraformModulePolicyData != nil:
		for _, rule := range policy.TerraformModulePolicyData.Rules {
			rules = append(rules, CleanupRuleDetail{
				Strategy:        string(rule.Strategy),
				NameGlob:        rule.NameGlob.String(),
				SystemGlob:      rule.SystemGlob.String(),
				VersionGlob:     rule.VersionGlob.String(),
				DeleteAfterDays: int(rule.DeleteAfterDays),
			})
		}
	case policy.Kind == models.CleanupRuleKindTerraformProviders && policy.TerraformProviderPolicyData != nil:
		for _, rule := range policy.TerraformProviderPolicyData.Rules {
			rules = append(rules, CleanupRuleDetail{
				Strategy:        string(rule.Strategy),
				NameGlob:        rule.NameGlob.String(),
				VersionGlob:     rule.VersionGlob.String(),
				DeleteAfterDays: int(rule.DeleteAfterDays),
			})
		}
	case policy.Kind == models.CleanupRuleKindRuns && policy.RunPolicyData != nil:
		for _, rule := range policy.RunPolicyData.Rules {
			detail := CleanupRuleDetail{
				Strategy:        string(rule.Strategy),
				DeleteAfterDays: int(rule.DeleteAfterDays),
				KeepMin:         int(rule.KeepMin),
				Speculative:     rule.Speculative,
				Assessment:      rule.Assessment,
			}
			for _, status := range rule.Status {
				detail.Statuses = append(detail.Statuses, string(status))
			}
			rules = append(rules, detail)
		}
	}
	return rules
}

// cleanupPolicyRules returns the rule data of the policy's kind, the only data an update can replace.
func cleanupPolicyRules(policy *models.CleanupPolicy) any {
	switch policy.Kind {
	case models.CleanupRuleKindTerraformModules:
		return policy.TerraformModulePolicyData
	case models.CleanupRuleKindTerraformProviders:
		return policy.TerraformProviderPolicyData
	case models.CleanupRuleKindRuns:
		return policy.RunPolicyData
	}
	return nil
}
