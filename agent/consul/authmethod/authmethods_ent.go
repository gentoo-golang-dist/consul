// +build consulent

package authmethod

import (
	"sync"

	"github.com/hashicorp/consul/agent/structs"
)

type entCache struct {
	lock       sync.RWMutex
	namespaces map[string]Cache
}

func NewCache() Cache {
	return &entCache{
		namespaces: make(map[string]Cache),
	}
}

func (c *entCache) GetValidator(method *structs.ACLAuthMethod) (uint64, Validator, bool) {
	c.lock.RLock()
	defer c.lock.RUnlock()

	nsCache, ok := c.namespaces[method.EnterpriseMeta.NamespaceOrDefault()]
	if ok {
		return nsCache.GetValidator(method)
	}

	return 0, nil, false
}

func (c *entCache) PutValidatorIfNewer(method *structs.ACLAuthMethod, validator Validator, idx uint64) Validator {
	c.lock.Lock()
	defer c.lock.Unlock()

	nsCache, ok := c.namespaces[method.EnterpriseMeta.NamespaceOrDefault()]
	if !ok {
		nsCache = newCache()
		c.namespaces[method.EnterpriseMeta.NamespaceOrDefault()] = nsCache
	}

	return nsCache.PutValidatorIfNewer(method, validator, idx)
}

func (c *entCache) Purge() {
	c.lock.Lock()
	defer c.lock.Unlock()

	for _, cache := range c.namespaces {
		cache.Purge()
	}
	c.namespaces = make(map[string]Cache)
}
