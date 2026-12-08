package audit

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models/types"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

// TestDetailsIDsAreAnnotated checks that every ID a details schema records says what it names, so a client can
// look the resource up, and that each named type is a model's.
func TestDetailsIDsAreAnnotated(t *testing.T) {
	// isID reports whether a shape is an ID or a list of IDs.
	var isID func(shape *detailsShape) bool
	isID = func(shape *detailsShape) bool {
		for depth := 0; shape != nil && depth < 8; depth++ {
			if shape.ref == "#/$defs/id" {
				return true
			}
			if shape.items != nil && isID(shape.items) {
				return true
			}
			if shape.ref == "" {
				return false
			}
			shape = detailsShapes.lookup(shape.ref)
		}
		return false
	}

	var check func(path string, shape *detailsShape)
	check = func(path string, shape *detailsShape) {
		for _, property := range shape.properties {
			name := path + "." + property.name
			if isID(property.shape) {
				annotated := property.shape.resource != "" || property.shape.opaque || property.shape.resourceFrom != ""
				assert.True(t, annotated, "%s is an ID: set x-resource to what it names, or to false", name)
				if property.shape.resource != "" {
					_, ok := types.ModelTypeForTRNType(trn.Type(property.shape.resource))
					assert.True(t, ok, "%s names %s, which isn't a model's TRN type", name, property.shape.resource)
				}
			}
			check(name, property.shape)
		}
		if shape.items != nil {
			check(path+"[]", shape.items)
		}
	}
	for name, shape := range detailsShapes.defs {
		check(name, shape)
	}
}

func TestDescribeDetails(t *testing.T) {
	t.Run("a membership update names its member by the member type, with its role as a change", func(t *testing.T) {
		described, err := DescribeDetails(DetailsSchemaMembership, json.RawMessage(
			`{"member_type":"service_account","member_id":"m-1","role_id":"r-2","previous":{"role_id":"r-1"}}`))
		require.NoError(t, err)

		assert.Equal(t, []DetailField{
			{Name: "member_type", Value: &DetailValue{Kind: DetailValueEnum, Text: "service_account"}},
			{Name: "member_id", Value: &DetailValue{Kind: DetailValueReference, Text: "m-1", ResourceType: trn.TypeServiceAccount}},
			{Name: "role_id", Value: &DetailValue{Kind: DetailValueReference, Text: "r-2", ResourceType: trn.TypeRole}},
		}, described.Fields)
		assert.Equal(t, []DetailChange{{
			Name:     "role_id",
			Previous: &DetailValue{Kind: DetailValueReference, Text: "r-1", ResourceType: trn.TypeRole},
			Current:  &DetailValue{Kind: DetailValueReference, Text: "r-2", ResourceType: trn.TypeRole},
			Summary:  true,
		}}, described.Changes)
	})

	t.Run("settings are typed in the schema's order, with an inherited one as null", func(t *testing.T) {
		described, err := DescribeDetails(DetailsSchemaWorkspaceUpdate, json.RawMessage(`{
			"output_visibility": null, "runner_tags": ["linux"], "max_job_duration_minutes": 60,
			"changed_fields": ["runner_tags"], "label_changes": {"removed": ["team"], "added": {"tier": "gold"}}
		}`))
		require.NoError(t, err)

		assert.Equal(t, []string{"runner_tags"}, described.ChangedFields)
		assert.Equal(t, []DetailField{
			{Name: "label_changes", Value: &DetailValue{Kind: DetailValueObject, Fields: []DetailField{
				{Name: "added", Value: &DetailValue{Kind: DetailValueObject, Fields: []DetailField{
					{Name: "tier", Value: &DetailValue{Kind: DetailValueString, Text: "gold"}},
				}}},
				{Name: "removed", Value: &DetailValue{Kind: DetailValueList, Items: []*DetailValue{{Kind: DetailValueString, Text: "team"}}}},
			}}},
			{Name: "max_job_duration_minutes", Value: &DetailValue{Kind: DetailValueInteger, Integer: 60}},
			{Name: "runner_tags", Value: &DetailValue{Kind: DetailValueList, Items: []*DetailValue{{Kind: DetailValueString, Text: "linux"}}}},
			{Name: "output_visibility"},
		}, described.Fields)
	})

	t.Run("a field with no previous value is still a change, as for a group that was a root", func(t *testing.T) {
		described, err := DescribeDetails(DetailsSchemaMove, json.RawMessage(`{"parent_path":"prod","parent_id":"g-1","previous":{}}`))
		require.NoError(t, err)
		assert.Equal(t, []DetailChange{
			{Name: "parent_path", Current: &DetailValue{Kind: DetailValueString, Text: "prod"}},
			{Name: "parent_id", Current: &DetailValue{Kind: DetailValueReference, Text: "g-1", ResourceType: trn.TypeGroup}},
		}, described.Changes)
	})

	t.Run("a list of IDs names the resources its property says", func(t *testing.T) {
		described, err := DescribeDetails(DetailsSchemaAccessRule, json.RawMessage(`{"allowed_team_ids":["t-1"]}`))
		require.NoError(t, err)
		assert.Equal(t, []*DetailValue{{Kind: DetailValueReference, Text: "t-1", ResourceType: trn.TypeTeam}}, described.Fields[0].Value.Items)
	})

	t.Run("a time is parsed, and an opaque ID is a string", func(t *testing.T) {
		described, err := DescribeDetails(DetailsSchemaMove, json.RawMessage(`{"migration_id":"m-1","previous":{}}`))
		require.NoError(t, err)
		assert.Equal(t, &DetailValue{Kind: DetailValueString, Text: "m-1"}, described.Fields[0].Value)

		described, err = DescribeDetails(DetailsSchemaExpiry, json.RawMessage(`{"expires_at":"2027-02-07T12:00:00.000000Z"}`))
		require.NoError(t, err)
		require.Equal(t, DetailValueTime, described.Fields[0].Value.Kind)
		assert.Equal(t, 2027, described.Fields[0].Value.Time.Year())
	})

	t.Run("details of a schema the catalog doesn't have are read by their JSON types", func(t *testing.T) {
		described, err := DescribeDetails("widget.update", json.RawMessage(`{"size":3,"enabled":true,"name":"w","previous":{"size":2}}`))
		require.NoError(t, err)
		assert.Equal(t, []DetailField{
			{Name: "enabled", Value: &DetailValue{Kind: DetailValueBoolean, Boolean: true}},
			{Name: "name", Value: &DetailValue{Kind: DetailValueString, Text: "w"}},
			{Name: "size", Value: &DetailValue{Kind: DetailValueInteger, Integer: 3}},
		}, described.Fields)
		assert.Equal(t, []DetailChange{{
			Name: "size", Previous: &DetailValue{Kind: DetailValueInteger, Integer: 2}, Current: &DetailValue{Kind: DetailValueInteger, Integer: 3},
		}}, described.Changes)
	})

	t.Run("every golden event's details describe", func(t *testing.T) {
		paths, err := filepath.Glob("testdata/events/*.json")
		require.NoError(t, err)
		for _, path := range paths {
			data, err := os.ReadFile(path)
			require.NoError(t, err)
			event, err := ParseEvent(data)
			require.NoError(t, err)
			_, err = DescribeDetails(event.DetailsSchema, event.Details)
			assert.NoError(t, err, path)
		}
	})
}
