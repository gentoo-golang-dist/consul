// +build consulent

package partition_test

import (
	"context"
	"fmt"
	"net"
	"testing"
	"time"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/consul"
	"github.com/hashicorp/consul/agent/consul/state"
	"github.com/hashicorp/consul/agent/pool"
	"github.com/hashicorp/consul/agent/router"
	"github.com/hashicorp/consul/agent/rpc/partition"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/agent/token"
	"github.com/hashicorp/consul/proto/pbpartition"
	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/hashicorp/consul/testrpc"
	"github.com/hashicorp/consul/tlsutil"
	"github.com/hashicorp/consul/types"
	"github.com/hashicorp/go-hclog"
	"github.com/hashicorp/go-uuid"
	"github.com/stretchr/testify/require"
	"golang.org/x/sync/errgroup"
	gogrpc "google.golang.org/grpc"
)

const (
	testPolicyOperatorReadID  = "43fed171-ad1d-4d3b-9df3-c99c1c835c37"
	testPolicyOperatorWriteID = "cddb0821-e720-4411-bbdd-cc62ce417eac"

	testTokenOperatorReadSecret  = "9a83c138-a0c7-40f1-89fa-6acf9acd78f5"
	testTokenOperatorWriteSecret = "91f90a41-0840-4afe-b615-68745f9e16c1"

	testPartitionRootToken = "dea446ab-9483-452e-8c09-a130a14ca598"
)

func TestPartitionBackend_Read(t *testing.T) {
	server, _, conn := newTestServer(t, nil)
	client := pbpartition.NewPartitionServiceClient(conn)
	defer server.Shutdown()

	req := pbpartition.PartitionReadRequest{
		Name: "foo",
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	resp, err := client.Read(ctx, &req)
	require.NoError(t, err)
	require.Equal(t, resp.Partition.Description, "asdf")
}

func TestPartitionBackend_Read_ACLDeny(t *testing.T) {
	server, _, conn := newTestServerWithACLs(t)
	client := pbpartition.NewPartitionServiceClient(conn)
	defer server.Shutdown()

	// Read with anonymous token, should fail
	req := pbpartition.PartitionReadRequest{
		Name: "foo",
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	_, err := client.Read(ctx, &req)
	require.Error(t, err)

	// Use a token with operator read, should succeed
	req.Token = testTokenOperatorReadSecret
	resp, err := client.Read(ctx, &req)
	require.NoError(t, err)
	require.Equal(t, resp.Partition.Description, "asdf")
}

func TestPartitionBackend_Write(t *testing.T) {
	server, backend, conn := newTestServer(t, nil)
	client := pbpartition.NewPartitionServiceClient(conn)
	defer server.Shutdown()

	req := pbpartition.PartitionWriteRequest{
		Partition: pbpartition.AdminPartition{
			Name:        "foo",
			Description: "updated",
		},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	_, err := client.Write(ctx, &req)
	require.NoError(t, err)

	_, partition, err := backend.Store().PartitionRead("foo")
	require.NoError(t, err)
	require.Equal(t, partition.Description, "updated")
}

func TestPartitionBackend_Write_ACLDeny(t *testing.T) {
	server, backend, conn := newTestServerWithACLs(t)
	client := pbpartition.NewPartitionServiceClient(conn)
	defer server.Shutdown()

	// Write with anonymous token, should fail
	req := pbpartition.PartitionWriteRequest{
		Partition: pbpartition.AdminPartition{
			Name:        "foo",
			Description: "updated-acl",
		},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	_, err := client.Write(ctx, &req)
	require.Error(t, err)

	// Use a token with operator write, should succeed
	req.Token = testTokenOperatorWriteSecret
	_, err = client.Write(ctx, &req)
	require.NoError(t, err)

	_, partition, err := backend.Store().PartitionRead("foo")
	require.NoError(t, err)
	require.Equal(t, partition.Description, "updated-acl")
}

func TestPartitionBackend_Delete(t *testing.T) {
	server, backend, conn := newTestServer(t, nil)
	client := pbpartition.NewPartitionServiceClient(conn)
	defer server.Shutdown()

	req := pbpartition.PartitionDeleteRequest{
		Name: "foo",
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	_, err := client.Delete(ctx, &req)
	require.NoError(t, err)

	_, partition, err := backend.Store().PartitionRead("foo")
	require.NoError(t, err)
	require.False(t, partition.IsActive())
}

func TestPartitionBackend_Delete_ACLDeny(t *testing.T) {
	server, backend, conn := newTestServerWithACLs(t)
	client := pbpartition.NewPartitionServiceClient(conn)
	defer server.Shutdown()

	// Delete with anonymous token, should fail
	req := pbpartition.PartitionDeleteRequest{
		Name: "foo",
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	_, err := client.Delete(ctx, &req)
	require.Error(t, err)

	// Use a token with operator write, should succeed
	req.Token = testTokenOperatorWriteSecret
	_, err = client.Delete(ctx, &req)
	require.NoError(t, err)

	_, partition, err := backend.Store().PartitionRead("foo")
	require.NoError(t, err)
	require.False(t, partition.IsActive())
}

func TestPartitionBackend_List(t *testing.T) {
	server, _, conn := newTestServer(t, nil)
	client := pbpartition.NewPartitionServiceClient(conn)
	defer server.Shutdown()

	req := pbpartition.PartitionListRequest{}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	resp, err := client.List(ctx, &req)
	require.NoError(t, err)
	require.Len(t, resp.Partitions, 2)
	require.Equal(t, resp.Partitions[0].Name, "bar")
	require.Equal(t, resp.Partitions[1].Name, "foo")
}

func TestPartitionBackend_List_ACLDeny(t *testing.T) {
	server, _, conn := newTestServerWithACLs(t)
	client := pbpartition.NewPartitionServiceClient(conn)
	defer server.Shutdown()

	// List with anonymous token, should fail
	req := pbpartition.PartitionListRequest{}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	_, err := client.List(ctx, &req)
	require.Error(t, err)

	// Use a token with operator read, should succeed
	req.Token = testTokenOperatorReadSecret
	resp, err := client.List(ctx, &req)
	require.NoError(t, err)
	require.Len(t, resp.Partitions, 2)
	require.Equal(t, resp.Partitions[0].Name, "bar")
	require.Equal(t, resp.Partitions[1].Name, "foo")
}

func newTestServerWithACLs(t *testing.T) (*consul.Server, partition.Backend, *gogrpc.ClientConn) {
	server, backend, conn := newTestServer(t, func(conf *consul.Config) {
		conf.ACLDatacenter = "dc1"
		conf.ACLsEnabled = true
		conf.ACLMasterToken = testPartitionRootToken
		conf.ACLDefaultPolicy = "deny"
		conf.Build = "1.7.0"
	})

	store := backend.Store()
	policies := structs.ACLPolicies{
		{
			ID:     testPolicyOperatorReadID,
			Name:   "operator-read",
			Rules:  `operator = "read"`,
			Syntax: acl.SyntaxCurrent,
		},
		{
			ID:     testPolicyOperatorWriteID,
			Name:   "operator-write",
			Rules:  `operator = "write"`,
			Syntax: acl.SyntaxCurrent,
		},
	}
	require.NoError(t, store.ACLPolicyBatchSet(100, policies))

	tokens := structs.ACLTokens{
		&structs.ACLToken{
			AccessorID:  "22500c91-723c-4335-be8a-6697417dc35b",
			SecretID:    testTokenOperatorReadSecret,
			Description: "operator read",
			Policies: []structs.ACLTokenPolicyLink{
				{
					ID: testPolicyOperatorReadID,
				},
			},
		},
		&structs.ACLToken{
			AccessorID:  "de924f93-cfec-404c-9a7e-c1c9b96b8cae",
			SecretID:    testTokenOperatorWriteSecret,
			Description: "operator write",
			Policies: []structs.ACLTokenPolicyLink{
				{
					ID: testPolicyOperatorWriteID,
				},
			},
		},
	}
	require.NoError(t, store.ACLTokenBatchSet(101, tokens, state.ACLTokenSetOptions{}))

	return server, backend, conn
}

func newTestServer(t *testing.T, cb func(conf *consul.Config)) (*consul.Server, partition.Backend, *gogrpc.ClientConn) {
	conf := consul.DefaultConfig()
	dir := testutil.TempDir(t, "consul")

	conf.Bootstrap = true
	conf.Datacenter = "dc1"
	conf.DataDir = dir
	conf.RPCAddr = &net.TCPAddr{IP: []byte{127, 0, 0, 1}, Port: 2345}
	conf.RaftConfig.ElectionTimeout = 200 * time.Millisecond
	conf.RaftConfig.LeaderLeaseTimeout = 100 * time.Millisecond
	conf.RaftConfig.HeartbeatTimeout = 200 * time.Millisecond
	nodeID, err := uuid.GenerateUUID()
	if err != nil {
		t.Fatal(err)
	}
	conf.NodeID = types.NodeID(nodeID)

	if cb != nil {
		cb(conf)
	}

	server, err := consul.NewServer(conf, newDefaultDeps(t, conf))
	require.NoError(t, err)

	testrpc.WaitForLeader(t, server.RPC, "dc1")

	backend := consul.NewPartitionBackend(server)
	handler := &partition.Server{Backend: backend, Logger: hclog.New(nil)}

	grpcServer := gogrpc.NewServer()
	pbpartition.RegisterPartitionServiceServer(grpcServer, handler)

	lis, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { lis.Close() })

	g := new(errgroup.Group)
	g.Go(func() error {
		return grpcServer.Serve(lis)
	})
	t.Cleanup(func() {
		if grpcServer.Stop(); err != nil {
			t.Logf("grpc server shutdown: %v", err)
		}
		if err := g.Wait(); err != nil {
			t.Logf("grpc server error: %v", err)
		}
	})

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)

	conn, err := gogrpc.DialContext(ctx, lis.Addr().String(), gogrpc.WithInsecure())
	require.NoError(t, err)
	t.Cleanup(func() { conn.Close() })

	createTestPartitions(t, backend.Store())

	return server, backend, conn
}

func createTestPartitions(t *testing.T, store partition.Store) {
	require.NoError(t, store.PartitionWrite(10, &pbpartition.AdminPartition{
		Name:        "foo",
		Description: "asdf",
	}))
	require.NoError(t, store.PartitionWrite(11, &pbpartition.AdminPartition{
		Name:        "bar",
		Description: "qwer",
	}))
}

// todo: remove duplication between this and agent/consul tests
func newDefaultDeps(t *testing.T, c *consul.Config) consul.Deps {
	t.Helper()

	logger := hclog.NewInterceptLogger(&hclog.LoggerOptions{
		Name:   c.NodeName,
		Level:  hclog.Debug,
		Output: testutil.NewLogBuffer(t),
	})

	tls, err := tlsutil.NewConfigurator(c.ToTLSUtilConfig(), logger)
	require.NoError(t, err, "failed to create tls configuration")

	r := router.NewRouter(logger, c.Datacenter, fmt.Sprintf("%s.%s", c.NodeName, c.Datacenter), nil)

	connPool := &pool.ConnPool{
		Server:          false,
		SrcAddr:         c.RPCSrcAddr,
		Logger:          logger.StandardLogger(&hclog.StandardLoggerOptions{InferLevels: true}),
		MaxTime:         2 * time.Minute,
		MaxStreams:      4,
		TLSConfigurator: tls,
		Datacenter:      c.Datacenter,
	}

	return consul.Deps{
		Logger:          logger,
		TLSConfigurator: tls,
		Tokens:          new(token.Store),
		Router:          r,
		ConnPool:        connPool,
	}
}
