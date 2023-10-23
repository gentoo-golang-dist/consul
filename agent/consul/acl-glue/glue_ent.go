//go:build consulent

package aclglue

import (
	"encoding/json"
	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/consul/state"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/command/resource"
	"github.com/hashicorp/consul/command/resource/client"
	multiclusterv1alpha1 "github.com/hashicorp/consul/proto-public/pbmulticluster/v1alpha1"
)

// ServerExportFetcher implements the acl.ExportFetcher interface using the
// server's state store.
func ServerExportFetcher(storeFn func() *state.Store) acl.ExportFetcher {
	return &exportFetcher{storeFn}
}

func V2ServerExportFetcher(storeFn func() *state.Store) acl.ExportFetcher {
	return &v2ExportFetcher{storeFn}
}

type exportFetcher struct {
	storeFn func() *state.Store
}

type v2ExportFetcher struct {
	storeFn func() *state.Store
}

func (f *v2ExportFetcher) ExportsForPartition(partition string) acl.ExportedServices {
	config := api.DefaultConfig()
	resourceClient, err := client.NewClient(config)
	if err != nil {
		return acl.ExportedServices{}
	}
	gvk := &resource.GVK{
		Group:   multiclusterv1alpha1.GroupName,
		Version: multiclusterv1alpha1.Version,
		Kind:    multiclusterv1alpha1.ComputedExportedServicesKind,
	}
	res := resource.Resource{C: resourceClient}
	resourceName := "global"
	entry, err := res.Read(gvk, resourceName, nil)
	if err != nil {
		return acl.ExportedServices{}
	}
	st, err := json.Marshal(entry)
	if err != nil {
		return acl.ExportedServices{}
	}
	var computedExportedServices multiclusterv1alpha1.ComputedExportedServices
	err = json.Unmarshal(st, &computedExportedServices)
	if err != nil {
		return acl.ExportedServices{}
	}
	data := make(map[string]map[string][]string)
	for _, consumer := range computedExportedServices.Consumers {
		serviceName := consumer.TargetRef.Name
		namespace := consumer.TargetRef.Tenancy.Namespace
		consumers := make([]string, 0)
		for _, computedExportedServiceConsumer := range consumer.GetConsumers() {
			consumers = append(consumers, computedExportedServiceConsumer.GetPartition())
		}
		data[namespace][serviceName] = consumers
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
