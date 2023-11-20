//go:build consulent

package consul

import (
	"context"
	"fmt"
	"os"
	"sort"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul-net-rpc/net/rpc"
	"github.com/hashicorp/go-hclog"
	"github.com/hashicorp/memberlist"
	"github.com/hashicorp/serf/serf"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/consul/reporting"
	"github.com/hashicorp/consul/internal/resource"
	"github.com/hashicorp/consul/internal/storage"
	"github.com/hashicorp/consul/proto-public/pbresource"
	pbtenancy "github.com/hashicorp/consul/proto-public/pbtenancy/v2beta1"
	"github.com/hashicorp/consul/proto/private/pbcommon"
	"github.com/hashicorp/consul/proto/private/pbpartition"
	"github.com/hashicorp/consul/sdk/freeport"
	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/hashicorp/consul/sdk/testutil/retry"
	"github.com/hashicorp/consul/testrpc"
)

func TestServer_Enterprise_JoinLAN_Partitions_Flood(t *testing.T) {
	maybeSkipEntTest(t)

	t.Parallel()

	// 1 server and 1 partitioned client
	topology := testSetupLANServersAndClients(t, testLANTopologyConfig{
		Servers:          1,
		FreeServers:      1,
		PartitionClients: map[string]int{"foo": 1},
	})
	var (
		s1   = topology.Servers[0]
		s2   = topology.FreeServers[0]
		foo1 = topology.PartitionClients["foo"][0]
	)

	testutil.RunStep(t, "make sure the serf joins have finished", func(t *testing.T) {
		retry.Run(t, func(r *retry.R) {
			// basic canonical memberships
			requireSerfMembersCount(r, s1.LANMembersInAgentPartition(), 1, 1)
			requireSerfMembersCount(r, foo1.LANMembersInAgentPartition(), 2, 2)

			// server floods
			allNodes1, err := s1.lanPoolAllMembers()
			require.NoError(r, err)

			requireSerfMembersCount(r, allNodes1, 2, 2)
		})
	})

	testutil.RunStep(t, "wait until first server is wired for partition gossip", func(t *testing.T) {
		retry.Run(t, func(r *retry.R) {
			require.Len(r, s1.gossipPartitions.ListSerfPartitions(), 2)
		})
	})

	testutil.RunStep(t, "lan join new server", func(t *testing.T) {
		// Do just a LAN join for the new server and make sure it
		// gets flood joined to the foo partition.
		joinLAN(t, s2, s1)
		waitForLeaderEstablishment(t, s1, s2)
	})

	testutil.RunStep(t, "wait until new server is wired for partition gossip", func(t *testing.T) {
		retry.Run(t, func(r *retry.R) {
			require.Len(r, s2.gossipPartitions.ListSerfPartitions(), 2)
		})
	})

	testutil.RunStep(t, "verify the flood worked", func(t *testing.T) {
		retry.Run(t, func(r *retry.R) {
			// basic canonical memberships
			requireSerfMembersCount(r, s1.LANMembersInAgentPartition(), 2, 2)
			requireSerfMembersCount(r, s2.LANMembersInAgentPartition(), 2, 2)
			requireSerfMembersCount(r, foo1.LANMembersInAgentPartition(), 3, 3)

			// server floods
			allNodes1, err := s1.lanPoolAllMembers()
			require.NoError(r, err)
			allNodes2, err := s2.lanPoolAllMembers()
			require.NoError(r, err)

			requireSerfMembersCount(r, allNodes1, 3, 3)
			requireSerfMembersCount(r, allNodes2, 3, 3)
		})
	})
}

func TestServer_Enterprise_JoinLAN_CrossingSegmentsOrPartitionsIsInvalid(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	// Deliberately not choosing t.Parallel() here because this test uses so
	// many ports.

	// The main difference between TestServer_JoinLAN and this is that this
	// tests segments and partitions.
	//
	// - 1 server: in all partitions and segments
	// - 2 non-default partitions
	// - 2 non-default segments
	// - 1 default clients
	// - 1 clients per partition
	// - 1 clients per segment
	topology := testSetupLANServersAndClients(t, testLANTopologyConfig{
		Servers:          1,
		DefaultClients:   1,
		SegmentClients:   map[string]int{"alpha": 1, "beta": 1},
		PartitionClients: map[string]int{"foo": 1, "bar": 1},
	})
	var (
		s1       = topology.Servers[0]
		default1 = topology.DefaultClients[0]
		foo1     = topology.PartitionClients["foo"][0]
		bar1     = topology.PartitionClients["bar"][0]
		alpha1   = topology.SegmentClients["alpha"][0]
		beta1    = topology.SegmentClients["beta"][0]
	)

	var (
		nodeServer1       = "default/" + s1.config.NodeName
		nodeClientDefault = "default/" + default1.config.NodeName
		nodeClientFoo     = "foo/" + foo1.config.NodeName
		nodeClientBar     = "bar/" + bar1.config.NodeName
		nodeClientAlpha   = "default/" + alpha1.config.NodeName
		nodeClientBeta    = "default/" + beta1.config.NodeName

		addrServer1SegmentAlpha = s1.LANSegmentAddr("alpha")
		addrFoo1                = joinAddrLAN(foo1)
		addrBeta1               = joinAddrLAN(beta1)
	)

	testutil.RunStep(t, "make sure the serf joins have finished", func(t *testing.T) {
		retry.Run(t, func(r *retry.R) {
			// basic canonical memberships
			requireSerfMembersCount(r, s1.LANMembersInAgentPartition(), 2, 2)
			requireSerfMembersCount(r, default1.LANMembersInAgentPartition(), 2, 2)
			requireSerfMembersCount(r, foo1.LANMembersInAgentPartition(), 2, 2)
			requireSerfMembersCount(r, bar1.LANMembersInAgentPartition(), 2, 2)
			requireSerfMembersCount(r, alpha1.LANMembersInAgentPartition(), 2, 2)
			requireSerfMembersCount(r, beta1.LANMembersInAgentPartition(), 2, 2)

			// server floods
			allNodes1, err := s1.lanPoolAllMembers()
			require.NoError(r, err)

			requireSerfMembersCount(r, allNodes1, 6, 6)
		})
	})

	// Now that we got the eventual consistency thing out of the way, the rest
	// of these don't need retry loops.

	elemMatch := func(t *testing.T, expect []string, got []serf.Member) {
		t.Helper()
		require.ElementsMatch(t, expect, serfMembersToStringSlice(got))
	}

	type serverOrClient interface {
		LANMembers(filter LANMemberFilter) ([]serf.Member, error)
	}

	lanMembers := func(t *testing.T, agent serverOrClient, filter LANMemberFilter) []serf.Member {
		members, err := agent.LANMembers(filter)
		require.NoError(t, err)
		return members
	}

	t.Run("verify joined clients", func(t *testing.T) {
		t.Run("check default partition and segment", func(t *testing.T) {
			// LANMembersInAgentPartition for a server only returns back
			// segment=default:partition=default
			elemMatch(t, []string{nodeServer1, nodeClientDefault}, s1.LANMembersInAgentPartition())
			elemMatch(t, []string{nodeServer1, nodeClientDefault}, default1.LANMembersInAgentPartition())
		})

		t.Run("check foo partition", func(t *testing.T) {
			elemMatch(t, []string{nodeServer1, nodeClientFoo}, lanMembers(t, s1, LANMemberFilter{Partition: "foo"}))
			elemMatch(t, []string{nodeServer1, nodeClientFoo}, foo1.LANMembersInAgentPartition())
		})

		t.Run("check bar partition", func(t *testing.T) {
			elemMatch(t, []string{nodeServer1, nodeClientBar}, lanMembers(t, s1, LANMemberFilter{Partition: "bar"}))
			elemMatch(t, []string{nodeServer1, nodeClientBar}, bar1.LANMembersInAgentPartition())
		})

		t.Run("check the alpha segment", func(t *testing.T) {
			elemMatch(t, []string{nodeServer1, nodeClientAlpha}, lanMembers(t, s1, LANMemberFilter{Segment: "alpha"}))
			elemMatch(t, []string{nodeServer1, nodeClientAlpha}, alpha1.LANMembersInAgentPartition())
		})

		t.Run("check the beta segment", func(t *testing.T) {
			elemMatch(t, []string{nodeServer1, nodeClientBeta}, lanMembers(t, s1, LANMemberFilter{Segment: "beta"}))
			elemMatch(t, []string{nodeServer1, nodeClientBeta}, beta1.LANMembersInAgentPartition())
		})
	})

	testutil.RunStep(t, "crossing default and non-default partitions in a join fails", func(t *testing.T) {
		_, err := default1.JoinLAN([]string{addrFoo1}, &acl.EnterpriseMeta{Partition: "foo"})
		testutil.RequireErrorContains(t, err, `target partition "foo" must match client agent partition "default"`)

		_, err = default1.JoinLAN([]string{addrFoo1}, nil)
		testutil.RequireErrorContains(t, err, `Failed to join`)
	})

	testutil.RunStep(t, "crossing different non-default partitions in a join fails", func(t *testing.T) {
		_, err := bar1.JoinLAN([]string{addrFoo1}, &acl.EnterpriseMeta{Partition: "bar"})
		testutil.RequireErrorContains(t, err, `Failed to join`)

		_, err = bar1.JoinLAN([]string{addrFoo1}, nil)
		testutil.RequireErrorContains(t, err, `target partition "default" must match client agent partition "bar"`)
	})

	testutil.RunStep(t, "crossing different segments in a join fails", func(t *testing.T) {
		_, err := alpha1.JoinLAN([]string{addrBeta1}, nil)
		// The representation of the server present in one segment is trying to
		// get merged into another segment during a bad push/pull.
		testutil.RequireErrorContains(t, err,
			`Server member 'server1' part of wrong segment 'beta', there must be a bad cross-segment client join happening`)
	})

	testutil.RunStep(t, "crossing partitions and segments in a join fails", func(t *testing.T) {
		// partition -> segment
		_, err := foo1.JoinLAN([]string{addrBeta1}, &acl.EnterpriseMeta{Partition: "foo"})
		testutil.RequireErrorContains(t, err, `Failed to join`)

		// partition -> segment
		_, err = foo1.JoinLAN([]string{addrBeta1}, nil)
		testutil.RequireErrorContains(t, err, `target partition "default" must match client agent partition "foo"`)

		// partition -> segment@server
		_, err = foo1.JoinLAN([]string{addrServer1SegmentAlpha}, &acl.EnterpriseMeta{Partition: "foo"})
		testutil.RequireErrorContains(t, err, `Failed to join`)

		// segment -> partition
		_, err = alpha1.JoinLAN([]string{addrFoo1}, nil)
		testutil.RequireErrorContains(t, err, `Failed to join`)
	})

	t.Run("verify things didn't inadvertently join when they errored", func(t *testing.T) {
		t.Run("check default partition and segment", func(t *testing.T) {
			// LANMembersInAgentPartition for a server only returns back
			// segment=default:partition=default
			elemMatch(t, []string{nodeServer1, nodeClientDefault}, s1.LANMembersInAgentPartition())
			elemMatch(t, []string{nodeServer1, nodeClientDefault}, default1.LANMembersInAgentPartition())
		})

		t.Run("check foo partition", func(t *testing.T) {
			elemMatch(t, []string{nodeServer1, nodeClientFoo}, lanMembers(t, s1, LANMemberFilter{Partition: "foo"}))
			elemMatch(t, []string{nodeServer1, nodeClientFoo}, foo1.LANMembersInAgentPartition())
		})

		t.Run("check bar partition", func(t *testing.T) {
			elemMatch(t, []string{nodeServer1, nodeClientBar}, lanMembers(t, s1, LANMemberFilter{Partition: "bar"}))
			elemMatch(t, []string{nodeServer1, nodeClientBar}, bar1.LANMembersInAgentPartition())
		})

		t.Run("check the alpha segment", func(t *testing.T) {
			elemMatch(t, []string{nodeServer1, nodeClientAlpha}, lanMembers(t, s1, LANMemberFilter{Segment: "alpha"}))
			elemMatch(t, []string{nodeServer1, nodeClientAlpha}, alpha1.LANMembersInAgentPartition())
		})

		t.Run("check the beta segment", func(t *testing.T) {
			elemMatch(t, []string{nodeServer1, nodeClientBeta}, lanMembers(t, s1, LANMemberFilter{Segment: "beta"}))
			elemMatch(t, []string{nodeServer1, nodeClientBeta}, beta1.LANMembersInAgentPartition())
		})
	})
}

func TestServer_Enterprise_JoinLAN_then_Leave_PartitionsAndSegments(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	// Deliberately not choosing t.Parallel() here because this test uses so
	// many ports.

	// The main difference between TestServer_JoinLAN and this is that this
	// tests segments and partitions.
	//
	// - 3 servers: in all partitions and segments
	// - 2 non-default partitions
	// - 2 non-default segments
	// - 2 default clients
	// - 2 clients per partition
	// - 2 clients per segment
	//
	// To maximize the bug-finding capabilities here, the naming system will
	// give default/segmented/partitioned clients identical node names where
	// possible.
	topology := testSetupLANServersAndClients(t, testLANTopologyConfig{
		Servers:          3,
		DefaultClients:   2,
		SegmentClients:   map[string]int{"alpha": 2, "beta": 2},
		PartitionClients: map[string]int{"foo": 2, "bar": 2},
		NameOverrideFn: func(idx int, isServer bool, partition, segment string) string {
			if isServer {
				return ""
			}

			// alpha1 == bar1
			// alpha2 == bar2
			if segment == "alpha" || partition == "bar" {
				return fmt.Sprintf("client-xyz%d", idx)
			}

			// default1 == foo1
			// default2 == foo2
			if partition == "foo" || (acl.IsDefaultPartition(partition) && segment == "") {
				return fmt.Sprintf("client-abc%d", idx)
			}

			return ""
		},
	})
	var (
		s1       = topology.Servers[0]
		s2       = topology.Servers[1]
		s3       = topology.Servers[2]
		default1 = topology.DefaultClients[0]
		default2 = topology.DefaultClients[1]
		foo1     = topology.PartitionClients["foo"][0]
		foo2     = topology.PartitionClients["foo"][1]
		bar1     = topology.PartitionClients["bar"][0]
		bar2     = topology.PartitionClients["bar"][1]
		alpha1   = topology.SegmentClients["alpha"][0]
		alpha2   = topology.SegmentClients["alpha"][1]
		beta1    = topology.SegmentClients["beta"][0]
		beta2    = topology.SegmentClients["beta"][1]
	)

	var (
		nodeServer1        = "default/" + s1.config.NodeName
		nodeServer2        = "default/" + s2.config.NodeName
		nodeServer3        = "default/" + s3.config.NodeName
		nodeClientDefault  = "default/" + default1.config.NodeName
		nodeClientDefault2 = "default/" + default2.config.NodeName
		nodeClientFoo      = "foo/" + foo1.config.NodeName
		nodeClientFoo2     = "foo/" + foo2.config.NodeName
		nodeClientBar      = "bar/" + bar1.config.NodeName
		nodeClientBar2     = "bar/" + bar2.config.NodeName
		nodeClientAlpha    = "default/" + alpha1.config.NodeName
		nodeClientAlpha2   = "default/" + alpha2.config.NodeName
		nodeClientBeta     = "default/" + beta1.config.NodeName
		nodeClientBeta2    = "default/" + beta2.config.NodeName
	)

	testutil.RunStep(t, "make sure the serf joins have finished", func(t *testing.T) {
		retry.Run(t, func(r *retry.R) {
			// basic canonical memberships
			requireSerfMembersCount(r, s1.LANMembersInAgentPartition(), 5, 5)
			requireSerfMembersCount(r, s2.LANMembersInAgentPartition(), 5, 5)
			requireSerfMembersCount(r, s3.LANMembersInAgentPartition(), 5, 5)
			requireSerfMembersCount(r, default1.LANMembersInAgentPartition(), 5, 5)
			requireSerfMembersCount(r, default2.LANMembersInAgentPartition(), 5, 5)
			requireSerfMembersCount(r, foo1.LANMembersInAgentPartition(), 5, 5)
			requireSerfMembersCount(r, foo2.LANMembersInAgentPartition(), 5, 5)
			requireSerfMembersCount(r, bar1.LANMembersInAgentPartition(), 5, 5)
			requireSerfMembersCount(r, bar2.LANMembersInAgentPartition(), 5, 5)
			requireSerfMembersCount(r, alpha1.LANMembersInAgentPartition(), 5, 5)
			requireSerfMembersCount(r, alpha2.LANMembersInAgentPartition(), 5, 5)
			requireSerfMembersCount(r, beta1.LANMembersInAgentPartition(), 5, 5)
			requireSerfMembersCount(r, beta2.LANMembersInAgentPartition(), 5, 5)

			// server floods
			allNodes1, err := s1.lanPoolAllMembers()
			require.NoError(r, err)
			allNodes2, err := s2.lanPoolAllMembers()
			require.NoError(r, err)
			allNodes3, err := s3.lanPoolAllMembers()
			require.NoError(r, err)

			requireSerfMembersCount(r, allNodes1, 13, 13)
			requireSerfMembersCount(r, allNodes2, 13, 13)
			requireSerfMembersCount(r, allNodes3, 13, 13)
		})
	})

	// Now that we got the eventual consistency thing out of the way, the rest
	// of these don't need retry loops.

	keepAlive := func(in []serf.Member) []serf.Member {
		var out []serf.Member
		for _, m := range in {
			if m.Status == serf.StatusAlive {
				out = append(out, m)
			}
		}
		return out
	}

	elemMatch := func(t *testing.T, expect []string, got []serf.Member) {
		t.Helper()
		require.ElementsMatch(t, expect, serfMembersToStringSlice(got))
	}

	elemMatchAliveOnly := func(t *testing.T, expect []string, got []serf.Member) {
		t.Helper()
		elemMatch(t, expect, keepAlive(got))
	}

	type serverOrClient interface {
		LANMembers(filter LANMemberFilter) ([]serf.Member, error)
	}

	lanMembers := func(t *testing.T, agent serverOrClient, filter LANMemberFilter) []serf.Member {
		members, err := agent.LANMembers(filter)
		require.NoError(t, err)
		return members
	}
	lanMembersErr := func(agent serverOrClient, filter LANMemberFilter) error {
		_, err := agent.LANMembers(filter)
		return err
	}

	requireErrorContains := testutil.RequireErrorContains

	t.Run("verify joined clients", func(t *testing.T) {
		t.Run("check default partition and segment", func(t *testing.T) {
			// LANMembersInAgentPartition for a server only returns back
			// segment=default:partition=default
			elemMatch(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientDefault, nodeClientDefault2}, s1.LANMembersInAgentPartition())
			elemMatch(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientDefault, nodeClientDefault2}, s2.LANMembersInAgentPartition())
			elemMatch(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientDefault, nodeClientDefault2}, s3.LANMembersInAgentPartition())
			elemMatch(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientDefault, nodeClientDefault2}, default1.LANMembersInAgentPartition())
			elemMatch(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientDefault, nodeClientDefault2}, default2.LANMembersInAgentPartition())

			// LANMembers can dump all segments for servers, but not for clients
			elemMatch(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientDefault, nodeClientDefault2, nodeClientAlpha, nodeClientAlpha2, nodeClientBeta, nodeClientBeta2}, lanMembers(t, s1, LANMemberFilter{AllSegments: true}))
			elemMatch(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientDefault, nodeClientDefault2, nodeClientAlpha, nodeClientAlpha2, nodeClientBeta, nodeClientBeta2}, lanMembers(t, s2, LANMemberFilter{AllSegments: true}))
			elemMatch(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientDefault, nodeClientDefault2, nodeClientAlpha, nodeClientAlpha2, nodeClientBeta, nodeClientBeta2}, lanMembers(t, s3, LANMemberFilter{AllSegments: true}))
			elemMatch(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientDefault, nodeClientDefault2}, lanMembers(t, default1, LANMemberFilter{AllSegments: true}))
			elemMatch(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientDefault, nodeClientDefault2}, lanMembers(t, default2, LANMemberFilter{AllSegments: true}))

			filter := LANMemberFilter{Partition: "default"}

			// partitioned clients can't understand non-default partitions
			requireErrorContains(t, lanMembersErr(foo1, filter), `partition "default" not found`)
			requireErrorContains(t, lanMembersErr(foo2, filter), `partition "default" not found`)
			requireErrorContains(t, lanMembersErr(bar1, filter), `partition "default" not found`)
			requireErrorContains(t, lanMembersErr(bar2, filter), `partition "default" not found`)
			// segmented clients can't understand non-default segments
			requireErrorContains(t, lanMembersErr(alpha1, filter), `segment "" not found`)
			requireErrorContains(t, lanMembersErr(alpha2, filter), `segment "" not found`)
			requireErrorContains(t, lanMembersErr(beta1, filter), `segment "" not found`)
			requireErrorContains(t, lanMembersErr(beta2, filter), `segment "" not found`)
		})

		t.Run("check foo partition", func(t *testing.T) {
			elemMatch(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientFoo, nodeClientFoo2}, lanMembers(t, s1, LANMemberFilter{Partition: "foo"}))
			elemMatch(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientFoo, nodeClientFoo2}, lanMembers(t, s2, LANMemberFilter{Partition: "foo"}))
			elemMatch(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientFoo, nodeClientFoo2}, lanMembers(t, s3, LANMemberFilter{Partition: "foo"}))
			elemMatch(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientFoo, nodeClientFoo2}, foo1.LANMembersInAgentPartition())
			elemMatch(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientFoo, nodeClientFoo2}, foo2.LANMembersInAgentPartition())
			elemMatch(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientFoo, nodeClientFoo2}, lanMembers(t, foo1, LANMemberFilter{Partition: "foo"}))
			elemMatch(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientFoo, nodeClientFoo2}, lanMembers(t, foo2, LANMemberFilter{Partition: "foo"}))

			filter := LANMemberFilter{Partition: "foo"}

			// clients not in a partition can't understand that partition
			requireErrorContains(t, lanMembersErr(default1, filter), `partition "foo" not found`)
			requireErrorContains(t, lanMembersErr(default2, filter), `partition "foo" not found`)
			requireErrorContains(t, lanMembersErr(bar1, filter), `partition "foo" not found`)
			requireErrorContains(t, lanMembersErr(bar2, filter), `partition "foo" not found`)
			requireErrorContains(t, lanMembersErr(alpha1, filter), `partition "foo" not found`)
			requireErrorContains(t, lanMembersErr(alpha2, filter), `partition "foo" not found`)
			requireErrorContains(t, lanMembersErr(beta1, filter), `partition "foo" not found`)
			requireErrorContains(t, lanMembersErr(beta2, filter), `partition "foo" not found`)
		})

		t.Run("check bar partition", func(t *testing.T) {
			elemMatch(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientBar, nodeClientBar2}, lanMembers(t, s1, LANMemberFilter{Partition: "bar"}))
			elemMatch(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientBar, nodeClientBar2}, lanMembers(t, s2, LANMemberFilter{Partition: "bar"}))
			elemMatch(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientBar, nodeClientBar2}, lanMembers(t, s3, LANMemberFilter{Partition: "bar"}))
			elemMatch(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientBar, nodeClientBar2}, bar1.LANMembersInAgentPartition())
			elemMatch(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientBar, nodeClientBar2}, bar2.LANMembersInAgentPartition())
			elemMatch(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientBar, nodeClientBar2}, lanMembers(t, bar1, LANMemberFilter{Partition: "bar"}))
			elemMatch(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientBar, nodeClientBar2}, lanMembers(t, bar2, LANMemberFilter{Partition: "bar"}))

			filter := LANMemberFilter{Partition: "bar"}

			// clients not in a partition can't understand that partition
			requireErrorContains(t, lanMembersErr(default1, filter), `partition "bar" not found`)
			requireErrorContains(t, lanMembersErr(default2, filter), `partition "bar" not found`)
			requireErrorContains(t, lanMembersErr(foo1, filter), `partition "bar" not found`)
			requireErrorContains(t, lanMembersErr(foo2, filter), `partition "bar" not found`)
			requireErrorContains(t, lanMembersErr(alpha1, filter), `partition "bar" not found`)
			requireErrorContains(t, lanMembersErr(alpha2, filter), `partition "bar" not found`)
			requireErrorContains(t, lanMembersErr(beta1, filter), `partition "bar" not found`)
			requireErrorContains(t, lanMembersErr(beta2, filter), `partition "bar" not found`)
		})

		t.Run("check the alpha segment", func(t *testing.T) {
			elemMatch(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientAlpha, nodeClientAlpha2}, lanMembers(t, s1, LANMemberFilter{Segment: "alpha"}))
			elemMatch(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientAlpha, nodeClientAlpha2}, lanMembers(t, s2, LANMemberFilter{Segment: "alpha"}))
			elemMatch(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientAlpha, nodeClientAlpha2}, lanMembers(t, s3, LANMemberFilter{Segment: "alpha"}))
			elemMatch(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientAlpha, nodeClientAlpha2}, alpha1.LANMembersInAgentPartition())
			elemMatch(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientAlpha, nodeClientAlpha2}, alpha2.LANMembersInAgentPartition())
			elemMatch(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientAlpha, nodeClientAlpha2}, lanMembers(t, alpha1, LANMemberFilter{Segment: "alpha"}))
			elemMatch(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientAlpha, nodeClientAlpha2}, lanMembers(t, alpha2, LANMemberFilter{Segment: "alpha"}))
			elemMatch(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientAlpha, nodeClientAlpha2}, lanMembers(t, alpha1, LANMemberFilter{AllSegments: true}))
			elemMatch(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientAlpha, nodeClientAlpha2}, lanMembers(t, alpha2, LANMemberFilter{AllSegments: true}))

			filter := LANMemberFilter{Segment: "alpha"}

			// clients not in a segment can't understand that segment, and
			// partitioned clients extra can't understand segments
			requireErrorContains(t, lanMembersErr(default1, filter), `segment "alpha" not found`)
			requireErrorContains(t, lanMembersErr(default2, filter), `segment "alpha" not found`)
			requireErrorContains(t, lanMembersErr(foo1, filter), `partition "default" not found`)
			requireErrorContains(t, lanMembersErr(foo2, filter), `partition "default" not found`)
			requireErrorContains(t, lanMembersErr(bar1, filter), `partition "default" not found`)
			requireErrorContains(t, lanMembersErr(bar2, filter), `partition "default" not found`)
			requireErrorContains(t, lanMembersErr(beta1, filter), `segment "alpha" not found`)
			requireErrorContains(t, lanMembersErr(beta2, filter), `segment "alpha" not found`)
		})

		t.Run("check the beta segment", func(t *testing.T) {
			elemMatch(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientBeta, nodeClientBeta2}, lanMembers(t, s1, LANMemberFilter{Segment: "beta"}))
			elemMatch(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientBeta, nodeClientBeta2}, lanMembers(t, s2, LANMemberFilter{Segment: "beta"}))
			elemMatch(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientBeta, nodeClientBeta2}, lanMembers(t, s3, LANMemberFilter{Segment: "beta"}))
			elemMatch(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientBeta, nodeClientBeta2}, beta1.LANMembersInAgentPartition())
			elemMatch(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientBeta, nodeClientBeta2}, beta2.LANMembersInAgentPartition())
			elemMatch(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientBeta, nodeClientBeta2}, lanMembers(t, beta1, LANMemberFilter{Segment: "beta"}))
			elemMatch(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientBeta, nodeClientBeta2}, lanMembers(t, beta2, LANMemberFilter{Segment: "beta"}))
			elemMatch(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientBeta, nodeClientBeta2}, lanMembers(t, beta1, LANMemberFilter{AllSegments: true}))
			elemMatch(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientBeta, nodeClientBeta2}, lanMembers(t, beta2, LANMemberFilter{AllSegments: true}))

			filter := LANMemberFilter{Segment: "beta"}

			// clients not in a segment can't understand that segment, and
			// partitioned clients extra can't understand segments
			requireErrorContains(t, lanMembersErr(default1, filter), `segment "beta" not found`)
			requireErrorContains(t, lanMembersErr(default2, filter), `segment "beta" not found`)
			requireErrorContains(t, lanMembersErr(foo1, filter), `partition "default" not found`)
			requireErrorContains(t, lanMembersErr(foo2, filter), `partition "default" not found`)
			requireErrorContains(t, lanMembersErr(bar1, filter), `partition "default" not found`)
			requireErrorContains(t, lanMembersErr(bar2, filter), `partition "default" not found`)
			requireErrorContains(t, lanMembersErr(alpha1, filter), `segment "beta" not found`)
			requireErrorContains(t, lanMembersErr(alpha2, filter), `segment "beta" not found`)
		})
	})

	testutil.RunStep(t, "leave one of each kind of client", func(t *testing.T) {
		assert.NoError(t, default2.Leave())
		assert.NoError(t, foo2.Leave())
		assert.NoError(t, bar2.Leave())
		assert.NoError(t, alpha2.Leave())
		assert.NoError(t, beta2.Leave())
	})

	testutil.RunStep(t, "shutdown the left clients", func(t *testing.T) {
		assert.NoError(t, default2.Shutdown())
		assert.NoError(t, foo2.Shutdown())
		assert.NoError(t, bar2.Shutdown())
		assert.NoError(t, alpha2.Shutdown())
		assert.NoError(t, beta2.Shutdown())
	})

	testutil.RunStep(t, "make sure the serf client leaves have finished", func(t *testing.T) {
		retry.Run(t, func(r *retry.R) {
			// basic canonical memberships
			requireSerfMembersCount(r, s1.LANMembersInAgentPartition(), 5, 4)
			requireSerfMembersCount(r, s2.LANMembersInAgentPartition(), 5, 4)
			requireSerfMembersCount(r, s3.LANMembersInAgentPartition(), 5, 4)
			requireSerfMembersCount(r, default1.LANMembersInAgentPartition(), 5, 4)
			requireSerfMembersCount(r, foo1.LANMembersInAgentPartition(), 5, 4)
			requireSerfMembersCount(r, bar1.LANMembersInAgentPartition(), 5, 4)
			requireSerfMembersCount(r, alpha1.LANMembersInAgentPartition(), 5, 4)
			requireSerfMembersCount(r, beta1.LANMembersInAgentPartition(), 5, 4)

			// server floods
			allNodes1, err := s1.lanPoolAllMembers()
			require.NoError(r, err)
			allNodes2, err := s2.lanPoolAllMembers()
			require.NoError(r, err)
			allNodes3, err := s3.lanPoolAllMembers()
			require.NoError(r, err)

			requireSerfMembersCount(r, allNodes1, 13, 8)
			requireSerfMembersCount(r, allNodes2, 13, 8)
			requireSerfMembersCount(r, allNodes3, 13, 8)
		})
	})

	t.Run("verify left clients", func(t *testing.T) {
		t.Run("check default partition and segment", func(t *testing.T) {
			// LANMembersInAgentPartition for a server only returns back
			// segment=default:partition=default
			elemMatchAliveOnly(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientDefault}, s1.LANMembersInAgentPartition())
			elemMatchAliveOnly(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientDefault}, s2.LANMembersInAgentPartition())
			elemMatchAliveOnly(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientDefault}, s3.LANMembersInAgentPartition())
			elemMatchAliveOnly(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientDefault}, default1.LANMembersInAgentPartition())

			// LANMembers can dump all segments for servers, but not for clients
			elemMatchAliveOnly(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientDefault, nodeClientAlpha, nodeClientBeta}, lanMembers(t, s1, LANMemberFilter{AllSegments: true}))
			elemMatchAliveOnly(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientDefault, nodeClientAlpha, nodeClientBeta}, lanMembers(t, s2, LANMemberFilter{AllSegments: true}))
			elemMatchAliveOnly(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientDefault, nodeClientAlpha, nodeClientBeta}, lanMembers(t, s3, LANMemberFilter{AllSegments: true}))
			elemMatchAliveOnly(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientDefault}, lanMembers(t, default1, LANMemberFilter{AllSegments: true}))
		})

		t.Run("check foo partition", func(t *testing.T) {
			elemMatchAliveOnly(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientFoo}, lanMembers(t, s1, LANMemberFilter{Partition: "foo"}))
			elemMatchAliveOnly(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientFoo}, lanMembers(t, s2, LANMemberFilter{Partition: "foo"}))
			elemMatchAliveOnly(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientFoo}, lanMembers(t, s3, LANMemberFilter{Partition: "foo"}))
			elemMatchAliveOnly(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientFoo}, foo1.LANMembersInAgentPartition())
			elemMatchAliveOnly(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientFoo}, lanMembers(t, foo1, LANMemberFilter{Partition: "foo"}))
		})

		t.Run("check bar partition", func(t *testing.T) {
			elemMatchAliveOnly(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientBar}, lanMembers(t, s1, LANMemberFilter{Partition: "bar"}))
			elemMatchAliveOnly(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientBar}, lanMembers(t, s2, LANMemberFilter{Partition: "bar"}))
			elemMatchAliveOnly(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientBar}, lanMembers(t, s3, LANMemberFilter{Partition: "bar"}))
			elemMatchAliveOnly(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientBar}, bar1.LANMembersInAgentPartition())
			elemMatchAliveOnly(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientBar}, lanMembers(t, bar1, LANMemberFilter{Partition: "bar"}))
		})

		t.Run("check the alpha segment", func(t *testing.T) {
			elemMatchAliveOnly(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientAlpha}, lanMembers(t, s1, LANMemberFilter{Segment: "alpha"}))
			elemMatchAliveOnly(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientAlpha}, lanMembers(t, s2, LANMemberFilter{Segment: "alpha"}))
			elemMatchAliveOnly(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientAlpha}, lanMembers(t, s3, LANMemberFilter{Segment: "alpha"}))
			elemMatchAliveOnly(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientAlpha}, alpha1.LANMembersInAgentPartition())
			elemMatchAliveOnly(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientAlpha}, lanMembers(t, alpha1, LANMemberFilter{Segment: "alpha"}))
			elemMatchAliveOnly(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientAlpha}, lanMembers(t, alpha1, LANMemberFilter{AllSegments: true}))
		})

		t.Run("check the beta segment", func(t *testing.T) {
			elemMatchAliveOnly(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientBeta}, lanMembers(t, s1, LANMemberFilter{Segment: "beta"}))
			elemMatchAliveOnly(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientBeta}, lanMembers(t, s2, LANMemberFilter{Segment: "beta"}))
			elemMatchAliveOnly(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientBeta}, lanMembers(t, s3, LANMemberFilter{Segment: "beta"}))
			elemMatchAliveOnly(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientBeta}, beta1.LANMembersInAgentPartition())
			elemMatchAliveOnly(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientBeta}, lanMembers(t, beta1, LANMemberFilter{Segment: "beta"}))
			elemMatchAliveOnly(t, []string{nodeServer1, nodeServer2, nodeServer3, nodeClientBeta}, lanMembers(t, beta1, LANMemberFilter{AllSegments: true}))
		})
	})

	testutil.RunStep(t, "leave and shutdown a server", func(t *testing.T) {
		assert.NoError(t, s3.Leave())
		assert.NoError(t, s3.Shutdown())
	})

	testutil.RunStep(t, "make sure the serf server leave has finished", func(t *testing.T) {
		retry.Run(t, func(r *retry.R) {
			// basic canonical memberships
			requireSerfMembersCount(r, s1.LANMembersInAgentPartition(), 5, 3)
			requireSerfMembersCount(r, s2.LANMembersInAgentPartition(), 5, 3)
			requireSerfMembersCount(r, default1.LANMembersInAgentPartition(), 5, 3)
			requireSerfMembersCount(r, foo1.LANMembersInAgentPartition(), 5, 3)
			requireSerfMembersCount(r, bar1.LANMembersInAgentPartition(), 5, 3)
			requireSerfMembersCount(r, alpha1.LANMembersInAgentPartition(), 5, 3)
			requireSerfMembersCount(r, beta1.LANMembersInAgentPartition(), 5, 3)

			// server floods
			allNodes1, err := s1.lanPoolAllMembers()
			require.NoError(r, err)
			allNodes2, err := s2.lanPoolAllMembers()
			require.NoError(r, err)

			requireSerfMembersCount(r, allNodes1, 13, 7)
			requireSerfMembersCount(r, allNodes2, 13, 7)
		})
	})

	t.Run("verify left server", func(t *testing.T) {
		t.Run("check default partition and segment", func(t *testing.T) {
			// LANMembersInAgentPartition for a server only returns back
			// segment=default:partition=default
			elemMatchAliveOnly(t, []string{nodeServer1, nodeServer2, nodeClientDefault}, s1.LANMembersInAgentPartition())
			elemMatchAliveOnly(t, []string{nodeServer1, nodeServer2, nodeClientDefault}, s2.LANMembersInAgentPartition())
			elemMatchAliveOnly(t, []string{nodeServer1, nodeServer2, nodeClientDefault}, default1.LANMembersInAgentPartition())

			// LANMembers can dump all segments for servers, but not for clients
			elemMatchAliveOnly(t, []string{nodeServer1, nodeServer2, nodeClientDefault, nodeClientAlpha, nodeClientBeta}, lanMembers(t, s1, LANMemberFilter{AllSegments: true}))
			elemMatchAliveOnly(t, []string{nodeServer1, nodeServer2, nodeClientDefault, nodeClientAlpha, nodeClientBeta}, lanMembers(t, s2, LANMemberFilter{AllSegments: true}))
			elemMatchAliveOnly(t, []string{nodeServer1, nodeServer2, nodeClientDefault}, lanMembers(t, default1, LANMemberFilter{AllSegments: true}))
		})

		t.Run("check foo partition", func(t *testing.T) {
			elemMatchAliveOnly(t, []string{nodeServer1, nodeServer2, nodeClientFoo}, lanMembers(t, s1, LANMemberFilter{Partition: "foo"}))
			elemMatchAliveOnly(t, []string{nodeServer1, nodeServer2, nodeClientFoo}, lanMembers(t, s2, LANMemberFilter{Partition: "foo"}))
			elemMatchAliveOnly(t, []string{nodeServer1, nodeServer2, nodeClientFoo}, foo1.LANMembersInAgentPartition())
			elemMatchAliveOnly(t, []string{nodeServer1, nodeServer2, nodeClientFoo}, lanMembers(t, foo1, LANMemberFilter{Partition: "foo"}))
		})

		t.Run("check bar partition", func(t *testing.T) {
			elemMatchAliveOnly(t, []string{nodeServer1, nodeServer2, nodeClientBar}, lanMembers(t, s1, LANMemberFilter{Partition: "bar"}))
			elemMatchAliveOnly(t, []string{nodeServer1, nodeServer2, nodeClientBar}, lanMembers(t, s2, LANMemberFilter{Partition: "bar"}))
			elemMatchAliveOnly(t, []string{nodeServer1, nodeServer2, nodeClientBar}, bar1.LANMembersInAgentPartition())
			elemMatchAliveOnly(t, []string{nodeServer1, nodeServer2, nodeClientBar}, lanMembers(t, bar1, LANMemberFilter{Partition: "bar"}))
		})

		t.Run("check the alpha segment", func(t *testing.T) {
			elemMatchAliveOnly(t, []string{nodeServer1, nodeServer2, nodeClientAlpha}, lanMembers(t, s1, LANMemberFilter{Segment: "alpha"}))
			elemMatchAliveOnly(t, []string{nodeServer1, nodeServer2, nodeClientAlpha}, lanMembers(t, s2, LANMemberFilter{Segment: "alpha"}))
			elemMatchAliveOnly(t, []string{nodeServer1, nodeServer2, nodeClientAlpha}, alpha1.LANMembersInAgentPartition())
			elemMatchAliveOnly(t, []string{nodeServer1, nodeServer2, nodeClientAlpha}, lanMembers(t, alpha1, LANMemberFilter{Segment: "alpha"}))
			elemMatchAliveOnly(t, []string{nodeServer1, nodeServer2, nodeClientAlpha}, lanMembers(t, alpha1, LANMemberFilter{AllSegments: true}))
		})

		t.Run("check the beta segment", func(t *testing.T) {
			elemMatchAliveOnly(t, []string{nodeServer1, nodeServer2, nodeClientBeta}, lanMembers(t, s1, LANMemberFilter{Segment: "beta"}))
			elemMatchAliveOnly(t, []string{nodeServer1, nodeServer2, nodeClientBeta}, lanMembers(t, s2, LANMemberFilter{Segment: "beta"}))
			elemMatchAliveOnly(t, []string{nodeServer1, nodeServer2, nodeClientBeta}, beta1.LANMembersInAgentPartition())
			elemMatchAliveOnly(t, []string{nodeServer1, nodeServer2, nodeClientBeta}, lanMembers(t, beta1, LANMemberFilter{Segment: "beta"}))
			elemMatchAliveOnly(t, []string{nodeServer1, nodeServer2, nodeClientBeta}, lanMembers(t, beta1, LANMemberFilter{AllSegments: true}))
		})
	})

	testutil.RunStep(t, "shutdown all clients", func(t *testing.T) {
		assert.NoError(t, default1.Shutdown())
		assert.NoError(t, foo1.Shutdown())
		assert.NoError(t, bar1.Shutdown())
		assert.NoError(t, alpha1.Shutdown())
		assert.NoError(t, beta1.Shutdown())
	})

	testutil.RunStep(t, "use a server to force leave prune everything serially", func(t *testing.T) {
		assert.NoError(t, s1.RemoveFailedNode(default1.config.NodeName, true, default1.AgentEnterpriseMeta()))
		assert.NoError(t, s1.RemoveFailedNode(foo1.config.NodeName, true, foo1.AgentEnterpriseMeta()))
		assert.NoError(t, s1.RemoveFailedNode(bar1.config.NodeName, true, bar1.AgentEnterpriseMeta()))
		assert.NoError(t, s1.RemoveFailedNode(alpha1.config.NodeName, true, alpha1.AgentEnterpriseMeta()))
		assert.NoError(t, s1.RemoveFailedNode(beta1.config.NodeName, true, beta1.AgentEnterpriseMeta()))
	})

	testutil.RunStep(t, "make sure the serf clients are left and pruned", func(t *testing.T) {
		retry.Run(t, func(r *retry.R) {
			requireSerfMembersCount(r, s1.LANMembersInAgentPartition(), 4, 2)
			requireSerfMembersCount(r, s2.LANMembersInAgentPartition(), 4, 2)

			// server floods
			allNodes1, err := s1.lanPoolAllMembers()
			require.NoError(r, err)
			allNodes2, err := s2.lanPoolAllMembers()
			require.NoError(r, err)

			requireSerfMembersCount(r, allNodes1, 8, 2)
			requireSerfMembersCount(r, allNodes2, 8, 2)
		})
	})
}

// TestServer_Enterprise_JoinLAN_SerfAllowedCIDRs test that IPs might be
// blocked with Serf.
//
// To run properly, this test requires to be able to bind and have access on
// 127.0.1.1 which is the case for most Linux machines and Windows, so Unit
// test will run in the CI.
//
// To run it on Mac OS, please run this command first, otherwise the test will
// be skipped: `sudo ifconfig lo0 alias 127.0.1.1 up`
func TestServer_Enterprise_JoinLAN_SerfAllowedCIDRs(t *testing.T) {
	// This test is just here to test segments and partitions
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	const targetAddr = "127.0.1.1"

	maybeSkipEntTest(t)
	skipIfCannotBindToIP(t, targetAddr)

	// Deliberately not choosing t.Parallel() here because this test uses so
	// many ports.

	lanCIDRs, err := memberlist.ParseCIDRs([]string{"127.0.0.1/32"})
	require.NoError(t, err)

	wanCIDRs, err := memberlist.ParseCIDRs([]string{"127.0.0.0/24", "::1/128"})
	require.NoError(t, err)

	// 1 server, 2 partitioned clients, and 2 segment clients
	topologyDC1 := testSetupLANServersAndClients(t, testLANTopologyConfig{
		Servers:          1,
		PartitionClients: map[string]int{"foo": 2},
		SegmentClients:   map[string]int{"alpha": 2},
		ConfigFn: func(idx int, isServer bool, partition, segment string, conf *Config) {
			if isServer {
				conf.SerfLANConfig.MemberlistConfig.CIDRsAllowed = lanCIDRs
				conf.SerfWANConfig.MemberlistConfig.CIDRsAllowed = wanCIDRs
				conf.Segments[0].SerfConfig.MemberlistConfig.CIDRsAllowed = lanCIDRs
			} else if idx == 1 {
				conf.SerfLANConfig.MemberlistConfig.BindAddr = targetAddr
			} else {
				conf.SerfLANConfig.MemberlistConfig.CIDRsAllowed = lanCIDRs
			}
		},
		ShouldJoinClientFn: func(idx int, partition, segment string) bool {
			return idx != 1
		},
	})
	var (
		s1     = topologyDC1.Servers[0]
		foo1   = topologyDC1.PartitionClients["foo"][0] // can't join
		foo2   = topologyDC1.PartitionClients["foo"][1]
		alpha1 = topologyDC1.SegmentClients["alpha"][0] // can't join
		alpha2 = topologyDC1.SegmentClients["alpha"][1]
	)

	var (
		nodeServer1      = "default/" + s1.config.NodeName
		nodeClientFoo1   = "foo/" + foo1.config.NodeName
		nodeClientFoo2   = "foo/" + foo2.config.NodeName
		nodeClientAlpha1 = "default/" + alpha1.config.NodeName
		nodeClientAlpha2 = "default/" + alpha2.config.NodeName
	)

	elemMatch := func(t *testing.T, expect []string, got []serf.Member) {
		t.Helper()
		require.ElementsMatch(t, expect, serfMembersToStringSlice(got))
	}

	// Try to join the two stragglers
	t.Run("partition join should be blocked", func(t *testing.T) {
		// Joining should be fine
		joinLANWithNoMembershipChecks(t, foo1, s1)
		// But membership is blocked if you go and take a peek on the server.
		t.Run("membership from the server", func(t *testing.T) {
			found, err := s1.LANMembers(LANMemberFilter{Partition: "foo"})
			require.NoError(t, err)
			elemMatch(t, []string{nodeServer1, nodeClientFoo2}, found)
		})
		t.Run("membership from the good client", func(t *testing.T) {
			elemMatch(t, []string{nodeServer1, nodeClientFoo2}, foo2.LANMembersInAgentPartition())
		})
		t.Run("membership from the bad client", func(t *testing.T) {
			elemMatch(t, []string{nodeServer1, nodeClientFoo1, nodeClientFoo2}, foo1.LANMembersInAgentPartition())
		})
	})

	t.Run("segment join should be blocked", func(t *testing.T) {
		// Joining should be fine
		joinLANWithNoMembershipChecks(t, alpha1, s1)
		// But membership is blocked if you go and take a peek on the server.
		t.Run("membership from the server", func(t *testing.T) {
			found, err := s1.LANMembers(LANMemberFilter{Segment: "alpha"})
			require.NoError(t, err)
			elemMatch(t, []string{nodeServer1, nodeClientAlpha2}, found)
		})
		t.Run("membership from the good client", func(t *testing.T) {
			elemMatch(t, []string{nodeServer1, nodeClientAlpha2}, alpha2.LANMembersInAgentPartition())
		})
		t.Run("membership from the bad client", func(t *testing.T) {
			elemMatch(t, []string{nodeServer1, nodeClientAlpha1, nodeClientAlpha2}, alpha1.LANMembersInAgentPartition())
		})
	})
}

type testLANTopology struct {
	Servers          []*Server
	FreeServers      []*Server
	DefaultClients   []*Client
	SegmentClients   map[string][]*Client
	PartitionClients map[string][]*Client
}

type testLANTopologyConfig struct {
	Token              string
	Servers            int
	FreeServers        int // not joined yet
	DefaultClients     int
	SegmentClients     map[string]int
	PartitionClients   map[string]int
	NameOverrideFn     func(idx int, isServer bool, partition, segment string) string
	ConfigFn           func(idx int, isServer bool, partition, segment string, conf *Config)
	ShouldJoinClientFn func(idx int, partition, segment string) bool
}

// testSetupLANServersAndClients creates a complicated set of LAN agents with a
// configurable mix of clients in segments and partitions.
func testSetupLANServersAndClients(t *testing.T, cfg testLANTopologyConfig) *testLANTopology {
	var (
		token            = cfg.Token
		servers          = cfg.Servers
		freeServers      = cfg.FreeServers
		defaultClients   = cfg.DefaultClients
		segmentClients   = cfg.SegmentClients
		partitionClients = cfg.PartitionClients
		nameOverrideFn   = cfg.NameOverrideFn

		allServers = servers + freeServers
	)
	require.True(t, servers > 0, "need servers")

	defaultNameFn := func(idx int, isServer bool, partition, segment string) string {
		switch {
		case isServer:
			return fmt.Sprintf("server%d", idx)
		case segment != "":
			return fmt.Sprintf("client-segment-%s%d", segment, idx)
		case !acl.IsDefaultPartition(partition):
			return fmt.Sprintf("client-partition-%s%d", partition, idx)
		default:
			return fmt.Sprintf("client-default%d", idx)
		}
	}
	var nameFn func(idx int, isServer bool, partition, segment string) string
	if nameOverrideFn == nil {
		nameFn = defaultNameFn
	} else {
		nameFn = func(idx int, isServer bool, partition, segment string) string {
			name := nameOverrideFn(idx, isServer, partition, segment)
			if name != "" {
				return name
			}
			return defaultNameFn(idx, isServer, partition, segment)
		}
	}

	configFn := cfg.ConfigFn
	if configFn == nil {
		configFn = func(idx int, isServer bool, partition, segment string, conf *Config) {}
	}

	shouldJoinClientFn := cfg.ShouldJoinClientFn
	if shouldJoinClientFn == nil {
		shouldJoinClientFn = func(idx int, partition, segment string) bool {
			return true
		}
	}

	// normalize client defaults
	{
		if n, ok := segmentClients[""]; ok && n > 0 {
			defaultClients += n
		}
		delete(segmentClients, "")

		if n, ok := partitionClients[pbpartition.DefaultName]; ok && n > 0 {
			defaultClients += n
		}
		delete(partitionClients, pbpartition.DefaultName)
	}

	var segmentNames []string
	for name := range segmentClients {
		segmentNames = append(segmentNames, name)
	}
	sort.Strings(segmentNames)

	var segPorts []int
	if numSegPorts := allServers * len(segmentClients); numSegPorts > 0 {
		// Each server gets one of each segment.
		segPorts = freeport.GetN(t, numSegPorts)
	}

	topology := &testLANTopology{
		SegmentClients:   make(map[string][]*Client),
		PartitionClients: make(map[string][]*Client),
	}

	{ // Create servers
		for i := 0; i < servers; i++ {
			idx := i
			dir, srv := testServerWithConfig(t, func(c *Config) {
				c.NodeName = nameFn(idx+1, true, "", "")
				c.Build = "1.7.3" // Ensure we can use Operator.SegmentAddr capability
				c.Bootstrap = (idx == 0)
				c.BootstrapExpect = servers
				for j, name := range segmentNames {
					port := segPorts[idx*len(segmentNames)+j]
					c.Segments = append(c.Segments, makeSegment(name, port))
				}
				configFn(idx+1, true, "", "", c)
			})
			t.Cleanup(func() {
				srv.Shutdown()
				os.RemoveAll(dir)
			})
			require.NotNil(t, srv.gossipPartitions)

			topology.Servers = append(topology.Servers, srv)
		}
		for i := 0; i < freeServers; i++ {
			idx := i + servers
			dir, srv := testServerWithConfig(t, func(c *Config) {
				c.SerfFloodInterval = 1 * time.Second
				c.NodeName = nameFn(idx+1, true, "", "")
				c.Build = "1.7.3" // Ensure we can use Operator.SegmentAddr capability
				c.Bootstrap = false
				c.BootstrapExpect = 0
				for j, name := range segmentNames {
					port := segPorts[idx*len(segmentNames)+j]
					c.Segments = append(c.Segments, makeSegment(name, port))
				}
				configFn(idx+1, true, "", "", c)
			})
			t.Cleanup(func() {
				srv.Shutdown()
				os.RemoveAll(dir)
			})
			require.NotNil(t, srv.gossipPartitions)

			topology.FreeServers = append(topology.FreeServers, srv)
		}
	}

	if servers > 1 {
		// Join servers
		srv0 := topology.Servers[0]
		for i, srv := range topology.Servers {
			if i == 0 {
				continue
			}
			joinLAN(t, srv, srv0) // server to server
		}
	}

	waitForLeaderEstablishment(t, topology.Servers...)
	for _, srv := range topology.Servers {
		testrpc.WaitForLeader(t, srv.RPC, "dc1", testrpc.WithToken(token))
	}

	if defaultClients > 0 {
		// Create default clients
		for i := 0; i < defaultClients; i++ {
			dir, a := testClientWithConfig(t, func(c *Config) {
				c.NodeName = nameFn(i+1, false, "default", "")
				configFn(i+1, false, "default", "", c)
			})
			t.Cleanup(func() {
				a.Shutdown()
				os.RemoveAll(dir)
			})

			topology.DefaultClients = append(topology.DefaultClients, a)
		}
	}

	if len(segmentNames) > 0 {
		// Create segment clients
		for _, name := range segmentNames {
			n := segmentClients[name]
			if n < 1 {
				continue
			}

			for i := 0; i < n; i++ {
				dir, a := testClientWithConfig(t, func(c *Config) {
					c.NodeName = nameFn(i+1, false, "", name)
					c.Segment = name
					configFn(i+1, false, "", name, c)
				})
				t.Cleanup(func() {
					a.Shutdown()
					os.RemoveAll(dir)
				})

				topology.SegmentClients[name] = append(topology.SegmentClients[name], a)
			}
		}
	}

	var partitionNames []string
	for name := range partitionClients {
		partitionNames = append(partitionNames, name)
	}
	sort.Strings(partitionNames)

	if len(partitionNames) > 0 {
		// Create partitions
		{
			srv0 := topology.Servers[0]
			partitionClient := testPartitionClient(t, srv0)
			for _, name := range partitionNames {
				_, err := partitionClient.Write(context.Background(), &pbpartition.PartitionWriteRequest{
					Partition: &pbpartition.Partition{Name: name},
					WriteRequest: &pbcommon.WriteRequest{
						Token: token,
					},
				})
				require.NoError(t, err)
			}
		}

		// Create partition clients
		for _, name := range partitionNames {
			n := partitionClients[name]
			if n < 1 {
				continue
			}

			for i := 0; i < n; i++ {
				dir, a := testClientWithConfig(t, func(c *Config) {
					c.NodeName = nameFn(i+1, false, name, "")
					c.AgentPartition = name
					configFn(i+1, false, name, "", c)
				})
				t.Cleanup(func() {
					a.Shutdown()
					os.RemoveAll(dir)
				})

				topology.PartitionClients[name] = append(topology.PartitionClients[name], a)
			}
		}

		// Wait until the servers are running their partition gossip syncer.
		for _, srv := range topology.Servers {
			retry.Run(t, func(r *retry.R) {
				require.Len(r, srv.gossipPartitions.ListSerfPartitions(), len(partitionNames)+1)
				requireSerfMembersCount(r, srv.LANMembersInAgentPartition(), servers, servers)
				for _, name := range partitionNames {
					filter := LANMemberFilter{Partition: name}
					got, err := srv.LANMembers(filter)
					require.NoError(r, err)
					requireSerfMembersCount(r, got, servers, servers)
				}
			})
		}
	}

	if len(topology.DefaultClients) > 0 || len(topology.SegmentClients) > 0 || len(topology.PartitionClients) > 0 {
		// Join all clients.
		srv0 := topology.Servers[0]
		for i, client := range topology.DefaultClients {
			if shouldJoinClientFn(i+1, "default", "") {
				joinLAN(t, client, srv0)
			}
		}
		for segment, clients := range topology.SegmentClients {
			for i, client := range clients {
				if shouldJoinClientFn(i+1, "", segment) {
					joinLAN(t, client, srv0)
				}
			}
		}
		for partition, clients := range topology.PartitionClients {
			for i, client := range clients {
				if shouldJoinClientFn(i+1, partition, "") {
					joinLAN(t, client, srv0)
				}
			}
		}
	}

	return topology
}

func serfMembersToStringSlice(members []serf.Member) []string {
	var out []string
	for _, m := range members {
		part := serfMemberPartitionOrDefault(m)
		out = append(out, part+"/"+m.Name)
	}
	return out
}

func requireSerfMembersCount(t require.TestingT, got []serf.Member, expectTotal int, expectAlive int) {
	alive := 0
	for _, m := range got {
		switch m.Status {
		case serf.StatusAlive:
			alive++
		}
	}
	require.Len(t, serfMembersToStringSlice(got), expectTotal, "serf: %+v", serfMembersToStringSliceWithStatus(got))
	require.Equal(t, expectAlive, alive, "serf: %+v", serfMembersToStringSliceWithStatus(got))
}

func serfMembersToStringSliceWithStatus(members []serf.Member) []string {
	var out []string
	for _, m := range members {
		part := serfMemberPartitionOrDefault(m)
		out = append(out, part+"/"+m.Name+":"+m.Status.String())
	}
	return out
}

type entTestEndpointServer struct {
	srv   *Server
	codec rpc.ClientCodec
	dir   string
}

func TestAgent_ReloadConfig_Reporting(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	dir1, s := testServerWithConfig(t, func(c *Config) {
		c.Reporting.License.Enabled = true
	})
	defer os.RemoveAll(dir1)
	defer s.Shutdown()

	testrpc.WaitForTestAgent(t, s.RPC, "dc1")

	require.Equal(t, true, s.config.Reporting.License.Enabled)

	require.NoError(t, os.Setenv(reporting.OptOutLicenseReportingEnvVar, ""))

	rc := ReloadableConfig{
		Reporting: Reporting{
			License: License{
				Enabled: false,
			},
		},
	}

	require.NoError(t, s.ReloadConfig(rc))

	// Check config is updated after reload
	require.Equal(t, false, s.config.Reporting.License.Enabled)
}

func TestAgent_ReloadConfig_Reporting_SetCAgent(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	dir1, s := testServerWithConfig(t, func(c *Config) {
		c.Reporting.License.Enabled = true
	})
	defer os.RemoveAll(dir1)
	defer s.Shutdown()

	testrpc.WaitForTestAgent(t, s.RPC, "dc1")

	testCases := []struct {
		name                  string
		cAgentIsNil           bool
		reportingBeforeReload bool
		isLeader              bool
		rc                    ReloadableConfig
	}{
		{
			name:                  "reporting disabled on Leader",
			reportingBeforeReload: false,
			isLeader:              true,
			cAgentIsNil:           true,
			rc: ReloadableConfig{
				Reporting: Reporting{
					License: License{
						Enabled: false,
					},
				},
			},
		},
		{
			name:                  "reporting enabled on Leader",
			reportingBeforeReload: true,
			isLeader:              true,
			cAgentIsNil:           false,
			rc: ReloadableConfig{
				Reporting: Reporting{
					License: License{
						Enabled: true,
					},
				},
			},
		},
		{
			name:                  "reporting disabled on non-Leader",
			reportingBeforeReload: false,
			isLeader:              false,
			cAgentIsNil:           true,
			rc: ReloadableConfig{
				Reporting: Reporting{
					License: License{
						Enabled: false,
					},
				},
			},
		},
		{
			name:                  "reporting enabled on non-Leader",
			reportingBeforeReload: true,
			isLeader:              false,
			cAgentIsNil:           true,
			rc: ReloadableConfig{
				Reporting: Reporting{
					License: License{
						Enabled: true,
					},
				},
			},
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			require.NoError(t, os.Setenv(reporting.OptOutLicenseReportingEnvVar, ""))
			mockServer := &reporting.MockServerDelegate{}
			if tc.rc.Reporting.License.Enabled {
				mockServer.On("IsLeader").
					Return(tc.isLeader).
					Once()
				if tc.isLeader {
					mockServer.On("GetSystemMetadata", reporting.SystemMetadataReportingProcessID).
						Return("01GY641JC86Z5AS62CRRYXE8NB", nil).
						Once()
				}
			}

			s.reportingManager = reporting.NewReportingManager(hclog.NewNullLogger(), reporting.EntDeps{LicenseManager: s.licenseManager}, mockServer, s.fsm.State())
			s.config = &Config{Reporting: Reporting{License: License{Enabled: tc.reportingBeforeReload}}}

			s.updateReportingConfig(tc.rc)

			// Check config is updated after reload
			require.Equal(t, tc.rc.Reporting.License.Enabled, s.config.Reporting.License.Enabled)

			require.Equal(t, tc.cAgentIsNil, s.reportingManager.EntDeps.CAgent == nil)
			mockServer.AssertExpectations(t)
		})
	}
}

func TestAgent_ReloadConfig_Reporting_EnvVar(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	dir1, s := testServerWithConfig(t, func(c *Config) {
		c.Reporting.License.Enabled = true
	})
	defer os.RemoveAll(dir1)
	defer s.Shutdown()

	testrpc.WaitForTestAgent(t, s.RPC, "dc1")

	testCases := map[string]struct {
		envVar                string
		reportingBeforeReload bool
		rc                    ReloadableConfig
		expected              bool
	}{
		"env_var_not_set": {
			reportingBeforeReload: true,
			expected:              false,
			rc: ReloadableConfig{
				Reporting: Reporting{
					License: License{
						Enabled: false,
					},
				},
			},
		},
		"env_var_empty": {
			envVar:                "",
			reportingBeforeReload: true,
			expected:              false,
			rc: ReloadableConfig{
				Reporting: Reporting{
					License: License{
						Enabled: false,
					},
				},
			},
		},
		"env_var_invalid_defaults_to_false": {
			envVar:                "test",
			reportingBeforeReload: true,
			expected:              true,
			rc: ReloadableConfig{
				Reporting: Reporting{
					License: License{
						Enabled: true,
					},
				},
			},
		},
		"env_var_set_0_treated_as_false": {
			envVar:                "0",
			reportingBeforeReload: true,
			expected:              true,
			rc: ReloadableConfig{
				Reporting: Reporting{
					License: License{
						Enabled: true,
					},
				},
			},
		},
		"env_var_set_1_treated_as_true": {
			envVar:                "1",
			reportingBeforeReload: true,
			expected:              false,
			rc: ReloadableConfig{
				Reporting: Reporting{
					License: License{
						Enabled: false,
					},
				},
			},
		},
		"env_var_set_true": {
			envVar:                "true",
			reportingBeforeReload: false,
			expected:              false,
			rc: ReloadableConfig{
				Reporting: Reporting{
					License: License{
						Enabled: true,
					},
				},
			},
		},
		"env_var_set_false": {
			envVar:                "false",
			reportingBeforeReload: false,
			expected:              true,
			rc: ReloadableConfig{
				Reporting: Reporting{
					License: License{
						Enabled: true,
					},
				},
			},
		},
	}
	for name, tc := range testCases {
		t.Run(name, func(t *testing.T) {
			require.NoError(t, os.Setenv(reporting.OptOutLicenseReportingEnvVar, tc.envVar))

			s.config = &Config{Reporting: Reporting{License: License{Enabled: tc.reportingBeforeReload}}}

			s.updateReportingConfig(tc.rc)

			require.Equal(t, tc.expected, s.config.Reporting.License.Enabled)
		})
	}
}

func TestServer_InitTenancy(t *testing.T) {
	t.Parallel()

	_, conf := testServerConfig(t)
	deps := newDefaultDeps(t, conf)
	deps.Experiments = []string{"v2tenancy"}
	deps.Registry = NewTypeRegistry()

	s, err := newServerWithDeps(t, conf, deps)
	require.NoError(t, err)

	// first initTenancy call happens here
	waitForLeaderEstablishment(t, s)
	testrpc.WaitForLeader(t, s.RPC, "dc1")

	nsID := &pbresource.ID{
		Type:    pbtenancy.NamespaceType,
		Tenancy: resource.DefaultPartitionedTenancy(),
		Name:    resource.DefaultNamespaceName,
	}

	ns, err := s.resourceServiceServer.Backend.Read(context.Background(), storage.StrongConsistency, nsID)
	require.NoError(t, err)
	require.Equal(t, resource.DefaultNamespaceName, ns.Id.Name)

	apID := &pbresource.ID{
		Type:    pbtenancy.PartitionType,
		Tenancy: resource.DefaultClusteredTenancy(),
		Name:    resource.DefaultPartitionName,
	}

	ap, err := s.resourceServiceServer.Backend.Read(context.Background(), storage.StrongConsistency, apID)
	require.NoError(t, err)
	require.Equal(t, resource.DefaultPartitionName, ap.Id.Name)

	// explicitly call initiTenancy to verify we do not re-create
	err = s.initTenancy(context.Background(), s.resourceServiceServer.Backend)
	require.NoError(t, err)

	// read namespace again
	storedNS, err := s.resourceServiceServer.Backend.Read(context.Background(), storage.StrongConsistency, nsID)
	require.NoError(t, err)

	require.Equal(t, ns.Id.Uid, storedNS.Id.Uid)
	require.Equal(t, ns.Generation, storedNS.Generation)
	require.Equal(t, ns.Version, storedNS.Version)

	// read partition again
	storedAP, err := s.resourceServiceServer.Backend.Read(context.Background(), storage.StrongConsistency, apID)
	require.NoError(t, err)

	require.Equal(t, ap.Id.Uid, storedAP.Id.Uid)
	require.Equal(t, ap.Generation, storedAP.Generation)
	require.Equal(t, ap.Version, storedAP.Version)
}
