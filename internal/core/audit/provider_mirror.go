package audit

import (
	"fmt"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/provider"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

// TerraformProviderVersionMirrorCreate records a provider version mirror being created in the group at groupPath.
func TerraformProviderVersionMirrorCreate(mirror *models.TerraformProviderVersionMirror, groupPath string) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:        ActionTerraformProviderVersionMirrorCreate,
		namespacePath: groupPath,
		targets:       []Target{providerVersionMirrorTarget(mirror, groupPath)},
		details:       providerMirrorDetails(mirror),
		activity: &activityEvent{
			action:     models.ActionCreate,
			targetType: models.TargetTerraformProviderVersionMirror,
			targetID:   mirror.Metadata.ID,
		},
	}
}

// TerraformProviderVersionMirrorDelete records a provider version mirror, and with it its platform mirrors,
// being deleted from the group at groupPath.
func TerraformProviderVersionMirrorDelete(mirror *models.TerraformProviderVersionMirror, groupPath string) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:        ActionTerraformProviderVersionMirrorDelete,
		namespacePath: groupPath,
		targets:       []Target{providerVersionMirrorTarget(mirror, groupPath)},
		details:       providerMirrorDetails(mirror),
		activity: deleteChildActivity(models.TargetGroup, mirror.GroupID,
			models.TargetTerraformProviderVersionMirror, mirror.Metadata.ID, providerVersionMirrorName(mirror)),
	}
}

// TerraformProviderPlatformMirrorCreate records a platform's package being uploaded to a provider version mirror
// in the group at groupPath. The package was checked against the version mirror's digests.
func TerraformProviderPlatformMirrorCreate(
	platformMirror *models.TerraformProviderPlatformMirror,
	versionMirror *models.TerraformProviderVersionMirror,
	groupPath string,
) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:        ActionTerraformProviderPlatformMirrorCreate,
		namespacePath: groupPath,
		targets: []Target{
			{Type: trn.TypeTerraformProviderPlatformMirror, ID: platformMirror.Metadata.ID, GroupPath: groupPath},
			providerVersionMirrorTarget(versionMirror, groupPath),
		},
		details: &ProviderPlatformDetails{OS: platformMirror.OS, Arch: platformMirror.Architecture},
	}
}

// TerraformProviderPlatformMirrorDelete records a provider platform mirror being deleted from versionMirror,
// which is in the group at groupPath.
func TerraformProviderPlatformMirrorDelete(
	platformMirror *models.TerraformProviderPlatformMirror,
	versionMirror *models.TerraformProviderVersionMirror,
	groupPath string,
) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:        ActionTerraformProviderPlatformMirrorDelete,
		namespacePath: groupPath,
		targets: []Target{
			{Type: trn.TypeTerraformProviderPlatformMirror, ID: platformMirror.Metadata.ID, GroupPath: groupPath},
			providerVersionMirrorTarget(versionMirror, groupPath),
		},
		details: &ProviderPlatformDetails{OS: platformMirror.OS, Arch: platformMirror.Architecture},
	}
}

func providerVersionMirrorTarget(mirror *models.TerraformProviderVersionMirror, groupPath string) Target {
	return Target{
		Type:      trn.TypeTerraformProviderVersionMirror,
		ID:        mirror.Metadata.ID,
		Name:      providerVersionMirrorName(mirror),
		GroupPath: groupPath,
	}
}

func providerMirrorDetails(mirror *models.TerraformProviderVersionMirror) *ProviderMirrorDetails {
	return &ProviderMirrorDetails{
		RegistryHostname:  mirror.RegistryHostname,
		RegistryNamespace: mirror.RegistryNamespace,
		Type:              mirror.Type,
		Version:           mirror.SemanticVersion,
	}
}

// providerVersionMirrorName is the mirrored provider's address and version, as the activity feed names it.
func providerVersionMirrorName(mirror *models.TerraformProviderVersionMirror) string {
	address := &provider.Provider{
		Hostname:  mirror.RegistryHostname,
		Namespace: mirror.RegistryNamespace,
		Type:      mirror.Type,
	}
	return fmt.Sprintf("%s/%s", address, mirror.SemanticVersion)
}
