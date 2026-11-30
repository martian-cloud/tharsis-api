package audit

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
)

// adminCaller is a system admin with admin mode active, as RecoverAuditLog requires.
func adminCaller(t *testing.T) auth.Caller {
	expires := time.Now().UTC().Add(time.Hour)
	admin := &models.User{
		Metadata: models.ResourceMetadata{ID: callerUserID}, Username: "jane", Email: "jane@example.com",
		Admin: true, AdminModeExpiration: &expires,
	}

	users := db.NewMockUsers(t)
	users.On("GetUserByID", mock.Anything, callerUserID).Return(admin, nil).Maybe()

	return auth.NewUserCaller(admin, nil, &db.Client{Users: users}, nil, ptr(userSessionID))
}

func TestNewAuditLogRecoveredEvent(t *testing.T) {
	const logID = "0193a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b"
	ctx := auth.WithClientIP(auth.WithCaller(context.Background(), adminCaller(t)), "10.0.0.1")

	keyring, keys := newTestKeyring(t)
	stored, err := keyring.createWrapped(callerUserID)
	require.NoError(t, err)
	stored.ID = testKID
	keys.On("GetLiveKeys", mock.Anything, []string{callerUserID}).Return([]db.AuditPIIKey{*stored}, nil)

	t.Run("a tenant log's event is on its root, with the lost range", func(t *testing.T) {
		log := &models.AuditLog{Metadata: models.ResourceMetadata{ID: logID}, RootGroupID: ptr(rootGroupID)}

		event, err := NewAuditLogRecoveredEvent(ctx, keyring, log, 1187, 1220)
		require.NoError(t, err)

		id, err := uuid.Parse(event.Metadata.ID)
		require.NoError(t, err)
		assert.Equal(t, uuid.Version(7), id.Version(), "event IDs are UUIDv7s")

		// Sealed with its ID, valid against the catalog, with search columns from the bytes.
		require.NoError(t, schemas.validate(event.EventBytes))
		assert.Equal(t, string(ActionAuditLogRecovered), event.Action)
		assert.Equal(t, rootGroupID, *event.GroupID)
		assert.Equal(t, []string{rootGroupID}, event.LineageIDs)
		assert.Equal(t, []string{logID}, event.TargetIDs)
		assert.Equal(t, string(ActorTypeUser), event.ActorType)
		assert.True(t, event.AdminMode)

		parsed, err := ParseEvent(event.EventBytes)
		require.NoError(t, err)
		assert.Equal(t, event.Metadata.ID, parsed.EventID)
		assert.Equal(t, rootGroupID, parsed.RootGroupID, "ties the event to the tenant like every event in its log")
		assert.Empty(t, parsed.NamespacePathSnapshot)

		details, err := ParseDetails(parsed.DetailsSchema, parsed.Details)
		require.NoError(t, err)
		assert.Equal(t, &LogRecoveredDetails{LostStart: 1187, LostEnd: 1220}, details)

		// The actor's personal data is sealed under their key, like any user-actor event's.
		assert.Equal(t, "10.0.0.1", *event.ActorIP)
		require.NotNil(t, parsed.ActorPII)
		live, err := keyring.LiveKeys(ctx, []string{callerUserID})
		require.NoError(t, err)
		pii, err := live[callerUserID].Open(event.Metadata.ID, callerUserID, parsed.ActorPII)
		require.NoError(t, err)
		assert.Equal(t, &ActorPII{Username: "jane", Email: "jane@example.com", IP: "10.0.0.1"}, pii)
	})

	t.Run("fails until the intermediate data key loads", func(t *testing.T) {
		log := &models.AuditLog{Metadata: models.ResourceMetadata{ID: logID}}
		unloaded := NewPIIKeyring(&db.Client{}, nil, "")

		_, err := NewAuditLogRecoveredEvent(ctx, unloaded, log, 0, 3)
		assert.Equal(t, errors.EServiceUnavailable, errors.ErrorCode(err))
	})

	t.Run("the system log's event has no root", func(t *testing.T) {
		log := &models.AuditLog{Metadata: models.ResourceMetadata{ID: logID}}

		event, err := NewAuditLogRecoveredEvent(ctx, keyring, log, 0, 3)
		require.NoError(t, err)
		assert.Nil(t, event.GroupID)
		assert.Empty(t, event.LineageIDs)

		parsed, err := ParseEvent(event.EventBytes)
		require.NoError(t, err)
		assert.Empty(t, parsed.RootGroupID)

		details, err := ParseDetails(parsed.DetailsSchema, parsed.Details)
		require.NoError(t, err)
		assert.Equal(t, &LogRecoveredDetails{LostStart: 0, LostEnd: 3}, details, "no restore point when none is given")
	})

	t.Run("an empty or inverted range is refused", func(t *testing.T) {
		log := &models.AuditLog{Metadata: models.ResourceMetadata{ID: logID}}
		for _, r := range [][2]int64{{5, 5}, {6, 5}, {-1, 2}} {
			_, err := NewAuditLogRecoveredEvent(ctx, keyring, log, r[0], r[1])
			assert.Error(t, err, "range %v", r)
		}
	})
}

func TestCreateAuditEventRefusesOwnLogActions(t *testing.T) {
	ctx := auth.WithCaller(context.Background(), adminCaller(t))

	// audit_log.recovered is appended straight into its log, so it can never be queued.
	err := CreateAuditEvent(ctx, &db.Client{}, &CreateAuditEventInput{action: ActionAuditLogRecovered})
	assert.ErrorContains(t, err, "appended straight into its log")
}
