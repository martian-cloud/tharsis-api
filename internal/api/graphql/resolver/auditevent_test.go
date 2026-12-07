package resolver

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/aws/smithy-go/ptr"
	graphql "github.com/graph-gophers/graphql-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/gid"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models/types"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/auditevent"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/auditproof"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/user"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/workspace"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

func auditEventResolverFor(t *testing.T, eventJSON string) *AuditEventResolver {
	t.Helper()
	r, err := newAuditEventResolver(&models.AuditEvent{EventBytes: []byte(eventJSON)})
	require.NoError(t, err)
	return r
}

func TestAuditEventResolverActor(t *testing.T) {
	const id = "11111111-1111-1111-1111-111111111111"

	// Every catalog actor type has an Actor representation, so actor is never null.
	for actorType, want := range map[string]string{
		"user":               "USER",
		"service_account":    "SERVICE_ACCOUNT",
		"job":                "JOB",
		"vcs_provider":       "VCS_PROVIDER",
		"system":             "SYSTEM",
		"scim":               "SCIM",
		"federated_registry": "FEDERATED_REGISTRY",
	} {
		t.Run(actorType, func(t *testing.T) {
			r := auditEventResolverFor(t, fmt.Sprintf(`{"actor":{"type":%q,"id":%q,"auth":{"method":"internal"}},"outcome":{"result":"success"}}`, actorType, id))

			actor := r.Actor()
			require.NotNil(t, actor)
			assert.Equal(t, want, actor.Type())
		})
	}

	r := auditEventResolverFor(t, `{"actor":{"type":"federated_registry","auth":{"method":"federated_registry_token"}},"outcome":{"result":"success"}}`)
	_, ok := r.Actor().ToFederatedRegistryActor()
	assert.True(t, ok)
	assert.Nil(t, r.Actor().PrincipalID(), "a federated registry has no backing record")

	// A service account, job or VCS provider exposes the TRN snapshot the event recorded.
	r = auditEventResolverFor(t, `{"actor":{"type":"service_account","id":"x","trn_snapshot":"trn:service_account:root/sa",
		"auth":{"method":"service_account_token"}},"outcome":{"result":"success"}}`)
	serviceAccount, ok := r.Actor().ToServiceAccountActor()
	require.True(t, ok)
	assert.Equal(t, "trn:service_account:root/sa", *serviceAccount.TRNSnapshot())

	// An event written before snapshots were recorded has none.
	r = auditEventResolverFor(t, `{"actor":{"type":"job","id":"x","auth":{"method":"job_token"}},"outcome":{"result":"success"}}`)
	job, ok := r.Actor().ToJobActor()
	require.True(t, ok)
	assert.Nil(t, job.TRNSnapshot())
}

func TestAuditEventResolverEnums(t *testing.T) {
	r := auditEventResolverFor(t, `{
		"actor":{"type":"service_account","id":"x","auth":{"method":"service_account_token"}},
		"targets":[{"type":"namespace_membership","id":"m"}],
		"outcome":{"result":"denied","reason":"trust_policy_mismatch"}
	}`)

	assert.Equal(t, "SERVICE_ACCOUNT_TOKEN", r.AuthMethod())
	assert.Equal(t, "NAMESPACE_MEMBERSHIP", r.Targets()[0].Type())
	assert.Equal(t, graphql.ID(gid.ToGlobalID(types.NamespaceMembershipModelType, "m")), r.Targets()[0].ResourceID())
	assert.Nil(t, r.Targets()[0].GroupPath())
	assert.Equal(t, "DENIED", r.Outcome().Result())

	withGroupPath := auditEventResolverFor(t, `{"actor":{"type":"system","auth":{"method":"internal"}},"outcome":{"result":"success"},
		"targets":[{"type":"service_account","id":"s","name":"deployer","group_path":"root/sub"}]}`)
	assert.Equal(t, "root/sub", *withGroupPath.Targets()[0].GroupPath())
	assert.Equal(t, "TRUST_POLICY_MISMATCH", *r.Outcome().Reason())

	success := auditEventResolverFor(t, `{"actor":{"type":"system","auth":{"method":"internal"}},"outcome":{"result":"success"}}`)
	assert.Nil(t, success.Outcome().Reason())
}

func TestAuditEventResolverRequest(t *testing.T) {
	machine := auditEventResolverFor(t, `{"actor":{"type":"job","id":"j","auth":{"method":"job_token"}},"outcome":{"result":"success"},
		"request_id":"req-1","request":{"ip":"10.0.0.1","user_agent":"runner/1"}}`)
	request := machine.Request()
	require.NotNil(t, request)
	assert.Equal(t, "req-1", *request.ID())
	assert.Equal(t, "10.0.0.1", *request.IP())
	assert.Equal(t, "runner/1", *request.UserAgent())

	// A user's event has a request ID but never a request object, so only the ID is set.
	user := auditEventResolverFor(t, `{"actor":{"type":"user","id":"u","auth":{"method":"user_session"}},"outcome":{"result":"success"},
		"request_id":"req-2"}`)
	request = user.Request()
	require.NotNil(t, request)
	assert.Equal(t, "req-2", *request.ID())
	assert.Nil(t, request.IP())
	assert.Nil(t, request.UserAgent())

	// An action made outside a request has neither.
	background := auditEventResolverFor(t, `{"actor":{"type":"system","auth":{"method":"internal"}},"outcome":{"result":"success"}}`)
	assert.Nil(t, background.Request())
}

// TestAuditEventDetailsCoverCatalog checks that every details schema with fields, retired ones included, has a
// member of the AuditEventDetails union, so no event's details resolve to null by omission.
func TestAuditEventDetailsCoverCatalog(t *testing.T) {
	for _, name := range audit.DetailsSchemas() {
		t.Run(name, func(t *testing.T) {
			details, err := audit.ParseDetails(name, json.RawMessage(`{}`))
			require.NoError(t, err)

			if details == nil {
				// A schema with no fields has no union member.
				return
			}
			assert.NotNil(t, newAuditEventDetailsResolver(details), "add a member of AuditEventDetails for %s", name)
		})
	}
}

func TestAuditEventResolverDetails(t *testing.T) {
	const (
		memberID       = "7c2d4e6f-8a9b-4c0d-9e1f-2a3b4c5d6e7f"
		previousRoleID = "3e4f5a6b-7c8d-4e9f-8a0b-1c2d3e4f5a6b"
		roleID         = "9a8b7c6d-5e4f-4a3b-9c2d-1e0f9a8b7c6d"
	)

	r := auditEventResolverFor(t, fmt.Sprintf(`{"actor":{"type":"system","auth":{"method":"internal"}},"outcome":{"result":"success"},
		"details_schema":"membership.update",
		"details":{"member_type":"service_account","member_id":%q,"previous_role_id":%q,"role_id":%q}}`, memberID, previousRoleID, roleID))

	assert.Equal(t, "membership.update", *r.DetailsSchema())

	details, err := r.Details()
	require.NoError(t, err)
	require.NotNil(t, details)

	membership, ok := details.ToAuditEventMembershipUpdateDetails()
	require.True(t, ok)
	assert.Equal(t, "SERVICE_ACCOUNT", *membership.MemberType())
	assert.Equal(t, graphql.ID(gid.ToGlobalID(types.ServiceAccountModelType, memberID)), *membership.MemberID())
	assert.Equal(t, graphql.ID(gid.ToGlobalID(types.RoleModelType, previousRoleID)), *membership.PreviousRoleID())
	assert.Equal(t, graphql.ID(gid.ToGlobalID(types.RoleModelType, roleID)), *membership.RoleID())

	// A failed or denied event carries only the details known before it stopped, so missing fields are null.
	partial, err := auditEventResolverFor(t, `{"actor":{"type":"system","auth":{"method":"internal"}},"outcome":{"result":"failure"},
		"details_schema":"membership.update","details":{}}`).Details()
	require.NoError(t, err)
	membership, ok = partial.ToAuditEventMembershipUpdateDetails()
	require.True(t, ok)
	assert.Nil(t, membership.MemberType())
	assert.Nil(t, membership.MemberID())
	assert.Nil(t, membership.RoleID())

	adminMode, err := auditEventResolverFor(t, `{"actor":{"type":"user","id":"u","auth":{"method":"user_session"}},"outcome":{"result":"success"},
		"details_schema":"admin_mode","details":{"expires_at":"2026-11-09T12:30:00.000000Z"}}`).Details()
	require.NoError(t, err)
	adminModeDetails, ok := adminMode.ToAuditEventAdminModeDetails()
	require.True(t, ok)
	assert.Equal(t, "2026-11-09T12:30:00Z", adminModeDetails.ExpiresAt().Format(time.RFC3339))

	// A schema with no fields, or one this API doesn't know, resolves to null.
	for _, schema := range []string{"empty", "no.such_schema"} {
		details, err = auditEventResolverFor(t, fmt.Sprintf(`{"actor":{"type":"system","auth":{"method":"internal"}},"outcome":{"result":"success"},
			"details_schema":%q,"details":{}}`, schema)).Details()
		require.NoError(t, err)
		assert.Nil(t, details, schema)
	}
}

// TestAuditTargetModelTypesCoverCatalog checks that every target type the event catalog allows has the model type
// of the same name, so every target resolves to a global ID.
func TestAuditTargetModelTypesCoverCatalog(t *testing.T) {
	data, err := os.ReadFile("../../../core/audit/schema/v1/event.json")
	require.NoError(t, err)

	var envelope struct {
		Defs struct {
			TargetType struct{ Enum []string } `json:"target_type"`
		} `json:"$defs"`
	}
	require.NoError(t, json.Unmarshal(data, &envelope))
	require.NotEmpty(t, envelope.Defs.TargetType.Enum)

	assert.Len(t, auditTargetModelTypes, len(envelope.Defs.TargetType.Enum))
	for _, targetType := range envelope.Defs.TargetType.Enum {
		modelType, ok := auditTargetModelTypes[audit.TargetType(targetType)]
		if assert.True(t, ok, "add %s to auditTargetModelTypes", targetType) {
			assert.Equal(t, targetType, modelType.Name())
		}
	}
}

func TestAuditEventConnectionArgsToInput(t *testing.T) {
	const recordID = "7c2d4e6f-8a9b-4c0d-9e1f-2a3b4c5d6e7f"

	targetID := graphql.ID(gid.ToGlobalID(types.WorkspaceModelType, recordID))
	includeDescendants := false
	adminModeOnly := true
	args := &AuditEventConnectionQueryArgs{
		ActorTypes:         &[]string{"SERVICE_ACCOUNT"},
		ResourceTypes:      &[]string{"NAMESPACE_MEMBERSHIP"},
		Results:            &[]string{"FAILURE", "DENIED"},
		AdminModeOnly:      &adminModeOnly,
		TargetID:           &targetID,
		RequestID:          ptr.String("req-1"),
		IncludeDescendants: &includeDescendants,
	}

	input, err := args.toInput(t.Context(), ptr.String("root"))
	require.NoError(t, err)

	// The enums become the catalog's values, and the target's global ID its record ID.
	assert.Equal(t, []audit.ActorType{audit.ActorTypeServiceAccount}, input.Filter.ActorTypes)
	assert.Equal(t, []audit.TargetType{audit.TargetTypeNamespaceMembership}, input.Filter.ResourceTypes)
	assert.Equal(t, []audit.OutcomeResult{audit.OutcomeResultFailure, audit.OutcomeResultDenied}, input.Filter.OutcomeResults)
	assert.True(t, input.Filter.AdminModeOnly)
	assert.Equal(t, recordID, *input.Filter.TargetID)
	assert.Equal(t, "req-1", *input.Filter.RequestID)
	assert.False(t, *input.Filter.IncludeDescendants)

	// A global ID of a type that is never an audit target is rejected.
	notATarget := graphql.ID(gid.ToGlobalID(types.AuditEventModelType, recordID))
	_, err = (&AuditEventConnectionQueryArgs{TargetID: &notATarget}).toInput(t.Context(), nil)
	assert.Error(t, err)
}

// The catalog resolves a TRN to an ID in the DB, then fetches the model through the service's GetXByID.
type fakeTRNWorkspaceService struct {
	workspace.Service
}

func (f *fakeTRNWorkspaceService) GetWorkspaceByID(_ context.Context, id string) (*models.Workspace, error) {
	return &models.Workspace{Metadata: models.ResourceMetadata{ID: id}}, nil
}

type fakeTRNUserService struct {
	user.Service
}

func (f *fakeTRNUserService) GetUserByID(_ context.Context, id string) (*models.User, error) {
	return &models.User{Metadata: models.ResourceMetadata{ID: id}}, nil
}

type fakeTRNAuditEventService struct {
	auditevent.Service
}

func (f *fakeTRNAuditEventService) GetAuditEventByID(_ context.Context, id string) (*models.AuditEvent, error) {
	return &models.AuditEvent{Metadata: models.ResourceMetadata{ID: id}}, nil
}

func TestAuditEventConnectionArgsToInputTRNs(t *testing.T) {
	const (
		workspaceID = "7c2d4e6f-8a9b-4c0d-9e1f-2a3b4c5d6e7f"
		userID      = "1b2c3d4e-5f60-4718-8293-a4b5c6d7e8f9"
	)
	workspaceTRN := trn.TypeWorkspace.Build("root/ws")
	userTRN := trn.TypeUser.Build("jdoe")
	auditEventTRN := trn.TypeAuditEvent.Build(gid.ToGlobalID(types.AuditEventModelType, workspaceID))

	workspaces := db.NewMockWorkspaces(t)
	workspaces.On("GetWorkspaceByTRN", mock.Anything, workspaceTRN).
		Return(&models.Workspace{Metadata: models.ResourceMetadata{ID: workspaceID}}, nil).Maybe()
	workspaces.On("GetWorkspaceByTRN", mock.Anything, mock.Anything).Return((*models.Workspace)(nil), nil).Maybe()
	users := db.NewMockUsers(t)
	users.On("GetUserByTRN", mock.Anything, userTRN).
		Return(&models.User{Metadata: models.ResourceMetadata{ID: userID}}, nil).Maybe()
	auditEvents := db.NewMockAuditEvents(t)
	auditEvents.On("GetAuditEventByTRN", mock.Anything, mock.Anything).
		Return(&models.AuditEvent{Metadata: models.ResourceMetadata{ID: "8d9e0f1a-2b3c-4d5e-8f60-718293a4b5c6"}}, nil).Maybe()

	catalog := &services.Catalog{
		WorkspaceService:  &fakeTRNWorkspaceService{},
		UserService:       &fakeTRNUserService{},
		AuditEventService: &fakeTRNAuditEventService{},
	}
	catalog.Init(&db.Client{Workspaces: workspaces, Users: users, AuditEvents: auditEvents})
	caller := auth.NewMockCaller(t)
	caller.On("UnauthorizedError", mock.Anything, false).Return(errors.New("not found", errors.WithErrorCode(errors.ENotFound))).Maybe()
	ctx := (&State{ServiceCatalog: catalog}).Attach(auth.WithCaller(t.Context(), caller))

	t.Run("target and actor TRNs become record IDs", func(t *testing.T) {
		targetID := graphql.ID(workspaceTRN)
		input, err := (&AuditEventConnectionQueryArgs{TargetID: &targetID, ActorID: &userTRN}).toInput(ctx, nil)
		require.NoError(t, err)
		assert.Equal(t, workspaceID, *input.Filter.TargetID)
		assert.Equal(t, userID, *input.Filter.ActorID)
	})

	t.Run("a target TRN of a type that is never an audit target is rejected", func(t *testing.T) {
		targetID := graphql.ID(auditEventTRN)
		_, err := (&AuditEventConnectionQueryArgs{TargetID: &targetID}).toInput(ctx, nil)
		assert.Equal(t, errors.EInvalid, errors.ErrorCode(err))
	})

	t.Run("a TRN naming no resource is not found", func(t *testing.T) {
		targetID := graphql.ID(trn.TypeWorkspace.Build("root/missing"))
		_, err := (&AuditEventConnectionQueryArgs{TargetID: &targetID}).toInput(ctx, nil)
		assert.Equal(t, errors.ENotFound, errors.ErrorCode(err))
	})

	t.Run("an actor ID that is neither a global ID nor a TRN is invalid", func(t *testing.T) {
		_, err := (&AuditEventConnectionQueryArgs{ActorID: ptr.String("not-an-id")}).toInput(ctx, nil)
		assert.Equal(t, errors.EInvalid, errors.ErrorCode(err))
	})

	t.Run("a record's bare UUID is refused for the actor and the target", func(t *testing.T) {
		_, err := (&AuditEventConnectionQueryArgs{ActorID: ptr.String(userID)}).toInput(ctx, nil)
		assert.Equal(t, errors.EInvalid, errors.ErrorCode(err))
		assert.ErrorContains(t, err, "actorId must be a global ID or TRN")

		targetID := graphql.ID(workspaceID)
		_, err = (&AuditEventConnectionQueryArgs{TargetID: &targetID}).toInput(ctx, nil)
		assert.Equal(t, errors.EInvalid, errors.ErrorCode(err))
		assert.ErrorContains(t, err, "targetId must be a global ID or TRN")
	})

	t.Run("an actor global ID is a principal's", func(t *testing.T) {
		serviceAccountGID := gid.ToGlobalID(types.ServiceAccountModelType, userID)
		input, err := (&AuditEventConnectionQueryArgs{ActorID: &serviceAccountGID}).toInput(ctx, nil)
		require.NoError(t, err)
		assert.Equal(t, userID, *input.Filter.ActorID)

		// A workspace is never an actor, so its ID would match nothing.
		workspaceGID := gid.ToGlobalID(types.WorkspaceModelType, workspaceID)
		_, err = (&AuditEventConnectionQueryArgs{ActorID: &workspaceGID}).toInput(ctx, nil)
		assert.Equal(t, errors.EInvalid, errors.ErrorCode(err))

		// A TRN of a non-principal resource is refused too.
		_, err = (&AuditEventConnectionQueryArgs{ActorID: &workspaceTRN}).toInput(ctx, nil)
		assert.Equal(t, errors.EInvalid, errors.ErrorCode(err))
	})
}

const verifyTestEventID = "0193a1b2-0000-7000-8000-000000000400"

// fakeVerifyService returns one verification result, or err, and records the event it was asked for.
type fakeVerifyService struct {
	auditproof.Service
	result  *auditproof.EventVerification
	err     error
	eventID string
}

func (f *fakeVerifyService) VerifyEvent(_ context.Context, eventID string) (*auditproof.EventVerification, error) {
	f.eventID = eventID
	return f.result, f.err
}

func TestVerifyAuditEventMutation(t *testing.T) {
	verify := func(t *testing.T, service *fakeVerifyService) *VerifyAuditEventPayloadResolver {
		ctx := (&State{ServiceCatalog: &services.Catalog{AuditProofService: service}}).Attach(t.Context())
		payload, err := RootResolver{}.VerifyAuditEvent(ctx, &struct{ Input VerifyAuditEventInput }{
			Input: VerifyAuditEventInput{ID: gid.ToGlobalID(types.AuditEventModelType, verifyTestEventID)},
		})
		require.NoError(t, err)
		return payload
	}

	t.Run("a verified event names its checkpoint", func(t *testing.T) {
		signedAt := time.UnixMilli(1793577600000).UTC()
		service := &fakeVerifyService{result: &auditproof.EventVerification{Verified: true, TreeSize: 7, SignedAt: signedAt}}

		payload := verify(t, service)
		assert.Equal(t, verifyTestEventID, service.eventID, "the event is verified by its record ID")
		assert.Empty(t, payload.Problems)
		result := payload.Verification()
		require.NotNil(t, result)
		assert.True(t, result.Verified())
		assert.Nil(t, result.Failure())
		assert.Equal(t, Int64(7), result.TreeSize())
		assert.Equal(t, signedAt, result.SignedAt().Time)
	})

	t.Run("an event that doesn't verify says why", func(t *testing.T) {
		result := verify(t, &fakeVerifyService{result: &auditproof.EventVerification{Failure: "tampered", TreeSize: 7}}).Verification()
		require.NotNil(t, result)
		assert.False(t, result.Verified())
		assert.Equal(t, "tampered", *result.Failure())
		assert.Nil(t, result.SignedAt())
	})

	t.Run("an event no checkpoint covers yet has no verification", func(t *testing.T) {
		payload := verify(t, &fakeVerifyService{})
		assert.Nil(t, payload.Verification())
		assert.Empty(t, payload.Problems)
	})

	t.Run("a caller who can't read the log gets a problem", func(t *testing.T) {
		payload := verify(t, &fakeVerifyService{err: errors.New("you don't have permission to read this audit log", errors.WithErrorCode(errors.EForbidden))})
		assert.Nil(t, payload.Verification())
		require.Len(t, payload.Problems, 1)
		assert.Equal(t, Forbidden, payload.Problems[0].Type)
		assert.Equal(t, "you don't have permission to read this audit log", payload.Problems[0].Message)
	})
}

func TestDecryptAuditEventActorPIIMutation(t *testing.T) {
	const eventID = "01937a2b-0000-7000-8000-000000000001"

	decrypt := func(t *testing.T, svc auditevent.Service) *DecryptAuditEventActorPIIPayloadResolver {
		ctx := (&State{ServiceCatalog: &services.Catalog{AuditEventService: svc}}).Attach(t.Context())
		payload, err := RootResolver{}.DecryptAuditEventActorPii(ctx, &struct {
			Input DecryptAuditEventActorPIIInput
		}{
			Input: DecryptAuditEventActorPIIInput{ID: gid.ToGlobalID(types.AuditEventModelType, eventID)},
		})
		require.NoError(t, err)
		return payload
	}

	t.Run("returns the decrypted data of the event, by its record ID", func(t *testing.T) {
		svc := auditevent.NewMockService(t)
		svc.On("DecryptActorPII", mock.Anything, eventID).
			Return(&audit.ActorPII{Username: "jane", Email: "jane@example.com", IP: "203.0.113.7", UserAgent: "curl/8"}, nil).Once()

		payload := decrypt(t, svc)
		assert.Empty(t, payload.Problems)
		pii := payload.ActorPii()
		require.NotNil(t, pii)
		assert.Equal(t, "jane", *pii.Username())
		assert.Equal(t, "jane@example.com", *pii.Email())
		assert.Equal(t, "203.0.113.7", *pii.IP())
		assert.Equal(t, "curl/8", *pii.UserAgent())
	})

	t.Run("is null when the event has none or the user's key is destroyed", func(t *testing.T) {
		svc := auditevent.NewMockService(t)
		svc.On("DecryptActorPII", mock.Anything, eventID).Return(nil, nil).Once()

		payload := decrypt(t, svc)
		assert.Empty(t, payload.Problems)
		assert.Nil(t, payload.ActorPii())
	})

	t.Run("a caller without admin mode gets a problem", func(t *testing.T) {
		svc := auditevent.NewMockService(t)
		svc.On("DecryptActorPII", mock.Anything, eventID).
			Return(nil, errors.New("only system admins with admin mode activated can read audit event personal data", errors.WithErrorCode(errors.EForbidden))).Once()

		payload := decrypt(t, svc)
		assert.Nil(t, payload.ActorPii())
		require.Len(t, payload.Problems, 1)
		assert.Equal(t, Forbidden, payload.Problems[0].Type)
	})
}
