//go:build consulent

package partition_test

import (
	"context"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/go-hclog"
	"github.com/hashicorp/go-uuid"
	"github.com/stretchr/testify/require"
	gogrpc "google.golang.org/grpc"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/consul"
	"github.com/hashicorp/consul/agent/consul/state"
	"github.com/hashicorp/consul/agent/consul/stream"
	"github.com/hashicorp/consul/agent/grpc-external/limiter"
	grpc "github.com/hashicorp/consul/agent/grpc-internal"
	"github.com/hashicorp/consul/agent/grpc-internal/balancer"
	"github.com/hashicorp/consul/agent/grpc-internal/resolver"
	"github.com/hashicorp/consul/agent/grpc-internal/services/partition"
	"github.com/hashicorp/consul/agent/licensemanager"
	"github.com/hashicorp/consul/agent/pool"
	"github.com/hashicorp/consul/agent/router"
	"github.com/hashicorp/consul/agent/rpc/middleware"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/agent/token"
	"github.com/hashicorp/consul/proto/private/pbcommon"
	"github.com/hashicorp/consul/proto/private/pbpartition"
	"github.com/hashicorp/consul/sdk/freeport"
	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/hashicorp/consul/testrpc"
	"github.com/hashicorp/consul/tlsutil"
	"github.com/hashicorp/consul/types"
)

// TODO(partitions): don't hard code ports like 8302

func TestService_IntegrationWithBackend_Read(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	s := newTestServer(t, nil)
	client := pbpartition.NewPartitionServiceClient(s.ClientConn(t))

	req := pbpartition.PartitionReadRequest{Name: "foo"}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	resp, err := client.Read(ctx, &req)
	require.NoError(t, err)
	require.Equal(t, resp.Partition.Description, "asdf")
}

func TestService_IntegrationWithBackend_Write(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	s := newTestServer(t, nil)
	client := pbpartition.NewPartitionServiceClient(s.ClientConn(t))

	req := pbpartition.PartitionWriteRequest{
		Partition: &pbpartition.Partition{
			Name:        "foo",
			Description: "updated",
		},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	_, err := client.Write(ctx, &req)
	require.NoError(t, err)

	_, partition, err := s.Backend.Store().PartitionRead(nil, "foo")
	require.NoError(t, err)
	require.Equal(t, partition.Description, "updated")
}

func TestService_IntegrationWithBackend_Write_NonPrimary(t *testing.T) {
	s2 := newTestServer(t, func(c *consul.Config) {
		c.Datacenter = "dc2"
		c.PrimaryDatacenter = "dc1"
	})
	client2 := pbpartition.NewPartitionServiceClient(s2.ClientConn(t))

	req2 := pbpartition.PartitionWriteRequest{
		Partition: &pbpartition.Partition{
			Name:        "foo",
			Description: "updated",
		},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	_, err := client2.Write(ctx, &req2)
	require.Error(t, err)
	require.Contains(t, err.Error(), "admin partitions are only available in the primary datacenter")
}

func TestService_IntegrationWithBackend_Delete(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	s := newTestServer(t, nil)
	client := pbpartition.NewPartitionServiceClient(s.ClientConn(t))

	req := pbpartition.PartitionDeleteRequest{Name: "foo"}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	_, err := client.Delete(ctx, &req)
	require.NoError(t, err)

	_, partition, err := s.Backend.Store().PartitionRead(nil, "foo")
	require.NoError(t, err)
	require.False(t, partition.IsActive())
}

func TestService_IntegrationWithBackend_List(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	s := newTestServer(t, nil)
	client := pbpartition.NewPartitionServiceClient(s.ClientConn(t))

	req := pbpartition.PartitionListRequest{}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	resp, err := client.List(ctx, &req)
	require.NoError(t, err)
	require.Len(t, resp.Partitions, 4)
	require.Equal(t, resp.Partitions[0].Name, "bar")
	require.Equal(t, resp.Partitions[1].Name, "baz")
	require.Equal(t, resp.Partitions[2].Name, "default")
	require.Equal(t, resp.Partitions[3].Name, "foo")
}

const (
	testPolicyOperatorReadID  = "43fed171-ad1d-4d3b-9df3-c99c1c835c37"
	testPolicyOperatorWriteID = "cddb0821-e720-4411-bbdd-cc62ce417eac"

	testTokenOperatorReadSecret  = "9a83c138-a0c7-40f1-89fa-6acf9acd78f5"
	testTokenOperatorWriteSecret = "91f90a41-0840-4afe-b615-68745f9e16c1"

	testPartitionRootToken = "dea446ab-9483-452e-8c09-a130a14ca598"
)

func TestService_IntegrationWithBackend_ACLAuthorize(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	s := newTestServerWithACLs(t)
	client := pbpartition.NewPartitionServiceClient(s.ClientConn(t))
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)

	t.Run("read-deny", func(t *testing.T) {
		req := pbpartition.PartitionReadRequest{
			Name: "foo",
		}
		_, err := client.Read(ctx, &req)
		testutil.RequireErrorContains(t, err, acl.ErrPermissionDenied.Error())
	})
	t.Run("read-allow", func(t *testing.T) {
		req := pbpartition.PartitionReadRequest{
			Name:        "foo",
			ReadRequest: &pbcommon.ReadRequest{Token: testTokenOperatorReadSecret},
		}
		resp, err := client.Read(ctx, &req)
		require.NoError(t, err)
		require.Equal(t, resp.Partition.Description, "asdf")
	})

	t.Run("write-deny", func(t *testing.T) {
		req := pbpartition.PartitionWriteRequest{
			Partition: &pbpartition.Partition{
				Name:        "foo",
				Description: "updated-acl",
			},
		}
		_, err := client.Write(ctx, &req)
		testutil.RequireErrorContains(t, err, acl.ErrPermissionDenied.Error())
	})
	t.Run("write-allow", func(t *testing.T) {
		req := pbpartition.PartitionWriteRequest{
			Partition: &pbpartition.Partition{
				Name:        "foo",
				Description: "updated-acl",
			},
			WriteRequest: &pbcommon.WriteRequest{Token: testTokenOperatorWriteSecret},
		}
		_, err := client.Write(ctx, &req)
		require.NoError(t, err)

		_, partition, err := s.Backend.Store().PartitionRead(nil, "foo")
		require.NoError(t, err)
		require.Equal(t, partition.Description, "updated-acl")
	})

	t.Run("delete-deny", func(t *testing.T) {
		req := pbpartition.PartitionDeleteRequest{
			Name: "foo",
		}
		_, err := client.Delete(ctx, &req)
		testutil.RequireErrorContains(t, err, acl.ErrPermissionDenied.Error())
	})
	t.Run("delete-allow", func(t *testing.T) {
		// Create a partition to delete.
		err := s.Backend.Apply().Write(&pbpartition.PartitionWriteRequest{
			Partition: &pbpartition.Partition{
				Name:        "to-delete",
				Description: "something",
			},
			WriteRequest: &pbcommon.WriteRequest{Token: testTokenOperatorWriteSecret},
		})
		require.NoError(t, err)

		_, partition, err := s.Backend.Store().PartitionRead(nil, "to-delete")
		require.NoError(t, err)
		require.True(t, partition.IsActive())

		req := pbpartition.PartitionDeleteRequest{
			Name:         "to-delete",
			WriteRequest: &pbcommon.WriteRequest{Token: testTokenOperatorWriteSecret},
		}
		_, err = client.Delete(ctx, &req)
		require.NoError(t, err)

		idx, partition, err := s.Backend.Store().PartitionRead(nil, "to-delete")
		require.NoError(t, err)
		require.False(t, partition.IsActive())

		// To the real purge so that other tests don't see this partition
		err = s.Server.FSM().State().PartitionDelete(idx+1, "to-delete")
		require.NoError(t, err)
	})

	t.Run("list-deny", func(t *testing.T) {
		req := pbpartition.PartitionListRequest{}
		_, err := client.List(ctx, &req)
		testutil.RequireErrorContains(t, err, acl.ErrPermissionDenied.Error())
	})
	t.Run("list-allow", func(t *testing.T) {
		req := pbpartition.PartitionListRequest{
			ReadRequest: &pbcommon.ReadRequest{Token: testTokenOperatorReadSecret},
		}
		resp, err := client.List(ctx, &req)
		require.NoError(t, err)
		require.Len(t, resp.Partitions, 4)
		require.Equal(t, resp.Partitions[0].Name, "bar")
		require.Equal(t, resp.Partitions[1].Name, "baz")
		require.Equal(t, resp.Partitions[2].Name, "default")
		require.Equal(t, resp.Partitions[3].Name, "foo")
	})
}

func TestService_IntegrationWithBackend_DisableGossip(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	s := newTestServer(t, nil)
	client := pbpartition.NewPartitionServiceClient(s.ClientConn(t))
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)

	t.Run("prevent-default-partition-gossip-disabling", func(t *testing.T) {
		req := pbpartition.PartitionWriteRequest{
			Partition: &pbpartition.Partition{
				Name:          "default",
				DisableGossip: true,
			},
		}
		_, err := client.Write(ctx, &req)
		require.Error(t, err)
	})

	t.Run("allow-disabling-gossip", func(t *testing.T) {
		req := pbpartition.PartitionWriteRequest{
			Partition: &pbpartition.Partition{
				Name:          "blah",
				DisableGossip: true,
			},
		}

		_, err := client.Write(ctx, &req)
		require.NoError(t, err)
	})
}

func newTestServerWithACLs(t *testing.T) testServer {
	t.Helper()
	s := newTestServer(t, func(conf *consul.Config) {
		conf.PrimaryDatacenter = "dc1"
		conf.ACLsEnabled = true
		conf.ACLInitialManagementToken = testPartitionRootToken
		conf.ACLResolverSettings.ACLDefaultPolicy = "deny"
		conf.Build = "1.7.0"
	})

	store := s.Server.FSM().State()
	policies := structs.ACLPolicies{
		{
			ID:    testPolicyOperatorReadID,
			Name:  "operator-read",
			Rules: `operator = "read"`,
		},
		{
			ID:    testPolicyOperatorWriteID,
			Name:  "operator-write",
			Rules: `operator = "write"`,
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
	return s
}

func newTestServer(t *testing.T, cb func(conf *consul.Config)) testServer {
	t.Helper()
	conf := consul.DefaultConfig()
	dir := testutil.TempDir(t, "consul")

	ports := freeport.GetN(t, 3) // {rpc, serf_lan, serf_wan}

	conf.Bootstrap = true
	conf.Datacenter = "dc1"
	conf.DataDir = dir
	conf.RPCAddr = &net.TCPAddr{IP: []byte{127, 0, 0, 1}, Port: ports[0]}
	conf.RaftConfig.ElectionTimeout = 200 * time.Millisecond
	conf.RaftConfig.LeaderLeaseTimeout = 100 * time.Millisecond
	conf.RaftConfig.HeartbeatTimeout = 200 * time.Millisecond

	conf.SerfLANConfig.MemberlistConfig.BindAddr = "127.0.0.1"
	conf.SerfLANConfig.MemberlistConfig.BindPort = ports[1]
	conf.SerfLANConfig.MemberlistConfig.AdvertisePort = ports[1]
	conf.SerfWANConfig.MemberlistConfig.BindAddr = "127.0.0.1"
	conf.SerfWANConfig.MemberlistConfig.BindPort = ports[2]
	conf.SerfWANConfig.MemberlistConfig.AdvertisePort = ports[2]

	nodeID, err := uuid.GenerateUUID()
	if err != nil {
		t.Fatal(err)
	}
	conf.NodeID = types.NodeID(nodeID)

	if cb != nil {
		cb(conf)
	}

	// Apply config to copied fields because many tests only set the old
	// values.
	conf.ACLResolverSettings.ACLsEnabled = conf.ACLsEnabled
	conf.ACLResolverSettings.NodeName = conf.NodeName
	conf.ACLResolverSettings.Datacenter = conf.Datacenter
	conf.ACLResolverSettings.EnterpriseMeta = *conf.AgentEnterpriseMeta()

	deps := newDefaultDeps(t, conf)
	server, err := consul.NewServer(conf, deps, gogrpc.NewServer(), nil, deps.Logger, nil)
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, server.Shutdown())
	})

	testrpc.WaitForLeader(t, server.RPC, conf.Datacenter)

	createTestPartitions(t, server.FSM().State())

	return testServer{
		Backend: server.GetPartitionBackend(),
		Server:  server,
	}
}

type testServer struct {
	Backend partition.Backend
	Server  *consul.Server
}

func (s testServer) ClientConn(t *testing.T) *gogrpc.ClientConn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)

	rpcAddr := s.Server.Listener.Addr().String()

	conn, err := gogrpc.DialContext(ctx, rpcAddr,
		gogrpc.WithContextDialer(newServerDialer(rpcAddr)),
		//nolint:staticcheck
		gogrpc.WithInsecure(),
		gogrpc.WithBlock())
	require.NoError(t, err)
	t.Cleanup(func() { conn.Close() })
	return conn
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

func createTestPartitions(t *testing.T, store *state.Store) {
	require.NoError(t, store.PartitionWrite(10, &pbpartition.Partition{
		Name:        "foo",
		Description: "asdf",
	}))
	require.NoError(t, store.PartitionWrite(11, &pbpartition.Partition{
		Name:        "bar",
		Description: "qwer",
	}))
	require.NoError(t, store.PartitionWrite(12, &pbpartition.Partition{
		Name:        "baz",
		Description: "zxcv",
	}))
}

func newConfig(t *testing.T, dc, agentType string) resolver.Config {
	n := t.Name()
	s := strings.Replace(n, "/", "", -1)
	s = strings.Replace(s, "_", "", -1)
	return resolver.Config{
		Datacenter: dc,
		AgentType:  agentType,
		Authority:  strings.ToLower(s),
	}
}

// todo: remove duplication between this and agent/consul tests
func newDefaultDeps(t *testing.T, c *consul.Config) consul.Deps {
	t.Helper()

	logger := hclog.NewInterceptLogger(&hclog.LoggerOptions{
		Name:   c.NodeName,
		Level:  hclog.Debug,
		Output: testutil.NewLogBuffer(t),
	})

	tls, err := tlsutil.NewConfigurator(c.TLSConfig, logger)
	require.NoError(t, err, "failed to create tls configuration")

	r := router.NewRouter(logger, c.Datacenter, fmt.Sprintf("%s.%s", c.NodeName, c.Datacenter), nil)
	builder := resolver.NewServerResolverBuilder(newConfig(t, c.Datacenter, "client"))
	resolver.Register(builder)

	connPool := &pool.ConnPool{
		Server:          false,
		SrcAddr:         c.RPCSrcAddr,
		Logger:          logger.StandardLogger(&hclog.StandardLoggerOptions{InferLevels: true}),
		MaxTime:         2 * time.Minute,
		MaxStreams:      4,
		TLSConfigurator: tls,
		Datacenter:      c.Datacenter,
	}

	mgr, err := licensemanager.New(logger, &licensemanager.LicensingConfig{
		ExpirationCheckInterval: time.Second * 30,
		BuildDate:               time.Date(2000, 1, 1, 0, 0, 1, 0, time.UTC),
	})

	require.NoError(t, err)

	// with an empty string for the path this will only load the license from the env
	lic, err := licensemanager.LoadLicense("")
	require.NoError(t, err)

	_, err = mgr.Configure(lic, nil, nil)
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go mgr.Run(ctx)

	balancerBuilder := balancer.NewBuilder(t.Name(), testutil.Logger(t))
	balancerBuilder.Register()
	t.Cleanup(balancerBuilder.Deregister)

	return consul.Deps{
		EventPublisher:  stream.NewEventPublisher(10 * time.Second),
		Logger:          logger,
		TLSConfigurator: tls,
		Tokens:          new(token.Store),
		Router:          r,
		ConnPool:        connPool,
		GRPCConnPool: grpc.NewClientConnPool(grpc.ClientConnPoolConfig{
			Servers:               builder,
			TLSWrapper:            grpc.TLSWrapper(tls.OutgoingRPCWrapper()),
			UseTLSForDC:           tls.UseTLS,
			DialingFromServer:     true,
			DialingFromDatacenter: c.Datacenter,
		}),
		LeaderForwarder: builder,
		EnterpriseDeps: consul.EnterpriseDeps{
			LicenseManager: mgr,
		},
		NewRequestRecorderFunc:   middleware.NewRequestRecorder,
		GetNetRPCInterceptorFunc: middleware.GetNetRPCInterceptor,
		XDSStreamLimiter:         limiter.NewSessionLimiter(),
		Registry:                 consul.NewTypeRegistry(),
	}
}
