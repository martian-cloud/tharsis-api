package audit

// The Go types of the details schemas in schema/v1/details.json, other than those defined next to their only
// constructor. Required fields have no omitempty, so a false or zero value is still written.

// ChangedFieldsDetails is the changed_fields details schema: the names of the fields an update changed, never
// their values.
type ChangedFieldsDetails struct {
	ChangedFields []string `json:"changed_fields"`
}

// DeleteDetails is the delete details schema.
type DeleteDetails struct {
	Force bool `json:"force,omitempty"`
	// ClosedLogID is the root group's closed log, set only when a root group is deleted.
	ClosedLogID string `json:"closed_log_id,omitempty"`
	// DeletedMembershipCount counts the namespace memberships a forced role delete removed, which write no
	// namespace_membership.delete events.
	DeletedMembershipCount int `json:"deleted_membership_count,omitempty"`
}

// MoveDetails is the move details schema, for a group, workspace or managed identity moved to a new parent group:
// the parent it moved to, and in Previous the one it left.
type MoveDetails struct {
	// ParentPath and ParentID are empty when a group becomes a root.
	ParentPath string `json:"parent_path,omitempty"`
	ParentID   string `json:"parent_id,omitempty"`
	// MigrationID ties a group's migrated_out and migrated_in events together.
	MigrationID string       `json:"migration_id,omitempty"`
	ApproverIDs []string     `json:"approver_ids,omitempty"`
	Previous    MovePrevious `json:"previous"`
}

// MovePrevious is the parent group a moved resource left. Its fields are empty when a group was a root.
type MovePrevious struct {
	ParentPath string `json:"parent_path,omitempty"`
	ParentID   string `json:"parent_id,omitempty"`
}

// NamespaceSettings are the settings a group or workspace sets for itself. A nil setting is inherited from the
// parent group, and is recorded as null so a change to inherited can be read from the details alone.
type NamespaceSettings struct {
	// RunnerTags is a pointer so an explicit empty list, which runs untagged jobs only, differs from inherited.
	RunnerTags                   *[]string `json:"runner_tags"`
	DriftDetectionEnabled        *bool     `json:"drift_detection_enabled"`
	ProviderMirrorEnabled        *bool     `json:"provider_mirror_enabled"`
	OutputVisibility             *string   `json:"output_visibility"`
	DependencyLockFilePrecedence *string   `json:"dependency_lock_file_precedence"`
}

// WorkspaceSettings are a workspace's settings. Its description is free text and never recorded.
type WorkspaceSettings struct {
	NamespaceSettings
	TerraformVersion      string `json:"terraform_version,omitempty"`
	MaxJobDurationMinutes *int32 `json:"max_job_duration_minutes,omitempty"`
	PreventDestroyPlan    bool   `json:"prevent_destroy_plan"`
}

// WorkspaceCreateDetails is the workspace.create details schema.
type WorkspaceCreateDetails struct {
	Labels map[string]string `json:"labels,omitempty"`
	WorkspaceSettings
}

// GroupCreateDetails is the group.create details schema.
type GroupCreateDetails struct {
	NamespaceSettings
}

// GroupUpdateDetails is the group.update details schema. The settings are the group's after the update.
type GroupUpdateDetails struct {
	ChangedFields []string `json:"changed_fields"`
	NamespaceSettings
}

// LabelChanges are the labels an update added, updated and removed.
type LabelChanges struct {
	Added   map[string]string `json:"added,omitempty"`
	Updated map[string]string `json:"updated,omitempty"`
	Removed []string          `json:"removed,omitempty"`
}

// WorkspaceUpdateDetails is the workspace.update details schema. The settings are the workspace's after the
// update.
type WorkspaceUpdateDetails struct {
	ChangedFields []string      `json:"changed_fields"`
	LabelChanges  *LabelChanges `json:"label_changes,omitempty"`
	WorkspaceSettings
}

// RoleBindingDetails is the role_binding details schema.
type RoleBindingDetails struct {
	RoleID string `json:"role_id"`
	// Previous is set when a binding's role changes.
	Previous *RolePrevious `json:"previous,omitempty"`
}

// RolePrevious is the role a membership or binding granted before a change.
type RolePrevious struct {
	RoleID string `json:"role_id"`
}

// VCSLinkDetails is the vcs_link details schema: what in the repository can trigger the workspace's runs.
type VCSLinkDetails struct {
	AutoSpeculativePlan bool     `json:"auto_speculative_plan,omitempty"`
	WebhookDisabled     bool     `json:"webhook_disabled,omitempty"`
	RepositoryPath      string   `json:"repository_path,omitempty"`
	Branch              string   `json:"branch,omitempty"`
	TagRegex            string   `json:"tag_regex,omitempty"`
	GlobPatterns        []string `json:"glob_patterns,omitempty"`
	ModuleDirectory     string   `json:"module_directory,omitempty"`
}

// VCSLinkUpdateDetails is the vcs_link.update details schema. The repository and branch are the link's after the
// update.
type VCSLinkUpdateDetails struct {
	ChangedFields  []string `json:"changed_fields"`
	RepositoryPath string   `json:"repository_path,omitempty"`
	Branch         string   `json:"branch,omitempty"`
}

// StateVersionCreateDetails is the state_version.create details schema.
type StateVersionCreateDetails struct {
	// RunID is empty for a manual upload.
	RunID string `json:"run_id,omitempty"`
	// SHA256 and SizeBytes identify the exact state uploaded.
	SHA256    string `json:"sha256,omitempty"`
	SizeBytes *int64 `json:"size_bytes,omitempty"`
	Serial    *int64 `json:"serial,omitempty"`
	// Lineage changes only when a different state replaces the workspace's, so a change flags a state swap.
	Lineage string `json:"lineage,omitempty"`
	// PreviousStateVersionID is the state version this one replaced as the workspace's current state.
	PreviousStateVersionID string `json:"previous_state_version_id,omitempty"`
}

// VariableDetails is the variable details schema. Variable values are never recorded.
type VariableDetails struct {
	Category  string `json:"category"`
	Sensitive bool   `json:"sensitive"`
	HCL       bool   `json:"hcl,omitempty"`
}

// VariableUpdateDetails is the variable.update details schema.
type VariableUpdateDetails struct {
	ChangedFields []string `json:"changed_fields"`
	Sensitive     bool     `json:"sensitive,omitempty"`
}

// VariableSetDetails is the variable.set details schema. It records counts, not IDs, since a replace can touch
// thousands of variables.
type VariableSetDetails struct {
	Category     string `json:"category"`
	CreatedCount int    `json:"created_count"`
	UpdatedCount int    `json:"updated_count"`
	DeletedCount int    `json:"deleted_count"`
}

// RunCreateDetails is the run.create details schema.
type RunCreateDetails struct {
	Speculative bool `json:"speculative"`
	Destroy     bool `json:"destroy,omitempty"`
	Assessment  bool `json:"assessment,omitempty"`
	// Refresh is false for a run created with refresh disabled.
	Refresh     bool `json:"refresh"`
	RefreshOnly bool `json:"refresh_only,omitempty"`
	AutoApply   bool `json:"auto_apply,omitempty"`
	// TargetAddressCount counts the resource addresses the run is limited to. The addresses aren't recorded,
	// since their instance keys can hold personal data.
	TargetAddressCount     int    `json:"target_address_count,omitempty"`
	TerraformVersion       string `json:"terraform_version,omitempty"`
	ConfigurationVersionID string `json:"configuration_version_id,omitempty"`
	// ModuleSource is set only for a registry module, whose address can't hold credentials as a remote source
	// URL can.
	ModuleSource  string `json:"module_source,omitempty"`
	ModuleVersion string `json:"module_version,omitempty"`
	// ModuleDigest is the module's SHA-256, set for a module from a Tharsis registry.
	ModuleDigest string `json:"module_digest,omitempty"`
}

// RunApplyDetails is the run.apply details schema: what the apply's approval allowed.
type RunApplyDetails struct {
	RunManagedIdentities
	ResourceAdditions    int `json:"resource_additions"`
	ResourceChanges      int `json:"resource_changes"`
	ResourceDestructions int `json:"resource_destructions"`
	ResourceImports      int `json:"resource_imports"`
}

// RunManagedIdentities are the managed identities a run's apply may get credentials for.
type RunManagedIdentities struct {
	ManagedIdentityIDs []string `json:"managed_identity_ids,omitempty"`
	// ManagedIdentitiesTruncated is set when the run had more than MaxRunManagedIdentities identities and only
	// the first were recorded.
	ManagedIdentitiesTruncated bool `json:"managed_identities_truncated,omitempty"`
}

// MaxRunManagedIdentities is the most managed identity IDs a run event records.
const MaxRunManagedIdentities = 64

// RunCancelDetails is the run.cancel details schema.
type RunCancelDetails struct {
	Force bool `json:"force,omitempty"`
	// RunStatus is the run's status when the cancel was requested, which shows whether an apply was interrupted.
	RunStatus string `json:"run_status,omitempty"`
}

// RunAutoApplySetDetails is the run.auto_apply_set details schema.
type RunAutoApplySetDetails struct {
	Enabled bool `json:"enabled"`
	// The managed identities are set on enable, which authorizes the apply the system starts later without a
	// run.apply event.
	RunManagedIdentities
	Previous *RunAutoApplySetPrevious `json:"previous,omitempty"`
}

// RunAutoApplySetPrevious is a run's auto-apply setting before it changed.
type RunAutoApplySetPrevious struct {
	Enabled bool `json:"enabled"`
}

// RunNodeRetryDetails is the run.node_retry details schema. Previous is the node's status before the retry;
// retrying a soft-failed policy check re-evaluates it instead of collecting its approvals.
type RunNodeRetryDetails struct {
	NodePath string          `json:"node_path"`
	Previous *StatusPrevious `json:"previous,omitempty"`
}

// RunGateDecisionDetails is the run_gate.decision details schema, for an approve, reject or override.
type RunGateDecisionDetails struct {
	GateType      string `json:"gate_type,omitempty"`
	PolicyCheckID string `json:"policy_check_id,omitempty"`
	// Status is the gate's status after the decision: an approval that completes the gate approves it.
	Status string `json:"status"`
	// PolicyIDs are the policies an approve or reject counted toward, or the policies whose approvals an
	// override bypassed.
	PolicyIDs          []string `json:"policy_ids,omitempty"`
	PolicyIDsTruncated bool     `json:"policy_ids_truncated,omitempty"`
}

// MaxRunGatePolicies is the most policy IDs a run gate event records.
const MaxRunGatePolicies = 64

// JobDetails is the job details schema, for an action a job takes, such as claiming it or issuing it
// credentials.
type JobDetails struct {
	JobType string `json:"job_type"`
}

// ManagedIdentityCreateDetails is the managed_identity.create details schema.
type ManagedIdentityCreateDetails struct {
	Type string `json:"type"`
	ManagedIdentityTrust
}

// ManagedIdentityUpdateDetails is the managed_identity.update details schema. Type and the trust fields are
// set only when the update changed the identity's data.
type ManagedIdentityUpdateDetails struct {
	ChangedFields []string `json:"changed_fields"`
	Type          string   `json:"type,omitempty"`
	ManagedIdentityTrust
}

// ManagedIdentityTrust is what a managed identity's credentials let a job assume, from its type-specific data.
// Each field is set only for the types that have it.
type ManagedIdentityTrust struct {
	Role                             string `json:"role,omitempty"`
	ClientID                         string `json:"client_id,omitempty"`
	TenantID                         string `json:"tenant_id,omitempty"`
	ServiceAccountPath               string `json:"service_account_path,omitempty"`
	UseServiceAccountForTerraformCLI bool   `json:"use_service_account_for_terraform_cli,omitempty"`
	Audience                         string `json:"audience,omitempty"`
}

// AccessRuleDetails is the access_rule details schema.
type AccessRuleDetails struct {
	Type                     string   `json:"type"`
	RunStage                 string   `json:"run_stage"`
	AllowedUserIDs           []string `json:"allowed_user_ids,omitempty"`
	AllowedServiceAccountIDs []string `json:"allowed_service_account_ids,omitempty"`
	AllowedTeamIDs           []string `json:"allowed_team_ids,omitempty"`
	VerifyStateLineage       bool     `json:"verify_state_lineage,omitempty"`
	// PrincipalsTruncated is set when an allowed list was longer than MaxAccessRulePrincipals and only its first
	// IDs were recorded.
	PrincipalsTruncated bool `json:"principals_truncated,omitempty"`
}

// MaxAccessRulePrincipals is the most IDs an access rule event records per allowed list.
const MaxAccessRulePrincipals = 128

// MembershipDetails is the membership details schema, for a membership's create, update and delete.
type MembershipDetails struct {
	MemberType MemberType `json:"member_type"`
	MemberID   string     `json:"member_id"`
	// RoleID is the role the membership grants, or granted when it is deleted.
	RoleID string `json:"role_id,omitempty"`
	// Previous is set when the membership's role changes.
	Previous *RolePrevious `json:"previous,omitempty"`
}

// TeamMemberDetails is the team_member details schema.
type TeamMemberDetails struct {
	UserID string `json:"user_id"`
	// Maintainer is nil on remove.
	Maintainer *bool `json:"maintainer,omitempty"`
	// Previous is set on update.
	Previous *TeamMemberPrevious `json:"previous,omitempty"`
}

// TeamMemberPrevious is a team member's role before an update.
type TeamMemberPrevious struct {
	Maintainer bool `json:"maintainer"`
}

// RoleDetails is the role details schema.
type RoleDetails struct {
	Permissions []string `json:"permissions"`
}

// RoleUpdateDetails is the role.update details schema.
type RoleUpdateDetails struct {
	ChangedFields      []string `json:"changed_fields,omitempty"`
	PermissionsAdded   []string `json:"permissions_added,omitempty"`
	PermissionsRemoved []string `json:"permissions_removed,omitempty"`
}

// ServiceAccountDetails is the service_account details schema.
type ServiceAccountDetails struct {
	OIDCTrustPolicyIssuers   []string `json:"oidc_trust_policy_issuers,omitempty"`
	ClientCredentialsEnabled bool     `json:"client_credentials_enabled,omitempty"`
}

// ServiceAccountUpdateDetails is the service_account.update details schema.
type ServiceAccountUpdateDetails struct {
	ChangedFields          []string `json:"changed_fields"`
	OIDCTrustPolicyIssuers []string `json:"oidc_trust_policy_issuers,omitempty"`
}

// RunnerDetails is the runner details schema.
type RunnerDetails struct {
	Type     string `json:"type"`
	Disabled bool   `json:"disabled,omitempty"`
}

// VCSProviderDetails is the vcs_provider details schema.
type VCSProviderDetails struct {
	Type               string `json:"type"`
	URL                string `json:"url,omitempty"`
	AutoCreateWebhooks bool   `json:"auto_create_webhooks,omitempty"`
}

// GPGKeyDetails is the gpg_key details schema.
type GPGKeyDetails struct {
	Fingerprint string `json:"fingerprint"`
	GPGKeyID    string `json:"gpg_key_id,omitempty"`
}

// RegistryResourceDetails is the registry_resource details schema.
type RegistryResourceDetails struct {
	Private bool `json:"private,omitempty"`
	// AllowMutableVersions is set only for a package, whose version content can then change in place.
	AllowMutableVersions bool `json:"allow_mutable_versions,omitempty"`
}

// RegistryResourceUpdateDetails is the registry_resource.update details schema. Private and
// AllowMutableVersions are the values after the update, since changed_fields can't say which way they went.
type RegistryResourceUpdateDetails struct {
	ChangedFields []string `json:"changed_fields"`
	Private       bool     `json:"private"`
	// AllowMutableVersions is set only for a package.
	AllowMutableVersions *bool `json:"allow_mutable_versions,omitempty"`
}

// VersionDetails is the version details schema, for a version of a module, provider or package.
type VersionDetails struct {
	Version string `json:"version"`
	// SHA256 is the checksum declared when the version was created, which its upload is checked against.
	SHA256         string   `json:"sha256,omitempty"`
	ManifestDigest string   `json:"manifest_digest,omitempty"`
	Protocols      []string `json:"protocols,omitempty"`
}

// ProviderPlatformDetails is the provider_platform details schema.
type ProviderPlatformDetails struct {
	OS   string `json:"os"`
	Arch string `json:"arch"`
	// SHA256 and Filename are a provider platform's declared checksum and file name. Clients verify the binary
	// against the declared checksum, not the one the upload computed. Platform mirrors don't set them.
	SHA256   string `json:"sha256,omitempty"`
	Filename string `json:"filename,omitempty"`
}

// UploadDetails is the upload details schema.
type UploadDetails struct {
	SHA256    string `json:"sha256"`
	SizeBytes *int64 `json:"size_bytes,omitempty"`
	// File names which of a resource's files was uploaded, for a resource with more than one.
	File UploadFile `json:"file,omitempty"`
}

// UploadFile is which of a resource's files an upload was.
type UploadFile string

// UploadFile values, for a provider version's files.
const (
	UploadFileSHASums          UploadFile = "shasums"
	UploadFileSHASumsSignature UploadFile = "shasums_signature"
	UploadFileReadme           UploadFile = "readme"
	UploadFileDocs             UploadFile = "docs"
)

// ProviderMirrorDetails is the provider_mirror details schema.
type ProviderMirrorDetails struct {
	RegistryHostname  string `json:"registry_hostname"`
	RegistryNamespace string `json:"registry_namespace"`
	Type              string `json:"type"`
	Version           string `json:"version"`
}

// TerraformModuleCreateDetails is the terraform_module.create details schema.
type TerraformModuleCreateDetails struct {
	Private bool              `json:"private,omitempty"`
	Labels  map[string]string `json:"labels,omitempty"`
}

// TerraformModuleUpdateDetails is the terraform_module.update details schema.
type TerraformModuleUpdateDetails struct {
	ChangedFields []string      `json:"changed_fields"`
	LabelChanges  *LabelChanges `json:"label_changes,omitempty"`
	// Private is the value after the update.
	Private bool `json:"private"`
}

// AttestationDetails is the attestation details schema.
type AttestationDetails struct {
	PredicateType string   `json:"predicate_type"`
	Digests       []string `json:"digests"`
}

// PackageVersionUpdateDetails is the package_version.update details schema, for a re-upload that replaced a
// version's content in place.
type PackageVersionUpdateDetails struct {
	SHA256    string                        `json:"sha256"`
	SizeBytes int                           `json:"size_bytes"`
	Previous  *PackageVersionUpdatePrevious `json:"previous,omitempty"`
}

// PackageVersionUpdatePrevious is a package version's content before a re-upload.
type PackageVersionUpdatePrevious struct {
	SHA256 string `json:"sha256,omitempty"`
	// SizeBytes is 0, and left out, when the previous size is unknown.
	SizeBytes int `json:"size_bytes,omitempty"`
}

// FederatedRegistryDetails is the federated_registry details schema.
type FederatedRegistryDetails struct {
	Hostname string `json:"hostname"`
	Audience string `json:"audience,omitempty"`
}

// FederatedRegistryUpdateDetails is the federated_registry.update details schema. Audience is the value after
// the update; Hostname and Previous are set when the hostname changed.
type FederatedRegistryUpdateDetails struct {
	ChangedFields []string                         `json:"changed_fields"`
	Audience      string                           `json:"audience"`
	Hostname      string                           `json:"hostname,omitempty"`
	Previous      *FederatedRegistryUpdatePrevious `json:"previous,omitempty"`
}

// FederatedRegistryUpdatePrevious is a federated registry's hostname before it changed.
type FederatedRegistryUpdatePrevious struct {
	Hostname string `json:"hostname"`
}

// FederatedRegistryTokensIssueDetails is the federated_registry.tokens_issue details schema.
type FederatedRegistryTokensIssueDetails struct {
	FederatedRegistryIDs []string `json:"federated_registry_ids"`
	JobType              string   `json:"job_type,omitempty"`
}

// PolicyDetails is the policy details schema.
type PolicyDetails struct {
	Kind                           string `json:"kind"`
	EnforcementLevel               string `json:"enforcement_level"`
	SpeculativeRunEnforcementLevel string `json:"speculative_run_enforcement_level,omitempty"`
	Stage                          string `json:"stage,omitempty"`
	PackageSource                  string `json:"package_source,omitempty"`
	PackageVersionConstraint       string `json:"package_version_constraint,omitempty"`
	PackageDigest                  string `json:"package_digest,omitempty"`
	PredicateType                  string `json:"predicate_type,omitempty"`
	// PublicKeySHA256 identifies the key attestations are verified with, without recording the key.
	PublicKeySHA256          string   `json:"public_key_sha256,omitempty"`
	VerifyStateLineage       bool     `json:"verify_state_lineage,omitempty"`
	RequiredApprovals        int      `json:"required_approvals,omitempty"`
	AllowedUserIDs           []string `json:"allowed_user_ids,omitempty"`
	AllowedServiceAccountIDs []string `json:"allowed_service_account_ids,omitempty"`
	AllowedTeamIDs           []string `json:"allowed_team_ids,omitempty"`
	// ApproversTruncated is set when an allowed list was longer than MaxPolicyApprovers.
	ApproversTruncated bool              `json:"approvers_truncated,omitempty"`
	Scope              []PolicyScopeRule `json:"scope,omitempty"`
	// ScopeTruncated is set when the scope had more than MaxPolicyScopeRules rules.
	ScopeTruncated bool `json:"scope_truncated,omitempty"`
}

// PolicyScopeRule is one rule of a policy's scope.
type PolicyScopeRule struct {
	Type    string `json:"type"`
	Action  string `json:"action"`
	Pattern string `json:"pattern"`
}

// The most approvers per allowed list and scope rules a policy event records, which keep it within MaxEventSize.
const (
	MaxPolicyApprovers  = 32
	MaxPolicyScopeRules = 6
)

// PolicyUpdateDetails is the policy.update details schema: the changed fields and the policy after the update.
type PolicyUpdateDetails struct {
	ChangedFields []string `json:"changed_fields"`
	PolicyDetails
}

// CleanupPolicyDetails is the cleanup_policy details schema.
type CleanupPolicyDetails struct {
	Kind     string              `json:"kind"`
	Disabled bool                `json:"disabled,omitempty"`
	Rules    []CleanupRuleDetail `json:"rules,omitempty"`
}

// CleanupPolicyUpdateDetails is the cleanup_policy.update details schema. Disabled and the rules are the
// policy's after the update.
type CleanupPolicyUpdateDetails struct {
	ChangedFields []string            `json:"changed_fields"`
	Disabled      bool                `json:"disabled"`
	Rules         []CleanupRuleDetail `json:"rules,omitempty"`
}

// CleanupRuleDetail is one rule of a cleanup policy, in order. A rule's description is free text and never
// recorded; the fields that don't apply to the policy's kind are empty.
type CleanupRuleDetail struct {
	Strategy        string   `json:"strategy"`
	NameGlob        string   `json:"name_glob,omitempty"`
	SystemGlob      string   `json:"system_glob,omitempty"`
	VersionGlob     string   `json:"version_glob,omitempty"`
	DeleteAfterDays int      `json:"delete_after_days,omitempty"`
	KeepMin         int      `json:"keep_min,omitempty"`
	Speculative     *bool    `json:"speculative,omitempty"`
	Assessment      *bool    `json:"assessment,omitempty"`
	Statuses        []string `json:"statuses,omitempty"`
}

// UserLoginMethod is how a user logged in.
type UserLoginMethod string

// UserLoginMethod values.
const (
	UserLoginMethodIDPToken  UserLoginMethod = "idp_token"
	UserLoginMethodPassword  UserLoginMethod = "password"
	UserLoginMethodOAuthCode UserLoginMethod = "oauth_code"
)

// UserLoginDetails is the user.login details schema.
type UserLoginDetails struct {
	Method    UserLoginMethod `json:"method"`
	IDPIssuer string          `json:"idp_issuer,omitempty"`
	ExpiresAt string          `json:"expires_at,omitempty"`
}

// UserCreateSource is how a user came to be created.
type UserCreateSource string

// UserCreateSource values.
const (
	UserCreateSourceIDPSignIn UserCreateSource = "idp_sign_in"
	UserCreateSourceSCIM      UserCreateSource = "scim"
	UserCreateSourceAdmin     UserCreateSource = "admin"
)

// UserCreateDetails is the user.create details schema.
type UserCreateDetails struct {
	Source UserCreateSource `json:"source"`
	// Admin is recorded since an admin can create a system admin directly, with no user.admin_status_update.
	Admin       bool `json:"admin"`
	PasswordSet bool `json:"password_set,omitempty"`
}

// UserUpdateDetails is the user.update details schema.
type UserUpdateDetails struct {
	ChangedFields []string `json:"changed_fields"`
	// Active is the user's state after the update, so a deactivation can be told from a reactivation.
	Active bool `json:"active"`
	// Previous is set when the user's state changed.
	Previous *UserUpdatePrevious `json:"previous,omitempty"`
}

// UserUpdatePrevious is a user's state before an update.
type UserUpdatePrevious struct {
	Active bool `json:"active"`
}

// UserAdminStatusUpdateDetails is the user.admin_status_update details schema.
type UserAdminStatusUpdateDetails struct {
	Admin    bool                          `json:"admin"`
	Previous UserAdminStatusUpdatePrevious `json:"previous"`
}

// UserAdminStatusUpdatePrevious is a user's admin status before it changed.
type UserAdminStatusUpdatePrevious struct {
	Admin bool `json:"admin"`
}

// ExpiryDetails is the expiry details schema, for something issued or activated until a time, such as a token
// or admin mode. ExpiresAt is in RFC 3339.
type ExpiryDetails struct {
	TokenID   string `json:"token_id,omitempty"`
	ExpiresAt string `json:"expires_at,omitempty"`
}

// ResourceLimitUpdateDetails is the resource_limit_update details schema.
type ResourceLimitUpdateDetails struct {
	LimitName string                      `json:"limit_name"`
	Value     int                         `json:"value"`
	Previous  ResourceLimitUpdatePrevious `json:"previous"`
}

// ResourceLimitUpdatePrevious is a resource limit before its update.
type ResourceLimitUpdatePrevious struct {
	Value int `json:"value"`
}

// SigningKeyStatusChangeDetails is the signing_key_status_change details schema.
type SigningKeyStatusChangeDetails struct {
	KeyUsage string `json:"key_usage"`
	Status   string `json:"status"`
	// PubKeyID ties signed tokens or checkpoints to the key. It is set once the key leaves creating.
	PubKeyID   string `json:"pub_key_id,omitempty"`
	PluginType string `json:"plugin_type,omitempty"`
	// Previous is nil for a key that starts in its status, such as one created active.
	Previous *StatusPrevious `json:"previous,omitempty"`
}

// StatusPrevious is a resource's status before a change.
type StatusPrevious struct {
	Status string `json:"status"`
}

// LogClosedReason is why a root group's log was closed.
type LogClosedReason string

// LogClosedReason values.
const (
	LogClosedReasonRootDemoted   LogClosedReason = "root_demoted"
	LogClosedReasonTenantDeleted LogClosedReason = "tenant_deleted"
)

// LogClosedDetails is the audit_log.closed details schema.
type LogClosedDetails struct {
	Reason LogClosedReason `json:"reason"`
	// MigrationID is set for root_demoted.
	MigrationID string `json:"migration_id,omitempty"`
}
