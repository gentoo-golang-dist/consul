//go:build consulent
// +build consulent

package structs

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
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
	authz, err := acl.NewAuthorizerFromRules(rules, acl.SyntaxCurrent, cfg, nil)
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
		sid := NewServiceID("the-id", &EnterpriseMeta{Partition: "ap1", Namespace: "foo"})
		require.Equal(t, "ap1/foo/the-id", fmt.Sprintf("%v", sid))
	})
	t.Run("pointer", func(t *testing.T) {
		sid := NewServiceID("the-id", &EnterpriseMeta{Partition: "ap1", Namespace: "foo"})
		require.Equal(t, "ap1/foo/the-id", fmt.Sprintf("%v", &sid))
	})
}

func TestCheckID_String(t *testing.T) {
	t.Run("value", func(t *testing.T) {
		cid := NewCheckID("the-id", &EnterpriseMeta{Partition: "ap1", Namespace: "foo"})
		require.Equal(t, "ap1/foo/the-id", fmt.Sprintf("%v", cid))
	})
	t.Run("pointer", func(t *testing.T) {
		cid := NewCheckID("the-id", &EnterpriseMeta{Partition: "ap1", Namespace: "foo"})
		require.Equal(t, "ap1/foo/the-id", fmt.Sprintf("%v", &cid))
	})
}

func TestServiceName_String(t *testing.T) {
	t.Run("value", func(t *testing.T) {
		sn := NewServiceName("the-id", &EnterpriseMeta{Partition: "ap1", Namespace: "foo"})
		require.Equal(t, "ap1/foo/the-id", fmt.Sprintf("%v", sn))
	})
	t.Run("pointer", func(t *testing.T) {
		sn := NewServiceName("the-id", &EnterpriseMeta{Partition: "ap1", Namespace: "foo"})
		require.Equal(t, "ap1/foo/the-id", fmt.Sprintf("%v", &sn))
	})
}

func TestIntention_HasWildcardSource(t *testing.T) {
	t.Run("double wildcard", func(t *testing.T) {
		ixn := Intention{
			SourceName: WildcardSpecifier,
			SourceNS:   WildcardSpecifier,
		}
		require.True(t, ixn.HasWildcardSource())
	})

	t.Run("single wildcard", func(t *testing.T) {
		ixn := Intention{
			SourceName: "web",
			SourceNS:   WildcardSpecifier,
		}
		require.False(t, ixn.HasWildcardSource())
	})

	t.Run("false", func(t *testing.T) {
		ixn := Intention{
			SourceName: "web",
			SourceNS:   "frontend",
		}
		require.False(t, ixn.HasWildcardDestination())
	})
}

func TestIntention_HasWildcardDestination(t *testing.T) {
	t.Run("double wildcard", func(t *testing.T) {
		ixn := Intention{
			DestinationName: WildcardSpecifier,
			DestinationNS:   WildcardSpecifier,
		}
		require.True(t, ixn.HasWildcardDestination())
	})

	t.Run("single wildcard", func(t *testing.T) {
		ixn := Intention{
			DestinationName: "web",
			DestinationNS:   WildcardSpecifier,
		}
		require.False(t, ixn.HasWildcardDestination())
	})

	t.Run("false", func(t *testing.T) {
		ixn := Intention{
			DestinationName: "web",
			DestinationNS:   "frontend",
		}
		require.False(t, ixn.HasWildcardDestination())
	})
}

func TestEqualPartitions(t *testing.T) {
	type testcase struct {
		a, b   string
		expect bool
	}
	cases := []testcase{
		{"", "", true},
		{"default", "", true},
		{"DeFaUlT", "", true},
		{"dEfAuLt", "", true},
		{"DeFaUlT", "dEfAuLt", true},
		{"", "foo", false},
		{"foo", "foo", true},
		{"FoO", "fOo", true},
		{"bar", "foo", false},
	}
	for _, tc := range cases {
		t.Run(tc.a+" eq? "+tc.b, func(t *testing.T) {
			assert.Equal(t, tc.expect, EqualPartitions(tc.a, tc.b))
			assert.Equal(t, tc.expect, EqualPartitions(tc.b, tc.a))
		})
	}
}

func TestIsDefaultPartition(t *testing.T) {
	assert.True(t, IsDefaultPartition(""))
	assert.True(t, IsDefaultPartition("default"))
	assert.True(t, IsDefaultPartition("DeFaUlT"))
	assert.False(t, IsDefaultPartition("foo"))
	assert.False(t, IsDefaultPartition("bar"))
}
