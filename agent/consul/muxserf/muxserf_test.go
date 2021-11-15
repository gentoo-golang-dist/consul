//go:build consulent
// +build consulent

package muxserf

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hashicorp/go-hclog"
	"github.com/hashicorp/memberlist"
	"github.com/hashicorp/serf/serf"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/ipaddr"
	"github.com/hashicorp/consul/lib"
	libserf "github.com/hashicorp/consul/lib/serf"
	"github.com/hashicorp/consul/logging"
	"github.com/hashicorp/consul/sdk/freeport"
	"github.com/hashicorp/consul/sdk/testutil"
)

func TestSerf_Join_withMux(t *testing.T) {
	logger := newLogger(t)

	muxSrv := newTestSerfMuxServer(t, logger, []string{"foo"})

	var (
		muxConf     = muxSrv.Config
		bindPort    = muxSrv.BindPort
		muxAddr     = ipaddr.FormatAddressPort("127.0.0.1", bindPort)
		defaultPart = muxSrv.Partitions["default"]
		fooPart     = muxSrv.Partitions["foo"]

		defaultS1 = defaultPart.gossip
		fooS1     = fooPart.gossip
	)

	// Create a second node in the default pool
	defaultConf2 := testSerfConfig(t, logger, testNodeName(t, "default2"), "", func(c *serf.Config) {
		c.MemberlistConfig.Label = ""
	})
	defaultS2, err := serf.Create(defaultConf2)
	require.NoError(t, err)

	// Create a second node in the foo pool
	fooConf2 := testSerfConfig(t, logger, testNodeName(t, "foo2"), "foo", func(c *serf.Config) {
		c.MemberlistConfig.Label = "foo"
	})
	fooS2, err := serf.Create(fooConf2)
	require.NoError(t, err)

	runStep(t, "join default pool together", func(t *testing.T) {
		num, err := serfJoin(t, defaultS2, muxConf.Name, muxAddr)
		require.NoError(t, err)
		require.Equal(t, 1, num)
	})

	runStep(t, "join foo pool together", func(t *testing.T) {
		num, err := serfJoin(t, fooS2, muxConf.Name, muxAddr)
		require.NoError(t, err)
		require.Equal(t, 1, num)
	})

	runStep(t, "check the default pool hosts", func(t *testing.T) {
		require.Len(t, defaultS1.Members(), 2)
		require.Len(t, defaultS2.Members(), 2)
	})

	runStep(t, "check the foo pool hosts", func(t *testing.T) {
		require.Len(t, fooS1.Members(), 2)
		require.Len(t, fooS2.Members(), 2)
	})
}

type testSerfMuxServer struct {
	Config *memberlist.Config
	Mux    *Transport

	BindPort   int
	Partitions map[string]*serfPartition
}

func newTestSerfMuxServer(t *testing.T, logger hclog.InterceptLogger, partitions []string) *testSerfMuxServer {
	// Ensure there is always a default partition.
	hasDefault := false
	for i, name := range partitions {
		if structs.IsDefaultPartition(name) {
			partitions[i] = "default"
			hasDefault = true
		}
	}
	if !hasDefault {
		partitions = append(partitions, "default")
	}

	// Create a config to use primarily for the listening side of stuff in the
	// "server" mux.
	muxNodeName := testNodeName(t, "mux")
	serfMuxConf := testSerfConfig(t, logger, muxNodeName, "", nil)
	muxConf := serfMuxConf.MemberlistConfig

	// Create the main multiplexer to do the listening and dispatching that has
	// a transport that will be used for all partitions to some extent.
	mux := NewTransport(
		testNetTransport(t, muxConf),
		logger.Named("mux"),
	)
	t.Cleanup(func() { mux.Shutdown() })

	// Create one non-default gossip group
	for _, partition := range partitions {
		_, err := mux.AddSerfPartition(
			testSerfConfig(t, logger, muxNodeName, partition, nil),
			partition,
			func(conf *serf.Config, _ string) (*serf.Serf, error) {
				return serf.Create(conf)
			},
		)
		require.NoError(t, err)
	}

	bindPort := muxConf.BindPort
	t.Logf("mux bind port is %d", bindPort)

	// Create the partition gossip pools behind the multiplexer.
	partitionMap := make(map[string]*serfPartition)
	for _, name := range partitions {
		serfPart := mux.serfForPartition(name)
		require.NotNil(t, serfPart)
		partitionMap[name] = serfPart
	}

	return &testSerfMuxServer{
		Config: muxConf,
		Mux:    mux,

		BindPort:   bindPort,
		Partitions: partitionMap,
	}
}

func testNetTransport(t *testing.T, conf *memberlist.Config) *memberlist.NetTransport {
	require.NotNil(t, conf)
	nc := &memberlist.NetTransportConfig{
		BindAddrs: []string{conf.BindAddr},
		BindPort:  conf.BindPort,
		Logger:    conf.Logger,
	}

	nt, err := memberlist.NewNetTransport(nc)
	require.NoError(t, err)
	return nt
}

func serfJoin(t *testing.T, s *serf.Serf, name, addr string) (int, error) {
	n := s.LocalMember()
	t.Logf("join:: %s/%s:%d => %s/%s",
		n.Name, n.Addr, n.Port,
		name, addr,
	)
	// addr := fmt.Sprintf("%s/%s:%d", otherConf.Name, otherConf.BindAddr, otherConf.BindPort)
	// addr := fmt.Sprintf("%s/%s", otherConf.Name, otherConf.BindAddr) //, otherConf.BindPort)
	joinAddr := fmt.Sprintf("%s/%s", name, addr)
	return s.Join([]string{joinAddr}, true)
}

func testSerfConfig(
	t *testing.T,
	logger hclog.InterceptLogger,
	name string,
	partition string,
	cb func(*serf.Config),
) *serf.Config {
	t.Helper()

	const (
		DefaultDatacenter = "dc1"
		DefaultSegment    = ""
	)

	ports := freeport.MustTake(1)
	t.Cleanup(func() {
		freeport.Return(ports)
	})
	bindPort := ports[0]

	dir := testutil.TempDir(t, "consul")
	t.Cleanup(func() {
		os.RemoveAll(dir)
	})

	conf := libserf.DefaultConfig()
	conf.Init()

	conf.NodeName = name

	conf.Tags["role"] = "consul"
	conf.Tags["id"] = conf.NodeName // HACK
	conf.Tags["dc"] = DefaultDatacenter
	conf.Tags["segment"] = DefaultSegment
	conf.Tags["port"] = fmt.Sprintf("%d", bindPort)
	if !structs.IsDefaultPartition(partition) {
		conf.Tags["ap"] = partition
	}

	// Increase our reap interval to 3 days instead of 24h.
	conf.ReconnectTimeout = 3 * 24 * time.Hour
	// Allow dead nodes to be replaced after 30 seconds.
	conf.MemberlistConfig.DeadNodeReclaimTime = 30 * time.Second

	conf.SnapshotPath = filepath.Join(dir, "snapshot.serf")

	// Until Consul supports this fully, we disable automatic resolution.
	// When enabled, the Serf gossip may just turn off if we are the minority
	// node which is rather unexpected.
	conf.EnableNameConflictResolution = false

	conf.MemberlistConfig.Name = conf.NodeName
	conf.MemberlistConfig.BindAddr = "127.0.0.1"
	conf.MemberlistConfig.BindPort = bindPort
	conf.MemberlistConfig.AdvertisePort = bindPort
	conf.MemberlistConfig.RequireNodeNames = true

	// Wrap hclog in a standard logger wrapper for serf and memberlist
	// We use the Intercept variant here to ensure that serf and memberlist logs
	// can be streamed via the monitor endpoint
	serfLogger := logger.
		NamedIntercept(logging.Serf).
		StandardLoggerIntercept(&hclog.StandardLoggerOptions{InferLevels: true})
	memberlistLogger := logger.
		NamedIntercept(logging.Memberlist).
		StandardLoggerIntercept(&hclog.StandardLoggerOptions{InferLevels: true})

	conf.MemberlistConfig.Logger = memberlistLogger
	conf.Logger = serfLogger

	conf.ReconnectTimeoutOverride = libserf.NewReconnectOverride(logger)

	if cb != nil {
		cb(conf)
	}

	require.NoError(t, lib.EnsurePath(conf.SnapshotPath, false))

	return conf
}

func newLogger(t *testing.T) hclog.InterceptLogger {
	return hclog.NewInterceptLogger(&hclog.LoggerOptions{
		Name:   t.Name(),
		Level:  hclog.Trace,
		Output: os.Stdout,
	})
}

var id int64

func uniqueNodeName(name string) string {
	name = strings.ReplaceAll(name, "/", "_")
	return fmt.Sprintf("%s-node-%d", name, atomic.AddInt64(&id, 1))
}

func testNodeName(t *testing.T, name string) string {
	suffix := uniqueNodeName(t.Name())
	if name == "" {
		return suffix
	}
	return name + "--" + suffix
}

func runStep(t *testing.T, name string, fn func(t *testing.T)) {
	t.Helper()
	if !t.Run(name, fn) {
		t.FailNow()
	}
}
