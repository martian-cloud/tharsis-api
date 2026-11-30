package audit

import (
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/activity"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
)

// MemberType is the kind of principal a namespace membership grants a role to.
type MemberType string

// MemberType values.
const (
	MemberTypeUser           MemberType = "user"
	MemberTypeServiceAccount MemberType = "service_account"
	MemberTypeTeam           MemberType = "team"
)

// MembershipUpdateDetails is the membership.update details schema.
type MembershipUpdateDetails struct {
	MemberType     MemberType `json:"member_type"`
	MemberID       string     `json:"member_id"`
	PreviousRoleID string     `json:"previous_role_id"`
	RoleID         string     `json:"role_id"`
}

// NamespaceMembershipUpdate records a change to the role a namespace membership grants. The member is recorded
// by opaque ID, so the event still says who it was about after the membership is deleted.
func NamespaceMembershipUpdate(membership *models.NamespaceMembership, previousRole, role *models.Role) *CreateAuditEventInput {
	memberType, memberID := membershipMember(membership)

	return &CreateAuditEventInput{
		action:        ActionNamespaceMembershipUpdate,
		namespacePath: membership.Namespace.Path,
		targets:       []Target{{Type: TargetTypeNamespaceMembership, ID: membership.Metadata.ID}},
		details: &MembershipUpdateDetails{
			MemberType:     memberType,
			MemberID:       memberID,
			PreviousRoleID: previousRole.Metadata.ID,
			RoleID:         role.Metadata.ID,
		},
		// The activity payload keeps role names, which the feed displays. The audit event records role IDs,
		// since names are mutable.
		activity: &activity.CreateActivityEventInput{
			NamespacePath: &membership.Namespace.Path,
			Action:        models.ActionUpdate,
			TargetType:    models.TargetNamespaceMembership,
			TargetID:      membership.Metadata.ID,
			Payload: &models.ActivityEventUpdateNamespaceMembershipPayload{
				PrevRole: previousRole.Name,
				NewRole:  role.Name,
			},
		},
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
