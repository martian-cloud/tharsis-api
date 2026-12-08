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
	terraformModuleTestUserID        = "0193a1b2-0000-7000-8000-0000000002a1"
	terraformModuleTestGroupID       = "0193a1b2-0000-7000-8000-0000000002a2"
	terraformModuleTestModuleID      = "0193a1b2-0000-7000-8000-0000000002a3"
	terraformModuleTestVersionID     = "0193a1b2-0000-7000-8000-0000000002a4"
	terraformModuleTestAttestationID = "0193a1b2-0000-7000-8000-0000000002a5"
	terraformModuleTestDigest        = "7ae471ed18395339572f5265b835860e28a2f85016455214cb214bafe4422c7d"
)

// terraformModuleTestActivity is the activity event a test expects, with its payload as JSON ("" for none).
type terraformModuleTestActivity struct {
	action     models.ActivityEventAction
	targetType models.ActivityEventTargetType
	targetID   string
	payload    string
}

type terraformModuleTestCase struct {
	input   *audit.CreateAuditEventInput
	expect  *terraformModuleTestActivity
	name    string
	action  audit.Action
	details string
	targets []audit.Target
}

// terraformModuleTestRun writes the test's input as a user and as the system, and checks the event and that only
// the user writes the activity event. Every event is in the acme/team group.
func terraformModuleTestRun(t *testing.T, test terraformModuleTestCase) {
	t.Helper()

	callers := map[string]auth.Caller{
		"user": auth.NewUserCaller(&models.User{Metadata: models.ResourceMetadata{ID: terraformModuleTestUserID}, Username: "jane"},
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
			assert.Equal(t, terraformModuleTestUserID, *activity.UserID)
			if test.expect.payload == "" {
				assert.Nil(t, activity.Payload)
			} else {
				assert.JSONEq(t, test.expect.payload, string(activity.Payload))
			}
		})
	}
}

func TestTerraformModuleConstructors(t *testing.T) {
	module := &models.TerraformModule{
		Metadata:      models.ResourceMetadata{ID: terraformModuleTestModuleID, TRN: trn.TypeTerraformModule.Build("acme/team/vpc/aws")},
		Name:          "vpc",
		System:        "aws",
		GroupID:       terraformModuleTestGroupID,
		RepositoryURL: "https://example.com/vpc",
		Private:       true,
		Labels:        map[string]string{"env": "dev", "team": "core"},
	}
	updated := *module
	updated.RepositoryURL = "https://example.com/vpc2"
	updated.Labels = map[string]string{"env": "prod", "owner": "jane"}
	labelChanges := &models.LabelChangePayload{
		Added:   map[string]string{"owner": "jane"},
		Updated: map[string]string{"env": "prod"},
		Removed: []string{"team"},
	}
	unlabeled := *module
	unlabeled.Labels = nil

	packageSHA256 := sha256.Sum256([]byte("binary"))
	version := &models.TerraformModuleVersion{
		Metadata:        models.ResourceMetadata{ID: terraformModuleTestVersionID},
		ModuleID:        terraformModuleTestModuleID,
		SemanticVersion: "0.4.0",
		SHASum:          packageSHA256[:],
	}

	attestation := &models.TerraformModuleAttestation{
		Metadata:      models.ResourceMetadata{ID: terraformModuleTestAttestationID},
		ModuleID:      terraformModuleTestModuleID,
		Description:   "old",
		PredicateType: "https://slsa.dev/provenance/v1",
		Digests:       []string{terraformModuleTestDigest},
	}
	updatedAttestation := *attestation
	updatedAttestation.Description = "new"
	// The predicate type and digests come from the statement unvalidated, so they're bounded to fit the schema.
	unboundedAttestation := *attestation
	unboundedAttestation.PredicateType = strings.Repeat("p", 600)
	unboundedAttestation.Digests = []string{strings.ToUpper(terraformModuleTestDigest), "sha256:" + terraformModuleTestDigest, "abc"}
	for range 70 {
		unboundedAttestation.Digests = append(unboundedAttestation.Digests, terraformModuleTestDigest)
	}
	boundedDigests := `"` + strings.Repeat(terraformModuleTestDigest+`","`, 63) + terraformModuleTestDigest + `"`

	moduleTarget := audit.Target{Type: trn.TypeTerraformModule, ID: terraformModuleTestModuleID, Name: "vpc/aws", GroupPath: "acme/team"}
	versionTarget := audit.Target{
		Type:      trn.TypeTerraformModuleVersion,
		ID:        terraformModuleTestVersionID,
		Name:      "0.4.0",
		GroupPath: "acme/team",
	}
	attestationTarget := audit.Target{
		Type:      trn.TypeTerraformModuleAttestation,
		ID:        terraformModuleTestAttestationID,
		GroupPath: "acme/team",
	}

	tests := []terraformModuleTestCase{
		{
			name:    "terraform_module.create",
			input:   audit.TerraformModuleCreate(module, "acme/team"),
			action:  audit.ActionTerraformModuleCreate,
			targets: []audit.Target{moduleTarget},
			details: `{"private":true,"labels":{"env":"dev","team":"core"}}`,
			expect: &terraformModuleTestActivity{
				action: models.ActionCreate, targetType: models.TargetTerraformModule, targetID: terraformModuleTestModuleID,
				payload: `{"labels":{"env":"dev","team":"core"}}`,
			},
		},
		{
			name:    "terraform_module.update with label changes",
			input:   audit.TerraformModuleUpdate(module, &updated, labelChanges),
			action:  audit.ActionTerraformModuleUpdate,
			targets: []audit.Target{moduleTarget},
			details: `{"changed_fields":["repository_url","labels"],` +
				`"label_changes":{"added":{"owner":"jane"},"updated":{"env":"prod"},"removed":["team"]},"private":true}`,
			expect: &terraformModuleTestActivity{
				action: models.ActionUpdate, targetType: models.TargetTerraformModule, targetID: terraformModuleTestModuleID,
				payload: `{"labelChanges":{"added":{"owner":"jane"},"updated":{"env":"prod"},"removed":["team"]}}`,
			},
		},
		{
			name:    "terraform_module.update without label changes",
			input:   audit.TerraformModuleUpdate(&unlabeled, &unlabeled, nil),
			action:  audit.ActionTerraformModuleUpdate,
			targets: []audit.Target{moduleTarget},
			details: `{"changed_fields":[],"private":true}`,
			expect: &terraformModuleTestActivity{
				action: models.ActionUpdate, targetType: models.TargetTerraformModule, targetID: terraformModuleTestModuleID,
			},
		},
		{
			name:    "terraform_module.delete",
			input:   audit.TerraformModuleDelete(module),
			action:  audit.ActionTerraformModuleDelete,
			targets: []audit.Target{moduleTarget},
			details: `{}`,
			expect: &terraformModuleTestActivity{
				action: models.ActionDeleteChildResource, targetType: models.TargetGroup, targetID: terraformModuleTestGroupID,
				payload: `{"name":"vpc","id":"` + terraformModuleTestModuleID + `","type":"TERRAFORM_MODULE"}`,
			},
		},
		{
			name:    "terraform_module_version.create",
			input:   audit.TerraformModuleVersionCreate(version, module),
			action:  audit.ActionTerraformModuleVersionCreate,
			targets: []audit.Target{versionTarget, moduleTarget},
			details: `{"version":"0.4.0","sha256":"9a3a45d01531a20e89ac6ae10b0b0beb0492acd7216a368aa062d1a5fecaf9cd"}`,
			expect: &terraformModuleTestActivity{
				action: models.ActionCreate, targetType: models.TargetTerraformModuleVersion, targetID: terraformModuleTestVersionID,
			},
		},
		{
			name:    "terraform_module_version.upload",
			input:   audit.TerraformModuleVersionUpload(version, module, packageSHA256[:], 6),
			action:  audit.ActionTerraformModuleVersionUpload,
			targets: []audit.Target{versionTarget, moduleTarget},
			details: `{"sha256":"9a3a45d01531a20e89ac6ae10b0b0beb0492acd7216a368aa062d1a5fecaf9cd","size_bytes":6}`,
		},
		{
			name:    "terraform_module_version.delete",
			input:   audit.TerraformModuleVersionDelete(version, module),
			action:  audit.ActionTerraformModuleVersionDelete,
			targets: []audit.Target{versionTarget, moduleTarget},
			details: `{"version":"0.4.0","sha256":"9a3a45d01531a20e89ac6ae10b0b0beb0492acd7216a368aa062d1a5fecaf9cd"}`,
		},
		{
			name:    "terraform_module_attestation.create",
			input:   audit.TerraformModuleAttestationCreate(attestation, module),
			action:  audit.ActionTerraformModuleAttestationCreate,
			targets: []audit.Target{attestationTarget, moduleTarget},
			details: `{"predicate_type":"https://slsa.dev/provenance/v1","digests":["` + terraformModuleTestDigest + `"]}`,
		},
		{
			name:    "terraform_module_attestation.create with an unbounded statement",
			input:   audit.TerraformModuleAttestationCreate(&unboundedAttestation, module),
			action:  audit.ActionTerraformModuleAttestationCreate,
			targets: []audit.Target{attestationTarget, moduleTarget},
			details: `{"predicate_type":"` + strings.Repeat("p", 512) + `","digests":[` + boundedDigests + `]}`,
		},
		{
			name:    "terraform_module_attestation.update",
			input:   audit.TerraformModuleAttestationUpdate(attestation, &updatedAttestation, module),
			action:  audit.ActionTerraformModuleAttestationUpdate,
			targets: []audit.Target{attestationTarget, moduleTarget},
			details: `{"changed_fields":["description"]}`,
		},
		{
			name:    "terraform_module_attestation.delete",
			input:   audit.TerraformModuleAttestationDelete(attestation, module),
			action:  audit.ActionTerraformModuleAttestationDelete,
			targets: []audit.Target{attestationTarget, moduleTarget},
			details: `{"predicate_type":"https://slsa.dev/provenance/v1","digests":["` + terraformModuleTestDigest + `"]}`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			terraformModuleTestRun(t, test)
		})
	}
}
