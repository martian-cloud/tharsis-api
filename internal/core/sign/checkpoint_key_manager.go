package sign

//go:generate go tool mockery --name CheckpointKeyManager --inpackage --case underscore

import (
	"context"
	"crypto/ed25519"
	"fmt"
	"sync"
	"time"

	"golang.org/x/mod/sumdb/note"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/events"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/audittlog"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/signingkey"
)

// CheckpointKeyManager holds the Ed25519 keys that sign audit log checkpoints. They share asym_signing_keys and
// its lifecycle with the JWT signing keys, under the audit_checkpoint usage. Checkpoint keys are only rotated on
// request (RotateKey). Only the active key signs, so a rotation switches signers at once; every key that ever
// signed stays listed, so old checkpoints stay verifiable.
type CheckpointKeyManager interface {
	// Signer returns a signed-note signer for the active checkpoint key. ctx is used for its signing calls.
	Signer(ctx context.Context) (note.Signer, error)
	// Verifiers returns a verifier for every checkpoint key that has been active, retired ones included.
	Verifiers(ctx context.Context) (note.Verifiers, error)
	// PublishedKeys returns every checkpoint key that has ever been able to sign, oldest first, as the keys
	// endpoint publishes them. The list is cached until any instance changes a key, and is reloaded on every
	// hourly background pass should that change's database event be missed, as the JWT key set is.
	PublishedKeys(ctx context.Context) ([]PublishedCheckpointKey, error)
	// RotateKey replaces the active checkpoint key with a new one at once and returns the new key. The old key's
	// private key is deleted once the decommission period passes; it stays listed.
	RotateKey(ctx context.Context) (*models.AsymSigningKey, error)
}

// PublishedCheckpointKey is a checkpoint key as the keys endpoint publishes it.
type PublishedCheckpointKey struct {
	// VerifierKey is the signed-note verifier key string (name+hash+key), which note.NewVerifier parses.
	VerifierKey string `json:"verifier_key"`
	// Status is active, decommissioning or decommissioned. Verifiers accept a checkpoint signed by a key in any
	// of them: a retired key's old checkpoints stay valid.
	Status models.AsymSigningKeyStatus `json:"status"`
}

// CheckpointKeyManagerOptions configures NewCheckpointKeyManager.
type CheckpointKeyManagerOptions struct {
	// EventManager delivers asym_signing_keys events, on which the published key list is reloaded.
	EventManager *events.EventManager
	// Plugin holds the keys.
	Plugin signingkey.Provider
	// PluginType is the configured signing key provider plugin type, recorded on each key.
	PluginType string
	// RecordStatusChange records every key status change.
	RecordStatusChange KeyStatusChangeRecorder
	// DecommissionPeriod is how long a rotated-out key waits before its private key is deleted.
	DecommissionPeriod time.Duration
}

type checkpointKeyManager struct {
	lifecycle    *keyLifecycle
	provider     signingkey.Provider
	dbClient     *db.Client
	eventManager *events.EventManager
	logger       logger.Logger

	// published caches PublishedKeys for the unauthenticated keys endpoint. Verifiers isn't cached: the log
	// workers and the proof service would refuse a checkpoint signed by another instance's new key as an
	// incident if they read it before the key's event arrived.
	publishedLock sync.Mutex
	published     []PublishedCheckpointKey
	// publishedGeneration counts invalidations, so a load that started before one doesn't cache its result.
	publishedGeneration uint64
}

// NewCheckpointKeyManager makes sure an active checkpoint key exists, creating one if needed, and retires
// rotated-out keys in the background until ctx is done.
func NewCheckpointKeyManager(ctx context.Context, logger logger.Logger, dbClient *db.Client, options *CheckpointKeyManagerOptions) (CheckpointKeyManager, error) {
	manager := newCheckpointKeyManager(logger, dbClient, options)

	if _, err := manager.lifecycle.initialize(ctx); err != nil {
		return nil, fmt.Errorf("failed to initialize audit checkpoint key: %w", err)
	}

	manager.lifecycle.startBackgroundTasks(ctx)
	go manager.listenForDBEvents(ctx)

	return manager, nil
}

func newCheckpointKeyManager(logger logger.Logger, dbClient *db.Client, options *CheckpointKeyManagerOptions) *checkpointKeyManager {
	manager := &checkpointKeyManager{provider: options.Plugin, dbClient: dbClient, eventManager: options.EventManager, logger: logger}
	manager.lifecycle = &keyLifecycle{
		logger:   logger,
		plugin:   options.Plugin,
		dbClient: dbClient,
		create:   manager.createKey,
		// A key change whose database event this instance missed, as while its listener reconnects, is picked
		// up on the next pass.
		onTick:             func(context.Context) { manager.invalidatePublishedKeys() },
		recordStatusChange: options.RecordStatusChange,
		description:        "audit checkpoint key",
		usage:              models.AsymSigningKeyUsageAuditCheckpoint,
		pluginType:         options.PluginType,
		decommissionPeriod: options.DecommissionPeriod,
	}

	return manager
}

// createKey creates an Ed25519 key with the provider. The row keeps the raw public key and, as its public key
// ID, the signed-note verifier key string, which is what the keys endpoint publishes.
func (c *checkpointKeyManager) createKey(ctx context.Context, key *models.AsymSigningKey) error {
	output, err := c.provider.Create(ctx, &signingkey.CreateKeyInput{KeyID: key.Metadata.ID, KeyType: signingkey.KeyTypeEd25519})
	if err != nil {
		return err
	}

	publicKey, ok := output.PublicKey.(ed25519.PublicKey)
	if !ok {
		return fmt.Errorf("signing key provider returned a %T, expected an Ed25519 public key", output.PublicKey)
	}

	verifierKey, err := audittlog.NewVerifierKey(key.Metadata.ID, publicKey)
	if err != nil {
		return fmt.Errorf("failed to build verifier key: %w", err)
	}

	key.PublicKey = publicKey
	key.PubKeyID = verifierKey
	key.PluginData = output.KeyData

	return nil
}

func (c *checkpointKeyManager) RotateKey(ctx context.Context) (*models.AsymSigningKey, error) {
	key, err := c.lifecycle.rotate(ctx)
	if err != nil {
		return nil, err
	}

	// Other instances reload on the key's database event.
	c.invalidatePublishedKeys()

	return key, nil
}

func (c *checkpointKeyManager) Signer(ctx context.Context) (note.Signer, error) {
	key, err := c.lifecycle.getActiveKey(ctx)
	if err != nil {
		return nil, err
	}

	return newCheckpointSigner(ctx, c.provider, key)
}

func (c *checkpointKeyManager) Verifiers(ctx context.Context) (note.Verifiers, error) {
	keys, err := c.signedKeys(ctx)
	if err != nil {
		return nil, err
	}

	verifiers := make([]note.Verifier, 0, len(keys))
	for _, key := range keys {
		verifier, vErr := note.NewVerifier(key.PubKeyID)
		if vErr != nil {
			return nil, fmt.Errorf("invalid verifier key for audit checkpoint key %s: %w", key.Metadata.ID, vErr)
		}
		verifiers = append(verifiers, verifier)
	}

	return note.VerifierList(verifiers...), nil
}

func (c *checkpointKeyManager) PublishedKeys(ctx context.Context) ([]PublishedCheckpointKey, error) {
	c.publishedLock.Lock()
	if c.published != nil {
		published := append([]PublishedCheckpointKey(nil), c.published...)
		c.publishedLock.Unlock()
		return published, nil
	}
	generation := c.publishedGeneration
	c.publishedLock.Unlock()

	keys, err := c.signedKeys(ctx)
	if err != nil {
		return nil, err
	}

	published := make([]PublishedCheckpointKey, len(keys))
	for i, key := range keys {
		published[i] = PublishedCheckpointKey{VerifierKey: key.PubKeyID, Status: key.Status}
	}

	c.publishedLock.Lock()
	if c.publishedGeneration == generation {
		c.published = append([]PublishedCheckpointKey(nil), published...)
	}
	c.publishedLock.Unlock()

	return published, nil
}

// invalidatePublishedKeys drops the cached published key list, so the next PublishedKeys reloads it.
func (c *checkpointKeyManager) invalidatePublishedKeys() {
	c.publishedLock.Lock()
	defer c.publishedLock.Unlock()

	c.published = nil
	c.publishedGeneration++
}

// listenForDBEvents drops the published key list on every asym_signing_keys event, which covers rotations and
// retirements on any instance. The events of the JWT keys, which share the table, drop it too; that only costs
// a reload.
func (c *checkpointKeyManager) listenForDBEvents(ctx context.Context) {
	subscriber := c.eventManager.Subscribe([]events.Subscription{{Type: events.AsymSigningKeySubscription}})
	defer c.eventManager.Unsubscribe(subscriber)

	for {
		if _, err := subscriber.GetEvent(ctx); err != nil {
			if errors.IsContextCanceledError(err) {
				return
			}
			c.logger.Errorf("error occurred while waiting for asym signing key event: %v", err)
			continue
		}

		c.invalidatePublishedKeys()
	}
}

// signedKeys returns every checkpoint key except those still being created, which have never signed, oldest
// first.
func (c *checkpointKeyManager) signedKeys(ctx context.Context) ([]models.AsymSigningKey, error) {
	sort := db.AsymSigningKeySortableFieldCreatedAtAsc
	keys, err := c.dbClient.AsymSigningKeys.GetAsymSigningKeys(ctx, &db.GetAsymSigningKeysInput{
		Sort: &sort,
		Filter: c.lifecycle.filter(
			models.AsymSigningKeyStatusActive,
			models.AsymSigningKeyStatusDecommissioning,
			models.AsymSigningKeyStatusDecommissioned,
		),
	})
	if err != nil {
		return nil, fmt.Errorf("failed to query audit checkpoint keys: %w", err)
	}

	return keys.AsymSigningKeys, nil
}

// checkpointSigner is a note.Signer backed by a provider key. note.Signer takes no context, so it keeps the one
// it was created with.
type checkpointSigner struct {
	ctx       context.Context
	provider  signingkey.Provider
	publicKey ed25519.PublicKey
	key       signingkey.Key
	name      string
	hash      uint32
}

func newCheckpointSigner(ctx context.Context, provider signingkey.Provider, key *models.AsymSigningKey) (*checkpointSigner, error) {
	if len(key.PublicKey) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("audit checkpoint key %s has no Ed25519 public key", key.Metadata.ID)
	}

	// The key hash is unexported in sumdb/note, so it comes from a verifier built from the same name and key.
	verifier, err := note.NewVerifier(key.PubKeyID)
	if err != nil {
		return nil, fmt.Errorf("invalid verifier key for audit checkpoint key %s: %w", key.Metadata.ID, err)
	}

	name := audittlog.KeyName(key.Metadata.ID)
	if verifier.Name() != name {
		return nil, fmt.Errorf("audit checkpoint key %s has verifier key name %q, expected %q", key.Metadata.ID, verifier.Name(), name)
	}

	return &checkpointSigner{
		ctx:       ctx,
		provider:  provider,
		publicKey: ed25519.PublicKey(key.PublicKey),
		key:       providerKey(key),
		name:      name,
		hash:      verifier.KeyHash(),
	}, nil
}

func (s *checkpointSigner) Name() string    { return s.name }
func (s *checkpointSigner) KeyHash() uint32 { return s.hash }

// Sign signs msg with the provider and checks the signature against the key's public key before returning it, so a
// wrong key or signature format never reaches the archive.
func (s *checkpointSigner) Sign(msg []byte) ([]byte, error) {
	signature, err := s.provider.SignMessage(s.ctx, s.key, signingkey.AlgorithmEdDSA, msg)
	if err != nil {
		return nil, err
	}

	if !ed25519.Verify(s.publicKey, msg, signature) {
		return nil, fmt.Errorf("signature from audit checkpoint key %s doesn't verify against its public key", s.key.ID)
	}

	return signature, nil
}
