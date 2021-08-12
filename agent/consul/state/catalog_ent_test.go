// +build consulent

package state

import (
	"testing"

	"github.com/hashicorp/go-memdb"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/proto/pbnamespace"
	"github.com/hashicorp/consul/proto/pbpartition"
	"github.com/hashicorp/consul/types"
)

func testIndexerTableChecks() map[string]indexerTestCase {
	obj := &structs.HealthCheck{
		Node:           "NoDe",
		ServiceID:      "SeRvIcE",
		ServiceName:    "ServiceName",
		CheckID:        "CheckID",
		Status:         "PASSING",
		EnterpriseMeta: structs.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
	}

	return map[string]indexerTestCase{
		indexID: {
			read: indexValue{
				source: NodeCheckQuery{
					Node:           "NoDe",
					CheckID:        "CheckId",
					EnterpriseMeta: structs.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
				},
				expected: []byte("ap1\x00ns1\x00node\x00checkid\x00"),
			},
			write: indexValue{
				source:   obj,
				expected: []byte("ap1\x00ns1\x00node\x00checkid\x00"),
			},
			prefix: []indexValue{
				{
					source:   structs.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
					expected: []byte("ap1\x00ns1\x00"),
				},
				{
					source:   structs.EnterpriseMeta{Partition: "Ap1", Namespace: pbnamespace.WildcardName},
					expected: []byte("ap1\x00"),
				},
				{
					source: Query{
						Value:          "nOdE",
						EnterpriseMeta: structs.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
					},
					expected: []byte("ap1\x00ns1\x00node\x00"),
				},
			},
		},
		indexStatus: {
			read: indexValue{
				source: Query{
					Value:          "PASSING",
					EnterpriseMeta: structs.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
				},
				expected: []byte("ap1\x00ns1\x00passing\x00"),
			},
			writeMulti: indexValueMulti{
				source: obj,
				expected: [][]byte{
					[]byte("ap1\x00ns1\x00passing\x00"),
					[]byte("ap1\x00*\x00passing\x00"),
				},
			},
		},
		indexService: {
			read: indexValue{
				source: Query{
					Value:          "ServiceName",
					EnterpriseMeta: structs.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
				},
				expected: []byte("ap1\x00ns1\x00servicename\x00"),
			},
			write: indexValue{
				source:   obj,
				expected: []byte("ap1\x00ns1\x00servicename\x00"),
			},
		},
		indexNodeService: {
			read: indexValue{
				source: NodeServiceQuery{
					Node:           "NoDe",
					Service:        "SeRvIcE",
					EnterpriseMeta: structs.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
				},
				expected: []byte("ap1\x00ns1\x00node\x00service\x00"),
			},
			write: indexValue{
				source:   obj,
				expected: []byte("ap1\x00ns1\x00node\x00service\x00"),
			},
		},
		indexNode: {
			read: indexValue{
				source: Query{
					Value:          "NoDe",
					EnterpriseMeta: structs.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
				},
				expected: []byte("node\x00"),
			},
			write: indexValue{
				source:   obj,
				expected: []byte("node\x00"),
			},
		},
	}
}

func testIndexerTableMeshTopology() map[string]indexerTestCase {
	obj := upstreamDownstream{
		Upstream: structs.ServiceName{
			Name:           "UpStReAm",
			EnterpriseMeta: structs.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
		},
		Downstream: structs.ServiceName{
			Name:           "DownStream",
			EnterpriseMeta: structs.EnterpriseMeta{Partition: "Ap2", Namespace: "Ns2"},
		},
	}

	return map[string]indexerTestCase{
		indexID: {
			read: indexValue{
				source: []interface{}{
					structs.ServiceName{
						Name:           "UpStReAm",
						EnterpriseMeta: structs.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
					},
					structs.ServiceName{
						Name:           "DownStream",
						EnterpriseMeta: structs.EnterpriseMeta{Partition: "Ap2", Namespace: "Ns2"},
					},
				},
				expected: []byte("ap1/ns1/upstream\x00ap2/ns2/downstream\x00"),
			},
			write: indexValue{
				source:   obj,
				expected: []byte("ap1/ns1/upstream\x00ap2/ns2/downstream\x00"),
			},
		},
		indexUpstream: {
			read: indexValue{
				source: structs.ServiceName{
					Name:           "UpStReAm",
					EnterpriseMeta: structs.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
				},
				expected: []byte("ap1/ns1/upstream\x00"),
			},
			write: indexValue{
				source:   obj,
				expected: []byte("ap1/ns1/upstream\x00"),
			},
		},
		indexDownstream: {
			read: indexValue{
				source: structs.ServiceName{
					Name:           "DownStream",
					EnterpriseMeta: structs.EnterpriseMeta{Partition: "Ap2", Namespace: "Ns2"},
				},
				expected: []byte("ap2/ns2/downstream\x00"),
			},
			write: indexValue{
				source:   obj,
				expected: []byte("ap2/ns2/downstream\x00"),
			},
		},
	}
}

func testIndexerTableGatewayServices() map[string]indexerTestCase {
	obj := &structs.GatewayService{
		Gateway: structs.ServiceName{
			Name:           "GateWay",
			EnterpriseMeta: structs.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
		},
		Service: structs.ServiceName{
			Name:           "SerVice",
			EnterpriseMeta: structs.EnterpriseMeta{Partition: "Ap2", Namespace: "Ns2"},
		},
		Port: 50123,
	}
	encodedPort := string([]byte{0x96, 0x8f, 0x06, 0, 0, 0, 0, 0, 0, 0})
	return map[string]indexerTestCase{
		indexID: {
			read: indexValue{
				source: []interface{}{
					structs.ServiceName{
						Name:           "GateWay",
						EnterpriseMeta: structs.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
					},
					structs.ServiceName{
						Name:           "SerVice",
						EnterpriseMeta: structs.EnterpriseMeta{Partition: "Ap2", Namespace: "Ns2"},
					},
					50123,
				},
				expected: []byte("ap1/ns1/gateway\x00ap2/ns2/service\x00" + encodedPort),
			},
			write: indexValue{
				source:   obj,
				expected: []byte("ap1/ns1/gateway\x00ap2/ns2/service\x00" + encodedPort),
			},
		},
		indexGateway: {
			read: indexValue{
				source: structs.ServiceName{
					Name:           "GateWay",
					EnterpriseMeta: structs.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
				},
				expected: []byte("ap1/ns1/gateway\x00"),
			},
			write: indexValue{
				source:   obj,
				expected: []byte("ap1/ns1/gateway\x00"),
			},
		},
		indexService: {
			read: indexValue{
				source: structs.ServiceName{
					Name:           "SerVice",
					EnterpriseMeta: structs.EnterpriseMeta{Partition: "Ap2", Namespace: "Ns2"},
				},
				expected: []byte("ap2/ns2/service\x00"),
			},
			write: indexValue{
				source:   obj,
				expected: []byte("ap2/ns2/service\x00"),
			},
		},
	}
}

func testIndexerTableNodes() map[string]indexerTestCase {
	return map[string]indexerTestCase{
		indexID: {
			read: indexValue{
				source: Query{
					Value: "NoDeId",
				},
				expected: []byte("nodeid\x00"),
			},
			write: indexValue{
				source: &structs.Node{
					Node: "NoDeId",
				},
				expected: []byte("nodeid\x00"),
			},
		},
	}
}

func testIndexerTableServices() map[string]indexerTestCase {
	obj := &structs.ServiceNode{
		Node:           "NoDeId",
		ServiceID:      "SeRviCe",
		ServiceName:    "ServiceName",
		EnterpriseMeta: structs.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
	}

	return map[string]indexerTestCase{
		indexID: {
			read: indexValue{
				source: NodeServiceQuery{
					Node:           "NoDeId",
					Service:        "SeRvIcE",
					EnterpriseMeta: structs.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
				},
				expected: []byte("ap1\x00ns1\x00nodeid\x00service\x00"),
			},
			write: indexValue{
				source:   obj,
				expected: []byte("ap1\x00ns1\x00nodeid\x00service\x00"),
			},
			prefix: []indexValue{
				{
					source:   (*structs.EnterpriseMeta)(nil),
					expected: []byte("default\x00default\x00"),
				},
				{
					source:   structs.EnterpriseMeta{Partition: "Ap1", Namespace: pbnamespace.WildcardName},
					expected: []byte("ap1\x00"),
				},
				{
					source:   structs.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
					expected: []byte("ap1\x00ns1\x00"),
				},
				{
					source: Query{
						Value:          "NoDeId",
						EnterpriseMeta: structs.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
					},
					expected: []byte("ap1\x00ns1\x00nodeid\x00"),
				},
			},
		},
		indexNode: {
			read: indexValue{
				source: Query{
					Value:          "NoDeId",
					EnterpriseMeta: structs.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
				},
				expected: []byte("nodeid\x00"),
			},
			write: indexValue{
				source:   obj,
				expected: []byte("nodeid\x00"),
			},
		},
		indexService: {
			read: indexValue{
				source: Query{
					Value:          "ServiceName",
					EnterpriseMeta: structs.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
				},
				expected: []byte("ap1\x00ns1\x00servicename\x00"),
			},
			write: indexValue{
				source:   obj,
				expected: []byte("ap1\x00ns1\x00servicename\x00"),
			},
		},
		indexConnect: {
			read: indexValue{
				source: Query{
					Value:          "ConnectName",
					EnterpriseMeta: structs.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
				},
				expected: []byte("ap1\x00ns1\x00connectname\x00"),
			},
			write: indexValue{
				source: &structs.ServiceNode{
					ServiceName:    "ConnectName",
					ServiceConnect: structs.ServiceConnect{Native: true},
					EnterpriseMeta: structs.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
				},
				expected: []byte("ap1\x00ns1\x00connectname\x00"),
			},
			extra: []indexerTestCase{
				{
					write: indexValue{
						source: &structs.ServiceNode{
							ServiceName: "ServiceName",
							ServiceKind: structs.ServiceKindConnectProxy,
							ServiceProxy: structs.ConnectProxyConfig{
								DestinationServiceName: "ConnectName",
							},
							EnterpriseMeta: structs.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
						},
						expected: []byte("ap1\x00ns1\x00connectname\x00"),
					},
				},
				{
					write: indexValue{
						source: &structs.ServiceNode{
							ServiceName:    "ServiceName",
							EnterpriseMeta: structs.EnterpriseMeta{Namespace: "Ns1"},
						},
						expectedIndexMissing: true,
					},
				},
				{
					write: indexValue{
						source: &structs.ServiceNode{
							ServiceName:    "ServiceName",
							ServiceKind:    structs.ServiceKindTerminatingGateway,
							EnterpriseMeta: structs.EnterpriseMeta{Namespace: "Ns1"},
						},
						expectedIndexMissing: true,
					},
				},
			},
		},
		indexKind: {
			read: indexValue{
				source: Query{
					Value:          "connect-proxy",
					EnterpriseMeta: structs.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
				},
				expected: []byte("ap1\x00ns1\x00connect-proxy\x00"),
			},
			writeMulti: indexValueMulti{
				source: &structs.ServiceNode{
					ServiceKind:    structs.ServiceKindConnectProxy,
					EnterpriseMeta: structs.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
				},
				expected: [][]byte{
					[]byte("ap1\x00ns1\x00connect-proxy\x00"),
					[]byte("ap1\x00*\x00connect-proxy\x00"),
				},
			},
			extra: []indexerTestCase{
				{
					writeMulti: indexValueMulti{
						source: &structs.ServiceNode{
							ServiceName:    "ServiceName",
							ServiceKind:    structs.ServiceKindTypical,
							EnterpriseMeta: structs.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
						},
						expected: [][]byte{
							[]byte("ap1\x00ns1\x00\x00"),
							[]byte("ap1\x00*\x00\x00"),
						},
					},
				},
			},
		},
	}
}

func TestStateStore_Enterprise_Catalog_ValidateRegisterRequest(t *testing.T) {
	maybeSkipEntTest(t)

	t.Parallel()

	t.Run("service-invalid-namespace", func(t *testing.T) {
		t.Parallel()

		s := testStateStore(t)

		nodeID := makeRandomNodeID(t)
		req := &structs.RegisterRequest{
			ID:      nodeID,
			Node:    "node1",
			Address: "1.2.3.4",
			Service: &structs.NodeService{
				ID:             "redis1",
				Service:        "redis",
				Port:           8080,
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
			},
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "default"},
		}

		meta, err := s.ValidateRegisterRequest(req)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Namespace \"foo\" does not exist")
		require.Nil(t, meta)
	})

	t.Run("service-ns-precedence", func(t *testing.T) {
		t.Parallel()

		s := testStateStore(t)
		require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo"}, true))

		nodeID := makeRandomNodeID(t)
		req := &structs.RegisterRequest{
			ID:      nodeID,
			Node:    "node1",
			Address: "1.2.3.4",
			Service: &structs.NodeService{
				ID:             "redis1",
				Service:        "redis",
				Port:           8080,
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
			},
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "default"},
		}

		meta, err := s.ValidateRegisterRequest(req)
		require.NoError(t, err)
		require.NotNil(t, meta)
		require.Equal(t, "foo", meta.Namespace)
	})

	t.Run("service-ns-defaulted", func(t *testing.T) {
		t.Parallel()

		s := testStateStore(t)
		require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo"}, true))

		nodeID := makeRandomNodeID(t)
		req := &structs.RegisterRequest{
			ID:      nodeID,
			Node:    "node1",
			Address: "1.2.3.4",
			Service: &structs.NodeService{
				ID:      "redis1",
				Service: "redis",
				Port:    8080,
			},
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
		}

		meta, err := s.ValidateRegisterRequest(req)
		require.NoError(t, err)
		require.NotNil(t, meta)
		require.Equal(t, "foo", meta.Namespace)
	})

	t.Run("node-check-invalid-namespace", func(t *testing.T) {
		t.Parallel()

		s := testStateStore(t)
		require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo"}, true))

		nodeID := makeRandomNodeID(t)
		req := &structs.RegisterRequest{
			ID:      nodeID,
			Node:    "node1",
			Address: "1.2.3.4",
			Check: &structs.HealthCheck{
				Node:           "node1",
				CheckID:        "check1",
				Name:           "check1",
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
			},
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "default"},
		}

		meta, err := s.ValidateRegisterRequest(req)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Node level checks cannot exist outside of the default namespace")
		require.Nil(t, meta)
	})

	t.Run("node-check-ns-non-default", func(t *testing.T) {
		t.Parallel()

		s := testStateStore(t)
		require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo"}, true))

		nodeID := makeRandomNodeID(t)
		req := &structs.RegisterRequest{
			ID:      nodeID,
			Node:    "node1",
			Address: "1.2.3.4",
			Check: &structs.HealthCheck{
				Node:    "node1",
				CheckID: "check1",
				Name:    "check1",
			},
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
		}

		// checking for an error here, if the defaulting doesn't happen then no error will occur as the default
		// ns will be assumed
		meta, err := s.ValidateRegisterRequest(req)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Node level checks cannot exist outside of the default namespace")
		require.Nil(t, meta)
	})

	t.Run("service-check-invalid-namespace", func(t *testing.T) {
		t.Parallel()

		s := testStateStore(t)

		nodeID := makeRandomNodeID(t)
		req := &structs.RegisterRequest{
			ID:      nodeID,
			Node:    "node1",
			Address: "1.2.3.4",
			Check: &structs.HealthCheck{
				Node:           "node1",
				CheckID:        "check1",
				Name:           "check1",
				ServiceID:      "web",
				ServiceName:    "web",
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
			},
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "default"},
		}

		meta, err := s.ValidateRegisterRequest(req)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Namespace \"foo\" does not exist")
		require.Nil(t, meta)
	})

	t.Run("service-check-ns-precedence", func(t *testing.T) {
		t.Parallel()

		s := testStateStore(t)
		require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo"}, true))

		nodeID := makeRandomNodeID(t)
		req := &structs.RegisterRequest{
			ID:      nodeID,
			Node:    "node1",
			Address: "1.2.3.4",
			Check: &structs.HealthCheck{
				Node:           "node1",
				CheckID:        "check1",
				Name:           "check1",
				ServiceID:      "web",
				ServiceName:    "web",
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
			},
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "default"},
		}

		meta, err := s.ValidateRegisterRequest(req)
		require.NoError(t, err)
		require.NotNil(t, meta)
		require.Equal(t, "foo", meta.Namespace)
	})

	t.Run("service-check-ns-defaulted", func(t *testing.T) {
		t.Parallel()

		s := testStateStore(t)
		require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo"}, true))

		nodeID := makeRandomNodeID(t)
		req := &structs.RegisterRequest{
			ID:      nodeID,
			Node:    "node1",
			Address: "1.2.3.4",
			Check: &structs.HealthCheck{
				Node:        "node1",
				CheckID:     "check1",
				Name:        "check1",
				ServiceID:   "web",
				ServiceName: "web",
			},
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
		}

		meta, err := s.ValidateRegisterRequest(req)
		require.NoError(t, err)
		require.NotNil(t, meta)
		require.Equal(t, "foo", meta.Namespace)
	})

	t.Run("service-checks-invalid-namespace", func(t *testing.T) {
		t.Parallel()

		s := testStateStore(t)

		nodeID := makeRandomNodeID(t)
		req := &structs.RegisterRequest{
			ID:      nodeID,
			Node:    "node1",
			Address: "1.2.3.4",
			Checks: structs.HealthChecks{&structs.HealthCheck{
				Node:           "node1",
				CheckID:        "check1",
				Name:           "check1",
				ServiceID:      "web",
				ServiceName:    "web",
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
			}},
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "default"},
		}

		meta, err := s.ValidateRegisterRequest(req)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Namespace \"foo\" does not exist")
		require.Nil(t, meta)
	})

	t.Run("service-checks-ns-precedence", func(t *testing.T) {
		t.Parallel()

		s := testStateStore(t)
		require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo"}, true))

		nodeID := makeRandomNodeID(t)
		req := &structs.RegisterRequest{
			ID:      nodeID,
			Node:    "node1",
			Address: "1.2.3.4",
			Checks: structs.HealthChecks{&structs.HealthCheck{
				Node:           "node1",
				CheckID:        "check1",
				Name:           "check1",
				ServiceID:      "web",
				ServiceName:    "web",
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
			}},
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "default"},
		}

		meta, err := s.ValidateRegisterRequest(req)
		require.NoError(t, err)
		require.NotNil(t, meta)
		require.Equal(t, "foo", meta.Namespace)
	})

	t.Run("service-checks-ns-defaulted", func(t *testing.T) {
		t.Parallel()

		s := testStateStore(t)
		require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo"}, true))

		nodeID := makeRandomNodeID(t)
		req := &structs.RegisterRequest{
			ID:      nodeID,
			Node:    "node1",
			Address: "1.2.3.4",
			Checks: structs.HealthChecks{&structs.HealthCheck{
				Node:        "node1",
				CheckID:     "check1",
				Name:        "check1",
				ServiceID:   "web",
				ServiceName: "web",
			}},
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
		}

		meta, err := s.ValidateRegisterRequest(req)
		require.NoError(t, err)
		require.NotNil(t, meta)
		require.Equal(t, "foo", meta.Namespace)
	})

	t.Run("multi-ns", func(t *testing.T) {
		t.Parallel()

		s := testStateStore(t)
		require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo"}, true))
		require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "bar"}, true))

		nodeID := makeRandomNodeID(t)
		req := &structs.RegisterRequest{
			ID:      nodeID,
			Node:    "node1",
			Address: "1.2.3.4",
			Service: &structs.NodeService{
				ID:             "redis1",
				Service:        "redis",
				Port:           8080,
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "bar"},
			},
			Checks: structs.HealthChecks{&structs.HealthCheck{
				Node:           "node1",
				CheckID:        "check1",
				Name:           "check1",
				ServiceID:      "web",
				ServiceName:    "web",
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
			}},
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
		}

		meta, err := s.ValidateRegisterRequest(req)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Cannot register services and checks for multiple namespaces in one registration request")
		require.Nil(t, meta)
	})

	t.Run("node-register-default", func(t *testing.T) {
		s := testStateStore(t)
		require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo"}, true))

		nodeID := makeRandomNodeID(t)
		req := &structs.RegisterRequest{
			ID:             nodeID,
			Node:           "node1",
			Address:        "1.2.3.4",
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
		}

		meta, err := s.ValidateRegisterRequest(req)
		require.NoError(t, err)
		require.Equal(t, structs.DefaultEnterpriseMetaInDefaultPartition(), meta)
	})

}

func TestStateStore_Enterprise_Catalog_EnsureRegistration(t *testing.T) {
	maybeSkipEntTest(t)
	t.Parallel()

	// Testing Strategy:
	//
	// Much of what happens during EnsureRegistration is shared with OSS code and thus the main tests
	// exist elsewhere. The tests in this function are specifically meant to test the enteprise
	// functionality ONLY.

	// Checking for the validity of a namespace is done with a call to validateRegisterRequestTxn.
	// The other conditions enforced in that function will not have specific tests here but
	// instead will be tested in another top level test. This test ensures that the other
	// is being called.
	t.Run("service-invalid-namespace", func(t *testing.T) {
		t.Parallel()

		s := testStateStore(t)

		nodeID := makeRandomNodeID(t)
		req := &structs.RegisterRequest{
			ID:      nodeID,
			Node:    "node1",
			Address: "1.2.3.4",
			Service: &structs.NodeService{
				ID:             "redis1",
				Service:        "redis",
				Port:           8080,
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
			},
		}

		err := s.EnsureRegistration(9, req)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Namespace \"foo\" does not exist")
	})

	t.Run("service-overwrite", func(t *testing.T) {
		t.Parallel()

		s := testStateStore(t)
		require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo"}, true))

		nodeID := makeRandomNodeID(t)
		req := func() *structs.RegisterRequest {
			return &structs.RegisterRequest{
				ID:      nodeID,
				Node:    "node1",
				Address: "1.2.3.4",
				Service: &structs.NodeService{
					ID:             "redis1",
					Service:        "redis",
					Port:           8080,
					EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
				},
			}
		}

		require.NoError(t, s.EnsureRegistration(9, req()))

		// make sure we have it in the store
		validateService := func(t *testing.T) {
			t.Helper()
			idx, ns, err := s.NodeService("node1", "redis1", &structs.EnterpriseMeta{Namespace: "foo"})
			require.NoError(t, err)
			require.NotNil(t, ns)
			require.Equal(t, "foo", ns.Namespace)
			require.Equal(t, "redis", ns.Service)
			require.Equal(t, uint64(9), idx)
		}
		validateService(t)

		// register it again - no error
		require.NoError(t, s.EnsureRegistration(15, req()))

		// ensures the indexing has remained constant and therefore no insertion was done.
		// this means that looking up by
		validateService(t)
	})

	t.Run("service-indexing", func(t *testing.T) {
		t.Parallel()

		s := testStateStore(t)
		require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo"}, true))

		nodeID := makeRandomNodeID(t)
		req := &structs.RegisterRequest{
			ID:      nodeID,
			Node:    "node1",
			Address: "1.2.3.4",
			Service: &structs.NodeService{
				ID:             "redis1",
				Service:        "redis",
				Port:           8080,
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
			},
		}

		require.NoError(t, s.EnsureRegistration(9, req))

		// make sure we have it in the store
		idx, ns, err := s.NodeService("node1", "redis1", &structs.EnterpriseMeta{Namespace: "foo"})
		require.NoError(t, err)
		require.NotNil(t, ns)
		require.Equal(t, "foo", ns.Namespace)
		require.Equal(t, "redis", ns.Service)
		require.Equal(t, uint64(9), idx)

		tx := s.db.Txn(false)
		defer tx.Abort()

		// all of these indexes should have been set
		for _, index := range []string{"service_kind.typical", "namespace.foo:service_kind.typical", "services", "namespace.foo:services", "namespace.foo:service.redis"} {
			require.Equal(t, uint64(9), maxIndexTxn(tx, index), "index entry for %s has wrong value", index)
		}
	})

	t.Run("serivce-allow-dup-name", func(t *testing.T) {
		t.Parallel()

		s := testStateStore(t)
		require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo"}, true))
		require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "bar"}, true))

		nodeID := makeRandomNodeID(t)
		req := &structs.RegisterRequest{
			ID:      nodeID,
			Node:    "node1",
			Address: "1.2.3.4",
			Service: &structs.NodeService{
				ID:             "redis1",
				Service:        "redis",
				Port:           8080,
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
			},
		}

		require.NoError(t, s.EnsureRegistration(9, req))

		req2 := &structs.RegisterRequest{
			ID:      nodeID,
			Node:    "node1",
			Address: "1.2.3.4",
			Service: &structs.NodeService{
				ID:             "redis1",
				Service:        "redis",
				Port:           8081,
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "bar"},
			},
		}

		require.NoError(t, s.EnsureRegistration(10, req2))

		// make sure we have it in the store
		idx, ns, err := s.NodeService("node1", "redis1", &structs.EnterpriseMeta{Namespace: "foo"})
		require.NoError(t, err)
		require.NotNil(t, ns)
		require.Equal(t, 8080, ns.Port)
		require.Equal(t, "foo", ns.Namespace)
		require.Equal(t, "redis", ns.Service)
		require.Equal(t, uint64(9), idx)

		idx, ns, err = s.NodeService("node1", "redis1", &structs.EnterpriseMeta{Namespace: "bar"})
		require.NoError(t, err)
		require.NotNil(t, ns)
		require.Equal(t, 8081, ns.Port)
		require.Equal(t, "bar", ns.Namespace)
		require.Equal(t, "redis", ns.Service)
		require.Equal(t, uint64(10), idx)
	})

	t.Run("check-register-missing-svc", func(t *testing.T) {
		t.Parallel()

		s := testStateStore(t)
		require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo"}, true))
		require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "bar"}, true))

		nodeID := makeRandomNodeID(t)
		svcReq := &structs.RegisterRequest{
			ID:      nodeID,
			Node:    "node1",
			Address: "1.2.3.4",
			Service: &structs.NodeService{
				ID:             "web",
				Service:        "web",
				Port:           8080,
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
			},
		}

		require.NoError(t, s.EnsureRegistration(9, svcReq))

		req := &structs.RegisterRequest{
			ID:      nodeID,
			Node:    "node1",
			Address: "1.2.3.4",
			Check: &structs.HealthCheck{
				Node:           "node1",
				CheckID:        "check",
				ServiceID:      "web",
				ServiceName:    "web",
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "bar"},
			},
		}

		// check is being registered in namespace bar but the service was registered in foo
		err := s.EnsureRegistration(10, req)
		require.Error(t, err)
		require.Contains(t, err.Error(), ErrMissingService.Error())
	})

	t.Run("check-register-update-svc-indexing", func(t *testing.T) {
		t.Parallel()

		s := testStateStore(t)
		require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo"}, true))
		require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "bar"}, true))

		nodeID := makeRandomNodeID(t)
		svcReq := &structs.RegisterRequest{
			ID:      nodeID,
			Node:    "node1",
			Address: "1.2.3.4",
			Service: &structs.NodeService{
				ID:             "web",
				Service:        "web",
				Port:           8080,
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
			},
		}

		require.NoError(t, s.EnsureRegistration(9, svcReq))

		req := &structs.RegisterRequest{
			ID:      nodeID,
			Node:    "node1",
			Address: "1.2.3.4",
			Check: &structs.HealthCheck{
				Node:           "node1",
				CheckID:        "check",
				ServiceID:      "web",
				ServiceName:    "web",
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
			},
			SkipNodeUpdate: true,
		}

		err := s.EnsureRegistration(10, req)
		require.NoError(t, err)

		// Ensure the check was registered
		idx, check, err := s.NodeCheck("node1", "check", &structs.EnterpriseMeta{Namespace: "foo"})
		require.NoError(t, err)
		require.NotNil(t, check)
		require.Equal(t, uint64(10), idx)

		tx := s.db.Txn(false)
		defer tx.Abort()

		// all of these indexes should have been set - but not updated by the check registration
		for _, index := range []string{"services", "namespace.foo:services"} {
			require.Equal(t, uint64(9), maxIndexTxn(tx, index), "index entry for %s has wrong value", index)
		}

		// all of these indexes should have been updated by the check registration
		indexes := []string{
			"checks",
			"service_kind.typical",
			"namespace.foo:service_kind.typical",
			"namespace.foo:service.web",
			"namespace.foo:checks",
		}

		for _, index := range indexes {
			require.Equal(t, uint64(10), maxIndexTxn(tx, index), "index %s has the wrong value", index)
		}
		tx.Abort()

		req2 := &structs.RegisterRequest{
			ID:      nodeID,
			Node:    "node1",
			Address: "1.2.3.4",
			Check: &structs.HealthCheck{
				Node:           "node1",
				CheckID:        "check",
				ServiceID:      "web",
				ServiceName:    "web",
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
			},
			SkipNodeUpdate: true,
		}

		err = s.EnsureRegistration(11, req2)
		require.NoError(t, err)

		tx = s.db.Txn(false)
		defer tx.Abort()

		// Ensure the check was registered
		idx, check, err = s.NodeCheck("node1", "check", &structs.EnterpriseMeta{Namespace: "foo"})
		require.NoError(t, err)
		require.NotNil(t, check)
		require.Equal(t, uint64(10), idx)

		// this index is not updated when a check is reregistered without modifications
		require.Equal(t, uint64(10), maxIndexTxn(tx, "namespace.foo:service.web"), "index namespace.foo:service.web has the wrong value")

		for _, index := range []string{"checks", "namespace.foo:checks"} {
			require.Equal(t, uint64(10), maxIndexTxn(tx, index), "index %s has the wrong value", index)
		}
	})
}

func TestStateStore_Enterprise_Catalog_DeleteNode(t *testing.T) {
	maybeSkipEntTest(t)
	t.Parallel()

	t.Run("service-indexing", func(t *testing.T) {
		t.Parallel()

		s := testStateStore(t)
		require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo"}, true))

		nodeID := makeRandomNodeID(t)
		req := &structs.RegisterRequest{
			ID:      nodeID,
			Node:    "node1",
			Address: "1.2.3.4",
			Service: &structs.NodeService{
				ID:             "redis1",
				Service:        "redis",
				Port:           8080,
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
			},
		}

		require.NoError(t, s.EnsureRegistration(9, req))

		// make sure we have it in the store
		idx, ns, err := s.NodeService("node1", "redis1", &structs.EnterpriseMeta{Namespace: "foo"})
		require.NoError(t, err)
		require.NotNil(t, ns)
		require.Equal(t, "foo", ns.Namespace)
		require.Equal(t, "redis", ns.Service)
		require.Equal(t, uint64(9), idx)

		tx := s.db.Txn(false)
		defer tx.Abort()

		// all of these indexes should have been set
		for _, index := range []string{"service_kind.typical", "namespace.foo:service_kind.typical", "services", "namespace.foo:services", "namespace.foo:service.redis"} {
			require.Equal(t, uint64(9), maxIndexTxn(tx, index), "index entry for %s has wrong value", index)
		}

		tx.Abort()

		require.NoError(t, s.DeleteNode(20, "node1", nil))

		idx, ns, err = s.NodeService("node1", "redis1", &structs.EnterpriseMeta{Namespace: "foo"})
		require.NoError(t, err)
		require.Nil(t, ns)
		require.Equal(t, uint64(20), idx)

		tx = s.db.Txn(false)
		defer tx.Abort()

		// all of these indexes should have been set
		indexes := []string{
			"service_kind.typical",
			"namespace.foo:service_kind.typical",
			"services",
			"namespace.foo:services",
			"service_last_extinction",
			"namespace.foo:service_last_extinction",
		}
		for _, index := range indexes {
			require.Equal(t, uint64(20), maxIndexTxn(tx, index), "index entry for %s has wrong value", index)
		}

		require.Equal(t, uint64(0), maxIndexTxn(tx, "namespace.foo:service.redis"), "index entry for namespace.foo:service.redis has wrong value")
	})

	t.Run("delete-multi-ns", func(t *testing.T) {
		t.Parallel()

		s := testStateStore(t)
		require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo"}, true))
		require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "bar"}, true))

		nodeID := makeRandomNodeID(t)
		req := &structs.RegisterRequest{
			ID:      nodeID,
			Node:    "node1",
			Address: "1.2.3.4",
			Service: &structs.NodeService{
				ID:             "redis1",
				Service:        "redis",
				Port:           8080,
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
			},
			Check: &structs.HealthCheck{
				Node:           "node1",
				CheckID:        "redis-check",
				ServiceID:      "redis1",
				ServiceName:    "redis",
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
			},
		}

		require.NoError(t, s.EnsureRegistration(9, req))

		req = &structs.RegisterRequest{
			ID:      nodeID,
			Node:    "node1",
			Address: "1.2.3.4",
			Service: &structs.NodeService{
				ID:             "redis1",
				Service:        "redis",
				Port:           8080,
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "bar"},
			},
			Check: &structs.HealthCheck{
				Node:           "node1",
				CheckID:        "redis-check",
				ServiceID:      "redis1",
				ServiceName:    "redis",
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "bar"},
			},
		}

		require.NoError(t, s.EnsureRegistration(10, req))

		// make sure we have it in the store
		_, ns, err := s.NodeService("node1", "redis1", &structs.EnterpriseMeta{Namespace: "foo"})
		require.NoError(t, err)
		require.NotNil(t, ns)

		_, ns, err = s.NodeService("node1", "redis1", &structs.EnterpriseMeta{Namespace: "bar"})
		require.NoError(t, err)
		require.NotNil(t, ns)

		_, hc, err := s.NodeCheck("node1", "redis-check", &structs.EnterpriseMeta{Namespace: "foo"})
		require.NoError(t, err)
		require.NotNil(t, hc)

		_, hc, err = s.NodeCheck("node1", "redis-check", &structs.EnterpriseMeta{Namespace: "bar"})
		require.NoError(t, err)
		require.NotNil(t, hc)

		require.NoError(t, s.DeleteNode(20, "node1", nil))

		// make sure we have it in the store
		_, ns, err = s.NodeService("node1", "redis1", &structs.EnterpriseMeta{Namespace: "foo"})
		require.NoError(t, err)
		require.Nil(t, ns)

		_, ns, err = s.NodeService("node1", "redis1", &structs.EnterpriseMeta{Namespace: "bar"})
		require.NoError(t, err)
		require.Nil(t, ns)

		_, hc, err = s.NodeCheck("node1", "redis-check", &structs.EnterpriseMeta{Namespace: "foo"})
		require.NoError(t, err)
		require.Nil(t, hc)

		_, hc, err = s.NodeCheck("node1", "redis-check", &structs.EnterpriseMeta{Namespace: "bar"})
		require.NoError(t, err)
		require.Nil(t, hc)
	})
}

func TestStateStore_Enterprise_Catalog_DeleteService(t *testing.T) {
	maybeSkipEntTest(t)
	t.Parallel()

	s := testStateStore(t)
	require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo"}, true))
	require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "bar"}, true))

	nodeID := makeRandomNodeID(t)
	req := &structs.RegisterRequest{
		ID:      nodeID,
		Node:    "node1",
		Address: "1.2.3.4",
		Service: &structs.NodeService{
			ID:             "redis1",
			Service:        "redis",
			Port:           8080,
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
		},
		Check: &structs.HealthCheck{
			CheckID:        "redis-chk",
			ServiceName:    "redis",
			ServiceID:      "redis1",
			Type:           "ttl",
			Node:           "node1",
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
		},
	}

	require.NoError(t, s.EnsureRegistration(9, req))

	// make sure we have it in the store
	idx, ns, err := s.NodeService("node1", "redis1", &structs.EnterpriseMeta{Namespace: "foo"})
	require.NoError(t, err)
	require.NotNil(t, ns)
	require.Equal(t, "foo", ns.Namespace)
	require.Equal(t, "redis", ns.Service)
	require.Equal(t, uint64(9), idx)

	tx := s.db.Txn(false)
	defer tx.Abort()

	// all of these indexes should have been set
	indices := []string{"service_kind.typical", "namespace.foo:service_kind.typical", "services", "namespace.foo:services", "namespace.foo:service.redis", "checks", "namespace.foo:checks"}
	for _, index := range indices {
		require.Equal(t, uint64(9), maxIndexTxn(tx, index), "index entry for %s has wrong value", index)
	}

	tx.Abort()

	// register the same thing in the bar namespace
	req = &structs.RegisterRequest{
		ID:      nodeID,
		Node:    "node1",
		Address: "1.2.3.4",
		Service: &structs.NodeService{
			ID:             "redis1",
			Service:        "redis",
			Port:           8080,
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "bar"},
		},
		Check: &structs.HealthCheck{
			Node:           "node1",
			CheckID:        "redis-chk",
			ServiceID:      "redis1",
			ServiceName:    "redis",
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "bar"},
		},
	}

	require.NoError(t, s.EnsureRegistration(10, req))

	require.NoError(t, s.DeleteService(20, "node1", "redis1", &structs.EnterpriseMeta{Namespace: "foo"}))

	idx, ns, err = s.NodeService("node1", "redis1", &structs.EnterpriseMeta{Namespace: "foo"})
	require.NoError(t, err)
	require.Nil(t, ns)
	require.Equal(t, uint64(20), idx)

	idx, hc, err := s.NodeCheck("node1", "redis-chk", &structs.EnterpriseMeta{Namespace: "foo"})
	require.NoError(t, err)
	require.Nil(t, hc)
	require.EqualValues(t, 20, idx)

	tx = s.db.Txn(false)
	defer tx.Abort()

	// all of these indexes should have been set
	indexes := []string{
		"service_kind.typical",
		"namespace.foo:service_kind.typical",
		"services",
		"namespace.foo:services",
		"service_last_extinction",
		"namespace.foo:service_last_extinction",
		"namespace.foo:checks",
		"checks",
	}
	for _, index := range indexes {
		require.Equal(t, uint64(20), maxIndexTxn(tx, index), "index entry for %s has wrong value", index)
	}

	require.Equal(t, uint64(0), maxIndexTxn(tx, "namespace.foo:service.redis"), "index entry for namespace.foo:service.redis has wrong value")

	// make sure the service in bar wasn't touched
	idx, ns, err = s.NodeService("node1", "redis1", &structs.EnterpriseMeta{Namespace: "bar"})
	require.NoError(t, err)
	require.NotNil(t, ns)
	// this was the idx the bar registration was made at. The modifications in foo shouldn't
	// affect it
	require.EqualValues(t, 10, idx)

	idx, hc, err = s.NodeCheck("node1", "redis-chk", &structs.EnterpriseMeta{Namespace: "bar"})
	require.NoError(t, err)
	require.NotNil(t, hc)
	require.EqualValues(t, 10, idx)
}

func TestStateStore_Enterprise_Catalog_DeleteCheck(t *testing.T) {
	maybeSkipEntTest(t)
	t.Parallel()

	s := testStateStore(t)
	require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo"}, true))
	require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "bar"}, true))

	nodeID := makeRandomNodeID(t)
	req := &structs.RegisterRequest{
		ID:      nodeID,
		Node:    "node1",
		Address: "1.2.3.4",
		Service: &structs.NodeService{
			ID:             "redis1",
			Service:        "redis",
			Port:           8080,
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
		},
		Check: &structs.HealthCheck{
			CheckID:        "redis-chk",
			ServiceName:    "redis",
			ServiceID:      "redis1",
			Type:           "ttl",
			Node:           "node1",
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
		},
	}

	require.NoError(t, s.EnsureRegistration(9, req))

	// make sure we have it in the store
	idx, ns, err := s.NodeService("node1", "redis1", &structs.EnterpriseMeta{Namespace: "foo"})
	require.NoError(t, err)
	require.NotNil(t, ns)
	require.Equal(t, "foo", ns.Namespace)
	require.Equal(t, "redis", ns.Service)
	require.Equal(t, uint64(9), idx)

	tx := s.db.Txn(false)
	defer tx.Abort()

	// all of these indexes should have been set
	indices := []string{"service_kind.typical", "namespace.foo:service_kind.typical", "services", "namespace.foo:services", "namespace.foo:service.redis", "checks", "namespace.foo:checks"}
	for _, index := range indices {
		require.Equal(t, uint64(9), maxIndexTxn(tx, index), "index entry for %s has wrong value", index)
	}

	tx.Abort()

	// register the same thing in the bar namespace
	req = &structs.RegisterRequest{
		ID:      nodeID,
		Node:    "node1",
		Address: "1.2.3.4",
		Service: &structs.NodeService{
			ID:             "redis1",
			Service:        "redis",
			Port:           8080,
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "bar"},
		},
		Check: &structs.HealthCheck{
			Node:           "node1",
			CheckID:        "redis-chk",
			ServiceID:      "redis1",
			ServiceName:    "redis",
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "bar"},
		},
	}

	require.NoError(t, s.EnsureRegistration(10, req))

	require.NoError(t, s.DeleteCheck(20, "node1", "redis-chk", &structs.EnterpriseMeta{Namespace: "foo"}))

	// ensure the service is still there
	idx, ns, err = s.NodeService("node1", "redis1", &structs.EnterpriseMeta{Namespace: "foo"})
	require.NoError(t, err)
	require.NotNil(t, ns)
	// this call only uses the overall indices and ignores most of the per-service indexes. It seems odd
	// but this is what it did before so I plane to leave it be.
	require.Equal(t, uint64(9), idx)

	// ensure the check is gone.
	idx, hc, err := s.NodeCheck("node1", "redis-chk", &structs.EnterpriseMeta{Namespace: "foo"})
	require.NoError(t, err)
	require.Nil(t, hc)
	require.EqualValues(t, 20, idx)

	tx = s.db.Txn(false)
	defer tx.Abort()

	// all of these indexes should have been set
	indexes := []string{
		"namespace.foo:service.redis",
		"namespace.foo:checks",
		"checks",
	}
	for _, index := range indexes {
		require.Equal(t, uint64(20), maxIndexTxn(tx, index), "index entry for %s has wrong value", index)
	}

	// make sure the service in bar wasn't touched
	idx, ns, err = s.NodeService("node1", "redis1", &structs.EnterpriseMeta{Namespace: "bar"})
	require.NoError(t, err)
	require.NotNil(t, ns)
	// this was the idx the bar registration was made at. The modifications in foo shouldn't
	// affect it
	require.EqualValues(t, 10, idx)

	// ensure the check in bar wasn't touched.
	idx, hc, err = s.NodeCheck("node1", "redis-chk", &structs.EnterpriseMeta{Namespace: "bar"})
	require.NoError(t, err)
	require.NotNil(t, hc)
	require.EqualValues(t, 10, idx)
}

// setupEnterpriseCatalogData will insert a bunch of catalog data to be
// used for other testing. The following registrations are made:
//
// Resource  | Name                  | Index      | Other Information
// ----------+-----------------------+------------+-----------------------------------------------
// Namespace | foo                   | index      |
// Namespace | bar                   | index + 1  |
// Namespace | food                  | index + 2  |
// Node      | test-node             | index + 3  | Address 198.18.0.1 Meta "test-meta" = "yes"
// Check     | test-node-chk         | index + 3  |
// Service   | foo/redis             | index + 4  | Node: "test-node", Address: 198.18.0.2
// Check     | foo/redis-chk         | index + 4  | Node: "test-node"
// Service   | bar/redis             | index + 5  | Node: "test-node", Address: 198.18.0.2
// Check     | bar/redis-chk         | index + 5  | Node: "test-node"
// Service   | foo/api               | index + 6  | Node: "test-node", Tag: "connect"
// Check     | foo/api-chk           | index + 6  | Node: "test-node"
// Service   | foo/api-sidecar-proxy | index + 7  | Node: "test-node"
// Check     | foo/api-proxy-chk     | index + 7  | Node: "test-node"
// Service   | food/api              | index + 8  | Node: "test-node"
// Check     | food/api-chk          | index + 8  | Node: "test-node"
// Service   | food/redis            | index + 9  | Node: "test-node", Address: 198.18.0.2
// Check     | food/redis-chk        | index + 9  | Node: "test-node"
// Node      | test-node2            | index + 10 | Address 198.18.0.3 Meta "test-meta" = "no"
// Check     | test-node2-chk        | index + 10 |
// Service   | foo/db                | index + 11 | Node: "test-node2"
// Check     | foo/db-chk            | index + 11 | Node: "test-node2"
// Service   | bar/db                | index + 12 | Node: "test-node2"
// Check     | bar/db-chk            | index + 12 | Node: "test-node2"
//
// The registrations are done in order and the starting beginning index is
// set with a parameter to the function.
func setupEnterpriseCatalogData(t *testing.T, s *Store, index uint64) {
	// setup namespaces if they don't already exist
	namespaces := []string{"foo", "bar", "food"}

	for _, ns := range namespaces {
		require.NoError(t, s.NamespaceWrite(index, &pbnamespace.Namespace{Name: ns}, true))
		index += 1
	}

	fooMeta := structs.EnterpriseMeta{Namespace: "foo"}
	foodMeta := structs.EnterpriseMeta{Namespace: "food"}
	barMeta := structs.EnterpriseMeta{Namespace: "bar"}

	registrations := []*structs.RegisterRequest{
		// Node - test-node
		{
			ID:      "e96a9455-60ea-4854-b271-b73622b83a07",
			Node:    "test-node",
			Address: "198.18.0.1",
			NodeMeta: map[string]string{
				"test-meta": "yes",
			},
			Check: &structs.HealthCheck{
				CheckID:        "test-node-chk",
				Name:           "test-node-chk",
				Node:           "test-node",
				Type:           "ttl",
				Status:         "passing",
				EnterpriseMeta: *structs.DefaultEnterpriseMetaInDefaultPartition(),
			},
		},
		// Service foo/redis and Check foo/redis-chk
		{
			Node:           "test-node",
			SkipNodeUpdate: true,
			Service: &structs.NodeService{
				ID:             "redis",
				Service:        "redis",
				Port:           8080,
				Address:        "198.18.0.2",
				EnterpriseMeta: fooMeta,
			},
			Check: &structs.HealthCheck{
				CheckID:        "redis-chk",
				Name:           "redis-chk",
				ServiceName:    "redis",
				ServiceID:      "redis",
				Status:         "passing",
				Type:           "ttl",
				Node:           "test-node",
				EnterpriseMeta: fooMeta,
			},
		},
		// Service bar/redis and Check bar/redis-chk
		{
			Node:           "test-node",
			SkipNodeUpdate: true,
			Service: &structs.NodeService{
				ID:             "redis",
				Service:        "redis",
				Port:           8080,
				Address:        "198.18.0.2",
				EnterpriseMeta: barMeta,
			},
			Check: &structs.HealthCheck{
				CheckID:        "redis-chk",
				Name:           "redis-chk",
				ServiceName:    "redis",
				ServiceID:      "redis",
				Status:         "passing",
				Type:           "ttl",
				Node:           "test-node",
				EnterpriseMeta: barMeta,
			},
		},
		// Service foo/api and Check foo/api-chk
		{
			Node:           "test-node",
			SkipNodeUpdate: true,
			Service: &structs.NodeService{
				ID:             "api",
				Service:        "api",
				Port:           8080,
				EnterpriseMeta: fooMeta,
				Tags:           []string{"connect"},
			},
			Check: &structs.HealthCheck{
				CheckID:        "api-chk",
				Name:           "api-chk",
				ServiceName:    "api",
				ServiceID:      "api",
				Status:         "passing",
				Type:           "ttl",
				Node:           "test-node",
				EnterpriseMeta: fooMeta,
			},
		},
		// Service foo/api-sidecar-proxy and check foo/api-proxy-chk
		{
			Node:           "test-node",
			SkipNodeUpdate: true,
			Service: &structs.NodeService{
				Kind:           structs.ServiceKindConnectProxy,
				ID:             "api-sidecar-proxy",
				Service:        "api-sidecar-proxy",
				Port:           8080,
				EnterpriseMeta: fooMeta,
				Proxy: structs.ConnectProxyConfig{
					DestinationServiceID:   "api",
					DestinationServiceName: "api",
				},
			},
			Check: &structs.HealthCheck{
				CheckID:        "api-proxy-chk",
				Name:           "api-proxy-chk",
				ServiceName:    "api-sidecar-proxy",
				ServiceID:      "api-sidecar-proxy",
				Status:         "passing",
				Type:           "ttl",
				Node:           "test-node",
				EnterpriseMeta: fooMeta,
			},
		},
		// Service food/api and Check food/api-chk
		{
			Node:           "test-node",
			SkipNodeUpdate: true,
			Service: &structs.NodeService{
				ID:             "api",
				Service:        "api",
				Port:           8080,
				EnterpriseMeta: foodMeta,
				Tags:           []string{"connect"},
			},
			Check: &structs.HealthCheck{
				CheckID:        "api-chk",
				Name:           "api-chk",
				ServiceName:    "api",
				ServiceID:      "api",
				Status:         "passing",
				Type:           "ttl",
				Node:           "test-node",
				EnterpriseMeta: foodMeta,
			},
		},
		// Service food/redis and Check food/redis-chk
		{
			Node:           "test-node",
			SkipNodeUpdate: true,
			Service: &structs.NodeService{
				ID:             "redis",
				Service:        "redis",
				Port:           8080,
				Address:        "198.18.0.2",
				EnterpriseMeta: foodMeta,
			},
			Check: &structs.HealthCheck{
				CheckID:        "redis-chk",
				Name:           "redis-chk",
				ServiceName:    "redis",
				ServiceID:      "redis",
				Status:         "passing",
				Type:           "ttl",
				Node:           "test-node",
				EnterpriseMeta: foodMeta,
			},
		},
		// Node - test-node2
		{
			ID:      "8dfc8e25-5468-4750-bdd4-82dbec0cd1c0",
			Node:    "test-node2",
			Address: "198.18.0.3",
			NodeMeta: map[string]string{
				"test-meta": "no",
			},
			Check: &structs.HealthCheck{
				CheckID:        "test-node2-chk",
				Name:           "test-node2-chk",
				Node:           "test-node2",
				Type:           "ttl",
				Status:         "passing",
				EnterpriseMeta: *structs.DefaultEnterpriseMetaInDefaultPartition(),
			},
		},
		// Service foo/db and Check foo/db-chk on test-node2
		{
			Node:           "test-node2",
			SkipNodeUpdate: true,
			Service: &structs.NodeService{
				ID:             "db",
				Service:        "db",
				Port:           8080,
				EnterpriseMeta: fooMeta,
			},
			Check: &structs.HealthCheck{
				CheckID:        "db-chk",
				Name:           "db-chk",
				ServiceName:    "db",
				ServiceID:      "db",
				Status:         "passing",
				Type:           "ttl",
				Node:           "test-node2",
				EnterpriseMeta: fooMeta,
			},
		},
		// Service bar/db and Check bar/db-chk on test-node2
		{
			Node:           "test-node2",
			SkipNodeUpdate: true,
			Service: &structs.NodeService{
				ID:             "db",
				Service:        "db",
				Port:           8080,
				EnterpriseMeta: barMeta,
			},
			Check: &structs.HealthCheck{
				CheckID:        "db-chk",
				Name:           "db-chk",
				ServiceName:    "db",
				ServiceID:      "db",
				Status:         "passing",
				Type:           "ttl",
				Node:           "test-node2",
				EnterpriseMeta: barMeta,
			},
		},
	}

	for _, registration := range registrations {
		require.NoError(t, s.EnsureRegistration(index, registration))
		index += 1
	}
}

// Lumping a bunch of Read-Only method tests into this one so I can do
// the setup once.
func TestStateStore_Enterprise_Catalog_ReadOnly(t *testing.T) {
	maybeSkipEntTest(t)

	s := testStateStore(t)
	setupEnterpriseCatalogData(t, s, 1)

	fooMeta := structs.EnterpriseMeta{Namespace: "foo", Partition: pbpartition.DefaultName}
	barMeta := structs.EnterpriseMeta{Namespace: "bar", Partition: pbpartition.DefaultName}
	foodMeta := structs.EnterpriseMeta{Namespace: "food", Partition: pbpartition.DefaultName}

	fooRedis := structs.NewServiceID("redis", &fooMeta)
	fooAPI := structs.NewServiceID("api", &fooMeta)
	fooAPIProxy := structs.NewServiceID("api-sidecar-proxy", &fooMeta)
	barRedis := structs.NewServiceID("redis", &barMeta)
	fooDB := structs.NewServiceID("db", &fooMeta)
	barDB := structs.NewServiceID("db", &barMeta)
	foodAPI := structs.NewServiceID("api", &foodMeta)
	foodRedis := structs.NewServiceID("redis", &foodMeta)

	fooRedisCheck := structs.NewCheckID("redis-chk", &fooMeta)
	fooAPICheck := structs.NewCheckID("api-chk", &fooMeta)
	fooAPIProxyCheck := structs.NewCheckID("api-proxy-chk", &fooMeta)
	barRedisCheck := structs.NewCheckID("redis-chk", &barMeta)
	nodeCheck := structs.NewCheckID("test-node-chk", structs.DefaultEnterpriseMetaInDefaultPartition())
	nodeCheck2 := structs.NewCheckID("test-node2-chk", structs.DefaultEnterpriseMetaInDefaultPartition())
	foodRedisCheck := structs.NewCheckID("redis-chk", &foodMeta)
	foodAPICheck := structs.NewCheckID("api-chk", &foodMeta)
	fooDBCheck := structs.NewCheckID("db-chk", &fooMeta)
	barDBCheck := structs.NewCheckID("db-chk", &barMeta)

	testMetaFilter := map[string]string{"test-meta": "yes"}

	t.Run("Services", func(t *testing.T) {
		t.Run("wildcard-error", func(t *testing.T) {
			_, _, err := s.Services(nil, structs.WildcardEnterpriseMetaInDefaultPartition())
			require.Error(t, err)
			require.Contains(t, err.Error(), "Cannot list all services with the wildcard namespace")
		})

		t.Run("good", func(t *testing.T) {
			_, services, err := s.Services(nil, &fooMeta)
			require.NoError(t, err)
			require.Len(t, services, 4)
			require.Contains(t, services, "redis")
			require.Contains(t, services, "api")
			require.Contains(t, services, "api-sidecar-proxy")
			require.Contains(t, services, "db")
		})
	})

	t.Run("ServicesByNodeMeta", func(t *testing.T) {
		t.Run("wildcard-error", func(t *testing.T) {
			_, _, err := s.ServicesByNodeMeta(nil, testMetaFilter, structs.WildcardEnterpriseMetaInDefaultPartition())
			require.Error(t, err)
			require.Contains(t, err.Error(), "Cannot list all services with the wildcard namespace")
		})

		t.Run("good", func(t *testing.T) {
			_, services, err := s.ServicesByNodeMeta(nil, testMetaFilter, &barMeta)
			require.NoError(t, err)
			require.Len(t, services, 1)
			require.Contains(t, services, "redis")
		})
	})

	t.Run("maxIndexForService", func(t *testing.T) {
		tx := s.db.Txn(false)
		defer tx.Abort()

		// foo/redis index should be <index> + 4 and we used a beginning index of 1
		// when setting up the data
		require.EqualValues(t, 5, maxIndexForService(tx, "redis", true, false, &fooMeta))
		// bar/redis index should be <index> + 5 and we used a beginning index of 1
		// when setting up the data
		require.EqualValues(t, 6, maxIndexForService(tx, "redis", true, false, &barMeta))
	})

	t.Run("ConnectServiceNodes", func(t *testing.T) {
		t.Run("wildcard-error", func(t *testing.T) {
			_, _, err := s.ConnectServiceNodes(nil, "api", structs.WildcardEnterpriseMetaInDefaultPartition())
			require.Error(t, err)
			require.Contains(t, err.Error(), "cannot query using wildcard namespace")
		})

		t.Run("good", func(t *testing.T) {
			_, services, err := s.ConnectServiceNodes(nil, "api", &fooMeta)
			require.NoError(t, err)
			require.Len(t, services, 1)
			require.Equal(t, "api-sidecar-proxy", services[0].ServiceName)
			require.Equal(t, "foo", services[0].EnterpriseMeta.Namespace)
		})
	})

	t.Run("ServiceNodes", func(t *testing.T) {
		t.Run("wildcard-error", func(t *testing.T) {
			_, _, err := s.ServiceNodes(nil, "api", structs.WildcardEnterpriseMetaInDefaultPartition())
			require.Error(t, err)
			require.Contains(t, err.Error(), "cannot query using wildcard namespace")
		})

		t.Run("good", func(t *testing.T) {
			_, services, err := s.ServiceNodes(nil, "api", &fooMeta)
			require.NoError(t, err)
			require.Len(t, services, 1)
			require.Equal(t, "api", services[0].ServiceName)
			require.Equal(t, "foo", services[0].EnterpriseMeta.Namespace)
		})
	})

	t.Run("ServiceTagNodes", func(t *testing.T) {
		t.Run("wildcard-error", func(t *testing.T) {
			_, _, err := s.ServiceTagNodes(nil, "api", []string{"connect"}, structs.WildcardEnterpriseMetaInDefaultPartition())
			require.Error(t, err)
			require.Contains(t, err.Error(), "cannot query using wildcard namespace")
		})

		t.Run("good", func(t *testing.T) {
			_, services, err := s.ServiceTagNodes(nil, "api", []string{"connect"}, &fooMeta)
			require.NoError(t, err)
			require.Len(t, services, 1)
			require.Equal(t, "api", services[0].ServiceName)
			require.Equal(t, "foo", services[0].EnterpriseMeta.Namespace)
		})
	})

	t.Run("ServiceAddressNodes", func(t *testing.T) {
		t.Run("wildcard", func(t *testing.T) {
			_, services, err := s.ServiceAddressNodes(nil, "198.18.0.2", structs.WildcardEnterpriseMetaInDefaultPartition())
			require.NoError(t, err)
			require.Len(t, services, 3)

			var serviceIDs []structs.ServiceID
			for _, svc := range services {
				serviceIDs = append(serviceIDs, svc.CompoundServiceID())
			}

			expected := []structs.ServiceID{
				fooRedis,
				barRedis,
				foodRedis,
			}

			require.ElementsMatch(t, expected, serviceIDs)
		})

		t.Run("single-ns", func(t *testing.T) {
			_, services, err := s.ServiceAddressNodes(nil, "198.18.0.2", &fooMeta)
			require.NoError(t, err)
			require.Len(t, services, 1)

			var serviceIDs []structs.ServiceID
			for _, svc := range services {
				serviceIDs = append(serviceIDs, svc.CompoundServiceID())
			}

			// this should NOT return foodRedis
			expected := []structs.ServiceID{
				fooRedis,
			}

			require.ElementsMatch(t, expected, serviceIDs)
		})
	})

	t.Run("NodeService", func(t *testing.T) {
		t.Run("wildcard-no-service-found", func(t *testing.T) {
			_, _, err := s.NodeService("test-node", "redis", structs.WildcardEnterpriseMetaInDefaultPartition())
			require.Error(t, err)
			require.Contains(t, err.Error(), "cannot query using wildcard namespace")
		})
		t.Run("found", func(t *testing.T) {
			_, service, err := s.NodeService("test-node", "redis", &fooMeta)
			require.NoError(t, err)
			require.NotNil(t, service)
			require.Equal(t, "foo", service.EnterpriseMeta.Namespace)
			require.Equal(t, "redis", service.Service)
		})
	})

	t.Run("NodeServices", func(t *testing.T) {
		t.Run("wildcard-error", func(t *testing.T) {
			_, _, err := s.NodeServices(nil, "test-node", structs.WildcardEnterpriseMetaInDefaultPartition())
			require.Error(t, err)
			require.Contains(t, err.Error(), "Cannot list services by node with the wildcard namespace")
		})

		t.Run("good", func(t *testing.T) {
			_, services, err := s.NodeServices(nil, "test-node", &barMeta)
			require.NoError(t, err)
			require.NotNil(t, services)
			// should NOT contain bar/db as that lives on test-node2
			require.Len(t, services.Services, 1)
			require.Contains(t, services.Services, "redis")
			require.Equal(t, "bar", services.Services["redis"].EnterpriseMeta.Namespace)
		})
	})

	t.Run("NodeServiceList", func(t *testing.T) {
		t.Run("wildcard", func(t *testing.T) {
			_, services, err := s.NodeServiceList(nil, "test-node", structs.WildcardEnterpriseMetaInDefaultPartition())
			require.NoError(t, err)
			require.NotNil(t, services)
			require.Len(t, services.Services, 6)

			var serviceIDs []structs.ServiceID
			for _, svc := range services.Services {
				serviceIDs = append(serviceIDs, svc.CompoundServiceID())
			}

			// should NOT contain the foo/db or bar/db services from test-node2
			expected := []structs.ServiceID{
				fooRedis,
				barRedis,
				fooAPI,
				fooAPIProxy,
				foodRedis,
				foodAPI,
			}

			require.ElementsMatch(t, expected, serviceIDs)
		})

		t.Run("good", func(t *testing.T) {
			_, services, err := s.NodeServiceList(nil, "test-node", &fooMeta)
			require.NoError(t, err)
			require.NotNil(t, services)
			require.Len(t, services.Services, 3)

			var serviceIDs []structs.ServiceID
			for _, svc := range services.Services {
				serviceIDs = append(serviceIDs, svc.CompoundServiceID())
			}

			// should NOT contain foodRedis and foodAPI
			// should NOT contain foo/db from test-node2
			expected := []structs.ServiceID{
				fooRedis,
				fooAPI,
				fooAPIProxy,
			}

			require.ElementsMatch(t, expected, serviceIDs)
		})
	})

	t.Run("NodeCheck", func(t *testing.T) {
		t.Run("wildcard-error", func(t *testing.T) {
			_, check, err := s.NodeCheck("test-node", "redis-chk", structs.WildcardEnterpriseMetaInDefaultPartition())
			require.NoError(t, err)
			require.Nil(t, check)
		})

		t.Run("good", func(t *testing.T) {
			_, check, err := s.NodeCheck("test-node", "redis-chk", &barMeta)
			require.NoError(t, err)
			require.NotNil(t, check)
			require.Equal(t, types.CheckID("redis-chk"), check.CheckID)
			require.Equal(t, "bar", check.EnterpriseMeta.Namespace)
		})
	})

	t.Run("NodeChecks", func(t *testing.T) {
		t.Run("wildcard", func(t *testing.T) {
			_, checks, err := s.NodeChecks(nil, "test-node", structs.WildcardEnterpriseMetaInDefaultPartition())
			require.NoError(t, err)
			require.Len(t, checks, 7)

			var checkIDs []structs.CheckID
			for _, check := range checks {
				checkIDs = append(checkIDs, check.CompoundCheckID())
			}

			expected := []structs.CheckID{
				nodeCheck,
				fooRedisCheck,
				fooAPICheck,
				fooAPIProxyCheck,
				barRedisCheck,
				foodAPICheck,
				foodRedisCheck,
			}

			require.ElementsMatch(t, expected, checkIDs)
		})

		t.Run("single-namespace", func(t *testing.T) {
			_, checks, err := s.NodeChecks(nil, "test-node", &fooMeta)
			require.NoError(t, err)
			require.Len(t, checks, 4)

			var checkIDs []structs.CheckID
			for _, check := range checks {
				checkIDs = append(checkIDs, check.CompoundCheckID())
			}

			// should NOT contain foodRedisCheck and foodAPICheck
			// should NOT contain the node check for test-node2
			expected := []structs.CheckID{
				// node-level checks are considered universal and applicable in
				// all namespaces
				nodeCheck,
				fooRedisCheck,
				fooAPICheck,
				fooAPIProxyCheck,
			}

			require.ElementsMatch(t, expected, checkIDs)
		})
	})

	t.Run("ServiceChecks", func(t *testing.T) {
		t.Run("wildcard-error", func(t *testing.T) {
			_, _, err := s.ServiceChecks(nil, "redis", structs.WildcardEnterpriseMetaInDefaultPartition())
			require.Error(t, err)
			require.Contains(t, err.Error(), "cannot query using wildcard namespace")
		})

		t.Run("good", func(t *testing.T) {
			_, checks, err := s.ServiceChecks(nil, "redis", &fooMeta)
			require.NoError(t, err)
			require.Len(t, checks, 1)
			require.Equal(t, "redis-chk", checks[0].Name)
			require.Equal(t, fooMeta, checks[0].EnterpriseMeta)
		})
	})

	t.Run("ServiceChecksByNodeMeta", func(t *testing.T) {
		t.Run("wildcard-error", func(t *testing.T) {
			_, _, err := s.ServiceChecksByNodeMeta(nil, "redis", testMetaFilter, structs.WildcardEnterpriseMetaInDefaultPartition())
			require.Error(t, err)
			require.Contains(t, err.Error(), "cannot query using wildcard namespace")
		})

		t.Run("good", func(t *testing.T) {
			_, checks, err := s.ServiceChecksByNodeMeta(nil, "redis", testMetaFilter, &fooMeta)
			require.NoError(t, err)
			require.Len(t, checks, 1)
			require.Equal(t, "redis-chk", checks[0].Name)
			require.Equal(t, fooMeta, checks[0].EnterpriseMeta)
		})
	})

	t.Run("ChecksInState", func(t *testing.T) {
		t.Run("wildcard", func(t *testing.T) {
			_, checks, err := s.ChecksInState(nil, "any", structs.WildcardEnterpriseMetaInDefaultPartition())
			require.NoError(t, err)
			require.Len(t, checks, 10)

			var actual []structs.CheckID
			for _, check := range checks {
				actual = append(actual, check.CompoundCheckID())
			}

			expected := []structs.CheckID{
				nodeCheck,
				nodeCheck2,
				barRedisCheck,
				fooRedisCheck,
				fooAPICheck,
				fooAPIProxyCheck,
				foodAPICheck,
				foodRedisCheck,
				fooDBCheck,
				barDBCheck,
			}

			require.ElementsMatch(t, expected, actual)
		})

		t.Run("single-ns", func(t *testing.T) {
			_, checks, err := s.ChecksInState(nil, "any", &barMeta)
			require.NoError(t, err)
			require.Len(t, checks, 2)

			var actual []structs.CheckID
			for _, check := range checks {
				actual = append(actual, check.CompoundCheckID())
			}

			expected := []structs.CheckID{
				barRedisCheck,
				barDBCheck,
			}

			require.ElementsMatch(t, expected, actual)
		})

		t.Run("no-namespace-prefixing", func(t *testing.T) {
			_, checks, err := s.ChecksInState(nil, "any", &fooMeta)
			require.NoError(t, err)
			require.Len(t, checks, 4)

			var actual []structs.CheckID
			for _, check := range checks {
				actual = append(actual, check.CompoundCheckID())
			}

			// should NOT contain foodAPICheck or foodRedisCheck
			expected := []structs.CheckID{
				fooRedisCheck,
				fooAPICheck,
				fooAPIProxyCheck,
				fooDBCheck,
			}

			require.ElementsMatch(t, expected, actual)
		})
	})

	t.Run("ChecksInStateByNodeMeta", func(t *testing.T) {
		t.Run("wildcard", func(t *testing.T) {
			_, checks, err := s.ChecksInStateByNodeMeta(nil, "any", testMetaFilter, structs.WildcardEnterpriseMetaInDefaultPartition())
			require.NoError(t, err)
			require.Len(t, checks, 7)

			var actual []structs.CheckID
			for _, check := range checks {
				actual = append(actual, check.CompoundCheckID())
			}

			expected := []structs.CheckID{
				nodeCheck,
				barRedisCheck,
				fooRedisCheck,
				fooAPICheck,
				fooAPIProxyCheck,
				foodAPICheck,
				foodRedisCheck,
			}

			require.ElementsMatch(t, expected, actual)
		})

		t.Run("single-ns", func(t *testing.T) {
			_, checks, err := s.ChecksInStateByNodeMeta(nil, "any", testMetaFilter, &barMeta)
			require.NoError(t, err)
			require.Len(t, checks, 1)

			var actual []structs.CheckID
			for _, check := range checks {
				actual = append(actual, check.CompoundCheckID())
			}

			expected := []structs.CheckID{
				barRedisCheck,
			}

			require.ElementsMatch(t, expected, actual)
		})
	})

	t.Run("CheckServiceNodes", func(t *testing.T) {
		t.Run("wildcard", func(t *testing.T) {
			_, _, err := s.CheckServiceNodes(nil, "redis", structs.WildcardEnterpriseMetaInDefaultPartition())
			require.Error(t, err)
			require.Contains(t, err.Error(), "cannot query using wildcard namespace")
		})

		t.Run("good", func(t *testing.T) {
			_, nodes, err := s.CheckServiceNodes(nil, "redis", &barMeta)
			require.NoError(t, err)
			require.Len(t, nodes, 1)
			require.NotNil(t, nodes[0].Service)
			require.Equal(t, barRedis, nodes[0].Service.CompoundServiceID())
			require.Len(t, nodes[0].Checks, 2)

			var actual []structs.CheckID
			for _, check := range nodes[0].Checks {
				actual = append(actual, check.CompoundCheckID())
			}

			expected := []structs.CheckID{
				nodeCheck,
				barRedisCheck,
			}

			require.ElementsMatch(t, expected, actual)
		})
	})

	t.Run("CheckServiceTagNodes", func(t *testing.T) {
		t.Run("wildcard", func(t *testing.T) {
			_, _, err := s.CheckServiceTagNodes(nil, "redis", []string{"connect"}, structs.WildcardEnterpriseMetaInDefaultPartition())
			require.Error(t, err)
			require.Contains(t, err.Error(), "cannot query using wildcard namespace")
		})

		t.Run("good", func(t *testing.T) {
			_, nodes, err := s.CheckServiceTagNodes(nil, "api", []string{"connect"}, &fooMeta)
			require.NoError(t, err)
			require.Len(t, nodes, 1)
			require.NotNil(t, nodes[0].Service)
			require.Equal(t, fooAPI, nodes[0].Service.CompoundServiceID())
			require.Len(t, nodes[0].Checks, 2)

			var actual []structs.CheckID
			for _, check := range nodes[0].Checks {
				actual = append(actual, check.CompoundCheckID())
			}

			expected := []structs.CheckID{
				nodeCheck,
				fooAPICheck,
			}

			require.ElementsMatch(t, expected, actual)
		})
	})

	t.Run("NodeInfo", func(t *testing.T) {
		t.Run("wildcard", func(t *testing.T) {
			_, infos, err := s.NodeInfo(nil, "test-node", structs.WildcardEnterpriseMetaInDefaultPartition())
			require.NoError(t, err)
			require.Len(t, infos, 1)
			info := infos[0]

			var services []structs.ServiceID
			var checks []structs.CheckID

			for _, svc := range info.Services {
				services = append(services, svc.CompoundServiceID())
			}
			for _, check := range info.Checks {
				checks = append(checks, check.CompoundCheckID())
			}

			// should NOT contain anything from test-node2
			expectedServices := []structs.ServiceID{
				fooRedis,
				fooAPI,
				fooAPIProxy,
				barRedis,
				foodAPI,
				foodRedis,
			}

			expectedChecks := []structs.CheckID{
				nodeCheck,
				fooRedisCheck,
				fooAPICheck,
				fooAPIProxyCheck,
				barRedisCheck,
				foodAPICheck,
				foodRedisCheck,
			}

			require.ElementsMatch(t, expectedServices, services)
			require.ElementsMatch(t, expectedChecks, checks)
		})

		t.Run("single-ns", func(t *testing.T) {
			_, infos, err := s.NodeInfo(nil, "test-node", &barMeta)
			require.NoError(t, err)
			require.Len(t, infos, 1)
			info := infos[0]

			var services []structs.ServiceID
			var checks []structs.CheckID

			for _, svc := range info.Services {
				services = append(services, svc.CompoundServiceID())
			}
			for _, check := range info.Checks {
				checks = append(checks, check.CompoundCheckID())
			}

			expectedServices := []structs.ServiceID{
				barRedis,
			}

			expectedChecks := []structs.CheckID{
				nodeCheck,
				barRedisCheck,
			}

			require.ElementsMatch(t, expectedServices, services)
			require.ElementsMatch(t, expectedChecks, checks)
		})
	})

	t.Run("NodeDump", func(t *testing.T) {
		t.Run("wildcard", func(t *testing.T) {
			_, infos, err := s.NodeInfo(nil, "test-node", structs.WildcardEnterpriseMetaInDefaultPartition())
			require.NoError(t, err)
			require.Len(t, infos, 1)
			info := infos[0]

			var services []structs.ServiceID
			var checks []structs.CheckID

			for _, svc := range info.Services {
				services = append(services, svc.CompoundServiceID())
			}
			for _, check := range info.Checks {
				checks = append(checks, check.CompoundCheckID())
			}

			expectedServices := []structs.ServiceID{
				fooRedis,
				fooAPI,
				fooAPIProxy,
				barRedis,
				foodRedis,
				foodAPI,
			}

			expectedChecks := []structs.CheckID{
				nodeCheck,
				fooRedisCheck,
				fooAPICheck,
				fooAPIProxyCheck,
				barRedisCheck,
				foodRedisCheck,
				foodAPICheck,
			}

			require.ElementsMatch(t, expectedServices, services)
			require.ElementsMatch(t, expectedChecks, checks)
		})

		t.Run("single-ns", func(t *testing.T) {
			_, infos, err := s.NodeInfo(nil, "test-node", &barMeta)
			require.NoError(t, err)
			require.Len(t, infos, 1)
			info := infos[0]

			var services []structs.ServiceID
			var checks []structs.CheckID

			for _, svc := range info.Services {
				services = append(services, svc.CompoundServiceID())
			}
			for _, check := range info.Checks {
				checks = append(checks, check.CompoundCheckID())
			}

			expectedServices := []structs.ServiceID{
				barRedis,
			}

			expectedChecks := []structs.CheckID{
				nodeCheck,
				barRedisCheck,
			}

			require.ElementsMatch(t, expectedServices, services)
			require.ElementsMatch(t, expectedChecks, checks)
		})
	})

	t.Run("ServiceDump", func(t *testing.T) {
		t.Run("wildcard", func(t *testing.T) {
			_, nodes, err := s.ServiceDump(nil, "", false, structs.WildcardEnterpriseMetaInDefaultPartition())
			require.NoError(t, err)
			require.Len(t, nodes, 8)

			var services []structs.ServiceID
			var checks []structs.CheckID

			for _, node := range nodes {
				if svc := node.Service; svc != nil {
					services = append(services, svc.CompoundServiceID())
				}

				for _, check := range node.Checks {
					cid := check.CompoundCheckID()
					found := false
					for _, existing := range checks {
						if existing == cid {
							found = true
							break
						}
					}
					if !found {
						checks = append(checks, check.CompoundCheckID())
					}
				}
			}

			expectedServices := []structs.ServiceID{
				fooRedis,
				fooAPI,
				fooAPIProxy,
				barRedis,
				foodRedis,
				foodAPI,
				fooDB,
				barDB,
			}

			expectedChecks := []structs.CheckID{
				nodeCheck,
				nodeCheck2,
				fooRedisCheck,
				fooAPICheck,
				fooAPIProxyCheck,
				barRedisCheck,
				foodRedisCheck,
				foodAPICheck,
				fooDBCheck,
				barDBCheck,
			}

			require.ElementsMatch(t, expectedServices, services)
			require.ElementsMatch(t, expectedChecks, checks)
		})

		t.Run("wildcard-kind", func(t *testing.T) {
			_, nodes, err := s.ServiceDump(nil, structs.ServiceKindTypical, true, structs.WildcardEnterpriseMetaInDefaultPartition())
			require.NoError(t, err)
			require.Len(t, nodes, 7)

			var services []structs.ServiceID
			var checks []structs.CheckID

			for _, node := range nodes {
				if svc := node.Service; svc != nil {
					services = append(services, svc.CompoundServiceID())
				}

				for _, check := range node.Checks {
					cid := check.CompoundCheckID()
					found := false
					for _, existing := range checks {
						if existing == cid {
							found = true
							break
						}
					}
					if !found {
						checks = append(checks, check.CompoundCheckID())
					}
				}
			}

			expectedServices := []structs.ServiceID{
				fooRedis,
				fooAPI,
				barRedis,
				foodRedis,
				foodAPI,
				fooDB,
				barDB,
			}

			expectedChecks := []structs.CheckID{
				nodeCheck,
				nodeCheck2,
				fooRedisCheck,
				fooAPICheck,
				barRedisCheck,
				foodRedisCheck,
				foodAPICheck,
				fooDBCheck,
				barDBCheck,
			}

			require.ElementsMatch(t, expectedServices, services)
			require.ElementsMatch(t, expectedChecks, checks)
		})

		t.Run("single-ns", func(t *testing.T) {
			_, nodes, err := s.ServiceDump(nil, "", false, &barMeta)
			require.NoError(t, err)
			require.Len(t, nodes, 2)

			var services []structs.ServiceID
			var checks []structs.CheckID

			for _, node := range nodes {
				if svc := node.Service; svc != nil {
					services = append(services, svc.CompoundServiceID())
				}

				for _, check := range node.Checks {
					cid := check.CompoundCheckID()
					found := false
					for _, existing := range checks {
						if existing == cid {
							found = true
							break
						}
					}
					if !found {
						checks = append(checks, check.CompoundCheckID())
					}
				}
			}

			expectedServices := []structs.ServiceID{
				barRedis,
				barDB,
			}

			expectedChecks := []structs.CheckID{
				nodeCheck,
				nodeCheck2,
				barRedisCheck,
				barDBCheck,
			}

			require.ElementsMatch(t, expectedServices, services)
			require.ElementsMatch(t, expectedChecks, checks)
		})

		t.Run("single-ns-kind", func(t *testing.T) {
			_, nodes, err := s.ServiceDump(nil, structs.ServiceKindConnectProxy, true, &fooMeta)
			require.NoError(t, err)
			require.Len(t, nodes, 1)
			require.NotNil(t, nodes[0].Service)
			require.Equal(t, fooAPIProxy, nodes[0].Service.CompoundServiceID())
			require.Len(t, nodes[0].Checks, 2)
			var checks []structs.CheckID
			for _, check := range nodes[0].Checks {
				cid := check.CompoundCheckID()
				found := false
				for _, existing := range checks {
					if existing == cid {
						found = true
						break
					}
				}
				if !found {
					checks = append(checks, check.CompoundCheckID())
				}
			}
			require.ElementsMatch(t, []structs.CheckID{fooAPIProxyCheck, nodeCheck}, checks)
		})
	})
}

func TestStateStore_Enterprise_Catalog_TerminatingGatewayServices(t *testing.T) {
	maybeSkipEntTest(t)
	t.Parallel()

	s := testStateStore(t)
	require.NoError(t, s.PartitionWrite(0, &pbpartition.AdminPartition{Name: "foo"}))
	require.NoError(t, s.PartitionWrite(1, &pbpartition.AdminPartition{Name: "bar"}))
	require.NoError(t, s.NamespaceWrite(1, &pbnamespace.Namespace{Name: "foo", Partition: "foo"}, true))
	require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "bar", Partition: "bar"}, true))

	fooMeta := structs.EnterpriseMeta{Partition: "foo", Namespace: "foo"}
	wsFoo := memdb.NewWatchSet()

	barMeta := structs.EnterpriseMeta{Partition: "bar", Namespace: "bar"}
	wsBar := memdb.NewWatchSet()

	t.Run("namespaced access to gateways", func(t *testing.T) {
		terminatingFoo := &structs.TerminatingGatewayConfigEntry{
			Kind:           structs.TerminatingGateway,
			Name:           "gateway",
			EnterpriseMeta: fooMeta,
			Services: []structs.LinkedService{
				{
					Name: "web",
				},
			},
		}
		require.NoError(t, terminatingFoo.Normalize())
		require.NoError(t, s.EnsureConfigEntry(3, terminatingFoo))

		terminatingBar := &structs.TerminatingGatewayConfigEntry{
			Kind:           structs.TerminatingGateway,
			Name:           "gateway",
			EnterpriseMeta: barMeta,
			Services: []structs.LinkedService{
				{
					Name: "web",
				},
			},
		}
		require.NoError(t, terminatingBar.Normalize())
		require.NoError(t, s.EnsureConfigEntry(4, terminatingBar))

		idx, gs, err := s.GatewayServices(wsFoo, "gateway", &fooMeta)
		require.NoError(t, err)
		require.Equal(t, idx, uint64(4))

		expect := structs.GatewayServices{
			{
				Gateway:     structs.NewServiceName("gateway", &fooMeta),
				Service:     structs.NewServiceName("web", &fooMeta),
				GatewayKind: structs.ServiceKindTerminatingGateway,
				RaftIndex: structs.RaftIndex{
					CreateIndex: 3,
					ModifyIndex: 3,
				},
			},
		}
		require.Equal(t, expect, gs)

		idx, gs, err = s.GatewayServices(wsBar, "gateway", &barMeta)
		require.NoError(t, err)
		require.Equal(t, idx, uint64(4))

		expect = structs.GatewayServices{
			{
				Gateway:     structs.NewServiceName("gateway", &barMeta),
				Service:     structs.NewServiceName("web", &barMeta),
				GatewayKind: structs.ServiceKindTerminatingGateway,
				RaftIndex: structs.RaftIndex{
					CreateIndex: 4,
					ModifyIndex: 4,
				},
			},
		}
		require.Equal(t, expect, gs)
	})

	t.Run("truncation in single namespace", func(t *testing.T) {
		terminatingFoo := &structs.TerminatingGatewayConfigEntry{
			Kind:           structs.TerminatingGateway,
			Name:           "gateway",
			EnterpriseMeta: fooMeta,
			Services:       []structs.LinkedService{},
		}
		require.NoError(t, terminatingFoo.Normalize())
		require.NoError(t, s.EnsureConfigEntry(5, terminatingFoo))

		// Only gateway in namespace foo was updated
		require.True(t, watchFired(wsFoo))
		require.False(t, watchFired(wsBar))

		// association in foo namespace should have been truncated
		wsFoo = memdb.NewWatchSet()
		idx, gs, err := s.GatewayServices(wsFoo, "gateway", &fooMeta)
		require.NoError(t, err)
		require.Equal(t, idx, uint64(5))
		require.Len(t, gs, 0)

		// bar namespace should not have been affected
		wsBar = memdb.NewWatchSet()
		idx, gs, err = s.GatewayServices(wsBar, "gateway", &barMeta)
		require.NoError(t, err)
		require.Equal(t, idx, uint64(5))

		expect := structs.GatewayServices{
			{
				Gateway:     structs.NewServiceName("gateway", &barMeta),
				Service:     structs.NewServiceName("web", &barMeta),
				GatewayKind: structs.ServiceKindTerminatingGateway,
				RaftIndex: structs.RaftIndex{
					CreateIndex: 4,
					ModifyIndex: 4,
				},
			},
		}
		require.Equal(t, expect, gs)
	})

	t.Run("wildcard service name", func(t *testing.T) {
		terminatingFoo := &structs.TerminatingGatewayConfigEntry{
			Kind:           structs.TerminatingGateway,
			Name:           "gateway",
			EnterpriseMeta: fooMeta,
			Services: []structs.LinkedService{
				{
					Name: "*",
				},
			},
		}
		require.NoError(t, terminatingFoo.Normalize())
		require.NoError(t, s.EnsureConfigEntry(6, terminatingFoo))

		// Only gateway in namespace foo was updated
		require.True(t, watchFired(wsFoo))
		require.False(t, watchFired(wsBar))

		// these should not be any services since none are registered
		wsFoo = memdb.NewWatchSet()
		idx, gs, err := s.GatewayServices(wsFoo, "gateway", &fooMeta)
		require.NoError(t, err)
		require.Equal(t, idx, uint64(6))
		require.Len(t, gs, 0)

		// Register a service covered by wildcard in foo ns
		redisReq := &structs.RegisterRequest{
			Node: "test-node",
			Service: &structs.NodeService{
				ID:             "redis",
				Service:        "redis",
				Port:           8080,
				Address:        "198.18.0.2",
				EnterpriseMeta: fooMeta,
			},
		}
		require.NoError(t, s.EnsureRegistration(7, redisReq))

		// Only gateway in namespace foo was updated
		require.True(t, watchFired(wsFoo))
		require.False(t, watchFired(wsBar))

		// since redis was registered in foo, its mapping should be returned
		wsFoo = memdb.NewWatchSet()
		idx, gs, err = s.GatewayServices(wsFoo, "gateway", &fooMeta)
		require.NoError(t, err)
		require.Equal(t, idx, uint64(7))

		expect := structs.GatewayServices{
			{
				Gateway:     structs.NewServiceName("gateway", &fooMeta),
				Service:     structs.NewServiceName("redis", &fooMeta),
				GatewayKind: structs.ServiceKindTerminatingGateway,
				RaftIndex: structs.RaftIndex{
					CreateIndex: 7,
					ModifyIndex: 7,
				},
				FromWildcard: true,
			},
		}
		require.Equal(t, expect, gs)

		// register a service not covered by wildcard (not in foo namespace)
		mysqlReq := &structs.RegisterRequest{
			Node: "test-node",
			Service: &structs.NodeService{
				ID:             "mysql",
				Service:        "mysql",
				Port:           8080,
				Address:        "198.18.0.2",
				EnterpriseMeta: barMeta,
			},
		}
		require.NoError(t, s.EnsureRegistration(8, mysqlReq))

		// Neither gateway should have been updated
		require.False(t, watchFired(wsFoo))
		require.False(t, watchFired(wsBar))

		// since mysql is not covered by the wildcard the response should not have changed
		idx, gs, err = s.GatewayServices(wsFoo, "gateway", &fooMeta)
		require.NoError(t, err)
		require.Equal(t, idx, uint64(7))
		require.Equal(t, expect, gs)

		// delete service covered by wildcard
		require.NoError(t, s.DeleteService(9, "test-node", "redis", &fooMeta))

		// only gateway in namespace foo was updated
		require.True(t, watchFired(wsFoo))
		require.False(t, watchFired(wsBar))

		// associations for gateway in foo should have been truncated
		idx, gs, err = s.GatewayServices(wsFoo, "gateway", &fooMeta)
		require.NoError(t, err)
		require.Equal(t, idx, uint64(9))
		require.Len(t, gs, 0)

		// gateway in namespace bar should still have original mapping
		idx, gs, err = s.GatewayServices(wsBar, "gateway", &barMeta)
		require.NoError(t, err)
		require.Equal(t, idx, uint64(9))

		expect = structs.GatewayServices{
			{
				Gateway:     structs.NewServiceName("gateway", &barMeta),
				Service:     structs.NewServiceName("web", &barMeta),
				GatewayKind: structs.ServiceKindTerminatingGateway,
				RaftIndex: structs.RaftIndex{
					CreateIndex: 4,
					ModifyIndex: 4,
				},
			},
		}
		require.Equal(t, expect, gs)
	})
}

func TestStateStore_Enterprise_Catalog_IngressGatewayServices(t *testing.T) {
	maybeSkipEntTest(t)
	t.Parallel()

	s := testStateStore(t)
	require.NoError(t, s.PartitionWrite(0, &pbpartition.AdminPartition{Name: "foo"}))
	require.NoError(t, s.PartitionWrite(1, &pbpartition.AdminPartition{Name: "bar"}))
	require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo", Partition: "foo"}, true))
	require.NoError(t, s.NamespaceWrite(3, &pbnamespace.Namespace{Name: "bar", Partition: "bar"}, true))

	fooMeta := structs.EnterpriseMeta{Partition: "foo", Namespace: "foo"}
	wsFoo := memdb.NewWatchSet()

	barMeta := structs.EnterpriseMeta{Partition: "bar", Namespace: "bar"}
	wsBar := memdb.NewWatchSet()

	t.Run("namespaced access to gateways", func(t *testing.T) {
		ingressFoo := &structs.IngressGatewayConfigEntry{
			Kind:           structs.IngressGateway,
			Name:           "gateway",
			EnterpriseMeta: fooMeta,
			Listeners: []structs.IngressListener{
				{
					Services: []structs.IngressService{
						{
							Name: "web",
						},
					},
				},
			},
		}
		require.NoError(t, ingressFoo.Normalize())
		require.NoError(t, s.EnsureConfigEntry(3, ingressFoo))

		ingressBar := &structs.IngressGatewayConfigEntry{
			Kind:           structs.IngressGateway,
			Name:           "gateway",
			EnterpriseMeta: barMeta,
			Listeners: []structs.IngressListener{
				{
					Services: []structs.IngressService{
						{
							Name: "web",
						},
					},
				},
			},
		}
		require.NoError(t, ingressBar.Normalize())
		require.NoError(t, s.EnsureConfigEntry(4, ingressBar))

		idx, gs, err := s.GatewayServices(wsFoo, "gateway", &fooMeta)
		require.NoError(t, err)
		require.Equal(t, idx, uint64(4))

		expect := structs.GatewayServices{
			{
				Gateway:     structs.NewServiceName("gateway", &fooMeta),
				Service:     structs.NewServiceName("web", &fooMeta),
				GatewayKind: structs.ServiceKindIngressGateway,
				Protocol:    "tcp",
				RaftIndex: structs.RaftIndex{
					CreateIndex: 3,
					ModifyIndex: 3,
				},
			},
		}
		require.Equal(t, expect, gs)

		idx, gs, err = s.GatewayServices(wsBar, "gateway", &barMeta)
		require.NoError(t, err)
		require.Equal(t, idx, uint64(4))

		expect = structs.GatewayServices{
			{
				Gateway:     structs.NewServiceName("gateway", &barMeta),
				Service:     structs.NewServiceName("web", &barMeta),
				GatewayKind: structs.ServiceKindIngressGateway,
				Protocol:    "tcp",
				RaftIndex: structs.RaftIndex{
					CreateIndex: 4,
					ModifyIndex: 4,
				},
			},
		}
		require.Equal(t, expect, gs)
	})

	t.Run("truncation in single namespace", func(t *testing.T) {
		ingressFoo := &structs.IngressGatewayConfigEntry{
			Kind:           structs.IngressGateway,
			Name:           "gateway",
			EnterpriseMeta: fooMeta,
			Listeners:      []structs.IngressListener{},
		}
		require.NoError(t, ingressFoo.Normalize())
		require.NoError(t, s.EnsureConfigEntry(5, ingressFoo))

		// Only gateway in namespace foo was updated
		require.True(t, watchFired(wsFoo))
		require.False(t, watchFired(wsBar))

		// association in foo namespace should have been truncated
		wsFoo = memdb.NewWatchSet()
		idx, gs, err := s.GatewayServices(wsFoo, "gateway", &fooMeta)
		require.NoError(t, err)
		require.Equal(t, idx, uint64(5))
		require.Len(t, gs, 0)

		// bar namespace should not have been affected
		wsBar = memdb.NewWatchSet()
		idx, gs, err = s.GatewayServices(wsBar, "gateway", &barMeta)
		require.NoError(t, err)
		require.Equal(t, idx, uint64(5))

		expect := structs.GatewayServices{
			{
				Gateway:     structs.NewServiceName("gateway", &barMeta),
				Service:     structs.NewServiceName("web", &barMeta),
				GatewayKind: structs.ServiceKindIngressGateway,
				Protocol:    "tcp",
				RaftIndex: structs.RaftIndex{
					CreateIndex: 4,
					ModifyIndex: 4,
				},
			},
		}
		require.Equal(t, expect, gs)
	})

	t.Run("wildcard service name", func(t *testing.T) {
		ingressFoo := &structs.IngressGatewayConfigEntry{
			Kind:           structs.IngressGateway,
			Name:           "gateway",
			EnterpriseMeta: fooMeta,
			Listeners: []structs.IngressListener{
				{
					Services: []structs.IngressService{
						{
							Name: "*",
						},
					},
				},
			},
		}
		require.NoError(t, ingressFoo.Normalize())
		require.NoError(t, s.EnsureConfigEntry(6, ingressFoo))

		// Only gateway in namespace foo was updated
		require.True(t, watchFired(wsFoo))
		require.False(t, watchFired(wsBar))

		// these should not be any services since none are registered
		wsFoo = memdb.NewWatchSet()
		idx, gs, err := s.GatewayServices(wsFoo, "gateway", &fooMeta)
		require.NoError(t, err)
		require.Equal(t, idx, uint64(6))
		require.Len(t, gs, 0)

		// Register a service covered by wildcard in foo ns
		redisReq := &structs.RegisterRequest{
			Node: "test-node",
			Service: &structs.NodeService{
				ID:             "redis",
				Service:        "redis",
				Port:           8080,
				Address:        "198.18.0.2",
				EnterpriseMeta: fooMeta,
			},
		}
		require.NoError(t, s.EnsureRegistration(7, redisReq))

		// Only gateway in namespace foo was updated
		require.True(t, watchFired(wsFoo))
		require.False(t, watchFired(wsBar))

		// since redis was registered in foo, its mapping should be returned
		wsFoo = memdb.NewWatchSet()
		idx, gs, err = s.GatewayServices(wsFoo, "gateway", &fooMeta)
		require.NoError(t, err)
		require.Equal(t, idx, uint64(7))

		expect := structs.GatewayServices{
			{
				Gateway:     structs.NewServiceName("gateway", &fooMeta),
				Service:     structs.NewServiceName("redis", &fooMeta),
				GatewayKind: structs.ServiceKindIngressGateway,
				Protocol:    "tcp",
				RaftIndex: structs.RaftIndex{
					CreateIndex: 7,
					ModifyIndex: 7,
				},
				FromWildcard: true,
			},
		}
		require.Equal(t, expect, gs)

		// register a service not covered by wildcard (not in foo namespace)
		mysqlReq := &structs.RegisterRequest{
			Node: "test-node",
			Service: &structs.NodeService{
				ID:             "mysql",
				Service:        "mysql",
				Port:           8080,
				Address:        "198.18.0.2",
				EnterpriseMeta: barMeta,
			},
		}
		require.NoError(t, s.EnsureRegistration(8, mysqlReq))

		// Neither gateway should have been updated
		require.False(t, watchFired(wsFoo))
		require.False(t, watchFired(wsBar))

		// since mysql is not covered by the wildcard the response should not have changed
		idx, gs, err = s.GatewayServices(wsFoo, "gateway", &fooMeta)
		require.NoError(t, err)
		require.Equal(t, idx, uint64(7))
		require.Equal(t, expect, gs)

		// delete service covered by wildcard
		require.NoError(t, s.DeleteService(9, "test-node", "redis", &fooMeta))

		// only gateway in namespace foo was updated
		require.True(t, watchFired(wsFoo))
		require.False(t, watchFired(wsBar))

		// associations for gateway in foo should have been truncated
		idx, gs, err = s.GatewayServices(wsFoo, "gateway", &fooMeta)
		require.NoError(t, err)
		require.Equal(t, idx, uint64(9))
		require.Len(t, gs, 0)

		// gateway in namespace bar should still have original mapping
		idx, gs, err = s.GatewayServices(wsBar, "gateway", &barMeta)
		require.NoError(t, err)
		require.Equal(t, idx, uint64(9))

		expect = structs.GatewayServices{
			{
				Gateway:     structs.NewServiceName("gateway", &barMeta),
				Service:     structs.NewServiceName("web", &barMeta),
				GatewayKind: structs.ServiceKindIngressGateway,
				Protocol:    "tcp",
				RaftIndex: structs.RaftIndex{
					CreateIndex: 4,
					ModifyIndex: 4,
				},
			},
		}
		require.Equal(t, expect, gs)
	})
}

func TestStateStore_Enterprise_Catalog_CheckConnectServiceNodes_Terminating(t *testing.T) {
	maybeSkipEntTest(t)
	t.Parallel()

	s := testStateStore(t)
	require.NoError(t, s.NamespaceWrite(1, &pbnamespace.Namespace{Name: "foo"}, true))
	require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "bar"}, true))

	defaultMeta := *structs.DefaultEnterpriseMetaInDefaultPartition()
	fooMeta := structs.EnterpriseMeta{Namespace: "foo"}
	barMeta := structs.EnterpriseMeta{Namespace: "bar"}

	// Register east terminating gateway nodes
	// East gateway is associated with mysql in foo namespace
	// Also add config entry for west gateway associating it with mysql in bar namespace
	{
		require.NoError(t, s.EnsureNode(3, &structs.Node{Node: "east-node", Address: "127.0.0.1"}))
		require.NoError(t, s.EnsureService(4, "east-node", &structs.NodeService{
			ID:             "gateway-east",
			Service:        "gateway-east",
			Port:           8443,
			Address:        "198.18.0.3",
			EnterpriseMeta: defaultMeta,
		}))
		testRegisterCheck(t, s, 5, "east-node", "gateway-east", "east-gw-check", api.HealthPassing)

		eastConfig := &structs.TerminatingGatewayConfigEntry{
			Kind:           structs.TerminatingGateway,
			Name:           "gateway-east",
			EnterpriseMeta: defaultMeta,
			Services: []structs.LinkedService{
				{
					Name:           "mysql",
					EnterpriseMeta: fooMeta,
				},
			},
		}
		require.NoError(t, eastConfig.Normalize())
		require.NoError(t, s.EnsureConfigEntry(6, eastConfig))

		terminatingWest := &structs.TerminatingGatewayConfigEntry{
			Kind:           structs.TerminatingGateway,
			Name:           "gateway-west",
			EnterpriseMeta: defaultMeta,
			Services: []structs.LinkedService{
				{
					Name:           "mysql",
					EnterpriseMeta: barMeta,
				},
			},
		}
		require.NoError(t, terminatingWest.Normalize())
		require.NoError(t, s.EnsureConfigEntry(7, terminatingWest))
	}

	// Register the associated typical services in each namespace
	{
		mysqlFoo := &structs.RegisterRequest{
			Node: "test-node",
			Service: &structs.NodeService{
				ID:             "mysql",
				Service:        "mysql",
				Port:           8080,
				Address:        "198.18.0.2",
				EnterpriseMeta: fooMeta,
			},
		}
		require.NoError(t, s.EnsureRegistration(8, mysqlFoo))

		mysqlBar := &structs.RegisterRequest{
			Node: "test-node",
			Service: &structs.NodeService{
				ID:             "mysql",
				Service:        "mysql",
				Port:           8080,
				Address:        "198.18.0.2",
				EnterpriseMeta: barMeta,
			},
		}
		require.NoError(t, s.EnsureRegistration(9, mysqlBar))
	}

	wsFoo := memdb.NewWatchSet()
	wsBar := memdb.NewWatchSet()

	t.Run("namespaced service query", func(t *testing.T) {
		wsFoo = memdb.NewWatchSet()
		idx, nodes, err := s.CheckConnectServiceNodes(wsFoo, "mysql", &fooMeta)
		require.NoError(t, err)
		require.Equal(t, uint64(6), idx)

		require.Len(t, nodes, 1)
		require.Equal(t, "east-node", nodes[0].Node.Node)
		require.Equal(t, "gateway-east", nodes[0].Service.ID)
		require.Equal(t, types.CheckID("east-gw-check"), nodes[0].Checks[0].CheckID)

		wsBar = memdb.NewWatchSet()
		idx, nodes, err = s.CheckConnectServiceNodes(wsBar, "mysql", &barMeta)
		require.NoError(t, err)
		require.Equal(t, uint64(9), idx)
		require.Len(t, nodes, 0)
	})

	t.Run("namespaced gateway registration", func(t *testing.T) {
		require.NoError(t, s.EnsureNode(10, &structs.Node{Node: "west-node", Address: "127.0.0.1"}))
		require.NoError(t, s.EnsureService(11, "west-node", &structs.NodeService{
			ID:             "gateway-west",
			Service:        "gateway-west",
			Port:           8443,
			Address:        "198.18.0.4",
			EnterpriseMeta: defaultMeta,
		}))
		testRegisterCheck(t, s, 12, "west-node", "gateway-west", "west-gw-check", api.HealthPassing)

		// only service in ns bar was associated with new gateway
		require.False(t, watchFired(wsFoo))
		require.True(t, watchFired(wsBar))

		// bar namespace should contain new gateway
		wsBar = memdb.NewWatchSet()
		idx, nodes, err := s.CheckConnectServiceNodes(wsBar, "mysql", &barMeta)
		require.NoError(t, err)
		require.Equal(t, uint64(12), idx)

		require.Len(t, nodes, 1)
		require.Equal(t, "west-node", nodes[0].Node.Node)
		require.Equal(t, "gateway-west", nodes[0].Service.ID)
		require.Equal(t, types.CheckID("west-gw-check"), nodes[0].Checks[0].CheckID)

		// foo namespace should not have been affected
		idx, nodes, err = s.CheckConnectServiceNodes(wsFoo, "mysql", &fooMeta)
		require.NoError(t, err)
		require.Equal(t, uint64(6), idx)

		require.Len(t, nodes, 1)
		require.Equal(t, "east-node", nodes[0].Node.Node)
		require.Equal(t, "gateway-east", nodes[0].Service.ID)
		require.Equal(t, types.CheckID("east-gw-check"), nodes[0].Checks[0].CheckID)
	})

	t.Run("namespaced gateway deletion", func(t *testing.T) {
		require.NoError(t, s.DeleteService(13, "east-node", "gateway-east", &defaultMeta))

		// only service in ns foo was associated with deleted gateway
		require.True(t, watchFired(wsFoo))
		require.False(t, watchFired(wsBar))

		// no connect nodes should be available for foo/mysql after gateway deregistration
		wsFoo = memdb.NewWatchSet()
		idx, nodes, err := s.CheckConnectServiceNodes(wsFoo, "mysql", &fooMeta)
		require.NoError(t, err)
		require.Equal(t, uint64(13), idx)
		require.Len(t, nodes, 0)

		// bar namespace should not have been affected
		idx, nodes, err = s.CheckConnectServiceNodes(wsBar, "mysql", &barMeta)
		require.NoError(t, err)
		require.Equal(t, uint64(12), idx)

		require.Len(t, nodes, 1)
		require.Equal(t, "west-node", nodes[0].Node.Node)
		require.Equal(t, "gateway-west", nodes[0].Service.ID)
		require.Equal(t, types.CheckID("west-gw-check"), nodes[0].Checks[0].CheckID)
	})
}

func TestStateStore_Enterprise_Catalog_ServiceNodes_Terminating(t *testing.T) {
	maybeSkipEntTest(t)
	t.Parallel()

	s := testStateStore(t)
	require.NoError(t, s.NamespaceWrite(1, &pbnamespace.Namespace{Name: "foo"}, true))
	require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "bar"}, true))

	defaultMeta := *structs.DefaultEnterpriseMetaInDefaultPartition()
	fooMeta := structs.EnterpriseMeta{Namespace: "foo"}
	barMeta := structs.EnterpriseMeta{Namespace: "bar"}

	// Register east terminating gateway nodes
	// East gateway is associated with mysql in foo namespace
	// Also add config entry for west gateway associating it with mysql in bar namespace
	{
		require.NoError(t, s.EnsureNode(3, &structs.Node{Node: "east-node", Address: "127.0.0.1"}))
		require.NoError(t, s.EnsureService(4, "east-node", &structs.NodeService{
			ID:             "gateway-east",
			Service:        "gateway-east",
			Port:           8443,
			Address:        "198.18.0.3",
			EnterpriseMeta: defaultMeta,
		}))
		testRegisterCheck(t, s, 5, "east-node", "gateway-east", "east-gw-check", api.HealthPassing)

		eastConfig := &structs.TerminatingGatewayConfigEntry{
			Kind:           structs.TerminatingGateway,
			Name:           "gateway-east",
			EnterpriseMeta: defaultMeta,
			Services: []structs.LinkedService{
				{
					Name:           "mysql",
					EnterpriseMeta: fooMeta,
				},
			},
		}
		require.NoError(t, eastConfig.Normalize())
		require.NoError(t, s.EnsureConfigEntry(6, eastConfig))

		terminatingWest := &structs.TerminatingGatewayConfigEntry{
			Kind:           structs.TerminatingGateway,
			Name:           "gateway-west",
			EnterpriseMeta: defaultMeta,
			Services: []structs.LinkedService{
				{
					Name:           "mysql",
					EnterpriseMeta: barMeta,
				},
			},
		}
		require.NoError(t, terminatingWest.Normalize())
		require.NoError(t, s.EnsureConfigEntry(7, terminatingWest))
	}

	// Register the associated typical services in each namespace
	{
		mysqlFoo := &structs.RegisterRequest{
			Node: "test-node",
			Service: &structs.NodeService{
				ID:             "mysql",
				Service:        "mysql",
				Port:           8080,
				Address:        "198.18.0.2",
				EnterpriseMeta: fooMeta,
			},
		}
		require.NoError(t, s.EnsureRegistration(8, mysqlFoo))

		mysqlBar := &structs.RegisterRequest{
			Node: "test-node",
			Service: &structs.NodeService{
				ID:             "mysql",
				Service:        "mysql",
				Port:           8080,
				Address:        "198.18.0.2",
				EnterpriseMeta: barMeta,
			},
		}
		require.NoError(t, s.EnsureRegistration(9, mysqlBar))
	}

	wsFoo := memdb.NewWatchSet()
	wsBar := memdb.NewWatchSet()

	t.Run("namespaced service query", func(t *testing.T) {
		wsFoo = memdb.NewWatchSet()
		idx, nodes, err := s.ConnectServiceNodes(wsFoo, "mysql", &fooMeta)
		require.NoError(t, err)
		require.Equal(t, uint64(8), idx)

		require.Len(t, nodes, 1)
		require.Equal(t, "east-node", nodes[0].Node)
		require.Equal(t, "gateway-east", nodes[0].ServiceID)

		wsBar = memdb.NewWatchSet()
		idx, nodes, err = s.ConnectServiceNodes(wsBar, "mysql", &barMeta)
		require.NoError(t, err)
		require.Equal(t, uint64(9), idx)
		require.Len(t, nodes, 0)
	})

	t.Run("namespaced gateway registration", func(t *testing.T) {
		require.NoError(t, s.EnsureNode(10, &structs.Node{Node: "west-node", Address: "127.0.0.1"}))
		require.NoError(t, s.EnsureService(11, "west-node", &structs.NodeService{
			ID:             "gateway-west",
			Service:        "gateway-west",
			Port:           8443,
			Address:        "198.18.0.4",
			EnterpriseMeta: defaultMeta,
		}))
		testRegisterCheck(t, s, 12, "west-node", "gateway-west", "west-gw-check", api.HealthPassing)

		// only service in ns bar was associated with new gateway
		require.False(t, watchFired(wsFoo))
		require.True(t, watchFired(wsBar))

		// bar namespace should contain new gateway
		wsBar = memdb.NewWatchSet()
		idx, nodes, err := s.ConnectServiceNodes(wsBar, "mysql", &barMeta)
		require.NoError(t, err)
		require.Equal(t, uint64(12), idx)

		require.Len(t, nodes, 1)
		require.Equal(t, "west-node", nodes[0].Node)
		require.Equal(t, "gateway-west", nodes[0].ServiceID)

		// foo namespace should not have been affected
		idx, nodes, err = s.ConnectServiceNodes(wsFoo, "mysql", &fooMeta)
		require.NoError(t, err)
		require.Equal(t, uint64(8), idx)

		require.Len(t, nodes, 1)
		require.Equal(t, "east-node", nodes[0].Node)
		require.Equal(t, "gateway-east", nodes[0].ServiceID)
	})

	t.Run("namespaced gateway deletion", func(t *testing.T) {
		require.NoError(t, s.DeleteService(13, "east-node", "gateway-east", &defaultMeta))

		// only service in ns foo was associated with deleted gateway
		require.True(t, watchFired(wsFoo))
		require.False(t, watchFired(wsBar))

		// no connect nodes should be available for foo/mysql after gateway deregistration
		wsFoo = memdb.NewWatchSet()
		idx, nodes, err := s.ConnectServiceNodes(wsFoo, "mysql", &fooMeta)
		require.NoError(t, err)
		require.Equal(t, uint64(13), idx)
		require.Len(t, nodes, 0)

		// bar namespace should not have been affected
		idx, nodes, err = s.ConnectServiceNodes(wsBar, "mysql", &barMeta)
		require.NoError(t, err)
		require.Equal(t, uint64(12), idx)

		require.Len(t, nodes, 1)
		require.Equal(t, "west-node", nodes[0].Node)
		require.Equal(t, "gateway-west", nodes[0].ServiceID)
	})
}

func TestStateStore_Enterprise_Catalog_CheckIngressServiceNodes(t *testing.T) {
	maybeSkipEntTest(t)
	t.Parallel()

	s := testStateStore(t)
	require.NoError(t, s.NamespaceWrite(1, &pbnamespace.Namespace{Name: "foo"}, true))
	require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "bar"}, true))

	defaultMeta := *structs.DefaultEnterpriseMetaInDefaultPartition()
	fooMeta := structs.EnterpriseMeta{Namespace: "foo"}
	barMeta := structs.EnterpriseMeta{Namespace: "bar"}

	// Register east ingress gateway nodes
	// East gateway is associated with mysql in foo namespace
	// Also add config entry for west gateway associating it with mysql in bar namespace
	{
		require.NoError(t, s.EnsureNode(3, &structs.Node{Node: "east-node", Address: "127.0.0.1"}))
		require.NoError(t, s.EnsureService(4, "east-node", &structs.NodeService{
			ID:             "gateway-east",
			Service:        "gateway-east",
			Port:           8443,
			Address:        "198.18.0.3",
			EnterpriseMeta: defaultMeta,
		}))
		testRegisterCheck(t, s, 5, "east-node", "gateway-east", "east-gw-check", api.HealthPassing)

		eastConfig := &structs.IngressGatewayConfigEntry{
			Kind:           structs.IngressGateway,
			Name:           "gateway-east",
			EnterpriseMeta: defaultMeta,
			Listeners: []structs.IngressListener{
				{
					Services: []structs.IngressService{
						{
							Name:           "mysql",
							EnterpriseMeta: fooMeta,
						},
					},
				},
			},
		}
		require.NoError(t, eastConfig.Normalize())
		require.NoError(t, s.EnsureConfigEntry(6, eastConfig))

		ingressWest := &structs.IngressGatewayConfigEntry{
			Kind:           structs.IngressGateway,
			Name:           "gateway-west",
			EnterpriseMeta: defaultMeta,
			Listeners: []structs.IngressListener{
				{
					Services: []structs.IngressService{
						{
							Name:           "mysql",
							EnterpriseMeta: barMeta,
						},
					},
				},
			},
		}
		require.NoError(t, ingressWest.Normalize())
		require.NoError(t, s.EnsureConfigEntry(7, ingressWest))
	}

	// Register the associated typical services in each namespace
	{
		mysqlFoo := &structs.RegisterRequest{
			Node: "test-node",
			Service: &structs.NodeService{
				ID:             "mysql",
				Service:        "mysql",
				Port:           8080,
				Address:        "198.18.0.2",
				EnterpriseMeta: fooMeta,
			},
		}
		require.NoError(t, s.EnsureRegistration(8, mysqlFoo))

		mysqlBar := &structs.RegisterRequest{
			Node: "test-node",
			Service: &structs.NodeService{
				ID:             "mysql",
				Service:        "mysql",
				Port:           8080,
				Address:        "198.18.0.2",
				EnterpriseMeta: barMeta,
			},
		}
		require.NoError(t, s.EnsureRegistration(9, mysqlBar))
	}

	wsFoo := memdb.NewWatchSet()
	wsBar := memdb.NewWatchSet()

	t.Run("namespaced service query", func(t *testing.T) {
		wsFoo = memdb.NewWatchSet()
		idx, nodes, err := s.CheckIngressServiceNodes(wsFoo, "mysql", &fooMeta)
		require.NoError(t, err)
		require.Equal(t, uint64(6), idx)

		require.Len(t, nodes, 1)
		require.Equal(t, "east-node", nodes[0].Node.Node)
		require.Equal(t, "gateway-east", nodes[0].Service.ID)

		wsBar = memdb.NewWatchSet()
		idx, nodes, err = s.CheckIngressServiceNodes(wsBar, "mysql", &barMeta)
		require.NoError(t, err)
		require.Equal(t, uint64(8), idx)
		require.Len(t, nodes, 0)
	})

	t.Run("namespaced gateway registration", func(t *testing.T) {
		require.NoError(t, s.EnsureNode(10, &structs.Node{Node: "west-node", Address: "127.0.0.1"}))
		require.NoError(t, s.EnsureService(11, "west-node", &structs.NodeService{
			ID:             "gateway-west",
			Service:        "gateway-west",
			Port:           8443,
			Address:        "198.18.0.4",
			EnterpriseMeta: defaultMeta,
		}))
		testRegisterCheck(t, s, 12, "west-node", "gateway-west", "west-gw-check", api.HealthPassing)

		// only service in ns bar was associated with new gateway
		require.False(t, watchFired(wsFoo))
		require.True(t, watchFired(wsBar))

		// bar namespace should contain new gateway
		wsBar = memdb.NewWatchSet()
		idx, nodes, err := s.CheckIngressServiceNodes(wsBar, "mysql", &barMeta)
		require.NoError(t, err)
		require.Equal(t, uint64(12), idx)

		require.Len(t, nodes, 1)
		require.Equal(t, "west-node", nodes[0].Node.Node)
		require.Equal(t, "gateway-west", nodes[0].Service.ID)

		// foo namespace should not have been affected
		idx, nodes, err = s.CheckIngressServiceNodes(wsFoo, "mysql", &fooMeta)
		require.NoError(t, err)
		require.Equal(t, uint64(6), idx)

		require.Len(t, nodes, 1)
		require.Equal(t, "east-node", nodes[0].Node.Node)
		require.Equal(t, "gateway-east", nodes[0].Service.ID)
	})

	t.Run("namespaced gateway deletion", func(t *testing.T) {
		require.NoError(t, s.DeleteService(13, "east-node", "gateway-east", &defaultMeta))

		// only service in ns foo was associated with deleted gateway
		require.True(t, watchFired(wsFoo))
		require.False(t, watchFired(wsBar))

		// no connect nodes should be available for foo/mysql after gateway deregistration
		wsFoo = memdb.NewWatchSet()
		idx, nodes, err := s.CheckIngressServiceNodes(wsFoo, "mysql", &fooMeta)
		require.NoError(t, err)
		require.Equal(t, uint64(13), idx)
		require.Len(t, nodes, 0)

		// bar namespace should not have been affected
		idx, nodes, err = s.CheckIngressServiceNodes(wsBar, "mysql", &barMeta)
		require.NoError(t, err)
		require.Equal(t, uint64(12), idx)

		require.Len(t, nodes, 1)
		require.Equal(t, "west-node", nodes[0].Node.Node)
		require.Equal(t, "gateway-west", nodes[0].Service.ID)
	})
}
