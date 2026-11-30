package servers

import (
	"context"
	"math"

	"golang.org/x/mod/sumdb/tlog"
	"google.golang.org/protobuf/types/known/timestamppb"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/gid"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models/types"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/auditevent"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/auditproof"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/audittlog"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	pb "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/protos/gen"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

// AuditLogServer embeds the UnimplementedAuditLogsServer.
type AuditLogServer struct {
	pb.UnimplementedAuditLogsServer
	serviceCatalog *services.Catalog
}

// NewAuditLogServer returns an instance of AuditLogServer.
func NewAuditLogServer(serviceCatalog *services.Catalog) *AuditLogServer {
	return &AuditLogServer{serviceCatalog: serviceCatalog}
}

// GetGroupAuditLog returns the current open log of a group's root group.
func (s *AuditLogServer) GetGroupAuditLog(ctx context.Context, req *pb.GetGroupAuditLogRequest) (*pb.AuditLog, error) {
	groupID, err := s.serviceCatalog.FetchModelID(ctx, req.GroupId)
	if err != nil {
		return nil, err
	}

	log, err := s.serviceCatalog.AuditProofService.GetGroupAuditLog(ctx, groupID)
	if err != nil {
		return nil, err
	}

	return toPBAuditLog(log), nil
}

// GetSystemAuditLog returns the system log.
func (s *AuditLogServer) GetSystemAuditLog(ctx context.Context, _ *pb.GetSystemAuditLogRequest) (*pb.AuditLog, error) {
	log, err := s.serviceCatalog.AuditProofService.GetSystemAuditLog(ctx)
	if err != nil {
		return nil, err
	}

	return toPBAuditLog(log), nil
}

// GetCheckpoint returns the latest signed checkpoint, or the archived one for an exact tree size.
func (s *AuditLogServer) GetCheckpoint(ctx context.Context, req *pb.GetCheckpointRequest) (*pb.Checkpoint, error) {
	var treeSize *int64
	if req.TreeSize != nil {
		size, err := toTreeIndex(*req.TreeSize, "tree_size")
		if err != nil {
			return nil, err
		}
		treeSize = &size
	}

	logID, err := s.serviceCatalog.FetchModelID(ctx, req.AuditLogId)
	if err != nil {
		return nil, err
	}

	signed, err := s.serviceCatalog.AuditProofService.GetCheckpoint(ctx, logID, treeSize)
	if err != nil {
		return nil, err
	}

	return &pb.Checkpoint{SignedNote: signed}, nil
}

// GetInclusionProof returns an inclusion proof by log index or event ID, or pending.
func (s *AuditLogServer) GetInclusionProof(ctx context.Context, req *pb.GetInclusionProofRequest) (*pb.GetInclusionProofResponse, error) {
	treeSize, err := toTreeIndex(req.TreeSize, "tree_size")
	if err != nil {
		return nil, err
	}

	logID, err := s.serviceCatalog.FetchModelID(ctx, req.AuditLogId)
	if err != nil {
		return nil, err
	}

	input := &auditproof.GetInclusionProofInput{AuditLogID: logID, TreeSize: treeSize}
	switch event := req.Event.(type) {
	case *pb.GetInclusionProofRequest_LeafIndex:
		leafIndex, lErr := toTreeIndex(event.LeafIndex, "leaf_index")
		if lErr != nil {
			return nil, lErr
		}
		input.LeafIndex = &leafIndex
	case *pb.GetInclusionProofRequest_EventId:
		input.EventID = &event.EventId
	}

	result, err := s.serviceCatalog.AuditProofService.GetInclusionProof(ctx, input)
	if err != nil {
		return nil, err
	}

	if result.ExpectedPublishTime != nil {
		return &pb.GetInclusionProofResponse{Result: &pb.GetInclusionProofResponse_Pending{
			Pending: &pb.Pending{ExpectedPublishTime: timestamppb.New(*result.ExpectedPublishTime)},
		}}, nil
	}

	return &pb.GetInclusionProofResponse{Result: &pb.GetInclusionProofResponse_Proof{Proof: &pb.InclusionProof{
		LeafIndex: uint64(result.LeafIndex),
		TreeSize:  uint64(result.TreeSize),
		Hashes:    toPBHashes(result.Hashes),
	}}}, nil
}

// GetConsistencyProof returns a consistency proof between two tree sizes.
func (s *AuditLogServer) GetConsistencyProof(ctx context.Context, req *pb.GetConsistencyProofRequest) (*pb.ConsistencyProof, error) {
	from, err := toTreeIndex(req.FromTreeSize, "from_tree_size")
	if err != nil {
		return nil, err
	}
	to, err := toTreeIndex(req.ToTreeSize, "to_tree_size")
	if err != nil {
		return nil, err
	}

	logID, err := s.serviceCatalog.FetchModelID(ctx, req.AuditLogId)
	if err != nil {
		return nil, err
	}

	result, err := s.serviceCatalog.AuditProofService.GetConsistencyProof(ctx, logID, from, to)
	if err != nil {
		return nil, err
	}

	return toPBConsistencyProof(result), nil
}

// GetRangeProof returns the hashes that summarize everything outside [start, end).
func (s *AuditLogServer) GetRangeProof(ctx context.Context, req *pb.GetRangeProofRequest) (*pb.RangeProof, error) {
	start, err := toTreeIndex(req.Start, "start")
	if err != nil {
		return nil, err
	}
	end, err := toTreeIndex(req.End, "end")
	if err != nil {
		return nil, err
	}
	treeSize, err := toTreeIndex(req.TreeSize, "tree_size")
	if err != nil {
		return nil, err
	}

	logID, err := s.serviceCatalog.FetchModelID(ctx, req.AuditLogId)
	if err != nil {
		return nil, err
	}

	result, err := s.serviceCatalog.AuditProofService.GetRangeProof(ctx, &auditproof.GetRangeProofInput{
		AuditLogID: logID,
		Start:      start,
		End:        end,
		TreeSize:   treeSize,
	})
	if err != nil {
		return nil, err
	}

	return &pb.RangeProof{LeftHashes: toPBHashes(result.LeftHashes), RightHashes: toPBHashes(result.RightHashes)}, nil
}

// GetLogEntries returns event bodies in log order.
func (s *AuditLogServer) GetLogEntries(ctx context.Context, req *pb.GetLogEntriesRequest) (*pb.GetLogEntriesResponse, error) {
	treeSize, err := toTreeIndex(req.TreeSize, "tree_size")
	if err != nil {
		return nil, err
	}

	logID, err := s.serviceCatalog.FetchModelID(ctx, req.AuditLogId)
	if err != nil {
		return nil, err
	}

	input := &auditproof.GetLogEntriesInput{AuditLogID: logID, TreeSize: treeSize}
	if req.Limit != nil {
		limit := int(*req.Limit)
		input.Limit = &limit
	}
	if req.StartIndex != nil {
		start, sErr := toTreeIndex(*req.StartIndex, "start_index")
		if sErr != nil {
			return nil, sErr
		}
		input.StartIndex = &start
	}

	result, err := s.serviceCatalog.AuditProofService.GetLogEntries(ctx, input)
	if err != nil {
		return nil, err
	}

	entries := make([]*pb.LogEntry, len(result.Entries))
	for i, entry := range result.Entries {
		entries[i] = &pb.LogEntry{LogIndex: uint64(entry.LogIndex)}
		if entry.LostLeafHash != nil {
			entries[i].Body = &pb.LogEntry_Lost{Lost: &pb.Lost{LeafHash: entry.LostLeafHash[:]}}
		} else {
			entries[i].Body = &pb.LogEntry_EventBytes{EventBytes: entry.EventBytes}
		}
	}

	return &pb.GetLogEntriesResponse{
		Entries:             entries,
		OldestRetainedIndex: uint64(result.OldestRetainedIndex),
	}, nil
}

// RecoverAuditLog repairs a log whose database head is behind the object store's head, as after a database restore.
func (s *AuditLogServer) RecoverAuditLog(ctx context.Context, req *pb.RecoverAuditLogRequest) (*pb.RecoverAuditLogResponse, error) {
	logID, err := s.serviceCatalog.FetchModelID(ctx, req.AuditLogId)
	if err != nil {
		return nil, err
	}

	result, err := s.serviceCatalog.AuditProofService.RecoverAuditLog(ctx, &auditproof.RecoverAuditLogInput{AuditLogID: logID})
	if err != nil {
		return nil, err
	}

	return &pb.RecoverAuditLogResponse{
		LostStart: uint64(result.LostStart),
		LostEnd:   uint64(result.LostEnd),
	}, nil
}

// EraseUserAuditPII erases a user's personal data from their audit events.
func (s *AuditLogServer) EraseUserAuditPII(ctx context.Context, req *pb.EraseUserAuditPIIRequest) (*pb.EraseUserAuditPIIResponse, error) {
	userID, err := s.erasedUserID(ctx, req.UserId)
	if err != nil {
		return nil, err
	}

	result, err := s.serviceCatalog.AuditEventService.EraseUserPII(ctx, &auditevent.EraseUserPIIInput{
		UserID:     userID,
		ErasureRef: req.ErasureRef,
	})
	if err != nil {
		return nil, err
	}

	return &pb.EraseUserAuditPIIResponse{
		KeyId:          result.KeyID,
		ClearedIpCount: uint64(result.ClearedIPCount),
	}, nil
}

// erasedUserID resolves the user an erasure names. A TRN is resolved through the user, so it names an existing
// user; a global ID is only decoded, so it also names a deleted one, as its audit events do.
func (s *AuditLogServer) erasedUserID(ctx context.Context, value string) (string, error) {
	if trn.IsTRN(value) {
		parsed, err := trn.ParseAny(value)
		if err != nil {
			return "", errors.Wrap(err, "invalid TRN format", errors.WithErrorCode(errors.EInvalid))
		}
		if parsed.Type() != trn.TypeUser {
			return "", errors.New("user_id must be a user's global ID or TRN", errors.WithErrorCode(errors.EInvalid))
		}
		return s.serviceCatalog.FetchModelID(ctx, value)
	}

	parsed, err := gid.ParseGlobalID(value)
	if err != nil {
		return "", err
	}
	if parsed.Code != types.UserModelType.GIDCode() {
		return "", errors.New("user_id must be a user's global ID or TRN", errors.WithErrorCode(errors.EInvalid))
	}
	return parsed.ID, nil
}

// toTreeIndex converts a tree size or index from the wire, where it is unsigned, to the int64 positions use.
func toTreeIndex(value uint64, field string) (int64, error) {
	if value > math.MaxInt64 {
		return 0, errors.New("%s %d is too large", field, value, errors.WithErrorCode(errors.EInvalid))
	}
	return int64(value), nil
}

// toPBAuditLog converts a log to its ProtoBuf representation. Its IDs are global IDs, like every other resource's;
// origin carries the raw log ID that its checkpoints and event bodies use.
func toPBAuditLog(log *models.AuditLog) *pb.AuditLog {
	result := &pb.AuditLog{
		Metadata: toPBMetadata(&log.Metadata, types.AuditLogModelType),
		Origin:   audittlog.Origin(log.Metadata.ID),
	}
	if log.RootGroupID != nil {
		rootGroupID := gid.ToGlobalID(types.GroupModelType, *log.RootGroupID)
		result.RootGroupId = &rootGroupID
	}
	if log.ClosedAt != nil {
		result.ClosedAt = timestamppb.New(*log.ClosedAt)
	}
	return result
}

func toPBHashes(hashes []tlog.Hash) [][]byte {
	result := make([][]byte, len(hashes))
	for i := range hashes {
		result[i] = hashes[i][:]
	}
	return result
}

func toPBConsistencyProof(proof *auditproof.ConsistencyProof) *pb.ConsistencyProof {
	return &pb.ConsistencyProof{
		FromTreeSize: uint64(proof.FromTreeSize),
		ToTreeSize:   uint64(proof.ToTreeSize),
		Hashes:       toPBHashes(proof.Hashes),
	}
}
