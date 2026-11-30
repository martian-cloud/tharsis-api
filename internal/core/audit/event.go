package audit

import (
	"encoding/json"
	"fmt"
)

// SchemaVersion is the version of the event envelope that new events are written with. It changes only for a
// change to the envelope that old events can't satisfy. Details schemas evolve on their own: compatible changes
// are made in place, and a breaking change gets a new schema name (see DetailsSchema).
const SchemaVersion = 1

// MaxEventSize caps an event's canonical bytes, details included. Every catalog schema is bounded so that its
// worst-case event fits.
const MaxEventSize = 64 * 1024

// Event is the envelope of an audit event, as stored in its canonical bytes. Read paths parse stored bytes into
// it with ParseEvent; the stored bytes, not a re-serialization of this struct, are what is hashed.
type Event struct {
	Request *Request `json:"request,omitempty"`
	// ActorPII is a user actor's encrypted personal data. It's added when the event is sealed, by the log worker
	// or, for audit_log.recovered, by recovery; the writer leaves it empty.
	ActorPII *PIIEnvelope `json:"actor_pii,omitempty"`
	// EventID is assigned by the database layer when the event is queued, and added to the bytes when the
	// event is sealed; the writer leaves it empty.
	EventID    string `json:"event_id,omitempty"`
	OccurredAt string `json:"occurred_at"`
	// RootGroupID is the tenant whose log the event is sequenced into; absent for system-log events.
	RootGroupID           string `json:"root_group_id,omitempty"`
	GroupID               string `json:"group_id,omitempty"`
	NamespacePathSnapshot string `json:"namespace_path_snapshot,omitempty"`
	Action                Action `json:"action"`
	// DetailsSchema names the details.json schema that Details was written with, so an event can be read
	// after its action moves to a new schema.
	DetailsSchema string          `json:"details_schema"`
	RequestID     string          `json:"request_id,omitempty"`
	Outcome       Outcome         `json:"outcome"`
	Actor         Actor           `json:"actor"`
	Details       json.RawMessage `json:"details"`
	Targets       []Target        `json:"targets"`
	SchemaVersion int             `json:"schema_version"`
}

// Actor is the principal that performed the action, recorded by opaque ID.
type Actor struct {
	Type ActorType `json:"type"`
	// ID is the principal's record ID; absent for actors without one, such as system and scim.
	ID string `json:"id,omitempty"`
	// TRNSnapshot is the TRN of a service account, job or VCS provider at the time of the event, so a deleted,
	// renamed or moved principal stays identifiable. It is absent for users, whose TRN names their username, and
	// for actors without a record.
	TRNSnapshot string    `json:"trn_snapshot,omitempty"`
	Auth        ActorAuth `json:"auth"`
}

// ActorAuth describes how the actor authenticated.
type ActorAuth struct {
	Method AuthMethod `json:"method"`
	// TokenID is the token's jti, or the user session ID.
	TokenID string `json:"token_id,omitempty"`
	// AdminMode is set when a user acted with admin mode active.
	AdminMode bool `json:"admin_mode,omitempty"`
}

// Target is a resource the action affected. The first target is the primary one.
type Target struct {
	Type TargetType `json:"type"`
	ID   string     `json:"id"`
	// Name is the resource's tenant-chosen name at the time of the event, for resources that have one, so a
	// deleted resource stays identifiable.
	Name string `json:"name,omitempty"`
	// GroupPath is the full path of the group the resource is in at the time of the event, for resources that
	// belong to a group, such as a service account.
	GroupPath string `json:"group_path,omitempty"`
}

// Outcome records whether the action happened.
type Outcome struct {
	Result OutcomeResult `json:"result"`
	Reason string        `json:"reason,omitempty"`
}

// Request holds the request metadata of a machine actor. A user actor's IP and user agent are personal data and
// are never stored here; they are in the event's encrypted actor_pii.
type Request struct {
	IP        string `json:"ip,omitempty"`
	UserAgent string `json:"user_agent,omitempty"`
}

// ActorType is the kind of principal that performed an action.
type ActorType string

// ActorType values. They are the models.ActorType values plus federated_registry.
const (
	ActorTypeUser              ActorType = "user"
	ActorTypeServiceAccount    ActorType = "service_account"
	ActorTypeJob               ActorType = "job"
	ActorTypeVCSProvider       ActorType = "vcs_provider"
	ActorTypeSCIM              ActorType = "scim"
	ActorTypeFederatedRegistry ActorType = "federated_registry"
	ActorTypeSystem            ActorType = "system"
)

// IsValid reports whether the actor type is one the catalog records.
func (a ActorType) IsValid() bool {
	switch a {
	case ActorTypeUser, ActorTypeServiceAccount, ActorTypeJob, ActorTypeVCSProvider, ActorTypeSCIM,
		ActorTypeFederatedRegistry, ActorTypeSystem:
		return true
	default:
		return false
	}
}

// AuthMethod is how an actor authenticated.
type AuthMethod string

// AuthMethod values.
const (
	AuthMethodUserSession            AuthMethod = "user_session"
	AuthMethodIDPToken               AuthMethod = "idp_token"
	AuthMethodServiceAccountToken    AuthMethod = "service_account_token"
	AuthMethodJobToken               AuthMethod = "job_token"
	AuthMethodSCIMToken              AuthMethod = "scim_token"
	AuthMethodVCSLinkToken           AuthMethod = "vcs_link_token"
	AuthMethodFederatedRegistryToken AuthMethod = "federated_registry_token"
	AuthMethodInternal               AuthMethod = "internal"
	// AuthMethodOIDCToken is a service account login with a federated OIDC token its trust policy accepts.
	AuthMethodOIDCToken AuthMethod = "oidc_token"
	// AuthMethodClientSecret is a service account login with its client credentials.
	AuthMethodClientSecret AuthMethod = "client_secret"
)

// TargetType is the type of a target resource. The event schema lists every type in the catalog; constants are
// defined as actions start using them.
type TargetType string

// TargetType values.
const (
	TargetTypeAuditLog            TargetType = "audit_log"
	TargetTypeNamespaceMembership TargetType = "namespace_membership"
	TargetTypeServiceAccount      TargetType = "service_account"
	TargetTypeUser                TargetType = "user"
)

// OutcomeResult is whether the action happened.
type OutcomeResult string

// OutcomeResult values.
const (
	OutcomeResultSuccess OutcomeResult = "success"
	OutcomeResultFailure OutcomeResult = "failure"
	OutcomeResultDenied  OutcomeResult = "denied"
)

// IsValid reports whether the result is one the catalog records.
func (o OutcomeResult) IsValid() bool {
	return o == OutcomeResultSuccess || o == OutcomeResultFailure || o == OutcomeResultDenied
}

// ParseEvent parses an event's stored canonical bytes.
func ParseEvent(eventBytes []byte) (*Event, error) {
	var event Event
	if err := json.Unmarshal(eventBytes, &event); err != nil {
		return nil, fmt.Errorf("failed to parse audit event: %w", err)
	}
	return &event, nil
}
