package audit

import (
	"context"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/sign"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

// AsymSigningKeyStatusChange records a JWT or audit checkpoint key's move from previousStatus to its status.
// previousStatus is empty for the key's creation.
func AsymSigningKeyStatusChange(key *models.AsymSigningKey, previousStatus models.AsymSigningKeyStatus) *CreateAuditEventInput {
	usage := key.KeyUsage
	if usage == "" {
		// An empty usage is stored as jws.
		usage = models.AsymSigningKeyUsageJWS
	}

	details := &SigningKeyStatusChangeDetails{
		KeyUsage:   string(usage),
		Status:     string(key.Status),
		PubKeyID:   truncate(key.PubKeyID, 512),
		PluginType: truncate(key.PluginType, 64),
	}
	if previousStatus != "" {
		details.Previous = &StatusPrevious{Status: string(previousStatus)}
	}

	return &CreateAuditEventInput{
		action:  ActionAsymSigningKeyStatusChange,
		targets: []Target{{Type: trn.TypeAsymSigningKey, ID: key.Metadata.ID}},
		details: details,
	}
}

// SigningKeyStatusRecorder returns the hook the signing key managers call in the transaction of each key status
// change; core/sign can't import this package. Startup and background passes have no caller, so their changes
// are recorded as the system's.
func SigningKeyStatusRecorder(dbClient *db.Client) sign.KeyStatusChangeRecorder {
	return func(ctx context.Context, key *models.AsymSigningKey, previousStatus models.AsymSigningKeyStatus) error {
		if auth.GetCaller(ctx) == nil {
			ctx = auth.WithCaller(ctx, &auth.SystemCaller{})
		}
		return CreateAuditEvent(ctx, dbClient, AsymSigningKeyStatusChange(key, previousStatus))
	}
}
