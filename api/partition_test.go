//go:build consulent
// +build consulent

package api

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAPI_Partitions(t *testing.T) {
	t.Parallel()
	c, s := makeClient(t)
	defer s.Stop()

	partitions := c.Partitions()

	ctx := context.Background()
	for _, pName := range []string{"test1", "test2"} {
		p := AdminPartition{
			Name: pName,
		}
		_, _, err := partitions.Create(ctx, &p, nil)
		require.NoError(t, err)
	}

	t.Run("Create Nameless", func(t *testing.T) {
		p := AdminPartition{
			Description: "foo",
		}

		_, _, err := partitions.Create(ctx, &p, nil)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Must specify a Name for Partition creation")
	})

	t.Run("Create", func(t *testing.T) {
		p, _, err := partitions.Create(ctx, &AdminPartition{
			Name:        "foo",
			Description: "This is a test partition",
		}, nil)

		require.NoError(t, err)
		require.NotNil(t, p)
		require.NotNil(t, p.Description)
		require.Nil(t, p.DeletedAt)
	})

	t.Run("Update Nameless", func(t *testing.T) {
		p := AdminPartition{
			Description: "foo",
		}

		_, _, err := partitions.Update(ctx, &p, nil)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Must specify a Name for Partition updating")
	})

	t.Run("Update", func(t *testing.T) {
		ns, _, err := partitions.Update(ctx, &AdminPartition{
			Name:        "foo",
			Description: "updated description",
		}, nil)

		require.NoError(t, err)
		require.NotNil(t, ns)
		require.Equal(t, "updated description", ns.Description)
	})

	t.Run("List", func(t *testing.T) {
		partitionList, _, err := partitions.List(ctx, nil)

		require.NoError(t, err)
		require.Len(t, partitionList.Partitions, 4)

		found := make(map[string]struct{})
		for _, ns := range partitionList.Partitions {
			found[ns.Name] = struct{}{}
		}

		require.Contains(t, found, "default")
		require.Contains(t, found, "foo")
		require.Contains(t, found, "test1")
		require.Contains(t, found, "test2")
	})

	t.Run("Delete", func(t *testing.T) {
		_, err := partitions.Delete(ctx, "foo", nil)
		require.NoError(t, err)

		// due to deferred deletion the partition might still exist
		// this checks that we get a nil return or that the obj has
		// the deletion mark
		p, _, err := partitions.Read(ctx, "foo", nil)
		require.NoError(t, err)
		if p != nil {
			require.NotNil(t, p.DeletedAt)
			require.False(t, p.DeletedAt.IsZero())
		}
	})
}
