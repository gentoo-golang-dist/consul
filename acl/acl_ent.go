// +build consulent

package acl

import (
	"github.com/hashicorp/consul/sentinel"
)

const (
	DefaultPartitionName = "default"
	DefaultNamespaceName = "default"
)

// Config contains common Consul Enterprise specific
// data needed by the ACL system
type EnterpriseConfig struct {
	DefaultNamespaceName  string
	WildcardNamespaceName string
	DefaultPartitionName  string
	Sentinel              sentinel.Evaluator

	// LocalPartition is the local partition for the ACL identity of the authorizer.
	LocalPartition string

	// PartitionExportInfo is used for looking up information about exported services.
	PartitionExportInfo PartitionExportInfo
}

type PartitionExportInfo interface {
	// DownstreamPartitions returns the list of partitions the given service has been exported to.
	DownstreamPartitions(service string, ctx *AuthorizerContext) []string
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

func (c *Config) GetDefaultPartitionName() string {
	if c == nil || c.DefaultPartitionName == "" {
		return DefaultPartitionName
	}
	return c.DefaultPartitionName
}

func (c *EnterpriseConfig) Close() {
	if c != nil && c.Sentinel != nil {
		c.Sentinel.Close()
	}
}
