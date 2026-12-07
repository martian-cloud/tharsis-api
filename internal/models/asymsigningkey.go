package models

import (
	"time"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/gid"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models/types"
)

var _ Model = (*AsymSigningKey)(nil)

// AsymSigningKeyStatus represents the various states for a asymmetric signing key resource
type AsymSigningKeyStatus string

// AsymSigningKey status types. A key moves creating → active → decommissioning → decommissioned. Only the active
// key of a usage signs; decommissioned is terminal: the private key has been deleted, but the row and its public
// key are kept forever so that everything the key signed stays verifiable.
const (
	AsymSigningKeyStatusCreating        AsymSigningKeyStatus = "creating"
	AsymSigningKeyStatusActive          AsymSigningKeyStatus = "active"
	AsymSigningKeyStatusDecommissioning AsymSigningKeyStatus = "decommissioning"
	AsymSigningKeyStatusDecommissioned  AsymSigningKeyStatus = "decommissioned"
	// AsymSigningKeyStatusFailed is never stored: it's the audit-recorded end of a key whose plugin creation
	// failed, whose row is deleted.
	AsymSigningKeyStatusFailed AsymSigningKeyStatus = "failed"
)

// AsymSigningKeyUsage is what a signing key signs. Each usage has its own active key and rotation.
type AsymSigningKeyUsage string

// AsymSigningKeyUsage types
const (
	// AsymSigningKeyUsageJWS keys sign JWTs (RS256) and are published in the JWK set.
	AsymSigningKeyUsageJWS AsymSigningKeyUsage = "jws"
	// AsymSigningKeyUsageAuditCheckpoint keys sign audit log checkpoints (Ed25519 signed notes).
	AsymSigningKeyUsageAuditCheckpoint AsymSigningKeyUsage = "audit_checkpoint"
)

// AsymSigningKey is an asymmetric key, held by a signing key provider plugin, used for signing
type AsymSigningKey struct {
	// ActivatedAt is when the key became active.
	ActivatedAt *time.Time
	// DecommissioningAt is when the key stopped being the active key; its decommission period runs from here.
	DecommissioningAt *time.Time
	// DecommissionedAt is when the key was retired and its private key deleted.
	DecommissionedAt *time.Time
	PublicKey        []byte
	PluginData       []byte
	Metadata         ResourceMetadata
	Status           AsymSigningKeyStatus
	// KeyUsage is what the key signs.
	KeyUsage   AsymSigningKeyUsage
	PubKeyID   string
	PluginType string
}

// GetID returns the Metadata ID.
func (a *AsymSigningKey) GetID() string {
	return a.Metadata.ID
}

// GetGlobalID returns the Metadata ID as a GID.
func (a *AsymSigningKey) GetGlobalID() string {
	return gid.ToGlobalID(a.GetModelType(), a.Metadata.ID)
}

// GetModelType returns the Model's type
func (a *AsymSigningKey) GetModelType() types.ModelType {
	return types.AsymSigningKeyModelType
}

// ResolveMetadata resolves the metadata fields for cursor-based pagination
func (a *AsymSigningKey) ResolveMetadata(key string) (*string, error) {
	return a.Metadata.resolveFieldValue(key)
}

// Validate validates the resource
func (a *AsymSigningKey) Validate() error {
	return nil
}
