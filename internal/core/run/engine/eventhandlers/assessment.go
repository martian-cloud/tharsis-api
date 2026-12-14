package eventhandlers

import (
	"context"
	"time"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/run/engine/types"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/metric"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
)

var workspaceDriftCount = metric.NewCounter("workspace_drift_count", "Total count of workspaces that have drifted.")

// AssessmentRunHandler updates a workspace's drift assessment when an assessment
// run completes, and invalidates a stale assessment when a regular run updates the
// workspace's state.
type AssessmentRunHandler struct {
	dbClient              *db.Client
	logger                logger.Logger
	assessmentMinInterval time.Duration
}

// NewAssessmentRunHandler creates a new AssessmentRunHandler. assessmentMinInterval is the same
// base interval the assessment scheduler uses; it's stamped onto AvailableAtTimestamp whenever
// an assessment run completes, so the scheduler's candidate query can rely on that single
// column rather than recomputing the interval against CompletedAtTimestamp at read time.
func NewAssessmentRunHandler(logger logger.Logger, dbClient *db.Client, assessmentMinInterval time.Duration) *AssessmentRunHandler {
	return &AssessmentRunHandler{dbClient: dbClient, logger: logger, assessmentMinInterval: assessmentMinInterval}
}

// HandleRunChanges implements RunChangeHandler.
func (h *AssessmentRunHandler) HandleRunChanges(ctx context.Context, changes []types.RunChange) error {
	for _, change := range changes {
		if err := h.handleRun(ctx, change.Run); err != nil {
			return err
		}
	}
	return nil
}

func (h *AssessmentRunHandler) handleRun(ctx context.Context, run *models.Run) error {
	// Only act once a run has reached a terminal state.
	if !run.IsComplete() {
		return nil
	}

	// We only care about assessment runs (which record drift) and non-speculative
	// runs (which may invalidate a previously recorded drift assessment).
	if !run.IsAssessmentRun && run.Speculative() {
		return nil
	}

	assessment, err := h.dbClient.WorkspaceAssessments.GetWorkspaceAssessmentByWorkspaceID(ctx, run.WorkspaceID)
	if err != nil {
		return err
	}

	if !run.IsAssessmentRun {
		// A regular run completed: if it updated the workspace's current state
		// version, any recorded drift no longer reflects reality.
		return h.invalidateStaleAssessment(ctx, run, assessment)
	}

	if assessment == nil {
		// Expected race, not a fault: invalidateStaleAssessment is the only caller of
		// DeleteWorkspaceAssessment, and it runs when a concurrent regular run invalidates this
		// workspace's record first. Discarding a verdict against now-superseded state is already
		// correct; only the log level needed fixing.
		h.logger.WithContextFields(ctx).Infof("assessment record not found for workspace %s, likely invalidated by a concurrent run", run.WorkspaceID)
		return nil
	}

	now := time.Now().UTC()
	assessment.CompletedAtTimestamp = &now
	// Link the run that completed this assessment, regardless of outcome, so the
	// recorded run reflects the latest attempt (and its status is visible).
	assessment.RunID = &run.Metadata.ID
	// Stamps the next-eligible time for both outcomes: success and a no-verdict run, at the
	// normal interval, not backed off. Backoff is for an attempt that could not create a run
	// (recordAssessmentFailure); not the case here.
	availableAt := now.Add(h.assessmentMinInterval)
	assessment.AvailableAtTimestamp = &availableAt

	if run.Status == models.RunPlannedAndFinished {
		hasDrift := run.Plan.Summary.ResourceDrift > 0

		if hasDrift && !assessment.HasDrift {
			workspaceDriftCount.Inc()
		}

		// Notification is only required when the workspace newly drifted (it has
		// drift now but did not before).
		assessment.RequiresNotification = hasDrift && !assessment.HasDrift
		assessment.HasDrift = hasDrift
	} else {
		// The run failed, was canceled, or was blocked by a hard-mandatory policy, so it produced no
		// fresh drift verdict. The previous verdict is left standing rather than cleared: reporting a
		// workspace as clean because the assessment could not complete is a false negative, and the run
		// linked above carries the status that says this attempt did not produce a result. Notification
		// stays off — a verdict that was already recorded is not news.
		assessment.RequiresNotification = false
	}

	if _, err := h.dbClient.WorkspaceAssessments.UpdateWorkspaceAssessment(ctx, assessment); err != nil {
		return err
	}
	return nil
}

// invalidateStaleAssessment deletes the workspace's drift assessment when the given
// run produced the workspace's current state version, since the recorded drift is no
// longer valid.
func (h *AssessmentRunHandler) invalidateStaleAssessment(ctx context.Context, run *models.Run, assessment *models.WorkspaceAssessment) error {
	if assessment == nil {
		return nil
	}

	ws, err := h.dbClient.Workspaces.GetWorkspaceByID(ctx, run.WorkspaceID)
	if err != nil {
		return err
	}
	if ws == nil || ws.CurrentStateVersionID == "" {
		return nil
	}

	stateVersion, err := h.dbClient.StateVersions.GetStateVersionByID(ctx, ws.CurrentStateVersionID)
	if err != nil {
		return err
	}
	if stateVersion == nil {
		return nil
	}

	if stateVersion.RunID != nil && *stateVersion.RunID == run.Metadata.ID {
		return h.dbClient.WorkspaceAssessments.DeleteWorkspaceAssessment(ctx, assessment)
	}
	return nil
}
