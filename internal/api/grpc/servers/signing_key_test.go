package servers

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	pb "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/protos/gen"
)

func TestSigningKeyUsageFromPB(t *testing.T) {
	assert.Equal(t, models.AsymSigningKeyUsageJWS,
		enumFromPB[models.AsymSigningKeyUsage](pb.SigningKeyUsage_SIGNING_KEY_USAGE_JWS, pbSigningKeyUsagePrefix))
	assert.Equal(t, models.AsymSigningKeyUsageAuditCheckpoint,
		enumFromPB[models.AsymSigningKeyUsage](pb.SigningKeyUsage_SIGNING_KEY_USAGE_AUDIT_CHECKPOINT, pbSigningKeyUsagePrefix))
	// The service rejects anything else as an invalid usage.
	assert.Equal(t, models.AsymSigningKeyUsage("unspecified"),
		enumFromPB[models.AsymSigningKeyUsage](pb.SigningKeyUsage_SIGNING_KEY_USAGE_UNSPECIFIED, pbSigningKeyUsagePrefix))
}

func TestToPBSigningKey(t *testing.T) {
	now := time.Now().UTC()
	key := &models.AsymSigningKey{
		Metadata:    models.ResourceMetadata{ID: "key-1", CreationTimestamp: &now, LastUpdatedTimestamp: &now, Version: 2},
		KeyUsage:    models.AsymSigningKeyUsageAuditCheckpoint,
		Status:      models.AsymSigningKeyStatusActive,
		ActivatedAt: &now,
		PluginData:  []byte("private"),
	}

	result := toPBSigningKey(key)
	assert.Equal(t, key.GetGlobalID(), result.Metadata.Id)
	assert.Equal(t, pb.SigningKeyUsage_SIGNING_KEY_USAGE_AUDIT_CHECKPOINT, result.KeyUsage)
	assert.Equal(t, pb.SigningKeyStatus_SIGNING_KEY_STATUS_ACTIVE, result.Status)
	assert.Equal(t, now, result.ActivatedAt.AsTime())

	key.ActivatedAt = nil
	assert.Nil(t, toPBSigningKey(key).ActivatedAt)
}
