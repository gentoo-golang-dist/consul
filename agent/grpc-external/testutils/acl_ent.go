//go:build consulent
// +build consulent

package testutils

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/acl/resolver"
)

func TestAuthorizerServiceReadEnt(t *testing.T, partition, namespace, serviceName string) resolver.Result {
	t.Helper()

	aclRule := &acl.Policy{
		EnterprisePolicyRules: acl.EnterprisePolicyRules{
			Partitions: []*acl.PartitionRule{
				{
					Partition: partition,
					Namespaces: []*acl.NamespaceRule{
						{
							Namespace: namespace,
							PolicyRules: acl.PolicyRules{
								Services: []*acl.ServiceRule{
									{
										Name:   serviceName,
										Policy: acl.PolicyRead,
									},
								},
							},
						},
					},
				},
			},
		},
	}
	authz, err := acl.NewPolicyAuthorizerWithDefaults(acl.DenyAll(), []*acl.Policy{aclRule}, nil)
	require.NoError(t, err)

	return resolver.Result{Authorizer: authz}
}
