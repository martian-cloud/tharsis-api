package auth

import (
	"context"
	"strings"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/maintenance"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models/types"
	terrors "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
)

// UserCaller represents a user subject
type UserCaller struct {
	User               *models.User
	UserSessionID      *string
	authorizer         Authorizer
	dbClient           *db.Client
	maintenanceMonitor maintenance.Monitor
	teamListCache      []models.Team // lazy init
}

// NewUserCaller returns a new UserCaller
func NewUserCaller(
	user *models.User,
	authorizer Authorizer,
	dbClient *db.Client,
	maintenanceMonitor maintenance.Monitor,
	userSessionID *string,
) *UserCaller {
	return &UserCaller{
		User:               user,
		UserSessionID:      userSessionID,
		authorizer:         authorizer,
		dbClient:           dbClient,
		maintenanceMonitor: maintenanceMonitor,
	}
}

// GetSubject returns the subject identifier for this caller
func (u *UserCaller) GetSubject() string {
	return u.User.Email
}

// GetNamespacePermissions returns the set of permissions this user holds at namespacePath,
// inherited from ancestor namespaces the same way RequirePermission is.
func (u *UserCaller) GetNamespacePermissions(ctx context.Context, namespacePath string) ([]*models.Permission, error) {
	effective, err := u.authorizer.GetEffectivePermissions(ctx, namespacePath)
	if err != nil {
		return nil, err
	}

	perms := make([]*models.Permission, 0, len(effective))
	for _, p := range effective {
		permCopy := p
		perms = append(perms, &permCopy)
	}

	return perms, nil
}

// GetActor returns the actor for this caller
func (u *UserCaller) GetActor() models.Actor {
	return models.NewUserActor(u.User.Metadata.ID).WithSubject(u.GetSubject())
}

// IsAdminModeActivated returns true if the caller is an admin with admin mode currently active.
func (u *UserCaller) IsAdminModeActivated(ctx context.Context) bool {
	// If user is not an admin we can short circuit and return false
	if !u.User.Admin {
		return false
	}

	// If user is an admin, check if admin mode is active by querying the database for the user
	// to ensure that we get the latest value of the admin mode expiration timestamp
	user, err := u.dbClient.Users.GetUserByID(ctx, u.User.Metadata.ID)
	if err != nil || user == nil {
		return false
	}

	return user.IsAdminModeActive()
}

// UnauthorizedError returns the unauthorized error for this specific caller type
func (u *UserCaller) UnauthorizedError(_ context.Context, hasViewerAccess bool) error {
	// If subject has at least viewer permissions then return 403, if not, return 404
	if hasViewerAccess {
		return terrors.New(
			"user %s is not authorized to perform the requested operation: ensure that the user has been added as a member to the group/workspace with the role required to perform the requested operation",
			u.GetSubject(),
			terrors.WithErrorCode(terrors.EForbidden),
		)
	}

	return terrors.New(
		"either the requested resource does not exist or the user %s is not authorized to perform the requested operation: ensure that the user has been added as a member to the group/workspace with the role required to perform the requested operation",
		u.GetSubject(),
		terrors.WithErrorCode(terrors.ENotFound),
	)
}

// GetRootNamespaceMemberships returns the deduplicated, team-aware top-most namespaces the user
// is a member of. Only meaningful when IsAdminModeActivated is false.
func (u *UserCaller) GetRootNamespaceMemberships(ctx context.Context) ([]models.MembershipNamespace, error) {
	return u.authorizer.GetRootNamespaces(ctx)
}

// RequirePermission will return an error if the caller doesn't have the specified permissions
func (u *UserCaller) RequirePermission(ctx context.Context, perm models.Permission, checks ...func(*constraints)) error {
	inMaintenance, err := u.maintenanceMonitor.InMaintenanceMode(ctx)
	if err != nil {
		return err
	}

	if inMaintenance && perm.Action != models.ViewAction && perm.Action != models.ViewSensitiveValueAction {
		// Server is in maintenance mode, only allow view permissions
		return errInMaintenanceMode
	}

	if perm.IsAssignable() && u.User.IsAdminModeActive() {
		// User is an admin with admin mode active, so assignable permission can be granted.
		return nil
	}

	if handlerFunc, ok := u.getPermissionHandler(perm); ok {
		return handlerFunc(ctx, &perm, getConstraints(checks...))
	}

	if !perm.IsAssignable() {
		// A non-assignable permission can never be granted by a namespace-membership role, so
		// the authorizer below could never satisfy it either.
		return u.UnauthorizedError(ctx, false)
	}

	// Lastly, check the authorizer.
	return u.authorizer.RequireAccess(ctx, []models.Permission{perm}, checks...)
}

// RequireAccessToInheritableResource will return an error if caller doesn't have permissions to inherited resources.
func (u *UserCaller) RequireAccessToInheritableResource(ctx context.Context, modelType types.ModelType, checks ...func(*constraints)) error {
	perm := models.Permission{Action: models.ViewAction, ResourceType: modelType.Name()}
	if perm.IsAssignable() && u.User.IsAdminModeActive() {
		// User is an admin with admin mode active, so assignable permission can be granted.
		return nil
	}

	return u.authorizer.RequireAccessToInheritableResource(ctx, []types.ModelType{modelType}, checks...)
}

// requireTeamUpdateAccess will return an error if the specified access is not allowed to the indicated team.
func (u *UserCaller) requireTeamUpdateAccess(ctx context.Context, _ *models.Permission, checks *constraints) error {
	if checks.teamID == nil {
		return errMissingConstraints
	}

	if u.User.IsAdminModeActive() {
		return nil
	}

	teamMember, err := u.dbClient.TeamMembers.GetTeamMember(ctx, u.User.Metadata.ID, *checks.teamID)
	if err != nil {
		return err
	}

	// Allow access only if caller is a team member and is a maintainer.
	if teamMember != nil && teamMember.IsMaintainer {
		return nil
	}

	// All others are denied. Viewer access is available to everyone.
	return u.UnauthorizedError(ctx, true)
}

func (u *UserCaller) requireAdmin(ctx context.Context, _ *models.Permission, _ *constraints) error {
	if u.User.IsAdminModeActive() {
		return nil
	}

	return u.UnauthorizedError(ctx, false)
}

// getPermissionHandler returns a permissionTypeHandler for a given permission.
func (u *UserCaller) getPermissionHandler(perm models.Permission) (permissionTypeHandler, bool) {
	handlerMap := map[models.Permission]permissionTypeHandler{
		models.ViewUserPermission:   noopPermissionHandler,
		models.ViewTeamPermission:   noopPermissionHandler,
		models.CreateTeamPermission: u.requireAdmin,
		models.DeleteTeamPermission: u.requireAdmin,
		models.CreateUserPermission: u.requireAdmin,
		models.UpdateUserPermission: u.requireAdmin,
		models.DeleteUserPermission: u.requireAdmin,
		models.UpdateTeamPermission: u.requireTeamUpdateAccess,
	}

	handler, ok := handlerMap[perm]
	return handler, ok
}

// GetTeams does lazy initialization of the list of teams for this user caller.
func (u *UserCaller) GetTeams(ctx context.Context) ([]models.Team, error) {
	if u.teamListCache != nil {
		return u.teamListCache, nil
	}

	getResult, err := u.dbClient.Teams.GetTeams(ctx, &db.GetTeamsInput{
		Filter: &db.TeamFilter{
			UserID: &u.User.Metadata.ID,
		},
	})
	if err != nil {
		return nil, err
	}
	result := getResult.Teams

	u.teamListCache = result

	return result, nil
}

// ParseUsername parses the username, if any, from the email.
func ParseUsername(username string) string {
	resp := username
	at := strings.LastIndex(username, "@")
	if at >= 0 {
		// Remove email domain
		resp = username[:at]
	}
	// Convert username to lowercase
	return strings.ToLower(resp)
}

// TharsisOAuthClientID is the client ID of the API's built-in OAuth authorization server, used by the Tharsis
// CLI and Terraform to log in. It is fixed because Tharsis CLI releases hard code it.
const TharsisOAuthClientID = "tharsis"

// SessionIDClaim is the claim name for the session id in the jwt token
const SessionIDClaim = "sid"

// GetRequestUserSessionID returns the user session ID for this request if it exists
func GetRequestUserSessionID(ctx context.Context) (string, bool) {
	caller := GetCaller(ctx)

	if caller == nil {
		return "", false
	}

	if userCaller, ok := caller.(*UserCaller); ok && userCaller.UserSessionID != nil {
		return *userCaller.UserSessionID, true
	}

	return "", false
}
