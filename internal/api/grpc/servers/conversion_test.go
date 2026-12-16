package servers

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	pb "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/protos/gen"
)

func TestApplyDependencyLockFilePrecedence(t *testing.T) {
	precedenceInput := func(p pb.DependencyLockFilePrecedence) *pb.NamespaceDependencyLockFilePrecedenceInput {
		return &pb.NamespaceDependencyLockFilePrecedenceInput{
			Value: &pb.NamespaceDependencyLockFilePrecedenceInput_Precedence{Precedence: p},
		}
	}

	tests := []struct {
		name string
		// initial is the setting before the input is applied; nil starts unset so no case is a silent no-op.
		initial       *models.DependencyLockFilePrecedence
		input         *pb.NamespaceDependencyLockFilePrecedenceInput
		expect        *models.DependencyLockFilePrecedence
		expectInvalid bool
	}{
		{
			name:    "nil input leaves the setting unchanged",
			initial: new(models.DependencyLockFilePrecedenceWorkspaceFirst),
			expect:  new(models.DependencyLockFilePrecedenceWorkspaceFirst),
		},
		{
			name:    "inherit clears the setting",
			initial: new(models.DependencyLockFilePrecedenceWorkspaceFirst),
			input:   &pb.NamespaceDependencyLockFilePrecedenceInput{Value: &pb.NamespaceDependencyLockFilePrecedenceInput_Inherit{Inherit: true}},
			expect:  nil,
		},
		{
			name:    "inherit false leaves the setting unchanged",
			initial: new(models.DependencyLockFilePrecedenceWorkspaceFirst),
			input:   &pb.NamespaceDependencyLockFilePrecedenceInput{Value: &pb.NamespaceDependencyLockFilePrecedenceInput_Inherit{Inherit: false}},
			expect:  new(models.DependencyLockFilePrecedenceWorkspaceFirst),
		},
		{
			name:   "configuration first maps to the model value",
			input:  precedenceInput(pb.DependencyLockFilePrecedence_DEPENDENCY_LOCK_FILE_PRECEDENCE_CONFIGURATION_FIRST),
			expect: new(models.DependencyLockFilePrecedenceConfigurationFirst),
		},
		{
			name:   "workspace first maps to the model value",
			input:  precedenceInput(pb.DependencyLockFilePrecedence_DEPENDENCY_LOCK_FILE_PRECEDENCE_WORKSPACE_FIRST),
			expect: new(models.DependencyLockFilePrecedenceWorkspaceFirst),
		},
		{
			name:   "configuration only maps to the model value",
			input:  precedenceInput(pb.DependencyLockFilePrecedence_DEPENDENCY_LOCK_FILE_PRECEDENCE_CONFIGURATION_ONLY),
			expect: new(models.DependencyLockFilePrecedenceConfigurationOnly),
		},
		{
			name:          "unspecified is applied but fails model validation",
			initial:       new(models.DependencyLockFilePrecedenceWorkspaceFirst),
			input:         precedenceInput(pb.DependencyLockFilePrecedence_DEPENDENCY_LOCK_FILE_PRECEDENCE_UNSPECIFIED),
			expect:        new(models.DependencyLockFilePrecedence("unspecified")),
			expectInvalid: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			target := test.initial
			applyDependencyLockFilePrecedence(test.input, &target)
			assert.Equal(t, test.expect, target)

			err := (&models.Group{Name: "group", DependencyLockFilePrecedence: target}).Validate()
			if test.expectInvalid {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}
