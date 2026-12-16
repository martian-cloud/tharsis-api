package audit_test

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

const (
	workspaceTestWorkspaceID   = "0193a1b2-0000-7000-8000-0000000000b1"
	workspaceTestGroupID       = "0193a1b2-0000-7000-8000-0000000000b2"
	workspaceTestNewGroupID    = "0193a1b2-0000-7000-8000-0000000000b3"
	workspaceTestBindingID     = "0193a1b2-0000-7000-8000-0000000000b4"
	workspaceTestRoleID        = "0193a1b2-0000-7000-8000-0000000000b5"
	workspaceTestPrevRoleID    = "0193a1b2-0000-7000-8000-0000000000b6"
	workspaceTestStateID       = "0193a1b2-0000-7000-8000-0000000000b7"
	workspaceTestRunID         = "0193a1b2-0000-7000-8000-0000000000b8"
	workspaceTestConfigID      = "0193a1b2-0000-7000-8000-0000000000b9"
	workspaceTestPrevStateID   = "0193a1b2-0000-7000-8000-0000000000bb"
	workspaceTestLineage       = "5f1c1a2e-7d3b-4f6a-9c2e-8b1d0e4f3a21"
	workspaceTestMaxJobMinutes = int32(60)
)

func TestWorkspaceConstructors(t *testing.T) {
	duration, longer := workspaceTestMaxJobMinutes, workspaceTestMaxJobMinutes*2
	enabled := true
	visibility := models.OutputVisibilityDirectGroupOnly

	workspace := &models.Workspace{
		Metadata:       models.ResourceMetadata{ID: workspaceTestWorkspaceID},
		Name:           "ws",
		FullPath:       "acme/team/ws",
		GroupID:        workspaceTestGroupID,
		MaxJobDuration: &duration,
		Labels:         map[string]string{"env": "prod", "team": "payments"},
	}
	target := audit.Target{Type: trn.TypeWorkspace, ID: workspaceTestWorkspaceID, Name: "ws", GroupPath: "acme/team"}

	updated := *workspace
	updated.Description = "new"
	updated.MaxJobDuration = &longer
	updated.TerraformVersion = "1.9.0"
	updated.PreventDestroyPlan = true
	updated.RunnerTags = []string{"a"}
	updated.EnableDriftDetection = &enabled
	updated.EnableProviderMirror = &enabled
	updated.OutputVisibility = &visibility
	updated.DependencyLockFilePrecedence = new(models.DependencyLockFilePrecedenceWorkspaceFirst)
	updated.Labels = map[string]string{"env": "staging", "tier": "gold"}
	changes := &models.LabelChangePayload{
		Added:   map[string]string{"tier": "gold"},
		Updated: map[string]string{"env": "staging"},
		Removed: []string{"team"},
	}

	oldParent := &models.Group{Metadata: models.ResourceMetadata{ID: workspaceTestGroupID}, FullPath: "acme/team"}
	newParent := &models.Group{Metadata: models.ResourceMetadata{ID: workspaceTestNewGroupID}, FullPath: "globex"}
	migrated := *workspace
	migrated.FullPath = "globex/ws"
	migrated.GroupID = workspaceTestNewGroupID
	migratedTarget := audit.Target{Type: trn.TypeWorkspace, ID: workspaceTestWorkspaceID, Name: "ws", GroupPath: "globex"}

	binding := &models.WorkspaceRoleBinding{
		Metadata:    models.ResourceMetadata{ID: workspaceTestBindingID},
		WorkspaceID: workspaceTestWorkspaceID,
		RoleID:      workspaceTestRoleID,
	}
	role := &models.Role{Metadata: models.ResourceMetadata{ID: workspaceTestRoleID}, Name: "deployer"}
	bindingTargets := []audit.Target{
		{Type: trn.TypeWorkspaceRoleBinding, ID: workspaceTestBindingID},
		{Type: trn.TypeRole, ID: workspaceTestRoleID, Name: "deployer"},
	}

	runID := workspaceTestRunID
	configSHA256 := sha256.Sum256([]byte("configuration"))
	stateSHA256 := sha256.Sum256([]byte("state"))
	stateContent := audit.StateContent{SHA256: stateSHA256[:], Size: 512, Serial: 7, Lineage: workspaceTestLineage}

	tests := []groupTestCase{
		{
			name:      "workspace.create",
			input:     audit.WorkspaceCreate(workspace),
			action:    audit.ActionWorkspaceCreate,
			namespace: "acme/team/ws",
			targets:   []audit.Target{target},
			details: `{"labels":{"env":"prod","team":"payments"},"max_job_duration_minutes":60,"prevent_destroy_plan":false,` +
				`"runner_tags":null,"drift_detection_enabled":null,"provider_mirror_enabled":null,"output_visibility":null,` +
				`"dependency_lock_file_precedence":null}`,
			expect: &groupTestActivity{
				action: models.ActionCreate, targetType: models.TargetWorkspace, targetID: workspaceTestWorkspaceID,
				namespacePath: "acme/team/ws", payload: `{"labels":{"env":"prod","team":"payments"}}`,
			},
		},
		{
			name:      "workspace.update with every field and labels changed",
			input:     audit.WorkspaceUpdate(workspace, &updated, changes),
			action:    audit.ActionWorkspaceUpdate,
			namespace: "acme/team/ws",
			targets:   []audit.Target{target},
			details: `{"changed_fields":["description","max_job_duration_minutes","terraform_version","prevent_destroy_plan",` +
				`"runner_tags","drift_detection_enabled","provider_mirror_enabled","output_visibility",` +
				`"dependency_lock_file_precedence","labels"],` +
				`"label_changes":{"added":{"tier":"gold"},"updated":{"env":"staging"},"removed":["team"]},` +
				`"terraform_version":"1.9.0","max_job_duration_minutes":120,"prevent_destroy_plan":true,"runner_tags":["a"],` +
				`"drift_detection_enabled":true,"provider_mirror_enabled":true,"output_visibility":"direct_group_only",` +
				`"dependency_lock_file_precedence":"workspace_first"}`,
			expect: &groupTestActivity{
				action: models.ActionUpdate, targetType: models.TargetWorkspace, targetID: workspaceTestWorkspaceID,
				namespacePath: "acme/team/ws",
				payload:       `{"labelChanges":{"added":{"tier":"gold"},"updated":{"env":"staging"},"removed":["team"]}}`,
			},
		},
		{
			name:      "workspace.update without label changes has no activity payload",
			input:     audit.WorkspaceUpdate(workspace, workspace, &models.LabelChangePayload{}),
			action:    audit.ActionWorkspaceUpdate,
			namespace: "acme/team/ws",
			targets:   []audit.Target{target},
			details: `{"changed_fields":[],"max_job_duration_minutes":60,"prevent_destroy_plan":false,` +
				`"runner_tags":null,"drift_detection_enabled":null,"provider_mirror_enabled":null,"output_visibility":null,` +
				`"dependency_lock_file_precedence":null}`,
			expect: &groupTestActivity{
				action: models.ActionUpdate, targetType: models.TargetWorkspace, targetID: workspaceTestWorkspaceID,
				namespacePath: "acme/team/ws",
			},
		},
		{
			name:      "workspace.delete is recorded on the parent group",
			input:     audit.WorkspaceDelete(workspace, true),
			action:    audit.ActionWorkspaceDelete,
			namespace: "acme/team",
			targets:   []audit.Target{target},
			details:   `{"force":true}`,
			expect: &groupTestActivity{
				action: models.ActionDeleteChildResource, targetType: models.TargetGroup, targetID: workspaceTestGroupID,
				namespacePath: "acme/team",
				payload:       `{"name":"ws","id":"` + workspaceTestWorkspaceID + `","type":"WORKSPACE"}`,
			},
		},
		{
			name:      "workspace.migrate",
			input:     audit.WorkspaceMigrate(&migrated, oldParent),
			action:    audit.ActionWorkspaceMigrate,
			namespace: "globex/ws",
			targets:   []audit.Target{migratedTarget},
			details: `{"parent_path":"globex","parent_id":"` + workspaceTestNewGroupID + `",` +
				`"previous":{"parent_path":"acme/team","parent_id":"` + workspaceTestGroupID + `"}}`,
			expect: &groupTestActivity{
				action: models.ActionMigrate, targetType: models.TargetWorkspace, targetID: workspaceTestWorkspaceID,
				namespacePath: "globex/ws", payload: `{"previousGroupPath":"acme/team"}`,
			},
		},
		{
			name:      "workspace.migrate in the source tenant",
			input:     audit.WorkspaceMigrateSource(workspace, newParent),
			action:    audit.ActionWorkspaceMigrate,
			namespace: "acme/team",
			targets:   []audit.Target{target},
			details: `{"parent_path":"globex","parent_id":"` + workspaceTestNewGroupID + `",` +
				`"previous":{"parent_path":"acme/team","parent_id":"` + workspaceTestGroupID + `"}}`,
		},
		{
			name:      "workspace.lock",
			input:     audit.WorkspaceLock(workspace),
			action:    audit.ActionWorkspaceLock,
			namespace: "acme/team/ws",
			targets:   []audit.Target{target},
			details:   `{}`,
			expect: &groupTestActivity{
				action: models.ActionLock, targetType: models.TargetWorkspace, targetID: workspaceTestWorkspaceID,
				namespacePath: "acme/team/ws",
			},
		},
		{
			name:      "workspace.dependency_lock_file_delete",
			input:     audit.WorkspaceDependencyLockFileDelete(workspace),
			action:    audit.ActionWorkspaceDependencyLockFileDelete,
			namespace: "acme/team/ws",
			targets:   []audit.Target{target},
			details:   `{}`,
		},
		{
			name:      "workspace.unlock",
			input:     audit.WorkspaceUnlock(workspace),
			action:    audit.ActionWorkspaceUnlock,
			namespace: "acme/team/ws",
			targets:   []audit.Target{target},
			details:   `{}`,
			expect: &groupTestActivity{
				action: models.ActionUnlock, targetType: models.TargetWorkspace, targetID: workspaceTestWorkspaceID,
				namespacePath: "acme/team/ws",
			},
		},
		{
			name:      "workspace_role_binding.create has its feed item on the parent group",
			input:     audit.WorkspaceRoleBindingCreate(workspace, binding, role),
			action:    audit.ActionWorkspaceRoleBindingCreate,
			namespace: "acme/team/ws",
			targets:   bindingTargets,
			details:   `{"role_id":"` + workspaceTestRoleID + `"}`,
			expect: &groupTestActivity{
				action: models.ActionCreate, targetType: models.TargetWorkspaceRoleBinding, targetID: workspaceTestBindingID,
				namespacePath: "acme/team", payload: `{"newRoleId":"` + workspaceTestRoleID + `"}`,
			},
		},
		{
			name:      "workspace_role_binding.update",
			input:     audit.WorkspaceRoleBindingUpdate(workspace, binding, role, workspaceTestPrevRoleID),
			action:    audit.ActionWorkspaceRoleBindingUpdate,
			namespace: "acme/team/ws",
			targets:   bindingTargets,
			details:   `{"role_id":"` + workspaceTestRoleID + `","previous":{"role_id":"` + workspaceTestPrevRoleID + `"}}`,
			expect: &groupTestActivity{
				action: models.ActionUpdate, targetType: models.TargetWorkspaceRoleBinding, targetID: workspaceTestBindingID,
				namespacePath: "acme/team",
				payload:       `{"previousRoleId":"` + workspaceTestPrevRoleID + `","newRoleId":"` + workspaceTestRoleID + `"}`,
			},
		},
		{
			name:      "workspace_role_binding.delete names the revoked role",
			input:     audit.WorkspaceRoleBindingDelete(workspace, binding, role),
			action:    audit.ActionWorkspaceRoleBindingDelete,
			namespace: "acme/team/ws",
			targets:   bindingTargets,
			details:   `{"role_id":"` + workspaceTestRoleID + `"}`,
			expect: &groupTestActivity{
				action: models.ActionDeleteChildResource, targetType: models.TargetWorkspace, targetID: workspaceTestWorkspaceID,
				namespacePath: "acme/team/ws",
				payload:       `{"name":"deployer","id":"` + workspaceTestBindingID + `","type":"WORKSPACE_ROLE_BINDING"}`,
			},
		},
		{
			name:      "workspace_role_binding.delete of a deleted role names it by ID",
			input:     audit.WorkspaceRoleBindingDelete(workspace, binding, nil),
			action:    audit.ActionWorkspaceRoleBindingDelete,
			namespace: "acme/team/ws",
			targets: []audit.Target{
				{Type: trn.TypeWorkspaceRoleBinding, ID: workspaceTestBindingID},
				{Type: trn.TypeRole, ID: workspaceTestRoleID},
			},
			details: `{"role_id":"` + workspaceTestRoleID + `"}`,
			expect: &groupTestActivity{
				action: models.ActionDeleteChildResource, targetType: models.TargetWorkspace, targetID: workspaceTestWorkspaceID,
				namespacePath: "acme/team/ws",
				payload:       `{"name":"` + workspaceTestRoleID + `","id":"` + workspaceTestBindingID + `","type":"WORKSPACE_ROLE_BINDING"}`,
			},
		},
		{
			name: "state_version.create by a run",
			input: audit.StateVersionCreate(workspace, &models.StateVersion{Metadata: models.ResourceMetadata{ID: workspaceTestStateID}, RunID: &runID},
				workspaceTestPrevStateID, stateContent),
			action:    audit.ActionStateVersionCreate,
			namespace: "acme/team/ws",
			targets: []audit.Target{
				{Type: trn.TypeStateVersion, ID: workspaceTestStateID},
				{Type: trn.TypeRun, ID: workspaceTestRunID},
			},
			details: `{"run_id":"` + workspaceTestRunID + `","sha256":"` + hex.EncodeToString(stateSHA256[:]) + `",` +
				`"size_bytes":512,"serial":7,"lineage":"` + workspaceTestLineage + `",` +
				`"previous_state_version_id":"` + workspaceTestPrevStateID + `"}`,
			expect: &groupTestActivity{
				action: models.ActionCreate, targetType: models.TargetStateVersion, targetID: workspaceTestStateID,
				namespacePath: "acme/team/ws",
			},
		},
		{
			// The first state of a workspace has no previous version, and a lineage that isn't an ID is left out.
			name: "state_version.create by the first upload",
			input: audit.StateVersionCreate(workspace, &models.StateVersion{Metadata: models.ResourceMetadata{ID: workspaceTestStateID}}, "",
				audit.StateContent{SHA256: stateSHA256[:], Size: 512, Lineage: "not a lineage"}),
			action:    audit.ActionStateVersionCreate,
			namespace: "acme/team/ws",
			targets:   []audit.Target{{Type: trn.TypeStateVersion, ID: workspaceTestStateID}},
			details:   `{"sha256":"` + hex.EncodeToString(stateSHA256[:]) + `","size_bytes":512,"serial":0}`,
			expect: &groupTestActivity{
				action: models.ActionCreate, targetType: models.TargetStateVersion, targetID: workspaceTestStateID,
				namespacePath: "acme/team/ws",
			},
		},
		{
			name: "configuration_version.upload",
			input: audit.ConfigurationVersionUpload(&models.ConfigurationVersion{Metadata: models.ResourceMetadata{ID: workspaceTestConfigID}},
				"acme/team/ws", configSHA256[:], 48211),
			action:    audit.ActionConfigurationVersionUpload,
			namespace: "acme/team/ws",
			targets:   []audit.Target{{Type: trn.TypeConfigurationVersion, ID: workspaceTestConfigID}},
			details:   `{"sha256":"b7d64a9221007dfd5390f7df6cd5b8f3ea4f82faa1237141e35ebf161f5511a1","size_bytes":48211}`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			groupTestRun(t, test)
		})
	}
}
