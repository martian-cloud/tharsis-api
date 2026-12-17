package ratelimit

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/apiserver/config"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	terrors "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/ratelimit"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/ratelimit/memory"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
	"go.uber.org/zap/zaptest/observer"
)

var (
	testFailedLoginLimit     = ratelimit.Limit{Capacity: 2, RefillRate: 1.0 / 60}
	testFailedLoginOIDCLimit = ratelimit.Limit{Capacity: 4, RefillRate: 1.0 / 60}
	testFailedLoginIPLimit   = ratelimit.Limit{Capacity: 3, RefillRate: 1.0 / 60}

	alice = trn.TypeUser.Build("alice")
	bob   = trn.TypeUser.Build("bob")

	errDB = errors.New("db unavailable")
	// errRejected is a credential check's error for bad credentials.
	errRejected = terrors.New("invalid username or password", terrors.WithErrorCode(terrors.EUnauthorized))
)

// newTestFailedLoginLimiter creates a failed login limiter whose store errors go to reportError, if set.
func newTestFailedLoginLimiter(t *testing.T, store ratelimit.Store, reportError func(context.Context, BucketType, error)) (*failedLoginLimiter, *observer.ObservedLogs) {
	log, observed := logger.NewForTest()
	l, err := newLimiter(store, map[BucketType]ratelimit.Limit{
		FailedLoginCredentials: testFailedLoginLimit,
		FailedLoginOIDC:        testFailedLoginOIDCLimit,
		FailedLoginIP:          testFailedLoginIPLimit,
	}, log)
	require.NoError(t, err)
	if reportError != nil {
		l.reportError = reportError
	}
	return &failedLoginLimiter{limiter: l, logger: log, hashKey: []byte("test key")}, observed
}

// accountKey is the store key the limiter builds for an account and IP.
func accountKey(account string, ip string) string {
	sum := sha256.Sum256([]byte(account))
	key := hex.EncodeToString(sum[:])
	if ip != "" {
		key += "|" + ip
	}
	return key
}

// loginKind is how a loginTry logs in.
type loginKind int

const (
	password loginKind = iota
	clientSecret
	oidcToken
)

// loginTry is one login attempt; an empty ip means no client IP is known.
type loginTry struct {
	// account is a user TRN for a password login. Service account logins use serviceAccount instead.
	account string
	ip      string
	kind    loginKind
	// serviceAccount is the service account the client ID matched; nil for an unknown client ID.
	serviceAccount *models.ServiceAccount
}

func (l loginTry) ctx(t *testing.T) context.Context {
	if l.ip == "" {
		return t.Context()
	}
	return auth.WithClientIP(t.Context(), l.ip)
}

func (l loginTry) key() LoginKey {
	switch l.kind {
	case clientSecret:
		return ServiceAccountLoginKey(l.serviceAccount)
	case oidcToken:
		return OIDCLoginKey(l.serviceAccount)
	default:
		return UserLoginKey(strings.TrimPrefix(l.account, trn.TypeUser.Build("")))
	}
}

// do runs a login whose credential check returns checkErr, and reports whether the check ran.
func (l loginTry) do(t *testing.T, limiter FailedLoginLimiter, checkErr error) (bool, error) {
	checked := false
	err := limiter.Do(l.ctx(t), l.key(), func() error {
		checked = true
		return checkErr
	})
	return checked, err
}

func (l loginTry) fail(t *testing.T, limiter FailedLoginLimiter) {
	l.do(t, limiter, errRejected)
}

func users(ip string, names ...string) []loginTry {
	tries := make([]loginTry, 0, len(names))
	for _, name := range names {
		tries = append(tries, loginTry{account: trn.TypeUser.Build(name), ip: ip})
	}
	return tries
}

func unknownServiceAccounts(ip string, kind loginKind, count int) []loginTry {
	tries := make([]loginTry, count)
	for i := range tries {
		tries[i] = loginTry{ip: ip, kind: kind}
	}
	return tries
}

func repeat(try loginTry, count int) []loginTry {
	tries := make([]loginTry, count)
	for i := range tries {
		tries[i] = try
	}
	return tries
}

func TestFailedLoginLimiterBlocking(t *testing.T) {
	aliceNoIP := loginTry{account: alice}
	aliceIP1 := loginTry{account: alice, ip: "10.0.0.1"}
	knownSA := &models.ServiceAccount{Metadata: models.ResourceMetadata{TRN: trn.TypeServiceAccount.Build("group/sa")}}
	saIP1 := loginTry{ip: "10.0.0.1", kind: clientSecret, serviceAccount: knownSA}
	oidcIP1 := loginTry{ip: "10.0.0.1", kind: oidcToken, serviceAccount: knownSA}

	tests := []struct {
		name string
		// failures are made in order before the check.
		failures      []loginTry
		check         loginTry
		expectBlocked bool
		expectLimit   string
	}{
		{name: "account blocked after its failures", failures: repeat(aliceNoIP, 2), check: aliceNoIP, expectBlocked: true, expectLimit: "account"},
		{name: "other accounts unaffected", failures: repeat(aliceNoIP, 2), check: loginTry{account: bob}},
		{name: "account blocked for the IP that failed", failures: repeat(aliceIP1, 2), check: aliceIP1, expectBlocked: true, expectLimit: "account"},
		{name: "account not blocked for other IPs", failures: repeat(aliceIP1, 2), check: loginTry{account: alice, ip: "10.0.0.2"}},
		{name: "IP blocked across accounts", failures: users("10.0.0.1", "a", "b", "c"), check: users("10.0.0.1", "d")[0], expectBlocked: true, expectLimit: "ip"},
		{name: "other IPs unaffected by an IP block", failures: users("10.0.0.1", "a", "b", "c"), check: users("10.0.0.2", "d")[0]},
		{name: "retrying a blocked account counts against the IP", failures: repeat(aliceIP1, 3), check: loginTry{account: bob, ip: "10.0.0.1"}, expectBlocked: true, expectLimit: "ip"},
		{name: "IPv6 account blocked across the same /64", failures: []loginTry{{account: alice, ip: "2001:db8:1:2::1"}, {account: alice, ip: "2001:db8:1:2::2"}}, check: loginTry{account: alice, ip: "2001:db8:1:2::3"}, expectBlocked: true, expectLimit: "account"},
		{name: "IPv6 IP blocked across the same /64", failures: users("2001:db8:1:2::1", "a", "b", "c"), check: users("2001:db8:1:2:ffff::4", "d")[0], expectBlocked: true, expectLimit: "ip"},
		{name: "IPv6 in another /64 unaffected", failures: users("2001:db8:1:2::1", "a", "b", "c"), check: users("2001:db8:1:3::1", "d")[0]},
		{name: "a user and a service account with the same name don't share a bucket", failures: users("10.0.0.1", "group/sa", "group/sa"), check: saIP1},
		{name: "client secret failures don't count against the IP", failures: unknownServiceAccounts("10.0.0.1", clientSecret, 4), check: aliceIP1},
		{name: "client secret logins aren't blocked by the IP limit", failures: users("10.0.0.1", "a", "b", "c"), check: saIP1},
		{name: "client secret account blocked for the IP that failed", failures: repeat(saIP1, 2), check: saIP1, expectBlocked: true, expectLimit: "account"},
		{name: "unknown client IDs share one bucket per IP", failures: unknownServiceAccounts("10.0.0.1", clientSecret, 2), check: unknownServiceAccounts("10.0.0.1", clientSecret, 1)[0], expectBlocked: true, expectLimit: "account"},
		{name: "unknown client IDs from another IP unaffected", failures: unknownServiceAccounts("10.0.0.1", clientSecret, 2), check: unknownServiceAccounts("10.0.0.2", clientSecret, 1)[0]},
		{name: "a known service account isn't blocked by unknown client IDs", failures: unknownServiceAccounts("10.0.0.1", clientSecret, 2), check: saIP1},
		{name: "OIDC has its own, higher limit", failures: repeat(oidcIP1, 3), check: oidcIP1},
		{name: "OIDC blocked after its own limit", failures: repeat(oidcIP1, 4), check: oidcIP1, expectBlocked: true, expectLimit: "account"},
		{name: "OIDC failures don't block client secret logins", failures: repeat(oidcIP1, 4), check: saIP1},
		{name: "client secret failures don't block OIDC logins", failures: repeat(saIP1, 2), check: oidcIP1},
		{name: "OIDC logins aren't blocked by the IP limit", failures: users("10.0.0.1", "a", "b", "c"), check: oidcIP1},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			limiter, observed := newTestFailedLoginLimiter(t, memory.New(t.Context()), nil)

			for _, failure := range test.failures {
				failure.fail(t, limiter)
			}
			before := observed.FilterMessage("Login blocked by the failed login limit").Len()

			checked, err := test.check.do(t, limiter, nil)
			blocked := observed.FilterMessage("Login blocked by the failed login limit").All()[before:]
			if !test.expectBlocked {
				assert.NoError(t, err)
				assert.True(t, checked)
				assert.Empty(t, blocked)
				return
			}

			assert.Equal(t, ErrLoginBlocked, err)
			assert.False(t, checked, "a blocked login isn't checked")
			require.Len(t, blocked, 1)
			assert.Equal(t, test.expectLimit, blocked[0].ContextMap()["limit"])
			assert.Equal(t, limiter.hashAccount(test.check.key().account), blocked[0].ContextMap()["accountHash"])
		})
	}
}

func TestFailedLoginLimiterOnlyCountsUnauthorizedErrors(t *testing.T) {
	tests := []struct {
		name string
		ip   string
		// checkErr is what every credential check returns.
		checkErr     error
		expectCounts bool
	}{
		{name: "success, account bucket only"},
		{name: "success, account and IP buckets", ip: "10.0.0.1"},
		{name: "other errors, account and IP buckets", ip: "10.0.0.1", checkErr: errDB},
		{name: "internal Tharsis errors", ip: "10.0.0.1", checkErr: terrors.New("failed to get user")},
		{name: "unauthorized errors", ip: "10.0.0.1", checkErr: errRejected, expectCounts: true},
		{name: "wrapped unauthorized errors", ip: "10.0.0.1", checkErr: fmt.Errorf("checking login: %w", errRejected), expectCounts: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			limiter, _ := newTestFailedLoginLimiter(t, memory.New(t.Context()), nil)
			try := loginTry{account: alice, ip: test.ip}

			// More logins than the account and IP capacities.
			for i := 0; i < 2; i++ {
				checked, err := try.do(t, limiter, test.checkErr)
				require.True(t, checked, "login %d", i+1)
				assert.Equal(t, test.checkErr, err, "the check's error is returned as is")
			}
			_, err := try.do(t, limiter, test.checkErr)
			if test.expectCounts {
				assert.Equal(t, ErrLoginBlocked, err)
			} else {
				assert.Equal(t, test.checkErr, err)
			}
		})
	}
}

func TestFailedLoginLimiterCountsUnguessableAfterTheCheck(t *testing.T) {
	serviceAccount := &models.ServiceAccount{Metadata: models.ResourceMetadata{TRN: trn.TypeServiceAccount.Build("group/sa")}}
	tests := []struct {
		name   string
		kind   loginKind
		bucket BucketType
		limit  ratelimit.Limit
	}{
		{name: "client secret", kind: clientSecret, bucket: FailedLoginCredentials, limit: testFailedLoginLimit},
		{name: "OIDC token", kind: oidcToken, bucket: FailedLoginOIDC, limit: testFailedLoginOIDCLimit},
	}

	for _, test := range tests {
		try := loginTry{ip: "10.0.0.1", kind: test.kind, serviceAccount: serviceAccount}

		t.Run(test.name+": concurrent logins don't use up the limit", func(t *testing.T) {
			limiter, _ := newTestFailedLoginLimiter(t, memory.New(t.Context()), nil)
			logins := int(test.limit.Capacity) * 2

			// Every check waits until all have started, so all are in flight at once.
			var started sync.WaitGroup
			started.Add(logins)
			errs := make(chan error, logins)
			for i := 0; i < logins; i++ {
				go func() {
					ran := false
					err := limiter.Do(try.ctx(t), try.key(), func() error {
						ran = true
						started.Done()
						started.Wait()
						return nil
					})
					if !ran {
						started.Done() // a blocked login never reaches the check
					}
					errs <- err
				}()
			}
			for i := 0; i < logins; i++ {
				assert.NoError(t, <-errs)
			}
		})

		t.Run(test.name+": store errors don't block", func(t *testing.T) {
			storeErr := errors.New("redis unavailable")
			store := ratelimit.NewMockStore(t)
			store.On("Peek", mock.Anything, mock.Anything, test.limit).Return(nil, storeErr).Once()
			store.On("Take", mock.Anything, mock.Anything, test.limit, uint64(1)).Return(nil, storeErr).Once()
			var reported []BucketType
			limiter, _ := newTestFailedLoginLimiter(t, store, func(_ context.Context, bucket BucketType, _ error) {
				reported = append(reported, bucket)
			})

			checked, err := try.do(t, limiter, errRejected)
			assert.True(t, checked)
			assert.Equal(t, errRejected, err)
			assert.Equal(t, []BucketType{test.bucket, test.bucket}, reported, "the read and the failure's take")
		})

		t.Run(test.name+": takes are counted, reads aren't", func(t *testing.T) {
			limiter, _ := newTestFailedLoginLimiter(t, memory.New(t.Context()), nil)
			allowed := takesTotal.WithLabelValues(string(test.bucket), "true")
			denied := takesTotal.WithLabelValues(string(test.bucket), "false")
			allowedBefore, deniedBefore := counterValue(t, allowed), counterValue(t, denied)

			for i := uint64(0); i < 3; i++ {
				_, err := try.do(t, limiter, nil)
				require.NoError(t, err)
			}
			assert.Equal(t, allowedBefore, counterValue(t, allowed), "successful logins only read the bucket")

			for i := uint64(0); i < test.limit.Capacity; i++ {
				try.fail(t, limiter)
			}
			_, err := try.do(t, limiter, nil)
			require.Equal(t, ErrLoginBlocked, err)
			assert.Equal(t, float64(test.limit.Capacity), counterValue(t, allowed)-allowedBefore, "a failure takes a token")
			assert.Equal(t, float64(1), counterValue(t, denied)-deniedBefore, "a block counts as denied")
		})
	}
}

func TestFailedLoginLimiterStore(t *testing.T) {
	storeErr := errors.New("redis unavailable")
	aliceKey := "failed-login-credentials:" + accountKey(alice, "")
	aliceIPKey := "failed-login-credentials:" + accountKey(alice, "10.0.0.1")

	tests := []struct {
		name string
		ip   string
		// setup sets the store's expectations; the mock fails the test on any other call.
		setup func(store *ratelimit.MockStore)
		// cancel cancels the request context during the credential check.
		cancel        bool
		expectBlocked bool
		expectErrors  []BucketType
	}{
		{
			name: "successful login gives the token back",
			setup: func(store *ratelimit.MockStore) {
				store.On("Take", mock.Anything, aliceKey, testFailedLoginLimit, uint64(1)).Return(&ratelimit.Result{Allowed: true}, nil)
				store.On("Refund", mock.Anything, aliceKey, testFailedLoginLimit, uint64(1)).Return(nil).Once()
			},
		},
		{
			name: "refund isn't cancelled with the request",
			setup: func(store *ratelimit.MockStore) {
				store.On("Take", mock.Anything, aliceKey, testFailedLoginLimit, uint64(1)).Return(&ratelimit.Result{Allowed: true}, nil)
				notCancelled := mock.MatchedBy(func(ctx context.Context) bool { return ctx.Err() == nil })
				store.On("Refund", notCancelled, aliceKey, testFailedLoginLimit, uint64(1)).Return(nil).Once()
			},
			cancel: true,
		},
		{
			name: "blocked login refunds nothing",
			setup: func(store *ratelimit.MockStore) {
				store.On("Take", mock.Anything, aliceKey, testFailedLoginLimit, uint64(1)).Return(&ratelimit.Result{Limit: 2}, nil)
			},
			expectBlocked: true,
		},
		{
			name: "account bucket error is allowed and refunds nothing",
			setup: func(store *ratelimit.MockStore) {
				store.On("Take", mock.Anything, aliceKey, testFailedLoginLimit, uint64(1)).Return(nil, storeErr)
			},
			expectErrors: []BucketType{FailedLoginCredentials},
		},
		{
			name: "IP bucket error is allowed and only the account token is refunded",
			ip:   "10.0.0.1",
			setup: func(store *ratelimit.MockStore) {
				store.On("Take", mock.Anything, "failed-login-ip:10.0.0.1", testFailedLoginIPLimit, uint64(1)).Return(nil, storeErr)
				store.On("Take", mock.Anything, aliceIPKey, testFailedLoginLimit, uint64(1)).Return(&ratelimit.Result{Allowed: true}, nil)
				store.On("Refund", mock.Anything, aliceIPKey, testFailedLoginLimit, uint64(1)).Return(nil).Once()
			},
			expectErrors: []BucketType{FailedLoginIP},
		},
		{
			name: "refund error is reported",
			setup: func(store *ratelimit.MockStore) {
				store.On("Take", mock.Anything, aliceKey, testFailedLoginLimit, uint64(1)).Return(&ratelimit.Result{Allowed: true}, nil)
				store.On("Refund", mock.Anything, aliceKey, testFailedLoginLimit, uint64(1)).Return(storeErr).Once()
			},
			expectErrors: []BucketType{FailedLoginCredentials},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			store := ratelimit.NewMockStore(t)
			test.setup(store)

			var reported []BucketType
			limiter, _ := newTestFailedLoginLimiter(t, store, func(_ context.Context, bucket BucketType, err error) {
				assert.Equal(t, storeErr, err)
				reported = append(reported, bucket)
			})

			ctx, cancel := context.WithCancel(loginTry{ip: test.ip}.ctx(t))
			defer cancel()
			err := limiter.Do(ctx, UserLoginKey("alice"), func() error {
				if test.cancel {
					cancel()
				}
				return nil
			})

			if test.expectBlocked {
				assert.Equal(t, ErrLoginBlocked, err)
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, test.expectErrors, reported)
		})
	}
}

func TestFailedLoginLimiterKeys(t *testing.T) {
	saTRN := trn.TypeServiceAccount.Build("group/sa")
	serviceAccount := &models.ServiceAccount{Metadata: models.ResourceMetadata{ID: "sa-id", TRN: saTRN}}

	tests := []struct {
		name string
		key  LoginKey
		ip   string
		// expectBucket and expectAccount are the account bucket and what its key is hashed from.
		expectBucket  BucketType
		expectAccount string
		expectIPLimit bool
		// expectCountAfter reads the bucket before the check and takes a token after the failure.
		expectCountAfter bool
	}{
		{name: "user", key: UserLoginKey("alice"), ip: "10.0.0.1", expectBucket: FailedLoginCredentials, expectAccount: alice, expectIPLimit: true},
		{name: "no client IP", key: UserLoginKey("alice"), expectBucket: FailedLoginCredentials, expectAccount: alice},
		{name: "oversized username", key: UserLoginKey(strings.Repeat("x", 1<<20)), ip: "10.0.0.1", expectBucket: FailedLoginCredentials, expectAccount: trn.TypeUser.Build(strings.Repeat("x", 1<<20)), expectIPLimit: true},
		{name: "IPv6 grouped by /64", key: UserLoginKey("alice"), ip: "2001:db8:1:2::1", expectBucket: FailedLoginCredentials, expectAccount: alice, expectIPLimit: true},
		{name: "email form shares the username's bucket", key: UserLoginKey("alice@infor.com"), ip: "10.0.0.1", expectBucket: FailedLoginCredentials, expectAccount: alice, expectIPLimit: true},
		{name: "case variants share the username's bucket", key: UserLoginKey("ALice"), ip: "10.0.0.1", expectBucket: FailedLoginCredentials, expectAccount: alice, expectIPLimit: true},
		{name: "case variants of the email form share the username's bucket", key: UserLoginKey("Alice@Infor.com"), ip: "10.0.0.1", expectBucket: FailedLoginCredentials, expectAccount: alice, expectIPLimit: true},
		{name: "known service account", key: ServiceAccountLoginKey(serviceAccount), ip: "10.0.0.1", expectBucket: FailedLoginCredentials, expectAccount: saTRN, expectCountAfter: true},
		{name: "unknown service account", key: ServiceAccountLoginKey(nil), ip: "10.0.0.1", expectBucket: FailedLoginCredentials, expectAccount: unknownServiceAccount, expectCountAfter: true},
		{name: "OIDC known service account", key: OIDCLoginKey(serviceAccount), ip: "10.0.0.1", expectBucket: FailedLoginOIDC, expectAccount: saTRN, expectCountAfter: true},
		{name: "OIDC unknown service account", key: OIDCLoginKey(nil), ip: "10.0.0.1", expectBucket: FailedLoginOIDC, expectAccount: unknownServiceAccount, expectCountAfter: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var keys []string
			store := ratelimit.NewMockStore(t)
			store.On("Take", mock.Anything, mock.Anything, mock.Anything, uint64(1)).
				Run(func(args mock.Arguments) { keys = append(keys, args.String(1)+" take") }).
				Return(&ratelimit.Result{Allowed: true}, nil).Maybe()
			store.On("Peek", mock.Anything, mock.Anything, mock.Anything).
				Run(func(args mock.Arguments) { keys = append(keys, args.String(1)+" peek") }).
				Return(&ratelimit.Result{Allowed: true}, nil).Maybe()
			limiter, _ := newTestFailedLoginLimiter(t, store, nil)

			// Failed, so nothing is refunded.
			_ = limiter.Do(loginTry{ip: test.ip}.ctx(t), test.key, func() error { return errRejected })

			ipGroup := ""
			if test.ip != "" {
				ipGroup = clientIPKey(test.ip)
			}
			account := string(test.expectBucket) + ":" + accountKey(test.expectAccount, ipGroup)
			expect := []string{account + " take"}
			if test.expectIPLimit {
				expect = append([]string{"failed-login-ip:" + ipGroup + " take"}, expect...)
			}
			if test.expectCountAfter {
				expect = []string{account + " peek", account + " take"}
			}
			assert.Equal(t, expect, keys)
			assert.LessOrEqual(t, len(account), len(test.expectBucket)+1+64+1+len(ipGroup), "fixed size, whatever was sent")
		})
	}
}

func TestFailedLoginLimiterLogs(t *testing.T) {
	typed := "my-password-typed-as-username"
	limiter, observed := newTestFailedLoginLimiter(t, memory.New(t.Context()), nil)
	try := loginTry{account: trn.TypeUser.Build(typed), ip: "10.0.0.1"}

	for i := 0; i < 2; i++ {
		try.fail(t, limiter)
	}
	assert.Zero(t, observed.Len(), "failures are logged by the caller, which knows why")

	_, err := try.do(t, limiter, nil)
	require.Equal(t, ErrLoginBlocked, err)
	require.Equal(t, 1, observed.Len())
	entry := observed.All()[0]
	fields := entry.ContextMap()
	assert.Equal(t, "Login blocked by the failed login limit", entry.Message)
	assert.Equal(t, limiter.hashAccount(try.account), fields["accountHash"])
	assert.Len(t, fields["accountHash"], 16)
	assert.Equal(t, "10.0.0.1", fields["clientIP"])
	assert.Equal(t, "account", fields["limit"])
	for _, value := range fields {
		assert.NotContains(t, value, typed, "what was typed never appears in the log")
	}
}

func TestFailedLoginLimiterHashAccount(t *testing.T) {
	log, _ := logger.NewForTest()
	first, err := NewFailedLoginLimiter(rateLimitConfig(), memory.New(t.Context()), log)
	require.NoError(t, err)
	second, err := NewFailedLoginLimiter(rateLimitConfig(), memory.New(t.Context()), log)
	require.NoError(t, err)
	hash := first.(*failedLoginLimiter).hashAccount

	assert.Equal(t, hash(alice), hash(alice), "stable within a process")
	assert.NotEqual(t, hash(alice), hash(bob))
	assert.NotEqual(t, hash(alice), second.(*failedLoginLimiter).hashAccount(alice), "keyed per limiter")
}

func TestFailedLoginLimits(t *testing.T) {
	assert.Equal(t, map[BucketType]ratelimit.Limit{
		FailedLoginCredentials: {Capacity: 5, RefillRate: 0.5},
		FailedLoginOIDC:        {Capacity: 30, RefillRate: 0.1},
		FailedLoginIP:          {Capacity: 20, RefillRate: 0.25},
	}, failedLoginLimits(rateLimitConfig()))
}

func TestNewFailedLoginLimiter(t *testing.T) {
	tests := []struct {
		name      string
		modify    func(cfg *config.Config)
		expectErr string
	}{
		{name: "valid", modify: func(*config.Config) {}},
		{
			// The request limits belong to New.
			name:   "request limits are ignored",
			modify: func(cfg *config.Config) { cfg.HTTPRateLimitCapacity = 0 },
		},
		{
			name:      "invalid account limit",
			modify:    func(cfg *config.Config) { cfg.FailedLoginCredentialsRateLimitRefillRate = 0 },
			expectErr: `failed to create failed login limiter: invalid limit for rate limit bucket "failed-login-credentials": rate limit refill rate must be a positive number`,
		},
		{
			name:      "invalid OIDC limit",
			modify:    func(cfg *config.Config) { cfg.FailedLoginOIDCRateLimitCapacity = 0 },
			expectErr: `failed to create failed login limiter: invalid limit for rate limit bucket "failed-login-oidc": rate limit capacity must be greater than 0`,
		},
		{
			name:      "invalid IP limit",
			modify:    func(cfg *config.Config) { cfg.FailedLoginIPRateLimitCapacity = 0 },
			expectErr: `failed to create failed login limiter: invalid limit for rate limit bucket "failed-login-ip": rate limit capacity must be greater than 0`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			cfg := rateLimitConfig()
			test.modify(cfg)
			log, _ := logger.NewForTest()

			limiter, err := NewFailedLoginLimiter(cfg, ratelimit.NewMockStore(t), log)
			if test.expectErr != "" {
				assert.EqualError(t, err, test.expectErr)
				assert.Nil(t, limiter)
				return
			}
			require.NoError(t, err)
			assert.NotNil(t, limiter)
		})
	}
}
