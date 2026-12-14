package commands

import (
	"bytes"
	"context"
	"io"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/run/engine/types"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/workspace"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/workspace/inventory"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
)

// UploadPlanDependencyLockFileInput carries everything UploadPlanDependencyLockFile needs.
type UploadPlanDependencyLockFileInput struct {
	Body   io.Reader
	PlanID string
}

// UploadPlanDependencyLockFile stores the lock file the plan job used. Like UploadPlanBinary, it uploads in
// Prepare so the object-store write stays off the OLE-retry path.
type UploadPlanDependencyLockFile struct {
	dbClient      *db.Client
	artifactStore workspace.ArtifactStore
	in            *UploadPlanDependencyLockFileInput

	// Populated by Prepare.
	retainFn db.RetainObjectRefFunc
	runID    string
	key      string
}

// Prepare validates and uploads the lock file. It runs before the transaction is opened.
func (c *UploadPlanDependencyLockFile) Prepare(ctx context.Context) error {
	body, err := io.ReadAll(io.LimitReader(c.in.Body, inventory.MaxDependencyLockFileSize+1))
	if err != nil {
		return errors.Wrap(err, "failed to read dependency lock file")
	}
	if len(body) > inventory.MaxDependencyLockFileSize {
		return errors.New("dependency lock file exceeds the maximum size of %d bytes", inventory.MaxDependencyLockFileSize, errors.WithErrorCode(errors.ETooLarge))
	}
	// Rejecting junk here means promotion, the UI and the locked Terraform providers only ever see valid files.
	if _, err = inventory.ParseDependencyLockFile(body); err != nil {
		return err
	}

	run, err := c.dbClient.Runs.GetRunByNodeID(ctx, c.in.PlanID)
	if err != nil {
		return errors.Wrap(err, "failed to get run by plan ID")
	}
	if run == nil {
		return errors.New("plan with ID %s not found", c.in.PlanID, errors.WithErrorCode(errors.ENotFound))
	}

	retainFn, key, err := c.artifactStore.UploadPlanDependencyLockFile(ctx, run, bytes.NewReader(body))
	if err != nil {
		return errors.Wrap(err, "failed to upload dependency lock file")
	}

	c.runID = run.Metadata.ID
	c.key = key
	c.retainFn = retainFn
	return nil
}

// Execute records the key on the plan node and links the object to the run.
func (c *UploadPlanDependencyLockFile) Execute(ctx context.Context, input *types.ExecuteInput) error {
	run, err := input.RunStore.GetRunByID(ctx, c.runID)
	if err != nil {
		return err
	}

	// Promotion reads the key outside its transaction, which is only safe if it can't change once the plan ends.
	if run.Plan.Status != models.PlanRunning {
		return errors.New("dependency lock file can only be uploaded while the plan is running", errors.WithErrorCode(errors.EInvalid))
	}

	run.Plan.DependencyLockFileObjectStoreKey = &c.key

	if err = c.retainFn(ctx, c.runID); err != nil {
		return errors.Wrap(err, "failed to link dependency lock file object store ref")
	}

	return nil
}
