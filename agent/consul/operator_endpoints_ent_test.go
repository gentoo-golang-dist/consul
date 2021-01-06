// +build consulent

package consul

import (
	"os"
	"testing"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/api"
	msgpackrpc "github.com/hashicorp/net-rpc-msgpackrpc"

	"github.com/hashicorp/consul/testrpc"
)

func TestMSPToken_AutopilotEndpoints(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.ACLsEnabled = true
		c.ACLMasterToken = "root"
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()

	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")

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

	t.Run("get autopilot config", func(t *testing.T) {
		// Request with non-MSP token
		arg := structs.DCSpecificRequest{
			Datacenter:   "dc1",
			QueryOptions: structs.QueryOptions{Token: "root"},
		}
		var out structs.AutopilotConfig

		err := msgpackrpc.CallWithCodec(codec, "Operator.AutopilotGetConfiguration", &arg, &out)
		if !acl.IsErrPermissionDenied(err) {
			t.Fatalf("should not succeed without MSP token")
		}

		// Try again with valid token
		arg.Token = tokens[1].SecretID
		err = msgpackrpc.CallWithCodec(codec, "Operator.AutopilotGetConfiguration", &arg, &out)
		if acl.IsErrPermissionDenied(err) {
			t.Fatalf("should succeed with MSP token: %v", err)
		}
	})

	t.Run("put autopilot config", func(t *testing.T) {
		// Request with non-MSP token
		arg := structs.AutopilotSetConfigRequest{
			Datacenter:   "dc1",
			WriteRequest: structs.WriteRequest{Token: "root"},
		}
		var out bool

		err := msgpackrpc.CallWithCodec(codec, "Operator.AutopilotSetConfiguration", &arg, &out)
		if !acl.IsErrPermissionDenied(err) {
			t.Fatalf("should not succeed without MSP token")
		}

		// Try again with valid token
		arg.Token = tokens[1].SecretID
		err = msgpackrpc.CallWithCodec(codec, "Operator.AutopilotSetConfiguration", &arg, &out)
		if acl.IsErrPermissionDenied(err) {
			t.Fatalf("should succeed with MSP token: %v", err)
		}
	})

	t.Run("get autopilot health", func(t *testing.T) {
		// Request with non-MSP token
		arg := structs.DCSpecificRequest{
			Datacenter:   "dc1",
			QueryOptions: structs.QueryOptions{Token: "root"},
		}
		var out structs.AutopilotHealthReply

		err := msgpackrpc.CallWithCodec(codec, "Operator.ServerHealth", &arg, &out)
		if !acl.IsErrPermissionDenied(err) {
			t.Fatalf("should not succeed without MSP token")
		}

		// Try again with valid token
		arg.Token = tokens[1].SecretID
		err = msgpackrpc.CallWithCodec(codec, "Operator.ServerHealth", &arg, &out)
		if acl.IsErrPermissionDenied(err) {
			t.Fatalf("should succeed with MSP token: %v", err)
		}
	})
}

func TestMSPToken_KeyringEndpoints(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.ACLsEnabled = true
		c.ACLMasterToken = "root"
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()

	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")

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

	arg := structs.KeyringRequest{
		Datacenter:   "dc1",
		QueryOptions: structs.QueryOptions{Token: "root"},
	}

	t.Run("keyring get", func(t *testing.T) {
		// Request with non-MSP token
		arg.Operation = structs.KeyringList
		arg.Token = "root"

		var out structs.KeyringResponses

		err := msgpackrpc.CallWithCodec(codec, "Internal.KeyringOperation", &arg, &out)
		if !acl.IsErrPermissionDenied(err) {
			t.Fatalf("should not succeed without MSP token")
		}

		// Try again with valid token
		arg.Token = tokens[1].SecretID
		err = msgpackrpc.CallWithCodec(codec, "Internal.KeyringOperation", &arg, &out)
		if acl.IsErrPermissionDenied(err) {
			t.Fatalf("should succeed with MSP token: %v", err)
		}
	})

	t.Run("keyring put", func(t *testing.T) {
		// Request with non-MSP token
		arg.Operation = structs.KeyringUse
		arg.Token = "root"

		var out structs.KeyringResponses

		err := msgpackrpc.CallWithCodec(codec, "Internal.KeyringOperation", &arg, &out)
		if !acl.IsErrPermissionDenied(err) {
			t.Fatalf("should not succeed without MSP token")
		}

		// Try again with valid token
		arg.Token = tokens[1].SecretID
		err = msgpackrpc.CallWithCodec(codec, "Internal.KeyringOperation", &arg, &out)
		if acl.IsErrPermissionDenied(err) {
			t.Fatalf("should succeed with MSP token: %v", err)
		}
	})

	t.Run("keyring post", func(t *testing.T) {
		// Request with non-MSP token
		arg.Operation = structs.KeyringInstall
		arg.Token = "root"

		var out structs.KeyringResponses

		err := msgpackrpc.CallWithCodec(codec, "Internal.KeyringOperation", &arg, &out)
		if !acl.IsErrPermissionDenied(err) {
			t.Fatalf("should not succeed without MSP token")
		}

		// Try again with valid token
		arg.Token = tokens[1].SecretID
		err = msgpackrpc.CallWithCodec(codec, "Internal.KeyringOperation", &arg, &out)
		if acl.IsErrPermissionDenied(err) {
			t.Fatalf("should succeed with MSP token: %v", err)
		}
	})

	t.Run("keyring delete", func(t *testing.T) {
		// Request with non-MSP token
		arg.Operation = structs.KeyringRemove
		arg.Token = "root"

		var out structs.KeyringResponses

		err := msgpackrpc.CallWithCodec(codec, "Internal.KeyringOperation", &arg, &out)
		if !acl.IsErrPermissionDenied(err) {
			t.Fatalf("should not succeed without MSP token")
		}

		// Try again with valid token
		arg.Token = tokens[1].SecretID
		err = msgpackrpc.CallWithCodec(codec, "Internal.KeyringOperation", &arg, &out)
		if acl.IsErrPermissionDenied(err) {
			t.Fatalf("should succeed with MSP token: %v", err)
		}
	})
}

func TestMSPToken_RaftEndpoints(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.ACLsEnabled = true
		c.ACLMasterToken = "root"
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()

	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")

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

	arg := structs.RaftRemovePeerRequest{
		Datacenter: "dc1",
	}

	t.Run("remove by id", func(t *testing.T) {
		// Request with non-MSP token
		arg.Token = "root"
		var out struct{}

		err := msgpackrpc.CallWithCodec(codec, "Operator.RaftRemovePeerByID", &arg, &out)
		if !acl.IsErrPermissionDenied(err) {
			t.Fatalf("should not succeed without MSP token")
		}

		// Try again with valid token
		arg.Token = tokens[1].SecretID
		err = msgpackrpc.CallWithCodec(codec, "Operator.RaftRemovePeerByID", &arg, &out)
		if acl.IsErrPermissionDenied(err) {
			t.Fatalf("should succeed with MSP token: %v", err)
		}
	})

	t.Run("remove by address", func(t *testing.T) {
		// Request with non-MSP token
		arg.Token = "root"
		var out struct{}

		err := msgpackrpc.CallWithCodec(codec, "Operator.RaftRemovePeerByAddress", &arg, &out)
		if !acl.IsErrPermissionDenied(err) {
			t.Fatalf("should not succeed without MSP token")
		}

		// Try again with valid token
		arg.Token = tokens[1].SecretID
		err = msgpackrpc.CallWithCodec(codec, "Operator.RaftRemovePeerByAddress", &arg, &out)
		if acl.IsErrPermissionDenied(err) {
			t.Fatalf("should succeed with MSP token: %v", err)
		}
	})
}

func TestMSPToken_LicenseEndpoints(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.ACLsEnabled = true
		c.ACLMasterToken = "root"
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()

	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")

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

	t.Run("get license", func(t *testing.T) {
		// Request with non-MSP token
		arg := structs.LicenseGetRequest{
			Datacenter:   "dc1",
			QueryOptions: structs.QueryOptions{Token: "root"},
		}
		var out api.LicenseReply

		err := msgpackrpc.CallWithCodec(codec, "Operator.LicenseGet", &arg, &out)
		if !acl.IsErrPermissionDenied(err) {
			t.Fatalf("should not succeed without MSP token")
		}

		// Try again with valid token
		arg.Token = tokens[1].SecretID
		err = msgpackrpc.CallWithCodec(codec, "Operator.LicenseGet", &arg, &out)
		if acl.IsErrPermissionDenied(err) {
			t.Fatalf("should succeed with MSP token: %v", err)
		}
	})

	t.Run("put license", func(t *testing.T) {
		// Request with non-MSP token
		arg := structs.LicensePutRequest{
			Datacenter:   "dc1",
			WriteRequest: structs.WriteRequest{Token: "root"},
		}
		var out api.LicenseReply

		err := msgpackrpc.CallWithCodec(codec, "Operator.LicensePut", &arg, &out)
		if !acl.IsErrPermissionDenied(err) {
			t.Fatalf("should not succeed without MSP token")
		}

		// Try again with valid token
		arg.Token = tokens[1].SecretID
		err = msgpackrpc.CallWithCodec(codec, "Operator.LicensePut", &arg, &out)
		if acl.IsErrPermissionDenied(err) {
			t.Fatalf("should succeed with MSP token: %v", err)
		}
	})

	t.Run("delete license", func(t *testing.T) {
		// Request with non-MSP token
		arg := structs.LicenseResetRequest{
			Datacenter:   "dc1",
			WriteRequest: structs.WriteRequest{Token: "root"},
		}
		var out api.LicenseReply

		err := msgpackrpc.CallWithCodec(codec, "Operator.LicenseReset", &arg, &out)
		if !acl.IsErrPermissionDenied(err) {
			t.Fatalf("should not succeed without MSP token")
		}

		// Try again with valid token
		arg.Token = tokens[1].SecretID
		err = msgpackrpc.CallWithCodec(codec, "Operator.LicenseReset", &arg, &out)
		if acl.IsErrPermissionDenied(err) {
			t.Fatalf("should succeed with MSP token: %v", err)
		}
	})
}

func TestMSPToken_AllowAnyMSP(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.ACLsEnabled = true
		c.ACLMasterToken = "root"
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()

	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")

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

	arg := structs.LicenseGetRequest{
		Datacenter:   "dc1",
		QueryOptions: structs.QueryOptions{},
	}
	var out api.LicenseReply

	// Try with the first MSP token
	arg.Token = tokens[0].SecretID
	err := msgpackrpc.CallWithCodec(codec, "Operator.LicenseGet", &arg, &out)
	if acl.IsErrPermissionDenied(err) {
		t.Fatalf("should succeed with either MSP token: %v", err)
	}

	// Try again with the other token
	arg.Token = tokens[1].SecretID
	err = msgpackrpc.CallWithCodec(codec, "Operator.LicenseGet", &arg, &out)
	if acl.IsErrPermissionDenied(err) {
		t.Fatalf("should succeed with either MSP token: %v", err)
	}
}
