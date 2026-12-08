package commands

import (
	"context"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/run/engine/types"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/run/statemachine"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
)

// DiscardRunInput carries everything DiscardRun needs across its Prepare and
// Execute phases.
type DiscardRunInput struct {
	RunID string
	// SkipActivityEvent suppresses the discard activity event. System-initiated discards
	// (e.g. auto-discarding stale planned runs) set this, since there is no user actor to
	// attribute and no activity event is wanted. The audit event is still written.
	SkipActivityEvent bool
}

// DiscardRun discards a run, moving it to the terminal discarded status and recording the
// run.discard audit event in a single transaction. A run can only
// be discarded while it is planned or awaiting a policy override (enforced by Execute).
type DiscardRun struct {
	dbClient *db.Client
	in       *DiscardRunInput

	// Populated by Prepare.
	namespacePath string

	// Updated is populated with the run once Execute succeeds.
	Updated *models.Run
}

// Prepare resolves the workspace namespace path used for the discard audit event.
// It runs before the transaction is opened.
func (c *DiscardRun) Prepare(ctx context.Context) error {
	run, err := c.dbClient.Runs.GetRunByID(ctx, c.in.RunID)
	if err != nil {
		return errors.Wrap(err, "failed to get run")
	}
	if run == nil {
		return errors.New("run with ID %s not found", c.in.RunID, errors.WithErrorCode(errors.ENotFound))
	}

	ws, err := c.dbClient.Workspaces.GetWorkspaceByID(ctx, run.WorkspaceID)
	if err != nil {
		return errors.Wrap(err, "failed to get workspace by ID")
	}
	if ws == nil {
		return errors.New("failed to get workspace ID %s associated with run ID %s", run.WorkspaceID, run.Metadata.ID, errors.WithErrorCode(errors.ENotFound))
	}

	c.namespacePath = ws.FullPath
	return nil
}

// Execute discards the run, validating it is planned or awaiting a policy override, and records the
// activity event. The state machine performs the transition to discarded (marking the
// never-started apply node skipped).
func (c *DiscardRun) Execute(ctx context.Context, input *types.ExecuteInput) error {
	run, err := input.RunStore.GetRunByID(ctx, c.in.RunID)
	if err != nil {
		return err
	}

	// A run can be discarded when it is parked at planned, or when it is blocked awaiting a policy
	// override at the pre-plan, post-plan or pre-apply stage — all are states where the run is waiting
	// on a human decision and discarding is the way to abandon it. Setting the run to discarded fires the
	// state machine's handleRunTerminated listener, which skips every node that never started (the
	// unstarted plan/apply and any not-yet-run stage) and cancels the gate the run was blocked at —
	// its stage and the checks under it — so nothing is left reporting a decision the discard just
	// abandoned. An undiscard revives the run by re-running that gate.
	if run.Status != models.RunPlanned &&
		run.Status != models.RunPrePlanAwaitingDecision &&
		run.Status != models.RunPostPlanAwaitingDecision &&
		run.Status != models.RunPreApplyAwaitingDecision {
		return errors.New("run can only be discarded when it is in the planned state or awaiting a policy override", errors.WithErrorCode(errors.EConflict))
	}

	changes, err := statemachine.SetRunStatus(run, models.RunDiscarded)
	if err != nil {
		return err
	}

	if err := input.RunStore.AddRunChanges(run, changes...); err != nil {
		return err
	}

	if err := audit.CreateAuditEvent(ctx, c.dbClient,
		audit.RunDiscard(run, c.namespacePath, c.in.SkipActivityEvent)); err != nil {
		return errors.Wrap(err, "failed to create audit event")
	}

	c.Updated = run
	return nil
}
