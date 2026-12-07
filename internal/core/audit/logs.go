package audit

import (
	"context"
	"time"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

// CheckpointInterval is the shortest time between two checkpoints of one log. A log is integrated only once its
// last checkpoint is at least this old, which bounds signing to one KMS call per active log per interval and is
// the window before an event is covered by a checkpoint. The proof API uses it to estimate when a pending event
// will be published.
const CheckpointInterval = 10 * time.Minute

// OpenRootLog creates the log for a new root group. It runs in the transaction that makes the group a root:
// root group creation, or a migration that moves a subgroup to the top level. A root that was demoted and is
// promoted again gets a new log; its closed log is untouched.
func OpenRootLog(ctx context.Context, dbClient *db.Client, rootGroupID string) error {
	ctx, span := tracer.Start(ctx, "audit.OpenRootLog")
	defer span.End()

	if _, err := dbClient.AuditLogs.CreateAuditLog(ctx, rootGroupID); err != nil {
		return errors.Wrap(err, "failed to create audit log for root group", errors.WithSpan(span))
	}

	return nil
}

// CloseRootLog closes a root group's open log, after writing audit_log.closed so the log explains its own ending.
// Call it in the root's delete or demotion transaction; migrationID is set only for root_demoted.
func CloseRootLog(
	ctx context.Context,
	dbClient *db.Client,
	root *models.Group,
	reason LogClosedReason,
	migrationID string,
) (*models.AuditLog, error) {
	ctx, span := tracer.Start(ctx, "audit.CloseRootLog")
	defer span.End()

	if root.ParentID != "" {
		return nil, errors.New("group %s is not a root group", root.Metadata.ID, errors.WithSpan(span))
	}

	log, err := dbClient.AuditLogs.GetAuditLogForRoot(ctx, &root.Metadata.ID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get audit log for root group", errors.WithSpan(span))
	}

	if log == nil || log.ClosedAt != nil {
		return nil, errors.New("root group %s has no open audit log", root.Metadata.ID, errors.WithSpan(span))
	}

	if err = CreateAuditEvent(ctx, dbClient, &CreateAuditEventInput{
		action:        ActionAuditLogClosed,
		namespacePath: root.FullPath,
		targets:       []Target{{Type: trn.TypeAuditLog, ID: log.Metadata.ID}},
		details:       &LogClosedDetails{Reason: reason, MigrationID: migrationID},
	}); err != nil {
		return nil, errors.Wrap(err, "failed to create audit event", errors.WithSpan(span))
	}

	if err = dbClient.AuditLogs.CloseAuditLog(ctx, root.Metadata.ID); err != nil {
		return nil, errors.Wrap(err, "failed to close audit log for root group", errors.WithSpan(span))
	}

	return log, nil
}
