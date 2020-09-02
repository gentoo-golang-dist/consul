// +build consulent

package state

import (
	"testing"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/pbnamespace"
	"github.com/stretchr/testify/require"
)

func TestStateStore_Usage_ServiceUsage_Enterprise(t *testing.T) {
	maybeSkipEntTest(t)
	t.Parallel()

	s := testStateStore(t)

	require.NoError(t, s.writeTestEntMeta())
	require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo"}, true))
	require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "bar"}, true))
	require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "baz"}, true))

	testRegisterNode(t, s, 0, "node1")
	testRegisterNode(t, s, 1, "node2")
	testRegisterService(t, s, 2, "node1", "service1")
	testRegisterService(t, s, 3, "node2", "service1")
	testRegisterService(t, s, 4, "node2", "service2")

	registerNodeAndNamepacedService(t, s, 5, "node3", "foo", "redis", "redis1")
	registerNodeAndNamepacedService(t, s, 6, "node3", "bar", "db", "db1")

	idx, usage, err := s.ServiceUsage()
	require.NoError(t, err)
	require.Equal(t, idx, uint64(6))
	require.Equal(t, usage.Services, 4)
	require.Equal(t, usage.ServiceInstances, 5)
	require.Equal(t, usage.NamespaceServices, map[string]int{
		"foo":     1,
		"bar":     1,
		"baz":     0,
		"default": 2,
	})
	require.Equal(t, usage.NamespaceServiceInstances, map[string]int{
		"foo":     1,
		"bar":     1,
		"baz":     0,
		"default": 3,
	})
}

func TestStateStore_Usage_Restore_Enterprise(t *testing.T) {
	maybeSkipEntTest(t)
	t.Parallel()

	s := testStateStore(t)
	restore := s.Restore()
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

	idx, count, err := s.NodeCount()
	require.NoError(t, err)
	require.Equal(t, idx, uint64(9))
	require.Equal(t, count, 1)

	idx, usage, err := s.ServiceUsage()
	require.NoError(t, err)
	require.Equal(t, idx, uint64(9))
	require.Equal(t, usage.Services, 1)
	require.Equal(t, usage.ServiceInstances, 1)
	require.Equal(t, usage.NamespaceServices, map[string]int{
		"default": 1,
	})
	require.Equal(t, usage.NamespaceServiceInstances, map[string]int{
		"default": 1,
	})
}

func TestStateStore_Usage_Deregister_Enterprise(t *testing.T) {
	maybeSkipEntTest(t)
	t.Parallel()

	s := testStateStore(t)

	require.NoError(t, s.writeTestEntMeta())
	require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo"}, true))
	require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "bar"}, true))

	barMeta := &structs.EnterpriseMeta{Namespace: "bar"}

	testRegisterNode(t, s, 0, "node1")
	testRegisterNode(t, s, 1, "node2")
	testRegisterService(t, s, 2, "node1", "service1")
	testRegisterService(t, s, 3, "node2", "service1")
	testRegisterService(t, s, 4, "node2", "service2")

	registerNodeAndNamepacedService(t, s, 5, "node3", "foo", "redis", "redis1")
	registerNodeAndNamepacedService(t, s, 6, "node3", "bar", "cache", "cache1")
	registerNodeAndNamepacedService(t, s, 7, "node3", "bar", "db", "db1")
	registerNodeAndNamepacedService(t, s, 8, "node4", "bar", "db", "db2")

	idx, usage, err := s.ServiceUsage()
	require.NoError(t, err)
	require.Equal(t, idx, uint64(8))
	require.Equal(t, usage.Services, 5)
	require.Equal(t, usage.ServiceInstances, 7)
	require.Equal(t, usage.NamespaceServices, map[string]int{
		"foo":     1,
		"bar":     2,
		"default": 2,
	})
	require.Equal(t, usage.NamespaceServiceInstances, map[string]int{
		"foo":     1,
		"bar":     3,
		"default": 3,
	})

	// Deregister one instance of db
	require.NoError(t, s.DeleteService(9, "node3", "db1", barMeta))

	// Deregister the ONLY instance of service2
	require.NoError(t, s.DeleteService(10, "node2", "service2", nil))

	idx, usage, err = s.ServiceUsage()
	require.NoError(t, err)
	require.Equal(t, idx, uint64(10))
	require.Equal(t, usage.Services, 4)
	require.Equal(t, usage.ServiceInstances, 5)
	require.Equal(t, usage.NamespaceServices, map[string]int{
		"foo":     1,
		"bar":     2,
		"default": 1,
	})
	require.Equal(t, usage.NamespaceServiceInstances, map[string]int{
		"foo":     1,
		"bar":     2,
		"default": 2,
	})
}

func TestStateStore_Usage_ServiceUsage_updateService_Enterprise(t *testing.T) {
	maybeSkipEntTest(t)
	t.Parallel()

	s := testStateStore(t)

	require.NoError(t, s.writeTestEntMeta())
	require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo"}, true))
	require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "bar"}, true))

	registerNodeAndNamepacedService(t, s, 5, "node1", "foo", "redis", "redis")
	registerNodeAndNamepacedService(t, s, 6, "node1", "bar", "cache", "cache1")
	registerNodeAndNamepacedService(t, s, 7, "node1", "bar", "cache", "cache2")

	idx, usage, err := s.ServiceUsage()
	require.NoError(t, err)
	require.Equal(t, idx, uint64(7))
	require.Equal(t, usage.Services, 2)
	require.Equal(t, usage.ServiceInstances, 3)
	require.Equal(t, usage.NamespaceServices, map[string]int{
		"foo":     1,
		"bar":     1,
		"default": 0,
	})
	require.Equal(t, usage.NamespaceServiceInstances, map[string]int{
		"foo":     1,
		"bar":     2,
		"default": 0,
	})

	// Create a new service "new-redis"
	registerNodeAndNamepacedService(t, s, 8, "node1", "foo", "new-redis", "redis")
	idx, usage, err = s.ServiceUsage()
	require.NoError(t, err)
	require.Equal(t, idx, uint64(8))
	require.Equal(t, usage.Services, 2)
	require.Equal(t, usage.ServiceInstances, 3)
	require.Equal(t, usage.NamespaceServices, map[string]int{
		"foo":     1,
		"bar":     1,
		"default": 0,
	})
	require.Equal(t, usage.NamespaceServiceInstances, map[string]int{
		"foo":     1,
		"bar":     2,
		"default": 0,
	})

	// Create a new service "new-cache"
	registerNodeAndNamepacedService(t, s, 9, "node1", "bar", "new-cache", "cache2")
	idx, usage, err = s.ServiceUsage()
	require.NoError(t, err)
	require.Equal(t, idx, uint64(9))
	require.Equal(t, usage.Services, 3)
	require.Equal(t, usage.ServiceInstances, 3)
	require.Equal(t, usage.NamespaceServices, map[string]int{
		"foo":     1,
		"bar":     2,
		"default": 0,
	})
	require.Equal(t, usage.NamespaceServiceInstances, map[string]int{
		"foo":     1,
		"bar":     2,
		"default": 0,
	})
}

func registerNodeAndNamepacedService(
	t *testing.T,
	s *Store,
	idx uint64,
	nodeName, namespace, serviceName, serviceID string,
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
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: namespace},
		},
	}
	require.NoError(t, s.EnsureRegistration(idx, req))
}
