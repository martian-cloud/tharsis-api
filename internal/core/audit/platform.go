package audit

import (
	"time"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

// MaintenanceModeEnable records maintenance mode being turned on.
func MaintenanceModeEnable(maintenanceMode *models.MaintenanceMode) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:  ActionMaintenanceModeEnable,
		targets: []Target{{Type: trn.TypeMaintenanceMode, ID: maintenanceMode.Metadata.ID}},
	}
}

// MaintenanceModeDisable records maintenance mode being turned off, targeting the maintenance mode it ends.
func MaintenanceModeDisable(maintenanceMode *models.MaintenanceMode) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:  ActionMaintenanceModeDisable,
		targets: []Target{{Type: trn.TypeMaintenanceMode, ID: maintenanceMode.Metadata.ID}},
	}
}

// AnnouncementCreate records an announcement's creation. The message is free text and isn't recorded.
func AnnouncementCreate(announcement *models.Announcement) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:  ActionAnnouncementCreate,
		targets: []Target{announcementTarget(announcement)},
	}
}

// AnnouncementUpdate records a change to an announcement, naming the fields that differ between previous and
// updated, never their values.
func AnnouncementUpdate(previous, updated *models.Announcement) *CreateAuditEventInput {
	var fields []string
	if previous.Message != updated.Message {
		fields = append(fields, "message")
	}
	if !previous.StartTime.Equal(updated.StartTime) {
		fields = append(fields, "start_time")
	}
	if !announcementTimeEqual(previous.EndTime, updated.EndTime) {
		fields = append(fields, "end_time")
	}
	if previous.Type != updated.Type {
		fields = append(fields, "type")
	}
	if previous.Dismissible != updated.Dismissible {
		fields = append(fields, "dismissible")
	}

	return &CreateAuditEventInput{
		action:  ActionAnnouncementUpdate,
		targets: []Target{announcementTarget(updated)},
		details: &ChangedFieldsDetails{ChangedFields: nonNilFields(fields)},
	}
}

// AnnouncementDelete records an announcement's delete.
func AnnouncementDelete(announcement *models.Announcement) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:  ActionAnnouncementDelete,
		targets: []Target{announcementTarget(announcement)},
	}
}

// ResourceLimitUpdate records a change to a resource limit from previousValue to the limit's value.
func ResourceLimitUpdate(limit *models.ResourceLimit, previousValue int) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:  ActionResourceLimitUpdate,
		targets: []Target{{Type: trn.TypeResourceLimit, ID: limit.Metadata.ID}},
		details: &ResourceLimitUpdateDetails{
			LimitName: limit.Name,
			Value:     limit.Value,
			Previous:  ResourceLimitUpdatePrevious{Value: previousValue},
		},
	}
}

// EmailSuppressionDelete records an address's removal from the email suppression list. The suppression is named
// by ID only: the address is personal data and isn't recorded.
func EmailSuppressionDelete(suppression *models.EmailSuppression) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:  ActionEmailSuppressionDelete,
		targets: []Target{{Type: trn.TypeEmailSuppression, ID: suppression.Metadata.ID}},
	}
}

func announcementTarget(announcement *models.Announcement) Target {
	return Target{Type: trn.TypeAnnouncement, ID: announcement.Metadata.ID}
}

// announcementTimeEqual reports whether two optional times are equal, nil meaning unset.
func announcementTimeEqual(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Equal(*b)
}
