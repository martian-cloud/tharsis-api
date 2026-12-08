//go:build integration

package db

import (
	"context"
	"testing"
	"time"

	"github.com/aws/smithy-go/ptr"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/gid"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models/types"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

// createSequencedAuditLog creates a log for a new root and sequences count events into it.
func createSequencedAuditLog(ctx context.Context, t *testing.T, testClient *testClient, count int) *models.AuditLog {
	t.Helper()

	rootID := uuid.NewString()
	log, err := testClient.client.AuditLogs.CreateAuditLog(ctx, rootID)
	require.NoError(t, err)

	if count == 0 {
		return log
	}

	for range count {
		createOutboxEvent(ctx, t, testClient, newOutboxEvent(rootID, "group.update", nil, &rootID, []string{rootID}))
	}

	return sequenceAll(ctx, t, testClient, log)
}

func TestGetAuditLogByID(t *testing.T) {
	ctx := t.Context()
	testClient := newTestClient(ctx, t)
	defer testClient.close(ctx)

	log, err := testClient.client.AuditLogs.CreateAuditLog(ctx, uuid.NewString())
	require.NoError(t, err)

	type testCase struct {
		name      string
		id        string
		expectLog bool
	}

	testCases := []testCase{
		{
			name:      "get resource by id",
			id:        log.Metadata.ID,
			expectLog: true,
		},
		{
			name: "resource with id not found",
			id:   nonExistentID,
		},
		{
			name: "an id that isn't a uuid matches nothing",
			id:   invalidID,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			actualLog, err := testClient.client.AuditLogs.GetAuditLogByID(ctx, test.id)
			require.NoError(t, err)

			if test.expectLog {
				require.NotNil(t, actualLog)
				assert.Equal(t, log.Metadata.ID, actualLog.Metadata.ID)
				assert.Equal(t, log.Metadata.TRN, actualLog.Metadata.TRN)
				assert.Equal(t, log.RootGroupID, actualLog.RootGroupID)
			} else {
				assert.Nil(t, actualLog)
			}
		})
	}
}

func TestGetAuditLogsByIDs(t *testing.T) {
	ctx := t.Context()
	testClient := newTestClient(ctx, t)
	defer testClient.close(ctx)

	first, err := testClient.client.AuditLogs.CreateAuditLog(ctx, uuid.NewString())
	require.NoError(t, err)
	second, err := testClient.client.AuditLogs.CreateAuditLog(ctx, uuid.NewString())
	require.NoError(t, err)

	type testCase struct {
		name      string
		ids       []string
		expectIDs []string
	}

	testCases := []testCase{
		{
			name:      "get every log in one query",
			ids:       []string{first.Metadata.ID, second.Metadata.ID},
			expectIDs: []string{first.Metadata.ID, second.Metadata.ID},
		},
		{
			name:      "ids with no log and ids that aren't uuids are left out",
			ids:       []string{first.Metadata.ID, nonExistentID, invalidID},
			expectIDs: []string{first.Metadata.ID},
		},
		{
			name: "only invalid ids match nothing",
			ids:  []string{invalidID},
		},
		{
			name: "no ids match nothing",
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			logs, err := testClient.client.AuditLogs.GetAuditLogsByIDs(ctx, test.ids)
			require.NoError(t, err)

			actualIDs := []string{}
			for _, log := range logs {
				assert.Equal(t, trn.TypeAuditLog.Build(log.GetGlobalID()), log.Metadata.TRN)
				actualIDs = append(actualIDs, log.Metadata.ID)
			}
			assert.ElementsMatch(t, test.expectIDs, actualIDs)
		})
	}
}

func TestGetAuditLogByTRN(t *testing.T) {
	ctx := t.Context()
	testClient := newTestClient(ctx, t)
	defer testClient.close(ctx)

	log, err := testClient.client.AuditLogs.CreateAuditLog(ctx, uuid.NewString())
	require.NoError(t, err)

	type testCase struct {
		expectErrorCode errors.CodeType
		name            string
		trn             string
		expectLog       bool
	}

	testCases := []testCase{
		{
			name:      "get resource by TRN",
			trn:       log.Metadata.TRN,
			expectLog: true,
		},
		{
			name: "resource with TRN not found",
			trn:  trn.TypeAuditLog.Build(gid.ToGlobalID(types.AuditLogModelType, nonExistentID)),
		},
		{
			name:            "an audit event's TRN isn't an audit log's",
			trn:             trn.TypeAuditEvent.Build(gid.ToGlobalID(types.AuditEventModelType, log.Metadata.ID)),
			expectErrorCode: errors.EInvalid,
		},
		{
			name:            "get resource with invalid TRN will return an error",
			trn:             "trn:invalid",
			expectErrorCode: errors.EInvalid,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			actualLog, err := testClient.client.AuditLogs.GetAuditLogByTRN(ctx, test.trn)

			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				return
			}

			require.NoError(t, err)

			if test.expectLog {
				require.NotNil(t, actualLog)
				assert.Equal(t, test.trn, actualLog.Metadata.TRN)
			} else {
				assert.Nil(t, actualLog)
			}
		})
	}
}

func TestGetAuditLogForRoot(t *testing.T) {
	ctx := t.Context()
	testClient := newTestClient(ctx, t)
	defer testClient.close(ctx)

	logs := testClient.client.AuditLogs

	systemLog := createSystemLog(ctx, t, testClient)

	// A root whose log was closed and replaced by a new open one.
	reopenedRoot := uuid.NewString()
	_, err := logs.CreateAuditLog(ctx, reopenedRoot)
	require.NoError(t, err)
	require.NoError(t, logs.CloseAuditLog(ctx, reopenedRoot))
	openLog, err := logs.CreateAuditLog(ctx, reopenedRoot)
	require.NoError(t, err)

	// A root with only closed logs, closed one after the other.
	closedRoot := uuid.NewString()
	_, err = logs.CreateAuditLog(ctx, closedRoot)
	require.NoError(t, err)
	require.NoError(t, logs.CloseAuditLog(ctx, closedRoot))
	lastClosedLog, err := logs.CreateAuditLog(ctx, closedRoot)
	require.NoError(t, err)
	require.NoError(t, logs.CloseAuditLog(ctx, closedRoot))

	type testCase struct {
		rootGroupID *string
		name        string
		expectLogID string
	}

	testCases := []testCase{
		{
			name:        "the open log is returned ahead of a closed one",
			rootGroupID: &reopenedRoot,
			expectLogID: openLog.Metadata.ID,
		},
		{
			name:        "the most recently closed log is returned when the root has no open log",
			rootGroupID: &closedRoot,
			expectLogID: lastClosedLog.Metadata.ID,
		},
		{
			name:        "a nil root returns the system log",
			expectLogID: systemLog.Metadata.ID,
		},
		{
			name:        "a root with no log returns nothing",
			rootGroupID: ptr.String(nonExistentID),
		},
		{
			name:        "a root id that isn't a uuid matches nothing",
			rootGroupID: ptr.String(invalidID),
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			actualLog, err := logs.GetAuditLogForRoot(ctx, test.rootGroupID)
			require.NoError(t, err)

			if test.expectLogID == "" {
				assert.Nil(t, actualLog)
				return
			}

			require.NotNil(t, actualLog)
			assert.Equal(t, test.expectLogID, actualLog.Metadata.ID)
			assert.Equal(t, test.rootGroupID, actualLog.RootGroupID)
		})
	}
}

func TestCreateAuditLog(t *testing.T) {
	ctx := t.Context()
	testClient := newTestClient(ctx, t)
	defer testClient.close(ctx)

	rootID := uuid.NewString()

	type testCase struct {
		setup           func(t *testing.T)
		name            string
		expectErrorCode errors.CodeType
		rootGroupID     string
	}

	testCases := []testCase{
		{
			name:        "successfully create resource",
			rootGroupID: rootID,
		},
		{
			name:            "create will fail because the root already has an open log",
			rootGroupID:     rootID,
			expectErrorCode: errors.EConflict,
		},
		{
			name:        "successfully create resource once the root's log is closed",
			rootGroupID: rootID,
			setup: func(t *testing.T) {
				require.NoError(t, testClient.client.AuditLogs.CloseAuditLog(ctx, rootID))
			},
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			if test.setup != nil {
				test.setup(t)
			}

			log, err := testClient.client.AuditLogs.CreateAuditLog(ctx, test.rootGroupID)

			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				return
			}

			require.NoError(t, err)
			require.NotNil(t, log)
			assert.NoError(t, uuid.Validate(log.Metadata.ID))
			assert.Equal(t, 1, log.Metadata.Version)
			assert.NotNil(t, log.Metadata.CreationTimestamp)
			assert.NotNil(t, log.Metadata.LastUpdatedTimestamp)
			assert.Equal(t, trn.TypeAuditLog.Build(log.GetGlobalID()), log.Metadata.TRN)
			assert.Equal(t, test.rootGroupID, *log.RootGroupID)
			assert.Equal(t, int64(0), log.Size)
			assert.Equal(t, int64(0), log.PublishedSize)
			assert.Nil(t, log.LastSequencedAt)
			assert.Nil(t, log.PublishedAt)
			assert.Nil(t, log.ClosedAt)
		})
	}
}

func TestCloseAuditLog(t *testing.T) {
	ctx := t.Context()
	testClient := newTestClient(ctx, t)
	defer testClient.close(ctx)

	log, err := testClient.client.AuditLogs.CreateAuditLog(ctx, uuid.NewString())
	require.NoError(t, err)

	type testCase struct {
		name          string
		rootGroupID   string
		expectVersion int
	}

	testCases := []testCase{
		{
			name:          "successfully close the root's open log",
			rootGroupID:   *log.RootGroupID,
			expectVersion: 2,
		},
		{
			name:          "closing a root with no open log changes nothing",
			rootGroupID:   *log.RootGroupID,
			expectVersion: 2,
		},
		{
			name:          "closing a root with no log at all is not an error",
			rootGroupID:   nonExistentID,
			expectVersion: 2,
		},
	}

	var closedAt *time.Time
	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			require.NoError(t, testClient.client.AuditLogs.CloseAuditLog(ctx, test.rootGroupID))

			actualLog, err := testClient.client.AuditLogs.GetAuditLogByID(ctx, log.Metadata.ID)
			require.NoError(t, err)
			require.NotNil(t, actualLog)
			require.NotNil(t, actualLog.ClosedAt)
			assert.Equal(t, test.expectVersion, actualLog.Metadata.Version)

			// The close time is set once and never moves.
			if closedAt == nil {
				closedAt = actualLog.ClosedAt
			}
			assert.Equal(t, *closedAt, *actualLog.ClosedAt)
		})
	}
}

func TestGetAuditLogsWithPendingWork(t *testing.T) {
	ctx := t.Context()
	testClient := newTestClient(ctx, t)
	defer testClient.close(ctx)

	ensureAuditPartitions(ctx, t, testClient)

	logs := testClient.client.AuditLogs

	// Queued rows, never sequenced or checkpointed.
	queuedRoot := uuid.NewString()
	queuedLog, err := logs.CreateAuditLog(ctx, queuedRoot)
	require.NoError(t, err)
	createOutboxEvent(ctx, t, testClient, newOutboxEvent(queuedRoot, "group.update", nil, nil, []string{queuedRoot}))

	// Sequenced positions not yet covered by a checkpoint.
	unpublishedLog := createSequencedAuditLog(ctx, t, testClient, 2)

	// Checkpointed just now, with one more row queued.
	publishedLog := createSequencedAuditLog(ctx, t, testClient, 2)
	published, err := logs.PublishAuditLogCheckpoint(ctx, publishedLog.Metadata.ID, publishedLog.Size, time.Now().UTC())
	require.NoError(t, err)
	require.True(t, published)
	createOutboxEvent(ctx, t, testClient, newOutboxEvent(*publishedLog.RootGroupID, "group.update", nil, nil, []string{*publishedLog.RootGroupID}))

	// A closed log still receives rows that were in flight when it closed.
	closedRoot := uuid.NewString()
	closedLog, err := logs.CreateAuditLog(ctx, closedRoot)
	require.NoError(t, err)
	require.NoError(t, logs.CloseAuditLog(ctx, closedRoot))
	createOutboxEvent(ctx, t, testClient, newOutboxEvent(closedRoot, "group.update", nil, nil, []string{closedRoot}))

	// A root that became a root again has its rows listed on its new open log, never its closed one.
	reopenedRoot := uuid.NewString()
	_, err = logs.CreateAuditLog(ctx, reopenedRoot)
	require.NoError(t, err)
	require.NoError(t, logs.CloseAuditLog(ctx, reopenedRoot))
	reopenedLog, err := logs.CreateAuditLog(ctx, reopenedRoot)
	require.NoError(t, err)
	createOutboxEvent(ctx, t, testClient, newOutboxEvent(reopenedRoot, "group.update", nil, nil, []string{reopenedRoot}))

	// The system log's rows have no root.
	systemLog := createSystemLog(ctx, t, testClient)
	createOutboxEvent(ctx, t, testClient, newSystemOutboxEvent("platform.update"))

	// Neither of these has work: an empty log, and queued rows for a root with no log.
	_ = createSequencedAuditLog(ctx, t, testClient, 0)
	noLogRoot := uuid.NewString()
	createOutboxEvent(ctx, t, testClient, newOutboxEvent(noLogRoot, "group.update", nil, nil, []string{noLogRoot}))

	type testCase struct {
		// expectCheckpointDue maps each listed log to whether its checkpoint is due. It is nil when only the count
		// is checked.
		expectCheckpointDue map[string]bool
		name                string
		checkpointInterval  time.Duration
		limit               uint
		expectCount         int
	}

	testCases := []testCase{
		{
			name:               "every log with queued rows or unpublished positions is listed",
			checkpointInterval: time.Minute,
			limit:              100,
			expectCheckpointDue: map[string]bool{
				queuedLog.Metadata.ID:      true,
				unpublishedLog.Metadata.ID: true,
				publishedLog.Metadata.ID:   false,
				closedLog.Metadata.ID:      true,
				reopenedLog.Metadata.ID:    true,
				systemLog.Metadata.ID:      true,
			},
		},
		{
			name:               "a checkpoint published within the interval is due once the interval has passed",
			checkpointInterval: -time.Hour,
			limit:              100,
			expectCheckpointDue: map[string]bool{
				queuedLog.Metadata.ID:      true,
				unpublishedLog.Metadata.ID: true,
				publishedLog.Metadata.ID:   true,
				closedLog.Metadata.ID:      true,
				reopenedLog.Metadata.ID:    true,
				systemLog.Metadata.ID:      true,
			},
		},
		{
			name:               "the limit applies to logs with queued rows and logs due for a checkpoint separately",
			checkpointInterval: time.Minute,
			limit:              1,
			expectCount:        2,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			work, err := logs.GetAuditLogsWithPendingWork(ctx, test.checkpointInterval, test.limit)
			require.NoError(t, err)

			if test.expectCheckpointDue == nil {
				assert.Len(t, work, test.expectCount)
				return
			}

			actual := map[string]bool{}
			for _, w := range work {
				_, duplicate := actual[w.Log.Metadata.ID]
				assert.False(t, duplicate, "log %s is listed more than once", w.Log.Metadata.ID)
				actual[w.Log.Metadata.ID] = w.CheckpointDue
			}
			assert.Equal(t, test.expectCheckpointDue, actual)
		})
	}
}

func TestGetAuditLogHead(t *testing.T) {
	ctx := t.Context()
	testClient := newTestClient(ctx, t)
	defer testClient.close(ctx)

	ensureAuditPartitions(ctx, t, testClient)

	emptyLog := createSequencedAuditLog(ctx, t, testClient, 0)

	sequencedLog := createSequencedAuditLog(ctx, t, testClient, 3)
	publishedAt := time.Now().UTC().Add(time.Hour).Truncate(time.Microsecond)
	published, err := testClient.client.AuditLogs.PublishAuditLogCheckpoint(ctx, sequencedLog.Metadata.ID, 2, publishedAt)
	require.NoError(t, err)
	require.True(t, published)

	type testCase struct {
		expectTimestamp     *time.Time
		name                string
		logID               string
		expectSize          int64
		expectPublishedSize int64
		expectHead          bool
	}

	testCases := []testCase{
		{
			name:       "an empty log's head",
			logID:      emptyLog.Metadata.ID,
			expectHead: true,
		},
		{
			name:                "a sequenced log's head, with a timestamp clamped to its latest published checkpoint",
			logID:               sequencedLog.Metadata.ID,
			expectHead:          true,
			expectSize:          3,
			expectPublishedSize: 2,
			expectTimestamp:     &publishedAt,
		},
		{
			name:  "resource with id not found",
			logID: nonExistentID,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			head, err := testClient.client.AuditLogs.GetAuditLogHead(ctx, test.logID)
			require.NoError(t, err)

			if !test.expectHead {
				assert.Nil(t, head)
				return
			}

			require.NotNil(t, head)
			assert.Equal(t, test.expectSize, head.Size)
			assert.Equal(t, test.expectPublishedSize, head.PublishedSize)
			assert.Equal(t, time.UTC, head.Timestamp.Location())
			if test.expectTimestamp != nil {
				assert.True(t, test.expectTimestamp.Equal(head.Timestamp), "expected %s, got %s", test.expectTimestamp, head.Timestamp)
			} else {
				assert.WithinDuration(t, time.Now(), head.Timestamp, time.Minute)
			}
		})
	}
}

func TestPublishAuditLogCheckpoint(t *testing.T) {
	ctx := t.Context()
	testClient := newTestClient(ctx, t)
	defer testClient.close(ctx)

	log, err := testClient.client.AuditLogs.CreateAuditLog(ctx, uuid.NewString())
	require.NoError(t, err)

	publishedAt := time.Now().UTC().Truncate(time.Microsecond)

	type testCase struct {
		timestamp           time.Time
		name                string
		logID               string
		size                int64
		expectPublishedSize int64
		expectUpdated       bool
	}

	testCases := []testCase{
		{
			name:                "successfully publish a checkpoint",
			logID:               log.Metadata.ID,
			size:                2,
			timestamp:           publishedAt,
			expectUpdated:       true,
			expectPublishedSize: 2,
		},
		{
			name:                "re-publishing the same size matches nothing",
			logID:               log.Metadata.ID,
			size:                2,
			timestamp:           publishedAt.Add(time.Hour),
			expectPublishedSize: 2,
		},
		{
			name:                "publishing a smaller size matches nothing",
			logID:               log.Metadata.ID,
			size:                1,
			timestamp:           publishedAt.Add(time.Hour),
			expectPublishedSize: 2,
		},
		{
			name:                "a larger size with an earlier timestamp keeps the later published time",
			logID:               log.Metadata.ID,
			size:                3,
			timestamp:           publishedAt.Add(-time.Hour),
			expectUpdated:       true,
			expectPublishedSize: 3,
		},
		{
			name:                "publishing to a log that doesn't exist matches nothing",
			logID:               nonExistentID,
			size:                10,
			timestamp:           publishedAt,
			expectPublishedSize: 3,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			updated, err := testClient.client.AuditLogs.PublishAuditLogCheckpoint(ctx, test.logID, test.size, test.timestamp)
			require.NoError(t, err)
			assert.Equal(t, test.expectUpdated, updated)

			actualLog, err := testClient.client.AuditLogs.GetAuditLogByID(ctx, log.Metadata.ID)
			require.NoError(t, err)
			require.NotNil(t, actualLog)
			assert.Equal(t, test.expectPublishedSize, actualLog.PublishedSize)
			require.NotNil(t, actualLog.PublishedAt)
			assert.True(t, publishedAt.Equal(*actualLog.PublishedAt), "expected %s, got %s", publishedAt, actualLog.PublishedAt)
		})
	}
}

func TestRecoverAuditLogHead(t *testing.T) {
	ctx := t.Context()
	testClient := newTestClient(ctx, t)
	defer testClient.close(ctx)

	ensureAuditPartitions(ctx, t, testClient)

	log := createSequencedAuditLog(ctx, t, testClient, 2)

	staleLog := *log
	staleLog.Size = 1

	unknownLog := *log
	unknownLog.Metadata.ID = nonExistentID

	publishedAt := time.Now().UTC().Add(time.Hour).Truncate(time.Microsecond)

	type testCase struct {
		log             *models.AuditLog
		publishedAt     time.Time
		name            string
		expectErrorCode errors.CodeType
		size            int64
	}

	testCases := []testCase{
		{
			name:            "recover will fail because the log's size doesn't match",
			log:             &staleLog,
			size:            5,
			publishedAt:     publishedAt,
			expectErrorCode: errors.EOptimisticLock,
		},
		{
			name:            "recover will fail because the size isn't above the head",
			log:             log,
			size:            log.Size,
			publishedAt:     publishedAt,
			expectErrorCode: errors.EOptimisticLock,
		},
		{
			name:            "recover will fail because the log doesn't exist",
			log:             &unknownLog,
			size:            5,
			publishedAt:     publishedAt,
			expectErrorCode: errors.EOptimisticLock,
		},
		{
			name:        "successfully move the head up to the archived checkpoint",
			log:         log,
			size:        5,
			publishedAt: publishedAt,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			var recovered *models.AuditLog
			err := testClient.inTx(ctx, t, func(txContext context.Context) (err error) {
				recovered, err = testClient.client.AuditLogs.RecoverAuditLogHead(txContext, test.log, test.size, test.publishedAt)
				return err
			})

			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				return
			}

			require.NoError(t, err)
			require.NotNil(t, recovered)
			assert.Equal(t, test.log.Metadata.ID, recovered.Metadata.ID)
			assert.Equal(t, test.log.Metadata.Version+1, recovered.Metadata.Version)
			assert.Equal(t, test.size, recovered.Size)
			assert.Equal(t, test.size, recovered.PublishedSize)
			require.NotNil(t, recovered.PublishedAt)
			assert.True(t, test.publishedAt.Equal(*recovered.PublishedAt))
		})
	}

	t.Run("the published time never moves back", func(t *testing.T) {
		current, err := testClient.client.AuditLogs.GetAuditLogByID(ctx, log.Metadata.ID)
		require.NoError(t, err)
		require.NotNil(t, current)

		var recovered *models.AuditLog
		require.NoError(t, testClient.inTx(ctx, t, func(txContext context.Context) (err error) {
			recovered, err = testClient.client.AuditLogs.RecoverAuditLogHead(txContext, current, current.Size+2, publishedAt.Add(-2*time.Hour))
			return err
		}))
		assert.Equal(t, current.Size+2, recovered.Size)
		require.NotNil(t, recovered.PublishedAt)
		assert.True(t, publishedAt.Equal(*recovered.PublishedAt))
	})
}

func TestGetOldestUnpublishedSequencedAt(t *testing.T) {
	ctx := t.Context()
	testClient := newTestClient(ctx, t)
	defer testClient.close(ctx)

	ensureAuditPartitions(ctx, t, testClient)

	oldest, err := testClient.client.AuditLogs.GetOldestUnpublishedSequencedAt(ctx)
	require.NoError(t, err)
	assert.Nil(t, oldest, "no log has unpublished positions")

	// The first log is sequenced in two batches, so its positions have different sequenced times, then the second.
	first := createSequencedAuditLog(ctx, t, testClient, 1)
	createOutboxEvent(ctx, t, testClient, newOutboxEvent(*first.RootGroupID, "group.update", nil, nil, []string{*first.RootGroupID}))
	first = sequenceAll(ctx, t, testClient, first)
	second := createSequencedAuditLog(ctx, t, testClient, 1)

	sequencedAt := func(log *models.AuditLog, index int64) time.Time {
		t.Helper()
		hashes, err := testClient.client.AuditEvents.GetAuditEventHashes(ctx, log.Metadata.ID, index, index+1)
		require.NoError(t, err)
		require.Len(t, hashes, 1)
		return hashes[0].SequencedAt
	}

	firstAt0, firstAt1, secondAt0 := sequencedAt(first, 0), sequencedAt(first, 1), sequencedAt(second, 0)
	require.True(t, firstAt0.Before(firstAt1))
	require.True(t, firstAt1.Before(secondAt0))

	type testCase struct {
		expectOldest *time.Time
		name         string
		publishLogID string
		publishSize  int64
	}

	testCases := []testCase{
		{
			name:         "the oldest unpublished position across every log",
			expectOldest: &firstAt0,
		},
		{
			name:         "the oldest position above a log's published checkpoint",
			publishLogID: first.Metadata.ID,
			publishSize:  1,
			expectOldest: &firstAt1,
		},
		{
			name:         "a fully published log is skipped",
			publishLogID: first.Metadata.ID,
			publishSize:  2,
			expectOldest: &secondAt0,
		},
		{
			name:         "nothing once every log is published",
			publishLogID: second.Metadata.ID,
			publishSize:  1,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			if test.publishLogID != "" {
				published, err := testClient.client.AuditLogs.PublishAuditLogCheckpoint(ctx, test.publishLogID, test.publishSize, time.Now().UTC())
				require.NoError(t, err)
				require.True(t, published)
			}

			oldest, err := testClient.client.AuditLogs.GetOldestUnpublishedSequencedAt(ctx)
			require.NoError(t, err)

			if test.expectOldest == nil {
				assert.Nil(t, oldest)
				return
			}

			require.NotNil(t, oldest)
			assert.True(t, test.expectOldest.Equal(*oldest), "expected %s, got %s", test.expectOldest, oldest)
		})
	}
}

func TestClaimAuditLogLease(t *testing.T) {
	ctx := t.Context()
	testClient := newTestClient(ctx, t)
	defer testClient.close(ctx)

	log, err := testClient.client.AuditLogs.CreateAuditLog(ctx, uuid.NewString())
	require.NoError(t, err)

	type testCase struct {
		name          string
		logID         string
		owner         string
		leaseDuration time.Duration
		expectClaimed bool
	}

	testCases := []testCase{
		{
			name:          "the first claim takes a free lease",
			logID:         log.Metadata.ID,
			owner:         "instance-a",
			leaseDuration: time.Minute,
			expectClaimed: true,
		},
		{
			name:          "another owner can't take a live lease",
			logID:         log.Metadata.ID,
			owner:         "instance-b",
			leaseDuration: time.Minute,
		},
		{
			name:          "the owner renews its lease",
			logID:         log.Metadata.ID,
			owner:         "instance-a",
			leaseDuration: time.Minute,
			expectClaimed: true,
		},
		{
			name:          "the owner renews its lease so that it has already expired",
			logID:         log.Metadata.ID,
			owner:         "instance-a",
			leaseDuration: -time.Second,
			expectClaimed: true,
		},
		{
			name:          "another owner takes an expired lease",
			logID:         log.Metadata.ID,
			owner:         "instance-b",
			leaseDuration: time.Minute,
			expectClaimed: true,
		},
		{
			name:          "a log that doesn't exist has no lease to claim",
			logID:         nonExistentID,
			owner:         "instance-a",
			leaseDuration: time.Minute,
		},
		{
			name:          "a log id that isn't a uuid has no lease to claim",
			logID:         invalidID,
			owner:         "instance-a",
			leaseDuration: time.Minute,
		},
	}

	version := log.Metadata.Version
	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			claimed, err := testClient.client.AuditLogs.ClaimAuditLogLease(ctx, test.logID, test.owner, test.leaseDuration)
			require.NoError(t, err)

			if !test.expectClaimed {
				assert.Nil(t, claimed)
				return
			}

			require.NotNil(t, claimed)
			assert.Equal(t, test.logID, claimed.Metadata.ID)
			// Every successful claim bumps the version.
			version++
			assert.Equal(t, version, claimed.Metadata.Version)
		})
	}
}
