// Package models package
package models

import (
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/gid"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models/types"
)

var _ Model = (*ActivityEvent)(nil)

// ActivityEventAction represents the type of action.
type ActivityEventAction string

// ActivityEventAction Types
const (
	ActionAdd              ActivityEventAction = "ADD"
	ActionAddMember        ActivityEventAction = "ADD_MEMBER"
	ActionCreateMembership ActivityEventAction = "CREATE_MEMBERSHIP"
	ActionApply            ActivityEventAction = "APPLY"
	// ActionCancel is retained for historical run-cancel activity events; new run
	// state changes (cancel, discard) are recorded as ActionUpdate with an
	// ActivityEventUpdateRunPayload.
	ActionCancel              ActivityEventAction = "CANCEL"
	ActionCreate              ActivityEventAction = "CREATE"
	ActionDeleteChildResource ActivityEventAction = "DELETE_CHILD_RESOURCE"
	ActionLock                ActivityEventAction = "LOCK"
	ActionMigrate             ActivityEventAction = "MIGRATE"
	ActionRemove              ActivityEventAction = "REMOVE"
	ActionRemoveMember        ActivityEventAction = "REMOVE_MEMBER"
	ActionRemoveMembership    ActivityEventAction = "REMOVE_MEMBERSHIP"
	ActionSetVariables        ActivityEventAction = "SET_VARIABLES"
	ActionUnlock              ActivityEventAction = "UNLOCK"
	ActionUpdate              ActivityEventAction = "UPDATE"
	ActionUpdateMember        ActivityEventAction = "UPDATE_MEMBER"
)

// ActivityEventTargetType represents the type of the target of the action.
type ActivityEventTargetType string

// ActivityEventTargetType Values
const (
	TargetGPGKey                         ActivityEventTargetType = "GPG_KEY"
	TargetGroup                          ActivityEventTargetType = "GROUP"
	TargetManagedIdentity                ActivityEventTargetType = "MANAGED_IDENTITY"
	TargetManagedIdentityAccessRule      ActivityEventTargetType = "MANAGED_IDENTITY_ACCESS_RULE"
	TargetNamespaceMembership            ActivityEventTargetType = "NAMESPACE_MEMBERSHIP"
	TargetRun                            ActivityEventTargetType = "RUN"
	TargetRunner                         ActivityEventTargetType = "RUNNER"
	TargetServiceAccount                 ActivityEventTargetType = "SERVICE_ACCOUNT"
	TargetStateVersion                   ActivityEventTargetType = "STATE_VERSION"
	TargetTeam                           ActivityEventTargetType = "TEAM"
	TargetTerraformProvider              ActivityEventTargetType = "TERRAFORM_PROVIDER"
	TargetTerraformProviderVersion       ActivityEventTargetType = "TERRAFORM_PROVIDER_VERSION"
	TargetTerraformProviderVersionMirror ActivityEventTargetType = "TERRAFORM_PROVIDER_VERSION_MIRROR"
	TargetTerraformModule                ActivityEventTargetType = "TERRAFORM_MODULE"
	TargetTerraformModuleVersion         ActivityEventTargetType = "TERRAFORM_MODULE_VERSION"
	TargetVariable                       ActivityEventTargetType = "VARIABLE"
	TargetVCSProvider                    ActivityEventTargetType = "VCS_PROVIDER"
	TargetWorkspace                      ActivityEventTargetType = "WORKSPACE"
	TargetRole                           ActivityEventTargetType = "ROLE"
	TargetFederatedRegistry              ActivityEventTargetType = "FEDERATED_REGISTRY"
	TargetPackage                        ActivityEventTargetType = "PACKAGE"
	TargetPackageVersion                 ActivityEventTargetType = "PACKAGE_VERSION"
	TargetPolicy                         ActivityEventTargetType = "POLICY"
	TargetRunGate                        ActivityEventTargetType = "RUN_GATE"
	TargetCleanupPolicy                  ActivityEventTargetType = "CLEANUP_POLICY"
	TargetWorkspaceRoleBinding           ActivityEventTargetType = "WORKSPACE_ROLE_BINDING"
)

// ActivityEventCreateNamespaceMembershipPayload helps with custom
// payloads for activity events for namespace memberships.
type ActivityEventCreateNamespaceMembershipPayload struct {
	UserID           *string `json:"userId"`
	ServiceAccountID *string `json:"serviceAccountId"`
	TeamID           *string `json:"teamId"`
	Role             string  `json:"role"`
}

// ActivityEventUpdateNamespaceMembershipPayload helps with custom
// payloads for activity events for namespace memberships.
type ActivityEventUpdateNamespaceMembershipPayload struct {
	PrevRole string `json:"prevRole"`
	NewRole  string `json:"newRole"`
}

// ActivityEventRunUpdateType enumerates the kinds of update recorded in an
// ActivityEventUpdateRunPayload. Status deltas aren't used because some updates
// (e.g. a graceful cancel of a running job) don't change the run status right away.
type ActivityEventRunUpdateType string

// ActivityEventRunUpdateType values.
const (
	RunUpdateTypeCancel           ActivityEventRunUpdateType = "cancel"
	RunUpdateTypeDiscard          ActivityEventRunUpdateType = "discard"
	RunUpdateTypeUndiscard        ActivityEventRunUpdateType = "undiscard"
	RunUpdateTypeEnableAutoApply  ActivityEventRunUpdateType = "enable_auto_apply"
	RunUpdateTypeDisableAutoApply ActivityEventRunUpdateType = "disable_auto_apply"
	RunUpdateTypeRetry            ActivityEventRunUpdateType = "retry"
)

// ActivityEventUpdateRunPayload is the custom payload for a run update activity
// event, recording which kind of update occurred (e.g. cancel or discard). NodePath
// identifies the run node the update applies to (e.g. "plan" or "apply") for updates
// that target a specific node, such as a retry; it is omitted for run-level updates.
type ActivityEventUpdateRunPayload struct {
	Type     string  `json:"type"`
	NodePath *string `json:"nodePath,omitempty"`
}

// ActivityEventRunGateUpdateType identifies the kind of run gate update.
type ActivityEventRunGateUpdateType string

// ActivityEventRunGateUpdateType values.
const (
	RunGateUpdateTypeApprove  ActivityEventRunGateUpdateType = "approve"
	RunGateUpdateTypeReject   ActivityEventRunGateUpdateType = "reject"
	RunGateUpdateTypeOverride ActivityEventRunGateUpdateType = "override"
)

// ActivityEventUpdateRunGatePayload is the custom payload for a run gate update
// activity event, recording the decision type and optional comment.
type ActivityEventUpdateRunGatePayload struct {
	Type    ActivityEventRunGateUpdateType `json:"type"`
	Comment *string                        `json:"comment,omitempty"`
}

// ActivityEventRemoveNamespaceMembershipPayload helps with custom
// payloads for activity events for namespace memberships.
type ActivityEventRemoveNamespaceMembershipPayload struct {
	UserID           *string `json:"userId"`
	ServiceAccountID *string `json:"serviceAccountId"`
	TeamID           *string `json:"teamId"`
}

// ActivityEventDeleteChildResourcePayload holds information about the resource that was deleted.
// The target ID and target type of the associated activity event will be that of the group
// (or workspace for a workspace-level variable) the resource was in.
type ActivityEventDeleteChildResourcePayload struct {
	Name string `json:"name"`
	ID   string `json:"id"`
	Type string `json:"type"`
}

// ActivityEventAddTeamMemberPayload is the custom payload for adding a user to a team
type ActivityEventAddTeamMemberPayload struct {
	UserID     *string `json:"userId"`
	Maintainer bool    `json:"maintainer"`
}

// ActivityEventRemoveTeamMemberPayload is the custom payload for removing a user from a team
type ActivityEventRemoveTeamMemberPayload struct {
	UserID *string `json:"userId"`
}

// ActivityEventUpdateTeamMemberPayload is the custom payload for updating a member of a team
type ActivityEventUpdateTeamMemberPayload struct {
	UserID     *string `json:"userId"`
	Maintainer bool    `json:"maintainer"`
}

// ActivityEventMigrateGroupPayload is the custom payload for migrating a group.
type ActivityEventMigrateGroupPayload struct {
	PreviousGroupPath string `json:"previousGroupPath"`
}

// ActivityEventMigrateWorkspacePayload is the custom payload for migrating a workspace.
type ActivityEventMigrateWorkspacePayload struct {
	PreviousGroupPath string `json:"previousGroupPath"`
}

// ActivityEventMoveManagedIdentityPayload is the custom payload for moving a managed identity to another group.
type ActivityEventMoveManagedIdentityPayload struct {
	PreviousGroupPath string `json:"previousGroupPath"`
}

// ActivityEventCreateWorkspacePayload is the custom payload for creating a workspace with labels.
type ActivityEventCreateWorkspacePayload struct {
	Labels map[string]string `json:"labels,omitempty"`
}

// ActivityEventUpdateWorkspacePayload is the custom payload for updating workspace with label changes.
type ActivityEventUpdateWorkspacePayload struct {
	LabelChanges *LabelChangePayload `json:"labelChanges,omitempty"`
}

// ActivityEventSetWorkspaceRoleBindingPayload is the custom payload recorded when a workspace's role
// binding is created, changed, or removed. It is recorded against the WORKSPACE_ROLE_BINDING target
// — using the binding's own ID, not the workspace's — since the binding is itself the resource being
// created/updated/removed. NamespacePath on the enclosing ActivityEvent still records the workspace's
// parent group, since that's the namespace whose activity feed the event belongs to.
type ActivityEventSetWorkspaceRoleBindingPayload struct {
	PreviousRoleID string `json:"previousRoleId,omitempty"`
	NewRoleID      string `json:"newRoleId,omitempty"`
}

// ActivityEventCreateTerraformModulePayload is the custom payload for creating a terraform module with labels.
type ActivityEventCreateTerraformModulePayload struct {
	Labels map[string]string `json:"labels,omitempty"`
}

// ActivityEventUpdateTerraformModulePayload is the custom payload for updating a terraform module with label changes.
type ActivityEventUpdateTerraformModulePayload struct {
	LabelChanges *LabelChangePayload `json:"labelChanges,omitempty"`
}

// LabelChangePayload represents changes made to workspace labels
type LabelChangePayload struct {
	Added   map[string]string `json:"added,omitempty"`
	Updated map[string]string `json:"updated,omitempty"`
	Removed []string          `json:"removed,omitempty"`
}

// ActivityEvent resource
type ActivityEvent struct {
	UserID           *string
	ServiceAccountID *string
	NamespacePath    *string
	// NamespaceID is the namespaces row ID for NamespacePath. It is only read on create, where a caller that
	// has already looked the namespace up (the audit emitter) sets it to skip a second lookup.
	NamespaceID *string
	Payload     []byte
	TargetID    string
	Action      ActivityEventAction
	TargetType  ActivityEventTargetType
	Metadata    ResourceMetadata
}

// GetID returns the Metadata ID.
func (a *ActivityEvent) GetID() string {
	return a.Metadata.ID
}

// GetGlobalID returns the Metadata ID as a GID.
func (a *ActivityEvent) GetGlobalID() string {
	return gid.ToGlobalID(a.GetModelType(), a.Metadata.ID)
}

// GetModelType returns the Model's type
func (a *ActivityEvent) GetModelType() types.ModelType {
	return types.ActivityEventModelType
}

// ResolveMetadata resolves the metadata fields for cursor-based pagination
func (a *ActivityEvent) ResolveMetadata(key string) (*string, error) {
	val, err := a.Metadata.resolveFieldValue(key)
	if err != nil {
		switch key {
		case "user_id":
			return a.UserID, nil
		case "service_account_id":
			return a.ServiceAccountID, nil
		case "namespace_path":
			return a.NamespacePath, nil
		case "action":
			action := string(a.Action)
			return &action, nil
		case "target_type":
			targetType := string(a.TargetType)
			return &targetType, nil
		default:
			return nil, err
		}
	}

	return val, nil
}

// Validate validates the resource.
func (a *ActivityEvent) Validate() error {
	return nil
}
