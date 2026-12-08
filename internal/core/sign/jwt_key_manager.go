// Package sign manages the API's asymmetric signing keys and signs with them: the JWT signing keys, which sign and
// verify the API's tokens, and the audit log checkpoint keys. Both share the asym_signing_keys table and one key
// lifecycle, and hold their private keys in the configured signing key provider plugin.
package sign

//go:generate go tool mockery --name JWTKeyManager --inpackage --case underscore

import (
	"context"
	"crypto"
	"crypto/rsa"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/aws/smithy-go/ptr"
	"github.com/lestrrat-go/jwx/v2/jwa"
	"github.com/lestrrat-go/jwx/v2/jwk"
	"github.com/lestrrat-go/jwx/v2/jws"
	"github.com/lestrrat-go/jwx/v2/jwt"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/apiserver/config"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/email"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/email/builder"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/events"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/signingkey"
)

const (
	// privateClaimPrefix is the prefix used for private claims in the JWT
	privateClaimPrefix = "tharsis_"
)

// TokenInput provides options for creating a new service account token
type TokenInput struct {
	Expiration *time.Time
	Claims     map[string]string
	Subject    string
	JwtID      string
	Audience   string
}

// VerifyTokenOutput is the response from verifying a token
type VerifyTokenOutput struct {
	Token         jwt.Token
	PrivateClaims map[string]string
}

// JWTKeyManager is an interface for generating and verifying JWT tokens
type JWTKeyManager interface {
	// GenerateToken creates a new JWT token
	GenerateToken(ctx context.Context, input *TokenInput) ([]byte, error)
	// VerifyToken verifies that the token is valid
	VerifyToken(ctx context.Context, token string, validateOptions ...jwt.ValidateOption) (*VerifyTokenOutput, error)
	// GetKeys returns the JSON Web Key Set (JWKS)
	GetKeys(ctx context.Context) ([]byte, error)
	// RotateKey replaces the active JWT signing key with a new one at once and returns the new key. Tokens the old
	// key signed keep verifying until it is retired, once the decommission period passes; tokens that outlive
	// that, such as SCIM tokens, which don't expire, must then be reissued. Admins get the decommission email.
	RotateKey(ctx context.Context) (*models.AsymSigningKey, error)
}

type jwtKeyManager struct {
	provider                 signingkey.Provider
	issuerURL                string
	dbClient                 *db.Client
	eventManager             *events.EventManager
	emailEnqueuer            email.Enqueuer
	keySet                   jwk.Set
	keySetLock               sync.RWMutex
	logger                   logger.Logger
	keyRotationPeriod        time.Duration
	keyDecommissioningPeriod time.Duration
	providerPluginType       string
	lifecycle                *keyLifecycle
	recordStatusChange       KeyStatusChangeRecorder
}

// NewJWTKeyManager initializes the JWTKeyManager type. recordStatusChange records every key status change.
func NewJWTKeyManager(
	ctx context.Context,
	logger logger.Logger,
	provider signingkey.Provider,
	dbClient *db.Client,
	eventManager *events.EventManager,
	cfg *config.Config,
	emailEnqueuer email.Enqueuer,
	recordStatusChange KeyStatusChangeRecorder,
) (JWTKeyManager, error) {
	return newJWTKeyManager(ctx, logger, provider, dbClient, eventManager, cfg, emailEnqueuer, recordStatusChange, true)
}

func newJWTKeyManager(
	ctx context.Context,
	logger logger.Logger,
	provider signingkey.Provider,
	dbClient *db.Client,
	eventManager *events.EventManager,
	cfg *config.Config,
	emailEnqueuer email.Enqueuer,
	recordStatusChange KeyStatusChangeRecorder,
	startBackgroundTasks bool,
) (JWTKeyManager, error) {
	jwtKeyManager := &jwtKeyManager{
		provider:                 provider,
		issuerURL:                cfg.JWTIssuerURL,
		dbClient:                 dbClient,
		eventManager:             eventManager,
		emailEnqueuer:            emailEnqueuer,
		keySet:                   jwk.NewSet(),
		logger:                   logger,
		keyRotationPeriod:        time.Duration(cfg.JWTSigningKeyRotationPeriodDays) * 24 * time.Hour,
		keyDecommissioningPeriod: time.Duration(cfg.JWTSigningKeyDecommissionPeriodDays) * 24 * time.Hour,
		providerPluginType:       cfg.SigningKeyProviderPluginType,
		recordStatusChange:       recordStatusChange,
	}
	jwtKeyManager.lifecycle = jwtKeyManager.newLifecycle()

	if err := jwtKeyManager.initializeKeySet(ctx); err != nil {
		return nil, fmt.Errorf("failed to initialize identity provider: %w", err)
	}

	if startBackgroundTasks {
		jwtKeyManager.startBackgroundTasks(ctx)
	}

	return jwtKeyManager, nil
}

func (s *jwtKeyManager) GenerateToken(ctx context.Context, input *TokenInput) ([]byte, error) {
	currentTimestamp := time.Now().Unix()

	token := jwt.New()

	if input.Expiration != nil {
		if err := token.Set(jwt.ExpirationKey, input.Expiration.Unix()); err != nil {
			return nil, err
		}
	}
	if err := token.Set(jwt.NotBeforeKey, currentTimestamp); err != nil {
		return nil, err
	}
	if err := token.Set(jwt.IssuedAtKey, currentTimestamp); err != nil {
		return nil, err
	}
	if err := token.Set(jwt.IssuerKey, s.issuerURL); err != nil {
		return nil, err
	}
	if err := token.Set(jwt.SubjectKey, input.Subject); err != nil {
		return nil, err
	}

	aud := input.Audience
	if aud == "" {
		aud = "tharsis"
	}
	if err := token.Set(jwt.AudienceKey, aud); err != nil {
		return nil, err
	}
	if input.JwtID != "" {
		if err := token.Set(jwt.JwtIDKey, input.JwtID); err != nil {
			return nil, err
		}
	}

	for k, v := range input.Claims {
		if err := token.Set(fmt.Sprintf("%s%s", privateClaimPrefix, k), v); err != nil {
			return nil, err
		}
	}

	payload, err := jwt.NewSerializer().Serialize(token)
	if err != nil {
		return nil, err
	}

	activeKey, err := s.lifecycle.getActiveKey(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get active key when signing JWT: %w", err)
	}

	return s.provider.SignJWS(ctx, providerKey(activeKey), signingkey.AlgorithmRS256, activeKey.PubKeyID, payload)
}

func (s *jwtKeyManager) VerifyToken(ctx context.Context, token string, validateOptions ...jwt.ValidateOption) (*VerifyTokenOutput, error) {
	tokenBytes := []byte(token)

	jwsMsg, err := jws.Parse(tokenBytes)
	if err != nil {
		return nil, fmt.Errorf("failed to parse token headers %w", err)
	}

	signatures := jwsMsg.Signatures()
	if len(signatures) < 1 {
		return nil, errors.New("token is missing signature")
	}

	kid := signatures[0].ProtectedHeaders().KeyID()
	if kid == "" {
		return nil, errors.New("token is missing key ID")
	}

	s.keySetLock.RLock()
	_, found := s.keySet.LookupKeyID(kid)
	s.keySetLock.RUnlock()

	if !found {
		if err = s.syncKeySet(ctx); err != nil {
			return nil, errors.New("failed to load keys")
		}
	}

	s.keySetLock.RLock()
	defer s.keySetLock.RUnlock()

	options := []jwt.ParseOption{
		jwt.WithVerify(true),
		jwt.WithKeySet(s.keySet),
		jwt.WithValidate(true),
		jwt.WithIssuer(s.issuerURL),
	}
	for _, o := range validateOptions {
		options = append(options, o)
	}

	// Parse and validate jwt
	decodedToken, err := jwt.Parse(tokenBytes, options...)
	if err != nil {
		return nil, fmt.Errorf("failed to decode token %w", err)
	}

	return &VerifyTokenOutput{
		Token:         decodedToken,
		PrivateClaims: getPrivateClaims(decodedToken),
	}, nil
}

func (s *jwtKeyManager) GetKeys(_ context.Context) ([]byte, error) {
	s.keySetLock.RLock()
	defer s.keySetLock.RUnlock()

	return json.Marshal(s.keySet)
}

// newLifecycle returns the lifecycle of JWT signing keys.
func (s *jwtKeyManager) newLifecycle() *keyLifecycle {
	return &keyLifecycle{
		logger:             s.logger,
		plugin:             s.provider,
		dbClient:           s.dbClient,
		create:             s.createJWSKey,
		onDecommissioning:  s.sendKeyDecommissionAlert,
		onTick:             s.resyncKeySet,
		recordStatusChange: s.recordStatusChange,
		description:        "signing key",
		usage:              models.AsymSigningKeyUsageJWS,
		pluginType:         s.providerPluginType,
		rotationPeriod:     s.keyRotationPeriod,
		decommissionPeriod: s.keyDecommissioningPeriod,
	}
}

func (s *jwtKeyManager) initializeKeySet(ctx context.Context) error {
	if _, err := s.lifecycle.initialize(ctx); err != nil {
		return err
	}

	return s.syncKeySet(ctx)
}

func (s *jwtKeyManager) RotateKey(ctx context.Context) (*models.AsymSigningKey, error) {
	key, err := s.lifecycle.rotate(ctx)
	if err != nil {
		return nil, err
	}

	// Other instances re-sync on the key's database event.
	s.resyncKeySet(ctx)

	return key, nil
}

// resyncKeySet re-syncs the key set, logging a failure. It runs on every background pass as well as on database
// events: an event missed while the event listener reconnects would otherwise leave a retired key in the key
// set, still verifying tokens, until the next event or a restart.
func (s *jwtKeyManager) resyncKeySet(ctx context.Context) {
	if err := s.syncKeySet(ctx); err != nil {
		s.logger.Errorf("failed to sync signing key set: %v", err)
	}
}

func (s *jwtKeyManager) startBackgroundTasks(ctx context.Context) {
	go s.listenForDBEvents(ctx)

	s.lifecycle.startBackgroundTasks(ctx)
}

func (s *jwtKeyManager) listenForDBEvents(ctx context.Context) {
	// Monitor db events for key updates
	subscriber := s.eventManager.Subscribe([]events.Subscription{{Type: events.AsymSigningKeySubscription}})
	defer s.eventManager.Unsubscribe(subscriber)

	for {
		_, err := subscriber.GetEvent(ctx)
		if err != nil {
			if errors.IsContextCanceledError(err) {
				return
			}
			s.logger.Errorf("error occurred while waiting for asym signing key event: %v", err)
			continue
		}

		s.logger.Info("received asymmetric signing key event, syncing local key set...")

		// Update key set
		if err := s.syncKeySet(ctx); err != nil {
			s.logger.Errorf("failed to sync signing key set: %v", err)
		}
	}
}

func (s *jwtKeyManager) sendKeyDecommissionAlert(ctx context.Context, decommissioningKey *models.AsymSigningKey) error {
	// The key is retired once its decommission period passes.
	retireTime := decommissioningStartedAt(decommissioningKey).Add(s.keyDecommissioningPeriod)

	// Query admin users
	adminUsers, err := s.dbClient.Users.GetUsers(ctx, &db.GetUsersInput{
		Filter: &db.UserFilter{
			Admin:  ptr.Bool(true),
			Active: true,
		},
	})
	if err != nil {
		return errors.Wrap(err, "failed to get admin users for key decommission alert")
	}

	if len(adminUsers.Users) == 0 {
		return nil
	}

	// Extract admin user IDs
	adminUserIDs := make([]string, len(adminUsers.Users))
	for i, user := range adminUsers.Users {
		adminUserIDs[i] = user.Metadata.ID
	}

	if err := s.emailEnqueuer.EnqueueEmail(ctx, &email.EnqueueEmailInput{
		UserIDs: adminUserIDs,
		Subject: "Signing Key Decommissioning",
		Builder: &builder.SigningKeyDecommissionEmail{
			KeyID:                    decommissioningKey.GetGlobalID(),
			DecommissioningStartedAt: decommissioningStartedAt(decommissioningKey),
			DeletionTime:             retireTime,
		},
	}); err != nil {
		return errors.Wrap(err, "failed to enqueue signing key decommission email")
	}

	return nil
}

// syncKeySet loads the JWK set from the JWT signing keys that can verify tokens: the active key and keys still
// decommissioning. Retired keys and checkpoint keys are never in it.
func (s *jwtKeyManager) syncKeySet(ctx context.Context) error {
	signingKeys, err := s.dbClient.AsymSigningKeys.GetAsymSigningKeys(ctx, &db.GetAsymSigningKeysInput{
		Filter: s.lifecycle.filter(models.AsymSigningKeyStatusActive, models.AsymSigningKeyStatusDecommissioning),
	})
	if err != nil {
		return fmt.Errorf("failed to query for existing signing keys: %w", err)
	}

	jwkList := []jwk.Key{}

	for _, key := range signingKeys.AsymSigningKeys {
		if key.PublicKey != nil {
			jwkKey, err := jwk.ParseKey(key.PublicKey)
			if err != nil {
				return fmt.Errorf("failed to convert public signing key to jwk: %w", err)
			}
			jwkList = append(jwkList, jwkKey)
		}
	}

	s.keySetLock.Lock()
	defer s.keySetLock.Unlock()

	s.keySet.Clear()

	for _, k := range jwkList {
		if err := s.keySet.AddKey(k); err != nil {
			return err
		}
	}

	return nil
}

// createJWSKey creates an RSA key with the provider and records its public JWK on the row. The JWK's key ID is
// its thumbprint (RFC 7638), which tokens carry as their kid.
func (s *jwtKeyManager) createJWSKey(ctx context.Context, key *models.AsymSigningKey) error {
	output, err := s.provider.Create(ctx, &signingkey.CreateKeyInput{KeyID: key.Metadata.ID, KeyType: signingkey.KeyTypeRSA})
	if err != nil {
		return err
	}

	publicJWK, err := newPublicJWK(output.PublicKey)
	if err != nil {
		return err
	}

	pubKeyBytes, err := json.Marshal(publicJWK)
	if err != nil {
		return fmt.Errorf("failed to marshal JWK key %v", err)
	}

	key.PubKeyID = publicJWK.KeyID()
	key.PublicKey = pubKeyBytes
	key.PluginData = output.KeyData

	return nil
}

// newPublicJWK returns the public JWK of an RS256 signing key, with its thumbprint as key ID.
func newPublicJWK(publicKey crypto.PublicKey) (jwk.Key, error) {
	if _, ok := publicKey.(*rsa.PublicKey); !ok {
		return nil, fmt.Errorf("signing key provider returned a %T, expected an RSA public key", publicKey)
	}

	publicJWK, err := jwk.FromRaw(publicKey)
	if err != nil {
		return nil, fmt.Errorf("failed to convert public key to JWK: %w", err)
	}
	if err = jwk.AssignKeyID(publicJWK); err != nil {
		return nil, err
	}
	if err = publicJWK.Set(jwk.AlgorithmKey, jwa.RS256); err != nil {
		return nil, err
	}
	if err = publicJWK.Set(jwk.KeyUsageKey, jwk.ForSignature); err != nil {
		return nil, err
	}

	return publicJWK, nil
}

// getPrivateClaims returns a map of the token's private claims
func getPrivateClaims(token jwt.Token) map[string]string {
	claimsMap := make(map[string]string)

	privClaims := token.PrivateClaims()
	for k, v := range privClaims {
		if strings.HasPrefix(k, privateClaimPrefix) {
			claimsMap[strings.TrimPrefix(k, privateClaimPrefix)] = v.(string)
		}
	}

	return claimsMap
}

// GetPrivateClaim returns the token's private claim with the given name, without its prefix.
func GetPrivateClaim(claim string, token jwt.Token) (string, bool) {
	if claim, ok := token.Get(privateClaimPrefix + claim); ok {
		if val, ok := claim.(string); ok {
			return val, true
		}
	}
	return "", false
}
