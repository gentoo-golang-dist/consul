//go:build consulent
// +build consulent

package consul

import (
	"os"
	"testing"

	msgpackrpc "github.com/hashicorp/consul-net-rpc/net-rpc-msgpackrpc"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/testrpc"
	"github.com/stretchr/testify/require"
)

func TestOperator_Usage_Global_Enterprise(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	dir1, s1 := testServer(t)
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	dir2, s2 := testServerDC(t, "dc2")
	defer os.RemoveAll(dir2)
	defer s2.Shutdown()

	// Try to join
	joinWAN(t, s2, s1)

	testrpc.WaitForLeader(t, s1.RPC, "dc2")

	registerSvc := func(name, datacenter string) {
		registerArgs := structs.RegisterRequest{
			Datacenter: datacenter,
			Node:       "foo",
			Address:    "127.0.0.1",
			Service: &structs.NodeService{
				Service: name,
				Port:    8000,
			},
		}
		var out struct{}
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Catalog.Register", &registerArgs, &out))
	}

	registerSvc("web", "dc1")
	registerSvc("api", "dc1")
	registerSvc("db", "dc2")

	// Get usage info with global = true
	args := structs.OperatorUsageRequest{
		Global: true,
	}
	var reply structs.Usage
	require.NoError(t, msgpackrpc.CallWithCodec(codec, "Operator.Usage", &args, &reply))
	require.Equal(t, map[string]structs.ServiceUsage{
		"dc1": {
			Services:         3,
			ServiceInstances: 3,
			ConnectServiceInstances: map[string]int{
				"api-gateway":         0,
				"connect-native":      0,
				"connect-proxy":       0,
				"ingress-gateway":     0,
				"mesh-gateway":        0,
				"terminating-gateway": 0,
			},
			BillableServiceInstances: 2,
			Nodes:                    2,
			EnterpriseServiceUsage: structs.EnterpriseServiceUsage{
				PartitionNamespaceServices: map[string]map[string]int{
					"default": {
						"default": 3,
					},
				},
				PartitionNamespaceServiceInstances: map[string]map[string]int{
					"default": {
						"default": 3,
					},
				},
				PartitionNamespaceBillableServiceInstances: map[string]map[string]int{
					"default": {
						"default": 2,
					},
				},
				PartitionNamespaceConnectServiceInstances: map[string]map[string]map[string]int{
					"default": {
						"default": {
							"api-gateway":         0,
							"connect-native":      0,
							"connect-proxy":       0,
							"ingress-gateway":     0,
							"mesh-gateway":        0,
							"terminating-gateway": 0,
						},
					},
				},
			},
		},
		"dc2": {
			Services:         2,
			ServiceInstances: 2,
			ConnectServiceInstances: map[string]int{
				"api-gateway":         0,
				"connect-native":      0,
				"connect-proxy":       0,
				"ingress-gateway":     0,
				"mesh-gateway":        0,
				"terminating-gateway": 0,
			},
			BillableServiceInstances: 1,
			Nodes:                    2,
			EnterpriseServiceUsage: structs.EnterpriseServiceUsage{
				PartitionNamespaceServices: map[string]map[string]int{
					"default": {
						"default": 2,
					},
				},
				PartitionNamespaceServiceInstances: map[string]map[string]int{
					"default": {
						"default": 2,
					},
				},
				PartitionNamespaceBillableServiceInstances: map[string]map[string]int{
					"default": {
						"default": 1,
					},
				},
				PartitionNamespaceConnectServiceInstances: map[string]map[string]map[string]int{
					"default": {
						"default": {
							"api-gateway":         0,
							"connect-native":      0,
							"connect-proxy":       0,
							"ingress-gateway":     0,
							"mesh-gateway":        0,
							"terminating-gateway": 0,
						},
					},
				},
			},
		},
	}, reply.Usage)
}
