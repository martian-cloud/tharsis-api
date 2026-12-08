package audit

import (
	"slices"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

// VCSProviderCreate records a VCS provider being created in its group.
func VCSProviderCreate(provider *models.VCSProvider) *CreateAuditEventInput {
	providerURL := provider.URL
	// Credentials in the URL's user info must not reach the log.
	providerURL.User = nil

	return &CreateAuditEventInput{
		action:        ActionVCSProviderCreate,
		namespacePath: provider.GetGroupPath(),
		targets:       []Target{vcsProviderTarget(provider)},
		details: &VCSProviderDetails{
			Type:               string(provider.Type),
			URL:                providerURL.String(),
			AutoCreateWebhooks: provider.AutoCreateWebhooks,
		},
		activity: &activityEvent{
			action:     models.ActionCreate,
			targetType: models.TargetVCSProvider,
			targetID:   provider.Metadata.ID,
		},
	}
}

// VCSProviderUpdate records an update to a VCS provider, naming the fields that changed from previous.
func VCSProviderUpdate(previous, updated *models.VCSProvider) *CreateAuditEventInput {
	var changed []string
	if previous.Name != updated.Name {
		changed = append(changed, "name")
	}
	if previous.Description != updated.Description {
		changed = append(changed, "description")
	}
	if previous.URL.String() != updated.URL.String() {
		changed = append(changed, "url")
	}
	if previous.OAuthClientID != updated.OAuthClientID {
		changed = append(changed, "oauth_client_id")
	}
	if previous.OAuthClientSecret != updated.OAuthClientSecret {
		changed = append(changed, "oauth_client_secret")
	}
	if previous.AutoCreateWebhooks != updated.AutoCreateWebhooks {
		changed = append(changed, "auto_create_webhooks")
	}

	return &CreateAuditEventInput{
		action:        ActionVCSProviderUpdate,
		namespacePath: updated.GetGroupPath(),
		targets:       []Target{vcsProviderTarget(updated)},
		details:       &ChangedFieldsDetails{ChangedFields: nonNilFields(changed)},
		activity: &activityEvent{
			action:     models.ActionUpdate,
			targetType: models.TargetVCSProvider,
			targetID:   updated.Metadata.ID,
		},
	}
}

// VCSProviderDelete records a VCS provider being deleted. force is the request's flag to delete the provider's
// workspace links with it.
func VCSProviderDelete(provider *models.VCSProvider, force bool) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:        ActionVCSProviderDelete,
		namespacePath: provider.GetGroupPath(),
		targets:       []Target{vcsProviderTarget(provider)},
		details:       &DeleteDetails{Force: force},
		activity: deleteChildActivity(models.TargetGroup, provider.GroupID,
			models.TargetVCSProvider, provider.Metadata.ID, provider.Name),
	}
}

// VCSProviderOAuthTokenReset records a VCS provider's OAuth tokens being cleared to restart the OAuth flow.
func VCSProviderOAuthTokenReset(provider *models.VCSProvider) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:        ActionVCSProviderOAuthTokenReset,
		namespacePath: provider.GetGroupPath(),
		targets:       []Target{vcsProviderTarget(provider)},
	}
}

// VCSProviderOAuthAuthorize records a VCS provider's OAuth flow completing: the provider stores new tokens and
// from then on acts with the VCS access of whoever authorized it at the VCS.
func VCSProviderOAuthAuthorize(provider *models.VCSProvider) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:        ActionVCSProviderOAuthAuthorize,
		namespacePath: provider.GetGroupPath(),
		targets:       []Target{vcsProviderTarget(provider)},
	}
}

// WorkspaceVCSProviderLinkCreate records a workspace being linked to a VCS provider. workspacePath is the
// linked workspace's full path.
func WorkspaceVCSProviderLinkCreate(
	link *models.WorkspaceVCSProviderLink,
	provider *models.VCSProvider,
	workspacePath string,
) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:        ActionWorkspaceVCSProviderLinkCreate,
		namespacePath: workspacePath,
		targets: []Target{
			{Type: trn.TypeWorkspaceVCSProviderLink, ID: link.Metadata.ID},
			vcsProviderTarget(provider),
		},
		details: vcsLinkDetails(link),
	}
}

// Bounds of the VCS link values recorded. The model validates the repository path's characters but not the
// lengths, which are truncated rather than failing the action.
const (
	maxVCSLinkPathLength   = 512
	maxVCSLinkBranchLength = 255
	maxVCSLinkGlobPatterns = 32
)

// vcsLinkDetails returns what in the repository can trigger the linked workspace's runs.
func vcsLinkDetails(link *models.WorkspaceVCSProviderLink) *VCSLinkDetails {
	details := &VCSLinkDetails{
		AutoSpeculativePlan: link.AutoSpeculativePlan,
		WebhookDisabled:     link.WebhookDisabled,
		RepositoryPath:      truncate(link.RepositoryPath, maxVCSLinkPathLength),
		Branch:              truncate(link.Branch, maxVCSLinkBranchLength),
	}
	if link.TagRegex != nil {
		details.TagRegex = *link.TagRegex
	}
	if link.ModuleDirectory != nil {
		details.ModuleDirectory = truncate(*link.ModuleDirectory, maxVCSLinkPathLength)
	}
	if len(link.GlobPatterns) > 0 {
		details.GlobPatterns = link.GlobPatterns[:min(len(link.GlobPatterns), maxVCSLinkGlobPatterns)]
	}
	return details
}

// WorkspaceVCSProviderLinkUpdate records an update to a workspace's VCS provider link: the fields that changed
// from previous, and the repository and branch after the update.
func WorkspaceVCSProviderLinkUpdate(
	previous, updated *models.WorkspaceVCSProviderLink,
	workspacePath string,
) *CreateAuditEventInput {
	var changed []string
	if previous.RepositoryPath != updated.RepositoryPath {
		changed = append(changed, "repository_path")
	}
	if previous.Branch != updated.Branch {
		changed = append(changed, "branch")
	}
	if !vcsLinkStringPtrEqual(previous.TagRegex, updated.TagRegex) {
		changed = append(changed, "tag_regex")
	}
	if !slices.Equal(previous.GlobPatterns, updated.GlobPatterns) {
		changed = append(changed, "glob_patterns")
	}
	if !vcsLinkStringPtrEqual(previous.ModuleDirectory, updated.ModuleDirectory) {
		changed = append(changed, "module_directory")
	}
	if previous.AutoSpeculativePlan != updated.AutoSpeculativePlan {
		changed = append(changed, "auto_speculative_plan")
	}
	if previous.WebhookDisabled != updated.WebhookDisabled {
		changed = append(changed, "webhook_disabled")
	}
	if !vcsLinkStringPtrEqual(previous.TokenHash, updated.TokenHash) ||
		!vcsLinkStringPtrEqual(previous.TokenNonce, updated.TokenNonce) {
		changed = append(changed, "webhook_token")
	}

	return &CreateAuditEventInput{
		action:        ActionWorkspaceVCSProviderLinkUpdate,
		namespacePath: workspacePath,
		targets:       []Target{{Type: trn.TypeWorkspaceVCSProviderLink, ID: updated.Metadata.ID}},
		details: &VCSLinkUpdateDetails{
			ChangedFields:  nonNilFields(changed),
			RepositoryPath: truncate(updated.RepositoryPath, maxVCSLinkPathLength),
			Branch:         truncate(updated.Branch, maxVCSLinkBranchLength),
		},
	}
}

// WorkspaceVCSProviderLinkDelete records a workspace's VCS provider link being deleted. force is the request's
// flag to delete the link even if its webhook can't be deleted.
func WorkspaceVCSProviderLinkDelete(
	link *models.WorkspaceVCSProviderLink,
	workspacePath string,
	force bool,
) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:        ActionWorkspaceVCSProviderLinkDelete,
		namespacePath: workspacePath,
		targets:       []Target{{Type: trn.TypeWorkspaceVCSProviderLink, ID: link.Metadata.ID}},
		details:       &DeleteDetails{Force: force},
	}
}

func vcsProviderTarget(provider *models.VCSProvider) Target {
	return Target{
		Type:      trn.TypeVCSProvider,
		ID:        provider.Metadata.ID,
		Name:      provider.Name,
		GroupPath: provider.GetGroupPath(),
	}
}

// vcsLinkStringPtrEqual reports whether a and b are both nil or point to equal strings.
func vcsLinkStringPtrEqual(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}
