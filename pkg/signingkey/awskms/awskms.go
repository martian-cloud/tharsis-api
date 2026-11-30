// Package awskms is a signing key provider backed by AWS KMS asymmetric keys.
package awskms

//go:generate go tool mockery --name kmsClient --inpackage --case underscore
//go:generate go tool mockery --name stsClient --inpackage --case underscore

import (
	"context"
	"crypto"
	"crypto/ed25519"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/kms"
	"github.com/aws/aws-sdk-go-v2/service/kms/types"
	"github.com/aws/aws-sdk-go-v2/service/sts"
	"github.com/aws/smithy-go/ptr"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/signingkey"
)

const (
	defaultKeyAliasPrefix = "tharsis-signing-key"
	keyDeletionPeriodDays = 7
	defaultKeySpec        = types.KeySpecRsa2048
)

var pluginDataRequiredFields = []string{"region"}

type kmsClient interface {
	Sign(ctx context.Context, params *kms.SignInput, optFns ...func(*kms.Options)) (*kms.SignOutput, error)
	GetPublicKey(ctx context.Context, params *kms.GetPublicKeyInput, optFns ...func(*kms.Options)) (*kms.GetPublicKeyOutput, error)
	CreateKey(ctx context.Context, params *kms.CreateKeyInput, optFns ...func(*kms.Options)) (*kms.CreateKeyOutput, error)
	CreateAlias(ctx context.Context, params *kms.CreateAliasInput, optFns ...func(*kms.Options)) (*kms.CreateAliasOutput, error)
	ScheduleKeyDeletion(ctx context.Context, params *kms.ScheduleKeyDeletionInput, optFns ...func(*kms.Options)) (*kms.ScheduleKeyDeletionOutput, error)
	DescribeKey(ctx context.Context, params *kms.DescribeKeyInput, optFns ...func(*kms.Options)) (*kms.DescribeKeyOutput, error)
}

type stsClient interface {
	GetCallerIdentity(ctx context.Context, params *sts.GetCallerIdentityInput, optFns ...func(*sts.Options)) (*sts.GetCallerIdentityOutput, error)
}

// Provider holds signing keys as AWS KMS asymmetric keys, named by alias after their key IDs.
type Provider struct {
	kmsClient      kmsClient
	stsClient      stsClient
	logger         logger.Logger
	tags           []types.Tag
	keySpec        types.KeySpec
	keyAliasPrefix string
}

// New creates a Provider
func New(ctx context.Context, logger logger.Logger, pluginData map[string]string) (*Provider, error) {
	return newPlugin(ctx, logger, pluginData, clientBuilder)
}

func newPlugin(
	ctx context.Context,
	logger logger.Logger,
	pluginData map[string]string,
	clientBuilder func(ctx context.Context, region string) (kmsClient, stsClient, error),
) (*Provider, error) {
	for _, field := range pluginDataRequiredFields {
		if _, ok := pluginData[field]; !ok {
			return nil, fmt.Errorf("AWS KMS signing key provider plugin requires plugin data '%s' field", field)
		}
	}

	kms, sts, err := clientBuilder(ctx, pluginData["region"])
	if err != nil {
		return nil, err
	}

	tags := []types.Tag{}

	rawTags := pluginData["tags"]
	if rawTags != "" {
		tagPairs := strings.Split(rawTags, ",")
		for _, tagPair := range tagPairs {
			parts := strings.SplitN(tagPair, "=", 2)
			if len(parts) != 2 {
				return nil, fmt.Errorf("invalid tag format: %s", tagPair)
			}
			tags = append(tags, types.Tag{
				TagKey:   ptr.String(strings.TrimSpace(parts[0])),
				TagValue: ptr.String(strings.TrimSpace(parts[1])),
			})
		}
	}

	var keySpec = defaultKeySpec

	keySpecRaw := pluginData["key_spec"]
	if keySpecRaw != "" {
		keySpec = types.KeySpec(keySpecRaw)
		if !slices.Contains([]types.KeySpec{types.KeySpecRsa2048, types.KeySpecRsa3072, types.KeySpecRsa4096}, keySpec) {
			return nil, fmt.Errorf("invalid key spec for aws kms signing key: %q", keySpecRaw)
		}
	}

	keyAliasPrefix := pluginData["alias_prefix"]
	if keyAliasPrefix == "" {
		keyAliasPrefix = defaultKeyAliasPrefix
	}

	return &Provider{
		logger:         logger,
		kmsClient:      kms,
		stsClient:      sts,
		tags:           tags,
		keySpec:        keySpec,
		keyAliasPrefix: keyAliasPrefix,
	}, nil
}

// Create creates a new KMS key and an alias for it named after the key ID. RSA keys use the configured key spec.
func (p *Provider) Create(ctx context.Context, input *signingkey.CreateKeyInput) (*signingkey.CreateKeyOutput, error) {
	var keySpec types.KeySpec
	switch input.KeyType {
	case signingkey.KeyTypeRSA:
		keySpec = p.keySpec
	case signingkey.KeyTypeEd25519:
		keySpec = types.KeySpecEccNistEdwards25519
	default:
		return nil, fmt.Errorf("unsupported key type %q", input.KeyType)
	}

	keyPolicy, err := p.createKeyPolicy(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to create key policy: %v", err)
	}

	createKeyOutput, err := p.kmsClient.CreateKey(ctx, &kms.CreateKeyInput{
		KeyUsage:    types.KeyUsageTypeSignVerify,
		KeySpec:     keySpec,
		Description: ptr.String("Asymmetric KMS key for signing and verifying"),
		Policy:      keyPolicy,
		Tags:        p.tags,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create KMS key, %v", err)
	}

	if _, err = p.kmsClient.CreateAlias(ctx, &kms.CreateAliasInput{
		AliasName:   ptr.String(p.buildAlias(input.KeyID)),
		TargetKeyId: createKeyOutput.KeyMetadata.KeyId,
	}); err != nil {
		return nil, fmt.Errorf("failed to create alias for KMS key, %v", err)
	}

	output, err := p.kmsClient.GetPublicKey(ctx, &kms.GetPublicKeyInput{KeyId: createKeyOutput.KeyMetadata.KeyId})
	if err != nil {
		return nil, fmt.Errorf("failed to get public key from AWS KMS %v", err)
	}

	publicKey, err := parsePublicKey(output.PublicKey, input.KeyType)
	if err != nil {
		return nil, err
	}

	return &signingkey.CreateKeyOutput{PublicKey: publicKey}, nil
}

// Delete schedules the deletion of a signing key. It is idempotent: a key already pending deletion, or already
// deleted, is a success, so a caller can retry after a later step fails.
func (p *Provider) Delete(ctx context.Context, key signingkey.Key) error {
	keyInfo, err := p.kmsClient.DescribeKey(ctx, &kms.DescribeKeyInput{
		KeyId: ptr.String(p.buildAlias(key.ID)),
	})
	if err != nil {
		var notFound *types.NotFoundException
		if errors.As(err, &notFound) {
			return nil
		}
		return fmt.Errorf("failed to describe KMS key: %v", err)
	}

	if keyInfo.KeyMetadata.KeyState == types.KeyStatePendingDeletion {
		return nil
	}

	if _, err = p.kmsClient.ScheduleKeyDeletion(ctx, &kms.ScheduleKeyDeletionInput{
		KeyId:               keyInfo.KeyMetadata.KeyId,
		PendingWindowInDays: ptr.Int32(keyDeletionPeriodDays),
	}); err != nil {
		return fmt.Errorf("failed to schedule KMS key deletion: %v", err)
	}

	return nil
}

// SignJWS signs payload as a compact JWS.
func (p *Provider) SignJWS(ctx context.Context, key signingkey.Key, alg signingkey.Algorithm, kid string, payload []byte) ([]byte, error) {
	return signingkey.SignJWS(alg, kid, payload, func(signingInput []byte) ([]byte, error) {
		return p.SignMessage(ctx, key, alg, signingInput)
	})
}

// SignMessage signs msg with the key's KMS key. RS256 sends KMS the SHA-256 digest, so messages of any size can
// be signed. EdDSA uses ED25519_SHA_512 with MessageType RAW, which is pure Ed25519 (RFC 8032); KMS limits raw
// messages to 4096 bytes. ED25519_PH_SHA_512 is the pre-hashed variant, whose signatures signed-note verifiers
// reject.
func (p *Provider) SignMessage(ctx context.Context, key signingkey.Key, alg signingkey.Algorithm, msg []byte) ([]byte, error) {
	input := &kms.SignInput{KeyId: ptr.String(p.buildAlias(key.ID))}

	switch alg {
	case signingkey.AlgorithmRS256:
		digest := sha256.Sum256(msg)
		input.Message = digest[:]
		input.MessageType = types.MessageTypeDigest
		input.SigningAlgorithm = types.SigningAlgorithmSpecRsassaPkcs1V15Sha256
	case signingkey.AlgorithmEdDSA:
		input.Message = msg
		input.MessageType = types.MessageTypeRaw
		input.SigningAlgorithm = types.SigningAlgorithmSpecEd25519Sha512
	default:
		return nil, fmt.Errorf("unsupported signing algorithm %q", alg)
	}

	output, err := p.kmsClient.Sign(ctx, input)
	if err != nil {
		return nil, fmt.Errorf("failed to sign message using AWS KMS: %w", err)
	}

	if alg == signingkey.AlgorithmEdDSA && len(output.Signature) != ed25519.SignatureSize {
		return nil, fmt.Errorf("AWS KMS returned a %d-byte Ed25519 signature, expected %d", len(output.Signature), ed25519.SignatureSize)
	}

	return output.Signature, nil
}

// parsePublicKey parses the DER SubjectPublicKeyInfo that GetPublicKey returns and checks it is of the key type.
func parsePublicKey(der []byte, keyType signingkey.KeyType) (crypto.PublicKey, error) {
	publicKey, err := x509.ParsePKIXPublicKey(der)
	if err != nil {
		return nil, fmt.Errorf("failed to parse KMS public key: %v", err)
	}

	switch publicKey.(type) {
	case *rsa.PublicKey:
		if keyType == signingkey.KeyTypeRSA {
			return publicKey, nil
		}
	case ed25519.PublicKey:
		if keyType == signingkey.KeyTypeEd25519 {
			return publicKey, nil
		}
	}

	return nil, fmt.Errorf("KMS public key is a %T, not a key of type %q", publicKey, keyType)
}

func (p *Provider) buildAlias(keyID string) string {
	return fmt.Sprintf("alias/%s-%s", p.keyAliasPrefix, keyID)
}

func (p *Provider) createKeyPolicy(ctx context.Context) (*string, error) {
	callerIdentity, err := p.stsClient.GetCallerIdentity(ctx, &sts.GetCallerIdentityInput{})
	if err != nil {
		return nil, fmt.Errorf("cannot get caller identity: %w", err)
	}

	accountID := *callerIdentity.Account

	// Extract principal type and name (user or role) from ARN
	arnParts := strings.Split(*callerIdentity.Arn, ":")

	if len(arnParts) < 6 {
		return nil, fmt.Errorf("invalid ARN format for aws caller identity: %s", *callerIdentity.Arn)
	}

	// Extract partition from the caller's ARN (e.g., aws, aws-us-gov)
	partition := arnParts[1]
	principalType := arnParts[5] // e.g., user/Name or assumed-role/RoleName/SessionName
	nameParts := strings.Split(principalType, "/")

	var principalARN string

	if nameParts[0] == "assumed-role" {
		// For assumed roles, the format is assumed-role/RoleName/SessionName
		if len(nameParts) < 2 {
			return nil, fmt.Errorf("invalid assumed-role ARN format: %s", *callerIdentity.Arn)
		}

		principalARN = fmt.Sprintf("arn:%s:iam::%s:role/%s", partition, accountID, nameParts[1])
	} else {
		// For IAM user
		principalARN = fmt.Sprintf("arn:%s:iam::%s:user/%s", partition, accountID, nameParts[len(nameParts)-1])
	}

	// Define key policy with dynamic partition and account ID
	policy := map[string]interface{}{
		"Version": "2012-10-17",
		"Statement": []map[string]interface{}{
			{
				"Sid":    "Enable root account access for viewing and deleting key",
				"Effect": "Allow",
				"Principal": map[string]interface{}{
					"AWS": fmt.Sprintf("arn:%s:iam::%s:root", partition, accountID),
				},
				"Action": []string{
					"kms:Describe*",
					"kms:List*",
					"kms:Get*",
					"kms:ScheduleKeyDeletion",
					"kms:Delete*",
				},
				"Resource": "*",
			},
			{
				"Sid":    "Allow full access to tharsis service",
				"Effect": "Allow",
				"Principal": map[string]interface{}{
					"AWS": principalARN,
				},
				"Action":   "kms:*",
				"Resource": "*",
			},
		},
	}

	// Convert policy to JSON string
	policyJSON, err := json.Marshal(policy)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal IAM key policy: %w", err)
	}
	return ptr.String(string(policyJSON)), nil
}

func clientBuilder(ctx context.Context, region string) (kmsClient, stsClient, error) {
	awsCfg, err := config.LoadDefaultConfig(ctx, config.WithRegion(region))
	if err != nil {
		return nil, nil, err
	}

	return kms.NewFromConfig(awsCfg), sts.NewFromConfig(awsCfg), nil
}

var _ signingkey.Provider = (*Provider)(nil)
