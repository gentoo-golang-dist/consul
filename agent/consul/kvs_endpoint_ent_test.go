//go:build consulent
// +build consulent

package consul

import (
	"os"
	"testing"
	"time"

	msgpackrpc "github.com/hashicorp/consul-net-rpc/net-rpc-msgpackrpc"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/proto/pbnamespace"
	"github.com/hashicorp/consul/testrpc"
)

func TestKVS_Apply_Namespaced(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)

	t.Parallel()
	dir1, s1 := testServer(t)
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForTestAgent(t, s1.RPC, "dc1")

	fooMeta := structs.EnterpriseMeta{Namespace: "foo"}

	// Apply a key to a custom namespace
	arg := structs.KVSRequest{
		Datacenter: "dc1",
		Op:         api.KVSet,
		DirEnt: structs.DirEntry{
			Key:            "test",
			Flags:          42,
			Value:          []byte("foo-value"),
			EnterpriseMeta: fooMeta,
		},
	}

	// The Namespace does not exist, so it should fail
	var out bool
	if err := msgpackrpc.CallWithCodec(codec, "KVS.Apply", &arg, &out); err == nil {
		t.Fatalf("apply should have failed if namespace doesn't exist")
	}

	insertTestNamespaces(t, s1, "")

	// Apply should pass after namespace is inserted
	if err := msgpackrpc.CallWithCodec(codec, "KVS.Apply", &arg, &out); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Verify
	state := s1.fsm.State()
	_, d, err := state.KVSGet(nil, "test", &fooMeta)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if d.Key != arg.DirEnt.Key {
		t.Fatalf("bad key, got %s, expected %s", d.Key, arg.DirEnt.Key)
	}
	if string(d.Value) != string(arg.DirEnt.Value) {
		t.Fatalf("bad Value, got %s, expected %s", d.Value, arg.DirEnt.Value)
	}
	if d.Flags != arg.DirEnt.Flags {
		t.Fatalf("bad Flags, got %d, expected %d", d.Flags, arg.DirEnt.Flags)
	}

	// Do a check and set
	arg.Op = api.KVCAS
	arg.DirEnt.ModifyIndex = d.ModifyIndex
	arg.DirEnt.Flags = 43
	if err := msgpackrpc.CallWithCodec(codec, "KVS.Apply", &arg, &out); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Check this was applied
	if out != true {
		t.Fatalf("bad: %v", out)
	}

	// Verify
	_, d, err = state.KVSGet(nil, "test", &arg.DirEnt.EnterpriseMeta)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if d.Key != arg.DirEnt.Key {
		t.Fatalf("bad key, got %s, expected %s", d.Key, arg.DirEnt.Key)
	}
	if string(d.Value) != string(arg.DirEnt.Value) {
		t.Fatalf("bad Value, got %s, expected %s", d.Value, arg.DirEnt.Value)
	}
	if d.Flags != arg.DirEnt.Flags {
		t.Fatalf("bad Flags, got %d, expected %d", d.Flags, arg.DirEnt.Flags)
	}
}

func TestKVS_Apply_ACLDeny_Namespaced(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)

	t.Parallel()
	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
		c.ACLsEnabled = true
		c.ACLInitialManagementToken = "root"
		c.ACLResolverSettings.ACLDefaultPolicy = "deny"
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForTestAgent(t, s1.RPC, "dc1", testrpc.WithToken("root"))
	insertTestNamespaces(t, s1, "")

	var testNSRule = `
namespace "default" {
	key "test" {
		policy = "write"
	}
}
`

	token, err := upsertTestTokenWithPolicyRules(codec, "root", "dc1", testNSRule)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	fooMeta := structs.EnterpriseMeta{Namespace: "foo"}

	// Try a write to default ns, where our token is valid
	arg := structs.KVSRequest{
		Datacenter: "dc1",
		Op:         api.KVSet,
		DirEnt: structs.DirEntry{
			Key:            "test",
			Flags:          42,
			Value:          []byte("test value"),
			EnterpriseMeta: *structs.DefaultEnterpriseMetaInDefaultPartition(),
		},
		WriteRequest: structs.WriteRequest{Token: token.SecretID},
	}
	var out bool
	err = msgpackrpc.CallWithCodec(codec, "KVS.Apply", &arg, &out)
	if acl.IsErrPermissionDenied(err) {
		t.Fatalf("key write ")
	}

	// Get to key with foo ns in request should fail
	keyArg := structs.KeyRequest{
		Datacenter:     "dc1",
		Key:            "test",
		EnterpriseMeta: fooMeta,
		QueryOptions:   structs.QueryOptions{Token: token.SecretID},
	}
	var dirent structs.IndexedDirEntries
	err = msgpackrpc.CallWithCodec(codec, "KVS.Get", &keyArg, &dirent)
	if !acl.IsErrPermissionDenied(err) {
		t.Fatalf("err: %v", err)
	}

	// Try a write in a different ns
	arg = structs.KVSRequest{
		Datacenter: "dc1",
		Op:         api.KVSet,
		DirEnt: structs.DirEntry{
			Key:            "test",
			Flags:          42,
			Value:          []byte("test value"),
			EnterpriseMeta: fooMeta,
		},
		WriteRequest: structs.WriteRequest{Token: token.SecretID},
	}
	err = msgpackrpc.CallWithCodec(codec, "KVS.Apply", &arg, &out)
	if !acl.IsErrPermissionDenied(err) {
		t.Fatalf("err: %v", err)
	}

	// Try a delete for that key in a different ns
	arg = structs.KVSRequest{
		Datacenter: "dc1",
		Op:         api.KVDelete,
		DirEnt: structs.DirEntry{
			Key:            "test",
			EnterpriseMeta: fooMeta,
		},
		WriteRequest: structs.WriteRequest{Token: token.SecretID},
	}
	err = msgpackrpc.CallWithCodec(codec, "KVS.Apply", &arg, &out)
	if !acl.IsErrPermissionDenied(err) {
		t.Fatalf("err: %v", err)
	}

	// Key should still be present in default ns after failed delete in foo
	keyArg = structs.KeyRequest{
		Datacenter:     "dc1",
		Key:            "test",
		EnterpriseMeta: *structs.DefaultEnterpriseMetaInDefaultPartition(),
		QueryOptions:   structs.QueryOptions{Token: token.SecretID},
	}
	if err := msgpackrpc.CallWithCodec(codec, "KVS.Get", &keyArg, &dirent); err != nil {
		t.Fatalf("err: %v", err)
	}
	if dirent.Entries[0].Key != "test" || string(dirent.Entries[0].Value) != "test value" {
		t.Fatalf("unexpected entry at key 'test' in default ns: %+v", dirent.Entries[0])
	}
}

func TestKVS_Get_Namespaced(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	dir1, s1 := testServer(t)
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForTestAgent(t, s1.RPC, "dc1")
	insertTestNamespaces(t, s1, "")
	entMeta := structs.EnterpriseMeta{
		Namespace: "foo",
	}

	arg := structs.KVSRequest{
		Datacenter: "dc1",
		Op:         api.KVSet,
		DirEnt: structs.DirEntry{
			Key:            "test",
			Flags:          42,
			Value:          []byte("test"),
			EnterpriseMeta: entMeta,
		},
	}
	var out bool
	if err := msgpackrpc.CallWithCodec(codec, "KVS.Apply", &arg, &out); err != nil {
		t.Fatalf("err: %v", err)
	}

	getR := structs.KeyRequest{
		Datacenter:     "dc1",
		Key:            "test",
		EnterpriseMeta: entMeta,
	}
	var dirent structs.IndexedDirEntries
	if err := msgpackrpc.CallWithCodec(codec, "KVS.Get", &getR, &dirent); err != nil {
		t.Fatalf("err: %v", err)
	}

	if dirent.Index == 0 {
		t.Fatalf("expected index > 0")
	}
	if len(dirent.Entries) != 1 {
		t.Fatalf("Bad: %v", dirent)
	}
	d := dirent.Entries[0]
	if d.Flags != 42 {
		t.Fatalf("bad: %v", d)
	}
	if string(d.Value) != "test" {
		t.Fatalf("bad: %v", d)
	}
	if d.Namespace != "foo" {
		t.Fatalf("bad: %v", d)
	}
}

func TestKVSEndpoint_List_Namespaced(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)

	t.Parallel()
	dir1, s1 := testServer(t)
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForTestAgent(t, s1.RPC, "dc1")
	insertTestNamespaces(t, s1, "")

	fooMeta := structs.EnterpriseMeta{Namespace: "foo"}
	defaultMeta := *structs.DefaultEnterpriseMetaInDefaultPartition()

	entries := []structs.DirEntry{
		{
			Key:            "foo/bar",
			Value:          []byte("1"),
			EnterpriseMeta: defaultMeta,
		},
		{
			Key:            "other/key",
			Value:          []byte("4"),
			EnterpriseMeta: defaultMeta,
		},
		{
			Key:            "another/key",
			Value:          []byte("5"),
			EnterpriseMeta: fooMeta,
		},
		{
			Key:            "foo/bar",
			Value:          []byte("3"),
			EnterpriseMeta: fooMeta,
		},
		{
			Key:            "foo/zip",
			Value:          []byte("2"),
			EnterpriseMeta: fooMeta,
		},
	}

	for i := 0; i < len(entries); i++ {
		arg := structs.KVSRequest{
			Datacenter: "dc1",
			Op:         api.KVSet,
			DirEnt:     entries[i],
		}
		var out bool
		if err := msgpackrpc.CallWithCodec(codec, "KVS.Apply", &arg, &out); err != nil {
			t.Fatalf("err: %v", err)
		}
	}

	// List keys across all namespaces
	getR := structs.KeyRequest{
		Datacenter:     "dc1",
		Key:            "",
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: pbnamespace.WildcardName},
	}
	var allEntries structs.IndexedDirEntries
	if err := msgpackrpc.CallWithCodec(codec, "KVS.List", &getR, &allEntries); err != nil {
		t.Fatalf("err: %v", err)
	}
	if len(allEntries.Entries) != len(entries) {
		t.Fatalf("expected %d entries, but got %d", len(entries), len(allEntries.Entries))
	}
	for i := 0; i < len(allEntries.Entries); i++ {
		got := allEntries.Entries[i]
		want := entries[i]

		if got.Key != want.Key {
			t.Fatalf("expected Key %s, got %s", want.Key, got.Key)
		}
		if string(got.Value) != string(want.Value) {
			t.Fatalf("expected Value %s, got %s", want.Value, got.Value)
		}
		if got.Namespace != want.Namespace {
			t.Fatalf("expected Namespace %s, got %s", want.Namespace, got.Namespace)
		}
	}

	// List keys in a single namespace
	getR = structs.KeyRequest{
		Datacenter:     "dc1",
		Key:            "",
		EnterpriseMeta: fooMeta,
	}
	var fooEntries structs.IndexedDirEntries
	if err := msgpackrpc.CallWithCodec(codec, "KVS.List", &getR, &fooEntries); err != nil {
		t.Fatalf("err: %v", err)
	}
	if len(fooEntries.Entries) != 3 {
		t.Fatalf("expected 3 entries, but got %d", len(fooEntries.Entries))
	}
	for i := 0; i < len(fooEntries.Entries); i++ {
		got := fooEntries.Entries[i]
		want := entries[i+2]

		if got.Key != want.Key {
			t.Fatalf("expected Key %s, got %s", want.Key, got.Key)
		}
		if string(got.Value) != string(want.Value) {
			t.Fatalf("expected Value %s, got %s", want.Value, got.Value)
		}
		if got.Namespace != want.Namespace {
			t.Fatalf("expected Namespace %s, got %s", want.Namespace, got.Namespace)
		}
	}

	// List keys in a single namespace by a prefix
	getR = structs.KeyRequest{
		Datacenter:     "dc1",
		Key:            "another/",
		EnterpriseMeta: fooMeta,
	}
	var pfxEntries structs.IndexedDirEntries
	if err := msgpackrpc.CallWithCodec(codec, "KVS.List", &getR, &pfxEntries); err != nil {
		t.Fatalf("err: %v", err)
	}
	if len(pfxEntries.Entries) != 1 {
		t.Fatalf("expected 1 entry, but got %d", len(pfxEntries.Entries))
	}

	want := entries[2]
	if pfxEntries.Entries[0].Namespace != want.Namespace {
		t.Fatalf("expected Namespace %s, got %s", want.Namespace, pfxEntries.Entries[0].Namespace)
	}
	if pfxEntries.Entries[0].Key != want.Key {
		t.Fatalf("expected Key %s, got %s", want.Key, pfxEntries.Entries[0].Key)
	}
	if string(pfxEntries.Entries[0].Value) != string(want.Value) {
		t.Fatalf("expected Value %s, got %s", want.Value, pfxEntries.Entries[0].Value)
	}
}

func TestKVSEndpoint_KeyList_Namespaced(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)

	t.Parallel()
	dir1, s1 := testServer(t)
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForTestAgent(t, s1.RPC, "dc1")
	insertTestNamespaces(t, s1, "")

	fooMeta := structs.EnterpriseMeta{Namespace: "foo"}
	defaultMeta := *structs.DefaultEnterpriseMetaInDefaultPartition()

	entries := []structs.DirEntry{
		{
			Key:            "foo/bar",
			Value:          []byte("1"),
			EnterpriseMeta: defaultMeta,
		},
		{
			Key:            "other/key",
			Value:          []byte("4"),
			EnterpriseMeta: defaultMeta,
		},
		{
			Key:            "another/key",
			Value:          []byte("5"),
			EnterpriseMeta: fooMeta,
		},
		{
			Key:            "foo/bar",
			Value:          []byte("3"),
			EnterpriseMeta: fooMeta,
		},
		{
			Key:            "foo/zip",
			Value:          []byte("2"),
			EnterpriseMeta: fooMeta,
		},
	}

	for i := 0; i < len(entries); i++ {
		arg := structs.KVSRequest{
			Datacenter: "dc1",
			Op:         api.KVSet,
			DirEnt:     entries[i],
		}
		var out bool
		if err := msgpackrpc.CallWithCodec(codec, "KVS.Apply", &arg, &out); err != nil {
			t.Fatalf("err: %v", err)
		}
	}

	// List keys across all namespaces
	getR := structs.KeyListRequest{
		Datacenter:     "dc1",
		Prefix:         "",
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: pbnamespace.WildcardName},
	}
	var allEntries structs.IndexedKeyList
	if err := msgpackrpc.CallWithCodec(codec, "KVS.ListKeys", &getR, &allEntries); err != nil {
		t.Fatalf("err: %v", err)
	}
	if len(allEntries.Keys) != len(entries) {
		t.Fatalf("expected %d entries, but got %d", len(entries), len(allEntries.Keys))
	}
	for i := 0; i < len(allEntries.Keys); i++ {
		got := allEntries.Keys[i]
		want := entries[i]

		if got != want.Key {
			t.Fatalf("expected Key %s, got %s", want.Key, got)
		}
	}

	// List keys in a single namespace
	getR = structs.KeyListRequest{
		Datacenter:     "dc1",
		Prefix:         "",
		EnterpriseMeta: fooMeta,
	}
	var fooEntries structs.IndexedKeyList
	if err := msgpackrpc.CallWithCodec(codec, "KVS.ListKeys", &getR, &fooEntries); err != nil {
		t.Fatalf("err: %v", err)
	}
	if len(fooEntries.Keys) != 3 {
		t.Fatalf("expected 3 entries, but got %d", len(fooEntries.Keys))
	}
	for i := 0; i < len(fooEntries.Keys); i++ {
		got := fooEntries.Keys[i]
		want := entries[i+2]

		if got != want.Key {
			t.Fatalf("expected Key %s, got %s", want.Key, got)
		}
	}

	// List keys in a single namespace by a prefix
	getR = structs.KeyListRequest{
		Datacenter:     "dc1",
		Prefix:         "another/",
		EnterpriseMeta: fooMeta,
	}
	var pfxEntries structs.IndexedKeyList
	if err := msgpackrpc.CallWithCodec(codec, "KVS.ListKeys", &getR, &pfxEntries); err != nil {
		t.Fatalf("err: %v", err)
	}
	if len(pfxEntries.Keys) != 1 {
		t.Fatalf("expected 1 entry, but got %d", len(pfxEntries.Keys))
	}

	want := entries[2]
	if pfxEntries.Keys[0] != want.Key {
		t.Fatalf("expected Key %s, got %s", want.Key, pfxEntries.Keys[0])
	}
}

func TestKVSEndpoint_List_ACLDeny_Namespaced(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)

	t.Parallel()
	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
		c.ACLsEnabled = true
		c.ACLInitialManagementToken = "root"
		c.ACLResolverSettings.ACLDefaultPolicy = "deny"
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForTestAgent(t, s1.RPC, "dc1", testrpc.WithToken("root"))
	insertTestNamespaces(t, s1, "")

	var testNSRule = `
namespace "default" {
	key "abe" {
		policy = "read"
	}
}
`

	token, err := upsertTestTokenWithPolicyRules(codec, "root", "dc1", testNSRule)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	fooMeta := structs.EnterpriseMeta{Namespace: "foo"}

	kvArg := structs.KVSRequest{
		Datacenter: "dc1",
		Op:         api.KVSet,
		DirEnt: structs.DirEntry{
			Flags: 1,
		},
		WriteRequest: structs.WriteRequest{Token: "root"},
	}

	fooEntries := map[string]string{
		"abe": "foo val",
		"bar": "foo val",
		"foo": "foo val",
	}
	for k, v := range fooEntries {
		kvArg.DirEnt.Key = k
		kvArg.DirEnt.Value = []byte(v)
		kvArg.DirEnt.EnterpriseMeta = fooMeta

		var out bool
		if err := msgpackrpc.CallWithCodec(codec, "KVS.Apply", &kvArg, &out); err != nil {
			t.Fatalf("err: %v", err)
		}
	}

	defaultEntries := map[string]string{
		"abe":     "def val",
		"abe/cfg": "def val",
	}
	for k, v := range defaultEntries {
		kvArg.DirEnt.Key = k
		kvArg.DirEnt.Value = []byte(v)
		kvArg.DirEnt.EnterpriseMeta = *structs.DefaultEnterpriseMetaInDefaultPartition()

		var out bool
		if err := msgpackrpc.CallWithCodec(codec, "KVS.Apply", &kvArg, &out); err != nil {
			t.Fatalf("err: %v", err)
		}
	}

	// Listing a prefix in token's namespace should only return matching key, since token doesn't have prefix rule
	getR := structs.KeyRequest{
		Datacenter:   "dc1",
		Key:          "abe",
		QueryOptions: structs.QueryOptions{Token: token.SecretID},
	}
	var dirent structs.IndexedDirEntries
	if err := msgpackrpc.CallWithCodec(codec, "KVS.List", &getR, &dirent); err != nil {
		t.Fatalf("err: %v", err)
	}

	if dirent.Index == 0 {
		t.Fatalf("expected index > 0")
	}
	if len(dirent.Entries) != 1 {
		t.Fatalf("expected 1 entry, got: %d", len(dirent.Entries))
	}
	for _, e := range dirent.Entries {
		if defaultEntries[e.Key] != string(e.Value) {
			t.Fatalf("bad entry value: expected %s, got %s", defaultEntries[e.Key], e.Value)
		}
		if e.Namespace != pbnamespace.DefaultName {
			t.Fatalf("expected default ns, got %s", e.Namespace)
		}
	}

	// Listing a prefix with a wildcard ns and bootstrap token should list keys across namespaces
	getR = structs.KeyRequest{
		Datacenter:     "dc1",
		Key:            "abe",
		EnterpriseMeta: *structs.WildcardEnterpriseMetaInDefaultPartition(),
		QueryOptions:   structs.QueryOptions{Token: "root"},
	}
	if err := msgpackrpc.CallWithCodec(codec, "KVS.List", &getR, &dirent); err != nil {
		t.Fatalf("err: %v", err)
	}
	if dirent.Index == 0 {
		t.Fatalf("expected index > 0")
	}
	if len(dirent.Entries) != 3 {
		t.Fatalf("expected 3 entries, got: %d", len(dirent.Entries))
	}
	for _, e := range dirent.Entries {
		switch e.Namespace {
		case pbnamespace.DefaultName:
			if string(e.Value) != defaultEntries[e.Key] {
				t.Fatalf("bad value: expected %s, got %s", defaultEntries[e.Key], e.Value)
			}
		case "foo":
			if string(e.Value) != fooEntries[e.Key] {
				t.Fatalf("bad value: expected %s, got %s", fooEntries[e.Key], e.Value)
			}
		}
	}

	// Listing with wildcard meta should only yield results in token rule's namespace
	wcReq := structs.KeyRequest{
		Datacenter:     "dc1",
		Key:            "abe",
		EnterpriseMeta: *structs.WildcardEnterpriseMetaInDefaultPartition(),
		QueryOptions:   structs.QueryOptions{Token: token.SecretID},
	}
	var wcResp structs.IndexedDirEntries
	if err := msgpackrpc.CallWithCodec(codec, "KVS.List", &wcReq, &wcResp); err != nil {
		t.Fatalf("err: %v", err)
	}
	if wcResp.Index == 0 {
		t.Fatalf("expected index > 0")
	}
	if len(wcResp.Entries) != 1 {
		t.Fatalf("expected one entry, got: %d", len(wcResp.Entries))
	}
}

func TestKVSEndpoint_ListKeys_ACLDeny_Namespaced(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)

	t.Parallel()
	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
		c.ACLsEnabled = true
		c.ACLInitialManagementToken = "root"
		c.ACLResolverSettings.ACLDefaultPolicy = "deny"
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForTestAgent(t, s1.RPC, "dc1", testrpc.WithToken("root"))
	insertTestNamespaces(t, s1, "")

	var testNSRule = `
namespace "default" {
	key "abe" {
		policy = "read"
	}
}
`

	token, err := upsertTestTokenWithPolicyRules(codec, "root", "dc1", testNSRule)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	fooMeta := structs.EnterpriseMeta{Namespace: "foo"}

	kvArg := structs.KVSRequest{
		Datacenter: "dc1",
		Op:         api.KVSet,
		DirEnt: structs.DirEntry{
			Flags: 1,
		},
		WriteRequest: structs.WriteRequest{Token: "root"},
	}

	fooEntries := map[string]string{
		"abe":     "foo val",
		"abe/eba": "foo val",
		"bar":     "foo val",
		"foo":     "foo val",
	}
	for k, v := range fooEntries {
		kvArg.DirEnt.Key = k
		kvArg.DirEnt.Value = []byte(v)
		kvArg.DirEnt.EnterpriseMeta = fooMeta

		var out bool
		if err := msgpackrpc.CallWithCodec(codec, "KVS.Apply", &kvArg, &out); err != nil {
			t.Fatalf("err: %v", err)
		}
	}

	defaultEntries := map[string]string{
		"abe":     "def val",
		"abe/cfg": "def val",
	}
	for k, v := range defaultEntries {
		kvArg.DirEnt.Key = k
		kvArg.DirEnt.Value = []byte(v)
		kvArg.DirEnt.EnterpriseMeta = *structs.DefaultEnterpriseMetaInDefaultPartition()

		var out bool
		if err := msgpackrpc.CallWithCodec(codec, "KVS.Apply", &kvArg, &out); err != nil {
			t.Fatalf("err: %v", err)
		}
	}

	// Listing a prefix in token's namespace should only return matching key, since token doesn't have prefix rule
	getR := structs.KeyListRequest{
		Datacenter:   "dc1",
		Prefix:       "abe",
		QueryOptions: structs.QueryOptions{Token: token.SecretID},
	}
	var keyList structs.IndexedKeyList
	if err := msgpackrpc.CallWithCodec(codec, "KVS.ListKeys", &getR, &keyList); err != nil {
		t.Fatalf("err: %v", err)
	}

	if keyList.Index == 0 {
		t.Fatalf("expected index > 0")
	}
	want := []string{"abe"}
	assert.Equal(t, want, keyList.Keys)

	// Listing a prefix with a wildcard ns and bootstrap token should list keys across namespaces
	getR = structs.KeyListRequest{
		Datacenter:     "dc1",
		Prefix:         "abe",
		EnterpriseMeta: *structs.WildcardEnterpriseMetaInDefaultPartition(),
		QueryOptions:   structs.QueryOptions{Token: "root"},
	}
	keyList = structs.IndexedKeyList{}
	if err := msgpackrpc.CallWithCodec(codec, "KVS.ListKeys", &getR, &keyList); err != nil {
		t.Fatalf("err: %v", err)
	}
	if keyList.Index == 0 {
		t.Fatalf("expected index > 0")
	}
	want = []string{"abe", "abe/cfg", "abe", "abe/eba"}
	assert.Equal(t, want, keyList.Keys)

	// Listing a prefix with a separator should truncate at the separator and deduplicate
	// abe/cfg and abe/eba -> abe/
	getR = structs.KeyListRequest{
		Datacenter:     "dc1",
		Prefix:         "abe",
		Seperator:      "/",
		EnterpriseMeta: *structs.DefaultEnterpriseMetaInDefaultPartition(),
		QueryOptions:   structs.QueryOptions{Token: "root"},
	}
	keyList = structs.IndexedKeyList{}
	if err := msgpackrpc.CallWithCodec(codec, "KVS.ListKeys", &getR, &keyList); err != nil {
		t.Fatalf("err: %v", err)
	}
	if keyList.Index == 0 {
		t.Fatalf("expected index > 0")
	}
	want = []string{"abe", "abe/"}
	assert.Equal(t, want, keyList.Keys)

	// Listing with wildcard meta should only yield results in token rule's namespace
	wcReq := structs.KeyListRequest{
		Datacenter:     "dc1",
		Prefix:         "",
		EnterpriseMeta: *structs.WildcardEnterpriseMetaInDefaultPartition(),
		QueryOptions:   structs.QueryOptions{Token: token.SecretID},
	}
	keyList = structs.IndexedKeyList{}
	if err := msgpackrpc.CallWithCodec(codec, "KVS.ListKeys", &wcReq, &keyList); err != nil {
		t.Fatalf("err: %v", err)
	}
	if keyList.Index == 0 {
		t.Fatalf("expected index > 0")
	}
	want = []string{"abe"}
	assert.Equal(t, want, keyList.Keys)
}

func TestKVS_Apply_LockDelay_Namespaced(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)

	dir1, s1 := testServer(t)
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForTestAgent(t, s1.RPC, "dc1")
	insertTestNamespaces(t, s1, "")

	// Create and invalidate a session with a lock.
	state := s1.fsm.State()
	if err := state.EnsureNode(1, &structs.Node{Node: "foo", Address: "127.0.0.1"}); err != nil {
		t.Fatalf("err: %v", err)
	}
	session := &structs.Session{
		ID:        generateUUID(),
		Node:      "foo",
		LockDelay: 50 * time.Millisecond,
	}
	if err := state.SessionCreate(2, session); err != nil {
		t.Fatalf("err: %v", err)
	}
	id := session.ID
	d := &structs.DirEntry{
		Key:     "test",
		Session: id,
	}
	if ok, err := state.KVSLock(3, d); err != nil || !ok {
		t.Fatalf("err: %v", err)
	}

	if err := state.SessionDestroy(4, id, nil); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Make a new session that is valid.
	if err := state.SessionCreate(5, session); err != nil {
		t.Fatalf("err: %v", err)
	}
	validID := session.ID

	// Create session and key with same ID/key in different ns
	fooMeta := structs.EnterpriseMeta{Namespace: "foo"}
	session.EnterpriseMeta = fooMeta
	d.EnterpriseMeta = fooMeta

	if err := state.SessionCreate(6, session); err != nil {
		t.Fatalf("err: %v", err)
	}
	if ok, err := state.KVSLock(7, d); err != nil || !ok {
		t.Fatalf("err: %v", err)
	}

	arg := structs.KVSRequest{
		Datacenter: "dc1",
		Op:         api.KVLock,
		DirEnt: structs.DirEntry{
			Key:            "test",
			Session:        validID,
			EnterpriseMeta: fooMeta,
		},
	}
	var out bool
	if err := msgpackrpc.CallWithCodec(codec, "KVS.Apply", &arg, &out); err != nil {
		t.Fatalf("err: %v", err)
	}
	// If the lock delays weren't namespaced then kvsPreApply would fail
	//  since a lock delay for the same key in a different ns is still active
	if out != true {
		t.Fatalf("should acquire, since session in foo ns is valid")
	}

	// Make a lock request in default ns, where there's a lock delay
	arg = structs.KVSRequest{
		Datacenter: "dc1",
		Op:         api.KVLock,
		DirEnt: structs.DirEntry{
			Key:     "test",
			Session: validID,
		},
	}
	if err := msgpackrpc.CallWithCodec(codec, "KVS.Apply", &arg, &out); err != nil {
		t.Fatalf("err: %v", err)
	}
	if out != false {
		t.Fatalf("should not acquire")
	}

	// Wait for lock-delay.
	time.Sleep(50 * time.Millisecond)

	// Should acquire.
	if err := msgpackrpc.CallWithCodec(codec, "KVS.Apply", &arg, &out); err != nil {
		t.Fatalf("err: %v", err)
	}
	if out != true {
		t.Fatalf("should acquire")
	}
}

func TestKVS_Enterprise_InferNamespace(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	initialManagementToken := "4c24fa41-31e6-4088-b93e-4d4b0049e005"

	dir, srv := testServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
		c.ACLsEnabled = true
		c.ACLInitialManagementToken = initialManagementToken
		c.ACLResolverSettings.ACLDefaultPolicy = "deny"
	})

	defer os.RemoveAll(dir)
	defer srv.Shutdown()

	codec := rpcClient(t, srv)

	defer codec.Close()

	testrpc.WaitForLeader(t, srv.RPC, "dc1")
	waitForLeaderEstablishment(t, srv)

	_, err := upsertTestCustomizedNamespace(codec, initialManagementToken, "dc1", "foo", nil)
	require.NoError(t, err)

	fooToken, err := upsertTestToken(codec, initialManagementToken, "dc1", func(token *structs.ACLToken) {
		token.Namespace = "foo"
		token.Policies = []structs.ACLTokenPolicyLink{
			{Name: "namespace-management"},
		}
	})
	require.NoError(t, err)

	fooMeta := structs.EnterpriseMeta{Namespace: "foo"}

	t.Run("Apply", func(t *testing.T) {
		request := structs.KVSRequest{
			Datacenter: "dc1",
			Op:         api.KVSet,
			DirEnt: structs.DirEntry{
				Key:   "infer",
				Value: []byte("bar"),
			},
			WriteRequest: structs.WriteRequest{Token: fooToken.SecretID},
		}

		var out bool
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "KVS.Apply", &request, &out))

		_, entry, err := srv.fsm.State().KVSGet(nil, "infer", &fooMeta)
		require.NoError(t, err)
		require.NotNil(t, entry)
		require.Equal(t, []byte("bar"), entry.Value)
		require.Equal(t, "foo", entry.Namespace)
	})

	t.Run("Get", func(t *testing.T) {
		request := structs.KeyRequest{
			Datacenter:   "dc1",
			QueryOptions: structs.QueryOptions{Token: fooToken.SecretID},
			Key:          "infer",
		}

		var out structs.IndexedDirEntries
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "KVS.Get", &request, &out))
		require.Len(t, out.Entries, 1, "KV Entries: %+v", out.Entries)
		require.Equal(t, "infer", out.Entries[0].Key)
		require.Equal(t, []byte("bar"), out.Entries[0].Value)
		require.Equal(t, "foo", out.Entries[0].EnterpriseMeta.Namespace)
	})

	t.Run("List", func(t *testing.T) {
		request := structs.KeyRequest{
			Datacenter:   "dc1",
			QueryOptions: structs.QueryOptions{Token: fooToken.SecretID},
		}

		var out structs.IndexedDirEntries
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "KVS.List", &request, &out))
		require.Len(t, out.Entries, 1, "KV Entries: %+v", out.Entries)
		require.Equal(t, "infer", out.Entries[0].Key)
		require.Equal(t, []byte("bar"), out.Entries[0].Value)
		require.Equal(t, "foo", out.Entries[0].EnterpriseMeta.Namespace)
	})

	t.Run("ListKeys", func(t *testing.T) {
		request := structs.KeyListRequest{
			Datacenter:   "dc1",
			QueryOptions: structs.QueryOptions{Token: fooToken.SecretID},
		}

		var out structs.IndexedKeyList
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "KVS.ListKeys", &request, &out))
		require.Len(t, out.Keys, 1)
		require.Equal(t, "infer", out.Keys[0])
	})

}

func TestKVS_Apply_Partitioned(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)

	t.Parallel()
	dir1, s1 := testServer(t)
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForTestAgent(t, s1.RPC, "dc1")

	fooMeta := structs.EnterpriseMeta{Partition: "east"}

	// Apply a key to a custom partition
	arg := structs.KVSRequest{
		Datacenter: "dc1",
		Op:         api.KVSet,
		DirEnt: structs.DirEntry{
			Key:            "test",
			Flags:          42,
			Value:          []byte("foo-value"),
			EnterpriseMeta: fooMeta,
		},
	}

	// The Partition does not exist, so it should fail
	var out bool
	if err := msgpackrpc.CallWithCodec(codec, "KVS.Apply", &arg, &out); err == nil {
		t.Fatalf("apply should have failed if partition doesn't exist")
	}

	insertTestPartitions(t, s1)

	// Apply should pass after partition is inserted
	if err := msgpackrpc.CallWithCodec(codec, "KVS.Apply", &arg, &out); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Verify
	state := s1.fsm.State()
	_, d, err := state.KVSGet(nil, "test", &fooMeta)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if d.Key != arg.DirEnt.Key {
		t.Fatalf("bad key, got %s, expected %s", d.Key, arg.DirEnt.Key)
	}
	if string(d.Value) != string(arg.DirEnt.Value) {
		t.Fatalf("bad Value, got %s, expected %s", d.Value, arg.DirEnt.Value)
	}
	if d.Flags != arg.DirEnt.Flags {
		t.Fatalf("bad Flags, got %d, expected %d", d.Flags, arg.DirEnt.Flags)
	}

	// Do a check and set
	arg.Op = api.KVCAS
	arg.DirEnt.ModifyIndex = d.ModifyIndex
	arg.DirEnt.Flags = 43
	if err := msgpackrpc.CallWithCodec(codec, "KVS.Apply", &arg, &out); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Check this was applied
	if out != true {
		t.Fatalf("bad: %v", out)
	}

	// Verify
	_, d, err = state.KVSGet(nil, "test", &arg.DirEnt.EnterpriseMeta)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if d.Key != arg.DirEnt.Key {
		t.Fatalf("bad key, got %s, expected %s", d.Key, arg.DirEnt.Key)
	}
	if string(d.Value) != string(arg.DirEnt.Value) {
		t.Fatalf("bad Value, got %s, expected %s", d.Value, arg.DirEnt.Value)
	}
	if d.Flags != arg.DirEnt.Flags {
		t.Fatalf("bad Flags, got %d, expected %d", d.Flags, arg.DirEnt.Flags)
	}
}

func TestKVS_Apply_ACLDeny_Partitioned(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)

	t.Parallel()
	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
		c.ACLsEnabled = true
		c.ACLInitialManagementToken = "root"
		c.ACLResolverSettings.ACLDefaultPolicy = "deny"
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForTestAgent(t, s1.RPC, "dc1", testrpc.WithToken("root"))
	insertTestPartitions(t, s1)

	var testAPRule = `
partition "default" {
	namespace "default" {
		key "test" {
			policy = "write"
		}
	}
}
`

	token, err := upsertTestTokenWithPolicyRules(codec, "root", "dc1", testAPRule)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	fooMeta := structs.EnterpriseMeta{Partition: "east"}

	// Try a write to default ns, where our token is valid
	arg := structs.KVSRequest{
		Datacenter: "dc1",
		Op:         api.KVSet,
		DirEnt: structs.DirEntry{
			Key:            "test",
			Flags:          42,
			Value:          []byte("test value"),
			EnterpriseMeta: *structs.DefaultEnterpriseMetaInDefaultPartition(),
		},
		WriteRequest: structs.WriteRequest{Token: token.SecretID},
	}
	var out bool
	err = msgpackrpc.CallWithCodec(codec, "KVS.Apply", &arg, &out)
	if acl.IsErrPermissionDenied(err) {
		t.Fatalf("key write ")
	}

	// Get to key with foo ns in request should fail
	keyArg := structs.KeyRequest{
		Datacenter:     "dc1",
		Key:            "test",
		EnterpriseMeta: fooMeta,
		QueryOptions:   structs.QueryOptions{Token: token.SecretID},
	}
	var dirent structs.IndexedDirEntries
	err = msgpackrpc.CallWithCodec(codec, "KVS.Get", &keyArg, &dirent)
	if !acl.IsErrPermissionDenied(err) {
		t.Fatalf("err: %v", err)
	}

	// Try a write in a different ns
	arg = structs.KVSRequest{
		Datacenter: "dc1",
		Op:         api.KVSet,
		DirEnt: structs.DirEntry{
			Key:            "test",
			Flags:          42,
			Value:          []byte("test value"),
			EnterpriseMeta: fooMeta,
		},
		WriteRequest: structs.WriteRequest{Token: token.SecretID},
	}
	err = msgpackrpc.CallWithCodec(codec, "KVS.Apply", &arg, &out)
	if !acl.IsErrPermissionDenied(err) {
		t.Fatalf("err: %v", err)
	}

	// Try a delete for that key in a different ns
	arg = structs.KVSRequest{
		Datacenter: "dc1",
		Op:         api.KVDelete,
		DirEnt: structs.DirEntry{
			Key:            "test",
			EnterpriseMeta: fooMeta,
		},
		WriteRequest: structs.WriteRequest{Token: token.SecretID},
	}
	err = msgpackrpc.CallWithCodec(codec, "KVS.Apply", &arg, &out)
	if !acl.IsErrPermissionDenied(err) {
		t.Fatalf("err: %v", err)
	}

	// Key should still be present in default ns after failed delete in foo
	keyArg = structs.KeyRequest{
		Datacenter:     "dc1",
		Key:            "test",
		EnterpriseMeta: *structs.DefaultEnterpriseMetaInDefaultPartition(),
		QueryOptions:   structs.QueryOptions{Token: token.SecretID},
	}
	if err := msgpackrpc.CallWithCodec(codec, "KVS.Get", &keyArg, &dirent); err != nil {
		t.Fatalf("err: %v", err)
	}
	if dirent.Entries[0].Key != "test" || string(dirent.Entries[0].Value) != "test value" {
		t.Fatalf("unexpected entry at key 'test' in default ns: %+v", dirent.Entries[0])
	}
}

func TestKVS_Get_Partitioned(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	dir1, s1 := testServer(t)
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForTestAgent(t, s1.RPC, "dc1")
	insertTestPartitions(t, s1)

	eastMeta := structs.EnterpriseMeta{Partition: "east"}
	arg := structs.KVSRequest{
		Datacenter: "dc1",
		Op:         api.KVSet,
		DirEnt: structs.DirEntry{
			Key:            "test",
			Flags:          42,
			Value:          []byte("test"),
			EnterpriseMeta: eastMeta,
		},
	}
	var out bool
	if err := msgpackrpc.CallWithCodec(codec, "KVS.Apply", &arg, &out); err != nil {
		t.Fatalf("err: %v", err)
	}

	getR := structs.KeyRequest{
		Datacenter:     "dc1",
		Key:            "test",
		EnterpriseMeta: eastMeta,
	}
	var dirent structs.IndexedDirEntries
	if err := msgpackrpc.CallWithCodec(codec, "KVS.Get", &getR, &dirent); err != nil {
		t.Fatalf("err: %v", err)
	}

	if dirent.Index == 0 {
		t.Fatalf("expected index > 0")
	}
	if len(dirent.Entries) != 1 {
		t.Fatalf("Bad: %v", dirent)
	}
	d := dirent.Entries[0]
	if d.Flags != 42 {
		t.Fatalf("bad: %v", d)
	}
	if string(d.Value) != "test" {
		t.Fatalf("bad: %v", d)
	}
	if d.Partition != "east" {
		t.Fatalf("bad: %v", d)
	}
}

func TestKVSEndpoint_List_Partitioned(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)

	t.Parallel()
	dir1, s1 := testServer(t)
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForTestAgent(t, s1.RPC, "dc1")
	insertTestPartitions(t, s1)

	eastMeta := structs.EnterpriseMeta{Partition: "east"}
	defaultMeta := *structs.DefaultEnterpriseMetaInDefaultPartition()

	entries := []structs.DirEntry{
		{
			Key:            "foo/bar",
			Value:          []byte("1"),
			EnterpriseMeta: defaultMeta,
		},
		{
			Key:            "other/key",
			Value:          []byte("4"),
			EnterpriseMeta: defaultMeta,
		},
		{
			Key:            "another/key",
			Value:          []byte("5"),
			EnterpriseMeta: eastMeta,
		},
		{
			Key:            "foo/bar",
			Value:          []byte("3"),
			EnterpriseMeta: eastMeta,
		},
		{
			Key:            "foo/zip",
			Value:          []byte("2"),
			EnterpriseMeta: eastMeta,
		},
	}

	for i := 0; i < len(entries); i++ {
		arg := structs.KVSRequest{
			Datacenter: "dc1",
			Op:         api.KVSet,
			DirEnt:     entries[i],
		}
		var out bool
		if err := msgpackrpc.CallWithCodec(codec, "KVS.Apply", &arg, &out); err != nil {
			t.Fatalf("err: %v", err)
		}
	}

	// List keys across all namespaces
	getR := structs.KeyRequest{
		Datacenter:     "dc1",
		Key:            "",
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: pbnamespace.WildcardName},
	}
	var defaultEntries structs.IndexedDirEntries
	if err := msgpackrpc.CallWithCodec(codec, "KVS.List", &getR, &defaultEntries); err != nil {
		t.Fatalf("err: %v", err)
	}
	if len(defaultEntries.Entries) != 2 {
		t.Fatalf("expected 2 entries, but got %d", len(defaultEntries.Entries))
	}
	for i := 0; i < len(defaultEntries.Entries); i++ {
		got := defaultEntries.Entries[i]
		want := entries[i]

		if got.Key != want.Key {
			t.Fatalf("expected Key %s, got %s", want.Key, got.Key)
		}
		if string(got.Value) != string(want.Value) {
			t.Fatalf("expected Value %s, got %s", want.Value, got.Value)
		}
		if got.Partition != want.Partition {
			t.Fatalf("expected Namespace %s, got %s", want.Namespace, got.Namespace)
		}
	}

	// List keys in a single namespace
	getR = structs.KeyRequest{
		Datacenter:     "dc1",
		Key:            "",
		EnterpriseMeta: eastMeta,
	}
	var fooEntries structs.IndexedDirEntries
	if err := msgpackrpc.CallWithCodec(codec, "KVS.List", &getR, &fooEntries); err != nil {
		t.Fatalf("err: %v", err)
	}
	if len(fooEntries.Entries) != 3 {
		t.Fatalf("expected 3 entries, but got %d", len(fooEntries.Entries))
	}
	for i := 0; i < len(fooEntries.Entries); i++ {
		got := fooEntries.Entries[i]
		want := entries[i+2]

		if got.Key != want.Key {
			t.Fatalf("expected Key %s, got %s", want.Key, got.Key)
		}
		if string(got.Value) != string(want.Value) {
			t.Fatalf("expected Value %s, got %s", want.Value, got.Value)
		}
		if got.Partition != want.Partition {
			t.Fatalf("expected Namespace %s, got %s", want.Namespace, got.Namespace)
		}
	}

	// List keys in a single namespace by a prefix
	getR = structs.KeyRequest{
		Datacenter:     "dc1",
		Key:            "another/",
		EnterpriseMeta: eastMeta,
	}
	var pfxEntries structs.IndexedDirEntries
	if err := msgpackrpc.CallWithCodec(codec, "KVS.List", &getR, &pfxEntries); err != nil {
		t.Fatalf("err: %v", err)
	}
	if len(pfxEntries.Entries) != 1 {
		t.Fatalf("expected 1 entry, but got %d", len(pfxEntries.Entries))
	}

	want := entries[2]
	if pfxEntries.Entries[0].Partition != want.Partition {
		t.Fatalf("expected Namespace %s, got %s", want.Namespace, pfxEntries.Entries[0].Namespace)
	}
	if pfxEntries.Entries[0].Key != want.Key {
		t.Fatalf("expected Key %s, got %s", want.Key, pfxEntries.Entries[0].Key)
	}
	if string(pfxEntries.Entries[0].Value) != string(want.Value) {
		t.Fatalf("expected Value %s, got %s", want.Value, pfxEntries.Entries[0].Value)
	}
}

func TestKVSEndpoint_KeyList_Partitioned(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)

	t.Parallel()
	dir1, s1 := testServer(t)
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForTestAgent(t, s1.RPC, "dc1")
	insertTestPartitions(t, s1)

	eastMeta := structs.EnterpriseMeta{Partition: "east"}
	defaultMeta := *structs.DefaultEnterpriseMetaInDefaultPartition()

	entries := []structs.DirEntry{
		{
			Key:            "foo/bar",
			Value:          []byte("1"),
			EnterpriseMeta: defaultMeta,
		},
		{
			Key:            "other/key",
			Value:          []byte("4"),
			EnterpriseMeta: defaultMeta,
		},
		{
			Key:            "another/key",
			Value:          []byte("5"),
			EnterpriseMeta: eastMeta,
		},
		{
			Key:            "foo/bar",
			Value:          []byte("3"),
			EnterpriseMeta: eastMeta,
		},
		{
			Key:            "foo/zip",
			Value:          []byte("2"),
			EnterpriseMeta: eastMeta,
		},
	}

	for i := 0; i < len(entries); i++ {
		arg := structs.KVSRequest{
			Datacenter: "dc1",
			Op:         api.KVSet,
			DirEnt:     entries[i],
		}
		var out bool
		if err := msgpackrpc.CallWithCodec(codec, "KVS.Apply", &arg, &out); err != nil {
			t.Fatalf("err: %v", err)
		}
	}

	// List keys across all namespaces
	getR := structs.KeyListRequest{
		Datacenter:     "dc1",
		Prefix:         "",
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: pbnamespace.WildcardName},
	}
	var defaultEntries structs.IndexedKeyList
	if err := msgpackrpc.CallWithCodec(codec, "KVS.ListKeys", &getR, &defaultEntries); err != nil {
		t.Fatalf("err: %v", err)
	}
	if len(defaultEntries.Keys) != 2 {
		t.Fatalf("expected 2 entries, but got %d", len(defaultEntries.Keys))
	}
	for i := 0; i < len(defaultEntries.Keys); i++ {
		got := defaultEntries.Keys[i]
		want := entries[i]

		if got != want.Key {
			t.Fatalf("expected Key %s, got %s", want.Key, got)
		}
	}

	// List keys in a single namespace
	getR = structs.KeyListRequest{
		Datacenter:     "dc1",
		Prefix:         "",
		EnterpriseMeta: eastMeta,
	}
	var fooEntries structs.IndexedKeyList
	if err := msgpackrpc.CallWithCodec(codec, "KVS.ListKeys", &getR, &fooEntries); err != nil {
		t.Fatalf("err: %v", err)
	}
	if len(fooEntries.Keys) != 3 {
		t.Fatalf("expected 3 entries, but got %d", len(fooEntries.Keys))
	}
	for i := 0; i < len(fooEntries.Keys); i++ {
		got := fooEntries.Keys[i]
		want := entries[i+2]

		if got != want.Key {
			t.Fatalf("expected Key %s, got %s", want.Key, got)
		}
	}

	// List keys in a single namespace by a prefix
	getR = structs.KeyListRequest{
		Datacenter:     "dc1",
		Prefix:         "another/",
		EnterpriseMeta: eastMeta,
	}
	var pfxEntries structs.IndexedKeyList
	if err := msgpackrpc.CallWithCodec(codec, "KVS.ListKeys", &getR, &pfxEntries); err != nil {
		t.Fatalf("err: %v", err)
	}
	if len(pfxEntries.Keys) != 1 {
		t.Fatalf("expected 1 entry, but got %d", len(pfxEntries.Keys))
	}

	want := entries[2]
	if pfxEntries.Keys[0] != want.Key {
		t.Fatalf("expected Key %s, got %s", want.Key, pfxEntries.Keys[0])
	}
}

func TestKVSEndpoint_List_ACLDeny_Partitioned(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)

	t.Parallel()
	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
		c.ACLsEnabled = true
		c.ACLInitialManagementToken = "root"
		c.ACLResolverSettings.ACLDefaultPolicy = "deny"
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForTestAgent(t, s1.RPC, "dc1", testrpc.WithToken("root"))
	insertTestPartitions(t, s1)

	var testAPRule = `
partition "east" {
	namespace "default" {
		key "abe" {
			policy = "read"
		}
	}
}
`
	eastMeta := structs.EnterpriseMeta{Partition: "east"}
	token, err := upsertTestTokenWithPolicyRulesInEntMeta(codec, "root", "dc1", testAPRule, &eastMeta)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	kvArg := structs.KVSRequest{
		Datacenter: "dc1",
		Op:         api.KVSet,
		DirEnt: structs.DirEntry{
			Flags: 1,
		},
		WriteRequest: structs.WriteRequest{Token: "root"},
	}

	fooEntries := map[string]string{
		"abe": "foo val",
		"bar": "foo val",
		"foo": "foo val",
	}
	for k, v := range fooEntries {
		kvArg.DirEnt.Key = k
		kvArg.DirEnt.Value = []byte(v)
		kvArg.DirEnt.EnterpriseMeta = eastMeta

		var out bool
		if err := msgpackrpc.CallWithCodec(codec, "KVS.Apply", &kvArg, &out); err != nil {
			t.Fatalf("err: %v", err)
		}
	}

	defaultEntries := map[string]string{
		"abe":     "def val",
		"abe/cfg": "def val",
	}
	for k, v := range defaultEntries {
		kvArg.DirEnt.Key = k
		kvArg.DirEnt.Value = []byte(v)
		kvArg.DirEnt.EnterpriseMeta = *structs.DefaultEnterpriseMetaInDefaultPartition()

		var out bool
		if err := msgpackrpc.CallWithCodec(codec, "KVS.Apply", &kvArg, &out); err != nil {
			t.Fatalf("err: %v", err)
		}
	}

	// Listing a prefix in token's partition should only return matching key, since token doesn't have prefix rule
	getR := structs.KeyRequest{
		Datacenter:   "dc1",
		Key:          "abe",
		QueryOptions: structs.QueryOptions{Token: token.SecretID},
	}
	var dirent structs.IndexedDirEntries
	if err := msgpackrpc.CallWithCodec(codec, "KVS.List", &getR, &dirent); err != nil {
		t.Fatalf("err: %v", err)
	}

	if dirent.Index == 0 {
		t.Fatalf("expected index > 0")
	}
	if len(dirent.Entries) != 1 {
		t.Fatalf("expected 1 entry, got: %d", len(dirent.Entries))
	}
	for _, e := range dirent.Entries {
		if fooEntries[e.Key] != string(e.Value) {
			t.Fatalf("bad entry value: expected %s, got %s", defaultEntries[e.Key], e.Value)
		}
		if e.Partition != "east" {
			t.Fatalf("expected default ns, got %s", e.Namespace)
		}
	}

	// Listing a prefix with a wildcard ns and bootstrap token should list keys across namespaces
	getR = structs.KeyRequest{
		Datacenter:     "dc1",
		Key:            "abe",
		EnterpriseMeta: *structs.WildcardEnterpriseMetaInDefaultPartition(),
		QueryOptions:   structs.QueryOptions{Token: "root"},
	}
	if err := msgpackrpc.CallWithCodec(codec, "KVS.List", &getR, &dirent); err != nil {
		t.Fatalf("err: %v", err)
	}
	if dirent.Index == 0 {
		t.Fatalf("expected index > 0")
	}
	if len(dirent.Entries) != 2 {
		t.Fatalf("expected 3 entries, got: %d", len(dirent.Entries))
	}
	for _, e := range dirent.Entries {
		if string(e.Value) != defaultEntries[e.Key] {
			t.Fatalf("bad value: expected %s, got %s", defaultEntries[e.Key], e.Value)
		}
	}
}

func TestKVS_Apply_LockDelay_Partitioned(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)

	dir1, s1 := testServer(t)
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForTestAgent(t, s1.RPC, "dc1")
	insertTestPartitions(t, s1)

	// Create and invalidate a session with a lock.
	state := s1.fsm.State()
	if err := state.EnsureNode(1, &structs.Node{Node: "foo", Address: "127.0.0.1", Partition: "west"}); err != nil {
		t.Fatalf("err: %v", err)
	}
	session := &structs.Session{
		ID:             generateUUID(),
		Node:           "foo",
		LockDelay:      50 * time.Millisecond,
		EnterpriseMeta: *structs.DefaultEnterpriseMetaInPartition("west"),
	}
	if err := state.SessionCreate(2, session); err != nil {
		t.Fatalf("err: %v", err)
	}
	id := session.ID
	d := &structs.DirEntry{
		Key:            "test",
		Session:        id,
		EnterpriseMeta: *structs.DefaultEnterpriseMetaInPartition("west"),
	}
	if ok, err := state.KVSLock(3, d); err != nil || !ok {
		t.Fatalf("err: %v", err)
	}

	if err := state.SessionDestroy(4, id, nil); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Make a new session that is valid.
	if err := state.SessionCreate(5, session); err != nil {
		t.Fatalf("err: %v", err)
	}
	validID := session.ID

	// Create session and key with same ID/key in different ns
	westMeta := structs.EnterpriseMeta{Partition: "west"}
	session.EnterpriseMeta = westMeta
	d.EnterpriseMeta = westMeta

	if err := state.SessionCreate(6, session); err != nil {
		t.Fatalf("err: %v", err)
	}
	if ok, err := state.KVSLock(7, d); err != nil || !ok {
		t.Fatalf("err: %v", err)
	}

	arg := structs.KVSRequest{
		Datacenter: "dc1",
		Op:         api.KVLock,
		DirEnt: structs.DirEntry{
			Key:            "test",
			Session:        validID,
			EnterpriseMeta: westMeta,
		},
	}
	var out bool
	if err := msgpackrpc.CallWithCodec(codec, "KVS.Apply", &arg, &out); err != nil {
		t.Fatalf("err: %v", err)
	}

	if out != true {
		t.Fatalf("should acquire")
	}
}

func TestKVS_Enterprise_InferPartition(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	initialManagementToken := "4c24fa41-31e6-4088-b93e-4d4b0049e005"

	dir, srv := testServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
		c.ACLsEnabled = true
		c.ACLInitialManagementToken = initialManagementToken
		c.ACLResolverSettings.ACLDefaultPolicy = "deny"
	})

	defer os.RemoveAll(dir)
	defer srv.Shutdown()

	codec := rpcClient(t, srv)

	defer codec.Close()

	testrpc.WaitForLeader(t, srv.RPC, "dc1")
	waitForLeaderEstablishment(t, srv)

	insertTestPartitions(t, srv)
	var testAPRule = `
partition "east" {
	namespace "default" {
		key "infer" {
			policy = "write"
		}
	}
}
`

	eastMeta := structs.EnterpriseMeta{Partition: "east"}
	eastToken, err := upsertTestTokenWithPolicyRulesInEntMeta(codec, initialManagementToken, "dc1", testAPRule, &eastMeta)
	require.NoError(t, err)

	t.Run("Apply", func(t *testing.T) {
		request := structs.KVSRequest{
			Datacenter: "dc1",
			Op:         api.KVSet,
			DirEnt: structs.DirEntry{
				Key:   "infer",
				Value: []byte("bar"),
			},
			WriteRequest: structs.WriteRequest{Token: eastToken.SecretID},
		}

		var out bool
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "KVS.Apply", &request, &out))

		_, entry, err := srv.fsm.State().KVSGet(nil, "infer", &eastMeta)
		require.NoError(t, err)
		require.NotNil(t, entry)
		require.Equal(t, []byte("bar"), entry.Value)
		require.Equal(t, "east", entry.Partition)
		require.Equal(t, "default", entry.Namespace)
	})

	t.Run("Get", func(t *testing.T) {
		request := structs.KeyRequest{
			Datacenter:   "dc1",
			QueryOptions: structs.QueryOptions{Token: eastToken.SecretID},
			Key:          "infer",
		}

		var out structs.IndexedDirEntries
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "KVS.Get", &request, &out))
		require.Len(t, out.Entries, 1, "KV Entries: %+v", out.Entries)
		require.Equal(t, "infer", out.Entries[0].Key)
		require.Equal(t, []byte("bar"), out.Entries[0].Value)
		require.Equal(t, "east", out.Entries[0].EnterpriseMeta.Partition)
		require.Equal(t, "default", out.Entries[0].EnterpriseMeta.Namespace)
	})

	t.Run("List", func(t *testing.T) {
		request := structs.KeyRequest{
			Datacenter:   "dc1",
			QueryOptions: structs.QueryOptions{Token: eastToken.SecretID},
		}

		var out structs.IndexedDirEntries
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "KVS.List", &request, &out))
		require.Len(t, out.Entries, 1, "KV Entries: %+v", out.Entries)
		require.Equal(t, "infer", out.Entries[0].Key)
		require.Equal(t, []byte("bar"), out.Entries[0].Value)
		require.Equal(t, "east", out.Entries[0].EnterpriseMeta.Partition)
		require.Equal(t, "default", out.Entries[0].EnterpriseMeta.Namespace)
	})

	t.Run("ListKeys", func(t *testing.T) {
		request := structs.KeyListRequest{
			Datacenter:   "dc1",
			QueryOptions: structs.QueryOptions{Token: eastToken.SecretID},
		}

		var out structs.IndexedKeyList
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "KVS.ListKeys", &request, &out))
		require.Len(t, out.Keys, 1)
		require.Equal(t, "infer", out.Keys[0])
	})

}
