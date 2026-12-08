// Package audit is the single writer of the verifiable audit log. Every audit event is created through
// CreateAuditEvent, inside the transaction of the state change it records, so there is one call per action to
// add, review and test. The design is in .dev/verifiable-audit-log-design.md.
package audit

import (
	"context"
	"encoding/json"
	"time"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
)

// occurredAtLayout is RFC 3339 in UTC with microseconds, the precision of a Postgres TIMESTAMP, so occurred_at
// reads back from the occurred_at column unchanged.
const occurredAtLayout = "2006-01-02T15:04:05.000000Z"

// CreateAuditEventInput describes one action to record. It is built by the constructor for its catalog action,
// such as NamespaceMembershipUpdate, so every call site records the targets and details the catalog requires.
type CreateAuditEventInput struct {
	// details is marshaled to the event's details object; nil means {}.
	details any
	// activity is the activity event written as a side effect for user and service account callers, or nil.
	activity *activityEvent
	// noActivity marks an event of an action that writes activity events as having no feed item, such as a shared
	// runner's, so a builder that drops its activity by mistake is caught.
	noActivity bool
	// actor overrides the actor resolved from the caller on the context, for an action whose actor can't be a
	// caller: a service account login runs before the service account has a token, and authenticates with its
	// login credential. Nil means the caller on the context.
	actor  *Actor
	action Action
	// namespacePath is the group or workspace the event happened in; empty for system-log actions, and for an
	// action that may go to either log when it goes to the system log.
	namespacePath string
	targets       []Target
}

// namespaceInfo is what the writer's one namespace lookup yields.
type namespaceInfo struct {
	// groupID is the event's group: the namespace itself, or a workspace's parent group.
	groupID string
	// namespaceID is the namespaces row ID, reused by the activity side effect.
	namespaceID string
	rootGroupID string
	lineageIDs  []string
}

// CreateAuditEvent records an action. It resolves the actor from the caller on the context, resolves the event's
// namespace, builds the event, validates it against the catalog, and inserts the outbox row, whose event ID the
// database layer assigns. The sequencer later adds the ID and produces the event's canonical bytes and hash (see
// SealEvent). For an input with an activity event, it also writes that activity event when the caller on the
// context is a user or service account. It is the only writer of activity events.
//
// It runs in the caller's transaction when the action changes state, or writes an activity event, so every write
// commits or rolls back together. An action that changes nothing and writes no activity event, like a login,
// calls it on its own: its single insert needs no transaction. It fails closed: if anything fails, the caller's
// transaction must fail and the action doesn't happen.
func CreateAuditEvent(ctx context.Context, dbClient *db.Client, input *CreateAuditEventInput) error {
	ctx, span := tracer.Start(ctx, "audit.CreateAuditEvent")
	defer span.End()

	definition, ok := catalog[input.action]
	if !ok {
		return errors.New("audit action %q is not in the event catalog", input.action, errors.WithSpan(span))
	}

	if input.activity != nil && (!definition.writesActivity || input.noActivity) {
		return errors.New("audit action %q writes no activity event here", input.action, errors.WithSpan(span))
	}
	if definition.writesActivity && input.activity == nil && !input.noActivity {
		return errors.New("audit action %q writes an activity event in the catalog but has none", input.action, errors.WithSpan(span))
	}

	actor, actorPII, err := inputActor(ctx, input)
	if err != nil {
		return err
	}

	occurredAt := time.Now().UTC().Truncate(time.Microsecond)

	event := Event{
		SchemaVersion: SchemaVersion,
		OccurredAt:    occurredAt.Format(occurredAtLayout),
		Action:        input.action,
		DetailsSchema: definition.detailsSchema,
		Actor:         actor,
		Targets:       input.targets,
		Outcome:       Outcome{Result: OutcomeResultSuccess},
		RequestID:     auth.GetRequestID(ctx),
		Request:       resolveRequest(ctx, actor),
	}

	if event.Targets == nil {
		event.Targets = []Target{}
	}

	// The outbox row holds the event and what the sequencer can't derive from it: the log to sequence it into,
	// the namespace's lineage and the client IP, which a user's event holds only encrypted.
	record := db.AuditOutboxEvent{ActorIP: clientIP(ctx)}

	// A user actor's personal data waits in plaintext in the outbox row; the log worker encrypts it into the event's
	// actor_pii envelope under the key of the event's actor when it seals the event.
	record.ActorPII = actorPII

	routing := definition.routing
	if routing == rootGroupOrSystemLog {
		routing = rootGroupLog
		if input.namespacePath == "" {
			routing = systemLog
		}
	}

	var namespace *namespaceInfo
	switch routing {
	case rootGroupLog:
		namespace, err = resolveNamespace(ctx, dbClient, input.namespacePath)
		if err != nil {
			return errors.Wrap(err, "failed to resolve audit event namespace", errors.WithSpan(span))
		}

		event.RootGroupID = namespace.rootGroupID
		event.GroupID = namespace.groupID
		event.NamespacePathSnapshot = input.namespacePath

		record.RootGroupID = &namespace.rootGroupID
		record.LineageIDs = namespace.lineageIDs
	case systemLog:
		// The system log is the one log with no root group, so the event has no root_group_id and the outbox
		// row's root is null. Only this branch leaves it unset: a tenant-log action with no namespace fails above.
		record.LineageIDs = []string{}
	case ownLog:
		return errors.New("audit action %q is appended straight into its log, not queued", input.action, errors.WithSpan(span))
	default:
		return errors.New("audit action %q has no log routing", input.action, errors.WithSpan(span))
	}

	details := input.details
	if details == nil {
		details = struct{}{}
	}

	if event.Details, err = json.Marshal(details); err != nil {
		return errors.Wrap(err, "failed to marshal audit event details", errors.WithSpan(span))
	}

	if record.Payload, err = encodePayload(&event, actorPII); err != nil {
		return errors.Wrap(err, "invalid audit event for action %q", input.action, errors.WithSpan(span))
	}

	if _, err = dbClient.AuditEventOutbox.CreateOutboxEvent(ctx, &record); err != nil {
		return errors.Wrap(err, "failed to create audit outbox event", errors.WithSpan(span))
	}

	if input.activity != nil {
		// The feed item reuses the event's namespace lookup unless it is in another namespace's feed.
		var namespacePath, namespaceID *string
		switch {
		case input.activity.namespacePath != nil:
			namespacePath = input.activity.namespacePath
		case namespace != nil:
			namespacePath, namespaceID = &input.namespacePath, &namespace.namespaceID
		}

		// Writes only for user and service account callers, which preserves today's activity feed.
		if err = createActivityEvent(ctx, dbClient, namespacePath, namespaceID, input.activity); err != nil {
			return errors.Wrap(err, "failed to create activity event", errors.WithSpan(span))
		}
	}

	return nil
}

// inputActor returns the actor the input names, or else the one resolved from the caller on the context. For a user
// caller, it also returns the canonical plaintext of the user's personal data (see ActorPII); it is nil for every
// other actor, including one the input names.
func inputActor(ctx context.Context, input *CreateAuditEventInput) (Actor, []byte, error) {
	if input.actor != nil {
		return *input.actor, nil, nil
	}

	// The action was authorized before it got here, so a missing caller is a bug, not the client's error.
	caller := auth.GetCaller(ctx)
	if caller == nil {
		return Actor{}, nil, errors.New("audit action %q has no caller to record as its actor", input.action)
	}

	actor, err := resolveActor(ctx, caller)
	if err != nil {
		return Actor{}, nil, errors.Wrap(err, "failed to resolve audit actor")
	}

	actorPII, err := actorPIIPlaintext(ctx, caller)
	if err != nil {
		return Actor{}, nil, errors.Wrap(err, "failed to encode audit actor personal data")
	}

	return actor, actorPII, nil
}

// encodePayload serializes the event, which has no ID yet, to the canonical outbox payload. It validates the
// event as it will be stored, sealed with a placeholder ID of the real one's length and, when actorPII is set, a
// placeholder envelope of the real one's length, so an event the catalog rejects, that is over the size cap, or
// whose search fields the sequencer couldn't store fails the action here, never later in the sequencer.
func encodePayload(event *Event, actorPII []byte) ([]byte, error) {
	data, err := json.Marshal(event)
	if err != nil {
		return nil, errors.Wrap(err, "failed to marshal event")
	}

	payload, err := canonicalize(data)
	if err != nil {
		return nil, errors.Wrap(err, "failed to canonicalize event")
	}

	var envelope *PIIEnvelope
	if actorPII != nil {
		envelope = placeholderEnvelope(len(actorPII))
	}

	sealed, _, err := SealEvent(payload, placeholderEventID, envelope)
	if err != nil {
		return nil, err
	}

	if len(sealed) > MaxEventSize {
		return nil, errors.New("event is %d bytes, over the %d byte limit", len(sealed), MaxEventSize)
	}

	if err = schemas.validate(sealed); err != nil {
		return nil, err
	}

	// The sequencer derives the event's search columns from its bytes, so an event it couldn't store fails here.
	if _, err = SearchFields(sealed); err != nil {
		return nil, errors.Wrap(err, "invalid search fields")
	}

	return payload, nil
}

// resolveNamespace reads the namespace's lineage in one plain read, with no lock: the root it finds is
// the log the event is sequenced into, and that stamp is final. The namespace must exist in the transaction, so
// an action that deletes a group or workspace is recorded on its parent.
func resolveNamespace(ctx context.Context, dbClient *db.Client, namespacePath string) (*namespaceInfo, error) {
	if namespacePath == "" {
		return nil, errors.New("a tenant-log audit event requires a namespace")
	}

	lineage, err := dbClient.Namespaces.GetNamespaceLineage(ctx, namespacePath)
	if err != nil {
		return nil, err
	}

	if len(lineage) == 0 || lineage[len(lineage)-1].Path != namespacePath || lineage[0].GroupID == nil {
		return nil, errors.New("namespace %s not found", namespacePath, errors.WithErrorCode(errors.ENotFound))
	}

	info := &namespaceInfo{
		rootGroupID: *lineage[0].GroupID,
		namespaceID: lineage[len(lineage)-1].ID,
		lineageIDs:  make([]string, 0, len(lineage)),
	}

	for _, ns := range lineage {
		switch {
		case ns.GroupID != nil:
			info.lineageIDs = append(info.lineageIDs, *ns.GroupID)
			info.groupID = *ns.GroupID
		case ns.WorkspaceID != nil:
			// Only the last namespace can be a workspace, so groupID stays its parent group.
			info.lineageIDs = append(info.lineageIDs, *ns.WorkspaceID)
		}
	}

	return info, nil
}
