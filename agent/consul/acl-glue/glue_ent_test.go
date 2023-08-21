//go:build consulent
// +build consulent

package aclglue

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/consul/state"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/private/pbnamespace"
	"github.com/hashicorp/consul/proto/private/pbpartition"
)

func TestExportsForPartition(t *testing.T) {
	type testCase struct {
		name             string
		partition        string
		exportedServices *structs.ExportedServicesConfigEntry
		expected         acl.ExportedServices
		registerRequests []*structs.RegisterRequest
	}

	run := func(t *testing.T, c testCase) {
		store := state.NewStateStore(nil)

		var i uint64
		for _, p := range []string{"foo", "bar"} {
			require.NoError(t, store.PartitionWrite(i, &pbpartition.Partition{Name: p}))
			i++
		}

		ns1 := &pbnamespace.Namespace{Name: "ns1", Partition: "foo"}
		require.NoError(t, store.NamespaceWrite(i, ns1, false))
		i++

		for _, r := range c.registerRequests {
			require.NoError(t, store.EnsureRegistration(i, r))
			i++
		}

		if c.exportedServices != nil {
			require.NoError(t, c.exportedServices.Normalize())
			require.NoError(t, store.EnsureConfigEntry(i, c.exportedServices))
		}

		fetcher := ServerExportFetcher(func() *state.Store { return store })
		exportedServices := fetcher.ExportsForPartition(c.partition)
		require.Equal(t, c.expected, exportedServices)
	}

	testCases := []testCase{
		{
			name:      "nothing exported",
			partition: "foo",
		},
		{
			name:      "exports in another partition",
			partition: "foo",
			exportedServices: &structs.ExportedServicesConfigEntry{
				Name:           "bar",
				EnterpriseMeta: acl.EnterpriseMeta{Partition: "bar"},
				Services: []structs.ExportedService{
					{
						Name: "service-1",
						Consumers: []structs.ServiceConsumer{
							{Partition: "foo"},
						},
					},
				},
			},
		},
		{
			name:      "exports in this partition",
			partition: "foo",
			exportedServices: &structs.ExportedServicesConfigEntry{
				Name:           "foo",
				EnterpriseMeta: acl.EnterpriseMeta{Partition: "foo"},
				Services: []structs.ExportedService{
					{
						Name: "service-1",
						Consumers: []structs.ServiceConsumer{
							{Partition: "bar"},
						},
					},
				},
			},
			expected: acl.ExportedServices{
				Data: map[string]map[string][]string{
					"default": {
						"service-1":               []string{"bar"},
						"service-1-sidecar-proxy": []string{"bar"},
					},
				},
			},
		},
		{
			name:      "exports in this partition with namespaces",
			partition: "foo",
			exportedServices: &structs.ExportedServicesConfigEntry{
				Name:           "foo",
				EnterpriseMeta: acl.EnterpriseMeta{Partition: "foo"},
				Services: []structs.ExportedService{
					{
						Name:      "service-1",
						Namespace: "ns1",
						Consumers: []structs.ServiceConsumer{
							{Partition: "bar"},
						},
					},
				},
			},
			expected: acl.ExportedServices{
				Data: map[string]map[string][]string{
					"ns1": {
						"service-1":               []string{"bar"},
						"service-1-sidecar-proxy": []string{"bar"},
					},
				},
			},
		},
		{
			name:      "exports in this partition with namespaces and non-default sidecar proxy names",
			partition: "foo",
			exportedServices: &structs.ExportedServicesConfigEntry{
				Name:           "foo",
				EnterpriseMeta: acl.EnterpriseMeta{Partition: "foo"},
				Services: []structs.ExportedService{
					{
						Name:      "service-1",
						Namespace: "ns1",
						Consumers: []structs.ServiceConsumer{
							{Partition: "bar"},
						},
					},
				},
			},
			expected: acl.ExportedServices{
				Data: map[string]map[string][]string{
					"ns1": {
						"service-1":               []string{"bar"},
						"service-1-sidecar-proxy": []string{"bar"},
						"service-1-other-sidecar": []string{"bar"},
					},
				},
			},
			registerRequests: []*structs.RegisterRequest{
				{
					Node:           "node1",
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "foo", Namespace: "ns1"},
					Address:        "1.2.3.4",
					Service: &structs.NodeService{
						Kind:           structs.ServiceKindConnectProxy,
						Service:        "service-1-other-sidecar",
						Port:           8080,
						EnterpriseMeta: acl.EnterpriseMeta{Partition: "foo", Namespace: "ns1"},
						Proxy: structs.ConnectProxyConfig{
							DestinationServiceID:   "service-1",
							DestinationServiceName: "service-1",
						},
					},
				},
			},
		},
	}

	for _, c := range testCases {
		t.Run(c.name, func(t *testing.T) {
			run(t, c)
		})
	}
}
