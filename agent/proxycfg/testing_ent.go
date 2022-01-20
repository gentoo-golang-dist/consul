//go:build consulent
// +build consulent

package proxycfg

import (
	"context"
	"fmt"

	"github.com/mitchellh/go-testing-interface"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/connect"
	"github.com/hashicorp/consul/agent/consul/discoverychain"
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
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
	}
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
					structs.TaggedAddressWAN: {Address: "172.100.00.14", Port: 8080},
				},
				EnterpriseMeta: *structs.DefaultEnterpriseMetaInPartition("zip"),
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
					structs.TaggedAddressWAN: {Address: "172.200.00.16", Port: 8080},
				},
				EnterpriseMeta: *structs.DefaultEnterpriseMetaInDefaultPartition(),
			},
		},
	}
}

// Setup:
// - web sidecar in default partition with two upstreams: zip/bar/db and zap/foo/cache
// - cache is reached via local mesh gateway in zip partition of dc1
// - db is reached via remote mesh gateway in default partition of dc1
func TestConfigSnapshot_Partitions(t testing.T) *ConfigSnapshot {
	roots, leaf := TestCerts_Enterprise(t)

	upstreams := structs.Upstreams{
		{
			DestinationName:      "db",
			DestinationNamespace: "bar",
			DestinationPartition: "zip",
			LocalBindPort:        9191,
		},
		{
			DestinationName:      "cache",
			DestinationNamespace: "foo",
			DestinationPartition: "zap",
			LocalBindPort:        8181,
		},
	}

	dbChain := discoverychain.TestCompileConfigEntries(t, "db", "bar", "zip", "dc1", connect.TestClusterID+".consul", nil)
	dbChain.Targets["db.bar.zip.dc1"].MeshGateway = structs.MeshGatewayConfig{Mode: structs.MeshGatewayModeRemote}

	cacheChain := discoverychain.TestCompileConfigEntries(t, "cache", "foo", "zap", "dc1", connect.TestClusterID+".consul", nil)
	cacheChain.Targets["cache.foo.zap.dc1"].MeshGateway = structs.MeshGatewayConfig{Mode: structs.MeshGatewayModeLocal}

	return &ConfigSnapshot{
		Locality: GatewayKey{Datacenter: "dc1", Partition: acl.DefaultPartitionName},
		Kind:     structs.ServiceKindConnectProxy,
		Service:  "web-sidecar-proxy",
		ProxyID:  structs.NewServiceID("web-sidecar-proxy", &structs.EnterpriseMeta{Namespace: "foo"}),
		Address:  "0.0.0.0",
		Port:     9999,
		Proxy: structs.ConnectProxyConfig{
			DestinationServiceID:   "web",
			DestinationServiceName: "web",
			LocalServiceAddress:    "127.0.0.1",
			LocalServicePort:       8080,
			Upstreams:              upstreams,
		},
		Roots: roots,
		ConnectProxy: configSnapshotConnectProxy{
			ConfigSnapshotUpstreams: ConfigSnapshotUpstreams{
				Leaf:           leaf,
				UpstreamConfig: UpstreamsToMap(upstreams),
				DiscoveryChain: map[UpstreamID]*structs.CompiledDiscoveryChain{
					UpstreamIDFromString("zip/bar/db"):    dbChain,
					UpstreamIDFromString("zap/foo/cache"): cacheChain,
				},
				WatchedUpstreamEndpoints: map[UpstreamID]map[string]structs.CheckServiceNodes{
					UpstreamIDFromString("zip/bar/db"): {
						"db.bar.zip.dc1": TestUpstreamNodes_Enterprise(t, "zip"),
					},
					UpstreamIDFromString("zap/foo/cache"): {
						"cache.foo.zap.dc1": TestUpstreamNodesAlternate_Enterprise(t, "zap"),
					},
				},
				WatchedGatewayEndpoints: map[UpstreamID]map[string]structs.CheckServiceNodes{
					UpstreamIDFromString("zip/bar/db"): {
						"zip.dc1": TestGatewayNode_Enterprise(t, "zip"),
					},
					UpstreamIDFromString("zap/foo/cache"): {
						"dc1": TestGatewayNodeAlternate_Enterprise(t, "zap"),
					},
				},
			},
		},
		Datacenter: "dc1",
	}
}

// TestConfigSnapshot returns a fully populated snapshot
func TestConfigSnapshot_Enterprise(t testing.T) *ConfigSnapshot {
	roots, leaf := TestCerts_Enterprise(t)

	// no entries implies we'll get a default chain
	dbChain := discoverychain.TestCompileConfigEntries(t, "db", "bar", "default", "dc1", connect.TestClusterID+".consul", nil)
	upstreams := structs.TestUpstreams_Enterprise(t)

	return &ConfigSnapshot{
		Locality: GatewayKey{Datacenter: "dc1", Partition: acl.DefaultPartitionName},
		Kind:     structs.ServiceKindConnectProxy,
		Service:  "web-sidecar-proxy",
		ProxyID:  structs.NewServiceID("web-sidecar-proxy", &structs.EnterpriseMeta{Namespace: "foo"}),
		Address:  "0.0.0.0",
		Port:     9999,
		Proxy: structs.ConnectProxyConfig{
			DestinationServiceID:   "web",
			DestinationServiceName: "web",
			LocalServiceAddress:    "127.0.0.1",
			LocalServicePort:       8080,
			Config: map[string]interface{}{
				"foo": "bar",
			},
			Upstreams: upstreams,
		},
		Roots: roots,
		ConnectProxy: configSnapshotConnectProxy{
			ConfigSnapshotUpstreams: ConfigSnapshotUpstreams{
				Leaf:           leaf,
				UpstreamConfig: UpstreamsToMap(upstreams),
				DiscoveryChain: map[UpstreamID]*structs.CompiledDiscoveryChain{
					UpstreamIDFromString("default/bar/db"): dbChain,
				},
				WatchedUpstreamEndpoints: map[UpstreamID]map[string]structs.CheckServiceNodes{
					UpstreamIDFromString("default/bar/db"): {
						"db.bar.default.dc1": TestUpstreamNodes_Enterprise(t, "default"),
					},
				},
				WatchedGatewayEndpoints: map[UpstreamID]map[string]structs.CheckServiceNodes{
					UpstreamIDFromString("default/bar/db"): {
						"db.bar.default.dc1": TestGatewayNode_Enterprise(t, "default"),
					},
				},
			},
		},
		Datacenter: "dc1",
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
					Upstreams:              structs.TestUpstreams(t),
				},
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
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
					Upstreams:              structs.TestUpstreams(t),
				},
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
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
					Upstreams:              structs.TestUpstreams(t),
				},
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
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
					Upstreams:              structs.TestUpstreams(t),
				},
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
			},
			Checks: structs.HealthChecks{
				&structs.HealthCheck{
					Node:           "web-node-4",
					ServiceName:    "web-sidecar-proxy",
					Name:           "proxy-alive",
					Status:         "warning",
					EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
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
					Upstreams:              structs.TestUpstreams(t),
				},
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "bar"},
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
					Upstreams:              structs.TestUpstreams(t),
				},
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "bar"},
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
					Upstreams:              structs.TestUpstreams(t),
				},
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "bar"},
			},
		},
	}
}

func TestConfigSnapshotIngress_Enterprise(t testing.T) *ConfigSnapshot {
	roots, leaf := TestCerts_Enterprise(t)

	dbMeta := structs.EnterpriseMeta{Partition: "ap2", Namespace: "ns3"}
	dbChain := discoverychain.TestCompileConfigEntries(t, "db", dbMeta.Namespace, dbMeta.Partition, "dc1", connect.TestClusterID+".consul", nil)

	return &ConfigSnapshot{
		Kind:       structs.ServiceKindIngressGateway,
		Service:    "ingress-gateway",
		ProxyID:    structs.NewServiceID("ingress-gateway", nil),
		Address:    "1.2.3.4",
		Roots:      roots,
		Datacenter: "dc1",
		IngressGateway: configSnapshotIngressGateway{
			ConfigSnapshotUpstreams: ConfigSnapshotUpstreams{
				Leaf: leaf,
				DiscoveryChain: map[UpstreamID]*structs.CompiledDiscoveryChain{
					UpstreamIDFromString("ap2/ns3/db"): dbChain,
				},
				WatchedUpstreamEndpoints: map[UpstreamID]map[string]structs.CheckServiceNodes{
					UpstreamIDFromString("ap2/ns3/db"): {
						"db.ns3.ap2.dc1": TestUpstreamNodes_Enterprise(t, dbMeta.Partition),
					},
				},
			},
			Upstreams: map[IngressListenerKey]structs.Upstreams{
				{"http", 9191}: {
					{
						DestinationName:      "db",
						LocalBindPort:        9191,
						LocalBindAddress:     "2.3.4.5",
						DestinationPartition: dbMeta.Partition,
						DestinationNamespace: dbMeta.Namespace,
					},
				},
			},
			Listeners: map[IngressListenerKey]structs.IngressListener{
				{"http", 9191}: {
					Port:     9191,
					Protocol: "http",
					Services: []structs.IngressService{
						{
							Name:           "db",
							EnterpriseMeta: dbMeta,
						},
					},
				},
			},
		},
	}
}

func TestConfigSnapshotMeshGateway_Namespaces(t testing.T) *ConfigSnapshot {
	roots, _ := TestCerts_Enterprise(t)
	fooMeta := structs.EnterpriseMeta{Namespace: "foo"}
	barMeta := structs.EnterpriseMeta{Namespace: "bar"}

	return &ConfigSnapshot{
		Locality: GatewayKey{Datacenter: "dc1", Partition: acl.DefaultPartitionName},
		Kind:     structs.ServiceKindMeshGateway,
		Service:  "mesh-gateway",
		ProxyID:  structs.NewServiceID("mesh-gateway", nil),
		Address:  "1.2.3.4",
		Port:     8443,
		Proxy: structs.ConnectProxyConfig{
			Config: map[string]interface{}{},
		},
		TaggedAddresses: map[string]structs.ServiceAddress{
			structs.TaggedAddressLAN: {
				Address: "1.2.3.4",
				Port:    8443,
			},
			structs.TaggedAddressWAN: {
				Address: "198.18.0.1",
				Port:    443,
			},
		},
		Roots:      roots,
		Datacenter: "dc1",
		MeshGateway: configSnapshotMeshGateway{
			WatchedServices: map[structs.ServiceName]context.CancelFunc{
				structs.NewServiceName("web", &fooMeta): nil,
				structs.NewServiceName("api", &barMeta): nil,
			},
			WatchedServicesSet: true,
			WatchedGateways: map[string]context.CancelFunc{
				"dc2": nil,
			},
			ServiceGroups: map[structs.ServiceName]structs.CheckServiceNodes{
				structs.NewServiceName("web", &fooMeta): TestGatewayServiceGroupWebDC1_Enterprise(t),
				structs.NewServiceName("api", &barMeta): TestGatewayServiceGroupApiDC1_Enterprise(t),
			},
			GatewayGroups: map[string]structs.CheckServiceNodes{
				"dc2": TestGatewayNodesDC2(t),
			},
		},
	}
}

func TestConfigSnapshotMeshGateway_Partitions(t testing.T) *ConfigSnapshot {
	roots, _ := TestCerts_Enterprise(t)

	return &ConfigSnapshot{
		Locality: GatewayKey{Datacenter: "dc1", Partition: acl.DefaultPartitionName},
		Kind:     structs.ServiceKindMeshGateway,
		Service:  "mesh-gateway",
		ProxyID:  structs.NewServiceID("mesh-gateway", nil),
		Address:  "1.2.3.4",
		Port:     8443,
		Proxy: structs.ConnectProxyConfig{
			Config: map[string]interface{}{},
		},
		TaggedAddresses: map[string]structs.ServiceAddress{
			structs.TaggedAddressLAN: {
				Address: "1.2.3.4",
				Port:    8443,
			},
			structs.TaggedAddressWAN: {
				Address: "198.18.0.1",
				Port:    443,
			},
		},
		Roots:      roots,
		Datacenter: "dc1",
		MeshGateway: configSnapshotMeshGateway{
			WatchedServicesSet: true,
			WatchedGateways: map[string]context.CancelFunc{
				"dc2":     nil,
				"zip.dc1": nil,
			},
			GatewayGroups: map[string]structs.CheckServiceNodes{
				"dc2":     TestGatewayNodesDC2(t),
				"zip.dc1": TestGatewayNode_Enterprise(t, "zip"),
			},
		},
	}
}
