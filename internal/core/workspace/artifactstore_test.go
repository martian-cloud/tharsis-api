package workspace

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/aws/smithy-go/ptr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/objectstore"
)

var (
	errNotFound = errors.New(
		"not Found",
		errors.WithErrorCode(errors.ENotFound))
	errInternal = errors.New(
		"internal Error",
		errors.WithErrorCode(errors.EInternal))
)

type fakeWriterAt struct {
	w io.Writer
}

func (fw fakeWriterAt) WriteAt(p []byte, _ int64) (n int, err error) {
	// Ignore offset
	return fw.w.Write(p)
}

func TestDownloadConfigurationVersion(t *testing.T) {
	// Test cases
	tests := []struct {
		name          string
		expectContent string
		retErr        error
		expectErrCode errors.CodeType
	}{
		{
			name:          "success",
			expectContent: "test payload",
		},
		{
			name:          "not found",
			retErr:        errNotFound,
			expectErrCode: errors.ENotFound,
		},
		{
			name:          "internal error",
			retErr:        errInternal,
			expectErrCode: errors.EInternal,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockResult := func(_ context.Context, _ string, w io.WriterAt, _ *objectstore.DownloadOptions) error {
				if test.retErr != nil {
					return test.retErr
				}

				_, _ = w.WriteAt([]byte("test payload"), 0)

				return nil
			}

			mockObjectStore := objectstore.MockObjectStore{}

			var buf bytes.Buffer
			writer := fakeWriterAt{w: &buf}

			key := "workspaces/ws-1/configuration_versions/cv-key.tar.gz"
			cv := models.ConfigurationVersion{Metadata: models.ResourceMetadata{ID: "1"}, WorkspaceID: "ws-1", ObjectStoreKey: key}

			mockObjectStore.On("DownloadObject", mock.Anything, key, writer, mock.Anything).Return(mockResult)

			err := NewArtifactStore(&mockObjectStore, nil).DownloadConfigurationVersion(ctx, &cv, writer)
			if err != nil {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err), "Unexpected error occurred")
				return
			}

			mockObjectStore.AssertExpectations(t)

			assert.Equal(t, test.expectContent, buf.String())
		})
	}
}

func TestDownloadStateVersion(t *testing.T) {
	// Test cases
	tests := []struct {
		name          string
		expectContent string
		retErr        error
		expectErrCode errors.CodeType
	}{
		{
			name:          "success",
			expectContent: "test payload",
		},
		{
			name:          "not found",
			retErr:        errNotFound,
			expectErrCode: errors.ENotFound,
		},
		{
			name:          "internal error",
			retErr:        errInternal,
			expectErrCode: errors.EInternal,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockResult := func(_ context.Context, _ string, w io.WriterAt, _ *objectstore.DownloadOptions) error {
				if test.retErr != nil {
					return test.retErr
				}

				_, _ = w.WriteAt([]byte("test payload"), 0)

				return nil
			}

			mockObjectStore := objectstore.MockObjectStore{}

			var buf bytes.Buffer
			writer := fakeWriterAt{w: &buf}

			key := "workspaces/ws-1/state_versions/sv-key.json"
			sv := models.StateVersion{Metadata: models.ResourceMetadata{ID: "1"}, WorkspaceID: "ws-1", ObjectStoreKey: key}

			mockObjectStore.On("DownloadObject", mock.Anything, key, writer, mock.Anything).Return(mockResult)

			err := NewArtifactStore(&mockObjectStore, nil).DownloadStateVersion(ctx, &sv, writer)
			if err != nil {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err), "Unexpected error occurred")
				return
			}

			mockObjectStore.AssertExpectations(t)

			assert.Equal(t, test.expectContent, buf.String())
		})
	}
}

func TestGetStateVersion(t *testing.T) {
	// Test cases
	tests := []struct {
		name          string
		expectContent string
		retErr        error
		expectErrCode errors.CodeType
	}{
		{
			name:          "success",
			expectContent: "test payload",
		},
		{
			name:          "not found",
			retErr:        errNotFound,
			expectErrCode: errors.ENotFound,
		},
		{
			name:          "internal error",
			retErr:        errInternal,
			expectErrCode: errors.EInternal,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockObjectStore := objectstore.MockObjectStore{}

			key := "workspaces/ws-1/state_versions/sv-key.json"
			sv := models.StateVersion{Metadata: models.ResourceMetadata{ID: "1"}, WorkspaceID: "ws-1", ObjectStoreKey: key}

			mockObjectStore.On("GetObjectStream", mock.Anything, key, mock.Anything).Return(&objectstore.GetObjectStreamOutput{Body: io.NopCloser(strings.NewReader("test payload"))}, test.retErr)

			resp, err := NewArtifactStore(&mockObjectStore, nil).GetStateVersion(ctx, &sv)
			if err != nil {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err), "Unexpected error occurred")
				return
			}
			defer resp.Close()

			mockObjectStore.AssertExpectations(t)

			buf, err := io.ReadAll(resp)
			assert.Nil(t, err, fmt.Sprintf("Unexpected error occurred: %v", err))
			assert.Equal(t, test.expectContent, string(buf))
		})
	}
}

func TestDownloadPlanCache(t *testing.T) {
	// Test cases
	tests := []struct {
		name          string
		expectContent string
		retErr        error
		expectErrCode errors.CodeType
	}{
		{
			name:          "success",
			expectContent: "test payload",
		},
		{
			name:          "not found",
			retErr:        errNotFound,
			expectErrCode: errors.ENotFound,
		},
		{
			name:          "internal error",
			retErr:        errInternal,
			expectErrCode: errors.EInternal,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockResult := func(_ context.Context, _ string, w io.WriterAt, _ *objectstore.DownloadOptions) error {
				if test.retErr != nil {
					return test.retErr
				}

				_, _ = w.WriteAt([]byte("test payload"), 0)

				return nil
			}

			mockObjectStore := objectstore.MockObjectStore{}

			var buf bytes.Buffer
			writer := fakeWriterAt{w: &buf}

			key := fmt.Sprintf("workspaces/%s/runs/%s/plan/%s", "ws-1", "run-1", "plan-1")
			run := models.Run{
				Metadata:    models.ResourceMetadata{ID: "run-1"},
				WorkspaceID: "ws-1",
				Plan:        models.Plan{ID: "plan-1", CacheObjectStoreKey: ptr.String(key)},
			}
			mockObjectStore.On("DownloadObject", mock.Anything, key, writer, mock.Anything).Return(mockResult)

			err := NewArtifactStore(&mockObjectStore, nil).DownloadPlanCache(ctx, &run, writer)
			if err != nil {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err), "Unexpected error occurred")
				return
			}

			mockObjectStore.AssertExpectations(t)

			assert.Equal(t, test.expectContent, buf.String())
		})
	}
}

func TestUploadConfigurationVersion(t *testing.T) {
	tests := []struct {
		name          string
		retErr        error
		expectErrCode errors.CodeType
	}{
		{
			name: "success",
		},
		{
			name:          "internal error",
			retErr:        errInternal,
			expectErrCode: errors.EInternal,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			buf := bytes.NewBufferString("test data")
			cv := models.ConfigurationVersion{Metadata: models.ResourceMetadata{ID: "1"}, WorkspaceID: "ws-1"}

			mockObjectStore := objectstore.MockObjectStore{}
			mockObjectStore.On("UploadObject", mock.Anything, mock.Anything, mock.Anything).Return(test.retErr)

			mockRefs := db.NewMockObjectStoreRefs(t)
			if test.retErr == nil {
				mockRefs.On("LinkRef", mock.Anything, mock.Anything, db.ObjectStoreRefOwnerConfigurationVersion, cv.Metadata.ID).Return(nil)
			}

			retainFn, key, err := NewArtifactStore(&mockObjectStore, mockRefs).UploadConfigurationVersion(ctx, &cv, buf)
			if err != nil {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err), "Unexpected error occurred")
				return
			}

			assert.NotNil(t, retainFn)
			assert.NotEmpty(t, key)
			assert.NoError(t, retainFn(ctx, cv.Metadata.ID))
		})
	}
}

func TestUploadStateVersion(t *testing.T) {
	tests := []struct {
		name          string
		retErr        error
		expectErrCode errors.CodeType
	}{
		{
			name: "success",
		},
		{
			name:          "internal error",
			retErr:        errInternal,
			expectErrCode: errors.EInternal,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			buf := bytes.NewBufferString("test data")
			sv := models.StateVersion{Metadata: models.ResourceMetadata{ID: "1"}, WorkspaceID: "ws-1"}

			mockObjectStore := objectstore.MockObjectStore{}
			mockObjectStore.On("UploadObject", mock.Anything, mock.Anything, mock.Anything).Return(test.retErr)

			mockRefs := db.NewMockObjectStoreRefs(t)
			if test.retErr == nil {
				mockRefs.On("LinkRef", mock.Anything, mock.Anything, db.ObjectStoreRefOwnerStateVersion, sv.Metadata.ID).Return(nil)
			}

			retainFn, key, err := NewArtifactStore(&mockObjectStore, mockRefs).UploadStateVersion(ctx, &sv, buf)
			if err != nil {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err), "Unexpected error occurred")
				return
			}

			assert.NotNil(t, retainFn)
			assert.NotEmpty(t, key)
			assert.NoError(t, retainFn(ctx, sv.Metadata.ID))
		})
	}
}

// TestUploadStateVersionJSON verifies the JSON rendering lands under the workspace's state_versions
// prefix with a .json suffix — a distinct key from the raw state, so the two artifacts never collide —
// and is retained against the state version so it is collected with it.
func TestUploadStateVersionJSON(t *testing.T) {
	tests := []struct {
		name          string
		retErr        error
		expectErrCode errors.CodeType
	}{
		{
			name: "success",
		},
		{
			name:          "internal error",
			retErr:        errInternal,
			expectErrCode: errors.EInternal,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			buf := bytes.NewBufferString(`{"format_version":"1.0"}`)
			sv := models.StateVersion{Metadata: models.ResourceMetadata{ID: "1"}, WorkspaceID: "ws-1"}

			var uploadedKey string
			mockObjectStore := objectstore.MockObjectStore{}
			mockObjectStore.On("UploadObject", mock.Anything, mock.Anything, mock.Anything).
				Run(func(args mock.Arguments) {
					uploadedKey = args.Get(1).(string)
				}).Return(test.retErr)

			mockRefs := db.NewMockObjectStoreRefs(t)
			if test.retErr == nil {
				mockRefs.On("LinkRef", mock.Anything, mock.Anything, db.ObjectStoreRefOwnerStateVersion, sv.Metadata.ID).Return(nil)
			}

			retainFn, key, err := NewArtifactStore(&mockObjectStore, mockRefs).UploadStateVersionJSON(ctx, &sv, buf)
			if err != nil {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err), "Unexpected error occurred")
				return
			}

			assert.NotNil(t, retainFn)
			assert.Equal(t, uploadedKey, key)
			assert.True(t, strings.HasPrefix(key, "workspaces/ws-1/state_versions/"), "unexpected key %q", key)
			assert.True(t, strings.HasSuffix(key, ".json"), "unexpected key %q", key)
			assert.NoError(t, retainFn(ctx, sv.Metadata.ID))
		})
	}
}

// TestUploadPolicyCheckPolicyMessages verifies a policy's violation messages land under the run's
// policy_messages prefix with a fresh key per upload, retained against the run so they are collected
// with it.
func TestUploadPolicyCheckPolicyMessages(t *testing.T) {
	tests := []struct {
		name          string
		retErr        error
		expectErrCode errors.CodeType
	}{
		{
			name: "success",
		},
		{
			name:          "internal error",
			retErr:        errInternal,
			expectErrCode: errors.EInternal,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			run := models.Run{
				Metadata:    models.ResourceMetadata{ID: "1"},
				WorkspaceID: "ws-1",
			}
			prefix := fmt.Sprintf("workspaces/%s/runs/%s/policy_messages/", run.WorkspaceID, run.Metadata.ID)

			buf := bytes.NewBufferString(`["denied by rule X"]`)
			mockObjectStore := objectstore.MockObjectStore{}
			mockObjectStore.On("UploadObject", mock.Anything, mock.Anything, mock.Anything).Return(test.retErr)

			mockRefs := db.NewMockObjectStoreRefs(t)
			if test.retErr == nil {
				mockRefs.On("LinkRef", mock.Anything, mock.Anything, db.ObjectStoreRefOwnerRun, run.Metadata.ID).Return(nil)
			}

			store := NewArtifactStore(&mockObjectStore, mockRefs)
			retainFn, key, err := store.UploadPolicyCheckPolicyMessages(ctx, &run, buf)
			if err != nil {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err), "Unexpected error occurred")
				return
			}

			assert.NotNil(t, retainFn)
			assert.True(t, strings.HasPrefix(key, prefix), "key %q should be under %q", key, prefix)
			assert.True(t, strings.HasSuffix(key, ".json"), "key %q should be a .json object", key)
			assert.NoError(t, retainFn(ctx, run.Metadata.ID))

			// A second upload for the same run gets its own object, so a re-evaluated check cannot
			// overwrite messages a reader may still be streaming.
			_, secondKey, err := store.UploadPolicyCheckPolicyMessages(ctx, &run, bytes.NewBufferString("[]"))
			require.NoError(t, err)
			assert.NotEqual(t, key, secondKey)
		})
	}
}

func TestUploadPlanCache(t *testing.T) {
	tests := []struct {
		name          string
		retErr        error
		expectErrCode errors.CodeType
	}{
		{
			name: "success",
		},
		{
			name:          "internal error",
			retErr:        errInternal,
			expectErrCode: errors.EInternal,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			run := models.Run{
				Metadata:    models.ResourceMetadata{ID: "1"},
				WorkspaceID: "ws-1",
				Plan:        models.Plan{ID: "plan-1"},
			}
			key := fmt.Sprintf("workspaces/%s/runs/%s/plan/%s", run.WorkspaceID, run.Metadata.ID, run.Plan.GetID())

			buf := bytes.NewBufferString("test data")
			mockObjectStore := objectstore.MockObjectStore{}
			mockObjectStore.On("UploadObject", mock.Anything, mock.Anything, mock.Anything).Return(test.retErr)

			mockRefs := db.NewMockObjectStoreRefs(t)
			if test.retErr == nil {
				mockRefs.On("LinkRef", mock.Anything, key, db.ObjectStoreRefOwnerRun, run.Metadata.ID).Return(nil)
			}

			retainFn, retKey, err := NewArtifactStore(&mockObjectStore, mockRefs).UploadPlanCache(ctx, &run, buf)
			if err != nil {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err), "Unexpected error occurred")
				return
			}

			assert.NotNil(t, retainFn)
			assert.Equal(t, key, retKey)
			assert.NoError(t, retainFn(ctx, run.Metadata.ID))
		})
	}
}

func TestUploadPlanDependencyLockFile(t *testing.T) {
	tests := []struct {
		name          string
		retErr        error
		expectErrCode errors.CodeType
	}{
		{
			name: "success",
		},
		{
			name:          "internal error",
			retErr:        errInternal,
			expectErrCode: errors.EInternal,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			run := models.Run{Metadata: models.ResourceMetadata{ID: "run-1"}, WorkspaceID: "ws-1"}

			var uploadedKey string
			mockObjectStore := objectstore.NewMockObjectStore(t)
			mockObjectStore.On("UploadObject", mock.Anything, mock.Anything, mock.Anything).
				Run(func(args mock.Arguments) {
					uploadedKey = args.Get(1).(string)
				}).Return(test.retErr)

			mockRefs := db.NewMockObjectStoreRefs(t)
			if test.retErr == nil {
				mockRefs.On("LinkRef", mock.Anything, mock.Anything, db.ObjectStoreRefOwnerRun, run.Metadata.ID).Return(nil)
			}

			store := NewArtifactStore(mockObjectStore, mockRefs)
			retainFn, key, err := store.UploadPlanDependencyLockFile(ctx, &run, bytes.NewBufferString("# lock"))
			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err))
				return
			}
			require.NoError(t, err)

			assert.Equal(t, uploadedKey, key)
			assert.True(t, strings.HasPrefix(key, "workspaces/ws-1/runs/run-1/plan/"), "unexpected key %q", key)
			assert.True(t, strings.HasSuffix(key, ".lock.hcl"), "unexpected key %q", key)
			assert.NoError(t, retainFn(ctx, run.Metadata.ID))

			// Each upload gets a fresh key.
			_, secondKey, err := store.UploadPlanDependencyLockFile(ctx, &run, bytes.NewBufferString("# lock"))
			require.NoError(t, err)
			assert.NotEqual(t, key, secondKey)
		})
	}
}

func TestGetDependencyLockFile(t *testing.T) {
	key := "workspaces/ws-1/runs/run-1/plan/abc.lock.hcl"

	type testCase struct {
		name            string
		retErr          error
		expectErrorCode errors.CodeType
	}

	testCases := []testCase{
		{
			name: "returns the lock file",
		},
		{
			// Otherwise the runner would read a missing object as "no lock file".
			name:            "a missing object is data loss, not not-found",
			retErr:          errNotFound,
			expectErrorCode: errors.EDataLoss,
		},
		{
			name:            "other errors are returned as is",
			retErr:          errInternal,
			expectErrorCode: errors.EInternal,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			mockObjectStore := objectstore.NewMockObjectStore(t)
			var output *objectstore.GetObjectStreamOutput
			if test.retErr == nil {
				output = &objectstore.GetObjectStreamOutput{Body: io.NopCloser(strings.NewReader("# lock"))}
			}
			mockObjectStore.On("GetObjectStream", mock.Anything, key, mock.Anything).Return(output, test.retErr)

			body, err := NewArtifactStore(mockObjectStore, nil).GetDependencyLockFile(context.Background(), key)
			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				return
			}
			require.NoError(t, err)
			defer body.Close()

			buf, err := io.ReadAll(body)
			require.NoError(t, err)
			assert.Equal(t, "# lock", string(buf))
		})
	}
}
