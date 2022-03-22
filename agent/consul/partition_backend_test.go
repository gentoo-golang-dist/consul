//go:build consulent
// +build consulent

package consul

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	gogrpc "google.golang.org/grpc"

	"github.com/hashicorp/consul/agent/pool"
	"github.com/hashicorp/consul/proto/pbcommongogo"
	"github.com/hashicorp/consul/proto/pbpartition"
	"github.com/hashicorp/consul/testrpc"
)

func TestPartitionBackend_ForwardToDC(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	_, s1 := testServerDC(t, "dc1")
	_, s2 := testServerDC(t, "dc2")

	joinWAN(t, s2, s1)

	testrpc.WaitForLeader(t, s1.RPC, "dc1")
	testrpc.WaitForLeader(t, s2.RPC, "dc2")

	// make a grpc client to dial s2 directly
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	t.Cleanup(cancel)

	conn, err := gogrpc.DialContext(ctx, s2.config.RPCAddr.String(),
		gogrpc.WithContextDialer(newServerDialer(s2.config.RPCAddr.String())),
		gogrpc.WithInsecure(),
		gogrpc.WithBlock())
	require.NoError(t, err)
	t.Cleanup(func() { conn.Close() })

	partitionClient := pbpartition.NewPartitionServiceClient(conn)

	// PartitionWriteRequest should fail when in dc2
	req := pbpartition.PartitionWriteRequest{
		Partition: pbpartition.Partition{
			Name:        "foo",
			Description: "test partition",
		},
	}
	_, err = partitionClient.Write(ctx, &req)
	require.Error(t, err)
	require.Contains(t, err.Error(), "admin partitions are only available in the primary datacenter")

	// PartitionWriteRequest should fail when forwarded to dc1 because partitions can't work with federation.
	req = pbpartition.PartitionWriteRequest{
		Partition: pbpartition.Partition{
			Name:        "foo",
			Description: "test partition",
		},
		TargetDatacenter: pbcommongogo.TargetDatacenter{
			Datacenter: "dc1",
		},
	}
	_, err = partitionClient.Write(ctx, &req)
	require.Contains(t, err.Error(), "partitions cannot be manipulated while datacenters are WAN federated")

	// Make sure the state store has not been updated on s1 or s2.
	dc1store := s1.FSM().State()
	_, partition, err := dc1store.PartitionRead(nil, req.Partition.Name)
	require.NoError(t, err)
	require.Nil(t, partition)

	// s2 should not have the partition
	dc2store := s2.FSM().State()
	_, partition, err = dc2store.PartitionRead(nil, req.Partition.Name)
	require.NoError(t, err)
	require.Nil(t, partition)
}

func TestPartitionBackend_ForwardToLeader(t *testing.T) {
	t.Parallel()

	_, conf1 := testServerConfig(t)
	server1, err := newServer(t, conf1)
	require.NoError(t, err)

	_, conf2 := testServerConfig(t)
	conf2.Bootstrap = false
	server2, err := newServer(t, conf2)
	require.NoError(t, err)

	// Join a 2nd server (not the leader)
	testrpc.WaitForLeader(t, server1.RPC, "dc1")
	joinLAN(t, server2, server1)
	testrpc.WaitForLeader(t, server2.RPC, "dc1")

	// Make a write call to server2 and make sure it gets forwarded to server1
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)

	// Dial server2 directly
	conn, err := gogrpc.DialContext(ctx, server2.config.RPCAddr.String(),
		gogrpc.WithContextDialer(newServerDialer(server2.config.RPCAddr.String())),
		gogrpc.WithInsecure(),
		gogrpc.WithBlock())
	require.NoError(t, err)
	t.Cleanup(func() { conn.Close() })

	partitionClient := pbpartition.NewPartitionServiceClient(conn)

	runStep(t, "forward a write", func(t *testing.T) {
		// Do the grpc Write call to server2
		req := pbpartition.PartitionWriteRequest{
			Partition: pbpartition.Partition{
				Name:        "foo",
				Description: "test partition",
			},
		}
		_, err := partitionClient.Write(ctx, &req)
		require.NoError(t, err)

		// Make sure the state store has been updated on the leader, indicating a forwarded request
		store := server1.FSM().State()
		_, partition, err := store.PartitionRead(nil, req.Partition.Name)
		require.NoError(t, err)
		require.Equal(t, partition.Name, req.Partition.Name)
		require.Equal(t, partition.Description, req.Partition.Description)
	})

	runStep(t, "forward a delete", func(t *testing.T) {
		// Do the grpc Delete call to server2
		req := pbpartition.PartitionDeleteRequest{
			Name: "foo",
		}
		_, err := partitionClient.Delete(ctx, &req)
		require.NoError(t, err)

		// Make sure the state store has been updated on the leader, indicating a forwarded request
		store := server1.FSM().State()
		_, partition, err := store.PartitionRead(nil, req.Name)
		require.NoError(t, err)
		require.False(t, partition.IsActive())
	})
}

func newServerDialer(serverAddr string) func(context.Context, string) (net.Conn, error) {
	return func(ctx context.Context, addr string) (net.Conn, error) {
		d := net.Dialer{}
		conn, err := d.DialContext(ctx, "tcp", serverAddr)
		if err != nil {
			return nil, err
		}

		_, err = conn.Write([]byte{byte(pool.RPCGRPC)})
		if err != nil {
			conn.Close()
			return nil, err
		}

		return conn, nil
	}
}
