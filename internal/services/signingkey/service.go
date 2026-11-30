// Package signingkey provides admin operations on the API's asymmetric signing keys.
package signingkey

import (
	"context"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/sign"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
)

// RotateSigningKeyInput is the input for rotating a signing key.
type RotateSigningKeyInput struct {
	// KeyUsage selects the key to rotate: the JWT signing key or the audit checkpoint key.
	KeyUsage models.AsymSigningKeyUsage
}

// Service implements signing key operations.
type Service interface {
	// RotateSigningKey replaces the active key of a usage with a new key at once and returns the new key. Only
	// admins with admin mode activated may call it.
	RotateSigningKey(ctx context.Context, input *RotateSigningKeyInput) (*models.AsymSigningKey, error)
}

type service struct {
	logger         logger.Logger
	jwtKeys        sign.JWTKeyManager
	checkpointKeys sign.CheckpointKeyManager
}

// NewService creates an instance of Service.
func NewService(logger logger.Logger, jwtKeys sign.JWTKeyManager, checkpointKeys sign.CheckpointKeyManager) Service {
	return &service{logger: logger, jwtKeys: jwtKeys, checkpointKeys: checkpointKeys}
}

func (s *service) RotateSigningKey(ctx context.Context, input *RotateSigningKeyInput) (*models.AsymSigningKey, error) {
	ctx, span := tracer.Start(ctx, "svc.RotateSigningKey")
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	userCaller, ok := caller.(*auth.UserCaller)
	if !ok || !userCaller.IsAdminModeActivated(ctx) {
		return nil, errors.New("only admins with admin mode activated can rotate signing keys", errors.WithErrorCode(errors.EForbidden), errors.WithSpan(span))
	}

	var rotate func(context.Context) (*models.AsymSigningKey, error)
	switch input.KeyUsage {
	case models.AsymSigningKeyUsageJWS:
		rotate = s.jwtKeys.RotateKey
	case models.AsymSigningKeyUsageAuditCheckpoint:
		rotate = s.checkpointKeys.RotateKey
	default:
		return nil, errors.New("invalid signing key usage %q", input.KeyUsage, errors.WithErrorCode(errors.EInvalid), errors.WithSpan(span))
	}

	key, err := rotate(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to rotate %s signing key", input.KeyUsage, errors.WithSpan(span))
	}

	s.logger.WithContextFields(ctx).Infof("%s rotated the %s signing key; the new key is %q", caller.GetSubject(), input.KeyUsage, key.Metadata.ID)

	return key, nil
}
