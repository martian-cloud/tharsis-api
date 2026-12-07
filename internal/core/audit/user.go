package audit

import (
	"time"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

// UserAdminModeActivate records a system admin activating admin mode until expiresAt. Activating it again while
// it is active records another activation, with the new expiry. Write it before the user's update in the same
// transaction: the actor's auth.admin_mode then records the mode the user acted in, which is off.
func UserAdminModeActivate(user *models.User, expiresAt time.Time) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:  ActionUserAdminModeActivate,
		targets: []Target{{Type: trn.TypeUser, ID: user.Metadata.ID}},
		details: &ExpiryDetails{ExpiresAt: formatTime(expiresAt)},
	}
}

// UserAdminModeDeactivate records a system admin deactivating admin mode before it expired. Expiry itself is
// not an action and records no event. Write it before the user's update in the same transaction, so the actor's
// auth.admin_mode records that the user acted in admin mode.
func UserAdminModeDeactivate(user *models.User) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:  ActionUserAdminModeDeactivate,
		targets: []Target{{Type: trn.TypeUser, ID: user.Metadata.ID}},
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

// UserAuditPIIDecryptDetails is the user.audit_pii_decrypt details schema.
type UserAuditPIIDecryptDetails struct {
	// EventID is the event whose actor's personal data was read.
	EventID string `json:"event_id,omitempty"`
}

// UserAuditPIIDecrypt records a system admin reading the personal data recorded with a user's event. It names the
// user by ID and the event, never the data, nor whether any was returned, which would tie the user to an erasure.
// A read that returns nothing is recorded too, since the read is the access. Write it before returning the data.
func UserAuditPIIDecrypt(userID string, eventID string) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:  ActionUserAuditPIIDecrypt,
		targets: []Target{{Type: trn.TypeUser, ID: userID}},
		details: &UserAuditPIIDecryptDetails{EventID: eventID},
	}
}

// UserLogin records a user session being created for a successful login, or a CLI access token being issued for an
// existing session through the OAuth code exchange. idpIssuer is set for an IdP token.
func UserLogin(
	user *models.User,
	session *models.UserSession,
	method UserLoginMethod,
	idpIssuer string,
	expiresAt time.Time,
) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:  ActionUserLogin,
		targets: []Target{userTarget(user), userSessionTarget(session)},
		details: &UserLoginDetails{
			Method:    method,
			IDPIssuer: idpIssuer,
			ExpiresAt: formatTime(expiresAt),
		},
	}
}

// UserLogout records a user ending their session.
func UserLogout(user *models.User, session *models.UserSession) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:  ActionUserLogout,
		targets: []Target{userTarget(user), userSessionTarget(session)},
	}
}

// UserSessionRevoke records a user session being revoked by its user or an admin.
func UserSessionRevoke(session *models.UserSession) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:  ActionUserSessionRevoke,
		targets: []Target{userSessionTarget(session), {Type: trn.TypeUser, ID: session.UserID}},
	}
}

// UserCreate records a user being created by an admin or a SCIM client.
func UserCreate(user *models.User, source UserCreateSource) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:  ActionUserCreate,
		targets: []Target{userTarget(user)},
		details: &UserCreateDetails{Source: source, Admin: user.Admin, PasswordSet: len(user.PasswordHash) > 0},
	}
}

// UserSignInCreate records a user being created on their first IdP sign-in.
func UserSignInCreate(user *models.User) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:  ActionUserCreate,
		targets: []Target{userTarget(user)},
		details: &UserCreateDetails{Source: UserCreateSourceIDPSignIn, Admin: user.Admin},
	}
}

// UserUpdate records an update to a user, such as a SCIM client changing their email or deactivating them: the
// fields that changed from previous, never their values, and whether the user is now active. Admin status, password and admin mode have their own
// actions, so they aren't listed.
func UserUpdate(previous, user *models.User) *CreateAuditEventInput {
	changedFields := []string{}
	if previous.Username != user.Username {
		changedFields = append(changedFields, "username")
	}
	if previous.Email != user.Email {
		changedFields = append(changedFields, "email")
	}
	if previous.Active != user.Active {
		changedFields = append(changedFields, "active")
	}
	if previous.SCIMExternalID != user.SCIMExternalID {
		changedFields = append(changedFields, "scim_external_id")
	}
	if previous.SCIMIDPIssuerURL != user.SCIMIDPIssuerURL {
		changedFields = append(changedFields, "scim_idp_issuer_url")
	}

	return &CreateAuditEventInput{
		action:  ActionUserUpdate,
		targets: []Target{userTarget(user)},
		details: userUpdateDetails(changedFields, previous, user),
	}
}

// UserDelete records a user's deletion by an admin or a SCIM client. It doesn't erase the user's audit PII.
func UserDelete(user *models.User) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:  ActionUserDelete,
		targets: []Target{userTarget(user)},
	}
}

// userUpdateDetails returns a user update's details, with the user's previous state when it changed.
func userUpdateDetails(changedFields []string, previous, user *models.User) *UserUpdateDetails {
	details := &UserUpdateDetails{ChangedFields: changedFields, Active: user.Active}
	if previous.Active != user.Active {
		details.Previous = &UserUpdatePrevious{Active: previous.Active}
	}
	return details
}

// UserAdminStatusUpdate records a system admin granting or revoking a user's system admin status, which is now
// user.Admin.
func UserAdminStatusUpdate(user *models.User) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:  ActionUserAdminStatusUpdate,
		targets: []Target{userTarget(user)},
		// The status is recorded only when it changes, so it was the opposite before.
		details: &UserAdminStatusUpdateDetails{Admin: user.Admin, Previous: UserAdminStatusUpdatePrevious{Admin: !user.Admin}},
	}
}

// UserPasswordSet records a user setting their password. Neither the password nor its hash is recorded.
func UserPasswordSet(user *models.User) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:  ActionUserPasswordSet,
		targets: []Target{userTarget(user)},
	}
}

// userTarget is a user as a target, by ID only: a username or email is personal data.
func userTarget(user *models.User) Target {
	return Target{Type: trn.TypeUser, ID: user.Metadata.ID}
}

// userSessionTarget is a user session as a target.
func userSessionTarget(session *models.UserSession) Target {
	return Target{Type: trn.TypeUserSession, ID: session.Metadata.ID}
}
