//go:build integration

package db

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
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

// auditTestTree is root/sub/ws, the hierarchy most audit tests write events into.
type auditTestTree struct {
	root      *models.Group
	sub       *models.Group
	workspace *models.Workspace
}

func createAuditTestTree(ctx context.Context, t *testing.T, testClient *testClient) *auditTestTree {
	t.Helper()

	root, err := testClient.client.Groups.CreateGroup(ctx, &models.Group{Name: "root", FullPath: "root", CreatedBy: models.Actor{Subject: "db-integration-tests"}})
	require.NoError(t, err)

	sub, err := testClient.client.Groups.CreateGroup(ctx, &models.Group{Name: "sub", FullPath: "root/sub", ParentID: root.Metadata.ID, CreatedBy: models.Actor{Subject: "db-integration-tests"}})
	require.NoError(t, err)

	workspace, err := testClient.client.Workspaces.CreateWorkspace(ctx, &models.Workspace{
		Name: "ws", GroupID: sub.Metadata.ID, CreatedBy: models.Actor{Subject: "db-integration-tests"}, MaxJobDuration: ptr.Int32(1),
	})
	require.NoError(t, err)

	return &auditTestTree{root: root, sub: sub, workspace: workspace}
}

// testEvent is the part of an event the db tests search on. It is the test payload: the db package can't import
// the audit package, so sealForTest reads these fields back from the payload as audit.SearchFields would.
type testEvent struct {
	OccurredAt time.Time `json:"occurred_at"`
	ActorID    *string   `json:"actor_id,omitempty"`
	GroupID    *string   `json:"group_id,omitempty"`
	RequestID  *string   `json:"request_id,omitempty"`
	Action     string    `json:"action"`
	ActorType  string    `json:"actor_type"`
	Outcome    string    `json:"outcome"`
	TargetIDs  []string  `json:"target_ids"`
	AdminMode  bool      `json:"admin_mode"`
}

// outbox returns the event's outbox row for the log of rootGroupID, or the system log when it is nil.
func (e testEvent) outbox(rootGroupID *string, lineageIDs []string) *AuditOutboxEvent {
	if e.OccurredAt.IsZero() {
		e.OccurredAt = time.Now().UTC().Truncate(time.Microsecond)
	}
	if e.ActorType == "" {
		e.ActorType = "system"
		if e.ActorID != nil {
			e.ActorType = "user"
		}
	}
	if e.Outcome == "" {
		e.Outcome = "success"
	}
	if e.TargetIDs == nil {
		e.TargetIDs = []string{}
	}
	payload, err := json.Marshal(e)
	if err != nil {
		panic(err)
	}
	return &AuditOutboxEvent{RootGroupID: rootGroupID, LineageIDs: lineageIDs, Payload: payload}
}

func newOutboxEvent(rootGroupID string, action string, actorID *string, groupID *string, lineageIDs []string) *AuditOutboxEvent {
	return testEvent{Action: action, ActorID: actorID, GroupID: groupID}.outbox(&rootGroupID, lineageIDs)
}

// newSystemOutboxEvent returns a system-log event: no root, group or lineage.
func newSystemOutboxEvent(action string) *AuditOutboxEvent {
	return testEvent{Action: action}.outbox(nil, []string{})
}

// insertSystemLog inserts a system log row as the migration's seed does.
func insertSystemLog(ctx context.Context, testClient *testClient) error {
	_, err := testClient.client.conn.Exec(ctx,
		"INSERT INTO audit_logs (id, version, created_at, updated_at, root_group_id) VALUES ($1, 1, $2, $2, NULL)",
		newResourceID(), currentTime())
	return err
}

// createSystemLog creates the system log, which the migration seeds and the test client wipes.
func createSystemLog(ctx context.Context, t *testing.T, testClient *testClient) *models.AuditLog {
	t.Helper()

	require.NoError(t, insertSystemLog(ctx, testClient))

	log, err := testClient.client.AuditLogs.GetAuditLogForRoot(ctx, nil)
	require.NoError(t, err)
	require.NotNil(t, log)

	return log
}

// createOutboxEvent queues an event and checks the database layer assigned it a UUIDv7.
func createOutboxEvent(ctx context.Context, t *testing.T, testClient *testClient, event *AuditOutboxEvent) *AuditOutboxEvent {
	t.Helper()

	created, err := testClient.client.AuditEventOutbox.CreateOutboxEvent(ctx, event)
	require.NoError(t, err)

	id, err := uuid.Parse(created.EventID)
	require.NoError(t, err)
	assert.Equal(t, uuid.Version(7), id.Version())
	assert.Equal(t, event.Payload, created.Payload)
	assert.Equal(t, event.LineageIDs, created.LineageIDs)

	return created
}

// sealForTest stands in for audit.SealEvent and audit.SearchFields, which the db package can't import: it adds the
// event ID to the payload and reads the search fields back from it. The bytes only need to be distinct per event.
func sealForTest(event *AuditOutboxEvent) models.AuditEvent {
	eventBytes := []byte(fmt.Sprintf(`{"event_id":"%s",%s`, event.EventID, string(event.Payload[1:])))
	hash := sha256.Sum256(eventBytes)

	var fields testEvent
	if err := json.Unmarshal(event.Payload, &fields); err != nil {
		panic(err)
	}

	return models.AuditEvent{
		Metadata:      models.ResourceMetadata{ID: event.EventID},
		OccurredAt:    fields.OccurredAt,
		GroupID:       fields.GroupID,
		ActorID:       fields.ActorID,
		ActorType:     fields.ActorType,
		RequestID:     fields.RequestID,
		Action:        fields.Action,
		OutcomeResult: fields.Outcome,
		AdminMode:     fields.AdminMode,
		TargetIDs:     fields.TargetIDs,
		LineageIDs:    event.LineageIDs,
		ActorIP:       event.ActorIP,
		EventBytes:    eventBytes,
		EventHash:     hash[:],
	}
}

// sequenceAll runs the log worker's sequencing transaction once for the log.
func sequenceAll(ctx context.Context, t *testing.T, testClient *testClient, log *models.AuditLog) *models.AuditLog {
	t.Helper()

	txContext, err := testClient.client.Transactions.BeginTx(ctx)
	require.NoError(t, err)
	defer func() { _ = testClient.client.Transactions.RollbackTx(txContext) }()

	queued, err := testClient.client.AuditEventOutbox.ClaimOutboxEvents(txContext, log.RootGroupID, 1000)
	require.NoError(t, err)

	events := make([]models.AuditEvent, len(queued))
	ids := make([]string, len(queued))
	for i := range queued {
		events[i] = sealForTest(&queued[i])
		ids[i] = queued[i].EventID
	}

	updated, err := testClient.client.AuditEvents.AppendAuditEvents(txContext, log, events)
	require.NoError(t, err)

	require.NoError(t, testClient.client.AuditEventOutbox.DeleteOutboxEvents(txContext, ids))
	require.NoError(t, testClient.client.Transactions.CommitTx(txContext))

	return updated
}

func TestAuditPartitions(t *testing.T) {
	ctx := t.Context()
	testClient := newTestClient(ctx, t)
	defer testClient.close(ctx)

	partitions := testClient.client.AuditPartitions
	now := time.Now().UTC()

	require.NoError(t, partitions.EnsureAuditPartitions(ctx, now))
	// Idempotent: a second run, as after a lease overlap, changes nothing.
	require.NoError(t, partitions.EnsureAuditPartitions(ctx, now))

	for i := 0; i <= auditPartitionsAhead; i++ {
		has, err := partitions.HasAuditPartition(ctx, monthStart(now).AddDate(0, i, 0))
		require.NoError(t, err)
		assert.True(t, has, "month +%d", i)
	}

	has, err := partitions.HasAuditPartition(ctx, monthStart(now).AddDate(0, auditPartitionsAhead+1, 0))
	require.NoError(t, err)
	assert.False(t, has)

	// Every partition's event_bytes uses lz4. LIKE copies compression only when asked, so a wrong setting is
	// otherwise invisible.
	rows, err := testClient.client.conn.Query(ctx, `
		SELECT c.relname, a.attcompression
		FROM pg_inherits i
		JOIN pg_class c ON c.oid = i.inhrelid
		JOIN pg_attribute a ON a.attrelid = c.oid AND a.attname = 'event_bytes'
		WHERE i.inhparent = 'audit_events'::regclass`)
	require.NoError(t, err)
	checked := 0
	for rows.Next() {
		var name string
		var compression string
		require.NoError(t, rows.Scan(&name, &compression))
		assert.Equal(t, "l", compression, name)
		checked++
	}
	rows.Close()
	assert.GreaterOrEqual(t, checked, auditPartitionsAhead+1)

	t.Run("expiry drops whole months oldest first, never a month that hasn't ended before the cutoff", func(t *testing.T) {
		old := time.Date(2020, 1, 15, 0, 0, 0, 0, time.UTC)
		require.NoError(t, partitions.EnsureAuditPartitions(ctx, old)) // 2020-01 .. 2020-03

		dropped, err := partitions.ExpireAuditPartitions(ctx, time.Date(2020, 3, 1, 0, 0, 0, 0, time.UTC))
		require.NoError(t, err)
		assert.Equal(t, []time.Time{
			time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC),
			time.Date(2020, 2, 1, 0, 0, 0, 0, time.UTC),
		}, dropped)

		for month, want := range map[int]bool{1: false, 2: false, 3: true} {
			has, err := partitions.HasAuditPartition(ctx, time.Date(2020, time.Month(month), 1, 0, 0, 0, 0, time.UTC))
			require.NoError(t, err)
			assert.Equal(t, want, has, "2020-%02d", month)
		}

		// Clean up the remaining old month.
		_, err = partitions.ExpireAuditPartitions(ctx, time.Date(2020, 4, 1, 0, 0, 0, 0, time.UTC))
		require.NoError(t, err)
	})

	require.NoError(t, partitions.AnalyzeAuditTables(ctx))
}

func TestAuditMaintenanceLease(t *testing.T) {
	ctx := t.Context()
	testClient := newTestClient(ctx, t)
	defer testClient.close(ctx)

	partitions := testClient.client.AuditPartitions

	claimed, err := partitions.ClaimMaintenanceLease(ctx, "partitions", "a", time.Minute)
	require.NoError(t, err)
	assert.True(t, claimed, "the first claim creates the row")

	claimed, err = partitions.ClaimMaintenanceLease(ctx, "partitions", "b", time.Minute)
	require.NoError(t, err)
	assert.False(t, claimed, "another owner can't take a live lease")

	claimed, err = partitions.ClaimMaintenanceLease(ctx, "partitions", "a", time.Minute)
	require.NoError(t, err)
	assert.True(t, claimed, "the owner renews")

	claimed, err = partitions.ClaimMaintenanceLease(ctx, "partitions", "a", -time.Second)
	require.NoError(t, err)
	require.True(t, claimed)

	claimed, err = partitions.ClaimMaintenanceLease(ctx, "partitions", "b", time.Minute)
	require.NoError(t, err)
	assert.True(t, claimed, "an expired lease can be taken")
}

func TestAuditLogs(t *testing.T) {
	ctx := t.Context()
	testClient := newTestClient(ctx, t)
	defer testClient.close(ctx)

	logs := testClient.client.AuditLogs
	rootID := uuid.NewString()

	first, err := logs.CreateAuditLog(ctx, rootID)
	require.NoError(t, err)
	assert.NoError(t, uuid.Validate(first.Metadata.ID), "the database layer generates the log ID")
	assert.Equal(t, 1, first.Metadata.Version)
	assert.NotNil(t, first.Metadata.CreationTimestamp)
	assert.Equal(t, "trn:audit_log:"+first.GetGlobalID(), first.Metadata.TRN)
	assert.Equal(t, rootID, *first.RootGroupID)
	assert.False(t, first.IsSystemLog())
	assert.Equal(t, int64(0), first.Size)

	_, err = logs.CreateAuditLog(ctx, rootID)
	assert.Equal(t, errors.EConflict, errors.ErrorCode(err), "at most one open log per root")

	found, err := logs.GetAuditLogForRoot(ctx, &rootID)
	require.NoError(t, err)
	assert.Equal(t, first.Metadata.ID, found.Metadata.ID)

	// Closing the root's log, as a demotion or delete does, leaves it as the root's log for in-flight rows.
	require.NoError(t, logs.CloseAuditLog(ctx, rootID))
	found, err = logs.GetAuditLogForRoot(ctx, &rootID)
	require.NoError(t, err)
	assert.Equal(t, first.Metadata.ID, found.Metadata.ID)
	assert.NotNil(t, found.ClosedAt)
	assert.Equal(t, 2, found.Metadata.Version, "closing the log bumps its version")

	// A root promoted again gets a new log, which outbox rows now route to.
	second, err := logs.CreateAuditLog(ctx, rootID)
	require.NoError(t, err)
	assert.NotEqual(t, first.Metadata.ID, second.Metadata.ID)
	found, err = logs.GetAuditLogForRoot(ctx, &rootID)
	require.NoError(t, err)
	assert.Equal(t, second.Metadata.ID, found.Metadata.ID)

	missing, err := logs.GetAuditLogForRoot(ctx, ptr.String(uuid.NewString()))
	require.NoError(t, err)
	assert.Nil(t, missing)

	t.Run("an ID that isn't a UUID matches nothing", func(t *testing.T) {
		byID, err := logs.GetAuditLogByID(ctx, "not-a-uuid")
		require.NoError(t, err)
		assert.Nil(t, byID)

		byRoot, err := logs.GetAuditLogForRoot(ctx, ptr.String("not-a-uuid"))
		require.NoError(t, err)
		assert.Nil(t, byRoot)
	})

	t.Run("lease", func(t *testing.T) {
		held, err := logs.ClaimAuditLogLease(ctx, second.Metadata.ID, "a", time.Minute)
		require.NoError(t, err)
		require.NotNil(t, held)

		other, err := logs.ClaimAuditLogLease(ctx, second.Metadata.ID, "b", time.Minute)
		require.NoError(t, err)
		assert.Nil(t, other, "another instance can't take a live lease")

		renewed, err := logs.ClaimAuditLogLease(ctx, second.Metadata.ID, "a", time.Minute)
		require.NoError(t, err)
		require.NotNil(t, renewed)
		assert.Equal(t, held.Metadata.Version+1, renewed.Metadata.Version, "every lease claim bumps the version")
	})
}

func TestAuditEventFeed(t *testing.T) {
	ctx := t.Context()
	testClient := newTestClient(ctx, t)
	defer testClient.close(ctx)

	require.NoError(t, testClient.client.AuditPartitions.EnsureAuditPartitions(ctx, time.Now().UTC()))

	rootA, rootB := uuid.NewString(), uuid.NewString()
	logA, err := testClient.client.AuditLogs.CreateAuditLog(ctx, rootA)
	require.NoError(t, err)
	logB, err := testClient.client.AuditLogs.CreateAuditLog(ctx, rootB)
	require.NoError(t, err)

	// Interleave batches across the two logs, so feed order differs from either log's order.
	sequence := func(log *models.AuditLog, root string, n int) *models.AuditLog {
		for range n {
			createOutboxEvent(ctx, t, testClient, newOutboxEvent(root, "group.update", nil, nil, []string{root}))
		}
		return sequenceAll(ctx, t, testClient, log)
	}
	logA = sequence(logA, rootA, 2) // A#0, A#1
	logB = sequence(logB, rootB, 1) // B#0
	sequence(logA, rootA, 1)        // A#2

	positions := func(result *AuditEventsResult) []string {
		out := []string{}
		for _, e := range result.Events {
			name := "A"
			if e.LogID == logB.Metadata.ID {
				name = "B"
			}
			out = append(out, fmt.Sprintf("%s#%d", name, e.LogIndex))
		}
		return out
	}

	all, err := testClient.client.AuditEvents.GetAuditEvents(ctx, &GetAuditEventsInput{PaginationOptions: firstEvents(10)})
	require.NoError(t, err)
	// Newest sequenced first. Events sequenced in the same batch are ordered by event ID.
	allPositions := positions(all)
	require.Len(t, allPositions, 4)
	assert.Equal(t, []string{"A#2", "B#0"}, allPositions[:2])
	assert.ElementsMatch(t, []string{"A#1", "A#0"}, allPositions[2:])

	t.Run("keyset pages never repeat or skip an event", func(t *testing.T) {
		seen := []string{}
		var after *string
		for {
			page, err := testClient.client.AuditEvents.GetAuditEvents(ctx, &GetAuditEventsInput{
				PaginationOptions: &pagination.Options{First: ptr.Int32(1), After: after},
			})
			require.NoError(t, err)
			seen = append(seen, positions(page)...)
			if !page.PageInfo.HasNextPage {
				break
			}
			after, err = page.PageInfo.Cursor(&page.Events[len(page.Events)-1])
			require.NoError(t, err)
		}
		assert.Equal(t, allPositions, seen)
	})
}

func TestAuditEventSequencingAndSearch(t *testing.T) {
	ctx := t.Context()
	testClient := newTestClient(ctx, t)
	defer testClient.close(ctx)

	require.NoError(t, testClient.client.AuditPartitions.EnsureAuditPartitions(ctx, time.Now().UTC()))

	tree := createAuditTestTree(ctx, t, testClient)

	lineage, err := testClient.client.Namespaces.GetNamespaceLineage(ctx, "root/sub/ws")
	require.NoError(t, err)
	require.Len(t, lineage, 3)
	assert.Equal(t, []string{"root", "root/sub", "root/sub/ws"}, []string{lineage[0].Path, lineage[1].Path, lineage[2].Path})
	assert.Equal(t, tree.root.Metadata.ID, *lineage[0].GroupID)
	assert.Equal(t, tree.workspace.Metadata.ID, *lineage[2].WorkspaceID)

	missingLineage, err := testClient.client.Namespaces.GetNamespaceLineage(ctx, "root/nope")
	require.NoError(t, err)
	assert.Len(t, missingLineage, 1, "a namespace that doesn't exist is missing from the result")

	log, err := testClient.client.AuditLogs.CreateAuditLog(ctx, tree.root.Metadata.ID)
	require.NoError(t, err)

	rootID, subID, wsID := tree.root.Metadata.ID, tree.sub.Metadata.ID, tree.workspace.Metadata.ID
	actorA, actorB := uuid.NewString(), uuid.NewString()

	// Positions 0..3: one root event, one subgroup event and two workspace events.
	records := []*AuditOutboxEvent{
		newOutboxEvent(rootID, "namespace_membership.update", &actorA, &rootID, []string{rootID}),
		newOutboxEvent(rootID, "namespace_membership.update", &actorB, &subID, []string{rootID, subID}),
		newOutboxEvent(rootID, "group.update", &actorA, &subID, []string{rootID, subID, wsID}),
		newOutboxEvent(rootID, "namespace_membership.update", &actorA, &subID, []string{rootID, subID, wsID}),
	}
	for i := range records {
		records[i] = createOutboxEvent(ctx, t, testClient, records[i])
	}

	// Another root's queued row is never claimed by this log.
	otherRoot := uuid.NewString()
	createOutboxEvent(ctx, t, testClient, newOutboxEvent(otherRoot, "group.update", nil, nil, []string{otherRoot}))

	pending, err := testClient.client.AuditLogs.GetAuditLogsWithPendingWork(ctx, time.Minute, 100)
	require.NoError(t, err)
	require.Len(t, pending, 1, "a root with queued rows but no log is left out")
	assert.Equal(t, log.Metadata.ID, pending[0].Log.Metadata.ID)

	oldest, err := testClient.client.AuditEventOutbox.GetOldestOutboxEventTime(ctx)
	require.NoError(t, err)
	require.NotNil(t, oldest)

	updated := sequenceAll(ctx, t, testClient, log)
	assert.Equal(t, int64(4), updated.Size)
	require.NotNil(t, updated.LastSequencedAt)

	// Its outbox is drained, but the log now has positions no checkpoint covers.
	pending, err = testClient.client.AuditLogs.GetAuditLogsWithPendingWork(ctx, time.Minute, 100)
	require.NoError(t, err)
	require.Len(t, pending, 1, "a log with unpublished positions is due for its first checkpoint")
	assert.Equal(t, log.Metadata.ID, pending[0].Log.Metadata.ID)
	assert.True(t, pending[0].CheckpointDue)

	published, err := testClient.client.AuditLogs.PublishAuditLogCheckpoint(ctx, log.Metadata.ID, updated.Size, time.Now().UTC())
	require.NoError(t, err)
	require.True(t, published)

	pending, err = testClient.client.AuditLogs.GetAuditLogsWithPendingWork(ctx, time.Minute, 100)
	require.NoError(t, err)
	assert.Empty(t, pending)

	t.Run("a stale head fails the compare-and-swap", func(t *testing.T) {
		txContext, err := testClient.client.Transactions.BeginTx(ctx)
		require.NoError(t, err)
		defer func() { _ = testClient.client.Transactions.RollbackTx(txContext) }()

		stale := newOutboxEvent(rootID, "group.update", nil, &rootID, []string{rootID})
		stale.EventID = uuid.Must(uuid.NewV7()).String()
		_, err = testClient.client.AuditEvents.AppendAuditEvents(txContext, log, []models.AuditEvent{sealForTest(stale)})
		assert.Equal(t, ErrOptimisticLockError, err)
	})

	t.Run("sequenced_at never decreases along the log", func(t *testing.T) {
		createOutboxEvent(ctx, t, testClient, newOutboxEvent(rootID, "group.update", nil, &rootID, []string{rootID}))
		again := sequenceAll(ctx, t, testClient, updated)
		assert.Equal(t, int64(5), again.Size)
		assert.False(t, again.LastSequencedAt.Before(*updated.LastSequencedAt))
		updated = again
	})

	indexes := func(result *AuditEventsResult) []int64 {
		out := []int64{}
		for _, e := range result.Events {
			out = append(out, e.LogIndex)
		}
		return out
	}

	t.Run("root reads the whole log newest first", func(t *testing.T) {
		result, err := testClient.client.AuditEvents.GetAuditEvents(ctx, &GetAuditEventsInput{LogID: &log.Metadata.ID, PaginationOptions: firstEvents(10)})
		require.NoError(t, err)
		assert.Equal(t, []int64{4, 3, 2, 1, 0}, indexes(result))
		assert.False(t, result.PageInfo.HasNextPage)

		// The bytes and hash read back exactly as sealed, in event ID (write) order.
		first := sealForTest(records[0])
		assert.Equal(t, records[0].EventID, result.Events[4].Metadata.ID)
		assert.Equal(t, first.EventBytes, result.Events[4].EventBytes)
		assert.Equal(t, first.EventHash, result.Events[4].EventHash)
		assert.Equal(t, records[3].LineageIDs, result.Events[1].LineageIDs)

		// Events are never updated: the version and updated time are derived from when the event was sequenced.
		sequenced := result.Events[4]
		require.NotNil(t, sequenced.Metadata.CreationTimestamp)
		assert.Equal(t, 1, sequenced.Metadata.Version)
		assert.Equal(t, sequenced.Metadata.CreationTimestamp, sequenced.Metadata.LastUpdatedTimestamp)
		assert.Equal(t, "trn:audit_event:"+sequenced.GetGlobalID(), sequenced.Metadata.TRN)
	})

	t.Run("keyset pagination", func(t *testing.T) {
		page, err := testClient.client.AuditEvents.GetAuditEvents(ctx, &GetAuditEventsInput{LogID: &log.Metadata.ID, PaginationOptions: firstEvents(2)})
		require.NoError(t, err)
		assert.Equal(t, []int64{4, 3}, indexes(page))
		assert.True(t, page.PageInfo.HasNextPage)

		after, err := page.PageInfo.Cursor(&page.Events[1])
		require.NoError(t, err)

		page, err = testClient.client.AuditEvents.GetAuditEvents(ctx, &GetAuditEventsInput{
			LogID:             &log.Metadata.ID,
			PaginationOptions: &pagination.Options{First: ptr.Int32(2), After: after},
		})
		require.NoError(t, err)
		assert.Equal(t, []int64{2, 1}, indexes(page))
		assert.True(t, page.PageInfo.HasNextPage)
	})

	t.Run("subtree search follows the hierarchy at the time of each event", func(t *testing.T) {
		sub, err := testClient.client.AuditEvents.GetAuditEvents(ctx, &GetAuditEventsInput{LogID: &log.Metadata.ID, PaginationOptions: firstEvents(10), Filter: &AuditEventFilter{LineageID: &subID}})
		require.NoError(t, err)
		assert.Equal(t, []int64{3, 2, 1}, indexes(sub))

		ws, err := testClient.client.AuditEvents.GetAuditEvents(ctx, &GetAuditEventsInput{LogID: &log.Metadata.ID, PaginationOptions: firstEvents(10), Filter: &AuditEventFilter{LineageID: &wsID}})
		require.NoError(t, err)
		assert.Equal(t, []int64{3, 2}, indexes(ws))
	})

	t.Run("filters", func(t *testing.T) {
		byAction, err := testClient.client.AuditEvents.GetAuditEvents(ctx, &GetAuditEventsInput{LogID: &log.Metadata.ID, PaginationOptions: firstEvents(10),
			Filter: &AuditEventFilter{LineageID: &subID, Actions: []string{"namespace_membership.update"}}})
		require.NoError(t, err)
		assert.Equal(t, []int64{3, 1}, indexes(byAction))

		byActor, err := testClient.client.AuditEvents.GetAuditEvents(ctx, &GetAuditEventsInput{LogID: &log.Metadata.ID, PaginationOptions: firstEvents(10),
			Filter: &AuditEventFilter{ActorID: &actorB}})
		require.NoError(t, err)
		assert.Equal(t, []int64{1}, indexes(byActor))

		future := time.Now().Add(time.Hour)
		byTime, err := testClient.client.AuditEvents.GetAuditEvents(ctx, &GetAuditEventsInput{LogID: &log.Metadata.ID, PaginationOptions: firstEvents(10),
			Filter: &AuditEventFilter{TimeRangeStart: &future}})
		require.NoError(t, err)
		assert.Empty(t, byTime.Events)

		past := time.Now().Add(-time.Hour)
		byWindow, err := testClient.client.AuditEvents.GetAuditEvents(ctx, &GetAuditEventsInput{LogID: &log.Metadata.ID, PaginationOptions: firstEvents(10),
			Filter: &AuditEventFilter{TimeRangeStart: &past, TimeRangeEnd: &future}})
		require.NoError(t, err)
		assert.Len(t, byWindow.Events, 5)
	})
}

func TestAuditEventSearchFilters(t *testing.T) {
	ctx := t.Context()
	testClient := newTestClient(ctx, t)
	defer testClient.close(ctx)

	require.NoError(t, testClient.client.AuditPartitions.EnsureAuditPartitions(ctx, time.Now().UTC()))

	tree := createAuditTestTree(ctx, t, testClient)
	rootID, subID, wsID := tree.root.Metadata.ID, tree.sub.Metadata.ID, tree.workspace.Metadata.ID

	log, err := testClient.client.AuditLogs.CreateAuditLog(ctx, rootID)
	require.NoError(t, err)

	actorA, actorB := uuid.NewString(), uuid.NewString()
	target1, target2, target3 := uuid.NewString(), uuid.NewString(), uuid.NewString()
	request1 := "request-1"

	// Positions 0..3.
	for _, event := range []struct {
		event   testEvent
		lineage []string
	}{
		{testEvent{Action: "group.update", ActorID: &actorA, GroupID: &rootID, RequestID: &request1, TargetIDs: []string{target1}}, []string{rootID}},
		{testEvent{Action: "group.update", ActorID: &actorB, ActorType: "service_account", GroupID: &subID, Outcome: "denied", RequestID: &request1, TargetIDs: []string{target2}}, []string{rootID, subID}},
		// target1 is this event's second target.
		{testEvent{Action: "workspace.update", ActorID: &actorA, GroupID: &subID, AdminMode: true, TargetIDs: []string{target3, target1}}, []string{rootID, subID, wsID}},
		{testEvent{Action: "group.update", ActorID: &actorA, GroupID: &subID, Outcome: "failure", AdminMode: true, TargetIDs: []string{target2}}, []string{rootID, subID}},
	} {
		createOutboxEvent(ctx, t, testClient, event.event.outbox(&rootID, event.lineage))
	}
	sequenceAll(ctx, t, testClient, log)

	search := func(t *testing.T, filter *AuditEventFilter) []int64 {
		t.Helper()
		result, err := testClient.client.AuditEvents.GetAuditEvents(ctx, &GetAuditEventsInput{LogID: &log.Metadata.ID, PaginationOptions: firstEvents(10), Filter: filter})
		require.NoError(t, err)
		out := []int64{}
		for _, e := range result.Events {
			out = append(out, e.LogIndex)
		}
		return out
	}

	t.Run("the search columns read back", func(t *testing.T) {
		result, err := testClient.client.AuditEvents.GetAuditEvents(ctx, &GetAuditEventsInput{LogID: &log.Metadata.ID, PaginationOptions: firstEvents(1)})
		require.NoError(t, err)
		event := result.Events[0]
		assert.Equal(t, "user", event.ActorType)
		assert.Equal(t, "failure", event.OutcomeResult)
		assert.True(t, event.AdminMode)
		assert.Nil(t, event.RequestID)
		assert.Equal(t, []string{target2}, event.TargetIDs)
	})

	t.Run("actor types", func(t *testing.T) {
		assert.Equal(t, []int64{1}, search(t, &AuditEventFilter{ActorTypes: []string{"service_account"}}))
	})

	t.Run("outcome results", func(t *testing.T) {
		assert.Equal(t, []int64{2, 0}, search(t, &AuditEventFilter{OutcomeResults: []string{"success"}}))
		// Failures are read from their index, in the root's view and in a subtree's.
		assert.Equal(t, []int64{3, 1}, search(t, &AuditEventFilter{OutcomeResults: []string{"failure", "denied"}}))
		assert.Equal(t, []int64{3, 1}, search(t, &AuditEventFilter{LineageID: &subID, OutcomeResults: []string{"failure", "denied"}}))
		assert.Equal(t, []int64{1}, search(t, &AuditEventFilter{LineageID: &subID, OutcomeResults: []string{"denied"}}))
		assert.Empty(t, search(t, &AuditEventFilter{LineageID: &wsID, OutcomeResults: []string{"failure", "denied"}}))
	})

	t.Run("admin mode", func(t *testing.T) {
		assert.Equal(t, []int64{3, 2}, search(t, &AuditEventFilter{AdminModeOnly: true}))
		assert.Equal(t, []int64{2}, search(t, &AuditEventFilter{LineageID: &wsID, AdminModeOnly: true}))
		assert.Equal(t, []int64{3}, search(t, &AuditEventFilter{AdminModeOnly: true, OutcomeResults: []string{"failure"}}))
	})

	t.Run("request", func(t *testing.T) {
		assert.Equal(t, []int64{1, 0}, search(t, &AuditEventFilter{RequestID: &request1}))
	})

	t.Run("target, as any of an event's targets", func(t *testing.T) {
		assert.Equal(t, []int64{2, 0}, search(t, &AuditEventFilter{TargetID: &target1}))
		assert.Equal(t, []int64{3, 1}, search(t, &AuditEventFilter{TargetID: &target2}))
		assert.Equal(t, []int64{3, 1}, search(t, &AuditEventFilter{LineageID: &subID, TargetID: &target2}))
	})

	t.Run("a namespace's own events, without its descendants", func(t *testing.T) {
		assert.Equal(t, []int64{0}, search(t, &AuditEventFilter{NamespaceID: &rootID}))
		assert.Equal(t, []int64{3, 1}, search(t, &AuditEventFilter{LineageID: &subID, NamespaceID: &subID}))
		assert.Equal(t, []int64{3, 2, 1}, search(t, &AuditEventFilter{LineageID: &subID}))
	})

	t.Run("a window that ended in the past", func(t *testing.T) {
		start, end := time.Now().Add(-30*24*time.Hour), time.Now().Add(-20*24*time.Hour)
		assert.Empty(t, search(t, &AuditEventFilter{TimeRangeStart: &start, TimeRangeEnd: &end}))

		end = time.Now().Add(time.Hour)
		assert.Len(t, search(t, &AuditEventFilter{TimeRangeStart: &start, TimeRangeEnd: &end}), 4)
	})

	t.Run("rare filters read their partial indexes", func(t *testing.T) {
		// The tables are tiny, so sequential scans are disabled to see which index the planner can use.
		conn, err := testClient.client.conn.Acquire(ctx)
		require.NoError(t, err)
		defer conn.Release()
		_, err = conn.Exec(ctx, "SET enable_seqscan = off")
		require.NoError(t, err)

		for index, condition := range map[string]string{
			"index_audit_events_on_failures":   "outcome_result IN ('failure', 'denied') AND outcome_result <> 'success'",
			"index_audit_events_on_admin_mode": "admin_mode",
		} {
			rows, err := conn.Query(ctx, "EXPLAIN SELECT log_index FROM audit_events WHERE log_id = $1 AND "+condition+" ORDER BY log_index DESC LIMIT 10", log.Metadata.ID)
			require.NoError(t, err)
			plan := ""
			for rows.Next() {
				var line string
				require.NoError(t, rows.Scan(&line))
				plan += line + "\n"
			}
			rows.Close()

			// Each partition has its own copy of the index, named by Postgres.
			partitionIndexes, err := conn.Query(ctx, `SELECT c.relname FROM pg_inherits i
				JOIN pg_class c ON c.oid = i.inhrelid JOIN pg_class p ON p.oid = i.inhparent WHERE p.relname = $1`, index)
			require.NoError(t, err)
			used := false
			for partitionIndexes.Next() {
				var name string
				require.NoError(t, partitionIndexes.Scan(&name))
				used = used || strings.Contains(plan, " "+name+" ")
			}
			partitionIndexes.Close()
			assert.True(t, used, "%s isn't used:\n%s", index, plan)
		}
	})
}

func TestAuditSystemLog(t *testing.T) {
	ctx := t.Context()
	testClient := newTestClient(ctx, t)
	defer testClient.close(ctx)

	require.NoError(t, testClient.client.AuditPartitions.EnsureAuditPartitions(ctx, time.Now().UTC()))

	systemLog := createSystemLog(ctx, t, testClient)
	assert.True(t, systemLog.IsSystemLog())
	assert.Nil(t, systemLog.RootGroupID)
	assert.NoError(t, uuid.Validate(systemLog.Metadata.ID))

	assert.Error(t, insertSystemLog(ctx, testClient), "at most one open system log")

	rootID := uuid.NewString()
	rootGroupLog, err := testClient.client.AuditLogs.CreateAuditLog(ctx, rootID)
	require.NoError(t, err)

	systemEvent := createOutboxEvent(ctx, t, testClient, newSystemOutboxEvent("platform.update"))
	assert.Nil(t, systemEvent.RootGroupID)
	createOutboxEvent(ctx, t, testClient, newOutboxEvent(rootID, "group.update", nil, &rootID, []string{rootID}))

	pending, err := testClient.client.AuditLogs.GetAuditLogsWithPendingWork(ctx, time.Minute, 100)
	require.NoError(t, err)
	pendingIDs := []string{}
	for _, work := range pending {
		pendingIDs = append(pendingIDs, work.Log.Metadata.ID)
	}
	assert.ElementsMatch(t, []string{systemLog.Metadata.ID, rootGroupLog.Metadata.ID}, pendingIDs,
		"the system log's rows, whose root is null, are found alongside a tenant's")

	// Each log claims only its own rows.
	updatedSystemLog := sequenceAll(ctx, t, testClient, systemLog)
	assert.Equal(t, int64(1), updatedSystemLog.Size)

	result, err := testClient.client.AuditEvents.GetAuditEvents(ctx, &GetAuditEventsInput{LogID: &systemLog.Metadata.ID, PaginationOptions: firstEvents(10)})
	require.NoError(t, err)
	require.Len(t, result.Events, 1)
	assert.Equal(t, systemEvent.EventID, result.Events[0].Metadata.ID)
	assert.Nil(t, result.Events[0].GroupID)
	assert.Empty(t, result.Events[0].LineageIDs)

	// The root's log still has queued rows, and the system log is now due for its first checkpoint.
	pending, err = testClient.client.AuditLogs.GetAuditLogsWithPendingWork(ctx, time.Minute, 100)
	require.NoError(t, err)
	pendingIDs = []string{}
	for _, work := range pending {
		pendingIDs = append(pendingIDs, work.Log.Metadata.ID)
	}
	assert.ElementsMatch(t, []string{systemLog.Metadata.ID, rootGroupLog.Metadata.ID}, pendingIDs)
}

func TestGetAuditEventByIDAndLogByTRN(t *testing.T) {
	ctx := t.Context()
	testClient := newTestClient(ctx, t)
	defer testClient.close(ctx)

	require.NoError(t, testClient.client.AuditPartitions.EnsureAuditPartitions(ctx, time.Now().UTC()))

	rootID := uuid.NewString()
	log, err := testClient.client.AuditLogs.CreateAuditLog(ctx, rootID)
	require.NoError(t, err)

	queued := createOutboxEvent(ctx, t, testClient, newOutboxEvent(rootID, "group.update", nil, &rootID, []string{rootID}))
	log = sequenceAll(ctx, t, testClient, log)

	event, err := testClient.client.AuditEvents.GetAuditEventByID(ctx, queued.EventID)
	require.NoError(t, err)
	require.NotNil(t, event)
	assert.Equal(t, queued.EventID, event.Metadata.ID)
	assert.Equal(t, log.Metadata.ID, event.LogID)
	assert.Equal(t, int64(0), event.LogIndex)

	byTRN, err := testClient.client.AuditEvents.GetAuditEventByTRN(ctx, event.Metadata.TRN)
	require.NoError(t, err)
	require.NotNil(t, byTRN)
	assert.Equal(t, event.Metadata.ID, byTRN.Metadata.ID)

	for name, id := range map[string]string{
		"an unknown event ID":        uuid.Must(uuid.NewV7()).String(),
		"a UUID that isn't a UUIDv7": uuid.NewString(),
		"a value that isn't a UUID":  "not-a-uuid",
	} {
		missing, gErr := testClient.client.AuditEvents.GetAuditEventByID(ctx, id)
		assert.NoError(t, gErr, name)
		assert.Nil(t, missing, name)
	}

	_, err = testClient.client.AuditEvents.GetAuditEventByTRN(ctx, log.Metadata.TRN)
	assert.Equal(t, errors.EInvalid, errors.ErrorCode(err), "an audit log's TRN isn't an event's")

	logByTRN, err := testClient.client.AuditLogs.GetAuditLogByTRN(ctx, log.Metadata.TRN)
	require.NoError(t, err)
	require.NotNil(t, logByTRN)
	assert.Equal(t, log.Metadata.ID, logByTRN.Metadata.ID)
	assert.Equal(t, int64(1), logByTRN.Size)

	missingLog, err := testClient.client.AuditLogs.GetAuditLogByTRN(ctx, trn.TypeAuditLog.Build(gid.ToGlobalID(types.AuditLogModelType, uuid.NewString())))
	require.NoError(t, err)
	assert.Nil(t, missingLog)
}

// firstEvents returns the pagination options for the first n events.
func firstEvents(n int32) *pagination.Options {
	return &pagination.Options{First: &n}
}

func TestAuditLogCheckpointHead(t *testing.T) {
	ctx := t.Context()
	testClient := newTestClient(ctx, t)
	defer testClient.close(ctx)

	require.NoError(t, testClient.client.AuditPartitions.EnsureAuditPartitions(ctx, time.Now().UTC()))

	logs := testClient.client.AuditLogs
	tree := createAuditTestTree(ctx, t, testClient)
	rootID := tree.root.Metadata.ID

	log, err := logs.CreateAuditLog(ctx, rootID)
	require.NoError(t, err)
	assert.Equal(t, int64(0), log.PublishedSize)
	assert.Nil(t, log.PublishedAt)

	for range 5 {
		createOutboxEvent(ctx, t, testClient, newOutboxEvent(rootID, "group.update", nil, &rootID, []string{rootID}))
	}
	log = sequenceAll(ctx, t, testClient, log)
	require.Equal(t, int64(5), log.Size)

	t.Run("head", func(t *testing.T) {
		head, err := logs.GetAuditLogHead(ctx, log.Metadata.ID)
		require.NoError(t, err)
		require.NotNil(t, head)
		assert.Equal(t, int64(5), head.Size)
		assert.Equal(t, int64(0), head.PublishedSize)
		assert.WithinDuration(t, time.Now(), head.Timestamp, time.Minute)
		// Every position in the head was sequenced before the timestamp the head is read with.
		assert.False(t, head.Timestamp.Before(*log.LastSequencedAt))

		missing, err := logs.GetAuditLogHead(ctx, uuid.NewString())
		require.NoError(t, err)
		assert.Nil(t, missing)
	})

	t.Run("event hashes", func(t *testing.T) {
		hashes, err := testClient.client.AuditEvents.GetAuditEventHashes(ctx, log.Metadata.ID, 1, 4)
		require.NoError(t, err)
		require.Len(t, hashes, 3)
		for i, hash := range hashes {
			assert.Equal(t, int64(1+i), hash.LogIndex)
			assert.Len(t, hash.EventHash, 32)
		}

		beyond, err := testClient.client.AuditEvents.GetAuditEventHashes(ctx, log.Metadata.ID, 5, 10)
		require.NoError(t, err)
		assert.Empty(t, beyond)
	})

	t.Run("integration lag", func(t *testing.T) {
		oldest, err := logs.GetOldestUnpublishedSequencedAt(ctx)
		require.NoError(t, err)
		require.NotNil(t, oldest)
		assert.Equal(t, *log.LastSequencedAt, *oldest)
	})

	future := time.Now().UTC().Add(time.Hour).Truncate(time.Microsecond)

	t.Run("publish only ever grows", func(t *testing.T) {
		updated, err := logs.PublishAuditLogCheckpoint(ctx, log.Metadata.ID, 3, future)
		require.NoError(t, err)
		assert.True(t, updated)

		// A stale worker re-publishing a smaller size matches no row.
		updated, err = logs.PublishAuditLogCheckpoint(ctx, log.Metadata.ID, 2, future.Add(time.Hour))
		require.NoError(t, err)
		assert.False(t, updated)
		updated, err = logs.PublishAuditLogCheckpoint(ctx, log.Metadata.ID, 3, future.Add(time.Hour))
		require.NoError(t, err)
		assert.False(t, updated)

		// A later size with an earlier timestamp keeps the later published_at.
		updated, err = logs.PublishAuditLogCheckpoint(ctx, log.Metadata.ID, 4, future.Add(-2*time.Hour))
		require.NoError(t, err)
		assert.True(t, updated)

		found, err := logs.GetAuditLogByID(ctx, log.Metadata.ID)
		require.NoError(t, err)
		assert.Equal(t, int64(4), found.PublishedSize)
		require.NotNil(t, found.PublishedAt)
		assert.True(t, future.Equal(*found.PublishedAt))
	})

	t.Run("the head timestamp never goes below the published one", func(t *testing.T) {
		head, err := logs.GetAuditLogHead(ctx, log.Metadata.ID)
		require.NoError(t, err)
		assert.Equal(t, int64(4), head.PublishedSize)
		assert.True(t, future.Equal(head.Timestamp), "clamped to published_at, which is in the future")
	})

	t.Run("not due again within the checkpoint interval", func(t *testing.T) {
		// published_at is an hour ahead, so the log isn't due for a minute-interval checkpoint.
		pending, err := logs.GetAuditLogsWithPendingWork(ctx, time.Minute, 100)
		require.NoError(t, err)
		assert.Empty(t, pending)

		// With an interval reaching back past published_at it is due again.
		pending, err = logs.GetAuditLogsWithPendingWork(ctx, -2*time.Hour, 100)
		require.NoError(t, err)
		require.Len(t, pending, 1)
		assert.Equal(t, log.Metadata.ID, pending[0].Log.Metadata.ID)
		assert.True(t, pending[0].CheckpointDue)
	})

	t.Run("the head read waits for an in-flight append", func(t *testing.T) {
		createOutboxEvent(ctx, t, testClient, newOutboxEvent(rootID, "group.update", nil, &rootID, []string{rootID}))

		current, err := logs.GetAuditLogByID(ctx, log.Metadata.ID)
		require.NoError(t, err)

		txContext, err := testClient.client.Transactions.BeginTx(ctx)
		require.NoError(t, err)
		defer func() { _ = testClient.client.Transactions.RollbackTx(txContext) }()

		queued, err := testClient.client.AuditEventOutbox.ClaimOutboxEvents(txContext, &rootID, 10)
		require.NoError(t, err)
		require.Len(t, queued, 1)
		appended, err := testClient.client.AuditEvents.AppendAuditEvents(txContext, current, []models.AuditEvent{sealForTest(&queued[0])})
		require.NoError(t, err)
		require.NoError(t, testClient.client.AuditEventOutbox.DeleteOutboxEvents(txContext, []string{queued[0].EventID}))

		// The append holds the row lock; the head read blocks until it commits and then sees it.
		type result struct {
			head *AuditLogHead
			err  error
		}
		done := make(chan result, 1)
		go func() {
			head, hErr := logs.GetAuditLogHead(ctx, log.Metadata.ID)
			done <- result{head, hErr}
		}()

		select {
		case <-done:
			t.Fatal("the head read didn't wait for the in-flight append")
		case <-time.After(300 * time.Millisecond):
		}

		require.NoError(t, testClient.client.Transactions.CommitTx(txContext))

		got := <-done
		require.NoError(t, got.err)
		assert.Equal(t, appended.Size, got.head.Size)
		assert.Equal(t, int64(6), got.head.Size)
	})

	t.Run("a log with queued rows reports whether its checkpoint is due on the database clock", func(t *testing.T) {
		createOutboxEvent(ctx, t, testClient, newOutboxEvent(rootID, "group.update", nil, &rootID, []string{rootID}))

		pending, err := logs.GetAuditLogsWithPendingWork(ctx, time.Minute, 100)
		require.NoError(t, err)
		require.Len(t, pending, 1)
		assert.False(t, pending[0].CheckpointDue, "published_at is in the future")

		pending, err = logs.GetAuditLogsWithPendingWork(ctx, -2*time.Hour, 100)
		require.NoError(t, err)
		require.Len(t, pending, 1, "listed once even though both queries find it")
		assert.True(t, pending[0].CheckpointDue)
	})
}

func TestAsymSigningKeyUsage(t *testing.T) {
	ctx := t.Context()
	testClient := newTestClient(ctx, t)
	defer testClient.close(ctx)

	keys := testClient.client.AsymSigningKeys

	_, err := keys.CreateAsymSigningKey(ctx, &models.AsymSigningKey{
		Status: models.AsymSigningKeyStatusActive, PluginType: "memory", PubKeyID: "jws", KeyUsage: models.AsymSigningKeyUsageJWS,
	})
	require.NoError(t, err)

	activatedAt := time.Now().UTC().Truncate(time.Microsecond)
	checkpointKey, err := keys.CreateAsymSigningKey(ctx, &models.AsymSigningKey{
		Status: models.AsymSigningKeyStatusActive, PluginType: "memory", PubKeyID: "checkpoint",
		KeyUsage: models.AsymSigningKeyUsageAuditCheckpoint, ActivatedAt: &activatedAt,
	})
	require.NoError(t, err, "each usage has its own active key")
	assert.True(t, activatedAt.Equal(*checkpointKey.ActivatedAt))

	_, err = keys.CreateAsymSigningKey(ctx, &models.AsymSigningKey{
		Status: models.AsymSigningKeyStatusActive, PluginType: "memory", PubKeyID: "second", KeyUsage: models.AsymSigningKeyUsageAuditCheckpoint,
	})
	assert.Equal(t, errors.EOptimisticLock, errors.ErrorCode(err), "a usage has at most one active key")

	// Two instances creating a usage's first key at once: the loser gets EOptimisticLock and waits for the winner.
	creating, err := keys.CreateAsymSigningKey(ctx, &models.AsymSigningKey{
		Status: models.AsymSigningKeyStatusCreating, PluginType: "memory", KeyUsage: models.AsymSigningKeyUsageAuditCheckpoint,
	})
	require.NoError(t, err)
	_, err = keys.CreateAsymSigningKey(ctx, &models.AsymSigningKey{
		Status: models.AsymSigningKeyStatusCreating, PluginType: "memory", KeyUsage: models.AsymSigningKeyUsageAuditCheckpoint,
	})
	assert.Equal(t, errors.EOptimisticLock, errors.ErrorCode(err), "a usage has at most one creating key")
	require.NoError(t, keys.DeleteAsymSigningKey(ctx, creating))

	usage := models.AsymSigningKeyUsageAuditCheckpoint
	result, err := keys.GetAsymSigningKeys(ctx, &GetAsymSigningKeysInput{Filter: &AsymSigningKeyFilter{KeyUsage: &usage}})
	require.NoError(t, err)
	require.Len(t, result.AsymSigningKeys, 1)
	assert.Equal(t, checkpointKey.Metadata.ID, result.AsymSigningKeys[0].Metadata.ID)

	// Retiring keeps the row with its timestamps and clears the private key data.
	retiredAt := time.Now().UTC().Truncate(time.Microsecond)
	checkpointKey.Status = models.AsymSigningKeyStatusDecommissioned
	checkpointKey.DecommissioningAt = &activatedAt
	checkpointKey.DecommissionedAt = &retiredAt
	checkpointKey.PluginData = nil
	retired, err := keys.UpdateAsymSigningKey(ctx, checkpointKey)
	require.NoError(t, err)
	assert.Equal(t, models.AsymSigningKeyStatusDecommissioned, retired.Status)
	assert.True(t, retiredAt.Equal(*retired.DecommissionedAt))
	assert.Equal(t, models.AsymSigningKeyUsageAuditCheckpoint, retired.KeyUsage, "the usage never changes")
}

func TestAuditProofReads(t *testing.T) {
	ctx := t.Context()
	testClient := newTestClient(ctx, t)
	defer testClient.close(ctx)

	require.NoError(t, testClient.client.AuditPartitions.EnsureAuditPartitions(ctx, time.Now().UTC()))

	tree := createAuditTestTree(ctx, t, testClient)
	rootID := tree.root.Metadata.ID

	log, err := testClient.client.AuditLogs.CreateAuditLog(ctx, rootID)
	require.NoError(t, err)

	events := testClient.client.AuditEvents

	oldest, err := events.GetOldestRetainedIndex(ctx, log.Metadata.ID)
	require.NoError(t, err)
	assert.Nil(t, oldest, "an empty log has no retained bodies")

	for range 6 {
		createOutboxEvent(ctx, t, testClient, newOutboxEvent(rootID, "group.update", nil, &rootID, []string{rootID}))
	}
	log = sequenceAll(ctx, t, testClient, log)

	t.Run("range in log order", func(t *testing.T) {
		rows, err := events.GetAuditEventRange(ctx, log.Metadata.ID, 1, 5, 3)
		require.NoError(t, err)
		require.Len(t, rows, 3)
		assert.Equal(t, []int64{1, 2, 3}, []int64{rows[0].LogIndex, rows[1].LogIndex, rows[2].LogIndex})
		assert.NotEmpty(t, rows[0].EventBytes)

		rows, err = events.GetAuditEventRange(ctx, log.Metadata.ID, 6, 10, 10)
		require.NoError(t, err)
		assert.Empty(t, rows)
	})

	t.Run("oldest retained index", func(t *testing.T) {
		oldest, err := events.GetOldestRetainedIndex(ctx, log.Metadata.ID)
		require.NoError(t, err)
		require.NotNil(t, oldest)
		assert.Equal(t, int64(0), *oldest)
	})

	t.Run("queued event by ID", func(t *testing.T) {
		queued := createOutboxEvent(ctx, t, testClient, newOutboxEvent(rootID, "group.update", nil, &rootID, []string{rootID}))

		found, err := testClient.client.AuditEventOutbox.GetOutboxEventByID(ctx, queued.EventID)
		require.NoError(t, err)
		require.NotNil(t, found)
		assert.Equal(t, rootID, *found.RootGroupID)

		missing, err := testClient.client.AuditEventOutbox.GetOutboxEventByID(ctx, uuid.NewString())
		require.NoError(t, err)
		assert.Nil(t, missing)

		invalid, err := testClient.client.AuditEventOutbox.GetOutboxEventByID(ctx, "not-a-uuid")
		require.NoError(t, err)
		assert.Nil(t, invalid)
	})
}

func TestAuditLogsWithPendingWorkAreListedLeastRecentlyLeasedFirst(t *testing.T) {
	ctx := t.Context()
	testClient := newTestClient(ctx, t)
	defer testClient.close(ctx)

	require.NoError(t, testClient.client.AuditPartitions.EnsureAuditPartitions(ctx, time.Now().UTC()))

	logs := testClient.client.AuditLogs

	// Two logs, each with queued rows and, once sequenced, unpublished positions.
	created := make([]*models.AuditLog, 2)
	for i := range created {
		rootID := uuid.NewString()
		log, err := logs.CreateAuditLog(ctx, rootID)
		require.NoError(t, err)
		createOutboxEvent(ctx, t, testClient, newOutboxEvent(rootID, "group.update", nil, &rootID, []string{rootID}))
		created[i] = log
	}

	listed := func() string {
		t.Helper()
		pending, err := logs.GetAuditLogsWithPendingWork(ctx, time.Minute, 1)
		require.NoError(t, err)
		require.NotEmpty(t, pending)
		return pending[0].Log.Metadata.ID
	}

	// Whichever log is listed first, once it has been leased the other one is listed ahead of it, so a log that
	// keeps failing can't take every slot.
	first := listed()
	claimed, err := logs.ClaimAuditLogLease(ctx, first, "instance-1", time.Minute)
	require.NoError(t, err)
	require.NotNil(t, claimed)
	second := listed()
	assert.NotEqual(t, first, second, "pending events")

	// The same holds for logs that only need a checkpoint.
	for _, log := range created {
		sequenceAll(ctx, t, testClient, log)
	}
	pending, err := logs.GetAuditLogsWithPendingWork(ctx, time.Minute, 1)
	require.NoError(t, err)
	require.Len(t, pending, 1, "only logs due for a checkpoint are left")
	assert.Equal(t, second, pending[0].Log.Metadata.ID)
	assert.True(t, pending[0].CheckpointDue)

	// Logs with pending events don't crowd out logs that only need a checkpoint: both queries have a limit each.
	rootID := uuid.NewString()
	busy, err := logs.CreateAuditLog(ctx, rootID)
	require.NoError(t, err)
	createOutboxEvent(ctx, t, testClient, newOutboxEvent(rootID, "group.update", nil, &rootID, []string{rootID}))
	pending, err = logs.GetAuditLogsWithPendingWork(ctx, time.Minute, 1)
	require.NoError(t, err)
	ids := []string{}
	for _, work := range pending {
		ids = append(ids, work.Log.Metadata.ID)
	}
	assert.ElementsMatch(t, []string{busy.Metadata.ID, second}, ids)
}
