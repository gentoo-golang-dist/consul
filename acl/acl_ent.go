//go:build consulent
// +build consulent

package acl

import (
	"github.com/hashicorp/consul/sentinel"
)

const (
	WildcardPartitionName = "*"
	DefaultPartitionName  = "default"
	DefaultNamespaceName  = "default"
)

// Config contains common Consul Enterprise specific
// data needed by the ACL system
type EnterpriseConfig struct {
	DefaultNamespaceName  string
	WildcardNamespaceName string
	DefaultPartitionName  string
	WildcardPartitionName string
	Sentinel              sentinel.Evaluator

	// ACLIdentityPartition is the local partition for the ACL identity of the authorizer.
	ACLIdentityPartition string

	// ACLIdentityNamespace is the local namespace for the ACL identity of the authorizer.
	ACLIdentityNamespace string

	// ExportFetcher is used for looking up information about exported services.
	ExportFetcher ExportFetcher
}

func (e *ExportedServices) consumersForService(service, ns string) []string {
	seen := make(map[string]struct{})

	if consumers, ok := e.Data[ns][service]; ok {
		for _, c := range consumers {
			if _, ok := seen[c]; !ok {
				seen[c] = struct{}{}
			}
		}
	}
	if consumers, ok := e.Data[ns][WildcardName]; ok {
		for _, c := range consumers {
			if _, ok := seen[c]; !ok {
				seen[c] = struct{}{}
			}
		}
	}
	if consumers, ok := e.Data[WildcardName][WildcardName]; ok {
		for _, c := range consumers {
			if _, ok := seen[c]; !ok {
				seen[c] = struct{}{}
			}
		}
	}

	resp := make([]string, 0, len(seen))
	for part := range seen {
		resp = append(resp, part)
	}
	return resp
}

func (e *ExportedServices) consumersForNode() []string {
	seen := make(map[string]struct{})

	// The exports config entry does not specify node names.
	// This has a key implication: NodeReads are not restricted to the nodes of exported services.
	// Exporting any one service leads to making all nodes in the partition visible to all consuming partitions.
	for _, services := range e.Data {
		for _, consumers := range services {
			for _, c := range consumers {
				if _, ok := seen[c]; !ok {
					seen[c] = struct{}{}
				}
			}

		}
	}
	var consumers []string
	for part := range seen {
		consumers = append(consumers, part)
	}
	return consumers
}

func (c *Config) GetSentinel() sentinel.Evaluator {
	if c == nil {
		return nil
	}
	return c.Sentinel
}

func (c *Config) DefaultAuthorizerContext() *AuthorizerContext {
	return &AuthorizerContext{Namespace: c.GetDefaultNamespaceName(), Partition: c.GetDefaultPartitionName()}
}

func (c *Config) GetDefaultNamespaceName() string {
	if c == nil || c.DefaultNamespaceName == "" {
		return DefaultNamespaceName
	}
	return c.DefaultNamespaceName
}

func (c *Config) GetWildcardNamespaceName() string {
	if c == nil || c.WildcardNamespaceName == "" {
		return c.GetWildcardName()
	}
	return c.WildcardNamespaceName
}

func (c *Config) GetDefaultPartitionName() string {
	if c == nil || c.DefaultPartitionName == "" {
		return DefaultPartitionName
	}
	return c.DefaultPartitionName
}

func (c *Config) GetWildcardPartitionName() string {
	if c == nil || c.WildcardPartitionName == "" {
		return c.GetWildcardName()
	}
	return c.WildcardPartitionName
}

func (c *EnterpriseConfig) Close() {
	if c != nil && c.Sentinel != nil {
		c.Sentinel.Close()
	}
}
