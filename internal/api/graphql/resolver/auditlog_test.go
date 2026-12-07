package resolver

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/auditevent"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
)

func TestAuditLogBatchFunc(t *testing.T) {
	svc := auditevent.NewMockService(t)
	ctx := (&State{ServiceCatalog: &services.Catalog{AuditEventService: svc}}).Attach(context.Background())

	// The service leaves out the logs the caller can't view, so they resolve as null.
	svc.On("GetAuditLogsByIDs", mock.Anything, []string{"open", "closed", "missing"}).
		Return([]models.AuditLog{{Metadata: models.ResourceMetadata{ID: "open"}}}, nil).Once()

	batch, err := auditLogBatchFunc(ctx, []string{"open", "closed", "missing"})
	require.NoError(t, err)
	assert.Len(t, batch, 1)
	assert.Equal(t, "open", batch["open"].(models.AuditLog).Metadata.ID)

	failing := auditevent.NewMockService(t)
	ctx = (&State{ServiceCatalog: &services.Catalog{AuditEventService: failing}}).Attach(context.Background())
	failing.On("GetAuditLogsByIDs", mock.Anything, []string{"open"}).Return(nil, errors.New("database down"))

	_, err = auditLogBatchFunc(ctx, []string{"open"})
	assert.Error(t, err, "an error fails the batch")
}
