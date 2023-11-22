//go:build consulent

package consul

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/internal/resource"
	"github.com/hashicorp/consul/internal/storage"
	libserf "github.com/hashicorp/consul/lib/serf"
	"github.com/hashicorp/consul/proto-public/pbresource"
	pbtenancy "github.com/hashicorp/consul/proto-public/pbtenancy/v2beta1"
	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/hashicorp/consul/sdk/testutil/retry"
	"github.com/hashicorp/consul/testrpc"
)

func TestLeader_Reconcile_Enterprise(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	aclDefaultDenyFn := func(c *Config) {
		// Enable acls in default deny and do not give agent tokens to
		// clients so that reconcile is the only way to create nodes in the
		// catalog.
		c.ACLsEnabled = true
		c.ACLResolverSettings.ACLDefaultPolicy = "deny"
	}

	topology := testSetupLANServersAndClients(t, testLANTopologyConfig{
		Servers:          3,
		DefaultClients:   2,
		SegmentClients:   map[string]int{"alpha": 1},
		PartitionClients: map[string]int{"foo": 1},
		ConfigFn: func(idx int, isServer bool, partition, segment string, conf *Config) {
			aclDefaultDenyFn(conf)
			if isServer {
				conf.ACLInitialManagementToken = "root"
			}
		},
		Token: "root",
		NameOverrideFn: func(idx int, isServer bool, partition, segment string) string {
			if isServer {
				return ""
			}

			// Ensure our replacement client later has the same name but in
			// another segment.
			switch {
			case partition == "" && segment == "alpha" && idx == 1:
				return "seg-shared-name"
			case partition == "default" && segment == "" && idx == 1:
				return "seg-shared-name"
			case partition == "foo" && segment == "" && idx == 1:
				return "part-shared-name"
			case partition == "default" && segment == "" && idx == 2:
				return "part-shared-name"
			default:
				return ""
			}
		},
		ShouldJoinClientFn: func(idx int, partition, segment string) bool {
			if partition == "default" && idx == 1 {
				return false
			}
			if partition == "default" && idx == 2 {
				return false
			}
			return true
		},
	})
	var (
		s1 = topology.Servers[0]
		s2 = topology.Servers[1]
		s3 = topology.Servers[2]
		c1 = topology.SegmentClients["alpha"][0]
		c2 = topology.DefaultClients[0]
		c3 = topology.PartitionClients["foo"][0]
		c4 = topology.DefaultClients[1]
	)

	retry.Run(t, func(r *retry.R) {
		m1, err := s1.LANMembers(LANMemberFilter{AllSegments: true})
		require.NoError(r, err)
		m2, err := s2.LANMembers(LANMemberFilter{AllSegments: true})
		require.NoError(r, err)
		m3, err := s3.LANMembers(LANMemberFilter{AllSegments: true})
		require.NoError(r, err)

		assert.Equal(r, 4, len(m1))
		assert.Equal(r, 4, len(m2))
		assert.Equal(r, 4, len(m3))
	})

	testutil.RunStep(t, "initial client reconcile", func(t *testing.T) {
		// Make sure the clients get registered by reconcile.
		retry.Run(t, func(r *retry.R) {
			_, segNode, err := s1.fsm.State().GetNode(c1.config.NodeName, nil, "")
			require.NoError(r, err)
			require.NotNil(r, segNode, "segment client not registered")

			_, partNode, err := s1.fsm.State().GetNode(c3.config.NodeName, &acl.EnterpriseMeta{Partition: "foo"}, "")
			require.NoError(r, err)
			require.NotNil(r, partNode, "partition client not registered")
		})
	})

	testutil.RunStep(t, "leave the segment and partition nodes", func(t *testing.T) {
		// Make the client leave then make sure it gets pulled out of the catalog.
		require.NoError(t, c1.Leave(), "segment")
		require.NoError(t, c3.Leave(), "partition")

		retry.Run(t, func(r *retry.R) {
			_, segNode, err := s1.fsm.State().GetNode(c1.config.NodeName, nil, "")
			require.NoError(r, err)
			require.Nil(r, segNode, "segment client still registered")

			_, partNode, err := s1.fsm.State().GetNode(c3.config.NodeName, &acl.EnterpriseMeta{Partition: "foo"}, "")
			require.NoError(r, err)
			require.Nil(r, partNode, "partition client still registered")
		})
	})

	testutil.RunStep(t, "join with same names in the default segment/partition", func(t *testing.T) {
		// Now join it with the same name in another segment.
		joinLAN(t, c2, s1)
		joinLAN(t, c4, s1)
	})

	// There's no way to kick a reconcile and wait for it, so we have to
	// call it manually on the leader.
	var kicked bool
	for _, s := range []*Server{s1, s2, s3} {
		if s.IsLeader() {
			require.NoError(t, s.reconcile())
			kicked = true
			break
		}
	}
	require.True(t, kicked, "can't reconcile again")

	retry.Run(t, func(r *retry.R) {
		_, node, err := s1.fsm.State().GetNode(c1.config.NodeName, nil, "")
		require.NoError(r, err)
		require.NotNil(r, node, "client not registered")
	})

	testutil.RunStep(t, "second client reconcile", func(t *testing.T) {
		// Make sure the clients get registered again.
		retry.Run(t, func(r *retry.R) {
			// c1 and c2 have the same name so there's no point in querying it twice
			_, segNode, err := s1.fsm.State().GetNode(c2.config.NodeName, nil, "")
			require.NoError(r, err)
			require.NotNil(r, segNode, "partition client not registered")

			_, partNode, err := s1.fsm.State().GetNode(c3.config.NodeName, &acl.EnterpriseMeta{Partition: "foo"}, "")
			require.NoError(r, err)
			require.Nil(r, partNode, "partition client still registered")

			_, partNode, err = s1.fsm.State().GetNode(c4.config.NodeName, nil, "")
			require.NoError(r, err)
			require.NotNil(r, partNode, "partition client not registered")
		})
	})
}

func updateSerfTags(s *Server, key, value string) {
	libserf.UpdateTag(s.serfLAN, key, value)

	if s.serfWAN != nil {
		libserf.UpdateTag(s.serfWAN, key, value)
	}

	// Update all segments
	for _, segment := range s.segmentLAN {
		libserf.UpdateTag(segment, key, value)
	}

	// Update all partitions
	for _, name := range s.gossipPartitions.ListSerfPartitions() {
		if cluster, ok := s.gossipPartitions.GetSerfPartition(name); ok {
			libserf.UpdateTag(cluster, key, value)
		}
	}

	// Update all the network areas
	for _, id := range s.gossipNetwork.ListAreas() {
		if cluster, ok := s.gossipNetwork.GetArea(id); ok {
			libserf.UpdateTag(cluster, key, value)
		}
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

	apID := &pbresource.ID{
		Type:    pbtenancy.PartitionType,
		Tenancy: resource.DefaultClusteredTenancy(),
		Name:    resource.DefaultPartitionName,
	}

	ap, err := s.resourceServiceServer.Backend.Read(context.Background(), storage.StrongConsistency, apID)
	require.NoError(t, err)
	require.Equal(t, resource.DefaultPartitionName, ap.Id.Name)

	nsID := &pbresource.ID{
		Type:    pbtenancy.NamespaceType,
		Tenancy: resource.DefaultPartitionedTenancy(),
		Name:    resource.DefaultNamespaceName,
	}

	ns, err := s.resourceServiceServer.Backend.Read(context.Background(), storage.StrongConsistency, nsID)
	require.NoError(t, err)
	require.Equal(t, resource.DefaultNamespaceName, ns.Id.Name)

	// explicitly call initiTenancy to verify we do not re-create
	err = s.initTenancy(context.Background(), s.resourceServiceServer.Backend)
	require.NoError(t, err)

	// read partition again
	storedAP, err := s.resourceServiceServer.Backend.Read(context.Background(), storage.StrongConsistency, apID)
	require.NoError(t, err)

	require.Equal(t, ap.Id.Uid, storedAP.Id.Uid)
	require.Equal(t, ap.Generation, storedAP.Generation)
	require.Equal(t, ap.Version, storedAP.Version)

	// read namespace again
	storedNS, err := s.resourceServiceServer.Backend.Read(context.Background(), storage.StrongConsistency, nsID)
	require.NoError(t, err)

	require.Equal(t, ns.Id.Uid, storedNS.Id.Uid)
	require.Equal(t, ns.Generation, storedNS.Generation)
	require.Equal(t, ns.Version, storedNS.Version)
}
