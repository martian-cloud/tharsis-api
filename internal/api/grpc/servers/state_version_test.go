package servers

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/gid"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models/types"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services"
	runsvc "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/run"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/workspace"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	pb "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/protos/gen"
)

// TestGetRunStateVersion covers the RPC the post-apply policy job uses to find the state version its
// own run produced, rather than reading the workspace's current one (which belongs to whichever run
// wrote state last).
func TestGetRunStateVersion(t *testing.T) {
	// Real UUIDs: a global ID embeds one, so FetchModel rejects placeholder strings before it ever
	// reaches the run service.
	runID := "5f9c4f27-9d47-4d8a-9b0a-3f4c1a2b3c4d"
	runGID := gid.ToGlobalID(types.RunModelType, runID)
	workspaceID := "8a1b2c3d-4e5f-4a6b-8c9d-0e1f2a3b4c5d"
	stateVersionID := "c3d4e5f6-7a8b-4c9d-8e1f-2a3b4c5d6e7f"
	now := time.Now().UTC()

	// newServer wires a catalog holding only the run service: Init registers fetchers as closures, so
	// the unused services are never dereferenced while resolving a run.
	newServer := func(t *testing.T, stateVersions []models.StateVersion) *StateVersionServer {
		mockRunService := runsvc.NewMockService(t)
		mockRunService.On("GetRunByID", mock.Anything, runID).Return(&models.Run{
			Metadata:    models.ResourceMetadata{ID: runID},
			WorkspaceID: workspaceID,
		}, nil)
		mockRunService.On("GetStateVersionsByRunIDs", mock.Anything, []string{runID}).Return(stateVersions, nil)

		catalog := &services.Catalog{RunService: mockRunService}
		catalog.Init(nil)

		return NewStateVersionServer(catalog)
	}

	t.Run("returns the run's state version", func(t *testing.T) {
		server := newServer(t, []models.StateVersion{
			{
				Metadata: models.ResourceMetadata{
					ID: stateVersionID,
					// The protobuf conversion dereferences both timestamps.
					CreationTimestamp:    &now,
					LastUpdatedTimestamp: &now,
				},
				WorkspaceID: workspaceID,
				RunID:       &runID,
				CreatedBy:   models.Actor{Subject: "job"},
			},
		})

		result, err := server.GetRunStateVersion(context.Background(), &pb.GetRunStateVersionRequest{RunId: runGID})
		require.NoError(t, err)

		// IDs cross the wire as global IDs, as everywhere else in this package.
		assert.Equal(t, gid.ToGlobalID(types.StateVersionModelType, stateVersionID), result.Metadata.Id)
		assert.Equal(t, gid.ToGlobalID(types.WorkspaceModelType, workspaceID), result.WorkspaceId)
		require.NotNil(t, result.RunId)
		assert.Equal(t, runGID, *result.RunId)
	})

	t.Run("reports not found when the run wrote no state", func(t *testing.T) {
		server := newServer(t, []models.StateVersion{})

		_, err := server.GetRunStateVersion(context.Background(), &pb.GetRunStateVersionRequest{RunId: runGID})
		require.Error(t, err)
		// ENotFound is what lets the caller treat "this run produced no state" as an expected outcome
		// instead of a failure; anything else must surface as an error.
		assert.Equal(t, errors.ENotFound, errors.ErrorCode(err))
	})
}

func TestGetCurrentWorkspaceOutputs(t *testing.T) {
	workspaceID := "8a1b2c3d-4e5f-4a6b-8c9d-0e1f2a3b4c5d"
	workspaceTRN := "trn:workspace:root/team/target"
	outputID := "c3d4e5f6-7a8b-4c9d-8e1f-2a3b4c5d6e7f"
	stateVersionID := "d4e5f6a7-8b9c-4d0e-8f1a-2b3c4d5e6f7a"
	now := time.Now().UTC()
	outputs := []models.StateVersionOutput{
		{
			Metadata: models.ResourceMetadata{
				ID:                   outputID,
				CreationTimestamp:    &now,
				LastUpdatedTimestamp: &now,
			},
			Name: "out",
		},
	}

	result := &workspace.CurrentWorkspaceOutputs{WorkspaceID: workspaceID, WorkspacePath: "root/team/target", StateVersionID: stateVersionID, Outputs: outputs}

	tests := []struct {
		name          string
		workspaceID   string
		result        *workspace.CurrentWorkspaceOutputs
		serviceErr    error
		expectErrCode errors.CodeType
	}{
		{
			name:        "returns the outputs by workspace GID",
			workspaceID: gid.ToGlobalID(types.WorkspaceModelType, workspaceID),
			result:      result,
		},
		{
			name:        "returns the outputs by workspace TRN",
			workspaceID: workspaceTRN,
			result:      result,
		},
		{
			name:        "returns no outputs and no state version when the workspace has no state",
			workspaceID: workspaceTRN,
			result:      &workspace.CurrentWorkspaceOutputs{WorkspaceID: workspaceID, WorkspacePath: "root/team/target"},
		},
		{
			name:          "returns the service error when the caller can't read outputs",
			workspaceID:   workspaceTRN,
			serviceErr:    errors.New("not found", errors.WithErrorCode(errors.ENotFound)),
			expectErrCode: errors.ENotFound,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			mockWorkspaces := db.NewMockWorkspaces(t)
			mockWorkspaces.On("GetWorkspaceByTRN", mock.Anything, workspaceTRN).
				Return(&models.Workspace{Metadata: models.ResourceMetadata{ID: workspaceID}}, nil).Maybe()

			mockWorkspaceService := workspace.NewMockService(t)
			mockWorkspaceService.On("GetCurrentWorkspaceOutputs", mock.Anything, workspaceID).Return(test.result, test.serviceErr)

			catalog := &services.Catalog{WorkspaceService: mockWorkspaceService}
			catalog.Init(&db.Client{Workspaces: mockWorkspaces})

			ctx := auth.WithCaller(context.Background(), auth.NewMockCaller(t))

			response, err := NewStateVersionServer(catalog).GetCurrentWorkspaceOutputs(ctx, &pb.GetCurrentWorkspaceOutputsRequest{WorkspaceId: test.workspaceID})

			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err))
				return
			}

			require.NoError(t, err)
			assert.Equal(t, gid.ToGlobalID(types.WorkspaceModelType, workspaceID), response.WorkspaceId)
			assert.Equal(t, "root/team/target", response.WorkspacePath)

			if test.result.StateVersionID == "" {
				assert.Nil(t, response.StateVersionId)
				assert.Empty(t, response.StateVersionOutputs)
				return
			}

			assert.Equal(t, gid.ToGlobalID(types.StateVersionModelType, stateVersionID), response.GetStateVersionId())
			require.Len(t, response.StateVersionOutputs, 1)
			assert.Equal(t, gid.ToGlobalID(types.StateVersionOutputModelType, outputID), response.StateVersionOutputs[0].Metadata.Id)
		})
	}
}
