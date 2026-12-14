package commands

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/run/engine/store"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/run/engine/types"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/workspace"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/workspace/inventory"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
)

const testLockFile = `provider "registry.terraform.io/hashicorp/aws" {
  version = "5.31.0"
}
`

func TestUploadPlanDependencyLockFile_Prepare(t *testing.T) {
	ctx := context.Background()

	run := &models.Run{
		Metadata: models.ResourceMetadata{ID: "run-1"},
		Plan:     models.Plan{ID: "plan-1"},
	}

	newCmd := func(runs db.Runs, artifactStore workspace.ArtifactStore, body string) *UploadPlanDependencyLockFile {
		return &UploadPlanDependencyLockFile{
			dbClient:      &db.Client{Runs: runs},
			artifactStore: artifactStore,
			in:            &UploadPlanDependencyLockFileInput{PlanID: "plan-1", Body: strings.NewReader(body)},
		}
	}

	t.Run("uploads a valid lock file", func(t *testing.T) {
		mockRuns := db.NewMockRuns(t)
		mockRuns.On("GetRunByNodeID", ctx, "plan-1").Return(run, nil)

		var uploaded []byte
		retainFn := db.RetainObjectRefFunc(func(_ context.Context, _ string) error { return nil })
		mockArtifactStore := workspace.NewMockArtifactStore(t)
		mockArtifactStore.On("UploadPlanDependencyLockFile", ctx, run, mock.Anything).
			Run(func(args mock.Arguments) {
				uploaded, _ = io.ReadAll(args.Get(2).(io.Reader))
			}).
			Return(retainFn, "plan/lock", nil).Once()

		cmd := newCmd(mockRuns, mockArtifactStore, testLockFile)
		require.NoError(t, cmd.Prepare(ctx))
		assert.Equal(t, "run-1", cmd.runID)
		assert.Equal(t, "plan/lock", cmd.key)
		assert.NotNil(t, cmd.retainFn)
		assert.Equal(t, testLockFile, string(uploaded))
	})

	t.Run("invalid lock file is rejected before anything is uploaded", func(t *testing.T) {
		cmd := newCmd(db.NewMockRuns(t), workspace.NewMockArtifactStore(t), "not = [valid")
		err := cmd.Prepare(ctx)
		assert.Equal(t, errors.EInvalid, errors.ErrorCode(err))
	})

	t.Run("oversized lock file is rejected", func(t *testing.T) {
		body := testLockFile + "#" + string(bytes.Repeat([]byte("x"), inventory.MaxDependencyLockFileSize)) + "\n"
		cmd := newCmd(db.NewMockRuns(t), workspace.NewMockArtifactStore(t), body)
		err := cmd.Prepare(ctx)
		assert.Equal(t, errors.ETooLarge, errors.ErrorCode(err))
	})

	t.Run("missing run yields not found", func(t *testing.T) {
		mockRuns := db.NewMockRuns(t)
		mockRuns.On("GetRunByNodeID", ctx, "plan-1").Return(nil, nil)

		err := newCmd(mockRuns, workspace.NewMockArtifactStore(t), testLockFile).Prepare(ctx)
		assert.Equal(t, errors.ENotFound, errors.ErrorCode(err))
	})

	t.Run("upload error is returned", func(t *testing.T) {
		mockRuns := db.NewMockRuns(t)
		mockRuns.On("GetRunByNodeID", ctx, "plan-1").Return(run, nil)

		mockArtifactStore := workspace.NewMockArtifactStore(t)
		mockArtifactStore.On("UploadPlanDependencyLockFile", ctx, run, mock.Anything).
			Return(db.RetainObjectRefFunc(nil), "", errors.New("s3 error"))

		err := newCmd(mockRuns, mockArtifactStore, testLockFile).Prepare(ctx)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "s3 error")
	})
}

func TestUploadPlanDependencyLockFile_Execute(t *testing.T) {
	ctx := context.Background()

	t.Run("records the key on a running plan and links the object", func(t *testing.T) {
		run := &models.Run{
			Metadata: models.ResourceMetadata{ID: "run-1"},
			Plan:     models.Plan{ID: "plan-1", Status: models.PlanRunning},
		}
		runStore := store.NewRunStore(&db.Client{})
		runStore.AddRun(run)

		mockRefs := db.NewMockObjectStoreRefs(t)
		mockRefs.On("LinkRef", mock.Anything, "plan/lock", db.ObjectStoreRefOwnerRun, "run-1").Return(nil)

		cmd := &UploadPlanDependencyLockFile{runID: "run-1", key: "plan/lock", retainFn: makePlanLinkFunc(mockRefs, "plan/lock")}
		require.NoError(t, cmd.Execute(ctx, &types.ExecuteInput{RunStore: runStore}))

		require.NotNil(t, run.Plan.DependencyLockFileObjectStoreKey)
		assert.Equal(t, "plan/lock", *run.Plan.DependencyLockFileObjectStoreKey)

		changed, err := runStore.GetChangedNodeIDsForRun("run-1")
		require.NoError(t, err)
		assert.Equal(t, []string{"plan-1"}, changed)
	})

	t.Run("plan that is no longer running is rejected", func(t *testing.T) {
		run := &models.Run{
			Metadata: models.ResourceMetadata{ID: "run-1"},
			Plan:     models.Plan{ID: "plan-1", Status: models.PlanFinished},
		}
		runStore := store.NewRunStore(&db.Client{})
		runStore.AddRun(run)

		// No retain expectation: linking must not happen.
		cmd := &UploadPlanDependencyLockFile{runID: "run-1", key: "plan/lock", retainFn: makePlanLinkFunc(db.NewMockObjectStoreRefs(t), "plan/lock")}
		err := cmd.Execute(ctx, &types.ExecuteInput{RunStore: runStore})
		assert.Equal(t, errors.EInvalid, errors.ErrorCode(err))
		assert.Nil(t, run.Plan.DependencyLockFileObjectStoreKey)
	})

	t.Run("link error is returned", func(t *testing.T) {
		run := &models.Run{
			Metadata: models.ResourceMetadata{ID: "run-1"},
			Plan:     models.Plan{ID: "plan-1", Status: models.PlanRunning},
		}
		runStore := store.NewRunStore(&db.Client{})
		runStore.AddRun(run)

		cmd := &UploadPlanDependencyLockFile{
			runID:    "run-1",
			key:      "plan/lock",
			retainFn: func(_ context.Context, _ string) error { return errors.New("link error") },
		}
		err := cmd.Execute(ctx, &types.ExecuteInput{RunStore: runStore})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "link error")
	})
}
