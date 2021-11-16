//go:build consulent
// +build consulent

package state

import (
	"strings"
	"sync"
	"time"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/pbnamespace"
)

// Delay is used to mark certain locks as unacquirable. When a lock is
// forcefully released (failing health check, destroyed session, etc.), it is
// subject to the LockDelay imposed by the session. This prevents another
// session from acquiring the lock for some period of time as a protection
// against split-brains. This is inspired by the lock-delay in Chubby. Because
// this relies on wall-time, we cannot assume all peers perceive time as flowing
// uniformly. This means KVSLock MUST ignore lockDelay, since the lockDelay may
// have expired on the leader, but not on the follower. Rejecting the lock could
// result in inconsistencies in the FSMs due to the rate time progresses. Instead,
// only the opinion of the leader is respected, and the Raft log is never
// questioned.
type Delay struct {
	// delay has the set of active delay expiration times, organized by namespace then key.
	delay map[string]map[string]time.Time

	// lock protects the delay map.
	lock sync.RWMutex
}

// NewDelay returns a new delay manager.
func NewDelay() *Delay {
	d := make(map[string]map[string]time.Time)
	d[pbnamespace.DefaultName] = make(map[string]time.Time)

	return &Delay{delay: d}
}

// GetExpiration returns the expiration time of a key lock delay. This must be
// checked on the leader node, and not in KVSLock due to the variability of
// clocks.
func (d *Delay) GetExpiration(key string, entMeta *structs.EnterpriseMeta) time.Time {
	ns := entMeta.NamespaceOrDefault()
	ns = strings.ToLower(ns)

	d.lock.RLock()
	expires := d.delay[ns][key]
	d.lock.RUnlock()
	return expires
}

// SetExpiration sets the expiration time for the lock delay to the given
// delay from the given now time.
func (d *Delay) SetExpiration(key string, now time.Time, delay time.Duration, entMeta *structs.EnterpriseMeta) {
	ns := entMeta.NamespaceOrDefault()
	ns = strings.ToLower(ns)

	if _, present := d.delay[ns]; !present {
		d.delay[ns] = make(map[string]time.Time)
	}

	d.lock.Lock()
	{
		d.delay[ns][key] = now.Add(delay)

		time.AfterFunc(delay, func() {
			d.lock.Lock()
			delete(d.delay[ns], key)
			d.lock.Unlock()
		})
	}
	d.lock.Unlock()
}

func (d *Delay) DeleteNamespaceKey(ns string) {
	d.lock.Lock()
	delete(d.delay, ns)
	d.lock.Unlock()

}
