package audit_test

import (
	"testing"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

const (
	federatedRegistryTestRegistryID = "0193a1b2-0000-7000-8000-0000000004a1"
	federatedRegistryTestGroupID    = "0193a1b2-0000-7000-8000-0000000004a2"
	federatedRegistryTestJobID      = "0193a1b2-0000-7000-8000-0000000004a3"
	federatedRegistryTestOtherID    = "0193a1b2-0000-7000-8000-0000000004a0"
	federatedRegistryTestRunID      = "0193a1b2-0000-7000-8000-0000000004a4"
)

func TestFederatedRegistryConstructors(t *testing.T) {
	registry := &models.FederatedRegistry{
		Metadata: models.ResourceMetadata{ID: federatedRegistryTestRegistryID},
		Hostname: "registry.example.com",
		GroupID:  federatedRegistryTestGroupID,
		Audience: "tharsis",
	}

	updated := *registry
	updated.Hostname = "registry2.example.com"
	updated.Audience = "other"

	registryTarget := audit.Target{
		Type:      trn.TypeFederatedRegistry,
		ID:        federatedRegistryTestRegistryID,
		Name:      "registry.example.com",
		GroupPath: "acme/team",
	}

	tests := []vcsTestCase{
		{
			name:      "create a registry",
			input:     audit.FederatedRegistryCreate(registry, "acme/team"),
			action:    audit.ActionFederatedRegistryCreate,
			namespace: "acme/team",
			targets:   []audit.Target{registryTarget},
			details:   `{"hostname":"registry.example.com","audience":"tharsis"}`,
			activity: &vcsTestActivity{
				action: models.ActionCreate, targetType: models.TargetFederatedRegistry, targetID: federatedRegistryTestRegistryID,
			},
		},
		{
			name:      "update a registry",
			input:     audit.FederatedRegistryUpdate(registry, &updated, "acme/team"),
			action:    audit.ActionFederatedRegistryUpdate,
			namespace: "acme/team",
			targets: []audit.Target{{
				Type:      trn.TypeFederatedRegistry,
				ID:        federatedRegistryTestRegistryID,
				Name:      "registry2.example.com",
				GroupPath: "acme/team",
			}},
			details: `{"changed_fields":["hostname","audience"],"audience":"other","hostname":"registry2.example.com",` +
				`"previous":{"hostname":"registry.example.com"}}`,
			activity: &vcsTestActivity{
				action: models.ActionUpdate, targetType: models.TargetFederatedRegistry, targetID: federatedRegistryTestRegistryID,
			},
		},
		{
			name:      "delete a registry",
			input:     audit.FederatedRegistryDelete(registry, "acme/team"),
			action:    audit.ActionFederatedRegistryDelete,
			namespace: "acme/team",
			targets:   []audit.Target{registryTarget},
			details:   `{}`,
			activity: &vcsTestActivity{
				action:     models.ActionDeleteChildResource,
				targetType: models.TargetGroup,
				targetID:   federatedRegistryTestGroupID,
				payload:    `{"name":"registry.example.com","id":"` + federatedRegistryTestRegistryID + `","type":"FEDERATED_REGISTRY"}`,
			},
		},
		{
			name: "issue tokens to a job, with the registry IDs sorted",
			input: audit.FederatedRegistryTokensIssue(
				&models.Job{Metadata: models.ResourceMetadata{ID: federatedRegistryTestJobID}, RunID: federatedRegistryTestRunID, Type: models.JobApplyType},
				"acme/team/app",
				[]string{federatedRegistryTestRegistryID, federatedRegistryTestOtherID},
			),
			action:    audit.ActionFederatedRegistryTokensIssue,
			namespace: "acme/team/app",
			targets: []audit.Target{
				{Type: trn.TypeJob, ID: federatedRegistryTestJobID},
				{Type: trn.TypeRun, ID: federatedRegistryTestRunID},
			},
			details: `{"federated_registry_ids":["` + federatedRegistryTestOtherID + `","` + federatedRegistryTestRegistryID + `"],"job_type":"apply"}`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			vcsTestRun(t, test)
		})
	}
}
