package audit

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
)

// placeholderEventID stands in for the event ID while the writer validates an event, before the database layer
// assigns the real one. It has the same length as every UUID, so the size check measures the stored event.
const placeholderEventID = "00000000-0000-7000-8000-000000000000"

// SealEvent turns an outbox payload into the event's canonical bytes and hash: it adds the event ID and, for a user
// actor, the encrypted actor_pii envelope (nil otherwise), and canonicalizes the result. The sequencer calls it
// when it moves the event into its log.
//
// The payload is treated as generic JSON, never decoded into Event, so an instance running older code during a
// rolling deploy can't drop fields it doesn't know from an event written by newer code. The result depends only
// on the payload, the ID and the envelope, whose encryption is deterministic under a given key (see PIIKey.Seal),
// so sealing the same row again gives the same bytes, unless a database restore lost the user actor's key.
func SealEvent(payload []byte, eventID string, actorPII *PIIEnvelope) ([]byte, []byte, error) {
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.UseNumber()

	var event map[string]any
	if err := decoder.Decode(&event); err != nil {
		return nil, nil, fmt.Errorf("invalid audit event payload: %w", err)
	}

	if _, ok := event["event_id"]; ok {
		return nil, nil, fmt.Errorf("audit event payload already has an event ID")
	}

	if eventID == "" {
		return nil, nil, fmt.Errorf("an event ID is required")
	}

	event["event_id"] = eventID

	if actorPII != nil {
		if _, ok := event["actor_pii"]; ok {
			return nil, nil, fmt.Errorf("audit event payload already has an actor_pii envelope")
		}

		event["actor_pii"] = map[string]any{
			"kid":        actorPII.KID,
			"alg":        actorPII.Algorithm,
			"nonce":      actorPII.Nonce,
			"ciphertext": actorPII.Ciphertext,
		}
	}

	var buf bytes.Buffer
	if err := writeCanonical(&buf, event); err != nil {
		return nil, nil, fmt.Errorf("failed to canonicalize audit event: %w", err)
	}

	eventBytes := buf.Bytes()
	hash := sha256.Sum256(eventBytes)

	return eventBytes, hash[:], nil
}

// NewSequencedEvent seals a payload with its event ID and derives its search columns, returning the event ready
// to append to a log; the log's position and sequenced time are assigned by the append. lineageIDs are the
// outbox row's, or the root alone for an event about a root's whole log. actorPII is the user actor's encrypted
// envelope, or nil.
func NewSequencedEvent(eventID string, payload []byte, lineageIDs []string, actorPII *PIIEnvelope) (*models.AuditEvent, error) {
	eventBytes, eventHash, err := SealEvent(payload, eventID, actorPII)
	if err != nil {
		return nil, fmt.Errorf("failed to seal audit event %s: %w", eventID, err)
	}

	// The search columns come from the sealed bytes, so they can't disagree with what was hashed.
	fields, err := SearchFields(eventBytes)
	if err != nil {
		return nil, fmt.Errorf("failed to derive search fields of audit event %s: %w", eventID, err)
	}

	return &models.AuditEvent{
		Metadata:      models.ResourceMetadata{ID: eventID},
		OccurredAt:    fields.OccurredAt,
		GroupID:       fields.GroupID,
		ActorID:       fields.ActorID,
		ActorType:     fields.ActorType,
		RequestID:     fields.RequestID,
		Action:        fields.Action,
		OutcomeResult: fields.OutcomeResult,
		AdminMode:     fields.AdminMode,
		TargetIDs:     fields.TargetIDs,
		LineageIDs:    lineageIDs,
		EventBytes:    eventBytes,
		EventHash:     eventHash,
	}, nil
}
