package tools

import (
	"context"
	"testing"
	"time"

	"github.com/aws/smithy-go/ptr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/gid"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models/types"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services"
	runservice "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/run"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
)

func TestGetRunHandler(t *testing.T) {
	runID := gid.ToGlobalID(types.RunModelType, "550e8400-e29b-41d4-a716-446655440000")
	planJobID := "6ba7b810-9dad-11d1-80b4-00c04fd430c8"
	applyJobID := "6ba7b811-9dad-11d1-80b4-00c04fd430c8"
	now := time.Now()

	type testCase struct {
		name        string
		runModel    *models.Run
		returnErr   error
		expectError bool
		validate    func(*testing.T, getRunOutput)
	}

	tests := []testCase{
		{
			name: "successful run retrieval",
			runModel: &models.Run{
				Metadata:         models.ResourceMetadata{ID: gid.FromGlobalID(runID)},
				Status:           models.RunApplied,
				CreatedBy:        models.Actor{Subject: "user@example.com"},
				TerraformVersion: "1.5.0",
				Plan:             models.Plan{HasChanges: true},
			},
			validate: func(t *testing.T, output getRunOutput) {
				assert.Equal(t, models.RunApplied, output.Run.Status)
				assert.Equal(t, "user@example.com", output.Run.CreatedBy)
				assert.Equal(t, "1.5.0", output.Run.TerraformVersion)
				assert.True(t, output.Run.HasChanges)
				assert.Nil(t, output.Run.Plan.LatestJobID)
				assert.Nil(t, output.Run.Apply)
			},
		},
		{
			name: "plan and apply latest job IDs are global IDs",
			runModel: &models.Run{
				Metadata: models.ResourceMetadata{ID: gid.FromGlobalID(runID)},
				Status:   models.RunApplying,
				Plan:     models.Plan{Status: models.PlanFinished, LatestJobID: &planJobID},
				Apply:    &models.Apply{Status: models.ApplyRunning, LatestJobID: &applyJobID},
			},
			validate: func(t *testing.T, output getRunOutput) {
				assert.Equal(t, gid.ToGlobalID(types.JobModelType, planJobID), *output.Run.Plan.LatestJobID)
				assert.Equal(t, gid.ToGlobalID(types.JobModelType, applyJobID), *output.Run.Apply.LatestJobID)
			},
		},
		{
			name: "apply that hasn't started doesn't report its trigger",
			runModel: &models.Run{
				Metadata:  models.ResourceMetadata{ID: gid.FromGlobalID(runID)},
				Status:    models.RunPlanning,
				AutoApply: true,
				Apply:     &models.Apply{Status: models.ApplyCreated, TriggeredBy: &models.Actor{Subject: "user@example.com"}},
			},
			validate: func(t *testing.T, output getRunOutput) {
				assert.Empty(t, output.Run.Apply.TriggeredBy)
			},
		},
		{
			name: "apply that has started reports its trigger",
			runModel: &models.Run{
				Metadata:  models.ResourceMetadata{ID: gid.FromGlobalID(runID)},
				Status:    models.RunApplying,
				AutoApply: true,
				Apply:     &models.Apply{Status: models.ApplyRunning, TriggeredBy: &models.Actor{Subject: "user@example.com"}},
			},
			validate: func(t *testing.T, output getRunOutput) {
				assert.Equal(t, "user@example.com", output.Run.Apply.TriggeredBy)
			},
		},
		{
			name:        "run not found",
			returnErr:   errors.New("not found"),
			expectError: true,
		},
		{
			name: "run with optional fields",
			runModel: &models.Run{
				Metadata:               models.ResourceMetadata{ID: gid.FromGlobalID(runID)},
				Status:                 models.RunCanceled,
				ModuleSource:           ptr.String("registry.terraform.io/hashicorp/aws"),
				ModuleVersion:          ptr.String("5.0.0"),
				ForceCanceledBy:        &models.Actor{Subject: "admin@example.com"},
				ForceCanceled:          true,
				ForceCancelAvailableAt: &now,
				TargetAddresses:        []string{"aws_instance.example"},
			},
			validate: func(t *testing.T, output getRunOutput) {
				assert.Equal(t, models.RunCanceled, output.Run.Status)
				assert.Equal(t, "registry.terraform.io/hashicorp/aws", *output.Run.ModuleSource)
				assert.Equal(t, "5.0.0", *output.Run.ModuleVersion)
				assert.Equal(t, "admin@example.com", *output.Run.ForceCanceledBy)
				assert.True(t, output.Run.ForceCanceled)
				assert.Len(t, output.Run.TargetAddresses, 1)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mockRunService := runservice.NewMockService(t)
			mockRunService.On("GetRunByID", mock.Anything, gid.FromGlobalID(runID)).Return(tt.runModel, tt.returnErr)

			catalog := &services.Catalog{RunService: mockRunService}
			catalog.Init(nil)

			_, handler := GetRun(&ToolContext{servicesCatalog: catalog})
			_, output, err := handler(context.Background(), nil, getRunInput{ID: runID})

			if tt.expectError {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)
				if tt.validate != nil {
					tt.validate(t, output)
				}
			}
		})
	}
}
