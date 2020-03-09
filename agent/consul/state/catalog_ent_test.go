// +build consulent

package state

import (
	"testing"

	"github.com/hashicorp/consul/agent/agentpb"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/types"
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

func TestStateStore_Enterprise_Catalog_DeleteService(t *testing.T) {
	maybeSkipEntTest(t)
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
// Resource  | Name                  | Index     | Other Information
// ----------+-----------------------+-----------+---------------------------
// Namespace | foo                   | index     |
// Namespace | bar                   | index + 1 |
// Node      | test-node             | index + 2 | Address 198.18.0.1 Meta "test-meta" = "yes"
// Check     | test-node-chk         | index + 2 |
// Service   | foo/redis             | index + 3 | Registered on "test-node"
// Check     | foo/redis-chk         | index + 3 | Registered on "test-node"
// Service   | bar/redis             | index + 4 | Registered on "test-node"
// Check     | bar/redis-chk         | index + 4 | Registered on "test-node"
// Service   | foo/api               | index + 5 | Registered on "test-node", Tag: "connect"
// Check     | foo/api-chk           | index + 5 | Registered on "test-node"
// Service   | foo/api-sidecar-proxy | index + 6 | Registered on "test-node"
// Check     | foo/api-proxy-chk     | index + 6 | Registered on "test-node"
//
// The registrations are done in order and the starting beginning index is
// set with a parameter to the function.
func setupEnterpriseCatalogData(t *testing.T, s *Store, index uint64) {
	// setup namespaces if they don't already exist
	namespaces := []string{"foo", "bar"}

	for _, ns := range namespaces {
		require.NoError(t, s.NamespaceWrite(index, &agentpb.Namespace{Name: ns}, true))
		index += 1
	}

	fooMeta := structs.EnterpriseMeta{Namespace: "foo"}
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
				EnterpriseMeta: *structs.DefaultEnterpriseMeta(),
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

	fooMeta := structs.EnterpriseMeta{Namespace: "foo"}
	barMeta := structs.EnterpriseMeta{Namespace: "bar"}

	fooRedis := structs.NewServiceID("redis", &fooMeta)
	fooAPI := structs.NewServiceID("api", &fooMeta)
	fooAPIProxy := structs.NewServiceID("api-sidecar-proxy", &fooMeta)
	barRedis := structs.NewServiceID("redis", &barMeta)

	fooRedisCheck := structs.NewCheckID("redis-chk", &fooMeta)
	fooAPICheck := structs.NewCheckID("api-chk", &fooMeta)
	fooAPIProxyCheck := structs.NewCheckID("api-proxy-chk", &fooMeta)
	barRedisCheck := structs.NewCheckID("redis-chk", &barMeta)
	nodeCheck := structs.NewCheckID("test-node-chk", structs.DefaultEnterpriseMeta())

	testMetaFilter := map[string]string{"test-meta": "yes"}

	t.Run("Services", func(t *testing.T) {
		t.Run("wildcard-error", func(t *testing.T) {
			_, _, err := s.Services(nil, structs.WildcardEnterpriseMeta())
			require.Error(t, err)
			require.Contains(t, err.Error(), "Cannot list all services with the wildcard namespace")
		})

		t.Run("good", func(t *testing.T) {
			_, services, err := s.Services(nil, &fooMeta)
			require.NoError(t, err)
			require.Len(t, services, 3)
			require.Contains(t, services, "redis")
			require.Contains(t, services, "api")
			require.Contains(t, services, "api-sidecar-proxy")
		})
	})

	t.Run("ServicesByNodeMeta", func(t *testing.T) {
		t.Run("wildcard-error", func(t *testing.T) {
			_, _, err := s.ServicesByNodeMeta(nil, testMetaFilter, structs.WildcardEnterpriseMeta())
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

		// foo/redis index should be <index> + 3 and we used a beginning index of 1
		// when setting up the data
		require.EqualValues(t, 4, s.maxIndexForService(tx, "redis", true, false, &fooMeta))
		// bar/redis index should be <index> + 4 and we used a beginning index of 1
		// when setting up the data
		require.EqualValues(t, 5, s.maxIndexForService(tx, "redis", true, false, &barMeta))
	})

	t.Run("ConnectServiceNodes", func(t *testing.T) {
		t.Run("wildcard-error", func(t *testing.T) {
			_, _, err := s.ConnectServiceNodes(nil, "api", structs.WildcardEnterpriseMeta())
			require.Error(t, err)
			require.Contains(t, err.Error(), "Cannot list nodes for a service with a wildcard namespace")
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
			_, _, err := s.ServiceNodes(nil, "api", structs.WildcardEnterpriseMeta())
			require.Error(t, err)
			require.Contains(t, err.Error(), "Cannot list nodes for a service with a wildcard namespace")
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
			_, _, err := s.ServiceTagNodes(nil, "api", []string{"connect"}, structs.WildcardEnterpriseMeta())
			require.Error(t, err)
			require.Contains(t, err.Error(), "Cannot list nodes for a service with a wildcard namespace")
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
			_, services, err := s.ServiceAddressNodes(nil, "198.18.0.2", structs.WildcardEnterpriseMeta())
			require.NoError(t, err)
			require.Len(t, services, 2)

			var serviceIDs []structs.ServiceID
			for _, svc := range services {
				serviceIDs = append(serviceIDs, svc.CompoundServiceID())
			}

			expected := []structs.ServiceID{
				fooRedis,
				barRedis,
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

			expected := []structs.ServiceID{
				fooRedis,
			}

			require.ElementsMatch(t, expected, serviceIDs)
		})
	})

	t.Run("NodeService", func(t *testing.T) {
		t.Run("wildcard-no-service-found", func(t *testing.T) {
			_, service, err := s.NodeService("test-node", "redis", structs.WildcardEnterpriseMeta())
			require.NoError(t, err)
			require.Nil(t, service)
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
			_, _, err := s.NodeServices(nil, "test-node", structs.WildcardEnterpriseMeta())
			require.Error(t, err)
			require.Contains(t, err.Error(), "Cannot list services by node with the wildcard namespace")
		})

		t.Run("good", func(t *testing.T) {
			_, services, err := s.NodeServices(nil, "test-node", &barMeta)
			require.NoError(t, err)
			require.NotNil(t, services)
			require.Len(t, services.Services, 1)
			require.Contains(t, services.Services, "redis")
			require.Equal(t, "bar", services.Services["redis"].EnterpriseMeta.Namespace)
		})
	})

	t.Run("NodeServiceList", func(t *testing.T) {
		t.Run("wildcard", func(t *testing.T) {
			_, services, err := s.NodeServiceList(nil, "test-node", structs.WildcardEnterpriseMeta())
			require.NoError(t, err)
			require.NotNil(t, services)
			require.Len(t, services.Services, 4)

			var serviceIDs []structs.ServiceID
			for _, svc := range services.Services {
				serviceIDs = append(serviceIDs, svc.CompoundServiceID())
			}

			expected := []structs.ServiceID{
				fooRedis,
				barRedis,
				fooAPI,
				fooAPIProxy,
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
			_, check, err := s.NodeCheck("test-node", "redis-chk", structs.WildcardEnterpriseMeta())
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
			_, checks, err := s.NodeChecks(nil, "test-node", structs.WildcardEnterpriseMeta())
			require.NoError(t, err)
			require.Len(t, checks, 5)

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
			_, _, err := s.ServiceChecks(nil, "redis", structs.WildcardEnterpriseMeta())
			require.Error(t, err)
			require.Contains(t, err.Error(), "Cannot list checks for a service with a wildcard namespace")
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
			_, _, err := s.ServiceChecksByNodeMeta(nil, "redis", testMetaFilter, structs.WildcardEnterpriseMeta())
			require.Error(t, err)
			require.Contains(t, err.Error(), "Cannot list checks for a service with a wildcard namespace")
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
			_, checks, err := s.ChecksInState(nil, "any", structs.WildcardEnterpriseMeta())
			require.NoError(t, err)
			require.Len(t, checks, 5)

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
			}

			require.ElementsMatch(t, expected, actual)
		})

		t.Run("single-ns", func(t *testing.T) {
			_, checks, err := s.ChecksInState(nil, "any", &barMeta)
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

	t.Run("ChecksInStateByNodeMeta", func(t *testing.T) {
		t.Run("wildcard", func(t *testing.T) {
			_, checks, err := s.ChecksInStateByNodeMeta(nil, "any", testMetaFilter, structs.WildcardEnterpriseMeta())
			require.NoError(t, err)
			require.Len(t, checks, 5)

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
			_, _, err := s.CheckServiceNodes(nil, "redis", structs.WildcardEnterpriseMeta())
			require.Error(t, err)
			require.Contains(t, err.Error(), "Cannot list nodes for a service with a wildcard namespace")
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
			_, _, err := s.CheckServiceTagNodes(nil, "redis", []string{"connect"}, structs.WildcardEnterpriseMeta())
			require.Error(t, err)
			require.Contains(t, err.Error(), "Cannot list nodes for a service with a wildcard namespace")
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
			_, infos, err := s.NodeInfo(nil, "test-node", structs.WildcardEnterpriseMeta())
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
			}

			expectedChecks := []structs.CheckID{
				nodeCheck,
				fooRedisCheck,
				fooAPICheck,
				fooAPIProxyCheck,
				barRedisCheck,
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
			_, infos, err := s.NodeInfo(nil, "test-node", structs.WildcardEnterpriseMeta())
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
			}

			expectedChecks := []structs.CheckID{
				nodeCheck,
				fooRedisCheck,
				fooAPICheck,
				fooAPIProxyCheck,
				barRedisCheck,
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
			_, nodes, err := s.ServiceDump(nil, "", false, structs.WildcardEnterpriseMeta())
			require.NoError(t, err)
			require.Len(t, nodes, 4)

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
			}

			expectedChecks := []structs.CheckID{
				nodeCheck,
				fooRedisCheck,
				fooAPICheck,
				fooAPIProxyCheck,
				barRedisCheck,
			}

			require.ElementsMatch(t, expectedServices, services)
			require.ElementsMatch(t, expectedChecks, checks)
		})

		t.Run("wildcard-kind", func(t *testing.T) {
			_, nodes, err := s.ServiceDump(nil, structs.ServiceKindTypical, true, structs.WildcardEnterpriseMeta())
			require.NoError(t, err)
			require.Len(t, nodes, 3)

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
			}

			expectedChecks := []structs.CheckID{
				nodeCheck,
				fooRedisCheck,
				fooAPICheck,
				barRedisCheck,
			}

			require.ElementsMatch(t, expectedServices, services)
			require.ElementsMatch(t, expectedChecks, checks)
		})

		t.Run("single-ns", func(t *testing.T) {
			_, nodes, err := s.ServiceDump(nil, "", false, &barMeta)
			require.NoError(t, err)
			require.Len(t, nodes, 1)
			require.NotNil(t, nodes[0].Service)
			require.Equal(t, barRedis, nodes[0].Service.CompoundServiceID())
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
			require.ElementsMatch(t, []structs.CheckID{barRedisCheck, nodeCheck}, checks)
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
