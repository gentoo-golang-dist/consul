//go:build consulent
// +build consulent

package aclfilter

import (
	"bytes"
	"fmt"
	"sort"
	"testing"
	"text/template"

	"github.com/hashicorp/go-hclog"
	"github.com/hashicorp/serf/coordinate"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
	aclglue "github.com/hashicorp/consul/agent/consul/acl-glue"
	"github.com/hashicorp/consul/agent/consul/state"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/lib/maps"
	"github.com/hashicorp/consul/proto/private/pbnamespace"
	"github.com/hashicorp/consul/proto/private/pbpartition"
	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/hashicorp/consul/sentinel"
)

func TestACL_Enterprise_filterHealthChecks(t *testing.T) {
	t.Parallel()
	// Create some health checks.
	fill := func() structs.HealthChecks {
		return structs.HealthChecks{
			&structs.HealthCheck{
				Node:           "node1",
				CheckID:        "check1",
				ServiceName:    "web",
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			},
		}
	}

	rules := func(t *testing.T, node, service bool) string {
		nodeStr := ""
		serviceStr := ""

		if node {
			nodeStr = "node1"
		}
		if service {
			serviceStr = "web"
		}
		return serviceReadPolicyWithParams(t, "", nodeStr, serviceStr)
	}

	// Try permissive filtering.
	t.Run("AllowAll", func(t *testing.T) {
		hc := fill()
		filt := New(acl.AllowAll(), testutil.Logger(t))
		filt.filterHealthChecks(&hc)
		require.Len(t, hc, 1, "missing health check")
	})

	// Try restrictive filtering.
	t.Run("DenyAll", func(t *testing.T) {
		hc := fill()
		filt := New(acl.DenyAll(), testutil.Logger(t))
		filt.filterHealthChecks(&hc)
		require.Empty(t, hc, "shouldn't have any health check")
	})

	// has service but not node privileges should be filtered
	t.Run("no-node-privs", func(t *testing.T) {
		logger := testutil.Logger(t)
		aclConfig := newACLConfig(nil, logger)
		defer aclConfig.Close()

		filt := buildACLFilter(t, rules(t, false, true), "foo", aclConfig)
		hc := fill()
		filt.filterHealthChecks(&hc)
		require.Empty(t, hc, "should have filtered the check")
	})

	// has node but not service privileges should be filtered
	t.Run("no-service-privs", func(t *testing.T) {
		logger := testutil.Logger(t)
		aclConfig := newACLConfig(nil, logger)
		defer aclConfig.Close()

		filt := buildACLFilter(t, rules(t, true, false), "foo", aclConfig)
		hc := fill()
		filt.filterHealthChecks(&hc)
		require.Empty(t, hc, "should have filtered the check")
	})

	// has service & node privs but in the wrong namespace
	t.Run("wrong-ns", func(t *testing.T) {
		logger := testutil.Logger(t)
		aclConfig := newACLConfig(nil, logger)
		defer aclConfig.Close()

		filt := buildACLFilter(t, rules(t, true, true), "bar", aclConfig)
		hc := fill()
		filt.filterHealthChecks(&hc)
		require.Empty(t, hc, "should have filtered the check")
	})

	// has service & node privs but in the wrong namespace
	t.Run("not-filtered", func(t *testing.T) {
		logger := testutil.Logger(t)
		aclConfig := newACLConfig(nil, logger)
		defer aclConfig.Close()

		filt := buildACLFilter(t, rules(t, true, true), "foo", aclConfig)
		hc := fill()
		filt.filterHealthChecks(&hc)
		require.Len(t, hc, 1, "should not have filtered the check")
	})
}

func TestACL_Enterprise_filterServices(t *testing.T) {
	t.Parallel()
	// Create some services
	fill := func() structs.Services {
		return structs.Services{
			"service1":               []string{},
			"service1-sidecar-proxy": []string{},
			"service2":               []string{},
			"consul":                 []string{},
		}
	}

	fooMeta := acl.EnterpriseMeta{Namespace: "foo"}

	// Try permissive filtering.
	t.Run("AllowAll", func(t *testing.T) {
		filt := New(acl.AllowAll(), testutil.Logger(t))
		services := fill()
		filt.filterServices(services, &fooMeta)
		require.Len(t, services, 4)
	})

	// Try restrictive filtering.
	t.Run("DenyAll", func(t *testing.T) {
		filt := New(acl.DenyAll(), testutil.Logger(t))
		services := fill()
		filt.filterServices(services, &fooMeta)
		require.Empty(t, services)
	})

	// Try restrictive filtering with version 8 enforcement.
	t.Run("wrong-ns", func(t *testing.T) {
		logger := testutil.Logger(t)
		aclConfig := newACLConfig(nil, logger)
		defer aclConfig.Close()

		filt := buildACLFilter(t, `service_prefix "service" { policy = "read" }`, "bar", aclConfig)
		services := fill()
		filt.filterServices(services, &fooMeta)
		require.Empty(t, services)
	})

	t.Run("good", func(t *testing.T) {
		logger := testutil.Logger(t)
		aclConfig := newACLConfig(nil, logger)
		defer aclConfig.Close()

		filt := buildACLFilter(t, `service_prefix "service" { policy = "read" }`, "foo", aclConfig)
		services := fill()
		filt.filterServices(services, &fooMeta)
		expected := []string{"service1", "service1-sidecar-proxy", "service2"}
		require.ElementsMatch(t, maps.SliceOfKeys(services), expected, "should have filtered only `consul")
	})

	t.Run("exported cross-partition", func(t *testing.T) {
		logger := testutil.Logger(t)
		store := state.NewStateStore(nil)
		aclConfig := newACLConfig(aclglue.ServerExportFetcher(func() *state.Store {
			return store
		}), logger)
		defer aclConfig.Close()
		aclConfig.ACLIdentityPartition = "foo"

		require.NoError(t, store.PartitionWrite(1, &pbpartition.Partition{Name: "bar"}))
		conf := structs.ExportedServicesConfigEntry{
			Name: "bar",
			Services: []structs.ExportedService{
				{
					Name: "service1",
					Consumers: []structs.ServiceConsumer{
						{
							Partition: "foo",
						},
					},
				},
			},
			EnterpriseMeta: *structs.DefaultEnterpriseMetaInPartition("bar"),
		}
		require.NoError(t, conf.Normalize())
		require.NoError(t, store.EnsureConfigEntry(1, &conf))

		filt := buildACLFilter(t, `partition "foo" {
			service "anything" { policy = "write" }
		}`, "default", aclConfig)
		services := fill()
		filt.filterServices(services, structs.DefaultEnterpriseMetaInPartition("bar"))
		expected := []string{"service1", "service1-sidecar-proxy"}
		require.ElementsMatch(t, maps.SliceOfKeys(services), expected)
	})
}

func TestACL_Enterprise_filterServiceNodes(t *testing.T) {
	t.Parallel()
	// Create some service nodes.
	fill := func() structs.ServiceNodes {
		return structs.ServiceNodes{
			&structs.ServiceNode{
				Node:           "node1",
				ServiceName:    "web",
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			},
		}
	}

	rules := func(t *testing.T, node, service bool) string {
		nodeStr := ""
		serviceStr := ""

		if node {
			nodeStr = "node1"
		}
		if service {
			serviceStr = "web"
		}
		return serviceReadPolicyWithParams(t, "", nodeStr, serviceStr)
	}

	// Try permissive filtering.
	t.Run("AllowAll", func(t *testing.T) {
		serviceNodes := fill()
		filt := New(acl.AllowAll(), testutil.Logger(t))
		filt.filterServiceNodes(&serviceNodes)
		require.Len(t, serviceNodes, 1, "missing service node")
	})

	// Try restrictive filtering.
	t.Run("DenyAll", func(t *testing.T) {
		serviceNodes := fill()
		filt := New(acl.DenyAll(), testutil.Logger(t))
		filt.filterServiceNodes(&serviceNodes)
		require.Empty(t, serviceNodes, "shouldn't have any health service node")
	})

	// has service but not node privileges should be filtered
	t.Run("no-node-privs", func(t *testing.T) {
		logger := testutil.Logger(t)
		aclConfig := newACLConfig(nil, logger)
		defer aclConfig.Close()

		filt := buildACLFilter(t, rules(t, false, true), "foo", aclConfig)
		serviceNodes := fill()
		filt.filterServiceNodes(&serviceNodes)
		require.Empty(t, serviceNodes, "should have filtered the service node")
	})

	// has node but not service privileges should be filtered
	t.Run("no-service-privs", func(t *testing.T) {
		logger := testutil.Logger(t)
		aclConfig := newACLConfig(nil, logger)
		defer aclConfig.Close()

		filt := buildACLFilter(t, rules(t, true, false), "foo", aclConfig)
		serviceNodes := fill()
		filt.filterServiceNodes(&serviceNodes)
		require.Empty(t, serviceNodes, "should have filtered the service node")
	})

	// has service & node privs but in the wrong namespace
	t.Run("wrong-ns", func(t *testing.T) {
		logger := testutil.Logger(t)
		aclConfig := newACLConfig(nil, logger)
		defer aclConfig.Close()

		filt := buildACLFilter(t, rules(t, true, true), "bar", aclConfig)
		serviceNodes := fill()
		filt.filterServiceNodes(&serviceNodes)
		require.Empty(t, serviceNodes, "should have filtered the service node")
	})

	// has service & node privs but in the wrong namespace
	t.Run("not-filtered", func(t *testing.T) {
		logger := testutil.Logger(t)
		aclConfig := newACLConfig(nil, logger)
		defer aclConfig.Close()

		filt := buildACLFilter(t, rules(t, true, true), "foo", aclConfig)
		serviceNodes := fill()
		filt.filterServiceNodes(&serviceNodes)
		require.Len(t, serviceNodes, 1, "should not have filtered the service node")
	})
}

func TestACL_Enterprise_filterNodeServices(t *testing.T) {
	t.Parallel()
	// Create some node services.
	fill := func() *structs.NodeServices {
		return &structs.NodeServices{
			Node: &structs.Node{
				Node: "node1",
			},
			Services: map[string]*structs.NodeService{
				"web": {
					ID:             "web",
					Service:        "web",
					EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
				},
			},
		}
	}

	rules := func(t *testing.T, node, service bool) string {
		nodeStr := ""
		serviceStr := ""

		if node {
			nodeStr = "node1"
		}
		if service {
			serviceStr = "web"
		}
		return serviceReadPolicyWithParams(t, "", nodeStr, serviceStr)
	}

	// Try permissive filtering.
	t.Run("AllowAll", func(t *testing.T) {
		nodeServices := fill()
		filt := New(acl.AllowAll(), testutil.Logger(t))
		filt.filterNodeServices(&nodeServices)
		require.NotNil(t, nodeServices)
		require.Len(t, nodeServices.Services, 1, "missing node service")
	})

	// Try restrictive filtering.
	t.Run("DenyAll", func(t *testing.T) {
		nodeServices := fill()
		filt := New(acl.DenyAll(), testutil.Logger(t))
		filt.filterNodeServices(&nodeServices)
		require.Nil(t, nodeServices)
	})

	// has service but not node privileges - whole thing should be nullified
	t.Run("no-node-privs", func(t *testing.T) {
		logger := testutil.Logger(t)
		aclConfig := newACLConfig(nil, logger)
		defer aclConfig.Close()

		filt := buildACLFilter(t, rules(t, false, true), "foo", aclConfig)
		nodeServices := fill()
		filt.filterNodeServices(&nodeServices)
		require.Nil(t, nodeServices)
	})

	// has node but not service privileges, only the service should be filtered
	t.Run("no-service-privs", func(t *testing.T) {
		logger := testutil.Logger(t)
		aclConfig := newACLConfig(nil, logger)
		defer aclConfig.Close()

		filt := buildACLFilter(t, rules(t, true, false), "foo", aclConfig)
		nodeServices := fill()
		filt.filterNodeServices(&nodeServices)
		require.NotNil(t, nodeServices)
		require.Empty(t, nodeServices.Services, "should have filtered the node service")
	})

	// has service & node privs but in the wrong namespace
	t.Run("wrong-ns", func(t *testing.T) {
		logger := testutil.Logger(t)
		aclConfig := newACLConfig(nil, logger)
		defer aclConfig.Close()

		filt := buildACLFilter(t, rules(t, true, true), "bar", aclConfig)
		nodeServices := fill()
		filt.filterNodeServices(&nodeServices)
		// because of node:read in the bar namespace the node will still be returned
		require.NotNil(t, nodeServices)
		// but all the services will be filtered
		require.Empty(t, nodeServices.Services, "should have filtered the node service")
	})

	// has service & node privs but in the wrong namespace
	t.Run("not-filtered", func(t *testing.T) {
		logger := testutil.Logger(t)
		aclConfig := newACLConfig(nil, logger)
		defer aclConfig.Close()

		filt := buildACLFilter(t, rules(t, true, true), "foo", aclConfig)
		nodeServices := fill()
		filt.filterNodeServices(&nodeServices)
		require.NotNil(t, nodeServices)
		require.Len(t, nodeServices.Services, 1, "should not have filtered the node service")
	})
}

func TestACL_Enterprise_filterCheckServiceNodes(t *testing.T) {
	t.Parallel()
	// Create some nodes.
	fill := func() structs.CheckServiceNodes {
		return structs.CheckServiceNodes{
			structs.CheckServiceNode{
				Node: &structs.Node{
					Node: "node1",
				},
				Service: &structs.NodeService{
					ID:             "web",
					Service:        "web",
					EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
				},
				Checks: structs.HealthChecks{
					&structs.HealthCheck{
						Node:           "node1",
						CheckID:        "check1",
						ServiceName:    "web",
						EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
					},
				},
			},
		}
	}

	rules := func(t *testing.T, node, service bool) string {
		nodeStr := ""
		serviceStr := ""

		if node {
			nodeStr = "node1"
		}
		if service {
			serviceStr = "web"
		}
		return serviceReadPolicyWithParams(t, "", nodeStr, serviceStr)
	}

	// Try permissive filtering.
	t.Run("AllowAll", func(t *testing.T) {
		checkServiceNodes := fill()
		filt := New(acl.AllowAll(), testutil.Logger(t))
		filt.filterCheckServiceNodes(&checkServiceNodes)
		require.Len(t, checkServiceNodes, 1, "missing check service node")
	})

	// Try restrictive filtering.
	t.Run("DenyAll", func(t *testing.T) {
		checkServiceNodes := fill()
		filt := New(acl.DenyAll(), testutil.Logger(t))
		filt.filterCheckServiceNodes(&checkServiceNodes)
		require.Empty(t, checkServiceNodes)
	})

	// has service but not node privileges - whole thing should be nullified
	t.Run("no-node-privs", func(t *testing.T) {
		logger := testutil.Logger(t)
		aclConfig := newACLConfig(nil, logger)
		defer aclConfig.Close()

		filt := buildACLFilter(t, rules(t, false, true), "foo", aclConfig)
		checkServiceNodes := fill()
		filt.filterCheckServiceNodes(&checkServiceNodes)
		require.Empty(t, checkServiceNodes, "should have filtered it")
	})

	// has node but not service privileges, only the service should be filtered
	t.Run("no-service-privs", func(t *testing.T) {
		logger := testutil.Logger(t)
		aclConfig := newACLConfig(nil, logger)
		defer aclConfig.Close()

		filt := buildACLFilter(t, rules(t, true, false), "foo", aclConfig)
		checkServiceNodes := fill()
		filt.filterCheckServiceNodes(&checkServiceNodes)
		require.Empty(t, checkServiceNodes, "should have filtered the check service node")
	})

	// has service & node privs but in the wrong namespace
	t.Run("wrong-ns", func(t *testing.T) {
		logger := testutil.Logger(t)
		aclConfig := newACLConfig(nil, logger)
		defer aclConfig.Close()

		filt := buildACLFilter(t, rules(t, true, true), "bar", aclConfig)
		checkServiceNodes := fill()
		filt.filterCheckServiceNodes(&checkServiceNodes)
		require.Empty(t, checkServiceNodes, "should have filtered the check service node")
	})

	// has service & node privs but in the wrong namespace
	t.Run("not-filtered", func(t *testing.T) {
		logger := testutil.Logger(t)
		aclConfig := newACLConfig(nil, logger)
		defer aclConfig.Close()

		filt := buildACLFilter(t, rules(t, true, true), "foo", aclConfig)
		checkServiceNodes := fill()
		filt.filterCheckServiceNodes(&checkServiceNodes)
		require.Len(t, checkServiceNodes, 1, "should not have filtered the check service node")
	})
}

func TestACL_Enterprise_filterCoordinates(t *testing.T) {
	t.Parallel()

	// Create some coordinates.
	newCoords := func() structs.Coordinates {
		return structs.Coordinates{
			&structs.Coordinate{
				Node:  "node1",
				Coord: coordinate.NewCoordinate(coordinate.DefaultConfig()),
			},
			&structs.Coordinate{
				Node:  "node2",
				Coord: coordinate.NewCoordinate(coordinate.DefaultConfig()),
			},
			&structs.Coordinate{
				Node:      "node1",
				Coord:     coordinate.NewCoordinate(coordinate.DefaultConfig()),
				Partition: "foo",
			},
			&structs.Coordinate{
				Node:      "node3",
				Coord:     coordinate.NewCoordinate(coordinate.DefaultConfig()),
				Partition: "foo",
			},
			&structs.Coordinate{
				Node:      "node2",
				Coord:     coordinate.NewCoordinate(coordinate.DefaultConfig()),
				Partition: "bar",
			},
			&structs.Coordinate{
				Node:      "node4",
				Coord:     coordinate.NewCoordinate(coordinate.DefaultConfig()),
				Partition: "bar",
			},
		}
	}

	stringify := func(coords structs.Coordinates) []string {
		var out []string
		for _, c := range coords {
			out = append(out, fmt.Sprintf("%s/%s/%s", c.PartitionOrDefault(), c.Node, c.Segment))
		}
		sort.Strings(out)
		return out
	}

	type testcase struct {
		authz          acl.Authorizer
		policy         string
		tokenPartition string
		expect         []string
	}

	cases := map[string]testcase{
		"allow all": {
			authz: acl.AllowAll(),
			expect: []string{
				"bar/node2/",
				"bar/node4/",
				"default/node1/",
				"default/node2/",
				"foo/node1/",
				"foo/node3/",
			},
		},
		"deny all": {
			authz:  acl.DenyAll(),
			expect: nil,
		},
		"only foo with default deny": {
			authz:  acl.DenyAll(),
			policy: ` partition "foo" { node_prefix "" { policy = "read" } } `,
			expect: []string{
				"foo/node1/",
				"foo/node3/",
			},
		},
		"only default with default deny": {
			authz:  acl.DenyAll(),
			policy: ` partition "default" { node_prefix "" { policy = "read" } } `,
			expect: []string{
				"default/node1/",
				"default/node2/",
			},
		},
		"only foo with default deny via partitioned token": {
			authz:          acl.DenyAll(),
			policy:         ` node_prefix "" { policy = "read" } `,
			tokenPartition: "foo",
			expect: []string{
				"foo/node1/",
				"foo/node3/",
			},
		},
		"only default with default deny via partitioned token": {
			authz:          acl.DenyAll(),
			policy:         ` node_prefix "" { policy = "read" } `,
			tokenPartition: "default",
			expect: []string{
				"default/node1/",
				"default/node2/",
			},
		},
		"only one node in a partition": {
			authz:  acl.DenyAll(),
			policy: ` partition "foo" { node "node3" { policy = "read" } } `,
			expect: []string{
				"foo/node3/",
			},
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if tc.policy != "" {
				aclConfig := &acl.Config{
					WildcardName: "*",
					EnterpriseConfig: acl.EnterpriseConfig{
						DefaultNamespaceName:  "default",
						WildcardNamespaceName: "*",
						DefaultPartitionName:  "default",
					},
				}
				entPolicyMeta := &acl.EnterprisePolicyMeta{
					Partition: tc.tokenPartition,
				}

				policy, err := acl.NewPolicyFromSource(tc.policy, aclConfig, entPolicyMeta)
				require.NoError(t, err)
				perms, err := acl.NewPolicyAuthorizerWithDefaults(tc.authz, []*acl.Policy{policy}, aclConfig)
				require.NoError(t, err)
				tc.authz = perms
			}
			filt := New(tc.authz, testutil.Logger(t))

			coords := newCoords()
			filt.filterCoordinates(&coords)

			require.Equal(t, tc.expect, stringify(coords))
		})
	}
}

func TestACL_Enterprise_filterNodeDump(t *testing.T) {
	t.Parallel()
	// Create a node dump.
	fill := func() structs.NodeDump {
		return structs.NodeDump{
			&structs.NodeInfo{
				Node: "node1",
				Services: []*structs.NodeService{
					{
						ID:             "web",
						Service:        "web",
						EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
					},
				},
				Checks: []*structs.HealthCheck{
					{
						Node:           "node1",
						CheckID:        "check1",
						ServiceName:    "web",
						EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
					},
				},
			},
		}
	}

	rules := func(t *testing.T, node, service bool) string {
		nodeStr := ""
		serviceStr := ""

		if node {
			nodeStr = "node1"
		}
		if service {
			serviceStr = "web"
		}
		return serviceReadPolicyWithParams(t, "", nodeStr, serviceStr)
	}

	// Try permissive filtering.
	t.Run("AllowAll", func(t *testing.T) {
		nd := fill()
		filt := New(acl.AllowAll(), testutil.Logger(t))
		filt.filterNodeDump(&nd)
		require.Len(t, nd, 1, "missing check service node")
	})

	// Try restrictive filtering.
	t.Run("DenyAll", func(t *testing.T) {
		nd := fill()
		filt := New(acl.DenyAll(), testutil.Logger(t))
		filt.filterNodeDump(&nd)
		require.Empty(t, nd)
	})

	// has service but not node privileges - whole thing should be nullified
	t.Run("no-node-privs", func(t *testing.T) {
		logger := testutil.Logger(t)
		aclConfig := newACLConfig(nil, logger)
		defer aclConfig.Close()

		filt := buildACLFilter(t, rules(t, false, true), "foo", aclConfig)
		nd := fill()
		filt.filterNodeDump(&nd)
		require.Empty(t, nd, "should have filtered it")
	})

	// has node but not service privileges, only the service should be filtered
	t.Run("no-service-privs", func(t *testing.T) {
		logger := testutil.Logger(t)
		aclConfig := newACLConfig(nil, logger)
		defer aclConfig.Close()

		filt := buildACLFilter(t, rules(t, true, false), "foo", aclConfig)
		nd := fill()
		filt.filterNodeDump(&nd)
		require.Len(t, nd, 1, "should not have filtered the node")
		require.Empty(t, nd[0].Services, "should have filtered the services")
		require.Empty(t, nd[0].Checks, "should have filtered the checks")
	})

	// has service & node privs but in the wrong namespace
	t.Run("wrong-ns", func(t *testing.T) {
		logger := testutil.Logger(t)
		aclConfig := newACLConfig(nil, logger)
		defer aclConfig.Close()

		filt := buildACLFilter(t, rules(t, true, true), "bar", aclConfig)
		nd := fill()
		filt.filterNodeDump(&nd)
		// can still se the node because having node:read in any ns allows it
		require.Len(t, nd, 1, "should not have filtered the node")
		require.Empty(t, nd[0].Services, "should have filtered the services")
		require.Empty(t, nd[0].Checks, "should have filtered the checks")
	})

	// has service & node privs but in the wrong namespace
	t.Run("not-filtered", func(t *testing.T) {
		logger := testutil.Logger(t)
		aclConfig := newACLConfig(nil, logger)
		defer aclConfig.Close()

		filt := buildACLFilter(t, rules(t, true, true), "foo", aclConfig)
		nd := fill()
		filt.filterNodeDump(&nd)
		require.Len(t, nd, 1, "should not have filtered the node")
		require.Len(t, nd[0].Services, 1, "should not have filtere the services")
		require.Len(t, nd[0].Checks, 1, "should not have filtere the checks")
	})
}

func buildACLFilter(t *testing.T, rules, nsName string, aclConfig *acl.Config) *Filter {
	return New(buildAuthz(t, rules, nsName, aclConfig), testutil.Logger(t))
}

func newACLConfig(p acl.ExportFetcher, logger hclog.Logger) *acl.Config {
	return &acl.Config{
		WildcardName: structs.WildcardSpecifier,
		EnterpriseConfig: acl.EnterpriseConfig{
			DefaultNamespaceName:  pbnamespace.DefaultName,
			WildcardNamespaceName: pbnamespace.WildcardName,
			DefaultPartitionName:  pbpartition.DefaultName,
			Sentinel:              sentinel.New(logger),
			ExportFetcher:         p,
		},
	}
}

func buildAuthz(t *testing.T, rules, nsName string, aclConfig *acl.Config) acl.Authorizer {
	policy, err := acl.NewPolicyFromSource(rules, aclConfig, &acl.EnterprisePolicyMeta{Namespace: nsName})
	require.NoError(t, err)

	authz, err := acl.NewPolicyAuthorizerWithDefaults(acl.DenyAll(), []*acl.Policy{policy}, aclConfig)
	require.NoError(t, err)

	return authz
}

func serviceReadPolicyWithParams(t *testing.T, nsName, node, service string) string {
	var buf bytes.Buffer

	var rules []ruleInfo

	if node != "" {
		rules = append(rules, ruleInfo{Resource: "node", Segment: node, Policy: "read"})
	}
	if service != "" {
		rules = append(rules, ruleInfo{Resource: "service", Segment: service, Policy: "read"})
	}

	err := aclRulesTpl.Execute(&buf, []nsRules{{Name: nsName, Rules: rules}})
	require.NoError(t, err)

	return buf.String()
}

var aclRulesTpl = template.Must(template.New("ACL Rules").Parse(`
{{range .}}
	{{if ne .Name ""}}
		namespace "{{ .Name }}" {
	{{end}}

	{{range .Rules}}
		{{if ne .Segment "" }}
			{{ .Resource }} "{{ .Segment }}" {
				policy = "{{ .Policy }}"
			}
		{{else}}
			{{ .Resource }} = "{{ .Policy }}"
		{{end}}
	{{end}}

	{{if ne .Name ""}}
		}
	{{end}}
{{end}}
`))

type ruleInfo struct {
	Resource string
	Segment  string
	Policy   string
}

type nsRules struct {
	Name  string
	Rules []ruleInfo
}
