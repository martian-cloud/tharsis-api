package audit_test

import (
	"context"
	"strings"
	"testing"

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
	groupTestUserID      = "0193a1b2-0000-7000-8000-0000000000a1"
	groupTestRootID      = "0193a1b2-0000-7000-8000-0000000000a2"
	groupTestParentID    = "0193a1b2-0000-7000-8000-0000000000a3"
	groupTestGroupID     = "0193a1b2-0000-7000-8000-0000000000a4"
	groupTestNewParentID = "0193a1b2-0000-7000-8000-0000000000a5"
	groupTestMigrationID = "0193a1b2-0000-7000-8000-0000000000a6"
	groupTestLogID       = "0193a1b2-0000-7000-8000-0000000000a7"
)

// groupTestActivity is the activity event a test expects, with its payload as JSON ("" for none).
type groupTestActivity struct {
	action        models.ActivityEventAction
	targetType    models.ActivityEventTargetType
	targetID      string
	namespacePath string
	payload       string
}

type groupTestCase struct {
	input  *audit.CreateAuditEventInput
	expect *groupTestActivity
	name   string
	action audit.Action
	// namespace is the expected namespace path; empty for the system log.
	namespace string
	details   string
	targets   []audit.Target
}

// groupTestRun writes the test's input as a user and as the system, and checks the event and that only the user
// writes the activity event.
func groupTestRun(t *testing.T, test groupTestCase) {
	t.Helper()

	callers := map[string]auth.Caller{
		"user": auth.NewUserCaller(&models.User{Metadata: models.ResourceMetadata{ID: groupTestUserID}, Username: "jane"},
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
			assert.Equal(t, test.namespace, event.NamespacePathSnapshot)
			if test.namespace == "" {
				assert.Empty(t, event.RootGroupID)
			} else {
				assert.Equal(t, audittest.GroupID(strings.Split(test.namespace, "/")[0]), event.RootGroupID)
			}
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
			assert.Equal(t, test.expect.namespacePath, *activity.NamespacePath)
			assert.Equal(t, groupTestUserID, *activity.UserID)
			if test.expect.payload == "" {
				assert.Nil(t, activity.Payload)
			} else {
				assert.JSONEq(t, test.expect.payload, string(activity.Payload))
			}
		})
	}
}

func groupTestGroup(id, parentID, fullPath string) *models.Group {
	return &models.Group{
		Metadata: models.ResourceMetadata{ID: id},
		Name:     fullPath[strings.LastIndex(fullPath, "/")+1:],
		ParentID: parentID,
		FullPath: fullPath,
	}
}

func TestGroupConstructors(t *testing.T) {
	root := groupTestGroup(groupTestRootID, "", "acme")
	subgroup := groupTestGroup(groupTestGroupID, groupTestParentID, "acme/team/app")
	subgroupTarget := audit.Target{Type: trn.TypeGroup, ID: groupTestGroupID, Name: "app", GroupPath: "acme/team"}
	rootTarget := audit.Target{Type: trn.TypeGroup, ID: groupTestRootID, Name: "acme"}

	enabled, disabled := true, false
	visibility := models.OutputVisibilityDirectGroupOnly
	rootWithSettings := *root
	rootWithSettings.RunnerTags = []string{"linux"}
	rootWithSettings.EnableDriftDetection = &enabled
	rootWithSettings.EnableProviderMirror = &disabled
	rootWithSettings.OutputVisibility = &visibility
	rootWithSettings.DependencyLockFilePrecedence = new(models.DependencyLockFilePrecedenceWorkspaceFirst)

	updated := *subgroup
	updated.Description = "new"
	updated.RunnerTags = []string{}
	updated.EnableDriftDetection = &enabled
	updated.EnableProviderMirror = &disabled
	updated.OutputVisibility = &visibility
	updated.DependencyLockFilePrecedence = new(models.DependencyLockFilePrecedenceWorkspaceFirst)

	newParent := groupTestGroup(groupTestNewParentID, "", "globex")
	movedWithin := groupTestGroup(groupTestGroupID, groupTestNewParentID, "acme/other/app")
	movedOut := groupTestGroup(groupTestGroupID, groupTestNewParentID, "globex/app")
	promoted := groupTestGroup(groupTestGroupID, "", "app")

	tests := []groupTestCase{
		{
			name:      "group.create with inherited settings",
			input:     audit.GroupCreate(subgroup),
			action:    audit.ActionGroupCreate,
			namespace: "acme/team/app",
			targets:   []audit.Target{subgroupTarget},
			details: `{"runner_tags":null,"drift_detection_enabled":null,"provider_mirror_enabled":null,` +
				`"output_visibility":null,"dependency_lock_file_precedence":null}`,
			expect: &groupTestActivity{
				action: models.ActionCreate, targetType: models.TargetGroup, targetID: groupTestGroupID,
				namespacePath: "acme/team/app",
			},
		},
		{
			name:      "group.create root with its own settings",
			input:     audit.GroupCreate(&rootWithSettings),
			action:    audit.ActionGroupCreate,
			namespace: "acme",
			targets:   []audit.Target{rootTarget},
			details: `{"runner_tags":["linux"],"drift_detection_enabled":true,"provider_mirror_enabled":false,` +
				`"output_visibility":"direct_group_only","dependency_lock_file_precedence":"workspace_first"}`,
			expect: &groupTestActivity{
				action: models.ActionCreate, targetType: models.TargetGroup, targetID: groupTestRootID, namespacePath: "acme",
			},
		},
		{
			name:      "group.update with every field changed",
			input:     audit.GroupUpdate(subgroup, &updated),
			action:    audit.ActionGroupUpdate,
			namespace: "acme/team/app",
			targets:   []audit.Target{subgroupTarget},
			// An empty runner tag list is recorded, since it differs from an inherited one.
			details: `{"changed_fields":["description","runner_tags","drift_detection_enabled",` +
				`"provider_mirror_enabled","output_visibility","dependency_lock_file_precedence"],"runner_tags":[],` +
				`"drift_detection_enabled":true,"provider_mirror_enabled":false,"output_visibility":"direct_group_only",` +
				`"dependency_lock_file_precedence":"workspace_first"}`,
			expect: &groupTestActivity{
				action: models.ActionUpdate, targetType: models.TargetGroup, targetID: groupTestGroupID,
				namespacePath: "acme/team/app",
			},
		},
		{
			name:      "group.update with nothing changed",
			input:     audit.GroupUpdate(&updated, &updated),
			action:    audit.ActionGroupUpdate,
			namespace: "acme/team/app",
			targets:   []audit.Target{subgroupTarget},
			details: `{"changed_fields":[],"runner_tags":[],"drift_detection_enabled":true,` +
				`"provider_mirror_enabled":false,"output_visibility":"direct_group_only","dependency_lock_file_precedence":"workspace_first"}`,
			expect: &groupTestActivity{
				action: models.ActionUpdate, targetType: models.TargetGroup, targetID: groupTestGroupID,
				namespacePath: "acme/team/app",
			},
		},
		{
			name:      "group.delete of a subgroup is recorded on its parent",
			input:     audit.GroupDelete(subgroup, true, ""),
			action:    audit.ActionGroupDelete,
			namespace: "acme/team",
			targets:   []audit.Target{subgroupTarget},
			details:   `{"force":true}`,
			expect: &groupTestActivity{
				action: models.ActionDeleteChildResource, targetType: models.TargetGroup, targetID: groupTestParentID,
				namespacePath: "acme/team",
				payload:       `{"name":"app","id":"` + groupTestGroupID + `","type":"GROUP"}`,
			},
		},
		{
			name:    "group.delete of a root goes to the system log",
			input:   audit.GroupDelete(root, false, groupTestLogID),
			action:  audit.ActionGroupDelete,
			targets: []audit.Target{rootTarget},
			details: `{"closed_log_id":"` + groupTestLogID + `"}`,
		},
		{
			name:      "group.migrate",
			input:     audit.GroupMigrate(subgroup, movedWithin),
			action:    audit.ActionGroupMigrate,
			namespace: "acme/other/app",
			targets:   []audit.Target{{Type: trn.TypeGroup, ID: groupTestGroupID, Name: "app", GroupPath: "acme/other"}},
			details: `{"parent_path":"acme/other","parent_id":"` + groupTestNewParentID + `",` +
				`"previous":{"parent_path":"acme/team","parent_id":"` + groupTestParentID + `"}}`,
			expect: &groupTestActivity{
				action: models.ActionMigrate, targetType: models.TargetGroup, targetID: groupTestGroupID,
				namespacePath: "acme/other/app", payload: `{"previousGroupPath":"acme/team/app"}`,
			},
		},
		{
			name:      "group.migrated_out",
			input:     audit.GroupMigratedOut(subgroup, newParent, groupTestMigrationID),
			action:    audit.ActionGroupMigratedOut,
			namespace: "acme/team/app",
			targets:   []audit.Target{subgroupTarget},
			details: `{"migration_id":"` + groupTestMigrationID + `","parent_id":"` + groupTestNewParentID + `",` +
				`"parent_path":"globex","previous":{"parent_path":"acme/team","parent_id":"` + groupTestParentID + `"}}`,
		},
		{
			name:      "group.migrated_out of a root",
			input:     audit.GroupMigratedOut(root, newParent, groupTestMigrationID),
			action:    audit.ActionGroupMigratedOut,
			namespace: "acme",
			targets:   []audit.Target{rootTarget},
			details: `{"migration_id":"` + groupTestMigrationID + `","parent_id":"` + groupTestNewParentID + `",` +
				`"parent_path":"globex","previous":{}}`,
		},
		{
			name:      "group.migrated_out to become a root",
			input:     audit.GroupMigratedOut(subgroup, nil, groupTestMigrationID),
			action:    audit.ActionGroupMigratedOut,
			namespace: "acme/team/app",
			targets:   []audit.Target{subgroupTarget},
			details: `{"migration_id":"` + groupTestMigrationID + `",` +
				`"previous":{"parent_path":"acme/team","parent_id":"` + groupTestParentID + `"}}`,
		},
		{
			name:      "group.migrated_in",
			input:     audit.GroupMigratedIn(subgroup, movedOut, groupTestMigrationID),
			action:    audit.ActionGroupMigratedIn,
			namespace: "globex/app",
			targets:   []audit.Target{{Type: trn.TypeGroup, ID: groupTestGroupID, Name: "app", GroupPath: "globex"}},
			details: `{"migration_id":"` + groupTestMigrationID + `","parent_id":"` + groupTestNewParentID + `",` +
				`"parent_path":"globex","previous":{"parent_path":"acme/team","parent_id":"` + groupTestParentID + `"}}`,
			expect: &groupTestActivity{
				action: models.ActionMigrate, targetType: models.TargetGroup, targetID: groupTestGroupID,
				namespacePath: "globex/app", payload: `{"previousGroupPath":"acme/team/app"}`,
			},
		},
		{
			name:      "group.migrated_in of a subgroup that becomes a root",
			input:     audit.GroupMigratedIn(subgroup, promoted, groupTestMigrationID),
			action:    audit.ActionGroupMigratedIn,
			namespace: "app",
			targets:   []audit.Target{{Type: trn.TypeGroup, ID: groupTestGroupID, Name: "app"}},
			details: `{"migration_id":"` + groupTestMigrationID + `",` +
				`"previous":{"parent_path":"acme/team","parent_id":"` + groupTestParentID + `"}}`,
			expect: &groupTestActivity{
				action: models.ActionMigrate, targetType: models.TargetGroup, targetID: groupTestGroupID,
				namespacePath: "app", payload: `{"previousGroupPath":"acme/team/app"}`,
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			groupTestRun(t, test)
		})
	}
}
