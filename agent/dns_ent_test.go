//go:build consulent
// +build consulent

package agent

import (
	"testing"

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
		require.NoError(t, a.RPC("Catalog.Register", args, &out))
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
		require.NoError(t, a.RPC("Catalog.Register", args, &out))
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
		m := new(dns.Msg)
		m.SetQuestion("db.service.foo.dc1.consul.", dns.TypeSRV)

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
		require.NoError(t, a.RPC("Catalog.Register", args, &out))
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
		require.NoError(t, a.RPC("Catalog.Register", args, &out))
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

	t.Run("alpha-partition", func(t *testing.T) {
		m := new(dns.Msg)
		m.SetQuestion("db.service.foo.ns.alpha.ap.dc1.dc.consul.", dns.TypeSRV)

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
	})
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
		require.NoError(t, a.RPC("Catalog.Register", args, &out))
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
		require.NoError(t, a.RPC("Catalog.Register", args, &out))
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
