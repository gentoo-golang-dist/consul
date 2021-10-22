//go:build consulent
// +build consulent

package usagemetrics

import (
	"fmt"
	"testing"
	"time"

	"github.com/armon/go-metrics"
	"github.com/hashicorp/serf/serf"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/agent/consul/state"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/pbnamespace"
	"github.com/hashicorp/consul/proto/pbpartition"
	"github.com/hashicorp/consul/sdk/testutil"
)

// TODO(partitions): add tests for multiple partitions here
// TODO(partitions): check with consul-cloud team about how this impacts billing

func newStateStore() (*state.Store, error) {
	s := state.NewStateStore(nil)

	// TODO(partitions): restore this after the name isn't emptystring

	// Register the default partition, since this happens in the leader
	// establisment goroutine of the server.
	if err := s.PartitionWrite(0, &pbpartition.AdminPartition{Name: pbpartition.DefaultName}); err != nil {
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
	// TODO(partitions): create 2 partitions
	type testCase struct {
		modfiyStateStore func(t *testing.T, s *state.Store)
		getMembersFunc   getMembersFunc
		expectedGauges   map[string]metrics.GaugeValue
	}
	cases := map[string]testCase{
		"empty-state": {
			expectedGauges: map[string]metrics.GaugeValue{
				// --- node ---
				"consul.usage.test.consul.state.nodes;datacenter=dc1;partition=default": {
					Name:  "consul.usage.test.consul.state.nodes",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
					},
				},
				// --- member ---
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
				// --- service ---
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
				// --- service mesh ---
				"consul.usage.test.consul.state.connect_instances;datacenter=dc1;partition=default;namespace=default;kind=connect-proxy": {
					Name:  "consul.usage.test.consul.state.connect_instances",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "connect-proxy"},
					},
				},
				"consul.usage.test.consul.state.connect_instances;datacenter=dc1;partition=default;namespace=default;kind=terminating-gateway": {
					Name:  "consul.usage.test.consul.state.connect_instances",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "terminating-gateway"},
					},
				},
				"consul.usage.test.consul.state.connect_instances;datacenter=dc1;partition=default;namespace=default;kind=ingress-gateway": {
					Name:  "consul.usage.test.consul.state.connect_instances",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "ingress-gateway"},
					},
				},
				"consul.usage.test.consul.state.connect_instances;datacenter=dc1;partition=default;namespace=default;kind=mesh-gateway": {
					Name:  "consul.usage.test.consul.state.connect_instances",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "mesh-gateway"},
					},
				},
				"consul.usage.test.consul.state.connect_instances;datacenter=dc1;partition=default;namespace=default;kind=connect-native": {
					Name:  "consul.usage.test.consul.state.connect_instances",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "connect-native"},
					},
				},
				// --- kv ---
				"consul.usage.test.consul.state.kv_entries;datacenter=dc1;namespace=default": {
					Name:  "consul.usage.test.consul.state.kv_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "namespace", Value: "default"},
					},
				},
				// --- config entries ---
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=service-intentions": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "service-intentions"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=service-resolver": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "service-resolver"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=service-router": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "service-router"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=service-defaults": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "service-defaults"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=ingress-gateway": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "ingress-gateway"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=service-splitter": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "service-splitter"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=mesh": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "mesh"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=proxy-defaults": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "proxy-defaults"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=terminating-gateway": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "terminating-gateway"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=partition-exports": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "partition-exports"},
					},
				},
			},
			getMembersFunc: func() []serf.Member { return []serf.Member{} },
		},
		"nodes": {
			modfiyStateStore: func(t *testing.T, s *state.Store) {
				// register two partitions
				next := uint64(1)
				require.NoError(t, s.PartitionWrite(next, &pbpartition.AdminPartition{Name: "alpha"}))
				next++
				require.NoError(t, s.PartitionWrite(next, &pbpartition.AdminPartition{Name: "beta"}))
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
					// TODO(partitions): activate this when it's possible
					// {
					// 	Name:   "strange",
					// 	Tags:   map[string]string{"role": "node", "partition":"alpha"},
					// 	Status: serf.StatusAlive,
					// },
					// {
					// 	Name:   "charmed",
					// 	Tags:   map[string]string{"role": "node", "partition":"beta"},
					// 	Status: serf.StatusAlive,
					// },
				}
			},
			expectedGauges: map[string]metrics.GaugeValue{
				// --- node ---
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
				// --- member ---
				"consul.usage.test.consul.members.servers;datacenter=dc1": {
					Name:  "consul.usage.test.consul.members.servers",
					Value: 2,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
					},
				},
				"consul.usage.test.consul.members.clients;datacenter=dc1": {
					Name:  "consul.usage.test.consul.members.clients",
					Value: 1,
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
				// --- service ---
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
				// --- kv ---
				"consul.usage.test.consul.state.kv_entries;datacenter=dc1;namespace=default": {
					Name:  "consul.usage.test.consul.state.kv_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "namespace", Value: "default"},
					},
				},
				// --- service mesh ---
				"consul.usage.test.consul.state.connect_instances;datacenter=dc1;partition=default;namespace=default;kind=connect-proxy": {
					Name:  "consul.usage.test.consul.state.connect_instances",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "connect-proxy"},
					},
				},
				"consul.usage.test.consul.state.connect_instances;datacenter=dc1;partition=default;namespace=default;kind=terminating-gateway": {
					Name:  "consul.usage.test.consul.state.connect_instances",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "terminating-gateway"},
					},
				},
				"consul.usage.test.consul.state.connect_instances;datacenter=dc1;partition=default;namespace=default;kind=ingress-gateway": {
					Name:  "consul.usage.test.consul.state.connect_instances",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "ingress-gateway"},
					},
				},
				"consul.usage.test.consul.state.connect_instances;datacenter=dc1;partition=default;namespace=default;kind=mesh-gateway": {
					Name:  "consul.usage.test.consul.state.connect_instances",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "mesh-gateway"},
					},
				},
				"consul.usage.test.consul.state.connect_instances;datacenter=dc1;partition=default;namespace=default;kind=connect-native": {
					Name:  "consul.usage.test.consul.state.connect_instances",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "connect-native"},
					},
				},
				// --- config entries ---
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=service-intentions": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "service-intentions"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=service-resolver": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "service-resolver"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=service-router": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "service-router"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=service-defaults": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "service-defaults"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=ingress-gateway": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "ingress-gateway"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=service-splitter": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "service-splitter"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=mesh": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "mesh"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=proxy-defaults": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "proxy-defaults"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=terminating-gateway": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "terminating-gateway"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=partition-exports": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "partition-exports"},
					},
				},
			},
		},
	}

	for name, tcase := range cases {
		t.Run(name, func(t *testing.T) {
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

			assertEqualGaugeMaps(t, tcase.expectedGauges, intv.Gauges)
		})
	}
}

func TestUsageReporter_emitServiceUsage_Enterprise(t *testing.T) {
	// TODO(partitions): create 2 partitions and two namespaces in each
	type testCase struct {
		modfiyStateStore func(t *testing.T, s *state.Store)
		expectedGauges   map[string]metrics.GaugeValue
		getMembersFunc   getMembersFunc
	}
	cases := map[string]testCase{
		"empty-state": {
			getMembersFunc: func() []serf.Member { return []serf.Member{} },
			expectedGauges: map[string]metrics.GaugeValue{
				// --- node ---
				"consul.usage.test.consul.state.nodes;datacenter=dc1;partition=default": {
					Name:  "consul.usage.test.consul.state.nodes",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
					},
				},
				// --- member ---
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
				// --- service ---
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
				// --- kv ---
				"consul.usage.test.consul.state.kv_entries;datacenter=dc1;namespace=default": {
					Name:  "consul.usage.test.consul.state.kv_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "namespace", Value: "default"},
					},
				},
				// --- service mesh ---
				"consul.usage.test.consul.state.connect_instances;datacenter=dc1;partition=default;namespace=default;kind=connect-proxy": {
					Name:  "consul.usage.test.consul.state.connect_instances",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "connect-proxy"},
					},
				},
				"consul.usage.test.consul.state.connect_instances;datacenter=dc1;partition=default;namespace=default;kind=terminating-gateway": {
					Name:  "consul.usage.test.consul.state.connect_instances",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "terminating-gateway"},
					},
				},
				"consul.usage.test.consul.state.connect_instances;datacenter=dc1;partition=default;namespace=default;kind=ingress-gateway": {
					Name:  "consul.usage.test.consul.state.connect_instances",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "ingress-gateway"},
					},
				},
				"consul.usage.test.consul.state.connect_instances;datacenter=dc1;partition=default;namespace=default;kind=mesh-gateway": {
					Name:  "consul.usage.test.consul.state.connect_instances",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "mesh-gateway"},
					},
				},
				"consul.usage.test.consul.state.connect_instances;datacenter=dc1;partition=default;namespace=default;kind=connect-native": {
					Name:  "consul.usage.test.consul.state.connect_instances",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "connect-native"},
					},
				},
				// --- config entries ---
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=service-intentions": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "service-intentions"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=service-resolver": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "service-resolver"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=service-router": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "service-router"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=service-defaults": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "service-defaults"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=ingress-gateway": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "ingress-gateway"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=service-splitter": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "service-splitter"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=mesh": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "mesh"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=proxy-defaults": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "proxy-defaults"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=terminating-gateway": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "terminating-gateway"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=partition-exports": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "partition-exports"},
					},
				},
			},
		},
		"nodes-and-services-namespaces": {
			modfiyStateStore: func(t *testing.T, s *state.Store) {
				require.NoError(t, s.EnsureNode(1, &structs.Node{Node: "bar", Address: "127.0.0.2"}))
				require.NoError(t, s.EnsureNode(2, &structs.Node{Node: "baz", Address: "127.0.0.2"}))

				// Register two namespaces
				require.NoError(t, s.NamespaceWrite(3, &pbnamespace.Namespace{Name: "foo"}, true))
				require.NoError(t, s.NamespaceWrite(4, &pbnamespace.Namespace{Name: "bar"}, true))

				// Typical services and some consul services spread across two nodes
				require.NoError(t, s.EnsureService(
					5,
					"bar",
					&structs.NodeService{
						ID:             "db1",
						Service:        "db",
						Tags:           nil,
						Address:        "",
						Port:           5000,
						EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
					},
				))
				require.NoError(t, s.EnsureService(
					6,
					"baz",
					&structs.NodeService{
						ID:             "db2",
						Service:        "db",
						Tags:           nil,
						Address:        "",
						Port:           5000,
						EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
					},
				))
				require.NoError(t, s.EnsureService(
					7,
					"baz",
					&structs.NodeService{
						ID:             "web",
						Service:        "web",
						Tags:           nil,
						Address:        "",
						Port:           5000,
						EnterpriseMeta: structs.EnterpriseMeta{Namespace: "bar"},
					},
				))
			},
			getMembersFunc: func() []serf.Member {
				return []serf.Member{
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
				}
			},
			expectedGauges: map[string]metrics.GaugeValue{
				// --- node ---
				"consul.usage.test.consul.state.nodes;datacenter=dc1;partition=default": {
					Name:  "consul.usage.test.consul.state.nodes",
					Value: 2,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
					},
				},
				// --- member ---
				"consul.usage.test.consul.members.servers;datacenter=dc1": {
					Name:  "consul.usage.test.consul.members.servers",
					Value: 1,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
					},
				},
				"consul.usage.test.consul.members.clients;datacenter=dc1": {
					Name:  "consul.usage.test.consul.members.clients",
					Value: 1,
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
				// --- service ---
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
				// --- kv ---
				"consul.usage.test.consul.state.kv_entries;datacenter=dc1;namespace=default": {
					Name:  "consul.usage.test.consul.state.kv_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "namespace", Value: "default"},
					},
				},
				"consul.usage.test.consul.state.kv_entries;datacenter=dc1;namespace=bar": {
					Name:  "consul.usage.test.consul.state.kv_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "namespace", Value: "bar"},
					},
				},
				"consul.usage.test.consul.state.kv_entries;datacenter=dc1;namespace=foo": {
					Name:  "consul.usage.test.consul.state.kv_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "namespace", Value: "foo"},
					},
				},
				// --- service mesh --- partition:default namespace:default
				"consul.usage.test.consul.state.connect_instances;datacenter=dc1;partition=default;namespace=default;kind=connect-proxy": {
					Name:  "consul.usage.test.consul.state.connect_instances",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "connect-proxy"},
					},
				},
				"consul.usage.test.consul.state.connect_instances;datacenter=dc1;partition=default;namespace=default;kind=terminating-gateway": {
					Name:  "consul.usage.test.consul.state.connect_instances",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "terminating-gateway"},
					},
				},
				"consul.usage.test.consul.state.connect_instances;datacenter=dc1;partition=default;namespace=default;kind=ingress-gateway": {
					Name:  "consul.usage.test.consul.state.connect_instances",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "ingress-gateway"},
					},
				},
				"consul.usage.test.consul.state.connect_instances;datacenter=dc1;partition=default;namespace=default;kind=mesh-gateway": {
					Name:  "consul.usage.test.consul.state.connect_instances",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "mesh-gateway"},
					},
				},
				"consul.usage.test.consul.state.connect_instances;datacenter=dc1;partition=default;namespace=default;kind=connect-native": {
					Name:  "consul.usage.test.consul.state.connect_instances",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "connect-native"},
					},
				},
				// --- service mesh --- partition:default namespace:foo
				"consul.usage.test.consul.state.connect_instances;datacenter=dc1;partition=default;namespace=foo;kind=connect-proxy": {
					Name:  "consul.usage.test.consul.state.connect_instances",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "foo"},
						{Name: "kind", Value: "connect-proxy"},
					},
				},
				"consul.usage.test.consul.state.connect_instances;datacenter=dc1;partition=default;namespace=foo;kind=terminating-gateway": {
					Name:  "consul.usage.test.consul.state.connect_instances",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "foo"},
						{Name: "kind", Value: "terminating-gateway"},
					},
				},
				"consul.usage.test.consul.state.connect_instances;datacenter=dc1;partition=default;namespace=foo;kind=ingress-gateway": {
					Name:  "consul.usage.test.consul.state.connect_instances",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "foo"},
						{Name: "kind", Value: "ingress-gateway"},
					},
				},
				"consul.usage.test.consul.state.connect_instances;datacenter=dc1;partition=default;namespace=foo;kind=mesh-gateway": {
					Name:  "consul.usage.test.consul.state.connect_instances",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "foo"},
						{Name: "kind", Value: "mesh-gateway"},
					},
				},
				"consul.usage.test.consul.state.connect_instances;datacenter=dc1;partition=default;namespace=foo;kind=connect-native": {
					Name:  "consul.usage.test.consul.state.connect_instances",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "foo"},
						{Name: "kind", Value: "connect-native"},
					},
				},
				// --- service mesh --- partition:default namespace:bar
				"consul.usage.test.consul.state.connect_instances;datacenter=dc1;partition=default;namespace=bar;kind=connect-proxy": {
					Name:  "consul.usage.test.consul.state.connect_instances",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "bar"},
						{Name: "kind", Value: "connect-proxy"},
					},
				},
				"consul.usage.test.consul.state.connect_instances;datacenter=dc1;partition=default;namespace=bar;kind=terminating-gateway": {
					Name:  "consul.usage.test.consul.state.connect_instances",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "bar"},
						{Name: "kind", Value: "terminating-gateway"},
					},
				},
				"consul.usage.test.consul.state.connect_instances;datacenter=dc1;partition=default;namespace=bar;kind=ingress-gateway": {
					Name:  "consul.usage.test.consul.state.connect_instances",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "bar"},
						{Name: "kind", Value: "ingress-gateway"},
					},
				},
				"consul.usage.test.consul.state.connect_instances;datacenter=dc1;partition=default;namespace=bar;kind=mesh-gateway": {
					Name:  "consul.usage.test.consul.state.connect_instances",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "bar"},
						{Name: "kind", Value: "mesh-gateway"},
					},
				},
				"consul.usage.test.consul.state.connect_instances;datacenter=dc1;partition=default;namespace=bar;kind=connect-native": {
					Name:  "consul.usage.test.consul.state.connect_instances",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "bar"},
						{Name: "kind", Value: "connect-native"},
					},
				},
				// --- config entries --- partition:default namespace:default
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=service-intentions": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "service-intentions"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=service-resolver": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "service-resolver"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=service-router": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "service-router"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=service-defaults": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "service-defaults"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=ingress-gateway": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "ingress-gateway"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=service-splitter": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "service-splitter"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=mesh": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "mesh"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=proxy-defaults": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "proxy-defaults"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=terminating-gateway": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "terminating-gateway"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=partition-exports": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "partition-exports"},
					},
				},
				// --- config entries --- partition:default namespace:foo
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=foo;kind=service-intentions": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "foo"},
						{Name: "kind", Value: "service-intentions"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=foo;kind=service-resolver": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "foo"},
						{Name: "kind", Value: "service-resolver"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=foo;kind=service-router": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "foo"},
						{Name: "kind", Value: "service-router"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=foo;kind=service-defaults": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "foo"},
						{Name: "kind", Value: "service-defaults"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=foo;kind=ingress-gateway": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "foo"},
						{Name: "kind", Value: "ingress-gateway"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=foo;kind=service-splitter": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "foo"},
						{Name: "kind", Value: "service-splitter"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=foo;kind=mesh": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "foo"},
						{Name: "kind", Value: "mesh"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=foo;kind=proxy-defaults": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "foo"},
						{Name: "kind", Value: "proxy-defaults"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=foo;kind=terminating-gateway": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "foo"},
						{Name: "kind", Value: "terminating-gateway"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=foo;kind=partition-exports": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "foo"},
						{Name: "kind", Value: "partition-exports"},
					},
				},
				// --- config entries --- partition:default namespace:bar
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=bar;kind=service-intentions": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "bar"},
						{Name: "kind", Value: "service-intentions"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=bar;kind=service-resolver": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "bar"},
						{Name: "kind", Value: "service-resolver"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=bar;kind=service-router": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "bar"},
						{Name: "kind", Value: "service-router"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=bar;kind=service-defaults": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "bar"},
						{Name: "kind", Value: "service-defaults"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=bar;kind=ingress-gateway": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "bar"},
						{Name: "kind", Value: "ingress-gateway"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=bar;kind=service-splitter": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "bar"},
						{Name: "kind", Value: "service-splitter"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=bar;kind=mesh": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "bar"},
						{Name: "kind", Value: "mesh"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=bar;kind=proxy-defaults": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "bar"},
						{Name: "kind", Value: "proxy-defaults"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=bar;kind=terminating-gateway": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "bar"},
						{Name: "kind", Value: "terminating-gateway"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=bar;kind=partition-exports": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "bar"},
						{Name: "kind", Value: "partition-exports"},
					},
				},
			},
		},
	}

	for name, tcase := range cases {
		t.Run(name, func(t *testing.T) {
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

			assertEqualGaugeMaps(t, tcase.expectedGauges, intv.Gauges)
		})
	}
}

func TestUsageReporter_emitKVUsage_Enterprise(t *testing.T) {
	// TODO(partitions): create 2 partitions and two namespaces in each
	type testCase struct {
		modfiyStateStore func(t *testing.T, s *state.Store)
		expectedGauges   map[string]metrics.GaugeValue
		getMembersFunc   getMembersFunc
	}
	cases := map[string]testCase{
		"empty-state": {
			getMembersFunc: func() []serf.Member { return []serf.Member{} },
			expectedGauges: map[string]metrics.GaugeValue{
				// --- node ---
				"consul.usage.test.consul.state.nodes;datacenter=dc1;partition=default": {
					Name:  "consul.usage.test.consul.state.nodes",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
					},
				},
				// --- member ---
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
				// --- service ---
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
				// --- kv ---
				"consul.usage.test.consul.state.kv_entries;datacenter=dc1;namespace=default": {
					Name:  "consul.usage.test.consul.state.kv_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "namespace", Value: "default"},
					},
				},
				// --- service mesh ---
				"consul.usage.test.consul.state.connect_instances;datacenter=dc1;partition=default;namespace=default;kind=connect-proxy": {
					Name:  "consul.usage.test.consul.state.connect_instances",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "connect-proxy"},
					},
				},
				"consul.usage.test.consul.state.connect_instances;datacenter=dc1;partition=default;namespace=default;kind=terminating-gateway": {
					Name:  "consul.usage.test.consul.state.connect_instances",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "terminating-gateway"},
					},
				},
				"consul.usage.test.consul.state.connect_instances;datacenter=dc1;partition=default;namespace=default;kind=ingress-gateway": {
					Name:  "consul.usage.test.consul.state.connect_instances",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "ingress-gateway"},
					},
				},
				"consul.usage.test.consul.state.connect_instances;datacenter=dc1;partition=default;namespace=default;kind=mesh-gateway": {
					Name:  "consul.usage.test.consul.state.connect_instances",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "mesh-gateway"},
					},
				},
				"consul.usage.test.consul.state.connect_instances;datacenter=dc1;partition=default;namespace=default;kind=connect-native": {
					Name:  "consul.usage.test.consul.state.connect_instances",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "connect-native"},
					},
				},
				// --- config entries ---
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=service-intentions": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "service-intentions"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=service-resolver": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "service-resolver"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=service-router": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "service-router"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=service-defaults": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "service-defaults"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=ingress-gateway": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "ingress-gateway"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=service-splitter": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "service-splitter"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=mesh": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "mesh"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=proxy-defaults": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "proxy-defaults"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=terminating-gateway": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "terminating-gateway"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=partition-exports": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "partition-exports"},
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
					EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
				}))
				require.NoError(t, s.KVSSet(6, &structs.DirEntry{
					Key:            "b",
					Value:          []byte{},
					EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
				}))
				require.NoError(t, s.KVSSet(7, &structs.DirEntry{
					Key:            "c",
					Value:          []byte{},
					EnterpriseMeta: structs.EnterpriseMeta{},
				}))
			},
			getMembersFunc: func() []serf.Member {
				return nil
			},
			expectedGauges: map[string]metrics.GaugeValue{
				// --- node ---
				"consul.usage.test.consul.state.nodes;datacenter=dc1;partition=default": {
					Name:  "consul.usage.test.consul.state.nodes",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
					},
				},
				// --- member ---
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
				// --- service ---
				"consul.usage.test.consul.state.services;datacenter=dc1;partition=default;namespace=default": {
					Name:  "consul.usage.test.consul.state.services",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
					},
				},
				"consul.usage.test.consul.state.services;datacenter=dc1;partition=default;namespace=foo": {
					Name:  "consul.usage.test.consul.state.services",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "foo"},
					},
				},
				"consul.usage.test.consul.state.services;datacenter=dc1;partition=default;namespace=bar": {
					Name:  "consul.usage.test.consul.state.services",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "bar"},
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
				"consul.usage.test.consul.state.service_instances;datacenter=dc1;partition=default;namespace=bar": {
					Name:  "consul.usage.test.consul.state.service_instances",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "bar"},
					},
				},
				"consul.usage.test.consul.state.service_instances;datacenter=dc1;partition=default;namespace=foo": {
					Name:  "consul.usage.test.consul.state.service_instances",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "foo"},
					},
				},
				// --- kv ---
				"consul.usage.test.consul.state.kv_entries;datacenter=dc1;namespace=default": {
					Name:  "consul.usage.test.consul.state.kv_entries",
					Value: 1,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "namespace", Value: "default"},
					},
				}, // --- kv ---
				"consul.usage.test.consul.state.kv_entries;datacenter=dc1;namespace=foo": {
					Name:  "consul.usage.test.consul.state.kv_entries",
					Value: 2,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "namespace", Value: "foo"},
					},
				}, // --- kv ---
				"consul.usage.test.consul.state.kv_entries;datacenter=dc1;namespace=bar": {
					Name:  "consul.usage.test.consul.state.kv_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "namespace", Value: "bar"},
					},
				},
				// --- service mesh ---
				"consul.usage.test.consul.state.connect_instances;datacenter=dc1;partition=default;namespace=default;kind=connect-proxy": {
					Name:  "consul.usage.test.consul.state.connect_instances",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "connect-proxy"},
					},
				},
				"consul.usage.test.consul.state.connect_instances;datacenter=dc1;partition=default;namespace=default;kind=terminating-gateway": {
					Name:  "consul.usage.test.consul.state.connect_instances",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "terminating-gateway"},
					},
				},
				"consul.usage.test.consul.state.connect_instances;datacenter=dc1;partition=default;namespace=default;kind=ingress-gateway": {
					Name:  "consul.usage.test.consul.state.connect_instances",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "ingress-gateway"},
					},
				},
				"consul.usage.test.consul.state.connect_instances;datacenter=dc1;partition=default;namespace=default;kind=mesh-gateway": {
					Name:  "consul.usage.test.consul.state.connect_instances",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "mesh-gateway"},
					},
				},
				"consul.usage.test.consul.state.connect_instances;datacenter=dc1;partition=default;namespace=default;kind=connect-native": {
					Name:  "consul.usage.test.consul.state.connect_instances",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "connect-native"},
					},
				},
				// --- config entries ---
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=service-intentions": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "service-intentions"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=service-resolver": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "service-resolver"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=service-router": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "service-router"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=service-defaults": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "service-defaults"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=ingress-gateway": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "ingress-gateway"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=service-splitter": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "service-splitter"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=mesh": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "mesh"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=proxy-defaults": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "proxy-defaults"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=terminating-gateway": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "terminating-gateway"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=partition-exports": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "partition-exports"},
					},
				},
				// --- service mesh --- namespace:foo
				"consul.usage.test.consul.state.connect_instances;datacenter=dc1;partition=default;namespace=foo;kind=connect-proxy": {
					Name:  "consul.usage.test.consul.state.connect_instances",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "foo"},
						{Name: "kind", Value: "connect-proxy"},
					},
				},
				"consul.usage.test.consul.state.connect_instances;datacenter=dc1;partition=default;namespace=foo;kind=terminating-gateway": {
					Name:  "consul.usage.test.consul.state.connect_instances",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "foo"},
						{Name: "kind", Value: "terminating-gateway"},
					},
				},
				"consul.usage.test.consul.state.connect_instances;datacenter=dc1;partition=default;namespace=foo;kind=ingress-gateway": {
					Name:  "consul.usage.test.consul.state.connect_instances",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "foo"},
						{Name: "kind", Value: "ingress-gateway"},
					},
				},
				"consul.usage.test.consul.state.connect_instances;datacenter=dc1;partition=default;namespace=foo;kind=mesh-gateway": {
					Name:  "consul.usage.test.consul.state.connect_instances",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "foo"},
						{Name: "kind", Value: "mesh-gateway"},
					},
				},
				"consul.usage.test.consul.state.connect_instances;datacenter=dc1;partition=default;namespace=foo;kind=connect-native": {
					Name:  "consul.usage.test.consul.state.connect_instances",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "foo"},
						{Name: "kind", Value: "connect-native"},
					},
				},
				// --- config entries ---
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=foo;kind=service-intentions": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "foo"},
						{Name: "kind", Value: "service-intentions"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=foo;kind=service-resolver": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "foo"},
						{Name: "kind", Value: "service-resolver"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=foo;kind=service-router": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "foo"},
						{Name: "kind", Value: "service-router"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=foo;kind=service-defaults": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "foo"},
						{Name: "kind", Value: "service-defaults"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=foo;kind=ingress-gateway": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "foo"},
						{Name: "kind", Value: "ingress-gateway"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=foo;kind=service-splitter": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "foo"},
						{Name: "kind", Value: "service-splitter"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=foo;kind=mesh": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "foo"},
						{Name: "kind", Value: "mesh"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=foo;kind=proxy-defaults": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "foo"},
						{Name: "kind", Value: "proxy-defaults"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=foo;kind=terminating-gateway": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "foo"},
						{Name: "kind", Value: "terminating-gateway"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=foo;kind=partition-exports": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "foo"},
						{Name: "kind", Value: "partition-exports"},
					},
				},
				// --- service mesh --- namespace:bar
				"consul.usage.test.consul.state.connect_instances;datacenter=dc1;partition=default;namespace=bar;kind=connect-proxy": {
					Name:  "consul.usage.test.consul.state.connect_instances",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "bar"},
						{Name: "kind", Value: "connect-proxy"},
					},
				},
				"consul.usage.test.consul.state.connect_instances;datacenter=dc1;partition=default;namespace=bar;kind=terminating-gateway": {
					Name:  "consul.usage.test.consul.state.connect_instances",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "bar"},
						{Name: "kind", Value: "terminating-gateway"},
					},
				},
				"consul.usage.test.consul.state.connect_instances;datacenter=dc1;partition=default;namespace=bar;kind=ingress-gateway": {
					Name:  "consul.usage.test.consul.state.connect_instances",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "bar"},
						{Name: "kind", Value: "ingress-gateway"},
					},
				},
				"consul.usage.test.consul.state.connect_instances;datacenter=dc1;partition=default;namespace=bar;kind=mesh-gateway": {
					Name:  "consul.usage.test.consul.state.connect_instances",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "bar"},
						{Name: "kind", Value: "mesh-gateway"},
					},
				},
				"consul.usage.test.consul.state.connect_instances;datacenter=dc1;partition=default;namespace=bar;kind=connect-native": {
					Name:  "consul.usage.test.consul.state.connect_instances",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "bar"},
						{Name: "kind", Value: "connect-native"},
					},
				},
				// --- config entries ---
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=bar;kind=service-intentions": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "bar"},
						{Name: "kind", Value: "service-intentions"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=bar;kind=service-resolver": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "bar"},
						{Name: "kind", Value: "service-resolver"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=bar;kind=service-router": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "bar"},
						{Name: "kind", Value: "service-router"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=bar;kind=service-defaults": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "bar"},
						{Name: "kind", Value: "service-defaults"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=bar;kind=ingress-gateway": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "bar"},
						{Name: "kind", Value: "ingress-gateway"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=bar;kind=service-splitter": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "bar"},
						{Name: "kind", Value: "service-splitter"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=bar;kind=mesh": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "bar"},
						{Name: "kind", Value: "mesh"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=bar;kind=proxy-defaults": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "bar"},
						{Name: "kind", Value: "proxy-defaults"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=bar;kind=terminating-gateway": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "bar"},
						{Name: "kind", Value: "terminating-gateway"},
					},
				},
				"consul.usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=bar;kind=partition-exports": {
					Name:  "consul.usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "bar"},
						{Name: "kind", Value: "partition-exports"},
					},
				},
			},
		},
	}

	for name, tcase := range cases {
		t.Run(name, func(t *testing.T) {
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

			assertEqualGaugeMaps(t, tcase.expectedGauges, intv.Gauges)
		})
	}
}

func TestUsageReporter_emitConnectUsage_Enterprise(t *testing.T) {
	// TODO(partitions): create 2 partitions
	type testCase struct {
		modfiyStateStore func(t *testing.T, s *state.Store)
		getMembersFunc   getMembersFunc
		expectedGauges   map[string]metrics.GaugeValue
	}
	serviceName := "consul.connect-usage.test"

	cases := map[string]testCase{
		"empty-state": {
			expectedGauges: testGaugeGenerator(t, nil, serviceName, nil),
			getMembersFunc: func() []serf.Member { return []serf.Member{} },
		},
		"connect-usage-partition-namespaces": {
			modfiyStateStore: func(t *testing.T, s *state.Store) {
				// Register two namespaces
				require.NoError(t, s.PartitionWrite(4, &pbpartition.AdminPartition{Name: "connect-alpha"}))
				require.NoError(t, s.NamespaceWrite(5, &pbnamespace.Namespace{Name: "default", Partition: "connect-alpha"}, true))
				require.NoError(t, s.EnsureNode(6, &structs.Node{Node: "bar", Address: "127.0.0.2"}))
				require.NoError(t, s.EnsureService(7, "bar", structs.TestNodeServiceProxyInPartition(t, "")))
				require.NoError(t, s.EnsureNode(6, &structs.Node{Node: "bar", Address: "127.0.0.2", Partition: "connect-alpha"}))
				require.NoError(t, s.EnsureService(7, "bar", structs.TestNodeServiceProxyInPartition(t, "connect-alpha")))
				require.NoError(t, s.EnsureRegistration(8, structs.TestRegisterIngressGateway(t)))
				//require.NoError(t, test)
			},
			expectedGauges: testGaugeGenerator(t, map[string]metrics.GaugeValue{
				"consul.connect-usage.test.consul.state.nodes;datacenter=dc1;partition=default": {
					Name:  "consul.connect-usage.test.consul.state.nodes",
					Value: 2,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
					},
				},
				"consul.connect-usage.test.consul.state.nodes;datacenter=dc1;partition=connect-alpha": {
					Name:  "consul.connect-usage.test.consul.state.nodes",
					Value: 1,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "connect-alpha"},
					},
				},
				"consul.connect-usage.test.consul.state.services;datacenter=dc1;partition=default;namespace=default": {
					Name:  "consul.connect-usage.test.consul.state.services",
					Value: 2,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
					},
				},
				"consul.connect-usage.test.consul.state.service_instances;datacenter=dc1;partition=default;namespace=default": {
					Name:  "consul.connect-usage.test.consul.state.service_instances",
					Value: 2,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
					},
				},
				"consul.connect-usage.test.consul.state.services;datacenter=dc1;partition=connect-alpha;namespace=default": {
					Name:  "consul.connect-usage.test.consul.state.services",
					Value: 1,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "connect-alpha"},
						{Name: "namespace", Value: "default"},
					},
				},
				"consul.connect-usage.test.consul.state.service_instances;datacenter=dc1;partition=connect-alpha;namespace=default": {
					Name:  "consul.connect-usage.test.consul.state.service_instances",
					Value: 1,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "connect-alpha"},
						{Name: "namespace", Value: "default"},
					},
				},
				"consul.connect-usage.test.consul.state.connect_instances;datacenter=dc1;partition=default;namespace=default;kind=connect-proxy": {
					Name:  "consul.connect-usage.test.consul.state.connect_instances",
					Value: 1,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "connect-proxy"},
					},
				},
				"consul.connect-usage.test.consul.state.connect_instances;datacenter=dc1;partition=default;namespace=default;kind=ingress-gateway": {
					Name:  "consul.connect-usage.test.consul.state.connect_instances",
					Value: 1,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "ingress-gateway"},
					},
				},
				"consul.connect-usage.test.consul.state.connect_instances;datacenter=dc1;partition=connect-alpha;namespace=default;kind=connect-proxy": {
					Name:  "consul.connect-usage.test.consul.state.connect_instances",
					Value: 1,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "connect-alpha"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "connect-proxy"},
					},
				},
				"consul.connect-usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=ingress-gateway": {
					Name:  "consul.connect-usage.test.consul.state.config_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "ingress-gateway"},
					},
				},
			}, serviceName, map[string][]string{
				"default":       {"default"},
				"connect-alpha": {"default"},
			}),
			getMembersFunc: func() []serf.Member { return []serf.Member{} },
		},
	}

	for name, tcase := range cases {
		t.Run(name, func(t *testing.T) {
			// Only have a single interval for the test
			sink := metrics.NewInmemSink(1*time.Minute, 1*time.Minute)
			cfg := metrics.DefaultConfig("consul.connect-usage.test")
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

			assertEqualGaugeMaps(t, tcase.expectedGauges, intv.Gauges)
		})
	}
}

func TestUsageReporter_emitConfigEntryUsage_Enterprise(t *testing.T) {
	// TODO(partitions): create 2 partitions
	type testCase struct {
		modfiyStateStore func(t *testing.T, s *state.Store)
		getMembersFunc   getMembersFunc
		expectedGauges   map[string]metrics.GaugeValue
	}
	serviceName := "consul.config-entry-usage.test"

	cases := map[string]testCase{
		"empty-state": {
			expectedGauges: testGaugeGenerator(t, nil, serviceName, nil),
			getMembersFunc: func() []serf.Member { return []serf.Member{} },
		},
		"config-entry-partition-namespaces": {
			modfiyStateStore: func(t *testing.T, s *state.Store) {
				// Register two namespaces
				require.NoError(t, s.PartitionWrite(4, &pbpartition.AdminPartition{Name: "config-alpha"}))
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
					EnterpriseMeta: structs.NewEnterpriseMetaWithPartition("config-alpha", "default"),
				}))
				require.NoError(t, s.EnsureConfigEntry(13, &structs.IngressGatewayConfigEntry{
					Kind:           structs.IngressGateway,
					Name:           "booo",
					EnterpriseMeta: structs.NewEnterpriseMetaWithPartition("config-alpha", "default"),
				}))
				require.NoError(t, s.EnsureConfigEntry(14, &structs.IngressGatewayConfigEntry{
					Kind:           structs.IngressGateway,
					Name:           "boooo",
					EnterpriseMeta: structs.NewEnterpriseMetaWithPartition("config-alpha", "default"),
				}))
				require.NoError(t, s.EnsureConfigEntry(14, &structs.IngressGatewayConfigEntry{
					Kind:           structs.IngressGateway,
					Name:           "booooo",
					EnterpriseMeta: structs.NewEnterpriseMetaWithPartition("config-alpha", "default"),
				}))
				//require.NoError(t, test)
			},
			expectedGauges: testGaugeGenerator(t, map[string]metrics.GaugeValue{
				"consul.config-entry-usage.test.consul.state.nodes;datacenter=dc1;partition=default": {
					Name:  "consul.config-entry-usage.test.consul.state.nodes",
					Value: 2,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
					},
				},
				"consul.config-entry-usage.test.consul.state.nodes;datacenter=dc1;partition=config-alpha": {
					Name:  "consul.config-entry-usage.test.consul.state.nodes",
					Value: 1,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "config-alpha"},
					},
				},
				"consul.config-entry-usage.test.consul.state.services;datacenter=dc1;partition=default;namespace=default": {
					Name:  "consul.config-entry-usage.test.consul.state.services",
					Value: 2,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
					},
				},
				"consul.config-entry-usage.test.consul.state.services;datacenter=dc1;partition=config-alpha;namespace=default": {
					Name:  "consul.config-entry-usage.test.consul.state.services",
					Value: 1,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "config-alpha"},
						{Name: "namespace", Value: "default"},
					},
				},
				"consul.config-entry-usage.test.consul.state.service_instances;datacenter=dc1;partition=default;namespace=default": {
					Name:  "consul.config-entry-usage.test.consul.state.service_instances",
					Value: 2,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
					},
				},
				"consul.config-entry-usage.test.consul.state.service_instances;datacenter=dc1;partition=config-alpha;namespace=default": {
					Name:  "consul.config-entry-usage.test.consul.state.service_instances",
					Value: 1,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "config-alpha"},
						{Name: "namespace", Value: "default"},
					},
				},
				"consul.config-entry-usage.test.consul.state.connect_instances;datacenter=dc1;partition=default;namespace=default;kind=connect-proxy": {
					Name:  "consul.config-entry-usage.test.consul.state.connect_instances",
					Value: 1,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "connect-proxy"},
					},
				},
				"consul.config-entry-usage.test.consul.state.connect_instances;datacenter=dc1;partition=default;namespace=default;kind=ingress-gateway": {
					Name:  "consul.config-entry-usage.test.consul.state.connect_instances",
					Value: 1,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "ingress-gateway"},
					},
				},
				"consul.config-entry-usage.test.consul.state.connect_instances;datacenter=dc1;partition=config-alpha;namespace=default;kind=connect-proxy": {
					Name:  "consul.config-entry-usage.test.consul.state.connect_instances",
					Value: 1,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "config-alpha"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "connect-proxy"},
					},
				},
				"consul.config-entry-usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=ingress-gateway": {
					Name:  "consul.config-entry-usage.test.consul.state.config_entries",
					Value: 3,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "default"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "ingress-gateway"},
					},
				},
				"consul.config-entry-usage.test.consul.state.config_entries;datacenter=dc1;partition=config-alpha;namespace=default;kind=ingress-gateway": {
					Name:  "consul.config-entry-usage.test.consul.state.config_entries",
					Value: 4,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: "config-alpha"},
						{Name: "namespace", Value: "default"},
						{Name: "kind", Value: "ingress-gateway"},
					},
				},
			}, serviceName, map[string][]string{
				"default":      {"default"},
				"config-alpha": {"default"},
			}),
			getMembersFunc: func() []serf.Member { return []serf.Member{} },
		},
	}

	for name, tcase := range cases {
		t.Run(name, func(t *testing.T) {
			// Only have a single interval for the test
			sink := metrics.NewInmemSink(1*time.Minute, 1*time.Minute)
			cfg := metrics.DefaultConfig(serviceName)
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

			assertEqualGaugeMaps(t, tcase.expectedGauges, intv.Gauges)
		})
	}
}

func testGaugeGenerator(t *testing.T, expectedGauges map[string]metrics.GaugeValue, serviceName string, partitionNamespace map[string][]string) map[string]metrics.GaugeValue {
	gauges := make(map[string]metrics.GaugeValue)
	// first put manual gauges into our generated gauges
	for k, g := range expectedGauges {
		gauges[k] = g
	}

	if partitionNamespace == nil {
		partitionNamespace = map[string][]string{
			"default": {"default"},
		}
	}

	// this is the initial format for our gauge map key
	nameFormat := "%s.%s"

	// servers and clients have no partition or namespace
	for _, metric := range []string{
		"consul.members.servers",
		"consul.members.clients",
	} {
		gaugeName := fmt.Sprintf(nameFormat, serviceName, metric)
		gaugeKey := gaugeName + ";datacenter=dc1"
		if _, ok := gauges[gaugeKey]; !ok {
			gauges[gaugeKey] = metrics.GaugeValue{
				Name:  gaugeName,
				Value: 0,
				Labels: []metrics.Label{
					{Name: "datacenter", Value: "dc1"}},
			}
		}
	}
	// looks like: consul.connect-usage.test.consul.state.nodes;datacenter=dc1;partition=default
	partitionFormat := "%s;datacenter=dc1;partition=%s"
	for partition, namespaces := range partitionNamespace {
		// these are partition only
		for _, metric := range []string{
			"consul.state.nodes",
		} {
			gaugeName := fmt.Sprintf(nameFormat, serviceName, metric)
			gaugeKey := fmt.Sprintf(partitionFormat, gaugeName, partition)
			if _, ok := gauges[gaugeKey]; !ok {
				gauges[gaugeKey] = metrics.GaugeValue{
					Name:  gaugeName,
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "partition", Value: partition},
					},
				}
			}
		}
		for _, namespace := range namespaces {
			namespaceFormat := partitionFormat + ";namespace=%s"
			// flat metrics
			for _, metric := range []string{
				"consul.state.services",
				"consul.state.service_instances",
			} {
				gaugeName := fmt.Sprintf(nameFormat, serviceName, metric)
				gaugeKey := fmt.Sprintf(namespaceFormat, gaugeName, partition, namespace)
				if _, ok := gauges[gaugeKey]; !ok {
					gauges[gaugeKey] = metrics.GaugeValue{
						Name:  gaugeName,
						Value: 0,
						Labels: []metrics.Label{
							{Name: "datacenter", Value: "dc1"},
							{Name: "partition", Value: partition},
							{Name: "namespace", Value: namespace},
						},
					}
				}
			}

			// kv entries are special because they have a namespace but no partition so we'll do this one manually
			gaugeName := fmt.Sprintf(nameFormat, serviceName, "consul.state.kv_entries")
			gaugeKey := gaugeName + fmt.Sprintf(";datacenter=dc1;namespace=%s", namespace)
			if _, ok := gauges[gaugeKey]; !ok {
				gauges[gaugeKey] = metrics.GaugeValue{
					Name:  gaugeName,
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "namespace", Value: namespace},
					},
				}
			}

			// connect kind metrics
			// looks like: consul.connect-usage.test.consul.state.connect_instances;datacenter=dc1;partition=default;namespace=default;kind=connect-native
			for _, kind := range []string{
				string(structs.ServiceKindConnectProxy),
				string(structs.ServiceKindIngressGateway),
				string(structs.ServiceKindMeshGateway),
				string(structs.ServiceKindTerminatingGateway),
				"connect-native",
			} {
				gaugeName := fmt.Sprintf(nameFormat, serviceName, "consul.state.connect_instances")
				gaugeKey := fmt.Sprintf(namespaceFormat, gaugeName, partition, namespace)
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

			// config entry metrics
			// looks like: consul.connect-usage.test.consul.state.config_entries;datacenter=dc1;partition=default;namespace=default;kind=terminating-gateway
			for _, kind := range structs.AllConfigEntryKinds {
				gaugeName := fmt.Sprintf(nameFormat, serviceName, "consul.state.config_entries")
				gaugeKey := fmt.Sprintf(namespaceFormat, gaugeName, partition, namespace)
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
	}
	return gauges
}
