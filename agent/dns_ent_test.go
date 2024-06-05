//go:build consulent

package agent

import (
	"context"
	"fmt"
	"testing"

	"github.com/miekg/dns"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/agent/consul"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/sdk/testutil/retry"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/testrpc"
)

func TestDNS_Enterprise_NamespacedServices(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	for name, experimentsHCL := range getVersionHCL(true) {
		t.Run(name, func(t *testing.T) {
			a := NewTestAgent(t, experimentsHCL)
			defer a.Shutdown()
			testrpc.WaitForTestAgent(t, a.RPC, "dc1")

			_, err := upsertTestNamespace(a.RPC, "", "dc1", "foo", nil)
			require.NoError(t, err)

			// Register a node with a service.
			{
				args := &structs.RegisterRequest{
					Datacenter: "dc1",
					Node:       "foo",
					Address:    "198.18.1.1",
					Service: &structs.NodeService{
						Service: "db",
						Port:    12345,
					},
				}

				var out struct{}
				require.NoError(t, a.RPC(context.Background(), "Catalog.Register", args, &out))
			}

			{
				args := &structs.RegisterRequest{
					Datacenter: "dc1",
					Node:       "foo",
					Address:    "198.18.1.1",
					Service: &structs.NodeService{
						Service:        "db",
						Address:        "198.18.1.3",
						Port:           54321,
						EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
					},
				}

				var out struct{}
				require.NoError(t, a.RPC(context.Background(), "Catalog.Register", args, &out))
			}

			// Register a sameness group in the same partition as the peer
			sg := structs.SamenessGroupConfigEntry{
				Name:               "sg1",
				IncludeLocal:       true,
				DefaultForFailover: true,
			}

			sgReq := structs.ConfigEntryRequest{
				Op:    structs.ConfigEntryUpsert,
				Entry: &sg,
			}

			out := false
			require.NoError(t, a.RPC(context.Background(), "ConfigEntry.Apply", &sgReq, &out))

			testCases := []struct {
				name string
				dns  string
			}{
				{
					name: "default-namespace",
					dns:  "db.service.consul.",
				},
				{
					name: "default-namespace-sg",
					dns:  "db.service.sg1.sg.consul.",
				},
			}
			for _, tc := range testCases {
				t.Run(tc.name, func(t *testing.T) {
					m := new(dns.Msg)
					m.SetQuestion(tc.dns, dns.TypeSRV)

					c := new(dns.Client)
					in, _, err := c.Exchange(m, a.DNSAddr())
					require.NoError(t, err)

					require.Len(t, in.Answer, 1)

					srvRec, ok := in.Answer[0].(*dns.SRV)
					require.True(t, ok, "Answer is not a SRV record: %T", in.Answer[0])
					require.Equal(t, uint16(12345), srvRec.Port)
					require.Equal(t, srvRec.Target, "foo.node.dc1.consul.")

					require.Len(t, in.Extra, 1)
					aRec, ok := in.Extra[0].(*dns.A)
					require.True(t, ok, "Extra is not an A record: %T", in.Extra[0])
					require.Equal(t, "foo.node.dc1.consul.", aRec.Hdr.Name)
					require.Equal(t, "198.18.1.1", aRec.A.String())
				})
			}

			testCases = []struct {
				name string
				dns  string
			}{
				{
					name: "foo-dc1",
					dns:  "db.service.foo.dc1.consul.",
				},
				{
					name: "foo-namespace",
					dns:  "db.service.foo.ns.consul.",
				},
				{
					name: "foo-namespace-sg",
					dns:  "db.service.sg1.sg.foo.ns.consul.",
				},
			}
			for _, tc := range testCases {
				t.Run(tc.name, func(t *testing.T) {
					m := new(dns.Msg)

					m.SetQuestion(tc.dns, dns.TypeSRV)

					c := new(dns.Client)
					in, _, err := c.Exchange(m, a.DNSAddr())
					require.NoError(t, err)

					require.Len(t, in.Answer, 1)

					srvRec, ok := in.Answer[0].(*dns.SRV)
					require.True(t, ok, "Answer is not a SRV record: %T", in.Answer[0])
					require.Equal(t, 54321, int(srvRec.Port))
					require.Equal(t, srvRec.Target, "c6120103.addr.dc1.consul.")

					require.Len(t, in.Extra, 1)
					aRec, ok := in.Extra[0].(*dns.A)
					require.True(t, ok, "Extra is not an A record: %T", in.Extra[0])
					require.Equal(t, "c6120103.addr.dc1.consul.", aRec.Hdr.Name)
					require.Equal(t, "198.18.1.3", aRec.A.String())
				})
			}

			t.Run("foo-ns-ptr", func(t *testing.T) {
				m := new(dns.Msg)
				m.SetQuestion("3.1.18.198.in-addr.arpa.", dns.TypePTR)

				c := new(dns.Client)
				in, _, err := c.Exchange(m, a.DNSAddr())
				require.NoError(t, err)

				require.Len(t, in.Answer, 1)
				ptrRec, ok := in.Answer[0].(*dns.PTR)
				require.True(t, ok, "Anser is not a PTR record: %T", in.Answer[0])
				require.Equal(t, "db.service.foo.dc1.consul.", ptrRec.Ptr)
			})
		})
	}
}

func TestDNS_Enterprise_PartitionedServices(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	for name, experimentsHCL := range getVersionHCL(true) {
		t.Run(name, func(t *testing.T) {
			a := NewTestAgent(t, experimentsHCL)
			defer a.Shutdown()
			testrpc.WaitForTestAgent(t, a.RPC, "dc1")

			_, err := upsertTestPartition(a.RPCClientPartitions(), "", "alpha", nil)
			require.NoError(t, err)

			_, err = upsertTestNamespaceInPartition(a.RPC, "", "dc1", "foo", "alpha", nil)
			require.NoError(t, err)

			// Register a node with a service.
			{
				args := &structs.RegisterRequest{
					Datacenter: "dc1",
					Node:       "foo",
					Address:    "198.18.1.1",
					Service: &structs.NodeService{
						Service: "db",
						Port:    12345,
					},
				}

				var out struct{}
				require.NoError(t, a.RPC(context.Background(), "Catalog.Register", args, &out))
			}

			{
				args := &structs.RegisterRequest{
					Datacenter: "dc1",
					Node:       "foo",
					Address:    "198.18.1.1",
					Service: &structs.NodeService{
						Service:        "db",
						Address:        "198.18.1.3",
						Port:           54321,
						EnterpriseMeta: acl.EnterpriseMeta{Partition: "alpha", Namespace: "foo"},
					},
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "alpha"},
				}

				var out struct{}
				require.NoError(t, a.RPC(context.Background(), "Catalog.Register", args, &out))
			}

			// Register a service "db" in partition "alpha", namespace "default"
			{
				args := &structs.RegisterRequest{
					Datacenter: "dc1",
					Node:       "foo",
					Address:    "198.18.1.1",
					Service: &structs.NodeService{
						Service:        "db",
						Address:        "198.18.1.5",
						Port:           33333,
						EnterpriseMeta: acl.EnterpriseMeta{Partition: "alpha"},
					},
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "alpha"},
				}

				var out struct{}
				require.NoError(t, a.RPC(context.Background(), "Catalog.Register", args, &out))
			}

			// Register a sameness group in the default partition
			sg := structs.SamenessGroupConfigEntry{
				Name:               "sg1",
				IncludeLocal:       true,
				DefaultForFailover: true,
			}

			sgReq := structs.ConfigEntryRequest{
				Op:    structs.ConfigEntryUpsert,
				Entry: &sg,
			}

			out := false
			require.NoError(t, a.RPC(context.Background(), "ConfigEntry.Apply", &sgReq, &out))

			// Register a sameness group in the alpha partition
			sgAlpha := structs.SamenessGroupConfigEntry{
				Name:               "sg1",
				IncludeLocal:       true,
				DefaultForFailover: true,
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "alpha",
				},
			}
			sgReq.Entry = &sgAlpha
			require.NoError(t, a.RPC(context.Background(), "ConfigEntry.Apply", &sgReq, &out))

			testCases := []struct {
				name string
				dns  string
			}{
				{
					name: "default-partition",
					dns:  "db.service.consul.",
				},
				{
					name: "default-partition-sg",
					dns:  "db.service.sg1.sg.consul.",
				},
			}
			for _, tc := range testCases {
				t.Run(tc.name, func(t *testing.T) {
					m := new(dns.Msg)
					m.SetQuestion(tc.dns, dns.TypeSRV)

					c := new(dns.Client)
					in, _, err := c.Exchange(m, a.DNSAddr())
					require.NoError(t, err)

					require.Len(t, in.Answer, 1)

					srvRec, ok := in.Answer[0].(*dns.SRV)
					require.True(t, ok, "Answer is not a SRV record: %T", in.Answer[0])
					require.Equal(t, uint16(12345), srvRec.Port)
					require.Equal(t, srvRec.Target, "foo.node.dc1.consul.")

					require.Len(t, in.Extra, 1)
					aRec, ok := in.Extra[0].(*dns.A)
					require.True(t, ok, "Extra is not an A record: %T", in.Extra[0])
					require.Equal(t, "foo.node.dc1.consul.", aRec.Hdr.Name)
					require.Equal(t, "198.18.1.1", aRec.A.String())
				})
			}

			testCases = []struct {
				name string
				dns  string
			}{
				{
					name: "alpha-partition-foo-ns-dc1",
					dns:  "db.service.foo.ns.alpha.ap.dc1.dc.consul.",
				},
				{
					name: "alpha-partition-foo-ns",
					dns:  "db.service.foo.ns.alpha.ap.consul.",
				},
				{
					name: "alpha-partition-foo-ns-sg",
					dns:  "db.service.foo.ns.alpha.ap.sg1.sg.consul.",
				},
			}
			for _, tc := range testCases {
				t.Run(tc.name, func(t *testing.T) {
					m := new(dns.Msg)
					m.SetQuestion(tc.dns, dns.TypeSRV)

					c := new(dns.Client)
					in, _, err := c.Exchange(m, a.DNSAddr())
					require.NoError(t, err)

					require.Len(t, in.Answer, 1, "zero valid records found for %q", tc.dns)

					srvRec, ok := in.Answer[0].(*dns.SRV)
					require.True(t, ok, "Answer is not a SRV record: %T", in.Answer[0])
					require.Equal(t, uint16(54321), srvRec.Port)
					require.Equal(t, srvRec.Target, "c6120103.addr.dc1.consul.")

					require.Len(t, in.Extra, 1)
					aRec, ok := in.Extra[0].(*dns.A)
					require.True(t, ok, "Extra is not an A record: %T", in.Extra[0])
					require.Equal(t, "c6120103.addr.dc1.consul.", aRec.Hdr.Name)
					require.Equal(t, "198.18.1.3", aRec.A.String())
				})
			}

			testCases = []struct {
				name string
				dns  string
			}{
				{
					name: "alpha-partition-default-ns-dc1",
					dns:  "db.service.default.ns.alpha.ap.dc1.dc.consul.",
				},
				{
					name: "alpha-partition-default-ns",
					dns:  "db.service.default.ns.alpha.ap.consul.",
				},
				{
					name: "alpha-partition",
					dns:  "db.service.alpha.ap.consul.",
				},
				{
					name: "alpha-partition-default-ns-sg",
					dns:  "db.service.sg1.sg.default.ns.alpha.ap.consul.",
				},
				{
					name: "alpha-partition-sg",
					dns:  "db.service.sg1.sg.alpha.ap.consul.",
				},
			}
			for _, tc := range testCases {
				t.Run(tc.name, func(t *testing.T) {
					m := new(dns.Msg)
					m.SetQuestion(tc.dns, dns.TypeSRV)

					c := new(dns.Client)
					in, _, err := c.Exchange(m, a.DNSAddr())
					require.NoError(t, err)

					require.Len(t, in.Answer, 1)

					srvRec, ok := in.Answer[0].(*dns.SRV)
					require.True(t, ok, "Answer is not a SRV record: %T", in.Answer[0])
					require.Equal(t, uint16(33333), srvRec.Port)
					require.Equal(t, srvRec.Target, "c6120105.addr.dc1.consul.")

					require.Len(t, in.Extra, 1)
					aRec, ok := in.Extra[0].(*dns.A)
					require.True(t, ok, "Extra is not an A record: %T", in.Extra[0])
					require.Equal(t, "c6120105.addr.dc1.consul.", aRec.Hdr.Name)
					require.Equal(t, "198.18.1.5", aRec.A.String())
				})
			}

			t.Run("invalid-dns", func(t *testing.T) {
				// Queries with both peer and dc are not supported.
				m := new(dns.Msg)
				m.SetQuestion("db.service.alpha.ap.dc1.dc.ignore.peer.consul.", dns.TypeA)

				c := new(dns.Client)
				in, _, err := c.Exchange(m, a.DNSAddr())
				require.Nil(t, err)
				require.Len(t, in.Answer, 0)
				require.Equal(t, dns.RcodeNameError, in.Rcode)
			})
		})
	}
}

func TestDNS_VirtualIPLookup_NondefaultPartitions(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	for name, experimentsHCL := range getVersionHCL(true) {
		t.Run(name, func(t *testing.T) {
			a := StartTestAgent(t, TestAgent{HCL: ``, Overrides: `peering = { test_allow_peer_registrations = true } ` + experimentsHCL})

			defer a.Shutdown()

			testrpc.WaitForLeader(t, a.RPC, "dc1")

			_, err := upsertTestPartition(a.RPCClientPartitions(), "", "alpha", nil)
			require.NoError(t, err)

			_, err = upsertTestNamespaceInPartition(a.RPC, "", "dc1", "foo", "alpha", nil)
			require.NoError(t, err)

			server, ok := a.delegate.(*consul.Server)
			require.True(t, ok)

			// The proxy service will not receive a virtual IP if the server is not assigning virtual IPs yet.
			retry.Run(t, func(r *retry.R) {
				_, entry, err := server.FSM().State().SystemMetadataGet(nil, structs.SystemMetadataVirtualIPsEnabled)
				require.NoError(r, err)
				require.NotNil(r, entry)
			})

			type testCase struct {
				name            string
				reg             *structs.RegisterRequest
				question        []string
				invalidQuestion []string
				expect          string
			}

			run := func(t *testing.T, tc testCase) {
				var out struct{}
				require.Nil(t, a.RPC(context.Background(), "Catalog.Register", tc.reg, &out))

				// Ensure these queries are successful
				for _, q := range tc.question {
					m := new(dns.Msg)
					m.SetQuestion(q, dns.TypeA)

					c := new(dns.Client)
					in, _, err := c.Exchange(m, a.DNSAddr())
					require.Nil(t, err)
					require.Len(t, in.Answer, 1)

					aRec, ok := in.Answer[0].(*dns.A)
					require.True(t, ok)
					require.Equal(t, tc.expect, aRec.A.String())
				}
				// Ensure these queries fail.
				for _, q := range tc.invalidQuestion {
					m := new(dns.Msg)
					m.SetQuestion(q, dns.TypeA)

					c := new(dns.Client)
					in, _, err := c.Exchange(m, a.DNSAddr())
					require.Nil(t, err)
					require.Len(t, in.Answer, 0)
					require.Equal(t, dns.RcodeNameError, in.Rcode)
				}
			}

			tt := []testCase{
				{
					name: "imported service non-default partition",
					reg: &structs.RegisterRequest{
						PeerName:   "frontend",
						Datacenter: "dc1",
						Node:       "foo",
						Address:    "127.0.0.55",
						Service: &structs.NodeService{
							PeerName: "frontend",
							Kind:     structs.ServiceKindConnectProxy,
							Service:  "web-proxy",
							Port:     12345,
							Proxy: structs.ConnectProxyConfig{
								DestinationServiceName: "db",
							},
							EnterpriseMeta: acl.EnterpriseMeta{Partition: "alpha"},
						},
						EnterpriseMeta: acl.EnterpriseMeta{Partition: "alpha"},
					},
					question: []string{
						"db.virtual.alpha.ap.frontend.peer.consul.",
						"db.virtual.default.ns.alpha.ap.frontend.peer.consul.",
					},
					expect: "240.0.0.1",
					invalidQuestion: []string{
						// Queries with both peer and dc are not supported.
						"db.virtual.frontend.peer.dc1.dc.consul.",
						"db.virtual.alpha.ap.frontend.peer.dc1.dc.consul.",
					},
				},
				{
					name: "imported service non-default partition, non-default ns",
					reg: &structs.RegisterRequest{
						PeerName:   "frontend",
						Datacenter: "dc1",
						Node:       "foo",
						Address:    "127.0.0.55",
						Service: &structs.NodeService{
							PeerName: "frontend",
							Kind:     structs.ServiceKindConnectProxy,
							Service:  "web-proxy",
							Port:     12345,
							Proxy: structs.ConnectProxyConfig{
								DestinationServiceName: "db",
							},
							EnterpriseMeta: acl.EnterpriseMeta{Partition: "alpha", Namespace: "foo"},
						},
						EnterpriseMeta: acl.EnterpriseMeta{Partition: "alpha", Namespace: "foo"},
					},
					question: []string{
						"db.virtual.foo.ns.alpha.ap.frontend.peer.consul.",
					},
					expect: "240.0.0.2",
					invalidQuestion: []string{
						// Queries with both peer and dc are not supported.
						"db.virtual.foo.ns.alpha.ap.frontend.peer.dc1.dc.consul.",
						"db.virtual.foo.ns.alpha.ap.dc1.dc.frontend.peer.consul.",
					},
				},
			}

			for _, tc := range tt {
				t.Run(tc.name, func(t *testing.T) {
					run(t, tc)
				})
			}
		})
	}
}

func TestDNS_Enterprise_LookupNodeInOtherPartition(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	for name, experimentsHCL := range getVersionHCL(true) {
		t.Run(name, func(t *testing.T) {
			a := NewTestAgent(t, experimentsHCL)

			defer a.Shutdown()
			testrpc.WaitForTestAgent(t, a.RPC, "dc1")

			_, err := upsertTestPartition(a.RPCClientPartitions(), "", "alpha", nil)
			require.NoError(t, err)

			_, err = upsertTestNamespaceInPartition(a.RPC, "", "dc1", "ns1", "alpha", nil)
			require.NoError(t, err)

			// Register a node.
			{
				args := &structs.RegisterRequest{
					Datacenter: "dc1",
					Node:       "node1",
					Address:    "127.0.0.5",
					NodeMeta: map[string]string{
						"key": "value",
					},
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "alpha"},
				}

				var out struct{}
				if err := a.RPC(context.Background(), "Catalog.Register", args, &out); err != nil {
					t.Fatalf("err: %v", err)
				}
			}

			t.Run("alpha-partition-specified", func(t *testing.T) {
				m := new(dns.Msg)
				m.SetQuestion("node1.node.alpha.ap.dc1.dc.consul.", dns.TypeANY)

				c := new(dns.Client)
				in, _, err := c.Exchange(m, a.DNSAddr())
				require.NoError(t, err)
				require.Len(t, in.Answer, 2)
				require.Len(t, in.Extra, 0)

				aRec, ok := in.Answer[0].(*dns.A)
				require.True(t, ok, "First answer is not an A record")
				require.Equal(t, "127.0.0.5", aRec.A.String())
				require.Equal(t, uint32(0), aRec.Hdr.Ttl)

				txt, ok := in.Answer[1].(*dns.TXT)
				require.True(t, ok, "Second answer is not a TXT record")
				require.Len(t, txt.Txt, 1)
				require.Equal(t, "key=value", txt.Txt[0])
			})

			t.Run("alpha-partition-specified-explicit-default-namespace", func(t *testing.T) {
				m := new(dns.Msg)
				m.SetQuestion("node1.node.default.ns.alpha.ap.dc1.dc.consul.", dns.TypeANY)

				c := new(dns.Client)
				in, _, err := c.Exchange(m, a.DNSAddr())
				require.NoError(t, err)
				require.Len(t, in.Answer, 2)
				require.Len(t, in.Extra, 0)

				aRec, ok := in.Answer[0].(*dns.A)
				require.True(t, ok, "First answer is not an A record")
				require.Equal(t, "127.0.0.5", aRec.A.String())
				require.Equal(t, uint32(0), aRec.Hdr.Ttl)

				txt, ok := in.Answer[1].(*dns.TXT)
				require.True(t, ok, "Second answer is not a TXT record")
				require.Len(t, txt.Txt, 1)
				require.Equal(t, "key=value", txt.Txt[0])
			})

			// Query invalid with a namespace included in the path (since nodes aren't namespace scoped)
			t.Run("alpha-partition-specified-and-irrelevant-namespace", func(t *testing.T) {
				m := new(dns.Msg)
				m.SetQuestion("node1.node.ns1.ns.alpha.ap.dc1.dc.consul.", dns.TypeANY)

				c := new(dns.Client)
				in, _, err := c.Exchange(m, a.DNSAddr())
				require.NoError(t, err)
				require.Len(t, in.Answer, 0)
				require.Len(t, in.Extra, 0)
			})
		})
	}
}

func TestDNS_Enterprise_LookupNodeInSameNonDefaultPartition(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	for name, experimentsHCL := range getVersionHCL(true) {
		t.Run(name, func(t *testing.T) {
			// Create a server.
			server := NewTestAgent(t, experimentsHCL)
			defer server.Shutdown()
			testrpc.WaitForTestAgent(t, server.RPC, "dc1")

			_, err := upsertTestPartition(server.RPCClientPartitions(), "", "alpha", nil)
			require.NoError(t, err)

			// Create a client in the 'alpha' partition
			entMeta := acl.EnterpriseMeta{Partition: "alpha"}
			clientInNonDefaultPartition := NewTestAgent(t, `
	  partition = "alpha"
	  bootstrap = false
	  server = false
	`)
			defer clientInNonDefaultPartition.Shutdown()
			addr := fmt.Sprintf("127.0.0.1:%d", server.Config.SerfPortLAN)
			_, err = clientInNonDefaultPartition.Agent.JoinLAN([]string{addr}, &entMeta)
			require.NoError(t, err)
			testrpc.WaitForTestAgent(t, clientInNonDefaultPartition.RPC, "dc1")

			//Register a node1, also in the 'alpha' partition.
			{
				args := &structs.RegisterRequest{
					Datacenter: "dc1",
					Node:       "node1",
					Address:    "127.0.0.1",
					NodeMeta: map[string]string{
						"key": "value",
					},
					EnterpriseMeta: entMeta,
				}

				var out struct{}
				if err := server.RPC(context.Background(), "Catalog.Register", args, &out); err != nil {
					t.Fatalf("err: %v", err)
				}
			}

			// Query the client agent in the 'alpha' partition, without specifying partition.
			// Should return a valid response.
			m := new(dns.Msg)
			m.SetQuestion("node1.node.consul.", dns.TypeANY)

			c := new(dns.Client)
			in, _, err := c.Exchange(m, clientInNonDefaultPartition.DNSAddr())
			require.NoError(t, err)
			require.Len(t, in.Answer, 2)
			require.Empty(t, in.Extra)

			aRec, ok := in.Answer[0].(*dns.A)
			require.True(t, ok, "First answer is not an A record")
			require.Equal(t, "127.0.0.1", aRec.A.String())
			require.Equal(t, uint32(0), aRec.Hdr.Ttl)

			txt, ok := in.Answer[1].(*dns.TXT)
			require.True(t, ok, "Second answer is not a TXT record")
			require.Len(t, txt.Txt, 1)
			require.Equal(t, "key=value", txt.Txt[0])

			// Query the server (which is in the default partition). Should return empty response.
			m = new(dns.Msg)
			m.SetQuestion("node1.node.consul.", dns.TypeANY)

			c = new(dns.Client)
			in, _, err = c.Exchange(m, server.DNSAddr())
			require.NoError(t, err)
			require.Empty(t, in.Answer)
			require.Empty(t, in.Extra)
		})
	}
}

// Test that sameness group queries against non-default partitions
// work without the admin partition being specified as it should default to the local partition.
func TestDNS_Enterprise_SamenessLocalPartitionDefaulting(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	for name, experimentsHCL := range getVersionHCL(true) {
		t.Run(name, func(t *testing.T) {
			// Create a server.
			server := NewTestAgent(t, experimentsHCL)
			defer server.Shutdown()
			testrpc.WaitForTestAgent(t, server.RPC, "dc1")

			_, err := upsertTestPartition(server.RPCClientPartitions(), "", "alpha", nil)
			require.NoError(t, err)

			// Create a client in the 'alpha' partition. This is the client we'll make our DNS requests against.
			entMeta := acl.EnterpriseMeta{Partition: "alpha"}
			clientInNonDefaultPartition := NewTestAgent(t, `
	  partition = "alpha"
	  bootstrap = false
	  server = false
	`)
			defer clientInNonDefaultPartition.Shutdown()
			addr := fmt.Sprintf("127.0.0.1:%d", server.Config.SerfPortLAN)
			_, err = clientInNonDefaultPartition.Agent.JoinLAN([]string{addr}, &entMeta)
			require.NoError(t, err)
			testrpc.WaitForTestAgent(t, clientInNonDefaultPartition.RPC, "dc1")

			// Register a service with the alpha partition.
			partitionServiceIP := "199.0.0.3"
			partitionPort := 54322
			partitionReq := &structs.RegisterRequest{
				Datacenter: "dc1",
				Node:       "foo",
				Address:    "198.18.1.3",
				Service: &structs.NodeService{
					Service:        "web",
					Address:        partitionServiceIP,
					Port:           partitionPort,
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "alpha"},
				},
				EnterpriseMeta: acl.EnterpriseMeta{Partition: "alpha"},
			}
			require.NoError(t, server.RPC(context.Background(), "Catalog.Register", &partitionReq, &struct{}{}))

			// Register a sameness group with the alpha partition
			sg := structs.SamenessGroupConfigEntry{
				Name:               "sg1",
				IncludeLocal:       true,
				DefaultForFailover: true,
				Members: []structs.SamenessGroupMember{
					{
						Peer: "alpha",
					},
				},
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "alpha",
				},
			}
			sgReq := structs.ConfigEntryRequest{
				Op:    structs.ConfigEntryUpsert,
				Entry: &sg,
			}
			var resp bool
			require.NoError(t, server.RPC(context.Background(), "ConfigEntry.Apply", &sgReq, &resp))

			m := new(dns.Msg)
			// Query does not include partition name, should be defaulted to alpha since query is against alpha client.
			m.SetQuestion("web.service.sg1.sg.consul.", dns.TypeSRV)

			c := new(dns.Client)
			reply, _, err := c.Exchange(m, clientInNonDefaultPartition.DNSAddr())
			require.NoError(t, err)
			require.Len(t, reply.Answer, 1)
			require.Len(t, reply.Extra, 1)

			answer := reply.Answer[0]
			srvRec, ok := answer.(*dns.SRV)
			require.True(t, ok, "Answer is not a SRV record: %T", answer)
			require.Equal(t, uint16(54322), srvRec.Port)

			extra := reply.Extra[0]
			aRec, ok := extra.(*dns.A)
			require.True(t, ok, "Extra is not an A record: %T", extra)
			require.Equal(t, partitionServiceIP, aRec.A.String())
		})
	}
}

// NOTE: This test is not valid for the v2 DNS implementation.
// PreferNamespace has been deprecated since Consul 1.11
func TestDNS_Enterprise_NamespacedServices_PreferNamespace(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	a := NewTestAgent(t, `
		dns_config { prefer_namespace = true} 
		experiments = ["v1dns"]
	`)
	defer a.Shutdown()
	testrpc.WaitForTestAgent(t, a.RPC, "dc1")

	_, err := upsertTestNamespace(a.RPC, "", "dc1", "foo", nil)
	require.NoError(t, err)

	// Register a node with a service.
	{
		args := &structs.RegisterRequest{
			Datacenter: "dc1",
			Node:       "foo",
			Address:    "198.18.1.1",
			Service: &structs.NodeService{
				Service: "db",
				Port:    12345,
			},
		}

		var out struct{}
		require.NoError(t, a.RPC(context.Background(), "Catalog.Register", args, &out))
	}

	{
		args := &structs.RegisterRequest{
			Datacenter: "dc1",
			Node:       "foo",
			Address:    "198.18.1.1",
			Service: &structs.NodeService{
				Service:        "db",
				Address:        "198.18.1.3",
				Port:           54321,
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			},
		}

		var out struct{}
		require.NoError(t, a.RPC(context.Background(), "Catalog.Register", args, &out))
	}

	m := new(dns.Msg)
	m.SetQuestion("db.service.foo.consul.", dns.TypeSRV)

	c := new(dns.Client)
	in, _, err := c.Exchange(m, a.DNSAddr())
	require.NoError(t, err)

	require.Len(t, in.Answer, 1)

	srvRec, ok := in.Answer[0].(*dns.SRV)
	require.True(t, ok, "Answer is not a SRV record: %T", in.Answer[0])
	require.Equal(t, uint16(54321), srvRec.Port)
	require.Equal(t, srvRec.Target, "c6120103.addr.dc1.consul.")

	require.Len(t, in.Extra, 1)
	aRec, ok := in.Extra[0].(*dns.A)
	require.True(t, ok, "Extra is not an A record: %T", in.Extra[0])
	require.Equal(t, "c6120103.addr.dc1.consul.", aRec.Hdr.Name)
	require.Equal(t, "198.18.1.3", aRec.A.String())

}

func TestDNS_Enterprise_PeeredServices(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	for name, experimentsHCL := range getVersionHCL(true) {
		t.Run(name, func(t *testing.T) {
			a := StartTestAgent(t, TestAgent{HCL: ``, Overrides: `peering = { test_allow_peer_registrations = true } ` + experimentsHCL})
			defer a.Shutdown()
			testrpc.WaitForTestAgent(t, a.RPC, "dc1")

			_, err := upsertTestPartition(a.RPCClientPartitions(), "", "alpha", nil)
			require.NoError(t, err)

			// Register a peer service in partition "alpha"
			makeReq := func() *structs.RegisterRequest {
				return &structs.RegisterRequest{
					PeerName:   "peer1",
					Datacenter: "dc1",
					Node:       "peernode1",
					Address:    "198.18.1.1",
					Service: &structs.NodeService{
						PeerName: "peer1",
						Kind:     structs.ServiceKindConnectProxy,
						Service:  "web-proxy",
						Address:  "199.0.0.1",
						Port:     12345,
						Proxy: structs.ConnectProxyConfig{
							DestinationServiceName: "peer-web",
						},
						EnterpriseMeta: acl.EnterpriseMeta{Partition: "alpha", Namespace: "foo"},
					},
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "alpha", Namespace: "foo"},
				}
			}

			dnsQuery := func(t *testing.T, question string, typ uint16) *dns.Msg {
				m := new(dns.Msg)
				m.SetQuestion(question, typ)

				c := new(dns.Client)
				reply, _, err := c.Exchange(m, a.DNSAddr())
				require.NoError(t, err)
				require.Len(t, reply.Answer, 1, "zero valid records found for %q", question)
				return reply
			}

			assertARec := func(t *testing.T, rec dns.RR, expectName, expectIP string) {
				aRec, ok := rec.(*dns.A)
				require.True(t, ok, "Extra is not an A record: %T", rec)
				require.Equal(t, expectName, aRec.Hdr.Name)
				require.Equal(t, expectIP, aRec.A.String())
			}

			assertSRVRec := func(t *testing.T, rec dns.RR, expectName string, expectPort uint16) {
				srvRec, ok := rec.(*dns.SRV)
				require.True(t, ok, "Answer is not a SRV record: %T", rec)
				require.Equal(t, expectName, srvRec.Target)
				require.Equal(t, expectPort, srvRec.Port)
			}

			// Register a sameness group in the same partition as the peer
			sg := structs.SamenessGroupConfigEntry{
				Name:               "sg1",
				IncludeLocal:       true,
				DefaultForFailover: true,
				Members: []structs.SamenessGroupMember{
					{
						Peer: "peer1",
					},
				},
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "alpha",
				},
			}

			sgReq := structs.ConfigEntryRequest{
				Op:    structs.ConfigEntryUpsert,
				Entry: &sg,
			}

			out := false
			require.NoError(t, a.RPC(context.Background(), "ConfigEntry.Apply", &sgReq, &out))

			dnsPath := "web-proxy.service.foo.ns.peer1.peer.alpha.ap.consul."
			dnsPathSg := "web-proxy.service.foo.ns.sg1.sg.alpha.ap.consul."
			testCases := []struct {
				name string
				dns  string
			}{
				{
					name: "srv-with-addr-reply",
					dns:  dnsPath,
				},
				{
					name: "srv-with-addr-reply-sg",
					dns:  dnsPathSg,
				},
			}
			for _, tc := range testCases {
				t.Run(tc.name, func(t *testing.T) {
					require.NoError(t, a.RPC(context.Background(), "Catalog.Register", makeReq(), &struct{}{}))
					q := dnsQuery(t, tc.dns, dns.TypeSRV)
					require.Len(t, q.Answer, 1)
					require.Len(t, q.Extra, 1)

					addr := "c7000001.addr.consul."
					assertSRVRec(t, q.Answer[0], addr, 12345)
					assertARec(t, q.Extra[0], addr, "199.0.0.1")

					// Query the addr to make sure it's also valid.
					q = dnsQuery(t, addr, dns.TypeA)
					require.Len(t, q.Answer, 1)
					require.Len(t, q.Extra, 0)
					assertARec(t, q.Answer[0], addr, "199.0.0.1")
				})
			}

			testCases = []struct {
				name string
				dns  string
			}{
				{
					name: "srv-with-node-reply",
					dns:  dnsPath,
				},
				{
					name: "srv-with-node-reply-sg",
					dns:  dnsPathSg,
				},
			}
			for _, tc := range testCases {
				t.Run(tc.name, func(t *testing.T) {
					req := makeReq()
					// Clear service address to trigger node response
					req.Service.Address = ""
					require.NoError(t, a.RPC(context.Background(), "Catalog.Register", req, &struct{}{}))
					q := dnsQuery(t, tc.dns, dns.TypeSRV)
					require.Len(t, q.Answer, 1)
					require.Len(t, q.Extra, 1)

					nodeName := "peernode1.node.peer1.peer.alpha.ap.consul."
					assertSRVRec(t, q.Answer[0], nodeName, 12345)
					assertARec(t, q.Extra[0], nodeName, "198.18.1.1")

					// Query the node to make sure it's also valid.
					q = dnsQuery(t, nodeName, dns.TypeA)
					require.Len(t, q.Answer, 1)
					require.Len(t, q.Extra, 0)
					assertARec(t, q.Answer[0], nodeName, "198.18.1.1")
				})
			}

			testCases = []struct {
				name string
				dns  string
			}{
				{
					name: "srv-with-fqdn-reply",
					dns:  dnsPath,
				},
				{
					name: "srv-with-fqdn-reply-sg",
					dns:  dnsPathSg,
				},
			}
			for _, tc := range testCases {
				t.Run(tc.name, func(t *testing.T) {
					req := makeReq()
					// Set non-ip address to trigger external response
					req.Address = "localhost"
					req.Service.Address = ""
					require.NoError(t, a.RPC(context.Background(), "Catalog.Register", req, &struct{}{}))
					q := dnsQuery(t, tc.dns, dns.TypeSRV)
					require.Len(t, q.Answer, 1)
					require.Len(t, q.Extra, 0)
					assertSRVRec(t, q.Answer[0], "localhost.", 12345)
				})
			}

			testCases = []struct {
				name string
				dns  string
			}{
				{
					name: "a-reply",
					dns:  dnsPath,
				},
				{
					name: "a-reply-sg",
					dns:  dnsPathSg,
				},
			}
			for _, tc := range testCases {
				t.Run(tc.name, func(t *testing.T) {
					require.NoError(t, a.RPC(context.Background(), "Catalog.Register", makeReq(), &struct{}{}))
					q := dnsQuery(t, tc.dns, dns.TypeA)
					require.Len(t, q.Answer, 1)
					require.Len(t, q.Extra, 0)
					assertARec(t, q.Answer[0], tc.dns, "199.0.0.1")
				})
			}
		})
	}
}

func TestDNS_SamenessFailover(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	for name, experimentsHCL := range getVersionHCL(true) {
		t.Run(name, func(t *testing.T) {
			a := StartTestAgent(t, TestAgent{HCL: ``, Overrides: `peering = { test_allow_peer_registrations = true } ` + experimentsHCL})
			defer a.Shutdown()
			testrpc.WaitForTestAgent(t, a.RPC, "dc1")

			_, err := upsertTestPartition(a.RPCClientPartitions(), "", "alpha", nil)
			require.NoError(t, err)

			// Register a peer service in partition "alpha"
			defaultServiceIP := "199.0.0.1"
			defaultPort := 54321
			defaultReq := &structs.RegisterRequest{
				Datacenter: "dc1",
				Node:       "foo",
				Address:    "198.18.1.1",
				Service: &structs.NodeService{
					Service: "web-proxy",
					Address: defaultServiceIP,
					Port:    defaultPort,
				},
				Check: &structs.HealthCheck{
					Name:      "manual-health-check",
					Status:    api.HealthPassing,
					ServiceID: "web-proxy",
				},
			}

			peerServiceIP := "199.0.0.2"
			peerPort := 12345
			peerReq := &structs.RegisterRequest{
				PeerName:   "peer1",
				Datacenter: "dc1",
				Node:       "peernode1",
				Address:    "198.18.1.2",
				Service: &structs.NodeService{
					PeerName: "peer1",
					Kind:     structs.ServiceKindConnectProxy,
					Service:  "web-proxy",
					Address:  peerServiceIP,
					Port:     peerPort,
					Proxy: structs.ConnectProxyConfig{
						DestinationServiceName: "peer-web",
					},
				},
				Check: &structs.HealthCheck{
					Name:      "manual-health-check",
					Status:    api.HealthPassing,
					ServiceID: "web-proxy",
				},
			}

			partitionServiceIP := "199.0.0.3"
			partitionPort := 54322
			partitionReq := &structs.RegisterRequest{
				Datacenter: "dc1",
				Node:       "foo",
				Address:    "198.18.1.3",
				Service: &structs.NodeService{
					Service:        "web-proxy",
					Address:        partitionServiceIP,
					Port:           partitionPort,
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "alpha"},
				},
				EnterpriseMeta: acl.EnterpriseMeta{Partition: "alpha"},
				Check: &structs.HealthCheck{
					Name:           "manual-health-check",
					Status:         api.HealthPassing,
					ServiceID:      "web-proxy",
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "alpha"},
				},
			}

			dnsQuery := func(t *testing.T, question string, typ uint16) *dns.Msg {
				m := new(dns.Msg)
				m.SetQuestion(question, typ)

				c := new(dns.Client)
				reply, _, err := c.Exchange(m, a.DNSAddr())
				require.NoError(t, err)
				require.Len(t, reply.Answer, 1, "zero valid records found for %q", question)
				return reply
			}

			assertARec := func(t *testing.T, rec dns.RR, expectName, expectIP string) {
				aRec, ok := rec.(*dns.A)
				assert.True(t, ok, "Extra is not an A record: %T", rec)
				assert.Equal(t, expectName, aRec.Hdr.Name)
				assert.Equal(t, expectIP, aRec.A.String())
			}

			assertSRVRec := func(t *testing.T, rec dns.RR, expectName string, expectPort uint16) {
				srvRec, ok := rec.(*dns.SRV)
				assert.True(t, ok, "Answer is not a SRV record: %T", rec)
				assert.Equal(t, expectName, srvRec.Target)
				assert.Equal(t, expectPort, srvRec.Port)
			}

			// Register a sameness group in the same partition as the peer
			sg := structs.SamenessGroupConfigEntry{
				Name:               "sg1",
				IncludeLocal:       true,
				DefaultForFailover: false, // will start disabled and then will get enabled in later steps of the test.
				Members: []structs.SamenessGroupMember{
					{
						Peer: "peer1",
					},
					{
						Partition: "alpha",
					},
				},
			}

			sgReq := structs.ConfigEntryRequest{
				Op:    structs.ConfigEntryUpsert,
				Entry: &sg,
			}
			out := false
			dnsPathSg := "web-proxy.service.sg1.sg.consul."

			// Register everything
			require.NoError(t, a.RPC(context.Background(), "ConfigEntry.Apply", &sgReq, &out))
			require.NoError(t, a.RPC(context.Background(), "Catalog.Register", &peerReq, &struct{}{}))
			require.NoError(t, a.RPC(context.Background(), "Catalog.Register", &defaultReq, &struct{}{}))
			require.NoError(t, a.RPC(context.Background(), "Catalog.Register", &partitionReq, &struct{}{}))

			assertDNSQuery := func(t *testing.T, addr string, expectedIP string, expectedPort int) {
				q := dnsQuery(t, dnsPathSg, dns.TypeSRV)
				require.Len(t, q.Answer, 1)
				require.Len(t, q.Extra, 1)

				assertSRVRec(t, q.Answer[0], addr, uint16(expectedPort))
				assertARec(t, q.Extra[0], addr, expectedIP)

				// Query the addr to make sure it's also valid.
				q = dnsQuery(t, addr, dns.TypeA)
				require.Len(t, q.Answer, 1)
				require.Len(t, q.Extra, 0)
				assertARec(t, q.Answer[0], addr, expectedIP)
			}

			t.Run("sg-query-errors-when-sameness-group-name-does-not-exist", func(t *testing.T) {
				m := new(dns.Msg)
				m.SetQuestion("web-proxy.service.non-existent.sg.consul.", dns.TypeSRV)
				c := new(dns.Client)
				reply, _, _ := c.Exchange(m, a.DNSAddr())
				require.Equal(t, dns.RcodeNameError, reply.MsgHdr.Rcode)
				require.Len(t, reply.Answer, 0)
			})

			t.Run("sg-query-errors-when-sameness-group-exists-in-another-partition", func(t *testing.T) {
				m := new(dns.Msg)
				m.SetQuestion("web-proxy.service.sg1.sg.alpha.ap.consul.", dns.TypeSRV)
				c := new(dns.Client)
				reply, _, _ := c.Exchange(m, a.DNSAddr())
				require.Equal(t, dns.RcodeNameError, reply.MsgHdr.Rcode)
				require.Len(t, reply.Answer, 0)
			})

			t.Run("sg-query-errors-with-false-default-for-failover", func(t *testing.T) {
				m := new(dns.Msg)
				m.SetQuestion(dnsPathSg, dns.TypeSRV)
				c := new(dns.Client)
				reply, _, _ := c.Exchange(m, a.DNSAddr())
				require.Equal(t, dns.RcodeNameError, reply.MsgHdr.Rcode)
				require.Len(t, reply.Answer, 0)

				// now that it has failed enable DefaultForFailover for other steps
				sg.DefaultForFailover = true
				require.NoError(t, a.RPC(context.Background(), "ConfigEntry.Apply", &sgReq, &out))

			})

			t.Run("default-service", func(t *testing.T) {
				assertDNSQuery(t, "c7000001.addr.dc1.consul.", defaultServiceIP, defaultPort)
			})
			t.Run("failover-to-peer-service", func(t *testing.T) {
				// Set the health to critical on default so we fail over to peer
				setHealthEnt(t, a, *defaultReq, api.HealthCritical)
				checkHealthStatus(t, a, *defaultReq, "", api.HealthCritical)
				assertDNSQuery(t, "c7000002.addr.consul.", peerServiceIP, peerPort)
			})
			t.Run("failover-to-partition", func(t *testing.T) {
				// Set the health to critical on peer so we fail over to partition
				setHealthEnt(t, a, *peerReq, api.HealthCritical)
				checkHealthStatus(t, a, *peerReq, "peer1", api.HealthCritical)
				assertDNSQuery(t, "c7000003.addr.dc1.consul.", partitionServiceIP, partitionPort)
			})
		})
	}
}

func TestDNS_parseSameness(t *testing.T) {
	testCases := []struct {
		name                  string
		labels                []string
		isOk                  bool
		expectedQuerySameness querySameness
		localEntMeta          acl.EnterpriseMeta
	}{
		{
			name:   "sg only",
			labels: []string{"group1", "sg"},
			isOk:   true,
			expectedQuerySameness: querySameness{
				sg: "group1",
			},
		},
		{
			name:         "sg only different local partition",
			labels:       []string{"group1", "sg"},
			isOk:         true,
			localEntMeta: acl.EnterpriseMeta{Partition: "ap1"},
			expectedQuerySameness: querySameness{
				sg: "group1",
				ap: "ap1",
			},
		},
		{
			name:   "sg and ns",
			labels: []string{"group1", "sg", "ns1", "ns"},
			isOk:   true,
			expectedQuerySameness: querySameness{
				sg: "group1",
				ns: "ns1",
			},
		},
		{
			name:   "sg ns and ap",
			labels: []string{"group1", "sg", "ns1", "ns", "ap1", "ap"},
			isOk:   true,
			expectedQuerySameness: querySameness{
				sg: "group1",
				ns: "ns1",
				ap: "ap1",
			},
		},
		{
			name:                  "no sg",
			labels:                []string{"ns1", "ns", "ap1", "ap"},
			isOk:                  false,
			expectedQuerySameness: querySameness{},
		},
		{
			name:                  "two params",
			labels:                []string{"ns1", "ap1"},
			isOk:                  false,
			expectedQuerySameness: querySameness{},
		},
		{
			name:                  "invalid sg wrong field",
			labels:                []string{"group1", "sg", "fake", "fake"},
			isOk:                  false,
			expectedQuerySameness: querySameness{},
		},
		{
			name:                  "invalid sg with dc",
			labels:                []string{"group1", "sg", "dc1", "dc"},
			isOk:                  false,
			expectedQuerySameness: querySameness{},
		},
		{
			name:                  "invalid sg with peer",
			labels:                []string{"group1", "sg", "peer1", "peer"},
			isOk:                  false,
			expectedQuerySameness: querySameness{},
		},
		{
			name:                  "not an sg case if greater than 6 fields",
			labels:                []string{"group1", "sg", "peer1", "peer", "ns1", "ns", "ap1", "ap"},
			isOk:                  false,
			expectedQuerySameness: querySameness{},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			d := DNSServer{defaultEnterpriseMeta: tc.localEntMeta}
			sg, ok := d.parseSameness(tc.labels)
			assert.Equal(t, tc.isOk, ok)
			assert.EqualValues(t, tc.expectedQuerySameness, sg)
		})
	}
}

func setHealthEnt(t *testing.T, agent *TestAgent, originalReq structs.RegisterRequest, healthStatus string) {
	originalReq.Check = &structs.HealthCheck{
		Name:           "manual-health-check",
		Status:         healthStatus,
		ServiceID:      originalReq.Service.Service,
		EnterpriseMeta: originalReq.Service.EnterpriseMeta,
	}

	require.NoError(t, agent.RPC(context.Background(), "Catalog.Register", &originalReq, &struct{}{}))
}

func checkHealthStatus(t *testing.T, agent *TestAgent, originalReq structs.RegisterRequest, peerName string, expectedHealthStatus string) {
	chkReq := structs.ServiceSpecificRequest{
		ServiceName:    originalReq.Service.Service,
		EnterpriseMeta: originalReq.Service.EnterpriseMeta,
		PeerName:       peerName,
	}

	var checks structs.IndexedCheckServiceNodes
	retry.Run(t, func(r *retry.R) {
		require.NoError(r, agent.RPC(context.Background(), "Health.ServiceNodes", &chkReq, &checks))

		if len(checks.Nodes) != 0 && len(checks.Nodes[0].Checks) != 0 {
			require.Equal(r, expectedHealthStatus, checks.Nodes[0].Checks[0].Status)
		} else {
			r.FailNow()
		}
	})
}

func getTestCasesParseLocality() []testCaseParseLocality {
	defaultEntMeta := acl.EnterpriseMeta{
		Namespace: "default-ns",
		Partition: "default-ap",
	}

	testCases := []testCaseParseLocality{
		{
			name:                "test [.<namespace>.ns][.<partition>.ap][.<datacenter>.dc]",
			labels:              []string{"test-ns", "ns", "test-ap", "ap", "test-dc", "dc"},
			defaultEntMeta:      defaultEntMeta,
			enterpriseDNSConfig: enterpriseDNSConfig{},
			expectedResult: queryLocality{
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: "test-ns",
					Partition: "test-ap",
				},
				datacenter: "test-dc",
			},
			expectedOK: true,
		},
		{
			name:                "test <namespace>.<datacenter>",
			labels:              []string{"test-ns", "test-dc"},
			defaultEntMeta:      defaultEntMeta,
			enterpriseDNSConfig: enterpriseDNSConfig{},
			expectedResult: queryLocality{
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "default-ap",
					Namespace: "test-ns",
				},
				peerOrDatacenter: "test-dc",
			},
			expectedOK: true,
		},
		{
			name:                "test [.<namespace>.ns][.<partition>.ap][.<peer>.peer]",
			labels:              []string{"test-ns", "ns", "test-ap", "ap", "test-peer", "peer"},
			defaultEntMeta:      defaultEntMeta,
			enterpriseDNSConfig: enterpriseDNSConfig{},
			expectedResult: queryLocality{
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: "test-ns",
					Partition: "test-ap",
				},
				peer: "test-peer",
			},
			expectedOK: true,
		},
		{
			name:           "test 1 label with preferNamespace",
			labels:         []string{"test-ns"},
			defaultEntMeta: defaultEntMeta,
			enterpriseDNSConfig: enterpriseDNSConfig{
				PreferNamespace: true,
			},
			expectedResult: queryLocality{
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "default-ap",
					Namespace: "test-ns",
				},
			},
			expectedOK: true,
		},
		{
			name:           "test 1 label without preferNamespace",
			labels:         []string{"test-dc"},
			defaultEntMeta: defaultEntMeta,
			enterpriseDNSConfig: enterpriseDNSConfig{
				PreferNamespace: false,
			},
			expectedResult: queryLocality{
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "default-ap",
					Namespace: "default-ns",
				},
				peerOrDatacenter: "test-dc",
			},
			expectedOK: true,
		},
		{
			name:                "test 0 labels returns default meta",
			labels:              []string{},
			defaultEntMeta:      defaultEntMeta,
			enterpriseDNSConfig: enterpriseDNSConfig{},
			expectedResult: queryLocality{
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: "default-ns",
					Partition: "default-ap",
				},
			},
			expectedOK: true,
		},

		{
			name:                "test 3 labels returns not found",
			labels:              []string{"test-dc", "dc", "test-blah"},
			defaultEntMeta:      defaultEntMeta,
			enterpriseDNSConfig: enterpriseDNSConfig{},
			expectedResult:      queryLocality{},
			expectedOK:          false,
		},
	}
	return testCases
}
