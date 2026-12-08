// Package auditproof serves the verifiable audit log's checkpoints, proofs and event bodies for the AuditLogs gRPC
// service. Every proof is computed against a tree size the client takes from a checkpoint it holds, so proof and
// checkpoint always match; clients verify everything locally and accept nothing on the server's word. VerifyEvent,
// for the UI, is the exception: the server checks an event against its latest checkpoint itself. It also runs
// restore recovery, the one write, for system admins.
//
// Everything is read from the object store's published tiles and archived checkpoints and the log's published
// head in the database, so every instance answers the same way for any published size.
package auditproof

//go:generate go tool mockery --name Service --inpackage --case underscore

import (
	"bytes"
	"context"
	"crypto/sha256"
	stderrors "errors"
	"time"

	"golang.org/x/mod/sumdb/tlog"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/sign"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/audittlog"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/objectstore"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

const (
	// maxEntriesPageBytes stops a page of events early, with a next page, so that a full page of events at the
	// 64 KiB cap doesn't exceed gRPC's default message size.
	maxEntriesPageBytes = 4 << 20
	// tileCacheEntries bounds the shared cache of full tiles, which never change: 4096 tiles of 8 KiB is 32 MiB.
	tileCacheEntries = 4096
	// checkpointCacheEntries bounds the cache of parsed archived checkpoints, which never change either.
	checkpointCacheEntries = 10000
	// maxEntriesLimit is GetLogEntries' page size when none is given, and the largest one allowed.
	maxEntriesLimit = 100
)

// ConsistencyProof proves that the tree of FromTreeSize is a prefix of the tree of ToTreeSize.
type ConsistencyProof struct {
	Hashes       []tlog.Hash
	FromTreeSize int64
	ToTreeSize   int64
}

// GetInclusionProofInput is the input for GetInclusionProof. Exactly one of LeafIndex and EventID is set.
type GetInclusionProofInput struct {
	LeafIndex  *int64
	EventID    *string
	AuditLogID string
	// TreeSize is the size of a checkpoint the client holds.
	TreeSize int64
}

// GetInclusionProofResult is an inclusion proof, or, when ExpectedPublishTime is set, a report that the event
// isn't covered by a checkpoint at the requested size yet.
type GetInclusionProofResult struct {
	ExpectedPublishTime *time.Time
	Hashes              []tlog.Hash
	LeafIndex           int64
	TreeSize            int64
}

// GetRangeProofInput is the input for GetRangeProof.
type GetRangeProofInput struct {
	AuditLogID string
	Start      int64
	End        int64
	TreeSize   int64
}

// RangeProof holds the compact ranges of [0, start) and [end, tree size).
type RangeProof struct {
	LeftHashes  []tlog.Hash
	RightHashes []tlog.Hash
}

// GetLogEntriesInput is the input for GetLogEntries. Positions are contiguous, so a client pages by asking again
// from the last entry's LogIndex + 1, until it reaches TreeSize.
type GetLogEntriesInput struct {
	// StartIndex is the first position wanted; it defaults to, and is raised to, the oldest retained index.
	StartIndex *int64
	// Limit is the most entries returned, from 1 to 100; it defaults to 100. A page also stops early at 4 MiB.
	Limit      *int
	AuditLogID string
	// TreeSize is the size of a checkpoint the client holds, and the end of the read.
	TreeSize int64
}

// LogEntry is one position of a log: its event body, or, for a position with no row, its leaf hash.
type LogEntry struct {
	// LostLeafHash is set for a position below the published size with no row: its event was lost in a database
	// restore, or deleted. The service doesn't tell the two apart. A verifier accepts the position only when an
	// audit_log.recovered entry names it, and otherwise reports tampering; the leaf hash, from the tiles, lets it
	// rebuild the root either way.
	LostLeafHash *tlog.Hash
	// EventBytes are the event's canonical bytes, exactly as hashed. Nil for a lost position.
	EventBytes []byte
	LogIndex   int64
}

// GetLogEntriesResult is a page of a log's positions in log order, contiguous. It is empty only once the start is at
// the tree size.
type GetLogEntriesResult struct {
	Entries []LogEntry
	// OldestRetainedIndex is the log's lowest position that still has a body.
	OldestRetainedIndex int64
}

// RecoverAuditLogInput is the input for RecoverAuditLog.
type RecoverAuditLogInput struct {
	// AuditLogID is any log, open or closed, including the system log.
	AuditLogID string
}

// RecoverAuditLogResult is a recovered log.
type RecoverAuditLogResult struct {
	// Log is the log after recovery, with audit_log.recovered appended.
	Log *models.AuditLog
	// LostStart and LostEnd bound the lost positions [LostStart, LostEnd). audit_log.recovered is at LostEnd.
	LostStart int64
	LostEnd   int64
}

// EventVerification is the result of VerifyEvent: whether the event's stored bytes are a leaf of its log's latest
// signed checkpoint.
type EventVerification struct {
	// SignedAt is the checkpoint's timestamp.
	SignedAt time.Time
	// Failure says why the event doesn't verify; empty when it does.
	Failure  string
	TreeSize int64
	Verified bool
}

// Service serves checkpoints, proofs and event bodies.
//
// Every method but the two lookups takes the log's ID. A client finds it once with GetGroupAuditLog or
// GetSystemAuditLog and uses it for every call, so a multi-call export stays on one log.
//
// Access: a root's open log, every method of it, is only for members of the root group (callers who can view the
// root group). Members of a subgroup or workspace can't read any of it, checkpoints included. Closed logs and the
// system log are for system admins in admin mode. A caller without access is denied whether or not the log exists.
// RecoverAuditLog is for system admins in admin mode only.
type Service interface {
	// GetGroupAuditLog returns the current open log of the group's root group; any group in the tenant may be
	// given. Access is as for reading the log.
	GetGroupAuditLog(ctx context.Context, groupID string) (*models.AuditLog, error)
	// GetSystemAuditLog returns the system log, to system admins in admin mode.
	GetSystemAuditLog(ctx context.Context) (*models.AuditLog, error)
	// GetCheckpoint returns the log's latest archived checkpoint, or with treeSize set, the one for that exact size,
	// verbatim.
	GetCheckpoint(ctx context.Context, auditLogID string, treeSize *int64) ([]byte, error)
	GetInclusionProof(ctx context.Context, input *GetInclusionProofInput) (*GetInclusionProofResult, error)
	GetConsistencyProof(ctx context.Context, auditLogID string, fromTreeSize, toTreeSize int64) (*ConsistencyProof, error)
	GetRangeProof(ctx context.Context, input *GetRangeProofInput) (*RangeProof, error)
	GetLogEntries(ctx context.Context, input *GetLogEntriesInput) (*GetLogEntriesResult, error)
	// VerifyEvent checks on the server that an event is in its log's latest signed checkpoint; see EventVerification.
	// It returns nil while no checkpoint covers the event.
	VerifyEvent(ctx context.Context, eventID string) (*EventVerification, error)
	// RecoverAuditLog repairs a log whose database head is behind the object store's head, as after a database restore
	// to a point before its latest checkpoint. It moves the head up to the object store's head, leaving the
	// positions in between with no rows, and appends audit_log.recovered naming them right after them, so indices
	// are never reused and the log never forks. The lost range ends at the end of the store's write-once chain of
	// extension records, never chosen by the caller, so the call can't hide events: it fails for a log whose
	// database head isn't behind.
	RecoverAuditLog(ctx context.Context, input *RecoverAuditLogInput) (*RecoverAuditLogResult, error)
}

type service struct {
	logger         logger.Logger
	dbClient       *db.Client
	objectStore    objectstore.ObjectStore
	checkpointKeys sign.CheckpointKeyManager
	piiKeys        *audit.PIIKeyring
	tiles          *audittlog.TileCache
	checkpoints    *audittlog.BoundedCache[archived]
}

// archived is an archived checkpoint as read from the object store, and parsed.
type archived struct {
	checkpoint *audittlog.Checkpoint
	signed     []byte
}

// NewService creates an instance of Service. objectStore must be the object store plugin itself, which the log
// workers publish to.
func NewService(logger logger.Logger, dbClient *db.Client, objectStore objectstore.ObjectStore, checkpointKeys sign.CheckpointKeyManager, piiKeys *audit.PIIKeyring) Service {
	return &service{
		logger:         logger,
		dbClient:       dbClient,
		objectStore:    objectStore,
		checkpointKeys: checkpointKeys,
		piiKeys:        piiKeys,
		tiles:          audittlog.NewTileCache(tileCacheEntries),
		checkpoints:    audittlog.NewBoundedCache[archived](checkpointCacheEntries),
	}
}

func (s *service) GetGroupAuditLog(ctx context.Context, groupID string) (*models.AuditLog, error) {
	ctx, span := tracer.Start(ctx, "svc.GetGroupAuditLog")
	defer span.End()

	if _, err := auth.AuthorizeCaller(ctx); err != nil {
		return nil, err
	}

	log, err := s.groupAuditLog(ctx, groupID)
	if err != nil {
		return nil, err
	}

	if err = s.authorize(ctx, log); err != nil {
		return nil, err
	}

	return log, nil
}

// groupAuditLog returns the open log of the group's root group, or nil when the group or an open log doesn't
// exist, which authorize reports without confirming either to tenants.
func (s *service) groupAuditLog(ctx context.Context, groupID string) (*models.AuditLog, error) {
	group, err := s.dbClient.Groups.GetGroupByID(ctx, groupID)
	if err != nil || group == nil {
		return nil, err
	}

	rootID := group.Metadata.ID
	if group.ParentID != "" {
		root, rErr := s.dbClient.Groups.GetGroupByTRN(ctx, trn.TypeGroup.Build(group.GetRootGroupPath()))
		if rErr != nil || root == nil {
			return nil, rErr
		}
		rootID = root.Metadata.ID
	}

	log, err := s.dbClient.AuditLogs.GetAuditLogForRoot(ctx, &rootID)
	if err != nil || log == nil || log.ClosedAt != nil {
		// Only the root's open log; a closed log is reached by its own ID.
		return nil, err
	}

	return log, nil
}

func (s *service) GetSystemAuditLog(ctx context.Context) (*models.AuditLog, error) {
	ctx, span := tracer.Start(ctx, "svc.GetSystemAuditLog")
	defer span.End()

	if _, err := auth.AuthorizeCaller(ctx); err != nil {
		return nil, err
	}

	log, err := s.dbClient.AuditLogs.GetAuditLogForRoot(ctx, nil)
	if err != nil {
		return nil, err
	}

	if err = s.authorize(ctx, log); err != nil {
		return nil, err
	}

	return log, nil
}

func (s *service) GetCheckpoint(ctx context.Context, auditLogID string, treeSize *int64) ([]byte, error) {
	ctx, span := tracer.Start(ctx, "svc.GetCheckpoint")
	defer span.End()

	log, err := s.authorizedLog(ctx, auditLogID)
	if err != nil {
		return nil, err
	}

	size := log.PublishedSize
	if treeSize != nil {
		if err = checkTreeSize(log, *treeSize); err != nil {
			return nil, err
		}
		size = *treeSize
	} else if size == 0 {
		return nil, errors.New("no checkpoint has been published for this audit log yet", errors.WithErrorCode(errors.ENotFound))
	}

	signed, _, err := s.archivedCheckpoint(ctx, log, size)
	if err != nil {
		return nil, err
	}

	return signed, nil
}

func (s *service) GetConsistencyProof(ctx context.Context, auditLogID string, fromTreeSize, toTreeSize int64) (*ConsistencyProof, error) {
	ctx, span := tracer.Start(ctx, "svc.GetConsistencyProof")
	defer span.End()

	log, err := s.authorizedLog(ctx, auditLogID)
	if err != nil {
		return nil, err
	}

	if err = checkTreeSize(log, toTreeSize); err != nil {
		return nil, err
	}
	if fromTreeSize < 0 || fromTreeSize > toTreeSize {
		return nil, errors.New("from_tree_size %d is above to_tree_size %d", fromTreeSize, toTreeSize, errors.WithErrorCode(errors.EInvalid))
	}

	_, checkpoint, err := s.archivedCheckpoint(ctx, log, toTreeSize)
	if err != nil {
		return nil, err
	}

	return s.consistencyProof(ctx, log, checkpoint, fromTreeSize)
}

func (s *service) GetInclusionProof(ctx context.Context, input *GetInclusionProofInput) (*GetInclusionProofResult, error) {
	ctx, span := tracer.Start(ctx, "svc.GetInclusionProof")
	defer span.End()

	if (input.LeafIndex == nil) == (input.EventID == nil) {
		return nil, errors.New("exactly one of leaf_index and event_id is required", errors.WithErrorCode(errors.EInvalid))
	}

	log, err := s.authorizedLog(ctx, input.AuditLogID)
	if err != nil {
		return nil, err
	}

	if err = checkTreeSize(log, input.TreeSize); err != nil {
		return nil, err
	}

	var leafIndex int64
	if input.LeafIndex != nil {
		leafIndex = *input.LeafIndex
		if leafIndex < 0 || leafIndex >= input.TreeSize {
			return nil, errors.New("leaf_index %d is outside the tree of size %d", leafIndex, input.TreeSize, errors.WithErrorCode(errors.EInvalid))
		}
	} else {
		index, pending, eErr := s.eventIndex(ctx, log, *input.EventID)
		if eErr != nil {
			return nil, eErr
		}
		if pending != nil {
			return pending, nil
		}
		leafIndex = index
		if leafIndex >= input.TreeSize {
			return &GetInclusionProofResult{ExpectedPublishTime: expectedPublishTime(log, leafIndex)}, nil
		}
	}

	_, checkpoint, err := s.archivedCheckpoint(ctx, log, input.TreeSize)
	if err != nil {
		return nil, err
	}

	proof, err := tlog.ProveRecord(input.TreeSize, leafIndex, s.hashReader(ctx, log, checkpoint))
	if err != nil {
		return nil, s.tileError(log, err)
	}

	return &GetInclusionProofResult{Hashes: proof, LeafIndex: leafIndex, TreeSize: input.TreeSize}, nil
}

func (s *service) GetRangeProof(ctx context.Context, input *GetRangeProofInput) (*RangeProof, error) {
	ctx, span := tracer.Start(ctx, "svc.GetRangeProof")
	defer span.End()

	log, err := s.authorizedLog(ctx, input.AuditLogID)
	if err != nil {
		return nil, err
	}

	if err = checkTreeSize(log, input.TreeSize); err != nil {
		return nil, err
	}
	if input.Start < 0 || input.Start > input.End || input.End > input.TreeSize {
		return nil, errors.New("range [%d, %d) is outside the tree of size %d", input.Start, input.End, input.TreeSize,
			errors.WithErrorCode(errors.EInvalid))
	}

	_, checkpoint, err := s.archivedCheckpoint(ctx, log, input.TreeSize)
	if err != nil {
		return nil, err
	}

	reader := s.hashReader(ctx, log, checkpoint)

	left, err := audittlog.ReadCompactRange(0, input.Start, reader)
	if err != nil {
		return nil, s.tileError(log, err)
	}
	right, err := audittlog.ReadCompactRange(input.End, input.TreeSize, reader)
	if err != nil {
		return nil, s.tileError(log, err)
	}

	return &RangeProof{LeftHashes: left, RightHashes: right}, nil
}

func (s *service) GetLogEntries(ctx context.Context, input *GetLogEntriesInput) (*GetLogEntriesResult, error) {
	ctx, span := tracer.Start(ctx, "svc.GetLogEntries")
	defer span.End()

	log, err := s.authorizedLog(ctx, input.AuditLogID)
	if err != nil {
		return nil, err
	}

	if err = checkTreeSize(log, input.TreeSize); err != nil {
		return nil, err
	}

	limit := maxEntriesLimit
	if input.Limit != nil {
		if *input.Limit < 1 || *input.Limit > maxEntriesLimit {
			return nil, errors.New("limit must be between 1 and %d", maxEntriesLimit, errors.WithErrorCode(errors.EInvalid))
		}
		limit = *input.Limit
	}

	oldestRetained, err := s.dbClient.AuditEvents.GetOldestRetainedIndex(ctx, log.Metadata.ID)
	if err != nil {
		return nil, err
	}
	// With no rows left, every position has expired.
	oldest := log.Size
	if oldestRetained != nil {
		oldest = *oldestRetained
	}

	first := oldest
	if input.StartIndex != nil && *input.StartIndex > first {
		first = *input.StartIndex
	}
	first = min(first, input.TreeSize)

	entries, err := s.entriesPage(ctx, log, first, input.TreeSize, limit)
	if err != nil {
		return nil, err
	}

	return &GetLogEntriesResult{Entries: entries, OldestRetainedIndex: oldest}, nil
}

// VerifyEvent checks, on the server, that an event's stored bytes are a leaf of its log's latest signed checkpoint:
// the checkpoint's signature verifies against the checkpoint keys, the published tiles match its root, and the
// leaf hashed from the event's bytes in the database is at the event's position. It returns nil while no
// checkpoint covers the event. Unlike the proofs, which clients verify themselves, the result rests on the server's
// word; what it catches is an event row, tile or checkpoint changed after it was published. Access is as for
// reading the event's log.
func (s *service) VerifyEvent(ctx context.Context, eventID string) (*EventVerification, error) {
	ctx, span := tracer.Start(ctx, "svc.VerifyEvent")
	defer span.End()

	if _, err := auth.AuthorizeCaller(ctx); err != nil {
		return nil, err
	}

	event, err := s.dbClient.AuditEvents.GetAuditEventByID(ctx, eventID)
	if err != nil {
		return nil, err
	}

	// An unknown event is refused as a log that doesn't exist is: denied, except to system admins in admin mode, so
	// its existence isn't revealed.
	if event == nil {
		if err = s.authorize(ctx, nil); err != nil {
			return nil, err
		}
		return nil, eventNotFound(eventID)
	}

	log, err := s.dbClient.AuditLogs.GetAuditLogByID(ctx, event.LogID)
	if err != nil {
		return nil, err
	}
	if err = s.authorize(ctx, log); err != nil {
		return nil, err
	}

	if event.LogIndex >= log.PublishedSize {
		return nil, nil
	}

	failed := func(reason string) (*EventVerification, error) {
		s.logger.WithContextFields(ctx).Errorf("SECURITY: audit event %s at position %d of audit log %s doesn't verify: %s",
			eventID, event.LogIndex, log.Metadata.ID, reason)
		return &EventVerification{Failure: reason, TreeSize: log.PublishedSize}, nil
	}

	signed, err := audittlog.ReadObject(ctx, s.objectStore, audittlog.CheckpointPath(log.Metadata.ID, log.PublishedSize))
	if err != nil {
		if errors.ErrorCode(err) == errors.ENotFound {
			return failed("the log's latest checkpoint is missing from the archive")
		}
		return nil, errors.Wrap(err, "failed to read checkpoint", errors.WithErrorCode(errors.EServiceUnavailable))
	}

	verifiers, err := s.checkpointKeys.Verifiers(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get checkpoint verifiers")
	}

	checkpoint, err := audittlog.OpenLogCheckpoint(signed, verifiers, log.Metadata.ID, log.PublishedSize)
	if err != nil {
		return failed("the log's latest checkpoint doesn't verify: " + err.Error())
	}

	eventHash := sha256.Sum256(event.EventBytes)
	if !bytes.Equal(eventHash[:], event.EventHash) {
		return failed("the event's bytes don't hash to its recorded event hash")
	}

	// The reader checks every tile against the checkpoint's root, so a proof read from tiles that don't match it
	// fails here rather than in the check below.
	proof, err := tlog.ProveRecord(checkpoint.Size, event.LogIndex, s.hashReader(ctx, log, checkpoint))
	if err != nil {
		if stderrors.Is(err, audittlog.ErrTileRead) {
			return nil, s.tileError(log, err)
		}
		return failed("the log's published tiles don't match its checkpoint")
	}

	if err = tlog.CheckRecord(proof, checkpoint.Size, checkpoint.Root, event.LogIndex, tlog.RecordHash(eventHash[:])); err != nil {
		return failed("the event's bytes aren't at its position in the checkpoint's tree")
	}

	return &EventVerification{Verified: true, TreeSize: checkpoint.Size, SignedAt: checkpoint.Timestamp}, nil
}

func (s *service) RecoverAuditLog(ctx context.Context, input *RecoverAuditLogInput) (*RecoverAuditLogResult, error) {
	ctx, span := tracer.Start(ctx, "svc.RecoverAuditLog")
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	if !caller.IsAdminModeActivated(ctx) {
		return nil, errors.New("only system admins with admin mode activated can recover an audit log", errors.WithErrorCode(errors.EForbidden))
	}

	log, err := s.dbClient.AuditLogs.GetAuditLogByID(ctx, input.AuditLogID)
	if err != nil {
		return nil, err
	}
	if log == nil {
		return nil, errors.New("audit log not found", errors.WithErrorCode(errors.ENotFound))
	}

	published, err := s.storeHead(ctx, log)
	if err != nil {
		return nil, err
	}

	lostStart, lostEnd := log.Size, published.Size

	txContext, err := s.dbClient.Transactions.BeginTx(ctx)
	if err != nil {
		return nil, err
	}

	defer func() {
		if txErr := s.dbClient.Transactions.RollbackTx(txContext); txErr != nil {
			s.logger.WithContextFields(ctx).Errorf("failed to rollback audit log recovery transaction: %v", txErr)
		}
	}()

	// Built in the transaction, since sealing the actor's personal data may create their data key.
	event, err := audit.NewAuditLogRecoveredEvent(txContext, s.piiKeys, log, lostStart, lostEnd)
	if err != nil {
		return nil, err
	}

	// The head moves and the event is appended in one transaction, so audit_log.recovered is always the position
	// right after the lost ones. Both compare-and-swap the size, so an append that slips in between fails this.
	recovered, err := s.dbClient.AuditLogs.RecoverAuditLogHead(txContext, log, lostEnd, published.Timestamp)
	if err != nil {
		return nil, err
	}

	recovered, err = s.dbClient.AuditEvents.AppendAuditEvents(txContext, recovered, []models.AuditEvent{*event})
	if err != nil {
		return nil, err
	}

	if err = s.dbClient.Transactions.CommitTx(txContext); err != nil {
		return nil, err
	}

	// Appended straight into the log rather than by the worker, so it is counted here.
	audit.RecordAppendedEvents([]models.AuditEvent{*event})

	s.logger.WithContextFields(ctx).Infow("Recovered audit log after a database restore.",
		"logId", log.Metadata.ID, "lostStart", lostStart, "lostEnd", lostEnd)

	return &RecoverAuditLogResult{Log: recovered, LostStart: lostStart, LostEnd: lostEnd}, nil
}

// storeHead returns the checkpoint at the object store's head: the end of the log's chain of extension records,
// followed from its published size. A restore rewinds the database but not the store, so this is the head
// recovery moves to. The log workers finish every record in the store, the last one included, before they
// refuse the log, so a missing checkpoint there is a record they haven't finished yet.
func (s *service) storeHead(ctx context.Context, log *models.AuditLog) (*audittlog.Checkpoint, error) {
	end, err := audittlog.FollowExtensions(ctx, s.objectStore, log.Metadata.ID, log.PublishedSize)
	if err != nil {
		return nil, errors.Wrap(err, "failed to follow the extension records from size %d", log.PublishedSize)
	}
	if end <= log.Size {
		return nil, errors.New("the database head %d of audit log %s isn't behind the object store's head %d, so it has nothing to recover",
			log.Size, log.Metadata.ID, end, errors.WithErrorCode(errors.EInvalid))
	}

	signed, err := audittlog.ReadObject(ctx, s.objectStore, audittlog.CheckpointPath(log.Metadata.ID, end))
	if err != nil {
		if errors.ErrorCode(err) == errors.ENotFound {
			return nil, errors.New("the log workers haven't published the object store's head %d of audit log %s yet; try again shortly",
				end, log.Metadata.ID, errors.WithErrorCode(errors.EServiceUnavailable))
		}
		return nil, errors.Wrap(err, "failed to read the archived checkpoint at size %d", end)
	}

	verifiers, err := s.checkpointKeys.Verifiers(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get checkpoint verifiers")
	}

	checkpoint, err := audittlog.OpenLogCheckpoint(signed, verifiers, log.Metadata.ID, end)
	if err != nil {
		return nil, errors.Wrap(err, "the archived checkpoint at size %d doesn't verify", end)
	}

	return checkpoint, nil
}

// entriesPage reads up to limit of the positions [from, end) by keyset on log_index, where end is the client's tree
// size.
func (s *service) entriesPage(ctx context.Context, log *models.AuditLog, from, end int64, limit int) ([]LogEntry, error) {
	if from >= end {
		return []LogEntry{}, nil
	}

	rows, err := s.dbClient.AuditEvents.GetAuditEventRange(ctx, log.Metadata.ID, from, end, limit)
	if err != nil {
		return nil, err
	}

	entries := withLostPositions(rows, from, end, limit)

	// Stop early at the size cap; the client continues from the last entry.
	var size int
	for i := range entries {
		size += len(entries[i].EventBytes)
		if i > 0 && size > maxEntriesPageBytes {
			entries = entries[:i]
			break
		}
	}

	if err = s.addLostLeafHashes(ctx, log, end, entries); err != nil {
		return nil, err
	}

	return entries, nil
}

// withLostPositions merges the rows read from [from, to), in log order, with an entry for each position in the range
// that has no row, up to maxEntries entries. The read asked for at most maxEntries rows, so when it returned fewer it
// returned every row in the range, and the positions after the last one have none either.
func withLostPositions(rows []models.AuditEvent, from, to int64, maxEntries int) []LogEntry {
	position := from
	entries := make([]LogEntry, 0, min(maxEntries, len(rows)+1))

	// addLost adds an entry for each position from the current one up to stop, exclusive.
	addLost := func(stop int64) {
		for position < stop && len(entries) < maxEntries {
			entries = append(entries, LogEntry{LogIndex: position})
			position++
		}
	}

	for i := range rows {
		addLost(rows[i].LogIndex)
		if len(entries) == maxEntries {
			return entries
		}
		entries = append(entries, LogEntry{LogIndex: rows[i].LogIndex, EventBytes: rows[i].EventBytes})
		position = rows[i].LogIndex + 1
	}

	if len(rows) < maxEntries {
		addLost(to)
	}

	return entries
}

// addLostLeafHashes sets the leaf hash of every lost entry from the tiles of the checkpoint at treeSize, checked
// against its signed root. Lost positions are rare, so the checkpoint is only read when there is one.
func (s *service) addLostLeafHashes(ctx context.Context, log *models.AuditLog, treeSize int64, entries []LogEntry) error {
	var indexes []int64
	var lost []int
	for i := range entries {
		if entries[i].EventBytes == nil {
			indexes = append(indexes, tlog.StoredHashIndex(0, entries[i].LogIndex))
			lost = append(lost, i)
		}
	}

	if len(lost) == 0 {
		return nil
	}

	_, checkpoint, err := s.archivedCheckpoint(ctx, log, treeSize)
	if err != nil {
		return err
	}

	hashes, err := s.hashReader(ctx, log, checkpoint).ReadHashes(indexes)
	if err != nil {
		return s.tileError(log, err)
	}

	for j, i := range lost {
		leaf := hashes[j]
		entries[i].LostLeafHash = &leaf
	}

	return nil
}

// eventIndex returns the log index of an event in the log, or a pending result for an event still queued for it
// in the outbox.
func (s *service) eventIndex(ctx context.Context, log *models.AuditLog, eventID string) (int64, *GetInclusionProofResult, error) {
	event, err := s.dbClient.AuditEvents.GetAuditEventByID(ctx, eventID)
	if err != nil {
		return 0, nil, err
	}

	if event == nil {
		// Not sequenced yet. It is pending only if it is queued for this log: a root that owns several logs has
		// its queued rows sequenced into one of them, the one GetAuditLogForRoot returns, as the sequencer does.
		queued, qErr := s.dbClient.AuditEventOutbox.GetOutboxEventByID(ctx, eventID)
		if qErr != nil {
			return 0, nil, qErr
		}
		if queued == nil || !sameRoot(queued.RootGroupID, log.RootGroupID) {
			return 0, nil, eventNotFound(eventID)
		}

		target, tErr := s.dbClient.AuditLogs.GetAuditLogForRoot(ctx, queued.RootGroupID)
		if tErr != nil {
			return 0, nil, tErr
		}
		if target == nil || target.Metadata.ID != log.Metadata.ID {
			return 0, nil, eventNotFound(eventID)
		}

		return 0, &GetInclusionProofResult{ExpectedPublishTime: expectedPublishTime(log, log.Size)}, nil
	}

	// An event in another log, as after a migration, isn't in this one.
	if event.LogID != log.Metadata.ID {
		return 0, nil, eventNotFound(eventID)
	}

	return event.LogIndex, nil, nil
}

// consistencyProof proves the checkpoint's tree extends the tree of fromTreeSize. Sizes of zero and equal sizes
// need no hashes.
func (s *service) consistencyProof(ctx context.Context, log *models.AuditLog, checkpoint *audittlog.Checkpoint, fromTreeSize int64) (*ConsistencyProof, error) {
	result := &ConsistencyProof{FromTreeSize: fromTreeSize, ToTreeSize: checkpoint.Size, Hashes: []tlog.Hash{}}
	if fromTreeSize == 0 || fromTreeSize == checkpoint.Size {
		return result, nil
	}

	proof, err := tlog.ProveTree(checkpoint.Size, fromTreeSize, s.hashReader(ctx, log, checkpoint))
	if err != nil {
		return nil, s.tileError(log, err)
	}
	result.Hashes = proof

	return result, nil
}

// hashReader reads the tree of a published checkpoint from its tiles, checking every tile against the
// checkpoint's root, so a tile that doesn't match what was signed fails the request instead of yielding a proof.
func (s *service) hashReader(ctx context.Context, log *models.AuditLog, checkpoint *audittlog.Checkpoint) tlog.HashReader {
	return tlog.TileHashReader(checkpoint.Tree(),
		audittlog.NewObjectStoreTileReader(ctx, s.objectStore, log.Metadata.ID, audittlog.WithFullTileCache(s.tiles)))
}

// archivedCheckpoint reads the log's archived checkpoint at a tree size, which the caller has checked is at most
// the published size. Archived checkpoints never change, so they are cached once parsed.
func (s *service) archivedCheckpoint(ctx context.Context, log *models.AuditLog, treeSize int64) ([]byte, *audittlog.Checkpoint, error) {
	key := audittlog.CheckpointPath(log.Metadata.ID, treeSize)

	if cached, ok := s.checkpoints.Get(key); ok {
		return cached.signed, cached.checkpoint, nil
	}

	signed, err := audittlog.ReadObject(ctx, s.objectStore, key)
	if err != nil {
		if errors.ErrorCode(err) == errors.ENotFound {
			return nil, nil, errors.New("no checkpoint was published at tree size %d", treeSize, errors.WithErrorCode(errors.ENotFound))
		}
		return nil, nil, errors.Wrap(err, "failed to read checkpoint", errors.WithErrorCode(errors.EServiceUnavailable))
	}

	checkpoint, err := audittlog.ParseSignedCheckpoint(signed)
	if err != nil {
		return nil, nil, errors.Wrap(err, "archived checkpoint at tree size %d is malformed", treeSize)
	}
	if err = checkpoint.CheckLog(log.Metadata.ID, treeSize); err != nil {
		return nil, nil, errors.Wrap(err, "archived checkpoint at tree size %d is for another log or size", treeSize)
	}

	s.checkpoints.Put(key, archived{checkpoint: checkpoint, signed: signed})

	return signed, checkpoint, nil
}

// tileError reports a failure to read or check tiles as unavailable, which clients retry. A tile that doesn't
// match its signed checkpoint fails the same way and is logged, since it means the store or its contents changed.
func (s *service) tileError(log *models.AuditLog, err error) error {
	s.logger.Errorf("failed to read published tiles of audit log %s: %v", log.Metadata.ID, err)
	return errors.Wrap(err, "audit log tiles are temporarily unreadable", errors.WithErrorCode(errors.EServiceUnavailable))
}

// authorizedLog returns the log with the given ID after checking the caller's access to it.
func (s *service) authorizedLog(ctx context.Context, id string) (*models.AuditLog, error) {
	if _, err := auth.AuthorizeCaller(ctx); err != nil {
		return nil, err
	}

	log, err := s.dbClient.AuditLogs.GetAuditLogByID(ctx, id)
	if err != nil {
		return nil, err
	}

	if err = s.authorize(ctx, log); err != nil {
		return nil, err
	}

	return log, nil
}

// authorize checks the caller's access to a log, which may be nil when there is none: only members
// of the log's root group may read it. Callers without access are denied whether or not the log exists; system
// admins in admin mode learn that it doesn't.
func (s *service) authorize(ctx context.Context, log *models.AuditLog) error {
	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return err
	}

	if caller.IsAdminModeActivated(ctx) {
		if log == nil {
			return errors.New("audit log not found", errors.WithErrorCode(errors.ENotFound))
		}
		return nil
	}

	// Tenants only read their root's open log. Closed logs and the system log are for system admins.
	if log == nil || log.IsSystemLog() || log.ClosedAt != nil {
		return permissionDenied()
	}

	// View on the root group needs a membership on the root itself (or a role bound there): a subgroup or
	// workspace membership doesn't grant it.
	err = caller.RequirePermission(ctx, models.ViewGroupPermission, auth.WithGroupID(*log.RootGroupID))
	if code := errors.ErrorCode(err); code == errors.EForbidden || code == errors.ENotFound {
		return permissionDenied()
	}

	return err
}

// checkTreeSize requires a positive tree size at most the latest published one.
func checkTreeSize(log *models.AuditLog, treeSize int64) error {
	if treeSize <= 0 {
		return errors.New("tree_size is required and must be positive", errors.WithErrorCode(errors.EInvalid))
	}
	if treeSize > log.PublishedSize {
		return errors.New("tree_size %d is above the latest published tree size %d", treeSize, log.PublishedSize,
			errors.WithErrorCode(errors.EOutOfRange))
	}
	return nil
}

// expectedPublishTime estimates when a checkpoint will cover the position: now if one already does (the
// client's checkpoint is older than the latest), and otherwise once the log's checkpoint interval has passed.
func expectedPublishTime(log *models.AuditLog, leafIndex int64) *time.Time {
	now := time.Now().UTC()
	if leafIndex < log.PublishedSize {
		return &now
	}

	expected := now.Add(audit.CheckpointInterval)
	if log.PublishedAt != nil {
		expected = log.PublishedAt.Add(audit.CheckpointInterval)
		if expected.Before(now) {
			// Due now; integration is a few seconds behind.
			expected = now
		}
	}
	return &expected
}

func sameRoot(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func eventNotFound(eventID string) error {
	return errors.New("audit event %s not found in this log", eventID, errors.WithErrorCode(errors.ENotFound))
}

func permissionDenied() error {
	return errors.New("you don't have permission to read this audit log", errors.WithErrorCode(errors.EForbidden))
}
