package audit_test

import (
	"testing"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

const (
	providerMirrorTestVersionMirrorID  = "0193a1b2-0000-7000-8000-0000000005a1"
	providerMirrorTestPlatformMirrorID = "0193a1b2-0000-7000-8000-0000000005a2"
	providerMirrorTestGroupID          = "0193a1b2-0000-7000-8000-0000000005a3"
)

func TestProviderMirrorConstructors(t *testing.T) {
	mirror := func(hostname string) *models.TerraformProviderVersionMirror {
		return &models.TerraformProviderVersionMirror{
			Metadata:          models.ResourceMetadata{ID: providerMirrorTestVersionMirrorID},
			RegistryHostname:  hostname,
			RegistryNamespace: "hashicorp",
			Type:              "aws",
			SemanticVersion:   "5.2.0",
			GroupID:           providerMirrorTestGroupID,
		}
	}

	mirrorTarget := func(name string) audit.Target {
		return audit.Target{
			Type:      trn.TypeTerraformProviderVersionMirror,
			ID:        providerMirrorTestVersionMirrorID,
			Name:      name,
			GroupPath: "acme",
		}
	}

	tests := []vcsTestCase{
		{
			name:      "create a version mirror of a public registry provider",
			input:     audit.TerraformProviderVersionMirrorCreate(mirror("registry.terraform.io"), "acme"),
			action:    audit.ActionTerraformProviderVersionMirrorCreate,
			namespace: "acme",
			// The activity feed omits the public registry's hostname, and so does the target's name.
			targets: []audit.Target{mirrorTarget("hashicorp/aws/5.2.0")},
			details: `{"registry_hostname":"registry.terraform.io","registry_namespace":"hashicorp","type":"aws","version":"5.2.0"}`,
			activity: &vcsTestActivity{
				action:     models.ActionCreate,
				targetType: models.TargetTerraformProviderVersionMirror,
				targetID:   providerMirrorTestVersionMirrorID,
			},
		},
		{
			name:      "delete a version mirror",
			input:     audit.TerraformProviderVersionMirrorDelete(mirror("registry.example.com"), "acme"),
			action:    audit.ActionTerraformProviderVersionMirrorDelete,
			namespace: "acme",
			targets:   []audit.Target{mirrorTarget("registry.example.com/hashicorp/aws/5.2.0")},
			details:   `{"registry_hostname":"registry.example.com","registry_namespace":"hashicorp","type":"aws","version":"5.2.0"}`,
			activity: &vcsTestActivity{
				action:     models.ActionDeleteChildResource,
				targetType: models.TargetGroup,
				targetID:   providerMirrorTestGroupID,
				payload: `{"name":"registry.example.com/hashicorp/aws/5.2.0","id":"` + providerMirrorTestVersionMirrorID +
					`","type":"TERRAFORM_PROVIDER_VERSION_MIRROR"}`,
			},
		},
		{
			name: "upload a platform mirror's package",
			input: audit.TerraformProviderPlatformMirrorCreate(&models.TerraformProviderPlatformMirror{
				Metadata:        models.ResourceMetadata{ID: providerMirrorTestPlatformMirrorID},
				VersionMirrorID: providerMirrorTestVersionMirrorID,
				OS:              "linux",
				Architecture:    "amd64",
			}, mirror("registry.terraform.io"), "acme"),
			action:    audit.ActionTerraformProviderPlatformMirrorCreate,
			namespace: "acme",
			targets: []audit.Target{
				{Type: trn.TypeTerraformProviderPlatformMirror, ID: providerMirrorTestPlatformMirrorID, GroupPath: "acme"},
				mirrorTarget("hashicorp/aws/5.2.0"),
			},
			details: `{"os":"linux","arch":"amd64"}`,
		},
		{
			name: "delete a platform mirror",
			input: audit.TerraformProviderPlatformMirrorDelete(&models.TerraformProviderPlatformMirror{
				Metadata:        models.ResourceMetadata{ID: providerMirrorTestPlatformMirrorID},
				VersionMirrorID: providerMirrorTestVersionMirrorID,
				OS:              "linux",
				Architecture:    "amd64",
			}, mirror("registry.terraform.io"), "acme"),
			action:    audit.ActionTerraformProviderPlatformMirrorDelete,
			namespace: "acme",
			targets: []audit.Target{
				{Type: trn.TypeTerraformProviderPlatformMirror, ID: providerMirrorTestPlatformMirrorID, GroupPath: "acme"},
				mirrorTarget("hashicorp/aws/5.2.0"),
			},
			details: `{"os":"linux","arch":"amd64"}`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			vcsTestRun(t, test)
		})
	}
}
