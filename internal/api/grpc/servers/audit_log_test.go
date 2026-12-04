package servers

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"golang.org/x/mod/sumdb/tlog"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/gid"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models/types"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/auditevent"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/auditproof"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/user"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	pb "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/protos/gen"
)

const (
	testAuditLogID   = "0193a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b"
	testRootGroupID  = "11111111-1111-1111-1111-111111111111"
	testSubgroupID   = "22222222-2222-2222-2222-222222222222"
	testAuditEventID = "0193a1b2-0000-7000-8000-000000000400"
)

// testAuditLogGID is the global ID that requests carry; the service gets the raw ID.
var testAuditLogGID = gid.ToGlobalID(types.AuditLogModelType, testAuditLogID)

func newTestAuditLogServer(t *testing.T) (*AuditLogServer, *auditproof.MockService) {
	svc := auditproof.NewMockService(t)
	return NewAuditLogServer(&services.Catalog{AuditProofService: svc}), svc
}

func TestAuditLogServer_GetGroupAuditLog(t *testing.T) {
	server, svc := newTestAuditLogServer(t)
	now := time.Now().UTC()
	rootID := testRootGroupID

	svc.On("GetGroupAuditLog", mock.Anything, testSubgroupID).Return(&models.AuditLog{
		Metadata:    models.ResourceMetadata{ID: testAuditLogID, CreationTimestamp: &now, LastUpdatedTimestamp: &now},
		RootGroupID: &rootID,
	}, nil)

	response, err := server.GetGroupAuditLog(context.Background(), &pb.GetGroupAuditLogRequest{
		GroupId: gid.ToGlobalID(types.GroupModelType, testSubgroupID),
	})
	require.NoError(t, err)

	assert.Equal(t, testAuditLogGID, response.Metadata.Id, "a global ID, like every other resource's")
	assert.Equal(t, gid.ToGlobalID(types.GroupModelType, testRootGroupID), response.GetRootGroupId())
	assert.Equal(t, "tharsis-audit/log/"+testAuditLogID, response.Origin, "the origin carries the raw ID its checkpoints use")
	assert.Nil(t, response.ClosedAt)
}

func TestAuditLogServer_GetSystemAuditLog(t *testing.T) {
	server, svc := newTestAuditLogServer(t)
	now := time.Now().UTC()

	svc.On("GetSystemAuditLog", mock.Anything).Return(&models.AuditLog{
		Metadata: models.ResourceMetadata{ID: testAuditLogID, CreationTimestamp: &now, LastUpdatedTimestamp: &now},
	}, nil)

	response, err := server.GetSystemAuditLog(context.Background(), &pb.GetSystemAuditLogRequest{})
	require.NoError(t, err)
	assert.Equal(t, testAuditLogGID, response.Metadata.Id)
	assert.Nil(t, response.RootGroupId, "the system log has no root group")
}

func TestAuditLogServer_RejectsInvalidLogIDs(t *testing.T) {
	// Rejected before the service is reached.
	server, _ := newTestAuditLogServer(t)

	for _, id := range []string{"", "auditLogs/" + testAuditLogID, testAuditLogID} {
		_, err := server.GetCheckpoint(context.Background(), &pb.GetCheckpointRequest{AuditLogId: id})
		assert.Error(t, err, "%q isn't a global ID or TRN", id)
	}
}

func TestAuditLogServer_GetCheckpoint(t *testing.T) {
	t.Run("latest", func(t *testing.T) {
		server, svc := newTestAuditLogServer(t)
		svc.On("GetCheckpoint", mock.Anything, testAuditLogID, (*int64)(nil)).Return([]byte("note"), nil)

		response, err := server.GetCheckpoint(context.Background(), &pb.GetCheckpointRequest{AuditLogId: testAuditLogGID})
		require.NoError(t, err)
		assert.Equal(t, []byte("note"), response.SignedNote)
	})

	t.Run("at a size", func(t *testing.T) {
		server, svc := newTestAuditLogServer(t)
		size := int64(9)
		svc.On("GetCheckpoint", mock.Anything, testAuditLogID, &size).Return([]byte("note at 9"), nil)

		treeSize := uint64(9)
		response, err := server.GetCheckpoint(context.Background(), &pb.GetCheckpointRequest{AuditLogId: testAuditLogGID, TreeSize: &treeSize})
		require.NoError(t, err)
		assert.Equal(t, []byte("note at 9"), response.SignedNote)
	})
}

func TestAuditLogServer_GetInclusionProof(t *testing.T) {
	t.Run("proof", func(t *testing.T) {
		server, svc := newTestAuditLogServer(t)
		leaf := int64(4)
		svc.On("GetInclusionProof", mock.Anything, &auditproof.GetInclusionProofInput{AuditLogID: testAuditLogID, LeafIndex: &leaf, TreeSize: 9}).
			Return(&auditproof.GetInclusionProofResult{LeafIndex: 4, TreeSize: 9, Hashes: []tlog.Hash{{7}}}, nil)

		response, err := server.GetInclusionProof(context.Background(), &pb.GetInclusionProofRequest{
			AuditLogId: testAuditLogGID, TreeSize: 9, Event: &pb.GetInclusionProofRequest_LeafIndex{LeafIndex: 4},
		})
		require.NoError(t, err)
		require.NotNil(t, response.GetProof())
		assert.Equal(t, uint64(4), response.GetProof().LeafIndex)
		assert.Nil(t, response.GetPending())
	})

	t.Run("pending", func(t *testing.T) {
		server, svc := newTestAuditLogServer(t)
		eventID := testAuditEventID
		expected := time.Date(2026, 11, 11, 12, 0, 0, 0, time.UTC)
		svc.On("GetInclusionProof", mock.Anything, &auditproof.GetInclusionProofInput{AuditLogID: testAuditLogID, EventID: &eventID, TreeSize: 9}).
			Return(&auditproof.GetInclusionProofResult{ExpectedPublishTime: &expected}, nil)

		response, err := server.GetInclusionProof(context.Background(), &pb.GetInclusionProofRequest{
			AuditLogId: testAuditLogGID, TreeSize: 9, Event: &pb.GetInclusionProofRequest_EventId{EventId: eventID},
		})
		require.NoError(t, err)
		require.NotNil(t, response.GetPending())
		assert.Equal(t, expected, response.GetPending().ExpectedPublishTime.AsTime())
	})
}

func TestAuditLogServer_RejectsSizesTooLarge(t *testing.T) {
	// Rejected before the service is reached.
	server, _ := newTestAuditLogServer(t)
	huge := uint64(math.MaxInt64) + 1

	_, err := server.GetCheckpoint(context.Background(), &pb.GetCheckpointRequest{AuditLogId: testAuditLogGID, TreeSize: &huge})
	assert.Equal(t, errors.EInvalid, errors.ErrorCode(err))
	_, err = server.GetRangeProof(context.Background(), &pb.GetRangeProofRequest{AuditLogId: testAuditLogGID, End: huge, TreeSize: 1})
	assert.Equal(t, errors.EInvalid, errors.ErrorCode(err))
	_, err = server.GetLogEntries(context.Background(), &pb.GetLogEntriesRequest{AuditLogId: testAuditLogGID, TreeSize: huge})
	assert.Equal(t, errors.EInvalid, errors.ErrorCode(err))
}

func TestAuditLogServer_GetLogEntries(t *testing.T) {
	server, svc := newTestAuditLogServer(t)
	svc.On("GetLogEntries", mock.Anything, mock.MatchedBy(func(input *auditproof.GetLogEntriesInput) bool {
		return input.AuditLogID == testAuditLogID && input.TreeSize == 9 && *input.StartIndex == 2 && *input.Limit == 5
	})).Return(&auditproof.GetLogEntriesResult{
		Entries: []auditproof.LogEntry{
			{LogIndex: 2, EventBytes: []byte("a")},
			{LogIndex: 3, LostLeafHash: &tlog.Hash{7}},
			{LogIndex: 4, EventBytes: []byte("b")},
		},
		OldestRetainedIndex: 1,
	}, nil)

	start := uint64(2)
	limit := uint32(5)
	response, err := server.GetLogEntries(context.Background(), &pb.GetLogEntriesRequest{
		AuditLogId: testAuditLogGID, TreeSize: 9, StartIndex: &start, Limit: &limit,
	})
	require.NoError(t, err)
	require.Len(t, response.Entries, 3)
	assert.Equal(t, []byte("a"), response.Entries[0].GetEventBytes())
	require.NotNil(t, response.Entries[1].GetLost(), "a position with no body is marked lost")
	assert.Nil(t, response.Entries[1].GetEventBytes())
	assert.Equal(t, tlog.Hash{7}, tlog.Hash(response.Entries[1].GetLost().LeafHash), "with its leaf hash")
	assert.Equal(t, []byte("b"), response.Entries[2].GetEventBytes())
	assert.Equal(t, uint64(1), response.OldestRetainedIndex)
}

func TestAuditLogServer_RecoverAuditLog(t *testing.T) {
	server, svc := newTestAuditLogServer(t)

	svc.On("RecoverAuditLog", mock.Anything, &auditproof.RecoverAuditLogInput{AuditLogID: testAuditLogID}).Return(&auditproof.RecoverAuditLogResult{
		Log:       &models.AuditLog{Metadata: models.ResourceMetadata{ID: testAuditLogID}},
		LostStart: 1187,
		LostEnd:   1220,
	}, nil)

	response, err := server.RecoverAuditLog(context.Background(), &pb.RecoverAuditLogRequest{AuditLogId: testAuditLogGID})
	require.NoError(t, err)
	assert.Equal(t, uint64(1187), response.LostStart)
	assert.Equal(t, uint64(1220), response.LostEnd)
}

func TestAuditLogServer_EraseUserAuditPII(t *testing.T) {
	const userID = "0193a1b2-0000-7000-8000-000000000500"

	t.Run("erases by a user's global ID, which also names a deleted user", func(t *testing.T) {
		svc := auditevent.NewMockService(t)
		server := NewAuditLogServer(&services.Catalog{AuditEventService: svc})

		svc.On("EraseUserPII", mock.Anything, &auditevent.EraseUserPIIInput{UserID: userID, ErasureRef: "DSR-1"}).
			Return(&auditevent.EraseUserPIIResult{KeyID: "kid-1", ClearedIPCount: 4}, nil).Once()

		response, err := server.EraseUserAuditPII(context.Background(), &pb.EraseUserAuditPIIRequest{
			UserId:     gid.ToGlobalID(types.UserModelType, userID),
			ErasureRef: "DSR-1",
		})
		require.NoError(t, err)
		assert.Equal(t, "kid-1", response.KeyId)
		assert.Equal(t, uint64(4), response.ClearedIpCount)
	})

	t.Run("erases by a user's TRN, resolved to the existing user", func(t *testing.T) {
		svc := auditevent.NewMockService(t)
		users := db.NewMockUsers(t)
		users.On("GetUserByTRN", mock.Anything, "trn:user:jane").
			Return(&models.User{Metadata: models.ResourceMetadata{ID: userID}, Username: "jane"}, nil)
		catalog := &services.Catalog{AuditEventService: svc, UserService: &getUserByIDService{}}
		catalog.Init(&db.Client{Users: users})
		server := NewAuditLogServer(catalog)

		svc.On("EraseUserPII", mock.Anything, &auditevent.EraseUserPIIInput{UserID: userID, ErasureRef: "DSR-2"}).
			Return(&auditevent.EraseUserPIIResult{KeyID: "kid-2", ClearedIPCount: 1}, nil).Once()

		response, err := server.EraseUserAuditPII(auth.WithCaller(context.Background(), auth.NewMockCaller(t)), &pb.EraseUserAuditPIIRequest{
			UserId:     "trn:user:jane",
			ErasureRef: "DSR-2",
		})
		require.NoError(t, err)
		assert.Equal(t, "kid-2", response.KeyId)
		assert.Equal(t, uint64(1), response.ClearedIpCount)
	})

	t.Run("fails for the TRN of a user who doesn't exist", func(t *testing.T) {
		users := db.NewMockUsers(t)
		users.On("GetUserByTRN", mock.Anything, "trn:user:gone").Return((*models.User)(nil), nil)
		catalog := &services.Catalog{
			AuditEventService: auditevent.NewMockService(t),
		}
		catalog.Init(&db.Client{Users: users})
		server := NewAuditLogServer(catalog)

		caller := auth.NewMockCaller(t)
		caller.On("UnauthorizedError", mock.Anything, false).Return(errors.New("not found", errors.WithErrorCode(errors.ENotFound)))

		_, err := server.EraseUserAuditPII(auth.WithCaller(context.Background(), caller), &pb.EraseUserAuditPIIRequest{UserId: "trn:user:gone", ErasureRef: "DSR-3"})
		assert.Equal(t, errors.ENotFound, errors.ErrorCode(err))
	})

	t.Run("refuses an ID that isn't a user's", func(t *testing.T) {
		server := NewAuditLogServer(&services.Catalog{AuditEventService: auditevent.NewMockService(t)})

		for _, value := range []string{
			gid.ToGlobalID(types.GroupModelType, userID),
			"trn:group:some-group",
		} {
			_, err := server.EraseUserAuditPII(context.Background(), &pb.EraseUserAuditPIIRequest{UserId: value, ErasureRef: "DSR-1"})
			assert.Equal(t, errors.EInvalid, errors.ErrorCode(err), value)
		}
	})
}

// getUserByIDService returns a user for any ID; the user service has no generated mock. Any other method
// panics through the nil embedded interface.
type getUserByIDService struct {
	user.Service
}

func (s *getUserByIDService) GetUserByID(_ context.Context, id string) (*models.User, error) {
	return &models.User{Metadata: models.ResourceMetadata{ID: id}}, nil
}
