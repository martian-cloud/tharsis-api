package audit_test

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/aws/smithy-go/ptr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit/audittest"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

const (
	packageTestUserID    = "0193a1b2-0000-7000-8000-0000000003a1"
	packageTestGroupID   = "0193a1b2-0000-7000-8000-0000000003a2"
	packageTestPackageID = "0193a1b2-0000-7000-8000-0000000003a3"
	packageTestVersionID = "0193a1b2-0000-7000-8000-0000000003a4"
)

// packageTestActivity is the activity event a test expects, with its payload as JSON ("" for none).
type packageTestActivity struct {
	action     models.ActivityEventAction
	targetType models.ActivityEventTargetType
	targetID   string
	payload    string
}

type packageTestCase struct {
	input   *audit.CreateAuditEventInput
	expect  *packageTestActivity
	name    string
	action  audit.Action
	details string
	targets []audit.Target
}

// packageTestRun writes the test's input as a user and as the system, and checks the event and that only the user
// writes the activity event. Every event is in the acme/team group.
func packageTestRun(t *testing.T, test packageTestCase) {
	t.Helper()

	callers := map[string]auth.Caller{
		"user": auth.NewUserCaller(&models.User{Metadata: models.ResourceMetadata{ID: packageTestUserID}, Username: "jane"},
			nil, nil, nil, nil),
		"system": &auth.SystemCaller{},
	}

	for callerName, caller := range callers {
		t.Run(callerName, func(t *testing.T) {
			dbClient := db.Client{}
			recorder := audittest.Stub(t, &dbClient)

			require.NoError(t, audit.CreateAuditEvent(auth.WithCaller(context.Background(), caller), &dbClient, test.input))

			require.Equal(t, []audit.Action{test.action}, recorder.Actions())
			event := recorder.Event(test.action)
			assert.Equal(t, "acme/team", event.NamespacePathSnapshot)
			assert.Equal(t, audittest.GroupID("acme"), event.RootGroupID)
			assert.Equal(t, test.targets, event.Targets)
			assert.JSONEq(t, test.details, string(event.Details))

			activityEvents := recorder.ActivityEvents()
			if test.expect == nil || callerName == "system" {
				assert.Empty(t, activityEvents)
				return
			}

			require.Len(t, activityEvents, 1)
			activity := activityEvents[0]
			assert.Equal(t, test.expect.action, activity.Action)
			assert.Equal(t, test.expect.targetType, activity.TargetType)
			assert.Equal(t, test.expect.targetID, activity.TargetID)
			require.NotNil(t, activity.NamespacePath)
			assert.Equal(t, "acme/team", *activity.NamespacePath)
			assert.Equal(t, packageTestUserID, *activity.UserID)
			if test.expect.payload == "" {
				assert.Nil(t, activity.Payload)
			} else {
				assert.JSONEq(t, test.expect.payload, string(activity.Payload))
			}
		})
	}
}

func TestPackageConstructors(t *testing.T) {
	pkg := &models.Package{
		Metadata:   models.ResourceMetadata{ID: packageTestPackageID, TRN: trn.TypePackage.Build("acme/team/policies")},
		Name:       "policies",
		GroupID:    packageTestGroupID,
		Kind:       models.PackageKindOPAPolicy,
		Visibility: models.PackageVisibilityPrivate,
	}
	globalPkg := *pkg
	globalPkg.Visibility = models.PackageVisibilityGlobal

	updated := *pkg
	updated.Description = ptr.String("new")
	updated.Visibility = models.PackageVisibilityRootGroup
	updated.AllowMutableVersions = true

	version := &models.PackageVersion{
		Metadata:        models.ResourceMetadata{ID: packageTestVersionID},
		PackageID:       packageTestPackageID,
		SemanticVersion: "2.0.0",
		SHASum:          bytes.Repeat([]byte{0xab}, 32),
		Size:            2048,
	}
	newSHA256, oldSHA256 := strings.Repeat("ab", 32), strings.Repeat("cd", 32)
	// A declared checksum that isn't SHA-256 is left out.
	malformedVersion := *version
	malformedVersion.SHASum = []byte{0xab}

	packageTarget := audit.Target{Type: trn.TypePackage, ID: packageTestPackageID, Name: "policies", GroupPath: "acme/team"}
	versionTarget := audit.Target{Type: trn.TypePackageVersion, ID: packageTestVersionID, Name: "2.0.0", GroupPath: "acme/team"}

	tests := []packageTestCase{
		{
			name:    "package.create private",
			input:   audit.PackageCreate(pkg, "acme/team"),
			action:  audit.ActionPackageCreate,
			targets: []audit.Target{packageTarget},
			details: `{"private":true}`,
			expect: &packageTestActivity{
				action: models.ActionCreate, targetType: models.TargetPackage, targetID: packageTestPackageID,
			},
		},
		{
			name:    "package.create global",
			input:   audit.PackageCreate(&globalPkg, "acme/team"),
			action:  audit.ActionPackageCreate,
			targets: []audit.Target{packageTarget},
			details: `{}`,
			expect: &packageTestActivity{
				action: models.ActionCreate, targetType: models.TargetPackage, targetID: packageTestPackageID,
			},
		},
		{
			name:    "package.update",
			input:   audit.PackageUpdate(pkg, &updated),
			action:  audit.ActionPackageUpdate,
			targets: []audit.Target{packageTarget},
			details: `{"changed_fields":["description","visibility","allow_mutable_versions"],"private":false,"allow_mutable_versions":true}`,
			expect: &packageTestActivity{
				action: models.ActionUpdate, targetType: models.TargetPackage, targetID: packageTestPackageID,
			},
		},
		{
			name:    "package.delete",
			input:   audit.PackageDelete(pkg),
			action:  audit.ActionPackageDelete,
			targets: []audit.Target{packageTarget},
			details: `{}`,
			expect: &packageTestActivity{
				action: models.ActionDeleteChildResource, targetType: models.TargetGroup, targetID: packageTestGroupID,
				payload: `{"name":"policies","id":"` + packageTestPackageID + `","type":"PACKAGE"}`,
			},
		},
		{
			name:    "package_version.create",
			input:   audit.PackageVersionCreate(version, pkg),
			action:  audit.ActionPackageVersionCreate,
			targets: []audit.Target{versionTarget, packageTarget},
			details: `{"version":"2.0.0","sha256":"` + newSHA256 + `"}`,
			expect: &packageTestActivity{
				action: models.ActionCreate, targetType: models.TargetPackageVersion, targetID: packageTestVersionID,
			},
		},
		{
			name:    "package_version.create with a malformed checksum",
			input:   audit.PackageVersionCreate(&malformedVersion, pkg),
			action:  audit.ActionPackageVersionCreate,
			targets: []audit.Target{versionTarget, packageTarget},
			details: `{"version":"2.0.0"}`,
			expect: &packageTestActivity{
				action: models.ActionCreate, targetType: models.TargetPackageVersion, targetID: packageTestVersionID,
			},
		},
		{
			name:    "package_version.update",
			input:   audit.PackageVersionUpdate(version, pkg, bytes.Repeat([]byte{0xcd}, 32), 1024),
			action:  audit.ActionPackageVersionUpdate,
			targets: []audit.Target{versionTarget, packageTarget},
			details: `{"sha256":"` + newSHA256 + `","size_bytes":2048,"previous":{"sha256":"` + oldSHA256 + `","size_bytes":1024}}`,
			expect: &packageTestActivity{
				action: models.ActionUpdate, targetType: models.TargetPackageVersion, targetID: packageTestVersionID,
			},
		},
		{
			name:    "package_version.delete",
			input:   audit.PackageVersionDelete(version, pkg),
			action:  audit.ActionPackageVersionDelete,
			targets: []audit.Target{versionTarget, packageTarget},
			details: `{"version":"2.0.0","sha256":"` + newSHA256 + `"}`,
			expect: &packageTestActivity{
				action: models.ActionDeleteChildResource, targetType: models.TargetGroup, targetID: packageTestGroupID,
				payload: `{"name":"2.0.0","id":"` + packageTestVersionID + `","type":"PACKAGE_VERSION"}`,
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			packageTestRun(t, test)
		})
	}
}
