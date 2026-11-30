// Package plugin package
package plugin

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/gomodule/redigo/redis"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/go-limiter/memorystore"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/go-redisstore"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/apiserver/config"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/email/plunk"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/email/ses"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/email/smtp"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/plugin/email"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/plugin/llm"
	llmbedrock "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/plugin/llm/bedrock"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/plugin/ratelimitstore"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/plugin/secret"
	secretawskms "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/plugin/secret/awskms"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger/logstore"
	logstorememory "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger/logstore/memory"
	logstoreNoop "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger/logstore/noop"
	logstoreredis "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger/logstore/redis"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/objectstore"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/objectstore/aws"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/objectstore/filesystem"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/signingkey"
	signingkeyawskms "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/signingkey/awskms"
	signingkeymemory "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/signingkey/memory"
)

// Catalog contains the available plugins
type Catalog struct {
	ObjectStore           objectstore.ObjectStore
	SigningKeyProvider    signingkey.Provider
	GraphqlRateLimitStore ratelimitstore.Store
	HTTPRateLimitStore    ratelimitstore.Store
	SecretManager         secret.Manager
	EmailProvider         email.Provider
	LLMClient             llm.Client
	AdminLogTailStore     logstore.Store
}

// NewCatalog creates a new Catalog
func NewCatalog(ctx context.Context, logger logger.Logger, cfg *config.Config) (*Catalog, error) {
	objectStore, err := newObjectStorePlugin(ctx, logger, cfg)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize object store plugin: %v", err)
	}

	signingKeyProvider, err := newSigningKeyProviderPlugin(ctx, logger, cfg)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize signing key provider plugin: %v", err)
	}

	graphqlRateLimitStore, err := newRateLimitStore(ctx, logger,
		cfg.RateLimitStorePluginType, cfg.RateLimitStorePluginData, cfg.MaxGraphQLComplexity)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize rate limit store plugin: %v", err)
	}

	// An authenticated request count as 1 unit; an unauthenticated request generally counts for more than 1 unit.
	httpRateLimitStore, err := newRateLimitStore(ctx, logger,
		cfg.RateLimitStorePluginType, cfg.RateLimitStorePluginData, cfg.HTTPRateLimit)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize rate limit store plugin: %v", err)
	}

	secretManager, err := newSecretManagerPlugin(ctx, logger, cfg)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize secret manager plugin: %v", err)
	}

	emailProvider, err := newEmailProvider(ctx, logger, cfg.EmailClientPluginType, cfg.EmailClientPluginData)
	if err != nil {
		return nil, err
	}

	llmClient, err := newLLMClientPlugin(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize LLM client plugin: %v", err)
	}

	adminLogTailStore, err := newAdminLogTailStore(ctx, cfg.AdminLogTailStorePluginType, cfg.AdminLogTailStorePluginData)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize admin log tail store plugin: %v", err)
	}

	return &Catalog{
		ObjectStore:           objectStore,
		SigningKeyProvider:    signingKeyProvider,
		GraphqlRateLimitStore: graphqlRateLimitStore,
		HTTPRateLimitStore:    httpRateLimitStore,
		SecretManager:         secretManager,
		EmailProvider:         emailProvider,
		LLMClient:             llmClient,
		AdminLogTailStore:     adminLogTailStore,
	}, nil
}

// newRateLimiterStore takes config and determines the cache type
func newRateLimitStore(_ context.Context, logger logger.Logger, pluginType string, pluginData map[string]string,
	tokenLimit int) (ratelimitstore.Store, error) {
	tokenLimit64 := uint64(tokenLimit)

	switch pluginType {
	case "redis":
		endpoint, ok := pluginData["redis_endpoint"]
		if !ok {
			return nil, errors.New("'redis_endpoint' is required when using the redis rate limit store")
		}

		pool := &redis.Pool{
			MaxIdle:   80,
			MaxActive: 1000,
			Dial: func() (redis.Conn, error) {
				conn, err := redis.DialURL(endpoint, redis.DialConnectTimeout(time.Second*30))
				if err != nil {
					logger.Errorf("Failed to connect to redis rate limit store at endpoint %s: %v", endpoint, err)
					os.Exit(1)
				}
				return conn, err
			},
		}

		redis, err := redisstore.NewWithPool(&redisstore.Config{
			Tokens:   uint64(tokenLimit64),
			Interval: time.Second,
		}, pool)
		if err != nil {
			return nil, err
		}

		return redis, nil
	case "memory":
		store := &memorystore.Config{
			Tokens:   uint64(tokenLimit64),
			Interval: time.Second,
		}
		mem, err := memorystore.New(store)
		if err != nil {
			return nil, err
		}

		return mem, nil
	default:
		return nil, errors.New(
			"The specified rate limit store type %q is not currently supported",
			pluginType,
		)

	}
}

func newObjectStorePlugin(ctx context.Context, logger logger.Logger, cfg *config.Config) (objectstore.ObjectStore, error) {
	var (
		store objectstore.ObjectStore
		err   error
	)

	switch cfg.ObjectStorePluginType {
	case "aws_s3":
		store, err = aws.New(ctx, logger, cfg.ObjectStorePluginData)
	case "filesystem":
		store, err = filesystem.New(logger, cfg.TharsisAPIURL, cfg.ObjectStorePluginData, auth.GetSubject)
	default:
		err = errors.New(
			"The specified object store %q is not currently supported", cfg.ObjectStorePluginType,
		)
	}

	return store, err
}

func newSigningKeyProviderPlugin(ctx context.Context, logger logger.Logger, cfg *config.Config) (signingkey.Provider, error) {
	var (
		plugin signingkey.Provider
		err    error
	)

	switch cfg.SigningKeyProviderPluginType {
	case "memory":
		plugin, err = signingkeymemory.New(cfg.SigningKeyProviderPluginData)
	case "awskms":
		plugin, err = signingkeyawskms.New(ctx, logger, cfg.SigningKeyProviderPluginData)
	default:
		err = errors.New(
			"The specified signing key provider plugin %q is not currently supported", cfg.SigningKeyProviderPluginType,
		)
	}

	return plugin, err
}

func newSecretManagerPlugin(ctx context.Context, _ logger.Logger, cfg *config.Config) (secret.Manager, error) {
	var (
		plugin secret.Manager
		err    error
	)

	switch cfg.SecretManagerPluginType {
	case "awskms":
		plugin, err = secretawskms.New(ctx, cfg.SecretManagerPluginData)
	case "":
		plugin, err = &secret.NoopManager{}, nil
	default:
		err = errors.New(
			"The specified secret manager plugin %q is not currently supported", cfg.SecretManagerPluginType,
		)
	}

	return plugin, err
}

func newEmailProvider(ctx context.Context, logger logger.Logger, pluginType string, pluginData map[string]string) (email.Provider, error) {
	switch pluginType {
	case "smtp":
		smtpHost, ok := pluginData["smtp_host"]
		if !ok {
			return nil, errors.New("'smtp_host' is required when using the smtp email client plugin")
		}
		smtpPortRaw, ok := pluginData["smtp_port"]
		if !ok {
			return nil, errors.New("'smtp_port' is required when using the smtp email client plugin")
		}
		fromAddress, ok := pluginData["from_address"]
		if !ok {
			return nil, errors.New("'from_address' is required when using the smtp email client plugin")
		}
		smtpUsername, ok := pluginData["smtp_username"]
		if !ok {
			return nil, errors.New("'smtp_username' is required when using the smtp email client plugin")
		}
		smtpPassword, ok := pluginData["smtp_password"]
		if !ok {
			return nil, errors.New("'smtp_password' is required when using the smtp email client plugin")
		}

		disableTLS := false

		disableTLSRaw, ok := pluginData["disable_tls"]
		if ok {
			val, err := strconv.ParseBool(disableTLSRaw)
			if err != nil {
				return nil, fmt.Errorf("failed to parse 'disable_tls option for smpt plugin: %v", err)
			}
			disableTLS = val
		}

		smtpPort, err := strconv.Atoi(smtpPortRaw)
		if err != nil {
			return nil, fmt.Errorf("port must be a valid integer: %v", err)
		}

		return smtp.NewProvider(logger, smtpHost, smtpPort, fromAddress, smtpUsername, smtpPassword, disableTLS), nil
	case "ses":
		fromAddress, ok := pluginData["from_address"]
		if !ok {
			return nil, errors.New("'from_address' is required when using the ses email client plugin")
		}
		awsConfigSetName, ok := pluginData["aws_configuration_set_name"]
		if !ok {
			return nil, errors.New("'aws_configuration_set_name' is required when using the ses email client plugin")
		}
		region, ok := pluginData["region"]
		if !ok {
			return nil, errors.New("'region' is required when using the ses email client plugin")
		}

		sesClient, err := ses.NewProvider(ctx, logger, fromAddress, awsConfigSetName, region, pluginData["sqs_queue_url"], pluginData["feedback_queue_filter"])
		if err != nil {
			return nil, fmt.Errorf("failed to load ses email plugin: %v", err)
		}

		return sesClient, nil
	case "plunk":
		endpoint, ok := pluginData["endpoint"]
		if !ok {
			return nil, errors.New("'endpoint' is required when using the plunk email client plugin")
		}
		apiKey, ok := pluginData["api_key"]
		if !ok {
			return nil, errors.New("'api_key' is required when using the plunk email client plugin")
		}
		return plunk.NewProvider(logger, endpoint, apiKey), nil
	case "":
		return &email.NoopProvider{}, nil
	default:
		return nil, fmt.Errorf("the specified email client plugin %s is not currently supported", pluginType)
	}
}

func newAdminLogTailStore(ctx context.Context, pluginType string, pluginData map[string]string) (logstore.Store, error) {
	switch pluginType {
	case "redis":
		return logstoreredis.New(ctx, pluginData)
	case "memory":
		return logstorememory.New()
	case "", "noop":
		return logstoreNoop.New(), nil
	default:
		return nil, errors.New("the specified admin log tail store plugin type %q is not supported", pluginType)
	}
}

func newLLMClientPlugin(ctx context.Context, cfg *config.Config) (llm.Client, error) {
	if !cfg.AIEnabled {
		return &llm.NoopClient{}, nil
	}

	switch cfg.LLMClientPluginType {
	case "bedrock":
		return llmbedrock.NewPlugin(ctx, cfg.LLMClientPluginData)
	default:
		return nil, errors.New(
			"The specified LLM client plugin %q is not currently supported", cfg.LLMClientPluginType,
		)
	}
}
