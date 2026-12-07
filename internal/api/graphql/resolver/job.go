package resolver

import (
	"context"
	"io"

	"github.com/aws/smithy-go/ptr"
	"github.com/graph-gophers/dataloader"
	graphql "github.com/graph-gophers/graphql-go"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/api/graphql/loader"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/logstream"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models/types"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/job"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/pagination"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

// JobEdgeResolver resolves job edges
type JobEdgeResolver struct {
	edge Edge
}

// Cursor returns an opaque cursor
func (r *JobEdgeResolver) Cursor() (string, error) {
	job, ok := r.edge.Node.(models.Job)
	if !ok {
		return "", errors.New("Failed to convert node type")
	}
	cursor, err := r.edge.CursorFunc(&job)
	return *cursor, err
}

// Node returns a job node
func (r *JobEdgeResolver) Node() (*JobResolver, error) {
	job, ok := r.edge.Node.(models.Job)
	if !ok {
		return nil, errors.New("Failed to convert node type")
	}

	return &JobResolver{job: &job}, nil
}

// JobConnectionResolver resolves a job connection
type JobConnectionResolver struct {
	connection Connection
}

// NewJobConnectionResolver creates a new JobConnectionResolver
func NewJobConnectionResolver(ctx context.Context, input *job.GetJobsInput) (*JobConnectionResolver, error) {
	jobService := getServiceCatalog(ctx).JobService

	result, err := jobService.GetJobs(ctx, input)
	if err != nil {
		return nil, err
	}

	jobs := result.Jobs

	// Create edges
	edges := make([]Edge, len(jobs))
	for i, job := range jobs {
		edges[i] = Edge{CursorFunc: result.PageInfo.Cursor, Node: job}
	}

	pageInfo := PageInfo{
		HasNextPage:     result.PageInfo.HasNextPage,
		HasPreviousPage: result.PageInfo.HasPreviousPage,
	}

	if len(jobs) > 0 {
		var err error
		pageInfo.StartCursor, err = result.PageInfo.Cursor(&jobs[0])
		if err != nil {
			return nil, err
		}

		pageInfo.EndCursor, err = result.PageInfo.Cursor(&jobs[len(edges)-1])
		if err != nil {
			return nil, err
		}
	}

	connection := Connection{
		TotalCount: result.PageInfo.TotalCount,
		PageInfo:   pageInfo,
		Edges:      edges,
	}

	return &JobConnectionResolver{connection: connection}, nil
}

// TotalCount returns the total result count for the connection
func (r *JobConnectionResolver) TotalCount(ctx context.Context) (int32, error) {
	return r.connection.TotalCount(ctx)
}

// PageInfo returns the connection page information
func (r *JobConnectionResolver) PageInfo() *PageInfoResolver {
	return &PageInfoResolver{pageInfo: r.connection.PageInfo}
}

// Edges returns the connection edges
func (r *JobConnectionResolver) Edges() *[]*JobEdgeResolver {
	resolvers := make([]*JobEdgeResolver, len(r.connection.Edges))
	for i, edge := range r.connection.Edges {
		resolvers[i] = &JobEdgeResolver{edge: edge}
	}
	return &resolvers
}

/* Job Query Resolvers */

// JobConnectionQueryArgs are used to query a list of jobs
type JobConnectionQueryArgs struct {
	ConnectionQueryArgs
	WorkspacePath *string // DEPRECATED: use WorkspaceID instead with a TRN
	WorkspaceID   *string
	JobStatus     *models.JobStatus
	JobType       *models.JobType
}

// JobQueryArgs are used to query a single job
// DEPRECATED: use node query instead
type JobQueryArgs struct {
	ID string
}

// JobLogsQueryArgs contains the options for querying job logs
type JobLogsQueryArgs struct {
	StartOffset int32
	Limit       int32
}

// JobTimestampsResolver resolves a job's timestamps
type JobTimestampsResolver struct {
	timestamps *models.JobTimestamps
}

// QueuedAt resolver
func (r *JobTimestampsResolver) QueuedAt() *graphql.Time {
	if r.timestamps.QueuedTimestamp == nil {
		return nil
	}
	return &graphql.Time{Time: *r.timestamps.QueuedTimestamp}
}

// PendingAt resolver
func (r *JobTimestampsResolver) PendingAt() *graphql.Time {
	if r.timestamps.PendingTimestamp == nil {
		return nil
	}
	return &graphql.Time{Time: *r.timestamps.PendingTimestamp}
}

// RunningAt resolver
func (r *JobTimestampsResolver) RunningAt() *graphql.Time {
	if r.timestamps.RunningTimestamp == nil {
		return nil
	}
	return &graphql.Time{Time: *r.timestamps.RunningTimestamp}
}

// FinishedAt resolver
func (r *JobTimestampsResolver) FinishedAt() *graphql.Time {
	if r.timestamps.FinishedTimestamp == nil {
		return nil
	}
	return &graphql.Time{Time: *r.timestamps.FinishedTimestamp}
}

// JobResourceUsageMetricsResolver resolves a job's resource usage metrics
type JobResourceUsageMetricsResolver struct {
	metrics *models.JobResourceUsageMetrics
}

// TotalCPUTimeMs resolver
func (r *JobResourceUsageMetricsResolver) TotalCPUTimeMs() *float64 {
	return r.metrics.TotalCPUTimeMS
}

// TotalNetworkReceivedBytes resolver
func (r *JobResourceUsageMetricsResolver) TotalNetworkReceivedBytes() *Int64 {
	return int64PtrToInt64ScalarPtr(r.metrics.TotalNetworkReceivedBytes)
}

// TotalNetworkSentBytes resolver
func (r *JobResourceUsageMetricsResolver) TotalNetworkSentBytes() *Int64 {
	return int64PtrToInt64ScalarPtr(r.metrics.TotalNetworkSentBytes)
}

// TotalNetworkReceivedPackets resolver
func (r *JobResourceUsageMetricsResolver) TotalNetworkReceivedPackets() *Int64 {
	return int64PtrToInt64ScalarPtr(r.metrics.TotalNetworkReceivedPackets)
}

// TotalNetworkSentPackets resolver
func (r *JobResourceUsageMetricsResolver) TotalNetworkSentPackets() *Int64 {
	return int64PtrToInt64ScalarPtr(r.metrics.TotalNetworkSentPackets)
}

// TotalDiskReadBytes resolver
func (r *JobResourceUsageMetricsResolver) TotalDiskReadBytes() *Int64 {
	return int64PtrToInt64ScalarPtr(r.metrics.TotalDiskReadBytes)
}

// TotalDiskWriteBytes resolver
func (r *JobResourceUsageMetricsResolver) TotalDiskWriteBytes() *Int64 {
	return int64PtrToInt64ScalarPtr(r.metrics.TotalDiskWriteBytes)
}

// PeakMemoryBytes resolver
func (r *JobResourceUsageMetricsResolver) PeakMemoryBytes() *Int64 {
	return int64PtrToInt64ScalarPtr(r.metrics.PeakMemoryBytes)
}

// JobResourceUsageLimitsResolver resolves a job's configured resource usage limits
type JobResourceUsageLimitsResolver struct {
	limits *models.JobResourceUsageLimits
}

// MemoryBytes resolver
func (r *JobResourceUsageLimitsResolver) MemoryBytes() *Int64 {
	return int64PtrToInt64ScalarPtr(r.limits.MemoryBytes)
}

// NetworkReceivedBytes resolver
func (r *JobResourceUsageLimitsResolver) NetworkReceivedBytes() *Int64 {
	return int64PtrToInt64ScalarPtr(r.limits.NetworkReceivedBytes)
}

// NetworkSentBytes resolver
func (r *JobResourceUsageLimitsResolver) NetworkSentBytes() *Int64 {
	return int64PtrToInt64ScalarPtr(r.limits.NetworkSentBytes)
}

// DiskReadBytes resolver
func (r *JobResourceUsageLimitsResolver) DiskReadBytes() *Int64 {
	return int64PtrToInt64ScalarPtr(r.limits.DiskReadBytes)
}

// DiskWriteBytes resolver
func (r *JobResourceUsageLimitsResolver) DiskWriteBytes() *Int64 {
	return int64PtrToInt64ScalarPtr(r.limits.DiskWriteBytes)
}

// int64PtrToInt64ScalarPtr converts a nil-able int64 metric to the Int64 scalar the GraphQL schema exposes.
func int64PtrToInt64ScalarPtr(v *int64) *Int64 {
	if v == nil {
		return nil
	}

	i := Int64(*v)

	return &i
}

// JobResolver resolves a job resource
type JobResolver struct {
	job *models.Job
}

// ID resolver
func (r *JobResolver) ID() graphql.ID {
	return graphql.ID(r.job.GetGlobalID())
}

// Status resolver
func (r *JobResolver) Status() string {
	return string(r.job.GetStatus())
}

// Completed resolver
func (r *JobResolver) Completed() bool {
	return r.job.GetStatus().IsFinal()
}

// Type resolver
func (r *JobResolver) Type() string {
	return string(r.job.Type)
}

// OPAData resolver returns OPA-specific job data, or nil for a plan/apply job — those have no
// owning policy check.
func (r *JobResolver) OPAData() *JobOPADataResolver {
	if r.job.Type != models.JobOPAType || r.job.OPAData == nil {
		return nil
	}
	return &JobOPADataResolver{job: r.job}
}

// JobOPADataResolver resolves OPA-specific data for a job.
type JobOPADataResolver struct {
	job *models.Job
}

// TaskStageName resolver returns the run stage this job's policy check evaluates at, or nil if the
// check can no longer be found (e.g. it was somehow removed after the job was created).
func (r *JobOPADataResolver) TaskStageName(ctx context.Context) (*string, error) {
	run, err := loadRun(ctx, r.job.RunID)
	if err != nil {
		return nil, err
	}

	check := run.PolicyCheckByID(r.job.OPAData.PolicyCheckID)
	if check == nil {
		return nil, nil
	}

	stageName := toGraphqlEnum(string(check.StageName))
	return &stageName, nil
}

// RunnerPath resolver
func (r *JobResolver) RunnerPath() *string {
	return r.job.RunnerPath
}

// Tags resolver
func (r *JobResolver) Tags() []string {
	return r.job.Tags
}

// Properties resolver
func (r *JobResolver) Properties() []*JobPropertiesResolver {
	entries := make([]*JobPropertiesResolver, 0, len(r.job.Properties))
	for k, v := range r.job.Properties {
		entries = append(entries, &JobPropertiesResolver{Key: k, Value: v})
	}
	return entries
}

// JobPropertiesResolver resolves a job's properties field
type JobPropertiesResolver struct {
	Key   string
	Value string
}

// Runner resolver
func (r *JobResolver) Runner(ctx context.Context) (*RunnerResolver, error) {
	if r.job.RunnerID == nil {
		return nil, nil
	}
	runner, err := loadRunner(ctx, *r.job.RunnerID)
	if err != nil {
		// Check for not found since runner may have been deleted
		if errors.ErrorCode(err) == errors.ENotFound {
			return nil, nil
		}
		return nil, err
	}

	return &RunnerResolver{runner: runner}, nil
}

// Run resolver
func (r *JobResolver) Run(ctx context.Context) (*RunResolver, error) {
	run, err := loadRun(ctx, r.job.RunID)
	if err != nil {
		return nil, err
	}

	return &RunResolver{run: run}, nil
}

// Workspace resolver
func (r *JobResolver) Workspace(ctx context.Context) (*WorkspaceResolver, error) {
	workspace, err := loadWorkspace(ctx, r.job.WorkspaceID)
	if err != nil {
		return nil, err
	}

	return &WorkspaceResolver{workspace: workspace}, nil
}

// CancelRequested resolver
func (r *JobResolver) CancelRequested() bool {
	return r.job.GetStatus() == models.JobCanceling
}

// ForceCanceled resolver
func (r *JobResolver) ForceCanceled() bool {
	return r.job.ForceCanceled
}

// OutdatedJobProtocolVersion resolver
func (r *JobResolver) OutdatedJobProtocolVersion() bool {
	return r.job.OutdatedJobProtocolVersion
}

// Metadata resolver
func (r *JobResolver) Metadata() *MetadataResolver {
	return &MetadataResolver{metadata: &r.job.Metadata}
}

// Timestamps resolver
func (r *JobResolver) Timestamps() *JobTimestampsResolver {
	return &JobTimestampsResolver{timestamps: &r.job.Timestamps}
}

// ResourceUsageMetrics resolver
func (r *JobResolver) ResourceUsageMetrics() *JobResourceUsageMetricsResolver {
	if r.job.ResourceUsageMetrics == nil {
		return nil
	}

	return &JobResourceUsageMetricsResolver{metrics: r.job.ResourceUsageMetrics}
}

// ResourceUsageLimits resolver
func (r *JobResolver) ResourceUsageLimits() *JobResourceUsageLimitsResolver {
	if r.job.ResourceUsageLimits == nil {
		return nil
	}

	return &JobResourceUsageLimitsResolver{limits: r.job.ResourceUsageLimits}
}

// LogLastUpdatedAt resolver
func (r *JobResolver) LogLastUpdatedAt(ctx context.Context) (*graphql.Time, error) {
	logStream, err := loadJobLogStream(ctx, r.job.Metadata.ID)
	if err != nil {
		return nil, err
	}

	// Service layer guarantees logStream will not be nil.

	return &graphql.Time{Time: *logStream.Metadata.LastUpdatedTimestamp}, nil
}

// MaxJobDuration resolver
func (r *JobResolver) MaxJobDuration() int32 {
	return r.job.MaxJobDuration
}

// LogSize resolver
func (r *JobResolver) LogSize(ctx context.Context) (int32, error) {
	logStream, err := loadJobLogStream(ctx, r.job.Metadata.ID)
	if err != nil {
		return 0, err
	}

	// Service layer guarantees logStream will not be nil.

	return int32(logStream.Size), nil
}

// LogTruncated resolver reports whether the log stream hit the server-side maximum size and was truncated.
func (r *JobResolver) LogTruncated(ctx context.Context) (bool, error) {
	logStream, err := loadJobLogStream(ctx, r.job.Metadata.ID)
	if err != nil {
		return false, err
	}

	// Service layer guarantees logStream will not be nil.

	return logStream.Truncated, nil
}

// Logs resolver
func (r *JobResolver) Logs(ctx context.Context, args *JobLogsQueryArgs) (string, error) {
	reader, err := getServiceCatalog(ctx).JobService.ReadLogs(ctx, r.job.Metadata.ID, int(args.StartOffset), int(args.Limit))
	if err != nil {
		return "", err
	}
	defer reader.Close()

	buffer, err := io.ReadAll(reader)
	if err != nil {
		return "", err
	}
	return string(buffer), nil
}

// RunnerAvailabilityStatus resolver
func (r *JobResolver) RunnerAvailabilityStatus(ctx context.Context) (*job.RunnerAvailabilityStatusType, error) {
	runnerAvailabilityStatus, err := getServiceCatalog(ctx).JobService.GetRunnerAvailabilityForJob(ctx, r.job.Metadata.ID)
	if err != nil {
		return nil, err
	}

	return runnerAvailabilityStatus, nil
}

/* Job Subscriptions */

// JobLogStreamEventDataResolver resolves job log stream event data.
type JobLogStreamEventDataResolver struct {
	eventData *logstream.LogEventData
}

// Offset returns the log offset.
func (j *JobLogStreamEventDataResolver) Offset() int32 {
	return int32(j.eventData.Offset)
}

// Logs returns the log content.
func (j *JobLogStreamEventDataResolver) Logs() string {
	return j.eventData.Logs
}

// JobLogStreamEventResolver resolves a job log stream event
type JobLogStreamEventResolver struct {
	event *logstream.LogEvent
}

// Completed resolver
func (j *JobLogStreamEventResolver) Completed() bool {
	return j.event.Completed
}

// Size resolver
func (j *JobLogStreamEventResolver) Size() int32 {
	return int32(j.event.Size)
}

// Truncated resolver reports whether the log stream was truncated at the server-side maximum size.
func (j *JobLogStreamEventResolver) Truncated() bool {
	return j.event.Truncated
}

// Data resolver
func (j *JobLogStreamEventResolver) Data() *JobLogStreamEventDataResolver {
	if j.event.Data == nil {
		return nil
	}
	return &JobLogStreamEventDataResolver{eventData: j.event.Data}
}

// DEPRECATED: use node query instead
func jobQuery(ctx context.Context, args *JobQueryArgs) (*JobResolver, error) {
	model, err := getServiceCatalog(ctx).FetchModel(ctx, args.ID)
	if err != nil {
		if errors.ErrorCode(err) == errors.ENotFound {
			return nil, nil
		}
		return nil, err
	}

	job, ok := model.(*models.Job)
	if !ok {
		return nil, errors.New("expected job model type, got %T", model)
	}

	return &JobResolver{job: job}, nil
}

func jobsQuery(ctx context.Context, args *JobConnectionQueryArgs) (*JobConnectionResolver, error) {
	if err := args.Validate(); err != nil {
		return nil, err
	}

	input := &job.GetJobsInput{
		PaginationOptions: &pagination.Options{First: args.First, Last: args.Last, After: args.After, Before: args.Before},
		Status:            args.JobStatus,
		Type:              args.JobType,
	}

	serviceCatalog := getServiceCatalog(ctx)

	switch {
	case args.WorkspaceID != nil && args.WorkspacePath != nil:
		return nil, errors.New("workspaceID and workspacePath cannot both be specified", errors.WithErrorCode(errors.EInvalid))
	case args.WorkspaceID != nil:
		workspaceID, err := serviceCatalog.FetchModelID(ctx, *args.WorkspaceID)
		if err != nil {
			return nil, err
		}
		input.WorkspaceID = &workspaceID
	case args.WorkspacePath != nil:
		workspace, err := serviceCatalog.WorkspaceService.GetWorkspaceByTRN(ctx, trn.TypeWorkspace.Build(*args.WorkspacePath))
		if err != nil {
			return nil, err
		}

		input.WorkspaceID = &workspace.Metadata.ID
	}

	if args.Sort != nil {
		sort := db.JobSortableField(*args.Sort)
		input.Sort = &sort
	}

	return NewJobConnectionResolver(ctx, input)
}

// JobCancellationEventResolver resolves a job cancellation event
type JobCancellationEventResolver struct {
	event *job.CancellationEvent
}

// Job resolves a job
func (r *JobCancellationEventResolver) Job() *JobResolver {
	return &JobResolver{job: &r.event.Job}
}

// JobEventResolver resolves a job event
type JobEventResolver struct {
	event *job.Event
}

// Action resolves the event action
func (r *JobEventResolver) Action() string {
	return r.event.Action
}

// Job resolves the job
func (r *JobEventResolver) Job() *JobResolver {
	return &JobResolver{job: r.event.Job}
}

// JobEventSubscriptionInput is the input for subscribing to jobs
type JobEventSubscriptionInput struct {
	WorkspaceID *string
	RunnerID    *string
}

func (r RootResolver) jobEventsSubscription(ctx context.Context, input *JobEventSubscriptionInput) (<-chan *JobEventResolver, error) {
	serviceCatalog := getServiceCatalog(ctx)

	var wsID, runnerID *string

	if input.WorkspaceID != nil {
		id, err := serviceCatalog.FetchModelID(ctx, *input.WorkspaceID)
		if err != nil {
			return nil, err
		}
		wsID = &id
	}

	if input.RunnerID != nil {
		id, err := serviceCatalog.FetchModelID(ctx, *input.RunnerID)
		if err != nil {
			return nil, err
		}
		runnerID = &id
	}

	events, err := serviceCatalog.JobService.SubscribeToJobs(ctx, &job.SubscribeToJobsInput{
		WorkspaceID: wsID,
		RunnerID:    runnerID,
	})
	if err != nil {
		return nil, err
	}

	outgoing := make(chan *JobEventResolver)

	go func() {
		for event := range events {
			select {
			case <-ctx.Done():
			case outgoing <- &JobEventResolver{event: event}:
			}
		}

		close(outgoing)
	}()

	return outgoing, nil
}

// JobLogStreamSubscriptionInput is the input for subscribing to job log events
type JobLogStreamSubscriptionInput struct {
	LastSeenLogSize *int32
	JobID           string
}

func (r RootResolver) jobLogStreamEventsSubscription(ctx context.Context,
	input *JobLogStreamSubscriptionInput) (<-chan *JobLogStreamEventResolver, error) {
	serviceCatalog := getServiceCatalog(ctx)

	jobID, err := serviceCatalog.FetchModelID(ctx, input.JobID)
	if err != nil {
		return nil, err
	}

	options := &job.LogStreamEventSubscriptionOptions{
		JobID: jobID,
	}
	if input.LastSeenLogSize != nil {
		options.LastSeenLogSize = ptr.Int(int(*input.LastSeenLogSize))
	}

	events, err := serviceCatalog.JobService.SubscribeToLogStreamEvents(ctx, options)
	if err != nil {
		return nil, err
	}

	outgoing := make(chan *JobLogStreamEventResolver)

	go func() {
		for event := range events {
			if event.Err != nil {
				// GraphQL subscriptions can't carry a mid-stream error, so end the subscription;
				// the failure itself has already been logged by the log stream manager.
				break
			}

			select {
			case <-ctx.Done():
			case outgoing <- &JobLogStreamEventResolver{event: event}:
			}
		}

		close(outgoing)
	}()

	return outgoing, nil
}

// JobCancellationEventSubscriptionInput is the input for subscribing to job cancellation events
type JobCancellationEventSubscriptionInput struct {
	JobID string
}

func (r RootResolver) jobCancellationEventSubscription(ctx context.Context,
	input *JobCancellationEventSubscriptionInput) (<-chan *JobCancellationEventResolver, error) {
	serviceCatalog := getServiceCatalog(ctx)

	jobID, err := serviceCatalog.FetchModelID(ctx, input.JobID)
	if err != nil {
		return nil, err
	}

	events, err := serviceCatalog.JobService.SubscribeToCancellationEvent(ctx, &job.CancellationSubscriptionsOptions{
		JobID: jobID,
	})
	if err != nil {
		return nil, err
	}

	outgoing := make(chan *JobCancellationEventResolver)

	go func() {
		for event := range events {
			select {
			case <-ctx.Done():
			case outgoing <- &JobCancellationEventResolver{event: event}:
			}
		}

		close(outgoing)
	}()

	return outgoing, nil
}

/* Job Mutation Resolvers */

// ClaimJobMutationPayload is the response payload for the claim job mutation
type ClaimJobMutationPayload struct {
	ClientMutationID *string
	Token            *string
	JobID            *string
	Problems         []Problem
}

// ClaimJobInput is the input for claiming a job
type ClaimJobInput struct {
	ClientMutationID *string
	RunnerPath       *string // DEPRECATED: use RunnerID instead with a TRN
	RunnerID         *string
}

// SaveJobLogsPayload is the response payload for a save logs mutation
type SaveJobLogsPayload struct {
	ClientMutationID *string
	Problems         []Problem
}

// SaveJobLogsInput is the input for saving logs
type SaveJobLogsInput struct {
	ClientMutationID *string
	Logs             string
	JobID            string
	StartOffset      int32
}

func handleClaimJobMutationProblem(e error, clientMutationID *string) (*ClaimJobMutationPayload, error) {
	problem, err := buildProblem(e)
	if err != nil {
		return nil, err
	}

	payload := ClaimJobMutationPayload{ClientMutationID: clientMutationID, Problems: []Problem{*problem}}
	return &payload, nil
}

func handleSaveJobLogsMutationProblem(e error, clientMutationID *string) (*SaveJobLogsPayload, error) {
	problem, err := buildProblem(e)
	if err != nil {
		return nil, err
	}

	return &SaveJobLogsPayload{ClientMutationID: clientMutationID, Problems: []Problem{*problem}}, nil
}

// Deprecated: Use the gRPC API instead.
func claimJobMutation(ctx context.Context, input *ClaimJobInput) (*ClaimJobMutationPayload, error) {
	runnerID, err := toModelID(ctx, input.RunnerPath, input.RunnerID, types.RunnerModelType)
	if err != nil {
		return nil, err
	}

	resp, err := getServiceCatalog(ctx).JobService.ClaimJob(ctx, runnerID)
	if err != nil {
		return nil, err
	}

	payload := ClaimJobMutationPayload{
		ClientMutationID: input.ClientMutationID,
		JobID:            new(resp.Job.GetGlobalID()),
		Token:            &resp.Token,
		Problems:         []Problem{},
	}
	return &payload, nil
}

// Deprecated: Use the gRPC API instead.
func saveJobLogsMutation(ctx context.Context, input *SaveJobLogsInput) (*SaveJobLogsPayload, error) {
	serviceCatalog := getServiceCatalog(ctx)
	logs := []byte(input.Logs)

	jobID, err := serviceCatalog.FetchModelID(ctx, input.JobID)
	if err != nil {
		return nil, err
	}

	_, err = serviceCatalog.JobService.WriteLogs(ctx, jobID, int(input.StartOffset), logs)
	if err != nil {
		return nil, err
	}

	return &SaveJobLogsPayload{ClientMutationID: input.ClientMutationID, Problems: []Problem{}}, nil
}

/* Job loader */

const jobLoaderKey = "job"

// RegisterJobLoader registers a job loader function
func RegisterJobLoader(collection *loader.Collection) {
	collection.Register(jobLoaderKey, jobBatchFunc)
}

// queueJob adds a job to the data loader's next batch and returns a function that waits for it,
// so several can be queued before waiting and go in one batch.
func queueJob(ctx context.Context, id string) func() (*models.Job, error) {
	ldr, err := loader.Extract(ctx, jobLoaderKey)
	if err != nil {
		return func() (*models.Job, error) { return nil, err }
	}

	thunk := ldr.Load(ctx, dataloader.StringKey(id))
	return func() (*models.Job, error) {
		data, err := thunk()
		if err != nil {
			return nil, err
		}

		job, ok := data.(models.Job)
		if !ok {
			return nil, errors.New("Wrong type")
		}

		return &job, nil
	}
}

func loadJob(ctx context.Context, id string) (*models.Job, error) {
	return queueJob(ctx, id)()
}

func jobBatchFunc(ctx context.Context, ids []string) (loader.DataBatch, error) {
	groups, err := getServiceCatalog(ctx).JobService.GetJobsByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}

	// Build map of results
	batch := loader.DataBatch{}
	for _, result := range groups {
		batch[result.Metadata.ID] = result
	}

	return batch, nil
}

/* JobLogStream loader */

const jobLogStreamLoaderKey = "jobLogStream"

// RegisterJobLogStreamLoader registers a jobLogStream loader function
func RegisterJobLogStreamLoader(collection *loader.Collection) {
	collection.Register(jobLogStreamLoaderKey, jobLogStreamBatchFunc)
}

func loadJobLogStream(ctx context.Context, id string) (*models.LogStream, error) {
	ldr, err := loader.Extract(ctx, jobLogStreamLoaderKey)
	if err != nil {
		return nil, err
	}

	data, err := ldr.Load(ctx, dataloader.StringKey(id))()
	if err != nil {
		return nil, err
	}

	jobLogStream, ok := data.(models.LogStream)
	if !ok {
		return nil, errors.New("Wrong type")
	}

	return &jobLogStream, nil
}

func jobLogStreamBatchFunc(ctx context.Context, ids []string) (loader.DataBatch, error) {
	jobLogStreams, err := getServiceCatalog(ctx).JobService.GetLogStreamsByJobIDs(ctx, ids)
	if err != nil {
		return nil, err
	}

	// Build map of results
	batch := loader.DataBatch{}
	for _, result := range jobLogStreams {
		// Use job ID as the key since that is the ID which was
		// used to query the data
		batch[*result.JobID] = result
	}

	return batch, nil
}
