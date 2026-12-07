package worker

import (
	"context"
	"time"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/metric"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
)

const (
	// partitionMaintenanceInterval is how often the job runs after its startup run.
	partitionMaintenanceInterval = time.Hour
	// missingPartitionWarning is how long before a month starts its partition must exist.
	missingPartitionWarning = 7 * 24 * time.Hour
	// auditPartitionsAhead is how many months after the current one get a partition ahead of time.
	auditPartitionsAhead = 2
)

// auditPartitionedTables are the monthly-partitioned audit tables, in the order they're expired. The lineage table
// goes first: if expiring audit_events then fails, its month is still there for the next run to find, whereas the
// reverse order could leave a lineage month behind for good.
var auditPartitionedTables = []string{"audit_event_lineage", "audit_events"}

var (
	partitionMaintenanceFailures = metric.NewCounter("audit_partition_maintenance_failures_total", "Number of failed audit partition maintenance runs.")
	partitionsDroppedTotal       = metric.NewCounter("audit_partitions_dropped_total", "Number of expired monthly audit partitions dropped.")
	partitionMissing             = metric.NewGaugeVec("audit_partition_missing", "1 when the audit partition for the month starting within 7 days is missing; alarm on 1.", nil).WithLabelValues()
)

// PartitionMaintainer schedules partition maintenance for the audit tables: it creates partitions ahead, drops
// expired months, and analyzes the tables once a day. It runs in every instance; the database functions it calls
// serialize on an advisory lock and skip an analyze that isn't due, so instances need no coordination of their own.
type PartitionMaintainer struct {
	dbClient      *db.Client
	logger        logger.Logger
	retentionDays int
}

// NewPartitionMaintainer creates a PartitionMaintainer. retentionDays is the platform-wide body retention, which
// config validation keeps at or above MinAuditEventRetentionDays.
func NewPartitionMaintainer(logger logger.Logger, dbClient *db.Client, retentionDays int) *PartitionMaintainer {
	return &PartitionMaintainer{
		dbClient:      dbClient,
		logger:        logger,
		retentionDays: retentionDays,
	}
}

// Start runs maintenance hourly in the background until ctx is done. Call RunOnce first at startup, before the
// log workers start, so the current month's partition exists before anything is sequenced.
func (m *PartitionMaintainer) Start(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(partitionMaintenanceInterval)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if err := m.RunOnce(ctx); err != nil {
					m.logger.Errorf("audit partition maintenance failed: %v", err)
				}
			}
		}
	}()
}

// RunOnce runs one maintenance cycle. Every step is idempotent, and a step another instance is running at the
// same time is skipped until the next cycle.
func (m *PartitionMaintainer) RunOnce(ctx context.Context) error {
	err := m.runOnce(ctx)
	if err != nil {
		partitionMaintenanceFailures.Inc()
	}
	return err
}

func (m *PartitionMaintainer) runOnce(ctx context.Context) error {
	for _, table := range auditPartitionedTables {
		if err := m.dbClient.Partitions.EnsurePartitions(ctx, table, auditPartitionsAhead); err != nil {
			return errors.Wrap(err, "failed to create audit partitions")
		}
	}

	// A month is dropped once its upper bound plus the retention period plus a day has passed. A failed drop
	// changes nothing, and the next run retries.
	for _, table := range auditPartitionedTables {
		dropped, err := m.dbClient.Partitions.ExpirePartitions(ctx, table, m.retentionDays)
		if err != nil {
			return errors.Wrap(err, "failed to expire audit partitions")
		}
		partitionsDroppedTotal.Add(float64(len(dropped)))
		for _, month := range dropped {
			m.logger.Infow("Dropped expired audit partition.", "table", table, "month", month.Format("2006-01"))
		}
	}

	// The database analyzes a table only when a day has passed since its last analyze, whichever instance ran it.
	for _, table := range auditPartitionedTables {
		if _, err := m.dbClient.Partitions.AnalyzePartitionedTable(ctx, table); err != nil {
			return errors.Wrap(err, "failed to analyze audit tables")
		}
	}

	// Creating two months ahead leaves about two months of slack, so a missing partition this close to its
	// month means the job has been failing.
	upcoming := time.Now().UTC().Add(missingPartitionWarning)
	missing := 0.0
	for _, table := range auditPartitionedTables {
		has, err := m.dbClient.Partitions.HasPartition(ctx, table, upcoming)
		if err != nil {
			return errors.Wrap(err, "failed to check upcoming audit partition")
		}
		if !has {
			missing = 1
		}
	}
	partitionMissing.Set(missing)

	return nil
}
