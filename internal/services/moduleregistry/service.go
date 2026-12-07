package moduleregistry

//go:generate go tool mockery --name Service --inpackage --case underscore

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/aws/smithy-go/ptr"
	"github.com/hashicorp/go-slug"
	"github.com/hashicorp/go-version"
	"github.com/in-toto/in-toto-golang/in_toto"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/asynctask"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/registry"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/limits"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models/types"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/semver"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/pagination"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

// CreateModuleInput is the input for creating a terraform module
type CreateModuleInput struct {
	Name          string
	System        string
	GroupID       string
	RepositoryURL string
	Labels        map[string]string
	Private       bool
}

// CreateModuleVersionInput is the input for creating a terraform module version
type CreateModuleVersionInput struct {
	SemanticVersion string
	ModuleID        string
	SHASum          []byte
}

// CreateModuleAttestationInput is the input for creating a terraform module attestation
type CreateModuleAttestationInput struct {
	ModuleID        string
	Description     string
	AttestationData string
}

// GetModulesInput is the input for getting a list of terraform modules
type GetModulesInput struct {
	// Sort specifies the field to sort on and direction
	Sort *db.TerraformModuleSortableField
	// PaginationOptions supports cursor based pagination
	PaginationOptions *pagination.Options
	// Group filters modules be the specified group
	Group *models.Group
	// Search filters module list by modules with a name that contains the search query
	Search *string
	// LabelFilters filters modules by label key/value pairs (AND logic)
	LabelFilters []db.TerraformModuleLabelFilter
	// IncludeInherited will include inherited modules in the results when true
	IncludeInherited bool
}

// GetModuleVersionsInput is the input for getting a list of module versions
type GetModuleVersionsInput struct {
	Sort              *db.TerraformModuleVersionSortableField
	PaginationOptions *pagination.Options
	Status            *models.TerraformModuleVersionStatus
	SemanticVersion   *string
	Latest            *bool
	ModuleID          string
	Search            *string
}

// GetModuleAttestationsInput is the input for getting a list of module attestations
type GetModuleAttestationsInput struct {
	Sort              *db.TerraformModuleAttestationSortableField
	PaginationOptions *pagination.Options
	Digest            *string
	ModuleID          string
}

const (
	// IntotoPayloadType is the type identifier for the in-toto format
	IntotoPayloadType = "application/vnd.in-toto+json"
	// MaxModuleAttestationSize is the max size in bytes for a module attestation
	MaxModuleAttestationSize = 1024 * 10
	// moduleExpansionRatio caps the total size of the files in an unpacked module package at this
	// multiple of the upload size limit (the compressed package cap). Incompressible content such as
	// vendored binaries unpacks to about its compressed size, and no real module has enough text to
	// expand much further, so this covers any legitimate package up to the upload limit while stopping
	// one built to expand (256 MiB at the default 128 MiB upload limit).
	moduleExpansionRatio = 2
	// maxModuleFiles caps the number of entries in a module package.
	maxModuleFiles = 50000
)

var (
	// SupportedIntotoStatementTypes contains a list of in-toto statement types that are
	// supported for module attestations
	SupportedIntotoStatementTypes = []string{"https://in-toto.io/Statement/v0.1"}
)

// Service implements all module registry functionality
type Service interface {
	GetModuleByID(ctx context.Context, id string) (*models.TerraformModule, error)
	GetModuleByTRN(ctx context.Context, trn string) (*models.TerraformModule, error)
	GetModuleByAddress(ctx context.Context, namespace string, name string, system string) (*models.TerraformModule, error)
	GetModulesByIDs(ctx context.Context, ids []string) ([]models.TerraformModule, error)
	GetModules(ctx context.Context, input *GetModulesInput) (*db.ModulesResult, error)
	CreateModule(ctx context.Context, input *CreateModuleInput) (*models.TerraformModule, error)
	UpdateModule(ctx context.Context, module *models.TerraformModule) (*models.TerraformModule, error)
	DeleteModule(ctx context.Context, module *models.TerraformModule) error
	GetModuleAttestationByID(ctx context.Context, id string) (*models.TerraformModuleAttestation, error)
	GetModuleAttestationByTRN(ctx context.Context, trn string) (*models.TerraformModuleAttestation, error)
	GetModuleAttestations(ctx context.Context, input *GetModuleAttestationsInput) (*db.ModuleAttestationsResult, error)
	CreateModuleAttestation(ctx context.Context, input *CreateModuleAttestationInput) (*models.TerraformModuleAttestation, error)
	UpdateModuleAttestation(ctx context.Context, attestation *models.TerraformModuleAttestation) (*models.TerraformModuleAttestation, error)
	DeleteModuleAttestation(ctx context.Context, attestation *models.TerraformModuleAttestation) error
	GetModuleVersionByID(ctx context.Context, id string) (*models.TerraformModuleVersion, error)
	GetModuleVersionByTRN(ctx context.Context, trn string) (*models.TerraformModuleVersion, error)
	GetModuleVersions(ctx context.Context, input *GetModuleVersionsInput) (*db.ModuleVersionsResult, error)
	GetModuleVersionsByIDs(ctx context.Context, ids []string) ([]models.TerraformModuleVersion, error)
	CreateModuleVersion(ctx context.Context, input *CreateModuleVersionInput) (*models.TerraformModuleVersion, error)
	DeleteModuleVersion(ctx context.Context, moduleVersion *models.TerraformModuleVersion) error
	GetModuleConfigurationDetails(ctx context.Context, moduleVersion *models.TerraformModuleVersion, path string) (*ModuleConfigurationDetails, error)
	UploadModuleVersionPackage(ctx context.Context, moduleVersion *models.TerraformModuleVersion, reader io.Reader) error
	GetModuleVersionPackageDownloadURL(ctx context.Context, moduleVersion *models.TerraformModuleVersion) (string, error)
}

type handleCallerFunc func(
	ctx context.Context,
	userHandler func(ctx context.Context, caller *auth.UserCaller) error,
	serviceAccountHandler func(ctx context.Context, caller *auth.ServiceAccountCaller) error,
) error

// dsseEnvelope captures for signing format described in the following specification:
// https://github.com/secure-systems-lab/signing-spec/blob/master/envelope.md
type dsseEnvelope struct {
	PayloadType string          `json:"payloadType"`
	Payload     string          `json:"payload"`
	Signatures  []dsseSignature `json:"signatures"`
}

// dssSignature represents an in-toto signature from the DSSE specification
type dsseSignature struct {
	KeyID string `json:"keyid"`
	Sig   string `json:"sig"`
}

type service struct {
	logger        logger.Logger
	dbClient      *db.Client
	limitChecker  limits.LimitChecker
	registryStore RegistryStore
	taskManager   asynctask.Manager
	handleCaller  handleCallerFunc
	// maxExtractedSize caps the total size of the files in an unpacked module package.
	maxExtractedSize int64
}

// NewService creates an instance of Service
func NewService(
	logger logger.Logger,
	dbClient *db.Client,
	limitChecker limits.LimitChecker,
	registryStore RegistryStore,
	taskManager asynctask.Manager,
	maxUploadSize int,
) Service {
	return newService(
		logger,
		dbClient,
		limitChecker,
		registryStore,
		taskManager,
		auth.HandleCaller,
		maxUploadSize,
	)
}

func newService(
	logger logger.Logger,
	dbClient *db.Client,
	limitChecker limits.LimitChecker,
	registryStore RegistryStore,
	taskManager asynctask.Manager,
	handleCaller handleCallerFunc,
	maxUploadSize int,
) Service {
	return &service{
		logger:        logger,
		dbClient:      dbClient,
		limitChecker:  limitChecker,
		registryStore: registryStore,
		taskManager:   taskManager,
		handleCaller:  handleCaller,
		// Never zero: the cap must stay in place even if the upload size limit is misconfigured.
		maxExtractedSize: max(int64(maxUploadSize), 1) * moduleExpansionRatio,
	}
}

func (s *service) GetModuleByID(ctx context.Context, id string) (*models.TerraformModule, error) {
	ctx, span := tracer.Start(ctx, "svc.GetModuleByID")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	module, err := s.getModuleByID(ctx, id)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get module by ID", errors.WithSpan(span))
	}

	if module.Private {
		err = caller.RequireAccessToInheritableResource(ctx, types.TerraformModuleModelType, auth.WithGroupID(module.GroupID))
		if err != nil {
			return nil, err
		}
	}

	return module, nil
}

func (s *service) GetModuleByTRN(ctx context.Context, trn string) (*models.TerraformModule, error) {
	ctx, span := tracer.Start(ctx, "svc.GetModuleByTRN")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	module, err := s.dbClient.TerraformModules.GetModuleByTRN(ctx, trn)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get module by TRN", errors.WithSpan(span))
	}

	if module == nil {
		return nil, errors.New("module with trn %s not found", trn, errors.WithErrorCode(errors.ENotFound))
	}

	if module.Private {
		err = caller.RequireAccessToInheritableResource(ctx, types.TerraformModuleModelType, auth.WithGroupID(module.GroupID))
		if err != nil {
			return nil, err
		}
	}

	return module, nil
}

func (s *service) GetModuleByAddress(ctx context.Context, namespace string, name string, system string) (*models.TerraformModule, error) {
	ctx, span := tracer.Start(ctx, "svc.GetModuleByAddress")
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	module, err := registry.GetModuleByAddress(ctx, s.dbClient, namespace, name, system)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get module %s/%s/%s", namespace, name, system, errors.WithSpan(span))
	}

	if module.Private {
		err = caller.RequireAccessToInheritableResource(ctx, types.TerraformModuleModelType, auth.WithGroupID(module.GroupID))
		if err != nil {
			return nil, err
		}
	}

	return module, nil
}

func (s *service) GetModules(ctx context.Context, input *GetModulesInput) (*db.ModulesResult, error) {
	ctx, span := tracer.Start(ctx, "svc.GetModules")
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	dbInput := db.GetModulesInput{
		Sort:              input.Sort,
		PaginationOptions: input.PaginationOptions,
		Filter: &db.TerraformModuleFilter{
			Search:       input.Search,
			LabelFilters: input.LabelFilters,
		},
	}

	if input.Group != nil {
		err = caller.RequirePermission(ctx, models.ViewTerraformModulePermission, auth.WithNamespacePath(input.Group.FullPath))
		if err != nil {
			return nil, err
		}

		if input.IncludeInherited {
			dbInput.Filter.NamespacePaths = input.Group.ExpandPath()
		} else {
			dbInput.Filter.GroupID = &input.Group.Metadata.ID
		}
	} else {
		if !caller.IsAdminModeActivated(ctx) {
			rootNamespaces, rErr := caller.GetRootNamespaceMemberships(ctx)
			if rErr != nil {
				return nil, errors.Wrap(rErr, "failed to get root namespaces", errors.WithSpan(span))
			}
			dbInput.Filter.RootNamespaceMemberships = rootNamespaces
		}
	}

	return s.dbClient.TerraformModules.GetModules(ctx, &dbInput)
}

func (s *service) UpdateModule(ctx context.Context, module *models.TerraformModule) (*models.TerraformModule, error) {
	ctx, span := tracer.Start(ctx, "svc.UpdateModule")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	err = caller.RequirePermission(ctx, models.UpdateTerraformModulePermission, auth.WithGroupID(module.GroupID))
	if err != nil {
		return nil, err
	}

	if vErr := module.Validate(); vErr != nil {
		return nil, errors.Wrap(vErr, "failed to validate terraform module model", errors.WithSpan(span))
	}

	// Fetch current module to detect label changes.
	currentModule, err := s.dbClient.TerraformModules.GetModuleByID(ctx, module.Metadata.ID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get current module", errors.WithSpan(span))
	}
	if currentModule == nil {
		return nil, errors.New("module with ID %s not found", module.Metadata.ID, errors.WithErrorCode(errors.ENotFound), errors.WithSpan(span))
	}

	labelChanges := detectModuleLabelChanges(currentModule.Labels, module.Labels)

	txContext, err := s.dbClient.Transactions.BeginTx(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin DB transaction", errors.WithSpan(span))
	}

	defer func() {
		if txErr := s.dbClient.Transactions.RollbackTx(txContext); txErr != nil {
			s.logger.WithContextFields(ctx).Errorf("failed to rollback tx for service layer UpdateModule: %v", txErr)
		}
	}()

	updatedModule, err := s.dbClient.TerraformModules.UpdateModule(txContext, module)
	if err != nil {
		return nil, errors.Wrap(err, "failed to update module", errors.WithSpan(span))
	}

	if err = audit.CreateAuditEvent(txContext, s.dbClient,
		audit.TerraformModuleUpdate(currentModule, updatedModule, labelChanges)); err != nil {
		return nil, errors.Wrap(err, "failed to create audit event", errors.WithSpan(span))
	}

	if err := s.dbClient.Transactions.CommitTx(txContext); err != nil {
		return nil, errors.Wrap(err, "failed to commit DB transaction", errors.WithSpan(span))
	}

	return updatedModule, nil
}

// detectModuleLabelChanges compares old and new labels and returns the changes.
func detectModuleLabelChanges(oldLabels, newLabels map[string]string) *models.LabelChangePayload {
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

	for key, newValue := range newLabels {
		if oldValue, exists := oldLabels[key]; exists {
			if oldValue != newValue {
				changes.Updated[key] = newValue
			}
		} else {
			changes.Added[key] = newValue
		}
	}

	for key := range oldLabels {
		if _, exists := newLabels[key]; !exists {
			changes.Removed = append(changes.Removed, key)
		}
	}

	if len(changes.Added) == 0 && len(changes.Updated) == 0 && len(changes.Removed) == 0 {
		return nil
	}

	return changes
}

func (s *service) CreateModuleAttestation(ctx context.Context, input *CreateModuleAttestationInput) (*models.TerraformModuleAttestation, error) {
	ctx, span := tracer.Start(ctx, "svc.CreateModuleAttestation")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	module, err := s.getModuleByID(ctx, input.ModuleID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get module by ID", errors.WithSpan(span))
	}

	err = caller.RequirePermission(ctx, models.UpdateTerraformModulePermission, auth.WithGroupID(module.GroupID))
	if err != nil {
		return nil, err
	}

	hash := sha256.New()

	// Compute the checksum.
	size, err := io.Copy(hash, strings.NewReader(input.AttestationData))
	if err != nil {
		return nil, errors.Wrap(err, "failed to get reader to compute checksum", errors.WithSpan(span))
	}

	// Verify the module attestation data is below the size limit
	if size > MaxModuleAttestationSize {
		return nil, errors.New("module attestation of size %d exceeds max size limit of %d bytes", size, MaxModuleAttestationSize, errors.WithErrorCode(errors.EInvalid))
	}

	decodedSig, err := base64.StdEncoding.DecodeString(input.AttestationData)
	if err != nil {
		return nil, errors.Wrap(err, "failed to decode attestation data", errors.WithErrorCode(errors.EInvalid), errors.WithSpan(span))
	}

	// Decode DSSE Envelope
	env := dsseEnvelope{}
	if err = json.Unmarshal(decodedSig, &env); err != nil {
		return nil, errors.Wrap(err, "attestation data is not in dsse format", errors.WithErrorCode(errors.EInvalid), errors.WithSpan(span))
	}

	if env.PayloadType != IntotoPayloadType {
		return nil, errors.New("invalid payloadType %s on envelope; expected %s", env.PayloadType, IntotoPayloadType, errors.WithErrorCode(errors.EInvalid))
	}

	// Get the expected digest from the attestation
	decodedPredicate, err := base64.StdEncoding.DecodeString(env.Payload)
	if err != nil {
		return nil, errors.Wrap(err, "decoding dsse envelope payload", errors.WithErrorCode(errors.EInvalid), errors.WithSpan(span))
	}
	var statement in_toto.Statement
	if err = json.Unmarshal(decodedPredicate, &statement); err != nil {
		return nil, errors.Wrap(err, "decoding predicate", errors.WithErrorCode(errors.EInvalid), errors.WithSpan(span))
	}

	foundSupportedType := false
	for _, statementType := range SupportedIntotoStatementTypes {
		if statementType == statement.Type {
			foundSupportedType = true
			break
		}
	}

	if !foundSupportedType {
		return nil, errors.New(
			"in-toto statement type %s not supported; expected one of %s",
			statement.Type,
			strings.Join(SupportedIntotoStatementTypes, ", "),
			errors.WithErrorCode(errors.EInvalid),
		)
	}

	// Compare the actual and expected
	if statement.Subject == nil || len(statement.Subject) == 0 {
		return nil, errors.New("in-toto statement is missing subject", errors.WithErrorCode(errors.EInvalid))
	}

	digests := []string{}
	for _, subject := range statement.Subject {
		digest, ok := subject.Digest["sha256"]
		if !ok {
			return nil, errors.New("subject %s is missing sha256 digest", subject.Name, errors.WithErrorCode(errors.EInvalid))
		}
		digests = append(digests, digest)
	}

	attestationToCreate := models.TerraformModuleAttestation{
		ModuleID:      input.ModuleID,
		Description:   input.Description,
		Data:          input.AttestationData,
		DataSHASum:    hash.Sum(nil),
		SchemaType:    statement.Type,
		PredicateType: statement.PredicateType,
		Digests:       digests,
		CreatedBy:     caller.GetActor(),
	}

	if err = attestationToCreate.Validate(); err != nil {
		return nil, errors.Wrap(err, "failed to validate terraform module model", errors.WithSpan(span))
	}

	// Need to use a transaction so we can roll it back if resource limits are violated.
	txContext, err := s.dbClient.Transactions.BeginTx(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin DB transaction", errors.WithSpan(span))
	}

	defer func() {
		if txErr := s.dbClient.Transactions.RollbackTx(txContext); txErr != nil {
			s.logger.WithContextFields(ctx).Errorf("failed to rollback tx for service layer CreateModuleAttestation: %v", txErr)
		}
	}()

	createdAttestation, err := s.dbClient.TerraformModuleAttestations.CreateModuleAttestation(txContext, &attestationToCreate)
	if err != nil {
		return nil, errors.Wrap(err, "failed to create module attestation", errors.WithSpan(span))
	}

	// Get the number of attestations on this module to check whether we just violated the limit.
	newAttestations, err := s.dbClient.TerraformModuleAttestations.GetModuleAttestations(txContext, &db.GetModuleAttestationsInput{
		Filter: &db.TerraformModuleAttestationFilter{
			TimeRangeStart: ptr.Time(createdAttestation.Metadata.CreationTimestamp.Add(-limits.ResourceLimitTimePeriod)),
			ModuleID:       &createdAttestation.ModuleID,
		},
		PaginationOptions: &pagination.Options{
			First: ptr.Int32(0),
		},
	})
	if err != nil {
		return nil, errors.Wrap(err, "failed to get module's attestations", errors.WithSpan(span))
	}
	if err = s.limitChecker.CheckLimit(txContext,
		limits.ResourceLimitAttestationsPerTerraformModulePerTimePeriod, newAttestations.PageInfo.TotalCount); err != nil {
		return nil, errors.Wrap(err, "limit check failed", errors.WithSpan(span))
	}

	if err = audit.CreateAuditEvent(txContext, s.dbClient,
		audit.TerraformModuleAttestationCreate(createdAttestation, module)); err != nil {
		return nil, errors.Wrap(err, "failed to create audit event", errors.WithSpan(span))
	}

	if err = s.dbClient.Transactions.CommitTx(txContext); err != nil {
		return nil, errors.Wrap(err, "failed to commit DB transaction", errors.WithSpan(span))
	}

	return createdAttestation, nil
}

func (s *service) UpdateModuleAttestation(ctx context.Context, attestation *models.TerraformModuleAttestation) (*models.TerraformModuleAttestation, error) {
	ctx, span := tracer.Start(ctx, "svc.UpdateModuleAttestation")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	module, err := s.getModuleByID(ctx, attestation.ModuleID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get module by ID", errors.WithSpan(span))
	}

	err = caller.RequirePermission(ctx, models.UpdateTerraformModulePermission, auth.WithGroupID(module.GroupID))
	if err != nil {
		return nil, err
	}

	txContext, err := s.dbClient.Transactions.BeginTx(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin DB transaction", errors.WithSpan(span))
	}

	defer func() {
		if txErr := s.dbClient.Transactions.RollbackTx(txContext); txErr != nil {
			s.logger.WithContextFields(ctx).Errorf("failed to rollback tx for service layer UpdateModuleAttestation: %v", txErr)
		}
	}()

	// The caller passes the modified model, so the stored one is read to find the changed fields.
	previous, err := s.dbClient.TerraformModuleAttestations.GetModuleAttestationByID(txContext, attestation.Metadata.ID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get module attestation by ID", errors.WithSpan(span))
	}
	if previous == nil {
		return nil, errors.New("module attestation with id %s not found", attestation.Metadata.ID,
			errors.WithErrorCode(errors.ENotFound), errors.WithSpan(span))
	}

	updatedAttestation, err := s.dbClient.TerraformModuleAttestations.UpdateModuleAttestation(txContext, attestation)
	if err != nil {
		return nil, errors.Wrap(err, "failed to update module attestation", errors.WithSpan(span))
	}

	if err = audit.CreateAuditEvent(txContext, s.dbClient,
		audit.TerraformModuleAttestationUpdate(previous, updatedAttestation, module)); err != nil {
		return nil, errors.Wrap(err, "failed to create audit event", errors.WithSpan(span))
	}

	if err = s.dbClient.Transactions.CommitTx(txContext); err != nil {
		return nil, errors.Wrap(err, "failed to commit DB transaction", errors.WithSpan(span))
	}

	return updatedAttestation, nil
}

func (s *service) GetModuleAttestationByID(ctx context.Context, id string) (*models.TerraformModuleAttestation, error) {
	ctx, span := tracer.Start(ctx, "svc.GetModuleAttestationByID")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	moduleAttestation, err := s.dbClient.TerraformModuleAttestations.GetModuleAttestationByID(ctx, id)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get module attestation by ID", errors.WithSpan(span))
	}

	if moduleAttestation == nil {
		return nil, errors.New("module with id %s not found", id, errors.WithErrorCode(errors.ENotFound))
	}

	module, err := s.getModuleByID(ctx, moduleAttestation.ModuleID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get module by ID", errors.WithSpan(span))
	}

	if module.Private {
		err = caller.RequireAccessToInheritableResource(ctx, types.TerraformModuleModelType, auth.WithGroupID(module.GroupID))
		if err != nil {
			return nil, err
		}
	}

	return moduleAttestation, nil
}

func (s *service) GetModuleAttestationByTRN(ctx context.Context, trn string) (*models.TerraformModuleAttestation, error) {
	ctx, span := tracer.Start(ctx, "svc.GetModuleAttestationByTRN")
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	moduleAttestation, err := s.dbClient.TerraformModuleAttestations.GetModuleAttestationByTRN(ctx, trn)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get module attestation by TRN", errors.WithSpan(span))
	}

	if moduleAttestation == nil {
		return nil, errors.New("module attestation with trn %s not found", trn, errors.WithErrorCode(errors.ENotFound))
	}

	module, err := s.getModuleByID(ctx, moduleAttestation.ModuleID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get module by ID", errors.WithSpan(span))
	}

	if module.Private {
		err = caller.RequireAccessToInheritableResource(ctx, types.TerraformModuleModelType, auth.WithGroupID(module.GroupID))
		if err != nil {
			return nil, err
		}
	}

	return moduleAttestation, nil
}

func (s *service) GetModuleAttestations(ctx context.Context, input *GetModuleAttestationsInput) (*db.ModuleAttestationsResult, error) {
	ctx, span := tracer.Start(ctx, "svc.GetModuleAttestations")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	module, err := s.getModuleByID(ctx, input.ModuleID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get module by ID", errors.WithSpan(span))
	}

	if module.Private {
		err = caller.RequireAccessToInheritableResource(ctx, types.TerraformModuleModelType, auth.WithGroupID(module.GroupID))
		if err != nil {
			return nil, err
		}
	}

	dbInput := db.GetModuleAttestationsInput{
		Sort:              input.Sort,
		PaginationOptions: input.PaginationOptions,
		Filter: &db.TerraformModuleAttestationFilter{
			ModuleID: &input.ModuleID,
			Digest:   input.Digest,
		},
	}

	return s.dbClient.TerraformModuleAttestations.GetModuleAttestations(ctx, &dbInput)
}

func (s *service) DeleteModuleAttestation(ctx context.Context, attestation *models.TerraformModuleAttestation) error {
	ctx, span := tracer.Start(ctx, "svc.DeleteModuleAttestation")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return err
	}

	module, err := s.getModuleByID(ctx, attestation.ModuleID)
	if err != nil {
		return errors.Wrap(err, "failed to get module by ID", errors.WithSpan(span))
	}

	err = caller.RequirePermission(ctx, models.UpdateTerraformModulePermission, auth.WithGroupID(module.GroupID))
	if err != nil {
		return err
	}

	txContext, err := s.dbClient.Transactions.BeginTx(ctx)
	if err != nil {
		return errors.Wrap(err, "failed to begin DB transaction", errors.WithSpan(span))
	}

	defer func() {
		if txErr := s.dbClient.Transactions.RollbackTx(txContext); txErr != nil {
			s.logger.WithContextFields(ctx).Errorf("failed to rollback tx for service layer DeleteModuleAttestation: %v", txErr)
		}
	}()

	if err = s.dbClient.TerraformModuleAttestations.DeleteModuleAttestation(txContext, attestation); err != nil {
		return errors.Wrap(err, "failed to delete module attestation", errors.WithSpan(span))
	}

	if err = audit.CreateAuditEvent(txContext, s.dbClient, audit.TerraformModuleAttestationDelete(attestation, module)); err != nil {
		return errors.Wrap(err, "failed to create audit event", errors.WithSpan(span))
	}

	if err = s.dbClient.Transactions.CommitTx(txContext); err != nil {
		return errors.Wrap(err, "failed to commit DB transaction", errors.WithSpan(span))
	}

	return nil
}

func (s *service) CreateModule(ctx context.Context, input *CreateModuleInput) (*models.TerraformModule, error) {
	ctx, span := tracer.Start(ctx, "svc.CreateModule")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	err = caller.RequirePermission(ctx, models.CreateTerraformModulePermission, auth.WithGroupID(input.GroupID))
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

	moduleToCreate := &models.TerraformModule{
		Name:          input.Name,
		System:        input.System,
		GroupID:       input.GroupID,
		RootGroupID:   rootGroupID,
		Private:       input.Private,
		RepositoryURL: input.RepositoryURL,
		Labels:        input.Labels,
		CreatedBy:     caller.GetActor(),
	}

	if vErr := moduleToCreate.Validate(); vErr != nil {
		return nil, errors.Wrap(vErr, "failed to validate terraform module model", errors.WithSpan(span))
	}

	txContext, err := s.dbClient.Transactions.BeginTx(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin DB transaction", errors.WithSpan(span))
	}

	defer func() {
		if txErr := s.dbClient.Transactions.RollbackTx(txContext); txErr != nil {
			s.logger.WithContextFields(ctx).Errorf("failed to rollback tx for service layer CreateModule: %v", txErr)
		}
	}()

	createdModule, err := s.dbClient.TerraformModules.CreateModule(txContext, moduleToCreate)
	if err != nil {
		return nil, errors.Wrap(err, "failed to create module", errors.WithSpan(span))
	}

	// Get the number of modules in this group to check whether we just violated the limit.
	newModules, err := s.dbClient.TerraformModules.GetModules(txContext, &db.GetModulesInput{
		Filter: &db.TerraformModuleFilter{
			GroupID: &createdModule.GroupID,
		},
		PaginationOptions: &pagination.Options{
			First: ptr.Int32(0),
		},
	})
	if err != nil {
		return nil, errors.Wrap(err, "failed to get group's modules", errors.WithSpan(span))
	}

	if err = s.limitChecker.CheckLimit(txContext,
		limits.ResourceLimitTerraformModulesPerGroup, newModules.PageInfo.TotalCount); err != nil {
		return nil, errors.Wrap(err, "limit check failed", errors.WithSpan(span))
	}

	if err = audit.CreateAuditEvent(txContext, s.dbClient, audit.TerraformModuleCreate(createdModule, group.FullPath)); err != nil {
		return nil, errors.Wrap(err, "failed to create audit event", errors.WithSpan(span))
	}

	if err := s.dbClient.Transactions.CommitTx(txContext); err != nil {
		return nil, errors.Wrap(err, "failed to commit DB transaction", errors.WithSpan(span))
	}

	return createdModule, nil
}

func (s *service) DeleteModule(ctx context.Context, module *models.TerraformModule) error {
	ctx, span := tracer.Start(ctx, "svc.DeleteModule")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return err
	}

	err = caller.RequirePermission(ctx, models.DeleteTerraformModulePermission, auth.WithGroupID(module.GroupID))
	if err != nil {
		return err
	}

	txContext, err := s.dbClient.Transactions.BeginTx(ctx)
	if err != nil {
		return errors.Wrap(err, "failed to begin DB transaction", errors.WithSpan(span))
	}

	defer func() {
		if txErr := s.dbClient.Transactions.RollbackTx(txContext); txErr != nil {
			s.logger.WithContextFields(ctx).Errorf("failed to rollback tx for service layer DeleteModule: %v", txErr)
		}
	}()

	err = s.dbClient.TerraformModules.DeleteModule(txContext, module)
	if err != nil {
		return errors.Wrap(err, "failed to delete module", errors.WithSpan(span))
	}

	if err = audit.CreateAuditEvent(txContext, s.dbClient, audit.TerraformModuleDelete(module)); err != nil {
		return errors.Wrap(err, "failed to create audit event", errors.WithSpan(span))
	}

	if err := s.dbClient.Transactions.CommitTx(txContext); err != nil {
		return errors.Wrap(err, "failed to commit DB transaction", errors.WithSpan(span))
	}

	return nil
}

func (s *service) GetModulesByIDs(ctx context.Context, ids []string) ([]models.TerraformModule, error) {
	ctx, span := tracer.Start(ctx, "svc.GetModulesByIDs")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	response, err := s.dbClient.TerraformModules.GetModules(ctx, &db.GetModulesInput{
		Filter: &db.TerraformModuleFilter{
			TerraformModuleIDs: ids,
		},
	})
	if err != nil {
		return nil, errors.Wrap(err, "failed to get modules", errors.WithSpan(span))
	}

	// Private modules the caller can't view are left out rather than failing the whole request, so one inaccessible
	// ID in a batch doesn't hide the rest. One check covering them all is tried first, and each private module is
	// checked on its own only if that fails.
	namespacePaths := []string{}
	for _, module := range response.Modules {
		if module.Private {
			namespacePaths = append(namespacePaths, module.GetGroupPath())
		}
	}

	if len(namespacePaths) == 0 {
		return response.Modules, nil
	}

	err = caller.RequireAccessToInheritableResource(ctx, types.TerraformModuleModelType, auth.WithNamespacePaths(namespacePaths))
	if err == nil {
		return response.Modules, nil
	}
	if code := errors.ErrorCode(err); code != errors.EForbidden && code != errors.ENotFound {
		return nil, err
	}

	var modules []models.TerraformModule
	for _, module := range response.Modules {
		if module.Private {
			err = caller.RequireAccessToInheritableResource(ctx, types.TerraformModuleModelType, auth.WithNamespacePath(module.GetGroupPath()))
			if code := errors.ErrorCode(err); err != nil && code != errors.EForbidden && code != errors.ENotFound {
				return nil, err
			}
			if err != nil {
				continue
			}
		}
		modules = append(modules, module)
	}

	return modules, nil
}

func (s *service) GetModuleConfigurationDetails(ctx context.Context, moduleVersion *models.TerraformModuleVersion, path string) (*ModuleConfigurationDetails, error) {
	ctx, span := tracer.Start(ctx, "svc.GetModuleConfigurationDetails")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	module, err := s.getModuleByID(ctx, moduleVersion.ModuleID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get module by ID", errors.WithSpan(span))
	}

	if module.Private {
		err = caller.RequireAccessToInheritableResource(ctx, types.TerraformModuleModelType, auth.WithGroupID(module.GroupID))
		if err != nil {
			return nil, err
		}
	}

	// The path is part of the object key, so it must not be able to leave this module version's metadata.
	if !isValidModuleMetadataPath(path) {
		return nil, errors.New("invalid module configuration path %q", path, errors.WithErrorCode(errors.EInvalid), errors.WithSpan(span))
	}

	reader, err := s.registryStore.GetModuleConfigurationDetails(ctx, moduleVersion, module, path)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get module configuration details", errors.WithSpan(span))
	}
	defer reader.Close()

	var moduleMetadata ModuleConfigurationDetails
	if err := json.NewDecoder(reader).Decode(&moduleMetadata); err != nil {
		return nil, errors.Wrap(err, "failed to decode module metadata", errors.WithSpan(span))
	}

	return &moduleMetadata, nil
}

// isValidModuleMetadataPath reports whether p is a clean, relative, slash-separated path with no ".."
// segments, such as "root" or "modules/network" (the paths parseModule stores metadata under).
func isValidModuleMetadataPath(p string) bool {
	return p != "." && filepath.IsLocal(p) && path.Clean(p) == p && !strings.Contains(p, `\`)
}

func (s *service) GetModuleVersionByID(ctx context.Context, id string) (*models.TerraformModuleVersion, error) {
	ctx, span := tracer.Start(ctx, "svc.GetModuleVersionByID")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	moduleVersion, err := s.getModuleVersionByID(ctx, id)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get module version by ID", errors.WithSpan(span))
	}

	module, err := s.getModuleByID(ctx, moduleVersion.ModuleID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get module by ID", errors.WithSpan(span))
	}

	if module.Private {
		err = caller.RequireAccessToInheritableResource(ctx, types.TerraformModuleModelType, auth.WithGroupID(module.GroupID))
		if err != nil {
			return nil, err
		}
	}

	return moduleVersion, nil
}

func (s *service) GetModuleVersionByTRN(ctx context.Context, trn string) (*models.TerraformModuleVersion, error) {
	ctx, span := tracer.Start(ctx, "svc.GetModuleVersionByTRN")
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	moduleVersion, err := s.dbClient.TerraformModuleVersions.GetModuleVersionByTRN(ctx, trn)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get module version by TRN", errors.WithSpan(span))
	}

	if moduleVersion == nil {
		return nil, errors.New("module version with trn %s not found", trn, errors.WithErrorCode(errors.ENotFound))
	}

	module, err := s.getModuleByID(ctx, moduleVersion.ModuleID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get module by ID", errors.WithSpan(span))
	}

	if module.Private {
		err = caller.RequireAccessToInheritableResource(ctx, types.TerraformModuleModelType, auth.WithGroupID(module.GroupID))
		if err != nil {
			return nil, err
		}
	}

	return moduleVersion, nil
}

func (s *service) GetModuleVersions(ctx context.Context, input *GetModuleVersionsInput) (*db.ModuleVersionsResult, error) {
	ctx, span := tracer.Start(ctx, "svc.GetModuleVersions")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	module, err := s.getModuleByID(ctx, input.ModuleID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get module by ID", errors.WithSpan(span))
	}

	if module.Private {
		err = caller.RequireAccessToInheritableResource(ctx, types.TerraformModuleModelType, auth.WithGroupID(module.GroupID))
		if err != nil {
			return nil, err
		}
	}

	dbInput := db.GetModuleVersionsInput{
		Sort:              input.Sort,
		PaginationOptions: input.PaginationOptions,
		Filter: &db.TerraformModuleVersionFilter{
			ModuleID:        &input.ModuleID,
			Status:          input.Status,
			SemanticVersion: input.SemanticVersion,
			Latest:          input.Latest,
			Search:          input.Search,
		},
	}

	return s.dbClient.TerraformModuleVersions.GetModuleVersions(ctx, &dbInput)
}

func (s *service) GetModuleVersionsByIDs(ctx context.Context, ids []string) ([]models.TerraformModuleVersion, error) {
	ctx, span := tracer.Start(ctx, "svc.GetModuleVersionsByIDs")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	if _, err := auth.AuthorizeCaller(ctx); err != nil {
		return nil, err
	}

	response, err := s.dbClient.TerraformModuleVersions.GetModuleVersions(ctx, &db.GetModuleVersionsInput{
		Filter: &db.TerraformModuleVersionFilter{
			ModuleVersionIDs: ids,
		},
	})
	if err != nil {
		return nil, errors.Wrap(err, "failed to get module versions", errors.WithSpan(span))
	}

	moduleIDList := []string{}

	for _, version := range response.ModuleVersions {
		moduleIDList = append(moduleIDList, version.ModuleID)
	}

	if len(moduleIDList) == 0 {
		return response.ModuleVersions, nil
	}

	// GetModulesByIDs returns only the modules the caller can view, so the versions of any others are left out.
	modules, err := s.GetModulesByIDs(ctx, moduleIDList)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get modules by IDs", errors.WithSpan(span))
	}
	viewable := map[string]bool{}
	for _, module := range modules {
		viewable[module.Metadata.ID] = true
	}

	versions := []models.TerraformModuleVersion{}
	for _, version := range response.ModuleVersions {
		if viewable[version.ModuleID] {
			versions = append(versions, version)
		}
	}

	return versions, nil
}

func (s *service) CreateModuleVersion(ctx context.Context, input *CreateModuleVersionInput) (*models.TerraformModuleVersion, error) {
	ctx, span := tracer.Start(ctx, "svc.CreateModuleVersion")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	module, err := s.getModuleByID(ctx, input.ModuleID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get module by ID", errors.WithSpan(span))
	}

	err = caller.RequirePermission(ctx, models.UpdateTerraformModulePermission, auth.WithGroupID(module.GroupID))
	if err != nil {
		return nil, err
	}

	// Verify semantic version is valid
	semVersion, err := version.NewSemver(input.SemanticVersion)
	if err != nil {
		return nil, errors.Wrap(err, "invalid semantic version", errors.WithErrorCode(errors.EInvalid), errors.WithSpan(span))
	}

	// Check if this version is greater than the previous latest
	versionsResp, err := s.dbClient.TerraformModuleVersions.GetModuleVersions(ctx, &db.GetModuleVersionsInput{
		PaginationOptions: &pagination.Options{
			First: ptr.Int32(1),
		},
		Filter: &db.TerraformModuleVersionFilter{
			ModuleID: &input.ModuleID,
			Latest:   ptr.Bool(true),
		},
	})
	if err != nil {
		return nil, errors.Wrap(err, "failed to get module versions", errors.WithSpan(span))
	}

	txContext, err := s.dbClient.Transactions.BeginTx(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin DB transaction", errors.WithSpan(span))
	}

	defer func() {
		if txErr := s.dbClient.Transactions.RollbackTx(txContext); txErr != nil {
			s.logger.WithContextFields(ctx).Errorf("failed to rollback tx for CreateModuleVersion: %v", txErr)
		}
	}()

	isLatest := false
	if len(versionsResp.ModuleVersions) > 0 {
		prevLatest := versionsResp.ModuleVersions[0]
		prevSemVersion, sErr := version.NewSemver(prevLatest.SemanticVersion)
		if sErr != nil {
			return nil, errors.Wrap(sErr, "semver validation failed", errors.WithSpan(span))
		}
		if semver.IsSemverGreaterThan(semVersion, prevSemVersion) {
			isLatest = true
			// Remove latest from version
			prevLatest.Latest = false
			if _, uErr := s.dbClient.TerraformModuleVersions.UpdateModuleVersion(txContext, &prevLatest); uErr != nil {
				return nil, errors.Wrap(uErr, "failed to update module version", errors.WithSpan(span))
			}
		}
	} else {
		// New version is the latest since it is the only version
		isLatest = true
	}

	moduleVersion, err := s.dbClient.TerraformModuleVersions.CreateModuleVersion(txContext, &models.TerraformModuleVersion{
		ModuleID:        input.ModuleID,
		SemanticVersion: semVersion.String(),
		Latest:          isLatest,
		SHASum:          input.SHASum,
		Status:          models.TerraformModuleVersionStatusPending,
		CreatedBy:       caller.GetActor(),
	})
	if err != nil {
		return nil, errors.Wrap(err, "failed to create module version", errors.WithSpan(span))
	}

	// Get the number of versions of this module to check whether we just violated the limit.
	newVersions, err := s.dbClient.TerraformModuleVersions.GetModuleVersions(txContext, &db.GetModuleVersionsInput{
		Filter: &db.TerraformModuleVersionFilter{
			TimeRangeStart: ptr.Time(moduleVersion.Metadata.CreationTimestamp.Add(-limits.ResourceLimitTimePeriod)),
			ModuleID:       &moduleVersion.ModuleID,
		},
		PaginationOptions: &pagination.Options{
			First: ptr.Int32(0),
		},
	})
	if err != nil {
		return nil, errors.Wrap(err, "failed to get module's versions", errors.WithSpan(span))
	}
	if err = s.limitChecker.CheckLimit(txContext,
		limits.ResourceLimitVersionsPerTerraformModulePerTimePeriod, newVersions.PageInfo.TotalCount); err != nil {
		return nil, errors.Wrap(err, "limit check failed", errors.WithSpan(span))
	}

	if err = audit.CreateAuditEvent(txContext, s.dbClient, audit.TerraformModuleVersionCreate(moduleVersion, module)); err != nil {
		return nil, errors.Wrap(err, "failed to create audit event", errors.WithSpan(span))
	}

	if err := s.dbClient.Transactions.CommitTx(txContext); err != nil {
		return nil, errors.Wrap(err, "failed to commit DB transaction", errors.WithSpan(span))
	}

	return moduleVersion, nil
}

func (s *service) DeleteModuleVersion(ctx context.Context, moduleVersion *models.TerraformModuleVersion) error {
	ctx, span := tracer.Start(ctx, "svc.DeleteModuleVersion")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return err
	}

	module, err := s.getModuleByID(ctx, moduleVersion.ModuleID)
	if err != nil {
		return errors.Wrap(err, "failed to get module by ID", errors.WithSpan(span))
	}

	err = caller.RequirePermission(ctx, models.UpdateTerraformModulePermission, auth.WithGroupID(module.GroupID))
	if err != nil {
		return err
	}

	// Reset latest flag if we're deleting the latest version
	var newLatestVersion *models.TerraformModuleVersion
	if moduleVersion.Latest {
		versionsResp, gpErr := s.dbClient.TerraformModuleVersions.GetModuleVersions(ctx, &db.GetModuleVersionsInput{
			Filter: &db.TerraformModuleVersionFilter{
				ModuleID: &module.Metadata.ID,
			},
		})
		if gpErr != nil {
			return errors.Wrap(err, "failed to get module version", errors.WithSpan(span))
		}

		for _, v := range versionsResp.ModuleVersions {
			vCopy := v

			// Skip if this is the module version we're deleting
			if v.Metadata.ID == moduleVersion.Metadata.ID {
				continue
			}

			if newLatestVersion == nil {
				newLatestVersion = &vCopy
				continue
			}

			latestSemver, lsErr := version.NewSemver(newLatestVersion.SemanticVersion)
			if lsErr != nil {
				return errors.Wrap(lsErr, "failed to validate semver", errors.WithSpan(span))
			}

			currentSemver, csErr := version.NewSemver(vCopy.SemanticVersion)
			if csErr != nil {
				return errors.Wrap(csErr, "failed to validate semver", errors.WithSpan(span))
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
			s.logger.WithContextFields(ctx).Errorf("failed to rollback tx for DeleteModuleVersion: %v", txErr)
		}
	}()

	// Delete module version from DB
	if err = s.dbClient.TerraformModuleVersions.DeleteModuleVersion(txContext, moduleVersion); err != nil {
		return errors.Wrap(err, "failed to delete module version", errors.WithSpan(span))
	}

	if err = audit.CreateAuditEvent(txContext, s.dbClient, audit.TerraformModuleVersionDelete(moduleVersion, module)); err != nil {
		return errors.Wrap(err, "failed to create audit event", errors.WithSpan(span))
	}

	if newLatestVersion != nil {
		s.logger.WithContextFields(ctx).Infof(
			"Deleted latest module version, latest flag is being set to latest version %s for module %s",
			newLatestVersion.SemanticVersion,
			module.GetResourcePath(),
		)
		newLatestVersion.Latest = true
		if _, err = s.dbClient.TerraformModuleVersions.UpdateModuleVersion(txContext, newLatestVersion); err != nil {
			return errors.Wrap(err, "failed to update module version", errors.WithSpan(span))
		}
	}

	if err := s.dbClient.Transactions.CommitTx(txContext); err != nil {
		return errors.Wrap(err, "failed to commit DB transaction", errors.WithSpan(span))
	}

	return nil
}

func (s *service) UploadModuleVersionPackage(ctx context.Context, moduleVersion *models.TerraformModuleVersion, reader io.Reader) error {
	ctx, span := tracer.Start(ctx, "svc.UploadModuleVersionPackage")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return err
	}

	module, err := s.getModuleByID(ctx, moduleVersion.ModuleID)
	if err != nil {
		return errors.Wrap(err, "failed to get module by ID", errors.WithSpan(span))
	}

	err = caller.RequirePermission(ctx, models.UpdateTerraformModulePermission, auth.WithGroupID(module.GroupID))
	if err != nil {
		return err
	}

	if moduleVersion.Status == models.TerraformModuleVersionStatusUploadInProgress {
		return errors.New("module package upload is already in progress", errors.WithErrorCode(errors.EConflict))
	}

	if moduleVersion.Status == models.TerraformModuleVersionStatusUploaded || moduleVersion.Status == models.TerraformModuleVersionStatusErrored {
		return errors.New("module package already uploaded", errors.WithErrorCode(errors.EConflict))
	}

	checksum := sha256.New()
	counter := &byteCounter{}

	// Create Tee reader which will writer to the multi writer
	teeReader := io.TeeReader(reader, io.MultiWriter(checksum, counter))

	// Upload before, and outside, the DB update so the slow write doesn't hold a transaction open.
	retainFn, pkgKey, err := s.registryStore.UploadModulePackage(ctx, moduleVersion, module, teeReader)
	if err != nil {
		return errors.Wrap(err, "failed to upload module package", errors.WithSpan(span))
	}
	moduleVersion.PackageObjectStoreKey = &pkgKey

	currentTime := time.Now()
	moduleVersion.UploadStartedTimestamp = &currentTime
	moduleVersion.Status = models.TerraformModuleVersionStatusUploadInProgress

	// The checksum streamed with the upload, so a mismatch errors the version without recording an upload.
	shaSum := hex.EncodeToString(checksum.Sum(nil))
	checksumMatches := shaSum == moduleVersion.GetSHASumHex()
	if !checksumMatches {
		moduleVersion.Status = models.TerraformModuleVersionStatusErrored
		moduleVersion.Error = fmt.Sprintf("Expected checksum of %s does not match received checksum %s", moduleVersion.GetSHASumHex(), shaSum)
	}

	txContext, err := s.dbClient.Transactions.BeginTx(ctx)
	if err != nil {
		return errors.Wrap(err, "failed to begin DB transaction", errors.WithSpan(span))
	}

	defer func() {
		if txErr := s.dbClient.Transactions.RollbackTx(txContext); txErr != nil {
			s.logger.WithContextFields(ctx).Errorf("failed to rollback tx for UploadModuleVersionPackage: %v", txErr)
		}
	}()

	updatedModuleVersion, err := s.dbClient.TerraformModuleVersions.UpdateModuleVersion(txContext, moduleVersion)
	if err != nil {
		return errors.Wrap(err, "failed to store module package key", errors.WithSpan(span))
	}

	if err = retainFn(txContext, moduleVersion.Metadata.ID); err != nil {
		return errors.Wrap(err, "failed to link module package object store ref", errors.WithSpan(span))
	}

	if checksumMatches {
		if err = audit.CreateAuditEvent(txContext, s.dbClient,
			audit.TerraformModuleVersionUpload(updatedModuleVersion, module, checksum.Sum(nil), counter.n)); err != nil {
			return errors.Wrap(err, "failed to create audit event", errors.WithSpan(span))
		}
	}

	if err = s.dbClient.Transactions.CommitTx(txContext); err != nil {
		return errors.Wrap(err, "failed to commit DB transaction", errors.WithSpan(span))
	}

	if !checksumMatches {
		return nil
	}

	// Start async task to extract module metadata
	s.taskManager.StartTask(func(taskCtx context.Context) {
		if err := s.uploadModuleMetadata(taskCtx, module, updatedModuleVersion); err != nil {
			if err = s.setModuleVersionError(taskCtx, moduleVersion.Metadata.ID, err.Error()); err != nil {
				s.logger.WithContextFields(ctx).Errorf("failed to set terraform module version status to errored %v", err)
			}
		}
	})

	return nil
}

func (s *service) GetModuleVersionPackageDownloadURL(ctx context.Context, moduleVersion *models.TerraformModuleVersion) (string, error) {
	ctx, span := tracer.Start(ctx, "svc.GetModuleVersionPackageDownloadURL")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return "", err
	}

	module, err := s.getModuleByID(ctx, moduleVersion.ModuleID)
	if err != nil {
		return "", errors.Wrap(err, "failed to get module by ID", errors.WithSpan(span))
	}

	if module.Private {
		err = caller.RequireAccessToInheritableResource(ctx, types.TerraformModuleModelType, auth.WithGroupID(module.GroupID))
		if err != nil {
			return "", err
		}
	}

	downloadURL, err := s.registryStore.GetModulePackagePresignedURL(ctx, ptr.ToString(moduleVersion.PackageObjectStoreKey))
	if err != nil {
		return "", errors.Wrap(err, "failed to get module package presigned URL", errors.WithSpan(span))
	}

	return downloadURL, nil
}

// byteCounter counts the bytes written through it, to measure an upload as it streams.
type byteCounter struct {
	n int64
}

func (c *byteCounter) Write(p []byte) (int, error) {
	c.n += int64(len(p))
	return len(p), nil
}

func (s *service) getModuleByID(ctx context.Context, id string) (*models.TerraformModule, error) {
	module, err := s.dbClient.TerraformModules.GetModuleByID(ctx, id)
	if err != nil {
		return nil, err
	}

	if module == nil {
		return nil, errors.New("module with id %s not found", id, errors.WithErrorCode(errors.ENotFound))
	}

	return module, nil
}

func (s *service) getModuleVersionByID(ctx context.Context, id string) (*models.TerraformModuleVersion, error) {
	version, err := s.dbClient.TerraformModuleVersions.GetModuleVersionByID(ctx, id)
	if err != nil {
		return nil, err
	}

	if version == nil {
		return nil, errors.New("module version with id %s not found", id, errors.WithErrorCode(errors.ENotFound))
	}

	return version, nil
}

// checkModulePackageLimits reads a module package's tar headers and rejects it if it would unpack
// to more than maxExtractedSize bytes or maxModuleFiles entries. It streams the archive without
// writing anything, and rewinds it so the caller can then unpack it. The sizes come from the headers,
// which the tar reader holds each entry to, so they bound what unpacking writes.
func checkModulePackageLimits(pkg io.ReadSeeker, maxExtractedSize int64) error {
	if _, err := pkg.Seek(0, io.SeekStart); err != nil {
		return errors.Wrap(err, "failed to rewind module package")
	}

	gz, err := gzip.NewReader(pkg)
	if err != nil {
		return errors.Wrap(err, "failed to decompress module package", errors.WithErrorCode(errors.EInvalid))
	}

	var size int64
	entries := 0
	for tr := tar.NewReader(gz); ; {
		header, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return errors.Wrap(err, "failed to read module package", errors.WithErrorCode(errors.EInvalid))
		}

		entries++
		if entries > maxModuleFiles {
			return errors.New("module package has more than %d files", maxModuleFiles, errors.WithErrorCode(errors.ETooLarge))
		}
		// archive/tar accepts a negative size on header-only entries (e.g. directories), which would
		// otherwise offset the sizes of the files that follow.
		if header.Size < 0 {
			return errors.New("module package entry %s has a negative size", header.Name, errors.WithErrorCode(errors.EInvalid))
		}
		size += header.Size
		if size > maxExtractedSize {
			return errors.New("module package unpacks to more than %d bytes", maxExtractedSize, errors.WithErrorCode(errors.ETooLarge))
		}
	}

	if _, err = pkg.Seek(0, io.SeekStart); err != nil {
		return errors.Wrap(err, "failed to rewind module package")
	}
	return nil
}

func (s *service) uploadModuleMetadata(ctx context.Context, module *models.TerraformModule, moduleVersion *models.TerraformModuleVersion) error {
	slugFile, err := os.CreateTemp("", "terraform-slug.tgz")
	if err != nil {
		return err
	}
	defer slugFile.Close()
	defer os.Remove(slugFile.Name())

	if err = s.registryStore.DownloadModulePackage(ctx, ptr.ToString(moduleVersion.PackageObjectStoreKey), slugFile); err != nil {
		return errors.Wrap(err, "failed to download module package")
	}

	moduleDir, err := os.MkdirTemp("", "unpacked-slug")
	if err != nil {
		return err
	}
	defer os.RemoveAll(moduleDir)

	s.logger.WithContextFields(ctx).Infof("Unpacking slug to temp dir %s", moduleDir)

	// The upload size limit applies to the compressed package, so check what it expands to before
	// writing anything to disk.
	if err = checkModulePackageLimits(slugFile, s.maxExtractedSize); err != nil {
		return err
	}

	// Unpack slug
	if err = slug.Unpack(slugFile, moduleDir); err != nil {
		return err
	}

	parseResponse, err := parseModule(moduleDir)
	if err != nil {
		return err
	}

	moduleVersionID := moduleVersion.Metadata.ID

	rootRetainFn, _, err := s.registryStore.UploadModuleConfigurationDetails(ctx, parseResponse.Root, moduleVersion, module)
	if err != nil {
		return errors.Wrap(err, "failed to upload root module configuration")
	}

	if err = rootRetainFn(ctx, moduleVersionID); err != nil {
		return errors.Wrap(err, "failed to link root module configuration object store ref")
	}

	// retainFn calls below run with plain ctx (not a TX). Interruption mid-loop leaves some refs
	// unlinked (pending orphans) until their grace period expires -- intentional, not a bug.
	// Wrapping in a TX would require the entire async task to be transactional, which is overkill
	// for metadata that can safely be re-uploaded on retry.
	moduleVersion.Submodules = []string{}
	for _, submodule := range parseResponse.Submodules {
		moduleVersion.Submodules = append(moduleVersion.Submodules, strings.Split(submodule.Path, "/")[1])

		submoduleCopy := submodule
		subRetainFn, _, err := s.registryStore.UploadModuleConfigurationDetails(ctx, &submoduleCopy, moduleVersion, module)
		if err != nil {
			return errors.Wrap(err, "failed to upload submodule configuration")
		}

		if err = subRetainFn(ctx, moduleVersionID); err != nil {
			return errors.Wrap(err, "failed to link submodule configuration object store ref")
		}
	}

	moduleVersion.Examples = []string{}
	for _, example := range parseResponse.Examples {
		moduleVersion.Examples = append(moduleVersion.Examples, strings.Split(example.Path, "/")[1])

		exampleCopy := example
		exRetainFn, _, err := s.registryStore.UploadModuleConfigurationDetails(ctx, &exampleCopy, moduleVersion, module)
		if err != nil {
			return errors.Wrap(err, "failed to upload example configuration")
		}
		if err = exRetainFn(ctx, moduleVersionID); err != nil {
			return errors.Wrap(err, "failed to link example configuration object store ref")
		}
	}

	if len(parseResponse.Diagnostics) > 0 {
		moduleDiagnosticsBuf, diagErr := json.Marshal(parseResponse.Diagnostics)
		if diagErr != nil {
			return diagErr
		}

		moduleVersion.Diagnostics = strings.ReplaceAll(string(moduleDiagnosticsBuf), moduleDir, "")
	}

	if parseResponse.Diagnostics.HasErrors() {
		moduleVersion.Error = "failed validation"
		moduleVersion.Status = models.TerraformModuleVersionStatusErrored
	} else {
		moduleVersion.Status = models.TerraformModuleVersionStatusUploaded
	}

	_, err = s.dbClient.TerraformModuleVersions.UpdateModuleVersion(ctx, moduleVersion)
	if err != nil {
		return errors.Wrap(err, "failed to update module version")
	}

	return nil
}

func (s *service) setModuleVersionError(ctx context.Context, moduleVersionID string, errorMsg string) error {
	mv, err := s.dbClient.TerraformModuleVersions.GetModuleVersionByID(ctx, moduleVersionID)
	if err != nil {
		return err
	}
	mv.Status = models.TerraformModuleVersionStatusErrored
	mv.Error = errorMsg
	_, err = s.dbClient.TerraformModuleVersions.UpdateModuleVersion(ctx, mv)
	if err != nil {
		return err
	}
	return nil
}
