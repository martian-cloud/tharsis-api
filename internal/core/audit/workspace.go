package audit

import (
	"maps"
	"regexp"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

// WorkspaceCreate records a workspace's creation with its labels and settings.
func WorkspaceCreate(workspace *models.Workspace) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:        ActionWorkspaceCreate,
		namespacePath: workspace.FullPath,
		targets:       []Target{workspaceTarget(workspace)},
		details:       &WorkspaceCreateDetails{Labels: workspace.Labels, WorkspaceSettings: workspaceSettings(workspace)},
		activity: &activityEvent{
			action:     models.ActionCreate,
			targetType: models.TargetWorkspace,
			targetID:   workspace.Metadata.ID,
			payload:    &models.ActivityEventCreateWorkspacePayload{Labels: workspace.Labels},
		},
	}
}

// WorkspaceUpdate records a change to a workspace's settings: the fields that differ between previous and
// updated, and the label changes, which are nil when the labels are unchanged.
func WorkspaceUpdate(previous, updated *models.Workspace, changes *models.LabelChangePayload) *CreateAuditEventInput {
	input := &CreateAuditEventInput{
		action:        ActionWorkspaceUpdate,
		namespacePath: updated.FullPath,
		targets:       []Target{workspaceTarget(updated)},
		details: &WorkspaceUpdateDetails{
			ChangedFields:     nonNilFields(workspaceChangedFields(previous, updated)),
			LabelChanges:      labelChanges(changes),
			WorkspaceSettings: workspaceSettings(updated),
		},
		activity: &activityEvent{
			action:     models.ActionUpdate,
			targetType: models.TargetWorkspace,
			targetID:   updated.Metadata.ID,
		},
	}

	// The feed item has a payload only when labels changed, as before.
	if labelChanges(changes) != nil {
		input.activity.payload = &models.ActivityEventUpdateWorkspacePayload{LabelChanges: changes}
	}

	return input
}

// WorkspaceDelete records a workspace's delete on its parent group, which still exists after the delete.
func WorkspaceDelete(workspace *models.Workspace, force bool) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:        ActionWorkspaceDelete,
		namespacePath: workspace.GetGroupPath(),
		targets:       []Target{workspaceTarget(workspace)},
		details:       &DeleteDetails{Force: force},
		activity: deleteChildActivity(models.TargetGroup, workspace.GroupID, models.TargetWorkspace,
			workspace.Metadata.ID, workspace.Name),
	}
}

// WorkspaceMigrate records a workspace's move in its new namespace, written after the move. previousParent is
// the group it was in.
func WorkspaceMigrate(migrated *models.Workspace, previousParent *models.Group) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:        ActionWorkspaceMigrate,
		namespacePath: migrated.FullPath,
		targets:       []Target{workspaceTarget(migrated)},
		details: &MoveDetails{
			ParentPath: migrated.GetGroupPath(),
			ParentID:   migrated.GroupID,
			Previous:   MovePrevious{ParentPath: previousParent.FullPath, ParentID: previousParent.Metadata.ID},
		},
		activity: &activityEvent{
			action:     models.ActionMigrate,
			targetType: models.TargetWorkspace,
			targetID:   migrated.Metadata.ID,
			payload:    &models.ActivityEventMigrateWorkspacePayload{PreviousGroupPath: previousParent.FullPath},
		},
	}
}

// WorkspaceMigrateSource records a workspace's move to another tenant in the tenant it leaves, on its old parent
// group, before the move. It names newParent, which the old tenant's auditors can't otherwise see. The feed item
// is written only by WorkspaceMigrate.
func WorkspaceMigrateSource(workspace *models.Workspace, newParent *models.Group) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:        ActionWorkspaceMigrate,
		namespacePath: workspace.GetGroupPath(),
		targets:       []Target{workspaceTarget(workspace)},
		details: &MoveDetails{
			ParentPath: newParent.FullPath,
			ParentID:   newParent.Metadata.ID,
			Previous:   MovePrevious{ParentPath: workspace.GetGroupPath(), ParentID: workspace.GroupID},
		},
		noActivity: true,
	}
}

// WorkspaceLock records a workspace being locked.
func WorkspaceLock(workspace *models.Workspace) *CreateAuditEventInput {
	return workspaceLockInput(ActionWorkspaceLock, models.ActionLock, workspace)
}

// WorkspaceUnlock records a workspace being unlocked.
func WorkspaceUnlock(workspace *models.Workspace) *CreateAuditEventInput {
	return workspaceLockInput(ActionWorkspaceUnlock, models.ActionUnlock, workspace)
}

// WorkspaceDependencyLockFileDelete records a workspace's dependency lock file being deleted, so the next run
// selects provider versions again.
func WorkspaceDependencyLockFileDelete(workspace *models.Workspace) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:        ActionWorkspaceDependencyLockFileDelete,
		namespacePath: workspace.FullPath,
		targets:       []Target{workspaceTarget(workspace)},
	}
}

// WorkspaceRoleBindingCreate records a role being bound to a workspace. The feed item is on the workspace's
// parent group, whose namespace the binding grants the role in.
func WorkspaceRoleBindingCreate(workspace *models.Workspace, binding *models.WorkspaceRoleBinding, role *models.Role) *CreateAuditEventInput {
	return workspaceRoleBindingInput(ActionWorkspaceRoleBindingCreate, models.ActionCreate, workspace, binding, role, "")
}

// WorkspaceRoleBindingUpdate records a workspace's binding changing from previousRoleID to role.
func WorkspaceRoleBindingUpdate(
	workspace *models.Workspace,
	binding *models.WorkspaceRoleBinding,
	role *models.Role,
	previousRoleID string,
) *CreateAuditEventInput {
	return workspaceRoleBindingInput(ActionWorkspaceRoleBindingUpdate, models.ActionUpdate, workspace, binding, role, previousRoleID)
}

// WorkspaceRoleBindingDelete records a workspace's binding being removed, naming the role it revoked. role is nil
// when the role no longer exists, and the feed item then names the binding by its role ID, as before.
func WorkspaceRoleBindingDelete(workspace *models.Workspace, binding *models.WorkspaceRoleBinding, role *models.Role) *CreateAuditEventInput {
	roleTarget := Target{Type: trn.TypeRole, ID: binding.RoleID}
	roleName := binding.RoleID
	if role != nil {
		roleTarget.Name = role.Name
		roleName = role.Name
	}

	return &CreateAuditEventInput{
		action:        ActionWorkspaceRoleBindingDelete,
		namespacePath: workspace.FullPath,
		targets:       []Target{{Type: trn.TypeWorkspaceRoleBinding, ID: binding.Metadata.ID}, roleTarget},
		details:       roleBindingDetails(binding.RoleID, ""),
		activity: deleteChildActivity(models.TargetWorkspace, workspace.Metadata.ID, models.TargetWorkspaceRoleBinding,
			binding.Metadata.ID, roleName),
	}
}

// StateContent identifies the content of an uploaded state.
type StateContent struct {
	SHA256  []byte
	Size    int64
	Serial  uint64
	Lineage string
}

// StateVersionCreate records a new state version of the workspace, the run that created it, if any, and the
// content uploaded. previousStateVersionID is the workspace's current state version before this one, or empty.
func StateVersionCreate(
	workspace *models.Workspace,
	stateVersion *models.StateVersion,
	previousStateVersionID string,
	content StateContent,
) *CreateAuditEventInput {
	targets := []Target{{Type: trn.TypeStateVersion, ID: stateVersion.Metadata.ID}}
	details := &StateVersionCreateDetails{
		SHA256:                 sha256Hex(content.SHA256),
		SizeBytes:              &content.Size,
		PreviousStateVersionID: previousStateVersionID,
	}
	if content.Serial <= maxSafeInteger {
		details.Serial = new(int64(content.Serial))
	}
	// The lineage is caller input; a value that isn't an ID is left out rather than failing the upload.
	if len(content.Lineage) <= 64 && lineagePattern.MatchString(content.Lineage) {
		details.Lineage = content.Lineage
	}
	if stateVersion.RunID != nil {
		targets = append(targets, Target{Type: trn.TypeRun, ID: *stateVersion.RunID})
		details.RunID = *stateVersion.RunID
	}

	return &CreateAuditEventInput{
		action:        ActionStateVersionCreate,
		namespacePath: workspace.FullPath,
		targets:       targets,
		details:       details,
		activity: &activityEvent{
			action:     models.ActionCreate,
			targetType: models.TargetStateVersion,
			targetID:   stateVersion.Metadata.ID,
		},
	}
}

// ConfigurationVersionUpload records a configuration version's content being uploaded to the workspace at
// workspacePath. sha256 and size are those of the bytes received, so the event names the exact configuration a
// run of it applies.
func ConfigurationVersionUpload(
	configurationVersion *models.ConfigurationVersion,
	workspacePath string,
	sha256 []byte,
	size int64,
) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:        ActionConfigurationVersionUpload,
		namespacePath: workspacePath,
		targets:       []Target{{Type: trn.TypeConfigurationVersion, ID: configurationVersion.Metadata.ID}},
		details:       uploadDetails(sha256, size),
	}
}

// lineagePattern is what a Terraform state lineage, a UUID, can be recorded as.
var lineagePattern = regexp.MustCompile(`^[0-9A-Za-z-]+$`)

// workspaceSettings returns the settings a workspace sets for itself.
func workspaceSettings(workspace *models.Workspace) WorkspaceSettings {
	return WorkspaceSettings{
		NamespaceSettings: namespaceSettings(workspace.RunnerTags, workspace.EnableDriftDetection,
			workspace.EnableProviderMirror, workspace.DependencyLockFilePrecedence, workspace.OutputVisibility),
		TerraformVersion:      workspace.TerraformVersion,
		MaxJobDurationMinutes: workspace.MaxJobDuration,
		PreventDestroyPlan:    workspace.PreventDestroyPlan,
	}
}

// namespaceSettings returns a group's or workspace's settings, nil meaning inherited.
func namespaceSettings(
	runnerTags []string,
	driftDetection, providerMirror *bool,
	lockFilePrecedence *models.DependencyLockFilePrecedence,
	outputVisibility *models.NamespaceOutputVisibilityLevel,
) NamespaceSettings {
	settings := NamespaceSettings{
		DriftDetectionEnabled: driftDetection,
		ProviderMirrorEnabled: providerMirror,
	}
	if runnerTags != nil {
		settings.RunnerTags = &runnerTags
	}
	if lockFilePrecedence != nil {
		settings.DependencyLockFilePrecedence = new(string(*lockFilePrecedence))
	}
	if outputVisibility != nil {
		settings.OutputVisibility = new(string(*outputVisibility))
	}
	return settings
}

func workspaceTarget(workspace *models.Workspace) Target {
	return Target{
		Type:      trn.TypeWorkspace,
		ID:        workspace.Metadata.ID,
		Name:      workspace.Name,
		GroupPath: workspace.GetGroupPath(),
	}
}

func workspaceLockInput(action Action, activityAction models.ActivityEventAction, workspace *models.Workspace) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:        action,
		namespacePath: workspace.FullPath,
		targets:       []Target{workspaceTarget(workspace)},
		activity: &activityEvent{
			action:     activityAction,
			targetType: models.TargetWorkspace,
			targetID:   workspace.Metadata.ID,
		},
	}
}

func workspaceRoleBindingInput(
	action Action,
	activityAction models.ActivityEventAction,
	workspace *models.Workspace,
	binding *models.WorkspaceRoleBinding,
	role *models.Role,
	previousRoleID string,
) *CreateAuditEventInput {
	groupPath := workspace.GetGroupPath()
	return &CreateAuditEventInput{
		action:        action,
		namespacePath: workspace.FullPath,
		targets: []Target{
			{Type: trn.TypeWorkspaceRoleBinding, ID: binding.Metadata.ID},
			{Type: trn.TypeRole, ID: role.Metadata.ID, Name: role.Name},
		},
		details: roleBindingDetails(role.Metadata.ID, previousRoleID),
		activity: &activityEvent{
			namespacePath: &groupPath,
			action:        activityAction,
			targetType:    models.TargetWorkspaceRoleBinding,
			targetID:      binding.Metadata.ID,
			payload: &models.ActivityEventSetWorkspaceRoleBindingPayload{
				PreviousRoleID: previousRoleID,
				NewRoleID:      role.Metadata.ID,
			},
		},
	}
}

// workspaceChangedFields returns the settings UpdateWorkspace writes that differ between previous and updated.
func workspaceChangedFields(previous, updated *models.Workspace) []string {
	var fields []string
	if previous.Description != updated.Description {
		fields = append(fields, "description")
	}
	if !namespaceSettingEqual(previous.MaxJobDuration, updated.MaxJobDuration) {
		fields = append(fields, "max_job_duration_minutes")
	}
	if previous.TerraformVersion != updated.TerraformVersion {
		fields = append(fields, "terraform_version")
	}
	if previous.PreventDestroyPlan != updated.PreventDestroyPlan {
		fields = append(fields, "prevent_destroy_plan")
	}
	if !namespaceRunnerTagsEqual(previous.RunnerTags, updated.RunnerTags) {
		fields = append(fields, "runner_tags")
	}
	if !namespaceSettingEqual(previous.EnableDriftDetection, updated.EnableDriftDetection) {
		fields = append(fields, "drift_detection_enabled")
	}
	if !namespaceSettingEqual(previous.EnableProviderMirror, updated.EnableProviderMirror) {
		fields = append(fields, "provider_mirror_enabled")
	}
	if !namespaceSettingEqual(previous.OutputVisibility, updated.OutputVisibility) {
		fields = append(fields, "output_visibility")
	}
	if !namespaceSettingEqual(previous.DependencyLockFilePrecedence, updated.DependencyLockFilePrecedence) {
		fields = append(fields, "dependency_lock_file_precedence")
	}
	if !maps.Equal(previous.Labels, updated.Labels) {
		fields = append(fields, "labels")
	}
	return fields
}

// roleBindingDetails returns a binding's details, with its previous role when previousRoleID is set.
func roleBindingDetails(roleID, previousRoleID string) *RoleBindingDetails {
	details := &RoleBindingDetails{RoleID: roleID}
	if previousRoleID != "" {
		details.Previous = &RolePrevious{RoleID: previousRoleID}
	}
	return details
}
