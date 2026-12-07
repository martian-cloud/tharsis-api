package audit

import (
	"encoding/hex"
	"strings"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

// The provider_version and provider_platform schemas' bounds.
const (
	providerVersionMaxProtocols      = 8
	providerVersionMaxProtocolLength = 16
	providerPlatformMaxFilename      = 256
)

// TerraformProviderCreate records a provider being created in the group at groupPath.
func TerraformProviderCreate(provider *models.TerraformProvider, groupPath string) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:        ActionTerraformProviderCreate,
		namespacePath: groupPath,
		targets:       []Target{terraformProviderTarget(provider, groupPath)},
		details:       &RegistryResourceDetails{Private: provider.Private},
		activity: &activityEvent{
			action:     models.ActionCreate,
			targetType: models.TargetTerraformProvider,
			targetID:   provider.Metadata.ID,
		},
	}
}

// TerraformProviderUpdate records an update to a provider, naming the fields that changed from previous.
func TerraformProviderUpdate(previous, updated *models.TerraformProvider) *CreateAuditEventInput {
	var changed []string
	if previous.Private != updated.Private {
		changed = append(changed, "private")
	}
	if previous.RepositoryURL != updated.RepositoryURL {
		changed = append(changed, "repository_url")
	}

	groupPath := updated.GetGroupPath()
	return &CreateAuditEventInput{
		action:        ActionTerraformProviderUpdate,
		namespacePath: groupPath,
		targets:       []Target{terraformProviderTarget(updated, groupPath)},
		details:       &RegistryResourceUpdateDetails{ChangedFields: nonNilFields(changed), Private: updated.Private},
		activity: &activityEvent{
			action:     models.ActionUpdate,
			targetType: models.TargetTerraformProvider,
			targetID:   updated.Metadata.ID,
		},
	}
}

// TerraformProviderDelete records a provider, and with it its versions and platforms, being deleted.
func TerraformProviderDelete(provider *models.TerraformProvider) *CreateAuditEventInput {
	groupPath := provider.GetGroupPath()
	return &CreateAuditEventInput{
		action:        ActionTerraformProviderDelete,
		namespacePath: groupPath,
		targets:       []Target{terraformProviderTarget(provider, groupPath)},
		details:       &DeleteDetails{},
		activity: deleteChildActivity(models.TargetGroup, provider.GroupID,
			models.TargetTerraformProvider, provider.Metadata.ID, provider.Name),
	}
}

// TerraformProviderVersionCreate records a version being created for provider.
func TerraformProviderVersionCreate(version *models.TerraformProviderVersion, provider *models.TerraformProvider) *CreateAuditEventInput {
	groupPath := provider.GetGroupPath()
	return &CreateAuditEventInput{
		action:        ActionTerraformProviderVersionCreate,
		namespacePath: groupPath,
		targets: []Target{
			terraformProviderVersionTarget(version, groupPath),
			terraformProviderTarget(provider, groupPath),
		},
		details: providerVersionDetails(version),
		activity: &activityEvent{
			action:     models.ActionCreate,
			targetType: models.TargetTerraformProviderVersion,
			targetID:   version.Metadata.ID,
		},
	}
}

// TerraformProviderVersionUpload records one of a version's files being uploaded. sha256 and size are those of
// the bytes received. gpgKey is the trusted key a SHA256SUMS signature was matched to, and nil for other files.
func TerraformProviderVersionUpload(
	version *models.TerraformProviderVersion,
	provider *models.TerraformProvider,
	file UploadFile,
	sha256 []byte,
	size int64,
	gpgKey *models.GPGKey,
) *CreateAuditEventInput {
	groupPath := provider.GetGroupPath()
	targets := []Target{terraformProviderVersionTarget(version, groupPath), terraformProviderTarget(provider, groupPath)}
	if gpgKey != nil {
		// The key can be in an ancestor of the provider's group.
		targets = append(targets, gpgKeyTarget(gpgKey, gpgKey.GetGroupPath()))
	}

	details := uploadDetails(sha256, size)
	details.File = file

	return &CreateAuditEventInput{
		action:        ActionTerraformProviderVersionUpload,
		namespacePath: groupPath,
		targets:       targets,
		details:       details,
	}
}

// TerraformProviderVersionDelete records a version of provider, and with it its platforms, being deleted.
func TerraformProviderVersionDelete(version *models.TerraformProviderVersion, provider *models.TerraformProvider) *CreateAuditEventInput {
	groupPath := provider.GetGroupPath()
	return &CreateAuditEventInput{
		action:        ActionTerraformProviderVersionDelete,
		namespacePath: groupPath,
		targets:       []Target{terraformProviderVersionTarget(version, groupPath), terraformProviderTarget(provider, groupPath)},
		details:       providerVersionDetails(version),
	}
}

// TerraformProviderPlatformCreate records a platform being added to a version of provider.
func TerraformProviderPlatformCreate(
	platform *models.TerraformProviderPlatform,
	version *models.TerraformProviderVersion,
	provider *models.TerraformProvider,
) *CreateAuditEventInput {
	groupPath := provider.GetGroupPath()
	return &CreateAuditEventInput{
		action:        ActionTerraformProviderPlatformCreate,
		namespacePath: groupPath,
		targets: []Target{
			terraformProviderPlatformTarget(platform, groupPath),
			terraformProviderVersionTarget(version, groupPath),
			terraformProviderTarget(provider, groupPath),
		},
		details: providerPlatformDetails(platform),
	}
}

// TerraformProviderPlatformUpload records a platform's binary being uploaded to a version of provider. sha256 and
// size are those of the bytes received, not the checksum given when the platform was created.
func TerraformProviderPlatformUpload(
	platform *models.TerraformProviderPlatform,
	version *models.TerraformProviderVersion,
	provider *models.TerraformProvider,
	sha256 []byte,
	size int64,
) *CreateAuditEventInput {
	groupPath := provider.GetGroupPath()
	return &CreateAuditEventInput{
		action:        ActionTerraformProviderPlatformUpload,
		namespacePath: groupPath,
		targets: []Target{
			terraformProviderPlatformTarget(platform, groupPath),
			terraformProviderVersionTarget(version, groupPath),
			terraformProviderTarget(provider, groupPath),
		},
		details: uploadDetails(sha256, size),
	}
}

// TerraformProviderPlatformDelete records a platform being deleted from a version of provider.
func TerraformProviderPlatformDelete(
	platform *models.TerraformProviderPlatform,
	version *models.TerraformProviderVersion,
	provider *models.TerraformProvider,
) *CreateAuditEventInput {
	groupPath := provider.GetGroupPath()
	return &CreateAuditEventInput{
		action:        ActionTerraformProviderPlatformDelete,
		namespacePath: groupPath,
		targets: []Target{
			terraformProviderPlatformTarget(platform, groupPath),
			terraformProviderVersionTarget(version, groupPath),
			terraformProviderTarget(provider, groupPath),
		},
		details: providerPlatformDetails(platform),
	}
}

func terraformProviderTarget(provider *models.TerraformProvider, groupPath string) Target {
	return Target{Type: trn.TypeTerraformProvider, ID: provider.Metadata.ID, Name: provider.Name, GroupPath: groupPath}
}

func terraformProviderVersionTarget(version *models.TerraformProviderVersion, groupPath string) Target {
	return Target{
		Type:      trn.TypeTerraformProviderVersion,
		ID:        version.Metadata.ID,
		Name:      version.SemanticVersion,
		GroupPath: groupPath,
	}
}

func terraformProviderPlatformTarget(platform *models.TerraformProviderPlatform, groupPath string) Target {
	return Target{Type: trn.TypeTerraformProviderPlatform, ID: platform.Metadata.ID, GroupPath: groupPath}
}

// providerVersionDetails records the version's protocols within the schema's bounds. Protocols aren't validated
// on create, so out-of-bounds values are dropped rather than failing the action.
func providerVersionDetails(version *models.TerraformProviderVersion) *VersionDetails {
	var protocols []string
	for _, protocol := range version.Protocols {
		if len(protocols) == providerVersionMaxProtocols {
			break
		}
		if len(protocol) <= providerVersionMaxProtocolLength {
			protocols = append(protocols, protocol)
		}
	}
	return &VersionDetails{Version: version.SemanticVersion, Protocols: protocols}
}

// providerPlatformDetails records the platform's declared checksum and file name, which aren't validated on
// create: a checksum that isn't SHA-256 hex is left out and the file name is truncated.
func providerPlatformDetails(platform *models.TerraformProviderPlatform) *ProviderPlatformDetails {
	details := &ProviderPlatformDetails{OS: platform.OperatingSystem, Arch: platform.Architecture, Filename: platform.Filename}
	if sum := strings.ToLower(platform.SHASum); attestationDigestRegex.MatchString(sum) {
		details.SHA256 = sum
	}
	if len(details.Filename) > providerPlatformMaxFilename {
		details.Filename = strings.ToValidUTF8(details.Filename[:providerPlatformMaxFilename], "")
	}
	return details
}

func uploadDetails(sha256 []byte, size int64) *UploadDetails {
	return &UploadDetails{SHA256: hex.EncodeToString(sha256), SizeBytes: &size}
}
