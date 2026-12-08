//go:build integration

package db

import (
	"context"
	"crypto/sha256"
	"fmt"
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
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/pagination"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

// auditEventOrder is the fixed, newest-first order GetAuditEvents reads in, as a sortableField for the shared
// pagination tests. GetAuditEvents takes no sort option.
type auditEventOrder string

func (o auditEventOrder) getValue() string {
	return string(o)
}

func (o auditEventOrder) getFieldDescriptor() *pagination.FieldDescriptor {
	return &pagination.FieldDescriptor{Key: string(o)}
}

func (o auditEventOrder) getSortDirection() pagination.SortDirection {
	return pagination.DescSort
}

// newSealedEvent returns a sealed event that was never queued, for appending directly.
func newSealedEvent(rootID string, lineageIDs []string) models.AuditEvent {
	event := newOutboxEvent(rootID, "group.update", nil, &lineageIDs[len(lineageIDs)-1], lineageIDs)
	event.EventID = uuid.Must(uuid.NewV7()).String()
	return sealForTest(event)
}

// logIndexes returns the log positions of the given events, in order.
func logIndexes(events []models.AuditEvent) []int64 {
	indexes := []int64{}
	for _, event := range events {
		indexes = append(indexes, event.LogIndex)
	}
	return indexes
}

// countLineageRows returns how many audit_event_lineage rows the log has.
func countLineageRows(ctx context.Context, t *testing.T, testClient *testClient, logID string) int {
	t.Helper()
	var count int
	require.NoError(t, testClient.client.conn.QueryRow(ctx, "SELECT count(*) FROM audit_event_lineage WHERE log_id = $1", logID).Scan(&count))
	return count
}

func TestAppendAuditEvents(t *testing.T) {
	ctx := t.Context()
	testClient := newTestClient(ctx, t)
	defer testClient.close(ctx)

	ensureAuditPartitions(ctx, t, testClient)

	tree := createAuditTestTree(ctx, t, testClient)
	rootID, subID, wsID := tree.root.Metadata.ID, tree.sub.Metadata.ID, tree.workspace.Metadata.ID

	log, err := testClient.client.AuditLogs.CreateAuditLog(ctx, rootID)
	require.NoError(t, err)

	staleLog := *log
	unknownLog := *log
	unknownLog.Metadata.ID = nonExistentID

	type testCase struct {
		// log is the log to append to; nil appends to the log as the previous case left it.
		log               *models.AuditLog
		name              string
		expectErrorCode   errors.CodeType
		events            []models.AuditEvent
		expectSize        int64
		expectLineageRows int
	}

	testCases := []testCase{
		{
			name:       "appending no events leaves the log unchanged",
			events:     []models.AuditEvent{},
			expectSize: 0,
		},
		{
			name: "successfully append events at the head",
			events: []models.AuditEvent{
				newSealedEvent(rootID, []string{rootID}),
				newSealedEvent(rootID, []string{rootID, subID}),
				newSealedEvent(rootID, []string{rootID, subID, wsID}),
			},
			expectSize: 3,
			// The root gets no lineage row: one for the subgroup event, two for the workspace event.
			expectLineageRows: 3,
		},
		{
			name:              "successfully append a second batch after the first",
			events:            []models.AuditEvent{newSealedEvent(rootID, []string{rootID, subID})},
			expectSize:        4,
			expectLineageRows: 4,
		},
		{
			name:            "append will fail because another writer moved the head",
			log:             &staleLog,
			events:          []models.AuditEvent{newSealedEvent(rootID, []string{rootID})},
			expectErrorCode: errors.EOptimisticLock,
		},
		{
			name:            "append will fail because the log doesn't exist",
			log:             &unknownLog,
			events:          []models.AuditEvent{newSealedEvent(rootID, []string{rootID})},
			expectErrorCode: errors.EOptimisticLock,
		},
	}

	current := log
	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			target := test.log
			if target == nil {
				target = current
			}

			var updated *models.AuditLog
			err := testClient.inTx(ctx, t, func(txContext context.Context) (err error) {
				updated, err = testClient.client.AuditEvents.AppendAuditEvents(txContext, target, test.events)
				return err
			})

			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				return
			}

			require.NoError(t, err)
			require.NotNil(t, updated)
			assert.Equal(t, test.expectSize, updated.Size)
			assert.Equal(t, test.expectLineageRows, countLineageRows(ctx, t, testClient, log.Metadata.ID))

			if len(test.events) == 0 {
				assert.Equal(t, current, updated)
				return
			}

			assert.Equal(t, current.Metadata.Version+1, updated.Metadata.Version)
			require.NotNil(t, updated.LastSequencedAt)
			if current.LastSequencedAt != nil {
				assert.False(t, updated.LastSequencedAt.Before(*current.LastSequencedAt), "sequenced_at never decreases along the log")
			}

			// The batch lands at the positions from the old head, all sequenced at the log's new last sequenced time.
			appended, err := testClient.client.AuditEvents.GetAuditEventRange(ctx, log.Metadata.ID, current.Size, updated.Size, 100)
			require.NoError(t, err)
			require.Len(t, appended, len(test.events))
			for i, event := range appended {
				assert.Equal(t, current.Size+int64(i), event.LogIndex)
				assert.Equal(t, test.events[i].Metadata.ID, event.Metadata.ID)
				assert.Equal(t, test.events[i].EventBytes, event.EventBytes)
				assert.Equal(t, test.events[i].EventHash, event.EventHash)
				assert.Equal(t, test.events[i].LineageIDs, event.LineageIDs)
				assert.Equal(t, *updated.LastSequencedAt, *event.Metadata.CreationTimestamp)
			}

			current = updated
		})
	}
}

func TestGetAuditEventHashes(t *testing.T) {
	ctx := t.Context()
	testClient := newTestClient(ctx, t)
	defer testClient.close(ctx)

	ensureAuditPartitions(ctx, t, testClient)

	log := createSequencedAuditLog(ctx, t, testClient, 4)
	otherLog := createSequencedAuditLog(ctx, t, testClient, 1)

	type testCase struct {
		name          string
		logID         string
		expectIndexes []int64
		start         int64
		end           int64
	}

	testCases := []testCase{
		{
			name:          "every position of the log",
			logID:         log.Metadata.ID,
			start:         0,
			end:           4,
			expectIndexes: []int64{0, 1, 2, 3},
		},
		{
			name:          "a range within the log",
			logID:         log.Metadata.ID,
			start:         1,
			end:           3,
			expectIndexes: []int64{1, 2},
		},
		{
			name:          "a range past the head returns only the positions that exist",
			logID:         log.Metadata.ID,
			start:         3,
			end:           10,
			expectIndexes: []int64{3},
		},
		{
			name:          "a range entirely past the head",
			logID:         log.Metadata.ID,
			start:         4,
			end:           10,
			expectIndexes: []int64{},
		},
		{
			name:          "an empty range",
			logID:         log.Metadata.ID,
			start:         2,
			end:           2,
			expectIndexes: []int64{},
		},
		{
			name:          "an inverted range",
			logID:         log.Metadata.ID,
			start:         3,
			end:           1,
			expectIndexes: []int64{},
		},
		{
			name:          "a log that doesn't exist",
			logID:         nonExistentID,
			start:         0,
			end:           4,
			expectIndexes: []int64{},
		},
		{
			name:          "another log's positions",
			logID:         otherLog.Metadata.ID,
			start:         0,
			end:           4,
			expectIndexes: []int64{0},
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			hashes, err := testClient.client.AuditEvents.GetAuditEventHashes(ctx, test.logID, test.start, test.end)
			require.NoError(t, err)

			indexes := []int64{}
			for _, hash := range hashes {
				indexes = append(indexes, hash.LogIndex)
			}
			assert.Equal(t, test.expectIndexes, indexes)

			if len(hashes) == 0 {
				return
			}

			events, err := testClient.client.AuditEvents.GetAuditEventRange(ctx, test.logID, test.start, test.end, 100)
			require.NoError(t, err)
			require.Len(t, events, len(hashes))
			for i, hash := range hashes {
				expected := sha256.Sum256(events[i].EventBytes)
				assert.Equal(t, expected[:], hash.EventHash)
				assert.Equal(t, *events[i].Metadata.CreationTimestamp, hash.SequencedAt)
				assert.Equal(t, time.UTC, hash.SequencedAt.Location())
			}
		})
	}
}

func TestGetAuditEventRange(t *testing.T) {
	ctx := t.Context()
	testClient := newTestClient(ctx, t)
	defer testClient.close(ctx)

	ensureAuditPartitions(ctx, t, testClient)

	log := createSequencedAuditLog(ctx, t, testClient, 6)

	type testCase struct {
		name          string
		logID         string
		expectIndexes []int64
		start         int64
		end           int64
		limit         int
	}

	testCases := []testCase{
		{
			name:          "a range in log order",
			logID:         log.Metadata.ID,
			start:         1,
			end:           5,
			limit:         10,
			expectIndexes: []int64{1, 2, 3, 4},
		},
		{
			name:          "a range in log order up to the limit",
			logID:         log.Metadata.ID,
			start:         1,
			end:           5,
			limit:         2,
			expectIndexes: []int64{1, 2},
		},
		{
			name:          "a range past the head",
			logID:         log.Metadata.ID,
			start:         6,
			end:           10,
			limit:         10,
			expectIndexes: []int64{},
		},
		{
			name:          "a log that doesn't exist",
			logID:         nonExistentID,
			start:         0,
			end:           10,
			limit:         10,
			expectIndexes: []int64{},
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			events, err := testClient.client.AuditEvents.GetAuditEventRange(ctx, test.logID, test.start, test.end, test.limit)
			require.NoError(t, err)
			assert.Equal(t, test.expectIndexes, logIndexes(events))

			for _, event := range events {
				assert.Equal(t, test.logID, event.LogID)
				assert.NotEmpty(t, event.EventBytes)
				assert.Len(t, event.EventHash, sha256.Size)
			}
		})
	}
}

func TestGetOldestRetainedIndex(t *testing.T) {
	ctx := t.Context()
	testClient := newTestClient(ctx, t)
	defer testClient.close(ctx)

	ensureAuditPartitions(ctx, t, testClient)

	emptyLog := createSequencedAuditLog(ctx, t, testClient, 0)
	log := createSequencedAuditLog(ctx, t, testClient, 4)

	type testCase struct {
		setup        func(t *testing.T)
		expectOldest *int64
		name         string
		logID        string
	}

	testCases := []testCase{
		{
			name:  "an empty log has no retained positions",
			logID: emptyLog.Metadata.ID,
		},
		{
			name:  "a log that doesn't exist has no retained positions",
			logID: nonExistentID,
		},
		{
			name:         "every position of a log is retained",
			logID:        log.Metadata.ID,
			expectOldest: ptr.Int64(0),
		},
		{
			name:  "the lowest position left once a prefix has expired",
			logID: log.Metadata.ID,
			setup: func(t *testing.T) {
				// Expiry drops whole partitions; deleting the prefix's rows stands in for it.
				_, err := testClient.client.conn.Exec(ctx, "DELETE FROM audit_events WHERE log_id = $1 AND log_index < 2", log.Metadata.ID)
				require.NoError(t, err)
			},
			expectOldest: ptr.Int64(2),
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			if test.setup != nil {
				test.setup(t)
			}

			oldest, err := testClient.client.AuditEvents.GetOldestRetainedIndex(ctx, test.logID)
			require.NoError(t, err)
			assert.Equal(t, test.expectOldest, oldest)
		})
	}
}

func TestGetAuditEventByID(t *testing.T) {
	ctx := t.Context()
	testClient := newTestClient(ctx, t)
	defer testClient.close(ctx)

	ensureAuditPartitions(ctx, t, testClient)

	rootID := uuid.NewString()
	log, err := testClient.client.AuditLogs.CreateAuditLog(ctx, rootID)
	require.NoError(t, err)

	sequenced := createOutboxEvent(ctx, t, testClient, newOutboxEvent(rootID, "group.update", nil, &rootID, []string{rootID}))
	log = sequenceAll(ctx, t, testClient, log)
	queued := createOutboxEvent(ctx, t, testClient, newOutboxEvent(rootID, "group.update", nil, &rootID, []string{rootID}))

	type testCase struct {
		name        string
		eventID     string
		expectEvent bool
	}

	testCases := []testCase{
		{
			name:        "get a sequenced event by id",
			eventID:     sequenced.EventID,
			expectEvent: true,
		},
		{
			name:    "an event that is still queued isn't sequenced yet",
			eventID: queued.EventID,
		},
		{
			name:    "event with id not found",
			eventID: uuid.Must(uuid.NewV7()).String(),
		},
		{
			name:    "a uuid that isn't a uuidv7 names no event",
			eventID: nonExistentID,
		},
		{
			name:    "an id that isn't a uuid matches nothing",
			eventID: invalidID,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			event, err := testClient.client.AuditEvents.GetAuditEventByID(ctx, test.eventID)
			require.NoError(t, err)

			if !test.expectEvent {
				assert.Nil(t, event)
				return
			}

			require.NotNil(t, event)
			assert.Equal(t, test.eventID, event.Metadata.ID)
			assert.Equal(t, log.Metadata.ID, event.LogID)
			assert.Equal(t, int64(0), event.LogIndex)
			assert.Equal(t, sealForTest(sequenced).EventBytes, event.EventBytes)
			assert.Equal(t, trn.TypeAuditEvent.Build(event.GetGlobalID()), event.Metadata.TRN)
		})
	}
}

func TestGetAuditEventByTRN(t *testing.T) {
	ctx := t.Context()
	testClient := newTestClient(ctx, t)
	defer testClient.close(ctx)

	ensureAuditPartitions(ctx, t, testClient)

	rootID := uuid.NewString()
	log, err := testClient.client.AuditLogs.CreateAuditLog(ctx, rootID)
	require.NoError(t, err)
	createOutboxEvent(ctx, t, testClient, newOutboxEvent(rootID, "group.update", nil, &rootID, []string{rootID}))
	log = sequenceAll(ctx, t, testClient, log)

	result, err := testClient.client.AuditEvents.GetAuditEventRange(ctx, log.Metadata.ID, 0, 1, 1)
	require.NoError(t, err)
	require.Len(t, result, 1)
	event := result[0]

	type testCase struct {
		expectErrorCode errors.CodeType
		name            string
		trn             string
		expectEvent     bool
	}

	testCases := []testCase{
		{
			name:        "get resource by TRN",
			trn:         event.Metadata.TRN,
			expectEvent: true,
		},
		{
			name: "resource with TRN not found",
			trn:  trn.TypeAuditEvent.Build(gid.ToGlobalID(types.AuditEventModelType, uuid.Must(uuid.NewV7()).String())),
		},
		{
			name:            "an audit log's TRN isn't an audit event's",
			trn:             log.Metadata.TRN,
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
			actualEvent, err := testClient.client.AuditEvents.GetAuditEventByTRN(ctx, test.trn)

			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				return
			}

			require.NoError(t, err)

			if test.expectEvent {
				require.NotNil(t, actualEvent)
				assert.Equal(t, test.trn, actualEvent.Metadata.TRN)
				assert.Equal(t, event.Metadata.ID, actualEvent.Metadata.ID)
			} else {
				assert.Nil(t, actualEvent)
			}
		})
	}
}

func TestGetAuditEvents(t *testing.T) {
	ctx := t.Context()
	testClient := newTestClient(ctx, t)
	defer testClient.close(ctx)

	ensureAuditPartitions(ctx, t, testClient)

	tree := createAuditTestTree(ctx, t, testClient)
	rootID, subID, wsID := tree.root.Metadata.ID, tree.sub.Metadata.ID, tree.workspace.Metadata.ID

	log, err := testClient.client.AuditLogs.CreateAuditLog(ctx, rootID)
	require.NoError(t, err)

	actorID := uuid.NewString()

	// Positions 0..3 of the root's log.
	for _, event := range []struct {
		actorIP *string
		event   testEvent
		lineage []string
	}{
		{nil, testEvent{Action: "group.update", GroupID: &rootID}, []string{rootID}},
		{ptr.String("203.0.113.7"), testEvent{Action: "group.update", GroupID: &subID, ActorID: &actorID}, []string{rootID, subID}},
		{ptr.String("2001:db8::5"), testEvent{Action: "workspace.update", GroupID: &subID}, []string{rootID, subID, wsID}},
		{ptr.String("203.0.113.200"), testEvent{Action: "group.update", GroupID: &subID, Outcome: "denied"}, []string{rootID, subID}},
	} {
		outbox := event.event.outbox(&rootID, event.lineage)
		outbox.ActorIP = event.actorIP
		createOutboxEvent(ctx, t, testClient, outbox)
	}
	log = sequenceAll(ctx, t, testClient, log)

	// Another log, sequenced after the root's.
	otherLog := createSequencedAuditLog(ctx, t, testClient, 1)

	// position names an event by its log and index, so results across logs can be compared.
	position := func(event models.AuditEvent) string {
		name := "root"
		if event.LogID == otherLog.Metadata.ID {
			name = "other"
		}
		return fmt.Sprintf("%s#%d", name, event.LogIndex)
	}

	type testCase struct {
		input           *GetAuditEventsInput
		name            string
		expectErrorCode errors.CodeType
		expectPositions []string
	}

	testCases := []testCase{
		{
			name:            "a log's events newest first",
			input:           &GetAuditEventsInput{LogID: &log.Metadata.ID},
			expectPositions: []string{"root#3", "root#2", "root#1", "root#0"},
		},
		{
			name:            "a subtree's events",
			input:           &GetAuditEventsInput{LogID: &log.Metadata.ID, Filter: &AuditEventFilter{LineageID: &subID}},
			expectPositions: []string{"root#3", "root#2", "root#1"},
		},
		{
			name:            "a workspace's events",
			input:           &GetAuditEventsInput{LogID: &log.Metadata.ID, Filter: &AuditEventFilter{LineageID: &wsID}},
			expectPositions: []string{"root#2"},
		},
		{
			name:            "a subtree's failed or denied events",
			input:           &GetAuditEventsInput{LogID: &log.Metadata.ID, Filter: &AuditEventFilter{LineageID: &subID, OutcomeResults: []string{"denied"}}},
			expectPositions: []string{"root#3"},
		},
		{
			name:            "a log's events by an actor",
			input:           &GetAuditEventsInput{LogID: &log.Metadata.ID, Filter: &AuditEventFilter{ActorID: &actorID}},
			expectPositions: []string{"root#1"},
		},
		{
			name:            "a log's events without an action",
			input:           &GetAuditEventsInput{LogID: &log.Metadata.ID, Filter: &AuditEventFilter{ExcludedActions: []string{"group.update"}}},
			expectPositions: []string{"root#2"},
		},
		{
			name:            "a subtree's events without an action",
			input:           &GetAuditEventsInput{LogID: &log.Metadata.ID, Filter: &AuditEventFilter{LineageID: &subID, ExcludedActions: []string{"workspace.update"}}},
			expectPositions: []string{"root#3", "root#1"},
		},
		{
			name:            "excluding an actor keeps the events without one",
			input:           &GetAuditEventsInput{LogID: &log.Metadata.ID, Filter: &AuditEventFilter{ExcludedActorID: &actorID}},
			expectPositions: []string{"root#3", "root#2", "root#0"},
		},
		{
			name:            "a log's events from an IP address",
			input:           &GetAuditEventsInput{LogID: &log.Metadata.ID, Filter: &AuditEventFilter{ActorIPRange: ptr.String("203.0.113.7/32")}},
			expectPositions: []string{"root#1"},
		},
		{
			name:            "a log's events from a CIDR range",
			input:           &GetAuditEventsInput{LogID: &log.Metadata.ID, Filter: &AuditEventFilter{ActorIPRange: ptr.String("203.0.113.0/24")}},
			expectPositions: []string{"root#3", "root#1"},
		},
		{
			name:            "a subtree's events from an IPv6 range",
			input:           &GetAuditEventsInput{LogID: &log.Metadata.ID, Filter: &AuditEventFilter{LineageID: &subID, ActorIPRange: ptr.String("2001:db8::/32")}},
			expectPositions: []string{"root#2"},
		},
		{
			name:            "every log's events from a CIDR range",
			input:           &GetAuditEventsInput{Filter: &AuditEventFilter{ActorIPRange: ptr.String("203.0.113.128/25")}},
			expectPositions: []string{"root#3"},
		},
		{
			name:            "a filter that matches nothing",
			input:           &GetAuditEventsInput{LogID: &log.Metadata.ID, Filter: &AuditEventFilter{Actions: []string{"run.create"}}},
			expectPositions: []string{},
		},
		{
			name:            "a log that doesn't exist",
			input:           &GetAuditEventsInput{LogID: ptr.String(nonExistentID)},
			expectPositions: []string{},
		},
		{
			name:  "every log's events newest sequenced first",
			input: &GetAuditEventsInput{},
			// The root's batch was sequenced together, so its events are ordered by event ID.
			expectPositions: []string{"other#0", "root#3", "root#2", "root#1", "root#0"},
		},
		{
			name:            "every log's events filtered",
			input:           &GetAuditEventsInput{Filter: &AuditEventFilter{Actions: []string{"workspace.update"}}},
			expectPositions: []string{"root#2"},
		},
		{
			name:            "the feed of every log can't be filtered by lineage",
			input:           &GetAuditEventsInput{Filter: &AuditEventFilter{LineageID: &subID}},
			expectErrorCode: errors.EInternal,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			result, err := testClient.client.AuditEvents.GetAuditEvents(ctx, test.input)

			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				return
			}

			require.NoError(t, err)

			positions := []string{}
			for _, event := range result.Events {
				positions = append(positions, position(event))
			}
			assert.Equal(t, test.expectPositions, positions)
		})
	}
}

func TestClearActorIP(t *testing.T) {
	ctx := t.Context()
	testClient := newTestClient(ctx, t)
	defer testClient.close(ctx)

	ensureAuditPartitions(ctx, t, testClient)

	tree := createAuditTestTree(ctx, t, testClient)
	rootID := tree.root.Metadata.ID

	log, err := testClient.client.AuditLogs.CreateAuditLog(ctx, rootID)
	require.NoError(t, err)

	erasedID, otherID := uuid.NewString(), uuid.NewString()

	for _, event := range []struct {
		actorIP *string
		actorID string
	}{
		{ptr.String("203.0.113.7"), erasedID},
		{ptr.String("2001:db8::5"), erasedID},
		{nil, erasedID},
		{ptr.String("203.0.113.8"), otherID},
	} {
		outbox := testEvent{Action: "group.update", GroupID: &rootID, ActorID: &event.actorID}.outbox(&rootID, []string{rootID})
		outbox.ActorIP = event.actorIP
		createOutboxEvent(ctx, t, testClient, outbox)
	}
	sequenceAll(ctx, t, testClient, log)

	ipCount := func(actorID string) int {
		var count int
		require.NoError(t, testClient.client.getConnection(ctx).QueryRow(ctx,
			"SELECT count(*) FROM audit_events WHERE actor_id = $1 AND actor_ip IS NOT NULL", actorID).Scan(&count))
		return count
	}

	cleared, err := testClient.client.AuditEvents.ClearActorIP(ctx, erasedID)
	require.NoError(t, err)
	assert.Equal(t, int64(2), cleared, "only the actor's events that have an IP are cleared")
	assert.Zero(t, ipCount(erasedID))
	assert.Equal(t, 1, ipCount(otherID), "another actor's IPs are kept")

	// The actor's events are still searchable by everything else, and a second erasure clears nothing.
	result, err := testClient.client.AuditEvents.GetAuditEvents(ctx, &GetAuditEventsInput{LogID: &log.Metadata.ID, Filter: &AuditEventFilter{ActorID: &erasedID}})
	require.NoError(t, err)
	assert.Len(t, result.Events, 3)

	cleared, err = testClient.client.AuditEvents.ClearActorIP(ctx, erasedID)
	require.NoError(t, err)
	assert.Zero(t, cleared)
}

func TestGetAuditEventsWithPagination(t *testing.T) {
	ctx := t.Context()
	testClient := newTestClient(ctx, t)
	defer testClient.close(ctx)

	ensureAuditPartitions(ctx, t, testClient)

	// Ten positions, so log_index values sort the same as strings and as numbers.
	resourceCount := 10

	toPaginatable := func(result *AuditEventsResult) []pagination.CursorPaginatable {
		resources := []pagination.CursorPaginatable{}
		for _, event := range result.Events {
			eventCopy := event
			resources = append(resources, &eventCopy)
		}
		return resources
	}

	t.Run("one log", func(t *testing.T) {
		log := createSequencedAuditLog(ctx, t, testClient, resourceCount)

		testResourcePaginationAndSorting(ctx, t, resourceCount, []sortableField{auditEventOrder("log_index")}, func(ctx context.Context, _ sortableField, paginationOptions *pagination.Options) (*pagination.PageInfo, []pagination.CursorPaginatable, error) {
			result, err := testClient.client.AuditEvents.GetAuditEvents(ctx, &GetAuditEventsInput{
				LogID:             &log.Metadata.ID,
				PaginationOptions: paginationOptions,
			})
			if err != nil {
				return nil, nil, err
			}
			return result.PageInfo, toPaginatable(result), nil
		})
	})

	t.Run("every log", func(t *testing.T) {
		require.NoError(t, testClient.wipeAllTables(ctx))

		// Several batches across two logs, so pages cross both batch and log boundaries.
		first := createSequencedAuditLog(ctx, t, testClient, 3)
		second := createSequencedAuditLog(ctx, t, testClient, 2)
		for range 3 {
			createOutboxEvent(ctx, t, testClient, newOutboxEvent(*first.RootGroupID, "group.update", nil, nil, []string{*first.RootGroupID}))
		}
		sequenceAll(ctx, t, testClient, first)
		for range 2 {
			createOutboxEvent(ctx, t, testClient, newOutboxEvent(*second.RootGroupID, "group.update", nil, nil, []string{*second.RootGroupID}))
		}
		sequenceAll(ctx, t, testClient, second)

		testResourcePaginationAndSorting(ctx, t, resourceCount, []sortableField{auditEventOrder("created_at")}, func(ctx context.Context, _ sortableField, paginationOptions *pagination.Options) (*pagination.PageInfo, []pagination.CursorPaginatable, error) {
			result, err := testClient.client.AuditEvents.GetAuditEvents(ctx, &GetAuditEventsInput{
				PaginationOptions: paginationOptions,
			})
			if err != nil {
				return nil, nil, err
			}
			return result.PageInfo, toPaginatable(result), nil
		})
	})
}
