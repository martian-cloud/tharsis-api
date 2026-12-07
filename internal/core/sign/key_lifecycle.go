package sign

import (
	"context"
	"fmt"
	"time"

	"github.com/aws/smithy-go/ptr"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/pagination"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/signingkey"
)

const (
	// expiredKeyCheckPeriod is how often to check for expired keys that need to be commissioned
	expiredKeyCheckPeriod = time.Hour
	// keyCreationTimeout is the duration to wait before considering a key creation failed and cleaning it up
	keyCreationTimeout = 1 * time.Minute
	// abandonedKeyCreationAge is how old a creating key must be before the background pass deletes it. Another
	// instance can be partway through creating a key while the pass runs, and a plugin call such as a KMS create
	// can outlast keyCreationTimeout, so the pass waits far longer than any creation takes.
	abandonedKeyCreationAge = expiredKeyCheckPeriod
)

// KeyStatusChangeRecorder records a key's move from previous to its status, in the transaction on ctx that makes
// the move; previous is empty for a new key. An error fails the move.
type KeyStatusChangeRecorder func(ctx context.Context, key *models.AsymSigningKey, previous models.AsymSigningKeyStatus) error

// keyLifecycle manages the asym_signing_keys rows of one key usage: it keeps one active key, rotates it, and
// retires keys once their decommission period passes. A key moves creating → active → decommissioning →
// decommissioned. Retiring a key deletes its private key through the plugin but keeps its row and public key
// forever, so everything it signed stays verifiable.
type keyLifecycle struct {
	logger logger.Logger
	// plugin holds the keys; only Delete is used here.
	plugin   signingkey.Provider
	dbClient *db.Client
	// create creates the key in the plugin and sets its PublicKey, PubKeyID and PluginData.
	create func(ctx context.Context, key *models.AsymSigningKey) error
	// onDecommissioning, when set, runs in the rotation transaction for the key that stops being active.
	onDecommissioning func(ctx context.Context, key *models.AsymSigningKey) error
	// onTick, when set, runs at the end of each background pass.
	onTick func(ctx context.Context)
	// recordStatusChange, when set, records every status change in its transaction.
	recordStatusChange KeyStatusChangeRecorder
	// description names the keys in log messages, for example "signing key".
	description string
	usage       models.AsymSigningKeyUsage
	pluginType  string
	// rotationPeriod is how long a key stays active before the background pass rotates it; zero means keys are
	// only rotated on request (rotate).
	rotationPeriod     time.Duration
	decommissionPeriod time.Duration
}

// filter returns a key filter for this usage and the given statuses.
func (l *keyLifecycle) filter(statuses ...models.AsymSigningKeyStatus) *db.AsymSigningKeyFilter {
	usage := l.usage
	return &db.AsymSigningKeyFilter{KeyUsage: &usage, Status: statuses}
}

// initialize cleans up failed creations and makes sure an active key exists, creating one or waiting for another
// instance's creation to finish, and returns it.
func (l *keyLifecycle) initialize(ctx context.Context) (*models.AsymSigningKey, error) {
	if err := l.cleanupFailedKeys(ctx, keyCreationTimeout); err != nil {
		return nil, err
	}

	activeKey, err := l.findActiveKey(ctx)
	if err != nil {
		return nil, err
	}
	if activeKey == nil {
		if activeKey, err = l.createKey(ctx); err != nil {
			return nil, err
		}
	}

	if activeKey.PluginType != l.pluginType {
		return nil, fmt.Errorf("the existing %s is of type %s, but the configured JWS provider is of type %s",
			l.description, activeKey.PluginType, l.pluginType)
	}

	l.logger.Infof("using %q %s %q", l.pluginType, l.description, activeKey.Metadata.ID)

	return activeKey, nil
}

// startBackgroundTasks runs a background pass hourly, until ctx is done.
func (l *keyLifecycle) startBackgroundTasks(ctx context.Context) {
	go func() {
		for {
			select {
			case <-time.After(expiredKeyCheckPeriod):
				l.backgroundPass(ctx)
			case <-ctx.Done():
				return
			}
		}
	}()
}

// backgroundPass retires decommissioning keys whose decommission period has passed and, when a rotation period
// is set, rotates the active key once it is older than the period. Retirement runs whether or not automatic
// rotation is on, so keys rotated on request are retired too.
func (l *keyLifecycle) backgroundPass(ctx context.Context) {
	// A creating row an instance left mid-rotation would otherwise block rotations until a restart.
	if err := l.cleanupFailedKeys(ctx, abandonedKeyCreationAge); err != nil {
		l.logger.Errorf("failed to clean up failed %ss: %v", l.description, err)
	}

	if err := l.retireDecommissioningKeys(ctx); err != nil {
		l.logger.Errorf("failed to retire decommissioning %s: %v", l.description, err)
	}

	if l.rotationPeriod > 0 {
		if err := l.checkForExpiredKey(ctx); err != nil {
			l.logger.Errorf("failed to check for expired %s: %v", l.description, err)
		}
	}

	if l.onTick != nil {
		l.onTick(ctx)
	}
}

// rotate replaces the active key with a new one at once and returns the new key. The old key moves to
// decommissioning and is retired once the decommission period passes. A rotation that races another one fails
// with EConflict.
func (l *keyLifecycle) rotate(ctx context.Context) (*models.AsymSigningKey, error) {
	activeKey, err := l.getActiveKey(ctx)
	if err != nil {
		return nil, err
	}

	newKey, err := l.rotateKey(ctx, activeKey)
	if err != nil {
		if errors.ErrorCode(err) == errors.EOptimisticLock {
			return nil, errors.New("the %s is already being rotated", l.description, errors.WithErrorCode(errors.EConflict))
		}
		return nil, err
	}

	return newKey, nil
}

// retireDecommissioningKeys retires every decommissioning key whose decommission period has passed: it deletes
// the private key through the plugin, then marks the row decommissioned and clears its plugin data. The row and
// its public key are kept. Plugin deletion runs first and is idempotent, so a failed update is retried on the
// next pass without leaving a decommissioned key whose private key still exists.
func (l *keyLifecycle) retireDecommissioningKeys(ctx context.Context) error {
	keys, err := l.dbClient.AsymSigningKeys.GetAsymSigningKeys(ctx, &db.GetAsymSigningKeysInput{
		Filter: l.filter(models.AsymSigningKeyStatusDecommissioning),
	})
	if err != nil {
		return fmt.Errorf("failed to query for decommissioning %ss: %w", l.description, err)
	}

	for i := range keys.AsymSigningKeys {
		key := keys.AsymSigningKeys[i]
		if time.Since(decommissioningStartedAt(&key)) <= l.decommissionPeriod {
			continue
		}

		l.logger.Infof("retiring decommissioned %s: %q", l.description, key.Metadata.ID)

		if err := l.plugin.Delete(ctx, providerKey(&key)); err != nil {
			l.logger.Errorf("failed to delete private key of %s %q using plugin %q: %v", l.description, key.Metadata.ID, l.pluginType, err)
			continue
		}

		previousStatus := key.Status
		now := time.Now().UTC()
		key.Status = models.AsymSigningKeyStatusDecommissioned
		key.DecommissionedAt = &now
		// The memory plugin keeps the private key in the plugin data; clearing it is that plugin's deletion.
		key.PluginData = nil

		if err := l.inTransaction(ctx, func(txContext context.Context) error {
			updatedKey, err := l.dbClient.AsymSigningKeys.UpdateAsymSigningKey(txContext, &key)
			if err != nil {
				return err
			}
			return l.statusChanged(txContext, updatedKey, previousStatus)
		}); err != nil {
			l.logger.Errorf("failed to mark %s %q decommissioned: %v", l.description, key.Metadata.ID, err)
			continue
		}
	}

	return nil
}

// checkForExpiredKey rotates the active key once it has been active for longer than the rotation period.
func (l *keyLifecycle) checkForExpiredKey(ctx context.Context) error {
	activeKey, err := l.getActiveKey(ctx)
	if err != nil {
		return fmt.Errorf("failed to get active %s: %w", l.description, err)
	}

	activatedAt := activeKey.ActivatedAt
	if activatedAt == nil {
		activatedAt = activeKey.Metadata.CreationTimestamp
	}

	if activatedAt != nil && time.Since(*activatedAt) > l.rotationPeriod {
		// Another instance's rotation is a conflict, which needs no log.
		if _, err := l.rotateKey(ctx, activeKey); err != nil && errors.ErrorCode(err) != errors.EOptimisticLock {
			l.logger.Errorf("failed to rotate expired %s %q: %v", l.description, activeKey.Metadata.ID, err)
		}
	}

	return nil
}

// rotateKey creates a new key, then moves the expired key to decommissioning and activates the new one in one
// transaction, and returns the new key. The new key is created first, outside any transaction; a concurrent
// rotation fails with EOptimisticLock on its creating row.
func (l *keyLifecycle) rotateKey(ctx context.Context, expiredKey *models.AsymSigningKey) (*models.AsymSigningKey, error) {
	pendingKey, err := l.createPendingKey(ctx)
	if err != nil {
		return nil, err
	}

	var newKey *models.AsymSigningKey
	if err := l.inTransaction(ctx, func(txContext context.Context) error {
		now := time.Now().UTC()
		decommissioning := *expiredKey
		decommissioning.Status = models.AsymSigningKeyStatusDecommissioning
		decommissioning.DecommissioningAt = &now
		// The old key stops being active first, as only one key of the usage can be.
		updatedKey, err := l.dbClient.AsymSigningKeys.UpdateAsymSigningKey(txContext, &decommissioning)
		if err != nil {
			return fmt.Errorf("failed to mark %s as decommissioning %q: %w", l.description, expiredKey.Metadata.ID, err)
		}

		if err = l.statusChanged(txContext, updatedKey, expiredKey.Status); err != nil {
			return err
		}

		if newKey, err = l.activateKey(txContext, pendingKey); err != nil {
			return err
		}

		if l.onDecommissioning != nil {
			return l.onDecommissioning(txContext, updatedKey)
		}
		return nil
	}); err != nil {
		l.abandonPendingKey(ctx, pendingKey)
		return nil, err
	}

	return newKey, nil
}

// cleanupFailedKeys deletes rows stuck in creating for longer than olderThan. They never signed anything.
func (l *keyLifecycle) cleanupFailedKeys(ctx context.Context, olderThan time.Duration) error {
	keys, err := l.dbClient.AsymSigningKeys.GetAsymSigningKeys(ctx, &db.GetAsymSigningKeysInput{
		Filter: l.filter(models.AsymSigningKeyStatusCreating),
	})
	if err != nil {
		return fmt.Errorf("failed to query for existing %ss: %w", l.description, err)
	}

	for i := range keys.AsymSigningKeys {
		key := keys.AsymSigningKeys[i]
		if time.Since(*key.Metadata.CreationTimestamp) > olderThan {
			l.logger.Infof("cleaning up failed %s: %s", l.description, key.Metadata.ID)
			if err := l.deleteFailedKey(ctx, &key); err != nil {
				return fmt.Errorf("failed to delete stale %s %s: %w", l.description, key.Metadata.ID, err)
			}
		}
	}

	return nil
}

// waitForActiveKey waits for another instance's key creation to finish.
func (l *keyLifecycle) waitForActiveKey(ctx context.Context) (*models.AsymSigningKey, error) {
	l.logger.Infof("waiting for %s to become active", l.description)

	// Check every 10 seconds
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()

	timeoutCh := time.After(keyCreationTimeout)

	for {
		select {
		case <-ticker.C:
			key, err := l.findActiveKey(ctx)
			if err != nil {
				return nil, err
			}
			if key != nil {
				return key, nil
			}
		case <-timeoutCh:
			return nil, fmt.Errorf("timed out waiting for active %s", l.description)
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// createKey creates and activates a key when none is active, as at startup. If another instance is already
// creating one, it waits for that key to become active instead.
func (l *keyLifecycle) createKey(ctx context.Context) (*models.AsymSigningKey, error) {
	var activeKey *models.AsymSigningKey
	pendingKey, err := l.createPendingKey(ctx)
	if err == nil {
		err = l.inTransaction(ctx, func(txContext context.Context) error {
			var activateErr error
			activeKey, activateErr = l.activateKey(txContext, pendingKey)
			return activateErr
		})
	}
	if err != nil {
		if errors.ErrorCode(err) == errors.EOptimisticLock {
			l.logger.Infof("%s already being created by another instance", l.description)
			return l.waitForActiveKey(ctx)
		}
		return nil, err
	}

	return activeKey, nil
}

// createPendingKey commits a creating row with its status change event, then creates the key in the plugin
// outside any transaction, as the plugin may call a KMS. The committed row stays visible to other instances
// meanwhile, and the unique index lets only one key of the usage be creating. A failed creation is deleted as
// failed.
func (l *keyLifecycle) createPendingKey(ctx context.Context) (*models.AsymSigningKey, error) {
	l.logger.Infof("creating new %s using plugin %q", l.description, l.pluginType)

	var key *models.AsymSigningKey
	if err := l.inTransaction(ctx, func(txContext context.Context) error {
		created, err := l.dbClient.AsymSigningKeys.CreateAsymSigningKey(txContext, &models.AsymSigningKey{
			Status:     models.AsymSigningKeyStatusCreating,
			PluginType: l.pluginType,
			KeyUsage:   l.usage,
		})
		if err != nil {
			return fmt.Errorf("failed to create %s: %w", l.description, err)
		}
		key = created
		return l.statusChanged(txContext, key, "")
	}); err != nil {
		return nil, err
	}

	if err := l.create(ctx, key); err != nil {
		if delErr := l.deleteFailedKey(ctx, key); delErr != nil {
			return nil, fmt.Errorf("failed to create %s using plugin %q: %v, failed to delete key: %v", l.description, l.pluginType, err, delErr)
		}
		return nil, fmt.Errorf("failed to create %s using plugin %q: %w", l.description, l.pluginType, err)
	}

	return key, nil
}

// activateKey makes a created key active, in the transaction on ctx, and returns the active key.
func (l *keyLifecycle) activateKey(ctx context.Context, key *models.AsymSigningKey) (*models.AsymSigningKey, error) {
	now := time.Now().UTC()
	toActivate := *key
	toActivate.Status = models.AsymSigningKeyStatusActive
	toActivate.ActivatedAt = &now

	activated, err := l.dbClient.AsymSigningKeys.UpdateAsymSigningKey(ctx, &toActivate)
	if err != nil {
		return nil, fmt.Errorf("failed to update %s in db: %w", l.description, err)
	}
	if err := l.statusChanged(ctx, activated, models.AsymSigningKeyStatusCreating); err != nil {
		return nil, err
	}
	return activated, nil
}

// abandonPendingKey cleans up a created key that couldn't be activated: it deletes the plugin's key and deletes the
// row as failed. Both are best effort, since the background pass deletes a stale creating row anyway.
func (l *keyLifecycle) abandonPendingKey(ctx context.Context, key *models.AsymSigningKey) {
	if err := l.plugin.Delete(ctx, providerKey(key)); err != nil {
		l.logger.Errorf("failed to delete private key of abandoned %s %q using plugin %q: %v", l.description, key.Metadata.ID, l.pluginType, err)
	}
	if err := l.deleteFailedKey(ctx, key); err != nil {
		l.logger.Errorf("failed to delete abandoned %s %q: %v", l.description, key.Metadata.ID, err)
	}
}

// deleteFailedKey deletes a creating key whose creation failed or was abandoned, recording it as failed so the
// committed creating event isn't left unexplained.
func (l *keyLifecycle) deleteFailedKey(ctx context.Context, key *models.AsymSigningKey) error {
	return l.inTransaction(ctx, func(txContext context.Context) error {
		if err := l.dbClient.AsymSigningKeys.DeleteAsymSigningKey(txContext, key); err != nil {
			return err
		}
		failed := *key
		failed.Status = models.AsymSigningKeyStatusFailed
		return l.statusChanged(txContext, &failed, models.AsymSigningKeyStatusCreating)
	})
}

// statusChanged records the key's move from previous to its status, in the transaction on ctx.
func (l *keyLifecycle) statusChanged(ctx context.Context, key *models.AsymSigningKey, previous models.AsymSigningKeyStatus) error {
	if l.recordStatusChange == nil {
		return nil
	}
	if err := l.recordStatusChange(ctx, key, previous); err != nil {
		return fmt.Errorf("failed to record %s %q status change: %w", l.description, key.Metadata.ID, err)
	}
	return nil
}

// inTransaction runs fn in a transaction, which commits only if fn succeeds.
func (l *keyLifecycle) inTransaction(ctx context.Context, fn func(txContext context.Context) error) error {
	txContext, err := l.dbClient.Transactions.BeginTx(ctx)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}

	defer func() {
		if txErr := l.dbClient.Transactions.RollbackTx(txContext); txErr != nil {
			l.logger.WithContextFields(ctx).Errorf("failed to rollback %s transaction: %v", l.description, txErr)
		}
	}()

	if err = fn(txContext); err != nil {
		return err
	}

	if err = l.dbClient.Transactions.CommitTx(txContext); err != nil {
		return fmt.Errorf("failed to commit transaction: %w", err)
	}

	return nil
}

// getActiveKey returns the usage's active key, failing when none is active.
func (l *keyLifecycle) getActiveKey(ctx context.Context) (*models.AsymSigningKey, error) {
	key, err := l.findActiveKey(ctx)
	if err != nil {
		return nil, err
	}
	if key == nil {
		return nil, fmt.Errorf("no active %s found", l.description)
	}
	return key, nil
}

// findActiveKey returns the usage's active key, or nil when none is active.
func (l *keyLifecycle) findActiveKey(ctx context.Context) (*models.AsymSigningKey, error) {
	keys, err := l.dbClient.AsymSigningKeys.GetAsymSigningKeys(ctx, &db.GetAsymSigningKeysInput{
		Filter: l.filter(models.AsymSigningKeyStatusActive),
		PaginationOptions: &pagination.Options{
			First: ptr.Int32(1), // Only one key per usage can be active at a time
		},
	})
	if err != nil {
		return nil, fmt.Errorf("failed to query for active %ss: %w", l.description, err)
	}
	if len(keys.AsymSigningKeys) == 0 {
		return nil, nil
	}
	return &keys.AsymSigningKeys[0], nil
}

// providerKey returns the provider's reference to the key's private key.
func providerKey(key *models.AsymSigningKey) signingkey.Key {
	return signingkey.Key{ID: key.Metadata.ID, Data: key.PluginData}
}

// decommissioningStartedAt returns when the key started decommissioning. Rows decommissioned before the column
// existed fall back to their last update, which the migration backfills into the column anyway.
func decommissioningStartedAt(key *models.AsymSigningKey) time.Time {
	if key.DecommissioningAt != nil {
		return *key.DecommissioningAt
	}
	return *key.Metadata.LastUpdatedTimestamp
}
