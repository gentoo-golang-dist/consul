// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: BUSL-1.1

package peering

import (
	"fmt"
	"testing"

	"github.com/hashicorp/consul/testing/deployer/topology"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/test/integration/consul-container/libs/utils"
)

// note: unlike other *Suite structs that are per-peering direction,
// this one is special and does all directions itself, because the
// setup is not exactly symmetrical
type ac6FailoversSuite struct {
	// inputs
	// when true, put the client in the dialer peer; otherwise, put client in accepter cluster
	ClientInDial bool
	// when true, put the client in the nondefault partition; otherwise in the default
	ClientInNondefault bool
	// when true, failover to nondefault partition (ENT-only); otherwise, failover to default
	FailoverToPartNondefault bool

	// deduced from inputs
	clientPart   string
	failoverPart string

	// launch outputs, for querying during test
	clientSID topology.ServiceID
	// near = same DC as client; far = other DC
	nearServerSID topology.ServiceID
	// used to remove the node and trigger failover
	nearServerNode topology.NodeID
	farServerSID   topology.ServiceID
	farServerNode  topology.NodeID
}

// Note: this test cannot share topo
func TestAC6Failovers(t *testing.T) {
	testOne := func(t *testing.T, clientInDial bool, clientInNonDefault bool, toNondefault bool) {
		t.Helper()
		ct := NewCommonTopo(t)
		s := &ac6FailoversSuite{
			ClientInDial:             clientInDial,
			ClientInNondefault:       clientInNonDefault,
			FailoverToPartNondefault: toNondefault,
		}
		s.setup(t, ct)
		ct.Launch(t)
		s.test(t, ct)
	}
	t.Run("clientIn=accepter part=default->default", func(t *testing.T) {
		t.Parallel()
		testOne(t, false, false, false)
	})
	t.Run("clientIn=accepter part=default->nondefault", func(t *testing.T) {
		t.Parallel()
		testOne(t, false, false, true)
	})
	t.Run("clientIn=accepter part=nondefault->default", func(t *testing.T) {
		t.Parallel()
		testOne(t, false, true, false)
	})
	t.Run("clientIn=accepter part=nondefault->nondefault", func(t *testing.T) {
		t.Parallel()
		testOne(t, false, true, true)
	})

	t.Run("clientIn=dialer part=default->default", func(t *testing.T) {
		t.Parallel()
		testOne(t, true, false, false)
	})
	t.Run("clientIn=dialer part=default->nondefault", func(t *testing.T) {
		t.Parallel()
		testOne(t, true, false, true)
	})
	t.Run("clientIn=dialer part=nondefault->default", func(t *testing.T) {
		t.Parallel()
		testOne(t, true, true, false)
	})
	t.Run("clientIn=dialer part=nondefault->nondefault", func(t *testing.T) {
		t.Parallel()
		testOne(t, true, true, true)
	})
}

func (s *ac6FailoversSuite) setup(t *testing.T, ct *commonTopo) {
	// TODO: check for enterprise
	if !utils.IsEnterprise() && (s.ClientInNondefault || s.FailoverToPartNondefault) {
		t.Skip("ENT required for nondefault partitions")
	}

	s.clientPart = "default"
	if s.ClientInNondefault {
		s.clientPart = "part1"
	}

	clientClu := ct.DC1
	failoverClu := ct.DC2
	if s.ClientInDial {
		clientClu = ct.DC2
		failoverClu = ct.DC1
	}

	s.failoverPart = "default"
	if s.FailoverToPartNondefault {
		s.failoverPart = "part1"
	}

	// - server in clientPartition/DC (main target)
	nearServerSID := topology.ServiceID{
		Name:      "ac6-server",
		Partition: s.clientPart,
	}
	nearServer := NewFortioServiceWithDefaults(
		clientClu.Datacenter,
		nearServerSID,
		nil,
	)
	// TODO: do we need to export main server to peers?
	nearServerNode := ct.AddServiceNode(clientClu, serviceExt{Service: nearServer})

	clientClu.InitialConfigEntries = append(clientClu.InitialConfigEntries,
		// TODO: pretty sure serviceExt does this config entry for us
		&api.ServiceConfigEntry{
			Kind:      api.ServiceDefaults,
			Name:      nearServer.ID.Name,
			Partition: ConfigEntryPartition(s.clientPart),
			Protocol:  "http",
		},
		&api.ServiceResolverConfigEntry{
			Kind:      api.ServiceResolver,
			Name:      nearServer.ID.Name,
			Partition: ConfigEntryPartition(s.clientPart),
			Failover: map[string]api.ServiceResolverFailover{
				"*": {
					Targets: []api.ServiceResolverFailoverTarget{
						{
							Peer: LocalPeerName(failoverClu, s.failoverPart),
						},
					},
				},
			},
		},
	)
	// - server in otherPartition/otherDC
	farServerSID := topology.ServiceID{
		Name:      "ac6-server",
		Partition: s.failoverPart,
	}
	farServer := NewFortioServiceWithDefaults(
		failoverClu.Datacenter,
		farServerSID,
		nil,
	)
	ct.ExportService(failoverClu, s.failoverPart,
		api.ExportedService{
			Name: nearServer.ID.Name,
			Consumers: []api.ServiceConsumer{
				{
					Peer: LocalPeerName(clientClu, s.clientPart),
				},
			},
		},
	)
	farServerNode := ct.AddServiceNode(failoverClu, serviceExt{Service: farServer})

	clientClu.InitialConfigEntries = append(clientClu.InitialConfigEntries,
		&api.ServiceConfigEntry{
			Kind:      api.ServiceDefaults,
			Name:      farServer.ID.Name,
			Partition: ConfigEntryPartition(farServer.ID.Partition),
			Protocol:  "http",
		},
		&api.ServiceResolverConfigEntry{
			Kind:      api.ServiceResolver,
			Name:      nearServer.ID.Name,
			Partition: ConfigEntryPartition(s.clientPart),
			Failover: map[string]api.ServiceResolverFailover{
				"*": {
					Targets: []api.ServiceResolverFailoverTarget{
						{
							Peer: LocalPeerName(failoverClu, s.failoverPart),
						},
					},
				},
			},
		},
	)

	clientSID := topology.ServiceID{
		Name:      "ac6-client",
		Partition: s.clientPart,
	}
	client := NewFortioServiceWithDefaults(
		clientClu.Datacenter,
		clientSID,
		func(s *topology.Service) {
			// Upstream per partition
			s.Upstreams = []*topology.Upstream{
				{
					ID: topology.ServiceID{
						Name:      nearServer.ID.Name,
						Partition: nearServer.ID.Partition,
					},
					LocalPort: 5000,
					// exposed so we can hit it directly
					// TODO: we shouldn't do this; it's not realistic
					LocalAddress: "0.0.0.0",
				},
			}
		},
	)
	ct.AddServiceNode(clientClu, serviceExt{Service: client})
	clientClu.InitialConfigEntries = append(clientClu.InitialConfigEntries,
		&api.ServiceConfigEntry{
			Kind:      api.ServiceDefaults,
			Name:      client.ID.Name,
			Partition: ConfigEntryPartition(client.ID.Partition),
			Protocol:  "http",
		},
	)

	// intentions
	clientClu.InitialConfigEntries = append(clientClu.InitialConfigEntries,
		&api.ServiceIntentionsConfigEntry{
			Kind:      api.ServiceIntentions,
			Name:      nearServer.ID.Name,
			Partition: ConfigEntryPartition(nearServer.ID.Partition),
			Sources: []*api.SourceIntention{
				{
					Name:      client.ID.Name,
					Partition: ConfigEntryPartition(client.ID.Partition),
					Action:    api.IntentionActionAllow,
				},
			},
		},
	)

	failoverClu.InitialConfigEntries = append(failoverClu.InitialConfigEntries,
		&api.ServiceIntentionsConfigEntry{
			Kind:      api.ServiceIntentions,
			Name:      farServer.ID.Name,
			Partition: ConfigEntryPartition(farServer.ID.Partition),
			Sources: []*api.SourceIntention{
				{
					Name:   client.ID.Name,
					Peer:   LocalPeerName(clientClu, s.clientPart),
					Action: api.IntentionActionAllow,
				},
			},
		},
	)

	s.clientSID = clientSID
	s.nearServerSID = nearServerSID
	s.farServerSID = farServerSID
	s.nearServerNode = nearServerNode.ID()
	s.farServerNode = farServerNode.ID()
}

func (s *ac6FailoversSuite) test(t *testing.T, ct *commonTopo) {
	// NOTE: *not parallel* because we mutate resources that are shared
	// between test cases (disable/enable nodes)

	clientClu := ct.Sprawl.Topology().Clusters["dc1"]
	failoverClu := ct.Sprawl.Topology().Clusters["dc2"]
	if s.ClientInDial {
		clientClu = ct.Sprawl.Topology().Clusters["dc2"]
		failoverClu = ct.Sprawl.Topology().Clusters["dc1"]
	}

	svcs := clientClu.ServicesByID(s.clientSID)
	require.Len(t, svcs, 1, "expected exactly one client in datacenter")

	client := svcs[0]
	require.Len(t, client.Upstreams, 1, "expected one upstream for client")
	upstream := client.Upstreams[0]

	fmt.Println("### preconditions")

	// this is the server in the same DC and partitions as client
	serverSID := s.nearServerSID
	serverSID.Normalize()
	ct.Assert.FortioFetch2FortioName(t, client, upstream, clientClu.Name, serverSID)

	ct.Assert.CatalogServiceExists(t, clientClu.Name, upstream.ID.Name, utils.CompatQueryOpts(&api.QueryOptions{
		Partition: upstream.ID.Partition,
	}))

	if t.Failed() {
		t.Fatal("failed preconditions")
	}

	fmt.Println("### failover")

	cfg := ct.Sprawl.Config()
	DisableNode(t, cfg, clientClu.Name, s.nearServerNode)
	var expectUID topology.ServiceID
	if !s.FailoverToPartNondefault {
		expectUID = topology.ServiceID{
			Name:      upstream.ID.Name,
			Partition: "default",
		}
	} else {
		expectUID = topology.ServiceID{
			Name:      upstream.ID.Name,
			Partition: "part1",
		}
	}
	expectUID.Normalize()
	require.NoError(t, ct.Sprawl.RelaunchWithPhase(cfg, "failover"))
	// Clusters for imported services rely on outlier detection for
	// failovers, NOT eds_health_status. This means that killing the
	// node above does not actually make the envoy cluster UNHEALTHY
	// so we do not assert for it.
	ct.Assert.FortioFetch2FortioName(t, client, upstream, failoverClu.Name, expectUID)
}
