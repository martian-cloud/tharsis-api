// Package servers implements the gRPC servers.
package servers

import (
	"context"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/gid"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models/types"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/workspace"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	pb "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/protos/gen"
)

// StateVersionServer embeds the UnimplementedStateVersionsServer.
type StateVersionServer struct {
	pb.UnimplementedStateVersionsServer
	serviceCatalog *services.Catalog
}

// NewStateVersionServer returns an instance of StateVersionServer.
func NewStateVersionServer(serviceCatalog *services.Catalog) *StateVersionServer {
	return &StateVersionServer{
		serviceCatalog: serviceCatalog,
	}
}

// GetStateVersionByID returns a StateVersion by an ID.
func (s *StateVersionServer) GetStateVersionByID(ctx context.Context, req *pb.GetStateVersionByIDRequest) (*pb.StateVersion, error) {
	model, err := s.serviceCatalog.FetchModel(ctx, req.Id)
	if err != nil {
		return nil, err
	}

	stateVersion, ok := model.(*models.StateVersion)
	if !ok {
		return nil, errors.New("state version with id %s not found", req.Id, errors.WithErrorCode(errors.ENotFound))
	}

	return toPBStateVersion(stateVersion), nil
}

// GetRunStateVersion returns the StateVersion a run's apply created. A run that wrote no state has
// none, which is reported as ENotFound so a caller can tell "this run produced no state" apart from a
// lookup failure. This is deliberately keyed off the run rather than the workspace's current state
// version: the two diverge as soon as anything else writes state (a later run, a rollback, or a direct
// push), and a consumer asking about a run wants that run's result.
func (s *StateVersionServer) GetRunStateVersion(ctx context.Context, req *pb.GetRunStateVersionRequest) (*pb.StateVersion, error) {
	model, err := s.serviceCatalog.FetchModel(ctx, req.RunId)
	if err != nil {
		return nil, err
	}

	run, ok := model.(*models.Run)
	if !ok {
		return nil, errors.New("run with id %s not found", req.RunId, errors.WithErrorCode(errors.ENotFound))
	}

	stateVersions, err := s.serviceCatalog.RunService.GetStateVersionsByRunIDs(ctx, []string{run.Metadata.ID})
	if err != nil {
		return nil, err
	}

	if len(stateVersions) == 0 {
		return nil, errors.New(
			"run with id %s has no state version", req.RunId,
			errors.WithErrorCode(errors.ENotFound),
		)
	}

	return toPBStateVersion(&stateVersions[0]), nil
}

// GetCurrentWorkspaceOutputs returns the outputs of a workspace's current StateVersion.
func (s *StateVersionServer) GetCurrentWorkspaceOutputs(ctx context.Context, req *pb.GetCurrentWorkspaceOutputsRequest) (*pb.GetCurrentWorkspaceOutputsResponse, error) {
	workspaceID, err := s.serviceCatalog.FetchModelID(ctx, req.WorkspaceId)
	if err != nil {
		return nil, err
	}

	result, err := s.serviceCatalog.WorkspaceService.GetCurrentWorkspaceOutputs(ctx, workspaceID)
	if err != nil {
		return nil, err
	}

	response := &pb.GetCurrentWorkspaceOutputsResponse{
		WorkspaceId:         gid.ToGlobalID(types.WorkspaceModelType, result.WorkspaceID),
		WorkspacePath:       result.WorkspacePath,
		StateVersionOutputs: toPBStateVersionOutputs(result.Outputs),
	}

	if result.StateVersionID != "" {
		stateVersionID := gid.ToGlobalID(types.StateVersionModelType, result.StateVersionID)
		response.StateVersionId = &stateVersionID
	}

	return response, nil
}

// GetStateVersions returns a paginated list of StateVersions.
func (s *StateVersionServer) GetStateVersions(ctx context.Context, req *pb.GetStateVersionsRequest) (*pb.GetStateVersionsResponse, error) {
	sort := db.StateVersionSortableField(req.GetSort().String())

	paginationOpts, err := fromPBPaginationOptions(req.GetPaginationOptions())
	if err != nil {
		return nil, err
	}

	model, err := s.serviceCatalog.FetchModel(ctx, req.WorkspaceId)
	if err != nil {
		return nil, err
	}

	ws, ok := model.(*models.Workspace)
	if !ok {
		return nil, errors.New("workspace with id %s not found", req.WorkspaceId, errors.WithErrorCode(errors.ENotFound))
	}

	input := &workspace.GetStateVersionsInput{
		Sort:              &sort,
		PaginationOptions: paginationOpts,
		Workspace:         ws,
	}

	result, err := s.serviceCatalog.WorkspaceService.GetStateVersions(ctx, input)
	if err != nil {
		return nil, err
	}

	stateVersions := result.StateVersions

	pbStateVersions := make([]*pb.StateVersion, len(stateVersions))
	for ix := range stateVersions {
		pbStateVersions[ix] = toPBStateVersion(&stateVersions[ix])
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

	if len(stateVersions) > 0 {
		pageInfo.StartCursor, err = result.PageInfo.Cursor(&stateVersions[0])
		if err != nil {
			return nil, err
		}

		pageInfo.EndCursor, err = result.PageInfo.Cursor(&stateVersions[len(stateVersions)-1])
		if err != nil {
			return nil, err
		}
	}

	return &pb.GetStateVersionsResponse{
		PageInfo:      pageInfo,
		StateVersions: pbStateVersions,
	}, nil
}

// CreateStateVersion creates a new StateVersion.
func (s *StateVersionServer) CreateStateVersion(ctx context.Context, req *pb.CreateStateVersionRequest) (*pb.StateVersion, error) {
	stateVersion := &models.StateVersion{}

	if req.RunId != nil {
		model, err := s.serviceCatalog.FetchModel(ctx, *req.RunId)
		if err != nil {
			return nil, err
		}
		run, ok := model.(*models.Run)
		if !ok {
			return nil, errors.New("run with id %s not found", *req.RunId, errors.WithErrorCode(errors.ENotFound))
		}
		stateVersion.WorkspaceID = run.WorkspaceID
		stateVersion.RunID = &run.Metadata.ID
	}

	createdStateVersion, err := s.serviceCatalog.WorkspaceService.CreateStateVersion(ctx, stateVersion, req.State, nil)
	if err != nil {
		return nil, err
	}

	return toPBStateVersion(createdStateVersion), nil
}

// GetStateVersionOutputByID returns a StateVersionOutput by an ID.
func (s *StateVersionServer) GetStateVersionOutputByID(ctx context.Context, req *pb.GetStateVersionOutputByIDRequest) (*pb.StateVersionOutput, error) {
	model, err := s.serviceCatalog.FetchModel(ctx, req.Id)
	if err != nil {
		return nil, err
	}

	output, ok := model.(*models.StateVersionOutput)
	if !ok {
		return nil, errors.New("state version output with id %s not found", req.Id, errors.WithErrorCode(errors.ENotFound))
	}

	return toPBStateVersionOutput(output), nil
}

// GetStateVersionOutputs returns a list of StateVersionOutputs for a state version.
func (s *StateVersionServer) GetStateVersionOutputs(ctx context.Context, req *pb.GetStateVersionOutputsRequest) (*pb.GetStateVersionOutputsResponse, error) {
	id, err := s.serviceCatalog.FetchModelID(ctx, req.StateVersionId)
	if err != nil {
		return nil, err
	}

	outputs, err := s.serviceCatalog.WorkspaceService.GetStateVersionOutputs(ctx, id)
	if err != nil {
		return nil, err
	}

	return &pb.GetStateVersionOutputsResponse{
		StateVersionOutputs: toPBStateVersionOutputs(outputs),
	}, nil
}

func toPBStateVersionOutputs(outputs []models.StateVersionOutput) []*pb.StateVersionOutput {
	pbOutputs := make([]*pb.StateVersionOutput, len(outputs))
	for ix := range outputs {
		pbOutputs[ix] = toPBStateVersionOutput(&outputs[ix])
	}

	return pbOutputs
}

// toPBStateVersion converts from StateVersion model to ProtoBuf model.
func toPBStateVersion(sv *models.StateVersion) *pb.StateVersion {
	var runID *string
	if sv.RunID != nil {
		id := gid.ToGlobalID(types.RunModelType, *sv.RunID)
		runID = &id
	}

	return &pb.StateVersion{
		Metadata:       toPBMetadata(&sv.Metadata, types.StateVersionModelType),
		WorkspaceId:    gid.ToGlobalID(types.WorkspaceModelType, sv.WorkspaceID),
		RunId:          runID,
		CreatedBy:      sv.CreatedBy.Subject,
		CreatedByActor: toPBActor(sv.CreatedBy),
	}
}

// toPBStateVersionOutput converts from StateVersionOutput model to ProtoBuf model.
func toPBStateVersionOutput(output *models.StateVersionOutput) *pb.StateVersionOutput {
	return &pb.StateVersionOutput{
		Metadata:       toPBMetadata(&output.Metadata, types.StateVersionOutputModelType),
		Name:           output.Name,
		StateVersionId: gid.ToGlobalID(types.StateVersionModelType, output.StateVersionID),
		Value:          output.Value,
		Type:           output.Type,
		Sensitive:      output.Sensitive,
	}
}
