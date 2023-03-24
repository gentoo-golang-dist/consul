//go:build consulent
// +build consulent

package proxycfg

import (
	"fmt"

	"github.com/mitchellh/go-testing-interface"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/connect"
	"github.com/hashicorp/consul/agent/structs"
)

// TestCerts_Enterprise generates a CA and Leaf suitable for returning as mock CA
// root/leaf cache requests.
func TestCerts_Enterprise(t testing.T) (*structs.IndexedCARoots, *structs.IssuedCert) {
	t.Helper()

	ca := connect.TestCA(t, nil)
	roots := &structs.IndexedCARoots{
		ActiveRootID: ca.ID,
		TrustDomain:  fmt.Sprintf("%s.consul", connect.TestClusterID),
		Roots:        []*structs.CARoot{ca},
	}
	return roots, TestLeafForCA_Enterprise(t, ca)
}

// TestLeafForCA generates new Leaf suitable for returning as mock CA
// leaf cache response, signed by an existing CA.
func TestLeafForCA_Enterprise(t testing.T, ca *structs.CARoot) *structs.IssuedCert {
	leafPEM, pkPEM := connect.TestLeafWithNamespace(t, "web", "foo", ca)

	leafCert, err := connect.ParseCert(leafPEM)
	require.NoError(t, err)

	return &structs.IssuedCert{
		SerialNumber:   connect.EncodeSerialNumber(leafCert.SerialNumber),
		CertPEM:        leafPEM,
		PrivateKeyPEM:  pkPEM,
		Service:        "web",
		ServiceURI:     leafCert.URIs[0].String(),
		ValidAfter:     leafCert.NotBefore,
		ValidBefore:    leafCert.NotAfter,
		EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
	}
}

// TestCertsForMeshGateway_Enterprise generates a CA and Leaf suitable for returning as
// mock CA root/leaf cache requests in a mesh-gateway for peering.
func TestCertsForMeshGateway_Enterprise(t testing.T) (*structs.IndexedCARoots, *structs.IssuedCert) {
	t.Helper()

	ca := connect.TestCA(t, nil)
	roots := &structs.IndexedCARoots{
		ActiveRootID: ca.ID,
		TrustDomain:  fmt.Sprintf("%s.consul", connect.TestClusterID),
		Roots:        []*structs.CARoot{ca},
	}
	return roots, TestMeshGatewayLeafForCA_Enterprise(t, ca)
}

// TestMeshGatewayLeafForCA generates new mesh-gateway Leaf suitable for returning as mock CA
// leaf cache response, signed by an existing CA.
func TestMeshGatewayLeafForCA_Enterprise(t testing.T, ca *structs.CARoot) *structs.IssuedCert {
	leafPEM, pkPEM := connect.TestMeshGatewayLeaf(t, "ap1", ca)

	leafCert, err := connect.ParseCert(leafPEM)
	require.NoError(t, err)

	return &structs.IssuedCert{
		SerialNumber:   connect.EncodeSerialNumber(leafCert.SerialNumber),
		CertPEM:        leafPEM,
		PrivateKeyPEM:  pkPEM,
		Kind:           structs.ServiceKindMeshGateway,
		KindURI:        leafCert.URIs[0].String(),
		ValidAfter:     leafCert.NotBefore,
		ValidBefore:    leafCert.NotAfter,
		EnterpriseMeta: acl.EnterpriseMeta{Partition: "ap1"},
	}
}

func TestUpstreamServiceNodes_Enterprise(t testing.T, service, namespace, partition string) structs.CheckServiceNodes {
	nodes := TestUpstreamNodes(t, service)
	for i := range nodes {
		nodes[i].Node.Partition = partition
		nodes[i].Service.EnterpriseMeta = acl.EnterpriseMeta{
			Namespace: namespace,
			Partition: partition,
		}
	}
	return nodes
}

// TestUpstreamNodes returns a sample service discovery result useful to
// mocking service discovery cache results.
func TestUpstreamNodes_Enterprise(t testing.T, partition string) structs.CheckServiceNodes {
	return structs.CheckServiceNodes{
		structs.CheckServiceNode{
			Node: &structs.Node{
				ID:         "test1",
				Node:       "test1",
				Address:    "10.10.1.1",
				Datacenter: "dc1",
				Partition:  partition,
				TaggedAddresses: map[string]string{
					structs.TaggedAddressWAN: "172.217.40.40",
				},
			},
			Service: structs.TestNodeService_Enterprise(t),
		},
		structs.CheckServiceNode{
			Node: &structs.Node{
				ID:         "test2",
				Node:       "test2",
				Address:    "10.10.1.2",
				Datacenter: "dc1",
				Partition:  partition,
				TaggedAddresses: map[string]string{
					structs.TaggedAddressWAN: "172.217.50.50",
				},
			},
			Service: structs.TestNodeService_Enterprise(t),
		},
	}
}

func TestUpstreamNodesAlternate_Enterprise(t testing.T, partition string) structs.CheckServiceNodes {
	return structs.CheckServiceNodes{
		structs.CheckServiceNode{
			Node: &structs.Node{
				ID:         "alt-test1",
				Node:       "alt-test1",
				Address:    "10.20.1.1",
				Datacenter: "dc1",
				Partition:  partition,
				TaggedAddresses: map[string]string{
					structs.TaggedAddressWAN: "172.217.30.30",
				},
			},
			Service: structs.TestNodeService_Enterprise(t),
		},
		structs.CheckServiceNode{
			Node: &structs.Node{
				ID:         "alt-test2",
				Node:       "alt-test2",
				Address:    "10.20.1.2",
				Datacenter: "dc1",
				Partition:  partition,
			},
			Service: structs.TestNodeServiceAlternate_Enterprise(t),
		},
	}
}

func TestGatewayNode_Enterprise(t testing.T, partition string) structs.CheckServiceNodes {
	return structs.CheckServiceNodes{
		structs.CheckServiceNode{
			Node: &structs.Node{
				ID:         "alt-test1",
				Node:       "alt-test1",
				Address:    "10.0.0.1",
				Datacenter: "dc1",
				Partition:  partition,
			},
			Service: &structs.NodeService{
				Kind:    structs.ServiceKindMeshGateway,
				Service: "mesh-gateway",
				Port:    443,
				TaggedAddresses: map[string]structs.ServiceAddress{
					structs.TaggedAddressWAN: {Address: "172.100.0.14", Port: 8080},
				},
				EnterpriseMeta: *structs.DefaultEnterpriseMetaInPartition(partition),
			},
		},
	}
}

func TestGatewayNodeAlternate_Enterprise(t testing.T, partition string) structs.CheckServiceNodes {
	return structs.CheckServiceNodes{
		structs.CheckServiceNode{
			Node: &structs.Node{
				ID:         "alt-test2",
				Node:       "alt-test2",
				Address:    "10.0.0.1",
				Datacenter: "dc1",
				Partition:  partition,
			},
			Service: &structs.NodeService{
				Kind:    structs.ServiceKindMeshGateway,
				Service: "mesh-gateway",
				Port:    443,
				TaggedAddresses: map[string]structs.ServiceAddress{
					structs.TaggedAddressWAN: {Address: "172.200.0.16", Port: 8080},
				},
				EnterpriseMeta: *structs.DefaultEnterpriseMetaInPartition(partition),
			},
		},
	}
}

func TestGatewayServiceGroupWebDC1_Enterprise(t testing.T) structs.CheckServiceNodes {
	return structs.CheckServiceNodes{
		structs.CheckServiceNode{
			Node: &structs.Node{
				ID:         "web-node-1",
				Node:       "web-node-1",
				Address:    "10.1.1.1",
				Datacenter: "dc1",
			},
			Service: &structs.NodeService{
				Kind:    structs.ServiceKindConnectProxy,
				Service: "web-sidecar-proxy",
				Address: "172.16.1.3",
				Port:    2222,
				Meta: map[string]string{
					"version": "1",
				},
				Proxy: structs.ConnectProxyConfig{
					DestinationServiceName: "web",
					Upstreams:              structs.TestUpstreams(t, false),
				},
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			},
		},
		structs.CheckServiceNode{
			Node: &structs.Node{
				ID:         "web-node-2",
				Node:       "web-node-2",
				Address:    "10.1.1.2",
				Datacenter: "dc1",
			},
			Service: &structs.NodeService{
				Kind:    structs.ServiceKindConnectProxy,
				Service: "web-sidecar-proxy",
				Address: "172.16.1.4",
				Port:    2222,
				Meta: map[string]string{
					"version": "1",
				},
				Proxy: structs.ConnectProxyConfig{
					DestinationServiceName: "web",
					Upstreams:              structs.TestUpstreams(t, false),
				},
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			},
		},
		structs.CheckServiceNode{
			Node: &structs.Node{
				ID:         "web-node-3",
				Node:       "web-node-3",
				Address:    "10.1.1.3",
				Datacenter: "dc1",
			},
			Service: &structs.NodeService{
				Kind:    structs.ServiceKindConnectProxy,
				Service: "web-sidecar-proxy",
				Address: "172.16.1.5",
				Port:    2222,
				Meta: map[string]string{
					"version": "2",
				},
				Proxy: structs.ConnectProxyConfig{
					DestinationServiceName: "web",
					Upstreams:              structs.TestUpstreams(t, false),
				},
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			},
		},
		structs.CheckServiceNode{
			Node: &structs.Node{
				ID:         "web-node-4",
				Node:       "web-node-4",
				Address:    "10.1.1.7",
				Datacenter: "dc1",
			},
			Service: &structs.NodeService{
				Kind:    structs.ServiceKindConnectProxy,
				Service: "web-sidecar-proxy",
				Address: "172.16.1.9",
				Port:    2222,
				Meta: map[string]string{
					"version": "2",
				},
				Proxy: structs.ConnectProxyConfig{
					DestinationServiceName: "web",
					Upstreams:              structs.TestUpstreams(t, false),
				},
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			},
			Checks: structs.HealthChecks{
				&structs.HealthCheck{
					Node:           "web-node-4",
					ServiceName:    "web-sidecar-proxy",
					Name:           "proxy-alive",
					Status:         "warning",
					EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
				},
			},
		},
	}
}

func TestGatewayServiceGroupApiDC1_Enterprise(t testing.T) structs.CheckServiceNodes {
	return structs.CheckServiceNodes{
		structs.CheckServiceNode{
			Node: &structs.Node{
				ID:         "bar-node-1",
				Node:       "bar-node-1",
				Address:    "10.1.1.4",
				Datacenter: "dc1",
			},
			Service: &structs.NodeService{
				Kind:    structs.ServiceKindConnectProxy,
				Service: "bar-sidecar-proxy",
				Address: "172.16.1.6",
				Port:    2222,
				Meta: map[string]string{
					"version": "1",
				},
				Proxy: structs.ConnectProxyConfig{
					DestinationServiceName: "bar",
					Upstreams:              structs.TestUpstreams(t, false),
				},
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "bar"},
			},
		},
		structs.CheckServiceNode{
			Node: &structs.Node{
				ID:         "bar-node-2",
				Node:       "bar-node-2",
				Address:    "10.1.1.5",
				Datacenter: "dc1",
			},
			Service: &structs.NodeService{
				Kind:    structs.ServiceKindConnectProxy,
				Service: "bar-sidecar-proxy",
				Address: "172.16.1.7",
				Port:    2222,
				Meta: map[string]string{
					"version": "1",
				},
				Proxy: structs.ConnectProxyConfig{
					DestinationServiceName: "bar",
					Upstreams:              structs.TestUpstreams(t, false),
				},
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "bar"},
			},
		},
		structs.CheckServiceNode{
			Node: &structs.Node{
				ID:         "bar-node-3",
				Node:       "bar-node-3",
				Address:    "10.1.1.6",
				Datacenter: "dc1",
			},
			Service: &structs.NodeService{
				Kind:    structs.ServiceKindConnectProxy,
				Service: "bar-sidecar-proxy",
				Address: "172.16.1.8",
				Port:    2222,
				Meta: map[string]string{
					"version": "2",
				},
				Proxy: structs.ConnectProxyConfig{
					DestinationServiceName: "bar",
					Upstreams:              structs.TestUpstreams(t, false),
				},
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "bar"},
			},
		},
	}
}

type TestDataSourcesEnterprise struct {
	ExportingPartitions *TestDataSource[*structs.ServiceSpecificRequest, *structs.IndexedPartitionNames]
}

func (t *TestDataSources) buildEnterpriseSources() {
	t.ExportingPartitions = NewTestDataSource[*structs.ServiceSpecificRequest, *structs.IndexedPartitionNames]()
}

func (t *TestDataSources) fillEnterpriseDataSources(ds *DataSources) {
	ds.ExportingPartitions = t.ExportingPartitions
}

func testConfigSnapshotFixtureEnterprise(sc *stateConfig) {
	sc.dataSources.ExportingPartitions = &noopDataSource[*structs.ServiceSpecificRequest]{}
}
