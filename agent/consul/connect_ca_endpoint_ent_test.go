//go:build consulent
// +build consulent

package consul

import (
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	msgpackrpc "github.com/hashicorp/consul-net-rpc/net-rpc-msgpackrpc"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/connect"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/pbcommongogo"
	"github.com/hashicorp/consul/proto/pbpartition"
)

func TestConnectCASign_AgentPartition(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	dir, srv, codec := testACLServerWithConfig(t, nil, false)
	defer os.RemoveAll(dir)
	defer srv.Shutdown()
	defer codec.Close()
	waitForLeaderEstablishment(t, srv)

	defaultBadToken := generateUUID()
	defaultGoodToken := generateUUID()
	eastToken := generateUUID()

	// Setup:
	// - "East" partition
	// - Two tokens: one with NodeWrite in the East partition, and another for the same name in the West partition
	{
		// Create an "East" partition
		req := pbpartition.PartitionWriteRequest{
			Partition: pbpartition.Partition{
				Name: "east",
			},
			WriteRequest: pbcommongogo.WriteRequest{Token: testNamespaceRootToken},
		}
		respRaw, err := srv.raftApplyProtobuf(structs.PartitionWriteRequestType, &req)
		require.NoError(t, err)
		require.Nil(t, respRaw)

		defaultBadPolicy := generateUUID()
		defaultGoodPolicy := generateUUID()
		eastPolicy := generateUUID()

		// Inject policies into two partitions
		policyReq := structs.ACLPolicyBatchSetRequest{
			Policies: structs.ACLPolicies{
				&structs.ACLPolicy{
					ID:             defaultBadPolicy,
					Name:           "default node policy",
					Rules:          `node "windows-ME" { policy = "write" }`,
					EnterpriseMeta: structs.EnterpriseMeta{Partition: acl.DefaultPartitionName, Namespace: acl.DefaultNamespaceName},
				},
				&structs.ACLPolicy{
					ID:             defaultGoodPolicy,
					Name:           "default node policy with east permissions",
					Rules:          `partition "east" { node "windows-ME" { policy = "write" } }`,
					EnterpriseMeta: structs.EnterpriseMeta{Partition: acl.DefaultPartitionName, Namespace: acl.DefaultNamespaceName},
				},
				&structs.ACLPolicy{
					ID:             eastPolicy,
					Name:           "east node policy",
					Rules:          `node "windows-ME" { policy = "write" }`,
					EnterpriseMeta: structs.EnterpriseMeta{Partition: "east", Namespace: acl.DefaultNamespaceName},
				},
			},
		}
		respRaw, err = srv.raftApplyMsgpack(structs.ACLPolicySetRequestType, &policyReq)
		require.NoError(t, err)
		require.Nil(t, respRaw)

		// Inject tokens into two partitions
		tokenReq := structs.ACLTokenBatchSetRequest{
			Tokens: structs.ACLTokens{
				&structs.ACLToken{
					SecretID:       defaultBadToken,
					AccessorID:     generateUUID(),
					Description:    "default node token",
					Policies:       []structs.ACLTokenPolicyLink{{ID: defaultBadPolicy}},
					EnterpriseMeta: structs.EnterpriseMeta{Partition: acl.DefaultPartitionName, Namespace: acl.DefaultNamespaceName},
				},
				&structs.ACLToken{
					SecretID:       defaultGoodToken,
					AccessorID:     generateUUID(),
					Description:    "default node token with east permissions",
					Policies:       []structs.ACLTokenPolicyLink{{ID: defaultGoodPolicy}},
					EnterpriseMeta: structs.EnterpriseMeta{Partition: acl.DefaultPartitionName, Namespace: acl.DefaultNamespaceName},
				},
				&structs.ACLToken{
					SecretID:       eastToken,
					AccessorID:     generateUUID(),
					Description:    "east node token",
					Policies:       []structs.ACLTokenPolicyLink{{ID: eastPolicy}},
					EnterpriseMeta: structs.EnterpriseMeta{Partition: "east", Namespace: acl.DefaultNamespaceName},
				},
			},
		}
		respRaw, err = srv.raftApplyMsgpack(structs.ACLTokenSetRequestType, &tokenReq)
		require.NoError(t, err)
		require.Nil(t, respRaw)
	}

	testID := connect.SpiffeIDAgent{
		// Only the token in the east partition will be able to request a leaf cert
		Partition:  "east",
		Host:       connect.TestClusterID + ".consul",
		Datacenter: "us",
		Agent:      "windows-ME",
	}
	csr, _ := connect.TestCSR(t, testID)

	type testCase struct {
		name                 string
		token                string
		wantPermissionDenied bool
	}

	run := func(t *testing.T, tc testCase) {
		args := &structs.CASignRequest{
			Datacenter:   "dc1",
			CSR:          csr,
			WriteRequest: structs.WriteRequest{Token: tc.token},
		}
		var reply structs.IssuedCert
		err := msgpackrpc.CallWithCodec(codec, "ConnectCA.Sign", args, &reply)
		if tc.wantPermissionDenied {
			require.True(t, acl.IsErrPermissionDenied(err))
			return
		}
		require.NoError(t, err)

		require.Equal(t, testID.Agent, reply.Agent)
		require.Equal(t, testID.URI().String(), reply.AgentURI)
		require.Equal(t, *testID.GetEnterpriseMeta(), reply.EnterpriseMeta)
	}

	cases := []testCase{
		{
			name:                 "token in agent partition",
			token:                eastToken,
			wantPermissionDenied: false,
		},
		{
			name:                 "token in different partition",
			token:                defaultBadToken,
			wantPermissionDenied: true,
		},
		{
			name:                 "token with cross-partition permissions",
			token:                defaultGoodToken,
			wantPermissionDenied: false,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			run(t, c)
		})
	}

}

func TestConnectCASignValidation_Enterprise(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	_, srv, codec := testACLServerWithConfig(t, nil, false)
	waitForLeaderEstablishment(t, srv)

	err := upsertTestNamespace(codec, TestDefaultInitialManagementToken, "dc1", "foo", nil)
	require.NoError(t, err)
	err = upsertTestNamespace(codec, TestDefaultInitialManagementToken, "dc1", "bar", nil)
	require.NoError(t, err)

	token, err := upsertTestNamespacedTokenWithPolicyRules(codec, TestDefaultInitialManagementToken, "dc1", "foo", `service "web" { policy = "write" }`)
	require.NoError(t, err)

	testFooWebID := connect.TestSpiffeIDService(t, "web")
	testFooWebID.Namespace = "foo"

	testBarWebID := connect.TestSpiffeIDService(t, "web")
	testBarWebID.Namespace = "bar"

	tests := []struct {
		name    string
		id      connect.CertURI
		wantErr string
	}{
		{
			name:    "correct namespace",
			id:      testFooWebID,
			wantErr: "",
		},
		{
			name:    "wrong namespace",
			id:      testBarWebID,
			wantErr: "Permission denied",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			csr, _ := connect.TestCSR(t, tt.id)
			args := &structs.CASignRequest{
				Datacenter:   "dc1",
				CSR:          csr,
				WriteRequest: structs.WriteRequest{Token: token.SecretID},
			}
			var reply structs.IssuedCert
			err := msgpackrpc.CallWithCodec(codec, "ConnectCA.Sign", args, &reply)
			if tt.wantErr == "" {
				require.NoError(t, err)
				// No other validation that is handled in different tests
			} else {
				require.Error(t, err)
				require.Contains(t, err.Error(), tt.wantErr)
			}
		})
	}
}
