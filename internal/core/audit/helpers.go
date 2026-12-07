package audit

import (
	"crypto/sha256"
	"encoding/hex"
	"time"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
)

// formatTime formats a time the way every event records one: RFC 3339 in UTC with microseconds.
func formatTime(t time.Time) string {
	return t.UTC().Format(occurredAtLayout)
}

// labelChanges converts a resource's label changes to their details, or nil when there are none.
func labelChanges(changes *models.LabelChangePayload) *LabelChanges {
	if changes == nil || (len(changes.Added) == 0 && len(changes.Updated) == 0 && len(changes.Removed) == 0) {
		return nil
	}
	return &LabelChanges{Added: changes.Added, Updated: changes.Updated, Removed: changes.Removed}
}

// nonNilFields returns fields, or an empty list for nil, since changed_fields is required.
func nonNilFields(fields []string) []string {
	if fields == nil {
		return []string{}
	}
	return fields
}

// sha256Hex returns a SHA-256 checksum as hex, or "" when it isn't one. Declared checksums are decoded from
// caller input without a length check, so a malformed one is left out rather than failing the action.
func sha256Hex(sum []byte) string {
	if len(sum) != sha256.Size {
		return ""
	}
	return hex.EncodeToString(sum)
}
