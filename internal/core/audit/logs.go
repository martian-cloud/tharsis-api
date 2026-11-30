package audit

import (
	"context"
	"time"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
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

// CloseRootLog closes a root group's open log. It runs in the transaction that deletes the root or moves it
// under another group. Events already in flight for the root are still sequenced into the closed log.
//
// TODO(audit part 2+): write log.closed (reason tenant_deleted or root_demoted) to the closed log here, and
// group.delete to the system log for a deleted root.
func CloseRootLog(ctx context.Context, dbClient *db.Client, rootGroupID string) error {
	ctx, span := tracer.Start(ctx, "audit.CloseRootLog")
	defer span.End()

	if err := dbClient.AuditLogs.CloseAuditLog(ctx, rootGroupID); err != nil {
		return errors.Wrap(err, "failed to close audit log for root group", errors.WithSpan(span))
	}

	return nil
}
