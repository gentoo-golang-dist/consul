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
			buf.WriteString(fmt.Sprintf("partition %q {namespace %q {service %q { policy = \"read\" }}}\n", s.PartitionOrDefault(), s.NamespaceOrDefault(), s.ID))
		}
		for _, s := range canWrite {
			buf.WriteString(fmt.Sprintf("partition %q {namespace %q {service %q { policy = \"write\" }}}\n", s.PartitionOrDefault(), s.NamespaceOrDefault(), s.ID))
		}

		policy, err := acl.NewPolicyFromSource(buf.String(), nil, nil)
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

	fooMeta := acl.EnterpriseMeta{Namespace: "foo"}
	barMeta := acl.EnterpriseMeta{Namespace: "bar"}
	bazMeta := acl.EnterpriseMeta{Partition: "baz"}
	testFoo := NewServiceID("test", &fooMeta)
	testBar := NewServiceID("test", &barMeta)
	otherFoo := NewServiceID("other", &fooMeta)
	otherBar := NewServiceID("other", &barMeta)
	otherBaz := NewServiceID("other", &bazMeta)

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
		name: "write-with-links-svc-implied-denied",
		create: func(t *testing.T) acl.Authorizer {
			return newServiceACL(t, nil, []ServiceID{testFoo, otherBar, otherBar, otherBaz})
		},
		canRead:  true,
		canWrite: false,
	}

	writeWithLinksImpliedServiceAllowedTestCase := testACL{
		name: "write-with-links-svc-implied-allowed",
		create: func(t *testing.T) acl.Authorizer {
			return newServiceACL(t, nil, []ServiceID{testFoo, testBar, otherBar, otherBaz})
		},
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
		"resolver with failover targets": {
			entry: &ServiceResolverConfigEntry{
				Kind:           ServiceResolver,
				Name:           "test",
				EnterpriseMeta: fooMeta,
				Failover: map[string]ServiceResolverFailover{
					"*": {
						Targets: []ServiceResolverFailoverTarget{
							{Service: "other", Namespace: "bar"},
							{Service: "other", Partition: "baz"},
							{Namespace: "bar"},
							{Peer: "ap1"},
						},
					},
				},
			},
			expectServices: []ServiceID{otherBar, otherBaz, testBar},
			expectACLs: []testACL{
				defaultDenyTestCase,
				wrongNamespaceReadDeniedTestCase,
				readAllowedTestCase,
				writeWithLinksImpliedServiceDeniedTestCase,
				writeWithLinksImpliedServiceAllowedTestCase,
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
					canRead := tc.entry.CanRead(authz)
					if a.canRead {
						require.Nil(t, canRead)
					} else {
						require.Error(t, canRead)
						require.True(t, acl.IsErrPermissionDenied(canRead))
					}
					canWrite := tc.entry.CanWrite(authz)
					if a.canWrite {
						require.Nil(t, canWrite)
					} else {
						require.Error(t, canWrite)
						require.True(t, acl.IsErrPermissionDenied(canWrite))
					}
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

		policy, err := acl.NewPolicyFromSource(buf.String(), nil, nil)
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

	fooMeta := acl.EnterpriseMeta{Partition: "foo"}
	barMeta := acl.EnterpriseMeta{Partition: "bar"}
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
					canRead := tc.entry.CanRead(authz)
					if a.canRead {
						require.Nil(t, canRead)
					} else {
						require.Error(t, canRead)
						require.True(t, acl.IsErrPermissionDenied(canRead))
					}
					canWrite := tc.entry.CanWrite(authz)
					if a.canWrite {
						require.Nil(t, canWrite)
					} else {
						require.Error(t, canWrite)
						require.True(t, acl.IsErrPermissionDenied(canWrite))
					}
				})
			}
		})
	}
}

func TestValidateWithPartition(t *testing.T) {
	partMeta := acl.EnterpriseMeta{Partition: "fooPart"}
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
				Namespace: "bar",
			},
		}
		require.Error(t, config.Validate(), "Redirect.Namespace defined without Redirect.Service")
	}
	{
		config := ServiceResolverConfigEntry{
			Kind:           ServiceResolver,
			Name:           "test",
			EnterpriseMeta: partMeta,
			Redirect: &ServiceResolverRedirect{
				Service:   "other",
				Peer:      "cluster-01",
				Namespace: "ns1",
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
				Peer:      "cluster-01",
				Partition: "ap1",
			},
		}
		require.EqualError(t, config.Validate(), "Redirect.Partition cannot be set with Redirect.Peer")
	}
	{
		config := ServiceResolverConfigEntry{
			Kind:           ServiceResolver,
			Name:           "test",
			EnterpriseMeta: partMeta,
			Redirect: &ServiceResolverRedirect{
				Partition: "ap1",
			},
		}
		require.EqualError(t, config.Validate(), "Redirect.Partition defined without Redirect.Service")
	}
	{
		config := ServiceResolverConfigEntry{
			Kind:           ServiceResolver,
			Name:           "test",
			EnterpriseMeta: partMeta,
			Redirect: &ServiceResolverRedirect{
				Namespace: "ns1",
			},
		}
		require.EqualError(t, config.Validate(), "Redirect.Namespace defined without Redirect.Service")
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
				Namespace: "bar",
			},
		}
		require.Error(t, config.Validate(), "Redirect: Namespace requires Consul Enterprise")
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
			EnterpriseMeta: partMeta,
			Redirect: &ServiceResolverRedirect{
				ServiceSubset: "subset",
				SamenessGroup: "group",
			},
		}
		require.Error(t, config.Validate(), "redirecting to a subset on a sameness group isn't allowed")
	}
	{
		config := ServiceResolverConfigEntry{
			Kind:           ServiceResolver,
			Name:           "test",
			EnterpriseMeta: partMeta,
			Redirect: &ServiceResolverRedirect{
				Partition:     "ap1",
				SamenessGroup: "group",
			},
		}
		require.Error(t, config.Validate(), "sameness group and partition isn't allowed")
	}
	{
		config := ServiceResolverConfigEntry{
			Kind:           ServiceResolver,
			Name:           "test",
			EnterpriseMeta: partMeta,
			Redirect: &ServiceResolverRedirect{
				Datacenter:    "dc2",
				SamenessGroup: "group",
			},
		}
		require.Error(t, config.Validate(), "sameness group and datacenter isn't allowed")
	}
	{
		config := ServiceResolverConfigEntry{
			Kind:           ServiceResolver,
			Name:           "test",
			EnterpriseMeta: partMeta,
			Redirect: &ServiceResolverRedirect{
				Service:       "another-service",
				Namespace:     "ns1",
				SamenessGroup: "group",
			},
		}
		require.NoError(t, config.Validate())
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

		require.NoError(t, config.Validate(), "Failover to another namespace is allowed")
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
		config := ServiceResolverConfigEntry{
			Kind: ServiceResolver,
			Name: "test",
			Failover: map[string]ServiceResolverFailover{
				"*": {
					Targets: []ServiceResolverFailoverTarget{
						{Partition: "ap1", Namespace: "ns1"},
					},
				},
			},
		}
		require.NoError(t, config.Validate(), "Cross-partition and namespace failovers are allowed")
	}
	{
		config := ServiceResolverConfigEntry{
			Kind: ServiceResolver,
			Name: "test",
			Failover: map[string]ServiceResolverFailover{
				"*": {Namespace: "ns1"},
			},
		}
		require.NoError(t, config.Validate(), "Cross namespace failover is allowed")
	}
	{
		config := ServiceResolverConfigEntry{
			Kind: ServiceResolver,
			Name: "test",
			Failover: map[string]ServiceResolverFailover{
				"*": {
					Targets: []ServiceResolverFailoverTarget{{Partition: "ap1", Datacenter: "dc2"}},
				},
			},
		}
		require.Error(t, config.Validate(), "Partition is not allowed with Datacenter")
	}
	{
		config := &ServiceResolverConfigEntry{
			Kind: ServiceResolver,
			Name: "test",
			Failover: map[string]ServiceResolverFailover{
				"*": {
					Service: "test",
					Policy:  &ServiceResolverFailoverPolicy{Mode: "fake"},
				},
			},
		}
		require.EqualError(t, config.Validate(), `Bad Failover["*"]: Failover-policy mode must be one of '', 'sequential', or 'order-by-locality'`)
	}
	for _, mode := range []string{"order-by-locality", "sequential", ""} {
		config := &ServiceResolverConfigEntry{
			Kind: ServiceResolver,
			Name: "test",
			Failover: map[string]ServiceResolverFailover{
				"*": {
					Service: "test",
					Policy:  &ServiceResolverFailoverPolicy{Mode: mode},
				},
			},
		}
		require.NoError(t, config.Validate())
	}
	{
		config := &ServiceResolverConfigEntry{
			Kind:                 ServiceResolver,
			Name:                 "test",
			PrioritizeByLocality: &ServiceResolverPrioritizeByLocality{Mode: "bad"},
		}
		require.EqualError(t, config.Validate(), `Prioritize-by-locality mode must be one of '', 'none', or 'failover'`)
	}
	{
		config := ServiceResolverConfigEntry{
			Kind: ServiceResolver,
			Name: "test",
			Failover: map[string]ServiceResolverFailover{
				"*": {
					Targets: []ServiceResolverFailoverTarget{{Partition: "ap1", Datacenter: "dc2"}},
				},
			},
		}
		require.Error(t, config.Validate(), "Partition is not allowed with Peer")
	}
	{
		config := ServiceResolverConfigEntry{
			Kind: ServiceResolver,
			Name: "test",
			Failover: map[string]ServiceResolverFailover{
				"*": {
					SamenessGroup: "group",
					Namespace:     "ns1",
					Service:       "another-service",
				},
			},
		}
		require.NoError(t, config.Validate())
	}
	{
		config := ServiceResolverConfigEntry{
			Kind: ServiceResolver,
			Name: "test",
			Failover: map[string]ServiceResolverFailover{
				"*": {
					SamenessGroup: "group",
					ServiceSubset: "subset",
				},
			},
		}
		require.Error(t, config.Validate(), "sameness isn't allowed with service subsets")
	}
	{
		config := ServiceResolverConfigEntry{
			Kind: ServiceResolver,
			Name: "test",
			Failover: map[string]ServiceResolverFailover{
				"*": {
					SamenessGroup: "group",
					Targets: []ServiceResolverFailoverTarget{
						{Service: "another-service"},
					},
				},
			},
		}
		require.Error(t, config.Validate(), "sameness isn't allowed with targets")
	}
	{
		config := ServiceResolverConfigEntry{
			Kind: ServiceResolver,
			Name: "test",
			Failover: map[string]ServiceResolverFailover{
				"*": {
					SamenessGroup: "group",
					Datacenters:   []string{"dc1", "dc2"},
				},
			},
		}
		require.Error(t, config.Validate(), "sameness isn't allowed with datacenters")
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
