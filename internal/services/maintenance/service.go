// Package maintenance contains the service for enabling/disabling maintenance mode
package maintenance

import (
	"context"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
)

// Service is the interface for the maintenance service
type Service interface {
	GetMaintenanceMode(ctx context.Context) (*models.MaintenanceMode, error)
	EnableMaintenanceMode(ctx context.Context) (*models.MaintenanceMode, error)
	DisableMaintenanceMode(ctx context.Context) error
}

type service struct {
	logger   logger.Logger
	dbClient *db.Client
}

// NewService creates a new maintenance service
func NewService(logger logger.Logger, dbClient *db.Client) Service {
	return &service{
		logger:   logger,
		dbClient: dbClient,
	}
}

func (s *service) GetMaintenanceMode(ctx context.Context) (*models.MaintenanceMode, error) {
	ctx, span := tracer.Start(ctx, "svc.GetMaintenanceMode")
	defer span.End()

	if _, err := auth.AuthorizeCaller(ctx); err != nil {
		return nil, err
	}

	maintenanceMode, err := s.dbClient.MaintenanceModes.GetMaintenanceMode(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get maintenance mode", errors.WithSpan(span))
	}

	if maintenanceMode == nil {
		return nil, errors.New("maintenance mode is not enabled", errors.WithErrorCode(errors.ENotFound))
	}

	return maintenanceMode, nil
}

func (s *service) EnableMaintenanceMode(ctx context.Context) (*models.MaintenanceMode, error) {
	ctx, span := tracer.Start(ctx, "svc.EnableMaintenanceMode")
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	if !caller.IsAdminModeActivated(ctx) {
		return nil, errors.New("only admins with admin mode activated can enable maintenance mode", errors.WithErrorCode(errors.EForbidden), errors.WithSpan(span))
	}

	toCreate := &models.MaintenanceMode{
		CreatedBy: caller.GetActor(),
	}

	txContext, err := s.dbClient.Transactions.BeginTx(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin DB transaction", errors.WithSpan(span))
	}

	defer func() {
		if txErr := s.dbClient.Transactions.RollbackTx(txContext); txErr != nil {
			s.logger.WithContextFields(ctx).Errorf("failed to rollback tx for service layer EnableMaintenanceMode: %v", txErr)
		}
	}()

	created, err := s.dbClient.MaintenanceModes.CreateMaintenanceMode(txContext, toCreate)
	if err != nil {
		return nil, errors.Wrap(err, "failed to create maintenance mode", errors.WithSpan(span))
	}

	if err = audit.CreateAuditEvent(txContext, s.dbClient, audit.MaintenanceModeEnable(created)); err != nil {
		return nil, errors.Wrap(err, "failed to create audit event", errors.WithSpan(span))
	}

	if err = s.dbClient.Transactions.CommitTx(txContext); err != nil {
		return nil, errors.Wrap(err, "failed to commit DB transaction", errors.WithSpan(span))
	}

	return created, nil
}

func (s *service) DisableMaintenanceMode(ctx context.Context) error {
	ctx, span := tracer.Start(ctx, "svc.DisableMaintenanceMode")
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return err
	}

	if !caller.IsAdminModeActivated(ctx) {
		return errors.New("only admins with admin mode activated can perform this operation", errors.WithErrorCode(errors.EForbidden), errors.WithSpan(span))
	}

	maintenanceMode, err := s.dbClient.MaintenanceModes.GetMaintenanceMode(ctx)
	if err != nil {
		return errors.Wrap(err, "failed to get maintenance mode", errors.WithSpan(span))
	}

	if maintenanceMode == nil {
		return errors.New("maintenance mode is not enabled", errors.WithErrorCode(errors.EInvalid), errors.WithSpan(span))
	}

	txContext, err := s.dbClient.Transactions.BeginTx(ctx)
	if err != nil {
		return errors.Wrap(err, "failed to begin DB transaction", errors.WithSpan(span))
	}

	defer func() {
		if txErr := s.dbClient.Transactions.RollbackTx(txContext); txErr != nil {
			s.logger.WithContextFields(ctx).Errorf("failed to rollback tx for service layer DisableMaintenanceMode: %v", txErr)
		}
	}()

	if err = s.dbClient.MaintenanceModes.DeleteMaintenanceMode(txContext, maintenanceMode); err != nil {
		return errors.Wrap(err, "failed to delete maintenance mode", errors.WithSpan(span))
	}

	if err = audit.CreateAuditEvent(txContext, s.dbClient, audit.MaintenanceModeDisable(maintenanceMode)); err != nil {
		return errors.Wrap(err, "failed to create audit event", errors.WithSpan(span))
	}

	if err = s.dbClient.Transactions.CommitTx(txContext); err != nil {
		return errors.Wrap(err, "failed to commit DB transaction", errors.WithSpan(span))
	}

	return nil
}
