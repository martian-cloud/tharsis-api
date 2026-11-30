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

	svc.On("GetAuditLogByID", mock.Anything, "open").Return(&models.AuditLog{Metadata: models.ResourceMetadata{ID: "open"}}, nil)
	svc.On("GetAuditLogByID", mock.Anything, "closed").
		Return(nil, errors.New("forbidden", errors.WithErrorCode(errors.EForbidden)))
	svc.On("GetAuditLogByID", mock.Anything, "missing").
		Return(nil, errors.New("not found", errors.WithErrorCode(errors.ENotFound)))

	batch, err := auditLogBatchFunc(ctx, []string{"open", "closed", "missing"})
	require.NoError(t, err)
	assert.Len(t, batch, 1, "logs the caller can't view are left out, so they resolve as null")
	assert.Equal(t, "open", batch["open"].(models.AuditLog).Metadata.ID)

	failing := auditevent.NewMockService(t)
	ctx = (&State{ServiceCatalog: &services.Catalog{AuditEventService: failing}}).Attach(context.Background())
	failing.On("GetAuditLogByID", mock.Anything, "open").Return(nil, errors.New("database down"))

	_, err = auditLogBatchFunc(ctx, []string{"open"})
	assert.Error(t, err, "other errors fail the batch")
}
