package schema_test

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/api/graphql/schema"
)

// TestAuditEventEnumsMatchCatalog checks that the GraphQL enums for audit event fields list exactly the values the
// event catalog's envelope schema allows, in GraphQL's UPPER_SNAKE form, so a value added to the catalog can't be
// missing from the API. Audit actors use the shared ActorType enum, which must cover every catalog actor type.
func TestAuditEventEnumsMatchCatalog(t *testing.T) {
	data, err := os.ReadFile("../../../core/audit/schema/v1/event.json")
	require.NoError(t, err)

	var envelope struct {
		Properties struct {
			Outcome struct {
				Properties struct {
					Result struct{ Enum []string } `json:"result"`
					Reason struct{ Enum []string } `json:"reason"`
				} `json:"properties"`
			} `json:"outcome"`
		} `json:"properties"`
		Defs struct {
			TargetType struct{ Enum []string } `json:"target_type"`
			Actor      struct {
				Properties struct {
					Type struct{ Enum []string } `json:"type"`
					Auth struct {
						Properties struct {
							Method struct{ Enum []string } `json:"method"`
						} `json:"properties"`
					} `json:"auth"`
				} `json:"properties"`
			} `json:"actor"`
		} `json:"$defs"`
	}
	require.NoError(t, json.Unmarshal(data, &envelope))

	sdl, err := schema.String()
	require.NoError(t, err)

	expected := []struct {
		name   string
		values []string
	}{
		{"ActorType", envelope.Defs.Actor.Properties.Type.Enum},
		{"AuditEventAuthMethod", envelope.Defs.Actor.Properties.Auth.Properties.Method.Enum},
		{"AuditEventTargetType", envelope.Defs.TargetType.Enum},
		{"AuditEventOutcomeResult", envelope.Properties.Outcome.Properties.Result.Enum},
		{"AuditEventOutcomeReason", envelope.Properties.Outcome.Properties.Reason.Enum},
	}

	enumValues := func(name string) []string {
		block := regexp.MustCompile(`(?s)enum ` + name + ` \{(.*?)\}`).FindStringSubmatch(sdl)
		require.Len(t, block, 2, "enum %s not found", name)
		return strings.Fields(block[1])
	}

	for _, e := range expected {
		require.NotEmpty(t, e.values, e.name)
		assert.ElementsMatch(t, upperSnake(e.values), enumValues(e.name), e.name)
	}
}

func upperSnake(values []string) []string {
	upper := make([]string, len(values))
	for i, v := range values {
		upper[i] = strings.ToUpper(v)
	}
	return upper
}
