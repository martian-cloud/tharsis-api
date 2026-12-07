package db

//go:generate go tool mockery --name AuditEvents --inpackage --case underscore

import (
	"context"
	"time"

	"github.com/doug-martin/goqu/v9"
	"github.com/doug-martin/goqu/v9/exp"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/gid"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/pagination"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

// auditEventPruneMargin widens a time-window search's lower bound on sequenced_at, which prunes partitions, to
// cover the gap between an event's occurred_at (the writer's clock) and its sequenced_at (the database's
// clock). An event is sequenced after it is written, so only clock skew can put sequenced_at below occurred_at.
const auditEventPruneMargin = time.Hour

// auditEventSequencingMargin widens a time-window search's upper bound on sequenced_at, which prunes the
// partitions newer than the window. An event can be sequenced well after it occurred, so the margin covers the
// longest sequencing delay searches allow for: an event sequenced more than a week after it occurred, which only
// a week-long sequencer outage could cause, isn't found by a window that ended more than a week before it was
// sequenced.
const auditEventSequencingMargin = 7 * 24 * time.Hour

// auditEventSearchTimeout bounds every search. The service caps a search's time window, which bounds the rows a
// rare filter value makes it read, and the timeout guarantees that bound.
const auditEventSearchTimeout = 10 * time.Second

// AuditEvents encapsulates access to the sequenced audit_events table and its audit_event_lineage lookup
// table.
type AuditEvents interface {
	// AppendAuditEvents appends sealed events, with their IDs, bytes and hashes set, to the log at positions
	// log.Size onward, in the caller's transaction; their log ID, index and sequenced_at are assigned here. It
	// compare-and-swaps the log's head from log.Size, so it returns ErrOptimisticLockError if another writer
	// appended first; the caller must then roll back. It returns the log with its new head.
	AppendAuditEvents(ctx context.Context, log *models.AuditLog, events []models.AuditEvent) (*models.AuditLog, error)
	// GetAuditEventHashes returns the event hashes of the log's positions in [start, end), in log order. Positions
	// whose bodies have expired are missing, so the caller checks that the range came back complete.
	GetAuditEventHashes(ctx context.Context, logID string, start, end int64) ([]AuditEventHash, error)
	// GetAuditEventRange returns up to limit of the log's events at positions [start, end), in log order. It is a
	// keyset read on the primary key.
	GetAuditEventRange(ctx context.Context, logID string, start, end int64, limit int) ([]models.AuditEvent, error)
	// GetOldestRetainedIndex returns the log's lowest position that still has a body, or nil when it has none:
	// every position below it has expired.
	GetOldestRetainedIndex(ctx context.Context, logID string) (*int64, error)
	// GetAuditEventByID returns the sequenced event with the given event ID, or nil if there is none.
	GetAuditEventByID(ctx context.Context, eventID string) (*models.AuditEvent, error)
	// GetAuditEventByTRN returns the sequenced event with the given TRN, or nil if there is none.
	GetAuditEventByTRN(ctx context.Context, trnValue string) (*models.AuditEvent, error)
	// GetAuditEvents returns one log's events newest first, in log order, or, when no log is given, the events of
	// every log newest sequenced first, which serves the system admins' feed.
	GetAuditEvents(ctx context.Context, input *GetAuditEventsInput) (*AuditEventsResult, error)
	// ClearActorIP clears the client IP of every event by the given actor, for an erasure of the actor's personal
	// data, and returns how many events it cleared. The IP is an unhashed search column, so the events still
	// verify. It finds the actor's events through index_audit_events_on_actor_id, probing every partition.
	ClearActorIP(ctx context.Context, actorID string) (int64, error)
}

// AuditEventFilter contains the supported fields for filtering audit events.
type AuditEventFilter struct {
	// LineageID restricts the search to events whose lineage IDs include this group or workspace ID, which is
	// the subtree as it was when each event happened. It must not be the log's root group, whose events are the
	// whole log and are read without it.
	LineageID *string
	// ActorID restricts the search to events by this principal.
	ActorID *string
	// TimeRangeStart and TimeRangeEnd bound occurred_at: [start, end).
	TimeRangeStart *time.Time
	TimeRangeEnd   *time.Time
	// Actions restricts the search to these catalog actions.
	Actions []string
	// ActorTypes restricts the search to events by these catalog actor types.
	ActorTypes []string
	// OutcomeResults restricts the search to events with these outcome results. When none is success, the
	// search reads the small index of failed and denied events.
	OutcomeResults []string
	// RequestID restricts the search to events made in this request.
	RequestID *string
	// TargetID restricts the search to events with this resource as any of their targets.
	TargetID *string
	// NamespaceID restricts the search to events in this group or workspace itself, not under it.
	NamespaceID *string
	// ActorIPRange restricts the search to events whose actor IP is in this CIDR range; a single address is a
	// full-length prefix.
	ActorIPRange *string
	// AdminModeOnly restricts the search to events made in admin mode, read from their small index.
	AdminModeOnly bool
	// ExcludedActions leaves out events with these catalog actions.
	ExcludedActions []string
	// ExcludedActorID leaves out events by this principal. Events without an actor ID are kept.
	ExcludedActorID *string
}

// readsRareEventIndex reports whether the filter selects only failed or denied events, or only admin-mode events,
// which their partial indexes find directly.
func (f *AuditEventFilter) readsRareEventIndex() bool {
	return f.AdminModeOnly || onlyFailures(f.OutcomeResults)
}

func onlyFailures(results []string) bool {
	if len(results) == 0 {
		return false
	}
	for _, result := range results {
		if result == "success" {
			return false
		}
	}
	return true
}

// GetAuditEventsInput is the input for reading audit events newest first.
type GetAuditEventsInput struct {
	// Filter is optional. Its LineageID requires a LogID.
	Filter *AuditEventFilter
	// PaginationOptions supports cursor based pagination.
	PaginationOptions *pagination.Options
	// LogID is the log to read, by log_index. When it is nil, every log is read newest sequenced first; rows are
	// only ever appended at the top of that order (an event appears once it's sequenced), so new events never
	// shift a page.
	LogID *string
}

// AuditEventsResult contains a page of events, newest first. Its page info's TotalCount runs a COUNT over
// every matching row, so the API doesn't expose it.
type AuditEventsResult struct {
	PageInfo *pagination.PageInfo
	Events   []models.AuditEvent
}

// AuditEventHash is one log position's event hash, the input to its Merkle leaf.
type AuditEventHash struct {
	// SequencedAt is when the position was sequenced.
	SequencedAt time.Time
	// EventHash is SHA-256 of the event's canonical bytes.
	EventHash []byte
	LogIndex  int64
}

type auditEvents struct {
	dbClient *Client
}

// NewAuditEvents returns an instance of the AuditEvents interface.
func NewAuditEvents(dbClient *Client) AuditEvents {
	return &auditEvents{dbClient: dbClient}
}

func (a *auditEvents) AppendAuditEvents(ctx context.Context, log *models.AuditLog, events []models.AuditEvent) (*models.AuditLog, error) {
	ctx, span := tracer.Start(ctx, "db.AppendAuditEvents")
	defer span.End()

	// The head swap and the inserts must commit together, or a failed insert leaves positions without rows.
	if err := requireTx(ctx); err != nil {
		return nil, errors.Wrap(err, "AppendAuditEvents", errors.WithSpan(span))
	}

	if len(events) == 0 {
		return log, nil
	}

	conn := a.dbClient.getConnection(ctx)

	// Advance the head first: the compare-and-swap takes the row lock before any insert, and returns the batch's
	// sequenced_at, which never decreases along the log. A failed swap means another writer appended first.
	//
	// sequenced_at is the time the swap takes the lock (clock_timestamp), not the transaction's start (now()).
	// The integrator reads the head FOR SHARE, so it either waits for this append and sees it, or reads before
	// the lock is taken, in which case this batch is stamped later than the checkpoint it signs. With now(), a
	// transaction that started before that read and committed after it would stamp positions at or above the
	// signed size with an earlier time.
	headSQL, headArgs, err := toSQLWithTag("auditEvents.AppendAuditEvents.head", dialect.Update("audit_logs").
		Prepared(true).
		Set(auditLogUpdateRecord(goqu.Record{
			"size":              log.Size + int64(len(events)),
			"last_sequenced_at": goqu.L("greatest(" + dbClockNowUTC + ", last_sequenced_at)"),
		})).
		Where(goqu.Ex{"id": log.Metadata.ID, "size": log.Size}).
		Returning(auditLogFieldList...))
	if err != nil {
		return nil, errors.Wrap(err, "failed to generate SQL", errors.WithSpan(span))
	}

	updatedLog, err := scanAuditLog(conn.QueryRow(ctx, headSQL, headArgs...))
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, ErrOptimisticLockError
		}
		return nil, errors.Wrap(err, "failed to advance audit log head", errors.WithSpan(span))
	}

	sequencedAt := *updatedLog.LastSequencedAt

	eventRows := make([]interface{}, 0, len(events))
	lineageRows := []interface{}{}
	for i := range events {
		record := &events[i]
		logIndex := log.Size + int64(i)

		lineageIDs, aErr := textArrayLiteral(record.LineageIDs)
		if aErr != nil {
			return nil, errors.Wrap(aErr, "failed to encode lineage IDs", errors.WithSpan(span))
		}

		targetIDs, aErr := textArrayLiteral(record.TargetIDs)
		if aErr != nil {
			return nil, errors.Wrap(aErr, "failed to encode target IDs", errors.WithSpan(span))
		}

		eventRows = append(eventRows, goqu.Record{
			"log_id":         log.Metadata.ID,
			"log_index":      logIndex,
			"sequenced_at":   sequencedAt,
			"event_id":       record.Metadata.ID,
			"event_hash":     record.EventHash,
			"event_bytes":    record.EventBytes,
			"group_id":       record.GroupID,
			"lineage_ids":    goqu.L("?::text::uuid[]", lineageIDs),
			"action":         record.Action,
			"actor_id":       record.ActorID,
			"actor_type":     record.ActorType,
			"outcome_result": record.OutcomeResult,
			"admin_mode":     record.AdminMode,
			"request_id":     record.RequestID,
			"target_ids":     goqu.L("?::text::uuid[]", targetIDs),
			"occurred_at":    record.OccurredAt.UTC(),
			"actor_ip":       goqu.L("?::text::inet", record.ActorIP),
		})

		// The root (the first lineage entry) gets no lookup row: a root-level search reads the log by primary key.
		for _, lineageID := range skipRoot(record.LineageIDs) {
			lineageRows = append(lineageRows, goqu.Record{
				"log_id":       log.Metadata.ID,
				"lineage_id":   lineageID,
				"log_index":    logIndex,
				"sequenced_at": sequencedAt,
			})
		}
	}

	eventsSQL, eventsArgs, err := toSQLWithTag("auditEvents.AppendAuditEvents.events", dialect.Insert("audit_events").
		Prepared(true).
		Rows(eventRows...))
	if err != nil {
		return nil, errors.Wrap(err, "failed to generate SQL", errors.WithSpan(span))
	}

	if _, err = conn.Exec(ctx, eventsSQL, eventsArgs...); err != nil {
		// A missing partition for the current month fails here, which only delays sequencing.
		return nil, errors.Wrap(err, "failed to insert audit events", errors.WithSpan(span))
	}

	if len(lineageRows) > 0 {
		lineageSQL, lineageArgs, aErr := toSQLWithTag("auditEvents.AppendAuditEvents.lineage", dialect.Insert("audit_event_lineage").
			Prepared(true).
			Rows(lineageRows...))
		if aErr != nil {
			return nil, errors.Wrap(aErr, "failed to generate SQL", errors.WithSpan(span))
		}

		if _, err = conn.Exec(ctx, lineageSQL, lineageArgs...); err != nil {
			return nil, errors.Wrap(err, "failed to insert audit event lineage", errors.WithSpan(span))
		}
	}

	return updatedLog, nil
}

func (a *auditEvents) GetAuditEventHashes(ctx context.Context, logID string, start, end int64) ([]AuditEventHash, error) {
	ctx, span := tracer.Start(ctx, "db.GetAuditEventHashes")
	defer span.End()

	// A range read on the primary key. It has no sequenced_at bound, so each partition is probed once through
	// its primary key index and those holding none of the range return nothing.
	sql, args, err := toSQLWithTag("auditEvents.GetAuditEventHashes", dialect.From(goqu.T("audit_events")).
		Prepared(true).
		Select(goqu.I("log_index"), goqu.I("event_hash"), goqu.I("sequenced_at")).
		Where(
			goqu.Ex{"log_id": logID},
			goqu.I("log_index").Gte(start),
			goqu.I("log_index").Lt(end),
		).
		Order(goqu.I("log_index").Asc()))
	if err != nil {
		return nil, errors.Wrap(err, "failed to generate SQL", errors.WithSpan(span))
	}

	rows, err := a.dbClient.getConnection(ctx).Query(ctx, sql, args...)
	if err != nil {
		return nil, errors.Wrap(err, "failed to execute query", errors.WithSpan(span))
	}
	defer rows.Close()

	hashes := make([]AuditEventHash, 0, max(end-start, 0))
	for rows.Next() {
		var hash AuditEventHash
		if err = rows.Scan(&hash.LogIndex, &hash.EventHash, &hash.SequencedAt); err != nil {
			return nil, errors.Wrap(err, "failed to scan row", errors.WithSpan(span))
		}
		hash.SequencedAt = hash.SequencedAt.UTC()
		hashes = append(hashes, hash)
	}

	if err = rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to iterate rows", errors.WithSpan(span))
	}

	return hashes, nil
}

func (a *auditEvents) GetAuditEventRange(ctx context.Context, logID string, start, end int64, limit int) ([]models.AuditEvent, error) {
	ctx, span := tracer.Start(ctx, "db.GetAuditEventRange")
	defer span.End()

	sql, args, err := toSQLWithTag("auditEvents.GetAuditEventRange", dialect.From(goqu.T("audit_events").As("e")).
		Prepared(true).
		Select(auditEventSelectFields()...).
		Where(
			goqu.I("e.log_id").Eq(logID),
			goqu.I("e.log_index").Gte(start),
			goqu.I("e.log_index").Lt(end),
		).
		Order(goqu.I("e.log_index").Asc()).
		Limit(uint(max(limit, 0))))
	if err != nil {
		return nil, errors.Wrap(err, "failed to generate SQL", errors.WithSpan(span))
	}

	rows, err := a.dbClient.getConnection(ctx).Query(ctx, sql, args...)
	if err != nil {
		return nil, errors.Wrap(err, "failed to execute query", errors.WithSpan(span))
	}
	defer rows.Close()

	events := []models.AuditEvent{}
	for rows.Next() {
		event, sErr := scanAuditEvent(rows)
		if sErr != nil {
			return nil, errors.Wrap(sErr, "failed to scan row", errors.WithSpan(span))
		}
		events = append(events, *event)
	}

	if err = rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to iterate rows", errors.WithSpan(span))
	}

	return events, nil
}

func (a *auditEvents) GetOldestRetainedIndex(ctx context.Context, logID string) (*int64, error) {
	ctx, span := tracer.Start(ctx, "db.GetOldestRetainedIndex")
	defer span.End()

	// Expiry drops a prefix of every log, so the lowest remaining position is where the retained bodies start.
	// Each partition answers from its primary key index.
	sql, args, err := toSQLWithTag("auditEvents.GetOldestRetainedIndex", dialect.From(goqu.T("audit_events")).
		Prepared(true).
		Select(goqu.MIN(goqu.I("log_index"))).
		Where(goqu.Ex{"log_id": logID}))
	if err != nil {
		return nil, errors.Wrap(err, "failed to generate SQL", errors.WithSpan(span))
	}

	var oldest *int64
	if err = a.dbClient.getConnection(ctx).QueryRow(ctx, sql, args...).Scan(&oldest); err != nil {
		return nil, errors.Wrap(err, "failed to execute query", errors.WithSpan(span))
	}

	return oldest, nil
}

func (a *auditEvents) GetAuditEventByID(ctx context.Context, eventID string) (*models.AuditEvent, error) {
	ctx, span := tracer.Start(ctx, "db.GetAuditEventByID")
	defer span.End()

	// Event IDs are UUIDv7s; anything else names no event.
	id, err := uuid.Parse(eventID)
	if err != nil || id.Version() != 7 {
		return nil, nil
	}

	// The ID's time is when the event was written, and it is sequenced after that, so sequenced_at is at least
	// the ID's time, less clock skew. The bound prunes every older partition.
	seconds, nanoseconds := id.Time().UnixTime()
	writtenAt := time.Unix(seconds, nanoseconds).UTC()

	sql, args, err := toSQLWithTag("auditEvents.GetAuditEventByID", dialect.From(goqu.T("audit_events").As("e")).
		Prepared(true).
		Select(auditEventSelectFields()...).
		Where(
			goqu.I("e.event_id").Eq(id.String()),
			goqu.I("e.sequenced_at").Gte(writtenAt.Add(-auditEventPruneMargin)),
		).
		Limit(1))
	if err != nil {
		return nil, errors.Wrap(err, "failed to generate SQL", errors.WithSpan(span))
	}

	event, err := scanAuditEvent(a.dbClient.getConnection(ctx).QueryRow(ctx, sql, args...))
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to execute query", errors.WithSpan(span))
	}

	return event, nil
}

func (a *auditEvents) GetAuditEventByTRN(ctx context.Context, trnValue string) (*models.AuditEvent, error) {
	ctx, span := tracer.Start(ctx, "db.GetAuditEventByTRN")
	defer span.End()

	parsed, err := trn.TypeAuditEvent.Parse(trnValue)
	if err != nil {
		return nil, errors.Wrap(err, "failed to parse TRN", errors.WithErrorCode(errors.EInvalid), errors.WithSpan(span))
	}

	return a.GetAuditEventByID(ctx, gid.FromGlobalID(parsed.Path()))
}

func (a *auditEvents) GetAuditEvents(ctx context.Context, input *GetAuditEventsInput) (*AuditEventsResult, error) {
	ctx, span := tracer.Start(ctx, "db.GetAuditEvents")
	defer span.End()

	filter := input.Filter
	if filter == nil {
		filter = &AuditEventFilter{}
	}

	if input.LogID == nil {
		return a.getEventsOfEveryLog(ctx, input.PaginationOptions, filter)
	}

	var (
		query *goqu.SelectDataset
		// orderTable names the table whose log_index drives the order and the keyset, so the planner can read
		// that table's index newest first and stop after the page.
		orderTable string
	)

	switch {
	case filter.LineageID != nil && filter.readsRareEventIndex():
		// Failed, denied or admin-mode events are rare across the whole log, so reading the log's matches from
		// their index and keeping the subtree's reads fewer rows than the subtree's events would.
		orderTable = "e"
		query = dialect.From(goqu.T("audit_events").As("e")).
			Where(goqu.L("e.lineage_ids @> ARRAY[?]::uuid[]", *filter.LineageID))
	case filter.LineageID != nil:
		// The subtree search: one index entry per result plus one probe per partition, whatever the size of the
		// subtree.
		orderTable = "a"
		query = dialect.From(goqu.T("audit_event_lineage").As("a")).
			Join(goqu.T("audit_events").As("e"), goqu.On(
				goqu.I("e.log_id").Eq(goqu.I("a.log_id")),
				goqu.I("e.log_index").Eq(goqu.I("a.log_index")),
				goqu.I("e.sequenced_at").Eq(goqu.I("a.sequenced_at")),
			)).
			Where(goqu.I("a.lineage_id").Eq(*filter.LineageID))
	default:
		orderTable = "e"
		query = dialect.From(goqu.T("audit_events").As("e"))
	}

	conditions := append(
		[]exp.Expression{goqu.I(orderTable + ".log_id").Eq(*input.LogID)},
		auditEventFilterConditions(filter, orderTable)...,
	)

	// log_index is unique within a log, so it is the keyset on its own.
	qBuilder, err := pagination.NewPaginatedQueryBuilder(
		input.PaginationOptions,
		&pagination.FieldDescriptor{Key: "log_index", Table: orderTable, Col: "log_index"},
		pagination.WithSortByField(nil, pagination.DescSort),
		pagination.WithQueryTag("auditEvents.GetAuditEvents"),
	)
	if err != nil {
		return nil, errors.Wrap(err, "failed to build query", errors.WithSpan(span))
	}

	return a.queryEvents(ctx, qBuilder, query.Select(auditEventSelectFields()...).Where(conditions...))
}

// getEventsOfEveryLog reads the events of every log, newest sequenced first.
func (a *auditEvents) getEventsOfEveryLog(ctx context.Context, paginationOptions *pagination.Options, filter *AuditEventFilter) (*AuditEventsResult, error) {
	if filter.LineageID != nil {
		return nil, errors.New("the feed of every log can't be filtered by lineage")
	}

	// Ordered by sequenced time, with the event ID breaking ties between events sequenced in the same batch.
	qBuilder, err := pagination.NewPaginatedQueryBuilder(
		paginationOptions,
		&pagination.FieldDescriptor{Key: "id", Table: "e", Col: "event_id"},
		pagination.WithSortByField(&pagination.FieldDescriptor{Key: "created_at", Table: "e", Col: "sequenced_at"}, pagination.DescSort),
		pagination.WithQueryTag("auditEvents.GetAuditEvents.everyLog"),
	)
	if err != nil {
		return nil, errors.Wrap(err, "failed to build query")
	}

	query := dialect.From(goqu.T("audit_events").As("e")).
		Select(auditEventSelectFields()...).
		Where(auditEventFilterConditions(filter, "e")...)

	return a.queryEvents(ctx, qBuilder, query)
}

// queryEvents runs a paginated events query.
func (a *auditEvents) queryEvents(ctx context.Context, qBuilder *pagination.PaginatedQueryBuilder, query *goqu.SelectDataset) (*AuditEventsResult, error) {
	searchCtx, cancel := context.WithTimeout(ctx, auditEventSearchTimeout)
	defer cancel()

	result, err := a.readEvents(searchCtx, qBuilder, query)
	if err != nil && ctx.Err() == nil && errors.IsDeadlineExceededError(searchCtx.Err()) {
		return nil, errors.New("the audit event search took too long: narrow the time range or add a filter",
			errors.WithErrorCode(errors.ETooLarge))
	}
	return result, err
}

func (a *auditEvents) readEvents(ctx context.Context, qBuilder *pagination.PaginatedQueryBuilder, query *goqu.SelectDataset) (*AuditEventsResult, error) {
	rows, err := qBuilder.Execute(ctx, a.dbClient.getConnection(ctx), query)
	if err != nil {
		return nil, errors.Wrap(err, "failed to execute query")
	}
	defer rows.Close()

	events := []models.AuditEvent{}
	for rows.Next() {
		event, sErr := scanAuditEvent(rows)
		if sErr != nil {
			return nil, errors.Wrap(sErr, "failed to scan row")
		}
		events = append(events, *event)
	}

	if err = rows.Finalize(&events); err != nil {
		return nil, errors.Wrap(err, "failed to finalize rows")
	}

	return &AuditEventsResult{PageInfo: rows.GetPageInfo(), Events: events}, nil
}

// scanAuditEvent scans a row selected with auditEventSelectFields. Events are never updated, so the version and
// updated time aren't stored: every event is at its first version, last updated when it was sequenced.
func scanAuditEvent(row scanner) (*models.AuditEvent, error) {
	event := &models.AuditEvent{}
	if err := row.Scan(
		&event.LogID,
		&event.LogIndex,
		&event.Metadata.CreationTimestamp,
		&event.EventBytes,
		&event.EventHash,
		&event.Metadata.ID,
		&event.GroupID,
		&event.LineageIDs,
		&event.Action,
		&event.ActorID,
		&event.ActorType,
		&event.OutcomeResult,
		&event.AdminMode,
		&event.RequestID,
		&event.TargetIDs,
		&event.OccurredAt,
	); err != nil {
		return nil, err
	}

	event.Metadata.Version = initialResourceVersion
	event.Metadata.LastUpdatedTimestamp = event.Metadata.CreationTimestamp
	event.Metadata.TRN = trn.TypeAuditEvent.Build(event.GetGlobalID())

	return event, nil
}

// auditEventFieldList are the search and access columns of audit_events, in the order scanAuditEvent reads them.
var auditEventFieldList = []interface{}{
	"event_id", "group_id", "lineage_ids", "action", "actor_id", "actor_type", "outcome_result", "admin_mode",
	"request_id", "target_ids", "occurred_at",
}

// auditEventSelectFields are the columns scanAuditEvent reads, qualified with the audit_events alias e.
func auditEventSelectFields() []interface{} {
	return append([]interface{}{"e.log_id", "e.log_index", "e.sequenced_at", "e.event_bytes", "e.event_hash"},
		qualifiedFields("e", auditEventFieldList)...)
}

// auditEventFilterConditions returns the conditions for a search's optional filters. orderTable names the table
// whose sequenced_at drives partition pruning.
func auditEventFilterConditions(filter *AuditEventFilter, orderTable string) []exp.Expression {
	conditions := []exp.Expression{}

	if len(filter.Actions) > 0 {
		conditions = append(conditions, goqu.I("e.action").In(filter.Actions))
	}

	if len(filter.ExcludedActions) > 0 {
		conditions = append(conditions, goqu.I("e.action").NotIn(filter.ExcludedActions))
	}

	if filter.ActorID != nil {
		conditions = append(conditions, goqu.I("e.actor_id").Eq(*filter.ActorID))
	}

	if filter.ExcludedActorID != nil {
		conditions = append(conditions, goqu.L("e.actor_id IS DISTINCT FROM ?::uuid", *filter.ExcludedActorID))
	}

	if len(filter.ActorTypes) > 0 {
		conditions = append(conditions, goqu.I("e.actor_type").In(filter.ActorTypes))
	}

	if len(filter.OutcomeResults) > 0 {
		conditions = append(conditions, goqu.I("e.outcome_result").In(filter.OutcomeResults))
		if onlyFailures(filter.OutcomeResults) {
			// Repeats the partial index's condition as literal SQL, so the planner can prove the index applies
			// even to a prepared statement's generic plan.
			conditions = append(conditions, goqu.L("e.outcome_result <> 'success'"))
		}
	}

	if filter.AdminModeOnly {
		// Literal for the same reason: it is the admin-mode index's condition.
		conditions = append(conditions, goqu.L("e.admin_mode"))
	}

	if filter.RequestID != nil {
		conditions = append(conditions, goqu.I("e.request_id").Eq(*filter.RequestID))
	}

	if filter.TargetID != nil {
		conditions = append(conditions, goqu.L("e.target_ids @> ARRAY[?]::uuid[]", *filter.TargetID))
	}

	if filter.NamespaceID != nil {
		// The last lineage entry is the event's own group or workspace.
		conditions = append(conditions, goqu.L("e.lineage_ids[cardinality(e.lineage_ids)] = ?::uuid", *filter.NamespaceID))
	}

	if filter.ActorIPRange != nil {
		conditions = append(conditions, goqu.L("e.actor_ip <<= ?::text::inet", *filter.ActorIPRange))
	}

	// Timestamps are stored in UTC in TIMESTAMP columns, which carry no zone, so bounds are converted to UTC
	// before they are compared.
	if filter.TimeRangeStart != nil {
		start := filter.TimeRangeStart.UTC()
		conditions = append(conditions,
			goqu.I("e.occurred_at").Gte(start),
			// Lets the planner skip every partition older than the window.
			goqu.I(orderTable+".sequenced_at").Gte(start.Add(-auditEventPruneMargin)),
		)
	}

	if filter.TimeRangeEnd != nil {
		end := filter.TimeRangeEnd.UTC()
		conditions = append(conditions,
			goqu.I("e.occurred_at").Lt(end),
			// Lets the planner skip every partition newer than the window, so a window in the past doesn't read
			// every event since.
			goqu.I(orderTable+".sequenced_at").Lt(end.Add(auditEventSequencingMargin)),
		)
	}

	return conditions
}

// skipRoot returns the lineage IDs below the root group.
func skipRoot(lineageIDs []string) []string {
	if len(lineageIDs) <= 1 {
		return nil
	}
	return lineageIDs[1:]
}

func (a *auditEvents) ClearActorIP(ctx context.Context, actorID string) (int64, error) {
	ctx, span := tracer.Start(ctx, "db.ClearActorIP")
	defer span.End()

	sql, args, err := toSQLWithTag("auditEvents.ClearActorIP", dialect.Update("audit_events").
		Prepared(true).
		Set(goqu.Record{"actor_ip": nil}).
		Where(goqu.Ex{"actor_id": actorID}, goqu.I("actor_ip").IsNotNull()))
	if err != nil {
		return 0, errors.Wrap(err, "failed to generate SQL", errors.WithSpan(span))
	}

	result, err := a.dbClient.getConnection(ctx).Exec(ctx, sql, args...)
	if err != nil {
		return 0, errors.Wrap(err, "failed to execute query", errors.WithSpan(span))
	}

	return result.RowsAffected(), nil
}
