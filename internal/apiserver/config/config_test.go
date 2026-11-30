package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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
