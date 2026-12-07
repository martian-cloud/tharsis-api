package audit

import (
	"slices"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

// FederatedRegistryCreate records a federated registry being created in the group at groupPath.
func FederatedRegistryCreate(registry *models.FederatedRegistry, groupPath string) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:        ActionFederatedRegistryCreate,
		namespacePath: groupPath,
		targets:       []Target{federatedRegistryTarget(registry, groupPath)},
		details:       &FederatedRegistryDetails{Hostname: registry.Hostname, Audience: registry.Audience},
		activity: &activityEvent{
			action:     models.ActionCreate,
			targetType: models.TargetFederatedRegistry,
			targetID:   registry.Metadata.ID,
		},
	}
}

// FederatedRegistryUpdate records an update to a federated registry in the group at groupPath, naming the
// fields that changed from previous.
func FederatedRegistryUpdate(previous, updated *models.FederatedRegistry, groupPath string) *CreateAuditEventInput {
	var changed []string
	if previous.Hostname != updated.Hostname {
		changed = append(changed, "hostname")
	}
	if previous.Audience != updated.Audience {
		changed = append(changed, "audience")
	}

	details := &FederatedRegistryUpdateDetails{ChangedFields: nonNilFields(changed), Audience: updated.Audience}
	if previous.Hostname != updated.Hostname {
		details.Hostname = updated.Hostname
		details.Previous = &FederatedRegistryUpdatePrevious{Hostname: previous.Hostname}
	}

	return &CreateAuditEventInput{
		action:        ActionFederatedRegistryUpdate,
		namespacePath: groupPath,
		targets:       []Target{federatedRegistryTarget(updated, groupPath)},
		details:       details,
		activity: &activityEvent{
			action:     models.ActionUpdate,
			targetType: models.TargetFederatedRegistry,
			targetID:   updated.Metadata.ID,
		},
	}
}

// FederatedRegistryDelete records a federated registry being deleted from the group at groupPath.
func FederatedRegistryDelete(registry *models.FederatedRegistry, groupPath string) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:        ActionFederatedRegistryDelete,
		namespacePath: groupPath,
		targets:       []Target{federatedRegistryTarget(registry, groupPath)},
		details:       &DeleteDetails{},
		activity: deleteChildActivity(models.TargetGroup, registry.GroupID,
			models.TargetFederatedRegistry, registry.Metadata.ID, registry.Hostname),
	}
}

// FederatedRegistryTokensIssue records a job being issued tokens for the federated registries with
// registryIDs. workspacePath is the job's workspace. The registries are recorded as IDs rather than targets,
// since there can be more of them than an event has room for targets.
func FederatedRegistryTokensIssue(job *models.Job, workspacePath string, registryIDs []string) *CreateAuditEventInput {
	// Sorted so the event doesn't depend on the order the registries were resolved in.
	ids := slices.Sorted(slices.Values(registryIDs))
	if ids == nil {
		ids = []string{}
	}

	return &CreateAuditEventInput{
		action:        ActionFederatedRegistryTokensIssue,
		namespacePath: workspacePath,
		targets:       []Target{{Type: trn.TypeJob, ID: job.Metadata.ID}, {Type: trn.TypeRun, ID: job.RunID}},
		details:       &FederatedRegistryTokensIssueDetails{FederatedRegistryIDs: ids, JobType: string(job.Type)},
	}
}

func federatedRegistryTarget(registry *models.FederatedRegistry, groupPath string) Target {
	return Target{Type: trn.TypeFederatedRegistry, ID: registry.Metadata.ID, Name: registry.Hostname, GroupPath: groupPath}
}
