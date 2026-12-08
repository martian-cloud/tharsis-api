package audit

import (
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

// TeamCreate records a team's creation, by an admin or a SCIM client.
func TeamCreate(team *models.Team) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:  ActionTeamCreate,
		targets: []Target{teamTarget(team)},
		activity: &activityEvent{
			action:     models.ActionCreate,
			targetType: models.TargetTeam,
			targetID:   team.Metadata.ID,
		},
	}
}

// TeamUpdate records an update to a team: the fields that changed from previous. Descriptions are free text, so
// only the fact that one changed is recorded.
func TeamUpdate(previous, team *models.Team) *CreateAuditEventInput {
	changedFields := []string{}
	if previous.Name != team.Name {
		changedFields = append(changedFields, "name")
	}
	if previous.Description != team.Description {
		changedFields = append(changedFields, "description")
	}
	if previous.SCIMExternalID != team.SCIMExternalID {
		changedFields = append(changedFields, "scim_external_id")
	}
	if previous.SCIMIDPIssuerURL != team.SCIMIDPIssuerURL {
		changedFields = append(changedFields, "scim_idp_issuer_url")
	}

	return &CreateAuditEventInput{
		action:  ActionTeamUpdate,
		targets: []Target{teamTarget(team)},
		details: &ChangedFieldsDetails{ChangedFields: changedFields},
		activity: &activityEvent{
			action:     models.ActionUpdate,
			targetType: models.TargetTeam,
			targetID:   team.Metadata.ID,
		},
	}
}

// TeamDelete records a team's deletion. Today's activity feed has no item for it.
func TeamDelete(team *models.Team) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:  ActionTeamDelete,
		targets: []Target{teamTarget(team)},
		details: &DeleteDetails{},
	}
}

// TeamMemberAdd records a user being added to a team.
func TeamMemberAdd(team *models.Team, member *models.TeamMember) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:  ActionTeamMemberAdd,
		targets: teamMemberTargets(team, member),
		details: &TeamMemberDetails{UserID: member.UserID, Maintainer: &member.IsMaintainer},
		activity: &activityEvent{
			action:     models.ActionAddMember,
			targetType: models.TargetTeam,
			targetID:   team.Metadata.ID,
			payload: &models.ActivityEventAddTeamMemberPayload{
				UserID:     &member.UserID,
				Maintainer: member.IsMaintainer,
			},
		},
	}
}

// TeamMemberUpdate records an update to a team member's maintainer status, which was previousMaintainer.
func TeamMemberUpdate(team *models.Team, member *models.TeamMember, previousMaintainer bool) *CreateAuditEventInput {
	details := &TeamMemberDetails{UserID: member.UserID, Maintainer: &member.IsMaintainer}
	if previousMaintainer != member.IsMaintainer {
		details.Previous = &TeamMemberPrevious{Maintainer: previousMaintainer}
	}

	return &CreateAuditEventInput{
		action:  ActionTeamMemberUpdate,
		targets: teamMemberTargets(team, member),
		details: details,
		activity: &activityEvent{
			action:     models.ActionUpdateMember,
			targetType: models.TargetTeam,
			targetID:   team.Metadata.ID,
			payload: &models.ActivityEventUpdateTeamMemberPayload{
				UserID:     &member.UserID,
				Maintainer: member.IsMaintainer,
			},
		},
	}
}

// TeamMemberRemove records a user being removed from a team.
func TeamMemberRemove(team *models.Team, member *models.TeamMember) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:  ActionTeamMemberRemove,
		targets: teamMemberTargets(team, member),
		details: &TeamMemberDetails{UserID: member.UserID},
		activity: &activityEvent{
			action:     models.ActionRemoveMember,
			targetType: models.TargetTeam,
			targetID:   team.Metadata.ID,
			payload: &models.ActivityEventRemoveTeamMemberPayload{
				UserID: &member.UserID,
			},
		},
	}
}

// teamTarget is a team as a target, named so it stays identifiable after it is deleted.
func teamTarget(team *models.Team) Target {
	return Target{Type: trn.TypeTeam, ID: team.Metadata.ID, Name: team.Name}
}

// teamMemberTargets are the team and the member's user, which is recorded by ID only.
func teamMemberTargets(team *models.Team, member *models.TeamMember) []Target {
	return []Target{teamTarget(team), {Type: trn.TypeUser, ID: member.UserID}}
}
