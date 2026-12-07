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

// passthroughTransactions returns a transactions mock whose transactions all succeed.
func passthroughTransactions(t *testing.T) *db.MockTransactions {
	transactions := db.NewMockTransactions(t)
	transactions.On("BeginTx", mock.Anything).Return(func(ctx context.Context) (context.Context, error) { return ctx, nil }).Maybe()
	transactions.On("CommitTx", mock.Anything).Return(nil).Maybe()
	transactions.On("RollbackTx", mock.Anything).Return(nil).Maybe()
	return transactions
}

// statusChange is a key status change a test's recorder saw.
type statusChange struct {
	keyID    string
	previous models.AsymSigningKeyStatus
	status   models.AsymSigningKeyStatus
}

// recordStatusChanges makes the lifecycle record its status changes into the returned list, failing each one with
// err when it is set.
func recordStatusChanges(lifecycle *keyLifecycle, err error) *[]statusChange {
	changes := &[]statusChange{}
	lifecycle.recordStatusChange = func(_ context.Context, key *models.AsymSigningKey, previous models.AsymSigningKeyStatus) error {
		*changes = append(*changes, statusChange{keyID: key.Metadata.ID, previous: previous, status: key.Status})
		return err
	}
	return changes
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
		changes := recordStatusChanges(lifecycle, nil)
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

		// The new key is created, then the old one decommissioned before the new one is activated.
		updated := keys.Calls[2].Arguments.Get(1).(*models.AsymSigningKey)
		assert.Equal(t, "old-key", updated.Metadata.ID)
		assert.Equal(t, models.AsymSigningKeyStatusDecommissioning, updated.Status)
		assert.NotNil(t, updated.DecommissioningAt)

		assert.Equal(t, []statusChange{
			{keyID: "new-key", status: models.AsymSigningKeyStatusCreating},
			{keyID: "old-key", previous: models.AsymSigningKeyStatusActive, status: models.AsymSigningKeyStatusDecommissioning},
			{keyID: "new-key", previous: models.AsymSigningKeyStatusCreating, status: models.AsymSigningKeyStatusActive},
		}, *changes)
	})

	t.Run("a status change that can't be recorded fails the rotation", func(t *testing.T) {
		lifecycle, keys, transactions, _ := newTestLifecycle(t)
		recordStatusChanges(lifecycle, errors.New("outbox unavailable"))
		expectActiveKey(keys, oldKey)
		transactions.On("BeginTx", mock.Anything).Return(t.Context(), nil)
		transactions.On("RollbackTx", mock.Anything).Return(nil)
		keys.On("CreateAsymSigningKey", mock.Anything, mock.Anything).
			Return(&models.AsymSigningKey{Metadata: models.ResourceMetadata{ID: "new-key"}, Status: models.AsymSigningKeyStatusCreating}, nil)

		_, err := lifecycle.rotate(t.Context())
		assert.ErrorContains(t, err, "outbox unavailable")
		transactions.AssertNotCalled(t, "CommitTx", mock.Anything)
	})

	t.Run("an old key that changed during the rotation is a conflict, and abandons the new key", func(t *testing.T) {
		lifecycle, keys, transactions, provider := newTestLifecycle(t)
		changes := recordStatusChanges(lifecycle, nil)
		expectActiveKey(keys, oldKey)
		transactions.On("BeginTx", mock.Anything).Return(t.Context(), nil)
		transactions.On("RollbackTx", mock.Anything).Return(nil)
		// The new key's creating row, then its delete as failed.
		transactions.On("CommitTx", mock.Anything).Return(nil).Twice()
		newKey := &models.AsymSigningKey{Metadata: models.ResourceMetadata{ID: "new-key"}, Status: models.AsymSigningKeyStatusCreating}
		keys.On("CreateAsymSigningKey", mock.Anything, mock.Anything).Return(newKey, nil)
		keys.On("UpdateAsymSigningKey", mock.Anything, mock.Anything).
			Return(nil, errors.New("resource version does not match", errors.WithErrorCode(errors.EOptimisticLock)))
		provider.On("Delete", mock.Anything, mock.MatchedBy(func(key signingkey.Key) bool { return key.ID == "new-key" })).Return(nil).Once()
		keys.On("DeleteAsymSigningKey", mock.Anything, mock.MatchedBy(func(key *models.AsymSigningKey) bool {
			return key.Metadata.ID == "new-key"
		})).Return(nil).Once()

		_, err := lifecycle.rotate(t.Context())
		assert.Equal(t, errors.EConflict, errors.ErrorCode(err))
		assert.ErrorContains(t, err, "already being rotated")
		assert.Equal(t, []statusChange{
			{keyID: "new-key", status: models.AsymSigningKeyStatusCreating},
			{keyID: "new-key", previous: models.AsymSigningKeyStatusCreating, status: models.AsymSigningKeyStatusFailed},
		}, *changes)
	})

	t.Run("a new key that can't be activated is abandoned, leaving the old key unchanged", func(t *testing.T) {
		lifecycle, keys, transactions, provider := newTestLifecycle(t)
		changes := recordStatusChanges(lifecycle, nil)
		transactions.On("BeginTx", mock.Anything).Return(t.Context(), nil)
		transactions.On("RollbackTx", mock.Anything).Return(nil)
		// The new key's creating row, then its delete as failed.
		transactions.On("CommitTx", mock.Anything).Return(nil).Twice()
		keys.On("CreateAsymSigningKey", mock.Anything, mock.Anything).
			Return(&models.AsymSigningKey{Metadata: models.ResourceMetadata{ID: "new-key"}, Status: models.AsymSigningKeyStatusCreating}, nil)
		keys.On("UpdateAsymSigningKey", mock.Anything, mock.MatchedBy(func(key *models.AsymSigningKey) bool {
			return key.Metadata.ID == "old-key"
		})).Return(returnInput).Once()
		keys.On("UpdateAsymSigningKey", mock.Anything, mock.MatchedBy(func(key *models.AsymSigningKey) bool {
			return key.Metadata.ID == "new-key"
		})).Return(nil, errors.New("db unavailable")).Once()
		provider.On("Delete", mock.Anything, mock.MatchedBy(func(key signingkey.Key) bool { return key.ID == "new-key" })).Return(nil).Once()
		keys.On("DeleteAsymSigningKey", mock.Anything, mock.MatchedBy(func(key *models.AsymSigningKey) bool {
			return key.Metadata.ID == "new-key"
		})).Return(nil).Once()

		expiredKey := oldKey
		_, err := lifecycle.rotateKey(t.Context(), &expiredKey)
		assert.ErrorContains(t, err, "db unavailable")
		assert.Equal(t, oldKey, expiredKey)
		assert.Equal(t, statusChange{keyID: "new-key", previous: models.AsymSigningKeyStatusCreating, status: models.AsymSigningKeyStatusFailed},
			(*changes)[len(*changes)-1])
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

// expectNoStaleKeys expects a background pass's cleanup to find no stale creating keys.
func expectNoStaleKeys(keys *db.MockAsymSigningKeys) {
	keys.On("GetAsymSigningKeys", mock.Anything, &db.GetAsymSigningKeysInput{
		Filter: checkpointKeyFilter(models.AsymSigningKeyStatusCreating),
	}).Return(&db.AsymSigningKeysResult{}, nil)
}

func TestKeyLifecycle_backgroundPass(t *testing.T) {
	expiredDecommissioning := models.AsymSigningKey{
		Metadata:          models.ResourceMetadata{ID: "old-key"},
		Status:            models.AsymSigningKeyStatusDecommissioning,
		DecommissioningAt: ptr.Time(time.Now().Add(-48 * time.Hour)),
		PluginData:        []byte("plugin-data"),
	}

	t.Run("retires keys when automatic rotation is off", func(t *testing.T) {
		lifecycle, keys, transactions, provider := newTestLifecycle(t)
		changes := recordStatusChanges(lifecycle, nil)
		expectNoStaleKeys(keys)
		transactions.On("BeginTx", mock.Anything).Return(t.Context(), nil)
		transactions.On("CommitTx", mock.Anything).Return(nil).Once()
		transactions.On("RollbackTx", mock.Anything).Return(nil)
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
		assert.Equal(t, []statusChange{
			{keyID: "old-key", previous: models.AsymSigningKeyStatusDecommissioning, status: models.AsymSigningKeyStatusDecommissioned},
		}, *changes)
	})

	t.Run("a retirement that can't be recorded isn't committed", func(t *testing.T) {
		lifecycle, keys, transactions, provider := newTestLifecycle(t)
		recordStatusChanges(lifecycle, errors.New("outbox unavailable"))
		expectNoStaleKeys(keys)
		transactions.On("BeginTx", mock.Anything).Return(t.Context(), nil)
		transactions.On("RollbackTx", mock.Anything).Return(nil)

		keys.On("GetAsymSigningKeys", mock.Anything, &db.GetAsymSigningKeysInput{
			Filter: checkpointKeyFilter(models.AsymSigningKeyStatusDecommissioning),
		}).Return(&db.AsymSigningKeysResult{AsymSigningKeys: []models.AsymSigningKey{expiredDecommissioning}}, nil)
		provider.On("Delete", mock.Anything, mock.Anything).Return(nil)
		keys.On("UpdateAsymSigningKey", mock.Anything, mock.Anything).Return(returnInput)

		lifecycle.backgroundPass(t.Context())
		transactions.AssertNotCalled(t, "CommitTx", mock.Anything)
	})

	t.Run("keeps a key another instance may still be creating", func(t *testing.T) {
		lifecycle, keys, _, _ := newTestLifecycle(t)
		// Past the startup cutoff but not the background pass's, so no delete is expected.
		creating := time.Now().Add(-2 * keyCreationTimeout)
		keys.On("GetAsymSigningKeys", mock.Anything, &db.GetAsymSigningKeysInput{Filter: checkpointKeyFilter(models.AsymSigningKeyStatusCreating)}).
			Return(&db.AsymSigningKeysResult{AsymSigningKeys: []models.AsymSigningKey{
				{Metadata: models.ResourceMetadata{ID: "in-flight", CreationTimestamp: &creating}, Status: models.AsymSigningKeyStatusCreating},
			}}, nil)
		keys.On("GetAsymSigningKeys", mock.Anything, &db.GetAsymSigningKeysInput{
			Filter: checkpointKeyFilter(models.AsymSigningKeyStatusDecommissioning),
		}).Return(&db.AsymSigningKeysResult{}, nil)

		lifecycle.backgroundPass(t.Context())
		keys.AssertNotCalled(t, "DeleteAsymSigningKey", mock.Anything, mock.Anything)
	})

	t.Run("checks for an expired key when automatic rotation is on", func(t *testing.T) {
		lifecycle, keys, _, _ := newTestLifecycle(t)
		lifecycle.rotationPeriod = 365 * 24 * time.Hour
		expectNoStaleKeys(keys)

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

func TestKeyLifecycle_initialize(t *testing.T) {
	t.Run("uses the active key", func(t *testing.T) {
		lifecycle, keys, _, _ := newTestLifecycle(t)
		expectNoStaleKeys(keys)
		expectActiveKey(keys, models.AsymSigningKey{Metadata: models.ResourceMetadata{ID: "active-key"}, Status: models.AsymSigningKeyStatusActive, PluginType: "memory"})

		key, err := lifecycle.initialize(t.Context())
		require.NoError(t, err)
		assert.Equal(t, "active-key", key.Metadata.ID)
	})

	t.Run("creates a key when none is active", func(t *testing.T) {
		lifecycle, keys, _, _ := newTestLifecycle(t)
		lifecycle.dbClient.Transactions = passthroughTransactions(t)
		expectNoStaleKeys(keys)
		expectActiveKey(keys)
		keys.On("CreateAsymSigningKey", mock.Anything, mock.Anything).Return(&models.AsymSigningKey{
			Metadata: models.ResourceMetadata{ID: "new-key"}, Status: models.AsymSigningKeyStatusCreating, PluginType: "memory",
		}, nil)
		keys.On("UpdateAsymSigningKey", mock.Anything, mock.Anything).Return(returnInput)

		key, err := lifecycle.initialize(t.Context())
		require.NoError(t, err)
		assert.Equal(t, "new-key", key.Metadata.ID)
		assert.Equal(t, models.AsymSigningKeyStatusActive, key.Status)
	})
}

func TestKeyLifecycle_createKey(t *testing.T) {
	lifecycle, keys, transactions, _ := newTestLifecycle(t)
	changes := recordStatusChanges(lifecycle, nil)
	transactions.On("BeginTx", mock.Anything).Return(t.Context(), nil)
	transactions.On("RollbackTx", mock.Anything).Return(nil)
	// The creating row commits before the plugin creates the key, so other instances wait for it.
	transactions.On("CommitTx", mock.Anything).Return(nil).Twice()
	keys.On("CreateAsymSigningKey", mock.Anything, mock.Anything).
		Return(&models.AsymSigningKey{Metadata: models.ResourceMetadata{ID: "new-key"}, Status: models.AsymSigningKeyStatusCreating}, nil)
	keys.On("UpdateAsymSigningKey", mock.Anything, mock.Anything).Return(returnInput)

	key, err := lifecycle.createKey(t.Context())
	require.NoError(t, err)
	assert.Equal(t, models.AsymSigningKeyStatusActive, key.Status)
	assert.Equal(t, []statusChange{
		{keyID: "new-key", status: models.AsymSigningKeyStatusCreating},
		{keyID: "new-key", previous: models.AsymSigningKeyStatusCreating, status: models.AsymSigningKeyStatusActive},
	}, *changes)
}

func TestKeyLifecycle_createKeyPluginFailure(t *testing.T) {
	lifecycle, keys, transactions, _ := newTestLifecycle(t)
	changes := recordStatusChanges(lifecycle, nil)
	lifecycle.create = func(context.Context, *models.AsymSigningKey) error { return errors.New("plugin unavailable") }
	transactions.On("BeginTx", mock.Anything).Return(t.Context(), nil)
	transactions.On("RollbackTx", mock.Anything).Return(nil)
	// The creating row, then its delete with the failed status change.
	transactions.On("CommitTx", mock.Anything).Return(nil).Twice()
	keys.On("CreateAsymSigningKey", mock.Anything, mock.Anything).
		Return(&models.AsymSigningKey{Metadata: models.ResourceMetadata{ID: "new-key"}, Status: models.AsymSigningKeyStatusCreating}, nil)
	keys.On("DeleteAsymSigningKey", mock.Anything, mock.Anything).Return(nil)

	_, err := lifecycle.createKey(t.Context())
	require.ErrorContains(t, err, "plugin unavailable")
	assert.Equal(t, []statusChange{
		{keyID: "new-key", status: models.AsymSigningKeyStatusCreating},
		{keyID: "new-key", previous: models.AsymSigningKeyStatusCreating, status: models.AsymSigningKeyStatusFailed},
	}, *changes)
}

func TestKeyLifecycle_cleanupFailedKeys(t *testing.T) {
	// A key left creating by an instance that stopped mid-creation is deleted as failed, so its committed creating
	// event isn't left unexplained; a recent one may still be in progress and is kept.
	lifecycle, keys, transactions, _ := newTestLifecycle(t)
	changes := recordStatusChanges(lifecycle, nil)
	stale, recent := time.Now().Add(-2*keyCreationTimeout), time.Now()
	staleKey := models.AsymSigningKey{Metadata: models.ResourceMetadata{ID: "stale-key", CreationTimestamp: &stale}, Status: models.AsymSigningKeyStatusCreating}
	recentKey := models.AsymSigningKey{Metadata: models.ResourceMetadata{ID: "recent-key", CreationTimestamp: &recent}, Status: models.AsymSigningKeyStatusCreating}
	keys.On("GetAsymSigningKeys", mock.Anything, &db.GetAsymSigningKeysInput{Filter: checkpointKeyFilter(models.AsymSigningKeyStatusCreating)}).
		Return(&db.AsymSigningKeysResult{AsymSigningKeys: []models.AsymSigningKey{staleKey, recentKey}}, nil)
	transactions.On("BeginTx", mock.Anything).Return(t.Context(), nil).Once()
	transactions.On("CommitTx", mock.Anything).Return(nil).Once()
	transactions.On("RollbackTx", mock.Anything).Return(nil).Once()
	keys.On("DeleteAsymSigningKey", mock.Anything, mock.MatchedBy(func(key *models.AsymSigningKey) bool {
		return key.Metadata.ID == "stale-key"
	})).Return(nil).Once()

	require.NoError(t, lifecycle.cleanupFailedKeys(t.Context(), keyCreationTimeout))
	assert.Equal(t, []statusChange{
		{keyID: "stale-key", previous: models.AsymSigningKeyStatusCreating, status: models.AsymSigningKeyStatusFailed},
	}, *changes)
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
		dbClient:  &db.Client{AsymSigningKeys: keys, Transactions: passthroughTransactions(t)},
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
