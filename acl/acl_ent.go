// +build consulent

package acl

import "github.com/hashicorp/consul/sentinel"

const (
	// TODO(partitions): update default
	DefaultPartitionName = ""
	DefaultNamespaceName = "default"
)

// Config contains common Consul Enterprise specific
// data needed by the ACL system
type EnterpriseConfig struct {
	DefaultNamespaceName  string
	WildcardNamespaceName string
	Sentinel              sentinel.Evaluator
}

func (c *Config) GetSentinel() sentinel.Evaluator {
	if c == nil {
		return nil
	}
	return c.Sentinel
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

func (c *EnterpriseConfig) Close() {
	if c != nil && c.Sentinel != nil {
		c.Sentinel.Close()
	}
}
