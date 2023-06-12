//go:build consulent
// +build consulent

package api

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestAPI_SessionCreateInfoDestroy_Namespaced(t *testing.T) {
	t.Parallel()
	c, s := makeClient(t)
	defer s.Stop()

	s.WaitForSerfCheck(t)

	ns := c.Namespaces()
	if _, _, err := ns.Create(&Namespace{Name: "foo"}, nil); err != nil {
		t.Fatalf("err: %v", err)
	}

	session := c.Session()

	w := WriteOptions{Namespace: "foo"}
	id, meta, err := session.Create(nil, &w)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if meta.RequestTime == 0 {
		t.Fatalf("bad request time: %d", meta.RequestTime)
	}
	if id == "" {
		t.Fatalf("expected a session id")
	}

	q := QueryOptions{Namespace: "foo"}
	sess, qMeta, err := session.Info(id, &q)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if qMeta.RequestTime == 0 {
		t.Fatalf("bad request time: %d", qMeta.RequestTime)
	}
	if sess.ID != id {
		t.Fatalf("bad id: %s", sess.ID)
	}
	if sess.Namespace != "foo" {
		t.Fatalf("bad namespace: %s", sess.Namespace)
	}

	meta, err = session.Destroy(id, &w)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if meta.RequestTime == 0 {
		t.Fatalf("bad request time: %d", meta.RequestTime)
	}
}

func TestAPI_SessionCreateRenewDestroy_Namespaced(t *testing.T) {
	t.Parallel()
	c, s := makeClient(t)
	defer s.Stop()

	s.WaitForSerfCheck(t)

	ns := c.Namespaces()
	if _, _, err := ns.Create(&Namespace{Name: "foo"}, nil); err != nil {
		t.Fatalf("err: %v", err)
	}

	session := c.Session()

	se := &SessionEntry{
		TTL: "10s",
	}

	w := WriteOptions{Namespace: "foo"}
	id, meta, err := session.Create(se, &w)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	defer session.Destroy(id, &w)

	if meta.RequestTime == 0 {
		t.Fatalf("bad request time: %d", meta.RequestTime)
	}
	if id == "" {
		t.Fatalf("invalid: %v", id)
	}
	if meta.RequestTime == 0 {
		t.Fatalf("bad request time: %d", meta.RequestTime)
	}

	renew, meta, err := session.Renew(id, &w)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if meta.RequestTime == 0 {
		t.Fatalf("bad request time: %d", meta.RequestTime)
	}
	if renew == nil {
		t.Fatalf("should get session")
	}
	if renew.ID != id {
		t.Fatalf("should have matching id")
	}
	if renew.TTL != "10s" {
		t.Fatalf("should get session with TTL")
	}
	if renew.Namespace != "foo" {
		t.Fatalf("bad namespace: %s", renew.Namespace)
	}

	meta, err = session.Destroy(id, &w)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if meta.RequestTime == 0 {
		t.Fatalf("bad request time: %d", meta.RequestTime)
	}
}

func TestAPI_SessionCreateDestroyRenewPeriodic_Namespaced(t *testing.T) {
	t.Parallel()
	c, s := makeClient(t)
	defer s.Stop()

	s.WaitForSerfCheck(t)

	ns := c.Namespaces()
	if _, _, err := ns.Create(&Namespace{Name: "foo"}, nil); err != nil {
		t.Fatalf("err: %v", err)
	}

	session := c.Session()

	entry := &SessionEntry{
		Behavior: SessionBehaviorDelete,
		TTL:      "500s", // disable ttl
	}

	w := WriteOptions{Namespace: "foo"}
	id, meta, err := session.Create(entry, &w)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	if meta.RequestTime == 0 {
		t.Fatalf("bad request time: %d", meta.RequestTime)
	}
	if id == "" {
		t.Fatalf("invalid: %v", id)
	}

	// This only tests Create/Destroy/RenewPeriodic to avoid the more
	// difficult case of testing all of the timing code.

	// Simulate TTL loss by manually destroying the session.
	meta, err = session.Destroy(id, &w)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if meta.RequestTime == 0 {
		t.Fatalf("bad request time: %d", meta.RequestTime)
	}

	// Extend right after delete. The 404 should terminate the loop quickly and return ErrSessionExpired.
	errCh := make(chan error, 1)
	doneCh := make(chan struct{})
	go func() { errCh <- session.RenewPeriodic("1s", id, &w, doneCh) }()
	defer close(doneCh)

	select {
	case <-time.After(1 * time.Second):
		t.Fatal("timedout: missing session did not terminate renewal loop")
	case err = <-errCh:
		if err != ErrSessionExpired {
			t.Fatalf("err: %v", err)
		}
	}
}

func TestAPI_SessionInfo_Namespaced(t *testing.T) {
	t.Parallel()
	c, s := makeClient(t)
	defer s.Stop()

	s.WaitForSerfCheck(t)

	ns := c.Namespaces()
	if _, _, err := ns.Create(&Namespace{Name: "foo"}, nil); err != nil {
		t.Fatalf("err: %v", err)
	}

	session := c.Session()

	w := WriteOptions{Namespace: "foo"}
	id, _, err := session.Create(nil, &w)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	defer session.Destroy(id, nil)

	q := QueryOptions{Namespace: "foo"}
	info, qm, err := session.Info(id, &q)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if qm.LastIndex == 0 {
		t.Fatalf("bad: %v", qm)
	}
	if !qm.KnownLeader {
		t.Fatalf("bad: %v", qm)
	}
	if info.CreateIndex == 0 {
		t.Fatalf("bad: %v", info)
	}
	info.CreateIndex = 0

	want := &SessionEntry{
		ID:         id,
		Node:       s.Config.NodeName,
		NodeChecks: []string{"serfHealth"},
		LockDelay:  15 * time.Second,
		Behavior:   SessionBehaviorRelease,
		Namespace:  "foo",
	}
	assert.Equal(t, want, info)
}

func TestAPI_SessionNode_Namespaced(t *testing.T) {
	t.Parallel()
	c, s := makeClient(t)
	defer s.Stop()

	s.WaitForSerfCheck(t)

	ns := c.Namespaces()
	if _, _, err := ns.Create(&Namespace{Name: "foo"}, nil); err != nil {
		t.Fatalf("err: %v", err)
	}

	session := c.Session()

	// Create session in foo ns
	w := WriteOptions{Namespace: "foo"}
	fooID, _, err := session.Create(nil, &w)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	defer session.Destroy(fooID, &w)

	// Create session in default ns
	defaultID, _, err := session.Create(nil, nil)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	defer session.Destroy(defaultID, &w)

	info, _, err := session.Info(defaultID, nil)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	// Query sessions in foo ns and should only see one
	q := QueryOptions{Namespace: "foo"}
	sessions, _, err := session.Node(info.Node, &q)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if len(sessions) != 1 {
		t.Fatalf("bad: %v", sessions)
	}
	if sessions[0].Namespace != "foo" {
		t.Fatalf("bad namespace: %s", sessions[0].Namespace)
	}

	// Querying across namespaces should show both sessions
	q = QueryOptions{Namespace: "*"}
	sessions, _, err = session.Node(info.Node, &q)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if len(sessions) != 2 {
		t.Fatalf("expected 2 sessions, got: %+v", sessions)
	}
	for _, sess := range sessions {
		switch sess.Namespace {
		case "foo":
			if sess.ID != fooID {
				t.Fatalf("bad session id: %v", sess.ID)
			}
		case "default":
			if sess.ID != defaultID {
				t.Fatalf("bad session id: %v", sess.ID)
			}
		}
	}
}

func TestAPI_SessionList_Namespaced(t *testing.T) {
	t.Parallel()
	c, s := makeClient(t)
	defer s.Stop()

	s.WaitForSerfCheck(t)

	ns := c.Namespaces()
	if _, _, err := ns.Create(&Namespace{Name: "foo"}, nil); err != nil {
		t.Fatalf("err: %v", err)
	}

	session := c.Session()

	// Create session in foo ns
	w := WriteOptions{Namespace: "foo"}
	fooID, _, err := session.Create(nil, &w)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	defer session.Destroy(fooID, &w)

	// Create session in default ns
	defaultID, _, err := session.Create(nil, nil)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	defer session.Destroy(defaultID, &w)

	// Query sessions in foo ns and should only see one
	q := QueryOptions{Namespace: "foo"}
	sessions, _, err := session.List(&q)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if len(sessions) != 1 {
		t.Fatalf("bad: %v", sessions)
	}
	if sessions[0].Namespace != "foo" {
		t.Fatalf("bad namespace: %s", sessions[0].Namespace)
	}

	// Querying across namespaces should show both sessions
	q = QueryOptions{Namespace: "*"}
	sessions, _, err = session.List(&q)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if len(sessions) != 2 {
		t.Fatalf("expected 2 sessions, got: %+v", sessions)
	}
	for _, sess := range sessions {
		switch sess.Namespace {
		case "foo":
			if sess.ID != fooID {
				t.Fatalf("bad session id: %v", sess.ID)
			}
		case "default":
			if sess.ID != defaultID {
				t.Fatalf("bad session id: %v", sess.ID)
			}
		}
	}
}

func TestAPI_SessionServiceChecks_Namespaced(t *testing.T) {
	t.Parallel()
	c, s := makeClient(t)
	defer s.Stop()

	s.WaitForSerfCheck(t)

	ns := c.Namespaces()
	if _, _, err := ns.Create(&Namespace{Name: "foo"}, nil); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Register a new service with a check
	cr := CatalogRegistration{
		Datacenter:     "dc1",
		Node:           s.Config.NodeName,
		SkipNodeUpdate: true,
		Service: &AgentService{
			Kind:    ServiceKindTypical,
			ID:      "redisV2",
			Service: "redis",
			Port:    1235,
			Address: "198.18.1.2",
		},
		Checks: HealthChecks{
			&HealthCheck{
				Node:      s.Config.NodeName,
				CheckID:   "redis:alive",
				Status:    HealthPassing,
				ServiceID: "redisV2",
			},
		},
	}
	catalog := c.Catalog()

	w := WriteOptions{Namespace: "foo"}
	if _, err := catalog.Register(&cr, &w); err != nil {
		t.Fatalf("err: %v", err)
	}

	session := c.Session()

	// Service check that doesn't exist in the namespace provided should yield error on creation
	se := SessionEntry{
		ServiceChecks: []ServiceCheck{
			{"redis:alive", "bar"},
		},
	}

	_, _, err := session.Create(&se, &w)
	if err == nil {
		t.Fatalf("should have failed")
	}

	// Service check that does exist in the namespace should be allowed
	se.ServiceChecks[0] = ServiceCheck{"redis:alive", "foo"}
	id, _, err := session.Create(&se, &w)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	defer session.Destroy(id, &w)

	q := QueryOptions{Namespace: "foo"}
	info, qm, err := session.Info(id, &q)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if qm.LastIndex == 0 {
		t.Fatalf("bad: %v", qm)
	}
	if !qm.KnownLeader {
		t.Fatalf("bad: %v", qm)
	}
	if info == nil {
		t.Fatalf("'info' is nil")
	}
	if info.CreateIndex == 0 {
		t.Fatalf("bad: %v", info)
	}
	info.CreateIndex = 0

	want := &SessionEntry{
		ID:            id,
		Node:          s.Config.NodeName,
		ServiceChecks: []ServiceCheck{{"redis:alive", "foo"}},
		NodeChecks:    []string{"serfHealth"},
		LockDelay:     15 * time.Second,
		Behavior:      SessionBehaviorRelease,
		Namespace:     "foo",
	}
	assert.Equal(t, want, info)
}

func TestAPI_SessionServiceChecks_InvalidateCheck_Namespaced(t *testing.T) {
	t.Parallel()
	c, s := makeClient(t)
	defer s.Stop()

	s.WaitForSerfCheck(t)

	ns := c.Namespaces()
	if _, _, err := ns.Create(&Namespace{Name: "foo"}, nil); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Register a new service with a check into the default namespace
	cr := CatalogRegistration{
		Datacenter:     "dc1",
		Node:           s.Config.NodeName,
		SkipNodeUpdate: true,
		Service: &AgentService{
			Kind:    ServiceKindTypical,
			ID:      "redisV2",
			Service: "redis",
			Port:    1235,
			Address: "198.18.1.2",
		},
		Checks: HealthChecks{
			&HealthCheck{
				Node:      s.Config.NodeName,
				CheckID:   "redis:alive",
				Status:    HealthPassing,
				ServiceID: "redisV2",
			},
		},
	}
	catalog := c.Catalog()

	if _, err := catalog.Register(&cr, nil); err != nil {
		t.Fatalf("err: %v", err)
	}

	session := c.Session()

	// Associate a session with a check that exists in a different namespace
	se := SessionEntry{
		ServiceChecks: []ServiceCheck{
			{"redis:alive", "default"},
		},
	}

	w := WriteOptions{Namespace: "foo"}
	id, _, err := session.Create(&se, &w)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	defer session.Destroy(id, &w)

	q := QueryOptions{Namespace: "foo"}
	info, qm, err := session.Info(id, &q)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if qm.LastIndex == 0 {
		t.Fatalf("bad: %v", qm)
	}
	if !qm.KnownLeader {
		t.Fatalf("bad: %v", qm)
	}
	if info.CreateIndex == 0 {
		t.Fatalf("bad: %v", info)
	}
	info.CreateIndex = 0

	want := &SessionEntry{
		ID:            id,
		Node:          s.Config.NodeName,
		ServiceChecks: []ServiceCheck{{"redis:alive", "default"}},
		NodeChecks:    []string{"serfHealth"},
		LockDelay:     15 * time.Second,
		Behavior:      SessionBehaviorRelease,
		Namespace:     "foo",
	}
	assert.Equal(t, want, info)

	// Deregistering the check should lead to deleting the session
	_, err = catalog.Deregister(&CatalogDeregistration{Node: s.Config.NodeName, CheckID: "redis:alive"}, nil)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	info, _, err = session.Info(id, &q)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if info != nil {
		t.Fatalf("session should be gone")
	}
}
