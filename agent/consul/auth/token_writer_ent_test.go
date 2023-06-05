//go:build consulent
// +build consulent

package auth

import (
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/private/pbpartition"
)

func TestTokenWriter_EnterpriseValidation(t *testing.T) {
	aclCache := &MockACLCache{}
	aclCache.On("RemoveIdentityWithSecretToken", mock.Anything)

	store := testStateStore(t)

	partition := &pbpartition.Partition{
		Name: "non-default-partition",
	}
	require.NoError(t, store.PartitionWrite(0, partition))

	token := &structs.ACLToken{
		AccessorID: generateID(t),
		SecretID:   generateID(t),
		EnterpriseMeta: acl.EnterpriseMeta{
			Partition: partition.Name,
		},
	}
	require.NoError(t, store.ACLTokenSet(0, token))

	writer := buildTokenWriter(store, aclCache)

	testCases := map[string]struct {
		token         structs.ACLToken
		errorContains string
	}{
		"service identity in non-default partition in secondary datacenter": {
			token: structs.ACLToken{
				AccessorID:     token.AccessorID,
				EnterpriseMeta: token.EnterpriseMeta,
				ServiceIdentities: []*structs.ACLServiceIdentity{
					{ServiceName: "web", Datacenters: []string{"dc2"}},
				},
			},
			errorContains: "in a non-default partition, which is only supported in the primary datacenter",
		},
		"node identity in non-default partition in secondary datacenter": {
			token: structs.ACLToken{
				AccessorID:     token.AccessorID,
				EnterpriseMeta: token.EnterpriseMeta,
				NodeIdentities: []*structs.ACLNodeIdentity{
					{NodeName: "db-fleet-01", Datacenter: "dc2"},
				},
			},
			errorContains: "in a non-default partition, which is only supported in the primary datacenter",
		},
		// This validation is provided by ACLTokenUpsertValidateEnterprise.
		"state store validation": {
			token: structs.ACLToken{
				AccessorID: token.AccessorID,
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "different-partition",
				},
			},
			errorContains: "Changing an ACL token's partition is not permitted",
		},
	}
	for desc, tc := range testCases {
		t.Run(desc, func(t *testing.T) {
			_, err := writer.Update(&tc.token)
			require.Error(t, err)
			require.Contains(t, err.Error(), tc.errorContains)
		})
	}
}
