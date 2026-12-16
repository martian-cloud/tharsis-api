package models

import (
	"fmt"
	"strings"
	"time"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/gid"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models/types"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
)

var _ Model = (*Job)(nil)

// JobStatus type
type JobStatus string

// Job Status Constants
const (
	JobQueued    JobStatus = "queued"
	JobPending   JobStatus = "pending"
	JobRunning   JobStatus = "running"
	JobFailed    JobStatus = "failed"
	JobCanceled  JobStatus = "canceled"
	JobCanceling JobStatus = "canceling"
	JobFinished  JobStatus = "finished"
)

// IsFinal returns true if this is a final status for the job
func (s JobStatus) IsFinal() bool {
	switch s {
	case JobFailed, JobCanceled, JobFinished:
		return true
	}
	return false
}

// jobStatusTransitions lists the statuses each job status may legally transition to.
// Final statuses are absent (no outgoing transitions).
var jobStatusTransitions = map[JobStatus][]JobStatus{
	JobQueued:    {JobPending, JobCanceled},
	JobPending:   {JobRunning, JobCanceled},
	JobRunning:   {JobFinished, JobFailed, JobCanceled, JobCanceling},
	JobCanceling: {JobCanceled, JobFinished, JobFailed},
}

// canTransitionTo reports whether the job may move from its current status to next.
func (s JobStatus) canTransitionTo(next JobStatus) bool {
	for _, allowed := range jobStatusTransitions[s] {
		if allowed == next {
			return true
		}
	}
	return false
}

// JobType indicates the type of job
type JobType string

// Job Types Constants
const (
	JobPlanType  JobType = "plan"
	JobApplyType JobType = "apply"
	JobOPAType   JobType = "opa"
)

// OPAJobData holds OPA-specific data stored alongside the job.
type OPAJobData struct {
	PolicyCheckID string `json:"policyCheckID"`
}

// Job Property Keys
const (
	JobPropertyProviderMirrorEnabled = "providerMirrorEnabled"
	// JobPropertyDependencyLockFilePrecedence tells a plan job which lock file its init starts from.
	JobPropertyDependencyLockFilePrecedence = "dependencyLockFilePrecedence"
)

// DependencyLockFilePrecedence decides which .terraform.lock.hcl a plan's init starts from: the one included
// with the configuration or module, or the workspace's (the lock file its last applied run promoted).
type DependencyLockFilePrecedence string

const (
	// DependencyLockFilePrecedenceConfigurationFirst uses the configuration's lock file, else the workspace's.
	DependencyLockFilePrecedenceConfigurationFirst DependencyLockFilePrecedence = "configuration_first"
	// DependencyLockFilePrecedenceWorkspaceFirst uses the workspace's lock file, else the configuration's.
	DependencyLockFilePrecedenceWorkspaceFirst DependencyLockFilePrecedence = "workspace_first"
	// DependencyLockFilePrecedenceConfigurationOnly never uses the workspace's lock file.
	DependencyLockFilePrecedenceConfigurationOnly DependencyLockFilePrecedence = "configuration_only"
)

// DefaultDependencyLockFilePrecedence applies when no namespace in the hierarchy sets the precedence.
const DefaultDependencyLockFilePrecedence = DependencyLockFilePrecedenceConfigurationFirst

// ValidDependencyLockFilePrecedences contains all valid dependency lock file precedence values
var ValidDependencyLockFilePrecedences = []DependencyLockFilePrecedence{
	DependencyLockFilePrecedenceConfigurationFirst,
	DependencyLockFilePrecedenceWorkspaceFirst,
	DependencyLockFilePrecedenceConfigurationOnly,
}

// IsValid returns true if the precedence is one of the known values
func (p DependencyLockFilePrecedence) IsValid() bool {
	for _, valid := range ValidDependencyLockFilePrecedences {
		if p == valid {
			return true
		}
	}
	return false
}

func validateDependencyLockFilePrecedence(p *DependencyLockFilePrecedence) error {
	if p == nil || p.IsValid() {
		return nil
	}

	validNames := make([]string, len(ValidDependencyLockFilePrecedences))
	for i, v := range ValidDependencyLockFilePrecedences {
		validNames[i] = string(v)
	}

	return errors.New(
		"invalid dependency lock file precedence %q, must be one of: %s",
		*p,
		strings.Join(validNames, ", "),
		errors.WithErrorCode(errors.EInvalid),
	)
}

// CurrentJobProtocolVersion is the current version of the job protocol.
// This should only be incremented when the protocol between the job executor and the API changes.
const CurrentJobProtocolVersion = "1.1.0"

// JobTimestamps includes the timestamp for each job state change
type JobTimestamps struct {
	QueuedTimestamp   *time.Time
	PendingTimestamp  *time.Time
	RunningTimestamp  *time.Time
	FinishedTimestamp *time.Time
}

// JobResourceUsageMetrics holds resource usage; a nil field means the metric was not collected (e.g. non-Linux host).
type JobResourceUsageMetrics struct {
	PeakMemoryBytes             *int64   `json:"peakMemoryBytes,omitempty"`
	TotalCPUTimeMS              *float64 `json:"totalCpuTimeMs,omitempty"`
	TotalNetworkReceivedBytes   *int64   `json:"totalNetworkReceivedBytes,omitempty"`
	TotalNetworkSentBytes       *int64   `json:"totalNetworkSentBytes,omitempty"`
	TotalNetworkReceivedPackets *int64   `json:"totalNetworkReceivedPackets,omitempty"`
	TotalNetworkSentPackets     *int64   `json:"totalNetworkSentPackets,omitempty"`
	TotalDiskReadBytes          *int64   `json:"totalDiskReadBytes,omitempty"`
	TotalDiskWriteBytes         *int64   `json:"totalDiskWriteBytes,omitempty"`
}

// JobResourceUsageLimits holds the configured resource ceilings a job ran under; a nil field means that resource was unlimited.
type JobResourceUsageLimits struct {
	MemoryBytes          *int64 `json:"memoryBytes,omitempty"`
	NetworkReceivedBytes *int64 `json:"networkReceivedBytes,omitempty"`
	NetworkSentBytes     *int64 `json:"networkSentBytes,omitempty"`
	DiskReadBytes        *int64 `json:"diskReadBytes,omitempty"`
	DiskWriteBytes       *int64 `json:"diskWriteBytes,omitempty"`
}

// Job represents a unit of work that needs to be completed
type Job struct {
	Timestamps               JobTimestamps
	ResourceUsageMetrics     *JobResourceUsageMetrics
	ResourceUsageLimits      *JobResourceUsageLimits
	CancelRequestedTimestamp *time.Time
	// DispatcherData holds opaque dispatcher-specific runtime data (e.g. a Kubernetes pod name or Docker container ID) and is nil until the runner reports a successful dispatch.
	DispatcherData             map[string]string
	CleanupClaimedAt           *time.Time
	CleanupCompletedAt         *time.Time
	status                     JobStatus
	Type                       JobType
	WorkspaceID                string
	RunID                      string
	RunnerID                   *string
	RunnerPath                 *string
	Metadata                   ResourceMetadata
	MaxJobDuration             int32
	ForceCanceled              bool
	OutdatedJobProtocolVersion bool
	Tags                       []string
	Properties                 map[string]string
	// OPAData is set for OPA jobs and nil otherwise. Add a typed field per job type
	// that carries type-specific data; the field matching Type is set, the rest nil.
	OPAData *OPAJobData
}

// GetStatus returns the job's current status.
func (j *Job) GetStatus() JobStatus {
	return j.status
}

// SetStatus transitions the job to a new status. The initial assignment from the
// zero value — constructing a new job or hydrating one from the database — is always
// allowed; any later change must be a valid job lifecycle transition.
func (j *Job) SetStatus(status JobStatus) error {
	if j.status != "" && !j.status.canTransitionTo(status) {
		return fmt.Errorf("invalid job status transition from %q to %q", j.status, status)
	}
	j.status = status
	return nil
}

// GetID returns the Metadata ID.
func (j *Job) GetID() string {
	return j.Metadata.ID
}

// GetGlobalID returns the Metadata ID as a GID.
func (j *Job) GetGlobalID() string {
	return gid.ToGlobalID(j.GetModelType(), j.Metadata.ID)
}

// GetModelType returns the Model's type.
func (j *Job) GetModelType() types.ModelType {
	return types.JobModelType
}

// ResolveMetadata resolves the metadata fields for cursor-based pagination
func (j *Job) ResolveMetadata(key string) (*string, error) {
	return j.Metadata.resolveFieldValue(key)
}

// Validate validates the model.
func (j *Job) Validate() error {
	return nil
}
