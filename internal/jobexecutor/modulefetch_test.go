package jobexecutor

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/hashicorp/go-version"
	"github.com/hashicorp/terraform-config-inspect/tfconfig"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	pb "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/protos/gen"
)

func TestWriteModuleFetchRoot(t *testing.T) {
	sources := []string{
		"registry.example.com/ns/name/aws",
		"git::https://example.com/repo.git//modules/vpc?ref=v1.2.0",
		"https://example.com/m.tgz?X-Amz-Signature=abc&weird=${not}%{interpolated}\"quoted\"",
	}

	for _, source := range sources {
		t.Run(source, func(t *testing.T) {
			rootDir := t.TempDir()
			require.NoError(t, writeModuleFetchRoot(rootDir, source))

			info, err := os.Stat(filepath.Join(rootDir, "main.tf"))
			require.NoError(t, err)
			assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())

			mod, diags := tfconfig.LoadModule(rootDir)
			require.False(t, diags.HasErrors(), diags.Error())
			require.Contains(t, mod.ModuleCalls, moduleFetchCallName)
			assert.Equal(t, source, mod.ModuleCalls[moduleFetchCallName].Source)
		})
	}
}

func TestFindInstalledModuleDir(t *testing.T) {
	rootDir := t.TempDir()
	modulesDir := filepath.Join(rootDir, ".terraform", "modules", moduleFetchCallName)
	require.NoError(t, os.MkdirAll(filepath.Join(modulesDir, "modules", "vpc"), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(rootDir, "outside", "etc"), 0o755))
	require.NoError(t, os.Symlink(filepath.Join(rootDir, "outside"), filepath.Join(modulesDir, "link")))

	tests := []struct {
		name      string
		output    string
		expectDir string
	}{
		{
			name:      "relative path",
			output:    "Downloading https://example.com/m.tgz for root_module...\n- root_module in .terraform/modules/root_module\n",
			expectDir: modulesDir,
		},
		{
			name:      "absolute path",
			output:    "- root_module in " + modulesDir + "\n",
			expectDir: modulesDir,
		},
		{
			name:      "subdirectory",
			output:    "- root_module in .terraform/modules/root_module/modules/vpc\r\n",
			expectDir: filepath.Join(modulesDir, "modules", "vpc"),
		},
		{
			name:   "nested module calls are not the root module",
			output: "- root_module.child in .terraform/modules/root_module.child\n",
		},
		{
			name:   "directory outside the module directory",
			output: "- root_module in .terraform/modules/root_module/../../../etc\n",
		},
		{
			name:   "subdirectory through a link out of the package",
			output: "- root_module in .terraform/modules/root_module/link/etc\n",
		},
		{
			name:   "directory that doesn't exist",
			output: "- root_module in .terraform/modules/root_module/missing\n",
		},
		{
			name:   "sibling with a shared prefix",
			output: "- root_module in .terraform/modules/root_modulex\n",
		},
		{
			name:   "no install line",
			output: "Downloading https://example.com/m.tgz for root_module...\n",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			dir, found := findInstalledModuleDir(test.output, rootDir)
			assert.Equal(t, test.expectDir != "", found)
			assert.Equal(t, test.expectDir, dir)
		})
	}
}

func TestCopyModuleDir(t *testing.T) {
	src := t.TempDir()
	dst := t.TempDir()

	writeTestFile(t, filepath.Join(src, "main.tf"), 0o644)
	writeTestFile(t, filepath.Join(src, "run.sh"), 0o755)
	writeTestFile(t, filepath.Join(src, dependencyLockFileName), 0o644)
	writeTestFile(t, filepath.Join(src, ".gitignore"), 0o644)
	writeTestFile(t, filepath.Join(src, ".git", "HEAD"), 0o644)
	writeTestFile(t, filepath.Join(src, "modules", "vpc", "main.tf"), 0o644)
	writeTestFile(t, filepath.Join(src, "modules", "vpc", dependencyLockFileName), 0o644)
	writeTestFile(t, filepath.Join(src, "modules", ".hidden", "main.tf"), 0o644)
	require.NoError(t, os.Symlink("modules/vpc", filepath.Join(src, "vpc")))
	require.NoError(t, os.Symlink(".", filepath.Join(src, "self")))
	require.NoError(t, os.Symlink(filepath.Join(src, "main.tf"), filepath.Join(src, "absolute")))
	require.NoError(t, os.Symlink("../main.tf", filepath.Join(src, "parent")))
	require.NoError(t, os.Symlink("missing.tf", filepath.Join(src, "dangling")))
	// Inside dst on paper, but self/.. is dst's parent.
	require.NoError(t, os.Symlink(filepath.Join("self", "..", filepath.Base(src), "main.tf"), filepath.Join(src, "chain")))

	require.NoError(t, copyModuleDir(src, dst))

	var copied []string
	require.NoError(t, filepath.Walk(dst, func(path string, _ os.FileInfo, err error) error {
		require.NoError(t, err)
		if path != dst {
			rel, _ := filepath.Rel(dst, path)
			copied = append(copied, filepath.ToSlash(rel))
		}
		return nil
	}))
	assert.ElementsMatch(t, []string{
		"main.tf",
		"run.sh",
		dependencyLockFileName,
		"modules",
		"modules/vpc",
		"modules/vpc/main.tf",
		"vpc",
		"self",
	}, copied)

	target, err := os.Readlink(filepath.Join(dst, "vpc"))
	require.NoError(t, err)
	assert.Equal(t, "modules/vpc", target)

	if runtime.GOOS != "windows" {
		info, err := os.Stat(filepath.Join(dst, "run.sh"))
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o755), info.Mode().Perm())
	}

	content, err := os.ReadFile(filepath.Join(dst, "main.tf"))
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(src, "main.tf"), string(content))

	t.Run("lock file symlink", func(t *testing.T) {
		src := t.TempDir()
		writeTestFile(t, filepath.Join(src, "main.tf"), 0o644)
		require.NoError(t, os.Symlink("main.tf", filepath.Join(src, dependencyLockFileName)))

		err := copyModuleDir(src, t.TempDir())
		require.Error(t, err)
		assert.Contains(t, err.Error(), "must be a regular file")
	})
}

func TestRedactQuery(t *testing.T) {
	source := "https://example.com/m.tgz?X-Amz-Credential=cred&X-Amz-Signature=sig&empty=&checksum=sha256:abc"
	msg := `could not download "https://example.com/m.tgz?X-Amz-Credential=cred&X-Amz-Signature=sig&empty=": 403`

	assert.Equal(t,
		`could not download "https://example.com/m.tgz?X-Amz-Credential=REDACTED&X-Amz-Signature=REDACTED&empty=": 403`,
		redactQuery(msg, source),
	)
	assert.Equal(t, msg, redactQuery(msg, "git::https://example.com/repo.git"))
}

func TestCheckRootModuleCalls(t *testing.T) {
	tests := []struct {
		name         string
		moduleSource string
		callSource   string
		expectErr    string
	}{
		{
			name:         "local call inside the module",
			moduleSource: "git::https://example.com/repo.git",
			callSource:   "./modules/vpc",
		},
		{
			name:         "remote call",
			moduleSource: "git::https://example.com/repo.git//envs/prod",
			callSource:   "registry.example.com/ns/vpc/aws",
		},
		{
			name:         "parent directory inside the package",
			moduleSource: "git::https://example.com/repo.git//envs/prod",
			callSource:   "../../modules/vpc",
			expectErr:    `"git::https://example.com/repo.git//modules/vpc"`,
		},
		{
			name:         "parent directory of a registry module",
			moduleSource: "registry.example.com/ns/name/aws//examples/basic",
			callSource:   "../..",
			expectErr:    `"registry.example.com/ns/name/aws"`,
		},
		{
			name:         "parent directory outside the package is left to init",
			moduleSource: "git::https://example.com/repo.git",
			callSource:   "../other",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			rootDir := t.TempDir()
			config := "module \"child\" {\n  source = \"" + test.callSource + "\"\n}\n"
			require.NoError(t, os.WriteFile(filepath.Join(rootDir, "main.tf"), []byte(config), 0o600))

			err := checkRootModuleCalls(rootDir, test.moduleSource)
			if test.expectErr == "" {
				assert.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), "root module references parent directory")
			assert.Contains(t, err.Error(), test.expectErr)
		})
	}
}

// TestDownloadModule runs downloadModule against a fake terraform that installs the module the way "terraform
// get" does, then exits with the scenario's code.
func TestDownloadModule(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake terraform is a shell script")
	}

	install := `mkdir -p "$TF_DATA_DIR/modules/root_module"
printf 'variable "x" {}\n' > "$TF_DATA_DIR/modules/root_module/main.tf"
printf 'lock' > "$TF_DATA_DIR/modules/root_module/.terraform.lock.hcl"
echo "Downloading https://example.com/m.tgz?X-Amz-Signature=secret for root_module..."
echo "- root_module in .terraform/modules/root_module"
`

	tests := []struct {
		name         string
		script       string
		moduleDigest *string
		env          map[string]string
		expectErr    string
		expectCopied bool
	}{
		{
			name:         "installed",
			script:       install + "exit 0\n",
			expectCopied: true,
		},
		{
			name:         "installed but get fails afterwards",
			script:       install + "echo 'Error: Missing required argument' >&2\nexit 1\n",
			expectCopied: true,
		},
		{
			name:      "download fails",
			script:    "echo 'Error: Failed to download module' >&2\nexit 1\n",
			expectErr: "failed to download root module",
		},
		{
			name:      "download error quotes the presigned URL",
			script:    "echo 'Error: could not download \"https://example.com/m.tgz?X-Amz-Signature=secret\"' >&2\nexit 1\n",
			expectErr: "X-Amz-Signature=REDACTED",
		},
		{
			name:         "checksum mismatch",
			script:       "echo 'Error: Checksums did not match' >&2\nexit 1\n",
			moduleDigest: new("abc123"),
			expectErr:    "checksum did not match expected value of abc123",
		},
		{
			name:      "exit 0 without an install line",
			script:    "exit 0\n",
			expectErr: "terraform get did not report installing the module (Terraform 1.15.5)",
		},
		{
			name: "TF_DATA_DIR is forced and TF_CLI_ARGS dropped",
			script: `[ -n "$TF_CLI_ARGS" ] && exit 2
[ -n "$TF_CLI_ARGS_get" ] && exit 2
case "$TF_DATA_DIR" in */.terraform) ;; *) exit 2 ;; esac
[ "$CUSTOM" = "kept" ] || exit 2
` + install,
			env: map[string]string{
				"TF_DATA_DIR":     "/somewhere/else",
				"TF_CLI_ARGS":     "-input=false",
				"TF_CLI_ARGS_get": "-update",
				"CUSTOM":          "kept",
			},
			expectCopied: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			execPath := filepath.Join(t.TempDir(), "terraform")
			require.NoError(t, os.WriteFile(execPath, []byte("#!/bin/sh\n"+test.script), 0o700)) // nolint:gosec

			fullEnv := map[string]string{"PATH": os.Getenv("PATH")}
			for k, v := range test.env {
				fullEnv[k] = v
			}

			workspaceDir := t.TempDir()
			tw := &terraformWorkspace{
				cancellableCtx:   context.Background(),
				fullEnv:          fullEnv,
				workspaceDir:     workspaceDir,
				run:              &pb.Run{ModuleSource: new("registry.example.com/ns/name/aws"), ModuleDigest: test.moduleDigest},
				terraformVersion: version.Must(version.NewVersion("1.15.5")),
			}

			err := tw.downloadModule(execPath, "https://example.com/m.tgz?X-Amz-Signature=secret")
			if test.expectErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), test.expectErr)
				assert.NotContains(t, err.Error(), "secret")
			} else {
				require.NoError(t, err)
			}

			_, statErr := os.Stat(filepath.Join(workspaceDir, "main.tf"))
			assert.Equal(t, test.expectCopied, statErr == nil)
			_, statErr = os.Stat(filepath.Join(workspaceDir, dependencyLockFileName))
			assert.Equal(t, test.expectCopied, statErr == nil)
		})
	}
}

// writeTestFile writes the file's own path as its content.
func writeTestFile(t *testing.T, path string, perm os.FileMode) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(path), perm))
	require.NoError(t, os.Chmod(path, perm))
}
