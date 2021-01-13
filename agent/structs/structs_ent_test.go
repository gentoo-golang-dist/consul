// +build consulent

package structs

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
)

// this is set to an invalid field name so that we do not exclude the field from
// fuzz testing of the cache key.
var enterpriseMetaField = "_"

func TestCheckServiceNode_CanRead_WithNamespaces(t *testing.T) {
	type testCase struct {
		name     string
		csn      CheckServiceNode
		expected acl.EnforcementDecision
	}

	rules := `
namespace "ns1" {
	service "service-name" {
		policy = "read"
	}
	node "node1" {
		policy = "read"
	}
}
`
	cfg := &acl.Config{WildcardName: WildcardSpecifier}
	authz, err := acl.NewAuthorizerFromRules("1", 0, rules, acl.SyntaxCurrent, cfg, nil)
	require.NoError(t, err)

	fn := func(t *testing.T, tc testCase) {
		actual := tc.csn.CanRead(authz)
		require.Equal(t, tc.expected, actual)
	}

	var testCases = []testCase{
		{
			name: "service namespace match",
			csn: CheckServiceNode{
				Node: &Node{Node: "node1"},
				Service: &NodeService{
					Service:        "service-name",
					EnterpriseMeta: EnterpriseMeta{Namespace: "ns1"},
				},
			},
			expected: acl.Allow,
		},
		{
			name: "service namespace mismatch",
			csn: CheckServiceNode{
				Node: &Node{Node: "node1"},
				Service: &NodeService{
					Service:        "service-name",
					EnterpriseMeta: EnterpriseMeta{Namespace: "other"},
				},
			},
			expected: acl.Deny,
		},
		{
			name: "node read not authorized",
			csn: CheckServiceNode{
				Node: &Node{Node: "node2"},
				Service: &NodeService{
					Service:        "service-name",
					EnterpriseMeta: EnterpriseMeta{Namespace: "ns1"},
				},
			},
			expected: acl.Deny,
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			fn(t, tc)
		})
	}
}

func TestServiceID_String(t *testing.T) {
	t.Run("value", func(t *testing.T) {
		sid := NewServiceID("the-id", &EnterpriseMeta{Namespace: "foo"})
		require.Equal(t, "foo/the-id", fmt.Sprintf("%v", sid))
	})
	t.Run("pointer", func(t *testing.T) {
		sid := NewServiceID("the-id", &EnterpriseMeta{Namespace: "foo"})
		require.Equal(t, "foo/the-id", fmt.Sprintf("%v", &sid))
	})
}

func TestCheckID_String(t *testing.T) {
	t.Run("value", func(t *testing.T) {
		cid := NewCheckID("the-id", &EnterpriseMeta{Namespace: "foo"})
		require.Equal(t, "foo/the-id", fmt.Sprintf("%v", cid))
	})
	t.Run("pointer", func(t *testing.T) {
		cid := NewCheckID("the-id", &EnterpriseMeta{Namespace: "foo"})
		require.Equal(t, "foo/the-id", fmt.Sprintf("%v", &cid))
	})
}

func TestServiceName_String(t *testing.T) {
	t.Run("value", func(t *testing.T) {
		sn := NewServiceName("the-id", &EnterpriseMeta{Namespace: "foo"})
		require.Equal(t, "foo/the-id", fmt.Sprintf("%v", sn))
	})
	t.Run("pointer", func(t *testing.T) {
		sn := NewServiceName("the-id", &EnterpriseMeta{Namespace: "foo"})
		require.Equal(t, "foo/the-id", fmt.Sprintf("%v", &sn))
	})
}
