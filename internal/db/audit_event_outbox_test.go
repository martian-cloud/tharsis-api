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
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
)

// outboxEventIDs returns the event IDs of the given outbox rows, in order.
func outboxEventIDs(events []AuditOutboxEvent) []string {
	ids := []string{}
	for _, event := range events {
		ids = append(ids, event.EventID)
	}
	return ids
}

func TestCreateOutboxEvent(t *testing.T) {
	ctx := t.Context()
	testClient := newTestClient(ctx, t)
	defer testClient.close(ctx)

	rootID, subID := uuid.NewString(), uuid.NewString()

	type testCase struct {
		event           *AuditOutboxEvent
		name            string
		expectErrorCode errors.CodeType
	}

	testCases := []testCase{
		{
			name:  "successfully create a root group event",
			event: newOutboxEvent(rootID, "group.update", nil, &rootID, []string{rootID}),
		},
		{
			name:  "successfully create an event below the root",
			event: newOutboxEvent(rootID, "group.update", nil, &subID, []string{rootID, subID}),
		},
		{
			name:  "successfully create a system log event",
			event: newSystemOutboxEvent("platform.update"),
		},
		{
			name: "successfully create an event with an IPv6 client IP",
			event: func() *AuditOutboxEvent {
				event := newOutboxEvent(rootID, "group.update", nil, &rootID, []string{rootID})
				event.ActorIP = ptr.String("2001:db8::1")
				return event
			}(),
		},
		{
			name: "create will fail because the client IP isn't an IP address",
			event: func() *AuditOutboxEvent {
				event := newOutboxEvent(rootID, "group.update", nil, &rootID, []string{rootID})
				event.ActorIP = ptr.String("not-an-ip")
				return event
			}(),
			expectErrorCode: errors.EInternal,
		},
		{
			name:            "create will fail because a lineage ID isn't a uuid",
			event:           newOutboxEvent(rootID, "group.update", nil, &rootID, []string{invalidID}),
			expectErrorCode: errors.EInternal,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			created, err := testClient.client.AuditEventOutbox.CreateOutboxEvent(ctx, test.event)

			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				return
			}

			require.NoError(t, err)
			require.NotNil(t, created)

			// The database layer assigns the event ID, a UUIDv7.
			id, err := uuid.Parse(created.EventID)
			require.NoError(t, err)
			assert.Equal(t, uuid.Version(7), id.Version())

			assert.Equal(t, test.event.RootGroupID, created.RootGroupID)
			assert.Equal(t, test.event.Payload, created.Payload)
			assert.Equal(t, test.event.LineageIDs, created.LineageIDs)
			assert.Equal(t, test.event.ActorIP, created.ActorIP, "a host address reads back as the bare address")
		})
	}
}

func TestClaimOutboxEvents(t *testing.T) {
	ctx := t.Context()
	testClient := newTestClient(ctx, t)
	defer testClient.close(ctx)

	rootA, rootB := uuid.NewString(), uuid.NewString()

	// Interleave the roots' rows, so each root's rows aren't adjacent in event ID order.
	rootAIDs, rootBIDs, systemIDs := []string{}, []string{}, []string{}
	for range 3 {
		rootAIDs = append(rootAIDs, createOutboxEvent(ctx, t, testClient, newOutboxEvent(rootA, "group.update", nil, nil, []string{rootA})).EventID)
		rootBIDs = append(rootBIDs, createOutboxEvent(ctx, t, testClient, newOutboxEvent(rootB, "group.update", nil, nil, []string{rootB})).EventID)
		systemIDs = append(systemIDs, createOutboxEvent(ctx, t, testClient, newSystemOutboxEvent("platform.update")).EventID)
	}

	type testCase struct {
		rootGroupID    *string
		name           string
		expectEventIDs []string
		limit          uint
	}

	testCases := []testCase{
		{
			name:           "claim every row of a root, oldest first",
			rootGroupID:    &rootA,
			limit:          10,
			expectEventIDs: rootAIDs,
		},
		{
			name:           "claim up to the limit",
			rootGroupID:    &rootB,
			limit:          2,
			expectEventIDs: rootBIDs[:2],
		},
		{
			name:           "a nil root claims the system log's rows",
			limit:          10,
			expectEventIDs: systemIDs,
		},
		{
			name:           "a root with no rows claims nothing",
			rootGroupID:    ptr.String(nonExistentID),
			limit:          10,
			expectEventIDs: []string{},
		},
		{
			name:           "a zero limit claims nothing",
			rootGroupID:    &rootA,
			limit:          0,
			expectEventIDs: []string{},
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			txContext, err := testClient.client.Transactions.BeginTx(ctx)
			require.NoError(t, err)
			defer func() { _ = testClient.client.Transactions.RollbackTx(txContext) }()

			claimed, err := testClient.client.AuditEventOutbox.ClaimOutboxEvents(txContext, test.rootGroupID, test.limit)
			require.NoError(t, err)
			assert.Equal(t, test.expectEventIDs, outboxEventIDs(claimed))

			for _, event := range claimed {
				assert.Equal(t, test.rootGroupID, event.RootGroupID)
				assert.NotEmpty(t, event.Payload)
			}
		})
	}

	t.Run("rows claimed by another transaction are skipped", func(t *testing.T) {
		first, err := testClient.client.Transactions.BeginTx(ctx)
		require.NoError(t, err)
		defer func() { _ = testClient.client.Transactions.RollbackTx(first) }()

		claimed, err := testClient.client.AuditEventOutbox.ClaimOutboxEvents(first, &rootA, 1)
		require.NoError(t, err)
		assert.Equal(t, rootAIDs[:1], outboxEventIDs(claimed))

		second, err := testClient.client.Transactions.BeginTx(ctx)
		require.NoError(t, err)
		defer func() { _ = testClient.client.Transactions.RollbackTx(second) }()

		claimed, err = testClient.client.AuditEventOutbox.ClaimOutboxEvents(second, &rootA, 10)
		require.NoError(t, err)
		assert.Equal(t, rootAIDs[1:], outboxEventIDs(claimed))
	})
}

func TestDeleteOutboxEvents(t *testing.T) {
	ctx := t.Context()
	testClient := newTestClient(ctx, t)
	defer testClient.close(ctx)

	rootID := uuid.NewString()
	ids := []string{}
	for range 3 {
		ids = append(ids, createOutboxEvent(ctx, t, testClient, newOutboxEvent(rootID, "group.update", nil, nil, []string{rootID})).EventID)
	}

	type testCase struct {
		name            string
		expectErrorCode errors.CodeType
		eventIDs        []string
		expectRemaining []string
	}

	testCases := []testCase{
		{
			name:            "deleting no rows is a no-op",
			eventIDs:        []string{},
			expectRemaining: ids,
		},
		{
			name:            "successfully delete rows",
			eventIDs:        ids[:1],
			expectRemaining: ids[1:],
		},
		{
			name:            "delete will fail because a row was already deleted",
			eventIDs:        ids[:1],
			expectErrorCode: errors.EOptimisticLock,
			expectRemaining: ids[1:],
		},
		{
			name:            "delete will fail because not every row exists",
			eventIDs:        []string{ids[1], nonExistentID},
			expectErrorCode: errors.EOptimisticLock,
			// The transaction rolls back on the error, so the row that did exist isn't deleted either.
			expectRemaining: ids[1:],
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			err := testClient.inTx(ctx, t, func(txContext context.Context) error {
				return testClient.client.AuditEventOutbox.DeleteOutboxEvents(txContext, test.eventIDs)
			})

			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
			} else {
				require.NoError(t, err)
			}

			txContext, err := testClient.client.Transactions.BeginTx(ctx)
			require.NoError(t, err)
			defer func() { _ = testClient.client.Transactions.RollbackTx(txContext) }()

			remaining, err := testClient.client.AuditEventOutbox.ClaimOutboxEvents(txContext, &rootID, 10)
			require.NoError(t, err)
			assert.Equal(t, test.expectRemaining, outboxEventIDs(remaining))
		})
	}
}

func TestGetOldestOutboxEventTime(t *testing.T) {
	ctx := t.Context()
	testClient := newTestClient(ctx, t)
	defer testClient.close(ctx)

	rootID := uuid.NewString()

	// eventTime is the time held in a UUIDv7 event ID.
	eventTime := func(eventID string) time.Time {
		seconds, nanoseconds := uuid.MustParse(eventID).Time().UnixTime()
		return time.Unix(seconds, nanoseconds).UTC()
	}

	var first, second *AuditOutboxEvent

	type testCase struct {
		setup        func(t *testing.T)
		expectOldest func() *time.Time
		name         string
	}

	testCases := []testCase{
		{
			name:         "an empty outbox has no oldest event",
			expectOldest: func() *time.Time { return nil },
		},
		{
			name: "the oldest queued event's time",
			setup: func(t *testing.T) {
				first = createOutboxEvent(ctx, t, testClient, newOutboxEvent(rootID, "group.update", nil, nil, []string{rootID}))
				// UUIDv7 times have millisecond precision, so wait for the next event's to differ.
				time.Sleep(2 * time.Millisecond)
				second = createOutboxEvent(ctx, t, testClient, newSystemOutboxEvent("platform.update"))
			},
			expectOldest: func() *time.Time { return ptr.Time(eventTime(first.EventID)) },
		},
		{
			name: "the next oldest once the oldest is sequenced",
			setup: func(t *testing.T) {
				require.NoError(t, testClient.inTx(ctx, t, func(txContext context.Context) error {
					return testClient.client.AuditEventOutbox.DeleteOutboxEvents(txContext, []string{first.EventID})
				}))
			},
			expectOldest: func() *time.Time { return ptr.Time(eventTime(second.EventID)) },
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			if test.setup != nil {
				test.setup(t)
			}

			oldest, err := testClient.client.AuditEventOutbox.GetOldestOutboxEventTime(ctx)
			require.NoError(t, err)

			expected := test.expectOldest()
			if expected == nil {
				assert.Nil(t, oldest)
				return
			}

			require.NotNil(t, oldest)
			assert.True(t, expected.Equal(*oldest), "expected %s, got %s", expected, oldest)
			assert.WithinDuration(t, time.Now(), *oldest, time.Minute)
		})
	}
}

func TestGetOutboxEventByID(t *testing.T) {
	ctx := t.Context()
	testClient := newTestClient(ctx, t)
	defer testClient.close(ctx)

	rootID := uuid.NewString()
	queued := createOutboxEvent(ctx, t, testClient, newOutboxEvent(rootID, "group.update", nil, &rootID, []string{rootID}))
	sequenced := createOutboxEvent(ctx, t, testClient, newOutboxEvent(rootID, "group.update", nil, &rootID, []string{rootID}))
	require.NoError(t, testClient.inTx(ctx, t, func(txContext context.Context) error {
		return testClient.client.AuditEventOutbox.DeleteOutboxEvents(txContext, []string{sequenced.EventID})
	}))

	type testCase struct {
		name        string
		eventID     string
		expectEvent bool
	}

	testCases := []testCase{
		{
			name:        "get a queued event by id",
			eventID:     queued.EventID,
			expectEvent: true,
		},
		{
			name:    "an event that has been sequenced is no longer queued",
			eventID: sequenced.EventID,
		},
		{
			name:    "event with id not found",
			eventID: nonExistentID,
		},
		{
			name:    "an id that isn't a uuid matches nothing",
			eventID: invalidID,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			event, err := testClient.client.AuditEventOutbox.GetOutboxEventByID(ctx, test.eventID)
			require.NoError(t, err)

			if !test.expectEvent {
				assert.Nil(t, event)
				return
			}

			require.NotNil(t, event)
			assert.Equal(t, queued.EventID, event.EventID)
			assert.Equal(t, queued.RootGroupID, event.RootGroupID)
			assert.Equal(t, queued.Payload, event.Payload)
			assert.Equal(t, queued.LineageIDs, event.LineageIDs)
		})
	}
}

func TestGetRootsWithoutLog(t *testing.T) {
	ctx := t.Context()
	testClient := newTestClient(ctx, t)
	defer testClient.close(ctx)

	logs := testClient.client.AuditLogs
	openRoot, closedRoot, missingRoot := uuid.NewString(), uuid.NewString(), uuid.NewString()

	queue := func(t *testing.T, rootGroupID string, count int) {
		for range count {
			createOutboxEvent(ctx, t, testClient, newOutboxEvent(rootGroupID, "group.update", nil, nil, []string{rootGroupID}))
		}
	}

	type testCase struct {
		setup  func(t *testing.T)
		name   string
		expect []OutboxRootWithoutLog
	}

	testCases := []testCase{
		{
			name:   "an empty outbox has no roots without a log",
			expect: []OutboxRootWithoutLog{},
		},
		{
			name: "roots with an open or closed log aren't reported",
			setup: func(t *testing.T) {
				_, err := logs.CreateAuditLog(ctx, openRoot)
				require.NoError(t, err)
				_, err = logs.CreateAuditLog(ctx, closedRoot)
				require.NoError(t, err)
				require.NoError(t, logs.CloseAuditLog(ctx, closedRoot))

				queue(t, openRoot, 1)
				queue(t, closedRoot, 1)
			},
			expect: []OutboxRootWithoutLog{},
		},
		{
			name: "a root with no log is reported with its queued row count",
			setup: func(t *testing.T) {
				queue(t, missingRoot, 2)
			},
			expect: []OutboxRootWithoutLog{{RootGroupID: &missingRoot, EventCount: 2}},
		},
		{
			name: "system-log rows are reported when there is no system log",
			setup: func(t *testing.T) {
				createOutboxEvent(ctx, t, testClient, newSystemOutboxEvent("platform.update"))
			},
			expect: []OutboxRootWithoutLog{
				{RootGroupID: nil, EventCount: 1},
				{RootGroupID: &missingRoot, EventCount: 2},
			},
		},
		{
			name: "roots stop being reported once they have a log",
			setup: func(t *testing.T) {
				createSystemLog(ctx, t, testClient)
				_, err := logs.CreateAuditLog(ctx, missingRoot)
				require.NoError(t, err)
			},
			expect: []OutboxRootWithoutLog{},
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			if test.setup != nil {
				test.setup(t)
			}

			roots, err := testClient.client.AuditEventOutbox.GetRootsWithoutLog(ctx)
			require.NoError(t, err)
			assert.Equal(t, test.expect, roots)
		})
	}
}
