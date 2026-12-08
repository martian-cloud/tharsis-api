package worker

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
)

func TestPartitionMaintainerRunOnce(t *testing.T) {
	retentionDays := 400

	newMaintainer := func(t *testing.T) (*PartitionMaintainer, *db.MockPartitions) {
		partitions := db.NewMockPartitions(t)
		testLogger, _ := logger.NewForTest()
		return NewPartitionMaintainer(testLogger, &db.Client{Partitions: partitions}, retentionDays), partitions
	}

	t.Run("creates, expires with the configured retention, analyzes and checks the upcoming month", func(t *testing.T) {
		maintainer, partitions := newMaintainer(t)

		for _, table := range auditPartitionedTables {
			partitions.On("EnsurePartitions", mock.Anything, table, auditPartitionsAhead).Return(nil).Once()
			partitions.On("AnalyzePartitionedTable", mock.Anything, table).Return(true, nil).Once()
			partitions.On("HasPartition", mock.Anything, table, mock.Anything).Return(true, nil).Once()
		}
		partitions.On("ExpirePartitions", mock.Anything, "audit_event_lineage", retentionDays).
			Return([]time.Time{time.Date(2025, 9, 1, 0, 0, 0, 0, time.UTC)}, nil).Once()
		partitions.On("ExpirePartitions", mock.Anything, "audit_events", retentionDays).
			Return([]time.Time{time.Date(2025, 9, 1, 0, 0, 0, 0, time.UTC)}, nil).Once()

		require.NoError(t, maintainer.RunOnce(context.Background()))
	})

	t.Run("doesn't expire audit_events when expiring the lineage table fails", func(t *testing.T) {
		maintainer, partitions := newMaintainer(t)

		for _, table := range auditPartitionedTables {
			partitions.On("EnsurePartitions", mock.Anything, table, auditPartitionsAhead).Return(nil).Once()
		}
		partitions.On("ExpirePartitions", mock.Anything, "audit_event_lineage", retentionDays).Return(nil, errors.New("lock timeout")).Once()

		require.Error(t, maintainer.RunOnce(context.Background()))
	})
}
