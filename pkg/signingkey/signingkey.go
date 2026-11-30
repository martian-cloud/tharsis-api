// Package signingkey defines the provider plugins that create and hold asymmetric signing keys and sign with them:
// JWS payloads for JWTs and raw messages for audit log checkpoints.
package signingkey

//go:generate go tool mockery --name Provider --inpackage --case underscore

import (
	"context"
	"crypto"
	"encoding/base64"
	"encoding/json"
	"fmt"
)

// KeyType is the kind of key Provider.Create makes.
type KeyType string

const (
	// KeyTypeRSA is an RSA key. The plugin picks its size.
	KeyTypeRSA KeyType = "rsa"
	// KeyTypeEd25519 is an Ed25519 key.
	KeyTypeEd25519 KeyType = "ed25519"
)

// Algorithm is a signing algorithm, named as in JOSE (RFC 7518, RFC 8037). Each one needs one key type.
type Algorithm string

const (
	// AlgorithmRS256 is RSASSA-PKCS1-v1_5 with SHA-256. It needs an RSA key.
	AlgorithmRS256 Algorithm = "RS256"
	// AlgorithmEdDSA is pure Ed25519 (RFC 8032), not the pre-hashed variant. It needs an Ed25519 key.
	AlgorithmEdDSA Algorithm = "EdDSA"
)

// KeyType returns the key type the algorithm needs, or "" for an unknown algorithm.
func (a Algorithm) KeyType() KeyType {
	switch a {
	case AlgorithmRS256:
		return KeyTypeRSA
	case AlgorithmEdDSA:
		return KeyTypeEd25519
	default:
		return ""
	}
}

// CreateKeyInput is the input for Provider.Create.
type CreateKeyInput struct {
	// KeyID is the ID the key is created under, the asym_signing_keys row ID. Plugins derive their key names
	// from it.
	KeyID   string
	KeyType KeyType
}

// CreateKeyOutput is the key Provider.Create made.
type CreateKeyOutput struct {
	// PublicKey is an *rsa.PublicKey or an ed25519.PublicKey, matching the requested key type.
	PublicKey crypto.PublicKey
	// KeyData is optional plugin-specific data about the key. It is stored with the key and passed back in Key.
	KeyData []byte
}

// Key identifies a key a provider created.
type Key struct {
	// ID is the CreateKeyInput.KeyID the key was created under.
	ID string
	// Data is the CreateKeyOutput.KeyData returned for it.
	Data []byte
}

// Provider creates and holds asymmetric signing keys and signs with them. Signing with an algorithm that doesn't
// match the key's type is an error.
type Provider interface {
	// Create creates a new key of the given type.
	Create(ctx context.Context, input *CreateKeyInput) (*CreateKeyOutput, error)
	// Delete deletes the private key. It is idempotent: a key already deleted, or pending deletion, is a success.
	Delete(ctx context.Context, key Key) error
	// SignJWS signs payload and returns it as a compact JWS whose protected header holds alg, kid and typ JWT.
	SignJWS(ctx context.Context, key Key, alg Algorithm, kid string, payload []byte) ([]byte, error)
	// SignMessage signs msg and returns the raw signature: PKCS #1 v1.5 for RS256 and the 64-byte signature for
	// EdDSA.
	SignMessage(ctx context.Context, key Key, alg Algorithm, msg []byte) ([]byte, error)
}

// jwsHeader is the protected header of the JWSs SignJWS returns.
type jwsHeader struct {
	Algorithm Algorithm `json:"alg"`
	KeyID     string    `json:"kid,omitempty"`
	Type      string    `json:"typ"`
}

// SignJWS builds a compact JWS of payload, using sign for the signature over the JWS signing input. A JWS
// signature is the algorithm's signature over base64url(header) "." base64url(payload), so plugins implement
// Provider.SignJWS with this and their own SignMessage.
func SignJWS(alg Algorithm, kid string, payload []byte, sign func(signingInput []byte) ([]byte, error)) ([]byte, error) {
	if alg.KeyType() == "" {
		return nil, fmt.Errorf("unsupported signing algorithm %q", alg)
	}

	header, err := json.Marshal(&jwsHeader{Algorithm: alg, KeyID: kid, Type: "JWT"})
	if err != nil {
		return nil, fmt.Errorf("failed to marshal JWS header: %w", err)
	}

	encoding := base64.RawURLEncoding
	signingInput := encoding.EncodeToString(header) + "." + encoding.EncodeToString(payload)

	signature, err := sign([]byte(signingInput))
	if err != nil {
		return nil, err
	}

	return []byte(signingInput + "." + encoding.EncodeToString(signature)), nil
}
