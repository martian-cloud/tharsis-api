// Package workspace provides the workspace service.
package workspace

//go:generate go tool mockery --name Service --inpackage --case underscore

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	goerrors "errors"
	"fmt"
	"io"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/aws/smithy-go/ptr"
	goversion "github.com/hashicorp/go-version"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit"
	corerun "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/run"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/terraform"
	coreworkspace "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/workspace"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/workspace/inventory"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/events"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/gid"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/limits"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models/types"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/namespace"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/pagination"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

const (
	// defaultMaxJobDuration is the default amount of minutes a job can run for before being gracefully cancelled.
	defaultMaxJobDuration = time.Hour * 12

	// upperLimitMaxJobDuration is the highest duration in minutes MaxJobDuration field can be assigned.
	upperLimitMaxJobDuration = time.Hour * 24

	// lowerLimitMaxJobDuration is the lowest value MaxJobDuration field can be assigned.
	lowerLimitMaxJobDuration = time.Minute

	// maxStateVersionOutputSizeBytes is the maximum allowed size in bytes of a single
	// Terraform state version output value.
	maxStateVersionOutputSizeBytes = 2 * 1024 * 1024 // 2 MiB

	tharsisTerraformProviderConfig        = "provider[\"registry.terraform.io/martian-cloud/tharsis\"]"
	tharsisWorkspaceOutputsDatasourceName = "tharsis_workspace_outputs"
)

// These error messages must be translated to TFE equivalent by caller.
var (
	// Error returned when workspace is already locked.
	ErrWorkspaceLocked = errors.New("workspace already locked", errors.WithErrorCode(errors.EConflict))

	// Error returned when workspace is already unlocked.
	ErrWorkspaceUnlocked = errors.New("workspace already unlocked", errors.WithErrorCode(errors.EConflict))

	// Error returned when a workspace unlock is attempted but it's locked by a run.
	ErrWorkspaceLockedByRun = errors.New("cannot unlock workspace locked by run", errors.WithErrorCode(errors.EConflict))

	// Error returned when a workspace lock is attempted but it has an apply run in progress.
	ErrWorkspaceHasCurrentApplyRun = errors.New("cannot lock workspace with an apply run in progress", errors.WithErrorCode(errors.EConflict))
)

// EventType identifies the kind of workspace event, encoding both the resource
// that changed and the action. Mirrors the semantic event-type pattern used by agent.EventType.
type EventType string

// EventType values.
const (
	WorkspaceEventCreated           EventType = "WORKSPACE_CREATED"
	WorkspaceEventUpdated           EventType = "WORKSPACE_UPDATED"
	WorkspaceEventAssessmentCreated EventType = "WORKSPACE_ASSESSMENT_CREATED"
	WorkspaceEventAssessmentUpdated EventType = "WORKSPACE_ASSESSMENT_UPDATED"
)

// Event represents a workspace event
type Event struct {
	Type      EventType
	Workspace models.Workspace
}

// EventSubscriptionOptions provides options for subscribing to workspace events
type EventSubscriptionOptions struct {
	WorkspaceID string
}

// StateVersionResource represents a resource from a workspace state version
type StateVersionResource struct {
	Module   string
	Mode     string
	Type     string
	Name     string
	Provider string
}

// StateVersionDependency represents a workspace dependency
type StateVersionDependency struct {
	WorkspacePath  string
	WorkspaceID    string
	StateVersionID string
}

// CurrentWorkspaceOutputs is the outputs of a workspace's current state version. StateVersionID is empty when the
// workspace has no state.
type CurrentWorkspaceOutputs struct {
	WorkspaceID    string
	WorkspacePath  string
	StateVersionID string
	Outputs        []models.StateVersionOutput
}

// StateVersionInventory contains all state-derived data resolved from a single artifact download.
type StateVersionInventory struct {
	Resources    []*StateVersionResource
	Dependencies []*StateVersionDependency
	CheckResults []*corerun.CheckResult
}

// GetWorkspacesInput is the input for querying a list of workspaces
type GetWorkspacesInput struct {
	// Sort specifies the field to sort on and direction
	Sort *db.WorkspaceSortableField
	// PaginationOptions supports cursor based pagination
	PaginationOptions *pagination.Options
	// GroupID filters the workspaces by the specified group
	GroupID *string
	// AssignedManagedIdentityID filters the workspaces by the specified managed identity
	AssignedManagedIdentityID *string
	// LinkedVCSProviderID filters the workspaces by the VCS provider they're linked to
	LinkedVCSProviderID *string
	// Search is used to search for a workspace by name or namespace path
	Search *string
	// WorkspacePath is used to search for a workspace by its full path
	WorkspacePath *string
	// LabelFilters filters workspaces by labels
	LabelFilters []db.WorkspaceLabelFilter
	// Favorites filters to only return user's favorite workspaces
	Favorites *bool
	// ExcludeFavorites excludes the user's favorite workspaces from the results
	ExcludeFavorites *bool
}

// GetStateVersionsInput is the input for querying a list of state versions
type GetStateVersionsInput struct {
	// Sort specifies the field to sort on and direction
	Sort *db.StateVersionSortableField
	// PaginationOptions supports cursor based pagination
	PaginationOptions *pagination.Options
	// Workspace filters state versions by the specified workspace
	Workspace *models.Workspace
}

// GetLockedTerraformProvidersInput is the input for searching the Terraform providers locked by a workspace or by the workspaces in a group.
type GetLockedTerraformProvidersInput struct {
	Sort              *db.LockedTerraformProviderSortableField
	PaginationOptions *pagination.Options
	WorkspaceID       *string
	// GroupPath limits results to workspaces at or under the group.
	GroupPath         *string
	ProviderHostname  *string
	ProviderNamespace *string
	ProviderType      *string
	Version           *string
	// VersionOperator compares versions with Version, which must then be a release version such as 5.0.0. It
	// defaults to equal, which also takes a prerelease.
	VersionOperator *db.ProviderVersionOperator
}

// CreateConfigurationVersionInput is the input for creating a new configuration version
type CreateConfigurationVersionInput struct {
	VCSEventID  *string
	WorkspaceID string
	Speculative bool
}

// GetConfigurationVersionContentOutput is the result of GetConfigurationVersionContent.
type GetConfigurationVersionContentOutput struct {
	Body          io.ReadCloser
	ContentLength int64
}

// SetWorkspaceRoleBindingInput is the input for creating, changing, or removing a workspace's role
// binding. Setting RoleID to nil removes the binding.
type SetWorkspaceRoleBindingInput struct {
	WorkspaceID string
	RoleID      *string
}

// Service implements all workspace related functionality
type Service interface {
	SubscribeToWorkspaceEvents(ctx context.Context, options *EventSubscriptionOptions) (<-chan *Event, error)
	GetWorkspaceByID(ctx context.Context, id string) (*models.Workspace, error)
	GetWorkspaces(ctx context.Context, input *GetWorkspacesInput) (*db.WorkspacesResult, error)
	GetWorkspacesByIDs(ctx context.Context, idList []string) ([]models.Workspace, error)
	CreateWorkspace(ctx context.Context, workspace *models.Workspace) (*models.Workspace, error)
	UpdateWorkspace(ctx context.Context, workspace *models.Workspace) (*models.Workspace, error)
	DeleteWorkspace(ctx context.Context, workspace *models.Workspace, force bool) error
	LockWorkspace(ctx context.Context, workspace *models.Workspace) (*models.Workspace, error)
	UnlockWorkspace(ctx context.Context, workspace *models.Workspace) (*models.Workspace, error)
	GetCurrentStateVersion(ctx context.Context, workspaceID string) (*models.StateVersion, error)
	GetCurrentWorkspaceOutputs(ctx context.Context, workspaceID string) (*CurrentWorkspaceOutputs, error)
	CreateStateVersion(ctx context.Context, stateVersion *models.StateVersion, data string, jsonData *string) (*models.StateVersion, error)
	GetStateVersionByID(ctx context.Context, stateVersionID string) (*models.StateVersion, error)
	GetStateVersions(ctx context.Context, input *GetStateVersionsInput) (*db.StateVersionsResult, error)
	GetStateVersionContent(ctx context.Context, stateVersionID string) (io.ReadCloser, error)
	GetDependencyLockFile(ctx context.Context, workspaceID string) (io.ReadCloser, error)
	DeleteDependencyLockFile(ctx context.Context, workspace *models.Workspace) (*models.Workspace, error)
	GetLockedTerraformProviders(ctx context.Context, input *GetLockedTerraformProvidersInput) (*db.LockedTerraformProvidersResult, error)
	GetLockedTerraformProviderByID(ctx context.Context, id string) (*models.LockedTerraformProvider, error)
	UploadStateVersionJSON(ctx context.Context, stateVersionID string, reader io.Reader) error
	GetStateVersionJSONContent(ctx context.Context, stateVersionID string) (io.ReadCloser, error)
	GetStateVersionsByIDs(ctx context.Context, idList []string) ([]models.StateVersion, error)
	GetWorkspaceAssessmentByID(ctx context.Context, id string) (*models.WorkspaceAssessment, error)
	GetWorkspaceAssessmentsByWorkspaceIDs(ctx context.Context, idList []string) ([]models.WorkspaceAssessment, error)
	CreateConfigurationVersion(ctx context.Context, options *CreateConfigurationVersionInput) (*models.ConfigurationVersion, error)
	GetConfigurationVersionByID(ctx context.Context, configurationVersionID string) (*models.ConfigurationVersion, error)
	UploadConfigurationVersion(ctx context.Context, configurationVersionID string, reader io.Reader) error
	GetConfigurationVersionContent(ctx context.Context, configurationVersionID string) (*GetConfigurationVersionContentOutput, error)
	GetConfigurationVersionsByIDs(ctx context.Context, idList []string) ([]models.ConfigurationVersion, error)
	GetStateVersionOutputByID(ctx context.Context, id string) (*models.StateVersionOutput, error)
	GetStateVersionOutputs(ctx context.Context, stateVersionID string) ([]models.StateVersionOutput, error)
	GetStateVersionInventory(ctx context.Context, stateVersion *models.StateVersion) (*StateVersionInventory, error)
	MigrateWorkspace(ctx context.Context, workspaceID string, newGroupID string) (*models.Workspace, error)
	GetWorkspaceRoleBindingByID(ctx context.Context, id string) (*models.WorkspaceRoleBinding, error)
	GetWorkspaceRoleBindingByWorkspaceID(ctx context.Context, workspaceID string) (*models.WorkspaceRoleBinding, error)
	GetWorkspaceRoleBindingsByWorkspaceIDs(ctx context.Context, idList []string) ([]models.WorkspaceRoleBinding, error)
	GetWorkspaceRoleBindingsByIDs(ctx context.Context, idList []string) ([]models.WorkspaceRoleBinding, error)
	SetWorkspaceRoleBinding(ctx context.Context, options *SetWorkspaceRoleBindingInput) (*models.WorkspaceRoleBinding, error)
	GetRunnerTagsSetting(ctx context.Context, workspace *models.Workspace) (*namespace.RunnerTagsSetting, error)
	GetDriftDetectionEnabledSetting(ctx context.Context, workspace *models.Workspace) (*namespace.DriftDetectionEnabledSetting, error)
	GetProviderMirrorEnabledSetting(ctx context.Context, workspace *models.Workspace) (*namespace.ProviderMirrorEnabledSetting, error)
	GetDependencyLockFilePrecedenceSetting(ctx context.Context, workspace *models.Workspace) (*namespace.DependencyLockFilePrecedenceSetting, error)
	GetOutputVisibilitySetting(ctx context.Context, workspace *models.Workspace) (*namespace.OutputVisibilitySetting, error)
}

type handleCallerFunc func(
	ctx context.Context,
	userHandler func(ctx context.Context, caller *auth.UserCaller) error,
	serviceAccountHandler func(ctx context.Context, caller *auth.ServiceAccountCaller) error,
) error

type service struct {
	logger                        logger.Logger
	dbClient                      *db.Client
	limitChecker                  limits.LimitChecker
	artifactStore                 coreworkspace.ArtifactStore
	eventManager                  *events.EventManager
	terraformCLIVersionConstraint string
	inheritedSettingsResolver     namespace.InheritedSettingResolver
	handleCaller                  handleCallerFunc
}

// NewService creates an instance of Service
func NewService(
	logger logger.Logger,
	dbClient *db.Client,
	limitChecker limits.LimitChecker,
	artifactStore coreworkspace.ArtifactStore,
	eventManager *events.EventManager,
	terraformCLIVersionConstraint string,
	inheritedSettingsResolver namespace.InheritedSettingResolver,
) Service {
	return newService(
		logger,
		dbClient,
		limitChecker,
		artifactStore,
		eventManager,
		terraformCLIVersionConstraint,
		inheritedSettingsResolver,
		auth.HandleCaller,
	)
}

func newService(
	logger logger.Logger,
	dbClient *db.Client,
	limitChecker limits.LimitChecker,
	artifactStore coreworkspace.ArtifactStore,
	eventManager *events.EventManager,
	terraformCLIVersionConstraint string,
	inheritedSettingsResolver namespace.InheritedSettingResolver,
	handleCaller handleCallerFunc,
) Service {
	return &service{
		logger:                        logger,
		dbClient:                      dbClient,
		limitChecker:                  limitChecker,
		artifactStore:                 artifactStore,
		eventManager:                  eventManager,
		terraformCLIVersionConstraint: terraformCLIVersionConstraint,
		inheritedSettingsResolver:     inheritedSettingsResolver,
		handleCaller:                  handleCaller,
	}
}

func (s *service) SubscribeToWorkspaceEvents(ctx context.Context, options *EventSubscriptionOptions) (<-chan *Event, error) {
	ctx, span := tracer.Start(ctx, "svc.SubscribeToWorkspaceEvents")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	err = caller.RequirePermission(ctx, models.ViewWorkspacePermission, auth.WithWorkspaceID(options.WorkspaceID))
	if err != nil {
		return nil, err
	}

	subscriptions := []events.Subscription{
		{
			Type: events.WorkspaceSubscription,
			ID:   options.WorkspaceID, // Subscribe to specific workspace ID
			Actions: []events.SubscriptionAction{
				events.CreateAction,
				events.UpdateAction,
			},
		},
		{
			// Also fire when the workspace's assessment is created or updated. Assessment
			// events key on the assessment ID, not the workspace ID, so scope by the
			// workspace_id carried in the event data instead of the subscription ID.
			Type: events.WorkspaceAssessmentSubscription,
			Actions: []events.SubscriptionAction{
				events.CreateAction,
				events.UpdateAction,
			},
			Filter: func(data json.RawMessage) bool {
				var d db.WorkspaceAssessmentEventData
				return json.Unmarshal(data, &d) == nil && d.WorkspaceID == options.WorkspaceID
			},
		},
	}
	subscriber := s.eventManager.Subscribe(subscriptions)

	outgoing := make(chan *Event)
	go func() {
		// Defer close of outgoing channel
		defer close(outgoing)
		defer s.eventManager.Unsubscribe(subscriber)

		// Wait for workspace updates
		for {
			event, err := subscriber.GetEvent(ctx)
			if err != nil {
				if errors.FilterContextError(err) != nil {
					s.logger.WithContextFields(ctx).Errorf("error occurred while waiting for workspace events: %v", err)
				}
				return
			}

			// Both subscriptions are scoped to this workspace (the workspace event by ID,
			// the assessment event by the workspace_id filter), so every delivered event
			// pertains to options.WorkspaceID — resolve by it rather than event.ID, which
			// for an assessment event is the assessment ID.
			eventType, ok := workspaceEventType(event.Table, event.Action)
			if !ok {
				// Defensive: the subscriptions only register create/update on the workspace and
				// workspace_assessment tables, so any other combination is unexpected.
				s.logger.WithContextFields(ctx).Errorf("received unexpected workspace event for table %q action %q", event.Table, event.Action)
				continue
			}

			ws, err := s.getWorkspaceByID(ctx, options.WorkspaceID)
			if err != nil {
				if errors.IsContextCanceledError(err) || errors.IsDeadlineExceededError(err) {
					return
				}
				s.logger.WithContextFields(ctx).Errorf("error occurred while querying for workspace associated with workspace event %s: %v", event.ID, err)
				continue
			}

			select {
			case <-ctx.Done():
				return
			case outgoing <- &Event{Type: eventType, Workspace: *ws}:
			}
		}
	}()

	return outgoing, nil
}

func (s *service) GetWorkspacesByIDs(ctx context.Context, idList []string) ([]models.Workspace, error) {
	ctx, span := tracer.Start(ctx, "svc.GetWorkspacesByIDs")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	resp, err := s.dbClient.Workspaces.GetWorkspaces(ctx, &db.GetWorkspacesInput{Filter: &db.WorkspaceFilter{WorkspaceIDs: idList}})
	if err != nil {
		return nil, errors.Wrap(err, "failed to get workspaces", errors.WithSpan(span))
	}

	// Workspaces the caller can't view are left out rather than failing the whole request, so one inaccessible ID
	// in a batch doesn't hide the rest. One check covering them all is tried first, and each workspace is checked
	// on its own only if that fails.
	if len(resp.Workspaces) == 0 {
		return resp.Workspaces, nil
	}

	wsPaths := []string{}
	for _, ws := range resp.Workspaces {
		wsPaths = append(wsPaths, ws.FullPath)
	}

	err = caller.RequirePermission(ctx, models.ViewWorkspacePermission, auth.WithNamespacePaths(wsPaths))
	if err == nil {
		return resp.Workspaces, nil
	}
	if code := errors.ErrorCode(err); code != errors.EForbidden && code != errors.ENotFound {
		return nil, err
	}

	var workspaces []models.Workspace
	for _, ws := range resp.Workspaces {
		err = caller.RequirePermission(ctx, models.ViewWorkspacePermission, auth.WithNamespacePaths([]string{ws.FullPath}))
		if code := errors.ErrorCode(err); err != nil && code != errors.EForbidden && code != errors.ENotFound {
			return nil, err
		}
		if err == nil {
			workspaces = append(workspaces, ws)
		}
	}

	return workspaces, nil
}

func (s *service) GetWorkspaces(ctx context.Context, input *GetWorkspacesInput) (*db.WorkspacesResult, error) {
	ctx, span := tracer.Start(ctx, "svc.GetWorkspaces")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	dbInput := db.GetWorkspacesInput{
		Sort:              input.Sort,
		PaginationOptions: input.PaginationOptions,
		Filter: &db.WorkspaceFilter{
			Search:                    input.Search,
			AssignedManagedIdentityID: input.AssignedManagedIdentityID,
			LinkedVCSProviderID:       input.LinkedVCSProviderID,
			WorkspacePath:             input.WorkspacePath,
			LabelFilters:              input.LabelFilters,
		},
	}

	// Handle favorites filter
	if input.Favorites != nil && *input.Favorites {
		userCaller, ok := caller.(*auth.UserCaller)
		if !ok {
			return nil, errors.New("only users can filter by favorites", errors.WithErrorCode(errors.EInvalid))
		}
		dbInput.Filter.FavoriteUserID = &userCaller.User.Metadata.ID
	}

	// Handle exclude favorites filter
	if input.ExcludeFavorites != nil && *input.ExcludeFavorites {
		userCaller, ok := caller.(*auth.UserCaller)
		if ok {
			dbInput.Filter.ExcludeFavoriteUserID = &userCaller.User.Metadata.ID
		}
	}

	if input.GroupID != nil {
		err = caller.RequirePermission(ctx, models.ViewWorkspacePermission, auth.WithGroupID(*input.GroupID))
		if err != nil {
			return nil, err
		}
		dbInput.Filter.GroupID = input.GroupID
	} else if !caller.IsAdminModeActivated(ctx) {
		rootNamespaces, rErr := caller.GetRootNamespaceMemberships(ctx)
		if rErr != nil {
			return nil, errors.Wrap(rErr, "failed to get root namespaces", errors.WithSpan(span))
		}
		dbInput.Filter.RootNamespaceMemberships = rootNamespaces
	}

	workspacesResult, err := s.dbClient.Workspaces.GetWorkspaces(ctx, &dbInput)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get workspaces", errors.WithSpan(span))
	}

	return workspacesResult, nil
}

func (s *service) GetWorkspaceByID(ctx context.Context, id string) (*models.Workspace, error) {
	ctx, span := tracer.Start(ctx, "svc.GetWorkspaceByID")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	workspace, err := s.getWorkspaceByID(ctx, id)
	if err != nil {
		if errors.ErrorCode(err) == errors.ENotFound {
			return nil, caller.UnauthorizedError(ctx, false)
		}
		return nil, err
	}

	err = caller.RequirePermission(ctx, models.ViewWorkspacePermission, auth.WithWorkspaceID(workspace.Metadata.ID))
	if err != nil {
		return nil, err
	}

	return workspace, nil
}

func (s *service) DeleteWorkspace(ctx context.Context, workspace *models.Workspace, force bool) error {
	ctx, span := tracer.Start(ctx, "svc.DeleteWorkspace")
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return err
	}

	err = caller.RequirePermission(ctx, models.DeleteWorkspacePermission, auth.WithWorkspaceID(workspace.Metadata.ID))
	if err != nil {
		return err
	}

	if !force && workspace.CurrentStateVersionID != "" {
		sv, gErr := s.getStateVersionByID(ctx, workspace.CurrentStateVersionID)
		if gErr != nil {
			return errors.Wrap(gErr, "failed to get state version", errors.WithSpan(span))
		}

		// A state version could be created by something other than a run e.g. 'terraform import'.
		if sv.RunID == nil {
			return errors.New(
				"current state version was not created by a destroy run",
				errors.WithErrorCode(errors.EConflict), errors.WithSpan(span))
		}

		run, rErr := s.dbClient.Runs.GetRunByID(ctx, *sv.RunID)
		if rErr != nil {
			return errors.Wrap(rErr, "failed to get run", errors.WithSpan(span))
		}

		if run == nil {
			return errors.New("run with ID %s not found", *sv.RunID, errors.WithErrorCode(errors.ENotFound), errors.WithSpan(span))
		}

		// Check to keep from accidentally deleting a workspace when resources are still deployed.
		if !run.IsDestroy {
			return errors.New("run associated with the current state version was not a destroy run", errors.WithErrorCode(errors.EConflict), errors.WithSpan(span))
		}
	}

	txContext, err := s.dbClient.Transactions.BeginTx(ctx)
	if err != nil {
		return errors.Wrap(err, "failed to begin DB transaction", errors.WithSpan(span))
	}

	defer func() {
		if txErr := s.dbClient.Transactions.RollbackTx(txContext); txErr != nil {
			s.logger.WithContextFields(ctx).Errorf("failed to rollback tx for service layer DeleteWorkspace: %v", txErr)
		}
	}()

	// The foreign key with on cascade delete should remove activity events whose target ID is this group.
	err = s.dbClient.Workspaces.DeleteWorkspace(txContext, workspace)
	if err != nil {
		return errors.Wrap(err, "failed to delete workspace")
	}

	if err = audit.CreateAuditEvent(txContext, s.dbClient, audit.WorkspaceDelete(workspace, force)); err != nil {
		return errors.Wrap(err, "failed to create audit event", errors.WithSpan(span))
	}

	if err = s.dbClient.Transactions.CommitTx(txContext); err != nil {
		return errors.Wrap(err, "failed to commit transaction for workspace deletion")
	}

	return nil
}

func (s *service) CreateWorkspace(ctx context.Context, workspace *models.Workspace) (*models.Workspace, error) {
	ctx, span := tracer.Start(ctx, "svc.CreateWorkspace")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	err = caller.RequirePermission(ctx, models.CreateWorkspacePermission, auth.WithGroupID(workspace.GroupID))
	if err != nil {
		return nil, err
	}

	// Validate model (includes label validation)
	if wErr := workspace.Validate(); wErr != nil {
		return nil, errors.Wrap(wErr, "failed to validate workspace model", errors.WithSpan(span))
	}

	workspace.CreatedBy = caller.GetActor()

	if d := workspace.MaxJobDuration; d != nil {
		if vErr := validateMaxJobDuration(*d); vErr != nil {
			return nil, errors.Wrap(vErr, "failed to validate max job duration", errors.WithSpan(span))
		}
	} else {
		duration := int32(defaultMaxJobDuration.Minutes())
		workspace.MaxJobDuration = &duration
	}

	// Get a list of all the supported Terraform versions.
	versions, err := terraform.GetCLIVersions(ctx, s.terraformCLIVersionConstraint)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get Terraform CLI versions", errors.WithSpan(span))
	}

	// Check if requested Terraform version is supported.
	if workspace.TerraformVersion != "" {
		if terr := versions.Supported(workspace.TerraformVersion); terr != nil {
			return nil, errors.Wrap(terr, "requested Terraform version is not supported", errors.WithSpan(span))
		}
	}

	// If nothing is specified use the latest version available.
	if workspace.TerraformVersion == "" {
		workspace.TerraformVersion = versions.Latest()
	}

	txContext, err := s.dbClient.Transactions.BeginTx(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin DB transaction", errors.WithSpan(span))
	}

	defer func() {
		if txErr := s.dbClient.Transactions.RollbackTx(txContext); txErr != nil {
			s.logger.WithContextFields(ctx).Errorf("failed to rollback tx for service layer CreateWorkspace: %v", txErr)
		}
	}()

	createdWorkspace, err := s.dbClient.Workspaces.CreateWorkspace(txContext, workspace)
	if err != nil {
		return nil, errors.Wrap(err, "failed to create workspace", errors.WithSpan(span))
	}

	// Get the number of workspaces in the group to check whether we just violated the limit.
	newWorkspaces, err := s.dbClient.Workspaces.GetWorkspaces(txContext, &db.GetWorkspacesInput{
		Filter: &db.WorkspaceFilter{
			GroupID: &createdWorkspace.GroupID,
		},
		PaginationOptions: &pagination.Options{
			First: ptr.Int32(0),
		},
	})
	if err != nil {
		return nil, errors.Wrap(err, "failed to get group's workspaces", errors.WithSpan(span))
	}
	if err = s.limitChecker.CheckLimit(txContext, limits.ResourceLimitWorkspacesPerGroup, newWorkspaces.PageInfo.TotalCount); err != nil {
		return nil, errors.Wrap(err, "limit check failed", errors.WithSpan(span))
	}

	if err = audit.CreateAuditEvent(txContext, s.dbClient, audit.WorkspaceCreate(createdWorkspace)); err != nil {
		return nil, errors.Wrap(err, "failed to create audit event", errors.WithSpan(span))
	}

	if err := s.dbClient.Transactions.CommitTx(txContext); err != nil {
		return nil, errors.Wrap(err, "failed to commit DB transaction", errors.WithSpan(span))
	}

	return createdWorkspace, nil
}

func (s *service) UpdateWorkspace(ctx context.Context, workspace *models.Workspace) (*models.Workspace, error) {
	ctx, span := tracer.Start(ctx, "svc.UpdateWorkspace")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	err = caller.RequirePermission(ctx, models.UpdateWorkspacePermission, auth.WithWorkspaceID(workspace.Metadata.ID))
	if err != nil {
		return nil, err
	}

	// Validate model.
	if wErr := workspace.Validate(); wErr != nil {
		return nil, errors.Wrap(wErr, "failed to validate workspace model", errors.WithSpan(span))
	}

	if vErr := validateMaxJobDuration(*workspace.MaxJobDuration); vErr != nil {
		return nil, errors.Wrap(vErr, "failed to validate max job duration", errors.WithSpan(span))
	}

	// Get a list of all the supported versions.
	versions, err := terraform.GetCLIVersions(ctx, s.terraformCLIVersionConstraint)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get list of supported Terraform CLI versions", errors.WithSpan(span))
	}

	// Check if requested Terraform version is supported.
	if err = versions.Supported(workspace.TerraformVersion); err != nil {
		return nil, errors.Wrap(err, "requested Terraform CLI version is not supported", errors.WithSpan(span))
	}

	// Get the current workspace to detect label changes
	currentWorkspace, err := s.dbClient.Workspaces.GetWorkspaceByID(ctx, workspace.Metadata.ID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get current workspace", errors.WithSpan(span))
	}

	if currentWorkspace == nil {
		return nil, errors.New("workspace with ID %s not found", workspace.Metadata.ID, errors.WithErrorCode(errors.ENotFound), errors.WithSpan(span))
	}

	txContext, err := s.dbClient.Transactions.BeginTx(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin DB transaction", errors.WithSpan(span))
	}

	defer func() {
		if txErr := s.dbClient.Transactions.RollbackTx(txContext); txErr != nil {
			s.logger.WithContextFields(ctx).Errorf("failed to rollback tx for service layer UpdateWorkspace: %v", txErr)
		}
	}()

	// Detect label changes
	labelChanges := detectLabelChanges(currentWorkspace.Labels, workspace.Labels)

	updatedWorkspace, err := s.dbClient.Workspaces.UpdateWorkspace(txContext, workspace)
	if err != nil {
		return nil, errors.Wrap(err, "failed to update workspace", errors.WithSpan(span))
	}

	if err = audit.CreateAuditEvent(txContext, s.dbClient, audit.WorkspaceUpdate(currentWorkspace, updatedWorkspace, labelChanges)); err != nil {
		return nil, errors.Wrap(err, "failed to create audit event", errors.WithSpan(span))
	}

	if err := s.dbClient.Transactions.CommitTx(txContext); err != nil {
		return nil, errors.Wrap(err, "failed to commit DB transaction", errors.WithSpan(span))
	}

	return updatedWorkspace, nil
}

func (s *service) LockWorkspace(ctx context.Context, workspace *models.Workspace) (*models.Workspace, error) {
	ctx, span := tracer.Start(ctx, "svc.LockWorkspace")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	err = caller.RequirePermission(ctx, models.UpdateWorkspacePermission, auth.WithWorkspaceID(workspace.Metadata.ID))
	if err != nil {
		return nil, err
	}

	// Check if workspace is already locked.
	if workspace.Locked {
		return nil, ErrWorkspaceLocked
	}

	// Cannot lock a workspace that has an apply run in progress.
	if workspace.CurrentApplyRunID != nil {
		return nil, ErrWorkspaceHasCurrentApplyRun
	}

	// Update the field.
	workspace.Locked = true

	txContext, err := s.dbClient.Transactions.BeginTx(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin DB transaction", errors.WithSpan(span))
	}

	defer func() {
		if txErr := s.dbClient.Transactions.RollbackTx(txContext); txErr != nil {
			s.logger.WithContextFields(ctx).Errorf("failed to rollback tx for service layer LockWorkspace: %v", txErr)
		}
	}()

	updatedWorkspace, err := s.dbClient.Workspaces.UpdateWorkspace(txContext, workspace)
	if err != nil {
		return nil, errors.Wrap(err, "failed to update workspace", errors.WithSpan(span))
	}

	if err = audit.CreateAuditEvent(txContext, s.dbClient, audit.WorkspaceLock(updatedWorkspace)); err != nil {
		return nil, errors.Wrap(err, "failed to create audit event", errors.WithSpan(span))
	}

	if err := s.dbClient.Transactions.CommitTx(txContext); err != nil {
		return nil, errors.Wrap(err, "failed to commit DB transaction", errors.WithSpan(span))
	}

	return updatedWorkspace, nil
}

// GetLockedTerraformProviders searches the providers locked by workspaces' dependency lock files. Like the lock file
// itself, the rows need ViewStateVersion.
func (s *service) GetLockedTerraformProviders(ctx context.Context, input *GetLockedTerraformProvidersInput) (*db.LockedTerraformProvidersResult, error) {
	ctx, span := tracer.Start(ctx, "svc.GetLockedTerraformProviders")
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	switch {
	case input.WorkspaceID != nil:
		err = caller.RequirePermission(ctx, models.ViewStateVersionPermission, auth.WithWorkspaceID(*input.WorkspaceID))
	case input.GroupPath != nil:
		err = caller.RequirePermission(ctx, models.ViewStateVersionPermission, auth.WithNamespacePath(*input.GroupPath))
	default:
		err = errors.New("a workspace or group is required to search Terraform providers", errors.WithErrorCode(errors.EInvalid))
	}
	if err != nil {
		return nil, err
	}

	version, versionComparison, err := providerVersionFilter(input.Version, input.VersionOperator)
	if err != nil {
		return nil, err
	}

	result, err := s.dbClient.LockedTerraformProviders.GetLockedTerraformProviders(ctx, &db.GetLockedTerraformProvidersInput{
		Sort:              input.Sort,
		PaginationOptions: input.PaginationOptions,
		Filter: &db.LockedTerraformProviderFilter{
			WorkspaceID:         input.WorkspaceID,
			NamespacePathPrefix: input.GroupPath,
			ProviderHostname:    input.ProviderHostname,
			ProviderNamespace:   input.ProviderNamespace,
			ProviderType:        input.ProviderType,
			Version:             version,
			VersionComparison:   versionComparison,
		},
	})
	if err != nil {
		return nil, errors.Wrap(err, "failed to get locked Terraform providers", errors.WithSpan(span))
	}

	return result, nil
}

// GetLockedTerraformProviderByID returns one locked Terraform provider.
func (s *service) GetLockedTerraformProviderByID(ctx context.Context, id string) (*models.LockedTerraformProvider, error) {
	ctx, span := tracer.Start(ctx, "svc.GetLockedTerraformProviderByID")
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	provider, err := s.dbClient.LockedTerraformProviders.GetLockedTerraformProviderByID(ctx, id)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get locked Terraform provider", errors.WithSpan(span))
	}
	if provider == nil {
		return nil, caller.UnauthorizedError(ctx, false)
	}

	if err = caller.RequirePermission(ctx, models.ViewStateVersionPermission, auth.WithWorkspaceID(provider.WorkspaceID)); err != nil {
		return nil, err
	}

	return provider, nil
}

// DeleteDependencyLockFile removes the workspace's lock file so the next run selects provider versions again.
func (s *service) DeleteDependencyLockFile(ctx context.Context, workspace *models.Workspace) (*models.Workspace, error) {
	ctx, span := tracer.Start(ctx, "svc.DeleteDependencyLockFile")
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	err = caller.RequirePermission(ctx, models.UpdateWorkspacePermission, auth.WithWorkspaceID(workspace.Metadata.ID))
	if err != nil {
		return nil, err
	}

	if workspace.DependencyLockFileObjectStoreKey == nil {
		return nil, errors.New("workspace has no dependency lock file", errors.WithErrorCode(errors.ENotFound), errors.WithSpan(span))
	}

	txContext, err := s.dbClient.Transactions.BeginTx(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin DB transaction", errors.WithSpan(span))
	}

	defer func() {
		if txErr := s.dbClient.Transactions.RollbackTx(txContext); txErr != nil {
			s.logger.WithContextFields(ctx).Errorf("failed to rollback tx for service layer DeleteDependencyLockFile: %v", txErr)
		}
	}()

	if err = s.clearLockFile(txContext, workspace); err != nil {
		return nil, errors.Wrap(err, "failed to clear dependency lock file", errors.WithSpan(span))
	}

	// The optimistic lock rejects a delete that raced a promotion.
	updatedWorkspace, err := s.dbClient.Workspaces.UpdateWorkspace(txContext, workspace)
	if err != nil {
		return nil, errors.Wrap(err, "failed to update workspace", errors.WithSpan(span))
	}

	if err = audit.CreateAuditEvent(txContext, s.dbClient, audit.WorkspaceDependencyLockFileDelete(updatedWorkspace)); err != nil {
		return nil, errors.Wrap(err, "failed to create audit event", errors.WithSpan(span))
	}

	if err := s.dbClient.Transactions.CommitTx(txContext); err != nil {
		return nil, errors.Wrap(err, "failed to commit DB transaction", errors.WithSpan(span))
	}

	return updatedWorkspace, nil
}

func (s *service) UnlockWorkspace(ctx context.Context, workspace *models.Workspace) (*models.Workspace, error) {
	ctx, span := tracer.Start(ctx, "svc.UnlockWorkspace")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	err = caller.RequirePermission(ctx, models.UpdateWorkspacePermission, auth.WithWorkspaceID(workspace.Metadata.ID))
	if err != nil {
		return nil, err
	}

	// Check if workspace is already unlocked.
	if !workspace.Locked {
		return nil, ErrWorkspaceUnlocked
	}

	// Update the field.
	workspace.Locked = false

	txContext, err := s.dbClient.Transactions.BeginTx(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin DB transaction", errors.WithSpan(span))
	}

	defer func() {
		if txErr := s.dbClient.Transactions.RollbackTx(txContext); txErr != nil {
			s.logger.WithContextFields(ctx).Errorf("failed to rollback tx for service layer UnlockWorkspace: %v", txErr)
		}
	}()

	updatedWorkspace, err := s.dbClient.Workspaces.UpdateWorkspace(txContext, workspace)
	if err != nil {
		return nil, errors.Wrap(err, "failed to update workspace", errors.WithSpan(span))
	}

	// Now that the workspace is unlocked, ask the run work item consumer to re-evaluate it
	// so any runs that were waiting on the lock get queued (the work item consumer runs the
	// QueueRun command for the workspace's pending runs).
	if _, err = s.dbClient.WorkItemsQueue.AddWorkItemToQueue(txContext, &db.AddWorkItemToQueueInput{
		Type:    db.QueuePendingRunsForWorkspaceType,
		Payload: &db.QueuePendingRunsForWorkspacePayload{WorkspaceID: updatedWorkspace.Metadata.ID},
	}); err != nil {
		return nil, errors.Wrap(err, "failed to enqueue pending runs work item", errors.WithSpan(span))
	}

	if err = audit.CreateAuditEvent(txContext, s.dbClient, audit.WorkspaceUnlock(updatedWorkspace)); err != nil {
		return nil, errors.Wrap(err, "failed to create audit event", errors.WithSpan(span))
	}

	if err := s.dbClient.Transactions.CommitTx(txContext); err != nil {
		return nil, errors.Wrap(err, "failed to commit DB transaction", errors.WithSpan(span))
	}

	return updatedWorkspace, nil
}

func (s *service) GetCurrentStateVersion(ctx context.Context, workspaceID string) (*models.StateVersion, error) {
	ctx, span := tracer.Start(ctx, "svc.GetCurrentStateVersion")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	err = caller.RequirePermission(ctx, models.ViewStateVersionPermission, auth.WithWorkspaceID(workspaceID))
	if err != nil {
		return nil, err
	}

	workspace, err := s.getWorkspaceByID(ctx, workspaceID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get workspace by ID", errors.WithSpan(span))
	}

	if workspace.CurrentStateVersionID == "" {
		return nil, nil
	}

	return s.getStateVersionByID(ctx, workspace.CurrentStateVersionID)
}

func (s *service) GetCurrentWorkspaceOutputs(ctx context.Context, workspaceID string) (*CurrentWorkspaceOutputs, error) {
	ctx, span := tracer.Start(ctx, "svc.GetCurrentWorkspaceOutputs")
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	workspace, err := s.getWorkspaceByID(ctx, workspaceID)
	if err != nil {
		if errors.ErrorCode(err) == errors.ENotFound {
			return nil, caller.UnauthorizedError(ctx, false)
		}
		return nil, err
	}

	// Output visibility comes first so a denied caller can't tell whether the workspace has a state version.
	if err = s.requireWorkspaceOutputVisibilityAccess(ctx, caller, workspace); err != nil {
		return nil, err
	}

	result := &CurrentWorkspaceOutputs{
		WorkspaceID:    workspace.Metadata.ID,
		WorkspacePath:  workspace.FullPath,
		StateVersionID: workspace.CurrentStateVersionID,
	}

	if workspace.CurrentStateVersionID == "" {
		return result, nil
	}

	result.Outputs, err = s.listStateVersionOutputs(ctx, caller, workspace.CurrentStateVersionID, workspaceID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list state version outputs", errors.WithSpan(span))
	}

	return result, nil
}

func (s *service) GetStateVersionInventory(ctx context.Context, stateVersion *models.StateVersion) (*StateVersionInventory, error) {
	ctx, span := tracer.Start(ctx, "svc.GetStateVersionInventory")
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	err = caller.RequirePermission(ctx, models.ViewStateVersionPermission, auth.WithWorkspaceID(stateVersion.WorkspaceID))
	if err != nil {
		return nil, err
	}

	reader, err := s.artifactStore.GetStateVersion(ctx, stateVersion)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get state version", errors.WithSpan(span))
	}
	defer reader.Close()

	var state stateV4
	if err := json.NewDecoder(reader).Decode(&state); err != nil {
		return nil, errors.Wrap(err, "failed to unmarshal decoded data", errors.WithSpan(span))
	}

	if state.Version != version4 {
		return nil, errors.New("expected stateVersionV4, got %d", state.Version, errors.WithSpan(span))
	}

	// Extract resources
	resources := []*StateVersionResource{}
	for _, r := range state.Resources {
		resource := StateVersionResource{
			Mode:   r.Mode,
			Type:   r.Type,
			Name:   r.Name,
			Module: r.Module,
		}

		if resource.Module == "" {
			resource.Module = "root"
		}

		// The state is uploaded by clients and its provider addresses aren't validated on upload, so a
		// malformed one is invalid input rather than an internal error. The code lets the message reach
		// the caller instead of being masked as an internal error.
		startIndex := strings.Index(r.ProviderConfig, "[\"")
		if startIndex == -1 {
			return nil, errors.New(
				"invalid provider config encountered when parsing state version resources %s", r.ProviderConfig,
				errors.WithErrorCode(errors.EInvalid), errors.WithSpan(span))
		}
		endIndex := strings.LastIndex(r.ProviderConfig, "\"]")
		if endIndex < startIndex+2 {
			return nil, errors.New(
				"invalid provider config encountered when parsing state version resources %s", r.ProviderConfig,
				errors.WithErrorCode(errors.EInvalid), errors.WithSpan(span))
		}

		resource.Provider = r.ProviderConfig[startIndex+2 : endIndex]

		resources = append(resources, &resource)
	}

	// Extract dependencies
	dependencies := []*StateVersionDependency{}
	for _, r := range state.Resources {
		if r.ProviderConfig == tharsisTerraformProviderConfig && r.Type == tharsisWorkspaceOutputsDatasourceName && len(r.Instances) > 0 {
			attributes := map[string]interface{}{}
			if err := json.Unmarshal(r.Instances[0].AttributesRaw, &attributes); err != nil {
				return nil, errors.Wrap(err, "failed to unmarshal attributes for tharsis terraform provider", errors.WithSpan(span))
			}

			fullPathVal, exists := attributes["full_path"]
			if !exists {
				return nil, errors.New("full_path attribute missing from %s resource %s", r.Type, r.Name, errors.WithSpan(span))
			}

			stateVersionIDVal, exists := attributes["state_version_id"]
			if !exists {
				return nil, errors.New("state_version_id attribute missing from %s resource %s", r.Type, r.Name, errors.WithSpan(span))
			}

			workspaceIDVal, exists := attributes["workspace_id"]
			if !exists {
				return nil, errors.New("workspace_id attribute missing from %s resource %s", r.Type, r.Name, errors.WithSpan(span))
			}

			// Skip resources with nil attribute values (e.g., stale data source references).
			if fullPathVal == nil || stateVersionIDVal == nil || workspaceIDVal == nil {
				continue
			}

			fullPath, ok := fullPathVal.(string)
			if !ok {
				return nil, errors.New("full_path attribute is not a string in %s resource %s", r.Type, r.Name, errors.WithSpan(span))
			}

			stateVersionID, ok := stateVersionIDVal.(string)
			if !ok {
				return nil, errors.New("state_version_id attribute is not a string in %s resource %s", r.Type, r.Name, errors.WithSpan(span))
			}

			workspaceID, ok := workspaceIDVal.(string)
			if !ok {
				return nil, errors.New("workspace_id attribute is not a string in %s resource %s", r.Type, r.Name, errors.WithSpan(span))
			}

			dependencies = append(dependencies, &StateVersionDependency{
				WorkspacePath:  fullPath,
				WorkspaceID:    gid.FromGlobalID(workspaceID),
				StateVersionID: gid.FromGlobalID(stateVersionID),
			})
		}
	}

	// Extract check results
	checkResults := []*corerun.CheckResult{}
	for _, cr := range state.CheckResults {
		// Exclude variable check results
		if cr.ObjectKind == "var" {
			continue
		}

		objects := []corerun.CheckResultObject{}
		for _, obj := range cr.Objects {
			objects = append(objects, corerun.CheckResultObject{
				Address:         obj.ObjectAddr,
				Status:          corerun.NormalizeCheckStatus(obj.Status),
				FailureMessages: obj.FailureMessages,
			})
		}
		checkResults = append(checkResults, &corerun.CheckResult{
			Name:    cr.ConfigAddr,
			Status:  corerun.NormalizeCheckStatus(cr.Status),
			Objects: objects,
		})
	}

	return &StateVersionInventory{
		Resources:    resources,
		Dependencies: dependencies,
		CheckResults: checkResults,
	}, nil
}

func (s *service) CreateStateVersion(ctx context.Context, stateVersion *models.StateVersion, data string, jsonData *string) (*models.StateVersion, error) {
	ctx, span := tracer.Start(ctx, "svc.CreateStateVersion")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	err = requireStateVersionWritePermission(ctx, caller, stateVersion)
	if err != nil {
		return nil, err
	}

	var run *models.Run
	if stateVersion.RunID != nil {
		if run, err = s.getApplyingRun(ctx, stateVersion); err != nil {
			return nil, err
		}
	}

	// We need to decode the base64 encoded string
	decoded, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return nil, errors.Wrap(err, "failed to decoded base64-encoded state version",
			errors.WithErrorCode(errors.EInvalid), errors.WithSpan(span))
	}

	// Decode and validate the state, and pre-compute which outputs to persist,
	// before opening the DB transaction. Filtering ahead of time keeps the
	// transaction short: only the already-approved outputs are written inside
	// it, rather than decoding and enforcing limits while holding a DB
	// connection.
	stateSHA256 := sha256.Sum256(decoded)

	var state stateV4
	if err = json.Unmarshal(decoded, &state); err != nil {
		return nil, errors.New("failed to unmarshal decoded data: %s", err, errors.WithErrorCode(errors.EInvalid), errors.WithSpan(span))
	}
	if state.Version != version4 {
		return nil, errors.New("expected stateVersionV4, got %d", state.Version, errors.WithErrorCode(errors.EInvalid), errors.WithSpan(span))
	}

	// jsonData is the optional "terraform show -json" rendering of the same state, base64 encoded like
	// data. Decoding it here, before anything is written, means a malformed payload costs nothing.
	var decodedJSON []byte
	if jsonData != nil && *jsonData != "" {
		decodedJSON, err = base64.StdEncoding.DecodeString(*jsonData)
		if err != nil {
			return nil, errors.Wrap(err, "failed to decode base64-encoded state version JSON",
				errors.WithErrorCode(errors.EInvalid), errors.WithSpan(span))
		}
	}

	// Collect limit violations. Outputs that violate a limit are not persisted
	// as individually fetchable outputs, but the full state blob is still
	// uploaded below. Failing to upload the state would corrupt the workspace
	// because infrastructure changes have already been applied at this point.
	var limitErrors error

	// Look up the max-outputs-per-state-version limit value. This is a read, so
	// it does not need the transaction. We fetch the value directly (rather than
	// using limitChecker.CheckLimit) because enforcement keeps up to that many
	// outputs, so we need the number itself. If this lookup fails, we log it and
	// treat it as "no limit configured" rather than aborting: a failure here
	// usually indicates a broader DB issue, in which case the subsequent writes
	// in this function (state version, workspace update, outputs) will likely
	// fail too and surface a real error; aborting early here would only pay off
	// in the narrower case where this lookup fails but every later DB write
	// still succeeds. This is an intentional deviation from limitChecker.CheckLimit's
	// fail-closed pattern — fail-open is acceptable here because state must always
	// be persisted after an apply.
	outputCountLimit, limitErr := s.dbClient.ResourceLimits.GetResourceLimit(ctx, string(limits.ResourceLimitOutputsPerStateVersion))
	if limitErr != nil {
		s.logger.WithContextFields(ctx).Errorf(
			"failed to look up %s; skipping output count enforcement for this state version: %v",
			limits.ResourceLimitOutputsPerStateVersion, limitErr,
		)
		outputCountLimit = nil
	}

	// Sort output names so enforcement is deterministic: map iteration order in
	// Go is randomized, so without sorting, "the first N outputs" would be a
	// different set on every run. Sorting by name guarantees the same outputs
	// are kept each time.
	outputNames := make([]string, 0, len(state.RootOutputs))
	for outputName := range state.RootOutputs {
		outputNames = append(outputNames, outputName)
	}
	sort.Strings(outputNames)

	// Build the filtered list of outputs to persist. StateVersionID is filled in
	// later, once the state version has been created inside the transaction.
	outputsToStore := make([]models.StateVersionOutput, 0, len(outputNames))
	for _, outputName := range outputNames {
		outputInfo := state.RootOutputs[outputName]

		// Skip an output that exceeds the size limit. The value is still present
		// in the uploaded state blob; it is only omitted from the individually
		// fetchable outputs returned over the size-limited gRPC transport.
		// Oversized outputs do not consume a slot toward the count limit.
		if len(outputInfo.ValueRaw) > maxStateVersionOutputSizeBytes {
			limitErrors = goerrors.Join(limitErrors, fmt.Errorf(
				"output %q size %d exceeds maximum allowed size of %d bytes", outputName, len(outputInfo.ValueRaw), maxStateVersionOutputSizeBytes,
			))
			continue
		}

		// Enforce the count limit: keep up to outputCountLimit.Value size-valid
		// outputs (in sorted order) and skip the rest. The skipped values remain
		// in the uploaded state blob; they are only omitted from the individually
		// fetchable outputs.
		if outputCountLimit != nil && len(outputsToStore) >= outputCountLimit.Value {
			continue
		}

		outputsToStore = append(outputsToStore, models.StateVersionOutput{
			Name:      outputName,
			Value:     outputInfo.ValueRaw,
			Type:      outputInfo.ValueTypeRaw,
			Sensitive: outputInfo.Sensitive,
		})
	}

	// Report a count-limit violation if the total number of outputs (including
	// oversized ones) exceeds the configured limit.
	if outputCountLimit != nil && len(state.RootOutputs) > outputCountLimit.Value {
		limitErrors = goerrors.Join(limitErrors, fmt.Errorf(
			"state version has %d outputs, exceeding the limit of %d; kept the first %d sorted by name",
			len(state.RootOutputs), outputCountLimit.Value, len(outputsToStore),
		))
	}

	var jsonRetainFn db.RetainObjectRefFunc
	if decodedJSON != nil {
		retainFn, jsonKey, jsonErr := s.artifactStore.UploadStateVersionJSON(ctx, stateVersion, bytes.NewBuffer(decodedJSON))
		if jsonErr != nil {
			return nil, errors.Wrap(jsonErr, "failed to write state version JSON to object storage", errors.WithSpan(span))
		}
		jsonRetainFn = retainFn
		stateVersion.JSONObjectStoreKey = &jsonKey
	}

	// Upload before the transaction so the pending ref is committed immediately.
	// If the TX rolls back, the janitor will clean up the orphaned S3 object.
	svRetainFn, svKey, err := s.artifactStore.UploadStateVersion(ctx, stateVersion, bytes.NewBuffer(decoded))
	if err != nil {
		return nil, errors.Wrap(err, "Failed to write state version to object storage", errors.WithSpan(span))
	}
	stateVersion.ObjectStoreKey = svKey

	lockFile := s.prepareLockFilePromotion(ctx, stateVersion, run)

	// Wrap a transaction around persisting the state version and the state version outputs.
	txContext, err := s.dbClient.Transactions.BeginTx(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin DB transaction", errors.WithSpan(span))
	}

	defer func() {
		if txErr := s.dbClient.Transactions.RollbackTx(txContext); txErr != nil {
			s.logger.WithContextFields(ctx).Errorf("failed to rollback tx for CreateStateVersion: %v", txErr)
		}
	}()

	// Update the CreatedBy field since a state version could be created manually.
	stateVersion.CreatedBy = caller.GetActor()

	createdStateVersion, err := s.dbClient.StateVersions.CreateStateVersion(txContext, stateVersion)
	if err != nil {
		return nil, errors.Wrap(err, "failed to create state version", errors.WithSpan(span))
	}

	if err = svRetainFn(txContext, createdStateVersion.Metadata.ID); err != nil {
		return nil, errors.Wrap(err, "failed to link state version object store ref", errors.WithSpan(span))
	}

	if jsonRetainFn != nil {
		if err = jsonRetainFn(txContext, createdStateVersion.Metadata.ID); err != nil {
			return nil, errors.Wrap(err, "failed to link state version JSON object store ref", errors.WithSpan(span))
		}
	}

	// Get the number of recent state versions for this workspace to check whether we just violated the limit.
	recentStateVersions, err := s.dbClient.StateVersions.GetStateVersions(txContext, &db.GetStateVersionsInput{
		Filter: &db.StateVersionFilter{
			TimeRangeStart: ptr.Time(createdStateVersion.Metadata.CreationTimestamp.Add(-limits.ResourceLimitTimePeriod)),
			WorkspaceID:    &stateVersion.WorkspaceID,
		},
		PaginationOptions: &pagination.Options{
			First: ptr.Int32(0),
		},
	})
	if err != nil {
		return nil, errors.Wrap(err, "failed to get workspace's state versions", errors.WithSpan(span))
	}
	if err = s.limitChecker.CheckLimit(txContext,
		limits.ResourceLimitStateVersionsPerWorkspacePerTimePeriod, recentStateVersions.PageInfo.TotalCount); err != nil {
		return nil, errors.Wrap(err, "limit check failed", errors.WithSpan(span))
	}

	// Update the current state version field on the workspace.
	// This is a read-only operation, so there's no need to use the transaction context.
	workspace, wErr := s.getWorkspaceByID(ctx, createdStateVersion.WorkspaceID)
	if wErr != nil {
		return nil, errors.Wrap(wErr, "failed to get workspace by ID", errors.WithSpan(span))
	}

	previousStateVersionID := workspace.CurrentStateVersionID
	workspace.DirtyState = false
	workspace.CurrentStateVersionID = createdStateVersion.Metadata.ID

	if err = s.promoteLockFile(txContext, workspace, lockFile); err != nil {
		return nil, errors.Wrap(err, "failed to promote dependency lock file", errors.WithSpan(span))
	}

	// Update the workspace and ignore the returned model since its not needed.
	_, err = s.dbClient.Workspaces.UpdateWorkspace(txContext, workspace)
	if err != nil {
		return nil, errors.Wrap(err, "failed to update workspace", errors.WithSpan(span))
	}

	// Persist the pre-filtered outputs. All decoding and limit enforcement was
	// done before the transaction was opened; here we only write the approved
	// outputs, keeping the transaction short.
	for i := range outputsToStore {
		outputsToStore[i].StateVersionID = createdStateVersion.Metadata.ID

		// There's nothing that needs to be done with the stored new output, so ignore it.
		if _, err = s.dbClient.StateVersionOutputs.CreateStateVersionOutput(txContext, &outputsToStore[i]); err != nil {
			return nil, errors.Wrap(err, "failed to create state version output", errors.WithSpan(span))
		}
	}

	if err = audit.CreateAuditEvent(txContext, s.dbClient, audit.StateVersionCreate(workspace, createdStateVersion, previousStateVersionID, audit.StateContent{
		SHA256:  stateSHA256[:],
		Size:    int64(len(decoded)),
		Serial:  state.Serial,
		Lineage: state.Lineage,
	})); err != nil {
		return nil, errors.Wrap(err, "failed to create audit event", errors.WithSpan(span))
	}

	// Commit the transaction here.  If the upload fails, the transaction will be aborted.
	if err := s.dbClient.Transactions.CommitTx(txContext); err != nil {
		return nil, errors.Wrap(err, "failed to commit DB transaction", errors.WithSpan(span))
	}

	// Return limit violations after the state version is safely persisted. The
	// state version is not returned here (unlike other successful paths) even
	// though it was created: the gRPC server handler and generated client stub
	// both discard the response value whenever err is non-nil, so no caller can
	// ever observe a non-nil value on this path. Returning it would only be
	// meaningful if a caller could receive both a value and an error together,
	// which isn't supported without a proto/API change (see MR discussion).
	if limitErrors != nil {
		return nil, errors.New(
			"%s: %s", coreworkspace.StateVersionOutputLimitViolationMsg, limitErrors.Error(),
			errors.WithErrorCode(errors.EInvalid),
		)
	}

	return createdStateVersion, nil
}

func (s *service) GetStateVersionByID(ctx context.Context, stateVersionID string) (*models.StateVersion, error) {
	ctx, span := tracer.Start(ctx, "svc.GetStateVersion")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	sv, err := s.dbClient.StateVersions.GetStateVersionByID(ctx, stateVersionID)
	if err != nil {
		return nil, errors.Wrap(
			err,
			"Failed to query state version from the database", errors.WithSpan(span))
	}

	if sv == nil {
		return nil, caller.UnauthorizedError(ctx, false)
	}

	err = caller.RequirePermission(ctx, models.ViewStateVersionPermission, auth.WithWorkspaceID(sv.WorkspaceID))
	if err != nil {
		return nil, err
	}

	return sv, nil
}

func (s *service) GetStateVersions(ctx context.Context, input *GetStateVersionsInput) (*db.StateVersionsResult, error) {
	ctx, span := tracer.Start(ctx, "svc.GetStateVersions")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	err = caller.RequirePermission(ctx, models.ViewStateVersionPermission, auth.WithWorkspaceID(input.Workspace.Metadata.ID))
	if err != nil {
		return nil, err
	}

	return s.dbClient.StateVersions.GetStateVersions(ctx, &db.GetStateVersionsInput{
		Sort:              input.Sort,
		PaginationOptions: input.PaginationOptions,
		Filter: &db.StateVersionFilter{
			WorkspaceID: &input.Workspace.Metadata.ID,
		},
	})
}

// GetDependencyLockFile returns the workspace's .terraform.lock.hcl: the lock of the providers that wrote its
// current state. Its read permission therefore matches the state version's.
func (s *service) GetDependencyLockFile(ctx context.Context, workspaceID string) (io.ReadCloser, error) {
	ctx, span := tracer.Start(ctx, "svc.GetDependencyLockFile")
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	err = caller.RequirePermission(ctx, models.ViewStateVersionPermission, auth.WithWorkspaceID(workspaceID))
	if err != nil {
		return nil, err
	}

	workspace, err := s.getWorkspaceByID(ctx, workspaceID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get workspace", errors.WithSpan(span))
	}

	if workspace.DependencyLockFileObjectStoreKey == nil {
		return nil, errors.New("workspace has no dependency lock file", errors.WithErrorCode(errors.ENotFound), errors.WithSpan(span))
	}

	reader, err := s.artifactStore.GetDependencyLockFile(ctx, *workspace.DependencyLockFileObjectStoreKey)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get dependency lock file", errors.WithSpan(span))
	}

	return reader, nil
}

// GetStateVersionContent returns the contents of the state version file
func (s *service) GetStateVersionContent(ctx context.Context, stateVersionID string) (io.ReadCloser, error) {
	ctx, span := tracer.Start(ctx, "svc.GetStateVersionContent")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	sv, err := s.dbClient.StateVersions.GetStateVersionByID(ctx, stateVersionID)
	if err != nil {
		return nil, errors.Wrap(
			err,
			"Failed to query state version from the database", errors.WithSpan(span))
	}

	if sv == nil {
		return nil, caller.UnauthorizedError(ctx, false)
	}

	err = caller.RequirePermission(ctx, models.ViewStateVersionDataPermission, auth.WithWorkspaceID(sv.WorkspaceID))
	if err != nil {
		return nil, err
	}

	result, err := s.artifactStore.GetStateVersion(ctx, sv)
	if err != nil {
		return nil, errors.Wrap(
			err,
			"Failed to get state version from artifact store", errors.WithSpan(span))
	}

	return result, nil
}

// UploadStateVersionJSON stores the "terraform show -json" rendering of a state version that already
// exists. It is a separate request from CreateStateVersion on purpose: that call carries the raw state
// base64-encoded inside a single gRPC message, so bundling a second, typically larger, payload into it
// would halve the state size the transport can carry and would couple the two — an oversized rendering
// would fail the write of the state itself, at a point where infrastructure has already changed.
func (s *service) UploadStateVersionJSON(ctx context.Context, stateVersionID string, reader io.Reader) error {
	ctx, span := tracer.Start(ctx, "svc.UploadStateVersionJSON")
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return err
	}

	sv, err := s.dbClient.StateVersions.GetStateVersionByID(ctx, stateVersionID)
	if err != nil {
		return errors.Wrap(err, "failed to query state version from the database", errors.WithSpan(span))
	}

	if sv == nil {
		return caller.UnauthorizedError(ctx, false)
	}

	// Writing the rendering is part of recording state, so it takes the same permission as creating the
	// state version rather than a weaker view permission.
	if err = requireStateVersionWritePermission(ctx, caller, sv); err != nil {
		return err
	}

	// Upload before the transaction so the pending ref is committed immediately. If the transaction
	// rolls back, the janitor collects the orphaned object.
	retainFn, key, err := s.artifactStore.UploadStateVersionJSON(ctx, sv, reader)
	if err != nil {
		return errors.Wrap(err, "failed to write state version JSON to object storage", errors.WithSpan(span))
	}

	sv.JSONObjectStoreKey = &key

	// Recording the key and retaining the object have to happen together: a key with no ref would let
	// the janitor collect an object the row still points at, and a ref with no key would leak an object
	// nothing can reach.
	txContext, err := s.dbClient.Transactions.BeginTx(ctx)
	if err != nil {
		return errors.Wrap(err, "failed to begin DB transaction", errors.WithSpan(span))
	}

	defer func() {
		if txErr := s.dbClient.Transactions.RollbackTx(txContext); txErr != nil {
			s.logger.WithContextFields(ctx).Errorf("failed to rollback tx for UploadStateVersionJSON: %v", txErr)
		}
	}()

	if _, err = s.dbClient.StateVersions.UpdateStateVersion(txContext, sv); err != nil {
		return errors.Wrap(err, "failed to update state version", errors.WithSpan(span))
	}

	if err = retainFn(txContext, sv.Metadata.ID); err != nil {
		return errors.Wrap(err, "failed to link state version JSON object store ref", errors.WithSpan(span))
	}

	if err = s.dbClient.Transactions.CommitTx(txContext); err != nil {
		return errors.Wrap(err, "failed to commit DB transaction", errors.WithSpan(span))
	}

	return nil
}

func (s *service) GetStateVersionJSONContent(ctx context.Context, stateVersionID string) (io.ReadCloser, error) {
	ctx, span := tracer.Start(ctx, "svc.GetStateVersionJSONContent")
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	sv, err := s.dbClient.StateVersions.GetStateVersionByID(ctx, stateVersionID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to query state version from the database", errors.WithSpan(span))
	}

	if sv == nil {
		return nil, caller.UnauthorizedError(ctx, false)
	}

	if err = caller.RequirePermission(ctx, models.ViewStateVersionDataPermission, auth.WithWorkspaceID(sv.WorkspaceID)); err != nil {
		return nil, err
	}

	// A missing rendering is an expected state, not a failure: it means nothing ever uploaded one. It
	// surfaces as ENotFound so callers can distinguish "no rendering" from a storage error and decide
	// for themselves whether to fall back.
	if sv.JSONObjectStoreKey == nil {
		return nil, errors.New(
			"state version with ID %s has no JSON rendering", stateVersionID,
			errors.WithErrorCode(errors.ENotFound), errors.WithSpan(span),
		)
	}

	result, err := s.artifactStore.GetStateVersionJSON(ctx, sv)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get state version JSON from artifact store", errors.WithSpan(span))
	}

	return result, nil
}

func (s *service) GetWorkspaceAssessmentByID(ctx context.Context, id string) (*models.WorkspaceAssessment, error) {
	ctx, span := tracer.Start(ctx, "svc.GetWorkspaceAssessmentByID")
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	assessment, err := s.dbClient.WorkspaceAssessments.GetWorkspaceAssessmentByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if assessment == nil {
		return nil, caller.UnauthorizedError(ctx, false)
	}

	if err = caller.RequirePermission(ctx, models.ViewWorkspacePermission, auth.WithWorkspaceID(assessment.WorkspaceID)); err != nil {
		return nil, err
	}

	return assessment, nil
}

func (s *service) GetWorkspaceAssessmentsByWorkspaceIDs(ctx context.Context, idList []string) ([]models.WorkspaceAssessment, error) {
	ctx, span := tracer.Start(ctx, "svc.GetWorkspaceAssessmentsByWorkspaceIDs")
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	result, err := s.dbClient.WorkspaceAssessments.GetWorkspaceAssessments(ctx, &db.GetWorkspaceAssessmentsInput{
		Filter: &db.WorkspaceAssessmentFilter{
			WorkspaceIDs: idList,
		},
	})
	if err != nil {
		return nil, errors.Wrap(
			err,
			"Failed to get workspace assessments",
			errors.WithSpan(span),
		)
	}

	for _, a := range result.WorkspaceAssessments {
		err = caller.RequirePermission(ctx, models.ViewWorkspacePermission, auth.WithWorkspaceID(a.WorkspaceID))
		if err != nil {
			return nil, err
		}
	}

	return result.WorkspaceAssessments, nil
}

func (s *service) GetStateVersionsByIDs(ctx context.Context,
	idList []string,
) ([]models.StateVersion, error) {
	ctx, span := tracer.Start(ctx, "svc.GetStateVersionsByIDs")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	result, err := s.dbClient.StateVersions.GetStateVersions(ctx, &db.GetStateVersionsInput{
		Filter: &db.StateVersionFilter{
			StateVersionIDs: idList,
		},
	})
	if err != nil {
		return nil, errors.Wrap(
			err,
			"Failed to get state versions", errors.WithSpan(span))
	}

	// State versions the caller can't view are left out rather than failing the whole request, so one
	// inaccessible ID in a batch doesn't hide the rest.
	var stateVersions []models.StateVersion
	for _, sv := range result.StateVersions {
		err = caller.RequirePermission(ctx, models.ViewStateVersionPermission, auth.WithWorkspaceID(sv.WorkspaceID))
		if code := errors.ErrorCode(err); err != nil && code != errors.EForbidden && code != errors.ENotFound {
			return nil, err
		}
		if err == nil {
			stateVersions = append(stateVersions, sv)
		}
	}

	return stateVersions, nil
}

func (s *service) GetConfigurationVersionContent(ctx context.Context, configurationVersionID string) (*GetConfigurationVersionContentOutput, error) {
	ctx, span := tracer.Start(ctx, "svc.GetConfigurationVersionContent")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	cv, err := s.GetConfigurationVersionByID(ctx, configurationVersionID)
	if err != nil {
		return nil, err
	}

	body, contentLength, err := s.artifactStore.GetConfigurationVersion(ctx, cv)
	if err != nil {
		return nil, errors.Wrap(
			err,
			"Failed to get configuration version from artifact store", errors.WithSpan(span))
	}

	return &GetConfigurationVersionContentOutput{
		Body:          body,
		ContentLength: contentLength,
	}, nil
}

// CreateConfigurationVersion creates a new configuration version
func (s *service) CreateConfigurationVersion(ctx context.Context, options *CreateConfigurationVersionInput) (*models.ConfigurationVersion, error) {
	ctx, span := tracer.Start(ctx, "svc.CreateConfigurationVersion")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	err = caller.RequirePermission(ctx, models.CreateConfigurationVersionPermission, auth.WithWorkspaceID(options.WorkspaceID))
	if err != nil {
		return nil, err
	}

	// Wrap a transaction around persisting the new configuration version.
	txContext, err := s.dbClient.Transactions.BeginTx(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin DB transaction", errors.WithSpan(span))
	}

	defer func() {
		if txErr := s.dbClient.Transactions.RollbackTx(txContext); txErr != nil {
			s.logger.WithContextFields(ctx).Errorf("failed to rollback tx for CreateConfigurationVersion: %v", txErr)
		}
	}()

	cv, err := s.dbClient.ConfigurationVersions.CreateConfigurationVersion(txContext, models.ConfigurationVersion{
		VCSEventID:  options.VCSEventID,
		WorkspaceID: options.WorkspaceID,
		Speculative: options.Speculative,
		Status:      models.ConfigurationPending,
		CreatedBy:   caller.GetActor(),
	})
	if err != nil {
		return nil, errors.Wrap(err, "failed to create configuration version", errors.WithSpan(span))
	}

	// Get the number of recent configuration versions for this workspace to check whether we just violated the limit.
	recentCVs, err := s.dbClient.ConfigurationVersions.GetConfigurationVersions(txContext, &db.GetConfigurationVersionsInput{
		Filter: &db.ConfigurationVersionFilter{
			TimeRangeStart: ptr.Time(cv.Metadata.CreationTimestamp.Add(-limits.ResourceLimitTimePeriod)),
			WorkspaceID:    &options.WorkspaceID,
		},
		PaginationOptions: &pagination.Options{
			First: ptr.Int32(0),
		},
	})
	if err != nil {
		return nil, errors.Wrap(err, "failed to get workspace's configuration versions", errors.WithSpan(span))
	}
	if err = s.limitChecker.CheckLimit(txContext,
		limits.ResourceLimitConfigurationVersionsPerWorkspacePerTimePeriod, recentCVs.PageInfo.TotalCount); err != nil {
		return nil, errors.Wrap(err, "limit check failed", errors.WithSpan(span))
	}

	// Commit the transaction here.
	if err := s.dbClient.Transactions.CommitTx(txContext); err != nil {
		return nil, errors.Wrap(err, "failed to commit DB transaction", errors.WithSpan(span))
	}

	s.logger.WithContextFields(ctx).Infow("Created a configuration version.",
		"workspaceID", options.WorkspaceID,
		"configurationVersionID", cv.Metadata.ID,
	)
	return cv, nil
}

// GetConfigurationVersionByID returns a tfe configuration version
func (s *service) GetConfigurationVersionByID(ctx context.Context, configurationVersionID string) (*models.ConfigurationVersion, error) {
	ctx, span := tracer.Start(ctx, "svc.GetConfigurationVersionByID")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	cv, err := s.dbClient.ConfigurationVersions.GetConfigurationVersionByID(ctx, configurationVersionID)
	if err != nil {
		return nil, errors.Wrap(
			err,
			"Failed to get configuration version", errors.WithSpan(span))
	}

	if cv == nil {
		return nil, caller.UnauthorizedError(ctx, false)
	}

	err = caller.RequirePermission(ctx, models.ViewConfigurationVersionPermission, auth.WithWorkspaceID(cv.WorkspaceID))
	if err != nil {
		return nil, err
	}

	return cv, nil
}

func (s *service) GetConfigurationVersionsByIDs(ctx context.Context, idList []string) ([]models.ConfigurationVersion, error) {
	ctx, span := tracer.Start(ctx, "svc.GetConfigurationVersionsByIDs")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	result, err := s.dbClient.ConfigurationVersions.GetConfigurationVersions(ctx, &db.GetConfigurationVersionsInput{
		Filter: &db.ConfigurationVersionFilter{
			ConfigurationVersionIDs: idList,
		},
	})
	if err != nil {
		return nil, errors.Wrap(
			err,
			"Failed to get configuration versions", errors.WithSpan(span))
	}

	// Configuration versions the caller can't view are left out rather than failing the whole request, so one
	// inaccessible ID in a batch doesn't hide the rest.
	var configurationVersions []models.ConfigurationVersion
	for _, cv := range result.ConfigurationVersions {
		err = caller.RequirePermission(ctx, models.ViewConfigurationVersionPermission, auth.WithWorkspaceID(cv.WorkspaceID))
		if code := errors.ErrorCode(err); err != nil && code != errors.EForbidden && code != errors.ENotFound {
			return nil, err
		}
		if err == nil {
			configurationVersions = append(configurationVersions, cv)
		}
	}

	return configurationVersions, nil
}

// UploadConfigurationVersion uploads a new configuration version file
func (s *service) UploadConfigurationVersion(ctx context.Context, configurationVersionID string, reader io.Reader) error {
	ctx, span := tracer.Start(ctx, "svc.UploadConfigurationVersion")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return err
	}

	cv, err := s.GetConfigurationVersionByID(ctx, configurationVersionID)
	if err != nil {
		return err
	}

	err = caller.RequirePermission(ctx, models.UpdateConfigurationVersionPermission, auth.WithWorkspaceID(cv.WorkspaceID))
	if err != nil {
		return err
	}

	if cv.Status != models.ConfigurationPending {
		return errors.New(
			"configuration version is already uploaded",
			errors.WithErrorCode(errors.EConflict),
			errors.WithSpan(span),
		)
	}

	cvTRN, err := trn.TypeConfigurationVersion.Parse(cv.Metadata.TRN)
	if err != nil {
		return errors.Wrap(err, "failed to parse configuration version TRN", errors.WithSpan(span))
	}

	checksum := sha256.New()
	counter := &byteCounter{}
	cvRetainFn, cvKey, err := s.artifactStore.UploadConfigurationVersion(ctx, cv,
		io.TeeReader(reader, io.MultiWriter(checksum, counter)))
	if err != nil {
		return errors.Wrap(err, "Failed to write configuration version to object storage", errors.WithSpan(span))
	}

	cv.ObjectStoreKey = cvKey
	// Update status of configuration version to uploaded
	cv.Status = models.ConfigurationUploaded

	txContext, err := s.dbClient.Transactions.BeginTx(ctx)
	if err != nil {
		return errors.Wrap(err, "failed to begin DB transaction", errors.WithSpan(span))
	}
	defer func() {
		if txErr := s.dbClient.Transactions.RollbackTx(txContext); txErr != nil {
			s.logger.WithContextFields(ctx).Errorf("failed to rollback tx for UploadConfigurationVersion: %v", txErr)
		}
	}()

	if _, err := s.dbClient.ConfigurationVersions.UpdateConfigurationVersion(txContext, *cv); err != nil {
		return errors.Wrap(
			err,
			"Failed to to update configuration version", errors.WithSpan(span))
	}

	if err := cvRetainFn(txContext, cv.Metadata.ID); err != nil {
		return errors.Wrap(err, "failed to link configuration version object store ref", errors.WithSpan(span))
	}

	if err := audit.CreateAuditEvent(txContext, s.dbClient,
		audit.ConfigurationVersionUpload(cv, cvTRN.ParentPath(), checksum.Sum(nil), counter.n)); err != nil {
		return errors.Wrap(err, "failed to create audit event", errors.WithSpan(span))
	}

	if err := s.dbClient.Transactions.CommitTx(txContext); err != nil {
		return errors.Wrap(err, "failed to commit DB transaction", errors.WithSpan(span))
	}

	return nil
}

func (s *service) GetStateVersionOutputByID(ctx context.Context, id string) (*models.StateVersionOutput, error) {
	ctx, span := tracer.Start(ctx, "svc.GetStateVersionOutputByID")
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	output, err := s.dbClient.StateVersionOutputs.GetStateVersionOutputByID(ctx, id)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get state version output", errors.WithSpan(span))
	}

	if output == nil {
		return nil, caller.UnauthorizedError(ctx, false)
	}

	stateVersion, err := s.getStateVersionByID(ctx, output.StateVersionID)
	if err != nil {
		if errors.ErrorCode(err) == errors.ENotFound {
			return nil, caller.UnauthorizedError(ctx, false)
		}
		return nil, err
	}

	workspace, err := s.getWorkspaceByID(ctx, stateVersion.WorkspaceID)
	if err != nil {
		if errors.ErrorCode(err) == errors.ENotFound {
			return nil, caller.UnauthorizedError(ctx, false)
		}
		return nil, err
	}

	if err = s.requireWorkspaceOutputVisibilityAccess(ctx, caller, workspace); err != nil {
		return nil, err
	}

	if err = s.redactSensitiveOutputsWithoutAccess(ctx, caller, stateVersion.WorkspaceID, []*models.StateVersionOutput{output}); err != nil {
		return nil, err
	}

	return output, nil
}

func (s *service) GetStateVersionOutputs(ctx context.Context, stateVersionID string) ([]models.StateVersionOutput, error) {
	ctx, span := tracer.Start(ctx, "svc.GetStateVersionOutputs")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	sv, err := s.getStateVersionByID(ctx, stateVersionID)
	if err != nil {
		if errors.ErrorCode(err) == errors.ENotFound {
			return nil, caller.UnauthorizedError(ctx, false)
		}
		return nil, err
	}

	workspace, err := s.getWorkspaceByID(ctx, sv.WorkspaceID)
	if err != nil {
		if errors.ErrorCode(err) == errors.ENotFound {
			return nil, caller.UnauthorizedError(ctx, false)
		}
		return nil, err
	}

	if err = s.requireWorkspaceOutputVisibilityAccess(ctx, caller, workspace); err != nil {
		return nil, err
	}

	return s.listStateVersionOutputs(ctx, caller, stateVersionID, sv.WorkspaceID)
}

// GetRunnerTagsSetting returns the (inherited or direct) runner tags setting for a workspace.
func (s *service) GetRunnerTagsSetting(ctx context.Context, workspace *models.Workspace) (*namespace.RunnerTagsSetting, error) {
	ctx, span := tracer.Start(ctx, "svc.GetRunnerTagsSetting")
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	err = caller.RequirePermission(ctx, models.ViewWorkspacePermission, auth.WithNamespacePath(workspace.FullPath))
	if err != nil {
		return nil, err
	}

	return s.inheritedSettingsResolver.GetRunnerTags(ctx, workspace)
}

// GetDetectionEnabledSetting returns the (inherited or direct) setting for a group.
func (s *service) GetDriftDetectionEnabledSetting(ctx context.Context, workspace *models.Workspace) (*namespace.DriftDetectionEnabledSetting, error) {
	ctx, span := tracer.Start(ctx, "svc.GetDriftDetectionEnabledSetting")
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	err = caller.RequirePermission(ctx, models.ViewWorkspacePermission, auth.WithNamespacePath(workspace.FullPath))
	if err != nil {
		return nil, err
	}

	return s.inheritedSettingsResolver.GetDriftDetectionEnabled(ctx, workspace)
}

// GetProviderMirrorEnabledSetting returns the (inherited or direct) provider mirror setting for a workspace.
func (s *service) GetProviderMirrorEnabledSetting(ctx context.Context, workspace *models.Workspace) (*namespace.ProviderMirrorEnabledSetting, error) {
	ctx, span := tracer.Start(ctx, "svc.GetProviderMirrorEnabledSetting")
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	err = caller.RequirePermission(ctx, models.ViewWorkspacePermission, auth.WithNamespacePath(workspace.FullPath))
	if err != nil {
		return nil, err
	}

	return s.inheritedSettingsResolver.GetProviderMirrorEnabled(ctx, workspace)
}

// GetDependencyLockFilePrecedenceSetting returns the (inherited or direct) dependency lock file precedence setting for a workspace.
func (s *service) GetDependencyLockFilePrecedenceSetting(ctx context.Context, workspace *models.Workspace) (*namespace.DependencyLockFilePrecedenceSetting, error) {
	ctx, span := tracer.Start(ctx, "svc.GetDependencyLockFilePrecedenceSetting")
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	err = caller.RequirePermission(ctx, models.ViewWorkspacePermission, auth.WithNamespacePath(workspace.FullPath))
	if err != nil {
		return nil, err
	}

	return s.inheritedSettingsResolver.GetDependencyLockFilePrecedence(ctx, workspace)
}

// GetOutputVisibilitySetting returns the (inherited or direct) output visibility setting for a workspace.
func (s *service) GetOutputVisibilitySetting(ctx context.Context, workspace *models.Workspace) (*namespace.OutputVisibilitySetting, error) {
	ctx, span := tracer.Start(ctx, "svc.GetOutputVisibilitySetting")
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	err = caller.RequirePermission(ctx, models.ViewWorkspacePermission, auth.WithNamespacePath(workspace.FullPath))
	if err != nil {
		return nil, err
	}

	setting, err := s.inheritedSettingsResolver.GetOutputVisibility(ctx, workspace)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get output visibility setting", errors.WithSpan(span))
	}

	return setting, nil
}

func (s *service) MigrateWorkspace(ctx context.Context, workspaceID string, newGroupID string) (*models.Workspace, error) {
	ctx, span := tracer.Start(ctx, "svc.MigrateWorkspace")
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	// The caller must have CreateWorkspacePermission in the new parent.
	err = caller.RequirePermission(ctx, models.CreateWorkspacePermission, auth.WithGroupID(newGroupID))
	if err != nil {
		return nil, err
	}

	// The caller must also have CreateNamespaceMembershipPermission in the new parent. Moving a
	// workspace in introduces principals the destination's administrator never approved, and it
	// changes output visibility relationships, which are derived from namespace paths and group IDs.
	// Both are access decisions that belong to whoever controls access at the destination, so this is
	// checked in addition to (not instead of) CreateWorkspacePermission.
	//
	// Only the destination is checked. Moving a workspace out already requires
	// DeleteWorkspacePermission on it, and a caller who can delete the workspace outright gains
	// nothing by moving it.
	err = caller.RequirePermission(ctx, models.CreateNamespaceMembershipPermission, auth.WithGroupID(newGroupID))
	if err != nil {
		return nil, err
	}

	// Caller must have DeleteWorkspacePermission in the workspace being moved.
	err = caller.RequirePermission(ctx, models.DeleteWorkspacePermission, auth.WithWorkspaceID(workspaceID))
	if err != nil {
		return nil, err
	}

	// Get the workspace to be moved.
	workspace, err := s.dbClient.Workspaces.GetWorkspaceByID(ctx, workspaceID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get workspace by ID", errors.WithSpan(span))
	}
	if workspace == nil {
		return nil, errors.New(
			"workspace with id %s not found", workspaceID,
			errors.WithErrorCode(errors.ENotFound), errors.WithSpan(span))
	}

	// Get the old parent group.
	oldGroupID := workspace.GroupID
	oldParent, err := s.dbClient.Groups.GetGroupByID(ctx, oldGroupID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get old parent group by ID", errors.WithSpan(span))
	}
	if oldParent == nil {
		return nil, errors.New(
			"Old parent group with id %s not found", oldGroupID,
			errors.WithErrorCode(errors.ENotFound), errors.WithSpan(span))
	}

	// Get the new parent group.
	newGroup, nErr := s.dbClient.Groups.GetGroupByID(ctx, newGroupID)
	if nErr != nil {
		return nil, errors.Wrap(nErr, "failed to get a group by ID", errors.WithSpan(span))
	}
	if newGroup == nil {
		return nil, errors.New(
			"group with id %s not found", newGroupID,
			errors.WithErrorCode(errors.ENotFound), errors.WithSpan(span))
	}

	// In case a user gets confused or otherwise tries to do a no-op move, detect and bail out.
	// Because nothing gets done, it's safe to do this before the authorization check on the new parent.
	if oldGroupID == newGroupID {
		// Return BadRequest.
		return nil, errors.New("workspace is already in the specified group", errors.WithErrorCode(errors.EInvalid),
			errors.WithSpan(span))
	}

	// Because the workspace to be moved and the new parent group have been fetched from the DB,
	// there's no need to validate them.

	txContext, err := s.dbClient.Transactions.BeginTx(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin a DB transaction", errors.WithSpan(span))
	}

	defer func() {
		if txErr := s.dbClient.Transactions.RollbackTx(txContext); txErr != nil {
			s.logger.WithContextFields(ctx).Errorf("failed to rollback tx for service layer MigrateWorkspace: %v", txErr)
		}
	}()

	// A move to another tenant is also recorded in the tenant it leaves, while the workspace is still there.
	if oldParent.GetRootGroupPath() != newGroup.GetRootGroupPath() {
		if err = audit.CreateAuditEvent(txContext, s.dbClient, audit.WorkspaceMigrateSource(workspace, newGroup)); err != nil {
			return nil, errors.Wrap(err, "failed to create audit event", errors.WithSpan(span))
		}
	}

	// Now that all checks have passed and the transaction is open, do the actual work of the migration.
	migratedWorkspace, err := s.dbClient.Workspaces.MigrateWorkspace(txContext, workspace, newGroup)
	if err != nil {
		return nil, errors.Wrap(err, "failed to migrate a workspace", errors.WithSpan(span))
	}

	// Check limits to see whether we just committed a violation.
	children, err := s.dbClient.Workspaces.GetWorkspaces(txContext, &db.GetWorkspacesInput{
		Filter: &db.WorkspaceFilter{
			GroupID: &newGroupID,
		},
		PaginationOptions: &pagination.Options{
			First: ptr.Int32(0),
		},
	})
	if err != nil {
		return nil, errors.Wrap(err, "failed to get parent group's children", errors.WithSpan(span))
	}

	if err = s.limitChecker.CheckLimit(txContext, limits.ResourceLimitWorkspacesPerGroup, children.PageInfo.TotalCount); err != nil {
		return nil, errors.Wrap(err, "limit check failed", errors.WithSpan(span))
	}

	if err = audit.CreateAuditEvent(txContext, s.dbClient, audit.WorkspaceMigrate(migratedWorkspace, oldParent)); err != nil {
		return nil, errors.Wrap(err, "failed to create audit event", errors.WithSpan(span))
	}

	if err := s.dbClient.Transactions.CommitTx(txContext); err != nil {
		return nil, errors.Wrap(err, "failed to commit a DB transaction", errors.WithSpan(span))
	}

	return migratedWorkspace, nil
}

func (s *service) GetWorkspaceRoleBindingByID(ctx context.Context, id string) (*models.WorkspaceRoleBinding, error) {
	ctx, span := tracer.Start(ctx, "svc.GetWorkspaceRoleBindingByID")
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	binding, err := s.dbClient.WorkspaceRoleBindings.GetWorkspaceRoleBindingByID(ctx, id)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get workspace role binding by ID", errors.WithSpan(span))
	}

	if binding == nil {
		return nil, caller.UnauthorizedError(ctx, false)
	}

	if err = caller.RequirePermission(ctx, models.ViewWorkspaceRoleBindingPermission, auth.WithWorkspaceID(binding.WorkspaceID)); err != nil {
		return nil, err
	}

	return binding, nil
}

func (s *service) GetWorkspaceRoleBindingByWorkspaceID(ctx context.Context, workspaceID string) (*models.WorkspaceRoleBinding, error) {
	ctx, span := tracer.Start(ctx, "svc.GetWorkspaceRoleBindingByWorkspaceID")
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	if err = caller.RequirePermission(ctx, models.ViewWorkspaceRoleBindingPermission, auth.WithWorkspaceID(workspaceID)); err != nil {
		return nil, err
	}

	binding, err := s.dbClient.WorkspaceRoleBindings.GetWorkspaceRoleBindingByWorkspaceID(ctx, workspaceID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get workspace role binding by workspace ID", errors.WithSpan(span))
	}

	// A workspace legitimately has no binding; that is not an error.
	return binding, nil
}

// GetWorkspaceRoleBindingsByWorkspaceIDs returns the role bindings for a batch of workspaces, used
// by the WorkspaceRoleBinding dataloader. Workspaces with no binding are simply absent from the
// result; that is not an error, and callers must not treat a missing entry as EnotFound.
func (s *service) GetWorkspaceRoleBindingsByWorkspaceIDs(ctx context.Context, idList []string) ([]models.WorkspaceRoleBinding, error) {
	ctx, span := tracer.Start(ctx, "svc.GetWorkspaceRoleBindingsByWorkspaceIDs")
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	result, err := s.dbClient.WorkspaceRoleBindings.GetWorkspaceRoleBindings(ctx, &db.GetWorkspaceRoleBindingsInput{
		Filter: &db.WorkspaceRoleBindingFilter{
			WorkspaceIDs: idList,
		},
	})
	if err != nil {
		return nil, errors.Wrap(err, "failed to get workspace role bindings by workspace IDs", errors.WithSpan(span))
	}

	if err = s.requireViewWorkspaceRoleBindingAccess(ctx, caller, result.WorkspaceRoleBindings); err != nil {
		return nil, err
	}

	return result.WorkspaceRoleBindings, nil
}

// GetWorkspaceRoleBindingsByIDs returns the role bindings with the given IDs, used by the
// WorkspaceRoleBinding-as-activity-event-target loader, which looks a binding up starting from its
// own ID (the activity event's target ID) rather than from its workspace. Unlike
// GetWorkspaceRoleBindingsByWorkspaceIDs, a missing entry here IS meaningful to the caller (the
// binding no longer exists, e.g. it was later removed), so this returns exactly the bindings found
// with no guarantee every requested ID is present — the caller (the activity event resolver) treats
// an absent ID as "target no longer exists," the same as it does for every other target type.
func (s *service) GetWorkspaceRoleBindingsByIDs(ctx context.Context, idList []string) ([]models.WorkspaceRoleBinding, error) {
	ctx, span := tracer.Start(ctx, "svc.GetWorkspaceRoleBindingsByIDs")
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	result, err := s.dbClient.WorkspaceRoleBindings.GetWorkspaceRoleBindings(ctx, &db.GetWorkspaceRoleBindingsInput{
		Filter: &db.WorkspaceRoleBindingFilter{
			IDs: idList,
		},
	})
	if err != nil {
		return nil, errors.Wrap(err, "failed to get workspace role bindings by IDs", errors.WithSpan(span))
	}

	if err = s.requireViewWorkspaceRoleBindingAccess(ctx, caller, result.WorkspaceRoleBindings); err != nil {
		return nil, err
	}

	return result.WorkspaceRoleBindings, nil
}

// SetWorkspaceRoleBinding creates, changes, or removes the role bound to a workspace. The bound
// role's permissions become available to the workspace's job caller at the workspace's DIRECT
// PARENT namespace (see models.WorkspaceRoleBinding for why the binding carries no namespace of its
// own).
//
// Authorization is two-part and BOTH checks are against the workspace's PARENT namespace, never
// against the workspace itself:
//
//  1. The caller must hold a WorkspaceRoleBinding permission (Create/Update/Delete as appropriate)
//     at the parent namespace. This is the permission that governs conferring a binding, and by
//     default only Owner holds it.
//  2. The caller must hold every permission contained in the role being bound, at the parent
//     namespace. This is what stops a caller from binding a role broader than their own access —
//     the actual escalation-prevention check.
//
// Checking (1) with WithWorkspaceID instead of WithGroupID(workspace.GroupID) would be a critical
// bug: it would let a caller whose membership is scoped to just the workspace confer authority over
// the workspace's PARENT group, which is a namespace they may have no access to at all.
//
// A caller changing an existing binding to a different role must satisfy both checks again for the
// new role. There is no in-place role swap that skips re-validation.
func (s *service) SetWorkspaceRoleBinding(ctx context.Context, options *SetWorkspaceRoleBindingInput) (*models.WorkspaceRoleBinding, error) {
	ctx, span := tracer.Start(ctx, "svc.SetWorkspaceRoleBinding")
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	workspace, err := s.dbClient.Workspaces.GetWorkspaceByID(ctx, options.WorkspaceID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get workspace by ID", errors.WithSpan(span))
	}

	if workspace == nil {
		return nil, caller.UnauthorizedError(ctx, false)
	}

	existing, err := s.dbClient.WorkspaceRoleBindings.GetWorkspaceRoleBindingByWorkspaceID(ctx, options.WorkspaceID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get existing workspace role binding", errors.WithSpan(span))
	}

	if options.RoleID == nil {
		return s.removeWorkspaceRoleBinding(ctx, caller, workspace, existing)
	}

	return s.createOrUpdateWorkspaceRoleBinding(ctx, caller, workspace, existing, *options.RoleID)
}

// workspaceEventType maps a database event's table and action to the semantic workspace
// event type. The second return is false for any combination the subscription does not emit.
func workspaceEventType(table, action string) (EventType, bool) {
	switch events.SubscriptionType(table) {
	case events.WorkspaceSubscription:
		switch events.SubscriptionAction(action) {
		case events.CreateAction:
			return WorkspaceEventCreated, true
		case events.UpdateAction:
			return WorkspaceEventUpdated, true
		}
	case events.WorkspaceAssessmentSubscription:
		switch events.SubscriptionAction(action) {
		case events.CreateAction:
			return WorkspaceEventAssessmentCreated, true
		case events.UpdateAction:
			return WorkspaceEventAssessmentUpdated, true
		}
	}
	return "", false
}

// providerVersionFilter splits a version filter into an exact version or a comparison with a release version.
// Comparisons take only release versions: ordering prereleases needs more than the stored columns.
func providerVersionFilter(version *string, operator *db.ProviderVersionOperator) (*string, *db.ProviderVersionComparison, error) {
	if operator == nil || *operator == db.ProviderVersionEqual {
		return version, nil, nil
	}

	switch *operator {
	case db.ProviderVersionLessThan, db.ProviderVersionLessThanOrEqual, db.ProviderVersionGreaterThan, db.ProviderVersionGreaterThanOrEqual:
	default:
		return nil, nil, errors.New("unsupported version operator %q", *operator, errors.WithErrorCode(errors.EInvalid))
	}
	if version == nil {
		return nil, nil, errors.New("a version operator needs a version", errors.WithErrorCode(errors.EInvalid))
	}

	v, err := goversion.NewSemver(*version)
	if err != nil || v.String() != *version || v.Prerelease() != "" || v.Metadata() != "" {
		return nil, nil, errors.New("version must be a release version such as 1.2.3 to compare with", errors.WithErrorCode(errors.EInvalid))
	}

	segments := v.Segments()
	return nil, &db.ProviderVersionComparison{
		Operator: *operator,
		Bound:    db.ProviderVersionBound{Major: segments[0], Minor: segments[1], Patch: segments[2]},
	}, nil
}

// requireStateVersionWritePermission authorizes writing a state version. The run ID is included when
// the state version belongs to a run, so a job caller can be held to writing state only for its own
// apply.
func requireStateVersionWritePermission(ctx context.Context, caller auth.Caller, sv *models.StateVersion) error {
	if sv.RunID != nil {
		return caller.RequirePermission(ctx, models.CreateStateVersionPermission, auth.WithWorkspaceID(sv.WorkspaceID), auth.WithRunID(*sv.RunID))
	}
	return caller.RequirePermission(ctx, models.CreateStateVersionPermission, auth.WithWorkspaceID(sv.WorkspaceID))
}

// lockFilePromotion is a run's plan lock file, read and parsed before the transaction that saves it on the workspace.
type lockFilePromotion struct {
	key       string
	providers []inventory.ParsedProvider
}

// getApplyingRun returns the run a state version names. It must be in the state version's workspace with its apply
// running, so a state version's run is always the one whose apply wrote it. Failed applies and graceful cancels
// still upload state while running.
func (s *service) getApplyingRun(ctx context.Context, stateVersion *models.StateVersion) (*models.Run, error) {
	run, err := s.dbClient.Runs.GetRunByID(ctx, *stateVersion.RunID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get run")
	}
	if run == nil || run.WorkspaceID != stateVersion.WorkspaceID {
		return nil, errors.New("run with id %s not found", *stateVersion.RunID, errors.WithErrorCode(errors.ENotFound))
	}
	if run.Apply == nil || run.Apply.Status != models.ApplyRunning {
		return nil, errors.New("a state version can only be created for a run while its apply is running",
			errors.WithErrorCode(errors.EInvalid))
	}
	return run, nil
}

// prepareLockFilePromotion reads the lock file of the run that wrote stateVersion, so the workspace's lock file is
// always the one that wrote its current state. Failures only skip promotion: the state must be saved regardless.
func (s *service) prepareLockFilePromotion(ctx context.Context, stateVersion *models.StateVersion, run *models.Run) *lockFilePromotion {
	if run == nil {
		// Manual state pushes have no run and leave the lock file alone.
		return nil
	}

	logSkip := func(format string, a ...any) {
		s.logger.WithContextFields(ctx).Errorf("skipping dependency lock file promotion for run %s: "+format, append([]any{run.Metadata.ID}, a...)...)
	}

	key := run.Plan.DependencyLockFileObjectStoreKey
	if key == nil {
		// Terraform before 0.14, runners older than this feature, or a configuration without providers.
		return nil
	}

	workspace, err := s.dbClient.Workspaces.GetWorkspaceByID(ctx, stateVersion.WorkspaceID)
	if err != nil || workspace == nil {
		logSkip("failed to get workspace: %v", err)
		return nil
	}
	if ptr.ToString(workspace.DependencyLockFileObjectStoreKey) == *key {
		return nil
	}

	reader, err := s.artifactStore.GetDependencyLockFile(ctx, *key)
	if err != nil {
		logSkip("failed to download lock file: %v", err)
		return nil
	}
	defer reader.Close()

	body, err := io.ReadAll(io.LimitReader(reader, inventory.MaxDependencyLockFileSize+1))
	if err != nil || len(body) > inventory.MaxDependencyLockFileSize {
		logSkip("failed to read lock file: %v", err)
		return nil
	}

	providers, err := inventory.ParseDependencyLockFile(body)
	if err != nil {
		logSkip("%v", err)
		return nil
	}

	return &lockFilePromotion{key: *key, providers: providers}
}

// promoteLockFile points the workspace at the run's lock file and rebuilds its locked Terraform providers. The caller saves
// the workspace.
func (s *service) promoteLockFile(txContext context.Context, workspace *models.Workspace, p *lockFilePromotion) error {
	// Re-checked against the workspace read inside the transaction.
	if p == nil || ptr.ToString(workspace.DependencyLockFileObjectStoreKey) == p.key {
		return nil
	}

	// init empties the lock file when the configuration drops its last provider; keeping the old one would leave
	// the workspace listing providers it no longer uses.
	if len(p.providers) == 0 {
		return s.clearLockFile(txContext, workspace)
	}

	// Link first: if the object's ref is gone, leave the old lock file fully in place.
	if err := s.dbClient.ObjectStoreRefs.LinkRef(txContext, p.key, db.ObjectStoreRefOwnerWorkspace, workspace.Metadata.ID); err != nil {
		if errors.ErrorCode(err) == errors.ENotFound {
			s.logger.WithContextFields(txContext).Errorf("skipping dependency lock file promotion: %v", err)
			return nil
		}
		return err
	}

	if oldKey := workspace.DependencyLockFileObjectStoreKey; oldKey != nil {
		if err := s.dbClient.ObjectStoreRefs.UnlinkRef(txContext, *oldKey, db.ObjectStoreRefOwnerWorkspace); err != nil {
			return err
		}
	}

	// Recreated on every promotion so each row's created_at is when an applied run last used it.
	if err := s.dbClient.LockedTerraformProviders.DeleteLockedTerraformProviders(txContext, workspace.Metadata.ID); err != nil {
		return err
	}

	if err := s.dbClient.LockedTerraformProviders.CreateLockedTerraformProviders(txContext, workspace.Metadata.ID,
		inventory.ToLockedTerraformProviders(workspace.Metadata.ID, p.providers)); err != nil {
		return err
	}

	workspace.DependencyLockFileObjectStoreKey = &p.key
	return nil
}

// clearLockFile removes the workspace's lock file and locked Terraform providers. The caller saves the workspace.
func (s *service) clearLockFile(txContext context.Context, workspace *models.Workspace) error {
	oldKey := workspace.DependencyLockFileObjectStoreKey
	if oldKey == nil {
		return nil
	}

	// Only the workspace owner is dropped; the run that produced the file may still own it.
	if err := s.dbClient.ObjectStoreRefs.UnlinkRef(txContext, *oldKey, db.ObjectStoreRefOwnerWorkspace); err != nil {
		return err
	}

	if err := s.dbClient.LockedTerraformProviders.DeleteLockedTerraformProviders(txContext, workspace.Metadata.ID); err != nil {
		return err
	}

	workspace.DependencyLockFileObjectStoreKey = nil
	return nil
}

// byteCounter counts the bytes written to it, for an upload's size.
type byteCounter struct {
	n int64
}

func (c *byteCounter) Write(p []byte) (int, error) {
	c.n += int64(len(p))
	return len(p), nil
}

func (s *service) getWorkspaceByID(ctx context.Context, id string) (*models.Workspace, error) {
	workspace, err := s.dbClient.Workspaces.GetWorkspaceByID(ctx, id)
	if err != nil {
		return nil, err
	}

	if workspace == nil {
		return nil, errors.New(
			"workspace with id %s not found", id,
			errors.WithErrorCode(errors.ENotFound))
	}

	return workspace, nil
}

// createOrUpdateWorkspaceRoleBinding performs both halves of the escalation check against the
// workspace's parent namespace, then creates or updates the binding row.
func (s *service) createOrUpdateWorkspaceRoleBinding(
	ctx context.Context,
	caller auth.Caller,
	workspace *models.Workspace,
	existing *models.WorkspaceRoleBinding,
	roleID string,
) (*models.WorkspaceRoleBinding, error) {
	bindingPerm := models.CreateWorkspaceRoleBindingPermission
	if existing != nil {
		bindingPerm = models.UpdateWorkspaceRoleBindingPermission
	}

	// Part 1: the caller must hold the permission that governs conferring a binding, at the PARENT
	// namespace. WithGroupID, never WithWorkspaceID.
	if err := caller.RequirePermission(ctx, bindingPerm, auth.WithGroupID(workspace.GroupID)); err != nil {
		return nil, err
	}

	role, err := s.dbClient.Roles.GetRoleByID(ctx, roleID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get role by ID")
	}

	if role == nil {
		return nil, errors.New("role with id %s not found", roleID, errors.WithErrorCode(errors.ENotFound))
	}

	// Part 2: the caller must hold every permission the role would confer, at the PARENT namespace.
	// This is the check that prevents a caller from binding a role broader than their own access.
	if err := s.requireEffectivePermissionSuperset(ctx, caller, workspace.GroupID, role); err != nil {
		return nil, err
	}

	txContext, err := s.dbClient.Transactions.BeginTx(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin DB transaction")
	}

	defer func() {
		if txErr := s.dbClient.Transactions.RollbackTx(txContext); txErr != nil {
			s.logger.WithContextFields(ctx).Errorf("failed to rollback tx for service layer SetWorkspaceRoleBinding: %v", txErr)
		}
	}()

	var result *models.WorkspaceRoleBinding
	var auditEvent *audit.CreateAuditEventInput

	if existing == nil {
		created, cErr := s.dbClient.WorkspaceRoleBindings.CreateWorkspaceRoleBinding(txContext, &models.WorkspaceRoleBinding{
			WorkspaceID: workspace.Metadata.ID,
			RoleID:      roleID,
			CreatedBy:   caller.GetActor(),
		})
		if cErr != nil {
			return nil, errors.Wrap(cErr, "failed to create workspace role binding")
		}
		result = created
		auditEvent = audit.WorkspaceRoleBindingCreate(workspace, result, role)
	} else {
		toUpdate := *existing
		toUpdate.RoleID = roleID

		updated, uErr := s.dbClient.WorkspaceRoleBindings.UpdateWorkspaceRoleBinding(txContext, &toUpdate)
		if uErr != nil {
			return nil, errors.Wrap(uErr, "failed to update workspace role binding")
		}
		result = updated
		auditEvent = audit.WorkspaceRoleBindingUpdate(workspace, result, role, existing.RoleID)
	}

	if err = audit.CreateAuditEvent(txContext, s.dbClient, auditEvent); err != nil {
		return nil, errors.Wrap(err, "failed to create audit event")
	}

	if err := s.dbClient.Transactions.CommitTx(txContext); err != nil {
		return nil, errors.Wrap(err, "failed to commit a DB transaction")
	}

	return result, nil
}

// removeWorkspaceRoleBinding removes a workspace's binding. Removing a binding never grants
// anything, so it is gated solely on DeleteWorkspaceRoleBindingPermission at the parent namespace —
// there is no role to subset-check against.
func (s *service) removeWorkspaceRoleBinding(
	ctx context.Context,
	caller auth.Caller,
	workspace *models.Workspace,
	existing *models.WorkspaceRoleBinding,
) (*models.WorkspaceRoleBinding, error) {
	if err := caller.RequirePermission(ctx, models.DeleteWorkspaceRoleBindingPermission, auth.WithGroupID(workspace.GroupID)); err != nil {
		return nil, err
	}

	if existing == nil {
		return nil, errors.New("workspace with id %s has no role binding to remove", workspace.Metadata.ID, errors.WithErrorCode(errors.ENotFound))
	}

	role, err := s.dbClient.Roles.GetRoleByID(ctx, existing.RoleID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get role by ID")
	}

	txContext, err := s.dbClient.Transactions.BeginTx(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin DB transaction")
	}

	defer func() {
		if txErr := s.dbClient.Transactions.RollbackTx(txContext); txErr != nil {
			s.logger.WithContextFields(ctx).Errorf("failed to rollback tx for service layer SetWorkspaceRoleBinding: %v", txErr)
		}
	}()

	// Delete first, then record a DeleteChildResource event against the WORKSPACE the binding
	// belonged to — not against the binding itself, which no longer exists once deleted.
	if err = s.dbClient.WorkspaceRoleBindings.DeleteWorkspaceRoleBinding(txContext, existing); err != nil {
		return nil, errors.Wrap(err, "failed to delete workspace role binding")
	}

	if err = audit.CreateAuditEvent(txContext, s.dbClient, audit.WorkspaceRoleBindingDelete(workspace, existing, role)); err != nil {
		return nil, errors.Wrap(err, "failed to create audit event")
	}

	if err := s.dbClient.Transactions.CommitTx(txContext); err != nil {
		return nil, errors.Wrap(err, "failed to commit a DB transaction")
	}

	return existing, nil
}

// requireEffectivePermissionSuperset returns an error unless the caller holds every permission in
// role, at namespacePath. This is the subset check: it must be evaluated against the role's actual
// permission set, not against a role ID comparison, so a custom role's permissions are checked the
// same way a default role's are.
func (s *service) requireEffectivePermissionSuperset(ctx context.Context, caller auth.Caller, groupID string, role *models.Role) error {
	if caller.IsAdminModeActivated(ctx) {
		return nil
	}

	group, err := s.dbClient.Groups.GetGroupByID(ctx, groupID)
	if err != nil {
		return errors.Wrap(err, "failed to get group by ID")
	}

	if group == nil {
		return errors.New("group with id %s not found", groupID, errors.WithErrorCode(errors.ENotFound))
	}

	effective, err := caller.GetNamespacePermissions(ctx, group.FullPath)
	if err != nil {
		return errors.Wrap(err, "failed to get effective permissions")
	}

	missing := []string{}
	for _, perm := range role.GetPermissions() {
		required := perm
		satisfied := false
		for _, heldPerm := range effective {
			if heldPerm.GTE(&required) {
				satisfied = true
				break
			}
		}
		if !satisfied {
			missing = append(missing, required.String())
		}
	}

	if len(missing) > 0 {
		return errors.New(
			"cannot bind a role that grants permissions you do not hold at %s: missing %s",
			group.FullPath, strings.Join(missing, ", "),
			errors.WithErrorCode(errors.EForbidden),
		)
	}

	return nil
}

func (s *service) getStateVersionByID(ctx context.Context, stateVersionID string) (*models.StateVersion, error) {
	sv, err := s.dbClient.StateVersions.GetStateVersionByID(ctx, stateVersionID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to query state version by id")
	}

	if sv == nil {
		return nil, errors.New("state version with id %s not found", stateVersionID, errors.WithErrorCode(errors.ENotFound))
	}

	return sv, nil
}

// listStateVersionOutputs returns a state version's outputs, redacting sensitive values the caller can't view.
func (s *service) listStateVersionOutputs(ctx context.Context, caller auth.Caller, stateVersionID, workspaceID string) ([]models.StateVersionOutput, error) {
	result, err := s.dbClient.StateVersionOutputs.GetStateVersionOutputs(ctx, stateVersionID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list state version outputs")
	}

	outputs := make([]*models.StateVersionOutput, len(result))
	for i := range result {
		outputs[i] = &result[i]
	}

	if err = s.redactSensitiveOutputsWithoutAccess(ctx, caller, workspaceID, outputs); err != nil {
		return nil, err
	}

	return result, nil
}

// requireWorkspaceOutputVisibilityAccess verifies the caller can read the workspace's outputs under its output visibility.
func (s *service) requireWorkspaceOutputVisibilityAccess(ctx context.Context, caller auth.Caller, workspace *models.Workspace) error {
	setting, err := s.inheritedSettingsResolver.GetOutputVisibility(ctx, workspace)
	if err != nil {
		return err
	}

	switch setting.Value {
	case models.OutputVisibilityGlobal:
		// Anyone can access outputs regardless of their origin namespace.
		return nil
	case models.OutputVisibilityRootGroup:
		// Only callers under the workspace's root group hierarchy can see outputs.
		return caller.RequireAccessToInheritableResource(ctx, types.StateVersionOutputModelType, auth.WithNamespacePath(workspace.GetRootGroupPath()))
	case models.OutputVisibilityDirectGroupAndSubgroups:
		// Callers in the parent group's subtree can see outputs.
		return caller.RequireAccessToInheritableResource(ctx, types.StateVersionOutputModelType, auth.WithNamespacePath(workspace.GetGroupPath()))
	case models.OutputVisibilityDirectGroupOnly:
		// Check the workspace path, not the group, so workspace-only roles pass too; roles inherit down and subgroup or sibling callers still fail.
		return caller.RequirePermission(ctx, models.ViewStateVersionOutputPermission, auth.WithNamespacePath(workspace.FullPath))
	default:
		return errors.New("unsupported output visibility %q", setting.Value)
	}
}

// redactSensitiveOutputsWithoutAccess clears the value of sensitive outputs unless the caller can view sensitive
// output values on the workspace itself; output visibility never grants this.
func (s *service) redactSensitiveOutputsWithoutAccess(ctx context.Context, caller auth.Caller, workspaceID string, outputs []*models.StateVersionOutput) error {
	if !slices.ContainsFunc(outputs, func(o *models.StateVersionOutput) bool { return o.Sensitive }) {
		return nil
	}

	err := caller.RequirePermission(ctx, models.ViewSensitiveOutputValuePermission, auth.WithWorkspaceID(workspaceID))
	if err == nil || errors.ErrorCode(err) == errors.EInternal {
		return err
	}

	for _, output := range outputs {
		if output.Sensitive {
			output.Value = nil
		}
	}

	return nil
}

// validateMaxJobDuration validates if duration is within MaxJobDuration limits.
func validateMaxJobDuration(duration int32) error {
	if duration < int32(lowerLimitMaxJobDuration.Minutes()) || duration > int32(upperLimitMaxJobDuration.Minutes()) {
		return errors.New(
			"invalid maxJobDuration. Must be between %d and %d",
			int32(lowerLimitMaxJobDuration.Minutes()),
			int32(upperLimitMaxJobDuration.Minutes()),
			errors.WithErrorCode(errors.EInvalid),
		)
	}

	return nil
}

// detectLabelChanges compares old and new labels and returns the changes
func detectLabelChanges(oldLabels, newLabels map[string]string) *models.LabelChangePayload {
	if oldLabels == nil {
		oldLabels = make(map[string]string)
	}
	if newLabels == nil {
		newLabels = make(map[string]string)
	}

	changes := &models.LabelChangePayload{
		Added:   make(map[string]string),
		Updated: make(map[string]string),
		Removed: []string{},
	}

	// Find added and updated labels
	for key, newValue := range newLabels {
		if oldValue, exists := oldLabels[key]; exists {
			if oldValue != newValue {
				changes.Updated[key] = newValue
			}
		} else {
			changes.Added[key] = newValue
		}
	}

	// Find removed labels
	for key := range oldLabels {
		if _, exists := newLabels[key]; !exists {
			changes.Removed = append(changes.Removed, key)
		}
	}

	// Return nil if no changes detected
	if len(changes.Added) == 0 && len(changes.Updated) == 0 && len(changes.Removed) == 0 {
		return nil
	}

	return changes
}

// requireViewWorkspaceRoleBindingAccess verifies the caller can view the given role bindings,
// batching the workspace-ID-to-path resolution and permission check into a single RequirePermission
// call (matching the pattern used by GetWorkspacesByIDs) instead of checking WithWorkspaceID for
// each binding individually, which would otherwise issue one path-resolving DB lookup and one
// permission check per binding for what is a single dataloader batch.
func (s *service) requireViewWorkspaceRoleBindingAccess(ctx context.Context, caller auth.Caller, bindings []models.WorkspaceRoleBinding) error {
	if len(bindings) == 0 {
		return nil
	}

	workspaceIDs := make([]string, 0, len(bindings))
	for _, binding := range bindings {
		workspaceIDs = append(workspaceIDs, binding.WorkspaceID)
	}

	wsResult, err := s.dbClient.Workspaces.GetWorkspaces(ctx, &db.GetWorkspacesInput{
		Filter: &db.WorkspaceFilter{WorkspaceIDs: workspaceIDs},
	})
	if err != nil {
		return errors.Wrap(err, "failed to get workspaces for role bindings")
	}

	wsPaths := make([]string, 0, len(wsResult.Workspaces))
	for _, ws := range wsResult.Workspaces {
		wsPaths = append(wsPaths, ws.FullPath)
	}

	if len(wsPaths) == 0 {
		return nil
	}

	return caller.RequirePermission(ctx, models.ViewWorkspaceRoleBindingPermission, auth.WithNamespacePaths(wsPaths))
}
