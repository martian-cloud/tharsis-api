package sign

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"testing"
	"time"

	"github.com/aws/smithy-go/ptr"
	"github.com/lestrrat-go/jwx/v2/jwa"
	"github.com/lestrrat-go/jwx/v2/jwk"
	"github.com/lestrrat-go/jwx/v2/jws"
	"github.com/lestrrat-go/jwx/v2/jwt"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/apiserver/config"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/email"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/events"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/pagination"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/signingkey"
)

func TestJWTKeyManager_GenerateToken(t *testing.T) {
	now := time.Now()
	expiration := now.Add(time.Hour)

	testCases := []struct {
		name               string
		input              *TokenInput
		expectErrorMessage string
		setupMocks         func(*db.MockAsymSigningKeys, *signingkey.MockProvider)
	}{
		{
			name: "successful token generation",
			input: &TokenInput{
				Subject:    "test-subject",
				Expiration: &expiration,
				Claims:     map[string]string{"role": "admin"},
				JwtID:      "test-jwt-id",
				Audience:   "test-audience",
			},
			setupMocks: func(mockAsymSigningKeys *db.MockAsymSigningKeys, mockProvider *signingkey.MockProvider) {
				activeKey := &models.AsymSigningKey{
					Metadata:   models.ResourceMetadata{ID: "key-1"},
					Status:     models.AsymSigningKeyStatusActive,
					PubKeyID:   "pub-key-1",
					PluginData: []byte("plugin-data"),
				}

				mockAsymSigningKeys.On("GetAsymSigningKeys", mock.Anything, &db.GetAsymSigningKeysInput{
					Filter: jwsKeyFilter(models.AsymSigningKeyStatusActive),
					PaginationOptions: &pagination.Options{
						First: ptr.Int32(1),
					},
				}).Return(&db.AsymSigningKeysResult{
					AsymSigningKeys: []models.AsymSigningKey{*activeKey},
				}, nil)

				mockProvider.On("SignJWS", mock.Anything, signingkey.Key{ID: "key-1", Data: []byte("plugin-data")}, signingkey.AlgorithmRS256, "pub-key-1", mock.Anything).Return([]byte("signed-token"), nil)
			},
		},
		{
			name: "no active key found",
			input: &TokenInput{
				Subject: "test-subject",
			},
			expectErrorMessage: "no active signing key found",
			setupMocks: func(mockAsymSigningKeys *db.MockAsymSigningKeys, _ *signingkey.MockProvider) {
				mockAsymSigningKeys.On("GetAsymSigningKeys", mock.Anything, mock.Anything).Return(&db.AsymSigningKeysResult{
					AsymSigningKeys: []models.AsymSigningKey{},
				}, nil)
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			logger, _ := logger.NewForTest()

			mockAsymSigningKeys := db.NewMockAsymSigningKeys(t)
			mockDBClient := &db.Client{
				AsymSigningKeys: mockAsymSigningKeys,
				Transactions:    passthroughTransactions(t),
			}

			mockProvider := signingkey.NewMockProvider(t)
			mockEventManager := &events.EventManager{}

			tc.setupMocks(mockAsymSigningKeys, mockProvider)

			manager := withLifecycle(&jwtKeyManager{
				provider:     mockProvider,
				issuerURL:    "https://test.example.com",
				dbClient:     mockDBClient,
				eventManager: mockEventManager,
				keySet:       jwk.NewSet(),
				logger:       logger,
			})

			result, err := manager.GenerateToken(ctx, tc.input)

			if tc.expectErrorMessage != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tc.expectErrorMessage)
				assert.Nil(t, result)
			} else {
				require.NoError(t, err)
				assert.NotNil(t, result)
			}
		})
	}
}

func TestJWTKeyManager_VerifyToken(t *testing.T) {
	// Generate RSA key pair once for the successful test case
	rsaKey1, _ := rsa.GenerateKey(rand.Reader, 2048)
	privateKey1, _ := jwk.FromRaw(rsaKey1)
	jwk.AssignKeyID(privateKey1)

	publicKey1, _ := privateKey1.PublicKey()
	publicKey1.Set(jwk.AlgorithmKey, jwa.RS256)
	publicKey1.Set(jwk.KeyUsageKey, jwk.ForSignature)
	jwk.AssignKeyID(publicKey1)

	// Generate RSA key pair once for the unsuccessful test case
	rsaKey2, _ := rsa.GenerateKey(rand.Reader, 2048)
	privateKey2, _ := jwk.FromRaw(rsaKey2)
	jwk.AssignKeyID(privateKey2)

	testCases := []struct {
		name               string
		createToken        func() string
		expectErrorMessage string
		setupMocks         func(*db.MockAsymSigningKeys)
	}{
		{
			name: "successful token verification",
			createToken: func() string {
				// Create token using the shared private key
				token := jwt.New()
				token.Set(jwt.IssuerKey, "https://test.example.com")
				token.Set(jwt.SubjectKey, "test-subject")
				token.Set(jwt.AudienceKey, "tharsis")

				hdrs := jws.NewHeaders()
				err := hdrs.Set(jws.TypeKey, "JWT")
				require.NoError(t, err)

				signed, err := jwt.Sign(token, jwt.WithKey(jwa.RS256, privateKey1, jws.WithProtectedHeaders(hdrs)))
				require.NoError(t, err)

				return string(signed)
			},
			setupMocks: func(mockAsymSigningKeys *db.MockAsymSigningKeys) {
				// Use the shared public key for verification
				keyBytes, _ := json.Marshal(publicKey1)

				mockAsymSigningKeys.On("GetAsymSigningKeys", mock.Anything, &db.GetAsymSigningKeysInput{Filter: jwsKeyFilter(models.AsymSigningKeyStatusActive, models.AsymSigningKeyStatusDecommissioning)}).Return(&db.AsymSigningKeysResult{
					AsymSigningKeys: []models.AsymSigningKey{
						{
							Metadata:  models.ResourceMetadata{ID: "key-1"},
							PublicKey: keyBytes,
						},
					},
				}, nil)
			},
		},
		{
			name: "invalid token format",
			createToken: func() string {
				// Create token using the shared private key
				token := jwt.New()
				token.Set(jwt.IssuerKey, "https://test.example.com")
				token.Set(jwt.SubjectKey, "test-subject")
				token.Set(jwt.AudienceKey, "tharsis")

				hdrs := jws.NewHeaders()
				err := hdrs.Set(jws.TypeKey, "JWT")
				require.NoError(t, err)

				signed, err := jwt.Sign(token, jwt.WithKey(jwa.RS256, privateKey2, jws.WithProtectedHeaders(hdrs)))
				require.NoError(t, err)

				return string(signed)
			},
			expectErrorMessage: "failed to find key",
			setupMocks: func(mockAsymSigningKeys *db.MockAsymSigningKeys) {
				keyBytes, _ := json.Marshal(publicKey1)

				mockAsymSigningKeys.On("GetAsymSigningKeys", mock.Anything, &db.GetAsymSigningKeysInput{Filter: jwsKeyFilter(models.AsymSigningKeyStatusActive, models.AsymSigningKeyStatusDecommissioning)}).Return(&db.AsymSigningKeysResult{
					AsymSigningKeys: []models.AsymSigningKey{
						{
							Metadata:  models.ResourceMetadata{ID: "key-1"},
							PublicKey: keyBytes,
						},
					},
				}, nil)
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			logger, _ := logger.NewForTest()

			mockAsymSigningKeys := db.NewMockAsymSigningKeys(t)
			mockDBClient := &db.Client{
				AsymSigningKeys: mockAsymSigningKeys,
				Transactions:    passthroughTransactions(t),
			}

			mockProvider := signingkey.NewMockProvider(t)
			mockEventManager := &events.EventManager{}

			tc.setupMocks(mockAsymSigningKeys)

			manager := withLifecycle(&jwtKeyManager{
				provider:     mockProvider,
				issuerURL:    "https://test.example.com",
				dbClient:     mockDBClient,
				eventManager: mockEventManager,
				keySet:       jwk.NewSet(),
				logger:       logger,
			})

			result, err := manager.VerifyToken(ctx, tc.createToken())

			if tc.expectErrorMessage != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tc.expectErrorMessage)
				assert.Nil(t, result)
			} else {
				require.NoError(t, err)
				assert.NotNil(t, result)
			}
		})
	}
}

func TestJWTKeyManager_GetKeys(t *testing.T) {
	testCases := []struct {
		name               string
		expectErrorMessage string
		setupMocks         func(*db.MockAsymSigningKeys) jwk.Set
	}{
		{
			name: "successful key retrieval",
			setupMocks: func(mockAsymSigningKeys *db.MockAsymSigningKeys) jwk.Set {
				rsaKey, _ := rsa.GenerateKey(rand.Reader, 2048)
				privateKey, _ := jwk.FromRaw(rsaKey)
				publicKey, _ := privateKey.PublicKey()
				publicKey.Set(jwk.KeyIDKey, "test-key-id")
				keyBytes, _ := json.Marshal(publicKey)

				mockAsymSigningKeys.On("GetAsymSigningKeys", mock.Anything, &db.GetAsymSigningKeysInput{Filter: jwsKeyFilter(models.AsymSigningKeyStatusActive, models.AsymSigningKeyStatusDecommissioning)}).Return(&db.AsymSigningKeysResult{
					AsymSigningKeys: []models.AsymSigningKey{
						{
							Metadata:  models.ResourceMetadata{ID: "key-1"},
							PublicKey: keyBytes,
						},
					},
				}, nil)

				expectedKeySet := jwk.NewSet()
				expectedKeySet.AddKey(publicKey)
				return expectedKeySet
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			logger, _ := logger.NewForTest()

			mockAsymSigningKeys := db.NewMockAsymSigningKeys(t)
			mockDBClient := &db.Client{
				AsymSigningKeys: mockAsymSigningKeys,
				Transactions:    passthroughTransactions(t),
			}

			mockProvider := signingkey.NewMockProvider(t)
			mockEventManager := &events.EventManager{}

			expectedKeySet := tc.setupMocks(mockAsymSigningKeys)

			manager := withLifecycle(&jwtKeyManager{
				provider:     mockProvider,
				issuerURL:    "https://test.example.com",
				dbClient:     mockDBClient,
				eventManager: mockEventManager,
				keySet:       jwk.NewSet(),
				logger:       logger,
			})

			// Initialize key set
			require.NoError(t, manager.syncKeySet(ctx))

			result, err := manager.GetKeys(ctx)

			if tc.expectErrorMessage != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tc.expectErrorMessage)
				assert.Nil(t, result)
			} else {
				require.NoError(t, err)
				assert.NotNil(t, result)

				expectedBytes, _ := json.Marshal(expectedKeySet)
				assert.JSONEq(t, string(expectedBytes), string(result))
			}
		})
	}
}

func TestNewJWTKeyManager(t *testing.T) {
	testCases := []struct {
		name               string
		config             *config.Config
		expectErrorMessage string
		setupMocks         func(*db.MockAsymSigningKeys, *signingkey.MockProvider)
	}{
		{
			name: "successful initialization with existing active key",
			config: &config.Config{
				JWTIssuerURL:                        "https://test.example.com",
				SigningKeyProviderPluginType:        "test-plugin",
				JWTSigningKeyRotationPeriodDays:     0,
				JWTSigningKeyDecommissionPeriodDays: 0,
			},
			setupMocks: func(mockAsymSigningKeys *db.MockAsymSigningKeys, _ *signingkey.MockProvider) {
				// Mock cleanup of failed keys
				mockAsymSigningKeys.On("GetAsymSigningKeys", mock.Anything, &db.GetAsymSigningKeysInput{
					Filter: jwsKeyFilter(models.AsymSigningKeyStatusCreating),
				}).Return(&db.AsymSigningKeysResult{
					AsymSigningKeys: []models.AsymSigningKey{},
				}, nil)

				// Mock existing active key
				activeKey := models.AsymSigningKey{
					Metadata:   models.ResourceMetadata{ID: "key-1"},
					Status:     models.AsymSigningKeyStatusActive,
					PluginType: "test-plugin",
				}

				mockAsymSigningKeys.On("GetAsymSigningKeys", mock.Anything, &db.GetAsymSigningKeysInput{
					Filter:            jwsKeyFilter(models.AsymSigningKeyStatusActive),
					PaginationOptions: &pagination.Options{First: ptr.Int32(1)},
				}).Return(&db.AsymSigningKeysResult{
					AsymSigningKeys: []models.AsymSigningKey{activeKey},
				}, nil)

				// Mock sync key set
				mockAsymSigningKeys.On("GetAsymSigningKeys", mock.Anything, &db.GetAsymSigningKeysInput{Filter: jwsKeyFilter(models.AsymSigningKeyStatusActive, models.AsymSigningKeyStatusDecommissioning)}).Return(&db.AsymSigningKeysResult{
					AsymSigningKeys: []models.AsymSigningKey{activeKey},
				}, nil)
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			logger, _ := logger.NewForTest()

			mockAsymSigningKeys := db.NewMockAsymSigningKeys(t)
			mockDBClient := &db.Client{
				AsymSigningKeys: mockAsymSigningKeys,
				Transactions:    passthroughTransactions(t),
			}

			mockProvider := signingkey.NewMockProvider(t)
			mockEventManager := &events.EventManager{}

			tc.setupMocks(mockAsymSigningKeys, mockProvider)

			result, err := newJWTKeyManager(ctx, logger, mockProvider, mockDBClient, mockEventManager, tc.config, nil, nil, false)

			if tc.expectErrorMessage != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tc.expectErrorMessage)
				assert.Nil(t, result)
			} else {
				require.NoError(t, err)
				assert.NotNil(t, result)
			}
		})
	}
}

func TestGetPrivateClaims(t *testing.T) {
	t.Run("extracts private claims correctly", func(t *testing.T) {
		token := jwt.New()
		token.Set("tharsis_role", "admin")
		token.Set("tharsis_namespace", "test-namespace")
		token.Set("iss", "issuer")

		claims := getPrivateClaims(token)

		assert.Equal(t, "admin", claims["role"])
		assert.Equal(t, "test-namespace", claims["namespace"])
		assert.NotContains(t, claims, "iss")
	})
}

func TestJWTKeyManager_syncKeySet(t *testing.T) {
	testCases := []struct {
		name               string
		expectErrorMessage string
		setupMocks         func(*db.MockAsymSigningKeys)
	}{
		{
			name: "successful sync",
			setupMocks: func(mockAsymSigningKeys *db.MockAsymSigningKeys) {
				rsaKey, _ := rsa.GenerateKey(rand.Reader, 2048)
				privateKey, _ := jwk.FromRaw(rsaKey)
				publicKey, _ := privateKey.PublicKey()
				publicKey.Set(jwk.KeyIDKey, "test-key-id")
				keyBytes, _ := json.Marshal(publicKey)

				mockAsymSigningKeys.On("GetAsymSigningKeys", mock.Anything, &db.GetAsymSigningKeysInput{Filter: jwsKeyFilter(models.AsymSigningKeyStatusActive, models.AsymSigningKeyStatusDecommissioning)}).Return(&db.AsymSigningKeysResult{
					AsymSigningKeys: []models.AsymSigningKey{
						{
							Metadata:  models.ResourceMetadata{ID: "key-1"},
							PublicKey: keyBytes,
						},
					},
				}, nil)
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			logger, _ := logger.NewForTest()

			mockAsymSigningKeys := db.NewMockAsymSigningKeys(t)
			mockDBClient := &db.Client{
				AsymSigningKeys: mockAsymSigningKeys,
				Transactions:    passthroughTransactions(t),
			}

			tc.setupMocks(mockAsymSigningKeys)

			manager := withLifecycle(&jwtKeyManager{
				dbClient: mockDBClient,
				keySet:   jwk.NewSet(),
				logger:   logger,
			})

			err := manager.syncKeySet(ctx)

			if tc.expectErrorMessage != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tc.expectErrorMessage)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func TestJWTKeyManager_getActiveKey(t *testing.T) {
	testCases := []struct {
		name               string
		expectErrorMessage string
		setupMocks         func(*db.MockAsymSigningKeys) *models.AsymSigningKey
	}{
		{
			name: "successful retrieval",
			setupMocks: func(mockAsymSigningKeys *db.MockAsymSigningKeys) *models.AsymSigningKey {
				activeKey := models.AsymSigningKey{
					Metadata: models.ResourceMetadata{ID: "key-1"},
					Status:   models.AsymSigningKeyStatusActive,
				}

				mockAsymSigningKeys.On("GetAsymSigningKeys", mock.Anything, &db.GetAsymSigningKeysInput{
					Filter: jwsKeyFilter(models.AsymSigningKeyStatusActive),
					PaginationOptions: &pagination.Options{
						First: ptr.Int32(1),
					},
				}).Return(&db.AsymSigningKeysResult{
					AsymSigningKeys: []models.AsymSigningKey{activeKey},
				}, nil)

				return &activeKey
			},
		},
		{
			name:               "no active key found",
			expectErrorMessage: "no active signing key found",
			setupMocks: func(mockAsymSigningKeys *db.MockAsymSigningKeys) *models.AsymSigningKey {
				mockAsymSigningKeys.On("GetAsymSigningKeys", mock.Anything, mock.Anything).Return(&db.AsymSigningKeysResult{
					AsymSigningKeys: []models.AsymSigningKey{},
				}, nil)

				return nil
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			logger, _ := logger.NewForTest()

			mockAsymSigningKeys := db.NewMockAsymSigningKeys(t)
			mockDBClient := &db.Client{
				AsymSigningKeys: mockAsymSigningKeys,
				Transactions:    passthroughTransactions(t),
			}

			expectedKey := tc.setupMocks(mockAsymSigningKeys)

			manager := withLifecycle(&jwtKeyManager{
				dbClient: mockDBClient,
				logger:   logger,
			})

			result, err := manager.lifecycle.getActiveKey(ctx)

			if tc.expectErrorMessage != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tc.expectErrorMessage)
				assert.Nil(t, result)
			} else {
				require.NoError(t, err)
				assert.NotNil(t, result)
				assert.Equal(t, expectedKey, result)
			}
		})
	}
}

func TestJWTKeyManager_cleanupFailedKeys(t *testing.T) {
	testCases := []struct {
		name               string
		expectErrorMessage string
		setupMocks         func(*db.MockAsymSigningKeys)
	}{
		{
			name: "successful cleanup",
			setupMocks: func(mockAsymSigningKeys *db.MockAsymSigningKeys) {
				oldTime := time.Now().Add(-10 * time.Minute)
				failedKey := models.AsymSigningKey{
					Metadata: models.ResourceMetadata{
						ID:                "key-1",
						CreationTimestamp: &oldTime,
					},
					Status: models.AsymSigningKeyStatusCreating,
				}

				mockAsymSigningKeys.On("GetAsymSigningKeys", mock.Anything, &db.GetAsymSigningKeysInput{
					Filter: jwsKeyFilter(models.AsymSigningKeyStatusCreating),
				}).Return(&db.AsymSigningKeysResult{
					AsymSigningKeys: []models.AsymSigningKey{failedKey},
				}, nil)

				mockAsymSigningKeys.On("DeleteAsymSigningKey", mock.Anything, &failedKey).Return(nil)
			},
		},
		{
			name: "no failed keys to cleanup",
			setupMocks: func(mockAsymSigningKeys *db.MockAsymSigningKeys) {
				mockAsymSigningKeys.On("GetAsymSigningKeys", mock.Anything, mock.Anything).Return(&db.AsymSigningKeysResult{
					AsymSigningKeys: []models.AsymSigningKey{},
				}, nil)
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			logger, _ := logger.NewForTest()

			mockAsymSigningKeys := db.NewMockAsymSigningKeys(t)
			mockDBClient := &db.Client{
				AsymSigningKeys: mockAsymSigningKeys,
				Transactions:    passthroughTransactions(t),
			}

			tc.setupMocks(mockAsymSigningKeys)

			manager := withLifecycle(&jwtKeyManager{
				dbClient: mockDBClient,
				logger:   logger,
			})

			err := manager.lifecycle.cleanupFailedKeys(ctx, keyCreationTimeout)

			if tc.expectErrorMessage != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tc.expectErrorMessage)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func TestJWTKeyManager_createKey(t *testing.T) {
	testCases := []struct {
		name               string
		expectErrorMessage string
		setupMocks         func(*db.MockAsymSigningKeys, *signingkey.MockProvider)
	}{
		{
			name: "successful key creation",
			setupMocks: func(mockAsymSigningKeys *db.MockAsymSigningKeys, mockProvider *signingkey.MockProvider) {
				createdKey := &models.AsymSigningKey{
					Metadata:   models.ResourceMetadata{ID: "key-1"},
					Status:     models.AsymSigningKeyStatusCreating,
					PluginType: "test-plugin",
				}

				rsaKey, _ := rsa.GenerateKey(rand.Reader, 2048)

				mockAsymSigningKeys.On("CreateAsymSigningKey", mock.Anything, mock.Anything).Return(createdKey, nil)
				mockProvider.On("Create", mock.Anything, &signingkey.CreateKeyInput{KeyID: "key-1", KeyType: signingkey.KeyTypeRSA}).Return(&signingkey.CreateKeyOutput{
					PublicKey: &rsaKey.PublicKey,
					KeyData:   []byte("plugin-data"),
				}, nil)
				mockAsymSigningKeys.On("UpdateAsymSigningKey", mock.Anything, mock.Anything).Return(createdKey, nil)
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			logger, _ := logger.NewForTest()

			mockAsymSigningKeys := db.NewMockAsymSigningKeys(t)
			mockDBClient := &db.Client{
				AsymSigningKeys: mockAsymSigningKeys,
				Transactions:    passthroughTransactions(t),
			}
			mockProvider := signingkey.NewMockProvider(t)

			tc.setupMocks(mockAsymSigningKeys, mockProvider)

			manager := withLifecycle(&jwtKeyManager{
				provider:           mockProvider,
				dbClient:           mockDBClient,
				logger:             logger,
				providerPluginType: "test-plugin",
			})

			result, err := manager.lifecycle.createKey(ctx)

			if tc.expectErrorMessage != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tc.expectErrorMessage)
				assert.Nil(t, result)
			} else {
				require.NoError(t, err)
				assert.NotNil(t, result)
			}
		})
	}
}

func TestJWTKeyManager_waitForActiveKey(t *testing.T) {
	testCases := []struct {
		name               string
		expectErrorMessage string
		setupMocks         func(*db.MockAsymSigningKeys)
	}{
		{
			name: "key becomes active",
			setupMocks: func(mockAsymSigningKeys *db.MockAsymSigningKeys) {
				activeKey := models.AsymSigningKey{
					Metadata: models.ResourceMetadata{ID: "key-1"},
					Status:   models.AsymSigningKeyStatusActive,
				}

				mockAsymSigningKeys.On("GetAsymSigningKeys", mock.Anything, &db.GetAsymSigningKeysInput{
					Filter: jwsKeyFilter(models.AsymSigningKeyStatusActive),
					PaginationOptions: &pagination.Options{
						First: ptr.Int32(1),
					},
				}).Return(&db.AsymSigningKeysResult{
					AsymSigningKeys: []models.AsymSigningKey{activeKey},
				}, nil)
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			logger, _ := logger.NewForTest()

			mockAsymSigningKeys := db.NewMockAsymSigningKeys(t)
			mockDBClient := &db.Client{
				AsymSigningKeys: mockAsymSigningKeys,
				Transactions:    passthroughTransactions(t),
			}

			tc.setupMocks(mockAsymSigningKeys)

			manager := withLifecycle(&jwtKeyManager{
				dbClient: mockDBClient,
				logger:   logger,
			})

			result, err := manager.lifecycle.waitForActiveKey(ctx)

			if tc.expectErrorMessage != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tc.expectErrorMessage)
				assert.Nil(t, result)
			} else {
				require.NoError(t, err)
				assert.NotNil(t, result)
			}
		})
	}
}

func TestJWTKeyManager_rotateKey(t *testing.T) {
	testCases := []struct {
		name               string
		expectErrorMessage string
		setupMocks         func(*db.MockAsymSigningKeys, *db.MockTransactions, *signingkey.MockProvider)
	}{
		{
			name: "successful key rotation",
			setupMocks: func(mockAsymSigningKeys *db.MockAsymSigningKeys, mockTransactions *db.MockTransactions, mockProvider *signingkey.MockProvider) {
				expiredKey := &models.AsymSigningKey{
					Metadata: models.ResourceMetadata{ID: "expired-key", LastUpdatedTimestamp: ptr.Time(time.Now())},
					Status:   models.AsymSigningKeyStatusActive,
				}

				mockTransactions.On("BeginTx", mock.Anything).Return(context.Background(), nil)
				mockTransactions.On("RollbackTx", mock.Anything).Return(nil)
				mockTransactions.On("CommitTx", mock.Anything).Return(nil)

				mockAsymSigningKeys.On("UpdateAsymSigningKey", mock.Anything, mock.Anything).Return(expiredKey, nil)
				mockAsymSigningKeys.On("CreateAsymSigningKey", mock.Anything, mock.Anything).Return(&models.AsymSigningKey{
					Metadata: models.ResourceMetadata{ID: "new-key"},
				}, nil)

				rsaKey, _ := rsa.GenerateKey(rand.Reader, 2048)

				mockProvider.On("Create", mock.Anything, &signingkey.CreateKeyInput{KeyID: "new-key", KeyType: signingkey.KeyTypeRSA}).Return(&signingkey.CreateKeyOutput{
					PublicKey: &rsaKey.PublicKey,
					KeyData:   []byte("plugin-data"),
				}, nil)
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			logger, _ := logger.NewForTest()

			mockAsymSigningKeys := db.NewMockAsymSigningKeys(t)
			mockTransactions := db.NewMockTransactions(t)
			mockUsers := db.NewMockUsers(t)
			mockUsers.On("GetUsers", mock.Anything, mock.Anything).Return(&db.UsersResult{Users: []models.User{}}, nil).Maybe()
			mockDBClient := &db.Client{
				AsymSigningKeys: mockAsymSigningKeys,
				Transactions:    mockTransactions,
				Users:           mockUsers,
			}
			mockProvider := signingkey.NewMockProvider(t)

			tc.setupMocks(mockAsymSigningKeys, mockTransactions, mockProvider)

			manager := withLifecycle(&jwtKeyManager{
				provider:           mockProvider,
				dbClient:           mockDBClient,
				logger:             logger,
				emailEnqueuer:      email.NewMockEnqueuer(t),
				providerPluginType: "test-plugin",
			})

			expiredKey := &models.AsymSigningKey{
				Metadata: models.ResourceMetadata{ID: "expired-key"},
				Status:   models.AsymSigningKeyStatusActive,
			}

			newKey, err := manager.lifecycle.rotateKey(ctx, expiredKey)

			if tc.expectErrorMessage != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tc.expectErrorMessage)
			} else {
				require.NoError(t, err)
				assert.NotNil(t, newKey)
				time.Sleep(50 * time.Millisecond) // Wait for background goroutine
			}
		})
	}
}
func TestJWTKeyManager_retireDecommissioningKeys(t *testing.T) {
	testCases := []struct {
		name       string
		setupMocks func(*db.MockAsymSigningKeys, *signingkey.MockProvider)
	}{
		{
			name: "retires keys past the decommission period and keeps their rows",
			setupMocks: func(mockAsymSigningKeys *db.MockAsymSigningKeys, mockProvider *signingkey.MockProvider) {
				oldTime := time.Now().Add(-24 * time.Hour)
				recentTime := time.Now().Add(-time.Hour)
				oldKey := models.AsymSigningKey{
					Metadata:          models.ResourceMetadata{ID: "old-key", LastUpdatedTimestamp: &recentTime},
					Status:            models.AsymSigningKeyStatusDecommissioning,
					DecommissioningAt: &oldTime,
					PluginData:        []byte("plugin-data"),
				}
				// Measured from decommissioning_at, so a recent update to an old key doesn't hold it back, and a
				// recently decommissioning key isn't retired.
				recentKey := models.AsymSigningKey{
					Metadata:          models.ResourceMetadata{ID: "recent-key", LastUpdatedTimestamp: &oldTime},
					Status:            models.AsymSigningKeyStatusDecommissioning,
					DecommissioningAt: &recentTime,
				}

				mockAsymSigningKeys.On("GetAsymSigningKeys", mock.Anything, &db.GetAsymSigningKeysInput{
					Filter: jwsKeyFilter(models.AsymSigningKeyStatusDecommissioning),
				}).Return(&db.AsymSigningKeysResult{
					AsymSigningKeys: []models.AsymSigningKey{oldKey, recentKey},
				}, nil)

				mockProvider.On("Delete", mock.Anything, signingkey.Key{ID: "old-key", Data: []byte("plugin-data")}).Return(nil).Once()
				mockAsymSigningKeys.On("UpdateAsymSigningKey", mock.Anything, mock.MatchedBy(func(key *models.AsymSigningKey) bool {
					return key.Metadata.ID == "old-key" &&
						key.Status == models.AsymSigningKeyStatusDecommissioned &&
						key.DecommissionedAt != nil &&
						key.PluginData == nil
				})).Return(&oldKey, nil).Once()
			},
		},
		{
			name: "a failed plugin delete leaves the key decommissioning for the next pass",
			setupMocks: func(mockAsymSigningKeys *db.MockAsymSigningKeys, mockProvider *signingkey.MockProvider) {
				oldTime := time.Now().Add(-24 * time.Hour)
				mockAsymSigningKeys.On("GetAsymSigningKeys", mock.Anything, mock.Anything).Return(&db.AsymSigningKeysResult{
					AsymSigningKeys: []models.AsymSigningKey{{
						Metadata:          models.ResourceMetadata{ID: "old-key", LastUpdatedTimestamp: &oldTime},
						Status:            models.AsymSigningKeyStatusDecommissioning,
						DecommissioningAt: &oldTime,
					}},
				}, nil)
				mockProvider.On("Delete", mock.Anything, signingkey.Key{ID: "old-key"}).Return(assert.AnError)
			},
		},
		{
			name: "no keys to retire",
			setupMocks: func(mockAsymSigningKeys *db.MockAsymSigningKeys, _ *signingkey.MockProvider) {
				mockAsymSigningKeys.On("GetAsymSigningKeys", mock.Anything, mock.Anything).Return(&db.AsymSigningKeysResult{
					AsymSigningKeys: []models.AsymSigningKey{},
				}, nil)
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
			defer cancel()

			logger, _ := logger.NewForTest()

			mockAsymSigningKeys := db.NewMockAsymSigningKeys(t)
			mockDBClient := &db.Client{
				AsymSigningKeys: mockAsymSigningKeys,
				Transactions:    passthroughTransactions(t),
			}
			mockProvider := signingkey.NewMockProvider(t)

			tc.setupMocks(mockAsymSigningKeys, mockProvider)

			manager := withLifecycle(&jwtKeyManager{
				provider:                 mockProvider,
				dbClient:                 mockDBClient,
				logger:                   logger,
				keyDecommissioningPeriod: 12 * time.Hour,
				providerPluginType:       "test-plugin",
			})

			err := manager.lifecycle.retireDecommissioningKeys(ctx)
			require.NoError(t, err)
		})
	}
}

func TestJWTKeyManager_checkForExpiredKey(t *testing.T) {
	testCases := []struct {
		name       string
		setupMocks func(*db.MockAsymSigningKeys, *db.MockTransactions, *signingkey.MockProvider)
	}{
		{
			name: "rotates expired key",
			setupMocks: func(mockAsymSigningKeys *db.MockAsymSigningKeys, mockTransactions *db.MockTransactions, mockProvider *signingkey.MockProvider) {
				oldTime := time.Now().Add(-24 * time.Hour)
				expiredKey := models.AsymSigningKey{
					Metadata: models.ResourceMetadata{
						ID:                   "expired-key",
						CreationTimestamp:    &oldTime,
						LastUpdatedTimestamp: ptr.Time(time.Now()),
					},
					Status: models.AsymSigningKeyStatusActive,
				}

				// Mock getActiveKey
				mockAsymSigningKeys.On("GetAsymSigningKeys", mock.Anything, &db.GetAsymSigningKeysInput{
					Filter: jwsKeyFilter(models.AsymSigningKeyStatusActive),
					PaginationOptions: &pagination.Options{
						First: ptr.Int32(1),
					},
				}).Return(&db.AsymSigningKeysResult{
					AsymSigningKeys: []models.AsymSigningKey{expiredKey},
				}, nil)

				// Mock rotateKey operations
				mockTransactions.On("BeginTx", mock.Anything).Return(context.Background(), nil)
				mockTransactions.On("RollbackTx", mock.Anything).Return(nil)
				mockTransactions.On("CommitTx", mock.Anything).Return(nil)

				mockAsymSigningKeys.On("UpdateAsymSigningKey", mock.Anything, mock.Anything).Return(&expiredKey, nil)
				mockAsymSigningKeys.On("CreateAsymSigningKey", mock.Anything, mock.Anything).Return(&models.AsymSigningKey{
					Metadata: models.ResourceMetadata{ID: "new-key"},
				}, nil)

				rsaKey, _ := rsa.GenerateKey(rand.Reader, 2048)

				mockProvider.On("Create", mock.Anything, &signingkey.CreateKeyInput{KeyID: "new-key", KeyType: signingkey.KeyTypeRSA}).Return(&signingkey.CreateKeyOutput{
					PublicKey: &rsaKey.PublicKey,
					KeyData:   []byte("plugin-data"),
				}, nil)
			},
		},
		{
			name: "key not expired",
			setupMocks: func(mockAsymSigningKeys *db.MockAsymSigningKeys, _ *db.MockTransactions, _ *signingkey.MockProvider) {
				recentTime := time.Now().Add(-1 * time.Hour)
				activeKey := models.AsymSigningKey{
					Metadata: models.ResourceMetadata{
						ID:                "active-key",
						CreationTimestamp: &recentTime,
					},
					Status: models.AsymSigningKeyStatusActive,
				}

				mockAsymSigningKeys.On("GetAsymSigningKeys", mock.Anything, mock.Anything).Return(&db.AsymSigningKeysResult{
					AsymSigningKeys: []models.AsymSigningKey{activeKey},
				}, nil)
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
			defer cancel()

			logger, _ := logger.NewForTest()

			mockAsymSigningKeys := db.NewMockAsymSigningKeys(t)
			mockTransactions := db.NewMockTransactions(t)
			mockUsers := db.NewMockUsers(t)
			mockUsers.On("GetUsers", mock.Anything, mock.Anything).Return(&db.UsersResult{Users: []models.User{}}, nil).Maybe()
			mockDBClient := &db.Client{
				AsymSigningKeys: mockAsymSigningKeys,
				Transactions:    mockTransactions,
				Users:           mockUsers,
			}
			mockProvider := signingkey.NewMockProvider(t)

			tc.setupMocks(mockAsymSigningKeys, mockTransactions, mockProvider)

			manager := withLifecycle(&jwtKeyManager{
				provider:           mockProvider,
				dbClient:           mockDBClient,
				logger:             logger,
				emailEnqueuer:      email.NewMockEnqueuer(t),
				keyRotationPeriod:  6 * time.Hour,
				providerPluginType: "test-plugin",
			})

			err := manager.lifecycle.checkForExpiredKey(ctx)
			require.NoError(t, err)
			time.Sleep(50 * time.Millisecond) // Wait for background goroutine
		})
	}
}

func TestJWTKeyManager_sendKeyDecommissionAlert(t *testing.T) {
	now := time.Now()
	decommissionedKey := &models.AsymSigningKey{
		Metadata: models.ResourceMetadata{
			ID:                   "key-1",
			LastUpdatedTimestamp: &now,
		},
		Status: models.AsymSigningKeyStatusDecommissioning,
	}

	adminUser1 := models.User{
		Metadata: models.ResourceMetadata{ID: "admin-1"},
		Email:    "admin1@example.com",
		Admin:    true,
		Active:   true,
	}

	adminUser2 := models.User{
		Metadata: models.ResourceMetadata{ID: "admin-2"},
		Email:    "admin2@example.com",
		Admin:    true,
		Active:   true,
	}

	testCases := []struct {
		name           string
		emailClient    bool
		setupMocks     func(*db.MockUsers)
		expectSendMail bool
		expectError    bool
	}{
		{
			name:        "sends email to admin users",
			emailClient: true,
			setupMocks: func(mockUsers *db.MockUsers) {
				mockUsers.On("GetUsers", mock.Anything, &db.GetUsersInput{
					Filter: &db.UserFilter{
						Admin:  ptr.Bool(true),
						Active: true,
					},
				}).Return(&db.UsersResult{
					Users: []models.User{adminUser1, adminUser2},
				}, nil)
			},
			expectSendMail: true,
		},
		{
			name:        "no email sent when no admin users",
			emailClient: true,
			setupMocks: func(mockUsers *db.MockUsers) {
				mockUsers.On("GetUsers", mock.Anything, &db.GetUsersInput{
					Filter: &db.UserFilter{
						Admin:  ptr.Bool(true),
						Active: true,
					},
				}).Return(&db.UsersResult{
					Users: []models.User{},
				}, nil)
			},
			expectSendMail: false,
		},
		{
			name:        "no email sent when emailClient is nil",
			emailClient: false,
			setupMocks: func(mockUsers *db.MockUsers) {
				mockUsers.On("GetUsers", mock.Anything, mock.Anything).Return(&db.UsersResult{Users: []models.User{}}, nil)
			},
			expectSendMail: false,
		},
		{
			name:        "handles GetUsers error gracefully",
			emailClient: true,
			setupMocks: func(mockUsers *db.MockUsers) {
				mockUsers.On("GetUsers", mock.Anything, &db.GetUsersInput{
					Filter: &db.UserFilter{
						Admin:  ptr.Bool(true),
						Active: true,
					},
				}).Return(nil, assert.AnError)
			},
			expectSendMail: false,
			expectError:    true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			logger, _ := logger.NewForTest()

			mockUsers := db.NewMockUsers(t)
			mockDBClient := &db.Client{
				Users: mockUsers,
			}

			var mockEmailClient email.Enqueuer
			if tc.emailClient {
				mockEmail := email.NewMockEnqueuer(t)
				if tc.expectSendMail {
					mockEmail.On("EnqueueEmail", mock.Anything, mock.MatchedBy(func(input *email.EnqueueEmailInput) bool {
						return input.Subject == "Signing Key Decommissioning" &&
							len(input.UserIDs) == 2 &&
							input.UserIDs[0] == "admin-1" &&
							input.UserIDs[1] == "admin-2"
					})).Return(nil)
				}
				mockEmailClient = mockEmail
			}

			tc.setupMocks(mockUsers)

			manager := withLifecycle(&jwtKeyManager{
				dbClient:                 mockDBClient,
				emailEnqueuer:            mockEmailClient,
				logger:                   logger,
				keyDecommissioningPeriod: 24 * time.Hour,
			})

			err := manager.sendKeyDecommissionAlert(ctx, decommissionedKey)
			if tc.expectError {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

// jwsKeyFilter is the filter the JWT key manager uses for the given statuses.
func jwsKeyFilter(statuses ...models.AsymSigningKeyStatus) *db.AsymSigningKeyFilter {
	usage := models.AsymSigningKeyUsageJWS
	return &db.AsymSigningKeyFilter{KeyUsage: &usage, Status: statuses}
}

// withLifecycle sets up the manager's key lifecycle, as newJWTKeyManager does.
func withLifecycle(manager *jwtKeyManager) *jwtKeyManager {
	manager.lifecycle = manager.newLifecycle()
	return manager
}
