//go:build consulent

package consul

import (
	"context"
	aclglue "github.com/hashicorp/consul/agent/consul/acl-glue"
	"github.com/hashicorp/consul/internal/resource"
	pbcatalog "github.com/hashicorp/consul/proto-public/pbcatalog/v2beta1"
	multicluster "github.com/hashicorp/consul/proto-public/pbmulticluster/v2beta1"
	"github.com/hashicorp/consul/proto-public/pbresource"
	"github.com/hashicorp/consul/testrpc"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/anypb"
	"testing"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/private/pbnamespace"
	"github.com/hashicorp/consul/proto/private/pbpartition"
)

func saveComputedExportedServices(ces *multicluster.ComputedExportedServices, client pbresource.ResourceServiceClient, partition string) error {
	data, err := anypb.New(ces)
	if err != nil {
		return err
	}
	_, err = client.Write(context.Background(), &pbresource.WriteRequest{
		Resource: &pbresource.Resource{
			Id: &pbresource.ID{
				Name: aclglue.ComputedExportedServicesName,
				Type: &pbresource.Type{
					Group:        multicluster.GroupName,
					GroupVersion: multicluster.Version,
					Kind:         multicluster.ComputedExportedServicesKind,
				},
				Tenancy: &pbresource.Tenancy{
					Partition: partition,
				},
			},
			Data: data,
		},
	})
	return err
}

func TestExportsForPartitionV2(t *testing.T) {
	type testCase struct {
		name                     string
		partition                string
		computedExportedServices *multicluster.ComputedExportedServices
		expected                 acl.ExportedServices
		registerRequests         []*structs.RegisterRequest
	}

	run := func(t *testing.T, c testCase) {
		_, srv := testServerWithConfig(t, func(c *Config) {
			c.ACLsEnabled = true
			c.Datacenter = "dc1"
		})

		srv.registry.Register(resource.Registration{
			Type:  multicluster.ComputedExportedServicesType,
			Proto: &multicluster.ComputedExportedServices{},
			Scope: resource.ScopePartition,
		})

		testrpc.WaitForLeader(t, srv.RPC, "dc1")

		store := srv.fsm.State()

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

		if c.computedExportedServices != nil {
			require.NoError(t, saveComputedExportedServices(c.computedExportedServices, srv.insecureResourceServiceClient, c.partition))
		}

		fetcher := aclglue.V2ServerExportFetcher(srv.insecureResourceServiceClient)
		exportedServices := fetcher.ExportsForPartition(c.partition)
		require.Equal(t, c.expected, exportedServices)
	}

	testCases := []testCase{
		{
			name:      "nothing exported",
			partition: "foo",
		},
		{
			name:      "exports in this partition",
			partition: "foo",
			computedExportedServices: &multicluster.ComputedExportedServices{
				Consumers: []*multicluster.ComputedExportedService{
					{
						Consumers: []*multicluster.ComputedExportedServicesConsumer{
							{
								ConsumerTenancy: &multicluster.ComputedExportedServicesConsumer_Partition{
									Partition: "bar",
								},
							},
						},
						TargetRef: &pbresource.Reference{
							Type: &pbresource.Type{
								Group:        pbcatalog.GroupName,
								GroupVersion: pbcatalog.Version,
								Kind:         pbcatalog.ServiceKind,
							},
							Name: "service-1",
							Tenancy: &pbresource.Tenancy{
								Partition: `foo`,
								Namespace: `default`,
							},
						},
					},
				},
			},
			expected: acl.ExportedServices{
				Data: map[string]map[string][]string{
					"default": {
						"service-1": []string{"bar"},
					},
				},
			},
		},
		{
			name:      "exports in this partition with namespaces",
			partition: "foo",
			computedExportedServices: &multicluster.ComputedExportedServices{
				Consumers: []*multicluster.ComputedExportedService{
					{
						Consumers: []*multicluster.ComputedExportedServicesConsumer{
							{
								ConsumerTenancy: &multicluster.ComputedExportedServicesConsumer_Partition{
									Partition: "bar",
								},
							},
						},
						TargetRef: &pbresource.Reference{
							Type: &pbresource.Type{
								Group:        pbcatalog.GroupName,
								GroupVersion: pbcatalog.Version,
								Kind:         pbcatalog.ServiceKind,
							},
							Name: "service-1",
							Tenancy: &pbresource.Tenancy{
								Partition: `foo`,
								Namespace: `ns1`,
							},
						},
					},
				},
			},
			expected: acl.ExportedServices{
				Data: map[string]map[string][]string{
					"ns1": {
						"service-1": []string{"bar"},
					},
				},
			},
		},
		{
			name:      "exports in this partition with namespaces and non-default sidecar proxy names",
			partition: "foo",
			computedExportedServices: &multicluster.ComputedExportedServices{
				Consumers: []*multicluster.ComputedExportedService{
					{
						Consumers: []*multicluster.ComputedExportedServicesConsumer{
							{
								ConsumerTenancy: &multicluster.ComputedExportedServicesConsumer_Partition{
									Partition: "bar",
								},
							},
						},
						TargetRef: &pbresource.Reference{
							Type: &pbresource.Type{
								Group:        pbcatalog.GroupName,
								GroupVersion: pbcatalog.Version,
								Kind:         pbcatalog.ServiceKind,
							},
							Name: "service-1",
							Tenancy: &pbresource.Tenancy{
								Partition: `foo`,
								Namespace: `ns1`,
							},
						},
					},
				},
			},
			expected: acl.ExportedServices{
				Data: map[string]map[string][]string{
					"ns1": {
						"service-1": []string{"bar"},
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
		{
			name:      "exports in this partition with multiple namespaces",
			partition: "foo",
			computedExportedServices: &multicluster.ComputedExportedServices{
				Consumers: []*multicluster.ComputedExportedService{
					{
						Consumers: []*multicluster.ComputedExportedServicesConsumer{
							{
								ConsumerTenancy: &multicluster.ComputedExportedServicesConsumer_Partition{
									Partition: "bar",
								},
							},
							{
								ConsumerTenancy: &multicluster.ComputedExportedServicesConsumer_Partition{
									Partition: "baz",
								},
							},
							{
								ConsumerTenancy: &multicluster.ComputedExportedServicesConsumer_Partition{
									Partition: "jar",
								},
							},
						},
						TargetRef: &pbresource.Reference{
							Type: &pbresource.Type{
								Group:        pbcatalog.GroupName,
								GroupVersion: pbcatalog.Version,
								Kind:         pbcatalog.ServiceKind,
							},
							Name: "service-1",
							Tenancy: &pbresource.Tenancy{
								Partition: `foo`,
								Namespace: `ns1`,
							},
						},
					},
					{
						Consumers: []*multicluster.ComputedExportedServicesConsumer{
							{
								ConsumerTenancy: &multicluster.ComputedExportedServicesConsumer_Partition{
									Partition: "bar",
								},
							},
							{
								ConsumerTenancy: &multicluster.ComputedExportedServicesConsumer_Partition{
									Partition: "baz",
								},
							},
							{
								ConsumerTenancy: &multicluster.ComputedExportedServicesConsumer_Partition{
									Partition: "jar",
								},
							},
						},
						TargetRef: &pbresource.Reference{
							Type: &pbresource.Type{
								Group:        pbcatalog.GroupName,
								GroupVersion: pbcatalog.Version,
								Kind:         pbcatalog.ServiceKind,
							},
							Name: "service-2",
							Tenancy: &pbresource.Tenancy{
								Partition: `foo`,
								Namespace: `ns2`,
							},
						},
					},
					{
						Consumers: []*multicluster.ComputedExportedServicesConsumer{
							{
								ConsumerTenancy: &multicluster.ComputedExportedServicesConsumer_Partition{
									Partition: "bar",
								},
							},
							{
								ConsumerTenancy: &multicluster.ComputedExportedServicesConsumer_Partition{
									Partition: "baz",
								},
							},
						},
						TargetRef: &pbresource.Reference{
							Type: &pbresource.Type{
								Group:        pbcatalog.GroupName,
								GroupVersion: pbcatalog.Version,
								Kind:         pbcatalog.ServiceKind,
							},
							Name: "service-3",
							Tenancy: &pbresource.Tenancy{
								Partition: `foo`,
								Namespace: `ns1`,
							},
						},
					},
				},
			},
			expected: acl.ExportedServices{
				Data: map[string]map[string][]string{
					"ns1": {
						"service-1": []string{"bar", "baz", "jar"},
						"service-3": []string{"bar", "baz"},
					},
					"ns2": {
						"service-2": []string{"bar", "baz", "jar"},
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
