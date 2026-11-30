package audit

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"slices"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/intermediatedatakey"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/plugin/secret"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
)

// A user actor's personal data (username, email, IP and user agent) is recorded only in the event's actor_pii
// envelope, encrypted under a key of the user's own, so that destroying the key erases it without changing the
// event's bytes or hash. Other users an event names are recorded by ID only.
//
// Keys form a two-level hierarchy. The audit_pii intermediate data key (see package intermediatedatakey) is
// encrypted by the secret manager plugin and decrypted once per process, in the background after startup. Each
// user's data key is encrypted under it, so the log worker encrypts envelopes, and readers decrypt them, with no KMS
// call.
//
// The request path does no encryption: the writer leaves the plaintext in the outbox row, and the log worker
// encrypts it when it seals the event, creating the user's key the first time it needs one.

const (
	// piiAlgorithm is the envelope's encryption algorithm.
	piiAlgorithm = "AES-256-GCM"
	// piiKeySize is the size of each data key: AES-256.
	piiKeySize = 32
	// placeholderKID stands in for a key ID while the writer validates an event. Key IDs are UUIDs, so it has
	// their length.
	placeholderKID = "00000000-0000-4000-8000-000000000000"
)

// Bounds on the plaintext, so the worst-case envelope fits the event size cap.
const (
	maxPIIUsernameLength = 256
	maxPIIEmailLength    = 320
)

// ActorPII is the personal data recorded for a user actor, encrypted into the event's actor_pii envelope.
type ActorPII struct {
	Username string `json:"username,omitempty"`
	Email    string `json:"email,omitempty"`
	// IP is the client IP, the right-most X-Forwarded-For entry.
	IP        string `json:"ip,omitempty"`
	UserAgent string `json:"user_agent,omitempty"`
}

// PIIEnvelope is an event's encrypted actor_pii. Its ciphertext is bound to the event ID, the actor's ID and the
// key ID, so it can't be moved to another event or user and still decrypt.
type PIIEnvelope struct {
	KID        string `json:"kid"`
	Algorithm  string `json:"alg"`
	Nonce      string `json:"nonce"`
	Ciphertext string `json:"ciphertext"`
}

// actorPIIPlaintext returns the canonical plaintext recorded for a user actor, or nil for any other caller.
func actorPIIPlaintext(ctx context.Context, caller auth.Caller) ([]byte, error) {
	userCaller, ok := caller.(*auth.UserCaller)
	if !ok {
		return nil, nil
	}

	pii := ActorPII{
		Username:  truncate(userCaller.User.Username, maxPIIUsernameLength),
		Email:     truncate(userCaller.User.Email, maxPIIEmailLength),
		IP:        truncate(auth.GetClientIP(ctx), maxRequestIPLength),
		UserAgent: truncate(auth.GetUserAgent(ctx), maxRequestUserAgentLength),
	}

	data, err := json.Marshal(&pii)
	if err != nil {
		return nil, err
	}

	// Canonical, so the bytes that wait in the outbox are exactly the bytes that are encrypted.
	return canonicalize(data)
}

// placeholderEnvelope returns an envelope of exactly the length the real one will have for a plaintext of the
// given length, so the writer can check the event's size before the log worker encrypts it.
func placeholderEnvelope(plaintextLength int) *PIIEnvelope {
	return &PIIEnvelope{
		KID:        placeholderKID,
		Algorithm:  piiAlgorithm,
		Nonce:      base64.StdEncoding.EncodeToString(make([]byte, 12)),
		Ciphertext: base64.StdEncoding.EncodeToString(make([]byte, plaintextLength+16)),
	}
}

// PIIKeyring creates and decrypts users' data keys under the audit_pii intermediate data key. It is created once per
// process, at startup.
//
// Until the intermediate data key loads, reading personal data fails, and a log stops sequencing as soon as it claims a
// batch with a user actor: the whole batch rolls back, so the log's machine-actor events wait too. In practice that's
// every log, the system log included. Nothing is lost, because events wait in the outbox, and the rest of the API
// works.
type PIIKeyring struct {
	dbClient     *db.Client
	intermediate *intermediatedatakey.Keyring
}

// NewPIIKeyring returns a keyring whose intermediate data key is encrypted by the secret manager plugin of type
// pluginType, the configured one. It does no I/O: Start or Load loads the key.
func NewPIIKeyring(dbClient *db.Client, secrets secret.Manager, pluginType string) *PIIKeyring {
	return &PIIKeyring{
		dbClient:     dbClient,
		intermediate: intermediatedatakey.NewKeyring(dbClient, secrets, pluginType, db.IntermediateDataKeyUsageAuditPII),
	}
}

// Start loads the intermediate data key in the background, retrying with backoff until it loads or ctx is done.
func (k *PIIKeyring) Start(ctx context.Context, logger logger.Logger) {
	k.intermediate.Start(ctx, logger)
}

// Load loads the intermediate data key, creating it on first startup. See intermediatedatakey.Keyring.Load.
func (k *PIIKeyring) Load(ctx context.Context) error {
	return k.intermediate.Load(ctx)
}

// LiveKeys returns the live data key of each of the given users, creating the keys users don't have yet. It runs in
// the log worker's sequencing transaction, so a key created for a batch that rolls back is rolled back with it.
// Missing keys are created in user ID order, so two workers that need the same new keys can't deadlock.
func (k *PIIKeyring) LiveKeys(ctx context.Context, userIDs []string) (map[string]*PIIKey, error) {
	intermediate, err := k.intermediate.Active()
	if err != nil {
		return nil, err
	}

	userIDs = slices.Compact(slices.Sorted(slices.Values(userIDs)))

	keys, err := k.dbClient.AuditPIIKeys.GetLiveKeys(ctx, userIDs)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get audit PII keys")
	}

	result := make(map[string]*PIIKey, len(userIDs))
	for i := range keys {
		key, uErr := unwrapKey(intermediate, &keys[i])
		if uErr != nil {
			return nil, uErr
		}
		result[key.userID] = key
	}

	for _, userID := range userIDs {
		if _, ok := result[userID]; ok {
			continue
		}

		key, cErr := k.createKey(ctx, intermediate, userID)
		if cErr != nil {
			return nil, cErr
		}
		result[userID] = key
	}

	return result, nil
}

// KeyByID returns the data key with the given ID, or nil when it is destroyed or doesn't exist, so an envelope under
// it can't be decrypted.
func (k *PIIKeyring) KeyByID(ctx context.Context, kid string) (*PIIKey, error) {
	intermediate, err := k.intermediate.Active()
	if err != nil {
		return nil, err
	}

	stored, err := k.dbClient.AuditPIIKeys.GetKeyByID(ctx, kid)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get audit PII key")
	}
	if stored == nil || stored.WrappedDEK == nil {
		return nil, nil
	}

	return unwrapKey(intermediate, stored)
}

// createKey creates a user's data key. When another worker created one first, it returns that one.
func (k *PIIKeyring) createKey(ctx context.Context, intermediate *intermediatedatakey.Key, userID string) (*PIIKey, error) {
	dek := make([]byte, piiKeySize)
	if _, err := rand.Read(dek); err != nil {
		return nil, errors.Wrap(err, "failed to generate audit PII key")
	}

	wrapped, err := intermediate.Wrap(dek, dekAAD(userID))
	if err != nil {
		return nil, errors.Wrap(err, "failed to wrap audit PII key")
	}

	created, err := k.dbClient.AuditPIIKeys.CreateKey(ctx, &db.AuditPIIKey{
		UserID:                userID,
		IntermediateDataKeyID: intermediate.ID(),
		WrappedDEK:            wrapped,
	})
	if err != nil {
		if errors.ErrorCode(err) != errors.EConflict {
			return nil, errors.Wrap(err, "failed to create audit PII key")
		}

		// Another worker created the user's key first.
		keys, gErr := k.dbClient.AuditPIIKeys.GetLiveKeys(ctx, []string{userID})
		if gErr != nil {
			return nil, errors.Wrap(gErr, "failed to get audit PII key")
		}
		if len(keys) == 0 {
			return nil, errors.New("audit PII key for user %s disappeared after it was created", userID)
		}
		created = &keys[0]
	}

	return unwrapKey(intermediate, created)
}

// unwrapKey decrypts a stored data key. The binding to the user means a key row can't be moved to another user and
// still decrypt.
func unwrapKey(intermediate *intermediatedatakey.Key, key *db.AuditPIIKey) (*PIIKey, error) {
	if key.WrappedDEK == nil {
		return nil, errors.New("audit PII key %s is destroyed", key.ID)
	}

	dek, err := intermediate.Unwrap(key.IntermediateDataKeyID, key.WrappedDEK, dekAAD(key.UserID))
	if err != nil {
		return nil, errors.Wrap(err, "audit PII key %s", key.ID)
	}

	return newPIIKey(key.ID, key.UserID, dek)
}

// PIIKey is a user's decrypted data key.
type PIIKey struct {
	aead   cipher.AEAD
	kid    string
	userID string
	// nonceKey derives each envelope's nonce; see Seal.
	nonceKey []byte
}

func newPIIKey(kid string, userID string, dek []byte) (*PIIKey, error) {
	if len(dek) != piiKeySize {
		return nil, errors.New("audit PII key %s has the wrong size", kid)
	}

	aead, err := newAESGCM(dek)
	if err != nil {
		return nil, err
	}

	nonceKey, err := hkdf.Key(sha256.New, dek, nil, "tharsis audit pii nonce", sha256.Size)
	if err != nil {
		return nil, errors.Wrap(err, "failed to derive audit PII nonce key")
	}

	return &PIIKey{aead: aead, kid: kid, userID: userID, nonceKey: nonceKey}, nil
}

// Seal encrypts a user actor's plaintext into the envelope of the event with the given ID.
//
// The nonce is derived from the event ID and the plaintext rather than drawn at random, so sealing the same outbox
// row again under the same key gives the same envelope and therefore the same event bytes. After a database
// restore this holds for every user whose key survived it. A user whose key was created in a batch the restore
// lost gets a new key, so that user's re-sealed events get new bytes and hashes; nothing relies on them matching,
// since recovery sequences restored rows at new positions. A nonce repeats under one key only for the same event
// and plaintext, which encrypt to the same ciphertext, so determinism costs nothing.
func (p *PIIKey) Seal(eventID string, plaintext []byte) *PIIEnvelope {
	mac := hmac.New(sha256.New, p.nonceKey)
	mac.Write([]byte(eventID))
	mac.Write([]byte{0})
	mac.Write(plaintext)
	nonce := mac.Sum(nil)[:p.aead.NonceSize()]

	ciphertext := p.aead.Seal(nil, nonce, plaintext, envelopeAAD(eventID, p.userID, p.kid))

	return &PIIEnvelope{
		KID:        p.kid,
		Algorithm:  piiAlgorithm,
		Nonce:      base64.StdEncoding.EncodeToString(nonce),
		Ciphertext: base64.StdEncoding.EncodeToString(ciphertext),
	}
}

// Open decrypts the actor_pii envelope of the event with the given ID, whose actor is userID.
func (p *PIIKey) Open(eventID string, userID string, envelope *PIIEnvelope) (*ActorPII, error) {
	if envelope.KID != p.kid || userID != p.userID {
		return nil, errors.New("audit event %s's envelope isn't under key %s", eventID, p.kid)
	}

	if envelope.Algorithm != piiAlgorithm {
		return nil, errors.New("audit event %s's envelope has unsupported algorithm %q", eventID, envelope.Algorithm)
	}

	nonce, err := base64.StdEncoding.DecodeString(envelope.Nonce)
	if err != nil || len(nonce) != p.aead.NonceSize() {
		return nil, errors.New("audit event %s's envelope has a malformed nonce", eventID)
	}

	ciphertext, err := base64.StdEncoding.DecodeString(envelope.Ciphertext)
	if err != nil {
		return nil, errors.New("audit event %s's envelope has malformed ciphertext", eventID)
	}

	plaintext, err := p.aead.Open(nil, nonce, ciphertext, envelopeAAD(eventID, userID, p.kid))
	if err != nil {
		return nil, errors.New("failed to decrypt audit event %s's envelope", eventID)
	}

	var pii ActorPII
	if err = json.Unmarshal(plaintext, &pii); err != nil {
		return nil, errors.Wrap(err, "audit event %s's envelope has malformed plaintext", eventID)
	}

	return &pii, nil
}

func newAESGCM(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("failed to create AES cipher: %w", err)
	}
	return cipher.NewGCM(block)
}

// dekAAD is the additional data a user's data key is wrapped with, naming its user. The intermediate data key adds its
// format version and ID.
func dekAAD(userID string) []byte {
	return []byte("tharsis audit pii key\x00" + userID)
}

// envelopeAAD is the additional data an envelope is encrypted with: its event, user and key.
func envelopeAAD(eventID string, userID string, kid string) []byte {
	return []byte("tharsis audit pii\x00" + eventID + "\x00" + userID + "\x00" + kid)
}
