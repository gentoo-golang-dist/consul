//go:build consulent

package state

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/private/pbnamespace"
	"github.com/hashicorp/consul/proto/private/pbpartition"
)

// TODO(partitions): add more cases for cross partition but same namespace situations
// TODO(partitions): add node usage split

func TestStateStore_Usage_NodeUsage_Enterprise(t *testing.T) {
	maybeSkipEntTest(t)
	t.Parallel()

	type testcase struct {
		createAnyPartitions bool
		expectEmpty         map[string]int
		expectFull          map[string]int
	}

	run := func(t *testing.T, tc testcase) {
		s := testStateStore(t)

		if tc.createAnyPartitions {
			require.NoError(t, s.PartitionWrite(1, &pbpartition.Partition{Name: pbpartition.DefaultName}))
			require.NoError(t, s.PartitionWrite(1, &pbpartition.Partition{Name: "foo"}))
			require.NoError(t, s.PartitionWrite(1, &pbpartition.Partition{Name: "bar"}))
		}

		// No nodes have been registered, and thus no usage entry exists
		idx, usage, err := s.NodeUsage()
		require.NoError(t, err)
		require.Equal(t, uint64(0), idx)
		require.Equal(t, 0, usage.Nodes)
		require.Equal(t, tc.expectEmpty, usage.PartitionNodes)

		testRegisterNode(t, s, 0, "node1")
		testRegisterNode(t, s, 1, "node2")

		idx, usage, err = s.NodeUsage()
		require.NoError(t, err)
		require.Equal(t, uint64(1), idx)
		require.Equal(t, 2, usage.Nodes, 2)
		require.Equal(t, tc.expectFull, usage.PartitionNodes)
	}

	cases := map[string]testcase{
		"no partitions": {
			createAnyPartitions: false,
			expectEmpty: map[string]int{
				"default": 0,
			},
			expectFull: map[string]int{
				"default": 2,
			},
		},
		"with partitions": {
			createAnyPartitions: true,
			expectEmpty: map[string]int{
				"default": 0,
				"foo":     0,
				"bar":     0,
			},
			expectFull: map[string]int{
				"default": 2,
				"foo":     0,
				"bar":     0,
			},
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			run(t, tc)
		})
	}
}

func TestStateStore_Usage_NodeUsage_Delete_Enterprise(t *testing.T) {
	s := testStateStore(t)

	testRegisterNode(t, s, 0, "node1")
	testRegisterNode(t, s, 1, "node2")

	idx, usage, err := s.NodeUsage()
	require.NoError(t, err)
	require.Equal(t, uint64(1), idx)
	require.Equal(t, 2, usage.Nodes)

	require.NoError(t, s.DeleteNode(2, "node2", nil, ""))
	idx, usage, err = s.NodeUsage()
	require.NoError(t, err)
	require.Equal(t, uint64(2), idx)
	require.Equal(t, 1, usage.Nodes)
}

func TestStateStore_Usage_PeeringUsage_Enterprise(t *testing.T) {
	maybeSkipEntTest(t)
	t.Parallel()

	type testcase struct {
		createAnyPartitions bool
		expectEmpty         map[string]int
		expectFull          map[string]int
	}

	run := func(t *testing.T, tc testcase) {
		s := testStateStore(t)

		if tc.createAnyPartitions {
			require.NoError(t, s.PartitionWrite(1, &pbpartition.Partition{Name: pbpartition.DefaultName}))
			require.NoError(t, s.PartitionWrite(1, &pbpartition.Partition{Name: "foo"}))
			require.NoError(t, s.PartitionWrite(1, &pbpartition.Partition{Name: "bar"}))
		}

		// No nodes have been registered, and thus no usage entry exists
		idx, usage, err := s.PeeringUsage()
		require.NoError(t, err)
		require.Equal(t, uint64(0), idx)
		require.Equal(t, 0, usage.Peerings)
		require.Equal(t, tc.expectEmpty, usage.PartitionPeerings)

		if tc.createAnyPartitions {
			testRegisterPeeringWithPartition(t, s, 0, "test-peering1", pbpartition.DefaultName)
			testRegisterPeeringWithPartition(t, s, 1, "test-peering2", pbpartition.DefaultName)
			testRegisterPeeringWithPartition(t, s, 2, "test-peering3", "bar")
		} else {
			testRegisterPeering(t, s, 0, "test-peering1")
			testRegisterPeering(t, s, 1, "test-peering2")
			testRegisterPeering(t, s, 2, "test-peering3")
		}

		idx, usage, err = s.PeeringUsage()
		require.NoError(t, err)
		require.Equal(t, uint64(2), idx)
		require.Equal(t, 3, usage.Peerings, 3)
		require.Equal(t, tc.expectFull, usage.PartitionPeerings)
	}

	cases := map[string]testcase{
		"no partitions": {
			createAnyPartitions: false,
			expectEmpty: map[string]int{
				"default": 0,
			},
			expectFull: map[string]int{
				"default": 3,
			},
		},
		"with partitions": {
			createAnyPartitions: true,
			expectEmpty: map[string]int{
				"default": 0,
				"foo":     0,
				"bar":     0,
			},
			expectFull: map[string]int{
				"default": 2,
				"bar":     1,
				"foo":     0,
			},
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			run(t, tc)
		})
	}
}

func TestStateStore_Usage_PeeringUsage_Delete_Enterprise(t *testing.T) {
	s := testStateStore(t)

	testRegisterPeering(t, s, 0, "test-peering1")
	peering2 := testRegisterPeering(t, s, 1, "test-peering2")

	idx, usage, err := s.PeeringUsage()
	require.NoError(t, err)
	require.Equal(t, uint64(1), idx)
	require.Equal(t, 2, usage.Peerings)

	require.NoError(t, s.PeeringTerminateByID(2, peering2.ID))
	idx, usage, err = s.PeeringUsage()
	require.NoError(t, err)
	require.Equal(t, uint64(2), idx)
	require.Equal(t, 2, usage.Peerings)
}

func TestStateStore_Usage_ServiceUsage_Enterprise(t *testing.T) {
	maybeSkipEntTest(t)
	t.Parallel()

	type testcase struct {
		createAnyPartitions     bool
		expectServices          map[string]map[string]int
		expectInstances         map[string]map[string]int
		expectBillableInstances map[string]map[string]int
	}

	run := func(t *testing.T, tc testcase) {
		s := testStateStore(t)

		if tc.createAnyPartitions {
			require.NoError(t, s.writeTestEntMeta())
		} else {
			require.NoError(t, s.writeTestEntMetaNoPartitions())
		}
		require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo"}, true))
		require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "bar"}, true))
		require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "baz"}, true))

		testRegisterNode(t, s, 0, "node1")
		testRegisterNode(t, s, 1, "node2")
		testRegisterService(t, s, 2, "node1", "service1")
		testRegisterService(t, s, 3, "node2", "service1")
		testRegisterService(t, s, 4, "node2", "service2")

		registerNodeAndNamepacedService(t, s, 5, "node3", "foo", "redis", "redis1", false)
		registerNodeAndNamepacedService(t, s, 6, "node3", "bar", "db", "db1", true)

		idx, usage, err := s.ServiceUsage(nil, true)
		require.NoError(t, err)
		require.Equal(t, uint64(6), idx)
		require.Equal(t, 5, usage.Services)
		require.Equal(t, 6, usage.ServiceInstances)
		require.Equal(t, tc.expectServices, usage.PartitionNamespaceServices)
		require.Equal(t, tc.expectInstances, usage.PartitionNamespaceServiceInstances)
		require.Equal(t, tc.expectBillableInstances, usage.PartitionNamespaceBillableServiceInstances)
	}

	cases := map[string]testcase{
		"no partitions": {
			createAnyPartitions: false,
			expectServices: map[string]map[string]int{
				"default": {
					"foo":     1,
					"bar":     2,
					"baz":     0,
					"default": 2,
				},
			},
			expectInstances: map[string]map[string]int{
				"default": {
					"foo":     1,
					"bar":     2,
					"baz":     0,
					"default": 3,
				},
			},
			expectBillableInstances: map[string]map[string]int{
				"default": {
					"foo":     1,
					"bar":     1,
					"baz":     0,
					"default": 3,
				},
			},
		},
		"with partitions": {
			createAnyPartitions: true,
			expectServices: map[string]map[string]int{
				"default": {
					"foo":     1,
					"bar":     2,
					"baz":     0,
					"default": 2,
				},
				"foo-part": {
					"default": 0,
					"foo":     0,
				},
			},
			expectInstances: map[string]map[string]int{
				"default": {
					"foo":     1,
					"bar":     2,
					"baz":     0,
					"default": 3,
				},
				"foo-part": {
					"default": 0,
					"foo":     0,
				},
			},
			expectBillableInstances: map[string]map[string]int{
				"default": {
					"foo":     1,
					"bar":     1,
					"baz":     0,
					"default": 3,
				},
				"foo-part": {
					"default": 0,
					"foo":     0,
				},
			},
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			run(t, tc)
		})
	}
}

func TestStateStore_Usage_Restore_Enterprise(t *testing.T) {
	maybeSkipEntTest(t)
	t.Parallel()

	s := testStateStore(t)

	restore := s.Restore()
	restore.Partition(&pbpartition.Partition{Name: pbpartition.DefaultName})
	restore.Registration(9, &structs.RegisterRequest{
		Node: "test-node",
		Service: &structs.NodeService{
			ID:      "mysql",
			Service: "mysql",
			Port:    8080,
			Address: "198.18.0.2",
		},
	})
	restore.Namespace(&pbnamespace.Namespace{Name: "default"})
	require.NoError(t, restore.Commit())

	idx, nodeUsage, err := s.NodeUsage()
	require.NoError(t, err)
	require.Equal(t, uint64(9), idx)
	require.Equal(t, 1, nodeUsage.Nodes)

	idx, usage, err := s.ServiceUsage(nil, true)
	require.NoError(t, err)
	require.Equal(t, idx, uint64(9))
	require.Equal(t, 1, usage.Services)
	require.Equal(t, 1, usage.ServiceInstances)
	require.Equal(t, map[string]map[string]int{
		"default": {
			"default": 1,
		},
	}, usage.PartitionNamespaceServices)
	require.Equal(t, map[string]map[string]int{
		"default": {
			"default": 1,
		},
	}, usage.PartitionNamespaceServiceInstances)
	require.Equal(t, map[string]map[string]int{
		"default": {
			"default": 1,
		},
	}, usage.PartitionNamespaceBillableServiceInstances)
}

func TestStateStore_Usage_Deregister_Enterprise(t *testing.T) {
	maybeSkipEntTest(t)
	t.Parallel()

	s := testStateStore(t)

	require.NoError(t, s.writeTestEntMeta())
	require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo"}, true))
	require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "bar"}, true))

	barMeta := &acl.EnterpriseMeta{Namespace: "bar"}

	testRegisterNode(t, s, 0, "node1")
	testRegisterNode(t, s, 1, "node2")
	testRegisterService(t, s, 2, "node1", "service1")
	testRegisterService(t, s, 3, "node2", "service1")
	testRegisterService(t, s, 4, "node2", "service2")

	registerNodeAndNamepacedService(t, s, 5, "node3", "foo", "redis", "redis1", false)
	registerNodeAndNamepacedService(t, s, 6, "node3", "bar", "cache", "cache1", false)
	registerNodeAndNamepacedService(t, s, 7, "node3", "bar", "db", "db1", false)
	registerNodeAndNamepacedService(t, s, 8, "node4", "bar", "db", "db2", true)

	idx, usage, err := s.ServiceUsage(nil, true)
	require.NoError(t, err)
	require.Equal(t, idx, uint64(8), idx)
	require.Equal(t, 6, usage.Services)
	require.Equal(t, 8, usage.ServiceInstances)
	require.Equal(t, map[string]map[string]int{
		"default": {
			"foo":     1,
			"bar":     3,
			"default": 2,
		},
		"foo-part": {
			"default": 0,
			"foo":     0,
		},
	}, usage.PartitionNamespaceServices)
	require.Equal(t, map[string]map[string]int{
		"default": {
			"foo":     1,
			"bar":     4,
			"default": 3,
		},
		"foo-part": {
			"default": 0,
			"foo":     0,
		},
	}, usage.PartitionNamespaceServiceInstances)
	require.Equal(t, map[string]map[string]int{
		"default": {
			"foo":     1,
			"bar":     3,
			"default": 3,
		},
		"foo-part": {
			"default": 0,
			"foo":     0,
		},
	}, usage.PartitionNamespaceBillableServiceInstances)

	// Deregister one instance of db
	require.NoError(t, s.DeleteService(9, "node3", "db1", barMeta, ""))

	// Deregister the ONLY instance of service2
	require.NoError(t, s.DeleteService(10, "node2", "service2", nil, ""))

	idx, usage, err = s.ServiceUsage(nil, true)
	require.NoError(t, err)
	require.Equal(t, uint64(10), idx)
	require.Equal(t, 5, usage.Services)
	require.Equal(t, 6, usage.ServiceInstances)
	require.Equal(t, map[string]map[string]int{
		"default": {
			"foo":     1,
			"bar":     3,
			"default": 1,
		},
		"foo-part": {
			"default": 0,
			"foo":     0,
		},
	}, usage.PartitionNamespaceServices)
	require.Equal(t, map[string]map[string]int{
		"default": {
			"foo":     1,
			"bar":     3,
			"default": 2,
		},
		"foo-part": {
			"default": 0,
			"foo":     0,
		},
	}, usage.PartitionNamespaceServiceInstances)
	require.Equal(t, map[string]map[string]int{
		"default": {
			"foo":     1,
			"bar":     2,
			"default": 2,
		},
		"foo-part": {
			"default": 0,
			"foo":     0,
		},
	}, usage.PartitionNamespaceBillableServiceInstances)
}

func TestStateStore_Usage_ServiceUsage_updateService_Enterprise(t *testing.T) {
	maybeSkipEntTest(t)
	t.Parallel()

	s := testStateStore(t)

	require.NoError(t, s.writeTestEntMeta())
	require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo"}, true))
	require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "bar"}, true))

	registerNodeAndNamepacedService(t, s, 5, "node1", "foo", "redis", "redis", false)
	registerNodeAndNamepacedService(t, s, 6, "node1", "bar", "cache", "cache1", false)
	registerNodeAndNamepacedService(t, s, 7, "node1", "bar", "cache", "cache2", false)
	registerNodeAndNamepacedService(t, s, 8, "node1", "bar", "db", "db", true)

	idx, usage, err := s.ServiceUsage(nil, true)
	require.NoError(t, err)
	require.Equal(t, uint64(8), idx)
	require.Equal(t, 4, usage.Services)
	require.Equal(t, 5, usage.ServiceInstances)
	require.Equal(t, map[string]map[string]int{
		"default": {"foo": 1,
			"bar":     3,
			"default": 0,
		},
		"foo-part": {
			"default": 0,
			"foo":     0,
		},
	}, usage.PartitionNamespaceServices)
	require.Equal(t, map[string]map[string]int{
		"default": {"foo": 1,
			"bar":     4,
			"default": 0,
		},
		"foo-part": {
			"default": 0,
			"foo":     0,
		},
	}, usage.PartitionNamespaceServiceInstances)
	require.Equal(t, map[string]map[string]int{
		"default": {"foo": 1,
			"bar":     3,
			"default": 0,
		},
		"foo-part": {
			"default": 0,
			"foo":     0,
		},
	}, usage.PartitionNamespaceBillableServiceInstances)

	// Create a new service "new-redis"
	registerNodeAndNamepacedService(t, s, 9, "node1", "foo", "new-redis", "redis", false)
	idx, usage, err = s.ServiceUsage(nil, true)
	require.NoError(t, err)
	require.Equal(t, uint64(9), idx)
	require.Equal(t, 4, usage.Services)
	require.Equal(t, 5, usage.ServiceInstances)
	require.Equal(t, map[string]map[string]int{
		"default": {
			"foo":     1,
			"bar":     3,
			"default": 0,
		},
		"foo-part": {
			"default": 0,
			"foo":     0,
		},
	}, usage.PartitionNamespaceServices)
	require.Equal(t, map[string]map[string]int{
		"default": {
			"foo":     1,
			"bar":     4,
			"default": 0,
		},
		"foo-part": {
			"default": 0,
			"foo":     0,
		},
	}, usage.PartitionNamespaceServiceInstances)
	require.Equal(t, map[string]map[string]int{
		"default": {
			"foo":     1,
			"bar":     3,
			"default": 0,
		},
		"foo-part": {
			"default": 0,
			"foo":     0,
		},
	}, usage.PartitionNamespaceBillableServiceInstances)

	// Create a new service "new-cache"
	registerNodeAndNamepacedService(t, s, 10, "node1", "bar", "new-cache", "cache2", false)
	idx, usage, err = s.ServiceUsage(nil, true)
	require.NoError(t, err)
	require.Equal(t, uint64(10), idx)
	require.Equal(t, 5, usage.Services)
	require.Equal(t, 5, usage.ServiceInstances)
	require.Equal(t, map[string]map[string]int{
		"default": {
			"foo":     1,
			"bar":     4,
			"default": 0,
		},
		"foo-part": {
			"default": 0,
			"foo":     0,
		},
	}, usage.PartitionNamespaceServices)
	require.Equal(t, map[string]map[string]int{
		"default": {
			"foo":     1,
			"bar":     4,
			"default": 0,
		},
		"foo-part": {
			"default": 0,
			"foo":     0,
		},
	}, usage.PartitionNamespaceServiceInstances)
	require.Equal(t, map[string]map[string]int{
		"default": {
			"foo":     1,
			"bar":     3,
			"default": 0,
		},
		"foo-part": {
			"default": 0,
			"foo":     0,
		},
	}, usage.PartitionNamespaceBillableServiceInstances)
}

func registerNodeAndNamepacedService(
	t *testing.T,
	s *Store,
	idx uint64,
	nodeName, namespace, serviceName, serviceID string, connectProxy bool,
) {
	nodeID := makeRandomNodeID(t)
	req := &structs.RegisterRequest{
		ID:      nodeID,
		Node:    nodeName,
		Address: "1.2.3.4",
		Service: &structs.NodeService{
			ID:             serviceID,
			Service:        serviceName,
			Port:           8080,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: namespace},
		},
	}

	require.NoError(t, s.EnsureRegistration(idx, req))

	if connectProxy {
		req := &structs.RegisterRequest{
			ID:      nodeID,
			Node:    nodeName,
			Address: "1.2.3.4",
			Service: &structs.NodeService{
				ID:             fmt.Sprintf("%s-connect-proxy", serviceID),
				Service:        fmt.Sprintf("%s-connect-proxy", serviceName),
				Port:           8080,
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: namespace},
				Kind:           structs.ServiceKindConnectProxy,
				Connect:        structs.ServiceConnect{},
			},
		}
		require.NoError(t, s.EnsureRegistration(idx, req))
	}
}

func TestStateStore_Usage_KV_Enterprise(t *testing.T) {
	maybeSkipEntTest(t)
	t.Parallel()

	s := testStateStore(t)

	require.NoError(t, s.writeTestEntMeta())
	require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo"}, true))
	require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "bar"}, true))
	require.NoError(t, s.PartitionWrite(2, &pbpartition.Partition{Name: "p1"}))
	require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo", Partition: "p1"}, true))

	// we're only expecting namespace counts: default=5, foo=4, bar=0
	testSetKey(t, s, 3, "a", "", nil)
	testSetKey(t, s, 4, "b", "", nil)
	testSetKey(t, s, 5, "c", "", nil)
	testSetKey(t, s, 6, "foo-a", "", &acl.EnterpriseMeta{Namespace: "foo"})
	testSetKey(t, s, 7, "foo-b", "", &acl.EnterpriseMeta{Namespace: "foo"})
	testSetKey(t, s, 8, "p1-a", "", &acl.EnterpriseMeta{Partition: "p1"})
	testSetKey(t, s, 9, "p1-b", "", &acl.EnterpriseMeta{Partition: "p1"})
	testSetKey(t, s, 10, "p1-foo-a", "", &acl.EnterpriseMeta{Partition: "p1", Namespace: "foo"})
	testSetKey(t, s, 11, "p1-foo-b", "", &acl.EnterpriseMeta{Partition: "p1", Namespace: "foo"})
	require.NoError(t, s.KVSDelete(12, "foo", &acl.EnterpriseMeta{Namespace: "bar"}))

	idx, usage, err := s.KVUsage()
	require.NoError(t, err)
	require.Equal(t, uint64(11), idx)
	require.Equal(t, 9, usage.KVCount)
	require.Equal(t, map[string]map[string]int{
		"default": {
			"default": 3,
			"foo":     2,
			"bar":     0,
		},
		"foo-part": {
			"default": 0,
			"foo":     0,
		},
		"p1": {
			"default": 2,
			"foo":     2,
		},
	}, usage.PartitionNamespaceKV)
}

func TestStateStore_Usage_Connect_Enterprise(t *testing.T) {
	maybeSkipEntTest(t)
	t.Parallel()

	type testcase struct {
		createAnyPartitions bool
	}

	dropKeys := func(onlyKeepDefault bool, m map[string]map[string]map[string]int) map[string]map[string]map[string]int {
		if onlyKeepDefault {
			return map[string]map[string]map[string]int{
				pbpartition.DefaultName: m[pbpartition.DefaultName],
			}
		}
		return m
	}

	run := func(t *testing.T, tc testcase) {
		s := testStateStore(t)

		if tc.createAnyPartitions {
			require.NoError(t, s.writeTestEntMeta())
		} else {
			require.NoError(t, s.writeTestEntMetaNoPartitions())
		}
		require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo"}, true))
		require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "bar"}, true))

		registerNodeAndNamepacedService(t, s, 5, "node1", "foo", "redis", "redis", false)
		registerNodeAndNamepacedService(t, s, 6, "node1", "bar", "cache", "cache1", false)
		registerNodeAndNamepacedService(t, s, 7, "node1", "bar", "cache", "cache2", false)

		t.Run("no connect entries", func(t *testing.T) {
			idx, usage, err := s.ServiceUsage(nil, true)
			require.NoError(t, err)
			require.Equal(t, uint64(7), idx)
			require.Equal(t, map[string]int{
				"api-gateway":         0,
				"connect-native":      0,
				"connect-proxy":       0,
				"ingress-gateway":     0,
				"mesh-gateway":        0,
				"terminating-gateway": 0,
			}, usage.ConnectServiceInstances)
			require.Equal(t, dropKeys(!tc.createAnyPartitions, map[string]map[string]map[string]int{
				"default": {
					"foo": {
						"api-gateway":         0,
						"connect-native":      0,
						"connect-proxy":       0,
						"ingress-gateway":     0,
						"mesh-gateway":        0,
						"terminating-gateway": 0,
					},
					"bar": {
						"api-gateway":         0,
						"connect-native":      0,
						"connect-proxy":       0,
						"ingress-gateway":     0,
						"mesh-gateway":        0,
						"terminating-gateway": 0,
					},
					"default": {
						"api-gateway":         0,
						"connect-native":      0,
						"connect-proxy":       0,
						"ingress-gateway":     0,
						"mesh-gateway":        0,
						"terminating-gateway": 0,
					},
				},
				"foo-part": {
					"foo": {
						"api-gateway":         0,
						"connect-native":      0,
						"connect-proxy":       0,
						"ingress-gateway":     0,
						"mesh-gateway":        0,
						"terminating-gateway": 0,
					},
					"default": {
						"api-gateway":         0,
						"connect-native":      0,
						"connect-proxy":       0,
						"ingress-gateway":     0,
						"mesh-gateway":        0,
						"terminating-gateway": 0,
					},
				},
			}), usage.PartitionNamespaceConnectServiceInstances)
		})

		t.Run("1 connect service in foo namespace", func(t *testing.T) {
			// Create a new connect service "new-redis"
			registerNodeAndNamepacedService(t, s, 8, "node1", "foo", "new-redis", "redis", true)
			idx, usage, err := s.ServiceUsage(nil, true)
			require.NoError(t, err)
			require.Equal(t, uint64(8), idx)
			require.Equal(t, map[string]int{
				"api-gateway":         0,
				"connect-native":      0,
				"connect-proxy":       1,
				"ingress-gateway":     0,
				"mesh-gateway":        0,
				"terminating-gateway": 0,
			}, usage.ConnectServiceInstances)
			require.Equal(t, dropKeys(!tc.createAnyPartitions, map[string]map[string]map[string]int{
				"default": {
					"foo": {
						"api-gateway":         0,
						"connect-native":      0,
						"connect-proxy":       1,
						"ingress-gateway":     0,
						"mesh-gateway":        0,
						"terminating-gateway": 0,
					},
					"bar": {
						"api-gateway":         0,
						"connect-native":      0,
						"connect-proxy":       0,
						"ingress-gateway":     0,
						"mesh-gateway":        0,
						"terminating-gateway": 0,
					},
					"default": {
						"api-gateway":         0,
						"connect-native":      0,
						"connect-proxy":       0,
						"ingress-gateway":     0,
						"mesh-gateway":        0,
						"terminating-gateway": 0,
					},
				},
				"foo-part": {
					"foo": {
						"api-gateway":         0,
						"connect-native":      0,
						"connect-proxy":       0,
						"ingress-gateway":     0,
						"mesh-gateway":        0,
						"terminating-gateway": 0,
					},
					"default": {
						"api-gateway":         0,
						"connect-native":      0,
						"connect-proxy":       0,
						"ingress-gateway":     0,
						"mesh-gateway":        0,
						"terminating-gateway": 0,
					},
				},
			}), usage.PartitionNamespaceConnectServiceInstances)
		})

		t.Run("1 new connect service in bar namespace", func(t *testing.T) {
			// Create a new service "new-cache"
			registerNodeAndNamepacedService(t, s, 9, "node1", "bar", "new-cache", "cache2", true)
			idx, usage, err := s.ServiceUsage(nil, true)
			require.NoError(t, err)
			require.Equal(t, uint64(9), idx)
			require.Equal(t, map[string]int{
				"api-gateway":         0,
				"connect-native":      0,
				"connect-proxy":       2,
				"ingress-gateway":     0,
				"mesh-gateway":        0,
				"terminating-gateway": 0,
			}, usage.ConnectServiceInstances)
			require.Equal(t, dropKeys(!tc.createAnyPartitions, map[string]map[string]map[string]int{
				"default": {
					"foo": {
						"api-gateway":         0,
						"connect-native":      0,
						"connect-proxy":       1,
						"ingress-gateway":     0,
						"mesh-gateway":        0,
						"terminating-gateway": 0,
					},
					"bar": {
						"api-gateway":         0,
						"connect-native":      0,
						"connect-proxy":       1,
						"ingress-gateway":     0,
						"mesh-gateway":        0,
						"terminating-gateway": 0,
					},
					"default": {
						"api-gateway":         0,
						"connect-native":      0,
						"connect-proxy":       0,
						"ingress-gateway":     0,
						"mesh-gateway":        0,
						"terminating-gateway": 0,
					},
				},
				"foo-part": {
					"foo": {
						"api-gateway":         0,
						"connect-native":      0,
						"connect-proxy":       0,
						"ingress-gateway":     0,
						"mesh-gateway":        0,
						"terminating-gateway": 0,
					},
					"default": {
						"api-gateway":         0,
						"connect-native":      0,
						"connect-proxy":       0,
						"ingress-gateway":     0,
						"mesh-gateway":        0,
						"terminating-gateway": 0,
					},
				},
			}), usage.PartitionNamespaceConnectServiceInstances)
		})

		t.Run("update service in bar namespace", func(t *testing.T) {
			nodeID := makeRandomNodeID(t)
			require.NoError(t, s.EnsureRegistration(10, &structs.RegisterRequest{
				ID:      nodeID,
				Node:    "node1",
				Address: "1.2.3.4",
				Service: &structs.NodeService{
					ID:             "cache",
					Service:        "cache2",
					Port:           8080,
					EnterpriseMeta: acl.EnterpriseMeta{Namespace: "bar"},
					Kind:           structs.ServiceKindConnectProxy,
				},
			}))
			require.NoError(t, s.EnsureRegistration(10, &structs.RegisterRequest{
				ID:      nodeID,
				Node:    "node1",
				Address: "1.2.3.4",
				Service: &structs.NodeService{
					ID:             "cache",
					Service:        "cache2",
					Port:           8080,
					EnterpriseMeta: acl.EnterpriseMeta{Namespace: "bar"},
				},
			}))
			idx, usage, err := s.ServiceUsage(nil, true)
			require.NoError(t, err)
			require.Equal(t, uint64(10), idx)
			require.Equal(t, map[string]int{
				"api-gateway":         0,
				"connect-native":      0,
				"connect-proxy":       2,
				"ingress-gateway":     0,
				"mesh-gateway":        0,
				"terminating-gateway": 0,
			}, usage.ConnectServiceInstances)
			require.Equal(t, dropKeys(!tc.createAnyPartitions, map[string]map[string]map[string]int{
				"default": {
					"foo": {
						"api-gateway":         0,
						"connect-native":      0,
						"connect-proxy":       1,
						"ingress-gateway":     0,
						"mesh-gateway":        0,
						"terminating-gateway": 0,
					},
					"bar": {
						"api-gateway":         0,
						"connect-native":      0,
						"connect-proxy":       1,
						"ingress-gateway":     0,
						"mesh-gateway":        0,
						"terminating-gateway": 0,
					},
					"default": {
						"api-gateway":         0,
						"connect-native":      0,
						"connect-proxy":       0,
						"ingress-gateway":     0,
						"mesh-gateway":        0,
						"terminating-gateway": 0,
					},
				},
				"foo-part": {
					"foo": {
						"api-gateway":         0,
						"connect-native":      0,
						"connect-proxy":       0,
						"ingress-gateway":     0,
						"mesh-gateway":        0,
						"terminating-gateway": 0,
					},
					"default": {
						"api-gateway":         0,
						"connect-native":      0,
						"connect-proxy":       0,
						"ingress-gateway":     0,
						"mesh-gateway":        0,
						"terminating-gateway": 0,
					},
				},
			}), usage.PartitionNamespaceConnectServiceInstances)
		})
	}

	cases := map[string]testcase{
		"no partitions": {
			createAnyPartitions: false,
		},
		"with partitions": {
			createAnyPartitions: true,
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			run(t, tc)
		})
	}
}

func TestStateStore_Usage_ConfigEntryUsage_Enterprise(t *testing.T) {
	maybeSkipEntTest(t)
	t.Parallel()

	type testcase struct {
		createAnyPartitions bool
	}

	dropKeys := func(onlyKeepDefault bool, m map[string]map[string]map[string]int) map[string]map[string]map[string]int {
		if onlyKeepDefault {
			return map[string]map[string]map[string]int{
				pbpartition.DefaultName: m[pbpartition.DefaultName],
			}
		}
		return m
	}

	run := func(t *testing.T, tc testcase) {
		s := testStateStore(t)

		if tc.createAnyPartitions {
			require.NoError(t, s.writeTestEntMeta())
		} else {
			require.NoError(t, s.writeTestEntMetaNoPartitions())
		}
		require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo"}, true))
		require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "bar"}, true))

		t.Run("no config entries", func(t *testing.T) {
			idx, usage, err := s.ConfigEntryUsage()
			require.NoError(t, err)
			require.Equal(t, uint64(0), idx)
			require.Equal(t, map[string]int{
				structs.APIGateway:            0,
				structs.BoundAPIGateway:       0,
				structs.FileSystemCertificate: 0,
				structs.HTTPRoute:             0,
				structs.TCPRoute:              0,
				structs.InlineCertificate:     0,
				structs.ServiceDefaults:       0,
				structs.MeshConfig:            0,
				structs.IngressGateway:        0,
				structs.ServiceRouter:         0,
				structs.ServiceSplitter:       0,
				structs.ServiceResolver:       0,
				structs.TerminatingGateway:    0,
				structs.ServiceIntentions:     0,
				structs.ProxyDefaults:         0,
				structs.ExportedServices:      0,
				structs.RateLimitIPConfig:     0,
				structs.SamenessGroup:         0,
				structs.JWTProvider:           0,
			}, usage.ConfigByKind)
			require.Equal(t, dropKeys(!tc.createAnyPartitions, map[string]map[string]map[string]int{
				"default": {
					"foo": {
						structs.APIGateway:            0,
						structs.BoundAPIGateway:       0,
						structs.FileSystemCertificate: 0,
						structs.HTTPRoute:             0,
						structs.TCPRoute:              0,
						structs.InlineCertificate:     0,
						structs.ServiceDefaults:       0,
						structs.MeshConfig:            0,
						structs.IngressGateway:        0,
						structs.ServiceRouter:         0,
						structs.ServiceSplitter:       0,
						structs.ServiceResolver:       0,
						structs.TerminatingGateway:    0,
						structs.ServiceIntentions:     0,
						structs.ProxyDefaults:         0,
						structs.ExportedServices:      0,
						structs.RateLimitIPConfig:     0,
						structs.SamenessGroup:         0,
						structs.JWTProvider:           0,
					},
					"bar": {
						structs.APIGateway:            0,
						structs.BoundAPIGateway:       0,
						structs.FileSystemCertificate: 0,
						structs.HTTPRoute:             0,
						structs.TCPRoute:              0,
						structs.InlineCertificate:     0,
						structs.ServiceDefaults:       0,
						structs.MeshConfig:            0,
						structs.IngressGateway:        0,
						structs.ServiceRouter:         0,
						structs.ServiceSplitter:       0,
						structs.ServiceResolver:       0,
						structs.TerminatingGateway:    0,
						structs.ServiceIntentions:     0,
						structs.ProxyDefaults:         0,
						structs.ExportedServices:      0,
						structs.RateLimitIPConfig:     0,
						structs.SamenessGroup:         0,
						structs.JWTProvider:           0,
					},
					"default": {
						structs.APIGateway:            0,
						structs.BoundAPIGateway:       0,
						structs.FileSystemCertificate: 0,
						structs.HTTPRoute:             0,
						structs.TCPRoute:              0,
						structs.InlineCertificate:     0,
						structs.ServiceDefaults:       0,
						structs.MeshConfig:            0,
						structs.IngressGateway:        0,
						structs.ServiceRouter:         0,
						structs.ServiceSplitter:       0,
						structs.ServiceResolver:       0,
						structs.TerminatingGateway:    0,
						structs.ServiceIntentions:     0,
						structs.ProxyDefaults:         0,
						structs.ExportedServices:      0,
						structs.RateLimitIPConfig:     0,
						structs.SamenessGroup:         0,
						structs.JWTProvider:           0,
					},
				},
				"foo-part": {
					"foo": {
						structs.APIGateway:            0,
						structs.BoundAPIGateway:       0,
						structs.FileSystemCertificate: 0,
						structs.HTTPRoute:             0,
						structs.TCPRoute:              0,
						structs.InlineCertificate:     0,
						structs.ServiceDefaults:       0,
						structs.MeshConfig:            0,
						structs.IngressGateway:        0,
						structs.ServiceRouter:         0,
						structs.ServiceSplitter:       0,
						structs.ServiceResolver:       0,
						structs.TerminatingGateway:    0,
						structs.ServiceIntentions:     0,
						structs.ProxyDefaults:         0,
						structs.ExportedServices:      0,
						structs.RateLimitIPConfig:     0,
						structs.SamenessGroup:         0,
						structs.JWTProvider:           0,
					},
					"default": {
						structs.APIGateway:            0,
						structs.BoundAPIGateway:       0,
						structs.FileSystemCertificate: 0,
						structs.HTTPRoute:             0,
						structs.TCPRoute:              0,
						structs.InlineCertificate:     0,
						structs.ServiceDefaults:       0,
						structs.MeshConfig:            0,
						structs.IngressGateway:        0,
						structs.ServiceRouter:         0,
						structs.ServiceSplitter:       0,
						structs.ServiceResolver:       0,
						structs.TerminatingGateway:    0,
						structs.ServiceIntentions:     0,
						structs.ProxyDefaults:         0,
						structs.ExportedServices:      0,
						structs.RateLimitIPConfig:     0,
						structs.SamenessGroup:         0,
						structs.JWTProvider:           0,
					},
				},
			}), usage.PartitionNamespaceConfigByKind)
		})

		t.Run("several config entries foo namespace", func(t *testing.T) {
			// Create a new connect service "new-redis"

			fooEntMeta := acl.NewEnterpriseMetaWithPartition("default", "foo")
			barEntMeta := structs.NewEnterpriseMetaInDefaultPartition("bar")
			// 3 foo, 4 bar, 2 default
			// foo
			require.NoError(t, s.EnsureConfigEntry(3, &structs.IngressGatewayConfigEntry{
				Kind:           structs.IngressGateway,
				Name:           "foo-boo",
				EnterpriseMeta: fooEntMeta,
			}))
			require.NoError(t, s.EnsureConfigEntry(4, &structs.IngressGatewayConfigEntry{
				Kind:           structs.IngressGateway,
				Name:           "foo-booo-bar",
				EnterpriseMeta: fooEntMeta,
			}))
			require.NoError(t, s.EnsureConfigEntry(5, &structs.IngressGatewayConfigEntry{
				Kind:           structs.IngressGateway,
				Name:           "foo-boo-baz",
				EnterpriseMeta: fooEntMeta,
			}))
			// bar
			require.NoError(t, s.EnsureConfigEntry(6, &structs.TerminatingGatewayConfigEntry{
				Kind:           structs.TerminatingGateway,
				Name:           "bar-booo-fej",
				EnterpriseMeta: barEntMeta,
			}))
			require.NoError(t, s.EnsureConfigEntry(7, &structs.TerminatingGatewayConfigEntry{
				Kind:           structs.TerminatingGateway,
				Name:           "bar-boo-fehfewfewf",
				EnterpriseMeta: barEntMeta,
			}))
			require.NoError(t, s.EnsureConfigEntry(8, &structs.TerminatingGatewayConfigEntry{
				Kind:           structs.TerminatingGateway,
				Name:           "bar-fewfjieowjfoiewbooo",
				EnterpriseMeta: barEntMeta,
			}))
			require.NoError(t, s.EnsureConfigEntry(9, &structs.TerminatingGatewayConfigEntry{
				Kind:           structs.TerminatingGateway,
				Name:           "bar-fewfewfboo",
				EnterpriseMeta: barEntMeta,
			}))
			// default
			require.NoError(t, s.EnsureConfigEntry(10, &structs.ProxyConfigEntry{
				Kind: structs.ProxyDefaults,
				Name: "default-ewfewfbooo",
			}))
			require.NoError(t, s.EnsureConfigEntry(11, &structs.ProxyConfigEntry{
				Kind: structs.ProxyDefaults,
				Name: "default-fewfewfsboo",
			}))
			require.NoError(t, s.EnsureConfigEntry(12, &structs.ExportedServicesConfigEntry{
				Name: "default",
			}))
			require.NoError(t, s.EnsureConfigEntry(11, &structs.SamenessGroupConfigEntry{
				Name: "sameness1",
			}))

			idx, usage, err := s.ConfigEntryUsage()
			require.NoError(t, err)
			require.Equal(t, uint64(12), idx)
			require.Equal(t, map[string]int{
				structs.APIGateway:            0,
				structs.BoundAPIGateway:       0,
				structs.FileSystemCertificate: 0,
				structs.HTTPRoute:             0,
				structs.TCPRoute:              0,
				structs.InlineCertificate:     0,
				structs.ServiceDefaults:       0,
				structs.MeshConfig:            0,
				structs.IngressGateway:        3,
				structs.ServiceRouter:         0,
				structs.ServiceSplitter:       0,
				structs.ServiceResolver:       0,
				structs.TerminatingGateway:    4,
				structs.ProxyDefaults:         2,
				structs.ServiceIntentions:     0,
				structs.ExportedServices:      1,
				structs.RateLimitIPConfig:     0,
				structs.SamenessGroup:         1,
				structs.JWTProvider:           0,
			}, usage.ConfigByKind)
			require.Equal(t, dropKeys(!tc.createAnyPartitions, map[string]map[string]map[string]int{
				"default": {
					"foo": {
						structs.APIGateway:            0,
						structs.BoundAPIGateway:       0,
						structs.FileSystemCertificate: 0,
						structs.HTTPRoute:             0,
						structs.TCPRoute:              0,
						structs.InlineCertificate:     0,
						structs.ServiceDefaults:       0,
						structs.MeshConfig:            0,
						structs.IngressGateway:        3,
						structs.ServiceRouter:         0,
						structs.ServiceSplitter:       0,
						structs.ProxyDefaults:         0,
						structs.ServiceResolver:       0,
						structs.TerminatingGateway:    0,
						structs.ServiceIntentions:     0,
						structs.ExportedServices:      0,
						structs.RateLimitIPConfig:     0,
						structs.SamenessGroup:         0,
						structs.JWTProvider:           0,
					},
					"bar": {
						structs.APIGateway:            0,
						structs.BoundAPIGateway:       0,
						structs.FileSystemCertificate: 0,
						structs.HTTPRoute:             0,
						structs.TCPRoute:              0,
						structs.InlineCertificate:     0,
						structs.ServiceDefaults:       0,
						structs.MeshConfig:            0,
						structs.IngressGateway:        0,
						structs.ServiceRouter:         0,
						structs.ServiceSplitter:       0,
						structs.ProxyDefaults:         0,
						structs.ServiceResolver:       0,
						structs.TerminatingGateway:    4,
						structs.ServiceIntentions:     0,
						structs.ExportedServices:      0,
						structs.RateLimitIPConfig:     0,
						structs.SamenessGroup:         0,
						structs.JWTProvider:           0,
					},
					"default": {
						structs.APIGateway:            0,
						structs.BoundAPIGateway:       0,
						structs.FileSystemCertificate: 0,
						structs.HTTPRoute:             0,
						structs.TCPRoute:              0,
						structs.InlineCertificate:     0,
						structs.ServiceDefaults:       0,
						structs.MeshConfig:            0,
						structs.IngressGateway:        0,
						structs.ServiceRouter:         0,
						structs.ServiceSplitter:       0,
						structs.ProxyDefaults:         2,
						structs.ServiceResolver:       0,
						structs.TerminatingGateway:    0,
						structs.ServiceIntentions:     0,
						structs.ExportedServices:      1,
						structs.RateLimitIPConfig:     0,
						structs.SamenessGroup:         1,
						structs.JWTProvider:           0,
					},
				},

				"foo-part": {
					"foo": {
						structs.APIGateway:            0,
						structs.BoundAPIGateway:       0,
						structs.FileSystemCertificate: 0,
						structs.HTTPRoute:             0,
						structs.TCPRoute:              0,
						structs.InlineCertificate:     0,
						structs.ServiceDefaults:       0,
						structs.MeshConfig:            0,
						structs.IngressGateway:        0,
						structs.ServiceRouter:         0,
						structs.ServiceSplitter:       0,
						structs.ServiceResolver:       0,
						structs.TerminatingGateway:    0,
						structs.ServiceIntentions:     0,
						structs.ProxyDefaults:         0,
						structs.ExportedServices:      0,
						structs.RateLimitIPConfig:     0,
						structs.SamenessGroup:         0,
						structs.JWTProvider:           0,
					},
					"default": {
						structs.APIGateway:            0,
						structs.BoundAPIGateway:       0,
						structs.FileSystemCertificate: 0,
						structs.HTTPRoute:             0,
						structs.TCPRoute:              0,
						structs.InlineCertificate:     0,
						structs.ServiceDefaults:       0,
						structs.MeshConfig:            0,
						structs.IngressGateway:        0,
						structs.ServiceRouter:         0,
						structs.ServiceSplitter:       0,
						structs.ServiceResolver:       0,
						structs.TerminatingGateway:    0,
						structs.ServiceIntentions:     0,
						structs.ProxyDefaults:         0,
						structs.ExportedServices:      0,
						structs.RateLimitIPConfig:     0,
						structs.SamenessGroup:         0,
						structs.JWTProvider:           0,
					},
				},
			}), usage.PartitionNamespaceConfigByKind)
		})
	}

	cases := map[string]testcase{
		"no partitions": {
			createAnyPartitions: false,
		},
		"with partitions": {
			createAnyPartitions: true,
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			run(t, tc)
		})
	}
}
