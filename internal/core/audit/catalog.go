package audit

import (
	"slices"
	"strings"
)

// Action is a catalog action, category.verb in lower snake case. The category is the resource type, so every
// action on a resource sorts together.
type Action string

// Catalog actions. Each one has an entry in catalog and a constructor that builds its CreateAuditEventInput.
const (
	ActionNamespaceMembershipUpdate Action = "namespace_membership.update"
	ActionServiceAccountLogin       Action = "service_account.login"
	ActionUserAdminModeActivate     Action = "user.admin_mode_activate"
	ActionUserAdminModeDeactivate   Action = "user.admin_mode_deactivate"
	ActionAuditLogRecovered         Action = "audit_log.recovered"
	ActionUserAuditPIIErase         Action = "user.audit_pii_erase"
)

// logRouting names the log an action is written to.
type logRouting int

const (
	// rootGroupLog is the root group log of the event's namespace.
	rootGroupLog logRouting = iota + 1
	// systemLog is the system log, for resources with no namespace.
	systemLog
	// ownLog is the log the action is about, which may be any log, open or closed. Its events are appended
	// straight into that log, never queued through CreateAuditEvent and the outbox.
	ownLog
)

// actionDefinition is one action's catalog entry.
type actionDefinition struct {
	// detailsSchema names the details schema new events for the action are written with. Pointing an action at
	// a new schema leaves its old one in place for the events already written with it.
	detailsSchema string
	// routing is the log the action is written to.
	routing logRouting
	// writesActivity is set for actions that also write an activity event for user and service account callers,
	// which preserves the activity feed. It is the activity mapping table: the constructor supplies the activity
	// event's action, target type and payload, and CreateAuditEvent checks the two agree.
	writesActivity bool
}

// catalog is the event catalog for SchemaVersion.
var catalog = map[Action]actionDefinition{
	ActionNamespaceMembershipUpdate: {routing: rootGroupLog, detailsSchema: DetailsSchemaMembershipUpdate, writesActivity: true},
	// Logins aren't activity feed items.
	ActionServiceAccountLogin: {routing: rootGroupLog, detailsSchema: DetailsSchemaServiceAccountLogin},
	// Users have no namespace, so their actions go to the system log and write no activity event.
	ActionUserAdminModeActivate:   {routing: systemLog, detailsSchema: DetailsSchemaAdminMode},
	ActionUserAdminModeDeactivate: {routing: systemLog, detailsSchema: DetailsSchemaEmpty},
	// Written by restore recovery at the position right after the positions a database restore lost.
	ActionAuditLogRecovered: {routing: ownLog, detailsSchema: DetailsSchemaAuditLogRecovered},
	// A user's personal data erased. It names the destroyed key, never the person, so it has no targets.
	ActionUserAuditPIIErase: {routing: systemLog, detailsSchema: DetailsSchemaUserAuditPIIErase},
}

// Actions returns every catalog action, sorted.
func Actions() []Action {
	actions := make([]Action, 0, len(catalog))
	for action := range catalog {
		actions = append(actions, action)
	}
	slices.Sort(actions)
	return actions
}

// ActionsOnResource returns the catalog actions on the given resource type: those whose category, the part before
// the dot, is the type, as the catalog's naming convention makes it.
func ActionsOnResource(resourceType TargetType) []Action {
	actions := []Action{}
	for _, action := range Actions() {
		if category, _, ok := strings.Cut(string(action), "."); ok && category == string(resourceType) {
			actions = append(actions, action)
		}
	}
	return actions
}

// IsValid reports whether the action is in the catalog.
func (a Action) IsValid() bool {
	_, ok := catalog[a]
	return ok
}
