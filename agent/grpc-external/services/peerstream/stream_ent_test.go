//go:build consulent
// +build consulent

package peerstream

import (
	"testing"

	acl "github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/private/pbcommon"
	"github.com/hashicorp/consul/proto/private/pbnamespace"
	"github.com/hashicorp/consul/proto/private/pbpartition"
	"github.com/hashicorp/consul/proto/private/pbpeerstream"
	"github.com/hashicorp/consul/proto/private/pbservice"
	"github.com/stretchr/testify/require"
)

func Test_processResponse_ExportedServiceUpdates_Enterprise(t *testing.T) {
	peerName := "billing"
	localMeta1 := acl.NewEnterpriseMetaWithPartition("ap2", "default")
	localMeta2 := acl.NewEnterpriseMetaWithPartition("ap2", "ns2")
	remoteMeta1 := acl.NewEnterpriseMetaWithPartition("billing-ap", "default")
	remoteMeta2 := acl.NewEnterpriseMetaWithPartition("billing-ap", "ns2")
	remoteNodeMeta := pbcommon.NewEnterpriseMetaFromStructs(acl.NewEnterpriseMetaWithPartition("billing-ap", acl.DefaultNamespaceName))
	pbRemoteMeta1 := pbcommon.NewEnterpriseMetaFromStructs(remoteMeta1)
	pbRemoteMeta2 := pbcommon.NewEnterpriseMetaFromStructs(remoteMeta2)

	// Data for api in default namespace
	apiLocalSN := structs.NewServiceName("api", &localMeta1)
	inputApiDefault := &pbservice.CheckServiceNode{
		Node: &pbservice.Node{
			ID:        "af913374-68ea-41e5-82e8-6ffd3dffc461",
			Node:      "node-foo",
			Partition: remoteNodeMeta.Partition,
			PeerName:  peerName,
		},
		Service: &pbservice.NodeService{
			ID:             "api-1",
			Service:        "api",
			EnterpriseMeta: pbRemoteMeta1,
			PeerName:       peerName,
		},
		Checks: []*pbservice.HealthCheck{
			{
				CheckID:        "node-foo-check",
				Node:           "node-foo",
				EnterpriseMeta: remoteNodeMeta,
				PeerName:       peerName,
			},
			{
				CheckID:        "api-1-check",
				ServiceID:      "api-1",
				Node:           "node-foo",
				EnterpriseMeta: pbRemoteMeta1,
				PeerName:       peerName,
			},
		},
	}
	expectApiDefault := structs.CheckServiceNode{
		Node: &structs.Node{
			ID:   "af913374-68ea-41e5-82e8-6ffd3dffc461",
			Node: "node-foo",
			// The remote billing-ap partition is overwritten for all resources with the local default.
			Partition: localMeta1.PartitionOrEmpty(),
			// The name of the peer "billing" is attached as well.
			PeerName: peerName,
		},
		Service: &structs.NodeService{
			ID:             "api-1",
			Service:        "api",
			EnterpriseMeta: localMeta1,
			PeerName:       peerName,
		},
		Checks: []*structs.HealthCheck{
			{
				CheckID:        "node-foo-check",
				Node:           "node-foo",
				EnterpriseMeta: localMeta1,
				PeerName:       peerName,
			},
			{
				CheckID:        "api-1-check",
				ServiceID:      "api-1",
				Node:           "node-foo",
				EnterpriseMeta: localMeta1,
				PeerName:       peerName,
			},
		},
	}

	// Data for api in namespace ns2
	apiLocalSN2 := structs.NewServiceName("api", &localMeta2)
	inputApiNS2 := &pbservice.CheckServiceNode{
		Node: &pbservice.Node{
			ID:        "af913374-68ea-41e5-82e8-6ffd3dffc461",
			Node:      "node-foo",
			Partition: remoteNodeMeta.Partition,
			PeerName:  peerName,
		},
		Service: &pbservice.NodeService{
			ID:             "api-2",
			Service:        "api",
			EnterpriseMeta: pbRemoteMeta2,
			PeerName:       peerName,
		},
		Checks: []*pbservice.HealthCheck{
			{
				CheckID:        "node-foo-check",
				Node:           "node-foo",
				EnterpriseMeta: remoteNodeMeta,
				PeerName:       peerName,
			},
			{
				CheckID:        "api-2-check",
				ServiceID:      "api-2",
				Node:           "node-foo",
				EnterpriseMeta: pbRemoteMeta2,
				PeerName:       peerName,
			},
		},
	}
	expectApiNS2 := structs.CheckServiceNode{
		Node: &structs.Node{
			ID:        "af913374-68ea-41e5-82e8-6ffd3dffc461",
			Node:      "node-foo",
			Partition: localMeta2.PartitionOrEmpty(),
			PeerName:  peerName,
		},
		Service: &structs.NodeService{
			ID:             "api-2",
			Service:        "api",
			EnterpriseMeta: localMeta2,
			PeerName:       peerName,
		},
		Checks: []*structs.HealthCheck{
			{
				CheckID:        "node-foo-check",
				Node:           "node-foo",
				EnterpriseMeta: localMeta2,
				PeerName:       peerName,
			},
			{
				CheckID:        "api-2-check",
				ServiceID:      "api-2",
				Node:           "node-foo",
				EnterpriseMeta: localMeta2,
				PeerName:       peerName,
			},
		},
	}

	tests := []PeeringProcessResponse_testCase{
		{
			name:             "upsert service instance in default namespace",
			exportedServices: []string{apiLocalSN.String(), apiLocalSN2.String()},
			inputServiceName: structs.NewServiceName("api", &remoteMeta1),
			input: &pbpeerstream.ExportedService{
				Nodes: []*pbservice.CheckServiceNode{inputApiDefault},
			},
			expect: map[structs.ServiceName]structs.CheckServiceNodes{
				structs.NewServiceName("api", &localMeta1): {expectApiDefault},
			},
		},
		{
			name:             "upsert service instance in non-default namespace",
			exportedServices: []string{apiLocalSN.String(), apiLocalSN2.String()},
			inputServiceName: structs.NewServiceName("api", &remoteMeta2),
			input: &pbpeerstream.ExportedService{
				Nodes: []*pbservice.CheckServiceNode{inputApiNS2},
			},
			expect: map[structs.ServiceName]structs.CheckServiceNodes{
				structs.NewServiceName("api", &localMeta1): {expectApiDefault},
				structs.NewServiceName("api", &localMeta2): {expectApiNS2},
			},
		},
		{
			name:             "delete service instance in default namespace",
			exportedServices: []string{apiLocalSN.String(), apiLocalSN2.String()},
			inputServiceName: structs.NewServiceName("api", &remoteMeta1),
			input: &pbpeerstream.ExportedService{
				Nodes: []*pbservice.CheckServiceNode{},
			},
			expect: map[structs.ServiceName]structs.CheckServiceNodes{
				structs.NewServiceName("api", &localMeta2): {expectApiNS2},
			},
		},
		{
			name:             "re-upsert service instance in default namespace",
			exportedServices: []string{apiLocalSN.String(), apiLocalSN2.String()},
			inputServiceName: structs.NewServiceName("api", &remoteMeta1),
			input: &pbpeerstream.ExportedService{
				Nodes: []*pbservice.CheckServiceNode{inputApiDefault},
			},
			expect: map[structs.ServiceName]structs.CheckServiceNodes{
				structs.NewServiceName("api", &localMeta1): {expectApiDefault},
				structs.NewServiceName("api", &localMeta2): {expectApiNS2},
			},
		},
		{
			name:             "delete service instance in non-default namespace",
			exportedServices: []string{apiLocalSN.String(), apiLocalSN2.String()},
			inputServiceName: structs.NewServiceName("api", &remoteMeta2),
			input: &pbpeerstream.ExportedService{
				Nodes: []*pbservice.CheckServiceNode{},
			},
			expect: map[structs.ServiceName]structs.CheckServiceNodes{
				structs.NewServiceName("api", &localMeta1): {expectApiDefault},
			},
		},
		{
			name:             "clear all service instances",
			exportedServices: []string{apiLocalSN.String(), apiLocalSN2.String()},
			inputServiceName: structs.NewServiceName("api", &remoteMeta1),
			input: &pbpeerstream.ExportedService{
				Nodes: []*pbservice.CheckServiceNode{},
			},
			expect: map[structs.ServiceName]structs.CheckServiceNodes{},
		},
	}

	// TODO MAKE SURE THAT MIXED NAMESPACE INSERTS ARE NOT A BUG CURRENTLY.

	srv, store := newTestServer(t, func(c *Config) {
		backend := c.Backend.(*testStreamBackend)
		backend.leader = func() bool {
			return false
		}
	})
	require.NoError(t, store.PartitionWrite(29, &pbpartition.Partition{
		Name: localMeta2.PartitionOrDefault(),
	}))
	require.NoError(t, store.NamespaceWrite(30, &pbnamespace.Namespace{
		Name:      localMeta2.Namespace,
		Partition: localMeta2.Partition,
	}, true))
	processResponse_ExportedServiceUpdates(t, srv, store, localMeta2, peerName, tests)
}
