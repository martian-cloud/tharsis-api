package audit_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit/audittest"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

const (
	policyTestUserID   = "0193a1b2-0000-7000-8000-0000000003a1"
	policyTestGroupID  = "0193a1b2-0000-7000-8000-0000000003a2"
	policyTestPolicyID = "0193a1b2-0000-7000-8000-0000000003a3"
	policyTestDigest   = "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"
)

// policyTestActivity is the activity event a test expects, with its payload as JSON ("" for none).
type policyTestActivity struct {
	action        models.ActivityEventAction
	targetType    models.ActivityEventTargetType
	targetID      string
	namespacePath string
	payload       string
}

type policyTestCase struct {
	input     *audit.CreateAuditEventInput
	expect    *policyTestActivity
	name      string
	action    audit.Action
	namespace string
	details   string
	targets   []audit.Target
}

// policyTestRun writes the test's input as a user and as the system, and checks the event and that only the user
// writes the activity event. The cleanup policy tests use it too.
func policyTestRun(t *testing.T, test policyTestCase) {
	t.Helper()

	callers := map[string]auth.Caller{
		"user": auth.NewUserCaller(&models.User{Metadata: models.ResourceMetadata{ID: policyTestUserID}, Username: "jane"},
			nil, nil, nil, nil),
		"system": &auth.SystemCaller{},
	}

	for callerName, caller := range callers {
		t.Run(callerName, func(t *testing.T) {
			dbClient := db.Client{}
			recorder := audittest.Stub(t, &dbClient)

			require.NoError(t, audit.CreateAuditEvent(auth.WithCaller(context.Background(), caller), &dbClient, test.input))

			require.Equal(t, []audit.Action{test.action}, recorder.Actions())
			event := recorder.Event(test.action)
			assert.Equal(t, test.namespace, event.NamespacePathSnapshot)
			assert.Equal(t, audittest.GroupID(strings.Split(test.namespace, "/")[0]), event.RootGroupID)
			assert.Equal(t, test.targets, event.Targets)
			assert.JSONEq(t, test.details, string(event.Details))

			activityEvents := recorder.ActivityEvents()
			if callerName == "system" {
				assert.Empty(t, activityEvents)
				return
			}

			require.Len(t, activityEvents, 1)
			activity := activityEvents[0]
			assert.Equal(t, test.expect.action, activity.Action)
			assert.Equal(t, test.expect.targetType, activity.TargetType)
			assert.Equal(t, test.expect.targetID, activity.TargetID)
			require.NotNil(t, activity.NamespacePath)
			assert.Equal(t, test.expect.namespacePath, *activity.NamespacePath)
			assert.Equal(t, policyTestUserID, *activity.UserID)
			if test.expect.payload == "" {
				assert.Nil(t, activity.Payload)
			} else {
				assert.JSONEq(t, test.expect.payload, string(activity.Payload))
			}
		})
	}
}

func policyTestOPAPolicy() *models.Policy {
	digest := policyTestDigest
	return &models.Policy{
		Metadata: models.ResourceMetadata{ID: policyTestPolicyID},
		GroupID:  policyTestGroupID,
		Name:     "deny-public-buckets",
		Kind:     models.PolicyKindOPA,
		OPAData: &models.OPAPolicyData{
			PackageSource:                  "acme/policies/base",
			PackageDigest:                  &digest,
			EnforcementLevel:               models.PolicyEnforcementHardMandatory,
			SpeculativeRunEnforcementLevel: models.PolicyEnforcementAdvisory,
			Stage:                          models.RunTaskStageNamePostPlan,
		},
	}
}

func policyTestAttestationPolicy(predicateType string) *models.Policy {
	return &models.Policy{
		Metadata: models.ResourceMetadata{ID: policyTestPolicyID},
		GroupID:  policyTestGroupID,
		Name:     "signed-modules",
		Kind:     models.PolicyKindModuleAttestation,
		ModuleAttestationData: &models.ModuleAttestationPolicyData{
			PublicKey:                      "-----BEGIN PUBLIC KEY-----",
			PredicateType:                  &predicateType,
			VerifyStateLineage:             true,
			EnforcementLevel:               models.PolicyEnforcementSoftMandatory,
			SpeculativeRunEnforcementLevel: models.PolicyEnforcementHardMandatory,
			Stage:                          models.RunTaskStageNamePrePlan,
		},
	}
}

func TestPolicyConstructors(t *testing.T) {
	opaTarget := audit.Target{Type: trn.TypePolicy, ID: policyTestPolicyID, Name: "deny-public-buckets", GroupPath: "acme/team"}
	attestationTarget := audit.Target{Type: trn.TypePolicy, ID: policyTestPolicyID, Name: "signed-modules", GroupPath: "acme/team"}
	created := &policyTestActivity{
		action: models.ActionCreate, targetType: models.TargetPolicy, targetID: policyTestPolicyID, namespacePath: "acme/team",
	}
	updated := &policyTestActivity{
		action: models.ActionUpdate, targetType: models.TargetPolicy, targetID: policyTestPolicyID, namespacePath: "acme/team",
	}

	// An update that changes every field the service writes.
	opaChanged := policyTestOPAPolicy()
	opaChanged.Description = new("now described")
	opaChanged.Scope = []*models.ScopeRule{
		{Type: models.ScopeRuleTypeWorkspace, Action: models.ScopeRuleActionInclude, Pattern: "acme/*"},
	}
	opaChanged.RequiredApprovals = 1
	opaChanged.AllowedUserIDs = []string{policyTestUserID}
	opaChanged.AllowedServiceAccountIDs = []string{policyTestGroupID}
	opaChanged.AllowedTeamIDs = []string{policyTestGroupID}
	opaChanged.OPAData.PackageSource = "acme/policies/strict"
	opaChanged.OPAData.PackageVersionConstraint = new(">= 1.0.0")
	opaChanged.OPAData.PackageDigest = nil
	opaChanged.OPAData.EnforcementLevel = models.PolicyEnforcementSoftMandatory
	opaChanged.OPAData.SpeculativeRunEnforcementLevel = models.PolicyEnforcementHardMandatory
	opaChanged.OPAData.Stage = models.RunTaskStageNamePreApply

	attestationChanged := policyTestAttestationPolicy("https://slsa.dev/provenance/v1")
	attestationChanged.ModuleAttestationData.PublicKey = "-----BEGIN PUBLIC KEY----- rotated"
	attestationChanged.ModuleAttestationData.VerifyStateLineage = false

	// More approvers and scope rules than an event records.
	manyApprovers := policyTestOPAPolicy()
	manyApprovers.OPAData.EnforcementLevel = models.PolicyEnforcementSoftMandatory
	manyApprovers.RequiredApprovals = 2
	manyApprovers.AllowedUserIDs = policyTestIDs(audit.MaxPolicyApprovers + 1)
	for range audit.MaxPolicyScopeRules + 1 {
		manyApprovers.Scope = append(manyApprovers.Scope,
			&models.ScopeRule{Type: models.ScopeRuleTypeGroup, Action: models.ScopeRuleActionExclude, Pattern: "acme/*"})
	}
	scope := []map[string]string{}
	for range audit.MaxPolicyScopeRules {
		scope = append(scope, map[string]string{"type": "group", "action": "exclude", "pattern": "acme/*"})
	}
	manyApproversDetails, err := json.Marshal(map[string]any{
		"kind": "opa", "enforcement_level": "soft_mandatory", "speculative_run_enforcement_level": "advisory",
		"stage": "post_plan", "package_source": "acme/policies/base", "package_digest": policyTestDigest,
		"required_approvals": 2, "allowed_user_ids": policyTestIDs(audit.MaxPolicyApprovers), "approvers_truncated": true,
		"scope": scope, "scope_truncated": true,
	})
	require.NoError(t, err)

	tests := []policyTestCase{
		{
			name:      "policy.create for an OPA policy",
			input:     audit.PolicyCreate(policyTestOPAPolicy(), "acme/team"),
			action:    audit.ActionPolicyCreate,
			namespace: "acme/team",
			targets:   []audit.Target{opaTarget},
			details: `{"kind":"opa","enforcement_level":"hard_mandatory","speculative_run_enforcement_level":"advisory",
				"stage":"post_plan","package_source":"acme/policies/base","package_digest":"` + policyTestDigest + `"}`,
			expect: created,
		},
		{
			name:      "policy.create for a module attestation policy",
			input:     audit.PolicyCreate(policyTestAttestationPolicy("https://slsa.dev/provenance/v1"), "acme/team"),
			action:    audit.ActionPolicyCreate,
			namespace: "acme/team",
			targets:   []audit.Target{attestationTarget},
			details: `{"kind":"module_attestation","enforcement_level":"soft_mandatory",
				"speculative_run_enforcement_level":"hard_mandatory","stage":"pre_plan",
				"predicate_type":"https://slsa.dev/provenance/v1","verify_state_lineage":true,
				"public_key_sha256":"` + policyTestKeyDigest("-----BEGIN PUBLIC KEY-----") + `"}`,
			expect: created,
		},
		{
			// The model allows a longer predicate type than the schema; it's left out rather than failing the create.
			name:      "policy.create leaves out an over-long predicate type",
			input:     audit.PolicyCreate(policyTestAttestationPolicy("https://example.com/"+strings.Repeat("p", 500)), "acme/team"),
			action:    audit.ActionPolicyCreate,
			namespace: "acme/team",
			targets:   []audit.Target{attestationTarget},
			details: `{"kind":"module_attestation","enforcement_level":"soft_mandatory",
				"speculative_run_enforcement_level":"hard_mandatory","stage":"pre_plan","verify_state_lineage":true,
				"public_key_sha256":"` + policyTestKeyDigest("-----BEGIN PUBLIC KEY-----") + `"}`,
			expect: created,
		},
		{
			name:      "policy.update with no change",
			input:     audit.PolicyUpdate(policyTestOPAPolicy(), policyTestOPAPolicy(), "acme/team"),
			action:    audit.ActionPolicyUpdate,
			namespace: "acme/team",
			targets:   []audit.Target{opaTarget},
			details: `{"changed_fields":[],"kind":"opa","enforcement_level":"hard_mandatory",
				"speculative_run_enforcement_level":"advisory","stage":"post_plan","package_source":"acme/policies/base",
				"package_digest":"` + policyTestDigest + `"}`,
			expect: updated,
		},
		{
			name:      "policy.update of every OPA field",
			input:     audit.PolicyUpdate(policyTestOPAPolicy(), opaChanged, "acme/team"),
			action:    audit.ActionPolicyUpdate,
			namespace: "acme/team",
			targets:   []audit.Target{opaTarget},
			details: `{"changed_fields":["description","scope","required_approvals","allowed_user_ids",
				"allowed_service_account_ids","allowed_team_ids","package_source","package_version_constraint",
				"package_digest","enforcement_level","speculative_run_enforcement_level","stage"],
				"kind":"opa","enforcement_level":"soft_mandatory","speculative_run_enforcement_level":"hard_mandatory",
				"stage":"pre_apply","package_source":"acme/policies/strict","package_version_constraint":">= 1.0.0",
				"required_approvals":1,"allowed_user_ids":["` + policyTestUserID + `"],
				"allowed_service_account_ids":["` + policyTestGroupID + `"],"allowed_team_ids":["` + policyTestGroupID + `"],
				"scope":[{"type":"workspace","action":"include","pattern":"acme/*"}]}`,
			expect: updated,
		},
		{
			name: "policy.update of module attestation fields",
			input: audit.PolicyUpdate(policyTestAttestationPolicy("https://slsa.dev/provenance/v0.2"),
				attestationChanged, "acme/team"),
			action:    audit.ActionPolicyUpdate,
			namespace: "acme/team",
			targets:   []audit.Target{attestationTarget},
			details: `{"changed_fields":["public_key","predicate_type","verify_state_lineage"],
				"kind":"module_attestation","enforcement_level":"soft_mandatory",
				"speculative_run_enforcement_level":"hard_mandatory","stage":"pre_plan",
				"predicate_type":"https://slsa.dev/provenance/v1",
				"public_key_sha256":"` + policyTestKeyDigest("-----BEGIN PUBLIC KEY----- rotated") + `"}`,
			expect: updated,
		},
		{
			name:      "policy.create caps its approver lists and scope",
			input:     audit.PolicyCreate(manyApprovers, "acme/team"),
			action:    audit.ActionPolicyCreate,
			namespace: "acme/team",
			targets:   []audit.Target{opaTarget},
			details:   string(manyApproversDetails),
			expect:    created,
		},
		{
			name:      "policy.delete",
			input:     audit.PolicyDelete(policyTestOPAPolicy(), "acme/team"),
			action:    audit.ActionPolicyDelete,
			namespace: "acme/team",
			targets:   []audit.Target{opaTarget},
			details:   `{}`,
			expect: &policyTestActivity{
				action: models.ActionDeleteChildResource, targetType: models.TargetGroup, targetID: policyTestGroupID,
				namespacePath: "acme/team",
				payload:       `{"name":"deny-public-buckets","id":"` + policyTestPolicyID + `","type":"POLICY"}`,
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			policyTestRun(t, test)
		})
	}
}

// policyTestKeyDigest is the public_key_sha256 an event records for key.
func policyTestKeyDigest(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

// policyTestIDs returns n distinct UUIDs.
func policyTestIDs(n int) []string {
	ids := make([]string, n)
	for i := range ids {
		ids[i] = fmt.Sprintf("0193a1b2-0000-7000-8000-%012d", i)
	}
	return ids
}
