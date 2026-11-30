package awskms

import (
	"context"
	"crypto"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/kms"
	"github.com/aws/aws-sdk-go-v2/service/kms/types"
	"github.com/aws/aws-sdk-go-v2/service/sts"
	"github.com/aws/smithy-go/ptr"
	"github.com/lestrrat-go/jwx/v2/jwa"
	"github.com/lestrrat-go/jwx/v2/jws"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/signingkey"
)

func TestNewPlugin(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	mockKMSClient := newMockKmsClient(t)
	mockSTSClient := newMockStsClient(t)

	clientBuilder := func(_ context.Context, _ string) (kmsClient, stsClient, error) {
		return mockKMSClient, mockSTSClient, nil
	}

	mockLogger, _ := logger.NewForTest()

	provider, err := newPlugin(
		ctx,
		mockLogger,
		map[string]string{
			"region":       "us-east-1",
			"tags":         "env=test,service=tharsis",
			"alias_prefix": "test-key",
		},
		clientBuilder,
	)
	if err != nil {
		t.Fatal(err)
	}

	assert.NotNil(t, provider.kmsClient)
	assert.NotNil(t, provider.stsClient)
	assert.NotNil(t, provider.logger)
	assert.NotNil(t, provider.tags)
	assert.Equal(t, 2, len(provider.tags))
	// Verify tags
	assert.Equal(t, "env", *provider.tags[0].TagKey)
	assert.Equal(t, "test", *provider.tags[0].TagValue)
	assert.Equal(t, "service", *provider.tags[1].TagKey)
	assert.Equal(t, "tharsis", *provider.tags[1].TagValue)
	assert.Equal(t, "test-key", provider.keyAliasPrefix)
}

func TestNewPluginWithMissingConfig(t *testing.T) {
	mockLogger, _ := logger.NewForTest()

	_, err := newPlugin(
		context.Background(),
		mockLogger,
		map[string]string{},
		nil,
	)
	if err == nil {
		t.Fatal("Expected error")
	}
	assert.Contains(t, err.Error(), "AWS KMS signing key provider plugin requires plugin data")
}

// newCreateProvider returns a provider whose KMS mock expects a CreateKey with keySpec and returns publicKeyDER.
func newCreateProvider(t *testing.T, keySpec types.KeySpec, publicKeyDER []byte) *Provider {
	mockSTS := newMockStsClient(t)
	mockKMS := newMockKmsClient(t)

	mockSTS.On("GetCallerIdentity", mock.Anything, mock.Anything).Return(&sts.GetCallerIdentityOutput{
		Account: ptr.String("123456789012"),
		Arn:     ptr.String("arn:aws:iam::123456789012:user/test-user"),
	}, nil)
	mockKMS.On("CreateKey", mock.Anything, mock.MatchedBy(func(input *kms.CreateKeyInput) bool {
		return input.KeySpec == keySpec && input.KeyUsage == types.KeyUsageTypeSignVerify
	})).Return(&kms.CreateKeyOutput{KeyMetadata: &types.KeyMetadata{KeyId: ptr.String("kms-key-id")}}, nil)
	mockKMS.On("CreateAlias", mock.Anything, mock.MatchedBy(func(input *kms.CreateAliasInput) bool {
		return *input.AliasName == "alias/test-prefix-key-1" && *input.TargetKeyId == "kms-key-id"
	})).Return(&kms.CreateAliasOutput{}, nil)
	mockKMS.On("GetPublicKey", mock.Anything, mock.Anything).Return(&kms.GetPublicKeyOutput{PublicKey: publicKeyDER}, nil)

	return &Provider{kmsClient: mockKMS, stsClient: mockSTS, keyAliasPrefix: "test-prefix", keySpec: types.KeySpecRsa3072}
}

func TestProvider_Create(t *testing.T) {
	ctx := context.Background()
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	rsaDER, err := x509.MarshalPKIXPublicKey(&rsaKey.PublicKey)
	require.NoError(t, err)
	edKey, _, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	edDER, err := x509.MarshalPKIXPublicKey(edKey)
	require.NoError(t, err)

	t.Run("an RSA key uses the configured key spec", func(t *testing.T) {
		output, err := newCreateProvider(t, types.KeySpecRsa3072, rsaDER).
			Create(ctx, &signingkey.CreateKeyInput{KeyID: "key-1", KeyType: signingkey.KeyTypeRSA})
		require.NoError(t, err)
		assert.Equal(t, &rsaKey.PublicKey, output.PublicKey)
		assert.Nil(t, output.KeyData)
	})

	t.Run("an Ed25519 key", func(t *testing.T) {
		output, err := newCreateProvider(t, types.KeySpecEccNistEdwards25519, edDER).
			Create(ctx, &signingkey.CreateKeyInput{KeyID: "key-1", KeyType: signingkey.KeyTypeEd25519})
		require.NoError(t, err)
		assert.Equal(t, edKey, output.PublicKey)
	})

	t.Run("rejects a public key of the wrong type", func(t *testing.T) {
		_, err := newCreateProvider(t, types.KeySpecEccNistEdwards25519, rsaDER).
			Create(ctx, &signingkey.CreateKeyInput{KeyID: "key-1", KeyType: signingkey.KeyTypeEd25519})
		assert.ErrorContains(t, err, `not a key of type "ed25519"`)
	})

	t.Run("unknown key type", func(t *testing.T) {
		_, err := (&Provider{}).Create(ctx, &signingkey.CreateKeyInput{KeyID: "key-1", KeyType: "dsa"})
		assert.ErrorContains(t, err, `unsupported key type "dsa"`)
	})

	input := &signingkey.CreateKeyInput{KeyID: "key-1", KeyType: signingkey.KeyTypeRSA}

	t.Run("key policy creation fails", func(t *testing.T) {
		mockSTS := newMockStsClient(t)
		mockSTS.On("GetCallerIdentity", ctx, mock.Anything).Return(nil, assert.AnError)

		provider := &Provider{kmsClient: newMockKmsClient(t), stsClient: mockSTS, keyAliasPrefix: "test-prefix"}
		_, err := provider.Create(ctx, input)
		assert.ErrorContains(t, err, "failed to create key policy")
	})

	t.Run("create key fails", func(t *testing.T) {
		mockSTS := newMockStsClient(t)
		mockKMS := newMockKmsClient(t)
		mockSTS.On("GetCallerIdentity", ctx, mock.Anything).Return(&sts.GetCallerIdentityOutput{
			Account: ptr.String("123456789012"),
			Arn:     ptr.String("arn:aws:iam::123456789012:user/test-user"),
		}, nil)
		mockKMS.On("CreateKey", ctx, mock.Anything).Return(nil, assert.AnError)

		provider := &Provider{kmsClient: mockKMS, stsClient: mockSTS, keyAliasPrefix: "test-prefix"}
		_, err := provider.Create(ctx, input)
		assert.ErrorContains(t, err, "failed to create KMS key")
	})

	t.Run("create alias fails", func(t *testing.T) {
		mockSTS := newMockStsClient(t)
		mockKMS := newMockKmsClient(t)
		mockSTS.On("GetCallerIdentity", ctx, mock.Anything).Return(&sts.GetCallerIdentityOutput{
			Account: ptr.String("123456789012"),
			Arn:     ptr.String("arn:aws:iam::123456789012:user/test-user"),
		}, nil)
		mockKMS.On("CreateKey", ctx, mock.Anything).Return(&kms.CreateKeyOutput{
			KeyMetadata: &types.KeyMetadata{KeyId: ptr.String("test-key-id")},
		}, nil)
		mockKMS.On("CreateAlias", ctx, mock.Anything).Return(nil, assert.AnError)

		provider := &Provider{kmsClient: mockKMS, stsClient: mockSTS, keyAliasPrefix: "test-prefix"}
		_, err := provider.Create(ctx, input)
		assert.ErrorContains(t, err, "failed to create alias for KMS key")
	})
}

func TestProvider_SignJWS(t *testing.T) {
	ctx := context.Background()
	payload := []byte(`{"sub":"123"}`)

	privKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)

	// The KMS mock signs the digest it is sent with the local key, as KMS would with its own.
	mockKMS := newMockKmsClient(t)
	mockKMS.On("Sign", ctx, mock.MatchedBy(func(input *kms.SignInput) bool {
		return *input.KeyId == "alias/test-prefix-key-1" &&
			input.SigningAlgorithm == types.SigningAlgorithmSpecRsassaPkcs1V15Sha256 &&
			input.MessageType == types.MessageTypeDigest
	})).Return(func(_ context.Context, input *kms.SignInput, _ ...func(*kms.Options)) (*kms.SignOutput, error) {
		signature, sErr := rsa.SignPKCS1v15(rand.Reader, privKey, crypto.SHA256, input.Message)
		return &kms.SignOutput{Signature: signature}, sErr
	})

	provider := &Provider{kmsClient: mockKMS, keyAliasPrefix: "test-prefix"}
	signed, err := provider.SignJWS(ctx, signingkey.Key{ID: "key-1"}, signingkey.AlgorithmRS256, "kid-1", payload)
	require.NoError(t, err)

	verified, err := jws.Verify(signed, jws.WithKey(jwa.RS256, &privKey.PublicKey))
	require.NoError(t, err)
	assert.Equal(t, payload, verified)

	message, err := jws.Parse(signed)
	require.NoError(t, err)
	assert.Equal(t, "kid-1", message.Signatures()[0].ProtectedHeaders().KeyID())
}

func TestProvider_SignMessage(t *testing.T) {
	ctx := context.Background()
	msg := []byte("tharsis-audit/log/x\n1\nroot\ntimestamp 1\n")
	key := signingkey.Key{ID: "key-1"}

	t.Run("signs the raw message with pure Ed25519", func(t *testing.T) {
		mockKMS := newMockKmsClient(t)
		signature := make([]byte, ed25519.SignatureSize)
		mockKMS.On("Sign", ctx, mock.MatchedBy(func(input *kms.SignInput) bool {
			return *input.KeyId == "alias/test-prefix-key-1" &&
				string(input.Message) == string(msg) &&
				input.SigningAlgorithm == types.SigningAlgorithmSpecEd25519Sha512 &&
				input.MessageType == types.MessageTypeRaw
		})).Return(&kms.SignOutput{Signature: signature}, nil)

		provider := &Provider{kmsClient: mockKMS, keyAliasPrefix: "test-prefix"}
		got, err := provider.SignMessage(ctx, key, signingkey.AlgorithmEdDSA, msg)
		require.NoError(t, err)
		assert.Equal(t, signature, got)
	})

	t.Run("signs the SHA-256 digest for RS256", func(t *testing.T) {
		digest := sha256.Sum256(msg)
		mockKMS := newMockKmsClient(t)
		mockKMS.On("Sign", ctx, mock.MatchedBy(func(input *kms.SignInput) bool {
			return string(input.Message) == string(digest[:]) &&
				input.SigningAlgorithm == types.SigningAlgorithmSpecRsassaPkcs1V15Sha256 &&
				input.MessageType == types.MessageTypeDigest
		})).Return(&kms.SignOutput{Signature: []byte("signature")}, nil)

		provider := &Provider{kmsClient: mockKMS, keyAliasPrefix: "test-prefix"}
		got, err := provider.SignMessage(ctx, key, signingkey.AlgorithmRS256, msg)
		require.NoError(t, err)
		assert.Equal(t, []byte("signature"), got)
	})

	t.Run("rejects an Ed25519 signature of the wrong size", func(t *testing.T) {
		mockKMS := newMockKmsClient(t)
		mockKMS.On("Sign", ctx, mock.Anything).Return(&kms.SignOutput{Signature: make([]byte, 70)}, nil)

		provider := &Provider{kmsClient: mockKMS, keyAliasPrefix: "test-prefix"}
		_, err := provider.SignMessage(ctx, key, signingkey.AlgorithmEdDSA, msg)
		assert.ErrorContains(t, err, "70-byte")
	})

	t.Run("unknown algorithm", func(t *testing.T) {
		provider := &Provider{kmsClient: newMockKmsClient(t), keyAliasPrefix: "test-prefix"}
		_, err := provider.SignMessage(ctx, key, "HS256", msg)
		assert.ErrorContains(t, err, `unsupported signing algorithm "HS256"`)
	})

	t.Run("returns KMS errors", func(t *testing.T) {
		mockKMS := newMockKmsClient(t)
		mockKMS.On("Sign", ctx, mock.Anything).Return(nil, assert.AnError)

		provider := &Provider{kmsClient: mockKMS, keyAliasPrefix: "test-prefix"}
		_, err := provider.SignMessage(ctx, key, signingkey.AlgorithmEdDSA, msg)
		assert.ErrorIs(t, err, assert.AnError)
	})
}

func TestProvider_Delete(t *testing.T) {
	ctx := context.Background()
	key := signingkey.Key{ID: "key-1"}

	t.Run("successful key deletion", func(t *testing.T) {
		mockKMS := newMockKmsClient(t)
		mockKMS.On("DescribeKey", ctx, mock.MatchedBy(func(input *kms.DescribeKeyInput) bool {
			return *input.KeyId == "alias/test-prefix-key-1"
		})).Return(&kms.DescribeKeyOutput{KeyMetadata: &types.KeyMetadata{KeyId: ptr.String("kms-key-id")}}, nil)
		mockKMS.On("ScheduleKeyDeletion", ctx, mock.Anything).Return(&kms.ScheduleKeyDeletionOutput{}, nil)

		provider := &Provider{kmsClient: mockKMS, keyAliasPrefix: "test-prefix"}
		require.NoError(t, provider.Delete(ctx, key))
	})

	t.Run("describe key fails", func(t *testing.T) {
		mockKMS := newMockKmsClient(t)
		mockKMS.On("DescribeKey", ctx, mock.Anything).Return(nil, assert.AnError)

		provider := &Provider{kmsClient: mockKMS, keyAliasPrefix: "test-prefix"}
		assert.ErrorContains(t, provider.Delete(ctx, key), "failed to describe KMS key")
	})

	t.Run("schedule key deletion fails", func(t *testing.T) {
		mockKMS := newMockKmsClient(t)
		mockKMS.On("DescribeKey", ctx, mock.Anything).Return(&kms.DescribeKeyOutput{
			KeyMetadata: &types.KeyMetadata{KeyId: ptr.String("kms-key-id")},
		}, nil)
		mockKMS.On("ScheduleKeyDeletion", ctx, mock.Anything).Return(nil, assert.AnError)

		provider := &Provider{kmsClient: mockKMS, keyAliasPrefix: "test-prefix"}
		assert.ErrorContains(t, provider.Delete(ctx, key), "failed to schedule KMS key deletion")
	})

	t.Run("key already pending deletion", func(t *testing.T) {
		mockKMS := newMockKmsClient(t)
		mockKMS.On("DescribeKey", ctx, mock.Anything).Return(&kms.DescribeKeyOutput{
			KeyMetadata: &types.KeyMetadata{KeyId: ptr.String("kms-key-id"), KeyState: types.KeyStatePendingDeletion},
		}, nil)

		provider := &Provider{kmsClient: mockKMS, keyAliasPrefix: "test-prefix"}
		require.NoError(t, provider.Delete(ctx, key))
		mockKMS.AssertNotCalled(t, "ScheduleKeyDeletion", mock.Anything, mock.Anything)
	})

	t.Run("key already deleted", func(t *testing.T) {
		mockKMS := newMockKmsClient(t)
		mockKMS.On("DescribeKey", ctx, mock.Anything).Return(nil, &types.NotFoundException{Message: ptr.String("alias not found")})

		provider := &Provider{kmsClient: mockKMS, keyAliasPrefix: "test-prefix"}
		require.NoError(t, provider.Delete(ctx, key))
	})
}
