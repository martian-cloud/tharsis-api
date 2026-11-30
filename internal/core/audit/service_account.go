package audit

import (
	"time"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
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
		targets: []Target{{
			Type:      TargetTypeServiceAccount,
			ID:        serviceAccount.Metadata.ID,
			Name:      serviceAccount.Name,
			GroupPath: serviceAccount.GetGroupPath(),
		}},
		details: &ServiceAccountLoginDetails{
			Method:    method,
			Issuer:    issuer,
			ExpiresAt: expiresAt.UTC().Format(occurredAtLayout),
		},
	}
}
