package auth

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/maintenance"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models/types"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
)

func TestServiceAccountCaller_GetSubject(t *testing.T) {
	caller := ServiceAccountCaller{ServiceAccountPath: "group/service-account"}
	assert.Equal(t, "group/service-account", caller.GetSubject())
}

func TestServiceAccountCaller_IsAdmin(t *testing.T) {
	caller := ServiceAccountCaller{}
	assert.False(t, caller.IsAdminModeActivated(t.Context()))
}

func TestServiceAccountCaller_GetRootNamespaceMemberships(t *testing.T) {
	expectedNamespaces := []models.MembershipNamespace{{ID: "nm-1"}}

	mockAuthorizer := NewMockAuthorizer(t)
	mockAuthorizer.On("GetRootNamespaces", mock.Anything).Return(expectedNamespaces, nil)

	caller := ServiceAccountCaller{authorizer: mockAuthorizer}
	namespaces, err := caller.GetRootNamespaceMemberships(WithCaller(context.Background(), &caller))
	assert.Nil(t, err)
	assert.Equal(t, expectedNamespaces, namespaces)
}

func TestServiceAccountCaller_GetNamespacePermissions(t *testing.T) {
	effectivePerms := map[string]models.Permission{
		models.ViewWorkspacePermission.String(): models.ViewWorkspacePermission,
	}

	mockAuthorizer := NewMockAuthorizer(t)
	mockAuthorizer.On("GetEffectivePermissions", mock.Anything, "some/namespace").Return(effectivePerms, nil)

	caller := ServiceAccountCaller{authorizer: mockAuthorizer}
	perms, err := caller.GetNamespacePermissions(context.Background(), "some/namespace")
	assert.NoError(t, err)
	assert.Equal(t, []*models.Permission{&models.ViewWorkspacePermission}, perms)
}

func TestServiceAccountCaller_RequirePermissions(t *testing.T) {
	caller := ServiceAccountCaller{}
	ctx := WithCaller(context.Background(), &caller)

	testCases := []struct {
		name              string
		expectErrorCode   errors.CodeType
		perm              models.Permission
		constraints       []func(*constraints)
		withAuthorizer    bool
		inMaintenanceMode bool
	}{
		{
			name:           "access is granted by the authorizer",
			perm:           models.ViewGroupPermission,
			constraints:    []func(*constraints){WithGroupID("group-1")},
			withAuthorizer: true,
		},
		{
			name:            "access is denied by the authorizer",
			perm:            models.CreateWorkspacePermission,
			constraints:     []func(*constraints){WithWorkspaceID("ws-1")},
			expectErrorCode: errors.ENotFound,
			withAuthorizer:  true,
		},
		{
			name:            "access denied because required constraints are not specified",
			perm:            models.ViewWorkspacePermission,
			expectErrorCode: errors.EInternal,
			withAuthorizer:  true,
		},
		{
			name: "any service account can view users",
			perm: models.ViewUserPermission,
		},
		{
			name: "any service account can view teams",
			perm: models.ViewTeamPermission,
		},
		{
			name:            "service account cannot create a team",
			perm:            models.CreateTeamPermission,
			expectErrorCode: errors.ENotFound,
		},
		{
			name:            "service account cannot delete a team",
			perm:            models.DeleteTeamPermission,
			expectErrorCode: errors.ENotFound,
		},
		{
			name:            "service account cannot create a user",
			perm:            models.CreateUserPermission,
			expectErrorCode: errors.ENotFound,
		},
		{
			name:              "cannot have write permission when system is in maintenance mode",
			perm:              models.CreateWorkspacePermission,
			expectErrorCode:   errors.EServiceUnavailable,
			inMaintenanceMode: true,
		},
		{
			name:              "can have read permission when system is in maintenance mode",
			perm:              models.ViewWorkspacePermission,
			constraints:       []func(*constraints){WithWorkspaceID("ws-1")},
			withAuthorizer:    true,
			inMaintenanceMode: true,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			mockAuthorizer := NewMockAuthorizer(t)
			mockMaintenanceMonitor := maintenance.NewMockMonitor(t)

			mockMaintenanceMonitor.On("InMaintenanceMode", mock.Anything).Return(test.inMaintenanceMode, nil)

			if test.withAuthorizer {
				mockAuthorizer.On("RequireAccess", mock.Anything, []models.Permission{test.perm}, mock.Anything).Return(requireAccessAuthorizerFunc)
			}

			caller.authorizer = mockAuthorizer
			caller.maintenanceMonitor = mockMaintenanceMonitor

			err := caller.RequirePermission(ctx, test.perm, test.constraints...)
			if test.expectErrorCode != "" {
				require.NotNil(t, err)
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				return
			}
			require.Nil(t, err)
		})
	}
}

func TestServiceAccountCaller_RequireInheritedAccess(t *testing.T) {
	caller := ServiceAccountCaller{}
	ctx := WithCaller(context.Background(), &caller)

	testCases := []struct {
		name            string
		expectErrorCode errors.CodeType
		modelType       types.ModelType
		constraints     []func(*constraints)
		withAuthorizer  bool
	}{
		{
			name:           "access is granted by the authorizer",
			modelType:      types.ManagedIdentityModelType,
			constraints:    []func(*constraints){WithGroupID("group-1")},
			withAuthorizer: true,
		},
		{
			name:            "access is denied by the authorizer",
			modelType:       types.RunModelType,
			constraints:     []func(*constraints){WithGroupID("group-1")},
			expectErrorCode: errors.ENotFound,
			withAuthorizer:  true,
		},
		{
			name:            "access denied because required constraints are not specified",
			modelType:       types.RunnerModelType,
			expectErrorCode: errors.EInternal,
			withAuthorizer:  true,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			mockAuthorizer := NewMockAuthorizer(t)

			if test.withAuthorizer {
				mockAuthorizer.On("RequireAccessToInheritableResource", mock.Anything, []types.ModelType{test.modelType}, mock.Anything).Return(requireInheritedAccessAuthorizerFunc)
			}

			caller.authorizer = mockAuthorizer

			err := caller.RequireAccessToInheritableResource(ctx, test.modelType, test.constraints...)
			if test.expectErrorCode != "" {
				require.NotNil(t, err)
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				return
			}
			require.Nil(t, err)
		})
	}
}

// requireAccessAuthorizerFunc is a helper function to mock the results returned from the Authorizer interface.
func requireAccessAuthorizerFunc(_ context.Context, perms []models.Permission, checks ...func(*constraints)) error {
	if len(perms) == 0 || len(checks) == 0 {
		return errMissingConstraints
	}

	for _, perm := range perms {
		if perm.Action != models.ViewAction {
			// Only grant viewer permissions for the sake of making testing easier.
			return errors.New("unauthorized", errors.WithErrorCode(errors.ENotFound))
		}
	}

	return nil
}

// requireInheritedAccessAuthorizerFunc is a helper function to mock the results returned from the Authorizer interface.
func requireInheritedAccessAuthorizerFunc(_ context.Context, modelTypes []types.ModelType, checks ...func(*constraints)) error {
	if len(modelTypes) == 0 || len(checks) == 0 {
		return errMissingConstraints
	}

	for _, mt := range modelTypes {
		if mt.Equals(types.RunModelType) {
			// Don't allow access to run resource for sake of making testing easier.
			return errors.New("unauthorized", errors.WithErrorCode(errors.ENotFound))
		}
	}

	return nil
}

func TestServiceAccountCaller_RequireRunnerAccess(t *testing.T) {
	runnerID := "runner-1"

	tests := []struct {
		name            string
		assigned        bool
		expectErrorCode errors.CodeType
	}{
		{
			name:     "service account assigned to the runner is allowed",
			assigned: true,
		},
		{
			// Forbidden here would confirm the runner exists, so an unassigned service account gets not found.
			name:            "service account not assigned to the runner gets not found",
			expectErrorCode: errors.ENotFound,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			mockServiceAccounts := db.NewMockServiceAccounts(t)

			result := &db.ServiceAccountsResult{}
			if test.assigned {
				result.ServiceAccounts = []models.ServiceAccount{{Metadata: models.ResourceMetadata{ID: "sa-1"}}}
			}

			mockServiceAccounts.On("GetServiceAccounts", mock.Anything, mock.Anything).Return(result, nil)

			caller := &ServiceAccountCaller{
				ServiceAccountID: "sa-1",
				dbClient:         &db.Client{ServiceAccounts: mockServiceAccounts},
			}

			err := caller.requireRunnerAccess(t.Context(), nil, &constraints{runnerID: &runnerID})

			if test.expectErrorCode != "" {
				require.Error(t, err)
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				return
			}

			require.NoError(t, err)
		})
	}
}
