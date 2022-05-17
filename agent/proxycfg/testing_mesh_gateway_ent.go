//go:build consulent
// +build consulent

package proxycfg

import (
	"github.com/mitchellh/go-testing-interface"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/cache"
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

	baseEvents := []cache.UpdateEvent{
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

	baseEvents := []cache.UpdateEvent{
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
