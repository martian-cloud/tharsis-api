package db

//go:generate go tool mockery --name AuditLogs --inpackage --case underscore

import (
	"context"
	"slices"
	"time"

	"github.com/doug-martin/goqu/v9"
	"github.com/doug-martin/goqu/v9/exp"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/gid"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

// AuditLogs encapsulates access to the audit_logs table: one row per log, holding the log's database head and
// its log worker lease. Only log workers, the transactions that create or close a root's log, and restore
// recovery write it; request-path writers never read it.
type AuditLogs interface {
	// GetAuditLogByID returns the log with the given ID, or nil if there is none.
	GetAuditLogByID(ctx context.Context, logID string) (*models.AuditLog, error)
	// GetAuditLogsByIDs returns the logs with the given IDs in one query, leaving out IDs with no log.
	GetAuditLogsByIDs(ctx context.Context, logIDs []string) ([]models.AuditLog, error)
	// GetAuditLogByTRN returns the log with the given TRN, or nil if there is none.
	GetAuditLogByTRN(ctx context.Context, trnValue string) (*models.AuditLog, error)
	// GetAuditLogForRoot returns the root's open log, or its most recently closed log when it has none. This is
	// the log that outbox rows stamped with the root are sequenced into. A nil rootGroupID returns the system
	// log. It returns nil if the root has no log.
	GetAuditLogForRoot(ctx context.Context, rootGroupID *string) (*models.AuditLog, error)
	// CreateAuditLog creates a new, empty, open log for a root group. It fails with EConflict if the root
	// already has an open log.
	CreateAuditLog(ctx context.Context, rootGroupID string) (*models.AuditLog, error)
	// CloseAuditLog closes the root's open log, if it has one.
	CloseAuditLog(ctx context.Context, rootGroupID string) error
	// GetAuditLogsWithPendingWork returns logs that have work for the log worker: up to limit logs that unsequenced
	// outbox rows route to, and up to limit more with positions above their published checkpoint whose last
	// checkpoint is at least checkpointInterval old (or that have none yet). Each kind is ordered least recently
	// leased first, so logs that keep failing, or that always have work, don't starve the others.
	GetAuditLogsWithPendingWork(ctx context.Context, checkpointInterval time.Duration, limit uint) ([]AuditLogWork, error)
	// GetAuditLogHead reads the log's database head to sign, with its checkpoint timestamp, in one statement on
	// the database clock. It fails inside a transaction; see the implementation. It returns nil if the
	// log doesn't exist.
	GetAuditLogHead(ctx context.Context, logID string) (*AuditLogHead, error)
	// PublishAuditLogCheckpoint records a published checkpoint as the log's latest: it compare-and-swaps
	// published_size up to size and moves published_at to timestamp unless it is already later. It reports
	// whether the row was updated; false means the log is already published at size or above.
	PublishAuditLogCheckpoint(ctx context.Context, logID string, size int64, timestamp time.Time) (bool, error)
	// RecoverAuditLogHead moves a log whose database head is behind the object store's head, as after a database
	// restore, up to the checkpoint archived there: it compare-and-swaps size from log.Size up to size, and records the
	// checkpoint as the latest published one. It must run in a transaction with the append that follows. It
	// returns ErrOptimisticLockError if the log's size is no longer log.Size.
	RecoverAuditLogHead(ctx context.Context, log *models.AuditLog, size int64, publishedAt time.Time) (*models.AuditLog, error)
	// GetOldestUnpublishedSequencedAt returns the oldest sequenced_at among positions not yet covered by a
	// published checkpoint, across every log, or nil if every log is published.
	GetOldestUnpublishedSequencedAt(ctx context.Context) (*time.Time, error)
	// ClaimAuditLogLease takes or renews the log's worker lease for leaseDuration, measured on the database
	// clock. It returns the log when the lease is now held by owner, and nil when another owner holds it.
	ClaimAuditLogLease(ctx context.Context, logID string, owner string, leaseDuration time.Duration) (*models.AuditLog, error)
}

// AuditLogWork is a log with work for the log worker.
type AuditLogWork struct {
	Log models.AuditLog
	// CheckpointDue reports, on the database clock, whether the log's last checkpoint is at least the checkpoint
	// interval old, or it has none. The log may still have nothing new to integrate.
	CheckpointDue bool
}

// AuditLogHead is a log's database head as read for signing.
type AuditLogHead struct {
	// Timestamp is the checkpoint timestamp: the database clock when the head was read, never earlier than the
	// latest published checkpoint's.
	Timestamp time.Time
	// Size is the number of sequenced positions.
	Size int64
	// PublishedSize is the latest published checkpoint's tree size, read in the same statement.
	PublishedSize int64
}

type auditLogs struct {
	dbClient *Client
}

var auditLogFieldList = []interface{}{
	"id", "version", "created_at", "updated_at", "root_group_id", "size", "last_sequenced_at", "closed_at",
	"published_size", "published_at",
}

// auditLogFieldsWith returns auditLogFieldList followed by extra columns.
func auditLogFieldsWith(extra ...interface{}) []interface{} {
	return slices.Concat(auditLogFieldList, extra)
}

// auditLogUpdateRecord is the metadata every update to an audit_logs row sets, alongside its own columns.
func auditLogUpdateRecord(record goqu.Record) goqu.Record {
	record["version"] = goqu.L("version + 1")
	record["updated_at"] = currentTime()
	return record
}

// auditRootGroupCondition matches rows stamped with the root group, or, when rootGroupID is nil, the system
// log's rows, whose root is null. The cases are separate predicates because IS NOT DISTINCT FROM can't use an
// index.
func auditRootGroupCondition(rootGroupID *string) exp.Expression {
	if rootGroupID == nil {
		return goqu.I("root_group_id").IsNull()
	}
	return goqu.I("root_group_id").Eq(*rootGroupID)
}

// NewAuditLogs returns an instance of the AuditLogs interface.
func NewAuditLogs(dbClient *Client) AuditLogs {
	return &auditLogs{dbClient: dbClient}
}

func (a *auditLogs) GetAuditLogByID(ctx context.Context, logID string) (*models.AuditLog, error) {
	ctx, span := tracer.Start(ctx, "db.GetAuditLogByID")
	defer span.End()

	sql, args, err := toSQLWithTag("auditLogs.GetAuditLogByID", dialect.From(goqu.T("audit_logs")).
		Prepared(true).
		Select(auditLogFieldList...).
		Where(goqu.Ex{"id": logID}))
	if err != nil {
		return nil, errors.Wrap(err, "failed to generate SQL", errors.WithSpan(span))
	}

	return a.queryOptionalLog(ctx, sql, args)
}

func (a *auditLogs) GetAuditLogsByIDs(ctx context.Context, logIDs []string) ([]models.AuditLog, error) {
	ctx, span := tracer.Start(ctx, "db.GetAuditLogsByIDs")
	defer span.End()

	// An ID that isn't a UUID would fail the whole query, so it's left out and loads as not found, as it does in
	// GetAuditLogByID.
	validIDs := []string{}
	for _, id := range logIDs {
		if _, err := uuid.Parse(id); err == nil {
			validIDs = append(validIDs, id)
		}
	}
	if len(validIDs) == 0 {
		return []models.AuditLog{}, nil
	}

	sql, args, err := toSQLWithTag("auditLogs.GetAuditLogsByIDs", dialect.From(goqu.T("audit_logs")).
		Prepared(true).
		Select(auditLogFieldList...).
		Where(goqu.I("id").In(validIDs)))
	if err != nil {
		return nil, errors.Wrap(err, "failed to generate SQL", errors.WithSpan(span))
	}

	rows, err := a.dbClient.getConnection(ctx).Query(ctx, sql, args...)
	if err != nil {
		return nil, errors.Wrap(err, "failed to execute query", errors.WithSpan(span))
	}
	defer rows.Close()

	logs := []models.AuditLog{}
	for rows.Next() {
		log, err := scanAuditLog(rows)
		if err != nil {
			return nil, errors.Wrap(err, "failed to scan row", errors.WithSpan(span))
		}
		logs = append(logs, *log)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to read rows", errors.WithSpan(span))
	}

	return logs, nil
}

func (a *auditLogs) GetAuditLogByTRN(ctx context.Context, trnValue string) (*models.AuditLog, error) {
	ctx, span := tracer.Start(ctx, "db.GetAuditLogByTRN")
	defer span.End()

	parsed, err := trn.TypeAuditLog.Parse(trnValue)
	if err != nil {
		return nil, errors.Wrap(err, "failed to parse TRN", errors.WithErrorCode(errors.EInvalid), errors.WithSpan(span))
	}

	return a.GetAuditLogByID(ctx, gid.FromGlobalID(parsed.Path()))
}

func (a *auditLogs) GetAuditLogForRoot(ctx context.Context, rootGroupID *string) (*models.AuditLog, error) {
	ctx, span := tracer.Start(ctx, "db.GetAuditLogForRoot")
	defer span.End()

	// The open log sorts first; otherwise the most recently closed one.
	sql, args, err := toSQLWithTag("auditLogs.GetAuditLogForRoot", dialect.From(goqu.T("audit_logs")).
		Prepared(true).
		Select(auditLogFieldList...).
		Where(auditRootGroupCondition(rootGroupID)).
		Order(goqu.L("closed_at IS NULL").Desc(), goqu.I("closed_at").Desc()).
		Limit(1))
	if err != nil {
		return nil, errors.Wrap(err, "failed to generate SQL", errors.WithSpan(span))
	}

	return a.queryOptionalLog(ctx, sql, args)
}

func (a *auditLogs) CreateAuditLog(ctx context.Context, rootGroupID string) (*models.AuditLog, error) {
	ctx, span := tracer.Start(ctx, "db.CreateAuditLog")
	defer span.End()

	timestamp := currentTime()
	sql, args, err := toSQLWithTag("auditLogs.CreateAuditLog", dialect.Insert("audit_logs").
		Prepared(true).
		Rows(goqu.Record{
			"id":            newResourceID(),
			"version":       initialResourceVersion,
			"created_at":    timestamp,
			"updated_at":    timestamp,
			"root_group_id": rootGroupID,
		}).
		Returning(auditLogFieldList...))
	if err != nil {
		return nil, errors.Wrap(err, "failed to generate SQL", errors.WithSpan(span))
	}

	log, err := scanAuditLog(a.dbClient.getConnection(ctx).QueryRow(ctx, sql, args...))
	if err != nil {
		if pgErr := asPgError(err); pgErr != nil && isUniqueViolation(pgErr) {
			return nil, errors.New("root group %s already has an open audit log", rootGroupID,
				errors.WithErrorCode(errors.EConflict), errors.WithSpan(span))
		}
		return nil, errors.Wrap(err, "failed to execute query", errors.WithSpan(span))
	}

	return log, nil
}

func (a *auditLogs) CloseAuditLog(ctx context.Context, rootGroupID string) error {
	ctx, span := tracer.Start(ctx, "db.CloseAuditLog")
	defer span.End()

	sql, args, err := toSQLWithTag("auditLogs.CloseAuditLog", dialect.Update("audit_logs").
		Prepared(true).
		Set(auditLogUpdateRecord(goqu.Record{"closed_at": goqu.L(dbTxStartUTC)})).
		Where(goqu.Ex{"root_group_id": rootGroupID}, goqu.I("closed_at").IsNull()))
	if err != nil {
		return errors.Wrap(err, "failed to generate SQL", errors.WithSpan(span))
	}

	if _, err = a.dbClient.getConnection(ctx).Exec(ctx, sql, args...); err != nil {
		return errors.Wrap(err, "failed to execute query", errors.WithSpan(span))
	}

	return nil
}

func (a *auditLogs) GetAuditLogsWithPendingWork(ctx context.Context, checkpointInterval time.Duration, limit uint) ([]AuditLogWork, error) {
	ctx, span := tracer.Start(ctx, "db.GetAuditLogsWithPendingWork")
	defer span.End()

	// Both queries always run, each with its own limit, so logs with pending events can't crowd out logs that
	// only need a checkpoint.
	work, err := a.getAuditLogsWithPendingEvents(ctx, checkpointInterval, limit)
	if err != nil {
		return nil, errors.Wrap(err, "failed to find logs with pending events", errors.WithSpan(span))
	}

	due, err := a.getAuditLogsDueForCheckpoint(ctx, checkpointInterval, limit)
	if err != nil {
		return nil, errors.Wrap(err, "failed to find logs due for a checkpoint", errors.WithSpan(span))
	}

	seen := make(map[string]struct{}, len(work))
	for _, w := range work {
		seen[w.Log.Metadata.ID] = struct{}{}
	}
	for _, w := range due {
		if _, ok := seen[w.Log.Metadata.ID]; !ok {
			work = append(work, w)
		}
	}

	return work, nil
}

// checkpointDueExpression is true when the log's last checkpoint is at least checkpointInterval old on the database
// clock, or it has none.
func checkpointDueExpression(checkpointInterval time.Duration) exp.Expression {
	return goqu.Or(
		goqu.I("published_at").IsNull(),
		goqu.I("published_at").Lte(goqu.L(dbTxStartUTC+" - CAST(? AS DOUBLE PRECISION) * INTERVAL '1 millisecond'", float64(checkpointInterval.Milliseconds()))),
	)
}

// leastRecentlyLeasedFirst orders logs whose lease expired longest ago first, and never-leased logs before them. A
// log the worker just processed holds a lease into the future, so it sorts after every log still waiting.
var leastRecentlyLeasedFirst = goqu.I("lease_expires_at").Asc().NullsFirst()

// getAuditLogsWithPendingEvents returns up to limit logs that unsequenced outbox rows route to.
func (a *auditLogs) getAuditLogsWithPendingEvents(ctx context.Context, checkpointInterval time.Duration, limit uint) ([]AuditLogWork, error) {
	// One log per stamped root: its open log, or its most recently closed log when it has none, matching
	// GetAuditLogForRoot. Roots with queued rows but no log at all are left out; the log worker reports them
	// (see GetRootsWithoutLog), and they surface in the sequencing lag metric. IN never matches a null, so the
	// system log's rows are found separately.
	pendingRoots := dialect.From(goqu.T("audit_event_outbox")).
		Select(goqu.I("root_group_id")).
		Distinct()

	pendingSystemEvents := dialect.From(goqu.T("audit_event_outbox")).
		Select(goqu.L("1")).
		Where(goqu.I("root_group_id").IsNull())

	// Root logs and the system log are separate branches of a UNION ALL rather than an OR of their conditions,
	// which would make the planner scan every log instead of looking up each pending root in
	// index_audit_logs_on_root_group_id_closed_at. DISTINCT ON needs its own ordering, so the fairness order is
	// applied outside the union.
	rootLogs := dialect.From(goqu.T("audit_logs")).
		Select(auditLogFieldsWith(goqu.I("lease_expires_at"))...).
		Distinct(goqu.I("root_group_id")).
		Where(goqu.I("root_group_id").In(pendingRoots)).
		Order(goqu.I("root_group_id").Asc(), goqu.L("closed_at IS NULL").Desc(), goqu.I("closed_at").Desc())

	systemLog := dialect.From(goqu.T("audit_logs")).
		Select(auditLogFieldsWith(goqu.I("lease_expires_at"))...).
		Where(goqu.I("root_group_id").IsNull(), goqu.L("EXISTS ?", pendingSystemEvents)).
		Order(goqu.L("closed_at IS NULL").Desc(), goqu.I("closed_at").Desc()).
		Limit(1)

	sql, args, err := toSQLWithTag("auditLogs.getAuditLogsWithPendingEvents", dialect.From(rootLogs.UnionAll(systemLog).As("pending")).
		Prepared(true).
		Select(auditLogFieldsWith(checkpointDueExpression(checkpointInterval))...).
		Order(leastRecentlyLeasedFirst).
		Limit(limit))
	if err != nil {
		return nil, errors.Wrap(err, "failed to generate SQL")
	}

	return a.queryLogWork(ctx, sql, args)
}

// getAuditLogsDueForCheckpoint returns up to limit logs, open or closed, with positions above their published
// checkpoint whose last checkpoint is at least checkpointInterval old. The partial index on unpublished logs
// finds the candidates; they are few, one per log behind its checkpoint, so sorting them is cheap.
func (a *auditLogs) getAuditLogsDueForCheckpoint(ctx context.Context, checkpointInterval time.Duration, limit uint) ([]AuditLogWork, error) {
	sql, args, err := toSQLWithTag("auditLogs.getAuditLogsDueForCheckpoint", dialect.From(goqu.T("audit_logs")).
		Prepared(true).
		Select(auditLogFieldsWith(goqu.L("TRUE"))...).
		Where(goqu.L("size > published_size"), checkpointDueExpression(checkpointInterval)).
		Order(leastRecentlyLeasedFirst, goqu.I("published_at").Asc().NullsFirst()).
		Limit(limit))
	if err != nil {
		return nil, errors.Wrap(err, "failed to generate SQL")
	}

	return a.queryLogWork(ctx, sql, args)
}

func (a *auditLogs) GetAuditLogHead(ctx context.Context, logID string) (*AuditLogHead, error) {
	ctx, span := tracer.Start(ctx, "db.GetAuditLogHead")
	defer span.End()

	if err := requireNoTx(ctx); err != nil {
		return nil, errors.Wrap(err, "GetAuditLogHead", errors.WithSpan(span))
	}

	// FOR SHARE waits for an append whose head compare-and-swap already holds the row lock, so this read sees its
	// rows. Every append it doesn't see takes the lock after this statement releases it, and stamps
	// sequenced_at with clock_timestamp() then, so its positions are sequenced after the timestamp read here.
	// That makes "position s was sequenced after a checkpoint of size s was signed" exact. Run as a single
	// statement, the lock is released at once; inside a transaction it would be held until commit and block
	// the log's appends.
	//
	// The timestamp is the database clock, so every instance uses one clock, clamped to the latest published
	// checkpoint's so it never decreases if the clock steps back after a failover.
	sql, args, err := toSQLWithTag("auditLogs.GetAuditLogHead", dialect.From(goqu.T("audit_logs")).
		Prepared(true).
		Select(goqu.I("size"), goqu.I("published_size"), goqu.L("greatest("+dbClockNowUTC+", published_at)")).
		Where(goqu.Ex{"id": logID}).
		ForShare(exp.Wait))
	if err != nil {
		return nil, errors.Wrap(err, "failed to generate SQL", errors.WithSpan(span))
	}

	head := &AuditLogHead{}
	if err = a.dbClient.getConnection(ctx).QueryRow(ctx, sql, args...).Scan(&head.Size, &head.PublishedSize, &head.Timestamp); err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to execute query", errors.WithSpan(span))
	}

	head.Timestamp = head.Timestamp.UTC()

	return head, nil
}

func (a *auditLogs) RecoverAuditLogHead(ctx context.Context, log *models.AuditLog, size int64, publishedAt time.Time) (*models.AuditLog, error) {
	ctx, span := tracer.Start(ctx, "db.RecoverAuditLogHead")
	defer span.End()

	// Committed without its audit_log.recovered append, the lost positions would have no recorded recovery.
	if err := requireTx(ctx); err != nil {
		return nil, errors.Wrap(err, "RecoverAuditLogHead", errors.WithSpan(span))
	}

	// The positions between the old head and size have no rows; they are below published_size, so the
	// integrator never reads them. published_size can't already be above size: it never passes the head.
	sql, args, err := toSQLWithTag("auditLogs.RecoverAuditLogHead", dialect.Update("audit_logs").
		Prepared(true).
		Set(auditLogUpdateRecord(goqu.Record{
			"size":           size,
			"published_size": size,
			"published_at":   goqu.L("greatest(published_at, CAST(? AS TIMESTAMP))", publishedAt.UTC()),
		})).
		Where(goqu.Ex{"id": log.Metadata.ID, "size": log.Size}, goqu.I("size").Lt(size)).
		Returning(auditLogFieldList...))
	if err != nil {
		return nil, errors.Wrap(err, "failed to generate SQL", errors.WithSpan(span))
	}

	recovered, err := scanAuditLog(a.dbClient.getConnection(ctx).QueryRow(ctx, sql, args...))
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, ErrOptimisticLockError
		}
		return nil, errors.Wrap(err, "failed to recover audit log head", errors.WithSpan(span))
	}

	return recovered, nil
}

func (a *auditLogs) PublishAuditLogCheckpoint(ctx context.Context, logID string, size int64, timestamp time.Time) (bool, error) {
	ctx, span := tracer.Start(ctx, "db.PublishAuditLogCheckpoint")
	defer span.End()

	// Both columns only ever grow: a stale worker re-publishing a size already published matches no row, and
	// published_at never moves back even if a later checkpoint's timestamp were earlier.
	sql, args, err := toSQLWithTag("auditLogs.PublishAuditLogCheckpoint", dialect.Update("audit_logs").
		Prepared(true).
		Set(auditLogUpdateRecord(goqu.Record{
			"published_size": size,
			"published_at":   goqu.L("greatest(published_at, CAST(? AS TIMESTAMP))", timestamp.UTC()),
		})).
		Where(goqu.Ex{"id": logID}, goqu.I("published_size").Lt(size)))
	if err != nil {
		return false, errors.Wrap(err, "failed to generate SQL", errors.WithSpan(span))
	}

	result, err := a.dbClient.getConnection(ctx).Exec(ctx, sql, args...)
	if err != nil {
		return false, errors.Wrap(err, "failed to execute query", errors.WithSpan(span))
	}

	return result.RowsAffected() > 0, nil
}

func (a *auditLogs) GetOldestUnpublishedSequencedAt(ctx context.Context) (*time.Time, error) {
	ctx, span := tracer.Start(ctx, "db.GetOldestUnpublishedSequencedAt")
	defer span.End()

	// The oldest unpublished position of a log is the one at published_size; one primary-key probe per
	// unpublished log, which the partial index finds.
	sql, args, err := toSQLWithTag("auditLogs.GetOldestUnpublishedSequencedAt", dialect.From(goqu.T("audit_logs").As("l")).
		Prepared(true).
		Select(goqu.MIN(goqu.I("e.sequenced_at"))).
		Join(goqu.T("audit_events").As("e"), goqu.On(
			goqu.I("e.log_id").Eq(goqu.I("l.id")),
			goqu.I("e.log_index").Eq(goqu.I("l.published_size")),
		)).
		Where(goqu.L("l.size > l.published_size")))
	if err != nil {
		return nil, errors.Wrap(err, "failed to generate SQL", errors.WithSpan(span))
	}

	var oldest *time.Time
	if err = a.dbClient.getConnection(ctx).QueryRow(ctx, sql, args...).Scan(&oldest); err != nil {
		return nil, errors.Wrap(err, "failed to execute query", errors.WithSpan(span))
	}

	return oldest, nil
}

// queryLogWork runs a query returning audit_logs rows followed by a checkpoint-due flag.
func (a *auditLogs) queryLogWork(ctx context.Context, sql string, args []interface{}) ([]AuditLogWork, error) {
	rows, err := a.dbClient.getConnection(ctx).Query(ctx, sql, args...)
	if err != nil {
		return nil, errors.Wrap(err, "failed to execute query")
	}
	defer rows.Close()

	work := []AuditLogWork{}
	for rows.Next() {
		var due bool
		log, sErr := scanAuditLog(rows, &due)
		if sErr != nil {
			return nil, errors.Wrap(sErr, "failed to scan row")
		}
		work = append(work, AuditLogWork{Log: *log, CheckpointDue: due})
	}

	if err = rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to iterate rows")
	}

	return work, nil
}

func (a *auditLogs) ClaimAuditLogLease(ctx context.Context, logID string, owner string, leaseDuration time.Duration) (*models.AuditLog, error) {
	ctx, span := tracer.Start(ctx, "db.ClaimAuditLogLease")
	defer span.End()

	// Database time, so instance clocks don't matter. A free, expired or already-owned lease can be taken.
	sql, args, err := toSQLWithTag("auditLogs.ClaimAuditLogLease", dialect.Update("audit_logs").
		Prepared(true).
		Set(auditLogUpdateRecord(goqu.Record{
			"lease_owner":      owner,
			"lease_expires_at": goqu.L(dbTxStartUTC+" + CAST(? AS DOUBLE PRECISION) * INTERVAL '1 millisecond'", float64(leaseDuration.Milliseconds())),
		})).
		Where(
			goqu.Ex{"id": logID},
			goqu.Or(
				goqu.I("lease_owner").Eq(owner),
				goqu.I("lease_expires_at").IsNull(),
				goqu.I("lease_expires_at").Lt(goqu.L(dbTxStartUTC)),
			),
		).
		Returning(auditLogFieldList...))
	if err != nil {
		return nil, errors.Wrap(err, "failed to generate SQL", errors.WithSpan(span))
	}

	return a.queryOptionalLog(ctx, sql, args)
}

func (a *auditLogs) queryOptionalLog(ctx context.Context, sql string, args []interface{}) (*models.AuditLog, error) {
	log, err := scanAuditLog(a.dbClient.getConnection(ctx).QueryRow(ctx, sql, args...))
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		if pgErr := asPgError(err); pgErr != nil && isInvalidIDViolation(pgErr) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to execute query")
	}
	return log, nil
}

// scanAuditLog scans a row of auditLogFieldList, followed by any extra columns into extra.
func scanAuditLog(row scanner, extra ...any) (*models.AuditLog, error) {
	log := &models.AuditLog{}

	fields := []any{
		&log.Metadata.ID,
		&log.Metadata.Version,
		&log.Metadata.CreationTimestamp,
		&log.Metadata.LastUpdatedTimestamp,
		&log.RootGroupID,
		&log.Size,
		&log.LastSequencedAt,
		&log.ClosedAt,
		&log.PublishedSize,
		&log.PublishedAt,
	}

	if err := row.Scan(append(fields, extra...)...); err != nil {
		return nil, err
	}

	log.Metadata.TRN = trn.TypeAuditLog.Build(log.GetGlobalID())

	return log, nil
}
