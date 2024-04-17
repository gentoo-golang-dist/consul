//go:build consulent

package xdscapacity

import (
	"fmt"
	"testing"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/consul/state"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/private/pbnamespace"
	"github.com/hashicorp/consul/proto/private/pbpartition"
	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/stretchr/testify/require"
)

const (
	benchIndex = 123

	benchPartitions                  = 100
	benchNamespacesPerPartition      = 2
	benchNodesPerPartition           = 4
	benchServicesPerNodePerNamespace = 10
)

func createBenchmarkData(b *testing.B, store *state.Store) {
	b.Helper()
	for i := 0; i < benchPartitions; i++ {
		createPartition(b, fmt.Sprintf("partition-%d", i), store)
	}
}

func createPartition(b *testing.B, name string, store *state.Store) {
	b.Helper()
	require.NoError(b, store.PartitionWrite(benchIndex, &pbpartition.Partition{
		Name: name,
	}))

	for i := 0; i < benchNamespacesPerPartition; i++ {
		createNamespace(b, fmt.Sprintf("namespace-%d", i), name, store)
	}
}

func createNamespace(b *testing.B, name, partition string, store *state.Store) {
	b.Helper()
	require.NoError(b, store.NamespaceWrite(benchIndex, &pbnamespace.Namespace{
		Name:      name,
		Partition: partition,
	}, false))

	for i := 0; i < benchNodesPerPartition; i++ {
		createNodeServicesInNamespace(b, fmt.Sprintf("node-%d", i), name, partition, store)
	}
}

func createNodeServicesInNamespace(b *testing.B, nodeName, namespace, partition string, store *state.Store) {
	b.Helper()
	for _, kind := range []structs.ServiceKind{
		// These will be included in the count.
		structs.ServiceKindConnectProxy,
		structs.ServiceKindIngressGateway,
		structs.ServiceKindTerminatingGateway,

		// This will not
		structs.ServiceKindTypical,
	} {
		for i := 0; i < benchServicesPerNodePerNamespace; i++ {
			serviceName := fmt.Sprintf("%s-%d", kind, i)

			require.NoError(b, store.EnsureRegistration(benchIndex, &structs.RegisterRequest{
				Node: nodeName,
				Service: &structs.NodeService{
					ID:      serviceName,
					Service: serviceName,
					Kind:    kind,
					EnterpriseMeta: acl.EnterpriseMeta{
						Namespace: namespace,
						Partition: partition,
					},
				},
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: partition,
				},
			}))
		}
	}
}

func BenchmarkCountProxiesEnterprise(b *testing.B) {
	const index = 123

	store := state.NewStateStore(nil)

	createBenchmarkData(b, store)

	ctx := testutil.TestContext(b)
	c := &Controller{
		cfg: Config{
			GetStore: func() Store { return store },
		},
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, numProxies, err := c.countProxies(ctx); err != nil {
			b.Fatalf("encountered unexpected error: %v", err)
		} else if numProxies != 24000 {
			b.Fatalf("unexpected count: %d", numProxies)
		}
	}
}
