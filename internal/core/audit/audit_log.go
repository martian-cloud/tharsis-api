package audit

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

// LogRecoveredDetails is the audit_log.recovered details schema.
type LogRecoveredDetails struct {
	// LostStart is the first lost position, inclusive.
	LostStart int64 `json:"lost_start"`
	// LostEnd is the end of the lost positions, exclusive. It is the event's own position.
	LostEnd int64 `json:"lost_end"`
}

// NewAuditLogRecoveredEvent builds audit_log.recovered for restore recovery, sealed and ready to append at
// lostEnd: the positions [lostStart, lostEnd) were published, but a database restore lost their rows. The actor
// is the caller on the context. The event goes into the recovered log itself, open, closed or the system log,
// so every tenant sees a restore in its own log; it carries the log's root, which ties it to the tenant the way
// every event in the log is tied.
//
// Its event ID is generated here rather than by the database layer: the event is never queued, and the ID is
// part of the bytes that are hashed, so it must exist before the event is sealed. For the same reason a user
// actor's personal data is sealed here rather than by the log worker. ctx must be the append's transaction,
// since the user's data key may be created for it.
func NewAuditLogRecoveredEvent(ctx context.Context, piiKeys *PIIKeyring, log *models.AuditLog, lostStart, lostEnd int64) (*models.AuditEvent, error) {
	ctx, span := tracer.Start(ctx, "audit.NewAuditLogRecoveredEvent")
	defer span.End()

	if lostStart < 0 || lostStart >= lostEnd {
		return nil, errors.New("invalid lost range [%d, %d)", lostStart, lostEnd, errors.WithSpan(span))
	}

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	actor, err := resolveActor(ctx, caller)
	if err != nil {
		return nil, errors.Wrap(err, "failed to resolve audit actor", errors.WithSpan(span))
	}

	actorPII, err := actorPIIPlaintext(ctx, caller)
	if err != nil {
		return nil, errors.Wrap(err, "failed to encode audit actor personal data", errors.WithSpan(span))
	}

	details := &LogRecoveredDetails{LostStart: lostStart, LostEnd: lostEnd}

	detailsBytes, err := json.Marshal(details)
	if err != nil {
		return nil, errors.Wrap(err, "failed to marshal audit event details", errors.WithSpan(span))
	}

	event := Event{
		SchemaVersion: SchemaVersion,
		OccurredAt:    time.Now().UTC().Truncate(time.Microsecond).Format(occurredAtLayout),
		Action:        ActionAuditLogRecovered,
		DetailsSchema: catalog[ActionAuditLogRecovered].detailsSchema,
		Actor:         actor,
		Targets:       []Target{{Type: trn.TypeAuditLog, ID: log.Metadata.ID}},
		Outcome:       Outcome{Result: OutcomeResultSuccess},
		RequestID:     auth.GetRequestID(ctx),
		Request:       resolveRequest(ctx, actor),
		Details:       detailsBytes,
	}

	// A tenant log's event is recorded on its root group. The root may since have been deleted, so no namespace
	// path is recorded.
	lineageIDs := []string{}
	if log.RootGroupID != nil {
		event.RootGroupID = *log.RootGroupID
		event.GroupID = *log.RootGroupID
		lineageIDs = []string{*log.RootGroupID}
	}

	payload, err := encodePayload(&event, actorPII)
	if err != nil {
		return nil, errors.Wrap(err, "invalid audit event for action %q", ActionAuditLogRecovered, errors.WithSpan(span))
	}

	eventID, err := uuid.NewV7()
	if err != nil {
		return nil, errors.Wrap(err, "failed to generate event ID", errors.WithSpan(span))
	}

	var envelope *PIIEnvelope
	if actorPII != nil {
		keys, kErr := piiKeys.LiveKeys(ctx, []string{actor.ID})
		if kErr != nil {
			return nil, errors.Wrap(kErr, "failed to get audit PII key", errors.WithSpan(span))
		}
		envelope = keys[actor.ID].Seal(eventID.String(), actorPII)
	}

	sequenced, err := NewSequencedEvent(eventID.String(), payload, lineageIDs, envelope)
	if err != nil {
		return nil, errors.Wrap(err, "failed to seal audit event", errors.WithSpan(span))
	}
	sequenced.ActorIP = clientIP(ctx)

	return sequenced, nil
}
