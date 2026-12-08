package audit_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit/audittest"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

const signingKeyTestKeyID = "0193a1b2-0000-7000-8000-0000000003d1"

func signingKeyTestKey(usage models.AsymSigningKeyUsage, status models.AsymSigningKeyStatus) *models.AsymSigningKey {
	return &models.AsymSigningKey{Metadata: models.ResourceMetadata{ID: signingKeyTestKeyID}, KeyUsage: usage, Status: status}
}

func TestAsymSigningKeyStatusChange(t *testing.T) {
	target := []audit.Target{{Type: trn.TypeAsymSigningKey, ID: signingKeyTestKeyID}}

	activated := signingKeyTestKey(models.AsymSigningKeyUsageJWS, models.AsymSigningKeyStatusActive)
	activated.PubKeyID, activated.PluginType = "kid-1", "awskms"

	tests := []platformTestCase{
		{
			name: "creation has no previous status",
			input: audit.AsymSigningKeyStatusChange(
				signingKeyTestKey(models.AsymSigningKeyUsageJWS, models.AsymSigningKeyStatusCreating), ""),
			details: `{"key_usage":"jws","status":"creating"}`,
		},
		{
			name: "activation",
			input: audit.AsymSigningKeyStatusChange(
				signingKeyTestKey(models.AsymSigningKeyUsageAuditCheckpoint, models.AsymSigningKeyStatusActive),
				models.AsymSigningKeyStatusCreating),
			details: `{"key_usage":"audit_checkpoint","status":"active","previous":{"status":"creating"}}`,
		},
		{
			name:  "activation records the key's ID and plugin",
			input: audit.AsymSigningKeyStatusChange(activated, models.AsymSigningKeyStatusCreating),
			details: `{"key_usage":"jws","status":"active","previous":{"status":"creating"},` +
				`"pub_key_id":"kid-1","plugin_type":"awskms"}`,
		},
		{
			name: "rotation out",
			input: audit.AsymSigningKeyStatusChange(
				signingKeyTestKey(models.AsymSigningKeyUsageJWS, models.AsymSigningKeyStatusDecommissioning),
				models.AsymSigningKeyStatusActive),
			details: `{"key_usage":"jws","status":"decommissioning","previous":{"status":"active"}}`,
		},
		{
			name: "retirement",
			input: audit.AsymSigningKeyStatusChange(
				signingKeyTestKey(models.AsymSigningKeyUsageAuditCheckpoint, models.AsymSigningKeyStatusDecommissioned),
				models.AsymSigningKeyStatusDecommissioning),
			details: `{"key_usage":"audit_checkpoint","status":"decommissioned","previous":{"status":"decommissioning"}}`,
		},
		{
			name: "an empty usage is jws",
			input: audit.AsymSigningKeyStatusChange(
				signingKeyTestKey("", models.AsymSigningKeyStatusDecommissioning), models.AsymSigningKeyStatusActive),
			details: `{"key_usage":"jws","status":"decommissioning","previous":{"status":"active"}}`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			test.action = audit.ActionAsymSigningKeyStatusChange
			test.targets = target
			platformTestRun(t, test)
		})
	}
}

func TestSigningKeyStatusRecorder(t *testing.T) {
	key := signingKeyTestKey(models.AsymSigningKeyUsageJWS, models.AsymSigningKeyStatusDecommissioned)

	t.Run("a change with no caller is the system's", func(t *testing.T) {
		dbClient := db.Client{}
		recorder := audittest.Stub(t, &dbClient)

		require.NoError(t, audit.SigningKeyStatusRecorder(&dbClient)(context.Background(), key, models.AsymSigningKeyStatusDecommissioning))

		require.Equal(t, []audit.Action{audit.ActionAsymSigningKeyStatusChange}, recorder.Actions())
		assert.Equal(t, audit.ActorTypeSystem, recorder.Event(audit.ActionAsymSigningKeyStatusChange).Actor.Type)
	})

	t.Run("a change requested by a user is the user's", func(t *testing.T) {
		dbClient := db.Client{}
		recorder := audittest.Stub(t, &dbClient)
		caller := auth.NewUserCaller(&models.User{Metadata: models.ResourceMetadata{ID: platformTestUserID}, Username: "admin"},
			nil, nil, nil, nil)

		require.NoError(t, audit.SigningKeyStatusRecorder(&dbClient)(auth.WithCaller(context.Background(), caller), key,
			models.AsymSigningKeyStatusDecommissioning))

		event := recorder.Event(audit.ActionAsymSigningKeyStatusChange)
		require.NotNil(t, event)
		assert.Equal(t, audit.ActorTypeUser, event.Actor.Type)
		assert.Equal(t, platformTestUserID, event.Actor.ID)
	})

	t.Run("a caller that can't be recorded fails the change", func(t *testing.T) {
		dbClient := db.Client{}
		recorder := audittest.Stub(t, &dbClient)

		err := audit.SigningKeyStatusRecorder(&dbClient)(auth.WithCaller(context.Background(), auth.NewMockCaller(t)), key,
			models.AsymSigningKeyStatusDecommissioning)
		assert.Error(t, err)
		assert.Empty(t, recorder.Actions())
	})
}
