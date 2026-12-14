package inventory

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
)

// manyProviders returns a lock file with n distinct providers.
func manyProviders(n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "provider \"registry.terraform.io/hashicorp/p%d\" {\n  version = \"1.0.0\"\n}\n", i)
	}
	return b.String()
}

func TestParseDependencyLockFile(t *testing.T) {
	tests := []struct {
		name        string
		body        string
		expect      []ParsedProvider
		expectError string
	}{
		{
			name: "terraform generated file",
			body: `# This file is maintained automatically by "terraform init".
# Manual edits may be lost in future updates.

provider "registry.terraform.io/hashicorp/aws" {
  version     = "5.31.0"
  constraints = "~> 5.0"
  hashes = [
    "h1:abc=",
    "zh:0123",
  ]
}

provider "tharsis.example.com/acme/widget" {
  version = "1.0.0-beta.2"
}
`,
			expect: []ParsedProvider{
				{
					Hostname: "registry.terraform.io", Namespace: "hashicorp", Type: "aws",
					Version: "5.31.0", VersionMajor: 5, VersionMinor: 31, VersionPatch: 0,
					Constraints: new("~> 5.0"), Hashes: []string{"h1:abc=", "zh:0123"},
				},
				{
					Hostname: "tharsis.example.com", Namespace: "acme", Type: "widget",
					Version: "1.0.0-beta.2", VersionMajor: 1, VersionPrerelease: "beta.2",
				},
			},
		},
		{
			name:   "empty file",
			body:   "",
			expect: []ParsedProvider{},
		},
		{
			name:        "invalid syntax",
			body:        `provider "registry.terraform.io/hashicorp/aws" {`,
			expectError: "invalid dependency lock file",
		},
		{
			name: "unknown blocks and attributes from a newer Terraform are ignored",
			body: "future \"x\" {}\nother = 1\nprovider \"registry.terraform.io/hashicorp/aws\" {\n  version = \"1.0.0\"\n  extra = 1\n  nested {}\n}\n",
			expect: []ParsedProvider{
				{Hostname: "registry.terraform.io", Namespace: "hashicorp", Type: "aws", Version: "1.0.0", VersionMajor: 1},
			},
		},
		{
			name:        "missing version",
			body:        "provider \"registry.terraform.io/hashicorp/aws\" {\n}\n",
			expectError: "Missing required argument",
		},
		{
			name:        "non-normalized address",
			body:        "provider \"hashicorp/aws\" {\n  version = \"1.0.0\"\n}\n",
			expectError: "not normalized",
		},
		{
			name:        "invalid address",
			body:        "provider \"a/b/c/d\" {\n  version = \"1.0.0\"\n}\n",
			expectError: "invalid provider source address",
		},
		{
			name:        "duplicate provider",
			body:        "provider \"registry.terraform.io/hashicorp/aws\" {\n  version = \"1.0.0\"\n}\nprovider \"registry.terraform.io/hashicorp/aws\" {\n  version = \"1.0.1\"\n}\n",
			expectError: "duplicate provider",
		},
		{
			name:        "partial version",
			body:        "provider \"registry.terraform.io/hashicorp/aws\" {\n  version = \"1.2\"\n}\n",
			expectError: "must be an exact semantic version",
		},
		{
			name:        "version with v prefix",
			body:        "provider \"registry.terraform.io/hashicorp/aws\" {\n  version = \"v1.2.3\"\n}\n",
			expectError: "must be an exact semantic version",
		},
		{
			name:        "version with metadata",
			body:        "provider \"registry.terraform.io/hashicorp/aws\" {\n  version = \"1.2.3+abc\"\n}\n",
			expectError: "must be an exact semantic version",
		},
		{
			name:        "version segment too large for the database",
			body:        "provider \"registry.terraform.io/hashicorp/aws\" {\n  version = \"1.2.2147483648\"\n}\n",
			expectError: "segment that is too large",
		},
		{
			name:        "constraints with a NUL byte",
			body:        "provider \"registry.terraform.io/hashicorp/aws\" {\n  version = \"1.0.0\"\n  constraints = \"~> 1.0\\u0000\"\n}\n",
			expectError: "NUL byte",
		},
		{
			name:        "too many providers",
			body:        manyProviders(MaxDependencyLockFileProviders + 1),
			expectError: "more than the maximum",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			providers, err := ParseDependencyLockFile([]byte(test.body))
			if test.expectError != "" {
				require.Error(t, err)
				assert.Equal(t, errors.EInvalid, errors.ErrorCode(err))
				assert.Contains(t, err.Error(), test.expectError)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, test.expect, providers)
		})
	}
}
