package audit

import (
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

// VariableNamespace is the group or workspace a variable is in. Exactly one of Group and Workspace is set.
type VariableNamespace struct {
	Group     *models.Group
	Workspace *models.Workspace
}

// path returns the namespace's full path.
func (n VariableNamespace) path() string {
	if n.Group != nil {
		return n.Group.FullPath
	}
	if n.Workspace != nil {
		return n.Workspace.FullPath
	}
	return ""
}

// target returns the namespace as an audit target and as an activity target. A namespace with neither set
// gives an empty target, which CreateAuditEvent rejects.
func (n VariableNamespace) target() (Target, models.ActivityEventTargetType) {
	switch {
	case n.Group != nil:
		return groupTarget(n.Group), models.TargetGroup
	case n.Workspace != nil:
		return workspaceTarget(n.Workspace), models.TargetWorkspace
	default:
		return Target{}, ""
	}
}

// VariableCreate records a variable being created. The key is the target's name; the value is never recorded.
func VariableCreate(variable *models.Variable) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:        ActionVariableCreate,
		namespacePath: variable.NamespacePath,
		targets:       variableTargets(variable),
		details: &VariableDetails{
			Category:  string(variable.Category),
			Sensitive: variable.Sensitive,
			HCL:       variable.Hcl,
		},
		activity: &activityEvent{
			action:     models.ActionCreate,
			targetType: models.TargetVariable,
			targetID:   variable.Metadata.ID,
		},
	}
}

// VariableUpdate records a change to a variable from previous, naming the fields that changed, never their values.
func VariableUpdate(previous, variable *models.Variable) *CreateAuditEventInput {
	changedFields := []string{}
	if previous.Key != variable.Key {
		changedFields = append(changedFields, "key")
	}
	// A sensitive variable's secret is rewritten on every update without being compared, so it always counts.
	if variable.Sensitive || previous.Value == nil || variable.Value == nil || *previous.Value != *variable.Value {
		changedFields = append(changedFields, "value")
	}
	if previous.Hcl != variable.Hcl {
		changedFields = append(changedFields, "hcl")
	}

	return &CreateAuditEventInput{
		action:        ActionVariableUpdate,
		namespacePath: variable.NamespacePath,
		targets:       variableTargets(variable),
		details: &VariableUpdateDetails{
			ChangedFields: changedFields,
			Sensitive:     variable.Sensitive,
		},
		activity: &activityEvent{
			action:     models.ActionUpdate,
			targetType: models.TargetVariable,
			targetID:   variable.Metadata.ID,
		},
	}
}

// VariableDelete records a variable being deleted from namespace, whose feed shows the deletion.
func VariableDelete(variable *models.Variable, namespace VariableNamespace) *CreateAuditEventInput {
	parent, parentType := namespace.target()

	return &CreateAuditEventInput{
		action:        ActionVariableDelete,
		namespacePath: variable.NamespacePath,
		targets:       variableTargets(variable),
		details:       &DeleteDetails{},
		activity:      deleteChildActivity(parentType, parent.ID, models.TargetVariable, variable.Metadata.ID, variable.Key),
	}
}

// VariableSet records the variables of one category in namespace being replaced, by the number of variables
// created, updated and deleted.
func VariableSet(
	namespace VariableNamespace,
	category models.VariableCategory,
	createdCount, updatedCount, deletedCount int,
) *CreateAuditEventInput {
	target, targetType := namespace.target()

	return &CreateAuditEventInput{
		action:        ActionVariableSet,
		namespacePath: namespace.path(),
		targets:       []Target{target},
		details: &VariableSetDetails{
			Category:     string(category),
			CreatedCount: createdCount,
			UpdatedCount: updatedCount,
			DeletedCount: deletedCount,
		},
		activity: &activityEvent{
			action:     models.ActionSetVariables,
			targetType: targetType,
			targetID:   target.ID,
		},
	}
}

// maxVariableTargetName is the target name's schema limit. Variable keys are unbounded, so a longer key is
// truncated rather than failing the action.
const maxVariableTargetName = 256

func variableTargets(variable *models.Variable) []Target {
	return []Target{{Type: trn.TypeVariable, ID: variable.Metadata.ID, Name: truncate(variable.Key, maxVariableTargetName)}}
}
