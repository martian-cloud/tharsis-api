package audit_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit/audittest"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

const (
	jobTestJobID    = "0193a1b2-0000-7000-8000-0000000005a1"
	jobTestRunID    = "0193a1b2-0000-7000-8000-0000000005a2"
	jobTestRunnerID = "0193a1b2-0000-7000-8000-0000000005a3"
)

func TestJobClaim(t *testing.T) {
	job := &models.Job{Metadata: models.ResourceMetadata{ID: jobTestJobID}, RunID: jobTestRunID, Type: models.JobApplyType}

	tests := []struct {
		runner       *models.Runner
		name         string
		runnerTarget audit.Target
	}{
		{
			name: "claimed by a group runner",
			runner: &models.Runner{
				Metadata: models.ResourceMetadata{ID: jobTestRunnerID, TRN: trn.TypeRunner.Build("acme/team/runner-1")},
				Type:     models.GroupRunnerType,
				Name:     "runner-1",
			},
			runnerTarget: audit.Target{Type: trn.TypeRunner, ID: jobTestRunnerID, Name: "runner-1", GroupPath: "acme/team"},
		},
		{
			name: "claimed by a shared runner",
			runner: &models.Runner{
				Metadata: models.ResourceMetadata{ID: jobTestRunnerID, TRN: trn.TypeRunner.Build("shared-1")},
				Type:     models.SharedRunnerType,
				Name:     "shared-1",
			},
			runnerTarget: audit.Target{Type: trn.TypeRunner, ID: jobTestRunnerID, Name: "shared-1"},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			// A claim has no activity event, even for a service account caller.
			dbClient := db.Client{}
			recorder := audittest.Stub(t, &dbClient)
			ctx := auth.WithCaller(context.Background(),
				auth.NewServiceAccountCaller("0193a1b2-0000-7000-8000-0000000005a4", "acme/runner-sa", nil, nil, nil))

			require.NoError(t, audit.CreateAuditEvent(ctx, &dbClient, audit.JobClaim(job, test.runner, "acme/team/ws")))

			event := recorder.Event(audit.ActionJobClaim)
			require.NotNil(t, event)
			assert.Equal(t, "acme/team/ws", event.NamespacePathSnapshot)
			assert.Equal(t, []audit.Target{
				{Type: trn.TypeJob, ID: jobTestJobID},
				{Type: trn.TypeRun, ID: jobTestRunID},
				test.runnerTarget,
			}, event.Targets)
			assert.JSONEq(t, `{"job_type":"apply"}`, string(event.Details))
			assert.Equal(t, audit.ActorTypeServiceAccount, event.Actor.Type)
			assert.Empty(t, recorder.ActivityEvents())
		})
	}
}
