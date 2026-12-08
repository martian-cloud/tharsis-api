// Package job package
package job

//go:generate go tool mockery --name Service --inpackage --case underscore

import (
	"context"
	"encoding/json"
	goerrors "errors"
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/aws/smithy-go/ptr"
	goversion "github.com/hashicorp/go-version"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/run/engine"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/run/engine/commands"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/sign"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/events"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/gid"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/logstream"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/metric"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models/types"
	rnr "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/runner"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/pagination"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
	"go.opentelemetry.io/otel/attribute"
)

const (
	// pollInterval is the fallback poll interval used while blocking on a
	// wake-up event (a claimable job appearing, or one of the runner's jobs finishing),
	// in case that event is missed. On each interval the surrounding loop re-queries the
	// authoritative DB state instead of waiting indefinitely.
	pollInterval = 5 * time.Minute
	// maxDispatcherDataBytes caps the total size of a job's opaque dispatcher data (keys + values).
	maxDispatcherDataBytes = 1024
)

// errRunnerJobLimitReached signals the runner is at its concurrent-job limit. It is
// internal control flow: getNextAvailableQueuedJob catches it and waits for one of
// the runner's jobs to finish; it is never returned to the caller.
var errRunnerJobLimitReached = errors.New("runner has reached its concurrent job limit")

// currentProtocolVersion is the parsed semver of the API's job protocol version,
// computed once at package init to avoid re-parsing on every request.
var currentProtocolVersion = goversion.Must(goversion.NewVersion(models.CurrentJobProtocolVersion))

// RunnerAvailabilityStatusType describes a job's runner availability status
type RunnerAvailabilityStatusType string

const (
	// RunnerAvailabilityStatusNoneType indicates no runners are available
	RunnerAvailabilityStatusNoneType RunnerAvailabilityStatusType = "NONE"
	// RunnerAvailabilityStatusInactiveType indicates no active runners are available (but one or more stale ones are)
	RunnerAvailabilityStatusInactiveType RunnerAvailabilityStatusType = "INACTIVE"
	// RunnerAvailabilityStatusAvailableType indicates one or more active runners are available
	RunnerAvailabilityStatusAvailableType RunnerAvailabilityStatusType = "AVAILABLE"
	// RunnerAvailabilityStatusAssignedType indicates the job has been assigned to a runner
	RunnerAvailabilityStatusAssignedType RunnerAvailabilityStatusType = "ASSIGNED"
)

// Prometheus Metrics
var (
	jobPendingDuration = metric.NewHistogram("job_pending_duration", "Amount of time a job spent in pending state.", 1, 2, 10)
	jobsClaimedCount   = metric.NewCounterVec("jobs_claimed_count", "Number of jobs claimed per runner.", []string{"runner_trn"})
	runnerJobsGauge    = metric.NewGaugeVec("runner_jobs_count", "Number of active jobs per runner.", []string{"runner_trn"})
)

// GetJobsInput includes options for getting jobs
type GetJobsInput struct {
	// Sort specifies the field to sort on and direction
	Sort *db.JobSortableField
	// PaginationOptions supports cursor based pagination
	PaginationOptions *pagination.Options
	// Status is the job status to filter on
	Status *models.JobStatus
	// Type is the job type to filter on
	Type *models.JobType
	// WorkspaceID is the workspace ID to filter on
	WorkspaceID *string
	// RunnerID filters the jobs by the specified runner ID
	RunnerID *string
	// RunID filters the jobs by the specified run ID
	RunID *string
	// PolicyCheckID filters the jobs by the specified policy check node ID
	PolicyCheckID *string
}

// ClaimJobResponse is returned when a runner claims a Job
type ClaimJobResponse struct {
	Job   *models.Job
	Token string
}

// ClaimJobsForCleanupInput is the input for claiming final jobs that need their runtime cleaned up.
type ClaimJobsForCleanupInput struct {
	// RunnerID is the runner whose dispatched jobs are being cleaned up.
	RunnerID string
	// Limit bounds how many jobs are returned in one call.
	Limit uint
}

// MarkJobsCleanedUpInput is the input for marking a batch of jobs as cleaned up.
type MarkJobsCleanedUpInput struct {
	// RunnerID is the runner that cleaned up the jobs' runtimes.
	RunnerID string
	// JobIDs are the jobs whose runtimes were torn down.
	JobIDs []string
}

// LogStreamEventSubscriptionOptions includes options for setting up a log event subscription
type LogStreamEventSubscriptionOptions struct {
	LastSeenLogSize *int
	JobID           string
}

// LogEvent represents a run event
type LogEvent struct {
	Action string
	JobID  string
	Size   int
}

// CancellationEvent represents a job cancellation event
type CancellationEvent struct {
	Job models.Job
}

// CancellationSubscriptionsOptions includes options for setting up a cancellation event subscription
type CancellationSubscriptionsOptions struct {
	JobID string
}

// SubscribeToJobsInput is the input for subscribing to jobs
type SubscribeToJobsInput struct {
	WorkspaceID *string
	RunnerID    *string
}

// Event is a job event
type Event struct {
	Job    *models.Job
	Action string
}

// Service implements all job related functionality
type Service interface {
	ClaimJob(ctx context.Context, runnerID string) (*ClaimJobResponse, error)
	JobDispatched(ctx context.Context, jobID string, dispatcherData map[string]string, limits *models.JobResourceUsageLimits) error
	ClaimJobsForCleanup(ctx context.Context, input *ClaimJobsForCleanupInput) ([]models.Job, error)
	MarkJobsCleanedUp(ctx context.Context, input *MarkJobsCleanedUpInput) error
	GetJobByID(ctx context.Context, jobID string) (*models.Job, error)
	GetJobByTRN(ctx context.Context, trn string) (*models.Job, error)
	GetJobsByIDs(ctx context.Context, idList []string) ([]models.Job, error)
	GetJobs(ctx context.Context, input *GetJobsInput) (*db.JobsResult, error)
	GetLatestJobForRun(ctx context.Context, run *models.Run) (*models.Job, error)
	SetJobStatus(ctx context.Context, jobID string, status models.JobStatus, jobProtocolVersion string) (*models.Job, error)
	SaveJobResourceUsage(ctx context.Context, jobID string, metrics *models.JobResourceUsageMetrics) (*models.Job, error)
	SubscribeToCancellationEvent(ctx context.Context, options *CancellationSubscriptionsOptions) (<-chan *CancellationEvent, error)
	WriteLogs(ctx context.Context, jobID string, startOffset int, logs []byte) (int, error)
	ReadLogs(ctx context.Context, jobID string, startOffset int, limit int) (io.ReadCloser, error)
	SubscribeToLogStreamEvents(ctx context.Context, options *LogStreamEventSubscriptionOptions) (<-chan *logstream.LogEvent, error)
	GetLogStreamsByJobIDs(ctx context.Context, idList []string) ([]models.LogStream, error)
	SubscribeToJobs(ctx context.Context, options *SubscribeToJobsInput) (<-chan *Event, error)
	GetRunnerAvailabilityForJob(ctx context.Context, jobID string) (*RunnerAvailabilityStatusType, error)
}

type service struct {
	logger           logger.Logger
	dbClient         *db.Client
	cmdProcessor     engine.CmdProcessor
	cmdFactory       *commands.Factory
	jwtKeyManager    sign.JWTKeyManager
	logStreamManager logstream.Manager
	eventManager     *events.EventManager
}

// NewService creates an instance of Service
func NewService(
	logger logger.Logger,
	dbClient *db.Client,
	cmdProcessor engine.CmdProcessor,
	cmdFactory *commands.Factory,
	jwtKeyManager sign.JWTKeyManager,
	logStreamManager logstream.Manager,
	eventManager *events.EventManager,
) Service {
	return &service{logger, dbClient, cmdProcessor, cmdFactory, jwtKeyManager, logStreamManager, eventManager}
}

func (s *service) GetJobByID(ctx context.Context, jobID string) (*models.Job, error) {
	ctx, span := tracer.Start(ctx, "svc.GetJobByID")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	job, err := s.dbClient.Jobs.GetJobByID(ctx, jobID)
	if err != nil {
		return nil, errors.Wrap(
			err,
			"Failed to get job",
			errors.WithSpan(span),
		)
	}

	if job == nil {
		return nil, errors.New("Job with ID %s not found", jobID, errors.WithErrorCode(errors.ENotFound), errors.WithSpan(span))
	}

	err = caller.RequirePermission(ctx, models.ViewJobPermission, auth.WithJobID(jobID), auth.WithWorkspaceID(job.WorkspaceID))
	if err != nil {
		return nil, err
	}

	return job, nil
}

func (s *service) GetJobByTRN(ctx context.Context, trn string) (*models.Job, error) {
	ctx, span := tracer.Start(ctx, "svc.GetJobByTRN")
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	job, err := s.dbClient.Jobs.GetJobByTRN(ctx, trn)
	if err != nil {
		return nil, errors.Wrap(
			err,
			"Failed to get job",
			errors.WithSpan(span),
		)
	}

	if job == nil {
		return nil, errors.New("Job with TRN %s not found", trn, errors.WithErrorCode(errors.ENotFound), errors.WithSpan(span))
	}

	err = caller.RequirePermission(ctx, models.ViewJobPermission, auth.WithJobID(job.Metadata.ID), auth.WithWorkspaceID(job.WorkspaceID))
	if err != nil {
		return nil, err
	}

	return job, nil
}

func (s *service) GetJobsByIDs(ctx context.Context, idList []string) ([]models.Job, error) {
	ctx, span := tracer.Start(ctx, "svc.GetJobsByIDs")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	resp, err := s.dbClient.Jobs.GetJobs(ctx, &db.GetJobsInput{Filter: &db.JobFilter{JobIDs: idList}})
	if err != nil {
		return nil, errors.Wrap(err, "failed to get jobs", errors.WithSpan(span))
	}

	// Jobs the caller cannot view are left out rather than failing the whole request, so one
	// inaccessible ID in a batch does not hide the rest. Callers that need a specific job treat
	// a missing one as not found.
	jobs := []models.Job{}
	for _, job := range resp.Jobs {
		err = caller.RequirePermission(ctx, models.ViewJobPermission, auth.WithJobID(job.Metadata.ID), auth.WithWorkspaceID(job.WorkspaceID))
		if code := errors.ErrorCode(err); err != nil && code != errors.EForbidden && code != errors.ENotFound {
			return nil, err
		}
		if err == nil {
			jobs = append(jobs, job)
		}
	}

	return jobs, nil
}

func (s *service) GetJobs(ctx context.Context, input *GetJobsInput) (*db.JobsResult, error) {
	ctx, span := tracer.Start(ctx, "svc.GetJobs")
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	if input.WorkspaceID != nil {
		rErr := caller.RequirePermission(ctx, models.ViewWorkspacePermission, auth.WithWorkspaceID(*input.WorkspaceID))
		if rErr != nil {
			return nil, rErr
		}
	} else if input.RunnerID != nil {
		runner, rErr := s.dbClient.Runners.GetRunnerByID(ctx, *input.RunnerID)
		if rErr != nil {
			return nil, rErr
		}
		if runner == nil {
			return nil, errors.New("runner not found with ID: %s", *input.RunnerID, errors.WithErrorCode(errors.ENotFound))
		}
		if rErr = rnr.RequireViewerAccessToRunnerResource(ctx, runner); rErr != nil {
			return nil, rErr
		}
	} else if !caller.IsAdminModeActivated(ctx) {
		return nil, errors.New("only admins with admin mode activated can get all jobs without filters", errors.WithErrorCode(errors.EForbidden))
	}

	dbInput := &db.GetJobsInput{
		Sort:              input.Sort,
		PaginationOptions: input.PaginationOptions,
		Filter: &db.JobFilter{
			JobStatus:     input.Status,
			JobType:       input.Type,
			WorkspaceID:   input.WorkspaceID,
			RunnerID:      input.RunnerID,
			RunID:         input.RunID,
			PolicyCheckID: input.PolicyCheckID,
		},
	}

	jobsResult, err := s.dbClient.Jobs.GetJobs(ctx, dbInput)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get jobs", errors.WithSpan(span))
	}

	return jobsResult, nil
}

func (s *service) GetLatestJobForRun(ctx context.Context, run *models.Run) (*models.Job, error) {
	ctx, span := tracer.Start(ctx, "svc.GetLatestJobForRun")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	sortBy := db.JobSortableFieldUpdatedAtDesc
	jobsResult, err := s.dbClient.Jobs.GetJobs(ctx, &db.GetJobsInput{
		Sort: &sortBy,
		Filter: &db.JobFilter{
			RunID: &run.Metadata.ID,
		},
	})
	if err != nil {
		return nil, errors.Wrap(err, "failed to get jobs", errors.WithSpan(span))
	}

	if len(jobsResult.Jobs) == 0 {
		return nil, nil
	}

	err = caller.RequirePermission(ctx, models.ViewJobPermission, auth.WithJobID(jobsResult.Jobs[0].Metadata.ID), auth.WithWorkspaceID(run.WorkspaceID))
	if err != nil {
		return nil, err
	}

	return &jobsResult.Jobs[0], nil
}

func (s *service) SetJobStatus(ctx context.Context, jobID string, status models.JobStatus, jobProtocolVersion string) (*models.Job, error) {
	ctx, span := tracer.Start(ctx, "svc.SetJobStatus")
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	job, err := s.dbClient.Jobs.GetJobByID(ctx, jobID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get job", errors.WithSpan(span))
	}

	if job == nil {
		return nil, errors.New("job with ID %s not found", jobID, errors.WithErrorCode(errors.ENotFound))
	}

	err = caller.RequirePermission(ctx, models.UpdateJobPermission, auth.WithJobID(jobID), auth.WithWorkspaceID(job.WorkspaceID))
	if err != nil {
		return nil, err
	}

	// Check if job status already equals the desired status
	if job.GetStatus() == status {
		return job, nil
	}

	oldStatus := job.GetStatus()

	// Persist the job status change, complete the log stream when the job reaches a
	// final state, and sync the run node together. The command processor owns the
	// transaction, so these commit atomically and its post-commit handlers (failure
	// email, run metrics) only fire after a durable commit. The hook re-reads the
	// job inside the transaction so it stays correct if the command is retried on an
	// optimistic-lock conflict (e.g. a concurrent cancellation advancing the job row).
	var updatedJob *models.Job
	cmd := s.cmdFactory.NewSyncJobStatus(job.RunID, job.Type, jobID, job.OPAData, status, func(txCtx context.Context) error {
		current, err := s.dbClient.Jobs.GetJobByID(txCtx, jobID)
		if err != nil {
			return err
		}
		if current == nil {
			return errors.New("job with ID %s not found", jobID, errors.WithErrorCode(errors.ENotFound))
		}

		if err := current.SetStatus(status); err != nil {
			return errors.Wrap(err, "cannot set job status", errors.WithErrorCode(errors.EConflict), errors.WithSpan(span))
		}

		now := time.Now().UTC()
		switch status {
		case models.JobRunning:
			current.Timestamps.RunningTimestamp = &now
		case models.JobFinished, models.JobFailed, models.JobCanceled:
			current.Timestamps.FinishedTimestamp = &now
		}

		current.OutdatedJobProtocolVersion = isProtocolVersionOutdated(jobProtocolVersion)

		updatedJob, err = s.dbClient.Jobs.UpdateJob(txCtx, current)
		if err != nil {
			return err
		}

		// If job is completed, mark log stream as completed
		if current.GetStatus().IsFinal() {
			logStream, err := s.dbClient.LogStreams.GetLogStreamByJobID(txCtx, current.Metadata.ID)
			if err != nil {
				return err
			}
			if logStream != nil {
				logStream.Completed = true
				if _, err = s.dbClient.LogStreams.UpdateLogStream(txCtx, logStream); err != nil {
					return err
				}
			}
		}

		return nil
	})

	if err := s.cmdProcessor.ProcessCommand(ctx, cmd); err != nil {
		return nil, errors.Wrap(err, "failed to sync job status to run", errors.WithSpan(span))
	}

	// A successful ProcessCommand always ran the PersistJob hook (which sets
	// updatedJob); guard defensively so a future change that returns nil without
	// running the hook can't panic here.
	if updatedJob == nil {
		return nil, errors.New("job status update did not persist the job")
	}

	// Record the pending-state duration only after the transition has durably
	// committed (and using the committed timestamps, so an OLE retry can't double-count).
	if status == models.JobRunning &&
		updatedJob.Timestamps.PendingTimestamp != nil &&
		updatedJob.Timestamps.RunningTimestamp != nil &&
		updatedJob.RunnerPath != nil {
		jobPendingDuration.Observe(updatedJob.Timestamps.RunningTimestamp.Sub(*updatedJob.Timestamps.PendingTimestamp).Seconds())
	}

	s.logger.WithContextFields(ctx).Infow("Updated a job.",
		"workspaceID", job.WorkspaceID,
		"oldJobStatus", oldStatus,
		"newJobStatus", updatedJob.GetStatus(),
		"jobID", updatedJob.Metadata.ID,
	)

	if status.IsFinal() {
		if jobTRN, trnErr := trn.TypeJob.Parse(updatedJob.Metadata.TRN); trnErr == nil {
			fields := []any{
				"jobID", updatedJob.Metadata.ID,
				"runID", updatedJob.RunID,
				"workspacePath", jobTRN.ParentPath(),
				"runnerPath", updatedJob.RunnerPath,
				"status", string(status),
			}

			if updatedJob.ResourceUsageMetrics != nil {
				fields = append(fields, "resourceUsageMetrics", updatedJob.ResourceUsageMetrics)
			}

			if updatedJob.ResourceUsageLimits != nil {
				fields = append(fields, "resourceUsageLimits", updatedJob.ResourceUsageLimits)
			}

			s.logger.WithContextFields(ctx).Infow("job completed", fields...)
		}
	}

	return updatedJob, nil
}

func (s *service) SaveJobResourceUsage(ctx context.Context, jobID string, metrics *models.JobResourceUsageMetrics) (*models.Job, error) {
	ctx, span := tracer.Start(ctx, "svc.SaveJobResourceUsage")
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	job, err := s.dbClient.Jobs.GetJobByID(ctx, jobID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get job", errors.WithSpan(span))
	}

	if job == nil {
		return nil, errors.New("job with ID %s not found", jobID, errors.WithErrorCode(errors.ENotFound))
	}

	err = caller.RequirePermission(ctx, models.UpdateJobPermission, auth.WithJobID(jobID), auth.WithWorkspaceID(job.WorkspaceID))
	if err != nil {
		return nil, err
	}

	job.ResourceUsageMetrics = metrics

	updatedJob, err := s.dbClient.Jobs.UpdateJob(ctx, job)
	if err != nil {
		return nil, errors.Wrap(err, "failed to update job", errors.WithSpan(span))
	}

	return updatedJob, nil
}

func (s *service) SubscribeToJobs(ctx context.Context, options *SubscribeToJobsInput) (<-chan *Event, error) {
	ctx, span := tracer.Start(ctx, "svc.SubscribeToJobs")
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	if options.WorkspaceID != nil {
		err := caller.RequirePermission(ctx, models.ViewWorkspacePermission, auth.WithWorkspaceID(*options.WorkspaceID))
		if err != nil {
			return nil, err
		}
	} else if options.RunnerID != nil {
		runner, rErr := s.dbClient.Runners.GetRunnerByID(ctx, *options.RunnerID)
		if rErr != nil {
			return nil, rErr
		}
		if runner == nil {
			return nil, errors.New("runner not found with ID: %s", *options.RunnerID, errors.WithErrorCode(errors.ENotFound))
		}
		if rErr = rnr.RequireViewerAccessToRunnerResource(ctx, runner); rErr != nil {
			return nil, rErr
		}
	} else if !caller.IsAdminModeActivated(ctx) {
		return nil, errors.New("only admins with admin mode activated can perform this operation", errors.WithErrorCode(errors.EForbidden))
	}

	subscription := events.Subscription{
		Type: events.JobSubscription,
		Actions: []events.SubscriptionAction{
			events.CreateAction,
			events.UpdateAction,
		},
	}

	subscriber := s.eventManager.Subscribe([]events.Subscription{subscription})

	outgoing := make(chan *Event)
	go func() {
		// Defer close of outgoing channel
		defer close(outgoing)
		defer s.eventManager.Unsubscribe(subscriber)

		// Wait for job updates
		for {
			event, err := subscriber.GetEvent(ctx)
			if err != nil {
				if errors.FilterContextError(err) != nil {
					s.logger.WithContextFields(ctx).Errorf("error occurred while waiting for job events: %v", err)
				}
				return
			}

			eventData, err := event.ToJobEventData()
			if err != nil {
				s.logger.WithContextFields(ctx).Errorf("failed to get job event data in job subscription: %v", err)
				continue
			}

			// Check if this event is for the runner we're interested in
			if options.RunnerID != nil && (eventData.RunnerID == nil || *eventData.RunnerID != *options.RunnerID) {
				continue
			}

			// Check if this event is for the workspace we're interested in
			if options.WorkspaceID != nil && eventData.WorkspaceID != *options.WorkspaceID {
				continue
			}

			job, err := s.dbClient.Jobs.GetJobByID(ctx, event.ID)
			if err != nil {
				if errors.FilterContextError(err) != nil {
					s.logger.WithContextFields(ctx).Errorf("error querying for job in subscription goroutine: %v", err)
				}
				continue
			}
			if job == nil {
				s.logger.WithContextFields(ctx).Errorf("received event for job that does not exist %s", event.ID)
				continue
			}

			select {
			case <-ctx.Done():
				return
			case outgoing <- &Event{Job: job, Action: event.Action}:
			}
		}
	}()

	return outgoing, nil
}

func (s *service) SubscribeToCancellationEvent(ctx context.Context, options *CancellationSubscriptionsOptions) (<-chan *CancellationEvent, error) {
	outerCtx := ctx // for goroutine
	ctx, span := tracer.Start(ctx, "svc.SubscribeToCancellationEvent")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	jobID := options.JobID

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	job, err := s.GetJobByID(ctx, jobID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get job", errors.WithSpan(span))
	}

	err = caller.RequirePermission(ctx, models.ViewJobPermission, auth.WithJobID(job.Metadata.ID), auth.WithWorkspaceID(job.WorkspaceID))
	if err != nil {
		return nil, err
	}

	subscription := events.Subscription{
		Type:    events.JobSubscription,
		ID:      jobID,
		Actions: []events.SubscriptionAction{events.UpdateAction},
	}
	subscriber := s.eventManager.Subscribe([]events.Subscription{subscription})

	outgoing := make(chan *CancellationEvent)

	go func() {
		defer close(outgoing)
		defer s.eventManager.Unsubscribe(subscriber)

		// Because this goroutine will survive after the parent function returns,
		// this span is not nested inside that for the parent function.
		innerCtx, innerSpan := tracer.Start(outerCtx, "svc.SubscribeToCancellationEvent.goroutine")
		defer innerSpan.End()

		// Query for the job after the subscription is setup to ensure no events are missed
		job, err := s.GetJobByID(innerCtx, jobID)
		if err != nil {
			s.logger.WithContextFields(innerCtx).Errorf("%v", errors.Wrap(err, "Error occurred while checking for job cancellation", errors.WithSpan(innerSpan)))
			return
		}

		if job.GetStatus() == models.JobCanceling || job.GetStatus() == models.JobCanceled {
			select {
			case <-innerCtx.Done():
				return
			case outgoing <- &CancellationEvent{Job: *job}:
			}

			// A canceled job is final, so no further cancellation event can follow. A canceling job can
			// still be force canceled, so keep the stream open for subscribers that want to see it.
			if job.GetStatus() == models.JobCanceled {
				return
			}
		}

		// Wait for cancellation event updates
		for {
			event, err := subscriber.GetEvent(innerCtx)
			if err != nil {
				if errors.FilterContextError(err) != nil {
					s.logger.WithContextFields(innerCtx).Errorf("%v", errors.Wrap(err, "Error occurred while waiting for job cancellation events", errors.WithSpan(innerSpan)))
				}
				return
			}

			eventData, err := event.ToJobEventData()
			if err != nil {
				s.logger.WithContextFields(innerCtx).Errorf("failed to get job event data in job event subscription: %v", err)
				continue
			}

			if eventData.Status != string(models.JobCanceling) && eventData.Status != string(models.JobCanceled) {
				continue
			}

			job, err := s.GetJobByID(innerCtx, event.ID)
			if err != nil {
				if errors.IsContextCanceledError(err) || errors.IsDeadlineExceededError(err) {
					return
				}
				s.logger.WithContextFields(innerCtx).Errorf("%v", errors.Wrap(err,
					"Error occurred while querying for job associated with cancellation event %s", event.ID, errors.WithSpan(innerSpan)))
				return
			}

			if job == nil {
				s.logger.WithContextFields(innerCtx).Errorf("%v", errors.New("Job not found for event with ID %s", event.ID, errors.WithSpan(innerSpan)))
				continue
			}

			select {
			case <-innerCtx.Done():
				return
			case outgoing <- &CancellationEvent{Job: *job}:
			}

			// A canceled job is final, so this was the last cancellation event.
			if job.GetStatus() == models.JobCanceled {
				return
			}
		}
	}()

	return outgoing, nil
}

func (s *service) ClaimJob(ctx context.Context, runnerID string) (*ClaimJobResponse, error) {
	ctx, span := tracer.Start(ctx, "svc.ClaimJob")
	// TODO: Consider setting trace/span attributes for the input.
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	runner, err := s.dbClient.Runners.GetRunnerByID(ctx, runnerID)
	if err != nil {
		return nil, err
	}

	if runner == nil {
		return nil, errors.New("runner with id %s not found", errors.WithErrorCode(errors.ENotFound))
	}

	err = caller.RequirePermission(ctx, models.ClaimJobPermission, auth.WithRunnerID(runner.Metadata.ID))
	if err != nil {
		return nil, err
	}

	for {
		job, err := s.getNextAvailableQueuedJob(ctx, runner)
		if err != nil {
			return nil, errors.Wrap(err, "failed to get next available queued job", errors.WithSpan(span))
		}

		// Attempt to claim job
		now := time.Now().UTC()
		job.Timestamps.PendingTimestamp = &now
		if err := job.SetStatus(models.JobPending); err != nil {
			return nil, errors.Wrap(err, "failed to set job status to pending", errors.WithSpan(span))
		}
		job.RunnerID = &runner.Metadata.ID
		job.RunnerPath = ptr.String(runner.GetResourcePath())

		job, err = s.updateClaimedJob(ctx, job, runner)
		if err != nil {
			if goerrors.Is(err, db.ErrOptimisticLockError) {
				continue
			}
			return nil, errors.Wrap(err, "failed to update job", errors.WithSpan(span))
		}

		if job != nil {
			maxJobDuration := time.Duration(job.MaxJobDuration) * time.Minute
			expiration := time.Now().Add(maxJobDuration + time.Hour)
			token, err := s.jwtKeyManager.GenerateToken(ctx, &sign.TokenInput{
				// Expiration is job timeout plus 1 hour to give the job time to gracefully exit
				Expiration: &expiration,
				Subject:    fmt.Sprintf("job-%s", job.Metadata.ID),
				Claims: map[string]string{
					"job_id":       job.GetGlobalID(),
					"job_trn":      job.Metadata.TRN,
					"run_id":       gid.ToGlobalID(types.RunModelType, job.RunID),
					"workspace_id": gid.ToGlobalID(types.WorkspaceModelType, job.WorkspaceID),
					"type":         auth.JobTokenType,
				},
			})
			if err != nil {
				return nil, errors.Wrap(err, "failed to generate token", errors.WithSpan(span))
			}

			jobsClaimedCount.WithLabelValues(runner.Metadata.TRN).Inc()

			return &ClaimJobResponse{Job: job, Token: string(token)}, nil
		}
	}
}

// updateClaimedJob saves runner's claim on job and records the job.claim audit event in one transaction. It
// returns UpdateJob's error unwrapped, so the caller can retry an optimistic lock error with the next job.
func (s *service) updateClaimedJob(ctx context.Context, job *models.Job, runner *models.Runner) (*models.Job, error) {
	txContext, err := s.dbClient.Transactions.BeginTx(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin DB transaction")
	}

	defer func() {
		if txErr := s.dbClient.Transactions.RollbackTx(txContext); txErr != nil {
			s.logger.WithContextFields(ctx).Errorf("failed to rollback tx for ClaimJob: %v", txErr)
		}
	}()

	updatedJob, err := s.dbClient.Jobs.UpdateJob(txContext, job)
	if err != nil || updatedJob == nil {
		return nil, err
	}

	// A job's TRN is under its workspace's path, which saves a workspace lookup on every claim.
	jobTRN, err := trn.TypeJob.Parse(updatedJob.Metadata.TRN)
	if err != nil {
		return nil, errors.Wrap(err, "failed to parse job TRN")
	}

	if err = audit.CreateAuditEvent(txContext, s.dbClient, audit.JobClaim(updatedJob, runner, jobTRN.ParentPath())); err != nil {
		return nil, errors.Wrap(err, "failed to create audit event")
	}

	if err = s.dbClient.Transactions.CommitTx(txContext); err != nil {
		return nil, errors.Wrap(err, "failed to commit DB transaction")
	}

	return updatedJob, nil
}

// JobDispatched records that a runner dispatched a job, storing the opaque dispatcher data and the
// resource limits the job runs under. It is called under the runner's service account token, so it
// authorizes via runner access to the job's owning runner rather than a workspace-scoped permission.
func (s *service) JobDispatched(ctx context.Context, jobID string, dispatcherData map[string]string, limits *models.JobResourceUsageLimits) error {
	ctx, span := tracer.Start(ctx, "svc.JobDispatched")
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return err
	}

	// Reject oversized dispatcher data so a plugin can't bloat the job row.
	var dispatcherDataBytes int
	for k, v := range dispatcherData {
		dispatcherDataBytes += len(k) + len(v)
	}

	if dispatcherDataBytes > maxDispatcherDataBytes {
		return errors.New("dispatcher data exceeds the %d byte limit", maxDispatcherDataBytes, errors.WithErrorCode(errors.EInvalid), errors.WithSpan(span))
	}

	job, err := s.dbClient.Jobs.GetJobByID(ctx, jobID)
	if err != nil {
		return errors.Wrap(err, "failed to get job", errors.WithSpan(span))
	}

	if job == nil {
		return errors.New("job with ID %s not found", jobID, errors.WithErrorCode(errors.ENotFound), errors.WithSpan(span))
	}

	if job.RunnerID == nil {
		return errors.New("job with ID %s has no assigned runner", jobID, errors.WithErrorCode(errors.EInvalid), errors.WithSpan(span))
	}

	// A runner may only report dispatch for a job dispatched by a runner its service account is
	// assigned to; ClaimJobPermission routes to the runner-access check for a runner caller.
	if err = caller.RequirePermission(ctx, models.ClaimJobPermission, auth.WithRunnerID(*job.RunnerID)); err != nil {
		return err
	}

	job.DispatcherData = dispatcherData
	job.ResourceUsageLimits = limits

	if _, err = s.dbClient.Jobs.UpdateJob(ctx, job); err != nil {
		return errors.Wrap(err, "failed to update job", errors.WithSpan(span))
	}

	return nil
}

// ClaimJobsForCleanup leases final, dispatched jobs whose runtimes still need tearing down, scoped to
// the given runner. A runner may only claim cleanup for a runner its service account is assigned to.
func (s *service) ClaimJobsForCleanup(ctx context.Context, input *ClaimJobsForCleanupInput) ([]models.Job, error) {
	ctx, span := tracer.Start(ctx, "svc.ClaimJobsForCleanup")
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	runner, err := s.dbClient.Runners.GetRunnerByID(ctx, input.RunnerID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get runner", errors.WithSpan(span))
	}

	if runner == nil {
		return nil, errors.New("runner with id %s not found", input.RunnerID, errors.WithErrorCode(errors.ENotFound), errors.WithSpan(span))
	}

	// Reuse the claim permission: a runner caller passes only when its service account is assigned to
	// the runner. The DB query is additionally scoped to runner_id so a caller can never reap another
	// runner's jobs even if it holds the permission more broadly.
	if err = caller.RequirePermission(ctx, models.ClaimJobPermission, auth.WithRunnerID(runner.Metadata.ID)); err != nil {
		return nil, err
	}

	jobs, err := s.dbClient.Jobs.ClaimJobsForCleanup(ctx, &db.ClaimJobsForCleanupInput{
		RunnerID: runner.Metadata.ID,
		Limit:    input.Limit,
	})
	if err != nil {
		return nil, errors.Wrap(err, "failed to claim jobs for cleanup", errors.WithSpan(span))
	}

	return jobs, nil
}

// MarkJobsCleanedUp records that a runner tore down the runtimes of a batch of jobs, so the cleanup
// poller stops returning them. It authorizes via runner access, matching ClaimJobsForCleanup.
func (s *service) MarkJobsCleanedUp(ctx context.Context, input *MarkJobsCleanedUpInput) error {
	ctx, span := tracer.Start(ctx, "svc.MarkJobsCleanedUp")
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return err
	}

	if len(input.JobIDs) == 0 {
		return nil
	}

	runner, err := s.dbClient.Runners.GetRunnerByID(ctx, input.RunnerID)
	if err != nil {
		return errors.Wrap(err, "failed to get runner", errors.WithSpan(span))
	}

	if runner == nil {
		return errors.New("runner with id %s not found", input.RunnerID, errors.WithErrorCode(errors.ENotFound), errors.WithSpan(span))
	}

	// A runner may only mark jobs for a runner its service account is assigned to; the DB update is
	// additionally scoped to the runner so a caller can't complete jobs it doesn't own.
	if err = caller.RequirePermission(ctx, models.ClaimJobPermission, auth.WithRunnerID(runner.Metadata.ID)); err != nil {
		return err
	}

	if err = s.dbClient.Jobs.MarkJobsCleanedUp(ctx, runner.Metadata.ID, input.JobIDs); err != nil {
		return errors.Wrap(err, "failed to mark jobs cleaned up", errors.WithSpan(span))
	}

	return nil
}

func (s *service) SubscribeToLogStreamEvents(ctx context.Context, options *LogStreamEventSubscriptionOptions) (<-chan *logstream.LogEvent, error) {
	ctx, span := tracer.Start(ctx, "svc.SubscribeToLogStreamEvents")
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	job, err := s.getJobByID(ctx, options.JobID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get job by ID", errors.WithSpan(span))
	}

	err = caller.RequirePermission(ctx, models.ViewJobPermission, auth.WithJobID(job.Metadata.ID),
		auth.WithWorkspaceID(job.WorkspaceID))
	if err != nil {
		return nil, err
	}

	logStream, err := s.dbClient.LogStreams.GetLogStreamByJobID(ctx, job.Metadata.ID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get log stream by job ID", errors.WithSpan(span))
	}

	if logStream == nil {
		return nil, fmt.Errorf("log stream not found for job %s", job.Metadata.ID)
	}

	return s.logStreamManager.Subscribe(ctx, &logstream.SubscriptionOptions{
		LastSeenLogSize: options.LastSeenLogSize,
		LogStreamID:     logStream.Metadata.ID,
	})
}

func (s *service) WriteLogs(ctx context.Context, jobID string, startOffset int, logs []byte) (int, error) {
	ctx, span := tracer.Start(ctx, "svc.WriteLogs")
	span.SetAttributes(attribute.String("job_id", jobID))
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return 0, err
	}

	job, err := s.getJobByID(ctx, jobID)
	if err != nil {
		return 0, errors.Wrap(err, "failed to get job by ID", errors.WithSpan(span))
	}

	err = caller.RequirePermission(ctx, models.UpdateJobPermission, auth.WithJobID(jobID),
		auth.WithWorkspaceID(job.WorkspaceID))
	if err != nil {
		return 0, err
	}

	stream, err := s.dbClient.LogStreams.GetLogStreamByJobID(ctx, jobID)
	if err != nil {
		return 0, err
	}

	if stream == nil {
		return 0, errors.New("log stream not found for job %s", jobID)
	}

	// Write logs to store
	updatedStream, err := s.logStreamManager.WriteLogs(ctx, stream, startOffset, logs)
	if err != nil {
		return 0, err
	}

	s.logger.WithContextFields(ctx).Debugw("Wrote job logs.",
		"jobID", jobID,
		"startOffset", startOffset,
		"size", updatedStream.Size,
	)
	return updatedStream.Size, nil
}

func (s *service) ReadLogs(ctx context.Context, jobID string, startOffset int, limit int) (io.ReadCloser, error) {
	ctx, span := tracer.Start(ctx, "svc.ReadLogs")
	span.SetAttributes(attribute.String("job_id", jobID))
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	job, err := s.getJobByID(ctx, jobID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get job by ID", errors.WithSpan(span))
	}

	err = caller.RequirePermission(ctx, models.ViewJobPermission, auth.WithJobID(jobID),
		auth.WithWorkspaceID(job.WorkspaceID))
	if err != nil {
		return nil, err
	}

	// Find log stream associated with job
	stream, err := s.dbClient.LogStreams.GetLogStreamByJobID(ctx, jobID)
	if err != nil {
		return nil, err
	}
	if stream == nil {
		return nil, errors.New("log stream not found %s", jobID)
	}

	return s.logStreamManager.ReadLogs(ctx, stream, startOffset, limit)
}

// GetRunnerAvailabilityForJob returns a job's runner status, whether there exists a runner with an active session,
// a runner with a stale session, or no runner that could claim the job.
func (s *service) GetRunnerAvailabilityForJob(ctx context.Context, jobID string) (*RunnerAvailabilityStatusType, error) {
	ctx, span := tracer.Start(ctx, "svc.GetRunnerAvailabilityForJob")
	defer span.End()
	runnerAvailability := RunnerAvailabilityStatusInactiveType

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	job, err := s.dbClient.Jobs.GetJobByID(ctx, jobID)
	if err != nil {
		return nil, errors.Wrap(
			err,
			"Failed to get job",
			errors.WithSpan(span),
		)
	}

	if job == nil {
		return nil, errors.New("Job with ID %s not found", jobID,
			errors.WithErrorCode(errors.ENotFound), errors.WithSpan(span))
	}

	err = caller.RequirePermission(ctx, models.ViewJobPermission, auth.WithJobID(jobID), auth.WithWorkspaceID(job.WorkspaceID))
	if err != nil {
		return nil, err
	}

	if job.RunnerID != nil {
		runnerAvailability = RunnerAvailabilityStatusAssignedType
		return &runnerAvailability, nil
	}

	runners, err := s.getRunnersForWorkspace(ctx, job.WorkspaceID, job.Tags)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get runners", errors.WithSpan(span))
	}

	if len(runners) == 0 {
		runnerAvailability = RunnerAvailabilityStatusNoneType
		return &runnerAvailability, nil
	}

	for _, runner := range runners {
		runnerSession, err := s.getRunnerSession(ctx, runner.Metadata.ID)
		if err != nil {
			return nil, errors.Wrap(err, "failed to get runner sessions", errors.WithSpan(span))
		}

		if runnerSession != nil {
			if runnerSession.Active() {
				// Any active runner means we should return available.
				runnerAvailability = RunnerAvailabilityStatusAvailableType
				return &runnerAvailability, nil
			}
		}
	}

	// If we get to this point, there was at least one runner but no runner was active.
	return &runnerAvailability, nil
}

func (s *service) getRunnerSession(ctx context.Context, runnerID string) (*models.RunnerSession, error) {
	// Get the most recently contacted session first.
	toSort := db.RunnerSessionSortableFieldLastContactedAtDesc

	sessionsResult, err := s.dbClient.RunnerSessions.GetRunnerSessions(ctx, &db.GetRunnerSessionsInput{
		Sort: &toSort,
		PaginationOptions: &pagination.Options{
			First: ptr.Int32(1),
		},
		Filter: &db.RunnerSessionFilter{
			RunnerID: &runnerID,
		},
	})
	if err != nil {
		return nil, errors.Wrap(err, "failed to get runner sessions")
	}

	var foundSession *models.RunnerSession
	if len(sessionsResult.RunnerSessions) > 0 {
		foundSession = &sessionsResult.RunnerSessions[0]
	}

	return foundSession, nil
}

// getRunnersForWorkspace returns a list of shared and group runners that could possibly claim a job in the workspace
// The caller should wrap any errors with the span.
func (s *service) getRunnersForWorkspace(ctx context.Context,
	workspaceID string, jobTags []string) ([]models.Runner, error) {

	workspace, err := s.dbClient.Workspaces.GetWorkspaceByID(ctx, workspaceID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get workspace by ID")
	}

	if workspace == nil {
		return nil, errors.New("workspace not found", errors.WithErrorCode(errors.ENotFound))
	}

	tagFilter := &db.RunnerTagFilter{
		TagSubset: jobTags,
	}
	if len(jobTags) == 0 {
		tagFilter.RunUntaggedJobs = ptr.Bool(true)
	}

	sharedRunnerType := models.SharedRunnerType
	sharedRunners, err := s.dbClient.Runners.GetRunners(ctx, &db.GetRunnersInput{
		Filter: &db.RunnerFilter{
			RunnerType: &sharedRunnerType,
			Enabled:    ptr.Bool(true),
			TagFilter:  tagFilter,
		},
	})
	if err != nil {
		return nil, errors.Wrap(err, "failed to get runners")
	}

	groupRunnerType := models.GroupRunnerType
	groupRunners, err := s.dbClient.Runners.GetRunners(ctx, &db.GetRunnersInput{
		Filter: &db.RunnerFilter{
			RunnerType:     &groupRunnerType,
			NamespacePaths: workspace.ExpandPath(),
			Enabled:        ptr.Bool(true),
			TagFilter:      tagFilter,
		},
	})
	if err != nil {
		return nil, errors.Wrap(err, "failed to get runners")
	}

	return append(sharedRunners.Runners, groupRunners.Runners...), nil
}

// getJobByID returns a non-nil job.
func (s *service) getJobByID(ctx context.Context, jobID string) (*models.Job, error) {

	job, err := s.dbClient.Jobs.GetJobByID(ctx, jobID)
	if err != nil {
		return nil, errors.Wrap(
			err,
			"Failed to get job",
			errors.WithErrorCode(errors.EInternal),
		)
	}

	if job == nil {
		return nil, errors.New("Job with ID %s not found", jobID, errors.WithErrorCode(errors.ENotFound))
	}

	return job, nil
}

func (s *service) GetLogStreamsByJobIDs(ctx context.Context, idList []string) ([]models.LogStream, error) {
	ctx, span := tracer.Start(ctx, "svc.GetLogStreamsByJobIDs")
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	resp, err := s.dbClient.Jobs.GetJobs(ctx, &db.GetJobsInput{Filter: &db.JobFilter{JobIDs: idList}})
	if err != nil {
		return nil, errors.Wrap(err, "failed to get jobs", errors.WithSpan(span))
	}

	// Verify user has access to all returned jobs
	for _, job := range resp.Jobs {
		err = caller.RequirePermission(ctx, models.ViewJobPermission, auth.WithJobID(job.Metadata.ID),
			auth.WithWorkspaceID(job.WorkspaceID))
		if err != nil {
			return nil, err
		}
	}

	if len(resp.Jobs) > 0 {
		result, err := s.dbClient.LogStreams.GetLogStreams(ctx, &db.GetLogStreamsInput{
			Filter: &db.LogStreamFilter{
				JobIDs: idList,
			},
		})
		if err != nil {
			return nil, err
		}

		return result.LogStreams, nil
	}

	return []models.LogStream{}, nil
}

func (s *service) getNextAvailableQueuedJob(ctx context.Context, runner *models.Runner) (*models.Job, error) {
	runnerID := runner.Metadata.ID

	// Wake on job-create events for unassigned, queued jobs this runner could claim
	// (filtered by tags and namespace from the event payload, so ineligible creations
	// never trigger a query) and on this runner's own events, since a tag change alters
	// which jobs it can claim. Either way the loop re-queries getNextAvailableJob, which
	// is authoritative (it re-reads the runner and applies the tag/namespace filter).
	subscriber := s.eventManager.Subscribe([]events.Subscription{
		{
			Type:    events.JobSubscription,
			Actions: []events.SubscriptionAction{events.CreateAction},
			Filter:  s.claimableJobEventFilter(runner),
		},
		{
			Type: events.RunnerSubscription,
			ID:   runnerID,
		},
	})
	defer s.eventManager.Unsubscribe(subscriber)

	for {
		job, err := s.getNextAvailableJob(ctx, runnerID)
		switch {
		case goerrors.Is(err, errRunnerJobLimitReached):
			// At capacity: wait for one of the runner's jobs to finish, then re-query.
			if err := s.waitForRunnerJobSlot(ctx, runnerID); err != nil {
				return nil, err
			}
		case err != nil:
			return nil, err
		case job != nil:
			return job, nil
		default:
			// No claimable job right now: wait for a job-create or runner event,
			// falling back to a poll if no event arrives within the interval (in case
			// an event was missed), then re-query getNextAvailableJob.
			waitCtx, cancel := context.WithTimeout(ctx, pollInterval)
			_, err := subscriber.GetEvent(waitCtx)
			cancel()

			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if err != nil && !errors.IsDeadlineExceededError(err) {
				return nil, err
			}
		}
	}
}

// waitForRunnerJobSlot blocks until the runner drops below its concurrent-job
// limit. It is driven by update events for the runner's own finishing jobs and by
// the runner's own events (since its job limit may change), with a polling safety
// net in case an event is missed.
func (s *service) waitForRunnerJobSlot(ctx context.Context, runnerID string) error {
	subscriber := s.eventManager.Subscribe([]events.Subscription{
		{
			Type:    events.JobSubscription,
			Actions: []events.SubscriptionAction{events.UpdateAction},
			Filter:  runnerJobFinishedFilter(runnerID),
		},
		{
			Type: events.RunnerSubscription,
			ID:   runnerID,
		},
	})
	defer s.eventManager.Unsubscribe(subscriber)

	for {
		// Re-read the runner each time since its job limit may have changed.
		runner, err := s.dbClient.Runners.GetRunnerByID(ctx, runnerID)
		if err != nil {
			return err
		}
		if runner == nil {
			// Let getNextAvailableJob report the deleted runner.
			return nil
		}

		below, err := s.isRunnerBelowJobsLimit(ctx, runner)
		if err != nil {
			return err
		}
		if below {
			return nil
		}

		// Wait for one of the runner's jobs to finish, falling back to a poll if no
		// event arrives within the interval.
		waitCtx, cancel := context.WithTimeout(ctx, pollInterval)
		_, err = subscriber.GetEvent(waitCtx)
		cancel()

		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil && !errors.IsDeadlineExceededError(err) {
			return err
		}
	}
}

// claimableJobEventFilter returns an event filter that passes only job-create events
// the given runner could plausibly claim, evaluated entirely from the event payload so
// that obviously-ineligible job creations never wake the claim loop. A job qualifies
// when it is unassigned, queued, and its tags are compatible with the runner. Namespace
// scoping (a group runner only claiming jobs in its subtree) is left to the
// authoritative getNextAvailableJob query, which already filters by namespace path; a
// group runner woken by a tag-compatible job outside its subtree simply gets nil back
// and waits again.
//
// The runner's tags are captured when the subscription is created; a later change is not
// reflected here. That is safe because the claim loop re-reads the runner authoritatively
// on each getNextAvailableJob call and wakes on the runner's own events, with a poll
// fallback — so at worst a job made newly eligible by a runner change is picked up one
// poll interval late rather than missed.
func (s *service) claimableJobEventFilter(runner *models.Runner) func(json.RawMessage) bool {
	return func(data json.RawMessage) bool {
		var d db.JobEventData
		if err := json.Unmarshal(data, &d); err != nil {
			return false
		}

		// Only unassigned, queued jobs are claimable.
		if d.RunnerID != nil || d.Status != string(models.JobQueued) {
			return false
		}

		// Tag eligibility mirrors getNextAvailableJob's tag-superset filter.
		return runnerCanRunJobTags(runner, d.Tags)
	}
}

// runnerCanRunJobTags reports whether the runner is allowed to run a job with the given
// tags, mirroring getNextAvailableJob's tag-superset filter: a job is eligible only if
// its tags are a subset of the runner's tags, and untagged jobs only when the runner is
// configured to run them.
func runnerCanRunJobTags(runner *models.Runner, jobTags []string) bool {
	if len(jobTags) == 0 {
		return runner.RunUntaggedJobs
	}
	for _, tag := range jobTags {
		if !slices.Contains(runner.Tags, tag) {
			return false
		}
	}
	return true
}

// runnerJobFinishedFilter returns an event filter that passes only job-update
// events for the given runner whose job has reached a final state (which frees a
// concurrency slot).
func runnerJobFinishedFilter(runnerID string) func(data json.RawMessage) bool {
	return func(data json.RawMessage) bool {
		var d struct {
			RunnerID *string `json:"runner_id"`
			Status   string  `json:"status"`
		}
		if err := json.Unmarshal(data, &d); err != nil {
			return false
		}
		return d.RunnerID != nil && *d.RunnerID == runnerID && models.JobStatus(d.Status).IsFinal()
	}
}

// isRunnerBelowJobsLimit determines if runner is full. A job limit of 0 means the runner has no limit.
func (s *service) isRunnerBelowJobsLimit(ctx context.Context, runner *models.Runner) (bool, error) {
	// The job count is still queried for runners with no limit so the jobs gauge stays accurate.
	runnerJobsCount, err := s.dbClient.Jobs.GetJobCountForRunner(ctx, runner.Metadata.ID)
	if err != nil {
		return false, err
	}
	runnerJobsGauge.WithLabelValues(runner.Metadata.TRN).Set(float64(runnerJobsCount))
	return runner.JobLimit == 0 || runnerJobsCount < runner.JobLimit, nil
}

// getNextAvailableJob returns the next queued job the runner can claim, or nil if
// none is available. It returns errRunnerJobLimitReached when the runner is already
// at its concurrent-job limit.
func (s *service) getNextAvailableJob(ctx context.Context, runnerID string) (*models.Job, error) {
	runner, err := s.dbClient.Runners.GetRunnerByID(ctx, runnerID)
	if err != nil {
		return nil, err
	}

	if runner == nil {
		return nil, errors.New("runner was deleted", errors.WithErrorCode(errors.ENotFound))
	}

	if runner.Disabled {
		// Return nil since runner is disabled
		return nil, nil
	}

	// The job limit is runner-global, so check it before querying: a full runner
	// can't claim anything until one of its jobs finishes.
	below, err := s.isRunnerBelowJobsLimit(ctx, runner)
	if err != nil {
		return nil, err
	}
	if !below {
		return nil, errRunnerJobLimitReached
	}

	runnerTags := runner.Tags
	if runnerTags == nil {
		runnerTags = []string{}
	}

	tagFilter := &db.JobTagFilter{
		TagSuperset: runnerTags,
	}

	if !runner.RunUntaggedJobs {
		tagFilter.ExcludeUntaggedJobs = ptr.Bool(true)
	}

	var namespacePathFilter *string
	if runner.Type == models.GroupRunnerType {
		// Check if this group runner is in an ancestor group of the job's workspace to claim this job
		namespacePathFilter = new(runner.GetGroupPath())
	}

	// Request next available Job
	queuedStatus := models.JobQueued
	sortBy := db.JobSortableFieldCreatedAtAsc
	limit := int32(1)
	jobsResult, err := s.dbClient.Jobs.GetJobs(ctx, &db.GetJobsInput{
		Sort: &sortBy,
		Filter: &db.JobFilter{
			JobStatus:           &queuedStatus,
			TagFilter:           tagFilter,
			NamespacePathPrefix: namespacePathFilter,
		},
		PaginationOptions: &pagination.Options{
			First: &limit,
		},
	})
	if err != nil {
		return nil, fmt.Errorf("failed to request next job: %w", err)
	}

	if len(jobsResult.Jobs) > 0 {
		return &jobsResult.Jobs[0], nil
	}

	return nil, nil
}

// isProtocolVersionOutdated compares the job executor's protocol version against
// the API's version using semver. Returns true if the executor version is older.
func isProtocolVersionOutdated(executorVersion string) bool {
	if executorVersion == models.CurrentJobProtocolVersion {
		return false
	}

	execVersion, err := goversion.NewVersion(executorVersion)
	if err != nil {
		return true
	}

	return execVersion.LessThan(currentProtocolVersion)
}
