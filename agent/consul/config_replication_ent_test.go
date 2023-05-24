//go:build consulent
// +build consulent

package consul

import (
	"context"
	"fmt"
	"github.com/hashicorp/consul/agent/configentry"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/private/pbpartition"
	"github.com/hashicorp/consul/sdk/testutil/retry"
	"github.com/hashicorp/consul/testrpc"
)

func TestReplication_ConfigSort_Namespaced(t *testing.T) {
	newDefaults := func(ns, name, protocol string) *structs.ServiceConfigEntry {
		return &structs.ServiceConfigEntry{
			Kind:           structs.ServiceDefaults,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: ns},
			Name:           name,
			Protocol:       protocol,
		}
	}
	newResolver := func(ns, name string, timeout time.Duration) *structs.ServiceResolverConfigEntry {
		return &structs.ServiceResolverConfigEntry{
			Kind:           structs.ServiceResolver,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: ns},
			Name:           name,
			ConnectTimeout: timeout,
		}
	}

	type testcase struct {
		configs []structs.ConfigEntry
		expect  []structs.ConfigEntry
	}

	cases := map[string]testcase{
		"none": {},
		"one": {
			configs: []structs.ConfigEntry{
				newDefaults("default", "web", "grpc"),
			},
			expect: []structs.ConfigEntry{
				newDefaults("default", "web", "grpc"),
			},
		},
		"just kinds": {
			configs: []structs.ConfigEntry{
				newResolver("default", "web", 33*time.Second),
				newDefaults("default", "web", "grpc"),
			},
			expect: []structs.ConfigEntry{
				newDefaults("default", "web", "grpc"),
				newResolver("default", "web", 33*time.Second),
			},
		},
		"just namespaces": {
			configs: []structs.ConfigEntry{
				newDefaults("foo", "api", "grpc"),
				newDefaults("bar", "api", "http2"),
			},
			expect: []structs.ConfigEntry{
				newDefaults("bar", "api", "http2"),
				newDefaults("foo", "api", "grpc"),
			},
		},
		"just names": {
			configs: []structs.ConfigEntry{
				newDefaults("default", "db", "grpc"),
				newDefaults("default", "api", "http2"),
			},
			expect: []structs.ConfigEntry{
				newDefaults("default", "api", "http2"),
				newDefaults("default", "db", "grpc"),
			},
		},
		"all": {
			configs: []structs.ConfigEntry{
				newDefaults("default", "db", "grpc"),
				newDefaults("default", "api", "http2"),

				newDefaults("foo", "api", "grpc"),
				newDefaults("bar", "api", "http2"),

				newResolver("default", "web", 33*time.Second),
				newDefaults("default", "web", "grpc"),
			},
			expect: []structs.ConfigEntry{
				newDefaults("bar", "api", "http2"),
				newDefaults("default", "api", "http2"),
				newDefaults("default", "db", "grpc"),
				newDefaults("default", "web", "grpc"),
				newDefaults("foo", "api", "grpc"),
				newResolver("default", "web", 33*time.Second),
			},
		},
	}

	for name, tc := range cases {
		tc := tc
		t.Run(name, func(t *testing.T) {
			configentry.SortSlice(tc.configs)
			require.Equal(t, tc.expect, tc.configs)
			// and it should be stable
			configentry.SortSlice(tc.configs)
			require.Equal(t, tc.expect, tc.configs)
		})
	}
}

func TestReplication_ConfigEntries_Namespaced(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	testrpc.WaitForLeader(t, s1.RPC, "dc1")
	client := rpcClient(t, s1)
	defer client.Close()

	dir2, s2 := testServerWithConfig(t, func(c *Config) {
		c.Datacenter = "dc2"
		c.PrimaryDatacenter = "dc1"
		c.ConfigReplicationRate = 100
		c.ConfigReplicationBurst = 100
		c.ConfigReplicationApplyLimit = 1000000
	})
	testrpc.WaitForLeader(t, s2.RPC, "dc2")
	defer os.RemoveAll(dir2)
	defer s2.Shutdown()

	// Try to join.
	joinWAN(t, s2, s1)
	testrpc.WaitForLeader(t, s1.RPC, "dc1")
	testrpc.WaitForLeader(t, s1.RPC, "dc2")

	insertTestNamespaces(t, s1, "")

	// Wait for namespaces to replicate so our config entries aren't dropped
	// when the namespace replicator and config entry replicator race the wrong
	// way.
	waitForNamespaces(t, s1, s2)

	// Create some new configuration entries with overlapping names
	// in two different namespaces.
	var entries []structs.ConfigEntry
	for i := 0; i < 50; i++ {
		for _, ns := range []string{"foo", "bar"} {
			protocol := "tcp"
			if ns == "bar" {
				protocol = "http"
			}

			arg := structs.ConfigEntryRequest{
				Datacenter: "dc1",
				Op:         structs.ConfigEntryUpsert,
				Entry: &structs.ServiceConfigEntry{
					Kind: structs.ServiceDefaults,
					EnterpriseMeta: acl.EnterpriseMeta{
						Namespace: ns,
					},
					Name:     fmt.Sprintf("svc-%d", i),
					Protocol: protocol,
				},
			}

			out := false
			require.NoError(t, s1.RPC(context.Background(), "ConfigEntry.Apply", &arg, &out))
			entries = append(entries, arg.Entry)
		}
	}

	{
		arg := structs.ConfigEntryRequest{
			Datacenter: "dc1",
			Op:         structs.ConfigEntryUpsert,
			Entry: &structs.ProxyConfigEntry{
				Kind: structs.ProxyDefaults,
				Name: "global",
				Config: map[string]interface{}{
					"foo": "bar",
					"bar": 1,
				},
			},
		}

		out := false
		require.NoError(t, s1.RPC(context.Background(), "ConfigEntry.Apply", &arg, &out))
		entries = append(entries, arg.Entry)
	}

	checkSame := func(t *retry.R) error {
		_, remote, err := s1.fsm.State().ConfigEntries(nil, structs.ReplicationEnterpriseMeta())
		require.NoError(t, err)
		_, local, err := s2.fsm.State().ConfigEntries(nil, structs.ReplicationEnterpriseMeta())
		require.NoError(t, err)

		require.Len(t, local, len(remote))
		for i, entry := range remote {
			require.Equal(t, entry.GetKind(), local[i].GetKind())
			require.Equal(t, entry.GetName(), local[i].GetName())

			require.Equal(t, entry.GetEnterpriseMeta(), local[i].GetEnterpriseMeta())
			require.Equal(t, entry.GetEnterpriseMeta(), local[i].GetEnterpriseMeta())

			require.Equal(t, entry.GetName(), local[i].GetName())
			require.Equal(t, entry.GetName(), local[i].GetName())

			// more validations
			switch entry.GetKind() {
			case structs.ServiceDefaults:
				localSvc, ok := local[i].(*structs.ServiceConfigEntry)
				require.True(t, ok)
				remoteSvc, ok := entry.(*structs.ServiceConfigEntry)
				require.True(t, ok)

				require.Equal(t, remoteSvc.Protocol, localSvc.Protocol)
			case structs.ProxyDefaults:
				localProxy, ok := local[i].(*structs.ProxyConfigEntry)
				require.True(t, ok)
				remoteProxy, ok := entry.(*structs.ProxyConfigEntry)
				require.True(t, ok)

				require.Equal(t, remoteProxy.Config, localProxy.Config)
			}
		}
		return nil
	}

	// Wait for the replica to converge.
	retry.Run(t, func(r *retry.R) {
		checkSame(r)
	})

	// Update those policies
	for i := 0; i < 50; i++ {
		for _, ns := range []string{"foo", "bar"} {
			protocol := "grpc" // foo goes from tcp -> grpc
			if ns == "bar" {
				protocol = "http2" // bar goes from http -> http2
			}
			arg := structs.ConfigEntryRequest{
				Datacenter: "dc1",
				Op:         structs.ConfigEntryUpsert,
				Entry: &structs.ServiceConfigEntry{
					Kind: structs.ServiceDefaults,
					EnterpriseMeta: acl.EnterpriseMeta{
						Namespace: ns,
					},
					Name:     fmt.Sprintf("svc-%d", i),
					Protocol: protocol,
				},
			}

			out := false
			require.NoError(t, s1.RPC(context.Background(), "ConfigEntry.Apply", &arg, &out))
		}
	}

	{
		arg := structs.ConfigEntryRequest{
			Datacenter: "dc1",
			Op:         structs.ConfigEntryUpsert,
			Entry: &structs.ProxyConfigEntry{
				Kind: structs.ProxyDefaults,
				Name: "global",
				Config: map[string]interface{}{
					"foo": "baz",
					"baz": 2,
				},
			},
		}

		out := false
		require.NoError(t, s1.RPC(context.Background(), "ConfigEntry.Apply", &arg, &out))
	}

	// Wait for the replica to converge.
	retry.Run(t, func(r *retry.R) {
		checkSame(r)
	})

	for _, entry := range entries {
		arg := structs.ConfigEntryRequest{
			Datacenter: "dc1",
			Op:         structs.ConfigEntryDelete,
			Entry:      entry,
		}

		var out structs.ConfigEntryDeleteResponse
		require.NoError(t, s1.RPC(context.Background(), "ConfigEntry.Delete", &arg, &out))
	}

	// Wait for the replica to converge.
	retry.Run(t, func(r *retry.R) {
		checkSame(r)
	})
}

func TestReplication_ConfigEntries_Namespaced_InfiniteLoop(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	testrpc.WaitForLeader(t, s1.RPC, "dc1")
	client := rpcClient(t, s1)
	defer client.Close()

	dir2, s2 := testServerWithConfig(t, func(c *Config) {
		c.Datacenter = "dc2"
		c.PrimaryDatacenter = "dc1"
		c.ConfigReplicationRate = 100
		c.ConfigReplicationBurst = 100
		c.ConfigReplicationApplyLimit = 1000000
	})
	testrpc.WaitForLeader(t, s2.RPC, "dc2")
	defer os.RemoveAll(dir2)
	defer s2.Shutdown()

	// Try to join.
	joinWAN(t, s2, s1)
	testrpc.WaitForLeader(t, s1.RPC, "dc1")
	testrpc.WaitForLeader(t, s1.RPC, "dc2")

	insertTestNamespaces(t, s1, "")

	// Wait for namespaces to replicate so our config entries aren't dropped
	// when the namespace replicator and config entry replicator race the wrong
	// way.
	waitForNamespaces(t, s1, s2)

	// Create 2 config entries with overlapping names in different namespaces.
	barEntry := &structs.ServiceConfigEntry{
		Kind: structs.ServiceDefaults,
		EnterpriseMeta: acl.EnterpriseMeta{
			Namespace: "bar",
		},
		Name:     "web",
		Protocol: "http",
	}
	{
		arg := structs.ConfigEntryRequest{
			Datacenter: "dc1",
			Op:         structs.ConfigEntryUpsert,
			Entry:      barEntry.Clone(),
		}

		out := false
		require.NoError(t, s1.RPC(context.Background(), "ConfigEntry.Apply", &arg, &out))
	}

	fooEntry := &structs.ServiceConfigEntry{
		Kind: structs.ServiceDefaults,
		EnterpriseMeta: acl.EnterpriseMeta{
			Namespace: "foo",
		},
		Name:     "web",
		Protocol: "tcp",
	}
	{
		arg := structs.ConfigEntryRequest{
			Datacenter: "dc1",
			Op:         structs.ConfigEntryUpsert,
			Entry:      fooEntry.Clone(),
		}

		out := false
		require.NoError(t, s1.RPC(context.Background(), "ConfigEntry.Apply", &arg, &out))
	}

	checkSame := func(t *retry.R) error {
		_, remote, err := s1.fsm.State().ConfigEntries(nil, structs.ReplicationEnterpriseMeta())
		require.NoError(t, err)
		_, local, err := s2.fsm.State().ConfigEntries(nil, structs.ReplicationEnterpriseMeta())
		require.NoError(t, err)

		require.Len(t, local, len(remote))
		for i, entry := range remote {
			require.Equal(t, entry.GetKind(), local[i].GetKind())
			require.Equal(t, entry.GetName(), local[i].GetName())

			require.Equal(t, entry.GetEnterpriseMeta(), local[i].GetEnterpriseMeta())
			require.Equal(t, entry.GetEnterpriseMeta(), local[i].GetEnterpriseMeta())

			require.Equal(t, entry.GetName(), local[i].GetName())
			require.Equal(t, entry.GetName(), local[i].GetName())

			// more validations
			switch entry.GetKind() {
			case structs.ServiceDefaults:
				localSvc, ok := local[i].(*structs.ServiceConfigEntry)
				require.True(t, ok)
				remoteSvc, ok := entry.(*structs.ServiceConfigEntry)
				require.True(t, ok)

				require.Equal(t, remoteSvc.Protocol, localSvc.Protocol)
			default:
				t.Fatalf("unexpected kind: %q", entry.GetKind())
			}
		}
		return nil
	}

	// Wait for the replica to converge.
	retry.Run(t, func(r *retry.R) {
		checkSame(r)
	})

	// NOTE: The natural memdb iteration order for config entries will put
	// bar/web ahead of foo/web

	// Delete bar/web, which should cause an infinite series of raft applies that
	// never converges in the secondary prior to CVE-2020-25201's correction.
	{
		arg := structs.ConfigEntryRequest{
			Datacenter: "dc1",
			Op:         structs.ConfigEntryDelete,
			Entry:      barEntry.Clone(),
		}

		var out structs.ConfigEntryDeleteResponse
		require.NoError(t, s1.RPC(context.Background(), "ConfigEntry.Delete", &arg, &out))
	}

	// Wait for the replica to converge.
	retry.Run(t, func(r *retry.R) {
		checkSame(r)
	})
}

func TestReplication_DisallowedConfigEntries(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	testrpc.WaitForLeader(t, s1.RPC, "dc1")
	client := rpcClient(t, s1)
	defer client.Close()

	dir2, s2 := testServerWithConfig(t, func(c *Config) {
		c.Datacenter = "dc2"
		c.PrimaryDatacenter = "dc1"
		c.ConfigReplicationRate = 100
		c.ConfigReplicationBurst = 100
		c.ConfigReplicationApplyLimit = 1000000
	})
	testrpc.WaitForLeader(t, s2.RPC, "dc2")
	defer os.RemoveAll(dir2)
	defer s2.Shutdown()

	// Try to join.
	joinWAN(t, s2, s1)
	testrpc.WaitForLeader(t, s1.RPC, "dc1")
	testrpc.WaitForLeader(t, s1.RPC, "dc2")

	args := []structs.ConfigEntryRequest{
		{
			Datacenter: "dc1",
			Op:         structs.ConfigEntryUpsert,
			Entry: &structs.ServiceConfigEntry{
				Kind:     structs.ServiceDefaults,
				Name:     "foo",
				Protocol: "http2",
			},
		},
		{
			Datacenter: "dc1",
			Op:         structs.ConfigEntryUpsert,
			Entry: &structs.ExportedServicesConfigEntry{
				Name: "default",
				Services: []structs.ExportedService{
					{
						Name: structs.WildcardSpecifier,
						Consumers: []structs.ServiceConsumer{
							{
								Partition: "non-default",
							},
						},
					},
				},
			},
		},
		{
			Datacenter: "dc1",
			Op:         structs.ConfigEntryUpsert,
			Entry: &structs.ProxyConfigEntry{
				Kind: structs.ProxyDefaults,
				Name: "global",
				Config: map[string]interface{}{
					"Protocol": "http",
				},
			},
		},
		{
			Datacenter: "dc1",
			Op:         structs.ConfigEntryUpsert,
			Entry: &structs.MeshConfigEntry{
				TransparentProxy: structs.TransparentProxyMeshConfig{
					MeshDestinationsOnly: true,
				},
			},
		},
	}
	for _, arg := range args {
		out := false
		require.NoError(t, s1.RPC(context.Background(), "ConfigEntry.Apply", &arg, &out))
	}

	retry.Run(t, func(r *retry.R) {
		_, local, err := s2.fsm.State().ConfigEntries(nil, structs.ReplicationEnterpriseMeta())
		require.NoError(r, err)
		require.Len(r, local, 3)

		localKinds := make([]string, 0)
		for _, entry := range local {
			localKinds = append(localKinds, entry.GetKind())
		}

		// Should have all inserted kinds except for partition-exports.
		expectKinds := []string{
			structs.ProxyDefaults, structs.ServiceDefaults, structs.MeshConfig,
		}
		require.ElementsMatch(r, expectKinds, localKinds)
	})
}

func waitForNamespaces(t *testing.T, servers ...*Server) {
	if len(servers) < 2 {
		return
	}

	retry.Run(t, func(t *retry.R) {
		_, first, err := servers[0].fsm.State().NamespaceList(nil, pbpartition.DefaultName)
		require.NoError(t, err)

		expect := len(first)

		for i := 1; i < len(servers); i++ {
			srv := servers[i]
			_, next, err := srv.fsm.State().NamespaceList(nil, pbpartition.DefaultName)
			require.NoError(t, err)
			require.Len(t, next, expect, "namespace count mismatch between %q (n=%d) and %q (n=%d)",
				servers[0].config.Datacenter, expect,
				srv.config.Datacenter, len(next))
		}
	})
}
