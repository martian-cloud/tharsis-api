package jobexecutor

import (
	"maps"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	pb "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/protos/gen"
)

func TestRemoveStateFiles(t *testing.T) {
	tests := []struct {
		name          string
		existingFiles []string
		expectError   bool
	}{
		{
			name:          "removes both state files when they exist",
			existingFiles: []string{"terraform.tfstate", "terraform.tfstate.backup"},
		},
		{
			name:          "removes only primary state file when backup does not exist",
			existingFiles: []string{"terraform.tfstate"},
		},
		{
			name:          "removes only backup state file when primary does not exist",
			existingFiles: []string{"terraform.tfstate.backup"},
		},
		{
			name:          "succeeds when no state files exist",
			existingFiles: []string{},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			workspaceDir := t.TempDir()

			// Create the existing files
			for _, f := range test.existingFiles {
				err := os.WriteFile(filepath.Join(workspaceDir, f), []byte("{}"), 0o600)
				require.NoError(t, err)
			}

			tw := &terraformWorkspace{workspaceDir: workspaceDir}

			err := tw.removeStateFiles()

			if test.expectError {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)
				// Verify state files are gone
				_, err = os.Stat(filepath.Join(workspaceDir, "terraform.tfstate"))
				assert.True(t, os.IsNotExist(err))
				_, err = os.Stat(filepath.Join(workspaceDir, "terraform.tfstate.backup"))
				assert.True(t, os.IsNotExist(err))
			}
		})
	}
}

func TestRemoveStateFiles_FailsWhenCannotDelete(t *testing.T) {
	// Skip when running as root since root can delete files regardless of directory permissions
	if u, err := user.Current(); err == nil && u.Uid == "0" {
		t.Skip("skipping test when running as root")
	}

	workspaceDir := t.TempDir()

	// Create state file
	stateFile := filepath.Join(workspaceDir, "terraform.tfstate")
	require.NoError(t, os.WriteFile(stateFile, []byte("{}"), 0o600))

	// Make directory read-only so file can't be deleted
	require.NoError(t, os.Chmod(workspaceDir, 0o555))
	defer os.Chmod(workspaceDir, 0o755) // restore so cleanup works

	tw := &terraformWorkspace{workspaceDir: workspaceDir}
	err := tw.removeStateFiles()

	assert.Error(t, err)
	assert.Contains(t, err.Error(), "failed to remove state file")
}

func TestSetBuiltInEnvVars(t *testing.T) {
	tests := []struct {
		name string
		// existingEnv is what init has already placed in fullEnv before the built-ins are set, which
		// is where a user's own environment variables arrive from.
		existingEnv map[string]string
		memLimit    string
		// variables only need a key and category; the precedence check consults nothing else.
		variables []*pb.RunVariable
		want      map[string]string
	}{
		{
			name:     "forwards GOMEMLIMIT when set on the executor",
			memLimit: "900B",
			want: map[string]string{
				"THARSIS_GROUP_PATH":       "group",
				"THARSIS_RUN_ID":           "run-gid",
				"THARSIS_WORKSPACE_ID":     "ws-gid",
				"THARSIS_WORKSPACE_NAME":   "ws",
				"THARSIS_WORKSPACE_PATH":   "group/ws",
				"THARSIS_ENDPOINT":         "https://api.example.com",
				"GOMEMLIMIT":               "900B",
				"TF_TOKEN_api_example_com": "token",
			},
		},
		{
			name: "omits GOMEMLIMIT when the executor has none",
			want: map[string]string{
				"THARSIS_GROUP_PATH":       "group",
				"THARSIS_RUN_ID":           "run-gid",
				"THARSIS_WORKSPACE_ID":     "ws-gid",
				"THARSIS_WORKSPACE_NAME":   "ws",
				"THARSIS_WORKSPACE_PATH":   "group/ws",
				"THARSIS_ENDPOINT":         "https://api.example.com",
				"TF_TOKEN_api_example_com": "token",
			},
		},
		{
			name:        "user environment variables take precedence over the built-ins",
			existingEnv: map[string]string{"THARSIS_GROUP_PATH": "user/group", "THARSIS_WORKSPACE_ID": "user-ws-id"},
			variables: []*pb.RunVariable{
				{Key: "THARSIS_GROUP_PATH", Category: pb.VariableCategory_environment.String()},
				{Key: "THARSIS_WORKSPACE_ID", Category: pb.VariableCategory_environment.String()},
			},
			want: map[string]string{
				"THARSIS_GROUP_PATH":       "user/group",
				"THARSIS_RUN_ID":           "run-gid",
				"THARSIS_WORKSPACE_ID":     "user-ws-id",
				"THARSIS_WORKSPACE_NAME":   "ws",
				"THARSIS_WORKSPACE_PATH":   "group/ws",
				"THARSIS_ENDPOINT":         "https://api.example.com",
				"TF_TOKEN_api_example_com": "token",
			},
		},
		{
			name:        "user environment variable cannot override the endpoint",
			existingEnv: map[string]string{"THARSIS_ENDPOINT": "https://example.invalid"},
			variables: []*pb.RunVariable{
				{Key: "THARSIS_ENDPOINT", Category: pb.VariableCategory_environment.String()},
			},
			want: map[string]string{
				"THARSIS_GROUP_PATH":       "group",
				"THARSIS_RUN_ID":           "run-gid",
				"THARSIS_WORKSPACE_ID":     "ws-gid",
				"THARSIS_WORKSPACE_NAME":   "ws",
				"THARSIS_WORKSPACE_PATH":   "group/ws",
				"THARSIS_ENDPOINT":         "https://api.example.com",
				"TF_TOKEN_api_example_com": "token",
			},
		},
		{
			name: "terraform variable of the same key does not block the environment variable",
			variables: []*pb.RunVariable{
				{Key: "THARSIS_RUN_ID", Category: pb.VariableCategory_terraform.String()},
			},
			want: map[string]string{
				"THARSIS_GROUP_PATH":       "group",
				"THARSIS_RUN_ID":           "run-gid",
				"THARSIS_WORKSPACE_ID":     "ws-gid",
				"THARSIS_WORKSPACE_NAME":   "ws",
				"THARSIS_WORKSPACE_PATH":   "group/ws",
				"THARSIS_ENDPOINT":         "https://api.example.com",
				"TF_TOKEN_api_example_com": "token",
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("GOMEMLIMIT", test.memLimit)

			fullEnv := map[string]string{}
			maps.Copy(fullEnv, test.existingEnv)

			workspace := &terraformWorkspace{
				fullEnv: fullEnv,
				jobCfg:  &JobConfig{APIEndpoint: "https://api.example.com", JobToken: "token"},
				workspace: &pb.Workspace{
					Metadata: &pb.ResourceMetadata{Id: "ws-gid"},
					FullPath: "group/ws",
					Name:     "ws",
				},
				run:       &pb.Run{Metadata: &pb.ResourceMetadata{Id: "run-gid"}},
				variables: test.variables,
				jobLogger: noopJobLogger{},
			}

			err := workspace.setBuiltInEnvVars(t.Context(), map[string]string{})
			require.NoError(t, err)

			assert.Equal(t, test.want, workspace.fullEnv)
		})
	}
}

func TestCreateVarsFile(t *testing.T) {
	userRunID := "user-supplied-run-id"
	userPath := "user-supplied-path"

	tests := []struct {
		name         string
		moduleConfig string
		variables    []*pb.RunVariable
		wantVars     map[string]string
		// wantIncluded is the set of keys reported back to the API as used by the module. Built-in
		// variables are deliberately left out of it.
		wantIncluded []string
	}{
		{
			name: "injects every run context variable the module declares",
			moduleConfig: `
variable "tharsis_group_path" {}
variable "tharsis_run_id" {}
variable "tharsis_workspace_id" {}
variable "tharsis_workspace_name" {}
variable "tharsis_workspace_path" {}
`,
			wantVars: map[string]string{
				"tharsis_group_path":     "top/group",
				"tharsis_run_id":         "run-gid",
				"tharsis_workspace_id":   "ws-gid",
				"tharsis_workspace_name": "ws",
				"tharsis_workspace_path": "top/group/ws",
			},
			wantIncluded: []string{},
		},
		{
			name:         "injects only the run context variables the module declares",
			moduleConfig: `variable "tharsis_workspace_path" {}`,
			wantVars:     map[string]string{"tharsis_workspace_path": "top/group/ws"},
			wantIncluded: []string{},
		},
		{
			name:         "injects nothing when the module declares none of them",
			moduleConfig: `variable "unrelated" {}`,
			wantVars:     map[string]string{},
			wantIncluded: []string{},
		},
		{
			name: "user terraform variables take precedence over the built-ins",
			moduleConfig: `
variable "tharsis_run_id" {}
variable "tharsis_workspace_id" {}
variable "tharsis_workspace_path" {}
`,
			variables: []*pb.RunVariable{
				{Key: "tharsis_run_id", Value: &userRunID, Category: pb.VariableCategory_terraform.String()},
				{Key: "tharsis_workspace_path", Value: &userPath, Category: pb.VariableCategory_terraform.String()},
			},
			wantVars: map[string]string{
				"tharsis_run_id":         userRunID,
				"tharsis_workspace_id":   "ws-gid",
				"tharsis_workspace_path": userPath,
			},
			wantIncluded: []string{"tharsis_run_id", "tharsis_workspace_path"},
		},
		{
			name:         "environment variable of the same key does not block the built-in",
			moduleConfig: `variable "tharsis_run_id" {}`,
			variables: []*pb.RunVariable{
				{
					Key:      "tharsis_run_id",
					Value:    &userRunID,
					Category: pb.VariableCategory_environment.String(),
				},
			},
			wantVars:     map[string]string{"tharsis_run_id": "run-gid"},
			wantIncluded: []string{},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			workspaceDir := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(workspaceDir, "main.tf"), []byte(test.moduleConfig), 0o600))

			tw := &terraformWorkspace{
				workspaceDir: workspaceDir,
				variables:    test.variables,
				workspace: &pb.Workspace{
					Metadata: &pb.ResourceMetadata{Id: "ws-gid"},
					FullPath: "top/group/ws",
					Name:     "ws",
				},
				run:       &pb.Run{Metadata: &pb.ResourceMetadata{Id: "run-gid"}},
				jobLogger: noopJobLogger{},
			}

			filePath, included, err := tw.createVarsFile()
			require.NoError(t, err)

			assert.Equal(t, test.wantVars, parseTfVars(t, filePath))
			assert.ElementsMatch(t, test.wantIncluded, included)
		})
	}
}

func TestGroupPath(t *testing.T) {
	tests := []struct {
		name              string
		workspaceFullPath string
		want              string
	}{
		{
			name:              "nested group",
			workspaceFullPath: "top/group/ws",
			want:              "top/group",
		},
		{
			name:              "top level group",
			workspaceFullPath: "top/ws",
			want:              "top",
		},
		{
			name:              "path with no group returns empty rather than panicking",
			workspaceFullPath: "ws",
			want:              "",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			assert.Equal(t, test.want, groupPath(test.workspaceFullPath))
		})
	}
}

// parseTfVars reads a generated tfvars file into a key/value map so assertions do not depend on the
// alignment hclwrite applies.
func parseTfVars(t *testing.T, path string) map[string]string {
	t.Helper()

	content, err := os.ReadFile(path)
	require.NoError(t, err)

	vars := map[string]string{}
	for _, line := range strings.Split(string(content), "\n") {
		key, value, found := strings.Cut(line, "=")
		if !found {
			continue
		}

		vars[strings.TrimSpace(key)] = strings.Trim(strings.TrimSpace(value), `"`)
	}

	return vars
}
