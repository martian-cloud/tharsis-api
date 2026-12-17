package resolver

import (
	"context"
	"reflect"
	"sort"
	"strings"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/apiserver/config"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
)

// ConfigResolver resolves the API config
type ConfigResolver struct {
	cfg *config.Config
}

// ServerPort resolver
func (r *ConfigResolver) ServerPort() string {
	return r.cfg.ServerPort
}

// TharsisAPIURL resolver
func (r *ConfigResolver) TharsisAPIURL() string {
	return r.cfg.TharsisAPIURL
}

// TharsisUIURL resolver
func (r *ConfigResolver) TharsisUIURL() string {
	return r.cfg.TharsisUIURL
}

// TharsisSupportURL resolver
func (r *ConfigResolver) TharsisSupportURL() string {
	return r.cfg.TharsisSupportURL
}

// TLSEnabled resolver
func (r *ConfigResolver) TLSEnabled() bool {
	return r.cfg.TLSEnabled
}

// JWTIssuerURL resolver
func (r *ConfigResolver) JWTIssuerURL() string {
	return r.cfg.JWTIssuerURL
}

// DBHost resolver
func (r *ConfigResolver) DBHost() string {
	return r.cfg.DBHost
}

// DBName resolver
func (r *ConfigResolver) DBName() string {
	return r.cfg.DBName
}

// DBSSLMode resolver
func (r *ConfigResolver) DBSSLMode() string {
	return r.cfg.DBSSLMode
}

// DBPort resolver
func (r *ConfigResolver) DBPort() int32 {
	return int32(r.cfg.DBPort)
}

// DBMaxConnections resolver
func (r *ConfigResolver) DBMaxConnections() int32 {
	return int32(r.cfg.DBMaxConnections)
}

// DBAutoMigrateEnabled resolver
func (r *ConfigResolver) DBAutoMigrateEnabled() bool {
	return r.cfg.DBAutoMigrateEnabled
}

// CLILoginOIDCClientID resolver
func (r *ConfigResolver) CLILoginOIDCClientID() *string {
	if r.cfg.CLILoginOIDCClientID == "" {
		return nil
	}
	return &r.cfg.CLILoginOIDCClientID
}

// OIDCInternalIdentityProviderClientID resolver. The client ID is no longer configurable; it is reported here
// so the field keeps working for existing clients.
func (r *ConfigResolver) OIDCInternalIdentityProviderClientID() string {
	return auth.TharsisOAuthClientID
}

// MaxGraphQLComplexity resolver. It reports the GraphQL rate limit capacity, which is the largest cost of one query.
func (r *ConfigResolver) MaxGraphQLComplexity() int32 {
	return int32(r.cfg.GraphQLRateLimitCapacity)
}

// ModuleRegistryMaxUploadSize resolver
func (r *ConfigResolver) ModuleRegistryMaxUploadSize() int32 {
	return int32(r.cfg.ModuleRegistryMaxUploadSize)
}

// AsyncTaskTimeout resolver
func (r *ConfigResolver) AsyncTaskTimeout() int32 {
	return int32(r.cfg.AsyncTaskTimeout)
}

// VCSRepositorySizeLimit resolver
func (r *ConfigResolver) VCSRepositorySizeLimit() int32 {
	return int32(r.cfg.VCSRepositorySizeLimit)
}

// HTTPRateLimit resolver returns the HTTP rate limit capacity, the same value sent in X-RateLimit-Limit.
func (r *ConfigResolver) HTTPRateLimit() int32 {
	return int32(r.cfg.HTTPRateLimitCapacity)
}

// RateLimits resolver
func (r *ConfigResolver) RateLimits() *RateLimitsConfigResolver {
	return &RateLimitsConfigResolver{cfg: r.cfg}
}

// OtelTraceEnabled resolver
func (r *ConfigResolver) OtelTraceEnabled() bool {
	return r.cfg.OtelTraceEnabled
}

// OtelTraceType resolver
func (r *ConfigResolver) OtelTraceType() *string {
	if r.cfg.OtelTraceType == "" {
		return nil
	}
	return &r.cfg.OtelTraceType
}

// OtelTraceCollectorHost resolver
func (r *ConfigResolver) OtelTraceCollectorHost() *string {
	if r.cfg.OtelTraceCollectorHost == "" {
		return nil
	}
	return &r.cfg.OtelTraceCollectorHost
}

// OtelTraceCollectorPort resolver
func (r *ConfigResolver) OtelTraceCollectorPort() int32 {
	return int32(r.cfg.OtelTraceCollectorPort)
}

// ServiceDiscoveryHost resolver
func (r *ConfigResolver) ServiceDiscoveryHost() string {
	return r.cfg.ServiceDiscoveryHost
}

// TerraformCLIVersionConstraint resolver
func (r *ConfigResolver) TerraformCLIVersionConstraint() string {
	return r.cfg.TerraformCLIVersionConstraint
}

// WorkspaceAssessmentIntervalHours resolver
func (r *ConfigResolver) WorkspaceAssessmentIntervalHours() int32 {
	return int32(r.cfg.WorkspaceAssessmentIntervalHours)
}

// WorkspaceAssessmentRunLimit resolver
func (r *ConfigResolver) WorkspaceAssessmentRunLimit() int32 {
	return int32(r.cfg.WorkspaceAssessmentRunLimit)
}

// UserSessionAccessTokenExpirationMinutes resolver
func (r *ConfigResolver) UserSessionAccessTokenExpirationMinutes() int32 {
	return int32(r.cfg.UserSessionAccessTokenExpirationMinutes)
}

// UserSessionRefreshTokenExpirationMinutes resolver
func (r *ConfigResolver) UserSessionRefreshTokenExpirationMinutes() int32 {
	return int32(r.cfg.UserSessionRefreshTokenExpirationMinutes)
}

// UserSessionMaxSessionsPerUser resolver
func (r *ConfigResolver) UserSessionMaxSessionsPerUser() int32 {
	return int32(r.cfg.UserSessionMaxSessionsPerUser)
}

// CorsAllowedOrigins resolver
func (r *ConfigResolver) CorsAllowedOrigins() string {
	return r.cfg.CorsAllowedOrigins
}

// JWTSigningKeyRotationPeriodDays resolver
func (r *ConfigResolver) JWTSigningKeyRotationPeriodDays() int32 {
	return int32(r.cfg.JWTSigningKeyRotationPeriodDays)
}

// JWTSigningKeyDecommissionPeriodDays resolver
func (r *ConfigResolver) JWTSigningKeyDecommissionPeriodDays() int32 {
	return int32(r.cfg.JWTSigningKeyDecommissionPeriodDays)
}

// UserCredentialLoginEnabled resolver
func (r *ConfigResolver) UserCredentialLoginEnabled() bool {
	return r.cfg.UserCredentialLoginEnabled
}

// DisableSensitiveVariableFeature resolver
func (r *ConfigResolver) DisableSensitiveVariableFeature() bool {
	return r.cfg.DisableSensitiveVariableFeature
}

// SCIMTokenMaxExpirationDays resolver
func (r *ConfigResolver) SCIMTokenMaxExpirationDays() int32 {
	return int32(r.cfg.SCIMTokenMaxExpirationDays)
}

// ServiceAccountClientSecretMaxExpirationDays resolver
func (r *ConfigResolver) ServiceAccountClientSecretMaxExpirationDays() int32 {
	return int32(r.cfg.ServiceAccountClientSecretMaxExpirationDays)
}

// EmailFooter resolver
func (r *ConfigResolver) EmailFooter() *string {
	if r.cfg.EmailFooter == "" {
		return nil
	}
	return &r.cfg.EmailFooter
}

// EmailEphemeralRetentionDays resolver
func (r *ConfigResolver) EmailEphemeralRetentionDays() int32 {
	return int32(r.cfg.EmailEphemeralRetentionDays)
}

// ObjectStorePluginType resolver
func (r *ConfigResolver) ObjectStorePluginType() string {
	return r.cfg.ObjectStorePluginType
}

// RateLimitStorePluginType resolver
func (r *ConfigResolver) RateLimitStorePluginType() string {
	return r.cfg.RateLimitStorePluginType
}

// SigningKeyProviderPluginType resolver
func (r *ConfigResolver) SigningKeyProviderPluginType() string {
	return r.cfg.SigningKeyProviderPluginType
}

// SecretManagerPluginType resolver
func (r *ConfigResolver) SecretManagerPluginType() string {
	return r.cfg.SecretManagerPluginType
}

// EmailClientPluginType resolver
func (r *ConfigResolver) EmailClientPluginType() string {
	return r.cfg.EmailClientPluginType
}

// AdminLogTailStorePluginType resolver
func (r *ConfigResolver) AdminLogTailStorePluginType() string {
	return r.cfg.AdminLogTailStorePluginType
}

// AIEnabled resolver
func (r *ConfigResolver) AIEnabled() bool {
	return r.cfg.AIEnabled
}

// TLSCertFile resolver
func (r *ConfigResolver) TLSCertFile() string {
	return r.cfg.TLSCertFile
}

// TLSKeyFile resolver
func (r *ConfigResolver) TLSKeyFile() string {
	return r.cfg.TLSKeyFile
}

// AdminUserEmail resolver
func (r *ConfigResolver) AdminUserEmail() string {
	return r.cfg.AdminUserEmail
}

// SensitiveFields resolver
func (r *ConfigResolver) SensitiveFields() []string {
	t := reflect.TypeFor[config.Config]()

	fields := []string{}
	for field := range t.Fields() {
		if field.Tag.Get("sensitive") == "true" {
			fields = append(fields, strings.ToLower(field.Name))
		}
	}

	sort.Strings(fields)
	return fields
}

// IdpConfigResolver resolves IDP config
type IdpConfigResolver struct {
	cfg *config.IdpConfig
}

// OauthProviders resolver
func (r *ConfigResolver) OauthProviders() []*IdpConfigResolver {
	var resolvers []*IdpConfigResolver
	for i := range r.cfg.OauthProviders {
		resolvers = append(resolvers, &IdpConfigResolver{cfg: &r.cfg.OauthProviders[i]})
	}
	return resolvers
}

// FederatedRegistryTrustPolicyResolver resolves federated registry trust policy
type FederatedRegistryTrustPolicyResolver struct {
	cfg *config.FederatedRegistryTrustPolicy
}

// FederatedRegistryTrustPolicies resolver
func (r *ConfigResolver) FederatedRegistryTrustPolicies() []*FederatedRegistryTrustPolicyResolver {
	var resolvers []*FederatedRegistryTrustPolicyResolver
	for i := range r.cfg.FederatedRegistryTrustPolicies {
		resolvers = append(resolvers, &FederatedRegistryTrustPolicyResolver{cfg: &r.cfg.FederatedRegistryTrustPolicies[i]})
	}
	return resolvers
}

// RunnerConfigResolver resolves runner config
type RunnerConfigResolver struct {
	cfg *config.RunnerConfig
}

// InternalRunners resolver
func (r *ConfigResolver) InternalRunners() []*RunnerConfigResolver {
	var resolvers []*RunnerConfigResolver
	for i := range r.cfg.InternalRunners {
		resolvers = append(resolvers, &RunnerConfigResolver{cfg: &r.cfg.InternalRunners[i]})
	}
	return resolvers
}

// PluginDataEntryResolver resolves plugin data entries
type PluginDataEntryResolver struct {
	Key   string
	Value string
}

// ObjectStorePluginData resolver
func (r *ConfigResolver) ObjectStorePluginData() []*PluginDataEntryResolver {
	return mapToPluginDataEntries(r.cfg.ObjectStorePluginData)
}

// RateLimitStorePluginData resolver
func (r *ConfigResolver) RateLimitStorePluginData() []*PluginDataEntryResolver {
	return mapToPluginDataEntries(r.cfg.RateLimitStorePluginData)
}

// SigningKeyProviderPluginData resolver
func (r *ConfigResolver) SigningKeyProviderPluginData() []*PluginDataEntryResolver {
	return mapToPluginDataEntries(r.cfg.SigningKeyProviderPluginData)
}

// SecretManagerPluginData resolver
func (r *ConfigResolver) SecretManagerPluginData() []*PluginDataEntryResolver {
	return mapToPluginDataEntries(r.cfg.SecretManagerPluginData)
}

// EmailClientPluginData resolver
func (r *ConfigResolver) EmailClientPluginData() []*PluginDataEntryResolver {
	return mapToPluginDataEntries(r.cfg.EmailClientPluginData)
}

// AdminLogTailStorePluginData resolver
func (r *ConfigResolver) AdminLogTailStorePluginData() []*PluginDataEntryResolver {
	return mapToPluginDataEntries(r.cfg.AdminLogTailStorePluginData)
}

// MCPServerConfig resolver
func (r *ConfigResolver) MCPServerConfig() *MCPServerConfigResolver {
	return &MCPServerConfigResolver{cfg: &r.cfg.MCPServerConfig}
}

// RateLimitsConfigResolver resolves the rate limits config
type RateLimitsConfigResolver struct {
	cfg *config.Config
}

// HTTP resolver
func (r *RateLimitsConfigResolver) HTTP() *RateLimitConfigResolver {
	return &RateLimitConfigResolver{capacity: r.cfg.HTTPRateLimitCapacity, refillRate: r.cfg.HTTPRateLimitRefillRate}
}

// GraphQL resolver
func (r *RateLimitsConfigResolver) GraphQL() *RateLimitConfigResolver {
	return &RateLimitConfigResolver{capacity: r.cfg.GraphQLRateLimitCapacity, refillRate: r.cfg.GraphQLRateLimitRefillRate}
}

// FailedLoginCredentials resolver
func (r *RateLimitsConfigResolver) FailedLoginCredentials() *RateLimitConfigResolver {
	return &RateLimitConfigResolver{capacity: r.cfg.FailedLoginCredentialsRateLimitCapacity, refillRate: r.cfg.FailedLoginCredentialsRateLimitRefillRate}
}

// FailedLoginOIDC resolver
func (r *RateLimitsConfigResolver) FailedLoginOIDC() *RateLimitConfigResolver {
	return &RateLimitConfigResolver{capacity: r.cfg.FailedLoginOIDCRateLimitCapacity, refillRate: r.cfg.FailedLoginOIDCRateLimitRefillRate}
}

// FailedLoginIP resolver
func (r *RateLimitsConfigResolver) FailedLoginIP() *RateLimitConfigResolver {
	return &RateLimitConfigResolver{capacity: r.cfg.FailedLoginIPRateLimitCapacity, refillRate: r.cfg.FailedLoginIPRateLimitRefillRate}
}

// RateLimitConfigResolver resolves one rate limit
type RateLimitConfigResolver struct {
	capacity   int
	refillRate float64
}

// Capacity resolver
func (r *RateLimitConfigResolver) Capacity() int32 {
	return int32(r.capacity)
}

// RefillRate resolver
func (r *RateLimitConfigResolver) RefillRate() float64 {
	return r.refillRate
}

// MCPServerConfigResolver resolves MCP server config
type MCPServerConfigResolver struct {
	cfg *config.MCPServerConfig
}

// EnabledToolsets resolver
func (r *MCPServerConfigResolver) EnabledToolsets() []string {
	return strings.Split(r.cfg.EnabledToolsets, ",")
}

// EnabledTools resolver
func (r *MCPServerConfigResolver) EnabledTools() []string {
	return strings.Split(r.cfg.EnabledTools, ",")
}

// ReadOnly resolver
func (r *MCPServerConfigResolver) ReadOnly() bool {
	return r.cfg.ReadOnly
}

// IssuerURL resolver
func (r *IdpConfigResolver) IssuerURL() string {
	return r.cfg.IssuerURL
}

// ClientID resolver
func (r *IdpConfigResolver) ClientID() string {
	return r.cfg.ClientID
}

// UsernameClaim resolver
func (r *IdpConfigResolver) UsernameClaim() string {
	return r.cfg.UsernameClaim
}

// Scope resolver
func (r *IdpConfigResolver) Scope() string {
	return r.cfg.Scope
}

// ExternalIDClaim resolver. An unset claim is reported as "sub", the claim used in its place.
func (r *IdpConfigResolver) ExternalIDClaim() string {
	if r.cfg.ExternalIDClaim == "" {
		return "sub"
	}
	return r.cfg.ExternalIDClaim
}

// EmailLinking resolver
func (r *IdpConfigResolver) EmailLinking() bool {
	return r.cfg.EmailLinking
}

// AllowAdminBootstrap resolver
func (r *IdpConfigResolver) AllowAdminBootstrap() bool {
	return r.cfg.AllowAdminBootstrap
}

// Name resolver
func (r *RunnerConfigResolver) Name() string {
	return r.cfg.Name
}

// JobDispatcherType resolver
func (r *RunnerConfigResolver) JobDispatcherType() string {
	return r.cfg.JobDispatcherType
}

// JobDispatcherData resolver
func (r *RunnerConfigResolver) JobDispatcherData() []*PluginDataEntryResolver {
	return mapToPluginDataEntries(r.cfg.JobDispatcherData)
}

// IssuerURL resolver
func (r *FederatedRegistryTrustPolicyResolver) IssuerURL() string {
	return r.cfg.IssuerURL
}

// Subject resolver
func (r *FederatedRegistryTrustPolicyResolver) Subject() *string {
	return r.cfg.Subject
}

// Audience resolver
func (r *FederatedRegistryTrustPolicyResolver) Audience() *string {
	return r.cfg.Audience
}

// GroupGlobPatterns resolver
func (r *FederatedRegistryTrustPolicyResolver) GroupGlobPatterns() []string {
	return r.cfg.GroupGlobPatterns
}

// Helper functions
func mapToPluginDataEntries(data map[string]string) []*PluginDataEntryResolver {
	var entries []*PluginDataEntryResolver
	for k, v := range data {
		entries = append(entries, &PluginDataEntryResolver{Key: k, Value: v})
	}
	return entries
}

func configQuery(ctx context.Context) (*ConfigResolver, error) {
	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return nil, err
	}

	config := getConfig(ctx)

	if !caller.IsAdminModeActivated(ctx) {
		config = filterSensitiveFields(*config)
	}

	return &ConfigResolver{
		cfg: config,
	}, nil
}

func filterSensitiveFields(cfg config.Config) *config.Config {
	// Create a copy of the config
	filtered := cfg
	redactSensitiveFields(reflect.ValueOf(&filtered).Elem())
	return &filtered
}

// redactSensitiveFields redacts the struct's fields marked as sensitive, including the fields of nested structs
// and of structs in slices (e.g. an oauth provider's client secret). The struct is a copy, but its slices still
// share their elements with the original, so a slice is copied before any of its elements are redacted.
func redactSensitiveFields(v reflect.Value) {
	t := v.Type()

	for i := 0; i < v.NumField(); i++ {
		fieldValue := v.Field(i)
		if !fieldValue.CanSet() {
			continue
		}

		// Check if field is marked as sensitive
		if t.Field(i).Tag.Get("sensitive") == "true" {
			switch fieldValue.Kind() {
			case reflect.String:
				fieldValue.SetString("***")
			case reflect.Map:
				fieldValue.Set(reflect.MakeMap(fieldValue.Type()))
			case reflect.Slice:
				fieldValue.Set(reflect.MakeSlice(fieldValue.Type(), 0, 0))
			}
			continue
		}

		switch fieldValue.Kind() {
		case reflect.Struct:
			redactSensitiveFields(fieldValue)
		case reflect.Slice:
			if fieldValue.Type().Elem().Kind() != reflect.Struct || fieldValue.Len() == 0 {
				continue
			}
			copied := reflect.MakeSlice(fieldValue.Type(), fieldValue.Len(), fieldValue.Len())
			reflect.Copy(copied, fieldValue)
			for j := 0; j < copied.Len(); j++ {
				redactSensitiveFields(copied.Index(j))
			}
			fieldValue.Set(copied)
		}
	}
}
