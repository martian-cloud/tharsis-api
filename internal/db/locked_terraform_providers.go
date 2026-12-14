package db

//go:generate go tool mockery --name LockedTerraformProviders --inpackage --case underscore

import (
	"context"
	"fmt"
	"strings"

	"github.com/doug-martin/goqu/v9"
	"github.com/doug-martin/goqu/v9/exp"
	"github.com/jackc/pgx/v5"
	"go.opentelemetry.io/otel/attribute"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/pagination"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

// LockedTerraformProviders encapsulates the logic to access the Terraform providers locked by workspace lock files
type LockedTerraformProviders interface {
	GetLockedTerraformProviderByID(ctx context.Context, id string) (*models.LockedTerraformProvider, error)
	GetLockedTerraformProviderByTRN(ctx context.Context, trnValue string) (*models.LockedTerraformProvider, error)
	GetLockedTerraformProviders(ctx context.Context, input *GetLockedTerraformProvidersInput) (*LockedTerraformProvidersResult, error)
	CreateLockedTerraformProviders(ctx context.Context, workspaceID string, providers []*models.LockedTerraformProvider) error
	DeleteLockedTerraformProviders(ctx context.Context, workspaceID string) error
}

// LockedTerraformProviderSortableField represents the fields that locked Terraform providers can be sorted by
type LockedTerraformProviderSortableField string

// LockedTerraformProviderSortableField constants
const (
	LockedTerraformProviderSortableFieldWorkspacePathAsc  LockedTerraformProviderSortableField = "WORKSPACE_PATH_ASC"
	LockedTerraformProviderSortableFieldWorkspacePathDesc LockedTerraformProviderSortableField = "WORKSPACE_PATH_DESC"
	LockedTerraformProviderSortableFieldProviderTypeAsc   LockedTerraformProviderSortableField = "PROVIDER_TYPE_ASC"
	LockedTerraformProviderSortableFieldProviderTypeDesc  LockedTerraformProviderSortableField = "PROVIDER_TYPE_DESC"
	LockedTerraformProviderSortableFieldCreatedAtAsc      LockedTerraformProviderSortableField = "CREATED_AT_ASC"
	LockedTerraformProviderSortableFieldCreatedAtDesc     LockedTerraformProviderSortableField = "CREATED_AT_DESC"
)

func (s LockedTerraformProviderSortableField) getFieldDescriptor() *pagination.FieldDescriptor {
	switch s {
	case LockedTerraformProviderSortableFieldWorkspacePathAsc, LockedTerraformProviderSortableFieldWorkspacePathDesc:
		return &pagination.FieldDescriptor{Key: "workspace_path", Table: "namespaces", Col: "path"}
	case LockedTerraformProviderSortableFieldProviderTypeAsc, LockedTerraformProviderSortableFieldProviderTypeDesc:
		return &pagination.FieldDescriptor{Key: "provider_type", Table: "locked_terraform_providers", Col: "provider_type"}
	case LockedTerraformProviderSortableFieldCreatedAtAsc, LockedTerraformProviderSortableFieldCreatedAtDesc:
		return &pagination.FieldDescriptor{Key: "created_at", Table: "locked_terraform_providers", Col: "created_at"}
	default:
		return nil
	}
}

func (s LockedTerraformProviderSortableField) getSortDirection() pagination.SortDirection {
	if strings.HasSuffix(string(s), "_DESC") {
		return pagination.DescSort
	}
	return pagination.AscSort
}

// ProviderVersionBound is a release version (no prerelease) used as a range bound.
type ProviderVersionBound struct {
	Major int
	Minor int
	Patch int
}

// ProviderVersionOperator is how a provider version is compared with a filter's version.
type ProviderVersionOperator string

// ProviderVersionOperator constants
const (
	ProviderVersionEqual              ProviderVersionOperator = "EQUAL"
	ProviderVersionLessThan           ProviderVersionOperator = "LESS_THAN"
	ProviderVersionLessThanOrEqual    ProviderVersionOperator = "LESS_THAN_OR_EQUAL"
	ProviderVersionGreaterThan        ProviderVersionOperator = "GREATER_THAN"
	ProviderVersionGreaterThanOrEqual ProviderVersionOperator = "GREATER_THAN_OR_EQUAL"
)

// ProviderVersionComparison matches versions that compare with the bound as the operator says. A bound's
// prereleases sort below it, so "less than 5.0.0" includes 5.0.0-beta1 and "greater than 5.0.0" doesn't.
type ProviderVersionComparison struct {
	Operator ProviderVersionOperator
	Bound    ProviderVersionBound
}

// LockedTerraformProviderFilter contains the supported fields for filtering locked Terraform providers
type LockedTerraformProviderFilter struct {
	WorkspaceID *string
	// NamespacePathPrefix limits results to workspaces at or under this group path.
	NamespacePathPrefix *string
	ProviderHostname    *string
	ProviderNamespace   *string
	ProviderType        *string
	// Version matches one exact version, which may be a prerelease.
	Version *string
	// VersionComparison matches a range of versions; its operator is never ProviderVersionEqual.
	VersionComparison *ProviderVersionComparison
}

// GetLockedTerraformProvidersInput is the input for listing locked Terraform providers
type GetLockedTerraformProvidersInput struct {
	Sort              *LockedTerraformProviderSortableField
	PaginationOptions *pagination.Options
	Filter            *LockedTerraformProviderFilter
}

// LockedTerraformProvidersResult contains the response data and page information
type LockedTerraformProvidersResult struct {
	PageInfo                 *pagination.PageInfo
	LockedTerraformProviders []models.LockedTerraformProvider
}

type lockedTerraformProviders struct {
	dbClient *Client
}

var lockedTerraformProviderFieldList = append(metadataFieldList,
	"workspace_id",
	"provider_hostname",
	"provider_namespace",
	"provider_type",
	"version_string",
	"version_major",
	"version_minor",
	"version_patch",
	"version_prerelease",
	"constraints",
)

// NewLockedTerraformProviders returns an instance of the LockedTerraformProviders interface
func NewLockedTerraformProviders(dbClient *Client) LockedTerraformProviders {
	return &lockedTerraformProviders{dbClient: dbClient}
}

func (w *lockedTerraformProviders) GetLockedTerraformProviderByID(ctx context.Context, id string) (*models.LockedTerraformProvider, error) {
	ctx, span := tracer.Start(ctx, "db.GetLockedTerraformProviderByID")
	span.SetAttributes(attribute.String("id", id))
	defer span.End()

	return w.getLockedTerraformProvider(ctx, goqu.Ex{"locked_terraform_providers.id": id})
}

func (w *lockedTerraformProviders) GetLockedTerraformProviderByTRN(ctx context.Context, trnValue string) (*models.LockedTerraformProvider, error) {
	ctx, span := tracer.Start(ctx, "db.GetLockedTerraformProviderByTRN")
	span.SetAttributes(attribute.String("trn", trnValue))
	defer span.End()

	parsed, err := trn.TypeLockedTerraformProvider.Parse(trnValue)
	if err != nil {
		return nil, errors.Wrap(err, "failed to parse TRN", errors.WithErrorCode(errors.EInvalid), errors.WithSpan(span))
	}

	// The last three parts are the provider address; the rest is the workspace path.
	parts := parsed.PathParts()
	if len(parts) < 5 {
		return nil, errors.New("a locked Terraform provider TRN must have the workspace path followed by the provider's hostname, namespace and type",
			errors.WithErrorCode(errors.EInvalid), errors.WithSpan(span))
	}

	n := len(parts)
	return w.getLockedTerraformProvider(ctx, goqu.Ex{
		"namespaces.path": strings.Join(parts[:n-3], "/"),
		"locked_terraform_providers.provider_hostname":  parts[n-3],
		"locked_terraform_providers.provider_namespace": parts[n-2],
		"locked_terraform_providers.provider_type":      parts[n-1],
	})
}

func (w *lockedTerraformProviders) getLockedTerraformProvider(ctx context.Context, ex goqu.Ex) (*models.LockedTerraformProvider, error) {
	ctx, span := tracer.Start(ctx, "db.getLockedTerraformProvider")
	defer span.End()

	sql, args, err := toSQLWithTag("locked_terraform_providers.getLockedTerraformProvider", dialect.From(goqu.T("locked_terraform_providers")).
		Prepared(true).
		Select(w.getSelectFields()...).
		InnerJoin(goqu.T("namespaces"), goqu.On(goqu.Ex{"locked_terraform_providers.workspace_id": goqu.I("namespaces.workspace_id")})).
		Where(ex))
	if err != nil {
		return nil, errors.Wrap(err, "failed to generate SQL", errors.WithSpan(span))
	}

	provider, err := scanLockedTerraformProvider(w.dbClient.getConnection(ctx).QueryRow(ctx, sql, args...))
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}

		if pgErr := asPgError(err); pgErr != nil && isInvalidIDViolation(pgErr) {
			return nil, ErrInvalidID
		}

		return nil, errors.Wrap(err, "failed to execute query", errors.WithSpan(span))
	}

	return provider, nil
}

func (w *lockedTerraformProviders) GetLockedTerraformProviders(ctx context.Context, input *GetLockedTerraformProvidersInput) (*LockedTerraformProvidersResult, error) {
	ctx, span := tracer.Start(ctx, "db.GetLockedTerraformProviders")
	defer span.End()

	ex := goqu.And()

	if f := input.Filter; f != nil {
		if f.WorkspaceID != nil {
			ex = ex.Append(goqu.I("locked_terraform_providers.workspace_id").Eq(*f.WorkspaceID))
		}
		if f.NamespacePathPrefix != nil {
			ex = ex.Append(goqu.Or(
				goqu.I("namespaces.path").Eq(*f.NamespacePathPrefix),
				goqu.I("namespaces.path").Like(escapeLikePattern(*f.NamespacePathPrefix)+"/%"),
			))
		}
		if f.ProviderHostname != nil {
			ex = ex.Append(goqu.I("locked_terraform_providers.provider_hostname").Eq(*f.ProviderHostname))
		}
		if f.ProviderNamespace != nil {
			ex = ex.Append(goqu.I("locked_terraform_providers.provider_namespace").Eq(*f.ProviderNamespace))
		}
		if f.ProviderType != nil {
			ex = ex.Append(goqu.I("locked_terraform_providers.provider_type").Eq(*f.ProviderType))
		}
		if f.Version != nil {
			ex = ex.Append(goqu.I("locked_terraform_providers.version_string").Eq(*f.Version))
		}
		if f.VersionComparison != nil {
			comparison, err := versionComparisonExpression(f.VersionComparison)
			if err != nil {
				return nil, errors.Wrap(err, "invalid filter", errors.WithSpan(span))
			}
			ex = ex.Append(comparison)
		}
	}

	query := dialect.From(goqu.T("locked_terraform_providers")).
		Select(w.getSelectFields()...).
		InnerJoin(goqu.T("namespaces"), goqu.On(goqu.Ex{"locked_terraform_providers.workspace_id": goqu.I("namespaces.workspace_id")})).
		Where(ex)

	sortDirection := pagination.AscSort
	var sortBy *pagination.FieldDescriptor
	if input.Sort != nil {
		sortDirection = input.Sort.getSortDirection()
		sortBy = input.Sort.getFieldDescriptor()
	}

	qBuilder, err := pagination.NewPaginatedQueryBuilder(
		input.PaginationOptions,
		&pagination.FieldDescriptor{Key: "id", Table: "locked_terraform_providers", Col: "id"},
		pagination.WithSortByField(sortBy, sortDirection),
		pagination.WithQueryTag("locked_terraform_providers.GetLockedTerraformProviders"),
	)
	if err != nil {
		return nil, errors.Wrap(err, "failed to build query", errors.WithSpan(span))
	}

	rows, err := qBuilder.Execute(ctx, w.dbClient.getConnection(ctx), query)
	if err != nil {
		return nil, errors.Wrap(err, "failed to execute query", errors.WithSpan(span))
	}
	defer rows.Close()

	results := []models.LockedTerraformProvider{}
	for rows.Next() {
		item, err := scanLockedTerraformProvider(rows)
		if err != nil {
			return nil, errors.Wrap(err, "failed to scan row", errors.WithSpan(span))
		}
		results = append(results, *item)
	}

	if err := rows.Finalize(&results); err != nil {
		return nil, errors.Wrap(err, "failed to finalize rows", errors.WithSpan(span))
	}

	return &LockedTerraformProvidersResult{
		PageInfo:                 rows.GetPageInfo(),
		LockedTerraformProviders: results,
	}, nil
}

// CreateLockedTerraformProviders inserts the workspace's providers in one statement.
func (w *lockedTerraformProviders) CreateLockedTerraformProviders(ctx context.Context, workspaceID string, providers []*models.LockedTerraformProvider) error {
	ctx, span := tracer.Start(ctx, "db.CreateLockedTerraformProviders")
	defer span.End()

	if len(providers) == 0 {
		return nil
	}

	timestamp := currentTime()
	records := make([]any, 0, len(providers))
	for _, provider := range providers {
		records = append(records, goqu.Record{
			"id":                 newResourceID(),
			"version":            initialResourceVersion,
			"created_at":         timestamp,
			"updated_at":         timestamp,
			"workspace_id":       workspaceID,
			"provider_hostname":  provider.ProviderHostname,
			"provider_namespace": provider.ProviderNamespace,
			"provider_type":      provider.ProviderType,
			"version_string":     provider.Version,
			"version_major":      provider.VersionMajor,
			"version_minor":      provider.VersionMinor,
			"version_patch":      provider.VersionPatch,
			"version_prerelease": provider.VersionPrerelease,
			"constraints":        provider.Constraints,
		})
	}

	sql, args, err := toSQLWithTag("locked_terraform_providers.CreateLockedTerraformProviders", dialect.Insert("locked_terraform_providers").
		Prepared(true).
		Rows(records...))
	if err != nil {
		return errors.Wrap(err, "failed to generate SQL", errors.WithSpan(span))
	}

	if _, err = w.dbClient.getConnection(ctx).Exec(ctx, sql, args...); err != nil {
		return errors.Wrap(err, "failed to execute query", errors.WithSpan(span))
	}

	return nil
}

func (w *lockedTerraformProviders) DeleteLockedTerraformProviders(ctx context.Context, workspaceID string) error {
	ctx, span := tracer.Start(ctx, "db.DeleteLockedTerraformProviders")
	defer span.End()

	sql, args, err := toSQLWithTag("locked_terraform_providers.DeleteLockedTerraformProviders", dialect.Delete("locked_terraform_providers").
		Prepared(true).
		Where(goqu.Ex{"workspace_id": workspaceID}))
	if err != nil {
		return errors.Wrap(err, "failed to generate SQL", errors.WithSpan(span))
	}

	if _, err = w.dbClient.getConnection(ctx).Exec(ctx, sql, args...); err != nil {
		return errors.Wrap(err, "failed to execute query", errors.WithSpan(span))
	}

	return nil
}

func versionComparisonExpression(c *ProviderVersionComparison) (exp.Expression, error) {
	b := &c.Bound
	switch c.Operator {
	case ProviderVersionLessThan:
		return goqu.Or(
			versionTupleCompare("<", b),
			goqu.And(versionTupleCompare("=", b), goqu.I("locked_terraform_providers.version_prerelease").Neq("")),
		), nil
	case ProviderVersionLessThanOrEqual:
		return versionTupleCompare("<=", b), nil
	case ProviderVersionGreaterThan:
		return versionTupleCompare(">", b), nil
	case ProviderVersionGreaterThanOrEqual:
		return goqu.Or(
			versionTupleCompare(">", b),
			goqu.And(versionTupleCompare("=", b), goqu.I("locked_terraform_providers.version_prerelease").Eq("")),
		), nil
	default:
		return nil, fmt.Errorf("unsupported provider version operator %q", c.Operator)
	}
}

func versionTupleCompare(op string, v *ProviderVersionBound) exp.Expression {
	return goqu.L(
		fmt.Sprintf("(locked_terraform_providers.version_major, locked_terraform_providers.version_minor, locked_terraform_providers.version_patch) %s (?, ?, ?)", op),
		v.Major, v.Minor, v.Patch,
	)
}

func (w *lockedTerraformProviders) getSelectFields() []any {
	selectFields := []any{}
	for _, field := range lockedTerraformProviderFieldList {
		selectFields = append(selectFields, fmt.Sprintf("locked_terraform_providers.%s", field))
	}

	return append(selectFields, "namespaces.path")
}

func scanLockedTerraformProvider(row scanner) (*models.LockedTerraformProvider, error) {
	p := &models.LockedTerraformProvider{}

	if err := row.Scan(
		&p.Metadata.ID,
		&p.Metadata.CreationTimestamp,
		&p.Metadata.LastUpdatedTimestamp,
		&p.Metadata.Version,
		&p.WorkspaceID,
		&p.ProviderHostname,
		&p.ProviderNamespace,
		&p.ProviderType,
		&p.Version,
		&p.VersionMajor,
		&p.VersionMinor,
		&p.VersionPatch,
		&p.VersionPrerelease,
		&p.Constraints,
		&p.WorkspacePath,
	); err != nil {
		return nil, err
	}

	p.Metadata.TRN = trn.TypeLockedTerraformProvider.Build(p.WorkspacePath, p.ProviderHostname, p.ProviderNamespace, p.ProviderType)

	return p, nil
}
