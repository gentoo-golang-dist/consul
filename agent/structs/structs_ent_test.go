//go:build consulent
// +build consulent

package structs

import (
	"fmt"
	"math/rand"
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
	authz, err := acl.NewAuthorizerFromRules(rules, cfg, nil)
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
					EnterpriseMeta: acl.EnterpriseMeta{Namespace: "ns1"},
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
					EnterpriseMeta: acl.EnterpriseMeta{Namespace: "other"},
				},
			},
			expected: acl.Deny,
		},
		{
			name: "namespace collision with imported service",
			csn: CheckServiceNode{
				Node: &Node{Node: "node1", PeerName: "cluster-02"},
				Service: &NodeService{
					Service:        "service-name",
					EnterpriseMeta: acl.EnterpriseMeta{Namespace: "ns1"},
					PeerName:       "cluster-02",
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
					EnterpriseMeta: acl.EnterpriseMeta{Namespace: "ns1"},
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
		sid := NewServiceID("the-id", &acl.EnterpriseMeta{Partition: "ap1", Namespace: "foo"})
		require.Equal(t, "ap1/foo/the-id", fmt.Sprintf("%v", sid))
	})
	t.Run("pointer", func(t *testing.T) {
		sid := NewServiceID("the-id", &acl.EnterpriseMeta{Partition: "ap1", Namespace: "foo"})
		require.Equal(t, "ap1/foo/the-id", fmt.Sprintf("%v", &sid))
	})
}

func TestCheckID_String(t *testing.T) {
	t.Run("value", func(t *testing.T) {
		cid := NewCheckID("the-id", &acl.EnterpriseMeta{Partition: "ap1", Namespace: "foo"})
		require.Equal(t, "ap1/foo/the-id", fmt.Sprintf("%v", cid))
	})
	t.Run("pointer", func(t *testing.T) {
		cid := NewCheckID("the-id", &acl.EnterpriseMeta{Partition: "ap1", Namespace: "foo"})
		require.Equal(t, "ap1/foo/the-id", fmt.Sprintf("%v", &cid))
	})
}

func TestServiceName_String(t *testing.T) {
	t.Run("value", func(t *testing.T) {
		sn := NewServiceName("the-id", &acl.EnterpriseMeta{Partition: "ap1", Namespace: "foo"})
		require.Equal(t, "ap1/foo/the-id", fmt.Sprintf("%v", sn))
	})
	t.Run("pointer", func(t *testing.T) {
		sn := NewServiceName("the-id", &acl.EnterpriseMeta{Partition: "ap1", Namespace: "foo"})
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

func TestServiceList_Sort_Enterprise(t *testing.T) {
	type testcase struct {
		name   string
		list   []ServiceName
		expect []ServiceName
	}

	run := func(t *testing.T, tc testcase) {
		t.Run("written order", func(t *testing.T) {
			ServiceList(tc.list).Sort()
			require.Equal(t, tc.expect, tc.list)
		})
		t.Run("random order", func(t *testing.T) {
			rand.Shuffle(len(tc.list), func(i, j int) {
				tc.list[i], tc.list[j] = tc.list[j], tc.list[i]
			})
			ServiceList(tc.list).Sort()
			require.Equal(t, tc.expect, tc.list)
		})
	}

	sn := func(ap, ns, name string) ServiceName {
		entMeta := acl.NewEnterpriseMetaWithPartition(ap, ns)
		return NewServiceName(name, &entMeta)
	}

	// NOTE: we only have to test things with partitions and namespaces since
	// the standard test handles general sorting by service name.

	cases := []testcase{
		{
			name: "just namespaces",
			list: []ServiceName{
				sn("part", "food", "api"),
				sn("part", "zip", "api"),
				sn("part", "ba", "api"),
				sn("part", "foo", "api"),
				sn("part", "bar", "api"),
				sn("part", "foo", "api"),
				sn("part", "bar", "api"),
				sn("part", "barrier", "api"),
			},
			expect: []ServiceName{
				sn("part", "ba", "api"),
				sn("part", "bar", "api"),
				sn("part", "bar", "api"),
				sn("part", "barrier", "api"),
				sn("part", "foo", "api"),
				sn("part", "foo", "api"),
				sn("part", "food", "api"),
				sn("part", "zip", "api"),
			},
		},
		{
			name: "just partitions",
			list: []ServiceName{
				sn("food", "ns", "api"),
				sn("zip", "ns", "api"),
				sn("ba", "ns", "api"),
				sn("foo", "ns", "api"),
				sn("bar", "ns", "api"),
				sn("foo", "ns", "api"),
				sn("bar", "ns", "api"),
				sn("barrier", "ns", "api"),
			},
			expect: []ServiceName{
				sn("ba", "ns", "api"),
				sn("bar", "ns", "api"),
				sn("bar", "ns", "api"),
				sn("barrier", "ns", "api"),
				sn("foo", "ns", "api"),
				sn("foo", "ns", "api"),
				sn("food", "ns", "api"),
				sn("zip", "ns", "api"),
			},
		},
		{
			name: "all",
			list: []ServiceName{
				sn("a2", "b2", "c1"),
				sn("a1", "b1", "c1"),
				sn("a1", "b2", "c2"),
				sn("a2", "b1", "c1"),
				sn("a1", "b1", "c2"),
				sn("a2", "b1", "c2"),
				sn("a2", "b2", "c2"),
				sn("a1", "b2", "c1"),
			},
			expect: []ServiceName{
				sn("a1", "b1", "c1"),
				sn("a1", "b1", "c2"),
				sn("a1", "b2", "c1"),
				sn("a1", "b2", "c2"),
				sn("a2", "b1", "c1"),
				sn("a2", "b1", "c2"),
				sn("a2", "b2", "c1"),
				sn("a2", "b2", "c2"),
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			run(t, tc)
		})
	}
}

func Test_NodeService_WithNormalizedUpstreams(t *testing.T) {
	cases := map[string]struct {
		input  *NodeService
		expect *NodeService
	}{
		"nil": {
			input:  nil,
			expect: nil,
		},
		"non-sidecar": {
			input: &NodeService{
				// This should prevent it from normalizing.
				Kind:    ServiceKindTypical,
				ID:      "web-1",
				Service: "web",
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "ap1",
					Namespace: "ns1",
				},
				Proxy: ConnectProxyConfig{
					DestinationServiceName: "web",
					Upstreams: Upstreams{
						{
							DestinationName: "up",
						},
					},
				},
			},
			expect: &NodeService{
				Kind:    ServiceKindTypical,
				ID:      "web-1",
				Service: "web",
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "ap1",
					Namespace: "ns1",
				},
				Proxy: ConnectProxyConfig{
					DestinationServiceName: "web",
					Upstreams: Upstreams{
						{
							DestinationName: "up",
						},
					},
				},
			},
		},
		"sidecar": {
			input: &NodeService{
				Kind:    ServiceKindConnectProxy,
				ID:      "web-1",
				Service: "web",
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "ap1",
					Namespace: "ns1",
				},
				Proxy: ConnectProxyConfig{
					DestinationServiceName: "web",
					Upstreams: Upstreams{
						{
							DestinationName: "up",
						},
					},
				},
			},
			expect: &NodeService{
				Kind:    ServiceKindConnectProxy,
				ID:      "web-1",
				Service: "web",
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "ap1",
					Namespace: "ns1",
				},
				Proxy: ConnectProxyConfig{
					DestinationServiceName: "web",
					Upstreams: Upstreams{
						{
							DestinationName:      "up",
							DestinationPartition: "ap1",
							DestinationNamespace: "ns1",
						},
					},
				},
			},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			output := tc.input.WithNormalizedUpstreams()
			require.Equal(t, tc.expect, output)
			if tc.input == nil {
				require.Nil(t, output)
			} else {
				require.False(t, tc.input == output)
			}
		})
	}
}
