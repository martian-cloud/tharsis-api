package models

import (
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/gid"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models/types"
)

var _ Model = (*LockedTerraformProvider)(nil)

// LockedTerraformProvider is a provider locked in a workspace's dependency lock file. Rows are derived from the lock
// file, which stays the source of truth.
type LockedTerraformProvider struct {
	Constraints       *string
	WorkspaceID       string
	WorkspacePath     string
	ProviderHostname  string
	ProviderNamespace string
	ProviderType      string
	Version           string
	VersionPrerelease string
	Metadata          ResourceMetadata
	VersionMajor      int
	VersionMinor      int
	VersionPatch      int
}

// GetID returns the Metadata ID.
func (w *LockedTerraformProvider) GetID() string {
	return w.Metadata.ID
}

// GetGlobalID returns the Metadata ID as a GID.
func (w *LockedTerraformProvider) GetGlobalID() string {
	return gid.ToGlobalID(w.GetModelType(), w.Metadata.ID)
}

// GetModelType returns the model type.
func (w *LockedTerraformProvider) GetModelType() types.ModelType {
	return types.LockedTerraformProviderModelType
}

// ResolveMetadata resolves the metadata fields for cursor-based pagination
func (w *LockedTerraformProvider) ResolveMetadata(key string) (*string, error) {
	val, err := w.Metadata.resolveFieldValue(key)
	if err != nil {
		switch key {
		case "workspace_path":
			return &w.WorkspacePath, nil
		case "provider_type":
			return &w.ProviderType, nil
		default:
			return nil, err
		}
	}

	return val, nil
}

// Validate performs validation on the model.
func (w *LockedTerraformProvider) Validate() error {
	return nil
}

// ProviderAddress returns the provider's fully qualified source address.
func (w *LockedTerraformProvider) ProviderAddress() string {
	return w.ProviderHostname + "/" + w.ProviderNamespace + "/" + w.ProviderType
}
