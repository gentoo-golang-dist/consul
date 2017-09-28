// +build ent

package consul

import (
	"net/rpc"
	"os"
	"testing"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/testrpc"
	"github.com/hashicorp/consul/types"
	"github.com/hashicorp/net-rpc-msgpackrpc"
)

func TestCatalog_Register_SentinelServiceDeny(t *testing.T) {
	t.Skip()
	t.Parallel()
	testCases := []struct {
		aclPolicy   string
		serviceName string
		nodeName    string
		nodeMeta    map[string]string
		tags        []string
	}{
		{
			aclPolicy: `service "" {
			policy = "write"
			sentinel {
				code = " import \"strings\"
				main = rule { strings.has_suffix(service.service,\"svc\") } "
			}
			}`,
			serviceName: "foo",
			nodeName:    "foo",
		},
		{
			aclPolicy: `service "" {
			policy = "write"
			sentinel {
				code = "
						main = rule { node.meta[\"team\"] == \"Blue Team\" } "
			}
			}`,
			serviceName: "foosvc",
			nodeMeta:    map[string]string{"team": "Red Team"},
			nodeName:    "foo",
		},
		{
			aclPolicy: `service "" {
			policy = "write"
			sentinel {
				code = " import \"strings\"
				main = rule { strings.has_suffix(node.node,\"awesome\") } "
			}
			}`,
			serviceName: "foo",
			nodeName:    "foo",
		},
		{
			aclPolicy: `service "" {
			policy = "write"
			sentinel {
				code = "
						main = rule { service.tags contains \"Shard A\" } "
			}
			}`,
			serviceName: "foosvc",
			tags:        []string{"Shard C"},
			nodeName:    "foo",
		},
	}

	dir, srv, codec := testServerForSentinel(t)
	defer os.RemoveAll(dir)
	defer srv.Shutdown()
	defer codec.Close()

	for _, tc := range testCases {
		token := createACLToken(t, tc.aclPolicy, srv, codec)
		arg := structs.RegisterRequest{
			Datacenter:   "dc1",
			Node:         tc.nodeName,
			Address:      "127.0.0.1",
			NodeMeta:     tc.nodeMeta,
			WriteRequest: structs.WriteRequest{Token: token},
			Service: &structs.NodeService{
				Service: tc.serviceName,
				Port:    8000,
				Tags:    tc.tags,
			},
			Check: &structs.HealthCheck{
				CheckID:   types.CheckID("svc-check"),
				ServiceID: tc.serviceName,
			},
		}
		var out struct{}

		err := msgpackrpc.CallWithCodec(codec, "Catalog.Register", &arg, &out)
		if err == nil || !acl.IsErrPermissionDenied(err) {
			t.Fatalf("Test case %+v failed, got err: %v, expected: %v", tc, err, acl.ErrPermissionDenied)
		}
	}
}

func TestCatalog_Register_SentinelServiceAllow(t *testing.T) {
	t.Skip()
	t.Parallel()
	testCases := []struct {
		aclPolicy   string
		serviceName string
		nodeName    string
		nodeMeta    map[string]string
		tags        []string
	}{
		{
			aclPolicy: `service "" {
			policy = "write"
			sentinel {
				code = " import \"strings\"
				main = rule { strings.has_suffix(service.service,\"svc\") } "
			}
			}`,
			serviceName: "foosvc",
			nodeName:    "foo",
		},
		{
			aclPolicy: `service "" {
			policy = "write"
			sentinel {
				code = "
						main = rule { node.meta[\"team\"] == \"Blue Team\" } "
			}
			}`,
			serviceName: "foo",
			nodeMeta:    map[string]string{"team": "Blue Team"},
			nodeName:    "foo",
		},
		{
			aclPolicy: `service "" {
			policy = "write"
			sentinel {
				code = " import \"strings\"
				main = rule { strings.has_suffix(node.node,\"awesome\") } "
			}
			}`,
			serviceName: "foo",
			nodeName:    "foo_awesome",
		},
		{
			aclPolicy: `service "" {
			policy = "write"
			sentinel {
				code = "
						main = rule { service.tags contains \"Shard A\" } "
			}
			}`,
			serviceName: "foosvc",
			tags:        []string{"Shard A"},
			nodeName:    "foo",
		},
	}

	dir, srv, codec := testServerForSentinel(t)
	defer os.RemoveAll(dir)
	defer srv.Shutdown()
	defer codec.Close()

	for _, tc := range testCases {
		token := createACLToken(t, tc.aclPolicy, srv, codec)
		arg := structs.RegisterRequest{
			Datacenter:   "dc1",
			Node:         tc.nodeName,
			Address:      "127.0.0.1",
			NodeMeta:     tc.nodeMeta,
			WriteRequest: structs.WriteRequest{Token: token},
			Service: &structs.NodeService{
				Service: tc.serviceName,
				Port:    8000,
				Tags:    tc.tags,
			},
			Check: &structs.HealthCheck{
				CheckID:   types.CheckID("svc-check"),
				ServiceID: tc.serviceName,
			},
		}
		var out struct{}

		err := msgpackrpc.CallWithCodec(codec, "Catalog.Register", &arg, &out)
		if err != nil {
			t.Fatalf("Test case %+v failed, got err: %v", tc, err)
		}
	}
}

func testServerForSentinel(t *testing.T) (dir string, srv *Server, codec rpc.ClientCodec) {
	dir, srv = testServerWithConfig(t, func(c *Config) {
		c.ACLDatacenter = "dc1"
		c.ACLMasterToken = "root"
		c.ACLDefaultPolicy = "allow"
		c.ACLEnforceVersion8 = true
	})
	codec = rpcClient(t, srv)
	testrpc.WaitForLeader(t, srv.RPC, "dc1")

	return
}

func createACLToken(t *testing.T, aclPolicy string, srv *Server, codec rpc.ClientCodec) (token string) {
	// Create a new token
	arg := structs.ACLRequest{
		Datacenter: "dc1",
		Op:         structs.ACLSet,
		ACL: structs.ACL{
			Name:  "User token",
			Type:  structs.ACLTypeClient,
			Rules: aclPolicy,
		},
		WriteRequest: structs.WriteRequest{Token: "root"},
	}
	if err := msgpackrpc.CallWithCodec(codec, "ACL.Apply", &arg, &token); err != nil {
		t.Fatalf("err: %v", err)
	}
	return
}
