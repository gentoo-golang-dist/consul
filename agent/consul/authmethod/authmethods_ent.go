//go:build consulent
// +build consulent

package authmethod

import (
	"fmt"
	"sync"

	"github.com/hashicorp/consul/agent/structs"
)

type entCache struct {
	lock sync.RWMutex

	// caches contains a cache for each partition/namespace combination.
	caches map[string]Cache
}

func NewCache() Cache {
	return &entCache{
		caches: make(map[string]Cache),
	}
}

func (c *entCache) GetValidator(method *structs.ACLAuthMethod) (uint64, Validator, bool) {
	c.lock.RLock()
	defer c.lock.RUnlock()

	key := fmt.Sprintf("%s/%s", method.EnterpriseMeta.PartitionOrDefault(), method.EnterpriseMeta.NamespaceOrDefault())
	nsCache, ok := c.caches[key]
	if ok {
		return nsCache.GetValidator(method)
	}

	return 0, nil, false
}

func (c *entCache) PutValidatorIfNewer(method *structs.ACLAuthMethod, validator Validator, idx uint64) Validator {
	c.lock.Lock()
	defer c.lock.Unlock()

	key := fmt.Sprintf("%s/%s", method.EnterpriseMeta.PartitionOrDefault(), method.EnterpriseMeta.NamespaceOrDefault())
	nsCache, ok := c.caches[key]
	if !ok {
		nsCache = newCache()
		c.caches[key] = nsCache
	}

	return nsCache.PutValidatorIfNewer(method, validator, idx)
}

func (c *entCache) Purge() {
	c.lock.Lock()
	defer c.lock.Unlock()

	for _, cache := range c.caches {
		cache.Purge()
	}
	c.caches = make(map[string]Cache)
}
