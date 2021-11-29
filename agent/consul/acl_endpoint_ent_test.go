//go:build consulent
// +build consulent

package consul

import (
	"net/rpc"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hashicorp/consul/proto/pbpartition"

	msgpackrpc "github.com/hashicorp/net-rpc-msgpackrpc"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/square/go-jose.v2/jwt"

	consulacl "github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/consul/authmethod/testauth"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/internal/go-sso/oidcauth/oidcauthtest"
	"github.com/hashicorp/consul/proto/pbacl"
	"github.com/hashicorp/consul/proto/pbcommon"
	"github.com/hashicorp/consul/proto/pbnamespace"
	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/hashicorp/consul/testrpc"
)

//
// NOTES:
//
// In general the tests in this file are meant to exercise consul enterprise specific functionality only.
// These are not meant as a full replacement for the other acl tests in acl_endpoint_test.go
//
// Additionally in various places the Namespace name being passed through to an RPC will have the case of
// one or more characters altered. This is to ensure that namespace name normalization happens prior to
// retrieval within the state store. In general namespace names should always be normalized to their
// canonical form (lowercase) before using them.

type entACLEndpointServer struct {
	srv   *Server
	codec rpc.ClientCodec
	dir   string
}

func upsertTestCustomizedNamespace(codec rpc.ClientCodec, secret, datacenter, name string, modify func(*pbnamespace.Namespace)) (*pbnamespace.Namespace, error) {
	return upsertTestCustomizedNamespaceInPartition(codec, secret, datacenter, name, "", modify)
}

func upsertTestCustomizedNamespaceInPartition(codec rpc.ClientCodec, secret, datacenter, name string, partition string, modify func(*pbnamespace.Namespace)) (*pbnamespace.Namespace, error) {
	req := pbnamespace.NamespaceWriteRequest{
		Namespace: pbnamespace.Namespace{
			Name:      name,
			Partition: partition,
		},
		TargetDatacenter: pbcommon.TargetDatacenter{Datacenter: datacenter},
		WriteRequest:     pbcommon.WriteRequest{Token: secret},
	}

	if modify != nil {
		modify(&req.Namespace)
	}

	var out pbnamespace.Namespace

	err := msgpackrpc.CallWithCodec(codec, "Namespace.Write", &req, &out)
	if err != nil {
		return nil, err
	}

	return &out, nil
}

func upsertDelegatedACLManagementToken(codec rpc.ClientCodec, token, datacenter string) (*structs.ACLToken, error) {
	return upsertTestToken(codec, token, datacenter, func(token *structs.ACLToken) {
		token.Namespace = "foo"
		token.Policies = []structs.ACLTokenPolicyLink{
			{Name: "namespace-management"},
		}
	})
}

func upsertTestNamespacedPolicyWithRules(codec rpc.ClientCodec, token, datacenter, namespace, rules string) (*structs.ACLPolicy, error) {
	return upsertTestCustomizedPolicy(codec, token, datacenter, func(policy *structs.ACLPolicy) {
		policy.Rules = rules
		policy.Namespace = namespace
	})
}

func upsertTestNamespacedTokenWithPolicyRules(codec rpc.ClientCodec, secret, datacenter, namespace, rules string) (*structs.ACLToken, error) {
	policy, err := upsertTestNamespacedPolicyWithRules(codec, secret, datacenter, namespace, rules)
	if err != nil {
		return nil, err
	}

	token, err := upsertTestToken(codec, secret, datacenter, func(token *structs.ACLToken) {
		token.Namespace = namespace
		token.Policies = []structs.ACLTokenPolicyLink{{ID: policy.ID}}
	})
	if err != nil {
		return nil, err
	}

	return token, nil
}

func newEntACLEndpointServer(t *testing.T) *entACLEndpointServer {
	return newEntACLEndpointServerInPartition(t, pbpartition.DefaultName)
}
func newEntACLEndpointServerInPartition(t *testing.T, partition string) *entACLEndpointServer {
	dir, srv, codec := testACLServerWithConfig(t, nil, false)
	waitForLeaderEstablishment(t, srv)

	if partition != pbpartition.DefaultName {
		req := pbpartition.PartitionWriteRequest{
			Partition: pbpartition.AdminPartition{Name: partition},
		}
		respRaw, err := srv.raftApplyProtobuf(structs.PartitionWriteRequestType, &req)
		require.NoError(t, err)
		require.Nil(t, respRaw)
	}

	_, err := upsertTestCustomizedNamespaceInPartition(codec, TestDefaultMasterToken, "dc1", "foo", partition, func(ns *pbnamespace.Namespace) {
		ns.Description = "foo"
	})
	require.NoError(t, err)

	_, err = upsertTestCustomizedNamespaceInPartition(codec, TestDefaultMasterToken, "dc1", "bar", partition, func(ns *pbnamespace.Namespace) {
		ns.Description = "bar"
	})
	require.NoError(t, err)

	return &entACLEndpointServer{
		srv:   srv,
		codec: codec,
		dir:   dir,
	}
}

// This test is mainly to ensure that the bootstrap generated token is put explicitly into the default namespace
func TestACLEndpoint_Enterprise_Bootstrap(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()
	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
		c.ACLsEnabled = true
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")

	// Expect an error initially since ACL bootstrap is not initialized.
	arg := structs.DCSpecificRequest{
		Datacenter: "dc1",
	}
	var out structs.ACLToken
	require.NoError(t, msgpackrpc.CallWithCodec(codec, "ACL.BootstrapTokens", &arg, &out))
	require.Equal(t, pbnamespace.DefaultName, out.EnterpriseMeta.Namespace)
}

func TestACLEndpoint_Bootstrap_MSPDisabled(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
		c.ACLMSPDisableBootstrap = true
		c.ACLsEnabled = true
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")

	// Add MSP tokens
	tokens := []structs.ServiceProviderToken{
		{
			AccessorID: "operator",
			SecretID:   "14ee403c-c2e3-476b-8a54-516ca0f0ec2b",
		},
	}
	s1.tokens.UpdateServiceProviderTokens(tokens)

	arg := structs.DCSpecificRequest{
		Datacenter: "dc1",
	}
	var out structs.ACLToken

	// Bootstrapping ACLs should NOT be possible when the managed service provider tokens are active
	err := msgpackrpc.CallWithCodec(codec, "ACL.BootstrapTokens", &arg, &out)
	require.Error(t, err)
	require.Equal(t, "Direct ACL bootstrapping is disabled in managed Consul clusters. ACLs can be bootstrapped through your Consul provider.", err.Error())

	req := structs.ACLTokenSetRequest{
		Datacenter: "dc1",
		ACLToken: structs.ACLToken{
			Policies: []structs.ACLTokenPolicyLink{
				{ID: structs.ACLPolicyGlobalManagementID},
			},
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "default"},
		},
		WriteRequest: structs.WriteRequest{Token: "14ee403c-c2e3-476b-8a54-516ca0f0ec2b"},
	}

	require.NoError(t, msgpackrpc.CallWithCodec(codec, "ACL.TokenSet", &req, &out))
	require.Len(t, out.Policies, 1)
	require.Equal(t, structs.ACLPolicyGlobalManagementID, out.Policies[0].ID)
	require.Equal(t, pbnamespace.DefaultName, out.EnterpriseMeta.Namespace)
}

func TestACLEndpoint_BootstrapTokens_MSPNotDisabled(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
		c.ACLMSPDisableBootstrap = false
		c.ACLsEnabled = true
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")

	// Add MSP tokens
	tokens := []structs.ServiceProviderToken{
		{
			AccessorID: "operator",
			SecretID:   "14ee403c-c2e3-476b-8a54-516ca0f0ec2b",
		},
	}
	s1.tokens.UpdateServiceProviderTokens(tokens)

	arg := structs.DCSpecificRequest{
		Datacenter: "dc1",
	}
	var out structs.ACLToken

	// The configuration to automatically disable the ACL bootstrapping endpoints when
	// an MSP token is configuration was turned off so this should be allowed.
	require.NoError(t, msgpackrpc.CallWithCodec(codec, "ACL.BootstrapTokens", &arg, &out))
	require.Equal(t, pbnamespace.DefaultName, out.EnterpriseMeta.Namespace)
}

func TestACLEndpoint_Bootstrap_MSPNotDisabled(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
		c.ACLMSPDisableBootstrap = false
		c.ACLsEnabled = true
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")

	// Add MSP tokens
	tokens := []structs.ServiceProviderToken{
		{
			AccessorID: "operator",
			SecretID:   "14ee403c-c2e3-476b-8a54-516ca0f0ec2b",
		},
	}
	s1.tokens.UpdateServiceProviderTokens(tokens)

	arg := structs.DCSpecificRequest{
		Datacenter: "dc1",
	}
	var out structs.ACLToken

	// The configuration to automatically disable the ACL bootstrapping endpoints when
	// an MSP token is configuration was turned off so this should be allowed.
	require.NoError(t, msgpackrpc.CallWithCodec(codec, "ACL.BootstrapTokens", &arg, &out))
}

func TestACLEndpoint_Enterprise_TokenRead(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	fooACLWrite, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultMasterToken, "dc1", `namespace "foo" { acl = "write" }`)
	require.NoError(t, err)
	fooACLRead, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultMasterToken, "dc1", `namespace "foo" { acl = "read" }`)
	require.NoError(t, err)
	barACLRead, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultMasterToken, "dc1", `namespace "bar" { acl = "read" }`)
	require.NoError(t, err)

	nsToken, err := upsertTestToken(s.codec, TestDefaultMasterToken, "dc1", func(token *structs.ACLToken) {
		token.Namespace = "fOo"
	})
	require.NoError(t, err)

	nsACLWrite, err := upsertDelegatedACLManagementToken(s.codec, TestDefaultMasterToken, "dc1")
	require.NoError(t, err)

	t.Run("namespaced-token", func(t *testing.T) {
		req := structs.ACLTokenGetRequest{
			Datacenter:     "dc1",
			TokenID:        nsToken.AccessorID,
			TokenIDType:    structs.ACLTokenAccessor,
			QueryOptions:   structs.QueryOptions{Token: fooACLWrite.SecretID},
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "fOo"},
		}

		resp := structs.ACLTokenResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.TokenRead", &req, &resp)
		require.NoError(t, err)
		require.Equal(t, nsToken, resp.Token)
	})

	t.Run("wildcard-partition-token", func(t *testing.T) {
		req := structs.ACLTokenGetRequest{
			Datacenter:     "dc1",
			TokenID:        nsToken.AccessorID,
			TokenIDType:    structs.ACLTokenAccessor,
			QueryOptions:   structs.QueryOptions{Token: TestDefaultMasterToken},
			EnterpriseMeta: structs.EnterpriseMeta{Partition: "*", Namespace: "default"},
		}

		resp := structs.ACLTokenResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.TokenRead", &req, &resp)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Wildcards are not allowed")
		require.Nil(t, resp.Token)
	})

	t.Run("infer-namespace", func(t *testing.T) {
		req := structs.ACLTokenGetRequest{
			Datacenter:   "dc1",
			TokenID:      nsToken.AccessorID,
			TokenIDType:  structs.ACLTokenAccessor,
			QueryOptions: structs.QueryOptions{Token: nsACLWrite.SecretID},
		}

		resp := structs.ACLTokenResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.TokenRead", &req, &resp)
		require.NoError(t, err)
		require.Equal(t, nsToken, resp.Token)
	})

	t.Run("namespaced-token-redacted", func(t *testing.T) {
		req := structs.ACLTokenGetRequest{
			Datacenter:     "dc1",
			TokenID:        nsToken.AccessorID,
			TokenIDType:    structs.ACLTokenAccessor,
			QueryOptions:   structs.QueryOptions{Token: fooACLRead.SecretID},
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
		}

		resp := structs.ACLTokenResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.TokenRead", &req, &resp)
		require.NoError(t, err)

		expected := &structs.ACLToken{}
		*expected = *nsToken
		expected.SecretID = redactedToken

		require.Equal(t, expected, resp.Token)
	})

	t.Run("namespaced-token-not-found", func(t *testing.T) {
		req := structs.ACLTokenGetRequest{
			Datacenter:     "dc1",
			TokenID:        nsToken.AccessorID,
			TokenIDType:    structs.ACLTokenAccessor,
			QueryOptions:   structs.QueryOptions{Token: TestDefaultMasterToken},
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "default"},
		}

		resp := structs.ACLTokenResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.TokenRead", &req, &resp)
		require.NoError(t, err)
		require.Nil(t, resp.Token)
	})

	t.Run("permission-denied", func(t *testing.T) {
		req := structs.ACLTokenGetRequest{
			Datacenter:     "dc1",
			TokenID:        nsToken.AccessorID,
			TokenIDType:    structs.ACLTokenAccessor,
			QueryOptions:   structs.QueryOptions{Token: barACLRead.SecretID},
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "default"},
		}

		resp := structs.ACLTokenResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.TokenRead", &req, &resp)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Permission denied")
		require.Nil(t, resp.Token)
	})

	t.Run("namespaced-retrieve-by-secret", func(t *testing.T) {
		req := structs.ACLTokenGetRequest{
			Datacenter:  "dc1",
			TokenID:     nsToken.SecretID,
			TokenIDType: structs.ACLTokenSecret,
		}

		resp := structs.ACLTokenResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.TokenRead", &req, &resp)
		require.NoError(t, err)
		require.Equal(t, nsToken, resp.Token)
	})
}

func TestACLEndpoint_Enterprise_TokenClone(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	fooACLWrite, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultMasterToken, "dc1", `namespace "foo" { acl = "write" }`)
	require.NoError(t, err)
	barACLWrite, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultMasterToken, "dc1", `namespace "bar" { acl = "write" }`)
	require.NoError(t, err)

	nsToken, err := upsertTestToken(s.codec, TestDefaultMasterToken, "dc1", func(token *structs.ACLToken) {
		token.Namespace = "foO"
	})
	require.NoError(t, err)

	nsACLWrite, err := upsertDelegatedACLManagementToken(s.codec, TestDefaultMasterToken, "dc1")
	require.NoError(t, err)

	t.Run("permission-denied", func(t *testing.T) {
		req := structs.ACLTokenSetRequest{
			Datacenter: "dc1",
			ACLToken: structs.ACLToken{
				AccessorID:     nsToken.AccessorID,
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
			},
			WriteRequest: structs.WriteRequest{Token: barACLWrite.SecretID},
		}

		resp := structs.ACLToken{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.TokenClone", &req, &resp)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Permission denied")
		require.Empty(t, resp.AccessorID)
	})

	t.Run("namespaced-token-not-found", func(t *testing.T) {
		req := structs.ACLTokenSetRequest{
			Datacenter: "dc1",
			ACLToken: structs.ACLToken{
				AccessorID:     nsToken.AccessorID,
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "bar"},
			},
			WriteRequest: structs.WriteRequest{Token: barACLWrite.SecretID},
		}

		resp := structs.ACLToken{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.TokenClone", &req, &resp)
		require.Error(t, err)
		require.Contains(t, err.Error(), "not found")
	})

	t.Run("namespace-copy", func(t *testing.T) {
		req := structs.ACLTokenSetRequest{
			Datacenter: "dc1",
			ACLToken: structs.ACLToken{
				AccessorID:     nsToken.AccessorID,
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "Foo"},
			},
			WriteRequest: structs.WriteRequest{Token: fooACLWrite.SecretID},
		}

		resp := structs.ACLToken{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.TokenClone", &req, &resp)
		require.NoError(t, err)
		require.NotEmpty(t, resp.AccessorID)
		require.NotEmpty(t, resp.SecretID)
		require.Equal(t, "foo", resp.EnterpriseMeta.Namespace)
	})

	t.Run("infer-namespace", func(t *testing.T) {
		req := structs.ACLTokenSetRequest{
			Datacenter: "dc1",
			ACLToken: structs.ACLToken{
				AccessorID: nsToken.AccessorID,
			},
			WriteRequest: structs.WriteRequest{Token: nsACLWrite.SecretID},
		}

		resp := structs.ACLToken{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.TokenClone", &req, &resp)
		require.NoError(t, err)
		require.NotEmpty(t, resp.AccessorID)
		require.NotEmpty(t, resp.SecretID)
		require.Equal(t, "foo", resp.EnterpriseMeta.Namespace)
	})
}

func TestACLEndpoint_Enterprise_TokenSet(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	fooACLWrite, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultMasterToken, "dc1", `namespace "foo" { acl = "write" }`)
	require.NoError(t, err)
	barACLWrite, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultMasterToken, "dc1", `namespace "bar" { acl = "write" }`)
	require.NoError(t, err)
	bazACLWrite, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultMasterToken, "dc1", `namespace "baz" { acl = "write" }`)
	require.NoError(t, err)

	testRole, err := upsertTestRole(s.codec, TestDefaultMasterToken, "dc1")
	require.NoError(t, err)
	require.Equal(t, "default", testRole.EnterpriseMeta.NamespaceOrDefault())

	nsACLWrite, err := upsertDelegatedACLManagementToken(s.codec, TestDefaultMasterToken, "dc1")
	require.NoError(t, err)

	t.Run("permission-denied", func(t *testing.T) {
		req := structs.ACLTokenSetRequest{
			Datacenter: "dc1",
			ACLToken: structs.ACLToken{
				ServiceIdentities: []*structs.ACLServiceIdentity{
					{
						ServiceName: "foo",
					},
				},
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
			},
			WriteRequest: structs.WriteRequest{Token: barACLWrite.SecretID},
		}

		resp := structs.ACLToken{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.TokenSet", &req, &resp)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Permission denied")
		require.Empty(t, resp.AccessorID)
	})

	t.Run("namespace-not-found", func(t *testing.T) {
		req := structs.ACLTokenSetRequest{
			Datacenter: "dc1",
			ACLToken: structs.ACLToken{
				ServiceIdentities: []*structs.ACLServiceIdentity{
					{
						ServiceName: "foo",
					},
				},
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "baz"},
			},
			WriteRequest: structs.WriteRequest{Token: bazACLWrite.SecretID},
		}

		resp := structs.ACLToken{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.TokenSet", &req, &resp)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Namespace \"baz\" does not exist")
	})

	t.Run("policy-not-in-namespace", func(t *testing.T) {
		req := structs.ACLTokenSetRequest{
			Datacenter: "dc1",
			ACLToken: structs.ACLToken{
				Policies: []structs.ACLTokenPolicyLink{
					{
						ID: structs.ACLPolicyGlobalManagementID,
					},
				},
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
			},
			WriteRequest: structs.WriteRequest{Token: fooACLWrite.SecretID},
		}

		resp := structs.ACLToken{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.TokenSet", &req, &resp)
		require.Error(t, err)
		require.Contains(t, err.Error(), "No such ACL policy with ID")

		req.ACLToken.Policies[0].ID = ""
		req.ACLToken.Policies[0].Name = "global-management"
		err = msgpackrpc.CallWithCodec(s.codec, "ACL.TokenSet", &req, &resp)
		require.Error(t, err)
		require.Contains(t, err.Error(), "No such ACL policy with name")
	})

	t.Run("role-not-in-namespace", func(t *testing.T) {
		req := structs.ACLTokenSetRequest{
			Datacenter: "dc1",
			ACLToken: structs.ACLToken{
				Roles: []structs.ACLTokenRoleLink{
					{
						ID: testRole.ID,
					},
				},
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
			},
			WriteRequest: structs.WriteRequest{Token: fooACLWrite.SecretID},
		}

		resp := structs.ACLToken{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.TokenSet", &req, &resp)
		require.Error(t, err)
		require.Contains(t, err.Error(), "No such ACL role with ID")

		req.ACLToken.Roles[0].ID = ""
		req.ACLToken.Roles[0].Name = testRole.Name
		err = msgpackrpc.CallWithCodec(s.codec, "ACL.TokenSet", &req, &resp)
		require.Error(t, err)
		require.Contains(t, err.Error(), "No such ACL role with name")
	})

	t.Run("success", func(t *testing.T) {
		req := structs.ACLTokenSetRequest{
			Datacenter: "dc1",
			ACLToken: structs.ACLToken{
				ServiceIdentities: []*structs.ACLServiceIdentity{
					{
						ServiceName: "foo",
					},
				},
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "fOo"},
			},
			WriteRequest: structs.WriteRequest{Token: fooACLWrite.SecretID},
		}

		resp := structs.ACLToken{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.TokenSet", &req, &resp)
		require.NoError(t, err)
		require.NotEmpty(t, resp.AccessorID)
		require.NotEmpty(t, resp.SecretID)
		require.Equal(t, "foo", resp.EnterpriseMeta.Namespace)
	})

	t.Run("infer-namespace", func(t *testing.T) {
		req := structs.ACLTokenSetRequest{
			Datacenter: "dc1",
			ACLToken: structs.ACLToken{
				ServiceIdentities: []*structs.ACLServiceIdentity{
					{
						ServiceName: "foo",
					},
				},
			},
			WriteRequest: structs.WriteRequest{Token: nsACLWrite.SecretID},
		}

		resp := structs.ACLToken{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.TokenSet", &req, &resp)
		require.NoError(t, err)
		require.NotEmpty(t, resp.AccessorID)
		require.NotEmpty(t, resp.SecretID)
		require.Equal(t, "foo", resp.EnterpriseMeta.Namespace)
	})
}

func TestACLEndpoint_Enterprise_TokenDelete(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	fooACLWrite, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultMasterToken, "dc1", `namespace "foo" { acl = "write" }`)
	require.NoError(t, err)
	barACLWrite, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultMasterToken, "dc1", `namespace "bar" { acl = "write" }`)
	require.NoError(t, err)

	nsToken, err := upsertTestToken(s.codec, TestDefaultMasterToken, "dc1", func(token *structs.ACLToken) {
		token.Namespace = "foO"
	})
	require.NoError(t, err)

	nsToken2, err := upsertTestToken(s.codec, TestDefaultMasterToken, "dc1", func(token *structs.ACLToken) {
		token.Namespace = "foO"
	})
	require.NoError(t, err)

	nsACLWrite, err := upsertDelegatedACLManagementToken(s.codec, TestDefaultMasterToken, "dc1")
	require.NoError(t, err)

	t.Run("permission denied", func(t *testing.T) {
		req := structs.ACLTokenDeleteRequest{
			Datacenter:     "dc1",
			TokenID:        nsToken.AccessorID,
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
			WriteRequest:   structs.WriteRequest{Token: barACLWrite.SecretID},
		}

		var resp string

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.TokenDelete", &req, &resp)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Permission denied")
		require.Empty(t, resp)
	})

	t.Run("token-not-in-namespace", func(t *testing.T) {
		req := structs.ACLTokenDeleteRequest{
			Datacenter:     "dc1",
			TokenID:        nsToken.AccessorID,
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "bar"},
			WriteRequest:   structs.WriteRequest{Token: barACLWrite.SecretID},
		}

		var resp string

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.TokenDelete", &req, &resp)
		require.NoError(t, err)
		require.Empty(t, resp)

		_, token, err := s.srv.fsm.State().ACLTokenGetByAccessor(nil, nsToken.AccessorID, nil)
		require.NoError(t, err)
		require.NotNil(t, token)
		require.Equal(t, "foo", token.Namespace)
	})

	t.Run("delete", func(t *testing.T) {
		req := structs.ACLTokenDeleteRequest{
			Datacenter:     "dc1",
			TokenID:        nsToken.AccessorID,
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "FOo"},
			WriteRequest:   structs.WriteRequest{Token: fooACLWrite.SecretID},
		}

		var resp string

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.TokenDelete", &req, &resp)
		require.NoError(t, err)
		require.Equal(t, nsToken.AccessorID, resp)

		_, token, err := s.srv.fsm.State().ACLTokenGetByAccessor(nil, nsToken.AccessorID, nil)
		require.NoError(t, err)
		require.Nil(t, token)
	})

	t.Run("infer-namespace", func(t *testing.T) {
		req := structs.ACLTokenDeleteRequest{
			Datacenter:   "dc1",
			TokenID:      nsToken2.AccessorID,
			WriteRequest: structs.WriteRequest{Token: nsACLWrite.SecretID},
		}

		var resp string

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.TokenDelete", &req, &resp)
		require.NoError(t, err)
		require.Equal(t, nsToken2.AccessorID, resp)

		_, token, err := s.srv.fsm.State().ACLTokenGetByAccessor(nil, nsToken2.AccessorID, nil)
		require.NoError(t, err)
		require.Nil(t, token)
	})
}

func TestACLEndpoint_Enterprise_TokenList(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	for i := 0; i < 5; i++ {
		_, err := upsertTestToken(s.codec, TestDefaultMasterToken, "dc1", func(token *structs.ACLToken) {
			token.Namespace = "foo"
		})
		require.NoError(t, err)
	}

	fooACLRead, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultMasterToken, "dc1", `namespace "Foo" { acl = "read" }`)
	require.NoError(t, err)
	barACLRead, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultMasterToken, "dc1", `namespace "bar" { acl = "read" }`)
	require.NoError(t, err)

	nsACLWrite, err := upsertDelegatedACLManagementToken(s.codec, TestDefaultMasterToken, "dc1")
	require.NoError(t, err)

	t.Run("all-filtered", func(t *testing.T) {
		req := structs.ACLTokenListRequest{
			Datacenter:     "dc1",
			IncludeLocal:   true,
			IncludeGlobal:  true,
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "*"},
			QueryOptions:   structs.QueryOptions{Token: barACLRead.SecretID},
		}

		resp := structs.ACLTokenListResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.TokenList", &req, &resp)
		require.NoError(t, err)
		require.Empty(t, resp.Tokens)
	})

	t.Run("all-tokens", func(t *testing.T) {
		req := structs.ACLTokenListRequest{
			Datacenter:     "dc1",
			IncludeLocal:   true,
			IncludeGlobal:  true,
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "*"},
			QueryOptions:   structs.QueryOptions{Token: TestDefaultMasterToken},
		}

		resp := structs.ACLTokenListResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.TokenList", &req, &resp)
		require.NoError(t, err)
		// 7 from namespace foo, 1 delegate acl mgr, 2 in default that we created + master + anon
		require.Len(t, resp.Tokens, 10)
	})

	t.Run("namespace-tokens", func(t *testing.T) {
		req := structs.ACLTokenListRequest{
			Datacenter:     "dc1",
			IncludeLocal:   true,
			IncludeGlobal:  true,
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "fOo"},
			QueryOptions:   structs.QueryOptions{Token: fooACLRead.SecretID},
		}

		resp := structs.ACLTokenListResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.TokenList", &req, &resp)
		require.NoError(t, err)
		// 5 from namespace foo + the delegated acl mgr
		require.Len(t, resp.Tokens, 6)
	})

	t.Run("infer-namespace", func(t *testing.T) {
		req := structs.ACLTokenListRequest{
			Datacenter:    "dc1",
			IncludeLocal:  true,
			IncludeGlobal: true,
			QueryOptions:  structs.QueryOptions{Token: nsACLWrite.SecretID},
		}

		resp := structs.ACLTokenListResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.TokenList", &req, &resp)
		require.NoError(t, err)
		// 5 from namespace foo + the delegated manager
		require.Len(t, resp.Tokens, 6)
	})
}

func TestACLEndpoint_Enterprise_PolicyRead(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	fooACLRead, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultMasterToken, "dc1", `namespace "foo" { acl = "read" }`)
	require.NoError(t, err)
	barACLRead, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultMasterToken, "dc1", `namespace "bar" { acl = "read" }`)
	require.NoError(t, err)

	fooPolicy, err := upsertTestCustomizedPolicy(s.codec, TestDefaultMasterToken, "dc1", func(policy *structs.ACLPolicy) {
		policy.Namespace = "fOo"
		policy.Rules = `acl = "write"`
	})
	require.NoError(t, err)

	nsACLWrite, err := upsertDelegatedACLManagementToken(s.codec, TestDefaultMasterToken, "dc1")
	require.NoError(t, err)

	t.Run("permission-denied", func(t *testing.T) {
		req := structs.ACLPolicyGetRequest{
			Datacenter:     "dc1",
			PolicyID:       structs.ACLPolicyGlobalManagementID,
			QueryOptions:   structs.QueryOptions{Token: barACLRead.SecretID},
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "default"},
		}

		resp := structs.ACLPolicyResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.PolicyRead", &req, &resp)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Permission denied")
		require.Nil(t, resp.Policy)
	})

	t.Run("not-found-in-namespace", func(t *testing.T) {
		req := structs.ACLPolicyGetRequest{
			Datacenter:     "dc1",
			PolicyID:       structs.ACLPolicyGlobalManagementID,
			QueryOptions:   structs.QueryOptions{Token: TestDefaultMasterToken},
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
		}

		resp := structs.ACLPolicyResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.PolicyRead", &req, &resp)
		require.NoError(t, err)
		require.Nil(t, resp.Policy)
	})

	t.Run("success", func(t *testing.T) {
		req := structs.ACLPolicyGetRequest{
			Datacenter:     "dc1",
			PolicyID:       fooPolicy.ID,
			QueryOptions:   structs.QueryOptions{Token: fooACLRead.SecretID},
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foO"},
		}

		resp := structs.ACLPolicyResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.PolicyRead", &req, &resp)
		require.NoError(t, err)
		require.Equal(t, fooPolicy, resp.Policy)
	})

	t.Run("infer-namespace", func(t *testing.T) {
		req := structs.ACLPolicyGetRequest{
			Datacenter:   "dc1",
			PolicyID:     fooPolicy.ID,
			QueryOptions: structs.QueryOptions{Token: nsACLWrite.SecretID},
		}

		resp := structs.ACLPolicyResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.PolicyRead", &req, &resp)
		require.NoError(t, err)
		require.Equal(t, fooPolicy, resp.Policy)
	})
}

func TestACLEndpoint_Enterprise_PolicyBatchRead(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	fooPolicy, err := upsertTestCustomizedPolicy(s.codec, TestDefaultMasterToken, "dc1", func(policy *structs.ACLPolicy) {
		policy.Namespace = "foo"
		policy.Rules = `acl = "write"`
	})
	require.NoError(t, err)

	barPolicy, err := upsertTestCustomizedPolicy(s.codec, TestDefaultMasterToken, "dc1", func(policy *structs.ACLPolicy) {
		policy.Namespace = "bar"
		policy.Rules = `acl = "write"`
	})
	require.NoError(t, err)

	fooACLRead, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultMasterToken, "dc1", `namespace "foo" { acl = "read" }`)
	require.NoError(t, err)

	t.Run("unrestricted", func(t *testing.T) {
		req := structs.ACLPolicyBatchGetRequest{
			Datacenter:   "dc1",
			PolicyIDs:    []string{fooPolicy.ID, barPolicy.ID, structs.ACLPolicyGlobalManagementID},
			QueryOptions: structs.QueryOptions{Token: TestDefaultMasterToken},
		}

		resp := structs.ACLPolicyBatchResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.PolicyBatchRead", &req, &resp)
		require.NoError(t, err)
		require.Len(t, resp.Policies, 3)
	})

	t.Run("filtered", func(t *testing.T) {
		req := structs.ACLPolicyBatchGetRequest{
			Datacenter:   "dc1",
			PolicyIDs:    []string{fooPolicy.ID, barPolicy.ID, structs.ACLPolicyGlobalManagementID},
			QueryOptions: structs.QueryOptions{Token: fooACLRead.SecretID},
		}

		resp := structs.ACLPolicyBatchResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.PolicyBatchRead", &req, &resp)
		require.NoError(t, err)
		require.Len(t, resp.Policies, 1)
	})
}

func TestACLEndpoint_Enterprise_PolicySet(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	fooACLWrite, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultMasterToken, "dc1", `namespace "foo" { acl = "write" }`)
	require.NoError(t, err)
	barACLWrite, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultMasterToken, "dc1", `namespace "bar" { acl = "write" }`)
	require.NoError(t, err)

	nsACLWrite, err := upsertDelegatedACLManagementToken(s.codec, TestDefaultMasterToken, "dc1")
	require.NoError(t, err)

	t.Run("permission-denied", func(t *testing.T) {
		req := structs.ACLPolicySetRequest{
			Datacenter: "dc1",
			Policy: structs.ACLPolicy{
				Name:           "foo-acl-read",
				Rules:          `acl = "read"`,
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
			},
			WriteRequest: structs.WriteRequest{Token: barACLWrite.SecretID},
		}

		resp := structs.ACLPolicy{}

		err := msgpackrpc.CallWithCodec(s.codec, "ACL.PolicySet", &req, &resp)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Permission denied")
	})

	t.Run("no-such-namespace", func(t *testing.T) {
		req := structs.ACLPolicySetRequest{
			Datacenter: "dc1",
			Policy: structs.ACLPolicy{
				Name:           "foo-acl-read",
				Rules:          `acl = "read"`,
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "food"},
			},
			WriteRequest: structs.WriteRequest{Token: TestDefaultMasterToken},
		}

		resp := structs.ACLPolicy{}

		err := msgpackrpc.CallWithCodec(s.codec, "ACL.PolicySet", &req, &resp)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Namespace \"food\" does not exist")
	})

	t.Run("non-unique-names-cross-ns", func(t *testing.T) {
		req := structs.ACLPolicySetRequest{
			Datacenter: "dc1",
			Policy: structs.ACLPolicy{
				Name: "global-management",
				// this also is a nice check to ensure that namespace polices may optionally specify the outer namespace block
				Rules:          `namespace "foo" {acl = "read"}`,
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "Foo"},
			},
			WriteRequest: structs.WriteRequest{Token: fooACLWrite.SecretID},
		}

		resp := structs.ACLPolicy{}

		err := msgpackrpc.CallWithCodec(s.codec, "ACL.PolicySet", &req, &resp)
		require.NoError(t, err)
		require.NotEmpty(t, resp.ID)
		require.Equal(t, "foo", resp.Namespace)

		getReq := structs.ACLPolicyGetRequest{
			Datacenter:     "dc1",
			PolicyID:       resp.ID,
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "fOo"},
			QueryOptions:   structs.QueryOptions{Token: fooACLWrite.SecretID},
		}

		getResp := structs.ACLPolicyResponse{}

		require.NoError(t, msgpackrpc.CallWithCodec(s.codec, "ACL.PolicyRead", &getReq, &getResp))
		require.Equal(t, &resp, getResp.Policy)
	})

	t.Run("namespace-change", func(t *testing.T) {
		fooPolicy, err := upsertTestCustomizedPolicy(s.codec, TestDefaultMasterToken, "dc1", func(policy *structs.ACLPolicy) {
			policy.Namespace = "foo"
		})
		require.NoError(t, err)

		// this policy was inserted into the foo namespace in a previous subtest - now we want to modify it.
		req := structs.ACLPolicySetRequest{
			Datacenter: "dc1",
			Policy: structs.ACLPolicy{
				ID:             fooPolicy.ID,
				Name:           fooPolicy.Name,
				Rules:          `acl = "read"`,
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "bar"},
			},
			WriteRequest: structs.WriteRequest{Token: TestDefaultMasterToken},
		}

		resp := structs.ACLPolicy{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.PolicySet", &req, &resp)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Changing an ACL policies' namespace is not permitted")
	})

	t.Run("invalid-rules", func(t *testing.T) {
		req := structs.ACLPolicySetRequest{
			Datacenter: "dc1",
			Policy: structs.ACLPolicy{
				Name:           "invalid-rules",
				Rules:          `namespace "bar" { acl = "read" }`,
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
			},
			WriteRequest: structs.WriteRequest{Token: fooACLWrite.SecretID},
		}

		resp := structs.ACLPolicy{}

		err := msgpackrpc.CallWithCodec(s.codec, "ACL.PolicySet", &req, &resp)
		require.Error(t, err)
		require.Contains(t, err.Error(), "namespaced policy cannot define rules for other namespaces")

		req.Policy.Rules = `keyring = "write"`
		err = msgpackrpc.CallWithCodec(s.codec, "ACL.PolicySet", &req, &resp)
		require.Error(t, err)
		require.Contains(t, err.Error(), "keyring rules are not allowed in namespaced policies")

		req.Policy.Rules = `namespace_prefix "foo" { acl = "write" }`
		err = msgpackrpc.CallWithCodec(s.codec, "ACL.PolicySet", &req, &resp)
		require.Error(t, err)
		require.Contains(t, err.Error(), "namespaced policy cannot use namespace_prefix rules")
	})

	t.Run("infer-namespace", func(t *testing.T) {
		req := structs.ACLPolicySetRequest{
			Datacenter: "dc1",
			Policy: structs.ACLPolicy{
				Name:  "ns-infer",
				Rules: `acl = "write"`,
			},
			WriteRequest: structs.WriteRequest{Token: nsACLWrite.SecretID},
		}

		resp := structs.ACLPolicy{}

		err := msgpackrpc.CallWithCodec(s.codec, "ACL.PolicySet", &req, &resp)
		require.NoError(t, err)
		require.NotEmpty(t, resp.ID)
		require.Equal(t, "foo", resp.Namespace)
	})
}

func TestACLEndpoint_Enterprise_PolicyDelete(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	fooACLWrite, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultMasterToken, "dc1", `namespace "foo" { acl = "write" }`)
	require.NoError(t, err)
	barACLWrite, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultMasterToken, "dc1", `namespace "bar" { acl = "write" }`)
	require.NoError(t, err)

	fooPolicy, err := upsertTestCustomizedPolicy(s.codec, TestDefaultMasterToken, "dc1", func(policy *structs.ACLPolicy) {
		policy.Namespace = "Foo"
	})
	require.NoError(t, err)

	fooPolicy2, err := upsertTestCustomizedPolicy(s.codec, TestDefaultMasterToken, "dc1", func(policy *structs.ACLPolicy) {
		policy.Namespace = "Foo"
	})
	require.NoError(t, err)

	nsACLWrite, err := upsertDelegatedACLManagementToken(s.codec, TestDefaultMasterToken, "dc1")
	require.NoError(t, err)

	t.Run("permission-denied", func(t *testing.T) {
		req := structs.ACLPolicyDeleteRequest{
			Datacenter:     "dc1",
			WriteRequest:   structs.WriteRequest{Token: barACLWrite.SecretID},
			PolicyID:       fooPolicy.ID,
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foO"},
		}

		resp := ""

		err := msgpackrpc.CallWithCodec(s.codec, "ACL.PolicyDelete", &req, &resp)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Permission denied")
	})

	t.Run("policy-not-in-ns", func(t *testing.T) {
		req := structs.ACLPolicyDeleteRequest{
			Datacenter:     "dc1",
			WriteRequest:   structs.WriteRequest{Token: barACLWrite.SecretID},
			PolicyID:       fooPolicy.ID,
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "bar"},
		}

		resp := ""

		err := msgpackrpc.CallWithCodec(s.codec, "ACL.PolicyDelete", &req, &resp)
		require.NoError(t, err)
		require.Empty(t, resp)

		getReq := structs.ACLPolicyGetRequest{
			Datacenter:     "dc1",
			PolicyID:       fooPolicy.ID,
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "fOo"},
			QueryOptions:   structs.QueryOptions{Token: fooACLWrite.SecretID},
		}

		getResp := structs.ACLPolicyResponse{}

		require.NoError(t, msgpackrpc.CallWithCodec(s.codec, "ACL.PolicyRead", &getReq, &getResp))
		require.NotNil(t, getResp.Policy)
	})

	t.Run("success", func(t *testing.T) {
		req := structs.ACLPolicyDeleteRequest{
			Datacenter:     "dc1",
			WriteRequest:   structs.WriteRequest{Token: fooACLWrite.SecretID},
			PolicyID:       fooPolicy.ID,
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "fOO"},
		}

		resp := ""

		err := msgpackrpc.CallWithCodec(s.codec, "ACL.PolicyDelete", &req, &resp)
		require.NoError(t, err)
		require.Equal(t, fooPolicy.Name, resp)

		getReq := structs.ACLPolicyGetRequest{
			Datacenter:     "dc1",
			PolicyID:       fooPolicy.ID,
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foO"},
			QueryOptions:   structs.QueryOptions{Token: fooACLWrite.SecretID},
		}

		getResp := structs.ACLPolicyResponse{}

		require.NoError(t, msgpackrpc.CallWithCodec(s.codec, "ACL.PolicyRead", &getReq, &getResp))
		require.Nil(t, getResp.Policy)
	})

	t.Run("infer-namespace", func(t *testing.T) {
		req := structs.ACLPolicyDeleteRequest{
			Datacenter:   "dc1",
			WriteRequest: structs.WriteRequest{Token: nsACLWrite.SecretID},
			PolicyID:     fooPolicy2.ID,
		}

		resp := ""

		err := msgpackrpc.CallWithCodec(s.codec, "ACL.PolicyDelete", &req, &resp)
		require.NoError(t, err)
		require.Equal(t, fooPolicy2.Name, resp)

		getReq := structs.ACLPolicyGetRequest{
			Datacenter:     "dc1",
			PolicyID:       fooPolicy2.ID,
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foO"},
			QueryOptions:   structs.QueryOptions{Token: fooACLWrite.SecretID},
		}

		getResp := structs.ACLPolicyResponse{}

		require.NoError(t, msgpackrpc.CallWithCodec(s.codec, "ACL.PolicyRead", &getReq, &getResp))
		require.Nil(t, getResp.Policy)
	})
}

func TestACLEndpoint_Enterprise_PolicyList(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	_, err := upsertTestCustomizedPolicy(s.codec, TestDefaultMasterToken, "dc1", func(policy *structs.ACLPolicy) {
		policy.Namespace = "foo"
		policy.Rules = `acl = "write"`
	})
	require.NoError(t, err)

	_, err = upsertTestCustomizedPolicy(s.codec, TestDefaultMasterToken, "dc1", func(policy *structs.ACLPolicy) {
		policy.Namespace = "bar"
		policy.Rules = `acl = "write"`
	})
	require.NoError(t, err)

	fooACLRead, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultMasterToken, "dc1", `namespace "foo" { acl = "read" }`)
	require.NoError(t, err)

	nsACLWrite, err := upsertDelegatedACLManagementToken(s.codec, TestDefaultMasterToken, "dc1")
	require.NoError(t, err)

	t.Run("wildcard", func(t *testing.T) {
		req := structs.ACLPolicyListRequest{
			Datacenter:     "dc1",
			QueryOptions:   structs.QueryOptions{Token: TestDefaultMasterToken},
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "*"},
		}

		resp := structs.ACLPolicyListResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.PolicyList", &req, &resp)
		require.NoError(t, err)
		// global-management + the 2 we just inserted and the 1 inserted when creating the fooACLRead token + 2 for the foo/bar namespaces
		require.Len(t, resp.Policies, 6)
	})

	t.Run("acl-filtered", func(t *testing.T) {
		req := structs.ACLPolicyListRequest{
			Datacenter:     "dc1",
			QueryOptions:   structs.QueryOptions{Token: fooACLRead.SecretID},
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "*"},
		}

		resp := structs.ACLPolicyBatchResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.PolicyList", &req, &resp)
		require.NoError(t, err)
		// just the two we have permissions to see
		require.Len(t, resp.Policies, 2)
	})

	t.Run("user-filtered", func(t *testing.T) {
		req := structs.ACLPolicyListRequest{
			Datacenter:     "dc1",
			QueryOptions:   structs.QueryOptions{Token: TestDefaultMasterToken},
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foO"},
		}

		resp := structs.ACLPolicyBatchResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.PolicyList", &req, &resp)
		require.NoError(t, err)
		// just the two from the target namespace
		require.Len(t, resp.Policies, 2)
	})

	t.Run("infer-namespace", func(t *testing.T) {
		req := structs.ACLPolicyListRequest{
			Datacenter:   "dc1",
			QueryOptions: structs.QueryOptions{Token: nsACLWrite.SecretID},
		}

		resp := structs.ACLPolicyBatchResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.PolicyList", &req, &resp)
		require.NoError(t, err)
		// just the two from the target namespace
		require.Len(t, resp.Policies, 2)
	})
}

// NOTE: ACL.PolicyResolve carries no modifications whatsoever for enterprise specific features and really just
// uses the ACLResolver to determine the list of policies for a given identity. Therefore no special testing
// will be done here but rather the ACLResolver will have enterprise specific tests.

func TestACLEndpoint_Enterprise_RoleRead(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	fooACLRead, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultMasterToken, "dc1", `namespace "foo" { acl = "read" }`)
	require.NoError(t, err)
	barACLRead, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultMasterToken, "dc1", `namespace "bar" { acl = "read" }`)
	require.NoError(t, err)

	fooRole, err := upsertTestCustomizedRole(s.codec, TestDefaultMasterToken, "dc1", func(role *structs.ACLRole) {
		role.Namespace = "FOO"
	})
	require.NoError(t, err)

	nsACLWrite, err := upsertDelegatedACLManagementToken(s.codec, TestDefaultMasterToken, "dc1")
	require.NoError(t, err)

	t.Run("permission-denied", func(t *testing.T) {
		req := structs.ACLRoleGetRequest{
			Datacenter:     "dc1",
			RoleID:         fooRole.ID,
			QueryOptions:   structs.QueryOptions{Token: barACLRead.SecretID},
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
		}

		resp := structs.ACLRoleResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.RoleRead", &req, &resp)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Permission denied")
		require.Nil(t, resp.Role)
	})

	t.Run("not-found-in-namespace", func(t *testing.T) {
		req := structs.ACLRoleGetRequest{
			Datacenter:     "dc1",
			RoleID:         fooRole.ID,
			QueryOptions:   structs.QueryOptions{Token: barACLRead.SecretID},
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "bar"},
		}

		resp := structs.ACLRoleResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.RoleRead", &req, &resp)
		require.NoError(t, err)
		require.Nil(t, resp.Role)

		req.RoleID = ""
		req.RoleName = fooRole.Name

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.RoleRead", &req, &resp)
		require.NoError(t, err)
		require.Nil(t, resp.Role)
	})

	t.Run("success", func(t *testing.T) {
		req := structs.ACLRoleGetRequest{
			Datacenter:     "dc1",
			RoleID:         fooRole.ID,
			QueryOptions:   structs.QueryOptions{Token: fooACLRead.SecretID},
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foO"},
		}

		resp := structs.ACLRoleResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.RoleRead", &req, &resp)
		require.NoError(t, err)
		require.Equal(t, fooRole, resp.Role)

		req.RoleID = ""
		req.RoleName = fooRole.Name
		resp = structs.ACLRoleResponse{}
		err = msgpackrpc.CallWithCodec(s.codec, "ACL.RoleRead", &req, &resp)
		require.NoError(t, err)
		require.Equal(t, fooRole, resp.Role)
	})

	t.Run("success", func(t *testing.T) {
		req := structs.ACLRoleGetRequest{
			Datacenter:   "dc1",
			RoleID:       fooRole.ID,
			QueryOptions: structs.QueryOptions{Token: nsACLWrite.SecretID},
		}

		resp := structs.ACLRoleResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.RoleRead", &req, &resp)
		require.NoError(t, err)
		require.Equal(t, fooRole, resp.Role)

		req.RoleID = ""
		req.RoleName = fooRole.Name
		resp = structs.ACLRoleResponse{}
		err = msgpackrpc.CallWithCodec(s.codec, "ACL.RoleRead", &req, &resp)
		require.NoError(t, err)
		require.Equal(t, fooRole, resp.Role)
	})
}

func TestACLEndpoint_Enterprise_RoleBatchRead(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	defaultRole, err := upsertTestRole(s.codec, TestDefaultMasterToken, "dc1")
	require.NoError(t, err)

	fooRole, err := upsertTestCustomizedRole(s.codec, TestDefaultMasterToken, "dc1", func(role *structs.ACLRole) {
		role.Namespace = "fOo"
	})
	require.NoError(t, err)

	barRole, err := upsertTestCustomizedRole(s.codec, TestDefaultMasterToken, "dc1", func(role *structs.ACLRole) {
		role.Namespace = "bar"
	})
	require.NoError(t, err)

	fooACLRead, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultMasterToken, "dc1", `namespace "foo" { acl = "read" }`)
	require.NoError(t, err)

	t.Run("unrestricted", func(t *testing.T) {
		req := structs.ACLRoleBatchGetRequest{
			Datacenter:   "dc1",
			RoleIDs:      []string{fooRole.ID, barRole.ID, defaultRole.ID},
			QueryOptions: structs.QueryOptions{Token: TestDefaultMasterToken},
		}

		resp := structs.ACLRoleBatchResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.RoleBatchRead", &req, &resp)
		require.NoError(t, err)
		require.Len(t, resp.Roles, 3)
	})

	t.Run("filtered", func(t *testing.T) {
		req := structs.ACLRoleBatchGetRequest{
			Datacenter:   "dc1",
			RoleIDs:      []string{fooRole.ID, barRole.ID, defaultRole.ID},
			QueryOptions: structs.QueryOptions{Token: fooACLRead.SecretID},
		}

		resp := structs.ACLRoleBatchResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.RoleBatchRead", &req, &resp)
		require.NoError(t, err)
		require.Len(t, resp.Roles, 1)
	})
}

func TestACLEndpoint_Enterprise_RoleSet(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	fooACLWrite, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultMasterToken, "dc1", `namespace "foo" { acl = "write" }`)
	require.NoError(t, err)
	barACLWrite, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultMasterToken, "dc1", `namespace "bar" { acl = "write" }`)
	require.NoError(t, err)

	nsACLWrite, err := upsertDelegatedACLManagementToken(s.codec, TestDefaultMasterToken, "dc1")
	require.NoError(t, err)

	t.Run("permission-denied", func(t *testing.T) {
		req := structs.ACLRoleSetRequest{
			Datacenter: "dc1",
			Role: structs.ACLRole{
				Name:           "foo-acl-read",
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
			},
			WriteRequest: structs.WriteRequest{Token: barACLWrite.SecretID},
		}

		resp := structs.ACLRole{}

		err := msgpackrpc.CallWithCodec(s.codec, "ACL.RoleSet", &req, &resp)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Permission denied")
	})

	t.Run("no-such-namespace", func(t *testing.T) {
		req := structs.ACLRoleSetRequest{
			Datacenter: "dc1",
			Role: structs.ACLRole{
				Name:           "foo-acl-read",
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "food"},
			},
			WriteRequest: structs.WriteRequest{Token: TestDefaultMasterToken},
		}

		resp := structs.ACLRole{}

		err := msgpackrpc.CallWithCodec(s.codec, "ACL.RoleSet", &req, &resp)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Namespace \"food\" does not exist")
	})

	t.Run("non-unique-names-cross-ns", func(t *testing.T) {
		req := structs.ACLRoleSetRequest{
			Datacenter: "dc1",
			Role: structs.ACLRole{
				Name:           "test",
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "fOO"},
			},
			WriteRequest: structs.WriteRequest{Token: fooACLWrite.SecretID},
		}

		fooRole := structs.ACLRole{}

		err := msgpackrpc.CallWithCodec(s.codec, "ACL.RoleSet", &req, &fooRole)
		require.NoError(t, err)
		require.NotEmpty(t, fooRole.ID)
		require.Equal(t, "foo", fooRole.Namespace)

		req = structs.ACLRoleSetRequest{
			Datacenter: "dc1",
			Role: structs.ACLRole{
				Name:           "test",
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "bar"},
			},
			WriteRequest: structs.WriteRequest{Token: barACLWrite.SecretID},
		}

		barRole := structs.ACLRole{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.RoleSet", &req, &barRole)
		require.NoError(t, err)
		require.NotEmpty(t, barRole.ID)
		require.Equal(t, "bar", barRole.Namespace)

		getReq := structs.ACLRoleGetRequest{
			Datacenter:     "dc1",
			RoleName:       "test",
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "FOo"},
			QueryOptions:   structs.QueryOptions{Token: fooACLWrite.SecretID},
		}

		rfooRole := structs.ACLRoleResponse{}

		require.NoError(t, msgpackrpc.CallWithCodec(s.codec, "ACL.RoleRead", &getReq, &rfooRole))
		require.Equal(t, &fooRole, rfooRole.Role)

		getReq = structs.ACLRoleGetRequest{
			Datacenter:     "dc1",
			RoleName:       "test",
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "bar"},
			QueryOptions:   structs.QueryOptions{Token: barACLWrite.SecretID},
		}

		rbarRole := structs.ACLRoleResponse{}

		require.NoError(t, msgpackrpc.CallWithCodec(s.codec, "ACL.RoleRead", &getReq, &rbarRole))
		require.Equal(t, &barRole, rbarRole.Role)
	})

	t.Run("namespace-change", func(t *testing.T) {
		fooRole, err := upsertTestCustomizedRole(s.codec, TestDefaultMasterToken, "dc1", func(role *structs.ACLRole) {
			role.Namespace = "foo"
		})
		require.NoError(t, err)

		req := structs.ACLRoleSetRequest{
			Datacenter: "dc1",
			Role: structs.ACLRole{
				ID:             fooRole.ID,
				Name:           fooRole.Name,
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "bar"},
			},
			WriteRequest: structs.WriteRequest{Token: TestDefaultMasterToken},
		}

		resp := structs.ACLRole{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.RoleSet", &req, &resp)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Changing an ACL role's namespace is not permitted")
	})

	t.Run("policy-not-found-in-ns", func(t *testing.T) {
		fooPolicy, err := upsertTestCustomizedPolicy(s.codec, TestDefaultMasterToken, "dc1", func(policy *structs.ACLPolicy) {
			policy.Namespace = "foo"
		})
		require.NoError(t, err)

		req := structs.ACLRoleSetRequest{
			Datacenter: "dc1",
			Role: structs.ACLRole{
				Name: "invalid-link",
				Policies: []structs.ACLRolePolicyLink{
					{
						ID: fooPolicy.ID,
					},
				},
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "bar"},
			},
			WriteRequest: structs.WriteRequest{Token: TestDefaultMasterToken},
		}

		resp := structs.ACLRole{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.RoleSet", &req, &resp)
		require.Error(t, err)
		require.Contains(t, err.Error(), "No such policy with ID")
	})

	t.Run("infer-namespace", func(t *testing.T) {
		req := structs.ACLRoleSetRequest{
			Datacenter: "dc1",
			Role: structs.ACLRole{
				Name: "infer",
			},
			WriteRequest: structs.WriteRequest{Token: nsACLWrite.SecretID},
		}

		fooRole := structs.ACLRole{}

		err := msgpackrpc.CallWithCodec(s.codec, "ACL.RoleSet", &req, &fooRole)
		require.NoError(t, err)
		require.NotEmpty(t, fooRole.ID)
		require.Equal(t, "foo", fooRole.Namespace)
	})
}

func TestACLEndpoint_Enterprise_RoleDelete(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	fooACLWrite, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultMasterToken, "dc1", `namespace "foo" { acl = "write" }`)
	require.NoError(t, err)
	barACLWrite, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultMasterToken, "dc1", `namespace "bar" { acl = "write" }`)
	require.NoError(t, err)

	fooRole, err := upsertTestCustomizedRole(s.codec, TestDefaultMasterToken, "dc1", func(role *structs.ACLRole) {
		role.Namespace = "foO"
	})
	require.NoError(t, err)

	fooRole2, err := upsertTestCustomizedRole(s.codec, TestDefaultMasterToken, "dc1", func(role *structs.ACLRole) {
		role.Namespace = "foO"
	})
	require.NoError(t, err)

	nsACLWrite, err := upsertDelegatedACLManagementToken(s.codec, TestDefaultMasterToken, "dc1")
	require.NoError(t, err)

	t.Run("permission-denied", func(t *testing.T) {
		req := structs.ACLRoleDeleteRequest{
			Datacenter:     "dc1",
			WriteRequest:   structs.WriteRequest{Token: barACLWrite.SecretID},
			RoleID:         fooRole.ID,
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
		}

		resp := ""

		err := msgpackrpc.CallWithCodec(s.codec, "ACL.RoleDelete", &req, &resp)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Permission denied")
	})

	t.Run("role-not-in-ns", func(t *testing.T) {
		req := structs.ACLRoleDeleteRequest{
			Datacenter:     "dc1",
			WriteRequest:   structs.WriteRequest{Token: barACLWrite.SecretID},
			RoleID:         fooRole.ID,
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "bar"},
		}

		resp := ""

		err := msgpackrpc.CallWithCodec(s.codec, "ACL.RoleDelete", &req, &resp)
		require.NoError(t, err)
		require.Empty(t, resp)

		getReq := structs.ACLRoleGetRequest{
			Datacenter:     "dc1",
			RoleID:         fooRole.ID,
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
			QueryOptions:   structs.QueryOptions{Token: fooACLWrite.SecretID},
		}

		getResp := structs.ACLRoleResponse{}

		require.NoError(t, msgpackrpc.CallWithCodec(s.codec, "ACL.RoleRead", &getReq, &getResp))
		require.NotNil(t, getResp.Role)
	})

	t.Run("success", func(t *testing.T) {
		req := structs.ACLRoleDeleteRequest{
			Datacenter:     "dc1",
			WriteRequest:   structs.WriteRequest{Token: fooACLWrite.SecretID},
			RoleID:         fooRole.ID,
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "FOO"},
		}

		resp := ""

		err := msgpackrpc.CallWithCodec(s.codec, "ACL.RoleDelete", &req, &resp)
		require.NoError(t, err)
		require.Equal(t, fooRole.Name, resp)

		getReq := structs.ACLRoleGetRequest{
			Datacenter:     "dc1",
			RoleID:         fooRole.ID,
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
			QueryOptions:   structs.QueryOptions{Token: fooACLWrite.SecretID},
		}

		getResp := structs.ACLRoleResponse{}

		require.NoError(t, msgpackrpc.CallWithCodec(s.codec, "ACL.RoleRead", &getReq, &getResp))
		require.Nil(t, getResp.Role)
	})

	t.Run("infer-namespace", func(t *testing.T) {
		req := structs.ACLRoleDeleteRequest{
			Datacenter:   "dc1",
			WriteRequest: structs.WriteRequest{Token: nsACLWrite.SecretID},
			RoleID:       fooRole2.ID,
		}

		resp := ""

		err := msgpackrpc.CallWithCodec(s.codec, "ACL.RoleDelete", &req, &resp)
		require.NoError(t, err)
		require.Equal(t, fooRole2.Name, resp)

		getReq := structs.ACLRoleGetRequest{
			Datacenter:     "dc1",
			RoleID:         fooRole2.ID,
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
			QueryOptions:   structs.QueryOptions{Token: fooACLWrite.SecretID},
		}

		getResp := structs.ACLRoleResponse{}

		require.NoError(t, msgpackrpc.CallWithCodec(s.codec, "ACL.RoleRead", &getReq, &getResp))
		require.Nil(t, getResp.Role)
	})
}

func TestACLEndpoint_Enterprise_RoleList(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	_, err := upsertTestCustomizedRole(s.codec, TestDefaultMasterToken, "dc1", func(role *structs.ACLRole) {
		role.Namespace = "foo"
	})
	require.NoError(t, err)

	_, err = upsertTestCustomizedRole(s.codec, TestDefaultMasterToken, "dc1", func(role *structs.ACLRole) {
		role.Namespace = "bar"
	})
	require.NoError(t, err)

	fooACLRead, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultMasterToken, "dc1", `namespace "foo" { acl = "read" }`)
	require.NoError(t, err)

	nsACLWrite, err := upsertDelegatedACLManagementToken(s.codec, TestDefaultMasterToken, "dc1")
	require.NoError(t, err)

	t.Run("wildcard", func(t *testing.T) {
		req := structs.ACLRoleListRequest{
			Datacenter:     "dc1",
			QueryOptions:   structs.QueryOptions{Token: TestDefaultMasterToken},
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "*"},
		}

		resp := structs.ACLRoleListResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.RoleList", &req, &resp)
		require.NoError(t, err)
		// both the ones we just inserted from both namespaces
		require.Len(t, resp.Roles, 2)
	})

	t.Run("acl-filtered", func(t *testing.T) {
		req := structs.ACLRoleListRequest{
			Datacenter:     "dc1",
			QueryOptions:   structs.QueryOptions{Token: fooACLRead.SecretID},
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "*"},
		}

		resp := structs.ACLRoleListResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.RoleList", &req, &resp)
		require.NoError(t, err)
		// just the one we have permissions to see
		require.Len(t, resp.Roles, 1)
	})

	t.Run("user-filtered", func(t *testing.T) {
		req := structs.ACLRoleListRequest{
			Datacenter:     "dc1",
			QueryOptions:   structs.QueryOptions{Token: TestDefaultMasterToken},
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "FOO"},
		}

		resp := structs.ACLRoleListResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.RoleList", &req, &resp)
		require.NoError(t, err)
		// just the one from the target namespace
		require.Len(t, resp.Roles, 1)
	})

	t.Run("infer-namespace", func(t *testing.T) {
		req := structs.ACLRoleListRequest{
			Datacenter:   "dc1",
			QueryOptions: structs.QueryOptions{Token: nsACLWrite.SecretID},
		}

		resp := structs.ACLRoleListResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.RoleList", &req, &resp)
		require.NoError(t, err)
		// just the one from the target namespace
		require.Len(t, resp.Roles, 1)
	})
}

// NOTE: ACL.RoleResolve carries no modifications whatsoever for enterprise specific features and really just
// uses the ACLResolver to determine the list of roles for a given identity. Therefore no special testing
// will be done here but rather the ACLResolver will have enterprise specific tests.

func TestACLEndpoint_Enterprise_AuthMethodRead(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	fooACLRead, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultMasterToken, "dc1", `namespace "foo" { acl = "read" }`)
	require.NoError(t, err)
	barACLRead, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultMasterToken, "dc1", `namespace "bar" { acl = "read" }`)
	require.NoError(t, err)

	fooMethod, err := upsertTestCustomizedAuthMethod(s.codec, TestDefaultMasterToken, "dc1", func(method *structs.ACLAuthMethod) {
		method.Namespace = "fOo"
	})
	require.NoError(t, err)

	nsACLWrite, err := upsertDelegatedACLManagementToken(s.codec, TestDefaultMasterToken, "dc1")
	require.NoError(t, err)

	t.Run("permission-denied", func(t *testing.T) {
		req := structs.ACLAuthMethodGetRequest{
			Datacenter:     "dc1",
			AuthMethodName: fooMethod.Name,
			QueryOptions:   structs.QueryOptions{Token: barACLRead.SecretID},
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
		}

		resp := structs.ACLAuthMethodResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.AuthMethodRead", &req, &resp)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Permission denied")
		require.Nil(t, resp.AuthMethod)
	})

	t.Run("not-found-in-namespace", func(t *testing.T) {
		req := structs.ACLAuthMethodGetRequest{
			Datacenter:     "dc1",
			AuthMethodName: fooMethod.Name,
			QueryOptions:   structs.QueryOptions{Token: barACLRead.SecretID},
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "bar"},
		}

		resp := structs.ACLAuthMethodResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.AuthMethodRead", &req, &resp)
		require.NoError(t, err)
		require.Nil(t, resp.AuthMethod)
	})

	t.Run("success", func(t *testing.T) {
		req := structs.ACLAuthMethodGetRequest{
			Datacenter:     "dc1",
			AuthMethodName: fooMethod.Name,
			QueryOptions:   structs.QueryOptions{Token: fooACLRead.SecretID},
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "FOO"},
		}

		resp := structs.ACLAuthMethodResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.AuthMethodRead", &req, &resp)
		require.NoError(t, err)
		require.Equal(t, fooMethod, resp.AuthMethod)
	})

	t.Run("infer-namespace", func(t *testing.T) {
		req := structs.ACLAuthMethodGetRequest{
			Datacenter:     "dc1",
			AuthMethodName: fooMethod.Name,
			QueryOptions:   structs.QueryOptions{Token: nsACLWrite.SecretID},
		}

		resp := structs.ACLAuthMethodResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.AuthMethodRead", &req, &resp)
		require.NoError(t, err)
		require.Equal(t, fooMethod, resp.AuthMethod)
	})
}

func TestACLEndpoint_Enterprise_AuthMethodSet(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	fooACLWrite, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultMasterToken, "dc1", `namespace "foo" { acl = "write" }`)
	require.NoError(t, err)
	barACLWrite, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultMasterToken, "dc1", `namespace "bar" { acl = "write" }`)
	require.NoError(t, err)

	nsACLWrite, err := upsertDelegatedACLManagementToken(s.codec, TestDefaultMasterToken, "dc1")
	require.NoError(t, err)

	t.Run("permission-denied", func(t *testing.T) {
		req := structs.ACLAuthMethodSetRequest{
			Datacenter: "dc1",
			AuthMethod: structs.ACLAuthMethod{
				Name:           "foo",
				Type:           "testing",
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
			},
			WriteRequest: structs.WriteRequest{Token: barACLWrite.SecretID},
		}

		resp := structs.ACLAuthMethod{}

		err := msgpackrpc.CallWithCodec(s.codec, "ACL.AuthMethodSet", &req, &resp)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Permission denied")
	})

	t.Run("no-such-namespace", func(t *testing.T) {
		req := structs.ACLAuthMethodSetRequest{
			Datacenter: "dc1",
			AuthMethod: structs.ACLAuthMethod{
				Name:           "foo",
				Type:           "testing",
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "food"},
			},
			WriteRequest: structs.WriteRequest{Token: TestDefaultMasterToken},
		}

		resp := structs.ACLAuthMethod{}

		err := msgpackrpc.CallWithCodec(s.codec, "ACL.AuthMethodSet", &req, &resp)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Namespace \"food\" does not exist")
	})

	t.Run("non-unique-names-cross-ns", func(t *testing.T) {
		req := structs.ACLAuthMethodSetRequest{
			Datacenter: "dc1",
			AuthMethod: structs.ACLAuthMethod{
				Name:           "foo",
				Type:           "testing",
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "fOo"},
			},
			WriteRequest: structs.WriteRequest{Token: fooACLWrite.SecretID},
		}

		fooMethod := structs.ACLAuthMethod{}

		err := msgpackrpc.CallWithCodec(s.codec, "ACL.AuthMethodSet", &req, &fooMethod)
		require.NoError(t, err)
		require.Equal(t, "foo", fooMethod.Name)
		require.Equal(t, "foo", fooMethod.Namespace)

		req.AuthMethod.Namespace = "bar"
		req.WriteRequest.Token = barACLWrite.SecretID

		barMethod := structs.ACLAuthMethod{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.AuthMethodSet", &req, &barMethod)
		require.NoError(t, err)
		require.Equal(t, "foo", barMethod.Name)
		require.Equal(t, "bar", barMethod.Namespace)

		hasMethodInNamespace := func(t *testing.T, name, namespace string) {
			t.Helper()
			req := structs.ACLAuthMethodGetRequest{
				Datacenter:     "dc1",
				AuthMethodName: name,
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: namespace},
				QueryOptions:   structs.QueryOptions{Token: TestDefaultMasterToken},
			}

			resp := structs.ACLAuthMethodResponse{}

			require.NoError(t, msgpackrpc.CallWithCodec(s.codec, "ACL.AuthMethodRead", &req, &resp))
			require.Equal(t, name, resp.AuthMethod.Name)
			require.Equal(t, namespace, resp.AuthMethod.Namespace)
		}

		hasMethodInNamespace(t, "foo", "foo")
		hasMethodInNamespace(t, "foo", "bar")
	})

	t.Run("infer-namespace", func(t *testing.T) {
		req := structs.ACLAuthMethodSetRequest{
			Datacenter: "dc1",
			AuthMethod: structs.ACLAuthMethod{
				Name: "foo",
				Type: "testing",
			},
			WriteRequest: structs.WriteRequest{Token: nsACLWrite.SecretID},
		}

		fooMethod := structs.ACLAuthMethod{}

		err := msgpackrpc.CallWithCodec(s.codec, "ACL.AuthMethodSet", &req, &fooMethod)
		require.NoError(t, err)
		require.Equal(t, "foo", fooMethod.Name)
		require.Equal(t, "foo", fooMethod.Namespace)
	})

	t.Run("bind-namespace-fails-in-nondefault-ns", func(t *testing.T) {
		req := structs.ACLAuthMethodSetRequest{
			Datacenter: "dc1",
			AuthMethod: structs.ACLAuthMethod{
				Name: "foo",
				Type: "testing",
				ACLAuthMethodEnterpriseFields: structs.ACLAuthMethodEnterpriseFields{
					NamespaceRules: []*structs.ACLAuthMethodNamespaceRule{
						{Selector: "", BindNamespace: "${serviceaccount.namespace}"},
					},
				},
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "fOo"},
			},
			WriteRequest: structs.WriteRequest{Token: TestDefaultMasterToken},
		}

		fooMethod := structs.ACLAuthMethod{}

		err := msgpackrpc.CallWithCodec(s.codec, "ACL.AuthMethodSet", &req, &fooMethod)
		testutil.RequireErrorContains(t, err, "Invalid Auth Method: NamespaceRules are only allowed in default namespace")
	})

	t.Run("bind-namespace-fails-bad-bind-namespace", func(t *testing.T) {
		req := structs.ACLAuthMethodSetRequest{
			Datacenter: "dc1",
			AuthMethod: structs.ACLAuthMethod{
				Name: "foo",
				Type: "testing",
				ACLAuthMethodEnterpriseFields: structs.ACLAuthMethodEnterpriseFields{
					NamespaceRules: []*structs.ACLAuthMethodNamespaceRule{
						{Selector: "", BindNamespace: "${serviceaccount.namespace"},
					},
				},
			},
			WriteRequest: structs.WriteRequest{Token: TestDefaultMasterToken},
		}

		fooMethod := structs.ACLAuthMethod{}

		err := msgpackrpc.CallWithCodec(s.codec, "ACL.AuthMethodSet", &req, &fooMethod)
		testutil.RequireErrorContains(t, err, "Invalid Auth Method: invalid NamespaceRules[0].BindNamespace: parse error")
	})

	t.Run("bind-namespace-fails-bad-selector", func(t *testing.T) {
		req := structs.ACLAuthMethodSetRequest{
			Datacenter: "dc1",
			AuthMethod: structs.ACLAuthMethod{
				Name: "foo",
				Type: "testing",
				ACLAuthMethodEnterpriseFields: structs.ACLAuthMethodEnterpriseFields{
					NamespaceRules: []*structs.ACLAuthMethodNamespaceRule{
						{Selector: "@@@@@@@@@@@@", BindNamespace: "${serviceaccount.namespace}"},
					},
				},
			},
			WriteRequest: structs.WriteRequest{Token: TestDefaultMasterToken},
		}

		fooMethod := structs.ACLAuthMethod{}

		err := msgpackrpc.CallWithCodec(s.codec, "ACL.AuthMethodSet", &req, &fooMethod)
		testutil.RequireErrorContains(t, err, "Invalid Auth Method: invalid NamespaceRules[0].Selector")
	})

	t.Run("bind-namespace-ok", func(t *testing.T) {
		req := structs.ACLAuthMethodSetRequest{
			Datacenter: "dc1",
			AuthMethod: structs.ACLAuthMethod{
				Name: "foo",
				Type: "testing",
				ACLAuthMethodEnterpriseFields: structs.ACLAuthMethodEnterpriseFields{
					NamespaceRules: []*structs.ACLAuthMethodNamespaceRule{
						{Selector: "serviceaccount.namespace == foo", BindNamespace: "${serviceaccount.namespace}"},
					},
				},
			},
			WriteRequest: structs.WriteRequest{Token: TestDefaultMasterToken},
		}

		fooMethod := structs.ACLAuthMethod{}

		err := msgpackrpc.CallWithCodec(s.codec, "ACL.AuthMethodSet", &req, &fooMethod)
		require.NoError(t, err)
	})
}

func TestACLEndpoint_Enterprise_AuthMethodDelete(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	fooACLWrite, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultMasterToken, "dc1", `namespace "foo" { acl = "write" }`)
	require.NoError(t, err)
	barACLWrite, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultMasterToken, "dc1", `namespace "bar" { acl = "write" }`)
	require.NoError(t, err)

	fooMethod, err := upsertTestCustomizedAuthMethod(s.codec, TestDefaultMasterToken, "dc1", func(method *structs.ACLAuthMethod) {
		method.Namespace = "foo"
	})
	require.NoError(t, err)

	fooMethod2, err := upsertTestCustomizedAuthMethod(s.codec, TestDefaultMasterToken, "dc1", func(method *structs.ACLAuthMethod) {
		method.Namespace = "foo"
	})
	require.NoError(t, err)

	nsACLWrite, err := upsertDelegatedACLManagementToken(s.codec, TestDefaultMasterToken, "dc1")
	require.NoError(t, err)

	t.Run("permission-denied", func(t *testing.T) {
		req := structs.ACLAuthMethodDeleteRequest{
			Datacenter:     "dc1",
			WriteRequest:   structs.WriteRequest{Token: barACLWrite.SecretID},
			AuthMethodName: fooMethod.Name,
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
		}

		resp := false

		err := msgpackrpc.CallWithCodec(s.codec, "ACL.AuthMethodDelete", &req, &resp)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Permission denied")
	})

	t.Run("method-not-in-ns", func(t *testing.T) {
		req := structs.ACLAuthMethodDeleteRequest{
			Datacenter:     "dc1",
			WriteRequest:   structs.WriteRequest{Token: barACLWrite.SecretID},
			AuthMethodName: fooMethod.Name,
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "bar"},
		}

		resp := false

		err := msgpackrpc.CallWithCodec(s.codec, "ACL.AuthMethodDelete", &req, &resp)
		require.NoError(t, err)
		require.False(t, resp)

		getReq := structs.ACLAuthMethodGetRequest{
			Datacenter:     "dc1",
			AuthMethodName: fooMethod.Name,
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
			QueryOptions:   structs.QueryOptions{Token: fooACLWrite.SecretID},
		}

		getResp := structs.ACLAuthMethodResponse{}

		require.NoError(t, msgpackrpc.CallWithCodec(s.codec, "ACL.AuthMethodRead", &getReq, &getResp))
		require.NotNil(t, getResp.AuthMethod)
	})

	t.Run("success", func(t *testing.T) {
		req := structs.ACLAuthMethodDeleteRequest{
			Datacenter:     "dc1",
			WriteRequest:   structs.WriteRequest{Token: fooACLWrite.SecretID},
			AuthMethodName: fooMethod.Name,
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "FOO"},
		}

		resp := false

		err := msgpackrpc.CallWithCodec(s.codec, "ACL.AuthMethodDelete", &req, &resp)
		require.NoError(t, err)
		require.True(t, resp)

		getReq := structs.ACLAuthMethodGetRequest{
			Datacenter:     "dc1",
			AuthMethodName: fooMethod.Name,
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
			QueryOptions:   structs.QueryOptions{Token: fooACLWrite.SecretID},
		}

		getResp := structs.ACLAuthMethodResponse{}

		require.NoError(t, msgpackrpc.CallWithCodec(s.codec, "ACL.AuthMethodRead", &getReq, &getResp))
		require.Nil(t, getResp.AuthMethod)
	})

	t.Run("infer-namespace", func(t *testing.T) {
		req := structs.ACLAuthMethodDeleteRequest{
			Datacenter:     "dc1",
			WriteRequest:   structs.WriteRequest{Token: nsACLWrite.SecretID},
			AuthMethodName: fooMethod2.Name,
		}

		resp := false

		err := msgpackrpc.CallWithCodec(s.codec, "ACL.AuthMethodDelete", &req, &resp)
		require.NoError(t, err)
		require.True(t, resp)

		getReq := structs.ACLAuthMethodGetRequest{
			Datacenter:     "dc1",
			AuthMethodName: fooMethod2.Name,
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
			QueryOptions:   structs.QueryOptions{Token: fooACLWrite.SecretID},
		}

		getResp := structs.ACLAuthMethodResponse{}

		require.NoError(t, msgpackrpc.CallWithCodec(s.codec, "ACL.AuthMethodRead", &getReq, &getResp))
		require.Nil(t, getResp.AuthMethod)
	})
}

func TestACLEndpoint_Enterprise_AuthMethodList(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	_, err := upsertTestCustomizedAuthMethod(s.codec, TestDefaultMasterToken, "dc1", func(method *structs.ACLAuthMethod) {
		method.Namespace = "foo"
	})
	require.NoError(t, err)

	_, err = upsertTestCustomizedAuthMethod(s.codec, TestDefaultMasterToken, "dc1", func(method *structs.ACLAuthMethod) {
		method.Namespace = "bar"
	})
	require.NoError(t, err)

	fooACLRead, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultMasterToken, "dc1", `namespace "foo" { acl = "read" }`)
	require.NoError(t, err)

	nsACLWrite, err := upsertDelegatedACLManagementToken(s.codec, TestDefaultMasterToken, "dc1")
	require.NoError(t, err)

	t.Run("wildcard", func(t *testing.T) {
		req := structs.ACLAuthMethodListRequest{
			Datacenter:     "dc1",
			QueryOptions:   structs.QueryOptions{Token: TestDefaultMasterToken},
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "*"},
		}

		resp := structs.ACLAuthMethodListResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.AuthMethodList", &req, &resp)
		require.NoError(t, err)
		// both the ones we just inserted from both namespaces
		require.Len(t, resp.AuthMethods, 2)
	})

	t.Run("acl-filtered", func(t *testing.T) {
		req := structs.ACLAuthMethodListRequest{
			Datacenter:     "dc1",
			QueryOptions:   structs.QueryOptions{Token: fooACLRead.SecretID},
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "*"},
		}

		resp := structs.ACLAuthMethodListResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.AuthMethodList", &req, &resp)
		require.NoError(t, err)
		// just the one we have permissions to see
		require.Len(t, resp.AuthMethods, 1)
	})

	t.Run("user-filtered", func(t *testing.T) {
		req := structs.ACLAuthMethodListRequest{
			Datacenter:     "dc1",
			QueryOptions:   structs.QueryOptions{Token: TestDefaultMasterToken},
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "FOO"},
		}

		resp := structs.ACLAuthMethodListResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.AuthMethodList", &req, &resp)
		require.NoError(t, err)
		// just the one from the target namespace
		require.Len(t, resp.AuthMethods, 1)
	})

	t.Run("infer-namespace", func(t *testing.T) {
		req := structs.ACLAuthMethodListRequest{
			Datacenter:   "dc1",
			QueryOptions: structs.QueryOptions{Token: nsACLWrite.SecretID},
		}

		resp := structs.ACLAuthMethodListResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.AuthMethodList", &req, &resp)
		require.NoError(t, err)
		// just the one from the target namespace
		require.Len(t, resp.AuthMethods, 1)
	})
}

func TestACLEndpoint_Enterprise_BindingRuleRead(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	fooACLRead, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultMasterToken, "dc1", `namespace "foo" { acl = "read" }`)
	require.NoError(t, err)
	barACLRead, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultMasterToken, "dc1", `namespace "bar" { acl = "read" }`)
	require.NoError(t, err)

	fooMethod, err := upsertTestCustomizedAuthMethod(s.codec, TestDefaultMasterToken, "dc1", func(method *structs.ACLAuthMethod) {
		method.Namespace = "foo"
	})
	require.NoError(t, err)

	fooRule, err := upsertTestCustomizedBindingRule(s.codec, TestDefaultMasterToken, "dc1", func(rule *structs.ACLBindingRule) {
		rule.AuthMethod = fooMethod.Name
		rule.BindName = "foo"
		rule.BindType = structs.BindingRuleBindTypeService
		rule.Namespace = "foO"
	})
	require.NoError(t, err)

	nsACLWrite, err := upsertDelegatedACLManagementToken(s.codec, TestDefaultMasterToken, "dc1")
	require.NoError(t, err)

	t.Run("permission-denied", func(t *testing.T) {
		req := structs.ACLBindingRuleGetRequest{
			Datacenter:     "dc1",
			BindingRuleID:  fooRule.ID,
			QueryOptions:   structs.QueryOptions{Token: barACLRead.SecretID},
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
		}

		resp := structs.ACLBindingRuleResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.BindingRuleRead", &req, &resp)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Permission denied")
		require.Nil(t, resp.BindingRule)
	})

	t.Run("not-found-in-namespace", func(t *testing.T) {
		req := structs.ACLBindingRuleGetRequest{
			Datacenter:     "dc1",
			BindingRuleID:  fooRule.ID,
			QueryOptions:   structs.QueryOptions{Token: barACLRead.SecretID},
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "bar"},
		}

		resp := structs.ACLBindingRuleResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.BindingRuleRead", &req, &resp)
		require.NoError(t, err)
		require.Nil(t, resp.BindingRule)
	})

	t.Run("success", func(t *testing.T) {
		req := structs.ACLBindingRuleGetRequest{
			Datacenter:     "dc1",
			BindingRuleID:  fooRule.ID,
			QueryOptions:   structs.QueryOptions{Token: fooACLRead.SecretID},
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "Foo"},
		}

		resp := structs.ACLBindingRuleResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.BindingRuleRead", &req, &resp)
		require.NoError(t, err)
		require.Equal(t, fooRule, resp.BindingRule)
	})

	t.Run("success", func(t *testing.T) {
		req := structs.ACLBindingRuleGetRequest{
			Datacenter:    "dc1",
			BindingRuleID: fooRule.ID,
			QueryOptions:  structs.QueryOptions{Token: nsACLWrite.SecretID},
		}

		resp := structs.ACLBindingRuleResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.BindingRuleRead", &req, &resp)
		require.NoError(t, err)
		require.Equal(t, fooRule, resp.BindingRule)
	})

}
func TestACLEndpoint_Enterprise_BindingRuleSet(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	fooACLWrite, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultMasterToken, "dc1", `namespace "foo" { acl = "write" }`)
	require.NoError(t, err)
	barACLWrite, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultMasterToken, "dc1", `namespace "bar" { acl = "write" }`)
	require.NoError(t, err)

	fooMethod, err := upsertTestCustomizedAuthMethod(s.codec, TestDefaultMasterToken, "dc1", func(method *structs.ACLAuthMethod) {
		method.Namespace = "foo"
	})
	require.NoError(t, err)

	barMethod, err := upsertTestCustomizedAuthMethod(s.codec, TestDefaultMasterToken, "dc1", func(method *structs.ACLAuthMethod) {
		method.Namespace = "bar"
	})
	require.NoError(t, err)

	nsACLWrite, err := upsertDelegatedACLManagementToken(s.codec, TestDefaultMasterToken, "dc1")
	require.NoError(t, err)

	t.Run("permission-denied", func(t *testing.T) {
		req := structs.ACLBindingRuleSetRequest{
			Datacenter: "dc1",
			BindingRule: structs.ACLBindingRule{
				BindName:       "foo",
				BindType:       structs.BindingRuleBindTypeService,
				AuthMethod:     fooMethod.Name,
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
			},
			WriteRequest: structs.WriteRequest{Token: barACLWrite.SecretID},
		}

		resp := structs.ACLBindingRule{}

		err := msgpackrpc.CallWithCodec(s.codec, "ACL.BindingRuleSet", &req, &resp)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Permission denied")
	})

	t.Run("no-such-namespace", func(t *testing.T) {
		req := structs.ACLBindingRuleSetRequest{
			Datacenter: "dc1",
			BindingRule: structs.ACLBindingRule{
				BindName:       "foo",
				BindType:       structs.BindingRuleBindTypeService,
				AuthMethod:     fooMethod.Name,
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "food"},
			},
			WriteRequest: structs.WriteRequest{Token: TestDefaultMasterToken},
		}

		resp := structs.ACLBindingRule{}

		err := msgpackrpc.CallWithCodec(s.codec, "ACL.BindingRuleSet", &req, &resp)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Namespace \"food\" does not exist")
	})

	t.Run("auth-method-not-in-ns", func(t *testing.T) {
		req := structs.ACLBindingRuleSetRequest{
			Datacenter: "dc1",
			BindingRule: structs.ACLBindingRule{
				BindName:       "foo",
				BindType:       structs.BindingRuleBindTypeService,
				AuthMethod:     barMethod.Name,
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
			},
			WriteRequest: structs.WriteRequest{Token: TestDefaultMasterToken},
		}

		resp := structs.ACLBindingRule{}

		err := msgpackrpc.CallWithCodec(s.codec, "ACL.BindingRuleSet", &req, &resp)
		require.Error(t, err)
		require.Contains(t, err.Error(), "cannot find auth method with name")
	})

	t.Run("success", func(t *testing.T) {
		req := structs.ACLBindingRuleSetRequest{
			Datacenter: "dc1",
			BindingRule: structs.ACLBindingRule{
				BindName:       "foo",
				BindType:       structs.BindingRuleBindTypeService,
				AuthMethod:     fooMethod.Name,
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "fOO"},
			},
			WriteRequest: structs.WriteRequest{Token: fooACLWrite.SecretID},
		}

		fooRule := structs.ACLBindingRule{}

		err := msgpackrpc.CallWithCodec(s.codec, "ACL.BindingRuleSet", &req, &fooRule)
		require.NoError(t, err)
		require.Equal(t, "foo", fooRule.BindName)
		require.Equal(t, "foo", fooRule.Namespace)

		getReq := structs.ACLBindingRuleGetRequest{
			Datacenter:     "dc1",
			BindingRuleID:  fooRule.ID,
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "fOo"},
			QueryOptions:   structs.QueryOptions{Token: TestDefaultMasterToken},
		}

		resp := structs.ACLBindingRuleResponse{}

		require.NoError(t, msgpackrpc.CallWithCodec(s.codec, "ACL.BindingRuleRead", &getReq, &resp))
		require.Equal(t, &fooRule, resp.BindingRule)
	})

	t.Run("infer-namespace", func(t *testing.T) {
		req := structs.ACLBindingRuleSetRequest{
			Datacenter: "dc1",
			BindingRule: structs.ACLBindingRule{
				BindName:   "infer",
				BindType:   structs.BindingRuleBindTypeService,
				AuthMethod: fooMethod.Name,
			},
			WriteRequest: structs.WriteRequest{Token: nsACLWrite.SecretID},
		}

		fooRule := structs.ACLBindingRule{}

		err := msgpackrpc.CallWithCodec(s.codec, "ACL.BindingRuleSet", &req, &fooRule)
		require.NoError(t, err)
		require.Equal(t, "infer", fooRule.BindName)
		require.Equal(t, "foo", fooRule.Namespace)
	})

	t.Run("namespace-change", func(t *testing.T) {
		req := structs.ACLBindingRuleSetRequest{
			Datacenter: "dc1",
			BindingRule: structs.ACLBindingRule{
				BindName:       "foo",
				BindType:       structs.BindingRuleBindTypeService,
				AuthMethod:     fooMethod.Name,
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
			},
			WriteRequest: structs.WriteRequest{Token: TestDefaultMasterToken},
		}

		fooRule := structs.ACLBindingRule{}

		err := msgpackrpc.CallWithCodec(s.codec, "ACL.BindingRuleSet", &req, &fooRule)
		require.NoError(t, err)
		require.Equal(t, "foo", fooRule.BindName)
		require.Equal(t, "foo", fooRule.Namespace)

		req.BindingRule.ID = fooRule.ID
		req.BindingRule.Namespace = "bar"

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.BindingRuleSet", &req, &structs.ACLBindingRule{})
		require.Error(t, err)
		require.Contains(t, err.Error(), "Changing an ACL binding rule's namespace is not permitted")
	})
}
func TestACLEndpoint_Enterprise_BindingRuleDelete(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	fooACLWrite, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultMasterToken, "dc1", `namespace "foo" { acl = "write" }`)
	require.NoError(t, err)
	barACLWrite, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultMasterToken, "dc1", `namespace "bar" { acl = "write" }`)
	require.NoError(t, err)

	fooMethod, err := upsertTestCustomizedAuthMethod(s.codec, TestDefaultMasterToken, "dc1", func(method *structs.ACLAuthMethod) {
		method.Namespace = "foo"
	})
	require.NoError(t, err)

	fooRule, err := upsertTestCustomizedBindingRule(s.codec, TestDefaultMasterToken, "dc1", func(rule *structs.ACLBindingRule) {
		rule.AuthMethod = fooMethod.Name
		rule.BindName = "foo"
		rule.BindType = structs.BindingRuleBindTypeService
		rule.Namespace = "foo"
	})
	require.NoError(t, err)

	fooRule2, err := upsertTestCustomizedBindingRule(s.codec, TestDefaultMasterToken, "dc1", func(rule *structs.ACLBindingRule) {
		rule.AuthMethod = fooMethod.Name
		rule.BindName = "foo"
		rule.BindType = structs.BindingRuleBindTypeService
		rule.Namespace = "foo"
	})
	require.NoError(t, err)

	nsACLWrite, err := upsertDelegatedACLManagementToken(s.codec, TestDefaultMasterToken, "dc1")
	require.NoError(t, err)

	t.Run("permission-denied", func(t *testing.T) {
		req := structs.ACLBindingRuleDeleteRequest{
			Datacenter:     "dc1",
			WriteRequest:   structs.WriteRequest{Token: barACLWrite.SecretID},
			BindingRuleID:  fooRule.ID,
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
		}

		resp := false

		err := msgpackrpc.CallWithCodec(s.codec, "ACL.BindingRuleDelete", &req, &resp)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Permission denied")
	})

	t.Run("rule-not-in-ns", func(t *testing.T) {
		req := structs.ACLBindingRuleDeleteRequest{
			Datacenter:     "dc1",
			WriteRequest:   structs.WriteRequest{Token: barACLWrite.SecretID},
			BindingRuleID:  fooRule.ID,
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "bar"},
		}

		resp := false

		err := msgpackrpc.CallWithCodec(s.codec, "ACL.BindingRuleDelete", &req, &resp)
		require.NoError(t, err)
		require.False(t, resp)

		getReq := structs.ACLBindingRuleGetRequest{
			Datacenter:     "dc1",
			BindingRuleID:  fooRule.ID,
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
			QueryOptions:   structs.QueryOptions{Token: fooACLWrite.SecretID},
		}

		getResp := structs.ACLBindingRuleResponse{}

		require.NoError(t, msgpackrpc.CallWithCodec(s.codec, "ACL.BindingRuleRead", &getReq, &getResp))
		require.NotNil(t, getResp.BindingRule)
	})

	t.Run("success", func(t *testing.T) {
		req := structs.ACLBindingRuleDeleteRequest{
			Datacenter:     "dc1",
			WriteRequest:   structs.WriteRequest{Token: fooACLWrite.SecretID},
			BindingRuleID:  fooRule.ID,
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "FOO"},
		}

		resp := false

		err := msgpackrpc.CallWithCodec(s.codec, "ACL.BindingRuleDelete", &req, &resp)
		require.NoError(t, err)
		require.True(t, resp)

		getReq := structs.ACLBindingRuleGetRequest{
			Datacenter:     "dc1",
			BindingRuleID:  fooRule.ID,
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
			QueryOptions:   structs.QueryOptions{Token: fooACLWrite.SecretID},
		}

		getResp := structs.ACLBindingRuleResponse{}

		require.NoError(t, msgpackrpc.CallWithCodec(s.codec, "ACL.BindingRuleRead", &getReq, &getResp))
		require.Nil(t, getResp.BindingRule)
	})

	t.Run("infer-namespace", func(t *testing.T) {
		req := structs.ACLBindingRuleDeleteRequest{
			Datacenter:    "dc1",
			WriteRequest:  structs.WriteRequest{Token: nsACLWrite.SecretID},
			BindingRuleID: fooRule2.ID,
		}

		resp := false

		err := msgpackrpc.CallWithCodec(s.codec, "ACL.BindingRuleDelete", &req, &resp)
		require.NoError(t, err)
		require.True(t, resp)

		getReq := structs.ACLBindingRuleGetRequest{
			Datacenter:     "dc1",
			BindingRuleID:  fooRule2.ID,
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
			QueryOptions:   structs.QueryOptions{Token: fooACLWrite.SecretID},
		}

		getResp := structs.ACLBindingRuleResponse{}

		require.NoError(t, msgpackrpc.CallWithCodec(s.codec, "ACL.BindingRuleRead", &getReq, &getResp))
		require.Nil(t, getResp.BindingRule)
	})
}
func TestACLEndpoint_Enterprise_BindingRuleList(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	fooMethod, err := upsertTestCustomizedAuthMethod(s.codec, TestDefaultMasterToken, "dc1", func(method *structs.ACLAuthMethod) {
		method.Namespace = "foo"
	})
	require.NoError(t, err)

	barMethod, err := upsertTestCustomizedAuthMethod(s.codec, TestDefaultMasterToken, "dc1", func(method *structs.ACLAuthMethod) {
		method.Namespace = "bar"
	})
	require.NoError(t, err)

	_, err = upsertTestCustomizedBindingRule(s.codec, TestDefaultMasterToken, "dc1", func(rule *structs.ACLBindingRule) {
		rule.AuthMethod = fooMethod.Name
		rule.BindName = "foo"
		rule.BindType = structs.BindingRuleBindTypeService
		rule.Namespace = "foo"
	})
	require.NoError(t, err)

	_, err = upsertTestCustomizedBindingRule(s.codec, TestDefaultMasterToken, "dc1", func(rule *structs.ACLBindingRule) {
		rule.AuthMethod = barMethod.Name
		rule.BindName = "bar"
		rule.BindType = structs.BindingRuleBindTypeService
		rule.Namespace = "bar"
	})
	require.NoError(t, err)

	fooACLRead, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultMasterToken, "dc1", `namespace "foo" { acl = "read" }`)
	require.NoError(t, err)

	nsACLWrite, err := upsertDelegatedACLManagementToken(s.codec, TestDefaultMasterToken, "dc1")
	require.NoError(t, err)

	t.Run("wildcard", func(t *testing.T) {
		req := structs.ACLBindingRuleListRequest{
			Datacenter:     "dc1",
			QueryOptions:   structs.QueryOptions{Token: TestDefaultMasterToken},
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "*"},
		}

		resp := structs.ACLBindingRuleListResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.BindingRuleList", &req, &resp)
		require.NoError(t, err)
		// both the ones we just inserted from both namespaces
		require.Len(t, resp.BindingRules, 2)
	})

	t.Run("acl-filtered", func(t *testing.T) {
		req := structs.ACLBindingRuleListRequest{
			Datacenter:     "dc1",
			QueryOptions:   structs.QueryOptions{Token: fooACLRead.SecretID},
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "*"},
		}

		resp := structs.ACLBindingRuleListResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.BindingRuleList", &req, &resp)
		require.NoError(t, err)
		// just the one we have permissions to see
		require.Len(t, resp.BindingRules, 1)
	})

	t.Run("user-filtered", func(t *testing.T) {
		req := structs.ACLBindingRuleListRequest{
			Datacenter:     "dc1",
			QueryOptions:   structs.QueryOptions{Token: TestDefaultMasterToken},
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "FoO"},
		}

		resp := structs.ACLBindingRuleListResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.BindingRuleList", &req, &resp)
		require.NoError(t, err)
		// just the one from the target namespace
		require.Len(t, resp.BindingRules, 1)
	})

	t.Run("infer-namespace", func(t *testing.T) {
		req := structs.ACLBindingRuleListRequest{
			Datacenter:   "dc1",
			QueryOptions: structs.QueryOptions{Token: nsACLWrite.SecretID},
		}

		resp := structs.ACLBindingRuleListResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.BindingRuleList", &req, &resp)
		require.NoError(t, err)
		// just the one from the target namespace
		require.Len(t, resp.BindingRules, 1)
	})
}

func TestACLEndpoint_Enterprise_LoginLogout(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	testSessionID := testauth.StartSession()
	defer testauth.ResetSession(testSessionID)

	fooMethod, err := upsertTestCustomizedAuthMethod(s.codec, TestDefaultMasterToken, "dc1", func(method *structs.ACLAuthMethod) {
		method.Namespace = "foo"
		method.Config = map[string]interface{}{
			"SessionID": testSessionID,
		}
	})
	require.NoError(t, err)

	_, err = upsertTestCustomizedBindingRule(s.codec, TestDefaultMasterToken, "dc1", func(rule *structs.ACLBindingRule) {
		rule.AuthMethod = fooMethod.Name
		rule.BindType = structs.BindingRuleBindTypeService
		rule.BindName = "web"
		rule.Namespace = "foo"
	})
	require.NoError(t, err)

	testauth.InstallSessionToken(testSessionID, "token1", "foo", "demo1", "abc123")

	loginReq := structs.ACLLoginRequest{
		Datacenter: "dc1",
		Auth: &structs.ACLLoginParams{
			AuthMethod:     fooMethod.Name,
			BearerToken:    "token1",
			Meta:           map[string]string{"foo": "bar"},
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foO"},
		},
	}

	token := structs.ACLToken{}

	require.NoError(t, msgpackrpc.CallWithCodec(s.codec, "ACL.Login", &loginReq, &token))

	// 36 = length of the string form of uuids
	require.Len(t, token.AccessorID, 36)
	require.Len(t, token.SecretID, 36)
	require.Equal(t, `token created via login: {"foo":"bar"}`, token.Description)
	require.True(t, token.Local)
	require.Len(t, token.Policies, 0)
	require.Len(t, token.Roles, 0)
	require.Len(t, token.ServiceIdentities, 1)
	require.Equal(t, "web", token.ServiceIdentities[0].ServiceName)
	require.Len(t, token.ServiceIdentities[0].Datacenters, 0)
	require.True(t, token.CreateIndex > 0)
	require.Equal(t, token.CreateIndex, token.ModifyIndex)
	require.NotNil(t, token.Hash)
	require.NotEqual(t, token.Hash, []byte{})
	require.Equal(t, "foo", token.Namespace)

	logoutReq := structs.ACLLogoutRequest{
		Datacenter:   "dc1",
		WriteRequest: structs.WriteRequest{Token: token.SecretID},
	}
	var ignored bool
	require.NoError(t, msgpackrpc.CallWithCodec(s.codec, "ACL.Logout", &logoutReq, &ignored))

	req := structs.ACLTokenGetRequest{
		Datacenter:     "dc1",
		TokenID:        token.AccessorID,
		TokenIDType:    structs.ACLTokenAccessor,
		QueryOptions:   structs.QueryOptions{Token: TestDefaultMasterToken},
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "fOo"},
	}

	resp := structs.ACLTokenResponse{}

	err = msgpackrpc.CallWithCodec(s.codec, "ACL.TokenRead", &req, &resp)
	require.NoError(t, err)
	require.Nil(t, resp.Token)
}

func TestACLEndpoint_Enterprise_Login_AlternateNamespace_DefaultPartition(t *testing.T) {
	testACLEndpoint_Enterprise_Login_AlternateNamespace(t, "default")
}
func TestACLEndpoint_Enterprise_Login_AlternateNamespace_NonDefaultPartition(t *testing.T) {
	testACLEndpoint_Enterprise_Login_AlternateNamespace(t, "blah")
}
func testACLEndpoint_Enterprise_Login_AlternateNamespace(t *testing.T, partition string) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServerInPartition(t, partition)

	testSessionID := testauth.StartSession()
	defer testauth.ResetSession(testSessionID)

	fooMethod, err := upsertTestCustomizedAuthMethod(s.codec, TestDefaultMasterToken, "dc1", func(method *structs.ACLAuthMethod) {
		method.Partition = partition
		method.Namespace = "foo"
		method.Config = map[string]interface{}{
			"SessionID": testSessionID,
			// should still not map the namespace though since the auth method is not in the default namespace.
			"MapNamespace": true,
		}
	})
	require.NoError(t, err)

	defaultMethod, err := upsertTestCustomizedAuthMethod(s.codec, TestDefaultMasterToken, "dc1", func(method *structs.ACLAuthMethod) {
		method.Partition = partition
		method.Namespace = "default"
		method.Config = map[string]interface{}{
			"SessionID":    testSessionID,
			"MapNamespace": true,
		}
	})
	require.NoError(t, err)

	_, err = upsertTestCustomizedBindingRule(s.codec, TestDefaultMasterToken, "dc1", func(rule *structs.ACLBindingRule) {
		rule.AuthMethod = fooMethod.Name
		rule.BindType = structs.BindingRuleBindTypeService
		rule.BindName = "web"
		rule.Partition = partition
		rule.Namespace = "foo"
	})
	require.NoError(t, err)

	_, err = upsertTestCustomizedRole(s.codec, TestDefaultMasterToken, "dc1", func(role *structs.ACLRole) {
		role.Name = "web-role"
		role.Partition = partition
		role.Namespace = "foo"
		role.ServiceIdentities = []*structs.ACLServiceIdentity{
			{
				ServiceName: "web",
			},
		}
	})
	require.NoError(t, err)

	_, err = upsertTestCustomizedBindingRule(s.codec, TestDefaultMasterToken, "dc1", func(rule *structs.ACLBindingRule) {
		rule.AuthMethod = defaultMethod.Name
		rule.BindType = structs.BindingRuleBindTypeRole
		rule.BindName = "web-role"
		rule.Partition = partition
		rule.Namespace = "default"
	})
	require.NoError(t, err)

	testauth.InstallSessionToken(testSessionID, "token1", "default", "demo1", "abc123")
	testauth.InstallSessionToken(testSessionID, "token2", "foo", "demo2", "abc123")

	loginReq := structs.ACLLoginRequest{
		Datacenter: "dc1",
		Auth: &structs.ACLLoginParams{
			AuthMethod:     fooMethod.Name,
			BearerToken:    "token1",
			Meta:           map[string]string{"foo": "bar"},
			EnterpriseMeta: structs.EnterpriseMeta{Partition: partition, Namespace: "foO"},
		},
	}

	token := structs.ACLToken{}

	require.NoError(t, msgpackrpc.CallWithCodec(s.codec, "ACL.Login", &loginReq, &token))
	// new token shouldn't have been allowed to go into the default namespace
	require.Equal(t, partition, token.Partition)
	require.Equal(t, "foo", token.Namespace)

	loginReq2 := structs.ACLLoginRequest{
		Datacenter: "dc1",
		Auth: &structs.ACLLoginParams{
			AuthMethod:     defaultMethod.Name,
			BearerToken:    "token2",
			Meta:           map[string]string{"foo": "bar"},
			EnterpriseMeta: structs.EnterpriseMeta{Partition: partition, Namespace: "default"},
		},
	}

	token2 := structs.ACLToken{}

	// Note that we created the binding rule with a role name in the target namespace
	require.NoError(t, msgpackrpc.CallWithCodec(s.codec, "ACL.Login", &loginReq2, &token2))
	// new token should have been created in the foo namespace instead of default where the
	// auth method resides.
	require.Equal(t, partition, token2.Partition)
	require.Equal(t, "foo", token2.Namespace)
}

func TestACLEndpoint_Enterprise_Login_AlternateNamespace_OneDotEight_DefaultPartition(t *testing.T) {
	testACLEndpoint_Enterprise_Login_AlternateNamespace_OneDotEight(t, pbpartition.DefaultName)
}
func TestACLEndpoint_Enterprise_Login_AlternateNamespace_OneDotEight_NonDefaultPartition(t *testing.T) {
	testACLEndpoint_Enterprise_Login_AlternateNamespace_OneDotEight(t, "blah")
}
func testACLEndpoint_Enterprise_Login_AlternateNamespace_OneDotEight(t *testing.T, partition string) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	s := newEntACLEndpointServerInPartition(t, partition)

	testSessionID := testauth.StartSession()
	defer testauth.ResetSession(testSessionID)

	_, err := upsertTestCustomizedAuthMethod(s.codec, TestDefaultMasterToken, "dc1", func(method *structs.ACLAuthMethod) {
		method.Partition = partition
		method.Namespace = "foo"
		method.Config = map[string]interface{}{
			"SessionID": testSessionID,
		}
		// should still not map the namespace though since the auth method is not in the default namespace.
		method.NamespaceRules = []*structs.ACLAuthMethodNamespaceRule{
			{Selector: "", BindNamespace: "${serviceaccount.namespace}"},
		}
	})
	testutil.RequireErrorContains(t, err, "Invalid Auth Method: NamespaceRules are only allowed in default namespace")

	defaultMethod, err := upsertTestCustomizedAuthMethod(s.codec, TestDefaultMasterToken, "dc1", func(method *structs.ACLAuthMethod) {
		method.Partition = partition
		method.Namespace = "default"
		method.Config = map[string]interface{}{
			"SessionID": testSessionID,
		}
		method.NamespaceRules = []*structs.ACLAuthMethodNamespaceRule{
			{Selector: "", BindNamespace: "${serviceaccount.namespace}"},
		}
	})
	require.NoError(t, err)

	_, err = upsertTestCustomizedRole(s.codec, TestDefaultMasterToken, "dc1", func(role *structs.ACLRole) {
		role.Name = "web-role"
		role.Partition = partition
		role.Namespace = "foo"
		role.ServiceIdentities = []*structs.ACLServiceIdentity{
			{
				ServiceName: "web",
			},
		}
	})
	require.NoError(t, err)

	_, err = upsertTestCustomizedBindingRule(s.codec, TestDefaultMasterToken, "dc1", func(rule *structs.ACLBindingRule) {
		rule.AuthMethod = defaultMethod.Name
		rule.BindType = structs.BindingRuleBindTypeRole
		rule.BindName = "web-role"
		rule.Partition = partition
		rule.Namespace = "default"
	})
	require.NoError(t, err)

	testauth.InstallSessionToken(testSessionID, "token1", "default", "demo1", "abc123")
	testauth.InstallSessionToken(testSessionID, "token2", "foo", "demo2", "abc123")

	loginReq2 := structs.ACLLoginRequest{
		Datacenter: "dc1",
		Auth: &structs.ACLLoginParams{
			AuthMethod:     defaultMethod.Name,
			BearerToken:    "token2",
			Meta:           map[string]string{"foo": "bar"},
			EnterpriseMeta: structs.EnterpriseMeta{Partition: partition, Namespace: "default"},
		},
	}

	token2 := structs.ACLToken{}

	// Note that we created the binding rule with a role name in the target namespace
	require.NoError(t, msgpackrpc.CallWithCodec(s.codec, "ACL.Login", &loginReq2, &token2))
	// new token should have been created in the foo namespace instead of default where the
	// auth method resides.
	require.Equal(t, partition, token2.Partition)
	require.Equal(t, "foo", token2.Namespace)
}

func TestACLEndpoint_Enterprise_PolicyResolve(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)

	t.Parallel()
	_, srv, codec := testACLServerWithConfig(t, nil, false)
	waitForLeaderEstablishment(t, srv)

	atomic.StoreInt32(&srv.dcSupportsNamespaces, 1)

	policy, err := upsertTestPolicyWithRules(codec, TestDefaultMasterToken, "dc1", `namespace_prefix "" { service_prefix "" { policy = "read" } node_prefix "" { policy = "read" } }`)
	require.NoError(t, err)

	_, err = upsertTestCustomizedNamespace(codec, TestDefaultMasterToken, "dc1", "foo", func(ns *pbnamespace.Namespace) {
		ns.ACLs = &pbnamespace.NamespaceACLConfig{
			PolicyDefaults: []pbacl.ACLLink{
				{ID: policy.ID},
			},
		}
	})
	require.NoError(t, err)

	fooPolicy, err := upsertTestCustomizedPolicy(codec, TestDefaultMasterToken, "dc1", func(p *structs.ACLPolicy) {
		p.Namespace = "foo"
		p.Rules = `service_prefix "" { policy = "write" } node_prefix "" { policy = "read" }`
	})
	require.NoError(t, err)

	// this token is linked to the namespace-management policy but will also have the default policy applied
	fooToken, err := upsertTestToken(codec, TestDefaultMasterToken, "dc1", func(t *structs.ACLToken) {
		t.Namespace = "foo"
		t.Policies = []structs.ACLTokenPolicyLink{
			{ID: fooPolicy.ID},
		}
	})
	require.NoError(t, err)

	req := structs.ACLPolicyBatchGetRequest{
		Datacenter:   "dc1",
		PolicyIDs:    []string{fooPolicy.ID},
		QueryOptions: structs.QueryOptions{Token: fooToken.SecretID},
	}

	var reply structs.ACLPolicyBatchResponse
	require.NoError(t, msgpackrpc.CallWithCodec(codec, "ACL.PolicyResolve", &req, &reply))
	require.Len(t, reply.Policies, 1)

	req.PolicyIDs = []string{policy.ID}
	require.NoError(t, msgpackrpc.CallWithCodec(codec, "ACL.PolicyResolve", &req, &reply))
	require.Len(t, reply.Policies, 1)
}

func TestACLEndpoint_Enterprise_RoleResolve(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)

	t.Parallel()
	_, srv, codec := testACLServerWithConfig(t, nil, false)
	waitForLeaderEstablishment(t, srv)

	policy, err := upsertTestPolicyWithRules(codec, TestDefaultMasterToken, "dc1", `namespace_prefix "" { service_prefix "" { policy = "read" } node_prefix "" { policy = "read" } }`)
	require.NoError(t, err)

	role, err := upsertTestCustomizedRole(codec, TestDefaultMasterToken, "dc1", func(r *structs.ACLRole) {
		r.Policies = []structs.ACLRolePolicyLink{
			{
				ID: policy.ID,
			},
		}
	})
	require.NoError(t, err)

	_, err = upsertTestCustomizedNamespace(codec, TestDefaultMasterToken, "dc1", "foo", func(ns *pbnamespace.Namespace) {
		ns.ACLs = &pbnamespace.NamespaceACLConfig{
			RoleDefaults: []pbacl.ACLLink{
				{ID: role.ID},
			},
		}
	})
	require.NoError(t, err)

	fooRole, err := upsertTestCustomizedRole(codec, TestDefaultMasterToken, "dc1", func(r *structs.ACLRole) {
		r.Namespace = "foo"
		r.ServiceIdentities = []*structs.ACLServiceIdentity{
			{
				ServiceName: "web",
			},
		}
	})
	require.NoError(t, err)

	// this token is linked to the namespace-management policy but will also have the default policy applied
	fooToken, err := upsertTestToken(codec, TestDefaultMasterToken, "dc1", func(t *structs.ACLToken) {
		t.Namespace = "foo"
		t.Roles = []structs.ACLTokenRoleLink{
			{ID: fooRole.ID},
		}
	})
	require.NoError(t, err)

	req := structs.ACLRoleBatchGetRequest{
		Datacenter:   "dc1",
		RoleIDs:      []string{fooRole.ID},
		QueryOptions: structs.QueryOptions{Token: fooToken.SecretID},
	}

	var reply structs.ACLRoleBatchResponse
	require.NoError(t, msgpackrpc.CallWithCodec(codec, "ACL.RoleResolve", &req, &reply))
	require.Len(t, reply.Roles, 1)

	req.RoleIDs = []string{role.ID}
	require.NoError(t, msgpackrpc.CallWithCodec(codec, "ACL.PolicyResolve", &req, &reply))
	require.Len(t, reply.Roles, 1)
}

func TestACLEndpoint_Enterprise_OIDC_Functions_Fail_jwt(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
		c.ACLsEnabled = true
		c.ACLMasterToken = "root"
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")

	acl := ACL{srv: s1}

	// spin up a fake oidc server
	oidcServer := startSSOTestServer(t)
	pubKey, _ := oidcServer.SigningKeys()

	type mConfig = map[string]interface{}
	cases := map[string]struct {
		f         func(config mConfig)
		issuer    string
		expectErr string
	}{
		"success - jwt static keys": {func(config mConfig) {
			config["BoundIssuer"] = "https://legit.issuer.internal/"
			config["JWTValidationPubKeys"] = []string{pubKey}
		},
			"https://legit.issuer.internal/",
			""},
		"success - jwt jwks": {func(config mConfig) {
			config["JWKSURL"] = oidcServer.Addr() + "/certs"
			config["JWKSCACert"] = oidcServer.CACert()
		},
			"https://legit.issuer.internal/",
			""},
		"success - jwt oidc discovery": {func(config mConfig) {
			config["OIDCDiscoveryURL"] = oidcServer.Addr()
			config["OIDCDiscoveryCACert"] = oidcServer.CACert()
		},
			oidcServer.Addr(),
			""},
	}

	for name, tc := range cases {
		tc := tc
		t.Run(name, func(t *testing.T) {
			method, err := upsertTestCustomizedAuthMethod(codec, "root", "dc1", func(method *structs.ACLAuthMethod) {
				method.Type = "jwt"
				method.Config = map[string]interface{}{
					"JWTSupportedAlgs": []string{"ES256"},
					"ClaimMappings": map[string]string{
						"first_name":   "name",
						"/org/primary": "primary_org",
					},
					"ListClaimMappings": map[string]string{
						"https://consul.test/groups": "groups",
					},
					"BoundAudiences": []string{"https://consul.test"},
				}
				if tc.f != nil {
					tc.f(method.Config)
				}
			})
			require.NoError(t, err)

			t.Run("OIDCAuthURL should fail", func(t *testing.T) {
				req := structs.ACLOIDCAuthURLRequest{
					Auth: &structs.ACLOIDCAuthURLParams{
						AuthMethod:  method.Name,
						RedirectURI: "https://example.com",
						ClientNonce: "my-nonce",
						Meta:        map[string]string{"foo": "bar"},
					},
					Datacenter: "dc1",
				}
				resp := structs.ACLOIDCAuthURLResponse{}

				err := acl.OIDCAuthURL(&req, &resp)

				// Since the auth method type makes no sense we early fail before
				// touching go-sso
				require.Equal(t, consulacl.ErrNotFound, err)
			})

			t.Run("OIDCCallback should fail", func(t *testing.T) {
				req := structs.ACLOIDCCallbackRequest{
					Auth: &structs.ACLOIDCCallbackParams{
						AuthMethod:  method.Name,
						State:       "def",
						Code:        "abc",
						ClientNonce: "my-nonce",
					},
					Datacenter: "dc1",
				}
				resp := structs.ACLToken{}

				err := acl.OIDCCallback(&req, &resp)

				// Since the auth method type makes no sense we early fail before
				// touching go-sso
				require.Equal(t, consulacl.ErrNotFound, err)
			})
		})
	}
}

func TestACLEndpoint_Enterprise_Login_oidc_Fails(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
		c.ACLsEnabled = true
		c.ACLMasterToken = "root"
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")
	waitForLeaderEstablishment(t, s1)

	_, err := upsertTestCustomizedNamespace(codec, "root", "dc1", "foo", nil)
	require.NoError(t, err)

	acl := ACL{srv: s1}

	method, oidcServer := setupOIDC(t, codec, "root", "dc1")

	cl := jwt.Claims{
		Subject: "r3qXcK2bix9eFECzsU3Sbmh0K16fatW6@clients",
		// 	Audience:  jwt.Audience{"https://consul.test"},
		Issuer:    oidcServer.Addr(),
		NotBefore: jwt.NewNumericDate(time.Now().Add(-5 * time.Second)),
		Expiry:    jwt.NewNumericDate(time.Now().Add(5 * time.Second)),
	}

	type orgs struct {
		Primary string `json:"primary"`
	}

	privateCl := struct {
		FirstName string   `json:"first_name"`
		Org       orgs     `json:"org"`
		Groups    []string `json:"https://consul.test/groups"`
	}{
		FirstName: "jeff2",
		Org:       orgs{"engineering"},
		Groups:    []string{"foo", "bar"},
	}

	jwtData, err := oidcauthtest.SignJWT("", cl, privateCl)
	require.NoError(t, err)

	req := structs.ACLLoginRequest{
		Auth: &structs.ACLLoginParams{
			AuthMethod:     method.Name,
			BearerToken:    jwtData,
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
		},
		Datacenter: "dc1",
	}
	resp := structs.ACLToken{}
	err = acl.Login(&req, &resp)

	testutil.RequireErrorContains(t, err, `ClaimsFromJWT is incompatible with type "oidc"`)
}

func TestACLEndpoint_Enterprise_OIDCAuthURL(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
		c.ACLsEnabled = true
		c.ACLMasterToken = "root"
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")
	waitForLeaderEstablishment(t, s1)

	_, err := upsertTestCustomizedNamespace(codec, "root", "dc1", "foo", nil)
	require.NoError(t, err)

	acl := ACL{srv: s1}

	fooMeta := structs.EnterpriseMeta{Namespace: "foo"}

	t.Run("normal case", func(t *testing.T) {
		method, oidcServer := setupOIDC(t, codec, "root", "dc1")

		req := structs.ACLOIDCAuthURLRequest{
			Auth: &structs.ACLOIDCAuthURLParams{
				AuthMethod:     method.Name,
				RedirectURI:    "https://example.com",
				ClientNonce:    "my-nonce",
				Meta:           map[string]string{"foo": "bar"},
				EnterpriseMeta: fooMeta,
			},
			Datacenter: "dc1",
		}
		resp := structs.ACLOIDCAuthURLResponse{}

		require.NoError(t, acl.OIDCAuthURL(&req, &resp))

		authURL := resp.AuthURL

		require.True(t, strings.HasPrefix(authURL, oidcServer.Addr()+"/auth?"))

		au, err := url.Parse(authURL)
		require.NoError(t, err)

		expected := map[string]string{
			"client_id":     "abc",
			"redirect_uri":  "https://example.com",
			"response_type": "code",
			"scope":         "openid",
		}
		for k, v := range expected {
			assert.Equal(t, v, au.Query().Get(k), "key %q is incorrect", k)
		}

		assert.Regexp(t, `^[a-z0-9]{40}$`, au.Query().Get("nonce"))
		assert.Regexp(t, `^[a-z0-9]{40}$`, au.Query().Get("state"))
	})

	t.Run("invalid redirect uri", func(t *testing.T) {
		method, _ := setupOIDC(t, codec, "root", "dc1")

		req := structs.ACLOIDCAuthURLRequest{
			Auth: &structs.ACLOIDCAuthURLParams{
				AuthMethod:     method.Name,
				RedirectURI:    "http://bitc0in-4-less.cx",
				ClientNonce:    "my-nonce",
				Meta:           map[string]string{"foo": "bar"},
				EnterpriseMeta: fooMeta,
			},
			Datacenter: "dc1",
		}
		resp := structs.ACLOIDCAuthURLResponse{}

		err := acl.OIDCAuthURL(&req, &resp)
		testutil.RequireErrorContains(t, err, "unauthorized redirect_uri: http://bitc0in-4-less.cx")
	})

	t.Run("missing redirect uri", func(t *testing.T) {
		method, _ := setupOIDC(t, codec, "root", "dc1")

		req := structs.ACLOIDCAuthURLRequest{
			Auth: &structs.ACLOIDCAuthURLParams{
				AuthMethod:     method.Name,
				RedirectURI:    "",
				ClientNonce:    "my-nonce",
				Meta:           map[string]string{"foo": "bar"},
				EnterpriseMeta: fooMeta,
			},
			Datacenter: "dc1",
		}
		resp := structs.ACLOIDCAuthURLResponse{}

		err := acl.OIDCAuthURL(&req, &resp)
		testutil.RequireErrorContains(t, err, "missing redirect_uri")
	})
}
func TestACLEndpoint_Enterprise_OIDCAuthURL_partitioned(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
		c.ACLsEnabled = true
		c.ACLMasterToken = "root"
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")
	waitForLeaderEstablishment(t, s1)

	s1.fsm.State().PartitionWrite(1, &pbpartition.AdminPartition{Name: "team-foo"})
	_, err := upsertTestCustomizedNamespaceInPartition(codec, "root", "dc1", "foo", "team-foo", nil)
	require.NoError(t, err)

	acl := ACL{srv: s1}

	fooMeta := structs.EnterpriseMeta{Namespace: "foo", Partition: "team-foo"}

	t.Run("normal case", func(t *testing.T) {
		method, oidcServer := setupOIDCInPartition(t, codec, "root", "dc1", "team-foo")

		req := structs.ACLOIDCAuthURLRequest{
			Auth: &structs.ACLOIDCAuthURLParams{
				AuthMethod:     method.Name,
				RedirectURI:    "https://example.com",
				ClientNonce:    "my-nonce",
				Meta:           map[string]string{"foo": "bar"},
				EnterpriseMeta: fooMeta,
			},
			Datacenter: "dc1",
		}
		resp := structs.ACLOIDCAuthURLResponse{}

		require.NoError(t, acl.OIDCAuthURL(&req, &resp))

		authURL := resp.AuthURL

		require.True(t, strings.HasPrefix(authURL, oidcServer.Addr()+"/auth?"))

		au, err := url.Parse(authURL)
		require.NoError(t, err)

		expected := map[string]string{
			"client_id":     "abc",
			"redirect_uri":  "https://example.com",
			"response_type": "code",
			"scope":         "openid",
		}
		for k, v := range expected {
			assert.Equal(t, v, au.Query().Get(k), "key %q is incorrect", k)
		}

		assert.Regexp(t, `^[a-z0-9]{40}$`, au.Query().Get("nonce"))
		assert.Regexp(t, `^[a-z0-9]{40}$`, au.Query().Get("state"))
	})

	t.Run("invalid redirect uri", func(t *testing.T) {
		method, _ := setupOIDCInPartition(t, codec, "root", "dc1", "team-foo")

		req := structs.ACLOIDCAuthURLRequest{
			Auth: &structs.ACLOIDCAuthURLParams{
				AuthMethod:     method.Name,
				RedirectURI:    "http://bitc0in-4-less.cx",
				ClientNonce:    "my-nonce",
				Meta:           map[string]string{"foo": "bar"},
				EnterpriseMeta: fooMeta,
			},
			Datacenter: "dc1",
		}
		resp := structs.ACLOIDCAuthURLResponse{}

		err := acl.OIDCAuthURL(&req, &resp)
		testutil.RequireErrorContains(t, err, "unauthorized redirect_uri: http://bitc0in-4-less.cx")
	})

	t.Run("missing redirect uri", func(t *testing.T) {
		method, _ := setupOIDCInPartition(t, codec, "root", "dc1", "team-foo")

		req := structs.ACLOIDCAuthURLRequest{
			Auth: &structs.ACLOIDCAuthURLParams{
				AuthMethod:     method.Name,
				RedirectURI:    "",
				ClientNonce:    "my-nonce",
				Meta:           map[string]string{"foo": "bar"},
				EnterpriseMeta: fooMeta,
			},
			Datacenter: "dc1",
		}
		resp := structs.ACLOIDCAuthURLResponse{}

		err := acl.OIDCAuthURL(&req, &resp)
		testutil.RequireErrorContains(t, err, "missing redirect_uri")
	})
}

func TestACLEndpoint_Enterprise_OIDCCallback(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
		c.ACLsEnabled = true
		c.ACLMasterToken = "root"
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")
	waitForLeaderEstablishment(t, s1)

	_, err := upsertTestCustomizedNamespace(codec, "root", "dc1", "foo", nil)
	require.NoError(t, err)

	acl := ACL{srv: s1}

	fooMeta := structs.EnterpriseMeta{Namespace: "foo"}

	sampleClaims := func(nonce string) map[string]interface{} {
		return map[string]interface{}{
			"nonce":      nonce,
			"first_name": "jeff2",
			"org": map[string]interface{}{
				"primary": "engineering",
			},
			"https://consul.test/groups": []interface{}{"foo", "bar"},
		}
	}

	t.Run("successful login", func(t *testing.T) {
		method, oidcServer := setupOIDC(t, codec, "root", "dc1")

		_, err = upsertTestCustomizedBindingRule(
			codec, "root", "dc1", func(rule *structs.ACLBindingRule) {
				rule.AuthMethod = method.Name
				rule.BindType = structs.BindingRuleBindTypeService
				rule.BindName = "test--${value.name}--${value.primary_org}"
				rule.Selector = "value.name == jeff2 and value.primary_org == engineering and foo in list.groups"
				rule.EnterpriseMeta = fooMeta
			})
		require.NoError(t, err)

		req := structs.ACLOIDCAuthURLRequest{
			Auth: &structs.ACLOIDCAuthURLParams{
				AuthMethod:     method.Name,
				RedirectURI:    "https://example.com",
				ClientNonce:    "my-nonce",
				Meta:           map[string]string{"foo": "bar"},
				EnterpriseMeta: fooMeta,
			},
			Datacenter: "dc1",
		}
		resp := structs.ACLOIDCAuthURLResponse{}

		require.NoError(t, acl.OIDCAuthURL(&req, &resp))

		authURL := resp.AuthURL

		state := getQueryParam(t, authURL, "state")
		nonce := getQueryParam(t, authURL, "nonce")

		// set provider claims that will be returned by the mock server
		oidcServer.SetCustomClaims(sampleClaims(nonce))

		// set mock provider's expected code
		oidcServer.SetExpectedAuthCode("abc")

		req2 := structs.ACLOIDCCallbackRequest{
			Auth: &structs.ACLOIDCCallbackParams{
				AuthMethod:     method.Name,
				State:          state,
				Code:           "abc",
				ClientNonce:    "my-nonce",
				EnterpriseMeta: fooMeta,
			},
			Datacenter: "dc1",
		}
		resp2 := structs.ACLToken{}

		require.NoError(t, acl.OIDCCallback(&req2, &resp2))

		require.Equal(t, method.Name, resp2.AuthMethod)
		require.Equal(t, `token created via OIDC login: {"foo":"bar"}`, resp2.Description)
		require.True(t, resp2.Local)
		require.Len(t, resp2.Roles, 0)
		require.Len(t, resp2.ServiceIdentities, 1)
		svcid := resp2.ServiceIdentities[0]
		require.Len(t, svcid.Datacenters, 0)
		require.Equal(t, "test--jeff2--engineering", svcid.ServiceName)
	})

	t.Run("nearly successful login - no binding rules", func(t *testing.T) {
		method, oidcServer := setupOIDC(t, codec, "root", "dc1")

		req := structs.ACLOIDCAuthURLRequest{
			Auth: &structs.ACLOIDCAuthURLParams{
				AuthMethod:     method.Name,
				RedirectURI:    "https://example.com",
				ClientNonce:    "my-nonce",
				Meta:           map[string]string{"foo": "bar"},
				EnterpriseMeta: fooMeta,
			},
			Datacenter: "dc1",
		}
		resp := structs.ACLOIDCAuthURLResponse{}

		require.NoError(t, acl.OIDCAuthURL(&req, &resp))

		authURL := resp.AuthURL

		state := getQueryParam(t, authURL, "state")
		nonce := getQueryParam(t, authURL, "nonce")

		// set provider claims that will be returned by the mock server
		oidcServer.SetCustomClaims(sampleClaims(nonce))

		// set mock provider's expected code
		oidcServer.SetExpectedAuthCode("abc")

		req2 := structs.ACLOIDCCallbackRequest{
			Auth: &structs.ACLOIDCCallbackParams{
				AuthMethod:     method.Name,
				State:          state,
				Code:           "abc",
				ClientNonce:    "my-nonce",
				EnterpriseMeta: fooMeta,
			},
			Datacenter: "dc1",
		}
		resp2 := structs.ACLToken{}

		testutil.RequireErrorContains(t, acl.OIDCCallback(&req2, &resp2), "Permission denied")
	})
}

func TestACLEndpoint_Enterprise_OIDCCallback_partitioned(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
		c.ACLsEnabled = true
		c.ACLMasterToken = "root"
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")
	waitForLeaderEstablishment(t, s1)
	s1.fsm.State().PartitionWrite(1, &pbpartition.AdminPartition{Name: "team-foo"})
	_, err := upsertTestCustomizedNamespaceInPartition(codec, "root", "dc1", "foo", "team-foo", nil)
	require.NoError(t, err)

	acl := ACL{srv: s1}

	fooMeta := structs.EnterpriseMeta{Namespace: "foo", Partition: "team-foo"}

	sampleClaims := func(nonce string) map[string]interface{} {
		return map[string]interface{}{
			"nonce":      nonce,
			"first_name": "jeff2",
			"org": map[string]interface{}{
				"primary": "engineering",
			},
			"https://consul.test/groups": []interface{}{"foo", "bar"},
		}
	}

	t.Run("successful login", func(t *testing.T) {
		method, oidcServer := setupOIDCInPartition(t, codec, "root", "dc1", "team-foo")

		_, err = upsertTestCustomizedBindingRule(
			codec, "root", "dc1", func(rule *structs.ACLBindingRule) {
				rule.AuthMethod = method.Name
				rule.BindType = structs.BindingRuleBindTypeService
				rule.BindName = "test--${value.name}--${value.primary_org}"
				rule.Selector = "value.name == jeff2 and value.primary_org == engineering and foo in list.groups"
				rule.EnterpriseMeta = fooMeta
			})
		require.NoError(t, err)

		req := structs.ACLOIDCAuthURLRequest{
			Auth: &structs.ACLOIDCAuthURLParams{
				AuthMethod:     method.Name,
				RedirectURI:    "https://example.com",
				ClientNonce:    "my-nonce",
				Meta:           map[string]string{"foo": "bar"},
				EnterpriseMeta: fooMeta,
			},
			Datacenter: "dc1",
		}
		resp := structs.ACLOIDCAuthURLResponse{}

		require.NoError(t, acl.OIDCAuthURL(&req, &resp))

		authURL := resp.AuthURL

		state := getQueryParam(t, authURL, "state")
		nonce := getQueryParam(t, authURL, "nonce")

		// set provider claims that will be returned by the mock server
		oidcServer.SetCustomClaims(sampleClaims(nonce))

		// set mock provider's expected code
		oidcServer.SetExpectedAuthCode("abc")

		req2 := structs.ACLOIDCCallbackRequest{
			Auth: &structs.ACLOIDCCallbackParams{
				AuthMethod:     method.Name,
				State:          state,
				Code:           "abc",
				ClientNonce:    "my-nonce",
				EnterpriseMeta: fooMeta,
			},
			Datacenter: "dc1",
		}
		resp2 := structs.ACLToken{}

		require.NoError(t, acl.OIDCCallback(&req2, &resp2))

		require.Equal(t, method.Name, resp2.AuthMethod)
		require.Equal(t, `token created via OIDC login: {"foo":"bar"}`, resp2.Description)
		require.True(t, resp2.Local)
		require.Len(t, resp2.Roles, 0)
		require.Len(t, resp2.ServiceIdentities, 1)
		svcid := resp2.ServiceIdentities[0]
		require.Len(t, svcid.Datacenters, 0)
		require.Equal(t, "test--jeff2--engineering", svcid.ServiceName)
	})

	t.Run("nearly successful login - no binding rules", func(t *testing.T) {
		method, oidcServer := setupOIDCInPartition(t, codec, "root", "dc1", "team-foo")

		req := structs.ACLOIDCAuthURLRequest{
			Auth: &structs.ACLOIDCAuthURLParams{
				AuthMethod:     method.Name,
				RedirectURI:    "https://example.com",
				ClientNonce:    "my-nonce",
				Meta:           map[string]string{"foo": "bar"},
				EnterpriseMeta: fooMeta,
			},
			Datacenter: "dc1",
		}
		resp := structs.ACLOIDCAuthURLResponse{}

		require.NoError(t, acl.OIDCAuthURL(&req, &resp))

		authURL := resp.AuthURL

		state := getQueryParam(t, authURL, "state")
		nonce := getQueryParam(t, authURL, "nonce")

		// set provider claims that will be returned by the mock server
		oidcServer.SetCustomClaims(sampleClaims(nonce))

		// set mock provider's expected code
		oidcServer.SetExpectedAuthCode("abc")

		req2 := structs.ACLOIDCCallbackRequest{
			Auth: &structs.ACLOIDCCallbackParams{
				AuthMethod:     method.Name,
				State:          state,
				Code:           "abc",
				ClientNonce:    "my-nonce",
				EnterpriseMeta: fooMeta,
			},
			Datacenter: "dc1",
		}
		resp2 := structs.ACLToken{}

		testutil.RequireErrorContains(t, acl.OIDCCallback(&req2, &resp2), "Permission denied")
	})
}

func setupOIDC(t *testing.T, codec rpc.ClientCodec, masterToken string, datacenter string) (*structs.ACLAuthMethod, *oidcauthtest.Server) {
	return setupOIDCInPartition(t, codec, masterToken, datacenter, "")
}

func setupOIDCInPartition(t *testing.T, codec rpc.ClientCodec, masterToken string, datacenter string, partition string) (*structs.ACLAuthMethod, *oidcauthtest.Server) {
	// spin up a fake oidc server
	oidcServer := startSSOTestServer(t)
	oidcServer.SetClientCreds("abc", "def")

	fooMeta := structs.EnterpriseMeta{Namespace: "foo", Partition: partition}

	method, err := upsertTestCustomizedAuthMethod(codec, "root", "dc1", func(method *structs.ACLAuthMethod) {
		method.EnterpriseMeta = fooMeta
		method.Type = "oidc"
		method.MaxTokenTTL = 5 * time.Minute
		method.Config = map[string]interface{}{
			"JWTSupportedAlgs":    []string{"ES256"},
			"OIDCDiscoveryURL":    oidcServer.Addr(),
			"OIDCDiscoveryCACert": oidcServer.CACert(),
			"OIDCClientID":        "abc",
			"OIDCClientSecret":    "def",
			"AllowedRedirectURIs": []string{"https://example.com"},
			"ClaimMappings": map[string]string{
				"first_name":   "name",
				"/org/primary": "primary_org",
			},
			"ListClaimMappings": map[string]string{
				"https://consul.test/groups": "groups",
			},
			"BoundAudiences": []string{"abc"},
		}
	})
	require.NoError(t, err)

	return method, oidcServer
}

func getQueryParam(t *testing.T, inputURL, param string) string {
	t.Helper()

	m, err := url.ParseQuery(inputURL)
	if err != nil {
		t.Fatal(err)
	}
	v, ok := m[param]
	if !ok {
		t.Fatalf("query param %q not found", param)
	}
	return v[0]
}
