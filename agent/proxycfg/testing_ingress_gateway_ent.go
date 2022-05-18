//go:build consulent
// +build consulent

package proxycfg

import (
	"github.com/mitchellh/go-testing-interface"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/cache"
	"github.com/hashicorp/consul/agent/connect"
	"github.com/hashicorp/consul/agent/consul/discoverychain"
	"github.com/hashicorp/consul/agent/structs"
)

func TestConfigSnapshotIngress_Enterprise(t testing.T) *ConfigSnapshot {
	var (
		dbMeta  = acl.EnterpriseMeta{Partition: "ap2", Namespace: "ns3"}
		db      = structs.NewServiceName("db", &dbMeta)
		dbUID   = NewUpstreamIDFromServiceName(db)
		dbChain = discoverychain.TestCompileConfigEntries(t, "db", dbMeta.Namespace, dbMeta.Partition, "dc1", connect.TestClusterID+".consul", nil)
	)

	return TestConfigSnapshotIngressGateway(t, false, "http", "default", nil, func(entry *structs.IngressGatewayConfigEntry) {
		entry.Listeners = []structs.IngressListener{
			{
				Port:     9191,
				Protocol: "http",
				Services: []structs.IngressService{
					{
						Name:           "db",
						EnterpriseMeta: dbMeta,
					},
				},
			},
		}
	}, []cache.UpdateEvent{
		{
			CorrelationID: gatewayServicesWatchID,
			Result: &structs.IndexedGatewayServices{
				Services: []*structs.GatewayService{
					{
						Service:  db,
						Port:     9191,
						Protocol: "http",
					},
				},
			},
		},
		{
			CorrelationID: "discovery-chain:" + dbUID.String(),
			Result: &structs.DiscoveryChainResponse{
				Chain: dbChain,
			},
		},
		{
			CorrelationID: "upstream-target:" + dbChain.ID() + ":" + dbUID.String(),
			Result: &structs.IndexedCheckServiceNodes{
				Nodes: TestUpstreamNodes_Enterprise(t, dbMeta.Partition),
			},
		},
	})
}

func TestConfigSnapshotIngressGatewaySDS_NamespaceKitchenSink_Enterprise(t testing.T) *ConfigSnapshot {
	// Verify the SDS configuration for ingress actually handles namespaces
	// properly.
	var (
		ns1Meta    = &acl.EnterpriseMeta{Partition: "default", Namespace: "ns1"}
		s1ns1      = structs.NewServiceName("s1", ns1Meta)
		s1ns1UID   = NewUpstreamIDFromServiceName(s1ns1)
		s1ns1Chain = discoverychain.TestCompileConfigEntries(t, "s1", "ns1", "default", "dc1", connect.TestClusterID+".consul", nil)

		s1      = structs.NewServiceName("s1", nil)
		s1UID   = NewUpstreamIDFromServiceName(s1)
		s1Chain = discoverychain.TestCompileConfigEntries(t, "s1", "default", "default", "dc1", connect.TestClusterID+".consul", nil)

		ns2Meta    = &acl.EnterpriseMeta{Partition: "default", Namespace: "ns2"}
		s2ns2      = structs.NewServiceName("s2", ns2Meta)
		s2ns2UID   = NewUpstreamIDFromServiceName(s2ns2)
		s2ns2Chain = discoverychain.TestCompileConfigEntries(t, "s2", "ns2", "default", "dc1", connect.TestClusterID+".consul", nil)
	)

	return TestConfigSnapshotIngressGateway(t, true, "tcp", "default", nil, func(entry *structs.IngressGatewayConfigEntry) {
		// Disable GW-level defaults so we can test only service-level
		entry.TLS = structs.GatewayTLSConfig{}

		entry.Listeners = []structs.IngressListener{
			{
				Port:     8080,
				Protocol: "http",
				Services: []structs.IngressService{
					{
						Name:           "s1",
						EnterpriseMeta: *ns1Meta,
						Hosts:          []string{"s1.example.com"},
						TLS: &structs.GatewayServiceTLSConfig{
							SDS: &structs.GatewayTLSSDSConfig{
								ClusterName:  "sds-cluster-1",
								CertResource: "s1.example.com-cert",
							},
						},
					},
					{
						Name:  "s1",
						Hosts: []string{"s1.example.com"},
						TLS: &structs.GatewayServiceTLSConfig{
							SDS: &structs.GatewayTLSSDSConfig{
								ClusterName:  "sds-cluster-1",
								CertResource: "s1.example.com-cert",
							},
						},
					},
					{
						Name:           "s2",
						EnterpriseMeta: *ns2Meta,
						// s2 uses the default listener cert
					},
				},
				TLS: &structs.GatewayTLSConfig{
					SDS: &structs.GatewayTLSSDSConfig{
						ClusterName:  "sds-cluster-2",
						CertResource: "*.example.com-cert",
					},
				},
			},
		}
	}, []cache.UpdateEvent{
		{
			CorrelationID: gatewayServicesWatchID,
			Result: &structs.IndexedGatewayServices{
				Services: []*structs.GatewayService{
					{
						Service:  s1ns1,
						Port:     8080,
						Protocol: "http",
					},
					{
						Service:  s1,
						Port:     8080,
						Protocol: "http",
					},
					{
						Service:  s2ns2,
						Port:     8080,
						Protocol: "http",
					},
				},
			},
		},
		{
			CorrelationID: "discovery-chain:" + s1ns1.String(),
			Result: &structs.DiscoveryChainResponse{
				Chain: s1ns1Chain,
			},
		},
		{
			CorrelationID: "upstream-target:" + s1ns1Chain.ID() + ":" + s1ns1UID.String(),
			Result: &structs.IndexedCheckServiceNodes{
				Nodes: TestUpstreamNodes(t, "s1ns1"),
			},
		},
		{
			CorrelationID: "discovery-chain:" + s1.String(),
			Result: &structs.DiscoveryChainResponse{
				Chain: s1Chain,
			},
		},
		{
			CorrelationID: "upstream-target:" + s1Chain.ID() + ":" + s1UID.String(),
			Result: &structs.IndexedCheckServiceNodes{
				Nodes: TestUpstreamNodes(t, "s1"),
			},
		},
		{
			CorrelationID: "discovery-chain:" + s2ns2.String(),
			Result: &structs.DiscoveryChainResponse{
				Chain: s2ns2Chain,
			},
		},
		{
			CorrelationID: "upstream-target:" + s2ns2Chain.ID() + ":" + s2ns2UID.String(),
			Result: &structs.IndexedCheckServiceNodes{
				Nodes: TestUpstreamNodes(t, "s2ns2"),
			},
		},
	})
}
