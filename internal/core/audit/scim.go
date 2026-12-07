package audit

import "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"

// SCIMTokenCreate records a system admin issuing the SCIM token, which invalidates the previous one. The token
// itself is never recorded.
func SCIMTokenCreate(token *models.SCIMToken) *CreateAuditEventInput {
	details := &ExpiryDetails{TokenID: token.Metadata.ID}
	if token.ExpiresAt != nil {
		details.ExpiresAt = formatTime(*token.ExpiresAt)
	}

	return &CreateAuditEventInput{
		action:  ActionSCIMTokenCreate,
		details: details,
	}
}
