package jobexecutor

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"strings"

	getter "github.com/hashicorp/go-getter"
	"github.com/hashicorp/hcl/v2/hclwrite"
	"github.com/hashicorp/terraform-config-inspect/tfconfig"
	"github.com/martian-cloud/terraform-exec/tfexec"
	"github.com/zclconf/go-cty/cty"
)

// moduleFetchCallName is the module call in the temporary root; its name is part of the install line we look for.
const moduleFetchCallName = "root_module"

// downloadModule fetches the root module with "terraform get" on a temporary root, then copies it into
// workspaceDir. -from-module isn't used because its copy drops every dotfile, including the module's lock file.
func (t *terraformWorkspace) downloadModule(execPath string, source string) error {
	rootDir, err := os.MkdirTemp("", "tfmodule")
	if err != nil {
		return fmt.Errorf("failed to create module download directory: %v", err)
	}
	defer os.RemoveAll(rootDir)

	if err = writeModuleFetchRoot(rootDir, source); err != nil {
		return err
	}

	tf, err := tfexec.NewTerraform(rootDir, execPath)
	if err != nil {
		return fmt.Errorf("failed to initialize tfexec: %v", err)
	}

	// CleanEnv also drops TF_CLI_ARGS and TF_CLI_ARGS_*, whose flags are meant for other commands.
	// Clone first: CleanEnv edits its argument in place, and fullEnv is the real job's environment.
	env := tfexec.CleanEnv(maps.Clone(t.fullEnv))
	env["TF_DATA_DIR"] = filepath.Join(rootDir, ".terraform")
	if err = tf.SetEnv(env); err != nil {
		return fmt.Errorf("failed to set environment variables: %v", err)
	}

	// Never the job log: the output contains the presigned module URL.
	var stdout, stderr bytes.Buffer
	tf.SetStdout(&stdout)
	tf.SetStderr(&stderr)

	getErr := tf.Get(t.cancellableCtx)
	if isCancellationError(getErr) {
		return errors.New("job cancelled while downloading module")
	}

	// The exit code can't be trusted: some versions fail after a complete download (for example on 1.15, for
	// variables without defaults). Those errors come from the real init.
	moduleDir, found := findInstalledModuleDir(stdout.String(), rootDir)
	if !found {
		if getErr != nil {
			if strings.Contains(getErr.Error(), "Checksums did not match") && t.run.ModuleDigest != nil {
				return fmt.Errorf("failed to download root module: checksum did not match expected value of %s", *t.run.ModuleDigest)
			}
			msg := getErr.Error()
			if source != *t.run.ModuleSource {
				// A registry module resolves to a presigned URL, and Terraform's errors quote it.
				msg = redactQuery(msg, source)
			}
			return fmt.Errorf("failed to download root module %s", msg)
		}
		return fmt.Errorf("failed to download root module: terraform get did not report installing the module (Terraform %s)", t.terraformVersion)
	}

	if err = copyModuleDir(moduleDir, t.workspaceDir); err != nil {
		return fmt.Errorf("failed to copy root module: %v", err)
	}

	// The run's source, not the resolved one: a registry module resolves to a presigned URL.
	return checkRootModuleCalls(t.workspaceDir, *t.run.ModuleSource)
}

// writeModuleFetchRoot writes a root module whose only content is a call to source.
func writeModuleFetchRoot(rootDir string, source string) error {
	f := hclwrite.NewEmptyFile()
	block := f.Body().AppendNewBlock("module", []string{moduleFetchCallName})
	// SetAttributeValue escapes ${ and %{, which can appear in a URL.
	block.Body().SetAttributeValue("source", cty.StringVal(source))

	if err := os.WriteFile(filepath.Join(rootDir, "main.tf"), f.Bytes(), 0o600); err != nil {
		return fmt.Errorf("failed to write module download configuration: %v", err)
	}
	return nil
}

// findInstalledModuleDir reads "terraform get"'s "- root_module in <dir>" line, printed once any //subdir is resolved.
// The dir must stay inside the package, because a //subdir can pass through a link.
func findInstalledModuleDir(output string, rootDir string) (string, bool) {
	prefix := "- " + moduleFetchCallName + " in "
	modulesDir := filepath.Join(rootDir, ".terraform", "modules", moduleFetchCallName)

	scanner := bufio.NewScanner(strings.NewReader(output))
	for scanner.Scan() {
		dir, ok := strings.CutPrefix(strings.TrimSpace(scanner.Text()), prefix)
		if !ok {
			continue
		}
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(rootDir, dir)
		}
		dir = filepath.Clean(dir)
		if !isRealPathWithinDir(modulesDir, dir) {
			return "", false
		}
		return dir, true
	}

	return "", false
}

// isWithinDir reports whether path is dir or inside it.
func isWithinDir(dir string, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// isRealPathWithinDir is isWithinDir after resolving links. It is false if either path doesn't exist.
func isRealPathWithinDir(dir string, path string) bool {
	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return false
	}
	realPath, err := filepath.EvalSymlinks(path)
	return err == nil && isWithinDir(realDir, realPath)
}

// redactQuery replaces the values of source's query parameters wherever msg quotes them.
func redactQuery(msg string, source string) string {
	_, query, found := strings.Cut(source, "?")
	if !found {
		return msg
	}
	for param := range strings.SplitSeq(query, "&") {
		key, value, ok := strings.Cut(param, "=")
		if ok && value != "" && key != "checksum" {
			msg = strings.ReplaceAll(msg, param, key+"=REDACTED")
		}
	}
	return msg
}

// copyModuleDir copies like Terraform's CopyDir (used by -from-module), but keeps the top-level lock file and drops
// links that resolve outside dst, so the executor can't escape the workspace through one.
func copyModuleDir(src string, dst string) error {
	var links []string
	err := filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if path == src {
			return nil
		}

		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if strings.HasPrefix(info.Name(), ".") && rel != dependencyLockFileName {
			if info.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if rel == dependencyLockFileName && !info.Mode().IsRegular() {
			// The executor writes and uploads this file, so it must not be a link.
			return fmt.Errorf("the module's %s must be a regular file", dependencyLockFileName)
		}

		dstPath := filepath.Join(dst, rel)
		switch {
		case info.IsDir():
			// Not MkdirAll, which would follow a link already at dstPath.
			return os.Mkdir(dstPath, 0o755)
		case info.Mode()&os.ModeSymlink != 0:
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			links = append(links, dstPath)
			return os.Symlink(target, dstPath)
		case info.Mode().IsRegular():
			return copyFile(path, dstPath, info.Mode().Perm())
		default:
			// Pipes, devices and sockets aren't module content, and reading one can block or never end.
			return nil
		}
	})
	if err != nil {
		return err
	}

	// Real paths are checked once every link exists: a chain such as a -> b/../x with b -> . passes a check of
	// each target on its own. A dangling link is dropped too, since a write through it would create its target.
	for _, link := range links {
		if !isRealPathWithinDir(dst, link) {
			if err := os.Remove(link); err != nil {
				return err
			}
		}
	}
	return nil
}

func copyFile(src string, dst string, perm os.FileMode) error {
	in, err := os.Open(src) // nosemgrep: gosec.G304-1
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm) // nosemgrep: gosec.G304-1
	if err != nil {
		return err
	}

	if _, err = io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// checkRootModuleCalls rejects module calls that leave the root through "../", as -from-module does: the
// parent directory isn't copied, so they can't resolve.
func checkRootModuleCalls(rootDir string, moduleSource string) error {
	// Diagnostics are left to init; this check only needs the module call sources it could read.
	mod, _ := tfconfig.LoadModule(rootDir)
	if mod == nil {
		return nil
	}

	for _, call := range mod.ModuleCalls {
		if !pathTraversesUp(call.Source) {
			continue
		}

		packageAddr, subdir := getter.SourceDirSubdir(moduleSource)
		newSubdir := filepath.Join(subdir, call.Source)
		if pathTraversesUp(newSubdir) {
			// It points outside the package too; init reports that.
			continue
		}

		suggestion := packageAddr
		if newSubdir != "" && newSubdir != "." {
			suggestion = fmt.Sprintf("%s//%s", packageAddr, filepath.ToSlash(newSubdir))
		}
		return fmt.Errorf(
			"root module references parent directory: module %q calls %q, which is outside the root module; to use it as a root module, rewrite the source as a remote address such as %q",
			call.Name, call.Source, suggestion,
		)
	}

	return nil
}

func pathTraversesUp(path string) bool {
	return strings.HasPrefix(filepath.ToSlash(path), "../")
}
