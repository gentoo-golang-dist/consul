//go:build consulent

package aclglue

import (
	"context"
	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/consul/state"
	"github.com/hashicorp/consul/agent/structs"
	multicluster "github.com/hashicorp/consul/proto-public/pbmulticluster/v2beta1"
	"github.com/hashicorp/consul/proto-public/pbresource"
)

const ComputedExportedServicesName = "global"

// ServerExportFetcher implements the acl.ExportFetcher interface using the
// server's state store.
func ServerExportFetcher(storeFn func() *state.Store) acl.ExportFetcher {
	return &exportFetcher{storeFn}
}

func V2ServerExportFetcher(client pbresource.ResourceServiceClient) acl.ExportFetcher {
	return &v2ExportFetcher{client: client}
}

type exportFetcher struct {
	storeFn func() *state.Store
}

type v2ExportFetcher struct {
	client pbresource.ResourceServiceClient
}

func (f *v2ExportFetcher) ExportsForPartition(partition string) acl.ExportedServices {
	var computedExportedServices multicluster.ComputedExportedServices
	computedExportedServicesId := &pbresource.ID{
		Name: ComputedExportedServicesName,
		Tenancy: &pbresource.Tenancy{
			Partition: partition,
		},
		Type: multicluster.ComputedExportedServicesType,
	}

	computedExportedServicesReadResponse, err := f.client.Read(context.Background(), &pbresource.ReadRequest{
		Id: computedExportedServicesId,
	})
	if err != nil {
		return acl.ExportedServices{}
	}

	if computedExportedServicesReadResponse != nil {
		err = computedExportedServicesReadResponse.Resource.Data.UnmarshalTo(&computedExportedServices)
		if err != nil {
			return acl.ExportedServices{}
		}
	}
	data := make(map[string]map[string][]string)
	for _, consumer := range computedExportedServices.Consumers {
		serviceName := consumer.TargetRef.Name
		namespace := consumer.TargetRef.Tenancy.Namespace
		partitions := make([]string, 0)
		_, ok := data[namespace]
		if !ok {
			data[namespace] = make(map[string][]string)
		}
		for _, computedExportedServiceConsumer := range consumer.GetConsumers() {
			if computedExportedServiceConsumer.GetPartition() != "" {
				partitions = append(partitions, computedExportedServiceConsumer.GetPartition())
			}
		}
		data[namespace][serviceName] = partitions
	}
	return acl.ExportedServices{
		Data: data,
	}
}

// ExportsForPartition looks up the config entry for the target partition and returns the list of
// consuming partitions for the target service. If anyService is true, then all consuming partitions
// are returned.
func (f *exportFetcher) ExportsForPartition(partition string) acl.ExportedServices {
	entMeta := structs.DefaultEnterpriseMetaInPartition(partition)
	// Get the simplified version of the exports so that sameness-groups are removed.
	_, exports, err := f.storeFn().GetSimplifiedExportedServices(nil, *entMeta)
	if err != nil || exports == nil {
		return acl.ExportedServices{}
	}

	// sidecarMappings will hold a list of all services registered as connect sidecars
	// for each exported namespace/service combination
	sidecarMappings := make(map[string]map[string]map[string]struct{})
	for _, exportedService := range exports.Services {
		if _, ok := sidecarMappings[exportedService.Namespace]; !ok {
			sidecarMappings[exportedService.Namespace] = make(map[string]map[string]struct{})
		}

		entMeta := acl.NewEnterpriseMetaWithPartition(partition, exportedService.Namespace)
		_, nodes, err := f.storeFn().ConnectServiceNodes(nil, exportedService.Name, &entMeta, structs.TODOPeerKeyword)
		if err != nil {
			return acl.ExportedServices{}
		}

		for _, sn := range nodes {
			if _, ok := sidecarMappings[exportedService.Namespace][exportedService.Name]; !ok {
				sidecarMappings[exportedService.Namespace][exportedService.Name] = make(map[string]struct{})
			}
			if sn.ServiceName != exportedService.Name {
				sidecarMappings[exportedService.Namespace][exportedService.Name][sn.ServiceName] = struct{}{}
			}
		}
	}

	// Copy the list of consumers to any service that is a connect destination for another service
	consumers := exports.ToPartitionMap()
	for namespace, services := range consumers {
		for service, consumerList := range services {
			if sidecars, ok := sidecarMappings[namespace][service]; ok {
				for sidecar := range sidecars {
					consumers[namespace][sidecar] = consumerList
				}
			}
		}
	}

	return acl.ExportedServices{Data: consumers}
}
