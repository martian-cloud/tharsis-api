package resolver

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/api/graphql/loader"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/gid"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models/types"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/role"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
)

type fakeRoleService struct {
	role.Service
	roles []models.Role
}

func (f *fakeRoleService) GetRolesByIDs(_ context.Context, _ []string) ([]models.Role, error) {
	return f.roles, nil
}

// detailsTestContext has the loaders the details' references use for users and roles.
func detailsTestContext(catalog *services.Catalog) context.Context {
	collection := loader.NewCollection()
	RegisterUserLoader(collection)
	RegisterRoleLoader(collection)
	ctx := (&State{ServiceCatalog: catalog}).Attach(context.Background())
	return collection.Attach(ctx)
}

func membershipUpdateEvent(t *testing.T, memberID, roleID, previousRoleID string) *AuditEventResolver {
	return auditEventResolverFor(t, fmt.Sprintf(`{"actor":{"type":"system"},"outcome":{"result":"success"},
		"action":"namespace_membership.update","details_schema":"membership",
		"details":{"member_type":"user","member_id":%q,"role_id":%q,"previous":{"role_id":%q}}}`,
		memberID, roleID, previousRoleID))
}

// details builds an event's details as a query selecting their resources does.
func details(ctx context.Context, event *AuditEventResolver) *AuditEventDetails {
	return buildAuditEventDetails(ctx, event.parsed, true)
}

func referenceOf(t *testing.T, value *AuditEventDetailValueResolver) *AuditEventReferenceValue {
	t.Helper()
	require.NotNil(t, value)
	reference, ok := value.ToAuditEventReferenceValue()
	require.True(t, ok, "%T is not a reference", value.result)
	return reference
}

func TestAuditEventDetailsReferences(t *testing.T) {
	const (
		memberID       = "7c2d4e6f-8a9b-4c0d-9e1f-2a3b4c5d6e7f"
		previousRoleID = "3e4f5a6b-7c8d-4e9f-8a0b-1c2d3e4f5a6b"
		roleID         = "9a8b7c6d-5e4f-4a3b-9c2d-1e0f9a8b7c6d"
	)
	ctx := detailsTestContext(&services.Catalog{
		UserService: &fakeUserService{users: []models.User{{Metadata: models.ResourceMetadata{ID: memberID}, Username: "jane"}}},
		RoleService: &fakeRoleService{roles: []models.Role{{Metadata: models.ResourceMetadata{ID: roleID}, Name: "deployer"}}},
	})

	details := details(ctx, membershipUpdateEvent(t, memberID, roleID, previousRoleID))

	require.Len(t, details.Fields, 3)
	member := referenceOf(t, details.Fields[1].Value)
	assert.Equal(t, "member_id", details.Fields[1].Name)
	assert.Equal(t, "user", member.ResourceType)
	assert.Equal(t, gid.ToGlobalID(types.UserModelType, memberID), string(member.ResourceID))
	user, ok := member.Resource().ToUser()
	require.True(t, ok)
	assert.Equal(t, "jane", user.Username())

	require.Len(t, details.Changes, 1)
	change := details.Changes[0]
	assert.Equal(t, "role_id", change.Name)
	assert.True(t, change.Summary)
	current, ok := referenceOf(t, change.Current).Resource().ToRole()
	require.True(t, ok)
	assert.Equal(t, "deployer", current.Name())
	// The previous role was deleted, so it has only its ID.
	previous := referenceOf(t, change.Previous)
	assert.Equal(t, gid.ToGlobalID(types.RoleModelType, previousRoleID), string(previous.ResourceID))
	assert.Nil(t, previous.Resource())
}

// countingUserService records the IDs of each batch the loader asks it for.
type countingUserService struct {
	fakeUserService
	mu      sync.Mutex
	batches [][]string
}

func (f *countingUserService) GetUsersByIDs(ctx context.Context, ids []string) ([]models.User, error) {
	f.mu.Lock()
	f.batches = append(f.batches, ids)
	f.mu.Unlock()
	return f.fakeUserService.GetUsersByIDs(ctx, ids)
}

// TestAuditEventDetailsBatchReferences checks that building details queues their references' loads, so the
// references of events resolved together load in one batch rather than one per event.
func TestAuditEventDetailsBatchReferences(t *testing.T) {
	users := &countingUserService{}
	ctx := detailsTestContext(&services.Catalog{UserService: users, RoleService: &fakeRoleService{}})

	var all []*AuditEventDetails
	for i := range 3 {
		all = append(all, details(ctx, membershipUpdateEvent(t, fmt.Sprintf("u-%d", i), "r-1", "r-0")))
	}
	for _, details := range all {
		referenceOf(t, details.Fields[1].Value).Resource()
	}
	require.Len(t, users.batches, 1)
	assert.ElementsMatch(t, []string{"u-0", "u-1", "u-2"}, users.batches[0])
}

// TestAuditEventDetailsSkipUnselectedResources checks that a query selecting no resource loads none, since the
// details cost nothing however many IDs they record.
func TestAuditEventDetailsSkipUnselectedResources(t *testing.T) {
	users := &countingUserService{}
	ctx := detailsTestContext(&services.Catalog{UserService: users, RoleService: &fakeRoleService{}})

	built := buildAuditEventDetails(ctx, membershipUpdateEvent(t, "u-1", "r-1", "r-0").parsed, false)
	member := referenceOf(t, built.Fields[1].Value)
	assert.Nil(t, member.Resource())
	assert.Equal(t, gid.ToGlobalID(types.UserModelType, "u-1"), string(member.ResourceID))
	assert.Empty(t, users.batches)
}

func TestAuditEventDetailsFailedReference(t *testing.T) {
	// Any other error is logged and the reference has no resource, since the failed batch is shared by every
	// event resolved alongside it.
	ctx := detailsTestContext(&services.Catalog{
		UserService: &fakeUserService{err: errors.New("db down", errors.WithErrorCode(errors.EInternal))},
		RoleService: &fakeRoleService{},
	})
	details := details(ctx, membershipUpdateEvent(t, "u-1", "r-1", "r-0"))
	member := referenceOf(t, details.Fields[1].Value)
	assert.Nil(t, member.Resource())
	assert.Equal(t, gid.ToGlobalID(types.UserModelType, "u-1"), string(member.ResourceID))
}

func TestAuditEventDetailsValues(t *testing.T) {
	details := details(context.Background(), auditEventResolverFor(t, `{"actor":{"type":"system"},"outcome":{"result":"success"},
		"action":"workspace.update","details_schema":"workspace.update",
		"details":{"changed_fields":["runner_tags"],"runner_tags":["linux"],"output_visibility":null,
			"max_job_duration_minutes":60,"prevent_destroy_plan":true}}`))

	assert.Equal(t, []string{"runner_tags"}, details.ChangedFields)
	byName := map[string]*AuditEventDetailValueResolver{}
	for _, field := range details.Fields {
		byName[field.Name] = field.Value
	}

	minutes, ok := byName["max_job_duration_minutes"].ToAuditEventIntegerValue()
	require.True(t, ok)
	assert.Equal(t, Int64(60), minutes.Integer)
	prevent, ok := byName["prevent_destroy_plan"].ToAuditEventBooleanValue()
	require.True(t, ok)
	assert.True(t, prevent.Boolean)
	tags, ok := byName["runner_tags"].ToAuditEventListValue()
	require.True(t, ok)
	tag, ok := tags.Items[0].ToAuditEventStringValue()
	require.True(t, ok)
	assert.Equal(t, "linux", tag.String)
	// An inherited setting is a recorded null.
	value, recorded := byName["output_visibility"]
	assert.True(t, recorded)
	assert.Nil(t, value)
}

func TestAuditEventTargetResources(t *testing.T) {
	const userID = "7c2d4e6f-8a9b-4c0d-9e1f-2a3b4c5d6e7f"
	ctx := detailsTestContext(&services.Catalog{
		UserService: &fakeUserService{users: []models.User{{Metadata: models.ResourceMetadata{ID: userID}, Username: "jane"}}},
	})
	event := auditEventResolverFor(t, fmt.Sprintf(`{"actor":{"type":"system"},"outcome":{"result":"success"},
		"targets":[{"type":"user","id":%q},{"type":"namespace_membership","id":"m-1"}]}`, userID))

	targets := event.targets(ctx, true)
	user, ok := targets[0].Resource().ToUser()
	require.True(t, ok)
	assert.Equal(t, "jane", user.Username())
	// A type that isn't loaded has no resource.
	assert.Nil(t, targets[1].Resource())

	// A query that doesn't select the resource loads none.
	assert.Nil(t, event.targets(ctx, false)[0].Resource())
}
