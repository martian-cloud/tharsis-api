package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
)

func TestLoadOauthConfigFromEnvironment(t *testing.T) {
	t.Setenv(envOidcProviderConfigPrefix+"0_ISSUER_URL", "https://login.microsoftonline.com/tenant-id/v2.0")
	t.Setenv(envOidcProviderConfigPrefix+"0_CLIENT_ID", "tharsis")
	t.Setenv(envOidcProviderConfigPrefix+"0_SCOPE", "openid profile email")
	t.Setenv(envOidcProviderConfigPrefix+"0_EXTERNAL_ID_CLAIM", "oid")
	t.Setenv(envOidcProviderConfigPrefix+"0_EMAIL_LINKING", "true")
	t.Setenv(envOidcProviderConfigPrefix+"0_ALLOW_ADMIN_BOOTSTRAP", "true")

	idps, err := loadOauthConfigFromEnvironment()
	require.NoError(t, err)
	require.Len(t, idps, 1)

	assert.Equal(t, IdpConfig{
		IssuerURL:           "https://login.microsoftonline.com/tenant-id/v2.0",
		ClientID:            "tharsis",
		UsernameClaim:       "sub",
		Scope:               "openid profile email",
		ExternalIDClaim:     "oid",
		EmailLinking:        true,
		AllowAdminBootstrap: true,
	}, idps[0])
}

func TestLoadOauthConfigFromEnvironment_InvalidEmailLinking(t *testing.T) {
	t.Setenv(envOidcProviderConfigPrefix+"0_ISSUER_URL", "https://idp.example.com")
	t.Setenv(envOidcProviderConfigPrefix+"0_CLIENT_ID", "tharsis")
	t.Setenv(envOidcProviderConfigPrefix+"0_EMAIL_LINKING", "sometimes")

	_, err := loadOauthConfigFromEnvironment()
	assert.ErrorContains(t, err, envOidcProviderConfigPrefix+"0_EMAIL_LINKING")
}

func TestLoadOauthConfigFromEnvironment_InvalidAllowAdminBootstrap(t *testing.T) {
	t.Setenv(envOidcProviderConfigPrefix+"0_ISSUER_URL", "https://idp.example.com")
	t.Setenv(envOidcProviderConfigPrefix+"0_CLIENT_ID", "tharsis")
	t.Setenv(envOidcProviderConfigPrefix+"0_ALLOW_ADMIN_BOOTSTRAP", "sometimes")

	_, err := loadOauthConfigFromEnvironment()
	assert.ErrorContains(t, err, envOidcProviderConfigPrefix+"0_ALLOW_ADMIN_BOOTSTRAP")
}

func TestConfigValidate_UserCredentialLogin(t *testing.T) {
	valid := Config{
		ServerPort:                   "8000",
		GRPCServerPort:               "50051",
		ObjectStorePluginType:        "aws_s3",
		TharsisAPIURL:                "https://api.example.com",
		TharsisUIURL:                 "https://example.com",
		SigningKeyProviderPluginType: "memory",
	}
	idp := []IdpConfig{{IssuerURL: "https://idp.example.com"}}

	tests := []struct {
		name      string
		enabled   bool
		providers []IdpConfig
		wantErr   bool
	}{
		{name: "disabled without identity providers", wantErr: true},
		{name: "enabled without identity providers", enabled: true},
		{name: "disabled with identity providers", providers: idp},
		{name: "enabled with identity providers", enabled: true, providers: idp},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			cfg := valid
			cfg.UserCredentialLoginEnabled = test.enabled
			cfg.OauthProviders = test.providers

			err := cfg.Validate()
			if test.wantErr {
				assert.ErrorContains(t, err, "UserCredentialLoginEnabled")
				return
			}
			assert.NoError(t, err)
		})
	}
}

func TestConfigValidate_PrometheusServerPort(t *testing.T) {
	valid := Config{
		ServerPort:                   "8000",
		GRPCServerPort:               "50051",
		ObjectStorePluginType:        "aws_s3",
		TharsisAPIURL:                "https://api.example.com",
		TharsisUIURL:                 "https://example.com",
		SigningKeyProviderPluginType: "memory",
		UserCredentialLoginEnabled:   true,
	}

	tests := []struct {
		name              string
		port              string
		expectErrorFields string
	}{
		{name: "default port", port: defaultPrometheusServerPort},
		{name: "custom port", port: "21434"},
		{name: "not a number", port: "metrics", expectErrorFields: "PrometheusServerPort"},
		{name: "out of range", port: "70000", expectErrorFields: "PrometheusServerPort"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			cfg := valid
			cfg.PrometheusServerPort = test.port

			err := cfg.Validate()
			if test.expectErrorFields != "" {
				assert.ErrorContains(t, err, test.expectErrorFields)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestCheckRenamedEnvSettings(t *testing.T) {
	t.Run("old provider type", func(t *testing.T) {
		t.Setenv("THARSIS_JWS_PROVIDER_PLUGIN_TYPE", "awskms")
		assert.ErrorContains(t, checkRenamedEnvSettings(), "THARSIS_SIGNING_KEY_PROVIDER_PLUGIN_TYPE")
	})

	t.Run("old provider data prefix", func(t *testing.T) {
		t.Setenv("THARSIS_JWS_PROVIDER_PLUGIN_DATA_REGION", "us-east-1")
		assert.ErrorContains(t, checkRenamedEnvSettings(), "THARSIS_SIGNING_KEY_PROVIDER_PLUGIN_DATA_REGION")
	})

	t.Run("new names only", func(t *testing.T) {
		t.Setenv("THARSIS_SIGNING_KEY_PROVIDER_PLUGIN_TYPE", "awskms")
		t.Setenv("THARSIS_SIGNING_KEY_PROVIDER_PLUGIN_DATA_REGION", "us-east-1")
		assert.NoError(t, checkRenamedEnvSettings())
	})
}

func TestCheckRenamedYAMLSettings(t *testing.T) {
	assert.ErrorContains(t, checkRenamedYAMLSettings([]byte("jws_provider_plugin_type: awskms\n")), "signing_key_provider_plugin_type")
	assert.ErrorContains(t, checkRenamedYAMLSettings([]byte("jws_provider_plugin_data:\n  region: us-east-1\n")), "signing_key_provider_plugin_data")
	assert.NoError(t, checkRenamedYAMLSettings([]byte("signing_key_provider_plugin_type: awskms\n")))
}

func TestResolveHTTPRateLimit(t *testing.T) {
	tests := []struct {
		name           string
		cfg            Config
		expectCapacity int
		expectRate     float64
		expectWarning  string
	}{
		{name: "defaults", expectCapacity: 90, expectRate: 30},
		{
			name:           "new settings",
			cfg:            Config{HTTPRateLimitCapacity: 120, HTTPRateLimitRefillRate: 0.5},
			expectCapacity: 120,
			expectRate:     0.5,
		},
		{
			name:           "only one new setting uses the default for the other",
			cfg:            Config{HTTPRateLimitCapacity: 200},
			expectCapacity: 200,
			expectRate:     30,
		},
		{
			name:           "deprecated setting is used for both",
			cfg:            Config{HTTPRateLimit: 60},
			expectCapacity: 60,
			expectRate:     60,
			expectWarning:  "http_rate_limit (THARSIS_HTTP_RATE_LIMIT) is deprecated",
		},
		{
			name:           "new settings win over the deprecated one",
			cfg:            Config{HTTPRateLimit: 60, HTTPRateLimitCapacity: 200},
			expectCapacity: 200,
			expectRate:     30,
			expectWarning:  "http_rate_limit (THARSIS_HTTP_RATE_LIMIT) is deprecated",
		},
		{
			name:           "capacity below refill rate warns",
			cfg:            Config{HTTPRateLimitCapacity: 10, HTTPRateLimitRefillRate: 30},
			expectCapacity: 10,
			expectRate:     30,
			expectWarning:  "is lower than http_rate_limit_refill_rate",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			log, observed := logger.NewForTest()
			cfg := test.cfg

			cfg.resolveHTTPRateLimit(log)

			assert.Equal(t, test.expectCapacity, cfg.HTTPRateLimitCapacity)
			assert.Equal(t, test.expectRate, cfg.HTTPRateLimitRefillRate)
			if test.expectWarning == "" {
				assert.Equal(t, 0, observed.Len())
				return
			}
			require.Equal(t, 1, observed.Len())
			assert.Contains(t, observed.All()[0].Message, test.expectWarning)
		})
	}
}

func TestResolveGraphQLRateLimit(t *testing.T) {
	tests := []struct {
		name           string
		cfg            Config
		expectCapacity int
		expectRate     float64
		expectWarning  bool
	}{
		{name: "defaults", expectCapacity: 4000, expectRate: 4000},
		{
			name:           "only one new setting uses the default for the other",
			cfg:            Config{GraphQLRateLimitCapacity: 1000},
			expectCapacity: 1000,
			expectRate:     4000,
		},
		{
			name:           "new settings",
			cfg:            Config{GraphQLRateLimitCapacity: 4000, GraphQLRateLimitRefillRate: 500},
			expectCapacity: 4000,
			expectRate:     500,
		},
		{
			name:           "deprecated setting is used for both",
			cfg:            Config{MaxGraphQLComplexity: 4000},
			expectCapacity: 4000,
			expectRate:     4000,
			expectWarning:  true,
		},
		{
			name:           "new settings win over the deprecated one",
			cfg:            Config{MaxGraphQLComplexity: 4000, GraphQLRateLimitCapacity: 100, GraphQLRateLimitRefillRate: 10},
			expectCapacity: 100,
			expectRate:     10,
			expectWarning:  true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			log, observed := logger.NewForTest()
			cfg := test.cfg

			cfg.resolveGraphQLRateLimit(log)

			assert.Equal(t, test.expectCapacity, cfg.GraphQLRateLimitCapacity)
			assert.Equal(t, test.expectRate, cfg.GraphQLRateLimitRefillRate)
			if !test.expectWarning {
				assert.Equal(t, 0, observed.Len())
				return
			}
			require.Equal(t, 1, observed.Len())
			assert.Contains(t, observed.All()[0].Message, "max_graphql_complexity (THARSIS_MAX_GRAPHQL_COMPLEXITY) is deprecated")
		})
	}
}

func TestConfigValidate_RateLimits(t *testing.T) {
	valid := Config{
		ServerPort:                   "8000",
		GRPCServerPort:               "50051",
		ObjectStorePluginType:        "aws_s3",
		TharsisAPIURL:                "https://api.example.com",
		TharsisUIURL:                 "https://example.com",
		SigningKeyProviderPluginType: "memory",
		UserCredentialLoginEnabled:   true,
		HTTPRateLimitCapacity:        90,
		HTTPRateLimitRefillRate:      30,
		GraphQLRateLimitCapacity:     4000,
		GraphQLRateLimitRefillRate:   4000,
	}

	tests := []struct {
		name              string
		modify            func(*Config)
		expectErrorFields string
	}{
		{name: "valid", modify: func(*Config) {}},
		{name: "negative capacity", modify: func(c *Config) { c.HTTPRateLimitCapacity = -1 }, expectErrorFields: "HTTPRateLimitCapacity"},
		{name: "negative refill rate", modify: func(c *Config) { c.HTTPRateLimitRefillRate = -5 }, expectErrorFields: "HTTPRateLimitRefillRate"},
		{name: "negative graphql complexity", modify: func(c *Config) { c.MaxGraphQLComplexity = -1 }, expectErrorFields: "MaxGraphQLComplexity"},
		{name: "fractional graphql refill rate", modify: func(c *Config) { c.GraphQLRateLimitRefillRate = 0.5 }},
		{name: "negative graphql capacity", modify: func(c *Config) { c.GraphQLRateLimitCapacity = -1 }, expectErrorFields: "GraphQLRateLimitCapacity"},
		{name: "negative graphql refill rate", modify: func(c *Config) { c.GraphQLRateLimitRefillRate = -1 }, expectErrorFields: "GraphQLRateLimitRefillRate"},
		{name: "negative failed login capacity", modify: func(c *Config) { c.FailedLoginCredentialsRateLimitCapacity = -1 }, expectErrorFields: "FailedLoginCredentialsRateLimitCapacity"},
		{name: "negative failed login refill rate", modify: func(c *Config) { c.FailedLoginCredentialsRateLimitRefillRate = -1 }, expectErrorFields: "FailedLoginCredentialsRateLimitRefillRate"},
		{name: "negative failed login OIDC capacity", modify: func(c *Config) { c.FailedLoginOIDCRateLimitCapacity = -1 }, expectErrorFields: "FailedLoginOIDCRateLimitCapacity"},
		{name: "negative failed login OIDC refill rate", modify: func(c *Config) { c.FailedLoginOIDCRateLimitRefillRate = -1 }, expectErrorFields: "FailedLoginOIDCRateLimitRefillRate"},
		{name: "negative failed login IP capacity", modify: func(c *Config) { c.FailedLoginIPRateLimitCapacity = -1 }, expectErrorFields: "FailedLoginIPRateLimitCapacity"},
		{name: "negative failed login IP refill rate", modify: func(c *Config) { c.FailedLoginIPRateLimitRefillRate = -1 }, expectErrorFields: "FailedLoginIPRateLimitRefillRate"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			cfg := valid
			test.modify(&cfg)

			err := cfg.Validate()
			if test.expectErrorFields != "" {
				assert.ErrorContains(t, err, test.expectErrorFields)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestResolveFailedLoginRateLimit(t *testing.T) {
	tests := []struct {
		name   string
		cfg    Config
		expect Config
	}{
		{
			name: "defaults",
			expect: Config{
				FailedLoginCredentialsRateLimitCapacity:   5,
				FailedLoginCredentialsRateLimitRefillRate: 1.0 / 60,
				FailedLoginOIDCRateLimitCapacity:          30,
				FailedLoginOIDCRateLimitRefillRate:        1.0 / 10,
				FailedLoginIPRateLimitCapacity:            20,
				FailedLoginIPRateLimitRefillRate:          1.0 / 30,
			},
		},
		{
			name: "configured values are kept",
			cfg: Config{
				FailedLoginCredentialsRateLimitCapacity:   10,
				FailedLoginCredentialsRateLimitRefillRate: 0.5,
				FailedLoginOIDCRateLimitCapacity:          60,
				FailedLoginOIDCRateLimitRefillRate:        1,
				FailedLoginIPRateLimitCapacity:            50,
				FailedLoginIPRateLimitRefillRate:          2,
			},
			expect: Config{
				FailedLoginCredentialsRateLimitCapacity:   10,
				FailedLoginCredentialsRateLimitRefillRate: 0.5,
				FailedLoginOIDCRateLimitCapacity:          60,
				FailedLoginOIDCRateLimitRefillRate:        1,
				FailedLoginIPRateLimitCapacity:            50,
				FailedLoginIPRateLimitRefillRate:          2,
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			cfg := test.cfg
			cfg.resolveFailedLoginRateLimit()
			assert.Equal(t, test.expect, cfg)
		})
	}
}

func TestLoadFailedLoginRateLimit(t *testing.T) {
	tests := []struct {
		name               string
		env                map[string]string
		expectCapacity     int
		expectIPCapacity   int
		expectIPRefillRate float64
	}{
		{
			name:               "defaults",
			expectCapacity:     5,
			expectIPCapacity:   20,
			expectIPRefillRate: 1.0 / 30,
		},
		{
			name: "IP limit from env",
			env: map[string]string{
				"THARSIS_FAILED_LOGIN_IP_RATE_LIMIT_CAPACITY":    "40",
				"THARSIS_FAILED_LOGIN_IP_RATE_LIMIT_REFILL_RATE": "0.25",
			},
			expectCapacity:     5,
			expectIPCapacity:   40,
			expectIPRefillRate: 0.25,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("THARSIS_OBJECT_STORE_PLUGIN_TYPE", "filesystem")
			t.Setenv("THARSIS_USER_CREDENTIAL_LOGIN_ENABLED", "true")
			for k, v := range test.env {
				t.Setenv(k, v)
			}
			log, _ := logger.NewForTest()

			cfg, err := Load("", log)
			require.NoError(t, err)
			assert.Equal(t, test.expectCapacity, cfg.FailedLoginCredentialsRateLimitCapacity)
			assert.Equal(t, 30, cfg.FailedLoginOIDCRateLimitCapacity, "OIDC default")
			assert.Equal(t, test.expectIPCapacity, cfg.FailedLoginIPRateLimitCapacity)
			assert.Equal(t, test.expectIPRefillRate, cfg.FailedLoginIPRateLimitRefillRate)
		})
	}
}
