package audit_test

import (
	"context"
	"testing"
	"time"

	"github.com/aws/smithy-go/ptr"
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
	serviceAccountTestCallerID = "0193a1b2-0000-7000-8000-0000000002a1"
	serviceAccountTestID       = "0193a1b2-0000-7000-8000-0000000002a2"
	serviceAccountTestGroupID  = "0193a1b2-0000-7000-8000-0000000002a3"
)

func TestServiceAccountConstructors(t *testing.T) {
	policy := func(issuer, sub string) models.OIDCTrustPolicy {
		return models.OIDCTrustPolicy{
			Issuer:          issuer,
			BoundClaimsType: models.BoundClaimsTypeString,
			BoundClaims:     map[string]string{"sub": sub},
		}
	}

	expiresAt := time.Date(2027, 2, 7, 12, 0, 0, 0, time.UTC)
	serviceAccount := &models.ServiceAccount{
		Metadata:    models.ResourceMetadata{ID: serviceAccountTestID, TRN: trn.TypeServiceAccount.Build("acme/team/deployer")},
		Name:        "deployer",
		Description: "deploys",
		GroupID:     serviceAccountTestGroupID,
		// The issuer shared by two policies is recorded once.
		OIDCTrustPolicies: []models.OIDCTrustPolicy{
			policy("https://gitlab.example.com", "a"),
			policy("https://github.example.com", "b"),
			policy("https://gitlab.example.com", "c"),
		},
		ClientSecretHash:      ptr.String("hash"),
		ClientSecretExpiresAt: &expiresAt,
	}

	withoutCredentials := *serviceAccount
	withoutCredentials.OIDCTrustPolicies = nil
	withoutCredentials.ClientSecretHash = nil
	withoutCredentials.ClientSecretExpiresAt = nil

	changed := *serviceAccount
	changed.Description = "deploys everything"
	changed.OIDCTrustPolicies = []models.OIDCTrustPolicy{policy("https://gitlab.example.com", "d")}
	changed.ClientSecretHash = nil

	// Going from nil to empty trust policies isn't a change.
	unchanged := withoutCredentials
	unchanged.OIDCTrustPolicies = []models.OIDCTrustPolicy{}

	target := audit.Target{Type: trn.TypeServiceAccount, ID: serviceAccountTestID, Name: "deployer", GroupPath: "acme/team"}

	tests := []struct {
		input           *audit.CreateAuditEventInput
		name            string
		action          audit.Action
		details         string
		activityAction  models.ActivityEventAction
		activityType    models.ActivityEventTargetType
		activityID      string
		activityPayload string
	}{
		{
			name:           "create with trust policies and client credentials",
			input:          audit.ServiceAccountCreate(serviceAccount),
			action:         audit.ActionServiceAccountCreate,
			details:        `{"oidc_trust_policy_issuers":["https://gitlab.example.com","https://github.example.com"],"client_credentials_enabled":true}`,
			activityAction: models.ActionCreate,
			activityType:   models.TargetServiceAccount,
			activityID:     serviceAccountTestID,
		},
		{
			name:           "create without credentials",
			input:          audit.ServiceAccountCreate(&withoutCredentials),
			action:         audit.ActionServiceAccountCreate,
			details:        `{}`,
			activityAction: models.ActionCreate,
			activityType:   models.TargetServiceAccount,
			activityID:     serviceAccountTestID,
		},
		{
			name:           "update every field",
			input:          audit.ServiceAccountUpdate(serviceAccount, &changed),
			action:         audit.ActionServiceAccountUpdate,
			details:        `{"changed_fields":["description","oidc_trust_policies","client_credentials_enabled"],"oidc_trust_policy_issuers":["https://gitlab.example.com"]}`,
			activityAction: models.ActionUpdate,
			activityType:   models.TargetServiceAccount,
			activityID:     serviceAccountTestID,
		},
		{
			name:           "update with nothing changed",
			input:          audit.ServiceAccountUpdate(&withoutCredentials, &unchanged),
			action:         audit.ActionServiceAccountUpdate,
			details:        `{"changed_fields":[]}`,
			activityAction: models.ActionUpdate,
			activityType:   models.TargetServiceAccount,
			activityID:     serviceAccountTestID,
		},
		{
			name:            "delete is recorded on the group",
			input:           audit.ServiceAccountDelete(serviceAccount),
			action:          audit.ActionServiceAccountDelete,
			details:         `{}`,
			activityAction:  models.ActionDeleteChildResource,
			activityType:    models.TargetGroup,
			activityID:      serviceAccountTestGroupID,
			activityPayload: `{"name":"deployer","id":"` + serviceAccountTestID + `","type":"SERVICE_ACCOUNT"}`,
		},
		{
			name:    "client credentials reset has no activity event",
			input:   audit.ServiceAccountClientCredentialsReset(serviceAccount),
			action:  audit.ActionServiceAccountClientCredentialsReset,
			details: `{"expires_at":"2027-02-07T12:00:00.000000Z"}`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			// A user caller gets the activity event; the system doesn't.
			for _, isUser := range []bool{true, false} {
				event, activityEvents := serviceAccountTestWrite(t, isUser, test.input)

				assert.Equal(t, test.action, event.Action)
				assert.Equal(t, "acme/team", event.NamespacePathSnapshot)
				assert.Equal(t, audittest.GroupID("acme"), event.RootGroupID)
				assert.Equal(t, []audit.Target{target}, event.Targets)
				assert.JSONEq(t, test.details, string(event.Details))

				if !isUser || test.activityAction == "" {
					assert.Empty(t, activityEvents)
					continue
				}
				require.Len(t, activityEvents, 1)
				assert.Equal(t, test.activityAction, activityEvents[0].Action)
				assert.Equal(t, test.activityType, activityEvents[0].TargetType)
				assert.Equal(t, test.activityID, activityEvents[0].TargetID)
				assert.Equal(t, "acme/team", *activityEvents[0].NamespacePath)
				if test.activityPayload == "" {
					assert.Nil(t, activityEvents[0].Payload)
				} else {
					assert.JSONEq(t, test.activityPayload, string(activityEvents[0].Payload))
				}
			}
		})
	}
}

// serviceAccountTestWrite writes input as a user or the system, and returns the event and activity events written.
func serviceAccountTestWrite(t *testing.T, isUser bool, input *audit.CreateAuditEventInput) (*audit.Event, []*models.ActivityEvent) {
	t.Helper()

	var caller auth.Caller = &auth.SystemCaller{}
	if isUser {
		caller = auth.NewUserCaller(&models.User{Metadata: models.ResourceMetadata{ID: serviceAccountTestCallerID}}, nil, nil, nil, nil)
	}

	dbClient := db.Client{}
	recorder := audittest.Stub(t, &dbClient)
	require.NoError(t, audit.CreateAuditEvent(auth.WithCaller(context.Background(), caller), &dbClient, input))
	require.Len(t, recorder.Events(), 1)

	return recorder.Events()[0], recorder.ActivityEvents()
}
