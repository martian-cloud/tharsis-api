// Package inventory derives searchable data from a workspace's current inputs, such as the providers in its
// dependency lock file.
package inventory

import (
	"fmt"
	"math"
	"strings"

	version "github.com/hashicorp/go-version"
	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/gohcl"
	"github.com/hashicorp/hcl/v2/hclparse"
	tfaddr "github.com/hashicorp/terraform-registry-address"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
)

const (
	// DependencyLockFileName is the file Terraform reads and writes provider locks to.
	DependencyLockFileName = ".terraform.lock.hcl"

	// MaxDependencyLockFileSize caps a stored lock file; real ones are a few KB to tens of KB.
	MaxDependencyLockFileSize = 1024 * 1024

	// MaxDependencyLockFileProviders keeps the locked provider insert under Postgres's 65535 bind parameters.
	MaxDependencyLockFileProviders = 1000
)

// ParsedProvider is one provider entry of a dependency lock file.
type ParsedProvider struct {
	Constraints       *string
	Hashes            []string
	Hostname          string
	Namespace         string
	Type              string
	Version           string
	VersionPrerelease string
	VersionMajor      int
	VersionMinor      int
	VersionPatch      int
}

var lockFileSchema = &hcl.BodySchema{
	Blocks: []hcl.BlockHeaderSchema{{Type: "provider", LabelNames: []string{"source_addr"}}},
}

type lockedProvider struct {
	Version     string   `hcl:"version"`
	Constraints *string  `hcl:"constraints"`
	Hashes      []string `hcl:"hashes,optional"`
	// Unknown attributes are ignored, so a newer Terraform that adds one doesn't fail every plan.
	Remain hcl.Body `hcl:",remain"`
}

// ParseDependencyLockFile parses a .terraform.lock.hcl. It rejects non-normalized addresses and duplicate providers
// like Terraform does, but ignores unknown blocks and attributes that a newer Terraform may write. Errors are EInvalid.
func ParseDependencyLockFile(body []byte) ([]ParsedProvider, error) {
	file, diags := hclparse.NewParser().ParseHCL(body, DependencyLockFileName)
	if diags.HasErrors() {
		return nil, invalid("%s", diags.Error())
	}

	content, _, diags := file.Body.PartialContent(lockFileSchema)
	if diags.HasErrors() {
		return nil, invalid("%s", diags.Error())
	}

	if len(content.Blocks) > MaxDependencyLockFileProviders {
		return nil, invalid("lock file has %d providers, more than the maximum of %d", len(content.Blocks), MaxDependencyLockFileProviders)
	}

	providers := make([]ParsedProvider, 0, len(content.Blocks))
	seen := map[string]struct{}{}
	for _, block := range content.Blocks {
		rawAddr := block.Labels[0]
		addr, err := tfaddr.ParseProviderSource(rawAddr)
		if err != nil {
			return nil, invalid("invalid provider source address %q: %v", rawAddr, err)
		}
		if addr.String() != rawAddr {
			return nil, invalid("provider source address %q is not normalized; expected %q", rawAddr, addr.String())
		}
		if _, ok := seen[rawAddr]; ok {
			return nil, invalid("duplicate provider %q", rawAddr)
		}
		seen[rawAddr] = struct{}{}

		var locked lockedProvider
		if diags = gohcl.DecodeBody(block.Body, nil, &locked); diags.HasErrors() {
			return nil, invalid("%s", diags.Error())
		}

		v, err := version.NewSemver(locked.Version)
		// String() is canonical, so this rejects partial versions such as "1.2" and a "v" prefix.
		if err != nil || v.String() != locked.Version || v.Metadata() != "" {
			return nil, invalid("provider %q has invalid version %q: must be an exact semantic version", rawAddr, locked.Version)
		}
		segments := v.Segments()
		// The segments are stored as INTEGER columns.
		for _, segment := range segments {
			if segment > math.MaxInt32 {
				return nil, invalid("provider %q has version %q with a segment that is too large", rawAddr, locked.Version)
			}
		}
		// Postgres rejects NUL bytes in text columns.
		if locked.Constraints != nil && strings.ContainsRune(*locked.Constraints, 0) {
			return nil, invalid("provider %q has constraints containing a NUL byte", rawAddr)
		}

		providers = append(providers, ParsedProvider{
			Hostname:          addr.Hostname.String(),
			Namespace:         addr.Namespace,
			Type:              addr.Type,
			Version:           locked.Version,
			VersionMajor:      segments[0],
			VersionMinor:      segments[1],
			VersionPatch:      segments[2],
			VersionPrerelease: v.Prerelease(),
			Constraints:       locked.Constraints,
			Hashes:            locked.Hashes,
		})
	}

	return providers, nil
}

// ToLockedTerraformProviders builds the locked Terraform provider rows for a workspace's parsed lock file.
func ToLockedTerraformProviders(workspaceID string, parsed []ParsedProvider) []*models.LockedTerraformProvider {
	rows := make([]*models.LockedTerraformProvider, 0, len(parsed))
	for _, p := range parsed {
		rows = append(rows, &models.LockedTerraformProvider{
			WorkspaceID:       workspaceID,
			ProviderHostname:  p.Hostname,
			ProviderNamespace: p.Namespace,
			ProviderType:      p.Type,
			Version:           p.Version,
			VersionMajor:      p.VersionMajor,
			VersionMinor:      p.VersionMinor,
			VersionPatch:      p.VersionPatch,
			VersionPrerelease: p.VersionPrerelease,
			Constraints:       p.Constraints,
		})
	}
	return rows
}

func invalid(format string, a ...any) error {
	return errors.New("invalid dependency lock file: %s", fmt.Sprintf(format, a...), errors.WithErrorCode(errors.EInvalid))
}
