package resolver

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
)

// TestToRunVariables verifies run variable inputs are converted with their key, value, and category,
// and that each variable gets its own copy of the value.
func TestToRunVariables(t *testing.T) {
	variables := toRunVariables([]RunVariableInput{
		{Key: "region", Value: "us-east-1", Category: "terraform"},
		{Key: "TF_LOG", Value: "DEBUG", Category: "environment"},
	})

	require.Len(t, variables, 2)
	assert.Equal(t, "region", variables[0].Key)
	assert.Equal(t, "us-east-1", *variables[0].Value)
	assert.Equal(t, models.TerraformVariableCategory, variables[0].Category)
	assert.Equal(t, "TF_LOG", variables[1].Key)
	assert.Equal(t, "DEBUG", *variables[1].Value)
	assert.Equal(t, models.EnvironmentVariableCategory, variables[1].Category)
	// Variables are run-scoped, so none are sensitive or tied to a namespace.
	assert.False(t, variables[0].Sensitive)
	assert.Nil(t, variables[0].NamespacePath)
}

// TestToRunVariables_Empty verifies an empty input gives an empty, non-nil slice, as before the
// conversion was shared.
func TestToRunVariables_Empty(t *testing.T) {
	variables := toRunVariables([]RunVariableInput{})
	assert.NotNil(t, variables)
	assert.Empty(t, variables)
}

// TestToRunAnnotations verifies annotation inputs are converted in order, keeping an optional link.
func TestToRunAnnotations(t *testing.T) {
	link := "https://example.com"
	annotations := toRunAnnotations([]RunAnnotationInput{
		{Key: "ticket", Value: "JIRA-1", Link: &link},
		{Key: "ticket", Value: "JIRA-2"},
	})

	assert.Equal(t, []*models.RunAnnotation{
		{Key: "ticket", Value: "JIRA-1", Link: &link},
		{Key: "ticket", Value: "JIRA-2"},
	}, annotations)
}

// TestToRunAnnotations_Empty verifies an empty input gives nil, matching the gRPC path.
func TestToRunAnnotations_Empty(t *testing.T) {
	assert.Nil(t, toRunAnnotations([]RunAnnotationInput{}))
	assert.Nil(t, toRunAnnotations(nil))
}
