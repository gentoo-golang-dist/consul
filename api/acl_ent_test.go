// +build consulent

package api

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAPI_ACLToken_CreateReadDelete_InPartition(t *testing.T) {
	t.Parallel()
	c, s := makeACLClient(t)
	defer s.Stop()

	_, _, err2 := c.Partitions().Create(context.Background(), &AdminPartition{Name: "foo-part"}, nil)
	require.NoError(t, err2)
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

func TestAPI_ACLToken_CreateUpdate_InPartition(t *testing.T) {
	t.Parallel()
	c, s := makeACLClient(t)
	defer s.Stop()
	acl := c.ACL()
	partition := "bar-part"
	fooPartition := "foo-part"
	_, _, err2 := c.Partitions().Create(context.Background(), &AdminPartition{Name: partition}, nil)
	require.NoError(t, err2)

	_, _, err2 = c.Partitions().Create(context.Background(), &AdminPartition{Name: fooPartition}, nil)
	require.NoError(t, err2)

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
