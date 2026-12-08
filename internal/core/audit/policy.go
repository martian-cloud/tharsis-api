package audit

import (
	"crypto/sha256"
	"encoding/hex"
	"reflect"
	"slices"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

// The policy schema's bounds on package_source, predicate_type and a scope rule's pattern.
const (
	policyPackageSourceMaxLength = 512
	policyPredicateTypeMaxLength = 512
	policyScopePatternMaxLength  = 512
)

// PolicyCreate records a policy's creation in groupPath, the full path of the group that owns it.
func PolicyCreate(policy *models.Policy, groupPath string) *CreateAuditEventInput {
	details := policyDetails(policy)
	return &CreateAuditEventInput{
		action:        ActionPolicyCreate,
		namespacePath: groupPath,
		targets:       []Target{policyTarget(policy, groupPath)},
		details:       &details,
		activity: &activityEvent{
			action:     models.ActionCreate,
			targetType: models.TargetPolicy,
			targetID:   policy.Metadata.ID,
		},
	}
}

// PolicyUpdate records a change to a policy, naming the fields that differ between previous and updated, with
// the whole policy after the update, since a field name alone doesn't say who became an approver.
func PolicyUpdate(previous, updated *models.Policy, groupPath string) *CreateAuditEventInput {
	details := &PolicyUpdateDetails{
		ChangedFields: nonNilFields(policyChangedFields(previous, updated)),
		PolicyDetails: policyDetails(updated),
	}

	return &CreateAuditEventInput{
		action:        ActionPolicyUpdate,
		namespacePath: groupPath,
		targets:       []Target{policyTarget(updated, groupPath)},
		details:       details,
		activity: &activityEvent{
			action:     models.ActionUpdate,
			targetType: models.TargetPolicy,
			targetID:   updated.Metadata.ID,
		},
	}
}

// PolicyDelete records a policy's delete on its owning group, whose feed shows the deletion.
func PolicyDelete(policy *models.Policy, groupPath string) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:        ActionPolicyDelete,
		namespacePath: groupPath,
		targets:       []Target{policyTarget(policy, groupPath)},
		details:       &DeleteDetails{},
		activity:      deleteChildActivity(models.TargetGroup, policy.GroupID, models.TargetPolicy, policy.Metadata.ID, policy.Name),
	}
}

// policyDetails records a policy's settings: what it enforces, where, and who may approve past it.
func policyDetails(policy *models.Policy) PolicyDetails {
	details := PolicyDetails{
		Kind:                           string(policy.Kind),
		EnforcementLevel:               string(policy.EnforcementLevel()),
		SpeculativeRunEnforcementLevel: string(policy.SpeculativeRunEnforcementLevel()),
		Stage:                          string(policy.Stage()),
		RequiredApprovals:              policy.RequiredApprovals,
	}

	switch {
	case policy.OPAData != nil:
		details.PackageSource = truncate(policy.OPAData.PackageSource, policyPackageSourceMaxLength)
		details.PackageVersionConstraint = policyStringValue(policy.OPAData.PackageVersionConstraint)
		details.PackageDigest = policyStringValue(policy.OPAData.PackageDigest)
	case policy.ModuleAttestationData != nil:
		details.VerifyStateLineage = policy.ModuleAttestationData.VerifyStateLineage
		// A predicate type longer than the schema allows is left out rather than failing the action.
		if predicateType := policyStringValue(policy.ModuleAttestationData.PredicateType); len(predicateType) <= policyPredicateTypeMaxLength {
			details.PredicateType = predicateType
		}
		if key := policy.ModuleAttestationData.PublicKey; key != "" {
			sum := sha256.Sum256([]byte(key))
			details.PublicKeySHA256 = hex.EncodeToString(sum[:])
		}
	}

	var truncated [3]bool
	details.AllowedUserIDs, truncated[0] = policyApprovers(policy.AllowedUserIDs)
	details.AllowedServiceAccountIDs, truncated[1] = policyApprovers(policy.AllowedServiceAccountIDs)
	details.AllowedTeamIDs, truncated[2] = policyApprovers(policy.AllowedTeamIDs)
	details.ApproversTruncated = truncated[0] || truncated[1] || truncated[2]

	for _, rule := range policy.Scope {
		if rule == nil {
			continue
		}
		if len(details.Scope) == MaxPolicyScopeRules {
			details.ScopeTruncated = true
			break
		}
		details.Scope = append(details.Scope, PolicyScopeRule{
			Type:    string(rule.Type),
			Action:  string(rule.Action),
			Pattern: truncate(rule.Pattern, policyScopePatternMaxLength),
		})
	}

	return details
}

// policyApprovers returns at most MaxPolicyApprovers of ids, and whether any were left out.
func policyApprovers(ids []string) ([]string, bool) {
	if len(ids) > MaxPolicyApprovers {
		return ids[:MaxPolicyApprovers], true
	}
	return ids, false
}

func policyTarget(policy *models.Policy, groupPath string) Target {
	return Target{Type: trn.TypePolicy, ID: policy.Metadata.ID, Name: policy.Name, GroupPath: groupPath}
}

// policyChangedFields returns the settings UpdatePolicy writes that differ between previous and updated.
func policyChangedFields(previous, updated *models.Policy) []string {
	var fields []string
	if policyStringValue(previous.Description) != policyStringValue(updated.Description) {
		fields = append(fields, "description")
	}
	if !reflect.DeepEqual(previous.Scope, updated.Scope) {
		fields = append(fields, "scope")
	}
	if previous.RequiredApprovals != updated.RequiredApprovals {
		fields = append(fields, "required_approvals")
	}
	if !slices.Equal(previous.AllowedUserIDs, updated.AllowedUserIDs) {
		fields = append(fields, "allowed_user_ids")
	}
	if !slices.Equal(previous.AllowedServiceAccountIDs, updated.AllowedServiceAccountIDs) {
		fields = append(fields, "allowed_service_account_ids")
	}
	if !slices.Equal(previous.AllowedTeamIDs, updated.AllowedTeamIDs) {
		fields = append(fields, "allowed_team_ids")
	}

	if previous.OPAData != nil && updated.OPAData != nil {
		before, after := previous.OPAData, updated.OPAData
		if before.PackageSource != after.PackageSource {
			fields = append(fields, "package_source")
		}
		if policyStringValue(before.PackageVersionConstraint) != policyStringValue(after.PackageVersionConstraint) {
			fields = append(fields, "package_version_constraint")
		}
		if policyStringValue(before.PackageDigest) != policyStringValue(after.PackageDigest) {
			fields = append(fields, "package_digest")
		}
	}

	if previous.ModuleAttestationData != nil && updated.ModuleAttestationData != nil {
		before, after := previous.ModuleAttestationData, updated.ModuleAttestationData
		if before.PublicKey != after.PublicKey {
			fields = append(fields, "public_key")
		}
		if policyStringValue(before.PredicateType) != policyStringValue(after.PredicateType) {
			fields = append(fields, "predicate_type")
		}
		if before.VerifyStateLineage != after.VerifyStateLineage {
			fields = append(fields, "verify_state_lineage")
		}
	}

	if previous.EnforcementLevel() != updated.EnforcementLevel() {
		fields = append(fields, "enforcement_level")
	}
	if previous.SpeculativeRunEnforcementLevel() != updated.SpeculativeRunEnforcementLevel() {
		fields = append(fields, "speculative_run_enforcement_level")
	}
	if previous.Stage() != updated.Stage() {
		fields = append(fields, "stage")
	}

	return fields
}

// policyStringValue returns the string s points to, or empty for nil.
func policyStringValue(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
