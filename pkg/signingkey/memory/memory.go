// Package memory is a signing key provider that keeps private keys in their key data, which is stored in the
// database. It is for development only.
package memory

import (
	"context"
	"crypto"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/json"
	"fmt"

	"github.com/lestrrat-go/jwx/v2/jwk"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/signingkey"
)

const (
	keyBits = 2048
)

// Provider keeps each private key in the key data it returns: an RSA key as a private JWK, an Ed25519 key as its
// seed.
type Provider struct{}

// New creates a Provider.
func New(_ map[string]string) (*Provider, error) {
	return &Provider{}, nil
}

// Create creates a new key.
func (p *Provider) Create(_ context.Context, input *signingkey.CreateKeyInput) (*signingkey.CreateKeyOutput, error) {
	switch input.KeyType {
	case signingkey.KeyTypeRSA:
		privKey, err := rsa.GenerateKey(rand.Reader, keyBits)
		if err != nil {
			return nil, err
		}

		privJWK, err := jwk.FromRaw(privKey)
		if err != nil {
			return nil, err
		}

		keyData, err := json.Marshal(privJWK)
		if err != nil {
			return nil, fmt.Errorf("failed to marshal JWK key %v", err)
		}

		return &signingkey.CreateKeyOutput{PublicKey: &privKey.PublicKey, KeyData: keyData}, nil
	case signingkey.KeyTypeEd25519:
		publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return nil, err
		}

		return &signingkey.CreateKeyOutput{PublicKey: publicKey, KeyData: privateKey.Seed()}, nil
	default:
		return nil, fmt.Errorf("unsupported key type %q", input.KeyType)
	}
}

// Delete does nothing: the private key lives only in the key data, which the caller clears.
func (p *Provider) Delete(_ context.Context, _ signingkey.Key) error {
	return nil
}

// SignJWS signs payload as a compact JWS.
func (p *Provider) SignJWS(ctx context.Context, key signingkey.Key, alg signingkey.Algorithm, kid string, payload []byte) ([]byte, error) {
	return signingkey.SignJWS(alg, kid, payload, func(signingInput []byte) ([]byte, error) {
		return p.SignMessage(ctx, key, alg, signingInput)
	})
}

// SignMessage signs msg with the key in the key data.
func (p *Provider) SignMessage(_ context.Context, key signingkey.Key, alg signingkey.Algorithm, msg []byte) ([]byte, error) {
	switch alg {
	case signingkey.AlgorithmRS256:
		privKey, err := parseRSAKey(key.Data)
		if err != nil {
			return nil, err
		}

		digest := sha256.Sum256(msg)
		return rsa.SignPKCS1v15(rand.Reader, privKey, crypto.SHA256, digest[:])
	case signingkey.AlgorithmEdDSA:
		if len(key.Data) != ed25519.SeedSize {
			return nil, fmt.Errorf("invalid Ed25519 key data: %d bytes", len(key.Data))
		}

		return ed25519.Sign(ed25519.NewKeyFromSeed(key.Data), msg), nil
	default:
		return nil, fmt.Errorf("unsupported signing algorithm %q", alg)
	}
}

// parseRSAKey parses the private JWK an RSA key's key data holds.
func parseRSAKey(keyData []byte) (*rsa.PrivateKey, error) {
	privJWK, err := jwk.ParseKey(keyData)
	if err != nil {
		return nil, fmt.Errorf("invalid RSA key data: %v", err)
	}

	var privKey rsa.PrivateKey
	if err := privJWK.Raw(&privKey); err != nil {
		return nil, fmt.Errorf("invalid RSA key data: %v", err)
	}

	return &privKey, nil
}

var _ signingkey.Provider = (*Provider)(nil)
