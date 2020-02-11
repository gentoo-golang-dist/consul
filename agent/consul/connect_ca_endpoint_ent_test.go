// +build consulent

package consul

import (
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/agent/connect"
	"github.com/hashicorp/consul/agent/structs"
	msgpackrpc "github.com/hashicorp/net-rpc-msgpackrpc"
)

func TestConnectCASignValidation_Enterprise(t *testing.T) {
	t.Parallel()

	dir1, s1 := testACLServerWithConfig(t, nil, false)
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	waitForLeaderEstablishment(t, s1)

	_, err := upsertTestNamespace(codec, TestDefaultMasterToken, "dc1", "foo", nil)
	require.NoError(t, err)
	_, err = upsertTestNamespace(codec, TestDefaultMasterToken, "dc1", "bar", nil)
	require.NoError(t, err)

	token, err := upsertTestNamespacedTokenWithPolicyRules(codec, TestDefaultMasterToken, "dc1", "foo", `service "web" { policy = "write" }`)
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
