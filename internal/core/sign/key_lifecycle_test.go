package sign

import (
	"context"
	"testing"
	"time"

	"github.com/aws/smithy-go/ptr"
	"github.com/lestrrat-go/jwx/v2/jwk"
	"github.com/lestrrat-go/jwx/v2/jwt"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/pagination"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/signingkey"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/signingkey/memory"
)

// newTestLifecycle returns a checkpoint-usage lifecycle over mocks whose create function just names the key.
func newTestLifecycle(t *testing.T) (*keyLifecycle, *db.MockAsymSigningKeys, *db.MockTransactions, *signingkey.MockProvider) {
	testLogger, _ := logger.NewForTest()
	keys := db.NewMockAsymSigningKeys(t)
	transactions := db.NewMockTransactions(t)
	provider := signingkey.NewMockProvider(t)

	return &keyLifecycle{
		logger:   testLogger,
		plugin:   provider,
		dbClient: &db.Client{AsymSigningKeys: keys, Transactions: transactions},
		create: func(_ context.Context, key *models.AsymSigningKey) error {
			key.PubKeyID = "pub-" + key.Metadata.ID
			return nil
		},
		description:        "test key",
		usage:              models.AsymSigningKeyUsageAuditCheckpoint,
		pluginType:         "memory",
		decommissionPeriod: 24 * time.Hour,
	}, keys, transactions, provider
}

// returnInput makes an update mock return the key it was given.
func returnInput(_ context.Context, key *models.AsymSigningKey) (*models.AsymSigningKey, error) {
	return key, nil
}

func expectActiveKey(keys *db.MockAsymSigningKeys, active ...models.AsymSigningKey) {
	keys.On("GetAsymSigningKeys", mock.Anything, &db.GetAsymSigningKeysInput{
		Filter:            checkpointKeyFilter(models.AsymSigningKeyStatusActive),
		PaginationOptions: &pagination.Options{First: ptr.Int32(1)},
	}).Return(&db.AsymSigningKeysResult{AsymSigningKeys: active}, nil)
}

func TestKeyLifecycle_rotate(t *testing.T) {
	oldKey := models.AsymSigningKey{Metadata: models.ResourceMetadata{ID: "old-key"}, Status: models.AsymSigningKeyStatusActive}

	t.Run("replaces the active key", func(t *testing.T) {
		lifecycle, keys, transactions, _ := newTestLifecycle(t)
		expectActiveKey(keys, oldKey)
		transactions.On("BeginTx", mock.Anything).Return(t.Context(), nil)
		transactions.On("CommitTx", mock.Anything).Return(nil)
		transactions.On("RollbackTx", mock.Anything).Return(nil)

		keys.On("UpdateAsymSigningKey", mock.Anything, mock.MatchedBy(func(key *models.AsymSigningKey) bool {
			return key.Metadata.ID == "old-key"
		})).Return(returnInput).Once()
		keys.On("CreateAsymSigningKey", mock.Anything, mock.MatchedBy(func(key *models.AsymSigningKey) bool {
			return key.Status == models.AsymSigningKeyStatusCreating && key.KeyUsage == models.AsymSigningKeyUsageAuditCheckpoint
		})).Return(&models.AsymSigningKey{Metadata: models.ResourceMetadata{ID: "new-key"}, Status: models.AsymSigningKeyStatusCreating}, nil)
		keys.On("UpdateAsymSigningKey", mock.Anything, mock.MatchedBy(func(key *models.AsymSigningKey) bool {
			return key.Metadata.ID == "new-key"
		})).Return(returnInput).Once()

		newKey, err := lifecycle.rotate(t.Context())
		require.NoError(t, err)
		assert.Equal(t, "new-key", newKey.Metadata.ID)
		assert.Equal(t, models.AsymSigningKeyStatusActive, newKey.Status)
		assert.Equal(t, "pub-new-key", newKey.PubKeyID)
		assert.NotNil(t, newKey.ActivatedAt)

		updated := keys.Calls[1].Arguments.Get(1).(*models.AsymSigningKey)
		assert.Equal(t, models.AsymSigningKeyStatusDecommissioning, updated.Status)
		assert.NotNil(t, updated.DecommissioningAt)
	})

	t.Run("a concurrent rotation is a conflict", func(t *testing.T) {
		lifecycle, keys, transactions, _ := newTestLifecycle(t)
		expectActiveKey(keys, oldKey)
		transactions.On("BeginTx", mock.Anything).Return(t.Context(), nil)
		transactions.On("RollbackTx", mock.Anything).Return(nil)
		keys.On("UpdateAsymSigningKey", mock.Anything, mock.Anything).
			Return(nil, errors.New("resource version does not match", errors.WithErrorCode(errors.EOptimisticLock)))

		_, err := lifecycle.rotate(t.Context())
		assert.Equal(t, errors.EConflict, errors.ErrorCode(err))
		assert.ErrorContains(t, err, "already being rotated")
	})

	t.Run("another instance's key creation is a conflict, without waiting", func(t *testing.T) {
		lifecycle, keys, transactions, _ := newTestLifecycle(t)
		// The active key is read once, by rotate; waiting for another instance's key would read it again.
		keys.On("GetAsymSigningKeys", mock.Anything, &db.GetAsymSigningKeysInput{
			Filter:            checkpointKeyFilter(models.AsymSigningKeyStatusActive),
			PaginationOptions: &pagination.Options{First: ptr.Int32(1)},
		}).Return(&db.AsymSigningKeysResult{AsymSigningKeys: []models.AsymSigningKey{oldKey}}, nil).Once()
		transactions.On("BeginTx", mock.Anything).Return(t.Context(), nil)
		transactions.On("RollbackTx", mock.Anything).Return(nil)
		keys.On("UpdateAsymSigningKey", mock.Anything, mock.Anything).Return(returnInput).Once()
		keys.On("CreateAsymSigningKey", mock.Anything, mock.Anything).
			Return(nil, errors.New("key already exists", errors.WithErrorCode(errors.EOptimisticLock)))

		start := time.Now()
		_, err := lifecycle.rotate(t.Context())
		assert.Equal(t, errors.EConflict, errors.ErrorCode(err))
		assert.Less(t, time.Since(start), 5*time.Second)
	})

	t.Run("no active key", func(t *testing.T) {
		lifecycle, keys, _, _ := newTestLifecycle(t)
		expectActiveKey(keys)

		_, err := lifecycle.rotate(t.Context())
		assert.ErrorContains(t, err, "no active test key found")
	})
}

func TestKeyLifecycle_backgroundPass(t *testing.T) {
	expiredDecommissioning := models.AsymSigningKey{
		Metadata:          models.ResourceMetadata{ID: "old-key"},
		Status:            models.AsymSigningKeyStatusDecommissioning,
		DecommissioningAt: ptr.Time(time.Now().Add(-48 * time.Hour)),
		PluginData:        []byte("plugin-data"),
	}

	t.Run("retires keys when automatic rotation is off", func(t *testing.T) {
		lifecycle, keys, _, provider := newTestLifecycle(t)
		ticks := 0
		lifecycle.onTick = func(context.Context) { ticks++ }

		// No active-key lookup is expected: with no rotation period the pass never checks for an expired key.
		keys.On("GetAsymSigningKeys", mock.Anything, &db.GetAsymSigningKeysInput{
			Filter: checkpointKeyFilter(models.AsymSigningKeyStatusDecommissioning),
		}).Return(&db.AsymSigningKeysResult{AsymSigningKeys: []models.AsymSigningKey{expiredDecommissioning}}, nil)
		provider.On("Delete", mock.Anything, signingkey.Key{ID: "old-key", Data: []byte("plugin-data")}).Return(nil)
		keys.On("UpdateAsymSigningKey", mock.Anything, mock.MatchedBy(func(key *models.AsymSigningKey) bool {
			return key.Status == models.AsymSigningKeyStatusDecommissioned && key.PluginData == nil && key.DecommissionedAt != nil
		})).Return(returnInput)

		lifecycle.backgroundPass(t.Context())
		assert.Equal(t, 1, ticks)
	})

	t.Run("checks for an expired key when automatic rotation is on", func(t *testing.T) {
		lifecycle, keys, _, _ := newTestLifecycle(t)
		lifecycle.rotationPeriod = 365 * 24 * time.Hour

		keys.On("GetAsymSigningKeys", mock.Anything, &db.GetAsymSigningKeysInput{
			Filter: checkpointKeyFilter(models.AsymSigningKeyStatusDecommissioning),
		}).Return(&db.AsymSigningKeysResult{}, nil)
		expectActiveKey(keys, models.AsymSigningKey{
			Metadata:    models.ResourceMetadata{ID: "active-key"},
			Status:      models.AsymSigningKeyStatusActive,
			ActivatedAt: ptr.Time(time.Now()),
		})

		lifecycle.backgroundPass(t.Context())
	})
}

// TestJWTKeyManager_retiredKeyStopsVerifying checks that once a JWT signing key is retired, a re-sync drops
// it from the JWK set and tokens it signed stop verifying, without any database event.
func TestJWTKeyManager_retiredKeyStopsVerifying(t *testing.T) {
	ctx := t.Context()
	testLogger, _ := logger.NewForTest()
	provider, err := memory.New(nil)
	require.NoError(t, err)

	keys := db.NewMockAsymSigningKeys(t)
	manager := withLifecycle(&jwtKeyManager{
		provider:  provider,
		dbClient:  &db.Client{AsymSigningKeys: keys},
		logger:    testLogger,
		keySet:    jwk.NewSet(),
		issuerURL: "https://tharsis.example.com",
	})

	oldKey := &models.AsymSigningKey{Metadata: models.ResourceMetadata{ID: "old-key"}, Status: models.AsymSigningKeyStatusDecommissioning}
	newKey := &models.AsymSigningKey{Metadata: models.ResourceMetadata{ID: "new-key"}, Status: models.AsymSigningKeyStatusActive}
	require.NoError(t, manager.createJWSKey(ctx, oldKey))
	require.NoError(t, manager.createJWSKey(ctx, newKey))

	syncFilter := &db.GetAsymSigningKeysInput{
		Filter: jwsKeyFilter(models.AsymSigningKeyStatusActive, models.AsymSigningKeyStatusDecommissioning),
	}
	keys.On("GetAsymSigningKeys", mock.Anything, syncFilter).
		Return(&db.AsymSigningKeysResult{AsymSigningKeys: []models.AsymSigningKey{*oldKey, *newKey}}, nil).Once()
	// After the old key is retired, the sync query only finds the new key.
	keys.On("GetAsymSigningKeys", mock.Anything, syncFilter).
		Return(&db.AsymSigningKeysResult{AsymSigningKeys: []models.AsymSigningKey{*newKey}}, nil)

	token := jwt.New()
	require.NoError(t, token.Set(jwt.IssuerKey, manager.issuerURL))
	require.NoError(t, token.Set(jwt.ExpirationKey, time.Now().Add(time.Hour).Unix()))
	payload, err := jwt.NewSerializer().Serialize(token)
	require.NoError(t, err)
	signed, err := provider.SignJWS(ctx, providerKey(oldKey), signingkey.AlgorithmRS256, oldKey.PubKeyID, payload)
	require.NoError(t, err)

	manager.resyncKeySet(ctx)
	_, err = manager.VerifyToken(ctx, string(signed))
	require.NoError(t, err, "a decommissioning key still verifies")

	manager.resyncKeySet(ctx)
	jwks, err := manager.GetKeys(ctx)
	require.NoError(t, err)
	assert.NotContains(t, string(jwks), oldKey.PubKeyID)
	assert.Contains(t, string(jwks), newKey.PubKeyID)

	_, err = manager.VerifyToken(ctx, string(signed))
	assert.Error(t, err, "a retired key no longer verifies")
}
