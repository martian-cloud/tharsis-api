package audit

import (
	"context"
	"crypto/sha256"
	"encoding/json"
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
			assert.Equal(t, DetailsSchemaMembershipUpdate, event.DetailsSchema)
			assert.Equal(t, rootGroupID, event.RootGroupID)
			assert.Equal(t, test.wantGroupID, event.GroupID)
			assert.Equal(t, test.namespacePath, event.NamespacePathSnapshot)
			assert.Equal(t, test.wantActor, event.Actor)
			assert.Equal(t, []Target{{Type: TargetTypeNamespaceMembership, ID: membershipID}}, event.Targets)
			assert.Equal(t, Outcome{Result: OutcomeResultSuccess}, event.Outcome)
			assert.Equal(t, "request-1", event.RequestID)
			assert.Equal(t, test.wantRequest, event.Request)
			assert.JSONEq(t, `{"member_type":"user","member_id":"`+memberUserID+`","previous_role_id":"`+ownerRoleID+`","role_id":"`+viewerRoleID+`"}`, string(event.Details))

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
			assert.Equal(t, []string{membershipID}, fields.TargetIDs)
			assert.True(t, occurredAt.Equal(fields.OccurredAt))

			// A user's IP and user agent are personal data and never appear in plaintext.
			if test.wantActor.Type == ActorTypeUser {
				assert.NotContains(t, string(eventBytes), "10.0.0.1")
				assert.NotContains(t, string(eventBytes), "tharsis-runner")
			}
		})
	}
}

func TestCreateAuditEventRejectsActivityMismatch(t *testing.T) {
	input := membershipUpdate("root/sub")
	input.activity = nil

	err := CreateAuditEvent(context.Background(), &db.Client{}, input)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "activity event")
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
			assert.Equal(t, []Target{{Type: TargetTypeServiceAccount, ID: serviceAccountID, Name: "deployer", GroupPath: "root/sub"}}, event.Targets)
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

// worstCaseDetails holds, for every catalog action, details with every field at its largest. Adding an action
// to the catalog without an entry here fails TestCatalogWorstCaseFits.
var worstCaseDetails = map[Action]any{
	ActionNamespaceMembershipUpdate: MembershipUpdateDetails{
		MemberType:     MemberTypeServiceAccount,
		MemberID:       strings.Repeat("x", 64),
		PreviousRoleID: strings.Repeat("x", 64),
		RoleID:         strings.Repeat("x", 64),
	},
	ActionServiceAccountLogin: ServiceAccountLoginDetails{
		Method:    ServiceAccountLoginMethodClientCredentials,
		Issuer:    strings.Repeat("x", 2048),
		ExpiresAt: strings.Repeat("x", 64),
	},
	ActionUserAdminModeActivate:   AdminModeDetails{ExpiresAt: strings.Repeat("x", 64)},
	ActionUserAdminModeDeactivate: struct{}{},
	ActionAuditLogRecovered: LogRecoveredDetails{
		LostStart: maxSafeInteger - 1,
		LostEnd:   maxSafeInteger,
	},
	ActionUserAuditPIIErase: UserAuditPIIEraseDetails{KID: worstCaseRecordID, ErasureRef: strings.Repeat("\x01", MaxErasureRefLength)},
}

// worstCaseRecordID is the longest record ID: record IDs are UUIDs, which the search columns store as such.
const worstCaseRecordID = "ffffffff-ffff-ffff-ffff-ffffffffffff"

// worstCaseTargets holds the largest target list each action writes.
var worstCaseTargets = map[Action][]Target{
	ActionNamespaceMembershipUpdate: {{Type: TargetTypeNamespaceMembership, ID: worstCaseRecordID}},
	ActionServiceAccountLogin: {{
		Type:      TargetTypeServiceAccount,
		ID:        worstCaseRecordID,
		Name:      strings.Repeat("x", 256),
		GroupPath: strings.Repeat("x", 1024),
	}},
	ActionUserAdminModeActivate:   {{Type: TargetTypeUser, ID: worstCaseRecordID}},
	ActionUserAdminModeDeactivate: {{Type: TargetTypeUser, ID: worstCaseRecordID}},
	ActionAuditLogRecovered:       {{Type: TargetTypeAuditLog, ID: worstCaseRecordID}},
	ActionUserAuditPIIErase:       {},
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
			details, ok := worstCaseDetails[action]
			require.True(t, ok, "add a worst case for %s to worstCaseDetails", action)

			targets, ok := worstCaseTargets[action]
			require.True(t, ok, "add a worst case for %s to worstCaseTargets", action)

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
			"details_schema": DetailsSchemaMembershipUpdate,
			"actor":          map[string]any{"type": "user", "id": callerUserID, "auth": map[string]any{"method": "user_session"}},
			"targets":        []any{map[string]any{"type": "namespace_membership", "id": membershipID}},
			"outcome":        map[string]any{"result": "success"},
			"details": map[string]any{
				"member_type": "user", "member_id": memberUserID, "previous_role_id": ownerRoleID, "role_id": viewerRoleID,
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
			wantErr: "membership.update",
		},
		{
			name:    "missing required details field",
			modify:  func(e map[string]any) { delete(e["details"].(map[string]any), "role_id") },
			wantErr: "membership.update",
		},
		{
			name:    "oversized ID in details",
			modify:  func(e map[string]any) { e["details"].(map[string]any)["role_id"] = strings.Repeat("x", 65) },
			wantErr: "membership.update",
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
