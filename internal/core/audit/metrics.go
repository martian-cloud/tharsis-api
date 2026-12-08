package audit

import (
	"strconv"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/metric"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
)

// appendedEventsTotal counts the events appended to a log. Every label is a catalog value, so the series stay
// bounded; tenant, actor and IP aren't labels, since they are unbounded and some are personal data.
var appendedEventsTotal = metric.NewCounterVec("audit_events_sequenced_total",
	"Number of audit events appended to a log, by action, actor type, outcome and admin mode.",
	[]string{"action", "actor_type", "outcome", "admin_mode"})

// RecordAppendedEvents counts events whose append has committed, so a rolled-back action is never counted. The
// count is by when an event was appended, not when it occurred: a sequencing backlog arrives as a burst.
func RecordAppendedEvents(events []models.AuditEvent) {
	for i := range events {
		event := &events[i]
		appendedEventsTotal.WithLabelValues(
			event.Action,
			event.ActorType,
			event.OutcomeResult,
			strconv.FormatBool(event.AdminMode),
		).Inc()
	}
}
