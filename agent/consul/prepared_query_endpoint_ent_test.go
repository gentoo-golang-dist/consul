//go:build consulent

package consul

import (
	"fmt"
	"os"
	"testing"
	"time"

	msgpackrpc "github.com/hashicorp/consul-net-rpc/net-rpc-msgpackrpc"
	"github.com/hashicorp/consul-net-rpc/net/rpc"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/proto/private/pbcommon"
	"github.com/hashicorp/consul/proto/private/pbnamespace"
	"github.com/hashicorp/consul/proto/private/pbpartition"
	"github.com/hashicorp/consul/sdk/testutil/retry"
	"github.com/hashicorp/consul/testrpc"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
)

func TestPreparedQuery_Enterprise_Apply(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	dir1, s1 := testServerWithConfig(t)
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")

	// Set up a bare bones query.
	query := structs.PreparedQueryRequest{
		Datacenter: "dc1",
		Op:         structs.PreparedQueryCreate,
		Query: &structs.PreparedQuery{
			Name: "test",
			Service: structs.ServiceQuery{
				Service: "redis",
			},
		},
	}
	var reply string

	// Create a sameness group with a non-empty failover
	query.Query.Service.Failover.Targets = []structs.QueryFailoverTarget{{Peer: "peer"}}
	query.Query.Service.SamenessGroup = "sg"
	err := msgpackrpc.CallWithCodec(codec, "PreparedQuery.Apply", &query, &reply)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "cannot be set at the same time")

	// Fix that and make sure the apply with a sameness group goes through.
	query.Query.Service.Failover.Targets = []structs.QueryFailoverTarget{}
	err = msgpackrpc.CallWithCodec(codec, "PreparedQuery.Apply", &query, &reply)
	require.NoError(t, err)

	// Capture the ID and read the query back to verify.
	query.Query.ID = reply
	{
		req := &structs.PreparedQuerySpecificRequest{
			Datacenter: "dc1",
			QueryID:    query.Query.ID,
		}
		var resp structs.IndexedPreparedQueries
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "PreparedQuery.Get", req, &resp))
		require.Equal(t, 1, len(resp.Queries))

		actual := resp.Queries[0]
		require.Equal(t, resp.Index, actual.ModifyIndex)
		actual.CreateIndex, actual.ModifyIndex = 0, 0
		require.Equal(t, query.Query, actual)
	}
}

// This is a beast of a test, but the setup is so extensive it makes sense to
// walk through the different cases once we have it up. This is broken into
// sections so it's still pretty easy to read.
func TestPreparedQuery_Enterprise_Execute(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}
	t.Parallel()

	// Start with a peering scenario
	// Start up servers to test peering
	es := createExecutePeeringServersEnt(t)

	// Create namespaces and partitions in server
	require.NoError(t, upsertTestNamespace(es.server.codec, "root", es.server.datacenter, "foo", nil))
	require.NoError(t, upsertTestNamespace(es.server.codec, "root", es.server.datacenter, "bar", nil))
	require.NoError(t, upsertTestNamespace(es.server.codec, "root", es.server.datacenter, "ns3", nil))
	_, err := upsertTestCustomizedNamespaceInPartition(es.server.codec, "root", es.server.datacenter, "ns3", "pt2", nil)
	require.NoError(t, err)
	_, err = upsertTestCustomizedNamespaceInPartition(es.server.codec, "root", es.server.datacenter, "foo", "pt2", nil)
	require.NoError(t, err)

	// Create namespaces in peering server
	require.NoError(t, upsertTestNamespace(es.peeringServer.codec, "root", es.peeringServer.datacenter, "ns3", nil))

	// Track service requests and codec pairings so that we can easily reset their health if we need to
	healthTrack := make(serviceRequestCodecs, 0)

	// Register a few services for testing
	// Register a service in a namespace that will be the first one queried
	firstServiceReq := &structs.RegisterRequest{
		Datacenter:     es.server.datacenter,
		Node:           "node1",
		Address:        "198.18.0.1",
		EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo", Partition: "pt2"},
		Service: &structs.NodeService{
			Service:        "foo",
			Port:           80,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo", Partition: "pt2"},
		},
		WriteRequest: structs.WriteRequest{Token: "root"},
	}
	var registrationReply struct{}
	require.NoError(t, msgpackrpc.CallWithCodec(es.server.codec, "Catalog.Register", firstServiceReq, &registrationReply))
	healthTrack = append(healthTrack, serviceRequestCodec{firstServiceReq, es.server.codec})

	// register an extra foo service that will never be queried
	bogusServiceReq := &structs.RegisterRequest{
		Datacenter: es.server.datacenter,
		Node:       "node2",
		Address:    "198.18.0.2",
		Service: &structs.NodeService{
			Service:        "foo",
			Port:           80,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "bar"},
		},
		WriteRequest: structs.WriteRequest{Token: "root"},
	}
	require.NoError(t, msgpackrpc.CallWithCodec(es.server.codec, "Catalog.Register", bogusServiceReq, &registrationReply))
	healthTrack = append(healthTrack, serviceRequestCodec{bogusServiceReq, es.server.codec})

	// register the foo service in ns ns3
	serviceInNamespaceFailoverReq := &structs.RegisterRequest{
		Datacenter: es.server.datacenter,
		Node:       "node3",
		Address:    "198.18.0.3",
		Service: &structs.NodeService{
			Service:        "foo",
			Port:           80,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "ns3"},
		},
		WriteRequest: structs.WriteRequest{Token: "root"},
	}
	require.NoError(t, msgpackrpc.CallWithCodec(es.server.codec, "Catalog.Register", serviceInNamespaceFailoverReq, &registrationReply))
	healthTrack = append(healthTrack, serviceRequestCodec{serviceInNamespaceFailoverReq, es.server.codec})

	// register the foo service in partition pt2
	serviceInPartitionReq := &structs.RegisterRequest{
		Datacenter:     es.server.datacenter,
		Node:           "node4",
		Address:        "198.18.0.4",
		EnterpriseMeta: acl.EnterpriseMeta{Partition: "pt2"},
		Service: &structs.NodeService{
			Service:        "foo",
			Port:           80,
			EnterpriseMeta: acl.EnterpriseMeta{Partition: "pt2"},
		},
		WriteRequest: structs.WriteRequest{Token: "root"},
	}
	require.NoError(t, msgpackrpc.CallWithCodec(es.server.codec, "Catalog.Register", serviceInPartitionReq, &registrationReply))
	healthTrack = append(healthTrack, serviceRequestCodec{serviceInPartitionReq, es.server.codec})

	// register the foo service in partition pt2
	serviceInPartitionAndNamespaceReq := &structs.RegisterRequest{
		Datacenter:     es.server.datacenter,
		Node:           "node5",
		Address:        "198.18.0.5",
		EnterpriseMeta: acl.EnterpriseMeta{Partition: "pt2", Namespace: "ns3"},
		Service: &structs.NodeService{
			Service:        "foo",
			Port:           80,
			EnterpriseMeta: acl.EnterpriseMeta{Partition: "pt2", Namespace: "ns3"},
		},
		WriteRequest: structs.WriteRequest{Token: "root"},
	}
	require.NoError(t, msgpackrpc.CallWithCodec(es.server.codec, "Catalog.Register", serviceInPartitionAndNamespaceReq, &registrationReply))
	healthTrack = append(healthTrack, serviceRequestCodec{serviceInPartitionAndNamespaceReq, es.server.codec})

	// register the foo service in a namespace on a peer
	serviceInPeerWithNamespaceReq := &structs.RegisterRequest{
		Datacenter: es.peeringServer.datacenter,
		Node:       "node1",
		Address:    "198.19.0.1",
		Service: &structs.NodeService{
			Service:        "foo",
			Port:           80,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "ns3"},
		},
		WriteRequest: structs.WriteRequest{Token: "root"},
	}
	require.NoError(t, msgpackrpc.CallWithCodec(es.peeringServer.codec, "Catalog.Register", serviceInPeerWithNamespaceReq, &registrationReply))
	healthTrack = append(healthTrack, serviceRequestCodec{serviceInPeerWithNamespaceReq, es.peeringServer.codec})

	// register the foo service on a peer
	peerServiceReq := &structs.RegisterRequest{
		Datacenter: es.peeringServer.datacenter,
		Node:       "node2",
		Address:    "198.19.0.2",
		Service: &structs.NodeService{
			Service: "foo",
			Port:    80,
		},
		WriteRequest: structs.WriteRequest{Token: "root"},
	}
	require.NoError(t, msgpackrpc.CallWithCodec(es.peeringServer.codec, "Catalog.Register", peerServiceReq, &registrationReply))
	healthTrack = append(healthTrack, serviceRequestCodec{peerServiceReq, es.peeringServer.codec})

	// Set up a service query with failovers.
	query := structs.PreparedQueryRequest{
		Datacenter: es.server.datacenter,
		Op:         structs.PreparedQueryCreate,
		Query: &structs.PreparedQuery{
			Name: "test-peer",
			//Token: "root",
			Service: structs.ServiceQuery{
				Service:        "foo",
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo", Partition: "pt2"},
				Failover: structs.QueryFailoverOptions{
					Targets: []structs.QueryFailoverTarget{
						{
							EnterpriseMeta: acl.EnterpriseMeta{
								Namespace: "ns3",
							},
						},
						{
							EnterpriseMeta: acl.EnterpriseMeta{
								Partition: "pt2",
							},
						},
						{
							EnterpriseMeta: acl.EnterpriseMeta{
								Partition: "pt2",
								Namespace: "ns3",
							},
						},
						{
							Peer: es.peeringServer.acceptingPeerName,
							EnterpriseMeta: acl.EnterpriseMeta{
								Namespace: "ns3",
								Partition: "pt2",
							},
						},
						{
							Peer: es.peeringServer.acceptingPeerName,
							EnterpriseMeta: acl.EnterpriseMeta{
								Partition: "pt2",
							},
						},
					},
				},
			},
			DNS: structs.QueryDNSOptions{
				TTL: "10s",
			},
		},
		WriteRequest: structs.WriteRequest{Token: "root"},
	}

	require.NoError(t, msgpackrpc.CallWithCodec(es.server.codec, "PreparedQuery.Apply", &query, &query.Query.ID))
	pqExecuteReq := structs.PreparedQueryExecuteRequest{
		Datacenter:    es.server.datacenter,
		QueryIDOrName: query.Query.ID,
		QueryOptions:  structs.QueryOptions{Token: es.execToken},
	}

	// Run the peering tests
	tests := []struct {
		name              string
		serviceReq        *structs.RegisterRequest
		healthFailCodec   rpc.ClientCodec
		expectedPartition string
		expectedService   string
		expectedNamespace string
		expectedAddress   string
		expectedPeerName  string
	}{
		{
			name:              "Query foo Service in Namespace Foo and Partition Pt2",
			serviceReq:        firstServiceReq,
			healthFailCodec:   es.server.codec,
			expectedService:   firstServiceReq.Service.Service,
			expectedNamespace: firstServiceReq.Service.EnterpriseMeta.Namespace,
			expectedAddress:   firstServiceReq.Address,
			expectedPartition: "pt2",
		},
		{
			name:              "Failover to Query foo Service in Namespace ns3",
			serviceReq:        serviceInNamespaceFailoverReq,
			healthFailCodec:   es.server.codec,
			expectedService:   serviceInNamespaceFailoverReq.Service.Service,
			expectedNamespace: serviceInNamespaceFailoverReq.Service.EnterpriseMeta.Namespace,
			expectedAddress:   serviceInNamespaceFailoverReq.Address,
			expectedPartition: "default",
		},
		{
			name:              "Failover to Query foo Service in Partition pt2",
			serviceReq:        serviceInPartitionReq,
			healthFailCodec:   es.server.codec,
			expectedService:   serviceInPartitionReq.Service.Service,
			expectedNamespace: "default",
			expectedAddress:   serviceInPartitionReq.Address,
			expectedPartition: serviceInPartitionReq.Service.Partition,
		},
		{
			name:              "Failover to Query foo Service in ns3 in Partition pt2",
			serviceReq:        serviceInPartitionAndNamespaceReq,
			healthFailCodec:   es.server.codec,
			expectedService:   serviceInPartitionAndNamespaceReq.Service.Service,
			expectedNamespace: serviceInPartitionAndNamespaceReq.Service.EnterpriseMeta.Namespace,
			expectedAddress:   serviceInPartitionAndNamespaceReq.Address,
			expectedPartition: serviceInPartitionAndNamespaceReq.Service.Partition,
		},
		{
			name:              "Failover to Query foo Service in ns3 in peer",
			serviceReq:        serviceInPeerWithNamespaceReq,
			healthFailCodec:   es.peeringServer.codec,
			expectedService:   serviceInPeerWithNamespaceReq.Service.Service,
			expectedNamespace: serviceInPeerWithNamespaceReq.Service.EnterpriseMeta.Namespace,
			expectedAddress:   serviceInPeerWithNamespaceReq.Address,
			expectedPartition: "pt2",
			expectedPeerName:  es.peeringServer.acceptingPeerName,
		},
		{
			name:              "Failover to Query foo Service in peer",
			serviceReq:        peerServiceReq,
			healthFailCodec:   es.peeringServer.codec,
			expectedService:   peerServiceReq.Service.Service,
			expectedNamespace: "default",
			expectedAddress:   peerServiceReq.Address,
			expectedPartition: "pt2",
			expectedPeerName:  es.peeringServer.acceptingPeerName,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var reply structs.PreparedQueryExecuteResponse
			require.NoError(t, msgpackrpc.CallWithCodec(es.server.codec, "PreparedQuery.Execute", &pqExecuteReq, &reply))

			require.Len(t, reply.Nodes, 1)
			assert.Equal(t, tt.expectedService, reply.Service)

			assert.Equal(t, tt.expectedService, reply.Nodes[0].Service.Service)
			assert.Equal(t, tt.expectedNamespace, reply.Nodes[0].Service.EnterpriseMeta.Namespace)
			assert.Equal(t, tt.expectedPartition, reply.Nodes[0].Service.EnterpriseMeta.Partition)
			assert.Equal(t, tt.expectedAddress, reply.Nodes[0].Node.Address)

			assert.Equal(t, tt.expectedPeerName, reply.PeerName)

			setHealthEnt(t, tt.healthFailCodec, *tt.serviceReq, api.HealthCritical)
			checkHealthStatus(t, es.server.codec, *tt.serviceReq, tt.expectedPartition, tt.expectedPeerName, api.HealthCritical, "")
		})
	}
	// End of peering tests

	// Now let's start testing sameness groups
	// Reset services health to passing so that we start fresh
	healthTrack.resetHealth(t)

	// Modify query to use a sameness group
	query = structs.PreparedQueryRequest{
		Datacenter: es.server.datacenter,
		Op:         structs.PreparedQueryCreate,
		Query: &structs.PreparedQuery{
			Name: "test-sg",
			Service: structs.ServiceQuery{
				Service: "foo",
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "pt2",
					Namespace: "ns3",
				},
				SamenessGroup: "sg1",
			},
			DNS: structs.QueryDNSOptions{
				TTL: "10s",
			},
		},
		WriteRequest: structs.WriteRequest{Token: "root"},
	}
	require.NoError(t, msgpackrpc.CallWithCodec(es.server.codec, "PreparedQuery.Apply", &query, &query.Query.ID))
	pqExecuteReq = structs.PreparedQueryExecuteRequest{
		Datacenter:    es.server.datacenter,
		QueryIDOrName: query.Query.ID,
		QueryOptions:  structs.QueryOptions{Token: es.execToken},
	}

	// Initialize a sameness groups with the server
	sg := structs.SamenessGroupConfigEntry{
		Name:         "sg1",
		IncludeLocal: true,
		Members: []structs.SamenessGroupMember{
			{
				Partition: "default",
			},
			{
				Peer: es.peeringServer.acceptingPeerName,
			},
		},
		EnterpriseMeta: acl.EnterpriseMeta{
			Partition: "pt2",
		},
	}
	setSamenessGroup(t, es.server.codec, "root", sg)

	// Run the sameness group tests
	tests = []struct {
		name              string
		serviceReq        *structs.RegisterRequest
		healthFailCodec   rpc.ClientCodec
		expectedPartition string
		expectedService   string
		expectedNamespace string
		expectedAddress   string
		expectedPeerName  string
	}{
		{
			name:              "Sameness Group Query foo Service in ns3 in Partition pt2",
			serviceReq:        serviceInPartitionAndNamespaceReq,
			healthFailCodec:   es.server.codec,
			expectedService:   serviceInPartitionAndNamespaceReq.Service.Service,
			expectedNamespace: serviceInPartitionAndNamespaceReq.Service.EnterpriseMeta.Namespace,
			expectedAddress:   serviceInPartitionAndNamespaceReq.Address,
			expectedPartition: serviceInPartitionAndNamespaceReq.Service.Partition,
		},
		{
			name:              "Sameness Group Failover to Query foo Service in Namespace ns3",
			serviceReq:        serviceInNamespaceFailoverReq,
			healthFailCodec:   es.server.codec,
			expectedService:   serviceInNamespaceFailoverReq.Service.Service,
			expectedNamespace: serviceInNamespaceFailoverReq.Service.EnterpriseMeta.Namespace,
			expectedAddress:   serviceInNamespaceFailoverReq.Address,
			expectedPartition: "default",
		},
		{
			name:              "Sameness Group Failover to Query foo Service in ns3 in peer",
			serviceReq:        serviceInPeerWithNamespaceReq,
			healthFailCodec:   es.peeringServer.codec,
			expectedService:   serviceInPeerWithNamespaceReq.Service.Service,
			expectedNamespace: serviceInPeerWithNamespaceReq.Service.EnterpriseMeta.Namespace,
			expectedAddress:   serviceInPeerWithNamespaceReq.Address,
			expectedPartition: "pt2",
			expectedPeerName:  es.peeringServer.acceptingPeerName,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var reply structs.PreparedQueryExecuteResponse
			require.NoError(t, msgpackrpc.CallWithCodec(es.server.codec, "PreparedQuery.Execute", &pqExecuteReq, &reply))

			require.Len(t, reply.Nodes, 1)
			assert.Equal(t, tt.expectedService, reply.Service)

			assert.Equal(t, tt.expectedService, reply.Nodes[0].Service.Service)
			assert.Equal(t, tt.expectedNamespace, reply.Nodes[0].Service.EnterpriseMeta.Namespace)
			assert.Equal(t, tt.expectedPartition, reply.Nodes[0].Service.EnterpriseMeta.Partition)
			assert.Equal(t, tt.expectedAddress, reply.Nodes[0].Node.Address)

			assert.Equal(t, tt.expectedPeerName, reply.PeerName)

			setHealthEnt(t, tt.healthFailCodec, *tt.serviceReq, api.HealthCritical)
			checkHealthStatus(t, es.server.codec, *tt.serviceReq, tt.expectedPartition, tt.expectedPeerName, api.HealthCritical, "")
		})
	}
	// End of sameness group tests

	// Now let's start testing WAN Federation
	// Reset the service health
	healthTrack.resetHealth(t)

	// Delete the partition as it's not compatible with WAN federation and initialize WAN federation
	require.NoError(t, deleteTestPartition(es.server.server, "root", "pt2"))
	healthTrack = healthTrack.removePartitions("pt2")
	es.initWanFed(t)

	// Create namespace on a wan federated dc
	require.NoError(t, upsertTestNamespace(es.wanServer.codec, "root", es.wanServer.datacenter, "ns3", nil))
	checkNamespace(t, es.wanServer.codec, "ns3", "default", es.wanServer.datacenter)

	// Modify query failover rules for the wan federation test cases
	query = structs.PreparedQueryRequest{
		Datacenter: es.server.datacenter,
		Op:         structs.PreparedQueryCreate,
		Query: &structs.PreparedQuery{
			Name: "test-wan",
			Service: structs.ServiceQuery{
				Service:        "foo",
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
				Failover: structs.QueryFailoverOptions{
					Targets: []structs.QueryFailoverTarget{
						{
							Datacenter: "dc2",
							EnterpriseMeta: acl.EnterpriseMeta{
								Namespace: "ns3",
							},
						},
						{
							Datacenter: "dc2",
						},
					},
				},
			},
			DNS: structs.QueryDNSOptions{
				TTL: "10s",
			},
		},
		WriteRequest: structs.WriteRequest{Token: "root"},
	}
	require.NoError(t, msgpackrpc.CallWithCodec(es.server.codec, "PreparedQuery.Apply", &query, &query.Query.ID))
	pqExecuteReq = structs.PreparedQueryExecuteRequest{
		Datacenter:    es.server.datacenter,
		QueryIDOrName: query.Query.ID,
		QueryOptions:  structs.QueryOptions{Token: es.execToken},
	}

	// Register a service in a namespace that will be the first one queried
	firstWanServiceReq := &structs.RegisterRequest{
		Datacenter: es.server.datacenter,
		Node:       "node1",
		Address:    "198.18.0.1",
		Service: &structs.NodeService{
			Service:        "foo",
			Port:           80,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		},
		WriteRequest: structs.WriteRequest{Token: "root"},
	}
	require.NoError(t, msgpackrpc.CallWithCodec(es.server.codec, "Catalog.Register", firstWanServiceReq, &registrationReply))
	healthTrack = append(healthTrack, serviceRequestCodec{firstWanServiceReq, es.server.codec})

	// Register the foo service in wan federated dc
	wanServiceReq := &structs.RegisterRequest{
		Datacenter: es.wanServer.datacenter,
		Node:       "node1",
		Address:    "198.20.0.1",
		Service: &structs.NodeService{
			Service: "foo",
			Port:    80,
		},
		WriteRequest: structs.WriteRequest{Token: "root"},
	}
	require.NoError(t, msgpackrpc.CallWithCodec(es.wanServer.codec, "Catalog.Register", wanServiceReq, &registrationReply))
	healthTrack = append(healthTrack, serviceRequestCodec{wanServiceReq, es.wanServer.codec})

	// Register the foo service in wan federated dc in a namespace
	wanServiceReqInNamespace := &structs.RegisterRequest{
		Datacenter: es.wanServer.datacenter,
		Node:       "node2",
		Address:    "198.20.0.2",
		Service: &structs.NodeService{
			Service:        "foo",
			Port:           80,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "ns3"},
		},
		WriteRequest: structs.WriteRequest{Token: "root"},
	}
	require.NoError(t, msgpackrpc.CallWithCodec(es.wanServer.codec, "Catalog.Register", wanServiceReqInNamespace, &registrationReply))

	wanTests := []struct {
		name               string
		serviceReq         *structs.RegisterRequest
		healthFailCodec    rpc.ClientCodec
		expectedService    string
		expectedNamespace  string
		expectedAddress    string
		expectedDatacenter string
	}{
		{
			name:               "Wan Query foo Service in Namespace Foo",
			serviceReq:         firstWanServiceReq,
			healthFailCodec:    es.server.codec,
			expectedService:    firstWanServiceReq.Service.Service,
			expectedNamespace:  firstWanServiceReq.Service.EnterpriseMeta.Namespace,
			expectedAddress:    firstWanServiceReq.Address,
			expectedDatacenter: firstWanServiceReq.Datacenter,
		},
		{
			name:               "Wan Failover to Query foo Service in WAN datacenter and in namespace Foo",
			serviceReq:         wanServiceReqInNamespace,
			healthFailCodec:    es.wanServer.codec,
			expectedService:    wanServiceReqInNamespace.Service.Service,
			expectedNamespace:  wanServiceReqInNamespace.Service.EnterpriseMeta.Namespace,
			expectedAddress:    wanServiceReqInNamespace.Address,
			expectedDatacenter: wanServiceReqInNamespace.Datacenter,
		},
		{
			name:               "Wan Failover to Query foo Service in WAN datacenter and no namespace",
			serviceReq:         wanServiceReq,
			healthFailCodec:    es.wanServer.codec,
			expectedService:    wanServiceReq.Service.Service,
			expectedNamespace:  "default",
			expectedAddress:    wanServiceReq.Address,
			expectedDatacenter: wanServiceReq.Datacenter,
		},
	}

	for _, tt := range wanTests {
		t.Run(tt.name, func(t *testing.T) {
			var reply structs.PreparedQueryExecuteResponse
			require.NoError(t, msgpackrpc.CallWithCodec(es.server.codec, "PreparedQuery.Execute", &pqExecuteReq, &reply))

			require.Len(t, reply.Nodes, 1)
			assert.Equal(t, tt.expectedService, reply.Service)

			assert.Equal(t, tt.expectedService, reply.Nodes[0].Service.Service)
			assert.Equal(t, tt.expectedNamespace, reply.Nodes[0].Service.EnterpriseMeta.Namespace)
			assert.Equal(t, tt.expectedAddress, reply.Nodes[0].Node.Address)
			assert.Equal(t, tt.expectedDatacenter, reply.Nodes[0].Node.Datacenter)

			setHealthEnt(t, tt.healthFailCodec, *tt.serviceReq, api.HealthCritical)
			checkHealthStatus(t, es.server.codec, *tt.serviceReq, "", "", api.HealthCritical, tt.expectedDatacenter)
		})
	}

	// Reset the health to satisfy the linter,
	// it's better to do this in case we want to add more tests in the future
	healthTrack.resetHealth(t)
}

func TestPreparedQuery_Enterprise_querySameness_Error(t *testing.T) {
	t.Parallel()
	// No sameness groups created
	mock := &mockQueryServer{
		SamenessGroup: map[string]*structs.SamenessGroupConfigEntry{
			"sg1": nil,
		},
	}

	tests := []struct {
		name                  string
		query                 structs.PreparedQuery
		expectedErrorContains string
	}{
		{
			name: "empty sg error",
			query: structs.PreparedQuery{
				Name: "test",
				Service: structs.ServiceQuery{
					SamenessGroup: "sg1",
				},
			},
			expectedErrorContains: "no sameness group",
		},
		{
			name: "no sg error",
			query: structs.PreparedQuery{
				Name: "test",
				Service: structs.ServiceQuery{
					SamenessGroup: "no-exist",
				},
			},
			expectedErrorContains: "unable to find",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var reply structs.PreparedQueryExecuteResponse
			err := querySameness(mock, tt.query, &structs.PreparedQueryExecuteRequest{}, &reply)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.expectedErrorContains)
		})
	}
}

func TestPreparedQuery_Enterprise_querySameness_SingleEntry(t *testing.T) {
	t.Parallel()
	query := structs.PreparedQuery{
		Name: "test",
		Service: structs.ServiceQuery{
			SamenessGroup: "sg1",
		},
	}

	queryfn := func(args *structs.PreparedQueryExecuteRemoteRequest, reply *structs.PreparedQueryExecuteResponse) error {
		return nil
	}

	// No sameness groups created
	mock := &mockQueryServer{
		SamenessGroup: map[string]*structs.SamenessGroupConfigEntry{
			"sg1": {
				Name:         "sg1",
				IncludeLocal: true,
			},
		},
		QueryFn: queryfn,
	}

	var reply structs.PreparedQueryExecuteResponse
	err := querySameness(mock, query, &structs.PreparedQueryExecuteRequest{}, &reply)
	require.NoError(t, err)
	assert.Equal(t, "partition:default", mock.JoinQueryLog())
	assert.Equal(t, 0, len(reply.Nodes))
}

func TestPreparedQuery_Enterprise_querySameness(t *testing.T) {
	t.Parallel()

	ns := "ns1"
	ap := "ap1"
	sgName := "sg1"
	sgKey := sgName
	sgKeyNs := fmt.Sprintf("%s-%s", sgName, ns)
	sgKeyAp := fmt.Sprintf("%s-%s", sgName, ap)
	sgPeer := "sameness-peer"
	sgAp := "sameness-partition"
	sgPeerInAp := "sameness-peer-in-partition"
	sgApInAp := "sameness-partition-in-partition"
	sgPeerInNs := "sameness-peer-in-namespace"
	sgApInNs := "sameness-partition-in-namespace"

	query := structs.PreparedQuery{
		Name: "test",
		Service: structs.ServiceQuery{
			SamenessGroup: sgName,
		},
	}

	queryNs := structs.PreparedQuery{
		Name: "test",
		Service: structs.ServiceQuery{
			SamenessGroup: sgName,
			EnterpriseMeta: acl.EnterpriseMeta{
				Namespace: ns,
			},
		},
	}

	queryPartition := structs.PreparedQuery{
		Name: "test",
		Service: structs.ServiceQuery{
			SamenessGroup: sgName,
			EnterpriseMeta: acl.EnterpriseMeta{
				Partition: ap,
			},
		},
	}

	nodes := func() structs.CheckServiceNodes {
		return structs.CheckServiceNodes{
			structs.CheckServiceNode{
				Node: &structs.Node{Node: "node1"},
			},
			structs.CheckServiceNode{
				Node: &structs.Node{Node: "node2"},
			},
			structs.CheckServiceNode{
				Node: &structs.Node{Node: "node3"},
			},
		}
	}

	tests := []struct {
		name               string
		datacenters        []string
		queryfn            func(args *structs.PreparedQueryExecuteRemoteRequest, reply *structs.PreparedQueryExecuteResponse) error
		query              structs.PreparedQuery
		expectedPeer       string
		expectedDatacenter string
		expectedNamespace  string
		expectedPartition  string
		expectedReplies    int
		expectedQuery      string
	}{
		{
			name: "sameness group local",
			queryfn: func(args *structs.PreparedQueryExecuteRemoteRequest, reply *structs.PreparedQueryExecuteResponse) error {
				if args.Query.Service.Partition == "default" {
					reply.Nodes = nodes()
				}
				return nil
			},
			query:              query,
			datacenters:        []string{"dc44"},
			expectedPeer:       "",
			expectedDatacenter: "", // Peers have the DC set to the local DC
			expectedNamespace:  "",
			expectedPartition:  "default",
			expectedReplies:    0,
			expectedQuery:      "partition:default",
		},
		{
			name: "sameness group peer",
			queryfn: func(args *structs.PreparedQueryExecuteRemoteRequest, reply *structs.PreparedQueryExecuteResponse) error {
				if args.Query.Service.Peer == sgPeer {
					reply.Nodes = nodes()
				}
				return nil
			},
			query:              query,
			datacenters:        []string{"dc44"},
			expectedPeer:       sgPeer,
			expectedDatacenter: localTestDC,
			expectedNamespace:  "",
			expectedPartition:  "default",
			expectedReplies:    1,
			expectedQuery:      "partition:default|peer:sameness-peer",
		},
		{
			name: "sameness group partition",
			queryfn: func(args *structs.PreparedQueryExecuteRemoteRequest, reply *structs.PreparedQueryExecuteResponse) error {
				if args.Query.Service.Partition == sgAp {
					reply.Nodes = nodes()
				}
				return nil
			},
			query:              query,
			datacenters:        []string{"dc44"},
			expectedPeer:       "",
			expectedDatacenter: "",
			expectedNamespace:  "",
			expectedPartition:  sgAp,
			expectedReplies:    2,
			expectedQuery:      "partition:default|peer:sameness-peer|partition:sameness-partition",
		},
		{
			name: "sameness group local namespace",
			queryfn: func(args *structs.PreparedQueryExecuteRemoteRequest, reply *structs.PreparedQueryExecuteResponse) error {
				if args.Query.Service.Namespace == ns && args.Query.Service.Partition == "default" {
					reply.Nodes = nodes()
				}
				return nil
			},
			query:              queryNs,
			datacenters:        []string{"dc44"},
			expectedPeer:       "",
			expectedDatacenter: "", // Peers have the DC set to the local DC
			expectedNamespace:  ns,
			expectedPartition:  "default",
			expectedReplies:    0,
			expectedQuery:      "partition:default",
		},
		{
			name: "sameness group peer in namespace",
			queryfn: func(args *structs.PreparedQueryExecuteRemoteRequest, reply *structs.PreparedQueryExecuteResponse) error {
				if args.Query.Service.Namespace == ns && args.Query.Service.Peer == sgPeerInNs {
					reply.Nodes = nodes()
				}
				return nil
			},
			query:              queryNs,
			datacenters:        []string{"dc44"},
			expectedPeer:       sgPeerInNs,
			expectedDatacenter: localTestDC,
			expectedNamespace:  ns,
			expectedPartition:  "default",
			expectedReplies:    1,
			expectedQuery:      "partition:default|peer:sameness-peer-in-namespace",
		},
		{
			name: "sameness group namespace in partition ",
			queryfn: func(args *structs.PreparedQueryExecuteRemoteRequest, reply *structs.PreparedQueryExecuteResponse) error {
				if args.Query.Service.Namespace == ns && args.Query.Service.Partition == sgApInNs {
					reply.Nodes = nodes()
				}
				return nil
			},
			query:              queryNs,
			datacenters:        []string{"dc44"},
			expectedPeer:       "",
			expectedDatacenter: "",
			expectedNamespace:  ns,
			expectedPartition:  sgApInNs,
			expectedReplies:    2,
			expectedQuery:      "partition:default|peer:sameness-peer-in-namespace|partition:sameness-partition-in-namespace",
		},
		{
			name: "sameness group local partition",
			queryfn: func(args *structs.PreparedQueryExecuteRemoteRequest, reply *structs.PreparedQueryExecuteResponse) error {
				if args.Query.Service.Partition == sgAp {
					reply.Nodes = nodes()
				}
				return nil
			},
			query:              queryPartition,
			datacenters:        []string{"dc44"},
			expectedPeer:       "",
			expectedDatacenter: "", // Peers have the DC set to the local DC
			expectedNamespace:  "",
			expectedPartition:  sgAp,
			expectedReplies:    0,
			expectedQuery:      "partition:sameness-partition",
		},
		{
			name: "sameness group peer in namespace",
			queryfn: func(args *structs.PreparedQueryExecuteRemoteRequest, reply *structs.PreparedQueryExecuteResponse) error {
				if args.Query.Service.Peer == sgPeerInAp {
					reply.Nodes = nodes()
				}
				return nil
			},
			query:              queryPartition,
			datacenters:        []string{"dc44"},
			expectedPeer:       sgPeerInAp,
			expectedDatacenter: localTestDC,
			expectedNamespace:  "",
			expectedPartition:  sgAp,
			expectedReplies:    1,
			expectedQuery:      "partition:sameness-partition|peer:sameness-peer-in-partition",
		},
		{
			name: "sameness group namespace in partition ",
			queryfn: func(args *structs.PreparedQueryExecuteRemoteRequest, reply *structs.PreparedQueryExecuteResponse) error {
				if args.Query.Service.Partition == sgApInAp {
					reply.Nodes = nodes()
				}
				return nil
			},
			query:              queryPartition,
			datacenters:        []string{"dc44"},
			expectedPeer:       "",
			expectedDatacenter: "",
			expectedNamespace:  "",
			expectedPartition:  sgApInAp,
			expectedReplies:    2,
			expectedQuery:      "partition:sameness-partition|peer:sameness-peer-in-partition|partition:sameness-partition-in-partition",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mock := &mockQueryServer{
				QueryFn: tt.queryfn,
				SamenessGroup: map[string]*structs.SamenessGroupConfigEntry{
					sgKey: {
						Name:         sgName,
						IncludeLocal: true,
						Members: []structs.SamenessGroupMember{
							{
								Peer: sgPeer,
							},
							{
								Partition: sgAp,
							},
						},
					},
					sgKeyNs: {
						Name:         sgName,
						IncludeLocal: true,
						Members: []structs.SamenessGroupMember{
							{
								Peer: sgPeerInNs,
							},
							{
								Partition: sgApInNs,
							},
						},
					},
					sgKeyAp: {
						Name:         sgName,
						IncludeLocal: true,
						EnterpriseMeta: acl.EnterpriseMeta{
							Partition: sgAp,
						},
						Members: []structs.SamenessGroupMember{
							{
								Peer: sgPeerInAp,
							},
							{
								Partition: sgApInAp,
							},
						},
					},
				},
			}

			var reply structs.PreparedQueryExecuteResponse
			err := querySameness(mock, tt.query, &structs.PreparedQueryExecuteRequest{}, &reply)
			require.NoError(t, err)
			assert.Equal(t, tt.expectedPeer, reply.PeerName)
			assert.Equal(t, tt.expectedReplies, reply.Failovers)
			assert.Equal(t, tt.expectedPartition, reply.Partition)
			assert.Equal(t, tt.expectedDatacenter, reply.Datacenter)
			assert.Equal(t, tt.expectedNamespace, reply.Namespace)
			assert.Equal(t, nodes(), reply.Nodes)
			assert.Equal(t, tt.expectedQuery, mock.JoinQueryLog())
		})
	}
}

func TestPreparedQuery_Enterprise_Failover(t *testing.T) {
	t.Parallel()

	query := structs.PreparedQuery{
		Name: "test",
		Service: structs.ServiceQuery{
			Failover: structs.QueryFailoverOptions{
				NearestN:    0,
				Datacenters: []string{""},
			},
		},
	}

	nodes := func() structs.CheckServiceNodes {
		return structs.CheckServiceNodes{
			structs.CheckServiceNode{
				Node: &structs.Node{Node: "node1"},
			},
			structs.CheckServiceNode{
				Node: &structs.Node{Node: "node2"},
			},
			structs.CheckServiceNode{
				Node: &structs.Node{Node: "node3"},
			},
		}
	}

	ns := "ns1"
	pt := "pt1"
	dc := "dc44"
	peer := "cluster-02"

	targets := []structs.QueryFailoverTarget{
		{Peer: "cluster-01"},
		{Peer: "cluster-02", EnterpriseMeta: acl.EnterpriseMeta{Namespace: ns}},
		{EnterpriseMeta: acl.EnterpriseMeta{Partition: pt}},
		{EnterpriseMeta: acl.EnterpriseMeta{Namespace: ns}},
		{EnterpriseMeta: acl.EnterpriseMeta{Partition: pt, Namespace: ns}},
		{Datacenter: dc},
		{Datacenter: dc, EnterpriseMeta: acl.EnterpriseMeta{Namespace: ns}},
	}

	tests := []struct {
		name               string
		targets            []structs.QueryFailoverTarget
		datacenters        []string
		queryfn            func(args *structs.PreparedQueryExecuteRemoteRequest, reply *structs.PreparedQueryExecuteResponse) error
		expectedPeer       string
		expectedDatacenter string
		expectedNamespace  string
		expectedPartition  string
		expectedReplies    int
		expectedQuery      string
	}{
		{
			name:    "peer and namespace data",
			targets: targets,
			queryfn: func(args *structs.PreparedQueryExecuteRemoteRequest, reply *structs.PreparedQueryExecuteResponse) error {
				if args.Query.Service.Peer == peer && args.Query.Service.Namespace == ns {
					reply.Nodes = nodes()
				}
				return nil
			},
			datacenters:        []string{"dc44"},
			expectedPeer:       peer,
			expectedDatacenter: localTestDC, // Peers have the DC set to the local DC
			expectedNamespace:  ns,
			expectedPartition:  "",
			expectedReplies:    2,
			expectedQuery:      "peer:cluster-01|peer:cluster-02",
		},
		{
			name:    "partition data",
			targets: targets,
			queryfn: func(args *structs.PreparedQueryExecuteRemoteRequest, reply *structs.PreparedQueryExecuteResponse) error {
				if args.Query.Service.Partition == pt {
					reply.Nodes = nodes()
				}
				return nil
			},
			datacenters:        []string{"dc44"},
			expectedPeer:       "",
			expectedDatacenter: "",
			expectedNamespace:  "",
			expectedPartition:  pt,
			expectedReplies:    3,
			expectedQuery:      "peer:cluster-01|peer:cluster-02|partition:pt1",
		},
		{
			name:    "namespace data",
			targets: targets,
			queryfn: func(args *structs.PreparedQueryExecuteRemoteRequest, reply *structs.PreparedQueryExecuteResponse) error {
				if args.Query.Service.Namespace == ns && args.Query.Service.Peer == "" {
					reply.Nodes = nodes()
				}
				return nil
			},
			datacenters:        []string{"dc44"},
			expectedPeer:       "",
			expectedDatacenter: "",
			expectedNamespace:  ns,
			expectedPartition:  "",
			expectedReplies:    4,
			expectedQuery:      "peer:cluster-01|peer:cluster-02|partition:pt1|namespace:ns1",
		},
		{
			name:    "partition and namespace data",
			targets: targets,
			queryfn: func(args *structs.PreparedQueryExecuteRemoteRequest, reply *structs.PreparedQueryExecuteResponse) error {
				if args.Query.Service.Namespace == ns && args.Query.Service.Partition == pt {
					reply.Nodes = nodes()
				}
				return nil
			},
			datacenters:        []string{"dc44"},
			expectedPeer:       "",
			expectedDatacenter: "",
			expectedNamespace:  ns,
			expectedPartition:  pt,
			expectedReplies:    5,
			expectedQuery:      "peer:cluster-01|peer:cluster-02|partition:pt1|namespace:ns1|partition:pt1",
		},
		{
			name:    "datacenter and namespace",
			targets: targets,
			queryfn: func(args *structs.PreparedQueryExecuteRemoteRequest, reply *structs.PreparedQueryExecuteResponse) error {
				if args.Datacenter == dc && args.Query.Service.Namespace == ns {
					reply.Nodes = nodes()
				}
				return nil
			},
			datacenters:        []string{"dc44"},
			expectedPeer:       "",
			expectedDatacenter: dc,
			expectedNamespace:  ns,
			expectedPartition:  "",
			expectedReplies:    7,
			expectedQuery:      "peer:cluster-01|peer:cluster-02|partition:pt1|namespace:ns1|partition:pt1|dc44:PreparedQuery.ExecuteRemote|namespace:ns1",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			query.Service.Failover.Datacenters = nil
			query.Service.Failover.Targets = tt.targets

			mock := &mockQueryServer{
				Datacenters: tt.datacenters,
				QueryFn:     tt.queryfn,
			}

			var reply structs.PreparedQueryExecuteResponse
			require.NoError(t, queryFailover(mock, query, &structs.PreparedQueryExecuteRequest{}, &reply))
			assert.Equal(t, tt.expectedPeer, reply.PeerName)
			assert.Equal(t, tt.expectedReplies, reply.Failovers)
			assert.Equal(t, tt.expectedPartition, reply.Partition)
			assert.Equal(t, tt.expectedDatacenter, reply.Datacenter)
			assert.Equal(t, tt.expectedNamespace, reply.Namespace)
			assert.Equal(t, nodes(), reply.Nodes)
			assert.Equal(t, tt.expectedQuery, mock.JoinQueryLog())
		})
	}
}

func createExecutePeeringServersEnt(t *testing.T) *executeServers {
	es := newExecuteServers(t)
	es.initTokensEnt(t)
	es.exportPeeringServicesEnt(t)
	require.NoError(t, upsertTestPartition(es.server.server, "root", "pt2", nil))
	es.initPeering(t, "pt2")

	return es
}

func (es *executeServers) exportPeeringServicesEnt(t *testing.T) {
	require.NotNil(t, es.peeringServer)
	exportedServices := structs.ConfigEntryRequest{
		Op:         structs.ConfigEntryUpsert,
		Datacenter: "dc3",
		Entry: &structs.ExportedServicesConfigEntry{
			Name: "default",
			Services: []structs.ExportedService{
				{
					Name:      "foo",
					Consumers: []structs.ServiceConsumer{{Peer: es.peeringServer.dialingPeerName}},
				},
				{
					Name:      "foo",
					Namespace: "ns3",
					Consumers: []structs.ServiceConsumer{{Peer: es.peeringServer.dialingPeerName}},
				},
			},
		},
	}
	var configOutput bool
	require.NoError(t, msgpackrpc.CallWithCodec(es.peeringServer.codec, "ConfigEntry.Apply", &exportedServices, &configOutput))
	require.True(t, configOutput)
}

func (es *executeServers) initTokensEnt(t *testing.T) {
	es.execNoNodesToken = createTokenWithPolicyName(t, es.server.codec, "no-nodes", `service_prefix "foo" { policy = "read" }`, "root")
	rules := `
		partition_prefix "" 
		{ 
		  namespace_prefix "" 
		  { 
			policy = "read"
			service_prefix "" 
			{ 
			  policy = "read" 
			} 
			node_prefix "" 
			{ 
			  policy = "read" 
			} 
		  } 
		  peering = "read" 
		} 
	`
	es.execToken = createTokenWithPolicyName(t, es.server.codec, "with-read", rules, "root")
	es.denyToken = createTokenWithPolicyName(t, es.server.codec, "with-deny", `service_prefix "foo" { policy = "deny" }`, "root")
}

func setHealthEnt(t *testing.T, codec rpc.ClientCodec, originalReq structs.RegisterRequest, healthStatus string) {
	originalReq.Check = &structs.HealthCheck{
		Name:           "manual-health-check",
		Status:         healthStatus,
		ServiceID:      originalReq.Service.Service,
		EnterpriseMeta: originalReq.Service.EnterpriseMeta,
	}

	var out struct{}
	require.NoError(t, msgpackrpc.CallWithCodec(codec, "Catalog.Register", &originalReq, &out))
}

func checkHealthStatus(t *testing.T, codec rpc.ClientCodec, originalReq structs.RegisterRequest, localPartition, peerName string, expectedHealthStatus string, datacenter string) {
	chkReq := structs.ServiceSpecificRequest{
		Datacenter:     datacenter,
		ServiceName:    originalReq.Service.Service,
		EnterpriseMeta: acl.NewEnterpriseMetaWithPartition(localPartition, originalReq.Service.NamespaceOrDefault()),
		PeerName:       peerName,
		QueryOptions: structs.QueryOptions{
			Token: "root",
		},
	}

	var checks structs.IndexedCheckServiceNodes
	retry.Run(t, func(r *retry.R) {
		require.NoError(r, msgpackrpc.CallWithCodec(codec, "Health.ServiceNodes", &chkReq, &checks))

		if len(checks.Nodes) != 0 && len(checks.Nodes[0].Checks) != 0 {
			require.Equal(r, expectedHealthStatus, checks.Nodes[0].Checks[0].Status)
		} else {
			r.FailNow()
		}
	})
}

func checkNamespace(t *testing.T, codec rpc.ClientCodec, namespace string, partition string, datacenter string) {
	req := pbnamespace.NamespaceReadRequest{
		Name:             namespace,
		Partition:        partition,
		TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: datacenter},
		QueryOptions:     &pbcommon.QueryOptions{Token: "root"},
	}

	var resp pbnamespace.NamespaceResponse
	retry.Run(t, func(r *retry.R) {
		require.NoError(r, msgpackrpc.CallWithCodec(codec, "Namespace.Read", &req, &resp))
		if resp.Namespace == nil {
			r.FailNow()
		} else if resp.Namespace.Name != namespace {
			r.FailNow()
		}
	})
}

func upsertTestPartition(srv *Server, secret, partitionName string, modify func(ns *pbpartition.Partition)) error {
	arg := &pbpartition.PartitionWriteRequest{
		Partition:    &pbpartition.Partition{Name: partitionName},
		WriteRequest: &pbcommon.WriteRequest{Token: secret},
	}

	if modify != nil {
		modify(arg.Partition)
	}

	err := srv.GetPartitionBackend().Apply().Write(arg)

	if err != nil {
		return err
	}

	return nil
}

func deleteTestPartition(srv *Server, secret, partitionName string) error {
	markForDelete := &pbpartition.PartitionWriteRequest{
		Partition:    &pbpartition.Partition{Name: partitionName, DeletedAt: timestamppb.New(time.Now())},
		WriteRequest: &pbcommon.WriteRequest{Token: secret},
	}

	err := srv.GetPartitionBackend().Apply().Write(markForDelete)
	if err != nil {
		return err
	}

	deleteArg := &pbpartition.PartitionDeleteRequest{
		Name:         partitionName,
		WriteRequest: &pbcommon.WriteRequest{Token: secret},
	}

	err = srv.GetPartitionBackend().Apply().Delete(deleteArg)
	if err != nil {
		return err
	}

	return nil
}

func setSamenessGroup(t *testing.T, codec rpc.ClientCodec, secret string, samenessGroup structs.SamenessGroupConfigEntry) {
	_, err := upsertTestConfigEntry(codec, secret, "dc1",
		structs.SamenessGroup, func(raw structs.ConfigEntry) {
			cfg := raw.(*structs.SamenessGroupConfigEntry)
			cfg.Name = samenessGroup.Name
			cfg.EnterpriseMeta = samenessGroup.EnterpriseMeta
			cfg.Partition = samenessGroup.Partition
			cfg.Namespace = samenessGroup.Namespace
			cfg.IncludeLocal = samenessGroup.IncludeLocal
			cfg.Meta = samenessGroup.Meta
			cfg.ModifyIndex = samenessGroup.ModifyIndex
			cfg.Members = make([]structs.SamenessGroupMember, len(samenessGroup.Members))
			copy(cfg.Members, samenessGroup.Members)
		})
	require.NoError(t, err)
}

type serviceRequestCodec struct {
	registerRequest *structs.RegisterRequest
	codec           rpc.ClientCodec
}

type serviceRequestCodecs []serviceRequestCodec

func (srs serviceRequestCodecs) removePartitions(partitionName string) serviceRequestCodecs {
	out := make(serviceRequestCodecs, 0)
	for _, sr := range srs {
		if sr.registerRequest.Partition != partitionName {
			out = append(out, sr)
		}
	}
	return out
}

func (srs serviceRequestCodecs) resetHealth(t *testing.T) {
	// Reset services health to passing so that we start fresh
	for _, sr := range srs {
		setHealthEnt(t, sr.codec, *sr.registerRequest, api.HealthPassing)
	}
}
