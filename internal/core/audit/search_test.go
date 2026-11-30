package audit

import (
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSearchFields(t *testing.T) {
	data, err := os.ReadFile("testdata/events/membership.update.json")
	require.NoError(t, err)

	fields, err := SearchFields(data)
	require.NoError(t, err)

	assert.Equal(t, time.Date(2026, 11, 9, 12, 0, 0, 0, time.UTC), fields.OccurredAt)
	assert.Equal(t, "5b6c7d8e-9f0a-4b1c-8d2e-3f4a5b6c7d8e", *fields.GroupID)
	assert.Equal(t, "1f6b9a20-3c4d-4e5f-8a9b-0c1d2e3f4a5b", *fields.ActorID)
	assert.Equal(t, "req-1", *fields.RequestID)
	assert.Equal(t, "namespace_membership.update", fields.Action)
	assert.Equal(t, "user", fields.ActorType)
	assert.Equal(t, "success", fields.OutcomeResult)
	assert.False(t, fields.AdminMode)
	assert.Equal(t, []string{"4d5e6f7a-8b9c-4d0e-8f1a-2b3c4d5e6f7a"}, fields.TargetIDs)
}

func TestSearchFieldsOptional(t *testing.T) {
	// A system actor's event outside a request, in the system log, with no targets.
	fields, err := SearchFields([]byte(`{"action":"platform.retention_policy_changed","actor":{"type":"system","auth":{"method":"internal"}},
		"occurred_at":"2026-11-09T12:00:00.000000Z","outcome":{"result":"success"},"targets":[]}`))
	require.NoError(t, err)

	assert.Nil(t, fields.GroupID)
	assert.Nil(t, fields.ActorID)
	assert.Nil(t, fields.RequestID)
	assert.Equal(t, []string{}, fields.TargetIDs)
}

func TestSearchFieldsRejectsWhatTheColumnsCantStore(t *testing.T) {
	for name, event := range map[string]string{
		"target ID": `{"actor":{"type":"system","auth":{"method":"internal"}},"occurred_at":"2026-11-09T12:00:00Z",
			"outcome":{"result":"success"},"targets":[{"type":"user","id":"not-a-uuid"}]}`,
		"actor ID": `{"actor":{"type":"user","id":"not-a-uuid","auth":{"method":"internal"}},"occurred_at":"2026-11-09T12:00:00Z",
			"outcome":{"result":"success"},"targets":[]}`,
		"occurred_at": `{"actor":{"type":"system","auth":{"method":"internal"}},"occurred_at":"yesterday",
			"outcome":{"result":"success"},"targets":[]}`,
	} {
		t.Run(name, func(t *testing.T) {
			_, err := SearchFields([]byte(event))
			assert.Error(t, err)
		})
	}
}
