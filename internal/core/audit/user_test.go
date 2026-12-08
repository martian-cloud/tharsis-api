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
	userTestCallerID  = "0193a1b2-0000-7000-8000-0000000004d1"
	userTestUserID    = "0193a1b2-0000-7000-8000-0000000004d2"
	userTestSessionID = "0193a1b2-0000-7000-8000-0000000004d3"
	userTestEventID   = "0193a1b2-0000-7000-8000-0000000004d4"
)

func TestUserConstructors(t *testing.T) {
	user := &models.User{Metadata: models.ResourceMetadata{ID: userTestUserID}, Username: "jdoe", Email: "jdoe@example.com", Active: true}
	session := &models.UserSession{Metadata: models.ResourceMetadata{ID: userTestSessionID}, UserID: userTestUserID}
	expiresAt := time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)

	updated := *user
	updated.Email, updated.Active, updated.SCIMExternalID, updated.SCIMIDPIssuerURL = "jane@example.com", false, "ext-1", "https://idp.example.com"
	updated.PasswordHash, updated.Admin = []byte("hash"), true

	admin := *user
	admin.Admin = true

	userTarget := audit.Target{Type: trn.TypeUser, ID: userTestUserID}
	sessionTarget := audit.Target{Type: trn.TypeUserSession, ID: userTestSessionID}

	tests := []struct {
		input   *audit.CreateAuditEventInput
		name    string
		action  audit.Action
		details string
		targets []audit.Target
	}{
		{
			name:    "session revoke",
			input:   audit.UserSessionRevoke(session),
			action:  audit.ActionUserSessionRevoke,
			targets: []audit.Target{sessionTarget, userTarget},
			details: `{}`,
		},
		{
			name:    "create by an admin",
			input:   audit.UserCreate(user, audit.UserCreateSourceAdmin),
			action:  audit.ActionUserCreate,
			targets: []audit.Target{userTarget},
			details: `{"source":"admin","admin":false}`,
		},
		{
			// Creating an admin writes no user.admin_status_update, so the create records it.
			name:    "create of an admin with a password",
			input:   audit.UserCreate(&updated, audit.UserCreateSourceAdmin),
			action:  audit.ActionUserCreate,
			targets: []audit.Target{userTarget},
			details: `{"source":"admin","admin":true,"password_set":true}`,
		},
		{
			name:    "create by SCIM",
			input:   audit.UserCreate(user, audit.UserCreateSourceSCIM),
			action:  audit.ActionUserCreate,
			targets: []audit.Target{userTarget},
			details: `{"source":"scim","admin":false}`,
		},
		{
			// Admin status and password have their own actions.
			name:    "update records the changed fields, never their values",
			input:   audit.UserUpdate(user, &updated),
			action:  audit.ActionUserUpdate,
			targets: []audit.Target{userTarget},
			details: `{"changed_fields":["email","active","scim_external_id","scim_idp_issuer_url"],"active":false,` +
				`"previous":{"active":true}}`,
		},
		{
			name:    "delete",
			input:   audit.UserDelete(user),
			action:  audit.ActionUserDelete,
			targets: []audit.Target{userTarget},
			details: `{}`,
		},
		{
			name:    "admin status granted",
			input:   audit.UserAdminStatusUpdate(&admin),
			action:  audit.ActionUserAdminStatusUpdate,
			targets: []audit.Target{userTarget},
			details: `{"admin":true,"previous":{"admin":false}}`,
		},
		{
			name:    "admin status revoked",
			input:   audit.UserAdminStatusUpdate(user),
			action:  audit.ActionUserAdminStatusUpdate,
			targets: []audit.Target{userTarget},
			details: `{"admin":false,"previous":{"admin":true}}`,
		},
		{
			name:    "personal data read",
			input:   audit.UserAuditPIIDecrypt(userTestUserID, userTestEventID),
			action:  audit.ActionUserAuditPIIDecrypt,
			targets: []audit.Target{userTarget},
			details: `{"event_id":"` + userTestEventID + `"}`,
		},
		{
			name:    "password set",
			input:   audit.UserPasswordSet(&updated),
			action:  audit.ActionUserPasswordSet,
			targets: []audit.Target{userTarget},
			details: `{}`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			caller := auth.NewUserCaller(&models.User{Metadata: models.ResourceMetadata{ID: userTestCallerID}}, nil, nil, nil, nil)
			event, activityEvents := userTestWrite(auth.WithCaller(context.Background(), caller), t, test.input)

			assert.Equal(t, test.action, event.Action)
			// Users have no namespace, so their actions go to the system log and write no activity event.
			assert.Empty(t, event.RootGroupID)
			assert.Equal(t, test.targets, event.Targets)
			assert.JSONEq(t, test.details, string(event.Details))
			assert.Equal(t, userTestCallerID, event.Actor.ID)
			assert.Empty(t, activityEvents)
		})
	}

	// The user acting through their session.
	sessionCtx := auth.WithCaller(context.Background(), auth.NewUserCaller(user, nil, nil, nil, &session.Metadata.ID))

	t.Run("login", func(t *testing.T) {
		input := audit.UserLogin(user, session, audit.UserLoginMethodIDPToken, "https://idp.example.com", expiresAt)
		event, _ := userTestWrite(sessionCtx, t, input)

		assert.Equal(t, audit.ActionUserLogin, event.Action)
		assert.Equal(t, []audit.Target{userTarget, sessionTarget}, event.Targets)
		assert.JSONEq(t, `{"method":"idp_token","idp_issuer":"https://idp.example.com","expires_at":"2030-01-02T03:04:05.000000Z"}`,
			string(event.Details))
		userTestAssertSessionActor(t, event)
	})

	t.Run("login without a known client", func(t *testing.T) {
		event, _ := userTestWrite(sessionCtx, t, audit.UserLogin(user, session, audit.UserLoginMethodPassword, "", expiresAt))

		assert.JSONEq(t, `{"method":"password","expires_at":"2030-01-02T03:04:05.000000Z"}`, string(event.Details))
	})

	t.Run("login with an unknown method fails", func(t *testing.T) {
		dbClient := db.Client{}
		recorder := audittest.Stub(t, &dbClient)
		err := audit.CreateAuditEvent(sessionCtx, &dbClient, audit.UserLogin(user, session, "magic", "", expiresAt))
		assert.Error(t, err)
		assert.Empty(t, recorder.Actions())
	})

	t.Run("logout", func(t *testing.T) {
		event, _ := userTestWrite(sessionCtx, t, audit.UserLogout(user, session))

		assert.Equal(t, audit.ActionUserLogout, event.Action)
		assert.Equal(t, []audit.Target{userTarget, sessionTarget}, event.Targets)
		assert.JSONEq(t, `{}`, string(event.Details))
		userTestAssertSessionActor(t, event)
	})

	t.Run("create on first IdP sign-in", func(t *testing.T) {
		// The new user is the actor, authenticated by the IdP token, with no session yet.
		ctx := auth.WithCaller(context.Background(), auth.NewUserCaller(user, nil, nil, nil, nil))
		event, _ := userTestWrite(ctx, t, audit.UserSignInCreate(user))

		assert.Equal(t, audit.ActionUserCreate, event.Action)
		assert.Equal(t, []audit.Target{userTarget}, event.Targets)
		assert.JSONEq(t, `{"source":"idp_sign_in","admin":false}`, string(event.Details))
		assert.Equal(t, audit.ActorTypeUser, event.Actor.Type)
		assert.Equal(t, userTestUserID, event.Actor.ID)
		assert.Equal(t, audit.AuthMethodIDPToken, event.Actor.Auth.Method)
	})
}

// userTestAssertSessionActor asserts the actor is the user acting through the test session.
func userTestAssertSessionActor(t *testing.T, event *audit.Event) {
	t.Helper()
	assert.Equal(t, audit.ActorTypeUser, event.Actor.Type)
	assert.Equal(t, userTestUserID, event.Actor.ID)
	assert.Equal(t, audit.AuthMethodUserSession, event.Actor.Auth.Method)
	assert.Equal(t, userTestSessionID, event.Actor.Auth.TokenID)
}

// userTestWrite writes input on ctx and returns the event and activity events written.
func userTestWrite(ctx context.Context, t *testing.T, input *audit.CreateAuditEventInput) (*audit.Event, []*models.ActivityEvent) {
	t.Helper()

	dbClient := db.Client{}
	recorder := audittest.Stub(t, &dbClient)
	require.NoError(t, audit.CreateAuditEvent(ctx, &dbClient, input))
	require.Len(t, recorder.Events(), 1)

	return recorder.Events()[0], recorder.ActivityEvents()
}
