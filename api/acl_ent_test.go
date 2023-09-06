//go:build consulent
// +build consulent

package api

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestAPI_ACLToken_CreateReadDelete_InPartition(t *testing.T) {
	t.Parallel()
	c, s := makeACLClient(t)
	defer s.Stop()

	_, _, err := c.Partitions().Create(context.Background(), &Partition{Name: "foo-part"}, nil)
	require.NoError(t, err)
	acl := c.ACL()

	policies := prepTokenPoliciesInPartition(t, acl, "foo-part")

	qwPart := WriteOptions{Partition: "foo-part"}

	created, wm, err := acl.TokenCreate(&ACLToken{
		Description: "token created",
		Policies: []*ACLTokenPolicyLink{
			{
				ID: policies[0].ID,
			},
			{
				ID: policies[1].ID,
			},
			{
				Name: policies[2].Name,
			},
			{
				Name: policies[3].Name,
			},
		},
	}, &qwPart)

	require.NoError(t, err)
	require.NotNil(t, created)
	require.NotEqual(t, "", created.AccessorID)
	require.NotEqual(t, "", created.SecretID)
	require.NotEqual(t, 0, wm.RequestTime)
	{
		qPart := QueryOptions{Partition: "foo-part"}
		read, qm, err := acl.TokenRead(created.AccessorID, &qPart)
		require.NoError(t, err)
		require.Equal(t, created, read)
		require.NotEqual(t, 0, qm.LastIndex)
		require.True(t, qm.KnownLeader)

		acl.c.config.Token = created.SecretID
		self, _, err := acl.TokenReadSelf(&qPart)
		require.NoError(t, err)
		require.Equal(t, created, self)
		acl.c.config.Token = "root"

		_, err = acl.TokenDelete(created.AccessorID, &qwPart)
		require.NoError(t, err)

		read, _, err = acl.TokenRead(created.AccessorID, &qPart)
		require.Nil(t, read)
		require.Error(t, err)
	}
	{
		qPart := QueryOptions{Partition: ""}
		_, _, err := acl.TokenRead(created.AccessorID, &qPart)
		require.Error(t, err, "ACL not found")

		acl.c.config.Token = created.SecretID
		_, _, err = acl.TokenReadSelf(&qPart)
		require.Error(t, err, "ACL not found")

		_, err = acl.TokenDelete(created.AccessorID, &qwPart)
		require.Error(t, err, "ACL not found")

		_, _, err = acl.TokenRead(created.AccessorID, &qPart)
		require.Error(t, err, "ACL not found")
	}
}

func TestAPI_ACLToken_TokenReadExpanded_NamespaceDefaults(t *testing.T) {
	t.Parallel()
	c, s := makeACLClient(t)
	defer s.Stop()

	_, _, err := c.Namespaces().Create(&Namespace{
		Name:        "acls",
		Description: "This namespace has ACL config attached",
	}, nil)
	require.NoError(t, err)

	acl := c.ACL()
	nsWrite := &WriteOptions{Namespace: "acls"}
	nsPolicy, _, err := acl.PolicyCreate(&ACLPolicy{
		Name:  "ns-policy",
		Rules: `key "foo" { policy = "read" }`,
	}, nsWrite)
	require.NoError(t, err)

	nsRole, _, err := acl.RoleCreate(&ACLRole{
		Name: "ns-role",
		Policies: []*ACLRolePolicyLink{
			{
				ID: nsPolicy.ID,
			},
		},
	}, nsWrite)
	require.NoError(t, err)

	_, _, err = c.Namespaces().Update(&Namespace{
		Name:        "acls",
		Description: "This namespace has ACL config attached",
		ACLs: &NamespaceACLConfig{
			PolicyDefaults: []ACLLink{
				{ID: nsPolicy.ID},
			},
			RoleDefaults: []ACLLink{
				{ID: nsRole.ID},
			},
		},
	}, nil)
	require.NoError(t, err)

	created, wm, err := acl.TokenCreate(&ACLToken{
		Description: "token created",
	}, nsWrite)

	require.NoError(t, err)
	require.NotNil(t, created)
	require.NotEqual(t, "", created.AccessorID)
	require.NotEqual(t, "", created.SecretID)
	require.NotEqual(t, 0, wm.RequestTime)

	read, qm, err := acl.TokenReadExpanded(created.AccessorID, &QueryOptions{Namespace: "acls"})
	require.NoError(t, err)
	require.Equal(t, created, &read.ACLToken)
	require.NotEqual(t, 0, qm.LastIndex)
	require.True(t, qm.KnownLeader)
	require.Equal(t, []string{nsPolicy.ID}, read.NamespaceDefaultPolicyIDs)
	require.Equal(t, []string{nsRole.ID}, read.NamespaceDefaultRoleIDs)
}

func TestAPI_ACLToken_CreateUpdate_InPartition(t *testing.T) {
	t.Parallel()
	c, s := makeACLClient(t)
	defer s.Stop()
	acl := c.ACL()
	partition := "bar-part"
	fooPartition := "foo-part"
	_, _, err := c.Partitions().Create(context.Background(), &Partition{Name: fooPartition}, nil)
	require.NoError(t, err)

	_, _, err = c.Partitions().Create(context.Background(), &Partition{Name: partition}, nil)
	require.NoError(t, err)

	qwPart := WriteOptions{Partition: partition}

	qwFooPart := WriteOptions{Partition: fooPartition}

	policies := prepTokenPoliciesInPartition(t, acl, partition)
	policiesFoo := prepTokenPoliciesInPartition(t, acl, fooPartition)

	// Create a set of tokens in part 1
	created, _, err := acl.TokenCreate(&ACLToken{
		Description: "token created",
		Policies: []*ACLTokenPolicyLink{
			{
				ID: policies[0].ID,
			},
			{
				Name: policies[2].Name,
			},
		},
	}, &qwPart)

	require.NoError(t, err)
	require.NotNil(t, created)
	require.NotEqual(t, "", created.AccessorID)
	require.NotEqual(t, "", created.SecretID)

	// Create a set of tokens in part 2
	created2, _, err2 := acl.TokenCreate(&ACLToken{
		Description: "token created",
		Policies: []*ACLTokenPolicyLink{
			{
				ID: policiesFoo[0].ID,
			},
			{
				Name: policiesFoo[2].Name,
			},
		},
	}, &qwFooPart)

	require.NoError(t, err2)
	require.NotNil(t, created2)
	require.NotEqual(t, "", created2.AccessorID)
	require.NotEqual(t, "", created2.SecretID)

	qPart := QueryOptions{Partition: partition}
	qFooPart := QueryOptions{Partition: fooPartition}
	read, _, err := acl.TokenRead(created.AccessorID, &qPart)
	require.NoError(t, err)
	require.Equal(t, created, read)

	read.Policies = append(read.Policies, &ACLTokenPolicyLink{ID: policies[1].ID})
	read.Policies = append(read.Policies, &ACLTokenPolicyLink{Name: policies[2].Name})

	expectedPolicies := []*ACLTokenPolicyLink{
		{
			ID:   policies[0].ID,
			Name: policies[0].Name,
		},
		{
			ID:   policies[1].ID,
			Name: policies[1].Name,
		},
		{
			ID:   policies[2].ID,
			Name: policies[2].Name,
		},
	}

	// Update one set of tokens and verify the update (in part1)
	updated, wm, err := acl.TokenUpdate(read, &qwPart)
	require.NoError(t, err)
	require.Equal(t, created.AccessorID, updated.AccessorID)
	require.Equal(t, created.SecretID, updated.SecretID)
	require.Equal(t, created.Description, updated.Description)
	require.Equal(t, created.CreateIndex, updated.CreateIndex)
	require.NotEqual(t, created.ModifyIndex, updated.ModifyIndex)
	require.ElementsMatch(t, expectedPolicies, updated.Policies)
	require.NotEqual(t, 0, wm.RequestTime)

	//Read the updated ACL (from part1)
	updatedRead, _, err := acl.TokenRead(created.AccessorID, &qPart)
	require.NoError(t, err)
	require.Equal(t, updated, updatedRead)

	//Read the non updated ACL (form part2)
	notUpdatedRead, _, err := acl.TokenRead(created2.AccessorID, &qFooPart)
	require.NoError(t, err)
	require.Equal(t, created2, notUpdatedRead)
}

func TestAPI_AuthMethod_List_Partitioned(t *testing.T) {
	t.Parallel()
	c, s := makeACLClient(t)
	defer s.Stop()

	acl := c.ACL()
	s.WaitForSerfCheck(t)

	// Create a partition
	{
		_, _, err := c.Partitions().Create(context.Background(), &Partition{Name: "team-foo"}, nil)
		require.NoError(t, err)
	}
	// Create 2 auth methods
	method1 := ACLAuthMethod{
		Name:          "test_1",
		Type:          "kubernetes",
		Description:   "test 1",
		MaxTokenTTL:   260 * time.Second,
		Partition:     "team-foo",
		TokenLocality: "global",
		Config:        AuthMethodCreateKubernetesConfigHelper(),
	}

	created1, wm, err := acl.AuthMethodCreate(&method1, nil)

	require.NoError(t, err)
	require.NotNil(t, created1)
	require.NotEqual(t, "", created1.Name)
	require.NotEqual(t, 0, wm.RequestTime)

	method2 := ACLAuthMethod{
		Name:          "test_2",
		Type:          "kubernetes",
		Description:   "test 2",
		MaxTokenTTL:   0,
		TokenLocality: "local",
		Config:        AuthMethodCreateKubernetesConfigHelper(),
	}

	_, _, err = acl.AuthMethodCreate(&method2, nil)
	require.NoError(t, err)

	// List auth-methods in `team-foo` partition and check we have the right auth-method
	{
		entries, _, err := acl.AuthMethodList(&QueryOptions{
			Partition: "team-foo",
		})
		require.NoError(t, err)
		require.NotNil(t, entries)
		require.Equal(t, 1, len(entries))

		{
			entry := entries[0]
			require.Equal(t, "test_1", entry.Name)
			require.Equal(t, 260*time.Second, entry.MaxTokenTTL)
			require.Equal(t, "global", entry.TokenLocality)
		}
	}
	// List auth-methods in `default` partition and check we have the right auth-method
	{
		entries, _, err := acl.AuthMethodList(nil)
		require.NoError(t, err)
		require.NotNil(t, entries)
		require.Equal(t, 1, len(entries))

		{
			entry := entries[0]
			require.Equal(t, "test_2", entry.Name)
			require.Equal(t, time.Duration(0), entry.MaxTokenTTL)
			require.Equal(t, "local", entry.TokenLocality)
		}
	}
}

func TestAPI_ACLToken_ListFiltered_Partitioned(t *testing.T) {
	t.Parallel()
	c, s := makeACLClient(t)
	defer s.Stop()

	acl := c.ACL()
	s.WaitForSerfCheck(t)

	_, _, err := c.Partitions().Create(context.Background(), &Partition{Name: "ap1"}, nil)
	require.NoError(t, err)
	_, _, err = c.Namespaces().Create(&Namespace{Name: "ns1"}, nil)
	require.NoError(t, err)
	_, _, err = c.Namespaces().Create(&Namespace{Name: "ns1", Partition: "ap1"}, nil)
	require.NoError(t, err)

	for _, p := range []string{"default", "ap1"} {
		for _, n := range []string{"default", "ns1"} {
			created, _, err := acl.TokenCreate(&ACLToken{
				Partition:   p,
				Namespace:   n,
				Description: fmt.Sprintf("%s/%s", p, n),
				ServiceIdentities: []*ACLServiceIdentity{
					{ServiceName: "mysvc"},
				},
			}, nil)
			require.NoError(t, err)
			require.NotNil(t, created)
			require.NotEqual(t, "", created.AccessorID)
			require.NotEqual(t, "", created.SecretID)
		}
	}

	for _, p := range []string{"default", "ap1"} {
		for _, n := range []string{"default", "ns1"} {
			tokens, _, err := acl.TokenListFiltered(ACLTokenFilterOptions{
				ServiceName: "mysvc",
			}, &QueryOptions{
				Partition: p,
				Namespace: n,
			})
			require.NoError(t, err)
			require.Len(t, tokens, 1)
			require.Len(t, tokens[0].ServiceIdentities, 1)
			require.Equal(t, p, tokens[0].Partition)
			require.Equal(t, n, tokens[0].Namespace)
			require.Equal(t, fmt.Sprintf("%s/%s", p, n), tokens[0].Description)
			require.Equal(t, "mysvc", tokens[0].ServiceIdentities[0].ServiceName)
		}
	}
}
