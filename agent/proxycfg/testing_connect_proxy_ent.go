//go:build consulent
// +build consulent

package proxycfg

import (
	"github.com/mitchellh/go-testing-interface"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/configentry"
	"github.com/hashicorp/consul/agent/connect"
	"github.com/hashicorp/consul/agent/consul/discoverychain"
	"github.com/hashicorp/consul/agent/structs"
)

// Setup:
// - web sidecar in default partition with two upstreams: zip/bar/db and zap/foo/cache
// - cache is reached via local mesh gateway in zip partition of dc1
// - db is reached via remote mesh gateway in default partition of dc1
func TestConfigSnapshot_Partitions(
	t testing.T,
	mgwEnabled bool,
	nsFn func(ns *structs.NodeService),
	extraUpdates []UpdateEvent,
) *ConfigSnapshot {
	roots, leaf := TestCerts_Enterprise(t)

	dbConfigEntry := &structs.ServiceConfigEntry{
		Kind: structs.ServiceDefaults,
		EnterpriseMeta: acl.EnterpriseMeta{
			Partition: "zip",
			Namespace: "bar",
		},
		Name: "db",
		MeshGateway: structs.MeshGatewayConfig{
			Mode: structs.MeshGatewayModeRemote,
		},
	}
	cacheConfigEntry := &structs.ServiceConfigEntry{
		Kind: structs.ServiceDefaults,
		EnterpriseMeta: acl.EnterpriseMeta{
			Partition: "zap",
			Namespace: "foo",
		},
		Name: "cache",
		MeshGateway: structs.MeshGatewayConfig{
			Mode: structs.MeshGatewayModeLocal,
		},
	}
	if !mgwEnabled {
		dbConfigEntry.MeshGateway.Mode = structs.MeshGatewayModeNone
		cacheConfigEntry.MeshGateway.Mode = structs.MeshGatewayModeNone
	}

	dbSet := configentry.NewDiscoveryChainSet()
	dbSet.AddEntries(dbConfigEntry)

	cacheSet := configentry.NewDiscoveryChainSet()
	cacheSet.AddEntries(cacheConfigEntry)

	var (
		upstreams = structs.Upstreams{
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
		dbUpstream    = upstreams[0]
		cacheUpstream = upstreams[1]

		dbUID    = NewUpstreamID(&dbUpstream)
		cacheUID = NewUpstreamID(&cacheUpstream)

		webSN = structs.ServiceIDString("web", nil)

		dbChain    = discoverychain.TestCompileConfigEntries(t, "db", "bar", "zip", "dc1", connect.TestClusterID+".consul", nil, dbSet)
		cacheChain = discoverychain.TestCompileConfigEntries(t, "cache", "foo", "zap", "dc1", connect.TestClusterID+".consul", nil, cacheSet)
	)

	baseEvents := []UpdateEvent{
		{
			CorrelationID: rootsWatchID,
			Result:        roots,
		},
		{
			CorrelationID: leafWatchID,
			Result:        leaf,
		},
		{
			CorrelationID: intentionsWatchID,
			Result:        structs.SimplifiedIntentions{}, // no intentions defined
		},
		{
			CorrelationID: svcChecksWatchIDPrefix + webSN,
			Result:        []structs.CheckType{},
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
				Nodes: TestUpstreamNodes_Enterprise(t, "zip"),
			},
		},
		{
			CorrelationID: "mesh-gateway:zip.dc1:" + dbUID.String(),
			Result: &structs.IndexedCheckServiceNodes{
				Nodes: nil,
			},
		},
		{
			CorrelationID: "discovery-chain:" + cacheUID.String(),
			Result: &structs.DiscoveryChainResponse{
				Chain: cacheChain,
			},
		},
		{
			CorrelationID: "upstream-target:" + cacheChain.ID() + ":" + cacheUID.String(),
			Result: &structs.IndexedCheckServiceNodes{
				Nodes: TestUpstreamNodesAlternate_Enterprise(t, "zap"),
			},
		},
		{
			CorrelationID: "mesh-gateway:zap.dc1:" + cacheUID.String(),
			Result: &structs.IndexedCheckServiceNodes{
				Nodes: nil,
			},
		},
	}

	if mgwEnabled {
		baseEvents = testSpliceEvents(baseEvents, []UpdateEvent{
			{
				CorrelationID: "mesh-gateway:zip.dc1:" + dbUID.String(),
				Result: &structs.IndexedCheckServiceNodes{
					// remote mgw mode means the partition of the destination
					Nodes: TestGatewayNode_Enterprise(t, "zip"),
				},
			},
			{
				CorrelationID: "mesh-gateway:dc1:" + cacheUID.String(),
				Result: &structs.IndexedCheckServiceNodes{
					// local mgw mode means the partition of the caller
					Nodes: TestGatewayNodeAlternate_Enterprise(t, "default"),
				},
			},
		})
	}

	return testConfigSnapshotFixture(t, &structs.NodeService{
		Kind:    structs.ServiceKindConnectProxy,
		Service: "web-sidecar-proxy",
		Address: "0.0.0.0",
		Port:    9999,
		Proxy: structs.ConnectProxyConfig{
			DestinationServiceID:   "web",
			DestinationServiceName: "web",
			LocalServiceAddress:    "127.0.0.1",
			LocalServicePort:       8080,
			Upstreams:              upstreams,
		},
		Meta:            nil,
		TaggedAddresses: nil,
	}, nsFn, nil, testSpliceEvents(baseEvents, extraUpdates))
}

// TestConfigSnapshot returns a fully populated snapshot
func TestConfigSnapshot_Enterprise(t testing.T) *ConfigSnapshot {
	roots, leaf := TestCerts_Enterprise(t)

	set := configentry.NewDiscoveryChainSet()
	set.AddEntries(&structs.ServiceConfigEntry{
		Kind: structs.ServiceDefaults,
		EnterpriseMeta: acl.EnterpriseMeta{
			Partition: "default",
			Namespace: "bar",
		},
		Name: "db",
		MeshGateway: structs.MeshGatewayConfig{
			Mode: structs.MeshGatewayModeLocal,
		},
	})

	var (
		upstreams  = structs.TestUpstreams_Enterprise(t)
		dbUpstream = upstreams[0]

		dbUID = NewUpstreamID(&dbUpstream)

		webSN = structs.ServiceIDString("web", nil)

		// no entries implies we'll get a default chain
		dbChain = discoverychain.TestCompileConfigEntries(t, "db", "bar", "default", "dc1", connect.TestClusterID+".consul", nil, set)
	)

	baseEvents := []UpdateEvent{
		{
			CorrelationID: rootsWatchID,
			Result:        roots,
		},
		{
			CorrelationID: leafWatchID,
			Result:        leaf,
		},
		{
			CorrelationID: intentionsWatchID,
			Result:        structs.SimplifiedIntentions{}, // no intentions defined
		},
		{
			CorrelationID: svcChecksWatchIDPrefix + webSN,
			Result:        []structs.CheckType{},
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
				Nodes: TestUpstreamNodes_Enterprise(t, "default"),
			},
		},
		{
			CorrelationID: "mesh-gateway:dc1:" + dbUID.String(),
			Result: &structs.IndexedCheckServiceNodes{
				Nodes: TestGatewayNode_Enterprise(t, "default"),
			},
		},
	}

	return testConfigSnapshotFixture(t, &structs.NodeService{
		Kind:           structs.ServiceKindConnectProxy,
		Service:        "web-sidecar-proxy",
		EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		Address:        "0.0.0.0",
		Port:           9999,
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
		Meta:            nil,
		TaggedAddresses: nil,
	}, nil, nil, baseEvents)
}
