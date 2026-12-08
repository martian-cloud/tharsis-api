package audit

import (
	"strings"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

// GPGKeyCreate records a GPG key being added to the group at groupPath.
func GPGKeyCreate(key *models.GPGKey, groupPath string) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:        ActionGPGKeyCreate,
		namespacePath: groupPath,
		targets:       []Target{gpgKeyTarget(key, groupPath)},
		details:       gpgKeyDetails(key),
		activity: &activityEvent{
			action:     models.ActionCreate,
			targetType: models.TargetGPGKey,
			targetID:   key.Metadata.ID,
		},
	}
}

// GPGKeyDelete records a GPG key being deleted from the group at groupPath.
func GPGKeyDelete(key *models.GPGKey, groupPath string) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:        ActionGPGKeyDelete,
		namespacePath: groupPath,
		targets:       []Target{gpgKeyTarget(key, groupPath)},
		details:       gpgKeyDetails(key),
		activity: deleteChildActivity(models.TargetGroup, key.GroupID,
			models.TargetGPGKey, key.Metadata.ID, key.GetHexGPGKeyID()),
	}
}

func gpgKeyTarget(key *models.GPGKey, groupPath string) Target {
	return Target{Type: trn.TypeGPGKey, ID: key.Metadata.ID, Name: key.GetHexGPGKeyID(), GroupPath: groupPath}
}

func gpgKeyDetails(key *models.GPGKey) *GPGKeyDetails {
	// The schema requires upper-case hex.
	return &GPGKeyDetails{Fingerprint: strings.ToUpper(key.Fingerprint), GPGKeyID: key.GetHexGPGKeyID()}
}
