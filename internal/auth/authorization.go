package auth

//go:generate go tool mockery --name Authorizer --inpackage --case underscore

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models/types"
)

// Authorizer is used to authorize access to namespaces
type Authorizer interface {
	GetRootNamespaces(ctx context.Context) ([]models.MembershipNamespace, error)
	GetEffectivePermissions(ctx context.Context, namespacePath string) (map[string]models.Permission, error)
	RequireAccess(ctx context.Context, perms []models.Permission, checks ...func(*constraints)) error
	RequireAccessToInheritableResource(ctx context.Context, modelTypes []types.ModelType, checks ...func(*constraints)) error
}

type cacheKey struct {
	path        *string
	workspaceID *string
	groupID     *string
}

func (c cacheKey) getPathKey() string {
	return fmt.Sprintf("path::%s", *c.path)
}

func (c cacheKey) getWorkspaceIDKey() string {
	return fmt.Sprintf("workspace_id::%s", *c.workspaceID)
}

func (c cacheKey) getGroupIDKey() string {
	return fmt.Sprintf("group_id::%s", *c.groupID)
}

type authorizer struct {
	dbClient                 *db.Client
	userID                   *string
	serviceAccountID         *string
	rolePermissionCache      map[string][]models.Permission
	namespaceMembershipCache map[string]map[string]struct{}
	workspaceFullPathCache   map[string]string
	groupFullPathCache       map[string]string
	lock                     sync.RWMutex
	useCache                 bool
}

// NewNamespaceMembershipAuthorizer returns the authorizer of a user's or service account's namespace memberships.
func NewNamespaceMembershipAuthorizer(dbClient *db.Client, userID *string, serviceAccountID *string, useCache bool) Authorizer {
	return newNamespaceMembershipAuthorizer(dbClient, userID, serviceAccountID, useCache)
}

func newNamespaceMembershipAuthorizer(dbClient *db.Client, userID *string, serviceAccountID *string, useCache bool) *authorizer {
	return &authorizer{
		dbClient:                 dbClient,
		userID:                   userID,
		serviceAccountID:         serviceAccountID,
		useCache:                 useCache,
		rolePermissionCache:      map[string][]models.Permission{},
		namespaceMembershipCache: map[string]map[string]struct{}{},
		workspaceFullPathCache:   map[string]string{},
		groupFullPathCache:       map[string]string{},
	}
}

func (a *authorizer) GetRootNamespaces(ctx context.Context) ([]models.MembershipNamespace, error) {
	sortBy := db.NamespaceMembershipSortableFieldNamespacePathAsc
	resp, err := a.getNamespaceMemberships(ctx, &db.GetNamespaceMembershipsInput{
		Sort: &sortBy,
	})
	if err != nil {
		return nil, err
	}

	namespaces := map[string]models.MembershipNamespace{}
	for _, m := range resp.NamespaceMemberships {
		expandedNamespaces := expandNamespaceDescOrder(m.Namespace.Path)

		found := false
		// Iterate over expanded namespaces skipping the first element
		for _, ns := range expandedNamespaces[1:] {
			// Check if any parent of this namespace has already been added
			if _, ok := namespaces[ns]; ok {
				found = true
				break
			}
		}
		// Add namespace if it hasn't already been added
		if !found {
			namespaces[m.Namespace.Path] = m.Namespace
		}
	}

	rootNamespaces := []models.MembershipNamespace{}

	for _, v := range namespaces {
		rootNamespaces = append(rootNamespaces, v)
	}

	return rootNamespaces, nil
}

// GetEffectivePermissions returns the union of every permission the caller holds at the given
// namespace. A caller's effective permissions come from every membership that applies to the
// namespace: direct memberships plus those inherited from each ancestor, held either directly or via
// a team. This is the set form of the check RequireAccess performs for a single permission.
//
// It exists for callers that must answer "does this subject hold ALL of these permissions" — for
// example, verifying that whoever binds a role to a workspace already holds everything in that role.
// Looping RequireAccess would issue a memberships query per permission on cache misses; this issues
// one and compares in memory.
//
// The returned set is keyed by Permission.String(), valued by the Permission itself. Note that it is
// a literal union of the granted permissions and does not expand implied access, so a subset test
// against it should use the same GTE semantics that requirePermission applies.
func (a *authorizer) GetEffectivePermissions(ctx context.Context, namespacePath string) (map[string]models.Permission, error) {
	sortBy := db.NamespaceMembershipSortableFieldNamespacePathDesc
	resp, err := a.getNamespaceMemberships(ctx, &db.GetNamespaceMembershipsInput{
		Sort: &sortBy,
		Filter: &db.NamespaceMembershipFilter{
			NamespacePaths: expandNamespaceDescOrder(namespacePath),
		},
	})
	if err != nil {
		return nil, err
	}

	effective := map[string]models.Permission{}
	for _, membership := range resp.NamespaceMemberships {
		membershipCopy := membership
		perms, err := a.getPermissionsFromMembership(ctx, &membershipCopy)
		if err != nil {
			return nil, err
		}

		for _, p := range perms {
			effective[p.String()] = p
		}
	}

	return effective, nil
}

func (a *authorizer) RequireAccess(ctx context.Context, perms []models.Permission, checks ...func(*constraints)) error {
	c := getConstraints(checks...)

	if (len(perms) == 0) || !a.hasConstraints(c, true) {
		return errMissingConstraints
	}

	for _, perm := range perms {
		permCopy := perm
		if c.groupID != nil {
			if err := a.requireAccessToGroup(ctx, *c.groupID, &permCopy); err != nil {
				return err
			}
		}
		if c.workspaceID != nil {
			if err := a.requireAccessToWorkspace(ctx, *c.workspaceID, &permCopy); err != nil {
				return err
			}
		}
		if len(c.namespacePaths) > 0 {
			if err := a.requireAccessToNamespaces(ctx, c.namespacePaths, &permCopy); err != nil {
				return err
			}
		}
	}

	return nil
}

func (a *authorizer) RequireAccessToInheritableResource(ctx context.Context, modelTypes []types.ModelType, checks ...func(*constraints)) error {
	c := getConstraints(checks...)

	// Must specify at least one resource type and constraint.
	if (len(modelTypes) == 0) || !a.hasConstraints(c, false) {
		return errMissingConstraints
	}

	for _, mt := range modelTypes {
		perm := &models.Permission{Action: models.ViewAction, ResourceType: mt.Name()}
		if c.groupID != nil {
			if err := a.requireAccessToInheritedGroupResource(ctx, *c.groupID, perm); err != nil {
				return err
			}
		}
		if len(c.namespacePaths) > 0 {
			if err := a.requireAccessToInheritedNamespaceResources(ctx, c.namespacePaths, perm); err != nil {
				return err
			}
		}
	}

	return nil
}

func (a *authorizer) requireAccessToGroup(ctx context.Context, groupID string, perm *models.Permission) error {
	// Check cache
	if a.checkCache(&cacheKey{groupID: &groupID}, perm) {
		return nil
	}

	fullPath, err := a.getGroupFullPath(ctx, groupID)
	if err != nil {
		return err
	}

	if fullPath == "" {
		return a.authorizationError(ctx, false)
	}

	return a.requireAccessToNamespace(ctx, fullPath, perm)
}

// getGroupFullPath returns a group's full namespace path, memoizing the groupID -> path
// mapping for the lifetime of the authorizer (one request).
func (a *authorizer) getGroupFullPath(ctx context.Context, groupID string) (string, error) {
	if a.useCache {
		a.lock.RLock()
		path, ok := a.groupFullPathCache[groupID]
		a.lock.RUnlock()
		if ok {
			return path, nil
		}
	}

	group, err := a.dbClient.Groups.GetGroupByID(ctx, groupID)
	if err != nil {
		return "", err
	}

	if group == nil {
		return "", nil
	}

	if a.useCache {
		a.lock.Lock()
		a.groupFullPathCache[groupID] = group.FullPath
		a.lock.Unlock()
	}

	return group.FullPath, nil
}

func (a *authorizer) requireAccessToWorkspace(ctx context.Context, workspaceID string, perm *models.Permission) error {
	// Check cache
	if a.checkCache(&cacheKey{workspaceID: &workspaceID}, perm) {
		return nil
	}

	// Resolve the workspace's namespace path (memoized per request) and authorize against
	// it. The per-perm result is cached under the path key by requireAccessToNamespace.
	fullPath, err := a.getWorkspaceFullPath(ctx, workspaceID)
	if err != nil {
		return err
	}

	if fullPath == "" {
		return a.authorizationError(ctx, false)
	}

	return a.requireAccessToNamespace(ctx, fullPath, perm)
}

// getWorkspaceFullPath returns a workspace's full namespace path, memoizing the
// workspaceID -> path mapping for the lifetime of the authorizer (one request).
func (a *authorizer) getWorkspaceFullPath(ctx context.Context, workspaceID string) (string, error) {
	if a.useCache {
		a.lock.RLock()
		path, ok := a.workspaceFullPathCache[workspaceID]
		a.lock.RUnlock()
		if ok {
			return path, nil
		}
	}

	ws, err := a.dbClient.Workspaces.GetWorkspaceByID(ctx, workspaceID)
	if err != nil {
		return "", err
	}

	if ws == nil {
		return "", nil
	}

	if a.useCache {
		a.lock.Lock()
		a.workspaceFullPathCache[workspaceID] = ws.FullPath
		a.lock.Unlock()
	}

	return ws.FullPath, nil
}

func (a *authorizer) requireAccessToNamespace(ctx context.Context, namespacePath string, perm *models.Permission) error {
	// Check cache
	if a.checkCache(&cacheKey{path: &namespacePath}, perm) {
		return nil
	}

	// A caller's effective permissions in a namespace are the union of every membership that
	// applies to it: direct memberships plus those inherited from each ancestor namespace, held
	// either directly or via a team. A membership deeper in the hierarchy does not shadow a
	// broader one held higher up — a subject that is an Owner of a group is an Owner of
	// everything beneath it regardless of any narrower membership added further down.
	//
	// Don't limit the query to one result, because team member relationships can result in many
	// rows. The descending sort no longer affects the outcome; it is kept so the most specific
	// memberships are evaluated first, which is the likeliest place to find a match and return
	// early.
	sortBy := db.NamespaceMembershipSortableFieldNamespacePathDesc
	resp, err := a.getNamespaceMemberships(ctx, &db.GetNamespaceMembershipsInput{
		Sort: &sortBy,
		Filter: &db.NamespaceMembershipFilter{
			NamespacePaths: expandNamespaceDescOrder(namespacePath),
		},
	})
	if err != nil {
		return err
	}

	return a.requirePermission(ctx, resp.NamespaceMemberships, perm)
}

func (a *authorizer) requireAccessToInheritedGroupResource(ctx context.Context, groupID string, perm *models.Permission) error {
	// Check cache
	if a.checkCache(&cacheKey{groupID: &groupID}, perm) {
		return nil
	}

	fullPath, err := a.getGroupFullPath(ctx, groupID)
	if err != nil {
		return err
	}

	if fullPath == "" {
		return a.authorizationError(ctx, false)
	}

	return a.requireAccessToInheritedNamespaceResource(ctx, fullPath, perm)
}

func (a *authorizer) requireAccessToInheritedNamespaceResource(ctx context.Context, namespace string, perm *models.Permission) error {
	// Check cache
	if a.checkCache(&cacheKey{path: &namespace}, perm) {
		return nil
	}

	namespaceParts := strings.Split(namespace, "/")
	resp, err := a.getNamespaceMemberships(ctx, &db.GetNamespaceMembershipsInput{
		Filter: &db.NamespaceMembershipFilter{
			NamespacePathPrefix: &namespaceParts[0],
		},
	})
	if err != nil {
		return err
	}

	if len(resp.NamespaceMemberships) == 0 {
		return a.authorizationError(ctx, false)
	}

	// Build a map of namespaces in descending order.
	expandedPaths := map[string]struct{}{}
	for i := len(namespaceParts); i > 0; i-- {
		expandedPaths[strings.Join(namespaceParts[0:i], "/")] = struct{}{}
	}

	memberships := []models.NamespaceMembership{}
	for _, nm := range resp.NamespaceMemberships {
		_, ok := expandedPaths[nm.Namespace.Path]
		if ok || nm.Namespace.IsDescendantOfGroup(namespace) {
			// Only add parent or child namespaces of requested namespace.
			memberships = append(memberships, nm)
		}
	}

	return a.requirePermission(ctx, memberships, perm)
}

func (a *authorizer) requireAccessToInheritedNamespaceResources(ctx context.Context, requiredNamespaces []string, perm *models.Permission) error {
	for _, ns := range requiredNamespaces {
		if err := a.requireAccessToInheritedNamespaceResource(ctx, ns, perm); err != nil {
			return err
		}
	}

	// Grant access
	return nil
}

func (a *authorizer) requireAccessToNamespaces(ctx context.Context, requiredNamespaces []string, perm *models.Permission) error {
	for _, ns := range requiredNamespaces {
		if err := a.requireAccessToNamespace(ctx, ns, perm); err != nil {
			return err
		}
	}

	// Grant access
	return nil
}

// checkCache returns true if the permission is found. It only looks for an exact
// match meaning a permission with View Action will not be automatically granted
// if a subject has a permission with Create, Update, Delete or Manage actions
// for that ResourceType.
func (a *authorizer) checkCache(key *cacheKey, perm *models.Permission) bool {
	if !a.useCache {
		return false
	}

	a.lock.RLock()
	defer a.lock.RUnlock()

	if key.path != nil {
		namespacePaths := expandNamespaceDescOrder(*key.path)

		for _, path := range namespacePaths {
			p := path
			if cachedPerms, ok := a.namespaceMembershipCache[cacheKey{path: &p}.getPathKey()]; ok {
				_, ok := cachedPerms[perm.String()]
				return ok
			}
		}
	} else if key.workspaceID != nil {
		if cachedPerms, ok := a.namespaceMembershipCache[key.getWorkspaceIDKey()]; ok {
			_, ok := cachedPerms[perm.String()]
			return ok
		}
	} else if key.groupID != nil {
		if cachedPerms, ok := a.namespaceMembershipCache[key.getGroupIDKey()]; ok {
			_, ok := cachedPerms[perm.String()]
			return ok
		}
	}

	return false
}

func (a *authorizer) getNamespaceMemberships(ctx context.Context,
	input *db.GetNamespaceMembershipsInput) (*db.NamespaceMembershipResult, error) {
	if input.Filter == nil {
		input.Filter = &db.NamespaceMembershipFilter{}
	}

	input.Filter.UserID = a.userID
	input.Filter.ServiceAccountID = a.serviceAccountID

	resp, err := a.dbClient.NamespaceMemberships.GetNamespaceMemberships(ctx, input)
	if err != nil {
		return nil, err
	}

	return resp, nil
}

// addToCache adds specified perms to role and namespaceMembership caches.
func (a *authorizer) addToCache(membership *models.NamespaceMembership, perms []models.Permission) {
	if !a.useCache {
		// Cache isn't being used.
		return
	}

	a.lock.Lock()
	defer a.lock.Unlock()

	// Add role perms to cache.
	if _, ok := a.rolePermissionCache[membership.RoleID]; !ok {
		a.rolePermissionCache[membership.RoleID] = perms
	}

	// Add to membership cache.
	a.addMembershipToCache(cacheKey{path: &membership.Namespace.Path}.getPathKey(), perms)
	if membership.Namespace.WorkspaceID != nil {
		a.addMembershipToCache(cacheKey{workspaceID: membership.Namespace.WorkspaceID}.getWorkspaceIDKey(), perms)
	}
	if membership.Namespace.GroupID != nil {
		a.addMembershipToCache(cacheKey{groupID: membership.Namespace.GroupID}.getGroupIDKey(), perms)
	}
}

func (a *authorizer) addMembershipToCache(key string, perms []models.Permission) {
	if _, ok := a.namespaceMembershipCache[key]; !ok {
		permsMap := make(map[string]struct{}, len(perms))
		for _, p := range perms {
			permsMap[p.String()] = struct{}{}
		}
		a.namespaceMembershipCache[key] = permsMap
	}
}

func (a *authorizer) getPermissionsFromMembership(ctx context.Context, membership *models.NamespaceMembership) ([]models.Permission, error) {
	if a.useCache {
		a.lock.RLock()
		if perms, ok := a.rolePermissionCache[membership.RoleID]; ok {
			a.lock.RUnlock()
			return perms, nil
		}
		a.lock.RUnlock()
	}

	// Check if this a default role, in which case we can use the permissions from the map.
	if perms, ok := models.DefaultRoleID(membership.RoleID).Permissions(); ok {
		a.addToCache(membership, perms)
		return perms, nil
	}

	// Get the role by ID.
	role, err := a.dbClient.Roles.GetRoleByID(ctx, membership.RoleID)
	if err != nil {
		return nil, err
	}

	if role == nil {
		return nil, a.authorizationError(ctx, false)
	}

	perms := role.GetPermissions()

	// Add to membership and role cache.
	a.addToCache(membership, perms)

	return perms, nil
}

// requirePermission returns an error if the target permission can't be found within namespace memberships.
func (a *authorizer) requirePermission(
	ctx context.Context,
	memberships []models.NamespaceMembership,
	target *models.Permission,
) error {
	hasViewerAccess := false
	for _, membership := range memberships {
		membershipCopy := membership
		perms, err := a.getPermissionsFromMembership(ctx, &membershipCopy)
		if err != nil {
			return err
		}

		for _, p := range perms {
			if p.GTE(target) {
				return nil
			}

			// Determine if caller has at least viewer access for resource
			// if an authorizationError is to be returned.
			if p.ResourceType == target.ResourceType && p.Action.HasViewerAccess() {
				hasViewerAccess = true
			}
		}
	}

	return a.authorizationError(ctx, hasViewerAccess)
}

// hasConstraints returns true if at least one of the required constraints are specified.
func (*authorizer) hasConstraints(checks *constraints, checkWorkspace bool) bool {
	return checks.groupID != nil ||
		len(checks.namespacePaths) > 0 ||
		(checkWorkspace && checks.workspaceID != nil)
}

func (*authorizer) authorizationError(ctx context.Context, hasViewerAccessLevel bool) error {
	caller, err := AuthorizeCaller(ctx)
	if err != nil {
		return err
	}

	return caller.UnauthorizedError(ctx, hasViewerAccessLevel)
}

func expandNamespaceDescOrder(path string) []string {
	parts := strings.Split(path, "/")
	namespacePaths := []string{}

	// Namespaces need to be returned in descending order
	for i := len(parts); i > 0; i-- {
		namespacePaths = append(namespacePaths, strings.Join(parts[0:i], "/"))
	}
	return namespacePaths
}
