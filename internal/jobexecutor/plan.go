package jobexecutor

import (
	"context"
	"fmt"
	"os"

	"github.com/martian-cloud/terraform-exec/tfexec"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/jobexecutor/jobclient"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/jobexecutor/joblogger"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
	pb "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/protos/gen"
	"golang.org/x/sync/errgroup"
)

// PlanHandler handles a plan job
type PlanHandler struct {
	client             jobclient.Client
	cancellableCtx     context.Context
	terraformWorkspace *terraformWorkspace
	run                *pb.Run
	logger             logger.Logger
	jobLogger          joblogger.Logger
	workspaceDir       string
}

// NewPlanHandler creates a new PlanHandler
func NewPlanHandler(
	cancellableCtx context.Context,
	jobCfg *JobConfig,
	workspaceDir string,
	workspace *pb.Workspace,
	run *pb.Run,
	job *pb.Job,
	logger logger.Logger,
	jobLogger joblogger.Logger,
	client jobclient.Client,
) (*PlanHandler, error) {
	terraformWorkspace, err := newTerraformWorkspace(cancellableCtx, jobCfg, workspaceDir, workspace, run, job, jobLogger, client)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize terraform workspace: %w", err)
	}

	return &PlanHandler{
		workspaceDir:       workspaceDir,
		terraformWorkspace: terraformWorkspace,
		run:                run,
		logger:             logger,
		jobLogger:          jobLogger,
		client:             client,
		cancellableCtx:     cancellableCtx,
	}, nil
}

// Cleanup is called after the job has been executed
func (p *PlanHandler) Cleanup(ctx context.Context) error {
	// Cleanup workspace
	return p.terraformWorkspace.close(ctx)
}

// OnError is called if the job returns an error while executing
func (p *PlanHandler) OnError(ctx context.Context, planErr error) {
	input := &jobclient.UpdatePlanInput{
		ID: p.run.PlanId,
	}

	if p.cancellableCtx.Err() != nil {
		p.jobLogger.Errorf("Plan canceled while in progress %s", failureIcon)
	} else {
		p.jobLogger.Errorf("Error occurred while executing plan %s", failureIcon)
		input.ErrorMessage = parseTfExecError(planErr)
	}

	// Flush all logs before updating plan state
	p.jobLogger.Flush()

	_, err := p.client.UpdatePlan(ctx, input)
	if err != nil {
		p.logger.Errorf("failed to update plan in database %v", err)
	}
}

// Execute will execute the job
func (p *PlanHandler) Execute(ctx context.Context) error {
	planID := p.run.PlanId

	tf, err := p.terraformWorkspace.init(ctx)
	if err != nil {
		return err
	}

	tmpDir, err := os.MkdirTemp("", "output")
	if err != nil {
		return fmt.Errorf("failed to create temp output directory %v", err)
	}
	defer os.RemoveAll(tmpDir)

	tfVarsFilePath, variablesIncludedInTFConfig, err := p.terraformWorkspace.createVarsFile()
	if err != nil {
		return fmt.Errorf("failed to process variables: %v", err)
	}

	if len(variablesIncludedInTFConfig) > 0 {
		// Update run variables with latest usage.
		if err = p.client.SetVariablesIncludedInTFConfig(ctx, p.run.Metadata.Id, variablesIncludedInTFConfig); err != nil {
			return fmt.Errorf("failed to set variables included in tfconfig: %v", err)
		}
	}

	planOutputPath := fmt.Sprintf("%s/%s", tmpDir, planID)

	// To avoid compiler type problems, must build up a slice of PlanOptions before calling Plan
	planOptions := []tfexec.PlanOption{
		tfexec.Out(planOutputPath),
		tfexec.Destroy(p.run.IsDestroy),
		tfexec.VarFile(tfVarsFilePath),
		tfexec.Refresh(p.run.Refresh),
		tfexec.RefreshOnly(p.run.RefreshOnly),
	}
	for _, target := range p.run.TargetAddresses {
		planOptions = append(planOptions, tfexec.Target(target))
	}

	// Run Plan Cmd
	hasChanges, err := tf.Plan(p.cancellableCtx, planOptions...)

	if isCancellationError(err) {
		p.jobLogger.Infof("Terraform plan command gracefully exited due to job cancellation")
	} else if err != nil {
		// Return the error so the executor marks the job (and thus the plan node)
		// failed; it also invokes OnError to record the error message. Returning
		// nil here would let the job finish successfully despite the plan failing.
		return err
	}

	_, err = p.jobLogger.Write([]byte("\nPreparing plan output...\n"))
	if err != nil {
		return err
	}

	tf.SetStdout(nil)

	// Get plan
	planJSON, err := tf.ShowPlanFile(ctx, planOutputPath)
	if err != nil {
		errMsg := "failed to run show command on plan file %v"
		// log error here since job logger is not connected to stdout while running these commands
		p.jobLogger.Errorf(errMsg, err)
		return fmt.Errorf(errMsg, err)
	}

	// Provider schemas
	providerSchemasJSON, err := tf.ProvidersSchema(ctx)
	if err != nil {
		errMsg := "failed to run provider schema command: %v"
		// log error here since job logger is not connected to stdout while running these commands
		p.jobLogger.Errorf(errMsg, err)
		return fmt.Errorf(errMsg, err)
	}

	tf.SetStdout(p.jobLogger)

	// Use error group to upload plan cache and plan data in parallel
	eg := errgroup.Group{}

	eg.Go(func() error {
		// Upload plan cache
		planReader, err := os.Open(planOutputPath) // nosemgrep: gosec.G304-1
		if err != nil {
			return fmt.Errorf("failed to read plan output %v", err)
		}

		defer planReader.Close()

		if err = p.client.UploadPlanCache(ctx, planID, planReader); err != nil {
			return fmt.Errorf("failed to upload plan binary%v", err)
		}
		return nil
	})

	eg.Go(func() error {
		// A failed upload fails the job: the apply needs this exact file.
		return p.terraformWorkspace.uploadDependencyLockFile(ctx, planID)
	})

	eg.Go(func() error {
		if err = p.client.UploadPlanData(ctx, planID, planJSON, providerSchemasJSON); err != nil {
			// Log error and continue
			p.jobLogger.Errorf("failed to upload plan json output %v", err)
		}
		return nil
	})

	// Wait for both uploads to finish
	if err = eg.Wait(); err != nil {
		return err
	}

	// The plan node's status is derived from the job status (reported separately);
	// the runner records the plan's has_changes result.
	if p.cancellableCtx.Err() != nil {
		p.jobLogger.Write([]byte("\n"))
		p.jobLogger.Infof("Plan was canceled %s", failureIcon)
	} else {
		p.jobLogger.Write([]byte("\n"))
		p.jobLogger.Infof("Plan complete! %s", successIcon)
	}

	// Flush all logs before updating plan
	p.jobLogger.Flush()

	_, err = p.client.UpdatePlan(ctx, &jobclient.UpdatePlanInput{
		ID:         planID,
		HasChanges: hasChanges,
	})
	if err != nil {
		return fmt.Errorf("failed to update plan %v", err)
	}

	return nil
}
