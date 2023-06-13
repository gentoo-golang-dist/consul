//go:build consulent
// +build consulent

package discoverychain

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/configentry"
	"github.com/hashicorp/consul/agent/structs"
)

func TestCompile_Enterprise(t *testing.T) {
	t.Parallel()

	cases := map[string]compileTestCase{
		"default":                  testcase_DefaultChainEnterprise(),
		"route":                    testcase_RouteEnterprise(),
		"split":                    testcase_SplitEnterprise(),
		"resolver":                 testcase_ResolverEnterprise(),
		"router-splitter-resolver": testcase_RouterSplitterResolver(),
		"target failover":          testcase_Failover_TargetsEnterprise(),
		"target failover with proxy-defaults policy": testcase_Failover_ProxyDefaultsPolicy_TargetsEnterprise(),
		"redirect to cluster peer":                   testcase_Redirect_ClusterPeerEnterprise(),
		"redirect to sameness group":                 testcase_Redirect_ToSamenessGroup(),
		"failover to sameness group":                 testcase_Failover_ToSamenessGroup(),
		"default sameness group":                     testcase_DefaultSamenessGroup(),

		// locality
		"prioritize-by-locality inherts from proxy-defaults":                    testcase_ProxyDefaultsPrioritizeByLocality(),
		"prioritize-by-locality from service resolver overrides proxy-defaults": testcase_ResolverPrioritizeByLocality(),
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
				EvaluateInPartition:   "zip",
				EvaluateInDatacenter:  "dc1",
				EvaluateInTrustDomain: "trustdomain.consul",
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
				tc.expect.Partition = "zip"
				tc.expect.Datacenter = "dc1"

				if tc.expectCustom {
					require.NotEmpty(t, res.CustomizationHash)
					res.CustomizationHash = ""
				} else {
					require.Empty(t, res.CustomizationHash)
				}

				require.Equal(t, tc.expect, res)
			}
		})
	}
}

func testcase_DefaultChainEnterprise() compileTestCase {
	entries := newEntries()

	expect := &structs.CompiledDiscoveryChain{
		Protocol:  "tcp",
		Default:   true,
		StartNode: "resolver:main.foo.zip.dc1",
		Nodes: map[string]*structs.DiscoveryGraphNode{
			"resolver:main.foo.zip.dc1": {
				Type: structs.DiscoveryGraphNodeTypeResolver,
				Name: "main.foo.zip.dc1",
				Resolver: &structs.DiscoveryResolver{
					Default:        true,
					ConnectTimeout: 5 * time.Second,
					Target:         "main.foo.zip.dc1",
				},
			},
		},
		Targets: map[string]*structs.DiscoveryTarget{
			"main.foo.zip.dc1": newTarget(structs.DiscoveryTargetOpts{
				Service:    "main",
				Namespace:  "foo",
				Partition:  "zip",
				Datacenter: "dc1",
			}, nil),
		},
	}
	return compileTestCase{entries: entries, expect: expect}
}

func testcase_Failover_ProxyDefaultsPolicy_TargetsEnterprise() compileTestCase {
	fooZipMeta := acl.EnterpriseMeta{Namespace: "foo", Partition: "zip"}
	entries := newEntries()

	entries.AddProxyDefaults(&structs.ProxyConfigEntry{
		Kind:           structs.ProxyDefaults,
		Name:           structs.ProxyConfigGlobal,
		EnterpriseMeta: fooZipMeta,
		FailoverPolicy: &structs.ServiceResolverFailoverPolicy{Mode: "order-by-locality"},
	})

	entries.AddResolvers(
		&structs.ServiceResolverConfigEntry{
			Kind:           "service-resolver",
			Name:           "main",
			EnterpriseMeta: fooZipMeta,
			Failover: map[string]structs.ServiceResolverFailover{
				"*": {
					Targets: []structs.ServiceResolverFailoverTarget{
						{Partition: "ap1"},
						{Namespace: "ns1"},
						{Peer: "cluster-01", Namespace: "ns1"},
						{Peer: "cluster-02"},
					},
				},
			},
		},
	)

	expect := &structs.CompiledDiscoveryChain{
		Protocol:  "tcp",
		StartNode: "resolver:main.foo.zip.dc1",
		Nodes: map[string]*structs.DiscoveryGraphNode{
			"resolver:main.foo.zip.dc1": {
				Type: structs.DiscoveryGraphNodeTypeResolver,
				Name: "main.foo.zip.dc1",
				Resolver: &structs.DiscoveryResolver{
					ConnectTimeout: 5 * time.Second,
					Target:         "main.foo.zip.dc1",
					Failover: &structs.DiscoveryFailover{
						Targets: []string{
							"main.foo.ap1.dc1",
							"main.ns1.zip.dc1",
							"main.ns1.zip.external.cluster-01",
							"main.default.zip.external.cluster-02",
						},
						Policy: &structs.ServiceResolverFailoverPolicy{Mode: "order-by-locality"},
					},
				},
			},
		},
		Targets: map[string]*structs.DiscoveryTarget{
			"main.foo.zip.dc1": newTarget(structs.DiscoveryTargetOpts{
				Service:    "main",
				Namespace:  "foo",
				Partition:  "zip",
				Datacenter: "dc1",
			}, nil),
			"main.foo.ap1.dc1": newTarget(structs.DiscoveryTargetOpts{
				Service:    "main",
				Namespace:  "foo",
				Partition:  "ap1",
				Datacenter: "dc1",
			}, nil),
			"main.ns1.zip.dc1": newTarget(structs.DiscoveryTargetOpts{
				Service:    "main",
				Namespace:  "ns1",
				Partition:  "zip",
				Datacenter: "dc1",
			}, nil),
			"main.ns1.zip.external.cluster-01": newTarget(structs.DiscoveryTargetOpts{
				Service:   "main",
				Namespace: "ns1",
				Peer:      "cluster-01",
				Partition: "zip",
			}, func(t *structs.DiscoveryTarget) {
				t.SNI = ""
				t.Name = ""
				t.Datacenter = ""
			}),
			"main.default.zip.external.cluster-02": newTarget(structs.DiscoveryTargetOpts{
				Service:   "main",
				Peer:      "cluster-02",
				Partition: "zip",
			}, func(t *structs.DiscoveryTarget) {
				t.SNI = ""
				t.Name = ""
				t.Datacenter = ""
			}),
		},
	}
	return compileTestCase{entries: entries, expect: expect}
}

func testcase_DefaultSamenessGroup() compileTestCase {
	entries := newEntries()

	entries.AddEntries(
		&structs.SamenessGroupConfigEntry{
			Name:               "group-1",
			IncludeLocal:       true,
			DefaultForFailover: true,
			Members: []structs.SamenessGroupMember{
				{Peer: "cluster-01"},
				{Partition: "ap1"},
			},
			EnterpriseMeta: acl.EnterpriseMeta{Partition: "zip"},
		},
	)

	expect := &structs.CompiledDiscoveryChain{
		Protocol:  "tcp",
		StartNode: "resolver:main.foo.zip.dc1",
		Nodes: map[string]*structs.DiscoveryGraphNode{
			"resolver:main.foo.zip.dc1": {
				Type: structs.DiscoveryGraphNodeTypeResolver,
				Name: "main.foo.zip.dc1",
				Resolver: &structs.DiscoveryResolver{
					ConnectTimeout: 5 * time.Second,
					Target:         "main.foo.zip.dc1",
					Failover: &structs.DiscoveryFailover{
						Targets: []string{
							"main.foo.zip.external.cluster-01",
							"main.foo.ap1.dc1",
						},
					},
				},
			},
		},
		Targets: map[string]*structs.DiscoveryTarget{
			"main.foo.zip.dc1": newTarget(structs.DiscoveryTargetOpts{
				Service:    "main",
				Namespace:  "foo",
				Partition:  "zip",
				Datacenter: "dc1",
			}, nil),
			"main.foo.ap1.dc1": newTarget(structs.DiscoveryTargetOpts{
				Service:    "main",
				Namespace:  "foo",
				Partition:  "ap1",
				Datacenter: "dc1",
			}, nil),
			"main.foo.zip.external.cluster-01": newTarget(structs.DiscoveryTargetOpts{
				Service:   "main",
				Namespace: "foo",
				Partition: "zip",
				Peer:      "cluster-01",
			}, func(t *structs.DiscoveryTarget) {
				t.SNI = ""
				t.Name = ""
				t.Datacenter = ""
			}),
		},
	}
	return compileTestCase{entries: entries, expect: expect}
}

func testcase_Redirect_ToSamenessGroup() compileTestCase {
	fooZipMeta := acl.EnterpriseMeta{Namespace: "foo", Partition: "zip"}
	entries := newEntries()

	entries.AddEntries(
		&structs.SamenessGroupConfigEntry{
			Name: "group-1",
			Members: []structs.SamenessGroupMember{
				{Peer: "cluster-01"},
				{Partition: "ap1"},
			},
		},
		&structs.ServiceResolverConfigEntry{
			Kind:           "service-resolver",
			Name:           "main",
			EnterpriseMeta: fooZipMeta,
			Redirect: &structs.ServiceResolverRedirect{
				SamenessGroup: "group-1",
			},
		},
		&structs.ServiceConfigEntry{
			Kind:           structs.ServiceDefaults,
			Name:           "main",
			EnterpriseMeta: fooZipMeta,
			Protocol:       "http",
		},
		&structs.ServiceConfigEntry{
			Kind:           structs.ServiceDefaults,
			Name:           "main",
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo", Partition: "ap1"},
			Protocol:       "http",
		},
	)

	expect := &structs.CompiledDiscoveryChain{
		Protocol:  "http",
		StartNode: "resolver:main.foo.zip.dc1",
		Nodes: map[string]*structs.DiscoveryGraphNode{
			"resolver:main.foo.zip.dc1": {
				Type: structs.DiscoveryGraphNodeTypeResolver,
				Name: "main.foo.zip.dc1",
				Resolver: &structs.DiscoveryResolver{
					ConnectTimeout: 5 * time.Second,
					Target:         "main.foo.zip.dc1",
					Failover: &structs.DiscoveryFailover{
						Targets: []string{
							"main.foo.zip.external.cluster-01",
							"main.foo.ap1.dc1",
						},
					},
				},
			},
		},
		Targets: map[string]*structs.DiscoveryTarget{
			"main.foo.zip.dc1": newTarget(structs.DiscoveryTargetOpts{
				Service:    "main",
				Namespace:  "foo",
				Partition:  "zip",
				Datacenter: "dc1",
			}, nil),
			"main.foo.ap1.dc1": newTarget(structs.DiscoveryTargetOpts{
				Service:    "main",
				Namespace:  "foo",
				Partition:  "ap1",
				Datacenter: "dc1",
			}, nil),
			"main.foo.zip.external.cluster-01": newTarget(structs.DiscoveryTargetOpts{
				Service:   "main",
				Namespace: "foo",
				Peer:      "cluster-01",
				Partition: "zip",
			}, func(t *structs.DiscoveryTarget) {
				t.SNI = ""
				t.Name = ""
				t.Datacenter = ""
			}),
		},
	}
	return compileTestCase{entries: entries, expect: expect}
}

func testcase_Failover_ToSamenessGroup() compileTestCase {
	fooZipMeta := acl.EnterpriseMeta{Namespace: "foo", Partition: "zip"}
	entries := newEntries()

	entries.AddEntries(
		&structs.SamenessGroupConfigEntry{
			Name: "group-1",
			Members: []structs.SamenessGroupMember{
				{Peer: "cluster-01"},
				{Partition: "ap1"},
			},
		},
		&structs.ServiceResolverConfigEntry{
			Kind:           "service-resolver",
			Name:           "main",
			EnterpriseMeta: fooZipMeta,
			Failover: map[string]structs.ServiceResolverFailover{
				"*": {
					Service:       "main-v2",
					Namespace:     "ns1",
					SamenessGroup: "group-1",
				},
			},
		},
	)

	expect := &structs.CompiledDiscoveryChain{
		Protocol:  "tcp",
		StartNode: "resolver:main.foo.zip.dc1",
		Nodes: map[string]*structs.DiscoveryGraphNode{
			"resolver:main.foo.zip.dc1": {
				Type: structs.DiscoveryGraphNodeTypeResolver,
				Name: "main.foo.zip.dc1",
				Resolver: &structs.DiscoveryResolver{
					ConnectTimeout: 5 * time.Second,
					Target:         "main.foo.zip.dc1",
					Failover: &structs.DiscoveryFailover{
						Targets: []string{
							"main-v2.ns1.zip.external.cluster-01",
							"main-v2.ns1.ap1.dc1",
						},
					},
				},
			},
		},
		Targets: map[string]*structs.DiscoveryTarget{
			"main.foo.zip.dc1": newTarget(structs.DiscoveryTargetOpts{
				Service:    "main",
				Namespace:  "foo",
				Partition:  "zip",
				Datacenter: "dc1",
			}, nil),
			"main-v2.ns1.ap1.dc1": newTarget(structs.DiscoveryTargetOpts{
				Service:    "main-v2",
				Namespace:  "ns1",
				Partition:  "ap1",
				Datacenter: "dc1",
			}, nil),
			"main-v2.ns1.zip.external.cluster-01": newTarget(structs.DiscoveryTargetOpts{
				Service:   "main-v2",
				Namespace: "ns1",
				Peer:      "cluster-01",
				Partition: "zip",
			}, func(t *structs.DiscoveryTarget) {
				t.SNI = ""
				t.Name = ""
				t.Datacenter = ""
			}),
		},
	}
	return compileTestCase{entries: entries, expect: expect}
}

func testcase_Failover_TargetsEnterprise() compileTestCase {
	fooZipMeta := acl.EnterpriseMeta{Namespace: "foo", Partition: "zip"}
	entries := newEntries()

	entries.AddResolvers(
		&structs.ServiceResolverConfigEntry{
			Kind:           "service-resolver",
			Name:           "main",
			EnterpriseMeta: fooZipMeta,
			Failover: map[string]structs.ServiceResolverFailover{
				"*": {
					Targets: []structs.ServiceResolverFailoverTarget{
						{Partition: "ap1"},
						{Namespace: "ns1"},
						{Peer: "cluster-01", Namespace: "ns1"},
						{Peer: "cluster-02"},
					},
					Policy: &structs.ServiceResolverFailoverPolicy{
						Mode:    "order-by-locality",
						Regions: []string{"us-west-1", "us-west-2"},
					},
				},
			},
		},
	)

	expect := &structs.CompiledDiscoveryChain{
		Protocol:  "tcp",
		StartNode: "resolver:main.foo.zip.dc1",
		Nodes: map[string]*structs.DiscoveryGraphNode{
			"resolver:main.foo.zip.dc1": {
				Type: structs.DiscoveryGraphNodeTypeResolver,
				Name: "main.foo.zip.dc1",
				Resolver: &structs.DiscoveryResolver{
					ConnectTimeout: 5 * time.Second,
					Target:         "main.foo.zip.dc1",
					Failover: &structs.DiscoveryFailover{
						Targets: []string{
							"main.foo.ap1.dc1",
							"main.ns1.zip.dc1",
							"main.ns1.zip.external.cluster-01",
							"main.default.zip.external.cluster-02",
						},
						Policy: &structs.ServiceResolverFailoverPolicy{
							Mode:    "order-by-locality",
							Regions: []string{"us-west-1", "us-west-2"},
						},
					},
				},
			},
		},
		Targets: map[string]*structs.DiscoveryTarget{
			"main.foo.zip.dc1": newTarget(structs.DiscoveryTargetOpts{
				Service:    "main",
				Namespace:  "foo",
				Partition:  "zip",
				Datacenter: "dc1",
			}, nil),
			"main.foo.ap1.dc1": newTarget(structs.DiscoveryTargetOpts{
				Service:    "main",
				Namespace:  "foo",
				Partition:  "ap1",
				Datacenter: "dc1",
			}, nil),
			"main.ns1.zip.dc1": newTarget(structs.DiscoveryTargetOpts{
				Service:    "main",
				Namespace:  "ns1",
				Partition:  "zip",
				Datacenter: "dc1",
			}, nil),
			"main.ns1.zip.external.cluster-01": newTarget(structs.DiscoveryTargetOpts{
				Service:   "main",
				Namespace: "ns1",
				Partition: "zip",
				Peer:      "cluster-01",
			}, func(t *structs.DiscoveryTarget) {
				t.SNI = ""
				t.Name = ""
				t.Datacenter = ""
			}),
			"main.default.zip.external.cluster-02": newTarget(structs.DiscoveryTargetOpts{
				Service:   "main",
				Partition: "zip",
				Peer:      "cluster-02",
			}, func(t *structs.DiscoveryTarget) {
				t.SNI = ""
				t.Name = ""
				t.Datacenter = ""
			}),
		},
	}
	return compileTestCase{entries: entries, expect: expect}
}

func testcase_RouteEnterprise() compileTestCase {
	entries := newEntries()
	setServiceProtocol_Enterprise(entries, "main", "foo", "zip", "http")
	setServiceProtocol_Enterprise(entries, "other", "foo", "zip", "http")
	setServiceProtocol_Enterprise(entries, "other", "bar", "zap", "http")
	// these are just a little extra assurance that the route resolution process will not select
	// the entries from the default ns/partition.
	setServiceProtocol_Enterprise(entries, "main", "default", "default", "tcp")
	setServiceProtocol_Enterprise(entries, "other", "default", "default", "tcp")

	fooZipMeta := acl.EnterpriseMeta{Namespace: "foo", Partition: "zip"}

	entries.AddRouters(
		&structs.ServiceRouterConfigEntry{
			Kind:           "service-router",
			Name:           "main",
			EnterpriseMeta: fooZipMeta,
			Routes: []structs.ServiceRoute{
				// we don't set the ns/ap here and it should be defaulted to those of the router
				// which in this case is zip/foo
				newSimpleRoute("other"),
				newSimpleRoute("other", func(rt *structs.ServiceRoute) {
					rt.Destination.Namespace = "bar"
					rt.Destination.Partition = "zap"
				}),
			},
		},
	)

	router := entries.GetRouter(structs.NewServiceID("main", &acl.EnterpriseMeta{Namespace: "foo", Partition: "zip"}))

	expect := &structs.CompiledDiscoveryChain{
		Protocol:  "http",
		StartNode: "router:main.foo.zip",
		Nodes: map[string]*structs.DiscoveryGraphNode{
			"router:main.foo.zip": {
				Type: structs.DiscoveryGraphNodeTypeRouter,
				Name: "main.foo.zip",
				Routes: []*structs.DiscoveryRoute{
					{
						Definition: &router.Routes[0],
						NextNode:   "resolver:other.foo.zip.dc1",
					},
					{
						Definition: &router.Routes[1],
						NextNode:   "resolver:other.bar.zap.dc1",
					},
					// the compilation process adds a default router and we want
					// to ensure here that the entMeta of the router itself is used for
					// that route
					{
						Definition: newDefaultServiceRoute("main", "foo", "zip"),
						NextNode:   "resolver:main.foo.zip.dc1",
					},
				},
			},
			"resolver:main.foo.zip.dc1": {
				Type: structs.DiscoveryGraphNodeTypeResolver,
				Name: "main.foo.zip.dc1",
				Resolver: &structs.DiscoveryResolver{
					Default:        true,
					ConnectTimeout: 5 * time.Second,
					Target:         "main.foo.zip.dc1",
				},
			},
			"resolver:other.foo.zip.dc1": {
				Type: structs.DiscoveryGraphNodeTypeResolver,
				Name: "other.foo.zip.dc1",
				Resolver: &structs.DiscoveryResolver{
					Default:        true,
					ConnectTimeout: 5 * time.Second,
					Target:         "other.foo.zip.dc1",
				},
			},
			"resolver:other.bar.zap.dc1": {
				Type: structs.DiscoveryGraphNodeTypeResolver,
				Name: "other.bar.zap.dc1",
				Resolver: &structs.DiscoveryResolver{
					Default:        true,
					ConnectTimeout: 5 * time.Second,
					Target:         "other.bar.zap.dc1",
				},
			},
		},
		Targets: map[string]*structs.DiscoveryTarget{
			"main.foo.zip.dc1": newTarget(structs.DiscoveryTargetOpts{
				Service:    "main",
				Namespace:  "foo",
				Partition:  "zip",
				Datacenter: "dc1",
			}, nil),
			"other.foo.zip.dc1": newTarget(structs.DiscoveryTargetOpts{
				Service:    "other",
				Namespace:  "foo",
				Partition:  "zip",
				Datacenter: "dc1",
			}, nil),
			"other.bar.zap.dc1": newTarget(structs.DiscoveryTargetOpts{
				Service:    "other",
				Namespace:  "bar",
				Partition:  "zap",
				Datacenter: "dc1",
			}, nil),
		},
	}

	return compileTestCase{entries: entries, expect: expect}
}

func testcase_SplitEnterprise() compileTestCase {
	entries := newEntries()
	setServiceProtocol_Enterprise(entries, "main", "foo", "zip", "http")
	setServiceProtocol_Enterprise(entries, "other", "foo", "zip", "http")
	setServiceProtocol_Enterprise(entries, "other", "bar", "zap", "http")
	// these are just a little extra assurance that the route resolution process will not select
	// the entries from the default ns/partition.
	setServiceProtocol_Enterprise(entries, "main", "default", "default", "tcp")
	setServiceProtocol_Enterprise(entries, "other", "default", "default", "tcp")

	fooZipMeta := acl.EnterpriseMeta{Namespace: "foo", Partition: "zip"}

	entries.AddSplitters(
		&structs.ServiceSplitterConfigEntry{
			Kind:           "service-splitter",
			Name:           "main",
			EnterpriseMeta: fooZipMeta,
			Splits: []structs.ServiceSplit{
				{
					// no name or namespace - should default to main.foo
					Weight: 50.0,
				},
				{
					// should still default the ns/ap to foo
					Weight:  25.0,
					Service: "other",
				},
				{
					// override the ns/partition
					Weight:    25.0,
					Service:   "other",
					Namespace: "bar",
					Partition: "zap",
				},
			},
		},
	)

	expect := &structs.CompiledDiscoveryChain{
		Protocol:  "http",
		StartNode: "splitter:main.foo.zip",
		Nodes: map[string]*structs.DiscoveryGraphNode{
			"splitter:main.foo.zip": {
				Type: structs.DiscoveryGraphNodeTypeSplitter,
				Name: "main.foo.zip",
				Splits: []*structs.DiscoverySplit{
					{
						Definition: &structs.ServiceSplit{
							Weight: 50.0,
						},
						Weight:   50.0,
						NextNode: "resolver:main.foo.zip.dc1",
					},
					{
						Definition: &structs.ServiceSplit{
							Weight:  25.0,
							Service: "other",
						},
						Weight:   25.0,
						NextNode: "resolver:other.foo.zip.dc1",
					},
					{
						Definition: &structs.ServiceSplit{
							Weight:    25.0,
							Service:   "other",
							Namespace: "bar",
							Partition: "zap",
						},
						Weight:   25.0,
						NextNode: "resolver:other.bar.zap.dc1",
					},
				},
			},
			"resolver:main.foo.zip.dc1": {
				Type: structs.DiscoveryGraphNodeTypeResolver,
				Name: "main.foo.zip.dc1",
				Resolver: &structs.DiscoveryResolver{
					Default:        true,
					ConnectTimeout: 5 * time.Second,
					Target:         "main.foo.zip.dc1",
				},
			},
			"resolver:other.foo.zip.dc1": {
				Type: structs.DiscoveryGraphNodeTypeResolver,
				Name: "other.foo.zip.dc1",
				Resolver: &structs.DiscoveryResolver{
					Default:        true,
					ConnectTimeout: 5 * time.Second,
					Target:         "other.foo.zip.dc1",
				},
			},
			"resolver:other.bar.zap.dc1": {
				Type: structs.DiscoveryGraphNodeTypeResolver,
				Name: "other.bar.zap.dc1",
				Resolver: &structs.DiscoveryResolver{
					Default:        true,
					ConnectTimeout: 5 * time.Second,
					Target:         "other.bar.zap.dc1",
				},
			},
		},
		Targets: map[string]*structs.DiscoveryTarget{
			"main.foo.zip.dc1": newTarget(structs.DiscoveryTargetOpts{
				Service:    "main",
				Namespace:  "foo",
				Partition:  "zip",
				Datacenter: "dc1",
			}, nil),
			"other.foo.zip.dc1": newTarget(structs.DiscoveryTargetOpts{
				Service:    "other",
				Namespace:  "foo",
				Partition:  "zip",
				Datacenter: "dc1",
			}, nil),
			"other.bar.zap.dc1": newTarget(structs.DiscoveryTargetOpts{
				Service:    "other",
				Namespace:  "bar",
				Partition:  "zap",
				Datacenter: "dc1",
			}, nil),
		},
	}

	return compileTestCase{entries: entries, expect: expect}
}

func testcase_ResolverEnterprise() compileTestCase {
	entries := newEntries()
	setServiceProtocol_Enterprise(entries, "main", "foo", "zip", "http")
	setServiceProtocol_Enterprise(entries, "other", "foo", "zip", "http")
	setServiceProtocol_Enterprise(entries, "other", "bar", "zap", "http")
	setServiceProtocol_Enterprise(entries, "other", "baz", "zop", "http")
	setServiceProtocol_Enterprise(entries, "backup", "bar", "zop", "http")
	setServiceProtocol_Enterprise(entries, "backup", "baz", "zap", "http")
	// these are just a little extra assurance that the route resolution process will not select
	// the entries from the default ns/ap.
	setServiceProtocol_Enterprise(entries, "main", "default", "default", "tcp")
	setServiceProtocol_Enterprise(entries, "other", "default", "default", "tcp")
	setServiceProtocol_Enterprise(entries, "backup", "default", "default", "tcp")

	fooZipMeta := acl.EnterpriseMeta{Namespace: "foo", Partition: "zip"}

	entries.AddResolvers(
		&structs.ServiceResolverConfigEntry{
			Kind: "service-resolver",
			Name: "main",
			// should default ns and partition to redir to other.foo.zip
			Redirect: &structs.ServiceResolverRedirect{
				Service: "other",
			},
			EnterpriseMeta: fooZipMeta,
		},
		&structs.ServiceResolverConfigEntry{
			Kind:           "service-resolver",
			Name:           "other",
			EnterpriseMeta: fooZipMeta,
			Redirect: &structs.ServiceResolverRedirect{
				// redir to explicit ns/partition
				Service:   "other",
				Namespace: "bar",
				Partition: "zap",
			},
		},
		&structs.ServiceResolverConfigEntry{
			Kind:           "service-resolver",
			Name:           "other",
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "bar", Partition: "zap"},
			Failover: map[string]structs.ServiceResolverFailover{
				"*": {
					Service:   "backup",
					Namespace: "baz",
				},
			},
		},
	)

	expect := &structs.CompiledDiscoveryChain{
		Protocol: "http",
		// the compilation will optimize out the first two resolvers
		// main.foo -> other.foo and other.foo -> other.bar
		StartNode: "resolver:other.bar.zap.dc1",
		Nodes: map[string]*structs.DiscoveryGraphNode{
			"resolver:other.bar.zap.dc1": {
				Type: structs.DiscoveryGraphNodeTypeResolver,
				Name: "other.bar.zap.dc1",
				Resolver: &structs.DiscoveryResolver{
					ConnectTimeout: 5 * time.Second,
					Target:         "other.bar.zap.dc1",
					Failover: &structs.DiscoveryFailover{
						Targets: []string{"backup.baz.zap.dc1"},
					},
				},
			},
		},
		Targets: map[string]*structs.DiscoveryTarget{
			"other.bar.zap.dc1": newTarget(structs.DiscoveryTargetOpts{
				Service:    "other",
				Namespace:  "bar",
				Partition:  "zap",
				Datacenter: "dc1",
			}, nil),
			"backup.baz.zap.dc1": newTarget(structs.DiscoveryTargetOpts{
				Service:    "backup",
				Namespace:  "baz",
				Partition:  "zap",
				Datacenter: "dc1",
			}, nil),
		},
	}

	return compileTestCase{entries: entries, expect: expect}
}

func testcase_Redirect_ClusterPeerEnterprise() compileTestCase {
	fooZipMeta := acl.EnterpriseMeta{Namespace: "foo", Partition: "zip"}
	entries := newEntries()

	entries.AddProxyDefaults(&structs.ProxyConfigEntry{
		Kind:           structs.ProxyDefaults,
		Name:           structs.ProxyConfigGlobal,
		EnterpriseMeta: fooZipMeta,
	})

	entries.AddResolvers(
		&structs.ServiceResolverConfigEntry{
			Kind:           "service-resolver",
			Name:           "main",
			EnterpriseMeta: fooZipMeta,
			Redirect: &structs.ServiceResolverRedirect{
				Peer:      "cluster-01",
				Namespace: "ns1",
				Service:   "blah",
			},
		},
	)

	expect := &structs.CompiledDiscoveryChain{
		Protocol:  "tcp",
		StartNode: "resolver:blah.ns1.zip.external.cluster-01",
		Nodes: map[string]*structs.DiscoveryGraphNode{
			"resolver:blah.ns1.zip.external.cluster-01": {
				Type: structs.DiscoveryGraphNodeTypeResolver,
				Name: "blah.ns1.zip.external.cluster-01",
				Resolver: &structs.DiscoveryResolver{
					Default:        true,
					ConnectTimeout: 5 * time.Second,
					Target:         "blah.ns1.zip.external.cluster-01",
				},
			},
		},
		Targets: map[string]*structs.DiscoveryTarget{
			"blah.ns1.zip.external.cluster-01": newTarget(structs.DiscoveryTargetOpts{
				Service:   "blah",
				Namespace: "ns1",
				Peer:      "cluster-01",
				Partition: "zip",
			}, func(t *structs.DiscoveryTarget) {
				t.SNI = ""
				t.Name = ""
				t.Datacenter = ""
			}),
		},
	}
	return compileTestCase{entries: entries, expect: expect}
}

func testcase_RouterSplitterResolver() compileTestCase {
	entries := newEntries()
	setServiceProtocol_Enterprise(entries, "main", "foo", "zip", "http")
	setServiceProtocol_Enterprise(entries, "other", "foo", "zip", "http")
	setServiceProtocol_Enterprise(entries, "tertiary", "foo", "zip", "http")
	setServiceProtocol_Enterprise(entries, "other", "bar", "zap", "http")
	setServiceProtocol_Enterprise(entries, "other", "baz", "zop", "http")
	setServiceProtocol_Enterprise(entries, "tertiary", "bar", "zap", "http")
	// these are just a little extra assurance that the resolution process will not select
	// the entries from the default ns.
	setServiceProtocol_Enterprise(entries, "main", "default", "default", "tcp")
	setServiceProtocol_Enterprise(entries, "other", "default", "default", "tcp")
	setServiceProtocol_Enterprise(entries, "tertiary", "default", "default", "tcp")

	fooZipMeta := acl.EnterpriseMeta{Namespace: "foo", Partition: "zip"}
	barZapMeta := acl.EnterpriseMeta{Namespace: "bar", Partition: "zap"}
	bazZopMeta := acl.EnterpriseMeta{Namespace: "baz", Partition: "zop"}

	// only a single router will ever be used for the request
	entries.AddRouters(
		&structs.ServiceRouterConfigEntry{
			Kind:           "service-router",
			Name:           "main",
			EnterpriseMeta: fooZipMeta,
			Routes: []structs.ServiceRoute{
				// we don't set the ns here and it should be defaulted to the ns of the router
				// which in this case is foo
				newSimpleRoute("other"),
				newSimpleRoute("other", func(rt *structs.ServiceRoute) {
					rt.Destination.Namespace = "bar"
					rt.Destination.Partition = "zap"
				}),
			},
		},
	)
	entries.AddSplitters(
		&structs.ServiceSplitterConfigEntry{
			Kind:           "service-splitter",
			Name:           "main",
			EnterpriseMeta: fooZipMeta,
			Splits: []structs.ServiceSplit{
				{
					Weight: 50.0,
					// Service: "main" is implied
					// Namespace: "foo" is implied
					// Partition: "zip" is implied
				},
				{
					Weight:  25.0,
					Service: "other",
					// Namespace: "foo" is implied
					// Partition: "zip" is implied
				},
				{
					Weight:    25.0,
					Service:   "other",
					Namespace: "bar",
					Partition: "zap",
				},
			},
		},
		&structs.ServiceSplitterConfigEntry{
			Kind:           "service-splitter",
			Name:           "other",
			EnterpriseMeta: fooZipMeta,
			Splits: []structs.ServiceSplit{
				{
					Weight: 50.0,
					// Service: "other" is implied
					// Namespace: "foo" is implied
					// Partition: "zip" is implied
				},
				{
					Weight:  25.0,
					Service: "tertiary",
					// Namespace: "foo" is implied
					// Partition: "zip" is implied
				},
				{
					Weight:    25.0,
					Service:   "other",
					Namespace: "bar",
					Partition: "zap",
				},
			},
		},
		&structs.ServiceSplitterConfigEntry{
			Kind:           "service-splitter",
			Name:           "other",
			EnterpriseMeta: barZapMeta,
			Splits: []structs.ServiceSplit{
				{
					Weight: 50.0,
					// Service: "other" is implied
					// Namespace: "bar" is implied
					// Partition: "zap" is implied
				},
				{
					Weight:  25.0,
					Service: "tertiary",
					// Namespace: "bar" is implied
					// Partition: "zap" is implied
				},
				{
					Weight:    25.0,
					Service:   "other",
					Namespace: "baz",
					Partition: "zop",
				},
			},
		},
	)

	entries.AddResolvers(
		&structs.ServiceResolverConfigEntry{
			Kind:           "service-resolver",
			Name:           "main",
			EnterpriseMeta: fooZipMeta,
			Redirect: &structs.ServiceResolverRedirect{
				Service: "other",
			},
		},
		&structs.ServiceResolverConfigEntry{
			Kind:           "service-resolver",
			Name:           "other",
			EnterpriseMeta: fooZipMeta,
			Failover: map[string]structs.ServiceResolverFailover{
				"*": {
					Service: "tertiary",
				},
			},
		},
		&structs.ServiceResolverConfigEntry{
			Kind:           "service-resolver",
			Name:           "tertiary",
			EnterpriseMeta: fooZipMeta,
			Redirect: &structs.ServiceResolverRedirect{
				Service:   "tertiary",
				Namespace: "bar",
				Partition: "zap",
			},
		},
		&structs.ServiceResolverConfigEntry{
			Kind:           "service-resolver",
			Name:           "other",
			EnterpriseMeta: barZapMeta,
			Redirect: &structs.ServiceResolverRedirect{
				Service:   "other",
				Namespace: "baz",
				Partition: "zop",
			},
		},
		&structs.ServiceResolverConfigEntry{
			Kind:           "service-resolver",
			Name:           "tertiary",
			EnterpriseMeta: barZapMeta,
		},
		&structs.ServiceResolverConfigEntry{
			Kind:           "service-resolver",
			Name:           "other",
			EnterpriseMeta: bazZopMeta,
		},
	)

	nsFoo := &fooZipMeta
	nsBar := &barZapMeta

	router := entries.GetRouter(structs.NewServiceID("main", nsFoo))
	splitterFooMain := entries.GetSplitter(structs.NewServiceID("main", nsFoo))
	splitterFooOther := entries.GetSplitter(structs.NewServiceID("other", nsFoo))
	splitterBarOther := entries.GetSplitter(structs.NewServiceID("other", nsBar))

	expect := &structs.CompiledDiscoveryChain{
		Protocol:  "http",
		StartNode: "router:main.foo.zip",
		Nodes: map[string]*structs.DiscoveryGraphNode{
			"resolver:other.baz.zop.dc1": {
				Type: structs.DiscoveryGraphNodeTypeResolver,
				Name: "other.baz.zop.dc1",
				Resolver: &structs.DiscoveryResolver{
					Default:        true,
					ConnectTimeout: 5 * time.Second,
					Target:         "other.baz.zop.dc1",
				},
			},
			"resolver:other.foo.zip.dc1": {
				Type: structs.DiscoveryGraphNodeTypeResolver,
				Name: "other.foo.zip.dc1",
				Resolver: &structs.DiscoveryResolver{
					ConnectTimeout: 5 * time.Second,
					Target:         "other.foo.zip.dc1",
					Failover: &structs.DiscoveryFailover{
						Targets: []string{"tertiary.bar.zap.dc1"},
					},
				},
			},
			"resolver:tertiary.bar.zap.dc1": {
				Type: structs.DiscoveryGraphNodeTypeResolver,
				Name: "tertiary.bar.zap.dc1",
				Resolver: &structs.DiscoveryResolver{
					Default:        true,
					ConnectTimeout: 5 * time.Second,
					Target:         "tertiary.bar.zap.dc1",
				},
			},
			"router:main.foo.zip": {
				Type: structs.DiscoveryGraphNodeTypeRouter,
				Name: "main.foo.zip",
				Routes: []*structs.DiscoveryRoute{
					{
						Definition: &router.Routes[0],
						NextNode:   "splitter:other.foo.zip",
					},
					{
						Definition: &router.Routes[1],
						NextNode:   "splitter:other.bar.zap",
					},
					// the compilation process adds a default router and we want
					// to ensure here that the ns/ap of the router itself is used for
					// that route
					{
						Definition: newDefaultServiceRoute("main", "foo", "zip"),
						NextNode:   "splitter:main.foo.zip",
					},
				},
			},
			"splitter:main.foo.zip": {
				Type: structs.DiscoveryGraphNodeTypeSplitter,
				Name: "main.foo.zip",
				Splits: []*structs.DiscoverySplit{
					{
						Definition: &splitterFooMain.Splits[0],
						Weight:     50.0,
						// Note that this is other.foo not main.foo because main.foo
						// resolver is a redirect to other.foo! This actually came from the
						// 50% split to main.foo in main.foo splitter just also respects the
						// redirect.
						NextNode: "resolver:other.foo.zip.dc1",
					},
					// foo/main [1] -> zip/foo/other which splits into:
					{
						Definition: &splitterFooOther.Splits[0],
						Weight:     12.5,
						NextNode:   "resolver:other.foo.zip.dc1",
					},
					{
						Definition: &splitterFooOther.Splits[1],
						Weight:     6.25,
						NextNode:   "resolver:tertiary.bar.zap.dc1",
					},
					// zip/foo/other [2] -> zap/bar/other which splits into:
					{
						Definition: &splitterBarOther.Splits[0],
						Weight:     3.13,
						NextNode:   "resolver:other.baz.zop.dc1",
					},
					{
						Definition: &splitterBarOther.Splits[1],
						Weight:     1.56,
						NextNode:   "resolver:tertiary.bar.zap.dc1",
					},
					{
						Definition: &splitterBarOther.Splits[2],
						Weight:     1.56,
						NextNode:   "resolver:other.baz.zop.dc1",
					},
					// back up to foo/main [2] -> zap/bar/other which splits into:
					{
						Definition: &splitterBarOther.Splits[0],
						Weight:     12.5,
						NextNode:   "resolver:other.baz.zop.dc1",
					},
					{
						Definition: &splitterBarOther.Splits[1],
						Weight:     6.25,
						NextNode:   "resolver:tertiary.bar.zap.dc1",
					},
					{
						Definition: &splitterBarOther.Splits[2],
						Weight:     6.25,
						NextNode:   "resolver:other.baz.zop.dc1",
					},
				},
			},
			"splitter:other.bar.zap": {
				Type: structs.DiscoveryGraphNodeTypeSplitter,
				Name: "other.bar.zap",
				Splits: []*structs.DiscoverySplit{
					{
						Definition: &splitterBarOther.Splits[0],
						Weight:     50.0,
						NextNode:   "resolver:other.baz.zop.dc1",
					},
					{
						Definition: &splitterBarOther.Splits[1],
						Weight:     25.0,
						NextNode:   "resolver:tertiary.bar.zap.dc1",
					},
					{
						Definition: &splitterBarOther.Splits[2],
						Weight:     25.0,
						NextNode:   "resolver:other.baz.zop.dc1",
					},
				},
			},
			"splitter:other.foo.zip": {
				Type: structs.DiscoveryGraphNodeTypeSplitter,
				Name: "other.foo.zip",
				Splits: []*structs.DiscoverySplit{
					{
						Definition: &splitterFooOther.Splits[0],
						Weight:     50.0,
						NextNode:   "resolver:other.foo.zip.dc1",
					},
					{
						Definition: &splitterFooOther.Splits[1],
						Weight:     25.0,
						NextNode:   "resolver:tertiary.bar.zap.dc1",
					},
					// zip/foo/other [2] -> zap/bar/other which splits into:
					{
						Definition: &splitterBarOther.Splits[0],
						Weight:     12.5,
						NextNode:   "resolver:other.baz.zop.dc1",
					},
					{
						Definition: &splitterBarOther.Splits[1],
						Weight:     6.25,
						NextNode:   "resolver:tertiary.bar.zap.dc1",
					},
					{
						Definition: &splitterBarOther.Splits[2],
						Weight:     6.25,
						NextNode:   "resolver:other.baz.zop.dc1",
					},
				},
			},
		},
		Targets: map[string]*structs.DiscoveryTarget{
			"other.baz.zop.dc1": newTarget(structs.DiscoveryTargetOpts{
				Service:    "other",
				Namespace:  "baz",
				Partition:  "zop",
				Datacenter: "dc1",
			}, nil),
			"other.foo.zip.dc1": newTarget(structs.DiscoveryTargetOpts{
				Service:    "other",
				Namespace:  "foo",
				Partition:  "zip",
				Datacenter: "dc1",
			}, nil),
			"tertiary.bar.zap.dc1": newTarget(structs.DiscoveryTargetOpts{
				Service:    "tertiary",
				Namespace:  "bar",
				Partition:  "zap",
				Datacenter: "dc1",
			}, nil),
		},
	}

	return compileTestCase{entries: entries, expect: expect}
}

func setServiceProtocol_Enterprise(entries *configentry.DiscoveryChainSet, name, namespace, partition, protocol string) {
	entries.AddServices(&structs.ServiceConfigEntry{
		Kind:           structs.ServiceDefaults,
		Name:           name,
		Protocol:       protocol,
		EnterpriseMeta: acl.EnterpriseMeta{Namespace: namespace, Partition: partition},
	})
}

func testcase_ProxyDefaultsPrioritizeByLocality() compileTestCase {
	fooZipMeta := acl.EnterpriseMeta{Namespace: "foo", Partition: "zip"}
	entries := newEntries()
	entries.AddProxyDefaults(&structs.ProxyConfigEntry{
		Kind:                 structs.ProxyDefaults,
		Name:                 structs.ProxyConfigGlobal,
		EnterpriseMeta:       fooZipMeta,
		PrioritizeByLocality: &structs.ServiceResolverPrioritizeByLocality{Mode: "failover"},
	})

	expect := &structs.CompiledDiscoveryChain{
		Namespace: fooZipMeta.Namespace,
		Partition: fooZipMeta.Partition,
		Protocol:  "tcp",
		Default:   true,
		StartNode: "resolver:main.foo.zip.dc1",
		Nodes: map[string]*structs.DiscoveryGraphNode{
			"resolver:main.foo.zip.dc1": {
				Type: structs.DiscoveryGraphNodeTypeResolver,
				Name: "main.foo.zip.dc1",
				Resolver: &structs.DiscoveryResolver{
					Default:        true,
					ConnectTimeout: 5 * time.Second,
					Target:         "main.foo.zip.dc1",
				},
			},
		},
		Targets: map[string]*structs.DiscoveryTarget{
			"main.foo.zip.dc1": newTarget(structs.DiscoveryTargetOpts{
				Service:              "main",
				Namespace:            fooZipMeta.Namespace,
				Partition:            fooZipMeta.Partition,
				PrioritizeByLocality: &structs.DiscoveryPrioritizeByLocality{Mode: "failover"},
			}, nil),
		},
	}
	return compileTestCase{entries: entries, expect: expect}
}

func testcase_ResolverPrioritizeByLocality() compileTestCase {
	fooZipMeta := acl.EnterpriseMeta{Namespace: "foo", Partition: "zip"}
	entries := newEntries()
	entries.AddProxyDefaults(&structs.ProxyConfigEntry{
		Kind:           structs.ProxyDefaults,
		Name:           structs.ProxyConfigGlobal,
		EnterpriseMeta: fooZipMeta,
		// This should be overridden by the resolver value.
		PrioritizeByLocality: &structs.ServiceResolverPrioritizeByLocality{Mode: "none"},
	})
	entries.AddResolvers(
		&structs.ServiceResolverConfigEntry{
			Kind:           "service-resolver",
			Name:           "main",
			EnterpriseMeta: fooZipMeta,
			Failover: map[string]structs.ServiceResolverFailover{
				"*": {
					Targets: []structs.ServiceResolverFailoverTarget{
						{Service: "not-main", Namespace: fooZipMeta.Namespace, Partition: fooZipMeta.Partition},
						{Service: "main", Partition: "ap1"},
						{Service: "main", Peer: "cluster-01"},
					},
				},
			},
			PrioritizeByLocality: &structs.ServiceResolverPrioritizeByLocality{Mode: "failover"},
		},
	)

	expect := &structs.CompiledDiscoveryChain{
		Protocol:  "tcp",
		Default:   false,
		StartNode: "resolver:main.foo.zip.dc1",
		Nodes: map[string]*structs.DiscoveryGraphNode{
			"resolver:main.foo.zip.dc1": {
				Type: structs.DiscoveryGraphNodeTypeResolver,
				Name: "main.foo.zip.dc1",
				Resolver: &structs.DiscoveryResolver{
					Default:        false,
					ConnectTimeout: 5 * time.Second,
					Target:         "main.foo.zip.dc1",
					Failover: &structs.DiscoveryFailover{
						Targets: []string{
							"not-main.foo.zip.dc1",
							"main.foo.ap1.dc1",
							"main.default.zip.external.cluster-01",
						},
					},
				},
			},
		},
		Targets: map[string]*structs.DiscoveryTarget{
			"main.foo.zip.dc1": newTarget(structs.DiscoveryTargetOpts{
				Service:              "main",
				Namespace:            fooZipMeta.Namespace,
				Partition:            fooZipMeta.Partition,
				PrioritizeByLocality: &structs.DiscoveryPrioritizeByLocality{Mode: "failover"},
			}, nil),
			"main.default.zip.external.cluster-01": newTarget(structs.DiscoveryTargetOpts{
				Service:   "main",
				Peer:      "cluster-01",
				Partition: fooZipMeta.Partition,
			}, func(t *structs.DiscoveryTarget) {
				t.SNI = ""
				t.Name = ""
				t.Datacenter = ""
			}),
			"not-main.foo.zip.dc1": newTarget(structs.DiscoveryTargetOpts{
				Service:              "not-main",
				Partition:            fooZipMeta.Partition,
				Namespace:            fooZipMeta.Namespace,
				PrioritizeByLocality: &structs.DiscoveryPrioritizeByLocality{Mode: "none"},
			}, nil),
			"main.foo.ap1.dc1": newTarget(structs.DiscoveryTargetOpts{
				Service:   "main",
				Partition: "ap1",
				Namespace: "foo",
			}, nil),
		},
	}
	return compileTestCase{entries: entries, expect: expect}
}
