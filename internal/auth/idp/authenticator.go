// Package idp authenticates users with tokens from the configured external identity providers, creating a user on
// their first sign-in.
package idp

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/lestrrat-go/jwx/v2/jwt"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/apiserver/config"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/maintenance"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	terrors "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
)

type externalIdentity struct {
	ID       string
	Issuer   string
	Username string
	Email    string
}

// subjectClaim is the default claim that identifies a user.
const subjectClaim = "sub"

// Authenticator authenticates users with tokens from the configured identity providers.
type Authenticator struct {
	idpMap             map[string]config.IdpConfig
	oidcTokenVerifier  auth.OIDCTokenVerifier
	logger             logger.Logger
	dbClient           *db.Client
	maintenanceMonitor maintenance.Monitor
	adminUserEmail     string
}

// NewAuthenticator creates an instance of Authenticator. A user created on first SSO sign-in, through an IDP with
// AllowAdminBootstrap set, whose email matches adminUserEmail is made an admin.
func NewAuthenticator(
	ctx context.Context,
	identityProviders []config.IdpConfig,
	logger logger.Logger,
	dbClient *db.Client,
	maintenanceMonitor maintenance.Monitor,
	oidcConfigFetcher auth.OpenIDConfigFetcher,
	adminUserEmail string,
) *Authenticator {
	idpMap := make(map[string]config.IdpConfig)
	issuers := []string{}

	for _, idp := range identityProviders {
		if idp.ExternalIDClaim == "" {
			idp.ExternalIDClaim = subjectClaim
		}
		idpMap[idp.IssuerURL] = idp
		issuers = append(issuers, idp.IssuerURL)
	}

	oidcTokenVerifier := auth.NewOIDCTokenVerifier(ctx, issuers, oidcConfigFetcher, true)

	return &Authenticator{
		idpMap:             idpMap,
		oidcTokenVerifier:  oidcTokenVerifier,
		logger:             logger,
		dbClient:           dbClient,
		maintenanceMonitor: maintenanceMonitor,
		adminUserEmail:     strings.ToLower(adminUserEmail),
	}
}

// Use reports whether the token is from one of the configured identity providers.
func (u *Authenticator) Use(token jwt.Token) bool {
	_, ok := u.idpMap[token.Issuer()]
	return ok
}

// GetUsernameClaim returns the username from a JWT token
func (u *Authenticator) GetUsernameClaim(token jwt.Token) (string, error) {
	idp, ok := u.idpMap[token.Issuer()]
	if !ok {
		return "", errors.New("Identity provider not found for token with issuer " + token.Issuer())
	}

	username, ok := token.Get(idp.UsernameClaim)
	if !ok {
		return "", terrors.New("Token with issuer "+token.Issuer()+" is missing "+idp.UsernameClaim+" field", terrors.WithErrorCode(terrors.EUnauthorized))
	}

	// Claim values are arbitrary JSON, so a non-string username must be rejected rather than panic.
	usernameStr, ok := username.(string)
	if !ok {
		return "", terrors.New("Token with issuer "+token.Issuer()+" has a non-string "+idp.UsernameClaim+" field", terrors.WithErrorCode(terrors.EUnauthorized))
	}

	return usernameStr, nil
}

// Authenticate validates a user JWT and returns a UserCaller
func (u *Authenticator) Authenticate(ctx context.Context, tokenString string, useCache bool) (auth.Caller, error) {
	decodedToken, err := u.oidcTokenVerifier.VerifyToken(ctx, tokenString, []jwt.ValidateOption{})
	if err != nil {
		return nil, terrors.New(auth.ErrorReason(err), terrors.WithErrorCode(terrors.EUnauthorized))
	}

	issuer := decodedToken.Issuer()
	idp, ok := u.idpMap[issuer]
	if !ok {
		// This should never happen because the token will be invalid if the issuer isn't supported but we'll check just
		// in case
		return nil, fmt.Errorf("identity provider not found for issuer %s", issuer)
	}

	if !slices.Contains(decodedToken.Audience(), idp.ClientID) {
		return nil, terrors.New("token from issuer %s missing required aud %s", issuer, idp.ClientID, terrors.WithErrorCode(terrors.EUnauthorized))
	}

	externalID, err := getExternalIDClaim(decodedToken, idp.ExternalIDClaim)
	if err != nil {
		return nil, err
	}

	// Get user from DB, user will be created if this is the first login
	userModel, err := u.getUserWithExternalID(ctx, issuer, externalID)
	if err != nil {
		return nil, err
	}

	if userModel == nil && idp.ExternalIDClaim != subjectClaim {
		userModel, err = u.linkExternalIDToSubjectUser(ctx, issuer, decodedToken.Subject(), externalID, idp.ExternalIDClaim)
		if err != nil {
			return nil, err
		}
	}

	if userModel == nil {
		// The username and email claims are only needed to create the user; an existing user is found by their
		// external ID, so a sign-in isn't refused over claims that are no longer used.
		username, err := u.GetUsernameClaim(decodedToken)
		if err != nil {
			return nil, err
		}

		rawEmail, ok := decodedToken.Get("email")
		if !ok {
			return nil, terrors.New("email claim missing from token", terrors.WithErrorCode(terrors.EUnauthorized))
		}
		email, ok := rawEmail.(string)
		if !ok || email == "" {
			return nil, terrors.New("email claim in token is not a non-empty string", terrors.WithErrorCode(terrors.EUnauthorized))
		}

		userModel, err = u.createUser(ctx, &externalIdentity{
			Issuer:   issuer,
			ID:       externalID,
			Username: auth.ParseUsername(username),
			Email:    strings.ToLower(email),
		}, idp.EmailLinking)
		if err != nil {
			u.logger.WithContextFields(ctx).Errorf("Failed to create user in db: %v", err)
			return nil, terrors.Wrap(err, "failed to create user in db")
		}
	}

	// If user is not active (disabled via SCIM), return EUnauthorized.
	if !userModel.Active {
		return nil, terrors.New(
			"User has been disabled",
			terrors.WithErrorCode(terrors.EUnauthorized),
		)
	}

	return auth.NewUserCaller(
		userModel,
		auth.NewNamespaceMembershipAuthorizer(u.dbClient, &userModel.Metadata.ID, nil, useCache),
		u.dbClient,
		u.maintenanceMonitor,
		nil,
	), nil
}

// linkExternalIDToSubjectUser finds a user linked by the token's subject, which identified users before the
// IDP's external ID claim was configured, and links the external ID claim to them. Both values come from the
// same verified token, so this migrates existing users as they sign in.
func (u *Authenticator) linkExternalIDToSubjectUser(ctx context.Context, issuer, subject, externalID, claim string) (*models.User, error) {
	if subject == "" {
		return nil, nil
	}

	user, err := u.getUserWithExternalID(ctx, issuer, subject)
	if err != nil || user == nil {
		return user, err
	}

	// Ignore conflict errors since another instance may have already linked the external identity
	if err = u.dbClient.Users.LinkUserWithExternalID(ctx, issuer, externalID, user.Metadata.ID); err != nil && terrors.ErrorCode(err) != terrors.EConflict {
		return nil, terrors.Wrap(err, "failed to link user with external identity")
	}

	u.logger.WithContextFields(ctx).Infow("Linked user to the identity provider's external ID claim.",
		"userID", user.Metadata.ID,
		"issuer", issuer,
		"claim", claim,
	)

	return user, nil
}

func (u *Authenticator) getUserWithExternalID(ctx context.Context, issuer string, externalID string) (*models.User, error) {
	user, err := u.dbClient.Users.GetUserByExternalID(ctx, issuer, externalID)
	if err != nil {
		return nil, terrors.Wrap(err, "failed to get user by external identity")
	}
	return user, nil
}

func (u *Authenticator) createUser(ctx context.Context, identity *externalIdentity, emailLinking bool) (*models.User, error) {
	// Create user since this if the first time we've seen this user identity
	user, err := u.createUserWithExternalID(ctx, identity)
	if err != nil && terrors.ErrorCode(err) == terrors.EConflict {
		// The conflict error may be due to an existing user that is using the same username, an existing user
		// with the same email, or another instance creating the user for this external identity concurrently.

		linkedUser, lErr := u.getUserWithExternalID(ctx, identity.Issuer, identity.ID)
		if lErr != nil || linkedUser != nil {
			return linkedUser, lErr
		}

		// Query user by email to check if email matches
		user, err = u.dbClient.Users.GetUserByEmail(ctx, identity.Email)
		if err != nil {
			return nil, err
		}

		if user != nil {
			if err = u.linkExistingUserByEmail(ctx, identity, user, emailLinking); err != nil {
				return nil, err
			}
		} else {
			// User not found with email so we need to create a new user with a number added to their username
			resp, uErr := u.dbClient.Users.GetUsers(ctx, &db.GetUsersInput{Filter: &db.UserFilter{UsernamePrefix: &identity.Username}})
			if uErr != nil {
				return nil, uErr
			}

			totalCount, uErr := resp.PageInfo.TotalCount(ctx)
			if uErr != nil {
				return nil, uErr
			}

			newUsername := fmt.Sprintf("%s%d", identity.Username, totalCount+1)
			// Create user with new username
			user, err = u.createUserWithExternalID(ctx, &externalIdentity{
				ID:       identity.ID,
				Issuer:   identity.Issuer,
				Email:    identity.Email,
				Username: newUsername,
			})
			if err != nil {
				return nil, err
			}
		}
	} else if err != nil {
		return nil, err
	}

	return user, nil
}

// linkExistingUserByEmail links the external identity to an existing user with the same email. The email is only
// asserted by the IDP, so this is opt-in per IDP and limited to users with no external identity yet, such as a
// user created before SSO was enabled. An account that already signs in through SSO is never relinked.
func (u *Authenticator) linkExistingUserByEmail(ctx context.Context, identity *externalIdentity, user *models.User, emailLinking bool) error {
	if emailLinking {
		linked, err := u.dbClient.Users.HasExternalIdentity(ctx, user.Metadata.ID, nil)
		if err != nil {
			return terrors.Wrap(err, "failed to check user external identity")
		}

		if !linked {
			// Ignore conflict errors since another instance may have already linked the external identity
			if err = u.dbClient.Users.LinkUserWithExternalID(ctx, identity.Issuer, identity.ID, user.Metadata.ID); err != nil && terrors.ErrorCode(err) != terrors.EConflict {
				return terrors.Wrap(err, "failed to link user with external identity")
			}

			u.logger.WithContextFields(ctx).Infow("Linked an existing user to an external identity by email.",
				"userID", user.Metadata.ID,
				"issuer", identity.Issuer,
			)

			return nil
		}
	}

	u.logger.WithContextFields(ctx).Warnf(
		"Refused to link an external identity from issuer %s to existing user %s with the same email (email linking enabled: %t)",
		identity.Issuer, user.Metadata.ID, emailLinking,
	)

	return terrors.New(
		"an account with email %s already exists and can't be linked to this identity automatically; contact an administrator",
		identity.Email,
		terrors.WithErrorCode(terrors.EUnauthorized),
	)
}

func (u *Authenticator) createUserWithExternalID(ctx context.Context, identity *externalIdentity) (*models.User, error) {
	txContext, err := u.dbClient.Transactions.BeginTx(ctx)
	if err != nil {
		return nil, err
	}

	defer func() {
		if txErr := u.dbClient.Transactions.RollbackTx(txContext); txErr != nil {
			u.logger.WithContextFields(ctx).Errorf("failed to rollback tx for createUserWithExternalID: %v", txErr)
		}
	}()

	input := &models.User{
		Username: identity.Username,
		Email:    identity.Email,
		Active:   true, // Make sure this user is set as active or auth will fail.
		// The bootstrap admin is created on their first SSO sign-in rather than at startup, and only through an
		// IDP trusted to assert the admin's email.
		Admin: u.adminUserEmail != "" && identity.Email == u.adminUserEmail && u.idpMap[identity.Issuer].AllowAdminBootstrap,
	}

	user, err := u.dbClient.Users.CreateUser(txContext, input)
	if err != nil {
		return nil, err
	}

	err = u.dbClient.Users.LinkUserWithExternalID(txContext, identity.Issuer, identity.ID, user.Metadata.ID)
	if err != nil {
		return nil, err
	}

	// The new user is the actor, authenticated by the IdP token, with no session yet.
	callerCtx := auth.WithCaller(txContext, auth.NewUserCaller(user, nil, u.dbClient, nil, nil))
	if err = audit.CreateAuditEvent(callerCtx, u.dbClient, audit.UserSignInCreate(user)); err != nil {
		return nil, terrors.Wrap(err, "failed to create audit event")
	}

	if err := u.dbClient.Transactions.CommitTx(txContext); err != nil {
		return nil, err
	}

	if user.Admin {
		u.logger.WithContextFields(ctx).Infof("User with email %s created as admin on first sign-in.", user.Email)
	}

	return user, nil
}

// getExternalIDClaim returns the value of the claim that identifies the user. A missing claim is an error rather
// than a fallback to another claim, so users are never matched on an identifier the IDP wasn't configured for.
func getExternalIDClaim(token jwt.Token, claim string) (string, error) {
	var value string
	if claim == subjectClaim {
		value = token.Subject()
	} else if raw, ok := token.Get(claim); ok {
		if value, ok = raw.(string); !ok {
			return "", terrors.New(
				"token with issuer %s has a non-string %s claim used to identify users", token.Issuer(), claim,
				terrors.WithErrorCode(terrors.EUnauthorized),
			)
		}
	}

	if value == "" {
		return "", terrors.New(
			"token with issuer %s is missing the %s claim used to identify users", token.Issuer(), claim,
			terrors.WithErrorCode(terrors.EUnauthorized),
		)
	}

	return value, nil
}
