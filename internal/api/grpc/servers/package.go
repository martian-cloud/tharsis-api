package servers

import (
	"context"
	"encoding/hex"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/packageregistry"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	pb "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/protos/gen"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
	"google.golang.org/protobuf/types/known/emptypb"
)

const (
	pbPackageKindPrefix          = "PACKAGE_KIND_"
	pbPackageVisibilityPrefix    = "PACKAGE_VISIBILITY_"
	pbPackageVersionStatusPrefix = "PACKAGE_VERSION_STATUS_"
)

// PackageServer embeds the UnimplementedPackagesServer.
type PackageServer struct {
	pb.UnimplementedPackagesServer
	serviceCatalog *services.Catalog
}

// NewPackageServer returns an instance of PackageServer.
func NewPackageServer(serviceCatalog *services.Catalog) *PackageServer {
	return &PackageServer{
		serviceCatalog: serviceCatalog,
	}
}

// GetPackageByID returns a Package by its ID.
func (s *PackageServer) GetPackageByID(ctx context.Context, req *pb.GetPackageByIDRequest) (*pb.Package, error) {
	model, err := s.serviceCatalog.FetchModel(ctx, req.Id)
	if err != nil {
		return nil, err
	}

	pkg, ok := model.(*models.Package)
	if !ok {
		return nil, errors.New("package with id %s not found", req.Id, errors.WithErrorCode(errors.ENotFound))
	}

	return toPBPackage(pkg), nil
}

// GetPackages returns a paginated list of Packages.
func (s *PackageServer) GetPackages(ctx context.Context, req *pb.GetPackagesRequest) (*pb.GetPackagesResponse, error) {
	sort := db.PackageSortableField(req.GetSort().String())

	paginationOpts, err := fromPBPaginationOptions(req.GetPaginationOptions())
	if err != nil {
		return nil, err
	}

	input := &packageregistry.GetPackagesInput{
		Search:            req.Search,
		Sort:              &sort,
		PaginationOptions: paginationOpts,
		IncludeInherited:  req.IncludeInherited,
	}

	if req.GroupId != nil {
		model, mErr := s.serviceCatalog.FetchModel(ctx, *req.GroupId)
		if mErr != nil {
			return nil, mErr
		}

		group, ok := model.(*models.Group)
		if !ok {
			return nil, errors.New("group with id %s not found", *req.GroupId, errors.WithErrorCode(errors.ENotFound))
		}
		input.Group = group
	}

	result, err := s.serviceCatalog.PackageService.GetPackages(ctx, input)
	if err != nil {
		return nil, err
	}

	packages := result.Packages

	pbPackages := make([]*pb.Package, len(packages))
	for ix := range packages {
		pbPackages[ix] = toPBPackage(&packages[ix])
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

	if len(packages) > 0 {
		pageInfo.StartCursor, err = result.PageInfo.Cursor(&packages[0])
		if err != nil {
			return nil, err
		}

		pageInfo.EndCursor, err = result.PageInfo.Cursor(&packages[len(packages)-1])
		if err != nil {
			return nil, err
		}
	}

	return &pb.GetPackagesResponse{
		PageInfo: pageInfo,
		Packages: pbPackages,
	}, nil
}

// CreatePackage creates a new Package.
func (s *PackageServer) CreatePackage(ctx context.Context, req *pb.CreatePackageRequest) (*pb.Package, error) {
	groupID, err := s.serviceCatalog.FetchModelID(ctx, req.GroupId)
	if err != nil {
		return nil, err
	}

	// Left empty when omitted so the service's default (private) applies.
	var visibility models.PackageVisibility
	if req.Visibility != nil {
		visibility = enumFromPB[models.PackageVisibility](*req.Visibility, pbPackageVisibilityPrefix)
	}

	input := &packageregistry.CreatePackageInput{
		Name:                 req.Name,
		Description:          req.Description,
		GroupID:              groupID,
		Kind:                 enumFromPB[models.PackageKind](req.Kind, pbPackageKindPrefix),
		Visibility:           visibility,
		AllowMutableVersions: req.AllowMutableVersions,
	}

	createdPackage, err := s.serviceCatalog.PackageService.CreatePackage(ctx, input)
	if err != nil {
		return nil, err
	}

	return toPBPackage(createdPackage), nil
}

// UpdatePackage returns the updated Package.
func (s *PackageServer) UpdatePackage(ctx context.Context, req *pb.UpdatePackageRequest) (*pb.Package, error) {
	packageID, err := s.serviceCatalog.FetchModelID(ctx, req.Id)
	if err != nil {
		return nil, err
	}

	input := &packageregistry.UpdatePackageInput{
		ID:          packageID,
		Description: req.Description,
	}

	if req.Visibility != nil {
		visibility := enumFromPB[models.PackageVisibility](*req.Visibility, pbPackageVisibilityPrefix)
		input.Visibility = &visibility
	}

	if req.AllowMutableVersions != nil {
		input.AllowMutableVersions = req.AllowMutableVersions
	}

	updatedPackage, err := s.serviceCatalog.PackageService.UpdatePackage(ctx, input)
	if err != nil {
		return nil, err
	}

	return toPBPackage(updatedPackage), nil
}

// DeletePackage deletes a Package.
func (s *PackageServer) DeletePackage(ctx context.Context, req *pb.DeletePackageRequest) (*emptypb.Empty, error) {
	model, err := s.serviceCatalog.FetchModel(ctx, req.Id)
	if err != nil {
		return nil, err
	}

	pkg, ok := model.(*models.Package)
	if !ok {
		return nil, errors.New("package with id %s not found", req.Id, errors.WithErrorCode(errors.ENotFound))
	}

	if err := s.serviceCatalog.PackageService.DeletePackage(ctx, pkg); err != nil {
		return nil, err
	}

	return &emptypb.Empty{}, nil
}

// GetPackageVersionByID returns a PackageVersion by its ID.
func (s *PackageServer) GetPackageVersionByID(ctx context.Context, req *pb.GetPackageVersionByIDRequest) (*pb.PackageVersion, error) {
	model, err := s.serviceCatalog.FetchModel(ctx, req.Id)
	if err != nil {
		return nil, err
	}

	packageVersion, ok := model.(*models.PackageVersion)
	if !ok {
		return nil, errors.New("package version with id %s not found", req.Id, errors.WithErrorCode(errors.ENotFound))
	}

	return toPBPackageVersion(packageVersion), nil
}

// GetPackageVersions returns a paginated list of PackageVersions.
func (s *PackageServer) GetPackageVersions(ctx context.Context, req *pb.GetPackageVersionsRequest) (*pb.GetPackageVersionsResponse, error) {
	sort := db.PackageVersionSortableField(req.GetSort().String())

	paginationOpts, err := fromPBPaginationOptions(req.GetPaginationOptions())
	if err != nil {
		return nil, err
	}

	packageID, err := s.serviceCatalog.FetchModelID(ctx, req.PackageId)
	if err != nil {
		return nil, err
	}

	input := &packageregistry.GetPackageVersionsInput{
		Sort:              &sort,
		PaginationOptions: paginationOpts,
		PackageID:         packageID,
		Search:            req.Search,
		Latest:            req.Latest,
		SemanticVersion:   req.SemanticVersion,
	}

	// An explicit UNSPECIFIED status is treated the same as not setting the filter at all, matching
	// every other filter on this RPC (search/latest/semantic_version): absence means "don't filter
	// on this," not "match nothing." Rejecting it would be the stricter alternative, but a bad
	// filter value on a read is lower-stakes than one on a write, so this stays permissive.
	if req.Status != nil && *req.Status != pb.PackageVersionStatus_PACKAGE_VERSION_STATUS_UNSPECIFIED {
		status := enumFromPB[models.PackageVersionStatus](*req.Status, pbPackageVersionStatusPrefix)
		input.Status = &status
	}

	result, err := s.serviceCatalog.PackageService.GetPackageVersions(ctx, input)
	if err != nil {
		return nil, err
	}

	versions := result.PackageVersions

	pbVersions := make([]*pb.PackageVersion, len(versions))
	for ix := range versions {
		pbVersions[ix] = toPBPackageVersion(&versions[ix])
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

	if len(versions) > 0 {
		pageInfo.StartCursor, err = result.PageInfo.Cursor(&versions[0])
		if err != nil {
			return nil, err
		}

		pageInfo.EndCursor, err = result.PageInfo.Cursor(&versions[len(versions)-1])
		if err != nil {
			return nil, err
		}
	}

	return &pb.GetPackageVersionsResponse{
		PageInfo: pageInfo,
		Versions: pbVersions,
	}, nil
}

// CreatePackageVersion creates a new PackageVersion.
func (s *PackageServer) CreatePackageVersion(ctx context.Context, req *pb.CreatePackageVersionRequest) (*pb.PackageVersion, error) {
	packageID, err := s.serviceCatalog.FetchModelID(ctx, req.PackageId)
	if err != nil {
		return nil, err
	}

	shaSum, err := hex.DecodeString(req.ShaSum)
	if err != nil {
		return nil, errors.Wrap(err, "invalid sha_sum hex string", errors.WithErrorCode(errors.EInvalid))
	}

	input := &packageregistry.CreatePackageVersionInput{
		PackageID:       packageID,
		SemanticVersion: req.Version,
		SHASum:          shaSum,
	}

	version, err := s.serviceCatalog.PackageService.CreatePackageVersion(ctx, input)
	if err != nil {
		return nil, err
	}

	return toPBPackageVersion(version), nil
}

// DeletePackageVersion deletes a PackageVersion.
func (s *PackageServer) DeletePackageVersion(ctx context.Context, req *pb.DeletePackageVersionRequest) (*emptypb.Empty, error) {
	model, err := s.serviceCatalog.FetchModel(ctx, req.Id)
	if err != nil {
		return nil, err
	}

	packageVersion, ok := model.(*models.PackageVersion)
	if !ok {
		return nil, errors.New("package version with id %s not found", req.Id, errors.WithErrorCode(errors.ENotFound))
	}

	if err := s.serviceCatalog.PackageService.DeletePackageVersion(ctx, packageVersion); err != nil {
		return nil, err
	}

	return &emptypb.Empty{}, nil
}

// GetPackageVersion resolves a package source and version constraint to the uploaded package version
// satisfying it. An empty constraint resolves to the latest uploaded version; an exact version is
// itself a valid constraint and resolves to itself.
func (s *PackageServer) GetPackageVersion(ctx context.Context, req *pb.GetPackageVersionRequest) (*pb.PackageVersion, error) {
	packageID, err := s.serviceCatalog.FetchModelID(ctx, trn.TypePackage.Build(req.Source))
	if err != nil {
		return nil, err
	}

	packageVersion, err := s.serviceCatalog.PackageService.ResolvePackageVersion(ctx, &packageregistry.ResolvePackageVersionInput{
		PackageID:         packageID,
		VersionConstraint: req.VersionConstraint,
	})
	if err != nil {
		return nil, err
	}

	return toPBPackageVersion(packageVersion), nil
}
