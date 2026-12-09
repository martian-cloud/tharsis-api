package auth

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	mock "github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/maintenance"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models/types"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
)

func TestUserCaller_GetSubject(t *testing.T) {
	caller := UserCaller{User: &models.User{Email: "user@email"}}
	assert.Equal(t, "user@email", caller.GetSubject())
}

func TestUserCaller_IsAdminModeActivated(t *testing.T) {
	// IsAdminModeActivated re-queries the latest user, so the result tracks the DB, not the
	// in-memory caller.
	t.Run("admin mode inactive", func(t *testing.T) {
		// A non-admin user short-circuits to false without querying the DB.
		user := &models.User{Metadata: models.ResourceMetadata{ID: "u1"}}
		mockUsers := db.NewMockUsers(t)
		caller := UserCaller{User: user, dbClient: &db.Client{Users: mockUsers}}
		assert.False(t, caller.IsAdminModeActivated(t.Context()))
	})

	t.Run("admin mode active", func(t *testing.T) {
		expiration := time.Now().Add(time.Hour)
		user := &models.User{Metadata: models.ResourceMetadata{ID: "u1"}, Admin: true, AdminModeExpiration: &expiration}
		mockUsers := db.NewMockUsers(t)
		mockUsers.On("GetUserByID", mock.Anything, "u1").Return(user, nil)
		caller := UserCaller{User: user, dbClient: &db.Client{Users: mockUsers}}
		assert.True(t, caller.IsAdminModeActivated(t.Context()))
	})
}

func TestUserCaller_GetRootNamespaceMemberships(t *testing.T) {
	caller := UserCaller{User: &models.User{}}
	ctx := WithCaller(context.Background(), &caller)

	expectedNamespaces := []models.MembershipNamespace{{ID: "nm-1"}}

	mockAuthorizer := NewMockAuthorizer(t)
	mockAuthorizer.On("GetRootNamespaces", mock.Anything).Return(expectedNamespaces, nil)
	caller.authorizer = mockAuthorizer

	namespaces, err := caller.GetRootNamespaceMemberships(ctx)
	assert.Nil(t, err)
	assert.Equal(t, expectedNamespaces, namespaces)
}

func TestUserCaller_GetNamespacePermissions(t *testing.T) {
	caller := UserCaller{User: &models.User{}}

	effectivePerms := map[string]models.Permission{
		models.ViewWorkspacePermission.String(): models.ViewWorkspacePermission,
	}

	mockAuthorizer := NewMockAuthorizer(t)
	mockAuthorizer.On("GetEffectivePermissions", mock.Anything, "some/namespace").Return(effectivePerms, nil)
	caller.authorizer = mockAuthorizer

	perms, err := caller.GetNamespacePermissions(context.Background(), "some/namespace")
	assert.NoError(t, err)
	assert.Equal(t, []*models.Permission{&models.ViewWorkspacePermission}, perms)
}

func TestUserCaller_RequirePermissions(t *testing.T) {
	teamID := "team1"
	caller := UserCaller{User: &models.User{Metadata: models.ResourceMetadata{ID: "user1"}, Email: "user@email"}}
	ctx := WithCaller(context.Background(), &caller)

	testCases := []struct {
		name              string
		expectErrorCode   errors.CodeType
		teamMember        *models.TeamMember
		perm              models.Permission
		constraints       []func(*constraints)
		isAdmin           bool
		isAdminNoMode     bool
		withAuthorizer    bool
		inMaintenanceMode bool
	}{
		{
			name:           "access is granted by the authorizer",
			perm:           models.ViewGroupPermission,
			constraints:    []func(*constraints){WithNamespacePath("namespace")},
			withAuthorizer: true,
		},
		{
			name:            "access denied by the authorizer because a permission is not satisfied",
			perm:            models.DeleteGroupPermission,
			constraints:     []func(*constraints){WithNamespacePath("namespace")},
			expectErrorCode: errors.ENotFound,
			withAuthorizer:  true,
		},
		{
			name:    "permissions are only granted since user is admin",
			perm:    models.CreateTeamPermission,
			isAdmin: true,
		},
		{
			name:            "admin without active admin mode is denied assignable permission",
			perm:            models.CreateTeamPermission,
			isAdminNoMode:   true,
			expectErrorCode: errors.ENotFound,
		},
		{
			name:            "access forbidden because user must be an admin",
			perm:            models.CreateTeamPermission,
			constraints:     []func(*constraints){WithGroupID("team-1")},
			expectErrorCode: errors.ENotFound,
		},
		{
			name:        "team update allowed since user is an admin",
			perm:        models.UpdateTeamPermission,
			constraints: []func(*constraints){WithTeamID(teamID)},
			isAdmin:     true,
		},
		{
			name:            "access denied because user is not an admin or a team maintainer",
			teamMember:      &models.TeamMember{IsMaintainer: false},
			perm:            models.UpdateTeamPermission,
			constraints:     []func(*constraints){WithTeamID(teamID)},
			expectErrorCode: errors.EForbidden,
		},
		{
			name:            "access denied because team member not found",
			perm:            models.UpdateTeamPermission,
			constraints:     []func(*constraints){WithTeamID(teamID)},
			expectErrorCode: errors.EForbidden,
		},
		{
			name:            "access denied because user is not a maintainer",
			teamMember:      &models.TeamMember{IsMaintainer: false},
			perm:            models.UpdateTeamPermission,
			constraints:     []func(*constraints){WithTeamID(teamID)},
			expectErrorCode: errors.EForbidden,
		},
		{
			name:            "access denied because required constraints are not specified",
			perm:            models.ViewWorkspacePermission,
			expectErrorCode: errors.EInternal,
			withAuthorizer:  true,
		},
		{
			name: "any user can view users",
			perm: models.ViewUserPermission,
		},
		{
			name: "any user can view teams",
			perm: models.ViewTeamPermission,
		},
		{
			name:              "any user can view users in maintenance mode",
			perm:              models.ViewUserPermission,
			inMaintenanceMode: true,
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
			mockTeamMembers := db.NewMockTeamMembers(t)
			mockMaintenanceMonitor := maintenance.NewMockMonitor(t)

			mockMaintenanceMonitor.On("InMaintenanceMode", mock.Anything).Return(test.inMaintenanceMode, nil)

			if test.perm == models.UpdateTeamPermission && !test.isAdmin {
				mockTeamMembers.On("GetTeamMember", mock.Anything, caller.User.Metadata.ID, teamID).Return(test.teamMember, nil)
			}

			if test.withAuthorizer {
				mockAuthorizer.On("RequireAccess", mock.Anything, []models.Permission{test.perm}, mock.Anything).Return(requireAccessAuthorizerFunc)
			}

			caller.User.Admin = test.isAdmin || test.isAdminNoMode
			caller.authorizer = mockAuthorizer
			if test.isAdmin {
				t := time.Now().Add(time.Hour)
				caller.User.AdminModeExpiration = &t
			} else {
				caller.User.AdminModeExpiration = nil
			}
			caller.maintenanceMonitor = mockMaintenanceMonitor
			caller.dbClient = &db.Client{TeamMembers: mockTeamMembers}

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

func TestUserCaller_RequireInheritedPermissions(t *testing.T) {
	caller := UserCaller{User: &models.User{Metadata: models.ResourceMetadata{ID: "user1"}, Email: "user@email"}}
	ctx := WithCaller(context.Background(), &caller)

	testCases := []struct {
		name            string
		expectErrorCode errors.CodeType
		modelType       types.ModelType
		constraints     []func(*constraints)
		isAdmin         bool
		isAdminNoMode   bool
		withAuthorizer  bool
	}{
		{
			name:           "multiple permissions granted by the authorizer",
			modelType:      types.ManagedIdentityModelType,
			constraints:    []func(*constraints){WithGroupID("group1")},
			withAuthorizer: true,
		},
		{
			name:            "access denied by the authorizer because a permission is not satisfied",
			modelType:       types.RunModelType, // Just using an arbitrary non-inheritable resource here to deny access.
			constraints:     []func(*constraints){WithWorkspaceID("ws2")},
			expectErrorCode: errors.ENotFound,
			withAuthorizer:  true,
		},
		{
			name:      "permissions granted since user is admin",
			modelType: types.GPGKeyModelType,
			isAdmin:   true,
		},
		{
			name:           "admin without admin mode falls through to authorizer",
			modelType:      types.GPGKeyModelType,
			isAdminNoMode:  true,
			constraints:    []func(*constraints){WithGroupID("group1")},
			withAuthorizer: true,
		},
		{
			name:            "access denied because required constraints are not specified",
			modelType:       types.TerraformModuleModelType,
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
			caller.User.Admin = test.isAdmin || test.isAdminNoMode

			if test.isAdmin {
				t := time.Now().Add(time.Hour)
				caller.User.AdminModeExpiration = &t
			} else {
				caller.User.AdminModeExpiration = nil
			}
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

func TestGetRequestUserSessionID(t *testing.T) {
	sessionID := "01234567-89ab-cdef-0123-456789abcdef"

	tests := []struct {
		name          string
		setupContext  func() context.Context
		expectedID    string
		expectedFound bool
	}{
		{
			name: "session id found",
			setupContext: func() context.Context {
				caller := &UserCaller{UserSessionID: &sessionID}
				return WithCaller(context.Background(), caller)
			},
			expectedID:    sessionID,
			expectedFound: true,
		},
		{
			name: "no caller in context",
			setupContext: func() context.Context {
				return context.Background()
			},
			expectedFound: false,
		},
		{
			name: "caller without session id",
			setupContext: func() context.Context {
				caller := &UserCaller{}
				return WithCaller(context.Background(), caller)
			},
			expectedFound: false,
		},
		{
			name: "non-user caller",
			setupContext: func() context.Context {
				caller := &ServiceAccountCaller{}
				return WithCaller(context.Background(), caller)
			},
			expectedFound: false,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx := test.setupContext()
			id, found := GetRequestUserSessionID(ctx)

			assert.Equal(t, test.expectedFound, found)
			if test.expectedFound {
				assert.Equal(t, test.expectedID, id)
			} else {
				assert.Empty(t, id)
			}
		})
	}
}
