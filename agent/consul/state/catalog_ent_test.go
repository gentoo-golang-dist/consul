// +build consulent

package state

import (
	"testing"

	"github.com/hashicorp/consul/agent/agentpb"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/stretchr/testify/require"
)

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
		require.NoError(t, s.NamespaceWrite(2, &agentpb.Namespace{Name: "foo"}, true))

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
		require.NoError(t, s.NamespaceWrite(2, &agentpb.Namespace{Name: "foo"}, true))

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
		require.NoError(t, s.NamespaceWrite(2, &agentpb.Namespace{Name: "foo"}, true))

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
		require.NoError(t, s.NamespaceWrite(2, &agentpb.Namespace{Name: "foo"}, true))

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
		require.NoError(t, s.NamespaceWrite(2, &agentpb.Namespace{Name: "foo"}, true))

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
		require.NoError(t, s.NamespaceWrite(2, &agentpb.Namespace{Name: "foo"}, true))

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
		require.NoError(t, s.NamespaceWrite(2, &agentpb.Namespace{Name: "foo"}, true))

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
		require.NoError(t, s.NamespaceWrite(2, &agentpb.Namespace{Name: "foo"}, true))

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
		require.NoError(t, s.NamespaceWrite(2, &agentpb.Namespace{Name: "foo"}, true))
		require.NoError(t, s.NamespaceWrite(2, &agentpb.Namespace{Name: "bar"}, true))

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
		require.NoError(t, s.NamespaceWrite(2, &agentpb.Namespace{Name: "foo"}, true))

		nodeID := makeRandomNodeID(t)
		req := &structs.RegisterRequest{
			ID:             nodeID,
			Node:           "node1",
			Address:        "1.2.3.4",
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
		}

		meta, err := s.ValidateRegisterRequest(req)
		require.NoError(t, err)
		require.Equal(t, structs.DefaultEnterpriseMeta(), meta)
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
		require.NoError(t, s.NamespaceWrite(2, &agentpb.Namespace{Name: "foo"}, true))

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
		require.NoError(t, s.NamespaceWrite(2, &agentpb.Namespace{Name: "foo"}, true))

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
		require.NoError(t, s.NamespaceWrite(2, &agentpb.Namespace{Name: "foo"}, true))
		require.NoError(t, s.NamespaceWrite(2, &agentpb.Namespace{Name: "bar"}, true))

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
		require.NoError(t, s.NamespaceWrite(2, &agentpb.Namespace{Name: "foo"}, true))
		require.NoError(t, s.NamespaceWrite(2, &agentpb.Namespace{Name: "bar"}, true))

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
		require.NoError(t, s.NamespaceWrite(2, &agentpb.Namespace{Name: "foo"}, true))
		require.NoError(t, s.NamespaceWrite(2, &agentpb.Namespace{Name: "bar"}, true))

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
		// TODO (state store) TODO (catalog) - should we update the index table even for an identical
		// check registration. We don't do this for services and when the check is the same we
		// also do not update the service indexing.
		require.Equal(t, uint64(11), idx)

		// this index is not updated when a check is reregistered without modifications
		require.Equal(t, uint64(10), maxIndexTxn(tx, "namespace.foo:service.web"), "index namespace.foo:service.web has the wrong value")

		// TODO (state store) TODO (catalog) - probably these indexes shouldn't be updated just like
		// the associated services index isn't being updated.
		for _, index := range []string{"checks", "namespace.foo:checks"} {
			require.Equal(t, uint64(11), maxIndexTxn(tx, index), "index %s has the wrong value", index)
		}
	})
}

func TestStateStore_Enterprise_Catalog_DeleteNode(t *testing.T) {
	maybeSkipEntTest(t)
	t.Parallel()

	t.Run("service-indexing", func(t *testing.T) {
		t.Parallel()

		s := testStateStore(t)
		require.NoError(t, s.NamespaceWrite(2, &agentpb.Namespace{Name: "foo"}, true))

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

		require.NoError(t, s.DeleteNode(20, "node1"))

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
		require.NoError(t, s.NamespaceWrite(2, &agentpb.Namespace{Name: "foo"}, true))
		require.NoError(t, s.NamespaceWrite(2, &agentpb.Namespace{Name: "bar"}, true))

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

		require.NoError(t, s.DeleteNode(20, "node1"))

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
