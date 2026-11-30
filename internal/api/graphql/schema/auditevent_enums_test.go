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

// TestAuditEventEnumsMatchCatalog checks that the GraphQL enums for audit event and details fields list exactly
// the values the event catalog's JSON schemas allow, in GraphQL's UPPER_SNAKE form, so a value added to the catalog can't be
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

	detailsData, err := os.ReadFile("../../../core/audit/schema/v1/details.json")
	require.NoError(t, err)

	var details struct {
		Defs struct {
			MembershipUpdate struct {
				Properties struct {
					MemberType struct{ Enum []string } `json:"member_type"`
				} `json:"properties"`
			} `json:"membership.update"`
			ServiceAccountLogin struct {
				Properties struct {
					Method struct{ Enum []string } `json:"method"`
				} `json:"properties"`
			} `json:"service_account.login"`
		} `json:"$defs"`
	}
	require.NoError(t, json.Unmarshal(detailsData, &details))

	sdl, err := schema.String()
	require.NoError(t, err)

	expected := map[string][]string{
		"ActorType":                           envelope.Defs.Actor.Properties.Type.Enum,
		"AuditEventAuthMethod":                envelope.Defs.Actor.Properties.Auth.Properties.Method.Enum,
		"AuditEventTargetType":                envelope.Defs.TargetType.Enum,
		"AuditEventOutcomeResult":             envelope.Properties.Outcome.Properties.Result.Enum,
		"AuditEventOutcomeReason":             envelope.Properties.Outcome.Properties.Reason.Enum,
		"AuditEventMemberType":                details.Defs.MembershipUpdate.Properties.MemberType.Enum,
		"AuditEventServiceAccountLoginMethod": details.Defs.ServiceAccountLogin.Properties.Method.Enum,
	}

	for name, values := range expected {
		require.NotEmpty(t, values, name)

		block := regexp.MustCompile(`(?s)enum ` + name + ` \{(.*?)\}`).FindStringSubmatch(sdl)
		require.Len(t, block, 2, "enum %s not found", name)

		upper := make([]string, len(values))
		for i, v := range values {
			upper[i] = strings.ToUpper(v)
		}
		assert.ElementsMatch(t, upper, strings.Fields(block[1]), name)
	}
}
