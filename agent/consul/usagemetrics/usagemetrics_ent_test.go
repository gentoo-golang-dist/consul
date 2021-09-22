// +build consulent

package usagemetrics

import (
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
				// --- kv ---
				"consul.usage.test.consul.state.kv_entries;datacenter=dc1;namespace=default": {
					Name:  "consul.usage.test.consul.state.kv_entries",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "namespace", Value: "default"},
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
