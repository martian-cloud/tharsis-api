package auth

import (
	"context"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/maintenance"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models/types"
	terrors "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

// ServiceAccountCaller represents a service account subject
type ServiceAccountCaller struct {
	authorizer         Authorizer
	dbClient           *db.Client
	maintenanceMonitor maintenance.Monitor
	ServiceAccountPath string
	ServiceAccountID   string
}

// NewServiceAccountCaller returns a new ServiceAccountCaller
func NewServiceAccountCaller(
	id,
	path string,
	authorizer Authorizer,
	dbClient *db.Client,
	maintenanceMonitor maintenance.Monitor,
) *ServiceAccountCaller {
	return &ServiceAccountCaller{
		ServiceAccountID:   id,
		ServiceAccountPath: path,
		authorizer:         authorizer,
		dbClient:           dbClient,
		maintenanceMonitor: maintenanceMonitor,
	}
}

// GetSubject returns the subject identifier for this caller
func (s *ServiceAccountCaller) GetSubject() string {
	return s.ServiceAccountPath
}

// GetNamespacePermissions returns the set of permissions this service account holds at
// namespacePath, inherited from ancestor namespaces the same way RequirePermission is.
func (s *ServiceAccountCaller) GetNamespacePermissions(ctx context.Context, namespacePath string) ([]*models.Permission, error) {
	effective, err := s.authorizer.GetEffectivePermissions(ctx, namespacePath)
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
func (s *ServiceAccountCaller) GetActor() models.Actor {
	return models.NewServiceAccountActor(s.ServiceAccountID).WithTRN(trn.TypeServiceAccount.Build(s.ServiceAccountPath)).WithSubject(s.GetSubject())
}

// IsAdminModeActivated returns true if the caller is an admin
func (s *ServiceAccountCaller) IsAdminModeActivated(_ context.Context) bool {
	return false
}

// UnauthorizedError returns the unauthorized error for this specific caller type
func (s *ServiceAccountCaller) UnauthorizedError(_ context.Context, hasViewerAccess bool) error {
	// If subject has at least viewer permissions then return 403, if not, return 404
	if hasViewerAccess {
		return terrors.New(
			"service account %s is not authorized to perform the requested operation: ensure that the service account has been added as a member to the group/workspace with the role required to perform the requested operation",
			s.GetSubject(),
			terrors.WithErrorCode(terrors.EForbidden),
		)
	}

	return terrors.New(
		"either the requested resource does not exist or the service account %s is not authorized to perform the requested operation: ensure that the service account has been added as a member to the group/workspace with the role required to perform the requested operation",
		s.GetSubject(),
		terrors.WithErrorCode(terrors.ENotFound),
	)
}

// GetRootNamespaceMemberships returns the deduplicated top-most namespaces the service account
// is a member of. Only meaningful when IsAdminModeActivated is false.
func (s *ServiceAccountCaller) GetRootNamespaceMemberships(ctx context.Context) ([]models.MembershipNamespace, error) {
	return s.authorizer.GetRootNamespaces(ctx)
}

// RequirePermission will return an error if the caller doesn't have the specified permissions
func (s *ServiceAccountCaller) RequirePermission(ctx context.Context, perm models.Permission, checks ...func(*constraints)) error {
	inMaintenance, err := s.maintenanceMonitor.InMaintenanceMode(ctx)
	if err != nil {
		return err
	}

	if inMaintenance && perm.Action != models.ViewAction && perm.Action != models.ViewSensitiveValueAction {
		// Server is in maintenance mode, only allow view permissions
		return errInMaintenanceMode
	}

	if handlerFunc, ok := s.getPermissionHandler(perm); ok {
		return handlerFunc(ctx, &perm, getConstraints(checks...))
	}

	if !perm.IsAssignable() {
		// A non-assignable permission can never be granted by a namespace-membership role, so
		// the authorizer below could never satisfy it either.
		return s.UnauthorizedError(ctx, false)
	}

	return s.authorizer.RequireAccess(ctx, []models.Permission{perm}, checks...)
}

// RequireAccessToInheritableResource will return an error if caller doesn't have permissions to inherited resources.
func (s *ServiceAccountCaller) RequireAccessToInheritableResource(ctx context.Context, modelType types.ModelType, checks ...func(*constraints)) error {

	// If the check is for a runner resource,
	// and if the service account is assigned to the runner,
	// that needs to count as the service account having viewer permission for the runner.
	if modelType.Equals(types.RunnerModelType) {
		if c := getConstraints(checks...); c.runnerID != nil {
			return s.requireRunnerAccess(ctx, &models.ViewRunnerPermission, c)
		}
	}

	return s.authorizer.RequireAccessToInheritableResource(ctx, []types.ModelType{modelType}, checks...)
}

// getPermissionHandler returns a permissionTypeHandler for a given permission.
func (s *ServiceAccountCaller) getPermissionHandler(perm models.Permission) (permissionTypeHandler, bool) {
	handlerMap := map[models.Permission]permissionTypeHandler{
		models.ViewUserPermission:            noopPermissionHandler,
		models.ViewTeamPermission:            noopPermissionHandler,
		models.ClaimJobPermission:            s.requireRunnerAccess,
		models.CreateRunnerSessionPermission: s.requireRunnerAccess,
		models.UpdateRunnerSessionPermission: s.requireRunnerAccess,
	}

	handler, ok := handlerMap[perm]
	return handler, ok
}

// requireRunnerAccess verifies that the service account is assigned to the specified runner
func (s *ServiceAccountCaller) requireRunnerAccess(ctx context.Context, _ *models.Permission, checks *constraints) error {
	if checks.runnerID == nil {
		return errMissingConstraints
	}

	// Verify that service account is assigned to runner
	resp, err := s.dbClient.ServiceAccounts.GetServiceAccounts(ctx, &db.GetServiceAccountsInput{
		Filter: &db.ServiceAccountFilter{
			RunnerID:          checks.runnerID,
			ServiceAccountIDs: []string{s.ServiceAccountID},
		},
	})
	if err != nil {
		return err
	}

	if len(resp.ServiceAccounts) > 0 {
		return nil
	}

	// Not viewer access: Forbidden would reveal that the runner exists.
	return s.UnauthorizedError(ctx, false)
}
