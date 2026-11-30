package audit

import (
	"time"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
)

// AdminModeDetails is the admin_mode details schema.
type AdminModeDetails struct {
	// ExpiresAt is when admin mode ends unless it is deactivated first, in RFC 3339.
	ExpiresAt string `json:"expires_at,omitempty"`
}

// UserAdminModeActivate records a system admin activating admin mode until expiresAt. Activating it again while
// it is active records another activation, with the new expiry. Write it before the user's update in the same
// transaction: the actor's auth.admin_mode then records the mode the user acted in, which is off.
func UserAdminModeActivate(user *models.User, expiresAt time.Time) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:  ActionUserAdminModeActivate,
		targets: []Target{{Type: TargetTypeUser, ID: user.Metadata.ID}},
		details: &AdminModeDetails{ExpiresAt: expiresAt.UTC().Format(occurredAtLayout)},
	}
}

// UserAdminModeDeactivate records a system admin deactivating admin mode before it expired. Expiry itself is
// not an action and records no event. Write it before the user's update in the same transaction, so the actor's
// auth.admin_mode records that the user acted in admin mode.
func UserAdminModeDeactivate(user *models.User) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:  ActionUserAdminModeDeactivate,
		targets: []Target{{Type: TargetTypeUser, ID: user.Metadata.ID}},
	}
}

// MaxErasureRefLength is the longest erasure request reference an erasure records.
const MaxErasureRefLength = 128

// UserAuditPIIEraseDetails is the user.audit_pii_erase details schema.
type UserAuditPIIEraseDetails struct {
	// KID is the destroyed audit PII key, whose envelopes can no longer be decrypted.
	KID string `json:"kid,omitempty"`
	// ErasureRef is the approved erasure request the key was destroyed for.
	ErasureRef string `json:"erasure_ref,omitempty"`
}

// UserAuditPIIErase records a system admin erasing a user's personal data: destroying the user's audit PII key and
// clearing the client IPs of the user's events. It names the destroyed key, never the person, so it has no targets
// and is written to the system log. Write it in the erasure's transaction.
func UserAuditPIIErase(kid string, erasureRef string) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:  ActionUserAuditPIIErase,
		details: &UserAuditPIIEraseDetails{KID: kid, ErasureRef: erasureRef},
	}
}
