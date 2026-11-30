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
)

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
	if err := l.cleanupFailedKeys(ctx); err != nil {
		return nil, err
	}

	keys, err := l.dbClient.AsymSigningKeys.GetAsymSigningKeys(ctx, &db.GetAsymSigningKeysInput{
		Filter: l.filter(models.AsymSigningKeyStatusCreating, models.AsymSigningKeyStatusActive),
	})
	if err != nil {
		return nil, fmt.Errorf("failed to query for existing %ss: %w", l.description, err)
	}

	var activeKey *models.AsymSigningKey
	if len(keys.AsymSigningKeys) == 0 {
		// There are no creating or active keys so we will create a new one
		activeKey, err = l.createKey(ctx)
		if err != nil {
			return nil, err
		}
	} else {
		for i := range keys.AsymSigningKeys {
			if keys.AsymSigningKeys[i].Status == models.AsymSigningKeyStatusActive {
				activeKey = &keys.AsymSigningKeys[i]
				break
			}
		}
		if activeKey == nil {
			activeKey, err = l.waitForActiveKey(ctx)
			if err != nil {
				return nil, err
			}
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

	l.logger.WithContextFields(ctx).Infof("rotated %s %q; new key %q", l.description, activeKey.Metadata.ID, newKey.Metadata.ID)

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
		return fmt.Errorf("failed to query for decommissioning %ss: %v", l.description, err)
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

		now := time.Now().UTC()
		key.Status = models.AsymSigningKeyStatusDecommissioned
		key.DecommissionedAt = &now
		// The memory plugin keeps the private key in the plugin data; clearing it is that plugin's deletion.
		key.PluginData = nil

		if _, err := l.dbClient.AsymSigningKeys.UpdateAsymSigningKey(ctx, &key); err != nil {
			l.logger.Errorf("failed to mark %s %q decommissioned: %v", l.description, key.Metadata.ID, err)
			continue
		}

		l.logger.Infof("retired %s %q", l.description, key.Metadata.ID)
	}

	return nil
}

// checkForExpiredKey rotates the active key once it has been active for longer than the rotation period.
func (l *keyLifecycle) checkForExpiredKey(ctx context.Context) error {
	activeKey, err := l.getActiveKey(ctx)
	if err != nil {
		return fmt.Errorf("failed to get active %s: %v", l.description, err)
	}

	activatedAt := activeKey.ActivatedAt
	if activatedAt == nil {
		activatedAt = activeKey.Metadata.CreationTimestamp
	}

	if activatedAt != nil && time.Since(*activatedAt) > l.rotationPeriod {
		if _, err := l.rotateKey(ctx, activeKey); err != nil {
			if errors.ErrorCode(err) != errors.EOptimisticLock {
				l.logger.Errorf("failed to rotate expired %s %q: %v", l.description, activeKey.Metadata.ID, err)
			}
			return nil
		}
		l.logger.Infof("successfully rotated %s", l.description)
	}

	return nil
}

// rotateKey moves the expired key to decommissioning and creates a new active key, in one transaction, and
// returns the new key.
func (l *keyLifecycle) rotateKey(ctx context.Context, expiredKey *models.AsymSigningKey) (*models.AsymSigningKey, error) {
	txContext, err := l.dbClient.Transactions.BeginTx(ctx)
	if err != nil {
		return nil, err
	}

	defer func() {
		if txErr := l.dbClient.Transactions.RollbackTx(txContext); txErr != nil {
			l.logger.WithContextFields(ctx).Errorf("failed to rollback tx for rotateKey: %v", txErr)
		}
	}()

	now := time.Now().UTC()
	expiredKey.Status = models.AsymSigningKeyStatusDecommissioning
	expiredKey.DecommissioningAt = &now
	updatedKey, err := l.dbClient.AsymSigningKeys.UpdateAsymSigningKey(txContext, expiredKey)
	if err != nil {
		return nil, fmt.Errorf("failed to mark %s as decommissioning %q: %w", l.description, expiredKey.Metadata.ID, err)
	}

	// No waiting on another instance's creation here: a unique violation has already aborted the transaction,
	// so it fails the rotation with EOptimisticLock, which releases the old key's row lock.
	newKey, err := l.insertKey(txContext)
	if err != nil {
		return nil, fmt.Errorf("failed to create new %s: %w", l.description, err)
	}

	if l.onDecommissioning != nil {
		if err := l.onDecommissioning(txContext, updatedKey); err != nil {
			return nil, err
		}
	}

	if err := l.dbClient.Transactions.CommitTx(txContext); err != nil {
		return nil, fmt.Errorf("failed to commit transaction for key rotation: %w", err)
	}

	return newKey, nil
}

// cleanupFailedKeys deletes rows stuck in creating past the creation timeout. They never signed anything.
func (l *keyLifecycle) cleanupFailedKeys(ctx context.Context) error {
	keys, err := l.dbClient.AsymSigningKeys.GetAsymSigningKeys(ctx, &db.GetAsymSigningKeysInput{
		Filter: l.filter(models.AsymSigningKeyStatusCreating),
	})
	if err != nil {
		return fmt.Errorf("failed to query for existing %ss: %w", l.description, err)
	}

	for i := range keys.AsymSigningKeys {
		key := keys.AsymSigningKeys[i]
		// Check if created time is older than creation timeout
		if time.Since(*key.Metadata.CreationTimestamp) > keyCreationTimeout {
			l.logger.Infof("cleaning up failed %s: %s", l.description, key.Metadata.ID)
			if err := l.dbClient.AsymSigningKeys.DeleteAsymSigningKey(ctx, &key); err != nil {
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
			keys, err := l.dbClient.AsymSigningKeys.GetAsymSigningKeys(ctx, &db.GetAsymSigningKeysInput{
				Filter: l.filter(models.AsymSigningKeyStatusActive),
				PaginationOptions: &pagination.Options{
					First: ptr.Int32(1), // Only one key per usage can be active at a time
				},
			})
			if err != nil {
				return nil, fmt.Errorf("failed to query for existing %ss: %w", l.description, err)
			}
			if len(keys.AsymSigningKeys) > 0 {
				return &keys.AsymSigningKeys[0], nil
			}
		case <-timeoutCh:
			return nil, fmt.Errorf("timed out waiting for active %s", l.description)
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// createKey creates and activates a key outside a transaction, as at startup. If another instance is already
// creating one, it waits for that key to become active instead.
func (l *keyLifecycle) createKey(ctx context.Context) (*models.AsymSigningKey, error) {
	key, err := l.insertKey(ctx)
	if err != nil && errors.ErrorCode(err) == errors.EOptimisticLock {
		l.logger.Infof("%s already being created by another instance", l.description)
		return l.waitForActiveKey(ctx)
	}
	return key, err
}

// insertKey inserts a creating row, creates the key in the plugin, and activates it. It fails with
// EOptimisticLock when another instance already has a creating or active row of the usage.
func (l *keyLifecycle) insertKey(ctx context.Context) (*models.AsymSigningKey, error) {
	l.logger.Infof("creating new %s using plugin %q", l.description, l.pluginType)

	key, err := l.dbClient.AsymSigningKeys.CreateAsymSigningKey(ctx, &models.AsymSigningKey{
		Status:     models.AsymSigningKeyStatusCreating,
		PluginType: l.pluginType,
		KeyUsage:   l.usage,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create %s: %w", l.description, err)
	}

	if err = l.create(ctx, key); err != nil {
		// Delete the key if we fail to create it in the plugin
		if delErr := l.dbClient.AsymSigningKeys.DeleteAsymSigningKey(ctx, key); delErr != nil {
			return nil, fmt.Errorf("failed to create %s using plugin %q: %v, failed to delete key: %v", l.description, l.pluginType, err, delErr)
		}
		return nil, fmt.Errorf("failed to create %s using plugin %q: %w", l.description, l.pluginType, err)
	}

	now := time.Now().UTC()
	key.Status = models.AsymSigningKeyStatusActive
	key.ActivatedAt = &now

	key, err = l.dbClient.AsymSigningKeys.UpdateAsymSigningKey(ctx, key)
	if err != nil {
		return nil, fmt.Errorf("failed to update %s in db: %w", l.description, err)
	}

	l.logger.Infof("created new %s %q", l.description, key.Metadata.ID)

	return key, nil
}

// getActiveKey returns the usage's active key.
func (l *keyLifecycle) getActiveKey(ctx context.Context) (*models.AsymSigningKey, error) {
	keys, err := l.dbClient.AsymSigningKeys.GetAsymSigningKeys(ctx, &db.GetAsymSigningKeysInput{
		Filter: l.filter(models.AsymSigningKeyStatusActive),
		PaginationOptions: &pagination.Options{
			First: ptr.Int32(1), // Only one key per usage can be active at a time
		},
	})
	if err != nil {
		return nil, fmt.Errorf("failed to query for existing %ss: %w", l.description, err)
	}

	if len(keys.AsymSigningKeys) == 0 {
		return nil, fmt.Errorf("no active %s found", l.description)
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
