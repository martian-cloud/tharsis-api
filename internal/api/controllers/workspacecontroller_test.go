package controllers

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/api/response"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/gid"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models/types"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services"
	workspaceservice "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/workspace"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
)

func newWorkspaceControllerRouter(svc workspaceservice.Service) chi.Router {
	testLogger, _ := logger.NewForTest()
	router := chi.NewRouter()
	NewWorkspaceController(testLogger, response.NewWriter(testLogger), passthroughMiddleware, &services.Catalog{WorkspaceService: svc}).RegisterRoutes(router)
	return router
}

func TestWorkspaceController_DownloadDependencyLockFile(t *testing.T) {
	workspaceID := "a0eebc99-9c0b-4ef8-bb6d-6bb9bd380a11"
	path := "/workspaces/" + gid.ToGlobalID(types.WorkspaceModelType, workspaceID) + "/dependency_lock_file"

	t.Run("streams the lock file", func(t *testing.T) {
		svc := workspaceservice.NewMockService(t)
		svc.On("GetDependencyLockFile", mock.Anything, workspaceID).Return(io.NopCloser(strings.NewReader("lock")), nil)

		rec := httptest.NewRecorder()
		newWorkspaceControllerRouter(svc).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))

		assert.Equal(t, http.StatusOK, rec.Code)
		assert.Equal(t, "lock", rec.Body.String())
	})

	t.Run("a workspace without a lock file is not found", func(t *testing.T) {
		svc := workspaceservice.NewMockService(t)
		svc.On("GetDependencyLockFile", mock.Anything, workspaceID).
			Return(nil, errors.New("workspace has no dependency lock file", errors.WithErrorCode(errors.ENotFound)))

		rec := httptest.NewRecorder()
		newWorkspaceControllerRouter(svc).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))

		assert.Equal(t, http.StatusNotFound, rec.Code)
	})
}
