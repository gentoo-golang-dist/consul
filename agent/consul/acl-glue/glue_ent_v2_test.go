//go:build consulent

package aclglue

import (
	"context"
	svctest "github.com/hashicorp/consul/agent/grpc-external/services/resource/testing"
	"github.com/hashicorp/consul/internal/multicluster"
	pbcatalog "github.com/hashicorp/consul/proto-public/pbcatalog/v2beta1"
	pbmulticluster "github.com/hashicorp/consul/proto-public/pbmulticluster/v2beta1"
	"github.com/hashicorp/consul/proto-public/pbresource"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/anypb"
	"testing"

	"github.com/hashicorp/consul/acl"
)

func saveComputedExportedServices(ces *pbmulticluster.ComputedExportedServices, client pbresource.ResourceServiceClient, partition string) error {
	data, err := anypb.New(ces)
	if err != nil {
		return err
	}
	_, err = client.Write(context.Background(), &pbresource.WriteRequest{
		Resource: &pbresource.Resource{
			Id: &pbresource.ID{
				Name: ComputedExportedServicesName,
				Type: pbmulticluster.ComputedExportedServicesType,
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
		computedExportedServices *pbmulticluster.ComputedExportedServices
		expected                 acl.ExportedServices
	}

	run := func(t *testing.T, c testCase) {

		client := svctest.RunResourceService(t, multicluster.RegisterTypes)

		if c.computedExportedServices != nil {
			require.NoError(t, saveComputedExportedServices(c.computedExportedServices, client, c.partition))
		}

		fetcher := V2ServerExportFetcher(func() pbresource.ResourceServiceClient {
			return client
		})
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
			computedExportedServices: &pbmulticluster.ComputedExportedServices{
				Consumers: []*pbmulticluster.ComputedExportedService{
					{
						Consumers: []*pbmulticluster.ComputedExportedServicesConsumer{
							{
								ConsumerTenancy: &pbmulticluster.ComputedExportedServicesConsumer_Partition{
									Partition: "bar",
								},
							},
						},
						TargetRef: &pbresource.Reference{
							Type: pbcatalog.ServiceType,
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
			computedExportedServices: &pbmulticluster.ComputedExportedServices{
				Consumers: []*pbmulticluster.ComputedExportedService{
					{
						Consumers: []*pbmulticluster.ComputedExportedServicesConsumer{
							{
								ConsumerTenancy: &pbmulticluster.ComputedExportedServicesConsumer_Partition{
									Partition: "bar",
								},
							},
						},
						TargetRef: &pbresource.Reference{
							Type: pbcatalog.ServiceType,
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
			name:      "exports in this partition with multiple namespaces",
			partition: "foo",
			computedExportedServices: &pbmulticluster.ComputedExportedServices{
				Consumers: []*pbmulticluster.ComputedExportedService{
					{
						Consumers: []*pbmulticluster.ComputedExportedServicesConsumer{
							{
								ConsumerTenancy: &pbmulticluster.ComputedExportedServicesConsumer_Partition{
									Partition: "bar",
								},
							},
							{
								ConsumerTenancy: &pbmulticluster.ComputedExportedServicesConsumer_Partition{
									Partition: "baz",
								},
							},
							{
								ConsumerTenancy: &pbmulticluster.ComputedExportedServicesConsumer_Partition{
									Partition: "jar",
								},
							},
						},
						TargetRef: &pbresource.Reference{
							Type: pbcatalog.ServiceType,
							Name: "service-1",
							Tenancy: &pbresource.Tenancy{
								Partition: `foo`,
								Namespace: `ns1`,
							},
						},
					},
					{
						Consumers: []*pbmulticluster.ComputedExportedServicesConsumer{
							{
								ConsumerTenancy: &pbmulticluster.ComputedExportedServicesConsumer_Partition{
									Partition: "bar",
								},
							},
							{
								ConsumerTenancy: &pbmulticluster.ComputedExportedServicesConsumer_Partition{
									Partition: "baz",
								},
							},
							{
								ConsumerTenancy: &pbmulticluster.ComputedExportedServicesConsumer_Partition{
									Partition: "jar",
								},
							},
						},
						TargetRef: &pbresource.Reference{
							Type: pbcatalog.ServiceType,
							Name: "service-2",
							Tenancy: &pbresource.Tenancy{
								Partition: `foo`,
								Namespace: `ns2`,
							},
						},
					},
					{
						Consumers: []*pbmulticluster.ComputedExportedServicesConsumer{
							{
								ConsumerTenancy: &pbmulticluster.ComputedExportedServicesConsumer_Partition{
									Partition: "bar",
								},
							},
							{
								ConsumerTenancy: &pbmulticluster.ComputedExportedServicesConsumer_Partition{
									Partition: "baz",
								},
							},
						},
						TargetRef: &pbresource.Reference{
							Type: pbcatalog.ServiceType,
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
