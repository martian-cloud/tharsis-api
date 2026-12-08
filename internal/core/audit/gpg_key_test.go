package audit_test

import (
	"testing"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

const (
	gpgKeyTestKeyID   = "0193a1b2-0000-7000-8000-0000000003a1"
	gpgKeyTestGroupID = "0193a1b2-0000-7000-8000-0000000003a2"
)

func TestGPGKeyConstructors(t *testing.T) {
	key := &models.GPGKey{
		Metadata: models.ResourceMetadata{ID: gpgKeyTestKeyID},
		GroupID:  gpgKeyTestGroupID,
		// Upper-cased, as the schema requires.
		Fingerprint: "c48f7f19b14e59433df9402341f57ab6741f92f1",
		GPGKeyID:    0x41F57AB6741F92F1,
	}

	keyTarget := audit.Target{Type: trn.TypeGPGKey, ID: gpgKeyTestKeyID, Name: "41F57AB6741F92F1", GroupPath: "acme/team"}
	details := `{"fingerprint":"C48F7F19B14E59433DF9402341F57AB6741F92F1","gpg_key_id":"41F57AB6741F92F1"}`

	tests := []vcsTestCase{
		{
			name:      "create a key",
			input:     audit.GPGKeyCreate(key, "acme/team"),
			action:    audit.ActionGPGKeyCreate,
			namespace: "acme/team",
			targets:   []audit.Target{keyTarget},
			details:   details,
			activity:  &vcsTestActivity{action: models.ActionCreate, targetType: models.TargetGPGKey, targetID: gpgKeyTestKeyID},
		},
		{
			name:      "delete a key",
			input:     audit.GPGKeyDelete(key, "acme/team"),
			action:    audit.ActionGPGKeyDelete,
			namespace: "acme/team",
			targets:   []audit.Target{keyTarget},
			details:   details,
			activity: &vcsTestActivity{
				action:     models.ActionDeleteChildResource,
				targetType: models.TargetGroup,
				targetID:   gpgKeyTestGroupID,
				payload:    `{"name":"41F57AB6741F92F1","id":"` + gpgKeyTestKeyID + `","type":"GPG_KEY"}`,
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			vcsTestRun(t, test)
		})
	}
}
