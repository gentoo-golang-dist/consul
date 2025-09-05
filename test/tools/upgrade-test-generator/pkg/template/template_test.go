package template_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/test/tools/upgrade-test-generator/pkg/template"
)

func TestPostUpgradeAssertionIdentifier(t *testing.T) {
	// since the code gen relies upon this being a specific value, we are hard-coding a test
	// here to remind anyone who changes this that they need to update the template as well
	assert.Equal(t, "postUpgradeAssertion", template.PostUpgradeAssertionIdentifier)
}

func Test_IsExcluded(t *testing.T) {
	tests := []struct {
		name     string
		excluded bool
	}{
		{
			name:     "TestAPI_AgentLeave",
			excluded: true,
		},
		{
			name:     "TestAPI_Peering_GenerateToken_Read_Establish_Delete",
			excluded: true,
		},
		{
			name:     "TestAPI_notExcluded",
			excluded: false,
		},
	}

	for _, tc := range tests {
		require.Equal(t, tc.excluded, template.IsExcluded(tc.name))
	}
}
