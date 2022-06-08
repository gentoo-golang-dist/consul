//go:build consulent
// +build consulent

// In general testing these license RPCs is quite difficult because we
// don't generally know what license the tests will be executing with.
// If/when things are structured a bit differently to use more interfaces
// allowing us to mock licenses then testing these endpoints can be
// more comprehensive.

package consul

import (
	"testing"

	msgpackrpc "github.com/hashicorp/consul-net-rpc/net-rpc-msgpackrpc"
	"github.com/stretchr/testify/require"
	"gotest.tools/v3/env"

	"github.com/hashicorp/consul/agent/licensemanager"
	"github.com/hashicorp/consul/agent/structs"
)

func TestLicenseGetSigned_ACLsDisabled(t *testing.T) {
	_, srv := testServerWithConfig(t)
	codec := rpcClient(t, srv)
	t.Cleanup(func() { codec.Close() })

	waitForLeaderEstablishment(t, srv)

	args := structs.LicenseGetRequest{
		Datacenter: "dc1",
	}

	var reply structs.StoredLicense
	err := msgpackrpc.CallWithCodec(codec, "Operator.LicenseGetSigned", &args, &reply)
	require.Error(t, err)
	require.Contains(t, err.Error(), "ACL support disabled")
}

func TestLicenseGetSigned_AnonToken(t *testing.T) {
	_, srv, codec := testACLServerWithConfig(t, nil, false)

	waitForLeaderEstablishment(t, srv)

	args := structs.LicenseGetRequest{
		Datacenter: "dc1",
	}

	var reply structs.StoredLicense
	err := msgpackrpc.CallWithCodec(codec, "Operator.LicenseGetSigned", &args, &reply)
	require.Error(t, err)
	require.Contains(t, err.Error(), "Permission denied: usage of the Operator.LicenseGetSigned RPC requires a non-anonymous valid ACL token")
}

func TestLicenseGetSigned_ValidToken(t *testing.T) {
	_, srv, codec := testACLServerWithConfig(t, nil, false)

	waitForLeaderEstablishment(t, srv)

	// create a test token. This token does not have any policies
	// roles, service identities or node identities. In effect it
	// has no permissions but does have a valid identity within
	// our ACL system which should be enough to grant access
	// to the API to retrieve the signed license.
	tok, err := upsertTestToken(codec, TestDefaultInitialManagementToken, "dc1", nil)
	require.NoError(t, err)

	args := structs.LicenseGetRequest{
		Datacenter: "dc1",
		QueryOptions: structs.QueryOptions{
			Token: tok.SecretID,
		},
	}

	var reply structs.StoredLicense
	err = msgpackrpc.CallWithCodec(codec, "Operator.LicenseGetSigned", &args, &reply)
	require.NoError(t, err)
	require.NotEmpty(t, reply.Signed)
}

func TestLicenseGetSigned_Builtin(t *testing.T) {
	if !licensemanager.BuiltinLicense {
		t.Skip("test only applicable to builds with a builtin license")
	}

	// ensure that the test server comes up unlicensed
	env.Patch(t, "CONSUL_LICENSE", "")
	env.Patch(t, "CONSUL_LICENSE_PATH", "")

	_, srv, codec := testACLServerWithConfig(t, nil, false)

	waitForLeaderEstablishment(t, srv)

	args := structs.LicenseGetRequest{
		Datacenter: "dc1",
		QueryOptions: structs.QueryOptions{
			Token: TestDefaultInitialManagementToken,
		},
	}

	var reply structs.StoredLicense
	err := msgpackrpc.CallWithCodec(codec, "Operator.LicenseGetSigned", &args, &reply)
	require.NoError(t, err)
	require.Empty(t, reply.Signed)
	require.False(t, reply.Valid)
}
