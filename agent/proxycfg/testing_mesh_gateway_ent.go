//go:build consulent
// +build consulent

package proxycfg

import (
	"time"

	"github.com/mitchellh/go-testing-interface"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/connect"
	"github.com/hashicorp/consul/agent/consul/discoverychain"
	"github.com/hashicorp/consul/agent/structs"
)

func TestConfigSnapshotMeshGateway_Namespaces(t testing.T) *ConfigSnapshot {
	roots, _ := TestCerts_Enterprise(t)

	var (
		fooMeta = acl.EnterpriseMeta{Namespace: "foo"}
		web     = structs.NewServiceName("web", &fooMeta)

		barMeta = acl.EnterpriseMeta{Namespace: "bar"}
		api     = structs.NewServiceName("api", &barMeta)
	)

	baseEvents := []UpdateEvent{
		{
			CorrelationID: rootsWatchID,
			Result:        roots,
		},
		{
			CorrelationID: serviceListWatchID,
			Result: &structs.IndexedServiceList{
				Services: []structs.ServiceName{
					web,
					api,
				},
			},
		},
		{
			CorrelationID: serviceResolversWatchID,
			Result: &structs.IndexedConfigEntries{
				Kind:    structs.ServiceResolver,
				Entries: nil,
			},
		},
		{
			CorrelationID: datacentersWatchID,
			Result:        &[]string{"dc1", "dc2"},
		},
		{
			CorrelationID: exportingPartitionsWatchID,
			Result: &structs.IndexedPartitionNames{
				Partitions: []string{"default"},
			},
		},
		{
			CorrelationID: "mesh-gateway:dc2",
			Result: &structs.IndexedNodesWithGateways{
				Nodes: TestGatewayNodesDC2(t),
			},
		},
		{
			CorrelationID: "connect-service:" + web.String(),
			Result: &structs.IndexedCheckServiceNodes{
				Nodes: TestGatewayServiceGroupWebDC1_Enterprise(t),
			},
		},
		{
			CorrelationID: "connect-service:" + api.String(),
			Result: &structs.IndexedCheckServiceNodes{
				Nodes: TestGatewayServiceGroupApiDC1_Enterprise(t),
			},
		},
	}

	return testConfigSnapshotFixture(t, &structs.NodeService{
		Kind:    structs.ServiceKindMeshGateway,
		Service: "mesh-gateway",
		Address: "1.2.3.4",
		Port:    8443,
		Proxy: structs.ConnectProxyConfig{
			Config: map[string]interface{}{},
		},
		Meta: make(map[string]string),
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
	}, nil, nil, baseEvents)
}

func TestConfigSnapshotMeshGateway_Partitions(t testing.T) *ConfigSnapshot {
	roots, _ := TestCerts_Enterprise(t)

	baseEvents := []UpdateEvent{
		{
			CorrelationID: rootsWatchID,
			Result:        roots,
		},
		{
			CorrelationID: serviceListWatchID,
			Result: &structs.IndexedServiceList{
				Services: nil,
			},
		},
		{
			CorrelationID: serviceResolversWatchID,
			Result: &structs.IndexedConfigEntries{
				Kind:    structs.ServiceResolver,
				Entries: nil,
			},
		},
		{
			CorrelationID: datacentersWatchID,
			Result:        &[]string{"dc1", "dc2"},
		},
		{
			CorrelationID: exportingPartitionsWatchID,
			Result: &structs.IndexedPartitionNames{
				Partitions: []string{"default", "zip"},
			},
		},
		{
			CorrelationID: "mesh-gateway:dc2",
			Result: &structs.IndexedNodesWithGateways{
				Nodes: TestGatewayNodesDC2(t),
			},
		},
		{
			CorrelationID: "mesh-gateway:zip.dc1",
			Result: &structs.IndexedNodesWithGateways{
				Nodes: TestGatewayNode_Enterprise(t, "zip"),
			},
		},
	}

	return testConfigSnapshotFixture(t, &structs.NodeService{
		Kind:    structs.ServiceKindMeshGateway,
		Service: "mesh-gateway",
		Address: "1.2.3.4",
		Port:    8443,
		Proxy: structs.ConnectProxyConfig{
			Config: map[string]interface{}{},
		},
		Meta: make(map[string]string),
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
	}, nil, nil, baseEvents)
}

func TestConfigSnapshotPeeredMeshGateway_WithCrossPartitionChain(t testing.T) *ConfigSnapshot {
	// NOTE: in this test the mesh gateway is in partition=ap1
	roots, leaf := TestCertsForMeshGateway_Enterprise(t)

	var (
		ap1Default = acl.EnterpriseMeta{Partition: "ap1", Namespace: "default"}
		ap2Default = acl.EnterpriseMeta{Partition: "ap2", Namespace: "default"}
	)

	entries := []structs.ConfigEntry{
		&structs.ProxyConfigEntry{
			Kind:           structs.ProxyDefaults,
			Name:           structs.ProxyConfigGlobal,
			EnterpriseMeta: ap1Default,
			Config: map[string]interface{}{
				"protocol": "http",
			},
		},
		&structs.ProxyConfigEntry{
			Kind:           structs.ProxyDefaults,
			Name:           structs.ProxyConfigGlobal,
			EnterpriseMeta: ap2Default,
			Config: map[string]interface{}{
				"protocol": "http",
			},
		},
		&structs.ServiceResolverConfigEntry{
			Kind:           structs.ServiceResolver,
			Name:           "db",
			EnterpriseMeta: ap1Default,
			ConnectTimeout: 33 * time.Second,
		},
		&structs.ServiceSplitterConfigEntry{
			Kind:           structs.ServiceSplitter,
			Name:           "db",
			EnterpriseMeta: ap1Default,
			Splits: []structs.ServiceSplit{
				{Weight: 50, Service: "alt", Partition: "ap1"},
				{Weight: 40, Service: "db", Partition: "ap1"},
				{Weight: 10, Service: "cross", Partition: "ap2"},
			},
		},
	}
	for _, entry := range entries {
		require.NoError(t, entry.Normalize())
		require.NoError(t, entry.Validate())
	}

	var (
		dbSN  = structs.NewServiceName("db", &ap1Default)
		altSN = structs.NewServiceName("alt", &ap1Default)

		dbChain = discoverychain.TestCompileConfigEntries(t, "db", "default", "ap1", "dc1", connect.TestClusterID+".consul", nil, entries...)
	)

	baseEvents := []UpdateEvent{
		{
			CorrelationID: rootsWatchID,
			Result:        roots,
		},
		{
			CorrelationID: peeringTrustBundlesWatchID,
			Result:        TestPeerTrustBundles(t),
		},
		{
			CorrelationID: serviceListWatchID,
			Result: &structs.IndexedServiceList{
				Services: []structs.ServiceName{
					dbSN,
					altSN,
				},
			},
		},
		{
			CorrelationID: serviceResolversWatchID,
			Result: &structs.IndexedConfigEntries{
				Kind:    structs.ServiceResolver,
				Entries: nil,
			},
		},
		{
			CorrelationID: datacentersWatchID,
			Result:        &[]string{"dc1"},
		},
		{
			CorrelationID: meshConfigEntryID,
			Result: &structs.ConfigEntryResponse{
				Entry: nil,
			},
		},
		{
			CorrelationID: exportedServiceListWatchID,
			Result: &structs.IndexedExportedServiceList{
				Services: map[string]structs.ServiceList{
					"peer-a": []structs.ServiceName{dbSN},
				},
			},
		},
		{
			CorrelationID: leafWatchID,
			Result:        leaf,
		},
		{
			CorrelationID: exportingPartitionsWatchID,
			Result: &structs.IndexedPartitionNames{
				Partitions: []string{"ap1"},
			},
		},
		{
			CorrelationID: "mesh-gateway:ap2.dc1",
			Result: &structs.IndexedNodesWithGateways{
				Nodes: TestGatewayNode_Enterprise(t, "ap2"),
			},
		},
		{
			CorrelationID: "discovery-chain:" + dbSN.String(),
			Result: &structs.DiscoveryChainResponse{
				Chain: dbChain,
			},
		},
		{
			CorrelationID: "connect-service:" + dbSN.String(),
			Result: &structs.IndexedCheckServiceNodes{
				Nodes: TestUpstreamServiceNodes_Enterprise(t, "db", "default", "ap1"),
			},
		},
		{
			CorrelationID: "connect-service:" + altSN.String(),
			Result: &structs.IndexedCheckServiceNodes{
				Nodes: TestUpstreamServiceNodes_Enterprise(t, "alt", "default", "ap1"),
			},
		},
	}

	return testConfigSnapshotFixture(t, &structs.NodeService{
		Kind:    structs.ServiceKindMeshGateway,
		Service: "mesh-gateway",
		Address: "1.2.3.4",
		Port:    8443,
		Proxy: structs.ConnectProxyConfig{
			Config: map[string]interface{}{},
		},
		Meta:           make(map[string]string),
		EnterpriseMeta: ap1Default,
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
	}, nil, nil, baseEvents)
}
