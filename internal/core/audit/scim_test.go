package audit_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit/audittest"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
)

func TestSCIMTokenCreate(t *testing.T) {
	const scimTestAdminID = "0193a1b2-0000-7000-8000-0000000004c1"
	const scimTestTokenID = "dc05adc5-4535-4251-9cc3-c01d77cbc9e9"

	dbClient := db.Client{}
	recorder := audittest.Stub(t, &dbClient)
	caller := auth.NewUserCaller(&models.User{Metadata: models.ResourceMetadata{ID: scimTestAdminID}}, nil, nil, nil, nil)

	expiresAt := time.Date(2026, 12, 1, 10, 30, 0, 0, time.UTC)
	token := &models.SCIMToken{Metadata: models.ResourceMetadata{ID: scimTestTokenID}, ExpiresAt: &expiresAt}

	require.NoError(t, audit.CreateAuditEvent(auth.WithCaller(context.Background(), caller), &dbClient, audit.SCIMTokenCreate(token)))
	require.Len(t, recorder.Events(), 1)

	// The token has no record to target, and its event goes to the system log with no activity event.
	event := recorder.Events()[0]
	assert.Equal(t, audit.ActionSCIMTokenCreate, event.Action)
	assert.Empty(t, event.RootGroupID)
	assert.Empty(t, event.Targets)
	assert.JSONEq(t, `{"token_id":"`+scimTestTokenID+`","expires_at":"2026-12-01T10:30:00.000000Z"}`, string(event.Details))
	assert.Empty(t, recorder.ActivityEvents())
}
