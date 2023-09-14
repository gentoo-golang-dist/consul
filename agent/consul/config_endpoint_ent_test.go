//go:build consulent
// +build consulent

package consul

import (
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/proto/private/pbpartition"

	"github.com/stretchr/testify/require"

	msgpackrpc "github.com/hashicorp/consul-net-rpc/net-rpc-msgpackrpc"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/testrpc"
)

func makeResourceName(prefix, ap, ns string) string {
	return fmt.Sprintf("%s-%s-%s", prefix, ap, ns)
}

func makeServiceRuleHelper(partition string, namespace string, resource, resourceName, rule string) string {
	resourcePart := makeNestedHelper(resource, resourceName, rule)
	namespacePart := makeNestedHelper("namespace", namespace, resourcePart)
	partitionPart := makeNestedHelper("partition", partition, namespacePart)
	return partitionPart
}

func makeConfigAccessTokenMatrix(t *testing.T, s *entTestEndpointServer, testPartitions []string, testNamespaces []string, resource, prefix string) (map[string]map[string]*structs.ACLToken, map[string]map[string]*structs.ACLToken) {
	writeTokenMap := map[string]map[string]*structs.ACLToken{}
	readTokenMap := map[string]map[string]*structs.ACLToken{}
	for _, ap := range testPartitions {
		writeTokenMap[ap] = map[string]*structs.ACLToken{}
		readTokenMap[ap] = map[string]*structs.ACLToken{}
		for _, ns := range testNamespaces {
			var rules string
			resourceName := makeResourceName(prefix, ap, ns)
			rules = makeServiceRuleHelper(ap, ns, resource, resourceName, "policy = \"write\"")
			writeToken, err := upsertTestTokenWithPolicyRulesInEntMeta(s.codec, TestDefaultInitialManagementToken, "dc1",
				rules,
				&acl.EnterpriseMeta{Namespace: ns, Partition: ap})
			require.NoError(t, err)
			writeTokenMap[ap][ns] = writeToken

			rules = makeServiceRuleHelper(ap, ns, resource, resourceName, "policy = \"read\"")
			readToken, err := upsertTestTokenWithPolicyRulesInEntMeta(s.codec, TestDefaultInitialManagementToken, "dc1",
				rules,
				&acl.EnterpriseMeta{Namespace: ns, Partition: ap})
			require.NoError(t, err)
			readTokenMap[ap][ns] = readToken
		}
	}
	return readTokenMap, writeTokenMap
}

func makeConfigPrefixAccessTokenMatrix(t *testing.T, s *entTestEndpointServer, testPartitions []string, testNamespaces []string, resource, prefix string) (map[string]map[string]*structs.ACLToken, map[string]map[string]*structs.ACLToken) {
	writeTokenMap := map[string]map[string]*structs.ACLToken{}
	readTokenMap := map[string]map[string]*structs.ACLToken{}
	for _, ap := range testPartitions {
		writeTokenMap[ap] = map[string]*structs.ACLToken{}
		readTokenMap[ap] = map[string]*structs.ACLToken{}
		for _, ns := range testNamespaces {
			var rules string
			rules = makeServiceRuleHelper(ap, ns, resource, prefix, "policy = \"write\"")
			writeToken, err := upsertTestTokenWithPolicyRulesInEntMeta(s.codec, TestDefaultInitialManagementToken, "dc1",
				rules,
				&acl.EnterpriseMeta{Namespace: ns, Partition: ap})
			require.NoError(t, err)
			writeTokenMap[ap][ns] = writeToken

			rules = makeServiceRuleHelper(ap, ns, resource, prefix, "policy = \"read\"")
			readToken, err := upsertTestTokenWithPolicyRulesInEntMeta(s.codec, TestDefaultInitialManagementToken, "dc1",
				rules,
				&acl.EnterpriseMeta{Namespace: ns, Partition: ap})
			require.NoError(t, err)
			readTokenMap[ap][ns] = readToken
		}
	}
	return readTokenMap, writeTokenMap
}

func makeServiceConfigEntry(t *testing.T, s *entTestEndpointServer, name string, partition string, namespace string) {
	// Write to default and partition ns, where our token is valid
	{
		args := structs.ConfigEntryRequest{
			Datacenter: "dc1",
			Entry: &structs.ServiceConfigEntry{
				Name:           name,
				EnterpriseMeta: acl.EnterpriseMeta{Partition: partition, Namespace: namespace},
			},
			WriteRequest: structs.WriteRequest{Token: TestDefaultInitialManagementToken},
		}
		out := false
		require.NoError(t, msgpackrpc.CallWithCodec(s.codec, "ConfigEntry.Apply", &args, &out))
	}
}

func TestConfigEntry_Apply_Namespaced(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	dir1, s1 := testServer(t)
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")
	insertTestNamespaces(t, s1, "")

	// Create a service config entry through an RPC.
	updated := &structs.ServiceConfigEntry{
		Name:           "foo",
		EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
	}
	args := structs.ConfigEntryRequest{
		Datacenter: "dc1",
		Entry:      updated,
	}
	out := false
	require.NoError(t, msgpackrpc.CallWithCodec(codec, "ConfigEntry.Apply", &args, &out))
	require.True(t, out)

	// Ensure it was created in the state store.
	state := s1.fsm.State()
	_, entry, err := state.ConfigEntry(nil, structs.ServiceDefaults, "foo", updated.GetEnterpriseMeta())
	require.NoError(t, err)

	serviceConf, ok := entry.(*structs.ServiceConfigEntry)
	require.True(t, ok)
	require.Equal(t, "foo", serviceConf.Name)
	require.Equal(t, structs.ServiceDefaults, serviceConf.Kind)

	// Update it.
	updated = &structs.ServiceConfigEntry{
		Name: "foo",
		MeshGateway: structs.MeshGatewayConfig{
			Mode: structs.MeshGatewayModeLocal,
		},
		EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
	}
	args = structs.ConfigEntryRequest{
		Datacenter: "dc1",
		Op:         structs.ConfigEntryUpsertCAS,
		Entry:      updated,
	}
	require.NoError(t, msgpackrpc.CallWithCodec(codec, "ConfigEntry.Apply", &args, &out))
	require.False(t, out)

	args.Entry.GetRaftIndex().ModifyIndex = serviceConf.ModifyIndex
	require.NoError(t, msgpackrpc.CallWithCodec(codec, "ConfigEntry.Apply", &args, &out))
	require.True(t, out)

	// Ensure the update happened.
	state = s1.fsm.State()
	_, entry, err = state.ConfigEntry(nil, structs.ServiceDefaults, "foo", updated.GetEnterpriseMeta())
	require.NoError(t, err)

	serviceConf, ok = entry.(*structs.ServiceConfigEntry)
	require.True(t, ok)
	require.Equal(t, structs.ServiceDefaults, serviceConf.Kind)
	require.Equal(t, "foo", serviceConf.Name)
	require.Equal(t, "", serviceConf.Protocol)
	require.Equal(t, structs.ServiceDefaults, serviceConf.Kind)
}

// This test, like the other _Partitioned tests in this file, use ServiceConfigEntry as a proxy for all the various
// different resources under the theory that we test whether the *right* resource is applied to an object elsewhere, and the
// rule evaluation logic is covered in unit tests and the ACL endpoints. What is remaining to do here is get coverage
// on the partition specific changes that aren't covered by those. And that logic is pretty much uniformly making the same
// CanRead, etc calls no matter what the actual object.
// Otherwise the permutation space rapidly becomes untenably large.
func TestConfigEntry_Apply_ACLDeny_Partitioned(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	s := newEntACLEndpointServer(t)
	makePartitionMatrix(t, s, testPartitionsExt(), testNamespacesExt())
	_, writeTokenMap := makeConfigAccessTokenMatrix(t, s, testPartitions(), testNamespaces(), "service", "write-test")

	defaultMeta := structs.DefaultEnterpriseMetaInDefaultPartition()
	otherPartMeta := acl.EnterpriseMeta{Partition: "alpha", Namespace: "default"}

	// Try to write to default ap/ns, where our token is valid
	{
		args := structs.ConfigEntryRequest{
			Datacenter: "dc1",
			Entry: &structs.ServiceConfigEntry{
				Name:           "write-test-default-default",
				EnterpriseMeta: *defaultMeta,
			},
			WriteRequest: structs.WriteRequest{Token: writeTokenMap[defaultMeta.Partition][defaultMeta.Namespace].SecretID},
		}
		out := false
		require.NoError(t, msgpackrpc.CallWithCodec(s.codec, "ConfigEntry.Apply", &args, &out))
	}

	// Try a write to a different ap using default token
	{
		args := structs.ConfigEntryRequest{
			Datacenter: "dc1",
			Entry: &structs.ServiceConfigEntry{
				Name:           "foo",
				EnterpriseMeta: otherPartMeta,
			},
			WriteRequest: structs.WriteRequest{Token: writeTokenMap[defaultMeta.Partition][defaultMeta.Namespace].SecretID},
		}
		out := false
		err := msgpackrpc.CallWithCodec(s.codec, "ConfigEntry.Apply", &args, &out)
		if !acl.IsErrPermissionDenied(err) {
			t.Fatalf("err: %v", err)
		}
	}

	// Try a write to the default ap using different token
	{
		args := structs.ConfigEntryRequest{
			Datacenter: "dc1",
			Entry: &structs.ServiceConfigEntry{
				Name:           "foo",
				EnterpriseMeta: *defaultMeta,
			},
			WriteRequest: structs.WriteRequest{Token: writeTokenMap[otherPartMeta.Partition][otherPartMeta.Namespace].SecretID},
		}
		out := false
		err := msgpackrpc.CallWithCodec(s.codec, "ConfigEntry.Apply", &args, &out)
		if !acl.IsErrPermissionDenied(err) {
			t.Fatalf("err: %v", err)
		}
	}

	// Getting the original entry from the default namespace should succeed.
	{
		args := structs.ConfigEntryQuery{
			Kind:           structs.ServiceDefaults,
			Name:           "write-test-default-default",
			Datacenter:     "dc1",
			EnterpriseMeta: *defaultMeta,
			QueryOptions:   structs.QueryOptions{Token: writeTokenMap[defaultMeta.Partition][defaultMeta.Namespace].SecretID},
		}
		var out structs.ConfigEntryResponse
		require.NoError(t, msgpackrpc.CallWithCodec(s.codec, "ConfigEntry.Get", &args, &out))
	}
}

func TestConfigEntry_Apply_ACLDeny_Namespaced(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
		c.ACLsEnabled = true
		c.ACLInitialManagementToken = "root"
		c.ACLResolverSettings.ACLDefaultPolicy = "deny"
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	testrpc.WaitForTestAgent(t, s1.RPC, "dc1", testrpc.WithToken("root"))
	insertTestNamespaces(t, s1, "")

	codec := rpcClient(t, s1)
	defer codec.Close()

	var testNSRule = `
namespace "default" {
	service "foo" {
		policy = "write"
	}
}
`

	token, err := upsertTestTokenWithPolicyRules(codec, "root", "dc1", testNSRule)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	fooMeta := acl.EnterpriseMeta{Namespace: "foo"}

	// Try a write to default ns, where our token is valid
	{
		args := structs.ConfigEntryRequest{
			Datacenter: "dc1",
			Entry: &structs.ServiceConfigEntry{
				Name:           "foo",
				EnterpriseMeta: *structs.DefaultEnterpriseMetaInDefaultPartition(),
			},
			WriteRequest: structs.WriteRequest{Token: token.SecretID},
		}
		out := false
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "ConfigEntry.Apply", &args, &out))
	}

	// Try a write in a different ns
	{
		args := structs.ConfigEntryRequest{
			Datacenter: "dc1",
			Entry: &structs.ServiceConfigEntry{
				Name:           "foo",
				EnterpriseMeta: fooMeta,
			},
			WriteRequest: structs.WriteRequest{Token: token.SecretID},
		}
		out := false
		err = msgpackrpc.CallWithCodec(codec, "ConfigEntry.Apply", &args, &out)
		if !acl.IsErrPermissionDenied(err) {
			t.Fatalf("err: %v", err)
		}
	}

	// Getting the original entry from the default namespace should succeed.
	{
		args := structs.ConfigEntryQuery{
			Kind:           structs.ServiceDefaults,
			Name:           "foo",
			Datacenter:     "dc1",
			EnterpriseMeta: *structs.DefaultEnterpriseMetaInDefaultPartition(),
			QueryOptions:   structs.QueryOptions{Token: token.SecretID},
		}
		var out structs.ConfigEntryResponse
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "ConfigEntry.Get", &args, &out))
	}
}

func TestConfigEntry_Get_Namespaced(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	dir1, s1 := testServer(t)
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")
	insertTestNamespaces(t, s1, "")

	// Create a namespaced service in the state store to look up.
	entry := &structs.ServiceConfigEntry{
		Kind:           structs.ServiceDefaults,
		Name:           "foo",
		EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
	}
	state := s1.fsm.State()
	require.NoError(t, state.EnsureConfigEntry(2, entry))

	args := structs.ConfigEntryQuery{
		Kind:           structs.ServiceDefaults,
		Name:           "foo",
		Datacenter:     s1.config.Datacenter,
		EnterpriseMeta: entry.EnterpriseMeta,
	}
	var out structs.ConfigEntryResponse
	require.NoError(t, msgpackrpc.CallWithCodec(codec, "ConfigEntry.Get", &args, &out))

	serviceConf, ok := out.Entry.(*structs.ServiceConfigEntry)
	require.True(t, ok)
	require.Equal(t, "foo", serviceConf.Name)
	require.Equal(t, structs.ServiceDefaults, serviceConf.Kind)
}

func TestConfigEntry_Get_ACLDeny_Partitioned(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	s := newEntACLEndpointServer(t)
	makePartitionMatrix(t, s, testPartitionsExt(), testNamespacesExt())
	readTokenMap, _ := makeConfigAccessTokenMatrix(t, s, testPartitions(), testNamespaces(), "service", "GetACLDeny")

	defaultMeta := acl.EnterpriseMeta{Partition: "default", Namespace: "default"}
	otherPartMeta := acl.EnterpriseMeta{Partition: "alpha", Namespace: "default"}

	serviceName := makeResourceName("GetACLDeny", "default", "default")
	makeServiceConfigEntry(t, s, serviceName, "default", "default")

	// Getting that entry from the default namespace should succeed.
	{
		args := structs.ConfigEntryQuery{
			Kind:           structs.ServiceDefaults,
			Name:           serviceName,
			Datacenter:     "dc1",
			EnterpriseMeta: defaultMeta,
			QueryOptions:   structs.QueryOptions{Token: readTokenMap[defaultMeta.Partition][defaultMeta.Namespace].SecretID},
		}
		var out structs.ConfigEntryResponse
		require.NoError(t, msgpackrpc.CallWithCodec(s.codec, "ConfigEntry.Get", &args, &out))

	}

	// Get with a partition different in request should fail
	{
		args := structs.ConfigEntryQuery{
			Kind:           structs.ServiceDefaults,
			Name:           "write-test-default-default",
			Datacenter:     "dc1",
			EnterpriseMeta: defaultMeta,
			QueryOptions:   structs.QueryOptions{Token: readTokenMap[otherPartMeta.Partition][otherPartMeta.Namespace].SecretID},
		}
		var out structs.ConfigEntryResponse
		err := msgpackrpc.CallWithCodec(s.codec, "ConfigEntry.Get", &args, &out)
		if !acl.IsErrPermissionDenied(err) {
			t.Fatalf("err: %v, %v", err, out.Entry)
		}
	}
}

func TestConfigEntry_Get_ACLDeny_Namespaced(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
		c.ACLsEnabled = true
		c.ACLInitialManagementToken = "root"
		c.ACLResolverSettings.ACLDefaultPolicy = "deny"
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	testrpc.WaitForTestAgent(t, s1.RPC, "dc1", testrpc.WithToken("root"))
	insertTestNamespaces(t, s1, "")

	codec := rpcClient(t, s1)
	defer codec.Close()

	var testNSRule = `
namespace "default" {
	service "foo" {
		policy = "write"
	}
}
`

	token, err := upsertTestTokenWithPolicyRules(codec, "root", "dc1", testNSRule)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	fooMeta := acl.EnterpriseMeta{Namespace: "foo"}

	// Write to default ns, where our token is valid
	{
		args := structs.ConfigEntryRequest{
			Datacenter: "dc1",
			Entry: &structs.ServiceConfigEntry{
				Name:           "foo",
				EnterpriseMeta: *structs.DefaultEnterpriseMetaInDefaultPartition(),
			},
			WriteRequest: structs.WriteRequest{Token: token.SecretID},
		}
		out := false
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "ConfigEntry.Apply", &args, &out))
	}

	// Getting that entry from the default namespace should succeed.
	{
		args := structs.ConfigEntryQuery{
			Kind:           structs.ServiceDefaults,
			Name:           "foo",
			Datacenter:     "dc1",
			EnterpriseMeta: *structs.DefaultEnterpriseMetaInDefaultPartition(),
			QueryOptions:   structs.QueryOptions{Token: token.SecretID},
		}
		var out structs.ConfigEntryResponse
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "ConfigEntry.Get", &args, &out))

	}

	// Get with foo ns in request should fail
	{
		args := structs.ConfigEntryQuery{
			Kind:           structs.ServiceDefaults,
			Name:           "foo",
			Datacenter:     "dc1",
			EnterpriseMeta: fooMeta,
			QueryOptions:   structs.QueryOptions{Token: token.SecretID},
		}
		var out structs.ConfigEntryResponse
		err = msgpackrpc.CallWithCodec(codec, "ConfigEntry.Get", &args, &out)
		if !acl.IsErrPermissionDenied(err) {
			t.Fatalf("err: %v, %v", err, out.Entry)
		}
	}
}

func TestConfigEntry_List_Namespaced(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	dir1, s1 := testServer(t)
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")
	insertTestNamespaces(t, s1, "")

	// Create some dummy services in the state store to look up.
	state := s1.fsm.State()
	entries := structs.IndexedConfigEntries{
		Entries: []structs.ConfigEntry{
			&structs.ServiceConfigEntry{
				Kind: structs.ServiceDefaults,
				Name: "a",
			},
			&structs.ServiceConfigEntry{
				Kind: structs.ServiceDefaults,
				Name: "b",
			},
			&structs.ServiceConfigEntry{
				Kind:           structs.ServiceDefaults,
				Name:           "c",
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			},
			&structs.ServiceConfigEntry{
				Kind:           structs.ServiceDefaults,
				Name:           "d",
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			},
		},
	}
	require.NoError(t, state.EnsureConfigEntry(1, entries.Entries[0]))
	require.NoError(t, state.EnsureConfigEntry(2, entries.Entries[1]))
	require.NoError(t, state.EnsureConfigEntry(3, entries.Entries[2]))
	require.NoError(t, state.EnsureConfigEntry(4, entries.Entries[3]))

	// List all entries using the wildcard namespace first.
	{
		args := structs.ConfigEntryQuery{
			Kind:           structs.ServiceDefaults,
			Datacenter:     "dc1",
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "*"},
		}
		var out structs.IndexedConfigEntries
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "ConfigEntry.List", &args, &out))

		expected := structs.IndexedConfigEntries{
			Entries: entries.Entries,
		}
		expected.Kind = structs.ServiceDefaults
		expected.QueryMeta = out.QueryMeta
		require.Equal(t, expected, out)
	}

	// List entries in the default namespace.
	{
		args := structs.ConfigEntryQuery{
			Kind:       structs.ServiceDefaults,
			Datacenter: "dc1",
		}
		var out structs.IndexedConfigEntries
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "ConfigEntry.List", &args, &out))

		expected := structs.IndexedConfigEntries{
			Entries: []structs.ConfigEntry{entries.Entries[0], entries.Entries[1]},
		}
		expected.Kind = structs.ServiceDefaults
		expected.QueryMeta = out.QueryMeta
		require.Equal(t, expected, out)
	}

	// List entries in the custom namespace.
	{
		args := structs.ConfigEntryQuery{
			Kind:           structs.ServiceDefaults,
			Datacenter:     "dc1",
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		}
		var out structs.IndexedConfigEntries
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "ConfigEntry.List", &args, &out))

		expected := structs.IndexedConfigEntries{
			Entries: []structs.ConfigEntry{entries.Entries[2], entries.Entries[3]},
		}
		expected.Kind = structs.ServiceDefaults
		expected.QueryMeta = out.QueryMeta
		require.Equal(t, expected, out)
	}
}

func TestConfigEntry_List_Namespaced_Filter(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	dir1, s1 := testServer(t)
	t.Cleanup(func() { os.RemoveAll(dir1) })
	t.Cleanup(func() { s1.Shutdown() })
	codec := rpcClient(t, s1)
	t.Cleanup(func() { codec.Close() })

	testrpc.WaitForLeader(t, s1.RPC, "dc1")
	insertTestPartitions(t, s1)         // east, west
	insertTestNamespaces(t, s1, "east") // east/foo east/bar

	// Create services:
	// - In the two namespaces "foo" and "bar" in the "east" partition
	// - Total of 3 services per namespace.
	//   One service in each permissive mTLS mode ("", "strict", "permissive")
	state := s1.fsm.State()
	var idx uint64 = 1
	require.NoError(t, state.EnsureConfigEntry(idx, &structs.MeshConfigEntry{
		// Allow MutualTLSMode=permissive.
		AllowEnablingPermissiveMutualTLS: true,
		EnterpriseMeta:                   acl.EnterpriseMeta{Partition: "east"},
	}))
	idx++
	for _, ns := range []string{"foo", "bar"} {
		for _, mode := range []structs.MutualTLSMode{
			structs.MutualTLSModeDefault,
			structs.MutualTLSModeStrict,
			structs.MutualTLSModePermissive,
		} {
			e := &structs.ServiceConfigEntry{
				Kind:           structs.ServiceDefaults,
				Name:           fmt.Sprintf("svc-%s-%s-%s", mode, "east", ns),
				MutualTLSMode:  mode,
				EnterpriseMeta: acl.EnterpriseMeta{Partition: "east", Namespace: ns},
			}
			require.NoError(t, state.EnsureConfigEntry(idx, e))
			idx++
		}
	}

	cases := []struct {
		filter    string
		partition string
		namespace string
		expected  []string
	}{
		{
			filter: `MutualTLSMode != "asdfasdf"`,
			// no entries in the default partition
		},
		{
			filter:    `MutualTLSMode != "asdfasdf"`,
			partition: "east",
			// no entries in default namespace
		},
		{
			filter:    `MutualTLSMode == ""`,
			partition: "east",
			namespace: "foo",
			expected:  []string{"svc--east-foo"},
		},
		{
			filter:    `MutualTLSMode == "strict"`,
			partition: "east",
			namespace: "bar",
			expected:  []string{"svc-strict-east-bar"},
		},
		{
			filter:    `MutualTLSMode == "permissive"`,
			partition: "east",
			namespace: "foo",
			expected:  []string{"svc-permissive-east-foo"},
		},
		{
			filter:    `MutualTLSMode != "permissive"`,
			partition: "east",
			namespace: "bar",
			expected:  []string{"svc--east-bar", "svc-strict-east-bar"},
		},
		{
			filter:    `MutualTLSMode != "asdfasadf"`,
			partition: "east",
			namespace: "bar",
			expected: []string{
				"svc--east-bar",
				"svc-strict-east-bar",
				"svc-permissive-east-bar",
			},
		},
		{
			filter:    `MutualTLSMode == "asdfasadf"`,
			partition: "east",
			namespace: "bar",
			// no matches
		},
	}
	for _, c := range cases {
		c := c
		name := fmt.Sprintf("ptn-%s-ns-%s-%s", c.partition, c.namespace, c.filter)
		t.Run(name, func(t *testing.T) {
			args := structs.ConfigEntryQuery{
				Kind:       structs.ServiceDefaults,
				Datacenter: "dc1",
				QueryOptions: structs.QueryOptions{
					Filter: c.filter,
				},
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: c.partition,
					Namespace: c.namespace,
				},
			}

			var out structs.IndexedConfigEntries
			require.NoError(t, msgpackrpc.CallWithCodec(codec, "ConfigEntry.List", &args, &out))
			require.Len(t, out.Entries, len(c.expected))

			names := []string{}
			for _, e := range out.Entries {
				require.Equal(t, c.partition, e.GetEnterpriseMeta().Partition)
				require.Equal(t, c.namespace, e.GetEnterpriseMeta().Namespace)
				names = append(names, e.GetName())
			}
			require.ElementsMatch(t, c.expected, names)
		})
	}
}

func TestConfigEntry_List_ACLDeny_Partitioned(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	s := newEntACLEndpointServer(t)
	makePartitionMatrix(t, s, testPartitionsExt(), testNamespacesExt())
	readTokenMap, _ := makeConfigPrefixAccessTokenMatrix(t, s, testPartitions(), testNamespaces(), "service", "*")

	defaultMeta := acl.EnterpriseMeta{Partition: "default", Namespace: "default"}
	alphaPartMeta := acl.EnterpriseMeta{Partition: "alpha", Namespace: "default"}

	makeServiceConfigEntry(t, s, "foo", "default", "default")
	makeServiceConfigEntry(t, s, "bar", "default", "default")
	makeServiceConfigEntry(t, s, "baz", "alpha", "default")

	// Listing entries in the default partition should succeed.
	{
		args := structs.ConfigEntryQuery{
			Kind:           structs.ServiceDefaults,
			Name:           "foo",
			Datacenter:     "dc1",
			EnterpriseMeta: defaultMeta,
			QueryOptions:   structs.QueryOptions{Token: readTokenMap["default"]["default"].SecretID},
		}
		var out structs.IndexedConfigEntries
		require.NoError(t, msgpackrpc.CallWithCodec(s.codec, "ConfigEntry.List", &args, &out))
		require.Len(t, out.Entries, 2)
		require.Equal(t, "bar", out.Entries[0].GetName())
		require.Equal(t, "foo", out.Entries[1].GetName())

	}

	// List with alpha partition should return only one think
	{
		args := structs.ConfigEntryQuery{
			Kind:           structs.ServiceDefaults,
			Name:           "foo",
			Datacenter:     "dc1",
			EnterpriseMeta: alphaPartMeta,
			QueryOptions:   structs.QueryOptions{Token: readTokenMap["alpha"]["default"].SecretID},
		}
		var out structs.IndexedConfigEntries
		require.NoError(t, msgpackrpc.CallWithCodec(s.codec, "ConfigEntry.List", &args, &out))
		require.Len(t, out.Entries, 1)
		require.Equal(t, "baz", out.Entries[0].GetName())
	}
}

func TestConfigEntry_List_ACLDeny_Namespaced(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
		c.ACLsEnabled = true
		c.ACLInitialManagementToken = "root"
		c.ACLResolverSettings.ACLDefaultPolicy = "deny"
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	testrpc.WaitForTestAgent(t, s1.RPC, "dc1", testrpc.WithToken("root"))
	insertTestNamespaces(t, s1, "")

	codec := rpcClient(t, s1)
	defer codec.Close()

	var testNSRule = `
namespace "default" {
	service "foo" {
		policy = "write"
	}
	service "bar" {
		policy = "write"
	}
}
`

	token, err := upsertTestTokenWithPolicyRules(codec, "root", "dc1", testNSRule)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	fooMeta := acl.EnterpriseMeta{Namespace: "foo"}

	// Create some config entries.
	{
		args := structs.ConfigEntryRequest{
			Datacenter: "dc1",
			Entry: &structs.ServiceConfigEntry{
				Name:           "foo",
				EnterpriseMeta: *structs.DefaultEnterpriseMetaInDefaultPartition(),
			},
			WriteRequest: structs.WriteRequest{Token: token.SecretID},
		}
		out := false
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "ConfigEntry.Apply", &args, &out))
	}
	{
		args := structs.ConfigEntryRequest{
			Datacenter: "dc1",
			Entry: &structs.ServiceConfigEntry{
				Name:           "bar",
				EnterpriseMeta: *structs.DefaultEnterpriseMetaInDefaultPartition(),
			},
			WriteRequest: structs.WriteRequest{Token: token.SecretID},
		}
		out := false
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "ConfigEntry.Apply", &args, &out))
	}
	{
		args := structs.ConfigEntryRequest{
			Datacenter: "dc1",
			Entry: &structs.ServiceConfigEntry{
				Name:           "baz",
				EnterpriseMeta: fooMeta,
			},
			WriteRequest: structs.WriteRequest{Token: "root"},
		}
		out := false
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "ConfigEntry.Apply", &args, &out))
	}

	// Listing entries in the default namespace should succeed.
	{
		args := structs.ConfigEntryQuery{
			Kind:           structs.ServiceDefaults,
			Name:           "foo",
			Datacenter:     "dc1",
			EnterpriseMeta: *structs.DefaultEnterpriseMetaInDefaultPartition(),
			QueryOptions:   structs.QueryOptions{Token: token.SecretID},
		}
		var out structs.IndexedConfigEntries
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "ConfigEntry.List", &args, &out))
		require.Len(t, out.Entries, 2)
		require.Equal(t, "bar", out.Entries[0].GetName())
		require.Equal(t, "foo", out.Entries[1].GetName())
	}

	// List with foo namespace should return nothing
	{
		args := structs.ConfigEntryQuery{
			Kind:           structs.ServiceDefaults,
			Name:           "foo",
			Datacenter:     "dc1",
			EnterpriseMeta: fooMeta,
			QueryOptions:   structs.QueryOptions{Token: token.SecretID},
		}
		var out structs.IndexedConfigEntries
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "ConfigEntry.List", &args, &out))
		require.Len(t, out.Entries, 0)
	}
}

func TestConfigEntry_ListAll_Namespaced(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	dir1, s1 := testServer(t)
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")
	insertTestNamespaces(t, s1, "")

	// Create some dummy services in the state store to look up.
	state := s1.fsm.State()
	entries := structs.IndexedConfigEntries{
		Entries: []structs.ConfigEntry{
			&structs.ProxyConfigEntry{
				Kind: structs.ProxyDefaults,
				Name: "a",
			},
			&structs.ServiceConfigEntry{
				Kind: structs.ServiceDefaults,
				Name: "b",
			},
			&structs.ServiceConfigEntry{
				Kind:           structs.ServiceDefaults,
				Name:           "d",
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			},
		},
	}
	require.NoError(t, state.EnsureConfigEntry(1, entries.Entries[0]))
	require.NoError(t, state.EnsureConfigEntry(2, entries.Entries[1]))
	require.NoError(t, state.EnsureConfigEntry(4, entries.Entries[2]))

	// List all entries using the wildcard namespace first.
	{
		args := structs.ConfigEntryListAllRequest{
			Datacenter:     "dc1",
			Kinds:          structs.AllConfigEntryKinds,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "*"},
		}
		var out structs.IndexedGenericConfigEntries
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "ConfigEntry.ListAll", &args, &out))

		expected := structs.IndexedGenericConfigEntries{
			Entries: entries.Entries,
		}
		expected.QueryMeta = out.QueryMeta
		require.Equal(t, expected, out)
	}

	// List entries in the default namespace.
	{
		args := structs.ConfigEntryListAllRequest{
			Datacenter: "dc1",
			Kinds:      structs.AllConfigEntryKinds,
		}
		var out structs.IndexedGenericConfigEntries
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "ConfigEntry.ListAll", &args, &out))

		expected := structs.IndexedGenericConfigEntries{
			Entries: []structs.ConfigEntry{entries.Entries[0], entries.Entries[1]},
		}
		expected.QueryMeta = out.QueryMeta
		require.Equal(t, expected, out)
	}

	// List entries in the custom namespace.
	{
		args := structs.ConfigEntryListAllRequest{
			Datacenter:     "dc1",
			Kinds:          structs.AllConfigEntryKinds,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		}
		var out structs.IndexedGenericConfigEntries
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "ConfigEntry.ListAll", &args, &out))

		expected := structs.IndexedGenericConfigEntries{
			Entries: []structs.ConfigEntry{entries.Entries[2]},
		}
		expected.QueryMeta = out.QueryMeta
		require.Equal(t, expected, out)
	}
}

func TestConfigEntry_ListAll_ACLDeny_Partitioned(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	s := newEntACLEndpointServer(t)
	makePartitionMatrix(t, s, testPartitionsExt(), testNamespacesExt())
	readTokenMap, _ := makeConfigPrefixAccessTokenMatrix(t, s, testPartitions(), testNamespaces(), "service", "*")

	defaultMeta := acl.EnterpriseMeta{Partition: "default", Namespace: "default"}
	alphaPartMeta := acl.EnterpriseMeta{Partition: "alpha", Namespace: "default"}

	makeServiceConfigEntry(t, s, "foo", "default", "default")
	makeServiceConfigEntry(t, s, "bar", "default", "default")
	makeServiceConfigEntry(t, s, "baz", "alpha", "default")

	// Listing entries in the default partition should succeed.
	{
		args := structs.ConfigEntryListAllRequest{
			Datacenter:     "dc1",
			Kinds:          structs.AllConfigEntryKinds,
			EnterpriseMeta: defaultMeta,
			QueryOptions:   structs.QueryOptions{Token: readTokenMap["default"]["default"].SecretID},
		}
		var out structs.IndexedGenericConfigEntries
		require.NoError(t, msgpackrpc.CallWithCodec(s.codec, "ConfigEntry.ListAll", &args, &out))
		require.Len(t, out.Entries, 2)
		require.Equal(t, "bar", out.Entries[0].GetName())
		require.Equal(t, "foo", out.Entries[1].GetName())
	}

	// listings should be filtered by permissions
	{
		args := structs.ConfigEntryListAllRequest{
			Datacenter:     "dc1",
			Kinds:          structs.AllConfigEntryKinds,
			EnterpriseMeta: defaultMeta,
			QueryOptions:   structs.QueryOptions{Token: readTokenMap["alpha"]["default"].SecretID},
		}
		var out structs.IndexedGenericConfigEntries
		require.NoError(t, msgpackrpc.CallWithCodec(s.codec, "ConfigEntry.ListAll", &args, &out))
		require.Len(t, out.Entries, 0)
	}

	// Listing entries using the wildcard should only return foo/bar
	{
		args := structs.ConfigEntryListAllRequest{
			Datacenter:     "dc1",
			Kinds:          structs.AllConfigEntryKinds,
			EnterpriseMeta: alphaPartMeta,
			QueryOptions:   structs.QueryOptions{Token: readTokenMap["alpha"]["default"].SecretID},
		}
		var out structs.IndexedGenericConfigEntries
		require.NoError(t, msgpackrpc.CallWithCodec(s.codec, "ConfigEntry.ListAll", &args, &out))
		require.Len(t, out.Entries, 1)
		require.Equal(t, "baz", out.Entries[0].GetName())
	}
}

func TestConfigEntry_ListAll_ACLDeny_Namespaced(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
		c.ACLsEnabled = true
		c.ACLInitialManagementToken = "root"
		c.ACLResolverSettings.ACLDefaultPolicy = "deny"
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	testrpc.WaitForTestAgent(t, s1.RPC, "dc1", testrpc.WithToken("root"))
	insertTestNamespaces(t, s1, "")

	codec := rpcClient(t, s1)
	defer codec.Close()

	var testNSRule = `
namespace "default" {
	service "foo" {
		policy = "write"
	}
	service "bar" {
		policy = "write"
	}
}
`

	token, err := upsertTestTokenWithPolicyRules(codec, "root", "dc1", testNSRule)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	fooMeta := acl.EnterpriseMeta{Namespace: "foo"}

	// Create some config entries.
	{
		args := structs.ConfigEntryRequest{
			Datacenter: "dc1",
			Entry: &structs.ServiceConfigEntry{
				Name:           "foo",
				EnterpriseMeta: *structs.DefaultEnterpriseMetaInDefaultPartition(),
			},
			WriteRequest: structs.WriteRequest{Token: token.SecretID},
		}
		out := false
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "ConfigEntry.Apply", &args, &out))
	}
	{
		args := structs.ConfigEntryRequest{
			Datacenter: "dc1",
			Entry: &structs.ServiceConfigEntry{
				Name:           "bar",
				EnterpriseMeta: *structs.DefaultEnterpriseMetaInDefaultPartition(),
			},
			WriteRequest: structs.WriteRequest{Token: token.SecretID},
		}
		out := false
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "ConfigEntry.Apply", &args, &out))
	}
	{
		args := structs.ConfigEntryRequest{
			Datacenter: "dc1",
			Entry: &structs.ServiceConfigEntry{
				Name:           "baz",
				EnterpriseMeta: fooMeta,
			},
			WriteRequest: structs.WriteRequest{Token: "root"},
		}
		out := false
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "ConfigEntry.Apply", &args, &out))
	}

	// Listing entries in the default namespace should succeed.
	{
		args := structs.ConfigEntryListAllRequest{
			Datacenter:     "dc1",
			Kinds:          structs.AllConfigEntryKinds,
			EnterpriseMeta: *structs.DefaultEnterpriseMetaInDefaultPartition(),
			QueryOptions:   structs.QueryOptions{Token: token.SecretID},
		}
		var out structs.IndexedGenericConfigEntries
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "ConfigEntry.ListAll", &args, &out))
		require.Len(t, out.Entries, 2)
		require.Equal(t, "bar", out.Entries[0].GetName())
		require.Equal(t, "foo", out.Entries[1].GetName())
	}

	// Listing entries using the wildcard should only return foo/bar
	{
		args := structs.ConfigEntryListAllRequest{
			Datacenter:     "dc1",
			Kinds:          structs.AllConfigEntryKinds,
			EnterpriseMeta: *structs.WildcardEnterpriseMetaInDefaultPartition(),
			QueryOptions:   structs.QueryOptions{Token: token.SecretID},
		}
		var out structs.IndexedGenericConfigEntries
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "ConfigEntry.ListAll", &args, &out))
		require.Len(t, out.Entries, 2)
		require.Equal(t, "bar", out.Entries[0].GetName())
		require.Equal(t, "foo", out.Entries[1].GetName())
	}
}

func TestConfigEntry_Delete_Namespaced(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	dir1, s1 := testServer(t)
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")
	insertTestNamespaces(t, s1, "")

	// Create a dummy service in the state store to look up.
	entry := &structs.ServiceConfigEntry{
		Kind:           structs.ServiceDefaults,
		Name:           "foo",
		EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
	}
	state := s1.fsm.State()
	require.NoError(t, state.EnsureConfigEntry(1, entry))

	// Verify it's there.
	_, existing, err := state.ConfigEntry(nil, structs.ServiceDefaults, "foo", entry.GetEnterpriseMeta())
	require.NoError(t, err)

	serviceConf, ok := existing.(*structs.ServiceConfigEntry)
	require.True(t, ok)
	require.Equal(t, "foo", serviceConf.Name)
	require.Equal(t, structs.ServiceDefaults, serviceConf.Kind)

	// Delete.
	args := structs.ConfigEntryRequest{
		Datacenter: "dc1",
		Entry:      entry,
	}
	args.Entry = entry
	var out structs.ConfigEntryDeleteResponse
	require.NoError(t, msgpackrpc.CallWithCodec(codec, "ConfigEntry.Delete", &args, &out))

	// Verify the entry was deleted.
	_, existing, err = s1.fsm.State().ConfigEntry(nil, structs.ServiceDefaults, "foo", entry.GetEnterpriseMeta())
	require.NoError(t, err)
	require.Nil(t, existing)
}

func TestConfigEntry_Delete_ACLDeny_Partitioned(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	s := newEntACLEndpointServer(t)
	makePartitionMatrix(t, s, testPartitionsExt(), testNamespacesExt())
	_, writeTokenMap := makeConfigAccessTokenMatrix(t, s, testPartitions(), testNamespaces(), "service", "DeleteACLDeny")

	defaultMeta := acl.EnterpriseMeta{Partition: "default", Namespace: "default"}
	defaultServiceName := makeResourceName("DeleteACLDeny", "default", "default")
	makeServiceConfigEntry(t, s, defaultServiceName, "default", "default")

	alphaPartMeta := acl.EnterpriseMeta{Partition: "alpha", Namespace: "default"}
	alphaServiceName := makeResourceName("DeleteACLDeny", "alpha", "default")
	makeServiceConfigEntry(t, s, alphaServiceName, "alpha", "default")

	// A delete on the entry from another partition should fail.
	{
		args := structs.ConfigEntryRequest{
			Datacenter: "dc1",
			Entry: &structs.ServiceConfigEntry{
				Name:           defaultServiceName,
				EnterpriseMeta: defaultMeta,
			},
			WriteRequest: structs.WriteRequest{Token: writeTokenMap[alphaPartMeta.Partition][alphaPartMeta.Namespace].SecretID},
		}
		var out structs.ConfigEntryDeleteResponse
		err := msgpackrpc.CallWithCodec(s.codec, "ConfigEntry.Delete", &args, &out)
		if !acl.IsErrPermissionDenied(err) {
			t.Fatalf("err: %v", err)
		}
	}

	// The original entry should still be present.
	{
		args := structs.ConfigEntryQuery{
			Kind:           structs.ServiceDefaults,
			Name:           defaultServiceName,
			Datacenter:     "dc1",
			EnterpriseMeta: defaultMeta,
			QueryOptions:   structs.QueryOptions{Token: writeTokenMap[defaultMeta.Partition][defaultMeta.Namespace].SecretID},
		}
		var out structs.ConfigEntryResponse
		require.NoError(t, msgpackrpc.CallWithCodec(s.codec, "ConfigEntry.Get", &args, &out))
		require.NotNil(t, out.Entry)
	}

	// Delete the original entry.
	{
		args := structs.ConfigEntryRequest{
			Datacenter: "dc1",
			Entry: &structs.ServiceConfigEntry{
				Name:           defaultServiceName,
				EnterpriseMeta: defaultMeta,
			},
			WriteRequest: structs.WriteRequest{Token: writeTokenMap[defaultMeta.Partition][defaultMeta.Namespace].SecretID},
		}
		var out structs.ConfigEntryDeleteResponse
		require.NoError(t, msgpackrpc.CallWithCodec(s.codec, "ConfigEntry.Delete", &args, &out))
	}

	// The original entry should be gone.
	{
		args := structs.ConfigEntryQuery{
			Kind:           structs.ServiceDefaults,
			Name:           defaultServiceName,
			Datacenter:     "dc1",
			EnterpriseMeta: defaultMeta,
			QueryOptions:   structs.QueryOptions{Token: writeTokenMap[defaultMeta.Partition][defaultMeta.Namespace].SecretID},
		}
		var out structs.ConfigEntryResponse
		require.NoError(t, msgpackrpc.CallWithCodec(s.codec, "ConfigEntry.Get", &args, &out))
		require.Nil(t, out.Entry)
	}
}

func TestConfigEntry_Delete_ACLDeny_Namespaced(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
		c.ACLsEnabled = true
		c.ACLInitialManagementToken = "root"
		c.ACLResolverSettings.ACLDefaultPolicy = "deny"
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	testrpc.WaitForTestAgent(t, s1.RPC, "dc1", testrpc.WithToken("root"))
	insertTestNamespaces(t, s1, "")

	codec := rpcClient(t, s1)
	defer codec.Close()

	var testNSRule = `
namespace "default" {
	service "foo" {
		policy = "write"
	}
}
`

	token, err := upsertTestTokenWithPolicyRules(codec, "root", "dc1", testNSRule)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	fooMeta := acl.EnterpriseMeta{Namespace: "foo"}

	// Try a write to default ns, where our token is valid
	{
		args := structs.ConfigEntryRequest{
			Datacenter: "dc1",
			Entry: &structs.ServiceConfigEntry{
				Name:           "foo",
				EnterpriseMeta: *structs.DefaultEnterpriseMetaInDefaultPartition(),
			},
			WriteRequest: structs.WriteRequest{Token: token.SecretID},
		}
		out := false
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "ConfigEntry.Apply", &args, &out))
	}

	// A delete on the entry in another ns should fail.
	{
		args := structs.ConfigEntryRequest{
			Datacenter: "dc1",
			Entry: &structs.ServiceConfigEntry{
				Name:           "foo",
				EnterpriseMeta: fooMeta,
			},
			WriteRequest: structs.WriteRequest{Token: token.SecretID},
		}
		var out structs.ConfigEntryDeleteResponse
		err = msgpackrpc.CallWithCodec(codec, "ConfigEntry.Delete", &args, &out)
		if !acl.IsErrPermissionDenied(err) {
			t.Fatalf("err: %v", err)
		}
	}

	// The original entry should still be present.
	{
		args := structs.ConfigEntryQuery{
			Kind:           structs.ServiceDefaults,
			Name:           "foo",
			Datacenter:     "dc1",
			EnterpriseMeta: *structs.DefaultEnterpriseMetaInDefaultPartition(),
			QueryOptions:   structs.QueryOptions{Token: token.SecretID},
		}
		var out structs.ConfigEntryResponse
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "ConfigEntry.Get", &args, &out))
		require.NotNil(t, out.Entry)
	}

	// Delete the original entry.
	{
		args := structs.ConfigEntryRequest{
			Datacenter: "dc1",
			Entry: &structs.ServiceConfigEntry{
				Name:           "foo",
				EnterpriseMeta: *structs.DefaultEnterpriseMetaInDefaultPartition(),
			},
			WriteRequest: structs.WriteRequest{Token: token.SecretID},
		}
		var out structs.ConfigEntryDeleteResponse
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "ConfigEntry.Delete", &args, &out))
	}

	// The original entry should be gone.
	{
		args := structs.ConfigEntryQuery{
			Kind:           structs.ServiceDefaults,
			Name:           "foo",
			Datacenter:     "dc1",
			EnterpriseMeta: *structs.DefaultEnterpriseMetaInDefaultPartition(),
			QueryOptions:   structs.QueryOptions{Token: token.SecretID},
		}
		var out structs.ConfigEntryResponse
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "ConfigEntry.Get", &args, &out))
		require.Nil(t, out.Entry)
	}
}

func TestConfigEntry_ResolveServiceConfig_Partitioned(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	s := newEntACLEndpointServer(t)
	makePartitionMatrix(t, s, testPartitionsExt(), testNamespacesExt())
	readTokenMap, _ := makeConfigPrefixAccessTokenMatrix(t, s, testPartitions(), testNamespaces(), "service", "*")

	// Create dummy proxy/service configs in the state store to look up.
	state := s.srv.fsm.State()
	require.NoError(t, state.EnsureConfigEntry(1, &structs.ProxyConfigEntry{
		Kind: structs.ProxyDefaults,
		Name: structs.ProxyConfigGlobal,
		Config: map[string]interface{}{
			"foo": 1,
		},
	}))
	require.NoError(t, state.EnsureConfigEntry(2, &structs.ServiceConfigEntry{
		Kind:     structs.ServiceDefaults,
		Name:     "foo",
		Protocol: "http",
	}))
	require.NoError(t, state.EnsureConfigEntry(3, &structs.ServiceConfigEntry{
		Kind:           structs.ServiceDefaults,
		Name:           "bar",
		Protocol:       "http",
		EnterpriseMeta: acl.EnterpriseMeta{Partition: "alpha"},
	}))
	require.NoError(t, state.EnsureConfigEntry(4, &structs.ServiceConfigEntry{
		Kind:           structs.ServiceDefaults,
		Name:           "baz",
		Protocol:       "grpc",
		EnterpriseMeta: acl.EnterpriseMeta{Partition: "alpha"},
	}))

	// Make a service request with one upstream in the namespace and one upstream outside it.
	entMeta := acl.DefaultEnterpriseMeta()
	args := structs.ServiceConfigRequest{
		Name:       "bar",
		Datacenter: s.srv.config.Datacenter,
		UpstreamServiceNames: []structs.PeeredServiceName{
			{ServiceName: structs.NewServiceName("foo", entMeta)},
			{ServiceName: structs.NewServiceName("baz", entMeta)},
		},
		EnterpriseMeta: *entMeta,
		QueryOptions:   structs.QueryOptions{Token: readTokenMap["default"]["default"].SecretID},
	}
	var out structs.ServiceConfigResponse
	require.NoError(t, msgpackrpc.CallWithCodec(s.codec, "ConfigEntry.ResolveServiceConfig", &args, &out))

	expected := structs.ServiceConfigResponse{
		ProxyConfig: map[string]interface{}{
			"foo": int64(1),
		},
		UpstreamConfigs: structs.OpaqueUpstreamConfigs{
			{
				Upstream: structs.PeeredServiceName{
					ServiceName: structs.NewServiceName("foo", entMeta),
				},
				Config: map[string]interface{}{
					"protocol": "http",
				},
			},
		},
		// Don't know what this is deterministically
		QueryMeta: out.QueryMeta,
	}
	require.ElementsMatch(t, expected.UpstreamConfigs, out.UpstreamConfigs)
	require.Equal(t, expected.ProxyConfig, out.ProxyConfig)

	// Check the generated proxy config against the one from proxy-defaults.
	_, entry, err := s.srv.fsm.State().ConfigEntry(nil, structs.ProxyDefaults, structs.ProxyConfigGlobal, structs.DefaultEnterpriseMetaInDefaultPartition())
	require.NoError(t, err)
	require.NotNil(t, entry)
	proxyConf, ok := entry.(*structs.ProxyConfigEntry)
	require.True(t, ok)
	require.Equal(t, map[string]interface{}{"foo": 1}, proxyConf.Config)
}

func TestConfigEntry_ResolveServiceConfig_Namespaced(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	dir1, s1 := testServer(t)
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")
	insertTestNamespaces(t, s1, "")

	// Create dummy proxy/service configs in the state store to look up.
	state := s1.fsm.State()
	require.NoError(t, state.EnsureConfigEntry(1, &structs.ProxyConfigEntry{
		Kind: structs.ProxyDefaults,
		Name: structs.ProxyConfigGlobal,
		Config: map[string]interface{}{
			"foo": 1,
		},
	}))
	require.NoError(t, state.EnsureConfigEntry(2, &structs.ServiceConfigEntry{
		Kind:     structs.ServiceDefaults,
		Name:     "foo",
		Protocol: "http",
	}))
	require.NoError(t, state.EnsureConfigEntry(3, &structs.ServiceConfigEntry{
		Kind:           structs.ServiceDefaults,
		Name:           "bar",
		Protocol:       "http",
		EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
	}))
	require.NoError(t, state.EnsureConfigEntry(4, &structs.ServiceConfigEntry{
		Kind:           structs.ServiceDefaults,
		Name:           "baz",
		Protocol:       "grpc",
		EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
	}))

	// Make a service request with one upstream in the namespace and one upstream outside it.
	entMeta := acl.EnterpriseMeta{Namespace: "foo"}
	args := structs.ServiceConfigRequest{
		Name:       "bar",
		Datacenter: s1.config.Datacenter,
		UpstreamServiceNames: []structs.PeeredServiceName{
			{ServiceName: structs.NewServiceName("foo", &entMeta)},
			{ServiceName: structs.NewServiceName("baz", &entMeta)},
		},
		EnterpriseMeta: entMeta,
	}
	var out structs.ServiceConfigResponse
	require.NoError(t, msgpackrpc.CallWithCodec(codec, "ConfigEntry.ResolveServiceConfig", &args, &out))

	expected := structs.ServiceConfigResponse{
		ProxyConfig: map[string]interface{}{
			"foo":      int64(1),
			"protocol": "http",
		},
		UpstreamConfigs: structs.OpaqueUpstreamConfigs{
			{
				Upstream: structs.PeeredServiceName{
					ServiceName: structs.NewServiceName("baz", &entMeta),
				},
				Config: map[string]interface{}{
					"protocol": "grpc",
				},
			},
		},
		// Don't know what this is deterministically
		QueryMeta: out.QueryMeta,
	}
	require.ElementsMatch(t, expected.UpstreamConfigs, out.UpstreamConfigs)
	require.Equal(t, expected.ProxyConfig, out.ProxyConfig)

	// Check the generated proxy config against the one from proxy-defaults.
	_, entry, err := s1.fsm.State().ConfigEntry(nil, structs.ProxyDefaults, structs.ProxyConfigGlobal, structs.DefaultEnterpriseMetaInDefaultPartition())
	require.NoError(t, err)
	require.NotNil(t, entry)
	proxyConf, ok := entry.(*structs.ProxyConfigEntry)
	require.True(t, ok)
	require.Equal(t, map[string]interface{}{"foo": 1}, proxyConf.Config)
}

func TestConfigEntry_ResolveServiceConfig_CrossNamespace(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	dir1, s1 := testServer(t)
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")
	insertTestNamespaces(t, s1, "")

	// Create dummy proxy/service configs in the state store to look up.
	state := s1.fsm.State()
	require.NoError(t, state.EnsureConfigEntry(1, &structs.ProxyConfigEntry{
		Kind: structs.ProxyDefaults,
		Name: structs.ProxyConfigGlobal,
		MeshGateway: structs.MeshGatewayConfig{
			Mode: structs.MeshGatewayModeLocal,
		},
		Config: map[string]interface{}{
			"foo": 1,
		},
	}))
	require.NoError(t, state.EnsureConfigEntry(2, &structs.ServiceConfigEntry{
		Kind:     structs.ServiceDefaults,
		Name:     "foo",
		Protocol: "http",
	}))
	require.NoError(t, state.EnsureConfigEntry(3, &structs.ServiceConfigEntry{
		Kind:           structs.ServiceDefaults,
		Name:           "bar",
		Protocol:       "http",
		EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
	}))
	require.NoError(t, state.EnsureConfigEntry(4, &structs.ServiceConfigEntry{
		Kind:           structs.ServiceDefaults,
		Name:           "baz",
		Protocol:       "grpc",
		EnterpriseMeta: acl.EnterpriseMeta{Namespace: "bar"},
	}))

	entMeta := acl.EnterpriseMeta{Namespace: "bar"}
	upstream := structs.PeeredServiceName{
		ServiceName: structs.NewServiceName("baz", &entMeta),
	}

	// Make a service request with one upstream in the namespace and one upstream outside it.
	args := structs.ServiceConfigRequest{
		Name:                 "bar",
		Datacenter:           s1.config.Datacenter,
		UpstreamServiceNames: []structs.PeeredServiceName{upstream},
		EnterpriseMeta:       acl.EnterpriseMeta{Namespace: "foo"},
	}
	var out structs.ServiceConfigResponse
	require.NoError(t, msgpackrpc.CallWithCodec(codec, "ConfigEntry.ResolveServiceConfig", &args, &out))

	expected := structs.ServiceConfigResponse{
		ProxyConfig: map[string]interface{}{
			"foo":      int64(1),
			"protocol": "http",
		},
		UpstreamConfigs: structs.OpaqueUpstreamConfigs{
			{
				Upstream: structs.PeeredServiceName{
					ServiceName: structs.NewServiceName(
						structs.WildcardSpecifier,
						acl.DefaultEnterpriseMeta().WithWildcardNamespace()),
				},
				Config: map[string]interface{}{
					"mesh_gateway": map[string]interface{}{
						"Mode": "local",
					},
				},
			},
			{
				Upstream: upstream,
				Config: map[string]interface{}{
					"protocol": "grpc",
					"mesh_gateway": map[string]interface{}{
						"Mode": "local",
					},
				},
			},
		},
		// Don't know what this is deterministically
		QueryMeta: out.QueryMeta,
	}
	require.ElementsMatch(t, expected.UpstreamConfigs, out.UpstreamConfigs)
	require.Equal(t, expected.ProxyConfig, out.ProxyConfig)

	// Check the generated proxy config against the one from proxy-defaults.
	_, entry, err := s1.fsm.State().ConfigEntry(nil, structs.ProxyDefaults, structs.ProxyConfigGlobal, structs.DefaultEnterpriseMetaInDefaultPartition())
	require.NoError(t, err)
	require.NotNil(t, entry)
	proxyConf, ok := entry.(*structs.ProxyConfigEntry)
	require.True(t, ok)
	require.Equal(t, map[string]interface{}{"foo": 1}, proxyConf.Config)
}

func TestConfigEntry_Enterprise_InferNamespace(t *testing.T) {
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

	fooMeta := acl.EnterpriseMeta{Namespace: "foo"}

	t.Run("Apply", func(t *testing.T) {
		args := structs.ConfigEntryRequest{
			Datacenter: "dc1",
			Entry: &structs.ServiceConfigEntry{
				Name:     "foo",
				Protocol: "http",
			},
			WriteRequest: structs.WriteRequest{Token: fooToken.SecretID},
		}
		out := false
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "ConfigEntry.Apply", &args, &out))
		require.True(t, out)

		state := srv.fsm.State()
		_, entry, err := state.ConfigEntry(nil, structs.ServiceDefaults, "foo", &fooMeta)
		require.NoError(t, err)

		serviceConf, ok := entry.(*structs.ServiceConfigEntry)
		require.True(t, ok)
		require.Equal(t, "foo", serviceConf.Name)
		require.Equal(t, structs.ServiceDefaults, serviceConf.Kind)
		require.Equal(t, "http", serviceConf.Protocol)
	})

	t.Run("Get", func(t *testing.T) {
		args := structs.ConfigEntryQuery{
			Kind:         structs.ServiceDefaults,
			Name:         "foo",
			Datacenter:   "dc1",
			QueryOptions: structs.QueryOptions{Token: fooToken.SecretID},
		}
		var out structs.ConfigEntryResponse
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "ConfigEntry.Get", &args, &out))

		serviceConf, ok := out.Entry.(*structs.ServiceConfigEntry)
		require.True(t, ok)
		require.Equal(t, "foo", serviceConf.Name)
		require.Equal(t, structs.ServiceDefaults, serviceConf.Kind)
	})

	t.Run("ListAll", func(t *testing.T) {
		args := structs.ConfigEntryListAllRequest{
			Datacenter:   "dc1",
			Kinds:        structs.AllConfigEntryKinds,
			QueryOptions: structs.QueryOptions{Token: fooToken.SecretID},
		}
		var out structs.IndexedGenericConfigEntries
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "ConfigEntry.ListAll", &args, &out))
		require.Len(t, out.Entries, 1, "Config Entries: %+v", out.Entries)
		require.Equal(t, "foo", out.Entries[0].GetName())
		require.Equal(t, structs.ServiceDefaults, out.Entries[0].GetKind())
	})

	t.Run("Delete", func(t *testing.T) {
		args := structs.ConfigEntryRequest{
			Datacenter: "dc1",
			Entry: &structs.ServiceConfigEntry{
				Name:     "foo",
				Protocol: "http",
			},
			WriteRequest: structs.WriteRequest{Token: fooToken.SecretID},
		}
		var out structs.ConfigEntryDeleteResponse
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "ConfigEntry.Delete", &args, &out))

		// Verify the entry was deleted.
		_, existing, err := srv.fsm.State().ConfigEntry(nil, structs.ServiceDefaults, "foo", &fooMeta)
		require.NoError(t, err)
		require.Nil(t, existing)
	})
}

func TestConfigEntry_ExportsACLs(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}
	maybeSkipEntTest(t)

	_, srv, codec := testACLServerWithConfig(t, nil, false)
	waitForLeaderEstablishment(t, srv)
	testrpc.WaitForLeader(t, srv.RPC, "dc1")

	var token string
	// Setup:
	// - One instance of a db service
	// - Export db service in default partition to frontend partition
	// - Frontend partition
	// - Token with api service identity in frontend partition
	{
		regReqs := []structs.RegisterRequest{
			{
				Datacenter: "dc1",
				Node:       "foo",
				Address:    "127.0.0.1",
				Service: &structs.NodeService{
					ID:      "db",
					Service: "db",
				},
				WriteRequest: structs.WriteRequest{Token: TestDefaultInitialManagementToken},
			},
			{
				Datacenter: "dc1",
				Node:       "foo",
				Address:    "127.0.0.1",
				Service: &structs.NodeService{
					ID:      "db-sidecar-proxy-custom-name",
					Service: "db-sidecar-proxy-custom-name",
					Port:    21000,
					Kind:    structs.ServiceKindConnectProxy,
					Proxy: structs.ConnectProxyConfig{
						DestinationServiceName: "db",
					},
				},
				WriteRequest: structs.WriteRequest{Token: TestDefaultInitialManagementToken},
			},
		}
		for _, req := range regReqs {
			var out struct{}
			require.NoError(t, msgpackrpc.CallWithCodec(codec, "Catalog.Register", &req, &out))
		}

		cfgReq := structs.ConfigEntryRequest{
			Datacenter: "dc1",
			Entry: &structs.ExportedServicesConfigEntry{
				Name: "default",
				Services: []structs.ExportedService{
					{
						Name:      "db",
						Namespace: "default",
						Consumers: []structs.ServiceConsumer{
							{
								Partition: "backend",
							},
						},
					},
					{
						Name:      "*",
						Namespace: "default",
						Consumers: []structs.ServiceConsumer{
							{
								Partition: "frontend",
							},
						},
					},
				},
			},
			WriteRequest: structs.WriteRequest{Token: TestDefaultInitialManagementToken},
		}
		var cfgResp bool
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "ConfigEntry.Apply", &cfgReq, &cfgResp))

		apReq := pbpartition.PartitionWriteRequest{
			Partition: &pbpartition.Partition{Name: "frontend"},
		}
		respRaw, err := srv.raftApplyProtobuf(structs.PartitionWriteRequestType, &apReq)
		require.NoError(t, err)
		require.Nil(t, respRaw)

		tt, err := upsertTestToken(codec, TestDefaultInitialManagementToken, "dc1", func(t *structs.ACLToken) {
			t.ServiceIdentities = []*structs.ACLServiceIdentity{
				{ServiceName: "api"},
			}
			t.EnterpriseMeta = acl.EnterpriseMeta{Partition: "frontend"}
		})
		require.NoError(t, err)
		token = tt.SecretID
	}

	args := structs.ServiceSpecificRequest{
		ServiceName:    "db",
		Datacenter:     "dc1",
		EnterpriseMeta: *structs.DefaultEnterpriseMetaInDefaultPartition(),
		QueryOptions:   structs.QueryOptions{Token: token},
	}

	// Read the typical instance
	resp := structs.IndexedCheckServiceNodes{}
	require.NoError(t, msgpackrpc.CallWithCodec(codec, "Health.ServiceNodes", &args, &resp))

	// Exporting services should allow reading default/default/db with service identity frontend/default/api.
	// This requires authorizing both ServiceRead and NodeRead.
	require.Len(t, resp.Nodes, 1)
	require.Equal(t, "db", resp.Nodes[0].Service.Service)

	// Read the connect instance
	args.Connect = true
	resp = structs.IndexedCheckServiceNodes{}
	require.NoError(t, msgpackrpc.CallWithCodec(codec, "Health.ServiceNodes", &args, &resp))

	// Exporting services should allow reading both db and its proxy.
	require.Len(t, resp.Nodes, 1)
	require.Equal(t, "db-sidecar-proxy-custom-name", resp.Nodes[0].Service.Service)
}
