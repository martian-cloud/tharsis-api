// Package types provides all Tharsis model types
package types

import (
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

// ModelType is represents all Tharsis Model types.
type ModelType struct {
	trnType trn.Type
	gidCode string
}

// All possible ModelTypes
var (
	ActivityEventModelType                   = newModelType(trn.TypeActivityEvent, "AE")
	AgentCreditQuotaModelType                = newModelType(trn.TypeAgentCreditQuota, "ACQ")
	AgentSessionMessageModelType             = newModelType(trn.TypeAgentSessionMessage, "ASM")
	AgentSessionModelType                    = newModelType(trn.TypeAgentSession, "AGS")
	AgentSessionRunModelType                 = newModelType(trn.TypeAgentSessionRun, "ASR")
	AnnouncementModelType                    = newModelType(trn.TypeAnnouncement, "AN")
	AsymSigningKeyModelType                  = newModelType(trn.TypeAsymSigningKey, "ASK")
	AuditEventModelType                      = newModelType(trn.TypeAuditEvent, "AEV")
	AuditLogModelType                        = newModelType(trn.TypeAuditLog, "AL")
	ConfigurationVersionModelType            = newModelType(trn.TypeConfigurationVersion, "C")
	CleanupPolicyModelType                   = newModelType(trn.TypeCleanupPolicy, "CP")
	EmailOutboxItemModelType                 = newModelType(trn.TypeEmailOutboxItem, "EOI")
	EmailRecipientModelType                  = newModelType(trn.TypeEmailRecipient, "ER")
	EmailSuppressionModelType                = newModelType(trn.TypeEmailSuppression, "ES")
	FederatedRegistryModelType               = newModelType(trn.TypeFederatedRegistry, "FR")
	GPGKeyModelType                          = newModelType(trn.TypeGPGKey, "GPG")
	GroupModelType                           = newModelType(trn.TypeGroup, "G")
	JobModelType                             = newModelType(trn.TypeJob, "J")
	LogStreamModelType                       = newModelType(trn.TypeLogStream, "LS")
	LogStreamChunkModelType                  = newModelType(trn.TypeLogStreamChunk, "LSC")
	MaintenanceModeModelType                 = newModelType(trn.TypeMaintenanceMode, "MM")
	ManagedIdentityAccessRuleModelType       = newModelType(trn.TypeManagedIdentityAccessRule, "MR")
	ManagedIdentityModelType                 = newModelType(trn.TypeManagedIdentity, "M")
	NamespaceFavoriteModelType               = newModelType(trn.TypeNamespaceFavorite, "NF")
	PolicyModelType                          = newModelType(trn.TypePolicy, "POL")
	NamespaceMembershipModelType             = newModelType(trn.TypeNamespaceMembership, "NM")
	NotificationPreferenceModelType          = newModelType(trn.TypeNotificationPreference, "NP")
	PackageModelType                         = newModelType(trn.TypePackage, "PKG")
	PackageVersionModelType                  = newModelType(trn.TypePackageVersion, "PKGV")
	ResourceLimitModelType                   = newModelType(trn.TypeResourceLimit, "RLM")
	RoleModelType                            = newModelType(trn.TypeRole, "RL")
	RunModelType                             = newModelType(trn.TypeRun, "R")
	RunGateModelType                         = newModelType(trn.TypeRunGate, "RG")
	RunGateApprovalModelType                 = newModelType(trn.TypeRunGateApproval, "RGA")
	RunnerModelType                          = newModelType(trn.TypeRunner, "RNR")
	RunnerSessionModelType                   = newModelType(trn.TypeRunnerSession, "RS")
	SCIMTokenModelType                       = newModelType(trn.TypeSCIMToken, "ST")
	ServiceAccountModelType                  = newModelType(trn.TypeServiceAccount, "SA")
	StateVersionModelType                    = newModelType(trn.TypeStateVersion, "SV")
	StateVersionOutputModelType              = newModelType(trn.TypeStateVersionOutput, "SO")
	TeamMemberModelType                      = newModelType(trn.TypeTeamMember, "TM")
	TeamModelType                            = newModelType(trn.TypeTeam, "T")
	TerraformModuleAttestationModelType      = newModelType(trn.TypeTerraformModuleAttestation, "TMA")
	TerraformModuleModelType                 = newModelType(trn.TypeTerraformModule, "TMO")
	TerraformModuleVersionModelType          = newModelType(trn.TypeTerraformModuleVersion, "TMV")
	TerraformProviderMirrorModelType         = newModelType(trn.TypeTerraformProviderMirror, "TMP")
	TerraformProviderModelType               = newModelType(trn.TypeTerraformProvider, "TP")
	TerraformProviderDocItemModelType        = newModelType(trn.TypeTerraformProviderDocItem, "TPD")
	TerraformProviderPlatformMirrorModelType = newModelType(trn.TypeTerraformProviderPlatformMirror, "TPM")
	TerraformProviderPlatformModelType       = newModelType(trn.TypeTerraformProviderPlatform, "TPP")
	TerraformProviderVersionMirrorModelType  = newModelType(trn.TypeTerraformProviderVersionMirror, "TVM")
	TerraformProviderVersionModelType        = newModelType(trn.TypeTerraformProviderVersion, "TPV")
	UserModelType                            = newModelType(trn.TypeUser, "U")
	UserSessionModelType                     = newModelType(trn.TypeUserSession, "US")
	VariableModelType                        = newModelType(trn.TypeVariable, "V")
	VariableVersionModelType                 = newModelType(trn.TypeVariableVersion, "VV")
	VCSEventModelType                        = newModelType(trn.TypeVCSEvent, "VE")
	VCSProviderModelType                     = newModelType(trn.TypeVCSProvider, "VP")
	WorkspaceAssessmentModelType             = newModelType(trn.TypeWorkspaceAssessment, "WA")
	WorkspaceModelType                       = newModelType(trn.TypeWorkspace, "W")
	LockedTerraformProviderModelType         = newModelType(trn.TypeLockedTerraformProvider, "LTP")
	WorkspaceRoleBindingModelType            = newModelType(trn.TypeWorkspaceRoleBinding, "WRB")
	WorkspaceVCSProviderLinkModelType        = newModelType(trn.TypeWorkspaceVCSProviderLink, "WPL")
)

// byTRNType holds every model type by its TRN type.
var byTRNType = map[trn.Type]ModelType{}

func newModelType(trnType trn.Type, gidCode string) ModelType {
	m := ModelType{trnType: trnType, gidCode: gidCode}
	byTRNType[trnType] = m
	return m
}

// ModelTypeForTRNType returns the model type of a TRN type, if there is one.
func ModelTypeForTRNType(trnType trn.Type) (ModelType, bool) {
	m, ok := byTRNType[trnType]
	return m, ok
}

// Name returns the model's name.
func (m ModelType) Name() string {
	return m.trnType.String()
}

// TRNType returns the trn.Type for this model.
func (m ModelType) TRNType() trn.Type {
	return m.trnType
}

// GIDCode returns the GID code.
func (m ModelType) GIDCode() string {
	return m.gidCode
}

// Equals returns true if two ModelType instances are equal
func (m ModelType) Equals(other ModelType) bool {
	return m.trnType == other.trnType && m.gidCode == other.gidCode
}
