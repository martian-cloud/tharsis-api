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
	// partitionLeaseName is the audit_maintenance_lease row that picks the instance running maintenance.
	partitionLeaseName = "partitions"
	// partitionLeaseDuration outlasts a normal cycle. The holder renews it between steps, because a concurrent
	// detach can wait a long time for older snapshots to finish.
	partitionLeaseDuration = 10 * time.Minute
	// partitionMaintenanceInterval is how often the job runs after its startup run.
	partitionMaintenanceInterval = time.Hour
	// expiryMargin is added to the retention period before a partition is dropped. It also absorbs verifier
	// clock error in the early-expiry check.
	expiryMargin = 24 * time.Hour
	// analyzeInterval is how often the partitioned parents are analyzed, besides after a drop.
	analyzeInterval = 24 * time.Hour
	// missingPartitionWarning is how long before a month starts its partition must exist.
	missingPartitionWarning = 7 * 24 * time.Hour
)

var (
	partitionMaintenanceFailures = metric.NewCounter("audit_partition_maintenance_failures_total", "Number of failed audit partition maintenance runs.")
	partitionsDroppedTotal       = metric.NewCounter("audit_partitions_dropped_total", "Number of expired monthly audit partitions dropped.")
	partitionMissing             = metric.NewGaugeVec("audit_partition_missing", "1 when the audit partition for the month starting within 7 days is missing; alarm on 1.", nil).WithLabelValues()
)

// PartitionMaintainer owns every partition change for the audit event tables: it creates partitions two months
// ahead, drops expired months, and analyzes the partitioned parents. It runs in every instance, and a lease row
// picks the one instance that does the work in each cycle.
type PartitionMaintainer struct {
	lastAnalyzed time.Time
	dbClient     *db.Client
	logger       logger.Logger
	instanceID   string
	retention    time.Duration
}

// NewPartitionMaintainer creates a PartitionMaintainer. retention is the platform-wide body retention.
func NewPartitionMaintainer(logger logger.Logger, dbClient *db.Client, instanceID string, retention time.Duration) *PartitionMaintainer {
	return &PartitionMaintainer{
		dbClient:   dbClient,
		logger:     logger,
		instanceID: instanceID,
		retention:  retention,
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

// RunOnce runs one maintenance cycle if this instance can take the lease. Every step is idempotent and starts
// from the catalog, so a cycle that overlaps another instance's after a lease expiry is safe.
func (m *PartitionMaintainer) RunOnce(ctx context.Context) error {
	err := m.runOnce(ctx)
	if err != nil {
		partitionMaintenanceFailures.Inc()
	}
	return err
}

func (m *PartitionMaintainer) runOnce(ctx context.Context) error {
	claimed, err := m.dbClient.AuditPartitions.ClaimMaintenanceLease(ctx, partitionLeaseName, m.instanceID, partitionLeaseDuration)
	if err != nil {
		return errors.Wrap(err, "failed to claim partition maintenance lease")
	}
	if !claimed {
		return nil
	}

	now := time.Now().UTC()

	if err = m.dbClient.AuditPartitions.EnsureAuditPartitions(ctx, now); err != nil {
		return errors.Wrap(err, "failed to create audit partitions")
	}

	if err = m.renewLease(ctx); err != nil {
		return err
	}

	// A month is dropped once its upper bound plus the retention period plus a day has passed. Every row in a
	// month expires together, and months go oldest first, so each drop removes a prefix of every log.
	dropped, err := m.dbClient.AuditPartitions.ExpireAuditPartitions(ctx, now.Add(-m.retention-expiryMargin))
	partitionsDroppedTotal.Add(float64(len(dropped)))
	for _, month := range dropped {
		m.logger.Infow("Dropped expired audit partition.", "month", month.Format("2006-01"))
	}
	if err != nil {
		return errors.Wrap(err, "failed to expire audit partitions")
	}

	if err = m.renewLease(ctx); err != nil {
		return err
	}

	if len(dropped) > 0 || time.Since(m.lastAnalyzed) >= analyzeInterval {
		if err = m.dbClient.AuditPartitions.AnalyzeAuditTables(ctx); err != nil {
			return errors.Wrap(err, "failed to analyze audit tables")
		}
		m.lastAnalyzed = time.Now()
	}

	// Creating two months ahead leaves about two months of slack, so a missing partition this close to its
	// month means the job has been failing.
	upcoming, err := m.dbClient.AuditPartitions.HasAuditPartition(ctx, now.Add(missingPartitionWarning))
	if err != nil {
		return errors.Wrap(err, "failed to check upcoming audit partition")
	}
	if upcoming {
		partitionMissing.Set(0)
	} else {
		partitionMissing.Set(1)
	}

	return nil
}

func (m *PartitionMaintainer) renewLease(ctx context.Context) error {
	claimed, err := m.dbClient.AuditPartitions.ClaimMaintenanceLease(ctx, partitionLeaseName, m.instanceID, partitionLeaseDuration)
	if err != nil {
		return errors.Wrap(err, "failed to renew partition maintenance lease")
	}
	if !claimed {
		return errors.New("lost the partition maintenance lease")
	}
	return nil
}
