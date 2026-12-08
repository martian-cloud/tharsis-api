package auth

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models/types"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
)

func TestSystemCaller_GetSubject(t *testing.T) {
	caller := SystemCaller{}
	assert.Equal(t, "system", caller.GetSubject())
}

func TestSystemCaller_GetRootNamespaceMemberships(t *testing.T) {
	caller := SystemCaller{}
	namespaces, err := caller.GetRootNamespaceMemberships(context.Background())
	assert.Nil(t, err)
	// The system caller is always an admin (IsAdminModeActivated returns true), so this is never
	// used for filtering; it returns nil and is gated on IsAdminModeActivated by consumers.
	assert.Nil(t, namespaces)
}

func TestSystemCaller_RequirePermissions(t *testing.T) {
	caller := SystemCaller{}
	assert.Nil(t, caller.RequirePermission(WithCaller(context.Background(), &caller), models.Permission{}, nil))
}

func TestSystemCaller_RequireInheritedPermissions(t *testing.T) {
	caller := SystemCaller{}
	assert.Nil(t, caller.RequireAccessToInheritableResource(WithCaller(context.Background(), &caller), types.RunModelType, nil))
}

func TestSystemCaller_GetNamespacePermissions(t *testing.T) {
	caller := SystemCaller{}
	perms, err := caller.GetNamespacePermissions(context.Background(), "some/namespace")
	assert.NoError(t, err)
	// The system caller is always authorized directly via RequirePermission, so it never needs to
	// answer a subset-of-permissions question about itself.
	assert.Empty(t, perms)
}

func TestSystemCaller_UnauthorizedError(t *testing.T) {
	caller := SystemCaller{}
	assert.Equal(t, errors.ENotFound, errors.ErrorCode(caller.UnauthorizedError(t.Context(), false)))
	assert.Equal(t, errors.EForbidden, errors.ErrorCode(caller.UnauthorizedError(t.Context(), true)))
}
