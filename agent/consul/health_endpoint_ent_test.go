//go:build consulent

package consul

import (
	"github.com/hashicorp/consul/proto/private/pbnamespace"
	uuid2 "github.com/hashicorp/go-uuid"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	msgpackrpc "github.com/hashicorp/consul-net-rpc/net-rpc-msgpackrpc"
	"github.com/hashicorp/consul-net-rpc/net/rpc"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/testrpc"
	"github.com/hashicorp/consul/types"
)

// healthChecksInState is a helper function to invoke the Health.ChecksInState RPC
func healthChecksInState(codec rpc.ClientCodec, secret, datacenter, state string, modify func(*structs.ChecksInStateRequest)) (*structs.IndexedHealthChecks, error) {
	req := structs.ChecksInStateRequest{
		Datacenter:   "dc1",
		State:        state,
		QueryOptions: structs.QueryOptions{Token: secret},
	}

	if modify != nil {
		modify(&req)
	}

	var out structs.IndexedHealthChecks
	if err := msgpackrpc.CallWithCodec(codec, "Health.ChecksInState", &req, &out); err != nil {
		return nil, err
	}

	return &out, nil
}

// healthNodeChecks is a helper function to invoke the Health.NodeChecks RPC
func healthNodeChecks(codec rpc.ClientCodec, secret, datacenter, node string, modify func(*structs.NodeSpecificRequest)) (*structs.IndexedHealthChecks, error) {
	req := structs.NodeSpecificRequest{
		Datacenter:   "dc1",
		Node:         node,
		QueryOptions: structs.QueryOptions{Token: secret},
	}

	if modify != nil {
		modify(&req)
	}

	var out structs.IndexedHealthChecks
	if err := msgpackrpc.CallWithCodec(codec, "Health.NodeChecks", &req, &out); err != nil {
		return nil, err
	}

	return &out, nil
}

// healthServiceChecks is a helper function to invoke the Health.ServiceChecks RPC
func healthServiceChecks(codec rpc.ClientCodec, secret, datacenter, svc string, modify func(*structs.ServiceSpecificRequest)) (*structs.IndexedHealthChecks, error) {
	req := structs.ServiceSpecificRequest{
		Datacenter:   "dc1",
		ServiceName:  svc,
		QueryOptions: structs.QueryOptions{Token: secret},
	}

	if modify != nil {
		modify(&req)
	}

	var out structs.IndexedHealthChecks
	if err := msgpackrpc.CallWithCodec(codec, "Health.ServiceChecks", &req, &out); err != nil {
		return nil, err
	}

	return &out, nil
}

// healthServiceNodes is a helper function to invoke the Health.ServiceNodes RPC
func healthServiceNodes(codec rpc.ClientCodec, secret, datacenter, svc string, modify func(*structs.ServiceSpecificRequest)) (*structs.IndexedCheckServiceNodes, error) {
	req := structs.ServiceSpecificRequest{
		Datacenter:   datacenter,
		ServiceName:  svc,
		QueryOptions: structs.QueryOptions{Token: secret},
	}

	if modify != nil {
		modify(&req)
	}

	var out structs.IndexedCheckServiceNodes
	if err := msgpackrpc.CallWithCodec(codec, "Health.ServiceNodes", &req, &out); err != nil {
		return nil, err
	}

	return &out, nil
}

func TestHealth_Enterprise_InferNamespace(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	initialManagementToken := "4c24fa41-31e6-4088-b93e-4d4b0049e005"

	dir, srv := testServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
		c.ACLsEnabled = true
		c.ACLInitialManagementToken = initialManagementToken
		c.ACLResolverSettings.ACLDefaultPolicy = "deny"
	})

	defer os.RemoveAll(dir)
	defer srv.Shutdown()

	codec := rpcClient(t, srv)

	defer codec.Close()

	testrpc.WaitForLeader(t, srv.RPC, "dc1")
	waitForLeaderEstablishment(t, srv)

	_, err := upsertTestCustomizedNamespace(codec, initialManagementToken, "dc1", "foo", nil)
	require.NoError(t, err)

	fooToken, err := upsertTestToken(codec, initialManagementToken, "dc1", func(token *structs.ACLToken) {
		token.Namespace = "foo"
		token.Policies = []structs.ACLTokenPolicyLink{
			{Name: "namespace-management"},
		}
	})
	require.NoError(t, err)

	nodeName := uniqueNodeName(t.Name())
	nodeID := types.NodeID("9134c3bc-fffa-409a-a29f-09528ceb8220")

	// register a node with the initial managaement token
	nodeRegistration := structs.RegisterRequest{
		Datacenter:   "dc1",
		ID:           nodeID,
		Node:         nodeName,
		Address:      "127.0.0.1",
		WriteRequest: structs.WriteRequest{Token: initialManagementToken},
	}
	var out struct{}
	require.NoError(t, msgpackrpc.CallWithCodec(codec, "Catalog.Register", &nodeRegistration, &out))

	// all the ent meta in the service and check will be inferred here
	request := structs.RegisterRequest{
		Datacenter:     "dc1",
		ID:             nodeID,
		Node:           nodeName,
		Address:        "127.0.0.1",
		SkipNodeUpdate: true,
		Service: &structs.NodeService{
			Service: "db",
			Port:    8000,
		},
		Check: &structs.HealthCheck{
			Node:        nodeName,
			CheckID:     "db:ttl",
			Name:        "db:ttl",
			Status:      "passing",
			ServiceID:   "db",
			ServiceName: "db",
			Type:        "ttl",
		},
		WriteRequest: structs.WriteRequest{Token: fooToken.SecretID},
	}

	require.NoError(t, msgpackrpc.CallWithCodec(codec, "Catalog.Register", &request, &out))

	t.Run("ChecksInState", func(t *testing.T) {
		request := structs.ChecksInStateRequest{
			Datacenter:   "dc1",
			State:        "any",
			QueryOptions: structs.QueryOptions{Token: fooToken.SecretID},
		}

		var out structs.IndexedHealthChecks
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Health.ChecksInState", &request, &out))
		require.Len(t, out.HealthChecks, 1, "HealthChecks: %+v", out.HealthChecks)
		require.Equal(t, "db:ttl", out.HealthChecks[0].Name)
		require.Equal(t, "foo", out.HealthChecks[0].EnterpriseMeta.Namespace)
	})

	t.Run("NodeChecks", func(t *testing.T) {
		request := structs.NodeSpecificRequest{
			Datacenter:   "dc1",
			QueryOptions: structs.QueryOptions{Token: fooToken.SecretID},
			Node:         nodeName,
		}

		var out structs.IndexedHealthChecks
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Health.NodeChecks", &request, &out))
		require.Len(t, out.HealthChecks, 1, "HealthChecks: %+v", out.HealthChecks)
		require.Equal(t, "db:ttl", out.HealthChecks[0].Name)
		require.Equal(t, "foo", out.HealthChecks[0].EnterpriseMeta.Namespace)
	})

	t.Run("ServiceChecks", func(t *testing.T) {
		request := structs.ServiceSpecificRequest{
			Datacenter:   "dc1",
			QueryOptions: structs.QueryOptions{Token: fooToken.SecretID},
			ServiceName:  "db",
		}

		var out structs.IndexedHealthChecks
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Health.ServiceChecks", &request, &out))
		require.Len(t, out.HealthChecks, 1, "HealthChecks: %+v", out.HealthChecks)
		require.Equal(t, "db:ttl", out.HealthChecks[0].Name)
		require.Equal(t, "foo", out.HealthChecks[0].EnterpriseMeta.Namespace)
	})

	t.Run("ServiceNodes", func(t *testing.T) {
		request := structs.ServiceSpecificRequest{
			Datacenter:   "dc1",
			QueryOptions: structs.QueryOptions{Token: fooToken.SecretID},
			ServiceName:  "db",
		}

		var out structs.IndexedCheckServiceNodes
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Health.ServiceNodes", &request, &out))
		require.Len(t, out.Nodes, 1)
		require.Equal(t, "db", out.Nodes[0].Service.Service)
		require.Equal(t, "foo", out.Nodes[0].Service.Namespace)
	})
}

func TestHealth_Enterprise_ACLs(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	_, srv, codec := testACLServerWithConfig(t, nil, false)
	waitForLeaderEstablishment(t, srv)

	setupEnterpriseCatalogData(t, codec, TestDefaultInitialManagementToken, "dc1", "default")

	// create a bunch of tokens needed by the various test cases
	fooToken, err := upsertTestToken(codec, TestDefaultInitialManagementToken, "dc1", func(token *structs.ACLToken) {
		token.Namespace = "foo"
		token.Policies = []structs.ACLTokenPolicyLink{
			{Name: "namespace-management"},
		}
	})
	require.NoError(t, err)

	barToken, err := upsertTestToken(codec, TestDefaultInitialManagementToken, "dc1", func(token *structs.ACLToken) {
		token.Namespace = "bar"
		token.Policies = []structs.ACLTokenPolicyLink{
			{Name: "namespace-management"},
		}
	})
	require.NoError(t, err)

	// this policy grants service:write on foo/api-sidecar-proxy but explicitly does not grant any read or write on foo/api
	// therefore usage of this policy SHOULD NOT be sufficient list the connect nodes for a service even though it grants
	// service:write on the proxy service itself.
	limitedPolicy, err := upsertTestCustomizedPolicy(codec, TestDefaultInitialManagementToken, "dc1", func(policy *structs.ACLPolicy) {
		policy.Namespace = "foo"
		policy.Rules = `service "api-sidecar-proxy" { policy = "read" }`
	})
	require.NoError(t, err)
	limitedToken, err := upsertTestToken(codec, TestDefaultInitialManagementToken, "dc1", func(token *structs.ACLToken) {
		token.Namespace = "foo"
		token.Policies = []structs.ACLTokenPolicyLink{
			{ID: limitedPolicy.ID},
		}
	})
	require.NoError(t, err)

	// -------------------------------------------------------------------------------
	// Health.ChecksInState ACL Checks
	// -------------------------------------------------------------------------------

	t.Run("checks-in-state-denied", func(t *testing.T) {
		checks, err := healthChecksInState(codec, fooToken.SecretID, "dc1", "any", func(req *structs.ChecksInStateRequest) {
			req.EnterpriseMeta.Namespace = "bar"
		})
		// this rpc endpoint filters instead of throwing a permission denied error
		require.NoError(t, err)
		// the outer struct should be valid
		require.NotNil(t, checks)
		// No health checks should be returned due to permission issues
		require.Empty(t, checks.HealthChecks)
	})

	t.Run("checks-in-state-allowed", func(t *testing.T) {
		checks, err := healthChecksInState(codec, barToken.SecretID, "dc1", "any", func(req *structs.ChecksInStateRequest) {
			req.EnterpriseMeta.Namespace = "bar"
		})
		require.NoError(t, err)
		require.NotNil(t, checks)
		// There should just be the bar/web-chk check found
		require.Len(t, checks.HealthChecks, 1)
		require.Equal(t, types.CheckID("web-chk"), checks.HealthChecks[0].CheckID)
		require.Equal(t, "bar", checks.HealthChecks[0].EnterpriseMeta.Namespace)
	})

	t.Run("checks-in-state-wildcard-allowed", func(t *testing.T) {
		checks, err := healthChecksInState(codec, TestDefaultInitialManagementToken, "dc1", "any", func(req *structs.ChecksInStateRequest) {
			req.EnterpriseMeta.Namespace = "*"
		})
		require.NoError(t, err)
		require.NotNil(t, checks)
		// foo/web-chk bar/web-chk foo/api-chk foo/api-proxy-chk
		// serf test agent node check
		// default/test-node-chk
		require.Len(t, checks.HealthChecks, 6)
	})

	t.Run("checks-in-state-wildcard-filtered", func(t *testing.T) {
		checks, err := healthChecksInState(codec, fooToken.SecretID, "dc1", "any", func(req *structs.ChecksInStateRequest) {
			req.EnterpriseMeta.Namespace = "*"
		})
		require.NoError(t, err)
		require.NotNil(t, checks)
		// foo/web-chk, foo/api-chk, foo/api-proxy-chk
		require.Len(t, checks.HealthChecks, 3)
	})

	// -------------------------------------------------------------------------------
	// Health.NodeChecks ACL Checks
	// -------------------------------------------------------------------------------

	t.Run("node-checks-denied", func(t *testing.T) {
		checks, err := healthNodeChecks(codec, fooToken.SecretID, "dc1", "test-node", func(req *structs.NodeSpecificRequest) {
			req.EnterpriseMeta.Namespace = "bar"
		})
		// this rpc endpoint filters instead of throwing a permission denied error
		require.NoError(t, err)
		// the outer struct should be valid
		require.NotNil(t, checks)
		// No health checks should be returned due to permission issues
		require.Empty(t, checks.HealthChecks)
	})

	t.Run("node-checks-allowed", func(t *testing.T) {
		checks, err := healthNodeChecks(codec, barToken.SecretID, "dc1", "test-node", func(req *structs.NodeSpecificRequest) {
			req.EnterpriseMeta.Namespace = "bar"
		})
		require.NoError(t, err)
		require.NotNil(t, checks)
		// There should just be the bar/web-chk check found
		require.Len(t, checks.HealthChecks, 1)
		require.Equal(t, types.CheckID("web-chk"), checks.HealthChecks[0].CheckID)
		require.Equal(t, "bar", checks.HealthChecks[0].EnterpriseMeta.Namespace)
	})

	t.Run("node-checks-wildcard-allowed", func(t *testing.T) {
		checks, err := healthNodeChecks(codec, TestDefaultInitialManagementToken, "dc1", "test-node", func(req *structs.NodeSpecificRequest) {
			req.EnterpriseMeta.Namespace = "*"
		})
		require.NoError(t, err)
		require.NotNil(t, checks)
		// foo/web-chk bar/web-chk foo/api-chk foo/api-proxy-chk
		// default/test-node-chk
		require.Len(t, checks.HealthChecks, 5)
	})

	t.Run("node-checks-wildcard-filtered", func(t *testing.T) {
		checks, err := healthNodeChecks(codec, fooToken.SecretID, "dc1", "test-node", func(req *structs.NodeSpecificRequest) {
			req.EnterpriseMeta.Namespace = "*"
		})
		require.NoError(t, err)
		require.NotNil(t, checks)
		// foo/web-chk, foo/api-chk, foo/api-proxy-chk
		require.Len(t, checks.HealthChecks, 3)
	})

	// -------------------------------------------------------------------------------
	// Health.ServiceChecks ACL Checks
	// -------------------------------------------------------------------------------

	t.Run("service-checks-denied", func(t *testing.T) {
		checks, err := healthServiceChecks(codec, fooToken.SecretID, "dc1", "web", func(req *structs.ServiceSpecificRequest) {
			req.EnterpriseMeta.Namespace = "bar"
		})
		// this rpc endpoint filters instead of throwing a permission denied error
		require.NoError(t, err)
		// the outer struct should be valid
		require.NotNil(t, checks)
		// No health checks should be returned due to permission issues
		require.Empty(t, checks.HealthChecks)
	})

	t.Run("service-checks-allowed", func(t *testing.T) {
		checks, err := healthServiceChecks(codec, barToken.SecretID, "dc1", "web", func(req *structs.ServiceSpecificRequest) {
			req.EnterpriseMeta.Namespace = "bar"
		})
		require.NoError(t, err)
		require.NotNil(t, checks)
		// There should just be the bar/web-chk check found
		require.Len(t, checks.HealthChecks, 1)
		require.Equal(t, types.CheckID("web-chk"), checks.HealthChecks[0].CheckID)
		require.Equal(t, "bar", checks.HealthChecks[0].EnterpriseMeta.Namespace)
	})

	// -------------------------------------------------------------------------------
	// Health.ServiceNodes ACL Checks
	// -------------------------------------------------------------------------------

	t.Run("service-nodes-denied", func(t *testing.T) {
		serviceNodes, err := healthServiceNodes(codec, barToken.SecretID, "dc1", "web", func(req *structs.ServiceSpecificRequest) {
			req.EnterpriseMeta.Namespace = "foo"
		})
		// this RPC endpoint doesn't pre-check ACLs (in general) but instead filters the result set
		require.NoError(t, err)
		// even when the internal list of nodes is empty the outer indexing information should be not nil)
		require.NotNil(t, serviceNodes)
		// the internal list of services nodes should be empty
		require.Empty(t, serviceNodes.Nodes)
	})

	t.Run("service-nodes-allowed", func(t *testing.T) {
		serviceNodes, err := healthServiceNodes(codec, barToken.SecretID, "dc1", "web", func(req *structs.ServiceSpecificRequest) {
			req.EnterpriseMeta.Namespace = "bar"
		})
		require.NoError(t, err)
		require.NotNil(t, serviceNodes)
		require.Len(t, serviceNodes.Nodes, 1)
		require.NotNil(t, serviceNodes.Nodes[0].Service)
		expected := structs.NewServiceID("web", &acl.EnterpriseMeta{Namespace: "bar"})
		require.Equal(t, expected, serviceNodes.Nodes[0].Service.CompoundServiceID())
	})

	t.Run("connect-service-nodes-denied", func(t *testing.T) {
		// when listing Connect capable service nodes we do pre-check for service:read on the destination service prior to filtering
		// the final service node list. This test ensures that even when we would have permissions on the proxy service, if we don't
		// have permissions on the main service, then we still get an empty response.
		serviceNodes, err := healthServiceNodes(codec, limitedToken.SecretID, "dc1", "api", func(req *structs.ServiceSpecificRequest) {
			req.EnterpriseMeta.Namespace = "foo"
			req.Connect = true
		})
		// this RPC endpoint doesn't pre-check ACLs (in general) but instead filters the result set
		require.ErrorContains(t, err, "Permission denied")
		// even when the internal list of nodes is empty the outer indexing information should be not nil)
		require.Nil(t, serviceNodes)
	})

	t.Run("connect-service-nodes-allowed", func(t *testing.T) {
		serviceNodes, err := healthServiceNodes(codec, fooToken.SecretID, "dc1", "api", func(req *structs.ServiceSpecificRequest) {
			req.EnterpriseMeta.Namespace = "foo"
			req.Connect = true
		})
		require.NoError(t, err)
		require.NotNil(t, serviceNodes)
		require.Len(t, serviceNodes.Nodes, 1)
		require.NotNil(t, serviceNodes.Nodes[0].Service)
		expected := structs.NewServiceID("api-sidecar-proxy", &acl.EnterpriseMeta{Namespace: "foo"})
		require.Equal(t, expected, serviceNodes.Nodes[0].Service.CompoundServiceID())
	})
}

// TestHealth_ServiceNodes_BlockingQuery_SamenessGroupParam tests the blocking query behavior of the Health.ServiceNodes RPC
// when the SamenessGroup parameter is provided. The test cases cover the following scenarios:
// 1. The blocking query result returns the service from the first failover partition when the primary partition service is unhealthy.
// 2. The blocking query result returns the service when the sameness group is modified to have a different member order.
func TestHealth_ServiceNodes_BlockingQuery_SamenessGroupParam(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	const (
		namespaceOne   = "namespace-1"
		partitionOne   = "partition-1"
		partitionTwo   = "partition-2"
		partitionThree = "partition-3"
		dcOne          = "dc1"
		nodeOne        = "node1"
		nodeTwo        = "node2"
		nodeThree      = "node3"
		address        = "127.0.0.1"
		samenessGroup  = "sameness-group-1"
		serviceName    = "sameness-group-1-service"
		checkName      = "sameness-group-1-service-check"
		passing        = "passing"
		critical       = "critical"
	)

	t.Parallel()
	registerService := func(t *testing.T, codec rpc.ClientCodec, registerID, node, partition, serviceID, checkID, checkStatus, address string) {
		arg := structs.RegisterRequest{
			Datacenter: dcOne,
			ID:         types.NodeID(registerID),
			Node:       node,
			Address:    address,
			Service: &structs.NodeService{
				ID:      serviceID,
				Service: serviceName,
			},
			EnterpriseMeta: acl.EnterpriseMeta{
				Namespace: namespaceOne,
				Partition: partition,
			},
			Check: &structs.HealthCheck{
				Node:        node,
				CheckID:     types.CheckID(checkID),
				Name:        checkName,
				ServiceName: serviceName,
				ServiceID:   serviceID,
				Status:      checkStatus,
				Type:        "ttl",
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: namespaceOne,
					Partition: partition,
				},
			},
		}
		var out struct{}
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Catalog.Register", &arg, &out))
	}
	deregisterService := func(t *testing.T, codec rpc.ClientCodec, node, partition, serviceID string) {
		arg := structs.DeregisterRequest{
			Datacenter: dcOne,
			Node:       node,
			ServiceID:  serviceID,
			EnterpriseMeta: acl.EnterpriseMeta{
				Namespace: namespaceOne,
				Partition: partition,
			},
			CheckID: checkName,
		}
		var out struct{}
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Catalog.Deregister", &arg, &out))
	}

	testCases := []struct {
		name                            string
		preProcessing                   func(t *testing.T, codec rpc.ClientCodec, req *structs.ServiceSpecificRequest)
		modificationDuringBlockingQuery func(t *testing.T, codec rpc.ClientCodec, req *structs.ServiceSpecificRequest)
		expectedNodes                   []string
		expectedPartition               string
		expectedErrorOnInitialRead      error
		expectedErrorDuringBlocking     error
	}{
		{
			name: "blocking query result will return two service instances when an additional instance is registered in the sameness group member",
			modificationDuringBlockingQuery: func(t *testing.T, codec rpc.ClientCodec, req *structs.ServiceSpecificRequest) {
				uuid, _ := uuid2.GenerateUUID()
				// register another instance on node 3.
				registerService(t, codec, uuid, nodeThree, partitionOne, "service-id", checkName+"-2", passing, "127.0.0.2")
			},
			expectedNodes:     []string{nodeOne, nodeThree},
			expectedPartition: partitionOne,
		},
		{
			name: "blocking query result will return service first failover partition when primary partition service is unhealthy",
			modificationDuringBlockingQuery: func(t *testing.T, codec rpc.ClientCodec, req *structs.ServiceSpecificRequest) {
				uuid, _ := uuid2.GenerateUUID()
				registerService(t, codec, uuid, nodeOne, partitionOne, serviceName, checkName, critical, address)
			},
			expectedNodes:     []string{nodeTwo},
			expectedPartition: partitionTwo,
		},
		{
			name: "blocking query result will return service first failover parition when when primary partition service is deregistered",
			modificationDuringBlockingQuery: func(t *testing.T, codec rpc.ClientCodec, req *structs.ServiceSpecificRequest) {
				deregisterService(t, codec, nodeOne, partitionOne, serviceName)
			},
			expectedNodes:     []string{nodeTwo},
			expectedPartition: partitionTwo,
		},
		{
			name: "blocking query result will return service when sameness group is modified to have a different member order",
			modificationDuringBlockingQuery: func(t *testing.T, codec rpc.ClientCodec, req *structs.ServiceSpecificRequest) {
				require.NoError(t, upsertTestSamenessGroup(codec, samenessGroup, partitionOne, []structs.SamenessGroupMember{
					{Partition: partitionThree}, {Partition: partitionOne}, {Partition: partitionTwo},
				}, nil))
			},
			expectedNodes:     []string{nodeThree},
			expectedPartition: partitionThree,
		},
		{
			name: "blocking query result will return service when sameness group is modified to have a different member order",
			modificationDuringBlockingQuery: func(t *testing.T, codec rpc.ClientCodec, req *structs.ServiceSpecificRequest) {
				require.NoError(t, upsertTestSamenessGroup(codec, samenessGroup, partitionOne, []structs.SamenessGroupMember{
					{Partition: partitionThree}, {Partition: partitionOne}, {Partition: partitionTwo},
				}, nil))
			},
			expectedNodes:     []string{nodeThree},
			expectedPartition: partitionThree,
		},
		{
			name: "blocking query result will return error when sameness group is deleted while blocking",
			modificationDuringBlockingQuery: func(t *testing.T, codec rpc.ClientCodec, req *structs.ServiceSpecificRequest) {
				require.NoError(t, deleteTestSamenessGroup(codec, samenessGroup, partitionOne, []structs.SamenessGroupMember{
					{Partition: partitionThree}, {Partition: partitionOne}, {Partition: partitionTwo},
				}, nil))
			},
			expectedNodes:               []string{},
			expectedPartition:           "",
			expectedErrorDuringBlocking: structs.ErrSamenessGroupNotFound,
		},
		{
			name: "blocking query result will return error when sameness group does not exist",
			preProcessing: func(t *testing.T, codec rpc.ClientCodec, req *structs.ServiceSpecificRequest) {
				req.SamenessGroup = "i-do-not-exist"
			},
			expectedNodes:              []string{},
			expectedPartition:          "",
			expectedErrorOnInitialRead: structs.ErrSamenessGroupNotFound,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {

			registerCatalogData := func(t *testing.T, srv *Server, codec rpc.ClientCodec) {
				// register partitions
				require.NoError(t, upsertTestPartition(srv, "", partitionOne, nil))
				require.NoError(t, upsertTestPartition(srv, "", partitionTwo, nil))
				require.NoError(t, upsertTestPartition(srv, "", partitionThree, nil))

				// register namespaces in all partitions
				require.NoError(t, upsertTestNamespace(codec, testNamespaceRootToken, dcOne, namespaceOne, func(ns *pbnamespace.Namespace) {
					ns.Partition = partitionOne
				}))
				require.NoError(t, upsertTestNamespace(codec, testNamespaceRootToken, dcOne, namespaceOne, func(ns *pbnamespace.Namespace) {
					ns.Partition = partitionTwo
				}))
				require.NoError(t, upsertTestNamespace(codec, testNamespaceRootToken, dcOne, namespaceOne, func(ns *pbnamespace.Namespace) {
					ns.Partition = partitionThree
				}))

				require.NoError(t, upsertTestSamenessGroup(codec, samenessGroup, partitionOne, []structs.SamenessGroupMember{
					{Partition: partitionOne}, {Partition: partitionTwo},
				}, nil))

				uuid, _ := uuid2.GenerateUUID()
				registerService(t, codec, uuid, nodeOne, partitionOne, serviceName, checkName, passing, address)
				uuid, _ = uuid2.GenerateUUID()
				registerService(t, codec, uuid, nodeTwo, partitionTwo, serviceName, checkName, passing, address)
				uuid, _ = uuid2.GenerateUUID()
				registerService(t, codec, uuid, nodeThree, partitionThree, serviceName, checkName, passing, address)
			}

			_, srv := testServerWithConfig(t)
			codec := rpcClient(t, srv)
			defer srv.Shutdown()
			defer codec.Close()
			waitForLeaderEstablishment(t, srv)
			registerCatalogData(t, srv, codec)

			req := &structs.ServiceSpecificRequest{
				Datacenter:    dcOne,
				ServiceName:   serviceName,
				QueryOptions:  structs.QueryOptions{},
				SamenessGroup: samenessGroup,
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: namespaceOne,
					Partition: partitionOne,
				},
			}

			if tc.preProcessing != nil {
				tc.preProcessing(t, codec, req)
			}

			// read original
			var out structs.IndexedCheckServiceNodes
			err := msgpackrpc.CallWithCodec(codec, "Health.ServiceNodes", req, &out)
			if tc.expectedErrorOnInitialRead != nil {
				require.ErrorContains(t, err, tc.expectedErrorOnInitialRead.Error())
				return
			}
			require.NoError(t, err)

			require.Len(t, out.Nodes, 1)
			node := out.Nodes[0]
			require.Equal(t, nodeOne, node.Node.Node)
			require.Equal(t, serviceName, node.Service.Service)
			require.Equal(t, namespaceOne, node.Service.Namespace)
			require.Equal(t, partitionOne, node.Service.Partition)
			require.Equal(t, structs.QueryBackendBlocking, out.Backend)
			req.MinQueryIndex = out.Index

			errCh := channelCallRPC(srv, "Health.ServiceNodes", &req, &out, nil)

			time.Sleep(200 * time.Millisecond)

			if tc.modificationDuringBlockingQuery != nil {
				tc.modificationDuringBlockingQuery(t, codec, req)
			}

			if err, ok := <-errCh; err != nil {
				if tc.expectedErrorDuringBlocking != nil {
					require.ErrorContains(t, err, tc.expectedErrorDuringBlocking.Error())
					return
				}
				require.NoError(t, err)
				require.True(t, ok)
			}

			require.Equal(t, structs.QueryBackendBlocking, out.Backend)
			require.Len(t, out.Nodes, len(tc.expectedNodes))
			var nodeNames []string
			for _, node := range out.Nodes {
				nodeNames = append(nodeNames, node.Node.Node)
				require.Equal(t, serviceName, node.Service.Service)
				require.Equal(t, namespaceOne, node.Service.Namespace)
				require.Equal(t, tc.expectedPartition, node.Service.Partition)
				require.Equal(t, structs.QueryBackendBlocking, out.Backend)
			}
			require.Equal(t, tc.expectedNodes, nodeNames)
		})
	}
}

func upsertTestSamenessGroup(codec rpc.ClientCodec, name, partition string, members []structs.SamenessGroupMember,
	modify func(sg *structs.SamenessGroupConfigEntry)) error {
	arg := &structs.ConfigEntryRequest{
		Entry: &structs.SamenessGroupConfigEntry{
			Name:               name,
			EnterpriseMeta:     acl.NewEnterpriseMetaWithPartition(partition, acl.DefaultNamespaceName),
			Members:            members,
			DefaultForFailover: true,
		},
	}

	if modify != nil {
		modify(arg.Entry.(*structs.SamenessGroupConfigEntry))
	}

	var out bool
	return msgpackrpc.CallWithCodec(codec, "ConfigEntry.Apply", &arg, &out)
}

func deleteTestSamenessGroup(codec rpc.ClientCodec, name, partition string, members []structs.SamenessGroupMember,
	modify func(sg *structs.SamenessGroupConfigEntry)) error {
	arg := &structs.ConfigEntryRequest{
		Entry: &structs.SamenessGroupConfigEntry{
			Name:               name,
			EnterpriseMeta:     acl.NewEnterpriseMetaWithPartition(partition, acl.DefaultNamespaceName),
			Members:            members,
			DefaultForFailover: true,
		},
	}

	if modify != nil {
		modify(arg.Entry.(*structs.SamenessGroupConfigEntry))
	}

	var reply structs.ConfigEntryDeleteResponse
	return msgpackrpc.CallWithCodec(codec, "ConfigEntry.Delete", &arg, &reply)
}
