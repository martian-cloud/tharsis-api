package db

//go:generate go tool mockery --name Groups --inpackage --case underscore

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/doug-martin/goqu/v9"
	"github.com/doug-martin/goqu/v9/exp"
	"github.com/jackc/pgx/v5"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/pagination"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

// Groups encapsulates the logic to access groups from the database
type Groups interface {
	// GetGroupByID returns a group by ID
	GetGroupByID(ctx context.Context, id string) (*models.Group, error)
	// GetGroupByTRN returns a group by trn
	GetGroupByTRN(ctx context.Context, trnValue string) (*models.Group, error)
	// DeleteGroup deletes a group
	DeleteGroup(ctx context.Context, group *models.Group) error
	// GetGroups returns a list of groups
	GetGroups(ctx context.Context, input *GetGroupsInput) (*GroupsResult, error)
	// CreateGroup creates a new group
	CreateGroup(ctx context.Context, group *models.Group) (*models.Group, error)
	// UpdateGroup updates an existing group
	UpdateGroup(ctx context.Context, group *models.Group) (*models.Group, error)
	// GetChildDepth returns the depth of tree containing this group and its descendants.
	GetChildDepth(ctx context.Context, group *models.Group) (int, error)
	// MigrateGroup re-parents an existing group
	MigrateGroup(ctx context.Context, group, newParentGroup *models.Group) (*models.Group, error)
	// GetHasChildrenByGroupIDs reports, for each of the given groups, whether it contains any subgroups or workspaces.
	// Groups that don't exist are left out of the result.
	GetHasChildrenByGroupIDs(ctx context.Context, idList []string) ([]GroupHasChildren, error)
}

// GroupHasChildren reports whether a group contains any subgroups or workspaces.
type GroupHasChildren struct {
	GroupID     string
	FullPath    string
	HasChildren bool
}

// GroupFilter contains the supported fields for filtering Group resources
type GroupFilter struct {
	ParentID *string
	// RootNamespaceMemberships limits results to groups at or under one of the caller's root
	// member namespace paths. Non-nil empty = no memberships (matches nothing); nil = no filter.
	RootNamespaceMemberships []models.MembershipNamespace
	Search                   *string
	GroupIDs                 []string
	RootOnly                 bool
	GroupPaths               []string
	NamespacePathPrefix      *string
	FavoriteUserID           *string
	ExcludeFavoriteUserID    *string
}

// GroupSortableField represents the fields that a group can be sorted by
type GroupSortableField string

// GroupSortableField constants
const (
	GroupSortableFieldFullPathAsc    GroupSortableField = "FULL_PATH_ASC"
	GroupSortableFieldFullPathDesc   GroupSortableField = "FULL_PATH_DESC"
	GroupSortableFieldGroupLevelAsc  GroupSortableField = "GROUP_LEVEL_ASC"
	GroupSortableFieldGroupLevelDesc GroupSortableField = "GROUP_LEVEL_DESC"
)

func (gs GroupSortableField) getFieldDescriptor() *pagination.FieldDescriptor {
	switch gs {
	case GroupSortableFieldFullPathAsc, GroupSortableFieldFullPathDesc:
		return &pagination.FieldDescriptor{Key: "full_path", Table: "namespaces", Col: "path"}
	case GroupSortableFieldGroupLevelAsc, GroupSortableFieldGroupLevelDesc:
		return &pagination.FieldDescriptor{Key: "full_path", Table: "namespaces", Col: "path"}
	default:
		return nil
	}
}

func (gs GroupSortableField) getSortDirection() pagination.SortDirection {
	if strings.HasSuffix(string(gs), "_DESC") {
		return pagination.DescSort
	}
	return pagination.AscSort
}

func (gs GroupSortableField) getTransformFunc() pagination.SortTransformFunc {
	switch gs {
	case GroupSortableFieldGroupLevelAsc, GroupSortableFieldGroupLevelDesc:
		return func(s string) string {
			return fmt.Sprintf("array_length(string_to_array(%s, '/'), 1)", s)
		}
	default:
		return nil
	}
}

// GetGroupsInput is the input for listing groups
type GetGroupsInput struct {
	// Sort specifies the field to sort on and direction
	Sort *GroupSortableField
	// PaginationOptions supports cursor based pagination
	PaginationOptions *pagination.Options
	// Filter is used to filter the results
	Filter *GroupFilter
}

// GroupsResult contains the response data and page information
type GroupsResult struct {
	PageInfo *pagination.PageInfo
	Groups   []models.Group
}

var groupFieldList = append(metadataAndCreatedByFieldList, "name", "description", "parent_id", "runner_tags", "drift_detection_enabled", "provider_mirror_enabled", "output_visibility", "dependency_lock_file_precedence")

type groups struct {
	dbClient *Client
}

// NewGroups returns an instance of the Groups interface
func NewGroups(dbClient *Client) Groups {
	return &groups{dbClient: dbClient}
}

func (g *groups) GetGroupByID(ctx context.Context, id string) (*models.Group, error) {
	ctx, span := tracer.Start(ctx, "db.GetGroupByID")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	return g.getGroup(ctx, goqu.Ex{"groups.id": id})
}

func (g *groups) GetGroupByTRN(ctx context.Context, trnValue string) (*models.Group, error) {
	ctx, span := tracer.Start(ctx, "db.GetGroupByTRN")
	span.SetAttributes(attribute.String("trn", trnValue))
	defer span.End()

	parsed, err := trn.TypeGroup.Parse(trnValue)
	if err != nil {
		return nil, errors.Wrap(err, "failed to parse TRN", errors.WithErrorCode(errors.EInvalid), errors.WithSpan(span))
	}

	return g.getGroup(ctx, goqu.Ex{"namespaces.path": parsed.Path()})
}

func (g *groups) GetGroups(ctx context.Context, input *GetGroupsInput) (*GroupsResult, error) {
	ctx, span := tracer.Start(ctx, "db.GetGroups")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	ex := goqu.And()

	if input.Filter != nil {
		if len(input.Filter.GroupIDs) > 0 {
			ex = ex.Append(goqu.I("groups.id").In(input.Filter.GroupIDs))
		}

		if input.Filter.ParentID != nil {
			ex = ex.Append(goqu.I("groups.parent_id").Eq(*input.Filter.ParentID))
		}

		switch {
		case input.Filter.RootNamespaceMemberships != nil:
			// The caller is restricted to its member namespaces.
			if input.Filter.RootOnly {
				// Root groups only: exact match on the caller's top-most member namespaces.
				if len(input.Filter.RootNamespaceMemberships) == 0 {
					// No root memberships: match nothing (deny-by-default). Append a false
					// predicate rather than returning early so the normal count/pagination
					// path still builds a valid result.
					ex = ex.Append(goqu.L("false"))
				} else {
					ids := make([]string, len(input.Filter.RootNamespaceMemberships))
					for i, ns := range input.Filter.RootNamespaceMemberships {
						ids[i] = ns.ID
					}
					ex = ex.Append(goqu.I("namespaces.id").In(ids))
				}
			} else {
				// All groups the caller is a member of (roots and their descendants).
				ex = ex.Append(membershipFilterByRootNamespaces(input.Filter.RootNamespaceMemberships))
			}
		case input.Filter.RootOnly:
			// No membership restriction (e.g. admin): all top-level groups.
			ex = ex.Append(goqu.I("groups.parent_id").Eq(nil))
		}

		if input.Filter.Search != nil && *input.Filter.Search != "" {
			ex = ex.Append(goqu.I("namespaces.path").ILike("%" + *input.Filter.Search + "%"))
		}

		if len(input.Filter.GroupPaths) > 0 {
			ex = ex.Append(goqu.I("namespaces.path").In(input.Filter.GroupPaths))
		}

		if input.Filter.NamespacePathPrefix != nil {
			ex = ex.Append(goqu.Or(
				goqu.I("namespaces.path").Eq(*input.Filter.NamespacePathPrefix),
				goqu.I("namespaces.path").Like(escapeLikePattern(*input.Filter.NamespacePathPrefix)+"/%"),
			))
		}

	}

	query := dialect.From(goqu.T("groups")).
		Select(g.getSelectFields()...).
		InnerJoin(goqu.T("namespaces"), goqu.On(goqu.Ex{"groups.id": goqu.I("namespaces.group_id")}))

	if input.Filter != nil && input.Filter.FavoriteUserID != nil {
		query = query.InnerJoin(goqu.T("namespace_favorites"), goqu.On(goqu.And(
			goqu.Ex{"namespace_favorites.group_id": goqu.I("groups.id")},
			goqu.Ex{"namespace_favorites.user_id": *input.Filter.FavoriteUserID},
		)))
	}

	if input.Filter != nil && input.Filter.ExcludeFavoriteUserID != nil {
		query = query.LeftJoin(
			goqu.T("namespace_favorites").As("exclude_favs"),
			goqu.On(goqu.And(
				goqu.Ex{"exclude_favs.group_id": goqu.I("groups.id")},
				goqu.Ex{"exclude_favs.user_id": *input.Filter.ExcludeFavoriteUserID},
			)),
		)
		ex = ex.Append(goqu.I("exclude_favs.id").IsNull())
	}

	query = query.Where(ex)

	sortDirection := pagination.AscSort

	var sortBy *pagination.FieldDescriptor
	var sortTransformFunc pagination.SortTransformFunc
	if input.Sort != nil {
		sortDirection = input.Sort.getSortDirection()
		sortBy = input.Sort.getFieldDescriptor()
		sortTransformFunc = input.Sort.getTransformFunc()
	}

	qBuilder, err := pagination.NewPaginatedQueryBuilder(
		input.PaginationOptions,
		&pagination.FieldDescriptor{Key: "id", Table: "groups", Col: "id"},
		pagination.WithSortByField(sortBy, sortDirection),
		pagination.WithSortByTransform(sortTransformFunc),
		pagination.WithQueryTag("group.GetGroups"),
	)
	if err != nil {
		return nil, errors.Wrap(err, "failed to build query", errors.WithSpan(span))
	}

	rows, err := qBuilder.Execute(ctx, g.dbClient.getConnection(ctx), query)
	if err != nil {
		return nil, errors.Wrap(err, "failed to execute query", errors.WithSpan(span))
	}

	defer rows.Close()

	// Scan rows
	results := []models.Group{}
	for rows.Next() {
		item, err := scanGroup(rows)
		if err != nil {
			return nil, errors.Wrap(err, "failed to scan row", errors.WithSpan(span))
		}

		results = append(results, *item)
	}

	if err := rows.Finalize(&results); err != nil {
		return nil, errors.Wrap(err, "failed to finalize rows", errors.WithSpan(span))
	}

	result := GroupsResult{
		PageInfo: rows.GetPageInfo(),
		Groups:   results,
	}

	return &result, nil
}

func (g *groups) CreateGroup(ctx context.Context, group *models.Group) (*models.Group, error) {
	ctx, span := tracer.Start(ctx, "db.CreateGroup")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	createdByActorType, createdByActorID, createdByActorTRN, err := actorColumns(group.CreatedBy)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get created by actor columns", errors.WithSpan(span))
	}

	var runnerTags []byte
	if group.RunnerTags != nil {
		decoded, err := json.Marshal(group.RunnerTags)
		if err != nil {
			return nil, err
		}
		runnerTags = decoded
	}

	fullPath := group.Name

	// Lookup namespace for parent group if this is a nested group
	if group.ParentID != "" {
		parentNamespace, err := getNamespaceByGroupID(ctx, g.dbClient.getConnection(ctx), group.ParentID)
		if err != nil {
			if pgErr := asPgError(err); pgErr != nil && isInvalidIDViolation(pgErr) {
				return nil, ErrInvalidID
			}
			return nil, errors.Wrap(err, "failed to get namespace by group ID", errors.WithSpan(span))
		}

		if parentNamespace == nil {
			return nil, errors.New("invalid group parent: the specified parent group does not exist", errors.WithErrorCode(errors.EConflict), errors.WithSpan(span))
		}

		fullPath = fmt.Sprintf("%s/%s", parentNamespace.path, fullPath)
	}

	timestamp := currentTime()

	// Creates the group and its namespace in one statement
	sql, args, err := toSQLWithTag("group.CreateGroup", insertWithNamespace("groups", "group_id", fullPath,
		dialect.Insert("groups").Rows(goqu.Record{
			"id":                              newResourceID(),
			"version":                         initialResourceVersion,
			"created_at":                      timestamp,
			"updated_at":                      timestamp,
			"name":                            group.Name,
			"description":                     nullableString(group.Description),
			"parent_id":                       nullableString(group.ParentID),
			"created_by":                      group.CreatedBy.Subject,
			"created_by_actor_type":           createdByActorType,
			"created_by_actor_id":             createdByActorID,
			"created_by_actor_trn":            createdByActorTRN,
			"runner_tags":                     runnerTags,
			"drift_detection_enabled":         group.EnableDriftDetection,
			"provider_mirror_enabled":         group.EnableProviderMirror,
			"output_visibility":               group.OutputVisibility,
			"dependency_lock_file_precedence": group.DependencyLockFilePrecedence,
		}),
		g.getSelectFields(),
	))
	if err != nil {
		return nil, errors.Wrap(err, "failed to generate SQL", errors.WithSpan(span))
	}

	createdGroup, err := scanGroup(g.dbClient.getConnection(ctx).QueryRow(ctx, sql, args...))
	if err != nil {
		if pgErr := asPgError(err); pgErr != nil {
			if isUniqueViolation(pgErr) {
				return nil, errors.New("namespace %s already exists", fullPath, errors.WithErrorCode(errors.EConflict), errors.WithSpan(span))
			}

			if isForeignKeyViolation(pgErr) && pgErr.ConstraintName == "fk_parent_id" {
				return nil, errors.New("invalid group parent: the specified parent group does not exist", errors.WithErrorCode(errors.EConflict), errors.WithSpan(span))
			}

			if isInvalidIDViolation(pgErr) {
				return nil, ErrInvalidID
			}
		}

		return nil, errors.Wrap(err, "failed to execute query", errors.WithSpan(span))
	}

	return createdGroup, nil
}

func (g *groups) UpdateGroup(ctx context.Context, group *models.Group) (*models.Group, error) {
	ctx, span := tracer.Start(ctx, "db.UpdateGroup")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	var runnerTags []byte
	var err error
	if group.RunnerTags != nil {
		runnerTags, err = json.Marshal(group.RunnerTags)
		if err != nil {
			return nil, err
		}
	}

	timestamp := currentTime()

	sql, args, err := toSQLWithTag("group.UpdateGroup", dialect.From("groups").
		Prepared(true).
		With("groups",
			dialect.Update("groups").
				Set(
					goqu.Record{
						"version":                         goqu.L("? + ?", goqu.C("version"), 1),
						"updated_at":                      timestamp,
						"description":                     nullableString(group.Description),
						"runner_tags":                     runnerTags,
						"drift_detection_enabled":         group.EnableDriftDetection,
						"provider_mirror_enabled":         group.EnableProviderMirror,
						"output_visibility":               group.OutputVisibility,
						"dependency_lock_file_precedence": group.DependencyLockFilePrecedence,
					},
				).Where(goqu.Ex{"id": group.Metadata.ID, "version": group.Metadata.Version}).
				Returning("*"),
		).Select(g.getSelectFields()...).
		InnerJoin(goqu.T("namespaces"), goqu.On(goqu.Ex{"groups.id": goqu.I("namespaces.group_id")})))
	if err != nil {
		return nil, errors.Wrap(err, "failed to generate SQL", errors.WithSpan(span))
	}

	updatedGroup, err := scanGroup(g.dbClient.getConnection(ctx).QueryRow(ctx, sql, args...))
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, ErrOptimisticLockError
		}
		return nil, errors.Wrap(err, "failed to execute query", errors.WithSpan(span))
	}

	return updatedGroup, nil
}

// GetChildDepth returns the depth of the descendant tree, EXCLUDING this group.
func (g *groups) GetChildDepth(ctx context.Context, group *models.Group) (int, error) {
	ctx, span := tracer.Start(ctx, "db.GetChildDepth")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	conn := g.dbClient.getConnection(ctx)
	// Apparently does not need a deferred close.

	depth, err := g.getChildDepth(ctx, conn, span, group.Metadata.ID)
	// any error has already been recorded to the tracing span
	if err != nil {
		return -1, err
	}

	return depth, nil
}

// getChildDepth is self-recursive and returns the depth of the descendant tree, EXCLUDING this group.
func (g *groups) getChildDepth(ctx context.Context, conn connection, span trace.Span, id string) (int, error) {
	// Scan rows
	resp, err := g.GetGroups(ctx, &GetGroupsInput{Filter: &GroupFilter{ParentID: &id}})
	if err != nil {
		return 0, err
	}

	if len(resp.Groups) == 0 {
		return 0, nil
	}

	maxChildDepth := 0
	for _, child := range resp.Groups {
		candidate, err := g.getChildDepth(ctx, conn, span, child.Metadata.ID)
		if err != nil {
			return 0, errors.Wrap(err, "failed to recurse", errors.WithSpan(span))
		}

		if candidate > maxChildDepth {
			maxChildDepth = candidate
		}
	}

	return maxChildDepth + 1, nil
}

// namespaceInMigratedTreeExpr builds the predicate for "the namespace aliased as nsAlias is the group
// being migrated, or something beneath it". newPath is the group's new full path and escapedPath is
// that path with LIKE metacharacters escaped. The equality arm only ever fires for a group namespace,
// since a workspace never shares a path with a group.
func (g *groups) namespaceInMigratedTreeExpr(nsAlias, newPath, escapedPath string) exp.Expression {
	return goqu.Or(
		goqu.I(nsAlias+".path").Eq(newPath),
		goqu.I(nsAlias+".path").Like(escapedPath+"/%"),
	)
}

// principalOutOfScopeExpr builds the predicate for "the group the principal lives in, aliased as
// principalNS, is neither the namespace the principal is assigned to, aliased as resourceNS, nor one
// of its ancestors" -- which is what makes an assignment stale once a group has been migrated.
// Inheritance only runs downward: a namespace may use a principal from itself or from an ancestor,
// never from a sibling or a descendant.
//
// This is the SQL spelling of the check each service makes before storing such a row (see
// nsutils.IsDescendantOfPath, which is HasPrefix(descendant, ancestor+"/")), so a row that survives
// here is one the service would still accept today. The comparison is correlated per row rather than
// made against the migrated group's own ancestor paths on purpose: a principal that lives between the
// migrated group and the namespace it is assigned to moved along with it, and its assignment is still
// in scope afterwards.
//
// The prefix is tested with starts_with() rather than LIKE because the pattern is a column: there is
// no literal to hand to escapeLikePattern, and an underscore is legal in a group name
// (models.verifyValidName) where LIKE would read it as a single-character wildcard. The trailing
// separator is what stops a name-prefixed sibling -- team against teamwork -- from passing as an
// ancestor.
func (g *groups) principalOutOfScopeExpr(resourceNS, principalNS string) exp.Expression {
	return goqu.And(
		goqu.I(principalNS+".path").Neq(goqu.I(resourceNS+".path")),
		goqu.L("NOT starts_with(?, ? || '/')", goqu.I(resourceNS+".path"), goqu.I(principalNS+".path")),
	)
}

// MigrateGroup migrates a group.  If moving group to become a root group, newParentGroup must be set to nil.
func (g *groups) MigrateGroup(ctx context.Context, group, newParentGroup *models.Group) (*models.Group, error) {
	ctx, span := tracer.Start(ctx, "db.MigrateGroup")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	var newPath, newParentID string
	if newParentGroup == nil {
		// Moving to root group.
		newPath = group.Name
	} else {
		newPath = newParentGroup.FullPath + "/" + group.Name
		newParentID = newParentGroup.Metadata.ID
	}

	// Escape LIKE metacharacters so that an underscore in the path isn't treated as a
	// single-character wildcard by PostgreSQL.
	escapedPath := escapeLikePattern(newPath)

	tx, err := g.dbClient.getConnection(ctx).Begin(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin DB transaction", errors.WithSpan(span))
	}

	// Rollback is safe to call even if the tx is already closed, so if
	// the tx commits successfully, this is a no-op
	defer func() {
		if txErr := tx.Rollback(ctx); txErr != nil && txErr != pgx.ErrTxClosed {
			g.dbClient.logger.WithContextFields(ctx).Errorf("failed to rollback tx for MigrateGroup: %v", txErr)
		}
	}()

	timestamp := currentTime()

	// Substitute the affected paths in the namespaces table first so that the FullPath field below will be set correctly.
	if err = migrateNamespaces(ctx, tx, group.FullPath, newPath); err != nil {
		return nil, errors.Wrap(err, "failed to migrate namespaces", errors.WithSpan(span))
	}

	// Update the parent_id field in the group being migrated.
	sql, args, err := toSQLWithTag("group.MigrateGroup", dialect.From("groups").
		Prepared(true).
		With("groups",
			dialect.Update("groups").
				Set(
					goqu.Record{
						"version":    goqu.L("? + ?", goqu.C("version"), 1),
						"updated_at": timestamp,
						"parent_id":  nullableString(newParentID),
					},
				).Where(goqu.Ex{"id": group.Metadata.ID, "version": group.Metadata.Version}).
				Returning("*"),
		).Select(g.getSelectFields()...).
		InnerJoin(goqu.T("namespaces"), goqu.On(goqu.Ex{"groups.id": goqu.I("namespaces.group_id")})))
	if err != nil {
		return nil, errors.Wrap(err, "failed to generate SQL to update the migrating group's parent ID", errors.WithSpan(span))
	}

	migratedGroup, err := scanGroup(tx.QueryRow(ctx, sql, args...))
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, ErrOptimisticLockError
		}
		return nil, errors.Wrap(err, "failed to execute query to update the migrating group's parent ID", errors.WithSpan(span))
	}

	// The four deletes below all answer the same question about a different pair of tables: is the
	// principal this row assigns -- a managed identity, a service account, a VCS provider -- still in
	// scope for the namespace it is assigned to, now that the namespace has moved? Each is a correlated
	// EXISTS over the row being considered that joins out to the namespace on either side of it and
	// applies the two shared predicates below.

	// Delete managed identity assignments to a workspace
	// where the workspace is in the tree being migrated
	// and the home group of the managed identity is no longer an ancestor of the workspace.
	sql, args, err = toSQLWithTag("group.MigrateGroup", dialect.Delete("workspace_managed_identity_relation").
		Prepared(true).
		Where(goqu.L("EXISTS ?",
			dialect.From(goqu.T("namespaces").As("resource_ns")).
				InnerJoin(goqu.T("managed_identities"),
					goqu.On(goqu.Ex{"managed_identities.id": goqu.I("workspace_managed_identity_relation.managed_identity_id")})).
				InnerJoin(goqu.T("namespaces").As("principal_ns"),
					goqu.On(goqu.Ex{"principal_ns.group_id": goqu.I("managed_identities.group_id")})).
				Select(goqu.L("1")).
				Where(
					goqu.I("resource_ns.workspace_id").Eq(goqu.I("workspace_managed_identity_relation.workspace_id")),
					g.namespaceInMigratedTreeExpr("resource_ns", newPath, escapedPath),
					g.principalOutOfScopeExpr("resource_ns", "principal_ns"),
				))))
	if err != nil {
		return nil, errors.Wrap(err, "failed to generate SQL to delete managed identity assignments", errors.WithSpan(span))
	}
	if _, err = tx.Exec(ctx, sql, args...); err != nil {
		return nil, errors.Wrap(err, "failed to execute query to delete managed identity assignments", errors.WithSpan(span))
	}

	// Delete service accounts assigned to runners
	// where the runner is in the tree being migrated
	// and the group of the service account is no longer the runner's group or an ancestor of it.
	sql, args, err = toSQLWithTag("group.MigrateGroup", dialect.Delete("service_account_runner_relation").
		Prepared(true).
		Where(goqu.L("EXISTS ?",
			dialect.From(goqu.T("runners")).
				InnerJoin(goqu.T("namespaces").As("resource_ns"),
					goqu.On(goqu.Ex{"resource_ns.group_id": goqu.I("runners.group_id")})).
				InnerJoin(goqu.T("service_accounts"),
					goqu.On(goqu.Ex{"service_accounts.id": goqu.I("service_account_runner_relation.service_account_id")})).
				InnerJoin(goqu.T("namespaces").As("principal_ns"),
					goqu.On(goqu.Ex{"principal_ns.group_id": goqu.I("service_accounts.group_id")})).
				Select(goqu.L("1")).
				Where(
					goqu.I("runners.id").Eq(goqu.I("service_account_runner_relation.runner_id")),
					g.namespaceInMigratedTreeExpr("resource_ns", newPath, escapedPath),
					g.principalOutOfScopeExpr("resource_ns", "principal_ns"),
				))))
	if err != nil {
		return nil, errors.Wrap(err, "failed to generate SQL to delete runner service account assignments", errors.WithSpan(span))
	}
	if _, err = tx.Exec(ctx, sql, args...); err != nil {
		return nil, errors.Wrap(err, "failed to execute query to delete runner service account assignments", errors.WithSpan(span))
	}

	// Delete namespace memberships of service accounts
	// where the namespace (group or workspace) is in the tree being migrated
	// and the home group of the service account is no longer that namespace or an ancestor of it.
	// The join to service_accounts is what confines this to service account memberships: a membership
	// held by a user or a team has a null service_account_id and cannot match.
	sql, args, err = toSQLWithTag("group.MigrateGroup", dialect.Delete("namespace_memberships").
		Prepared(true).
		Where(goqu.L("EXISTS ?",
			dialect.From(goqu.T("namespaces").As("resource_ns")).
				InnerJoin(goqu.T("service_accounts"),
					goqu.On(goqu.Ex{"service_accounts.id": goqu.I("namespace_memberships.service_account_id")})).
				InnerJoin(goqu.T("namespaces").As("principal_ns"),
					goqu.On(goqu.Ex{"principal_ns.group_id": goqu.I("service_accounts.group_id")})).
				Select(goqu.L("1")).
				Where(
					goqu.I("resource_ns.id").Eq(goqu.I("namespace_memberships.namespace_id")),
					g.namespaceInMigratedTreeExpr("resource_ns", newPath, escapedPath),
					g.principalOutOfScopeExpr("resource_ns", "principal_ns"),
				))))
	if err != nil {
		return nil, errors.Wrap(err, "failed to generate SQL to delete service account namespace memberships", errors.WithSpan(span))
	}
	if _, err = tx.Exec(ctx, sql, args...); err != nil {
		return nil, errors.Wrap(err, "failed to execute query to delete service account namespace memberships", errors.WithSpan(span))
	}

	// Delete workspace VCS provider links
	// where the workspace is in the tree being migrated
	// and the home group of the VCS provider is no longer an ancestor of the workspace.
	sql, args, err = toSQLWithTag("group.MigrateGroup", dialect.Delete("workspace_vcs_provider_links").
		Prepared(true).
		Where(goqu.L("EXISTS ?",
			dialect.From(goqu.T("namespaces").As("resource_ns")).
				InnerJoin(goqu.T("vcs_providers"),
					goqu.On(goqu.Ex{"vcs_providers.id": goqu.I("workspace_vcs_provider_links.provider_id")})).
				InnerJoin(goqu.T("namespaces").As("principal_ns"),
					goqu.On(goqu.Ex{"principal_ns.group_id": goqu.I("vcs_providers.group_id")})).
				Select(goqu.L("1")).
				Where(
					goqu.I("resource_ns.workspace_id").Eq(goqu.I("workspace_vcs_provider_links.workspace_id")),
					g.namespaceInMigratedTreeExpr("resource_ns", newPath, escapedPath),
					g.principalOutOfScopeExpr("resource_ns", "principal_ns"),
				))))
	if err != nil {
		return nil, errors.Wrap(err, "failed to generate SQL to delete workspace VCS provider links", errors.WithSpan(span))
	}
	if _, err = tx.Exec(ctx, sql, args...); err != nil {
		return nil, errors.Wrap(err, "failed to execute query to delete workspace VCS provider links", errors.WithSpan(span))
	}

	// Delete service accounts allowed to approve a policy
	// where the policy's owning group is in the tree being migrated
	// and the group of the service account is no longer that group or an ancestor of it.
	sql, args, err = toSQLWithTag("group.MigrateGroup", dialect.Delete("policy_allowed_service_accounts").
		Prepared(true).
		Where(goqu.L("EXISTS ?",
			dialect.From(goqu.T("policies")).
				InnerJoin(goqu.T("namespaces").As("resource_ns"),
					goqu.On(goqu.Ex{"resource_ns.group_id": goqu.I("policies.group_id")})).
				InnerJoin(goqu.T("service_accounts"),
					goqu.On(goqu.Ex{"service_accounts.id": goqu.I("policy_allowed_service_accounts.service_account_id")})).
				InnerJoin(goqu.T("namespaces").As("principal_ns"),
					goqu.On(goqu.Ex{"principal_ns.group_id": goqu.I("service_accounts.group_id")})).
				Select(goqu.L("1")).
				Where(
					goqu.I("policies.id").Eq(goqu.I("policy_allowed_service_accounts.policy_id")),
					g.namespaceInMigratedTreeExpr("resource_ns", newPath, escapedPath),
					g.principalOutOfScopeExpr("resource_ns", "principal_ns"),
				))))
	if err != nil {
		return nil, errors.Wrap(err, "failed to generate SQL to delete policy allowed service accounts", errors.WithSpan(span))
	}
	if _, err = tx.Exec(ctx, sql, args...); err != nil {
		return nil, errors.Wrap(err, "failed to execute query to delete policy allowed service accounts", errors.WithSpan(span))
	}

	// Find the new root group ID.
	newRootGroupRow, err := getNamespaceByPath(ctx, tx, migratedGroup.GetRootGroupPath())
	if err != nil {
		return nil, errors.Wrap(err, "failed to get new root group", errors.WithSpan(span))
	}
	if newRootGroupRow == nil {
		return nil, errors.New("failed to get new root group", errors.WithSpan(span))
	}
	newRootGroupID := newRootGroupRow.groupID

	// For any affected Terraform providers, find all of them under the new path and update the root_group_id
	// wherever it is not equal to the new root group ID.
	sql, args, err = toSQLWithTag("group.MigrateGroup", dialect.Update("terraform_providers").
		Prepared(true).
		Set(
			goqu.Record{
				"version":       goqu.L("? + ?", goqu.C("version"), 1),
				"updated_at":    timestamp,
				"root_group_id": newRootGroupID,
			},
		).
		Where(
			goqu.And(
				goqu.I("terraform_providers.group_id").In(
					dialect.From(goqu.T("namespaces")).
						Select("group_id").
						Where(
							// Namespace is a group and is in the tree being migrated.
							goqu.And(
								goqu.I("group_id").Neq(nil),
								goqu.Or(
									goqu.I("path").Eq(newPath),
									goqu.I("path").Like(escapedPath+"/%"),
								),
							),
						)),
				goqu.I("terraform_providers.root_group_id").Neq(newRootGroupID),
			)))
	if err != nil {
		return nil, errors.Wrap(err, "failed to prepare SQL to update the root group of Terraform providers", errors.WithSpan(span))
	}
	if _, err = tx.Exec(ctx, sql, args...); err != nil {
		return nil, errors.Wrap(err, "failed to execute query to update the root group of Terraform providers", errors.WithSpan(span))
	}

	// For any affected Terraform modules, find all of them under the new path and update the root_group_id
	// wherever it is not equal to the new root group ID.
	sql, args, err = toSQLWithTag("group.MigrateGroup", dialect.Update("terraform_modules").
		Prepared(true).
		Set(
			goqu.Record{
				"version":       goqu.L("? + ?", goqu.C("version"), 1),
				"updated_at":    timestamp,
				"root_group_id": newRootGroupID,
			},
		).
		Where(
			goqu.And(
				goqu.I("terraform_modules.group_id").In(
					dialect.From(goqu.T("namespaces")).
						Select("group_id").
						Where(
							// Namespace is a group and is in the tree being migrated.
							goqu.And(
								goqu.I("group_id").Neq(nil),
								goqu.Or(
									goqu.I("path").Eq(newPath),
									goqu.I("path").Like(escapedPath+"/%"),
								),
							),
						)),
				goqu.I("terraform_modules.root_group_id").Neq(newRootGroupID),
			)))
	if err != nil {
		return nil, errors.Wrap(err, "failed to prepare SQL to update the root group of Terraform modules", errors.WithSpan(span))
	}
	if _, err = tx.Exec(ctx, sql, args...); err != nil {
		return nil, errors.Wrap(err, "failed to execute query to update the root group of Terraform modules", errors.WithSpan(span))
	}

	// For any affected packages, find all of them under the new path and update the root_group_id
	// wherever it is not equal to the new root group ID.
	sql, args, err = toSQLWithTag("group.MigrateGroup", dialect.Update("packages").
		Prepared(true).
		Set(
			goqu.Record{
				"version":       goqu.L("? + ?", goqu.C("version"), 1),
				"updated_at":    timestamp,
				"root_group_id": newRootGroupID,
			},
		).
		Where(
			goqu.And(
				goqu.I("packages.group_id").In(
					dialect.From(goqu.T("namespaces")).
						Select("group_id").
						Where(
							// Namespace is a group and is in the tree being migrated.
							goqu.And(
								goqu.I("group_id").Neq(nil),
								goqu.Or(
									goqu.I("path").Eq(newPath),
									goqu.I("path").Like(escapedPath+"/%"),
								),
							),
						)),
				goqu.I("packages.root_group_id").Neq(newRootGroupID),
			)))
	if err != nil {
		return nil, errors.Wrap(err, "failed to prepare SQL to update the root group of packages", errors.WithSpan(span))
	}
	if _, err = tx.Exec(ctx, sql, args...); err != nil {
		return nil, errors.Wrap(err, "failed to execute query to update the root group of packages", errors.WithSpan(span))
	}

	// For any affected Terraform provider mirrors, find all of them under the new path and update the group_id
	// wherever it is not equal to the new root group ID.
	sql, args, err = toSQLWithTag("group.MigrateGroup", dialect.Update("terraform_provider_version_mirrors").
		Prepared(true).
		Set(
			goqu.Record{
				"version":    goqu.L("? + ?", goqu.C("version"), 1),
				"updated_at": timestamp,
				"group_id":   newRootGroupID,
			},
		).
		Where(
			goqu.And(
				goqu.I("terraform_provider_version_mirrors.group_id").In(
					dialect.From(goqu.T("namespaces")).
						Select("group_id").
						Where(
							// Namespace is a group and is in the tree being migrated.
							goqu.And(
								goqu.I("group_id").Neq(nil),
								goqu.Or(
									goqu.I("path").Eq(newPath),
									goqu.I("path").Like(escapedPath+"/%"),
								),
							),
						)),
				goqu.I("terraform_provider_version_mirrors.group_id").Neq(newRootGroupID),
			)))
	if err != nil {
		return nil, errors.Wrap(err, "failed to prepare SQL to update the group of Terraform provider version mirrors", errors.WithSpan(span))
	}
	if _, err = tx.Exec(ctx, sql, args...); err != nil {
		return nil, errors.Wrap(err, "failed to execute query to update the group of Terraform provider version mirrors", errors.WithSpan(span))
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, errors.Wrap(err, "failed to commit group migration transaction", errors.WithSpan(span))
	}

	return migratedGroup, nil
}

func (g *groups) DeleteGroup(ctx context.Context, group *models.Group) error {
	ctx, span := tracer.Start(ctx, "db.DeleteGroup")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	sql, args, err := toSQLWithTag("group.DeleteGroup", dialect.From("groups").
		Prepared(true).
		With("groups",
			dialect.Delete("groups").
				Where(
					goqu.Ex{
						"id":      group.Metadata.ID,
						"version": group.Metadata.Version,
					},
				).Returning("*"),
		).Select(g.getSelectFields()...).
		InnerJoin(goqu.T("namespaces"), goqu.On(goqu.Ex{"groups.id": goqu.I("namespaces.group_id")})))
	if err != nil {
		return errors.Wrap(err, "failed to generate SQL", errors.WithSpan(span))
	}

	if _, err := scanGroup(g.dbClient.getConnection(ctx).QueryRow(ctx, sql, args...)); err != nil {
		if pgErr := asPgError(err); pgErr != nil {
			if isForeignKeyViolation(pgErr) && pgErr.ConstraintName == "fk_parent_id" {
				return errors.New("all nested groups and workspaces must be deleted before this group can be deleted", errors.WithErrorCode(errors.EConflict), errors.WithSpan(span))
			}
		}

		if err == pgx.ErrNoRows {
			return ErrOptimisticLockError
		}

		return errors.Wrap(err, "failed to execute query", errors.WithSpan(span))
	}

	return nil
}

func (g *groups) getGroup(ctx context.Context, exp goqu.Ex) (*models.Group, error) {
	ctx, span := tracer.Start(ctx, "db.getGroup")
	defer span.End()

	query := dialect.From(goqu.T("groups")).
		Prepared(true).
		Select(g.getSelectFields()...).
		InnerJoin(goqu.T("namespaces"), goqu.On(goqu.Ex{"groups.id": goqu.I("namespaces.group_id")})).
		Where(exp)

	sql, args, err := toSQLWithTag("group.getGroup", query)
	if err != nil {
		return nil, errors.Wrap(err, "failed to generate SQL", errors.WithSpan(span))
	}

	group, err := scanGroup(g.dbClient.getConnection(ctx).QueryRow(ctx, sql, args...))
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}

		if pgErr := asPgError(err); pgErr != nil {
			if isInvalidIDViolation(pgErr) {
				return nil, ErrInvalidID
			}
		}

		return nil, errors.Wrap(err, "failed to execute query", errors.WithSpan(span))
	}

	return group, nil
}

func (g *groups) GetHasChildrenByGroupIDs(ctx context.Context, idList []string) ([]GroupHasChildren, error) {
	ctx, span := tracer.Start(ctx, "db.GetHasChildrenByGroupIDs")
	defer span.End()

	if len(idList) == 0 {
		return []GroupHasChildren{}, nil
	}

	ids, err := textArrayLiteral(idList)
	if err != nil {
		return nil, errors.Wrap(err, "failed to encode group IDs", errors.WithSpan(span))
	}

	// Each EXISTS stops at the first match through the parent_id and group_id indexes. The ids go in as a single
	// array parameter so every batch size shares one prepared statement.
	sql, args, err := toSQLWithTag("group.GetHasChildrenByGroupIDs", dialect.From(goqu.T("namespaces")).
		Prepared(true).
		Select(
			goqu.I("namespaces.group_id"),
			goqu.I("namespaces.path"),
			goqu.L("EXISTS (SELECT 1 FROM groups child WHERE child.parent_id = namespaces.group_id) "+
				"OR EXISTS (SELECT 1 FROM workspaces child WHERE child.group_id = namespaces.group_id)"),
		).
		Where(goqu.L("namespaces.group_id = ANY(?::text::uuid[])", ids)))
	if err != nil {
		return nil, errors.Wrap(err, "failed to generate SQL", errors.WithSpan(span))
	}

	rows, err := g.dbClient.getConnection(ctx).Query(ctx, sql, args...)
	if err != nil {
		if pgErr := asPgError(err); pgErr != nil && isInvalidIDViolation(pgErr) {
			return nil, ErrInvalidID
		}
		return nil, errors.Wrap(err, "failed to execute query", errors.WithSpan(span))
	}
	defer rows.Close()

	results := []GroupHasChildren{}
	for rows.Next() {
		var item GroupHasChildren
		if err := rows.Scan(&item.GroupID, &item.FullPath, &item.HasChildren); err != nil {
			return nil, errors.Wrap(err, "failed to scan row", errors.WithSpan(span))
		}
		results = append(results, item)
	}

	if err := rows.Err(); err != nil {
		if pgErr := asPgError(err); pgErr != nil && isInvalidIDViolation(pgErr) {
			return nil, ErrInvalidID
		}
		return nil, errors.Wrap(err, "failed to read rows", errors.WithSpan(span))
	}

	return results, nil
}

func (g *groups) getSelectFields() []interface{} {
	return append(qualifiedFields("groups", groupFieldList), "namespaces.path")
}

// groupRow holds the groupFieldList columns. Every target accepts NULL so the same row also scans
// the groups side of a LEFT JOIN, where a non-group row has NULL in every column.
type groupRow struct {
	id                   sql.NullString
	createdAt, updatedAt *time.Time
	version              sql.NullInt64
	name                 sql.NullString
	description          sql.NullString
	parentID             sql.NullString
	createdBy            sql.NullString
	createdByActorType   sql.NullString
	createdByActorID     sql.NullString
	createdByActorTRN    sql.NullString
	runnerTags           []string
	driftDetection       *bool
	providerMirror       *bool
	outputVisibility     *models.NamespaceOutputVisibilityLevel
	lockFilePrecedence   *models.DependencyLockFilePrecedence
}

// targets returns the scan destinations in groupFieldList order.
func (r *groupRow) targets() []interface{} {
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
		&r.description,
		&r.parentID,
		&r.runnerTags,
		&r.driftDetection,
		&r.providerMirror,
		&r.outputVisibility,
		&r.lockFilePrecedence,
	}
}

// valid reports whether the row holds a group rather than the NULLs of an unmatched LEFT JOIN.
func (r *groupRow) valid() bool {
	return r.id.Valid
}

func (r *groupRow) toModel(fullPath string) *models.Group {
	createdByActor := scanActor(r.createdBy, r.createdByActorType, r.createdByActorID, r.createdByActorTRN)

	return &models.Group{
		Metadata: models.ResourceMetadata{
			ID:                   r.id.String,
			CreationTimestamp:    r.createdAt,
			LastUpdatedTimestamp: r.updatedAt,
			Version:              int(r.version.Int64),
			TRN:                  trn.TypeGroup.Build(fullPath),
		},
		Name:                         r.name.String,
		Description:                  r.description.String,
		ParentID:                     r.parentID.String,
		FullPath:                     fullPath,
		CreatedBy:                    createdByActor,
		RunnerTags:                   r.runnerTags,
		EnableDriftDetection:         r.driftDetection,
		EnableProviderMirror:         r.providerMirror,
		OutputVisibility:             r.outputVisibility,
		DependencyLockFilePrecedence: r.lockFilePrecedence,
	}
}

// scanGroup scans a row selected with getSelectFields.
func scanGroup(row scanner) (*models.Group, error) {
	r := &groupRow{}
	var fullPath string

	if err := row.Scan(append(r.targets(), &fullPath)...); err != nil {
		return nil, err
	}

	return r.toModel(fullPath), nil
}
