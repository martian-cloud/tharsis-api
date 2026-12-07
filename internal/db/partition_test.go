//go:build integration

package db

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// auditPartitionedTables are the tables in the audit partition set.
var auditPartitionedTables = []string{"audit_events", "audit_event_lineage"}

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
	require.NoError(t, testClient.client.conn.QueryRow(ctx, "SELECT to_regclass($1) IS NOT NULL", "public."+name).Scan(&exists))
	return exists
}

// createAuditMonths creates and attaches the audit tables' partitions for months long past, which EnsurePartitions
// never creates because it works from the database clock.
func createAuditMonths(ctx context.Context, t *testing.T, testClient *testClient, months ...time.Time) {
	t.Helper()
	for _, month := range months {
		for _, table := range auditPartitionedTables {
			name := partitionName(table, month)
			execSQL(ctx, t, testClient, fmt.Sprintf(
				"CREATE TABLE %s (LIKE %s INCLUDING DEFAULTS INCLUDING CONSTRAINTS INCLUDING STORAGE INCLUDING COMPRESSION)", name, table))
			execSQL(ctx, t, testClient, fmt.Sprintf("ALTER TABLE %s ATTACH PARTITION %s FOR VALUES FROM ('%s') TO ('%s')",
				table, name, month.Format(time.DateOnly), month.AddDate(0, 1, 0).Format(time.DateOnly)))
		}
	}
}

// dropAuditMonths drops the months a test created, whatever state it left them in.
func dropAuditMonths(ctx context.Context, t *testing.T, testClient *testClient, months ...time.Time) {
	t.Helper()
	for _, month := range months {
		for _, table := range auditPartitionedTables {
			execSQL(ctx, t, testClient, "DROP TABLE IF EXISTS "+partitionName(table, month))
		}
	}
}

// hasAuditMonth reports whether every audit table has an attached partition for month.
func hasAuditMonth(ctx context.Context, t *testing.T, testClient *testClient, month time.Time) bool {
	t.Helper()
	for _, table := range auditPartitionedTables {
		has, err := testClient.client.Partitions.HasPartition(ctx, table, month)
		require.NoError(t, err)
		if !has {
			return false
		}
	}
	return true
}

// ensureAuditPartitions creates the audit tables' partitions for the current month and the two after it.
func ensureAuditPartitions(ctx context.Context, t *testing.T, testClient *testClient) {
	t.Helper()
	for _, table := range auditPartitionedTables {
		require.NoError(t, testClient.client.Partitions.EnsurePartitions(ctx, table, 2))
	}
}

func TestManagedPartitionedTables(t *testing.T) {
	ctx := t.Context()
	testClient := newTestClient(ctx, t)
	defer testClient.close(ctx)

	// Every listed table must exist and be range-partitioned, or maintaining it fails.
	rows, err := testClient.client.conn.Query(ctx, `
		SELECT m, p.partstrat
		FROM managed_partitioned_tables() m
		LEFT JOIN pg_partitioned_table p ON p.partrelid = to_regclass('public.' || m)`)
	require.NoError(t, err)
	defer rows.Close()

	tables := []string{}
	for rows.Next() {
		var table string
		var strategy *string
		require.NoError(t, rows.Scan(&table, &strategy))
		require.NotNil(t, strategy, "%s should be a partitioned table", table)
		assert.Equal(t, "r", *strategy, "%s should be range-partitioned", table)
		tables = append(tables, table)
	}
	require.NoError(t, rows.Err())

	assert.ElementsMatch(t, auditPartitionedTables, tables)
}

func TestEnsurePartitions(t *testing.T) {
	ctx := t.Context()
	testClient := newTestClient(ctx, t)
	defer testClient.close(ctx)

	// The function works from the database clock, which shares the test's clock.
	current := monthStart(time.Now())
	expectMonths := []time.Time{current, current.AddDate(0, 1, 0), current.AddDate(0, 2, 0)}

	type testCase struct {
		setup func(t *testing.T)
		name  string
	}

	testCases := []testCase{
		{
			name: "creates the current month and the months ahead of it",
		},
		{
			name: "is idempotent",
		},
		{
			name: "re-creates one table's missing partition",
			setup: func(t *testing.T) {
				execSQL(ctx, t, testClient, "DROP TABLE "+partitionName("audit_event_lineage", expectMonths[2]))
				require.False(t, hasAuditMonth(ctx, t, testClient, expectMonths[2]))
			},
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			if test.setup != nil {
				test.setup(t)
			}

			ensureAuditPartitions(ctx, t, testClient)

			for _, m := range expectMonths {
				assert.True(t, hasAuditMonth(ctx, t, testClient, m), "%s should have a partition", m.Format("2006-01"))
			}
			assert.False(t, hasAuditMonth(ctx, t, testClient, current.AddDate(0, 3, 0)), "only the months asked for are created")
		})
	}

	t.Run("refuses a table that isn't managed", func(t *testing.T) {
		require.Error(t, testClient.client.Partitions.EnsurePartitions(ctx, "users", 2))
	})

	t.Run("refuses months ahead out of range", func(t *testing.T) {
		require.Error(t, testClient.client.Partitions.EnsurePartitions(ctx, "audit_events", 25))
		require.Error(t, testClient.client.Partitions.EnsurePartitions(ctx, "audit_events", -1))
	})

	// LIKE copies compression only when asked, so a wrong setting is otherwise invisible.
	rows, err := testClient.client.conn.Query(ctx, `
		SELECT c.relname, a.attcompression
		FROM pg_inherits i
		JOIN pg_class c ON c.oid = i.inhrelid
		JOIN pg_attribute a ON a.attrelid = c.oid AND a.attname = 'event_bytes'
		WHERE i.inhparent = 'audit_events'::regclass`)
	require.NoError(t, err)
	defer rows.Close()
	checked := 0
	for rows.Next() {
		var name, compression string
		require.NoError(t, rows.Scan(&name, &compression))
		assert.Equal(t, "l", compression, "%s should use lz4", name)
		checked++
	}
	require.NoError(t, rows.Err())
	assert.GreaterOrEqual(t, checked, len(expectMonths))
}

func TestExpirePartitions(t *testing.T) {
	ctx := t.Context()
	testClient := newTestClient(ctx, t)
	defer testClient.close(ctx)

	ensureAuditPartitions(ctx, t, testClient)

	expired := []time.Time{utcMonth(2017, time.January), utcMonth(2017, time.February), utcMonth(2017, time.March)}
	// Ends about eleven months ago, so it's inside 365 days plus the margin.
	recent := monthStart(time.Now()).AddDate(0, -12, 0)

	defer dropAuditMonths(ctx, t, testClient, append(expired, recent)...)
	dropAuditMonths(ctx, t, testClient, recent)
	createAuditMonths(ctx, t, testClient, append(expired, recent)...)

	requireKept := func(t *testing.T, table string) {
		t.Helper()
		for _, m := range expired {
			assert.True(t, tableExists(ctx, t, testClient, partitionName(table, m)), "%s should be kept", partitionName(table, m))
		}
	}

	t.Run("refuses a table that isn't managed", func(t *testing.T) {
		_, err := testClient.client.Partitions.ExpirePartitions(ctx, "users", 365)
		require.Error(t, err)
	})

	t.Run("refuses a retention under a day", func(t *testing.T) {
		_, err := testClient.client.Partitions.ExpirePartitions(ctx, "audit_events", 0)
		require.Error(t, err)
		requireKept(t, "audit_events")
	})

	t.Run("gives up on the lock quickly and drops nothing", func(t *testing.T) {
		// A transaction that has read audit_events holds a lock that dropping its partitions waits on.
		tx, err := testClient.client.conn.Begin(ctx)
		require.NoError(t, err)
		_, err = tx.Exec(ctx, "SELECT FROM audit_events LIMIT 1")
		require.NoError(t, err)

		start := time.Now()
		_, err = testClient.client.Partitions.ExpirePartitions(ctx, "audit_events", 365)
		require.Error(t, err)
		assert.Less(t, time.Since(start), 5*time.Second)
		require.NoError(t, tx.Rollback(ctx))

		// The earlier months' drops don't wait, so this checks they were rolled back with the rest.
		requireKept(t, "audit_events")
	})

	t.Run("drops every expired month, oldest first", func(t *testing.T) {
		for _, table := range auditPartitionedTables {
			dropped, err := testClient.client.Partitions.ExpirePartitions(ctx, table, 365)
			require.NoError(t, err)

			// A long-lived local database may hold other expired months, so only the order of these is checked.
			got := []time.Time{}
			for _, m := range dropped {
				if m.Year() == 2017 {
					got = append(got, m)
				}
			}
			assert.Equal(t, expired, got, table)

			for _, m := range expired {
				assert.False(t, tableExists(ctx, t, testClient, partitionName(table, m)), "%s should be dropped", partitionName(table, m))
			}
		}

		assert.True(t, hasAuditMonth(ctx, t, testClient, recent), "a month inside the retention period should be kept")
		assert.True(t, hasAuditMonth(ctx, t, testClient, time.Now()), "the current month should be kept")
	})
}

func TestHasPartition(t *testing.T) {
	ctx := t.Context()
	testClient := newTestClient(ctx, t)
	defer testClient.close(ctx)

	old := []time.Time{utcMonth(2017, time.January), utcMonth(2017, time.February)}
	defer dropAuditMonths(ctx, t, testClient, old...)

	now := time.Now().UTC()
	ensureAuditPartitions(ctx, t, testClient)
	createAuditMonths(ctx, t, testClient, old...)
	execSQL(ctx, t, testClient, "ALTER TABLE audit_events DETACH PARTITION "+partitionName("audit_events", old[1]))

	type testCase struct {
		time      time.Time
		name      string
		table     string
		expectHas bool
	}

	testCases := []testCase{
		{
			name:      "the current month has a partition",
			table:     "audit_events",
			time:      now,
			expectHas: true,
		},
		{
			name:      "any instant in a month with a partition",
			table:     "audit_events",
			time:      time.Date(2017, time.January, 31, 23, 59, 59, 0, time.UTC),
			expectHas: true,
		},
		{
			name:  "a month after the ones created ahead has no partition",
			table: "audit_events",
			time:  monthStart(now).AddDate(0, 3, 0),
		},
		{
			name:  "a detached partition doesn't count",
			table: "audit_events",
			time:  old[1],
		},
		{
			name:      "each table is checked on its own",
			table:     "audit_event_lineage",
			time:      old[1],
			expectHas: true,
		},
		{
			name:  "a table that isn't partitioned has no partitions",
			table: "users",
			time:  now,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			has, err := testClient.client.Partitions.HasPartition(ctx, test.table, test.time)
			require.NoError(t, err)
			assert.Equal(t, test.expectHas, has)
		})
	}
}

func TestAnalyzePartitionedTable(t *testing.T) {
	ctx := t.Context()
	testClient := newTestClient(ctx, t)
	defer testClient.close(ctx)

	ensureAuditPartitions(ctx, t, testClient)

	for _, table := range auditPartitionedTables {
		// Clears last_analyze, which an earlier test or run may have set within the day.
		execSQL(ctx, t, testClient, fmt.Sprintf("SELECT pg_stat_reset_single_table_counters('%s'::regclass)", table))

		analyzed, err := testClient.client.Partitions.AnalyzePartitionedTable(ctx, table)
		require.NoError(t, err)
		assert.True(t, analyzed, "the first run of the day should analyze %s", table)

		// ANALYZE on a partitioned parent records statistics on the parent itself.
		var recent bool
		require.NoError(t, testClient.client.conn.QueryRow(ctx,
			"SELECT last_analyze > now() - interval '1 minute' FROM pg_stat_user_tables WHERE relname = $1", table).Scan(&recent))
		assert.True(t, recent, "%s should be analyzed", table)

		analyzed, err = testClient.client.Partitions.AnalyzePartitionedTable(ctx, table)
		require.NoError(t, err)
		assert.False(t, analyzed, "a second run within the day should skip %s", table)
	}

	_, err := testClient.client.Partitions.AnalyzePartitionedTable(ctx, "users")
	require.Error(t, err, "a table that isn't managed is refused")
}
