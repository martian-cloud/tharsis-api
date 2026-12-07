package audit

import (
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

// JobClaim records runner claiming job. workspacePath is the full path of the job's workspace.
func JobClaim(job *models.Job, runner *models.Runner, workspacePath string) *CreateAuditEventInput {
	runnerTarget := Target{Type: trn.TypeRunner, ID: runner.Metadata.ID, Name: runner.Name}
	if runner.Type == models.GroupRunnerType {
		runnerTarget.GroupPath = runner.GetGroupPath()
	}

	return &CreateAuditEventInput{
		action:        ActionJobClaim,
		namespacePath: workspacePath,
		targets: []Target{
			{Type: trn.TypeJob, ID: job.Metadata.ID},
			{Type: trn.TypeRun, ID: job.RunID},
			runnerTarget,
		},
		details: &JobDetails{JobType: string(job.Type)},
	}
}
