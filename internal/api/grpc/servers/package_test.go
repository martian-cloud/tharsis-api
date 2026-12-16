package servers

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/gid"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models/types"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/group"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/packageregistry"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	pb "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/protos/gen"
)

// testPackageID and testPackageVersionID are distinct from testGroupID (defined in group_test.go) so a
// test cannot accidentally pass a package's fixtures to a group-shaped assertion without being noticed.
const (
	testPackageID        = "6b9a1f2e-6b61-4a9e-9a0e-2b7e9e9f9a01"
	testPackageVersionID = "7c0b2f3f-7c72-4b0f-8b1f-3c8f0f0a0b02"
)

// groupGetStub returns a fixed group for GetGroupByID. The group service has no mockery mock, so it
// embeds the interface: any other method panics.
type groupGetStub struct {
	group.Service
}

func (s *groupGetStub) GetGroupByID(_ context.Context, id string) (*models.Group, error) {
	return &models.Group{Metadata: testMetadata(id), Name: "group", FullPath: "group"}, nil
}

func newPackageCatalog(svc packageregistry.Service, groupSvc group.Service) *services.Catalog {
	catalog := &services.Catalog{PackageService: svc, GroupService: groupSvc}
	catalog.Init(nil)
	return catalog
}

func packageTestContext() context.Context {
	return auth.WithCaller(context.Background(), &auth.SystemCaller{})
}

func TestPackageServer_GetPackageByID(t *testing.T) {
	description := "a test package"

	t.Run("found", func(t *testing.T) {
		svc := packageregistry.NewMockService(t)
		svc.On("GetPackageByID", mock.Anything, testPackageID).Return(&models.Package{
			Metadata:    testMetadata(testPackageID),
			Name:        "my-policy",
			GroupID:     testGroupID,
			Description: &description,
			Kind:        models.PackageKindOPAPolicy,
			Visibility:  models.PackageVisibilityPrivate,
			CreatedBy:   models.Actor{Subject: "someone"},
		}, nil)

		resp, err := NewPackageServer(newPackageCatalog(svc, nil)).GetPackageByID(packageTestContext(), &pb.GetPackageByIDRequest{
			Id: gid.ToGlobalID(types.PackageModelType, testPackageID),
		})
		require.NoError(t, err)
		assert.Equal(t, "my-policy", resp.Name)
		assert.Equal(t, pb.PackageKind_PACKAGE_KIND_OPA_POLICY, resp.Kind)
		assert.Equal(t, pb.PackageVisibility_PACKAGE_VISIBILITY_PRIVATE, resp.Visibility)
		assert.Equal(t, description, resp.Description)
		assert.Equal(t, gid.ToGlobalID(types.GroupModelType, testGroupID), resp.GroupId)
	})

	t.Run("not found", func(t *testing.T) {
		svc := packageregistry.NewMockService(t)
		svc.On("GetPackageByID", mock.Anything, testPackageID).
			Return(nil, errors.New("not found", errors.WithErrorCode(errors.ENotFound)))

		_, err := NewPackageServer(newPackageCatalog(svc, nil)).GetPackageByID(packageTestContext(), &pb.GetPackageByIDRequest{
			Id: gid.ToGlobalID(types.PackageModelType, testPackageID),
		})
		require.Error(t, err)
		assert.Equal(t, errors.ENotFound, errors.ErrorCode(err))
	})
}

func TestPackageServer_CreatePackage(t *testing.T) {
	globalVisibility := pb.PackageVisibility_PACKAGE_VISIBILITY_GLOBAL

	t.Run("unspecified kind is passed through from the service", func(t *testing.T) {
		// Per review: a real enum's zero value (PACKAGE_KIND_UNSPECIFIED) reaches the service as
		// "unspecified", which Package.Validate's switch-default already rejects -- no separate
		// gRPC-layer check needed, unlike when kind was a plain string.
		svc := packageregistry.NewMockService(t)
		svc.On("CreatePackage", mock.Anything, mock.MatchedBy(func(input *packageregistry.CreatePackageInput) bool {
			return input.Kind == "unspecified"
		})).Return(nil, errors.New("package kind unspecified is not supported", errors.WithErrorCode(errors.EInvalid)))

		_, err := NewPackageServer(newPackageCatalog(svc, nil)).CreatePackage(packageTestContext(), &pb.CreatePackageRequest{
			Name:       "my-policy",
			GroupId:    gid.ToGlobalID(types.GroupModelType, testGroupID),
			Visibility: &globalVisibility,
		})
		require.Error(t, err)
		assert.Equal(t, errors.EInvalid, errors.ErrorCode(err))
	})

	// An omitted visibility must reach the service empty so its default (private) applies.
	t.Run("omitted visibility is left empty so the service default applies", func(t *testing.T) {
		svc := packageregistry.NewMockService(t)
		svc.On("CreatePackage", mock.Anything, mock.MatchedBy(func(input *packageregistry.CreatePackageInput) bool {
			return input.Visibility == ""
		})).Return(&models.Package{Metadata: testMetadata(testPackageID), Name: "my-policy"}, nil)

		_, err := NewPackageServer(newPackageCatalog(svc, nil)).CreatePackage(packageTestContext(), &pb.CreatePackageRequest{
			Name:    "my-policy",
			GroupId: gid.ToGlobalID(types.GroupModelType, testGroupID),
			Kind:    pb.PackageKind_PACKAGE_KIND_OPA_POLICY,
		})
		require.NoError(t, err)
	})

	// Unlike an omitted visibility, an explicit UNSPECIFIED is a caller error and is not defaulted.
	t.Run("explicit unspecified visibility is passed through and rejected by the service", func(t *testing.T) {
		unspecified := pb.PackageVisibility_PACKAGE_VISIBILITY_UNSPECIFIED

		svc := packageregistry.NewMockService(t)
		svc.On("CreatePackage", mock.Anything, mock.MatchedBy(func(input *packageregistry.CreatePackageInput) bool {
			return input.Visibility == "unspecified"
		})).Return(nil, errors.New("package visibility unspecified is not supported", errors.WithErrorCode(errors.EInvalid)))

		_, err := NewPackageServer(newPackageCatalog(svc, nil)).CreatePackage(packageTestContext(), &pb.CreatePackageRequest{
			Name:       "my-policy",
			GroupId:    gid.ToGlobalID(types.GroupModelType, testGroupID),
			Kind:       pb.PackageKind_PACKAGE_KIND_OPA_POLICY,
			Visibility: &unspecified,
		})
		require.Error(t, err)
		assert.Equal(t, errors.EInvalid, errors.ErrorCode(err))
	})

	description := "a test package"

	svc := packageregistry.NewMockService(t)
	svc.On("CreatePackage", mock.Anything, &packageregistry.CreatePackageInput{
		Name:                 "my-policy",
		Description:          &description,
		GroupID:              testGroupID,
		Kind:                 models.PackageKindOPAPolicy,
		Visibility:           models.PackageVisibilityGlobal,
		AllowMutableVersions: true,
	}).Return(&models.Package{
		Metadata: testMetadata(testPackageID),
		Name:     "my-policy",
		GroupID:  testGroupID,
	}, nil)

	// CreatePackage resolves the group reference via FetchModelID, which parses a GID directly
	// without calling the group service, so no group stub is needed here.
	resp, err := NewPackageServer(newPackageCatalog(svc, nil)).CreatePackage(packageTestContext(), &pb.CreatePackageRequest{
		Name:                 "my-policy",
		GroupId:              gid.ToGlobalID(types.GroupModelType, testGroupID),
		Description:          &description,
		Kind:                 pb.PackageKind_PACKAGE_KIND_OPA_POLICY,
		Visibility:           &globalVisibility,
		AllowMutableVersions: true,
	})
	require.NoError(t, err)
	assert.Equal(t, "my-policy", resp.Name)
}

func TestPackageServer_UpdatePackage(t *testing.T) {
	rootGroupVisibility := models.PackageVisibilityRootGroup
	rootGroupPBVisibility := pb.PackageVisibility_PACKAGE_VISIBILITY_ROOT_GROUP

	tests := []struct {
		name               string
		req                *pb.UpdatePackageRequest
		expectVisibility   *models.PackageVisibility
		expectAllowMutable *bool
	}{
		{
			name: "unset fields are left nil",
			req:  &pb.UpdatePackageRequest{},
		},
		{
			name: "visibility and allow_mutable_versions set",
			req: &pb.UpdatePackageRequest{
				Visibility:           &rootGroupPBVisibility,
				AllowMutableVersions: new(bool),
			},
			expectVisibility:   &rootGroupVisibility,
			expectAllowMutable: new(bool),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			test.req.Id = gid.ToGlobalID(types.PackageModelType, testPackageID)

			svc := packageregistry.NewMockService(t)
			svc.On("UpdatePackage", mock.Anything, mock.MatchedBy(func(input *packageregistry.UpdatePackageInput) bool {
				if input.ID != testPackageID {
					return false
				}
				if (input.Visibility == nil) != (test.expectVisibility == nil) {
					return false
				}
				if input.Visibility != nil && *input.Visibility != *test.expectVisibility {
					return false
				}
				if (input.AllowMutableVersions == nil) != (test.expectAllowMutable == nil) {
					return false
				}
				return true
			})).Return(&models.Package{Metadata: testMetadata(testPackageID), Name: "my-policy"}, nil)

			_, err := NewPackageServer(newPackageCatalog(svc, nil)).UpdatePackage(packageTestContext(), test.req)
			require.NoError(t, err)
		})
	}
}

func TestPackageServer_DeletePackage(t *testing.T) {
	pkg := &models.Package{Metadata: testMetadata(testPackageID), Name: "my-policy", GroupID: testGroupID}

	svc := packageregistry.NewMockService(t)
	svc.On("GetPackageByID", mock.Anything, testPackageID).Return(pkg, nil)
	svc.On("DeletePackage", mock.Anything, pkg).Return(nil)

	_, err := NewPackageServer(newPackageCatalog(svc, nil)).DeletePackage(packageTestContext(), &pb.DeletePackageRequest{
		Id: gid.ToGlobalID(types.PackageModelType, testPackageID),
	})
	require.NoError(t, err)
}

func TestPackageServer_GetPackages(t *testing.T) {
	t.Run("no group filter", func(t *testing.T) {
		svc := packageregistry.NewMockService(t)
		svc.On("GetPackages", mock.Anything, mock.MatchedBy(func(input *packageregistry.GetPackagesInput) bool {
			return input.Group == nil
		})).Return(&db.PackagesResult{PageInfo: emptyPageInfo()}, nil)

		resp, err := NewPackageServer(newPackageCatalog(svc, nil)).GetPackages(packageTestContext(), &pb.GetPackagesRequest{})
		require.NoError(t, err)
		assert.Empty(t, resp.Packages)
	})

	t.Run("group filter resolves the group by ID", func(t *testing.T) {
		svc := packageregistry.NewMockService(t)
		svc.On("GetPackages", mock.Anything, mock.MatchedBy(func(input *packageregistry.GetPackagesInput) bool {
			return input.Group != nil && input.Group.Metadata.ID == testGroupID
		})).Return(&db.PackagesResult{PageInfo: emptyPageInfo()}, nil)

		groupID := gid.ToGlobalID(types.GroupModelType, testGroupID)
		_, err := NewPackageServer(newPackageCatalog(svc, &groupGetStub{})).GetPackages(packageTestContext(), &pb.GetPackagesRequest{
			GroupId: &groupID,
		})
		require.NoError(t, err)
	})
}

func TestPackageServer_GetPackageVersionByID(t *testing.T) {
	svc := packageregistry.NewMockService(t)
	svc.On("GetPackageVersionByID", mock.Anything, testPackageVersionID).Return(&models.PackageVersion{
		Metadata:        testMetadata(testPackageVersionID),
		PackageID:       testPackageID,
		SemanticVersion: "1.0.0",
		Status:          models.PackageVersionStatusUploaded,
		Latest:          true,
		Size:            2608,
		SHASum:          []byte{0xab, 0xcd},
	}, nil)

	resp, err := NewPackageServer(newPackageCatalog(svc, nil)).GetPackageVersionByID(packageTestContext(), &pb.GetPackageVersionByIDRequest{
		Id: gid.ToGlobalID(types.PackageVersionModelType, testPackageVersionID),
	})
	require.NoError(t, err)
	assert.Equal(t, "1.0.0", resp.SemanticVersion)
	assert.Equal(t, pb.PackageVersionStatus_PACKAGE_VERSION_STATUS_UPLOADED, resp.Status)
	assert.True(t, resp.Latest)
	assert.Equal(t, int64(2608), resp.Size)
	assert.Equal(t, "abcd", resp.ShaSum)
	assert.Equal(t, gid.ToGlobalID(types.PackageModelType, testPackageID), resp.PackageId)
	assert.Empty(t, resp.Error)
}

// TestPackageServer_GetPackageVersionByID_Errored checks the error field, so an upload-time checksum
// mismatch is visible to a polling caller, not just the errored status.
func TestPackageServer_GetPackageVersionByID_Errored(t *testing.T) {
	errMsg := "sha256 mismatch: expected abcd, got 1234"

	svc := packageregistry.NewMockService(t)
	svc.On("GetPackageVersionByID", mock.Anything, testPackageVersionID).Return(&models.PackageVersion{
		Metadata: testMetadata(testPackageVersionID),
		Status:   models.PackageVersionStatusErrored,
		Error:    &errMsg,
	}, nil)

	resp, err := NewPackageServer(newPackageCatalog(svc, nil)).GetPackageVersionByID(packageTestContext(), &pb.GetPackageVersionByIDRequest{
		Id: gid.ToGlobalID(types.PackageVersionModelType, testPackageVersionID),
	})
	require.NoError(t, err)
	assert.Equal(t, pb.PackageVersionStatus_PACKAGE_VERSION_STATUS_ERRORED, resp.Status)
	assert.Equal(t, errMsg, resp.Error)
}

func TestPackageServer_GetPackageVersions(t *testing.T) {
	svc := packageregistry.NewMockService(t)
	svc.On("GetPackageVersions", mock.Anything, mock.MatchedBy(func(input *packageregistry.GetPackageVersionsInput) bool {
		return input.PackageID == testPackageID && input.Latest != nil && *input.Latest
	})).Return(&db.PackageVersionsResult{PageInfo: emptyPageInfo()}, nil)

	latest := true
	_, err := NewPackageServer(newPackageCatalog(svc, nil)).GetPackageVersions(packageTestContext(), &pb.GetPackageVersionsRequest{
		PackageId: gid.ToGlobalID(types.PackageModelType, testPackageID),
		Latest:    &latest,
	})
	require.NoError(t, err)
}

// TestPackageServer_GetPackageVersions_UnspecifiedStatusIsIgnored guards against a QA-caught
// regression: an explicit PACKAGE_VERSION_STATUS_UNSPECIFIED filter used to reach the service as
// the literal string "unspecified", matching no real row and silently returning an empty list
// instead of ignoring the filter like every other optional filter on this RPC.
func TestPackageServer_GetPackageVersions_UnspecifiedStatusIsIgnored(t *testing.T) {
	svc := packageregistry.NewMockService(t)
	svc.On("GetPackageVersions", mock.Anything, mock.MatchedBy(func(input *packageregistry.GetPackageVersionsInput) bool {
		return input.PackageID == testPackageID && input.Status == nil
	})).Return(&db.PackageVersionsResult{PageInfo: emptyPageInfo()}, nil)

	status := pb.PackageVersionStatus_PACKAGE_VERSION_STATUS_UNSPECIFIED
	_, err := NewPackageServer(newPackageCatalog(svc, nil)).GetPackageVersions(packageTestContext(), &pb.GetPackageVersionsRequest{
		PackageId: gid.ToGlobalID(types.PackageModelType, testPackageID),
		Status:    &status,
	})
	require.NoError(t, err)
}

// TestPackageServer_GetPackageVersions_SortFieldMapping guards against the proto enum's string
// representation drifting out of sync with the db package's sort constants -- the two were briefly
// mismatched (VERSION_-prefixed proto values vs. unprefixed db constants) before PackageVersion moved
// into its own proto file, which silently dropped the requested sort order with no error.
func TestPackageServer_GetPackageVersions_SortFieldMapping(t *testing.T) {
	for protoValue, dbField := range map[pb.PackageVersionSortableField]db.PackageVersionSortableField{
		pb.PackageVersionSortableField_CREATED_AT_ASC:  db.PackageVersionSortableFieldCreatedAtAsc,
		pb.PackageVersionSortableField_CREATED_AT_DESC: db.PackageVersionSortableFieldCreatedAtDesc,
		pb.PackageVersionSortableField_UPDATED_AT_ASC:  db.PackageVersionSortableFieldUpdatedAtAsc,
		pb.PackageVersionSortableField_UPDATED_AT_DESC: db.PackageVersionSortableFieldUpdatedAtDesc,
	} {
		t.Run(protoValue.String(), func(t *testing.T) {
			svc := packageregistry.NewMockService(t)
			svc.On("GetPackageVersions", mock.Anything, mock.MatchedBy(func(input *packageregistry.GetPackageVersionsInput) bool {
				return input.Sort != nil && *input.Sort == dbField
			})).Return(&db.PackageVersionsResult{PageInfo: emptyPageInfo()}, nil)

			_, err := NewPackageServer(newPackageCatalog(svc, nil)).GetPackageVersions(packageTestContext(), &pb.GetPackageVersionsRequest{
				PackageId: gid.ToGlobalID(types.PackageModelType, testPackageID),
				Sort:      &protoValue,
			})
			require.NoError(t, err)
		})
	}
}

func TestPackageServer_CreatePackageVersion(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		svc := packageregistry.NewMockService(t)
		svc.On("CreatePackageVersion", mock.Anything, &packageregistry.CreatePackageVersionInput{
			PackageID:       testPackageID,
			SemanticVersion: "1.0.0",
			SHASum:          []byte{0xab, 0xcd},
		}).Return(&models.PackageVersion{Metadata: testMetadata(testPackageVersionID), SemanticVersion: "1.0.0"}, nil)

		_, err := NewPackageServer(newPackageCatalog(svc, nil)).CreatePackageVersion(packageTestContext(), &pb.CreatePackageVersionRequest{
			PackageId: gid.ToGlobalID(types.PackageModelType, testPackageID),
			Version:   "1.0.0",
			ShaSum:    "abcd",
		})
		require.NoError(t, err)
	})

	// Unlike the GraphQL createPackageVersion mutation (which calls hex.DecodeString without wrapping
	// the error, so a malformed sha_sum surfaces as a 500 -- a known gap, not fixed here), this gRPC
	// method copies CreateTerraformModuleVersion's pattern of wrapping the decode error as EInvalid.
	// It never reaches the package service with a malformed value.
	t.Run("malformed hex sha_sum is rejected before reaching the service", func(t *testing.T) {
		svc := packageregistry.NewMockService(t)

		_, err := NewPackageServer(newPackageCatalog(svc, nil)).CreatePackageVersion(packageTestContext(), &pb.CreatePackageVersionRequest{
			PackageId: gid.ToGlobalID(types.PackageModelType, testPackageID),
			Version:   "1.0.0",
			ShaSum:    "not-hex-zzzz",
		})
		require.Error(t, err)
		assert.Equal(t, errors.EInvalid, errors.ErrorCode(err))
	})

	t.Run("invalid semver is passed through from the service", func(t *testing.T) {
		svc := packageregistry.NewMockService(t)
		svc.On("CreatePackageVersion", mock.Anything, mock.Anything).
			Return(nil, errors.New("invalid semantic version", errors.WithErrorCode(errors.EInvalid)))

		_, err := NewPackageServer(newPackageCatalog(svc, nil)).CreatePackageVersion(packageTestContext(), &pb.CreatePackageVersionRequest{
			PackageId: gid.ToGlobalID(types.PackageModelType, testPackageID),
			Version:   "not-a-semver",
			ShaSum:    "ab",
		})
		require.Error(t, err)
		assert.Equal(t, errors.EInvalid, errors.ErrorCode(err))
	})
}

func TestPackageServer_DeletePackageVersion(t *testing.T) {
	version := &models.PackageVersion{Metadata: testMetadata(testPackageVersionID), PackageID: testPackageID}

	svc := packageregistry.NewMockService(t)
	svc.On("GetPackageVersionByID", mock.Anything, testPackageVersionID).Return(version, nil)
	svc.On("DeletePackageVersion", mock.Anything, version).Return(nil)

	_, err := NewPackageServer(newPackageCatalog(svc, nil)).DeletePackageVersion(packageTestContext(), &pb.DeletePackageVersionRequest{
		Id: gid.ToGlobalID(types.PackageVersionModelType, testPackageVersionID),
	})
	require.NoError(t, err)
}
