// +build consulent

package consul

import (
	"fmt"
	"os"
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/sdk/freeport"
	"github.com/hashicorp/consul/sdk/testutil/retry"
	"github.com/hashicorp/consul/testrpc"
	"github.com/hashicorp/consul/types"
)

func TestMSPTokenResolution(t *testing.T) {
	t.Parallel()

	_, s1, _ := testACLServerWithConfig(t, nil, false)
	waitForLeaderEstablishment(t, s1)

	tokens := []structs.ServiceProviderToken{
		{
			AccessorID: "first",
			SecretID:   "14ee403c-c2e3-476b-8a54-516ca0f0ec2b",
		},
		{
			AccessorID: "second",
			SecretID:   "b7e6fecf-9573-4209-aa76-e783fe3d9445",
		},
	}
	s1.tokens.UpdateServiceProviderTokens(tokens)

	identity, authz, err := s1.acls.ResolveTokenToIdentityAndAuthorizer(tokens[0].SecretID)
	require.NoError(t, err)
	require.NotNil(t, identity)
	require.NotNil(t, authz)

	if got := identity.SecretToken(); got != tokens[0].SecretID {
		t.Fatalf("expected token %q, got %q", tokens[0].SecretID, got)
	}

	want := tokens[0].AccessorID
	if got := identity.ID(); got != want {
		t.Fatalf("expected token %q, got %q", want, got)
	}

	if !reflect.DeepEqual(authz, acl.ManageAll()) {
		t.Fatalf("MSP token should resolve to manageAll static authorizer")
	}
}

func TestMSPTokenResolution_DefaultMeta(t *testing.T) {
	t.Parallel()

	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.ACLsEnabled = true
		c.ACLResolverSettings.ACLDefaultPolicy = "deny"
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()

	tokens := []structs.ServiceProviderToken{
		{
			AccessorID: "first",
			SecretID:   "14ee403c-c2e3-476b-8a54-516ca0f0ec2b",
		},
		{
			AccessorID: "second",
			SecretID:   "b7e6fecf-9573-4209-aa76-e783fe3d9445",
		},
	}
	s1.tokens.UpdateServiceProviderTokens(tokens)

	var authzContext acl.AuthorizerContext
	var entMeta structs.EnterpriseMeta

	authz, err := s1.ResolveTokenAndDefaultMeta(tokens[0].SecretID, &entMeta, &authzContext)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if entMeta.Namespace != "default" {
		t.Fatalf("expected default, got: %v", entMeta.Namespace)
	}

	if !reflect.DeepEqual(authz, acl.ManageAll()) {
		t.Fatalf("MSP token should resolve to manageAll static authorizer")
	}
}

func TestMSPTokenResolution_filterACL(t *testing.T) {
	t.Parallel()

	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.ACLsEnabled = true
		c.ACLResolverSettings.ACLDefaultPolicy = "deny"
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()

	tokens := []structs.ServiceProviderToken{
		{
			AccessorID: "first",
			SecretID:   "14ee403c-c2e3-476b-8a54-516ca0f0ec2b",
		},
	}
	s1.tokens.UpdateServiceProviderTokens(tokens)

	nodes := structs.IndexedNodes{
		Nodes: structs.Nodes{
			{
				ID:         types.NodeID("1"),
				Node:       "foo",
				Address:    "127.0.0.1",
				Datacenter: "dc1",
			},
		},
	}
	err := s1.filterACL(tokens[0].SecretID, &nodes)
	if acl.IsErrNotFound(err) {
		t.Fatalf("err: %v", err)
	}
	want := structs.IndexedNodes{
		Nodes: structs.Nodes{
			{
				ID:         types.NodeID("1"),
				Node:       "foo",
				Address:    "127.0.0.1",
				Datacenter: "dc1",
			},
		},
	}
	assert.Equal(t, want, nodes)
}

func TestResolveEnterpriseNamespace_Partitioned(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}
	maybeSkipEntTest(t)

	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.ACLsEnabled = true
		c.ACLResolverSettings.ACLDefaultPolicy = "deny"
		c.ACLMasterToken = testNamespaceRootToken
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")

	// Creating:
	// - Two partitions: east, west
	insertTestPartitions(t, s1)

	insertTestPartitionACLResources(t, s1)

	// Creating:
	// - Namespace "foo" in each partition that links to ambiguously named roles and policies
	insertTestPartitionedNamespaces(t, codec)

	metas := []structs.EnterpriseMeta{
		structs.NewEnterpriseMetaWithPartition("west", "foo"),
		structs.NewEnterpriseMetaWithPartition("east", "foo"),
	}

	// Verify that resolved namespace is in the expected partition
	for _, meta := range metas {
		resolved, ns, err := s1.ResolveEnterpriseNamespace(&meta)
		require.NoError(t, err)
		require.True(t, resolved)
		require.Equal(t, meta.Namespace, ns.Name)
		require.Equal(t, meta.Partition, ns.Partition)
		require.Equal(t, fmt.Sprintf("%s foo", meta.Partition), ns.Description)
	}
}

func TestValidateEnterpriseToken_ACLsDisabled(t *testing.T) {
	t.Parallel()

	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.ACLsEnabled = false
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()

	tokens := []structs.ServiceProviderToken{
		{
			AccessorID: "first",
			SecretID:   "14ee403c-c2e3-476b-8a54-516ca0f0ec2b",
		},
		{
			AccessorID: "second",
			SecretID:   "b7e6fecf-9573-4209-aa76-e783fe3d9445",
		},
	}
	s1.tokens.UpdateServiceProviderTokens(tokens)

	identity, _, err := s1.acls.ResolveTokenToIdentityAndAuthorizer("fake-token")
	require.NoError(t, err)

	if err := s1.validateEnterpriseToken(identity); err != nil {
		t.Fatalf("validation should pass regardless of token if ACLs are disabled")
	}
}

func TestValidateEnterpriseToken_ACLsEnabled(t *testing.T) {
	t.Parallel()

	_, s1, _ := testACLServerWithConfig(t, nil, false)
	waitForLeaderEstablishment(t, s1)

	tokens := []structs.ServiceProviderToken{
		{
			AccessorID: "first",
			SecretID:   "14ee403c-c2e3-476b-8a54-516ca0f0ec2b",
		},
		{
			AccessorID: "second",
			SecretID:   "b7e6fecf-9573-4209-aa76-e783fe3d9445",
		},
	}
	s1.tokens.UpdateServiceProviderTokens(tokens)

	identity, _, err := s1.acls.ResolveTokenToIdentityAndAuthorizer(tokens[0].SecretID)
	require.NoError(t, err)
	if err := s1.validateEnterpriseToken(identity); err != nil {
		t.Fatalf("validation should pass, since MSP tokens are configured and one was provided")
	}

	identity, _, err = s1.acls.ResolveTokenToIdentityAndAuthorizer("bad token")
	require.Error(t, err)
	if err := s1.validateEnterpriseToken(identity); !acl.IsErrPermissionDenied(err) {
		t.Fatalf("MSP token must be provided if they are configured in token store")
	}

	identity, _, err = s1.acls.ResolveTokenToIdentityAndAuthorizer(TestDefaultMasterToken)
	require.NoError(t, err)
	if err := s1.validateEnterpriseToken(identity); !acl.IsErrPermissionDenied(err) {
		t.Fatalf("MSP token must be provided if they are configured in token store")
	}

	// Delete MSP tokens
	s1.tokens.UpdateServiceProviderTokens(nil)
	identity, _, err = s1.acls.ResolveTokenToIdentityAndAuthorizer(TestDefaultMasterToken)
	require.NoError(t, err)
	if err := s1.validateEnterpriseToken(identity); err != nil {
		t.Fatalf("master token identity should be allowed if no MSP tokens are configured")
	}
}

func TestSegment_UpdateACLAdvertisement(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	segPort := freeport.MustTake(1)
	defer freeport.Return(segPort)

	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.ACLsEnabled = true
		c.ACLMasterToken = "root"
		c.Segments = []NetworkSegment{
			makeSegment("alpha", segPort[0]),
		}
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")

	// Join a client.
	dir2, c1 := testClientWithConfig(t, func(conf *Config) {
		conf.ACLsEnabled = true
		conf.ACLMasterToken = "root"
		conf.Segment = "alpha"
	})
	defer os.RemoveAll(dir2)
	defer c1.Shutdown()
	_, err := c1.JoinLAN([]string{s1.LANSegmentAddr("alpha")})
	require.NoError(t, err)

	// Make sure the client gets registered.
	retry.Run(t, func(r *retry.R) {
		_, node, err := s1.fsm.State().GetNode(c1.config.NodeName, c1.config.AgentEnterpriseMeta())
		require.NoError(r, err)
		require.NotNil(r, node)
	})

	// Make sure the acl mode is correctly set on both nodes in the segment serf.
	retry.Run(t, func(r *retry.R) {
		segmentSerf, ok := s1.segmentLAN["alpha"]
		require.True(r, ok)
		require.Equal(r, string(structs.ACLModeEnabled), segmentSerf.LocalMember().Tags["acls"])
		require.Equal(r, string(structs.ACLModeEnabled), c1.serf.LocalMember().Tags["acls"])
	})
}
