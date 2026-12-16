package jobexecutor

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/jobexecutor/jobclient"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/jobexecutor/joblogger"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/client"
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

func TestResolveDependencyLockFile(t *testing.T) {
	const (
		configLock    = "# config\n"
		planLock      = "# plan\n"
		workspaceLock = "# workspace\n"
	)

	serve := func(body string) func(context.Context, string, io.Writer) error {
		return func(_ context.Context, _ string, w io.Writer) error {
			_, err := w.Write([]byte(body))
			return err
		}
	}
	notFound := func(context.Context, string, io.Writer) error { return client.ErrDependencyLockFileNotFound }

	tests := []struct {
		name         string
		jobType      models.JobType
		moduleSource *string
		// precedence is the job property; "" sets configuration_first and "-" leaves it out.
		precedence    string
		configLock    bool
		planFile      func(context.Context, string, io.Writer) error
		workspaceFile func(context.Context, string, io.Writer) error
		expectLock    *string
		expectWarning bool
		expectUsed    bool
		expectError   string
	}{
		{
			name:          "configuration first uses the workspace lock file when the configuration has none",
			jobType:       models.JobPlanType,
			workspaceFile: serve(workspaceLock),
			expectLock:    new(workspaceLock),
			expectUsed:    true,
		},
		{
			name:       "configuration first uses the configuration lock file without downloading the workspace's",
			jobType:    models.JobPlanType,
			configLock: true,
			expectLock: new(configLock),
		},
		{
			name:         "configuration first uses the module lock file",
			jobType:      models.JobPlanType,
			moduleSource: new("registry.example.com/a/b/c"),
			configLock:   true,
			expectLock:   new(configLock),
		},
		{
			name:          "plan without any lock file",
			jobType:       models.JobPlanType,
			workspaceFile: notFound,
		},
		{
			name:          "missing property defaults to configuration first",
			jobType:       models.JobPlanType,
			precedence:    "-",
			workspaceFile: serve(workspaceLock),
			expectLock:    new(workspaceLock),
			expectUsed:    true,
		},
		{
			name:          "workspace first uses the workspace lock file",
			jobType:       models.JobPlanType,
			precedence:    "workspace_first",
			workspaceFile: serve(workspaceLock),
			expectLock:    new(workspaceLock),
			expectUsed:    true,
		},
		{
			name:          "workspace first overwrites the configuration's lock file with a warning",
			jobType:       models.JobPlanType,
			precedence:    "workspace_first",
			configLock:    true,
			workspaceFile: serve(workspaceLock),
			expectLock:    new(workspaceLock),
			expectWarning: true,
			expectUsed:    true,
		},
		{
			name:          "workspace first overwrites the module's lock file with a warning",
			jobType:       models.JobPlanType,
			precedence:    "workspace_first",
			moduleSource:  new("registry.example.com/a/b/c"),
			configLock:    true,
			workspaceFile: serve(workspaceLock),
			expectLock:    new(workspaceLock),
			expectWarning: true,
			expectUsed:    true,
		},
		{
			name:          "workspace first uses the configuration lock file when the workspace has none",
			jobType:       models.JobPlanType,
			precedence:    "workspace_first",
			configLock:    true,
			workspaceFile: notFound,
			expectLock:    new(configLock),
		},
		{
			name:          "workspace download error fails",
			jobType:       models.JobPlanType,
			workspaceFile: func(context.Context, string, io.Writer) error { return assert.AnError },
			expectError:   "failed to download the workspace's dependency lock file",
		},
		{
			name:       "configuration only never downloads the workspace's lock file",
			jobType:    models.JobPlanType,
			precedence: "configuration_only",
		},
		{
			name:       "configuration only uses the configuration's lock file",
			jobType:    models.JobPlanType,
			precedence: "configuration_only",
			configLock: true,
			expectLock: new(configLock),
		},
		{
			name:       "apply overwrites the configuration lock file with the plan's",
			jobType:    models.JobApplyType,
			configLock: true,
			planFile:   serve(planLock),
			expectLock: new(planLock),
		},
		{
			name:       "apply of an older plan keeps the configuration lock file",
			jobType:    models.JobApplyType,
			configLock: true,
			planFile:   notFound,
			expectLock: new(configLock),
		},
		{
			name:     "apply of an older plan never uses the workspace lock file",
			jobType:  models.JobApplyType,
			planFile: notFound,
		},
		{
			name:       "apply with configuration only still uses the plan's",
			jobType:    models.JobApplyType,
			precedence: "configuration_only",
			planFile:   serve(planLock),
			expectLock: new(planLock),
		},
		{
			name:        "invalid precedence property fails",
			jobType:     models.JobPlanType,
			precedence:  "maybe",
			expectError: "invalid value for job property",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx := context.Background()
			workspaceDir := t.TempDir()
			lockPath := filepath.Join(workspaceDir, dependencyLockFileName)
			if test.configLock {
				require.NoError(t, os.WriteFile(lockPath, []byte(configLock), 0o600))
			}

			mockClient := jobclient.NewMockClient(t)
			if test.planFile != nil {
				mockClient.On("DownloadPlanDependencyLockFile", mock.Anything, "plan-1", mock.Anything).Return(test.planFile)
			}
			if test.workspaceFile != nil {
				mockClient.On("DownloadWorkspaceDependencyLockFile", mock.Anything, "ws-1", mock.Anything).Return(test.workspaceFile)
			}

			mockLogger := joblogger.NewMockLogger(t)
			mockLogger.On("Infof", mock.Anything, mock.Anything).Maybe()
			if test.expectWarning {
				mockLogger.On("Warningf", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).Once()
			}

			tw := &terraformWorkspace{
				workspaceDir: workspaceDir,
				client:       mockClient,
				jobLogger:    mockLogger,
				job:          &pb.Job{Type: string(test.jobType), Properties: map[string]string{}},
				run:          &pb.Run{PlanId: "plan-1", ModuleSource: test.moduleSource},
				workspace:    &pb.Workspace{Metadata: &pb.ResourceMetadata{Id: "ws-1"}},
			}

			switch test.precedence {
			case "-":
			case "":
				tw.job.Properties[jobPropertyDependencyLockFilePrecedence] = string(models.DependencyLockFilePrecedenceConfigurationFirst)
			default:
				tw.job.Properties[jobPropertyDependencyLockFilePrecedence] = test.precedence
			}

			used, err := tw.resolveDependencyLockFile(ctx)
			if test.expectError != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), test.expectError)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, test.expectUsed, used)

			got, err := os.ReadFile(lockPath)
			if test.expectLock == nil {
				assert.True(t, os.IsNotExist(err), "expected no lock file")
				return
			}
			require.NoError(t, err)
			assert.Equal(t, *test.expectLock, string(got))
		})
	}
}

func TestLockedVersionDifferences(t *testing.T) {
	lock := func(entries ...string) []byte {
		var b strings.Builder
		for i := 0; i+1 < len(entries); i += 2 {
			fmt.Fprintf(&b, "provider %q {\n  version = %q\n}\n", entries[i], entries[i+1])
		}
		return []byte(b.String())
	}

	tests := []struct {
		name       string
		sourceLock []byte
		workspace  []byte
		expect     string
	}{
		{
			name:       "lists providers pinned at different versions, sorted",
			sourceLock: lock("registry.terraform.io/hashicorp/random", "3.6.0", "registry.terraform.io/hashicorp/aws", "5.31.0", "example.com/acme/thing", "1.0.0"),
			workspace:  lock("registry.terraform.io/hashicorp/random", "3.5.1", "registry.terraform.io/hashicorp/aws", "4.67.0", "example.com/acme/thing", "1.0.0"),
			expect: "\nProvider versions that differ:\n" +
				"  hashicorp/aws: workspace 4.67.0, module 5.31.0\n" +
				"  hashicorp/random: workspace 3.5.1, module 3.6.0",
		},
		{
			name:       "same versions",
			sourceLock: lock("registry.terraform.io/hashicorp/aws", "5.31.0"),
			workspace:  lock("registry.terraform.io/hashicorp/aws", "5.31.0"),
			expect:     " Both pin the same provider versions.",
		},
		{
			name:       "providers in only one file are not differences",
			sourceLock: lock("registry.terraform.io/hashicorp/aws", "5.31.0"),
			workspace:  lock("registry.terraform.io/hashicorp/null", "3.2.2"),
			expect:     " Both pin the same provider versions.",
		},
		{
			name:       "an unparsable source lock file adds nothing",
			sourceLock: []byte("provider {"),
			workspace:  lock("registry.terraform.io/hashicorp/aws", "5.31.0"),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			lockPath := filepath.Join(t.TempDir(), dependencyLockFileName)
			require.NoError(t, os.WriteFile(lockPath, test.workspace, 0o600))

			tw := &terraformWorkspace{}
			assert.Equal(t, test.expect, tw.lockedVersionDifferences("module", test.sourceLock, lockPath))
		})
	}
}

func TestIsLockedVersionConstraintError(t *testing.T) {
	// Terraform wraps diagnostics and prefixes each line with │, which can split the phrase.
	wrapped := errors.New("exit status 1\n\n│ Error: Failed to query available provider packages\n│\n│ Could not retrieve the list of available versions for provider hashicorp/aws: locked provider\n│ registry.terraform.io/hashicorp/aws 4.67.0 does not match configured\n│ version constraint ~> 5.0; must use terraform init -upgrade to allow\n│ selection of new versions")
	assert.True(t, isLockedVersionConstraintError(wrapped))
	assert.False(t, isLockedVersionConstraintError(errors.New("exit status 1\n│ Error: Failed to install provider")))
}

func TestUploadDependencyLockFile(t *testing.T) {
	ctx := context.Background()

	t.Run("terraform without lock files uploads nothing", func(t *testing.T) {
		workspaceDir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(workspaceDir, dependencyLockFileName), []byte("# lock\n"), 0o600))

		tw := &terraformWorkspace{workspaceDir: workspaceDir, client: jobclient.NewMockClient(t), capabilities: &capabilities{}}
		require.NoError(t, tw.uploadDependencyLockFile(ctx, "plan-1"))
	})

	t.Run("no lock file uploads an empty one", func(t *testing.T) {
		mockClient := jobclient.NewMockClient(t)
		mockClient.On("UploadPlanDependencyLockFile", mock.Anything, "plan-1", mock.Anything).
			Return(func(_ context.Context, _ string, r io.Reader) error {
				body, err := io.ReadAll(r)
				require.NoError(t, err)
				assert.Equal(t, emptyDependencyLockFile, string(body))
				return nil
			})

		tw := &terraformWorkspace{workspaceDir: t.TempDir(), client: mockClient, capabilities: &capabilities{dependencyLockFile: true}}
		require.NoError(t, tw.uploadDependencyLockFile(ctx, "plan-1"))
	})

	t.Run("uploads the lock file", func(t *testing.T) {
		workspaceDir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(workspaceDir, dependencyLockFileName), []byte("# lock\n"), 0o600))

		mockClient := jobclient.NewMockClient(t)
		mockClient.On("UploadPlanDependencyLockFile", mock.Anything, "plan-1", mock.Anything).
			Return(func(_ context.Context, _ string, r io.Reader) error {
				body, err := io.ReadAll(r)
				require.NoError(t, err)
				assert.Equal(t, "# lock\n", string(body))
				return nil
			})

		tw := &terraformWorkspace{workspaceDir: workspaceDir, client: mockClient, capabilities: &capabilities{dependencyLockFile: true}}
		require.NoError(t, tw.uploadDependencyLockFile(ctx, "plan-1"))
	})

	t.Run("upload error is returned", func(t *testing.T) {
		workspaceDir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(workspaceDir, dependencyLockFileName), []byte("# lock\n"), 0o600))

		mockClient := jobclient.NewMockClient(t)
		mockClient.On("UploadPlanDependencyLockFile", mock.Anything, "plan-1", mock.Anything).Return(assert.AnError)

		tw := &terraformWorkspace{workspaceDir: workspaceDir, client: mockClient, capabilities: &capabilities{dependencyLockFile: true}}
		err := tw.uploadDependencyLockFile(ctx, "plan-1")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "failed to upload dependency lock file")
	})
}
