package servers

import (
	"context"

	"google.golang.org/protobuf/types/known/timestamppb"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models/types"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/signingkey"
	pb "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/protos/gen"
)

const (
	pbSigningKeyUsagePrefix  = "SIGNING_KEY_USAGE_"
	pbSigningKeyStatusPrefix = "SIGNING_KEY_STATUS_"
)

// SigningKeyServer implements the SigningKeys gRPC service.
type SigningKeyServer struct {
	pb.UnimplementedSigningKeysServer
	service signingkey.Service
}

// NewSigningKeyServer returns an instance of SigningKeyServer.
func NewSigningKeyServer(catalog *services.Catalog) *SigningKeyServer {
	return &SigningKeyServer{service: catalog.SigningKeyService}
}

// RotateSigningKey rotates the signing key of the requested usage and returns the new key.
func (s *SigningKeyServer) RotateSigningKey(ctx context.Context, req *pb.RotateSigningKeyRequest) (*pb.SigningKey, error) {
	key, err := s.service.RotateSigningKey(ctx, &signingkey.RotateSigningKeyInput{
		KeyUsage: enumFromPB[models.AsymSigningKeyUsage](req.KeyUsage, pbSigningKeyUsagePrefix),
	})
	if err != nil {
		return nil, err
	}

	return toPBSigningKey(key), nil
}

// toPBSigningKey converts a signing key to its ProtoBuf representation. Plugin data never leaves the API.
func toPBSigningKey(key *models.AsymSigningKey) *pb.SigningKey {
	signingKey := &pb.SigningKey{
		Metadata: toPBMetadata(&key.Metadata, types.AsymSigningKeyModelType),
		KeyUsage: enumToPB[pb.SigningKeyUsage](key.KeyUsage, pb.SigningKeyUsage_value, pbSigningKeyUsagePrefix),
		Status:   enumToPB[pb.SigningKeyStatus](key.Status, pb.SigningKeyStatus_value, pbSigningKeyStatusPrefix),
	}
	if key.ActivatedAt != nil {
		signingKey.ActivatedAt = timestamppb.New(*key.ActivatedAt)
	}

	return signingKey
}
