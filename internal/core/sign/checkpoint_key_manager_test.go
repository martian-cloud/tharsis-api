package sign

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"golang.org/x/mod/sumdb/note"
	"golang.org/x/mod/sumdb/tlog"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/audittlog"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/signingkey"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/signingkey/memory"
)

// checkpointKeyFilter is the filter the checkpoint key manager uses for the given statuses.
func checkpointKeyFilter(statuses ...models.AsymSigningKeyStatus) *db.AsymSigningKeyFilter {
	usage := models.AsymSigningKeyUsageAuditCheckpoint
	return &db.AsymSigningKeyFilter{KeyUsage: &usage, Status: statuses}
}

// newTestCheckpointKey creates a checkpoint key through the manager's lifecycle with the memory plugin and mocked
// database, and returns it as stored.
func newTestCheckpointKey(t *testing.T, manager *checkpointKeyManager, mockKeys *db.MockAsymSigningKeys) *models.AsymSigningKey {
	t.Helper()

	mockKeys.On("CreateAsymSigningKey", mock.Anything, mock.MatchedBy(func(key *models.AsymSigningKey) bool {
		return key.KeyUsage == models.AsymSigningKeyUsageAuditCheckpoint && key.Status == models.AsymSigningKeyStatusCreating
	})).Return(&models.AsymSigningKey{
		Metadata:   models.ResourceMetadata{ID: "0193a1b2-0000-7000-8000-000000000001"},
		Status:     models.AsymSigningKeyStatusCreating,
		KeyUsage:   models.AsymSigningKeyUsageAuditCheckpoint,
		PluginType: "memory",
	}, nil).Once()
	mockKeys.On("UpdateAsymSigningKey", mock.Anything, mock.Anything).Return(
		func(_ context.Context, key *models.AsymSigningKey) (*models.AsymSigningKey, error) { return key, nil }).Once()

	key, err := manager.lifecycle.createKey(t.Context())
	require.NoError(t, err)
	return key
}

func TestCheckpointKeyManager_SignAndVerify(t *testing.T) {
	testLogger, _ := logger.NewForTest()
	mockKeys := db.NewMockAsymSigningKeys(t)
	plugin, err := memory.New(nil)
	require.NoError(t, err)

	manager := newCheckpointKeyManager(testLogger, &db.Client{AsymSigningKeys: mockKeys, Transactions: passthroughTransactions(t)}, &CheckpointKeyManagerOptions{
		Plugin:     plugin,
		PluginType: "memory",
	})

	key := newTestCheckpointKey(t, manager, mockKeys)
	assert.Equal(t, models.AsymSigningKeyStatusActive, key.Status)
	assert.NotNil(t, key.ActivatedAt)
	assert.Len(t, key.PublicKey, 32)
	assert.Contains(t, key.PubKeyID, audittlog.KeyName(key.Metadata.ID)+"+")

	mockKeys.On("GetAsymSigningKeys", mock.Anything, mock.MatchedBy(func(input *db.GetAsymSigningKeysInput) bool {
		return assert.ObjectsAreEqual(checkpointKeyFilter(models.AsymSigningKeyStatusActive), input.Filter)
	})).Return(&db.AsymSigningKeysResult{AsymSigningKeys: []models.AsymSigningKey{*key}}, nil)
	createdAtAsc := db.AsymSigningKeySortableFieldCreatedAtAsc
	mockKeys.On("GetAsymSigningKeys", mock.Anything, &db.GetAsymSigningKeysInput{
		Sort:   &createdAtAsc,
		Filter: checkpointKeyFilter(models.AsymSigningKeyStatusActive, models.AsymSigningKeyStatusDecommissioning, models.AsymSigningKeyStatusDecommissioned),
	}).Return(&db.AsymSigningKeysResult{AsymSigningKeys: []models.AsymSigningKey{*key}}, nil)

	signer, err := manager.Signer(t.Context())
	require.NoError(t, err)
	assert.Equal(t, audittlog.KeyName(key.Metadata.ID), signer.Name())

	checkpoint := &audittlog.Checkpoint{
		Origin:    audittlog.Origin("log-1"),
		Size:      5,
		Root:      tlog.RecordHash([]byte("root")),
		Timestamp: time.UnixMilli(1000).UTC(),
	}
	signed, err := audittlog.SignCheckpoint(checkpoint, signer)
	require.NoError(t, err)

	verifiers, err := manager.Verifiers(t.Context())
	require.NoError(t, err)
	opened, err := audittlog.OpenCheckpoint(signed, verifiers)
	require.NoError(t, err)
	assert.Equal(t, checkpoint, opened)

	// The published key verifies the checkpoint on its own, as a verifier using the keys endpoint does.
	published, err := manager.PublishedKeys(t.Context())
	require.NoError(t, err)
	require.Len(t, published, 1)
	assert.Equal(t, models.AsymSigningKeyStatusActive, published[0].Status)
	verifier, err := note.NewVerifier(published[0].VerifierKey)
	require.NoError(t, err)
	_, err = audittlog.OpenCheckpoint(signed, note.VerifierList(verifier))
	require.NoError(t, err)
}

// badSigner is a provider whose message signatures never verify.
type badSigner struct {
	*memory.Provider
}

func (badSigner) SignMessage(context.Context, signingkey.Key, signingkey.Algorithm, []byte) ([]byte, error) {
	return make([]byte, 64), nil
}

func TestCheckpointKeyManager_SignerRejectsBadSignatures(t *testing.T) {
	testLogger, _ := logger.NewForTest()
	mockKeys := db.NewMockAsymSigningKeys(t)
	plugin, err := memory.New(nil)
	require.NoError(t, err)

	manager := newCheckpointKeyManager(testLogger, &db.Client{AsymSigningKeys: mockKeys, Transactions: passthroughTransactions(t)}, &CheckpointKeyManagerOptions{
		Plugin:     badSigner{plugin},
		PluginType: "memory",
	})

	key := newTestCheckpointKey(t, manager, mockKeys)
	signer, err := newCheckpointSigner(t.Context(), manager.provider, key)
	require.NoError(t, err)

	_, err = signer.Sign([]byte("text\n"))
	assert.ErrorContains(t, err, "doesn't verify")
}

func TestCheckpointKeyManager_RejectsNonEd25519PublicKeys(t *testing.T) {
	testLogger, _ := logger.NewForTest()
	provider := signingkey.NewMockProvider(t)
	provider.On("Create", mock.Anything, &signingkey.CreateKeyInput{KeyID: "key-1", KeyType: signingkey.KeyTypeEd25519}).
		Return(&signingkey.CreateKeyOutput{PublicKey: []byte("not a key")}, nil)

	manager := newCheckpointKeyManager(testLogger, &db.Client{}, &CheckpointKeyManagerOptions{Plugin: provider, PluginType: "custom"})

	err := manager.createKey(t.Context(), &models.AsymSigningKey{Metadata: models.ResourceMetadata{ID: "key-1"}})
	assert.ErrorContains(t, err, "expected an Ed25519 public key")
}

func TestCheckpointKeyManager_PublishedKeysCache(t *testing.T) {
	createdAtAsc := db.AsymSigningKeySortableFieldCreatedAtAsc
	signedKeysInput := &db.GetAsymSigningKeysInput{
		Sort:   &createdAtAsc,
		Filter: checkpointKeyFilter(models.AsymSigningKeyStatusActive, models.AsymSigningKeyStatusDecommissioning, models.AsymSigningKeyStatusDecommissioned),
	}
	keyRow := func(id string) models.AsymSigningKey {
		return models.AsymSigningKey{Metadata: models.ResourceMetadata{ID: id}, PubKeyID: "vkey-" + id, Status: models.AsymSigningKeyStatusActive}
	}
	newManager := func(t *testing.T) (*checkpointKeyManager, *db.MockAsymSigningKeys) {
		testLogger, _ := logger.NewForTest()
		mockKeys := db.NewMockAsymSigningKeys(t)
		return newCheckpointKeyManager(testLogger, &db.Client{AsymSigningKeys: mockKeys, Transactions: passthroughTransactions(t)}, &CheckpointKeyManagerOptions{PluginType: "memory"}), mockKeys
	}

	t.Run("served from the cache until invalidated", func(t *testing.T) {
		manager, mockKeys := newManager(t)
		mockKeys.On("GetAsymSigningKeys", mock.Anything, signedKeysInput).
			Return(&db.AsymSigningKeysResult{AsymSigningKeys: []models.AsymSigningKey{keyRow("key-1")}}, nil).Once()

		for range 3 {
			published, err := manager.PublishedKeys(t.Context())
			require.NoError(t, err)
			require.Len(t, published, 1)
			assert.Equal(t, "vkey-key-1", published[0].VerifierKey)
		}

		manager.invalidatePublishedKeys()
		mockKeys.On("GetAsymSigningKeys", mock.Anything, signedKeysInput).
			Return(&db.AsymSigningKeysResult{AsymSigningKeys: []models.AsymSigningKey{keyRow("key-1"), keyRow("key-2")}}, nil).Once()

		published, err := manager.PublishedKeys(t.Context())
		require.NoError(t, err)
		assert.Len(t, published, 2)
	})

	t.Run("reloaded after a background pass", func(t *testing.T) {
		manager, mockKeys := newManager(t)
		mockKeys.On("GetAsymSigningKeys", mock.Anything, signedKeysInput).
			Return(&db.AsymSigningKeysResult{AsymSigningKeys: []models.AsymSigningKey{keyRow("key-1")}}, nil).Twice()

		_, err := manager.PublishedKeys(t.Context())
		require.NoError(t, err)
		manager.lifecycle.onTick(t.Context())
		_, err = manager.PublishedKeys(t.Context())
		require.NoError(t, err)
	})

	t.Run("a load that an invalidation overtook isn't cached", func(t *testing.T) {
		manager, mockKeys := newManager(t)
		mockKeys.On("GetAsymSigningKeys", mock.Anything, signedKeysInput).
			Run(func(mock.Arguments) { manager.invalidatePublishedKeys() }).
			Return(&db.AsymSigningKeysResult{AsymSigningKeys: []models.AsymSigningKey{keyRow("key-1")}}, nil).Once()

		_, err := manager.PublishedKeys(t.Context())
		require.NoError(t, err)
		assert.Nil(t, manager.published)
	})
}
