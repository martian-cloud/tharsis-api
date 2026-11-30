package memory

import (
	"crypto"
	"crypto/ed25519"
	"crypto/rsa"
	"crypto/sha256"
	"testing"

	"github.com/lestrrat-go/jwx/v2/jwa"
	"github.com/lestrrat-go/jwx/v2/jwk"
	"github.com/lestrrat-go/jwx/v2/jws"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/signingkey"
)

func createKey(t *testing.T, keyType signingkey.KeyType) (*Provider, *signingkey.CreateKeyOutput, signingkey.Key) {
	provider, err := New(nil)
	require.NoError(t, err)

	output, err := provider.Create(t.Context(), &signingkey.CreateKeyInput{KeyID: "key-1", KeyType: keyType})
	require.NoError(t, err)

	return provider, output, signingkey.Key{ID: "key-1", Data: output.KeyData}
}

func TestCreate(t *testing.T) {
	t.Run("rsa", func(t *testing.T) {
		_, output, _ := createKey(t, signingkey.KeyTypeRSA)
		publicKey, ok := output.PublicKey.(*rsa.PublicKey)
		require.True(t, ok)
		assert.Equal(t, keyBits, publicKey.N.BitLen())

		privJWK, err := jwk.ParseKey(output.KeyData)
		require.NoError(t, err)
		assert.Equal(t, jwa.RSA, privJWK.KeyType())
	})

	t.Run("ed25519", func(t *testing.T) {
		_, output, _ := createKey(t, signingkey.KeyTypeEd25519)
		publicKey, ok := output.PublicKey.(ed25519.PublicKey)
		require.True(t, ok)
		assert.Len(t, publicKey, ed25519.PublicKeySize)
		assert.Len(t, output.KeyData, ed25519.SeedSize)
	})

	t.Run("unknown key type", func(t *testing.T) {
		provider, err := New(nil)
		require.NoError(t, err)

		_, err = provider.Create(t.Context(), &signingkey.CreateKeyInput{KeyID: "key-1", KeyType: "dsa"})
		assert.ErrorContains(t, err, `unsupported key type "dsa"`)
	})
}

func TestDelete(t *testing.T) {
	provider, err := New(nil)
	require.NoError(t, err)

	require.NoError(t, provider.Delete(t.Context(), signingkey.Key{ID: "key-1", Data: []byte("data")}))
}

func TestSignJWS(t *testing.T) {
	payload := []byte(`{"sub":"123"}`)

	t.Run("rs256", func(t *testing.T) {
		provider, output, key := createKey(t, signingkey.KeyTypeRSA)

		signed, err := provider.SignJWS(t.Context(), key, signingkey.AlgorithmRS256, "kid-1", payload)
		require.NoError(t, err)

		verified, err := jws.Verify(signed, jws.WithKey(jwa.RS256, output.PublicKey))
		require.NoError(t, err)
		assert.Equal(t, payload, verified)

		message, err := jws.Parse(signed)
		require.NoError(t, err)
		headers := message.Signatures()[0].ProtectedHeaders()
		assert.Equal(t, "kid-1", headers.KeyID())
		assert.Equal(t, "JWT", headers.Type())
	})

	t.Run("eddsa", func(t *testing.T) {
		provider, output, key := createKey(t, signingkey.KeyTypeEd25519)

		signed, err := provider.SignJWS(t.Context(), key, signingkey.AlgorithmEdDSA, "kid-1", payload)
		require.NoError(t, err)

		verified, err := jws.Verify(signed, jws.WithKey(jwa.EdDSA, output.PublicKey))
		require.NoError(t, err)
		assert.Equal(t, payload, verified)
	})

	t.Run("unknown algorithm", func(t *testing.T) {
		provider, _, key := createKey(t, signingkey.KeyTypeRSA)

		_, err := provider.SignJWS(t.Context(), key, "HS256", "kid-1", payload)
		assert.ErrorContains(t, err, `unsupported signing algorithm "HS256"`)
	})
}

func TestSignMessage(t *testing.T) {
	msg := []byte("checkpoint text\n")

	t.Run("eddsa", func(t *testing.T) {
		provider, output, key := createKey(t, signingkey.KeyTypeEd25519)

		signature, err := provider.SignMessage(t.Context(), key, signingkey.AlgorithmEdDSA, msg)
		require.NoError(t, err)
		assert.True(t, ed25519.Verify(output.PublicKey.(ed25519.PublicKey), msg, signature))
	})

	t.Run("rs256", func(t *testing.T) {
		provider, output, key := createKey(t, signingkey.KeyTypeRSA)

		signature, err := provider.SignMessage(t.Context(), key, signingkey.AlgorithmRS256, msg)
		require.NoError(t, err)
		digest := sha256.Sum256(msg)
		assert.NoError(t, rsa.VerifyPKCS1v15(output.PublicKey.(*rsa.PublicKey), crypto.SHA256, digest[:], signature))
	})

	t.Run("an RSA key with EdDSA", func(t *testing.T) {
		provider, _, key := createKey(t, signingkey.KeyTypeRSA)

		_, err := provider.SignMessage(t.Context(), key, signingkey.AlgorithmEdDSA, msg)
		assert.ErrorContains(t, err, "invalid Ed25519 key data")
	})

	t.Run("an Ed25519 key with RS256", func(t *testing.T) {
		provider, _, key := createKey(t, signingkey.KeyTypeEd25519)

		_, err := provider.SignMessage(t.Context(), key, signingkey.AlgorithmRS256, msg)
		assert.ErrorContains(t, err, "invalid RSA key data")
	})
}
