//go:build consulent
// +build consulent

package consul

import (
	"testing"
	"time"

	msgpackrpc "github.com/hashicorp/consul-net-rpc/net-rpc-msgpackrpc"
	"github.com/hashicorp/consul-net-rpc/net/rpc"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/proto/private/pbcommon"
	"github.com/hashicorp/consul/proto/private/pbnamespace"
	"github.com/hashicorp/consul/proto/private/pbpartition"
	"github.com/hashicorp/consul/sdk/testutil/retry"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
)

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
	require.NoError(t, upsertTestPartition(es.server.server, "root", "pt2", nil))
	_, err := upsertTestCustomizedNamespaceInPartition(es.server.codec, "root", es.server.datacenter, "ns3", "pt2", nil)
	require.NoError(t, err)

	// Create namespaces in peering server
	require.NoError(t, upsertTestNamespace(es.peeringServer.codec, "root", es.peeringServer.datacenter, "ns3", nil))

	// Register a few services for testing
	// Register a service in a namespace that will be the first one queried
	firstServiceReq := &structs.RegisterRequest{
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
	var registrationReply struct{}
	require.NoError(t, msgpackrpc.CallWithCodec(es.server.codec, "Catalog.Register", firstServiceReq, &registrationReply))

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

	// Set up a service query with failovers.
	query := structs.PreparedQueryRequest{
		Datacenter: es.server.datacenter,
		Op:         structs.PreparedQueryCreate,
		Query: &structs.PreparedQuery{
			Name: "test-peer",
			//Token: "root",
			Service: structs.ServiceQuery{
				Service:        "foo",
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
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
							},
						},
						{
							Peer: es.peeringServer.acceptingPeerName,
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
			name:              "Query foo Service in Namespace Foo",
			serviceReq:        firstServiceReq,
			healthFailCodec:   es.server.codec,
			expectedService:   firstServiceReq.Service.Service,
			expectedNamespace: firstServiceReq.Service.EnterpriseMeta.Namespace,
			expectedAddress:   firstServiceReq.Address,
			expectedPartition: "default",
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
			expectedPartition: "default",
			expectedPeerName:  es.peeringServer.acceptingPeerName,
		},
		{
			name:              "Failover to Query foo Service in peer",
			serviceReq:        peerServiceReq,
			healthFailCodec:   es.peeringServer.codec,
			expectedService:   peerServiceReq.Service.Service,
			expectedNamespace: "default",
			expectedAddress:   peerServiceReq.Address,
			expectedPartition: "default",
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
			checkHealthStatus(t, es.server.codec, *tt.serviceReq, tt.expectedPeerName, api.HealthCritical, "")
		})
	}
	// End of peering tests

	// Now let's start testing WAN Federation
	// Delete the partition as it's not compatible with WAN federation and initialize WAN federation
	require.NoError(t, deleteTestPartition(es.server.server, "root", "pt2"))
	es.initWanFed(t)

	// Create namespace on a wan federated dc
	require.NoError(t, upsertTestNamespace(es.wanServer.codec, "root", es.wanServer.datacenter, "ns3", nil))
	checkNamespace(t, es.wanServer.codec, "ns3", "default", es.wanServer.datacenter)

	// Modify query failover rules for the wan federation test cases
	query.Query.Name = "test-wan"
	query.Query.ID = ""
	query.Query.Service.Failover = structs.QueryFailoverOptions{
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
	}
	require.NoError(t, msgpackrpc.CallWithCodec(es.server.codec, "PreparedQuery.Apply", &query, &query.Query.ID))
	pqExecuteReq = structs.PreparedQueryExecuteRequest{
		Datacenter:    es.server.datacenter,
		QueryIDOrName: query.Query.ID,
		QueryOptions:  structs.QueryOptions{Token: es.execToken},
	}

	// Register some services for testing
	// Reset first services health to passing so that we start fresh
	setHealthEnt(t, es.server.codec, *firstServiceReq, api.HealthPassing)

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
			serviceReq:         firstServiceReq,
			healthFailCodec:    es.server.codec,
			expectedService:    firstServiceReq.Service.Service,
			expectedNamespace:  firstServiceReq.Service.EnterpriseMeta.Namespace,
			expectedAddress:    firstServiceReq.Address,
			expectedDatacenter: firstServiceReq.Datacenter,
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
			checkHealthStatus(t, es.server.codec, *tt.serviceReq, "", api.HealthCritical, tt.expectedDatacenter)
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
		{Peer: "cluster-02", EnterpriseMeta: acl.EnterpriseMeta{Namespace: "ns1"}},
		{EnterpriseMeta: acl.EnterpriseMeta{Partition: "pt1"}},
		{EnterpriseMeta: acl.EnterpriseMeta{Namespace: "ns1"}},
		{EnterpriseMeta: acl.EnterpriseMeta{Partition: "pt1", Namespace: "ns1"}},
		{Datacenter: "dc44"},
		{Datacenter: "dc44", EnterpriseMeta: acl.EnterpriseMeta{Namespace: "ns1"}},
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
			expectedDatacenter: "",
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
			expectedQuery:      "peer:cluster-01|peer:cluster-02|:PreparedQuery.ExecuteRemote",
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
			expectedQuery:      "peer:cluster-01|peer:cluster-02|:PreparedQuery.ExecuteRemote|:PreparedQuery.ExecuteRemote",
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
			expectedQuery:      "peer:cluster-01|peer:cluster-02|:PreparedQuery.ExecuteRemote|:PreparedQuery.ExecuteRemote|:PreparedQuery.ExecuteRemote",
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
			expectedQuery:      "peer:cluster-01|peer:cluster-02|:PreparedQuery.ExecuteRemote|:PreparedQuery.ExecuteRemote|:PreparedQuery.ExecuteRemote|dc44:PreparedQuery.ExecuteRemote|dc44:PreparedQuery.ExecuteRemote",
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
			if err := queryFailover(mock, query, &structs.PreparedQueryExecuteRequest{}, &reply); err != nil {
				t.Fatalf("err: %v", err)
			}
			assert.Equal(t, tt.expectedPeer, reply.PeerName)
			assert.Equal(t, tt.expectedReplies, reply.Failovers)
			assert.Equal(t, nodes(), reply.Nodes)
			assert.Equal(t, tt.expectedQuery, mock.JoinQueryLog())
		})
	}
}

func createExecutePeeringServersEnt(t *testing.T) *executeServers {
	es := newExecuteServers(t)
	es.initTokensEnt(t)
	es.exportPeeringServicesEnt(t)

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
					Consumers: []structs.ServiceConsumer{{Peer: es.peeringServer.dialingPeerName}},
					Namespace: "ns3",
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

func checkHealthStatus(t *testing.T, codec rpc.ClientCodec, originalReq structs.RegisterRequest, peerName string, expectedHealthStatus string, datacenter string) {
	chkReq := structs.ServiceSpecificRequest{
		Datacenter:     datacenter,
		ServiceName:    originalReq.Service.Service,
		EnterpriseMeta: originalReq.Service.EnterpriseMeta,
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
