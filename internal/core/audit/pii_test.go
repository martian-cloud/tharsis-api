package audit

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/plugin/secret"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
)

const (
	testIntermediateDataKeyID = "c0c0c0c0-c0c0-4c0c-8c0c-c0c0c0c0c0c0"
	testKID                   = "d0d0d0d0-d0d0-4d0d-8d0d-d0d0d0d0d0d0"
	otherKID                  = "e0e0e0e0-e0e0-4e0e-8e0e-e0e0e0e0e0e0"
	testEventID               = "01937a2b-0000-7000-8000-000000000001"
)

// testWrappedIntermediateDataKey is an intermediate data key as the no-op secret manager plugin stores it: unencrypted.
var testWrappedIntermediateDataKey = []byte(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{3}, piiKeySize)))

func newTestKeyring(t *testing.T) (*PIIKeyring, *db.MockAuditPIIKeys) {
	t.Helper()
	keys := db.NewMockAuditPIIKeys(t)
	intermediateDataKeys := db.NewMockIntermediateDataKeys(t)
	intermediateDataKeys.On("GetActiveIntermediateDataKey", mock.Anything, db.IntermediateDataKeyUsageAuditPII).
		Return(&db.IntermediateDataKey{ID: testIntermediateDataKeyID, KeyUsage: db.IntermediateDataKeyUsageAuditPII, WrappedKey: testWrappedIntermediateDataKey}, nil).Once()

	keyring := NewPIIKeyring(&db.Client{AuditPIIKeys: keys, IntermediateDataKeys: intermediateDataKeys}, &secret.NoopManager{}, "")
	require.NoError(t, keyring.Load(context.Background()))
	return keyring, keys
}

func TestPIIKeySealOpen(t *testing.T) {
	key, err := newPIIKey(testKID, callerUserID, bytes.Repeat([]byte{9}, piiKeySize))
	require.NoError(t, err)

	plaintext := []byte(`{"email":"jane@example.com","username":"jane"}`)
	envelope := key.Seal(testEventID, plaintext)

	assert.Equal(t, testKID, envelope.KID)
	assert.Equal(t, piiAlgorithm, envelope.Algorithm)
	assert.NotContains(t, envelope.Ciphertext, "jane")

	pii, err := key.Open(testEventID, callerUserID, envelope)
	require.NoError(t, err)
	assert.Equal(t, &ActorPII{Username: "jane", Email: "jane@example.com"}, pii)

	t.Run("is deterministic for the same event and plaintext", func(t *testing.T) {
		assert.Equal(t, envelope, key.Seal(testEventID, plaintext))
	})

	t.Run("uses a different nonce for another event or plaintext", func(t *testing.T) {
		assert.NotEqual(t, envelope.Nonce, key.Seal("01937a2b-0000-7000-8000-000000000002", plaintext).Nonce)
		assert.NotEqual(t, envelope.Nonce, key.Seal(testEventID, []byte(`{"username":"john"}`)).Nonce)
	})

	t.Run("has exactly the placeholder's length", func(t *testing.T) {
		placeholder := placeholderEnvelope(len(plaintext))
		sealed, mErr := json.Marshal(envelope)
		require.NoError(t, mErr)
		fake, mErr := json.Marshal(placeholder)
		require.NoError(t, mErr)
		assert.Len(t, fake, len(sealed))
	})

	t.Run("doesn't decrypt when moved to another event or user", func(t *testing.T) {
		_, oErr := key.Open("01937a2b-0000-7000-8000-000000000002", callerUserID, envelope)
		assert.ErrorContains(t, oErr, "failed to decrypt")

		_, oErr = key.Open(testEventID, memberUserID, envelope)
		assert.Error(t, oErr)
	})

	t.Run("doesn't decrypt tampered ciphertext", func(t *testing.T) {
		ciphertext, dErr := base64.StdEncoding.DecodeString(envelope.Ciphertext)
		require.NoError(t, dErr)
		ciphertext[0] ^= 1

		tampered := *envelope
		tampered.Ciphertext = base64.StdEncoding.EncodeToString(ciphertext)
		_, oErr := key.Open(testEventID, callerUserID, &tampered)
		assert.ErrorContains(t, oErr, "failed to decrypt")
	})

	t.Run("rejects an envelope under another key", func(t *testing.T) {
		other := *envelope
		other.KID = otherKID
		_, oErr := key.Open(testEventID, callerUserID, &other)
		assert.ErrorContains(t, oErr, "isn't under key")
	})
}

func TestPIIKeyringUnavailable(t *testing.T) {
	ctx := context.Background()

	// The intermediate data key is under the audit_pii usage; while it can't be decrypted, no personal data can be read
	// or sealed. Loading itself is tested in package intermediatedatakey.
	intermediateDataKeys := db.NewMockIntermediateDataKeys(t)
	intermediateDataKeys.On("GetActiveIntermediateDataKey", mock.Anything, db.IntermediateDataKeyUsageAuditPII).
		Return(&db.IntermediateDataKey{ID: testIntermediateDataKeyID, KeyUsage: db.IntermediateDataKeyUsageAuditPII, WrappedKey: []byte("kms-ciphertext"), PluginType: "awskms"}, nil).Once()
	secrets := secret.NewMockManager(t)
	secrets.On("Get", mock.Anything, "audit_pii_intermediate_data_key", []byte("kms-ciphertext"), secret.WithPurpose("audit_pii_intermediate_data_key")).
		Return("", errors.New("kms is down")).Once()

	keyring := NewPIIKeyring(&db.Client{IntermediateDataKeys: intermediateDataKeys}, secrets, "awskms")

	_, err := keyring.LiveKeys(ctx, []string{callerUserID})
	assert.Equal(t, errors.EServiceUnavailable, errors.ErrorCode(err))

	assert.ErrorContains(t, keyring.Load(ctx), "kms is down")
	_, err = keyring.KeyByID(ctx, testKID)
	assert.Equal(t, errors.EServiceUnavailable, errors.ErrorCode(err))
	assert.ErrorContains(t, err, "kms is down")
}

func TestPIIKeyringLiveKeys(t *testing.T) {
	ctx := context.Background()

	t.Run("creates missing keys in user ID order and returns existing ones", func(t *testing.T) {
		keyring, keys := newTestKeyring(t)

		existing, err := keyring.createWrapped(memberUserID)
		require.NoError(t, err)
		existing.ID = testKID

		// Duplicates are looked up once, sorted.
		keys.On("GetLiveKeys", mock.Anything, []string{memberUserID, callerUserID}).Return([]db.AuditPIIKey{*existing}, nil).Once()
		keys.On("CreateKey", mock.Anything, mock.MatchedBy(func(key *db.AuditPIIKey) bool {
			return key.UserID == callerUserID && key.IntermediateDataKeyID == testIntermediateDataKeyID
		})).Return(func(_ context.Context, key *db.AuditPIIKey) (*db.AuditPIIKey, error) {
			created := *key
			created.ID = otherKID
			return &created, nil
		}).Once()

		live, err := keyring.LiveKeys(ctx, []string{memberUserID, callerUserID, memberUserID})
		require.NoError(t, err)
		require.Len(t, live, 2)
		assert.Equal(t, testKID, live[memberUserID].kid)
		assert.Equal(t, otherKID, live[callerUserID].kid)
	})

	t.Run("uses the key another worker created first", func(t *testing.T) {
		keyring, keys := newTestKeyring(t)

		winner, err := keyring.createWrapped(callerUserID)
		require.NoError(t, err)
		winner.ID = testKID

		keys.On("GetLiveKeys", mock.Anything, []string{callerUserID}).Return([]db.AuditPIIKey{}, nil).Once()
		keys.On("CreateKey", mock.Anything, mock.Anything).
			Return(nil, errors.New("conflict", errors.WithErrorCode(errors.EConflict))).Once()
		keys.On("GetLiveKeys", mock.Anything, []string{callerUserID}).Return([]db.AuditPIIKey{*winner}, nil).Once()

		live, err := keyring.LiveKeys(ctx, []string{callerUserID})
		require.NoError(t, err)
		assert.Equal(t, testKID, live[callerUserID].kid)
	})

	t.Run("doesn't decrypt a key row moved to another user", func(t *testing.T) {
		keyring, keys := newTestKeyring(t)

		moved, err := keyring.createWrapped(memberUserID)
		require.NoError(t, err)
		moved.ID = testKID
		moved.UserID = callerUserID

		keys.On("GetLiveKeys", mock.Anything, []string{callerUserID}).Return([]db.AuditPIIKey{*moved}, nil).Once()

		_, err = keyring.LiveKeys(ctx, []string{callerUserID})
		assert.ErrorContains(t, err, "audit PII key "+testKID+": failed to decrypt")
	})
}

func TestPIIKeyringKeyByID(t *testing.T) {
	ctx := context.Background()
	keyring, keys := newTestKeyring(t)

	t.Run("returns a live key", func(t *testing.T) {
		live, err := keyring.createWrapped(callerUserID)
		require.NoError(t, err)
		live.ID = testKID
		keys.On("GetKeyByID", mock.Anything, testKID).Return(live, nil).Once()

		key, err := keyring.KeyByID(ctx, testKID)
		require.NoError(t, err)
		require.NotNil(t, key)
		assert.Equal(t, testKID, key.kid)
	})

	t.Run("is nil for a destroyed key, so its envelopes can't be decrypted", func(t *testing.T) {
		destroyed := &db.AuditPIIKey{ID: otherKID, UserID: memberUserID, IntermediateDataKeyID: testIntermediateDataKeyID}
		keys.On("GetKeyByID", mock.Anything, otherKID).Return(destroyed, nil).Once()

		key, err := keyring.KeyByID(ctx, otherKID)
		require.NoError(t, err)
		assert.Nil(t, key)
	})

	t.Run("is nil for a key that doesn't exist", func(t *testing.T) {
		keys.On("GetKeyByID", mock.Anything, otherKID).Return(nil, nil).Once()

		key, err := keyring.KeyByID(ctx, otherKID)
		require.NoError(t, err)
		assert.Nil(t, key)
	})
}

// createWrapped returns a data key row for userID encrypted under the keyring's intermediate data key, as CreateKey
// would store it, without its key ID.
func (k *PIIKeyring) createWrapped(userID string) (*db.AuditPIIKey, error) {
	var stored *db.AuditPIIKey
	keys := &capturingKeys{onCreate: func(key *db.AuditPIIKey) { stored = key }}
	saved := k.dbClient
	k.dbClient = &db.Client{AuditPIIKeys: keys}
	defer func() { k.dbClient = saved }()

	intermediate, err := k.intermediate.Active()
	if err != nil {
		return nil, err
	}
	if _, err = k.createKey(context.Background(), intermediate, userID); err != nil {
		return nil, err
	}
	return stored, nil
}

// capturingKeys records the key CreateKey is given and returns it.
type capturingKeys struct {
	db.AuditPIIKeys
	onCreate func(key *db.AuditPIIKey)
}

func (c *capturingKeys) CreateKey(_ context.Context, key *db.AuditPIIKey) (*db.AuditPIIKey, error) {
	c.onCreate(key)
	created := *key
	return &created, nil
}
