package worker

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
)

func TestPartitionMaintainerRunOnce(t *testing.T) {
	retention := 365 * 24 * time.Hour

	newMaintainer := func(t *testing.T) (*PartitionMaintainer, *db.MockAuditPartitions) {
		partitions := db.NewMockAuditPartitions(t)
		testLogger, _ := logger.NewForTest()
		return NewPartitionMaintainer(testLogger, &db.Client{AuditPartitions: partitions}, instanceID, retention), partitions
	}

	t.Run("does nothing without the lease", func(t *testing.T) {
		maintainer, partitions := newMaintainer(t)
		partitions.On("ClaimMaintenanceLease", mock.Anything, partitionLeaseName, instanceID, partitionLeaseDuration).Return(false, nil).Once()

		require.NoError(t, maintainer.RunOnce(context.Background()))
	})

	t.Run("creates, expires with the retention margin, analyzes and checks the upcoming month", func(t *testing.T) {
		maintainer, partitions := newMaintainer(t)
		before := time.Now().UTC()

		partitions.On("ClaimMaintenanceLease", mock.Anything, partitionLeaseName, instanceID, partitionLeaseDuration).Return(true, nil)
		partitions.On("EnsureAuditPartitions", mock.Anything, mock.Anything).Return(nil).Once()
		partitions.On("ExpireAuditPartitions", mock.Anything, mock.MatchedBy(func(cutoff time.Time) bool {
			// A month is dropped only once its upper bound is a day past the retention period.
			want := before.Add(-retention - 24*time.Hour)
			return !cutoff.Before(want) && cutoff.Sub(want) < time.Minute
		})).Return([]time.Time{time.Date(2025, 9, 1, 0, 0, 0, 0, time.UTC)}, nil).Once()
		partitions.On("AnalyzeAuditTables", mock.Anything).Return(nil).Once()
		partitions.On("HasAuditPartition", mock.Anything, mock.Anything).Return(true, nil).Once()

		require.NoError(t, maintainer.RunOnce(context.Background()))
		assert.False(t, maintainer.lastAnalyzed.IsZero())

		// The next run within a day, with nothing dropped, doesn't analyze again.
		partitions.On("EnsureAuditPartitions", mock.Anything, mock.Anything).Return(nil).Once()
		partitions.On("ExpireAuditPartitions", mock.Anything, mock.Anything).Return([]time.Time{}, nil).Once()
		partitions.On("HasAuditPartition", mock.Anything, mock.Anything).Return(true, nil).Once()

		require.NoError(t, maintainer.RunOnce(context.Background()))
		partitions.AssertNumberOfCalls(t, "AnalyzeAuditTables", 1)
	})

	t.Run("stops when it loses the lease mid-run", func(t *testing.T) {
		maintainer, partitions := newMaintainer(t)

		partitions.On("ClaimMaintenanceLease", mock.Anything, partitionLeaseName, instanceID, partitionLeaseDuration).Return(true, nil).Once()
		partitions.On("EnsureAuditPartitions", mock.Anything, mock.Anything).Return(nil).Once()
		partitions.On("ClaimMaintenanceLease", mock.Anything, partitionLeaseName, instanceID, partitionLeaseDuration).Return(false, nil).Once()

		require.Error(t, maintainer.RunOnce(context.Background()))
	})
}
