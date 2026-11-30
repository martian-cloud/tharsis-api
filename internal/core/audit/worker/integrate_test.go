package worker

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aws/smithy-go/ptr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/sign"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/audittlog"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/objectstore"
	"go.uber.org/zap/zaptest/observer"
	"golang.org/x/mod/sumdb/note"
	"golang.org/x/mod/sumdb/tlog"
)

// memStore is an in-memory object store with real create-if-absent semantics.
type memStore struct {
	objects map[string][]byte
	// uploadErr, when set, fails every upload.
	uploadErr error
	// readErr, when set, fails every read.
	readErr error
	mu      sync.Mutex
}

var _ objectstore.ObjectStore = (*memStore)(nil)

func newMemStore() *memStore {
	return &memStore{objects: map[string][]byte{}}
}

func (m *memStore) UploadObject(_ context.Context, key string, body io.Reader, opts ...objectstore.UploadOption) error {
	data, err := io.ReadAll(body)
	if err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if m.uploadErr != nil {
		return m.uploadErr
	}
	if _, ok := m.objects[key]; ok && objectstore.BuildUploadOptions(opts...).IfAbsent {
		return objectstore.ErrObjectExists
	}
	m.objects[key] = data
	return nil
}

func (m *memStore) GetObjectStream(_ context.Context, key string, _ *objectstore.DownloadOptions) (*objectstore.GetObjectStreamOutput, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.readErr != nil {
		return nil, m.readErr
	}
	data, ok := m.objects[key]
	if !ok {
		return nil, errors.New("key %s not found", key, errors.WithErrorCode(errors.ENotFound))
	}
	return &objectstore.GetObjectStreamOutput{Body: io.NopCloser(bytes.NewReader(data)), ContentLength: int64(len(data))}, nil
}

func (m *memStore) DoesObjectExist(_ context.Context, key string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.objects[key]
	return ok, nil
}

func (m *memStore) DownloadObject(context.Context, string, io.WriterAt, *objectstore.DownloadOptions) error {
	return errors.New("not implemented")
}

func (m *memStore) GetPresignedURL(context.Context, string) (string, error) {
	return "", errors.New("not implemented")
}

func (m *memStore) VerifyPresignedURL(context.Context, string) (string, error) {
	return "", errors.New("not implemented")
}

func (m *memStore) DeleteObjects(context.Context, []string) error {
	return errors.New("audit objects are never deleted")
}

func (m *memStore) get(key string) []byte {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.objects[key]
}

func (m *memStore) put(key string, data []byte) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.objects[key] = data
}

// testKeys is a CheckpointKeyManager with one in-memory Ed25519 key.
type testKeys struct {
	signer   note.Signer
	verifier note.Verifier
	// signErr, when set, fails every signature, as a KMS outage would.
	signErr error
	signs   int
}

func newTestKeys(t *testing.T) *testKeys {
	skey, vkey, err := note.GenerateKey(rand.Reader, audittlog.KeyName("test-key"))
	require.NoError(t, err)
	signer, err := note.NewSigner(skey)
	require.NoError(t, err)
	verifier, err := note.NewVerifier(vkey)
	require.NoError(t, err)
	return &testKeys{signer: signer, verifier: verifier}
}

func (k *testKeys) Signer(context.Context) (note.Signer, error) {
	return k, nil
}

func (k *testKeys) Verifiers(context.Context) (note.Verifiers, error) {
	return note.VerifierList(k.verifier), nil
}

func (k *testKeys) PublishedKeys(context.Context) ([]sign.PublishedCheckpointKey, error) {
	return nil, nil
}

func (k *testKeys) RotateKey(context.Context) (*models.AsymSigningKey, error) {
	return nil, errors.New("not supported by the test keys")
}

func (k *testKeys) Name() string    { return k.signer.Name() }
func (k *testKeys) KeyHash() uint32 { return k.signer.KeyHash() }
func (k *testKeys) Sign(msg []byte) ([]byte, error) {
	if k.signErr != nil {
		return nil, k.signErr
	}
	k.signs++
	return k.signer.Sign(msg)
}

const testLogID = "0193a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b"

// testEventHashes returns deterministic event hashes for positions [start, end).
func testEventHashes(start, end int64) []db.AuditEventHash {
	hashes := make([]db.AuditEventHash, 0, end-start)
	for i := start; i < end; i++ {
		var b [8]byte
		binary.BigEndian.PutUint64(b[:], uint64(i))
		sum := sha256.Sum256(b[:])
		hashes = append(hashes, db.AuditEventHash{LogIndex: i, EventHash: sum[:], SequencedAt: time.Now()})
	}
	return hashes
}

func rawHashes(rows []db.AuditEventHash) [][]byte {
	hashes := make([][]byte, len(rows))
	for i := range rows {
		hashes[i] = rows[i].EventHash
	}
	return hashes
}

// expectPass sets up the database side of one integration pass from published to size, signed at timestamp.
func expectPass(mocks *workerMocks, published, size int64, timestamp time.Time) {
	mocks.logs.On("GetAuditLogHead", mock.Anything, testLogID).
		Return(&db.AuditLogHead{Size: size, PublishedSize: published, Timestamp: timestamp}, nil).Once()
	mocks.events.On("GetAuditEventHashes", mock.Anything, testLogID, published, size).
		Return(testEventHashes(published, size), nil).Once()
	mocks.logs.On("ClaimAuditLogLease", mock.Anything, testLogID, instanceID, logLeaseDuration).
		Return(&models.AuditLog{Metadata: models.ResourceMetadata{ID: testLogID}, Size: size, PublishedSize: published}, nil).Maybe()
}

// runIntegration runs one integration pass and returns only its error.
func runIntegration(ctx context.Context, w *LogWorker, lease *logLease) error {
	_, err := w.integrateLog(ctx, lease)
	return err
}

// dueWork is a log as listed with its checkpoint due.
func dueWork(log *models.AuditLog) *db.AuditLogWork {
	return &db.AuditLogWork{Log: *log, CheckpointDue: true}
}

func testLease(size, published int64) *logLease {
	return &logLease{
		log:       &models.AuditLog{Metadata: models.ResourceMetadata{ID: testLogID}, Size: size, PublishedSize: published},
		renewedAt: time.Now(),
	}
}

// openArchived opens the archived checkpoint at size with the test key.
func openArchived(t *testing.T, mocks *workerMocks, size int64) *audittlog.Checkpoint {
	t.Helper()
	signed := mocks.store.get(audittlog.CheckpointPath(testLogID, size))
	require.NotNil(t, signed, "no archived checkpoint at size %d", size)
	checkpoint, err := audittlog.OpenCheckpoint(signed, note.VerifierList(mocks.keys.verifier))
	require.NoError(t, err)
	return checkpoint
}

func TestIntegrateLogPublishesVerifiableCheckpoints(t *testing.T) {
	worker, mocks := newTestWorker(t)
	ctx := context.Background()

	first := time.UnixMilli(1793577600000).UTC()
	expectPass(mocks, 0, 300, first)
	mocks.logs.On("PublishAuditLogCheckpoint", mock.Anything, testLogID, int64(300), first).Return(true, nil).Once()

	require.NoError(t, runIntegration(ctx, worker, testLease(300, 0)))

	checkpoint := openArchived(t, mocks, 300)
	assert.Equal(t, audittlog.Origin(testLogID), checkpoint.Origin)
	assert.Equal(t, int64(300), checkpoint.Size)
	assert.Equal(t, first, checkpoint.Timestamp)

	// The extension record holds the pass's event hashes and the checkpoint's timestamp.
	extension, err := audittlog.ReadExtension(ctx, mocks.store, testLogID, 0)
	require.NoError(t, err)
	assert.Equal(t, int64(300), extension.To())
	assert.Equal(t, first, extension.Timestamp)
	assert.Equal(t, rawHashes(testEventHashes(0, 300)), extension.EventHashes)

	// A verifier with only the objects can check every leaf against the signed root.
	reader := audittlog.NewObjectStoreTileReader(ctx, mocks.store, testLogID)
	require.NoError(t, audittlog.CheckExtension(tlog.Tree{}, checkpoint.Tree(), reader, rawHashes(testEventHashes(0, 300))))

	// A fresh worker, with nothing cached, extends the tree from the archived checkpoint.
	second := first.Add(time.Minute)
	fresh, freshMocks := newTestWorker(t)
	freshMocks.store, freshMocks.keys = mocks.store, mocks.keys
	fresh.objectStore, fresh.checkpointKeys = mocks.store, mocks.keys

	expectPass(freshMocks, 300, 700, second)
	freshMocks.logs.On("PublishAuditLogCheckpoint", mock.Anything, testLogID, int64(700), second).Return(true, nil).Once()

	require.NoError(t, runIntegration(ctx, fresh, testLease(700, 300)))

	next := openArchived(t, mocks, 700)
	require.NoError(t, audittlog.CheckExtension(checkpoint.Tree(), next.Tree(),
		audittlog.NewObjectStoreTileReader(ctx, mocks.store, testLogID), rawHashes(testEventHashes(300, 700))))

	// The second checkpoint is consistent with the first, as a monitor holding the first checks.
	hashReader := tlog.TileHashReader(next.Tree(), audittlog.NewObjectStoreTileReader(ctx, mocks.store, testLogID))
	proof, err := tlog.ProveTree(700, 300, hashReader)
	require.NoError(t, err)
	require.NoError(t, tlog.CheckTree(proof, 700, next.Root, 300, checkpoint.Root))
}

func TestIntegrateLogNothingToDo(t *testing.T) {
	worker, mocks := newTestWorker(t)

	mocks.logs.On("GetAuditLogHead", mock.Anything, testLogID).
		Return(&db.AuditLogHead{Size: 5, PublishedSize: 5, Timestamp: time.Now()}, nil).Once()

	require.NoError(t, runIntegration(context.Background(), worker, testLease(5, 5)))
	assert.Equal(t, 0, mocks.keys.signs)
}

func TestIntegrateLogRetriesAfterSigningFailure(t *testing.T) {
	worker, mocks := newTestWorker(t)
	ctx := context.Background()

	// KMS is down: tiles are written, but nothing is archived or published.
	mocks.keys.signErr = errors.New("kms unavailable")
	expectPass(mocks, 0, 40, time.UnixMilli(1000).UTC())

	err := runIntegration(ctx, worker, testLease(40, 0))
	require.ErrorContains(t, err, "kms unavailable")
	assert.Nil(t, mocks.store.get(audittlog.CheckpointPath(testLogID, 40)))
	assert.NotNil(t, mocks.store.get(audittlog.TilePath(testLogID, tlog.Tile{H: 8, L: 0, N: 0, W: 40})))
	mocks.logs.AssertNotCalled(t, "PublishAuditLogCheckpoint", mock.Anything, mock.Anything, mock.Anything, mock.Anything)

	// The record was written first, so the next pass's catch-up finishes it, with its own timestamp, even
	// though the head has moved on; the tiles already there are identical, so their uploads are no-ops.
	mocks.keys.signErr = nil
	mocks.events.On("GetAuditEventHashes", mock.Anything, testLogID, int64(0), int64(40)).Return(testEventHashes(0, 40), nil).Once()
	mocks.logs.On("PublishAuditLogCheckpoint", mock.Anything, testLogID, int64(40), time.UnixMilli(1000).UTC()).Return(true, nil).Once()

	require.NoError(t, worker.catchUp(ctx, testLease(41, 0)))
	assert.Equal(t, time.UnixMilli(1000).UTC(), openArchived(t, mocks, 40).Timestamp)

	// A pass from the head the catch-up published then goes on as usual.
	retryTime := time.UnixMilli(5000).UTC()
	expectPass(mocks, 40, 41, retryTime)
	mocks.logs.On("PublishAuditLogCheckpoint", mock.Anything, testLogID, int64(41), retryTime).Return(true, nil).Once()

	require.NoError(t, runIntegration(ctx, worker, testLease(41, 40)))
	assert.Equal(t, retryTime, openArchived(t, mocks, 41).Timestamp)
}

func TestIntegrateLogRefusesConflictingTile(t *testing.T) {
	worker, mocks := newTestWorker(t)

	// A tile for a different history already exists at the path this pass writes.
	mocks.store.put(audittlog.TilePath(testLogID, tlog.Tile{H: 8, L: 0, N: 0, W: 10}), bytes.Repeat([]byte{1}, 10*tlog.HashSize))
	expectPass(mocks, 0, 10, time.Now())

	err := runIntegration(context.Background(), worker, testLease(10, 0))
	require.ErrorContains(t, err, incidentTileConflict)
	assert.Equal(t, 0, mocks.keys.signs)
	assert.Nil(t, mocks.store.get(audittlog.CheckpointPath(testLogID, 10)))
}

func TestIntegrateLogAdoptsDuplicateCheckpoint(t *testing.T) {
	worker, mocks := newTestWorker(t)
	ctx := context.Background()

	// A stale worker already signed this tree, with an earlier timestamp.
	root, _, err := audittlog.ExtendTree(tlog.Tree{}, nil, rawHashes(testEventHashes(0, 20)))
	require.NoError(t, err)
	earlier := time.UnixMilli(1000).UTC()
	existing, err := audittlog.SignCheckpoint(&audittlog.Checkpoint{Origin: audittlog.Origin(testLogID), Size: 20, Root: root, Timestamp: earlier}, mocks.keys.signer)
	require.NoError(t, err)
	mocks.store.put(audittlog.CheckpointPath(testLogID, 20), existing)

	expectPass(mocks, 0, 20, time.UnixMilli(9000).UTC())
	// The publish uses the archived note's timestamp, not this pass's.
	mocks.logs.On("PublishAuditLogCheckpoint", mock.Anything, testLogID, int64(20), earlier).Return(true, nil).Once()

	require.NoError(t, runIntegration(ctx, worker, testLease(20, 0)))
	assert.Equal(t, existing, mocks.store.get(audittlog.CheckpointPath(testLogID, 20)))
}

func TestIntegrateLogLogsPublishedCheckpoints(t *testing.T) {
	ctx := context.Background()
	timestamp := time.UnixMilli(1793577600000).UTC()

	// newLoggingWorker is a worker with an event logger, publishing for root-1's log.
	newLoggingWorker := func(t *testing.T) (*LogWorker, *workerMocks, *observer.ObservedLogs, *logLease) {
		worker, mocks := newTestWorker(t)
		eventLogger, entries := logger.NewForTest()
		worker.eventLogger = eventLogger
		lease := testLease(20, 0)
		lease.log.RootGroupID = ptr.String("root-1")
		// Renewing the lease replaces its log with the claimed row, which holds the root. Registered before
		// expectPass's claim, so it is the one matched.
		mocks.logs.On("ClaimAuditLogLease", mock.Anything, testLogID, instanceID, logLeaseDuration).Return(lease.log, nil).Maybe()
		return worker, mocks, entries, lease
	}

	t.Run("logs the archived note when the head moves", func(t *testing.T) {
		worker, mocks, entries, lease := newLoggingWorker(t)
		expectPass(mocks, 0, 20, timestamp)
		mocks.logs.On("PublishAuditLogCheckpoint", mock.Anything, testLogID, int64(20), timestamp).Return(true, nil).Once()

		require.NoError(t, runIntegration(ctx, worker, lease))

		logged := entries.All()
		require.Len(t, logged, 1)
		checkpoint := openArchived(t, mocks, 20)
		fields := logged[0].ContextMap()
		assert.Equal(t, "Audit checkpoint published.", logged[0].Message)
		assert.Equal(t, testLogID, fields["logID"])
		assert.Equal(t, "root-1", fields["rootGroupID"])
		assert.Equal(t, int64(20), fields["treeSize"])
		assert.Equal(t, hashString(checkpoint.Root), fields["rootHash"])
		assert.Equal(t, checkpoint.Timestamp.Format(time.RFC3339Nano), fields["timestamp"])
		assert.Equal(t, string(mocks.store.get(audittlog.CheckpointPath(testLogID, 20))), fields["checkpoint"])

		// The logged note verifies on its own with the checkpoint key.
		opened, err := audittlog.OpenCheckpoint([]byte(fields["checkpoint"].(string)), note.VerifierList(mocks.keys.verifier))
		require.NoError(t, err)
		assert.True(t, opened.SameTree(checkpoint))
	})

	t.Run("logs the adopted note, not this pass's signature", func(t *testing.T) {
		worker, mocks, entries, lease := newLoggingWorker(t)
		root, _, err := audittlog.ExtendTree(tlog.Tree{}, nil, rawHashes(testEventHashes(0, 20)))
		require.NoError(t, err)
		earlier := time.UnixMilli(1000).UTC()
		existing, err := audittlog.SignCheckpoint(&audittlog.Checkpoint{Origin: audittlog.Origin(testLogID), Size: 20, Root: root, Timestamp: earlier}, mocks.keys.signer)
		require.NoError(t, err)
		mocks.store.put(audittlog.CheckpointPath(testLogID, 20), existing)

		expectPass(mocks, 0, 20, timestamp)
		mocks.logs.On("PublishAuditLogCheckpoint", mock.Anything, testLogID, int64(20), earlier).Return(true, nil).Once()

		require.NoError(t, runIntegration(ctx, worker, lease))

		logged := entries.All()
		require.Len(t, logged, 1)
		assert.Equal(t, string(existing), logged[0].ContextMap()["checkpoint"])
	})

	t.Run("logs nothing when another worker published first", func(t *testing.T) {
		worker, mocks, entries, lease := newLoggingWorker(t)
		expectPass(mocks, 0, 20, timestamp)
		mocks.logs.On("PublishAuditLogCheckpoint", mock.Anything, testLogID, int64(20), timestamp).Return(false, nil).Once()

		require.NoError(t, runIntegration(ctx, worker, lease))
		assert.Empty(t, entries.All())
	})
}

func TestIntegrateLogRefusesFork(t *testing.T) {
	worker, mocks := newTestWorker(t)

	// The archive holds a checkpoint for a different tree at the same size.
	forked, err := audittlog.SignCheckpoint(&audittlog.Checkpoint{
		Origin: audittlog.Origin(testLogID), Size: 20, Root: tlog.RecordHash([]byte("other")), Timestamp: time.UnixMilli(1000).UTC(),
	}, mocks.keys.signer)
	require.NoError(t, err)
	mocks.store.put(audittlog.CheckpointPath(testLogID, 20), forked)

	expectPass(mocks, 0, 20, time.Now())

	err = runIntegration(context.Background(), worker, testLease(20, 0))
	require.ErrorContains(t, err, incidentCheckpointFork)
	mocks.logs.AssertNotCalled(t, "PublishAuditLogCheckpoint", mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

func TestIntegrateLogRefusesUnverifiableArchivedCheckpoint(t *testing.T) {
	worker, mocks := newTestWorker(t)

	// A note at the archive path that no known key signed.
	other := newTestKeys(t)
	root, _, err := audittlog.ExtendTree(tlog.Tree{}, nil, rawHashes(testEventHashes(0, 20)))
	require.NoError(t, err)
	foreign, err := audittlog.SignCheckpoint(&audittlog.Checkpoint{Origin: audittlog.Origin(testLogID), Size: 20, Root: root, Timestamp: time.UnixMilli(1).UTC()}, other.signer)
	require.NoError(t, err)
	mocks.store.put(audittlog.CheckpointPath(testLogID, 20), foreign)

	expectPass(mocks, 0, 20, time.Now())

	err = runIntegration(context.Background(), worker, testLease(20, 0))
	require.ErrorContains(t, err, incidentCheckpointFork)
}

func TestIntegrateLogStopsWhenLeaseIsLost(t *testing.T) {
	worker, mocks := newTestWorker(t)

	mocks.logs.On("GetAuditLogHead", mock.Anything, testLogID).
		Return(&db.AuditLogHead{Size: 10, PublishedSize: 0, Timestamp: time.Now()}, nil).Once()
	mocks.events.On("GetAuditEventHashes", mock.Anything, testLogID, int64(0), int64(10)).Return(testEventHashes(0, 10), nil).Once()
	// The renewal right before signing finds another instance holding the lease.
	mocks.logs.On("ClaimAuditLogLease", mock.Anything, testLogID, instanceID, logLeaseDuration).Return(nil, nil).Once()

	err := runIntegration(context.Background(), worker, testLease(10, 0))
	require.ErrorIs(t, err, errLeaseLost)
	assert.Equal(t, 0, mocks.keys.signs)
	assert.Nil(t, mocks.store.get(audittlog.CheckpointPath(testLogID, 10)))
}

func TestIntegrateLogRefusesPreviousCheckpointProblems(t *testing.T) {
	t.Run("previous checkpoint missing from the archive", func(t *testing.T) {
		worker, mocks := newTestWorker(t)
		mocks.logs.On("GetAuditLogHead", mock.Anything, testLogID).
			Return(&db.AuditLogHead{Size: 20, PublishedSize: 10, Timestamp: time.Now()}, nil).Once()

		err := runIntegration(context.Background(), worker, testLease(20, 10))
		require.ErrorContains(t, err, incidentPreviousTree)
	})

	t.Run("previous checkpoint names another log", func(t *testing.T) {
		worker, mocks := newTestWorker(t)
		other, err := audittlog.SignCheckpoint(&audittlog.Checkpoint{
			Origin: audittlog.Origin("another-log"), Size: 10, Root: tlog.RecordHash([]byte("x")), Timestamp: time.UnixMilli(1).UTC(),
		}, mocks.keys.signer)
		require.NoError(t, err)
		mocks.store.put(audittlog.CheckpointPath(testLogID, 10), other)
		mocks.logs.On("GetAuditLogHead", mock.Anything, testLogID).
			Return(&db.AuditLogHead{Size: 20, PublishedSize: 10, Timestamp: time.Now()}, nil).Once()

		err = runIntegration(context.Background(), worker, testLease(20, 10))
		require.ErrorContains(t, err, incidentPreviousTree)
	})

	t.Run("tiles don't match the previous checkpoint", func(t *testing.T) {
		worker, mocks := newTestWorker(t)
		ctx := context.Background()

		first := time.UnixMilli(1000).UTC()
		expectPass(mocks, 0, 10, first)
		mocks.logs.On("PublishAuditLogCheckpoint", mock.Anything, testLogID, int64(10), first).Return(true, nil).Once()
		require.NoError(t, runIntegration(ctx, worker, testLease(10, 0)))

		// Someone replaces the published partial tile.
		mocks.store.put(audittlog.TilePath(testLogID, tlog.Tile{H: 8, L: 0, N: 0, W: 10}), bytes.Repeat([]byte{2}, 10*tlog.HashSize))

		expectPass(mocks, 10, 20, first.Add(time.Minute))
		err := runIntegration(ctx, worker, testLease(20, 10))
		require.ErrorContains(t, err, "failed to extend tree")
		assert.Nil(t, mocks.store.get(audittlog.CheckpointPath(testLogID, 20)))
	})
}

func TestIntegrateLogRefusesMissingPositions(t *testing.T) {
	worker, mocks := newTestWorker(t)

	rows := testEventHashes(0, 10)
	rows = append(rows[:4], rows[5:]...)
	mocks.logs.On("GetAuditLogHead", mock.Anything, testLogID).
		Return(&db.AuditLogHead{Size: 10, PublishedSize: 0, Timestamp: time.Now()}, nil).Once()
	mocks.events.On("GetAuditEventHashes", mock.Anything, testLogID, int64(0), int64(10)).Return(rows, nil).Once()

	err := runIntegration(context.Background(), worker, testLease(10, 0))
	require.ErrorContains(t, err, incidentMissingPositions)
	assert.Equal(t, 0, mocks.keys.signs)
}

func TestIntegrateLogStopsWhenTheExtensionIsTaken(t *testing.T) {
	worker, mocks := newTestWorker(t)

	// Another worker wrote the extension of size 0 first, for a different head.
	other, err := (&audittlog.Extension{
		Origin: audittlog.Origin(testLogID), Timestamp: time.UnixMilli(1).UTC(), EventHashes: rawHashes(testEventHashes(0, 3)),
	}).Marshal()
	require.NoError(t, err)
	mocks.store.put(audittlog.ExtensionPath(testLogID, 0), other)

	expectPass(mocks, 0, 5, time.UnixMilli(1000).UTC())

	// The pass leaves the record that is there, for the next pass's catch-up, and asks for that pass at once.
	more, err := worker.integrateLog(context.Background(), testLease(5, 0))
	require.NoError(t, err)
	assert.True(t, more)
	assert.Equal(t, other, mocks.store.get(audittlog.ExtensionPath(testLogID, 0)))
	assert.Equal(t, 0, mocks.keys.signs)
	mocks.logs.AssertNotCalled(t, "PublishAuditLogCheckpoint", mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

func TestIntegrationDue(t *testing.T) {
	worker, _ := newTestWorker(t)

	log := func(published int64, publishedAt *time.Time) *models.AuditLog {
		return &models.AuditLog{Metadata: models.ResourceMetadata{ID: testLogID}, PublishedSize: published, PublishedAt: publishedAt}
	}
	listed := func(l *models.AuditLog, due bool) *db.AuditLogWork {
		return &db.AuditLogWork{Log: *l, CheckpointDue: due}
	}

	never := log(0, nil)
	assert.True(t, worker.integrationDue(listed(never, true), never, 1), "never published")
	assert.False(t, worker.integrationDue(listed(log(5, nil), true), log(5, nil), 5), "nothing new")

	// The interval is judged on the database clock when the log is listed, never on this instance's clock.
	recent := log(5, ptr.Time(time.Now().Add(-2*audit.CheckpointInterval)))
	assert.False(t, worker.integrationDue(listed(recent, false), recent, 6), "the database says it's within the interval")
	assert.True(t, worker.integrationDue(listed(recent, true), recent, 6), "the database says the interval has passed")

	// Another instance published between listing and claiming.
	republished := log(6, ptr.Time(time.Now()))
	assert.False(t, worker.integrationDue(listed(recent, true), republished, 7), "the due flag is stale")

	worker.integrationRetryAt[testLogID] = time.Now().Add(time.Minute)
	assert.False(t, worker.integrationDue(listed(never, true), never, 1), "waiting out a failure")
}

func TestIntegrateLogRetriesSelfCheckReadFailures(t *testing.T) {
	worker, mocks := newTestWorker(t)
	ctx := context.Background()

	// The store accepts the uploads but fails the read-back: the store's problem, not a security incident.
	expectPass(mocks, 0, 10, time.UnixMilli(1000).UTC())
	mocks.store.readErr = errors.New("service unavailable")

	err := runIntegration(ctx, worker, testLease(10, 0))
	require.ErrorContains(t, err, "failed to read back published tiles")
	assert.NotContains(t, err.Error(), "publish refused")
	assert.Equal(t, 0, mocks.keys.signs)

}

func TestIntegrateLogTruncatesTimestampToTheNote(t *testing.T) {
	worker, mocks := newTestWorker(t)

	// The database clock has microseconds; the note only carries milliseconds, and the database gets the same.
	stamp := time.UnixMilli(1793577600123).UTC().Add(456 * time.Microsecond)
	truncated := time.UnixMilli(1793577600123).UTC()
	expectPass(mocks, 0, 5, stamp)
	mocks.logs.On("PublishAuditLogCheckpoint", mock.Anything, testLogID, int64(5), truncated).Return(true, nil).Once()

	require.NoError(t, runIntegration(context.Background(), worker, testLease(5, 0)))
	assert.Equal(t, truncated, openArchived(t, mocks, 5).Timestamp)
}

func TestIntegrateLogCapsAPass(t *testing.T) {
	worker, mocks := newTestWorker(t)
	ctx := context.Background()

	headSize := int64(maxPositionsPerPass + 10)
	headTime := time.UnixMilli(9_000_000).UTC()
	mocks.logs.On("GetAuditLogHead", mock.Anything, testLogID).
		Return(&db.AuditLogHead{Size: headSize, PublishedSize: 0, Timestamp: headTime}, nil).Once()

	// One position past the cap is read for its sequencing time, which becomes the checkpoint's timestamp: every
	// position the checkpoint leaves out was sequenced at or after it.
	rows := testEventHashes(0, maxPositionsPerPass+1)
	firstLeftOut := time.UnixMilli(5_000_000).UTC().Add(789 * time.Microsecond)
	rows[maxPositionsPerPass].SequencedAt = firstLeftOut
	mocks.events.On("GetAuditEventHashes", mock.Anything, testLogID, int64(0), int64(maxPositionsPerPass+1)).Return(rows, nil).Once()
	mocks.logs.On("ClaimAuditLogLease", mock.Anything, testLogID, instanceID, logLeaseDuration).
		Return(&models.AuditLog{Metadata: models.ResourceMetadata{ID: testLogID}, Size: headSize}, nil).Maybe()
	mocks.logs.On("PublishAuditLogCheckpoint", mock.Anything, testLogID, int64(maxPositionsPerPass), firstLeftOut.Truncate(time.Millisecond)).
		Return(true, nil).Once()

	more, err := worker.integrateLog(ctx, testLease(headSize, 0))
	require.NoError(t, err)
	assert.True(t, more, "the rest of the head is left for the next pass")

	checkpoint := openArchived(t, mocks, maxPositionsPerPass)
	assert.Equal(t, firstLeftOut.Truncate(time.Millisecond), checkpoint.Timestamp)
	require.NoError(t, audittlog.CheckExtension(tlog.Tree{}, checkpoint.Tree(),
		audittlog.NewObjectStoreTileReader(ctx, mocks.store, testLogID), rawHashes(rows[:maxPositionsPerPass])))

	// The next pass extends the capped checkpoint to the head, with the head's timestamp.
	expectPass(mocks, maxPositionsPerPass, headSize, headTime)
	mocks.logs.On("PublishAuditLogCheckpoint", mock.Anything, testLogID, headSize, headTime).Return(true, nil).Once()
	more, err = worker.integrateLog(ctx, testLease(headSize, maxPositionsPerPass))
	require.NoError(t, err)
	assert.False(t, more)
}

// publishChain publishes the log through the given sizes with one pass each, from size 0, and returns the store.
func publishChain(t *testing.T, sizes ...int64) (*memStore, *testKeys) {
	t.Helper()
	worker, mocks := newTestWorker(t)

	var published int64
	for i, size := range sizes {
		stamp := time.UnixMilli(int64(1000 * (i + 1))).UTC()
		expectPass(mocks, published, size, stamp)
		mocks.logs.On("PublishAuditLogCheckpoint", mock.Anything, testLogID, size, stamp).Return(true, nil).Once()
		require.NoError(t, runIntegration(context.Background(), worker, testLease(size, published)))
		published = size
	}

	return mocks.store, mocks.keys
}

// restoredWorker is a worker over the store and keys of an earlier one, with nothing cached.
func restoredWorker(t *testing.T, store *memStore, keys *testKeys) (*LogWorker, *workerMocks) {
	worker, mocks := newTestWorker(t)
	mocks.store, mocks.keys = store, keys
	worker.objectStore, worker.checkpointKeys = store, keys
	return worker, mocks
}

func TestProcessLogBlocksWhenDatabaseIsBehindTheStore(t *testing.T) {
	store, keys := publishChain(t, 20, 50)
	worker, mocks := restoredWorker(t, store, keys)

	// A restore rewound the database to a head of 30, published at 20; the store has published 50.
	restored := &models.AuditLog{Metadata: models.ResourceMetadata{ID: testLogID}, RootGroupID: ptr.String("root-1"), Size: 30, PublishedSize: 20}
	mocks.logs.On("ClaimAuditLogLease", mock.Anything, testLogID, instanceID, logLeaseDuration).Return(restored, nil).Twice()

	_, err := worker.processLog(context.Background(), dueWork(restored))
	require.ErrorContains(t, err, "RecoverAuditLog")
	require.ErrorIs(t, err, errBehindStore)
	mocks.outbox.AssertNotCalled(t, "ClaimOutboxEvents", mock.Anything, mock.Anything, mock.Anything)
	// The finished record isn't published: the database lacks positions 30 to 50.
	mocks.logs.AssertNotCalled(t, "PublishAuditLogCheckpoint", mock.Anything, mock.Anything, mock.Anything, mock.Anything)

	// It stays refused, waiting out the retry delay without claiming the lease, then checking again.
	_, err = worker.processLog(context.Background(), dueWork(restored))
	require.NoError(t, err)
	mocks.logs.AssertNumberOfCalls(t, "ClaimAuditLogLease", 1)

	worker.integrationRetryAt[testLogID] = time.Now().Add(-time.Second)
	_, err = worker.processLog(context.Background(), dueWork(restored))
	require.ErrorIs(t, err, errBehindStore)
	mocks.outbox.AssertNotCalled(t, "ClaimOutboxEvents", mock.Anything, mock.Anything, mock.Anything)

	// RecoverAuditLog moves the head to the store's 50 and appends audit_log.recovered at 50. Once the retry delay
	// is over, the same worker sequences after it and publishes a checkpoint extending the one at 50.
	recovered := &models.AuditLog{Metadata: models.ResourceMetadata{ID: testLogID}, RootGroupID: ptr.String("root-1"), Size: 51, PublishedSize: 50}
	mocks.logs.On("ClaimAuditLogLease", mock.Anything, testLogID, instanceID, logLeaseDuration).Return(recovered, nil)
	mocks.outbox.On("ClaimOutboxEvents", mock.Anything, ptr.String("root-1"), uint(batchSize)).Return(queued("e1"), nil).Once()
	mocks.events.On("AppendAuditEvents", mock.Anything, recovered, sealed("e1")).
		Return(&models.AuditLog{Metadata: models.ResourceMetadata{ID: testLogID}, RootGroupID: ptr.String("root-1"), Size: 52, PublishedSize: 50}, nil).Once()
	mocks.outbox.On("DeleteOutboxEvents", mock.Anything, []string{"e1"}).Return(nil).Once()
	mocks.transactions.On("CommitTx", mock.Anything).Return(nil).Once()
	stamp := time.UnixMilli(9000).UTC()
	expectPass(mocks, 50, 52, stamp)
	mocks.logs.On("PublishAuditLogCheckpoint", mock.Anything, testLogID, int64(52), stamp).Return(true, nil).Once()

	worker.integrationRetryAt[testLogID] = time.Time{}
	_, err = worker.processLog(context.Background(), dueWork(recovered))
	require.NoError(t, err)

	before, after := openArchived(t, mocks, 50), openArchived(t, mocks, 52)
	reader := tlog.TileHashReader(after.Tree(), audittlog.NewObjectStoreTileReader(context.Background(), store, testLogID))
	proof, err := tlog.ProveTree(after.Size, before.Size, reader)
	require.NoError(t, err)
	require.NoError(t, tlog.CheckTree(proof, after.Size, after.Root, before.Size, before.Root), "the log didn't fork")
}

func TestCatchUpAfterRestore(t *testing.T) {
	t.Run("publishes the records whose positions the database still has", func(t *testing.T) {
		store, keys := publishChain(t, 20, 50, 60)
		worker, mocks := restoredWorker(t, store, keys)

		// Restored to a head of 55, published at 20: 20 → 50 is published again, 50 → 60 isn't.
		mocks.logs.On("PublishAuditLogCheckpoint", mock.Anything, testLogID, int64(50), time.UnixMilli(2000).UTC()).Return(true, nil).Once()

		err := worker.catchUp(context.Background(), testLease(55, 20))
		require.ErrorIs(t, err, errBehindStore)
		assert.ErrorContains(t, err, "database head 55 is behind the object store's head 60")
	})

	t.Run("finishes in the store a record the restore lost the rows of", func(t *testing.T) {
		store, keys := publishChain(t, 20)

		// A pass from 20 to 50 wrote its record and tiles, then failed to sign.
		failed, failedMocks := restoredWorker(t, store, keys)
		keys.signErr = errors.New("kms unavailable")
		expectPass(failedMocks, 20, 50, time.UnixMilli(5000).UTC())
		require.ErrorContains(t, runIntegration(context.Background(), failed, testLease(50, 20)), "kms unavailable")
		keys.signErr = nil
		require.Nil(t, store.get(audittlog.CheckpointPath(testLogID, 50)))

		// The restored database has only positions up to 30. The record rebuilds the rest.
		worker, mocks := restoredWorker(t, store, keys)
		mocks.events.On("GetAuditEventHashes", mock.Anything, testLogID, int64(20), int64(30)).Return(testEventHashes(20, 30), nil).Once()
		mocks.logs.On("ClaimAuditLogLease", mock.Anything, testLogID, instanceID, logLeaseDuration).
			Return(&models.AuditLog{Metadata: models.ResourceMetadata{ID: testLogID}, Size: 30, PublishedSize: 20}, nil)

		err := worker.catchUp(context.Background(), testLease(30, 20))
		require.ErrorIs(t, err, errBehindStore)

		checkpoint := openArchived(t, mocks, 50)
		assert.Equal(t, time.UnixMilli(5000).UTC(), checkpoint.Timestamp)
		require.NoError(t, audittlog.CheckExtension(openArchived(t, mocks, 20).Tree(), checkpoint.Tree(),
			audittlog.NewObjectStoreTileReader(context.Background(), store, testLogID), rawHashes(testEventHashes(20, 50))))
		mocks.logs.AssertNotCalled(t, "PublishAuditLogCheckpoint", mock.Anything, mock.Anything, mock.Anything, mock.Anything)
	})

	t.Run("refuses a record that doesn't match the database's rows", func(t *testing.T) {
		worker, mocks := newTestWorker(t)

		record, err := (&audittlog.Extension{
			Origin: audittlog.Origin(testLogID), Timestamp: time.UnixMilli(1).UTC(), EventHashes: rawHashes(testEventHashes(100, 110)),
		}).Marshal()
		require.NoError(t, err)
		mocks.store.put(audittlog.ExtensionPath(testLogID, 0), record)
		mocks.events.On("GetAuditEventHashes", mock.Anything, testLogID, int64(0), int64(10)).Return(testEventHashes(0, 10), nil).Once()

		err = worker.catchUp(context.Background(), testLease(10, 0))
		require.ErrorContains(t, err, incidentExtension)
		assert.Equal(t, 0, mocks.keys.signs)
	})

	t.Run("refuses a malformed record", func(t *testing.T) {
		worker, mocks := newTestWorker(t)
		mocks.store.put(audittlog.ExtensionPath(testLogID, 0), []byte("not a record"))

		err := worker.catchUp(context.Background(), testLease(10, 0))
		require.ErrorContains(t, err, incidentExtension)
	})
}

func TestProcessLogStoreFailures(t *testing.T) {
	worker, mocks := newTestWorker(t)
	ctx := context.Background()

	claimed := &models.AuditLog{Metadata: models.ResourceMetadata{ID: testLogID}, RootGroupID: ptr.String("root-1"), Size: 2}
	mocks.logs.On("ClaimAuditLogLease", mock.Anything, testLogID, instanceID, logLeaseDuration).Return(claimed, nil)
	mocks.store.readErr = errors.New("store unavailable")

	// Until the store's head has been read once in this process, a restore can't be ruled out.
	_, err := worker.processLog(ctx, &db.AuditLogWork{Log: *claimed})
	require.ErrorContains(t, err, "store unavailable")
	mocks.outbox.AssertNotCalled(t, "ClaimOutboxEvents", mock.Anything, mock.Anything, mock.Anything)

	// Once it has, a store failure only holds back publishing: sequencing goes on.
	worker.headChecked[testLogID] = true
	worker.integrationRetryAt[testLogID] = time.Time{}
	mocks.outbox.On("ClaimOutboxEvents", mock.Anything, ptr.String("root-1"), uint(batchSize)).Return(queued(), nil)

	_, err = worker.processLog(ctx, &db.AuditLogWork{Log: *claimed})
	require.NoError(t, err)
	mocks.outbox.AssertNumberOfCalls(t, "ClaimOutboxEvents", 1)
	assert.True(t, worker.integrationRetryAt[testLogID].After(time.Now()))
}

func TestProcessLogSequencesThenIntegrates(t *testing.T) {
	worker, mocks := newTestWorker(t)
	ctx := context.Background()

	claimed := &models.AuditLog{Metadata: models.ResourceMetadata{ID: testLogID}, RootGroupID: ptr.String("root-1"), Size: 2}
	mocks.logs.On("ClaimAuditLogLease", mock.Anything, testLogID, instanceID, logLeaseDuration).Return(claimed, nil)
	mocks.outbox.On("ClaimOutboxEvents", mock.Anything, ptr.String("root-1"), uint(batchSize)).Return(queued("e1"), nil).Once()
	mocks.events.On("AppendAuditEvents", mock.Anything, claimed, sealed("e1")).
		Return(&models.AuditLog{Metadata: models.ResourceMetadata{ID: testLogID}, RootGroupID: ptr.String("root-1"), Size: 3}, nil).Once()
	mocks.outbox.On("DeleteOutboxEvents", mock.Anything, []string{"e1"}).Return(nil).Once()
	mocks.transactions.On("CommitTx", mock.Anything).Return(nil).Once()

	stamp := time.UnixMilli(2000).UTC()
	mocks.logs.On("GetAuditLogHead", mock.Anything, testLogID).Return(&db.AuditLogHead{Size: 3, PublishedSize: 0, Timestamp: stamp}, nil).Once()
	mocks.events.On("GetAuditEventHashes", mock.Anything, testLogID, int64(0), int64(3)).Return(testEventHashes(0, 3), nil).Once()
	mocks.logs.On("PublishAuditLogCheckpoint", mock.Anything, testLogID, int64(3), stamp).Return(true, nil).Once()

	more, err := worker.processLog(ctx, dueWork(claimed))
	require.NoError(t, err)
	assert.False(t, more)
	assert.Equal(t, int64(3), openArchived(t, mocks, 3).Size)
}

func TestProcessLogRetriesIntegrationLater(t *testing.T) {
	worker, mocks := newTestWorker(t)

	claimed := &models.AuditLog{Metadata: models.ResourceMetadata{ID: testLogID}, RootGroupID: ptr.String("root-1"), Size: 3}
	mocks.logs.On("ClaimAuditLogLease", mock.Anything, testLogID, instanceID, logLeaseDuration).Return(claimed, nil)
	mocks.outbox.On("ClaimOutboxEvents", mock.Anything, ptr.String("root-1"), uint(batchSize)).Return(queued(), nil)
	mocks.logs.On("GetAuditLogHead", mock.Anything, testLogID).Return(nil, errors.New("database unavailable")).Once()

	// The integration failure is logged and counted, not returned, and holds the log's integration back.
	_, err := worker.processLog(context.Background(), dueWork(claimed))
	require.NoError(t, err)
	assert.True(t, worker.integrationRetryAt[testLogID].After(time.Now()))

	_, err = worker.processLog(context.Background(), dueWork(claimed))
	require.NoError(t, err)
	mocks.logs.AssertNumberOfCalls(t, "GetAuditLogHead", 1)
}

func TestIncidentNamesReason(t *testing.T) {
	worker, _ := newTestWorker(t)
	err := worker.incident(incidentSelfCheck, testLogID, "root %s", "abc")
	assert.True(t, strings.Contains(err.Error(), incidentSelfCheck) && strings.Contains(err.Error(), "root abc"))
}
