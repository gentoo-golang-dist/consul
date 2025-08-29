//go:build consulent

package agent

import (
	"context"
	"fmt"
	"github.com/google/go-cmp/cmp/cmpopts"
	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/proto-public/pbdns"
	"github.com/hashicorp/consul/proto/private/pbnamespace"
	"github.com/hashicorp/consul/testrpc"
	"github.com/miekg/dns"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"net"
	"testing"
	"time"
)

func TestDNS_Enterprise_PartitionedServicesOverGRPC(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	const (
		serviceName                            = "db"
		dc                                     = "dc1"
		nodeOne                                = "node-one"
		namespaceOne                           = "default"
		namespaceTwo                           = "namespace-two"
		nodeAddress                            = "198.18.1.1"
		serviceAddressPartitionOneNamespaceOne = "198.18.2.1"
	)

	dnsServiceName := func(serviceName string) string {
		return fmt.Sprintf("%s.service.consul.", serviceName)
	}
	dnsServiceNameFullyQualified := func(serviceName, datacenter string, namespace *pbnamespace.Namespace) string {
		return fmt.Sprintf("%s.service.%s.ns.%s.ap.%s.dc.consul.", serviceName, namespace.Name, namespace.Partition, datacenter)
	}
	a := NewTestAgent(t, fmt.Sprintf("%s %s", TestACLConfigWithParams(nil), ` log_level = "debug"`))
	defer a.Shutdown()
	testrpc.WaitForLeader(t, a.RPC, dc)

	// set up partition one
	partitionOne, err := upsertTestPartition(a.RPCClientPartitions(), a.tokens.AgentToken(), "partition-one", nil)
	require.NoError(t, err)

	// Two namespaces in partition one
	namespaceOneInPartitionOne, err := upsertTestNamespaceInPartition(a.RPC, a.tokens.AgentToken(), dc, namespaceOne, partitionOne.Name, nil)
	require.NoError(t, err)

	namespaceTwoInPartitionOne, err := upsertTestNamespaceInPartition(a.RPC, a.tokens.AgentToken(), dc, namespaceTwo, partitionOne.Name, nil)
	require.NoError(t, err)

	// set up partition two
	partitionTwo, err := upsertTestPartition(a.RPCClientPartitions(), a.tokens.AgentToken(), "partition-two", nil)
	require.NoError(t, err)

	// Two namespaces in partition two
	namespaceOneInPartitionTwo, err := upsertTestNamespaceInPartition(a.RPC, a.tokens.AgentToken(), dc, namespaceOne, partitionTwo.Name, nil)
	require.NoError(t, err)

	upsertServiceCheckAndNode(t, serviceName, nodeOne, nodeAddress, serviceAddressPartitionOneNamespaceOne, dc, namespaceOneInPartitionOne, a)

	testCases := []struct {
		name               string
		question           string
		expectedResponse   dns.Msg
		getContext         func(ctx context.Context) context.Context
		preProcessingFunc  func()
		postProcessingFunc func()
	}{
		{
			name:     "query service by short name with context defaulting same namespace/partition as token from context succeeds",
			question: dnsServiceName(serviceName),
			getContext: func(ctx context.Context) context.Context {
				return getContext(t, ctx, serviceName, namespaceOneInPartitionOne, namespaceOneInPartitionOne, dc, a)
			},
			expectedResponse: dns.Msg{
				MsgHdr: dns.MsgHdr{
					Response:         true,
					Authoritative:    true,
					RecursionDesired: true,
					Rcode:            dns.RcodeSuccess,
				},
				Compress: false,
				Question: []dns.Question{
					{
						Name:   dnsServiceName(serviceName),
						Qtype:  dns.TypeA,
						Qclass: dns.ClassINET,
					},
				},
				Answer: []dns.RR{
					&dns.A{
						Hdr: dns.RR_Header{
							Name:     dnsServiceName(serviceName),
							Rrtype:   dns.TypeA,
							Class:    dns.ClassINET,
							Rdlength: 4,
						},
						A: net.ParseIP(serviceAddressPartitionOneNamespaceOne).To4(),
					},
				},
				Ns:    []dns.RR(nil),
				Extra: []dns.RR(nil),
			},
		},
		{
			name:     "query service by short name errors for a service that is in a different namespace/partition than the token in the context when it has not been exported",
			question: dnsServiceName(serviceName),
			getContext: func(ctx context.Context) context.Context {
				return getContext(t, ctx, serviceName, namespaceTwoInPartitionOne, namespaceOneInPartitionOne, dc, a)
			},
			expectedResponse: dns.Msg{
				MsgHdr: dns.MsgHdr{
					Response:         true,
					Authoritative:    true,
					RecursionDesired: true,
					Rcode:            dns.RcodeNameError,
				},
				Compress: false,
				Question: []dns.Question{
					{
						Name:   dnsServiceName(serviceName),
						Qtype:  dns.TypeA,
						Qclass: dns.ClassINET,
					},
				},
				Answer: nil,
				Ns: []dns.RR{&dns.SOA{
					Hdr: dns.RR_Header{
						Name:     "consul.",
						Rrtype:   dns.TypeSOA,
						Class:    dns.ClassINET,
						Rdlength: 38,
					},
					Ns:      "ns.consul.",
					Mbox:    "hostmaster.consul.",
					Refresh: 3600,
					Retry:   600,
					Expire:  86400,
				}},
				Extra: []dns.RR(nil),
			},
		},
		{
			name:     "query service by fully qualified name succeeds for a service that matches the token but not the namespace and partition on the context because the fully qualified name takes precedence",
			question: dnsServiceNameFullyQualified(serviceName, dc, namespaceOneInPartitionOne),
			getContext: func(ctx context.Context) context.Context {
				return getContext(t, ctx, serviceName, namespaceOneInPartitionOne, namespaceTwoInPartitionOne, dc, a)
			},
			expectedResponse: dns.Msg{
				MsgHdr: dns.MsgHdr{
					Response:         true,
					Authoritative:    true,
					RecursionDesired: true,
					Rcode:            dns.RcodeSuccess,
				},
				Compress: false,
				Question: []dns.Question{
					{
						Name:   dnsServiceNameFullyQualified(serviceName, dc, namespaceOneInPartitionOne),
						Qtype:  dns.TypeA,
						Qclass: dns.ClassINET,
					},
				},
				Answer: []dns.RR{
					&dns.A{
						Hdr: dns.RR_Header{
							Name:     dnsServiceNameFullyQualified(serviceName, dc, namespaceOneInPartitionOne),
							Rrtype:   dns.TypeA,
							Class:    dns.ClassINET,
							Rdlength: 4,
						},
						A: net.ParseIP(serviceAddressPartitionOneNamespaceOne).To4(),
					},
				},
				Ns:    []dns.RR(nil),
				Extra: []dns.RR(nil),
			},
		},
		{
			name:     "query service by short name succeeds for a service that is in a different namespace/partition than the token in the context once it has been exported",
			question: dnsServiceName(serviceName),
			preProcessingFunc: func() {
				writeToken, err := getWriteToken(serviceName, nodeOne, a, dc, namespaceOneInPartitionOne)
				require.NoError(t, err)
				isSet, _, err := a.Client().ConfigEntries().Set(&api.ExportedServicesConfigEntry{
					Name:      namespaceOneInPartitionOne.Partition,
					Partition: namespaceOneInPartitionOne.Partition,
					Services: []api.ExportedService{
						{
							Name:      serviceName,
							Namespace: namespaceOneInPartitionOne.Name,
							Consumers: []api.ServiceConsumer{
								{
									Partition: namespaceOneInPartitionTwo.Partition,
								},
							},
						},
					},
				}, &api.WriteOptions{
					Namespace: namespaceOneInPartitionOne.Name,
					Partition: namespaceOneInPartitionOne.Partition,
					Token:     writeToken.SecretID,
				})
				require.NoError(t, err)
				require.True(t, isSet)

				readToken, err := getReadToken(serviceName, a, dc, namespaceOneInPartitionTwo)
				require.NoError(t, err)
				require.True(t, doesCheckServiceNodeExists(t, dc, serviceName, namespaceOneInPartitionOne, readToken, a))
			},
			postProcessingFunc: func() {
				writeToken, err := getWriteToken(serviceName, nodeOne, a, dc, namespaceOneInPartitionOne)
				require.NoError(t, err)
				_, err = a.Client().ConfigEntries().Delete("exported-services", namespaceOneInPartitionOne.Partition, &api.WriteOptions{
					Namespace: namespaceOneInPartitionOne.Name,
					Partition: namespaceOneInPartitionOne.Partition,
					Token:     writeToken.SecretID,
				})
				require.NoError(t, err)

				readToken, err := getReadToken(serviceName, a, dc, namespaceOneInPartitionTwo)
				require.NoError(t, err)
				require.False(t, doesCheckServiceNodeExists(t, dc, serviceName, namespaceOneInPartitionOne, readToken, a))
			},
			getContext: func(ctx context.Context) context.Context {
				return getContext(t, ctx, serviceName, namespaceOneInPartitionTwo, namespaceOneInPartitionOne, dc, a)
			},
			expectedResponse: dns.Msg{
				MsgHdr: dns.MsgHdr{
					Response:         true,
					Authoritative:    true,
					RecursionDesired: true,
					Rcode:            dns.RcodeSuccess,
				},
				Compress: false,
				Question: []dns.Question{
					{
						Name:   dnsServiceName(serviceName),
						Qtype:  dns.TypeA,
						Qclass: dns.ClassINET,
					},
				},
				Answer: []dns.RR{
					&dns.A{
						Hdr: dns.RR_Header{
							Name:     dnsServiceName(serviceName),
							Rrtype:   dns.TypeA,
							Class:    dns.ClassINET,
							Rdlength: 4,
						},
						A: net.ParseIP(serviceAddressPartitionOneNamespaceOne).To4(),
					},
				},
				Ns:    []dns.RR(nil),
				Extra: []dns.RR(nil),
			},
		},
	}
	for _, protocol := range []pbdns.Protocol{
		pbdns.Protocol_PROTOCOL_UDP,
		pbdns.Protocol_PROTOCOL_TCP,
	} {
		t.Run(pbdns.Protocol_name[int32(protocol)], func(t *testing.T) {
			for _, tc := range testCases {
				t.Run(tc.name, func(t *testing.T) {
					if tc.preProcessingFunc != nil {
						tc.preProcessingFunc()
					}
					q := dns.Msg{}
					q.SetQuestion(tc.question, dns.TypeA)

					data, _ := q.Pack()

					// Now that we have the request we can forward the dns request to consul
					req := &pbdns.QueryRequest{
						Msg:      data,
						Protocol: protocol,
					}

					ctx, done := context.WithTimeout(context.Background(), time.Minute*1)
					defer done()

					dnsContext := tc.getContext(ctx)

					conn, err := grpc.DialContext(context.Background(),
						fmt.Sprintf("%s:%d", a.Agent.AdvertiseAddrLAN(), a.Config.GRPCPort),
						grpc.WithTransportCredentials(insecure.NewCredentials()))
					require.NoError(t, err)
					t.Cleanup(func() {
						require.NoError(t, conn.Close())
					})

					client := pbdns.NewDNSServiceClient(conn)

					clientResp, err := client.Query(dnsContext, req)
					require.NoError(t, err)
					resp := clientResp.GetMsg()
					var dnsResp dns.Msg

					err = dnsResp.Unpack(resp)
					require.NoError(t, err)
					// scrub the serial number from the SOA record since it is random / time based integer
					if dnsResp.Ns != nil {
						dnsResp.Ns[0].(*dns.SOA).Serial = 0
					}
					assertDeepEqual(t, tc.expectedResponse, dnsResp, cmpopts.IgnoreFields(dns.Msg{}, "MsgHdr.Id"))

					if tc.postProcessingFunc != nil {
						tc.postProcessingFunc()
					}
				})
			}
		})
	}
}

func upsertServiceCheckAndNode(t *testing.T, serviceName, nodeName, nodeAddress, serviceAddress, dc string, namespace *pbnamespace.Namespace, a *TestAgent) {
	writeToken, err := getWriteToken(serviceName, nodeName, a, dc, namespace)
	require.NoError(t, err)
	require.NoError(t, upsertTestNode(a.RPC,
		writeToken.SecretID, dc, nodeName, namespace.Partition, func(req *structs.RegisterRequest) {
			req.Address = nodeAddress
		}))
	require.NoError(t, upsertTestService(a.RPC,
		writeToken.SecretID, dc, serviceName, nodeName, namespace.Partition, func(req *structs.NodeService) {
			req.EnterpriseMeta.Namespace = namespace.Name
			req.Address = serviceAddress
		}))
	require.NoError(t, upsertTestCheck(a.RPC, writeToken.SecretID,
		dc, serviceName, nodeName, namespace.Name, namespace.Partition, nil))
	require.True(t, doesCheckServiceNodeExists(t, dc, serviceName, namespace, writeToken, a))
}

func getContext(t *testing.T, ctx context.Context, serviceName string,
	tokenNamespace, contextNamespace *pbnamespace.Namespace, datacenter string, a *TestAgent) context.Context {
	token, err := getReadToken(serviceName, a, datacenter, tokenNamespace)
	require.NoError(t, err)
	return addPartitionNamespaceAndTokenToContext(ctx, contextNamespace, token)
}

func getReadToken(serviceName string, a *TestAgent, datacenter string, namespace *pbnamespace.Namespace) (*structs.ACLToken, error) {
	return upsertTestTokenWithPolicyRules(a.RPC, a.tokens.AgentToken(), datacenter,
		fmt.Sprintf(`
partition "%s" { 
	namespace "%s" {
		node_prefix "" {
		  policy = "read"
		}
		service_prefix "" {
		  policy = "read"
		}
		service "%s" {
			policy = "read"
		}
	} 
}`, namespace.Partition, namespace.Name, serviceName))
}

func getWriteToken(serviceName, nodeName string, a *TestAgent, datacenter string, namespace *pbnamespace.Namespace) (*structs.ACLToken, error) {
	return upsertTestTokenWithPolicyRules(a.RPC, a.tokens.AgentToken(), datacenter,
		fmt.Sprintf(`
operator = "write"

partition "%s" { 
	namespace "%s" {
		service "%s" {
			policy = "write"
		}
	} 

	node "%s" {
		policy = "write"
	}
}`, namespace.Partition, namespace.Name, serviceName, nodeName))
}

func addPartitionNamespaceAndTokenToContext(ctx context.Context, namespace *pbnamespace.Namespace, token *structs.ACLToken) context.Context {
	return metadata.AppendToOutgoingContext(ctx,
		"x-consul-partition", namespace.Partition,
		"x-consul-namespace", namespace.Name,
		"x-consul-token", token.SecretID,
	)
}

func doesCheckServiceNodeExists(t *testing.T, datacenter, serviceName string,
	namespace *pbnamespace.Namespace, token *structs.ACLToken, a *TestAgent) bool {
	checkServiceNodes, _, err := a.rpcClientHealth.ServiceNodes(context.Background(), structs.ServiceSpecificRequest{
		ServiceName: serviceName,
		Datacenter:  datacenter,
		EnterpriseMeta: acl.EnterpriseMeta{
			Partition: namespace.Partition,
			Namespace: namespace.Name,
		},
		QueryOptions: structs.QueryOptions{
			Token: token.SecretID,
		},
	})
	return err == nil && len(checkServiceNodes.Nodes) > 0
}
