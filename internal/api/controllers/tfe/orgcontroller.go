package tfe

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	gotfe "github.com/hashicorp/go-tfe"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/api/controllers"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/api/middleware"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/api/response"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/run"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

// EntitlementSettings represents the entitlements for a particular user
var EntitlementSettings = gotfe.Entitlements{
	ID:                    "1",
	Agents:                true,
	AuditLogging:          true,
	CostEstimation:        true,
	Operations:            true,
	PrivateModuleRegistry: true,
	SSO:                   true,
	Sentinel:              true,
	StateStorage:          true,
	Teams:                 true,
	VCSIntegrations:       true,
}

type orgController struct {
	respWriter        response.Writer
	jwtAuthMiddleware middleware.Handler
	logger            logger.Logger
	serviceCatalog    *services.Catalog
}

// NewOrgController creates an instance of orgController
func NewOrgController(
	logger logger.Logger,
	respWriter response.Writer,
	jwtAuthMiddleware middleware.Handler,
	serviceCatalog *services.Catalog,
) controllers.Controller {
	return &orgController{respWriter, jwtAuthMiddleware, logger, serviceCatalog}
}

// RegisterRoutes adds health routes to the router
func (c *orgController) RegisterRoutes(router chi.Router) {
	// Require JWT authentication
	router.Use(c.jwtAuthMiddleware)

	router.Get("/organizations/{organization}/entitlement-set", c.GetEntitlements)
	router.Get("/organizations/{organization}/runs/queue", c.GetRunQueue)
}

func (c *orgController) GetEntitlements(w http.ResponseWriter, r *http.Request) {
	c.respWriter.RespondWithJSONAPI(r.Context(), w, &EntitlementSettings, http.StatusOK)
}

func (c *orgController) GetRunQueue(w http.ResponseWriter, r *http.Request) {
	org := chi.URLParam(r, "organization")

	groupPath := convertOrgToGroupPath(org)

	model, err := c.serviceCatalog.FetchModel(r.Context(), trn.TypeGroup.Build(groupPath))
	if err != nil {
		c.respWriter.RespondWithError(r.Context(), w, err)
		return
	}

	group, ok := model.(*models.Group)
	if !ok {
		c.respWriter.RespondWithError(r.Context(), w, errors.New("expected group model type, got %T", model))
		return
	}

	sortBy := db.RunSortableFieldCreatedAtDesc
	result, err := c.serviceCatalog.RunService.GetRuns(r.Context(), &run.GetRunsInput{
		Sort:  &sortBy,
		Group: group,
	})
	if err != nil {
		c.respWriter.RespondWithError(r.Context(), w, err)
		return
	}

	var tfeRuns []*Run
	for _, run := range result.Runs {
		// The TFE run queue means "queued for execution capacity", which is exactly what the *_queued
		// statuses say: the run holds the workspace slot and its job exists. A run still waiting for the
		// slot has its own *_queuing status, so this filter excludes it without a second condition.
		if run.Status == models.RunPlanQueued || run.Status == models.RunApplyQueued {
			tfeRuns = append(tfeRuns, TharsisRunToRun(run))
		}
	}

	runQueue := RunQueue{
		Pagination: &gotfe.Pagination{
			CurrentPage: 1,
		},
		Items: tfeRuns,
	}

	c.respWriter.RespondWithPaginatedJSONAPI(r.Context(), w, runQueue, http.StatusOK)
}
