package audit

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestDetailsTypesMatchCatalog checks that detailsTypes has an entry for exactly the details schemas in
// details.json, so every schema an event can name, retired ones included, can be read. Details schemas are the
// closed objects among its $defs; the others, such as id, are building blocks.
func TestDetailsTypesMatchCatalog(t *testing.T) {
	data, err := schemaFiles.ReadFile("schema/v1/details.json")
	require.NoError(t, err)

	var document struct {
		Defs map[string]map[string]any `json:"$defs"`
	}
	require.NoError(t, json.Unmarshal(data, &document))

	// A definition another one refers to whole, such as label_changes, is a shape the schemas share, not a schema.
	shared := map[string]bool{}
	for _, match := range regexp.MustCompile(`"#/\$defs/([^"/]+)"`).FindAllSubmatch(data, -1) {
		shared[string(match[1])] = true
	}

	var inCatalog []string
	for name, def := range document.Defs {
		if def["type"] == "object" && def["additionalProperties"] == false && !shared[name] {
			inCatalog = append(inCatalog, name)
		}
	}

	var inCode []string
	for name := range detailsTypes {
		inCode = append(inCode, name)
	}

	assert.ElementsMatch(t, inCatalog, inCode, "details.json schemas and detailsTypes differ")

	for action, definition := range catalog {
		assert.Contains(t, detailsTypes, definition.detailsSchema, "action %s", action)
	}
}

// TestGoldenEvents checks that every stored-style event in testdata/events is still valid against the current
// catalog and still parses. The files stand for events already written, so from the first deploy they are never
// edited: a change to a details schema that breaks one isn't compatible, and needs a new schema name instead (see
// details.go). When a
// schema gains a field, add a new file next to the old one.
func TestGoldenEvents(t *testing.T) {
	paths, err := filepath.Glob("testdata/events/*.json")
	require.NoError(t, err)
	require.NotEmpty(t, paths)

	covered := map[string]bool{}

	for _, path := range paths {
		t.Run(filepath.Base(path), func(t *testing.T) {
			data, err := os.ReadFile(path)
			require.NoError(t, err)

			require.NoError(t, schemas.validate(data))

			event, err := ParseEvent(data)
			require.NoError(t, err)

			details, err := ParseDetails(event.DetailsSchema, event.Details)
			require.NoError(t, err)

			if detailsTypes[event.DetailsSchema] != nil {
				assert.NotNil(t, details)
			}

			covered[event.DetailsSchema] = true
		})
	}

	// Every schema with fields has at least one golden event.
	for name, newValue := range detailsTypes {
		if newValue != nil {
			assert.True(t, covered[name], "add a golden event for the %s details schema to testdata/events", name)
		}
	}
}

func TestParseDetails(t *testing.T) {
	details, err := ParseDetails(DetailsSchemaMembership, json.RawMessage(
		`{"member_type":"team","member_id":"t1","role_id":"r2","previous":{"role_id":"r1"}}`))
	require.NoError(t, err)
	assert.Equal(t, &MembershipDetails{MemberType: MemberTypeTeam, MemberID: "t1", RoleID: "r2", Previous: &RolePrevious{RoleID: "r1"}}, details)

	// A field the reader doesn't know is ignored, so a reader older than the event still parses it.
	_, err = ParseDetails(DetailsSchemaMembership, json.RawMessage(`{"member_type":"team","expires_at":"x"}`))
	require.NoError(t, err)

	details, err = ParseDetails(DetailsSchemaEmpty, json.RawMessage(`{}`))
	require.NoError(t, err)
	assert.Nil(t, details)

	_, err = ParseDetails("no.such_schema", json.RawMessage(`{}`))
	assert.ErrorIs(t, err, ErrUnknownDetailsSchema)
}
