//go:build consulent

package api

import (
	"testing"
	"time"

	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/hashicorp/consul/sdk/testutil/retry"
)

func createTestEntLock(t testutil.TestingTB, c *Client, key string, ns string) (*Lock, *Session) {
	t.Helper()
	session := c.Session()

	se := &SessionEntry{
		Name:     DefaultLockSessionName,
		TTL:      DefaultLockSessionTTL,
		Behavior: SessionBehaviorDelete,
	}

	w := WriteOptions{Namespace: ns}
	id, _, err := session.CreateNoChecks(se, &w)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	opts := &LockOptions{
		Key:         key,
		Session:     id,
		SessionName: se.Name,
		SessionTTL:  se.TTL,
		Namespace:   ns,
	}
	lock, err := c.LockOpts(opts)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	return lock, session
}

func TestAPI_LockkUnlock_Namespaced(t *testing.T) {
	t.Parallel()
	c, s := makeClientWithoutConnect(t)
	defer s.Stop()

	ns := c.Namespaces()
	if _, _, err := ns.Create(&Namespace{Name: "foo"}, nil); err != nil {
		t.Fatalf("err: %v", err)
	}

	lock, session := createTestEntLock(t, c, "test/lock", "foo")
	defer session.Destroy(lock.opts.Session, &WriteOptions{Namespace: "foo"})

	// Should work
	leaderCh, err := lock.Lock(nil)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if leaderCh == nil {
		t.Fatalf("not leader")
	}

	// Should be leader
	select {
	case <-leaderCh:
		t.Fatalf("should be leader")
	default:
	}

	// Initial unlock should work
	err = lock.Unlock()
	if err != nil {
		t.Fatalf("err: %v", err)
	}
}

func TestAPI_LockForceInvalidate_Namespaced(t *testing.T) {
	t.Parallel()
	c, s := makeClientWithoutConnect(t)
	defer s.Stop()

	ns := c.Namespaces()
	if _, _, err := ns.Create(&Namespace{Name: "foo"}, nil); err != nil {
		t.Fatalf("err: %v", err)
	}

	retry.Run(t, func(r *retry.R) {
		lock, session := createTestEntLock(r, c, "test/lock", "foo")
		defer session.Destroy(lock.opts.Session, &WriteOptions{Namespace: "foo"})

		// Should work
		leaderCh, err := lock.Lock(nil)
		if err != nil {
			r.Fatalf("err: %v", err)
		}
		if leaderCh == nil {
			r.Fatalf("not leader")
		}
		defer lock.Unlock()

		go func() {
			// Nuke the session, simulating an operator invalidation
			// or a health check failure
			session := c.Session()
			session.Destroy(lock.lockSession, &WriteOptions{Namespace: "foo"})
		}()

		// Should lose leadership
		select {
		case <-leaderCh:
		case <-time.After(time.Second):
			r.Fatalf("should not be leader")
		}
	})
}

func TestAPI_LockDeleteKey_Namespaced(t *testing.T) {
	t.Parallel()
	c, s := makeClientWithoutConnect(t)
	defer s.Stop()

	ns := c.Namespaces()
	if _, _, err := ns.Create(&Namespace{Name: "foo"}, nil); err != nil {
		t.Fatalf("err: %v", err)
	}

	lock, session := createTestEntLock(t, c, "test/lock", "foo")
	defer session.Destroy(lock.opts.Session, &WriteOptions{Namespace: "foo"})

	// Should work
	leaderCh, err := lock.Lock(nil)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if leaderCh == nil {
		t.Fatalf("not leader")
	}
	defer lock.Unlock()

	go func() {
		// Nuke the key, simulate an operator intervention
		kv := c.KV()
		kv.Delete("test/lock", &WriteOptions{Namespace: "foo"})
	}()

	// Should lose leadership
	select {
	case <-leaderCh:
	case <-time.After(10 * time.Second):
		t.Fatalf("should not be leader")
	}
}

func TestAPI_LockDestroy_Namespaced(t *testing.T) {
	t.Parallel()
	c, s := makeClientWithoutConnect(t)
	defer s.Stop()

	ns := c.Namespaces()
	if _, _, err := ns.Create(&Namespace{Name: "foo"}, nil); err != nil {
		t.Fatalf("err: %v", err)
	}

	lock, session := createTestEntLock(t, c, "test/lock", "foo")
	defer session.Destroy(lock.opts.Session, &WriteOptions{Namespace: "foo"})

	// Should work
	leaderCh, err := lock.Lock(nil)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if leaderCh == nil {
		t.Fatalf("not leader")
	}

	// Destroy should fail
	if err := lock.Destroy(); err != ErrLockHeld {
		t.Fatalf("err: %v", err)
	}

	// Should be able to release
	err = lock.Unlock()
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	// Acquire with a different lock
	l2, session := createTestEntLock(t, c, "test/lock", "foo")
	defer session.Destroy(lock.opts.Session, &WriteOptions{Namespace: "foo"})

	// Should work
	leaderCh, err = l2.Lock(nil)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if leaderCh == nil {
		t.Fatalf("not leader")
	}

	// Destroy should still fail
	if err := lock.Destroy(); err != ErrLockInUse {
		t.Fatalf("err: %v", err)
	}

	// Should release
	err = l2.Unlock()
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	// Destroy should work
	err = lock.Destroy()
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	// Double destroy should work
	err = l2.Destroy()
	if err != nil {
		t.Fatalf("err: %v", err)
	}
}

func TestAPI_LockConflict_Namespaced(t *testing.T) {
	t.Parallel()
	c, s := makeClientWithoutConnect(t)
	defer s.Stop()

	ns := c.Namespaces()
	if _, _, err := ns.Create(&Namespace{Name: "foo"}, nil); err != nil {
		t.Fatalf("err: %v", err)
	}

	sema, session := createTestEntSemaphore(t, c, "test/lock/", 2, "foo")
	defer session.Destroy(sema.opts.Session, &WriteOptions{Namespace: "foo"})

	// Should work
	lockCh, err := sema.Acquire(nil)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if lockCh == nil {
		t.Fatalf("not hold")
	}
	defer sema.Release()

	lock, session := createTestEntLock(t, c, "test/lock/.lock", "foo")
	defer session.Destroy(lock.opts.Session, &WriteOptions{Namespace: "foo"})

	// Should conflict with semaphore
	_, err = lock.Lock(nil)
	if err != ErrLockConflict {
		t.Fatalf("err: %v", err)
	}

	// Should conflict with semaphore
	err = lock.Destroy()
	if err != ErrLockConflict {
		t.Fatalf("err: %v", err)
	}
}

func TestAPI_LockOneShot_Namespaced(t *testing.T) {
	t.Parallel()
	c, s := makeClientWithoutConnect(t)
	defer s.Stop()

	s.WaitForSerfCheck(t)

	ns := c.Namespaces()
	if _, _, err := ns.Create(&Namespace{Name: "foo"}, nil); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Set up a lock as a one-shot.
	opts := &LockOptions{
		Key:         "test/lock",
		LockTryOnce: true,
		Namespace:   "foo",
	}
	lock, err := c.LockOpts(opts)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	// Make sure the default got set.
	if lock.opts.LockWaitTime != DefaultLockWaitTime {
		t.Fatalf("bad: %d", lock.opts.LockWaitTime)
	}

	// Now set a custom time for the test.
	opts.LockWaitTime = 250 * time.Millisecond
	lock, err = c.LockOpts(opts)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if lock.opts.LockWaitTime != 250*time.Millisecond {
		t.Fatalf("bad: %d", lock.opts.LockWaitTime)
	}

	// Should get the lock.
	ch, err := lock.Lock(nil)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if ch == nil {
		t.Fatalf("not leader")
	}

	// Now try with another session.
	contender, err := c.LockOpts(opts)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	start := time.Now()
	ch, err = contender.Lock(nil)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if ch != nil {
		t.Fatalf("should not be leader")
	}
	diff := time.Since(start)
	if diff < contender.opts.LockWaitTime || diff > 2*contender.opts.LockWaitTime {
		t.Fatalf("time out of bounds: %9.6f", diff.Seconds())
	}

	// Unlock and then make sure the contender can get it.
	if err := lock.Unlock(); err != nil {
		t.Fatalf("err: %v", err)
	}
	ch, err = contender.Lock(nil)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if ch == nil {
		t.Fatalf("should be leader")
	}
}
