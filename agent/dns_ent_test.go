//go:build consulent
// +build consulent

package agent

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/consul/agent/consul"
	"github.com/hashicorp/consul/sdk/testutil/retry"
	"github.com/miekg/dns"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/testrpc"
)

func TestDNS_Enterprise_NamespacedServices(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	a := NewTestAgent(t, "")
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

	t.Run("default-namespace", func(t *testing.T) {
		m := new(dns.Msg)
		m.SetQuestion("db.service.consul.", dns.TypeSRV)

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

	t.Run("foo-namespace", func(t *testing.T) {
		questions := []string{
			"db.service.foo.dc1.consul.",
			"db.service.foo.ns.consul.",
		}
		for _, question := range questions {
			m := new(dns.Msg)

			m.SetQuestion(question, dns.TypeSRV)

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
	})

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
}

func TestDNS_Enterprise_PartitionedServices(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	a := NewTestAgent(t, "")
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

	t.Run("default-partition", func(t *testing.T) {
		m := new(dns.Msg)
		m.SetQuestion("db.service.consul.", dns.TypeSRV)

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

	t.Run("alpha-partition-foo-ns", func(t *testing.T) {
		questions := []string{
			"db.service.foo.ns.alpha.ap.dc1.dc.consul.",
			"db.service.foo.ns.alpha.ap.consul.",
		}
		for _, question := range questions {
			m := new(dns.Msg)
			m.SetQuestion(question, dns.TypeSRV)

			c := new(dns.Client)
			in, _, err := c.Exchange(m, a.DNSAddr())
			require.NoError(t, err)

			require.Len(t, in.Answer, 1, "zero valid records found for %q", question)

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
	})

	t.Run("alpha-partition-default-ns", func(t *testing.T) {
		questions := []string{
			"db.service.default.ns.alpha.ap.dc1.dc.consul.",
			"db.service.default.ns.alpha.ap.consul.",
			"db.service.alpha.ap.consul.",
		}
		invalidQuestions := []string{
			// Queries with both peer and dc are not supported.
			"db.service.alpha.ap.dc1.dc.ignore.peer.consul.",
		}
		for _, question := range questions {
			m := new(dns.Msg)
			m.SetQuestion(question, dns.TypeSRV)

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
		}
		for _, question := range invalidQuestions {
			m := new(dns.Msg)
			m.SetQuestion(question, dns.TypeA)

			c := new(dns.Client)
			in, _, err := c.Exchange(m, a.DNSAddr())
			require.Nil(t, err)
			require.Len(t, in.Answer, 0)
			require.Equal(t, dns.RcodeNameError, in.Rcode)
		}
	})
}

func TestDNS_VirtualIPLookup_NondefaultPartitions(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	a := StartTestAgent(t, TestAgent{HCL: ``, Overrides: `peering = { test_allow_peer_registrations = true }`})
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
}

func TestDNS_Enterprise_LookupNodeInOtherPartition(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	a := NewTestAgent(t, "")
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
}

func TestDNS_Enterprise_LookupNodeInSameNonDefaultPartition(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	// Create a server.
	server := NewTestAgent(t, "")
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
}

func TestDNS_Enterprise_NamespacedServices_PreferNamespace(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	a := NewTestAgent(t, `dns_config { prefer_namespace = true}`)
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

	a := StartTestAgent(t, TestAgent{HCL: ``, Overrides: `peering = { test_allow_peer_registrations = true }`})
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

	t.Run("srv-with-addr-reply", func(t *testing.T) {
		require.NoError(t, a.RPC(context.Background(), "Catalog.Register", makeReq(), &struct{}{}))
		q := dnsQuery(t, "web-proxy.service.foo.ns.peer1.peer.alpha.ap.consul.", dns.TypeSRV)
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

	t.Run("srv-with-node-reply", func(t *testing.T) {
		req := makeReq()
		// Clear service address to trigger node response
		req.Service.Address = ""
		require.NoError(t, a.RPC(context.Background(), "Catalog.Register", req, &struct{}{}))
		q := dnsQuery(t, "web-proxy.service.foo.ns.peer1.peer.alpha.ap.consul.", dns.TypeSRV)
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

	t.Run("srv-with-fqdn-reply", func(t *testing.T) {
		req := makeReq()
		// Set non-ip address to trigger external response
		req.Address = "localhost"
		req.Service.Address = ""
		require.NoError(t, a.RPC(context.Background(), "Catalog.Register", req, &struct{}{}))
		q := dnsQuery(t, "web-proxy.service.foo.ns.peer1.peer.alpha.ap.consul.", dns.TypeSRV)
		require.Len(t, q.Answer, 1)
		require.Len(t, q.Extra, 0)
		assertSRVRec(t, q.Answer[0], "localhost.", 12345)
	})

	t.Run("a-reply", func(t *testing.T) {
		require.NoError(t, a.RPC(context.Background(), "Catalog.Register", makeReq(), &struct{}{}))
		q := dnsQuery(t, "web-proxy.service.foo.ns.peer1.peer.alpha.ap.consul.", dns.TypeA)
		require.Len(t, q.Answer, 1)
		require.Len(t, q.Extra, 0)
		assertARec(t, q.Answer[0], "web-proxy.service.foo.ns.peer1.peer.alpha.ap.consul.", "199.0.0.1")
	})
}
