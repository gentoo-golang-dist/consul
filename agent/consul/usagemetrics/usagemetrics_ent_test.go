//go:build consulent

package usagemetrics

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/armon/go-metrics"
	"github.com/hashicorp/go-uuid"
	"github.com/hashicorp/serf/serf"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/consul/state"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/private/pbnamespace"
	"github.com/hashicorp/consul/proto/private/pbpartition"
	"github.com/hashicorp/consul/proto/private/pbpeering"
	"github.com/hashicorp/consul/sdk/testutil"
)

func newStateStore() (*state.Store, error) {
	s := state.NewStateStore(nil)

	// Register the default partition, since this happens in the leader
	// establisment goroutine of the server.
	if err := s.PartitionWrite(0, &pbpartition.Partition{Name: pbpartition.DefaultName}); err != nil {
		return nil, err
	}

	// Register the default namespaces, since this happens in the leader
	// establisment goroutine of the server.
	if err := s.NamespaceWrite(0, &pbnamespace.Namespace{Name: "default", Partition: pbpartition.DefaultName}, true); err != nil {
		return nil, err
	}

	return s, nil
}

func TestUsageReporter_emitNodeUsage_Enterprise(t *testing.T) {
	type testCase struct {
		modfiyStateStore func(t *testing.T, s *state.Store)
		expectedGauges   map[string]metrics.GaugeValue
	}

	run := func(t *testing.T, tcase testCase) {
		// Only have a single interval for the test
		sink := metrics.NewInmemSink(1*time.Minute, 1*time.Minute)
		cfg := metrics.DefaultConfig("consul.usage.test")
		cfg.EnableHostname = false
		metrics.NewGlobal(cfg, sink)

		mockStateProvider := &mockStateProvider{}
		s, err := newStateStore()
		require.NoError(t, err)
		if tcase.modfiyStateStore != nil {
			tcase.modfiyStateStore(t, s)
		}
		mockStateProvider.On("State").Return(s)

		reporter, err := NewUsageMetricsReporter(
			new(Config).
				WithStateProvider(mockStateProvider).
				WithLogger(testutil.Logger(t)).
				WithDatacenter("dc1").
				WithGetMembersFunc(noopGetMembers),
		)
		require.NoError(t, err)

		reporter.runOnce()

		intervals := sink.Data()
		require.Len(t, intervals, 1)
		intv := intervals[0]

		got := retainGaugesWithPrefixes(intv.Gauges, "consul.usage.test.consul.state.nodes;", "consul.usage.test.state.nodes;")
		assertEqualGaugeMaps(t, tcase.expectedGauges, got)
	}

	cases := map[string]testCase{
		"empty-state": {
			expectedGauges: map[string]metrics.GaugeValue{
				"consul.usage.test.consul.state.nodes;datacenter=dc1;partition=default": {
					Name:  "consul.usage.test.consul.state.nodes",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
					},
				},
				"consul.usage.test.state.nodes;datacenter=dc1;partition=default": {
					Name:  "consul.usage.test.state.nodes",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
					},
				},
			},
		},
		"nodes": {
			modfiyStateStore: func(t *testing.T, s *state.Store) {
				// register two partitions
				next := uint64(1)
				require.NoError(t, s.PartitionWrite(next, &pbpartition.Partition{Name: "alpha"}))
				next++
				require.NoError(t, s.PartitionWrite(next, &pbpartition.Partition{Name: "beta"}))
				next++
				require.NoError(t, s.EnsureNode(next, &structs.Node{Node: "foo", Address: "127.0.0.1"}))
				next++
				require.NoError(t, s.EnsureNode(next, &structs.Node{Node: "bar", Address: "127.0.0.2"}))
				next++
				require.NoError(t, s.EnsureNode(next, &structs.Node{Node: "baz", Address: "127.0.0.3"}))
				next++
				require.NoError(t, s.EnsureNode(next, &structs.Node{Node: "strange", Address: "127.0.0.4", Partition: "alpha"}))
				next++
				require.NoError(t, s.EnsureNode(next, &structs.Node{Node: "charmed", Address: "127.0.0.5", Partition: "beta"}))
			},
			expectedGauges: map[string]metrics.GaugeValue{
				"consul.usage.test.consul.state.nodes;datacenter=dc1;partition=default": {
					Name:  "consul.usage.test.consul.state.nodes",
					Value: 3,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
					},
				},
				"consul.usage.test.consul.state.nodes;datacenter=dc1;partition=alpha": {
					Name:  "consul.usage.test.consul.state.nodes",
					Value: 1,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "alpha"},
					},
				},
				"consul.usage.test.consul.state.nodes;datacenter=dc1;partition=beta": {
					Name:  "consul.usage.test.consul.state.nodes",
					Value: 1,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "beta"},
					},
				},
				"consul.usage.test.state.nodes;datacenter=dc1;partition=default": {
					Name:  "consul.usage.test.state.nodes",
					Value: 3,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
					},
				},
				"consul.usage.test.state.nodes;datacenter=dc1;partition=alpha": {
					Name:  "consul.usage.test.state.nodes",
					Value: 1,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "alpha"},
					},
				},
				"consul.usage.test.state.nodes;datacenter=dc1;partition=beta": {
					Name:  "consul.usage.test.state.nodes",
					Value: 1,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "beta"},
					},
				},
			},
		},
	}

	for name, tcase := range cases {
		t.Run(name, func(t *testing.T) {
			run(t, tcase)
		})
	}
}

func TestUsageReporter_emitPeeringUsage_Enterprise(t *testing.T) {
	type testCase struct {
		modfiyStateStore func(t *testing.T, s *state.Store)
		expectedGauges   map[string]metrics.GaugeValue
	}

	run := func(t *testing.T, tcase testCase) {
		// Only have a single interval for the test
		sink := metrics.NewInmemSink(1*time.Minute, 1*time.Minute)
		cfg := metrics.DefaultConfig("consul.usage.test")
		cfg.EnableHostname = false
		metrics.NewGlobal(cfg, sink)

		mockStateProvider := &mockStateProvider{}
		s, err := newStateStore()
		require.NoError(t, err)
		if tcase.modfiyStateStore != nil {
			tcase.modfiyStateStore(t, s)
		}
		mockStateProvider.On("State").Return(s)

		reporter, err := NewUsageMetricsReporter(
			new(Config).
				WithStateProvider(mockStateProvider).
				WithLogger(testutil.Logger(t)).
				WithDatacenter("dc1").
				WithGetMembersFunc(noopGetMembers),
		)
		require.NoError(t, err)

		reporter.runOnce()

		intervals := sink.Data()
		require.Len(t, intervals, 1)
		intv := intervals[0]

		got := retainGaugesWithPrefixes(intv.Gauges, "consul.usage.test.consul.state.peerings;", "consul.usage.test.state.peerings;")
		assertEqualGaugeMaps(t, tcase.expectedGauges, got)
	}

	cases := map[string]testCase{
		"empty-state": {
			expectedGauges: map[string]metrics.GaugeValue{
				"consul.usage.test.consul.state.peerings;datacenter=dc1;partition=default": {
					Name:  "consul.usage.test.consul.state.peerings",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
					},
				},
				"consul.usage.test.state.peerings;datacenter=dc1;partition=default": {
					Name:  "consul.usage.test.state.peerings",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
					},
				},
			},
		},
		"peerings": {
			modfiyStateStore: func(t *testing.T, s *state.Store) {
				// register two partitions
				next := uint64(1)
				require.NoError(t, s.PartitionWrite(next, &pbpartition.Partition{Name: "alpha"}))
				next++
				require.NoError(t, s.PartitionWrite(next, &pbpartition.Partition{Name: "beta"}))
				next++
				require.NoError(t, s.EnsureNode(next, &structs.Node{Node: "foo", Address: "127.0.0.1"}))
				id, err := uuid.GenerateUUID()
				require.NoError(t, err)
				require.NoError(t, s.PeeringWrite(next, &pbpeering.PeeringWriteRequest{Peering: &pbpeering.Peering{Name: "foo", ID: id}}))
				next++
				id, err = uuid.GenerateUUID()
				require.NoError(t, err)
				require.NoError(t, s.PeeringWrite(next, &pbpeering.PeeringWriteRequest{Peering: &pbpeering.Peering{Name: "bar", ID: id}}))
				next++
				id, err = uuid.GenerateUUID()
				require.NoError(t, err)
				require.NoError(t, s.PeeringWrite(next, &pbpeering.PeeringWriteRequest{Peering: &pbpeering.Peering{Name: "baz", ID: id}}))
				next++
				id, err = uuid.GenerateUUID()
				require.NoError(t, err)
				require.NoError(t, s.PeeringWrite(next, &pbpeering.PeeringWriteRequest{Peering: &pbpeering.Peering{Name: "strange", ID: id, Partition: "alpha"}}))
				next++
				id, err = uuid.GenerateUUID()
				require.NoError(t, err)
				require.NoError(t, s.PeeringWrite(next, &pbpeering.PeeringWriteRequest{Peering: &pbpeering.Peering{Name: "charmed", ID: id, Partition: "beta"}}))
			},
			expectedGauges: map[string]metrics.GaugeValue{
				"consul.usage.test.consul.state.peerings;datacenter=dc1;partition=default": {
					Name:  "consul.usage.test.consul.state.peerings",
					Value: 3,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
					},
				},
				"consul.usage.test.consul.state.peerings;datacenter=dc1;partition=alpha": {
					Name:  "consul.usage.test.consul.state.peerings",
					Value: 1,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "alpha"},
					},
				},
				"consul.usage.test.consul.state.peerings;datacenter=dc1;partition=beta": {
					Name:  "consul.usage.test.consul.state.peerings",
					Value: 1,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "beta"},
					},
				},
				"consul.usage.test.state.peerings;datacenter=dc1;partition=default": {
					Name:  "consul.usage.test.state.peerings",
					Value: 3,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
					},
				},
				"consul.usage.test.state.peerings;datacenter=dc1;partition=alpha": {
					Name:  "consul.usage.test.state.peerings",
					Value: 1,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "alpha"},
					},
				},
				"consul.usage.test.state.peerings;datacenter=dc1;partition=beta": {
					Name:  "consul.usage.test.state.peerings",
					Value: 1,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "beta"},
					},
				},
			},
		},
	}

	for name, tcase := range cases {
		t.Run(name, func(t *testing.T) {
			run(t, tcase)
		})
	}
}

func TestUsageReporter_emitMemberUsage_Enterprise(t *testing.T) {
	type testCase struct {
		modfiyStateStore func(t *testing.T, s *state.Store)
		getMembersFunc   getMembersFunc
		expectedGauges   map[string]metrics.GaugeValue
	}

	run := func(t *testing.T, tcase testCase) {
		// Only have a single interval for the test
		sink := metrics.NewInmemSink(1*time.Minute, 1*time.Minute)
		cfg := metrics.DefaultConfig("consul.usage.test")
		cfg.EnableHostname = false
		metrics.NewGlobal(cfg, sink)

		mockStateProvider := &mockStateProvider{}
		s, err := newStateStore()
		require.NoError(t, err)
		if tcase.modfiyStateStore != nil {
			tcase.modfiyStateStore(t, s)
		}
		mockStateProvider.On("State").Return(s)

		reporter, err := NewUsageMetricsReporter(
			new(Config).
				WithStateProvider(mockStateProvider).
				WithLogger(testutil.Logger(t)).
				WithDatacenter("dc1").
				WithGetMembersFunc(tcase.getMembersFunc),
		)
		require.NoError(t, err)

		reporter.runOnce()

		intervals := sink.Data()
		require.Len(t, intervals, 1)
		intv := intervals[0]

		got := retainGaugesWithPrefixes(intv.Gauges, "consul.usage.test.consul.members.", "consul.usage.test.members.")
		assertEqualGaugeMaps(t, tcase.expectedGauges, got)
	}

	cases := map[string]testCase{
		"empty-state": {
			expectedGauges: map[string]metrics.GaugeValue{
				"consul.usage.test.consul.members.servers;datacenter=dc1": {
					Name:  "consul.usage.test.consul.members.servers",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
					},
				},
				"consul.usage.test.consul.members.clients;datacenter=dc1": {
					Name:  "consul.usage.test.consul.members.clients",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
					},
				},
				"consul.usage.test.members.servers;datacenter=dc1": {
					Name:  "consul.usage.test.members.servers",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
					},
				},
				"consul.usage.test.members.clients;datacenter=dc1": {
					Name:  "consul.usage.test.members.clients",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
					},
				},
			},
			getMembersFunc: func() []serf.Member { return []serf.Member{} },
		},
		"nodes": {
			modfiyStateStore: func(t *testing.T, s *state.Store) {
				// register two partitions
				next := uint64(1)
				require.NoError(t, s.PartitionWrite(next, &pbpartition.Partition{Name: "alpha"}))
				next++
				require.NoError(t, s.PartitionWrite(next, &pbpartition.Partition{Name: "beta"}))
				next++
				require.NoError(t, s.EnsureNode(next, &structs.Node{Node: "foo", Address: "127.0.0.1"}))
				next++
				require.NoError(t, s.EnsureNode(next, &structs.Node{Node: "bar", Address: "127.0.0.2"}))
				next++
				require.NoError(t, s.EnsureNode(next, &structs.Node{Node: "baz", Address: "127.0.0.3"}))
				next++
				require.NoError(t, s.EnsureNode(next, &structs.Node{Node: "strange", Address: "127.0.0.4", Partition: "alpha"}))
				next++
				require.NoError(t, s.EnsureNode(next, &structs.Node{Node: "charmed", Address: "127.0.0.5", Partition: "beta"}))
			},
			getMembersFunc: func() []serf.Member {
				return []serf.Member{
					{
						Name:   "foo",
						Tags:   map[string]string{"role": "consul"},
						Status: serf.StatusAlive,
					},
					{
						Name:   "bar",
						Tags:   map[string]string{"role": "consul"},
						Status: serf.StatusAlive,
					},
					{
						Name:   "baz",
						Tags:   map[string]string{"role": "node"},
						Status: serf.StatusAlive,
					},
					{
						Name:   "strange",
						Tags:   map[string]string{"role": "node", "ap": "alpha"},
						Status: serf.StatusAlive,
					},
					{
						Name:   "charmed",
						Tags:   map[string]string{"role": "node", "ap": "beta"},
						Status: serf.StatusAlive,
					},
				}
			},
			expectedGauges: map[string]metrics.GaugeValue{
				"consul.usage.test.consul.members.servers;datacenter=dc1": {
					Name:  "consul.usage.test.consul.members.servers",
					Value: 2,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
					},
				},
				"consul.usage.test.consul.members.clients;datacenter=dc1": {
					Name:  "consul.usage.test.consul.members.clients",
					Value: 3,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
					},
				},
				"consul.usage.test.consul.members.clients;datacenter=dc1;partition=default;segment=": {
					Name:  "consul.usage.test.consul.members.clients",
					Value: 1,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "segment", Value: ""},
					},
				},
				"consul.usage.test.consul.members.clients;datacenter=dc1;partition=alpha;segment=": {
					Name:  "consul.usage.test.consul.members.clients",
					Value: 1,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "alpha"},
						{Name: "segment", Value: ""},
					},
				},
				"consul.usage.test.consul.members.clients;datacenter=dc1;partition=beta;segment=": {
					Name:  "consul.usage.test.consul.members.clients",
					Value: 1,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "beta"},
						{Name: "segment", Value: ""},
					},
				},
				"consul.usage.test.members.servers;datacenter=dc1": {
					Name:  "consul.usage.test.members.servers",
					Value: 2,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
					},
				},
				"consul.usage.test.members.clients;datacenter=dc1": {
					Name:  "consul.usage.test.members.clients",
					Value: 3,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
					},
				},
				"consul.usage.test.members.clients;datacenter=dc1;partition=default;segment=": {
					Name:  "consul.usage.test.members.clients",
					Value: 1,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "segment", Value: ""},
					},
				},
				"consul.usage.test.members.clients;datacenter=dc1;partition=alpha;segment=": {
					Name:  "consul.usage.test.members.clients",
					Value: 1,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "alpha"},
						{Name: "segment", Value: ""},
					},
				},
				"consul.usage.test.members.clients;datacenter=dc1;partition=beta;segment=": {
					Name:  "consul.usage.test.members.clients",
					Value: 1,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "beta"},
						{Name: "segment", Value: ""},
					},
				},
			},
		},
	}

	for name, tcase := range cases {
		t.Run(name, func(t *testing.T) {
			run(t, tcase)
		})
	}
}

func TestUsageReporter_emitServiceUsage_Enterprise(t *testing.T) {
	type testCase struct {
		modfiyStateStore func(t *testing.T, s *state.Store)
		expectedGauges   map[string]metrics.GaugeValue
	}

	run := func(t *testing.T, tcase testCase) {
		// Only have a single interval for the test
		sink := metrics.NewInmemSink(1*time.Minute, 1*time.Minute)
		cfg := metrics.DefaultConfig("consul.usage.test")
		cfg.EnableHostname = false
		metrics.NewGlobal(cfg, sink)

		mockStateProvider := &mockStateProvider{}
		s, err := newStateStore()
		require.NoError(t, err)
		if tcase.modfiyStateStore != nil {
			tcase.modfiyStateStore(t, s)
		}
		mockStateProvider.On("State").Return(s)

		reporter, err := NewUsageMetricsReporter(
			new(Config).
				WithStateProvider(mockStateProvider).
				WithLogger(testutil.Logger(t)).
				WithDatacenter("dc1").
				WithGetMembersFunc(noopGetMembers),
		)
		require.NoError(t, err)

		reporter.runOnce()

		intervals := sink.Data()
		require.Len(t, intervals, 1)
		intv := intervals[0]

		got := retainGaugesWithPrefixes(intv.Gauges,
			"consul.usage.test.consul.state.services;",
			"consul.usage.test.consul.state.service_instances;",
			"consul.usage.test.state.services;",
			"consul.usage.test.state.service_instances;")
		assertEqualGaugeMaps(t, tcase.expectedGauges, got)
	}

	cases := map[string]testCase{
		"empty-state": {
			expectedGauges: map[string]metrics.GaugeValue{
				"consul.usage.test.consul.state.services;datacenter=dc1;partition=default;namespace=default": {
					Name:  "consul.usage.test.consul.state.services",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
					},
				},
				"consul.usage.test.consul.state.service_instances;datacenter=dc1;partition=default;namespace=default": {
					Name:  "consul.usage.test.consul.state.service_instances",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
					},
				},
				"consul.usage.test.state.services;datacenter=dc1;partition=default;namespace=default": {
					Name:  "consul.usage.test.state.services",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
					},
				},
				"consul.usage.test.state.service_instances;datacenter=dc1;partition=default;namespace=default": {
					Name:  "consul.usage.test.state.service_instances",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
					},
				},
			},
		},
		"nodes-and-services-namespaces": {
			modfiyStateStore: func(t *testing.T, s *state.Store) {
				next := uint64(1)
				require.NoError(t, s.PartitionWrite(next, &pbpartition.Partition{Name: "alpha"}))
				next++
				require.NoError(t, s.EnsureNode(next, &structs.Node{Node: "bar", Address: "127.0.0.2"}))
				next++
				require.NoError(t, s.EnsureNode(next, &structs.Node{Node: "baz", Address: "127.0.0.3"}))
				next++
				require.NoError(t, s.EnsureNode(next, &structs.Node{Node: "bar", Partition: "alpha", Address: "127.0.1.2"}))
				next++
				require.NoError(t, s.EnsureNode(next, &structs.Node{Node: "baz", Partition: "alpha", Address: "127.0.1.3"}))
				next++

				// Register two namespaces in the default partition and two in the alpha
				require.NoError(t, s.NamespaceWrite(next, &pbnamespace.Namespace{Name: "foo"}, true))
				next++
				require.NoError(t, s.NamespaceWrite(next, &pbnamespace.Namespace{Name: "bar"}, true))
				next++
				require.NoError(t, s.NamespaceWrite(next, &pbnamespace.Namespace{Name: "goo", Partition: "alpha"}, true))
				next++
				require.NoError(t, s.NamespaceWrite(next, &pbnamespace.Namespace{Name: "car", Partition: "alpha"}, true))
				next++

				// *** default partition
				// Typical services and some consul services spread across two nodes
				require.NoError(t, s.EnsureService(
					next,
					"bar",
					&structs.NodeService{
						ID:             "db1",
						Service:        "db",
						Tags:           nil,
						Address:        "",
						Port:           5000,
						EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
					},
				))
				next++
				require.NoError(t, s.EnsureService(
					next,
					"baz",
					&structs.NodeService{
						ID:             "db2",
						Service:        "db",
						Tags:           nil,
						Address:        "",
						Port:           5000,
						EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
					},
				))
				next++
				require.NoError(t, s.EnsureService(
					next,
					"baz",
					&structs.NodeService{
						ID:             "web",
						Service:        "web",
						Tags:           nil,
						Address:        "",
						Port:           5000,
						EnterpriseMeta: acl.EnterpriseMeta{Namespace: "bar"},
					},
				))

				// *** alpha partition
				require.NoError(t, s.EnsureService(
					next,
					"bar",
					&structs.NodeService{
						ID:             "db1",
						Service:        "db",
						Tags:           nil,
						Address:        "",
						Port:           5000,
						EnterpriseMeta: acl.EnterpriseMeta{Namespace: "goo", Partition: "alpha"},
					},
				))
				next++
				require.NoError(t, s.EnsureService(
					next,
					"baz",
					&structs.NodeService{
						ID:             "db2",
						Service:        "db",
						Tags:           nil,
						Address:        "",
						Port:           5000,
						EnterpriseMeta: acl.EnterpriseMeta{Namespace: "goo", Partition: "alpha"},
					},
				))
				next++
				require.NoError(t, s.EnsureService(
					next,
					"baz",
					&structs.NodeService{
						ID:             "web",
						Service:        "web",
						Tags:           nil,
						Address:        "",
						Port:           5000,
						EnterpriseMeta: acl.EnterpriseMeta{Namespace: "car", Partition: "alpha"},
					},
				))
			},
			// consul.usage.test.consul.state.service_instances;datacenter=dc1;partition=default;namespace=bar
			// consul.usage.test.consul.state.service_instances;datacenter=dc1;partition=default;namespace=default
			// consul.usage.test.consul.state.service_instances;datacenter=dc1;partition=default;namespace=foo
			expectedGauges: map[string]metrics.GaugeValue{
				"consul.usage.test.consul.state.services;datacenter=dc1;partition=default;namespace=default": {
					Name:  "consul.usage.test.consul.state.services",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
					},
				},
				"consul.usage.test.consul.state.service_instances;datacenter=dc1;partition=default;namespace=default": {
					Name:  "consul.usage.test.consul.state.service_instances",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
					},
				},
				"consul.usage.test.consul.state.services;datacenter=dc1;partition=default;namespace=foo": {
					Name:  "consul.usage.test.consul.state.services",
					Value: 1,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "foo"},
					},
				},
				"consul.usage.test.consul.state.service_instances;datacenter=dc1;partition=default;namespace=foo": {
					Name:  "consul.usage.test.consul.state.service_instances",
					Value: 2,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "foo"},
					},
				},
				"consul.usage.test.consul.state.services;datacenter=dc1;partition=default;namespace=bar": {
					Name:  "consul.usage.test.consul.state.services",
					Value: 1,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "bar"},
					},
				},
				"consul.usage.test.consul.state.service_instances;datacenter=dc1;partition=default;namespace=bar": {
					Name:  "consul.usage.test.consul.state.service_instances",
					Value: 1,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "bar"},
					},
				},
				"consul.usage.test.consul.state.services;datacenter=dc1;partition=alpha;namespace=default": {
					Name:  "consul.usage.test.consul.state.services",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "alpha"},
						{Name: "namespace", Value: "default"},
					},
				},
				"consul.usage.test.consul.state.services;datacenter=dc1;partition=alpha;namespace=goo": {
					Name:  "consul.usage.test.consul.state.services",
					Value: 1,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "alpha"},
						{Name: "namespace", Value: "goo"},
					},
				},
				"consul.usage.test.consul.state.service_instances;datacenter=dc1;partition=alpha;namespace=default": {
					Name:  "consul.usage.test.consul.state.service_instances",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "alpha"},
						{Name: "namespace", Value: "default"},
					},
				},
				"consul.usage.test.consul.state.service_instances;datacenter=dc1;partition=alpha;namespace=goo": {
					Name:  "consul.usage.test.consul.state.service_instances",
					Value: 2,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "alpha"},
						{Name: "namespace", Value: "goo"},
					},
				},
				"consul.usage.test.consul.state.services;datacenter=dc1;partition=alpha;namespace=car": {
					Name:  "consul.usage.test.consul.state.services",
					Value: 1,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "alpha"},
						{Name: "namespace", Value: "car"},
					},
				},
				"consul.usage.test.consul.state.service_instances;datacenter=dc1;partition=alpha;namespace=car": {
					Name:  "consul.usage.test.consul.state.service_instances",
					Value: 1,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "alpha"},
						{Name: "namespace", Value: "car"},
					},
				},
				"consul.usage.test.state.services;datacenter=dc1;partition=default;namespace=default": {
					Name:  "consul.usage.test.state.services",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
					},
				},
				"consul.usage.test.state.service_instances;datacenter=dc1;partition=default;namespace=default": {
					Name:  "consul.usage.test.state.service_instances",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
					},
				},
				"consul.usage.test.state.services;datacenter=dc1;partition=default;namespace=foo": {
					Name:  "consul.usage.test.state.services",
					Value: 1,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "foo"},
					},
				},
				"consul.usage.test.state.service_instances;datacenter=dc1;partition=default;namespace=foo": {
					Name:  "consul.usage.test.state.service_instances",
					Value: 2,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "foo"},
					},
				},
				"consul.usage.test.state.services;datacenter=dc1;partition=default;namespace=bar": {
					Name:  "consul.usage.test.state.services",
					Value: 1,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "bar"},
					},
				},
				"consul.usage.test.state.service_instances;datacenter=dc1;partition=default;namespace=bar": {
					Name:  "consul.usage.test.state.service_instances",
					Value: 1,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "bar"},
					},
				},
				"consul.usage.test.state.services;datacenter=dc1;partition=alpha;namespace=default": {
					Name:  "consul.usage.test.state.services",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "alpha"},
						{Name: "namespace", Value: "default"},
					},
				},
				"consul.usage.test.state.services;datacenter=dc1;partition=alpha;namespace=goo": {
					Name:  "consul.usage.test.state.services",
					Value: 1,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "alpha"},
						{Name: "namespace", Value: "goo"},
					},
				},
				"consul.usage.test.state.service_instances;datacenter=dc1;partition=alpha;namespace=default": {
					Name:  "consul.usage.test.state.service_instances",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "alpha"},
						{Name: "namespace", Value: "default"},
					},
				},
				"consul.usage.test.state.service_instances;datacenter=dc1;partition=alpha;namespace=goo": {
					Name:  "consul.usage.test.state.service_instances",
					Value: 2,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "alpha"},
						{Name: "namespace", Value: "goo"},
					},
				},
				"consul.usage.test.state.services;datacenter=dc1;partition=alpha;namespace=car": {
					Name:  "consul.usage.test.state.services",
					Value: 1,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "alpha"},
						{Name: "namespace", Value: "car"},
					},
				},
				"consul.usage.test.state.service_instances;datacenter=dc1;partition=alpha;namespace=car": {
					Name:  "consul.usage.test.state.service_instances",
					Value: 1,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "alpha"},
						{Name: "namespace", Value: "car"},
					},
				},
			},
		},
	}

	for name, tcase := range cases {
		t.Run(name, func(t *testing.T) {
			run(t, tcase)
		})
	}
}

func TestUsageReporter_emitKVUsage_Enterprise(t *testing.T) {
	// TODO(partitions): after KV is partitioned, update this test to cover it.
	type testCase struct {
		modfiyStateStore func(t *testing.T, s *state.Store)
		expectedGauges   map[string]metrics.GaugeValue
	}

	run := func(t *testing.T, tcase testCase) {
		// Only have a single interval for the test
		sink := metrics.NewInmemSink(1*time.Minute, 1*time.Minute)
		cfg := metrics.DefaultConfig("consul.usage.test")
		cfg.EnableHostname = false
		metrics.NewGlobal(cfg, sink)

		mockStateProvider := &mockStateProvider{}
		s, err := newStateStore()
		require.NoError(t, err)
		if tcase.modfiyStateStore != nil {
			tcase.modfiyStateStore(t, s)
		}
		mockStateProvider.On("State").Return(s)

		reporter, err := NewUsageMetricsReporter(
			new(Config).
				WithStateProvider(mockStateProvider).
				WithLogger(testutil.Logger(t)).
				WithDatacenter("dc1").
				WithGetMembersFunc(noopGetMembers),
		)
		require.NoError(t, err)

		reporter.runOnce()

		intervals := sink.Data()
		require.Len(t, intervals, 1)
		intv := intervals[0]

		got := retainGaugesWithPrefixes(intv.Gauges, "consul.usage.test.consul.state.kv_entries;", "consul.usage.test.state.kv_entries;")
		assertEqualGaugeMaps(t, tcase.expectedGauges, got)
	}

	cases := map[string]testCase{
		"empty-state": {
			expectedGauges: map[string]metrics.GaugeValue{
				"consul.usage.test.consul.state.kv_entries;datacenter=dc1;partition=default;namespace=default": {
					Name:  "consul.usage.test.consul.state.kv_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
					},
				},
				"consul.usage.test.state.kv_entries;datacenter=dc1;partition=default;namespace=default": {
					Name:  "consul.usage.test.state.kv_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
					},
				},
			},
		},
		"kv-namespaces": {
			modfiyStateStore: func(t *testing.T, s *state.Store) {
				// Register two namespaces
				require.NoError(t, s.NamespaceWrite(3, &pbnamespace.Namespace{Name: "foo"}, true))
				require.NoError(t, s.NamespaceWrite(4, &pbnamespace.Namespace{Name: "bar"}, true))

				require.NoError(t, s.KVSSet(5, &structs.DirEntry{
					Key:            "a",
					Value:          []byte{},
					EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
				}))
				require.NoError(t, s.KVSSet(6, &structs.DirEntry{
					Key:            "b",
					Value:          []byte{},
					EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
				}))
				require.NoError(t, s.KVSSet(7, &structs.DirEntry{
					Key:            "c",
					Value:          []byte{},
					EnterpriseMeta: acl.EnterpriseMeta{},
				}))
			},
			expectedGauges: map[string]metrics.GaugeValue{
				"consul.usage.test.consul.state.kv_entries;datacenter=dc1;partition=default;namespace=default": {
					Name:  "consul.usage.test.consul.state.kv_entries",
					Value: 1,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
					},
				},
				"consul.usage.test.consul.state.kv_entries;datacenter=dc1;partition=default;namespace=foo": {
					Name:  "consul.usage.test.consul.state.kv_entries",
					Value: 2,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "foo"},
					},
				},
				"consul.usage.test.consul.state.kv_entries;datacenter=dc1;partition=default;namespace=bar": {
					Name:  "consul.usage.test.consul.state.kv_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "bar"},
					},
				},
				"consul.usage.test.state.kv_entries;datacenter=dc1;partition=default;namespace=default": {
					Name:  "consul.usage.test.state.kv_entries",
					Value: 1,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
					},
				},
				"consul.usage.test.state.kv_entries;datacenter=dc1;partition=default;namespace=foo": {
					Name:  "consul.usage.test.state.kv_entries",
					Value: 2,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "foo"},
					},
				},
				"consul.usage.test.state.kv_entries;datacenter=dc1;partition=default;namespace=bar": {
					Name:  "consul.usage.test.state.kv_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "bar"},
					},
				},
			},
		},
	}

	for name, tcase := range cases {
		t.Run(name, func(t *testing.T) {
			run(t, tcase)
		})
	}
}

func TestUsageReporter_emitConnectUsage_Enterprise(t *testing.T) {
	type testCase struct {
		modfiyStateStore func(t *testing.T, s *state.Store)
		expectedGauges   map[string]metrics.GaugeValue
	}

	run := func(t *testing.T, tcase testCase) {
		// Only have a single interval for the test
		sink := metrics.NewInmemSink(1*time.Minute, 1*time.Minute)
		cfg := metrics.DefaultConfig("consul.usage.test")
		cfg.EnableHostname = false
		metrics.NewGlobal(cfg, sink)

		mockStateProvider := &mockStateProvider{}
		s, err := newStateStore()
		require.NoError(t, err)
		if tcase.modfiyStateStore != nil {
			tcase.modfiyStateStore(t, s)
		}
		mockStateProvider.On("State").Return(s)

		reporter, err := NewUsageMetricsReporter(
			new(Config).
				WithStateProvider(mockStateProvider).
				WithLogger(testutil.Logger(t)).
				WithDatacenter("dc1").
				WithGetMembersFunc(noopGetMembers),
		)
		require.NoError(t, err)

		reporter.runOnce()

		intervals := sink.Data()
		require.Len(t, intervals, 1)
		intv := intervals[0]

		got := retainGaugesWithPrefixes(intv.Gauges, "consul.usage.test.consul.state.connect_instances;", "consul.usage.test.state.connect_instances;")
		assertEqualGaugeMaps(t, tcase.expectedGauges, got)
	}

	zeroFillGauges := func(t *testing.T, partitionNamespace map[string][]string, gauges map[string]metrics.GaugeValue) map[string]metrics.GaugeValue {
		if gauges == nil {
			gauges = make(map[string]metrics.GaugeValue)
		}

		visitTenants(partitionNamespace, func(partition, namespace string) {
			for _, kind := range []string{
				string(structs.ServiceKindAPIGateway),
				string(structs.ServiceKindConnectProxy),
				string(structs.ServiceKindIngressGateway),
				string(structs.ServiceKindMeshGateway),
				string(structs.ServiceKindTerminatingGateway),
				"connect-native",
			} {
				for _, gaugeName := range []string{"consul.usage.test.consul.state.connect_instances", "consul.usage.test.state.connect_instances"} {
					gaugeKey := gaugeName + ";datacenter=dc1;partition=" + partition + ";namespace=" + namespace
					gaugeKeyWithKindLabel := fmt.Sprintf("%s;kind=%s", gaugeKey, kind)
					if _, ok := gauges[gaugeKeyWithKindLabel]; !ok {
						gauges[gaugeKeyWithKindLabel] = metrics.GaugeValue{
							Name:  gaugeName,
							Value: 0,
							Labels: []metrics.Label{
								{Name: "datacenter", Value: "dc1"},
								{Name: "partition", Value: partition},
								{Name: "namespace", Value: namespace},
								{Name: "kind", Value: kind},
							},
						}
					}
				}
			}
		})

		return gauges
	}

	cases := map[string]testCase{
		"empty-state": {
			expectedGauges: zeroFillGauges(t, nil, nil),
		},
		"connect-usage-partition-namespaces": {
			modfiyStateStore: func(t *testing.T, s *state.Store) {
				require.NoError(t, s.PartitionWrite(4, &pbpartition.Partition{Name: "connect-alpha"}))
				require.NoError(t, s.NamespaceWrite(5, &pbnamespace.Namespace{Name: "default", Partition: "connect-alpha"}, true))
				require.NoError(t, s.EnsureNode(6, &structs.Node{Node: "bar", Address: "127.0.0.2"}))
				require.NoError(t, s.EnsureService(7, "bar", structs.TestNodeServiceProxyInPartition(t, "")))
				require.NoError(t, s.EnsureNode(6, &structs.Node{Node: "bar", Address: "127.0.0.2", Partition: "connect-alpha"}))
				require.NoError(t, s.EnsureService(7, "bar", structs.TestNodeServiceProxyInPartition(t, "connect-alpha")))
				require.NoError(t, s.EnsureRegistration(8, structs.TestRegisterIngressGateway(t)))
			},
			expectedGauges: zeroFillGauges(t, map[string][]string{
				"default":       {"default"},
				"connect-alpha": {"default"},
			}, map[string]metrics.GaugeValue{
				"consul.usage.test.consul.state.connect_instances;datacenter=dc1;partition=default;namespace=default;kind=connect-proxy": {
					Name:  "consul.usage.test.consul.state.connect_instances",
					Value: 1,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "connect-proxy"},
					},
				},
				"consul.usage.test.consul.state.connect_instances;datacenter=dc1;partition=default;namespace=default;kind=ingress-gateway": {
					Name:  "consul.usage.test.consul.state.connect_instances",
					Value: 1,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "ingress-gateway"},
					},
				},
				"consul.usage.test.consul.state.connect_instances;datacenter=dc1;partition=connect-alpha;namespace=default;kind=connect-proxy": {
					Name:  "consul.usage.test.consul.state.connect_instances",
					Value: 1,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "connect-alpha"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "connect-proxy"},
					},
				},
				"consul.usage.test.state.connect_instances;datacenter=dc1;partition=default;namespace=default;kind=connect-proxy": {
					Name:  "consul.usage.test.state.connect_instances",
					Value: 1,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "connect-proxy"},
					},
				},
				"consul.usage.test.state.connect_instances;datacenter=dc1;partition=default;namespace=default;kind=ingress-gateway": {
					Name:  "consul.usage.test.state.connect_instances",
					Value: 1,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "ingress-gateway"},
					},
				},
				"consul.usage.test.state.connect_instances;datacenter=dc1;partition=connect-alpha;namespace=default;kind=connect-proxy": {
					Name:  "consul.usage.test.state.connect_instances",
					Value: 1,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "connect-alpha"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "connect-proxy"},
					},
				},
			}),
		},
	}

	for name, tcase := range cases {
		t.Run(name, func(t *testing.T) {
			run(t, tcase)
		})
	}
}

func TestUsageReporter_emitConfigEntryUsage_Enterprise(t *testing.T) {
	type testCase struct {
		modfiyStateStore func(t *testing.T, s *state.Store)
		expectedGauges   map[string]metrics.GaugeValue
	}

	run := func(t *testing.T, tcase testCase) {
		// Only have a single interval for the test
		sink := metrics.NewInmemSink(1*time.Minute, 1*time.Minute)
		cfg := metrics.DefaultConfig("consul.usage.test")
		cfg.EnableHostname = false
		metrics.NewGlobal(cfg, sink)

		mockStateProvider := &mockStateProvider{}
		s, err := newStateStore()
		require.NoError(t, err)
		if tcase.modfiyStateStore != nil {
			tcase.modfiyStateStore(t, s)
		}
		mockStateProvider.On("State").Return(s)

		reporter, err := NewUsageMetricsReporter(
			new(Config).
				WithStateProvider(mockStateProvider).
				WithLogger(testutil.Logger(t)).
				WithDatacenter("dc1").
				WithGetMembersFunc(noopGetMembers),
		)
		require.NoError(t, err)

		reporter.runOnce()

		intervals := sink.Data()
		require.Len(t, intervals, 1)
		intv := intervals[0]

		got := retainGaugesWithPrefixes(intv.Gauges, "consul.usage.test.consul.state.config_entries;", "consul.usage.test.state.config_entries;")
		assertEqualGaugeMaps(t, tcase.expectedGauges, got)
	}

	zeroFillGauges := func(t *testing.T, partitionNamespace map[string][]string, gauges map[string]metrics.GaugeValue) map[string]metrics.GaugeValue {
		if gauges == nil {
			gauges = make(map[string]metrics.GaugeValue)
		}

		visitTenants(partitionNamespace, func(partition, namespace string) {
			for _, gaugeName := range []string{"consul.usage.test.consul.state.config_entries", "consul.usage.test.state.config_entries"} {
				for _, kind := range structs.AllConfigEntryKinds {
					gaugeKey := gaugeName + ";datacenter=dc1;partition=" + partition + ";namespace=" + namespace
					gaugeKeyWithKindLabel := fmt.Sprintf("%s;kind=%s", gaugeKey, kind)
					if _, ok := gauges[gaugeKeyWithKindLabel]; !ok {
						gauges[gaugeKeyWithKindLabel] = metrics.GaugeValue{
							Name:  gaugeName,
							Value: 0,
							Labels: []metrics.Label{
								{Name: "datacenter", Value: "dc1"},
								{Name: "partition", Value: partition},
								{Name: "namespace", Value: namespace},
								{Name: "kind", Value: kind},
							},
						}
					}
				}
			}
		})
		return gauges
	}

	cases := map[string]testCase{
		"empty-state": {
			expectedGauges: zeroFillGauges(t, nil, nil),
		},
		"config-entry-partition-namespaces": {
			modfiyStateStore: func(t *testing.T, s *state.Store) {
				require.NoError(t, s.PartitionWrite(4, &pbpartition.Partition{Name: "config-alpha"}))
				require.NoError(t, s.NamespaceWrite(5, &pbnamespace.Namespace{Name: "default", Partition: "config-alpha"}, true))
				require.NoError(t, s.EnsureNode(6, &structs.Node{Node: "bar", Address: "127.0.0.2"}))
				require.NoError(t, s.EnsureService(7, "bar", structs.TestNodeServiceProxyInPartition(t, "")))
				require.NoError(t, s.EnsureNode(6, &structs.Node{Node: "bar", Address: "127.0.0.2", Partition: "config-alpha"}))
				require.NoError(t, s.EnsureService(7, "bar", structs.TestNodeServiceProxyInPartition(t, "config-alpha")))
				require.NoError(t, s.EnsureRegistration(8, structs.TestRegisterIngressGateway(t)))
				require.NoError(t, s.EnsureConfigEntry(9, &structs.IngressGatewayConfigEntry{
					Kind: structs.IngressGateway,
					Name: "boo",
				}))
				require.NoError(t, s.EnsureConfigEntry(10, &structs.IngressGatewayConfigEntry{
					Kind: structs.IngressGateway,
					Name: "booo",
				}))
				require.NoError(t, s.EnsureConfigEntry(11, &structs.IngressGatewayConfigEntry{
					Kind: structs.IngressGateway,
					Name: "boooo",
				}))
				require.NoError(t, s.EnsureConfigEntry(12, &structs.IngressGatewayConfigEntry{
					Kind:           structs.IngressGateway,
					Name:           "boo",
					EnterpriseMeta: acl.NewEnterpriseMetaWithPartition("config-alpha", "default"),
				}))
				require.NoError(t, s.EnsureConfigEntry(13, &structs.IngressGatewayConfigEntry{
					Kind:           structs.IngressGateway,
					Name:           "booo",
					EnterpriseMeta: acl.NewEnterpriseMetaWithPartition("config-alpha", "default"),
				}))
				require.NoError(t, s.EnsureConfigEntry(14, &structs.IngressGatewayConfigEntry{
					Kind:           structs.IngressGateway,
					Name:           "boooo",
					EnterpriseMeta: acl.NewEnterpriseMetaWithPartition("config-alpha", "default"),
				}))
				require.NoError(t, s.EnsureConfigEntry(14, &structs.IngressGatewayConfigEntry{
					Kind:           structs.IngressGateway,
					Name:           "booooo",
					EnterpriseMeta: acl.NewEnterpriseMetaWithPartition("config-alpha", "default"),
				}))
			},
			expectedGauges: zeroFillGauges(t, map[string][]string{
				"default":      {"default"},
				"config-alpha": {"default"},
			}, map[string]metrics.GaugeValue{
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=ingress-gateway": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 3,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "ingress-gateway"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=config-alpha;namespace=default;kind=ingress-gateway": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 4,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "config-alpha"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "ingress-gateway"},
					},
				},
				"consul.usage.test.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=ingress-gateway": {
					Name:  "consul.usage.test.state.config_entries",
					Value: 3,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "ingress-gateway"},
					},
				},
				"consul.usage.test.state.config_entries;datacenter=dc1;partition=config-alpha;namespace=default;kind=ingress-gateway": {
					Name:  "consul.usage.test.state.config_entries",
					Value: 4,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "config-alpha"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "ingress-gateway"},
					},
				},
			}),
		},
	}

	for name, tcase := range cases {
		t.Run(name, func(t *testing.T) {
			run(t, tcase)
		})
	}
}

func visitTenants(partitionNamespace map[string][]string, visitFn func(partition, namespace string)) {
	partitionNamespace = fillDefaultTenants(partitionNamespace)
	for partition, namespaces := range partitionNamespace {
		for _, namespace := range namespaces {
			visitFn(partition, namespace)
		}
	}
}

func fillDefaultTenants(partitionNamespace map[string][]string) map[string][]string {
	if partitionNamespace == nil {
		partitionNamespace = make(map[string][]string)
	}

	if _, ok := partitionNamespace["default"]; !ok {
		partitionNamespace["default"] = []string{"default"}
	}
	for partition, namespaces := range partitionNamespace {
		hasDefault := false
		for _, namespace := range namespaces {
			if namespace == "default" {
				hasDefault = true
				break
			}
		}
		if !hasDefault {
			partitionNamespace[partition] = append(partitionNamespace[partition], "default")
		}
	}
	return partitionNamespace
}

func retainGaugesWithPrefixes(gauges map[string]metrics.GaugeValue, prefixes ...string) map[string]metrics.GaugeValue {
	filtered := make(map[string]metrics.GaugeValue)
	for name, gv := range gauges {
		if hasAnyPrefix(name, prefixes) {
			filtered[name] = gv
		}
	}
	return filtered
}

func hasAnyPrefix(s string, prefixes []string) bool {
	for _, prefix := range prefixes {
		if strings.HasPrefix(s, prefix) {
			return true
		}
	}
	return false
}

func noopGetMembers() []serf.Member {
	return nil
}
