package audit

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
)

// Details schemas are the $defs entries of details.json that an event's details_schema names. Every stored event
// must stay valid against the current catalog and readable by the current code, so details schemas change by
// these rules:
//
//   - Compatible changes are made in place: a new field (always optional in the JSON schema, even when the
//     constructor always sets it, since old events lack it), a new enum value, or a new schema.
//   - A field is never removed or renamed: it stays in the schema and in its Go type, and is no longer written.
//   - A field never changes type or meaning, including what an ID refers to: add a new field instead.
//   - A change that can't be made by those rules gets a new schema name, for example membership.update_v2,
//     with its own Go type and GraphQL type. The action is pointed at it in the catalog, and the old schema stays
//     in details.json, in detailsTypes and in GraphQL for the events written with it.
//
// The golden events in testdata/events check this: they are never edited, and must stay valid and parse.

// Details schema names.
const (
	DetailsSchemaEmpty               = "empty"
	DetailsSchemaAdminMode           = "admin_mode"
	DetailsSchemaMembershipUpdate    = "membership.update"
	DetailsSchemaServiceAccountLogin = "service_account.login"
	DetailsSchemaAuditLogRecovered   = "audit_log.recovered"
	DetailsSchemaUserAuditPIIErase   = "user.audit_pii_erase"
)

// detailsTypes holds, for every details schema, a function returning a new value of the Go type its details
// decode into, or nil for a schema with no fields. A test keeps it in step with details.json.
var detailsTypes = map[string]func() any{
	DetailsSchemaEmpty:               nil,
	DetailsSchemaAdminMode:           func() any { return &AdminModeDetails{} },
	DetailsSchemaMembershipUpdate:    func() any { return &MembershipUpdateDetails{} },
	DetailsSchemaServiceAccountLogin: func() any { return &ServiceAccountLoginDetails{} },
	DetailsSchemaAuditLogRecovered:   func() any { return &LogRecoveredDetails{} },
	DetailsSchemaUserAuditPIIErase:   func() any { return &UserAuditPIIEraseDetails{} },
}

// DetailsSchemas returns the name of every details schema, retired ones included, sorted.
func DetailsSchemas() []string {
	names := make([]string, 0, len(detailsTypes))
	for name := range detailsTypes {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// ParseDetails decodes an event's details into the Go type of the details schema it was written with, for
// example *MembershipUpdateDetails. It returns nil for a schema with no fields, and ErrUnknownDetailsSchema
// for a schema it doesn't know.
func ParseDetails(detailsSchema string, details json.RawMessage) (any, error) {
	newValue, ok := detailsTypes[detailsSchema]
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrUnknownDetailsSchema, detailsSchema)
	}

	if newValue == nil {
		return nil, nil
	}

	value := newValue()
	if err := json.Unmarshal(details, value); err != nil {
		return nil, fmt.Errorf("failed to parse %q details: %w", detailsSchema, err)
	}

	return value, nil
}

// ErrUnknownDetailsSchema is returned by ParseDetails for a details schema it doesn't know.
var ErrUnknownDetailsSchema = errors.New("unknown details schema")
