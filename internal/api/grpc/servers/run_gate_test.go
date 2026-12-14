package servers

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/gid"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models/types"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/run"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/pagination"
	pb "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/protos/gen"
)

// TestToPBRunGate verifies a run gate converts with its enums, a RunNode GID for its policy check,
// and each rule's approval progress counted by distinct approving principal.
func TestToPBRunGate(t *testing.T) {
	now := time.Now()
	u1, u2 := "u1", "u2"
	gate := &models.RunGate{
		RunID:         "run-1",
		PolicyCheckID: "check-1",
		Type:          models.RunGateTypeOPAPolicy,
		Status:        models.RunGatePending,
		ApprovalRules: []*models.RunGateApprovalRule{
			{Name: "p1", RequiredApprovals: 2},
			{Name: "p2", RequiredApprovals: 1},
		},
		Metadata: models.ResourceMetadata{ID: "gate-1", CreationTimestamp: &now, LastUpdatedTimestamp: &now},
	}
	approvals := []models.RunGateApproval{
		{UserID: &u1, Decision: models.RunGateDecisionApprove, CoveredRules: []string{"p1"}},
		{UserID: &u1, Decision: models.RunGateDecisionApprove, CoveredRules: []string{"p1"}},
		{UserID: &u2, Decision: models.RunGateDecisionReject, CoveredRules: []string{"p1", "p2"}},
	}

	pbGate := toPBRunGate(gate, approvals)

	require.NotNil(t, pbGate.Metadata)
	assert.Equal(t, gate.GetGlobalID(), pbGate.Metadata.Id)
	assert.Equal(t, models.RunNodeGID("check-1"), pbGate.PolicyCheckId)
	assert.Equal(t, gid.ToGlobalID(types.RunModelType, "run-1"), pbGate.RunId)
	assert.Nil(t, pbGate.OverriddenBy)
	assert.Empty(t, pbGate.OverrideComment)
	assert.Equal(t, pb.RunGateType_RUN_GATE_TYPE_OPA_POLICY, pbGate.Type)
	assert.Equal(t, pb.RunGateStatus_RUN_GATE_STATUS_PENDING, pbGate.Status)
	require.Len(t, pbGate.ApprovalRules, 2)
	assert.Equal(t, &pb.RunGateApprovalRule{Name: "p1", RequiredApprovals: 2, Approvals: 1}, pbGate.ApprovalRules[0])
	assert.Equal(t, &pb.RunGateApprovalRule{Name: "p2", RequiredApprovals: 1, Approvals: 0}, pbGate.ApprovalRules[1])
}

// TestToPBRunGate_Override verifies an overridden gate reports who overrode it and why.
func TestToPBRunGate_Override(t *testing.T) {
	now := time.Now()
	by, comment := "admin@example.com", "hotfix"
	gate := &models.RunGate{
		Status:          models.RunGateOverridden,
		OverriddenBy:    new(models.NewUserActor(testActorID).WithSubject(by)),
		OverrideComment: &comment,
		Metadata:        models.ResourceMetadata{ID: "gate-1", CreationTimestamp: &now, LastUpdatedTimestamp: &now},
	}

	pbGate := toPBRunGate(gate, nil)

	require.NotNil(t, pbGate.OverriddenBy)
	assert.Equal(t, by, *pbGate.OverriddenBy)
	require.NotNil(t, pbGate.OverriddenByActor)
	require.NotNil(t, pbGate.OverriddenByActor.GetUser())
	assert.Equal(t, gid.ToGlobalID(types.UserModelType, testActorID), pbGate.OverriddenByActor.GetUser().GetPrincipalId())
	assert.Equal(t, comment, pbGate.OverrideComment)
}

// TestRunGateDecisionFromPB verifies every protobuf decision maps to its domain constant.
func TestRunGateDecisionFromPB(t *testing.T) {
	assert.Equal(t, models.RunGateDecisionApprove, enumFromPB[models.RunGateDecision](pb.RunGateDecision_RUN_GATE_DECISION_APPROVE, "RUN_GATE_DECISION_"))
	assert.Equal(t, models.RunGateDecisionReject, enumFromPB[models.RunGateDecision](pb.RunGateDecision_RUN_GATE_DECISION_REJECT, "RUN_GATE_DECISION_"))
}

// TestToPBRunGate_StatusesAreMapped verifies every run gate status and type has a protobuf counterpart.
func TestToPBRunGate_StatusesAreMapped(t *testing.T) {
	now := time.Now()
	for _, status := range []models.RunGateStatus{models.RunGatePending, models.RunGateApproved, models.RunGateOverridden, models.RunGateCanceled} {
		for _, gateType := range []models.RunGateType{models.RunGateTypeOPAPolicy, models.RunGateTypeModuleAttestation} {
			gate := &models.RunGate{
				Type:     gateType,
				Status:   status,
				Metadata: models.ResourceMetadata{ID: "gate-1", CreationTimestamp: &now, LastUpdatedTimestamp: &now},
			}
			pbGate := toPBRunGate(gate, nil)
			assert.NotEqualf(t, pb.RunGateStatus_RUN_GATE_STATUS_UNSPECIFIED, pbGate.Status, "status %q is unmapped", status)
			assert.NotEqualf(t, pb.RunGateType_RUN_GATE_TYPE_UNSPECIFIED, pbGate.Type, "type %q is unmapped", gateType)
		}
	}
}

// TestRunGateServer_GetRunGatesAwaitingMyDecision verifies the inbox RPC maps its request onto the
// service input, converts gates with approvals from one batched call, and builds the page info. The
// mock service fails the test on any per-gate GetRunGateApprovalsByGateID call.
func TestRunGateServer_GetRunGatesAwaitingMyDecision(t *testing.T) {
	now := time.Now()
	u1, sa1 := "u1", "sa1"
	gates := []models.RunGate{
		{
			RunID:         "run-1",
			PolicyCheckID: "check-1",
			Status:        models.RunGatePending,
			ApprovalRules: []*models.RunGateApprovalRule{{Name: "p1", RequiredApprovals: 2}},
			Metadata:      models.ResourceMetadata{ID: "gate-1", CreationTimestamp: &now, LastUpdatedTimestamp: &now},
		},
		{
			RunID:         "run-2",
			PolicyCheckID: "check-2",
			Status:        models.RunGatePending,
			ApprovalRules: []*models.RunGateApprovalRule{{Name: "p2", RequiredApprovals: 1}},
			Metadata:      models.ResourceMetadata{ID: "gate-2", CreationTimestamp: &now, LastUpdatedTimestamp: &now},
		},
	}
	approvals := []models.RunGateApproval{
		{RunGateID: "gate-1", UserID: &u1, Decision: models.RunGateDecisionApprove, CoveredRules: []string{"p1"}},
		{RunGateID: "gate-1", ServiceAccountID: &sa1, Decision: models.RunGateDecisionApprove, CoveredRules: []string{"p1"}},
	}

	first := int32(10)
	after := "cursor-after"
	ascSort := db.RunGateSortableFieldCreatedAtAsc
	descSort := db.RunGateSortableFieldCreatedAtDesc

	type testCase struct {
		name          string
		req           *pb.GetRunGatesAwaitingMyDecisionRequest
		expectInput   *run.GetRunGatesAwaitingDecisionInput
		serviceErr    error
		expectErrCode errors.CodeType
	}

	testCases := []testCase{
		{
			name: "an empty request uses the default page size and leaves the service's sort default",
			req:  &pb.GetRunGatesAwaitingMyDecisionRequest{},
			expectInput: &run.GetRunGatesAwaitingDecisionInput{
				PaginationOptions: &pagination.Options{First: &maxQueryLimit},
			},
		},
		{
			name: "an explicit ascending sort is passed through even though it is the enum's zero value",
			req: &pb.GetRunGatesAwaitingMyDecisionRequest{
				Sort: pb.RunGateSortableField_CREATED_AT_ASC.Enum(),
			},
			expectInput: &run.GetRunGatesAwaitingDecisionInput{
				PaginationOptions: &pagination.Options{First: &maxQueryLimit},
				Sort:              &ascSort,
			},
		},
		{
			name: "sort and pagination options are passed through",
			req: &pb.GetRunGatesAwaitingMyDecisionRequest{
				Sort:              pb.RunGateSortableField_CREATED_AT_DESC.Enum(),
				PaginationOptions: &pb.PaginationOptions{First: &first, After: &after},
			},
			expectInput: &run.GetRunGatesAwaitingDecisionInput{
				PaginationOptions: &pagination.Options{First: &first, After: &after},
				Sort:              &descSort,
			},
		},
		{
			name: "a service error is returned",
			req:  &pb.GetRunGatesAwaitingMyDecisionRequest{},
			expectInput: &run.GetRunGatesAwaitingDecisionInput{
				PaginationOptions: &pagination.Options{First: &maxQueryLimit},
			},
			serviceErr:    errors.New("forbidden", errors.WithErrorCode(errors.EForbidden)),
			expectErrCode: errors.EForbidden,
		},
		{
			name: "invalid pagination is rejected before calling the service",
			req: &pb.GetRunGatesAwaitingMyDecisionRequest{
				PaginationOptions: &pb.PaginationOptions{First: &first, Last: &first},
			},
			expectErrCode: errors.EInvalid,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			svc := run.NewMockService(t)
			if test.expectInput != nil {
				var output *db.RunGatesResult
				if test.serviceErr == nil {
					output = &db.RunGatesResult{
						RunGates: gates,
						PageInfo: &pagination.PageInfo{
							HasNextPage: true,
							TotalCount:  func(context.Context) (int32, error) { return 5, nil },
							Cursor: func(cp pagination.CursorPaginatable) (*string, error) {
								c := "cursor-" + cp.(*models.RunGate).Metadata.ID
								return &c, nil
							},
						},
					}
					svc.On("GetRunGateApprovalsForApprover", mock.Anything, []string{"gate-1", "gate-2"}).Return(approvals, nil).Once()
				}
				svc.On("GetRunGatesAwaitingDecision", mock.Anything, test.expectInput).Return(output, test.serviceErr).Once()
			}

			catalog := &services.Catalog{RunService: svc}
			catalog.Init(nil)

			ctx := auth.WithCaller(context.Background(), &auth.SystemCaller{})
			resp, err := NewRunGateServer(catalog).GetRunGatesAwaitingMyDecision(ctx, test.req)

			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err))
				return
			}
			require.NoError(t, err)

			require.Len(t, resp.RunGates, 2)
			assert.Equal(t, gates[0].GetGlobalID(), resp.RunGates[0].Metadata.Id)
			// Both the user and the service-account approval count toward gate-1's rule.
			assert.Equal(t, &pb.RunGateApprovalRule{Name: "p1", RequiredApprovals: 2, Approvals: 2}, resp.RunGates[0].ApprovalRules[0])
			assert.Equal(t, &pb.RunGateApprovalRule{Name: "p2", RequiredApprovals: 1, Approvals: 0}, resp.RunGates[1].ApprovalRules[0])

			require.NotNil(t, resp.PageInfo)
			assert.Equal(t, int32(5), resp.PageInfo.TotalCount)
			assert.True(t, resp.PageInfo.HasNextPage)
			assert.False(t, resp.PageInfo.HasPreviousPage)
			assert.Equal(t, "cursor-gate-1", resp.PageInfo.GetStartCursor())
			assert.Equal(t, "cursor-gate-2", resp.PageInfo.GetEndCursor())
		})
	}
}

// TestRunGateServer_GetRunGatesAwaitingMyDecision_EmptyPage verifies an empty inbox skips the
// approvals call.
func TestRunGateServer_GetRunGatesAwaitingMyDecision_EmptyPage(t *testing.T) {
	svc := run.NewMockService(t)
	svc.On("GetRunGatesAwaitingDecision", mock.Anything, mock.Anything).Return(&db.RunGatesResult{
		PageInfo: &pagination.PageInfo{TotalCount: func(context.Context) (int32, error) { return 0, nil }},
	}, nil).Once()

	catalog := &services.Catalog{RunService: svc}
	catalog.Init(nil)

	ctx := auth.WithCaller(context.Background(), &auth.SystemCaller{})
	resp, err := NewRunGateServer(catalog).GetRunGatesAwaitingMyDecision(ctx, &pb.GetRunGatesAwaitingMyDecisionRequest{})

	require.NoError(t, err)
	assert.Empty(t, resp.RunGates)
	assert.Nil(t, resp.PageInfo.StartCursor)
}

// TestRunGateServer_GetRunGatesAwaitingMyDecision_ApprovalsError verifies a failure loading the
// page's approvals fails the call.
func TestRunGateServer_GetRunGatesAwaitingMyDecision_ApprovalsError(t *testing.T) {
	svc := run.NewMockService(t)
	svc.On("GetRunGatesAwaitingDecision", mock.Anything, mock.Anything).Return(&db.RunGatesResult{
		RunGates: []models.RunGate{{Metadata: models.ResourceMetadata{ID: "gate-1"}}},
		PageInfo: &pagination.PageInfo{},
	}, nil).Once()
	svc.On("GetRunGateApprovalsForApprover", mock.Anything, []string{"gate-1"}).
		Return(nil, errors.New("boom", errors.WithErrorCode(errors.EInternal))).Once()

	catalog := &services.Catalog{RunService: svc}
	catalog.Init(nil)

	ctx := auth.WithCaller(context.Background(), &auth.SystemCaller{})
	_, err := NewRunGateServer(catalog).GetRunGatesAwaitingMyDecision(ctx, &pb.GetRunGatesAwaitingMyDecisionRequest{})

	assert.Equal(t, errors.EInternal, errors.ErrorCode(err))
}
