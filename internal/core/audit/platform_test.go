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
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

const (
	platformTestUserID         = "0193a1b2-0000-7000-8000-0000000003c1"
	platformTestMaintenanceID  = "0193a1b2-0000-7000-8000-0000000003c2"
	platformTestAnnouncementID = "0193a1b2-0000-7000-8000-0000000003c3"
	platformTestLimitID        = "0193a1b2-0000-7000-8000-0000000003c4"
	platformTestSuppressionID  = "0193a1b2-0000-7000-8000-0000000003c5"
)

type platformTestCase struct {
	input   *audit.CreateAuditEventInput
	name    string
	action  audit.Action
	details string
	targets []audit.Target
}

// platformTestRun writes the test's input as an admin user and checks it is a system-log event with no activity
// event. The signing key tests use it too.
func platformTestRun(t *testing.T, test platformTestCase) {
	t.Helper()

	caller := auth.NewUserCaller(&models.User{Metadata: models.ResourceMetadata{ID: platformTestUserID}, Username: "admin"},
		nil, nil, nil, nil)
	dbClient := db.Client{}
	recorder := audittest.Stub(t, &dbClient)

	require.NoError(t, audit.CreateAuditEvent(auth.WithCaller(context.Background(), caller), &dbClient, test.input))

	require.Equal(t, []audit.Action{test.action}, recorder.Actions())
	event := recorder.Event(test.action)
	assert.Empty(t, event.RootGroupID)
	assert.Empty(t, event.NamespacePathSnapshot)
	assert.Equal(t, test.targets, event.Targets)
	assert.JSONEq(t, test.details, string(event.Details))
	assert.Empty(t, recorder.ActivityEvents())
}

func platformTestAnnouncement() *models.Announcement {
	return &models.Announcement{
		Metadata:    models.ResourceMetadata{ID: platformTestAnnouncementID},
		Message:     "Upgrade on Saturday",
		StartTime:   time.Date(2026, 11, 9, 12, 0, 0, 0, time.UTC),
		Type:        models.AnnouncementTypeInfo,
		Dismissible: true,
	}
}

func TestPlatformConstructors(t *testing.T) {
	maintenanceMode := &models.MaintenanceMode{Metadata: models.ResourceMetadata{ID: platformTestMaintenanceID}}
	maintenanceTarget := audit.Target{Type: trn.TypeMaintenanceMode, ID: platformTestMaintenanceID}
	announcementTarget := audit.Target{Type: trn.TypeAnnouncement, ID: platformTestAnnouncementID}

	endTime := time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)
	changed := platformTestAnnouncement()
	changed.Message = "Upgrade on Sunday"
	changed.StartTime = changed.StartTime.Add(time.Hour)
	changed.EndTime = &endTime
	changed.Type = models.AnnouncementTypeWarning
	changed.Dismissible = false

	// The same instants in another zone, as the database may return them, aren't changes.
	sameInstants := platformTestAnnouncement()
	sameInstants.StartTime = sameInstants.StartTime.In(time.FixedZone("UTC+2", 2*60*60))
	withEndTime := platformTestAnnouncement()
	withEndTime.EndTime = &endTime
	sameEndTime := platformTestAnnouncement()
	sameEndTime.EndTime = new(endTime.In(time.FixedZone("UTC+2", 2*60*60)))

	tests := []platformTestCase{
		{
			name:    "maintenance_mode.enable",
			input:   audit.MaintenanceModeEnable(maintenanceMode),
			action:  audit.ActionMaintenanceModeEnable,
			targets: []audit.Target{maintenanceTarget},
			details: `{}`,
		},
		{
			name:    "maintenance_mode.disable",
			input:   audit.MaintenanceModeDisable(maintenanceMode),
			action:  audit.ActionMaintenanceModeDisable,
			targets: []audit.Target{maintenanceTarget},
			details: `{}`,
		},
		{
			name:    "announcement.create records no message",
			input:   audit.AnnouncementCreate(platformTestAnnouncement()),
			action:  audit.ActionAnnouncementCreate,
			targets: []audit.Target{announcementTarget},
			details: `{}`,
		},
		{
			name:    "announcement.update of every field",
			input:   audit.AnnouncementUpdate(platformTestAnnouncement(), changed),
			action:  audit.ActionAnnouncementUpdate,
			targets: []audit.Target{announcementTarget},
			details: `{"changed_fields":["message","start_time","end_time","type","dismissible"]}`,
		},
		{
			name:    "announcement.update with the same instants",
			input:   audit.AnnouncementUpdate(withEndTime, sameEndTime),
			action:  audit.ActionAnnouncementUpdate,
			targets: []audit.Target{announcementTarget},
			details: `{"changed_fields":[]}`,
		},
		{
			name:    "announcement.update with the same start time in another zone",
			input:   audit.AnnouncementUpdate(platformTestAnnouncement(), sameInstants),
			action:  audit.ActionAnnouncementUpdate,
			targets: []audit.Target{announcementTarget},
			details: `{"changed_fields":[]}`,
		},
		{
			name:    "announcement.delete",
			input:   audit.AnnouncementDelete(platformTestAnnouncement()),
			action:  audit.ActionAnnouncementDelete,
			targets: []audit.Target{announcementTarget},
			details: `{}`,
		},
		{
			name: "resource_limit.update",
			input: audit.ResourceLimitUpdate(&models.ResourceLimit{
				Metadata: models.ResourceMetadata{ID: platformTestLimitID},
				Name:     "ResourceLimitGroupTreeDepth",
				Value:    30,
			}, 20),
			action:  audit.ActionResourceLimitUpdate,
			targets: []audit.Target{{Type: trn.TypeResourceLimit, ID: platformTestLimitID}},
			details: `{"limit_name":"ResourceLimitGroupTreeDepth","value":30,"previous":{"value":20}}`,
		},
		{
			name: "email_suppression.delete records no address",
			input: audit.EmailSuppressionDelete(&models.EmailSuppression{
				Metadata: models.ResourceMetadata{ID: platformTestSuppressionID},
				Address:  "jane@example.invalid",
			}),
			action:  audit.ActionEmailSuppressionDelete,
			targets: []audit.Target{{Type: trn.TypeEmailSuppression, ID: platformTestSuppressionID}},
			details: `{}`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			platformTestRun(t, test)
		})
	}
}
