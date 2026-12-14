package controllers

import (
	"context"
	"io"
	"net/http"

	"github.com/go-chi/chi/v5"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/api/middleware"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/api/response"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/gid"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
)

type workspaceController struct {
	respWriter        response.Writer
	jwtAuthMiddleware middleware.Handler
	logger            logger.Logger
	serviceCatalog    *services.Catalog
}

// NewWorkspaceController creates an instance of workspaceController
func NewWorkspaceController(
	logger logger.Logger,
	respWriter response.Writer,
	jwtAuthMiddleware middleware.Handler,
	serviceCatalog *services.Catalog,
) Controller {
	return &workspaceController{
		respWriter:        respWriter,
		jwtAuthMiddleware: jwtAuthMiddleware,
		logger:            logger,
		serviceCatalog:    serviceCatalog,
	}
}

// RegisterRoutes adds routes to the router
func (c *workspaceController) RegisterRoutes(router chi.Router) {
	router.Use(c.jwtAuthMiddleware)

	router.Get("/workspaces/{id}/dependency_lock_file", c.DownloadDependencyLockFile)
}

func (c *workspaceController) DownloadDependencyLockFile(w http.ResponseWriter, r *http.Request) {
	workspaceID := gid.FromGlobalID(chi.URLParam(r, "id"))

	reader, err := c.serviceCatalog.WorkspaceService.GetDependencyLockFile(r.Context(), workspaceID)
	if err != nil {
		c.respWriter.RespondWithError(r.Context(), w, err)
		return
	}

	writeDependencyLockFile(r.Context(), w, c.logger, reader)
}

func writeDependencyLockFile(ctx context.Context, w http.ResponseWriter, logger logger.Logger, reader io.ReadCloser) {
	defer reader.Close()

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	// Headers are already sent once copying starts, so a failure can only be logged.
	if _, err := io.Copy(w, reader); err != nil {
		logger.WithContextFields(ctx).Infof("Failed to write dependency lock file response: %v", err)
	}
}
