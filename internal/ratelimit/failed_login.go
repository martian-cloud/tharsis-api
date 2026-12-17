package ratelimit

//go:generate go tool mockery --name FailedLoginLimiter --inpackage --case underscore

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	stderrors "errors"
	"fmt"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/apiserver/config"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/ratelimit"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

const (
	// FailedLoginCredentials limits failed password and client secret logins, keyed by account and client IP.
	FailedLoginCredentials BucketType = "failed-login-credentials"
	// FailedLoginOIDC limits failed OIDC token logins, keyed by service account and client IP. It is separate and
	// higher, since CI jobs on a shared runner share an IP.
	FailedLoginOIDC BucketType = "failed-login-oidc"
	// FailedLoginIP limits failed password logins across all accounts, keyed by client IP.
	FailedLoginIP BucketType = "failed-login-ip"
)

// unknownServiceAccount is the account key shared by client IDs that match no service account. It can't be a TRN.
const unknownServiceAccount = "unknown service account"

// ErrLoginBlocked is returned by Do when the account has too many recent failed logins.
var ErrLoginBlocked = stderrors.New("login blocked by the failed login limit")

// FailedLoginLimiter limits failed logins for an account, whether or not the account exists.
type FailedLoginLimiter interface {
	// Do runs fn, the login's credential check, unless the account is blocked (ErrLoginBlocked). An unauthorized
	// error from fn counts as a failure. Reject a block like a failure, so it reveals nothing.
	Do(ctx context.Context, key LoginKey, fn func() error) error
}

// LoginKey is the account a login is limited on.
type LoginKey struct {
	bucket  BucketType
	account string
	// guessable is a credential a person chose, such as a password. Its logins reserve a token before the check,
	// so parallel guesses can't exceed the limit, and also count against the per-IP limit across accounts. Other
	// logins take a token only after a failure, so concurrent valid logins can't use up the limit.
	guessable bool
}

// UserLoginKey is the key for a password login, with the username or email as typed.
func UserLoginKey(login string) LoginKey {
	// Email and case variants of one username share a bucket, as they share the lookup.
	return LoginKey{bucket: FailedLoginCredentials, account: trn.TypeUser.Build(auth.ParseUsername(login)), guessable: true}
}

// ServiceAccountLoginKey is the key for a client secret login; serviceAccount is nil if none matched. Client secrets
// are generated, so they can't be guessed.
func ServiceAccountLoginKey(serviceAccount *models.ServiceAccount) LoginKey {
	return LoginKey{bucket: FailedLoginCredentials, account: serviceAccountKey(serviceAccount)}
}

// OIDCLoginKey is the key for an OIDC token login; serviceAccount is nil if none matched. Signed tokens can't be
// guessed.
func OIDCLoginKey(serviceAccount *models.ServiceAccount) LoginKey {
	return LoginKey{bucket: FailedLoginOIDC, account: serviceAccountKey(serviceAccount)}
}

type failedLoginLimiter struct {
	limiter *limiter
	logger  logger.Logger
	// hashKey is random per process, so a password typed as a username can't be recovered from the logs.
	hashKey []byte
}

// bucketKey is one bucket a login is limited on.
type bucketKey struct {
	bucket BucketType
	key    string
}

// NewFailedLoginLimiter creates the API's failed login limiter from the configured limits.
func NewFailedLoginLimiter(cfg *config.Config, store ratelimit.Store, logger logger.Logger) (FailedLoginLimiter, error) {
	limiter, err := newLimiter(store, failedLoginLimits(cfg), logger)
	if err != nil {
		return nil, fmt.Errorf("failed to create failed login limiter: %w", err)
	}
	return &failedLoginLimiter{limiter: limiter, logger: logger, hashKey: []byte(rand.Text())}, nil
}

func (f *failedLoginLimiter) Do(ctx context.Context, key LoginKey, fn func() error) error {
	if !key.guessable {
		return f.doCountingAfter(ctx, key, fn)
	}

	held, blocked := f.reserve(ctx, key)
	if blocked {
		return ErrLoginBlocked
	}

	err := fn()
	// An unauthorized error is a failed login; other errors, such as a DB failure, aren't the caller's fault.
	if errors.ErrorCode(err) == errors.EUnauthorized {
		return err
	}

	// Not cancelled with the request, so a client that disconnects after logging in still gets its token back.
	refundCtx := context.WithoutCancel(ctx)
	for _, token := range held {
		f.limiter.refund(refundCtx, token.bucket, token.key, 1)
	}
	return err
}

// reserve takes a token from each of key's buckets before the check, so parallel guesses can't exceed the limit.
// It returns the tokens held, which leaves out any a store error didn't take.
func (f *failedLoginLimiter) reserve(ctx context.Context, key LoginKey) ([]bucketKey, bool) {
	var held []bucketKey
	for _, bk := range f.bucketKeys(ctx, key) {
		result, checked := f.limiter.take(ctx, bk.bucket, bk.key, 1)
		if !result.Allowed {
			// Tokens already taken stay taken: retrying a blocked account counts against the source.
			f.logBlocked(ctx, key, bk.bucket)
			return nil, true
		}
		if checked {
			held = append(held, bk)
		}
	}
	return held, false
}

// doCountingAfter runs fn unless a bucket is empty, and takes a token from each only if fn fails.
func (f *failedLoginLimiter) doCountingAfter(ctx context.Context, key LoginKey, fn func() error) error {
	buckets := f.bucketKeys(ctx, key)
	for _, bk := range buckets {
		// A store error isn't a block.
		if result, checked := f.limiter.peek(ctx, bk.bucket, bk.key); checked && !result.Allowed {
			takesTotal.WithLabelValues(string(bk.bucket), "false").Inc()
			f.logBlocked(ctx, key, bk.bucket)
			return ErrLoginBlocked
		}
	}

	err := fn()
	// An unauthorized error is a failed login.
	if errors.ErrorCode(err) == errors.EUnauthorized {
		// Counted even if the client has gone, like a reserved token.
		takeCtx := context.WithoutCancel(ctx)
		for _, bk := range buckets {
			f.limiter.take(takeCtx, bk.bucket, bk.key, 1)
		}
	}
	return err
}

// bucketKeys returns the buckets key is limited on, the per-IP bucket first.
func (f *failedLoginLimiter) bucketKeys(ctx context.Context, key LoginKey) []bucketKey {
	// Hashed so the key has a fixed size and never holds what the client typed.
	sum := sha256.Sum256([]byte(key.account))
	accountKey := hex.EncodeToString(sum[:])

	var keys []bucketKey
	if clientIP := auth.GetClientIP(ctx); clientIP != "" {
		ipKey := clientIPKey(clientIP)
		accountKey += "|" + ipKey
		if key.guessable {
			keys = append(keys, bucketKey{bucket: FailedLoginIP, key: ipKey})
		}
	}
	return append(keys, bucketKey{bucket: key.bucket, key: accountKey})
}

func (f *failedLoginLimiter) logBlocked(ctx context.Context, key LoginKey, bucket BucketType) {
	limit := "account"
	if bucket == FailedLoginIP {
		limit = "ip"
	}
	f.logger.WithContextFields(ctx).Infow("Login blocked by the failed login limit",
		"accountHash", f.hashAccount(key.account),
		"clientIP", auth.GetClientIP(ctx),
		"limit", limit,
	)
}

// hashAccount matches log lines for one account within this process, without logging what was typed.
func (f *failedLoginLimiter) hashAccount(account string) string {
	mac := hmac.New(sha256.New, f.hashKey)
	mac.Write([]byte(account))
	return hex.EncodeToString(mac.Sum(nil))[:16]
}

// serviceAccountKey makes an account's TRN and global ID share a bucket, and unknown client IDs share one per IP,
// so random IDs can't create a key each.
func serviceAccountKey(serviceAccount *models.ServiceAccount) string {
	if serviceAccount == nil {
		return unknownServiceAccount
	}
	return serviceAccount.Metadata.TRN
}

// failedLoginLimits returns the configured limit for each failed login bucket type.
func failedLoginLimits(cfg *config.Config) map[BucketType]ratelimit.Limit {
	return map[BucketType]ratelimit.Limit{
		FailedLoginCredentials: {
			Capacity:   uint64(cfg.FailedLoginCredentialsRateLimitCapacity),
			RefillRate: cfg.FailedLoginCredentialsRateLimitRefillRate,
		},
		FailedLoginOIDC: {
			Capacity:   uint64(cfg.FailedLoginOIDCRateLimitCapacity),
			RefillRate: cfg.FailedLoginOIDCRateLimitRefillRate,
		},
		FailedLoginIP: {
			Capacity:   uint64(cfg.FailedLoginIPRateLimitCapacity),
			RefillRate: cfg.FailedLoginIPRateLimitRefillRate,
		},
	}
}
