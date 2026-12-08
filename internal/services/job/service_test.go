package job

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/aws/smithy-go/ptr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit/audittest"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/run/engine"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/run/engine/commands"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/sign"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/events"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/maintenance"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models/types"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/pagination"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

// jobWithStatus sets the initial status on a freshly constructed test job. It is
// valid from the job's zero value, so the error is intentionally ignored.
func jobWithStatus(j *models.Job, status models.JobStatus) *models.Job {
	_ = j.SetStatus(status)
	return j
}

func TestClaimJob(t *testing.T) {
	// The job, its run and the runner are the audit event's targets, so their IDs must be record IDs.
	jobID := "0193a1b2-0000-7000-8000-000000000001"
	runID := "0193a1b2-0000-7000-8000-000000000002"
	runnerID := "0193a1b2-0000-7000-8000-000000000003"
	workspaceID := "workspace-1"
	groupID := "group-1"
	token := "job-token"

	sampleQueuedJob := *jobWithStatus(&models.Job{
		Metadata: models.ResourceMetadata{
			ID:  jobID,
			TRN: trn.TypeJob.Build("group-1/workspace-1", jobID),
		},
		WorkspaceID: workspaceID,
		RunID:       runID,
		Type:        models.JobPlanType,
	}, models.JobQueued)

	type testCase struct {
		existingRunner    *models.Runner
		name              string
		authError         error
		expectErrorCode   errors.CodeType
		expectRunnerGroup string
	}

	testCases := []testCase{
		{
			name: "successfully claim a job with shared runner",
			existingRunner: &models.Runner{
				Metadata: models.ResourceMetadata{
					ID:  runnerID,
					TRN: trn.TypeRunner.Build("shared-runner"),
				},
				Type: models.SharedRunnerType,
				Name: "shared-runner",
			},
		},
		{
			name: "successfully claim a job with a group runner",
			existingRunner: &models.Runner{
				Metadata: models.ResourceMetadata{
					ID:  runnerID,
					TRN: trn.TypeRunner.Build("group-1/group-runner"),
				},
				Type:    models.GroupRunnerType,
				Name:    "group-runner",
				GroupID: &groupID,
			},
			expectRunnerGroup: "group-1",
		},
		{
			name:            "runner not found",
			existingRunner:  nil,
			expectErrorCode: errors.ENotFound,
		},
		{
			name: "subject does not have permissions to claim job",
			existingRunner: &models.Runner{
				Metadata: models.ResourceMetadata{
					ID:  runnerID,
					TRN: trn.TypeRunner.Build("shared-runner"),
				},
				Type: models.SharedRunnerType,
				Name: "shared-runner",
			},
			authError:       errors.New("Forbidden", errors.WithErrorCode(errors.EForbidden)),
			expectErrorCode: errors.EForbidden,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockJobs := db.NewMockJobs(t)
			mockRunners := db.NewMockRunners(t)
			mockCaller := auth.NewMockCaller(t)
			mockCaller.On("UnauthorizedError", mock.Anything, false).Return(errors.New("not found", errors.WithErrorCode(errors.ENotFound))).Maybe()
			mockWorkspaces := db.NewMockWorkspaces(t)
			mockTransactions := db.NewMockTransactions(t)
			mockJWTKeyManager := sign.NewMockJWTKeyManager(t)

			mockRunners.On("GetRunnerByID", mock.Anything, runnerID).
				Return(test.existingRunner, nil)

			if test.existingRunner != nil {
				mockCaller.On("RequirePermission", mock.Anything, models.ClaimJobPermission, mock.Anything).
					Return(test.authError)
			}

			if test.expectErrorCode == "" {
				// Mock jobs (the exact GetJobsInput differs by runner type, so match any).
				mockJobs.On("GetJobs", mock.Anything, mock.Anything).Return(&db.JobsResult{Jobs: []models.Job{sampleQueuedJob}}, nil)

				mockJobs.On("GetJobCountForRunner", mock.Anything, runnerID).Return(1, nil)

				mockJobs.On("UpdateJob", mock.Anything, mock.Anything).Return(&sampleQueuedJob, nil)

				mockWorkspaces.On("GetWorkspaceByID", mock.Anything, workspaceID).
					Return(&models.Workspace{
						Locked:   false,
						FullPath: "group-1/workspace-1",
					}, nil).Maybe()

				// A mock caller can't be recorded, so the claim's transaction carries a system caller.
				mockTransactions.On("BeginTx", mock.Anything).Return(auth.WithCaller(ctx, &auth.SystemCaller{}), nil).Maybe()
				mockTransactions.On("CommitTx", mock.Anything).Return(nil).Maybe()
				mockTransactions.On("RollbackTx", mock.Anything).Return(nil).Maybe()

				mockCaller.On("GetSubject").Return("testSubject").Maybe()

				mockJWTKeyManager.On("GenerateToken", mock.Anything, mock.Anything).Return([]byte(token), nil)
			}

			dbClient := &db.Client{
				Jobs:         mockJobs,
				Runners:      mockRunners,
				Workspaces:   mockWorkspaces,
				Transactions: mockTransactions,
			}
			rec := audittest.Stub(t, dbClient)

			logger, _ := logger.NewForTest()
			service := &service{
				dbClient:      dbClient,
				logger:        logger,
				jwtKeyManager: mockJWTKeyManager,
				eventManager:  events.NewEventManager(dbClient, logger),
			}

			actualResponse, err := service.ClaimJob(auth.WithCaller(ctx, mockCaller), runnerID)

			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				assert.Empty(t, rec.Actions())
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			assert.Equal(t, &ClaimJobResponse{Job: &sampleQueuedJob, Token: token}, actualResponse)

			require.Equal(t, []audit.Action{audit.ActionJobClaim}, rec.Actions())
			event := rec.Event(audit.ActionJobClaim)
			assert.Equal(t, []audit.Target{
				{Type: trn.TypeJob, ID: jobID},
				{Type: trn.TypeRun, ID: runID},
				{Type: trn.TypeRunner, ID: runnerID, Name: test.existingRunner.Name, GroupPath: test.expectRunnerGroup},
			}, event.Targets)
			assert.JSONEq(t, `{"job_type":"plan"}`, string(event.Details))
			assert.Equal(t, "group-1/workspace-1", event.NamespacePathSnapshot)
		})
	}
}

func TestGetNextAvailableJob(t *testing.T) {
	// Test cases
	tests := []struct {
		runner                *models.Runner
		workspaceMap          map[string]models.Workspace
		expectJobID           string
		name                  string
		runners               []models.Runner
		queuedJobs            []models.Job
		disallowQueuedJobs    bool
		currentRunnerJobCount int
		expectLimitReached    bool
	}{
		{
			name: "shared runner should get next job because no group runner exists",
			runner: &models.Runner{
				Type: models.SharedRunnerType,
			},
			queuedJobs: []models.Job{
				{Metadata: models.ResourceMetadata{ID: "job1"}, WorkspaceID: "ws1"},
			},
			runners: []models.Runner{},
			workspaceMap: map[string]models.Workspace{
				"ws1": {
					Locked: false,
				},
			},
			expectJobID: "job1",
		},
		{
			name: "shared runner can get next job even if a group runner exists",
			runner: &models.Runner{
				Type: models.SharedRunnerType,
			},
			queuedJobs: []models.Job{
				{Metadata: models.ResourceMetadata{ID: "job1"}, WorkspaceID: "ws1"},
			},
			runners: []models.Runner{
				{Metadata: models.ResourceMetadata{
					TRN: trn.TypeRunner.Build("a/runner1"),
				}},
			},
			workspaceMap: map[string]models.Workspace{
				"ws1": {
					Locked: false,
				},
			},
			expectJobID: "job1",
		},
		{
			name: "shared runner should not get next job because workspace is locked",
			runner: &models.Runner{
				Type: models.SharedRunnerType,
			},
			queuedJobs: []models.Job{
				{Metadata: models.ResourceMetadata{ID: "job1"}, WorkspaceID: "ws1"},
			},
			disallowQueuedJobs: true, // the db query excludes jobs in locked workspaces
			runners:            []models.Runner{},
			workspaceMap: map[string]models.Workspace{
				"ws1": {
					Locked: true,
				},
			},
		},
		{
			name: "shared runner should not get next job because runner is over job limit",
			runner: &models.Runner{
				Type:     models.SharedRunnerType,
				JobLimit: 100,
			},
			queuedJobs: []models.Job{
				{Metadata: models.ResourceMetadata{ID: "job1"}, WorkspaceID: "ws1"},
			},
			runners:               []models.Runner{},
			currentRunnerJobCount: 100,
			expectLimitReached:    true,
			workspaceMap: map[string]models.Workspace{
				"ws1": {
					Locked:   false,
					FullPath: "group1/group2/group3/ws1",
				},
			},
		},
		{
			name: "shared runner should get next job because runner is below job limit",
			runner: &models.Runner{
				Type:     models.SharedRunnerType,
				JobLimit: 100,
			},
			queuedJobs: []models.Job{
				{Metadata: models.ResourceMetadata{ID: "job1"}, WorkspaceID: "ws1"},
			},
			runners:               []models.Runner{},
			currentRunnerJobCount: 99,
			workspaceMap: map[string]models.Workspace{
				"ws1": {
					Locked: false,
				},
			},
			expectJobID: "job1",
		},
		{
			name: "shared runner with no job limit should get next job regardless of current job count",
			runner: &models.Runner{
				Type: models.SharedRunnerType,
			},
			queuedJobs: []models.Job{
				{Metadata: models.ResourceMetadata{ID: "job1"}, WorkspaceID: "ws1"},
			},
			runners:               []models.Runner{},
			currentRunnerJobCount: 10000,
			workspaceMap: map[string]models.Workspace{
				"ws1": {
					Locked: false,
				},
			},
			expectJobID: "job1",
		},
		{
			name: "group runner should get next job because it's in the same group as the workspace",
			runner: &models.Runner{
				Metadata: models.ResourceMetadata{
					TRN: trn.TypeRunner.Build("group1/runner1"),
				},
				Type: models.GroupRunnerType,
			},
			queuedJobs: []models.Job{
				{Metadata: models.ResourceMetadata{ID: "job1"}, WorkspaceID: "ws1"},
			},
			runners: []models.Runner{},
			workspaceMap: map[string]models.Workspace{
				"ws1": {
					Locked:   false,
					FullPath: "group1/ws1",
				},
			},
			expectJobID: "job1",
		},
		{
			name: "group runner should get next job because there are no runners in a child group with higher precedence",
			runner: &models.Runner{
				Metadata: models.ResourceMetadata{
					TRN: trn.TypeRunner.Build("group1/runner1"),
				},
				Type: models.GroupRunnerType,
			},
			queuedJobs: []models.Job{
				{Metadata: models.ResourceMetadata{ID: "job1"}, WorkspaceID: "ws1"},
			},
			runners: []models.Runner{
				{
					Metadata: models.ResourceMetadata{
						TRN: trn.TypeRunner.Build("group1/group2/runner1"),
					},
					Type: models.GroupRunnerType,
				},
			},
			workspaceMap: map[string]models.Workspace{
				"ws1": {
					Locked:   false,
					FullPath: "group1/group2/group3/ws1",
				},
			},
			expectJobID: "job1",
		},
		{
			name: "group runner can get next job even if there is a child group that has a runner",
			runner: &models.Runner{
				Metadata: models.ResourceMetadata{
					TRN: trn.TypeRunner.Build("group1/runner1"),
				},
				Type: models.GroupRunnerType,
			},
			queuedJobs: []models.Job{
				{Metadata: models.ResourceMetadata{ID: "job1"}, WorkspaceID: "ws1"},
			},
			runners: []models.Runner{
				{
					Metadata: models.ResourceMetadata{
						TRN: trn.TypeRunner.Build("group1/runner1"),
					},
					Type: models.GroupRunnerType,
				},
				{
					Metadata: models.ResourceMetadata{
						TRN: trn.TypeRunner.Build("group1/group2/runner1"),
					},
					Type: models.GroupRunnerType,
				},
			},
			workspaceMap: map[string]models.Workspace{
				"ws1": {
					Locked:   false,
					FullPath: "group1/group2/group3/ws1",
				},
			},
			expectJobID: "job1",
		},
		{
			name: "group runner should not get next job because the workspace is in a different group hierarchy",
			runner: &models.Runner{
				Metadata: models.ResourceMetadata{
					TRN: trn.TypeRunner.Build("group1/group2/runner1"),
				},
				Type: models.GroupRunnerType,
			},
			queuedJobs: []models.Job{
				{Metadata: models.ResourceMetadata{ID: "job1"}, WorkspaceID: "ws1"},
			},
			disallowQueuedJobs: true, // the db namespace-prefix filter excludes jobs outside the runner's group
			runners:            []models.Runner{},
			workspaceMap: map[string]models.Workspace{
				"ws1": {
					Locked:   false,
					FullPath: "group1/group3/ws1",
				},
			},
		},
		{
			name: "runner should not get next job because tags are not satisfied (job has a tag the runner lacks)",
			runner: &models.Runner{
				Type: models.SharedRunnerType,
				Tags: []string{"extra-runner-tags-do-not-prevent-job-assignment"},
			},
			queuedJobs: []models.Job{
				{
					Metadata:    models.ResourceMetadata{ID: "job1"},
					WorkspaceID: "ws1",
					Tags:        []string{"job-tag-that-the-runner-lacks"},
				},
			},
			disallowQueuedJobs: true,
			runners:            []models.Runner{},
			workspaceMap: map[string]models.Workspace{
				"ws1": {
					Locked: false,
				},
			},
		},
		{
			name: "runner should not get next job because runner does not run untagged jobs",
			runner: &models.Runner{
				Type:            models.SharedRunnerType,
				RunUntaggedJobs: false,
			},
			queuedJobs: []models.Job{
				{Metadata: models.ResourceMetadata{ID: "job1"}, WorkspaceID: "ws1"},
			},
			disallowQueuedJobs: true,
			runners:            []models.Runner{},
			workspaceMap: map[string]models.Workspace{
				"ws1": {
					Locked: false,
				},
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockJobs := db.NewMockJobs(t)
			mockWorkspace := db.NewMockWorkspaces(t)
			mockRunners := db.NewMockRunners(t)

			mockRunners.On("GetRunnerByID", mock.Anything, mock.Anything).Return(test.runner, nil)

			// Mimic what the DB layer does with the tag filter.
			returnJobs := test.queuedJobs
			if test.disallowQueuedJobs {
				returnJobs = []models.Job{}
			}
			mockJobs.On("GetJobs", ctx, mock.Anything).Return(&db.JobsResult{
				Jobs: returnJobs,
			}, nil).Maybe()

			for _, j := range test.queuedJobs {
				ws, ok := test.workspaceMap[j.WorkspaceID]
				if !ok {
					t.Fatalf("workspaceMap is missing workspace with ID %s", j.WorkspaceID)
				}
				mockWorkspace.On("GetWorkspaceByID", ctx, j.WorkspaceID).Return(&ws, nil).Maybe()
			}

			mockRunners.On("GetRunners", ctx, mock.Anything).Return(&db.RunnersResult{
				Runners: test.runners,
			}, nil).Maybe()

			mockJobs.On("GetJobCountForRunner", ctx, test.runner.Metadata.ID).Return(test.currentRunnerJobCount, nil).Maybe()

			logger, _ := logger.NewForTest()
			jobService := service{
				logger: logger,
				dbClient: &db.Client{
					Jobs:       mockJobs,
					Workspaces: mockWorkspace,
					Runners:    mockRunners,
				},
			}

			job, err := jobService.getNextAvailableJob(ctx, test.runner.Metadata.ID)
			if test.expectLimitReached {
				assert.ErrorIs(t, err, errRunnerJobLimitReached)
				require.Nil(t, job)
				return
			}
			if err != nil {
				t.Fatal(err)
			}

			if test.expectJobID == "" {
				require.Nil(t, job)
			} else {
				require.NotNil(t, job)
				assert.Equal(t, test.expectJobID, job.Metadata.ID)
			}
		})
	}
}

func TestGetNextAvailableJobPreservesContextErrors(t *testing.T) {
	tests := []struct {
		name      string
		dbErr     error
		expectErr error
	}{
		{
			name:      "context canceled from the jobs query is preserved",
			dbErr:     errors.Wrap(context.Canceled, "failed to execute query"),
			expectErr: context.Canceled,
		},
		{
			name:      "deadline exceeded from the jobs query is preserved",
			dbErr:     errors.Wrap(context.DeadlineExceeded, "failed to execute query"),
			expectErr: context.DeadlineExceeded,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			runner := &models.Runner{Type: models.SharedRunnerType}

			mockJobs := db.NewMockJobs(t)
			mockRunners := db.NewMockRunners(t)

			mockRunners.On("GetRunnerByID", mock.Anything, mock.Anything).Return(runner, nil)
			mockJobs.On("GetJobCountForRunner", ctx, runner.Metadata.ID).Return(0, nil)
			mockJobs.On("GetJobs", ctx, mock.Anything).Return(nil, test.dbErr)

			testLogger, _ := logger.NewForTest()
			jobService := service{
				logger: testLogger,
				dbClient: &db.Client{
					Jobs:    mockJobs,
					Runners: mockRunners,
				},
			}

			job, err := jobService.getNextAvailableJob(ctx, runner.Metadata.ID)
			require.Nil(t, job)
			require.Error(t, err)
			assert.ErrorIs(t, err, test.expectErr)
		})
	}
}

func TestWaitForRunnerJobSlotWakesOnJobLimitChange(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	runnerID := "runner1"

	mockEvents := db.NewMockEvents(t)
	mockJobs := db.NewMockJobs(t)
	mockRunners := db.NewMockRunners(t)

	mockEventChannel := make(chan db.Event, 1)
	var roEventChan <-chan db.Event = mockEventChannel
	mockEvents.On("Listen", mock.Anything).Return(roEventChan, make(<-chan error)).Maybe()

	// The runner starts at its job limit, then the limit is removed.
	mockRunners.On("GetRunnerByID", mock.Anything, runnerID).
		Return(&models.Runner{Metadata: models.ResourceMetadata{ID: runnerID}, JobLimit: 2}, nil).Once()
	mockRunners.On("GetRunnerByID", mock.Anything, runnerID).
		Return(&models.Runner{Metadata: models.ResourceMetadata{ID: runnerID}}, nil).Once()

	// Send the runner update event once the subscription is in place and the runner is at its limit.
	mockJobs.On("GetJobCountForRunner", mock.Anything, runnerID).Return(2, nil).Once().Run(func(_ mock.Arguments) {
		mockEventChannel <- db.Event{Table: "runners", Action: "UPDATE", ID: runnerID}
	})
	mockJobs.On("GetJobCountForRunner", mock.Anything, runnerID).Return(2, nil).Once()

	dbClient := db.Client{Jobs: mockJobs, Runners: mockRunners, Events: mockEvents}

	logger, _ := logger.NewForTest()
	eventManager := events.NewEventManager(&dbClient, logger)
	eventManager.Start(ctx)

	service := &service{dbClient: &dbClient, eventManager: eventManager, logger: logger}

	require.NoError(t, service.waitForRunnerJobSlot(ctx, runnerID))
}

func TestClaimableJobEventFilter(t *testing.T) {
	sharedRunner := &models.Runner{
		Type:            models.SharedRunnerType,
		Tags:            []string{"linux", "fast"},
		RunUntaggedJobs: true,
	}
	taggedOnlyRunner := &models.Runner{
		Type:            models.GroupRunnerType,
		Tags:            []string{"linux"},
		RunUntaggedJobs: false,
	}

	tests := []struct {
		runner  *models.Runner
		name    string
		event   db.JobEventData
		rawData string // overrides the marshalled event; used to exercise malformed payloads
		passes  bool
	}{
		// Queued/unassigned gating.
		{
			runner: sharedRunner,
			name:   "non-queued job is filtered out",
			event:  db.JobEventData{Status: string(models.JobRunning)},
		},
		{
			runner: sharedRunner,
			name:   "already-assigned job is filtered out",
			event:  db.JobEventData{Status: string(models.JobQueued), RunnerID: ptr.String("r1")},
		},
		{
			runner:  sharedRunner,
			name:    "malformed payload is filtered out",
			rawData: "not json",
		},
		// Tag eligibility. Namespace scoping is enforced by the getNextAvailableJob
		// query rather than this filter, so it is not exercised here.
		{
			runner: sharedRunner,
			name:   "runner runs an untagged job when configured to",
			event:  db.JobEventData{Status: string(models.JobQueued)},
			passes: true,
		},
		{
			runner: sharedRunner,
			name:   "runner runs a subset-tagged job",
			event:  db.JobEventData{Status: string(models.JobQueued), Tags: []string{"linux"}},
			passes: true,
		},
		{
			runner: sharedRunner,
			name:   "job tag not in runner tags is filtered out",
			event:  db.JobEventData{Status: string(models.JobQueued), Tags: []string{"windows"}},
		},
		{
			runner: taggedOnlyRunner,
			name:   "runner that excludes untagged jobs filters them out",
			event:  db.JobEventData{Status: string(models.JobQueued)},
		},
		{
			runner: taggedOnlyRunner,
			name:   "runner that excludes untagged jobs still runs a tagged job",
			event:  db.JobEventData{Status: string(models.JobQueued), Tags: []string{"linux"}},
			passes: true,
		},
	}
	svc := &service{}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			data := []byte(test.rawData)
			if test.rawData == "" {
				var err error
				data, err = json.Marshal(test.event)
				require.NoError(t, err)
			}

			filter := svc.claimableJobEventFilter(test.runner)
			assert.Equal(t, test.passes, filter(json.RawMessage(data)))
		})
	}
}

func TestRunnerJobFinishedFilter(t *testing.T) {
	filter := runnerJobFinishedFilter("r1")

	tests := []struct {
		name   string
		data   string
		passes bool
	}{
		{
			name:   "this runner's finished job frees a slot",
			data:   `{"runner_id":"r1","status":"finished"}`,
			passes: true,
		},
		{
			name:   "this runner's canceled job frees a slot",
			data:   `{"runner_id":"r1","status":"canceled"}`,
			passes: true,
		},
		{
			name:   "this runner's still-running job does not free a slot",
			data:   `{"runner_id":"r1","status":"running"}`,
			passes: false,
		},
		{
			name:   "another runner's finished job is ignored",
			data:   `{"runner_id":"r2","status":"finished"}`,
			passes: false,
		},
		{
			name:   "unassigned job is ignored",
			data:   `{"runner_id":null,"status":"finished"}`,
			passes: false,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			assert.Equal(t, test.passes, filter(json.RawMessage(test.data)))
		})
	}
}

func TestSubscribeToJobs(t *testing.T) {
	// Test cases
	tests := []struct {
		authError      error
		input          *SubscribeToJobsInput
		name           string
		expectErrCode  errors.CodeType
		runner         *models.Runner
		sendEventData  []*db.JobEventData
		expectedEvents []Event
		isAdmin        bool
	}{
		{
			name: "subscribe to job events for a workspace",
			input: &SubscribeToJobsInput{
				WorkspaceID: ptr.String("workspace1"),
			},
			sendEventData: []*db.JobEventData{
				{
					ID:          "job1",
					WorkspaceID: "workspace1",
				},
				{
					ID:          "job2",
					WorkspaceID: "workspace2",
				},
			},
			expectedEvents: []Event{
				{
					Job: &models.Job{
						Metadata:    models.ResourceMetadata{ID: "job1"},
						WorkspaceID: "workspace1",
					},
					Action: "UPDATE",
				},
			},
		},
		{
			name: "not authorized to subscribe to job events for a workspace",
			input: &SubscribeToJobsInput{
				WorkspaceID: ptr.String("workspace1"),
			},
			authError:     errors.New("Unauthorized", errors.WithErrorCode(errors.EForbidden)),
			expectErrCode: errors.EForbidden,
		},
		{
			name: "subscribe to job events for a group runner",
			input: &SubscribeToJobsInput{
				RunnerID: ptr.String("runner1"),
			},
			sendEventData: []*db.JobEventData{
				{
					ID:       "job1",
					RunnerID: ptr.String("runner1"),
				},
				{
					ID:       "job2",
					RunnerID: ptr.String("runner2"),
				},
			},
			expectedEvents: []Event{
				{
					Job: &models.Job{
						Metadata: models.ResourceMetadata{ID: "job1"},
						RunnerID: ptr.String("runner1"),
					},
					Action: "UPDATE",
				},
			},
			runner: &models.Runner{
				Metadata: models.ResourceMetadata{ID: "runner1"},
				Type:     models.GroupRunnerType,
				GroupID:  ptr.String("group1"),
			},
		},
		{
			name: "not authorized to subscribe to job events for a group runner",
			input: &SubscribeToJobsInput{
				RunnerID: ptr.String("runner1"),
			},
			runner: &models.Runner{
				Metadata: models.ResourceMetadata{ID: "runner1"},
				Type:     models.GroupRunnerType,
				GroupID:  ptr.String("group1"),
			},
			authError:     errors.New("Unauthorized", errors.WithErrorCode(errors.EForbidden)),
			expectErrCode: errors.EForbidden,
		},
		{
			name: "subscribe to job events for a shared runner",
			input: &SubscribeToJobsInput{
				RunnerID: ptr.String("runner1"),
			},
			runner: &models.Runner{
				Metadata: models.ResourceMetadata{ID: "runner1"},
				Type:     models.SharedRunnerType,
			},
			isAdmin: true,
		},
		{
			name: "not authorized to subscribe to job events for a shared runner",
			input: &SubscribeToJobsInput{
				RunnerID: ptr.String("runner1"),
			},
			runner: &models.Runner{
				Metadata: models.ResourceMetadata{ID: "runner1"},
				Type:     models.SharedRunnerType,
			},
			expectErrCode: errors.EForbidden,
		},
		{
			name:    "subscribe to all job events",
			input:   &SubscribeToJobsInput{},
			isAdmin: true,
			sendEventData: []*db.JobEventData{
				{
					ID:       "job1",
					RunnerID: ptr.String("runner1"),
				},
				{
					ID:       "job2",
					RunnerID: ptr.String("runner2"),
				},
			},
			expectedEvents: []Event{
				{
					Job: &models.Job{
						Metadata: models.ResourceMetadata{ID: "job1"},
						RunnerID: ptr.String("runner1"),
					},
					Action: "UPDATE",
				},
				{
					Job: &models.Job{
						Metadata: models.ResourceMetadata{ID: "job2"},
						RunnerID: ptr.String("runner2"),
					},
					Action: "UPDATE",
				},
			},
		},
		{
			name:          "not authorized to subscribe to all job events",
			input:         &SubscribeToJobsInput{},
			expectErrCode: errors.EForbidden,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()

			mockCaller := auth.NewMockCaller(t)
			mockRunners := db.NewMockRunners(t)
			mockJobs := db.NewMockJobs(t)
			mockEvents := db.NewMockEvents(t)

			mockEventChannel := make(chan db.Event, 1)
			var roEventChan <-chan db.Event = mockEventChannel
			mockEvents.On("Listen", mock.Anything).Return(roEventChan, make(<-chan error)).Maybe()

			if test.input.RunnerID != nil {
				mockRunners.On("GetRunnerByID", mock.Anything, *test.input.RunnerID).Return(test.runner, nil)
			}

			if test.input.WorkspaceID != nil {
				mockCaller.On("RequirePermission", mock.Anything, models.ViewWorkspacePermission, mock.Anything).
					Return(test.authError)
			} else if test.input.RunnerID != nil {
				mockCaller.On("RequireAccessToInheritableResource",
					mock.Anything, mock.Anything, mock.Anything, mock.Anything).
					Return(test.authError).Maybe()
				mockCaller.On("IsAdminModeActivated", mock.Anything).Return(test.isAdmin).Maybe()
			} else {
				mockCaller.On("IsAdminModeActivated", mock.Anything).Return(test.isAdmin)
			}

			for _, e := range test.sendEventData {
				mockJobs.On("GetJobByID", mock.Anything, e.ID).Return(&models.Job{
					Metadata: models.ResourceMetadata{
						ID: e.ID,
					},
					WorkspaceID: e.WorkspaceID,
					RunnerID:    e.RunnerID,
				}, nil).Maybe()
			}

			dbClient := db.Client{
				Runners: mockRunners,
				Jobs:    mockJobs,
				Events:  mockEvents,
			}

			logger, _ := logger.NewForTest()
			eventManager := events.NewEventManager(&dbClient, logger)
			eventManager.Start(ctx)

			service := &service{
				dbClient:     &dbClient,
				eventManager: eventManager,
				logger:       logger,
			}

			events, err := service.SubscribeToJobs(auth.WithCaller(ctx, mockCaller), test.input)

			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err))
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			receivedEvents := []*Event{}

			go func() {
				for _, e := range test.sendEventData {
					encoded, err := json.Marshal(e)
					require.Nil(t, err)

					mockEventChannel <- db.Event{
						Table:  "jobs",
						Action: "UPDATE",
						ID:     e.ID,
						Data:   encoded,
					}
				}
			}()

			if len(test.expectedEvents) > 0 {
				for e := range events {
					eCopy := e
					receivedEvents = append(receivedEvents, eCopy)

					if len(receivedEvents) == len(test.expectedEvents) {
						break
					}
				}
			}

			require.Equal(t, len(test.expectedEvents), len(receivedEvents))
			for i, e := range test.expectedEvents {
				assert.Equal(t, e, *receivedEvents[i])
			}
		})
	}
}

func TestGetJobByID(t *testing.T) {
	sampleJob := &models.Job{
		Metadata: models.ResourceMetadata{
			ID: "job-id-1",
		},
		WorkspaceID: "workspace-1",
	}

	type testCase struct {
		name            string
		authError       error
		job             *models.Job
		expectErrorCode errors.CodeType
	}

	testCases := []testCase{
		{
			name: "successfully get job by id",
			job:  sampleJob,
		},
		{
			name:            "job not found",
			expectErrorCode: errors.ENotFound,
		},
		{
			name:            "subject is not authorized to view job",
			job:             sampleJob,
			authError:       errors.New("Forbidden", errors.WithErrorCode(errors.EForbidden)),
			expectErrorCode: errors.EForbidden,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx := t.Context()

			mockCaller := auth.NewMockCaller(t)
			mockCaller.On("UnauthorizedError", mock.Anything, false).Return(errors.New("not found", errors.WithErrorCode(errors.ENotFound))).Maybe()
			mockJobs := db.NewMockJobs(t)

			mockJobs.On("GetJobByID", mock.Anything, sampleJob.Metadata.ID).Return(test.job, nil)

			if test.job != nil {
				mockCaller.On("RequirePermission", mock.Anything, models.ViewJobPermission, mock.Anything, mock.Anything).Return(test.authError)
			}

			dbClient := &db.Client{
				Jobs: mockJobs,
			}

			service := &service{
				dbClient: dbClient,
			}

			actualJob, err := service.GetJobByID(auth.WithCaller(ctx, mockCaller), sampleJob.Metadata.ID)

			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				return
			}

			require.NoError(t, err)
			require.NotNil(t, actualJob)
			assert.Equal(t, test.job, actualJob)
		})
	}
}

func TestGetJobs(t *testing.T) {
	workspaceID := "ws1"
	runnerID := "r1"
	groupID := "g1"

	sampleJob := models.Job{
		Metadata: models.ResourceMetadata{
			ID: "job1",
		},
		WorkspaceID: workspaceID,
		RunnerID:    &runnerID,
	}

	type testCase struct {
		authError             error
		workspaceID           *string
		runnerID              *string
		name                  string
		injectRunner          *models.Runner
		injectRunnerPermError error
		expectErrorCode       errors.CodeType
		expectJob             bool
		isAdmin               bool
	}

	tests := []testCase{
		{
			name:        "non admin should be able to get jobs for a workspace",
			workspaceID: &workspaceID,
			expectJob:   true,
		},
		{
			name:      "admin should be able to get jobs for any workspace/runner",
			expectJob: true,
			isAdmin:   true,
		},
		{
			name:            "non admin does not have access to workspace",
			workspaceID:     &workspaceID,
			authError:       errors.New("Forbidden", errors.WithErrorCode(errors.EForbidden)),
			expectErrorCode: errors.EForbidden,
		},
		{
			name:            "only admin can get jobs for any workspace/runner",
			authError:       errors.New("Forbidden", errors.WithErrorCode(errors.EForbidden)),
			expectErrorCode: errors.EForbidden,
		},
		{
			name:     "non admin should be able to get jobs for a runner",
			runnerID: &runnerID,
			injectRunner: &models.Runner{
				Type:    models.GroupRunnerType,
				GroupID: &groupID,
			},
			expectJob: true,
		},
		{
			name:            "non admin should be able to get jobs for a runner except that the runner does not exist",
			runnerID:        &runnerID,
			expectErrorCode: errors.ENotFound,
		},
		{
			name:     "non admin does not have access to runner",
			runnerID: &runnerID,
			injectRunner: &models.Runner{
				Type:    models.GroupRunnerType,
				GroupID: &groupID,
			},
			injectRunnerPermError: errors.New("Forbidden", errors.WithErrorCode(errors.EForbidden)),
			expectErrorCode:       errors.EForbidden,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockJobs := db.NewMockJobs(t)
			mockCaller := auth.NewMockCaller(t)
			mockCaller.On("UnauthorizedError", mock.Anything, false).Return(errors.New("not found", errors.WithErrorCode(errors.ENotFound))).Maybe()
			mockRunners := db.NewMockRunners(t)

			if test.workspaceID != nil {
				mockCaller.On("RequirePermission", mock.Anything, models.ViewWorkspacePermission, mock.Anything).
					Return(test.authError)
			}
			if test.runnerID != nil {
				mockRunners.On("GetRunnerByID", mock.Anything, mock.Anything).
					Return(test.injectRunner, nil)
				mockCaller.On("RequireAccessToInheritableResource",
					mock.Anything, types.RunnerModelType, mock.Anything, mock.Anything).
					Return(test.injectRunnerPermError).Maybe()
			}
			mockCaller.On("IsAdminModeActivated", mock.Anything).Return(test.isAdmin).Maybe()

			if test.authError == nil {
				dbInput := &db.GetJobsInput{
					Filter: &db.JobFilter{
						WorkspaceID: test.workspaceID,
						RunnerID:    test.runnerID,
					},
				}

				dbResult := &db.JobsResult{Jobs: []models.Job{}}

				if test.expectJob {
					dbResult.Jobs = append(dbResult.Jobs, sampleJob)
				}

				mockJobs.On("GetJobs", mock.Anything, dbInput).Return(dbResult, nil).Maybe()
			}

			dbClient := &db.Client{
				Jobs:    mockJobs,
				Runners: mockRunners,
			}

			jobService := service{
				dbClient: dbClient,
			}

			jobsResult, err := jobService.GetJobs(auth.WithCaller(ctx, mockCaller),
				&GetJobsInput{
					WorkspaceID: test.workspaceID,
					RunnerID:    test.runnerID,
				})

			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				return
			}

			require.NoError(t, err)
			require.NotNil(t, jobsResult)
			assert.Equal(t, []models.Job{sampleJob}, jobsResult.Jobs)
		})
	}
}

func TestSubscribeToCancellationEvent(t *testing.T) {
	// Test cases
	tests := []struct {
		authError      error
		input          *CancellationSubscriptionsOptions
		name           string
		expectErrCode  errors.CodeType
		sendEvents     []*CancellationEvent
		expectedEvents []CancellationEvent
		isAdmin        bool
	}{
		{
			name: "subscribe to cancellation events for a job",
			input: &CancellationSubscriptionsOptions{
				JobID: "job1",
			},
			sendEvents: []*CancellationEvent{
				{
					Job: models.Job{
						Metadata: models.ResourceMetadata{
							ID: "job1",
						},
					},
				},
				{
					Job: models.Job{
						Metadata: models.ResourceMetadata{
							ID: "job2",
						},
					},
				},
			},
			expectedEvents: []CancellationEvent{
				{
					Job: *jobWithStatus(&models.Job{
						Metadata: models.ResourceMetadata{
							ID: "job1",
						},
					}, models.JobCanceling),
				},
			},
		},
		{
			name: "not authorized to subscribe to events for a job",
			input: &CancellationSubscriptionsOptions{
				JobID: "job1",
			},
			authError:     errors.New("Unauthorized", errors.WithErrorCode(errors.EForbidden)),
			expectErrCode: errors.EForbidden,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()

			mockCaller := auth.NewMockCaller(t)
			mockEvents := db.NewMockEvents(t)

			mockJobs := db.NewMockJobs(t)

			mockEventChannel := make(chan db.Event, 1)
			var roEventChan <-chan db.Event = mockEventChannel
			mockEvents.On("Listen", mock.Anything).Return(roEventChan, make(<-chan error)).Maybe()

			mockCaller.On("RequirePermission", mock.Anything, models.ViewJobPermission, mock.Anything, mock.Anything).
				Return(test.authError).Maybe()

			// For the call to GetJob outside the wait-for loop.
			mockJobs.On("GetJobByID", mock.Anything, "job1").
				Return(jobWithStatus(&models.Job{
					Metadata: models.ResourceMetadata{
						ID: "job1",
					},
				}, models.JobCanceling), nil).Maybe()

			// For the calls to GetJob inside the wait-for loop.
			for _, e := range test.sendEvents {
				mockJobs.On("GetJobByID", mock.Anything, e.Job.Metadata.ID).
					Return(jobWithStatus(&models.Job{
						Metadata: models.ResourceMetadata{
							ID: e.Job.Metadata.ID,
						},
					}, models.JobCanceling), nil).Maybe()
			}

			dbClient := db.Client{
				Jobs:   mockJobs,
				Events: mockEvents,
			}

			logger, _ := logger.NewForTest()
			eventManager := events.NewEventManager(&dbClient, logger)
			eventManager.Start(ctx)

			service := &service{
				dbClient:     &dbClient,
				eventManager: eventManager,
				logger:       logger,
			}

			events, err := service.SubscribeToCancellationEvent(auth.WithCaller(ctx, mockCaller), test.input)

			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err))
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			go func() {
				for _, e := range test.sendEvents {
					encoded, err := json.Marshal(e)
					require.Nil(t, err)

					mockEventChannel <- db.Event{
						Table:  "jobs",
						Action: "UPDATE",
						ID:     e.Job.Metadata.ID,
						Data:   encoded,
					}
				}
			}()

			receivedEvents := []*CancellationEvent{}
			if len(test.expectedEvents) > 0 {
				for e := range events {
					eCopy := e
					receivedEvents = append(receivedEvents, eCopy)

					if len(receivedEvents) == len(test.expectedEvents) {
						break
					}
				}
			}

			require.Equal(t, len(test.expectedEvents), len(receivedEvents))
			for i, e := range test.expectedEvents {
				assert.Equal(t, e, *receivedEvents[i])
			}
		})
	}
}

func TestSubscribeToCancellationEventStaysOpenUntilCanceled(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	mockCaller := auth.NewMockCaller(t)
	mockEvents := db.NewMockEvents(t)
	mockJobs := db.NewMockJobs(t)

	mockEventChannel := make(chan db.Event, 1)
	var roEventChan <-chan db.Event = mockEventChannel
	mockEvents.On("Listen", mock.Anything).Return(roEventChan, make(<-chan error)).Maybe()

	mockCaller.On("RequirePermission", mock.Anything, models.ViewJobPermission, mock.Anything, mock.Anything).Return(nil)

	canceling := jobWithStatus(&models.Job{Metadata: models.ResourceMetadata{ID: "job1"}}, models.JobCanceling)
	forceCanceled := jobWithStatus(&models.Job{Metadata: models.ResourceMetadata{ID: "job1"}}, models.JobCanceled)
	forceCanceled.ForceCanceled = true

	// Authorization lookup, then the lookup after the subscription is set up: the job is canceling.
	mockJobs.On("GetJobByID", mock.Anything, "job1").Return(canceling, nil).Twice()
	// Lookup for the force cancel event.
	mockJobs.On("GetJobByID", mock.Anything, "job1").Return(forceCanceled, nil).Once()

	dbClient := db.Client{Jobs: mockJobs, Events: mockEvents}

	logger, _ := logger.NewForTest()
	eventManager := events.NewEventManager(&dbClient, logger)
	eventManager.Start(ctx)

	service := &service{dbClient: &dbClient, eventManager: eventManager, logger: logger}

	eventChan, err := service.SubscribeToCancellationEvent(auth.WithCaller(ctx, mockCaller), &CancellationSubscriptionsOptions{JobID: "job1"})
	require.NoError(t, err)

	// The current canceling status is delivered first, and the stream stays open.
	first := <-eventChan
	require.NotNil(t, first)
	assert.Equal(t, models.JobCanceling, first.Job.GetStatus())

	encoded, err := json.Marshal(db.JobEventData{ID: "job1", Status: string(models.JobCanceled)})
	require.NoError(t, err)
	mockEventChannel <- db.Event{Table: "jobs", Action: "UPDATE", ID: "job1", Data: encoded}

	// The force cancel is delivered on the same stream, which then closes since the job is final.
	second := <-eventChan
	require.NotNil(t, second)
	assert.Equal(t, models.JobCanceled, second.Job.GetStatus())
	assert.True(t, second.Job.ForceCanceled)

	select {
	case _, ok := <-eventChan:
		assert.False(t, ok, "expected the stream to close after the job was canceled")
	case <-ctx.Done():
		t.Fatal("stream did not close after the job was canceled")
	}
}

func TestSetJobStatus(t *testing.T) {
	jobID := "job-1"
	workspaceID := "workspace-1"
	runnerPath := "group-1/runner-1"
	now := time.Now()

	type testCase struct {
		name                          string
		existingJob                   *models.Job
		inputStatus                   models.JobStatus
		jobProtocolVersion            string
		authError                     error
		expectErrorCode               errors.CodeType
		expectOutdatedProtocolVersion *bool
	}

	testCases := []testCase{
		{
			name: "successfully set job status to running with current protocol version",
			existingJob: jobWithStatus(&models.Job{
				Metadata:    models.ResourceMetadata{ID: jobID},
				WorkspaceID: workspaceID,
				RunnerPath:  &runnerPath,
				Timestamps: models.JobTimestamps{
					QueuedTimestamp:  &now,
					PendingTimestamp: &now,
				},
			}, models.JobPending),
			inputStatus:                   models.JobRunning,
			jobProtocolVersion:            models.CurrentJobProtocolVersion,
			expectOutdatedProtocolVersion: ptr.Bool(false),
		},
		{
			name: "successfully set job status to running with outdated protocol version",
			existingJob: jobWithStatus(&models.Job{
				Metadata:    models.ResourceMetadata{ID: jobID},
				WorkspaceID: workspaceID,
				RunnerPath:  &runnerPath,
				Timestamps: models.JobTimestamps{
					QueuedTimestamp:  &now,
					PendingTimestamp: &now,
				},
			}, models.JobPending),
			inputStatus:                   models.JobRunning,
			jobProtocolVersion:            "0.1.0",
			expectOutdatedProtocolVersion: ptr.Bool(true),
		},
		{
			name: "successfully set job status to running with empty protocol version",
			existingJob: jobWithStatus(&models.Job{
				Metadata:    models.ResourceMetadata{ID: jobID},
				WorkspaceID: workspaceID,
				RunnerPath:  &runnerPath,
				Timestamps: models.JobTimestamps{
					QueuedTimestamp:  &now,
					PendingTimestamp: &now,
				},
			}, models.JobPending),
			inputStatus:                   models.JobRunning,
			jobProtocolVersion:            "",
			expectOutdatedProtocolVersion: ptr.Bool(true),
		},
		{
			name: "successfully set job status to finished with current protocol version",
			existingJob: jobWithStatus(&models.Job{
				Metadata:    models.ResourceMetadata{ID: jobID},
				WorkspaceID: workspaceID,
				Timestamps: models.JobTimestamps{
					RunningTimestamp: &now,
				},
			}, models.JobRunning),
			inputStatus:                   models.JobFinished,
			jobProtocolVersion:            models.CurrentJobProtocolVersion,
			expectOutdatedProtocolVersion: ptr.Bool(false),
		},
		{
			name: "outdated protocol version on finished transition flags job (simulates API upgrade mid-job)",
			existingJob: jobWithStatus(&models.Job{
				Metadata:    models.ResourceMetadata{ID: jobID},
				WorkspaceID: workspaceID,
				Timestamps: models.JobTimestamps{
					RunningTimestamp: &now,
				},
			}, models.JobRunning),
			inputStatus:                   models.JobFinished,
			jobProtocolVersion:            "0.1.0",
			expectOutdatedProtocolVersion: ptr.Bool(true),
		},
		{
			name:               "job not found",
			existingJob:        nil,
			inputStatus:        models.JobRunning,
			jobProtocolVersion: "",
			expectErrorCode:    errors.ENotFound,
		},
		{
			name: "subject does not have permission to update job",
			existingJob: jobWithStatus(&models.Job{
				Metadata:    models.ResourceMetadata{ID: jobID},
				WorkspaceID: workspaceID,
			}, models.JobPending),
			inputStatus:        models.JobRunning,
			jobProtocolVersion: "",
			authError:          errors.New("Forbidden", errors.WithErrorCode(errors.EForbidden)),
			expectErrorCode:    errors.EForbidden,
		},
	}
	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx := t.Context()

			mockJobs := db.NewMockJobs(t)
			mockCaller := auth.NewMockCaller(t)
			mockCaller.On("UnauthorizedError", mock.Anything, false).Return(errors.New("not found", errors.WithErrorCode(errors.ENotFound))).Maybe()
			mockTransactions := db.NewMockTransactions(t)
			mockLogStreams := db.NewMockLogStreams(t)
			mockWorkspaces := db.NewMockWorkspaces(t)
			mockCmdProcessor := engine.NewMockCmdProcessor(t)
			testLogger, _ := logger.NewForTest()

			mockJobs.On("GetJobByID", mock.Anything, jobID).Return(test.existingJob, nil)

			if test.existingJob != nil {
				mockCaller.On("RequirePermission", mock.Anything, models.UpdateJobPermission, mock.Anything, mock.Anything).
					Return(test.authError)
			}

			if test.existingJob != nil && test.authError == nil {
				mockJobs.On("UpdateJob", mock.Anything, mock.Anything).Return(test.existingJob, nil)

				// Only reached when the new status is final; harmless otherwise.
				mockLogStreams.On("GetLogStreamByJobID", mock.Anything, jobID).Return(nil, nil).Maybe()

				// The real command processor owns the transaction and runs the
				// command (which invokes the PersistJob hook that writes the job and
				// completes the log stream) before committing. Simulate that here so
				// the job-persistence path is exercised.
				mockCmdProcessor.On("ProcessCommand", mock.Anything, mock.Anything).
					Run(func(args mock.Arguments) {
						cmd, ok := args.Get(1).(*commands.SyncJobStatus)
						require.True(t, ok)
						require.NotNil(t, cmd.PersistJob)
						require.NoError(t, cmd.PersistJob(ctx))
					}).Return(nil)
			}

			dbClient := &db.Client{
				Jobs:         mockJobs,
				Transactions: mockTransactions,
				LogStreams:   mockLogStreams,
				Workspaces:   mockWorkspaces,
			}

			svc := &service{
				logger:       testLogger,
				dbClient:     dbClient,
				cmdProcessor: mockCmdProcessor,
				cmdFactory:   &commands.Factory{},
			}

			result, err := svc.SetJobStatus(auth.WithCaller(ctx, mockCaller), jobID, test.inputStatus, test.jobProtocolVersion)

			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				return
			}

			require.NoError(t, err)
			require.NotNil(t, result)

			if test.expectOutdatedProtocolVersion != nil {
				assert.Equal(t, *test.expectOutdatedProtocolVersion, result.OutdatedJobProtocolVersion)
			}
		})
	}
}

func TestGetRunnerAvailabilityForJob(t *testing.T) {
	jobID := "job-1"
	runnerID := "runner-1"
	groupID := "group-1"
	workspaceID := "workspace-1"
	workspacePath := groupID + "/" + workspaceID
	now := time.Now()
	recent := now.Add(-40 * time.Second)
	longAgo := now.Add(-80 * time.Second)
	groupRunnerType := models.GroupRunnerType

	sampleWorkspace := models.Workspace{
		Metadata: models.ResourceMetadata{
			ID: workspaceID,
		},
		FullPath: workspacePath,
	}

	type testCase struct {
		job                    *models.Job
		expectResponse         RunnerAvailabilityStatusType
		name                   string
		authError              error
		permsError             error
		expectErrorCode        errors.CodeType
		expectGetRunnersInput  *db.GetRunnersInput
		sessionTimestamp       time.Time
		injectGetRunnersResult *db.RunnersResult
	}

	testCases := []testCase{
		{
			name: "has an active shared runner",
			job: &models.Job{
				Metadata: models.ResourceMetadata{
					ID: jobID,
				},
				WorkspaceID: workspaceID,
			},
			expectGetRunnersInput: &db.GetRunnersInput{
				Filter: &db.RunnerFilter{
					RunnerType:     &groupRunnerType,
					NamespacePaths: []string{"group-1/workspace-1", "group-1"},
					Enabled:        ptr.Bool(true),
					TagFilter: &db.RunnerTagFilter{
						RunUntaggedJobs: ptr.Bool(true),
					},
				},
			},
			injectGetRunnersResult: &db.RunnersResult{
				Runners: []models.Runner{
					{
						Metadata: models.ResourceMetadata{
							ID: runnerID,
						},
						Type:            models.SharedRunnerType,
						Name:            "shared-runner",
						RunUntaggedJobs: true,
					},
				},
			},
			sessionTimestamp: recent,
			expectResponse:   RunnerAvailabilityStatusAvailableType,
		},
		{
			name: "runner disqualified due to job tags that runner does not have",
			job: &models.Job{
				Metadata: models.ResourceMetadata{
					ID: jobID,
				},
				WorkspaceID: workspaceID,
				Tags:        []string{"job-tag"},
			},
			expectGetRunnersInput: &db.GetRunnersInput{
				Filter: &db.RunnerFilter{
					RunnerType:     &groupRunnerType,
					NamespacePaths: []string{"group-1/workspace-1", "group-1"},
					Enabled:        ptr.Bool(true),
					TagFilter: &db.RunnerTagFilter{
						TagSubset: []string{"job-tag"},
					},
				},
			},
			injectGetRunnersResult: &db.RunnersResult{
				Runners: []models.Runner{},
			},
			sessionTimestamp: recent,
			expectResponse:   RunnerAvailabilityStatusNoneType,
		},
		{
			name: "runner disqualified because it won't run untagged jobs",
			job: &models.Job{
				Metadata: models.ResourceMetadata{
					ID: jobID,
				},
				WorkspaceID: workspaceID,
			},
			expectGetRunnersInput: &db.GetRunnersInput{
				Filter: &db.RunnerFilter{
					RunnerType:     &groupRunnerType,
					NamespacePaths: []string{"group-1/workspace-1", "group-1"},
					Enabled:        ptr.Bool(true),
					TagFilter: &db.RunnerTagFilter{
						RunUntaggedJobs: ptr.Bool(true),
					},
				},
			},
			injectGetRunnersResult: &db.RunnersResult{
				Runners: []models.Runner{},
			},
			sessionTimestamp: recent,
			expectResponse:   RunnerAvailabilityStatusNoneType,
		},
		{
			name: "has a stale group runner",
			job: &models.Job{
				Metadata: models.ResourceMetadata{
					ID: jobID,
				},
				WorkspaceID: workspaceID,
			},
			expectGetRunnersInput: &db.GetRunnersInput{
				Filter: &db.RunnerFilter{
					RunnerType:     &groupRunnerType,
					NamespacePaths: []string{"group-1/workspace-1", "group-1"},
					Enabled:        ptr.Bool(true),
					TagFilter: &db.RunnerTagFilter{
						RunUntaggedJobs: ptr.Bool(true),
					},
				},
			},
			injectGetRunnersResult: &db.RunnersResult{
				Runners: []models.Runner{
					{
						Metadata: models.ResourceMetadata{
							ID: runnerID,
						},
						Type:            models.GroupRunnerType,
						Name:            "group-runner",
						RunUntaggedJobs: true,
					},
				},
			},
			sessionTimestamp: longAgo,
			expectResponse:   RunnerAvailabilityStatusInactiveType,
		},
		{
			name: "no matching group runner",
			job: &models.Job{
				Metadata: models.ResourceMetadata{
					ID: jobID,
				},
				WorkspaceID: workspaceID,
			},
			expectGetRunnersInput: &db.GetRunnersInput{
				Filter: &db.RunnerFilter{
					RunnerType:     &groupRunnerType,
					NamespacePaths: []string{"group-1/workspace-1", "group-1"},
					Enabled:        ptr.Bool(true),
					TagFilter: &db.RunnerTagFilter{
						RunUntaggedJobs: ptr.Bool(true),
					},
				},
			},
			injectGetRunnersResult: &db.RunnersResult{
				Runners: []models.Runner{},
			},
			sessionTimestamp: recent,
			expectResponse:   RunnerAvailabilityStatusNoneType,
		},
		{
			name: "subject lacks permission to query",
			job: &models.Job{
				Metadata: models.ResourceMetadata{
					ID: jobID,
				},
				WorkspaceID: workspaceID,
			},
			expectGetRunnersInput: &db.GetRunnersInput{
				Filter: &db.RunnerFilter{
					RunnerType:     &groupRunnerType,
					NamespacePaths: []string{"group-1/workspace-1", "group-1"},
					Enabled:        ptr.Bool(true),
					TagFilter:      &db.RunnerTagFilter{},
				},
			},
			injectGetRunnersResult: &db.RunnersResult{
				Runners: []models.Runner{
					{
						Metadata: models.ResourceMetadata{
							ID: runnerID,
						},
						Type: models.GroupRunnerType,
						Name: "group-runner",
					},
				},
			},
			sessionTimestamp: recent,
			permsError:       errors.New("Permission Denied", errors.WithErrorCode(errors.EForbidden)),
			expectErrorCode:  errors.EForbidden,
		},
		{
			name: "subject is not authenticated",
			job: &models.Job{
				Metadata: models.ResourceMetadata{
					ID: jobID,
				},
				WorkspaceID: workspaceID,
			},
			expectGetRunnersInput: &db.GetRunnersInput{
				Filter: &db.RunnerFilter{
					RunnerType: &groupRunnerType,
					RunnerName: &runnerID,
					Enabled:    ptr.Bool(true),
					TagFilter:  &db.RunnerTagFilter{},
				},
			},
			injectGetRunnersResult: &db.RunnersResult{
				Runners: []models.Runner{
					{
						Metadata: models.ResourceMetadata{
							ID: runnerID,
						},
						Type: models.SharedRunnerType,
						Name: "shared-runner",
					},
				},
			},
			authError:       errors.New("Unauthorized", errors.WithErrorCode(errors.EForbidden)),
			expectErrorCode: errors.EUnauthorized,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockJobs := db.NewMockJobs(t)
			mockRunners := db.NewMockRunners(t)
			mockRunnerSessions := db.NewMockRunnerSessions(t)
			mockCaller := auth.NewMockCaller(t)
			mockWorkspaces := db.NewMockWorkspaces(t)

			mockJobs.On("GetJobByID", mock.Anything, jobID).
				Return(test.job, nil).Maybe()

			mockCaller.On("RequirePermission", mock.Anything, models.ViewJobPermission, mock.Anything, mock.Anything).
				Return(test.permsError).Maybe()

			mockWorkspaces.On("GetWorkspaceByID", mock.Anything, workspaceID).
				Return(&sampleWorkspace, nil).Maybe()

			// For the call to get shared runners.
			sharedRunnerType := models.SharedRunnerType
			mockRunners.On("GetRunners", mock.Anything, &db.GetRunnersInput{
				Filter: &db.RunnerFilter{
					RunnerType: &sharedRunnerType,
					Enabled:    ptr.Bool(true),
					TagFilter:  test.expectGetRunnersInput.Filter.TagFilter,
				},
			}).
				Return(test.injectGetRunnersResult, nil).Maybe()

			// For the call to get group runners.
			mockRunners.On("GetRunners", mock.Anything, test.expectGetRunnersInput).
				Return(test.injectGetRunnersResult, nil).Maybe()

			toSort := db.RunnerSessionSortableFieldLastContactedAtDesc
			mockRunnerSessions.On("GetRunnerSessions", mock.Anything, &db.GetRunnerSessionsInput{
				Sort: &toSort,
				PaginationOptions: &pagination.Options{
					First: ptr.Int32(1),
				},
				Filter: &db.RunnerSessionFilter{
					RunnerID: &runnerID,
				},
			}).
				Return(&db.RunnerSessionsResult{
					RunnerSessions: []models.RunnerSession{
						{
							LastContactTimestamp: test.sessionTimestamp,
							RunnerID:             runnerID,
						},
					},
				}, nil).Maybe()

			dbClient := &db.Client{
				Jobs:           mockJobs,
				Runners:        mockRunners,
				RunnerSessions: mockRunnerSessions,
				Workspaces:     mockWorkspaces,
			}

			logger, _ := logger.NewForTest()
			service := &service{
				dbClient: dbClient,
				logger:   logger,
			}

			callerContext := ctx
			if test.authError == nil {
				callerContext = auth.WithCaller(ctx, mockCaller)
			}

			actualResponse, err := service.GetRunnerAvailabilityForJob(callerContext, jobID)

			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if test.expectResponse != "" {
				assert.Equal(t, &test.expectResponse, actualResponse)
			}
		})
	}
}

func TestGetLogStreamsByJobIDs(t *testing.T) {
	sampleJob := models.Job{
		Metadata:    models.ResourceMetadata{ID: "job-id-1"},
		WorkspaceID: "workspace-1",
	}

	type testCase struct {
		authError       error
		name            string
		expectErrorCode errors.CodeType
	}

	sampleLogStream := models.LogStream{
		Metadata: models.ResourceMetadata{ID: "log-stream-1"},
		JobID:    &sampleJob.Metadata.ID,
	}

	testCases := []testCase{
		{
			name: "subject is authorized",
		},
		{
			name:            "subject is not authorized",
			authError:       errors.New("Forbidden", errors.WithErrorCode(errors.EForbidden)),
			expectErrorCode: errors.EForbidden,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			mockCaller := auth.NewMockCaller(t)
			mockJobs := db.NewMockJobs(t)
			mockLogStreams := db.NewMockLogStreams(t)

			mockJobs.On("GetJobs", mock.Anything, mock.Anything).Return(&db.JobsResult{Jobs: []models.Job{sampleJob}}, nil)
			mockCaller.On("RequirePermission", mock.Anything, models.ViewJobPermission, mock.Anything, mock.Anything).Return(test.authError)

			if test.authError == nil {
				mockLogStreams.On("GetLogStreams", mock.Anything, mock.Anything).
					Return(&db.LogStreamsResult{LogStreams: []models.LogStream{sampleLogStream}}, nil)
			}

			service := &service{
				dbClient: &db.Client{Jobs: mockJobs, LogStreams: mockLogStreams},
			}

			actual, err := service.GetLogStreamsByJobIDs(auth.WithCaller(context.Background(), mockCaller), []string{"job-id-1"})

			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				return
			}

			require.NoError(t, err)
			assert.Equal(t, []models.LogStream{sampleLogStream}, actual)
		})
	}
}

func TestIsProtocolVersionOutdated(t *testing.T) {
	// Tests run against the package-level currentProtocolVersion which is
	// models.CurrentJobProtocolVersion ("1.1.0" at the time of writing).
	tests := []struct {
		name            string
		executorVersion string
		expected        bool
	}{
		{"older major", "0.9.0", true},
		{"older minor", "0.1.0", true},
		{"older patch", "0.0.1", true},
		{"previous minor", "1.0.0", true},
		{"same version", models.CurrentJobProtocolVersion, false},
		{"newer minor", "1.2.0", false},
		{"newer major", "2.0.0", false},
		{"invalid executor version", "invalid", true},
		{"empty executor version", "", true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			result := isProtocolVersionOutdated(test.executorVersion)
			assert.Equal(t, test.expected, result)
		})
	}
}

func TestJobDispatched(t *testing.T) {
	jobID := "job-1"
	runnerID := "runner-1"
	workspaceID := "workspace-1"

	testCases := []struct {
		existingJob     *models.Job
		authError       error
		name            string
		expectErrorCode errors.CodeType
	}{
		{
			name: "records dispatcher data and limits",
			existingJob: &models.Job{
				Metadata:    models.ResourceMetadata{ID: jobID},
				WorkspaceID: workspaceID,
				RunnerID:    &runnerID,
			},
		},
		{
			name:            "job not found",
			existingJob:     nil,
			expectErrorCode: errors.ENotFound,
		},
		{
			name: "job has no runner",
			existingJob: &models.Job{
				Metadata:    models.ResourceMetadata{ID: jobID},
				WorkspaceID: workspaceID,
			},
			expectErrorCode: errors.ENotFound,
		},
		{
			name: "caller lacks permission",
			existingJob: &models.Job{
				Metadata:    models.ResourceMetadata{ID: jobID},
				WorkspaceID: workspaceID,
				RunnerID:    &runnerID,
			},
			authError:       errors.New("Forbidden", errors.WithErrorCode(errors.EForbidden)),
			expectErrorCode: errors.EForbidden,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx := context.Background()

			mockJobs := db.NewMockJobs(t)
			mockCaller := auth.NewMockCaller(t)
			mockCaller.On("UnauthorizedError", mock.Anything, false).Return(errors.New("not found", errors.WithErrorCode(errors.ENotFound))).Maybe()

			mockJobs.On("GetJobByID", mock.Anything, jobID).Return(test.existingJob, nil)

			if test.existingJob != nil && test.existingJob.RunnerID != nil {
				mockCaller.On("RequirePermission", mock.Anything, models.ClaimJobPermission, mock.Anything).
					Return(test.authError)

				if test.authError == nil {
					mockJobs.On("UpdateJob", mock.Anything, mock.MatchedBy(func(j *models.Job) bool {
						return j.DispatcherData["resourceName"] == "pod-1"
					})).Return(test.existingJob, nil)
				}
			}

			logger, _ := logger.NewForTest()
			service := &service{dbClient: &db.Client{Jobs: mockJobs}, logger: logger}

			err := service.JobDispatched(auth.WithCaller(ctx, mockCaller), jobID, map[string]string{"resourceName": "pod-1"}, nil)

			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				return
			}

			require.NoError(t, err)
		})
	}

	t.Run("rejects dispatcher data over the size limit", func(t *testing.T) {
		mockCaller := auth.NewMockCaller(t)
		mockCaller.On("UnauthorizedError", mock.Anything, false).Return(errors.New("not found", errors.WithErrorCode(errors.ENotFound))).Maybe()
		logger, _ := logger.NewForTest()
		service := &service{logger: logger}

		oversized := map[string]string{"blob": strings.Repeat("x", maxDispatcherDataBytes+1)}
		err := service.JobDispatched(auth.WithCaller(context.Background(), mockCaller), jobID, oversized, nil)

		assert.Equal(t, errors.EInvalid, errors.ErrorCode(err))
	})
}

func TestClaimJobsForCleanup(t *testing.T) {
	runnerID := "runner-1"

	testCases := []struct {
		existingRunner  *models.Runner
		authError       error
		name            string
		expectErrorCode errors.CodeType
		expectCount     int
	}{
		{
			name: "claims jobs for cleanup",
			existingRunner: &models.Runner{
				Metadata: models.ResourceMetadata{ID: runnerID, TRN: trn.TypeRunner.Build("shared-runner")},
				Type:     models.SharedRunnerType,
			},
			expectCount: 1,
		},
		{
			name:            "runner not found",
			existingRunner:  nil,
			expectErrorCode: errors.ENotFound,
		},
		{
			name: "caller lacks permission",
			existingRunner: &models.Runner{
				Metadata: models.ResourceMetadata{ID: runnerID, TRN: trn.TypeRunner.Build("shared-runner")},
				Type:     models.SharedRunnerType,
			},
			authError:       errors.New("Forbidden", errors.WithErrorCode(errors.EForbidden)),
			expectErrorCode: errors.EForbidden,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx := context.Background()

			mockJobs := db.NewMockJobs(t)
			mockRunners := db.NewMockRunners(t)
			mockCaller := auth.NewMockCaller(t)
			mockCaller.On("UnauthorizedError", mock.Anything, false).Return(errors.New("not found", errors.WithErrorCode(errors.ENotFound))).Maybe()

			mockRunners.On("GetRunnerByID", mock.Anything, runnerID).Return(test.existingRunner, nil)

			if test.existingRunner != nil {
				mockCaller.On("RequirePermission", mock.Anything, models.ClaimJobPermission, mock.Anything).
					Return(test.authError)

				if test.authError == nil {
					mockJobs.On("ClaimJobsForCleanup", mock.Anything, mock.MatchedBy(func(input *db.ClaimJobsForCleanupInput) bool {
						return input.RunnerID == runnerID
					})).Return([]models.Job{{Metadata: models.ResourceMetadata{ID: "job-1"}}}, nil)
				}
			}

			logger, _ := logger.NewForTest()
			service := &service{dbClient: &db.Client{Jobs: mockJobs, Runners: mockRunners}, logger: logger}

			jobs, err := service.ClaimJobsForCleanup(auth.WithCaller(ctx, mockCaller), &ClaimJobsForCleanupInput{
				RunnerID: runnerID,
				Limit:    10,
			})

			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				return
			}

			require.NoError(t, err)
			assert.Len(t, jobs, test.expectCount)
		})
	}
}

func TestMarkJobsCleanedUp(t *testing.T) {
	runnerID := "runner-1"

	testCases := []struct {
		existingRunner  *models.Runner
		authError       error
		name            string
		jobIDs          []string
		expectErrorCode errors.CodeType
		expectDBCall    bool
	}{
		{
			name: "marks jobs cleaned up",
			existingRunner: &models.Runner{
				Metadata: models.ResourceMetadata{ID: runnerID, TRN: trn.TypeRunner.Build("shared-runner")},
				Type:     models.SharedRunnerType,
			},
			jobIDs:       []string{"job-1", "job-2"},
			expectDBCall: true,
		},
		{
			name: "no job IDs is a no-op",
			existingRunner: &models.Runner{
				Metadata: models.ResourceMetadata{ID: runnerID, TRN: trn.TypeRunner.Build("shared-runner")},
				Type:     models.SharedRunnerType,
			},
			jobIDs:       nil,
			expectDBCall: false,
		},
		{
			name:            "runner not found",
			existingRunner:  nil,
			jobIDs:          []string{"job-1"},
			expectErrorCode: errors.ENotFound,
		},
		{
			name: "caller lacks permission",
			existingRunner: &models.Runner{
				Metadata: models.ResourceMetadata{ID: runnerID, TRN: trn.TypeRunner.Build("shared-runner")},
				Type:     models.SharedRunnerType,
			},
			jobIDs:          []string{"job-1"},
			authError:       errors.New("Forbidden", errors.WithErrorCode(errors.EForbidden)),
			expectErrorCode: errors.EForbidden,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx := context.Background()

			mockJobs := db.NewMockJobs(t)
			mockRunners := db.NewMockRunners(t)
			mockCaller := auth.NewMockCaller(t)
			mockCaller.On("UnauthorizedError", mock.Anything, false).Return(errors.New("not found", errors.WithErrorCode(errors.ENotFound))).Maybe()

			// The empty-input case returns before any runner lookup.
			if len(test.jobIDs) > 0 {
				mockRunners.On("GetRunnerByID", mock.Anything, runnerID).Return(test.existingRunner, nil)

				if test.existingRunner != nil {
					mockCaller.On("RequirePermission", mock.Anything, models.ClaimJobPermission, mock.Anything).
						Return(test.authError)
				}
			}

			if test.expectDBCall {
				mockJobs.On("MarkJobsCleanedUp", mock.Anything, runnerID, test.jobIDs).Return(nil)
			}

			logger, _ := logger.NewForTest()
			service := &service{dbClient: &db.Client{Jobs: mockJobs, Runners: mockRunners}, logger: logger}

			err := service.MarkJobsCleanedUp(auth.WithCaller(ctx, mockCaller), &MarkJobsCleanedUpInput{
				RunnerID: runnerID,
				JobIDs:   test.jobIDs,
			})

			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				return
			}

			require.NoError(t, err)
		})
	}
}

// TestGetJobsByIDs verifies that jobs the caller cannot view are left out of the result instead of
// failing the whole batch.
func TestGetJobsByIDs(t *testing.T) {
	visible := models.Job{Metadata: models.ResourceMetadata{ID: "job-1"}, WorkspaceID: "workspace-1"}
	hidden := models.Job{Metadata: models.ResourceMetadata{ID: "job-2"}, WorkspaceID: "workspace-2"}

	tests := []struct {
		name            string
		accessResults   []error // one per job, in order
		expectResult    []models.Job
		expectErrorCode errors.CodeType
	}{
		{
			name:          "all jobs are visible",
			accessResults: []error{nil, nil},
			expectResult:  []models.Job{visible, hidden},
		},
		{
			name:          "jobs the caller cannot view are left out",
			accessResults: []error{nil, errors.New("forbidden", errors.WithErrorCode(errors.EForbidden))},
			expectResult:  []models.Job{visible},
		},
		{
			name:          "a workspace the caller cannot see is treated as denied",
			accessResults: []error{errors.New("not found", errors.WithErrorCode(errors.ENotFound)), nil},
			expectResult:  []models.Job{hidden},
		},
		{
			name:            "an error other than access denied fails the request",
			accessResults:   []error{errors.New("db down", errors.WithErrorCode(errors.EInternal))},
			expectErrorCode: errors.EInternal,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			mockCaller := auth.NewMockCaller(t)
			for _, accessErr := range test.accessResults {
				mockCaller.On("RequirePermission", mock.Anything, models.ViewJobPermission, mock.Anything, mock.Anything).
					Return(accessErr).Once()
			}

			mockJobs := db.NewMockJobs(t)
			mockJobs.On("GetJobs", mock.Anything, mock.Anything).
				Return(&db.JobsResult{Jobs: []models.Job{visible, hidden}}, nil)

			service := &service{dbClient: &db.Client{Jobs: mockJobs}}

			jobs, err := service.GetJobsByIDs(auth.WithCaller(t.Context(), mockCaller), []string{"job-1", "job-2"})

			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				return
			}

			require.NoError(t, err)
			assert.Equal(t, test.expectResult, jobs)
		})
	}
}

// A caller with no memberships gets the caller's denial for a missing ID and for an existing one it
// cannot access, so the response does not say which IDs exist.
func TestJobIDMethodsMissingMatchesDenied(t *testing.T) {
	const (
		jobID       = "job-1"
		runnerID    = "runner-1"
		workspaceID = "workspace-1"
	)

	existingJob := &models.Job{Metadata: models.ResourceMetadata{ID: jobID}, WorkspaceID: workspaceID, RunnerID: ptr.String(runnerID)}
	jobWithoutRunner := &models.Job{Metadata: models.ResourceMetadata{ID: jobID}, WorkspaceID: workspaceID}

	tests := []struct {
		name        string
		existingJob *models.Job
		call        func(ctx context.Context, svc *service) error
	}{
		{
			name:        "GetJobByID",
			existingJob: existingJob,
			call: func(ctx context.Context, svc *service) error {
				_, err := svc.GetJobByID(ctx, jobID)

				return err
			},
		},
		{
			name:        "SetJobStatus",
			existingJob: existingJob,
			call: func(ctx context.Context, svc *service) error {
				_, err := svc.SetJobStatus(ctx, jobID, models.JobRunning, "")

				return err
			},
		},
		{
			name:        "WriteLogs",
			existingJob: existingJob,
			call: func(ctx context.Context, svc *service) error {
				_, err := svc.WriteLogs(ctx, jobID, 0, []byte("log"))

				return err
			},
		},
		{
			name:        "ReadLogs",
			existingJob: existingJob,
			call: func(ctx context.Context, svc *service) error {
				_, err := svc.ReadLogs(ctx, jobID, 0, 10)

				return err
			},
		},
		{
			name:        "JobDispatched for a job with a runner",
			existingJob: existingJob,
			call: func(ctx context.Context, svc *service) error {
				return svc.JobDispatched(ctx, jobID, nil, nil)
			},
		},
		{
			name:        "JobDispatched for a job without a runner",
			existingJob: jobWithoutRunner,
			call: func(ctx context.Context, svc *service) error {
				return svc.JobDispatched(ctx, jobID, nil, nil)
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			run := func(jobExists bool) error {
				mockJobs := db.NewMockJobs(t)
				mockAuthorizer := auth.NewMockAuthorizer(t)
				mockMonitor := maintenance.NewMockMonitor(t)

				mockMonitor.On("InMaintenanceMode", mock.Anything).Return(false, nil).Maybe()

				var found *models.Job
				if jobExists {
					found = test.existingJob
				}

				mockJobs.On("GetJobByID", mock.Anything, jobID).Return(found, nil)

				caller := auth.NewUserCaller(&models.User{Username: "no-access"}, mockAuthorizer, nil, mockMonitor, nil)
				denied := caller.UnauthorizedError(t.Context(), false)
				mockAuthorizer.On("RequireAccess", mock.Anything, mock.Anything, mock.Anything).Return(denied).Maybe()
				mockAuthorizer.On("RequireAccess", mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(denied).Maybe()

				testLogger, _ := logger.NewForTest()
				svc := &service{dbClient: &db.Client{Jobs: mockJobs}, logger: testLogger}

				return test.call(auth.WithCaller(t.Context(), caller), svc)
			}

			missingErr := run(false)
			deniedErr := run(true)

			require.Error(t, missingErr)
			require.Error(t, deniedErr)
			assert.Equal(t, errors.ENotFound, errors.ErrorCode(missingErr))
			assert.Equal(t, errors.ErrorCode(deniedErr), errors.ErrorCode(missingErr))
			assert.Equal(t, deniedErr.Error(), missingErr.Error())
		})
	}
}
