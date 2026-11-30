package db

//go:generate go tool mockery --name AuditPartitions --inpackage --case underscore

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/doug-martin/goqu/v9"
	"github.com/jackc/pgx/v5/pgxpool"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
)

// auditPartitionedTables are the monthly-partitioned audit tables. A month's partitions are created and
// dropped together, in this order, so the sequencer never finds one table's partition without the other's.
var auditPartitionedTables = []string{"audit_events", "audit_event_lineage"}

// auditPartitionsAhead is how many months after the current one get a partition ahead of time.
const auditPartitionsAhead = 2

// auditPartitionSchema holds the partitions, so the API's database role needs CREATE only there rather than on
// public. No search_path includes it, so nothing created in it can shadow a name that another role resolves.
const auditPartitionSchema = "audit_partitions"

// auditDDLLockTimeout makes partition DDL give up and retry next cycle rather than wait behind other work.
const auditDDLLockTimeout = "5s"

// AuditPartitions owns every partition change for the audit tables: creating partitions ahead, expiry by
// detach and drop, and ANALYZE. Its DDL runs on a dedicated pooled connection outside any transaction, which
// DETACH PARTITION ... CONCURRENTLY requires. Every step starts from the catalog and is idempotent, so two
// instances overlapping after a lease expiry is safe.
type AuditPartitions interface {
	// ClaimMaintenanceLease takes or renews the named maintenance lease for leaseDuration, measured on the
	// database clock, and reports whether owner now holds it.
	ClaimMaintenanceLease(ctx context.Context, name string, owner string, leaseDuration time.Duration) (bool, error)
	// EnsureAuditPartitions creates and attaches any missing partition for the month containing now and the
	// months ahead of it, and finishes any half-detached partition.
	EnsureAuditPartitions(ctx context.Context, now time.Time) error
	// ExpireAuditPartitions detaches and drops, oldest first, every month whose upper bound is at or before
	// cutoff. It returns the months it dropped, as their first day.
	ExpireAuditPartitions(ctx context.Context, cutoff time.Time) ([]time.Time, error)
	// HasAuditPartition reports whether every partitioned audit table has an attached partition for the
	// month containing t.
	HasAuditPartition(ctx context.Context, t time.Time) (bool, error)
	// AnalyzeAuditTables runs ANALYZE on the partitioned parents, which autovacuum never analyzes.
	AnalyzeAuditTables(ctx context.Context) error
}

type auditPartitions struct {
	dbClient *Client
}

// auditPartition is one partition found in the catalog.
type auditPartition struct {
	month         time.Time
	name          string
	attached      bool
	detachPending bool
}

// NewAuditPartitions returns an instance of the AuditPartitions interface.
func NewAuditPartitions(dbClient *Client) AuditPartitions {
	return &auditPartitions{dbClient: dbClient}
}

func (a *auditPartitions) ClaimMaintenanceLease(ctx context.Context, name string, owner string, leaseDuration time.Duration) (bool, error) {
	ctx, span := tracer.Start(ctx, "db.ClaimMaintenanceLease")
	defer span.End()

	expiresAt := goqu.L(dbTxStartUTC+" + CAST(? AS DOUBLE PRECISION) * INTERVAL '1 millisecond'", float64(leaseDuration.Milliseconds()))

	// An upsert, so the lease row needs no seed: the first claim creates it, and later claims take it only when
	// it is free, expired or already owned.
	sql, args, err := toSQLWithTag("auditPartitions.ClaimMaintenanceLease", dialect.Insert("audit_maintenance_lease").
		Prepared(true).
		Rows(goqu.Record{"name": name, "lease_owner": owner, "lease_expires_at": expiresAt}).
		OnConflict(goqu.DoUpdate("name", goqu.Record{
			"lease_owner":      goqu.I("excluded.lease_owner"),
			"lease_expires_at": goqu.I("excluded.lease_expires_at"),
		}).Where(goqu.Or(
			goqu.I("audit_maintenance_lease.lease_owner").Eq(goqu.I("excluded.lease_owner")),
			goqu.I("audit_maintenance_lease.lease_expires_at").Lt(goqu.L(dbTxStartUTC)),
		))))
	if err != nil {
		return false, errors.Wrap(err, "failed to generate SQL", errors.WithSpan(span))
	}

	result, err := a.dbClient.getConnection(ctx).Exec(ctx, sql, args...)
	if err != nil {
		return false, errors.Wrap(err, "failed to execute query", errors.WithSpan(span))
	}

	return result.RowsAffected() == 1, nil
}

func (a *auditPartitions) EnsureAuditPartitions(ctx context.Context, now time.Time) error {
	ctx, span := tracer.Start(ctx, "db.EnsureAuditPartitions")
	defer span.End()

	return a.withDDLConnection(ctx, func(conn *pgxpool.Conn) error {
		current := monthStart(now)

		for _, table := range auditPartitionedTables {
			partitions, err := listAuditPartitions(ctx, conn, table)
			if err != nil {
				return err
			}

			byName := map[string]auditPartition{}
			for _, p := range partitions {
				// A concurrent detach that failed partway is finished first; its month is then re-created below
				// only if it is still current or ahead, which a detached month never is.
				if p.detachPending {
					if err = execDDL(ctx, conn, fmt.Sprintf("ALTER TABLE %s DETACH PARTITION %s FINALIZE", table, qualifiedAuditPartition(p.name))); err != nil {
						return err
					}
					p.attached = false
				}
				byName[p.name] = p
			}

			for i := 0; i <= auditPartitionsAhead; i++ {
				month := current.AddDate(0, i, 0)
				name := auditPartitionName(table, month)
				if byName[name].attached {
					continue
				}

				// CREATE TABLE ... PARTITION OF would take an ACCESS EXCLUSIVE lock on the parent, blocking the
				// sequencer and every read. ATTACH takes only SHARE UPDATE EXCLUSIVE, and the new table is empty,
				// so its bound check is instant. LIKE copies column compression only when asked: without
				// INCLUDING COMPRESSION, event_bytes would fall back to pglz. INCLUDING ALL isn't used because
				// it would copy the parent's indexes, which ATTACH creates anyway.
				if err = execDDL(ctx, conn, fmt.Sprintf(
					"CREATE TABLE IF NOT EXISTS %s (LIKE %s INCLUDING DEFAULTS INCLUDING CONSTRAINTS INCLUDING STORAGE INCLUDING COMPRESSION)",
					qualifiedAuditPartition(name), table,
				)); err != nil {
					return err
				}

				if err = execDDL(ctx, conn, fmt.Sprintf(
					"ALTER TABLE %s ATTACH PARTITION %s FOR VALUES FROM ('%s') TO ('%s')",
					table, qualifiedAuditPartition(name), month.Format(time.DateOnly), month.AddDate(0, 1, 0).Format(time.DateOnly),
				)); err != nil {
					return err
				}
			}
		}

		return nil
	})
}

func (a *auditPartitions) ExpireAuditPartitions(ctx context.Context, cutoff time.Time) ([]time.Time, error) {
	ctx, span := tracer.Start(ctx, "db.ExpireAuditPartitions")
	defer span.End()

	dropped := []time.Time{}

	err := a.withDDLConnection(ctx, func(conn *pgxpool.Conn) error {
		// Months are taken from audit_events, the table that drives expiry. A month's lineage partition goes
		// with it, and is dropped first: if a run fails between the two drops, the month's audit_events
		// partition is still there, so the next run finds the month and finishes it.
		partitions, err := listAuditPartitions(ctx, conn, auditPartitionedTables[0])
		if err != nil {
			return err
		}

		// Oldest first, and never a newer month before an older one: sequenced_at never decreases along a log,
		// so dropping in order removes a prefix of every log.
		for _, p := range partitions {
			if p.month.AddDate(0, 1, 0).After(cutoff) {
				break
			}

			for i := len(auditPartitionedTables) - 1; i >= 0; i-- {
				table := auditPartitionedTables[i]
				if err = dropAuditPartition(ctx, conn, table, auditPartitionName(table, p.month)); err != nil {
					return err
				}
			}

			dropped = append(dropped, p.month)
		}

		return nil
	})
	if err != nil {
		return dropped, errors.Wrap(err, "failed to expire audit partitions", errors.WithSpan(span))
	}

	return dropped, nil
}

func (a *auditPartitions) HasAuditPartition(ctx context.Context, t time.Time) (bool, error) {
	ctx, span := tracer.Start(ctx, "db.HasAuditPartition")
	defer span.End()

	conn := a.dbClient.getConnection(ctx)
	for _, table := range auditPartitionedTables {
		partitions, err := listAuditPartitions(ctx, conn, table)
		if err != nil {
			return false, errors.Wrap(err, "failed to list audit partitions", errors.WithSpan(span))
		}

		name := auditPartitionName(table, monthStart(t))
		found := false
		for _, p := range partitions {
			if p.name == name && p.attached {
				found = true
				break
			}
		}
		if !found {
			return false, nil
		}
	}

	return true, nil
}

func (a *auditPartitions) AnalyzeAuditTables(ctx context.Context) error {
	ctx, span := tracer.Start(ctx, "db.AnalyzeAuditTables")
	defer span.End()

	for _, table := range auditPartitionedTables {
		if _, err := a.dbClient.getConnection(ctx).Exec(ctx, "ANALYZE "+table); err != nil {
			return errors.Wrap(err, "failed to analyze %s", table, errors.WithSpan(span))
		}
	}

	return nil
}

// withDDLConnection runs fn on a dedicated pooled connection with a lock timeout. The setting is session-level,
// so it is reset before the connection goes back to the pool; if the reset fails, the connection is closed
// rather than returned with the setting still applied.
func (a *auditPartitions) withDDLConnection(ctx context.Context, fn func(conn *pgxpool.Conn) error) error {
	conn, err := a.dbClient.conn.Acquire(ctx)
	if err != nil {
		return errors.Wrap(err, "failed to acquire connection")
	}

	if _, err = conn.Exec(ctx, "SET lock_timeout = '"+auditDDLLockTimeout+"'"); err != nil {
		conn.Release()
		return errors.Wrap(err, "failed to set lock timeout")
	}

	fnErr := fn(conn)

	// Use a fresh context: the reset must run even when ctx was cancelled mid-DDL.
	if _, err = conn.Exec(context.WithoutCancel(ctx), "RESET lock_timeout"); err != nil {
		_ = conn.Hijack().Close(context.WithoutCancel(ctx))
	} else {
		conn.Release()
	}

	return fnErr
}

// dropAuditPartition detaches and drops one partition. DETACH ... CONCURRENTLY isn't transactional, so a run
// that fails partway leaves the partition pending, and the next run completes it with FINALIZE.
func dropAuditPartition(ctx context.Context, conn *pgxpool.Conn, table, name string) error {
	partitions, err := listAuditPartitions(ctx, conn, table)
	if err != nil {
		return err
	}

	for _, p := range partitions {
		if p.name != name {
			continue
		}

		switch {
		case p.detachPending:
			err = execDDL(ctx, conn, fmt.Sprintf("ALTER TABLE %s DETACH PARTITION %s FINALIZE", table, qualifiedAuditPartition(name)))
		case p.attached:
			err = execDDL(ctx, conn, fmt.Sprintf("ALTER TABLE %s DETACH PARTITION %s CONCURRENTLY", table, qualifiedAuditPartition(name)))
		}
		if err != nil {
			return err
		}
	}

	// A table left behind by a run that detached it but failed before the drop is dropped here too.
	return execDDL(ctx, conn, "DROP TABLE IF EXISTS "+qualifiedAuditPartition(name))
}

// listAuditPartitions returns the table's partitions, attached or pending detach, plus any detached table left
// behind by a failed drop, ordered by month. Months are read from partition names, which only this job
// creates.
func listAuditPartitions(ctx context.Context, conn connection, table string) ([]auditPartition, error) {
	rows, err := conn.Query(ctx, `
		SELECT c.relname, i.inhrelid IS NOT NULL, coalesce(i.inhdetachpending, false)
		FROM pg_class c
		JOIN pg_namespace n ON n.oid = c.relnamespace AND n.nspname = $3
		LEFT JOIN pg_inherits i ON i.inhrelid = c.oid AND i.inhparent = $1::text::regclass
		WHERE c.relkind = 'r' AND c.relname LIKE $2`,
		table, escapeLikePattern(table)+`\_p%`, auditPartitionSchema)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list partitions of %s", table)
	}
	defer rows.Close()

	partitions := []auditPartition{}
	for rows.Next() {
		var p auditPartition
		if err = rows.Scan(&p.name, &p.attached, &p.detachPending); err != nil {
			return nil, errors.Wrap(err, "failed to scan partition")
		}

		month, ok := parseAuditPartitionName(table, p.name)
		if !ok {
			continue
		}
		p.month = month
		partitions = append(partitions, p)
	}

	if err = rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to iterate partitions")
	}

	sort.Slice(partitions, func(i, j int) bool { return partitions[i].month.Before(partitions[j].month) })

	return partitions, nil
}

func execDDL(ctx context.Context, conn *pgxpool.Conn, sql string) error {
	if _, err := conn.Exec(ctx, sql); err != nil {
		return errors.Wrap(err, "failed to execute %q", sql)
	}
	return nil
}

// auditPartitionName returns the partition name for a table and month, for example audit_events_p2026_12.
func auditPartitionName(table string, month time.Time) string {
	return fmt.Sprintf("%s_p%04d_%02d", table, month.Year(), int(month.Month()))
}

// qualifiedAuditPartition returns a partition's name qualified with its schema, for DDL.
func qualifiedAuditPartition(name string) string {
	return auditPartitionSchema + "." + name
}

func parseAuditPartitionName(table, name string) (time.Time, bool) {
	var year, month int
	if _, err := fmt.Sscanf(name, table+"_p%04d_%02d", &year, &month); err != nil {
		return time.Time{}, false
	}
	t := time.Date(year, time.Month(month), 1, 0, 0, 0, 0, time.UTC)
	if auditPartitionName(table, t) != name {
		return time.Time{}, false
	}
	return t, true
}

// monthStart returns the first instant of t's month in UTC. Tharsis stores TIMESTAMP values in UTC, so
// partition bounds are UTC month starts.
func monthStart(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
}
