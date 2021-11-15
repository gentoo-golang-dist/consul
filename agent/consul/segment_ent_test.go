//go:build consulent
// +build consulent

package consul

import (
	"os"
	"testing"
	"time"

	"github.com/hashicorp/go-version"
	"github.com/hashicorp/serf/serf"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	libserf "github.com/hashicorp/consul/lib/serf"
	"github.com/hashicorp/consul/sdk/freeport"
	"github.com/hashicorp/consul/sdk/testutil/retry"
	"github.com/hashicorp/consul/testrpc"
)

func makeSegment(name string, port int) NetworkSegment {
	segment := NetworkSegment{
		Name:      name,
		Bind:      "127.0.0.1",
		Advertise: "127.0.0.1",
	}
	segment.SerfConfig = libserf.DefaultConfig()
	segment.SerfConfig.MemberlistConfig.BindAddr = "127.0.0.1"
	segment.SerfConfig.MemberlistConfig.BindPort = port
	segment.SerfConfig.MemberlistConfig.SuspicionMult = 2
	segment.SerfConfig.MemberlistConfig.ProbeTimeout = 50 * time.Millisecond
	segment.SerfConfig.MemberlistConfig.ProbeInterval = 100 * time.Millisecond
	segment.SerfConfig.MemberlistConfig.GossipInterval = 100 * time.Millisecond
	return segment
}

func TestSegment_JoinSegment_Flood(t *testing.T) {
	maybeSkipEntTest(t)
	t.Parallel()

	// Before releasing 1.7.3, which is the correct version, this test
	// always fails.  To make it pass, change min version requirement
	// because we know the code that is running here has the RPC endpoint.
	old := minSegmentAddrRPCVersion
	minSegmentAddrRPCVersion = version.Must(version.NewVersion("1.7.0"))
	defer func() { minSegmentAddrRPCVersion = old }()

	// Set up two servers with segments.
	configFn := func(t *testing.T) func(c *Config) {
		segPorts := freeport.MustTake(3)
		t.Cleanup(func() {
			freeport.Return(segPorts)
		})
		return func(c *Config) {
			c.Segments = []NetworkSegment{
				makeSegment("alpha", segPorts[0]),
				makeSegment("beta", segPorts[1]),
				makeSegment("gamma", segPorts[2]),
			}
		}
	}
	dir1, s1 := testServerWithConfig(t, configFn(t))
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()

	dir2, s2 := testServerWithConfig(t, func(conf *Config) {
		configFn(t)(conf)
		conf.Bootstrap = false
	})
	defer os.RemoveAll(dir2)
	defer s2.Shutdown()

	// Do just a LAN join for the new server and make sure it
	// gets flood joined to the alpha segment.
	joinLAN(t, s2, s1)
	waitForLeader(s1, s2)

	for _, s := range []*Server{s1, s2} {
		retry.Run(t, func(r *retry.R) {
			for _, name := range []string{"alpha", "beta", "gamma"} {
				segment := s.LANSegments()[name]
				if got, want := len(segment.Members()), 2; got != want {
					r.Fatalf("got %d LAN members for %s segment %q want %d", got, s.config.NodeName, name, want)
				}
			}
		})
	}
}

func TestSegment_Server_Leave(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	segPorts := freeport.MustTake(3)
	defer freeport.Return(segPorts)

	configFn := func(port int) func(c *Config) {
		return func(c *Config) {
			c.Build = "1.7.3" // Ensure we can use Operator.SegmentAddr capability
			c.Bootstrap = false
			c.BootstrapExpect = 3
			c.Segments = []NetworkSegment{
				makeSegment("alpha", port),
			}
		}
	}

	dir1, s1 := testServerWithConfig(t, configFn(segPorts[0]))
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()

	dir2, s2 := testServerWithConfig(t, configFn(segPorts[1]))
	defer os.RemoveAll(dir2)
	defer s2.Shutdown()

	dir3, s3 := testServerWithConfig(t, configFn(segPorts[2]))
	defer os.RemoveAll(dir3)
	defer s3.Shutdown()

	dir4, c1 := testClientWithConfig(t, func(conf *Config) {
		conf.Segment = "alpha"
	})
	defer os.RemoveAll(dir4)
	defer c1.Shutdown()
	if _, err := c1.JoinLAN([]string{s1.LANSegmentAddr("alpha")}, nil); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Now join the servers so we get an election.
	joinLAN(t, s1, s2)
	joinLAN(t, s1, s3)
	waitForLeader(s1, s2, s3)

	testrpc.WaitForLeader(t, s1.RPC, "dc1")
	testrpc.WaitForLeader(t, s2.RPC, "dc1")
	testrpc.WaitForLeader(t, s3.RPC, "dc1")

	keepAlive := func(members []serf.Member) []serf.Member {
		var out []serf.Member
		for _, m := range members {
			if m.Status == serf.StatusAlive {
				out = append(out, m)
			}
		}
		return out
	}

	allSegFilter := LANMemberFilter{AllSegments: true}
	alphaSegFilter := LANMemberFilter{Segment: "alpha"}

	retry.Run(t, func(r *retry.R) {
		m1, err := s1.LANMembers(allSegFilter)
		require.NoError(r, err)
		m2, err := s2.LANMembers(allSegFilter)
		require.NoError(r, err)
		m3, err := s3.LANMembers(allSegFilter)
		require.NoError(r, err)

		segM1, err := s1.LANMembers(alphaSegFilter)
		require.NoError(r, err)
		segM2, err := s2.LANMembers(alphaSegFilter)
		require.NoError(r, err)
		segM3, err := s3.LANMembers(alphaSegFilter)
		require.NoError(r, err)

		assert.Equal(r, 4, len(keepAlive(m1)))
		assert.Equal(r, 4, len(keepAlive(m2)))
		assert.Equal(r, 4, len(keepAlive(m3)))

		assert.Equal(r, 4, len(keepAlive(segM1)))
		assert.Equal(r, 4, len(keepAlive(segM2)))
		assert.Equal(r, 4, len(keepAlive(segM3)))
		assert.Equal(r, 4, len(keepAlive(c1.LANMembersInAgentPartition())))
	})

	// now have one of the servers leave
	require.NoError(t, s3.Leave())

	retry.Run(t, func(r *retry.R) {
		m1, err := s1.LANMembers(allSegFilter)
		require.NoError(r, err)
		m2, err := s2.LANMembers(allSegFilter)
		require.NoError(r, err)

		segM1, err := s1.LANMembers(alphaSegFilter)
		require.NoError(r, err)
		segM2, err := s2.LANMembers(alphaSegFilter)
		require.NoError(r, err)

		assert.Equal(r, 3, len(keepAlive(m1)))
		assert.Equal(r, 3, len(keepAlive(m2)))

		assert.Equal(r, 3, len(keepAlive(segM1)))
		assert.Equal(r, 3, len(keepAlive(segM2)))
		assert.Equal(r, 3, len(keepAlive(c1.LANMembersInAgentPartition())))
	})
}
