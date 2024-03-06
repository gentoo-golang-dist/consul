//go:build consulent

package catalogv2

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/api"
	multiclusterv2 "github.com/hashicorp/consul/proto-public/pbmulticluster/v2"
	"github.com/hashicorp/consul/sdk/testutil/retry"
	"github.com/hashicorp/consul/test-integ/topoutil"
	"github.com/hashicorp/consul/test/integration/consul-container/libs/utils"
	"github.com/hashicorp/consul/testing/deployer/sprawl/sprawltest"
	"github.com/hashicorp/consul/testing/deployer/topology"
)

// Register the following services:
//   - default/default/foo
//   - default/default/bar
//   - default/ns1/foo
//   - ap1/default/foo
//   - ap1/ns1/foo
//
// Write the following xExportedServices in default partition:
//   - ExportedServices: default/default/foo
//   - ExportedServices: default/default/bar
//   - NamespaceExportedServices: ns1
//
// Write the following xExportedServices in ap1 partition:
//   - PartitionExportedServices: ap1
//
// Fetching from ExportedServices API should return the following:
//   - 3 exports in default partition
//   - 2 exports in ap1 partition
func TestMultipleExportedServices(t *testing.T) {
	config := &topology.Config{
		Images: utils.TargetImages(),
		Networks: []*topology.Network{
			{Name: "dc1"},
		},
		Clusters: []*topology.Cluster{
			{
				Name:       "dc1",
				Enterprise: true,
				Nodes: []*topology.Node{
					{
						Kind:      topology.NodeKindServer,
						Name:      "dc1-server",
						Addresses: []*topology.Address{{Network: "dc1"}},
					},
					{
						Kind: topology.NodeKindDataplane,
						Name: "default-default-foo",
						Workloads: []*topology.Workload{
							topoutil.NewFortioWorkloadWithDefaults("dc1",
								topology.NewID("foo", "default", "default"),
								topology.NodeVersionV1, nil),
						},
					},
					{
						Kind: topology.NodeKindDataplane,
						Name: "default-default-bar",
						Workloads: []*topology.Workload{
							topoutil.NewFortioWorkloadWithDefaults("dc1",
								topology.NewID("bar", "default", "default"),
								topology.NodeVersionV1, nil),
						},
					},
					{
						Kind: topology.NodeKindDataplane,
						Name: "default-ns1-foo",
						Workloads: []*topology.Workload{
							topoutil.NewFortioWorkloadWithDefaults("dc1",
								topology.NewID("foo", "ns1", "default"),
								topology.NodeVersionV1, nil),
						},
					},
					{
						Kind: topology.NodeKindDataplane,
						Name: "ap1-default-foo",
						Workloads: []*topology.Workload{
							topoutil.NewFortioWorkloadWithDefaults("dc1",
								topology.NewID("foo", "default", "ap1"),
								topology.NodeVersionV1, nil),
						},
						Partition: "ap1",
					},
					{
						Kind: topology.NodeKindDataplane,
						Name: "ap1-ns1-foo",
						Workloads: []*topology.Workload{
							topoutil.NewFortioWorkloadWithDefaults("dc1",
								topology.NewID("foo", "ns1", "ap1"),
								topology.NodeVersionV1, nil),
						},
						Partition: "ap1",
					},
				},
			},
		},
	}
	sp := sprawltest.Launch(t, config)

	dc1, err := sp.APIClientForCluster("dc1", "")
	require.NoError(t, err)

	type resource struct {
		name      string
		endpoint  string
		partition string
		namespace string
		data      json.Marshaler
	}
	resources := []resource{
		// default partition exports
		{
			name:     "foo-export",
			endpoint: "/api/multicluster/v2/exportedservices/",
			data: &multiclusterv2.ExportedServices{
				Consumers: []*multiclusterv2.ExportedServicesConsumer{
					{ConsumerTenancy: &multiclusterv2.ExportedServicesConsumer_Partition{Partition: "ap2"}},
				},
				Services: []string{"foo"},
			},
		},
		{
			name:     "bar-export",
			endpoint: "/api/multicluster/v2/exportedservices/",
			data: &multiclusterv2.ExportedServices{
				Consumers: []*multiclusterv2.ExportedServicesConsumer{
					{ConsumerTenancy: &multiclusterv2.ExportedServicesConsumer_Partition{Partition: "ap2"}},
				},
				Services: []string{"bar"},
			},
		},
		{
			name:      "ns1-export",
			endpoint:  "/api/multicluster/v2/namespaceexportedservices/",
			partition: "default",
			namespace: "ns1",
			data: &multiclusterv2.NamespaceExportedServices{
				Consumers: []*multiclusterv2.ExportedServicesConsumer{
					{ConsumerTenancy: &multiclusterv2.ExportedServicesConsumer_Partition{Partition: "ap2"}},
				},
			},
		},
		// ap2 partition exports
		{
			name:      "ap1-export-all",
			endpoint:  "/api/multicluster/v2/partitionexportedservices/",
			partition: "ap1",
			data: &multiclusterv2.PartitionExportedServices{
				Consumers: []*multiclusterv2.ExportedServicesConsumer{
					{ConsumerTenancy: &multiclusterv2.ExportedServicesConsumer_Partition{Partition: "ap2"}},
				},
			},
		},
	}
	for _, r := range resources {
		t.Logf("writing resource %s", r.name)
		data, err := r.data.MarshalJSON()
		require.NoError(t, err)
		payload := struct{ Data json.RawMessage }{
			Data: data,
		}
		q := &api.WriteOptions{
			Partition: r.partition,
			Namespace: r.namespace,
		}
		_, err = dc1.Raw().Write(r.endpoint+r.name, payload, nil, q)
		require.NoError(t, err)
	}

	retry.Run(t, func(r *retry.R) {
		defaultExports, _, err := dc1.ExportedServices(&api.QueryOptions{RequireConsistent: true})
		require.NoError(r, err)
		require.Len(r, defaultExports, 3, "expected 3 exports in default partition")
		// Endpoint returns sorted results
		require.Equal(r, defaultExports[0].Service, "bar")
		require.Equal(r, defaultExports[0].Namespace, "default")
		require.Equal(r, defaultExports[1].Service, "foo")
		require.Equal(r, defaultExports[1].Namespace, "default")
		require.Equal(r, defaultExports[2].Service, "foo")
		require.Equal(r, defaultExports[2].Namespace, "ns1")
	})

	retry.Run(t, func(r *retry.R) {
		ap1exports, _, err := dc1.ExportedServices(&api.QueryOptions{Partition: "ap1", RequireConsistent: true})
		require.NoError(r, err)
		require.Len(r, ap1exports, 2, "expected 2 exports in ap1 partition")
		// Endpoint returns sorted results
		require.Equal(r, ap1exports[0].Service, "foo")
		require.Equal(r, ap1exports[0].Namespace, "default")
		require.Equal(r, ap1exports[1].Service, "foo")
		require.Equal(r, ap1exports[1].Namespace, "ns1")
	})
}
