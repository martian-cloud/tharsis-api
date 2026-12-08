package resolver

import (
	"context"
	"encoding/base64"
	"io"

	"github.com/graph-gophers/dataloader"
	graphql "github.com/graph-gophers/graphql-go"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/api/graphql/loader"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/workspace"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
)

/* State Version Query Resolvers */

// StateVersionConnectionQueryArgs are used to query a state version connection
type StateVersionConnectionQueryArgs struct {
	ConnectionQueryArgs
}

// StateVersionEdgeResolver resolves state version edges
type StateVersionEdgeResolver struct {
	edge Edge
}

// Cursor returns an opaque cursor
func (r *StateVersionEdgeResolver) Cursor() (string, error) {
	stateVersion, ok := r.edge.Node.(models.StateVersion)
	if !ok {
		return "", errors.New("Failed to convert node type")
	}
	cursor, err := r.edge.CursorFunc(&stateVersion)
	return *cursor, err
}

// Node returns a state version node
func (r *StateVersionEdgeResolver) Node() (*StateVersionResolver, error) {
	stateVersion, ok := r.edge.Node.(models.StateVersion)
	if !ok {
		return nil, errors.New("Failed to convert node type")
	}

	return &StateVersionResolver{stateVersion: &stateVersion}, nil
}

// StateVersionConnectionResolver resolves a stateVersion connection
type StateVersionConnectionResolver struct {
	connection Connection
}

// NewStateVersionConnectionResolver creates a new StateVersionConnectionResolver
func NewStateVersionConnectionResolver(ctx context.Context, input *workspace.GetStateVersionsInput) (*StateVersionConnectionResolver, error) {
	service := getServiceCatalog(ctx).WorkspaceService

	result, err := service.GetStateVersions(ctx, input)
	if err != nil {
		return nil, err
	}

	stateVersions := result.StateVersions

	// Create edges
	edges := make([]Edge, len(stateVersions))
	for i, stateVersion := range stateVersions {
		edges[i] = Edge{CursorFunc: result.PageInfo.Cursor, Node: stateVersion}
	}

	pageInfo := PageInfo{
		HasNextPage:     result.PageInfo.HasNextPage,
		HasPreviousPage: result.PageInfo.HasPreviousPage,
	}

	if len(stateVersions) > 0 {
		var err error
		pageInfo.StartCursor, err = result.PageInfo.Cursor(&stateVersions[0])
		if err != nil {
			return nil, err
		}

		pageInfo.EndCursor, err = result.PageInfo.Cursor(&stateVersions[len(edges)-1])
		if err != nil {
			return nil, err
		}
	}

	connection := Connection{
		TotalCount: result.PageInfo.TotalCount,
		PageInfo:   pageInfo,
		Edges:      edges,
	}

	return &StateVersionConnectionResolver{connection: connection}, nil
}

// TotalCount returns the total result count for the connection
func (r *StateVersionConnectionResolver) TotalCount(ctx context.Context) (int32, error) {
	return r.connection.TotalCount(ctx)
}

// PageInfo returns the connection page information
func (r *StateVersionConnectionResolver) PageInfo() *PageInfoResolver {
	return &PageInfoResolver{pageInfo: r.connection.PageInfo}
}

// Edges returns the connection edges
func (r *StateVersionConnectionResolver) Edges() *[]*StateVersionEdgeResolver {
	resolvers := make([]*StateVersionEdgeResolver, len(r.connection.Edges))
	for i, edge := range r.connection.Edges {
		resolvers[i] = &StateVersionEdgeResolver{edge: edge}
	}
	return &resolvers
}

// StateVersionDependencyResolver resolves a state version dependency
type StateVersionDependencyResolver struct {
	dependency *workspace.StateVersionDependency
}

// WorkspacePath resolver
func (r *StateVersionDependencyResolver) WorkspacePath() string {
	return r.dependency.WorkspacePath
}

// StateVersion resolver
func (r *StateVersionDependencyResolver) StateVersion(ctx context.Context) (*StateVersionResolver, error) {
	sv, err := loadStateVersion(ctx, r.dependency.StateVersionID)
	if errors.ErrorCode(err) == errors.ENotFound {
		// Return nil if state version is not found since it may have been deleted
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &StateVersionResolver{stateVersion: sv}, nil
}

// Workspace resolver
func (r *StateVersionDependencyResolver) Workspace(ctx context.Context) (*WorkspaceResolver, error) {
	ws, err := loadWorkspace(ctx, r.dependency.WorkspaceID)
	// Return nil if workspace is not found since it may have been deleted
	if errors.ErrorCode(err) == errors.ENotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &WorkspaceResolver{workspace: ws}, nil
}

// StateVersionResolver resolves a state version resource
type StateVersionResolver struct {
	stateVersion *models.StateVersion
}

// ID resolver
func (r *StateVersionResolver) ID() graphql.ID {
	return graphql.ID(r.stateVersion.GetGlobalID())
}

// Run resolver
func (r *StateVersionResolver) Run(ctx context.Context) (*RunResolver, error) {
	if r.stateVersion.RunID == nil {
		return nil, nil
	}

	run, err := loadRun(ctx, *r.stateVersion.RunID)
	if err != nil {
		return nil, err
	}

	return &RunResolver{run: run}, nil
}

// Metadata resolver
func (r *StateVersionResolver) Metadata() *MetadataResolver {
	return &MetadataResolver{metadata: &r.stateVersion.Metadata}
}

// Outputs resolver (does not need connection resolver, because it's not doing pagination)
func (r *StateVersionResolver) Outputs(ctx context.Context) ([]*StateVersionOutputResolver, error) {
	result, err := getServiceCatalog(ctx).WorkspaceService.GetStateVersionOutputs(ctx, r.stateVersion.Metadata.ID)
	if err != nil {
		return nil, err
	}

	resolvers := []*StateVersionOutputResolver{}
	for ix := range result {
		resolvers = append(resolvers, &StateVersionOutputResolver{stateVersionOutput: &result[ix]})
	}

	return resolvers, nil
}

// Inventory resolver
func (r *StateVersionResolver) Inventory(ctx context.Context) (*StateVersionInventoryResolver, error) {
	inventory, err := getServiceCatalog(ctx).WorkspaceService.GetStateVersionInventory(ctx, r.stateVersion)
	if err != nil {
		return nil, err
	}
	return &StateVersionInventoryResolver{inventory: inventory}, nil
}

// StateVersionInventoryResolver resolves the inventory for a state version
type StateVersionInventoryResolver struct {
	inventory *workspace.StateVersionInventory
}

// Resources resolver
func (r *StateVersionInventoryResolver) Resources() []*workspace.StateVersionResource {
	return r.inventory.Resources
}

// Dependencies resolver
func (r *StateVersionInventoryResolver) Dependencies() []*StateVersionDependencyResolver {
	resolvers := make([]*StateVersionDependencyResolver, len(r.inventory.Dependencies))
	for i, dependency := range r.inventory.Dependencies {
		resolvers[i] = &StateVersionDependencyResolver{dependency: dependency}
	}
	return resolvers
}

// CheckResults resolver
func (r *StateVersionInventoryResolver) CheckResults() []*TerraformCheckResultResolver {
	resolvers := make([]*TerraformCheckResultResolver, len(r.inventory.CheckResults))
	for i, result := range r.inventory.CheckResults {
		resolvers[i] = &TerraformCheckResultResolver{checkResult: result}
	}
	return resolvers
}

// Data resolver
func (r *StateVersionResolver) Data(ctx context.Context) (string, error) {
	reader, err := getServiceCatalog(ctx).WorkspaceService.GetStateVersionContent(ctx, r.stateVersion.Metadata.ID)
	if err != nil {
		return "", err
	}

	defer reader.Close()

	data, err := io.ReadAll(reader)
	if err != nil {
		return "", err
	}

	encoded := base64.StdEncoding.EncodeToString(data)

	return encoded, err
}

// JSONData resolves the "terraform show -json" representation of the state version. It returns nil
// rather than an error when no representation is stored
func (r *StateVersionResolver) JSONData(ctx context.Context) (*string, error) {
	reader, err := getServiceCatalog(ctx).WorkspaceService.GetStateVersionJSONContent(ctx, r.stateVersion.Metadata.ID)
	if err != nil {
		if errors.ErrorCode(err) == errors.ENotFound {
			return nil, nil
		}
		return nil, err
	}

	defer reader.Close()

	data, err := io.ReadAll(reader)
	if err != nil {
		return nil, err
	}

	// Returned as JSON text, not base64 like data above: data is carried as an opaque blob, whereas
	// this is a JSON document by definition, so encoding it would inflate the payload by a third and
	// force every client through a decode step before parsing.
	jsonData := string(data)

	return &jsonData, nil
}

// CreatedBy resolver.
func (r *StateVersionResolver) CreatedBy() string {
	return r.stateVersion.CreatedBy.Subject
}

// CreatedByActor resolver returns the structured identity behind createdBy, or null when
// none was recorded.
func (r *StateVersionResolver) CreatedByActor() *ActorResolver {
	return newActorResolver(r.stateVersion.CreatedBy)
}

/* State Version Mutation Resolvers */

// StateVersionMutationPayload is the response payload for state version mutation
type StateVersionMutationPayload struct {
	ClientMutationID *string
	StateVersion     *models.StateVersion
	Problems         []Problem
}

// StateVersionMutationPayloadResolver resolves StateVersionMutationPayload
type StateVersionMutationPayloadResolver struct {
	StateVersionMutationPayload
}

// StateVersion field resolver
func (r *StateVersionMutationPayloadResolver) StateVersion() *StateVersionResolver {
	if r.StateVersionMutationPayload.StateVersion == nil {
		return nil
	}
	return &StateVersionResolver{stateVersion: r.StateVersionMutationPayload.StateVersion}
}

// CreateStateVersionInput contains the input for creating a state version
type CreateStateVersionInput struct {
	ClientMutationID *string
	Metadata         *MetadataInput
	State            string
	RunID            string
}

func handleStateVersionMutationProblem(e error, clientMutationID *string) (*StateVersionMutationPayloadResolver, error) {
	problem, err := buildProblem(e)
	if err != nil {
		return nil, err
	}
	payload := StateVersionMutationPayload{ClientMutationID: clientMutationID, Problems: []Problem{*problem}}
	return &StateVersionMutationPayloadResolver{StateVersionMutationPayload: payload}, nil
}

// Deprecated: Use the gRPC API instead.
func createStateVersionMutation(ctx context.Context, input *CreateStateVersionInput) (*StateVersionMutationPayloadResolver, error) {
	serviceCatalog := getServiceCatalog(ctx)

	runID, err := serviceCatalog.FetchModelID(ctx, input.RunID)
	if err != nil {
		return nil, err
	}

	run, err := serviceCatalog.RunService.GetRunByID(ctx, runID)
	if err != nil {
		return nil, err
	}

	stateVersionCreateOptions := models.StateVersion{
		WorkspaceID: run.WorkspaceID,
		RunID:       &run.Metadata.ID,
	}

	stateVersion, err := serviceCatalog.WorkspaceService.CreateStateVersion(ctx, &stateVersionCreateOptions, input.State, nil)
	if err != nil {
		return nil, err
	}

	payload := StateVersionMutationPayload{ClientMutationID: input.ClientMutationID, StateVersion: stateVersion, Problems: []Problem{}}
	return &StateVersionMutationPayloadResolver{StateVersionMutationPayload: payload}, nil
}

/* StateVersion loader */

const stateVersionLoaderKey = "stateVersion"

// RegisterStateVersionLoader registers a state version loader function
func RegisterStateVersionLoader(collection *loader.Collection) {
	collection.Register(stateVersionLoaderKey, stateVersionBatchFunc)
}

// queueStateVersion adds a state version to the data loader's next batch and returns a function that waits for it, so
// several can be queued before waiting and go in one batch.
func queueStateVersion(ctx context.Context, id string) func() (*models.StateVersion, error) {
	ldr, err := loader.Extract(ctx, stateVersionLoaderKey)
	if err != nil {
		return func() (*models.StateVersion, error) { return nil, err }
	}

	thunk := ldr.Load(ctx, dataloader.StringKey(id))
	return func() (*models.StateVersion, error) {
		data, err := thunk()
		if err != nil {
			return nil, err
		}

		sv, ok := data.(models.StateVersion)
		if !ok {
			return nil, errors.New("Wrong type")
		}

		return &sv, nil
	}
}

func loadStateVersion(ctx context.Context, id string) (*models.StateVersion, error) {
	return queueStateVersion(ctx, id)()
}

func stateVersionBatchFunc(ctx context.Context, ids []string) (loader.DataBatch, error) {
	stateVersions, err := getServiceCatalog(ctx).WorkspaceService.GetStateVersionsByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}

	// Build map of results
	batch := loader.DataBatch{}
	for _, result := range stateVersions {
		batch[result.Metadata.ID] = result
	}

	return batch, nil
}
