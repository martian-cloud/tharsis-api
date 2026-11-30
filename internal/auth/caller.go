package auth

//go:generate go tool mockery --name Caller --inpackage --case underscore

import (
	"context"
	goerror "errors"
	"net/http"
	"strings"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models/types"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
)

// ErrNoCaller is the error returned when the context does not have a caller or a caller auth error
var ErrNoCaller = errors.New("Authentication is required", errors.WithErrorCode(errors.EUnauthorized))

// errMissingConstraints is the error returned when required constraints or permissions are missing.
var errMissingConstraints = goerror.New("missing required permissions or constraints")

// errInMaintenanceMode is the error returned when the system is in maintenance mode.
var errInMaintenanceMode = errors.New("System is currently in maintenance mode, only read operations are supported", errors.WithErrorCode(errors.EServiceUnavailable))

// Uses the context key pattern
type contextKey string

// contextKeyCaller accesses the caller object.
var contextKeyCaller = contextKey("caller")

// contextKeyCallerAuthError accesses an error that occurred while authenticating a caller
var contextKeyCallerAuthError = contextKey("caller error")

// contextKeySubject accesses the subject string.
var contextKeySubject = contextKey("subject")

// contextKeyClientIP accesses the requester's IP address.
var contextKeyClientIP = contextKey("client ip")

// contextKeyRequestID accesses the request's ID.
var contextKeyRequestID = contextKey("request id")

// contextKeyUserAgent accesses the requester's user agent.
var contextKeyUserAgent = contextKey("user agent")

func (c contextKey) String() string {
	return "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth " + string(c)
}

// GetCaller returns a context's caller.  Return nil if no caller was found on the context.
func GetCaller(ctx context.Context) Caller {
	caller, ok := ctx.Value(contextKeyCaller).(Caller)
	if !ok {
		return nil
	}
	return caller
}

// WithClientIP returns a context carrying the requester's IP address.
func WithClientIP(ctx context.Context, ip string) context.Context {
	return context.WithValue(ctx, contextKeyClientIP, ip)
}

// GetClientIP returns the requester's IP address added by WithClientIP, or an empty string when the context
// doesn't come from a request.
func GetClientIP(ctx context.Context) string {
	ip, _ := ctx.Value(contextKeyClientIP).(string)
	return ip
}

// WithRequestID returns a context carrying the request's ID.
func WithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, contextKeyRequestID, id)
}

// GetRequestID returns the request ID added by WithRequestID, or an empty string when the context
// doesn't come from a request.
func GetRequestID(ctx context.Context) string {
	id, _ := ctx.Value(contextKeyRequestID).(string)
	return id
}

// WithUserAgent returns a context carrying the requester's user agent.
func WithUserAgent(ctx context.Context, userAgent string) context.Context {
	return context.WithValue(ctx, contextKeyUserAgent, userAgent)
}

// GetUserAgent returns the user agent added by WithUserAgent, or an empty string when the context
// doesn't come from a request or the requester didn't send one.
func GetUserAgent(ctx context.Context) string {
	userAgent, _ := ctx.Value(contextKeyUserAgent).(string)
	return userAgent
}

// GetSubject returns a context's subject.  Return nil if no subject was found on the context.
func GetSubject(ctx context.Context) *string {
	subject, ok := ctx.Value(contextKeySubject).(string)
	if !ok {
		return nil
	}
	return &subject
}

// permissionTypeHandler allows delegating checks based on the permission type.
type permissionTypeHandler func(ctx context.Context, perm *models.Permission, checks *constraints) error

// noopPermissionHandler handles any use-cases where the permission is automatically granted for a caller.
func noopPermissionHandler(_ context.Context, _ *models.Permission, _ *constraints) error {
	return nil
}

// constraints defines permission constraints that should be checked
// when a subject is being authorized to modify or view a Tharsis resource.
type constraints struct {
	workspaceID    *string
	groupID        *string
	planID         *string
	applyID        *string
	policyCheckID  *string
	jobID          *string
	runID          *string
	teamID         *string
	userID         *string
	runnerID       *string
	namespacePaths []string // Group, workspace, namespace paths, etc.
}

// getConstraints returns a constraints struct.
func getConstraints(checks ...func(*constraints)) *constraints {
	constraint := &constraints{}
	for _, c := range checks {
		c(constraint)
	}

	return constraint
}

// WithWorkspaceID sets the WorkspaceID on constraints struct.
func WithWorkspaceID(id string) func(*constraints) {
	return func(c *constraints) {
		c.workspaceID = &id
	}
}

// WithNamespacePath sets the Namespace on constraints struct.
func WithNamespacePath(namespacePath string) func(*constraints) {
	return func(c *constraints) {
		c.namespacePaths = append(c.namespacePaths, namespacePath)
	}
}

// WithNamespacePaths sets the NamespacePaths on constraints struct.
func WithNamespacePaths(namespacePaths []string) func(*constraints) {
	return func(c *constraints) {
		c.namespacePaths = namespacePaths
	}
}

// WithPlanID sets the PlanID on constraints struct.
func WithPlanID(id string) func(*constraints) {
	return func(c *constraints) {
		c.planID = &id
	}
}

// WithApplyID sets the ApplyID on constraints struct.
func WithApplyID(id string) func(*constraints) {
	return func(c *constraints) {
		c.applyID = &id
	}
}

// WithPolicyCheckID sets the PolicyCheckID (policy check node ID) on constraints struct.
func WithPolicyCheckID(id string) func(*constraints) {
	return func(c *constraints) {
		c.policyCheckID = &id
	}
}

// WithJobID sets the JobID on constraints struct.
func WithJobID(id string) func(*constraints) {
	return func(c *constraints) {
		c.jobID = &id
	}
}

// WithRunID sets the RunID on constraints struct.
func WithRunID(id string) func(*constraints) {
	return func(c *constraints) {
		c.runID = &id
	}
}

// WithGroupID sets the GroupID on constraints struct.
func WithGroupID(id string) func(*constraints) {
	return func(c *constraints) {
		c.groupID = &id
	}
}

// WithUserID sets the UserID on constraints struct.
func WithUserID(id string) func(*constraints) {
	return func(c *constraints) {
		c.userID = &id
	}
}

// WithTeamID sets the TeamID on Constraints struct.
func WithTeamID(id string) func(*constraints) {
	return func(c *constraints) {
		c.teamID = &id
	}
}

// WithRunnerID sets the RunnerID on constraints struct.
func WithRunnerID(id string) func(*constraints) {
	return func(c *constraints) {
		c.runnerID = &id
	}
}

// System is the subject identifier for internal system calls.
const System = "system"

// SystemCaller is the caller subject for internal system calls
type SystemCaller struct{}

// GetSubject returns the subject identifier for this caller
func (s *SystemCaller) GetSubject() string {
	return System
}

// GetActor returns the actor for this caller
func (s *SystemCaller) GetActor() models.Actor {
	return models.SystemActor()
}

// IsAdminModeActivated returns true if the caller is an admin
func (s *SystemCaller) IsAdminModeActivated(_ context.Context) bool {
	// System caller is always an admin
	return true
}

// GetRootNamespaceMemberships returns the root namespaces the caller is a member of. The system caller
// is always an admin (IsAdminModeActivated returns true), so this is never used for filtering
// and returns an empty slice.
func (s *SystemCaller) GetRootNamespaceMemberships(_ context.Context) ([]models.MembershipNamespace, error) {
	return nil, nil
}

// RequirePermission will return an error if the caller doesn't have the specified permissions
func (s *SystemCaller) RequirePermission(_ context.Context, _ models.Permission, _ ...func(*constraints)) error {
	// Return nil because system caller is authorized to perform any action
	return nil
}

// RequireAccessToInheritableResource will return an error if the caller doesn't have access to the specified resource type
func (s *SystemCaller) RequireAccessToInheritableResource(_ context.Context, _ types.ModelType, _ ...func(*constraints)) error {
	// Return nil because system caller is authorized to perform any action
	return nil
}

// UnauthorizedError returns the unauthorized error for this specific caller type
func (s *SystemCaller) UnauthorizedError(_ context.Context, _ bool) error {
	return errors.New(
		"system caller is not authorized to perform this action",
		errors.WithErrorCode(errors.EForbidden),
	)
}

// GetNamespacePermissions returns an empty set. The system caller is always authorized via
// RequirePermission/RequireAccessToInheritableResource directly (see above), so it
// never needs to answer a subset-of-permissions question about itself.
func (s *SystemCaller) GetNamespacePermissions(_ context.Context, _ string) ([]*models.Permission, error) {
	return []*models.Permission{}, nil
}

// Caller represents a subject performing an API request
type Caller interface {
	GetSubject() string
	// GetActor returns the identity of this caller
	GetActor() models.Actor
	IsAdminModeActivated(ctx context.Context) bool
	// GetRootNamespaceMemberships returns the caller's deduplicated, top-most member namespaces. It is
	// only meaningful when IsAdminModeActivated returns false; admin/system callers have
	// unrestricted access and must be gated on IsAdminModeActivated before this is used for
	// filtering.
	GetRootNamespaceMemberships(ctx context.Context) ([]models.MembershipNamespace, error)
	RequirePermission(ctx context.Context, perms models.Permission, checks ...func(*constraints)) error
	RequireAccessToInheritableResource(ctx context.Context, modelType types.ModelType, checks ...func(*constraints)) error
	UnauthorizedError(ctx context.Context, hasViewerAccess bool) error
	// GetNamespacePermissions returns the set of permissions this caller holds at namespacePath,
	// keyed by Permission.String() — for example, verifying that whoever binds a role to a
	// workspace already holds everything in that role. Callers backed by namespace memberships
	// (UserCaller, ServiceAccountCaller) return their actual effective permission set at the
	// namespace, inherited from ancestors the same way RequirePermission is. JobCaller returns the
	// permissions granted by its workspace's WorkspaceRoleBinding when namespacePath is that
	// workspace's parent group or a descendant of it, and an empty slice otherwise. Other caller
	// types (SCIMCaller, FederatedRegistryCaller, VCSWorkspaceLinkCaller) are not backed by
	// namespace memberships or role bindings and always return an empty slice, failing closed on
	// any subset check rather than being silently skipped.
	GetNamespacePermissions(ctx context.Context, namespacePath string) ([]*models.Permission, error)
}

// WithCaller adds the caller to the context
func WithCaller(ctx context.Context, caller Caller) context.Context {
	return context.WithValue(ctx, contextKeyCaller, caller)
}

// WithCallerAuthenticationError adds the auth error to the context
func WithCallerAuthenticationError(ctx context.Context, err error) context.Context {
	return context.WithValue(ctx, contextKeyCallerAuthError, err)
}

// WithSubject adds the subject string to the context
func WithSubject(ctx context.Context, subject string) context.Context {
	return context.WithValue(ctx, contextKeySubject, subject)
}

// AuthorizeCaller verifies that a caller has been authenticated and returns the caller
func AuthorizeCaller(ctx context.Context) (Caller, error) {
	caller, ok := ctx.Value(contextKeyCaller).(Caller)
	if !ok {
		// Check if authentication error exists in the context
		authErr, ok := ctx.Value(contextKeyCallerAuthError).(error)
		if ok && authErr != nil {
			return nil, authErr
		}
		// No caller found on context
		return nil, ErrNoCaller
	}

	return caller, nil
}

// HandleCaller will invoke the provided callback based on the type of caller
func HandleCaller(
	ctx context.Context,
	userHandler func(ctx context.Context, caller *UserCaller) error,
	serviceAccountHandler func(ctx context.Context, caller *ServiceAccountCaller) error,
) error {
	caller, err := AuthorizeCaller(ctx)
	if err != nil {
		return err
	}

	switch c := caller.(type) {
	case *UserCaller:
		return userHandler(ctx, c)
	case *ServiceAccountCaller:
		return serviceAccountHandler(ctx, c)
	default:
		return errors.New("Invalid caller type", errors.WithErrorCode(errors.EForbidden))
	}
}

// FindToken returns the bearer token from an HTTP request or from the cookie.
func FindToken(r *http.Request, userSessionManager UserSessionManager) (string, error) {
	var tokenFromHeader, tokenFromCookie string
	// Get token from authorization header.
	bearer := r.Header.Get("Authorization")
	if len(bearer) > 7 && strings.ToUpper(bearer[0:6]) == "BEARER" {
		tokenFromHeader = bearer[7:]
	}

	// Check for token stored in request cookie
	accessTokenCookie, _ := r.Cookie(userSessionManager.GetUserSessionAccessTokenCookieName())
	if accessTokenCookie != nil {
		tokenFromCookie = accessTokenCookie.Value
	}

	if tokenFromCookie != "" && tokenFromHeader != "" {
		return "", errors.New("token cannot be set in both cookie and authorization header", errors.WithErrorCode(errors.EInvalid))
	} else if tokenFromCookie != "" {
		return tokenFromCookie, nil
	} else if tokenFromHeader != "" {
		return tokenFromHeader, nil
	}

	// No token found in header or cookie
	return "", nil
}
