package audit

import (
	"maps"
	"regexp"
	"strings"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

// The attestation schema's bounds.
const (
	attestationMaxDigests       = 64
	attestationMaxPredicateType = 512
)

var attestationDigestRegex = regexp.MustCompile("^[0-9a-f]{64}$")

// TerraformModuleCreate records a module being created in the group at groupPath.
func TerraformModuleCreate(module *models.TerraformModule, groupPath string) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:        ActionTerraformModuleCreate,
		namespacePath: groupPath,
		targets:       []Target{terraformModuleTarget(module, groupPath)},
		details:       &TerraformModuleCreateDetails{Private: module.Private, Labels: module.Labels},
		activity: &activityEvent{
			action:     models.ActionCreate,
			targetType: models.TargetTerraformModule,
			targetID:   module.Metadata.ID,
			payload:    &models.ActivityEventCreateTerraformModulePayload{Labels: module.Labels},
		},
	}
}

// TerraformModuleUpdate records an update to a module, naming the fields that changed from previous. changes
// are its label changes, nil for none.
func TerraformModuleUpdate(previous, updated *models.TerraformModule, changes *models.LabelChangePayload) *CreateAuditEventInput {
	var changed []string
	if previous.Private != updated.Private {
		changed = append(changed, "private")
	}
	if previous.RepositoryURL != updated.RepositoryURL {
		changed = append(changed, "repository_url")
	}
	if !maps.Equal(previous.Labels, updated.Labels) {
		changed = append(changed, "labels")
	}

	activity := &activityEvent{
		action:     models.ActionUpdate,
		targetType: models.TargetTerraformModule,
		targetID:   updated.Metadata.ID,
	}
	if changes != nil {
		activity.payload = &models.ActivityEventUpdateTerraformModulePayload{LabelChanges: changes}
	}

	groupPath := updated.GetGroupPath()
	return &CreateAuditEventInput{
		action:        ActionTerraformModuleUpdate,
		namespacePath: groupPath,
		targets:       []Target{terraformModuleTarget(updated, groupPath)},
		details: &TerraformModuleUpdateDetails{
			ChangedFields: nonNilFields(changed),
			LabelChanges:  labelChanges(changes),
			Private:       updated.Private,
		},
		activity: activity,
	}
}

// TerraformModuleDelete records a module, and with it its versions and attestations, being deleted.
func TerraformModuleDelete(module *models.TerraformModule) *CreateAuditEventInput {
	groupPath := module.GetGroupPath()
	return &CreateAuditEventInput{
		action:        ActionTerraformModuleDelete,
		namespacePath: groupPath,
		targets:       []Target{terraformModuleTarget(module, groupPath)},
		details:       &DeleteDetails{},
		activity: deleteChildActivity(models.TargetGroup, module.GroupID,
			models.TargetTerraformModule, module.Metadata.ID, module.Name),
	}
}

// TerraformModuleVersionCreate records a version being created for module.
func TerraformModuleVersionCreate(version *models.TerraformModuleVersion, module *models.TerraformModule) *CreateAuditEventInput {
	groupPath := module.GetGroupPath()
	return &CreateAuditEventInput{
		action:        ActionTerraformModuleVersionCreate,
		namespacePath: groupPath,
		targets: []Target{
			terraformModuleVersionTarget(version, groupPath),
			terraformModuleTarget(module, groupPath),
		},
		details: moduleVersionDetails(version),
		activity: &activityEvent{
			action:     models.ActionCreate,
			targetType: models.TargetTerraformModuleVersion,
			targetID:   version.Metadata.ID,
		},
	}
}

// TerraformModuleVersionUpload records a version's package being uploaded. sha256 and size are those of the
// bytes received, which may not match the checksum given when the version was created.
func TerraformModuleVersionUpload(
	version *models.TerraformModuleVersion,
	module *models.TerraformModule,
	sha256 []byte,
	size int64,
) *CreateAuditEventInput {
	groupPath := module.GetGroupPath()
	return &CreateAuditEventInput{
		action:        ActionTerraformModuleVersionUpload,
		namespacePath: groupPath,
		targets:       []Target{terraformModuleVersionTarget(version, groupPath), terraformModuleTarget(module, groupPath)},
		details:       uploadDetails(sha256, size),
	}
}

// TerraformModuleVersionDelete records a version of module being deleted.
func TerraformModuleVersionDelete(version *models.TerraformModuleVersion, module *models.TerraformModule) *CreateAuditEventInput {
	groupPath := module.GetGroupPath()
	return &CreateAuditEventInput{
		action:        ActionTerraformModuleVersionDelete,
		namespacePath: groupPath,
		targets:       []Target{terraformModuleVersionTarget(version, groupPath), terraformModuleTarget(module, groupPath)},
		details:       moduleVersionDetails(version),
	}
}

// TerraformModuleAttestationCreate records an attestation being added to module.
func TerraformModuleAttestationCreate(attestation *models.TerraformModuleAttestation, module *models.TerraformModule) *CreateAuditEventInput {
	groupPath := module.GetGroupPath()
	return &CreateAuditEventInput{
		action:        ActionTerraformModuleAttestationCreate,
		namespacePath: groupPath,
		targets: []Target{
			terraformModuleAttestationTarget(attestation, groupPath),
			terraformModuleTarget(module, groupPath),
		},
		details: attestationDetails(attestation),
	}
}

// TerraformModuleAttestationUpdate records an update to an attestation of module, naming the fields that changed
// from previous.
func TerraformModuleAttestationUpdate(
	previous, updated *models.TerraformModuleAttestation,
	module *models.TerraformModule,
) *CreateAuditEventInput {
	var changed []string
	if previous.Description != updated.Description {
		changed = append(changed, "description")
	}

	groupPath := module.GetGroupPath()
	return &CreateAuditEventInput{
		action:        ActionTerraformModuleAttestationUpdate,
		namespacePath: groupPath,
		targets:       []Target{terraformModuleAttestationTarget(updated, groupPath), terraformModuleTarget(module, groupPath)},
		details:       &ChangedFieldsDetails{ChangedFields: nonNilFields(changed)},
	}
}

// TerraformModuleAttestationDelete records an attestation being deleted from module.
func TerraformModuleAttestationDelete(attestation *models.TerraformModuleAttestation, module *models.TerraformModule) *CreateAuditEventInput {
	groupPath := module.GetGroupPath()
	return &CreateAuditEventInput{
		action:        ActionTerraformModuleAttestationDelete,
		namespacePath: groupPath,
		targets:       []Target{terraformModuleAttestationTarget(attestation, groupPath), terraformModuleTarget(module, groupPath)},
		details:       attestationDetails(attestation),
	}
}

// terraformModuleTarget names a module by its name and system, as its registry address does, so modules of one
// name for different systems are told apart.
func terraformModuleTarget(module *models.TerraformModule, groupPath string) Target {
	return Target{
		Type:      trn.TypeTerraformModule,
		ID:        module.Metadata.ID,
		Name:      module.Name + "/" + module.System,
		GroupPath: groupPath,
	}
}

func moduleVersionDetails(version *models.TerraformModuleVersion) *VersionDetails {
	return &VersionDetails{Version: version.SemanticVersion, SHA256: sha256Hex(version.SHASum)}
}

func terraformModuleVersionTarget(version *models.TerraformModuleVersion, groupPath string) Target {
	return Target{
		Type:      trn.TypeTerraformModuleVersion,
		ID:        version.Metadata.ID,
		Name:      version.SemanticVersion,
		GroupPath: groupPath,
	}
}

func terraformModuleAttestationTarget(attestation *models.TerraformModuleAttestation, groupPath string) Target {
	return Target{Type: trn.TypeTerraformModuleAttestation, ID: attestation.Metadata.ID, GroupPath: groupPath}
}

// attestationDetails records the attestation within the schema's bounds. The predicate type and subject digests
// come unvalidated from the in-toto statement, so a digest that isn't SHA-256 hex is dropped and the lists and
// predicate type are truncated, rather than failing the action.
func attestationDetails(attestation *models.TerraformModuleAttestation) *AttestationDetails {
	digests := []string{}
	for _, digest := range attestation.Digests {
		if len(digests) == attestationMaxDigests {
			break
		}
		if digest = strings.ToLower(digest); attestationDigestRegex.MatchString(digest) {
			digests = append(digests, digest)
		}
	}

	predicateType := attestation.PredicateType
	if len(predicateType) > attestationMaxPredicateType {
		predicateType = strings.ToValidUTF8(predicateType[:attestationMaxPredicateType], "")
	}

	return &AttestationDetails{PredicateType: predicateType, Digests: digests}
}
