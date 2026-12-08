package audit_test

import (
	"context"
	"crypto/sha256"
	"strings"
	"testing"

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
	terraformProviderTestUserID     = "0193a1b2-0000-7000-8000-0000000001a1"
	terraformProviderTestGroupID    = "0193a1b2-0000-7000-8000-0000000001a2"
	terraformProviderTestProviderID = "0193a1b2-0000-7000-8000-0000000001a3"
	terraformProviderTestVersionID  = "0193a1b2-0000-7000-8000-0000000001a4"
	terraformProviderTestPlatformID = "0193a1b2-0000-7000-8000-0000000001a5"
)

// terraformProviderTestActivity is the activity event a test expects, with its payload as JSON ("" for none).
type terraformProviderTestActivity struct {
	action     models.ActivityEventAction
	targetType models.ActivityEventTargetType
	targetID   string
	payload    string
}

type terraformProviderTestCase struct {
	input   *audit.CreateAuditEventInput
	expect  *terraformProviderTestActivity
	name    string
	action  audit.Action
	details string
	targets []audit.Target
}

// terraformProviderTestRun writes the test's input as a user and as the system, and checks the event and that
// only the user writes the activity event. Every event is in the acme/team group.
func terraformProviderTestRun(t *testing.T, test terraformProviderTestCase) {
	t.Helper()

	callers := map[string]auth.Caller{
		"user": auth.NewUserCaller(&models.User{Metadata: models.ResourceMetadata{ID: terraformProviderTestUserID}, Username: "jane"},
			nil, nil, nil, nil),
		"system": &auth.SystemCaller{},
	}

	for callerName, caller := range callers {
		t.Run(callerName, func(t *testing.T) {
			dbClient := db.Client{}
			recorder := audittest.Stub(t, &dbClient)

			require.NoError(t, audit.CreateAuditEvent(auth.WithCaller(context.Background(), caller), &dbClient, test.input))

			require.Equal(t, []audit.Action{test.action}, recorder.Actions())
			event := recorder.Event(test.action)
			assert.Equal(t, "acme/team", event.NamespacePathSnapshot)
			assert.Equal(t, audittest.GroupID("acme"), event.RootGroupID)
			assert.Equal(t, test.targets, event.Targets)
			assert.JSONEq(t, test.details, string(event.Details))

			activityEvents := recorder.ActivityEvents()
			if test.expect == nil || callerName == "system" {
				assert.Empty(t, activityEvents)
				return
			}

			require.Len(t, activityEvents, 1)
			activity := activityEvents[0]
			assert.Equal(t, test.expect.action, activity.Action)
			assert.Equal(t, test.expect.targetType, activity.TargetType)
			assert.Equal(t, test.expect.targetID, activity.TargetID)
			require.NotNil(t, activity.NamespacePath)
			assert.Equal(t, "acme/team", *activity.NamespacePath)
			assert.Equal(t, terraformProviderTestUserID, *activity.UserID)
			if test.expect.payload == "" {
				assert.Nil(t, activity.Payload)
			} else {
				assert.JSONEq(t, test.expect.payload, string(activity.Payload))
			}
		})
	}
}

func TestTerraformProviderConstructors(t *testing.T) {
	provider := &models.TerraformProvider{
		Metadata:      models.ResourceMetadata{ID: terraformProviderTestProviderID, TRN: trn.TypeTerraformProvider.Build("acme/team/aws")},
		Name:          "aws",
		GroupID:       terraformProviderTestGroupID,
		RepositoryURL: "https://example.com/aws",
		Private:       true,
	}
	updated := *provider
	updated.Private = false
	updated.RepositoryURL = "https://example.com/aws2"

	version := &models.TerraformProviderVersion{
		Metadata:        models.ResourceMetadata{ID: terraformProviderTestVersionID},
		ProviderID:      terraformProviderTestProviderID,
		SemanticVersion: "1.2.3",
		Protocols:       []string{"5.0", "6.0"},
	}
	// Protocols past the schema's bounds are dropped instead of failing the action.
	oversizedVersion := *version
	oversizedVersion.Protocols = []string{"1", strings.Repeat("9", 17), "2", "3", "4", "5", "6", "7", "8", "9"}

	platform := &models.TerraformProviderPlatform{
		Metadata:          models.ResourceMetadata{ID: terraformProviderTestPlatformID},
		ProviderVersionID: terraformProviderTestVersionID,
		OperatingSystem:   "linux",
		Architecture:      "amd64",
		SHASum:            "9A3A45D01531A20E89AC6AE10B0B0BEB0492ACD7216A368AA062D1A5FECAF9CD",
		Filename:          "terraform-provider-aws_1.2.3_linux_amd64.zip",
	}
	// A declared checksum that isn't SHA-256 hex is left out and an overlong file name is truncated.
	malformedPlatform := *platform
	malformedPlatform.SHASum = "not-a-checksum"
	malformedPlatform.Filename = strings.Repeat("f", 300)
	binarySHA256 := sha256.Sum256([]byte("binary"))

	providerTarget := audit.Target{Type: trn.TypeTerraformProvider, ID: terraformProviderTestProviderID, Name: "aws", GroupPath: "acme/team"}
	versionTarget := audit.Target{
		Type:      trn.TypeTerraformProviderVersion,
		ID:        terraformProviderTestVersionID,
		Name:      "1.2.3",
		GroupPath: "acme/team",
	}
	platformTarget := audit.Target{Type: trn.TypeTerraformProviderPlatform, ID: terraformProviderTestPlatformID, GroupPath: "acme/team"}

	tests := []terraformProviderTestCase{
		{
			name:    "terraform_provider.create",
			input:   audit.TerraformProviderCreate(provider, "acme/team"),
			action:  audit.ActionTerraformProviderCreate,
			targets: []audit.Target{providerTarget},
			details: `{"private":true}`,
			expect: &terraformProviderTestActivity{
				action: models.ActionCreate, targetType: models.TargetTerraformProvider, targetID: terraformProviderTestProviderID,
			},
		},
		{
			name:    "terraform_provider.update",
			input:   audit.TerraformProviderUpdate(provider, &updated),
			action:  audit.ActionTerraformProviderUpdate,
			targets: []audit.Target{providerTarget},
			details: `{"changed_fields":["private","repository_url"],"private":false}`,
			expect: &terraformProviderTestActivity{
				action: models.ActionUpdate, targetType: models.TargetTerraformProvider, targetID: terraformProviderTestProviderID,
			},
		},
		{
			name:    "terraform_provider.update with no changes",
			input:   audit.TerraformProviderUpdate(provider, provider),
			action:  audit.ActionTerraformProviderUpdate,
			targets: []audit.Target{providerTarget},
			details: `{"changed_fields":[],"private":true}`,
			expect: &terraformProviderTestActivity{
				action: models.ActionUpdate, targetType: models.TargetTerraformProvider, targetID: terraformProviderTestProviderID,
			},
		},
		{
			name:    "terraform_provider.delete",
			input:   audit.TerraformProviderDelete(provider),
			action:  audit.ActionTerraformProviderDelete,
			targets: []audit.Target{providerTarget},
			details: `{}`,
			expect: &terraformProviderTestActivity{
				action: models.ActionDeleteChildResource, targetType: models.TargetGroup, targetID: terraformProviderTestGroupID,
				payload: `{"name":"aws","id":"` + terraformProviderTestProviderID + `","type":"TERRAFORM_PROVIDER"}`,
			},
		},
		{
			name:    "terraform_provider_version.create",
			input:   audit.TerraformProviderVersionCreate(version, provider),
			action:  audit.ActionTerraformProviderVersionCreate,
			targets: []audit.Target{versionTarget, providerTarget},
			details: `{"version":"1.2.3","protocols":["5.0","6.0"]}`,
			expect: &terraformProviderTestActivity{
				action: models.ActionCreate, targetType: models.TargetTerraformProviderVersion, targetID: terraformProviderTestVersionID,
			},
		},
		{
			name:    "terraform_provider_version.create with out-of-bounds protocols",
			input:   audit.TerraformProviderVersionCreate(&oversizedVersion, provider),
			action:  audit.ActionTerraformProviderVersionCreate,
			targets: []audit.Target{versionTarget, providerTarget},
			details: `{"version":"1.2.3","protocols":["1","2","3","4","5","6","7","8"]}`,
			expect: &terraformProviderTestActivity{
				action: models.ActionCreate, targetType: models.TargetTerraformProviderVersion, targetID: terraformProviderTestVersionID,
			},
		},
		{
			name:    "terraform_provider_version.upload of a README",
			input:   audit.TerraformProviderVersionUpload(version, provider, audit.UploadFileReadme, binarySHA256[:], 6, nil),
			action:  audit.ActionTerraformProviderVersionUpload,
			targets: []audit.Target{versionTarget, providerTarget},
			details: `{"sha256":"9a3a45d01531a20e89ac6ae10b0b0beb0492acd7216a368aa062d1a5fecaf9cd","size_bytes":6,"file":"readme"}`,
		},
		{
			// The signature names the trusted key it matched, which can be in an ancestor group.
			name: "terraform_provider_version.upload of a SHA256SUMS signature",
			input: audit.TerraformProviderVersionUpload(version, provider, audit.UploadFileSHASumsSignature, binarySHA256[:], 6,
				&models.GPGKey{
					Metadata: models.ResourceMetadata{ID: gpgKeyTestKeyID, TRN: trn.TypeGPGKey.Build("acme", gpgKeyTestKeyID)},
					GPGKeyID: 0x41F57AB6741F92F1,
				}),
			action: audit.ActionTerraformProviderVersionUpload,
			targets: []audit.Target{
				versionTarget,
				providerTarget,
				{Type: trn.TypeGPGKey, ID: gpgKeyTestKeyID, Name: "41F57AB6741F92F1", GroupPath: "acme"},
			},
			details: `{"sha256":"9a3a45d01531a20e89ac6ae10b0b0beb0492acd7216a368aa062d1a5fecaf9cd","size_bytes":6,"file":"shasums_signature"}`,
		},
		{
			name:    "terraform_provider_version.delete",
			input:   audit.TerraformProviderVersionDelete(version, provider),
			action:  audit.ActionTerraformProviderVersionDelete,
			targets: []audit.Target{versionTarget, providerTarget},
			details: `{"version":"1.2.3","protocols":["5.0","6.0"]}`,
		},
		{
			name:    "terraform_provider_platform.create",
			input:   audit.TerraformProviderPlatformCreate(platform, version, provider),
			action:  audit.ActionTerraformProviderPlatformCreate,
			targets: []audit.Target{platformTarget, versionTarget, providerTarget},
			details: `{"os":"linux","arch":"amd64","sha256":"9a3a45d01531a20e89ac6ae10b0b0beb0492acd7216a368aa062d1a5fecaf9cd","filename":"terraform-provider-aws_1.2.3_linux_amd64.zip"}`,
		},
		{
			name:    "terraform_provider_platform.create with a malformed checksum and file name",
			input:   audit.TerraformProviderPlatformCreate(&malformedPlatform, version, provider),
			action:  audit.ActionTerraformProviderPlatformCreate,
			targets: []audit.Target{platformTarget, versionTarget, providerTarget},
			details: `{"os":"linux","arch":"amd64","filename":"` + strings.Repeat("f", 256) + `"}`,
		},
		{
			name:    "terraform_provider_platform.upload",
			input:   audit.TerraformProviderPlatformUpload(platform, version, provider, binarySHA256[:], 6),
			action:  audit.ActionTerraformProviderPlatformUpload,
			targets: []audit.Target{platformTarget, versionTarget, providerTarget},
			details: `{"sha256":"9a3a45d01531a20e89ac6ae10b0b0beb0492acd7216a368aa062d1a5fecaf9cd","size_bytes":6}`,
		},
		{
			name:    "terraform_provider_platform.delete",
			input:   audit.TerraformProviderPlatformDelete(platform, version, provider),
			action:  audit.ActionTerraformProviderPlatformDelete,
			targets: []audit.Target{platformTarget, versionTarget, providerTarget},
			details: `{"os":"linux","arch":"amd64","sha256":"9a3a45d01531a20e89ac6ae10b0b0beb0492acd7216a368aa062d1a5fecaf9cd","filename":"terraform-provider-aws_1.2.3_linux_amd64.zip"}`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			terraformProviderTestRun(t, test)
		})
	}
}
