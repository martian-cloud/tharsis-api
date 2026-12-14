//go:build integration

package db

import (
	"context"
	"sort"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
)

func createLockedTerraformProvidersTestWorkspaces(ctx context.Context, t *testing.T, testClient *testClient) (*models.Workspace, *models.Workspace) {
	group, err := testClient.client.Groups.CreateGroup(ctx, &models.Group{
		Name:      "wsp-group",
		FullPath:  "wsp-group",
		CreatedBy: models.Actor{Subject: "db-integration-tests"},
	})
	require.NoError(t, err)

	otherGroup, err := testClient.client.Groups.CreateGroup(ctx, &models.Group{
		Name:      "wsp-other",
		FullPath:  "wsp-other",
		CreatedBy: models.Actor{Subject: "db-integration-tests"},
	})
	require.NoError(t, err)

	ws1, err := testClient.client.Workspaces.CreateWorkspace(ctx, &models.Workspace{
		Name:           "ws1",
		GroupID:        group.Metadata.ID,
		CreatedBy:      models.Actor{Subject: "db-integration-tests"},
		MaxJobDuration: new(int32(1)),
	})
	require.NoError(t, err)

	ws2, err := testClient.client.Workspaces.CreateWorkspace(ctx, &models.Workspace{
		Name:           "ws2",
		GroupID:        otherGroup.Metadata.ID,
		CreatedBy:      models.Actor{Subject: "db-integration-tests"},
		MaxJobDuration: new(int32(1)),
	})
	require.NoError(t, err)

	return ws1, ws2
}

func testLockedTerraformProvider(namespace, providerType, version string, major, minor, patch int, prerelease string) *models.LockedTerraformProvider {
	return &models.LockedTerraformProvider{
		ProviderHostname:  "registry.terraform.io",
		ProviderNamespace: namespace,
		ProviderType:      providerType,
		Version:           version,
		VersionMajor:      major,
		VersionMinor:      minor,
		VersionPatch:      patch,
		VersionPrerelease: prerelease,
	}
}

func TestLockedTerraformProviders_CreateLockedTerraformProviders(t *testing.T) {
	ctx := context.Background()
	testClient := newTestClient(ctx, t)
	defer testClient.close(ctx)

	ws1, _ := createLockedTerraformProvidersTestWorkspaces(ctx, t, testClient)

	list := func(t *testing.T) map[string]models.LockedTerraformProvider {
		t.Helper()
		result, err := testClient.client.LockedTerraformProviders.GetLockedTerraformProviders(ctx, &GetLockedTerraformProvidersInput{
			Filter: &LockedTerraformProviderFilter{WorkspaceID: &ws1.Metadata.ID},
		})
		require.NoError(t, err)
		byType := map[string]models.LockedTerraformProvider{}
		for _, p := range result.LockedTerraformProviders {
			byType[p.ProviderType] = p
		}
		return byType
	}

	require.NoError(t, testClient.client.LockedTerraformProviders.CreateLockedTerraformProviders(ctx, ws1.Metadata.ID, []*models.LockedTerraformProvider{
		testLockedTerraformProvider("hashicorp", "aws", "5.0.0", 5, 0, 0, ""),
		testLockedTerraformProvider("hashicorp", "random", "3.6.0", 3, 6, 0, ""),
	}))

	first := list(t)
	require.Len(t, first, 2)
	assert.Equal(t, "trn:locked_terraform_provider:wsp-group/ws1/registry.terraform.io/hashicorp/aws", first["aws"].Metadata.TRN)
	assert.Equal(t, "wsp-group/ws1", first["aws"].WorkspacePath)

	constraints := "~> 5.0"
	aws := testLockedTerraformProvider("hashicorp", "aws", "5.1.0", 5, 1, 0, "")
	aws.Constraints = &constraints
	require.NoError(t, testClient.client.LockedTerraformProviders.DeleteLockedTerraformProviders(ctx, ws1.Metadata.ID))
	require.NoError(t, testClient.client.LockedTerraformProviders.CreateLockedTerraformProviders(ctx, ws1.Metadata.ID, []*models.LockedTerraformProvider{
		aws,
		testLockedTerraformProvider("hashicorp", "null", "3.2.0", 3, 2, 0, ""),
	}))

	second := list(t)
	require.Len(t, second, 2)
	assert.NotContains(t, second, "random")
	assert.Equal(t, "5.1.0", second["aws"].Version)
	assert.Equal(t, &constraints, second["aws"].Constraints)

	// Creating nothing is a no-op.
	require.NoError(t, testClient.client.LockedTerraformProviders.CreateLockedTerraformProviders(ctx, ws1.Metadata.ID, nil))

	byID, err := testClient.client.LockedTerraformProviders.GetLockedTerraformProviderByID(ctx, second["aws"].Metadata.ID)
	require.NoError(t, err)
	require.NotNil(t, byID)
	assert.Equal(t, "5.1.0", byID.Version)

	byTRN, err := testClient.client.LockedTerraformProviders.GetLockedTerraformProviderByTRN(ctx, second["aws"].Metadata.TRN)
	require.NoError(t, err)
	require.NotNil(t, byTRN)
	assert.Equal(t, second["aws"].Metadata.ID, byTRN.Metadata.ID)

	missing, err := testClient.client.LockedTerraformProviders.GetLockedTerraformProviderByTRN(ctx, "trn:locked_terraform_provider:wsp-group/ws1/registry.terraform.io/hashicorp/nope")
	require.NoError(t, err)
	assert.Nil(t, missing)

	_, err = testClient.client.LockedTerraformProviders.GetLockedTerraformProviderByTRN(ctx, "trn:locked_terraform_provider:ws1/hashicorp/aws")
	assert.Equal(t, errors.EInvalid, errors.ErrorCode(err))

	require.NoError(t, testClient.client.LockedTerraformProviders.DeleteLockedTerraformProviders(ctx, ws1.Metadata.ID))
	assert.Empty(t, list(t))
}

func TestLockedTerraformProviders_GetLockedTerraformProviders(t *testing.T) {
	ctx := context.Background()
	testClient := newTestClient(ctx, t)
	defer testClient.close(ctx)

	ws1, ws2 := createLockedTerraformProvidersTestWorkspaces(ctx, t, testClient)

	require.NoError(t, testClient.client.LockedTerraformProviders.CreateLockedTerraformProviders(ctx, ws1.Metadata.ID, []*models.LockedTerraformProvider{
		testLockedTerraformProvider("hashicorp", "aws", "5.0.0-beta1", 5, 0, 0, "beta1"),
		testLockedTerraformProvider("hashicorp", "random", "3.6.0", 3, 6, 0, ""),
	}))
	require.NoError(t, testClient.client.LockedTerraformProviders.CreateLockedTerraformProviders(ctx, ws2.Metadata.ID, []*models.LockedTerraformProvider{
		testLockedTerraformProvider("hashicorp", "aws", "5.0.0", 5, 0, 0, ""),
		testLockedTerraformProvider("hashicorp", "aws-other", "4.2.0", 4, 2, 0, ""),
	}))

	v500 := ProviderVersionBound{Major: 5}
	compare := func(operator ProviderVersionOperator) *ProviderVersionComparison {
		return &ProviderVersionComparison{Operator: operator, Bound: v500}
	}

	tests := []struct {
		name   string
		filter *LockedTerraformProviderFilter
		expect []string
	}{
		{
			name:   "all",
			filter: &LockedTerraformProviderFilter{},
			expect: []string{"wsp-group/ws1 aws 5.0.0-beta1", "wsp-group/ws1 random 3.6.0", "wsp-other/ws2 aws 5.0.0", "wsp-other/ws2 aws-other 4.2.0"},
		},
		{
			name:   "group path prefix",
			filter: &LockedTerraformProviderFilter{NamespacePathPrefix: new("wsp-group")},
			expect: []string{"wsp-group/ws1 aws 5.0.0-beta1", "wsp-group/ws1 random 3.6.0"},
		},
		{
			name:   "provider",
			filter: &LockedTerraformProviderFilter{ProviderNamespace: new("hashicorp"), ProviderType: new("aws")},
			expect: []string{"wsp-group/ws1 aws 5.0.0-beta1", "wsp-other/ws2 aws 5.0.0"},
		},
		{
			name:   "exact version",
			filter: &LockedTerraformProviderFilter{Version: new("5.0.0")},
			expect: []string{"wsp-other/ws2 aws 5.0.0"},
		},
		{
			name:   "less than includes the bound's prereleases",
			filter: &LockedTerraformProviderFilter{ProviderType: new("aws"), VersionComparison: compare(ProviderVersionLessThan)},
			expect: []string{"wsp-group/ws1 aws 5.0.0-beta1"},
		},
		{
			name:   "less than or equal includes the bound",
			filter: &LockedTerraformProviderFilter{ProviderType: new("aws"), VersionComparison: compare(ProviderVersionLessThanOrEqual)},
			expect: []string{"wsp-group/ws1 aws 5.0.0-beta1", "wsp-other/ws2 aws 5.0.0"},
		},
		{
			name:   "greater than excludes the bound and its prereleases",
			filter: &LockedTerraformProviderFilter{ProviderType: new("aws"), VersionComparison: compare(ProviderVersionGreaterThan)},
			expect: []string{},
		},
		{
			name:   "greater than includes a later version's prereleases",
			filter: &LockedTerraformProviderFilter{ProviderType: new("aws"), VersionComparison: &ProviderVersionComparison{Operator: ProviderVersionGreaterThan, Bound: ProviderVersionBound{Major: 4}}},
			expect: []string{"wsp-group/ws1 aws 5.0.0-beta1", "wsp-other/ws2 aws 5.0.0"},
		},
		{
			name:   "greater than or equal excludes the bound's prereleases",
			filter: &LockedTerraformProviderFilter{ProviderType: new("aws"), VersionComparison: compare(ProviderVersionGreaterThanOrEqual)},
			expect: []string{"wsp-other/ws2 aws 5.0.0"},
		},
		{
			name:   "hostname",
			filter: &LockedTerraformProviderFilter{ProviderHostname: new("example.com")},
			expect: []string{},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			result, err := testClient.client.LockedTerraformProviders.GetLockedTerraformProviders(ctx, &GetLockedTerraformProvidersInput{Filter: test.filter})
			require.NoError(t, err)

			got := []string{}
			for _, p := range result.LockedTerraformProviders {
				got = append(got, p.WorkspacePath+" "+p.ProviderType+" "+p.Version)
			}
			sort.Strings(got)
			assert.Equal(t, test.expect, got)
		})
	}

	t.Run("sorts by workspace path", func(t *testing.T) {
		sortBy := LockedTerraformProviderSortableFieldWorkspacePathDesc
		result, err := testClient.client.LockedTerraformProviders.GetLockedTerraformProviders(ctx, &GetLockedTerraformProvidersInput{Sort: &sortBy})
		require.NoError(t, err)
		require.Len(t, result.LockedTerraformProviders, 4)
		assert.Equal(t, "wsp-other/ws2", result.LockedTerraformProviders[0].WorkspacePath)
		assert.Equal(t, "wsp-group/ws1", result.LockedTerraformProviders[3].WorkspacePath)
	})

	t.Run("rows are removed with the workspace", func(t *testing.T) {
		require.NoError(t, testClient.client.Workspaces.DeleteWorkspace(ctx, ws2))
		result, err := testClient.client.LockedTerraformProviders.GetLockedTerraformProviders(ctx, &GetLockedTerraformProvidersInput{})
		require.NoError(t, err)
		assert.Len(t, result.LockedTerraformProviders, 2)
	})
}
