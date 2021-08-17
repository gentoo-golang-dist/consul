// +build consulent

package consul

import (
	"os"
	"testing"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/testrpc"
	msgpackrpc "github.com/hashicorp/net-rpc-msgpackrpc"
)

func TestKVS_Apply_Sentinel(t *testing.T) {
	maybeSkipEntTest(t)
	t.Run("newSyntax", func(t *testing.T) {
		testKVS_Apply_Sentinel(t, aclWithSentinelRules)
	})
	t.Run("oldSyntax", func(t *testing.T) {
		testKVS_Apply_Sentinel(t, aclWithSentinelRulesOldHCL)
	})
}

func testKVS_Apply_Sentinel(t *testing.T, tokenRules string) {
	t.Helper()

	t.Parallel()

	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
		c.ACLsEnabled = true
		c.ACLMasterToken = "root"
		c.ACLResolverSettings.ACLDefaultPolicy = "allow"
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")

	// Create the ACL
	arg := structs.ACLRequest{
		Datacenter: "dc1",
		Op:         structs.ACLSet,
		ACL: structs.ACL{
			Name:  "User token",
			Type:  structs.ACLTokenTypeClient,
			Rules: tokenRules,
		},
		WriteRequest: structs.WriteRequest{Token: "root"},
	}
	var out string
	if err := msgpackrpc.CallWithCodec(codec, "ACL.Apply", &arg, &out); err != nil {
		t.Fatalf("err: %v", err)
	}
	id := out

	// Try a write that should be denied because of sentinel rules
	argR := structs.KVSRequest{
		Datacenter: "dc1",
		Op:         api.KVSet,
		DirEnt: structs.DirEntry{
			Key:   "test",
			Flags: 42,
			Value: []byte("test"),
		},
		WriteRequest: structs.WriteRequest{Token: id},
	}
	var outR bool
	err := msgpackrpc.CallWithCodec(codec, "KVS.Apply", &argR, &outR)
	if !acl.IsErrPermissionDenied(err) {
		t.Fatalf("err: %v", err)
	}

	// Try write that should succeed
	argR = structs.KVSRequest{
		Datacenter: "dc1",
		Op:         api.KVSet,
		DirEnt: structs.DirEntry{
			Key:   "test",
			Flags: 42,
			Value: []byte("magictest"),
		},
		WriteRequest: structs.WriteRequest{Token: id},
	}

	err = msgpackrpc.CallWithCodec(codec, "KVS.Apply", &argR, &outR)
	if err != nil {
		t.Fatalf("Expected write to succeed, but got err: %v", err)
	}

	// Write using root token
	argR = structs.KVSRequest{
		Datacenter: "dc1",
		Op:         api.KVSet,
		DirEnt: structs.DirEntry{
			Key:   "test2",
			Flags: 42,
			Value: []byte("willfilter"),
		},
		WriteRequest: structs.WriteRequest{Token: "root"},
	}

	err = msgpackrpc.CallWithCodec(codec, "KVS.Apply", &argR, &outR)
	if err != nil {
		t.Fatalf("Expected write to succeed, but got err: %v", err)
	}

	// Read using token with sentinel rule, will not filter out anything because sentinel does not apply on reads
	getR := structs.KeyRequest{
		Datacenter:   "dc1",
		Key:          "",
		QueryOptions: structs.QueryOptions{Token: id},
	}
	var dirent structs.IndexedDirEntries
	if err := msgpackrpc.CallWithCodec(codec, "KVS.List", &getR, &dirent); err != nil {
		t.Fatalf("err: %v", err)
	}

	if dirent.Index == 0 {
		t.Fatalf("Bad: %v", dirent)
	}
	if len(dirent.Entries) != 2 {
		t.Fatalf("Bad: %#v", dirent.Entries)
	}
}

var aclWithSentinelRules = `
key "" {
	policy = "deny"
}
key "test" {
	policy = "write"
	sentinel {
		code = <<EOF
			import "strings"
			main = rule { strings.has_prefix(value,"magic") }
EOF
	}
}
`

var aclWithSentinelRulesOldHCL = `
key "" {
	policy = "deny"
}
key "test" {
	policy = "write"
	sentinel {
		code = "import \"strings\"
			main = rule { strings.has_prefix(value, \"magic\") }"
	}
}
`
