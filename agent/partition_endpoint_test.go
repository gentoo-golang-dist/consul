// +build consulent

package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hashicorp/consul/proto/pbpartition"
	"github.com/hashicorp/consul/testrpc"
	"github.com/stretchr/testify/require"
)

func TestHTTP_Partition_Create(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	a := NewTestAgent(t, "")
	defer a.Shutdown()

	testrpc.WaitForTestAgent(t, a.RPC, "dc1")

	t.Run("No Body", func(t *testing.T) {
		req, err := http.NewRequest("PUT", "/v1/partition", nil)
		require.NoError(t, err)
		resp := httptest.NewRecorder()
		partition, err := a.srv.PartitionCreate(resp, req)
		require.Error(t, err)
		require.Contains(t, err.Error(), "The Partition definition must be provided in the body")
		require.Nil(t, partition)
	})

	t.Run("Body Invalid", func(t *testing.T) {
		req, err := http.NewRequest("PUT", "/v1/partition", bytes.NewReader([]byte("abc")))
		require.NoError(t, err)
		resp := httptest.NewRecorder()
		partition, err := a.srv.PartitionCreate(resp, req)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Partition decoding failed:")
		require.Nil(t, partition)
	})

	t.Run("No Name", func(t *testing.T) {
		req, err := http.NewRequest("PUT", "/v1/partition",
			bytes.NewReader([]byte(`{"Description": "no name"}`)))
		require.NoError(t, err)
		resp := httptest.NewRecorder()
		partition, err := a.srv.PartitionCreate(resp, req)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Partition name is required")
		require.Nil(t, partition)
	})

	t.Run("RPC Error", func(t *testing.T) {
		req, err := http.NewRequest("PUT", "/v1/partition",
			bytes.NewReader([]byte(`{"Name": "no spaces allowed"}`)))
		require.NoError(t, err)
		resp := httptest.NewRecorder()
		partition, err := a.srv.PartitionCreate(resp, req)
		require.Error(t, err)
		require.Contains(t, err.Error(), "is not a valid DNS hostname")
		require.Nil(t, partition)
	})

	t.Run("Create", func(t *testing.T) {
		ns := &pbpartition.AdminPartition{
			Name:        "foo",
			Description: "newly created partition",
		}

		bodyBytes, err := json.Marshal(ns)
		require.NoError(t, err)

		req, err := http.NewRequest("PUT", "/v1/partition", bytes.NewReader(bodyBytes))
		require.NoError(t, err)
		resp := httptest.NewRecorder()
		partitionRaw, err := a.srv.PartitionCreate(resp, req)
		require.NoError(t, err)
		require.NotNil(t, partitionRaw)
		partition, ok := partitionRaw.(*pbpartition.AdminPartition)
		require.True(t, ok)
		require.NotNil(t, partition)
		require.Equal(t, "foo", partition.Name)
		require.Equal(t, "newly created partition", partition.Description)
		require.NotEqual(t, uint64(0), partition.CreateIndex)
		require.NotEqual(t, uint64(0), partition.ModifyIndex)
	})
}

func TestHTTP_Partition_Update(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	a := NewTestAgent(t, "")
	defer a.Shutdown()

	testrpc.WaitForTestAgent(t, a.RPC, "dc1")

	t.Run("No Name in URL", func(t *testing.T) {
		req, err := http.NewRequest("PUT", "/v1/partition/", nil)
		require.NoError(t, err)
		resp := httptest.NewRecorder()
		partition, err := a.srv.PartitionCRUD(resp, req)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Missing partition name")
		require.Nil(t, partition)
	})

	t.Run("No Body", func(t *testing.T) {
		req, err := http.NewRequest("PUT", "/v1/partition/foo", nil)
		require.NoError(t, err)
		resp := httptest.NewRecorder()
		partition, err := a.srv.PartitionCRUD(resp, req)
		require.Error(t, err)
		require.Contains(t, err.Error(), "The Partition definition must be provided in the body")
		require.Nil(t, partition)
	})

	t.Run("Body Invalid", func(t *testing.T) {
		req, err := http.NewRequest("PUT", "/v1/partition/foo", bytes.NewReader([]byte("abc")))
		require.NoError(t, err)
		resp := httptest.NewRecorder()
		partition, err := a.srv.PartitionCRUD(resp, req)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Partition decoding failed:")
		require.Nil(t, partition)
	})

	t.Run("Name Mismatch", func(t *testing.T) {
		req, err := http.NewRequest("PUT", "/v1/partition/foo",
			bytes.NewReader([]byte(`{"Name": "bar", "Description": "no name"}`)))
		require.NoError(t, err)
		resp := httptest.NewRecorder()
		partition, err := a.srv.PartitionCRUD(resp, req)
		require.Error(t, err)
		require.Contains(t, err.Error(), `Partition name in the payload ( "bar" ) and URL ( "foo" ) do not match.`)
		require.Nil(t, partition)
	})

	t.Run("RPC Error", func(t *testing.T) {
		req, err := http.NewRequest("PUT", "/v1/partition/_foo_",
			bytes.NewReader([]byte(`{"Name": "_foo_"}`)))
		require.NoError(t, err)
		resp := httptest.NewRecorder()
		partition, err := a.srv.PartitionCRUD(resp, req)
		require.Error(t, err)
		require.Contains(t, err.Error(), "not a valid DNS hostname")
		require.Nil(t, partition)
	})

	t.Run("Update", func(t *testing.T) {
		partition := &pbpartition.AdminPartition{
			Description: "foo",
		}

		bodyBytes, err := json.Marshal(partition)
		require.NoError(t, err)

		req, err := http.NewRequest("PUT", "/v1/partition/foo", bytes.NewReader(bodyBytes))
		require.NoError(t, err)
		resp := httptest.NewRecorder()
		partitionRaw, err := a.srv.PartitionCRUD(resp, req)
		require.NoError(t, err)
		require.NotNil(t, partitionRaw)
		partition, ok := partitionRaw.(*pbpartition.AdminPartition)
		t.Logf("%T, %#v", partitionRaw, partitionRaw)
		require.True(t, ok)
		require.NotNil(t, partition)
		require.Equal(t, "foo", partition.Name)
		require.Equal(t, "foo", partition.Description)
		require.NotEqual(t, uint64(0), partition.CreateIndex)
		require.NotEqual(t, uint64(0), partition.ModifyIndex)
	})
}

func TestHTTP_Partition_Read(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	a := NewTestAgent(t, "")
	defer a.Shutdown()

	testrpc.WaitForTestAgent(t, a.RPC, "dc1")

	req := pbpartition.PartitionWriteRequest{
		Partition: pbpartition.AdminPartition{
			Name: "foo",
		},
	}
	_, err := a.rpcClientPartitions.Write(context.TODO(), &req)
	require.NoError(t, err)

	t.Run("Not Found", func(t *testing.T) {
		req, err := http.NewRequest("GET", "/v1/partition/not-found", nil)
		require.NoError(t, err)
		resp := httptest.NewRecorder()
		partition, err := a.srv.PartitionCRUD(resp, req)
		require.Error(t, err)
		_, ok := err.(NotFoundError)
		require.True(t, ok)
		require.Contains(t, err.Error(), "Partition not found")
		require.Nil(t, partition)
	})

	t.Run("No Name in URL", func(t *testing.T) {
		req, err := http.NewRequest("GET", "/v1/partition/", nil)
		require.NoError(t, err)
		resp := httptest.NewRecorder()
		partition, err := a.srv.PartitionCRUD(resp, req)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Missing partition name")
		require.Nil(t, partition)
	})

	t.Run("Read", func(t *testing.T) {
		req, err := http.NewRequest("GET", "/v1/partition/foo", nil)
		require.NoError(t, err)
		resp := httptest.NewRecorder()
		partitionRaw, err := a.srv.PartitionCRUD(resp, req)
		require.NoError(t, err)
		require.NotNil(t, partitionRaw)
		partition, ok := partitionRaw.(*pbpartition.AdminPartition)
		require.True(t, ok)
		require.Equal(t, "foo", partition.Name)
		require.NotEqual(t, uint64(0), partition.CreateIndex)
		require.NotEqual(t, uint64(0), partition.ModifyIndex)
	})
}

func TestHTTP_Partition_List(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	a := NewTestAgent(t, "")
	defer a.Shutdown()

	testrpc.WaitForTestAgent(t, a.RPC, "dc1")

	writeReq := pbpartition.PartitionWriteRequest{
		Partition: pbpartition.AdminPartition{
			Name: "foo",
		},
	}
	_, err := a.rpcClientPartitions.Write(context.TODO(), &writeReq)
	require.NoError(t, err)

	writeReq = pbpartition.PartitionWriteRequest{
		Partition: pbpartition.AdminPartition{
			Name: "bar",
		},
	}
	_, err = a.rpcClientPartitions.Write(context.TODO(), &writeReq)
	require.NoError(t, err)

	req, err := http.NewRequest("GET", "/v1/partitions", nil)
	require.NoError(t, err)
	resp := httptest.NewRecorder()
	raw, err := a.srv.PartitionList(resp, req)
	require.NoError(t, err)
	require.NotNil(t, raw)
	partitions, ok := raw.(*pbpartition.PartitionListResponse)
	require.True(t, ok)
	require.Len(t, partitions.Partitions, 2)

	partitionTracker := map[string]bool{
		"foo": false,
		"bar": false,
		// "default": false, todo(partitions): re-add when default partition is created automatically
	}

	for _, partition := range partitions.Partitions {
		alreadyFound, ok := partitionTracker[partition.Name]
		require.True(t, ok, "Partition %q not expected in listing", partition.Name)
		require.False(t, alreadyFound, "Partition %q is duplicated in listing", partition.Name)
		partitionTracker[partition.Name] = true
	}

	for partitionName, found := range partitionTracker {
		require.True(t, found, "Partition %q not in listing", partitionName)
	}
}

func TestHTTP_Partition_Delete(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	a := NewTestAgent(t, "")
	defer a.Shutdown()

	testrpc.WaitForTestAgent(t, a.RPC, "dc1", testrpc.WithToken(TestDefaultMasterToken))

	writeReq := pbpartition.PartitionWriteRequest{
		Partition: pbpartition.AdminPartition{
			Name: "foo",
		},
	}
	_, err := a.rpcClientPartitions.Write(context.TODO(), &writeReq)
	require.NoError(t, err)

	t.Run("No Name in URL", func(t *testing.T) {
		req, err := http.NewRequest("DELETE", "/v1/partition/", nil)
		require.NoError(t, err)
		resp := httptest.NewRecorder()
		ns, err := a.srv.PartitionCRUD(resp, req)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Missing partition name")
		require.Nil(t, ns)
	})

	t.Run("Delete", func(t *testing.T) {
		req, err := http.NewRequest("DELETE", "/v1/partition/foo", nil)
		require.NoError(t, err)
		resp := httptest.NewRecorder()
		obj, err := a.srv.PartitionCRUD(resp, req)
		require.NoError(t, err)
		require.Nil(t, obj)
	})
}
