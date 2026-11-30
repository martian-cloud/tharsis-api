package intermediatedatakey

import (
	"bytes"
	"context"
	"encoding/base64"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/plugin/secret"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
)

const (
	testKeyID = "c0c0c0c0-c0c0-4c0c-8c0c-c0c0c0c0c0c0"
	testUsage = db.IntermediateDataKeyUsageAuditPII
	// testSecretName is the secret manager name and purpose of the test usage's key.
	testSecretName = "audit_pii_intermediate_data_key"
)

// testWrappedKey is an intermediate data key as the no-op secret manager plugin stores it: unencrypted.
var testWrappedKey = []byte(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{3}, keySize)))

func storedKey(pluginType string, wrapped []byte) *db.IntermediateDataKey {
	return &db.IntermediateDataKey{ID: testKeyID, KeyUsage: testUsage, WrappedKey: wrapped, PluginType: pluginType}
}

func newKeyring(keys db.IntermediateDataKeys, secrets secret.Manager, pluginType string) *Keyring {
	return NewKeyring(&db.Client{IntermediateDataKeys: keys}, secrets, pluginType, testUsage)
}

// loadedKey returns the test usage's key, loaded from testWrappedKey.
func loadedKey(t *testing.T) *Key {
	t.Helper()
	keys := db.NewMockIntermediateDataKeys(t)
	keys.On("GetActiveIntermediateDataKey", mock.Anything, testUsage).Return(storedKey("", testWrappedKey), nil).Once()

	keyring := newKeyring(keys, &secret.NoopManager{}, "")
	require.NoError(t, keyring.Load(context.Background()))
	key, err := keyring.Active()
	require.NoError(t, err)
	return key
}

func TestKeyringLoad(t *testing.T) {
	ctx := context.Background()

	t.Run("creates the usage's key on first startup, recording the configured plugin", func(t *testing.T) {
		keys := db.NewMockIntermediateDataKeys(t)
		keys.On("GetActiveIntermediateDataKey", mock.Anything, testUsage).Return(nil, nil).Once()

		var stored *db.IntermediateDataKey
		keys.On("CreateIntermediateDataKey", mock.Anything, mock.Anything).
			Return(func(_ context.Context, key *db.IntermediateDataKey) (*db.IntermediateDataKey, error) {
				stored = key
				return storedKey(key.PluginType, key.WrappedKey), nil
			}).Once()

		keyring := newKeyring(keys, &secret.NoopManager{}, "")
		require.NoError(t, keyring.Load(ctx))

		active, err := keyring.Active()
		require.NoError(t, err)
		assert.Equal(t, testKeyID, active.ID())
		assert.Equal(t, testUsage, stored.KeyUsage)
		assert.Equal(t, "", stored.PluginType)
		raw, err := base64.StdEncoding.DecodeString(string(stored.WrappedKey))
		require.NoError(t, err)
		assert.Len(t, raw, keySize)

		// A loaded keyring doesn't load again.
		require.NoError(t, keyring.Load(ctx))
	})

	t.Run("uses the key another instance created first", func(t *testing.T) {
		keys := db.NewMockIntermediateDataKeys(t)
		keys.On("GetActiveIntermediateDataKey", mock.Anything, testUsage).Return(nil, nil).Once()
		keys.On("CreateIntermediateDataKey", mock.Anything, mock.Anything).
			Return(nil, errors.New("conflict", errors.WithErrorCode(errors.EConflict))).Once()
		keys.On("GetActiveIntermediateDataKey", mock.Anything, testUsage).Return(storedKey("", testWrappedKey), nil).Once()

		keyring := newKeyring(keys, &secret.NoopManager{}, "")
		require.NoError(t, keyring.Load(ctx))
		active, err := keyring.Active()
		require.NoError(t, err)
		assert.Equal(t, testKeyID, active.ID())
	})

	t.Run("fails on a malformed key", func(t *testing.T) {
		keys := db.NewMockIntermediateDataKeys(t)
		keys.On("GetActiveIntermediateDataKey", mock.Anything, testUsage).Return(storedKey("", []byte("c2hvcnQ=")), nil).Once()

		assert.ErrorContains(t, newKeyring(keys, &secret.NoopManager{}, "").Load(ctx), "malformed")
	})

	t.Run("is unavailable while the secret manager is down, and loads once it is back", func(t *testing.T) {
		keys := db.NewMockIntermediateDataKeys(t)
		keys.On("GetActiveIntermediateDataKey", mock.Anything, testUsage).Return(storedKey("awskms", []byte("kms-ciphertext")), nil).Twice()
		secrets := secret.NewMockManager(t)
		// The usage names its key and purpose, so another usage's ciphertext can't be decrypted as this one.
		secrets.On("Get", mock.Anything, testSecretName, []byte("kms-ciphertext"), secret.WithPurpose(testSecretName)).Return("", errors.New("kms is down")).Once()
		secrets.On("Get", mock.Anything, testSecretName, []byte("kms-ciphertext"), secret.WithPurpose(testSecretName)).Return(string(testWrappedKey), nil).Once()

		keyring := newKeyring(keys, secrets, "awskms")

		// Before any load, and after a failed one, the key is unavailable, saying why.
		_, err := keyring.Active()
		assert.Equal(t, errors.EServiceUnavailable, errors.ErrorCode(err))

		assert.ErrorContains(t, keyring.Load(ctx), "kms is down")
		_, err = keyring.Active()
		assert.Equal(t, errors.EServiceUnavailable, errors.ErrorCode(err))
		assert.ErrorContains(t, err, "kms is down")

		require.NoError(t, keyring.Load(ctx))
		_, err = keyring.Active()
		assert.NoError(t, err)
	})

	t.Run("moves a key stored by the none plugin to the configured plugin, keeping it the same key", func(t *testing.T) {
		before := loadedKey(t)
		wrapped, err := before.Wrap([]byte("data key"), []byte("owner"))
		require.NoError(t, err)

		// The stored key is the plaintext, so it is never sent to the plugin to decrypt; the plugin encrypts it.
		keys := db.NewMockIntermediateDataKeys(t)
		keys.On("GetActiveIntermediateDataKey", mock.Anything, testUsage).Return(storedKey("", testWrappedKey), nil).Once()
		secrets := secret.NewMockManager(t)
		secrets.On("Create", mock.Anything, testSecretName, string(testWrappedKey), secret.WithPurpose(testSecretName)).Return([]byte("kms-ciphertext"), nil).Once()
		keys.On("RewrapIntermediateDataKey", mock.Anything,
			&db.IntermediateDataKey{ID: testKeyID, KeyUsage: testUsage, WrappedKey: []byte("kms-ciphertext"), PluginType: "awskms"}, "").
			Return(storedKey("awskms", []byte("kms-ciphertext")), nil).Once()

		keyring := newKeyring(keys, secrets, "awskms")
		require.NoError(t, keyring.Load(ctx))
		after, err := keyring.Active()
		require.NoError(t, err)

		dataKey, err := after.Unwrap(testKeyID, wrapped, []byte("owner"))
		require.NoError(t, err)
		assert.Equal(t, []byte("data key"), dataKey)
	})

	t.Run("refuses a key encrypted by another plugin than the configured one", func(t *testing.T) {
		keys := db.NewMockIntermediateDataKeys(t)
		keys.On("GetActiveIntermediateDataKey", mock.Anything, testUsage).Return(storedKey("awskms", []byte("kms-ciphertext")), nil).Once()

		// The none plugin would hand back the ciphertext as if it were the key.
		keyring := newKeyring(keys, secret.NewMockManager(t), "")
		assert.ErrorContains(t, keyring.Load(ctx), "encrypted by the awskms secret manager plugin, but none is configured")
	})
}

func TestKeyringStart(t *testing.T) {
	keys := db.NewMockIntermediateDataKeys(t)
	keys.On("GetActiveIntermediateDataKey", mock.Anything, testUsage).Return(storedKey("", testWrappedKey), nil).Once()

	testLogger, _ := logger.NewForTest()
	keyring := newKeyring(keys, &secret.NoopManager{}, "")
	keyring.Start(t.Context(), testLogger)

	assert.Eventually(t, func() bool {
		_, err := keyring.Active()
		return err == nil
	}, time.Second, 10*time.Millisecond)
}

func TestKeyWrapUnwrap(t *testing.T) {
	key := loadedKey(t)
	dataKey := bytes.Repeat([]byte{4}, 32)
	aad := []byte("owner-1")

	wrapped, err := key.Wrap(dataKey, aad)
	require.NoError(t, err)

	t.Run("unwraps with the same additional data", func(t *testing.T) {
		unwrapped, uErr := key.Unwrap(testKeyID, wrapped, aad)
		require.NoError(t, uErr)
		assert.Equal(t, dataKey, unwrapped)
	})

	t.Run("wraps as version, nonce, ciphertext and tag", func(t *testing.T) {
		assert.Equal(t, wrappedVersion, wrapped[0])
		assert.Len(t, wrapped, 1+12+len(dataKey)+16)
	})

	t.Run("doesn't unwrap for another owner", func(t *testing.T) {
		_, uErr := key.Unwrap(testKeyID, wrapped, []byte("owner-2"))
		assert.ErrorContains(t, uErr, "failed to decrypt")
	})

	t.Run("refuses a key wrapped under another intermediate data key", func(t *testing.T) {
		_, uErr := key.Unwrap("d0d0d0d0-d0d0-4d0d-8d0d-d0d0d0d0d0d0", wrapped, aad)
		assert.ErrorContains(t, uErr, "not the active one")
	})

	t.Run("refuses an unsupported format version", func(t *testing.T) {
		other := bytes.Clone(wrapped)
		other[0] = 0x02
		_, uErr := key.Unwrap(testKeyID, other, aad)
		assert.ErrorContains(t, uErr, "unsupported format version 2")
	})

	t.Run("refuses a key too short to hold a nonce", func(t *testing.T) {
		_, uErr := key.Unwrap(testKeyID, append([]byte{wrappedVersion}, make([]byte, 11)...), aad)
		assert.ErrorContains(t, uErr, "malformed")
	})
}
