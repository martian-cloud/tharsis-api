package audit

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
)

// Details schemas are the $defs entries of details.json that an event's details_schema names. Every stored event
// must stay valid against the current catalog and readable by the current code, so details schemas change by
// these rules:
//
//   - Compatible changes are made in place: a new field (always optional in the JSON schema, even when the
//     constructor always sets it, since old events lack it), a new enum value, or a new schema.
//   - A field is never removed or renamed: it stays in the schema and in its Go type, and is no longer written.
//   - A field never changes type or meaning, including what an ID refers to: add a new field instead.
//   - An update records the new values as the schema's own fields, and the old ones in a previous object with the
//     same field names and types, so before and after can be read alike in every schema.
//   - A change that can't be made by those rules gets a new schema name, for example membership_v2, with its
//     own Go type and the x-resource and x-summary annotations DescribeDetails reads. The action is pointed at it
//     in the catalog, and the old schema stays in details.json and detailsTypes for the events written with it.
//
// The golden events in testdata/events check this: they are never edited, and must stay valid and parse. The rules
// apply from the audit log's first deploy; before it, schemas and golden events were reshaped freely.

// Details schema names.
const (
	DetailsSchemaEmpty                        = "empty"
	DetailsSchemaChangedFields                = "changed_fields"
	DetailsSchemaDelete                       = "delete"
	DetailsSchemaMove                         = "move"
	DetailsSchemaGroupCreate                  = "group.create"
	DetailsSchemaGroupUpdate                  = "group.update"
	DetailsSchemaWorkspaceCreate              = "workspace.create"
	DetailsSchemaWorkspaceUpdate              = "workspace.update"
	DetailsSchemaRoleBinding                  = "role_binding"
	DetailsSchemaVCSLink                      = "vcs_link"
	DetailsSchemaVCSLinkUpdate                = "vcs_link.update"
	DetailsSchemaStateVersionCreate           = "state_version.create"
	DetailsSchemaVariable                     = "variable"
	DetailsSchemaVariableUpdate               = "variable.update"
	DetailsSchemaVariableSet                  = "variable.set"
	DetailsSchemaRunCreate                    = "run.create"
	DetailsSchemaRunApply                     = "run.apply"
	DetailsSchemaRunCancel                    = "run.cancel"
	DetailsSchemaRunAutoApplySet              = "run.auto_apply_set"
	DetailsSchemaRunGateDecision              = "run_gate.decision"
	DetailsSchemaRunNodeRetry                 = "run.node_retry"
	DetailsSchemaJob                          = "job"
	DetailsSchemaManagedIdentityCreate        = "managed_identity.create"
	DetailsSchemaManagedIdentityUpdate        = "managed_identity.update"
	DetailsSchemaAccessRule                   = "access_rule"
	DetailsSchemaMembership                   = "membership"
	DetailsSchemaTeamMember                   = "team_member"
	DetailsSchemaRole                         = "role"
	DetailsSchemaRoleUpdate                   = "role.update"
	DetailsSchemaServiceAccount               = "service_account"
	DetailsSchemaServiceAccountUpdate         = "service_account.update"
	DetailsSchemaServiceAccountLogin          = "service_account.login"
	DetailsSchemaExpiry                       = "expiry"
	DetailsSchemaRunner                       = "runner"
	DetailsSchemaVCSProvider                  = "vcs_provider"
	DetailsSchemaGPGKey                       = "gpg_key"
	DetailsSchemaRegistryResource             = "registry_resource"
	DetailsSchemaRegistryResourceUpdate       = "registry_resource.update"
	DetailsSchemaVersion                      = "version"
	DetailsSchemaProviderPlatform             = "provider_platform"
	DetailsSchemaUpload                       = "upload"
	DetailsSchemaProviderMirror               = "provider_mirror"
	DetailsSchemaTerraformModuleCreate        = "terraform_module.create"
	DetailsSchemaTerraformModuleUpdate        = "terraform_module.update"
	DetailsSchemaAttestation                  = "attestation"
	DetailsSchemaPackageVersionUpdate         = "package_version.update"
	DetailsSchemaFederatedRegistry            = "federated_registry"
	DetailsSchemaFederatedRegistryUpdate      = "federated_registry.update"
	DetailsSchemaFederatedRegistryTokensIssue = "federated_registry.tokens_issue"
	DetailsSchemaPolicy                       = "policy"
	DetailsSchemaPolicyUpdate                 = "policy.update"
	DetailsSchemaCleanupPolicyUpdate          = "cleanup_policy.update"
	DetailsSchemaCleanupPolicy                = "cleanup_policy"
	DetailsSchemaUserLogin                    = "user.login"
	DetailsSchemaUserCreate                   = "user.create"
	DetailsSchemaUserUpdate                   = "user.update"
	DetailsSchemaUserAdminStatusUpdate        = "user.admin_status_update"
	DetailsSchemaResourceLimitUpdate          = "resource_limit_update"
	DetailsSchemaSigningKeyStatusChange       = "signing_key_status_change"
	DetailsSchemaAuditLogClosed               = "audit_log.closed"
	DetailsSchemaAuditLogRecovered            = "audit_log.recovered"
	DetailsSchemaUserAuditPIIErase            = "user.audit_pii_erase"
	DetailsSchemaUserAuditPIIDecrypt          = "user.audit_pii_decrypt"
)

// detailsTypes holds, for every details schema, a function returning a new value of the Go type its details
// decode into, or nil for a schema with no fields. A test keeps it in step with details.json.
var detailsTypes = map[string]func() any{
	DetailsSchemaEmpty:                        nil,
	DetailsSchemaChangedFields:                func() any { return &ChangedFieldsDetails{} },
	DetailsSchemaDelete:                       func() any { return &DeleteDetails{} },
	DetailsSchemaMove:                         func() any { return &MoveDetails{} },
	DetailsSchemaGroupCreate:                  func() any { return &GroupCreateDetails{} },
	DetailsSchemaGroupUpdate:                  func() any { return &GroupUpdateDetails{} },
	DetailsSchemaWorkspaceCreate:              func() any { return &WorkspaceCreateDetails{} },
	DetailsSchemaWorkspaceUpdate:              func() any { return &WorkspaceUpdateDetails{} },
	DetailsSchemaRoleBinding:                  func() any { return &RoleBindingDetails{} },
	DetailsSchemaVCSLink:                      func() any { return &VCSLinkDetails{} },
	DetailsSchemaVCSLinkUpdate:                func() any { return &VCSLinkUpdateDetails{} },
	DetailsSchemaStateVersionCreate:           func() any { return &StateVersionCreateDetails{} },
	DetailsSchemaVariable:                     func() any { return &VariableDetails{} },
	DetailsSchemaVariableUpdate:               func() any { return &VariableUpdateDetails{} },
	DetailsSchemaVariableSet:                  func() any { return &VariableSetDetails{} },
	DetailsSchemaRunCreate:                    func() any { return &RunCreateDetails{} },
	DetailsSchemaRunApply:                     func() any { return &RunApplyDetails{} },
	DetailsSchemaRunCancel:                    func() any { return &RunCancelDetails{} },
	DetailsSchemaRunAutoApplySet:              func() any { return &RunAutoApplySetDetails{} },
	DetailsSchemaRunNodeRetry:                 func() any { return &RunNodeRetryDetails{} },
	DetailsSchemaJob:                          func() any { return &JobDetails{} },
	DetailsSchemaRunGateDecision:              func() any { return &RunGateDecisionDetails{} },
	DetailsSchemaManagedIdentityCreate:        func() any { return &ManagedIdentityCreateDetails{} },
	DetailsSchemaManagedIdentityUpdate:        func() any { return &ManagedIdentityUpdateDetails{} },
	DetailsSchemaAccessRule:                   func() any { return &AccessRuleDetails{} },
	DetailsSchemaMembership:                   func() any { return &MembershipDetails{} },
	DetailsSchemaTeamMember:                   func() any { return &TeamMemberDetails{} },
	DetailsSchemaRole:                         func() any { return &RoleDetails{} },
	DetailsSchemaRoleUpdate:                   func() any { return &RoleUpdateDetails{} },
	DetailsSchemaServiceAccount:               func() any { return &ServiceAccountDetails{} },
	DetailsSchemaServiceAccountUpdate:         func() any { return &ServiceAccountUpdateDetails{} },
	DetailsSchemaServiceAccountLogin:          func() any { return &ServiceAccountLoginDetails{} },
	DetailsSchemaExpiry:                       func() any { return &ExpiryDetails{} },
	DetailsSchemaRunner:                       func() any { return &RunnerDetails{} },
	DetailsSchemaVCSProvider:                  func() any { return &VCSProviderDetails{} },
	DetailsSchemaGPGKey:                       func() any { return &GPGKeyDetails{} },
	DetailsSchemaRegistryResource:             func() any { return &RegistryResourceDetails{} },
	DetailsSchemaRegistryResourceUpdate:       func() any { return &RegistryResourceUpdateDetails{} },
	DetailsSchemaVersion:                      func() any { return &VersionDetails{} },
	DetailsSchemaProviderPlatform:             func() any { return &ProviderPlatformDetails{} },
	DetailsSchemaUpload:                       func() any { return &UploadDetails{} },
	DetailsSchemaProviderMirror:               func() any { return &ProviderMirrorDetails{} },
	DetailsSchemaTerraformModuleCreate:        func() any { return &TerraformModuleCreateDetails{} },
	DetailsSchemaTerraformModuleUpdate:        func() any { return &TerraformModuleUpdateDetails{} },
	DetailsSchemaAttestation:                  func() any { return &AttestationDetails{} },
	DetailsSchemaPackageVersionUpdate:         func() any { return &PackageVersionUpdateDetails{} },
	DetailsSchemaFederatedRegistry:            func() any { return &FederatedRegistryDetails{} },
	DetailsSchemaFederatedRegistryUpdate:      func() any { return &FederatedRegistryUpdateDetails{} },
	DetailsSchemaFederatedRegistryTokensIssue: func() any { return &FederatedRegistryTokensIssueDetails{} },
	DetailsSchemaPolicy:                       func() any { return &PolicyDetails{} },
	DetailsSchemaPolicyUpdate:                 func() any { return &PolicyUpdateDetails{} },
	DetailsSchemaCleanupPolicy:                func() any { return &CleanupPolicyDetails{} },
	DetailsSchemaCleanupPolicyUpdate:          func() any { return &CleanupPolicyUpdateDetails{} },
	DetailsSchemaUserLogin:                    func() any { return &UserLoginDetails{} },
	DetailsSchemaUserCreate:                   func() any { return &UserCreateDetails{} },
	DetailsSchemaUserUpdate:                   func() any { return &UserUpdateDetails{} },
	DetailsSchemaUserAdminStatusUpdate:        func() any { return &UserAdminStatusUpdateDetails{} },
	DetailsSchemaResourceLimitUpdate:          func() any { return &ResourceLimitUpdateDetails{} },
	DetailsSchemaSigningKeyStatusChange:       func() any { return &SigningKeyStatusChangeDetails{} },
	DetailsSchemaAuditLogClosed:               func() any { return &LogClosedDetails{} },
	DetailsSchemaAuditLogRecovered:            func() any { return &LogRecoveredDetails{} },
	DetailsSchemaUserAuditPIIErase:            func() any { return &UserAuditPIIEraseDetails{} },
	DetailsSchemaUserAuditPIIDecrypt:          func() any { return &UserAuditPIIDecryptDetails{} },
}

// DetailsSchemas returns the name of every details schema, retired ones included, sorted.
func DetailsSchemas() []string {
	names := make([]string, 0, len(detailsTypes))
	for name := range detailsTypes {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// ParseDetails decodes an event's details into the Go type of the details schema it was written with, for
// example *MembershipDetails. It returns nil for a schema with no fields, and ErrUnknownDetailsSchema
// for a schema it doesn't know.
func ParseDetails(detailsSchema string, details json.RawMessage) (any, error) {
	newValue, ok := detailsTypes[detailsSchema]
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrUnknownDetailsSchema, detailsSchema)
	}

	if newValue == nil {
		return nil, nil
	}

	value := newValue()
	if err := json.Unmarshal(details, value); err != nil {
		return nil, fmt.Errorf("failed to parse %q details: %w", detailsSchema, err)
	}

	return value, nil
}

// ErrUnknownDetailsSchema is returned by ParseDetails for a details schema it doesn't know.
var ErrUnknownDetailsSchema = errors.New("unknown details schema")
