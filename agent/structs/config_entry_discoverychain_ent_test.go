//go:build consulent
// +build consulent

package structs

import (
	"bytes"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
)

func TestConfigEntries_ListRelatedServices_AndACLs_Namespaces(t *testing.T) {
	// This test tests both of these because they are related functions.
	t.Parallel()

	newServiceACL := func(t *testing.T, canRead, canWrite []ServiceID) acl.Authorizer {
		t.Helper()
		var buf bytes.Buffer
		for _, s := range canRead {
			buf.WriteString(fmt.Sprintf("namespace %q {service %q { policy = \"read\" }}\n", s.NamespaceOrDefault(), s.ID))
		}
		for _, s := range canWrite {
			buf.WriteString(fmt.Sprintf("namespace %q {service %q { policy = \"write\" }}\n", s.NamespaceOrDefault(), s.ID))
		}

		policy, err := acl.NewPolicyFromSource(buf.String(), acl.SyntaxCurrent, nil, nil)
		require.NoError(t, err)

		authorizer, err := acl.NewPolicyAuthorizerWithDefaults(acl.DenyAll(), []*acl.Policy{policy}, nil)
		require.NoError(t, err)
		return authorizer
	}

	type createAuthorizerFn func(t *testing.T) acl.Authorizer

	type testACL struct {
		name     string
		create   createAuthorizerFn
		canRead  bool
		canWrite bool
	}

	fooMeta := EnterpriseMeta{Namespace: "foo"}
	barMeta := EnterpriseMeta{Namespace: "bar"}
	testFoo := NewServiceID("test", &fooMeta)
	testBar := NewServiceID("test", &barMeta)
	otherFoo := NewServiceID("other", &fooMeta)
	otherBar := NewServiceID("other", &barMeta)

	defaultDenyTestCase := testACL{
		name:     "deny",
		create:   func(t *testing.T) acl.Authorizer { return newServiceACL(t, nil, nil) },
		canRead:  false,
		canWrite: false,
	}

	wrongNamespaceReadDeniedTestCase := testACL{
		name:     "wrong-namespace",
		create:   func(t *testing.T) acl.Authorizer { return newServiceACL(t, []ServiceID{testBar}, nil) },
		canRead:  false,
		canWrite: false,
	}

	readAllowedTestCase := testACL{
		name:     "read-only",
		create:   func(t *testing.T) acl.Authorizer { return newServiceACL(t, []ServiceID{testFoo}, nil) },
		canRead:  true,
		canWrite: false,
	}

	writeNoLinkTestCase := testACL{
		name:     "write-without-links-allowed",
		create:   func(t *testing.T) acl.Authorizer { return newServiceACL(t, nil, []ServiceID{testFoo}) },
		canRead:  true,
		canWrite: true,
	}
	writeWithLinksDeniedTestCase := testACL{
		name:     "write-with-links-denied",
		create:   func(t *testing.T) acl.Authorizer { return newServiceACL(t, nil, []ServiceID{testFoo, otherFoo}) },
		canRead:  true,
		canWrite: false,
	}

	writeWithLinksAllowedTestCase := testACL{
		name:     "write-with-links-allowed",
		create:   func(t *testing.T) acl.Authorizer { return newServiceACL(t, nil, []ServiceID{testFoo, otherBar}) },
		canRead:  true,
		canWrite: true,
	}

	writeWithLinksImpliedServiceDeniedTestCase := testACL{
		name:     "write-with-links-svc-implied-denied",
		create:   func(t *testing.T) acl.Authorizer { return newServiceACL(t, nil, []ServiceID{testFoo, otherBar}) },
		canRead:  true,
		canWrite: false,
	}

	writeWithLinksImpliedServiceAllowedTestCase := testACL{
		name:     "write-with-links-svc-implied-allowed",
		create:   func(t *testing.T) acl.Authorizer { return newServiceACL(t, nil, []ServiceID{testFoo, testBar}) },
		canRead:  true,
		canWrite: true,
	}

	type tcase struct {
		entry          discoveryChainConfigEntry
		expectServices []ServiceID
		expectACLs     []testACL
	}

	cases := map[string]tcase{
		"resolver no links": {
			entry: &ServiceResolverConfigEntry{
				Kind:           ServiceResolver,
				Name:           "test",
				EnterpriseMeta: fooMeta,
			},
			expectACLs: []testACL{
				defaultDenyTestCase,
				wrongNamespaceReadDeniedTestCase,
				readAllowedTestCase,
				writeNoLinkTestCase,
			},
		},
		"resolver with redirect links": {
			entry: &ServiceResolverConfigEntry{
				Kind:           ServiceResolver,
				Name:           "test",
				EnterpriseMeta: fooMeta,
				Redirect: &ServiceResolverRedirect{
					Service:   "other",
					Namespace: "bar",
				},
			},
			expectServices: []ServiceID{otherBar},
			expectACLs: []testACL{
				defaultDenyTestCase,
				wrongNamespaceReadDeniedTestCase,
				readAllowedTestCase,
				writeWithLinksDeniedTestCase,
				writeWithLinksAllowedTestCase,
			},
		},
		"resolver with failover links": {
			entry: &ServiceResolverConfigEntry{
				Kind:           ServiceResolver,
				Name:           "test",
				EnterpriseMeta: fooMeta,
				Failover: map[string]ServiceResolverFailover{
					"*": {
						Service:   "other",
						Namespace: "bar",
					},
				},
			},
			expectServices: []ServiceID{otherBar},
			expectACLs: []testACL{
				defaultDenyTestCase,
				wrongNamespaceReadDeniedTestCase,
				readAllowedTestCase,
				writeWithLinksDeniedTestCase,
				writeWithLinksAllowedTestCase,
			},
		},
		"resolver with failover links implied service": {
			entry: &ServiceResolverConfigEntry{
				Kind:           ServiceResolver,
				Name:           "test",
				EnterpriseMeta: fooMeta,
				Failover: map[string]ServiceResolverFailover{
					"*": {
						Namespace: "bar",
					},
				},
			},
			expectServices: []ServiceID{testBar},
			expectACLs: []testACL{
				defaultDenyTestCase,
				readAllowedTestCase,
				writeWithLinksImpliedServiceDeniedTestCase,
				writeWithLinksImpliedServiceAllowedTestCase,
			},
		},
		"splitter no links": {
			entry: &ServiceSplitterConfigEntry{
				Kind:           ServiceSplitter,
				Name:           "test",
				EnterpriseMeta: fooMeta,
				Splits: []ServiceSplit{
					{
						Weight: 100.0,
					},
				},
			},
			expectServices: []ServiceID{},
			expectACLs: []testACL{
				defaultDenyTestCase,
				wrongNamespaceReadDeniedTestCase,
				readAllowedTestCase,
				writeNoLinkTestCase,
			},
		},
		"splitter with links": {
			entry: &ServiceSplitterConfigEntry{
				Kind:           ServiceSplitter,
				Name:           "test",
				EnterpriseMeta: fooMeta,
				Splits: []ServiceSplit{
					{
						Weight:    100.0,
						Service:   "other",
						Namespace: "bar",
					},
				},
			},
			expectServices: []ServiceID{otherBar},
			expectACLs: []testACL{
				defaultDenyTestCase,
				wrongNamespaceReadDeniedTestCase,
				readAllowedTestCase,
				writeWithLinksDeniedTestCase,
				writeWithLinksAllowedTestCase,
			},
		},
		"splitter with links implied service": {
			entry: &ServiceSplitterConfigEntry{
				Kind:           ServiceSplitter,
				Name:           "test",
				EnterpriseMeta: fooMeta,
				Splits: []ServiceSplit{
					{
						Weight:    100.0,
						Namespace: "bar",
					},
				},
			},
			expectServices: []ServiceID{testBar},
			expectACLs: []testACL{
				defaultDenyTestCase,
				readAllowedTestCase,
				writeWithLinksImpliedServiceDeniedTestCase,
				writeWithLinksImpliedServiceAllowedTestCase,
			},
		},
		"router no links": {
			entry: &ServiceRouterConfigEntry{
				Kind:           ServiceRouter,
				Name:           "test",
				EnterpriseMeta: fooMeta,
			},
			expectServices: []ServiceID{testFoo},
			expectACLs: []testACL{
				defaultDenyTestCase,
				wrongNamespaceReadDeniedTestCase,
				readAllowedTestCase,
				writeNoLinkTestCase,
			},
		},
		"router with links": {
			entry: &ServiceRouterConfigEntry{
				Kind:           ServiceRouter,
				Name:           "test",
				EnterpriseMeta: fooMeta,
				Routes: []ServiceRoute{
					{
						Match: &ServiceRouteMatch{HTTP: &ServiceRouteHTTPMatch{
							PathPrefix: "/other",
						}},
						Destination: &ServiceRouteDestination{
							Service:   "other",
							Namespace: "bar",
						},
					},
				},
			},
			expectServices: []ServiceID{testFoo, otherBar},
			expectACLs: []testACL{
				defaultDenyTestCase,
				wrongNamespaceReadDeniedTestCase,
				readAllowedTestCase,
				writeWithLinksDeniedTestCase,
				writeWithLinksAllowedTestCase,
			},
		},
		"router with links implied service": {
			entry: &ServiceRouterConfigEntry{
				Kind:           ServiceRouter,
				Name:           "test",
				EnterpriseMeta: fooMeta,
				Routes: []ServiceRoute{
					{
						Match: &ServiceRouteMatch{HTTP: &ServiceRouteHTTPMatch{
							PathPrefix: "/other",
						}},
						Destination: &ServiceRouteDestination{
							Namespace: "bar",
						},
					},
				},
			},
			expectServices: []ServiceID{testFoo, testBar},
			expectACLs: []testACL{
				defaultDenyTestCase,
				readAllowedTestCase,
				writeWithLinksImpliedServiceDeniedTestCase,
				writeWithLinksImpliedServiceAllowedTestCase,
			},
		},
	}

	for name, tc := range cases {
		tc := tc
		t.Run(name, func(t *testing.T) {
			// sanity check inputs
			require.NoError(t, tc.entry.Normalize())
			require.NoError(t, tc.entry.Validate())

			got := tc.entry.ListRelatedServices()
			require.ElementsMatch(t, tc.expectServices, got)

			for _, a := range tc.expectACLs {
				a := a
				t.Run(a.name, func(t *testing.T) {
					authz := a.create(t)
					require.Equal(t, a.canRead, tc.entry.CanRead(authz))
					require.Equal(t, a.canWrite, tc.entry.CanWrite(authz))
				})
			}
		})
	}
}

func TestConfigEntries_ListRelatedServices_AndACLs_Partitions(t *testing.T) {
	// This test tests both of these because they are related functions.
	t.Parallel()

	newServiceACL := func(t *testing.T, canRead, canWrite []ServiceID) acl.Authorizer {
		t.Helper()
		var buf bytes.Buffer
		for _, s := range canRead {
			buf.WriteString(fmt.Sprintf("partition %q {service %q { policy = \"read\" }}\n", s.PartitionOrDefault(), s.ID))
		}
		for _, s := range canWrite {
			buf.WriteString(fmt.Sprintf("partition %q {service %q { policy = \"write\" }}\n", s.PartitionOrDefault(), s.ID))
		}

		policy, err := acl.NewPolicyFromSource(buf.String(), acl.SyntaxCurrent, nil, nil)
		require.NoError(t, err)

		authorizer, err := acl.NewPolicyAuthorizerWithDefaults(acl.DenyAll(), []*acl.Policy{policy}, nil)
		require.NoError(t, err)
		return authorizer
	}

	type createAuthorizerFn func(t *testing.T) acl.Authorizer

	type testACL struct {
		name     string
		create   createAuthorizerFn
		canRead  bool
		canWrite bool
	}

	fooMeta := EnterpriseMeta{Partition: "foo"}
	barMeta := EnterpriseMeta{Partition: "bar"}
	testFoo := NewServiceID("test", &fooMeta)
	testBar := NewServiceID("test", &barMeta)
	otherFoo := NewServiceID("other", &fooMeta)
	otherBar := NewServiceID("other", &barMeta)

	defaultDenyTestCase := testACL{
		name:     "deny",
		create:   func(t *testing.T) acl.Authorizer { return newServiceACL(t, nil, nil) },
		canRead:  false,
		canWrite: false,
	}

	wrongPartitionReadDeniedTestCase := testACL{
		name:     "wrong-partition",
		create:   func(t *testing.T) acl.Authorizer { return newServiceACL(t, []ServiceID{testBar}, nil) },
		canRead:  false,
		canWrite: false,
	}

	readAllowedTestCase := testACL{
		name:     "read-only",
		create:   func(t *testing.T) acl.Authorizer { return newServiceACL(t, []ServiceID{testFoo}, nil) },
		canRead:  true,
		canWrite: false,
	}

	writeNoLinkTestCase := testACL{
		name:     "write-without-links-allowed",
		create:   func(t *testing.T) acl.Authorizer { return newServiceACL(t, nil, []ServiceID{testFoo}) },
		canRead:  true,
		canWrite: true,
	}
	writeWithLinksDeniedTestCase := testACL{
		name:     "write-with-links-denied",
		create:   func(t *testing.T) acl.Authorizer { return newServiceACL(t, nil, []ServiceID{testFoo, otherFoo}) },
		canRead:  true,
		canWrite: false,
	}

	writeWithLinksAllowedTestCase := testACL{
		name:     "write-with-links-allowed",
		create:   func(t *testing.T) acl.Authorizer { return newServiceACL(t, nil, []ServiceID{testFoo, otherBar}) },
		canRead:  true,
		canWrite: true,
	}

	writeWithLinksImpliedServiceDeniedTestCase := testACL{
		name:     "write-with-links-svc-implied-denied",
		create:   func(t *testing.T) acl.Authorizer { return newServiceACL(t, nil, []ServiceID{testFoo, otherBar}) },
		canRead:  true,
		canWrite: false,
	}

	writeWithLinksImpliedServiceAllowedTestCase := testACL{
		name:     "write-with-links-svc-implied-allowed",
		create:   func(t *testing.T) acl.Authorizer { return newServiceACL(t, nil, []ServiceID{testFoo, testBar}) },
		canRead:  true,
		canWrite: true,
	}

	type tcase struct {
		entry          discoveryChainConfigEntry
		expectServices []ServiceID
		expectACLs     []testACL
	}

	cases := map[string]tcase{
		"resolver no links": {
			entry: &ServiceResolverConfigEntry{
				Kind:           ServiceResolver,
				Name:           "test",
				EnterpriseMeta: fooMeta,
			},
			expectACLs: []testACL{
				defaultDenyTestCase,
				wrongPartitionReadDeniedTestCase,
				readAllowedTestCase,
				writeNoLinkTestCase,
			},
		},
		"resolver with redirect links": {
			entry: &ServiceResolverConfigEntry{
				Kind:           ServiceResolver,
				Name:           "test",
				EnterpriseMeta: fooMeta,
				Redirect: &ServiceResolverRedirect{
					Service:   "other",
					Partition: "bar",
				},
			},
			expectServices: []ServiceID{otherBar},
			expectACLs: []testACL{
				defaultDenyTestCase,
				wrongPartitionReadDeniedTestCase,
				readAllowedTestCase,
				writeWithLinksDeniedTestCase,
				writeWithLinksAllowedTestCase,
			},
		},
		"resolver with failover links": {
			entry: &ServiceResolverConfigEntry{
				Kind:           ServiceResolver,
				Name:           "test",
				EnterpriseMeta: fooMeta,
				Failover: map[string]ServiceResolverFailover{
					"*": {
						Service:   "other",
						Partition: "bar",
					},
				},
			},
			expectServices: []ServiceID{otherBar},
			expectACLs: []testACL{
				defaultDenyTestCase,
				wrongPartitionReadDeniedTestCase,
				readAllowedTestCase,
				writeWithLinksDeniedTestCase,
				writeWithLinksAllowedTestCase,
			},
		},
		"resolver with failover links implied service": {
			entry: &ServiceResolverConfigEntry{
				Kind:           ServiceResolver,
				Name:           "test",
				EnterpriseMeta: fooMeta,
				Failover: map[string]ServiceResolverFailover{
					"*": {
						Partition: "bar",
					},
				},
			},
			expectServices: []ServiceID{testBar},
			expectACLs: []testACL{
				defaultDenyTestCase,
				readAllowedTestCase,
				writeWithLinksImpliedServiceDeniedTestCase,
				writeWithLinksImpliedServiceAllowedTestCase,
			},
		},
		"splitter no links": {
			entry: &ServiceSplitterConfigEntry{
				Kind:           ServiceSplitter,
				Name:           "test",
				EnterpriseMeta: fooMeta,
				Splits: []ServiceSplit{
					{
						Weight: 100.0,
					},
				},
			},
			expectServices: []ServiceID{},
			expectACLs: []testACL{
				defaultDenyTestCase,
				wrongPartitionReadDeniedTestCase,
				readAllowedTestCase,
				writeNoLinkTestCase,
			},
		},
		"splitter with links": {
			entry: &ServiceSplitterConfigEntry{
				Kind:           ServiceSplitter,
				Name:           "test",
				EnterpriseMeta: fooMeta,
				Splits: []ServiceSplit{
					{
						Weight:    100.0,
						Service:   "other",
						Partition: "bar",
					},
				},
			},
			expectServices: []ServiceID{otherBar},
			expectACLs: []testACL{
				defaultDenyTestCase,
				wrongPartitionReadDeniedTestCase,
				readAllowedTestCase,
				writeWithLinksDeniedTestCase,
				writeWithLinksAllowedTestCase,
			},
		},
		"splitter with links implied service": {
			entry: &ServiceSplitterConfigEntry{
				Kind:           ServiceSplitter,
				Name:           "test",
				EnterpriseMeta: fooMeta,
				Splits: []ServiceSplit{
					{
						Weight:    100.0,
						Partition: "bar",
					},
				},
			},
			expectServices: []ServiceID{testBar},
			expectACLs: []testACL{
				defaultDenyTestCase,
				readAllowedTestCase,
				writeWithLinksImpliedServiceDeniedTestCase,
				writeWithLinksImpliedServiceAllowedTestCase,
			},
		},
		"router no links": {
			entry: &ServiceRouterConfigEntry{
				Kind:           ServiceRouter,
				Name:           "test",
				EnterpriseMeta: fooMeta,
			},
			expectServices: []ServiceID{testFoo},
			expectACLs: []testACL{
				defaultDenyTestCase,
				wrongPartitionReadDeniedTestCase,
				readAllowedTestCase,
				writeNoLinkTestCase,
			},
		},
		"router with links": {
			entry: &ServiceRouterConfigEntry{
				Kind:           ServiceRouter,
				Name:           "test",
				EnterpriseMeta: fooMeta,
				Routes: []ServiceRoute{
					{
						Match: &ServiceRouteMatch{HTTP: &ServiceRouteHTTPMatch{
							PathPrefix: "/other",
						}},
						Destination: &ServiceRouteDestination{
							Service:   "other",
							Partition: "bar",
						},
					},
				},
			},
			expectServices: []ServiceID{testFoo, otherBar},
			expectACLs: []testACL{
				defaultDenyTestCase,
				wrongPartitionReadDeniedTestCase,
				readAllowedTestCase,
				writeWithLinksDeniedTestCase,
				writeWithLinksAllowedTestCase,
			},
		},
		"router with links implied service": {
			entry: &ServiceRouterConfigEntry{
				Kind:           ServiceRouter,
				Name:           "test",
				EnterpriseMeta: fooMeta,
				Routes: []ServiceRoute{
					{
						Match: &ServiceRouteMatch{HTTP: &ServiceRouteHTTPMatch{
							PathPrefix: "/other",
						}},
						Destination: &ServiceRouteDestination{
							Partition: "bar",
						},
					},
				},
			},
			expectServices: []ServiceID{testFoo, testBar},
			expectACLs: []testACL{
				defaultDenyTestCase,
				readAllowedTestCase,
				writeWithLinksImpliedServiceDeniedTestCase,
				writeWithLinksImpliedServiceAllowedTestCase,
			},
		},
	}

	for name, tc := range cases {
		tc := tc
		t.Run(name, func(t *testing.T) {
			// sanity check inputs
			require.NoError(t, tc.entry.Normalize())
			require.NoError(t, tc.entry.Validate())

			got := tc.entry.ListRelatedServices()
			require.ElementsMatch(t, tc.expectServices, got)

			for _, a := range tc.expectACLs {
				a := a
				t.Run(a.name, func(t *testing.T) {
					authz := a.create(t)
					require.Equal(t, a.canRead, tc.entry.CanRead(authz))
					require.Equal(t, a.canWrite, tc.entry.CanWrite(authz))
				})
			}
		})
	}
}

func TestValidateWithPartition(t *testing.T) {
	partMeta := EnterpriseMeta{Partition: "fooPart"}
	partDefault := DefaultEnterpriseMetaInDefaultPartition()
	{
		config := ServiceResolverConfigEntry{
			Kind:           ServiceResolver,
			Name:           "test",
			EnterpriseMeta: partMeta,
			Failover: map[string]ServiceResolverFailover{
				"*": {
					Service:   "other",
					Namespace: "bar",
				},
			},
		}

		require.NoError(t, config.Validate())
	}
	{
		config := ServiceResolverConfigEntry{
			Kind:           ServiceResolver,
			Name:           "test",
			EnterpriseMeta: partMeta,
			Failover: map[string]ServiceResolverFailover{
				"*": {
					Service:     "other",
					Namespace:   "bar",
					Datacenters: []string{"dc2"},
				},
			},
		}

		require.Error(t, config.Validate(), "Cross datacenters failover is not allowed for non default partition")
	}
	{
		config := ServiceResolverConfigEntry{
			Kind:           ServiceResolver,
			Name:           "test",
			EnterpriseMeta: partMeta,
			Failover: map[string]ServiceResolverFailover{
				"*": {
					Service:     "other",
					Namespace:   "bar",
					Datacenters: []string{"dc2"},
					Partition:   "baz",
				},
			},
		}

		require.Error(t, config.Validate(), "Cross-datacenter and cross-partition failover is not allowed")
	}
	{
		config := ServiceResolverConfigEntry{
			Kind:           ServiceResolver,
			Name:           "test",
			EnterpriseMeta: partMeta,
			Failover: map[string]ServiceResolverFailover{
				"*": {
					Service:   "other",
					Namespace: "bar",
					Partition: "baz",
				},
			},
		}

		require.NoError(t, config.Validate(), "Cross-partition failover is allowed")
	}
	{
		config := ServiceResolverConfigEntry{
			Kind:           ServiceResolver,
			Name:           "test",
			EnterpriseMeta: partMeta,
			Redirect: &ServiceResolverRedirect{
				Service:   "other",
				Namespace: "bar",
			},
		}
		require.NoError(t, config.Validate())
	}
	{
		config := ServiceResolverConfigEntry{
			Kind:           ServiceResolver,
			Name:           "test",
			EnterpriseMeta: partMeta,
			Redirect: &ServiceResolverRedirect{
				Service:    "other",
				Namespace:  "bar",
				Datacenter: "dc1",
			},
		}
		require.Error(t, config.Validate(), "Redirect is not allowed for non default partition")
	}
	{
		config := ServiceResolverConfigEntry{
			Kind:           ServiceResolver,
			Name:           "test",
			EnterpriseMeta: partMeta,
			Redirect: &ServiceResolverRedirect{
				Service:    "other",
				Namespace:  "bar",
				Partition:  "baz",
				Datacenter: "dc1",
			},
		}
		require.Error(t, config.Validate(), "Cross-datacenter and cross-partition redirect is not allowed")
	}
	{
		config := ServiceResolverConfigEntry{
			Kind:           ServiceResolver,
			Name:           "test",
			EnterpriseMeta: partMeta,
			Redirect: &ServiceResolverRedirect{
				Service:   "other",
				Namespace: "bar",
				Partition: "baz",
			},
		}
		require.NoError(t, config.Validate(), "Cross-partition redirect is allowed")
	}
	{
		config := ServiceResolverConfigEntry{
			Kind:           ServiceResolver,
			Name:           "test",
			EnterpriseMeta: *partDefault,
			Failover: map[string]ServiceResolverFailover{
				"*": {
					Service:   "other",
					Namespace: "bar",
				},
			},
		}

		require.NoError(t, config.Validate())
	}
	{
		config := ServiceResolverConfigEntry{
			Kind:           ServiceResolver,
			Name:           "test",
			EnterpriseMeta: *partDefault,
			Redirect: &ServiceResolverRedirect{
				Service:   "other",
				Namespace: "bar",
			},
		}
		require.NoError(t, config.Validate())
	}
	{
		config := ServiceRouterConfigEntry{
			Kind:           ServiceRouter,
			Name:           "test",
			EnterpriseMeta: *partDefault,
			Routes: []ServiceRoute{
				{
					Match: &ServiceRouteMatch{
						HTTP: &ServiceRouteHTTPMatch{
							PathExact: "/admin",
						},
					},
					Destination: &ServiceRouteDestination{
						Service:   "admin",
						Partition: partMeta.Partition,
					},
				},
			},
		}
		require.NoError(t, config.Validate(), "Cross-partition route is allowed")
	}
	{
		config := ServiceSplitterConfigEntry{
			Kind:           ServiceSplitter,
			Name:           "main",
			EnterpriseMeta: *partDefault,
			Splits: []ServiceSplit{
				{
					Service:   "main",
					Partition: partMeta.Partition,
					Weight:    100,
				},
			},
		}
		require.NoError(t, config.Validate(), "Cross-partition split is allowed")
	}

}
