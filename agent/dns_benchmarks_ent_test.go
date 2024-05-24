//go:build consulent

package agent

import (
	"context"
	"flag"
	"testing"
	"time"

	"github.com/miekg/dns"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/consul"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/sdk/testutil/retry"
	"github.com/hashicorp/consul/testrpc"
)

var dnsv1p5 = flag.Bool("use-dns-1p5", false, "use the 1.5 DNS Server Implementation")

// BenchmarkDNS is based off of TestDNS_ServiceLookup. It is used to benchmark the DNS server frontend,
// independent of the catalog lookup. The test is set up in such a way that it can be run as-is to test the
// legacy implementation, or with the -use-dns-1p5 flag to test the 1.5 implementation. The objective is to
// write out the respective benchmarks to file and compare the results with `benchstat`.
//
// Example test setup, startng in the `agent` directory:
// go test -tags=consulent -bench=BenchmarkDNS -run=BenchmarkDNS -count=5 | tee old.txt
// go test -tags=consulent -bench=BenchmarkDNS -run=BenchmarkDNS -count=5 -use-dns-1p5 | tee new.txt
//
// Then compare the results with `benchstat`:
// benchstat old.txt new.txt
func BenchmarkDNS(b *testing.B) {

	testCases := []struct {
		name     string
		question string
		dnsType  uint16
	}{
		{
			name:     "A/AAAA Service",
			question: "db.service.consul.",
			dnsType:  dns.TypeA,
		},
		{
			name:     "SRV Service",
			question: "db.service.consul.",
			dnsType:  dns.TypeSRV,
		},
		{
			name:     "A/AAAA Virtual",
			question: "db.virtual.consul.",
			dnsType:  dns.TypeA,
		},
		{
			name:     "A/AAAA Virtual with ENT tenancy",
			question: "db.virtual.foo.ns.alpha.ap.frontend.peer.consul.",
			dnsType:  dns.TypeA,
		},
		{
			name:     "PTR Service",
			question: "2.0.0.127.in-addr.arpa.",
			dnsType:  dns.TypePTR,
		},
		{
			name:     "PTR Node",
			question: "1.0.0.127.in-addr.arpa.",
			dnsType:  dns.TypePTR,
		},
	}

	experimentsHCL := `experiments=["v1dns"]`
	if *dnsv1p5 {
		b.Log("Using 1.5 DNS Server Implementation")
		experimentsHCL = ""
	} else {
		b.Log("Using v1 DNS Server Implementation")
	}

	a := StartTestAgent(b, TestAgent{HCL: ``, Overrides: `peering = { test_allow_peer_registrations = true } ` + experimentsHCL})
	defer a.Shutdown()
	testrpc.WaitForLeader(b, a.RPC, "dc1")

	server, ok := a.delegate.(*consul.Server)
	require.True(b, ok)

	// Create Partition and Namespace for ENT label benchmarks
	_, err := upsertTestPartition(a.RPCClientPartitions(), "", "alpha", nil)
	require.NoError(b, err)

	_, err = upsertTestNamespaceInPartition(a.RPC, "", "dc1", "foo", "alpha", nil)
	require.NoError(b, err)

	// The proxy service will not receive a virtual IP if the server is not assigning virtual IPs yet.
	retry.Run(b, func(r *retry.R) {
		_, entry, err := server.FSM().State().SystemMetadataGet(nil, structs.SystemMetadataVirtualIPsEnabled)
		require.NoError(r, err)
		require.NotNil(r, entry)
	})

	registrations := []*structs.RegisterRequest{
		{
			// Register a node with a service. This is also used for PTR lookups
			// Based on TestDNS_ServiceLookup
			Datacenter: "dc1",
			Node:       "foo",
			Address:    "127.0.0.1",
			Service: &structs.NodeService{
				Service: "db",
				Tags:    []string{"primary"},
				Port:    12345,
				Address: "127.0.0.2",
			},
		},
		{
			// Register a local proxy service to receive a virtual IP.
			// This test case is based on TestDNS_VirtualIPLookup
			Datacenter: "dc1",
			Node:       "foo",
			Address:    "127.0.0.55",
			Service: &structs.NodeService{
				Kind:    structs.ServiceKindConnectProxy,
				Service: "web-proxy",
				Port:    12345,
				Proxy: structs.ConnectProxyConfig{
					DestinationServiceName: "db",
				},
			},
		},
		{
			// Register an imported service in a non-default namespace and partition
			// This test case is based on TestDNS_VirtualIPLookup_NondefaultPartitions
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
	}

	var out struct{}
	for _, reg := range registrations {
		if err := a.RPC(context.Background(), "Catalog.Register", reg, &out); err != nil {
			b.Fatalf("err: %v", err)
		}
	}

	c := dns.Client{
		Timeout: 10 * time.Second, // It appears there is some weird tail latency in V1 that causes tests, especially PTR ones, to timeout
	}

	for _, tc := range testCases {
		b.Run(tc.name, func(b *testing.B) {
			b.StopTimer()
			m := new(dns.Msg)
			m.SetQuestion(tc.question, tc.dnsType)

			for i := 0; i < b.N; i++ {
				// Perform the DNS Lookup
				b.StartTimer()
				in, _, err := c.Exchange(m, a.DNSAddr())
				b.StopTimer()
				require.NoError(b, err)
				require.Len(b, in.Answer, 1)
			}
		})
	}
}
