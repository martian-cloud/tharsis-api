package db

//go:generate go tool mockery --name Workspaces --inpackage --case underscore

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/doug-martin/goqu/v9"
	"github.com/jackc/pgx/v5"
	"go.opentelemetry.io/otel/attribute"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/pagination"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

// Workspaces encapsulates the logic to access workspaces from the database
type Workspaces interface {
	GetWorkspaceByTRN(ctx context.Context, trnValue string) (*models.Workspace, error)
	GetWorkspaceByID(ctx context.Context, id string) (*models.Workspace, error)
	GetWorkspaces(ctx context.Context, input *GetWorkspacesInput) (*WorkspacesResult, error)
	UpdateWorkspace(ctx context.Context, workspace *models.Workspace) (*models.Workspace, error)
	CreateWorkspace(ctx context.Context, workspace *models.Workspace) (*models.Workspace, error)
	DeleteWorkspace(ctx context.Context, workspace *models.Workspace) error
	GetWorkspacesForManagedIdentity(ctx context.Context, managedIdentityID string) ([]models.Workspace, error)
	MigrateWorkspace(ctx context.Context, workspace *models.Workspace, newParentGroup *models.Group) (*models.Workspace, error)
}

// WorkspaceSortableField represents the fields that a workspace can be sorted by
type WorkspaceSortableField string

// WorkspaceSortableField constants
const (
	WorkspaceSortableFieldFullPathAsc   WorkspaceSortableField = "FULL_PATH_ASC"
	WorkspaceSortableFieldFullPathDesc  WorkspaceSortableField = "FULL_PATH_DESC"
	WorkspaceSortableFieldUpdatedAtAsc  WorkspaceSortableField = "UPDATED_AT_ASC"
	WorkspaceSortableFieldUpdatedAtDesc WorkspaceSortableField = "UPDATED_AT_DESC"
)

func (gs WorkspaceSortableField) getFieldDescriptor() *pagination.FieldDescriptor {
	switch gs {
	case WorkspaceSortableFieldFullPathAsc, WorkspaceSortableFieldFullPathDesc:
		return &pagination.FieldDescriptor{Key: "full_path", Table: "namespaces", Col: "path"}
	case WorkspaceSortableFieldUpdatedAtAsc, WorkspaceSortableFieldUpdatedAtDesc:
		return &pagination.FieldDescriptor{Key: "updated_at", Table: "workspaces", Col: "updated_at"}
	default:
		return nil
	}
}

func (gs WorkspaceSortableField) getSortDirection() pagination.SortDirection {
	if strings.HasSuffix(string(gs), "_DESC") {
		return pagination.DescSort
	}
	return pagination.AscSort
}

// WorkspaceFilter contains the supported fields for filtering Workspace resources
type WorkspaceFilter struct {
	GroupID *string
	// RootNamespaceMemberships limits results to workspaces at or under one of the caller's
	// root member namespace paths. A non-nil empty slice matches nothing (caller has no
	// memberships); nil means no membership filter (e.g. admin).
	RootNamespaceMemberships  []models.MembershipNamespace
	Search                    *string
	AssignedManagedIdentityID *string
	LinkedVCSProviderID       *string
	WorkspaceIDs              []string
	PathLessThan              *string
	// AssessmentDue activates the assessment-scheduler eligibility check (see GetWorkspaces):
	// whether a workspace is due is decided entirely by its own available_at column, so this is
	// just an on/off switch for the caller, not a tunable value.
	AssessmentDue         *bool
	Locked                *bool
	Dirty                 *bool
	HasStateVersion       *bool
	WorkspacePath         *string
	NamespacePathPrefix   *string
	LabelFilters          []WorkspaceLabelFilter
	FavoriteUserID        *string
	ExcludeFavoriteUserID *string
}

// WorkspaceLabelFilter represents a label filter for workspace queries
type WorkspaceLabelFilter struct {
	Key   string
	Value string
}

// GetWorkspacesInput is the input for listing workspaces
type GetWorkspacesInput struct {
	// Sort specifies the field to sort on and direction
	Sort *WorkspaceSortableField
	// PaginationOptions supports cursor based pagination
	PaginationOptions *pagination.Options
	// Filter is used to filter the results
	Filter *WorkspaceFilter
}

// WorkspacesResult contains the response data and page information
type WorkspacesResult struct {
	PageInfo   *pagination.PageInfo
	Workspaces []models.Workspace
}

type workspaces struct {
	dbClient *Client
}

var workspaceFieldList = append(
	metadataAndCreatedByFieldList,
	"name",
	"group_id",
	"description",
	"current_state_version_id",
	"current_apply_run_id",
	"dirty_state",
	"locked",
	"max_job_duration",
	"terraform_version",
	"prevent_destroy_plan",
	"runner_tags",
	"drift_detection_enabled",
	"provider_mirror_enabled",
	"labels",
	"output_visibility",
	"dependency_lock_file_object_store_key",
	"dependency_lock_file_precedence",
)

// NewWorkspaces returns an instance of the Workspaces interface
func NewWorkspaces(dbClient *Client) Workspaces {
	return &workspaces{dbClient: dbClient}
}

func (w *workspaces) GetWorkspaceByTRN(ctx context.Context, trnValue string) (*models.Workspace, error) {
	ctx, span := tracer.Start(ctx, "db.GetWorkspaceByTRN")
	span.SetAttributes(attribute.String("trn", trnValue))
	defer span.End()

	parsed, err := trn.TypeWorkspace.Parse(trnValue)
	if err != nil {
		return nil, errors.Wrap(err, "failed to parse TRN", errors.WithErrorCode(errors.EInvalid), errors.WithSpan(span))
	}

	return w.getWorkspace(ctx, goqu.Ex{"namespaces.path": parsed.Path()})
}

func (w *workspaces) GetWorkspaceByID(ctx context.Context, id string) (*models.Workspace, error) {
	ctx, span := tracer.Start(ctx, "db.GetWorkspaceByID")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	return w.getWorkspace(ctx, goqu.Ex{"workspaces.id": id})
}

func (w *workspaces) GetWorkspaces(ctx context.Context, input *GetWorkspacesInput) (*WorkspacesResult, error) {
	ctx, span := tracer.Start(ctx, "db.GetWorkspaces")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	ex := goqu.And()

	if input.Filter != nil {
		if input.Filter.WorkspaceIDs != nil {
			// This check avoids an SQL syntax error if an empty slice is provided.
			if len(input.Filter.WorkspaceIDs) > 0 {
				ex = ex.Append(goqu.I("workspaces.id").In(input.Filter.WorkspaceIDs))
			}
		}

		if input.Filter.GroupID != nil {
			ex = ex.Append(goqu.I("workspaces.group_id").Eq(*input.Filter.GroupID))
		}

		if input.Filter.RootNamespaceMemberships != nil {
			ex = ex.Append(membershipFilterByRootNamespaces(input.Filter.RootNamespaceMemberships))
		}

		if input.Filter.Search != nil && *input.Filter.Search != "" {
			ex = ex.Append(goqu.I("namespaces.path").ILike("%" + *input.Filter.Search + "%"))
		}

		if input.Filter.WorkspacePath != nil {
			ex = ex.Append(goqu.I("namespaces.path").Eq(*input.Filter.WorkspacePath))
		}

		if input.Filter.NamespacePathPrefix != nil {
			ex = ex.Append(goqu.Or(
				goqu.I("namespaces.path").Eq(*input.Filter.NamespacePathPrefix),
				goqu.I("namespaces.path").Like(escapeLikePattern(*input.Filter.NamespacePathPrefix)+"/%"),
			))
		}

		if input.Filter.PathLessThan != nil {
			ex = ex.Append(goqu.I("namespaces.path").Lt(*input.Filter.PathLessThan))
		}

		if input.Filter.Locked != nil {
			ex = ex.Append(goqu.I("workspaces.locked").Eq(*input.Filter.Locked))
		}

		if input.Filter.Dirty != nil {
			ex = ex.Append(goqu.I("workspaces.dirty_state").Eq(*input.Filter.Dirty))
		}

		if input.Filter.HasStateVersion != nil {
			if *input.Filter.HasStateVersion {
				ex = ex.Append(goqu.I("workspaces.current_state_version_id").IsNotNull())
			} else {
				ex = ex.Append(goqu.I("workspaces.current_state_version_id").IsNull())
			}
		}

		if input.Filter.LabelFilters != nil && len(input.Filter.LabelFilters) > 0 {
			// Use JSONB containment operator (@>) for label filtering
			for _, labelFilter := range input.Filter.LabelFilters {
				labelJSON := fmt.Sprintf(`{"%s": "%s"}`, labelFilter.Key, labelFilter.Value)
				ex = ex.Append(goqu.L("workspaces.labels @> ?::jsonb", labelJSON))
			}
		}
	}

	query := dialect.From(goqu.T("workspaces")).
		Select(w.getSelectFields()...).
		InnerJoin(goqu.T("namespaces"), goqu.On(goqu.Ex{"workspaces.id": goqu.I("namespaces.workspace_id")}))

	if input.Filter != nil && input.Filter.FavoriteUserID != nil {
		query = query.InnerJoin(goqu.T("namespace_favorites"), goqu.On(goqu.And(
			goqu.Ex{"namespace_favorites.workspace_id": goqu.I("workspaces.id")},
			goqu.Ex{"namespace_favorites.user_id": *input.Filter.FavoriteUserID},
		)))
	}

	if input.Filter != nil && input.Filter.ExcludeFavoriteUserID != nil {
		query = query.LeftJoin(
			goqu.T("namespace_favorites").As("exclude_favs"),
			goqu.On(goqu.And(
				goqu.Ex{"exclude_favs.workspace_id": goqu.I("workspaces.id")},
				goqu.Ex{"exclude_favs.user_id": *input.Filter.ExcludeFavoriteUserID},
			)),
		)
		ex = ex.Append(goqu.I("exclude_favs.id").IsNull())
	}

	// Since managed identities is a many to many relationship only join them when we are looking for exactly one.
	// Otherwise duplicates will result.
	if input.Filter != nil && input.Filter.AssignedManagedIdentityID != nil {
		query = query.InnerJoin(goqu.T("workspace_managed_identity_relation"), goqu.On(goqu.Ex{"workspaces.id": goqu.I("workspace_managed_identity_relation.workspace_id")}))

		ex = ex.Append(goqu.Ex{"workspace_managed_identity_relation.managed_identity_id": input.Filter.AssignedManagedIdentityID})
	}

	// A workspace has at most one VCS provider link, so this join can't produce duplicates.
	if input.Filter != nil && input.Filter.LinkedVCSProviderID != nil {
		query = query.InnerJoin(goqu.T("workspace_vcs_provider_links"), goqu.On(goqu.Ex{"workspaces.id": goqu.I("workspace_vcs_provider_links.workspace_id")}))

		ex = ex.Append(goqu.Ex{"workspace_vcs_provider_links.provider_id": input.Filter.LinkedVCSProviderID})
	}

	if input.Filter != nil && input.Filter.AssessmentDue != nil && *input.Filter.AssessmentDue {
		query = query.LeftJoin(goqu.T("workspace_assessments"), goqu.On(goqu.Ex{"workspaces.id": goqu.I("workspace_assessments.workspace_id")}))

		now := time.Now().UTC()
		staleTime := now.Add(-models.AssessmentStaleTimeout)

		// The assessment run handler and the scheduler's failure path both stamp available_at
		// with the interval already applied, so eligibility here is just available_at <= now.
		// A row that completed before this column existed was backfilled to "due now" by the
		// migration that added it, so there is no separate branch for that case here.
		ex = ex.Append(goqu.Or(
			// Never assessed.
			goqu.I("workspace_assessments.id").IsNull(),
			// The normal case: available_at was stamped on the last completion (or on a
			// recorded failure, with backoff already applied) and that time has passed.
			goqu.I("workspace_assessments.available_at").Lte(now),
			// An in-progress assessment that hasn't been updated within the stale timeout was
			// abandoned; treat the workspace as eligible to reassess.
			goqu.And(
				goqu.I("workspace_assessments.completed_at").IsNull(),
				goqu.I("workspace_assessments.updated_at").Lte(staleTime),
			),
		))
	}

	query = query.Where(ex)

	sortDirection := pagination.AscSort

	var sortBy *pagination.FieldDescriptor
	if input.Sort != nil {
		sortDirection = input.Sort.getSortDirection()
		sortBy = input.Sort.getFieldDescriptor()
	}

	qBuilder, err := pagination.NewPaginatedQueryBuilder(
		input.PaginationOptions,
		&pagination.FieldDescriptor{Key: "id", Table: "workspaces", Col: "id"},
		pagination.WithSortByField(sortBy, sortDirection),
		pagination.WithQueryTag("workspaces.GetWorkspaces"),
	)
	if err != nil {
		return nil, errors.Wrap(err, "failed to build query", errors.WithSpan(span))
	}

	rows, err := qBuilder.Execute(ctx, w.dbClient.getConnection(ctx), query)
	if err != nil {
		return nil, errors.Wrap(err, "failed to execute query", errors.WithSpan(span))
	}

	defer rows.Close()

	// Scan rows
	results := []models.Workspace{}
	for rows.Next() {
		item, err := scanWorkspace(rows)
		if err != nil {
			return nil, errors.Wrap(err, "failed to scan row", errors.WithSpan(span))
		}

		results = append(results, *item)
	}

	if err := rows.Finalize(&results); err != nil {
		return nil, errors.Wrap(err, "failed to finalize rows", errors.WithSpan(span))
	}

	result := WorkspacesResult{
		PageInfo:   rows.GetPageInfo(),
		Workspaces: results,
	}

	return &result, nil
}

func (w *workspaces) UpdateWorkspace(ctx context.Context, workspace *models.Workspace) (*models.Workspace, error) {
	ctx, span := tracer.Start(ctx, "db.UpdateWorkspace")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	var runnerTags []byte
	var labelsJSON []byte
	var err error
	if workspace.RunnerTags != nil {
		runnerTags, err = json.Marshal(workspace.RunnerTags)
		if err != nil {
			return nil, err
		}
	}

	if workspace.Labels != nil {
		labelsJSON, err = json.Marshal(workspace.Labels)
		if err != nil {
			return nil, err
		}
	} else {
		labelsJSON = []byte("{}")
	}

	timestamp := currentTime()

	sql, args, err := toSQLWithTag("workspaces.UpdateWorkspace", dialect.From("workspaces").
		Prepared(true).
		With("workspaces",
			dialect.Update("workspaces").
				Set(
					goqu.Record{
						"version":                               goqu.L("? + ?", goqu.C("version"), 1),
						"updated_at":                            timestamp,
						"description":                           nullableString(workspace.Description),
						"current_state_version_id":              nullableString(workspace.CurrentStateVersionID),
						"current_apply_run_id":                  workspace.CurrentApplyRunID,
						"dirty_state":                           workspace.DirtyState,
						"locked":                                workspace.Locked,
						"max_job_duration":                      workspace.MaxJobDuration,
						"terraform_version":                     workspace.TerraformVersion,
						"prevent_destroy_plan":                  workspace.PreventDestroyPlan,
						"runner_tags":                           runnerTags,
						"drift_detection_enabled":               workspace.EnableDriftDetection,
						"provider_mirror_enabled":               workspace.EnableProviderMirror,
						"labels":                                labelsJSON,
						"output_visibility":                     workspace.OutputVisibility,
						"dependency_lock_file_object_store_key": workspace.DependencyLockFileObjectStoreKey,
						"dependency_lock_file_precedence":       workspace.DependencyLockFilePrecedence,
					},
				).Where(goqu.Ex{"id": workspace.Metadata.ID, "version": workspace.Metadata.Version}).
				Returning("*"),
		).Select(w.getSelectFields()...).
		InnerJoin(goqu.T("namespaces"), goqu.On(goqu.Ex{"workspaces.id": goqu.I("namespaces.workspace_id")})))
	if err != nil {
		return nil, errors.Wrap(err, "failed to generate SQL", errors.WithSpan(span))
	}

	updatedWorkspace, err := scanWorkspace(w.dbClient.getConnection(ctx).QueryRow(ctx, sql, args...))
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, ErrOptimisticLockError
		}
		return nil, errors.Wrap(err, "failed to execute query", errors.WithSpan(span))
	}

	return updatedWorkspace, nil
}

func (w *workspaces) CreateWorkspace(ctx context.Context, workspace *models.Workspace) (*models.Workspace, error) {
	ctx, span := tracer.Start(ctx, "db.CreateWorkspace")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	createdByActorType, createdByActorID, createdByActorTRN, err := actorColumns(workspace.CreatedBy)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get created by actor columns", errors.WithSpan(span))
	}

	var runnerTags []byte
	var labelsJSON []byte
	if workspace.RunnerTags != nil {
		runnerTags, err = json.Marshal(workspace.RunnerTags)
		if err != nil {
			return nil, err
		}
	}

	if workspace.Labels != nil {
		labelsJSON, err = json.Marshal(workspace.Labels)
		if err != nil {
			return nil, err
		}
	} else {
		labelsJSON = []byte("{}")
	}

	// Lookup namespace for parent group
	parentNamespace, err := getNamespaceByGroupID(ctx, w.dbClient.getConnection(ctx), workspace.GroupID)
	if err != nil {
		if pgErr := asPgError(err); pgErr != nil && isInvalidIDViolation(pgErr) {
			return nil, ErrInvalidID
		}
		return nil, errors.Wrap(err, "failed to get namespace by group ID", errors.WithSpan(span))
	}

	if parentNamespace == nil {
		return nil, errors.New("invalid group parent: the specified parent group does not exist", errors.WithErrorCode(errors.EConflict), errors.WithSpan(span))
	}

	fullPath := fmt.Sprintf("%s/%s", parentNamespace.path, workspace.Name)

	timestamp := currentTime()

	// Creates the workspace and its namespace in one statement
	sql, args, err := toSQLWithTag("workspaces.CreateWorkspace", insertWithNamespace("workspaces", "workspace_id", fullPath,
		dialect.Insert("workspaces").Rows(goqu.Record{
			"id":                                    newResourceID(),
			"version":                               initialResourceVersion,
			"created_at":                            timestamp,
			"updated_at":                            timestamp,
			"name":                                  workspace.Name,
			"group_id":                              workspace.GroupID,
			"description":                           nullableString(workspace.Description),
			"current_state_version_id":              nullableString(workspace.CurrentStateVersionID),
			"current_apply_run_id":                  workspace.CurrentApplyRunID,
			"dirty_state":                           workspace.DirtyState,
			"locked":                                workspace.Locked,
			"max_job_duration":                      workspace.MaxJobDuration,
			"created_by":                            workspace.CreatedBy.Subject,
			"created_by_actor_type":                 createdByActorType,
			"created_by_actor_id":                   createdByActorID,
			"created_by_actor_trn":                  createdByActorTRN,
			"terraform_version":                     workspace.TerraformVersion,
			"prevent_destroy_plan":                  workspace.PreventDestroyPlan,
			"runner_tags":                           runnerTags,
			"drift_detection_enabled":               workspace.EnableDriftDetection,
			"provider_mirror_enabled":               workspace.EnableProviderMirror,
			"labels":                                labelsJSON,
			"output_visibility":                     workspace.OutputVisibility,
			"dependency_lock_file_object_store_key": workspace.DependencyLockFileObjectStoreKey,
			"dependency_lock_file_precedence":       workspace.DependencyLockFilePrecedence,
		}),
		w.getSelectFields(),
	))
	if err != nil {
		return nil, errors.Wrap(err, "failed to generate SQL", errors.WithSpan(span))
	}

	createdWorkspace, err := scanWorkspace(w.dbClient.getConnection(ctx).QueryRow(ctx, sql, args...))
	if err != nil {
		if pgErr := asPgError(err); pgErr != nil {
			if isUniqueViolation(pgErr) {
				return nil, errors.New("namespace %s already exists", fullPath, errors.WithErrorCode(errors.EConflict), errors.WithSpan(span))
			}

			if isForeignKeyViolation(pgErr) && pgErr.ConstraintName == "fk_group_id" {
				return nil, errors.New("invalid group parent: the specified parent group does not exist", errors.WithErrorCode(errors.EConflict), errors.WithSpan(span))
			}

			if isInvalidIDViolation(pgErr) {
				return nil, ErrInvalidID
			}
		}

		return nil, errors.Wrap(err, "failed to execute query", errors.WithSpan(span))
	}

	return createdWorkspace, nil
}

func (w *workspaces) DeleteWorkspace(ctx context.Context, workspace *models.Workspace) error {
	ctx, span := tracer.Start(ctx, "db.DeleteWorkspace")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	sql, args, err := toSQLWithTag("workspaces.DeleteWorkspace", dialect.From("workspaces").
		Prepared(true).
		With("workspaces",
			dialect.Delete("workspaces").
				Where(
					goqu.Ex{
						"id":      workspace.Metadata.ID,
						"version": workspace.Metadata.Version,
					},
				).Returning("*"),
		).Select(w.getSelectFields()...).
		InnerJoin(goqu.T("namespaces"), goqu.On(goqu.Ex{"workspaces.id": goqu.I("namespaces.workspace_id")})))
	if err != nil {
		return errors.Wrap(err, "failed to generate SQL", errors.WithSpan(span))
	}

	if _, err := scanWorkspace(w.dbClient.getConnection(ctx).QueryRow(ctx, sql, args...)); err != nil {
		if err == pgx.ErrNoRows {
			return ErrOptimisticLockError
		}

		return errors.Wrap(err, "failed to execute query", errors.WithSpan(span))
	}

	return nil
}

func (w *workspaces) GetWorkspacesForManagedIdentity(ctx context.Context, managedIdentityID string) ([]models.Workspace, error) {
	ctx, span := tracer.Start(ctx, "db.GetWorkspacesForManagedIdentity")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	sql, args, err := toSQLWithTag("workspaces.GetWorkspacesForManagedIdentity", dialect.From("workspaces").
		Prepared(true).
		Select(w.getSelectFields()...).
		InnerJoin(goqu.T("workspace_managed_identity_relation"), goqu.On(goqu.Ex{"workspaces.id": goqu.I("workspace_managed_identity_relation.workspace_id")})).
		InnerJoin(goqu.T("namespaces"), goqu.On(goqu.Ex{"workspaces.id": goqu.I("namespaces.workspace_id")})).
		Where(goqu.Ex{"workspace_managed_identity_relation.managed_identity_id": managedIdentityID}))
	if err != nil {
		return nil, errors.Wrap(err, "failed to generate SQL", errors.WithSpan(span))
	}

	rows, err := w.dbClient.getConnection(ctx).Query(ctx, sql, args...)
	if err != nil {
		return nil, errors.Wrap(err, "failed to execute query", errors.WithSpan(span))
	}

	defer rows.Close()

	// Scan rows
	results := []models.Workspace{}
	for rows.Next() {
		item, err := scanWorkspace(rows)
		if err != nil {
			return nil, errors.Wrap(err, "failed to scan row", errors.WithSpan(span))
		}

		results = append(results, *item)
	}

	return results, nil
}

// MigrateWorkspace migrates a workspace.
func (w *workspaces) MigrateWorkspace(ctx context.Context, workspace *models.Workspace, newParentGroup *models.Group) (*models.Workspace, error) {
	ctx, span := tracer.Start(ctx, "db.MigrateWorkspace")
	defer span.End()

	newPath := newParentGroup.FullPath + "/" + workspace.Name
	newParentID := newParentGroup.Metadata.ID

	tx, err := w.dbClient.getConnection(ctx).Begin(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin DB transaction", errors.WithSpan(span))
	}

	// Rollback is safe to call even if the tx is already closed, so if
	// the tx commits successfully, this is a no-op
	defer func() {
		if txErr := tx.Rollback(ctx); txErr != nil && txErr != pgx.ErrTxClosed {
			w.dbClient.logger.WithContextFields(ctx).Errorf("failed to rollback tx for MigrateWorkspace: %v", txErr)
		}
	}()

	timestamp := currentTime()

	// Substitute the affected paths in the namespaces table first so that the FullPath field below will be set correctly.
	if err = migrateNamespaces(ctx, tx, workspace.FullPath, newPath); err != nil {
		return nil, errors.Wrap(err, "failed to migrate namespaces", errors.WithSpan(span))
	}

	// Update the group_id field in the workspace being migrated.
	sql, args, err := toSQLWithTag("workspaces.MigrateWorkspace", dialect.From("workspaces").
		Prepared(true).
		With("workspaces",
			dialect.Update("workspaces").
				Set(
					goqu.Record{
						"version":    goqu.L("? + ?", goqu.C("version"), 1),
						"updated_at": timestamp,
						"group_id":   newParentID,
					},
				).Where(goqu.Ex{"id": workspace.Metadata.ID, "version": workspace.Metadata.Version}).
				Returning("*"),
		).Select(w.getSelectFields()...).
		InnerJoin(goqu.T("namespaces"), goqu.On(goqu.Ex{"workspaces.id": goqu.I("namespaces.workspace_id")})))
	if err != nil {
		return nil, errors.Wrap(err, "failed to generate SQL to update the migrating workspace's group ID", errors.WithSpan(span))
	}

	migratedWorkspace, err := scanWorkspace(tx.QueryRow(ctx, sql, args...))
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, ErrOptimisticLockError
		}
		return nil, errors.Wrap(err, "failed to execute query to update the migrating workspace's group ID", errors.WithSpan(span))
	}

	// Delete managed identity assignments to the workspace being migrated
	// if the home group path of the managed identity is no longer a direct ancestor of the workspace.
	sql, args, err = toSQLWithTag("workspaces.MigrateWorkspace", dialect.Delete("workspace_managed_identity_relation").
		Prepared(true).
		Where(goqu.And(
			goqu.I("workspace_managed_identity_relation.workspace_id").Eq(migratedWorkspace.Metadata.ID),
			goqu.I("workspace_managed_identity_relation.managed_identity_id").In(
				dialect.From(goqu.T("managed_identities")).
					InnerJoin(goqu.T("groups"),
						goqu.On(goqu.Ex{"managed_identities.group_id": goqu.I("groups.id")})).
					InnerJoin(goqu.T("namespaces"),
						goqu.On(goqu.Ex{"namespaces.group_id": goqu.I("groups.id")})).
					Select("managed_identities.id").
					Where(
						// Managed identity's home group path is no longer a direct ancestor of the workspace.
						goqu.I("namespaces.path").NotIn(migratedWorkspace.ExpandPath()),
					)),
		)))
	if err != nil {
		return nil, errors.Wrap(err, "failed to generate SQL to delete managed identity assignments", errors.WithSpan(span))
	}
	if _, err = tx.Exec(ctx, sql, args...); err != nil {
		return nil, errors.Wrap(err, "failed to execute query to delete managed identity assignments", errors.WithSpan(span))
	}

	// Delete namespace memberships of service accounts
	// where the namespace (workspace) is being migrated
	// and the home group path of the service account is no longer a direct ancestor of the namespace.
	sql, args, err = toSQLWithTag("workspaces.MigrateWorkspace", dialect.Delete("namespace_memberships").
		Prepared(true).
		Where(goqu.And(
			goqu.I("namespace_memberships.id").In(
				dialect.From(goqu.T("namespace_memberships")).
					InnerJoin(goqu.T("namespaces"),
						goqu.On(goqu.Ex{"namespace_memberships.namespace_id": goqu.I("namespaces.id")})).
					Select("namespace_memberships.id").
					Where(
						// Namespace membership is to the workspace being migrated.
						goqu.I("namespaces.workspace_id").Eq(migratedWorkspace.Metadata.ID),
					)),
			goqu.I("namespace_memberships.service_account_id").In(
				dialect.From(goqu.T("service_accounts")).
					InnerJoin(goqu.T("groups"),
						goqu.On(goqu.Ex{"service_accounts.group_id": goqu.I("groups.id")})).
					InnerJoin(goqu.T("namespaces"),
						goqu.On(goqu.Ex{"namespaces.group_id": goqu.I("groups.id")})).
					Select("service_accounts.id").
					Where(
						// Home group of the service account is no longer a direct ancestor of the namespace.
						goqu.I("namespaces.path").NotIn(migratedWorkspace.ExpandPath()),
					)),
		)))
	if err != nil {
		return nil, errors.Wrap(err, "failed to generate SQL to delete service account namespace memberships", errors.WithSpan(span))
	}
	if _, err = tx.Exec(ctx, sql, args...); err != nil {
		return nil, errors.Wrap(err, "failed to execute query to delete service account namespace memberships", errors.WithSpan(span))
	}

	// Delete workspace VCS provider links to workspaces
	// where the workspace is being migrated
	// and the home group path of the VCS provider link is no longer a direct ancestor of the workspace.
	sql, args, err = toSQLWithTag("workspaces.MigrateWorkspace", dialect.Delete("workspace_vcs_provider_links").
		Prepared(true).
		Where(goqu.And(
			goqu.I("workspace_vcs_provider_links.workspace_id").Eq(migratedWorkspace.Metadata.ID),
			goqu.I("workspace_vcs_provider_links.provider_id").In(
				dialect.From(goqu.T("vcs_providers")).
					InnerJoin(goqu.T("groups"),
						goqu.On(goqu.Ex{"vcs_providers.group_id": goqu.I("groups.id")})).
					InnerJoin(goqu.T("namespaces"),
						goqu.On(goqu.Ex{"namespaces.group_id": goqu.I("groups.id")})).
					Select("vcs_providers.id").
					Where(
						// Home group of the provider is no longer a direct ancestor of the namespace.
						goqu.I("namespaces.path").NotIn(migratedWorkspace.ExpandPath()),
					)),
		)))
	if err != nil {
		return nil, errors.Wrap(err, "failed to generate SQL to delete workspace VCS provider links", errors.WithSpan(span))
	}
	if _, err = tx.Exec(ctx, sql, args...); err != nil {
		return nil, errors.Wrap(err, "failed to execute query to delete workspace VCS provider links", errors.WithSpan(span))
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, errors.Wrap(err, "failed to commit workspace migration transaction", errors.WithSpan(span))
	}

	return migratedWorkspace, nil
}

func (w *workspaces) getWorkspace(ctx context.Context, exp goqu.Ex) (*models.Workspace, error) {
	query := dialect.From(goqu.T("workspaces")).
		Prepared(true).
		Select(w.getSelectFields()...).
		InnerJoin(goqu.T("namespaces"), goqu.On(goqu.Ex{"workspaces.id": goqu.I("namespaces.workspace_id")})).
		Where(exp)

	sql, args, err := toSQLWithTag("workspaces.getWorkspace", query)
	if err != nil {
		return nil, err
	}

	workspace, err := scanWorkspace(w.dbClient.getConnection(ctx).QueryRow(ctx, sql, args...))
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}

		if pgErr := asPgError(err); pgErr != nil {
			if isInvalidIDViolation(pgErr) {
				return nil, ErrInvalidID
			}
		}

		return nil, err
	}

	return workspace, nil
}

func (w *workspaces) getSelectFields() []interface{} {
	return append(qualifiedFields("workspaces", workspaceFieldList), "namespaces.path")
}

// workspaceRow holds the workspaceFieldList columns. Every target accepts NULL so the same row also
// scans the workspaces side of a LEFT JOIN, where a non-workspace row has NULL in every column.
type workspaceRow struct {
	id                    sql.NullString
	createdAt, updatedAt  *time.Time
	version               sql.NullInt64
	name                  sql.NullString
	groupID               sql.NullString
	description           sql.NullString
	currentStateVersionID sql.NullString
	currentApplyRunID     *string
	dirtyState            sql.NullBool
	locked                sql.NullBool
	maxJobDuration        *int32
	createdBy             sql.NullString
	createdByActorType    sql.NullString
	createdByActorID      sql.NullString
	createdByActorTRN     sql.NullString
	terraformVersion      sql.NullString
	preventDestroyPlan    sql.NullBool
	runnerTags            []string
	driftDetection        *bool
	providerMirror        *bool
	labelsJSON            []byte
	outputVisibility      *models.NamespaceOutputVisibilityLevel
	dependencyLockFileKey *string
	lockFilePrecedence    *models.DependencyLockFilePrecedence
}

// targets returns the scan destinations in workspaceFieldList order.
func (r *workspaceRow) targets() []interface{} {
	return []interface{}{
		&r.id,
		&r.createdAt,
		&r.updatedAt,
		&r.version,
		&r.createdBy,
		&r.createdByActorType,
		&r.createdByActorID,
		&r.createdByActorTRN,
		&r.name,
		&r.groupID,
		&r.description,
		&r.currentStateVersionID,
		&r.currentApplyRunID,
		&r.dirtyState,
		&r.locked,
		&r.maxJobDuration,
		&r.terraformVersion,
		&r.preventDestroyPlan,
		&r.runnerTags,
		&r.driftDetection,
		&r.providerMirror,
		&r.labelsJSON,
		&r.outputVisibility,
		&r.dependencyLockFileKey,
		&r.lockFilePrecedence,
	}
}

func (r *workspaceRow) toModel(fullPath string) (*models.Workspace, error) {
	createdByActor := scanActor(r.createdBy, r.createdByActorType, r.createdByActorID, r.createdByActorTRN)

	ws := &models.Workspace{
		Metadata: models.ResourceMetadata{
			ID:                   r.id.String,
			CreationTimestamp:    r.createdAt,
			LastUpdatedTimestamp: r.updatedAt,
			Version:              int(r.version.Int64),
			TRN:                  trn.TypeWorkspace.Build(fullPath),
		},
		Name:                             r.name.String,
		FullPath:                         fullPath,
		GroupID:                          r.groupID.String,
		Description:                      r.description.String,
		CurrentStateVersionID:            r.currentStateVersionID.String,
		CurrentApplyRunID:                r.currentApplyRunID,
		DirtyState:                       r.dirtyState.Bool,
		Locked:                           r.locked.Bool,
		MaxJobDuration:                   r.maxJobDuration,
		CreatedBy:                        createdByActor,
		TerraformVersion:                 r.terraformVersion.String,
		PreventDestroyPlan:               r.preventDestroyPlan.Bool,
		RunnerTags:                       r.runnerTags,
		EnableDriftDetection:             r.driftDetection,
		EnableProviderMirror:             r.providerMirror,
		OutputVisibility:                 r.outputVisibility,
		DependencyLockFileObjectStoreKey: r.dependencyLockFileKey,
		DependencyLockFilePrecedence:     r.lockFilePrecedence,
	}

	if len(r.labelsJSON) > 0 {
		if err := json.Unmarshal(r.labelsJSON, &ws.Labels); err != nil {
			return nil, fmt.Errorf("failed to unmarshal labels JSON: %w", err)
		}
	}

	return ws, nil
}

// scanWorkspace scans a row selected with getSelectFields.
func scanWorkspace(row scanner) (*models.Workspace, error) {
	r := &workspaceRow{}
	var fullPath string

	if err := row.Scan(append(r.targets(), &fullPath)...); err != nil {
		return nil, err
	}

	return r.toModel(fullPath)
}
