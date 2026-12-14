package audit

import (
	"slices"
	"strings"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

// Action is a catalog action, category.verb in lower snake case. The category is the resource type, so every
// action on a resource sorts together.
type Action string

// Catalog actions. Each one has an entry in catalog and a constructor that builds its CreateAuditEventInput.
const (
	// Groups and workspaces.
	ActionGroupCreate                       Action = "group.create"
	ActionGroupUpdate                       Action = "group.update"
	ActionGroupDelete                       Action = "group.delete"
	ActionGroupMigrate                      Action = "group.migrate"
	ActionGroupMigratedOut                  Action = "group.migrated_out"
	ActionGroupMigratedIn                   Action = "group.migrated_in"
	ActionWorkspaceCreate                   Action = "workspace.create"
	ActionWorkspaceUpdate                   Action = "workspace.update"
	ActionWorkspaceDelete                   Action = "workspace.delete"
	ActionWorkspaceMigrate                  Action = "workspace.migrate"
	ActionWorkspaceLock                     Action = "workspace.lock"
	ActionWorkspaceUnlock                   Action = "workspace.unlock"
	ActionWorkspaceDependencyLockFileDelete Action = "workspace.dependency_lock_file_delete"
	ActionWorkspaceRoleBindingCreate        Action = "workspace_role_binding.create"
	ActionWorkspaceRoleBindingUpdate        Action = "workspace_role_binding.update"
	ActionWorkspaceRoleBindingDelete        Action = "workspace_role_binding.delete"
	ActionWorkspaceVCSProviderLinkCreate    Action = "workspace_vcs_provider_link.create"
	ActionWorkspaceVCSProviderLinkUpdate    Action = "workspace_vcs_provider_link.update"
	ActionWorkspaceVCSProviderLinkDelete    Action = "workspace_vcs_provider_link.delete"
	ActionStateVersionCreate                Action = "state_version.create"
	ActionConfigurationVersionUpload        Action = "configuration_version.upload"
	ActionVariableCreate                    Action = "variable.create"
	ActionVariableUpdate                    Action = "variable.update"
	ActionVariableDelete                    Action = "variable.delete"
	ActionVariableSet                       Action = "variable.set"
	ActionRunCreate                         Action = "run.create"
	ActionRunApply                          Action = "run.apply"
	ActionRunCancel                         Action = "run.cancel"
	ActionRunDiscard                        Action = "run.discard"
	ActionRunUndiscard                      Action = "run.undiscard"
	ActionRunAutoApplySet                   Action = "run.auto_apply_set"
	ActionRunNodeRetry                      Action = "run.node_retry"
	ActionRunGateApprove                    Action = "run_gate.approve"
	ActionRunGateReject                     Action = "run_gate.reject"
	ActionRunGateOverride                   Action = "run_gate.override"
	ActionJobClaim                          Action = "job.claim"
	ActionManagedIdentityCreate             Action = "managed_identity.create"
	ActionManagedIdentityUpdate             Action = "managed_identity.update"
	ActionManagedIdentityDelete             Action = "managed_identity.delete"
	ActionManagedIdentityAliasCreate        Action = "managed_identity.alias_create"
	ActionManagedIdentityAliasDelete        Action = "managed_identity.alias_delete"
	ActionManagedIdentityMove               Action = "managed_identity.move"
	ActionManagedIdentityAssign             Action = "managed_identity.assign"
	ActionManagedIdentityUnassign           Action = "managed_identity.unassign"
	ActionManagedIdentityCredentialsIssue   Action = "managed_identity.credentials_issue"
	ActionManagedIdentityAccessRuleCreate   Action = "managed_identity_access_rule.create"
	ActionManagedIdentityAccessRuleUpdate   Action = "managed_identity_access_rule.update"
	ActionManagedIdentityAccessRuleDelete   Action = "managed_identity_access_rule.delete"

	// Memberships, teams and roles.
	ActionNamespaceMembershipCreate Action = "namespace_membership.create"
	ActionNamespaceMembershipUpdate Action = "namespace_membership.update"
	ActionNamespaceMembershipDelete Action = "namespace_membership.delete"
	ActionTeamCreate                Action = "team.create"
	ActionTeamUpdate                Action = "team.update"
	ActionTeamDelete                Action = "team.delete"
	ActionTeamMemberAdd             Action = "team.member_add"
	ActionTeamMemberUpdate          Action = "team.member_update"
	ActionTeamMemberRemove          Action = "team.member_remove"
	ActionRoleCreate                Action = "role.create"
	ActionRoleUpdate                Action = "role.update"
	ActionRoleDelete                Action = "role.delete"

	// Service accounts and runners.
	ActionServiceAccountCreate                 Action = "service_account.create"
	ActionServiceAccountUpdate                 Action = "service_account.update"
	ActionServiceAccountDelete                 Action = "service_account.delete"
	ActionServiceAccountClientCredentialsReset Action = "service_account.client_credentials_reset"
	ActionServiceAccountLogin                  Action = "service_account.login"
	ActionRunnerCreate                         Action = "runner.create"
	ActionRunnerUpdate                         Action = "runner.update"
	ActionRunnerDelete                         Action = "runner.delete"
	ActionRunnerServiceAccountAssign           Action = "runner.service_account_assign"
	ActionRunnerServiceAccountUnassign         Action = "runner.service_account_unassign"
	ActionRunnerSessionCreate                  Action = "runner_session.create"

	// VCS and signing keys.
	ActionVCSProviderCreate          Action = "vcs_provider.create"
	ActionVCSProviderUpdate          Action = "vcs_provider.update"
	ActionVCSProviderDelete          Action = "vcs_provider.delete"
	ActionVCSProviderOAuthTokenReset Action = "vcs_provider.oauth_token_reset"
	ActionVCSProviderOAuthAuthorize  Action = "vcs_provider.oauth_authorize"
	ActionGPGKeyCreate               Action = "gpg_key.create"
	ActionGPGKeyDelete               Action = "gpg_key.delete"

	// Registries.
	ActionTerraformProviderCreate               Action = "terraform_provider.create"
	ActionTerraformProviderUpdate               Action = "terraform_provider.update"
	ActionTerraformProviderDelete               Action = "terraform_provider.delete"
	ActionTerraformProviderVersionCreate        Action = "terraform_provider_version.create"
	ActionTerraformProviderVersionUpload        Action = "terraform_provider_version.upload"
	ActionTerraformProviderVersionDelete        Action = "terraform_provider_version.delete"
	ActionTerraformProviderPlatformCreate       Action = "terraform_provider_platform.create"
	ActionTerraformProviderPlatformUpload       Action = "terraform_provider_platform.upload"
	ActionTerraformProviderPlatformDelete       Action = "terraform_provider_platform.delete"
	ActionTerraformProviderVersionMirrorCreate  Action = "terraform_provider_version_mirror.create"
	ActionTerraformProviderVersionMirrorDelete  Action = "terraform_provider_version_mirror.delete"
	ActionTerraformProviderPlatformMirrorCreate Action = "terraform_provider_platform_mirror.create"
	ActionTerraformProviderPlatformMirrorDelete Action = "terraform_provider_platform_mirror.delete"
	ActionTerraformModuleCreate                 Action = "terraform_module.create"
	ActionTerraformModuleUpdate                 Action = "terraform_module.update"
	ActionTerraformModuleDelete                 Action = "terraform_module.delete"
	ActionTerraformModuleVersionCreate          Action = "terraform_module_version.create"
	ActionTerraformModuleVersionUpload          Action = "terraform_module_version.upload"
	ActionTerraformModuleVersionDelete          Action = "terraform_module_version.delete"
	ActionTerraformModuleAttestationCreate      Action = "terraform_module_attestation.create"
	ActionTerraformModuleAttestationUpdate      Action = "terraform_module_attestation.update"
	ActionTerraformModuleAttestationDelete      Action = "terraform_module_attestation.delete"
	ActionPackageCreate                         Action = "package.create"
	ActionPackageUpdate                         Action = "package.update"
	ActionPackageDelete                         Action = "package.delete"
	ActionPackageVersionCreate                  Action = "package_version.create"
	ActionPackageVersionUpdate                  Action = "package_version.update"
	ActionPackageVersionDelete                  Action = "package_version.delete"
	ActionFederatedRegistryCreate               Action = "federated_registry.create"
	ActionFederatedRegistryUpdate               Action = "federated_registry.update"
	ActionFederatedRegistryDelete               Action = "federated_registry.delete"
	ActionFederatedRegistryTokensIssue          Action = "federated_registry.tokens_issue"

	// Policies.
	ActionPolicyCreate        Action = "policy.create"
	ActionPolicyUpdate        Action = "policy.update"
	ActionPolicyDelete        Action = "policy.delete"
	ActionCleanupPolicyCreate Action = "cleanup_policy.create"
	ActionCleanupPolicyUpdate Action = "cleanup_policy.update"
	ActionCleanupPolicyDelete Action = "cleanup_policy.delete"

	// Authentication and users.
	ActionUserLogin             Action = "user.login"
	ActionUserLogout            Action = "user.logout"
	ActionUserSessionRevoke     Action = "user_session.revoke"
	ActionUserAdminModeActivate Action = "user.admin_mode_activate"
	// ActionUserAdminModeDeactivate is a manual deactivation; expiry isn't an action.
	ActionUserAdminModeDeactivate Action = "user.admin_mode_deactivate"
	ActionUserCreate              Action = "user.create"
	ActionUserUpdate              Action = "user.update"
	ActionUserDelete              Action = "user.delete"
	ActionUserAdminStatusUpdate   Action = "user.admin_status_update"
	ActionUserPasswordSet         Action = "user.password_set"
	ActionSCIMTokenCreate         Action = "scim_token.create"

	// Platform and audit log. The category is the resource type, as for every other action, so the resource type
	// filter finds them.
	ActionMaintenanceModeEnable      Action = "maintenance_mode.enable"
	ActionMaintenanceModeDisable     Action = "maintenance_mode.disable"
	ActionAnnouncementCreate         Action = "announcement.create"
	ActionAnnouncementUpdate         Action = "announcement.update"
	ActionAnnouncementDelete         Action = "announcement.delete"
	ActionResourceLimitUpdate        Action = "resource_limit.update"
	ActionEmailSuppressionDelete     Action = "email_suppression.delete"
	ActionAsymSigningKeyStatusChange Action = "asym_signing_key.status_change"
	ActionAuditLogClosed             Action = "audit_log.closed"
	ActionAuditLogRecovered          Action = "audit_log.recovered"
	ActionUserAuditPIIErase          Action = "user.audit_pii_erase"
	ActionUserAuditPIIDecrypt        Action = "user.audit_pii_decrypt"
)

// logRouting names the log an action is written to.
type logRouting int

const (
	// rootGroupLog is the root group log of the event's namespace.
	rootGroupLog logRouting = iota + 1
	// systemLog is the system log, for resources with no namespace.
	systemLog
	// ownLog is the log the action is about, which may be any log, open or closed. Its events are appended
	// straight into that log, never queued through CreateAuditEvent and the outbox.
	ownLog
	// rootGroupOrSystemLog is the root group log of the event's namespace when it has one, and the system log
	// when it has none: a root group's delete, which has no parent to record it on, and shared runners.
	rootGroupOrSystemLog
)

// actionDefinition is one action's catalog entry.
type actionDefinition struct {
	// detailsSchema names the details schema new events for the action are written with. Pointing an action at
	// a new schema leaves its old one in place for the events already written with it.
	detailsSchema string
	// routing is the log the action is written to.
	routing logRouting
	// writesActivity is set for actions that write an activity event, preserving the activity feed. Their builders
	// supply one or set noActivity.
	writesActivity bool
}

// catalog is the event catalog for SchemaVersion.
var catalog = map[Action]actionDefinition{
	ActionGroupCreate:  {routing: rootGroupLog, detailsSchema: DetailsSchemaGroupCreate, writesActivity: true},
	ActionGroupUpdate:  {routing: rootGroupLog, detailsSchema: DetailsSchemaGroupUpdate, writesActivity: true},
	ActionGroupDelete:  {routing: rootGroupOrSystemLog, detailsSchema: DetailsSchemaDelete, writesActivity: true},
	ActionGroupMigrate: {routing: rootGroupLog, detailsSchema: DetailsSchemaMove, writesActivity: true},
	// A move to another tenant ends the moved group's history in its old log and starts it in its new one.
	ActionGroupMigratedOut:                  {routing: rootGroupLog, detailsSchema: DetailsSchemaMove},
	ActionGroupMigratedIn:                   {routing: rootGroupLog, detailsSchema: DetailsSchemaMove, writesActivity: true},
	ActionWorkspaceCreate:                   {routing: rootGroupLog, detailsSchema: DetailsSchemaWorkspaceCreate, writesActivity: true},
	ActionWorkspaceUpdate:                   {routing: rootGroupLog, detailsSchema: DetailsSchemaWorkspaceUpdate, writesActivity: true},
	ActionWorkspaceDelete:                   {routing: rootGroupLog, detailsSchema: DetailsSchemaDelete, writesActivity: true},
	ActionWorkspaceMigrate:                  {routing: rootGroupLog, detailsSchema: DetailsSchemaMove, writesActivity: true},
	ActionWorkspaceLock:                     {routing: rootGroupLog, detailsSchema: DetailsSchemaEmpty, writesActivity: true},
	ActionWorkspaceUnlock:                   {routing: rootGroupLog, detailsSchema: DetailsSchemaEmpty, writesActivity: true},
	ActionWorkspaceDependencyLockFileDelete: {routing: rootGroupLog, detailsSchema: DetailsSchemaEmpty},
	ActionWorkspaceRoleBindingCreate:        {routing: rootGroupLog, detailsSchema: DetailsSchemaRoleBinding, writesActivity: true},
	ActionWorkspaceRoleBindingUpdate:        {routing: rootGroupLog, detailsSchema: DetailsSchemaRoleBinding, writesActivity: true},
	ActionWorkspaceRoleBindingDelete:        {routing: rootGroupLog, detailsSchema: DetailsSchemaRoleBinding, writesActivity: true},
	ActionWorkspaceVCSProviderLinkCreate:    {routing: rootGroupLog, detailsSchema: DetailsSchemaVCSLink},
	ActionWorkspaceVCSProviderLinkUpdate:    {routing: rootGroupLog, detailsSchema: DetailsSchemaVCSLinkUpdate},
	ActionWorkspaceVCSProviderLinkDelete:    {routing: rootGroupLog, detailsSchema: DetailsSchemaDelete},
	ActionStateVersionCreate:                {routing: rootGroupLog, detailsSchema: DetailsSchemaStateVersionCreate, writesActivity: true},
	ActionConfigurationVersionUpload:        {routing: rootGroupLog, detailsSchema: DetailsSchemaUpload},
	ActionVariableCreate:                    {routing: rootGroupLog, detailsSchema: DetailsSchemaVariable, writesActivity: true},
	ActionVariableUpdate:                    {routing: rootGroupLog, detailsSchema: DetailsSchemaVariableUpdate, writesActivity: true},
	ActionVariableDelete:                    {routing: rootGroupLog, detailsSchema: DetailsSchemaDelete, writesActivity: true},
	ActionVariableSet:                       {routing: rootGroupLog, detailsSchema: DetailsSchemaVariableSet, writesActivity: true},
	ActionRunCreate:                         {routing: rootGroupLog, detailsSchema: DetailsSchemaRunCreate, writesActivity: true},
	ActionRunApply:                          {routing: rootGroupLog, detailsSchema: DetailsSchemaRunApply},
	ActionRunCancel:                         {routing: rootGroupLog, detailsSchema: DetailsSchemaRunCancel, writesActivity: true},
	ActionRunDiscard:                        {routing: rootGroupLog, detailsSchema: DetailsSchemaEmpty, writesActivity: true},
	ActionRunUndiscard:                      {routing: rootGroupLog, detailsSchema: DetailsSchemaEmpty, writesActivity: true},
	ActionRunAutoApplySet:                   {routing: rootGroupLog, detailsSchema: DetailsSchemaRunAutoApplySet, writesActivity: true},
	ActionRunNodeRetry:                      {routing: rootGroupLog, detailsSchema: DetailsSchemaRunNodeRetry, writesActivity: true},
	ActionRunGateApprove:                    {routing: rootGroupLog, detailsSchema: DetailsSchemaRunGateDecision, writesActivity: true},
	ActionRunGateReject:                     {routing: rootGroupLog, detailsSchema: DetailsSchemaRunGateDecision, writesActivity: true},
	ActionRunGateOverride:                   {routing: rootGroupLog, detailsSchema: DetailsSchemaRunGateDecision, writesActivity: true},
	ActionJobClaim:                          {routing: rootGroupLog, detailsSchema: DetailsSchemaJob},
	ActionManagedIdentityCreate:             {routing: rootGroupLog, detailsSchema: DetailsSchemaManagedIdentityCreate, writesActivity: true},
	ActionManagedIdentityUpdate:             {routing: rootGroupLog, detailsSchema: DetailsSchemaManagedIdentityUpdate, writesActivity: true},
	ActionManagedIdentityDelete:             {routing: rootGroupLog, detailsSchema: DetailsSchemaDelete, writesActivity: true},
	ActionManagedIdentityAliasCreate:        {routing: rootGroupLog, detailsSchema: DetailsSchemaEmpty, writesActivity: true},
	ActionManagedIdentityAliasDelete:        {routing: rootGroupLog, detailsSchema: DetailsSchemaDelete, writesActivity: true},
	ActionManagedIdentityMove:               {routing: rootGroupLog, detailsSchema: DetailsSchemaMove, writesActivity: true},
	ActionManagedIdentityAssign:             {routing: rootGroupLog, detailsSchema: DetailsSchemaEmpty, writesActivity: true},
	ActionManagedIdentityUnassign:           {routing: rootGroupLog, detailsSchema: DetailsSchemaEmpty, writesActivity: true},
	ActionManagedIdentityCredentialsIssue:   {routing: rootGroupLog, detailsSchema: DetailsSchemaJob},
	ActionManagedIdentityAccessRuleCreate:   {routing: rootGroupLog, detailsSchema: DetailsSchemaAccessRule, writesActivity: true},
	ActionManagedIdentityAccessRuleUpdate:   {routing: rootGroupLog, detailsSchema: DetailsSchemaAccessRule, writesActivity: true},
	ActionManagedIdentityAccessRuleDelete:   {routing: rootGroupLog, detailsSchema: DetailsSchemaDelete, writesActivity: true},

	ActionNamespaceMembershipCreate: {routing: rootGroupLog, detailsSchema: DetailsSchemaMembership, writesActivity: true},
	ActionNamespaceMembershipUpdate: {routing: rootGroupLog, detailsSchema: DetailsSchemaMembership, writesActivity: true},
	ActionNamespaceMembershipDelete: {routing: rootGroupLog, detailsSchema: DetailsSchemaMembership, writesActivity: true},
	// Teams and roles have no namespace, so they go to the system log. Their activity events have none either.
	ActionTeamCreate:       {routing: systemLog, detailsSchema: DetailsSchemaEmpty, writesActivity: true},
	ActionTeamUpdate:       {routing: systemLog, detailsSchema: DetailsSchemaChangedFields, writesActivity: true},
	ActionTeamDelete:       {routing: systemLog, detailsSchema: DetailsSchemaDelete},
	ActionTeamMemberAdd:    {routing: systemLog, detailsSchema: DetailsSchemaTeamMember, writesActivity: true},
	ActionTeamMemberUpdate: {routing: systemLog, detailsSchema: DetailsSchemaTeamMember, writesActivity: true},
	ActionTeamMemberRemove: {routing: systemLog, detailsSchema: DetailsSchemaTeamMember, writesActivity: true},
	ActionRoleCreate:       {routing: systemLog, detailsSchema: DetailsSchemaRole, writesActivity: true},
	ActionRoleUpdate:       {routing: systemLog, detailsSchema: DetailsSchemaRoleUpdate, writesActivity: true},
	ActionRoleDelete:       {routing: systemLog, detailsSchema: DetailsSchemaDelete},

	ActionServiceAccountCreate:                 {routing: rootGroupLog, detailsSchema: DetailsSchemaServiceAccount, writesActivity: true},
	ActionServiceAccountUpdate:                 {routing: rootGroupLog, detailsSchema: DetailsSchemaServiceAccountUpdate, writesActivity: true},
	ActionServiceAccountDelete:                 {routing: rootGroupLog, detailsSchema: DetailsSchemaDelete, writesActivity: true},
	ActionServiceAccountClientCredentialsReset: {routing: rootGroupLog, detailsSchema: DetailsSchemaExpiry},
	// Logins aren't activity feed items.
	ActionServiceAccountLogin: {routing: rootGroupLog, detailsSchema: DetailsSchemaServiceAccountLogin},
	// Shared runners have no group, so their actions go to the system log.
	ActionRunnerCreate:                 {routing: rootGroupOrSystemLog, detailsSchema: DetailsSchemaRunner, writesActivity: true},
	ActionRunnerUpdate:                 {routing: rootGroupOrSystemLog, detailsSchema: DetailsSchemaChangedFields, writesActivity: true},
	ActionRunnerDelete:                 {routing: rootGroupOrSystemLog, detailsSchema: DetailsSchemaDelete, writesActivity: true},
	ActionRunnerServiceAccountAssign:   {routing: rootGroupOrSystemLog, detailsSchema: DetailsSchemaEmpty},
	ActionRunnerServiceAccountUnassign: {routing: rootGroupOrSystemLog, detailsSchema: DetailsSchemaEmpty},
	ActionRunnerSessionCreate:          {routing: rootGroupOrSystemLog, detailsSchema: DetailsSchemaEmpty},

	ActionVCSProviderCreate:          {routing: rootGroupLog, detailsSchema: DetailsSchemaVCSProvider, writesActivity: true},
	ActionVCSProviderUpdate:          {routing: rootGroupLog, detailsSchema: DetailsSchemaChangedFields, writesActivity: true},
	ActionVCSProviderDelete:          {routing: rootGroupLog, detailsSchema: DetailsSchemaDelete, writesActivity: true},
	ActionVCSProviderOAuthTokenReset: {routing: rootGroupLog, detailsSchema: DetailsSchemaEmpty},
	ActionVCSProviderOAuthAuthorize:  {routing: rootGroupLog, detailsSchema: DetailsSchemaEmpty},
	ActionGPGKeyCreate:               {routing: rootGroupLog, detailsSchema: DetailsSchemaGPGKey, writesActivity: true},
	ActionGPGKeyDelete:               {routing: rootGroupLog, detailsSchema: DetailsSchemaGPGKey, writesActivity: true},

	ActionTerraformProviderCreate:               {routing: rootGroupLog, detailsSchema: DetailsSchemaRegistryResource, writesActivity: true},
	ActionTerraformProviderUpdate:               {routing: rootGroupLog, detailsSchema: DetailsSchemaRegistryResourceUpdate, writesActivity: true},
	ActionTerraformProviderDelete:               {routing: rootGroupLog, detailsSchema: DetailsSchemaDelete, writesActivity: true},
	ActionTerraformProviderVersionCreate:        {routing: rootGroupLog, detailsSchema: DetailsSchemaVersion, writesActivity: true},
	ActionTerraformProviderVersionUpload:        {routing: rootGroupLog, detailsSchema: DetailsSchemaUpload},
	ActionTerraformProviderVersionDelete:        {routing: rootGroupLog, detailsSchema: DetailsSchemaVersion},
	ActionTerraformProviderPlatformCreate:       {routing: rootGroupLog, detailsSchema: DetailsSchemaProviderPlatform},
	ActionTerraformProviderPlatformUpload:       {routing: rootGroupLog, detailsSchema: DetailsSchemaUpload},
	ActionTerraformProviderPlatformDelete:       {routing: rootGroupLog, detailsSchema: DetailsSchemaProviderPlatform},
	ActionTerraformProviderVersionMirrorCreate:  {routing: rootGroupLog, detailsSchema: DetailsSchemaProviderMirror, writesActivity: true},
	ActionTerraformProviderVersionMirrorDelete:  {routing: rootGroupLog, detailsSchema: DetailsSchemaProviderMirror, writesActivity: true},
	ActionTerraformProviderPlatformMirrorCreate: {routing: rootGroupLog, detailsSchema: DetailsSchemaProviderPlatform},
	ActionTerraformProviderPlatformMirrorDelete: {routing: rootGroupLog, detailsSchema: DetailsSchemaProviderPlatform},
	ActionTerraformModuleCreate:                 {routing: rootGroupLog, detailsSchema: DetailsSchemaTerraformModuleCreate, writesActivity: true},
	ActionTerraformModuleUpdate:                 {routing: rootGroupLog, detailsSchema: DetailsSchemaTerraformModuleUpdate, writesActivity: true},
	ActionTerraformModuleDelete:                 {routing: rootGroupLog, detailsSchema: DetailsSchemaDelete, writesActivity: true},
	ActionTerraformModuleVersionCreate:          {routing: rootGroupLog, detailsSchema: DetailsSchemaVersion, writesActivity: true},
	ActionTerraformModuleVersionUpload:          {routing: rootGroupLog, detailsSchema: DetailsSchemaUpload},
	ActionTerraformModuleVersionDelete:          {routing: rootGroupLog, detailsSchema: DetailsSchemaVersion},
	ActionTerraformModuleAttestationCreate:      {routing: rootGroupLog, detailsSchema: DetailsSchemaAttestation},
	ActionTerraformModuleAttestationUpdate:      {routing: rootGroupLog, detailsSchema: DetailsSchemaChangedFields},
	ActionTerraformModuleAttestationDelete:      {routing: rootGroupLog, detailsSchema: DetailsSchemaAttestation},
	ActionPackageCreate:                         {routing: rootGroupLog, detailsSchema: DetailsSchemaRegistryResource, writesActivity: true},
	ActionPackageUpdate:                         {routing: rootGroupLog, detailsSchema: DetailsSchemaRegistryResourceUpdate, writesActivity: true},
	ActionPackageDelete:                         {routing: rootGroupLog, detailsSchema: DetailsSchemaDelete, writesActivity: true},
	ActionPackageVersionCreate:                  {routing: rootGroupLog, detailsSchema: DetailsSchemaVersion, writesActivity: true},
	ActionPackageVersionUpdate:                  {routing: rootGroupLog, detailsSchema: DetailsSchemaPackageVersionUpdate, writesActivity: true},
	ActionPackageVersionDelete:                  {routing: rootGroupLog, detailsSchema: DetailsSchemaVersion, writesActivity: true},
	ActionFederatedRegistryCreate:               {routing: rootGroupLog, detailsSchema: DetailsSchemaFederatedRegistry, writesActivity: true},
	ActionFederatedRegistryUpdate:               {routing: rootGroupLog, detailsSchema: DetailsSchemaFederatedRegistryUpdate, writesActivity: true},
	ActionFederatedRegistryDelete:               {routing: rootGroupLog, detailsSchema: DetailsSchemaDelete, writesActivity: true},
	ActionFederatedRegistryTokensIssue:          {routing: rootGroupLog, detailsSchema: DetailsSchemaFederatedRegistryTokensIssue},

	ActionPolicyCreate:        {routing: rootGroupLog, detailsSchema: DetailsSchemaPolicy, writesActivity: true},
	ActionPolicyUpdate:        {routing: rootGroupLog, detailsSchema: DetailsSchemaPolicyUpdate, writesActivity: true},
	ActionPolicyDelete:        {routing: rootGroupLog, detailsSchema: DetailsSchemaDelete, writesActivity: true},
	ActionCleanupPolicyCreate: {routing: rootGroupLog, detailsSchema: DetailsSchemaCleanupPolicy, writesActivity: true},
	ActionCleanupPolicyUpdate: {routing: rootGroupLog, detailsSchema: DetailsSchemaCleanupPolicyUpdate, writesActivity: true},
	ActionCleanupPolicyDelete: {routing: rootGroupLog, detailsSchema: DetailsSchemaDelete, writesActivity: true},

	// Users have no namespace, so their actions go to the system log and write no activity event.
	ActionUserLogin:               {routing: systemLog, detailsSchema: DetailsSchemaUserLogin},
	ActionUserLogout:              {routing: systemLog, detailsSchema: DetailsSchemaEmpty},
	ActionUserSessionRevoke:       {routing: systemLog, detailsSchema: DetailsSchemaEmpty},
	ActionUserAdminModeActivate:   {routing: systemLog, detailsSchema: DetailsSchemaExpiry},
	ActionUserAdminModeDeactivate: {routing: systemLog, detailsSchema: DetailsSchemaEmpty},
	ActionUserCreate:              {routing: systemLog, detailsSchema: DetailsSchemaUserCreate},
	ActionUserUpdate:              {routing: systemLog, detailsSchema: DetailsSchemaUserUpdate},
	ActionUserDelete:              {routing: systemLog, detailsSchema: DetailsSchemaEmpty},
	ActionUserAdminStatusUpdate:   {routing: systemLog, detailsSchema: DetailsSchemaUserAdminStatusUpdate},
	ActionUserPasswordSet:         {routing: systemLog, detailsSchema: DetailsSchemaEmpty},
	ActionSCIMTokenCreate:         {routing: systemLog, detailsSchema: DetailsSchemaExpiry},

	ActionMaintenanceModeEnable:      {routing: systemLog, detailsSchema: DetailsSchemaEmpty},
	ActionMaintenanceModeDisable:     {routing: systemLog, detailsSchema: DetailsSchemaEmpty},
	ActionAnnouncementCreate:         {routing: systemLog, detailsSchema: DetailsSchemaEmpty},
	ActionAnnouncementUpdate:         {routing: systemLog, detailsSchema: DetailsSchemaChangedFields},
	ActionAnnouncementDelete:         {routing: systemLog, detailsSchema: DetailsSchemaEmpty},
	ActionResourceLimitUpdate:        {routing: systemLog, detailsSchema: DetailsSchemaResourceLimitUpdate},
	ActionEmailSuppressionDelete:     {routing: systemLog, detailsSchema: DetailsSchemaEmpty},
	ActionAsymSigningKeyStatusChange: {routing: systemLog, detailsSchema: DetailsSchemaSigningKeyStatusChange},
	// Written to a root's log in the transaction that closes it, so it is the log's last event apart from any
	// already in flight.
	ActionAuditLogClosed: {routing: rootGroupLog, detailsSchema: DetailsSchemaAuditLogClosed},
	// Written by restore recovery at the position right after the positions a database restore lost.
	ActionAuditLogRecovered: {routing: ownLog, detailsSchema: DetailsSchemaAuditLogRecovered},
	// A user's personal data erased. It names the destroyed key, never the person, so it has no targets.
	ActionUserAuditPIIErase: {routing: systemLog, detailsSchema: DetailsSchemaUserAuditPIIErase},
	// A system admin reading a user's personal data from one of their events.
	ActionUserAuditPIIDecrypt: {routing: systemLog, detailsSchema: DetailsSchemaUserAuditPIIDecrypt},
}

// Actions returns every catalog action, sorted.
func Actions() []Action {
	actions := make([]Action, 0, len(catalog))
	for action := range catalog {
		actions = append(actions, action)
	}
	slices.Sort(actions)
	return actions
}

// ActionsOnResource returns the catalog actions on the given resource type: those whose category, the part before
// the dot, is the type, as the catalog's naming convention makes it.
func ActionsOnResource(resourceType trn.Type) []Action {
	actions := []Action{}
	for _, action := range Actions() {
		if category, _, ok := strings.Cut(string(action), "."); ok && category == string(resourceType) {
			actions = append(actions, action)
		}
	}
	return actions
}

// IsValid reports whether the action is in the catalog.
func (a Action) IsValid() bool {
	_, ok := catalog[a]
	return ok
}
