// Package config package
package config

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"

	validation "github.com/go-ozzo/ozzo-validation/v4"
	"github.com/go-ozzo/ozzo-validation/v4/is"
	"github.com/qiangxue/go-env"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
	"gopkg.in/yaml.v2"
)

const (
	defaultServerPort                                = "8000"
	defaultGRPCServerPort                            = "50051"
	defaultPrometheusServerPort                      = "9090"
	envOidcProviderConfigPrefix                      = "THARSIS_OAUTH_PROVIDERS_"
	envRunnerConfigPrefix                            = "THARSIS_INTERNAL_RUNNERS_"
	envFederatedRegistryTrustPolicyName              = "THARSIS_FEDERATED_REGISTRY_TRUST_POLICIES"
	defaultMaxGraphQLComplexity                      = 0
	defaultRateLimitStorePluginType                  = "memory"
	defaultAdminLogTailStorePluginType               = "noop"
	defaultMaxGRPCRecvMsgSize                        = 1024 * 1024 * 64   // 64 MiB
	defaultMaxGraphQLRequestBodySize                 = 1024 * 1024 * 64   // 64 MiB
	defaultModuleRegistryMaxUploadSize               = 1024 * 1024 * 128  // 128 MiB
	defaultPlanMaxUploadSize                         = 1024 * 1024 * 1024 // 1 GiB
	defaultStateVersionMaxUploadSize                 = 1024 * 1024 * 1024 // 1 GiB
	defaultVCSRepositorySizeLimit                    = 1024 * 1024 * 5    // 5 MebiBytes in bytes.
	defaultAsyncTaskTimeout                          = 180                // seconds
	defaultDBAutoMigrateEnabled                      = true
	defaultOtelTraceEnabled                          = false
	defaultHTTPRateLimitCapacity                     = 90       // largest burst, in requests
	defaultHTTPRateLimitRefillRate                   = 30       // sustained rate, in requests per second
	defaultGraphQLRateLimitCapacity                  = 4000     // largest burst, in query cost
	defaultGraphQLRateLimitRefillRate                = 4000     // sustained rate, in query cost per second
	defaultFailedLoginCredentialsRateLimitCapacity   = 5        // failed attempts allowed in a burst, per account and IP
	defaultFailedLoginCredentialsRateLimitRefillRate = 1.0 / 60 // one more attempt each minute
	defaultFailedLoginOIDCRateLimitCapacity          = 30       // failed OIDC token logins allowed in a burst, per service account and IP
	defaultFailedLoginOIDCRateLimitRefillRate        = 1.0 / 10 // one more attempt every 10 seconds
	defaultFailedLoginIPRateLimitCapacity            = 20       // failed password attempts allowed in a burst, per IP across accounts
	defaultFailedLoginIPRateLimitRefillRate          = 1.0 / 30 // one more attempt every 30 seconds
	defaultTerraformCLIVersions                      = ">= 1.0.0"
	defaultWorkspaceAssessmentIntervalHours          = 24
	defaultEmailEphemeralRetentionDays               = 7
	// MinAuditEventRetentionDays is the committed minimum body retention for audit events, which the verifier
	// assumes by default. Lowering it is a contractual change announced with a verifier release.
	MinAuditEventRetentionDays                         = 365
	defaultWorkspaceAssessmentRunLimit                 = 20
	defaultUserSessionAccessTokenExpirationMinutes     = 60
	defaultUserSessionRefreshTokenExpirationMinutes    = 60 * 12 // 12 hours
	defaultUserSessionMaxSessionsPerUser               = 20
	defaultJWTSigningKeyDecommissionPeriodDays         = 7
	defaultAuditCheckpointKeyDecommissionPeriodDays    = 7
	defaultSigningKeyProviderPluginType                = "memory"
	defaultServiceAccountClientSecretMaxExpirationDays = 90
	defaultMaxLogStreamSizeBytes                       = 1024 * 1024 * 10 // 10 MiB
)

// IdpConfig contains the config fields for an Identity Provider
type IdpConfig struct {
	IssuerURL string `yaml:"issuer_url"`
	ClientID  string `yaml:"client_id"`
	// ClientSecret is optional. It is only used when the API redeems an authorization code for CLI login,
	// and is required if the IDP registers the API's /oauth/callback redirect URI as a confidential client.
	ClientSecret  string `yaml:"client_secret" sensitive:"true"`
	UsernameClaim string `yaml:"username_claim"`
	Scope         string `yaml:"scope"`
	// ExternalIDClaim is the token claim that identifies a user, and must match the externalId the IDP sends
	// over SCIM. Defaults to "sub". Use "oid" for Microsoft Entra, whose "sub" is pairwise per application.
	ExternalIDClaim string `yaml:"external_id_claim"`
	// EmailLinking allows a first sign-in to be linked to an existing user with the same email, provided that
	// user has no external identity yet (e.g. a user created before SSO was enabled). The email is only asserted
	// by the IDP, so this is off by default.
	EmailLinking bool `yaml:"email_linking"`
	// AllowAdminBootstrap lets this IDP create the bootstrap admin: a user created on first sign-in through it
	// whose email matches THARSIS_ADMIN_USER_EMAIL is made an admin. The email is only asserted by the IDP, so
	// this is off by default and should be enabled only for an IDP that controls the emails it asserts.
	AllowAdminBootstrap bool `yaml:"allow_admin_bootstrap"`
}

// RunnerConfig contains the config fields for a system runner
type RunnerConfig struct {
	JobDispatcherData map[string]string `yaml:"job_dispatcher_data"`
	Name              string            `yaml:"name"`
	JobDispatcherType string            `yaml:"job_dispatcher_type"`
	StartupDelay      int               `yaml:"startup_delay"`
}

// FederatedRegistryTrustPolicy contains the config fields to allow federated registry access to this Tharsis instance.
type FederatedRegistryTrustPolicy struct {
	IssuerURL         string   `yaml:"issuer_url" json:"issuer_url"`
	Subject           *string  `yaml:"subject" json:"subject"`
	Audience          *string  `yaml:"audience" json:"audience"`
	GroupGlobPatterns []string `yaml:"group_glob_patterns" json:"group_glob_patterns"` // list of groups with potential wildcard in path for access to private modules and providers
}

// MCPServerConfig contains the config fields for MCP.
type MCPServerConfig struct {
	EnabledToolsets string `yaml:"enabled_toolsets" env:"ENABLED_TOOLSETS"`
	EnabledTools    string `yaml:"enabled_tools" env:"ENABLED_TOOLS"`
	ReadOnly        bool   `yaml:"read_only" env:"READ_ONLY"`
}

// Config represents an application configuration.
type Config struct {
	// Plugin Data
	ObjectStorePluginData        map[string]string `yaml:"object_store_plugin_data" sensitive:"true"`
	RateLimitStorePluginData     map[string]string `yaml:"rate_limit_store_plugin_data" env:"RATE_LIMIT_STORE_PLUGIN_DATA" sensitive:"true"`
	SigningKeyProviderPluginData map[string]string `yaml:"signing_key_provider_plugin_data" sensitive:"true"`
	SecretManagerPluginData      map[string]string `yaml:"secret_manager_plugin_data" sensitive:"true"`
	EmailClientPluginData        map[string]string `yaml:"email_client_plugin_data" sensitive:"true"`
	LLMClientPluginData          map[string]string `yaml:"llm_client_plugin_data" sensitive:"true"`

	// Plugin Type
	ObjectStorePluginType        string `yaml:"object_store_plugin_type" env:"OBJECT_STORE_PLUGIN_TYPE"`
	RateLimitStorePluginType     string `yaml:"rate_limit_store_plugin_type" env:"RATE_LIMIT_STORE_PLUGIN_TYPE"`
	SigningKeyProviderPluginType string `yaml:"signing_key_provider_plugin_type" env:"SIGNING_KEY_PROVIDER_PLUGIN_TYPE"`
	SecretManagerPluginType      string `yaml:"secret_manager_plugin_type" env:"SECRET_MANAGER_PLUGIN_TYPE"`
	EmailClientPluginType        string `yaml:"email_client_plugin_type" env:"EMAIL_CLIENT_PLUGIN_TYPE"`
	LLMClientPluginType          string `yaml:"llm_client_plugin_type" env:"LLM_CLIENT_PLUGIN_TYPE"`

	DisableSensitiveVariableFeature bool `yaml:"disable_sensitive_variable_feature" env:"DISABLE_SENSITIVE_VARIABLE_FEATURE"`

	AIEnabled bool `yaml:"ai_enabled" env:"AI_ENABLED"`

	EmailFooter string `yaml:"email_footer" env:"EMAIL_FOOTER"`

	// EmailEphemeralRetentionDays is how many days a completed ephemeral email is kept before the cleanup worker reclaims it.
	EmailEphemeralRetentionDays int `yaml:"email_ephemeral_retention_days" env:"EMAIL_EPHEMERAL_RETENTION_DAYS"`

	// AuditEventRetentionDays is how many days audit event bodies stay in the database, one platform-wide value.
	// Bodies older than this are dropped with their monthly partition; tiles and checkpoints are kept forever.
	// It can never be below MinAuditEventRetentionDays.
	AuditEventRetentionDays int `yaml:"audit_event_retention_days" env:"AUDIT_EVENT_RETENTION_DAYS"`

	// AuditEventLogging writes every sequenced audit event and every published checkpoint to the process's log
	// output, for log collectors such as a FireLens sidecar to pick up. The checkpoints give the log pipeline a
	// copy of each signed tree head to check the audit log against. The entries are best effort; the audit log is
	// the complete record.
	AuditEventLogging bool `yaml:"audit_event_logging" env:"AUDIT_EVENT_LOGGING"`

	MCPServerConfig MCPServerConfig `yaml:"mcp_server_config"`

	// The external facing URL for the Tharsis API
	TharsisAPIURL string `yaml:"tharsis_api_url" env:"API_URL"`

	// The external facing URL for the Tharsis Frontend UI
	TharsisUIURL string `yaml:"tharsis_ui_url" env:"UI_URL"`

	TharsisSupportURL string `yaml:"tharsis_support_url" env:"SUPPORT_URL"`

	TLSEnabled bool `yaml:"tls_enabled" env:"TLS_ENABLED"`

	TLSCertFile string `yaml:"tls_cert_file" env:"TLS_CERT_FILE" sensitive:"true"`

	TLSKeyFile string `yaml:"tls_key_file" env:"TLS_KEY_FILE" sensitive:"true"`

	// the server port. Defaults to 8000
	ServerPort string `yaml:"server_port" env:"SERVER_PORT"`

	// GRPCServerPort is the GRPC server port. Defaults to 50051
	GRPCServerPort string `yaml:"grpc_server_port" env:"GRPC_SERVER_PORT"`

	// PrometheusServerPort is the port of the Prometheus metrics server, which is not publicly exposed. Defaults to 9090
	PrometheusServerPort string `yaml:"prometheus_server_port" env:"PROMETHEUS_SERVER_PORT"`

	// ExternalGRPCPort is the external GRPC port when using a reverse proxy. Defaults to the GRPC port
	ExternalGRPCPort string `yaml:"external_grpc_server_port" env:"EXTERNAL_GRPC_PORT"`

	JWTIssuerURL string `yaml:"JWT_ISSUER_URL" env:"JWT_ISSUER_URL"`

	// the url for connecting to the database. required.
	DBHost     string `yaml:"db_host" env:"DB_HOST" sensitive:"true"`
	DBName     string `yaml:"db_name" env:"DB_NAME" sensitive:"true"`
	DBSSLMode  string `yaml:"db_ssl_mode" env:"DB_SSL_MODE" sensitive:"true"`
	DBUsername string `yaml:"db_username" env:"DB_USERNAME,secret" sensitive:"true"`
	DBPassword string `yaml:"db_password" env:"DB_PASSWORD,secret" sensitive:"true"`

	// CLI Login
	// CLILoginOIDCClientID selects the identity provider the API signs CLI users in with; it defaults to the first
	// oauth provider. The CLI itself always signs in against the API, which proxies the login to that provider.
	CLILoginOIDCClientID string `yaml:"cli_login_oidc_client_id" env:"CLI_LOGIN_OIDC_CLIENT_ID"`

	// ServiceDiscoveryHost is optional and will default to the API URL host if it's not defined
	ServiceDiscoveryHost string `yaml:"service_discovery_host" env:"SERVICE_DISCOVERY_HOST"`

	// AdminUserEmail is optional and will create a system admin user with this email.
	AdminUserEmail string `yaml:"admin_user_email" env:"ADMIN_USER_EMAIL" sensitive:"true"`

	// AdminUserPassword is optional and will set the password for the user specified in the AdminUserEmail config field
	AdminUserPassword string `yaml:"admin_user_password" env:"ADMIN_USER_PASSWORD" sensitive:"true"`

	// UserCredentialLoginEnabled allows username and password login and must be true when no identity provider is configured.
	UserCredentialLoginEnabled bool `yaml:"user_credential_login_enabled" env:"USER_CREDENTIAL_LOGIN_ENABLED"`

	// Otel
	OtelTraceType          string `yaml:"otel_trace_type" env:"OTEL_TRACE_TYPE" sensitive:"true"`
	OtelTraceCollectorHost string `yaml:"otel_trace_host" env:"OTEL_TRACE_HOST" sensitive:"true"`

	// TerraformCLIVersionConstraint is a comma-separated list of constraints used to limit the returned Terraform CLI versions.
	TerraformCLIVersionConstraint string `yaml:"terraform_cli_version_constraint" env:"TERRAFORM_CLI_VERSION_CONSTRAINT"`

	// The OIDC identity providers
	OauthProviders []IdpConfig `yaml:"oauth_providers"`

	// Federated Registry Trust Policies.
	FederatedRegistryTrustPolicies []FederatedRegistryTrustPolicy `yaml:"federated_registry_trust_policies" sensitive:"true"`

	InternalRunners []RunnerConfig `yaml:"internal_runners" sensitive:"true"`

	// Database Configuration
	DBMaxConnections int `yaml:"db_max_connections" env:"DB_MAX_CONNECTIONS"`
	DBPort           int `yaml:"db_port" env:"DB_PORT"`

	// MaxGraphQLComplexity is deprecated. When it is set and the GraphQL rate limit capacity and refill rate are
	// not, it is used for both.
	MaxGraphQLComplexity int `yaml:"max_graphql_complexity" env:"MAX_GRAPHQL_COMPLEXITY"`

	// MaxGRPCRecvMsgSize is the maximum gRPC message size (bytes) the server will accept.
	MaxGRPCRecvMsgSize int `yaml:"max_grpc_recv_msg_size" env:"MAX_GRPC_RECV_MSG_SIZE"`

	// MaxGraphQLRequestBodySize is the maximum HTTP request body size (bytes) accepted by the GraphQL endpoint.
	MaxGraphQLRequestBodySize int `yaml:"max_graphql_request_body_size" env:"MAX_GRAPHQL_REQUEST_BODY_SIZE"`

	// Max upload size when uploading a module to the module registry
	ModuleRegistryMaxUploadSize int `yaml:"module_registry_max_upload_size" env:"MODULE_REGISTRY_MAX_UPLOAD_SIZE"`

	// Max upload size when uploading a plan (binary or JSON) for a run
	PlanMaxUploadSize int `yaml:"plan_max_upload_size" env:"PLAN_MAX_UPLOAD_SIZE"`

	// Max upload size when creating a state version or uploading its JSON rendering through the TFE API
	StateVersionMaxUploadSize int `yaml:"state_version_max_upload_size" env:"STATE_VERSION_MAX_UPLOAD_SIZE"`

	// Timeout for async background tasks
	AsyncTaskTimeout int `yaml:"async_task_timeout" env:"ASYNC_TASK_TIMEOUT"`

	// VCS repository size limit
	VCSRepositorySizeLimit int `yaml:"vcs_repository_size_limit" env:"VCS_REPOSITORY_SIZE_LIMIT"`

	// MaxLogStreamSizeBytes is the server-authoritative maximum total size (bytes) of a log stream
	// (job or runner-session). Writes past it are truncated and the stream is flagged truncated.
	// <= 0 disables the cap.
	MaxLogStreamSizeBytes int `yaml:"max_log_stream_size_bytes" env:"MAX_LOG_STREAM_SIZE_BYTES"`

	// HTTPRateLimitCapacity is the most HTTP and gRPC requests a caller can send at once. Like every rate limit
	// here it is a token bucket with no time window: an empty bucket is full again after capacity / refill rate
	// seconds.
	HTTPRateLimitCapacity int `yaml:"http_rate_limit_capacity" env:"HTTP_RATE_LIMIT_CAPACITY"`

	// HTTPRateLimitRefillRate is the HTTP and gRPC requests per second a caller earns back.
	HTTPRateLimitRefillRate float64 `yaml:"http_rate_limit_refill_rate" env:"HTTP_RATE_LIMIT_REFILL_RATE"`

	// HTTPRateLimit is deprecated. When it is set and the capacity and refill rate are not, it is used for both.
	HTTPRateLimit int `yaml:"http_rate_limit" env:"HTTP_RATE_LIMIT"`

	// GraphQLRateLimitCapacity is the most GraphQL query cost a caller can spend at once. It is also the largest
	// cost of one query.
	GraphQLRateLimitCapacity int `yaml:"graphql_rate_limit_capacity" env:"GRAPHQL_RATE_LIMIT_CAPACITY"`

	// GraphQLRateLimitRefillRate is the GraphQL query cost per second a caller earns back.
	GraphQLRateLimitRefillRate float64 `yaml:"graphql_rate_limit_refill_rate" env:"GRAPHQL_RATE_LIMIT_REFILL_RATE"`

	// FailedLoginCredentialsRateLimitCapacity is the number of failed password and client secret logins an account
	// allows from one client IP before that IP is blocked for the account. The failed login limits are always on.
	FailedLoginCredentialsRateLimitCapacity int `yaml:"failed_login_credentials_rate_limit_capacity" env:"FAILED_LOGIN_CREDENTIALS_RATE_LIMIT_CAPACITY"`

	// FailedLoginCredentialsRateLimitRefillRate is the failed logins per second an account earns back for one client IP.
	FailedLoginCredentialsRateLimitRefillRate float64 `yaml:"failed_login_credentials_rate_limit_refill_rate" env:"FAILED_LOGIN_CREDENTIALS_RATE_LIMIT_REFILL_RATE"`

	// FailedLoginOIDCRateLimitCapacity is the failed OIDC token logins a service account allows from one client IP.
	// It is higher than the client secret limit, since CI jobs on a shared runner share an IP.
	FailedLoginOIDCRateLimitCapacity int `yaml:"failed_login_oidc_rate_limit_capacity" env:"FAILED_LOGIN_OIDC_RATE_LIMIT_CAPACITY"`

	// FailedLoginOIDCRateLimitRefillRate is the failed OIDC token logins per second earned back.
	FailedLoginOIDCRateLimitRefillRate float64 `yaml:"failed_login_oidc_rate_limit_refill_rate" env:"FAILED_LOGIN_OIDC_RATE_LIMIT_REFILL_RATE"`

	// FailedLoginIPRateLimitCapacity is the number of failed password logins a client IP can make, across all
	// accounts, before it is blocked.
	FailedLoginIPRateLimitCapacity int `yaml:"failed_login_ip_rate_limit_capacity" env:"FAILED_LOGIN_IP_RATE_LIMIT_CAPACITY"`

	// FailedLoginIPRateLimitRefillRate is the failed logins per second a client IP earns back.
	FailedLoginIPRateLimitRefillRate float64 `yaml:"failed_login_ip_rate_limit_refill_rate" env:"FAILED_LOGIN_IP_RATE_LIMIT_REFILL_RATE"`

	OtelTraceCollectorPort int  `yaml:"otel_trace_port" env:"OTEL_TRACE_PORT" sensitive:"true"`
	OtelTraceEnabled       bool `yaml:"otel_trace_enabled" env:"OTEL_TRACE_ENABLED" sensitive:"true"`

	// Whether to auto migrate the database
	DBAutoMigrateEnabled bool `yaml:"db_auto_migrate_enabled" env:"DB_AUTO_MIGRATE_ENABLED" sensitive:"true"`

	// WorkspaceAssessmentIntervalHours is the min duration for running workspace assessments
	WorkspaceAssessmentIntervalHours int `yaml:"workspace_assessment_interval_hours" env:"WORKSPACE_ASSESSMENT_INTERVAL_HOURS"`

	// WorkspaceAssessmentRunLimit is the max number of assessment runs that can be created at a time
	WorkspaceAssessmentRunLimit int `yaml:"workspace_assessment_run_limit" env:"WORKSPACE_ASSESSMENT_RUN_LIMIT"`

	// UserSessionAccessTokenExpirationMinutes is the duration in minutes for when a user session access token will expire
	UserSessionAccessTokenExpirationMinutes int `yaml:"user_session_access_token_expiration_minutes" env:"USER_SESSION_ACCESS_TOKEN_EXPIRATION_MINUTES"`

	// UserSessionRefreshTokenExpirationMinutes is the duration in minutes for when a user session refresh token will expire
	UserSessionRefreshTokenExpirationMinutes int `yaml:"user_session_refresh_token_expiration_minutes" env:"USER_SESSION_REFRESH_TOKEN_EXPIRATION_MINUTES"`

	// UserSessionMaxSessionsPerUser is the max number of sessions that a user can have at a time
	UserSessionMaxSessionsPerUser int `yaml:"user_session_max_sessions_per_user" env:"USER_SESSION_MAX_SESSIONS_PER_USER"`

	// CorsAllowedOrigins is a comma delimited list of allowed origins (defaults to the UI URL)
	CorsAllowedOrigins string `yaml:"cors_allowed_origins" env:"CORS_ALLOWED_ORIGINS"`

	// JWTSigningKeyRotationPeriodDays is the number of days after which the JWT signing key is rotated (0 means
	// it is only rotated on request). Audit checkpoint keys are only ever rotated on request.
	JWTSigningKeyRotationPeriodDays int `yaml:"jwt_signing_key_rotation_period_days" env:"JWT_SIGNING_KEY_ROTATION_PERIOD_DAYS"`

	// JWTSigningKeyDecommissionPeriodDays is the number of days a rotated-out JWT signing key keeps verifying
	// tokens before it is retired and its private key deleted
	JWTSigningKeyDecommissionPeriodDays int `yaml:"jwt_signing_key_decommission_period_days" env:"JWT_SIGNING_KEY_DECOMMISSION_PERIOD_DAYS"`

	// AuditCheckpointKeyDecommissionPeriodDays is how many days a rotated-out checkpoint key waits before its private
	// key is deleted. Only the active key signs, so this is only the wait before deletion; the public key is kept
	// forever so old checkpoints stay verifiable.
	AuditCheckpointKeyDecommissionPeriodDays int `yaml:"audit_checkpoint_key_decommission_period_days" env:"AUDIT_CHECKPOINT_KEY_DECOMMISSION_PERIOD_DAYS"`

	// ServiceAccountClientSecretMaxExpirationDays is the maximum number of days a service account client secret can be valid
	ServiceAccountClientSecretMaxExpirationDays int `yaml:"service_account_client_secret_max_expiration_days" env:"SERVICE_ACCOUNT_CLIENT_SECRET_MAX_EXPIRATION_DAYS"`

	// SCIMTokenMaxExpirationDays is the maximum number of days a SCIM token can be valid, 0 means no maximum.
	// It only applies when an expiration is set; a token created without one never expires.
	SCIMTokenMaxExpirationDays int `yaml:"scim_token_max_expiration_days" env:"SCIM_TOKEN_MAX_EXPIRATION_DAYS"`

	// AdminLogTailStorePluginType selects the admin log tail store backend. Defaults to "noop".
	AdminLogTailStorePluginType string            `yaml:"admin_log_tail_store_plugin_type" env:"ADMIN_LOG_TAIL_STORE_PLUGIN_TYPE"`
	AdminLogTailStorePluginData map[string]string `yaml:"admin_log_tail_store_plugin_data" sensitive:"true"`
}

// Validate validates the application configuration.
func (c Config) Validate() error {
	return validation.ValidateStruct(&c,
		validation.Field(&c.ServerPort, is.Port),
		validation.Field(&c.GRPCServerPort, is.Port),
		validation.Field(&c.PrometheusServerPort, is.Port),
		validation.Field(&c.ExternalGRPCPort, is.Port),
		validation.Field(&c.ObjectStorePluginType, validation.Required),
		validation.Field(&c.TharsisAPIURL, validation.Required),
		validation.Field(&c.TharsisUIURL, validation.Required),
		validation.Field(&c.SigningKeyProviderPluginType, validation.Required),
		validation.Field(&c.AuditEventRetentionDays, validation.Min(MinAuditEventRetentionDays)),
		validation.Field(&c.HTTPRateLimitCapacity, validation.Min(1)),
		validation.Field(&c.HTTPRateLimitRefillRate, validation.Min(0.0).Exclusive()),
		validation.Field(&c.MaxGraphQLComplexity, validation.Min(0)),
		validation.Field(&c.GraphQLRateLimitCapacity, validation.Min(1)),
		validation.Field(&c.GraphQLRateLimitRefillRate, validation.Min(0.0).Exclusive()),
		validation.Field(&c.FailedLoginCredentialsRateLimitCapacity, validation.Min(1)),
		validation.Field(&c.FailedLoginCredentialsRateLimitRefillRate, validation.Min(0.0).Exclusive()),
		validation.Field(&c.FailedLoginOIDCRateLimitCapacity, validation.Min(1)),
		validation.Field(&c.FailedLoginOIDCRateLimitRefillRate, validation.Min(0.0).Exclusive()),
		validation.Field(&c.FailedLoginIPRateLimitCapacity, validation.Min(1)),
		validation.Field(&c.FailedLoginIPRateLimitRefillRate, validation.Min(0.0).Exclusive()),
		validation.Field(&c.UserCredentialLoginEnabled, validation.By(func(any) error {
			if !c.UserCredentialLoginEnabled && len(c.OauthProviders) == 0 {
				return errors.New("must be true when no identity provider is configured")
			}
			return nil
		})),
	)
}

// Load returns an application configuration which is populated from the given configuration file and environment variables.
func Load(file string, logger logger.Logger) (*Config, error) {
	// default config
	c := Config{
		ServerPort:                                  defaultServerPort,
		GRPCServerPort:                              defaultGRPCServerPort,
		PrometheusServerPort:                        defaultPrometheusServerPort,
		MaxGraphQLComplexity:                        defaultMaxGraphQLComplexity,
		RateLimitStorePluginType:                    defaultRateLimitStorePluginType,
		MaxGRPCRecvMsgSize:                          defaultMaxGRPCRecvMsgSize,
		MaxGraphQLRequestBodySize:                   defaultMaxGraphQLRequestBodySize,
		ModuleRegistryMaxUploadSize:                 defaultModuleRegistryMaxUploadSize,
		PlanMaxUploadSize:                           defaultPlanMaxUploadSize,
		StateVersionMaxUploadSize:                   defaultStateVersionMaxUploadSize,
		VCSRepositorySizeLimit:                      defaultVCSRepositorySizeLimit,
		MaxLogStreamSizeBytes:                       defaultMaxLogStreamSizeBytes,
		AsyncTaskTimeout:                            defaultAsyncTaskTimeout,
		DBAutoMigrateEnabled:                        defaultDBAutoMigrateEnabled,
		OtelTraceEnabled:                            defaultOtelTraceEnabled,
		TerraformCLIVersionConstraint:               defaultTerraformCLIVersions,
		WorkspaceAssessmentIntervalHours:            defaultWorkspaceAssessmentIntervalHours,
		EmailEphemeralRetentionDays:                 defaultEmailEphemeralRetentionDays,
		AuditEventRetentionDays:                     MinAuditEventRetentionDays,
		WorkspaceAssessmentRunLimit:                 defaultWorkspaceAssessmentRunLimit,
		UserSessionAccessTokenExpirationMinutes:     defaultUserSessionAccessTokenExpirationMinutes,
		UserSessionRefreshTokenExpirationMinutes:    defaultUserSessionRefreshTokenExpirationMinutes,
		UserSessionMaxSessionsPerUser:               defaultUserSessionMaxSessionsPerUser,
		JWTSigningKeyDecommissionPeriodDays:         defaultJWTSigningKeyDecommissionPeriodDays,
		AuditCheckpointKeyDecommissionPeriodDays:    defaultAuditCheckpointKeyDecommissionPeriodDays,
		SigningKeyProviderPluginType:                defaultSigningKeyProviderPluginType,
		ServiceAccountClientSecretMaxExpirationDays: defaultServiceAccountClientSecretMaxExpirationDays,
		AdminLogTailStorePluginType:                 defaultAdminLogTailStorePluginType,
	}

	// load from YAML config file
	if file != "" {
		bytes, err := os.ReadFile(file)
		if err != nil {
			return nil, fmt.Errorf("failed to load config file: %w", err)
		}
		if err = yaml.Unmarshal(bytes, &c); err != nil {
			return nil, fmt.Errorf("failed to parse yaml config file: %w", err)
		}
		if err = checkRenamedYAMLSettings(bytes); err != nil {
			return nil, err
		}
	}

	if err := checkRenamedEnvSettings(); err != nil {
		return nil, err
	}

	// load from environment variables prefixed with "THARSIS_"
	if err := env.New("THARSIS_", logger.Infof).Load(&c); err != nil {
		return nil, fmt.Errorf("failed to load env variables: %w", err)
	}

	if c.TharsisAPIURL == "" {
		c.TharsisAPIURL = fmt.Sprintf("http://localhost:%s", c.ServerPort)
	}

	// Set service discovery host if it's not defined
	if c.ServiceDiscoveryHost == "" {
		apiURL, err := url.Parse(c.TharsisAPIURL)
		if err != nil {
			return nil, fmt.Errorf("invalid URL used for THARSIS_API_URL: %v", err)
		}
		c.ServiceDiscoveryHost = apiURL.Host
	}

	// Set external GRPC port if it's not defined
	if c.ExternalGRPCPort == "" {
		c.ExternalGRPCPort = c.GRPCServerPort
	}

	// Load OAUTH IDP config from environment is available
	oauthProviders, err := loadOauthConfigFromEnvironment()
	if err != nil {
		return nil, fmt.Errorf("failed to load oauth provider env variables: %w", err)
	}

	if len(oauthProviders) > 0 {
		c.OauthProviders = oauthProviders
	}

	// Load Federated Registry trust policies from environment if available
	federatedRegistryTrustPolicies, err := loadFederatedRegistryTrustPoliciesFromEnvironment()
	if err != nil {
		return nil, fmt.Errorf("failed to load federated registry trust policies from env variable: %w", err)
	}

	if len(federatedRegistryTrustPolicies) > 0 {
		c.FederatedRegistryTrustPolicies = federatedRegistryTrustPolicies
	}

	runners, err := loadRunnerConfigFromEnvironment()
	if err != nil {
		return nil, fmt.Errorf("failed to load runner env variables %w", err)
	}

	if len(runners) > 0 {
		c.InternalRunners = runners
	}

	if c.SigningKeyProviderPluginData == nil {
		c.SigningKeyProviderPluginData = make(map[string]string)
	}

	if c.SecretManagerPluginData == nil {
		c.SecretManagerPluginData = make(map[string]string)
	}

	if c.ObjectStorePluginData == nil {
		c.ObjectStorePluginData = make(map[string]string)
	}
	if c.RateLimitStorePluginData == nil {
		c.RateLimitStorePluginData = make(map[string]string)
	}

	if c.EmailClientPluginData == nil {
		c.EmailClientPluginData = make(map[string]string)
	}

	if c.LLMClientPluginData == nil {
		c.LLMClientPluginData = make(map[string]string)
	}

	// Load signing key provider plugin data
	for k, v := range loadPluginData("THARSIS_SIGNING_KEY_PROVIDER_PLUGIN_DATA_") {
		c.SigningKeyProviderPluginData[k] = v
	}

	// Load Secret Manager plugin data
	for k, v := range loadPluginData("THARSIS_SECRET_MANAGER_PLUGIN_DATA_") {
		c.SecretManagerPluginData[k] = v
	}

	// Load Object Store plugin data
	for k, v := range loadPluginData("THARSIS_OBJECT_STORE_PLUGIN_DATA_") {
		c.ObjectStorePluginData[k] = v
	}

	// Load Rate Limiter plugin data
	for k, v := range loadPluginData("THARSIS_RATE_LIMIT_STORE_PLUGIN_DATA_") {
		c.RateLimitStorePluginData[k] = v
	}

	// Load Email Client plugin data
	for k, v := range loadPluginData("THARSIS_EMAIL_CLIENT_PLUGIN_DATA_") {
		c.EmailClientPluginData[k] = v
	}

	// Load LLM Client plugin data
	for k, v := range loadPluginData("THARSIS_LLM_CLIENT_PLUGIN_DATA_") {
		c.LLMClientPluginData[k] = v
	}

	if c.AdminLogTailStorePluginData == nil {
		c.AdminLogTailStorePluginData = make(map[string]string)
	}

	// Load Admin Log Tail Store plugin data
	for k, v := range loadPluginData("THARSIS_ADMIN_LOG_TAIL_STORE_PLUGIN_DATA_") {
		c.AdminLogTailStorePluginData[k] = v
	}

	// Load MCP Server config from env vars
	if err := env.New("THARSIS_MCP_", logger.Infof).Load(&c.MCPServerConfig); err != nil {
		return nil, fmt.Errorf("failed to load MCP server config: %w", err)
	}

	// Default JWTIssuerURL to TharsisURL
	if c.JWTIssuerURL == "" {
		c.JWTIssuerURL = c.TharsisAPIURL
	}

	// Default TharsisUIURL to the API since we are running the UI from the API
	if c.TharsisUIURL == "" {
		c.TharsisUIURL = c.TharsisAPIURL
	}

	// Default to UI URL
	if c.CorsAllowedOrigins == "" {
		c.CorsAllowedOrigins = c.TharsisUIURL
	}

	c.resolveHTTPRateLimit(logger)
	c.resolveGraphQLRateLimit(logger)
	c.resolveFailedLoginRateLimit()

	// validation
	if err := c.Validate(); err != nil {
		return nil, fmt.Errorf("invalid config: %w", err)
	}

	return &c, nil
}

// resolveFailedLoginRateLimit fills in the failed login limits' defaults. Zero means unset.
func (c *Config) resolveFailedLoginRateLimit() {
	if c.FailedLoginCredentialsRateLimitCapacity == 0 {
		c.FailedLoginCredentialsRateLimitCapacity = defaultFailedLoginCredentialsRateLimitCapacity
	}
	if c.FailedLoginCredentialsRateLimitRefillRate == 0 {
		c.FailedLoginCredentialsRateLimitRefillRate = defaultFailedLoginCredentialsRateLimitRefillRate
	}
	if c.FailedLoginOIDCRateLimitCapacity == 0 {
		c.FailedLoginOIDCRateLimitCapacity = defaultFailedLoginOIDCRateLimitCapacity
	}
	if c.FailedLoginOIDCRateLimitRefillRate == 0 {
		c.FailedLoginOIDCRateLimitRefillRate = defaultFailedLoginOIDCRateLimitRefillRate
	}
	if c.FailedLoginIPRateLimitCapacity == 0 {
		c.FailedLoginIPRateLimitCapacity = defaultFailedLoginIPRateLimitCapacity
	}
	if c.FailedLoginIPRateLimitRefillRate == 0 {
		c.FailedLoginIPRateLimitRefillRate = defaultFailedLoginIPRateLimitRefillRate
	}
}

// resolveGraphQLRateLimit fills in the GraphQL rate limit capacity and refill rate. Zero means unset. The
// deprecated MaxGraphQLComplexity is used for both when neither is set.
func (c *Config) resolveGraphQLRateLimit(logger logger.Logger) {
	if c.MaxGraphQLComplexity != 0 {
		logger.Warnf("max_graphql_complexity (THARSIS_MAX_GRAPHQL_COMPLEXITY) is deprecated; use " +
			"graphql_rate_limit_capacity (THARSIS_GRAPHQL_RATE_LIMIT_CAPACITY) and graphql_rate_limit_refill_rate " +
			"(THARSIS_GRAPHQL_RATE_LIMIT_REFILL_RATE)")
		if c.GraphQLRateLimitCapacity == 0 && c.GraphQLRateLimitRefillRate == 0 {
			c.GraphQLRateLimitCapacity = c.MaxGraphQLComplexity
			c.GraphQLRateLimitRefillRate = float64(c.MaxGraphQLComplexity)
		}
	}

	if c.GraphQLRateLimitCapacity == 0 {
		c.GraphQLRateLimitCapacity = defaultGraphQLRateLimitCapacity
	}
	if c.GraphQLRateLimitRefillRate == 0 {
		c.GraphQLRateLimitRefillRate = defaultGraphQLRateLimitRefillRate
	}
}

// resolveHTTPRateLimit fills in the HTTP rate limit capacity and refill rate. Zero means unset, so the
// defaults are applied here rather than in Load, where they would hide whether the deprecated setting is used.
func (c *Config) resolveHTTPRateLimit(logger logger.Logger) {
	if c.HTTPRateLimit != 0 {
		logger.Warnf("http_rate_limit (THARSIS_HTTP_RATE_LIMIT) is deprecated; use http_rate_limit_capacity " +
			"(THARSIS_HTTP_RATE_LIMIT_CAPACITY) and http_rate_limit_refill_rate (THARSIS_HTTP_RATE_LIMIT_REFILL_RATE)")
		if c.HTTPRateLimitCapacity == 0 && c.HTTPRateLimitRefillRate == 0 {
			c.HTTPRateLimitCapacity = c.HTTPRateLimit
			c.HTTPRateLimitRefillRate = float64(c.HTTPRateLimit)
		}
	}

	if c.HTTPRateLimitCapacity == 0 {
		c.HTTPRateLimitCapacity = defaultHTTPRateLimitCapacity
	}
	if c.HTTPRateLimitRefillRate == 0 {
		c.HTTPRateLimitRefillRate = defaultHTTPRateLimitRefillRate
	}

	if c.HTTPRateLimitRefillRate > 0 && float64(c.HTTPRateLimitCapacity) < c.HTTPRateLimitRefillRate {
		logger.Warnf("http_rate_limit_capacity (%d) is lower than http_rate_limit_refill_rate (%g), "+
			"so a burst is smaller than one second of refill", c.HTTPRateLimitCapacity, c.HTTPRateLimitRefillRate)
	}
}

// renamedYAMLSettings maps removed YAML keys to the keys that replaced them. The YAML parser ignores unknown keys,
// so without this check a deployment still using an old key would silently run with the default.
var renamedYAMLSettings = map[string]string{
	"jws_provider_plugin_type": "signing_key_provider_plugin_type",
	"jws_provider_plugin_data": "signing_key_provider_plugin_data",
}

// renamedEnvSettings maps removed environment variables, or prefixes ending in "_", to their replacements.
var renamedEnvSettings = map[string]string{
	"THARSIS_JWS_PROVIDER_PLUGIN_TYPE":  "THARSIS_SIGNING_KEY_PROVIDER_PLUGIN_TYPE",
	"THARSIS_JWS_PROVIDER_PLUGIN_DATA_": "THARSIS_SIGNING_KEY_PROVIDER_PLUGIN_DATA_",
}

// checkRenamedYAMLSettings refuses a config file that sets a renamed key.
func checkRenamedYAMLSettings(data []byte) error {
	var raw map[string]any
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return fmt.Errorf("failed to parse yaml config file: %w", err)
	}

	for oldKey, newKey := range renamedYAMLSettings {
		if _, ok := raw[oldKey]; ok {
			return fmt.Errorf("config file setting %s was renamed to %s; update the configuration", oldKey, newKey)
		}
	}

	return nil
}

// checkRenamedEnvSettings refuses an environment that sets a renamed variable.
func checkRenamedEnvSettings() error {
	for _, e := range os.Environ() {
		key, _, _ := strings.Cut(e, "=")
		for oldName, newName := range renamedEnvSettings {
			matches := key == oldName
			if strings.HasSuffix(oldName, "_") {
				matches = strings.HasPrefix(key, oldName)
			}
			if matches {
				return fmt.Errorf("environment variable %s was renamed to %s; update the configuration",
					key, newName+strings.TrimPrefix(key, oldName))
			}
		}
	}

	return nil
}

func loadPluginData(envPrefix string) map[string]string {
	pluginData := make(map[string]string)

	for _, e := range os.Environ() {
		pair := strings.SplitN(e, "=", 2)

		key := pair[0]
		val := pair[1]

		if strings.HasPrefix(key, envPrefix) {
			pluginDataKey := strings.ToLower(key[len(envPrefix):])
			pluginData[pluginDataKey] = val
		}
	}

	return pluginData
}

// CLILoginIDP returns the identity provider that CLI logins are proxied to, or nil if no oauth providers
// are configured. It is the provider whose client ID is CLILoginOIDCClientID, or the first provider.
func (c *Config) CLILoginIDP() (*IdpConfig, error) {
	if len(c.OauthProviders) == 0 {
		return nil, nil
	}

	if c.CLILoginOIDCClientID == "" {
		return &c.OauthProviders[0], nil
	}

	for i := range c.OauthProviders {
		if c.OauthProviders[i].ClientID == c.CLILoginOIDCClientID {
			return &c.OauthProviders[i], nil
		}
	}

	return nil, errors.New("no oauth provider has the CLI login client ID %q", c.CLILoginOIDCClientID)
}

func loadOauthConfigFromEnvironment() ([]IdpConfig, error) {
	var idpConfigs []IdpConfig
	for _, e := range os.Environ() {
		pair := strings.SplitN(e, "=", 2)

		key := pair[0]
		val := pair[1]
		if strings.HasPrefix(key, envOidcProviderConfigPrefix) && strings.HasSuffix(key, "_ISSUER_URL") {
			// Build IDP config
			index := key[len(envOidcProviderConfigPrefix) : len(key)-len("_ISSUER_URL")]
			issuerURL := val

			clientIDKey := envOidcProviderConfigPrefix + index + "_CLIENT_ID"
			clientSecretKey := envOidcProviderConfigPrefix + index + "_CLIENT_SECRET"
			usernameClaimKey := envOidcProviderConfigPrefix + index + "_USERNAME_CLAIM"
			scopeKey := envOidcProviderConfigPrefix + index + "_SCOPE"
			externalIDClaimKey := envOidcProviderConfigPrefix + index + "_EXTERNAL_ID_CLAIM"
			emailLinkingKey := envOidcProviderConfigPrefix + index + "_EMAIL_LINKING"
			allowAdminBootstrapKey := envOidcProviderConfigPrefix + index + "_ALLOW_ADMIN_BOOTSTRAP"

			clientID := os.Getenv(clientIDKey)
			clientSecret := os.Getenv(clientSecretKey)
			usernameClaim := os.Getenv(usernameClaimKey)
			scope := os.Getenv(scopeKey)
			externalIDClaim := os.Getenv(externalIDClaimKey)

			emailLinking := false
			if v := os.Getenv(emailLinkingKey); v != "" {
				parsed, err := strconv.ParseBool(v)
				if err != nil {
					return nil, fmt.Errorf("invalid value for %s: %w", emailLinkingKey, err)
				}
				emailLinking = parsed
			}

			allowAdminBootstrap := false
			if v := os.Getenv(allowAdminBootstrapKey); v != "" {
				parsed, err := strconv.ParseBool(v)
				if err != nil {
					return nil, fmt.Errorf("invalid value for %s: %w", allowAdminBootstrapKey, err)
				}
				allowAdminBootstrap = parsed
			}

			if clientID == "" {
				return nil, errors.New(clientIDKey + " environment variable is required")
			}

			if usernameClaim == "" {
				usernameClaim = "sub"
			}

			idpConfigs = append(idpConfigs, IdpConfig{
				IssuerURL:           issuerURL,
				ClientID:            clientID,
				ClientSecret:        clientSecret,
				UsernameClaim:       usernameClaim,
				Scope:               scope,
				ExternalIDClaim:     externalIDClaim,
				EmailLinking:        emailLinking,
				AllowAdminBootstrap: allowAdminBootstrap,
			})
		}
	}
	return idpConfigs, nil
}

func loadFederatedRegistryTrustPoliciesFromEnvironment() ([]FederatedRegistryTrustPolicy, error) {
	var federatedRegistryTrustPolicies []FederatedRegistryTrustPolicy

	val, ok := os.LookupEnv(envFederatedRegistryTrustPolicyName)
	if ok {
		if err := json.Unmarshal([]byte(val), &federatedRegistryTrustPolicies); err != nil {
			return nil, errors.Wrap(err, "failed to unmarshal federated registry trust policies")
		}
	}

	return federatedRegistryTrustPolicies, nil
}

func loadRunnerConfigFromEnvironment() ([]RunnerConfig, error) {
	var runnerConfigs []RunnerConfig
	for _, e := range os.Environ() {
		pair := strings.SplitN(e, "=", 2)

		key := pair[0]
		val := pair[1]
		if strings.HasPrefix(key, envRunnerConfigPrefix) && strings.HasSuffix(key, "_NAME") {
			// Build runner config
			index := key[len(envRunnerConfigPrefix) : len(key)-len("_NAME")]
			name := val

			dispatcherTypeKey := envRunnerConfigPrefix + index + "_JOB_DISPATCHER_TYPE"
			dispatcherDataKey := envRunnerConfigPrefix + index + "_JOB_DISPATCHER_DATA_"
			startupDelayKey := envRunnerConfigPrefix + index + "_STARTUP_DELAY"

			dispatcherType := os.Getenv(dispatcherTypeKey)

			if dispatcherType == "" {
				return nil, errors.New(dispatcherTypeKey + " environment variable is required")
			}

			jobDispatcherData := make(map[string]string)

			// Load Job Dispatcher plugin data
			for k, v := range loadPluginData(dispatcherDataKey) {
				jobDispatcherData[k] = v
			}

			var startupDelay int
			if v := os.Getenv(startupDelayKey); v != "" {
				if _, err := fmt.Sscanf(v, "%d", &startupDelay); err != nil {
					return nil, errors.New("%s must be an integer number of seconds", startupDelayKey)
				}
			}

			runnerConfigs = append(runnerConfigs, RunnerConfig{
				Name:              name,
				JobDispatcherType: dispatcherType,
				JobDispatcherData: jobDispatcherData,
				StartupDelay:      startupDelay,
			})
		}
	}
	return runnerConfigs, nil
}
