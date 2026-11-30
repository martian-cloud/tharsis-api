//go:build integration

package db

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
)

func TestAuditPIIKeys(t *testing.T) {
	ctx := t.Context()
	testClient := newTestClient(ctx, t)
	defer testClient.close(ctx)

	keys := testClient.client.AuditPIIKeys

	intermediate, err := testClient.client.IntermediateDataKeys.CreateIntermediateDataKey(ctx,
		&IntermediateDataKey{KeyUsage: IntermediateDataKeyUsageAuditPII, WrappedKey: []byte("wrapped")})
	require.NoError(t, err)
	require.NotNil(t, intermediate)

	userA, userB := uuid.NewString(), uuid.NewString()

	live, err := keys.GetLiveKeys(ctx, []string{userA, userB})
	require.NoError(t, err)
	assert.Empty(t, live)

	keyA, err := keys.CreateKey(ctx, &AuditPIIKey{UserID: userA, IntermediateDataKeyID: intermediate.ID, WrappedDEK: []byte("dek-a")})
	require.NoError(t, err)
	require.NotNil(t, keyA)
	assert.NotEmpty(t, keyA.ID)
	assert.Equal(t, userA, keyA.UserID)
	assert.Equal(t, []byte("dek-a"), keyA.WrappedDEK)
	assert.Nil(t, keyA.DestroyedAt)

	// A worker that raced another for the user's key inserts nothing, and its sequencing transaction stays usable,
	// so it can read the winner's key.
	txContext, err := testClient.client.Transactions.BeginTx(ctx)
	require.NoError(t, err)
	raced, err := keys.CreateKey(txContext, &AuditPIIKey{UserID: userA, IntermediateDataKeyID: intermediate.ID, WrappedDEK: []byte("dek-a2")})
	assert.Equal(t, errors.EConflict, errors.ErrorCode(err), err)
	assert.Nil(t, raced)
	winner, err := keys.GetLiveKeys(txContext, []string{userA})
	require.NoError(t, err)
	require.Len(t, winner, 1)
	assert.Equal(t, keyA.ID, winner[0].ID)
	require.NoError(t, testClient.client.Transactions.RollbackTx(txContext))

	keyB, err := keys.CreateKey(ctx, &AuditPIIKey{UserID: userB, IntermediateDataKeyID: intermediate.ID, WrappedDEK: []byte("dek-b")})
	require.NoError(t, err)
	require.NotNil(t, keyB)

	live, err = keys.GetLiveKeys(ctx, []string{userA, userB})
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{keyA.ID, keyB.ID}, []string{live[0].ID, live[1].ID})

	// An erasure destroys the live key, recording the request, and the user can then get a new one.
	destroyed, err := keys.DestroyLiveKey(ctx, userA, "DSR-1")
	require.NoError(t, err)
	require.NotNil(t, destroyed)
	assert.Equal(t, keyA.ID, destroyed.ID)
	assert.Nil(t, destroyed.WrappedDEK)
	assert.NotNil(t, destroyed.DestroyedAt)

	var erasureRef string
	require.NoError(t, testClient.client.getConnection(ctx).QueryRow(ctx,
		"SELECT erasure_ref FROM audit_pii_keys WHERE id = $1", keyA.ID).Scan(&erasureRef))
	assert.Equal(t, "DSR-1", erasureRef)

	// A user with no live key has nothing to destroy.
	again, err := keys.DestroyLiveKey(ctx, userA, "DSR-2")
	require.NoError(t, err)
	assert.Nil(t, again)

	replacement, err := keys.CreateKey(ctx, &AuditPIIKey{UserID: userA, IntermediateDataKeyID: intermediate.ID, WrappedDEK: []byte("dek-a3")})
	require.NoError(t, err)
	require.NotNil(t, replacement)

	live, err = keys.GetLiveKeys(ctx, []string{userA})
	require.NoError(t, err)
	require.Len(t, live, 1)
	assert.Equal(t, replacement.ID, live[0].ID)

	byID, err := keys.GetKeyByID(ctx, keyA.ID)
	require.NoError(t, err)
	require.NotNil(t, byID)
	assert.Nil(t, byID.WrappedDEK, "a destroyed key has no data key")
	assert.NotNil(t, byID.DestroyedAt)

	byID, err = keys.GetKeyByID(ctx, replacement.ID)
	require.NoError(t, err)
	require.NotNil(t, byID)
	assert.Equal(t, []byte("dek-a3"), byID.WrappedDEK)

	missing, err := keys.GetKeyByID(ctx, "00000000-0000-7000-8000-000000000000")
	require.NoError(t, err)
	assert.Nil(t, missing)
}
