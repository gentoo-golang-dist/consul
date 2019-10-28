// +build consulent

package acl

import "github.com/hashicorp/consul/sentinel"

const (
	DefaultNamespaceName = "default"
)

// EnterpriseACLConfig contains common Consul Enterprise specific
// data needed by the ACL system
type EnterpriseACLConfig struct {
	DefaultNamespaceName string

	Sentinel sentinel.Evaluator
}

func (c *EnterpriseACLConfig) GetSentinel() sentinel.Evaluator {
	if c == nil {
		return nil
	}
	return c.Sentinel
}

func (c *EnterpriseACLConfig) GetDefaultNamespaceName() string {
	if c == nil || c.DefaultNamespaceName == "" {
		return DefaultNamespaceName
	}
	return c.DefaultNamespaceName
}
