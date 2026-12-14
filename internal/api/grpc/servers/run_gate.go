package servers

import (
	"context"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/gid"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models/types"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/run"
	pb "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/protos/gen"
)

// RunGateServer embeds the UnimplementedRunGatesServer.
type RunGateServer struct {
	pb.UnimplementedRunGatesServer
	serviceCatalog *services.Catalog
}

// NewRunGateServer returns an instance of RunGateServer.
func NewRunGateServer(serviceCatalog *services.Catalog) *RunGateServer {
	return &RunGateServer{
		serviceCatalog: serviceCatalog,
	}
}

// ApproveRunGate records the caller's approve or reject decision on a run gate.
func (s *RunGateServer) ApproveRunGate(ctx context.Context, req *pb.ApproveRunGateRequest) (*pb.RunGate, error) {
	gateID, err := s.serviceCatalog.FetchModelID(ctx, req.GateId)
	if err != nil {
		return nil, err
	}

	// An unspecified decision maps to "unspecified", which the service rejects as invalid.
	gate, err := s.serviceCatalog.RunService.ApproveRunGate(ctx, &run.ApproveRunGateInput{
		GateID:   gateID,
		Decision: enumFromPB[models.RunGateDecision](req.Decision, "RUN_GATE_DECISION_"),
		Comment:  req.Comment,
	})
	if err != nil {
		return nil, err
	}

	return toPBRunGateWithApprovals(ctx, s.serviceCatalog, gate)
}

// OverrideRunGate clears a run gate without collecting its required approvals.
func (s *RunGateServer) OverrideRunGate(ctx context.Context, req *pb.OverrideRunGateRequest) (*pb.RunGate, error) {
	gateID, err := s.serviceCatalog.FetchModelID(ctx, req.GateId)
	if err != nil {
		return nil, err
	}

	gate, err := s.serviceCatalog.RunService.OverrideRunGate(ctx, gateID, req.Comment)
	if err != nil {
		return nil, err
	}

	return toPBRunGateWithApprovals(ctx, s.serviceCatalog, gate)
}

// GetRunGatesAwaitingMyDecision returns the caller's approvals inbox: pending run gates the caller is
// an eligible, undecided approver for.
func (s *RunGateServer) GetRunGatesAwaitingMyDecision(ctx context.Context, req *pb.GetRunGatesAwaitingMyDecisionRequest) (*pb.GetRunGatesAwaitingMyDecisionResponse, error) {
	paginationOpts, err := fromPBPaginationOptions(req.GetPaginationOptions())
	if err != nil {
		return nil, err
	}

	input := &run.GetRunGatesAwaitingDecisionInput{
		PaginationOptions: paginationOpts,
	}

	// The proto enum's zero value is ascending, so only pass an explicit sort and otherwise keep the
	// service's newest-first default.
	if req.Sort != nil {
		sort := db.RunGateSortableField(req.GetSort().String())
		input.Sort = &sort
	}

	result, err := s.serviceCatalog.RunService.GetRunGatesAwaitingDecision(ctx, input)
	if err != nil {
		return nil, err
	}

	gates := result.RunGates

	// One batched call for the page's approvals; toPBRunGateWithApprovals would cost a lookup per gate.
	approvalsByGateID := map[string][]models.RunGateApproval{}
	if len(gates) > 0 {
		gateIDs := make([]string, len(gates))
		for i := range gates {
			gateIDs[i] = gates[i].Metadata.ID
		}

		approvals, aErr := s.serviceCatalog.RunService.GetRunGateApprovalsForApprover(ctx, gateIDs)
		if aErr != nil {
			return nil, aErr
		}

		for _, approval := range approvals {
			approvalsByGateID[approval.RunGateID] = append(approvalsByGateID[approval.RunGateID], approval)
		}
	}

	pbGates := make([]*pb.RunGate, len(gates))
	for i := range gates {
		pbGates[i] = toPBRunGate(&gates[i], approvalsByGateID[gates[i].Metadata.ID])
	}

	totalCount, err := result.PageInfo.TotalCount(ctx)
	if err != nil {
		return nil, err
	}

	pageInfo := &pb.PageInfo{
		HasNextPage:     result.PageInfo.HasNextPage,
		HasPreviousPage: result.PageInfo.HasPreviousPage,
		TotalCount:      totalCount,
	}

	if len(gates) > 0 {
		pageInfo.StartCursor, err = result.PageInfo.Cursor(&gates[0])
		if err != nil {
			return nil, err
		}

		pageInfo.EndCursor, err = result.PageInfo.Cursor(&gates[len(gates)-1])
		if err != nil {
			return nil, err
		}
	}

	return &pb.GetRunGatesAwaitingMyDecisionResponse{
		RunGates: pbGates,
		PageInfo: pageInfo,
	}, nil
}

// toPBRunGateWithApprovals loads a gate's approvals so its per-rule approval counts can be reported.
func toPBRunGateWithApprovals(ctx context.Context, serviceCatalog *services.Catalog, gate *models.RunGate) (*pb.RunGate, error) {
	approvals, err := serviceCatalog.RunService.GetRunGateApprovalsByGateID(ctx, gate.Metadata.ID)
	if err != nil {
		return nil, err
	}

	return toPBRunGate(gate, approvals), nil
}

// toPBRunGate converts a run gate and its approvals to ProtoBuf form, reporting each rule's
// progress as the number of distinct principals that have approved it.
func toPBRunGate(gate *models.RunGate, approvals []models.RunGateApproval) *pb.RunGate {
	counts := gate.ApprovalCounts(approvals)
	pbGate := &pb.RunGate{
		Metadata:          toPBMetadata(&gate.Metadata, types.RunGateModelType),
		PolicyCheckId:     models.RunNodeGID(gate.PolicyCheckID),
		Type:              enumToPB[pb.RunGateType](gate.Type, pb.RunGateType_value, "RUN_GATE_TYPE_"),
		Status:            enumToPB[pb.RunGateStatus](gate.Status, pb.RunGateStatus_value, "RUN_GATE_STATUS_"),
		ApprovalRules:     make([]*pb.RunGateApprovalRule, 0, len(gate.ApprovalRules)),
		RunId:             gid.ToGlobalID(types.RunModelType, gate.RunID),
		OverriddenBy:      models.ActorSubjectPtr(gate.OverriddenBy),
		OverriddenByActor: toPBOptionalActor(gate.OverriddenBy),
	}
	if gate.OverrideComment != nil {
		pbGate.OverrideComment = *gate.OverrideComment
	}
	for _, rule := range gate.ApprovalRules {
		pbGate.ApprovalRules = append(pbGate.ApprovalRules, &pb.RunGateApprovalRule{
			Name:              rule.Name,
			RequiredApprovals: int32(rule.RequiredApprovals),
			Approvals:         int32(counts[rule.Name]),
		})
	}
	return pbGate
}
