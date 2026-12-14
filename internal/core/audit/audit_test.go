package audit

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

const (
	rootGroupID   = "11111111-1111-1111-1111-111111111111"
	subGroupID    = "22222222-2222-2222-2222-222222222222"
	workspaceID   = "33333333-3333-3333-3333-333333333333"
	membershipID  = "44444444-4444-4444-4444-444444444444"
	memberUserID  = "55555555-5555-5555-5555-555555555555"
	callerUserID  = "66666666-6666-6666-6666-666666666666"
	jobID         = "77777777-7777-7777-7777-777777777777"
	namespaceRow  = "88888888-8888-8888-8888-888888888888"
	ownerRoleID   = "99999999-9999-9999-9999-999999999999"
	viewerRoleID  = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
	userSessionID = "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"
)

func ptr[T any](v T) *T { return &v }

// lineage returns what GetNamespaceLineage returns for root/sub, plus root/sub/ws when withWorkspace is set.
func lineage(withWorkspace bool) []db.NamespaceRef {
	result := []db.NamespaceRef{
		{ID: "ns-root", Path: "root", GroupID: ptr(rootGroupID)},
		{ID: namespaceRow, Path: "root/sub", GroupID: ptr(subGroupID)},
	}
	if withWorkspace {
		result[1].ID = "ns-sub"
		result = append(result, db.NamespaceRef{ID: namespaceRow, Path: "root/sub/ws", WorkspaceID: ptr(workspaceID)})
	}
	return result
}

func membershipUpdate(namespacePath string) *CreateAuditEventInput {
	return NamespaceMembershipUpdate(
		&models.NamespaceMembership{
			Metadata:  models.ResourceMetadata{ID: membershipID},
			UserID:    ptr(memberUserID),
			Namespace: models.MembershipNamespace{Path: namespacePath},
		},
		&models.Role{Name: "owner", Metadata: models.ResourceMetadata{ID: ownerRoleID}},
		&models.Role{Name: "viewer", Metadata: models.ResourceMetadata{ID: viewerRoleID}},
	)
}

func TestCreateAuditEvent(t *testing.T) {
	userCaller := auth.NewUserCaller(&models.User{Metadata: models.ResourceMetadata{ID: callerUserID}, Username: "jane", Email: "jane@example.com"},
		nil, nil, nil, ptr(userSessionID))
	// A user actor's personal data, as canonical plaintext the sequencer encrypts.
	userPII := `{"email":"jane@example.com","ip":"10.0.0.1","user_agent":"tharsis-runner/1.0","username":"jane"}`
	jobCaller := &auth.JobCaller{Job: &models.Job{Metadata: models.ResourceMetadata{ID: jobID}}, JobTRN: "trn:job:root/sub/ws/" + jobID}

	tests := []struct {
		caller           auth.Caller
		wantRequest      *Request
		input            *CreateAuditEventInput
		wantPII          string
		name             string
		namespacePath    string
		wantErr          string
		wantErrCode      errors.CodeType
		wantActor        Actor
		wantGroupID      string
		wantLineageIDs   []string
		withWorkspace    bool
		namespaceMissing bool
		wantActivity     bool
	}{
		{
			name:           "user updates a group membership",
			caller:         userCaller,
			namespacePath:  "root/sub",
			wantActor:      Actor{Type: ActorTypeUser, ID: callerUserID, Auth: ActorAuth{Method: AuthMethodUserSession, TokenID: userSessionID}},
			wantGroupID:    subGroupID,
			wantLineageIDs: []string{rootGroupID, subGroupID},
			wantActivity:   true,
			wantPII:        userPII,
		},
		{
			name:           "workspace membership records the parent group and the workspace as the last lineage entry",
			caller:         userCaller,
			namespacePath:  "root/sub/ws",
			withWorkspace:  true,
			wantActor:      Actor{Type: ActorTypeUser, ID: callerUserID, Auth: ActorAuth{Method: AuthMethodUserSession, TokenID: userSessionID}},
			wantGroupID:    subGroupID,
			wantLineageIDs: []string{rootGroupID, subGroupID, workspaceID},
			wantActivity:   true,
			wantPII:        userPII,
		},
		{
			name:           "a job gets an audit event but no activity event, with its request metadata",
			caller:         jobCaller,
			namespacePath:  "root/sub",
			wantActor:      Actor{Type: ActorTypeJob, ID: jobID, TRNSnapshot: "trn:job:root/sub/ws/" + jobID, Auth: ActorAuth{Method: AuthMethodJobToken}},
			wantGroupID:    subGroupID,
			wantLineageIDs: []string{rootGroupID, subGroupID},
			wantRequest:    &Request{IP: "10.0.0.1", UserAgent: "tharsis-runner/1.0"},
		},
		{
			name:             "a namespace that doesn't exist fails the action",
			caller:           userCaller,
			namespacePath:    "root/sub",
			namespaceMissing: true,
			wantErr:          "not found",
			wantErrCode:      errors.ENotFound,
		},
		{
			name:          "a caller the catalog can't describe fails the action",
			caller:        &auth.MockCaller{},
			namespacePath: "root/sub",
			wantErr:       "unsupported caller type",
		},
		{
			name:          "details that don't match the catalog fail the action",
			caller:        userCaller,
			namespacePath: "root/sub",
			input: NamespaceMembershipUpdate(
				// A membership with no member gives an empty member_type, which the schema rejects.
				&models.NamespaceMembership{Metadata: models.ResourceMetadata{ID: membershipID}, Namespace: models.MembershipNamespace{Path: "root/sub"}},
				&models.Role{Metadata: models.ResourceMetadata{ID: ownerRoleID}},
				&models.Role{Metadata: models.ResourceMetadata{ID: viewerRoleID}},
			),
			wantErr: "membership.update",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx := auth.WithCaller(context.Background(), test.caller)
			ctx = auth.WithClientIP(ctx, "10.0.0.1")
			ctx = auth.WithUserAgent(ctx, "tharsis-runner/1.0")
			ctx = auth.WithRequestID(ctx, "request-1")

			mockNamespaces := db.NewMockNamespaces(t)
			mockOutbox := db.NewMockAuditEventOutbox(t)
			mockActivityEvents := db.NewMockActivityEvents(t)

			result := lineage(test.withWorkspace)
			if test.namespaceMissing {
				result = result[:1]
			}
			if _, ok := test.caller.(*auth.MockCaller); !ok {
				mockNamespaces.On("GetNamespaceLineage", mock.Anything, test.namespacePath).Return(result, nil)
			}

			var record *db.AuditOutboxEvent
			if test.wantErr == "" {
				mockOutbox.On("CreateOutboxEvent", mock.Anything, mock.Anything).
					Run(func(args mock.Arguments) { record = args.Get(1).(*db.AuditOutboxEvent) }).
					Return(&db.AuditOutboxEvent{}, nil)
			}

			if test.wantActivity {
				mockActivityEvents.On("CreateActivityEvent", mock.Anything, mock.MatchedBy(func(event *models.ActivityEvent) bool {
					// The activity side effect reuses the emitter's namespace lookup.
					return event.NamespaceID != nil && *event.NamespaceID == namespaceRow &&
						event.TargetType == models.TargetNamespaceMembership && event.TargetID == membershipID &&
						event.Action == models.ActionUpdate && event.UserID != nil && *event.UserID == callerUserID
				})).Return(&models.ActivityEvent{}, nil)
			}

			dbClient := &db.Client{
				Namespaces:       mockNamespaces,
				AuditEventOutbox: mockOutbox,
				ActivityEvents:   mockActivityEvents,
			}

			input := test.input
			if input == nil {
				input = membershipUpdate(test.namespacePath)
			}

			err := CreateAuditEvent(ctx, dbClient, input)
			if test.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), test.wantErr)
				if test.wantErrCode != "" {
					assert.Equal(t, test.wantErrCode, errors.ErrorCode(err))
				}
				return
			}
			require.NoError(t, err)
			require.NotNil(t, record)

			// The client IP is a search column for every actor, users included.
			assert.Equal(t, ptr("10.0.0.1"), record.ActorIP)

			// A user actor's personal data waits in the outbox row in plaintext, never in the payload; the
			// sequencer encrypts it into the event's envelope.
			if test.wantPII != "" {
				assert.Equal(t, test.wantPII, string(record.ActorPII))
				assert.NotContains(t, string(record.Payload), "jane")
				assert.NotContains(t, string(record.Payload), "actor_pii")
			} else {
				assert.Nil(t, record.ActorPII)
			}

			// The writer leaves the ID to the database layer: the payload is canonical and has no event_id.
			assert.Empty(t, record.EventID)
			canonical, err := canonicalize(record.Payload)
			require.NoError(t, err)
			assert.Equal(t, string(canonical), string(record.Payload))
			assert.NotContains(t, string(record.Payload), "event_id")

			// Sealing, as the sequencer does, gives the stored bytes and their hash.
			eventID := uuid.Must(uuid.NewV7()).String()
			eventBytes, eventHash, err := SealEvent(record.Payload, eventID, nil)
			require.NoError(t, err)
			hash := sha256.Sum256(eventBytes)
			assert.Equal(t, hash[:], eventHash)

			event, err := ParseEvent(eventBytes)
			require.NoError(t, err)
			assert.Equal(t, eventID, event.EventID)

			assert.Equal(t, SchemaVersion, event.SchemaVersion)
			assert.Equal(t, ActionNamespaceMembershipUpdate, event.Action)
			assert.Equal(t, DetailsSchemaMembership, event.DetailsSchema)
			assert.Equal(t, rootGroupID, event.RootGroupID)
			assert.Equal(t, test.wantGroupID, event.GroupID)
			assert.Equal(t, test.namespacePath, event.NamespacePathSnapshot)
			assert.Equal(t, test.wantActor, event.Actor)
			// The fixture's namespace has no group or workspace ID, so only the member joins the membership.
			assert.Equal(t, []Target{{Type: trn.TypeNamespaceMembership, ID: membershipID}, {Type: trn.TypeUser, ID: memberUserID}}, event.Targets)
			assert.Equal(t, Outcome{Result: OutcomeResultSuccess}, event.Outcome)
			assert.Equal(t, "request-1", event.RequestID)
			assert.Equal(t, test.wantRequest, event.Request)
			assert.JSONEq(t, `{"member_type":"user","member_id":"`+memberUserID+`","role_id":"`+viewerRoleID+`","previous":{"role_id":"`+ownerRoleID+`"}}`, string(event.Details))

			occurredAt, err := time.Parse(time.RFC3339Nano, event.OccurredAt)
			require.NoError(t, err)

			// The outbox row carries only what the sequencer can't derive from the event.
			assert.Equal(t, rootGroupID, *record.RootGroupID)
			assert.Equal(t, test.wantLineageIDs, record.LineageIDs)

			// The search columns the sequencer derives agree with the event.
			fields, err := SearchFields(eventBytes)
			require.NoError(t, err)
			assert.Equal(t, test.wantGroupID, *fields.GroupID)
			assert.Equal(t, string(ActionNamespaceMembershipUpdate), fields.Action)
			assert.Equal(t, test.wantActor.ID, *fields.ActorID)
			assert.Equal(t, string(test.wantActor.Type), fields.ActorType)
			assert.Equal(t, "success", fields.OutcomeResult)
			assert.Equal(t, "request-1", *fields.RequestID)
			assert.Equal(t, []string{membershipID, memberUserID}, fields.TargetIDs)
			assert.True(t, occurredAt.Equal(fields.OccurredAt))

			// A user's IP and user agent are personal data and never appear in plaintext.
			if test.wantActor.Type == ActorTypeUser {
				assert.NotContains(t, string(eventBytes), "10.0.0.1")
				assert.NotContains(t, string(eventBytes), "tharsis-runner")
			}
		})
	}
}

func TestCreateAuditEventRejectsMismatchedActivity(t *testing.T) {
	team := &models.Team{Metadata: models.ResourceMetadata{ID: callerUserID}}
	withActivity := func(input *CreateAuditEventInput) *CreateAuditEventInput {
		input.activity = &activityEvent{action: models.ActionUpdate, targetType: models.TargetTeam, targetID: callerUserID}
		return input
	}
	withoutActivity := func(input *CreateAuditEventInput) *CreateAuditEventInput {
		input.activity = nil
		return input
	}
	markedNoActivity := func(input *CreateAuditEventInput) *CreateAuditEventInput {
		input.noActivity = true
		return input
	}

	for name, input := range map[string]*CreateAuditEventInput{
		"an activity for an action that writes none": withActivity(UserAdminModeDeactivate(&models.User{Metadata: models.ResourceMetadata{ID: callerUserID}})),
		// A builder that drops its activity by mistake.
		"no activity for an action that writes one": withoutActivity(TeamCreate(team)),
		"an activity marked as having none":         markedNoActivity(TeamCreate(team)),
	} {
		t.Run(name, func(t *testing.T) {
			err := CreateAuditEvent(context.Background(), &db.Client{}, input)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "activity event")
		})
	}
}

func TestCreateAuditEventWithoutCallerIsInternal(t *testing.T) {
	err := CreateAuditEvent(context.Background(), &db.Client{}, TeamCreate(&models.Team{Metadata: models.ResourceMetadata{ID: callerUserID}}))
	assert.Equal(t, errors.EInternal, errors.ErrorCode(err))
	assert.ErrorContains(t, err, "has no caller")
}

func TestCreateAuditEventServiceAccountLogin(t *testing.T) {
	const serviceAccountID = "cccccccc-cccc-cccc-cccc-cccccccccccc"
	expiresAt := time.Date(2026, 11, 9, 12, 15, 0, 0, time.UTC)

	serviceAccount := &models.ServiceAccount{
		Metadata: models.ResourceMetadata{ID: serviceAccountID, TRN: "trn:service_account:root/sub/deployer"},
		Name:     "deployer",
	}

	tests := []struct {
		name        string
		method      ServiceAccountLoginMethod
		issuer      string
		wantAuth    AuthMethod
		wantDetails string
	}{
		{
			name:        "oidc federated login",
			method:      ServiceAccountLoginMethodOIDCFederated,
			issuer:      "https://gitlab.com",
			wantAuth:    AuthMethodOIDCToken,
			wantDetails: `{"method":"oidc_federated","issuer":"https://gitlab.com","expires_at":"2026-11-09T12:15:00.000000Z"}`,
		},
		{
			name:        "client credentials login",
			method:      ServiceAccountLoginMethodClientCredentials,
			wantAuth:    AuthMethodClientSecret,
			wantDetails: `{"method":"client_credentials","expires_at":"2026-11-09T12:15:00.000000Z"}`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			// A login has no caller: the actor is the service account the input names.
			ctx := auth.WithClientIP(context.Background(), "10.0.0.1")
			ctx = auth.WithUserAgent(ctx, "tharsis-cli/1.0")

			mockNamespaces := db.NewMockNamespaces(t)
			mockOutbox := db.NewMockAuditEventOutbox(t)

			mockNamespaces.On("GetNamespaceLineage", mock.Anything, "root/sub").Return(lineage(false), nil)

			var record *db.AuditOutboxEvent
			mockOutbox.On("CreateOutboxEvent", mock.Anything, mock.Anything).
				Run(func(args mock.Arguments) { record = args.Get(1).(*db.AuditOutboxEvent) }).
				Return(&db.AuditOutboxEvent{}, nil)

			dbClient := &db.Client{Namespaces: mockNamespaces, AuditEventOutbox: mockOutbox}

			require.NoError(t, CreateAuditEvent(ctx, dbClient, ServiceAccountLogin(serviceAccount, test.method, test.issuer, expiresAt)))
			require.NotNil(t, record)

			eventBytes, _, err := SealEvent(record.Payload, uuid.Must(uuid.NewV7()).String(), nil)
			require.NoError(t, err)
			event, err := ParseEvent(eventBytes)
			require.NoError(t, err)

			assert.Equal(t, ActionServiceAccountLogin, event.Action)
			assert.Equal(t, DetailsSchemaServiceAccountLogin, event.DetailsSchema)
			assert.Equal(t, Actor{
				Type:        ActorTypeServiceAccount,
				ID:          serviceAccountID,
				TRNSnapshot: "trn:service_account:root/sub/deployer",
				Auth:        ActorAuth{Method: test.wantAuth},
			}, event.Actor)
			assert.Equal(t, []Target{{Type: trn.TypeServiceAccount, ID: serviceAccountID, Name: "deployer", GroupPath: "root/sub"}}, event.Targets)
			assert.Equal(t, rootGroupID, event.RootGroupID)
			assert.Equal(t, subGroupID, event.GroupID)
			assert.Equal(t, "root/sub", event.NamespacePathSnapshot)
			assert.Equal(t, &Request{IP: "10.0.0.1", UserAgent: "tharsis-cli/1.0"}, event.Request)
			assert.JSONEq(t, test.wantDetails, string(event.Details))

			fields, err := SearchFields(eventBytes)
			require.NoError(t, err)
			assert.Equal(t, serviceAccountID, *fields.ActorID)
		})
	}
}

// worst returns s repeated to n runes.
func worst(s string, n int) string { return strings.Repeat(s, n) }

// worstList returns n distinct strings of length runes, each made by prefixing a counter to filler.
func worstList(n, length int, prefix, filler string) []string {
	list := make([]string, n)
	for i := range list {
		id := fmt.Sprintf("%s%d", prefix, i)
		list[i] = id + strings.Repeat(filler, length-len(id))
	}
	return list
}

// worstLabels returns the largest label map: the most labels, with the longest keys and values.
func worstPolicyScope() []PolicyScopeRule {
	scope := make([]PolicyScopeRule, MaxPolicyScopeRules)
	for i := range scope {
		scope[i] = PolicyScopeRule{Type: "managed_identity", Action: "exclude", Pattern: worst("\x01", 512)}
	}
	return scope
}

func worstLabels() map[string]string {
	labels := map[string]string{}
	for _, key := range worstList(10, 64, "k", "x") {
		labels[key] = worst("X", 255)
	}
	return labels
}

var (
	worstIDs = worstList(MaxAccessRulePrincipals, 64, "", "x")
	// worstManagedIdentityTrust sets every trust field, though an identity has only its type's.
	worstManagedIdentityTrust = ManagedIdentityTrust{
		Role:                             worst("\x01", 2048),
		ClientID:                         worst("\x01", 128),
		TenantID:                         worst("\x01", 128),
		ServiceAccountPath:               worst("\x01", 2048),
		UseServiceAccountForTerraformCLI: true,
		Audience:                         worst("\x01", 128),
	}
	worstFields = worstList(64, 64, "f", "x")
	worstSHA256 = worst("f", 64)
)

// worstRunManagedIdentities is a run's managed identity list at its largest.
var worstRunManagedIdentities = RunManagedIdentities{
	ManagedIdentityIDs:         worstIDs[:MaxRunManagedIdentities],
	ManagedIdentitiesTruncated: true,
}

// worstNamespaceSettings returns a group's or workspace's settings at their largest.
func worstNamespaceSettings() NamespaceSettings {
	tags := worstList(10, 64, "t", "x")
	return NamespaceSettings{
		RunnerTags:            &tags,
		DriftDetectionEnabled: new(true),
		ProviderMirrorEnabled: new(true),
		OutputVisibility:      new(string(models.OutputVisibilityDirectGroupAndSubgroups)),
	}
}

// worstWorkspaceSettings returns a workspace's settings at their largest.
func worstWorkspaceSettings() WorkspaceSettings {
	return WorkspaceSettings{
		NamespaceSettings:     worstNamespaceSettings(),
		TerraformVersion:      worst("x", 128),
		MaxJobDurationMinutes: new(int32(math.MaxInt32)),
		PreventDestroyPlan:    true,
	}
}

// worstCleanupRules returns a cleanup policy's rules at their largest. No kind sets every field, which only makes
// the case larger.
func worstCleanupRules() []CleanupRuleDetail {
	rules := make([]CleanupRuleDetail, 20)
	for i := range rules {
		rules[i] = CleanupRuleDetail{
			Strategy:        "protect",
			NameGlob:        worst("\x01", 50),
			SystemGlob:      worst("\x01", 50),
			VersionGlob:     worst("\x01", 50),
			DeleteAfterDays: maxSafeInteger,
			KeepMin:         maxSafeInteger,
			Speculative:     new(true),
			Assessment:      new(true),
			Statuses:        []string{"planned_and_finished", "errored", "canceled", "discarded"},
		}
	}
	return rules
}

// worstCaseDetails holds, for every details schema, details with every field at its largest. Adding a schema to
// the catalog without an entry here fails TestCatalogWorstCaseFits.
var worstCaseDetails = map[string]any{
	DetailsSchemaEmpty:         struct{}{},
	DetailsSchemaChangedFields: ChangedFieldsDetails{ChangedFields: worstFields},
	DetailsSchemaDelete:        DeleteDetails{Force: true, ClosedLogID: worst("x", 64), DeletedMembershipCount: maxSafeInteger},
	DetailsSchemaMove: MoveDetails{
		ParentPath:  worst("\x01", 1024),
		ParentID:    worst("x", 64),
		MigrationID: worst("x", 64),
		ApproverIDs: worstIDs[:16],
		Previous:    MovePrevious{ParentPath: worst("\x01", 1024), ParentID: worst("x", 64)},
	},
	DetailsSchemaGroupCreate: GroupCreateDetails{NamespaceSettings: worstNamespaceSettings()},
	DetailsSchemaGroupUpdate: GroupUpdateDetails{ChangedFields: worstFields, NamespaceSettings: worstNamespaceSettings()},
	DetailsSchemaWorkspaceCreate: WorkspaceCreateDetails{
		Labels:            worstLabels(),
		WorkspaceSettings: worstWorkspaceSettings(),
	},
	DetailsSchemaWorkspaceUpdate: WorkspaceUpdateDetails{
		ChangedFields:     worstFields,
		LabelChanges:      &LabelChanges{Added: worstLabels(), Updated: worstLabels(), Removed: worstList(10, 64, "k", "x")},
		WorkspaceSettings: worstWorkspaceSettings(),
	},
	DetailsSchemaRoleBinding: RoleBindingDetails{RoleID: worst("x", 64), Previous: &RolePrevious{RoleID: worst("x", 64)}},
	DetailsSchemaVCSLink: VCSLinkDetails{
		AutoSpeculativePlan: true,
		WebhookDisabled:     true,
		RepositoryPath:      worst("\x01", 512),
		Branch:              worst("\x01", 255),
		TagRegex:            worst("\x01", 30),
		GlobPatterns:        worstList(32, 30, "g", "\x01"),
		ModuleDirectory:     worst("\x01", 512),
	},
	DetailsSchemaVCSLinkUpdate: VCSLinkUpdateDetails{
		ChangedFields:  worstFields,
		RepositoryPath: worst("\x01", 512),
		Branch:         worst("\x01", 255),
	},
	DetailsSchemaStateVersionCreate: StateVersionCreateDetails{
		RunID:                  worst("x", 64),
		SHA256:                 worstSHA256,
		SizeBytes:              new(int64(maxSafeInteger)),
		Serial:                 new(int64(maxSafeInteger)),
		Lineage:                worst("x", 64),
		PreviousStateVersionID: worst("x", 64),
	},
	DetailsSchemaVariable:       VariableDetails{Category: "environment", Sensitive: true, HCL: true},
	DetailsSchemaVariableUpdate: VariableUpdateDetails{ChangedFields: worstFields, Sensitive: true},
	DetailsSchemaVariableSet: VariableSetDetails{
		Category:     "environment",
		CreatedCount: maxSafeInteger,
		UpdatedCount: maxSafeInteger,
		DeletedCount: maxSafeInteger,
	},
	DetailsSchemaRunCreate: RunCreateDetails{
		Speculative:            true,
		Destroy:                true,
		Assessment:             true,
		Refresh:                true,
		RefreshOnly:            true,
		AutoApply:              true,
		TargetAddressCount:     maxSafeInteger,
		TerraformVersion:       worst("x", 128),
		ConfigurationVersionID: worst("x", 64),
		ModuleSource:           worst("x", 1024),
		ModuleVersion:          worst("x", 128),
		ModuleDigest:           worst("f", 64),
	},
	DetailsSchemaRunApply: RunApplyDetails{
		RunManagedIdentities: worstRunManagedIdentities,
		ResourceAdditions:    maxSafeInteger,
		ResourceChanges:      maxSafeInteger,
		ResourceDestructions: maxSafeInteger,
		ResourceImports:      maxSafeInteger,
	},
	DetailsSchemaRunCancel:       RunCancelDetails{Force: true, RunStatus: worst("x", 64)},
	DetailsSchemaRunAutoApplySet: RunAutoApplySetDetails{Enabled: true, RunManagedIdentities: worstRunManagedIdentities, Previous: &RunAutoApplySetPrevious{Enabled: true}},
	DetailsSchemaRunNodeRetry:    RunNodeRetryDetails{NodePath: worst("\x01", 256), Previous: &StatusPrevious{Status: "soft_failed"}},
	DetailsSchemaRunGateDecision: RunGateDecisionDetails{
		GateType:           "module_attestation",
		PolicyCheckID:      worst("x", 64),
		Status:             "overridden",
		PolicyIDs:          worstIDs[:MaxRunGatePolicies],
		PolicyIDsTruncated: true,
	},
	DetailsSchemaJob:                   JobDetails{JobType: "apply"},
	DetailsSchemaManagedIdentityCreate: ManagedIdentityCreateDetails{Type: "kubernetes_federated", ManagedIdentityTrust: worstManagedIdentityTrust},
	DetailsSchemaManagedIdentityUpdate: ManagedIdentityUpdateDetails{
		ChangedFields:        worstFields,
		Type:                 "kubernetes_federated",
		ManagedIdentityTrust: worstManagedIdentityTrust,
	},
	DetailsSchemaAccessRule: AccessRuleDetails{
		Type:                     "eligible_principals",
		RunStage:                 "apply",
		AllowedUserIDs:           worstIDs,
		AllowedServiceAccountIDs: worstIDs,
		AllowedTeamIDs:           worstIDs,
		VerifyStateLineage:       true,
		PrincipalsTruncated:      true,
	},
	DetailsSchemaMembership: MembershipDetails{
		MemberType: MemberTypeServiceAccount,
		MemberID:   worst("x", 64),
		RoleID:     worst("x", 64),
		Previous:   &RolePrevious{RoleID: worst("x", 64)},
	},
	DetailsSchemaTeamMember: TeamMemberDetails{UserID: worst("x", 64), Maintainer: ptr(true), Previous: &TeamMemberPrevious{Maintainer: true}},
	DetailsSchemaRole:       RoleDetails{Permissions: worstPermissions},
	DetailsSchemaRoleUpdate: RoleUpdateDetails{
		ChangedFields:      worstFields,
		PermissionsAdded:   worstPermissions,
		PermissionsRemoved: worstPermissions,
	},
	DetailsSchemaServiceAccount: ServiceAccountDetails{
		OIDCTrustPolicyIssuers:   worstList(16, 2048, "https://", "x"),
		ClientCredentialsEnabled: true,
	},
	DetailsSchemaServiceAccountUpdate: ServiceAccountUpdateDetails{
		ChangedFields:          worstFields,
		OIDCTrustPolicyIssuers: worstList(16, 2048, "https://", "x"),
	},
	DetailsSchemaServiceAccountLogin: ServiceAccountLoginDetails{
		Method:    ServiceAccountLoginMethodClientCredentials,
		Issuer:    worst("x", 2048),
		ExpiresAt: worst("x", 64),
	},
	DetailsSchemaRunner:           RunnerDetails{Type: "shared", Disabled: true},
	DetailsSchemaVCSProvider:      VCSProviderDetails{Type: "github", URL: worst("x", 2048), AutoCreateWebhooks: true},
	DetailsSchemaGPGKey:           GPGKeyDetails{Fingerprint: worst("F", 64), GPGKeyID: worst("F", 16)},
	DetailsSchemaRegistryResource: RegistryResourceDetails{Private: true, AllowMutableVersions: true},
	DetailsSchemaRegistryResourceUpdate: RegistryResourceUpdateDetails{
		ChangedFields:        worstFields,
		Private:              true,
		AllowMutableVersions: ptr(true),
	},
	DetailsSchemaVersion: VersionDetails{
		Version:        worst("\x01", 128),
		SHA256:         worstSHA256,
		ManifestDigest: "sha256:" + worstSHA256,
		Protocols:      worstList(8, 16, "", "\x01"),
	},
	DetailsSchemaProviderPlatform: ProviderPlatformDetails{
		OS:       worst("x", 64),
		Arch:     worst("x", 64),
		SHA256:   worstSHA256,
		Filename: worst("\x01", 256),
	},
	DetailsSchemaUpload: UploadDetails{SHA256: worstSHA256, SizeBytes: ptr(int64(maxSafeInteger)), File: UploadFileSHASumsSignature},
	DetailsSchemaProviderMirror: ProviderMirrorDetails{
		RegistryHostname:  worst("x", 253),
		RegistryNamespace: worst("\x01", 128),
		Type:              worst("\x01", 128),
		Version:           worst("\x01", 128),
	},
	DetailsSchemaTerraformModuleCreate: TerraformModuleCreateDetails{Private: true, Labels: worstLabels()},
	DetailsSchemaTerraformModuleUpdate: TerraformModuleUpdateDetails{
		ChangedFields: worstFields,
		LabelChanges:  &LabelChanges{Added: worstLabels(), Updated: worstLabels(), Removed: worstList(10, 64, "k", "x")},
		Private:       true,
	},
	DetailsSchemaAttestation: AttestationDetails{
		PredicateType: worst("\x01", 512),
		Digests:       slices.Repeat([]string{worstSHA256}, 64),
	},
	DetailsSchemaPackageVersionUpdate: PackageVersionUpdateDetails{
		SHA256:    worstSHA256,
		SizeBytes: maxSafeInteger,
		Previous:  &PackageVersionUpdatePrevious{SHA256: worstSHA256, SizeBytes: maxSafeInteger},
	},
	DetailsSchemaFederatedRegistry: FederatedRegistryDetails{Hostname: worst("x", 253), Audience: worst("\x01", 64)},
	DetailsSchemaFederatedRegistryUpdate: FederatedRegistryUpdateDetails{
		ChangedFields: worstFields,
		Audience:      worst("\x01", 64),
		Hostname:      worst("x", 253),
		Previous:      &FederatedRegistryUpdatePrevious{Hostname: worst("x", 253)},
	},
	DetailsSchemaFederatedRegistryTokensIssue: FederatedRegistryTokensIssueDetails{
		FederatedRegistryIDs: worstList(256, 64, "", "x"),
		JobType:              "plan",
	},
	DetailsSchemaPolicy: PolicyDetails{
		Kind:                           "module_attestation",
		EnforcementLevel:               "soft_mandatory",
		SpeculativeRunEnforcementLevel: "hard_mandatory",
		Stage:                          "post_apply",
		PackageSource:                  worst("\x01", 512),
		PackageVersionConstraint:       worst("\x01", 128),
		PackageDigest:                  worst("\x01", 128),
		PredicateType:                  worst("\x01", 512),
		PublicKeySHA256:                worst("f", 64),
		VerifyStateLineage:             true,
		RequiredApprovals:              maxSafeInteger,
		AllowedUserIDs:                 worstIDs[:MaxPolicyApprovers],
		AllowedServiceAccountIDs:       worstIDs[:MaxPolicyApprovers],
		AllowedTeamIDs:                 worstIDs[:MaxPolicyApprovers],
		ApproversTruncated:             true,
		Scope:                          worstPolicyScope(),
		ScopeTruncated:                 true,
	},
	DetailsSchemaPolicyUpdate: PolicyUpdateDetails{
		ChangedFields: worstFields,
		PolicyDetails: PolicyDetails{
			Kind:                           "module_attestation",
			EnforcementLevel:               "soft_mandatory",
			SpeculativeRunEnforcementLevel: "hard_mandatory",
			Stage:                          "post_apply",
			PackageSource:                  worst("\x01", 512),
			PackageVersionConstraint:       worst("\x01", 128),
			PackageDigest:                  worst("\x01", 128),
			PredicateType:                  worst("\x01", 512),
			PublicKeySHA256:                worst("f", 64),
			VerifyStateLineage:             true,
			RequiredApprovals:              maxSafeInteger,
			AllowedUserIDs:                 worstIDs[:MaxPolicyApprovers],
			AllowedServiceAccountIDs:       worstIDs[:MaxPolicyApprovers],
			AllowedTeamIDs:                 worstIDs[:MaxPolicyApprovers],
			ApproversTruncated:             true,
			Scope:                          worstPolicyScope(),
			ScopeTruncated:                 true,
		},
	},
	DetailsSchemaCleanupPolicy:       CleanupPolicyDetails{Kind: "terraform_providers", Disabled: true, Rules: worstCleanupRules()},
	DetailsSchemaCleanupPolicyUpdate: CleanupPolicyUpdateDetails{ChangedFields: worstFields, Disabled: true, Rules: worstCleanupRules()},
	DetailsSchemaUserLogin: UserLoginDetails{
		Method:    UserLoginMethodOAuthCode,
		IDPIssuer: worst("x", 2048),
		ExpiresAt: worst("x", 64),
	},
	DetailsSchemaUserCreate:            UserCreateDetails{Source: UserCreateSourceIDPSignIn, Admin: true, PasswordSet: true},
	DetailsSchemaUserUpdate:            UserUpdateDetails{ChangedFields: worstFields, Active: true, Previous: &UserUpdatePrevious{Active: true}},
	DetailsSchemaUserAdminStatusUpdate: UserAdminStatusUpdateDetails{Admin: true, Previous: UserAdminStatusUpdatePrevious{Admin: true}},
	DetailsSchemaExpiry:                ExpiryDetails{TokenID: worst("\x01", 128), ExpiresAt: worst("x", 64)},
	DetailsSchemaResourceLimitUpdate: ResourceLimitUpdateDetails{
		LimitName: "R" + worst("x", 127),
		Value:     maxSafeInteger,
		Previous:  ResourceLimitUpdatePrevious{Value: maxSafeInteger},
	},
	DetailsSchemaSigningKeyStatusChange: SigningKeyStatusChangeDetails{
		KeyUsage:   "audit_checkpoint",
		Status:     "decommissioned",
		PubKeyID:   worst("\x01", 512),
		PluginType: worst("\x01", 64),
		Previous:   &StatusPrevious{Status: "decommissioning"},
	},
	DetailsSchemaAuditLogClosed: LogClosedDetails{Reason: LogClosedReasonTenantDeleted, MigrationID: worst("x", 64)},
	DetailsSchemaAuditLogRecovered: LogRecoveredDetails{
		LostStart: maxSafeInteger - 1,
		LostEnd:   maxSafeInteger,
	},
	DetailsSchemaUserAuditPIIErase:   UserAuditPIIEraseDetails{KID: worstCaseRecordID, ErasureRef: worst("\x01", MaxErasureRefLength)},
	DetailsSchemaUserAuditPIIDecrypt: UserAuditPIIDecryptDetails{EventID: worstCaseRecordID},
}

// worstPermissions is the longest permission list: distinct permissions of the longest length.
var worstPermissions = func() []string {
	permissions := make([]string, 128)
	for i := range permissions {
		permissions[i] = fmt.Sprintf("%s:%s", strings.Repeat("a", 31), strings.Repeat(string(rune('a'+i%26)), 4)+strings.Repeat("b", 28-i/26))
	}
	return permissions
}()

// worstCaseRecordID is the longest record ID: record IDs are UUIDs, which the search columns store as such.
const worstCaseRecordID = "ffffffff-ffff-ffff-ffff-ffffffffffff"

// worstCaseTargets holds the target types each action writes, primary first. Every target is built at its
// largest.
var worstCaseTargets = map[Action][]trn.Type{
	ActionGroupCreate:                       {trn.TypeGroup},
	ActionGroupUpdate:                       {trn.TypeGroup},
	ActionGroupDelete:                       {trn.TypeGroup},
	ActionGroupMigrate:                      {trn.TypeGroup},
	ActionGroupMigratedOut:                  {trn.TypeGroup},
	ActionGroupMigratedIn:                   {trn.TypeGroup},
	ActionWorkspaceCreate:                   {trn.TypeWorkspace},
	ActionWorkspaceUpdate:                   {trn.TypeWorkspace},
	ActionWorkspaceDelete:                   {trn.TypeWorkspace},
	ActionWorkspaceMigrate:                  {trn.TypeWorkspace},
	ActionWorkspaceLock:                     {trn.TypeWorkspace},
	ActionWorkspaceUnlock:                   {trn.TypeWorkspace},
	ActionWorkspaceDependencyLockFileDelete: {trn.TypeWorkspace},
	ActionWorkspaceRoleBindingCreate:        {trn.TypeWorkspaceRoleBinding, trn.TypeRole},
	ActionWorkspaceRoleBindingUpdate:        {trn.TypeWorkspaceRoleBinding, trn.TypeRole},
	ActionWorkspaceRoleBindingDelete:        {trn.TypeWorkspaceRoleBinding, trn.TypeRole},
	ActionWorkspaceVCSProviderLinkCreate:    {trn.TypeWorkspaceVCSProviderLink, trn.TypeVCSProvider},
	ActionWorkspaceVCSProviderLinkUpdate:    {trn.TypeWorkspaceVCSProviderLink},
	ActionWorkspaceVCSProviderLinkDelete:    {trn.TypeWorkspaceVCSProviderLink},
	ActionStateVersionCreate:                {trn.TypeStateVersion, trn.TypeRun},
	ActionConfigurationVersionUpload:        {trn.TypeConfigurationVersion},
	ActionVariableCreate:                    {trn.TypeVariable},
	ActionVariableUpdate:                    {trn.TypeVariable},
	ActionVariableDelete:                    {trn.TypeVariable},
	ActionVariableSet:                       {trn.TypeWorkspace},
	ActionRunCreate:                         {trn.TypeRun, trn.TypeWorkspace},
	ActionRunApply:                          {trn.TypeRun},
	ActionRunCancel:                         {trn.TypeRun},
	ActionRunDiscard:                        {trn.TypeRun},
	ActionRunUndiscard:                      {trn.TypeRun},
	ActionRunAutoApplySet:                   {trn.TypeRun},
	ActionRunNodeRetry:                      {trn.TypeRun},
	ActionRunGateApprove:                    {trn.TypeRunGate, trn.TypeRun},
	ActionRunGateReject:                     {trn.TypeRunGate, trn.TypeRun},
	ActionRunGateOverride:                   {trn.TypeRunGate, trn.TypeRun},
	ActionJobClaim:                          {trn.TypeJob, trn.TypeRun, trn.TypeRunner},
	ActionManagedIdentityCreate:             {trn.TypeManagedIdentity},
	ActionManagedIdentityUpdate:             {trn.TypeManagedIdentity},
	ActionManagedIdentityDelete:             {trn.TypeManagedIdentity},
	ActionManagedIdentityAliasCreate:        {trn.TypeManagedIdentity, trn.TypeManagedIdentity},
	ActionManagedIdentityAliasDelete:        {trn.TypeManagedIdentity},
	ActionManagedIdentityMove:               {trn.TypeManagedIdentity},
	ActionManagedIdentityAssign:             {trn.TypeManagedIdentity, trn.TypeWorkspace},
	ActionManagedIdentityUnassign:           {trn.TypeManagedIdentity, trn.TypeWorkspace},
	ActionManagedIdentityCredentialsIssue:   {trn.TypeManagedIdentity, trn.TypeJob, trn.TypeRun},
	ActionManagedIdentityAccessRuleCreate:   {trn.TypeManagedIdentityAccessRule, trn.TypeManagedIdentity},
	ActionManagedIdentityAccessRuleUpdate:   {trn.TypeManagedIdentityAccessRule},
	ActionManagedIdentityAccessRuleDelete:   {trn.TypeManagedIdentityAccessRule},

	ActionNamespaceMembershipCreate: {trn.TypeNamespaceMembership, trn.TypeWorkspace, trn.TypeServiceAccount},
	ActionNamespaceMembershipUpdate: {trn.TypeNamespaceMembership, trn.TypeWorkspace, trn.TypeServiceAccount},
	ActionNamespaceMembershipDelete: {trn.TypeNamespaceMembership, trn.TypeWorkspace, trn.TypeServiceAccount},
	ActionTeamCreate:                {trn.TypeTeam},
	ActionTeamUpdate:                {trn.TypeTeam},
	ActionTeamDelete:                {trn.TypeTeam},
	ActionTeamMemberAdd:             {trn.TypeTeam, trn.TypeUser},
	ActionTeamMemberUpdate:          {trn.TypeTeam, trn.TypeUser},
	ActionTeamMemberRemove:          {trn.TypeTeam, trn.TypeUser},
	ActionRoleCreate:                {trn.TypeRole},
	ActionRoleUpdate:                {trn.TypeRole},
	ActionRoleDelete:                {trn.TypeRole},

	ActionServiceAccountCreate:                 {trn.TypeServiceAccount},
	ActionServiceAccountUpdate:                 {trn.TypeServiceAccount},
	ActionServiceAccountDelete:                 {trn.TypeServiceAccount},
	ActionServiceAccountClientCredentialsReset: {trn.TypeServiceAccount},
	ActionServiceAccountLogin:                  {trn.TypeServiceAccount},
	ActionRunnerCreate:                         {trn.TypeRunner},
	ActionRunnerUpdate:                         {trn.TypeRunner},
	ActionRunnerDelete:                         {trn.TypeRunner},
	ActionRunnerServiceAccountAssign:           {trn.TypeRunner, trn.TypeServiceAccount},
	ActionRunnerServiceAccountUnassign:         {trn.TypeRunner, trn.TypeServiceAccount},
	ActionRunnerSessionCreate:                  {trn.TypeRunnerSession, trn.TypeRunner},

	ActionVCSProviderCreate:          {trn.TypeVCSProvider},
	ActionVCSProviderUpdate:          {trn.TypeVCSProvider},
	ActionVCSProviderDelete:          {trn.TypeVCSProvider},
	ActionVCSProviderOAuthTokenReset: {trn.TypeVCSProvider},
	ActionVCSProviderOAuthAuthorize:  {trn.TypeVCSProvider},
	ActionGPGKeyCreate:               {trn.TypeGPGKey},
	ActionGPGKeyDelete:               {trn.TypeGPGKey},

	ActionTerraformProviderCreate:               {trn.TypeTerraformProvider},
	ActionTerraformProviderUpdate:               {trn.TypeTerraformProvider},
	ActionTerraformProviderDelete:               {trn.TypeTerraformProvider},
	ActionTerraformProviderVersionCreate:        {trn.TypeTerraformProviderVersion, trn.TypeTerraformProvider},
	ActionTerraformProviderVersionUpload:        {trn.TypeTerraformProviderVersion, trn.TypeTerraformProvider, trn.TypeGPGKey},
	ActionTerraformProviderVersionDelete:        {trn.TypeTerraformProviderVersion, trn.TypeTerraformProvider},
	ActionTerraformProviderPlatformCreate:       {trn.TypeTerraformProviderPlatform, trn.TypeTerraformProviderVersion, trn.TypeTerraformProvider},
	ActionTerraformProviderPlatformUpload:       {trn.TypeTerraformProviderPlatform, trn.TypeTerraformProviderVersion, trn.TypeTerraformProvider},
	ActionTerraformProviderPlatformDelete:       {trn.TypeTerraformProviderPlatform, trn.TypeTerraformProviderVersion, trn.TypeTerraformProvider},
	ActionTerraformProviderVersionMirrorCreate:  {trn.TypeTerraformProviderVersionMirror},
	ActionTerraformProviderVersionMirrorDelete:  {trn.TypeTerraformProviderVersionMirror},
	ActionTerraformProviderPlatformMirrorCreate: {trn.TypeTerraformProviderPlatformMirror, trn.TypeTerraformProviderVersionMirror},
	ActionTerraformProviderPlatformMirrorDelete: {trn.TypeTerraformProviderPlatformMirror, trn.TypeTerraformProviderVersionMirror},
	ActionTerraformModuleCreate:                 {trn.TypeTerraformModule},
	ActionTerraformModuleUpdate:                 {trn.TypeTerraformModule},
	ActionTerraformModuleDelete:                 {trn.TypeTerraformModule},
	ActionTerraformModuleVersionCreate:          {trn.TypeTerraformModuleVersion, trn.TypeTerraformModule},
	ActionTerraformModuleVersionUpload:          {trn.TypeTerraformModuleVersion, trn.TypeTerraformModule},
	ActionTerraformModuleVersionDelete:          {trn.TypeTerraformModuleVersion, trn.TypeTerraformModule},
	ActionTerraformModuleAttestationCreate:      {trn.TypeTerraformModuleAttestation, trn.TypeTerraformModule},
	ActionTerraformModuleAttestationUpdate:      {trn.TypeTerraformModuleAttestation, trn.TypeTerraformModule},
	ActionTerraformModuleAttestationDelete:      {trn.TypeTerraformModuleAttestation, trn.TypeTerraformModule},
	ActionPackageCreate:                         {trn.TypePackage},
	ActionPackageUpdate:                         {trn.TypePackage},
	ActionPackageDelete:                         {trn.TypePackage},
	ActionPackageVersionCreate:                  {trn.TypePackageVersion, trn.TypePackage},
	ActionPackageVersionUpdate:                  {trn.TypePackageVersion, trn.TypePackage},
	ActionPackageVersionDelete:                  {trn.TypePackageVersion, trn.TypePackage},
	ActionFederatedRegistryCreate:               {trn.TypeFederatedRegistry},
	ActionFederatedRegistryUpdate:               {trn.TypeFederatedRegistry},
	ActionFederatedRegistryDelete:               {trn.TypeFederatedRegistry},
	ActionFederatedRegistryTokensIssue:          {trn.TypeJob, trn.TypeRun},

	ActionPolicyCreate:        {trn.TypePolicy},
	ActionPolicyUpdate:        {trn.TypePolicy},
	ActionPolicyDelete:        {trn.TypePolicy},
	ActionCleanupPolicyCreate: {trn.TypeCleanupPolicy},
	ActionCleanupPolicyUpdate: {trn.TypeCleanupPolicy},
	ActionCleanupPolicyDelete: {trn.TypeCleanupPolicy},

	ActionUserLogin:               {trn.TypeUser, trn.TypeUserSession},
	ActionUserLogout:              {trn.TypeUser, trn.TypeUserSession},
	ActionUserSessionRevoke:       {trn.TypeUserSession, trn.TypeUser},
	ActionUserAdminModeActivate:   {trn.TypeUser},
	ActionUserAdminModeDeactivate: {trn.TypeUser},
	ActionUserCreate:              {trn.TypeUser},
	ActionUserUpdate:              {trn.TypeUser},
	ActionUserDelete:              {trn.TypeUser},
	ActionUserAdminStatusUpdate:   {trn.TypeUser},
	ActionUserPasswordSet:         {trn.TypeUser},
	ActionSCIMTokenCreate:         {},

	ActionMaintenanceModeEnable:      {trn.TypeMaintenanceMode},
	ActionMaintenanceModeDisable:     {trn.TypeMaintenanceMode},
	ActionAnnouncementCreate:         {trn.TypeAnnouncement},
	ActionAnnouncementUpdate:         {trn.TypeAnnouncement},
	ActionAnnouncementDelete:         {trn.TypeAnnouncement},
	ActionResourceLimitUpdate:        {trn.TypeResourceLimit},
	ActionEmailSuppressionDelete:     {trn.TypeEmailSuppression},
	ActionAsymSigningKeyStatusChange: {trn.TypeAsymSigningKey},
	ActionAuditLogClosed:             {trn.TypeAuditLog},
	ActionAuditLogRecovered:          {trn.TypeAuditLog},
	ActionUserAuditPIIErase:          {},
	ActionUserAuditPIIDecrypt:        {trn.TypeUser},
}

// TestCatalogWorstCaseFits builds each action's largest possible event and checks that it validates and fits
// the size cap, so no valid write can fail on size.
func TestCatalogWorstCaseFits(t *testing.T) {
	id := strings.Repeat("x", 64)

	// The largest actor_pii envelope: every field at its bound, of control characters, which escape to six bytes
	// each. An event has an envelope or a request object, never both, but the worst case counts both.
	piiCtx := auth.WithClientIP(context.Background(), strings.Repeat("\x01", 2*maxRequestIPLength))
	piiCtx = auth.WithUserAgent(piiCtx, strings.Repeat("\x01", 2*maxRequestUserAgentLength))
	worstPII, err := actorPIIPlaintext(piiCtx, auth.NewUserCaller(&models.User{
		Username: strings.Repeat("\x01", 2*maxPIIUsernameLength),
		Email:    strings.Repeat("\x01", 2*maxPIIEmailLength),
	}, nil, nil, nil, nil))
	require.NoError(t, err)
	piiKey, err := newPIIKey(worstCaseRecordID, worstCaseRecordID, make([]byte, piiKeySize))
	require.NoError(t, err)

	for _, action := range Actions() {
		t.Run(string(action), func(t *testing.T) {
			details, ok := worstCaseDetails[catalog[action].detailsSchema]
			require.True(t, ok, "add a worst case for %s to worstCaseDetails", catalog[action].detailsSchema)

			targetTypes, ok := worstCaseTargets[action]
			require.True(t, ok, "add the targets of %s to worstCaseTargets", action)

			targets := []Target{}
			for _, targetType := range targetTypes {
				targets = append(targets, Target{
					Type:      targetType,
					ID:        worstCaseRecordID,
					Name:      worst("\x01", 256),
					GroupPath: worst("\x01", 1024),
				})
			}

			detailsBytes, err := json.Marshal(details)
			require.NoError(t, err)

			event := &Event{
				SchemaVersion:         SchemaVersion,
				OccurredAt:            time.Now().UTC().Format(occurredAtLayout),
				RootGroupID:           id,
				GroupID:               worstCaseRecordID,
				NamespacePathSnapshot: strings.Repeat("x", 1024),
				Action:                action,
				DetailsSchema:         catalog[action].detailsSchema,
				Actor: Actor{
					Type:        ActorTypeServiceAccount,
					ID:          worstCaseRecordID,
					TRNSnapshot: strings.Repeat("x", 1152),
					Auth:        ActorAuth{Method: AuthMethodServiceAccountToken, TokenID: strings.Repeat("x", 128)},
				},
				Targets:   targets,
				Outcome:   Outcome{Result: OutcomeResultSuccess},
				RequestID: strings.Repeat("x", 128),
				// Control characters escape to six bytes each.
				Request: &Request{IP: strings.Repeat("x", 64), UserAgent: strings.Repeat("\x01", 512)},
				Details: detailsBytes,
			}

			payload, err := encodePayload(event, worstPII)
			require.NoError(t, err)

			eventID := uuid.Must(uuid.NewV7()).String()
			eventBytes, _, err := SealEvent(payload, eventID, piiKey.Seal(eventID, worstPII))
			require.NoError(t, err)
			assert.LessOrEqual(t, len(eventBytes), MaxEventSize)
			require.NoError(t, schemas.validate(eventBytes), "the worst-case envelope must fit the schema's bounds")
		})
	}
}

func TestSchemaValidation(t *testing.T) {
	valid := func() map[string]any {
		return map[string]any{
			"event_id":       uuid.NewString(),
			"schema_version": SchemaVersion,
			"occurred_at":    "2026-11-05T12:00:00.000000Z",
			"root_group_id":  rootGroupID,
			"action":         string(ActionNamespaceMembershipUpdate),
			"details_schema": DetailsSchemaMembership,
			"actor":          map[string]any{"type": "user", "id": callerUserID, "auth": map[string]any{"method": "user_session"}},
			"targets":        []any{map[string]any{"type": "namespace_membership", "id": membershipID}},
			"outcome":        map[string]any{"result": "success"},
			"details": map[string]any{
				"member_type": "user", "member_id": memberUserID, "role_id": viewerRoleID,
				"previous": map[string]any{"role_id": ownerRoleID},
			},
		}
	}

	tests := []struct {
		modify  func(event map[string]any)
		name    string
		wantErr string
	}{
		{name: "valid event", modify: func(map[string]any) {}},
		{
			name:   "system-log event has no root group",
			modify: func(e map[string]any) { delete(e, "root_group_id") },
		},
		{
			name:    "unknown envelope field",
			modify:  func(e map[string]any) { e["email"] = "someone@example.com" },
			wantErr: "envelope",
		},
		{
			name:    "wrong schema version",
			modify:  func(e map[string]any) { e["schema_version"] = 2 },
			wantErr: "envelope",
		},
		{
			name:    "unknown target type",
			modify:  func(e map[string]any) { e["targets"] = []any{map[string]any{"type": "nope", "id": "x"}} },
			wantErr: "envelope",
		},
		{
			name: "service account actor with a TRN snapshot and target with a group path",
			modify: func(e map[string]any) {
				e["actor"] = map[string]any{"type": "service_account", "id": callerUserID, "trn_snapshot": "trn:service_account:root/sa",
					"auth": map[string]any{"method": "service_account_token"}}
				e["targets"] = []any{map[string]any{"type": "service_account", "id": callerUserID, "name": "sa", "group_path": "root"}}
			},
		},
		{
			name: "user actor with a TRN snapshot",
			modify: func(e map[string]any) {
				e["actor"].(map[string]any)["trn_snapshot"] = "trn:user:jane"
			},
			wantErr: "envelope",
		},
		{
			name: "oversized TRN snapshot",
			modify: func(e map[string]any) {
				e["actor"] = map[string]any{"type": "job", "id": jobID, "trn_snapshot": strings.Repeat("x", 1153),
					"auth": map[string]any{"method": "job_token"}}
			},
			wantErr: "envelope",
		},
		{
			name: "oversized target group path",
			modify: func(e map[string]any) {
				e["targets"] = []any{map[string]any{"type": "service_account", "id": callerUserID, "group_path": strings.Repeat("x", 1025)}}
			},
			wantErr: "envelope",
		},
		{
			name:    "missing actor auth",
			modify:  func(e map[string]any) { e["actor"] = map[string]any{"type": "user", "id": callerUserID} },
			wantErr: "envelope",
		},
		{
			name:   "system actor without auth",
			modify: func(e map[string]any) { e["actor"] = map[string]any{"type": "system"} },
		},
		{
			name: "system actor with auth",
			modify: func(e map[string]any) {
				e["actor"] = map[string]any{"type": "system", "auth": map[string]any{"method": "user_session"}}
			},
			wantErr: "envelope",
		},
		{
			name:    "missing details schema",
			modify:  func(e map[string]any) { delete(e, "details_schema") },
			wantErr: "envelope",
		},
		{
			name:    "unknown details schema",
			modify:  func(e map[string]any) { e["details_schema"] = "no.such_schema" },
			wantErr: "unknown details schema",
		},
		{
			name:    "details validated against the schema the event names",
			modify:  func(e map[string]any) { e["details_schema"] = DetailsSchemaEmpty },
			wantErr: "empty",
		},
		{
			name: "unknown details field",
			modify: func(e map[string]any) {
				e["details"].(map[string]any)["display_name"] = "Someone"
			},
			wantErr: `"membership" schema`,
		},
		{
			name:    "missing required details field",
			modify:  func(e map[string]any) { delete(e["details"].(map[string]any), "member_id") },
			wantErr: `"membership" schema`,
		},
		{
			name: "missing required previous field",
			modify: func(e map[string]any) {
				delete(e["details"].(map[string]any)["previous"].(map[string]any), "role_id")
			},
			wantErr: `"membership" schema`,
		},
		{
			name:    "oversized ID in details",
			modify:  func(e map[string]any) { e["details"].(map[string]any)["role_id"] = strings.Repeat("x", 65) },
			wantErr: `"membership" schema`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			event := valid()
			test.modify(event)

			data, err := json.Marshal(event)
			require.NoError(t, err)

			err = schemas.validate(data)
			if test.wantErr == "" {
				assert.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), test.wantErr)
		})
	}

}

func TestSealEvent(t *testing.T) {
	payload := []byte(`{"action":"namespace_membership.update","b":[1,"\u003c"],"a":{"y":true,"x":null}}`)
	eventID := "01a1ae20-7650-7153-8761-19c7b5e7445a"

	eventBytes, eventHash, err := SealEvent(payload, eventID, nil)
	require.NoError(t, err)

	// The ID is added and the result is canonical.
	assert.Equal(t, `{"a":{"x":null,"y":true},"action":"namespace_membership.update","b":[1,"<"],"event_id":"`+eventID+`"}`, string(eventBytes))
	hash := sha256.Sum256(eventBytes)
	assert.Equal(t, hash[:], eventHash)

	// Deterministic, so restore recovery can recompute a restored row's hash from its payload and ID.
	again, againHash, err := SealEvent(payload, eventID, nil)
	require.NoError(t, err)
	assert.Equal(t, eventBytes, again)
	assert.Equal(t, eventHash, againHash)

	// Fields the sealing code doesn't know are kept, so an older instance sequencing a newer event can't drop them.
	withUnknown, _, err := SealEvent([]byte(`{"future_field":{"n":1}}`), eventID, nil)
	require.NoError(t, err)
	assert.Contains(t, string(withUnknown), `"future_field":{"n":1}`)

	for name, bad := range map[string][]byte{
		"invalid json":      []byte(`{`),
		"not an object":     []byte(`[]`),
		"already has an ID": []byte(`{"event_id":"x"}`),
		"non-integer":       []byte(`{"n":1.5}`),
	} {
		_, _, err = SealEvent(bad, eventID, nil)
		assert.Error(t, err, name)
	}

	_, _, err = SealEvent(payload, "", nil)
	assert.Error(t, err)
}
