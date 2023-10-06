//go:build consulent
// +build consulent

package configentry

import (
	"testing"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/go-hclog"
	"github.com/hashicorp/go-memdb"
	"github.com/stretchr/testify/require"
)

type fakeStore struct {
	conf *ResolvedServiceConfigSet
}

func (s *fakeStore) ReadResolvedServiceConfigEntries(memdb.WatchSet, string, *acl.EnterpriseMeta, []structs.ServiceID, structs.ProxyMode) (uint64, *ResolvedServiceConfigSet, error) {
	if s.conf == nil {
		return 0, &ResolvedServiceConfigSet{}, nil
	}
	return 0, s.conf, nil
}

// Tests that upstream configuration is properly normalized when empty
func Test_MergeNodeServiceWithCentralConfig_Normalize(t *testing.T) {
	cases := map[string]struct {
		config *ResolvedServiceConfigSet
		ns     *structs.NodeService
		expect *structs.NodeService
	}{
		"default_normalization": {
			ns: &structs.NodeService{
				Kind:           structs.ServiceKindConnectProxy,
				ID:             "web-1",
				Service:        "web",
				EnterpriseMeta: acl.EnterpriseMeta{},
				Proxy: structs.ConnectProxyConfig{
					DestinationServiceName: "web",
					Upstreams: structs.Upstreams{
						{
							DestinationName: "up",
						},
					},
				},
			},
			expect: &structs.NodeService{
				Kind:           structs.ServiceKindConnectProxy,
				ID:             "web-1",
				Service:        "web",
				EnterpriseMeta: acl.EnterpriseMeta{},
				Proxy: structs.ConnectProxyConfig{
					DestinationServiceName: "web",
					Upstreams: structs.Upstreams{
						{
							DestinationName:      "up",
							DestinationNamespace: structs.DefaultNamespaceName,
							DestinationPartition: structs.DefaultPartitionName,
						},
					},
				},
			},
		},
		"nondefault_normalization": {
			ns: &structs.NodeService{
				Kind:    structs.ServiceKindConnectProxy,
				ID:      "web-1",
				Service: "web",
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "ap1",
					Namespace: "ns1",
				},
				Proxy: structs.ConnectProxyConfig{
					DestinationServiceName: "web",
					Upstreams: structs.Upstreams{
						{
							DestinationName: "up",
						},
					},
				},
			},
			expect: &structs.NodeService{
				Kind:    structs.ServiceKindConnectProxy,
				ID:      "web-1",
				Service: "web",
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "ap1",
					Namespace: "ns1",
				},
				Proxy: structs.ConnectProxyConfig{
					DestinationServiceName: "web",
					Upstreams: structs.Upstreams{
						{
							DestinationName:      "up",
							DestinationNamespace: "ns1",
							DestinationPartition: "ap1",
						},
					},
				},
			},
		},
		"nondefault_normalization_with_proxy_defaults": {
			config: &ResolvedServiceConfigSet{
				ProxyDefaults: map[string]*structs.ProxyConfigEntry{
					structs.DefaultPartitionName: {
						// This should be ignored
						Config: map[string]interface{}{
							"protocol": "tcp",
						},
					},
					"ap1": {
						// This should be used
						Config: map[string]interface{}{
							"protocol": "http",
						},
					},
				},
			},
			ns: &structs.NodeService{
				Kind:    structs.ServiceKindConnectProxy,
				ID:      "web-1",
				Service: "web",
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "ap1",
					Namespace: "ns1",
				},
				Proxy: structs.ConnectProxyConfig{
					DestinationServiceName: "web",
					Upstreams: structs.Upstreams{
						{
							DestinationName: "up",
						},
					},
				},
			},
			expect: &structs.NodeService{
				Kind:    structs.ServiceKindConnectProxy,
				ID:      "web-1",
				Service: "web",
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "ap1",
					Namespace: "ns1",
				},
				Proxy: structs.ConnectProxyConfig{
					DestinationServiceName: "web",
					Config: map[string]interface{}{
						"protocol": "http",
					},
					Upstreams: structs.Upstreams{
						{
							DestinationName:      "up",
							DestinationNamespace: "ns1",
							DestinationPartition: "ap1",
							Config: map[string]interface{}{
								"protocol": "http",
							},
						},
					},
				},
			},
		},
		"nondefault_normalization_with_service_defaults": {
			config: &ResolvedServiceConfigSet{
				ProxyDefaults: map[string]*structs.ProxyConfigEntry{
					structs.DefaultPartitionName: {
						// This should be ignored
						Config: map[string]interface{}{
							"protocol": "tcp",
						},
					},
					"ap1": {
						// This should be used
						Config: map[string]interface{}{
							"protocol": "http",
						},
					},
				},
				ServiceDefaults: map[structs.ServiceID]*structs.ServiceConfigEntry{
					structs.NewServiceID("up", acl.DefaultEnterpriseMeta()): {
						// This should be ignored
						Protocol: "http2",
					},
					structs.NewServiceID("up", &acl.EnterpriseMeta{Partition: "ap1", Namespace: "default"}): {
						// This should be ignored
						Protocol: "http2",
					},
					structs.NewServiceID("up", &acl.EnterpriseMeta{Partition: "ap1", Namespace: "ns1"}): {
						// This should be used
						Protocol: "grpc",
					},
				},
			},
			ns: &structs.NodeService{
				Kind:    structs.ServiceKindConnectProxy,
				ID:      "web-1",
				Service: "web",
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "ap1",
					Namespace: "ns1",
				},
				Proxy: structs.ConnectProxyConfig{
					DestinationServiceName: "web",
					Upstreams: structs.Upstreams{
						{
							DestinationName: "up",
						},
					},
				},
			},
			expect: &structs.NodeService{
				Kind:    structs.ServiceKindConnectProxy,
				ID:      "web-1",
				Service: "web",
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "ap1",
					Namespace: "ns1",
				},
				Proxy: structs.ConnectProxyConfig{
					DestinationServiceName: "web",
					Config: map[string]interface{}{
						// From proxy-defaults in ap1
						"protocol": "http",
					},
					Upstreams: structs.Upstreams{
						{
							DestinationName:      "up",
							DestinationNamespace: "ns1",
							DestinationPartition: "ap1",
							Config: map[string]interface{}{
								// From service-defaults in ns1 / ap1
								"protocol": "grpc",
							},
						},
					},
				},
			},
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, ns, err := MergeNodeServiceWithCentralConfig(nil, &fakeStore{tc.config}, tc.ns, hclog.NewNullLogger())
			require.NoError(t, err)
			require.Equal(t, tc.expect, ns)
		})
	}
}
