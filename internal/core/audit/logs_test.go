package audit_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit/audittest"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

func TestCloseRootLog(t *testing.T) {
	const (
		rootID      = "0193a1b2-0000-7000-8000-0000000000c1"
		logID       = "0193a1b2-0000-7000-8000-0000000000c2"
		migrationID = "0193a1b2-0000-7000-8000-0000000000c3"
	)

	root := &models.Group{Metadata: models.ResourceMetadata{ID: rootID}, Name: "acme", FullPath: "acme"}
	rootGroupID := rootID
	openLog := &models.AuditLog{Metadata: models.ResourceMetadata{ID: logID}, RootGroupID: &rootGroupID}
	closedAt := time.Now()

	tests := []struct {
		name          string
		group         *models.Group
		log           *models.AuditLog
		getLogErr     error
		reason        audit.LogClosedReason
		migrationID   string
		expectDetails string
		expectError   bool
	}{
		{
			name:          "tenant deleted",
			group:         root,
			log:           openLog,
			reason:        audit.LogClosedReasonTenantDeleted,
			expectDetails: `{"reason":"tenant_deleted"}`,
		},
		{
			name:          "root demoted",
			group:         root,
			log:           openLog,
			reason:        audit.LogClosedReasonRootDemoted,
			migrationID:   migrationID,
			expectDetails: `{"reason":"root_demoted","migration_id":"` + migrationID + `"}`,
		},
		{
			name:        "not a root group",
			group:       &models.Group{Metadata: models.ResourceMetadata{ID: rootID}, ParentID: logID, FullPath: "acme/sub"},
			reason:      audit.LogClosedReasonTenantDeleted,
			expectError: true,
		},
		{
			name:        "root has no log",
			group:       root,
			reason:      audit.LogClosedReasonTenantDeleted,
			expectError: true,
		},
		{
			name:        "root's log is already closed",
			group:       root,
			log:         &models.AuditLog{Metadata: models.ResourceMetadata{ID: logID}, ClosedAt: &closedAt},
			reason:      audit.LogClosedReasonTenantDeleted,
			expectError: true,
		},
		{
			name:        "log lookup fails",
			group:       root,
			getLogErr:   errors.New("db down"),
			reason:      audit.LogClosedReasonTenantDeleted,
			expectError: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			auditLogs := db.NewMockAuditLogs(t)
			dbClient := db.Client{AuditLogs: auditLogs}
			recorder := audittest.Stub(t, &dbClient)

			auditLogs.On("GetAuditLogForRoot", mock.Anything, mock.MatchedBy(func(id *string) bool {
				return id != nil && *id == rootID
			})).Return(test.log, test.getLogErr).Maybe()

			// The event must be queued before the log closes.
			auditLogs.On("CloseAuditLog", mock.Anything, rootID).Return(nil).Run(func(mock.Arguments) {
				assert.Equal(t, []audit.Action{audit.ActionAuditLogClosed}, recorder.Actions())
			}).Maybe()

			ctx := auth.WithCaller(context.Background(), &auth.SystemCaller{})
			closed, err := audit.CloseRootLog(ctx, &dbClient, test.group, test.reason, test.migrationID)

			if test.expectError {
				require.Error(t, err)
				assert.Empty(t, recorder.Actions())
				auditLogs.AssertNotCalled(t, "CloseAuditLog", mock.Anything, mock.Anything)
				return
			}

			require.NoError(t, err)
			assert.Equal(t, test.log, closed)
			auditLogs.AssertCalled(t, "CloseAuditLog", mock.Anything, rootID)

			event := recorder.Event(audit.ActionAuditLogClosed)
			require.NotNil(t, event)
			assert.Equal(t, "acme", event.NamespacePathSnapshot)
			assert.Equal(t, audittest.GroupID("acme"), event.RootGroupID)
			assert.Equal(t, []audit.Target{{Type: trn.TypeAuditLog, ID: logID}}, event.Targets)
			assert.JSONEq(t, test.expectDetails, string(event.Details))
			assert.Empty(t, recorder.ActivityEvents())
		})
	}
}
