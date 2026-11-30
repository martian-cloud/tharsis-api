// Package intermediatedatakey loads the intermediate data keys that encrypt a feature's data keys. Each key usage
// has its own intermediate data key, encrypted by the secret manager plugin (KMS in production) and decrypted once
// per process, so the feature wraps and unwraps its data keys locally, with no KMS call per key.
package intermediatedatakey

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"sync"
	"time"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/plugin/secret"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
)

const (
	// keySize is the size of an intermediate data key: AES-256.
	keySize = 32
	// wrappedVersion is the first byte of every wrapped data key, naming its format: AES-256-GCM under the
	// intermediate data key, as version || nonce || ciphertext || tag. A new format gets a new version, so rows of
	// either format can be told apart without a schema change.
	wrappedVersion byte = 0x01
	// noSecretManagerPlugin is the plugin type of the none secret manager, which stores values unencrypted.
	noSecretManagerPlugin = ""
)

// Bounds on how long the keyring waits between attempts to load its key.
const (
	retryMinDelay = 5 * time.Second
	retryMaxDelay = 5 * time.Minute
)

// Keyring holds one usage's decrypted intermediate data key. It is created once per process, at startup.
//
// The key is loaded in the background, by Start, rather than at startup: the secret manager plugin can be briefly
// unavailable, or a key may need moving to a newly configured plugin, and neither should stop the API. Until it
// loads, Active fails as unavailable.
type Keyring struct {
	dbClient   *db.Client
	secrets    secret.Manager
	pluginType string
	usage      db.IntermediateDataKeyUsage

	// loadMu serializes loads, so that concurrent ones don't each call the secret manager plugin.
	loadMu sync.Mutex

	// mu guards active and loadErr.
	mu sync.RWMutex
	// active is the decrypted key, nil until it loads.
	active *Key
	// loadErr is why the last load failed.
	loadErr error
}

// NewKeyring returns a keyring for usage's key, encrypted by the secret manager plugin of type pluginType, the
// configured one. It does no I/O: Start or Load loads the key.
func NewKeyring(dbClient *db.Client, secrets secret.Manager, pluginType string, usage db.IntermediateDataKeyUsage) *Keyring {
	return &Keyring{dbClient: dbClient, secrets: secrets, pluginType: pluginType, usage: usage}
}

// Start loads the key in the background, retrying with backoff until it loads or ctx is done.
func (k *Keyring) Start(ctx context.Context, logger logger.Logger) {
	go func() {
		delay := retryMinDelay
		for {
			err := k.Load(ctx)
			if err == nil {
				logger.Infof("Loaded the %s intermediate data key", k.usage)
				return
			}
			if ctx.Err() != nil {
				return
			}

			logger.Errorf("Failed to load the %s intermediate data key, retrying in %s: %v", k.usage, delay, err)

			select {
			case <-ctx.Done():
				return
			case <-time.After(delay):
			}
			delay = min(delay*2, retryMaxDelay)
		}
	}()
}

// Load loads the usage's active key, creating it on first startup, and decrypts it with the secret manager plugin.
// It does nothing once the key is loaded. Instances that start together may each create one; the database keeps
// exactly one active key per usage, and every instance uses it.
//
// ctx must not carry a transaction: the key it creates or moves to the configured plugin must outlive any one
// transaction, since every data key it wraps names it.
func (k *Keyring) Load(ctx context.Context) error {
	k.loadMu.Lock()
	defer k.loadMu.Unlock()

	if _, err := k.Active(); err == nil {
		return nil
	}

	key, err := k.load(ctx)

	k.mu.Lock()
	defer k.mu.Unlock()
	k.active, k.loadErr = key, err
	return err
}

// Active returns the loaded key, or an unavailable error saying why it hasn't loaded.
func (k *Keyring) Active() (*Key, error) {
	k.mu.RLock()
	defer k.mu.RUnlock()

	if k.active != nil {
		return k.active, nil
	}
	if k.loadErr != nil {
		return nil, errors.Wrap(k.loadErr, "%s intermediate data key isn't loaded", k.usage, errors.WithErrorCode(errors.EServiceUnavailable))
	}
	return nil, errors.New("%s intermediate data key isn't loaded yet", k.usage, errors.WithErrorCode(errors.EServiceUnavailable))
}

// secretName names the key to the secret manager plugin. It's also the purpose the plugin binds to the ciphertext
// (the KMS encryption context), so one usage's key can't be decrypted as another's, nor as a namespace variable of
// the same name.
func (k *Keyring) secretName() string {
	return string(k.usage) + "_intermediate_data_key"
}

func (k *Keyring) load(ctx context.Context) (*Key, error) {
	stored, err := k.dbClient.IntermediateDataKeys.GetActiveIntermediateDataKey(ctx, k.usage)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get %s intermediate data key", k.usage)
	}

	if stored == nil {
		if stored, err = k.create(ctx); err != nil {
			return nil, err
		}
	}

	raw, err := k.decrypt(ctx, stored)
	if err != nil {
		return nil, err
	}

	aead, err := newAESGCM(raw)
	if err != nil {
		return nil, err
	}

	return &Key{aead: aead, id: stored.ID}, nil
}

// decrypt decrypts the key with the plugin that encrypted it. A key stored by the none plugin, which stores it
// unencrypted, is first encrypted by the configured plugin, so that switching from none to a plugin such as awskms
// keeps every data key readable. A key encrypted by any other plugin than the configured one can't be read: that
// plugin must be configured again.
func (k *Keyring) decrypt(ctx context.Context, stored *db.IntermediateDataKey) ([]byte, error) {
	if stored.PluginType == k.pluginType {
		encoded, err := k.secrets.Get(ctx, k.secretName(), stored.WrappedKey, secret.WithPurpose(k.secretName()))
		if err != nil {
			return nil, errors.Wrap(err, "failed to decrypt %s intermediate data key", k.usage)
		}
		return k.decode(stored.ID, encoded)
	}

	if stored.PluginType != noSecretManagerPlugin {
		return nil, errors.New("%s intermediate data key %s is encrypted by the %s secret manager plugin, but %s is configured",
			k.usage, stored.ID, pluginTypeName(stored.PluginType), pluginTypeName(k.pluginType))
	}

	raw, err := k.decode(stored.ID, string(stored.WrappedKey))
	if err != nil {
		return nil, err
	}

	wrapped, err := k.secrets.Create(ctx, k.secretName(), string(stored.WrappedKey), secret.WithPurpose(k.secretName()))
	if err != nil {
		return nil, errors.Wrap(err, "failed to encrypt %s intermediate data key with the %s secret manager plugin", k.usage, pluginTypeName(k.pluginType))
	}

	// When another instance moved the key first, nothing changes; the key itself is the same either way.
	if _, err = k.dbClient.IntermediateDataKeys.RewrapIntermediateDataKey(ctx, &db.IntermediateDataKey{
		ID:         stored.ID,
		KeyUsage:   k.usage,
		WrappedKey: wrapped,
		PluginType: k.pluginType,
	}, noSecretManagerPlugin); err != nil {
		return nil, errors.Wrap(err, "failed to store %s intermediate data key encrypted by the %s secret manager plugin", k.usage, pluginTypeName(k.pluginType))
	}

	return raw, nil
}

// create generates the key and stores it encrypted by the configured secret manager plugin. When another instance
// stored one first, it returns that one instead.
func (k *Keyring) create(ctx context.Context) (*db.IntermediateDataKey, error) {
	raw := make([]byte, keySize)
	if _, err := rand.Read(raw); err != nil {
		return nil, errors.Wrap(err, "failed to generate %s intermediate data key", k.usage)
	}

	// The secret manager plugin takes string values.
	wrapped, err := k.secrets.Create(ctx, k.secretName(), base64.StdEncoding.EncodeToString(raw), secret.WithPurpose(k.secretName()))
	if err != nil {
		return nil, errors.Wrap(err, "failed to encrypt %s intermediate data key", k.usage)
	}

	stored, err := k.dbClient.IntermediateDataKeys.CreateIntermediateDataKey(ctx, &db.IntermediateDataKey{
		KeyUsage:   k.usage,
		WrappedKey: wrapped,
		PluginType: k.pluginType,
	})
	if err == nil {
		return stored, nil
	}
	if errors.ErrorCode(err) != errors.EConflict {
		return nil, errors.Wrap(err, "failed to create %s intermediate data key", k.usage)
	}

	// Another instance created the key first.
	stored, err = k.dbClient.IntermediateDataKeys.GetActiveIntermediateDataKey(ctx, k.usage)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get %s intermediate data key", k.usage)
	}
	if stored == nil {
		return nil, errors.New("%s intermediate data key disappeared after it was created", k.usage)
	}

	return stored, nil
}

// decode decodes a decrypted key, which the secret manager plugin holds as base64.
func (k *Keyring) decode(id string, encoded string) ([]byte, error) {
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(raw) != keySize {
		return nil, errors.New("%s intermediate data key %s is malformed", k.usage, id)
	}
	return raw, nil
}

// pluginTypeName names a secret manager plugin type for a message.
func pluginTypeName(pluginType string) string {
	if pluginType == noSecretManagerPlugin {
		return "none"
	}
	return pluginType
}

// Key is a decrypted intermediate data key, which wraps and unwraps its usage's data keys.
type Key struct {
	aead cipher.AEAD
	id   string
}

// ID is the key's ID, which every data key it wraps records.
func (k *Key) ID() string {
	return k.id
}

// Wrap encrypts a data key as version || nonce || ciphertext || tag. The ciphertext is bound to aad, which names
// what the data key belongs to, and to this key's ID, so a wrapped key moved to another owner doesn't unwrap.
func (k *Key) Wrap(dataKey []byte, aad []byte) ([]byte, error) {
	header := make([]byte, 1+k.aead.NonceSize())
	header[0] = wrappedVersion
	if _, err := rand.Read(header[1:]); err != nil {
		return nil, errors.Wrap(err, "failed to generate nonce")
	}

	return k.aead.Seal(header, header[1:], dataKey, wrapAAD(wrappedVersion, aad, k.id)), nil
}

// Unwrap decrypts a data key that intermediateDataKeyID wrapped with Wrap and the same aad.
func (k *Key) Unwrap(intermediateDataKeyID string, wrapped []byte, aad []byte) ([]byte, error) {
	if intermediateDataKeyID != k.id {
		// Only after a rotation, which isn't supported yet.
		return nil, errors.New("wrapped under intermediate data key %s, not the active one", intermediateDataKeyID)
	}

	nonceSize := k.aead.NonceSize()
	if len(wrapped) < 1+nonceSize {
		return nil, errors.New("wrapped key is malformed")
	}
	if version := wrapped[0]; version != wrappedVersion {
		return nil, errors.New("wrapped key has unsupported format version %d", version)
	}

	nonce, ciphertext := wrapped[1:1+nonceSize], wrapped[1+nonceSize:]
	dataKey, err := k.aead.Open(nil, nonce, ciphertext, wrapAAD(wrappedVersion, aad, intermediateDataKeyID))
	if err != nil {
		return nil, errors.New("failed to decrypt wrapped key")
	}

	return dataKey, nil
}

// wrapAAD is the additional data a data key is wrapped with. The version is authenticated, so a row's version byte
// can't be changed without failing decryption.
func wrapAAD(version byte, aad []byte, intermediateDataKeyID string) []byte {
	out := append([]byte{version}, aad...)
	return append(out, "\x00"+intermediateDataKeyID...)
}

func newAESGCM(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("failed to create AES cipher: %w", err)
	}
	return cipher.NewGCM(block)
}
