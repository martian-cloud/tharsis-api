package audit

import (
	"bytes"
	"encoding/base64"
	"encoding/json"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

// ManagedIdentityCreate records a managed identity being created in its group.
func ManagedIdentityCreate(identity *models.ManagedIdentity) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:        ActionManagedIdentityCreate,
		namespacePath: identity.GetGroupPath(),
		targets:       []Target{managedIdentityTarget(identity)},
		details:       &ManagedIdentityCreateDetails{Type: string(identity.Type), ManagedIdentityTrust: managedIdentityTrust(identity)},
		activity: &activityEvent{
			action:     models.ActionCreate,
			targetType: models.TargetManagedIdentity,
			targetID:   identity.Metadata.ID,
		},
	}
}

// ManagedIdentityUpdate records an update to a managed identity, with the names of the fields that changed from
// previous. A data change also records what the identity now trusts.
func ManagedIdentityUpdate(previous, identity *models.ManagedIdentity) *CreateAuditEventInput {
	details := &ManagedIdentityUpdateDetails{ChangedFields: []string{}}
	if previous.Description != identity.Description {
		details.ChangedFields = append(details.ChangedFields, "description")
	}
	if !bytes.Equal(previous.Data, identity.Data) {
		details.ChangedFields = append(details.ChangedFields, "data")
		details.Type = string(identity.Type)
		details.ManagedIdentityTrust = managedIdentityTrust(identity)
	}

	return &CreateAuditEventInput{
		action:        ActionManagedIdentityUpdate,
		namespacePath: identity.GetGroupPath(),
		targets:       []Target{managedIdentityTarget(identity)},
		details:       details,
		activity: &activityEvent{
			action:     models.ActionUpdate,
			targetType: models.TargetManagedIdentity,
			targetID:   identity.Metadata.ID,
		},
	}
}

// ManagedIdentityDelete records a source managed identity being deleted. force is whether it was removed from
// the workspaces it was assigned to.
func ManagedIdentityDelete(identity *models.ManagedIdentity, force bool) *CreateAuditEventInput {
	return managedIdentityDeleteInput(ActionManagedIdentityDelete, identity, force)
}

// ManagedIdentityAliasCreate records an alias of a source managed identity being created in another group.
func ManagedIdentityAliasCreate(alias, source *models.ManagedIdentity) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:        ActionManagedIdentityAliasCreate,
		namespacePath: alias.GetGroupPath(),
		targets:       []Target{managedIdentityTarget(alias), managedIdentityTarget(source)},
		activity: &activityEvent{
			action:     models.ActionCreate,
			targetType: models.TargetManagedIdentity,
			targetID:   alias.Metadata.ID,
		},
	}
}

// ManagedIdentityAliasDelete records a managed identity alias being deleted. force is whether it was removed from
// the workspaces it was assigned to.
func ManagedIdentityAliasDelete(alias *models.ManagedIdentity, force bool) *CreateAuditEventInput {
	return managedIdentityDeleteInput(ActionManagedIdentityAliasDelete, alias, force)
}

// ManagedIdentityMove records a managed identity being moved to newGroup from the group with previousGroupID and
// previousGroupPath. The event is in the new group.
func ManagedIdentityMove(
	identity *models.ManagedIdentity,
	newGroup *models.Group,
	previousGroupID string,
	previousGroupPath string,
) *CreateAuditEventInput {
	target := managedIdentityTarget(identity)
	target.GroupPath = newGroup.FullPath

	return &CreateAuditEventInput{
		action:        ActionManagedIdentityMove,
		namespacePath: newGroup.FullPath,
		targets:       []Target{target},
		details: &MoveDetails{
			ParentPath: newGroup.FullPath,
			ParentID:   newGroup.Metadata.ID,
			Previous:   MovePrevious{ParentPath: previousGroupPath, ParentID: previousGroupID},
		},
		activity: &activityEvent{
			action:     models.ActionMigrate,
			targetType: models.TargetManagedIdentity,
			targetID:   identity.Metadata.ID,
			payload:    &models.ActivityEventMoveManagedIdentityPayload{PreviousGroupPath: previousGroupPath},
		},
	}
}

// ManagedIdentityMoveSource records a managed identity's move to another tenant in the tenant it leaves, on its old
// group, before the move. It names newGroup, which the old tenant's auditors can't otherwise see. The feed item
// is written only by ManagedIdentityMove.
func ManagedIdentityMoveSource(identity *models.ManagedIdentity, newGroup *models.Group) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:        ActionManagedIdentityMove,
		namespacePath: identity.GetGroupPath(),
		targets:       []Target{managedIdentityTarget(identity)},
		details: &MoveDetails{
			ParentPath: newGroup.FullPath,
			ParentID:   newGroup.Metadata.ID,
			Previous:   MovePrevious{ParentPath: identity.GetGroupPath(), ParentID: identity.GroupID},
		},
		noActivity: true,
	}
}

// ManagedIdentityAssign records a managed identity being assigned to a workspace. The event is in the workspace.
func ManagedIdentityAssign(identity *models.ManagedIdentity, workspace *models.Workspace) *CreateAuditEventInput {
	return managedIdentityAssignmentInput(ActionManagedIdentityAssign, models.ActionAdd, identity, workspace)
}

// ManagedIdentityUnassign records a managed identity being removed from a workspace. The event is in the
// workspace.
func ManagedIdentityUnassign(identity *models.ManagedIdentity, workspace *models.Workspace) *CreateAuditEventInput {
	return managedIdentityAssignmentInput(ActionManagedIdentityUnassign, models.ActionRemove, identity, workspace)
}

// ManagedIdentityCredentialsIssue records a job obtaining credentials for a managed identity. The event is in
// the job's workspace, at workspacePath.
func ManagedIdentityCredentialsIssue(identity *models.ManagedIdentity, job *models.Job, workspacePath string) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:        ActionManagedIdentityCredentialsIssue,
		namespacePath: workspacePath,
		targets: []Target{
			managedIdentityTarget(identity),
			{Type: trn.TypeJob, ID: job.Metadata.ID},
			{Type: trn.TypeRun, ID: job.RunID},
		},
		details: &JobDetails{JobType: string(job.Type)},
	}
}

// ManagedIdentityAccessRuleCreate records an access rule being created for a managed identity. Set
// withIdentity when the rule is created with its identity, which writes no activity event for the rule.
func ManagedIdentityAccessRuleCreate(
	rule *models.ManagedIdentityAccessRule,
	identity *models.ManagedIdentity,
	withIdentity bool,
) *CreateAuditEventInput {
	input := &CreateAuditEventInput{
		action:        ActionManagedIdentityAccessRuleCreate,
		namespacePath: identity.GetGroupPath(),
		targets:       []Target{managedIdentityAccessRuleTarget(rule, identity), managedIdentityTarget(identity)},
		details:       accessRuleDetails(rule),
	}

	if withIdentity {
		input.noActivity = true
	} else {
		input.activity = &activityEvent{
			action:     models.ActionCreate,
			targetType: models.TargetManagedIdentityAccessRule,
			targetID:   rule.Metadata.ID,
		}
	}

	return input
}

// ManagedIdentityAccessRuleUpdate records an update to a managed identity's access rule, with the rule as it is
// after the update.
func ManagedIdentityAccessRuleUpdate(rule *models.ManagedIdentityAccessRule, identity *models.ManagedIdentity) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:        ActionManagedIdentityAccessRuleUpdate,
		namespacePath: identity.GetGroupPath(),
		targets:       []Target{managedIdentityAccessRuleTarget(rule, identity)},
		details:       accessRuleDetails(rule),
		activity: &activityEvent{
			action:     models.ActionUpdate,
			targetType: models.TargetManagedIdentityAccessRule,
			targetID:   rule.Metadata.ID,
		},
	}
}

// ManagedIdentityAccessRuleDelete records a managed identity's access rule being deleted.
func ManagedIdentityAccessRuleDelete(rule *models.ManagedIdentityAccessRule, identity *models.ManagedIdentity) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:        ActionManagedIdentityAccessRuleDelete,
		namespacePath: identity.GetGroupPath(),
		targets:       []Target{managedIdentityAccessRuleTarget(rule, identity)},
		details:       &DeleteDetails{},
		// The feed names a rule by its run stage, since a rule has no name.
		activity: deleteChildActivity(models.TargetManagedIdentity, identity.Metadata.ID,
			models.TargetManagedIdentityAccessRule, rule.Metadata.ID, string(rule.RunStage)),
	}
}

// managedIdentityDeleteInput is the event for deleting a source identity or an alias, recorded in its group,
// which still exists.
func managedIdentityDeleteInput(action Action, identity *models.ManagedIdentity, force bool) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:        action,
		namespacePath: identity.GetGroupPath(),
		targets:       []Target{managedIdentityTarget(identity)},
		details:       &DeleteDetails{Force: force},
		activity: deleteChildActivity(models.TargetGroup, identity.GroupID,
			models.TargetManagedIdentity, identity.Metadata.ID, identity.Name),
	}
}

func managedIdentityAssignmentInput(
	action Action,
	activityAction models.ActivityEventAction,
	identity *models.ManagedIdentity,
	workspace *models.Workspace,
) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:        action,
		namespacePath: workspace.FullPath,
		targets: []Target{
			managedIdentityTarget(identity),
			{Type: trn.TypeWorkspace, ID: workspace.Metadata.ID, Name: workspace.Name, GroupPath: workspace.GetGroupPath()},
		},
		activity: &activityEvent{
			action:     activityAction,
			targetType: models.TargetManagedIdentity,
			targetID:   identity.Metadata.ID,
		},
	}
}

func managedIdentityTarget(identity *models.ManagedIdentity) Target {
	return Target{
		Type:      trn.TypeManagedIdentity,
		ID:        identity.Metadata.ID,
		Name:      identity.Name,
		GroupPath: identity.GetGroupPath(),
	}
}

// managedIdentityAccessRuleTarget has no name, since a rule has none; it is in its identity's group.
func managedIdentityAccessRuleTarget(rule *models.ManagedIdentityAccessRule, identity *models.ManagedIdentity) Target {
	return Target{
		Type:      trn.TypeManagedIdentityAccessRule,
		ID:        rule.Metadata.ID,
		GroupPath: identity.GetGroupPath(),
	}
}

// accessRuleDetails records who a rule allows, bounded to MaxAccessRulePrincipals IDs per list. Attestation
// policies aren't recorded: they are public keys, which the schema has no field for.
func accessRuleDetails(rule *models.ManagedIdentityAccessRule) *AccessRuleDetails {
	details := &AccessRuleDetails{
		Type:               string(rule.Type),
		RunStage:           string(rule.RunStage),
		VerifyStateLineage: rule.VerifyStateLineage,
	}

	var truncated [3]bool
	details.AllowedUserIDs, truncated[0] = accessRulePrincipals(rule.AllowedUserIDs)
	details.AllowedServiceAccountIDs, truncated[1] = accessRulePrincipals(rule.AllowedServiceAccountIDs)
	details.AllowedTeamIDs, truncated[2] = accessRulePrincipals(rule.AllowedTeamIDs)
	details.PrincipalsTruncated = truncated[0] || truncated[1] || truncated[2]

	return details
}

// accessRulePrincipals returns at most MaxAccessRulePrincipals of ids, and whether any were left out.
func accessRulePrincipals(ids []string) ([]string, bool) {
	if len(ids) > MaxAccessRulePrincipals {
		return ids[:MaxAccessRulePrincipals], true
	}
	return ids, false
}

// managedIdentityTrust decodes the trust fields from an identity's data, base64-encoded JSON whose keys depend on
// its type. Data that doesn't decode records no trust fields rather than failing the action.
func managedIdentityTrust(identity *models.ManagedIdentity) ManagedIdentityTrust {
	var data struct {
		Role                             string `json:"role"`
		ClientID                         string `json:"clientId"`
		TenantID                         string `json:"tenantId"`
		ServiceAccountPath               string `json:"serviceAccountPath"`
		UseServiceAccountForTerraformCLI bool   `json:"useServiceAccountForTerraformCLI"`
		Audience                         string `json:"audience"`
	}
	decoded, err := base64.StdEncoding.DecodeString(string(identity.Data))
	if err != nil || json.Unmarshal(decoded, &data) != nil {
		return ManagedIdentityTrust{}
	}

	return ManagedIdentityTrust{
		Role:                             truncate(data.Role, 2048),
		ClientID:                         truncate(data.ClientID, 128),
		TenantID:                         truncate(data.TenantID, 128),
		ServiceAccountPath:               truncate(data.ServiceAccountPath, 2048),
		UseServiceAccountForTerraformCLI: data.UseServiceAccountForTerraformCLI,
		Audience:                         truncate(data.Audience, 128),
	}
}
