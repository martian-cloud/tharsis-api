// Package api package
package api

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/cors"
	httpSwagger "github.com/swaggo/http-swagger"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/api/controllers"
	tfecontrollers "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/api/controllers/tfe"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/api/graphql"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/api/graphql/resolver"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/api/middleware"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/api/response"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/apiserver/config"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth/usersession"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/sign"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/mcp"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/plugin"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/tfe"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/ui"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/universalsearch"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
)

var (
	tfpAPIEndpointHeader  = "TFP-API-Version"
	tfpAPIEndpointVersion = "2.5.0"

	tfeBasePath    = "/tfe"
	tfeVersionPath = "/v2"
)

// BuildRouter builds the http router for the API server
func BuildRouter(
	ctx context.Context,
	cfg *config.Config,
	logger logger.Logger,
	respWriter response.Writer,
	pluginCatalog *plugin.Catalog,
	authenticator auth.Authenticator,
	openIDConfigFetcher auth.OpenIDConfigFetcher,
	serviceCatalog *services.Catalog,
	searchManager universalsearch.Manager,
	userSessionManager usersession.Manager,
	jwtKeyManager sign.JWTKeyManager,
	checkpointKeyManager sign.CheckpointKeyManager,
	outboundHTTPClient *http.Client,
	apiVersion string,
) (chi.Router, error) {
	resolverState := resolver.State{
		Config:         cfg,
		Logger:         logger,
		ServiceCatalog: serviceCatalog,
		SearchManager:  searchManager,
	}

	// The connection timeout will use the same timeout as the session refresh token to ensure that a graphql subscription
	// cannot persist longer than the refresh token duration
	maxSubscriptionDuration := time.Duration(cfg.UserSessionRefreshTokenExpirationMinutes) * time.Minute

	allowedOrigins := strings.Split(cfg.CorsAllowedOrigins, ",")
	for i, part := range allowedOrigins {
		allowedOrigins[i] = strings.TrimSpace(part)
	}

	graphqlHandler, err := graphql.NewGraphQL(
		&resolverState,
		logger,
		pluginCatalog.GraphqlRateLimitStore,
		authenticator,
		cfg.MaxGraphQLComplexity,
		cfg.MaxGraphQLRequestBodySize,
		maxSubscriptionDuration,
		cfg.TharsisUIURL,
		// Cookie-authenticated subscriptions are held to the same origins as CORS.
		allowedOrigins,
		userSessionManager.GetUserSessionAccessTokenCookieName(),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize graphql handler %v", err)
	}

	tfeHandler := tfe.BuildTFEServiceDiscoveryHandler(ctx, logger, tfeBasePath, cfg)

	discoveryController, err := controllers.NewServiceDiscoveryController(
		logger,
		respWriter,
		cfg.TharsisAPIURL,
		cfg.ExternalGRPCPort,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to build service discovery controller %v", err)
	}

	commonMiddleware := []func(http.Handler) http.Handler{
		cors.Handler(cors.Options{
			AllowedOrigins:   allowedOrigins,
			AllowedMethods:   []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
			AllowedHeaders:   []string{"Accept", "Authorization", "Content-Type", usersession.CSRFTokenHeader},
			AllowCredentials: true,
		}),
		middleware.NewRequestIDMiddleware(),
		middleware.NewUserAgentMiddleware(),
		middleware.NewAuthenticationMiddleware(logger, authenticator, respWriter, userSessionManager),
		middleware.NewSubjectMiddleware(logger, respWriter),
		middleware.PrometheusMiddleware,
		middleware.HTTPRateLimiterMiddleware(
			logger,
			respWriter,
			pluginCatalog.HTTPRateLimitStore,
		),
		// Caps unauthenticated request bodies, so it runs after authentication sets the caller.
		middleware.NewHTTPBodyLimitMiddleware(),
	}

	csrfMiddleware := middleware.NewCSRFMiddleware(respWriter, userSessionManager, logger)

	requireAuthenticatedCallerMiddleware := middleware.NewRequireAuthenticatedCallerMiddleware(logger, respWriter)

	/* Root router */
	router := chi.NewRouter()
	router.Use(commonMiddleware...)

	router.Method("GET", "/swagger/*", httpSwagger.WrapHandler)

	// UI routes - serve at base path with SPA fallback
	uiHandler, err := ui.NewHandler()
	if err != nil {
		return nil, fmt.Errorf("failed to initialize UI handler %v", err)
	}

	if uiHandler != nil {
		logger.Info("Serving UI at base path")
		router.Handle("/*", uiHandler)
	}

	AddRoutes(router, controllers.NewHealthController(
		respWriter,
	))

	// CLI logins are proxied to the external identity provider, if one is configured.
	cliLoginIDP, err := cfg.CLILoginIDP()
	if err != nil {
		return nil, fmt.Errorf("failed to get identity provider for CLI login: %v", err)
	}

	oidcController, err := controllers.NewOIDCController(
		ctx,
		logger,
		respWriter,
		jwtKeyManager,
		userSessionManager,
		openIDConfigFetcher,
		cliLoginIDP,
		cfg.TharsisAPIURL,
		cfg.TharsisUIURL,
		auth.TharsisOAuthClientID,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to create OIDC controller: %v", err)
	}

	AddRoutes(router, oidcController)

	// Audit log checkpoint keys, served like a JWKS for verifiers.
	AddRoutes(router, controllers.NewAuditLogKeysController(respWriter, checkpointKeyManager))

	AddRoutes(router, discoveryController)

	router.Method("GET", "/.well-known/terraform.json", tfeHandler)

	// OAuth Protected Resource Metadata (RFC 9728) for MCP
	router.Get("/.well-known/oauth-protected-resource", func(w http.ResponseWriter, r *http.Request) {
		respWriter.RespondWithJSON(r.Context(), w, map[string]any{
			"resource":                 cfg.TharsisAPIURL + "/mcp",
			"authorization_servers":    []string{cfg.TharsisAPIURL},
			"bearer_methods_supported": []string{"header"},
		}, http.StatusOK)
	})

	router.Group(func(r chi.Router) {
		r.Use(csrfMiddleware)
		r.Handle("/graphql", graphqlHandler)
	})

	// MCP Streamable HTTP handler
	mcpHandler, err := mcp.NewStreamableHTTPHandler(&mcp.ServerOptions{
		ServicesCatalog: serviceCatalog,
		Version:         apiVersion,
		Config:          &cfg.MCPServerConfig,
		// Restricted by the outbound policy like the API's other user-reachable clients.
		HTTPClient: outboundHTTPClient,
		Logger:     logger,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to initialize MCP handler: %v", err)
	}

	router.Group(func(r chi.Router) {
		r.Use(csrfMiddleware)
		r.Use(requireAuthenticatedCallerMiddleware)
		r.Handle("/mcp", mcpHandler)
	})

	/* TFE API Router */

	tfeVersionRouter := chi.NewRouter()
	tfeVersionRouter.Use(middleware.NewCommonHeadersMiddleware(map[string]string{
		tfpAPIEndpointHeader: tfpAPIEndpointVersion,
	}))
	tfeVersionRouter.Use(csrfMiddleware)
	router.Mount(fmt.Sprintf("%s%s", tfeBasePath, tfeVersionPath), tfeVersionRouter)

	// Terraform Backend Ping Endpoint
	tfeVersionRouter.MethodFunc("GET", "/ping", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	AddRoutes(tfeVersionRouter, tfecontrollers.NewStateController(
		logger,
		respWriter,
		requireAuthenticatedCallerMiddleware,
		serviceCatalog.WorkspaceService,
		cfg.TharsisAPIURL,
		tfeBasePath+tfeVersionPath,
		cfg.StateVersionMaxUploadSize,
	))
	AddRoutes(tfeVersionRouter, tfecontrollers.NewRunController(
		logger,
		respWriter,
		requireAuthenticatedCallerMiddleware,
		jwtKeyManager,
		serviceCatalog.RunService,
		serviceCatalog.JobService,
		cfg.TharsisAPIURL,
	))
	AddRoutes(tfeVersionRouter, tfecontrollers.NewOrgController(
		logger,
		respWriter,
		requireAuthenticatedCallerMiddleware,
		serviceCatalog.RunService,
		serviceCatalog.GroupService,
	))
	AddRoutes(tfeVersionRouter, tfecontrollers.NewWorkspaceController(
		logger,
		respWriter,
		serviceCatalog.RunService,
		serviceCatalog.WorkspaceService,
		serviceCatalog.GroupService,
		serviceCatalog.ManagedIdentityService,
		jwtKeyManager,
		serviceCatalog.VariableService,
		cfg.TharsisAPIURL,
		tfeBasePath+tfeVersionPath,
		cfg.StateVersionMaxUploadSize,
	))

	/* V1 Router */

	v1Router := chi.NewRouter()
	router.Mount("/v1", v1Router)

	v1Router.Group(func(r chi.Router) {
		AddRoutes(r, controllers.NewUserSessionController(
			respWriter,
			userSessionManager,
			csrfMiddleware,
			logger,
		))

		AddRoutes(r, controllers.NewVCSController(
			logger,
			respWriter,
			authenticator,
			serviceCatalog.VCSService,
		))

		// Object store download endpoint (for filesystem plugin presigned URLs)
		// This endpoint does not require authentication as it uses signed URLs
		AddRoutes(r, controllers.NewObjectStoreController(
			logger,
			respWriter,
			pluginCatalog.ObjectStore,
		))
	})

	v1Router.Group(func(r chi.Router) {
		// Add CSRF middleware after the session controller to avoid invoking it for session endpoints
		r.Use(csrfMiddleware)

		AddRoutes(r, controllers.NewRunController(
			logger,
			respWriter,
			requireAuthenticatedCallerMiddleware,
			serviceCatalog.RunService,
			cfg.PlanMaxUploadSize,
		))
		AddRoutes(r, controllers.NewJobController(
			logger,
			respWriter,
			requireAuthenticatedCallerMiddleware,
			jwtKeyManager,
			serviceCatalog.JobService,
			serviceCatalog.RunService,
		))
		AddRoutes(r, controllers.NewServiceAccountController(
			logger,
			respWriter,
			serviceCatalog.ServiceAccountService,
		))
		AddRoutes(r, controllers.NewProviderRegistryController(
			logger,
			respWriter,
			requireAuthenticatedCallerMiddleware,
			serviceCatalog.TerraformProviderRegistryService,
		))
		AddRoutes(r, controllers.NewModuleRegistryController(
			logger,
			respWriter,
			requireAuthenticatedCallerMiddleware,
			serviceCatalog.TerraformModuleRegistryService,
			cfg.ModuleRegistryMaxUploadSize,
		))
		AddRoutes(r, controllers.NewPackageRegistryController(
			logger,
			respWriter,
			requireAuthenticatedCallerMiddleware,
			serviceCatalog.PackageService,
		))
		AddRoutes(r, controllers.NewSCIMController(
			logger,
			respWriter,
			requireAuthenticatedCallerMiddleware,
			serviceCatalog.UserService,
			serviceCatalog.TeamService,
			serviceCatalog.SCIMService,
		))
		AddRoutes(r, controllers.NewProviderMirrorController(
			logger,
			respWriter,
			requireAuthenticatedCallerMiddleware,
			serviceCatalog.TerraformProviderMirrorService,
		))
	})

	return router, nil
}

// AddRoutes adds the controllers routes to the path
func AddRoutes(router chi.Router, controller controllers.Controller) {
	router.Group(func(groupRouter chi.Router) {
		controller.RegisterRoutes(groupRouter)
	})
}
