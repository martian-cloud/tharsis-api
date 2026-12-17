// Package apiserver is used to initialize the api
package apiserver

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus/promhttp"
	"golang.org/x/net/http2"
	"golang.org/x/net/http2/h2c"

	"github.com/m-mizutani/gollem"
	_ "gitlab.com/infor-cloud/martian-cloud/tharsis/graphql-query-complexity" // Placeholder to ensure private packages are being downloaded
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/agent"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/api"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/api/grpc"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/api/response"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/apiserver/config"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/asynctask"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth/idp"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth/usersession"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit"
	auditworker "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit/worker"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/cleanup"
	packageregistrycore "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/packageregistry"
	providerregistrycore "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/providerregistry"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/registry"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/run/engine"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/run/engine/admission"
	runcommands "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/run/engine/commands"
	runeventhandlers "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/run/engine/eventhandlers"
	runtransformers "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/run/engine/transformers"
	runtypes "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/run/engine/types"
	runvariables "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/run/variables"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/sign"
	coreworkspace "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/workspace"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/email"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/events"
	tharsishttp "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/http"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/limits"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/logstream"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/maintenance"
	mcptools "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/mcp/tools"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/namespace"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/objectstoregc"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/plugin"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/ratelimit"
	rnr "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/runner"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/activityevent"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/adminlogtail"
	agentsvc "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/agent"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/announcement"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/auditevent"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/auditproof"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/cleanuppolicy"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/cli"
	emailsvc "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/email"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/federatedregistry"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/gpgkey"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/group"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/job"
	maint "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/maintenance"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/managedidentity"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/moduleregistry"
	namespacesvc "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/namespace"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/namespacemembership"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/packageregistry"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/policy"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/providermirror"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/providerregistry"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/resourcelimit"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/role"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/run"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/runner"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/scim"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/serviceaccount"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/signingkey"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/team"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/user"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/variable"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/vcs"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/version"
	workspacesvc "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/workspace"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/tracing"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/universalsearch"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/workspace"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger/logstore"
	mcpserver "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/mcp"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/provider"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

// APIServer represents an instance of a server
type APIServer struct {
	logger        logger.Logger
	taskManager   asynctask.Manager
	dbClient      *db.Client
	srv           *http.Server
	grpcServer    *grpc.Server
	traceShutdown func(context.Context) error
	pluginCatalog *plugin.Catalog
	tlsConfig     *tls.Config
	shutdownOnce  sync.Once
	// promAddr is the listen address of the Prometheus metrics server
	promAddr string
}

// New creates a new APIServer instance
func New(ctx context.Context, cfg *config.Config, logger logger.Logger, apiVersion string, buildTimestamp string) (*APIServer, error) {
	pluginCatalog, err := plugin.NewCatalog(ctx, logger, cfg)
	if err != nil {
		return nil, fmt.Errorf("failed to create plugin catalog %v", err)
	}

	// Tee all subsequent log output into the API log store so it can be viewed in the admin UI.
	logger = logger.WithCore(logstore.NewCore(pluginCatalog.AdminLogTailStore))

	// Route standard library log output (e.g. from dependencies) through our logger so it is
	// captured by the store too. The redirect lives for the process lifetime, so the restore is ignored.
	logger.RedirectStdLog()

	for _, warning := range insecureConfigWarnings(cfg) {
		logger.Warnf("Insecure configuration: %s", warning)
	}

	for _, warning := range oauthProviderScopeWarnings(cfg) {
		logger.Warnf("OAuth provider configuration: %s", warning)
	}

	// Requests whose destination comes from user input (registries, VCS providers, OIDC issuers) go
	// through this policy, so they can't reach the API's own network or cloud metadata.
	outboundPolicy := tharsishttp.NewOutboundPolicy(trustedOutboundURLs(cfg)...)

	openIDConfigFetcher := auth.NewOpenIDConfigFetcher(logger, outboundPolicy.HTTPClient())

	tlsConfig, err := loadTLSConfig(cfg, logger)
	if err != nil {
		return nil, fmt.Errorf("failed to load TLS config: %w", err)
	}

	// Initialize a trace provider.
	traceProviderShutdown, err := tracing.NewProvider(ctx,
		&tracing.NewProviderInput{
			Enabled: cfg.OtelTraceEnabled,
			Type:    cfg.OtelTraceType,
			Host:    cfg.OtelTraceCollectorHost,
			Port:    cfg.OtelTraceCollectorPort,
			Version: apiVersion,
		})
	if err != nil {
		return nil, fmt.Errorf("failed to initialize trace provider: %w", err)
	}
	if !cfg.OtelTraceEnabled {
		logger.Info("Tracing is disabled.")
	}

	dbClient, err := db.NewClient(
		ctx,
		cfg.DBHost,
		cfg.DBPort,
		cfg.DBName,
		cfg.DBSSLMode,
		cfg.DBUsername,
		cfg.DBPassword,
		cfg.DBMaxConnections,
		cfg.DBAutoMigrateEnabled,
		logger,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to create DB client %v", err)
	}

	httpClient := outboundPolicy.HTTPClient()

	eventManager := events.NewEventManager(dbClient, logger)
	eventManager.Start(ctx)

	maintenanceMonitor := maintenance.NewMonitor(logger, dbClient, eventManager)
	maintenanceMonitor.Start(ctx)

	taskManager := asynctask.NewManager(time.Duration(cfg.AsyncTaskTimeout) * time.Second)

	trackedObjectStore := objectstoregc.New(pluginCatalog.ObjectStore, dbClient.ObjectStoreRefs)

	emailStore := email.NewStore(trackedObjectStore, dbClient.ObjectStoreRefs)
	emailEnqueuer := email.NewEnqueuer(dbClient, emailStore, logger)

	// Build and start the email delivery background workers: sender, delivery-feedback consumer, and cleaner.
	emailWorkerSupervisor, err := email.NewWorkerSupervisor(&email.WorkerSupervisorInput{
		DBClient:               dbClient,
		Store:                  emailStore,
		Provider:               pluginCatalog.EmailProvider,
		Logger:                 logger,
		MaintenanceMonitor:     maintenanceMonitor,
		EventManager:           eventManager,
		FrontendURL:            cfg.TharsisUIURL,
		EmailFooter:            cfg.EmailFooter,
		EphemeralRetentionDays: cfg.EmailEphemeralRetentionDays,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to initialize email worker supervisor: %w", err)
	}
	emailWorkerSupervisor.Start(ctx)

	jwtKeyManager, err := sign.NewJWTKeyManager(
		ctx,
		logger,
		pluginCatalog.SigningKeyProvider,
		dbClient,
		eventManager,
		cfg,
		emailEnqueuer,
		audit.SigningKeyStatusRecorder(dbClient),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize identity provider: %w", err)
	}

	// Audit log checkpoint keys share the signing key provider plugin and the asym_signing_keys table with the JWT keys.
	checkpointKeyManager, err := sign.NewCheckpointKeyManager(ctx, logger, dbClient, &sign.CheckpointKeyManagerOptions{
		EventManager:       eventManager,
		Plugin:             pluginCatalog.SigningKeyProvider,
		PluginType:         cfg.SigningKeyProviderPluginType,
		RecordStatusChange: audit.SigningKeyStatusRecorder(dbClient),
		DecommissionPeriod: time.Duration(cfg.AuditCheckpointKeyDecommissionPeriodDays) * 24 * time.Hour,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to initialize audit checkpoint key manager: %w", err)
	}

	// The intermediate data key that encrypts users' audit PII keys is decrypted once per process by the secret manager
	// plugin, so sequencing and reading events never call KMS. It loads in the background and retries until it
	// does: a secret manager that is briefly down, or a key that can't be read, holds up only sequencing events with
	// user actors and reading their personal data, never startup.
	auditPIIKeyring := audit.NewPIIKeyring(dbClient, pluginCatalog.SecretManager, cfg.SecretManagerPluginType)
	auditPIIKeyring.Start(ctx, logger)

	userAuth := idp.NewAuthenticator(ctx, cfg.OauthProviders, logger, dbClient, maintenanceMonitor, openIDConfigFetcher, cfg.AdminUserEmail)
	federatedRegistryAuth := auth.NewFederatedRegistryAuth(ctx, cfg.FederatedRegistryTrustPolicies, logger, openIDConfigFetcher, dbClient)

	inheritedSettingsResolver := namespace.NewInheritedSettingResolver(dbClient)

	authenticator := auth.NewAuthenticator(userAuth, federatedRegistryAuth, jwtKeyManager, dbClient, maintenanceMonitor, cfg.JWTIssuerURL)

	rateLimiter, err := ratelimit.New(cfg, pluginCatalog.RateLimitStore, logger)
	if err != nil {
		return nil, err
	}
	failedLoginLimiter, err := ratelimit.NewFailedLoginLimiter(cfg, pluginCatalog.RateLimitStore, logger)
	if err != nil {
		return nil, err
	}

	userSessionManager, err := usersession.NewManager(
		dbClient,
		jwtKeyManager,
		authenticator,
		logger,
		cfg.UserSessionAccessTokenExpirationMinutes,
		cfg.UserSessionRefreshTokenExpirationMinutes,
		cfg.UserSessionMaxSessionsPerUser,
		cfg.TharsisAPIURL,
		cfg.TharsisUIURL,
		cfg.UserCredentialLoginEnabled,
		failedLoginLimiter,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize user session manager: %w", err)
	}

	respWriter := response.NewWriter(logger)

	artifactStore := coreworkspace.NewArtifactStore(trackedObjectStore, dbClient.ObjectStoreRefs)
	providerRegistryStore := providerregistrycore.NewRegistryStore(trackedObjectStore, dbClient.ObjectStoreRefs)
	moduleRegistryStore := moduleregistry.NewRegistryStore(trackedObjectStore, dbClient.ObjectStoreRefs)
	packageStore := packageregistrycore.NewPackageStore(trackedObjectStore, dbClient.ObjectStoreRefs)
	cliStore := cli.NewCLIStore(pluginCatalog.ObjectStore)
	mirrorStore := providermirror.NewProviderMirrorStore(trackedObjectStore, dbClient.ObjectStoreRefs)

	logStreamStore := logstream.NewLogStore(trackedObjectStore, dbClient.ObjectStoreRefs)
	logStreamManager := logstream.New(logStreamStore, dbClient, eventManager, logger, cfg.MaxLogStreamSizeBytes)

	managedIdentityDelegates, err := managedidentity.NewManagedIdentityDelegateMap(ctx, jwtKeyManager)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize managed identity delegate map %v", err)
	}

	limits := limits.NewLimitChecker(dbClient)
	notificationManager := namespace.NewNotificationManager(dbClient, inheritedSettingsResolver)
	federatedRegistryClient := registry.NewFederatedRegistryClient(logger, jwtKeyManager, apiVersion, outboundPolicy)
	moduleResolver := registry.NewModuleResolver(dbClient, httpClient, federatedRegistryClient, logger, cfg.TharsisAPIURL, jwtKeyManager)
	runVariablesBuilder := runvariables.NewBuilder(dbClient, pluginCatalog.SecretManager, artifactStore)
	runAdmitter := admission.New(dbClient)
	runCmdFactory := runcommands.NewFactory(logger, dbClient, runAdmitter, runVariablesBuilder, moduleResolver, cfg.TerraformCLIVersionConstraint, limits, artifactStore)

	// Shared by the assessment run handler (stamps the next-eligible time on every completion)
	// and the assessment scheduler (the base backoff interval, and its own candidate query).
	assessmentMinInterval := time.Duration(cfg.WorkspaceAssessmentIntervalHours) * time.Hour

	// Run command processor and handlers
	runCmdProcessor := engine.NewCmdProcessor(
		logger,
		dbClient,
		[]runtypes.Transformer{
			runtransformers.NewAutoApplyTransformer(),
			runtransformers.NewAdmissionTransformer(runAdmitter),
			runtransformers.NewJobCreationTransformer(dbClient, inheritedSettingsResolver),
		},
		[]runtypes.RunChangeHandler{
			runeventhandlers.NewWorkspaceLockManager(logger, dbClient),
			runeventhandlers.NewAssessmentRunHandler(logger, dbClient, assessmentMinInterval),
			runeventhandlers.NewStalePlannedRunDiscarder(logger, dbClient),
			runeventhandlers.NewRunGateManager(logger, dbClient),
			runeventhandlers.NewPolicyCheckWorkItemEnqueuer(logger, dbClient),
			runeventhandlers.NewFailedRunEmailHandler(logger, dbClient, emailEnqueuer, notificationManager),
		},
		[]runtypes.RunChangeHandler{
			runeventhandlers.NewRunMetricsHandler(logger, dbClient),
		},
	)

	// Start run work item consumer
	runWorkItemConsumer := engine.NewWorkItemConsumer(logger, dbClient, eventManager, runCmdProcessor, runCmdFactory, maintenanceMonitor)
	runWorkItemConsumer.Start(ctx)

	// Start the provider-docs work item consumer
	providerDocsProcessor := providerregistrycore.NewDocsProcessor(dbClient, providerRegistryStore, logger)
	providerDocsWorkItemConsumer := providerregistrycore.NewWorkItemConsumer(logger, dbClient, eventManager, maintenanceMonitor, providerDocsProcessor)
	providerDocsWorkItemConsumer.Start(ctx)

	// Start the run reconciler: a safety net that re-drives runs stranded awaiting workspace
	// admission when their work item was never enqueued or processed.
	engine.NewReconciler(logger, dbClient, maintenanceMonitor).Start(ctx)

	objectstoregc.NewJanitor(logger, dbClient, pluginCatalog.ObjectStore, maintenanceMonitor).Start(ctx)

	// Start the audit log's partition maintenance and log workers. Tiles and checkpoints go to the object store
	// plugin itself, never the tracked store: audit objects have no owner row, so the janitor would reclaim them.
	auditworker.Start(ctx, logger, cfg.AuditEventLogging, dbClient, maintenanceMonitor, eventManager, pluginCatalog.ObjectStore, checkpointKeyManager,
		auditPIIKeyring, cfg.AuditEventRetentionDays)

	// Start namespace cleanup policy sweeper
	cleanup.NewScheduler(
		dbClient,
		logger,
		maintenanceMonitor,
	).Start(ctx)

	// Services.
	var (
		activityService   = activityevent.NewService(dbClient, logger)
		auditEventService = auditevent.NewService(logger, dbClient, auditPIIKeyring)
		// Proofs read the tiles and checkpoints the log workers publish to the object store plugin itself, and
		// restore recovery verifies them with the checkpoint keys.
		auditProofService          = auditproof.NewService(logger, dbClient, pluginCatalog.ObjectStore, checkpointKeyManager, auditPIIKeyring)
		adminLogTailService        = adminlogtail.NewService(pluginCatalog.AdminLogTailStore)
		cliService                 = cli.NewService(logger, httpClient, taskManager, cliStore, cfg.TerraformCLIVersionConstraint)
		announcementService        = announcement.NewService(logger, dbClient, emailEnqueuer)
		userService                = user.NewService(logger, dbClient, inheritedSettingsResolver)
		namespaceMembershipService = namespacemembership.NewService(logger, dbClient, emailEnqueuer, notificationManager)
		groupService               = group.NewService(logger, dbClient, limits, namespaceMembershipService, inheritedSettingsResolver)
		workspaceService           = workspacesvc.NewService(logger, dbClient, limits, artifactStore, eventManager, cfg.TerraformCLIVersionConstraint, inheritedSettingsResolver)
		jobService                 = job.NewService(logger, dbClient, runCmdProcessor, runCmdFactory, jwtKeyManager, logStreamManager, eventManager)
		managedIdentityService     = managedidentity.NewService(logger, dbClient, limits, managedIdentityDelegates, workspaceService)
		saService                  = serviceaccount.NewService(logger, dbClient, limits, jwtKeyManager, openIDConfigFetcher, cfg.ServiceAccountClientSecretMaxExpirationDays, failedLoginLimiter)
		variableService            = variable.NewService(logger, dbClient, limits, pluginCatalog.SecretManager, cfg.DisableSensitiveVariableFeature)
		teamService                = team.NewService(logger, dbClient)
		providerRegistryService    = providerregistry.NewService(logger, dbClient, limits, providerRegistryStore)
		moduleRegistryService      = moduleregistry.NewService(logger, dbClient, limits, moduleRegistryStore, taskManager, cfg.ModuleRegistryMaxUploadSize)
		packageRegistryService     = packageregistry.NewService(logger, dbClient, limits, packageStore)
		policySetService           = policy.NewService(logger, dbClient, limits)
		cleanupPolicyService       = cleanuppolicy.NewService(logger, dbClient)
		gpgKeyService              = gpgkey.NewService(logger, dbClient, limits)
		scimService                = scim.NewService(logger, dbClient, cfg.OauthProviders, cfg.SCIMTokenMaxExpirationDays)
		federatedRegistryService   = federatedregistry.NewService(logger, dbClient, limits, jwtKeyManager)
		providerRegistryClient     = provider.NewRegistryClient(httpClient)
		runService                 = run.NewService(logger, dbClient, runCmdProcessor, runCmdFactory, artifactStore, eventManager, runVariablesBuilder)
		runnerService              = runner.NewService(logger, dbClient, limits, logStreamManager, eventManager)
		roleService                = role.NewService(logger, dbClient)
		resourceLimitService       = resourcelimit.NewService(logger, dbClient)
		signingKeyService          = signingkey.NewService(logger, jwtKeyManager, checkpointKeyManager)
		providerMirrorService      = providermirror.NewService(logger, dbClient, providerRegistryClient, limits, mirrorStore)
		maintenanceModeService     = maint.NewService(logger, dbClient)
		emailService               = emailsvc.NewService(logger, dbClient)
		namespaceService           = namespacesvc.New(dbClient)
	)

	versionService, err := version.NewService(dbClient, apiVersion, buildTimestamp)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize version service %v", err)
	}

	vcsService, err := vcs.NewService(
		ctx,
		logger,
		dbClient,
		limits,
		httpClient,
		runService,
		workspaceService,
		taskManager,
		cfg.TharsisAPIURL,
		cfg.VCSRepositorySizeLimit,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize vcs service %v", err)
	}

	serviceCatalog := &services.Catalog{
		ActivityEventService:             activityService,
		AuditEventService:                auditEventService,
		AuditProofService:                auditProofService,
		CleanupPolicyService:             cleanupPolicyService,
		AdminLogTailService:              adminLogTailService,
		AnnouncementService:              announcementService,
		CLIService:                       cliService,
		EmailService:                     emailService,
		FederatedRegistryService:         federatedRegistryService,
		GPGKeyService:                    gpgKeyService,
		GroupService:                     groupService,
		JobService:                       jobService,
		MaintenanceModeService:           maintenanceModeService,
		ManagedIdentityService:           managedIdentityService,
		NamespaceMembershipService:       namespaceMembershipService,
		PackageService:                   packageRegistryService,
		PolicyService:                    policySetService,
		NamespaceService:                 namespaceService,
		ResourceLimitService:             resourceLimitService,
		SigningKeyService:                signingKeyService,
		RoleService:                      roleService,
		RunnerService:                    runnerService,
		RunService:                       runService,
		SCIMService:                      scimService,
		ServiceAccountService:            saService,
		TeamService:                      teamService,
		TerraformModuleRegistryService:   moduleRegistryService,
		TerraformProviderMirrorService:   providerMirrorService,
		TerraformProviderRegistryService: providerRegistryService,
		UserService:                      userService,
		VCSService:                       vcsService,
		VariableService:                  variableService,
		VersionService:                   versionService,
		WorkspaceService:                 workspaceService,
	}
	// Initialize universal search service
	universalSearchManager := universalsearch.NewManager(serviceCatalog, logger)
	// Start workspace assessment scheduler
	workspace.NewAssessmentScheduler(
		dbClient,
		logger,
		runCmdProcessor,
		runCmdFactory,
		inheritedSettingsResolver,
		maintenanceMonitor,
		assessmentMinInterval,
		cfg.WorkspaceAssessmentRunLimit,
	).Start(ctx)

	// Start log stream compaction scheduler
	logstream.NewCompactionScheduler(
		dbClient,
		logger,
		logStreamManager,
		maintenanceMonitor,
	).Start(ctx)

	// Start service account secret expiration scheduler
	serviceaccount.NewSecretExpirationScheduler(
		dbClient,
		logger,
		emailEnqueuer,
		maintenanceMonitor,
		notificationManager,
	).Start(ctx)

	agentStore := agent.NewAgentStore(trackedObjectStore, dbClient.ObjectStoreRefs)

	systemAgent := agent.NewSystemAgent(
		logger,
		dbClient,
		agentStore,
		pluginCatalog.LLMClient,
	)

	toolContext := mcptools.NewToolContext(serviceCatalog, httpClient)
	agentService := agentsvc.NewService(logger, dbClient, systemAgent, agentStore, eventManager, func(ctx context.Context) (gollem.ToolSet, error) {
		toolsetGroup := mcptools.BuildToolsetGroup(true, toolContext)
		srv, err := mcpserver.NewServer(&mcpserver.ServerConfig{
			Name:            "tharsis-agent",
			Title:           "Tharsis Agent MCP Server",
			Version:         apiVersion,
			EnabledToolsets: strings.Join(mcptools.AllToolsets(), ","),
			ReadOnly:        true,
		}, toolsetGroup)
		if err != nil {
			return nil, err
		}
		return agent.NewInMemoryToolSet(ctx, srv)
	}, taskManager, limits, cfg.AIEnabled)

	serviceCatalog.AgentService = agentService
	serviceCatalog.Init(dbClient)

	// Create the admin user if an email is provided.
	if cfg.AdminUserEmail != "" {
		if err = configureDefaultAdminUser(ctx, cfg.AdminUserEmail, cfg.AdminUserPassword, cfg.OauthProviders, dbClient, logger); err != nil {
			return nil, fmt.Errorf("failed to configure default admin user: %w", err)
		}
	}

	router, err := api.BuildRouter(ctx, cfg, logger, respWriter, pluginCatalog, authenticator, openIDConfigFetcher, serviceCatalog, universalSearchManager, userSessionManager, jwtKeyManager, checkpointKeyManager, httpClient, apiVersion, rateLimiter)
	if err != nil {
		return nil, err
	}

	runnerClient := rnr.NewInternalClient(runnerService, jobService)

	for _, r := range cfg.InternalRunners {
		// Create DB entry for runner
		runnerModel, err := dbClient.Runners.CreateRunner(ctx, &models.Runner{
			Type:            models.SharedRunnerType,
			Name:            r.Name,
			CreatedBy:       models.SystemActor(),
			RunUntaggedJobs: true,
		})
		if err != nil {
			if errors.ErrorCode(err) != errors.EConflict {
				return nil, err
			}
		}

		if runnerModel == nil {
			runnerModel, err = dbClient.Runners.GetRunnerByTRN(ctx, trn.TypeRunner.Build(r.Name))
			if err != nil {
				return nil, fmt.Errorf("failed to get internal runner %q: %v", r.Name, err)
			}
		}

		logger.Infof("starting internal runner %q with job dispatcher type %q", r.Name, r.JobDispatcherType)

		runner, err := rnr.NewRunner(ctx, runnerModel.Metadata.ID, logger, apiVersion, runnerClient,
			&rnr.JobDispatcherSettings{
				DispatcherType:       r.JobDispatcherType,
				ServiceDiscoveryHost: cfg.ServiceDiscoveryHost,
				PluginData:           r.JobDispatcherData,
				TokenGetterFunc:      rnr.NewInternalTokenProvider(r.Name, runnerModel.Metadata.ID, jwtKeyManager).GetToken,
			})
		if err != nil {
			return nil, fmt.Errorf("failed to create runner %v", err)
		}

		startupDelay := time.Duration(r.StartupDelay) * time.Second
		go func() {
			if startupDelay > 0 {
				logger.Infof("Internal runner %q will be started in %s", r.Name, startupDelay)
				select {
				case <-ctx.Done():
					return
				case <-time.After(startupDelay):
				}
			}
			runner.Start(auth.WithCaller(ctx, &auth.SystemCaller{}))
		}()
	}

	// Create a listener for gRPC.
	listener, err := net.Listen("tcp", fmt.Sprintf(":%v", cfg.GRPCServerPort))
	if err != nil {
		return nil, fmt.Errorf("failed to listen on port %v for gRPC server: %v", cfg.GRPCServerPort, err)
	}

	var grpcListener net.Listener
	if cfg.TLSEnabled {
		grpcListener = tls.NewListener(listener, tlsConfig)
	} else {
		grpcListener = listener
	}

	grpcServer := grpc.NewServer(ctx, &grpc.ServerOptions{
		Listener:        grpcListener,
		Logger:          logger,
		Authenticator:   authenticator,
		APIServerConfig: cfg,
		ServiceCatalog:  serviceCatalog,
		RateLimiter:     rateLimiter,
	})

	rootHandler := buildRootHandler(router, grpcServer)
	if !cfg.TLSEnabled {
		// The default go server only supports http2 when TLS is enabled; therefore, when TLS
		// is disabled we'll use the h2c package to handle http2 connections
		rootHandler = h2c.NewHandler(rootHandler, &http2.Server{})
	}

	return &APIServer{
		logger:      logger,
		dbClient:    dbClient,
		taskManager: taskManager,
		grpcServer:  grpcServer,
		srv: &http.Server{
			Addr:              fmt.Sprintf(":%v", cfg.ServerPort),
			Handler:           rootHandler,
			ReadHeaderTimeout: time.Minute,
			TLSConfig:         tlsConfig,
		},
		traceShutdown: traceProviderShutdown,
		pluginCatalog: pluginCatalog,
		tlsConfig:     tlsConfig,
		promAddr:      fmt.Sprintf(":%v", cfg.PrometheusServerPort),
	}, nil
}

// Start will start the server
func (api *APIServer) Start() {
	go func() {
		// Serve Prometheus endpoint on its own port since it
		// won't be publicly exposed
		promServer := &http.Server{
			Addr:              api.promAddr,
			Handler:           promhttp.Handler(),
			ReadHeaderTimeout: 3 * time.Second,
			TLSConfig:         api.tlsConfig,
		}

		api.logger.Infof("Prometheus server listening on %s", promServer.Addr)

		var err error
		if api.tlsConfig != nil {
			err = promServer.ListenAndServeTLS("", "")
		} else {
			err = promServer.ListenAndServe()
		}

		if err != nil {
			api.logger.Error("Prometheus server failed to start: %v", err)
			return
		}
	}()

	// Start gRPC server on its own port.
	go func() {
		if err := api.grpcServer.Start(); err != nil {
			api.logger.Errorf("gRPC server failed to start: %v", err)
			os.Exit(1)
		}
	}()

	// Start main server
	var err error
	if api.tlsConfig != nil {
		api.logger.Infof("HTTPS server listening on %s", api.srv.Addr)
		err = api.srv.ListenAndServeTLS("", "")
	} else {
		api.logger.Infof("HTTP server listening on %s", api.srv.Addr)
		err = api.srv.ListenAndServe()
	}

	if err != nil && err != http.ErrServerClosed {
		api.logger.Errorf("HTTP server failed to start: %v", err)
	}
}

// Shutdown will shutdown the API server
func (api *APIServer) Shutdown(ctx context.Context) {
	api.shutdownOnce.Do(func() {
		// Drain gRPC streams first so long-lived streams (also served over the
		// multiplexed HTTP server) don't block the HTTP shutdown below.
		api.grpcServer.Drain()

		api.logger.Info("Starting HTTP server shutdown")

		// Shutdown HTTP server
		if err := api.srv.Shutdown(ctx); err != nil {
			api.logger.Errorf("failed to shutdown HTTP server gracefully: %v", err)
		}

		api.logger.Info("HTTP server shutdown successfully")

		// Shutdown gRPC server.
		api.grpcServer.Shutdown(ctx)

		if err := api.pluginCatalog.Close(); err != nil {
			api.logger.Errorf("failed to close plugins: %v", err)
		}

		// Shutdown trace provider.
		if err := api.traceShutdown(ctx); err != nil {
			api.logger.Errorf("Shutdown trace provider failed: %w", err)
		} else {
			api.logger.Info("Shutdown trace provider successfully.")
		}

		api.logger.Info("Starting Async Task Manager shutdown")
		api.taskManager.Shutdown()
		api.logger.Info("Async Task Manager shutdown successfully")

		api.logger.Info("Completed graceful shutdown")
	})
}

// trustedOutboundURLs are the URLs from the API's own configuration whose hosts the API may always
// connect to, even on a private network: its own URLs and the OIDC issuers an administrator
// configured for login and federated registries. Only user-supplied destinations need the private
// network allow list.
func trustedOutboundURLs(cfg *config.Config) []string {
	urls := []string{cfg.TharsisAPIURL, cfg.ServiceDiscoveryHost, cfg.JWTIssuerURL}
	for _, provider := range cfg.OauthProviders {
		urls = append(urls, provider.IssuerURL)
	}
	for _, policy := range cfg.FederatedRegistryTrustPolicies {
		urls = append(urls, policy.IssuerURL)
	}
	return urls
}

func buildRootHandler(httpHandler http.Handler, grpcHandler http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if grpc.IsGRPCRequest(r) {
			grpcHandler.ServeHTTP(w, r)
		} else {
			httpHandler.ServeHTTP(w, r)
		}
	})
}

func configureDefaultAdminUser(ctx context.Context, email string, password string, identityProviders []config.IdpConfig,
	dbClient *db.Client, logger logger.Logger) error {
	if email == "" {
		return nil
	}

	user, err := dbClient.Users.GetUserByEmail(ctx, email)
	if err != nil {
		return err
	}

	if user == nil {
		// Without a password the admin can only sign in through SSO, so the user is created as an admin on
		// their first sign-in instead. Pre-creating it would leave an account that has to be linked by email.
		if password == "" {
			if !slices.ContainsFunc(identityProviders, func(idp config.IdpConfig) bool { return idp.AllowAdminBootstrap }) {
				logger.Warnf("User with email %s won't be granted admin privileges: no admin user password is set and no "+
					"identity provider has allow_admin_bootstrap enabled. Set one of them to create the admin user.", email)
				return nil
			}

			logger.Infof("User with email %s will be granted admin privileges on first sign-in.", email)
			return nil
		}

		user = &models.User{
			Username: auth.ParseUsername(email),
			Email:    email,
			Admin:    true,
			Active:   true,
		}
		if err = user.SetPassword(password); err != nil {
			return err
		}

		if _, err = dbClient.Users.CreateUser(ctx, user); err != nil {
			return fmt.Errorf("failed to create admin user: %v", err)
		}

		logger.Infof("User with email %s created.", email)
		return nil
	}

	needsUpdate := !user.Admin || (password != "" && !user.VerifyPassword(password))
	if !needsUpdate {
		return nil
	}

	user.Admin = true
	if password != "" {
		if err = user.SetPassword(password); err != nil {
			return err
		}
	}

	if _, err = dbClient.Users.UpdateUser(ctx, user); err != nil {
		return fmt.Errorf("failed to set user to admin: %v", err)
	}

	logger.Infof("User with email %s has been granted admin privileges.", email)
	return nil
}
