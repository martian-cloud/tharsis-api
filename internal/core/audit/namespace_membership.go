package audit

import (
	"slices"
	"strings"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

// MemberType is the kind of principal a namespace membership grants a role to.
type MemberType string

// MemberType values.
const (
	MemberTypeUser           MemberType = "user"
	MemberTypeServiceAccount MemberType = "service_account"
	MemberTypeTeam           MemberType = "team"
)

// NamespaceMembershipUpdate records a change to the role a namespace membership grants. The member is recorded
// by opaque ID, so the event still says who it was about after the membership is deleted.
func NamespaceMembershipUpdate(membership *models.NamespaceMembership, previousRole, role *models.Role) *CreateAuditEventInput {
	memberType, memberID := membershipMember(membership)
	namespaceTarget, _ := membershipNamespace(membership)
	targets := membershipTargets(membership, namespaceTarget)
	if namespaceTarget.Type == "" {
		// Unlike create and delete, update didn't always record the namespace, so a membership without one is
		// still recorded rather than rejected.
		targets = slices.Delete(targets, 1, 2)
	}

	return &CreateAuditEventInput{
		action:        ActionNamespaceMembershipUpdate,
		namespacePath: membership.Namespace.Path,
		targets:       targets,
		details: &MembershipDetails{
			MemberType: memberType,
			MemberID:   memberID,
			RoleID:     role.Metadata.ID,
			Previous:   &RolePrevious{RoleID: previousRole.Metadata.ID},
		},
		// The activity payload keeps role names, which the feed displays. The audit event records role IDs,
		// since names are mutable.
		activity: &activityEvent{
			action:     models.ActionUpdate,
			targetType: models.TargetNamespaceMembership,
			targetID:   membership.Metadata.ID,
			payload: &models.ActivityEventUpdateNamespaceMembershipPayload{
				PrevRole: previousRole.Name,
				NewRole:  role.Name,
			},
		},
	}
}

// NamespaceMembershipCreate records a membership granting role in a group or workspace. The activity payload keeps
// the role name the feed displays.
func NamespaceMembershipCreate(membership *models.NamespaceMembership, role *models.Role) *CreateAuditEventInput {
	memberType, memberID := membershipMember(membership)
	namespaceTarget, activityTargetType := membershipNamespace(membership)

	return &CreateAuditEventInput{
		action:        ActionNamespaceMembershipCreate,
		namespacePath: membership.Namespace.Path,
		targets:       membershipTargets(membership, namespaceTarget),
		details: &MembershipDetails{
			MemberType: memberType,
			MemberID:   memberID,
			RoleID:     membership.RoleID,
		},
		activity: &activityEvent{
			action:     models.ActionCreateMembership,
			targetType: activityTargetType,
			targetID:   namespaceTarget.ID,
			payload: &models.ActivityEventCreateNamespaceMembershipPayload{
				UserID:           membership.UserID,
				ServiceAccountID: membership.ServiceAccountID,
				TeamID:           membership.TeamID,
				Role:             role.Name,
			},
		},
	}
}

// NamespaceMembershipDelete records a membership's removal from its group or workspace, with the role it granted.
func NamespaceMembershipDelete(membership *models.NamespaceMembership) *CreateAuditEventInput {
	memberType, memberID := membershipMember(membership)
	namespaceTarget, activityTargetType := membershipNamespace(membership)

	return &CreateAuditEventInput{
		action:        ActionNamespaceMembershipDelete,
		namespacePath: membership.Namespace.Path,
		targets:       membershipTargets(membership, namespaceTarget),
		details: &MembershipDetails{
			MemberType: memberType,
			MemberID:   memberID,
			RoleID:     membership.RoleID,
		},
		activity: &activityEvent{
			action:     models.ActionRemoveMembership,
			targetType: activityTargetType,
			targetID:   namespaceTarget.ID,
			payload: &models.ActivityEventRemoveNamespaceMembershipPayload{
				UserID:           membership.UserID,
				ServiceAccountID: membership.ServiceAccountID,
				TeamID:           membership.TeamID,
			},
		},
	}
}

// membershipTargets are the membership, its group or workspace, and its member, so the member's history shows its
// grants. The member is recorded by ID only: a user's name is personal data.
func membershipTargets(membership *models.NamespaceMembership, namespaceTarget Target) []Target {
	targets := []Target{{Type: trn.TypeNamespaceMembership, ID: membership.Metadata.ID}, namespaceTarget}
	memberType, memberID := membershipMember(membership)
	switch memberType {
	case MemberTypeUser:
		targets = append(targets, Target{Type: trn.TypeUser, ID: memberID})
	case MemberTypeServiceAccount:
		targets = append(targets, Target{Type: trn.TypeServiceAccount, ID: memberID})
	case MemberTypeTeam:
		targets = append(targets, Target{Type: trn.TypeTeam, ID: memberID})
	}
	return targets
}

// membershipNamespace returns the group or workspace a membership is in, as a target and as the activity target
// type. A membership with neither returns an empty target, which CreateAuditEvent rejects.
func membershipNamespace(membership *models.NamespaceMembership) (Target, models.ActivityEventTargetType) {
	namespace := membership.Namespace
	target := Target{Name: namespace.Path}
	if i := strings.LastIndex(namespace.Path, "/"); i >= 0 {
		target.Name, target.GroupPath = namespace.Path[i+1:], namespace.Path[:i]
	}

	switch {
	case namespace.GroupID != nil && *namespace.GroupID != "":
		target.Type, target.ID = trn.TypeGroup, *namespace.GroupID
		return target, models.TargetGroup
	case namespace.WorkspaceID != nil && *namespace.WorkspaceID != "":
		target.Type, target.ID = trn.TypeWorkspace, *namespace.WorkspaceID
		return target, models.TargetWorkspace
	default:
		return Target{}, ""
	}
}

// membershipMember returns the type and ID of the principal a membership is for. An invalid membership
// returns an empty type, which the details schema rejects.
func membershipMember(membership *models.NamespaceMembership) (MemberType, string) {
	switch {
	case membership.UserID != nil:
		return MemberTypeUser, *membership.UserID
	case membership.ServiceAccountID != nil:
		return MemberTypeServiceAccount, *membership.ServiceAccountID
	case membership.TeamID != nil:
		return MemberTypeTeam, *membership.TeamID
	default:
		return "", ""
	}
}
