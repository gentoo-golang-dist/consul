// +build consulent

package discoverychain

import (
	"testing"
	"time"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/stretchr/testify/require"
)

func TestCompile_Enterprise(t *testing.T) {
	t.Parallel()

	cases := map[string]compileTestCase{
		"default":              testcase_DefaultNamespacedChain(),
		"route namespacing":    testcase_RouteNamespacing(),
		"split namespacing":    testcase_SplitNamespacing(),
		"resolver namespacing": testcase_ResolverNamespacing(),
		"namespace switching":  testcase_NamespaceSwitching(),
	}

	for name, tc := range cases {
		tc := tc
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// sanity check entries are normalized and valid
			for _, entry := range tc.entries.Routers {
				require.NoError(t, entry.Normalize())
				require.NoError(t, entry.Validate())
			}
			for _, entry := range tc.entries.Splitters {
				require.NoError(t, entry.Normalize())
				require.NoError(t, entry.Validate())
			}
			for _, entry := range tc.entries.Resolvers {
				require.NoError(t, entry.Normalize())
				require.NoError(t, entry.Validate())
			}

			req := CompileRequest{
				ServiceName:           "main",
				EvaluateInNamespace:   "foo",
				EvaluateInDatacenter:  "dc1",
				EvaluateInTrustDomain: "trustdomain.consul",
				UseInDatacenter:       "dc1",
				Entries:               tc.entries,
			}
			if tc.setup != nil {
				tc.setup(&req)
			}

			res, err := Compile(req)
			if tc.expectErr != "" {
				require.Error(t, err)
				require.Contains(t, err.Error(), tc.expectErr)
				_, ok := err.(*structs.ConfigEntryGraphError)
				if tc.expectGraphErr {
					require.True(t, ok, "%T is not a *ConfigEntryGraphError", err)
				} else {
					require.False(t, ok, "did not expect a *ConfigEntryGraphError here: %v", err)
				}
			} else {
				require.NoError(t, err)

				// Avoid requiring unnecessary test boilerplate and inject these
				// ourselves.
				tc.expect.ServiceName = "main"
				tc.expect.Namespace = "foo"
				tc.expect.Datacenter = "dc1"

				if tc.expectCustom {
					require.NotEmpty(t, res.CustomizationHash)
					res.CustomizationHash = ""
				} else {
					require.Empty(t, res.CustomizationHash)
				}

				require.Equal(t, tc.expect, res)
				require.Equal(t, tc.expectIsDefault, res.IsDefault())
			}
		})
	}
}

func testcase_DefaultNamespacedChain() compileTestCase {
	entries := newEntries()

	expect := &structs.CompiledDiscoveryChain{
		Protocol:  "tcp",
		StartNode: "resolver:main.foo.dc1",
		Nodes: map[string]*structs.DiscoveryGraphNode{
			"resolver:main.foo.dc1": &structs.DiscoveryGraphNode{
				Type: structs.DiscoveryGraphNodeTypeResolver,
				Name: "main.foo.dc1",
				Resolver: &structs.DiscoveryResolver{
					Default:        true,
					ConnectTimeout: 5 * time.Second,
					Target:         "main.foo.dc1",
				},
			},
		},
		Targets: map[string]*structs.DiscoveryTarget{
			"main.foo.dc1": newTarget("main", "", "foo", "dc1", nil),
		},
	}
	return compileTestCase{entries: entries, expect: expect, expectIsDefault: true}
}

func testcase_RouteNamespacing() compileTestCase {
	entries := newEntries()
	setServiceProtocol_Enterprise(entries, "main", "foo", "http")
	setServiceProtocol_Enterprise(entries, "other", "foo", "http")
	setServiceProtocol_Enterprise(entries, "other", "bar", "http")
	// these are just a little extra assurance that the route resolution process will not select
	// the entries from the default ns.
	setServiceProtocol_Enterprise(entries, "main", "default", "tcp")
	setServiceProtocol_Enterprise(entries, "other", "default", "tcp")

	entries.AddRouters(
		&structs.ServiceRouterConfigEntry{
			Kind:           "service-router",
			Name:           "main",
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
			Routes: []structs.ServiceRoute{
				// we don't set the ns here and it should be defaulted to the ns of the router
				// which in this case is foo
				newSimpleRoute("other"),
				newSimpleRoute("other", func(rt *structs.ServiceRoute) {
					rt.Destination.Namespace = "bar"
				}),
			},
		},
	)

	router := entries.GetRouter(structs.NewServiceID("main", &structs.EnterpriseMeta{Namespace: "foo"}))

	expect := &structs.CompiledDiscoveryChain{
		Protocol:  "http",
		StartNode: "router:main.foo",
		Nodes: map[string]*structs.DiscoveryGraphNode{
			"router:main.foo": &structs.DiscoveryGraphNode{
				Type: structs.DiscoveryGraphNodeTypeRouter,
				Name: "main.foo",
				Routes: []*structs.DiscoveryRoute{
					{
						Definition: &router.Routes[0],
						NextNode:   "resolver:other.foo.dc1",
					},
					{
						Definition: &router.Routes[1],
						NextNode:   "resolver:other.bar.dc1",
					},
					// the compilation process adds a default router and we want
					// to ensure here that the ns of the router itself is used for
					// that route
					{
						Definition: newDefaultServiceRoute("main", "foo"),
						NextNode:   "resolver:main.foo.dc1",
					},
				},
			},
			"resolver:main.foo.dc1": &structs.DiscoveryGraphNode{
				Type: structs.DiscoveryGraphNodeTypeResolver,
				Name: "main.foo.dc1",
				Resolver: &structs.DiscoveryResolver{
					Default:        true,
					ConnectTimeout: 5 * time.Second,
					Target:         "main.foo.dc1",
				},
			},
			"resolver:other.foo.dc1": &structs.DiscoveryGraphNode{
				Type: structs.DiscoveryGraphNodeTypeResolver,
				Name: "other.foo.dc1",
				Resolver: &structs.DiscoveryResolver{
					Default:        true,
					ConnectTimeout: 5 * time.Second,
					Target:         "other.foo.dc1",
				},
			},
			"resolver:other.bar.dc1": &structs.DiscoveryGraphNode{
				Type: structs.DiscoveryGraphNodeTypeResolver,
				Name: "other.bar.dc1",
				Resolver: &structs.DiscoveryResolver{
					Default:        true,
					ConnectTimeout: 5 * time.Second,
					Target:         "other.bar.dc1",
				},
			},
		},
		Targets: map[string]*structs.DiscoveryTarget{
			"main.foo.dc1":  newTarget("main", "", "foo", "dc1", nil),
			"other.foo.dc1": newTarget("other", "", "foo", "dc1", nil),
			"other.bar.dc1": newTarget("other", "", "bar", "dc1", nil),
		},
	}

	return compileTestCase{entries: entries, expect: expect}
}

func testcase_SplitNamespacing() compileTestCase {
	entries := newEntries()
	setServiceProtocol_Enterprise(entries, "main", "foo", "http")
	setServiceProtocol_Enterprise(entries, "other", "foo", "http")
	setServiceProtocol_Enterprise(entries, "other", "bar", "http")
	// these are just a little extra assurance that the route resolution process will not select
	// the entries from the default ns.
	setServiceProtocol_Enterprise(entries, "main", "default", "tcp")
	setServiceProtocol_Enterprise(entries, "other", "default", "tcp")

	entries.AddSplitters(
		&structs.ServiceSplitterConfigEntry{
			Kind:           "service-splitter",
			Name:           "main",
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
			Splits: []structs.ServiceSplit{
				{
					// no name or namespace - should default to main.foo
					Weight: 50.0,
				},
				{
					// should still default the ns to foo
					Weight:  25.0,
					Service: "other",
				},
				{
					// override the ns
					Weight:    25.0,
					Service:   "other",
					Namespace: "bar",
				},
			},
		},
	)

	expect := &structs.CompiledDiscoveryChain{
		Protocol:  "http",
		StartNode: "splitter:main.foo",
		Nodes: map[string]*structs.DiscoveryGraphNode{
			"splitter:main.foo": &structs.DiscoveryGraphNode{
				Type: structs.DiscoveryGraphNodeTypeSplitter,
				Name: "main.foo",
				Splits: []*structs.DiscoverySplit{
					{
						Weight:   50.0,
						NextNode: "resolver:main.foo.dc1",
					},
					{
						Weight:   25.0,
						NextNode: "resolver:other.foo.dc1",
					},
					{
						Weight:   25.0,
						NextNode: "resolver:other.bar.dc1",
					},
				},
			},
			"resolver:main.foo.dc1": &structs.DiscoveryGraphNode{
				Type: structs.DiscoveryGraphNodeTypeResolver,
				Name: "main.foo.dc1",
				Resolver: &structs.DiscoveryResolver{
					Default:        true,
					ConnectTimeout: 5 * time.Second,
					Target:         "main.foo.dc1",
				},
			},
			"resolver:other.foo.dc1": &structs.DiscoveryGraphNode{
				Type: structs.DiscoveryGraphNodeTypeResolver,
				Name: "other.foo.dc1",
				Resolver: &structs.DiscoveryResolver{
					Default:        true,
					ConnectTimeout: 5 * time.Second,
					Target:         "other.foo.dc1",
				},
			},
			"resolver:other.bar.dc1": &structs.DiscoveryGraphNode{
				Type: structs.DiscoveryGraphNodeTypeResolver,
				Name: "other.bar.dc1",
				Resolver: &structs.DiscoveryResolver{
					Default:        true,
					ConnectTimeout: 5 * time.Second,
					Target:         "other.bar.dc1",
				},
			},
		},
		Targets: map[string]*structs.DiscoveryTarget{
			"main.foo.dc1":  newTarget("main", "", "foo", "dc1", nil),
			"other.foo.dc1": newTarget("other", "", "foo", "dc1", nil),
			"other.bar.dc1": newTarget("other", "", "bar", "dc1", nil),
		},
	}

	return compileTestCase{entries: entries, expect: expect}
}

func testcase_ResolverNamespacing() compileTestCase {
	entries := newEntries()
	setServiceProtocol_Enterprise(entries, "main", "foo", "http")
	setServiceProtocol_Enterprise(entries, "other", "foo", "http")
	setServiceProtocol_Enterprise(entries, "other", "bar", "http")
	setServiceProtocol_Enterprise(entries, "other", "baz", "http")
	setServiceProtocol_Enterprise(entries, "backup", "bar", "http")
	setServiceProtocol_Enterprise(entries, "backup", "baz", "http")
	// these are just a little extra assurance that the route resolution process will not select
	// the entries from the default ns.
	setServiceProtocol_Enterprise(entries, "main", "default", "tcp")
	setServiceProtocol_Enterprise(entries, "other", "default", "tcp")
	setServiceProtocol_Enterprise(entries, "backup", "default", "tcp")

	entries.AddResolvers(
		&structs.ServiceResolverConfigEntry{
			Kind: "service-resolver",
			Name: "main",
			// should default to redir to other.foo
			Redirect: &structs.ServiceResolverRedirect{
				// redir to implied ns of foo
				Service: "other",
			},
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
		},
		&structs.ServiceResolverConfigEntry{
			Kind:           "service-resolver",
			Name:           "other",
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
			Redirect: &structs.ServiceResolverRedirect{
				// redir to explicit ns
				Service:   "other",
				Namespace: "bar",
			},
		},
		&structs.ServiceResolverConfigEntry{
			Kind:           "service-resolver",
			Name:           "other",
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "bar"},
			Failover: map[string]structs.ServiceResolverFailover{
				"*": structs.ServiceResolverFailover{
					Service:   "backup",
					Namespace: "baz",
					// should default the ns to "bar"
				},
			},
		},
	)

	expect := &structs.CompiledDiscoveryChain{
		Protocol: "http",
		// the compilation will optimize out the first two resolvers
		// main.foo -> other.foo and other.foo -> other.bar
		StartNode: "resolver:other.bar.dc1",
		Nodes: map[string]*structs.DiscoveryGraphNode{
			"resolver:other.bar.dc1": &structs.DiscoveryGraphNode{
				Type: structs.DiscoveryGraphNodeTypeResolver,
				Name: "other.bar.dc1",
				Resolver: &structs.DiscoveryResolver{
					ConnectTimeout: 5 * time.Second,
					Target:         "other.bar.dc1",
					Failover: &structs.DiscoveryFailover{
						Targets: []string{"backup.baz.dc1"},
					},
				},
			},
		},
		Targets: map[string]*structs.DiscoveryTarget{
			"other.bar.dc1":  newTarget("other", "", "bar", "dc1", nil),
			"backup.baz.dc1": newTarget("backup", "", "baz", "dc1", nil),
		},
	}

	return compileTestCase{entries: entries, expect: expect}
}

func testcase_NamespaceSwitching() compileTestCase {
	entries := newEntries()
	setServiceProtocol_Enterprise(entries, "main", "foo", "http")
	setServiceProtocol_Enterprise(entries, "other", "foo", "http")
	setServiceProtocol_Enterprise(entries, "tertiary", "foo", "http")
	setServiceProtocol_Enterprise(entries, "other", "bar", "http")
	setServiceProtocol_Enterprise(entries, "other", "baz", "http")
	setServiceProtocol_Enterprise(entries, "tertiary", "bar", "http")
	// these are just a little extra assurance that the resolution process will not select
	// the entries from the default ns.
	setServiceProtocol_Enterprise(entries, "main", "default", "tcp")
	setServiceProtocol_Enterprise(entries, "other", "default", "tcp")
	setServiceProtocol_Enterprise(entries, "tertiary", "default", "tcp")

	// only a single router will ever be used for the request
	entries.AddRouters(
		&structs.ServiceRouterConfigEntry{
			Kind:           "service-router",
			Name:           "main",
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
			Routes: []structs.ServiceRoute{
				// we don't set the ns here and it should be defaulted to the ns of the router
				// which in this case is foo
				newSimpleRoute("other"),
				newSimpleRoute("other", func(rt *structs.ServiceRoute) {
					rt.Destination.Namespace = "bar"
				}),
			},
		},
	)

	entries.AddSplitters(
		&structs.ServiceSplitterConfigEntry{
			Kind:           "service-splitter",
			Name:           "main",
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
			Splits: []structs.ServiceSplit{
				{
					Weight: 50.0,
					// Service: "main" is implied
					// Namespace: "foo" is implied
				},
				{
					Weight:  25.0,
					Service: "other",
					// Namespace: "foo" is implied
				},
				{
					Weight:    25.0,
					Service:   "other",
					Namespace: "bar",
				},
			},
		},
		&structs.ServiceSplitterConfigEntry{
			Kind:           "service-splitter",
			Name:           "other",
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
			Splits: []structs.ServiceSplit{
				{
					Weight: 50.0,
					// Service: "other" is implied
					// Namespace: "foo" is implied
				},
				{
					Weight:  25.0,
					Service: "tertiary",
					// Namespace: "foo" is implied
				},
				{
					Weight:    25.0,
					Service:   "other",
					Namespace: "bar",
				},
			},
		},
		&structs.ServiceSplitterConfigEntry{
			Kind:           "service-splitter",
			Name:           "other",
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "bar"},
			Splits: []structs.ServiceSplit{
				{
					Weight: 50.0,
					// Service: "other" is implied
					// Namespace: "bar" is implied
				},
				{
					Weight:  25.0,
					Service: "tertiary",
					// Namespace: "bar" is implied
				},
				{
					Weight:    25.0,
					Service:   "other",
					Namespace: "baz",
				},
			},
		},
	)

	entries.AddResolvers(
		&structs.ServiceResolverConfigEntry{
			Kind:           "service-resolver",
			Name:           "main",
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
			Redirect: &structs.ServiceResolverRedirect{
				Service: "other",
			},
		},
		&structs.ServiceResolverConfigEntry{
			Kind:           "service-resolver",
			Name:           "other",
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
			Failover: map[string]structs.ServiceResolverFailover{
				"*": structs.ServiceResolverFailover{
					Service: "tertiary",
				},
			},
		},
		&structs.ServiceResolverConfigEntry{
			Kind:           "service-resolver",
			Name:           "tertiary",
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
			Redirect: &structs.ServiceResolverRedirect{
				Service:   "tertiary",
				Namespace: "bar",
			},
		},
		&structs.ServiceResolverConfigEntry{
			Kind:           "service-resolver",
			Name:           "other",
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "bar"},
			Redirect: &structs.ServiceResolverRedirect{
				Service:   "other",
				Namespace: "baz",
			},
		},
		&structs.ServiceResolverConfigEntry{
			Kind:           "service-resolver",
			Name:           "tertiary",
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "bar"},
		},
		&structs.ServiceResolverConfigEntry{
			Kind:           "service-resolver",
			Name:           "other",
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "baz"},
		},
	)

	router := entries.GetRouter(structs.NewServiceID("main", &structs.EnterpriseMeta{Namespace: "foo"}))

	expect := &structs.CompiledDiscoveryChain{
		Protocol:  "http",
		StartNode: "router:main.foo",
		Nodes: map[string]*structs.DiscoveryGraphNode{
			"resolver:other.baz.dc1": &structs.DiscoveryGraphNode{
				Type: structs.DiscoveryGraphNodeTypeResolver,
				Name: "other.baz.dc1",
				Resolver: &structs.DiscoveryResolver{
					Default:        true,
					ConnectTimeout: 5 * time.Second,
					Target:         "other.baz.dc1",
				},
			},
			"resolver:other.foo.dc1": &structs.DiscoveryGraphNode{
				Type: structs.DiscoveryGraphNodeTypeResolver,
				Name: "other.foo.dc1",
				Resolver: &structs.DiscoveryResolver{
					ConnectTimeout: 5 * time.Second,
					Target:         "other.foo.dc1",
					Failover: &structs.DiscoveryFailover{
						Targets: []string{"tertiary.bar.dc1"},
					},
				},
			},
			"resolver:tertiary.bar.dc1": &structs.DiscoveryGraphNode{
				Type: structs.DiscoveryGraphNodeTypeResolver,
				Name: "tertiary.bar.dc1",
				Resolver: &structs.DiscoveryResolver{
					Default:        true,
					ConnectTimeout: 5 * time.Second,
					Target:         "tertiary.bar.dc1",
				},
			},
			"router:main.foo": &structs.DiscoveryGraphNode{
				Type: structs.DiscoveryGraphNodeTypeRouter,
				Name: "main.foo",
				Routes: []*structs.DiscoveryRoute{
					{
						Definition: &router.Routes[0],
						NextNode:   "splitter:other.foo",
					},
					{
						Definition: &router.Routes[1],
						NextNode:   "splitter:other.bar",
					},
					// the compilation process adds a default router and we want
					// to ensure here that the ns of the router itself is used for
					// that route
					{
						Definition: newDefaultServiceRoute("main", "foo"),
						NextNode:   "splitter:main.foo",
					},
				},
			},
			"splitter:main.foo": &structs.DiscoveryGraphNode{
				Type: structs.DiscoveryGraphNodeTypeSplitter,
				Name: "main.foo",
				Splits: []*structs.DiscoverySplit{
					&structs.DiscoverySplit{
						Weight:   50.0,
						NextNode: "resolver:other.foo.dc1",
					},
					&structs.DiscoverySplit{
						Weight:   12.5,
						NextNode: "resolver:other.foo.dc1",
					},
					&structs.DiscoverySplit{
						Weight:   6.25,
						NextNode: "resolver:tertiary.bar.dc1",
					},
					&structs.DiscoverySplit{
						Weight:   3.13,
						NextNode: "resolver:other.baz.dc1",
					},
					&structs.DiscoverySplit{
						Weight:   1.56,
						NextNode: "resolver:tertiary.bar.dc1",
					},
					&structs.DiscoverySplit{
						Weight:   1.56,
						NextNode: "resolver:other.baz.dc1",
					},
					&structs.DiscoverySplit{
						Weight:   12.5,
						NextNode: "resolver:other.baz.dc1",
					},
					&structs.DiscoverySplit{
						Weight:   6.25,
						NextNode: "resolver:tertiary.bar.dc1",
					},
					&structs.DiscoverySplit{
						Weight:   6.25,
						NextNode: "resolver:other.baz.dc1",
					},
				},
			},
			"splitter:other.bar": &structs.DiscoveryGraphNode{
				Type: structs.DiscoveryGraphNodeTypeSplitter,
				Name: "other.bar",
				Splits: []*structs.DiscoverySplit{
					&structs.DiscoverySplit{
						Weight:   50.0,
						NextNode: "resolver:other.baz.dc1",
					},
					&structs.DiscoverySplit{
						Weight:   25.0,
						NextNode: "resolver:tertiary.bar.dc1",
					},
					&structs.DiscoverySplit{
						Weight:   25.0,
						NextNode: "resolver:other.baz.dc1",
					},
				},
			},
			"splitter:other.foo": &structs.DiscoveryGraphNode{
				Type: structs.DiscoveryGraphNodeTypeSplitter,
				Name: "other.foo",
				Splits: []*structs.DiscoverySplit{
					&structs.DiscoverySplit{
						Weight:   50.0,
						NextNode: "resolver:other.foo.dc1",
					},
					&structs.DiscoverySplit{
						Weight:   25.0,
						NextNode: "resolver:tertiary.bar.dc1",
					},
					&structs.DiscoverySplit{
						Weight:   12.5,
						NextNode: "resolver:other.baz.dc1",
					},
					&structs.DiscoverySplit{
						Weight:   6.25,
						NextNode: "resolver:tertiary.bar.dc1",
					},
					&structs.DiscoverySplit{
						Weight:   6.25,
						NextNode: "resolver:other.baz.dc1",
					},
				},
			},
		},
		Targets: map[string]*structs.DiscoveryTarget{
			"other.baz.dc1":    newTarget("other", "", "baz", "dc1", nil),
			"other.foo.dc1":    newTarget("other", "", "foo", "dc1", nil),
			"tertiary.bar.dc1": newTarget("tertiary", "", "bar", "dc1", nil),
		},
	}

	return compileTestCase{entries: entries, expect: expect}
}

func setServiceProtocol_Enterprise(entries *structs.DiscoveryChainConfigEntries, name, namespace, protocol string) {
	entries.AddServices(&structs.ServiceConfigEntry{
		Kind:           structs.ServiceDefaults,
		Name:           name,
		Protocol:       protocol,
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: namespace},
	})
}
