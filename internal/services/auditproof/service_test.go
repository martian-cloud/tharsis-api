package auditproof

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"golang.org/x/mod/sumdb/note"
	"golang.org/x/mod/sumdb/tlog"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/sign"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/plugin/secret"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/audittlog"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/objectstore"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/objectstore/filesystem"
)

const (
	logID      = "0193a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b"
	otherLogID = "0193a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5c"
	rootID     = "11111111-1111-1111-1111-111111111111"
	eventID    = "0193a1b2-0000-7000-8000-000000000400"
)

func ptr[T any](v T) *T { return &v }

// published is a log published as the log workers do: tiles, and checkpoints archived at sizes 300 and 700.
type published struct {
	store       objectstore.ObjectStore
	signer      note.Signer
	verifiers   note.Verifiers
	eventBytes  [][]byte
	checkpoints map[int64]*audittlog.Checkpoint
}

func eventBytes(i int) []byte {
	return []byte(fmt.Sprintf(`{"event_id":"e-%d","root_group_id":"%s"}`, i, rootID))
}

// publishLog publishes a log of eventBytes through the given sizes, one extension each, as the integrator does.
func publishLog(t *testing.T, sizes ...int64) *published {
	t.Helper()
	ctx := context.Background()

	testLogger, _ := logger.NewForTest()
	store, err := filesystem.New(testLogger, "http://localhost", map[string]string{"directory": t.TempDir()}, nil)
	require.NoError(t, err)

	skey, vkey, err := note.GenerateKey(rand.Reader, audittlog.KeyName("key-1"))
	require.NoError(t, err)
	signer, err := note.NewSigner(skey)
	require.NoError(t, err)
	verifier, err := note.NewVerifier(vkey)
	require.NoError(t, err)

	p := &published{store: store, signer: signer, verifiers: note.VerifierList(verifier), checkpoints: map[int64]*audittlog.Checkpoint{}}

	old := tlog.Tree{}
	for _, size := range sizes {
		hashes := make([][]byte, 0, size-old.N)
		for i := old.N; i < size; i++ {
			body := eventBytes(int(i))
			p.eventBytes = append(p.eventBytes, body)
			sum := sha256.Sum256(body)
			hashes = append(hashes, sum[:])
		}

		// As the integrator publishes: the extension record first, then its tiles, then the checkpoint.
		record, mErr := (&audittlog.Extension{
			Origin: audittlog.Origin(logID), From: old.N, Timestamp: time.UnixMilli(1000 * size).UTC(), EventHashes: hashes,
		}).Marshal()
		require.NoError(t, mErr)
		require.NoError(t, store.UploadObject(ctx, audittlog.ExtensionPath(logID, old.N), bytes.NewReader(record)))

		root, tiles, eErr := audittlog.ExtendTree(old, audittlog.NewObjectStoreTileReader(ctx, store, logID), hashes)
		require.NoError(t, eErr)
		for _, tile := range tiles {
			require.NoError(t, store.UploadObject(ctx, audittlog.TilePath(logID, tile.Tile), bytes.NewReader(tile.Data)))
		}

		checkpoint := &audittlog.Checkpoint{Origin: audittlog.Origin(logID), Size: size, Root: root, Timestamp: time.UnixMilli(1000 * size).UTC()}
		signed, sErr := audittlog.SignCheckpoint(checkpoint, signer)
		require.NoError(t, sErr)
		require.NoError(t, store.UploadObject(ctx, audittlog.CheckpointPath(logID, size), bytes.NewReader(signed)))
		p.checkpoints[size] = checkpoint

		old = checkpoint.Tree()
	}

	return p
}

func (p *published) leaf(i int64) tlog.Hash {
	sum := sha256.Sum256(p.eventBytes[i])
	return tlog.RecordHash(sum[:])
}

// storedEvent is position i of the published log as the database stores it.
func (p *published) storedEvent(i int64) *models.AuditEvent {
	sum := sha256.Sum256(p.eventBytes[i])
	return &models.AuditEvent{
		Metadata:   models.ResourceMetadata{ID: eventID},
		LogID:      logID,
		LogIndex:   i,
		EventBytes: p.eventBytes[i],
		EventHash:  sum[:],
	}
}

type mocks struct {
	caller *auth.MockCaller
	keys   *sign.MockCheckpointKeyManager
	logs   *db.MockAuditLogs
	events *db.MockAuditEvents
	outbox *db.MockAuditEventOutbox
	users  *db.MockUsers
	groups *db.MockGroups
	tx     *db.MockTransactions
	// piiKeys backs keyring, which seals audit_log.recovered's actor personal data.
	piiKeys *db.MockAuditPIIKeys
	keyring *audit.PIIKeyring
}

func newTestService(t *testing.T, store objectstore.ObjectStore) (Service, *mocks, context.Context) {
	m := &mocks{
		caller:  auth.NewMockCaller(t),
		logs:    db.NewMockAuditLogs(t),
		events:  db.NewMockAuditEvents(t),
		outbox:  db.NewMockAuditEventOutbox(t),
		keys:    sign.NewMockCheckpointKeyManager(t),
		users:   db.NewMockUsers(t),
		groups:  db.NewMockGroups(t),
		tx:      db.NewMockTransactions(t),
		piiKeys: db.NewMockAuditPIIKeys(t),
	}

	// An intermediate data key as the no-op secret manager plugin stores it: unencrypted.
	intermediateDataKeys := db.NewMockIntermediateDataKeys(t)
	intermediateDataKeys.On("GetActiveIntermediateDataKey", mock.Anything, db.IntermediateDataKeyUsageAuditPII).Return(&db.IntermediateDataKey{
		ID: "77777777-7777-7777-7777-777777777777", KeyUsage: db.IntermediateDataKeyUsageAuditPII,
		WrappedKey: []byte(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{5}, 32))),
	}, nil).Once()
	m.keyring = audit.NewPIIKeyring(&db.Client{AuditPIIKeys: m.piiKeys, IntermediateDataKeys: intermediateDataKeys}, &secret.NoopManager{}, "")
	require.NoError(t, m.keyring.Load(context.Background()))

	testLogger, _ := logger.NewForTest()
	svc := NewService(testLogger, &db.Client{
		AuditLogs:        m.logs,
		AuditEvents:      m.events,
		AuditEventOutbox: m.outbox,
		Users:            m.users,
		Groups:           m.groups,
		Transactions:     m.tx,
	}, store, m.keys, m.keyring)

	return svc, m, auth.WithCaller(context.Background(), m.caller)
}

// openLog is the root's open log, published at 700 of 710 sequenced positions.
func openLog() *models.AuditLog {
	return &models.AuditLog{
		Metadata:      models.ResourceMetadata{ID: logID},
		RootGroupID:   ptr(rootID),
		Size:          710,
		PublishedSize: 700,
		PublishedAt:   ptr(time.Now().UTC().Add(-10 * time.Second)),
	}
}

// asRootViewer makes the caller a member of the root group.
func asRootViewer(m *mocks) {
	m.caller.On("IsAdminModeActivated", mock.Anything).Return(false).Maybe()
	m.caller.On("RequirePermission", mock.Anything, models.ViewGroupPermission, mock.Anything).Return(nil).Maybe()
}

// asSubgroupMember makes the caller a member of a subgroup only, who can't view the root group itself.
func asSubgroupMember(m *mocks) {
	m.caller.On("IsAdminModeActivated", mock.Anything).Return(false).Maybe()
	m.caller.On("RequirePermission", mock.Anything, models.ViewGroupPermission, mock.Anything).
		Return(errors.New("not found", errors.WithErrorCode(errors.ENotFound))).Maybe()
}

// asOutsider makes the caller a member of another tenant.
func asOutsider(m *mocks) {
	m.caller.On("IsAdminModeActivated", mock.Anything).Return(false).Maybe()
	m.caller.On("RequirePermission", mock.Anything, models.ViewGroupPermission, mock.Anything).
		Return(errors.New("forbidden", errors.WithErrorCode(errors.EForbidden))).Maybe()
}

func withLog(m *mocks, log *models.AuditLog) {
	m.logs.On("GetAuditLogByID", mock.Anything, logID).Return(log, nil).Maybe()
}

func TestGetCheckpoint(t *testing.T) {
	p := publishLog(t, 300, 700)

	t.Run("returns the latest checkpoint", func(t *testing.T) {
		svc, m, ctx := newTestService(t, p.store)
		asRootViewer(m)
		withLog(m, openLog())

		signed, err := svc.GetCheckpoint(ctx, logID, nil)
		require.NoError(t, err)

		latest, err := audittlog.OpenCheckpoint(signed, p.verifiers)
		require.NoError(t, err)
		assert.Equal(t, int64(700), latest.Size, "the latest published checkpoint, not the database head")
	})

	t.Run("nothing published yet", func(t *testing.T) {
		svc, m, ctx := newTestService(t, p.store)
		asRootViewer(m)
		unpublished := openLog()
		unpublished.PublishedSize = 0
		withLog(m, unpublished)

		_, err := svc.GetCheckpoint(ctx, logID, nil)
		assert.Equal(t, errors.ENotFound, errors.ErrorCode(err))
	})

	t.Run("another tenant's member is denied", func(t *testing.T) {
		svc, m, ctx := newTestService(t, p.store)
		asOutsider(m)
		withLog(m, openLog())

		_, err := svc.GetCheckpoint(ctx, logID, nil)
		assert.Equal(t, errors.EForbidden, errors.ErrorCode(err))
	})
}

func TestLogLookupAndAccess(t *testing.T) {
	p := publishLog(t, 300, 700)

	const subgroupID = "22222222-2222-2222-2222-222222222222"
	rootGroup := &models.Group{Metadata: models.ResourceMetadata{ID: rootID}, Name: "root", FullPath: "root"}
	subgroup := &models.Group{Metadata: models.ResourceMetadata{ID: subgroupID}, Name: "sub", FullPath: "root/sub", ParentID: rootID}

	t.Run("a root group resolves to its open log", func(t *testing.T) {
		svc, m, ctx := newTestService(t, p.store)
		asRootViewer(m)
		m.groups.On("GetGroupByID", mock.Anything, rootID).Return(rootGroup, nil).Once()
		m.logs.On("GetAuditLogForRoot", mock.Anything, ptr(rootID)).Return(openLog(), nil).Once()

		log, err := svc.GetGroupAuditLog(ctx, rootID)
		require.NoError(t, err)
		assert.Equal(t, logID, log.Metadata.ID)
	})

	t.Run("a subgroup resolves to its root's open log", func(t *testing.T) {
		svc, m, ctx := newTestService(t, p.store)
		asRootViewer(m)
		m.groups.On("GetGroupByID", mock.Anything, subgroupID).Return(subgroup, nil).Once()
		m.groups.On("GetGroupByTRN", mock.Anything, "trn:group:root").Return(rootGroup, nil).Once()
		m.logs.On("GetAuditLogForRoot", mock.Anything, ptr(rootID)).Return(openLog(), nil).Once()

		log, err := svc.GetGroupAuditLog(ctx, subgroupID)
		require.NoError(t, err)
		assert.Equal(t, logID, log.Metadata.ID)
	})

	t.Run("a subgroup member can't look up the root's log", func(t *testing.T) {
		svc, m, ctx := newTestService(t, p.store)
		asSubgroupMember(m)
		m.groups.On("GetGroupByID", mock.Anything, subgroupID).Return(subgroup, nil).Once()
		m.groups.On("GetGroupByTRN", mock.Anything, "trn:group:root").Return(rootGroup, nil).Once()
		m.logs.On("GetAuditLogForRoot", mock.Anything, ptr(rootID)).Return(openLog(), nil).Once()

		_, err := svc.GetGroupAuditLog(ctx, subgroupID)
		assert.Equal(t, errors.EForbidden, errors.ErrorCode(err))
	})

	t.Run("the lookup never returns a closed log", func(t *testing.T) {
		svc, m, ctx := newTestService(t, p.store)
		asRootViewer(m)
		closed := openLog()
		closed.ClosedAt = ptr(time.Now())
		m.groups.On("GetGroupByID", mock.Anything, rootID).Return(rootGroup, nil).Once()
		m.logs.On("GetAuditLogForRoot", mock.Anything, ptr(rootID)).Return(closed, nil).Once()

		_, err := svc.GetGroupAuditLog(ctx, rootID)
		assert.Equal(t, errors.EForbidden, errors.ErrorCode(err))
	})

	t.Run("a group that doesn't exist is denied to tenants and reported missing to admins", func(t *testing.T) {
		svc, m, ctx := newTestService(t, p.store)
		asRootViewer(m)
		m.groups.On("GetGroupByID", mock.Anything, subgroupID).Return(nil, nil).Once()

		_, err := svc.GetGroupAuditLog(ctx, subgroupID)
		assert.Equal(t, errors.EForbidden, errors.ErrorCode(err))

		svc, m, ctx = newTestService(t, p.store)
		m.caller.On("IsAdminModeActivated", mock.Anything).Return(true)
		m.groups.On("GetGroupByID", mock.Anything, subgroupID).Return(nil, nil).Once()

		_, err = svc.GetGroupAuditLog(ctx, subgroupID)
		assert.Equal(t, errors.ENotFound, errors.ErrorCode(err))
	})

	t.Run("the system log is for admins only", func(t *testing.T) {
		system := openLog()
		system.RootGroupID = nil

		svc, m, ctx := newTestService(t, p.store)
		m.caller.On("IsAdminModeActivated", mock.Anything).Return(true)
		m.logs.On("GetAuditLogForRoot", mock.Anything, (*string)(nil)).Return(system, nil).Once()

		log, err := svc.GetSystemAuditLog(ctx)
		require.NoError(t, err)
		assert.Equal(t, logID, log.Metadata.ID)

		svc, m, ctx = newTestService(t, p.store)
		asRootViewer(m)
		m.logs.On("GetAuditLogForRoot", mock.Anything, (*string)(nil)).Return(system, nil).Once()

		_, err = svc.GetSystemAuditLog(ctx)
		assert.Equal(t, errors.EForbidden, errors.ErrorCode(err))
	})

	t.Run("a log that doesn't exist is denied, not reported missing, to tenants", func(t *testing.T) {
		svc, m, ctx := newTestService(t, p.store)
		asRootViewer(m)
		m.logs.On("GetAuditLogByID", mock.Anything, otherLogID).Return(nil, nil).Once()

		_, err := svc.GetCheckpoint(ctx, otherLogID, nil)
		assert.Equal(t, errors.EForbidden, errors.ErrorCode(err))
	})

	t.Run("admins learn that a log doesn't exist, and can read closed logs and the system log", func(t *testing.T) {
		svc, m, ctx := newTestService(t, p.store)
		m.caller.On("IsAdminModeActivated", mock.Anything).Return(true)
		m.logs.On("GetAuditLogByID", mock.Anything, otherLogID).Return(nil, nil).Once()

		_, err := svc.GetCheckpoint(ctx, otherLogID, nil)
		assert.Equal(t, errors.ENotFound, errors.ErrorCode(err))

		closed := openLog()
		closed.ClosedAt = ptr(time.Now())
		m.logs.On("GetAuditLogByID", mock.Anything, logID).Return(closed, nil).Once()
		_, err = svc.GetCheckpoint(ctx, logID, nil)
		require.NoError(t, err)

		system := openLog()
		system.RootGroupID = nil
		m.logs.On("GetAuditLogByID", mock.Anything, logID).Return(system, nil).Once()
		_, err = svc.GetCheckpoint(ctx, logID, nil)
		require.NoError(t, err)
	})

	t.Run("tenants can't read the system log or closed logs", func(t *testing.T) {
		system := openLog()
		system.RootGroupID = nil
		closed := openLog()
		closed.ClosedAt = ptr(time.Now())

		for _, log := range []*models.AuditLog{system, closed} {
			svc, m, ctx := newTestService(t, p.store)
			asRootViewer(m)
			m.logs.On("GetAuditLogByID", mock.Anything, logID).Return(log, nil).Once()

			_, err := svc.GetCheckpoint(ctx, logID, nil)
			assert.Equal(t, errors.EForbidden, errors.ErrorCode(err))
		}
	})

	t.Run("subgroup members can't read any of the root's log", func(t *testing.T) {
		svc, m, ctx := newTestService(t, p.store)
		asSubgroupMember(m)
		withLog(m, openLog())

		_, err := svc.GetCheckpoint(ctx, logID, nil)
		assert.Equal(t, errors.EForbidden, errors.ErrorCode(err), "not ENotFound, which would confirm the log exists")
		_, err = svc.GetCheckpoint(ctx, logID, ptr(int64(300)))
		assert.Equal(t, errors.EForbidden, errors.ErrorCode(err))
		_, err = svc.GetConsistencyProof(ctx, logID, 1, 300)
		assert.Equal(t, errors.EForbidden, errors.ErrorCode(err))
		_, err = svc.GetInclusionProof(ctx, &GetInclusionProofInput{AuditLogID: logID, EventID: ptr(eventID), TreeSize: 700})
		assert.Equal(t, errors.EForbidden, errors.ErrorCode(err))
		_, err = svc.GetLogEntries(ctx, &GetLogEntriesInput{AuditLogID: logID, TreeSize: 700})
		assert.Equal(t, errors.EForbidden, errors.ErrorCode(err))
		_, err = svc.GetRangeProof(ctx, &GetRangeProofInput{AuditLogID: logID, Start: 0, End: 10, TreeSize: 700})
		assert.Equal(t, errors.EForbidden, errors.ErrorCode(err))
		_, err = svc.GetInclusionProof(ctx, &GetInclusionProofInput{AuditLogID: logID, LeafIndex: ptr(int64(5)), TreeSize: 700})
		assert.Equal(t, errors.EForbidden, errors.ErrorCode(err))
	})
}

func TestGetCheckpointAtSizeAndConsistency(t *testing.T) {
	p := publishLog(t, 300, 700)
	svc, m, ctx := newTestService(t, p.store)
	asRootViewer(m)
	withLog(m, openLog())

	signed, err := svc.GetCheckpoint(ctx, logID, ptr(int64(300)))
	require.NoError(t, err)
	checkpoint, err := audittlog.OpenCheckpoint(signed, p.verifiers)
	require.NoError(t, err)
	assert.Equal(t, int64(300), checkpoint.Size)

	_, err = svc.GetCheckpoint(ctx, logID, ptr(int64(500)))
	assert.Equal(t, errors.ENotFound, errors.ErrorCode(err), "no checkpoint was signed at 500")
	_, err = svc.GetCheckpoint(ctx, logID, ptr(int64(701)))
	assert.Equal(t, errors.EOutOfRange, errors.ErrorCode(err))
	_, err = svc.GetCheckpoint(ctx, logID, ptr(int64(0)))
	assert.Equal(t, errors.EInvalid, errors.ErrorCode(err))

	proof, err := svc.GetConsistencyProof(ctx, logID, 120, 700)
	require.NoError(t, err)
	// A client holding a checkpoint at any size can check it; here the root at 120 is computed independently.
	root120, err := tlog.TreeHash(120, tlog.TileHashReader(p.checkpoints[700].Tree(), audittlog.NewObjectStoreTileReader(ctx, p.store, logID)))
	require.NoError(t, err)
	require.NoError(t, tlog.CheckTree(proof.Hashes, 700, p.checkpoints[700].Root, 120, root120))

	proof, err = svc.GetConsistencyProof(ctx, logID, 700, 700)
	require.NoError(t, err)
	assert.Empty(t, proof.Hashes, "equal sizes need no hashes")

	_, err = svc.GetConsistencyProof(ctx, logID, 701, 700)
	assert.Equal(t, errors.EInvalid, errors.ErrorCode(err))
	_, err = svc.GetConsistencyProof(ctx, logID, 1, 800)
	assert.Equal(t, errors.EOutOfRange, errors.ErrorCode(err))
}

func TestGetInclusionProof(t *testing.T) {
	p := publishLog(t, 300, 700)
	event := &models.AuditEvent{Metadata: models.ResourceMetadata{ID: eventID}, LogID: logID, LogIndex: 400}

	t.Run("by leaf index", func(t *testing.T) {
		svc, m, ctx := newTestService(t, p.store)
		asRootViewer(m)
		withLog(m, openLog())

		result, err := svc.GetInclusionProof(ctx, &GetInclusionProofInput{AuditLogID: logID, LeafIndex: ptr(int64(123)), TreeSize: 300})
		require.NoError(t, err)
		require.Nil(t, result.ExpectedPublishTime)
		require.NoError(t, tlog.CheckRecord(result.Hashes, 300, p.checkpoints[300].Root, 123, p.leaf(123)))

		_, err = svc.GetInclusionProof(ctx, &GetInclusionProofInput{AuditLogID: logID, LeafIndex: ptr(int64(300)), TreeSize: 300})
		assert.Equal(t, errors.EInvalid, errors.ErrorCode(err))
		_, err = svc.GetInclusionProof(ctx, &GetInclusionProofInput{AuditLogID: logID, TreeSize: 300})
		assert.Equal(t, errors.EInvalid, errors.ErrorCode(err), "neither leaf index nor event ID")
	})

	t.Run("by event ID", func(t *testing.T) {
		svc, m, ctx := newTestService(t, p.store)
		asRootViewer(m)
		withLog(m, openLog())
		m.events.On("GetAuditEventByID", mock.Anything, eventID).Return(event, nil)

		result, err := svc.GetInclusionProof(ctx, &GetInclusionProofInput{AuditLogID: logID, EventID: ptr(eventID), TreeSize: 700})
		require.NoError(t, err)
		assert.Equal(t, int64(400), result.LeafIndex)
		require.NoError(t, tlog.CheckRecord(result.Hashes, 700, p.checkpoints[700].Root, 400, p.leaf(400)))

		// At an older checkpoint the event isn't covered yet; the latest checkpoint already covers it.
		pending, err := svc.GetInclusionProof(ctx, &GetInclusionProofInput{AuditLogID: logID, EventID: ptr(eventID), TreeSize: 300})
		require.NoError(t, err)
		require.NotNil(t, pending.ExpectedPublishTime)
		assert.WithinDuration(t, time.Now(), *pending.ExpectedPublishTime, 5*time.Second)
	})

	t.Run("a sequenced event not yet published is pending until the next checkpoint", func(t *testing.T) {
		svc, m, ctx := newTestService(t, p.store)
		asRootViewer(m)
		log := openLog()
		withLog(m, log)
		m.events.On("GetAuditEventByID", mock.Anything, eventID).Return(&models.AuditEvent{LogID: logID, LogIndex: 705}, nil)

		result, err := svc.GetInclusionProof(ctx, &GetInclusionProofInput{AuditLogID: logID, EventID: ptr(eventID), TreeSize: 700})
		require.NoError(t, err)
		require.NotNil(t, result.ExpectedPublishTime)
		assert.WithinDuration(t, log.PublishedAt.Add(audit.CheckpointInterval), *result.ExpectedPublishTime, time.Second)
	})

	t.Run("a queued event is pending", func(t *testing.T) {
		svc, m, ctx := newTestService(t, p.store)
		asRootViewer(m)
		withLog(m, openLog())
		m.events.On("GetAuditEventByID", mock.Anything, eventID).Return(nil, nil)
		m.outbox.On("GetOutboxEventByID", mock.Anything, eventID).Return(&db.AuditOutboxEvent{EventID: eventID, RootGroupID: ptr(rootID)}, nil)
		m.logs.On("GetAuditLogForRoot", mock.Anything, ptr(rootID)).Return(openLog(), nil).Once()

		result, err := svc.GetInclusionProof(ctx, &GetInclusionProofInput{AuditLogID: logID, EventID: ptr(eventID), TreeSize: 700})
		require.NoError(t, err)
		assert.NotNil(t, result.ExpectedPublishTime)
	})

	t.Run("an event queued for the root's newer log isn't found in its closed log", func(t *testing.T) {
		svc, m, ctx := newTestService(t, p.store)
		m.caller.On("IsAdminModeActivated", mock.Anything).Return(true)
		closed := openLog()
		closed.ClosedAt = ptr(time.Now())
		withLog(m, closed)
		newer := openLog()
		newer.Metadata.ID = otherLogID
		m.events.On("GetAuditEventByID", mock.Anything, eventID).Return(nil, nil)
		m.outbox.On("GetOutboxEventByID", mock.Anything, eventID).Return(&db.AuditOutboxEvent{EventID: eventID, RootGroupID: ptr(rootID)}, nil)
		m.logs.On("GetAuditLogForRoot", mock.Anything, ptr(rootID)).Return(newer, nil).Once()

		_, err := svc.GetInclusionProof(ctx, &GetInclusionProofInput{AuditLogID: logID, EventID: ptr(eventID), TreeSize: 700})
		assert.Equal(t, errors.ENotFound, errors.ErrorCode(err))
	})

	t.Run("an event in another log, or none, isn't found", func(t *testing.T) {
		svc, m, ctx := newTestService(t, p.store)
		asRootViewer(m)
		withLog(m, openLog())
		m.events.On("GetAuditEventByID", mock.Anything, eventID).Return(&models.AuditEvent{LogID: otherLogID, LogIndex: 5}, nil).Once()

		_, err := svc.GetInclusionProof(ctx, &GetInclusionProofInput{AuditLogID: logID, EventID: ptr(eventID), TreeSize: 700})
		assert.Equal(t, errors.ENotFound, errors.ErrorCode(err))

		m.events.On("GetAuditEventByID", mock.Anything, eventID).Return(nil, nil).Once()
		m.outbox.On("GetOutboxEventByID", mock.Anything, eventID).Return(nil, nil).Once()
		_, err = svc.GetInclusionProof(ctx, &GetInclusionProofInput{AuditLogID: logID, EventID: ptr(eventID), TreeSize: 700})
		assert.Equal(t, errors.ENotFound, errors.ErrorCode(err))
	})
}

func TestGetRangeProof(t *testing.T) {
	p := publishLog(t, 300, 700)
	svc, m, ctx := newTestService(t, p.store)
	asRootViewer(m)
	withLog(m, openLog())

	for _, r := range [][2]int64{{100, 200}, {0, 700}, {0, 0}, {699, 700}, {256, 512}} {
		proof, err := svc.GetRangeProof(ctx, &GetRangeProofInput{AuditLogID: logID, Start: r[0], End: r[1], TreeSize: 700})
		require.NoError(t, err)

		leaves := make([]tlog.Hash, 0, r[1]-r[0])
		for i := r[0]; i < r[1]; i++ {
			leaves = append(leaves, p.leaf(i))
		}
		root, err := audittlog.RangeRoot(r[0], r[1], 700, proof.LeftHashes, leaves, proof.RightHashes)
		require.NoError(t, err)
		assert.Equal(t, p.checkpoints[700].Root, root, "range %v", r)
	}

	_, err := svc.GetRangeProof(ctx, &GetRangeProofInput{AuditLogID: logID, Start: 10, End: 5, TreeSize: 700})
	assert.Equal(t, errors.EInvalid, errors.ErrorCode(err))
	_, err = svc.GetRangeProof(ctx, &GetRangeProofInput{AuditLogID: logID, Start: 10, End: 701, TreeSize: 700})
	assert.Equal(t, errors.EInvalid, errors.ErrorCode(err))
}

func TestTamperedTilesAreUnavailable(t *testing.T) {
	p := publishLog(t, 300)
	ctx := context.Background()

	// Replace the partial tile holding leaves 256..299.
	path := audittlog.TilePath(logID, tlog.Tile{H: 8, L: 0, N: 1, W: 44})
	require.NoError(t, p.store.UploadObject(ctx, path, bytes.NewReader(make([]byte, 44*tlog.HashSize))))

	svc, m, sctx := newTestService(t, p.store)
	asRootViewer(m)
	log := openLog()
	log.PublishedSize = 300
	withLog(m, log)

	_, err := svc.GetInclusionProof(sctx, &GetInclusionProofInput{AuditLogID: logID, LeafIndex: ptr(int64(280)), TreeSize: 300})
	assert.Equal(t, errors.EServiceUnavailable, errors.ErrorCode(err), "a tile that doesn't match the signed root never yields a proof")
}

// eventRows returns sequenced events [start, end) as the database returns them, ascending or newest first.
func eventRows(start, end int64, size int) []models.AuditEvent {
	rows := []models.AuditEvent{}
	for i := start; i < end; i++ {
		rows = append(rows, models.AuditEvent{LogIndex: i, EventBytes: bytes.Repeat([]byte("x"), size)})
	}
	return rows
}

func TestGetLogEntries(t *testing.T) {
	p := publishLog(t, 300, 700)

	t.Run("reads forward from the oldest retained index", func(t *testing.T) {
		svc, m, ctx := newTestService(t, p.store)
		asRootViewer(m)
		withLog(m, openLog())
		m.events.On("GetOldestRetainedIndex", mock.Anything, logID).Return(ptr(int64(50)), nil)
		m.events.On("GetAuditEventRange", mock.Anything, logID, int64(50), int64(700), 2).Return(eventRows(50, 52, 10), nil).Once()

		result, err := svc.GetLogEntries(ctx, &GetLogEntriesInput{AuditLogID: logID, TreeSize: 700, Limit: ptr(2)})
		require.NoError(t, err)
		assert.Equal(t, int64(50), result.OldestRetainedIndex)
		require.Len(t, result.Entries, 2)
		assert.Equal(t, []int64{50, 51}, []int64{result.Entries[0].LogIndex, result.Entries[1].LogIndex})

		// The next page starts after the last entry.
		m.events.On("GetAuditEventRange", mock.Anything, logID, int64(52), int64(700), 2).Return(eventRows(52, 54, 10), nil).Once()
		next, err := svc.GetLogEntries(ctx, &GetLogEntriesInput{AuditLogID: logID, TreeSize: 700, Limit: ptr(2), StartIndex: ptr(int64(52))})
		require.NoError(t, err)
		assert.Equal(t, int64(52), next.Entries[0].LogIndex)
	})

	t.Run("a start index below the oldest retained one is raised to it", func(t *testing.T) {
		svc, m, ctx := newTestService(t, p.store)
		asRootViewer(m)
		withLog(m, openLog())
		m.events.On("GetOldestRetainedIndex", mock.Anything, logID).Return(ptr(int64(50)), nil)
		m.events.On("GetAuditEventRange", mock.Anything, logID, int64(600), int64(700), 100).Return(eventRows(600, 700, 10), nil).Once()

		result, err := svc.GetLogEntries(ctx, &GetLogEntriesInput{AuditLogID: logID, TreeSize: 700, StartIndex: ptr(int64(600))})
		require.NoError(t, err)
		assert.Len(t, result.Entries, 100, "the default limit")

		m.events.On("GetAuditEventRange", mock.Anything, logID, int64(50), int64(700), 100).Return(eventRows(50, 150, 10), nil).Once()
		result, err = svc.GetLogEntries(ctx, &GetLogEntriesInput{AuditLogID: logID, TreeSize: 700, StartIndex: ptr(int64(10))})
		require.NoError(t, err)
		assert.Equal(t, int64(50), result.Entries[0].LogIndex)
	})

	t.Run("a page stops early at the size cap", func(t *testing.T) {
		svc, m, ctx := newTestService(t, p.store)
		asRootViewer(m)
		withLog(m, openLog())
		m.events.On("GetOldestRetainedIndex", mock.Anything, logID).Return(ptr(int64(0)), nil)
		m.events.On("GetAuditEventRange", mock.Anything, logID, int64(0), int64(700), 100).Return(eventRows(0, 100, 64<<10), nil).Once()

		result, err := svc.GetLogEntries(ctx, &GetLogEntriesInput{AuditLogID: logID, TreeSize: 700})
		require.NoError(t, err)
		assert.Len(t, result.Entries, 64, "64 events of 64 KiB fill 4 MiB")
	})

	t.Run("a start at the tree size is empty", func(t *testing.T) {
		svc, m, ctx := newTestService(t, p.store)
		asRootViewer(m)
		withLog(m, openLog())
		m.events.On("GetOldestRetainedIndex", mock.Anything, logID).Return(ptr(int64(0)), nil)

		result, err := svc.GetLogEntries(ctx, &GetLogEntriesInput{AuditLogID: logID, TreeSize: 700, StartIndex: ptr(int64(700))})
		require.NoError(t, err)
		assert.Empty(t, result.Entries, "the client has read up to its tree size")
	})

	t.Run("every body expired", func(t *testing.T) {
		svc, m, ctx := newTestService(t, p.store)
		asRootViewer(m)
		withLog(m, openLog())
		m.events.On("GetOldestRetainedIndex", mock.Anything, logID).Return(nil, nil)

		result, err := svc.GetLogEntries(ctx, &GetLogEntriesInput{AuditLogID: logID, TreeSize: 700})
		require.NoError(t, err)
		assert.Empty(t, result.Entries)
		assert.Equal(t, int64(710), result.OldestRetainedIndex, "the log's size when it has no rows")
	})

	t.Run("a limit out of range", func(t *testing.T) {
		svc, m, ctx := newTestService(t, p.store)
		asRootViewer(m)
		withLog(m, openLog())

		for _, limit := range []int{0, 101} {
			_, err := svc.GetLogEntries(ctx, &GetLogEntriesInput{AuditLogID: logID, TreeSize: 700, Limit: ptr(limit)})
			assert.Equal(t, errors.EInvalid, errors.ErrorCode(err), "limit %d", limit)
		}
	})

	t.Run("a tree size above the published one is out of range", func(t *testing.T) {
		svc, m, ctx := newTestService(t, p.store)
		asRootViewer(m)
		withLog(m, openLog())

		_, err := svc.GetLogEntries(ctx, &GetLogEntriesInput{AuditLogID: logID, TreeSize: 705})
		assert.Equal(t, errors.EOutOfRange, errors.ErrorCode(err))
	})
}

func TestVerifyEvent(t *testing.T) {
	verify := func(t *testing.T, p *published, event *models.AuditEvent, verifiers note.Verifiers) (*EventVerification, error) {
		svc, m, ctx := newTestService(t, p.store)
		asRootViewer(m)
		withLog(m, openLog())
		m.events.On("GetAuditEventByID", mock.Anything, eventID).Return(event, nil)
		m.keys.On("Verifiers", mock.Anything).Return(verifiers, nil).Maybe()
		return svc.VerifyEvent(ctx, eventID)
	}

	t.Run("an event in the latest checkpoint verifies", func(t *testing.T) {
		p := publishLog(t, 300, 700)

		result, err := verify(t, p, p.storedEvent(400), p.verifiers)
		require.NoError(t, err)
		assert.True(t, result.Verified, result.Failure)
		assert.Equal(t, int64(700), result.TreeSize)
		assert.Equal(t, p.checkpoints[700].Timestamp, result.SignedAt)
	})

	t.Run("an event past the latest checkpoint has nothing to verify yet", func(t *testing.T) {
		p := publishLog(t, 300, 700)
		event := p.storedEvent(400)
		event.LogIndex = 705

		result, err := verify(t, p, event, p.verifiers)
		require.NoError(t, err)
		assert.Nil(t, result)
	})

	t.Run("an event row changed after publishing doesn't verify", func(t *testing.T) {
		p := publishLog(t, 300, 700)

		changed := p.storedEvent(400)
		changed.EventBytes = []byte(`{"event_id":"forged"}`)
		result, err := verify(t, p, changed, p.verifiers)
		require.NoError(t, err)
		assert.False(t, result.Verified)
		assert.Contains(t, result.Failure, "don't hash to its recorded event hash")

		// Rewriting the recorded hash with the bytes doesn't help: the leaf isn't in the signed tree.
		sum := sha256.Sum256(changed.EventBytes)
		changed.EventHash = sum[:]
		result, err = verify(t, p, changed, p.verifiers)
		require.NoError(t, err)
		assert.False(t, result.Verified)
		assert.Contains(t, result.Failure, "aren't at its position")
	})

	t.Run("a changed tile doesn't verify", func(t *testing.T) {
		p := publishLog(t, 300)
		// Replace the partial tile holding leaves 256..299.
		path := audittlog.TilePath(logID, tlog.Tile{H: 8, L: 0, N: 1, W: 44})
		require.NoError(t, p.store.UploadObject(context.Background(), path, bytes.NewReader(make([]byte, 44*tlog.HashSize))))

		svc, m, ctx := newTestService(t, p.store)
		asRootViewer(m)
		log := openLog()
		log.PublishedSize = 300
		withLog(m, log)
		m.events.On("GetAuditEventByID", mock.Anything, eventID).Return(p.storedEvent(280), nil)
		m.keys.On("Verifiers", mock.Anything).Return(p.verifiers, nil)

		result, err := svc.VerifyEvent(ctx, eventID)
		require.NoError(t, err)
		assert.False(t, result.Verified)
		assert.Contains(t, result.Failure, "tiles don't match its checkpoint")
	})

	t.Run("a checkpoint signed by no checkpoint key doesn't verify", func(t *testing.T) {
		p := publishLog(t, 300, 700)
		_, otherKey, err := note.GenerateKey(rand.Reader, audittlog.KeyName("key-2"))
		require.NoError(t, err)
		other, err := note.NewVerifier(otherKey)
		require.NoError(t, err)

		result, err := verify(t, p, p.storedEvent(400), note.VerifierList(other))
		require.NoError(t, err)
		assert.False(t, result.Verified)
		assert.Contains(t, result.Failure, "checkpoint doesn't verify")
	})

	t.Run("only those who can read the log can verify its events", func(t *testing.T) {
		p := publishLog(t, 300, 700)
		svc, m, ctx := newTestService(t, p.store)
		asSubgroupMember(m)
		withLog(m, openLog())
		m.events.On("GetAuditEventByID", mock.Anything, eventID).Return(p.storedEvent(400), nil)

		_, err := svc.VerifyEvent(ctx, eventID)
		assert.Equal(t, errors.EForbidden, errors.ErrorCode(err))
	})

	t.Run("an unknown event is refused as a log the caller can't read", func(t *testing.T) {
		p := publishLog(t, 300)
		svc, m, ctx := newTestService(t, p.store)
		asRootViewer(m)
		m.events.On("GetAuditEventByID", mock.Anything, eventID).Return(nil, nil)

		_, err := svc.VerifyEvent(ctx, eventID)
		assert.Equal(t, errors.EForbidden, errors.ErrorCode(err))
	})
}

// rowsWithout returns rows for [start, end) in read order, leaving out the positions in skip.
func rowsWithout(start, end int64, skip ...[2]int64) []models.AuditEvent {
	var rows []models.AuditEvent
	for _, row := range eventRows(start, end, 10) {
		kept := true
		for _, r := range skip {
			if row.LogIndex >= r[0] && row.LogIndex < r[1] {
				kept = false
			}
		}
		if kept {
			rows = append(rows, row)
		}
	}
	return rows
}

// lostIndexes returns the log indexes of the lost entries, checking each one carries its leaf from the tiles.
func lostIndexes(t *testing.T, p *published, entries []LogEntry) []int64 {
	t.Helper()
	lost := []int64{}
	for _, entry := range entries {
		if entry.LostLeafHash != nil {
			assert.Nil(t, entry.EventBytes)
			assert.Equal(t, p.leaf(entry.LogIndex), *entry.LostLeafHash, "position %d", entry.LogIndex)
			lost = append(lost, entry.LogIndex)
		}
	}
	return lost
}

func span(start, end int64) []int64 {
	out := []int64{}
	for i := start; i < end; i++ {
		out = append(out, i)
	}
	return out
}

func TestGetLogEntriesLostPositions(t *testing.T) {
	p := publishLog(t, 300, 700)

	setup := func(t *testing.T) (Service, *mocks, context.Context) {
		svc, m, ctx := newTestService(t, p.store)
		asRootViewer(m)
		withLog(m, openLog())
		m.events.On("GetOldestRetainedIndex", mock.Anything, logID).Return(ptr(int64(0)), nil)
		return svc, m, ctx
	}

	t.Run("a hole between rows is filled with lost entries carrying their leaves", func(t *testing.T) {
		svc, m, ctx := setup(t)
		m.events.On("GetAuditEventRange", mock.Anything, logID, int64(600), int64(700), 100).
			Return(rowsWithout(600, 700, [2]int64{650, 660}), nil)

		result, err := svc.GetLogEntries(ctx, &GetLogEntriesInput{AuditLogID: logID, TreeSize: 700, StartIndex: ptr(int64(600))})
		require.NoError(t, err)
		require.Len(t, result.Entries, 100)
		for i, entry := range result.Entries {
			assert.Equal(t, int64(600+i), entry.LogIndex, "contiguous, in log order")
		}
		assert.Equal(t, span(650, 660), lostIndexes(t, p, result.Entries))
	})

	t.Run("positions after the last row up to the tree size are lost", func(t *testing.T) {
		svc, m, ctx := setup(t)
		m.events.On("GetAuditEventRange", mock.Anything, logID, int64(600), int64(700), 100).
			Return(rowsWithout(600, 690), nil)

		result, err := svc.GetLogEntries(ctx, &GetLogEntriesInput{AuditLogID: logID, TreeSize: 700, StartIndex: ptr(int64(600))})
		require.NoError(t, err)
		require.Len(t, result.Entries, 100)
		assert.Equal(t, span(690, 700), lostIndexes(t, p, result.Entries))
	})

	t.Run("lost entries count toward the page size", func(t *testing.T) {
		svc, m, ctx := setup(t)
		m.events.On("GetAuditEventRange", mock.Anything, logID, int64(600), int64(700), 2).
			Return(rowsWithout(610, 612), nil)

		result, err := svc.GetLogEntries(ctx, &GetLogEntriesInput{AuditLogID: logID, TreeSize: 700, StartIndex: ptr(int64(600)), Limit: ptr(2)})
		require.NoError(t, err)
		assert.Equal(t, span(600, 602), lostIndexes(t, p, result.Entries))

		// The next page continues after the last lost position.
		m.events.On("GetAuditEventRange", mock.Anything, logID, int64(602), int64(700), 2).
			Return(rowsWithout(610, 612), nil)
		next, err := svc.GetLogEntries(ctx, &GetLogEntriesInput{AuditLogID: logID, TreeSize: 700, StartIndex: ptr(int64(602)), Limit: ptr(2)})
		require.NoError(t, err)
		assert.Equal(t, span(602, 604), lostIndexes(t, p, next.Entries))
	})
}

// adminUserCaller is a system admin with admin mode active, as recovery requires; the audit event records it as
// the actor.
func adminUserCaller(m *mocks) auth.Caller {
	expires := time.Now().UTC().Add(time.Hour)
	admin := &models.User{
		Metadata: models.ResourceMetadata{ID: adminUserID}, Username: "admin", Email: "admin@example.com",
		Admin: true, AdminModeExpiration: &expires,
	}
	m.users.On("GetUserByID", mock.Anything, admin.Metadata.ID).Return(admin, nil).Maybe()
	return auth.NewUserCaller(admin, nil, &db.Client{Users: m.users}, nil, ptr("6a1e3c52-9f0d-4b8e-a7c1-2d4f5e6a7b8c"))
}

const adminUserID = "1f6b9a20-3c4d-4e5f-8a9b-0c1d2e3f4a5b"

// restoredLog is the log as a restore left it: rows up to 650, published at 300 in the database, while the
// object store has checkpoints up to 700.
func restoredLog() *models.AuditLog {
	return &models.AuditLog{
		Metadata:      models.ResourceMetadata{ID: logID},
		RootGroupID:   ptr(rootID),
		Size:          650,
		PublishedSize: 300,
		PublishedAt:   ptr(time.UnixMilli(300_000).UTC()),
	}
}

func TestRecoverAuditLog(t *testing.T) {
	t.Run("moves the head to the published checkpoint and appends audit_log.recovered after the lost positions", func(t *testing.T) {
		p := publishLog(t, 300, 700)

		svc, m, _ := newTestService(t, p.store)
		ctx := auth.WithCaller(context.Background(), adminUserCaller(m))
		log := restoredLog()
		withLog(m, log)
		m.keys.On("Verifiers", mock.Anything).Return(p.verifiers, nil)

		m.tx.On("BeginTx", mock.Anything).Return(ctx, nil)
		m.tx.On("RollbackTx", mock.Anything).Return(nil)
		m.tx.On("CommitTx", mock.Anything).Return(nil)

		// The admin has no data key yet, as after a restore that lost it, so one is created.
		var stored []db.AuditPIIKey
		m.piiKeys.On("GetLiveKeys", mock.Anything, []string{adminUserID}).Return(func(context.Context, []string) ([]db.AuditPIIKey, error) {
			return stored, nil
		})
		m.piiKeys.On("CreateKey", mock.Anything, mock.Anything).Return(func(_ context.Context, key *db.AuditPIIKey) (*db.AuditPIIKey, error) {
			created := *key
			created.ID = "d0d0d0d0-d0d0-4d0d-8d0d-d0d0d0d0d0d0"
			stored = []db.AuditPIIKey{created}
			return &created, nil
		}).Once()

		moved := &models.AuditLog{Metadata: log.Metadata, RootGroupID: log.RootGroupID, Size: 700, PublishedSize: 700}
		m.logs.On("RecoverAuditLogHead", mock.Anything, log, int64(700), mock.MatchedBy(func(at time.Time) bool {
			return at.Equal(p.checkpoints[700].Timestamp)
		})).Return(moved, nil)

		var appended models.AuditEvent
		m.events.On("AppendAuditEvents", mock.Anything, moved, mock.MatchedBy(func(events []models.AuditEvent) bool {
			if len(events) != 1 {
				return false
			}
			appended = events[0]
			return true
		})).Return(&models.AuditLog{Metadata: log.Metadata, Size: 701, PublishedSize: 700}, nil)

		result, err := svc.RecoverAuditLog(ctx, &RecoverAuditLogInput{AuditLogID: logID})
		require.NoError(t, err)
		assert.Equal(t, int64(650), result.LostStart)
		assert.Equal(t, int64(700), result.LostEnd)
		assert.Equal(t, int64(701), result.Log.Size)

		assert.Equal(t, string(audit.ActionAuditLogRecovered), appended.Action)
		event, err := audit.ParseEvent(appended.EventBytes)
		require.NoError(t, err)
		details, err := audit.ParseDetails(event.DetailsSchema, event.Details)
		require.NoError(t, err)
		assert.Equal(t, &audit.LogRecoveredDetails{LostStart: 650, LostEnd: 700}, details)
		assert.Equal(t, rootID, event.RootGroupID)

		require.NotNil(t, event.ActorPII)
		live, err := m.keyring.LiveKeys(ctx, []string{adminUserID})
		require.NoError(t, err)
		pii, err := live[adminUserID].Open(appended.Metadata.ID, adminUserID, event.ActorPII)
		require.NoError(t, err)
		assert.Equal(t, "admin", pii.Username)
		assert.Equal(t, "admin@example.com", pii.Email)
	})

	t.Run("only system admins in admin mode", func(t *testing.T) {
		p := publishLog(t, 300)
		svc, m, ctx := newTestService(t, p.store)
		asRootViewer(m)

		_, err := svc.RecoverAuditLog(ctx, &RecoverAuditLogInput{AuditLogID: logID})
		assert.Equal(t, errors.EForbidden, errors.ErrorCode(err))
	})

	t.Run("refusals that leave the log untouched", func(t *testing.T) {
		otherSigner := func(t *testing.T) note.Signer {
			skey, _, err := note.GenerateKey(rand.Reader, audittlog.KeyName("key-1"))
			require.NoError(t, err)
			signer, err := note.NewSigner(skey)
			require.NoError(t, err)
			return signer
		}

		tests := []struct {
			name     string
			log      *models.AuditLog
			prepare  func(t *testing.T, p *published)
			wantCode errors.CodeType
			wantErr  string
		}{
			{
				name:     "a log whose head isn't behind the store's head",
				log:      &models.AuditLog{Metadata: models.ResourceMetadata{ID: logID}, RootGroupID: ptr(rootID), Size: 710, PublishedSize: 700},
				prepare:  func(*testing.T, *published) {},
				wantCode: errors.EInvalid,
				wantErr:  "nothing to recover",
			},
			{
				name:     "a log whose head reaches the store's head after the restore",
				log:      &models.AuditLog{Metadata: models.ResourceMetadata{ID: logID}, RootGroupID: ptr(rootID), Size: 700, PublishedSize: 300},
				prepare:  func(*testing.T, *published) {},
				wantCode: errors.EInvalid,
				wantErr:  "nothing to recover",
			},
			{
				name: "a store head the log workers haven't finished",
				log:  restoredLog(),
				prepare: func(t *testing.T, p *published) {
					record, err := (&audittlog.Extension{
						Origin: audittlog.Origin(logID), From: 700, Timestamp: time.UnixMilli(1).UTC(), EventHashes: [][]byte{make([]byte, 32)},
					}).Marshal()
					require.NoError(t, err)
					require.NoError(t, p.store.UploadObject(context.Background(), audittlog.ExtensionPath(logID, 700), bytes.NewReader(record)))
				},
				wantCode: errors.EServiceUnavailable,
				wantErr:  "haven't published the object store's head 701",
			},
			{
				name: "a store head checkpoint that doesn't verify",
				log:  restoredLog(),
				prepare: func(t *testing.T, p *published) {
					forged, err := audittlog.SignCheckpoint(p.checkpoints[700], otherSigner(t))
					require.NoError(t, err)
					require.NoError(t, p.store.UploadObject(context.Background(), audittlog.CheckpointPath(logID, 700), bytes.NewReader(forged)))
				},
				wantErr: "doesn't verify",
			},
			{
				name: "a malformed extension record",
				log:  restoredLog(),
				prepare: func(t *testing.T, p *published) {
					require.NoError(t, p.store.UploadObject(context.Background(), audittlog.ExtensionPath(logID, 300), strings.NewReader("junk")))
				},
				wantErr: "malformed extension record",
			},
		}

		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				p := publishLog(t, 300, 700)
				test.prepare(t, p)

				svc, m, _ := newTestService(t, p.store)
				ctx := auth.WithCaller(context.Background(), adminUserCaller(m))
				withLog(m, test.log)
				m.keys.On("Verifiers", mock.Anything).Return(p.verifiers, nil).Maybe()

				// No transaction starts: the mocks fail the test on any write.
				_, err := svc.RecoverAuditLog(ctx, &RecoverAuditLogInput{AuditLogID: logID})
				require.Error(t, err)
				assert.ErrorContains(t, err, test.wantErr)
				if test.wantCode != "" {
					assert.Equal(t, test.wantCode, errors.ErrorCode(err))
				}
			})
		}
	})

	t.Run("a log that doesn't exist", func(t *testing.T) {
		p := publishLog(t, 300)
		svc, m, _ := newTestService(t, p.store)
		ctx := auth.WithCaller(context.Background(), adminUserCaller(m))
		m.logs.On("GetAuditLogByID", mock.Anything, logID).Return(nil, nil)

		_, err := svc.RecoverAuditLog(ctx, &RecoverAuditLogInput{AuditLogID: logID})
		assert.Equal(t, errors.ENotFound, errors.ErrorCode(err))
	})
}
