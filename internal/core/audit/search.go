package audit

import (
	"fmt"
	"time"

	"github.com/google/uuid"
)

// EventSearchFields are the copies of an event's fields that audit_events stores in columns for search and
// access. They are derived from the event's canonical bytes, so they can't disagree with what was hashed and can
// be recomputed at any time.
type EventSearchFields struct {
	OccurredAt time.Time
	// GroupID is nil for system-log events.
	GroupID *string
	// ActorID is nil for actors without a record, such as system and scim.
	ActorID *string
	// RequestID is nil for actions made outside a request.
	RequestID     *string
	Action        string
	ActorType     string
	OutcomeResult string
	// TargetIDs are every target's ID, primary first. They are record IDs, which are UUIDs.
	TargetIDs []string
	AdminMode bool
}

// SearchFields derives an event's search fields from its canonical bytes. The writer runs it on every event
// before queueing it, so an event the sequencer couldn't store fails the action instead of stalling the log.
func SearchFields(eventBytes []byte) (*EventSearchFields, error) {
	event, err := ParseEvent(eventBytes)
	if err != nil {
		return nil, err
	}

	occurredAt, err := time.Parse(time.RFC3339Nano, event.OccurredAt)
	if err != nil {
		return nil, fmt.Errorf("invalid occurred_at %q: %w", event.OccurredAt, err)
	}

	fields := &EventSearchFields{
		OccurredAt:    occurredAt.UTC(),
		GroupID:       optional(event.GroupID),
		ActorID:       optional(event.Actor.ID),
		RequestID:     optional(event.RequestID),
		Action:        string(event.Action),
		ActorType:     string(event.Actor.Type),
		OutcomeResult: string(event.Outcome.Result),
		AdminMode:     event.Actor.Auth.AdminMode,
		TargetIDs:     make([]string, len(event.Targets)),
	}

	// The ID columns are UUIDs; an ID that isn't one would fail the sequencer's insert.
	for name, id := range map[string]*string{"group": fields.GroupID, "actor": fields.ActorID} {
		if id != nil {
			if _, err = uuid.Parse(*id); err != nil {
				return nil, fmt.Errorf("%s ID %q isn't a record ID", name, *id)
			}
		}
	}

	for i, target := range event.Targets {
		if _, err = uuid.Parse(target.ID); err != nil {
			return nil, fmt.Errorf("target %d has ID %q, which isn't a record ID", i, target.ID)
		}
		fields.TargetIDs[i] = target.ID
	}

	return fields, nil
}

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
