//go:build consulent
// +build consulent

package consul

import (
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/square/go-jose.v2/jwt"

	msgpackrpc "github.com/hashicorp/consul-net-rpc/net-rpc-msgpackrpc"
	"github.com/hashicorp/consul-net-rpc/net/rpc"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/consul/authmethod/testauth"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/agent/structs/aclfilter"
	"github.com/hashicorp/consul/internal/go-sso/oidcauth/oidcauthtest"
	"github.com/hashicorp/consul/proto/private/pbacl"
	"github.com/hashicorp/consul/proto/private/pbcommon"
	"github.com/hashicorp/consul/proto/private/pbnamespace"
	"github.com/hashicorp/consul/proto/private/pbpartition"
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

func testPartitions() []string {
	return []string{"default", "alpha"}

}

func testNamespaces() []string {
	return []string{"default", "foo"}
}

func testPartitionsExt() []string {
	return []string{"default", "alpha", "beta"}

}

func testNamespacesExt() []string {
	return []string{"default", "foo", "bar"}
}

func upsertTestCustomizedNamespace(codec rpc.ClientCodec, secret, datacenter, name string, modify func(*pbnamespace.Namespace)) (*pbnamespace.Namespace, error) {
	return upsertTestCustomizedNamespaceInPartition(codec, secret, datacenter, name, "", modify)
}

func upsertTestCustomizedNamespaceInPartition(codec rpc.ClientCodec, secret, datacenter, name string, partition string, modify func(*pbnamespace.Namespace)) (*pbnamespace.Namespace, error) {
	req := pbnamespace.NamespaceWriteRequest{
		Namespace: &pbnamespace.Namespace{
			Name:      name,
			Partition: partition,
		},
		TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: datacenter},
		WriteRequest:     &pbcommon.WriteRequest{Token: secret},
	}

	if modify != nil {
		modify(req.Namespace)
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

func upsertDelegatedPartitionACLManagementToken(codec rpc.ClientCodec, token, datacenter string) (*structs.ACLToken, error) {
	return upsertTestToken(codec, token, datacenter, func(token *structs.ACLToken) {
		token.Partition = "alpha"
		token.Policies = []structs.ACLTokenPolicyLink{
			{Name: "namespace-management"}, // TODO(partitions): Revisit this for sanity around inferring NS/AP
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

func newEntACLEndpointServer(t *testing.T) *entTestEndpointServer {
	return newEntACLEndpointServerInPartition(t, pbpartition.DefaultName)
}
func newEntACLEndpointServerInPartition(t *testing.T, partition string) *entTestEndpointServer {
	dir, srv, codec := testACLServerWithConfig(t, nil, false)
	waitForLeaderEstablishment(t, srv)

	if partition != pbpartition.DefaultName {
		req := pbpartition.PartitionWriteRequest{
			Partition: &pbpartition.Partition{Name: partition},
		}
		respRaw, err := srv.raftApplyProtobuf(structs.PartitionWriteRequestType, &req)
		require.NoError(t, err)
		require.Nil(t, respRaw)
	}

	_, err := upsertTestCustomizedNamespaceInPartition(codec, TestDefaultInitialManagementToken, "dc1", "foo", partition, func(ns *pbnamespace.Namespace) {
		ns.Description = "foo"
	})
	require.NoError(t, err)

	_, err = upsertTestCustomizedNamespaceInPartition(codec, TestDefaultInitialManagementToken, "dc1", "bar", partition, func(ns *pbnamespace.Namespace) {
		ns.Description = "bar"
	})

	require.NoError(t, err)

	return &entTestEndpointServer{
		srv:   srv,
		codec: codec,
		dir:   dir,
	}
}

func makePartitionMatrix(t *testing.T, s *entTestEndpointServer, partitions []string, nss []string) {
	for _, partition := range partitions {
		if partition != pbpartition.DefaultName {
			req := pbpartition.PartitionWriteRequest{
				Partition: &pbpartition.Partition{Name: partition},
			}
			respRaw, err := s.srv.raftApplyProtobuf(structs.PartitionWriteRequestType, &req)
			require.NoError(t, err)
			require.Nil(t, respRaw)
		}
		for _, ns := range nss {
			_, err := upsertTestCustomizedNamespaceInPartition(s.codec, TestDefaultInitialManagementToken, "dc1", ns, partition, func(ns *pbnamespace.Namespace) {
				ns.Description = "foo"
			})
			require.NoError(t, err)
		}
	}
}

// Make a nested rule segment. If the value contains an *, we make a
// prefix rule instead, with the part before the * as the prefix.
func makeNestedHelper(name, value, body string) string {
	switch {
	case value == "":
		return body
	case strings.ContainsRune(value, '*'):
		prefixValue := strings.Split(value, "*")
		return fmt.Sprintf("%s_prefix \"%s\" { %s }", name, prefixValue[0], body)
	default:
		return fmt.Sprintf("%s \"%s\" { %s }", name, value, body)
	}
}

func makeRuleHelper(partition string, namespace string, rule string) string {
	namespacePart := makeNestedHelper("namespace", namespace, rule)
	partitionPart := makeNestedHelper("partition", partition, namespacePart)
	return partitionPart
}

func makeACLRule(partition, namespace, resource, permission string) string {
	body := fmt.Sprintf("%s = \"%s\"", resource, permission)
	return makeRuleHelper(partition, namespace, body)
}

func makeAccessTokenMatrix(t *testing.T, s *entTestEndpointServer, testPartitions []string, testNamespaces []string) (map[string]map[string]*structs.ACLToken, map[string]map[string]*structs.ACLToken) {
	writeTokenMap := map[string]map[string]*structs.ACLToken{}
	readTokenMap := map[string]map[string]*structs.ACLToken{}
	for _, ap := range testPartitions {
		writeTokenMap[ap] = map[string]*structs.ACLToken{}
		readTokenMap[ap] = map[string]*structs.ACLToken{}
		for _, ns := range testNamespaces {
			var rules string
			rules = makeACLRule(ap, ns, "acl", "write")
			writeToken, err := upsertTestTokenWithPolicyRulesInEntMeta(s.codec, TestDefaultInitialManagementToken, "dc1",
				rules,
				&acl.EnterpriseMeta{Namespace: ns, Partition: ap})
			require.NoError(t, err)
			writeTokenMap[ap][ns] = writeToken

			rules = makeACLRule(ap, ns, "acl", "read")
			readToken, err := upsertTestTokenWithPolicyRulesInEntMeta(s.codec, TestDefaultInitialManagementToken, "dc1",
				rules,
				&acl.EnterpriseMeta{Namespace: ns, Partition: ap})
			require.NoError(t, err)
			readTokenMap[ap][ns] = readToken
		}
	}
	return readTokenMap, writeTokenMap
}

func makeTokenMatrix(t *testing.T, testPartitions []string, testNamespaces []string, s *entTestEndpointServer) map[string]map[string]*structs.ACLToken {
	targetPolicyMap := map[string]map[string]*structs.ACLToken{}
	for _, ap := range testPartitions {
		targetPolicyMap[ap] = map[string]*structs.ACLToken{}
		for _, ns := range testNamespaces {
			targetToken, err := upsertTestToken(s.codec, TestDefaultInitialManagementToken, "dc1", func(token *structs.ACLToken) {
				token.Namespace = ns
				token.Partition = ap
			})
			require.NoError(t, err)
			targetPolicyMap[ap][ns] = targetToken
		}
	}
	return targetPolicyMap
}

func makePolicyMatrix(t *testing.T, testPartitions []string, testNamespaces []string, s *entTestEndpointServer) map[string]map[string]*structs.ACLPolicy {
	targetPolicyMap := map[string]map[string]*structs.ACLPolicy{}
	for _, ap := range testPartitions {
		targetPolicyMap[ap] = map[string]*structs.ACLPolicy{}
		for _, ns := range testNamespaces {
			targetPolicy, err := upsertTestCustomizedPolicy(s.codec, TestDefaultInitialManagementToken, "dc1", func(policy *structs.ACLPolicy) {
				policy.Namespace = ns
				policy.Partition = ap
				policy.Rules = `acl = "write"`
			})
			require.NoError(t, err)
			targetPolicyMap[ap][ns] = targetPolicy
		}
	}
	return targetPolicyMap
}

func makeRoleMatrix(t *testing.T, testPartitions []string, testNamespaces []string, s *entTestEndpointServer) map[string]map[string]*structs.ACLRole {
	targetRoleMap := map[string]map[string]*structs.ACLRole{}
	for _, ap := range testPartitions {
		targetRoleMap[ap] = map[string]*structs.ACLRole{}
		for _, ns := range testNamespaces {
			targetRole, err := upsertTestCustomizedRole(s.codec, TestDefaultInitialManagementToken, "dc1", func(role *structs.ACLRole) {
				role.Namespace = ns
				role.Partition = ap
			})
			require.NoError(t, err)
			targetRoleMap[ap][ns] = targetRole
		}
	}
	return targetRoleMap
}

func makeAuthMethodMatrix(t *testing.T, testPartitions []string, testNamespaces []string, s *entTestEndpointServer) map[string]map[string]*structs.ACLAuthMethod {
	targetMap := map[string]map[string]*structs.ACLAuthMethod{}
	for _, ap := range testPartitions {
		targetMap[ap] = map[string]*structs.ACLAuthMethod{}
		for _, ns := range testNamespaces {
			targetAuthMethod, err := upsertTestCustomizedAuthMethod(s.codec, TestDefaultInitialManagementToken, "dc1", func(role *structs.ACLAuthMethod) {
				role.Namespace = ns
				role.Partition = ap
			})
			require.NoError(t, err)
			targetMap[ap][ns] = targetAuthMethod
		}
	}
	return targetMap
}

func makeBindingRuleMatrix(t *testing.T, testPartitions []string, testNamespaces []string, s *entTestEndpointServer) map[string]map[string]*structs.ACLBindingRule {
	targetMap := map[string]map[string]*structs.ACLBindingRule{}
	for _, ap := range testPartitions {
		targetMap[ap] = map[string]*structs.ACLBindingRule{}
		for _, ns := range testNamespaces {
			method, err := upsertTestCustomizedAuthMethod(s.codec, TestDefaultInitialManagementToken, "dc1", func(method *structs.ACLAuthMethod) {
				method.Namespace = ns
				method.Partition = ap
			})
			require.NoError(t, err)

			targetBindingRule, err := upsertTestCustomizedBindingRule(s.codec, TestDefaultInitialManagementToken, "dc1", func(rule *structs.ACLBindingRule) {
				rule.AuthMethod = method.Name
				rule.BindName = fmt.Sprintf("test_%s_%s", ap, ns)
				rule.BindType = structs.BindingRuleBindTypeService
				rule.Namespace = ns
				rule.Partition = ap
			})
			require.NoError(t, err)

			targetMap[ap][ns] = targetBindingRule
		}
	}
	return targetMap
}

// Tests for various ACL failure permutations
type testcaseAclFailure struct {
	description        string
	queryAP, queryNS   string
	targetAP, targetNS string
	usingToken         string
	expectNil          bool
	expectErr          string
}

func aclPolicyHelperAllow(tokenAP, tokenNS, targetAP, targetNS, queryAP, queryNS string) (skip bool, errorMsg string) {
	if (tokenAP == queryAP) && (tokenNS == queryNS) {
		if (tokenAP == targetAP) && (tokenNS == targetNS) {
			return true, "" // Allowed actions are covered elsewhere, so we skip
		} else {
			return false, "" // Expect some sort of empty return
		}
	} else {
		return false, "Permission denied"
	}
}

func aclPolicyHelperAllowNotFound(tokenAP, tokenNS, targetAP, targetNS, queryAP, queryNS string) (skip bool, errorMsg string) {
	if (tokenAP == queryAP) && (tokenNS == queryNS) {
		if (tokenAP == targetAP) && (tokenNS == targetNS) {
			return true, "" // Allowed actions are covered elsewhere, so we skip
		} else {
			return false, "not found" // Expect some sort of empty return
		}
	} else {
		return false, "Permission denied"
	}
}

func aclPolicyHelperAllowNotPermitted(tokenAP, tokenNS, targetAP, targetNS, queryAP, queryNS string) (skip bool, errorMsg string) {
	if (tokenAP == queryAP) && (tokenNS == queryNS) {
		if (tokenAP == targetAP) && (tokenNS == targetNS) {
			return true, "" // Allowed actions are covered elsewhere, so we skip
		} else {
			// Changing AP/NS not permitted
			return false, "not permitted" // Expect some sort of empty return
		}
	} else {
		return false, "Permission denied"
	}
}

func aclPolicyHelperAllowNotPermittedVariant1(tokenAP, tokenNS, targetAP, targetNS, queryAP, queryNS string) (skip bool, errorMsg string) {
	if (tokenAP == queryAP) && (tokenNS == queryNS) {
		if tokenNS == targetNS {
			if tokenAP == targetAP {
				return true, "" // Allowed actions are covered elsewhere, so we skip
			} else {
				return false, "cannot find"
			}
		} else {
			// Changing AP/NS not permitted
			return false, "not permitted" // Expect some sort of empty return
		}
	} else {
		return false, "Permission denied"
	}
}

func aclPolicyHelperDeny(tokenAP, tokenNS, targetAP, targetNS, queryAP, queryNS string) (skip bool, errorMsg string) {
	if (tokenAP == queryAP) && (tokenNS == queryNS) {
		return false, "Permission denied"
	} else {
		return false, "Permission denied"
	}
}

func aclPolicyHelperDenyNotFound(tokenAP, tokenNS, targetAP, targetNS, queryAP, queryNS string) (skip bool, errorMsg string) {
	if (tokenAP == queryAP) && (tokenNS == queryNS) {
		if (tokenAP == targetAP) && (tokenNS == targetNS) {
			return false, "Permission denied"
		} else {
			return false, "not found"
		}
	} else {
		return false, "Permission denied"
	}
}

func testACLPermutations(t *testing.T, prefix string,
	aclPolicyHelper func(tokenAP, tokenNS, targetAP, targetNS, queryAP, queryNS string) (skip bool, errorMsg string),
	accessTokenMap map[string]map[string]*structs.ACLToken,
	run func(t *testing.T, tc testcaseAclFailure)) {
	counter := 1
	APList := testPartitions()
	NSList := testNamespaces()

	for _, tokenAP := range APList {
		for _, tokenNS := range NSList {
			for _, targetAP := range APList {
				for _, targetNS := range NSList {
					for _, queryAP := range APList {
						for _, queryNS := range NSList {
							desc := fmt.Sprintf("%s %d Mix match access (%s %s) targeting (%s %s) query (%s %s)",
								prefix, counter, tokenAP, tokenNS, targetAP, targetNS, queryAP, queryNS)

							testcase := testcaseAclFailure{
								description: desc,
								usingToken:  accessTokenMap[tokenAP][tokenNS].SecretID,
								queryAP:     queryAP,
								queryNS:     queryNS,
								targetAP:    targetAP,
								targetNS:    targetNS,
							}

							skip, errorMsg := aclPolicyHelper(tokenAP, tokenNS, targetAP, targetNS, queryAP, queryNS)

							if skip {
								continue
							} else {
								testcase.expectNil = false
								testcase.expectErr = errorMsg
							}

							t.Run(desc, func(t *testing.T) {
								run(t, testcase)
							})
							counter += 1
						}
					}
				}
			}
		}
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
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "default"},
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

type testcaseAclBase struct {
	name        string
	ap, ns      string
	usingToken  string
	expectToken *structs.ACLToken
	expectErr   string
}

func TestACLEndpoint_Enterprise_TokenRead_ACLCover(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)
	makePartitionMatrix(t, s, testPartitionsExt(), testNamespacesExt())

	readTokenMap, writeTokenMap := makeAccessTokenMatrix(t, s, testPartitions(), testNamespaces())
	targetTokenMap := makeTokenMatrix(t, testPartitions(), testNamespaces(), s)

	run := func(t *testing.T, tc testcaseAclFailure) {
		t.Helper()

		req := structs.ACLTokenGetRequest{
			Datacenter:     "dc1",
			TokenID:        targetTokenMap[tc.targetAP][tc.targetNS].AccessorID,
			TokenIDType:    structs.ACLTokenAccessor,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: tc.queryNS, Partition: tc.queryAP},
			QueryOptions:   structs.QueryOptions{Token: tc.usingToken},
		}
		resp := structs.ACLTokenResponse{}

		var err = msgpackrpc.CallWithCodec(s.codec, "ACL.TokenRead", &req, &resp)

		if tc.expectErr != "" {
			require.Error(t, err)
			require.Contains(t, err.Error(), tc.expectErr)
			require.Nil(t, resp.Token)
		} else {
			require.NoError(t, err)
			require.Nil(t, resp.Token)
		}
	}

	testACLPermutations(t, "ACLTokenRead with WriteToken", aclPolicyHelperAllowNotFound, writeTokenMap, run)
	testACLPermutations(t, "ACLTokenRead with ReadToken", aclPolicyHelperAllowNotFound, readTokenMap, run)
}

func TestACLEndpoint_Enterprise_TokenRead_ACL(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	makePartitionMatrix(t, s, testPartitionsExt(), testNamespacesExt())

	_, writeTokenMap := makeAccessTokenMatrix(t, s, testPartitions(), testNamespaces())
	targetTokenMap := makeTokenMatrix(t, testPartitions(), testNamespaces(), s)

	type testcase struct {
		testcaseAclBase
		token       string
		expectToken *structs.ACLToken
		expectErr   string
	}

	run := func(t *testing.T, tc testcase) {
		t.Helper()

		req := structs.ACLTokenGetRequest{
			Datacenter:  "dc1",
			TokenID:     tc.token,
			TokenIDType: structs.ACLTokenAccessor,
		}

		req.QueryOptions.Token = tc.usingToken

		if tc.ns != "" {
			req.Namespace = tc.ns
		}
		if tc.ap != "" {
			req.Partition = tc.ap
		}

		resp := structs.ACLTokenResponse{}

		var err = msgpackrpc.CallWithCodec(s.codec, "ACL.TokenRead", &req, &resp)

		if tc.expectErr != "" {
			require.Error(t, err)
			require.Contains(t, err.Error(), tc.expectErr)
			require.Nil(t, resp.Token)
		} else {
			require.NoError(t, err)
			require.Equal(t, resp.Token, tc.expectToken)
		}
	}

	tcs := []testcase{
		{
			testcaseAclBase: testcaseAclBase{
				name:       "Same NS, AP works",
				usingToken: TestDefaultInitialManagementToken,
				ns:         "default",
				ap:         "default"},
			token:       targetTokenMap["default"]["default"].AccessorID,
			expectToken: targetTokenMap["default"]["default"],
		},
		{
			testcaseAclBase: testcaseAclBase{
				name:       "Token in different NS, same AP fails",
				usingToken: TestDefaultInitialManagementToken,
				ns:         "default",
				ap:         "default",
			},
			token:       targetTokenMap["default"]["foo"].AccessorID,
			expectToken: nil,
			expectErr:   "token not found in namespace default: ACL not found",
		},
		{
			testcaseAclBase: testcaseAclBase{
				name:       "Token in same NS, different AP fails",
				usingToken: TestDefaultInitialManagementToken,
				ns:         "default",
				ap:         "default",
			},
			token:       targetTokenMap["alpha"]["default"].AccessorID,
			expectToken: nil,
			expectErr:   "token not found in namespace default: ACL not found",
		},
		{
			testcaseAclBase: testcaseAclBase{
				name:       "Token in different NS, different AP fails",
				usingToken: TestDefaultInitialManagementToken,
				ns:         "default",
				ap:         "default",
			},
			token:       targetTokenMap["alpha"]["foo"].AccessorID,
			expectToken: nil,
			expectErr:   "token not found in namespace default: ACL not found",
		},
		{ // Group matching namespace to target works
			testcaseAclBase: testcaseAclBase{
				name:       "Different ns,ap looking for token in Same NS, AP works",
				usingToken: writeTokenMap["alpha"]["foo"].SecretID,
				ns:         targetTokenMap["default"]["default"].Namespace,
				ap:         targetTokenMap["default"]["default"].Partition,
			},
			token:     targetTokenMap["default"]["default"].AccessorID,
			expectErr: "Permission denied",
		},
		{
			testcaseAclBase: testcaseAclBase{
				name:       "Token in different NS, same AP fails",
				usingToken: writeTokenMap["alpha"]["foo"].SecretID,
				ns:         targetTokenMap["default"]["foo"].Namespace,
				ap:         targetTokenMap["default"]["foo"].Partition,
			},
			token:     targetTokenMap["default"]["foo"].AccessorID,
			expectErr: "Permission denied",
		},
		{
			testcaseAclBase: testcaseAclBase{
				name:       "Token in same NS, different AP fails",
				usingToken: writeTokenMap["alpha"]["foo"].SecretID,
				ns:         targetTokenMap["alpha"]["default"].Namespace,
				ap:         targetTokenMap["alpha"]["default"].Partition,
			},
			token:     targetTokenMap["alpha"]["default"].AccessorID,
			expectErr: "Permission denied",
		},
		{
			testcaseAclBase: testcaseAclBase{
				name:       "Token in ap, ns looking for tokens in all the wrong places",
				usingToken: writeTokenMap["alpha"]["foo"].SecretID,
				ns:         targetTokenMap["alpha"]["foo"].Namespace,
				ap:         targetTokenMap["alpha"]["foo"].Partition,
			},
			token:       targetTokenMap["alpha"]["foo"].AccessorID,
			expectToken: targetTokenMap["alpha"]["foo"],
		},
		// GROUP ns/ap matches access policyId
		{
			testcaseAclBase: testcaseAclBase{
				name:       "Different ns,ap looking for token in default fails",
				usingToken: writeTokenMap["alpha"]["foo"].SecretID,
				ns:         writeTokenMap["alpha"]["foo"].Namespace,
				ap:         writeTokenMap["alpha"]["foo"].Partition,
			},
			token:       targetTokenMap["default"]["default"].AccessorID,
			expectToken: nil,
			expectErr:   "token not found in namespace foo: ACL not found",
		},
		{
			testcaseAclBase: testcaseAclBase{
				name:       "Different ns,ap looking for token in non default ns fails",
				usingToken: writeTokenMap["alpha"]["foo"].SecretID,
				ns:         writeTokenMap["alpha"]["foo"].Namespace,
				ap:         writeTokenMap["alpha"]["foo"].Partition,
			},
			token:       targetTokenMap["default"]["foo"].AccessorID,
			expectToken: nil,
			expectErr:   "token not found in namespace foo: ACL not found",
		},
		{
			testcaseAclBase: testcaseAclBase{
				name:       "Different ns,ap looking for token in right partition, wrong ns fails",
				usingToken: writeTokenMap["alpha"]["foo"].SecretID,
				ns:         writeTokenMap["alpha"]["foo"].Namespace,
				ap:         writeTokenMap["alpha"]["foo"].Partition,
			},
			token:       targetTokenMap["alpha"]["default"].AccessorID,
			expectToken: nil,
			expectErr:   "token not found in namespace foo: ACL not found",
		},
		{
			testcaseAclBase: testcaseAclBase{
				name:       "Different ns, ap, looking for right partition, right ns succeeds",
				usingToken: writeTokenMap["alpha"]["foo"].SecretID,
				ns:         writeTokenMap["alpha"]["foo"].Namespace,
				ap:         writeTokenMap["alpha"]["foo"].Partition,
			},
			token:       targetTokenMap["alpha"]["foo"].AccessorID,
			expectToken: targetTokenMap["alpha"]["foo"],
		},
		// Wildcard
		{
			testcaseAclBase: testcaseAclBase{
				name:       "Wildcard ns looking for token in default ap/ns with good acl fails",
				usingToken: TestDefaultInitialManagementToken,
				ns:         "default",
				ap:         "*",
			},
			token:     targetTokenMap["default"]["default"].AccessorID,
			expectErr: "Wildcards are not allowed",
		},
		{
			testcaseAclBase: testcaseAclBase{
				name:       "Wildcard ap looking for token in default ap/ns with good acl succeeds",
				usingToken: TestDefaultInitialManagementToken,
				ns:         "*",
				ap:         "default",
			},
			token:       targetTokenMap["default"]["default"].AccessorID,
			expectToken: targetTokenMap["default"]["default"],
		},
		{
			testcaseAclBase: testcaseAclBase{
				name:       "Wildcard looking for token in different ns/ap with insufficient acl fails",
				usingToken: writeTokenMap["alpha"]["foo"].SecretID,
				ns:         "foo",
				ap:         "*",
			},
			token:     targetTokenMap["alpha"]["foo"].AccessorID,
			expectErr: "Wildcards are not allowed",
		},
		{
			testcaseAclBase: testcaseAclBase{
				name:       "Wildcard ap looking for token in default ap/ns with good acl succeeds",
				usingToken: writeTokenMap["alpha"]["foo"].SecretID,
				ns:         "*",
				ap:         "alpha",
			},
			token:       targetTokenMap["alpha"]["foo"].AccessorID,
			expectToken: targetTokenMap["alpha"]["foo"],
		},
	}

	for c, tc := range tcs {
		title := fmt.Sprintf("TokenRead ACL #%d: %s", c, tc.name)
		t.Run(title, func(t *testing.T) {
			run(t, tc)
		})
	}
}

func TestACLEndpoint_Enterprise_TokenRead(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	makePartitionMatrix(t, s, testPartitionsExt(), testNamespacesExt())
	_, writeTokenMap := makeAccessTokenMatrix(t, s, testPartitions(), testNamespacesExt())

	fooACLRead, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultInitialManagementToken, "dc1", `namespace "foo" { acl = "read" }`)
	require.NoError(t, err)
	barACLRead, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultInitialManagementToken, "dc1", `namespace "bar" { acl = "read" }`)
	require.NoError(t, err)

	nsToken, err := upsertTestToken(s.codec, TestDefaultInitialManagementToken, "dc1", func(token *structs.ACLToken) {
		token.Namespace = "fOo"
	})
	require.NoError(t, err)

	nsACLWrite, err := upsertDelegatedACLManagementToken(s.codec, TestDefaultInitialManagementToken, "dc1")
	require.NoError(t, err)

	t.Run("namespaced-token", func(t *testing.T) {
		req := structs.ACLTokenGetRequest{
			Datacenter:     "dc1",
			TokenID:        nsToken.AccessorID,
			TokenIDType:    structs.ACLTokenAccessor,
			QueryOptions:   structs.QueryOptions{Token: writeTokenMap["default"]["foo"].SecretID},
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "fOo"},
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
			QueryOptions:   structs.QueryOptions{Token: TestDefaultInitialManagementToken},
			EnterpriseMeta: acl.EnterpriseMeta{Partition: "*", Namespace: "default"},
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
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		}

		resp := structs.ACLTokenResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.TokenRead", &req, &resp)
		require.NoError(t, err)

		expected := &structs.ACLToken{}
		*expected = *nsToken
		expected.SecretID = aclfilter.RedactedToken

		require.Equal(t, expected, resp.Token)
	})

	t.Run("namespaced-token-not-found", func(t *testing.T) {
		req := structs.ACLTokenGetRequest{
			Datacenter:     "dc1",
			TokenID:        nsToken.AccessorID,
			TokenIDType:    structs.ACLTokenAccessor,
			QueryOptions:   structs.QueryOptions{Token: TestDefaultInitialManagementToken},
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "default"},
		}

		resp := structs.ACLTokenResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.TokenRead", &req, &resp)
		require.Error(t, err)
		require.ErrorContains(t, err, "token not found in namespace default: ACL not found")
		require.Nil(t, resp.Token)
	})

	t.Run("permission-denied", func(t *testing.T) {
		req := structs.ACLTokenGetRequest{
			Datacenter:     "dc1",
			TokenID:        nsToken.AccessorID,
			TokenIDType:    structs.ACLTokenAccessor,
			QueryOptions:   structs.QueryOptions{Token: barACLRead.SecretID},
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "default"},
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

	t.Run("expanded output with namespace defaults", func(t *testing.T) {
		entMeta := acl.EnterpriseMeta{Namespace: "foo", Partition: "alpha"}
		p1, err := upsertTestPolicyWithRulesInEntMeta(s.codec, TestDefaultInitialManagementToken, "dc1", "", &entMeta)
		require.NoError(t, err)

		p2, err := upsertTestPolicyWithRulesInEntMeta(s.codec, TestDefaultInitialManagementToken, "dc1", "", &entMeta)
		require.NoError(t, err)

		r1, err := upsertTestCustomizedRole(s.codec, TestDefaultInitialManagementToken, "dc1", func(role *structs.ACLRole) {
			role.Policies = []structs.ACLRolePolicyLink{
				{
					ID: p2.ID,
				},
			}
			role.EnterpriseMeta = entMeta
		})
		require.NoError(t, err)

		_, err = upsertTestCustomizedNamespaceInPartition(s.codec, TestDefaultInitialManagementToken, "dc1", "foo", "alpha", func(ns *pbnamespace.Namespace) {
			ns.ACLs = &pbnamespace.NamespaceACLConfig{
				PolicyDefaults: []*pbacl.ACLLink{
					{
						ID: p1.ID,
					},
				},
				RoleDefaults: []*pbacl.ACLLink{
					{
						ID: r1.ID,
					},
				},
			}
		})
		require.NoError(t, err)

		setReq := structs.ACLTokenSetRequest{
			Datacenter: "dc1",
			ACLToken: structs.ACLToken{
				Description:    "foobar",
				Local:          false,
				EnterpriseMeta: entMeta,
			},
			WriteRequest: structs.WriteRequest{Token: TestDefaultInitialManagementToken},
		}

		setResp := structs.ACLToken{}
		err = msgpackrpc.CallWithCodec(s.codec, "ACL.TokenSet", &setReq, &setResp)
		require.NoError(t, err)
		require.NotEmpty(t, setResp.AccessorID)

		req := structs.ACLTokenGetRequest{
			Datacenter:     "dc1",
			TokenID:        setResp.AccessorID,
			TokenIDType:    structs.ACLTokenAccessor,
			Expanded:       true,
			EnterpriseMeta: entMeta,
			QueryOptions:   structs.QueryOptions{Token: TestDefaultInitialManagementToken},
		}
		resp := structs.ACLTokenResponse{}
		err = msgpackrpc.CallWithCodec(s.codec, "ACL.TokenRead", &req, &resp)
		require.NoError(t, err)
		require.NotNil(t, resp.Token)
		require.ElementsMatch(t, []*structs.ACLPolicy{p1, p2}, resp.ExpandedPolicies)
		require.ElementsMatch(t, []*structs.ACLRole{r1}, resp.ExpandedRoles)
	})
}

func TestACLEndpoint_Enterprise_TokenClone_ACLCover(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	makePartitionMatrix(t, s, testPartitionsExt(), testNamespacesExt())
	readTokenMap, writeTokenMap := makeAccessTokenMatrix(t, s, testPartitions(), testNamespaces())
	targetTokenMap := makeTokenMatrix(t, testPartitions(), testNamespaces(), s)

	run := func(t *testing.T, tc testcaseAclFailure) {
		t.Helper()

		req := structs.ACLTokenSetRequest{
			Datacenter: "dc1",
			ACLToken: structs.ACLToken{
				AccessorID:     targetTokenMap[tc.targetAP][tc.targetNS].AccessorID,
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: tc.queryNS, Partition: tc.queryAP},
			},
			WriteRequest: structs.WriteRequest{Token: tc.usingToken},
		}

		resp := structs.ACLToken{}

		var err = msgpackrpc.CallWithCodec(s.codec, "ACL.TokenClone", &req, &resp)

		if tc.expectErr != "" {
			require.Error(t, err)
			require.Contains(t, err.Error(), tc.expectErr)
			require.Empty(t, resp.AccessorID)
		} else {
			require.NoError(t, err)
			require.Empty(t, resp.AccessorID)
			require.Empty(t, resp.SecretID)
		}
	}

	testACLPermutations(t, "ACLTokenClone with WriteToken", aclPolicyHelperAllowNotFound, writeTokenMap, run)
	testACLPermutations(t, "ACLTokenClone with ReadToken", aclPolicyHelperDeny, readTokenMap, run)
}

func TestACLEndpoint_Enterprise_TokenClone(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	makePartitionMatrix(t, s, testPartitionsExt(), testNamespacesExt())
	_, writeTokenMap := makeAccessTokenMatrix(t, s, testPartitions(), testNamespacesExt())

	nsToken, err := upsertTestToken(s.codec, TestDefaultInitialManagementToken, "dc1", func(token *structs.ACLToken) {
		token.Namespace = "foO"
	})
	require.NoError(t, err)

	_, err = upsertTestToken(s.codec, TestDefaultInitialManagementToken, "dc1", func(token *structs.ACLToken) {
		token.Partition = "alpha"
	})
	require.NoError(t, err)

	nsACLWrite, err := upsertDelegatedACLManagementToken(s.codec, TestDefaultInitialManagementToken, "dc1")
	require.NoError(t, err)

	t.Run("permission-denied", func(t *testing.T) {
		req := structs.ACLTokenSetRequest{
			Datacenter: "dc1",
			ACLToken: structs.ACLToken{
				AccessorID:     nsToken.AccessorID,
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			},
			WriteRequest: structs.WriteRequest{Token: writeTokenMap["default"]["bar"].SecretID},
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
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "bar"},
			},
			WriteRequest: structs.WriteRequest{Token: writeTokenMap["default"]["bar"].SecretID},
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
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "Foo"},
			},
			WriteRequest: structs.WriteRequest{Token: writeTokenMap["default"]["foo"].SecretID},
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

// TODO Make sure we get create as well as overwrite here...
func TestACLEndpoint_Enterprise_TokenSet_ACLCover(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	makePartitionMatrix(t, s, testPartitionsExt(), testNamespacesExt())
	readTokenMap, writeTokenMap := makeAccessTokenMatrix(t, s, testPartitions(), testNamespaces())
	targetTokenMap := makeTokenMatrix(t, testPartitions(), testNamespaces(), s)

	run := func(t *testing.T, tc testcaseAclFailure) {
		t.Helper()

		req := structs.ACLTokenSetRequest{
			Datacenter: "dc1",
			ACLToken: structs.ACLToken{
				AccessorID:     targetTokenMap[tc.targetAP][tc.targetNS].AccessorID,
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: tc.queryNS, Partition: tc.queryAP},
			},
			WriteRequest: structs.WriteRequest{Token: tc.usingToken},
		}

		resp := structs.ACLToken{}

		var err = msgpackrpc.CallWithCodec(s.codec, "ACL.TokenSet", &req, &resp)

		if tc.expectErr != "" {
			require.Error(t, err)
			require.Contains(t, err.Error(), tc.expectErr)
			require.Empty(t, resp.AccessorID)
		} else {
			require.NoError(t, err)
			require.Empty(t, resp.AccessorID)
			require.Empty(t, resp.SecretID)
		}
	}

	testACLPermutations(t, "ACLTokenSet with WriteToken", aclPolicyHelperAllowNotPermitted, writeTokenMap, run)
	testACLPermutations(t, "ACLTokenSet with ReadToken", aclPolicyHelperDeny, readTokenMap, run)
}

func TestACLEndpoint_Enterprise_TokenSet(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	makePartitionMatrix(t, s, testPartitionsExt(), testNamespacesExt())
	_, writeTokenMap := makeAccessTokenMatrix(t, s, testPartitions(), testNamespacesExt())

	bazACLWrite, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultInitialManagementToken, "dc1", `namespace "baz" { acl = "write" }`)
	require.NoError(t, err)

	alphaDefaultACLWrite, err := upsertTestTokenWithPolicyRulesInEntMeta(s.codec, TestDefaultInitialManagementToken, "dc1",
		makeACLRule("alpha", "default", "acl", "write"),
		&acl.EnterpriseMeta{Namespace: "default", Partition: "alpha"})
	require.NoError(t, err)

	testRole, err := upsertTestRole(s.codec, TestDefaultInitialManagementToken, "dc1")
	require.NoError(t, err)
	require.Equal(t, "default", testRole.EnterpriseMeta.NamespaceOrDefault())

	nsACLWrite, err := upsertDelegatedACLManagementToken(s.codec, TestDefaultInitialManagementToken, "dc1")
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
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			},
			WriteRequest: structs.WriteRequest{Token: writeTokenMap["default"]["bar"].SecretID},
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
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "baz"},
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
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			},
			WriteRequest: structs.WriteRequest{Token: writeTokenMap["default"]["foo"].SecretID},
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

	t.Run("policy-not-in-partition", func(t *testing.T) {
		req := structs.ACLTokenSetRequest{
			Datacenter: "dc1",
			ACLToken: structs.ACLToken{
				Policies: []structs.ACLTokenPolicyLink{
					{
						ID: structs.ACLPolicyGlobalManagementID,
					},
				},
				EnterpriseMeta: acl.EnterpriseMeta{Partition: "alpha"},
			},
			WriteRequest: structs.WriteRequest{Token: alphaDefaultACLWrite.SecretID},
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

	t.Run("Create it using Policies that it shouldn't be able to", func(t *testing.T) {
		t.Skip("TODO Partitions: This is a real bug that needs to be fixed before final release")

		makePartitionMatrix(t, s, testPartitions(), testNamespaces())

		// Make a token with privs only in default..
		writeToken, err := upsertTestTokenWithPolicyRulesInEntMeta(s.codec, TestDefaultInitialManagementToken, "dc1",
			makeACLRule("default", "default", "acl", "write"),
			&acl.EnterpriseMeta{Namespace: "default", Partition: "default"})
		require.NoError(t, err)

		// make a few tokens to look at:
		noSeeMe, err := upsertTestToken(s.codec, TestDefaultInitialManagementToken, "dc1", func(token *structs.ACLToken) {
			token.Namespace = "default"
			token.Partition = "alpha"
		})
		require.NoError(t, err)

		// can we mismatch policy inner and outer partitions?
		policy1, err := upsertTestCustomizedPolicy(s.codec, TestDefaultInitialManagementToken, "dc1",
			func(policy *structs.ACLPolicy) {
				policy.Namespace = "default"
				policy.Partition = "default"
				policy.Rules = makeACLRule("alpha", "default", "acl", "write")
			})
		require.NoError(t, err)
		_ = policy1

		alphaWriteToken, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultInitialManagementToken, "dc1",
			makeACLRule("alpha", "", "acl", "write"))
		require.NoError(t, err)
		policy2_Id := alphaWriteToken.Policies[0].ID

		// Create a token using a stolen policy
		req := structs.ACLTokenSetRequest{
			Datacenter: "dc1",
			ACLToken: structs.ACLToken{
				Description: "foobar",
				Policies: []structs.ACLTokenPolicyLink{
					{
						ID: policy2_Id,
					},
				},
				Local: false,
			},
			WriteRequest: structs.WriteRequest{Token: writeToken.SecretID},
		}

		resp := structs.ACLToken{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.TokenSet", &req, &resp)
		require.NoError(t, err)

		rogue1 := resp.SecretID

		reqRead := structs.ACLTokenGetRequest{
			Datacenter:  "dc1",
			TokenID:     noSeeMe.AccessorID,
			TokenIDType: structs.ACLTokenAccessor,
			EnterpriseMeta: acl.EnterpriseMeta{
				Namespace: "default",
				Partition: "alpha"},
		}
		reqRead.QueryOptions.Token = rogue1
		respRead := structs.ACLTokenResponse{}
		err = msgpackrpc.CallWithCodec(s.codec, "ACL.TokenRead", &reqRead, &respRead)

		// TODO Should return error
		//require.NoError(t, err)
		//require.Equal(t, respRead.Token, noSeeMe)
		require.Error(t, err)
	})

	t.Run("Create a token using policies that it shouldn't be able to, starting from the default partition", func(t *testing.T) {
		t.Skip("TODO Partitions: This is a real bug that needs to be fixed before final release")

		makePartitionMatrix(t, s, testPartitionsExt(), testNamespaces())

		// Make a token with privs only in default..
		defaultWriteToken, err := upsertTestTokenWithPolicyRulesInEntMeta(s.codec, TestDefaultInitialManagementToken, "dc1",
			makeACLRule("default", "default", "acl", "write"),
			&acl.EnterpriseMeta{Namespace: "default", Partition: "default"})
		require.NoError(t, err)

		// make a token we shouldn't be able to see; probably could be some other acl object and still work.
		noSeeMe, err := upsertTestToken(s.codec, TestDefaultInitialManagementToken, "dc1", func(token *structs.ACLToken) {
			token.Namespace = "default"
			token.Partition = "alpha"
		})
		require.NoError(t, err)

		// assume someone has write access to partition alpha and we learn their policy id (or name even)
		alphaWriteToken, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultInitialManagementToken, "dc1",
			makeACLRule("alpha", "", "acl", "write"))
		require.NoError(t, err)
		stolenPolicyName := alphaWriteToken.Policies[0].Name

		// Create a token using a stolen policy and the defaultWriteToken (which shouldn't be granting any privs on alpha)
		req := structs.ACLTokenSetRequest{
			Datacenter: "dc1",
			ACLToken: structs.ACLToken{
				Description: "rogue1",
				Policies: []structs.ACLTokenPolicyLink{
					{
						Name: stolenPolicyName,
					},
				},
				Local: false,
			},
			WriteRequest: structs.WriteRequest{Token: defaultWriteToken.SecretID},
		}

		resp := structs.ACLToken{}
		err = msgpackrpc.CallWithCodec(s.codec, "ACL.TokenSet", &req, &resp)
		require.NoError(t, err)

		// now we have a rogue token with write privs on alpha
		rogue1 := resp.SecretID
		_ = rogue1

		// go look at something we shouldn't be able to see.
		reqRead := structs.ACLTokenGetRequest{
			Datacenter:  "dc1",
			TokenID:     noSeeMe.AccessorID,
			TokenIDType: structs.ACLTokenAccessor,
			EnterpriseMeta: acl.EnterpriseMeta{
				Namespace: "default",
				Partition: "alpha"},
		}
		reqRead.QueryOptions.Token = rogue1
		respRead := structs.ACLTokenResponse{}
		err = msgpackrpc.CallWithCodec(s.codec, "ACL.TokenRead", &reqRead, &respRead)

		// see what I found!
		// TODO Should return error
		//require.NoError(t, err)
		//.Equal(t, respRead.Token, noSeeMe)
		require.Error(t, err)
	})

	t.Run("Create a token using policies that it shouldn't be able to, starting from a non-default partition", func(t *testing.T) {
		t.Skip("TODO Partitions: This is a real bug that needs to be fixed before final release")

		// HAVENT MADE THIS ONE WORK YET
		makePartitionMatrix(t, s, testPartitionsExt(), testNamespaces())

		// Make a token with privs only in beta..
		betaWriteToken, err := upsertTestTokenWithPolicyRulesInEntMeta(s.codec, TestDefaultInitialManagementToken, "dc1",
			makeACLRule("beta", "default", "acl", "write"),
			&acl.EnterpriseMeta{Partition: "beta", Namespace: "default"})
		require.NoError(t, err)

		// make a token we shouldn't be able to see; probably could be some other acl object and still work.
		noSeeMe, err := upsertTestToken(s.codec, TestDefaultInitialManagementToken, "dc1", func(token *structs.ACLToken) {
			token.Namespace = "default"
			token.Partition = "alpha"
		})
		require.NoError(t, err)

		// assume someone has write access to partition alpha and we learn their policy id (or name even)
		alphaWriteToken, err := upsertTestTokenWithPolicyRulesInEntMeta(s.codec, TestDefaultInitialManagementToken,
			"dc1",
			makeACLRule("alpha", "", "acl", "write"),
			&acl.EnterpriseMeta{Partition: "alpha", Namespace: "default"},
		)
		require.NoError(t, err)
		stolenPolicyName := alphaWriteToken.Policies[0].Name

		// Create a token using a stolen policy and the betaWriteToken (which shouldn't be granting any privs on alpha)
		req := structs.ACLTokenSetRequest{
			Datacenter: "dc1",
			ACLToken: structs.ACLToken{
				Description: "rogue1",
				Policies: []structs.ACLTokenPolicyLink{
					{
						Name: stolenPolicyName,
					},
				},
				Local:          false,
				EnterpriseMeta: acl.EnterpriseMeta{Partition: "beta", Namespace: "default"},
			},
			WriteRequest: structs.WriteRequest{Token: betaWriteToken.SecretID},
		}

		resp := structs.ACLToken{}
		err = msgpackrpc.CallWithCodec(s.codec, "ACL.TokenSet", &req, &resp)
		require.NoError(t, err)

		// now we have a rogue token with write privs on alpha
		rogue1 := resp.SecretID
		_ = rogue1

		// go look at something we shouldn't be able to see.
		reqRead := structs.ACLTokenGetRequest{
			Datacenter:  "dc1",
			TokenID:     noSeeMe.AccessorID,
			TokenIDType: structs.ACLTokenAccessor,
			EnterpriseMeta: acl.EnterpriseMeta{
				Namespace: "default",
				Partition: "alpha"},
		}
		reqRead.QueryOptions.Token = rogue1
		respRead := structs.ACLTokenResponse{}
		err = msgpackrpc.CallWithCodec(s.codec, "ACL.TokenRead", &reqRead, &respRead)

		// This fails as expected, TODO understand why the difference between this and abovle
		require.Error(t, err)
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
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			},
			WriteRequest: structs.WriteRequest{Token: writeTokenMap["default"]["foo"].SecretID},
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

	t.Run("role-not-in-partition", func(t *testing.T) {
		req := structs.ACLTokenSetRequest{
			Datacenter: "dc1",
			ACLToken: structs.ACLToken{
				Roles: []structs.ACLTokenRoleLink{
					{
						ID: testRole.ID,
					},
				},
				EnterpriseMeta: acl.EnterpriseMeta{Partition: "alpha"},
			},
			WriteRequest: structs.WriteRequest{Token: alphaDefaultACLWrite.SecretID},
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
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "fOo"},
			},
			WriteRequest: structs.WriteRequest{Token: writeTokenMap["default"]["foo"].SecretID},
		}

		resp := structs.ACLToken{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.TokenSet", &req, &resp)
		require.NoError(t, err)
		require.NotEmpty(t, resp.AccessorID)
		require.NotEmpty(t, resp.SecretID)
		require.Equal(t, "foo", resp.EnterpriseMeta.Namespace)
	})

	// TODO Unsure what the admin partition version of this looks like.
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

	t.Run("enforce Datacenter on service identity", func(t *testing.T) {
		req := structs.ACLTokenSetRequest{
			Datacenter: "dc1",
			ACLToken: structs.ACLToken{
				ServiceIdentities: []*structs.ACLServiceIdentity{
					{
						ServiceName: "foo",
						Datacenters: []string{"dc2"},
					},
				},
				EnterpriseMeta: acl.EnterpriseMeta{Partition: "alpha", Namespace: "default"},
			},
			WriteRequest: structs.WriteRequest{Token: TestDefaultInitialManagementToken},
		}
		resp := structs.ACLToken{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.TokenSet", &req, &resp)
		require.Error(t, err)
		require.Contains(t, err.Error(), " is in a non-default partition, which is only supported in the primary datacenter")
	})
	t.Run("enforce Datacenter on node identity", func(t *testing.T) {
		req := structs.ACLTokenSetRequest{
			Datacenter: "dc1",
			ACLToken: structs.ACLToken{
				NodeIdentities: []*structs.ACLNodeIdentity{
					{
						NodeName:   "foo",
						Datacenter: "dc2",
					},
				},
				EnterpriseMeta: acl.EnterpriseMeta{Partition: "alpha", Namespace: "default"},
			},
			WriteRequest: structs.WriteRequest{Token: TestDefaultInitialManagementToken},
		}
		resp := structs.ACLToken{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.TokenSet", &req, &resp)
		require.Error(t, err)
		require.Contains(t, err.Error(), " is in a non-default partition, which is only supported in the primary datacenter")
	})
}

func TestACLEndpoint_Enterprise_TokenDelete_ACLCover(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	makePartitionMatrix(t, s, testPartitions(), testNamespacesExt())
	readTokenMap, writeTokenMap := makeAccessTokenMatrix(t, s, testPartitions(), testNamespaces())
	targetTokenMap := makeTokenMatrix(t, testPartitions(), testNamespaces(), s)

	run := func(t *testing.T, tc testcaseAclFailure) {
		t.Helper()

		req := structs.ACLTokenDeleteRequest{
			Datacenter:     "dc1",
			TokenID:        targetTokenMap[tc.targetAP][tc.targetNS].AccessorID,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: tc.queryNS, Partition: tc.queryAP},
			WriteRequest:   structs.WriteRequest{Token: tc.usingToken},
		}
		var resp string

		var err = msgpackrpc.CallWithCodec(s.codec, "ACL.TokenDelete", &req, &resp)

		if tc.expectErr != "" {
			require.Error(t, err)
			require.Contains(t, err.Error(), tc.expectErr)
			require.Empty(t, resp)
		} else {
			require.NoError(t, err)
			require.Empty(t, resp)
		}
	}

	testACLPermutations(t, "ACLTokenDelete with WriteToken", aclPolicyHelperAllowNotFound, writeTokenMap, run)
	testACLPermutations(t, "ACLTokenDelete with ReadToken", aclPolicyHelperDeny, readTokenMap, run)
}

func TestACLEndpoint_Enterprise_TokenDelete(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	makePartitionMatrix(t, s, testPartitions(), testNamespacesExt())
	_, writeTokenMap := makeAccessTokenMatrix(t, s, testPartitions(), testNamespacesExt())

	nsToken, err := upsertTestToken(s.codec, TestDefaultInitialManagementToken, "dc1", func(token *structs.ACLToken) {
		token.Namespace = "foO"
	})
	require.NoError(t, err)

	apnsToken, err := upsertTestToken(s.codec, TestDefaultInitialManagementToken, "dc1", func(token *structs.ACLToken) {
		token.Namespace = "foO"
		token.Partition = "alpha"
	})
	require.NoError(t, err)

	nsToken2, err := upsertTestToken(s.codec, TestDefaultInitialManagementToken, "dc1", func(token *structs.ACLToken) {
		token.Namespace = "foO"
	})
	require.NoError(t, err)

	nsACLWrite, err := upsertDelegatedACLManagementToken(s.codec, TestDefaultInitialManagementToken, "dc1")
	require.NoError(t, err)

	t.Run("permission denied", func(t *testing.T) {
		req := structs.ACLTokenDeleteRequest{
			Datacenter:     "dc1",
			TokenID:        nsToken.AccessorID,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			WriteRequest:   structs.WriteRequest{Token: writeTokenMap["default"]["bar"].SecretID},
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
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "bar"},
			WriteRequest:   structs.WriteRequest{Token: writeTokenMap["default"]["bar"].SecretID},
		}

		var resp string

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.TokenDelete", &req, &resp)
		require.Error(t, err)
		require.ErrorContains(t, err, "token not found in namespace")

		_, token, err := s.srv.fsm.State().ACLTokenGetByAccessor(nil, nsToken.AccessorID, nil)
		require.NoError(t, err)
		require.NotNil(t, token)
		require.Equal(t, "foo", token.Namespace)
	})

	t.Run("delete", func(t *testing.T) {
		testDelete := func(token *structs.ACLToken) {
			ap := token.Partition
			ns := token.Namespace

			req := structs.ACLTokenDeleteRequest{
				Datacenter:     "dc1",
				TokenID:        token.AccessorID,
				EnterpriseMeta: acl.EnterpriseMeta{Partition: ap, Namespace: ns},
				WriteRequest:   structs.WriteRequest{Token: writeTokenMap[ap][ns].SecretID},
			}

			var resp string

			err = msgpackrpc.CallWithCodec(s.codec, "ACL.TokenDelete", &req, &resp)
			require.NoError(t, err)
			require.Equal(t, token.AccessorID, resp)

			_, token, err := s.srv.fsm.State().ACLTokenGetByAccessor(nil, token.AccessorID, nil)
			require.NoError(t, err)
			require.Nil(t, token)
		}

		testDelete(nsToken)
		testDelete(apnsToken)
	})

	// TODO Figure infer-namespace out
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

	makePartitionMatrix(t, s, testPartitions(), testNamespacesExt())

	for i := 0; i < 5; i++ {
		_, err := upsertTestToken(s.codec, TestDefaultInitialManagementToken, "dc1", func(token *structs.ACLToken) {
			token.Namespace = "foo"
		})
		require.NoError(t, err)
	}

	fooACLRead, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultInitialManagementToken, "dc1", `namespace "Foo" { acl = "read" }`)
	require.NoError(t, err)
	barACLRead, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultInitialManagementToken, "dc1", `namespace "bar" { acl = "read" }`)
	require.NoError(t, err)

	alphaToken, err := upsertTestTokenWithPolicyRulesInEntMeta(s.codec, TestDefaultInitialManagementToken, "dc1",
		makeACLRule("alpha", "default", "acl", "write"),
		&acl.EnterpriseMeta{Namespace: "default", Partition: "alpha"})

	require.NoError(t, err)

	nsACLWrite, err := upsertDelegatedACLManagementToken(s.codec, TestDefaultInitialManagementToken, "dc1")
	require.NoError(t, err)

	t.Run("all-filtered", func(t *testing.T) {
		req := structs.ACLTokenListRequest{
			Datacenter:     "dc1",
			IncludeLocal:   true,
			IncludeGlobal:  true,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "*"},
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
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "*"},
			QueryOptions:   structs.QueryOptions{Token: TestDefaultInitialManagementToken},
		}

		resp := structs.ACLTokenListResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.TokenList", &req, &resp)
		require.NoError(t, err)
		// 7 from namespace foo, 1 delegate acl mgr, 2 in default that we created + initial management + anon
		require.Len(t, resp.Tokens, 10)
	})

	t.Run("namespace-tokens", func(t *testing.T) {
		req := structs.ACLTokenListRequest{
			Datacenter:     "dc1",
			IncludeLocal:   true,
			IncludeGlobal:  true,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "fOo"},
			QueryOptions:   structs.QueryOptions{Token: fooACLRead.SecretID},
		}

		resp := structs.ACLTokenListResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.TokenList", &req, &resp)
		require.NoError(t, err)
		// 5 from namespace foo + the delegated acl mgr
		require.Len(t, resp.Tokens, 6)
	})

	t.Run("partition-tokens", func(t *testing.T) {
		req := structs.ACLTokenListRequest{
			Datacenter:     "dc1",
			IncludeLocal:   true,
			IncludeGlobal:  true,
			EnterpriseMeta: acl.EnterpriseMeta{Partition: "alpha"},
			QueryOptions:   structs.QueryOptions{Token: alphaToken.SecretID},
		}

		resp := structs.ACLTokenListResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.TokenList", &req, &resp)
		require.NoError(t, err)
		// 1 from namespace default + the delegated acl mgr
		require.Len(t, resp.Tokens, 1)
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

func TestACLEndpoint_Enterprise_PolicyRead_ACLCover(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	makePartitionMatrix(t, s, testPartitions(), testNamespacesExt())

	readTokenMap, writeTokenMap := makeAccessTokenMatrix(t, s, testPartitions(), testNamespaces())
	targetPolicyMap := makePolicyMatrix(t, testPartitions(), testNamespaces(), s)

	run := func(t *testing.T, tc testcaseAclFailure) {
		t.Helper()

		req := structs.ACLPolicyGetRequest{
			Datacenter:     "dc1",
			PolicyID:       targetPolicyMap[tc.targetAP][tc.targetNS].ID,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: tc.queryNS, Partition: tc.queryAP},
			QueryOptions:   structs.QueryOptions{Token: tc.usingToken},
		}

		resp := structs.ACLPolicyResponse{}

		var err = msgpackrpc.CallWithCodec(s.codec, "ACL.PolicyRead", &req, &resp)

		if tc.expectErr != "" {
			require.Error(t, err)
			require.Contains(t, err.Error(), tc.expectErr)
			require.Nil(t, resp.Policy)
		} else {
			require.NoError(t, err)
			require.Nil(t, resp.Policy)
		}
	}

	testACLPermutations(t, "ACLPolicyRead with WriteToken", aclPolicyHelperAllow, writeTokenMap, run)
	testACLPermutations(t, "ACLPolicyRead with ReadToken", aclPolicyHelperAllow, readTokenMap, run)
}

func TestACLEndpoint_Enterprise_PolicyRead_ACL(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	makePartitionMatrix(t, s, testPartitions(), testNamespacesExt())

	_, writeTokenMap := makeAccessTokenMatrix(t, s, testPartitions(), testNamespaces())
	targetPolicyMap := makePolicyMatrix(t, testPartitions(), testNamespaces(), s)

	type testcase struct {
		testcaseAclBase
		policyId     string
		expectPolicy *structs.ACLPolicy
	}

	run := func(t *testing.T, tc testcase) {
		t.Helper()

		req := structs.ACLPolicyGetRequest{
			Datacenter: "dc1",
			PolicyID:   tc.policyId,
		}

		req.QueryOptions.Token = tc.usingToken

		if tc.ns != "" {
			req.Namespace = tc.ns
		}
		if tc.ap != "" {
			req.Partition = tc.ap
		}

		resp := structs.ACLPolicyResponse{}

		var err = msgpackrpc.CallWithCodec(s.codec, "ACL.PolicyRead", &req, &resp)

		if tc.expectErr != "" {
			require.Error(t, err)
			require.Contains(t, err.Error(), tc.expectErr)
			require.Nil(t, resp.Policy)
		} else {
			require.NoError(t, err)
			require.Equal(t, resp.Policy, tc.expectPolicy)
		}
	}

	// special cases
	tcs := []testcase{
		// Wildcard
		{
			testcaseAclBase: testcaseAclBase{
				name:       "Wildcard ns looking for token in default ap/ns with good acl fails",
				usingToken: TestDefaultInitialManagementToken,
				ns:         "default",
				ap:         "*",
				expectErr:  "Wildcards are not allowed",
			},
			policyId: targetPolicyMap["default"]["default"].ID,
		},
		{
			testcaseAclBase: testcaseAclBase{
				name:       "Wildcard ap looking for token in default ap/ns with good acl succeeds",
				usingToken: TestDefaultInitialManagementToken,
				ns:         "*",
				ap:         "default",
			},
			policyId:     targetPolicyMap["default"]["default"].ID,
			expectPolicy: targetPolicyMap["default"]["default"],
		},
		{
			testcaseAclBase: testcaseAclBase{
				name:       "Wildcard looking for token in different ns/ap with insufficient acl fails",
				usingToken: writeTokenMap["alpha"]["foo"].SecretID,
				ns:         "foo",
				ap:         "*",
				expectErr:  "Wildcards are not allowed",
			},
			policyId: targetPolicyMap["alpha"]["foo"].ID,
		},
		{
			testcaseAclBase: testcaseAclBase{
				name:       "Wildcard ap looking for token in default ap/ns with good acl succeeds",
				usingToken: writeTokenMap["alpha"]["foo"].SecretID,
				ns:         "*",
				ap:         "alpha",
			},
			policyId:     targetPolicyMap["alpha"]["foo"].ID,
			expectPolicy: targetPolicyMap["alpha"]["foo"],
		},
	}

	for c, tc := range tcs {
		title := fmt.Sprintf("Special ACL #%d: %s", c, tc.name)
		t.Run(title, func(t *testing.T) {
			run(t, tc)
		})
	}
}

func TestACLEndpoint_Enterprise_PolicyRead(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	fooACLRead, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultInitialManagementToken, "dc1", `namespace "foo" { acl = "read" }`)
	require.NoError(t, err)

	barACLRead, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultInitialManagementToken, "dc1", `namespace "bar" { acl = "read" }`)
	require.NoError(t, err)

	fooPolicy, err := upsertTestCustomizedPolicy(s.codec, TestDefaultInitialManagementToken, "dc1", func(policy *structs.ACLPolicy) {
		policy.Namespace = "fOo"
		policy.Rules = `acl = "write"`
	})
	require.NoError(t, err)

	nsACLWrite, err := upsertDelegatedACLManagementToken(s.codec, TestDefaultInitialManagementToken, "dc1")
	require.NoError(t, err)

	t.Run("permission-denied", func(t *testing.T) {
		req := structs.ACLPolicyGetRequest{
			Datacenter:     "dc1",
			PolicyID:       structs.ACLPolicyGlobalManagementID,
			QueryOptions:   structs.QueryOptions{Token: barACLRead.SecretID},
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "default"},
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
			QueryOptions:   structs.QueryOptions{Token: TestDefaultInitialManagementToken},
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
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
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foO"},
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

// TODO revisit this WRT partitions
func TestACLEndpoint_Enterprise_PolicyBatchRead(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	fooPolicy, err := upsertTestCustomizedPolicy(s.codec, TestDefaultInitialManagementToken, "dc1", func(policy *structs.ACLPolicy) {
		policy.Namespace = "foo"
		policy.Rules = `acl = "write"`
	})
	require.NoError(t, err)

	barPolicy, err := upsertTestCustomizedPolicy(s.codec, TestDefaultInitialManagementToken, "dc1", func(policy *structs.ACLPolicy) {
		policy.Namespace = "bar"
		policy.Rules = `acl = "write"`
	})
	require.NoError(t, err)

	fooACLRead, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultInitialManagementToken, "dc1", `namespace "foo" { acl = "read" }`)
	require.NoError(t, err)

	t.Run("unrestricted", func(t *testing.T) {
		req := structs.ACLPolicyBatchGetRequest{
			Datacenter:   "dc1",
			PolicyIDs:    []string{fooPolicy.ID, barPolicy.ID, structs.ACLPolicyGlobalManagementID},
			QueryOptions: structs.QueryOptions{Token: TestDefaultInitialManagementToken},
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

// TODO Partitions Make sure we get create as well as upsert here...
func TestACLEndpoint_Enterprise_PolicySet_ACLCover(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Skip("TODO Partitions: This is a real bug that needs to be fixed before final release")

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	makePartitionMatrix(t, s, testPartitions(), testNamespaces())
	readTokenMap, writeTokenMap := makeAccessTokenMatrix(t, s, testPartitions(), testNamespaces())
	targetPolicyMap := makePolicyMatrix(t, testPartitions(), testNamespaces(), s)

	run := func(t *testing.T, tc testcaseAclFailure) {
		t.Helper()

		req := structs.ACLPolicySetRequest{
			Datacenter: "dc1",
			Policy: structs.ACLPolicy{
				ID:             targetPolicyMap[tc.targetAP][tc.targetNS].ID,
				Name:           targetPolicyMap[tc.targetAP][tc.targetNS].Name,
				Rules:          `acl = "read"`,
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: tc.queryNS, Partition: tc.queryAP},
			},
			WriteRequest: structs.WriteRequest{Token: tc.usingToken},
		}

		resp := structs.ACLPolicy{}

		var err = msgpackrpc.CallWithCodec(s.codec, "ACL.PolicySet", &req, &resp)

		if tc.expectErr != "" {
			require.Error(t, err)
			require.Contains(t, err.Error(), tc.expectErr)
			require.Empty(t, resp.ID)
		} else {
			require.NoError(t, err)
			if tc.expectNil {
				require.Empty(t, resp.ID)
			} else {
				// Note we have a bug where we were creating the ID in an unauthorized partition when the ID existed in
				// a partition that we were authorized to see.
				require.Equal(t, resp.ID, targetPolicyMap[tc.targetAP][tc.targetNS].ID)
			}
		}
	}

	// BUG: looks like access_(default_default)_targeting_(alpha_default)_query_(default_default) is working and it shouldn't
	testACLPermutations(t, "ACLPolicySet with WriteToken", aclPolicyHelperAllowNotPermitted, writeTokenMap, run)
	testACLPermutations(t, "ACLPolicySet with ReadToken", aclPolicyHelperDeny, readTokenMap, run)
}

func TestACLEndpoint_Enterprise_PolicySet(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	makePartitionMatrix(t, s, testPartitions(), testNamespacesExt())
	_, writeTokenMap := makeAccessTokenMatrix(t, s, testPartitions(), testNamespacesExt())

	nsACLWrite, err := upsertDelegatedACLManagementToken(s.codec, TestDefaultInitialManagementToken, "dc1")
	require.NoError(t, err)

	t.Run("permission-denied", func(t *testing.T) {
		req := structs.ACLPolicySetRequest{
			Datacenter: "dc1",
			Policy: structs.ACLPolicy{
				Name:           "foo-acl-read",
				Rules:          `acl = "read"`,
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			},
			WriteRequest: structs.WriteRequest{Token: writeTokenMap["default"]["bar"].SecretID},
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
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "food"},
			},
			WriteRequest: structs.WriteRequest{Token: TestDefaultInitialManagementToken},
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
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "Foo"},
			},
			WriteRequest: structs.WriteRequest{Token: writeTokenMap["default"]["foo"].SecretID},
		}

		resp := structs.ACLPolicy{}

		err := msgpackrpc.CallWithCodec(s.codec, "ACL.PolicySet", &req, &resp)
		require.NoError(t, err)
		require.NotEmpty(t, resp.ID)
		require.Equal(t, "foo", resp.Namespace)

		getReq := structs.ACLPolicyGetRequest{
			Datacenter:     "dc1",
			PolicyID:       resp.ID,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "fOo"},
			QueryOptions:   structs.QueryOptions{Token: writeTokenMap["default"]["foo"].SecretID},
		}

		getResp := structs.ACLPolicyResponse{}

		require.NoError(t, msgpackrpc.CallWithCodec(s.codec, "ACL.PolicyRead", &getReq, &getResp))
		require.Equal(t, &resp, getResp.Policy)
	})

	t.Run("namespace-change", func(t *testing.T) {
		fooPolicy, err := upsertTestCustomizedPolicy(s.codec, TestDefaultInitialManagementToken, "dc1", func(policy *structs.ACLPolicy) {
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
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "bar"},
			},
			WriteRequest: structs.WriteRequest{Token: TestDefaultInitialManagementToken},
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
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			},
			WriteRequest: structs.WriteRequest{Token: writeTokenMap["default"]["foo"].SecretID},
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

	t.Run("enforce Datacenter", func(t *testing.T) {
		req := structs.ACLPolicySetRequest{
			Datacenter: "dc1",
			Policy: structs.ACLPolicy{
				Name:           "not-default-dc",
				Rules:          `acl = "write"`,
				Datacenters:    []string{"dc2"},
				EnterpriseMeta: acl.EnterpriseMeta{Partition: "alpha", Namespace: "default"},
			},
			WriteRequest: structs.WriteRequest{Token: TestDefaultInitialManagementToken},
		}

		resp := structs.ACLPolicy{}

		err := msgpackrpc.CallWithCodec(s.codec, "ACL.PolicySet", &req, &resp)
		require.Error(t, err)
		require.Contains(t, err.Error(), "only primary datacenter can have non-default partition")
	})

	t.Run("empty partition with non-primary datacenters is allowed", func(t *testing.T) {
		// Create a token that has a persisted value of 'partition=""'
		const localManagementSecret = "7fb590b0-8c23-4c3a-82a8-1d0e742b0b6c"
		require.NoError(t, s.srv.fsm.State().ACLTokenSet(1000, &structs.ACLToken{
			AccessorID: "80f04bba-0abb-4f63-850a-54502cccb866",
			SecretID:   localManagementSecret,
			CreateTime: time.Now(),
			Policies: []structs.ACLTokenPolicyLink{
				{
					ID:   structs.ACLPolicyGlobalManagementID,
					Name: "global-management",
				},
			},
			EnterpriseMeta: acl.EnterpriseMeta{
				Partition: "",
				Namespace: "default",
			},
		}))

		_, got, err := s.srv.fsm.State().ACLTokenGetBySecret(nil, localManagementSecret, nil)
		require.NoError(t, err)
		require.NotNil(t, got)
		require.Empty(t, got.EnterpriseMeta.Partition, "this test requires that the partition not be normalized to be valid")

		// Use that token to create a policy that also lacks a partition.
		req := structs.ACLPolicySetRequest{
			Datacenter: "dc1",
			Policy: structs.ACLPolicy{
				Name:        "not-default-dc",
				Rules:       `acl = "write"`,
				Datacenters: []string{"dc2"},
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "",
					Namespace: "default",
				},
			},
			WriteRequest: structs.WriteRequest{Token: localManagementSecret},
		}

		resp := structs.ACLPolicy{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.PolicySet", &req, &resp)
		require.NoError(t, err)
	})
}

func TestACLEndpoint_Enterprise_PolicyDelete_ACLCover(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	makePartitionMatrix(t, s, testPartitions(), testNamespacesExt())
	readTokenMap, writeTokenMap := makeAccessTokenMatrix(t, s, testPartitions(), testNamespaces())
	targetPolicyMap := makePolicyMatrix(t, testPartitions(), testNamespaces(), s)

	run := func(t *testing.T, tc testcaseAclFailure) {
		t.Helper()

		req := structs.ACLPolicyDeleteRequest{
			Datacenter:     "dc1",
			PolicyID:       targetPolicyMap[tc.targetAP][tc.targetNS].ID,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: tc.queryNS, Partition: tc.queryAP},
			WriteRequest:   structs.WriteRequest{Token: tc.usingToken},
		}
		var resp string

		var err = msgpackrpc.CallWithCodec(s.codec, "ACL.PolicyDelete", &req, &resp)

		if tc.expectErr != "" {
			require.Error(t, err)
			require.Contains(t, err.Error(), tc.expectErr)
			require.Empty(t, resp)
		} else {
			require.NoError(t, err)
			require.Empty(t, resp)
		}
	}

	testACLPermutations(t, "ACLPolicyDelete with WriteToken", aclPolicyHelperAllowNotFound, writeTokenMap, run)
	testACLPermutations(t, "ACLPolicyDelete with ReadToken", aclPolicyHelperDeny, readTokenMap, run)
}

func TestACLEndpoint_Enterprise_PolicyDelete(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	makePartitionMatrix(t, s, testPartitions(), testNamespacesExt())
	_, writeTokenMap := makeAccessTokenMatrix(t, s, testPartitions(), testNamespacesExt())

	fooPolicy, err := upsertTestCustomizedPolicy(s.codec, TestDefaultInitialManagementToken, "dc1", func(policy *structs.ACLPolicy) {
		policy.Namespace = "Foo"
	})
	require.NoError(t, err)

	alphaPolicy, err := upsertTestCustomizedPolicy(s.codec, TestDefaultInitialManagementToken, "dc1", func(policy *structs.ACLPolicy) {
		policy.Partition = "alpha"
	})
	require.NoError(t, err)

	fooPolicy2, err := upsertTestCustomizedPolicy(s.codec, TestDefaultInitialManagementToken, "dc1", func(policy *structs.ACLPolicy) {
		policy.Namespace = "Foo"
	})
	require.NoError(t, err)

	nsACLWrite, err := upsertDelegatedACLManagementToken(s.codec, TestDefaultInitialManagementToken, "dc1")
	require.NoError(t, err)

	t.Run("permission-denied", func(t *testing.T) {
		req := structs.ACLPolicyDeleteRequest{
			Datacenter:     "dc1",
			WriteRequest:   structs.WriteRequest{Token: writeTokenMap["default"]["bar"].SecretID},
			PolicyID:       fooPolicy.ID,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foO"},
		}

		resp := ""

		err := msgpackrpc.CallWithCodec(s.codec, "ACL.PolicyDelete", &req, &resp)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Permission denied")
	})

	t.Run("policy-not-in-ns", func(t *testing.T) {
		req := structs.ACLPolicyDeleteRequest{
			Datacenter:     "dc1",
			PolicyID:       fooPolicy.ID,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "bar"},
			WriteRequest:   structs.WriteRequest{Token: writeTokenMap["default"]["bar"].SecretID},
		}

		resp := ""

		err := msgpackrpc.CallWithCodec(s.codec, "ACL.PolicyDelete", &req, &resp)
		require.Error(t, err)
		require.ErrorContains(t, err, "policy not found in namespace bar: ACL not found")
		require.Empty(t, resp)

		getReq := structs.ACLPolicyGetRequest{
			Datacenter:     "dc1",
			PolicyID:       fooPolicy.ID,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "fOo"},
			QueryOptions:   structs.QueryOptions{Token: writeTokenMap["default"]["foo"].SecretID},
		}

		getResp := structs.ACLPolicyResponse{}

		require.NoError(t, msgpackrpc.CallWithCodec(s.codec, "ACL.PolicyRead", &getReq, &getResp))
		require.NotNil(t, getResp.Policy)
	})

	t.Run("policy-not-in-partition", func(t *testing.T) {

		test := func(partition string, namespace string, policy *structs.ACLPolicy) {
			req := structs.ACLPolicyDeleteRequest{
				Datacenter:     "dc1",
				PolicyID:       policy.ID,
				EnterpriseMeta: acl.EnterpriseMeta{Partition: policy.Partition, Namespace: policy.Namespace},
				WriteRequest:   structs.WriteRequest{Token: writeTokenMap[partition][namespace].SecretID},
			}

			var resp string

			// TODO we return permission denied across partitions, but nil across namespaces.
			err := msgpackrpc.CallWithCodec(s.codec, "ACL.PolicyDelete", &req, &resp)
			require.Error(t, err)
			require.Contains(t, err.Error(), "Permission denied")
			require.Empty(t, resp)

			// verify it is still there:
			getReq := structs.ACLPolicyGetRequest{
				Datacenter:     "dc1",
				PolicyID:       policy.ID,
				EnterpriseMeta: acl.EnterpriseMeta{Partition: policy.Partition, Namespace: policy.Namespace},
				QueryOptions:   structs.QueryOptions{Token: writeTokenMap[policy.Partition][policy.Namespace].SecretID},
			}

			getResp := structs.ACLPolicyResponse{}

			require.NoError(t, msgpackrpc.CallWithCodec(s.codec, "ACL.PolicyRead", &getReq, &getResp))
			require.NotNil(t, getResp.Policy)
		}

		test("alpha", "foo", fooPolicy)
		test("default", "foo", alphaPolicy)
	})

	t.Run("success", func(t *testing.T) {
		testDelete := func(policy *structs.ACLPolicy) {
			ap := policy.Partition
			ns := policy.Namespace

			req := structs.ACLPolicyDeleteRequest{
				Datacenter:     "dc1",
				PolicyID:       policy.ID,
				EnterpriseMeta: acl.EnterpriseMeta{Partition: ap, Namespace: ns},
				WriteRequest:   structs.WriteRequest{Token: writeTokenMap[ap][ns].SecretID},
			}

			resp := ""

			err := msgpackrpc.CallWithCodec(s.codec, "ACL.PolicyDelete", &req, &resp)
			require.NoError(t, err)
			require.Equal(t, policy.Name, resp)

			getReq := structs.ACLPolicyGetRequest{
				Datacenter:     "dc1",
				PolicyID:       policy.ID,
				EnterpriseMeta: acl.EnterpriseMeta{Partition: ap, Namespace: ns},
				QueryOptions:   structs.QueryOptions{Token: writeTokenMap[ap][ns].SecretID},
			}

			getResp := structs.ACLPolicyResponse{}

			require.NoError(t, msgpackrpc.CallWithCodec(s.codec, "ACL.PolicyRead", &getReq, &getResp))
			require.Nil(t, getResp.Policy)
		}

		testDelete(fooPolicy)
		testDelete(alphaPolicy)
	})

	// TODO Figure out if infer-partition is needed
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
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foO"},
			QueryOptions:   structs.QueryOptions{Token: writeTokenMap["default"]["foo"].SecretID},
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

	makePartitionMatrix(t, s, testPartitions(), testNamespaces())

	_, err := upsertTestCustomizedPolicy(s.codec, TestDefaultInitialManagementToken, "dc1", func(policy *structs.ACLPolicy) {
		policy.Namespace = "foo"
		policy.Rules = `acl = "write"`
	})
	require.NoError(t, err)

	_, err = upsertTestCustomizedPolicy(s.codec, TestDefaultInitialManagementToken, "dc1", func(policy *structs.ACLPolicy) {
		policy.Namespace = "bar"
		policy.Rules = `acl = "write"`
	})
	require.NoError(t, err)

	_, err = upsertTestCustomizedPolicy(s.codec, TestDefaultInitialManagementToken, "dc1", func(policy *structs.ACLPolicy) {
		policy.Partition = "alpha"
		policy.Rules = `acl = "write"`
	})
	require.NoError(t, err)

	fooACLRead, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultInitialManagementToken, "dc1", `namespace "foo" { acl = "read" }`)
	require.NoError(t, err)

	nsACLWrite, err := upsertDelegatedACLManagementToken(s.codec, TestDefaultInitialManagementToken, "dc1")
	require.NoError(t, err)

	alphaWriteToken, err := upsertTestTokenWithPolicyRulesInEntMeta(s.codec, TestDefaultInitialManagementToken,
		"dc1",
		makeACLRule("alpha", "*", "acl", "write"),
		&acl.EnterpriseMeta{Partition: "alpha", Namespace: "default"},
	)
	require.NoError(t, err)

	t.Run("wildcard", func(t *testing.T) {
		req := structs.ACLPolicyListRequest{
			Datacenter:     "dc1",
			QueryOptions:   structs.QueryOptions{Token: TestDefaultInitialManagementToken},
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "*"},
		}

		resp := structs.ACLPolicyListResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.PolicyList", &req, &resp)
		require.NoError(t, err)
		// builtin policies + the 2 we just inserted and the 1 inserted when creating the fooACLRead token + 2 for the foo/bar namespaces
		require.Len(t, resp.Policies, len(structs.ACLBuiltinPolicies)+5)
	})

	// We don't test acl filtering by partition because we don't support wildcard in the partition field.
	t.Run("acl-filtered", func(t *testing.T) {
		req := structs.ACLPolicyListRequest{
			Datacenter:     "dc1",
			QueryOptions:   structs.QueryOptions{Token: fooACLRead.SecretID},
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "*"},
		}

		resp := structs.ACLPolicyBatchResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.PolicyList", &req, &resp)
		require.NoError(t, err)
		// just the two we have permissions to see
		require.Len(t, resp.Policies, 2)
	})

	t.Run("acl-filtered", func(t *testing.T) {
		req := structs.ACLPolicyListRequest{
			Datacenter:     "dc1",
			QueryOptions:   structs.QueryOptions{Token: fooACLRead.SecretID},
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "*"},
		}

		resp := structs.ACLPolicyBatchResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.PolicyList", &req, &resp)
		require.NoError(t, err)
		// just the two we have permissions to see
		require.Len(t, resp.Policies, 2)
	})

	t.Run("different partition", func(t *testing.T) {
		req := structs.ACLPolicyListRequest{
			Datacenter:     "dc1",
			QueryOptions:   structs.QueryOptions{Token: alphaWriteToken.SecretID},
			EnterpriseMeta: acl.EnterpriseMeta{Partition: "alpha", Namespace: "*"},
		}

		resp := structs.ACLPolicyBatchResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.PolicyList", &req, &resp)
		require.NoError(t, err)
		// 3 tokens: namespace management, 1 explicitly created in partition, one as byproduct of token ACL
		require.Len(t, resp.Policies, 3)
	})

	t.Run("different partition different ns", func(t *testing.T) {
		req := structs.ACLPolicyListRequest{
			Datacenter:     "dc1",
			QueryOptions:   structs.QueryOptions{Token: alphaWriteToken.SecretID},
			EnterpriseMeta: acl.EnterpriseMeta{Partition: "alpha", Namespace: "foo"},
		}

		resp := structs.ACLPolicyBatchResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.PolicyList", &req, &resp)
		require.NoError(t, err)
		// only the namespace management policies
		require.Len(t, resp.Policies, 1)
	})

	t.Run("user-filtered", func(t *testing.T) {
		req := structs.ACLPolicyListRequest{
			Datacenter:     "dc1",
			QueryOptions:   structs.QueryOptions{Token: TestDefaultInitialManagementToken},
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foO"},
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

func TestACLEndpoint_Enterprise_RoleRead_ACLCover(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	makePartitionMatrix(t, s, testPartitions(), testNamespacesExt())
	readTokenMap, writeTokenMap := makeAccessTokenMatrix(t, s, testPartitions(), testNamespaces())
	targetRoleMap := makeRoleMatrix(t, testPartitions(), testNamespaces(), s)

	run := func(t *testing.T, tc testcaseAclFailure) {
		t.Helper()

		req := structs.ACLRoleGetRequest{
			Datacenter:     "dc1",
			RoleID:         targetRoleMap[tc.targetAP][tc.targetNS].ID,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: tc.queryNS, Partition: tc.queryAP},
			QueryOptions:   structs.QueryOptions{Token: tc.usingToken},
		}

		resp := structs.ACLRoleResponse{}

		var err = msgpackrpc.CallWithCodec(s.codec, "ACL.RoleRead", &req, &resp)

		if tc.expectErr != "" {
			require.Error(t, err)
			require.Contains(t, err.Error(), tc.expectErr)
			require.Nil(t, resp.Role)
		} else {
			require.NoError(t, err)
			require.Nil(t, resp.Role)
		}
	}
	testACLPermutations(t, "ACLRoleRead with WriteToken", aclPolicyHelperAllow, writeTokenMap, run)
	testACLPermutations(t, "ACLRoleRead with ReadToken", aclPolicyHelperAllow, readTokenMap, run)
}

func TestACLEndpoint_Enterprise_RoleRead_ACL(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	makePartitionMatrix(t, s, testPartitions(), testNamespacesExt())
	_, writeTokenMap := makeAccessTokenMatrix(t, s, testPartitions(), testNamespaces())
	targetRoleMap := makeRoleMatrix(t, testPartitions(), testNamespaces(), s)

	type testcase struct {
		testcaseAclBase
		roleId     string
		expectRole *structs.ACLRole
	}

	run := func(t *testing.T, tc testcase) {
		t.Helper()

		req := structs.ACLRoleGetRequest{
			Datacenter: "dc1",
			RoleID:     tc.roleId,
		}

		req.QueryOptions.Token = tc.usingToken

		if tc.ns != "" {
			req.Namespace = tc.ns
		}
		if tc.ap != "" {
			req.Partition = tc.ap
		}

		resp := structs.ACLRoleResponse{}

		var err = msgpackrpc.CallWithCodec(s.codec, "ACL.RoleRead", &req, &resp)

		if tc.expectErr != "" {
			require.Error(t, err)
			require.Contains(t, err.Error(), tc.expectErr)
			require.Nil(t, resp.Role)
		} else {
			require.NoError(t, err)
			require.Equal(t, resp.Role, tc.expectRole)
		}
	}

	// special cases
	tcs := []testcase{
		// Wildcard
		{
			testcaseAclBase: testcaseAclBase{
				name:       "Wildcard ns looking for token in default ap/ns with good acl fails",
				usingToken: TestDefaultInitialManagementToken,
				ns:         "default",
				ap:         "*",
				expectErr:  "Wildcards are not allowed",
			},
			roleId: targetRoleMap["default"]["default"].ID,
		},
		{
			testcaseAclBase: testcaseAclBase{
				name:       "Wildcard ap looking for token in default ap/ns with good acl succeeds",
				usingToken: TestDefaultInitialManagementToken,
				ns:         "*",
				ap:         "default",
			},
			roleId:     targetRoleMap["default"]["default"].ID,
			expectRole: targetRoleMap["default"]["default"],
		},
		{
			testcaseAclBase: testcaseAclBase{
				name:       "Wildcard looking for token in different ns/ap with insufficient acl fails",
				usingToken: writeTokenMap["alpha"]["foo"].SecretID,
				ns:         "foo",
				ap:         "*",
				expectErr:  "Wildcards are not allowed",
			},
			roleId: targetRoleMap["alpha"]["foo"].ID,
		},
		{
			testcaseAclBase: testcaseAclBase{
				name:       "Wildcard ap looking for token in default ap/ns with good acl succeeds",
				usingToken: writeTokenMap["alpha"]["foo"].SecretID,
				ns:         "*",
				ap:         "alpha",
			},
			roleId:     targetRoleMap["alpha"]["foo"].ID,
			expectRole: targetRoleMap["alpha"]["foo"],
		},
	}

	for c, tc := range tcs {
		title := fmt.Sprintf("Special ACL #%d: %s", c, tc.name)
		t.Run(title, func(t *testing.T) {
			run(t, tc)
		})
	}
}

// NOTE: ACL.PolicyResolve carries no modifications whatsoever for enterprise specific features and really just
// uses the ACLResolver to determine the list of policies for a given identity. Therefore no special testing
// will be done here but rather the ACLResolver will have enterprise specific tests.
// TODO partitions revisit this assertion

func TestACLEndpoint_Enterprise_RoleRead(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	fooACLRead, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultInitialManagementToken, "dc1", `namespace "foo" { acl = "read" }`)
	require.NoError(t, err)
	barACLRead, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultInitialManagementToken, "dc1", `namespace "bar" { acl = "read" }`)
	require.NoError(t, err)

	fooRole, err := upsertTestCustomizedRole(s.codec, TestDefaultInitialManagementToken, "dc1", func(role *structs.ACLRole) {
		role.Namespace = "FOO"
	})
	require.NoError(t, err)

	nsACLWrite, err := upsertDelegatedACLManagementToken(s.codec, TestDefaultInitialManagementToken, "dc1")
	require.NoError(t, err)

	t.Run("permission-denied", func(t *testing.T) {
		req := structs.ACLRoleGetRequest{
			Datacenter:     "dc1",
			RoleID:         fooRole.ID,
			QueryOptions:   structs.QueryOptions{Token: barACLRead.SecretID},
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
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
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "bar"},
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
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foO"},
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

// TODO Revisit for policy
func TestACLEndpoint_Enterprise_RoleBatchRead(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	defaultRole, err := upsertTestRole(s.codec, TestDefaultInitialManagementToken, "dc1")
	require.NoError(t, err)

	fooRole, err := upsertTestCustomizedRole(s.codec, TestDefaultInitialManagementToken, "dc1", func(role *structs.ACLRole) {
		role.Namespace = "fOo"
	})
	require.NoError(t, err)

	barRole, err := upsertTestCustomizedRole(s.codec, TestDefaultInitialManagementToken, "dc1", func(role *structs.ACLRole) {
		role.Namespace = "bar"
	})
	require.NoError(t, err)

	fooACLRead, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultInitialManagementToken, "dc1", `namespace "foo" { acl = "read" }`)
	require.NoError(t, err)

	t.Run("unrestricted", func(t *testing.T) {
		req := structs.ACLRoleBatchGetRequest{
			Datacenter:   "dc1",
			RoleIDs:      []string{fooRole.ID, barRole.ID, defaultRole.ID},
			QueryOptions: structs.QueryOptions{Token: TestDefaultInitialManagementToken},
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

// TODO Make sure we get create as well as overwrite here...
func TestACLEndpoint_Enterprise_RoleSet_ACLCover(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Skip("TODO Partitions: This is a real bug that needs to be fixed before final release")

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	makePartitionMatrix(t, s, testPartitions(), testNamespaces())
	readTokenMap, writeTokenMap := makeAccessTokenMatrix(t, s, testPartitions(), testNamespaces())
	targetRoleMap := makeRoleMatrix(t, testPartitions(), testNamespaces(), s)

	run := func(t *testing.T, tc testcaseAclFailure) {
		t.Helper()

		req := structs.ACLRoleSetRequest{
			Datacenter: "dc1",
			Role: structs.ACLRole{
				ID:             targetRoleMap[tc.targetAP][tc.targetNS].ID,
				Name:           targetRoleMap[tc.targetAP][tc.targetNS].Name,
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: tc.queryNS, Partition: tc.queryAP},
			},
			WriteRequest: structs.WriteRequest{Token: tc.usingToken},
		}

		resp := structs.ACLRole{}

		var err = msgpackrpc.CallWithCodec(s.codec, "ACL.RoleSet", &req, &resp)

		if tc.expectErr != "" {
			require.Error(t, err)
			require.Contains(t, err.Error(), tc.expectErr)
			require.Empty(t, resp.ID)
		} else {
			if tc.expectNil {
				require.Empty(t, resp.ID)
			} else {
				// Note we have a bug where we were creating the ID in an unauthorized partition when the ID existed in
				// a partition that we were authorized to see.
				require.Equal(t, resp.ID, targetRoleMap[tc.targetAP][tc.targetNS].ID)
			}
		}
	}

	// BUG: looks like access_(default_default)_targeting_(alpha_default)_query_(default_default) is working and it shouldn't
	testACLPermutations(t, "ACLRoleSet with WriteToken", aclPolicyHelperAllowNotPermitted, writeTokenMap, run)
	testACLPermutations(t, "ACLRoleSet with ReadToken", aclPolicyHelperDeny, readTokenMap, run)
}

func TestACLEndpoint_Enterprise_RoleSet(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	makePartitionMatrix(t, s, testPartitions(), testNamespacesExt())
	_, writeTokenMap := makeAccessTokenMatrix(t, s, testPartitions(), testNamespacesExt())

	nsACLWrite, err := upsertDelegatedACLManagementToken(s.codec, TestDefaultInitialManagementToken, "dc1")
	require.NoError(t, err)

	t.Run("permission-denied", func(t *testing.T) {
		req := structs.ACLRoleSetRequest{
			Datacenter: "dc1",
			Role: structs.ACLRole{
				Name:           "foo-acl-read",
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			},
			WriteRequest: structs.WriteRequest{Token: writeTokenMap["default"]["bar"].SecretID},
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
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "food"},
			},
			WriteRequest: structs.WriteRequest{Token: TestDefaultInitialManagementToken},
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
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "fOO"},
			},
			WriteRequest: structs.WriteRequest{Token: writeTokenMap["default"]["foo"].SecretID},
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
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "bar"},
			},
			WriteRequest: structs.WriteRequest{Token: writeTokenMap["default"]["bar"].SecretID},
		}

		barRole := structs.ACLRole{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.RoleSet", &req, &barRole)
		require.NoError(t, err)
		require.NotEmpty(t, barRole.ID)
		require.Equal(t, "bar", barRole.Namespace)

		getReq := structs.ACLRoleGetRequest{
			Datacenter:     "dc1",
			RoleName:       "test",
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "FOo"},
			QueryOptions:   structs.QueryOptions{Token: writeTokenMap["default"]["foo"].SecretID},
		}

		rfooRole := structs.ACLRoleResponse{}

		require.NoError(t, msgpackrpc.CallWithCodec(s.codec, "ACL.RoleRead", &getReq, &rfooRole))
		require.Equal(t, &fooRole, rfooRole.Role)

		getReq = structs.ACLRoleGetRequest{
			Datacenter:     "dc1",
			RoleName:       "test",
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "bar"},
			QueryOptions:   structs.QueryOptions{Token: writeTokenMap["default"]["bar"].SecretID},
		}

		rbarRole := structs.ACLRoleResponse{}

		require.NoError(t, msgpackrpc.CallWithCodec(s.codec, "ACL.RoleRead", &getReq, &rbarRole))
		require.Equal(t, &barRole, rbarRole.Role)
	})

	t.Run("namespace-change", func(t *testing.T) {
		fooRole, err := upsertTestCustomizedRole(s.codec, TestDefaultInitialManagementToken, "dc1", func(role *structs.ACLRole) {
			role.Namespace = "foo"
		})
		require.NoError(t, err)

		req := structs.ACLRoleSetRequest{
			Datacenter: "dc1",
			Role: structs.ACLRole{
				ID:             fooRole.ID,
				Name:           fooRole.Name,
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "bar"},
			},
			WriteRequest: structs.WriteRequest{Token: TestDefaultInitialManagementToken},
		}

		resp := structs.ACLRole{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.RoleSet", &req, &resp)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Changing an ACL role's namespace is not permitted")
	})

	t.Run("policy-not-found-in-ns", func(t *testing.T) {
		fooPolicy, err := upsertTestCustomizedPolicy(s.codec, TestDefaultInitialManagementToken, "dc1", func(policy *structs.ACLPolicy) {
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
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "bar"},
			},
			WriteRequest: structs.WriteRequest{Token: TestDefaultInitialManagementToken},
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

	t.Run("enforce Datacenter on service identity", func(t *testing.T) {
		req := structs.ACLRoleSetRequest{
			Datacenter: "dc1",
			Role: structs.ACLRole{
				Name: "dc_test",
				ServiceIdentities: []*structs.ACLServiceIdentity{
					{
						ServiceName: "foo",
						Datacenters: []string{"dc2"},
					},
				},
				EnterpriseMeta: acl.EnterpriseMeta{Partition: "alpha", Namespace: "default"},
			},
			WriteRequest: structs.WriteRequest{Token: TestDefaultInitialManagementToken},
		}
		resp := structs.ACLRole{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.RoleSet", &req, &resp)
		require.Error(t, err)
		require.Contains(t, err.Error(), " is in a non-default partition, which is only supported in the primary datacenter")
	})
	t.Run("enforce Datacenter on node identity", func(t *testing.T) {
		req := structs.ACLRoleSetRequest{
			Datacenter: "dc1",
			Role: structs.ACLRole{
				Name: "dc_test",
				NodeIdentities: []*structs.ACLNodeIdentity{
					{
						NodeName:   "foo",
						Datacenter: "dc2",
					},
				},
				EnterpriseMeta: acl.EnterpriseMeta{Partition: "alpha", Namespace: "default"},
			},
			WriteRequest: structs.WriteRequest{Token: TestDefaultInitialManagementToken},
		}
		resp := structs.ACLRole{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.RoleSet", &req, &resp)
		require.Error(t, err)
		require.Contains(t, err.Error(), " is in a non-default partition, which is only supported in the primary datacenter")
	})
}

func TestACLEndpoint_Enterprise_RoleDelete_ACLCover(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	makePartitionMatrix(t, s, testPartitions(), testNamespacesExt())
	readTokenMap, writeTokenMap := makeAccessTokenMatrix(t, s, testPartitions(), testNamespaces())
	targetRoleMap := makeRoleMatrix(t, testPartitions(), testNamespaces(), s)

	run := func(t *testing.T, tc testcaseAclFailure) {
		t.Helper()

		req := structs.ACLRoleDeleteRequest{
			Datacenter:     "dc1",
			RoleID:         targetRoleMap[tc.targetAP][tc.targetNS].ID,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: tc.queryNS, Partition: tc.queryAP},
			WriteRequest:   structs.WriteRequest{Token: tc.usingToken},
		}
		var resp string

		var err = msgpackrpc.CallWithCodec(s.codec, "ACL.RoleDelete", &req, &resp)

		if tc.expectErr != "" {
			require.Error(t, err)
			require.Contains(t, err.Error(), tc.expectErr)
			require.Empty(t, resp)
		} else {
			require.NoError(t, err)
			require.Empty(t, resp)
		}
	}

	testACLPermutations(t, "ACLPolicyDelete with WriteToken", aclPolicyHelperAllowNotFound, writeTokenMap, run)
	testACLPermutations(t, "ACLPolicyDelete with ReadToken", aclPolicyHelperDeny, readTokenMap, run)
}

func TestACLEndpoint_Enterprise_RoleDelete(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	makePartitionMatrix(t, s, testPartitions(), testNamespacesExt())
	_, writeTokenMap := makeAccessTokenMatrix(t, s, testPartitions(), testNamespacesExt())

	fooRole, err := upsertTestCustomizedRole(s.codec, TestDefaultInitialManagementToken, "dc1", func(role *structs.ACLRole) {
		role.Namespace = "foO"
	})
	require.NoError(t, err)

	alphaRole, err := upsertTestCustomizedRole(s.codec, TestDefaultInitialManagementToken, "dc1", func(role *structs.ACLRole) {
		role.Partition = "alpha"
	})
	require.NoError(t, err)

	fooRole2, err := upsertTestCustomizedRole(s.codec, TestDefaultInitialManagementToken, "dc1", func(role *structs.ACLRole) {
		role.Namespace = "foO"
	})
	require.NoError(t, err)

	nsACLWrite, err := upsertDelegatedACLManagementToken(s.codec, TestDefaultInitialManagementToken, "dc1")
	require.NoError(t, err)

	t.Run("permission-denied", func(t *testing.T) {
		req := structs.ACLRoleDeleteRequest{
			Datacenter:     "dc1",
			WriteRequest:   structs.WriteRequest{Token: writeTokenMap["default"]["bar"].SecretID},
			RoleID:         fooRole.ID,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		}

		resp := ""

		err := msgpackrpc.CallWithCodec(s.codec, "ACL.RoleDelete", &req, &resp)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Permission denied")
	})

	t.Run("role-not-in-ns", func(t *testing.T) {
		req := structs.ACLRoleDeleteRequest{
			Datacenter:     "dc1",
			WriteRequest:   structs.WriteRequest{Token: writeTokenMap["default"]["bar"].SecretID},
			RoleID:         fooRole.ID,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "bar"},
		}

		resp := ""

		err := msgpackrpc.CallWithCodec(s.codec, "ACL.RoleDelete", &req, &resp)
		require.Error(t, err)
		require.ErrorContains(t, err, "role not found in namespace bar: ACL not found")
		require.Empty(t, resp)

		getReq := structs.ACLRoleGetRequest{
			Datacenter:     "dc1",
			RoleID:         fooRole.ID,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			QueryOptions:   structs.QueryOptions{Token: writeTokenMap["default"]["foo"].SecretID},
		}

		getResp := structs.ACLRoleResponse{}

		require.NoError(t, msgpackrpc.CallWithCodec(s.codec, "ACL.RoleRead", &getReq, &getResp))
		require.NotNil(t, getResp.Role)
	})

	t.Run("role-not-in-partition", func(t *testing.T) {

		test := func(partition string, namespace string, role *structs.ACLRole) {
			req := structs.ACLRoleDeleteRequest{
				Datacenter:     "dc1",
				RoleID:         role.ID,
				EnterpriseMeta: acl.EnterpriseMeta{Partition: role.Partition, Namespace: role.Namespace},
				WriteRequest:   structs.WriteRequest{Token: writeTokenMap[partition][namespace].SecretID},
			}

			var resp string

			// TODO we return permission denied across partitions, but nil across namespaces.
			err := msgpackrpc.CallWithCodec(s.codec, "ACL.RoleDelete", &req, &resp)
			require.Error(t, err)
			require.Contains(t, err.Error(), "Permission denied")
			require.Empty(t, resp)

			// verify it is still there:
			getReq := structs.ACLRoleGetRequest{
				Datacenter:     "dc1",
				RoleID:         role.ID,
				EnterpriseMeta: acl.EnterpriseMeta{Partition: role.Partition, Namespace: role.Namespace},
				QueryOptions:   structs.QueryOptions{Token: writeTokenMap[role.Partition][role.Namespace].SecretID},
			}

			getResp := structs.ACLRoleResponse{}

			require.NoError(t, msgpackrpc.CallWithCodec(s.codec, "ACL.RoleRead", &getReq, &getResp))
			require.NotNil(t, getResp.Role)
		}

		test("alpha", "foo", fooRole)
		test("default", "foo", alphaRole)
	})

	t.Run("success", func(t *testing.T) {
		testDelete := func(role *structs.ACLRole) {
			ap := role.Partition
			ns := role.Namespace

			req := structs.ACLRoleDeleteRequest{
				Datacenter:     "dc1",
				RoleID:         role.ID,
				EnterpriseMeta: acl.EnterpriseMeta{Partition: ap, Namespace: ns},
				WriteRequest:   structs.WriteRequest{Token: writeTokenMap[ap][ns].SecretID},
			}

			resp := ""

			err := msgpackrpc.CallWithCodec(s.codec, "ACL.RoleDelete", &req, &resp)
			require.NoError(t, err)
			require.Equal(t, role.Name, resp)

			getReq := structs.ACLRoleGetRequest{
				Datacenter:     "dc1",
				RoleID:         role.ID,
				EnterpriseMeta: acl.EnterpriseMeta{Partition: ap, Namespace: ns},
				QueryOptions:   structs.QueryOptions{Token: writeTokenMap[ap][ns].SecretID},
			}

			getResp := structs.ACLRoleResponse{}

			require.NoError(t, msgpackrpc.CallWithCodec(s.codec, "ACL.RoleRead", &getReq, &getResp))
			require.Nil(t, getResp.Role)
		}

		testDelete(fooRole)
		testDelete(alphaRole)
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
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			QueryOptions:   structs.QueryOptions{Token: writeTokenMap["default"]["foo"].SecretID},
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

	makePartitionMatrix(t, s, testPartitions(), testNamespaces())

	_, err := upsertTestCustomizedRole(s.codec, TestDefaultInitialManagementToken, "dc1", func(role *structs.ACLRole) {
		role.Namespace = "foo"
	})
	require.NoError(t, err)

	_, err = upsertTestCustomizedRole(s.codec, TestDefaultInitialManagementToken, "dc1", func(role *structs.ACLRole) {
		role.Namespace = "bar"
	})
	require.NoError(t, err)

	_, err = upsertTestCustomizedRole(s.codec, TestDefaultInitialManagementToken, "dc1", func(role *structs.ACLRole) {
		role.Partition = "alpha"
	})
	require.NoError(t, err)

	fooACLRead, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultInitialManagementToken, "dc1", `namespace "foo" { acl = "read" }`)
	require.NoError(t, err)

	nsACLWrite, err := upsertDelegatedACLManagementToken(s.codec, TestDefaultInitialManagementToken, "dc1")
	require.NoError(t, err)

	alphaReadWildcardToken, err := upsertTestTokenWithPolicyRulesInEntMeta(s.codec, TestDefaultInitialManagementToken,
		"dc1",
		makeACLRule("alpha", "*", "acl", "read"),
		&acl.EnterpriseMeta{Partition: "alpha", Namespace: "default"},
	)
	require.NoError(t, err)

	alphaFooReadToken, err := upsertTestTokenWithPolicyRulesInEntMeta(s.codec, TestDefaultInitialManagementToken,
		"dc1",
		makeACLRule("alpha", "foo", "acl", "read"),
		&acl.EnterpriseMeta{Partition: "alpha", Namespace: "default"},
	)

	t.Run("wildcard", func(t *testing.T) {
		req := structs.ACLRoleListRequest{
			Datacenter:     "dc1",
			QueryOptions:   structs.QueryOptions{Token: TestDefaultInitialManagementToken},
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "*"},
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
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "*"},
		}

		resp := structs.ACLRoleListResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.RoleList", &req, &resp)
		require.NoError(t, err)
		// just the one we have permissions to see
		require.Len(t, resp.Roles, 1)
	})

	t.Run("acl-filtered partition", func(t *testing.T) {
		req := structs.ACLRoleListRequest{
			Datacenter:     "dc1",
			QueryOptions:   structs.QueryOptions{Token: alphaFooReadToken.SecretID},
			EnterpriseMeta: acl.EnterpriseMeta{Partition: "alpha", Namespace: "*"},
		}

		resp := structs.ACLRoleListResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.RoleList", &req, &resp)
		require.NoError(t, err)
		// just the one we have permissions to see
		require.Len(t, resp.Roles, 0)
	})

	t.Run("user-filtered", func(t *testing.T) {
		req := structs.ACLRoleListRequest{
			Datacenter:     "dc1",
			QueryOptions:   structs.QueryOptions{Token: TestDefaultInitialManagementToken},
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "FOO"},
		}

		resp := structs.ACLRoleListResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.RoleList", &req, &resp)
		require.NoError(t, err)
		// just the one from the target namespace
		require.Len(t, resp.Roles, 1)
	})

	t.Run("user-filtered partition", func(t *testing.T) {
		req := structs.ACLRoleListRequest{
			Datacenter:     "dc1",
			QueryOptions:   structs.QueryOptions{Token: alphaReadWildcardToken.SecretID},
			EnterpriseMeta: acl.EnterpriseMeta{Partition: "alpha", Namespace: "FOO"},
		}

		resp := structs.ACLRoleListResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.RoleList", &req, &resp)
		require.NoError(t, err)
		// just the one from the target namespace
		require.Len(t, resp.Roles, 0)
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

func TestACLEndpoint_Enterprise_AuthMethodRead_ACLCover(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	makePartitionMatrix(t, s, testPartitions(), testNamespacesExt())
	readTokenMap, writeTokenMap := makeAccessTokenMatrix(t, s, testPartitions(), testNamespaces())
	targetAuthMethodMap := makeAuthMethodMatrix(t, testPartitions(), testNamespaces(), s)

	run := func(t *testing.T, tc testcaseAclFailure) {
		t.Helper()

		req := structs.ACLAuthMethodGetRequest{
			Datacenter:     "dc1",
			AuthMethodName: targetAuthMethodMap[tc.targetAP][tc.targetNS].Name,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: tc.queryNS, Partition: tc.queryAP},
			QueryOptions:   structs.QueryOptions{Token: tc.usingToken},
		}

		resp := structs.ACLAuthMethodResponse{}

		var err = msgpackrpc.CallWithCodec(s.codec, "ACL.AuthMethodRead", &req, &resp)

		if tc.expectErr != "" {
			require.Error(t, err)
			require.Contains(t, err.Error(), tc.expectErr)
			require.Nil(t, resp.AuthMethod)
		} else {
			require.NoError(t, err)
			require.Nil(t, resp.AuthMethod)
		}
	}

	testACLPermutations(t, "ACLAuthMethodRead with WriteToken", aclPolicyHelperAllow, writeTokenMap, run)
	testACLPermutations(t, "ACLAuthMethodRead with ReadToken", aclPolicyHelperAllow, readTokenMap, run)
}

func TestACLEndpoint_Enterprise_AuthMethodRead_ACL(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	makePartitionMatrix(t, s, testPartitions(), testNamespacesExt())
	readTokenMap, writeTokenMap := makeAccessTokenMatrix(t, s, testPartitions(), testNamespaces())
	targetAuthMethodMap := makeAuthMethodMatrix(t, testPartitions(), testNamespaces(), s)

	type testcase struct {
		testcaseAclBase
		authMethodName   string
		expectAuthMethod *structs.ACLAuthMethod
	}

	run := func(t *testing.T, tc testcase) {
		t.Helper()

		req := structs.ACLAuthMethodGetRequest{
			Datacenter:     "dc1",
			AuthMethodName: tc.authMethodName,
		}

		req.QueryOptions.Token = tc.usingToken

		if tc.ns != "" {
			req.Namespace = tc.ns
		}
		if tc.ap != "" {
			req.Partition = tc.ap
		}

		resp := structs.ACLAuthMethodResponse{}

		var err = msgpackrpc.CallWithCodec(s.codec, "ACL.AuthMethodRead", &req, &resp)

		if tc.expectErr != "" {
			require.Error(t, err)
			require.Contains(t, err.Error(), tc.expectErr)
			require.Nil(t, resp.AuthMethod)
		} else {
			require.NoError(t, err)
			require.Equal(t, resp.AuthMethod, tc.expectAuthMethod)
		}
	}

	//
	counter := 1
	for _, token_ap := range testPartitions() {
		for _, token_ns := range testNamespaces() {
			for _, target_ap := range testPartitions() {
				for _, target_ns := range testNamespaces() {
					for _, query_ap := range testPartitions() {
						for _, query_ns := range testNamespaces() {

							var test testcase
							var expectedAuthMethod *structs.ACLAuthMethod

							if (query_ap == target_ap) && (query_ns == target_ns) {
								expectedAuthMethod = targetAuthMethodMap[target_ap][target_ns]
							} else {
								expectedAuthMethod = nil
							}

							all_match := (token_ap == query_ap) && (token_ns == query_ns)

							name := fmt.Sprintf("%d Mix match acl read (%s %s) targeting (%s %s) query (%s %s)", counter, token_ap, token_ns, target_ap, target_ns, query_ap, query_ns)

							base := testcaseAclBase{
								name:       name,
								usingToken: readTokenMap[token_ap][token_ns].SecretID,
								ap:         query_ap,
								ns:         query_ns,
							}

							if all_match {
								test = testcase{
									testcaseAclBase:  base,
									authMethodName:   targetAuthMethodMap[target_ap][target_ns].Name,
									expectAuthMethod: expectedAuthMethod,
								}
							} else {
								test = testcase{
									testcaseAclBase: base,
									authMethodName:  targetAuthMethodMap[target_ap][target_ns].Name,
								}
								test.testcaseAclBase.expectErr = "Permission denied"
							}

							t.Run(name, func(t *testing.T) {
								run(t, test)
							})
							counter += 1
						}
					}
				}
			}
		}
	}

	// special cases
	tcs := []testcase{
		// Wildcard
		{
			testcaseAclBase: testcaseAclBase{
				name:       "Wildcard ns looking for token in default ns with good acl fails",
				usingToken: TestDefaultInitialManagementToken,
				ns:         "default",
				ap:         "*",
				expectErr:  "Wildcards are not allowed in the partition field", // TODO this might be improved for UX
			},
			authMethodName: targetAuthMethodMap["default"]["default"].Name,
		},
		{
			testcaseAclBase: testcaseAclBase{
				name:       "Wildcard ap looking for token in default ap with good acl succeeds",
				usingToken: TestDefaultInitialManagementToken,
				ns:         "*",
				ap:         "default",
				expectErr:  "cannot query using wildcard namespace", // TODO this might be improved for UX
			},
			authMethodName: targetAuthMethodMap["default"]["default"].Name,
		},
		{
			testcaseAclBase: testcaseAclBase{
				name:       "Wildcard looking for token in different ns/ap with insufficient acl fails",
				usingToken: writeTokenMap["alpha"]["foo"].SecretID,
				ns:         "foo",
				ap:         "*",
				expectErr:  "Wildcards are not allowed in the partition field",
			},
			authMethodName: targetAuthMethodMap["alpha"]["foo"].Name,
		},
		{
			testcaseAclBase: testcaseAclBase{
				name:       "Wildcard ap looking for token in default ap/ns with good acl succeeds",
				usingToken: writeTokenMap["alpha"]["foo"].SecretID,
				ns:         "*",
				ap:         "alpha",
				expectErr:  "cannot query using wildcard namespace",
			},
			authMethodName: targetAuthMethodMap["alpha"]["foo"].Name,
		},
	}

	for c, tc := range tcs {
		title := fmt.Sprintf("Special ACL #%d: %s", c, tc.name)
		t.Run(title, func(t *testing.T) {
			run(t, tc)
		})
	}
}

// NOTE: ACL.RoleResolve carries no modifications whatsoever for enterprise specific features and really just
// uses the ACLResolver to determine the list of roles for a given identity. Therefore no special testing
// will be done here but rather the ACLResolver will have enterprise specific tests.
// TODO partitions review if this still holds

func TestACLEndpoint_Enterprise_AuthMethodRead(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	fooACLRead, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultInitialManagementToken, "dc1", `namespace "foo" { acl = "read" }`)
	require.NoError(t, err)
	barACLRead, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultInitialManagementToken, "dc1", `namespace "bar" { acl = "read" }`)
	require.NoError(t, err)

	fooMethod, err := upsertTestCustomizedAuthMethod(s.codec, TestDefaultInitialManagementToken, "dc1", func(method *structs.ACLAuthMethod) {
		method.Namespace = "fOo"
	})
	require.NoError(t, err)

	nsACLWrite, err := upsertDelegatedACLManagementToken(s.codec, TestDefaultInitialManagementToken, "dc1")
	require.NoError(t, err)

	t.Run("permission-denied", func(t *testing.T) {
		req := structs.ACLAuthMethodGetRequest{
			Datacenter:     "dc1",
			AuthMethodName: fooMethod.Name,
			QueryOptions:   structs.QueryOptions{Token: barACLRead.SecretID},
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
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
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "bar"},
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
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "FOO"},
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

// TODO Make sure we get create as well as overwrite here...
func TestACLEndpoint_Enterprise_AuthMethodSet_ACLCover(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Skip("TODO Partitions: This is most likely a real bug that needs to be fixed before final release")

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	makePartitionMatrix(t, s, testPartitions(), testNamespaces())
	readTokenMap, writeTokenMap := makeAccessTokenMatrix(t, s, testPartitions(), testNamespaces())
	targetAuthMethodMap := makeAuthMethodMatrix(t, testPartitions(), testNamespaces(), s)

	run := func(t *testing.T, tc testcaseAclFailure) {
		t.Helper()

		req := structs.ACLAuthMethodSetRequest{
			Datacenter: "dc1",
			AuthMethod: structs.ACLAuthMethod{
				Name:           targetAuthMethodMap[tc.targetAP][tc.targetNS].Name,
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: tc.queryNS, Partition: tc.queryAP},
			},
			WriteRequest: structs.WriteRequest{Token: tc.usingToken},
		}

		resp := structs.ACLAuthMethod{}

		var err = msgpackrpc.CallWithCodec(s.codec, "ACL.AuthMethodSet", &req, &resp)

		if tc.expectErr != "" {
			require.Error(t, err)
			require.Contains(t, err.Error(), tc.expectErr)
			require.Empty(t, resp.Name)
		} else {
			require.NoError(t, err)
			require.Empty(t, resp.Name)
		}
	}

	testACLPermutations(t, "ACLAuthMethodSet with WriteToken", aclPolicyHelperAllowNotPermitted, writeTokenMap, run)
	testACLPermutations(t, "ACLAuthMethodSet with ReadToken", aclPolicyHelperDeny, readTokenMap, run)
}

func TestACLEndpoint_Enterprise_AuthMethodSet(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	makePartitionMatrix(t, s, testPartitions(), testNamespacesExt())
	_, writeTokenMap := makeAccessTokenMatrix(t, s, testPartitions(), testNamespacesExt())

	nsACLWrite, err := upsertDelegatedACLManagementToken(s.codec, TestDefaultInitialManagementToken, "dc1")
	require.NoError(t, err)

	t.Run("permission-denied", func(t *testing.T) {
		req := structs.ACLAuthMethodSetRequest{
			Datacenter: "dc1",
			AuthMethod: structs.ACLAuthMethod{
				Name:           "foo",
				Type:           "testing",
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			},
			WriteRequest: structs.WriteRequest{Token: writeTokenMap["default"]["bar"].SecretID},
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
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "food"},
			},
			WriteRequest: structs.WriteRequest{Token: TestDefaultInitialManagementToken},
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
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "fOo"},
			},
			WriteRequest: structs.WriteRequest{Token: writeTokenMap["default"]["foo"].SecretID},
		}

		fooMethod := structs.ACLAuthMethod{}

		err := msgpackrpc.CallWithCodec(s.codec, "ACL.AuthMethodSet", &req, &fooMethod)
		require.NoError(t, err)
		require.Equal(t, "foo", fooMethod.Name)
		require.Equal(t, "foo", fooMethod.Namespace)

		req.AuthMethod.Namespace = "bar"
		req.WriteRequest.Token = writeTokenMap["default"]["bar"].SecretID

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
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: namespace},
				QueryOptions:   structs.QueryOptions{Token: TestDefaultInitialManagementToken},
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
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "fOo"},
			},
			WriteRequest: structs.WriteRequest{Token: TestDefaultInitialManagementToken},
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
			WriteRequest: structs.WriteRequest{Token: TestDefaultInitialManagementToken},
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
			WriteRequest: structs.WriteRequest{Token: TestDefaultInitialManagementToken},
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
			WriteRequest: structs.WriteRequest{Token: TestDefaultInitialManagementToken},
		}

		fooMethod := structs.ACLAuthMethod{}

		err := msgpackrpc.CallWithCodec(s.codec, "ACL.AuthMethodSet", &req, &fooMethod)
		require.NoError(t, err)
	})
}

func TestACLEndpoint_Enterprise_AuthMethodDelete_ACLCover(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	makePartitionMatrix(t, s, testPartitions(), testNamespacesExt())
	readTokenMap, writeTokenMap := makeAccessTokenMatrix(t, s, testPartitions(), testNamespaces())
	targetAuthMethodMap := makeAuthMethodMatrix(t, testPartitions(), testNamespaces(), s)

	run := func(t *testing.T, tc testcaseAclFailure) {
		t.Helper()

		req := structs.ACLAuthMethodDeleteRequest{
			Datacenter:     "dc1",
			AuthMethodName: targetAuthMethodMap[tc.targetAP][tc.targetNS].Name,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: tc.queryNS, Partition: tc.queryAP},
			WriteRequest:   structs.WriteRequest{Token: tc.usingToken},
		}
		var resp = false

		var err = msgpackrpc.CallWithCodec(s.codec, "ACL.AuthMethodDelete", &req, &resp)

		if tc.expectErr != "" {
			require.Error(t, err)
			require.Contains(t, err.Error(), tc.expectErr)
		} else {
			require.NoError(t, err)
			require.Equal(t, resp, false)
		}
	}

	testACLPermutations(t, "ACLAuthMethodDelete with WriteToken", aclPolicyHelperAllowNotFound, writeTokenMap, run)
	testACLPermutations(t, "ACLAuthMethodDelete with ReadToken", aclPolicyHelperDeny, readTokenMap, run)
}

func TestACLEndpoint_Enterprise_AuthMethodDelete(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	makePartitionMatrix(t, s, testPartitions(), testNamespacesExt())
	_, writeTokenMap := makeAccessTokenMatrix(t, s, testPartitions(), testNamespacesExt())

	fooMethod, err := upsertTestCustomizedAuthMethod(s.codec, TestDefaultInitialManagementToken, "dc1", func(method *structs.ACLAuthMethod) {
		method.Namespace = "foo"
	})
	require.NoError(t, err)

	alphaMethod, err := upsertTestCustomizedAuthMethod(s.codec, TestDefaultInitialManagementToken, "dc1", func(method *structs.ACLAuthMethod) {
		method.Partition = "alpha"
	})
	require.NoError(t, err)

	fooMethod2, err := upsertTestCustomizedAuthMethod(s.codec, TestDefaultInitialManagementToken, "dc1", func(method *structs.ACLAuthMethod) {
		method.Namespace = "foo"
	})
	require.NoError(t, err)

	nsACLWrite, err := upsertDelegatedACLManagementToken(s.codec, TestDefaultInitialManagementToken, "dc1")
	require.NoError(t, err)

	t.Run("permission-denied", func(t *testing.T) {
		req := structs.ACLAuthMethodDeleteRequest{
			Datacenter:     "dc1",
			WriteRequest:   structs.WriteRequest{Token: writeTokenMap["default"]["bar"].SecretID},
			AuthMethodName: fooMethod.Name,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		}

		resp := false

		err := msgpackrpc.CallWithCodec(s.codec, "ACL.AuthMethodDelete", &req, &resp)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Permission denied")
	})

	t.Run("method-not-in-ns", func(t *testing.T) {
		req := structs.ACLAuthMethodDeleteRequest{
			Datacenter:     "dc1",
			WriteRequest:   structs.WriteRequest{Token: writeTokenMap["default"]["bar"].SecretID},
			AuthMethodName: fooMethod.Name,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "bar"},
		}

		resp := false

		err := msgpackrpc.CallWithCodec(s.codec, "ACL.AuthMethodDelete", &req, &resp)
		require.Error(t, err)
		require.ErrorContains(t, err, "auth method not found in namespace")
		require.False(t, resp)

		getReq := structs.ACLAuthMethodGetRequest{
			Datacenter:     "dc1",
			AuthMethodName: fooMethod.Name,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			QueryOptions:   structs.QueryOptions{Token: writeTokenMap["default"]["foo"].SecretID},
		}

		getResp := structs.ACLAuthMethodResponse{}

		require.NoError(t, msgpackrpc.CallWithCodec(s.codec, "ACL.AuthMethodRead", &getReq, &getResp))
		require.NotNil(t, getResp.AuthMethod)
	})

	t.Run("method-not-in-partition", func(t *testing.T) {

		test := func(partition string, namespace string, method *structs.ACLAuthMethod) {
			req := structs.ACLAuthMethodDeleteRequest{
				Datacenter:     "dc1",
				AuthMethodName: method.Name,
				EnterpriseMeta: acl.EnterpriseMeta{Partition: method.Partition, Namespace: method.Namespace},
				WriteRequest:   structs.WriteRequest{Token: writeTokenMap[partition][namespace].SecretID},
			}

			var resp string

			// TODO we return permission denied across partitions, but nil across namespaces.
			err := msgpackrpc.CallWithCodec(s.codec, "ACL.PolicyDelete", &req, &resp)
			require.Error(t, err)
			require.Contains(t, err.Error(), "Permission denied")
			require.Empty(t, resp)

			// verify it is still there:
			getReq := structs.ACLAuthMethodGetRequest{
				Datacenter:     "dc1",
				AuthMethodName: method.Name,
				EnterpriseMeta: acl.EnterpriseMeta{Partition: method.Partition, Namespace: method.Namespace},
				QueryOptions:   structs.QueryOptions{Token: writeTokenMap[method.Partition][method.Namespace].SecretID},
			}

			getResp := structs.ACLAuthMethodResponse{}

			require.NoError(t, msgpackrpc.CallWithCodec(s.codec, "ACL.AuthMethodRead", &getReq, &getResp))
			require.NotNil(t, getResp.AuthMethod)
		}

		test("alpha", "foo", fooMethod)
		test("default", "foo", alphaMethod)
	})

	t.Run("success", func(t *testing.T) {

		testDelete := func(method *structs.ACLAuthMethod) {
			ap := method.Partition
			ns := method.Namespace

			req := structs.ACLAuthMethodDeleteRequest{
				Datacenter:     "dc1",
				AuthMethodName: method.Name,
				EnterpriseMeta: acl.EnterpriseMeta{Partition: ap, Namespace: ns},
				WriteRequest:   structs.WriteRequest{Token: writeTokenMap[ap][ns].SecretID},
			}

			resp := false

			err := msgpackrpc.CallWithCodec(s.codec, "ACL.AuthMethodDelete", &req, &resp)
			require.NoError(t, err)
			require.True(t, resp)

			getReq := structs.ACLAuthMethodGetRequest{
				Datacenter:     "dc1",
				AuthMethodName: method.Name,
				EnterpriseMeta: acl.EnterpriseMeta{Partition: ap, Namespace: ns},
				QueryOptions:   structs.QueryOptions{Token: writeTokenMap[ap][ns].SecretID},
			}

			getResp := structs.ACLAuthMethodResponse{}

			require.NoError(t, msgpackrpc.CallWithCodec(s.codec, "ACL.AuthMethodRead", &getReq, &getResp))
			require.Nil(t, getResp.AuthMethod)
		}
		testDelete(fooMethod)
		testDelete(alphaMethod)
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
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			QueryOptions:   structs.QueryOptions{Token: writeTokenMap["default"]["foo"].SecretID},
		}

		getResp := structs.ACLAuthMethodResponse{}

		require.NoError(t, msgpackrpc.CallWithCodec(s.codec, "ACL.AuthMethodRead", &getReq, &getResp))
		require.Nil(t, getResp.AuthMethod)
	})
}

// TODO Partitions
func TestACLEndpoint_Enterprise_AuthMethodList(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)
	makePartitionMatrix(t, s, testPartitions(), testNamespaces())

	_, err := upsertTestCustomizedAuthMethod(s.codec, TestDefaultInitialManagementToken, "dc1", func(method *structs.ACLAuthMethod) {
		method.Namespace = "foo"
	})
	require.NoError(t, err)

	_, err = upsertTestCustomizedAuthMethod(s.codec, TestDefaultInitialManagementToken, "dc1", func(method *structs.ACLAuthMethod) {
		method.Namespace = "bar"
	})
	require.NoError(t, err)

	_, err = upsertTestCustomizedAuthMethod(s.codec, TestDefaultInitialManagementToken, "dc1", func(method *structs.ACLAuthMethod) {
		method.Partition = "alpha"
	})
	require.NoError(t, err)

	fooACLRead, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultInitialManagementToken, "dc1", `namespace "foo" { acl = "read" }`)
	require.NoError(t, err)

	nsACLWrite, err := upsertDelegatedACLManagementToken(s.codec, TestDefaultInitialManagementToken, "dc1")
	require.NoError(t, err)

	alphaReadWildcardToken, err := upsertTestTokenWithPolicyRulesInEntMeta(s.codec, TestDefaultInitialManagementToken,
		"dc1",
		makeACLRule("alpha", "*", "acl", "read"),
		&acl.EnterpriseMeta{Partition: "alpha", Namespace: "default"},
	)
	require.NoError(t, err)

	alphaFooReadToken, err := upsertTestTokenWithPolicyRulesInEntMeta(s.codec, TestDefaultInitialManagementToken,
		"dc1",
		makeACLRule("alpha", "foo", "acl", "read"),
		&acl.EnterpriseMeta{Partition: "alpha", Namespace: "default"},
	)
	require.NoError(t, err)

	t.Run("wildcard", func(t *testing.T) {
		req := structs.ACLAuthMethodListRequest{
			Datacenter:     "dc1",
			QueryOptions:   structs.QueryOptions{Token: TestDefaultInitialManagementToken},
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "*"},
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
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "*"},
		}

		resp := structs.ACLAuthMethodListResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.AuthMethodList", &req, &resp)
		require.NoError(t, err)
		// just the one we have permissions to see
		require.Len(t, resp.AuthMethods, 1)
	})

	t.Run("acl-filtered partition", func(t *testing.T) {
		req := structs.ACLAuthMethodListRequest{
			Datacenter:     "dc1",
			QueryOptions:   structs.QueryOptions{Token: alphaFooReadToken.SecretID},
			EnterpriseMeta: acl.EnterpriseMeta{Partition: "alpha", Namespace: "*"},
		}

		resp := structs.ACLAuthMethodListResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.AuthMethodList", &req, &resp)
		require.NoError(t, err)
		// just the one we have permissions to see
		require.Len(t, resp.AuthMethods, 0)
	})

	t.Run("user-filtered", func(t *testing.T) {
		req := structs.ACLAuthMethodListRequest{
			Datacenter:     "dc1",
			QueryOptions:   structs.QueryOptions{Token: TestDefaultInitialManagementToken},
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "FOO"},
		}

		resp := structs.ACLAuthMethodListResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.AuthMethodList", &req, &resp)
		require.NoError(t, err)
		// just the one from the target namespace
		require.Len(t, resp.AuthMethods, 1)
	})

	t.Run("user-filtered partition", func(t *testing.T) {
		req := structs.ACLAuthMethodListRequest{
			Datacenter:     "dc1",
			QueryOptions:   structs.QueryOptions{Token: alphaReadWildcardToken.SecretID},
			EnterpriseMeta: acl.EnterpriseMeta{Partition: "alpha", Namespace: "FOO"},
		}

		resp := structs.ACLAuthMethodListResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.AuthMethodList", &req, &resp)
		require.NoError(t, err)
		// just the one from the target namespace
		require.Len(t, resp.AuthMethods, 0)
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

func TestACLEndpoint_Enterprise_BindingRuleRead_ACLCover(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	makePartitionMatrix(t, s, testPartitions(), testNamespacesExt())
	readTokenMap, writeTokenMap := makeAccessTokenMatrix(t, s, testPartitions(), testNamespaces())
	targetBindingRuleMap := makeBindingRuleMatrix(t, testPartitions(), testNamespaces(), s)

	run := func(t *testing.T, tc testcaseAclFailure) {
		t.Helper()

		req := structs.ACLBindingRuleGetRequest{
			Datacenter:     "dc1",
			BindingRuleID:  targetBindingRuleMap[tc.targetAP][tc.targetNS].ID,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: tc.queryNS, Partition: tc.queryAP},
			QueryOptions:   structs.QueryOptions{Token: tc.usingToken},
		}

		resp := structs.ACLBindingRuleResponse{}

		var err = msgpackrpc.CallWithCodec(s.codec, "ACL.BindingRuleRead", &req, &resp)

		if tc.expectErr != "" {
			require.Error(t, err)
			require.Contains(t, err.Error(), tc.expectErr)
			require.Nil(t, resp.BindingRule)
		} else {
			require.NoError(t, err)
			require.Nil(t, resp.BindingRule)
		}
	}
	testACLPermutations(t, "ACLBindingRuleRead with WriteToken", aclPolicyHelperAllow, writeTokenMap, run)
	testACLPermutations(t, "ACLBindingRuleRead with ReadToken", aclPolicyHelperAllow, readTokenMap, run)
}

func TestACLEndpoint_Enterprise_BindingRuleRead_ACL(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	makePartitionMatrix(t, s, testPartitions(), testNamespacesExt())
	_, writeTokenMap := makeAccessTokenMatrix(t, s, testPartitions(), testNamespaces())
	targetBindingRuleMap := makeBindingRuleMatrix(t, testPartitions(), testNamespaces(), s)

	type testcase struct {
		testcaseAclBase
		bindingRuleId       string
		expectedBindingRule *structs.ACLBindingRule
	}

	run := func(t *testing.T, tc testcase) {
		t.Helper()

		req := structs.ACLBindingRuleGetRequest{
			Datacenter:    "dc1",
			BindingRuleID: tc.bindingRuleId,
		}

		req.QueryOptions.Token = tc.usingToken

		if tc.ns != "" {
			req.Namespace = tc.ns
		}
		if tc.ap != "" {
			req.Partition = tc.ap
		}

		resp := structs.ACLBindingRuleResponse{}

		var err = msgpackrpc.CallWithCodec(s.codec, "ACL.BindingRuleRead", &req, &resp)

		if tc.expectErr != "" {
			require.Error(t, err)
			require.Contains(t, err.Error(), tc.expectErr)
			require.Nil(t, resp.BindingRule)
		} else {
			require.NoError(t, err)
			require.Equal(t, resp.BindingRule, tc.expectedBindingRule)
		}
	}

	// special cases
	tcs := []testcase{
		// Wildcard
		{
			testcaseAclBase: testcaseAclBase{
				name:       "Wildcard ap looking for token in default ns with good acl fails",
				usingToken: TestDefaultInitialManagementToken,
				ns:         "default",
				ap:         "*",
				expectErr:  "Wildcards are not allowed in the partition field",
			},
			bindingRuleId: targetBindingRuleMap["default"]["default"].ID,
			//	expectedBindingRule: nil, // TODO resolve why this is different than rest of types
		},
		{
			testcaseAclBase: testcaseAclBase{
				name:       "Wildcard ns looking for token in default ap with good acl succeeds",
				usingToken: TestDefaultInitialManagementToken,
				ns:         "*",
				ap:         "default",
			},
			bindingRuleId:       targetBindingRuleMap["default"]["default"].ID,
			expectedBindingRule: targetBindingRuleMap["default"]["default"], // TODO resolve why this is different than rest of types
		},
		{
			testcaseAclBase: testcaseAclBase{
				name:       "Wildcard ap looking for token in different ns/ap with insufficient acl fails",
				usingToken: writeTokenMap["alpha"]["foo"].SecretID,
				ns:         "foo",
				ap:         "*",
				expectErr:  "Wildcards are not allowed in the partition field",
			},
			bindingRuleId:       targetBindingRuleMap["alpha"]["foo"].ID,
			expectedBindingRule: nil, // TODO resolve why this is different than rest of types
		},
		{
			testcaseAclBase: testcaseAclBase{
				name:       "Wildcard ns looking for token in default ap/ns with good acl succeeds",
				usingToken: writeTokenMap["alpha"]["foo"].SecretID,
				ns:         "*",
				ap:         "alpha",
			},
			bindingRuleId:       targetBindingRuleMap["alpha"]["foo"].ID,
			expectedBindingRule: targetBindingRuleMap["alpha"]["foo"], // TODO resolve why this is different than rest of types
		},
	}

	for c, tc := range tcs {
		title := fmt.Sprintf("Special ACL #%d: %s", c, tc.name)
		t.Run(title, func(t *testing.T) {
			run(t, tc)
		})
	}
}

func TestACLEndpoint_Enterprise_BindingRuleRead(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	fooACLRead, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultInitialManagementToken, "dc1", `namespace "foo" { acl = "read" }`)
	require.NoError(t, err)
	barACLRead, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultInitialManagementToken, "dc1", `namespace "bar" { acl = "read" }`)
	require.NoError(t, err)

	fooMethod, err := upsertTestCustomizedAuthMethod(s.codec, TestDefaultInitialManagementToken, "dc1", func(method *structs.ACLAuthMethod) {
		method.Namespace = "foo"
	})
	require.NoError(t, err)

	fooRule, err := upsertTestCustomizedBindingRule(s.codec, TestDefaultInitialManagementToken, "dc1", func(rule *structs.ACLBindingRule) {
		rule.AuthMethod = fooMethod.Name
		rule.BindName = "foo"
		rule.BindType = structs.BindingRuleBindTypeService
		rule.Namespace = "foO"
	})
	require.NoError(t, err)

	nsACLWrite, err := upsertDelegatedACLManagementToken(s.codec, TestDefaultInitialManagementToken, "dc1")
	require.NoError(t, err)

	t.Run("permission-denied", func(t *testing.T) {
		req := structs.ACLBindingRuleGetRequest{
			Datacenter:     "dc1",
			BindingRuleID:  fooRule.ID,
			QueryOptions:   structs.QueryOptions{Token: barACLRead.SecretID},
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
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
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "bar"},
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
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "Foo"},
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

// TODO Make sure we get create as well as overwrite here...
func TestACLEndpoint_Enterprise_BindingRuleSet_ACLCover(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	makePartitionMatrix(t, s, testPartitions(), testNamespaces())
	readTokenMap, writeTokenMap := makeAccessTokenMatrix(t, s, testPartitions(), testNamespaces())
	targetBindingRuleMap := makeBindingRuleMatrix(t, testPartitions(), testNamespaces(), s)

	run := func(t *testing.T, tc testcaseAclFailure) {
		t.Helper()

		req := structs.ACLBindingRuleSetRequest{
			Datacenter: "dc1",
			BindingRule: structs.ACLBindingRule{
				AuthMethod:     targetBindingRuleMap[tc.targetAP][tc.targetNS].AuthMethod,
				ID:             targetBindingRuleMap[tc.targetAP][tc.targetNS].ID,
				BindName:       targetBindingRuleMap[tc.targetAP][tc.targetNS].BindName + "_modified",
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: tc.queryNS, Partition: tc.queryAP},
			},
			WriteRequest: structs.WriteRequest{Token: tc.usingToken},
		}

		resp := structs.ACLBindingRule{}

		var err = msgpackrpc.CallWithCodec(s.codec, "ACL.BindingRuleSet", &req, &resp)

		if tc.expectErr != "" {
			require.Error(t, err)
			require.Contains(t, err.Error(), tc.expectErr)
			require.Empty(t, resp.ID)
		} else {
			require.NoError(t, err)
			require.Empty(t, resp.ID)
		}
	}

	testACLPermutations(t, "ACLBindingRuleSet with WriteToken", aclPolicyHelperAllowNotPermittedVariant1, writeTokenMap, run)
	testACLPermutations(t, "ACLBindingRuleSet with ReadToken", aclPolicyHelperDeny, readTokenMap, run)
}

func TestACLEndpoint_Enterprise_BindingRuleSet(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	makePartitionMatrix(t, s, testPartitions(), testNamespacesExt())
	_, writeTokenMap := makeAccessTokenMatrix(t, s, testPartitions(), testNamespacesExt())

	fooMethod, err := upsertTestCustomizedAuthMethod(s.codec, TestDefaultInitialManagementToken, "dc1", func(method *structs.ACLAuthMethod) {
		method.Namespace = "foo"
	})
	require.NoError(t, err)

	barMethod, err := upsertTestCustomizedAuthMethod(s.codec, TestDefaultInitialManagementToken, "dc1", func(method *structs.ACLAuthMethod) {
		method.Namespace = "bar"
	})
	require.NoError(t, err)

	nsACLWrite, err := upsertDelegatedACLManagementToken(s.codec, TestDefaultInitialManagementToken, "dc1")
	require.NoError(t, err)

	t.Run("permission-denied", func(t *testing.T) {
		req := structs.ACLBindingRuleSetRequest{
			Datacenter: "dc1",
			BindingRule: structs.ACLBindingRule{
				BindName:       "foo",
				BindType:       structs.BindingRuleBindTypeService,
				AuthMethod:     fooMethod.Name,
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			},
			WriteRequest: structs.WriteRequest{Token: writeTokenMap["default"]["bar"].SecretID},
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
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "food"},
			},
			WriteRequest: structs.WriteRequest{Token: TestDefaultInitialManagementToken},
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
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			},
			WriteRequest: structs.WriteRequest{Token: TestDefaultInitialManagementToken},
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
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "fOO"},
			},
			WriteRequest: structs.WriteRequest{Token: writeTokenMap["default"]["foo"].SecretID},
		}

		fooRule := structs.ACLBindingRule{}

		err := msgpackrpc.CallWithCodec(s.codec, "ACL.BindingRuleSet", &req, &fooRule)
		require.NoError(t, err)
		require.Equal(t, "foo", fooRule.BindName)
		require.Equal(t, "foo", fooRule.Namespace)

		getReq := structs.ACLBindingRuleGetRequest{
			Datacenter:     "dc1",
			BindingRuleID:  fooRule.ID,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "fOo"},
			QueryOptions:   structs.QueryOptions{Token: TestDefaultInitialManagementToken},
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
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			},
			WriteRequest: structs.WriteRequest{Token: TestDefaultInitialManagementToken},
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

func TestACLEndpoint_Enterprise_BindingRuleDelete_ACLCover(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	makePartitionMatrix(t, s, testPartitions(), testNamespacesExt())
	readTokenMap, writeTokenMap := makeAccessTokenMatrix(t, s, testPartitions(), testNamespaces())
	targetBindingRuleMap := makeBindingRuleMatrix(t, testPartitions(), testNamespaces(), s)

	run := func(t *testing.T, tc testcaseAclFailure) {
		t.Helper()

		req := structs.ACLBindingRuleDeleteRequest{
			Datacenter:     "dc1",
			BindingRuleID:  targetBindingRuleMap[tc.targetAP][tc.targetNS].ID,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: tc.queryNS, Partition: tc.queryAP},
			WriteRequest:   structs.WriteRequest{Token: tc.usingToken},
		}
		var resp = false

		var err = msgpackrpc.CallWithCodec(s.codec, "ACL.BindingRuleDelete", &req, &resp)

		if tc.expectErr != "" {
			require.Error(t, err)
			require.Contains(t, err.Error(), tc.expectErr)
		} else {
			require.NoError(t, err)
			require.Equal(t, resp, false)
		}
	}

	testACLPermutations(t, "ACLBindingRuleDelete with WriteToken", aclPolicyHelperAllowNotFound, writeTokenMap, run)
	testACLPermutations(t, "ACLBindingRuleDelete with ReadToken", aclPolicyHelperDeny, readTokenMap, run)
}

func TestACLEndpoint_Enterprise_BindingRuleDelete(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	s := newEntACLEndpointServer(t)

	makePartitionMatrix(t, s, testPartitions(), testNamespacesExt())
	_, writeTokenMap := makeAccessTokenMatrix(t, s, testPartitions(), testNamespacesExt())

	fooMethod, err := upsertTestCustomizedAuthMethod(s.codec, TestDefaultInitialManagementToken, "dc1", func(method *structs.ACLAuthMethod) {
		method.Namespace = "foo"
	})
	require.NoError(t, err)

	alphaMethod, err := upsertTestCustomizedAuthMethod(s.codec, TestDefaultInitialManagementToken, "dc1", func(method *structs.ACLAuthMethod) {
		method.Partition = "alpha"
	})
	require.NoError(t, err)

	fooRule, err := upsertTestCustomizedBindingRule(s.codec, TestDefaultInitialManagementToken, "dc1", func(rule *structs.ACLBindingRule) {
		rule.AuthMethod = fooMethod.Name
		rule.BindName = "foo"
		rule.BindType = structs.BindingRuleBindTypeService
		rule.Namespace = "foo"
	})
	require.NoError(t, err)

	alphaRule, err := upsertTestCustomizedBindingRule(s.codec, TestDefaultInitialManagementToken, "dc1", func(rule *structs.ACLBindingRule) {
		rule.AuthMethod = alphaMethod.Name
		rule.BindName = "alpha"
		rule.BindType = structs.BindingRuleBindTypeService
		rule.Partition = "alpha"
	})
	require.NoError(t, err)

	fooRule2, err := upsertTestCustomizedBindingRule(s.codec, TestDefaultInitialManagementToken, "dc1", func(rule *structs.ACLBindingRule) {
		rule.AuthMethod = fooMethod.Name
		rule.BindName = "foo"
		rule.BindType = structs.BindingRuleBindTypeService
		rule.Namespace = "foo"
	})
	require.NoError(t, err)

	nsACLWrite, err := upsertDelegatedACLManagementToken(s.codec, TestDefaultInitialManagementToken, "dc1")
	require.NoError(t, err)

	t.Run("permission-denied", func(t *testing.T) {
		req := structs.ACLBindingRuleDeleteRequest{
			Datacenter:     "dc1",
			WriteRequest:   structs.WriteRequest{Token: writeTokenMap["default"]["bar"].SecretID},
			BindingRuleID:  fooRule.ID,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		}

		resp := false

		err := msgpackrpc.CallWithCodec(s.codec, "ACL.BindingRuleDelete", &req, &resp)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Permission denied")
	})

	t.Run("rule-not-in-ns", func(t *testing.T) {
		req := structs.ACLBindingRuleDeleteRequest{
			Datacenter:     "dc1",
			WriteRequest:   structs.WriteRequest{Token: writeTokenMap["default"]["bar"].SecretID},
			BindingRuleID:  fooRule.ID,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "bar"},
		}

		resp := false

		err := msgpackrpc.CallWithCodec(s.codec, "ACL.BindingRuleDelete", &req, &resp)
		require.Error(t, err)
		require.ErrorContains(t, err, "binding rule not found in namespace bar: ACL not found")
		require.False(t, resp)

		getReq := structs.ACLBindingRuleGetRequest{
			Datacenter:     "dc1",
			BindingRuleID:  fooRule.ID,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			QueryOptions:   structs.QueryOptions{Token: writeTokenMap["default"]["foo"].SecretID},
		}

		getResp := structs.ACLBindingRuleResponse{}

		require.NoError(t, msgpackrpc.CallWithCodec(s.codec, "ACL.BindingRuleRead", &getReq, &getResp))
		require.NotNil(t, getResp.BindingRule)
	})

	t.Run("rule-not-in-partition", func(t *testing.T) {

		test := func(partition string, namespace string, rule *structs.ACLBindingRule) {
			req := structs.ACLBindingRuleDeleteRequest{
				Datacenter:     "dc1",
				BindingRuleID:  rule.ID,
				EnterpriseMeta: acl.EnterpriseMeta{Partition: rule.Partition, Namespace: rule.Namespace},
				WriteRequest:   structs.WriteRequest{Token: writeTokenMap[partition][namespace].SecretID},
			}

			var resp string

			// TODO we return permission denied across partitions, but nil across namespaces.
			err := msgpackrpc.CallWithCodec(s.codec, "ACL.BindingRuleDelete", &req, &resp)
			require.Error(t, err)
			require.Contains(t, err.Error(), "Permission denied")
			require.Empty(t, resp)

			// verify it is still there:
			getReq := structs.ACLBindingRuleGetRequest{
				Datacenter:     "dc1",
				BindingRuleID:  rule.ID,
				EnterpriseMeta: acl.EnterpriseMeta{Partition: rule.Partition, Namespace: rule.Namespace},
				QueryOptions:   structs.QueryOptions{Token: writeTokenMap[rule.Partition][rule.Namespace].SecretID},
			}

			getResp := structs.ACLBindingRuleResponse{}

			require.NoError(t, msgpackrpc.CallWithCodec(s.codec, "ACL.BindingRuleRead", &getReq, &getResp))
			require.NotNil(t, getResp.BindingRule)
		}

		test("alpha", "foo", fooRule)
		test("default", "foo", alphaRule)
	})

	t.Run("success", func(t *testing.T) {
		testDelete := func(rule *structs.ACLBindingRule) {
			ap := rule.Partition
			ns := rule.Namespace

			req := structs.ACLBindingRuleDeleteRequest{
				Datacenter:     "dc1",
				BindingRuleID:  rule.ID,
				EnterpriseMeta: acl.EnterpriseMeta{Partition: ap, Namespace: ns},
				WriteRequest:   structs.WriteRequest{Token: writeTokenMap[ap][ns].SecretID},
			}

			resp := false

			err := msgpackrpc.CallWithCodec(s.codec, "ACL.BindingRuleDelete", &req, &resp)
			require.NoError(t, err)
			require.True(t, resp)

			getReq := structs.ACLBindingRuleGetRequest{
				Datacenter:     "dc1",
				BindingRuleID:  rule.ID,
				EnterpriseMeta: acl.EnterpriseMeta{Partition: ap, Namespace: ns},
				QueryOptions:   structs.QueryOptions{Token: writeTokenMap[ap][ns].SecretID},
			}

			getResp := structs.ACLBindingRuleResponse{}

			require.NoError(t, msgpackrpc.CallWithCodec(s.codec, "ACL.BindingRuleRead", &getReq, &getResp))
			require.Nil(t, getResp.BindingRule)
		}
		testDelete(fooRule)
		testDelete(alphaRule)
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
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			QueryOptions:   structs.QueryOptions{Token: writeTokenMap["default"]["foo"].SecretID},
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
	makePartitionMatrix(t, s, testPartitions(), testNamespaces())

	fooMethod, err := upsertTestCustomizedAuthMethod(s.codec, TestDefaultInitialManagementToken, "dc1", func(method *structs.ACLAuthMethod) {
		method.Namespace = "foo"
	})
	require.NoError(t, err)

	barMethod, err := upsertTestCustomizedAuthMethod(s.codec, TestDefaultInitialManagementToken, "dc1", func(method *structs.ACLAuthMethod) {
		method.Namespace = "bar"
	})
	require.NoError(t, err)

	alphaMethod, err := upsertTestCustomizedAuthMethod(s.codec, TestDefaultInitialManagementToken, "dc1", func(method *structs.ACLAuthMethod) {
		method.Partition = "alpha"
	})
	require.NoError(t, err)

	_, err = upsertTestCustomizedBindingRule(s.codec, TestDefaultInitialManagementToken, "dc1", func(rule *structs.ACLBindingRule) {
		rule.AuthMethod = fooMethod.Name
		rule.BindName = "foo"
		rule.BindType = structs.BindingRuleBindTypeService
		rule.Namespace = "foo"
	})
	require.NoError(t, err)

	_, err = upsertTestCustomizedBindingRule(s.codec, TestDefaultInitialManagementToken, "dc1", func(rule *structs.ACLBindingRule) {
		rule.AuthMethod = barMethod.Name
		rule.BindName = "bar"
		rule.BindType = structs.BindingRuleBindTypeService
		rule.Namespace = "bar"
	})
	require.NoError(t, err)

	_, err = upsertTestCustomizedBindingRule(s.codec, TestDefaultInitialManagementToken, "dc1", func(rule *structs.ACLBindingRule) {
		rule.AuthMethod = alphaMethod.Name
		rule.BindName = "alpha"
		rule.BindType = structs.BindingRuleBindTypeService
		rule.Partition = "alpha"
	})
	require.NoError(t, err)

	fooACLRead, err := upsertTestTokenWithPolicyRules(s.codec, TestDefaultInitialManagementToken, "dc1", `namespace "foo" { acl = "read" }`)
	require.NoError(t, err)

	nsACLWrite, err := upsertDelegatedACLManagementToken(s.codec, TestDefaultInitialManagementToken, "dc1")
	require.NoError(t, err)

	alphaReadWildcardToken, err := upsertTestTokenWithPolicyRulesInEntMeta(s.codec, TestDefaultInitialManagementToken,
		"dc1",
		makeACLRule("alpha", "*", "acl", "read"),
		&acl.EnterpriseMeta{Partition: "alpha", Namespace: "default"},
	)
	require.NoError(t, err)

	alphaFooReadToken, err := upsertTestTokenWithPolicyRulesInEntMeta(s.codec, TestDefaultInitialManagementToken,
		"dc1",
		makeACLRule("alpha", "foo", "acl", "read"),
		&acl.EnterpriseMeta{Partition: "alpha", Namespace: "default"},
	)

	t.Run("wildcard", func(t *testing.T) {
		req := structs.ACLBindingRuleListRequest{
			Datacenter:     "dc1",
			QueryOptions:   structs.QueryOptions{Token: TestDefaultInitialManagementToken},
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "*"},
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
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "*"},
		}

		resp := structs.ACLBindingRuleListResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.BindingRuleList", &req, &resp)
		require.NoError(t, err)
		// just the one we have permissions to see
		require.Len(t, resp.BindingRules, 1)
	})

	t.Run("acl-filtered partition", func(t *testing.T) {
		req := structs.ACLBindingRuleListRequest{
			Datacenter:     "dc1",
			QueryOptions:   structs.QueryOptions{Token: alphaFooReadToken.SecretID},
			EnterpriseMeta: acl.EnterpriseMeta{Partition: "alpha", Namespace: "*"},
		}

		resp := structs.ACLBindingRuleListResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.BindingRuleList", &req, &resp)
		require.NoError(t, err)
		// just the one we have permissions to see
		require.Len(t, resp.BindingRules, 0)
	})

	t.Run("user-filtered", func(t *testing.T) {
		req := structs.ACLBindingRuleListRequest{
			Datacenter:     "dc1",
			QueryOptions:   structs.QueryOptions{Token: TestDefaultInitialManagementToken},
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "FoO"},
		}

		resp := structs.ACLBindingRuleListResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.BindingRuleList", &req, &resp)
		require.NoError(t, err)
		// just the one from the target namespace
		require.Len(t, resp.BindingRules, 1)
	})

	t.Run("user-filtered partition", func(t *testing.T) {
		req := structs.ACLBindingRuleListRequest{
			Datacenter:     "dc1",
			QueryOptions:   structs.QueryOptions{Token: alphaReadWildcardToken.SecretID},
			EnterpriseMeta: acl.EnterpriseMeta{Partition: "alpha", Namespace: "FOO"},
		}

		resp := structs.ACLBindingRuleListResponse{}

		err = msgpackrpc.CallWithCodec(s.codec, "ACL.BindingRuleList", &req, &resp)
		require.NoError(t, err)
		// just the one from the target namespace
		require.Len(t, resp.BindingRules, 0)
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

	fooMethod, err := upsertTestCustomizedAuthMethod(s.codec, TestDefaultInitialManagementToken, "dc1", func(method *structs.ACLAuthMethod) {
		method.Namespace = "foo"
		method.Config = map[string]interface{}{
			"SessionID": testSessionID,
		}
	})
	require.NoError(t, err)

	_, err = upsertTestCustomizedBindingRule(s.codec, TestDefaultInitialManagementToken, "dc1", func(rule *structs.ACLBindingRule) {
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
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foO"},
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
		QueryOptions:   structs.QueryOptions{Token: TestDefaultInitialManagementToken},
		EnterpriseMeta: acl.EnterpriseMeta{Namespace: "fOo"},
	}

	resp := structs.ACLTokenResponse{}

	err = msgpackrpc.CallWithCodec(s.codec, "ACL.TokenRead", &req, &resp)
	require.Error(t, err)
	require.ErrorContains(t, err, "token not found in namespace foo: ACL not found")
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

	fooMethod, err := upsertTestCustomizedAuthMethod(s.codec, TestDefaultInitialManagementToken, "dc1", func(method *structs.ACLAuthMethod) {
		method.Partition = partition
		method.Namespace = "foo"
		method.Config = map[string]interface{}{
			"SessionID": testSessionID,
			// should still not map the namespace though since the auth method is not in the default namespace.
			"MapNamespace": true,
		}
	})
	require.NoError(t, err)

	defaultMethod, err := upsertTestCustomizedAuthMethod(s.codec, TestDefaultInitialManagementToken, "dc1", func(method *structs.ACLAuthMethod) {
		method.Partition = partition
		method.Namespace = "default"
		method.Config = map[string]interface{}{
			"SessionID":    testSessionID,
			"MapNamespace": true,
		}
	})
	require.NoError(t, err)

	_, err = upsertTestCustomizedBindingRule(s.codec, TestDefaultInitialManagementToken, "dc1", func(rule *structs.ACLBindingRule) {
		rule.AuthMethod = fooMethod.Name
		rule.BindType = structs.BindingRuleBindTypeService
		rule.BindName = "web"
		rule.Partition = partition
		rule.Namespace = "foo"
	})
	require.NoError(t, err)

	_, err = upsertTestCustomizedRole(s.codec, TestDefaultInitialManagementToken, "dc1", func(role *structs.ACLRole) {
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

	_, err = upsertTestCustomizedBindingRule(s.codec, TestDefaultInitialManagementToken, "dc1", func(rule *structs.ACLBindingRule) {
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
			EnterpriseMeta: acl.EnterpriseMeta{Partition: partition, Namespace: "foO"},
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
			EnterpriseMeta: acl.EnterpriseMeta{Partition: partition, Namespace: "default"},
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

	_, err := upsertTestCustomizedAuthMethod(s.codec, TestDefaultInitialManagementToken, "dc1", func(method *structs.ACLAuthMethod) {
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

	defaultMethod, err := upsertTestCustomizedAuthMethod(s.codec, TestDefaultInitialManagementToken, "dc1", func(method *structs.ACLAuthMethod) {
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

	_, err = upsertTestCustomizedRole(s.codec, TestDefaultInitialManagementToken, "dc1", func(role *structs.ACLRole) {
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

	_, err = upsertTestCustomizedBindingRule(s.codec, TestDefaultInitialManagementToken, "dc1", func(rule *structs.ACLBindingRule) {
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
			EnterpriseMeta: acl.EnterpriseMeta{Partition: partition, Namespace: "default"},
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

	policy, err := upsertTestPolicyWithRules(codec, TestDefaultInitialManagementToken, "dc1", `namespace_prefix "" { service_prefix "" { policy = "read" } node_prefix "" { policy = "read" } }`)
	require.NoError(t, err)

	_, err = upsertTestCustomizedNamespace(codec, TestDefaultInitialManagementToken, "dc1", "foo", func(ns *pbnamespace.Namespace) {
		ns.ACLs = &pbnamespace.NamespaceACLConfig{
			PolicyDefaults: []*pbacl.ACLLink{
				{ID: policy.ID},
			},
		}
	})
	require.NoError(t, err)

	fooPolicy, err := upsertTestCustomizedPolicy(codec, TestDefaultInitialManagementToken, "dc1", func(p *structs.ACLPolicy) {
		p.Namespace = "foo"
		p.Rules = `service_prefix "" { policy = "write" } node_prefix "" { policy = "read" }`
	})
	require.NoError(t, err)

	// this token is linked to the namespace-management policy but will also have the default policy applied
	fooToken, err := upsertTestToken(codec, TestDefaultInitialManagementToken, "dc1", func(t *structs.ACLToken) {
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

	policy, err := upsertTestPolicyWithRules(codec, TestDefaultInitialManagementToken, "dc1", `namespace_prefix "" { service_prefix "" { policy = "read" } node_prefix "" { policy = "read" } }`)
	require.NoError(t, err)

	role, err := upsertTestCustomizedRole(codec, TestDefaultInitialManagementToken, "dc1", func(r *structs.ACLRole) {
		r.Policies = []structs.ACLRolePolicyLink{
			{
				ID: policy.ID,
			},
		}
	})
	require.NoError(t, err)

	_, err = upsertTestCustomizedNamespace(codec, TestDefaultInitialManagementToken, "dc1", "foo", func(ns *pbnamespace.Namespace) {
		ns.ACLs = &pbnamespace.NamespaceACLConfig{
			RoleDefaults: []*pbacl.ACLLink{
				{ID: role.ID},
			},
		}
	})
	require.NoError(t, err)

	fooRole, err := upsertTestCustomizedRole(codec, TestDefaultInitialManagementToken, "dc1", func(r *structs.ACLRole) {
		r.Namespace = "foo"
		r.ServiceIdentities = []*structs.ACLServiceIdentity{
			{
				ServiceName: "web",
			},
		}
	})
	require.NoError(t, err)

	// this token is linked to the namespace-management policy but will also have the default policy applied
	fooToken, err := upsertTestToken(codec, TestDefaultInitialManagementToken, "dc1", func(t *structs.ACLToken) {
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
		c.ACLInitialManagementToken = "root"
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")

	acl1 := ACL{srv: s1}

	// spin up a fake oidc server
	oidcServer := oidcauthtest.Start(t)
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

				err := acl1.OIDCAuthURL(&req, &resp)

				// Since the auth method type makes no sense we early fail before
				// touching go-sso
				require.Equal(t, acl.ErrNotFound, err)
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

				err := acl1.OIDCCallback(&req, &resp)

				// Since the auth method type makes no sense we early fail before
				// touching go-sso
				require.Equal(t, acl.ErrNotFound, err)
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
		c.ACLInitialManagementToken = "root"
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")
	waitForLeaderEstablishment(t, s1)

	_, err := upsertTestCustomizedNamespace(codec, "root", "dc1", "foo", nil)
	require.NoError(t, err)

	acl1 := ACL{srv: s1}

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
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		},
		Datacenter: "dc1",
	}
	resp := structs.ACLToken{}
	err = acl1.Login(&req, &resp)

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
		c.ACLInitialManagementToken = "root"
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")
	waitForLeaderEstablishment(t, s1)

	_, err := upsertTestCustomizedNamespace(codec, "root", "dc1", "foo", nil)
	require.NoError(t, err)

	acl1 := ACL{srv: s1}

	fooMeta := acl.EnterpriseMeta{Namespace: "foo"}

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

		require.NoError(t, acl1.OIDCAuthURL(&req, &resp))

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

		err := acl1.OIDCAuthURL(&req, &resp)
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

		err := acl1.OIDCAuthURL(&req, &resp)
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
		c.ACLInitialManagementToken = "root"
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")
	waitForLeaderEstablishment(t, s1)

	s1.fsm.State().PartitionWrite(1, &pbpartition.Partition{Name: "team-foo"})
	_, err := upsertTestCustomizedNamespaceInPartition(codec, "root", "dc1", "foo", "team-foo", nil)
	require.NoError(t, err)

	acl1 := ACL{srv: s1}

	fooMeta := acl.EnterpriseMeta{Namespace: "foo", Partition: "team-foo"}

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

		require.NoError(t, acl1.OIDCAuthURL(&req, &resp))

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

		err := acl1.OIDCAuthURL(&req, &resp)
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

		err := acl1.OIDCAuthURL(&req, &resp)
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
		c.ACLInitialManagementToken = "root"
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")
	waitForLeaderEstablishment(t, s1)

	_, err := upsertTestCustomizedNamespace(codec, "root", "dc1", "foo", nil)
	require.NoError(t, err)

	acl1 := ACL{srv: s1}

	fooMeta := acl.EnterpriseMeta{Namespace: "foo"}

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

		require.NoError(t, acl1.OIDCAuthURL(&req, &resp))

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

		require.NoError(t, acl1.OIDCCallback(&req2, &resp2))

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

		require.NoError(t, acl1.OIDCAuthURL(&req, &resp))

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

		testutil.RequireErrorContains(t, acl1.OIDCCallback(&req2, &resp2), "Permission denied")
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
		c.ACLInitialManagementToken = "root"
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")
	waitForLeaderEstablishment(t, s1)
	s1.fsm.State().PartitionWrite(1, &pbpartition.Partition{Name: "team-foo"})
	_, err := upsertTestCustomizedNamespaceInPartition(codec, "root", "dc1", "foo", "team-foo", nil)
	require.NoError(t, err)

	acl1 := ACL{srv: s1}

	fooMeta := acl.EnterpriseMeta{Namespace: "foo", Partition: "team-foo"}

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

		require.NoError(t, acl1.OIDCAuthURL(&req, &resp))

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

		require.NoError(t, acl1.OIDCCallback(&req2, &resp2))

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

		require.NoError(t, acl1.OIDCAuthURL(&req, &resp))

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

		testutil.RequireErrorContains(t, acl1.OIDCCallback(&req2, &resp2), "Permission denied")
	})
}

func setupOIDC(t *testing.T, codec rpc.ClientCodec, initialManagementToken string, datacenter string) (*structs.ACLAuthMethod, *oidcauthtest.Server) {
	return setupOIDCInPartition(t, codec, initialManagementToken, datacenter, "")
}

func setupOIDCInPartition(t *testing.T, codec rpc.ClientCodec, initialManagementToken string, datacenter string, partition string) (*structs.ACLAuthMethod, *oidcauthtest.Server) {
	// spin up a fake oidc server
	oidcServer := oidcauthtest.Start(t)
	oidcServer.SetClientCreds("abc", "def")

	fooMeta := acl.EnterpriseMeta{Namespace: "foo", Partition: partition}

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
