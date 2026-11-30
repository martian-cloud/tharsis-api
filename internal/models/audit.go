package models

import (
	"strconv"
	"time"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/gid"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models/types"
)

var (
	_ Model = (*AuditLog)(nil)
	_ Model = (*AuditEvent)(nil)
)

// AuditLog is one Merkle log: a root group's log, past or present, or the system log. It is both the log's
// database head and its log worker lease. Metadata.ID is the log's own random ID, which identifies it in the API
// and in its checkpoint origin.
type AuditLog struct {
	Metadata ResourceMetadata
	// LastSequencedAt is the newest position's sequenced_at; nil while the log is empty.
	LastSequencedAt *time.Time
	// ClosedAt is set once the root is demoted or deleted.
	ClosedAt *time.Time
	// PublishedAt is the latest published checkpoint's timestamp; nil until the first checkpoint.
	PublishedAt *time.Time
	// RootGroupID is the root group the log belongs to; nil for the system log.
	RootGroupID *string
	// Size is the number of sequenced positions, which is also the next index to assign.
	Size int64
	// PublishedSize is the latest published checkpoint's tree size. The API serves the archived checkpoint at
	// this size, and the log worker integrates while Size is above it. It only ever grows.
	PublishedSize int64
}

// GetID returns the Metadata ID.
func (a *AuditLog) GetID() string {
	return a.Metadata.ID
}

// GetGlobalID returns the Metadata ID as a GID.
func (a *AuditLog) GetGlobalID() string {
	return gid.ToGlobalID(a.GetModelType(), a.Metadata.ID)
}

// GetModelType returns the model type.
func (a *AuditLog) GetModelType() types.ModelType {
	return types.AuditLogModelType
}

// ResolveMetadata resolves the metadata fields for cursor-based pagination.
func (a *AuditLog) ResolveMetadata(key string) (*string, error) {
	return a.Metadata.resolveFieldValue(key)
}

// Validate validates the model.
func (a *AuditLog) Validate() error {
	return nil
}

// IsSystemLog reports whether this is the system log, the one log with no root group.
func (a *AuditLog) IsSystemLog() bool {
	return a.RootGroupID == nil
}

// AuditEvent is a sequenced event at its position in a log. Metadata.ID is the event ID, a UUIDv7, and
// Metadata.CreationTimestamp is when the event was sequenced. Events are never updated. The fields other than
// EventBytes and EventHash are unhashed copies for search and access, derived from the bytes by
// audit.SearchFields except LineageIDs and ActorIP.
type AuditEvent struct {
	Metadata   ResourceMetadata
	OccurredAt time.Time
	// GroupID is the event's group: the group itself, or a workspace's parent group. Nil for system-log events.
	GroupID *string
	// ActorID is the acting principal's record ID; nil for actors without one, such as system and scim.
	ActorID *string
	// RequestID is the request the action was made in; nil for actions made outside a request.
	RequestID *string
	LogID     string
	// Action is the catalog action, for example namespace_membership.update.
	Action string
	// ActorType is the catalog actor type, for example service_account.
	ActorType string
	// OutcomeResult is the catalog outcome result: success, failure or denied.
	OutcomeResult string
	// LineageIDs are the IDs from the root group down to the event's group, then its workspace when there is
	// one, as read by the writer. Empty for system-log events.
	LineageIDs []string
	// TargetIDs are every target's ID, primary first.
	TargetIDs []string
	// ActorIP is the client IP the action came from, copied from the outbox row. It is written when the event
	// is appended and only searched, never read back: events are returned without it.
	ActorIP *string
	// EventBytes are the canonical (RFC 8785) event JSON: exactly the bytes that are hashed.
	EventBytes []byte
	// EventHash is SHA-256(EventBytes).
	EventHash []byte
	LogIndex  int64
	// AdminMode is set when a user acted with admin mode active.
	AdminMode bool
}

// GetID returns the Metadata ID.
func (a *AuditEvent) GetID() string {
	return a.Metadata.ID
}

// GetGlobalID returns the Metadata ID as a GID.
func (a *AuditEvent) GetGlobalID() string {
	return gid.ToGlobalID(a.GetModelType(), a.Metadata.ID)
}

// GetModelType returns the model type.
func (a *AuditEvent) GetModelType() types.ModelType {
	return types.AuditEventModelType
}

// ResolveMetadata resolves the metadata fields for cursor-based pagination.
func (a *AuditEvent) ResolveMetadata(key string) (*string, error) {
	if key == "log_index" {
		logIndex := strconv.FormatInt(a.LogIndex, 10)
		return &logIndex, nil
	}
	return a.Metadata.resolveFieldValue(key)
}

// Validate validates the model.
func (a *AuditEvent) Validate() error {
	return nil
}
