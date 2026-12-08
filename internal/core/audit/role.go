package audit

import (
	"slices"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

// RoleCreate records a role's creation with the permissions it grants.
func RoleCreate(role *models.Role) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:  ActionRoleCreate,
		targets: []Target{roleTarget(role)},
		details: &RoleDetails{Permissions: permissionStrings(role.GetPermissions())},
		activity: &activityEvent{
			action:     models.ActionCreate,
			targetType: models.TargetRole,
			targetID:   role.Metadata.ID,
		},
	}
}

// RoleUpdate records an update to a role: the fields that changed from previous, and the permissions it added
// and removed.
func RoleUpdate(previous, role *models.Role) *CreateAuditEventInput {
	before := permissionStrings(previous.GetPermissions())
	after := permissionStrings(role.GetPermissions())

	details := &RoleUpdateDetails{
		PermissionsAdded:   permissionsMissing(after, before),
		PermissionsRemoved: permissionsMissing(before, after),
	}

	if previous.Name != role.Name {
		details.ChangedFields = append(details.ChangedFields, "name")
	}
	if previous.Description != role.Description {
		details.ChangedFields = append(details.ChangedFields, "description")
	}
	if len(details.PermissionsAdded) > 0 || len(details.PermissionsRemoved) > 0 {
		details.ChangedFields = append(details.ChangedFields, "permissions")
	}

	return &CreateAuditEventInput{
		action:  ActionRoleUpdate,
		targets: []Target{roleTarget(role)},
		details: details,
		activity: &activityEvent{
			action:     models.ActionUpdate,
			targetType: models.TargetRole,
			targetID:   role.Metadata.ID,
		},
	}
}

// RoleDelete records a role's deletion; force deletes its deletedMemberships namespace memberships with it, which
// write no events of their own. Today's activity feed has no item for it.
func RoleDelete(role *models.Role, force bool, deletedMemberships int) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:  ActionRoleDelete,
		targets: []Target{roleTarget(role)},
		details: &DeleteDetails{Force: force, DeletedMembershipCount: deletedMemberships},
	}
}

// roleTarget is a role as a target, named so it stays identifiable after it is deleted.
func roleTarget(role *models.Role) Target {
	return Target{Type: trn.TypeRole, ID: role.Metadata.ID, Name: role.Name}
}

// permissionStrings returns the distinct permissions as sorted resource_type:action strings, never nil, since
// the role schema requires the list.
func permissionStrings(permissions []models.Permission) []string {
	result := make([]string, 0, len(permissions))
	for _, permission := range permissions {
		result = append(result, permission.String())
	}
	slices.Sort(result)
	return slices.Compact(result)
}

// permissionsMissing returns the permissions in a that aren't in b, or nil for none.
func permissionsMissing(a, b []string) []string {
	var missing []string
	for _, permission := range a {
		if !slices.Contains(b, permission) {
			missing = append(missing, permission)
		}
	}
	return missing
}
