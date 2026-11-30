//go:build integration

package db

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
)

func TestIntermediateDataKeys(t *testing.T) {
	ctx := t.Context()
	testClient := newTestClient(ctx, t)
	defer testClient.close(ctx)

	keys := testClient.client.IntermediateDataKeys
	const otherUsage IntermediateDataKeyUsage = "other"

	active, err := keys.GetActiveIntermediateDataKey(ctx, IntermediateDataKeyUsageAuditPII)
	require.NoError(t, err)
	assert.Nil(t, active, "none until the first startup creates one")

	created, err := keys.CreateIntermediateDataKey(ctx, &IntermediateDataKey{KeyUsage: IntermediateDataKeyUsageAuditPII, WrappedKey: []byte("wrapped-1")})
	require.NoError(t, err)
	require.NotNil(t, created)
	assert.Equal(t, IntermediateDataKeyUsageAuditPII, created.KeyUsage)
	assert.Equal(t, []byte("wrapped-1"), created.WrappedKey)

	// A second instance that raced the first inserts nothing.
	again, err := keys.CreateIntermediateDataKey(ctx, &IntermediateDataKey{KeyUsage: IntermediateDataKeyUsageAuditPII, WrappedKey: []byte("wrapped-2")})
	assert.Equal(t, errors.EConflict, errors.ErrorCode(err), err)
	assert.Nil(t, again)

	// Another usage gets its own active key.
	other, err := keys.CreateIntermediateDataKey(ctx, &IntermediateDataKey{KeyUsage: otherUsage, WrappedKey: []byte("other-1")})
	require.NoError(t, err)
	require.NotNil(t, other)
	assert.NotEqual(t, created.ID, other.ID)

	active, err = keys.GetActiveIntermediateDataKey(ctx, IntermediateDataKeyUsageAuditPII)
	require.NoError(t, err)
	require.NotNil(t, active)
	assert.Equal(t, created.ID, active.ID)
	assert.Equal(t, []byte("wrapped-1"), active.WrappedKey)
	assert.Equal(t, "", active.PluginType, "stored by the none plugin")

	active, err = keys.GetActiveIntermediateDataKey(ctx, otherUsage)
	require.NoError(t, err)
	require.NotNil(t, active)
	assert.Equal(t, other.ID, active.ID)

	// Moving the key from the none plugin to a configured one replaces its wrapped key and plugin type.
	moved, err := keys.RewrapIntermediateDataKey(ctx, &IntermediateDataKey{ID: created.ID, WrappedKey: []byte("kms-1"), PluginType: "awskms"}, "")
	require.NoError(t, err)
	require.NotNil(t, moved)
	assert.Equal(t, []byte("kms-1"), moved.WrappedKey)
	assert.Equal(t, "awskms", moved.PluginType)

	// An instance that raced to move it too changes nothing.
	raced, err := keys.RewrapIntermediateDataKey(ctx, &IntermediateDataKey{ID: created.ID, WrappedKey: []byte("kms-2"), PluginType: "awskms"}, "")
	require.NoError(t, err)
	assert.Nil(t, raced)

	active, err = keys.GetActiveIntermediateDataKey(ctx, IntermediateDataKeyUsageAuditPII)
	require.NoError(t, err)
	assert.Equal(t, []byte("kms-1"), active.WrappedKey)
	assert.Equal(t, "awskms", active.PluginType)

	// The other usage's key isn't touched.
	active, err = keys.GetActiveIntermediateDataKey(ctx, otherUsage)
	require.NoError(t, err)
	assert.Equal(t, []byte("other-1"), active.WrappedKey)
	assert.Equal(t, "", active.PluginType)
}
