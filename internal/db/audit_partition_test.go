//go:build integration

package db

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// utcMonth returns the first day of a month in UTC.
func utcMonth(year int, m time.Month) time.Time {
	return time.Date(year, m, 1, 0, 0, 0, 0, time.UTC)
}

// execSQL runs a statement outside the db layer, to put the partitions in states it only reaches after a failure.
func execSQL(ctx context.Context, t *testing.T, testClient *testClient, sql string) {
	t.Helper()
	_, err := testClient.client.conn.Exec(ctx, sql)
	require.NoError(t, err)
}

// tableExists reports whether a table exists, attached as a partition or not.
func tableExists(ctx context.Context, t *testing.T, testClient *testClient, name string) bool {
	t.Helper()
	var exists bool
	require.NoError(t, testClient.client.conn.QueryRow(ctx, "SELECT to_regclass($1) IS NOT NULL", qualifiedAuditPartition(name)).Scan(&exists))
	return exists
}

// expireOldAuditPartitions drops the months before cutoff that a test created.
func expireOldAuditPartitions(ctx context.Context, t *testing.T, testClient *testClient, cutoff time.Time) {
	t.Helper()
	_, err := testClient.client.AuditPartitions.ExpireAuditPartitions(ctx, cutoff)
	require.NoError(t, err)
}

func TestClaimMaintenanceLease(t *testing.T) {
	ctx := t.Context()
	testClient := newTestClient(ctx, t)
	defer testClient.close(ctx)

	type testCase struct {
		name          string
		leaseName     string
		owner         string
		leaseDuration time.Duration
		expectClaimed bool
	}

	testCases := []testCase{
		{
			name:          "the first claim creates the lease",
			leaseName:     "partitions",
			owner:         "instance-a",
			leaseDuration: time.Minute,
			expectClaimed: true,
		},
		{
			name:          "another owner can't take a live lease",
			leaseName:     "partitions",
			owner:         "instance-b",
			leaseDuration: time.Minute,
		},
		{
			name:          "a lease with another name is independent",
			leaseName:     "analyze",
			owner:         "instance-b",
			leaseDuration: time.Minute,
			expectClaimed: true,
		},
		{
			name:          "the owner renews its lease",
			leaseName:     "partitions",
			owner:         "instance-a",
			leaseDuration: time.Minute,
			expectClaimed: true,
		},
		{
			name:          "the owner renews its lease so that it has already expired",
			leaseName:     "partitions",
			owner:         "instance-a",
			leaseDuration: -time.Second,
			expectClaimed: true,
		},
		{
			name:          "another owner takes an expired lease",
			leaseName:     "partitions",
			owner:         "instance-b",
			leaseDuration: time.Minute,
			expectClaimed: true,
		},
		{
			name:          "the previous owner can't take it back",
			leaseName:     "partitions",
			owner:         "instance-a",
			leaseDuration: time.Minute,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			claimed, err := testClient.client.AuditPartitions.ClaimMaintenanceLease(ctx, test.leaseName, test.owner, test.leaseDuration)
			require.NoError(t, err)
			assert.Equal(t, test.expectClaimed, claimed)
		})
	}
}

func TestEnsureAuditPartitions(t *testing.T) {
	ctx := t.Context()
	testClient := newTestClient(ctx, t)
	defer testClient.close(ctx)

	defer expireOldAuditPartitions(ctx, t, testClient, utcMonth(2019, time.April))

	// Partitions are created for the month of now and the auditPartitionsAhead months after it.
	now := time.Date(2019, time.January, 15, 12, 0, 0, 0, time.UTC)

	type testCase struct {
		setup         func(t *testing.T)
		name          string
		expectMonths  []time.Time
		expectMissing []time.Time
	}

	testCases := []testCase{
		{
			name:          "creates the current month and the months ahead of it",
			expectMonths:  []time.Time{utcMonth(2019, time.January), utcMonth(2019, time.February), utcMonth(2019, time.March)},
			expectMissing: []time.Time{utcMonth(2018, time.December), utcMonth(2019, time.April)},
		},
		{
			name:          "is idempotent",
			expectMonths:  []time.Time{utcMonth(2019, time.January), utcMonth(2019, time.February), utcMonth(2019, time.March)},
			expectMissing: []time.Time{utcMonth(2018, time.December), utcMonth(2019, time.April)},
		},
		{
			name: "re-attaches a partition left detached",
			setup: func(t *testing.T) {
				execSQL(ctx, t, testClient, "ALTER TABLE audit_events DETACH PARTITION audit_partitions.audit_events_p2019_02")
			},
			expectMonths: []time.Time{utcMonth(2019, time.February)},
		},
		{
			name: "re-creates one table's missing partition",
			setup: func(t *testing.T) {
				execSQL(ctx, t, testClient, "ALTER TABLE audit_event_lineage DETACH PARTITION audit_partitions.audit_event_lineage_p2019_03")
				execSQL(ctx, t, testClient, "DROP TABLE audit_partitions.audit_event_lineage_p2019_03")
			},
			expectMonths: []time.Time{utcMonth(2019, time.March)},
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			if test.setup != nil {
				test.setup(t)
				for _, m := range test.expectMonths {
					has, err := testClient.client.AuditPartitions.HasAuditPartition(ctx, m)
					require.NoError(t, err)
					require.False(t, has, "the setup should remove %s", m.Format("2006-01"))
				}
			}

			require.NoError(t, testClient.client.AuditPartitions.EnsureAuditPartitions(ctx, now))

			for _, m := range test.expectMonths {
				has, err := testClient.client.AuditPartitions.HasAuditPartition(ctx, m)
				require.NoError(t, err)
				assert.True(t, has, "%s should have a partition", m.Format("2006-01"))
			}

			for _, m := range test.expectMissing {
				has, err := testClient.client.AuditPartitions.HasAuditPartition(ctx, m)
				require.NoError(t, err)
				assert.False(t, has, "%s shouldn't have a partition", m.Format("2006-01"))
			}
		})
	}
}

func TestExpireAuditPartitions(t *testing.T) {
	ctx := t.Context()
	testClient := newTestClient(ctx, t)
	defer testClient.close(ctx)

	defer expireOldAuditPartitions(ctx, t, testClient, utcMonth(2018, time.April))

	// 2018-01 .. 2018-03.
	require.NoError(t, testClient.client.AuditPartitions.EnsureAuditPartitions(ctx, utcMonth(2018, time.January)))

	type testCase struct {
		setup         func(t *testing.T)
		cutoff        time.Time
		name          string
		expectDropped []time.Time
		expectKept    []time.Time
	}

	testCases := []testCase{
		{
			name:          "a cutoff before any month has ended drops nothing",
			cutoff:        time.Date(2018, time.January, 20, 0, 0, 0, 0, time.UTC),
			expectDropped: []time.Time{},
			expectKept:    []time.Time{utcMonth(2018, time.January), utcMonth(2018, time.February), utcMonth(2018, time.March)},
		},
		{
			name:          "drops every month that ended at or before the cutoff, oldest first",
			cutoff:        utcMonth(2018, time.March),
			expectDropped: []time.Time{utcMonth(2018, time.January), utcMonth(2018, time.February)},
			expectKept:    []time.Time{utcMonth(2018, time.March)},
		},
		{
			name: "drops tables a failed run detached but didn't drop",
			setup: func(t *testing.T) {
				execSQL(ctx, t, testClient, "ALTER TABLE audit_events DETACH PARTITION audit_partitions.audit_events_p2018_03")
				execSQL(ctx, t, testClient, "ALTER TABLE audit_event_lineage DETACH PARTITION audit_partitions.audit_event_lineage_p2018_03")
			},
			cutoff:        utcMonth(2018, time.April),
			expectDropped: []time.Time{utcMonth(2018, time.March)},
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			if test.setup != nil {
				test.setup(t)
			}

			dropped, err := testClient.client.AuditPartitions.ExpireAuditPartitions(ctx, test.cutoff)
			require.NoError(t, err)
			assert.Equal(t, test.expectDropped, dropped)

			for _, m := range test.expectDropped {
				for _, table := range auditPartitionedTables {
					assert.False(t, tableExists(ctx, t, testClient, auditPartitionName(table, m)), "%s should be dropped", auditPartitionName(table, m))
				}
			}

			for _, m := range test.expectKept {
				has, err := testClient.client.AuditPartitions.HasAuditPartition(ctx, m)
				require.NoError(t, err)
				assert.True(t, has, "%s should be kept", m.Format("2006-01"))
			}
		})
	}
}

// TestExpireAuditPartitionsFailedLineageDrop checks that a month whose lineage partition can't be dropped is
// retried whole. The lineage drop goes first, so its failure leaves the month's audit_events partition in place for
// the next run to find; dropping audit_events first would leave the lineage partition behind for good.
func TestExpireAuditPartitionsFailedLineageDrop(t *testing.T) {
	ctx := t.Context()
	testClient := newTestClient(ctx, t)
	defer testClient.close(ctx)

	defer expireOldAuditPartitions(ctx, t, testClient, utcMonth(2017, time.April))

	// 2017-01 .. 2017-03.
	require.NoError(t, testClient.client.AuditPartitions.EnsureAuditPartitions(ctx, utcMonth(2017, time.January)))

	january := utcMonth(2017, time.January)
	eventsPartition := auditPartitionName("audit_events", january)
	lineagePartition := auditPartitionName("audit_event_lineage", january)

	// Another transaction's lock on the lineage partition makes its detach wait out the DDL lock timeout.
	tx, err := testClient.client.conn.Begin(ctx)
	require.NoError(t, err)
	_, err = tx.Exec(ctx, "LOCK TABLE "+qualifiedAuditPartition(lineagePartition)+" IN ACCESS EXCLUSIVE MODE")
	require.NoError(t, err)

	dropped, err := testClient.client.AuditPartitions.ExpireAuditPartitions(ctx, utcMonth(2017, time.February))
	require.Error(t, err)
	assert.Empty(t, dropped)
	assert.True(t, tableExists(ctx, t, testClient, eventsPartition), "%s should be kept for the next run", eventsPartition)
	require.NoError(t, tx.Rollback(ctx))

	// The next run finds the month again and drops both partitions.
	dropped, err = testClient.client.AuditPartitions.ExpireAuditPartitions(ctx, utcMonth(2017, time.February))
	require.NoError(t, err)
	assert.Equal(t, []time.Time{january}, dropped)
	assert.False(t, tableExists(ctx, t, testClient, eventsPartition), "%s should be dropped", eventsPartition)
	assert.False(t, tableExists(ctx, t, testClient, lineagePartition), "%s should be dropped", lineagePartition)
}

func TestHasAuditPartition(t *testing.T) {
	ctx := t.Context()
	testClient := newTestClient(ctx, t)
	defer testClient.close(ctx)

	defer expireOldAuditPartitions(ctx, t, testClient, utcMonth(2017, time.April))

	now := time.Now().UTC()
	require.NoError(t, testClient.client.AuditPartitions.EnsureAuditPartitions(ctx, now))

	// 2017-01 .. 2017-03, with the lineage table's 2017-02 partition removed.
	require.NoError(t, testClient.client.AuditPartitions.EnsureAuditPartitions(ctx, utcMonth(2017, time.January)))
	execSQL(ctx, t, testClient, "ALTER TABLE audit_event_lineage DETACH PARTITION audit_partitions.audit_event_lineage_p2017_02")
	execSQL(ctx, t, testClient, "DROP TABLE audit_partitions.audit_event_lineage_p2017_02")

	type testCase struct {
		time      time.Time
		name      string
		expectHas bool
	}

	testCases := []testCase{
		{
			name:      "the current month has a partition",
			time:      now,
			expectHas: true,
		},
		{
			name:      "any instant in a month with a partition",
			time:      time.Date(2017, time.March, 31, 23, 59, 59, 0, time.UTC),
			expectHas: true,
		},
		{
			name:      "the last month created ahead has a partition",
			time:      monthStart(now).AddDate(0, auditPartitionsAhead, 0),
			expectHas: true,
		},
		{
			name: "the month after the last one created ahead has no partition",
			time: monthStart(now).AddDate(0, auditPartitionsAhead+1, 0),
		},
		{
			name: "a month only one of the tables has a partition for",
			time: utcMonth(2017, time.February),
		},
		{
			name: "a month with no partition",
			time: utcMonth(2016, time.December),
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			has, err := testClient.client.AuditPartitions.HasAuditPartition(ctx, test.time)
			require.NoError(t, err)
			assert.Equal(t, test.expectHas, has)
		})
	}
}

func TestAnalyzeAuditTables(t *testing.T) {
	ctx := t.Context()
	testClient := newTestClient(ctx, t)
	defer testClient.close(ctx)

	require.NoError(t, testClient.client.AuditPartitions.EnsureAuditPartitions(ctx, time.Now().UTC()))
	require.NoError(t, testClient.client.AuditPartitions.AnalyzeAuditTables(ctx))

	// ANALYZE on a partitioned parent records statistics on the parent itself.
	for _, table := range auditPartitionedTables {
		var analyzed bool
		require.NoError(t, testClient.client.conn.QueryRow(ctx,
			"SELECT last_analyze IS NOT NULL FROM pg_stat_user_tables WHERE relname = $1", table).Scan(&analyzed))
		assert.True(t, analyzed, "%s should be analyzed", table)
	}
}
