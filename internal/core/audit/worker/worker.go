// Package worker runs the background side of the verifiable audit log: the log workers that sequence outbox
// rows into each log and integrate them into its Merkle tree (tiles and signed checkpoints in the object store),
// and partition maintenance for the event tables. Everything here runs off the request
// path; if it is down, events wait durably in the outbox and nothing is lost. The design is in
// .dev/verifiable-audit-log-design.md.
package worker

import (
	"context"
	"encoding/hex"
	"encoding/json"
	stderrors "errors"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/sign"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/events"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/maintenance"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/metric"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/audittlog"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/objectstore"
)

const (
	// fallbackPollInterval is how long an idle worker waits before it looks for work anyway. An outbox insert
	// wakes it at once (see Start), and it schedules its next cycle for the checkpoints and retries it knows are
	// coming, so this only finds work nothing announced: an insert missed while the event listener reconnected,
	// or the logs of a stopped instance once their leases expire.
	fallbackPollInterval = time.Minute
	// minCycleGap is the shortest time between the starts of two cycles, unless the first left a backlog. Every
	// instance is woken by every outbox insert, so under steady writes this keeps each to about one cycle a
	// second. It also bounds how soon a failed cycle is retried. Events appear in the UI once sequenced, so it
	// bounds their usual delay.
	minCycleGap = time.Second
	// eventErrorBackoff is how long the outbox listener waits after a subscription error before waiting again.
	eventErrorBackoff = 5 * time.Second
	// maintenanceSleep is how long the worker waits while the system is in maintenance mode.
	maintenanceSleep = 30 * time.Second
	// logLeaseDuration is how long a log's lease lasts without renewal. A stopped instance's logs move to
	// another instance once it expires.
	logLeaseDuration = 30 * time.Second
	// logLeaseRenewInterval is how often the holder renews a lease while it works.
	logLeaseRenewInterval = 10 * time.Second
	// maxLogsPerCycle bounds how many logs one cycle looks at.
	maxLogsPerCycle = 100
	// batchSize is how many outbox rows one sequencing transaction claims.
	batchSize = 500
	// maxBatchesPerLog bounds the batches one log gets per cycle, so a busy log doesn't starve the others on
	// this instance; the rest of its backlog is picked up next cycle.
	maxBatchesPerLog = 20
	// integrationLagInterval is how often the integration lag gauge is refreshed. Checkpoints are due every
	// audit.CheckpointInterval (10 minutes), so a healthy log's lag already reaches about that, and an alarm on
	// it is set well above it.
	integrationLagInterval = time.Minute
	// rootsWithoutLogCheckInterval is how often the worker looks for queued rows stamped with a root that has no
	// log. It never claims those rows, so this check is the only place they are reported.
	rootsWithoutLogCheckInterval = 10 * time.Minute
)

var (
	sequencedEventsTotal = metric.NewCounter("audit_events_sequenced_total", "Number of audit events sequenced into a log.")
	sequencerFailures    = metric.NewCounter("audit_sequencer_failures_total", "Number of failed audit log sequencing cycles or batches.")
	sequencingLag        = metric.NewGaugeVec("audit_sequencing_lag_seconds", "Age of the oldest unsequenced audit event; alarm above 60 seconds.", nil).WithLabelValues()
)

// LogWorker runs each log's worker while this instance holds the log's lease. The worker has two steps:
// sequencing assigns log indices to outbox rows, and integration appends them to the log's Merkle tree, uploads
// its tiles and publishes a signed checkpoint. Each pass first catches up with the object store's head (see
// catchUp), which refuses the log whose database head is behind it, as after a database restore: sequencing then
// would reuse the store's positions. Otherwise the steps are decoupled: a KMS or object store failure stalls
// integration and is retried, while sequencing keeps draining the outbox. The exception is a log whose catch-up
// hasn't passed yet in this process: until the store's head has been read once, a restore can't be ruled out.
type LogWorker struct {
	dbClient *db.Client
	logger   logger.Logger
	// eventLogger, when set, receives one entry per sequenced event and per published checkpoint (see
	// logEvents and logCheckpoint); nil disables it.
	eventLogger        logger.Logger
	maintenanceMonitor maintenance.Monitor
	eventManager       *events.EventManager
	// objectStore holds tiles and checkpoints. It must be the plugin's store itself, never the tracked store
	// from objectstoregc, whose janitor deletes objects that no owner row references.
	objectStore    objectstore.ObjectStore
	checkpointKeys sign.CheckpointKeyManager
	// piiKeys encrypts user actors' personal data into their events' actor_pii envelopes.
	piiKeys        *audit.PIIKeyring
	lag            prometheus.Gauge
	integrationLag prometheus.Gauge
	// integrationLagUpdatedAt is when the integration lag gauge was last refreshed; zero refreshes it at once.
	integrationLagUpdatedAt time.Time
	// rootsWithoutLogCheckedAt is when queued rows with no log were last looked for; zero looks at once.
	rootsWithoutLogCheckedAt time.Time
	// publishedTrees caches each log's latest published checkpoint known to this instance. Archived checkpoints
	// never change, so an entry stays valid for its size.
	publishedTrees map[string]*audittlog.Checkpoint
	// headChecked records the logs whose catch-up has passed in this process, so that a later store or KMS
	// failure only holds back publishing. A log found behind the store is removed until a catch-up passes again.
	headChecked map[string]bool
	// integrationRetryAt holds back a log's integration after a failure.
	integrationRetryAt map[string]time.Time
	// nextCycleAt is the soonest time the cycle in progress found that a later one has work: a checkpoint
	// coming due or a retry. It starts each cycle at fallbackPollInterval away.
	nextCycleAt time.Time
	// instanceID identifies this instance as a lease owner.
	instanceID string
}

// NewLogWorker creates a LogWorker. eventLogger, when not nil, receives every sequenced event and published
// checkpoint (see logEvents and logCheckpoint). piiKeys is required.
// instanceID must be unique to this process.
func NewLogWorker(
	logger logger.Logger,
	eventLogger logger.Logger,
	dbClient *db.Client,
	maintenanceMonitor maintenance.Monitor,
	eventManager *events.EventManager,
	objectStore objectstore.ObjectStore,
	checkpointKeys sign.CheckpointKeyManager,
	piiKeys *audit.PIIKeyring,
	instanceID string,
) *LogWorker {
	return &LogWorker{
		dbClient:           dbClient,
		logger:             logger,
		eventLogger:        eventLogger,
		maintenanceMonitor: maintenanceMonitor,
		eventManager:       eventManager,
		objectStore:        objectStore,
		checkpointKeys:     checkpointKeys,
		piiKeys:            piiKeys,
		lag:                sequencingLag,
		integrationLag:     integrationLag,
		publishedTrees:     map[string]*audittlog.Checkpoint{},
		headChecked:        map[string]bool{},
		integrationRetryAt: map[string]time.Time{},
		instanceID:         instanceID,
	}
}

// Start runs the worker in the background until ctx is done. A cycle runs at once, then whenever an outbox insert
// wakes the worker or the delay the last cycle returned is over, but no sooner than minCycleGap after the last
// one started.
func (w *LogWorker) Start(ctx context.Context) {
	w.logger.Info("audit log worker started")

	// Subscribe before the first cycle, so no insert falls between that cycle's read and the subscription.
	subscriber := w.eventManager.Subscribe([]events.Subscription{{
		Type:    events.AuditEventOutboxSubscription,
		Actions: []events.SubscriptionAction{events.CreateAction},
	}})

	// A size-1 buffer coalesces a burst of inserts, or one arriving mid-cycle, into one follow-up cycle.
	wake := make(chan struct{}, 1)

	go func() {
		defer w.eventManager.Unsubscribe(subscriber)
		w.listenForInserts(ctx, subscriber, wake)
	}()

	go func() {
		runCycles(ctx, wake, w.runCycle)
		w.logger.Info("audit log worker stopped")
	}()
}

// listenForInserts signals wake on each outbox insert until ctx is done. An insert it misses, while the event
// manager reconnects, waits for the fallback poll.
func (w *LogWorker) listenForInserts(ctx context.Context, subscriber *events.Subscriber, wake chan<- struct{}) {
	for {
		if _, err := subscriber.GetEvent(ctx); err != nil {
			if errors.IsContextCanceledError(err) {
				return
			}

			w.logger.Errorf("audit log worker failed waiting for an outbox insert: %v", err)
			select {
			case <-time.After(eventErrorBackoff):
			case <-ctx.Done():
				return
			}
			continue
		}

		select {
		case wake <- struct{}{}:
		default:
		}
	}
}

// runCycles runs cycle at once, then each time the delay it returned is over or wake is signalled, but no sooner
// than minCycleGap after the last start unless the delay was shorter, until ctx is done.
func runCycles(ctx context.Context, wake <-chan struct{}, cycle func(context.Context) time.Duration) {
	next := time.Now()
	var lastStart time.Time

	for {
		timer := time.NewTimer(time.Until(next))

		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-wake:
			timer.Stop()
			if soonest := lastStart.Add(minCycleGap); soonest.Before(next) {
				next = soonest
			}
			continue
		case <-timer.C:
		}

		lastStart = time.Now()
		next = lastStart.Add(cycle(ctx))
	}
}

// runCycle runs the worker for every log with work that this instance can lease, and returns how long to wait
// before the next cycle: zero with a backlog left, else until the soonest checkpoint or retry it found coming,
// at least minCycleGap and at most fallbackPollInterval.
func (w *LogWorker) runCycle(ctx context.Context) time.Duration {
	inMaintenance, err := w.maintenanceMonitor.InMaintenanceMode(ctx)
	if err != nil {
		w.logger.Errorf("audit log worker failed to check maintenance mode: %v", err)
		sequencerFailures.Inc()
		return minCycleGap
	}
	if inMaintenance {
		return maintenanceSleep
	}

	w.nextCycleAt = time.Now().Add(fallbackPollInterval)

	w.updateLag(ctx)
	if time.Since(w.integrationLagUpdatedAt) >= integrationLagInterval {
		w.updateIntegrationLag(ctx)
	}
	if time.Since(w.rootsWithoutLogCheckedAt) >= rootsWithoutLogCheckInterval {
		w.reportRootsWithoutLog(ctx)
	}

	logs, err := w.dbClient.AuditLogs.GetAuditLogsWithPendingWork(ctx, audit.CheckpointInterval, maxLogsPerCycle)
	if err != nil {
		w.logger.Errorf("audit log worker failed to find logs with pending work: %v", err)
		sequencerFailures.Inc()
		return minCycleGap
	}

	backlog := false
	for i := range logs {
		if ctx.Err() != nil {
			return minCycleGap
		}

		more, sErr := w.processLog(ctx, &logs[i])
		if sErr != nil {
			w.logger.Errorf("audit log worker failed to process log %s: %v", logs[i].Log.Metadata.ID, sErr)
			sequencerFailures.Inc()
			continue
		}
		backlog = backlog || more
	}

	// With a backlog left over, start the next cycle at once.
	if backlog {
		return 0
	}
	return max(minCycleGap, time.Until(w.nextCycleAt))
}

// wakeBy makes the next cycle start no later than at.
func (w *LogWorker) wakeBy(at time.Time) {
	if at.Before(w.nextCycleAt) {
		w.nextCycleAt = at
	}
}

// wakeForCheckpoint makes the next cycle start by the time the log's next checkpoint is due, when it has
// positions no checkpoint covers. log is the log as its lease last read it.
func (w *LogWorker) wakeForCheckpoint(log *models.AuditLog) {
	logID := log.Metadata.ID
	publishedSize, publishedAt := log.PublishedSize, log.PublishedAt
	// The lease's log isn't reread after a publish, so this instance's own latest checkpoint can be newer.
	if published, ok := w.publishedTrees[logID]; ok && published.Size > publishedSize {
		publishedSize, publishedAt = published.Size, &published.Timestamp
	}
	if log.Size <= publishedSize {
		return
	}

	due := time.Now()
	if publishedAt != nil {
		due = publishedAt.Add(audit.CheckpointInterval)
	}
	if retryAt := w.integrationRetryAt[logID]; retryAt.After(due) {
		due = retryAt
	}
	w.wakeBy(due)
}

// logLease is this instance's lease on one log, with the log as last read.
type logLease struct {
	log       *models.AuditLog
	renewedAt time.Time
}

// renewLease renews the lease once logLeaseRenewInterval has passed since the last renewal, or at once when
// force is set. It returns errLeaseLost if another instance has taken the lease.
func (w *LogWorker) renewLease(ctx context.Context, lease *logLease, force bool) error {
	if !force && time.Since(lease.renewedAt) < logLeaseRenewInterval {
		return nil
	}

	log, err := w.dbClient.AuditLogs.ClaimAuditLogLease(ctx, lease.log.Metadata.ID, w.instanceID, logLeaseDuration)
	if err != nil {
		return errors.Wrap(err, "failed to renew log lease")
	}
	if log == nil {
		return errLeaseLost
	}

	lease.log = log
	lease.renewedAt = time.Now()

	return nil
}

// processLog takes the log's lease and runs its worker: catch-up, sequencing, then integration when it is due. It
// returns whether a sequencing or integration backlog is left, and an error that stopped sequencing; integration
// errors are logged and counted here. A failed catch-up stops sequencing when the log is behind the store or
// hasn't passed one yet in this process, and waits out integrationRetryDelay before it is tried again.
func (w *LogWorker) processLog(ctx context.Context, candidate *db.AuditLogWork) (bool, error) {
	logID := candidate.Log.Metadata.ID
	retrying := time.Now().Before(w.integrationRetryAt[logID])
	if retrying && !w.headChecked[logID] {
		// The log stays refused until its catch-up passes, which is retried once the delay is over.
		w.wakeBy(w.integrationRetryAt[logID])
		return false, nil
	}

	claimed, err := w.dbClient.AuditLogs.ClaimAuditLogLease(ctx, logID, w.instanceID, logLeaseDuration)
	if err != nil {
		return false, errors.Wrap(err, "failed to claim log lease")
	}
	if claimed == nil {
		// Another instance holds the lease.
		return false, nil
	}

	lease := &logLease{log: claimed, renewedAt: time.Now()}

	if !retrying {
		if err = w.catchUp(ctx, lease); err != nil {
			if stderrors.Is(err, errLeaseLost) {
				return false, nil
			}

			w.integrationRetryAt[logID] = time.Now().Add(integrationRetryDelay)
			if stderrors.Is(err, errBehindStore) {
				w.headChecked[logID] = false
			}
			if !w.headChecked[logID] {
				w.wakeBy(w.integrationRetryAt[logID])
				return false, err
			}

			w.logger.Errorf("audit log worker failed to catch up log %s: %v", logID, err)
			integrationFailures.Inc()
		} else {
			w.headChecked[logID] = true
		}
	}

	more, seqErr := w.sequenceLog(ctx, lease)
	if stderrors.Is(seqErr, errLeaseLost) {
		return false, nil
	}

	if w.integrationDue(candidate, claimed, lease.log.Size) {
		integrationBacklog, iErr := w.integrateLog(ctx, lease)
		if iErr != nil && !stderrors.Is(iErr, errLeaseLost) {
			w.logger.Errorf("audit log worker failed to integrate log %s: %v", claimed.Metadata.ID, iErr)
			integrationFailures.Inc()
			w.integrationRetryAt[claimed.Metadata.ID] = time.Now().Add(integrationRetryDelay)
		}
		more = more || integrationBacklog
	}

	w.wakeForCheckpoint(lease.log)

	return more, seqErr
}

// sequenceLog sequences the log's pending events under its lease, and reports whether a backlog is left.
func (w *LogWorker) sequenceLog(ctx context.Context, lease *logLease) (bool, error) {
	for range maxBatchesPerLog {
		if ctx.Err() != nil {
			return false, nil
		}

		if err := w.renewLease(ctx, lease, false); err != nil {
			return false, err
		}

		updated, count, sErr := w.sequenceBatch(ctx, lease.log)
		if sErr != nil {
			if errors.ErrorCode(sErr) != errors.EOptimisticLock {
				return false, sErr
			}

			// Another writer appended first, which only happens when two instances briefly both think they
			// hold the lease. The whole batch rolled back; reread the head and carry on.
			log, err := w.dbClient.AuditLogs.GetAuditLogByID(ctx, lease.log.Metadata.ID)
			if err != nil {
				return false, errors.Wrap(err, "failed to reread log head")
			}
			if log == nil {
				return false, errors.New("log disappeared")
			}
			lease.log = log
			continue
		}

		lease.log = updated
		if count < batchSize {
			return false, nil
		}
	}

	return true, nil
}

// sequenceBatch claims a batch of the log's outbox rows, seals each one into its canonical bytes and hash,
// encrypting a user actor's personal data under the user's key, appends them to the log, compare-and-swaps the log's head and deletes the claimed rows, all in one
// transaction, so a crash never leaves a gap or a duplicate index and a row is sequenced at most once. It
// returns the log with its new head and the number of rows sequenced.
func (w *LogWorker) sequenceBatch(ctx context.Context, log *models.AuditLog) (*models.AuditLog, int, error) {
	txContext, err := w.dbClient.Transactions.BeginTx(ctx)
	if err != nil {
		return nil, 0, errors.Wrap(err, "failed to begin transaction")
	}

	defer func() {
		if txErr := w.dbClient.Transactions.RollbackTx(txContext); txErr != nil {
			w.logger.Errorf("failed to rollback audit sequencing transaction: %v", txErr)
		}
	}()

	queued, err := w.dbClient.AuditEventOutbox.ClaimOutboxEvents(txContext, log.RootGroupID, batchSize)
	if err != nil {
		return nil, 0, errors.Wrap(err, "failed to claim outbox events")
	}

	if len(queued) == 0 {
		return log, 0, nil
	}

	piiUserIDs, err := actorPIIUserIDs(queued)
	if err != nil {
		return nil, 0, err
	}

	piiKeys, err := w.actorPIIKeys(txContext, piiUserIDs)
	if err != nil {
		return nil, 0, err
	}

	events := make([]models.AuditEvent, len(queued))
	eventIDs := make([]string, len(queued))
	for i := range queued {
		var envelope *audit.PIIEnvelope
		if queued[i].ActorPII != nil {
			envelope = piiKeys[piiUserIDs[i]].Seal(queued[i].EventID, queued[i].ActorPII)
		}

		// The writer validated the payload and derived its search fields, so a row that can't be sealed is
		// corrupt. It fails the batch and stalls this log, which the sequencing lag alarm reports, rather than
		// being skipped and lost.
		event, sErr := audit.NewSequencedEvent(queued[i].EventID, queued[i].Payload, queued[i].LineageIDs, envelope)
		if sErr != nil {
			return nil, 0, sErr
		}
		event.ActorIP = queued[i].ActorIP

		events[i] = *event
		eventIDs[i] = queued[i].EventID
	}

	updated, err := w.dbClient.AuditEvents.AppendAuditEvents(txContext, log, events)
	if err != nil {
		return nil, 0, errors.Wrap(err, "failed to append audit events")
	}

	if err = w.dbClient.AuditEventOutbox.DeleteOutboxEvents(txContext, eventIDs); err != nil {
		return nil, 0, errors.Wrap(err, "failed to delete sequenced outbox events")
	}

	if err = w.dbClient.Transactions.CommitTx(txContext); err != nil {
		return nil, 0, errors.Wrap(err, "failed to commit sequencing transaction")
	}

	sequencedEventsTotal.Add(float64(len(queued)))
	w.logEvents(log, updated, events)

	return updated, len(queued), nil
}

// actorPIIUserIDs returns, for each outbox row with personal data, the ID of the user it belongs to, which is the
// event's actor, read from the payload; it is empty for the other rows. The writer records personal data only for
// user actors, so a row with personal data and any other actor is corrupt and fails the batch.
func actorPIIUserIDs(queued []db.AuditOutboxEvent) ([]string, error) {
	userIDs := make([]string, len(queued))
	for i := range queued {
		if queued[i].ActorPII == nil {
			continue
		}

		event, err := audit.ParseEvent(queued[i].Payload)
		if err != nil {
			return nil, errors.Wrap(err, "failed to parse outbox event %s", queued[i].EventID)
		}
		if event.Actor.Type != audit.ActorTypeUser || event.Actor.ID == "" {
			return nil, errors.New("outbox event %s has personal data but its actor isn't a user", queued[i].EventID)
		}

		userIDs[i] = event.Actor.ID
	}
	return userIDs, nil
}

// actorPIIKeys returns the live key of every user whose personal data is in the batch, creating the keys of users
// who have none yet, in the sequencing transaction. piiUserIDs are actorPIIUserIDs' result.
func (w *LogWorker) actorPIIKeys(ctx context.Context, piiUserIDs []string) (map[string]*audit.PIIKey, error) {
	userIDs := []string{}
	for _, userID := range piiUserIDs {
		if userID != "" {
			userIDs = append(userIDs, userID)
		}
	}

	if len(userIDs) == 0 {
		return map[string]*audit.PIIKey{}, nil
	}

	keys, err := w.piiKeys.LiveKeys(ctx, userIDs)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get audit PII keys")
	}

	return keys, nil
}

// logEvents writes one entry per event of a committed batch to the event logger, so that the platform's log
// pipeline (a FireLens sidecar, for example) collects audit events with no API polling. log is the head the batch
// was appended at, so its events hold the positions from log.Size up, and updated is the head after the append.
//
// It runs after the commit, so it never reports an event that was rolled back, and only the lease holder
// sequences a batch, so each event is written once. It is best effort: a crash between the commit and these
// writes loses the entries, and the log itself stays the complete record. Each entry carries the event's position
// and hash, so it can be checked against the log, and never carries PII plaintext, which isn't in the event bytes.
func (w *LogWorker) logEvents(log *models.AuditLog, updated *models.AuditLog, events []models.AuditEvent) {
	if w.eventLogger == nil {
		return
	}

	var sequencedAt string
	if updated.LastSequencedAt != nil {
		sequencedAt = updated.LastSequencedAt.UTC().Format(time.RFC3339Nano)
	}

	for i := range events {
		event := &events[i]
		w.eventLogger.Infow("Audit event sequenced.",
			"logID", log.Metadata.ID,
			"rootGroupID", log.RootGroupID,
			"logIndex", log.Size+int64(i),
			"sequencedAt", sequencedAt,
			"eventID", event.Metadata.ID,
			"eventHash", hex.EncodeToString(event.EventHash),
			// The same key the service logs use, so a search joins the two.
			"requestID", event.RequestID,
			// Raw, so the event is nested JSON in the entry rather than a quoted string.
			"event", json.RawMessage(event.EventBytes),
		)
	}
}

// updateLag sets the sequencing lag metric from the oldest unsequenced event.
func (w *LogWorker) updateLag(ctx context.Context) {
	oldest, err := w.dbClient.AuditEventOutbox.GetOldestOutboxEventTime(ctx)
	if err != nil {
		w.logger.Errorf("audit log worker failed to read sequencing lag: %v", err)
		return
	}

	if oldest == nil {
		w.lag.Set(0)
		return
	}

	w.lag.Set(time.Since(*oldest).Seconds())
}

// reportRootsWithoutLog logs an error for each root that queued rows are stamped with but that has no log. Every
// root gets its log in the transaction that makes it a root, so a root without one is a bug, such as a group
// inserted outside the group service. Its rows stay queued, and are sequenced once the root has a log.
func (w *LogWorker) reportRootsWithoutLog(ctx context.Context) {
	roots, err := w.dbClient.AuditEventOutbox.GetRootsWithoutLog(ctx)
	if err != nil {
		w.logger.Errorf("audit log worker failed to look for queued audit events with no log: %v", err)
		return
	}
	w.rootsWithoutLogCheckedAt = time.Now()

	for _, root := range roots {
		if root.RootGroupID == nil {
			w.logger.Errorw("queued audit events can't be sequenced: there is no system audit log",
				"queuedEvents", root.EventCount)
			continue
		}
		w.logger.Errorw("queued audit events can't be sequenced: their root group has no audit log",
			"rootGroupID", *root.RootGroupID,
			"queuedEvents", root.EventCount)
	}
}
