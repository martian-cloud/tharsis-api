// Package providerregistry package
package providerregistry

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"

	"github.com/ProtonMail/go-crypto/openpgp/packet"
	"github.com/aws/smithy-go/ptr"
	"github.com/hashicorp/go-version"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit"
	coreprovider "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/providerregistry"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/limits"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models/types"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/semver"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/units"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/pagination"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

// maxDocsUploadSize bounds the compressed docs package upload as the first defense against a
// memory-exhaustion attack, on top of the processor's own uncompressed, per-file, and entry-count caps.
const maxDocsUploadSize = 5 * units.MiB

// CreateProviderInput is the input for creating a terraform provider
type CreateProviderInput struct {
	Name          string
	GroupID       string
	RepositoryURL string
	Private       bool
}

// CreateProviderVersionInput is the input for creating a terraform provider version
type CreateProviderVersionInput struct {
	SemanticVersion string
	ProviderID      string
	Protocols       []string
}

// CreateProviderPlatformInput is the input for creating a terraform provider platform
type CreateProviderPlatformInput struct {
	ProviderVersionID string
	OperatingSystem   string
	Architecture      string
	SHASum            string
	Filename          string
}

// GetProvidersInput is the input for getting a list of terraform providers
type GetProvidersInput struct {
	// Sort specifies the field to sort on and direction
	Sort *db.TerraformProviderSortableField
	// PaginationOptions supports cursor based pagination
	PaginationOptions *pagination.Options
	// Group filters providers be the specified group
	Group *models.Group
	// Search filters provider list by providers with a name that contains the search query
	Search *string
}

// GetProviderVersionsInput is the input for getting a list of provider versions
type GetProviderVersionsInput struct {
	Sort                     *db.TerraformProviderVersionSortableField
	PaginationOptions        *pagination.Options
	SHASumsUploaded          *bool
	SHASumsSignatureUploaded *bool
	SemanticVersion          *string
	Latest                   *bool
	ProviderID               string
}

// GetProviderPlatformsInput is the input for listing provider platforms
type GetProviderPlatformsInput struct {
	Sort              *db.TerraformProviderPlatformSortableField
	PaginationOptions *pagination.Options
	ProviderID        *string
	ProviderVersionID *string
	BinaryUploaded    *bool
	OperatingSystem   *string
	Architecture      *string
}

// GetProviderVersionDocItemDataInput is the input for reading a single provider version doc item's content
type GetProviderVersionDocItemDataInput struct {
	ProviderVersion *models.TerraformProviderVersion
	Category        models.TerraformProviderDocItemCategory
	Filename        string
}

// ProviderPlatformDownloadURLs contains the signed URLs for downloading a particular provider platform
type ProviderPlatformDownloadURLs struct {
	DownloadURL         string
	SHASumsURL          string
	SHASumsSignatureURL string
}

// Service implements all provider registry functionality
type Service interface {
	GetProviderByID(ctx context.Context, id string) (*models.TerraformProvider, error)
	GetProviderByTRN(ctx context.Context, trn string) (*models.TerraformProvider, error)
	GetProviderByAddress(ctx context.Context, namespace string, name string) (*models.TerraformProvider, error)
	GetProvidersByIDs(ctx context.Context, ids []string) ([]models.TerraformProvider, error)
	GetProviders(ctx context.Context, input *GetProvidersInput) (*db.ProvidersResult, error)
	CreateProvider(ctx context.Context, input *CreateProviderInput) (*models.TerraformProvider, error)
	UpdateProvider(ctx context.Context, provider *models.TerraformProvider) (*models.TerraformProvider, error)
	DeleteProvider(ctx context.Context, provider *models.TerraformProvider) error
	GetProviderVersionByID(ctx context.Context, id string) (*models.TerraformProviderVersion, error)
	GetProviderVersionByTRN(ctx context.Context, trn string) (*models.TerraformProviderVersion, error)
	GetProviderVersions(ctx context.Context, input *GetProviderVersionsInput) (*db.ProviderVersionsResult, error)
	GetProviderVersionsByIDs(ctx context.Context, ids []string) ([]models.TerraformProviderVersion, error)
	CreateProviderVersion(ctx context.Context, input *CreateProviderVersionInput) (*models.TerraformProviderVersion, error)
	DeleteProviderVersion(ctx context.Context, providerVersion *models.TerraformProviderVersion) error
	GetProviderVersionReadme(ctx context.Context, providerVersion *models.TerraformProviderVersion) (string, error)
	GetProviderVersionDocItems(ctx context.Context, providerVersion *models.TerraformProviderVersion) ([]*models.TerraformProviderDocItem, error)
	GetProviderVersionDocItemData(ctx context.Context, input *GetProviderVersionDocItemDataInput) (string, error)
	GetProviderPlatformByID(ctx context.Context, id string) (*models.TerraformProviderPlatform, error)
	GetProviderPlatformByTRN(ctx context.Context, trn string) (*models.TerraformProviderPlatform, error)
	GetProviderPlatforms(ctx context.Context, input *GetProviderPlatformsInput) (*db.ProviderPlatformsResult, error)
	CreateProviderPlatform(ctx context.Context, input *CreateProviderPlatformInput) (*models.TerraformProviderPlatform, error)
	DeleteProviderPlatform(ctx context.Context, providerPlatform *models.TerraformProviderPlatform) error
	UploadProviderPlatformBinary(ctx context.Context, providerPlatformID string, reader io.Reader) error
	UploadProviderVersionReadme(ctx context.Context, providerVersionID string, reader io.Reader) error
	UploadProviderVersionDocs(ctx context.Context, providerVersionID string, reader io.Reader) error
	UploadProviderVersionSHA256Sums(ctx context.Context, providerVersionID string, reader io.Reader) error
	UploadProviderVersionSHA256SumsSignature(ctx context.Context, providerVersionID string, reader io.Reader) error
	GetProviderPlatformDownloadURLs(ctx context.Context, providerPlatform *models.TerraformProviderPlatform) (*ProviderPlatformDownloadURLs, error)
}

type service struct {
	logger        logger.Logger
	dbClient      *db.Client
	limitChecker  limits.LimitChecker
	registryStore coreprovider.RegistryStore
}

// NewService creates an instance of Service
func NewService(
	logger logger.Logger,
	dbClient *db.Client,
	limitChecker limits.LimitChecker,
	registryStore coreprovider.RegistryStore,
) Service {
	return &service{
		logger,
		dbClient,
		limitChecker,
		registryStore,
	}
}

func (s *service) GetProviderByID(ctx context.Context, id string) (*models.TerraformProvider, error) {
	ctx, span := tracer.Start(ctx, "svc.GetProviderByID")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	provider, err := s.getProviderByID(ctx, id)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get provider by ID", errors.WithSpan(span))
	}

	if provider.Private {
		err = caller.RequireAccessToInheritableResource(ctx, types.TerraformProviderModelType, auth.WithGroupID(provider.GroupID))
		if err != nil {
			return nil, err
		}
	}

	return provider, nil
}

func (s *service) GetProviderByTRN(ctx context.Context, trn string) (*models.TerraformProvider, error) {
	ctx, span := tracer.Start(ctx, "svc.GetProviderByTRN")
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	provider, err := s.dbClient.TerraformProviders.GetProviderByTRN(ctx, trn)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get provider by TRN", errors.WithSpan(span))
	}

	if provider == nil {
		return nil, errors.New("provider with TRN %s not found", trn, errors.WithErrorCode(errors.ENotFound))
	}

	if provider.Private {
		err = caller.RequireAccessToInheritableResource(ctx, types.TerraformProviderModelType, auth.WithGroupID(provider.GroupID))
		if err != nil {
			return nil, err
		}
	}

	return provider, nil
}

func (s *service) GetProviderByAddress(ctx context.Context, namespace string, name string) (*models.TerraformProvider, error) {
	ctx, span := tracer.Start(ctx, "svc.GetProviderByAddress")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	rootGroup, err := s.dbClient.Groups.GetGroupByTRN(ctx, trn.TypeGroup.Build(namespace))
	if err != nil {
		return nil, errors.Wrap(err, "failed to get group by TRN", errors.WithSpan(span))
	}

	if rootGroup == nil {
		return nil, errors.New("namespace %s not found", namespace, errors.WithErrorCode(errors.ENotFound))
	}

	providerResult, err := s.dbClient.TerraformProviders.GetProviders(ctx, &db.GetProvidersInput{
		PaginationOptions: &pagination.Options{First: ptr.Int32(1)},
		Filter: &db.TerraformProviderFilter{
			RootGroupID: &rootGroup.Metadata.ID,
			Name:        &name,
		},
	})
	if err != nil {
		return nil, errors.Wrap(err, "failed to get providers", errors.WithSpan(span))
	}

	if len(providerResult.Providers) == 0 {
		return nil, errors.New("provider with name %s not found in namespace %s", name, namespace, errors.WithErrorCode(errors.ENotFound))
	}

	provider := providerResult.Providers[0]

	if provider.Private {
		err = caller.RequireAccessToInheritableResource(ctx, types.TerraformProviderModelType, auth.WithGroupID(provider.GroupID))
		if err != nil {
			return nil, err
		}
	}

	return &provider, nil
}

func (s *service) GetProviders(ctx context.Context, input *GetProvidersInput) (*db.ProvidersResult, error) {
	ctx, span := tracer.Start(ctx, "svc.GetProviders")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	dbInput := db.GetProvidersInput{
		Sort:              input.Sort,
		PaginationOptions: input.PaginationOptions,
		Filter: &db.TerraformProviderFilter{
			Search: input.Search,
		},
	}

	if input.Group != nil {
		err = caller.RequirePermission(ctx, models.ViewTerraformProviderPermission, auth.WithNamespacePath(input.Group.FullPath))
		if err != nil {
			return nil, err
		}
		dbInput.Filter.GroupID = &input.Group.Metadata.ID
	} else {
		if !caller.IsAdminModeActivated(ctx) {
			rootNamespaces, rErr := caller.GetRootNamespaceMemberships(ctx)
			if rErr != nil {
				return nil, errors.Wrap(rErr, "failed to get root namespaces", errors.WithSpan(span))
			}
			dbInput.Filter.RootNamespaceMemberships = rootNamespaces
		}
	}

	return s.dbClient.TerraformProviders.GetProviders(ctx, &dbInput)
}

func (s *service) UpdateProvider(ctx context.Context, provider *models.TerraformProvider) (*models.TerraformProvider, error) {
	ctx, span := tracer.Start(ctx, "svc.UpdateProvider")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	err = caller.RequirePermission(ctx, models.UpdateTerraformProviderPermission, auth.WithGroupID(provider.GroupID))
	if err != nil {
		return nil, err
	}

	if vErr := provider.Validate(); vErr != nil {
		return nil, errors.Wrap(vErr, "failed to validate terraform provider model", errors.WithSpan(span))
	}

	txContext, err := s.dbClient.Transactions.BeginTx(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin DB transaction", errors.WithSpan(span))
	}

	defer func() {
		if txErr := s.dbClient.Transactions.RollbackTx(txContext); txErr != nil {
			s.logger.WithContextFields(ctx).Errorf("failed to rollback tx for service layer UpdateProvider: %v", txErr)
		}
	}()

	// The caller passes the modified model, so the stored one is read to find the changed fields.
	previous, err := s.getProviderByID(txContext, provider.Metadata.ID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get provider by ID", errors.WithSpan(span))
	}

	updatedProvider, err := s.dbClient.TerraformProviders.UpdateProvider(txContext, provider)
	if err != nil {
		return nil, errors.Wrap(err, "failed to update provider", errors.WithSpan(span))
	}

	if err = audit.CreateAuditEvent(txContext, s.dbClient, audit.TerraformProviderUpdate(previous, updatedProvider)); err != nil {
		return nil, errors.Wrap(err, "failed to create audit event", errors.WithSpan(span))
	}

	if err := s.dbClient.Transactions.CommitTx(txContext); err != nil {
		return nil, errors.Wrap(err, "failed to commit DB transaction", errors.WithSpan(span))
	}

	return updatedProvider, nil
}

func (s *service) CreateProvider(ctx context.Context, input *CreateProviderInput) (*models.TerraformProvider, error) {
	ctx, span := tracer.Start(ctx, "svc.CreateProvider")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	err = caller.RequirePermission(ctx, models.CreateTerraformProviderPermission, auth.WithGroupID(input.GroupID))
	if err != nil {
		return nil, err
	}

	group, err := s.dbClient.Groups.GetGroupByID(ctx, input.GroupID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get group by ID", errors.WithSpan(span))
	}

	if group == nil {
		return nil, fmt.Errorf("group with id %s not found", input.GroupID)
	}

	var rootGroupID string
	if group.ParentID == "" {
		rootGroupID = input.GroupID
	} else {
		rootGroup, gErr := s.dbClient.Groups.GetGroupByTRN(ctx, trn.TypeGroup.Build(group.GetRootGroupPath()))
		if gErr != nil {
			return nil, errors.Wrap(gErr, "failed to get group by full path", errors.WithSpan(span))
		}

		if rootGroup == nil {
			return nil, fmt.Errorf("group with path %s not found", group.GetRootGroupPath())
		}
		rootGroupID = rootGroup.Metadata.ID
	}

	providerToCreate := &models.TerraformProvider{
		Name:          input.Name,
		GroupID:       input.GroupID,
		RootGroupID:   rootGroupID,
		Private:       input.Private,
		RepositoryURL: input.RepositoryURL,
		CreatedBy:     caller.GetActor(),
	}

	if vErr := providerToCreate.Validate(); vErr != nil {
		return nil, errors.Wrap(vErr, "failed to validate terraform provider model", errors.WithSpan(span))
	}

	txContext, err := s.dbClient.Transactions.BeginTx(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin DB transaction", errors.WithSpan(span))
	}

	defer func() {
		if txErr := s.dbClient.Transactions.RollbackTx(txContext); txErr != nil {
			s.logger.WithContextFields(ctx).Errorf("failed to rollback tx for service layer CreateProvider: %v", txErr)
		}
	}()

	createdProvider, err := s.dbClient.TerraformProviders.CreateProvider(txContext, providerToCreate)
	if err != nil {
		return nil, errors.Wrap(err, "failed to create provider", errors.WithSpan(span))
	}

	// Get the number of providers in the group to check whether we just violated the limit.
	newProviders, err := s.dbClient.TerraformProviders.GetProviders(txContext, &db.GetProvidersInput{
		Filter: &db.TerraformProviderFilter{
			GroupID: &createdProvider.GroupID,
		},
		PaginationOptions: &pagination.Options{
			First: ptr.Int32(0),
		},
	})
	if err != nil {
		return nil, errors.Wrap(err, "failed to get group's Terraform providers", errors.WithSpan(span))
	}
	if err = s.limitChecker.CheckLimit(txContext,
		limits.ResourceLimitTerraformProvidersPerGroup, newProviders.PageInfo.TotalCount); err != nil {
		return nil, errors.Wrap(err, "limit check failed", errors.WithSpan(span))
	}

	if err = audit.CreateAuditEvent(txContext, s.dbClient, audit.TerraformProviderCreate(createdProvider, group.FullPath)); err != nil {
		return nil, errors.Wrap(err, "failed to create audit event", errors.WithSpan(span))
	}

	if err := s.dbClient.Transactions.CommitTx(txContext); err != nil {
		return nil, errors.Wrap(err, "failed to commit DB transaction", errors.WithSpan(span))
	}

	return createdProvider, nil
}

func (s *service) DeleteProvider(ctx context.Context, provider *models.TerraformProvider) error {
	ctx, span := tracer.Start(ctx, "svc.DeleteProvider")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return err
	}

	err = caller.RequirePermission(ctx, models.DeleteTerraformProviderPermission, auth.WithGroupID(provider.GroupID))
	if err != nil {
		return err
	}

	txContext, err := s.dbClient.Transactions.BeginTx(ctx)
	if err != nil {
		return errors.Wrap(err, "failed to begin DB transaction", errors.WithSpan(span))
	}

	defer func() {
		if txErr := s.dbClient.Transactions.RollbackTx(txContext); txErr != nil {
			s.logger.WithContextFields(ctx).Errorf("failed to rollback tx for service layer DeleteProvider: %v", txErr)
		}
	}()

	err = s.dbClient.TerraformProviders.DeleteProvider(txContext, provider)
	if err != nil {
		return errors.Wrap(err, "failed to delete provider", errors.WithSpan(span))
	}

	if err = audit.CreateAuditEvent(txContext, s.dbClient, audit.TerraformProviderDelete(provider)); err != nil {
		return errors.Wrap(err, "failed to create audit event", errors.WithSpan(span))
	}

	if err := s.dbClient.Transactions.CommitTx(txContext); err != nil {
		return errors.Wrap(err, "failed to commit DB transaction", errors.WithSpan(span))
	}

	return nil
}

func (s *service) GetProvidersByIDs(ctx context.Context, ids []string) ([]models.TerraformProvider, error) {
	ctx, span := tracer.Start(ctx, "svc.GetProvidersByIDs")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	response, err := s.dbClient.TerraformProviders.GetProviders(ctx, &db.GetProvidersInput{
		Filter: &db.TerraformProviderFilter{
			TerraformProviderIDs: ids,
		},
	})
	if err != nil {
		return nil, errors.Wrap(err, "failed to get providers", errors.WithSpan(span))
	}

	// Private providers the caller can't view are left out rather than failing the whole request, so one inaccessible
	// ID in a batch doesn't hide the rest. One check covering them all is tried first, and each private provider is
	// checked on its own only if that fails.
	namespacePaths := []string{}
	for _, provider := range response.Providers {
		if provider.Private {
			namespacePaths = append(namespacePaths, provider.GetGroupPath())
		}
	}

	if len(namespacePaths) == 0 {
		return response.Providers, nil
	}

	err = caller.RequireAccessToInheritableResource(ctx, types.TerraformProviderModelType, auth.WithNamespacePaths(namespacePaths))
	if err == nil {
		return response.Providers, nil
	}
	if code := errors.ErrorCode(err); code != errors.EForbidden && code != errors.ENotFound {
		return nil, err
	}

	var providers []models.TerraformProvider
	for _, provider := range response.Providers {
		if provider.Private {
			err = caller.RequireAccessToInheritableResource(ctx, types.TerraformProviderModelType, auth.WithNamespacePath(provider.GetGroupPath()))
			if code := errors.ErrorCode(err); err != nil && code != errors.EForbidden && code != errors.ENotFound {
				return nil, err
			}
			if err != nil {
				continue
			}
		}
		providers = append(providers, provider)
	}

	return providers, nil
}

func (s *service) GetProviderVersionReadme(ctx context.Context, providerVersion *models.TerraformProviderVersion) (string, error) {
	ctx, span := tracer.Start(ctx, "svc.GetProviderVersionReadme")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return "", err
	}

	provider, err := s.getProviderByID(ctx, providerVersion.ProviderID)
	if err != nil {
		return "", errors.Wrap(err, "failed to get provider by ID", errors.WithSpan(span))
	}

	if provider.Private {
		err = caller.RequireAccessToInheritableResource(ctx, types.TerraformProviderModelType, auth.WithGroupID(provider.GroupID))
		if err != nil {
			return "", err
		}
	}

	reader, err := s.registryStore.GetProviderVersionReadme(ctx, ptr.ToString(providerVersion.ReadmeObjectStoreKey))
	if err != nil {
		return "", errors.Wrap(err, "failed to get provider version readme", errors.WithSpan(span))
	}
	defer reader.Close()

	buffer, err := io.ReadAll(reader)
	if err != nil {
		return "", errors.Wrap(err, "failed to create reder for provider module readme", errors.WithSpan(span))
	}

	return string(buffer), nil
}

// GetProviderVersionDocItems returns all documentation files for a provider version (used for the docs sidebar).
func (s *service) GetProviderVersionDocItems(ctx context.Context, providerVersion *models.TerraformProviderVersion) ([]*models.TerraformProviderDocItem, error) {
	ctx, span := tracer.Start(ctx, "svc.GetProviderVersionDocItems")
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	provider, err := s.getProviderByID(ctx, providerVersion.ProviderID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get provider by ID", errors.WithSpan(span))
	}

	if provider.Private {
		if err = caller.RequireAccessToInheritableResource(ctx, types.TerraformProviderModelType, auth.WithGroupID(provider.GroupID)); err != nil {
			return nil, err
		}
	}

	docItems, err := s.dbClient.TerraformProviderDocItems.GetProviderDocItems(ctx, &db.GetProviderDocItemsInput{
		ProviderVersionID: providerVersion.Metadata.ID,
	})
	if err != nil {
		return nil, errors.Wrap(err, "failed to get provider version doc items", errors.WithSpan(span))
	}

	return docItems, nil
}

// GetProviderVersionDocItemData returns a single documentation file's content, or ENotFound if the file doesn't exist.
func (s *service) GetProviderVersionDocItemData(ctx context.Context, input *GetProviderVersionDocItemDataInput) (string, error) {
	ctx, span := tracer.Start(ctx, "svc.GetProviderVersionDocItemData")
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return "", err
	}

	provider, err := s.getProviderByID(ctx, input.ProviderVersion.ProviderID)
	if err != nil {
		return "", errors.Wrap(err, "failed to get provider by ID", errors.WithSpan(span))
	}

	if provider.Private {
		if err = caller.RequireAccessToInheritableResource(ctx, types.TerraformProviderModelType, auth.WithGroupID(provider.GroupID)); err != nil {
			return "", err
		}
	}

	// Look up the doc file by its stored category and filename; never trust client input for the object key, which
	// blocks arbitrary reads and path traversal.
	matched, err := s.dbClient.TerraformProviderDocItems.GetProviderDocItemByFilename(ctx, &db.GetProviderDocItemByFilenameInput{
		ProviderVersionID: input.ProviderVersion.Metadata.ID,
		Category:          input.Category,
		Filename:          input.Filename,
	})
	if err != nil {
		return "", errors.Wrap(err, "failed to get provider version doc item", errors.WithSpan(span))
	}

	if matched == nil {
		return "", errors.New("provider version doc file not found", errors.WithErrorCode(errors.ENotFound))
	}

	reader, err := s.registryStore.GetProviderVersionDocFile(ctx, input.ProviderVersion, provider, matched.Category, matched.Filename)
	if err != nil {
		return "", errors.Wrap(err, "failed to get provider version doc file", errors.WithSpan(span))
	}
	defer reader.Close()

	buffer, err := io.ReadAll(reader)
	if err != nil {
		return "", errors.Wrap(err, "failed to read provider version doc file", errors.WithSpan(span))
	}

	return string(buffer), nil
}

func (s *service) GetProviderVersionByID(ctx context.Context, id string) (*models.TerraformProviderVersion, error) {
	ctx, span := tracer.Start(ctx, "svc.GetProviderVersionByID")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	providerVersion, err := s.getProviderVersionByID(ctx, id)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get provider version by ID", errors.WithSpan(span))
	}

	provider, err := s.getProviderByID(ctx, providerVersion.ProviderID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get provider by ID", errors.WithSpan(span))
	}

	if provider.Private {
		err = caller.RequireAccessToInheritableResource(ctx, types.TerraformProviderModelType, auth.WithGroupID(provider.GroupID))
		if err != nil {
			return nil, err
		}
	}

	return providerVersion, nil
}

func (s *service) GetProviderVersionByTRN(ctx context.Context, trn string) (*models.TerraformProviderVersion, error) {
	ctx, span := tracer.Start(ctx, "svc.GetProviderVersionByTRN")
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	providerVersion, err := s.dbClient.TerraformProviderVersions.GetProviderVersionByTRN(ctx, trn)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get provider version by TRN", errors.WithSpan(span))
	}

	if providerVersion == nil {
		return nil, errors.New("provider version with TRN %s not found", trn, errors.WithErrorCode(errors.ENotFound))
	}

	provider, err := s.getProviderByID(ctx, providerVersion.ProviderID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get provider by ID", errors.WithSpan(span))
	}

	if provider.Private {
		err = caller.RequireAccessToInheritableResource(ctx, types.TerraformProviderModelType, auth.WithGroupID(provider.GroupID))
		if err != nil {
			return nil, err
		}
	}

	return providerVersion, nil
}

func (s *service) GetProviderVersions(ctx context.Context, input *GetProviderVersionsInput) (*db.ProviderVersionsResult, error) {
	ctx, span := tracer.Start(ctx, "svc.GetProviderVersions")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	provider, err := s.getProviderByID(ctx, input.ProviderID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get provider by ID", errors.WithSpan(span))
	}

	if provider.Private {
		err = caller.RequireAccessToInheritableResource(ctx, types.TerraformProviderModelType, auth.WithGroupID(provider.GroupID))
		if err != nil {
			return nil, err
		}
	}

	dbInput := db.GetProviderVersionsInput{
		Sort:              input.Sort,
		PaginationOptions: input.PaginationOptions,
		Filter: &db.TerraformProviderVersionFilter{
			ProviderID:               &input.ProviderID,
			SHASumsUploaded:          input.SHASumsUploaded,
			SHASumsSignatureUploaded: input.SHASumsSignatureUploaded,
			SemanticVersion:          input.SemanticVersion,
			Latest:                   input.Latest,
		},
	}

	return s.dbClient.TerraformProviderVersions.GetProviderVersions(ctx, &dbInput)

}

func (s *service) GetProviderVersionsByIDs(ctx context.Context, ids []string) ([]models.TerraformProviderVersion, error) {
	ctx, span := tracer.Start(ctx, "svc.GetProviderVersionsByIDs")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	if _, err := auth.AuthorizeCaller(ctx); err != nil {
		return nil, err
	}

	response, err := s.dbClient.TerraformProviderVersions.GetProviderVersions(ctx, &db.GetProviderVersionsInput{
		Filter: &db.TerraformProviderVersionFilter{
			ProviderVersionIDs: ids,
		},
	})
	if err != nil {
		return nil, errors.Wrap(err, "failed to get provider versions", errors.WithSpan(span))
	}

	providerIDList := []string{}

	for _, version := range response.ProviderVersions {
		providerIDList = append(providerIDList, version.ProviderID)
	}

	// GetProvidersByIDs returns only the providers the caller can view, so the versions of any others are left out.
	providers, err := s.GetProvidersByIDs(ctx, providerIDList)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get providers by IDs", errors.WithSpan(span))
	}
	viewable := map[string]bool{}
	for _, provider := range providers {
		viewable[provider.Metadata.ID] = true
	}

	versions := []models.TerraformProviderVersion{}
	for _, version := range response.ProviderVersions {
		if viewable[version.ProviderID] {
			versions = append(versions, version)
		}
	}

	return versions, nil
}

func (s *service) CreateProviderVersion(ctx context.Context, input *CreateProviderVersionInput) (*models.TerraformProviderVersion, error) {
	ctx, span := tracer.Start(ctx, "svc.CreateProviderVersion")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	provider, err := s.getProviderByID(ctx, input.ProviderID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get provider by ID", errors.WithSpan(span))
	}

	err = caller.RequirePermission(ctx, models.UpdateTerraformProviderPermission, auth.WithGroupID(provider.GroupID))
	if err != nil {
		return nil, err
	}

	// Verify semantic version is valid
	semVersion, err := version.NewSemver(input.SemanticVersion)
	if err != nil {
		return nil, errors.Wrap(err, "invalid semantic version", errors.WithErrorCode(errors.EInvalid), errors.WithSpan(span))
	}

	// Check if this version is greater than the previous latest
	versionsResp, err := s.dbClient.TerraformProviderVersions.GetProviderVersions(ctx, &db.GetProviderVersionsInput{
		PaginationOptions: &pagination.Options{
			First: ptr.Int32(1),
		},
		Filter: &db.TerraformProviderVersionFilter{
			ProviderID: &input.ProviderID,
			Latest:     ptr.Bool(true),
		},
	})
	if err != nil {
		return nil, errors.Wrap(err, "failed to get provider versions", errors.WithSpan(span))
	}

	txContext, err := s.dbClient.Transactions.BeginTx(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin DB transaction", errors.WithSpan(span))
	}

	defer func() {
		if txErr := s.dbClient.Transactions.RollbackTx(txContext); txErr != nil {
			s.logger.WithContextFields(ctx).Errorf("failed to rollback tx for CreateProviderVersion: %v", txErr)
		}
	}()

	isLatest := false
	if len(versionsResp.ProviderVersions) > 0 {
		prevLatest := versionsResp.ProviderVersions[0]
		prevSemVersion, sErr := version.NewSemver(prevLatest.SemanticVersion)
		if sErr != nil {
			return nil, errors.Wrap(sErr, "failed to validate semver", errors.WithSpan(span))
		}
		if semver.IsSemverGreaterThan(semVersion, prevSemVersion) {
			isLatest = true
			// Remove latest from version
			prevLatest.Latest = false
			if _, uErr := s.dbClient.TerraformProviderVersions.UpdateProviderVersion(txContext, &prevLatest); uErr != nil {
				return nil, errors.Wrap(uErr, "failed to update provider version", errors.WithSpan(span))
			}
		}
	} else {
		// New version is the latest since it is the only version
		isLatest = true
	}

	providerVersion, err := s.dbClient.TerraformProviderVersions.CreateProviderVersion(txContext, &models.TerraformProviderVersion{
		ProviderID:           input.ProviderID,
		SemanticVersion:      semVersion.String(),
		Protocols:            input.Protocols,
		Latest:               isLatest,
		CreatedBy:            caller.GetActor(),
		DocsProcessingStatus: models.TerraformProviderVersionDocsProcessingStatusNotStarted,
	})
	if err != nil {
		return nil, errors.Wrap(err, "failed to create provider version", errors.WithSpan(span))
	}

	// Get the number of versions for the provider to check whether we just violated the limit.
	newVersions, err := s.dbClient.TerraformProviderVersions.GetProviderVersions(txContext, &db.GetProviderVersionsInput{
		Filter: &db.TerraformProviderVersionFilter{
			TimeRangeStart: ptr.Time(providerVersion.Metadata.CreationTimestamp.Add(-limits.ResourceLimitTimePeriod)),
			ProviderID:     &providerVersion.ProviderID,
		},
		PaginationOptions: &pagination.Options{
			First: ptr.Int32(0),
		},
	})
	if err != nil {
		return nil, errors.Wrap(err, "failed to get provider's versions", errors.WithSpan(span))
	}
	if err = s.limitChecker.CheckLimit(txContext,
		limits.ResourceLimitVersionsPerTerraformProviderPerTimePeriod, newVersions.PageInfo.TotalCount); err != nil {
		return nil, errors.Wrap(err, "limit check failed", errors.WithSpan(span))
	}

	if err = audit.CreateAuditEvent(txContext, s.dbClient, audit.TerraformProviderVersionCreate(providerVersion, provider)); err != nil {
		return nil, errors.Wrap(err, "failed to create audit event", errors.WithSpan(span))
	}

	if err := s.dbClient.Transactions.CommitTx(txContext); err != nil {
		return nil, errors.Wrap(err, "failed to commit DB transaction", errors.WithSpan(span))
	}

	return providerVersion, nil
}

func (s *service) DeleteProviderVersion(ctx context.Context, providerVersion *models.TerraformProviderVersion) error {
	ctx, span := tracer.Start(ctx, "svc.DeleteProviderVersion")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return err
	}

	provider, err := s.getProviderByID(ctx, providerVersion.ProviderID)
	if err != nil {
		return errors.Wrap(err, "failed to get provider by ID", errors.WithSpan(span))
	}

	err = caller.RequirePermission(ctx, models.UpdateTerraformProviderPermission, auth.WithGroupID(provider.GroupID))
	if err != nil {
		return err
	}

	// Reset latest flag if we're deleting the latest version
	var newLatestVersion *models.TerraformProviderVersion
	if providerVersion.Latest {
		versionsResp, gpErr := s.dbClient.TerraformProviderVersions.GetProviderVersions(ctx, &db.GetProviderVersionsInput{
			Filter: &db.TerraformProviderVersionFilter{
				ProviderID: &provider.Metadata.ID,
			},
		})
		if gpErr != nil {
			return errors.Wrap(err, "failed to get provider versions", errors.WithSpan(span))
		}

		for _, v := range versionsResp.ProviderVersions {
			vCopy := v

			// Skip if this is the provider version we're deleting
			if v.Metadata.ID == providerVersion.Metadata.ID {
				continue
			}

			if newLatestVersion == nil {
				newLatestVersion = &vCopy
				continue
			}

			latestSemver, lsErr := version.NewSemver(newLatestVersion.SemanticVersion)
			if lsErr != nil {
				return errors.Wrap(lsErr, "failed to validate latest semver", errors.WithSpan(span))
			}

			currentSemver, csErr := version.NewSemver(vCopy.SemanticVersion)
			if csErr != nil {
				return errors.Wrap(csErr, "failed to validate current semver", errors.WithSpan(span))
			}

			if semver.IsSemverGreaterThan(currentSemver, latestSemver) {
				newLatestVersion = &vCopy
			}
		}
	}

	txContext, err := s.dbClient.Transactions.BeginTx(ctx)
	if err != nil {
		return errors.Wrap(err, "failed to begin DB transaction", errors.WithSpan(span))
	}

	defer func() {
		if txErr := s.dbClient.Transactions.RollbackTx(txContext); txErr != nil {
			s.logger.WithContextFields(ctx).Errorf("failed to rollback tx for DeleteProviderVersion: %v", txErr)
		}
	}()

	// Delete provider version from DB
	if err = s.dbClient.TerraformProviderVersions.DeleteProviderVersion(txContext, providerVersion); err != nil {
		return errors.Wrap(err, "failed to delete module version", errors.WithSpan(span))
	}

	if err = audit.CreateAuditEvent(txContext, s.dbClient, audit.TerraformProviderVersionDelete(providerVersion, provider)); err != nil {
		return errors.Wrap(err, "failed to create audit event", errors.WithSpan(span))
	}

	if newLatestVersion != nil {
		s.logger.WithContextFields(ctx).Infof(
			"Deleted latest provider version, latest flag is being set to latest version %s for provider %s",
			newLatestVersion.SemanticVersion,
			provider.GetRegistryNamespace(),
			provider.Name,
		)
		newLatestVersion.Latest = true
		if _, err = s.dbClient.TerraformProviderVersions.UpdateProviderVersion(txContext, newLatestVersion); err != nil {
			return errors.Wrap(err, "failed to update provider version", errors.WithSpan(span))
		}
	}

	if err := s.dbClient.Transactions.CommitTx(txContext); err != nil {
		return errors.Wrap(err, "failed to commit DB transaction", errors.WithSpan(span))
	}

	return nil
}

func (s *service) GetProviderPlatformByID(ctx context.Context, id string) (*models.TerraformProviderPlatform, error) {
	ctx, span := tracer.Start(ctx, "svc.GetProviderPlatformByID")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	platform, err := s.getProviderPlatformByID(ctx, id)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get provider platform by ID", errors.WithSpan(span))
	}

	providerVersion, err := s.getProviderVersionByID(ctx, platform.ProviderVersionID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get provider version by ID", errors.WithSpan(span))
	}

	provider, err := s.getProviderByID(ctx, providerVersion.ProviderID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get provider by ID", errors.WithSpan(span))
	}

	if provider.Private {
		err = caller.RequireAccessToInheritableResource(ctx, types.TerraformProviderModelType, auth.WithGroupID(provider.GroupID))
		if err != nil {
			return nil, err
		}
	}

	return platform, nil
}

func (s *service) GetProviderPlatformByTRN(ctx context.Context, trn string) (*models.TerraformProviderPlatform, error) {
	ctx, span := tracer.Start(ctx, "svc.GetProviderPlatformByTRN")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	platform, err := s.dbClient.TerraformProviderPlatforms.GetProviderPlatformByTRN(ctx, trn)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get provider platform by TRN", errors.WithSpan(span))
	}

	if platform == nil {
		return nil, errors.New("provider platform with TRN %s not found", trn, errors.WithErrorCode(errors.ENotFound))
	}

	providerVersion, err := s.getProviderVersionByID(ctx, platform.ProviderVersionID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get provider version by ID", errors.WithSpan(span))
	}

	provider, err := s.getProviderByID(ctx, providerVersion.ProviderID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get provider by ID", errors.WithSpan(span))
	}

	if provider.Private {
		err = caller.RequireAccessToInheritableResource(ctx, types.TerraformProviderModelType, auth.WithGroupID(provider.GroupID))
		if err != nil {
			return nil, err
		}
	}

	return platform, nil
}

func (s *service) GetProviderPlatforms(ctx context.Context, input *GetProviderPlatformsInput) (*db.ProviderPlatformsResult, error) {
	ctx, span := tracer.Start(ctx, "svc.GetProviderPlatforms")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	// Verify at least one filter is set
	if input.ProviderID == nil && input.ProviderVersionID == nil {
		return nil, errors.New("the provider id or provider version id filter must be set when querying for provider platforms", errors.WithErrorCode(errors.EInvalid))
	}

	var provider *models.TerraformProvider
	if input.ProviderID != nil {
		provider, err = s.getProviderByID(ctx, *input.ProviderID)
		if err != nil {
			return nil, errors.Wrap(err, "failed to get provider by ID", errors.WithSpan(span))
		}
	} else if input.ProviderVersionID != nil {
		providerVersion, pvErr := s.getProviderVersionByID(ctx, *input.ProviderVersionID)
		if pvErr != nil {
			return nil, errors.Wrap(err, "failed to get provider version by ID", errors.WithSpan(span))
		}

		provider, err = s.getProviderByID(ctx, providerVersion.ProviderID)
		if err != nil {
			return nil, errors.Wrap(err, "failed to get provider by ID", errors.WithSpan(span))
		}
	}

	if provider.Private {
		err = caller.RequireAccessToInheritableResource(ctx, types.TerraformProviderModelType, auth.WithGroupID(provider.GroupID))
		if err != nil {
			return nil, err
		}
	}

	dbInput := db.GetProviderPlatformsInput{
		Filter: &db.TerraformProviderPlatformFilter{
			ProviderID:        input.ProviderID,
			ProviderVersionID: input.ProviderVersionID,
			BinaryUploaded:    input.BinaryUploaded,
			OperatingSystem:   input.OperatingSystem,
			Architecture:      input.Architecture,
		},
	}

	response, err := s.dbClient.TerraformProviderPlatforms.GetProviderPlatforms(ctx, &dbInput)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get provider platforms", errors.WithSpan(span))
	}

	return response, nil
}

func (s *service) CreateProviderPlatform(ctx context.Context, input *CreateProviderPlatformInput) (*models.TerraformProviderPlatform, error) {
	ctx, span := tracer.Start(ctx, "svc.CreateProviderPlatform")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	providerVersion, err := s.getProviderVersionByID(ctx, input.ProviderVersionID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get provider version by ID", errors.WithSpan(span))
	}

	provider, err := s.getProviderByID(ctx, providerVersion.ProviderID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get provider by ID", errors.WithSpan(span))
	}

	err = caller.RequirePermission(ctx, models.UpdateTerraformProviderPermission, auth.WithGroupID(provider.GroupID))
	if err != nil {
		return nil, err
	}

	platformToCreate := &models.TerraformProviderPlatform{
		ProviderVersionID: input.ProviderVersionID,
		OperatingSystem:   input.OperatingSystem,
		Architecture:      input.Architecture,
		SHASum:            input.SHASum,
		Filename:          input.Filename,
		BinaryUploaded:    false,
		CreatedBy:         caller.GetActor(),
	}

	if vErr := platformToCreate.Validate(); vErr != nil {
		return nil, errors.Wrap(vErr, "failed to validate terraform provider platform model", errors.WithSpan(span))
	}

	txContext, err := s.dbClient.Transactions.BeginTx(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin DB transaction", errors.WithSpan(span))
	}

	defer func() {
		if txErr := s.dbClient.Transactions.RollbackTx(txContext); txErr != nil {
			s.logger.WithContextFields(ctx).Errorf("failed to rollback tx for CreateProviderPlatform: %v", txErr)
		}
	}()

	createdPlatform, err := s.dbClient.TerraformProviderPlatforms.CreateProviderPlatform(txContext, platformToCreate)
	if err != nil {
		return nil, errors.Wrap(err, "failed to create terraform provider platform", errors.WithSpan(span))
	}

	// Get the number of platforms for this provider version to check whether we just violated the limit.
	newPlatforms, err := s.dbClient.TerraformProviderPlatforms.GetProviderPlatforms(txContext, &db.GetProviderPlatformsInput{
		Filter: &db.TerraformProviderPlatformFilter{
			ProviderVersionID: &createdPlatform.ProviderVersionID,
		},
		PaginationOptions: &pagination.Options{
			First: ptr.Int32(0),
		},
	})
	if err != nil {
		return nil, errors.Wrap(err, "failed to get provider's platforms", errors.WithSpan(span))
	}
	if err = s.limitChecker.CheckLimit(txContext,
		limits.ResourceLimitPlatformsPerTerraformProviderVersion, newPlatforms.PageInfo.TotalCount); err != nil {
		return nil, errors.Wrap(err, "limit check failed", errors.WithSpan(span))
	}

	if err = audit.CreateAuditEvent(txContext, s.dbClient,
		audit.TerraformProviderPlatformCreate(createdPlatform, providerVersion, provider)); err != nil {
		return nil, errors.Wrap(err, "failed to create audit event", errors.WithSpan(span))
	}

	if err := s.dbClient.Transactions.CommitTx(txContext); err != nil {
		return nil, errors.Wrap(err, "failed to commit DB transaction", errors.WithSpan(span))
	}

	return createdPlatform, nil
}

func (s *service) DeleteProviderPlatform(ctx context.Context, providerPlatform *models.TerraformProviderPlatform) error {
	ctx, span := tracer.Start(ctx, "svc.DeleteProviderPlatform")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return err
	}

	providerVersion, err := s.getProviderVersionByID(ctx, providerPlatform.ProviderVersionID)
	if err != nil {
		return errors.Wrap(err, "failed to get provider version by ID", errors.WithSpan(span))
	}

	provider, err := s.getProviderByID(ctx, providerVersion.ProviderID)
	if err != nil {
		return errors.Wrap(err, "failed to get provider by ID", errors.WithSpan(span))
	}

	err = caller.RequirePermission(ctx, models.UpdateTerraformProviderPermission, auth.WithGroupID(provider.GroupID))
	if err != nil {
		return err
	}

	txContext, err := s.dbClient.Transactions.BeginTx(ctx)
	if err != nil {
		return errors.Wrap(err, "failed to begin DB transaction", errors.WithSpan(span))
	}

	defer func() {
		if txErr := s.dbClient.Transactions.RollbackTx(txContext); txErr != nil {
			s.logger.WithContextFields(ctx).Errorf("failed to rollback tx for DeleteProviderPlatform: %v", txErr)
		}
	}()

	if err = s.dbClient.TerraformProviderPlatforms.DeleteProviderPlatform(txContext, providerPlatform); err != nil {
		return errors.Wrap(err, "failed to delete provider platform", errors.WithSpan(span))
	}

	if err = audit.CreateAuditEvent(txContext, s.dbClient, audit.TerraformProviderPlatformDelete(providerPlatform, providerVersion, provider)); err != nil {
		return errors.Wrap(err, "failed to create audit event", errors.WithSpan(span))
	}

	if err = s.dbClient.Transactions.CommitTx(txContext); err != nil {
		return errors.Wrap(err, "failed to commit DB transaction", errors.WithSpan(span))
	}

	return nil
}

func (s *service) UploadProviderPlatformBinary(ctx context.Context, providerPlatformID string, reader io.Reader) error {
	ctx, span := tracer.Start(ctx, "svc.UploadProviderPlatformBinary")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return err
	}

	providerPlatform, err := s.getProviderPlatformByID(ctx, providerPlatformID)
	if err != nil {
		return errors.Wrap(err, "failed to get provider platform by ID", errors.WithSpan(span))
	}

	providerVersion, err := s.getProviderVersionByID(ctx, providerPlatform.ProviderVersionID)
	if err != nil {
		return errors.Wrap(err, "failed to get provider version by ID", errors.WithSpan(span))
	}

	provider, err := s.getProviderByID(ctx, providerVersion.ProviderID)
	if err != nil {
		return errors.Wrap(err, "failed to get provider by ID", errors.WithSpan(span))
	}

	err = caller.RequirePermission(ctx, models.UpdateTerraformProviderPermission, auth.WithGroupID(provider.GroupID))
	if err != nil {
		return err
	}

	if providerPlatform.BinaryUploaded {
		return errors.New("binary already uploaded", errors.WithErrorCode(errors.EConflict))
	}

	// The audit event records what was received, which the platform's own SHASum doesn't prove.
	checksum := sha256.New()
	counter := &byteCounter{}
	teeReader := io.TeeReader(reader, io.MultiWriter(checksum, counter))

	// Upload before, and outside, the DB update so the slow write doesn't hold a transaction open.
	binaryRetainFn, binaryKey, err := s.registryStore.UploadProviderPlatformBinary(ctx, providerPlatform, providerVersion, provider, teeReader)
	if err != nil {
		return errors.Wrap(err, "failed to upload provider platform binary", errors.WithSpan(span))
	}

	providerPlatform.BinaryUploaded = true
	providerPlatform.BinaryObjectStoreKey = &binaryKey

	txContext, err := s.dbClient.Transactions.BeginTx(ctx)
	if err != nil {
		return errors.Wrap(err, "failed to begin DB transaction", errors.WithSpan(span))
	}

	defer func() {
		if txErr := s.dbClient.Transactions.RollbackTx(txContext); txErr != nil {
			s.logger.WithContextFields(ctx).Errorf("failed to rollback tx for UploadProviderPlatformBinary: %v", txErr)
		}
	}()

	if _, err := s.dbClient.TerraformProviderPlatforms.UpdateProviderPlatform(txContext, providerPlatform); err != nil {
		return errors.Wrap(err, "failed to store provider binary key", errors.WithSpan(span))
	}

	if err := binaryRetainFn(txContext, providerPlatform.Metadata.ID); err != nil {
		return errors.Wrap(err, "failed to link provider binary object store ref", errors.WithSpan(span))
	}

	if err = audit.CreateAuditEvent(txContext, s.dbClient,
		audit.TerraformProviderPlatformUpload(providerPlatform, providerVersion, provider, checksum.Sum(nil), counter.n)); err != nil {
		return errors.Wrap(err, "failed to create audit event", errors.WithSpan(span))
	}

	if err := s.dbClient.Transactions.CommitTx(txContext); err != nil {
		return errors.Wrap(err, "failed to commit DB transaction", errors.WithSpan(span))
	}

	return nil
}

func (s *service) UploadProviderVersionReadme(ctx context.Context, providerVersionID string, reader io.Reader) error {
	ctx, span := tracer.Start(ctx, "svc.UploadProviderVersionReadme")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return err
	}

	providerVersion, err := s.getProviderVersionByID(ctx, providerVersionID)
	if err != nil {
		return errors.Wrap(err, "failed to get provider version by ID", errors.WithSpan(span))
	}

	provider, err := s.getProviderByID(ctx, providerVersion.ProviderID)
	if err != nil {
		return errors.Wrap(err, "failed to get provider by ID", errors.WithSpan(span))
	}

	err = caller.RequirePermission(ctx, models.UpdateTerraformProviderPermission, auth.WithGroupID(provider.GroupID))
	if err != nil {
		return err
	}

	if providerVersion.ReadmeUploaded {
		return errors.New("README file already uploaded", errors.WithErrorCode(errors.EConflict))
	}

	// Upload before, and outside, the DB update so the slow write doesn't hold a transaction open.
	checksum := sha256.New()
	counter := &byteCounter{}
	readmeRetainFn, readmeKey, err := s.registryStore.UploadProviderVersionReadme(ctx, providerVersion, provider,
		io.TeeReader(reader, io.MultiWriter(checksum, counter)))
	if err != nil {
		return errors.Wrap(err, "failed to upload provider version readme", errors.WithSpan(span))
	}

	providerVersion.ReadmeUploaded = true
	providerVersion.ReadmeObjectStoreKey = &readmeKey

	txContext, err := s.dbClient.Transactions.BeginTx(ctx)
	if err != nil {
		return errors.Wrap(err, "failed to begin DB transaction", errors.WithSpan(span))
	}

	defer func() {
		if txErr := s.dbClient.Transactions.RollbackTx(txContext); txErr != nil {
			s.logger.WithContextFields(ctx).Errorf("failed to rollback tx for UploadProviderVersionReadme: %v", txErr)
		}
	}()

	if _, err := s.dbClient.TerraformProviderVersions.UpdateProviderVersion(txContext, providerVersion); err != nil {
		return errors.Wrap(err, "failed to store provider readme key", errors.WithSpan(span))
	}

	if err := readmeRetainFn(txContext, providerVersion.Metadata.ID); err != nil {
		return errors.Wrap(err, "failed to link provider readme object store ref", errors.WithSpan(span))
	}

	if err := audit.CreateAuditEvent(txContext, s.dbClient, audit.TerraformProviderVersionUpload(
		providerVersion, provider, audit.UploadFileReadme, checksum.Sum(nil), counter.n, nil)); err != nil {
		return errors.Wrap(err, "failed to create audit event", errors.WithSpan(span))
	}

	if err := s.dbClient.Transactions.CommitTx(txContext); err != nil {
		return errors.Wrap(err, "failed to commit DB transaction", errors.WithSpan(span))
	}

	return nil
}

// UploadProviderVersionDocs stores the uploaded docs package and enqueues async processing for it.
func (s *service) UploadProviderVersionDocs(ctx context.Context, providerVersionID string, uploadReader io.Reader) (err error) {
	ctx, span := tracer.Start(ctx, "svc.UploadProviderVersionDocs")
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return err
	}

	providerVersion, err := s.getProviderVersionByID(ctx, providerVersionID)
	if err != nil {
		return errors.Wrap(err, "failed to get provider version by ID", errors.WithSpan(span))
	}

	provider, err := s.getProviderByID(ctx, providerVersion.ProviderID)
	if err != nil {
		return errors.Wrap(err, "failed to get provider by ID", errors.WithSpan(span))
	}

	err = caller.RequirePermission(ctx, models.UpdateTerraformProviderPermission, auth.WithGroupID(provider.GroupID))
	if err != nil {
		return err
	}

	// Docs upload is one-shot per version; reject anything already uploaded, queued, processing, or finished.
	// Re-upload isn't supported: delete the version or create a new one instead.
	if providerVersion.DocsProcessingStatus != models.TerraformProviderVersionDocsProcessingStatusNotStarted {
		return errors.New("provider version docs have already been uploaded; delete the version or create a new one to upload again", errors.WithErrorCode(errors.EConflict))
	}

	// Bound the uploaded package in the service so the limit applies to every caller, not just the HTTP controller.
	// Reading one byte past the limit tells an oversized package apart from one exactly at the limit.
	docsPackage, err := io.ReadAll(io.LimitReader(uploadReader, maxDocsUploadSize+1))
	if err != nil {
		return errors.Wrap(err, "failed to read provider version docs package", errors.WithSpan(span))
	}

	if int64(len(docsPackage)) > maxDocsUploadSize {
		return errors.New("docs package exceeds the maximum size of %d bytes", maxDocsUploadSize, errors.WithErrorCode(errors.ETooLarge))
	}

	// Flip the status to pending under an optimistic lock so concurrent uploads can't both proceed.
	providerVersion.DocsProcessingStatus = models.TerraformProviderVersionDocsProcessingStatusPending
	providerVersion, err = s.dbClient.TerraformProviderVersions.UpdateProviderVersion(ctx, providerVersion)
	if err != nil {
		if errors.ErrorCode(err) == errors.EOptimisticLock {
			return errors.New("provider version docs have already been uploaded; delete the version or create a new one to upload again", errors.WithErrorCode(errors.EConflict))
		}
		return errors.Wrap(err, "failed to mark provider version docs pending", errors.WithSpan(span))
	}

	// Upload outside a transaction so the slow write doesn't hold one open.
	docsRetainFn, _, err := s.registryStore.UploadProviderVersionDocsPackage(ctx, providerVersion, provider, bytes.NewReader(docsPackage))
	if err != nil {
		// Reset the pending status to not_started so a failed upload (no package stored, no work item queued) frees the version to retry.
		providerVersion.DocsProcessingStatus = models.TerraformProviderVersionDocsProcessingStatusNotStarted
		if _, resetErr := s.dbClient.TerraformProviderVersions.UpdateProviderVersion(ctx, providerVersion); resetErr != nil {
			s.logger.WithContextFields(ctx).Errorf("failed to reset provider version docs status to not_started after a failed upload: %v", resetErr)
		}
		return errors.Wrap(err, "failed to upload provider version docs package", errors.WithSpan(span))
	}

	// Link the uploaded object and enqueue processing in one transaction so a visible pending status always
	// has a matching queued work item.
	txContext, err := s.dbClient.Transactions.BeginTx(ctx)
	if err != nil {
		return errors.Wrap(err, "failed to begin DB transaction", errors.WithSpan(span))
	}

	defer func() {
		if txErr := s.dbClient.Transactions.RollbackTx(txContext); txErr != nil {
			s.logger.WithContextFields(ctx).Errorf("failed to rollback tx for UploadProviderVersionDocs: %v", txErr)
		}
	}()

	if err = docsRetainFn(txContext, providerVersion.Metadata.ID); err != nil {
		return errors.Wrap(err, "failed to link provider docs package object store ref", errors.WithSpan(span))
	}

	if _, err = s.dbClient.WorkItemsQueue.AddWorkItemToQueue(txContext, &db.AddWorkItemToQueueInput{
		Type:    db.ProcessTFProviderDocsType,
		Payload: &db.ProcessTFProviderDocsPayload{ProviderVersionID: providerVersion.Metadata.ID},
	}); err != nil {
		return errors.Wrap(err, "failed to enqueue provider docs processing work item", errors.WithSpan(span))
	}

	docsSHA256 := sha256.Sum256(docsPackage)
	if err = audit.CreateAuditEvent(txContext, s.dbClient, audit.TerraformProviderVersionUpload(
		providerVersion, provider, audit.UploadFileDocs, docsSHA256[:], int64(len(docsPackage)), nil)); err != nil {
		return errors.Wrap(err, "failed to create audit event", errors.WithSpan(span))
	}

	if err = s.dbClient.Transactions.CommitTx(txContext); err != nil {
		return errors.Wrap(err, "failed to commit DB transaction", errors.WithSpan(span))
	}

	return nil
}

func (s *service) UploadProviderVersionSHA256Sums(ctx context.Context, providerVersionID string, reader io.Reader) error {
	ctx, span := tracer.Start(ctx, "svc.UploadProviderVersionSHA256Sums")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return err
	}

	providerVersion, err := s.getProviderVersionByID(ctx, providerVersionID)
	if err != nil {
		return errors.Wrap(err, "failed to get provider version by ID", errors.WithSpan(span))
	}

	provider, err := s.getProviderByID(ctx, providerVersion.ProviderID)
	if err != nil {
		return errors.Wrap(err, "failed to get provider by ID", errors.WithSpan(span))
	}

	err = caller.RequirePermission(ctx, models.UpdateTerraformProviderPermission, auth.WithGroupID(provider.GroupID))
	if err != nil {
		return err
	}

	if providerVersion.SHASumsUploaded {
		return errors.New("shasums file already uploaded", errors.WithErrorCode(errors.EConflict))
	}

	// Upload before, and outside, the DB update so the slow write doesn't hold a transaction open.
	checksum := sha256.New()
	counter := &byteCounter{}
	sumsRetainFn, sumsKey, err := s.registryStore.UploadProviderVersionSHASums(ctx, providerVersion, provider,
		io.TeeReader(reader, io.MultiWriter(checksum, counter)))
	if err != nil {
		return errors.Wrap(err, "failed to upload provider version SHA sums", errors.WithSpan(span))
	}

	providerVersion.SHASumsUploaded = true
	providerVersion.SHASumsObjectStoreKey = &sumsKey

	txContext, err := s.dbClient.Transactions.BeginTx(ctx)
	if err != nil {
		return errors.Wrap(err, "failed to begin DB transaction", errors.WithSpan(span))
	}

	defer func() {
		if txErr := s.dbClient.Transactions.RollbackTx(txContext); txErr != nil {
			s.logger.WithContextFields(ctx).Errorf("failed to rollback tx for UploadProviderVersionSHA256Sums: %v", txErr)
		}
	}()

	if _, err := s.dbClient.TerraformProviderVersions.UpdateProviderVersion(txContext, providerVersion); err != nil {
		return errors.Wrap(err, "failed to store provider SHA sums key", errors.WithSpan(span))
	}

	if err := sumsRetainFn(txContext, providerVersion.Metadata.ID); err != nil {
		return errors.Wrap(err, "failed to link provider SHA sums object store ref", errors.WithSpan(span))
	}

	if err := audit.CreateAuditEvent(txContext, s.dbClient, audit.TerraformProviderVersionUpload(
		providerVersion, provider, audit.UploadFileSHASums, checksum.Sum(nil), counter.n, nil)); err != nil {
		return errors.Wrap(err, "failed to create audit event", errors.WithSpan(span))
	}

	if err := s.dbClient.Transactions.CommitTx(txContext); err != nil {
		return errors.Wrap(err, "failed to commit DB transaction", errors.WithSpan(span))
	}

	return nil
}

func (s *service) UploadProviderVersionSHA256SumsSignature(ctx context.Context, providerVersionID string, reader io.Reader) error {
	ctx, span := tracer.Start(ctx, "svc.UploadProviderVersionSHA256SumsSignature")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return err
	}

	providerVersion, err := s.getProviderVersionByID(ctx, providerVersionID)
	if err != nil {
		return errors.Wrap(err, "failed to get provider version by ID", errors.WithSpan(span))
	}

	provider, err := s.getProviderByID(ctx, providerVersion.ProviderID)
	if err != nil {
		return errors.Wrap(err, "failed to get provider by ID", errors.WithSpan(span))
	}

	err = caller.RequirePermission(ctx, models.UpdateTerraformProviderPermission, auth.WithGroupID(provider.GroupID))
	if err != nil {
		return err
	}

	if providerVersion.SHASumsSignatureUploaded {
		return errors.New("shasums signature file already uploaded", errors.WithErrorCode(errors.EConflict))
	}

	var sigBuffer bytes.Buffer

	// Use Tee reader to read signature to get GPG key id
	packetReader := packet.NewReader(io.TeeReader(reader, &sigBuffer))

	pkt, err := packetReader.Next()
	if err != nil {
		return errors.Wrap(err, "failed to read gpg signature", errors.WithErrorCode(errors.EInvalid), errors.WithSpan(span))
	}

	key, ok := pkt.(*packet.Signature)
	if !ok {
		return errors.Wrap(err, "gpg signature is not in valid format", errors.WithErrorCode(errors.EInvalid))
	}

	// GPG key id is used to lookup the trusted GPG public key
	gpgKeyID := key.IssuerKeyId

	// Get the group that this provider is in
	group, err := s.dbClient.Groups.GetGroupByID(ctx, provider.GroupID)
	if err != nil {
		return errors.Wrap(err, "failed to get group by ID", errors.WithSpan(span))
	}

	if group == nil {
		return fmt.Errorf("group with id %s not found", provider.GroupID)
	}

	// Find key by GPG key id
	searchKeyResult, err := s.dbClient.GPGKeys.GetGPGKeys(ctx, &db.GetGPGKeysInput{
		PaginationOptions: &pagination.Options{
			First: ptr.Int32(1), // Only return first key that matches
		},
		Filter: &db.GPGKeyFilter{
			GPGKeyID:       gpgKeyID,
			NamespacePaths: group.ExpandPath(),
		}})
	if err != nil {
		return errors.Wrap(err, "failed to get gpg keys", errors.WithSpan(span))
	}

	if len(searchKeyResult.GPGKeys) == 0 {
		return errors.New("a trusted gpg key for key id %d does not exist", gpgKeyID, errors.WithErrorCode(errors.EInvalid))
	}

	gpgKey := searchKeyResult.GPGKeys[0]

	// Hashed before the upload drains the buffer.
	sigSHA256 := sha256.Sum256(sigBuffer.Bytes())
	sigSize := int64(sigBuffer.Len())

	// Upload before, and outside, the DB update so the slow write doesn't hold a transaction open.
	sigRetainFn, sigKey, err := s.registryStore.UploadProviderVersionSHASumsSignature(ctx, providerVersion, provider, &sigBuffer)
	if err != nil {
		return errors.Wrap(err, "failed to upload provider version SHA sums signature", errors.WithSpan(span))
	}

	providerVersion.GPGKeyID = &gpgKey.GPGKeyID
	providerVersion.GPGASCIIArmor = &gpgKey.ASCIIArmor
	providerVersion.SHASumsSignatureUploaded = true
	providerVersion.SHASumsSignatureObjectStoreKey = &sigKey

	txContext, err := s.dbClient.Transactions.BeginTx(ctx)
	if err != nil {
		return errors.Wrap(err, "failed to begin DB transaction", errors.WithSpan(span))
	}

	defer func() {
		if txErr := s.dbClient.Transactions.RollbackTx(txContext); txErr != nil {
			s.logger.WithContextFields(ctx).Errorf("failed to rollback tx for UploadProviderVersionSHA256SumsSignature: %v", txErr)
		}
	}()

	if _, err := s.dbClient.TerraformProviderVersions.UpdateProviderVersion(txContext, providerVersion); err != nil {
		return errors.Wrap(err, "failed to store provider SHA sums signature key", errors.WithSpan(span))
	}

	if err := sigRetainFn(txContext, providerVersion.Metadata.ID); err != nil {
		return errors.Wrap(err, "failed to link provider SHA sums signature object store ref", errors.WithSpan(span))
	}

	if err := audit.CreateAuditEvent(txContext, s.dbClient, audit.TerraformProviderVersionUpload(
		providerVersion, provider, audit.UploadFileSHASumsSignature, sigSHA256[:], sigSize, &gpgKey)); err != nil {
		return errors.Wrap(err, "failed to create audit event", errors.WithSpan(span))
	}

	if err := s.dbClient.Transactions.CommitTx(txContext); err != nil {
		return errors.Wrap(err, "failed to commit DB transaction", errors.WithSpan(span))
	}

	return nil
}

func (s *service) GetProviderPlatformDownloadURLs(ctx context.Context, providerPlatform *models.TerraformProviderPlatform) (*ProviderPlatformDownloadURLs, error) {
	ctx, span := tracer.Start(ctx, "svc.GetProviderPlatformDownloadURLs")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	providerVersion, err := s.getProviderVersionByID(ctx, providerPlatform.ProviderVersionID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get provider version by ID", errors.WithSpan(span))
	}

	provider, err := s.getProviderByID(ctx, providerVersion.ProviderID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get provider by ID", errors.WithSpan(span))
	}

	if provider.Private {
		err = caller.RequireAccessToInheritableResource(ctx, types.TerraformProviderModelType, auth.WithGroupID(provider.GroupID))
		if err != nil {
			return nil, err
		}
	}

	downloadURL, err := s.registryStore.GetProviderPlatformBinaryPresignedURL(ctx, ptr.ToString(providerPlatform.BinaryObjectStoreKey))
	if err != nil {
		return nil, errors.Wrap(err, "failed to get provider platform binary presigned URL", errors.WithSpan(span))
	}

	shaSumsURL, err := s.registryStore.GetProviderVersionSHASumsPresignedURL(ctx, ptr.ToString(providerVersion.SHASumsObjectStoreKey))
	if err != nil {
		return nil, errors.Wrap(err, "failed to get provider version SHA sums presigned URL", errors.WithSpan(span))
	}

	shaSumsSignatureURL, err := s.registryStore.GetProviderVersionSHASumsSignaturePresignedURL(ctx, ptr.ToString(providerVersion.SHASumsSignatureObjectStoreKey))
	if err != nil {
		return nil, errors.Wrap(err, "failed to get provider version SHA sums signature presigned URL", errors.WithSpan(span))
	}

	return &ProviderPlatformDownloadURLs{
		DownloadURL:         downloadURL,
		SHASumsURL:          shaSumsURL,
		SHASumsSignatureURL: shaSumsSignatureURL,
	}, nil
}

// byteCounter counts the bytes written through it, to measure an upload as it streams.
type byteCounter struct {
	n int64
}

func (c *byteCounter) Write(p []byte) (int, error) {
	c.n += int64(len(p))
	return len(p), nil
}

func (s *service) getProviderPlatformByID(ctx context.Context, id string) (*models.TerraformProviderPlatform, error) {
	platform, err := s.dbClient.TerraformProviderPlatforms.GetProviderPlatformByID(ctx, id)
	if err != nil {
		return nil, err
	}

	if platform == nil {
		return nil, errors.New("provider platform with id %s not found", id, errors.WithErrorCode(errors.ENotFound))
	}

	return platform, nil
}

func (s *service) getProviderByID(ctx context.Context, id string) (*models.TerraformProvider, error) {
	provider, err := s.dbClient.TerraformProviders.GetProviderByID(ctx, id)
	if err != nil {
		return nil, err
	}

	if provider == nil {
		return nil, errors.New("provider with id %s not found", id, errors.WithErrorCode(errors.ENotFound))
	}

	return provider, nil
}

func (s *service) getProviderVersionByID(ctx context.Context, id string) (*models.TerraformProviderVersion, error) {
	version, err := s.dbClient.TerraformProviderVersions.GetProviderVersionByID(ctx, id)
	if err != nil {
		return nil, err
	}

	if version == nil {
		return nil, errors.New("provider version with id %s not found", id, errors.WithErrorCode(errors.ENotFound))
	}

	return version, nil
}
