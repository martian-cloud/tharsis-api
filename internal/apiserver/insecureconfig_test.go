package apiserver

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/apiserver/config"
)

func TestInsecureConfigWarnings(t *testing.T) {
	secureConfig := func() *config.Config {
		return &config.Config{
			TharsisAPIURL:                "https://api.example.com",
			SecretManagerPluginType:      "awskms",
			SigningKeyProviderPluginType: "awskms",
			AdminUserEmail:               "admin@example.com",
			InternalRunners: []config.RunnerConfig{
				{Name: "runner", JobDispatcherType: "kubernetes"},
			},
		}
	}

	testCases := []struct {
		name              string
		modify            func(cfg *config.Config)
		expectContains    []string
		expectNotContains []string
		expectedCount     int
	}{
		{
			name:          "secure config has no warnings",
			modify:        func(_ *config.Config) {},
			expectedCount: 0,
		},
		{
			name:           "noop secret manager",
			modify:         func(cfg *config.Config) { cfg.SecretManagerPluginType = "" },
			expectedCount:  1,
			expectContains: []string{"sensitive variables", "audit PII intermediate data key"},
		},
		{
			// The audit PII intermediate data key goes through the secret manager whatever the feature flag says.
			name: "noop secret manager with sensitive variables disabled",
			modify: func(cfg *config.Config) {
				cfg.SecretManagerPluginType = ""
				cfg.DisableSensitiveVariableFeature = true
			},
			expectedCount:     1,
			expectContains:    []string{"audit PII intermediate data key"},
			expectNotContains: []string{"sensitive variables"},
		},
		{
			name:          "memory signing key provider",
			modify:        func(cfg *config.Config) { cfg.SigningKeyProviderPluginType = "memory" },
			expectedCount: 1,
		},
		{
			name:          "admin password set",
			modify:        func(cfg *config.Config) { cfg.AdminUserPassword = "s3cret" },
			expectedCount: 1,
		},
		{
			name:          "default admin password",
			modify:        func(cfg *config.Config) { cfg.AdminUserPassword = defaultAdminUserPassword },
			expectedCount: 2,
		},
		{
			name: "admin password without admin email is ignored",
			modify: func(cfg *config.Config) {
				cfg.AdminUserEmail = ""
				cfg.AdminUserPassword = defaultAdminUserPassword
			},
			expectedCount: 0,
		},
		{
			name: "email linking enabled",
			modify: func(cfg *config.Config) {
				cfg.OauthProviders = []config.IdpConfig{
					{IssuerURL: "https://idp-1.example.com", EmailLinking: true},
					{IssuerURL: "https://idp-2.example.com"},
				}
			},
			expectedCount: 1,
		},
		{
			name: "oauth provider with an api url that is not https",
			modify: func(cfg *config.Config) {
				cfg.TharsisAPIURL = "http://api.example.com"
				cfg.OauthProviders = []config.IdpConfig{{IssuerURL: "https://idp.example.com"}}
			},
			expectedCount: 1,
		},
		{
			name:          "api url that is not https without an oauth provider",
			modify:        func(cfg *config.Config) { cfg.TharsisAPIURL = "http://api.example.com" },
			expectedCount: 0,
		},
		{
			name: "user credential login alongside an identity provider",
			modify: func(cfg *config.Config) {
				cfg.UserCredentialLoginEnabled = true
				cfg.OauthProviders = []config.IdpConfig{{IssuerURL: "https://idp.example.com"}}
			},
			expectedCount: 1,
		},
		{
			name:          "user credential login without an identity provider",
			modify:        func(cfg *config.Config) { cfg.UserCredentialLoginEnabled = true },
			expectedCount: 0,
		},
		{
			name: "local job dispatcher",
			modify: func(cfg *config.Config) {
				cfg.InternalRunners = append(cfg.InternalRunners, config.RunnerConfig{Name: "local-runner", JobDispatcherType: "local"})
			},
			expectedCount: 1,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			cfg := secureConfig()
			test.modify(cfg)
			warnings := insecureConfigWarnings(cfg)
			assert.Len(t, warnings, test.expectedCount)

			joined := strings.Join(warnings, "\n")
			for _, s := range test.expectContains {
				assert.Contains(t, joined, s)
			}
			for _, s := range test.expectNotContains {
				assert.NotContains(t, joined, s)
			}
		})
	}
}
