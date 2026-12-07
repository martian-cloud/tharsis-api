package audit_test

import (
	"context"
	"net/url"
	"testing"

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
	vcsTestCallerID   = "0193a1b2-0000-7000-8000-0000000002a1"
	vcsTestProviderID = "0193a1b2-0000-7000-8000-0000000002a2"
	vcsTestGroupID    = "0193a1b2-0000-7000-8000-0000000002a3"
	vcsTestLinkID     = "0193a1b2-0000-7000-8000-0000000002a4"
)

// vcsTestActivity is the activity event a test expects, with its payload as JSON ("" for none). It is in the
// event's namespace.
type vcsTestActivity struct {
	action     models.ActivityEventAction
	targetType models.ActivityEventTargetType
	targetID   string
	payload    string
}

// vcsTestCase is a constructor test case, shared by the VCS, GPG key, federated registry and provider mirror
// constructor tests.
type vcsTestCase struct {
	input *audit.CreateAuditEventInput
	// activity is the expected activity event for a user caller, or nil for none.
	activity  *vcsTestActivity
	name      string
	action    audit.Action
	namespace string
	details   string
	targets   []audit.Target
}

// vcsTestRun writes the test's input as a user and as the system, and checks the event and that only the user
// writes the activity event.
func vcsTestRun(t *testing.T, test vcsTestCase) {
	t.Helper()

	callers := map[string]auth.Caller{
		"user": auth.NewUserCaller(&models.User{
			Metadata: models.ResourceMetadata{ID: vcsTestCallerID},
			Username: "jane",
		}, nil, nil, nil, nil),
		"system": &auth.SystemCaller{},
	}

	for callerName, caller := range callers {
		t.Run(callerName, func(t *testing.T) {
			dbClient := db.Client{}
			rec := audittest.Stub(t, &dbClient)

			require.NoError(t, audit.CreateAuditEvent(auth.WithCaller(context.Background(), caller), &dbClient, test.input))

			require.Equal(t, []audit.Action{test.action}, rec.Actions())
			event := rec.Event(test.action)
			assert.Equal(t, test.namespace, event.NamespacePathSnapshot)
			assert.Equal(t, test.targets, event.Targets)
			assert.JSONEq(t, test.details, string(event.Details))

			activityEvents := rec.ActivityEvents()
			if callerName == "system" || test.activity == nil {
				assert.Empty(t, activityEvents)
				return
			}

			require.Len(t, activityEvents, 1)
			assert.Equal(t, test.activity.action, activityEvents[0].Action)
			assert.Equal(t, test.activity.targetType, activityEvents[0].TargetType)
			assert.Equal(t, test.activity.targetID, activityEvents[0].TargetID)
			assert.Equal(t, test.namespace, *activityEvents[0].NamespacePath)
			assert.Equal(t, vcsTestCallerID, *activityEvents[0].UserID)
			if test.activity.payload == "" {
				assert.Empty(t, activityEvents[0].Payload)
			} else {
				assert.JSONEq(t, test.activity.payload, string(activityEvents[0].Payload))
			}
		})
	}
}

func TestVCSProviderConstructors(t *testing.T) {
	provider := &models.VCSProvider{
		Metadata: models.ResourceMetadata{
			ID:  vcsTestProviderID,
			TRN: trn.TypeVCSProvider.Build("acme/team/gitlab"),
		},
		Name:               "gitlab",
		GroupID:            vcsTestGroupID,
		Type:               models.GitLabProviderType,
		URL:                url.URL{Scheme: "https", User: url.UserPassword("bot", "secret"), Host: "gitlab.example.com"},
		OAuthClientID:      "client-id",
		OAuthClientSecret:  "client-secret",
		AutoCreateWebhooks: true,
	}

	updated := *provider
	updated.Description = "new description"
	updated.OAuthClientSecret = "new-secret"

	link := &models.WorkspaceVCSProviderLink{
		Metadata:            models.ResourceMetadata{ID: vcsTestLinkID},
		ProviderID:          vcsTestProviderID,
		RepositoryPath:      "acme/app",
		Branch:              "main",
		ModuleDirectory:     ptr.String("modules/vpc"),
		AutoSpeculativePlan: true,
	}

	updatedLink := *link
	updatedLink.Branch = "release"
	updatedLink.TagRegex = ptr.String("v.*")
	updatedLink.GlobPatterns = []string{"modules/**"}
	updatedLink.WebhookDisabled = true

	resetLink := *link
	resetLink.TokenHash = ptr.String("new-hash")

	providerTarget := audit.Target{Type: trn.TypeVCSProvider, ID: vcsTestProviderID, Name: "gitlab", GroupPath: "acme/team"}
	linkTarget := audit.Target{Type: trn.TypeWorkspaceVCSProviderLink, ID: vcsTestLinkID}

	tests := []vcsTestCase{
		{
			name:      "create a provider without the URL's credentials",
			input:     audit.VCSProviderCreate(provider),
			action:    audit.ActionVCSProviderCreate,
			namespace: "acme/team",
			targets:   []audit.Target{providerTarget},
			details:   `{"type":"gitlab","url":"https://gitlab.example.com","auto_create_webhooks":true}`,
			activity:  &vcsTestActivity{action: models.ActionCreate, targetType: models.TargetVCSProvider, targetID: vcsTestProviderID},
		},
		{
			name:      "update a provider",
			input:     audit.VCSProviderUpdate(provider, &updated),
			action:    audit.ActionVCSProviderUpdate,
			namespace: "acme/team",
			targets:   []audit.Target{providerTarget},
			details:   `{"changed_fields":["description","oauth_client_secret"]}`,
			activity:  &vcsTestActivity{action: models.ActionUpdate, targetType: models.TargetVCSProvider, targetID: vcsTestProviderID},
		},
		{
			name:      "update a provider without changes",
			input:     audit.VCSProviderUpdate(provider, provider),
			action:    audit.ActionVCSProviderUpdate,
			namespace: "acme/team",
			targets:   []audit.Target{providerTarget},
			details:   `{"changed_fields":[]}`,
			activity:  &vcsTestActivity{action: models.ActionUpdate, targetType: models.TargetVCSProvider, targetID: vcsTestProviderID},
		},
		{
			name:      "force delete a provider",
			input:     audit.VCSProviderDelete(provider, true),
			action:    audit.ActionVCSProviderDelete,
			namespace: "acme/team",
			targets:   []audit.Target{providerTarget},
			details:   `{"force":true}`,
			activity: &vcsTestActivity{
				action:     models.ActionDeleteChildResource,
				targetType: models.TargetGroup,
				targetID:   vcsTestGroupID,
				payload:    `{"name":"gitlab","id":"` + vcsTestProviderID + `","type":"VCS_PROVIDER"}`,
			},
		},
		{
			name:      "reset a provider's OAuth token",
			input:     audit.VCSProviderOAuthTokenReset(provider),
			action:    audit.ActionVCSProviderOAuthTokenReset,
			namespace: "acme/team",
			targets:   []audit.Target{providerTarget},
			details:   `{}`,
		},
		{
			name:      "complete a provider's OAuth flow",
			input:     audit.VCSProviderOAuthAuthorize(provider),
			action:    audit.ActionVCSProviderOAuthAuthorize,
			namespace: "acme/team",
			targets:   []audit.Target{providerTarget},
			details:   `{}`,
		},
		{
			name:      "link a workspace",
			input:     audit.WorkspaceVCSProviderLinkCreate(link, provider, "acme/team/app"),
			action:    audit.ActionWorkspaceVCSProviderLinkCreate,
			namespace: "acme/team/app",
			targets:   []audit.Target{linkTarget, providerTarget},
			details:   `{"auto_speculative_plan":true,"repository_path":"acme/app","branch":"main","module_directory":"modules/vpc"}`,
		},
		{
			name:      "link a workspace with every trigger filter",
			input:     audit.WorkspaceVCSProviderLinkCreate(&updatedLink, provider, "acme/team/app"),
			action:    audit.ActionWorkspaceVCSProviderLinkCreate,
			namespace: "acme/team/app",
			targets:   []audit.Target{linkTarget, providerTarget},
			details: `{"auto_speculative_plan":true,"webhook_disabled":true,"repository_path":"acme/app","branch":"release",` +
				`"tag_regex":"v.*","glob_patterns":["modules/**"],"module_directory":"modules/vpc"}`,
		},
		{
			name:      "update a workspace link",
			input:     audit.WorkspaceVCSProviderLinkUpdate(link, &updatedLink, "acme/team/app"),
			action:    audit.ActionWorkspaceVCSProviderLinkUpdate,
			namespace: "acme/team/app",
			targets:   []audit.Target{linkTarget},
			details: `{"changed_fields":["branch","tag_regex","glob_patterns","webhook_disabled"],` +
				`"repository_path":"acme/app","branch":"release"}`,
		},
		{
			name:      "reset a workspace link's webhook token",
			input:     audit.WorkspaceVCSProviderLinkUpdate(link, &resetLink, "acme/team/app"),
			action:    audit.ActionWorkspaceVCSProviderLinkUpdate,
			namespace: "acme/team/app",
			targets:   []audit.Target{linkTarget},
			details:   `{"changed_fields":["webhook_token"],"repository_path":"acme/app","branch":"main"}`,
		},
		{
			name:      "delete a workspace link",
			input:     audit.WorkspaceVCSProviderLinkDelete(link, "acme/team/app", false),
			action:    audit.ActionWorkspaceVCSProviderLinkDelete,
			namespace: "acme/team/app",
			targets:   []audit.Target{linkTarget},
			details:   `{}`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			vcsTestRun(t, test)
		})
	}

	// The constructor copies the URL, so the provider keeps its credentials.
	assert.NotNil(t, provider.URL.User)
}
