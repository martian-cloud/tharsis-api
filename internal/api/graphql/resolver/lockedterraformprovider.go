package resolver

import (
	"context"
	"io"

	graphql "github.com/graph-gophers/graphql-go"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/workspace/inventory"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models/types"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/workspace"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/pagination"
)

// LockedTerraformProviderConnectionQueryArgs are used to query the Terraform providers a workspace locks
type LockedTerraformProviderConnectionQueryArgs struct {
	ConnectionQueryArgs
}

// GroupLockedTerraformProvidersQueryArgs are used to search the Terraform providers locked by a group's workspaces
type GroupLockedTerraformProvidersQueryArgs struct {
	ConnectionQueryArgs
	ProviderHostname  *string
	ProviderNamespace *string
	ProviderType      *string
	Version           *string
	VersionOperator   *string
}

// DeleteWorkspaceDependencyLockFileInput is the input for deleting a workspace's dependency lock file
type DeleteWorkspaceDependencyLockFileInput struct {
	ClientMutationID *string
	WorkspaceID      string
}

// LockedTerraformProviderEdgeResolver resolves locked Terraform provider edges
type LockedTerraformProviderEdgeResolver struct {
	edge Edge
}

// Cursor returns an opaque cursor
func (r *LockedTerraformProviderEdgeResolver) Cursor() (string, error) {
	provider, ok := r.edge.Node.(models.LockedTerraformProvider)
	if !ok {
		return "", errors.New("Failed to convert node type")
	}
	cursor, err := r.edge.CursorFunc(&provider)
	return *cursor, err
}

// Node returns a locked Terraform provider node
func (r *LockedTerraformProviderEdgeResolver) Node() (*LockedTerraformProviderResolver, error) {
	provider, ok := r.edge.Node.(models.LockedTerraformProvider)
	if !ok {
		return nil, errors.New("Failed to convert node type")
	}

	return &LockedTerraformProviderResolver{provider: &provider}, nil
}

// LockedTerraformProviderConnectionResolver resolves a locked Terraform provider connection
type LockedTerraformProviderConnectionResolver struct {
	connection Connection
}

// NewLockedTerraformProviderConnectionResolver creates a new LockedTerraformProviderConnectionResolver
func NewLockedTerraformProviderConnectionResolver(ctx context.Context, input *workspace.GetLockedTerraformProvidersInput) (*LockedTerraformProviderConnectionResolver, error) {
	result, err := getServiceCatalog(ctx).WorkspaceService.GetLockedTerraformProviders(ctx, input)
	if err != nil {
		return nil, err
	}

	providers := result.LockedTerraformProviders

	edges := make([]Edge, len(providers))
	for i, provider := range providers {
		edges[i] = Edge{CursorFunc: result.PageInfo.Cursor, Node: provider}
	}

	pageInfo := PageInfo{
		HasNextPage:     result.PageInfo.HasNextPage,
		HasPreviousPage: result.PageInfo.HasPreviousPage,
	}

	if len(providers) > 0 {
		pageInfo.StartCursor, err = result.PageInfo.Cursor(&providers[0])
		if err != nil {
			return nil, err
		}

		pageInfo.EndCursor, err = result.PageInfo.Cursor(&providers[len(edges)-1])
		if err != nil {
			return nil, err
		}
	}

	return &LockedTerraformProviderConnectionResolver{connection: Connection{
		TotalCount: result.PageInfo.TotalCount,
		PageInfo:   pageInfo,
		Edges:      edges,
	}}, nil
}

// TotalCount returns the total result count for the connection
func (r *LockedTerraformProviderConnectionResolver) TotalCount(ctx context.Context) (int32, error) {
	return r.connection.TotalCount(ctx)
}

// PageInfo returns the connection page information
func (r *LockedTerraformProviderConnectionResolver) PageInfo() *PageInfoResolver {
	return &PageInfoResolver{pageInfo: r.connection.PageInfo}
}

// Edges returns the connection edges
func (r *LockedTerraformProviderConnectionResolver) Edges() *[]*LockedTerraformProviderEdgeResolver {
	resolvers := make([]*LockedTerraformProviderEdgeResolver, len(r.connection.Edges))
	for i, edge := range r.connection.Edges {
		resolvers[i] = &LockedTerraformProviderEdgeResolver{edge: edge}
	}
	return &resolvers
}

// LockedTerraformProviderResolver resolves a locked Terraform provider
type LockedTerraformProviderResolver struct {
	provider *models.LockedTerraformProvider
}

// ID resolver
func (r *LockedTerraformProviderResolver) ID() graphql.ID {
	return graphql.ID(r.provider.GetGlobalID())
}

// Metadata resolver
func (r *LockedTerraformProviderResolver) Metadata() *MetadataResolver {
	return &MetadataResolver{metadata: &r.provider.Metadata}
}

// Workspace resolver
func (r *LockedTerraformProviderResolver) Workspace(ctx context.Context) (*WorkspaceResolver, error) {
	ws, err := loadWorkspace(ctx, r.provider.WorkspaceID)
	if err != nil {
		return nil, err
	}

	return &WorkspaceResolver{workspace: ws}, nil
}

// Source resolver
func (r *LockedTerraformProviderResolver) Source() string {
	return r.provider.ProviderAddress()
}

// Hostname resolver
func (r *LockedTerraformProviderResolver) Hostname() string {
	return r.provider.ProviderHostname
}

// Namespace resolver
func (r *LockedTerraformProviderResolver) Namespace() string {
	return r.provider.ProviderNamespace
}

// Type resolver
func (r *LockedTerraformProviderResolver) Type() string {
	return r.provider.ProviderType
}

// Version resolver
func (r *LockedTerraformProviderResolver) Version() string {
	return r.provider.Version
}

// Constraints resolver
func (r *LockedTerraformProviderResolver) Constraints() *string {
	return r.provider.Constraints
}

// Hashes resolver reads the digests from the lock file, which the catalog doesn't store.
func (r *LockedTerraformProviderResolver) Hashes(ctx context.Context) ([]string, error) {
	reader, err := getServiceCatalog(ctx).WorkspaceService.GetDependencyLockFile(ctx, r.provider.WorkspaceID)
	if err != nil {
		if errors.ErrorCode(err) == errors.ENotFound {
			return []string{}, nil
		}
		return nil, err
	}
	defer reader.Close()

	body, err := io.ReadAll(io.LimitReader(reader, inventory.MaxDependencyLockFileSize))
	if err != nil {
		return nil, errors.Wrap(err, "failed to read dependency lock file")
	}

	parsed, err := inventory.ParseDependencyLockFile(body)
	if err != nil {
		return nil, err
	}

	for _, p := range parsed {
		// The version check skips a lock file replaced since the row was read.
		if p.Hostname == r.provider.ProviderHostname && p.Namespace == r.provider.ProviderNamespace &&
			p.Type == r.provider.ProviderType && p.Version == r.provider.Version && p.Hashes != nil {
			return p.Hashes, nil
		}
	}

	return []string{}, nil
}

// HasDependencyLockFile resolver
func (r *WorkspaceResolver) HasDependencyLockFile() bool {
	return r.workspace.DependencyLockFileObjectStoreKey != nil
}

// DependencyLockFile resolver
func (r *WorkspaceResolver) DependencyLockFile(ctx context.Context) (*string, error) {
	if r.workspace.DependencyLockFileObjectStoreKey == nil {
		return nil, nil
	}

	reader, err := getServiceCatalog(ctx).WorkspaceService.GetDependencyLockFile(ctx, r.workspace.Metadata.ID)
	if err != nil {
		if errors.ErrorCode(err) == errors.ENotFound {
			// Deleted since the workspace was loaded.
			return nil, nil
		}
		return nil, err
	}
	defer reader.Close()

	body, err := io.ReadAll(io.LimitReader(reader, inventory.MaxDependencyLockFileSize))
	if err != nil {
		return nil, errors.Wrap(err, "failed to read dependency lock file")
	}

	content := string(body)
	return &content, nil
}

// LockedTerraformProviders resolver
func (r *WorkspaceResolver) LockedTerraformProviders(ctx context.Context, args *LockedTerraformProviderConnectionQueryArgs) (*LockedTerraformProviderConnectionResolver, error) {
	if err := args.Validate(); err != nil {
		return nil, err
	}

	input := &workspace.GetLockedTerraformProvidersInput{
		PaginationOptions: &pagination.Options{First: args.First, Last: args.Last, After: args.After, Before: args.Before},
		WorkspaceID:       &r.workspace.Metadata.ID,
	}
	if args.Sort != nil {
		sort := db.LockedTerraformProviderSortableField(*args.Sort)
		input.Sort = &sort
	}

	return NewLockedTerraformProviderConnectionResolver(ctx, input)
}

// LockedTerraformProviders resolver
func (r *GroupResolver) LockedTerraformProviders(ctx context.Context, args *GroupLockedTerraformProvidersQueryArgs) (*LockedTerraformProviderConnectionResolver, error) {
	if err := args.Validate(); err != nil {
		return nil, err
	}

	input := &workspace.GetLockedTerraformProvidersInput{
		PaginationOptions: &pagination.Options{First: args.First, Last: args.Last, After: args.After, Before: args.Before},
		GroupPath:         &r.group.FullPath,
		ProviderHostname:  args.ProviderHostname,
		ProviderNamespace: args.ProviderNamespace,
		ProviderType:      args.ProviderType,
		Version:           args.Version,
	}
	if args.VersionOperator != nil {
		operator := db.ProviderVersionOperator(*args.VersionOperator)
		input.VersionOperator = &operator
	}
	if args.Sort != nil {
		sort := db.LockedTerraformProviderSortableField(*args.Sort)
		input.Sort = &sort
	}

	return NewLockedTerraformProviderConnectionResolver(ctx, input)
}

func deleteWorkspaceDependencyLockFileMutation(ctx context.Context, input *DeleteWorkspaceDependencyLockFileInput) (*WorkspaceMutationPayloadResolver, error) {
	workspaceID, err := toModelID(ctx, nil, &input.WorkspaceID, types.WorkspaceModelType)
	if err != nil {
		return nil, err
	}

	wsService := getServiceCatalog(ctx).WorkspaceService

	ws, err := wsService.GetWorkspaceByID(ctx, workspaceID)
	if err != nil {
		return nil, err
	}

	ws, err = wsService.DeleteDependencyLockFile(ctx, ws)
	if err != nil {
		return nil, err
	}

	payload := WorkspaceMutationPayload{ClientMutationID: input.ClientMutationID, Workspace: ws, Problems: []Problem{}}
	return &WorkspaceMutationPayloadResolver{WorkspaceMutationPayload: payload}, nil
}
