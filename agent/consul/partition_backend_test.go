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
	"github.com/hashicorp/consul/proto/pbpartition"
	"github.com/hashicorp/consul/testrpc"
)

func TestPartitionBackend_ForwardToLeader(t *testing.T) {
	t.Parallel()

	_, conf1 := testServerConfig(t)
	server1, err := newServer(t, conf1)
	require.NoError(t, err)
	defer server1.Shutdown()

	_, conf2 := testServerConfig(t)
	conf2.Bootstrap = false
	server2, err := newServer(t, conf2)
	require.NoError(t, err)
	defer server2.Shutdown()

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

	// Do the grpc Write call to server2
	req := pbpartition.PartitionWriteRequest{
		Partition: pbpartition.AdminPartition{
			Name:        "foo",
			Description: "test partition",
		},
	}
	_, err = partitionClient.Write(ctx, &req)
	require.NoError(t, err)

	// Make sure the state store has been updated on the leader, indicating a forwarded request
	store := server1.FSM().State()
	_, partition, err := store.PartitionRead(nil, req.Partition.Name)
	require.NoError(t, err)
	require.Equal(t, partition.Name, req.Partition.Name)
	require.Equal(t, partition.Description, req.Partition.Description)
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
