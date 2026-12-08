package audit

import (
	"encoding/hex"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

// RunCreate records a run being created in workspace. registryModule says the run's module source is a registry
// address.
func RunCreate(run *models.Run, workspace *models.Workspace, registryModule bool) *CreateAuditEventInput {
	details := &RunCreateDetails{
		Speculative:        run.Speculative(),
		Destroy:            run.IsDestroy,
		Assessment:         run.IsAssessmentRun,
		Refresh:            run.Refresh,
		RefreshOnly:        run.RefreshOnly,
		AutoApply:          run.AutoApply,
		TargetAddressCount: len(run.TargetAddresses),
		TerraformVersion:   run.TerraformVersion,
		ModuleDigest:       hex.EncodeToString(run.ModuleDigest),
	}
	if run.ConfigurationVersionID != nil {
		details.ConfigurationVersionID = *run.ConfigurationVersionID
	}
	if registryModule && run.ModuleSource != nil {
		details.ModuleSource = *run.ModuleSource
		if run.ModuleVersion != nil {
			details.ModuleVersion = *run.ModuleVersion
		}
	}

	return &CreateAuditEventInput{
		action:        ActionRunCreate,
		namespacePath: workspace.FullPath,
		targets: []Target{
			{Type: trn.TypeRun, ID: run.Metadata.ID},
			workspaceTarget(workspace),
		},
		details:  details,
		activity: &activityEvent{action: models.ActionCreate, targetType: models.TargetRun, targetID: run.Metadata.ID},
	}
}

// RunApply records a run's apply being started: the plan it approved and the managed identities the apply may
// get credentials for. workspacePath is the full path of the run's workspace.
func RunApply(run *models.Run, workspacePath string) *CreateAuditEventInput {
	summary := run.Plan.Summary
	return &CreateAuditEventInput{
		action:        ActionRunApply,
		namespacePath: workspacePath,
		targets:       runTargets(run),
		details: &RunApplyDetails{
			RunManagedIdentities: runManagedIdentities(run),
			ResourceAdditions:    int(summary.ResourceAdditions),
			ResourceChanges:      int(summary.ResourceChanges),
			ResourceDestructions: int(summary.ResourceDestructions),
			ResourceImports:      int(summary.ResourceImports),
		},
	}
}

// RunCancel records a request to cancel a run, gracefully or by force. previousStatus is the run's status when the
// cancel was requested.
func RunCancel(run *models.Run, workspacePath string, force bool, previousStatus models.RunStatus) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:        ActionRunCancel,
		namespacePath: workspacePath,
		targets:       runTargets(run),
		details:       &RunCancelDetails{Force: force, RunStatus: string(previousStatus)},
		activity:      runUpdateActivity(run, models.RunUpdateTypeCancel, nil),
	}
}

// RunDiscard records a run being discarded. skipActivity suppresses the activity event, as for the system's
// discards of stale planned runs.
func RunDiscard(run *models.Run, workspacePath string, skipActivity bool) *CreateAuditEventInput {
	var activity *activityEvent
	if !skipActivity {
		activity = runUpdateActivity(run, models.RunUpdateTypeDiscard, nil)
	}

	return &CreateAuditEventInput{
		action:        ActionRunDiscard,
		namespacePath: workspacePath,
		targets:       runTargets(run),
		activity:      activity,
		noActivity:    skipActivity,
	}
}

// RunUndiscard records a discarded run being restored.
func RunUndiscard(run *models.Run, workspacePath string) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:        ActionRunUndiscard,
		namespacePath: workspacePath,
		targets:       runTargets(run),
		activity:      runUpdateActivity(run, models.RunUpdateTypeUndiscard, nil),
	}
}

// RunAutoApplySet records a run's auto-apply setting being changed to enabled.
func RunAutoApplySet(run *models.Run, workspacePath string, enabled bool) *CreateAuditEventInput {
	updateType := models.RunUpdateTypeEnableAutoApply
	if !enabled {
		updateType = models.RunUpdateTypeDisableAutoApply
	}

	return &CreateAuditEventInput{
		action:        ActionRunAutoApplySet,
		namespacePath: workspacePath,
		targets:       runTargets(run),
		details:       autoApplyDetails(run, enabled),
		activity:      runUpdateActivity(run, updateType, nil),
	}
}

// RunNodeRetry records the run node at nodePath, such as "plan", being retried from previousStatus.
func RunNodeRetry(run *models.Run, workspacePath string, nodePath string, previousStatus string) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:        ActionRunNodeRetry,
		namespacePath: workspacePath,
		targets:       runTargets(run),
		details:       runNodeRetryDetails(nodePath, previousStatus),
		activity:      runUpdateActivity(run, models.RunUpdateTypeRetry, &nodePath),
	}
}

// RunGateApprove records an approval of a run gate, after it: coveredPolicyIDs are the policies the approval
// counted toward. The comment is shown in the activity feed but never recorded in the audit event, since it is
// free text.
func RunGateApprove(gate *models.RunGate, workspacePath string, comment *string, coveredPolicyIDs []string) *CreateAuditEventInput {
	return runGateDecision(ActionRunGateApprove, models.RunGateUpdateTypeApprove, gate, workspacePath, comment, coveredPolicyIDs)
}

// RunGateReject records a rejection of a run gate, counting toward coveredPolicyIDs. The comment is shown in the
// activity feed only.
func RunGateReject(gate *models.RunGate, workspacePath string, comment *string, coveredPolicyIDs []string) *CreateAuditEventInput {
	return runGateDecision(ActionRunGateReject, models.RunGateUpdateTypeReject, gate, workspacePath, comment, coveredPolicyIDs)
}

// RunGateOverride records a run gate being overridden, which bypasses the approvals of every policy on it. The
// comment is shown in the activity feed only.
func RunGateOverride(gate *models.RunGate, workspacePath string, comment *string) *CreateAuditEventInput {
	bypassed := make([]string, 0, len(gate.ApprovalRules))
	for _, rule := range gate.ApprovalRules {
		bypassed = append(bypassed, rule.Name)
	}
	return runGateDecision(ActionRunGateOverride, models.RunGateUpdateTypeOverride, gate, workspacePath, comment, bypassed)
}

func runGateDecision(
	action Action,
	updateType models.ActivityEventRunGateUpdateType,
	gate *models.RunGate,
	workspacePath string,
	comment *string,
	policyIDs []string,
) *CreateAuditEventInput {
	details := &RunGateDecisionDetails{
		GateType:      string(gate.Type),
		PolicyCheckID: gate.PolicyCheckID,
		Status:        string(gate.Status),
		PolicyIDs:     policyIDs,
	}
	if len(details.PolicyIDs) > MaxRunGatePolicies {
		details.PolicyIDs = details.PolicyIDs[:MaxRunGatePolicies]
		details.PolicyIDsTruncated = true
	}

	return &CreateAuditEventInput{
		action:        action,
		namespacePath: workspacePath,
		targets: []Target{
			{Type: trn.TypeRunGate, ID: gate.Metadata.ID},
			{Type: trn.TypeRun, ID: gate.RunID},
		},
		details: details,
		activity: &activityEvent{
			action:     models.ActionUpdate,
			targetType: models.TargetRunGate,
			targetID:   gate.Metadata.ID,
			payload:    &models.ActivityEventUpdateRunGatePayload{Type: updateType, Comment: comment},
		},
	}
}

// autoApplyDetails names the managed identities on enable, which authorizes the apply the system starts later.
func autoApplyDetails(run *models.Run, enabled bool) *RunAutoApplySetDetails {
	// The setting is recorded only when it changes, so it was the opposite before.
	details := &RunAutoApplySetDetails{Enabled: enabled, Previous: &RunAutoApplySetPrevious{Enabled: !enabled}}
	if enabled {
		details.RunManagedIdentities = runManagedIdentities(run)
	}
	return details
}

// runManagedIdentities returns the managed identities the run's apply may get credentials for, capped.
func runManagedIdentities(run *models.Run) RunManagedIdentities {
	if run.Apply == nil {
		return RunManagedIdentities{}
	}
	ids := run.Apply.ManagedIdentityIDs
	if len(ids) > MaxRunManagedIdentities {
		return RunManagedIdentities{ManagedIdentityIDs: ids[:MaxRunManagedIdentities], ManagedIdentitiesTruncated: true}
	}
	return RunManagedIdentities{ManagedIdentityIDs: ids}
}

func runTargets(run *models.Run) []Target {
	return []Target{{Type: trn.TypeRun, ID: run.Metadata.ID}}
}

// runUpdateActivity is the UPDATE RUN feed item the run commands wrote before they were audited.
func runUpdateActivity(run *models.Run, updateType models.ActivityEventRunUpdateType, nodePath *string) *activityEvent {
	return &activityEvent{
		action:     models.ActionUpdate,
		targetType: models.TargetRun,
		targetID:   run.Metadata.ID,
		payload:    &models.ActivityEventUpdateRunPayload{Type: string(updateType), NodePath: nodePath},
	}
}

// runNodeRetryDetails returns a retry's details, with the node's previous status when it's known.
func runNodeRetryDetails(nodePath, previousStatus string) *RunNodeRetryDetails {
	details := &RunNodeRetryDetails{NodePath: nodePath}
	if previousStatus != "" {
		details.Previous = &StatusPrevious{Status: previousStatus}
	}
	return details
}
