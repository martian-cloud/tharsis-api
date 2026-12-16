package audit

import (
	"slices"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

// GroupCreate records a group's creation, in the new group's own namespace.
func GroupCreate(group *models.Group) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:        ActionGroupCreate,
		namespacePath: group.FullPath,
		targets:       []Target{groupTarget(group)},
		details:       &GroupCreateDetails{NamespaceSettings: groupSettings(group)},
		activity: &activityEvent{
			action:     models.ActionCreate,
			targetType: models.TargetGroup,
			targetID:   group.Metadata.ID,
		},
	}
}

// GroupUpdate records a change to a group's settings: the fields that differ between previous and updated, and
// the settings after the update.
func GroupUpdate(previous, updated *models.Group) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:        ActionGroupUpdate,
		namespacePath: updated.FullPath,
		targets:       []Target{groupTarget(updated)},
		details: &GroupUpdateDetails{
			ChangedFields:     nonNilFields(groupChangedFields(previous, updated)),
			NamespaceSettings: groupSettings(updated),
		},
		activity: &activityEvent{
			action:     models.ActionUpdate,
			targetType: models.TargetGroup,
			targetID:   updated.Metadata.ID,
		},
	}
}

// GroupDelete records a group's delete. It must be written before the delete: a subgroup's is recorded on its
// parent, and a root's goes to the system log, naming the root's closed log, with no activity event.
func GroupDelete(group *models.Group, force bool, closedLogID string) *CreateAuditEventInput {
	input := &CreateAuditEventInput{
		action:  ActionGroupDelete,
		targets: []Target{groupTarget(group)},
		details: &DeleteDetails{Force: force},
	}

	// A root group has no parent whose feed could show its deletion.
	if group.ParentID == "" {
		input.details = &DeleteDetails{Force: force, ClosedLogID: closedLogID}
		input.noActivity = true
		return input
	}

	input.namespacePath = group.GetParentPath()
	input.activity = deleteChildActivity(models.TargetGroup, group.ParentID, models.TargetGroup, group.Metadata.ID, group.Name)
	return input
}

// GroupMigrate records a group's move within its tenant, written after the move. previous is the group as it
// was before the move.
func GroupMigrate(previous, migrated *models.Group) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:        ActionGroupMigrate,
		namespacePath: migrated.FullPath,
		targets:       []Target{groupTarget(migrated)},
		details: &MoveDetails{
			ParentPath: migrated.GetParentPath(),
			ParentID:   migrated.ParentID,
			Previous:   MovePrevious{ParentPath: previous.GetParentPath(), ParentID: previous.ParentID},
		},
		activity: groupMigrateActivity(previous, migrated),
	}
}

// GroupMigratedOut records where a group's history ends in its old tenant's log when it moves to another tenant.
// It is written before the move, on the group's old path; newParent is nil when the group becomes a root.
func GroupMigratedOut(group *models.Group, newParent *models.Group, migrationID string) *CreateAuditEventInput {
	details := &MoveDetails{
		MigrationID: migrationID,
		Previous:    MovePrevious{ParentPath: group.GetParentPath(), ParentID: group.ParentID},
	}
	if newParent != nil {
		details.ParentID = newParent.Metadata.ID
		details.ParentPath = newParent.FullPath
	}

	return &CreateAuditEventInput{
		action:        ActionGroupMigratedOut,
		namespacePath: group.FullPath,
		targets:       []Target{groupTarget(group)},
		details:       details,
	}
}

// GroupMigratedIn records where a group's history begins in its new tenant's log, written after the move.
// previous is the group as it was before the move; migrationID is the one its group.migrated_out names.
func GroupMigratedIn(previous, migrated *models.Group, migrationID string) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:        ActionGroupMigratedIn,
		namespacePath: migrated.FullPath,
		targets:       []Target{groupTarget(migrated)},
		details: &MoveDetails{
			MigrationID: migrationID,
			ParentPath:  migrated.GetParentPath(),
			ParentID:    migrated.ParentID,
			Previous:    MovePrevious{ParentPath: previous.GetParentPath(), ParentID: previous.ParentID},
		},
		activity: groupMigrateActivity(previous, migrated),
	}
}

// groupSettings returns the settings a group sets for itself.
func groupSettings(group *models.Group) NamespaceSettings {
	return namespaceSettings(group.RunnerTags, group.EnableDriftDetection, group.EnableProviderMirror,
		group.DependencyLockFilePrecedence, group.OutputVisibility)
}

func groupTarget(group *models.Group) Target {
	return Target{
		Type:      trn.TypeGroup,
		ID:        group.Metadata.ID,
		Name:      group.Name,
		GroupPath: group.GetParentPath(),
	}
}

func groupMigrateActivity(previous, migrated *models.Group) *activityEvent {
	return &activityEvent{
		action:     models.ActionMigrate,
		targetType: models.TargetGroup,
		targetID:   migrated.Metadata.ID,
		payload:    &models.ActivityEventMigrateGroupPayload{PreviousGroupPath: previous.FullPath},
	}
}

// groupChangedFields returns the settings UpdateGroup writes that differ between previous and updated.
func groupChangedFields(previous, updated *models.Group) []string {
	var fields []string
	if previous.Description != updated.Description {
		fields = append(fields, "description")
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
	return fields
}

// namespaceSettingEqual reports whether two optional settings are equal, nil meaning inherited.
func namespaceSettingEqual[T comparable](a, b *T) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// namespaceRunnerTagsEqual reports whether two runner tag settings are equal, nil meaning inherited.
func namespaceRunnerTagsEqual(a, b []string) bool {
	return (a == nil) == (b == nil) && slices.Equal(a, b)
}
