package db

//go:generate go tool mockery --name Partitions --inpackage --case underscore

import (
	"context"
	"fmt"
	"time"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
)

// Partitions maintains the monthly partitions of partitioned tables. The DDL runs in SECURITY DEFINER functions
// defined by migrations, so the API's database role needs only EXECUTE on them. The caller passes each table's
// policy; the database refuses any table its managed_partitioned_tables function doesn't list. The functions take
// months from the database clock and serialize on an advisory lock, so every instance can call them.
type Partitions interface {
	// EnsurePartitions creates and attaches any missing partition of table for the current UTC month and the
	// monthsAhead months after it.
	EnsurePartitions(ctx context.Context, table string, monthsAhead int) error
	// ExpirePartitions drops, oldest first, every month of table that ended more than retentionDays plus a day ago,
	// and returns the months it dropped, as their first day. The caller enforces any minimum retention.
	ExpirePartitions(ctx context.Context, table string, retentionDays int) ([]time.Time, error)
	// HasPartition reports whether table has an attached partition for the month containing t.
	HasPartition(ctx context.Context, table string, t time.Time) (bool, error)
	// AnalyzePartitionedTable runs ANALYZE on table unless it was analyzed within the last day, and reports whether
	// it ran.
	AnalyzePartitionedTable(ctx context.Context, table string) (bool, error)
}

type partitions struct {
	dbClient *Client
}

// NewPartitions returns an instance of the Partitions interface.
func NewPartitions(dbClient *Client) Partitions {
	return &partitions{dbClient: dbClient}
}

func (p *partitions) EnsurePartitions(ctx context.Context, table string, monthsAhead int) error {
	ctx, span := tracer.Start(ctx, "db.EnsurePartitions")
	defer span.End()

	if _, err := p.dbClient.getConnection(ctx).Exec(ctx, "SELECT ensure_partitions($1, $2)", table, monthsAhead); err != nil {
		return errors.Wrap(err, "failed to ensure partitions of %s", table, errors.WithSpan(span))
	}

	return nil
}

func (p *partitions) ExpirePartitions(ctx context.Context, table string, retentionDays int) ([]time.Time, error) {
	ctx, span := tracer.Start(ctx, "db.ExpirePartitions")
	defer span.End()

	rows, err := p.dbClient.getConnection(ctx).Query(ctx, "SELECT * FROM expire_partitions($1, $2)", table, retentionDays)
	if err != nil {
		return nil, errors.Wrap(err, "failed to expire partitions of %s", table, errors.WithSpan(span))
	}
	defer rows.Close()

	dropped := []time.Time{}
	for rows.Next() {
		var month time.Time
		if err = rows.Scan(&month); err != nil {
			return nil, errors.Wrap(err, "failed to scan expired month", errors.WithSpan(span))
		}
		dropped = append(dropped, month.UTC())
	}

	// The drops are one transaction, so an error here means none of them happened.
	if err = rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to expire partitions of %s", table, errors.WithSpan(span))
	}

	return dropped, nil
}

func (p *partitions) HasPartition(ctx context.Context, table string, t time.Time) (bool, error) {
	ctx, span := tracer.Start(ctx, "db.HasPartition")
	defer span.End()

	var has bool
	err := p.dbClient.getConnection(ctx).QueryRow(ctx, `
		SELECT EXISTS (
			SELECT FROM pg_inherits
			WHERE inhparent = to_regclass(format('public.%I', $1::text))
			AND inhrelid = to_regclass(format('public.%I', $2::text))
			AND NOT inhdetachpending
		)`,
		table, partitionName(table, t)).Scan(&has)
	if err != nil {
		return false, errors.Wrap(err, "failed to check partition of %s", table, errors.WithSpan(span))
	}

	return has, nil
}

func (p *partitions) AnalyzePartitionedTable(ctx context.Context, table string) (bool, error) {
	ctx, span := tracer.Start(ctx, "db.AnalyzePartitionedTable")
	defer span.End()

	var analyzed bool
	if err := p.dbClient.getConnection(ctx).QueryRow(ctx, "SELECT analyze_partitioned_table($1)", table).Scan(&analyzed); err != nil {
		return false, errors.Wrap(err, "failed to analyze %s", table, errors.WithSpan(span))
	}

	return analyzed, nil
}

// partitionName returns the name of table's partition for the UTC month containing t, for example
// audit_events_p2026_12. It must match the names ensure_partitions creates.
func partitionName(table string, t time.Time) string {
	t = t.UTC()
	return fmt.Sprintf("%s_p%04d_%02d", table, t.Year(), int(t.Month()))
}

// monthStart returns the first instant of t's month in UTC. Tharsis stores TIMESTAMP values in UTC, so
// partition bounds are UTC month starts.
func monthStart(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
}
