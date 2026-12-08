package audit

import (
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

// PackageCreate records a package being created in the group at groupPath. A package is private when only its
// group and subgroups can see it.
func PackageCreate(pkg *models.Package, groupPath string) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:        ActionPackageCreate,
		namespacePath: groupPath,
		targets:       []Target{packageTarget(pkg, groupPath)},
		details: &RegistryResourceDetails{
			Private:              pkg.Visibility == models.PackageVisibilityPrivate,
			AllowMutableVersions: pkg.AllowMutableVersions,
		},
		activity: &activityEvent{
			action:     models.ActionCreate,
			targetType: models.TargetPackage,
			targetID:   pkg.Metadata.ID,
		},
	}
}

// PackageUpdate records an update to a package, naming the fields that changed from previous.
func PackageUpdate(previous, updated *models.Package) *CreateAuditEventInput {
	var changed []string
	if !packageDescriptionEqual(previous.Description, updated.Description) {
		changed = append(changed, "description")
	}
	if previous.Visibility != updated.Visibility {
		changed = append(changed, "visibility")
	}
	if previous.AllowMutableVersions != updated.AllowMutableVersions {
		changed = append(changed, "allow_mutable_versions")
	}

	groupPath := updated.GetGroupPath()
	return &CreateAuditEventInput{
		action:        ActionPackageUpdate,
		namespacePath: groupPath,
		targets:       []Target{packageTarget(updated, groupPath)},
		details: &RegistryResourceUpdateDetails{
			ChangedFields:        nonNilFields(changed),
			Private:              updated.Visibility == models.PackageVisibilityPrivate,
			AllowMutableVersions: &updated.AllowMutableVersions,
		},
		activity: &activityEvent{
			action:     models.ActionUpdate,
			targetType: models.TargetPackage,
			targetID:   updated.Metadata.ID,
		},
	}
}

// PackageDelete records a package, and with it its versions, being deleted.
func PackageDelete(pkg *models.Package) *CreateAuditEventInput {
	groupPath := pkg.GetGroupPath()
	return &CreateAuditEventInput{
		action:        ActionPackageDelete,
		namespacePath: groupPath,
		targets:       []Target{packageTarget(pkg, groupPath)},
		details:       &DeleteDetails{},
		activity: deleteChildActivity(models.TargetGroup, pkg.GroupID,
			models.TargetPackage, pkg.Metadata.ID, pkg.Name),
	}
}

// PackageVersionCreate records a version being created for pkg.
func PackageVersionCreate(version *models.PackageVersion, pkg *models.Package) *CreateAuditEventInput {
	groupPath := pkg.GetGroupPath()
	return &CreateAuditEventInput{
		action:        ActionPackageVersionCreate,
		namespacePath: groupPath,
		targets: []Target{
			packageVersionTarget(version, groupPath),
			packageTarget(pkg, groupPath),
		},
		details: packageVersionDetails(version),
		activity: &activityEvent{
			action:     models.ActionCreate,
			targetType: models.TargetPackageVersion,
			targetID:   version.Metadata.ID,
		},
	}
}

// PackageVersionUpdate records a re-upload that replaced a version of pkg's content in place. previousSHA256
// and previousSize are the version's checksum and size before it; version holds the new ones.
func PackageVersionUpdate(
	version *models.PackageVersion,
	pkg *models.Package,
	previousSHA256 []byte,
	previousSize int,
) *CreateAuditEventInput {
	groupPath := pkg.GetGroupPath()
	return &CreateAuditEventInput{
		action:        ActionPackageVersionUpdate,
		namespacePath: groupPath,
		targets:       []Target{packageVersionTarget(version, groupPath), packageTarget(pkg, groupPath)},
		details:       packageVersionUpdateDetails(version, previousSHA256, previousSize),
		activity: &activityEvent{
			action:     models.ActionUpdate,
			targetType: models.TargetPackageVersion,
			targetID:   version.Metadata.ID,
		},
	}
}

// PackageVersionDelete records a version of pkg being deleted.
func PackageVersionDelete(version *models.PackageVersion, pkg *models.Package) *CreateAuditEventInput {
	groupPath := pkg.GetGroupPath()
	return &CreateAuditEventInput{
		action:        ActionPackageVersionDelete,
		namespacePath: groupPath,
		targets:       []Target{packageVersionTarget(version, groupPath), packageTarget(pkg, groupPath)},
		details:       packageVersionDetails(version),
		activity: deleteChildActivity(models.TargetGroup, pkg.GroupID,
			models.TargetPackageVersion, version.Metadata.ID, version.SemanticVersion),
	}
}

func packageVersionDetails(version *models.PackageVersion) *VersionDetails {
	return &VersionDetails{Version: version.SemanticVersion, SHA256: sha256Hex(version.SHASum)}
}

// packageVersionUpdateDetails returns a re-upload's details, leaving out a previous checksum or size that isn't
// known.
func packageVersionUpdateDetails(version *models.PackageVersion, previousSHA256 []byte, previousSize int) *PackageVersionUpdateDetails {
	details := &PackageVersionUpdateDetails{SHA256: sha256Hex(version.SHASum), SizeBytes: version.Size}
	previous := PackageVersionUpdatePrevious{SHA256: sha256Hex(previousSHA256), SizeBytes: previousSize}
	if previous != (PackageVersionUpdatePrevious{}) {
		details.Previous = &previous
	}
	return details
}

func packageTarget(pkg *models.Package, groupPath string) Target {
	return Target{Type: trn.TypePackage, ID: pkg.Metadata.ID, Name: pkg.Name, GroupPath: groupPath}
}

func packageVersionTarget(version *models.PackageVersion, groupPath string) Target {
	return Target{Type: trn.TypePackageVersion, ID: version.Metadata.ID, Name: version.SemanticVersion, GroupPath: groupPath}
}

// packageDescriptionEqual reports whether two optional descriptions are equal, nil meaning none.
func packageDescriptionEqual(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}
