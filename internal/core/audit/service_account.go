package audit

import (
	"reflect"
	"time"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

// ServiceAccountLoginMethod is how a service account logged in.
type ServiceAccountLoginMethod string

// ServiceAccountLoginMethod values.
const (
	ServiceAccountLoginMethodOIDCFederated     ServiceAccountLoginMethod = "oidc_federated"
	ServiceAccountLoginMethodClientCredentials ServiceAccountLoginMethod = "client_credentials"
)

// loginAuthMethods maps a login method to the actor's auth method: the credential the login presented.
var loginAuthMethods = map[ServiceAccountLoginMethod]AuthMethod{
	ServiceAccountLoginMethodOIDCFederated:     AuthMethodOIDCToken,
	ServiceAccountLoginMethodClientCredentials: AuthMethodClientSecret,
}

// ServiceAccountLoginDetails is the service_account.login details schema.
type ServiceAccountLoginDetails struct {
	Method ServiceAccountLoginMethod `json:"method"`
	// Issuer is the issuer of the trust policy the OIDC token satisfied; empty for client credentials.
	Issuer string `json:"issuer,omitempty"`
	// ExpiresAt is when the issued token expires, in RFC 3339.
	ExpiresAt string `json:"expires_at,omitempty"`
}

// ServiceAccountLogin records a service account token being issued for a successful login. A login runs
// before the service account has a token, so the actor is the service account itself, authenticated by the
// credential it logged in with. The event goes to the log of the service account's group. issuer is the
// matched trust policy's issuer for an OIDC login, and empty for client credentials.
func ServiceAccountLogin(
	serviceAccount *models.ServiceAccount,
	method ServiceAccountLoginMethod,
	issuer string,
	expiresAt time.Time,
) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:        ActionServiceAccountLogin,
		namespacePath: serviceAccount.GetGroupPath(),
		actor: &Actor{
			Type:        ActorTypeServiceAccount,
			ID:          serviceAccount.Metadata.ID,
			TRNSnapshot: serviceAccount.Metadata.TRN,
			// An unknown method gives an empty auth method, which the envelope schema rejects.
			Auth: ActorAuth{Method: loginAuthMethods[method]},
		},
		targets: []Target{serviceAccountTarget(serviceAccount)},
		details: &ServiceAccountLoginDetails{
			Method:    method,
			Issuer:    issuer,
			ExpiresAt: expiresAt.UTC().Format(occurredAtLayout),
		},
	}
}

// ServiceAccountCreate records a service account's creation. Trust policies are recorded by issuer only, since
// their bound claims are free text.
func ServiceAccountCreate(serviceAccount *models.ServiceAccount) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:        ActionServiceAccountCreate,
		namespacePath: serviceAccount.GetGroupPath(),
		targets:       []Target{serviceAccountTarget(serviceAccount)},
		details: &ServiceAccountDetails{
			OIDCTrustPolicyIssuers:   trustPolicyIssuers(serviceAccount.OIDCTrustPolicies),
			ClientCredentialsEnabled: serviceAccount.ClientCredentialsEnabled(),
		},
		activity: &activityEvent{
			action:     models.ActionCreate,
			targetType: models.TargetServiceAccount,
			targetID:   serviceAccount.Metadata.ID,
		},
	}
}

// ServiceAccountUpdate records an update to a service account: the fields that changed from previous, and the
// trust policy issuers it has now.
func ServiceAccountUpdate(previous, serviceAccount *models.ServiceAccount) *CreateAuditEventInput {
	changedFields := []string{}
	if previous.Description != serviceAccount.Description {
		changedFields = append(changedFields, "description")
	}
	if !trustPoliciesEqual(previous.OIDCTrustPolicies, serviceAccount.OIDCTrustPolicies) {
		changedFields = append(changedFields, "oidc_trust_policies")
	}
	if previous.ClientCredentialsEnabled() != serviceAccount.ClientCredentialsEnabled() {
		changedFields = append(changedFields, "client_credentials_enabled")
	}

	return &CreateAuditEventInput{
		action:        ActionServiceAccountUpdate,
		namespacePath: serviceAccount.GetGroupPath(),
		targets:       []Target{serviceAccountTarget(serviceAccount)},
		details: &ServiceAccountUpdateDetails{
			ChangedFields:          changedFields,
			OIDCTrustPolicyIssuers: trustPolicyIssuers(serviceAccount.OIDCTrustPolicies),
		},
		activity: &activityEvent{
			action:     models.ActionUpdate,
			targetType: models.TargetServiceAccount,
			targetID:   serviceAccount.Metadata.ID,
		},
	}
}

// ServiceAccountDelete records a service account's deletion, in its group's log.
func ServiceAccountDelete(serviceAccount *models.ServiceAccount) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:        ActionServiceAccountDelete,
		namespacePath: serviceAccount.GetGroupPath(),
		targets:       []Target{serviceAccountTarget(serviceAccount)},
		details:       &DeleteDetails{},
		activity: deleteChildActivity(models.TargetGroup, serviceAccount.GroupID,
			models.TargetServiceAccount, serviceAccount.Metadata.ID, serviceAccount.Name),
	}
}

// ServiceAccountClientCredentialsReset records a new client secret being issued for a service account. The secret
// itself is never recorded, only when it expires.
func ServiceAccountClientCredentialsReset(serviceAccount *models.ServiceAccount) *CreateAuditEventInput {
	details := &ExpiryDetails{}
	if serviceAccount.ClientSecretExpiresAt != nil {
		details.ExpiresAt = formatTime(*serviceAccount.ClientSecretExpiresAt)
	}

	return &CreateAuditEventInput{
		action:        ActionServiceAccountClientCredentialsReset,
		namespacePath: serviceAccount.GetGroupPath(),
		targets:       []Target{serviceAccountTarget(serviceAccount)},
		details:       details,
	}
}

// serviceAccountTarget is a service account as a target, named so it stays identifiable after it is deleted.
func serviceAccountTarget(serviceAccount *models.ServiceAccount) Target {
	return Target{
		Type:      trn.TypeServiceAccount,
		ID:        serviceAccount.Metadata.ID,
		Name:      serviceAccount.Name,
		GroupPath: serviceAccount.GetGroupPath(),
	}
}

// trustPolicyIssuers returns the distinct issuers of policies, in order, or nil for none.
func trustPolicyIssuers(policies []models.OIDCTrustPolicy) []string {
	var issuers []string
	seen := map[string]bool{}
	for _, policy := range policies {
		if !seen[policy.Issuer] {
			seen[policy.Issuer] = true
			issuers = append(issuers, policy.Issuer)
		}
	}
	return issuers
}

// trustPoliciesEqual reports whether two trust policy lists are the same, treating nil and empty as equal.
func trustPoliciesEqual(a, b []models.OIDCTrustPolicy) bool {
	if len(a) == 0 && len(b) == 0 {
		return true
	}
	return reflect.DeepEqual(a, b)
}
