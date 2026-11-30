package worker

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	stderrors "errors"
	"strings"
	"testing"
	"time"

	"github.com/aws/smithy-go/ptr"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/maintenance"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/plugin/secret"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/audittlog"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
	"go.uber.org/zap/zapcore"
	"golang.org/x/mod/sumdb/tlog"
)

const instanceID = "instance-1"

type workerMocks struct {
	logs         *db.MockAuditLogs
	outbox       *db.MockAuditEventOutbox
	events       *db.MockAuditEvents
	transactions *db.MockTransactions
	store        *memStore
	keys         *testKeys
	piiKeys      *db.MockAuditPIIKeys
	piiKeyring   *audit.PIIKeyring
}

// newTestPIIKeyring returns a keyring whose intermediate data key is a fixed test key, stored unencrypted as the no-op
// secret manager plugin stores it, reading keys from piiKeys.
func newTestPIIKeyring(t *testing.T, piiKeys *db.MockAuditPIIKeys) *audit.PIIKeyring {
	t.Helper()
	wrapped := []byte(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32)))
	intermediateDataKeys := db.NewMockIntermediateDataKeys(t)
	intermediateDataKeys.On("GetActiveIntermediateDataKey", mock.Anything, db.IntermediateDataKeyUsageAuditPII).
		Return(&db.IntermediateDataKey{ID: "8b1c2d3e-4f5a-4b6c-8d7e-9f0a1b2c3d4e", KeyUsage: db.IntermediateDataKeyUsageAuditPII, WrappedKey: wrapped}, nil).Once()

	keyring := audit.NewPIIKeyring(&db.Client{AuditPIIKeys: piiKeys, IntermediateDataKeys: intermediateDataKeys}, &secret.NoopManager{}, "")
	require.NoError(t, keyring.Load(context.Background()))
	return keyring
}

func newTestWorker(t *testing.T) (*LogWorker, *workerMocks) {
	mocks := &workerMocks{
		logs:         db.NewMockAuditLogs(t),
		outbox:       db.NewMockAuditEventOutbox(t),
		events:       db.NewMockAuditEvents(t),
		transactions: db.NewMockTransactions(t),
	}

	mocks.transactions.On("BeginTx", mock.Anything).Return(context.Background(), nil).Maybe()
	mocks.transactions.On("RollbackTx", mock.Anything).Return(nil).Maybe()

	mocks.store = newMemStore()
	mocks.keys = newTestKeys(t)
	mocks.piiKeys = db.NewMockAuditPIIKeys(t)
	mocks.piiKeyring = newTestPIIKeyring(t, mocks.piiKeys)

	testLogger, _ := logger.NewForTest()
	worker := NewLogWorker(testLogger, nil, &db.Client{
		AuditLogs:        mocks.logs,
		AuditEventOutbox: mocks.outbox,
		AuditEvents:      mocks.events,
		Transactions:     mocks.transactions,
	}, maintenance.NewMockMonitor(t), nil, mocks.store, mocks.keys, mocks.piiKeyring, instanceID)
	worker.lag = prometheus.NewGauge(prometheus.GaugeOpts{Name: "test_lag"})
	worker.integrationLag = prometheus.NewGauge(prometheus.GaugeOpts{Name: "test_integration_lag"})

	return worker, mocks
}

// testPayload is a queued event: the sequencer derives the event's search columns from it.
const testPayload = `{"action":"namespace_membership.update","actor":{"auth":{"admin_mode":true,"method":"user_session"},` +
	`"id":"1f6b9a20-3c4d-4e5f-8a9b-0c1d2e3f4a5b","type":"user"},"occurred_at":"2026-11-09T12:00:00.000000Z",` +
	`"outcome":{"result":"denied"},"request_id":"req-1","targets":[{"id":"4d5e6f7a-8b9c-4d0e-8f1a-2b3c4d5e6f7a","type":"namespace_membership"}]}`

// queued returns outbox rows with the given event IDs.
func queued(ids ...string) []db.AuditOutboxEvent {
	result := make([]db.AuditOutboxEvent, len(ids))
	for i, id := range ids {
		result[i] = db.AuditOutboxEvent{
			EventID:    id,
			LineageIDs: []string{"2a3b4c5d-6e7f-4a8b-9c0d-1e2f3a4b5c6d"},
			ActorIP:    ptr.String("203.0.113.7"),
			Payload:    []byte(testPayload),
		}
	}
	return result
}

// sealed matches the events AppendAuditEvents gets for the given outbox rows: in order, with the event ID added
// to the bytes and the hash set.
func sealed(ids ...string) interface{} {
	return mock.MatchedBy(func(events []models.AuditEvent) bool {
		if len(events) != len(ids) {
			return false
		}
		for i, event := range events {
			want, wantHash, err := audit.SealEvent([]byte(testPayload), ids[i], nil)
			if err != nil || event.Metadata.ID != ids[i] || string(event.EventBytes) != string(want) || string(event.EventHash) != string(wantHash) {
				return false
			}
			// The search columns come from the event's bytes, and the lineage and client IP from the outbox row.
			if event.ActorIP == nil || *event.ActorIP != "203.0.113.7" {
				return false
			}
			if event.Action != "namespace_membership.update" || event.ActorType != "user" || *event.ActorID != "1f6b9a20-3c4d-4e5f-8a9b-0c1d2e3f4a5b" ||
				event.OutcomeResult != "denied" || !event.AdminMode || *event.RequestID != "req-1" ||
				len(event.TargetIDs) != 1 || event.TargetIDs[0] != "4d5e6f7a-8b9c-4d0e-8f1a-2b3c4d5e6f7a" ||
				event.GroupID != nil || len(event.LineageIDs) != 1 || !event.OccurredAt.Equal(time.Date(2026, 11, 9, 12, 0, 0, 0, time.UTC)) {
				return false
			}
		}
		return true
	})
}

// putArchived archives a checkpoint at the log's published size, which each pass's catch-up reads.
func putArchived(t *testing.T, mocks *workerMocks, logID string, size int64) {
	t.Helper()
	signed, err := audittlog.SignCheckpoint(&audittlog.Checkpoint{
		Origin: audittlog.Origin(logID), Size: size, Root: tlog.RecordHash([]byte("root")), Timestamp: time.UnixMilli(1).UTC(),
	}, mocks.keys.signer)
	require.NoError(t, err)
	mocks.store.put(audittlog.CheckpointPath(logID, size), signed)
}

func TestSequenceLog(t *testing.T) {
	// The log was checkpointed moments ago, so only sequencing runs.
	log := &models.AuditLog{Metadata: models.ResourceMetadata{ID: "log-1"}, RootGroupID: ptr.String("root-1"), Size: 7,
		PublishedSize: 7, PublishedAt: ptr.Time(time.Now())}

	t.Run("sequences a batch, compare-and-swaps the head and deletes the rows in one transaction", func(t *testing.T) {
		worker, mocks := newTestWorker(t)
		putArchived(t, mocks, "log-1", 7)

		mocks.logs.On("ClaimAuditLogLease", mock.Anything, "log-1", instanceID, logLeaseDuration).Return(log, nil).Once()
		mocks.outbox.On("ClaimOutboxEvents", mock.Anything, ptr.String("root-1"), uint(batchSize)).Return(queued("e1", "e2"), nil).Once()
		mocks.events.On("AppendAuditEvents", mock.Anything, log, sealed("e1", "e2")).
			Return(&models.AuditLog{Metadata: models.ResourceMetadata{ID: "log-1"}, RootGroupID: ptr.String("root-1"), Size: 9}, nil).Once()
		mocks.outbox.On("DeleteOutboxEvents", mock.Anything, []string{"e1", "e2"}).Return(nil).Once()
		mocks.transactions.On("CommitTx", mock.Anything).Return(nil).Once()

		more, err := worker.processLog(context.Background(), &db.AuditLogWork{Log: *log})
		require.NoError(t, err)
		assert.False(t, more)
	})

	t.Run("encrypts a user actor's personal data under the user's key, creating it on first use", func(t *testing.T) {
		worker, mocks := newTestWorker(t)
		putArchived(t, mocks, "log-1", 7)

		// testPayload's actor, whose key the worker reads from the payload.
		const userID = "1f6b9a20-3c4d-4e5f-8a9b-0c1d2e3f4a5b"
		plaintext := []byte(`{"email":"jane@example.com","ip":"203.0.113.7","username":"jane"}`)
		rows := queued("e1", "e2")
		rows[0].ActorPII = plaintext

		// The user has no key yet, so the worker creates one in the sequencing transaction.
		var created *db.AuditPIIKey
		mocks.piiKeys.On("GetLiveKeys", mock.Anything, []string{userID}).Return([]db.AuditPIIKey{}, nil).Once()
		mocks.piiKeys.On("CreateKey", mock.Anything, mock.MatchedBy(func(key *db.AuditPIIKey) bool {
			return key.UserID == userID && key.IntermediateDataKeyID == "8b1c2d3e-4f5a-4b6c-8d7e-9f0a1b2c3d4e" && len(key.WrappedDEK) > 0
		})).Return(func(_ context.Context, key *db.AuditPIIKey) (*db.AuditPIIKey, error) {
			created = &db.AuditPIIKey{ID: "5a6b7c8d-9e0f-4a1b-8c2d-3e4f5a6b7c8d", UserID: key.UserID,
				IntermediateDataKeyID: key.IntermediateDataKeyID, WrappedDEK: key.WrappedDEK}
			return created, nil
		}).Once()

		var appended []models.AuditEvent
		mocks.logs.On("ClaimAuditLogLease", mock.Anything, "log-1", instanceID, logLeaseDuration).Return(log, nil).Once()
		mocks.outbox.On("ClaimOutboxEvents", mock.Anything, ptr.String("root-1"), uint(batchSize)).Return(rows, nil).Once()
		mocks.events.On("AppendAuditEvents", mock.Anything, log, mock.Anything).
			Run(func(args mock.Arguments) { appended = args.Get(2).([]models.AuditEvent) }).
			Return(&models.AuditLog{Metadata: models.ResourceMetadata{ID: "log-1"}, RootGroupID: ptr.String("root-1"), Size: 9}, nil).Once()
		mocks.outbox.On("DeleteOutboxEvents", mock.Anything, []string{"e1", "e2"}).Return(nil).Once()
		mocks.transactions.On("CommitTx", mock.Anything).Return(nil).Once()

		_, err := worker.processLog(context.Background(), &db.AuditLogWork{Log: *log})
		require.NoError(t, err)
		require.Len(t, appended, 2)

		// The event bytes hold only ciphertext, and the user's key decrypts it.
		assert.NotContains(t, string(appended[0].EventBytes), "jane")
		event, err := audit.ParseEvent(appended[0].EventBytes)
		require.NoError(t, err)
		require.NotNil(t, event.ActorPII)
		assert.Equal(t, created.ID, event.ActorPII.KID)

		mocks.piiKeys.On("GetKeyByID", mock.Anything, created.ID).Return(created, nil).Once()
		key, err := mocks.piiKeyring.KeyByID(context.Background(), created.ID)
		require.NoError(t, err)
		require.NotNil(t, key)
		pii, err := key.Open("e1", userID, event.ActorPII)
		require.NoError(t, err)
		assert.Equal(t, &audit.ActorPII{Username: "jane", Email: "jane@example.com", IP: "203.0.113.7"}, pii)

		// Sealing is deterministic, so sealing the row again, as after a database restore, gives the same bytes.
		again, _, err := audit.SealEvent(rows[0].Payload, "e1", key.Seal("e1", plaintext))
		require.NoError(t, err)
		assert.Equal(t, string(appended[0].EventBytes), string(again))

		// An event with no personal data has no envelope.
		other, err := audit.ParseEvent(appended[1].EventBytes)
		require.NoError(t, err)
		assert.Nil(t, other.ActorPII)
	})

	t.Run("fails the batch for a row with personal data whose actor isn't a user", func(t *testing.T) {
		worker, mocks := newTestWorker(t)
		putArchived(t, mocks, "log-1", 7)

		rows := queued("e1")
		rows[0].Payload = []byte(strings.Replace(testPayload, `"type":"user"`, `"type":"service_account"`, 1))
		rows[0].ActorPII = []byte(`{"username":"jane"}`)

		mocks.logs.On("ClaimAuditLogLease", mock.Anything, "log-1", instanceID, logLeaseDuration).Return(log, nil).Once()
		mocks.outbox.On("ClaimOutboxEvents", mock.Anything, ptr.String("root-1"), uint(batchSize)).Return(rows, nil).Once()

		_, err := worker.processLog(context.Background(), &db.AuditLogWork{Log: *log})
		require.ErrorContains(t, err, "its actor isn't a user")
	})

	t.Run("logs each committed event at its position", func(t *testing.T) {
		worker, mocks := newTestWorker(t)
		putArchived(t, mocks, "log-1", 7)

		eventLogger, entries := logger.NewForTest()
		worker.eventLogger = eventLogger

		sequencedAt := time.Date(2026, 11, 9, 12, 0, 1, 500, time.UTC)
		mocks.logs.On("ClaimAuditLogLease", mock.Anything, "log-1", instanceID, logLeaseDuration).Return(log, nil).Once()
		mocks.outbox.On("ClaimOutboxEvents", mock.Anything, ptr.String("root-1"), uint(batchSize)).Return(queued("e1", "e2"), nil).Once()
		mocks.events.On("AppendAuditEvents", mock.Anything, log, sealed("e1", "e2")).
			Return(&models.AuditLog{Metadata: models.ResourceMetadata{ID: "log-1"}, RootGroupID: ptr.String("root-1"), Size: 9,
				LastSequencedAt: &sequencedAt}, nil).Once()
		mocks.outbox.On("DeleteOutboxEvents", mock.Anything, []string{"e1", "e2"}).Return(nil).Once()
		mocks.transactions.On("CommitTx", mock.Anything).Return(nil).Once()

		_, err := worker.processLog(context.Background(), &db.AuditLogWork{Log: *log})
		require.NoError(t, err)

		logged := entries.All()
		require.Len(t, logged, 2)
		for i, id := range []string{"e1", "e2"} {
			wantBytes, wantHash, sErr := audit.SealEvent([]byte(testPayload), id, nil)
			require.NoError(t, sErr)

			fields := logged[i].ContextMap()
			assert.Equal(t, "Audit event sequenced.", logged[i].Message)
			assert.Equal(t, "log-1", fields["logID"])
			assert.Equal(t, "root-1", fields["rootGroupID"])
			assert.Equal(t, int64(7+i), fields["logIndex"])
			assert.Equal(t, "2026-11-09T12:00:01.0000005Z", fields["sequencedAt"])
			assert.Equal(t, id, fields["eventID"])
			assert.Equal(t, hex.EncodeToString(wantHash), fields["eventHash"])
			assert.Equal(t, "req-1", fields["requestID"])
			assert.Equal(t, json.RawMessage(wantBytes), fields["event"])
		}
	})

	t.Run("logs nothing when the batch doesn't commit", func(t *testing.T) {
		worker, mocks := newTestWorker(t)
		putArchived(t, mocks, "log-1", 7)

		eventLogger, entries := logger.NewForTest()
		worker.eventLogger = eventLogger

		mocks.logs.On("ClaimAuditLogLease", mock.Anything, "log-1", instanceID, logLeaseDuration).Return(log, nil).Once()
		mocks.outbox.On("ClaimOutboxEvents", mock.Anything, ptr.String("root-1"), uint(batchSize)).Return(queued("e1"), nil).Once()
		mocks.events.On("AppendAuditEvents", mock.Anything, log, sealed("e1")).
			Return(&models.AuditLog{Metadata: models.ResourceMetadata{ID: "log-1"}, RootGroupID: ptr.String("root-1"), Size: 8}, nil).Once()
		mocks.outbox.On("DeleteOutboxEvents", mock.Anything, []string{"e1"}).Return(nil).Once()
		mocks.transactions.On("CommitTx", mock.Anything).Return(stderrors.New("connection reset")).Once()

		_, err := worker.processLog(context.Background(), &db.AuditLogWork{Log: *log})
		require.Error(t, err)
		assert.Empty(t, entries.All())
	})

	t.Run("skips a log whose lease another instance holds", func(t *testing.T) {
		worker, mocks := newTestWorker(t)
		putArchived(t, mocks, "log-1", 7)

		mocks.logs.On("ClaimAuditLogLease", mock.Anything, "log-1", instanceID, logLeaseDuration).Return(nil, nil).Once()

		more, err := worker.processLog(context.Background(), &db.AuditLogWork{Log: *log})
		require.NoError(t, err)
		assert.False(t, more)
	})

	t.Run("a full batch continues from the new head", func(t *testing.T) {
		worker, mocks := newTestWorker(t)
		putArchived(t, mocks, "log-1", 7)

		full := make([]string, batchSize)
		for i := range full {
			full[i] = "e"
		}
		advanced := &models.AuditLog{Metadata: models.ResourceMetadata{ID: "log-1"}, RootGroupID: ptr.String("root-1"), Size: 7 + batchSize}

		mocks.logs.On("ClaimAuditLogLease", mock.Anything, "log-1", instanceID, logLeaseDuration).Return(log, nil).Once()
		mocks.outbox.On("ClaimOutboxEvents", mock.Anything, ptr.String("root-1"), uint(batchSize)).Return(queued(full...), nil).Once()
		mocks.events.On("AppendAuditEvents", mock.Anything, log, mock.Anything).Return(advanced, nil).Once()
		mocks.outbox.On("DeleteOutboxEvents", mock.Anything, mock.Anything).Return(nil).Once()
		mocks.transactions.On("CommitTx", mock.Anything).Return(nil).Once()

		// The second batch appends at the head the first one returned.
		mocks.outbox.On("ClaimOutboxEvents", mock.Anything, ptr.String("root-1"), uint(batchSize)).Return(queued("e3"), nil).Once()
		mocks.events.On("AppendAuditEvents", mock.Anything, advanced, sealed("e3")).
			Return(&models.AuditLog{Metadata: models.ResourceMetadata{ID: "log-1"}, Size: 8 + batchSize}, nil).Once()
		mocks.outbox.On("DeleteOutboxEvents", mock.Anything, []string{"e3"}).Return(nil).Once()
		mocks.transactions.On("CommitTx", mock.Anything).Return(nil).Once()

		more, err := worker.processLog(context.Background(), &db.AuditLogWork{Log: *log})
		require.NoError(t, err)
		assert.False(t, more)
	})

	t.Run("a lost compare-and-swap rolls back and retries from the reread head", func(t *testing.T) {
		worker, mocks := newTestWorker(t)
		putArchived(t, mocks, "log-1", 7)

		reread := &models.AuditLog{Metadata: models.ResourceMetadata{ID: "log-1"}, RootGroupID: ptr.String("root-1"), Size: 8}

		mocks.logs.On("ClaimAuditLogLease", mock.Anything, "log-1", instanceID, logLeaseDuration).Return(log, nil).Once()
		mocks.outbox.On("ClaimOutboxEvents", mock.Anything, ptr.String("root-1"), uint(batchSize)).Return(queued("e1"), nil).Once()
		mocks.events.On("AppendAuditEvents", mock.Anything, log, sealed("e1")).Return(nil, db.ErrOptimisticLockError).Once()
		mocks.logs.On("GetAuditLogByID", mock.Anything, "log-1").Return(reread, nil).Once()

		mocks.outbox.On("ClaimOutboxEvents", mock.Anything, ptr.String("root-1"), uint(batchSize)).Return(queued("e1"), nil).Once()
		mocks.events.On("AppendAuditEvents", mock.Anything, reread, sealed("e1")).Return(&models.AuditLog{Size: 9}, nil).Once()
		mocks.outbox.On("DeleteOutboxEvents", mock.Anything, []string{"e1"}).Return(nil).Once()
		mocks.transactions.On("CommitTx", mock.Anything).Return(nil).Once()

		more, err := worker.processLog(context.Background(), &db.AuditLogWork{Log: *log})
		require.NoError(t, err)
		assert.False(t, more)

		// Nothing was deleted or committed for the failed batch.
		mocks.outbox.AssertNumberOfCalls(t, "DeleteOutboxEvents", 1)
		mocks.transactions.AssertNumberOfCalls(t, "CommitTx", 1)
	})

	t.Run("a row that can't be sealed fails the batch instead of being skipped", func(t *testing.T) {
		worker, mocks := newTestWorker(t)
		putArchived(t, mocks, "log-1", 7)

		corrupt := queued("e1")
		corrupt[0].Payload = []byte(`not json`)

		mocks.logs.On("ClaimAuditLogLease", mock.Anything, "log-1", instanceID, logLeaseDuration).Return(log, nil).Once()
		mocks.outbox.On("ClaimOutboxEvents", mock.Anything, ptr.String("root-1"), uint(batchSize)).Return(corrupt, nil).Once()

		_, err := worker.processLog(context.Background(), &db.AuditLogWork{Log: *log})
		require.Error(t, err)
		mocks.events.AssertNotCalled(t, "AppendAuditEvents", mock.Anything, mock.Anything, mock.Anything)
		mocks.outbox.AssertNotCalled(t, "DeleteOutboxEvents", mock.Anything, mock.Anything)
	})

	t.Run("an empty outbox commits nothing", func(t *testing.T) {
		worker, mocks := newTestWorker(t)
		putArchived(t, mocks, "log-1", 7)

		mocks.logs.On("ClaimAuditLogLease", mock.Anything, "log-1", instanceID, logLeaseDuration).Return(log, nil).Once()
		mocks.outbox.On("ClaimOutboxEvents", mock.Anything, ptr.String("root-1"), uint(batchSize)).Return(queued(), nil).Once()

		more, err := worker.processLog(context.Background(), &db.AuditLogWork{Log: *log})
		require.NoError(t, err)
		assert.False(t, more)
	})

	t.Run("the system log claims the rows with no root", func(t *testing.T) {
		worker, mocks := newTestWorker(t)
		putArchived(t, mocks, "system-log", 3)

		systemLog := &models.AuditLog{Metadata: models.ResourceMetadata{ID: "system-log"}, Size: 3, PublishedSize: 3, PublishedAt: ptr.Time(time.Now())}

		mocks.logs.On("ClaimAuditLogLease", mock.Anything, "system-log", instanceID, logLeaseDuration).Return(systemLog, nil).Once()
		mocks.outbox.On("ClaimOutboxEvents", mock.Anything, (*string)(nil), uint(batchSize)).Return(queued("e1"), nil).Once()
		mocks.events.On("AppendAuditEvents", mock.Anything, systemLog, sealed("e1")).
			Return(&models.AuditLog{Metadata: models.ResourceMetadata{ID: "system-log"}, Size: 4}, nil).Once()
		mocks.outbox.On("DeleteOutboxEvents", mock.Anything, []string{"e1"}).Return(nil).Once()
		mocks.transactions.On("CommitTx", mock.Anything).Return(nil).Once()

		more, err := worker.processLog(context.Background(), &db.AuditLogWork{Log: *systemLog})
		require.NoError(t, err)
		assert.False(t, more)
	})
}

func TestRunCycleSkipsMaintenanceMode(t *testing.T) {
	worker, _ := newTestWorker(t)

	monitor := maintenance.NewMockMonitor(t)
	monitor.On("InMaintenanceMode", mock.Anything).Return(true, nil)
	worker.maintenanceMonitor = monitor

	assert.Equal(t, maintenanceSleep, worker.runCycle(context.Background()))
}

func TestRunCycleReportsBacklog(t *testing.T) {
	worker, mocks := newTestWorker(t)

	monitor := maintenance.NewMockMonitor(t)
	monitor.On("InMaintenanceMode", mock.Anything).Return(false, nil)
	worker.maintenanceMonitor = monitor

	oldest := time.Now().Add(-time.Minute)
	mocks.outbox.On("GetOldestOutboxEventTime", mock.Anything).Return(&oldest, nil)
	mocks.outbox.On("GetRootsWithoutLog", mock.Anything).Return([]db.OutboxRootWithoutLog{}, nil)
	mocks.logs.On("GetOldestUnpublishedSequencedAt", mock.Anything).Return(nil, nil)
	mocks.logs.On("GetAuditLogsWithPendingWork", mock.Anything, audit.CheckpointInterval, uint(maxLogsPerCycle)).Return([]db.AuditLogWork{}, nil)

	// An idle cycle waits out the fallback poll.
	assert.InDelta(t, fallbackPollInterval, worker.runCycle(context.Background()), float64(time.Second))
}

func TestWakeForCheckpoint(t *testing.T) {
	now := time.Now()
	// A checkpoint that comes due 20 s from now, before the fallback poll.
	publishedAt := now.Add(20*time.Second - audit.CheckpointInterval)
	recent := now.Add(-10 * time.Second)

	tests := []struct {
		log       models.AuditLog
		published *audittlog.Checkpoint
		retryAt   time.Time
		want      time.Time
		name      string
	}{
		{
			name: "every position is published",
			log:  models.AuditLog{Size: 5, PublishedSize: 5, PublishedAt: &publishedAt},
			want: now.Add(fallbackPollInterval),
		},
		{
			name: "due one checkpoint interval after the last",
			log:  models.AuditLog{Size: 7, PublishedSize: 5, PublishedAt: &publishedAt},
			want: now.Add(20 * time.Second),
		},
		{
			name: "due after the fallback poll",
			log:  models.AuditLog{Size: 7, PublishedSize: 5, PublishedAt: &recent},
			want: now.Add(fallbackPollInterval),
		},
		{
			name: "never published is due now",
			log:  models.AuditLog{Size: 2},
			want: now,
		},
		{
			name:    "held back by a retry",
			log:     models.AuditLog{Size: 7, PublishedSize: 5, PublishedAt: &publishedAt},
			retryAt: now.Add(55 * time.Second),
			want:    now.Add(55 * time.Second),
		},
		{
			name:      "published by this instance since the lease read the log",
			log:       models.AuditLog{Size: 7, PublishedSize: 5, PublishedAt: &publishedAt},
			published: &audittlog.Checkpoint{Size: 7, Timestamp: now},
			want:      now.Add(fallbackPollInterval),
		},
		{
			name:      "sequenced past this instance's latest checkpoint",
			log:       models.AuditLog{Size: 9, PublishedSize: 5, PublishedAt: &publishedAt},
			published: &audittlog.Checkpoint{Size: 7, Timestamp: now.Add(30*time.Second - audit.CheckpointInterval)},
			want:      now.Add(30 * time.Second),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			worker, _ := newTestWorker(t)
			worker.nextCycleAt = now.Add(fallbackPollInterval)
			test.log.Metadata.ID = testLogID
			if test.published != nil {
				worker.publishedTrees[testLogID] = test.published
			}
			worker.integrationRetryAt[testLogID] = test.retryAt

			worker.wakeForCheckpoint(&test.log)

			assert.WithinDuration(t, test.want, worker.nextCycleAt, 50*time.Millisecond)
		})
	}
}

func TestRunCycles(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	wake := make(chan struct{}, 1)
	starts := make(chan time.Time, 10)
	// The first cycle asks for a long wait, which a wake cuts to minCycleGap; the second leaves a backlog, so the
	// third starts at once.
	delays := []time.Duration{time.Hour, 0, time.Hour}

	done := make(chan struct{})
	go func() {
		defer close(done)
		runCycles(ctx, wake, func(context.Context) time.Duration {
			starts <- time.Now()
			delay := delays[0]
			delays = delays[1:]
			return delay
		})
	}()

	first := <-starts
	wake <- struct{}{}
	second := <-starts
	third := <-starts

	assert.GreaterOrEqual(t, second.Sub(first), minCycleGap, "a wake doesn't start a cycle sooner than minCycleGap")
	assert.Less(t, second.Sub(first), minCycleGap+500*time.Millisecond)
	assert.Less(t, third.Sub(second), 100*time.Millisecond, "a backlog starts the next cycle at once")

	// A wake right after a cycle waits out the gap; cancelling stops the loop first.
	wake <- struct{}{}
	cancel()
	<-done
	assert.Empty(t, starts)
}

func TestRunCycleRefreshesIntegrationLagOncePerInterval(t *testing.T) {
	worker, mocks := newTestWorker(t)

	monitor := maintenance.NewMockMonitor(t)
	monitor.On("InMaintenanceMode", mock.Anything).Return(false, nil)
	worker.maintenanceMonitor = monitor

	mocks.outbox.On("GetOldestOutboxEventTime", mock.Anything).Return(nil, nil)
	mocks.outbox.On("GetRootsWithoutLog", mock.Anything).Return([]db.OutboxRootWithoutLog{}, nil)
	mocks.logs.On("GetAuditLogsWithPendingWork", mock.Anything, audit.CheckpointInterval, uint(maxLogsPerCycle)).Return([]db.AuditLogWork{}, nil)

	// A failed read is retried on the next cycle.
	mocks.logs.On("GetOldestUnpublishedSequencedAt", mock.Anything).Return(nil, assert.AnError).Once()
	worker.runCycle(context.Background())
	assert.True(t, worker.integrationLagUpdatedAt.IsZero())

	// A successful read isn't repeated until the interval has passed.
	mocks.logs.On("GetOldestUnpublishedSequencedAt", mock.Anything).Return(nil, nil).Once()
	worker.runCycle(context.Background())
	worker.runCycle(context.Background())
	mocks.logs.AssertNumberOfCalls(t, "GetOldestUnpublishedSequencedAt", 2)

	worker.integrationLagUpdatedAt = time.Now().Add(-integrationLagInterval)
	mocks.logs.On("GetOldestUnpublishedSequencedAt", mock.Anything).Return(nil, nil).Once()
	worker.runCycle(context.Background())
	mocks.logs.AssertNumberOfCalls(t, "GetOldestUnpublishedSequencedAt", 3)
}

func TestRunCycleReportsRootsWithoutLog(t *testing.T) {
	worker, mocks := newTestWorker(t)
	testLogger, entries := logger.NewForTest()
	worker.logger = testLogger

	monitor := maintenance.NewMockMonitor(t)
	monitor.On("InMaintenanceMode", mock.Anything).Return(false, nil)
	worker.maintenanceMonitor = monitor

	mocks.outbox.On("GetOldestOutboxEventTime", mock.Anything).Return(nil, nil)
	mocks.logs.On("GetOldestUnpublishedSequencedAt", mock.Anything).Return(nil, nil)
	mocks.logs.On("GetAuditLogsWithPendingWork", mock.Anything, audit.CheckpointInterval, uint(maxLogsPerCycle)).Return([]db.AuditLogWork{}, nil)

	// A failed lookup is logged and retried on the next cycle.
	mocks.outbox.On("GetRootsWithoutLog", mock.Anything).Return(nil, assert.AnError).Once()
	worker.runCycle(context.Background())
	assert.True(t, worker.rootsWithoutLogCheckedAt.IsZero())
	require.Equal(t, 1, entries.FilterMessageSnippet("failed to look for queued audit events with no log").Len())

	// Each root without a log is reported with its queued row count, including a missing system log.
	mocks.outbox.On("GetRootsWithoutLog", mock.Anything).Return([]db.OutboxRootWithoutLog{
		{RootGroupID: nil, EventCount: 2},
		{RootGroupID: ptr.String("root-1"), EventCount: 3},
	}, nil).Once()
	worker.runCycle(context.Background())

	system := entries.FilterMessage("queued audit events can't be sequenced: there is no system audit log").All()
	require.Len(t, system, 1)
	assert.Equal(t, zapcore.ErrorLevel, system[0].Level)
	assert.Equal(t, int64(2), system[0].ContextMap()["queuedEvents"])

	root := entries.FilterMessage("queued audit events can't be sequenced: their root group has no audit log").All()
	require.Len(t, root, 1)
	assert.Equal(t, zapcore.ErrorLevel, root[0].Level)
	assert.Equal(t, "root-1", root[0].ContextMap()["rootGroupID"])
	assert.Equal(t, int64(3), root[0].ContextMap()["queuedEvents"])

	// The check isn't repeated until the interval has passed.
	worker.runCycle(context.Background())
	mocks.outbox.AssertNumberOfCalls(t, "GetRootsWithoutLog", 2)

	worker.rootsWithoutLogCheckedAt = time.Now().Add(-rootsWithoutLogCheckInterval)
	mocks.outbox.On("GetRootsWithoutLog", mock.Anything).Return([]db.OutboxRootWithoutLog{}, nil).Once()
	worker.runCycle(context.Background())
	mocks.outbox.AssertNumberOfCalls(t, "GetRootsWithoutLog", 3)
}
