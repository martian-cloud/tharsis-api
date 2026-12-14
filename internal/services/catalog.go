// Package services encapsulates the core business logic for Tharsis
package services

import (
	"context"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/gid"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models/types"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/activityevent"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/adminlogtail"
	agentsvc "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/agent"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/announcement"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/auditevent"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/auditproof"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/cleanuppolicy"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/cli"
	emailsvc "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/email"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/federatedregistry"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/gpgkey"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/group"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/job"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/maintenance"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/managedidentity"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/moduleregistry"
	namespacesvc "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/namespace"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/namespacemembership"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/packageregistry"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/policy"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/providermirror"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/providerregistry"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/resourcelimit"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/role"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/run"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/runner"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/scim"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/serviceaccount"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/signingkey"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/team"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/user"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/variable"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/vcs"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/version"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/workspace"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

// modelFetcherFunc defines a function type that retrieves a model by its identifier
// Used for both GID and TRN-based lookups across different resource types
type modelFetcherFunc func(ctx context.Context, value string) (models.Model, error)

// Catalog provides a unified interface for accessing all Tharsis resources
// by their Global ID (GID) or Tharsis Resource Name (TRN)
type Catalog struct {
	AgentService                     agentsvc.Service
	ActivityEventService             activityevent.Service
	AuditEventService                auditevent.Service
	AuditProofService                auditproof.Service
	AdminLogTailService              adminlogtail.Service
	AnnouncementService              announcement.Service
	CLIService                       cli.Service
	EmailService                     emailsvc.Service
	FederatedRegistryService         federatedregistry.Service
	GPGKeyService                    gpgkey.Service
	GroupService                     group.Service
	JobService                       job.Service
	MaintenanceModeService           maintenance.Service
	ManagedIdentityService           managedidentity.Service
	CleanupPolicyService             cleanuppolicy.Service
	NamespaceMembershipService       namespacemembership.Service
	PackageService                   packageregistry.Service
	PolicyService                    policy.Service
	NamespaceService                 namespacesvc.Service
	ResourceLimitService             resourcelimit.Service
	RoleService                      role.Service
	RunnerService                    runner.Service
	RunService                       run.Service
	SCIMService                      scim.Service
	ServiceAccountService            serviceaccount.Service
	SigningKeyService                signingkey.Service
	TeamService                      team.Service
	TerraformModuleRegistryService   moduleregistry.Service
	TerraformProviderMirrorService   providermirror.Service
	TerraformProviderRegistryService providerregistry.Service
	UserService                      user.Service
	VariableService                  variable.Service
	VCSService                       vcs.Service
	VersionService                   version.Service
	WorkspaceService                 workspace.Service
	dbClient                         *db.Client
	gidFetchers                      map[string]modelFetcherFunc
	trnFetchers                      map[trn.Type]modelFetcherFunc
}

// FetchModel retrieves a resource model by its Global ID (GID) or Tharsis Resource Name (TRN)
// A TRN is first resolved to an ID in the DB, so both forms end in the service's GetXByID
// and get the same permission check.
func (c *Catalog) FetchModel(ctx context.Context, value string) (models.Model, error) {
	if trn.IsTRN(value) {
		model, err := c.lookupModelByTRN(ctx, value)
		if err != nil {
			return nil, err
		}

		return c.gidFetchers[model.GetModelType().GIDCode()](ctx, model.GetID())
	}

	parsedGID, err := gid.ParseGlobalID(value)
	if err != nil {
		return nil, errors.Wrap(err, "invalid identifier format: value is neither a valid TRN nor GID")
	}

	// If the value is not a TRN, fetch it using the appropriate method
	fetchByID, ok := c.getModelFetcherByGIDCode(parsedGID.Code)
	if !ok {
		return nil, errors.New("unsupported resource type: GID with code '%s' cannot be resolved", parsedGID.Code, errors.WithErrorCode(errors.EInvalid))
	}

	return fetchByID(ctx, parsedGID.ID)
}

// FetchModelID extracts a model's unique identifier from either a GID or TRN.
// Like a GID, a TRN is not permission checked here; the service that receives the ID authorizes it.
func (c *Catalog) FetchModelID(ctx context.Context, value string) (string, error) {
	if trn.IsTRN(value) {
		model, err := c.lookupModelByTRN(ctx, value)
		if err != nil {
			return "", err
		}

		return model.GetID(), nil
	}

	parsedGID, err := gid.ParseGlobalID(value)
	if err != nil {
		return "", errors.Wrap(err, "invalid identifier format: failed to parse as GID")
	}

	return parsedGID.ID, nil
}

// Init registers all service-specific model fetchers for both GID and TRN identifiers.
// The DB client is used to resolve TRNs to IDs.
// Must be called after creating a Catalog instance to enable model resolution
func (c *Catalog) Init(dbClient *db.Client) {
	c.dbClient = dbClient

	// Add model fetchers
	// Methods are sorted alphabetically by service name

	// Announcement Service
	c.addModelFetchers(types.AnnouncementModelType,
		func(ctx context.Context, value string) (models.Model, error) {
			return c.AnnouncementService.GetAnnouncementByID(ctx, value)
		},
		func(ctx context.Context, value string) (models.Model, error) {
			return asModel(c.dbClient.Announcements.GetAnnouncementByTRN(ctx, value))
		},
	)

	// Audit Event Service
	c.addModelFetchers(types.AuditEventModelType,
		func(ctx context.Context, value string) (models.Model, error) {
			return c.AuditEventService.GetAuditEventByID(ctx, value)
		},
		func(ctx context.Context, value string) (models.Model, error) {
			return asModel(c.dbClient.AuditEvents.GetAuditEventByTRN(ctx, value))
		},
	)

	c.addModelFetchers(types.AuditLogModelType,
		func(ctx context.Context, value string) (models.Model, error) {
			return c.AuditEventService.GetAuditLogByID(ctx, value)
		},
		func(ctx context.Context, value string) (models.Model, error) {
			return asModel(c.dbClient.AuditLogs.GetAuditLogByTRN(ctx, value))
		},
	)

	// Email Service
	c.addModelFetchers(types.EmailOutboxItemModelType,
		func(ctx context.Context, value string) (models.Model, error) {
			return c.EmailService.GetOutboxItemByID(ctx, value)
		},
		func(ctx context.Context, value string) (models.Model, error) {
			return asModel(c.dbClient.EmailOutboxItems.GetOutboxItemByTRN(ctx, value))
		},
	)
	c.addModelFetchers(types.EmailRecipientModelType,
		func(ctx context.Context, value string) (models.Model, error) {
			return c.EmailService.GetRecipientByID(ctx, value)
		},
		func(ctx context.Context, value string) (models.Model, error) {
			return asModel(c.dbClient.EmailRecipients.GetRecipientByTRN(ctx, value))
		},
	)
	c.addModelFetchers(types.EmailSuppressionModelType,
		func(ctx context.Context, value string) (models.Model, error) {
			return c.EmailService.GetSuppressionByID(ctx, value)
		},
		func(ctx context.Context, value string) (models.Model, error) {
			return asModel(c.dbClient.EmailSuppressions.GetSuppressionByTRN(ctx, value))
		},
	)

	// Federated Registry Service
	c.addModelFetchers(types.FederatedRegistryModelType,
		func(ctx context.Context, value string) (models.Model, error) {
			return c.FederatedRegistryService.GetFederatedRegistryByID(ctx, value)
		},
		func(ctx context.Context, value string) (models.Model, error) {
			return asModel(c.dbClient.FederatedRegistries.GetFederatedRegistryByTRN(ctx, value))
		},
	)

	// GPG Key Service
	c.addModelFetchers(types.GPGKeyModelType,
		func(ctx context.Context, value string) (models.Model, error) {
			return c.GPGKeyService.GetGPGKeyByID(ctx, value)
		},
		func(ctx context.Context, value string) (models.Model, error) {
			return asModel(c.dbClient.GPGKeys.GetGPGKeyByTRN(ctx, value))
		},
	)

	// Group Service
	c.addModelFetchers(types.GroupModelType,
		func(ctx context.Context, value string) (models.Model, error) {
			return c.GroupService.GetGroupByID(ctx, value)
		},
		func(ctx context.Context, value string) (models.Model, error) {
			return asModel(c.dbClient.Groups.GetGroupByTRN(ctx, value))
		},
	)

	c.addModelFetchers(types.NamespaceMembershipModelType,
		func(ctx context.Context, value string) (models.Model, error) {
			return c.NamespaceMembershipService.GetNamespaceMembershipByID(ctx, value)
		},
		func(ctx context.Context, value string) (models.Model, error) {
			return asModel(c.dbClient.NamespaceMemberships.GetNamespaceMembershipByTRN(ctx, value))
		},
	)

	// Job Service
	c.addModelFetchers(types.JobModelType,
		func(ctx context.Context, value string) (models.Model, error) {
			return c.JobService.GetJobByID(ctx, value)
		},
		func(ctx context.Context, value string) (models.Model, error) {
			return asModel(c.dbClient.Jobs.GetJobByTRN(ctx, value))
		},
	)

	// Managed Identity Service
	c.addModelFetchers(types.ManagedIdentityModelType,
		func(ctx context.Context, value string) (models.Model, error) {
			return c.ManagedIdentityService.GetManagedIdentityByID(ctx, value)
		},
		func(ctx context.Context, value string) (models.Model, error) {
			return asModel(c.dbClient.ManagedIdentities.GetManagedIdentityByTRN(ctx, value))
		},
	)

	c.addModelFetchers(types.ManagedIdentityAccessRuleModelType,
		func(ctx context.Context, value string) (models.Model, error) {
			return c.ManagedIdentityService.GetManagedIdentityAccessRuleByID(ctx, value)
		},
		func(ctx context.Context, value string) (models.Model, error) {
			return asModel(c.dbClient.ManagedIdentities.GetManagedIdentityAccessRuleByTRN(ctx, value))
		},
	)

	// Policy Service
	c.addModelFetchers(types.PolicyModelType,
		func(ctx context.Context, value string) (models.Model, error) {
			return c.PolicyService.GetPolicyByID(ctx, value)
		},
		func(ctx context.Context, value string) (models.Model, error) {
			return asModel(c.dbClient.Policies.GetPolicyByTRN(ctx, value))
		},
	)

	// Package Service
	c.addModelFetchers(types.PackageModelType,
		func(ctx context.Context, value string) (models.Model, error) {
			return c.PackageService.GetPackageByID(ctx, value)
		},
		func(ctx context.Context, value string) (models.Model, error) {
			return asModel(c.dbClient.Packages.GetPackageByTRN(ctx, value))
		},
	)

	c.addModelFetchers(types.PackageVersionModelType,
		func(ctx context.Context, value string) (models.Model, error) {
			return c.PackageService.GetPackageVersionByID(ctx, value)
		},
		func(ctx context.Context, value string) (models.Model, error) {
			return asModel(c.dbClient.PackageVersions.GetPackageVersionByTRN(ctx, value))
		},
	)

	// Namespace Cleanup Policy Service
	c.addModelFetchers(types.CleanupPolicyModelType,
		func(ctx context.Context, value string) (models.Model, error) {
			return c.CleanupPolicyService.GetCleanupPolicyByID(ctx, value)
		},
		func(ctx context.Context, value string) (models.Model, error) {
			return asModel(c.dbClient.CleanupPolicies.GetCleanupPolicyByTRN(ctx, value))
		},
	)

	// Role Service
	c.addModelFetchers(types.RoleModelType,
		func(ctx context.Context, value string) (models.Model, error) {
			return c.RoleService.GetRoleByID(ctx, value)
		},
		func(ctx context.Context, value string) (models.Model, error) {
			return asModel(c.dbClient.Roles.GetRoleByTRN(ctx, value))
		},
	)

	c.addModelFetchers(types.RunModelType,
		func(ctx context.Context, value string) (models.Model, error) {
			return c.RunService.GetRunByID(ctx, value)
		},
		func(ctx context.Context, value string) (models.Model, error) {
			return asModel(c.dbClient.Runs.GetRunByTRN(ctx, value))
		},
	)

	// Run Gate Service (part of the Run Service)
	c.addModelFetchers(types.RunGateModelType,
		func(ctx context.Context, value string) (models.Model, error) {
			return c.RunService.GetRunGateByID(ctx, value)
		},
		func(ctx context.Context, value string) (models.Model, error) {
			return asModel(c.dbClient.RunGates.GetRunGateByTRN(ctx, value))
		},
	)

	c.addModelFetchers(types.RunGateApprovalModelType,
		func(ctx context.Context, value string) (models.Model, error) {
			return c.RunService.GetRunGateApprovalByID(ctx, value)
		},
		func(ctx context.Context, value string) (models.Model, error) {
			return asModel(c.dbClient.RunGateApprovals.GetRunGateApprovalByTRN(ctx, value))
		},
	)

	// Runner Service
	c.addModelFetchers(types.RunnerModelType,
		func(ctx context.Context, value string) (models.Model, error) {
			return c.RunnerService.GetRunnerByID(ctx, value)
		},
		func(ctx context.Context, value string) (models.Model, error) {
			return asModel(c.dbClient.Runners.GetRunnerByTRN(ctx, value))
		},
	)

	c.addModelFetchers(types.RunnerSessionModelType,
		func(ctx context.Context, value string) (models.Model, error) {
			return c.RunnerService.GetRunnerSessionByID(ctx, value)
		},
		func(ctx context.Context, value string) (models.Model, error) {
			return asModel(c.dbClient.RunnerSessions.GetRunnerSessionByTRN(ctx, value))
		},
	)

	// Service Account Service
	c.addModelFetchers(types.ServiceAccountModelType,
		func(ctx context.Context, value string) (models.Model, error) {
			return c.ServiceAccountService.GetServiceAccountByID(ctx, value)
		},
		func(ctx context.Context, value string) (models.Model, error) {
			return asModel(c.dbClient.ServiceAccounts.GetServiceAccountByTRN(ctx, value))
		},
	)

	// Team Service
	c.addModelFetchers(types.TeamModelType,
		func(ctx context.Context, value string) (models.Model, error) {
			return c.TeamService.GetTeamByID(ctx, value)
		},
		func(ctx context.Context, value string) (models.Model, error) {
			return asModel(c.dbClient.Teams.GetTeamByTRN(ctx, value))
		},
	)

	// Terraform Module Registry Service
	c.addModelFetchers(types.TerraformModuleModelType,
		func(ctx context.Context, value string) (models.Model, error) {
			return c.TerraformModuleRegistryService.GetModuleByID(ctx, value)
		},
		func(ctx context.Context, value string) (models.Model, error) {
			return asModel(c.dbClient.TerraformModules.GetModuleByTRN(ctx, value))
		},
	)

	c.addModelFetchers(types.TerraformModuleVersionModelType,
		func(ctx context.Context, value string) (models.Model, error) {
			return c.TerraformModuleRegistryService.GetModuleVersionByID(ctx, value)
		},
		func(ctx context.Context, value string) (models.Model, error) {
			return asModel(c.dbClient.TerraformModuleVersions.GetModuleVersionByTRN(ctx, value))
		},
	)

	c.addModelFetchers(types.TerraformModuleAttestationModelType,
		func(ctx context.Context, value string) (models.Model, error) {
			return c.TerraformModuleRegistryService.GetModuleAttestationByID(ctx, value)
		},
		func(ctx context.Context, value string) (models.Model, error) {
			return asModel(c.dbClient.TerraformModuleAttestations.GetModuleAttestationByTRN(ctx, value))
		},
	)

	// Terraform Provider Mirror Service
	c.addModelFetchers(types.TerraformProviderVersionMirrorModelType,
		func(ctx context.Context, value string) (models.Model, error) {
			return c.TerraformProviderMirrorService.GetProviderVersionMirrorByID(ctx, value)
		},
		func(ctx context.Context, value string) (models.Model, error) {
			return asModel(c.dbClient.TerraformProviderVersionMirrors.GetVersionMirrorByTRN(ctx, value))
		},
	)

	c.addModelFetchers(types.TerraformProviderPlatformMirrorModelType,
		func(ctx context.Context, value string) (models.Model, error) {
			return c.TerraformProviderMirrorService.GetProviderPlatformMirrorByID(ctx, value)
		},
		func(ctx context.Context, value string) (models.Model, error) {
			return asModel(c.dbClient.TerraformProviderPlatformMirrors.GetPlatformMirrorByTRN(ctx, value))
		},
	)

	// Terraform Provider Registry Service
	c.addModelFetchers(types.TerraformProviderModelType,
		func(ctx context.Context, value string) (models.Model, error) {
			return c.TerraformProviderRegistryService.GetProviderByID(ctx, value)
		},
		func(ctx context.Context, value string) (models.Model, error) {
			return asModel(c.dbClient.TerraformProviders.GetProviderByTRN(ctx, value))
		},
	)

	c.addModelFetchers(types.TerraformProviderVersionModelType,
		func(ctx context.Context, value string) (models.Model, error) {
			return c.TerraformProviderRegistryService.GetProviderVersionByID(ctx, value)
		},
		func(ctx context.Context, value string) (models.Model, error) {
			return asModel(c.dbClient.TerraformProviderVersions.GetProviderVersionByTRN(ctx, value))
		},
	)

	c.addModelFetchers(types.TerraformProviderPlatformModelType,
		func(ctx context.Context, value string) (models.Model, error) {
			return c.TerraformProviderRegistryService.GetProviderPlatformByID(ctx, value)
		},
		func(ctx context.Context, value string) (models.Model, error) {
			return asModel(c.dbClient.TerraformProviderPlatforms.GetProviderPlatformByTRN(ctx, value))
		},
	)

	// User Service
	c.addModelFetchers(types.UserModelType,
		func(ctx context.Context, value string) (models.Model, error) {
			return c.UserService.GetUserByID(ctx, value)
		},
		func(ctx context.Context, value string) (models.Model, error) {
			return asModel(c.dbClient.Users.GetUserByTRN(ctx, value))
		},
	)

	// User Session - UserSession supports TRN resolution
	c.addModelFetchers(types.UserSessionModelType,
		func(ctx context.Context, value string) (models.Model, error) {
			return c.UserService.GetUserSessionByID(ctx, value)
		},
		func(ctx context.Context, value string) (models.Model, error) {
			return asModel(c.dbClient.UserSessions.GetUserSessionByTRN(ctx, value))
		},
	)

	// Namespace Favorite
	c.addModelFetchers(types.NamespaceFavoriteModelType,
		func(ctx context.Context, value string) (models.Model, error) {
			return c.UserService.GetNamespaceFavoriteByID(ctx, value)
		},
		func(ctx context.Context, value string) (models.Model, error) {
			return asModel(c.dbClient.NamespaceFavorites.GetNamespaceFavoriteByTRN(ctx, value))
		},
	)

	// Variable Service
	c.addModelFetchers(types.VariableModelType,
		func(ctx context.Context, value string) (models.Model, error) {
			return c.VariableService.GetVariableByID(ctx, value)
		},
		func(ctx context.Context, value string) (models.Model, error) {
			return asModel(c.dbClient.Variables.GetVariableByTRN(ctx, value))
		},
	)

	c.addModelFetchers(types.VariableVersionModelType,
		func(ctx context.Context, value string) (models.Model, error) {
			return c.VariableService.GetVariableVersionByID(ctx, value, false) // No sensitive vars
		},
		func(ctx context.Context, value string) (models.Model, error) {
			return asModel(c.dbClient.VariableVersions.GetVariableVersionByTRN(ctx, value))
		},
	)

	// VCS Provider Service
	c.addModelFetchers(types.VCSProviderModelType,
		func(ctx context.Context, value string) (models.Model, error) {
			return c.VCSService.GetVCSProviderByID(ctx, value)
		},
		func(ctx context.Context, value string) (models.Model, error) {
			return asModel(c.dbClient.VCSProviders.GetProviderByTRN(ctx, value))
		},
	)

	c.addModelFetchers(types.WorkspaceVCSProviderLinkModelType,
		func(ctx context.Context, value string) (models.Model, error) {
			return c.VCSService.GetWorkspaceVCSProviderLinkByID(ctx, value)
		},
		func(ctx context.Context, value string) (models.Model, error) {
			return asModel(c.dbClient.WorkspaceVCSProviderLinks.GetLinkByTRN(ctx, value))
		},
	)

	c.addModelFetchers(types.VCSEventModelType,
		func(ctx context.Context, value string) (models.Model, error) {
			return c.VCSService.GetVCSEventByID(ctx, value)
		},
		func(ctx context.Context, value string) (models.Model, error) {
			return asModel(c.dbClient.VCSEvents.GetEventByTRN(ctx, value))
		},
	)

	// Workspace Service
	c.addModelFetchers(types.ConfigurationVersionModelType,
		func(ctx context.Context, value string) (models.Model, error) {
			return c.WorkspaceService.GetConfigurationVersionByID(ctx, value)
		},
		func(ctx context.Context, value string) (models.Model, error) {
			return asModel(c.dbClient.ConfigurationVersions.GetConfigurationVersionByTRN(ctx, value))
		},
	)

	c.addModelFetchers(types.StateVersionModelType,
		func(ctx context.Context, value string) (models.Model, error) {
			return c.WorkspaceService.GetStateVersionByID(ctx, value)
		},
		func(ctx context.Context, value string) (models.Model, error) {
			return asModel(c.dbClient.StateVersions.GetStateVersionByTRN(ctx, value))
		},
	)

	c.addModelFetchers(types.StateVersionOutputModelType,
		func(ctx context.Context, value string) (models.Model, error) {
			return c.WorkspaceService.GetStateVersionOutputByID(ctx, value)
		},
		func(ctx context.Context, value string) (models.Model, error) {
			return asModel(c.dbClient.StateVersionOutputs.GetStateVersionOutputByTRN(ctx, value))
		},
	)

	c.addModelFetchers(types.WorkspaceModelType,
		func(ctx context.Context, value string) (models.Model, error) {
			return c.WorkspaceService.GetWorkspaceByID(ctx, value)
		},
		func(ctx context.Context, value string) (models.Model, error) {
			return asModel(c.dbClient.Workspaces.GetWorkspaceByTRN(ctx, value))
		},
	)

	c.addModelFetchers(types.WorkspaceRoleBindingModelType,
		func(ctx context.Context, value string) (models.Model, error) {
			return c.WorkspaceService.GetWorkspaceRoleBindingByID(ctx, value)
		},
		func(ctx context.Context, value string) (models.Model, error) {
			return asModel(c.dbClient.WorkspaceRoleBindings.GetWorkspaceRoleBindingByTRN(ctx, value))
		},
	)

	c.addModelFetchers(types.WorkspaceAssessmentModelType,
		func(ctx context.Context, value string) (models.Model, error) {
			return c.WorkspaceService.GetWorkspaceAssessmentByID(ctx, value)
		},
		func(ctx context.Context, value string) (models.Model, error) {
			return asModel(c.dbClient.WorkspaceAssessments.GetWorkspaceAssessmentByTRN(ctx, value))
		},
	)

	c.addModelFetchers(types.LockedTerraformProviderModelType,
		func(ctx context.Context, value string) (models.Model, error) {
			return c.WorkspaceService.GetLockedTerraformProviderByID(ctx, value)
		},
		func(ctx context.Context, value string) (models.Model, error) {
			return asModel(c.dbClient.LockedTerraformProviders.GetLockedTerraformProviderByTRN(ctx, value))
		},
	)

	// Agent Session
	c.addModelFetchers(types.AgentSessionModelType,
		func(ctx context.Context, value string) (models.Model, error) {
			return c.AgentService.GetAgentSessionByID(ctx, value)
		},
		func(ctx context.Context, value string) (models.Model, error) {
			return asModel(c.dbClient.AgentSessions.GetAgentSessionByTRN(ctx, value))
		},
	)

	// Agent Session Run
	c.addModelFetchers(types.AgentSessionRunModelType,
		func(ctx context.Context, value string) (models.Model, error) {
			return c.AgentService.GetAgentSessionRunByID(ctx, value)
		},
		func(ctx context.Context, value string) (models.Model, error) {
			return asModel(c.dbClient.AgentSessionRuns.GetAgentSessionRunByTRN(ctx, value))
		},
	)
}

// lookupModelByTRN looks up the TRN in the DB without a permission check.
func (c *Catalog) lookupModelByTRN(ctx context.Context, value string) (models.Model, error) {
	// Don't let an anonymous caller probe for resources
	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	parsed, err := trn.ParseAny(value)
	if err != nil {
		return nil, errors.Wrap(err, "invalid TRN format", errors.WithErrorCode(errors.EInvalid))
	}

	lookup, ok := c.getModelFetcherByTRNType(parsed.Type())
	if !ok {
		return nil, errors.New("unsupported resource type: TRN with model type '%s' cannot be resolved", parsed.Type(), errors.WithErrorCode(errors.EInvalid))
	}

	model, err := lookup(ctx, value)
	if err != nil {
		return nil, err
	}

	if model == nil {
		return nil, caller.UnauthorizedError(ctx, false)
	}

	return model, nil
}

// addModelFetchers registers a pair of fetcher functions for a specific model type
// Maps the GID fetcher to the model's GID code and the TRN lookup (a DB query) to the model's TRN type
func (c *Catalog) addModelFetchers(modelType types.ModelType, fetchByGID, fetchByTRN modelFetcherFunc) {
	if c.gidFetchers == nil {
		c.gidFetchers = make(map[string]modelFetcherFunc)
	}

	if c.trnFetchers == nil {
		c.trnFetchers = make(map[trn.Type]modelFetcherFunc)
	}

	c.gidFetchers[modelType.GIDCode()] = fetchByGID
	c.trnFetchers[modelType.TRNType()] = fetchByTRN
}

// getModelFetcherByTRNType retrieves the TRN-based fetcher function for a given TRN type.
// Returns the fetcher function and a boolean indicating if the model type is supported.
func (c *Catalog) getModelFetcherByTRNType(trnType trn.Type) (modelFetcherFunc, bool) {
	fetcher, ok := c.trnFetchers[trnType]
	return fetcher, ok
}

// getModelFetcherByGIDCode retrieves the GID-based fetcher function for a given GID code
// Returns the fetcher function and a boolean indicating if the GID code is supported
func (c *Catalog) getModelFetcherByGIDCode(gidCode string) (modelFetcherFunc, bool) {
	fetcher, ok := c.gidFetchers[gidCode]
	return fetcher, ok
}

// asModel converts a DB result to a models.Model. A typed nil pointer (no row) becomes a nil
// interface so callers can check it with == nil.
func asModel[T models.Model](model T, err error) (models.Model, error) {
	var zero T
	if any(model) == any(zero) {
		return nil, err
	}

	return model, err
}
