//go:build consulent
// +build consulent

package extensionruntime

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/configentry"
	"github.com/hashicorp/consul/agent/connect"
	"github.com/hashicorp/consul/agent/consul/discoverychain"
	"github.com/hashicorp/consul/agent/proxycfg"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/envoyextensions/extensioncommon"
)

func TestGetRuntimeConfigurations_TerminatingGateway(t *testing.T) {
	snap := proxycfg.TestConfigSnapshotTerminatingGatewayEnterpriseWithLambdaServiceAndServiceResolvers(t)

	var (
		webService = api.CompoundServiceName{
			Name:      "web",
			Partition: "web-part",
			Namespace: "web-ns",
		}
		apiService = api.CompoundServiceName{
			Name:      "api",
			Partition: "default",
			Namespace: "api-ns",
		}
		dbService = api.CompoundServiceName{
			Name:      "db",
			Partition: "db-part",
			Namespace: "default",
		}
		cacheService = api.CompoundServiceName{
			Name:      "cache",
			Partition: "default",
			Namespace: "default",
		}
	)

	expected := map[api.CompoundServiceName][]extensioncommon.RuntimeConfig{
		apiService:   {},
		cacheService: {},
		dbService:    {},
		webService: {
			{
				EnvoyExtension: api.EnvoyExtension{
					Name: api.BuiltinAWSLambdaExtension,
					Arguments: map[string]interface{}{
						"ARN":            "arn:aws:lambda:us-east-1:111111111111:function:lambda-1234",
						"InvocationMode": "asynchronous",
					},
				},
				ServiceName:           webService,
				IsSourcedFromUpstream: true,
				Upstreams: map[api.CompoundServiceName]*extensioncommon.UpstreamData{
					apiService: {
						PrimarySNI: "api.api-ns.dc1.internal.11111111-2222-3333-4444-555555555555.consul",
						SNIs: map[string]struct{}{
							"api.api-ns.dc1.internal.11111111-2222-3333-4444-555555555555.consul": {},
						},
						EnvoyID:           "default/api-ns/api",
						OutgoingProxyKind: "terminating-gateway",
					},
					cacheService: {
						PrimarySNI: "cache.default.dc1.internal.11111111-2222-3333-4444-555555555555.consul",
						SNIs: map[string]struct{}{
							"cache.default.dc1.internal.11111111-2222-3333-4444-555555555555.consul": {},
						},
						EnvoyID:           "cache",
						OutgoingProxyKind: "terminating-gateway",
					},
					dbService: {
						PrimarySNI: "db.default.db-part.dc1.internal-v1.11111111-2222-3333-4444-555555555555.consul",
						SNIs: map[string]struct{}{
							"db.default.db-part.dc1.internal-v1.11111111-2222-3333-4444-555555555555.consul": {},
						},
						EnvoyID:           "db-part/default/db",
						OutgoingProxyKind: "terminating-gateway",
					},
					webService: {
						PrimarySNI: "web.web-ns.web-part.dc1.internal-v1.11111111-2222-3333-4444-555555555555.consul",
						SNIs: map[string]struct{}{
							"canary1.web.web-ns.web-part.dc1.internal-v1.11111111-2222-3333-4444-555555555555.consul": {},
							"canary2.web.web-ns.web-part.dc1.internal-v1.11111111-2222-3333-4444-555555555555.consul": {},
							"web.web-ns.web-part.dc1.internal-v1.11111111-2222-3333-4444-555555555555.consul":         {},
						},
						EnvoyID:           "web-part/web-ns/web",
						OutgoingProxyKind: "terminating-gateway",
					},
				},
				Kind: api.ServiceKindTerminatingGateway,
			},
		},
	}

	require.Equal(t, expected, GetRuntimeConfigurations(snap))
}

func TestGetRuntimeConfigurations_ConnectProxy(t *testing.T) {
	dbService := api.CompoundServiceName{
		Name:      "db",
		Partition: "zip",
		Namespace: "bar",
	}
	cacheService := api.CompoundServiceName{
		Name:      "cache",
		Partition: "zap",
		Namespace: "foo",
	}
	webService := api.CompoundServiceName{
		Name:      "web",
		Partition: "part1",
		Namespace: "ns1",
	}

	envoyExtensions := []structs.EnvoyExtension{
		{
			Name: api.BuiltinAWSLambdaExtension,
			Arguments: map[string]interface{}{
				"ARN":                "arn:aws:lambda:us-east-1:111111111111:function:lambda-1234",
				"PayloadPassthrough": true,
			},
		},
	}

	serviceDefaults := &structs.ServiceConfigEntry{
		Kind:            structs.ServiceDefaults,
		Name:            "db",
		EnvoyExtensions: envoyExtensions,
		EnterpriseMeta: acl.EnterpriseMeta{
			Partition: "zip",
			Namespace: "bar",
		},
	}

	serviceResolver := &structs.ServiceResolverConfigEntry{
		Kind: structs.ServiceResolver,
		Name: "db",
		EnterpriseMeta: acl.EnterpriseMeta{
			Partition: "zip",
			Namespace: "bar",
		},
		Failover: map[string]structs.ServiceResolverFailover{
			"*": {
				Targets: []structs.ServiceResolverFailoverTarget{
					{Service: "db-v2"},
					{Partition: "ap5"},
				},
			},
		},
	}

	dbUID := proxycfg.NewUpstreamID(&structs.Upstream{
		DestinationName:      "db",
		DestinationNamespace: "bar",
		DestinationPartition: "zip",
		LocalBindPort:        9191,
	})
	set := configentry.NewDiscoveryChainSet()
	set.AddEntries(serviceDefaults, serviceResolver)
	dbChain := discoverychain.TestCompileConfigEntries(t, "db", "bar", "zip", "dc1", connect.TestClusterID+".consul", nil, set)

	// Setup a snapshot where the db upstream is on a connect proxy.
	snapConnect := proxycfg.TestConfigSnapshot_Partitions(t, false, func(ns *structs.NodeService) {
		ns.EnterpriseMeta.Namespace = "ns1"
		ns.EnterpriseMeta.Partition = "part1"
	}, []proxycfg.UpdateEvent{
		{
			CorrelationID: "discovery-chain:" + dbUID.String(),
			Result: &structs.DiscoveryChainResponse{
				Chain: dbChain,
			},
		},
	})

	// Setup a snapshot where the db upstream is on a terminating gateway.
	upstreamNodes := proxycfg.TestUpstreamNodes_Enterprise(t, "zip")
	for _, node := range upstreamNodes {
		node.Service.Kind = structs.ServiceKindTerminatingGateway
	}
	snapTermGw := proxycfg.TestConfigSnapshot_Partitions(t, false, func(ns *structs.NodeService) {
		ns.EnterpriseMeta.Namespace = "ns1"
		ns.EnterpriseMeta.Partition = "part1"
	}, []proxycfg.UpdateEvent{
		{
			CorrelationID: "discovery-chain:" + dbUID.String(),
			Result: &structs.DiscoveryChainResponse{
				Chain: dbChain,
			},
		},
		{
			CorrelationID: "upstream-target:" + dbChain.ID() + ":" + dbUID.String(),
			Result: &structs.IndexedCheckServiceNodes{
				// upstreamNodes is set up with service kind terminating gateway, so this upstream should not be patched.
				Nodes: upstreamNodes,
			},
		},
	})

	// Setup a snapshot where the local service web has an extension.
	snapWebConnect := proxycfg.TestConfigSnapshot_Partitions(t, false, func(ns *structs.NodeService) {
		ns.EnterpriseMeta.Namespace = "ns1"
		ns.EnterpriseMeta.Partition = "part1"
		ns.Proxy.EnvoyExtensions = envoyExtensions
	}, nil)

	type testCase struct {
		snapshot *proxycfg.ConfigSnapshot
		expected map[api.CompoundServiceName][]extensioncommon.RuntimeConfig
	}
	cases := map[string]testCase{
		"connect proxy upstream": {
			snapshot: snapConnect,
			expected: map[api.CompoundServiceName][]extensioncommon.RuntimeConfig{
				cacheService: {},
				dbService: {
					{
						EnvoyExtension: api.EnvoyExtension{
							Name: api.BuiltinAWSLambdaExtension,
							Arguments: map[string]interface{}{
								"ARN":                "arn:aws:lambda:us-east-1:111111111111:function:lambda-1234",
								"PayloadPassthrough": true,
							},
						},
						ServiceName:           dbService,
						IsSourcedFromUpstream: true,
						Upstreams: map[api.CompoundServiceName]*extensioncommon.UpstreamData{
							cacheService: {
								PrimarySNI: "cache.foo.zap.dc1.internal-v1.11111111-2222-3333-4444-555555555555.consul",
								SNIs: map[string]struct{}{
									"cache.foo.zap.dc1.internal-v1.11111111-2222-3333-4444-555555555555.consul": {},
								},
								EnvoyID:           "zap/foo/cache",
								OutgoingProxyKind: "connect-proxy",
							},
							dbService: {
								PrimarySNI: "db.bar.zip.dc1.internal-v1.11111111-2222-3333-4444-555555555555.consul",
								SNIs: map[string]struct{}{
									"db.bar.zip.dc1.internal-v1.11111111-2222-3333-4444-555555555555.consul":    {},
									"db-v2.bar.zip.dc1.internal-v1.11111111-2222-3333-4444-555555555555.consul": {},
									"db.bar.ap5.dc1.internal-v1.11111111-2222-3333-4444-555555555555.consul":    {},
								},
								EnvoyID:           "zip/bar/db",
								OutgoingProxyKind: "connect-proxy",
							},
						},
						Kind: api.ServiceKindConnectProxy,
					},
				},
				webService: {},
			},
		},
		"terminating gateway upstream": {
			snapshot: snapTermGw,
			expected: map[api.CompoundServiceName][]extensioncommon.RuntimeConfig{
				cacheService: {},
				dbService: {
					{
						EnvoyExtension: api.EnvoyExtension{
							Name: api.BuiltinAWSLambdaExtension,
							Arguments: map[string]interface{}{
								"ARN":                "arn:aws:lambda:us-east-1:111111111111:function:lambda-1234",
								"PayloadPassthrough": true,
							},
						},
						ServiceName:           dbService,
						IsSourcedFromUpstream: true,
						Upstreams: map[api.CompoundServiceName]*extensioncommon.UpstreamData{
							cacheService: {
								PrimarySNI: "cache.foo.zap.dc1.internal-v1.11111111-2222-3333-4444-555555555555.consul",
								SNIs: map[string]struct{}{
									"cache.foo.zap.dc1.internal-v1.11111111-2222-3333-4444-555555555555.consul": {},
								},
								EnvoyID:           "zap/foo/cache",
								OutgoingProxyKind: "connect-proxy",
							},
							dbService: {
								PrimarySNI: "db.bar.zip.dc1.internal-v1.11111111-2222-3333-4444-555555555555.consul",
								SNIs: map[string]struct{}{
									"db.bar.zip.dc1.internal-v1.11111111-2222-3333-4444-555555555555.consul":    {},
									"db-v2.bar.zip.dc1.internal-v1.11111111-2222-3333-4444-555555555555.consul": {},
									"db.bar.ap5.dc1.internal-v1.11111111-2222-3333-4444-555555555555.consul":    {},
								},
								EnvoyID:           "zip/bar/db",
								OutgoingProxyKind: "terminating-gateway",
							},
						},
						Kind: api.ServiceKindConnectProxy,
					},
				},
				webService: {},
			},
		},
		"local service with extension": {
			snapshot: snapWebConnect,
			expected: map[api.CompoundServiceName][]extensioncommon.RuntimeConfig{
				cacheService: {},
				dbService:    {},
				webService: {
					{
						EnvoyExtension: api.EnvoyExtension{
							Name: api.BuiltinAWSLambdaExtension,
							Arguments: map[string]interface{}{
								"ARN":                "arn:aws:lambda:us-east-1:111111111111:function:lambda-1234",
								"PayloadPassthrough": true,
							},
						},
						ServiceName:           webService,
						IsSourcedFromUpstream: false,
						Upstreams: map[api.CompoundServiceName]*extensioncommon.UpstreamData{
							cacheService: {
								PrimarySNI: "cache.foo.zap.dc1.internal-v1.11111111-2222-3333-4444-555555555555.consul",
								SNIs: map[string]struct{}{
									"cache.foo.zap.dc1.internal-v1.11111111-2222-3333-4444-555555555555.consul": {},
								},
								EnvoyID:           "zap/foo/cache",
								OutgoingProxyKind: "connect-proxy",
							},
							dbService: {
								PrimarySNI: "db.bar.zip.dc1.internal-v1.11111111-2222-3333-4444-555555555555.consul",
								SNIs: map[string]struct{}{
									"db.bar.zip.dc1.internal-v1.11111111-2222-3333-4444-555555555555.consul": {},
								},
								EnvoyID:           "zip/bar/db",
								OutgoingProxyKind: "connect-proxy",
							},
						},
						Kind: api.ServiceKindConnectProxy,
					},
				},
			},
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, tc.expected, GetRuntimeConfigurations(tc.snapshot))
		})
	}
}
