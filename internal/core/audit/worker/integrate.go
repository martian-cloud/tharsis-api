package worker

import (
	"bytes"
	"context"
	"encoding/base64"
	stderrors "errors"
	"time"

	"golang.org/x/mod/sumdb/tlog"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/metric"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/audittlog"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/objectstore"
)

const (
	// integrationRetryDelay is how long a log waits after a failed integration before it is tried again, so a
	// KMS or object store outage isn't retried every poll.
	integrationRetryDelay = 30 * time.Second
	// tilesPerLeaseRenewal is how many tile uploads may run between lease renewal checks.
	tilesPerLeaseRenewal = 100
	// maxPositionsPerPass bounds how many positions one integration pass appends, so a backlog left by a long KMS
	// outage is published in steps that each fit in memory and in a lease. 65536 positions is 256 full tiles.
	maxPositionsPerPass = 1 << 16
)

// Reasons a publish is refused as a possible security incident. Each is a label value of
// audit_publish_self_check_failures_total.
const (
	incidentTileConflict     = "tile_conflict"
	incidentCheckpointFork   = "checkpoint_fork"
	incidentSelfCheck        = "self_check"
	incidentMissingPositions = "missing_positions"
	incidentPreviousTree     = "previous_checkpoint"
	incidentExtension        = "extension_record"
)

var (
	checkpointsPublished = metric.NewCounter("audit_checkpoints_published_total", "Number of audit log checkpoints signed and published.")
	integrationFailures  = metric.NewCounter("audit_integration_failures_total", "Number of failed audit log integration passes.")
	selfCheckFailures    = metric.NewCounterVec("audit_publish_self_check_failures_total",
		"Number of audit log publishes refused as a possible security incident, by reason. Any increase pages security.", []string{"reason"})
	behindStoreFailures = metric.NewCounter("audit_behind_store_failures_total",
		"Number of times a log was refused because its database head is behind the object store's head, as after a database restore.")
	integrationLag = metric.NewGaugeVec("audit_integration_lag_seconds",
		"Age of the oldest sequenced audit event not yet covered by a published checkpoint; alarm above 20 minutes.", nil).WithLabelValues()
)

// errLeaseLost stops an integration pass when another instance took the log's lease. It isn't a failure.
var errLeaseLost = errors.New("log lease lost")

// errBehindStore refuses a log whose database head is behind the object store's head, as after a database
// restore. It stops sequencing as well as publishing.
var errBehindStore = errors.New("database head is behind the object store's head")

// integrationDue reports whether the log has positions above its published checkpoint, its last checkpoint is at
// least audit.CheckpointInterval old, and it isn't waiting out a failed integration. candidate is the log as it was
// listed, with the checkpoint interval judged on the database clock; published is the log as its lease was
// claimed: only this worker changes the published head while it holds the lease.
func (w *LogWorker) integrationDue(candidate *db.AuditLogWork, published *models.AuditLog, size int64) bool {
	if size <= published.PublishedSize {
		return false
	}
	// A checkpoint published between listing and claiming makes the due flag stale.
	if !candidate.CheckpointDue || !sameTime(candidate.Log.PublishedAt, published.PublishedAt) {
		return false
	}
	return time.Now().After(w.integrationRetryAt[published.Metadata.ID])
}

func sameTime(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Equal(*b)
}

// integrateLog runs the integration step under the log's lease. It writes the positions sequenced since the
// latest published checkpoint to the store as the extension record of the published size, create-if-absent,
// then finishes it: uploads the tiles built from it, checks them, signs a checkpoint, archives it write-once and
// publishes it. The record comes first, so every tile in the store is covered by a record that rebuilds it. Any
// failure after the record is written leaves it for the next pass's catch-up to finish.
//
// A pass appends at most maxPositionsPerPass positions. It reports whether it stopped short of the head, so the
// rest is published on the next pass.
func (w *LogWorker) integrateLog(ctx context.Context, lease *logLease) (bool, error) {
	logID := lease.log.Metadata.ID

	// The head and its timestamp are read fresh on every pass, never reused from an earlier attempt.
	head, err := w.dbClient.AuditLogs.GetAuditLogHead(ctx, logID)
	if err != nil {
		return false, errors.Wrap(err, "failed to read log head")
	}
	if head == nil {
		return false, errors.New("log disappeared")
	}
	if head.Size <= head.PublishedSize {
		return false, nil
	}

	previous, err := w.publishedCheckpoint(ctx, logID, head.PublishedSize)
	if err != nil {
		return false, err
	}

	size, timestamp := head.Size, head.Timestamp
	readEnd := size
	capped := size-head.PublishedSize > maxPositionsPerPass
	if capped {
		// One more position is read for its sequencing time.
		size = head.PublishedSize + maxPositionsPerPass
		readEnd = size + 1
	}

	rows, err := w.readEventHashes(ctx, logID, head.PublishedSize, readEnd)
	if err != nil {
		return false, err
	}
	if capped {
		// Every position at or above a checkpoint's size must be sequenced after its timestamp. Short of the
		// head, that is the sequencing time of the first position left out, which positions are sequenced in
		// order of, and which is at or after the previous checkpoint's timestamp for the same reason.
		timestamp = rows[len(rows)-1].SequencedAt
		rows = rows[:len(rows)-1]
	}
	// The signed note carries milliseconds. Truncating down keeps the claim above, and makes the timestamp
	// published to the database the one in the note. It never moves before the previous checkpoint's, whose
	// timestamp was truncated the same way.
	timestamp = timestamp.Truncate(time.Millisecond)
	if timestamp.Before(previous.Timestamp) {
		timestamp = previous.Timestamp
	}

	extension := &audittlog.Extension{
		Origin:      audittlog.Origin(logID),
		From:        head.PublishedSize,
		Timestamp:   timestamp,
		EventHashes: make([][]byte, len(rows)),
	}
	for i := range rows {
		extension.EventHashes[i] = rows[i].EventHash
	}

	if err = w.renewLease(ctx, lease, false); err != nil {
		return false, err
	}

	written, err := w.writeExtension(ctx, logID, extension)
	if err != nil {
		return false, err
	}
	if !written {
		// Another worker wrote this size's extension first. A tree has only one, so this pass stops and the
		// next one's catch-up finishes and publishes the record that is there.
		return true, nil
	}

	checkpoint, err := w.finishExtension(ctx, lease, previous, extension)
	if err != nil {
		return false, err
	}

	if err = w.publish(ctx, lease.log, checkpoint); err != nil {
		return false, err
	}

	return capped, nil
}

// catchUp runs on every pass before the log is sequenced. It follows the log's chain of extension records from
// its published size to the store's head. Normally there is no record there, and it costs one read. A record
// there is a publish that stopped part way, which it finishes and publishes. After a database restore, it is
// the first of the extensions the restore rewound past: those whose positions the database still has are
// published, and the rest are finished in the store only, so that their tiles and checkpoints exist for
// recovery. The log is then refused with errBehindStore until a system admin recovers it
// (auditproof.Service.RecoverAuditLog), since sequencing would give the store's positions to other events.
func (w *LogWorker) catchUp(ctx context.Context, lease *logLease) error {
	logID := lease.log.Metadata.ID
	size, from := lease.log.Size, lease.log.PublishedSize

	previous, err := w.publishedCheckpoint(ctx, logID, from)
	if err != nil {
		return err
	}

	for {
		extension, rErr := w.readExtension(ctx, logID, from)
		if rErr != nil {
			return rErr
		}
		if extension == nil {
			break
		}

		// The archived checkpoint is the last thing written to the store for a record, so a record that has
		// one is finished there.
		checkpoint, aErr := w.archivedCheckpoint(ctx, logID, extension.To(), incidentCheckpointFork)
		if aErr != nil {
			return aErr
		}
		if checkpoint == nil {
			if err = w.checkExtensionRows(ctx, logID, extension, size); err != nil {
				return err
			}
			if checkpoint, err = w.finishExtension(ctx, lease, previous, extension); err != nil {
				return err
			}
		}

		if extension.To() <= size {
			if err = w.publish(ctx, lease.log, checkpoint); err != nil {
				return err
			}
		}

		previous, from = checkpoint, extension.To()
	}

	if from > size {
		behindStoreFailures.Inc()
		return errors.Wrap(errBehindStore, "database head %d is behind the object store's head %d, as after a database restore; "+
			"recover it with the AuditLogs RecoverAuditLog RPC", size, from)
	}

	return nil
}

// readExtension reads the log's extension record of the tree of size from, or nil when there is none. A record
// that isn't one of this log and size is refused as an incident.
func (w *LogWorker) readExtension(ctx context.Context, logID string, from int64) (*audittlog.Extension, error) {
	extension, err := audittlog.ReadExtension(ctx, w.objectStore, logID, from)
	if err != nil {
		if stderrors.Is(err, audittlog.ErrMalformedExtension) {
			return nil, w.incident(incidentExtension, logID, "the extension record at size %d is malformed: %v", from, err)
		}
		return nil, errors.Wrap(err, "failed to read extension record at size %d", from)
	}
	return extension, nil
}

// writeExtension writes an extension record create-if-absent, and reports whether this call wrote it.
func (w *LogWorker) writeExtension(ctx context.Context, logID string, extension *audittlog.Extension) (bool, error) {
	data, err := extension.Marshal()
	if err != nil {
		return false, errors.Wrap(err, "failed to encode extension record at size %d", extension.From)
	}

	err = w.objectStore.UploadObject(ctx, audittlog.ExtensionPath(logID, extension.From), bytes.NewReader(data), objectstore.WithIfAbsent())
	if err == nil {
		return true, nil
	}
	if stderrors.Is(err, objectstore.ErrObjectExists) {
		return false, nil
	}
	return false, errors.Wrap(err, "failed to write extension record at size %d", extension.From)
}

// checkExtensionRows checks a record against the rows the database has for its positions, those below size.
// The record was built from those rows, so a difference means one of them was changed.
func (w *LogWorker) checkExtensionRows(ctx context.Context, logID string, extension *audittlog.Extension, size int64) error {
	end := min(extension.To(), size)
	if end <= extension.From {
		return nil
	}

	rows, err := w.readEventHashes(ctx, logID, extension.From, end)
	if err != nil {
		return err
	}

	for i := range rows {
		if !bytes.Equal(rows[i].EventHash, extension.EventHashes[i]) {
			return w.incident(incidentExtension, logID, "the extension record at size %d doesn't match the event hash at position %d",
				extension.From, rows[i].LogIndex)
		}
	}

	return nil
}

// finishExtension builds the tiles of an extension record on the previous checkpoint's tree, uploads them,
// checks them, and signs and archives a checkpoint of the result, which it returns. Every step is
// create-if-absent from the record alone, so finishing a record again, from any worker, writes the same bytes.
func (w *LogWorker) finishExtension(ctx context.Context, lease *logLease, previous *audittlog.Checkpoint, extension *audittlog.Extension) (*audittlog.Checkpoint, error) {
	logID := lease.log.Metadata.ID
	if extension.From != previous.Size {
		return nil, errors.New("extension record from size %d doesn't extend the checkpoint at size %d", extension.From, previous.Size)
	}
	size := extension.To()

	// Old hashes are read through a tile reader checked against the previous checkpoint's root, so the tree is
	// never extended from tiles that don't match what was signed.
	root, tiles, err := audittlog.ExtendTree(previous.Tree(), audittlog.NewObjectStoreTileReader(ctx, w.objectStore, logID), extension.EventHashes)
	if err != nil {
		return nil, errors.Wrap(err, "failed to extend tree from size %d to %d", extension.From, size)
	}

	for i, tile := range tiles {
		if i%tilesPerLeaseRenewal == 0 {
			if err = w.renewLease(ctx, lease, false); err != nil {
				return nil, err
			}
		}
		if err = w.uploadTile(ctx, logID, tile); err != nil {
			return nil, err
		}
	}

	// Self-check before signing: read the tiles back from the store with a fresh reader and check, through
	// tile hash verification against the new root, that every new leaf is its event's hash and that the new
	// tree is consistent with the previous checkpoint. A failure to read a tile is the store's, and is retried;
	// a tile that is missing or doesn't check is refused as an incident.
	newTree := tlog.Tree{N: size, Hash: root}
	if err = audittlog.CheckExtension(previous.Tree(), newTree, audittlog.NewObjectStoreTileReader(ctx, w.objectStore, logID), extension.EventHashes); err != nil {
		if stderrors.Is(err, audittlog.ErrTileRead) {
			return nil, errors.Wrap(err, "failed to read back published tiles at size %d", size)
		}
		return nil, w.incident(incidentSelfCheck, logID, "published tiles fail the self-check at size %d (root %s): %v", size, hashString(root), err)
	}

	// The lease is renewed right before signing, so a worker that has lost it doesn't sign. Correctness doesn't
	// depend on this: a stale worker can only sign the tree of a record that is already written.
	if err = w.renewLease(ctx, lease, true); err != nil {
		return nil, err
	}

	signer, err := w.checkpointKeys.Signer(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get checkpoint signer")
	}

	checkpoint := &audittlog.Checkpoint{
		Origin:    audittlog.Origin(logID),
		Size:      size,
		Root:      root,
		Timestamp: extension.Timestamp,
	}

	signed, err := audittlog.SignCheckpoint(checkpoint, signer)
	if err != nil {
		return nil, errors.Wrap(err, "failed to sign checkpoint at size %d", size)
	}

	return w.archiveCheckpoint(ctx, logID, checkpoint, signed)
}

// publish compare-and-swaps the log's published head up to an archived checkpoint. A head already at or past
// it was published by another worker, and is left as it is.
func (w *LogWorker) publish(ctx context.Context, log *models.AuditLog, checkpoint *audittlog.Checkpoint) error {
	logID := log.Metadata.ID
	updated, err := w.dbClient.AuditLogs.PublishAuditLogCheckpoint(ctx, logID, checkpoint.Size, checkpoint.Timestamp)
	if err != nil {
		return errors.Wrap(err, "failed to publish checkpoint at size %d", checkpoint.Size)
	}

	w.publishedTrees[logID] = checkpoint
	if updated {
		checkpointsPublished.Inc()
		w.logCheckpoint(ctx, log, checkpoint)
	}

	return nil
}

// logCheckpoint writes a published checkpoint's signed note to the event logger, next to the events it covers.
// The log pipeline then holds a copy of every checkpoint outside the platform, which a verifier can later check
// the log against: a rewritten log can't produce consistency proofs to checkpoints it already signed.
//
// The note is read back from the archive rather than taken from this pass, because an adopted duplicate is a
// different signature of the same tree, and the archived note is the one the API serves. Only the worker whose
// compare-and-swap moved the head logs it, so each checkpoint is logged once, except that catch-up after a
// database restore publishes, and logs, the checkpoints the restore rewound past a second time. Like logEvents
// it is best effort: a failed read is reported to the application log and the checkpoint stays published.
func (w *LogWorker) logCheckpoint(ctx context.Context, log *models.AuditLog, checkpoint *audittlog.Checkpoint) {
	if w.eventLogger == nil {
		return
	}

	signed, err := audittlog.ReadObject(ctx, w.objectStore, audittlog.CheckpointPath(log.Metadata.ID, checkpoint.Size))
	if err != nil {
		w.logger.Errorf("audit log worker failed to read checkpoint at size %d of log %s for the event log: %v",
			checkpoint.Size, log.Metadata.ID, err)
		return
	}

	w.eventLogger.Infow("Audit checkpoint published.",
		"logID", log.Metadata.ID,
		"rootGroupID", log.RootGroupID,
		"treeSize", checkpoint.Size,
		"rootHash", hashString(checkpoint.Root),
		"timestamp", checkpoint.Timestamp.UTC().Format(time.RFC3339Nano),
		// The C2SP signed note, verbatim, so it can be verified with the published checkpoint keys.
		"checkpoint", string(signed),
	)
}

// publishedCheckpoint returns the log's archived checkpoint at its published size, or an empty checkpoint for
// size zero. It is the tree the next checkpoint extends, so it must exist.
func (w *LogWorker) publishedCheckpoint(ctx context.Context, logID string, size int64) (*audittlog.Checkpoint, error) {
	if size == 0 {
		return &audittlog.Checkpoint{Origin: audittlog.Origin(logID)}, nil
	}

	// Archived checkpoints never change, so one read at this size is good for as long as the process runs.
	if cached, ok := w.publishedTrees[logID]; ok && cached.Size == size {
		return cached, nil
	}

	checkpoint, err := w.archivedCheckpoint(ctx, logID, size, incidentPreviousTree)
	if err != nil {
		return nil, err
	}
	if checkpoint == nil {
		return nil, w.incident(incidentPreviousTree, logID, "the published checkpoint at size %d is missing from the archive", size)
	}

	w.publishedTrees[logID] = checkpoint

	return checkpoint, nil
}

// archivedCheckpoint returns the log's archived checkpoint at size, verified against the checkpoint keys, or nil
// when there is none. One that doesn't verify, or names another log or size, is refused as an incident with the
// given reason.
func (w *LogWorker) archivedCheckpoint(ctx context.Context, logID string, size int64, reason string) (*audittlog.Checkpoint, error) {
	signed, err := audittlog.ReadObject(ctx, w.objectStore, audittlog.CheckpointPath(logID, size))
	if err != nil {
		if errors.ErrorCode(err) == errors.ENotFound {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to read archived checkpoint at size %d", size)
	}

	verifiers, err := w.checkpointKeys.Verifiers(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get checkpoint verifiers")
	}

	checkpoint, err := audittlog.OpenLogCheckpoint(signed, verifiers, logID, size)
	if err != nil {
		return nil, w.incident(reason, logID, "the archived checkpoint at size %d doesn't verify: %v", size, err)
	}

	return checkpoint, nil
}

// readEventHashes reads the event hashes of positions [start, end), which must all be present: positions above
// the published checkpoint can't have expired, so a gap means rows are missing.
func (w *LogWorker) readEventHashes(ctx context.Context, logID string, start, end int64) ([]db.AuditEventHash, error) {
	rows, err := w.dbClient.AuditEvents.GetAuditEventHashes(ctx, logID, start, end)
	if err != nil {
		return nil, errors.Wrap(err, "failed to read event hashes from %d to %d", start, end)
	}

	for i, row := range rows {
		if row.LogIndex != start+int64(i) {
			return nil, w.incident(incidentMissingPositions, logID, "position %d is missing between %d and %d", start+int64(i), start, end)
		}
	}

	if int64(len(rows)) != end-start {
		return nil, w.incident(incidentMissingPositions, logID, "found %d of the %d positions between %d and %d", len(rows), end-start, start, end)
	}

	return rows, nil
}

// uploadTile uploads a tile create-if-absent. An existing tile with the same bytes is a retry or a stale worker,
// and is fine; one with different bytes would mean two histories, and is refused as an incident.
func (w *LogWorker) uploadTile(ctx context.Context, logID string, tile audittlog.TileData) error {
	path := audittlog.TilePath(logID, tile.Tile)

	err := w.objectStore.UploadObject(ctx, path, bytes.NewReader(tile.Data), objectstore.WithIfAbsent())
	if err == nil {
		return nil
	}
	if !stderrors.Is(err, objectstore.ErrObjectExists) {
		return errors.Wrap(err, "failed to upload tile %s", path)
	}

	existing, err := audittlog.ReadObject(ctx, w.objectStore, path)
	if err != nil {
		return errors.Wrap(err, "failed to read existing tile %s", path)
	}
	if !bytes.Equal(existing, tile.Data) {
		return w.incident(incidentTileConflict, logID, "tile %s already exists with different contents", path)
	}

	return nil
}

// archiveCheckpoint uploads the signed checkpoint to the archive create-if-absent, and returns the checkpoint that
// is archived. If a checkpoint already exists at the size, it is a duplicate signature of the same tree when its
// origin, size and root match, and it is adopted with its own timestamp: the published timestamp must be the one
// in the note that is public. A different tree at the same size is a fork.
func (w *LogWorker) archiveCheckpoint(ctx context.Context, logID string, checkpoint *audittlog.Checkpoint, signed []byte) (*audittlog.Checkpoint, error) {
	err := w.objectStore.UploadObject(ctx, audittlog.CheckpointPath(logID, checkpoint.Size), bytes.NewReader(signed), objectstore.WithIfAbsent())
	if err == nil {
		return checkpoint, nil
	}
	if !stderrors.Is(err, objectstore.ErrObjectExists) {
		return nil, errors.Wrap(err, "failed to archive checkpoint at size %d", checkpoint.Size)
	}

	existing, err := w.archivedCheckpoint(ctx, logID, checkpoint.Size, incidentCheckpointFork)
	if err != nil {
		return nil, err
	}
	if existing == nil || !existing.SameTree(checkpoint) {
		return nil, w.incident(incidentCheckpointFork, logID, "the archived checkpoint at size %d isn't the log's tree with root %s",
			checkpoint.Size, hashString(checkpoint.Root))
	}

	return existing, nil
}

// incident records a publish refused as a possible security incident and returns it as an error, so the log
// keeps failing each pass and the integration lag alarm fires too. Nothing is repaired automatically.
func (w *LogWorker) incident(reason string, logID string, format string, args ...any) error {
	selfCheckFailures.WithLabelValues(reason).Inc()

	err := errors.New(format, args...)
	w.logger.Errorf("SECURITY: audit log %s publish refused (%s): %v", logID, reason, err)

	return errors.Wrap(err, "audit log publish refused (%s)", reason)
}

// updateIntegrationLag sets the integration lag metric from the oldest position not covered by a published
// checkpoint. A failed read leaves the last refresh time alone, so the next cycle tries again.
func (w *LogWorker) updateIntegrationLag(ctx context.Context) {
	oldest, err := w.dbClient.AuditLogs.GetOldestUnpublishedSequencedAt(ctx)
	if err != nil {
		w.logger.Errorf("audit log worker failed to read integration lag: %v", err)
		return
	}
	w.integrationLagUpdatedAt = time.Now()

	if oldest == nil {
		w.integrationLag.Set(0)
		return
	}

	w.integrationLag.Set(time.Since(*oldest).Seconds())
}

func hashString(h tlog.Hash) string {
	return base64.StdEncoding.EncodeToString(h[:])
}
