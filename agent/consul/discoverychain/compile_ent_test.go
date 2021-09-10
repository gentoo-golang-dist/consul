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
				EvaluateInPartition:   "default",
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
				tc.expect.Partition = "default"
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
		StartNode: "resolver:main.foo.default.dc1",
		Nodes: map[string]*structs.DiscoveryGraphNode{
			"resolver:main.foo.default.dc1": {
				Type: structs.DiscoveryGraphNodeTypeResolver,
				Name: "main.foo.default.dc1",
				Resolver: &structs.DiscoveryResolver{
					Default:        true,
					ConnectTimeout: 5 * time.Second,
					Target:         "main.foo.default.dc1",
				},
			},
		},
		Targets: map[string]*structs.DiscoveryTarget{
			"main.foo.default.dc1": newTarget("main", "", "foo", "default", "dc1", nil),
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
			"router:main.foo": {
				Type: structs.DiscoveryGraphNodeTypeRouter,
				Name: "main.foo",
				Routes: []*structs.DiscoveryRoute{
					{
						Definition: &router.Routes[0],
						NextNode:   "resolver:other.foo.default.dc1",
					},
					{
						Definition: &router.Routes[1],
						NextNode:   "resolver:other.bar.default.dc1",
					},
					// the compilation process adds a default router and we want
					// to ensure here that the ns of the router itself is used for
					// that route
					{
						Definition: newDefaultServiceRoute("main", "foo"),
						NextNode:   "resolver:main.foo.default.dc1",
					},
				},
			},
			"resolver:main.foo.default.dc1": {
				Type: structs.DiscoveryGraphNodeTypeResolver,
				Name: "main.foo.default.dc1",
				Resolver: &structs.DiscoveryResolver{
					Default:        true,
					ConnectTimeout: 5 * time.Second,
					Target:         "main.foo.default.dc1",
				},
			},
			"resolver:other.foo.default.dc1": {
				Type: structs.DiscoveryGraphNodeTypeResolver,
				Name: "other.foo.default.dc1",
				Resolver: &structs.DiscoveryResolver{
					Default:        true,
					ConnectTimeout: 5 * time.Second,
					Target:         "other.foo.default.dc1",
				},
			},
			"resolver:other.bar.default.dc1": {
				Type: structs.DiscoveryGraphNodeTypeResolver,
				Name: "other.bar.default.dc1",
				Resolver: &structs.DiscoveryResolver{
					Default:        true,
					ConnectTimeout: 5 * time.Second,
					Target:         "other.bar.default.dc1",
				},
			},
		},
		Targets: map[string]*structs.DiscoveryTarget{
			"main.foo.default.dc1":  newTarget("main", "", "foo", "default", "dc1", nil),
			"other.foo.default.dc1": newTarget("other", "", "foo", "default", "dc1", nil),
			"other.bar.default.dc1": newTarget("other", "", "bar", "default", "dc1", nil),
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
			"splitter:main.foo": {
				Type: structs.DiscoveryGraphNodeTypeSplitter,
				Name: "main.foo",
				Splits: []*structs.DiscoverySplit{
					{
						Definition: &structs.ServiceSplit{
							Weight: 50.0,
						},
						Weight:   50.0,
						NextNode: "resolver:main.foo.default.dc1",
					},
					{
						Definition: &structs.ServiceSplit{
							Weight:  25.0,
							Service: "other",
						},
						Weight:   25.0,
						NextNode: "resolver:other.foo.default.dc1",
					},
					{
						Definition: &structs.ServiceSplit{
							Weight:    25.0,
							Service:   "other",
							Namespace: "bar",
						},
						Weight:   25.0,
						NextNode: "resolver:other.bar.default.dc1",
					},
				},
			},
			"resolver:main.foo.default.dc1": {
				Type: structs.DiscoveryGraphNodeTypeResolver,
				Name: "main.foo.default.dc1",
				Resolver: &structs.DiscoveryResolver{
					Default:        true,
					ConnectTimeout: 5 * time.Second,
					Target:         "main.foo.default.dc1",
				},
			},
			"resolver:other.foo.default.dc1": {
				Type: structs.DiscoveryGraphNodeTypeResolver,
				Name: "other.foo.default.dc1",
				Resolver: &structs.DiscoveryResolver{
					Default:        true,
					ConnectTimeout: 5 * time.Second,
					Target:         "other.foo.default.dc1",
				},
			},
			"resolver:other.bar.default.dc1": {
				Type: structs.DiscoveryGraphNodeTypeResolver,
				Name: "other.bar.default.dc1",
				Resolver: &structs.DiscoveryResolver{
					Default:        true,
					ConnectTimeout: 5 * time.Second,
					Target:         "other.bar.default.dc1",
				},
			},
		},
		Targets: map[string]*structs.DiscoveryTarget{
			"main.foo.default.dc1":  newTarget("main", "", "foo", "default", "dc1", nil),
			"other.foo.default.dc1": newTarget("other", "", "foo", "default", "dc1", nil),
			"other.bar.default.dc1": newTarget("other", "", "bar", "default", "dc1", nil),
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
				"*": {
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
		StartNode: "resolver:other.bar.default.dc1",
		Nodes: map[string]*structs.DiscoveryGraphNode{
			"resolver:other.bar.default.dc1": {
				Type: structs.DiscoveryGraphNodeTypeResolver,
				Name: "other.bar.default.dc1",
				Resolver: &structs.DiscoveryResolver{
					ConnectTimeout: 5 * time.Second,
					Target:         "other.bar.default.dc1",
					Failover: &structs.DiscoveryFailover{
						Targets: []string{"backup.baz.default.dc1"},
					},
				},
			},
		},
		Targets: map[string]*structs.DiscoveryTarget{
			"other.bar.default.dc1":  newTarget("other", "", "bar", "default", "dc1", nil),
			"backup.baz.default.dc1": newTarget("backup", "", "baz", "default", "dc1", nil),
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
				"*": {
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

	nsFoo := &structs.EnterpriseMeta{Namespace: "foo"}
	nsBar := &structs.EnterpriseMeta{Namespace: "bar"}

	router := entries.GetRouter(structs.NewServiceID("main", nsFoo))
	splitterFooMain := entries.GetSplitter(structs.NewServiceID("main", nsFoo))
	splitterFooOther := entries.GetSplitter(structs.NewServiceID("other", nsFoo))
	splitterBarOther := entries.GetSplitter(structs.NewServiceID("other", nsBar))

	expect := &structs.CompiledDiscoveryChain{
		Protocol:  "http",
		StartNode: "router:main.foo",
		Nodes: map[string]*structs.DiscoveryGraphNode{
			"resolver:other.baz.default.dc1": {
				Type: structs.DiscoveryGraphNodeTypeResolver,
				Name: "other.baz.default.dc1",
				Resolver: &structs.DiscoveryResolver{
					Default:        true,
					ConnectTimeout: 5 * time.Second,
					Target:         "other.baz.default.dc1",
				},
			},
			"resolver:other.foo.default.dc1": {
				Type: structs.DiscoveryGraphNodeTypeResolver,
				Name: "other.foo.default.dc1",
				Resolver: &structs.DiscoveryResolver{
					ConnectTimeout: 5 * time.Second,
					Target:         "other.foo.default.dc1",
					Failover: &structs.DiscoveryFailover{
						Targets: []string{"tertiary.bar.default.dc1"},
					},
				},
			},
			"resolver:tertiary.bar.default.dc1": {
				Type: structs.DiscoveryGraphNodeTypeResolver,
				Name: "tertiary.bar.default.dc1",
				Resolver: &structs.DiscoveryResolver{
					Default:        true,
					ConnectTimeout: 5 * time.Second,
					Target:         "tertiary.bar.default.dc1",
				},
			},
			"router:main.foo": {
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
			"splitter:main.foo": {
				Type: structs.DiscoveryGraphNodeTypeSplitter,
				Name: "main.foo",
				Splits: []*structs.DiscoverySplit{
					{
						Definition: &splitterFooMain.Splits[0],
						Weight:     50.0,
						// Note that this is other.foo not main.foo because main.foo
						// resolver is a redirect to other.foo! This actually came from the
						// 50% split to main.foo in main.foo splitter just also respects the
						// redirect.
						NextNode: "resolver:other.foo.default.dc1",
					},
					// foo/main [1] -> foo/other which splits into:
					{
						Definition: &splitterFooOther.Splits[0],
						Weight:     12.5,
						NextNode:   "resolver:other.foo.default.dc1",
					},
					{
						Definition: &splitterFooOther.Splits[1],
						Weight:     6.25,
						NextNode:   "resolver:tertiary.bar.default.dc1",
					},
					// foo/other [2] -> bar/other which splits into:
					{
						Definition: &splitterBarOther.Splits[0],
						Weight:     3.13,
						NextNode:   "resolver:other.baz.default.dc1",
					},
					{
						Definition: &splitterBarOther.Splits[1],
						Weight:     1.56,
						NextNode:   "resolver:tertiary.bar.default.dc1",
					},
					{
						Definition: &splitterBarOther.Splits[2],
						Weight:     1.56,
						NextNode:   "resolver:other.baz.default.dc1",
					},
					// back up to foo/main [2] -> bar/other which splits into:
					{
						Definition: &splitterBarOther.Splits[0],
						Weight:     12.5,
						NextNode:   "resolver:other.baz.default.dc1",
					},
					{
						Definition: &splitterBarOther.Splits[1],
						Weight:     6.25,
						NextNode:   "resolver:tertiary.bar.default.dc1",
					},
					{
						Definition: &splitterBarOther.Splits[2],
						Weight:     6.25,
						NextNode:   "resolver:other.baz.default.dc1",
					},
				},
			},
			"splitter:other.bar": {
				Type: structs.DiscoveryGraphNodeTypeSplitter,
				Name: "other.bar",
				Splits: []*structs.DiscoverySplit{
					{
						Definition: &splitterBarOther.Splits[0],
						Weight:     50.0,
						NextNode:   "resolver:other.baz.default.dc1",
					},
					{
						Definition: &splitterBarOther.Splits[1],
						Weight:     25.0,
						NextNode:   "resolver:tertiary.bar.default.dc1",
					},
					{
						Definition: &splitterBarOther.Splits[2],
						Weight:     25.0,
						NextNode:   "resolver:other.baz.default.dc1",
					},
				},
			},
			"splitter:other.foo": {
				Type: structs.DiscoveryGraphNodeTypeSplitter,
				Name: "other.foo",
				Splits: []*structs.DiscoverySplit{
					{
						Definition: &splitterFooOther.Splits[0],
						Weight:     50.0,
						NextNode:   "resolver:other.foo.default.dc1",
					},
					{
						Definition: &splitterFooOther.Splits[1],
						Weight:     25.0,
						NextNode:   "resolver:tertiary.bar.default.dc1",
					},
					// foo/other [2] -> bar/other which splits into:
					{
						Definition: &splitterBarOther.Splits[0],
						Weight:     12.5,
						NextNode:   "resolver:other.baz.default.dc1",
					},
					{
						Definition: &splitterBarOther.Splits[1],
						Weight:     6.25,
						NextNode:   "resolver:tertiary.bar.default.dc1",
					},
					{
						Definition: &splitterBarOther.Splits[2],
						Weight:     6.25,
						NextNode:   "resolver:other.baz.default.dc1",
					},
				},
			},
		},
		Targets: map[string]*structs.DiscoveryTarget{
			"other.baz.default.dc1":    newTarget("other", "", "baz", "default", "dc1", nil),
			"other.foo.default.dc1":    newTarget("other", "", "foo", "default", "dc1", nil),
			"tertiary.bar.default.dc1": newTarget("tertiary", "", "bar", "default", "dc1", nil),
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
