package audit

import (
	"slices"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

// Runner events are in the runner's group log. A shared runner has no group, so its group path is empty and its
// events go to the system log; the activity feed has no item for them, as it had none before.

// RunnerCreate records a runner's creation.
func RunnerCreate(runner *models.Runner) *CreateAuditEventInput {
	var activity *activityEvent
	if runner.GroupID != nil {
		activity = &activityEvent{
			action:     models.ActionCreate,
			targetType: models.TargetRunner,
			targetID:   runner.Metadata.ID,
		}
	}

	return &CreateAuditEventInput{
		action:        ActionRunnerCreate,
		namespacePath: runner.GetGroupPath(),
		targets:       []Target{runnerTarget(runner)},
		details:       &RunnerDetails{Type: string(runner.Type), Disabled: runner.Disabled},
		activity:      activity,
		noActivity:    runner.GroupID == nil,
	}
}

// RunnerUpdate records an update to a runner, with the names of the fields that changed from previous.
func RunnerUpdate(previous, runner *models.Runner) *CreateAuditEventInput {
	changedFields := []string{}
	if previous.Description != runner.Description {
		changedFields = append(changedFields, "description")
	}
	if previous.Disabled != runner.Disabled {
		changedFields = append(changedFields, "disabled")
	}
	if !slices.Equal(previous.Tags, runner.Tags) {
		changedFields = append(changedFields, "tags")
	}
	if previous.RunUntaggedJobs != runner.RunUntaggedJobs {
		changedFields = append(changedFields, "run_untagged_jobs")
	}
	if previous.JobLimit != runner.JobLimit {
		changedFields = append(changedFields, "job_limit")
	}

	var activity *activityEvent
	if runner.GroupID != nil {
		activity = &activityEvent{
			action:     models.ActionUpdate,
			targetType: models.TargetRunner,
			targetID:   runner.Metadata.ID,
		}
	}

	return &CreateAuditEventInput{
		action:        ActionRunnerUpdate,
		namespacePath: runner.GetGroupPath(),
		targets:       []Target{runnerTarget(runner)},
		details:       &ChangedFieldsDetails{ChangedFields: changedFields},
		activity:      activity,
		noActivity:    runner.GroupID == nil,
	}
}

// RunnerDelete records a runner's deletion.
func RunnerDelete(runner *models.Runner) *CreateAuditEventInput {
	var activity *activityEvent
	if runner.GroupID != nil {
		activity = deleteChildActivity(models.TargetGroup, *runner.GroupID, models.TargetRunner, runner.Metadata.ID, runner.Name)
	}

	return &CreateAuditEventInput{
		action:        ActionRunnerDelete,
		namespacePath: runner.GetGroupPath(),
		targets:       []Target{runnerTarget(runner)},
		details:       &DeleteDetails{},
		activity:      activity,
		noActivity:    runner.GroupID == nil,
	}
}

// RunnerServiceAccountAssign records a service account being allowed to authenticate as a runner.
func RunnerServiceAccountAssign(runner *models.Runner, serviceAccount *models.ServiceAccount) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:        ActionRunnerServiceAccountAssign,
		namespacePath: runner.GetGroupPath(),
		targets:       []Target{runnerTarget(runner), serviceAccountTarget(serviceAccount)},
	}
}

// RunnerServiceAccountUnassign records a service account's assignment to a runner being removed. The service
// account is recorded by ID only, since unassigning doesn't load it.
func RunnerServiceAccountUnassign(runner *models.Runner, serviceAccountID string) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:        ActionRunnerServiceAccountUnassign,
		namespacePath: runner.GetGroupPath(),
		targets:       []Target{runnerTarget(runner), {Type: trn.TypeServiceAccount, ID: serviceAccountID}},
	}
}

// RunnerSessionCreate records a runner starting a session. The actor tells an API-run runner (the system) from an
// external one (the runner's service account), so no details are recorded.
func RunnerSessionCreate(session *models.RunnerSession, runner *models.Runner) *CreateAuditEventInput {
	return &CreateAuditEventInput{
		action:        ActionRunnerSessionCreate,
		namespacePath: runner.GetGroupPath(),
		targets:       []Target{{Type: trn.TypeRunnerSession, ID: session.Metadata.ID}, runnerTarget(runner)},
	}
}

// runnerTarget is a runner as a target. A shared runner has no group path.
func runnerTarget(runner *models.Runner) Target {
	return Target{
		Type:      trn.TypeRunner,
		ID:        runner.Metadata.ID,
		Name:      runner.Name,
		GroupPath: runner.GetGroupPath(),
	}
}
