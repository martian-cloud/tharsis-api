package worker

import (
	"context"
	"time"

	"github.com/google/uuid"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/sign"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/events"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/maintenance"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/objectstore"
)

// Start starts the audit log's background work. Partition maintenance runs once before the log workers start,
// so the current month's partition exists before anything is sequenced, then hourly. A failure here only delays
// sequencing; events wait in the outbox. retention is the platform-wide event retention.
//
// objectStore receives tiles and checkpoints. It must be the object store plugin itself, not the tracked store
// from objectstoregc: audit objects have no owner row, so its janitor would delete them. piiKeys encrypts user
// actors' personal data as events are sealed. logEvents writes every sequenced event and published checkpoint to
// the process's log output as well.
func Start(
	ctx context.Context,
	appLogger logger.Logger,
	logEvents bool,
	dbClient *db.Client,
	maintenanceMonitor maintenance.Monitor,
	eventManager *events.EventManager,
	objectStore objectstore.ObjectStore,
	checkpointKeys sign.CheckpointKeyManager,
	piiKeys *audit.PIIKeyring,
	retention time.Duration,
) {
	instanceID := uuid.NewString()

	partitionMaintainer := NewPartitionMaintainer(appLogger, dbClient, instanceID, retention)
	if err := partitionMaintainer.RunOnce(ctx); err != nil {
		appLogger.Errorf("Audit partition maintenance failed at startup: %v", err)
	}
	partitionMaintainer.Start(ctx)

	// Event entries get their own logger, so that neither LOG_LEVEL nor sampling drops them.
	var eventLogger logger.Logger
	if logEvents {
		eventLogger = logger.NewUndroppable("audit")
	}

	NewLogWorker(appLogger, eventLogger, dbClient, maintenanceMonitor, eventManager, objectStore, checkpointKeys, piiKeys, instanceID).Start(ctx)
}
