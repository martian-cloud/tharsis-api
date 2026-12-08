// Package auditevent is the read side of the audit log for the UI: a namespace's or every log's sequenced
// events, newest first, with cursor pagination. It does no verification, which stays with the CLI and tenant
// verifiers.
package auditevent

//go:generate go tool mockery --name Service --inpackage --case underscore

import (
	"context"
	"net/netip"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/pagination"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
	"go.opentelemetry.io/otel/attribute"
)

const (
	// DefaultPageSize is the page size when none is given.
	DefaultPageSize = 50
	// MaxPageSize caps the page size.
	MaxPageSize = 100
	// MaxNamespaceTimeRange caps the time range of a namespace's search.
	MaxNamespaceTimeRange = 90 * 24 * time.Hour
	// MaxAllLogsTimeRange caps the time range of a search of every log, which reads every tenant's events.
	MaxAllLogsTimeRange = 30 * 24 * time.Hour
	// maxRequestIDLength is the longest request ID an event records.
	maxRequestIDLength = 128
	// timeRangeSlack is how far past its cap a time range may run. A client that asks for the cap before its own
	// "now" and leaves the end open, as the UI's "last 90 days" does, gets the server's now as the end, which is
	// later by the request's latency, any rounding of the start and the client's clock drift.
	timeRangeSlack = 5 * time.Minute
)

// EventFilter holds the optional filters for a search. Values within a list are ORed, and the filters are ANDed.
// They are applied to the log's events newest first within the search's time range, which is capped, so a rare
// value reads at most the range's events; failed, denied and admin-mode events are read from their own indexes.
type EventFilter struct {
	// TimeRangeStart and TimeRangeEnd bound when the events occurred: [start, end). The end defaults to now and
	// the start to the end minus the maximum range, MaxNamespaceTimeRange or MaxAllLogsTimeRange, which the
	// range can't exceed.
	TimeRangeStart *time.Time
	TimeRangeEnd   *time.Time
	// ActorID is the acting principal's record ID.
	ActorID *string
	// RequestID is the request the actions were made in.
	RequestID *string
	// TargetID is the record ID of a resource that is any of the events' targets.
	TargetID *string
	// IncludeDescendants, when false, restricts a namespace's search to the events in the namespace itself.
	// Nil means true. It is ignored when every log is read.
	IncludeDescendants *bool
	Actions            []audit.Action
	// ResourceTypes restricts the events to the actions on these resource types: the actions whose category is
	// the type.
	ResourceTypes  []trn.Type
	ActorTypes     []audit.ActorType
	OutcomeResults []audit.OutcomeResult
	// ActorIP restricts the events to those whose client IP is this address or in this CIDR range, such as
	// 203.0.113.0/24. Only system admins in admin mode can use it, and events are never returned with their IP.
	ActorIP *string
	// AdminModeOnly restricts the events to those made in admin mode.
	AdminModeOnly bool
	// Exclude leaves out the events that match any of its values.
	Exclude EventExclusions
}

// EventExclusions are the events a search leaves out: those matching any of the values.
type EventExclusions struct {
	// ActorID is a principal's record ID. Events without an actor ID are kept.
	ActorID        *string
	Actions        []audit.Action
	ResourceTypes  []trn.Type
	ActorTypes     []audit.ActorType
	OutcomeResults []audit.OutcomeResult
}

// PageOptions are the cursor pagination options. Only first and after are supported: the view always starts
// from the newest event and pages back in time.
type PageOptions struct {
	First *int32
	After *string
}

// GetAuditEventsInput is the input for GetAuditEvents.
type GetAuditEventsInput struct {
	// NamespacePath restricts the events to a group and everything under it, or to a workspace, from its current
	// root's open log. Nil returns the events of every log, open or closed, which only system admins can read.
	NamespacePath *string
	// SystemLogOnly restricts the events to the system log's, which only system admins can read. It can't be
	// combined with NamespacePath.
	SystemLogOnly bool
	Filter        *EventFilter
	PageOptions   *PageOptions
}

// EraseUserPIIInput is the input for EraseUserPII.
type EraseUserPIIInput struct {
	// UserID is the user's record ID. The user doesn't have to exist: users are deleted with a hard delete, and
	// their audit history, with its personal data, outlives them.
	UserID string
	// ErasureRef identifies the approved erasure request, such as its ticket number. It is recorded with the
	// destroyed key and in the user.audit_pii_erase event.
	ErasureRef string
}

// EraseUserPIIResult is the result of an erasure.
type EraseUserPIIResult struct {
	// KeyID is the destroyed audit PII key.
	KeyID string
	// ClearedIPCount is how many of the user's events had their client IP cleared.
	ClearedIPCount int64
}

// Service reads audit events.
type Service interface {
	// GetAuditEvents returns a namespace's events, as the hierarchy was when each event happened, or the events
	// of every log when no namespace is given.
	GetAuditEvents(ctx context.Context, input *GetAuditEventsInput) (*db.AuditEventsResult, error)
	// GetAuditEventByID returns the event with the given ID, to a caller who can read it in a namespace's view
	// or to a system admin in admin mode.
	GetAuditEventByID(ctx context.Context, id string) (*models.AuditEvent, error)
	// GetAuditEventByTRN returns the event with the given TRN, to the callers GetAuditEventByID allows.
	GetAuditEventByTRN(ctx context.Context, trn string) (*models.AuditEvent, error)
	// GetAuditLogByID returns the log with the given ID: a root group's open log to anyone who can view the root,
	// and any log to a system admin in admin mode.
	GetAuditLogByID(ctx context.Context, id string) (*models.AuditLog, error)
	// GetAuditLogsByIDs returns the logs with the given IDs that GetAuditLogByID would return, in one query,
	// leaving out the others.
	GetAuditLogsByIDs(ctx context.Context, ids []string) ([]models.AuditLog, error)
	// GetAuditLogByTRN returns the log with the given TRN, to the callers GetAuditLogByID allows.
	GetAuditLogByTRN(ctx context.Context, trn string) (*models.AuditLog, error)
	// DecryptActorPII returns the personal data recorded with a user actor's event, decrypted with the user's key,
	// to a system admin in admin mode. It is nil when the event recorded none, as for a machine actor, or the
	// user's key has been destroyed. Every read of a user actor's event records user.audit_pii_decrypt first, whether
	// or not it reveals anything or fails.
	DecryptActorPII(ctx context.Context, eventID string) (*audit.ActorPII, error)
	// EraseUserPII erases a user's personal data from their audit events, for an approved erasure request, to a
	// system admin in admin mode. In one transaction it destroys the user's audit PII key, so their events'
	// envelopes can no longer be decrypted, clears the client IPs of their events, and records user.audit_pii_erase,
	// which names the destroyed key but not the person. The events and their hashes are unchanged, so the log
	// still verifies. It fails with ENotFound when the user has no live key. Events still waiting in the outbox
	// are sealed under the new key the user's next event creates, and stay readable; that gap is accepted.
	EraseUserPII(ctx context.Context, input *EraseUserPIIInput) (*EraseUserPIIResult, error)
}

type service struct {
	logger   logger.Logger
	dbClient *db.Client
	piiKeys  *audit.PIIKeyring
}

// NewService creates an instance of Service. piiKeys decrypts users' data keys and is required.
func NewService(logger logger.Logger, dbClient *db.Client, piiKeys *audit.PIIKeyring) Service {
	return &service{logger: logger, dbClient: dbClient, piiKeys: piiKeys}
}

func (s *service) DecryptActorPII(ctx context.Context, eventID string) (*audit.ActorPII, error) {
	ctx, span := tracer.Start(ctx, "svc.DecryptActorPII")
	span.SetAttributes(attribute.String("id", eventID))
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	// A user actor's username, email and user agent are personal data, readable only by system admins in admin
	// mode, as a search by IP is. The check comes before the event is read, so it doesn't say whether one exists.
	if !caller.IsAdminModeActivated(ctx) {
		return nil, errors.New("only system admins with admin mode activated can read audit event personal data",
			errors.WithErrorCode(errors.EForbidden), errors.WithSpan(span))
	}

	event, err := s.dbClient.AuditEvents.GetAuditEventByID(ctx, eventID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get audit event", errors.WithSpan(span))
	}
	if event == nil {
		return nil, errors.New("audit event not found", errors.WithErrorCode(errors.ENotFound), errors.WithSpan(span))
	}

	parsed, err := audit.ParseEvent(event.EventBytes)
	if err != nil {
		return nil, errors.Wrap(err, "failed to parse audit event", errors.WithSpan(span))
	}
	// Only a user actor has personal data, so reading a machine actor's event reads nothing about a person.
	if parsed.Actor.Type != audit.ActorTypeUser {
		return nil, nil
	}

	// The read is recorded before decrypting, so an attempt that fails is recorded too, and no data is returned
	// unless it is.
	if err := audit.CreateAuditEvent(ctx, s.dbClient, audit.UserAuditPIIDecrypt(parsed.Actor.ID, event.Metadata.ID)); err != nil {
		return nil, errors.Wrap(err, "failed to record audit event", errors.WithSpan(span))
	}

	pii, err := s.openActorPII(ctx, event.Metadata.ID, parsed)
	if err != nil {
		return nil, errors.Wrap(err, "failed to decrypt audit event personal data", errors.WithSpan(span))
	}

	return pii, nil
}

// openActorPII decrypts a user actor's envelope. It is nil when the event recorded none or the user's key has been
// destroyed, as it is for an erased user.
func (s *service) openActorPII(ctx context.Context, eventID string, parsed *audit.Event) (*audit.ActorPII, error) {
	if parsed.ActorPII == nil {
		return nil, nil
	}

	key, err := s.piiKeys.KeyByID(ctx, parsed.ActorPII.KID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get audit PII key")
	}
	if key == nil {
		return nil, nil
	}

	return key.Open(eventID, parsed.Actor.ID, parsed.ActorPII)
}

func (s *service) EraseUserPII(ctx context.Context, input *EraseUserPIIInput) (*EraseUserPIIResult, error) {
	ctx, span := tracer.Start(ctx, "svc.EraseUserPII")
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	if !caller.IsAdminModeActivated(ctx) {
		return nil, errors.New("only system admins with admin mode activated can erase audit event personal data",
			errors.WithErrorCode(errors.EForbidden), errors.WithSpan(span))
	}

	if _, err = uuid.Parse(input.UserID); err != nil {
		return nil, errors.New("user ID %q isn't a record ID", input.UserID, errors.WithErrorCode(errors.EInvalid), errors.WithSpan(span))
	}

	erasureRef := strings.TrimSpace(input.ErasureRef)
	if erasureRef == "" || utf8.RuneCountInString(erasureRef) > audit.MaxErasureRefLength {
		return nil, errors.New("erasure ref must be 1 to %d characters", audit.MaxErasureRefLength,
			errors.WithErrorCode(errors.EInvalid), errors.WithSpan(span))
	}

	txContext, err := s.dbClient.Transactions.BeginTx(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin DB transaction", errors.WithSpan(span))
	}

	defer func() {
		if txErr := s.dbClient.Transactions.RollbackTx(txContext); txErr != nil {
			s.logger.WithContextFields(ctx).Errorf("failed to rollback tx for audit PII erasure: %v", txErr)
		}
	}()

	key, err := s.dbClient.AuditPIIKeys.DestroyLiveKey(txContext, input.UserID, erasureRef)
	if err != nil {
		return nil, errors.Wrap(err, "failed to destroy audit PII key", errors.WithSpan(span))
	}
	if key == nil {
		return nil, errors.New("user %s has no audit personal data to erase", input.UserID,
			errors.WithErrorCode(errors.ENotFound), errors.WithSpan(span))
	}

	cleared, err := s.dbClient.AuditEvents.ClearActorIP(txContext, input.UserID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to clear audit event client IPs", errors.WithSpan(span))
	}

	if err = audit.CreateAuditEvent(txContext, s.dbClient, audit.UserAuditPIIErase(key.ID, erasureRef)); err != nil {
		return nil, errors.Wrap(err, "failed to create audit event", errors.WithSpan(span))
	}

	if err = s.dbClient.Transactions.CommitTx(txContext); err != nil {
		return nil, errors.Wrap(err, "failed to commit DB transaction", errors.WithSpan(span))
	}

	return &EraseUserPIIResult{KeyID: key.ID, ClearedIPCount: cleared}, nil
}

func (s *service) GetAuditEvents(ctx context.Context, input *GetAuditEventsInput) (*db.AuditEventsResult, error) {
	ctx, span := tracer.Start(ctx, "svc.GetAuditEvents")
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	// A user's IP is personal data, and a search by it tells the caller whether that IP did anything.
	if input.Filter != nil && input.Filter.ActorIP != nil && !caller.IsAdminModeActivated(ctx) {
		return nil, errors.New("only system admins with admin mode activated can search audit events by IP address",
			errors.WithErrorCode(errors.EForbidden))
	}

	// The system log has no namespaces, so a namespace's search would never match it.
	if input.SystemLogOnly && input.NamespacePath != nil {
		return nil, errors.New("a search can't be restricted to both a namespace and the system log",
			errors.WithErrorCode(errors.EInvalid))
	}

	paginationOptions, err := toPaginationOptions(input.PageOptions)
	if err != nil {
		return nil, err
	}

	maxTimeRange := MaxAllLogsTimeRange
	if input.NamespacePath != nil {
		maxTimeRange = MaxNamespaceTimeRange
	}

	filter, err := buildFilter(input.Filter, maxTimeRange, time.Now())
	if err != nil {
		return nil, err
	}

	var result *db.AuditEventsResult
	if input.NamespacePath != nil {
		result, err = s.getNamespaceEvents(ctx, caller, *input.NamespacePath, includeDescendants(input.Filter), filter, paginationOptions)
	} else {
		result, err = s.getAllEvents(ctx, caller, input.SystemLogOnly, filter, paginationOptions)
	}
	if err != nil {
		return nil, errors.Wrap(err, "failed to get audit events", errors.WithSpan(span))
	}

	return result, nil
}

func (s *service) GetAuditEventByID(ctx context.Context, id string) (*models.AuditEvent, error) {
	ctx, span := tracer.Start(ctx, "svc.GetAuditEventByID")
	span.SetAttributes(attribute.String("id", id))
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	event, err := s.dbClient.AuditEvents.GetAuditEventByID(ctx, id)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get audit event", errors.WithSpan(span))
	}

	return s.requireEventAccess(ctx, caller, event)
}

func (s *service) GetAuditEventByTRN(ctx context.Context, trn string) (*models.AuditEvent, error) {
	ctx, span := tracer.Start(ctx, "svc.GetAuditEventByTRN")
	span.SetAttributes(attribute.String("trn", trn))
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	event, err := s.dbClient.AuditEvents.GetAuditEventByTRN(ctx, trn)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get audit event", errors.WithSpan(span))
	}

	return s.requireEventAccess(ctx, caller, event)
}

func (s *service) GetAuditLogByID(ctx context.Context, id string) (*models.AuditLog, error) {
	ctx, span := tracer.Start(ctx, "svc.GetAuditLogByID")
	span.SetAttributes(attribute.String("id", id))
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	log, err := s.dbClient.AuditLogs.GetAuditLogByID(ctx, id)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get audit log", errors.WithSpan(span))
	}

	return requireLogAccess(ctx, caller, log)
}

func (s *service) GetAuditLogsByIDs(ctx context.Context, ids []string) ([]models.AuditLog, error) {
	ctx, span := tracer.Start(ctx, "svc.GetAuditLogsByIDs")
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	logs, err := s.dbClient.AuditLogs.GetAuditLogsByIDs(ctx, ids)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get audit logs", errors.WithSpan(span))
	}

	visible := []models.AuditLog{}
	for i := range logs {
		if _, err := requireLogAccess(ctx, caller, &logs[i]); err != nil {
			if code := errors.ErrorCode(err); code == errors.EForbidden || code == errors.ENotFound {
				continue
			}
			return nil, err
		}
		visible = append(visible, logs[i])
	}

	return visible, nil
}

func (s *service) GetAuditLogByTRN(ctx context.Context, trn string) (*models.AuditLog, error) {
	ctx, span := tracer.Start(ctx, "svc.GetAuditLogByTRN")
	span.SetAttributes(attribute.String("trn", trn))
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	log, err := s.dbClient.AuditLogs.GetAuditLogByTRN(ctx, trn)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get audit log", errors.WithSpan(span))
	}

	return requireLogAccess(ctx, caller, log)
}

// requireLogAccess returns the log if the caller can read it. Tenants only see their root's open log, as in
// GetAuditEvents; closed logs and the system log are for system admins in admin mode.
func requireLogAccess(ctx context.Context, caller auth.Caller, log *models.AuditLog) (*models.AuditLog, error) {
	if log == nil {
		return nil, errors.New("audit log not found", errors.WithErrorCode(errors.ENotFound))
	}

	if caller.IsAdminModeActivated(ctx) {
		return log, nil
	}

	if log.IsSystemLog() || log.ClosedAt != nil {
		return nil, errors.New("only system admins with admin mode activated can read a closed log or the system log",
			errors.WithErrorCode(errors.EForbidden))
	}

	if err := caller.RequirePermission(ctx, models.ViewGroupPermission, auth.WithGroupID(*log.RootGroupID)); err != nil {
		return nil, err
	}

	return log, nil
}

// requireEventAccess returns the event if the caller could read it in some namespace's GetAuditEvents: the
// event is in a root's open log, and the caller can view a namespace that the event happened in or under, as the
// hierarchy was then, and that is still under that root. A namespace that has since moved to another root reads
// that root's log, which doesn't have the event. System admins in admin mode can read every event.
func (s *service) requireEventAccess(ctx context.Context, caller auth.Caller, event *models.AuditEvent) (*models.AuditEvent, error) {
	if event == nil {
		return nil, errors.New("audit event not found", errors.WithErrorCode(errors.ENotFound))
	}

	if caller.IsAdminModeActivated(ctx) {
		return event, nil
	}

	forbidden := errors.New("only system admins with admin mode activated can read this audit event",
		errors.WithErrorCode(errors.EForbidden))

	log, err := s.dbClient.AuditLogs.GetAuditLogByID(ctx, event.LogID)
	if err != nil {
		return nil, err
	}

	if log == nil || log.IsSystemLog() || log.ClosedAt != nil || len(event.LineageIDs) == 0 {
		return nil, forbidden
	}

	root, err := s.dbClient.Groups.GetGroupByID(ctx, *log.RootGroupID)
	if err != nil {
		return nil, err
	}

	if root == nil {
		return nil, forbidden
	}

	// The lineage runs from the root down; the last is the event's group, or its workspace when the event
	// happened in one. Viewing the root is the common case, and permissions are inherited, so it is checked
	// first.
	var permissionErr error = forbidden
	for i, namespaceID := range event.LineageIDs {
		isWorkspace := i == len(event.LineageIDs)-1 && (event.GroupID == nil || *event.GroupID != namespaceID)

		var (
			rootPath string
			check    func() error
		)
		if isWorkspace {
			workspace, wErr := s.dbClient.Workspaces.GetWorkspaceByID(ctx, namespaceID)
			if wErr != nil {
				return nil, wErr
			}
			if workspace == nil {
				continue
			}
			rootPath = workspace.GetRootGroupPath()
			check = func() error {
				return caller.RequirePermission(ctx, models.ViewWorkspacePermission, auth.WithWorkspaceID(namespaceID))
			}
		} else {
			group, gErr := s.dbClient.Groups.GetGroupByID(ctx, namespaceID)
			if gErr != nil {
				return nil, gErr
			}
			if group == nil {
				continue
			}
			rootPath = group.GetRootGroupPath()
			check = func() error {
				return caller.RequirePermission(ctx, models.ViewGroupPermission, auth.WithGroupID(namespaceID))
			}
		}

		if rootPath != root.FullPath {
			continue
		}

		if permissionErr = check(); permissionErr == nil {
			return event, nil
		}
		// A caller without even view access on a namespace gets not found rather than forbidden, so that it
		// can't learn the namespace exists. Either one means only that this namespace doesn't grant access, and
		// a namespace further down may, as for a member of only a subgroup or workspace.
		if code := errors.ErrorCode(permissionErr); code != errors.EForbidden && code != errors.ENotFound {
			return nil, permissionErr
		}
	}

	return nil, permissionErr
}

// getNamespaceEvents reads a namespace's events from its current root's open log. Tenant-facing views only
// ever return the caller's own root log, so a subgroup's history from before a move into this tenant stays in
// the old tenant's log.
func (s *service) getNamespaceEvents(
	ctx context.Context,
	caller auth.Caller,
	namespacePath string,
	includeDescendants bool,
	filter *searchFilter,
	paginationOptions *pagination.Options,
) (*db.AuditEventsResult, error) {
	lineage, err := s.dbClient.Namespaces.GetNamespaceLineage(ctx, namespacePath)
	if err != nil {
		return nil, err
	}

	if len(lineage) == 0 || lineage[len(lineage)-1].Path != namespacePath || lineage[0].GroupID == nil {
		return nil, errors.New("namespace %s not found", namespacePath, errors.WithErrorCode(errors.ENotFound))
	}

	// Anyone who can view the namespace can read its audit events, as for its activity feed.
	namespace := lineage[len(lineage)-1]
	permission := models.ViewGroupPermission
	if namespace.WorkspaceID != nil {
		permission = models.ViewWorkspacePermission
	}
	if err = caller.RequirePermission(ctx, permission, auth.WithNamespacePath(namespacePath)); err != nil {
		return nil, err
	}

	// A root's events are its whole log, read by primary key with no lookup rows.
	namespaceID := namespace.GroupID
	if namespace.WorkspaceID != nil {
		namespaceID = namespace.WorkspaceID
	}

	// A root's search reads its whole log; any other namespace's reads its subtree.
	if len(lineage) > 1 {
		filter.LineageID = namespaceID
	}

	if !includeDescendants {
		filter.NamespaceID = namespaceID
	}

	log, err := s.dbClient.AuditLogs.GetAuditLogForRoot(ctx, lineage[0].GroupID)
	if err != nil {
		return nil, err
	}

	// A root with no open log has no events to show, and neither do filters that can't match.
	if log == nil || log.ClosedAt != nil || filter.matchesNothing {
		return emptyResult(), nil
	}

	return s.dbClient.AuditEvents.GetAuditEvents(ctx, &db.GetAuditEventsInput{
		LogID:             &log.Metadata.ID,
		Filter:            &filter.AuditEventFilter,
		PaginationOptions: paginationOptions,
	})
}

// getAllEvents reads the events of every log newest first: every tenant's logs, open or closed, and the system log.
// systemLogOnly reads only the system log, by its log index like a namespace's search.
func (s *service) getAllEvents(
	ctx context.Context,
	caller auth.Caller,
	systemLogOnly bool,
	filter *searchFilter,
	paginationOptions *pagination.Options,
) (*db.AuditEventsResult, error) {
	if !caller.IsAdminModeActivated(ctx) {
		return nil, errors.New("only system admins with admin mode activated can read every audit log",
			errors.WithErrorCode(errors.EForbidden))
	}

	if filter.matchesNothing {
		return emptyResult(), nil
	}

	input := &db.GetAuditEventsInput{
		Filter:            &filter.AuditEventFilter,
		PaginationOptions: paginationOptions,
	}

	if systemLogOnly {
		log, err := s.dbClient.AuditLogs.GetAuditLogForRoot(ctx, nil)
		if err != nil {
			return nil, err
		}
		// The migrations create the system log, so it is missing only from a database that wasn't migrated.
		if log == nil {
			return emptyResult(), nil
		}
		input.LogID = &log.Metadata.ID
	}

	return s.dbClient.AuditEvents.GetAuditEvents(ctx, input)
}

// toPaginationOptions returns the pagination options for a page of first events after the cursor: first is
// DefaultPageSize unless given, capped at MaxPageSize.
func toPaginationOptions(options *PageOptions) (*pagination.Options, error) {
	first := int32(DefaultPageSize)
	result := &pagination.Options{First: &first}

	if options == nil {
		return result, nil
	}

	if options.First != nil {
		if *options.First < 0 {
			return nil, errors.New("first must not be negative", errors.WithErrorCode(errors.EInvalid))
		}
		first = min(*options.First, MaxPageSize)
	}
	result.After = options.After

	return result, nil
}

// searchFilter is a validated filter.
type searchFilter struct {
	db.AuditEventFilter
	// matchesNothing is set when the filters can't match any event, such as resource types with no actions among
	// the actions searched, so the search isn't run.
	matchesNothing bool
}

func emptyResult() *db.AuditEventsResult {
	return &db.AuditEventsResult{PageInfo: &pagination.PageInfo{}, Events: []models.AuditEvent{}}
}

func includeDescendants(input *EventFilter) bool {
	return input == nil || input.IncludeDescendants == nil || *input.IncludeDescendants
}

// buildFilter validates a search's filters and resolves its time range, which defaults to the maxTimeRange
// before now and can't be longer.
func buildFilter(input *EventFilter, maxTimeRange time.Duration, now time.Time) (*searchFilter, error) {
	if input == nil {
		input = &EventFilter{}
	}

	filter := &searchFilter{}

	end := now
	if input.TimeRangeEnd != nil {
		end = *input.TimeRangeEnd
	}
	start := end.Add(-maxTimeRange)
	if input.TimeRangeStart != nil {
		start = *input.TimeRangeStart
	}

	if !start.Before(end) {
		return nil, errors.New("the time range's start must be before its end", errors.WithErrorCode(errors.EInvalid))
	}
	if end.Sub(start) > maxTimeRange+timeRangeSlack {
		return nil, errors.New("the time range can be at most %d days", int(maxTimeRange.Hours()/24), errors.WithErrorCode(errors.EInvalid))
	}
	filter.TimeRangeStart, filter.TimeRangeEnd = &start, &end

	for name, id := range map[string]*string{"actor": input.ActorID, "target": input.TargetID} {
		if id != nil {
			if err := uuid.Validate(*id); err != nil {
				return nil, errors.New("invalid %s ID", name, errors.WithErrorCode(errors.EInvalid))
			}
		}
	}
	filter.ActorID, filter.TargetID = input.ActorID, input.TargetID

	if input.RequestID != nil {
		if *input.RequestID == "" || len(*input.RequestID) > maxRequestIDLength {
			return nil, errors.New("invalid request ID", errors.WithErrorCode(errors.EInvalid))
		}
		filter.RequestID = input.RequestID
	}

	for _, action := range input.Actions {
		if !action.IsValid() {
			return nil, errors.New("unknown audit action %q", action, errors.WithErrorCode(errors.EInvalid))
		}
		filter.Actions = append(filter.Actions, string(action))
	}

	if len(input.ResourceTypes) > 0 {
		// Resource types are a set of actions, ANDed with any actions given.
		onResources := []string{}
		for _, resourceType := range input.ResourceTypes {
			for _, action := range audit.ActionsOnResource(resourceType) {
				if len(filter.Actions) == 0 || slices.Contains(filter.Actions, string(action)) {
					onResources = append(onResources, string(action))
				}
			}
		}
		filter.Actions = onResources
		filter.matchesNothing = len(onResources) == 0
	}

	for _, actorType := range input.ActorTypes {
		if !actorType.IsValid() {
			return nil, errors.New("unknown actor type %q", actorType, errors.WithErrorCode(errors.EInvalid))
		}
		filter.ActorTypes = append(filter.ActorTypes, string(actorType))
	}

	for _, result := range input.OutcomeResults {
		if !result.IsValid() {
			return nil, errors.New("unknown outcome result %q", result, errors.WithErrorCode(errors.EInvalid))
		}
		filter.OutcomeResults = append(filter.OutcomeResults, string(result))
	}

	filter.AdminModeOnly = input.AdminModeOnly

	if err := applyExclusions(filter, &input.Exclude); err != nil {
		return nil, err
	}

	if input.ActorIP != nil {
		ipRange, err := parseIPRange(*input.ActorIP)
		if err != nil {
			return nil, err
		}
		filter.ActorIPRange = &ipRange
	}

	return filter, nil
}

// applyExclusions narrows the filter by its exclusions. Values the filter's own lists include are removed from
// them, and excluded actor types and results become the rest of their closed sets, so failures still read their
// index; only excluded actions and actors are left for the query to rule out.
func applyExclusions(filter *searchFilter, exclude *EventExclusions) error {
	if exclude.ActorID != nil {
		if err := uuid.Validate(*exclude.ActorID); err != nil {
			return errors.New("invalid excluded actor ID", errors.WithErrorCode(errors.EInvalid))
		}
		switch {
		case filter.ActorID == nil:
			filter.ExcludedActorID = exclude.ActorID
		case *filter.ActorID == *exclude.ActorID:
			filter.matchesNothing = true
		}
	}

	excludedActions := []string{}
	for _, action := range exclude.Actions {
		if !action.IsValid() {
			return errors.New("unknown audit action %q", action, errors.WithErrorCode(errors.EInvalid))
		}
		excludedActions = append(excludedActions, string(action))
	}
	for _, resourceType := range exclude.ResourceTypes {
		for _, action := range audit.ActionsOnResource(resourceType) {
			excludedActions = append(excludedActions, string(action))
		}
	}
	if len(excludedActions) > 0 {
		if len(filter.Actions) > 0 {
			filter.Actions = slices.DeleteFunc(filter.Actions, func(action string) bool {
				return slices.Contains(excludedActions, action)
			})
			filter.matchesNothing = filter.matchesNothing || len(filter.Actions) == 0
		} else {
			filter.ExcludedActions = excludedActions
		}
	}

	actorTypes, err := remainingValues(filter.ActorTypes, audit.ActorTypes(), exclude.ActorTypes, "actor type")
	if err != nil {
		return err
	}
	filter.ActorTypes = actorTypes

	results, err := remainingValues(filter.OutcomeResults, audit.OutcomeResults(), exclude.OutcomeResults, "outcome result")
	if err != nil {
		return err
	}
	filter.OutcomeResults = results

	filter.matchesNothing = filter.matchesNothing ||
		(len(exclude.ActorTypes) > 0 && len(filter.ActorTypes) == 0) ||
		(len(exclude.OutcomeResults) > 0 && len(filter.OutcomeResults) == 0)

	return nil
}

// remainingValues returns the included values of a closed set without the excluded ones, where no included values
// means the whole set.
func remainingValues[T interface {
	~string
	IsValid() bool
}](included []string, all []T, excluded []T, name string) ([]string, error) {
	if len(excluded) == 0 {
		return included, nil
	}
	for _, value := range excluded {
		if !value.IsValid() {
			return nil, errors.New("unknown %s %q", name, value, errors.WithErrorCode(errors.EInvalid))
		}
	}
	if len(included) == 0 {
		for _, value := range all {
			included = append(included, string(value))
		}
	}
	return slices.DeleteFunc(slices.Clone(included), func(value string) bool {
		return slices.Contains(excluded, T(value))
	}), nil
}

// parseIPRange returns an IP address or CIDR range in the canonical form events store their client IPs in: an
// address is a full-length range, an IPv4-mapped IPv6 address is its IPv4 address, and a range's host bits are
// cleared.
func parseIPRange(value string) (string, error) {
	invalid := errors.New("invalid IP address or CIDR range %q", value, errors.WithErrorCode(errors.EInvalid))

	if !strings.Contains(value, "/") {
		addr, err := netip.ParseAddr(value)
		if err != nil {
			return "", invalid
		}
		addr = addr.Unmap().WithZone("")
		return netip.PrefixFrom(addr, addr.BitLen()).String(), nil
	}

	prefix, err := netip.ParsePrefix(value)
	if err != nil {
		return "", invalid
	}
	if addr := prefix.Addr(); addr.Is4In6() {
		// A mapped range covers IPv4 addresses, which are stored unmapped.
		bits := prefix.Bits() - 96
		if bits < 0 {
			return "", errors.New("an IPv4-mapped CIDR range must be at least /96", errors.WithErrorCode(errors.EInvalid))
		}
		prefix = netip.PrefixFrom(addr.Unmap(), bits)
	}

	return prefix.Masked().String(), nil
}
