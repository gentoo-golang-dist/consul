// +build consulent

package usagemetrics

import (
	"testing"
	"time"

	"github.com/armon/go-metrics"
	"github.com/hashicorp/consul/agent/consul/state"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/pbnamespace"
	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/stretchr/testify/require"
)

func newStateStore() (*state.Store, error) {
	s, err := state.NewStateStore(nil)
	if err != nil {
		return nil, err
	}

	// Register the default namespaces, since this happens in the leader
	// establisment goroutine of the server.
	err = s.NamespaceWrite(0, &pbnamespace.Namespace{Name: "default"}, true)
	if err != nil {
		return nil, err
	}

	return s, nil
}

func TestUsageReporter_emitEnterpriseUsage_Enterprise(t *testing.T) {
	type testCase struct {
		modfiyStateStore func(t *testing.T, s *state.Store)
		expectedGauges   map[string]metrics.GaugeValue
	}
	cases := map[string]testCase{
		"empty-state": {
			expectedGauges: map[string]metrics.GaugeValue{
				"consul.usage.test.consul.state.nodes;datacenter=dc1": {
					Name:   "consul.usage.test.consul.state.nodes",
					Value:  0,
					Labels: []metrics.Label{{Name: "datacenter", Value: "dc1"}},
				},
				"consul.usage.test.consul.state.services;datacenter=dc1": {
					Name:  "consul.usage.test.consul.state.services",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
					},
				},
				"consul.usage.test.consul.state.service_instances;datacenter=dc1": {
					Name:  "consul.usage.test.consul.state.service_instances",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
					},
				},
				"consul.usage.test.consul.state.services;datacenter=dc1;namespace=default": {
					Name:  "consul.usage.test.consul.state.services",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "namespace", Value: "default"},
					},
				},
				"consul.usage.test.consul.state.service_instances;datacenter=dc1;namespace=default": {
					Name:  "consul.usage.test.consul.state.service_instances",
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
				require.Nil(t, s.EnsureNode(1, &structs.Node{Node: "bar", Address: "127.0.0.2"}))
				require.Nil(t, s.EnsureNode(2, &structs.Node{Node: "baz", Address: "127.0.0.2"}))

				// Register two namespaces
				require.NoError(t, s.NamespaceWrite(3, &pbnamespace.Namespace{Name: "foo"}, true))
				require.NoError(t, s.NamespaceWrite(4, &pbnamespace.Namespace{Name: "bar"}, true))

				// Typical services and some consul services spread across two nodes
				require.Nil(t, s.EnsureService(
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
				require.Nil(t, s.EnsureService(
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
				require.Nil(t, s.EnsureService(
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
			expectedGauges: map[string]metrics.GaugeValue{
				"consul.usage.test.consul.state.nodes;datacenter=dc1": {
					Name:   "consul.usage.test.consul.state.nodes",
					Value:  2,
					Labels: []metrics.Label{{Name: "datacenter", Value: "dc1"}},
				},
				"consul.usage.test.consul.state.services;datacenter=dc1": {
					Name:  "consul.usage.test.consul.state.services",
					Value: 2,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
					},
				},
				"consul.usage.test.consul.state.service_instances;datacenter=dc1": {
					Name:  "consul.usage.test.consul.state.service_instances",
					Value: 3,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
					},
				},
				"consul.usage.test.consul.state.services;datacenter=dc1;namespace=default": {
					Name:  "consul.usage.test.consul.state.services",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "namespace", Value: "default"},
					},
				},
				"consul.usage.test.consul.state.service_instances;datacenter=dc1;namespace=default": {
					Name:  "consul.usage.test.consul.state.service_instances",
					Value: 0,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "namespace", Value: "default"},
					},
				},
				"consul.usage.test.consul.state.services;datacenter=dc1;namespace=foo": {
					Name:  "consul.usage.test.consul.state.services",
					Value: 1,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "namespace", Value: "foo"},
					},
				},
				"consul.usage.test.consul.state.service_instances;datacenter=dc1;namespace=foo": {
					Name:  "consul.usage.test.consul.state.service_instances",
					Value: 2,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "namespace", Value: "foo"},
					},
				},
				"consul.usage.test.consul.state.services;datacenter=dc1;namespace=bar": {
					Name:  "consul.usage.test.consul.state.services",
					Value: 1,
					Labels: []metrics.Label{
						{Name: "datacenter", Value: "dc1"},
						{Name: "namespace", Value: "bar"},
					},
				},
				"consul.usage.test.consul.state.service_instances;datacenter=dc1;namespace=bar": {
					Name:  "consul.usage.test.consul.state.service_instances",
					Value: 1,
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
					WithDatacenter("dc1"),
			)
			require.NoError(t, err)

			reporter.runOnce()

			intervals := sink.Data()
			require.Len(t, intervals, 1)
			intv := intervals[0]
			require.Equal(t, tcase.expectedGauges, intv.Gauges)
		})
	}
}
