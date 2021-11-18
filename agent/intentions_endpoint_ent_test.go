//go:build consulent
// +build consulent

package agent

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/hashicorp/consul/testrpc"
)

func TestEnterprise_IntentionList(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	a := NewTestAgent(t, TestACLConfigWithParams(nil))
	defer a.Shutdown()

	testrpc.WaitForTestAgent(t, a.RPC, "dc1", testrpc.WithToken(TestDefaultMasterToken))

	fooToken, part1Token, part1fooToken := makeTenantedTokens(t, a)

	// Create some intentions for the tests to use
	for _, v := range []struct {
		src, dst string
	}{
		{"default/alpha", "default/beta"},
		{"foo/alpha", "default/beta"},
		{"default/alpha", "foo/beta"},
		{"foo/alpha", "foo/beta"},
		{"foo/*", "default/*"},
		{"foo/*", "*/*"},
		{"*/*", "*/*"},
		// with partitions
		{"part1/default/alpha", "part1/default/beta"},
		{"part1/foo/alpha", "part1/default/beta"},
		{"part1/default/alpha", "part1/foo/beta"},
		{"part1/foo/alpha", "part1/foo/beta"},
		{"part1/foo/*", "part1/default/*"},
		{"part1/foo/*", "part1/*/*"},
		{"part1/*/*", "part1/foo/*"},
		// cross-partition
		{"part1/default/alpha", "default/default/beta"},
		{"part1/foo/*", "default/foo/*"},
		{"part1/*/*", "default/foo/*"},
		{"part1/foo/*", "default/*/*"},
		{"part1/*/*", "default/*/*"},
		{"default/*/*", "part1/*/*"},
	} {
		req := structs.IntentionRequest{
			Datacenter: "dc1",
			Op:         structs.IntentionOpCreate,
			Intention:  structs.TestIntention(t),
			WriteRequest: structs.WriteRequest{
				Token: TestDefaultMasterToken,
			},
		}
		srcAP, srcNS, srcName, err := parseIntentionStringComponent(v.src, nil)
		require.NoError(t, err)
		dstAP, dstNS, dstName, err := parseIntentionStringComponent(v.dst, nil)
		require.NoError(t, err)
		req.Intention.SourcePartition = srcAP
		req.Intention.SourceNS = srcNS
		req.Intention.SourceName = srcName
		req.Intention.DestinationPartition = dstAP
		req.Intention.DestinationNS = dstNS
		req.Intention.DestinationName = dstName
		var reply string
		require.Nil(t, a.RPC("Intention.Apply", &req, &reply))
	}

	type testcase struct {
		name          string
		ap, ns, token string
		expect        [][]string
	}

	run := func(t *testing.T, tc testcase) {
		t.Helper()
		req, err := http.NewRequest("GET", "/v1/connect/intentions", nil)
		req.Header.Add("X-Consul-Token", tc.token)
		req.Header.Add("X-Consul-Namespace", tc.ns)
		req.Header.Add("X-Consul-Partition", tc.ap)
		require.NoError(t, err)

		resp := httptest.NewRecorder()
		obj, err := a.srv.IntentionList(resp, req)
		require.NoError(t, err)

		ixns, ok := obj.(structs.Intentions)
		require.True(t, ok)
		require.NotNil(t, ixns)

		var got [][]string
		for _, ixn := range ixns {
			got = append(got, []string{
				ixn.SourcePartition + "/" + ixn.SourceNS + "/" + ixn.SourceName,
				ixn.DestinationPartition + "/" + ixn.DestinationNS + "/" + ixn.DestinationName,
			})
		}
		require.ElementsMatch(t, tc.expect, got)
	}

	tcs := []testcase{
		{
			name:  "defaulted namespace and partition",
			ap:    "",
			ns:    "",
			token: TestDefaultMasterToken,
			expect: [][]string{
				{"default/default/alpha", "default/default/beta"},
				{"default/foo/alpha", "default/default/beta"},
				{"default/default/alpha", "default/foo/beta"},
				// {"default/foo/alpha", "default/foo/beta"},
				{"default/foo/*", "default/default/*"},
				{"default/foo/*", "default/*/*"},
				{"default/*/*", "default/*/*"},

				// with partitions
				// {"part1/default/alpha", "part1/default/beta"},
				// {"part1/foo/alpha", "part1/default/beta"},
				// {"part1/default/alpha", "part1/foo/beta"},
				// {"part1/foo/alpha", "part1/foo/beta"},
				// {"part1/foo/*", "part1/default/*"},
				// {"part1/foo/*", "part1/*/*"},
				// {"part1/*/*", "part1/foo/*"},

				// cross-partition
				{"part1/default/alpha", "default/default/beta"},
				// {"part1/foo/*", "default/foo/*"},
				// {"part1/*/*", "default/foo/*"},
				{"part1/foo/*", "default/*/*"},
				{"part1/*/*", "default/*/*"},
				{"default/*/*", "part1/*/*"},
			},
		},
		{
			name:  "wildcard namespace",
			ap:    "",
			ns:    structs.WildcardSpecifier,
			token: TestDefaultMasterToken,
			expect: [][]string{
				{"default/default/alpha", "default/default/beta"},
				{"default/foo/alpha", "default/default/beta"},
				{"default/default/alpha", "default/foo/beta"},
				{"default/foo/alpha", "default/foo/beta"},
				{"default/foo/*", "default/default/*"},
				{"default/foo/*", "default/*/*"},
				{"default/*/*", "default/*/*"},

				// with partitions
				// {"part1/default/alpha", "part1/default/beta"},
				// {"part1/foo/alpha", "part1/default/beta"},
				// {"part1/default/alpha", "part1/foo/beta"},
				// {"part1/foo/alpha", "part1/foo/beta"},
				// {"part1/foo/*", "part1/default/*"},
				// {"part1/foo/*", "part1/*/*"},
				// {"part1/*/*", "part1/foo/*"},

				// cross-partition
				{"part1/default/alpha", "default/default/beta"},
				{"part1/foo/*", "default/foo/*"},
				{"part1/*/*", "default/foo/*"},
				{"part1/foo/*", "default/*/*"},
				{"part1/*/*", "default/*/*"},
				{"default/*/*", "part1/*/*"},
			},
		},
		{
			name:  "token-defaulted namespace",
			ap:    "",
			ns:    "",
			token: fooToken.SecretID,
			expect: [][]string{
				// {"default/default/alpha", "default/default/beta"},
				{"default/foo/alpha", "default/default/beta"},
				{"default/default/alpha", "default/foo/beta"},
				{"default/foo/alpha", "default/foo/beta"},
				{"default/foo/*", "default/default/*"},
				{"default/foo/*", "default/*/*"},
				{"default/*/*", "default/*/*"},

				// with partitions
				// {"part1/default/alpha", "part1/default/beta"},
				// {"part1/foo/alpha", "part1/default/beta"},
				// {"part1/default/alpha", "part1/foo/beta"},
				// {"part1/foo/alpha", "part1/foo/beta"},
				// {"part1/foo/*", "part1/default/*"},
				// {"part1/foo/*", "part1/*/*"},
				// {"part1/*/*", "part1/foo/*"},

				// cross-partition
				// {"part1/default/alpha", "default/default/beta"},
				{"part1/foo/*", "default/foo/*"},
				{"part1/*/*", "default/foo/*"},
				{"part1/foo/*", "default/*/*"},
				{"part1/*/*", "default/*/*"},
				{"default/*/*", "part1/*/*"},
			},
		},
		{
			name:  "populated namespace",
			ap:    "",
			ns:    "foo",
			token: TestDefaultMasterToken,
			expect: [][]string{
				// {"default/default/alpha", "default/default/beta"},
				{"default/foo/alpha", "default/default/beta"},
				{"default/default/alpha", "default/foo/beta"},
				{"default/foo/alpha", "default/foo/beta"},
				{"default/foo/*", "default/default/*"},
				{"default/foo/*", "default/*/*"},
				{"default/*/*", "default/*/*"},

				// with partitions
				// {"part1/default/alpha", "part1/default/beta"},
				// {"part1/foo/alpha", "part1/default/beta"},
				// {"part1/default/alpha", "part1/foo/beta"},
				// {"part1/foo/alpha", "part1/foo/beta"},
				// {"part1/foo/*", "part1/default/*"},
				// {"part1/foo/*", "part1/*/*"},
				// {"part1/*/*", "part1/foo/*"},

				// cross-partition
				// {"part1/default/alpha", "default/default/beta"},
				{"part1/foo/*", "default/foo/*"},
				{"part1/*/*", "default/foo/*"},
				{"part1/foo/*", "default/*/*"},
				{"part1/*/*", "default/*/*"},
				{"default/*/*", "part1/*/*"},
			},
		},
		{
			name:  "non-existent namespace",
			ap:    "",
			ns:    "bar",
			token: TestDefaultMasterToken,
			expect: [][]string{
				// {"default/default/alpha", "default/default/beta"},
				// {"default/foo/alpha", "default/default/beta"},
				// {"default/default/alpha", "default/foo/beta"},
				// {"default/foo/alpha", "default/foo/beta"},
				// {"default/foo/*", "default/default/*"},
				{"default/foo/*", "default/*/*"},
				{"default/*/*", "default/*/*"},

				// with partitions
				// {"part1/default/alpha", "part1/default/beta"},
				// {"part1/foo/alpha", "part1/default/beta"},
				// {"part1/default/alpha", "part1/foo/beta"},
				// {"part1/foo/alpha", "part1/foo/beta"},
				// {"part1/foo/*", "part1/default/*"},
				// {"part1/foo/*", "part1/*/*"},
				// {"part1/*/*", "part1/foo/*"},

				// cross-partition
				// {"part1/default/alpha", "default/default/beta"},
				// {"part1/foo/*", "default/foo/*"},
				// {"part1/*/*", "default/foo/*"},
				{"part1/foo/*", "default/*/*"},
				{"part1/*/*", "default/*/*"},
				{"default/*/*", "part1/*/*"},
			},
		},
		{
			name:  "populated partition, defaulted namespace",
			ap:    "part1",
			ns:    "",
			token: TestDefaultMasterToken,
			expect: [][]string{
				// {"default/default/alpha", "default/default/beta"},
				// {"default/foo/alpha", "default/default/beta"},
				// {"default/default/alpha", "default/foo/beta"},
				// {"default/foo/alpha", "default/foo/beta"},
				// {"default/foo/*", "default/default/*"},
				// {"default/foo/*", "default/*/*"},
				// {"default/*/*", "default/*/*"},

				// with partitions
				{"part1/default/alpha", "part1/default/beta"},
				{"part1/foo/alpha", "part1/default/beta"},
				{"part1/default/alpha", "part1/foo/beta"},
				// {"part1/foo/alpha", "part1/foo/beta"},
				{"part1/foo/*", "part1/default/*"},
				{"part1/foo/*", "part1/*/*"},
				{"part1/*/*", "part1/foo/*"},

				// cross-partition
				{"part1/default/alpha", "default/default/beta"},
				// {"part1/foo/*", "default/foo/*"},
				{"part1/*/*", "default/foo/*"},
				// {"part1/foo/*", "default/*/*"},
				{"part1/*/*", "default/*/*"},
				{"default/*/*", "part1/*/*"},
			},
		},
		{
			name:  "part1 defaulted from token, default namespace",
			ap:    "",
			ns:    "",
			token: part1Token.SecretID,
			expect: [][]string{
				// {"default/default/alpha", "default/default/beta"},
				// {"default/foo/alpha", "default/default/beta"},
				// {"default/default/alpha", "default/foo/beta"},
				// {"default/foo/alpha", "default/foo/beta"},
				// {"default/foo/*", "default/default/*"},
				// {"default/foo/*", "default/*/*"},
				// {"default/*/*", "default/*/*"},

				// with partitions
				{"part1/default/alpha", "part1/default/beta"},
				{"part1/foo/alpha", "part1/default/beta"},
				{"part1/default/alpha", "part1/foo/beta"},
				// {"part1/foo/alpha", "part1/foo/beta"},
				{"part1/foo/*", "part1/default/*"},
				{"part1/foo/*", "part1/*/*"},
				{"part1/*/*", "part1/foo/*"},

				// cross-partition
				{"part1/default/alpha", "default/default/beta"},
				// {"part1/foo/*", "default/foo/*"},
				{"part1/*/*", "default/foo/*"},
				// {"part1/foo/*", "default/*/*"},
				{"part1/*/*", "default/*/*"},
				{"default/*/*", "part1/*/*"},
			},
		},
		{
			name:  "token-defaulted partition and namespace",
			ap:    "",
			ns:    "",
			token: part1fooToken.SecretID,
			expect: [][]string{
				// {"default/default/alpha", "default/default/beta"},
				// {"default/foo/alpha", "default/default/beta"},
				// {"default/default/alpha", "default/foo/beta"},
				// {"default/foo/alpha", "default/foo/beta"},
				// {"default/foo/*", "default/default/*"},
				// {"default/foo/*", "default/*/*"},
				// {"default/*/*", "default/*/*"},

				// with partitions
				// {"part1/default/alpha", "part1/default/beta"},
				{"part1/foo/alpha", "part1/default/beta"},
				{"part1/default/alpha", "part1/foo/beta"},
				{"part1/foo/alpha", "part1/foo/beta"},
				{"part1/foo/*", "part1/default/*"},
				{"part1/foo/*", "part1/*/*"},
				{"part1/*/*", "part1/foo/*"},

				// cross-partition
				// {"part1/default/alpha", "default/default/beta"},
				{"part1/foo/*", "default/foo/*"},
				{"part1/*/*", "default/foo/*"},
				{"part1/foo/*", "default/*/*"},
				{"part1/*/*", "default/*/*"},
				{"default/*/*", "part1/*/*"},
			},
		},
		{
			name:  "populated partition and wildcard namespace",
			ap:    "part1",
			ns:    structs.WildcardSpecifier,
			token: TestDefaultMasterToken,
			expect: [][]string{
				// {"default/default/alpha", "default/default/beta"},
				// {"default/foo/alpha", "default/default/beta"},
				// {"default/default/alpha", "default/foo/beta"},
				// {"default/foo/alpha", "default/foo/beta"},
				// {"default/foo/*", "default/default/*"},
				// {"default/foo/*", "default/*/*"},
				// {"default/*/*", "default/*/*"},

				// with partitions
				{"part1/default/alpha", "part1/default/beta"},
				{"part1/foo/alpha", "part1/default/beta"},
				{"part1/default/alpha", "part1/foo/beta"},
				{"part1/foo/alpha", "part1/foo/beta"},
				{"part1/foo/*", "part1/default/*"},
				{"part1/foo/*", "part1/*/*"},
				{"part1/*/*", "part1/foo/*"},

				// cross-partition
				{"part1/default/alpha", "default/default/beta"},
				{"part1/foo/*", "default/foo/*"},
				{"part1/*/*", "default/foo/*"},
				{"part1/foo/*", "default/*/*"},
				{"part1/*/*", "default/*/*"},
				{"default/*/*", "part1/*/*"},
			},
		},
		{
			name:   "non-existent partition",
			ap:     "part2",
			ns:     structs.WildcardSpecifier,
			token:  TestDefaultMasterToken,
			expect: [][]string{
				// {"default/default/alpha", "default/default/beta"},
				// {"default/foo/alpha", "default/default/beta"},
				// {"default/default/alpha", "default/foo/beta"},
				// {"default/foo/alpha", "default/foo/beta"},
				// {"default/foo/*", "default/default/*"},
				// {"default/foo/*", "default/*/*"},
				// {"default/*/*", "default/*/*"},

				// with partitions
				// {"part1/default/alpha", "part1/default/beta"},
				// {"part1/foo/alpha", "part1/default/beta"},
				// {"part1/default/alpha", "part1/foo/beta"},
				// {"part1/foo/alpha", "part1/foo/beta"},
				// {"part1/foo/*", "part1/default/*"},
				// {"part1/foo/*", "part1/*/*"},
				// {"part1/*/*", "part1/foo/*"},

				// cross-partition
				// {"part1/default/alpha", "default/default/beta"},
				// {"part1/foo/*", "default/foo/*"},
				// {"part1/*/*", "default/foo/*"},
				// {"part1/foo/*", "default/*/*"},
				// {"part1/*/*", "default/*/*"},
				// {"default/*/*", "part1/*/*"},
			},
		},
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			run(t, tc)
		})
	}
}

func TestEnterprise_IntentionCreate(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	a := NewTestAgent(t, TestACLConfigWithParams(nil))
	defer a.Shutdown()

	testrpc.WaitForTestAgent(t, a.RPC, "dc1", testrpc.WithToken(TestDefaultMasterToken))

	// insert test namespaces
	_, err := upsertTestNamespace(a.RPC, TestDefaultMasterToken, "dc1", "foo", nil)
	require.NoError(t, err)

	fooPolicy, err := upsertTestCustomizedPolicy(a.RPC, TestDefaultMasterToken, "dc1", func(policy *structs.ACLPolicy) {
		policy.Namespace = "foo"
		policy.Rules = `
		  service_prefix "" { policy = "write" intentions = "write" }
	`
	})
	require.NoError(t, err)

	fooToken, err := upsertTestToken(a.RPC, TestDefaultMasterToken, "dc1", func(token *structs.ACLToken) {
		token.Namespace = "foo"
		token.Policies = []structs.ACLTokenPolicyLink{{ID: fooPolicy.ID}}
	})
	require.NoError(t, err)

	doCreate := func(ns, token string, ixn *structs.Intention) (string, error) {
		req, err := http.NewRequest("POST", "/v1/connect/intentions", jsonReader(ixn))
		req.Header.Add("X-Consul-Token", token)
		req.Header.Add("X-Consul-Namespace", ns)
		if err != nil {
			return "", err
		}

		resp := httptest.NewRecorder()
		obj, err := a.srv.IntentionCreate(resp, req)
		if err != nil {
			return "", err
		}

		value := obj.(intentionCreateResponse)
		return value.ID, nil
	}

	readByID := func(t *testing.T, id string) *structs.Intention {
		t.Helper()
		req := &structs.IntentionQueryRequest{
			Datacenter:  "dc1",
			IntentionID: id,
		}
		req.Token = TestDefaultMasterToken
		var resp structs.IndexedIntentions
		require.NoError(t, a.RPC("Intention.Get", req, &resp))
		require.Len(t, resp.Intentions, 1)
		return resp.Intentions[0]
	}

	requireIntention := func(t *testing.T, id string, srcNS, src, dstNS, dst string) {
		t.Helper()
		got := readByID(t, id)
		require.Equal(t, srcNS, got.SourceNS)
		require.Equal(t, src, got.SourceName)
		require.Equal(t, dstNS, got.DestinationNS)
		require.Equal(t, dst, got.DestinationName)
		require.Equal(t, structs.IntentionActionAllow, got.Action)
	}

	t.Run("wildcard namespace fails", func(t *testing.T) {
		resetIntentions(t, a)
		ixn := structs.TestIntention(t)
		ixn.SourceNS = structs.IntentionDefaultNamespace
		ixn.SourceName = "alpha"
		ixn.DestinationNS = structs.IntentionDefaultNamespace
		ixn.DestinationName = "beta"
		_, err := doCreate(structs.WildcardSpecifier, TestDefaultMasterToken, ixn)
		testutil.RequireErrorContains(t, err, "Bad request: Cannot use a wildcard namespace with this endpoint")
	})

	t.Run("blank namespaces defaulted to default", func(t *testing.T) {
		resetIntentions(t, a)
		ixn := structs.TestIntention(t)
		ixn.SourceNS = ""
		ixn.SourceName = "alpha"
		ixn.DestinationNS = ""
		ixn.DestinationName = "beta"
		id, err := doCreate("", TestDefaultMasterToken, ixn)
		require.NoError(t, err)
		requireIntention(t, id, "default", "alpha", "default", "beta")
	})

	t.Run("blank namespaces defaulted to provided namespace", func(t *testing.T) {
		resetIntentions(t, a)
		ixn := structs.TestIntention(t)
		ixn.SourceNS = ""
		ixn.SourceName = "alpha"
		ixn.DestinationNS = ""
		ixn.DestinationName = "beta"
		id, err := doCreate("foo", TestDefaultMasterToken, ixn)
		require.NoError(t, err)
		requireIntention(t, id, "foo", "alpha", "foo", "beta")
	})

	t.Run("blank namespaces defaulted to token's namespace", func(t *testing.T) {
		resetIntentions(t, a)
		ixn := structs.TestIntention(t)
		ixn.SourceNS = ""
		ixn.SourceName = "alpha"
		ixn.DestinationNS = ""
		ixn.DestinationName = "beta"
		id, err := doCreate("foo", fooToken.SecretID, ixn)
		require.NoError(t, err)
		requireIntention(t, id, "foo", "alpha", "foo", "beta")
	})
}

func TestEnterprise_IntentionMatch(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	a := NewTestAgent(t, TestACLConfigWithParams(nil))
	defer a.Shutdown()

	testrpc.WaitForTestAgent(t, a.RPC, "dc1", testrpc.WithToken(TestDefaultMasterToken))

	fooToken, part1Token, part1fooToken := makeTenantedTokens(t, a)

	// Create some intentions for the tests to use
	for _, v := range []struct {
		src, dst string
	}{
		{"default/alpha", "default/beta"},
		{"foo/alpha", "default/beta"},
		{"default/alpha", "foo/beta"},
		{"foo/alpha", "foo/beta"},
		{"foo/*", "default/*"},
		{"foo/*", "*/*"},
		{"*/*", "*/*"},
		// with partitions
		{"part1/default/alpha", "part1/default/beta"},
		{"part1/foo/alpha", "part1/default/beta"},
		{"part1/default/alpha", "part1/foo/beta"},
		{"part1/foo/alpha", "part1/foo/beta"},
		{"part1/foo/*", "part1/default/*"},
		{"part1/foo/*", "part1/*/*"},
		{"part1/*/*", "part1/foo/*"},
		// cross-partition
		{"part1/default/alpha", "default/default/beta"},
		{"part1/foo/*", "default/foo/*"},
		{"part1/*/*", "default/foo/*"},
		{"part1/foo/*", "default/*/*"},
		{"part1/*/*", "default/*/*"},
		{"default/*/*", "part1/*/*"},
	} {
		req := structs.IntentionRequest{
			Datacenter: "dc1",
			Op:         structs.IntentionOpCreate,
			Intention:  structs.TestIntention(t),
			WriteRequest: structs.WriteRequest{
				Token: TestDefaultMasterToken,
			},
		}
		srcAP, srcNS, srcName, err := parseIntentionStringComponent(v.src, nil)
		require.NoError(t, err)
		dstAP, dstNS, dstName, err := parseIntentionStringComponent(v.dst, nil)
		require.NoError(t, err)
		req.Intention.SourcePartition = srcAP
		req.Intention.SourceNS = srcNS
		req.Intention.SourceName = srcName
		req.Intention.DestinationPartition = dstAP
		req.Intention.DestinationNS = dstNS
		req.Intention.DestinationName = dstName
		var reply string
		require.Nil(t, a.RPC("Intention.Apply", &req, &reply))
	}

	type testcase struct {
		tname                   string
		by, token, ap, ns, name string
		expect                  [][]string
		expectErr               string
	}

	run := func(t *testing.T, tc testcase) {
		t.Helper()
		req, err := http.NewRequest("GET", "/v1/connect/intentions/match?by="+tc.by+"&name="+tc.name, nil)
		require.NoError(t, err)
		req.Header.Add("X-Consul-Token", tc.token)
		req.Header.Add("X-Consul-Namespace", tc.ns)
		req.Header.Add("X-Consul-Partition", tc.ap)

		resp := httptest.NewRecorder()
		obj, err := a.srv.IntentionMatch(resp, req)
		if tc.expectErr != "" {
			testutil.RequireErrorContains(t, err, tc.expectErr)
			return
		} else {
			require.NoError(t, err)
		}

		ixnMap := obj.(map[string]structs.Intentions)
		require.Lenf(t, ixnMap, 1, "unexpected map keys: %v", ixnMap)

		ixns, ok := ixnMap[tc.name]
		require.Truef(t, ok, "unexpected map keys: %v", ixnMap)

		var got [][]string
		for _, ixn := range ixns {
			got = append(got, []string{
				ixn.SourcePartition + "/" + ixn.SourceNS + "/" + ixn.SourceName,
				ixn.DestinationPartition + "/" + ixn.DestinationNS + "/" + ixn.DestinationName,
			})
		}
		require.ElementsMatch(t, tc.expect, got)
	}

	tcs := []testcase{
		{
			tname:     "wildcard namespace fails",
			by:        "destination",
			token:     TestDefaultMasterToken,
			ap:        "",
			ns:        structs.WildcardSpecifier,
			name:      "beta",
			expectErr: "Bad request: Cannot use a wildcard namespace with this endpoint",
		},
		{
			tname:     "wildcard namespace fails",
			by:        "source",
			token:     TestDefaultMasterToken,
			ap:        "",
			ns:        structs.WildcardSpecifier,
			name:      "beta",
			expectErr: "Bad request: Cannot use a wildcard namespace with this endpoint",
		},
		{
			tname: "blank partition and namespace defaulted",
			by:    "destination",
			token: TestDefaultMasterToken,
			ap:    "",
			ns:    "",
			name:  "beta",
			expect: [][]string{
				{"default/default/alpha", "default/default/beta"},
				{"default/foo/alpha", "default/default/beta"},
				// {"default/default/alpha", "default/foo/beta"},
				// {"default/foo/alpha", "default/foo/beta"},
				{"default/foo/*", "default/default/*"},
				{"default/foo/*", "default/*/*"},
				{"default/*/*", "default/*/*"},

				// with partitions
				// {"part1/default/alpha", "part1/default/beta"},
				// {"part1/foo/alpha", "part1/default/beta"},
				// {"part1/default/alpha", "part1/foo/beta"},
				// {"part1/foo/alpha", "part1/foo/beta"},
				// {"part1/foo/*", "part1/default/*"},
				// {"part1/foo/*", "part1/*/*"},
				// {"part1/*/*", "part1/foo/*"},

				// cross-partition
				{"part1/default/alpha", "default/default/beta"},
				// {"part1/foo/*", "default/foo/*"},
				// {"part1/*/*", "default/foo/*"},
				{"part1/foo/*", "default/*/*"},
				{"part1/*/*", "default/*/*"},
				// {"default/*/*", "part1/*/*"},
			},
		},
		{
			tname: "blank partition and namespace defaulted",
			by:    "source",
			token: TestDefaultMasterToken,
			ap:    "",
			ns:    "",
			name:  "beta",
			expect: [][]string{
				// {"default/default/alpha", "default/default/beta"},
				// {"default/foo/alpha", "default/default/beta"},
				// {"default/default/alpha", "default/foo/beta"},
				// {"default/foo/alpha", "default/foo/beta"},
				// {"default/foo/*", "default/default/*"},
				// {"default/foo/*", "default/*/*"},
				{"default/*/*", "default/*/*"},

				// with partitions
				// {"part1/default/alpha", "part1/default/beta"},
				// {"part1/foo/alpha", "part1/default/beta"},
				// {"part1/default/alpha", "part1/foo/beta"},
				// {"part1/foo/alpha", "part1/foo/beta"},
				// {"part1/foo/*", "part1/default/*"},
				// {"part1/foo/*", "part1/*/*"},
				// {"part1/*/*", "part1/foo/*"},

				// cross-partition
				// {"part1/default/alpha", "default/default/beta"},
				// {"part1/foo/*", "default/foo/*"},
				// {"part1/*/*", "default/foo/*"},
				// {"part1/foo/*", "default/*/*"},
				// {"part1/*/*", "default/*/*"},
				{"default/*/*", "part1/*/*"},
			},
		},
		{
			tname: "destination name non-match sanity check",
			by:    "destination",
			token: TestDefaultMasterToken,
			ap:    "",
			ns:    "",
			name:  "alpha", // non-existent destination
			expect: [][]string{
				// {"default/default/alpha", "default/default/beta"},
				// {"default/foo/alpha", "default/default/beta"},
				// {"default/default/alpha", "default/foo/beta"},
				// {"default/foo/alpha", "default/foo/beta"},
				{"default/foo/*", "default/default/*"},
				{"default/foo/*", "default/*/*"},
				{"default/*/*", "default/*/*"},

				// with partitions
				// {"part1/default/alpha", "part1/default/beta"},
				// {"part1/foo/alpha", "part1/default/beta"},
				// {"part1/default/alpha", "part1/foo/beta"},
				// {"part1/foo/alpha", "part1/foo/beta"},
				// {"part1/foo/*", "part1/default/*"},
				// {"part1/foo/*", "part1/*/*"},
				// {"part1/*/*", "part1/foo/*"},

				// cross-partition
				// {"part1/default/alpha", "default/default/beta"},
				// {"part1/foo/*", "default/foo/*"},
				// {"part1/*/*", "default/foo/*"},
				{"part1/foo/*", "default/*/*"},
				{"part1/*/*", "default/*/*"},
				// {"default/*/*", "part1/*/*"},
			},
		},
		{
			tname: "provided namespace",
			by:    "destination",
			token: TestDefaultMasterToken,
			ap:    "",
			ns:    "foo",
			name:  "beta",
			expect: [][]string{
				// {"default/default/alpha", "default/default/beta"},
				// {"default/foo/alpha", "default/default/beta"},
				{"default/default/alpha", "default/foo/beta"},
				{"default/foo/alpha", "default/foo/beta"},
				// {"default/foo/*", "default/default/*"},
				{"default/foo/*", "default/*/*"},
				{"default/*/*", "default/*/*"},

				// with partitions
				// {"part1/default/alpha", "part1/default/beta"},
				// {"part1/foo/alpha", "part1/default/beta"},
				// {"part1/default/alpha", "part1/foo/beta"},
				// {"part1/foo/alpha", "part1/foo/beta"},
				// {"part1/foo/*", "part1/default/*"},
				// {"part1/foo/*", "part1/*/*"},
				// {"part1/*/*", "part1/foo/*"},

				// cross-partition
				// {"part1/default/alpha", "default/default/beta"},
				{"part1/foo/*", "default/foo/*"},
				{"part1/*/*", "default/foo/*"},
				{"part1/foo/*", "default/*/*"},
				{"part1/*/*", "default/*/*"},
				// {"default/*/*", "part1/*/*"},
			},
		},
		{
			tname: "provided namespace",
			by:    "source",
			token: TestDefaultMasterToken,
			ap:    "",
			ns:    "foo",
			name:  "beta",
			expect: [][]string{
				// {"default/default/alpha", "default/default/beta"},
				// {"default/foo/alpha", "default/default/beta"},
				// {"default/default/alpha", "default/foo/beta"},
				// {"default/foo/alpha", "default/foo/beta"},
				{"default/foo/*", "default/default/*"},
				{"default/foo/*", "default/*/*"},
				{"default/*/*", "default/*/*"},

				// with partitions
				// {"part1/default/alpha", "part1/default/beta"},
				// {"part1/foo/alpha", "part1/default/beta"},
				// {"part1/default/alpha", "part1/foo/beta"},
				// {"part1/foo/alpha", "part1/foo/beta"},
				// {"part1/foo/*", "part1/default/*"},
				// {"part1/foo/*", "part1/*/*"},
				// {"part1/*/*", "part1/foo/*"},

				// cross-partition
				// {"part1/default/alpha", "default/default/beta"},
				// {"part1/foo/*", "default/foo/*"},
				// {"part1/*/*", "default/foo/*"},
				// {"part1/foo/*", "default/*/*"},
				// {"part1/*/*", "default/*/*"},
				{"default/*/*", "part1/*/*"},
			},
		},
		{
			tname: "token provided namespace",
			by:    "destination",
			token: fooToken.SecretID,
			ap:    "",
			ns:    "",
			name:  "beta",
			expect: [][]string{
				// {"default/default/alpha", "default/default/beta"},
				// {"default/foo/alpha", "default/default/beta"},
				{"default/default/alpha", "default/foo/beta"},
				{"default/foo/alpha", "default/foo/beta"},
				// {"default/foo/*", "default/default/*"},
				{"default/foo/*", "default/*/*"},
				{"default/*/*", "default/*/*"},

				// with partitions
				// {"part1/default/alpha", "part1/default/beta"},
				// {"part1/foo/alpha", "part1/default/beta"},
				// {"part1/default/alpha", "part1/foo/beta"},
				// {"part1/foo/alpha", "part1/foo/beta"},
				// {"part1/foo/*", "part1/default/*"},
				// {"part1/foo/*", "part1/*/*"},
				// {"part1/*/*", "part1/foo/*"},

				// cross-partition
				// {"part1/default/alpha", "default/default/beta"},
				{"part1/foo/*", "default/foo/*"},
				{"part1/*/*", "default/foo/*"},
				{"part1/foo/*", "default/*/*"},
				{"part1/*/*", "default/*/*"},
				// {"default/*/*", "part1/*/*"},
			},
		},
		{
			tname: "token provided namespace",
			by:    "source",
			token: fooToken.SecretID,
			ap:    "",
			ns:    "",
			name:  "beta",
			expect: [][]string{
				// {"default/default/alpha", "default/default/beta"},
				// {"default/foo/alpha", "default/default/beta"},
				// {"default/default/alpha", "default/foo/beta"},
				// {"default/foo/alpha", "default/foo/beta"},
				{"default/foo/*", "default/default/*"},
				{"default/foo/*", "default/*/*"},
				{"default/*/*", "default/*/*"},

				// with partitions
				// {"part1/default/alpha", "part1/default/beta"},
				// {"part1/foo/alpha", "part1/default/beta"},
				// {"part1/default/alpha", "part1/foo/beta"},
				// {"part1/foo/alpha", "part1/foo/beta"},
				// {"part1/foo/*", "part1/default/*"},
				// {"part1/foo/*", "part1/*/*"},
				// {"part1/*/*", "part1/foo/*"},

				// cross-partition
				// {"part1/default/alpha", "default/default/beta"},
				// {"part1/foo/*", "default/foo/*"},
				// {"part1/*/*", "default/foo/*"},
				// {"part1/foo/*", "default/*/*"},
				// {"part1/*/*", "default/*/*"},
				{"default/*/*", "part1/*/*"},
			},
		},
		{
			tname: "populated partition, defaulted namespace",
			by:    "destination",
			token: TestDefaultMasterToken,
			ap:    "part1",
			ns:    "",
			name:  "beta",
			expect: [][]string{
				// {"default/default/alpha", "default/default/beta"},
				// {"default/foo/alpha", "default/default/beta"},
				// {"default/default/alpha", "default/foo/beta"},
				// {"default/foo/alpha", "default/foo/beta"},
				// {"default/foo/*", "default/default/*"},
				// {"default/foo/*", "default/*/*"},
				// {"default/*/*", "default/*/*"},

				// with partitions
				{"part1/default/alpha", "part1/default/beta"},
				{"part1/foo/alpha", "part1/default/beta"},
				// {"part1/default/alpha", "part1/foo/beta"},
				// {"part1/foo/alpha", "part1/foo/beta"},
				{"part1/foo/*", "part1/default/*"},
				{"part1/foo/*", "part1/*/*"},
				// {"part1/*/*", "part1/foo/*"},

				// cross-partition
				// {"part1/default/alpha", "default/default/beta"},
				// {"part1/foo/*", "default/foo/*"},
				// {"part1/*/*", "default/foo/*"},
				// {"part1/foo/*", "default/*/*"},
				// {"part1/*/*", "default/*/*"},
				{"default/*/*", "part1/*/*"},
			},
		},
		{
			tname: "populated partition, defaulted namespace",
			by:    "source",
			token: TestDefaultMasterToken,
			ap:    "part1",
			ns:    "",
			name:  "beta",
			expect: [][]string{
				// {"default/default/alpha", "default/default/beta"},
				// {"default/foo/alpha", "default/default/beta"},
				// {"default/default/alpha", "default/foo/beta"},
				// {"default/foo/alpha", "default/foo/beta"},
				// {"default/foo/*", "default/default/*"},
				// {"default/foo/*", "default/*/*"},
				// {"default/*/*", "default/*/*"},

				// with partitions
				// {"part1/default/alpha", "part1/default/beta"},
				// {"part1/foo/alpha", "part1/default/beta"},
				// {"part1/default/alpha", "part1/foo/beta"},
				// {"part1/foo/alpha", "part1/foo/beta"},
				// {"part1/foo/*", "part1/default/*"},
				// {"part1/foo/*", "part1/*/*"},
				{"part1/*/*", "part1/foo/*"},

				// cross-partition
				// {"part1/default/alpha", "default/default/beta"},
				// {"part1/foo/*", "default/foo/*"},
				{"part1/*/*", "default/foo/*"},
				// {"part1/foo/*", "default/*/*"},
				{"part1/*/*", "default/*/*"},
				// {"default/*/*", "part1/*/*"},
			},
		},
		{
			tname: "part1 defaulted from token, default namespace",
			by:    "destination",
			token: part1Token.SecretID,
			ap:    "",
			ns:    "",
			name:  "beta",
			expect: [][]string{
				// {"default/default/alpha", "default/default/beta"},
				// {"default/foo/alpha", "default/default/beta"},
				// {"default/default/alpha", "default/foo/beta"},
				// {"default/foo/alpha", "default/foo/beta"},
				// {"default/foo/*", "default/default/*"},
				// {"default/foo/*", "default/*/*"},
				// {"default/*/*", "default/*/*"},

				// with partitions
				{"part1/default/alpha", "part1/default/beta"},
				{"part1/foo/alpha", "part1/default/beta"},
				// {"part1/default/alpha", "part1/foo/beta"},
				// {"part1/foo/alpha", "part1/foo/beta"},
				{"part1/foo/*", "part1/default/*"},
				{"part1/foo/*", "part1/*/*"},
				// {"part1/*/*", "part1/foo/*"},

				// cross-partition
				// {"part1/default/alpha", "default/default/beta"},
				// {"part1/foo/*", "default/foo/*"},
				// {"part1/*/*", "default/foo/*"},
				// {"part1/foo/*", "default/*/*"},
				// {"part1/*/*", "default/*/*"},
				{"default/*/*", "part1/*/*"},
			},
		},
		{
			tname: "part1 defaulted from token, default namespace",
			by:    "source",
			token: part1Token.SecretID,
			ap:    "",
			ns:    "",
			name:  "beta",
			expect: [][]string{
				// {"default/default/alpha", "default/default/beta"},
				// {"default/foo/alpha", "default/default/beta"},
				// {"default/default/alpha", "default/foo/beta"},
				// {"default/foo/alpha", "default/foo/beta"},
				// {"default/foo/*", "default/default/*"},
				// {"default/foo/*", "default/*/*"},
				// {"default/*/*", "default/*/*"},

				// with partitions
				// {"part1/default/alpha", "part1/default/beta"},
				// {"part1/foo/alpha", "part1/default/beta"},
				// {"part1/default/alpha", "part1/foo/beta"},
				// {"part1/foo/alpha", "part1/foo/beta"},
				// {"part1/foo/*", "part1/default/*"},
				// {"part1/foo/*", "part1/*/*"},
				{"part1/*/*", "part1/foo/*"},

				// cross-partition
				// {"part1/default/alpha", "default/default/beta"},
				// {"part1/foo/*", "default/foo/*"},
				{"part1/*/*", "default/foo/*"},
				// {"part1/foo/*", "default/*/*"},
				{"part1/*/*", "default/*/*"},
				// {"default/*/*", "part1/*/*"},
			},
		},
		{
			tname: "token-defaulted partition and namespace",
			by:    "destination",
			token: part1fooToken.SecretID,
			ap:    "",
			ns:    "",
			name:  "beta",
			expect: [][]string{
				// {"default/default/alpha", "default/default/beta"},
				// {"default/foo/alpha", "default/default/beta"},
				// {"default/default/alpha", "default/foo/beta"},
				// {"default/foo/alpha", "default/foo/beta"},
				// {"default/foo/*", "default/default/*"},
				// {"default/foo/*", "default/*/*"},
				// {"default/*/*", "default/*/*"},

				// with partitions
				// {"part1/default/alpha", "part1/default/beta"},
				// {"part1/foo/alpha", "part1/default/beta"},
				{"part1/default/alpha", "part1/foo/beta"},
				{"part1/foo/alpha", "part1/foo/beta"},
				// {"part1/foo/*", "part1/default/*"},
				{"part1/foo/*", "part1/*/*"},
				{"part1/*/*", "part1/foo/*"},

				// cross-partition
				// {"part1/default/alpha", "default/default/beta"},
				// {"part1/foo/*", "default/foo/*"},
				// {"part1/*/*", "default/foo/*"},
				// {"part1/foo/*", "default/*/*"},
				// {"part1/*/*", "default/*/*"},
				{"default/*/*", "part1/*/*"},
			},
		},
		{
			tname: "token-defaulted partition and namespace",
			by:    "source",
			token: part1fooToken.SecretID,
			ap:    "",
			ns:    "",
			name:  "beta",
			expect: [][]string{
				// {"default/default/alpha", "default/default/beta"},
				// {"default/foo/alpha", "default/default/beta"},
				// {"default/default/alpha", "default/foo/beta"},
				// {"default/foo/alpha", "default/foo/beta"},
				// {"default/foo/*", "default/default/*"},
				// {"default/foo/*", "default/*/*"},
				// {"default/*/*", "default/*/*"},

				// with partitions
				// {"part1/default/alpha", "part1/default/beta"},
				// {"part1/foo/alpha", "part1/default/beta"},
				// {"part1/default/alpha", "part1/foo/beta"},
				// {"part1/foo/alpha", "part1/foo/beta"},
				{"part1/foo/*", "part1/default/*"},
				{"part1/foo/*", "part1/*/*"},
				{"part1/*/*", "part1/foo/*"},

				// cross-partition
				// {"part1/default/alpha", "default/default/beta"},
				{"part1/foo/*", "default/foo/*"},
				{"part1/*/*", "default/foo/*"},
				{"part1/foo/*", "default/*/*"},
				{"part1/*/*", "default/*/*"},
				// {"default/*/*", "part1/*/*"},
			},
		},
		{
			tname:  "non-existent partition",
			by:     "destination",
			token:  TestDefaultMasterToken,
			ap:     "part2",
			ns:     "",
			name:   "beta",
			expect: [][]string{},
		},
		{
			tname:  "non-existent partition",
			by:     "source",
			token:  TestDefaultMasterToken,
			ap:     "part2",
			ns:     "",
			name:   "beta",
			expect: [][]string{},
		},
		{
			tname:     "wildcard fails even with partition",
			by:        "destination",
			token:     TestDefaultMasterToken,
			ap:        "part1",
			ns:        structs.WildcardSpecifier,
			name:      "beta",
			expectErr: "Bad request: Cannot use a wildcard namespace with this endpoint",
		},
		{
			tname:     "wildcard fails even with partition",
			by:        "source",
			token:     TestDefaultMasterToken,
			ap:        "part1",
			ns:        structs.WildcardSpecifier,
			name:      "beta",
			expectErr: "Bad request: Cannot use a wildcard namespace with this endpoint",
		},
	}
	for _, tc := range tcs {
		t.Run(tc.tname+"("+tc.by+")", func(t *testing.T) {
			run(t, tc)
		})
	}
}

func TestEnterprise_IntentionCheck(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	a := NewTestAgent(t, TestACLConfigWithParams(nil))
	defer a.Shutdown()

	testrpc.WaitForTestAgent(t, a.RPC, "dc1", testrpc.WithToken(TestDefaultMasterToken))

	fooToken, part1Token, part1FooToken := makeTenantedTokens(t, a)

	// Create some intentions for the tests to use
	for _, v := range []struct {
		allow    bool
		src, dst string
	}{
		{true, "default/alpha", "default/beta"},
		{true, "foo/*", "default/beta"},

		// with partitions
		{true, "part1/default/alpha", "part1/default/beta"},
		{true, "part1/foo/*", "part1/default/beta"},

		// cross-partition
		{true, "part1/default/alpha", "default/default/beta"},
		{true, "part1/foo/*", "default/default/beta"},
		{false, "part1/foo/gamma", "default/default/beta"},
		{false, "default/*/*", "part1/*/*"},
		{true, "default/foo/*", "part1/*/*"},
	} {
		req := structs.IntentionRequest{
			Datacenter: "dc1",
			Op:         structs.IntentionOpCreate,
			Intention:  structs.TestIntention(t),
			WriteRequest: structs.WriteRequest{
				Token: TestDefaultMasterToken,
			},
		}
		srcAP, srcNS, srcName, err := parseIntentionStringComponent(v.src, nil)
		require.NoError(t, err)
		dstAP, dstNS, dstName, err := parseIntentionStringComponent(v.dst, nil)
		require.NoError(t, err)
		req.Intention.SourcePartition = srcAP
		req.Intention.SourceNS = srcNS
		req.Intention.SourceName = srcName
		req.Intention.DestinationPartition = dstAP
		req.Intention.DestinationNS = dstNS
		req.Intention.DestinationName = dstName
		if !v.allow {
			req.Intention.Action = structs.IntentionActionDeny
		}
		var reply string
		require.Nil(t, a.RPC("Intention.Apply", &req, &reply))
	}

	type testcase struct {
		tname         string
		token, ap, ns string
		src, dst      string
		expectAllowed bool
		expectErr     string
	}

	run := func(t *testing.T, tc testcase) {
		t.Helper()
		req, err := http.NewRequest("GET", "/v1/connect/intentions/test?source="+tc.src+"&destination="+tc.dst, nil)
		require.NoError(t, err)
		req.Header.Add("X-Consul-Token", tc.token)
		req.Header.Add("X-Consul-Partition", tc.ap)
		req.Header.Add("X-Consul-Namespace", tc.ns)

		resp := httptest.NewRecorder()
		obj, err := a.srv.IntentionCheck(resp, req)
		if tc.expectErr != "" {
			testutil.RequireErrorContains(t, err, tc.expectErr)
			return
		} else {
			require.NoError(t, err)
		}

		got := obj.(*structs.IntentionQueryCheckResponse)
		require.Equal(t, got.Allowed, tc.expectAllowed)
	}

	tcs := []testcase{
		{
			tname:     "wildcard namespace fails",
			token:     TestDefaultMasterToken,
			ap:        "",
			ns:        structs.WildcardSpecifier,
			src:       "alpha",
			dst:       "beta",
			expectErr: "Bad request: Cannot use a wildcard namespace with this endpoint",
		},
		{
			tname:         "defaulted partition and namespace",
			token:         TestDefaultMasterToken,
			ap:            "",
			ns:            "",
			src:           "alpha",
			dst:           "beta",
			expectAllowed: true,
		},
		{
			tname:         "provided namespace applied to both src and dst",
			token:         TestDefaultMasterToken,
			ap:            "",
			ns:            "foo",
			src:           "alpha",
			dst:           "beta",
			expectAllowed: false,
		},
		{
			tname:         "provided namespace applied to src only, dst has own namespace",
			token:         TestDefaultMasterToken,
			ap:            "",
			ns:            "foo",
			src:           "alpha",
			dst:           "default/beta",
			expectAllowed: true,
		},
		{
			tname:         "token provided namespace",
			token:         fooToken.SecretID,
			ap:            "",
			ns:            "",
			src:           "alpha",
			dst:           "beta",
			expectAllowed: false,
		},
		{
			tname:     "token provided namespace has no permission for default namespace",
			token:     fooToken.SecretID,
			ap:        "",
			ns:        "",
			src:       "alpha",
			dst:       "default/beta",
			expectErr: "Permission denied",
		},
		{
			tname:         "provided namespace and partition applied to both src and dst",
			token:         TestDefaultMasterToken,
			ap:            "part1",
			ns:            "foo",
			src:           "alpha",
			dst:           "beta",
			expectAllowed: false,
		},
		{
			tname:         "token defaulted partition applied to both src and dst",
			token:         part1Token.SecretID,
			ap:            "",
			ns:            "",
			src:           "alpha",
			dst:           "beta",
			expectAllowed: true,
		},
		{
			tname:         "token defaulted namespace and partition applied to both src and dst",
			token:         part1FooToken.SecretID,
			ap:            "",
			ns:            "",
			src:           "alpha",
			dst:           "beta",
			expectAllowed: false,
		},
		{
			tname:     "token defaulted namespace and partition has no permission for default partition",
			token:     part1FooToken.SecretID,
			ap:        "",
			ns:        "",
			src:       "alpha",
			dst:       "default/foo/beta",
			expectErr: "Permission denied",
		},
		{
			tname:         "provided namespace and partition applied to src, dst has own tenancy",
			token:         TestDefaultMasterToken,
			ap:            "part1",
			ns:            "foo",
			src:           "alpha",
			dst:           "default/default/beta",
			expectAllowed: true,
		},
		{
			tname:         "specifically denied intention",
			token:         TestDefaultMasterToken,
			ap:            "part1",
			ns:            "foo",
			src:           "gamma",
			dst:           "default/default/beta",
			expectAllowed: false,
		},
		{
			tname:         "default/*/* -> part1/*/* denied",
			token:         TestDefaultMasterToken,
			ap:            "",
			ns:            "",
			src:           "alpha",
			dst:           "part1/default/beta",
			expectAllowed: false,
		},
		{
			tname:         "default/foo/* -> part1/*/* allowed",
			token:         TestDefaultMasterToken,
			ap:            "",
			ns:            "foo",
			src:           "alpha",
			dst:           "part1/default/beta",
			expectAllowed: true,
		},
	}
	for _, tc := range tcs {
		t.Run(tc.tname, func(t *testing.T) {
			run(t, tc)
		})
	}
}

func TestEnterprise_IntentionPutExact(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	a := NewTestAgent(t, "")
	testrpc.WaitForTestAgent(t, a.RPC, "dc1")

	// insert test partition
	for _, ap := range []string{"ap1", "ap2"} {
		_, err := upsertTestPartition(a.rpcClientPartitions, "", ap, nil)
		require.NoError(t, err)

		// insert test namespaces within each partition
		for _, ns := range []string{"foo", "bar"} {
			_, err := upsertTestNamespaceInPartition(a.RPC, "", "dc1", ns, ap, nil)
			require.NoError(t, err)
		}
	}

	t.Run("success", func(t *testing.T) {
		ixn := structs.TestIntention(t)
		ixn.SourceNS = "foo"
		ixn.SourceName = "oof"
		ixn.SourcePartition = "ap1"
		ixn.DestinationNS = "bar"
		ixn.DestinationName = "rab"
		ixn.DestinationPartition = "ap2"
		req, err := http.NewRequest("PUT", "/v1/connect/intentions/exact?source=ap1/foo/oof&destination=ap2/bar/rab", jsonReader(ixn))
		require.NoError(t, err)

		resp := httptest.NewRecorder()
		a.srv.h.ServeHTTP(resp, req)
		require.Equal(t, http.StatusOK, resp.Code)
		var got bool
		err = json.NewDecoder(resp.Body).Decode(&got)
		require.NoError(t, err)
		require.True(t, got)

		// Read the value
		{
			req := &structs.IntentionQueryRequest{
				Datacenter: "dc1",
				Exact:      ixn.ToExact(),
			}

			var resp structs.IndexedIntentions
			require.NoError(t, a.RPC("Intention.Get", req, &resp))
			require.Len(t, resp.Intentions, 1)
			actual := resp.Intentions[0]
			require.Equal(t, "foo", actual.SourceNS)
			require.Equal(t, "oof", actual.SourceName)
			require.Equal(t, "ap1", actual.SourcePartition)
			require.Equal(t, "bar", actual.DestinationNS)
			require.Equal(t, "rab", actual.DestinationName)
			require.Equal(t, "ap2", actual.DestinationPartition)
			require.Empty(t, actual.ID) // new style
		}
	})
}

func TestEnterprise_IntentionGetExact(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	a := NewTestAgent(t, "")
	defer a.Shutdown()
	testrpc.WaitForTestAgent(t, a.RPC, "dc1")

	// insert test partition
	for _, ap := range []string{"ap1", "ap2"} {
		_, err := upsertTestPartition(a.rpcClientPartitions, "", ap, nil)
		require.NoError(t, err)

		// insert test namespaces within each partition
		for _, ns := range []string{"foo", "bar"} {
			_, err := upsertTestNamespaceInPartition(a.RPC, "", "dc1", ns, ap, nil)
			require.NoError(t, err)
		}
	}

	ixn := structs.TestIntention(t)
	ixn.SourceNS = "foo"
	ixn.SourceName = "oof"
	ixn.SourcePartition = "ap1"
	ixn.DestinationNS = "bar"
	ixn.DestinationName = "rab"
	ixn.DestinationPartition = "ap2"

	// Create an intention directly
	{
		req := structs.IntentionRequest{
			Datacenter: "dc1",
			Op:         structs.IntentionOpUpsert,
			Intention:  ixn,
		}
		var ignored string
		require.NoError(t, a.RPC("Intention.Apply", &req, &ignored))
	}

	t.Run("success", func(t *testing.T) {
		// Get the intention
		req, err := http.NewRequest("GET", "/v1/connect/intentions/exact?source=ap1/foo/oof&destination=ap2/bar/rab", nil)
		require.NoError(t, err)

		resp := httptest.NewRecorder()
		a.srv.h.ServeHTTP(resp, req)
		require.Equal(t, http.StatusOK, resp.Code)
		var got structs.Intention
		err = json.NewDecoder(resp.Body).Decode(&got)
		require.NoError(t, err)

		require.Equal(t, ixn.SourcePartition, got.SourcePartition)
		require.Equal(t, ixn.SourceNS, got.SourceNS)
		require.Equal(t, ixn.SourceName, got.SourceName)
		require.Equal(t, ixn.DestinationPartition, got.DestinationPartition)
		require.Equal(t, ixn.DestinationNS, got.DestinationNS)
		require.Equal(t, ixn.DestinationName, got.DestinationName)
		require.Empty(t, got.ID) // new style
	})
}

func TestEnterprise_IntentionDeleteExact(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	a := NewTestAgent(t, "")
	defer a.Shutdown()
	testrpc.WaitForTestAgent(t, a.RPC, "dc1")

	// insert test partition
	for _, ap := range []string{"ap1", "ap2"} {
		_, err := upsertTestPartition(a.rpcClientPartitions, "", ap, nil)
		require.NoError(t, err)

		// insert test namespaces within each partition
		for _, ns := range []string{"foo", "bar"} {
			_, err := upsertTestNamespaceInPartition(a.RPC, "", "dc1", ns, ap, nil)
			require.NoError(t, err)
		}
	}

	ixn := structs.TestIntention(t)
	ixn.SourceNS = "foo"
	ixn.SourceName = "oof"
	ixn.SourcePartition = "ap1"
	ixn.DestinationNS = "bar"
	ixn.DestinationName = "rab"
	ixn.DestinationPartition = "ap2"

	exact := ixn.ToExact()

	// Create an intention directly
	{
		req := structs.IntentionRequest{
			Datacenter: "dc1",
			Op:         structs.IntentionOpUpsert,
			Intention:  ixn,
		}
		var ignored string
		require.NoError(t, a.RPC("Intention.Apply", &req, &ignored))
	}

	// Sanity check that the intention exists
	{
		req := &structs.IntentionQueryRequest{
			Datacenter: "dc1",
			Exact:      exact,
		}
		var resp structs.IndexedIntentions
		require.NoError(t, a.RPC("Intention.Get", req, &resp))
		require.Len(t, resp.Intentions, 1)
		actual := resp.Intentions[0]
		require.Equal(t, "ap1", actual.SourcePartition)
		require.Equal(t, "foo", actual.SourceNS)
		require.Equal(t, "oof", actual.SourceName)
		require.Equal(t, "ap2", actual.DestinationPartition)
		require.Equal(t, "bar", actual.DestinationNS)
		require.Equal(t, "rab", actual.DestinationName)
		require.Empty(t, actual.ID) // new style
	}

	t.Run("success", func(t *testing.T) {
		// Delete the intention
		req, err := http.NewRequest("DELETE", "/v1/connect/intentions/exact?source=ap1/foo/oof&destination=ap2/bar/rab", nil)
		require.NoError(t, err)

		resp := httptest.NewRecorder()
		a.srv.h.ServeHTTP(resp, req)
		require.Equal(t, http.StatusOK, resp.Code)
		var got bool
		err = json.NewDecoder(resp.Body).Decode(&got)
		require.NoError(t, err)
		require.True(t, got)

		// Verify the intention is gone
		{
			req := &structs.IntentionQueryRequest{
				Datacenter: "dc1",
				Exact:      exact,
			}
			var resp structs.IndexedIntentions
			err := a.RPC("Intention.Get", req, &resp)
			testutil.RequireErrorContains(t, err, "not found")
		}
	})
}

func TestEnterprise_IntentionSpecificUpdate(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	a := NewTestAgent(t, TestACLConfigWithParams(nil))
	defer a.Shutdown()

	testrpc.WaitForTestAgent(t, a.RPC, "dc1", testrpc.WithToken(TestDefaultMasterToken))

	// insert test namespaces
	_, err := upsertTestNamespace(a.RPC, TestDefaultMasterToken, "dc1", "foo", nil)
	require.NoError(t, err)

	fooPolicy, err := upsertTestCustomizedPolicy(a.RPC, TestDefaultMasterToken, "dc1", func(policy *structs.ACLPolicy) {
		policy.Namespace = "foo"
		policy.Rules = `
		  service_prefix "" { policy = "write" intentions = "write" }
	`
	})
	require.NoError(t, err)

	fooToken, err := upsertTestToken(a.RPC, TestDefaultMasterToken, "dc1", func(token *structs.ACLToken) {
		token.Namespace = "foo"
		token.Policies = []structs.ACLTokenPolicyLink{{ID: fooPolicy.ID}}
	})
	require.NoError(t, err)

	doCreate := func(ixn *structs.Intention) string {
		t.Helper()
		req := &structs.IntentionRequest{
			Datacenter: "dc1",
			Op:         structs.IntentionOpCreate,
			Intention:  ixn,
		}
		req.Token = TestDefaultMasterToken

		var reply string
		require.NoError(t, a.RPC("Intention.Apply", req, &reply), "error inserting test data")
		return reply
	}

	doUpdate := func(ns, token string, ixn, updated *structs.Intention) (string, error) {
		id := doCreate(ixn)
		updated.ID = id

		req, err := http.NewRequest("PUT", "/v1/connect/intentions/"+id, jsonReader(updated))
		req.Header.Add("X-Consul-Token", token)
		req.Header.Add("X-Consul-Namespace", ns)
		if err != nil {
			return "", err
		}

		resp := httptest.NewRecorder()
		obj, err := a.srv.IntentionSpecific(resp, req)
		if err != nil {
			return "", err
		}

		value := obj.(intentionCreateResponse)
		return value.ID, nil
	}

	readByID := func(t *testing.T, id string) *structs.Intention {
		t.Helper()
		req := &structs.IntentionQueryRequest{
			Datacenter:  "dc1",
			IntentionID: id,
		}
		req.Token = TestDefaultMasterToken
		var resp structs.IndexedIntentions
		require.NoError(t, a.RPC("Intention.Get", req, &resp))
		require.Len(t, resp.Intentions, 1)
		return resp.Intentions[0]
	}

	requireIntention := func(t *testing.T, id string, srcNS, src, dstNS, dst string) {
		t.Helper()
		got := readByID(t, id)
		require.Equal(t, srcNS, got.SourceNS)
		require.Equal(t, src, got.SourceName)
		require.Equal(t, dstNS, got.DestinationNS)
		require.Equal(t, dst, got.DestinationName)
		require.Equal(t, structs.IntentionActionDeny, got.Action)
	}

	t.Run("wildcard namespace fails", func(t *testing.T) {
		resetIntentions(t, a)
		ixn := structs.TestIntention(t)
		ixn.SourceNS = "default"
		ixn.SourceName = "alpha"
		ixn.DestinationNS = "default"
		ixn.DestinationName = "beta"

		ixn2 := structs.TestIntention(t)
		ixn2.SourceNS = "default"
		ixn2.SourceName = "alpha"
		ixn2.DestinationNS = "default"
		ixn2.DestinationName = "beta"
		ixn2.Action = structs.IntentionActionDeny

		_, err := doUpdate(structs.WildcardSpecifier, TestDefaultMasterToken, ixn, ixn2)
		testutil.RequireErrorContains(t, err, "Bad request: Cannot use a wildcard namespace with this endpoint")
	})

	t.Run("blank namespaces defaulted to default", func(t *testing.T) {
		resetIntentions(t, a)
		ixn := structs.TestIntention(t)
		ixn.SourceNS = "default"
		ixn.SourceName = "alpha"
		ixn.DestinationNS = "default"
		ixn.DestinationName = "beta"

		ixn2 := structs.TestIntention(t)
		ixn2.SourceNS = ""
		ixn2.SourceName = "alpha"
		ixn2.DestinationNS = ""
		ixn2.DestinationName = "beta"
		ixn2.Action = structs.IntentionActionDeny

		id, err := doUpdate("", TestDefaultMasterToken, ixn, ixn2)
		require.NoError(t, err)
		requireIntention(t, id, "default", "alpha", "default", "beta")
	})

	t.Run("blank namespaces defaulted to provided namespace", func(t *testing.T) {
		resetIntentions(t, a)
		ixn := structs.TestIntention(t)
		ixn.SourceNS = "foo"
		ixn.SourceName = "alpha"
		ixn.DestinationNS = "foo"
		ixn.DestinationName = "beta"

		ixn2 := structs.TestIntention(t)
		ixn2.SourceNS = ""
		ixn2.SourceName = "alpha"
		ixn2.DestinationNS = ""
		ixn2.DestinationName = "beta"
		ixn2.Action = structs.IntentionActionDeny

		id, err := doUpdate("foo", TestDefaultMasterToken, ixn, ixn2)
		require.NoError(t, err)
		requireIntention(t, id, "foo", "alpha", "foo", "beta")
	})

	t.Run("blank namespaces defaulted to token's namespace", func(t *testing.T) {
		resetIntentions(t, a)
		ixn := structs.TestIntention(t)
		ixn.SourceNS = "foo"
		ixn.SourceName = "alpha"
		ixn.DestinationNS = "foo"
		ixn.DestinationName = "beta"

		ixn2 := structs.TestIntention(t)
		ixn2.SourceNS = ""
		ixn2.SourceName = "alpha"
		ixn2.DestinationNS = ""
		ixn2.DestinationName = "beta"
		ixn2.Action = structs.IntentionActionDeny

		id, err := doUpdate("foo", fooToken.SecretID, ixn, ixn2)
		require.NoError(t, err)
		requireIntention(t, id, "foo", "alpha", "foo", "beta")
	})
}

func splitTarget(s string) (string, string) {
	parts := strings.SplitN(s, "/", 2)
	if len(parts) == 2 {
		return parts[0], parts[1]
	} else {
		return "", s
	}
}

func createTestIntentions(t *testing.T, a *TestAgent, rest ...string) {
	require.True(t, len(rest)%3 == 0)
	for i := 0; i < len(rest); i += 3 {
		action, source, dest := rest[i], rest[i+1], rest[i+2]
		sourceNS, source := splitTarget(source)
		destNS, dest := splitTarget(dest)

		req := structs.IntentionRequest{
			Datacenter: "dc1",
			Op:         structs.IntentionOpCreate,
			Intention:  structs.TestIntention(t),
		}
		req.Token = TestDefaultMasterToken
		req.Intention.SourceNS = sourceNS
		req.Intention.SourceName = source
		req.Intention.DestinationNS = destNS
		req.Intention.DestinationName = dest
		req.Intention.Action = structs.IntentionAction(action)

		var reply string
		require.Nil(t, a.RPC("Intention.Apply", &req, &reply))
	}
}

func resetIntentions(t *testing.T, a *TestAgent) {
	t.Helper()
	entMeta := structs.WildcardEnterpriseMetaInDefaultPartition()
	args := structs.IntentionListRequest{
		Datacenter:     "dc1",
		EnterpriseMeta: *entMeta,
	}
	args.Token = TestDefaultMasterToken
	var reply structs.IndexedIntentions
	require.NoError(t, a.RPC("Intention.List", &args, &reply))

	for _, ixn := range reply.Intentions {
		args := structs.IntentionRequest{
			Datacenter: "dc1",
			Op:         structs.IntentionOpDelete,
			Intention:  &structs.Intention{ID: ixn.ID},
		}
		args.Token = TestDefaultMasterToken
		var reply string
		require.NoError(t, a.RPC("Intention.Apply", &args, &reply), "could not delete ixn %s", ixn.ID)
	}
}

func TestEnterprise_ParseIntentionStringComponent(t *testing.T) {
	cases := []struct {
		TestName     string
		Input        string
		EntMeta      *structs.EnterpriseMeta
		ExpectedAP   string
		ExpectedNS   string
		ExpectedName string
		Err          bool
	}{
		{
			TestName:     "single name",
			Input:        "foo",
			EntMeta:      &structs.EnterpriseMeta{},
			ExpectedAP:   "",
			ExpectedNS:   "",
			ExpectedName: "foo",
		},
		{
			TestName:     "namespace and name",
			Input:        "foo/bar",
			EntMeta:      &structs.EnterpriseMeta{},
			ExpectedAP:   "",
			ExpectedNS:   "foo",
			ExpectedName: "bar",
		},
		{
			TestName:     "partition, namespace, and name",
			Input:        "foo/bar/baz",
			EntMeta:      &structs.EnterpriseMeta{},
			ExpectedAP:   "foo",
			ExpectedNS:   "bar",
			ExpectedName: "baz",
		},
		{
			TestName:     "infer AP and NS from EntMeta",
			Input:        "foo",
			EntMeta:      &structs.EnterpriseMeta{Partition: "part1", Namespace: "ns1"},
			ExpectedAP:   "part1",
			ExpectedNS:   "ns1",
			ExpectedName: "foo",
		},
		{
			TestName:     "infer AP from EntMeta",
			Input:        "blah/foo",
			EntMeta:      &structs.EnterpriseMeta{Partition: "part1"},
			ExpectedAP:   "part1",
			ExpectedNS:   "blah",
			ExpectedName: "foo",
		},
		{
			TestName:     "ignore EntMeta if input declares ns",
			Input:        "foo/bar",
			EntMeta:      &structs.EnterpriseMeta{Partition: "part1", Namespace: "default"},
			ExpectedAP:   "part1",
			ExpectedNS:   "foo",
			ExpectedName: "bar",
		},
		{
			TestName:     "ignore EntMeta if input declares ap and ns",
			Input:        "blah/foo/bar",
			EntMeta:      &structs.EnterpriseMeta{Partition: "part1", Namespace: "default"},
			ExpectedAP:   "blah",
			ExpectedNS:   "foo",
			ExpectedName: "bar",
		},
		{
			TestName: "invalid input",
			Input:    "uhoh/blah/foo/bar",
			EntMeta:  &structs.EnterpriseMeta{Partition: "part1", Namespace: "default"},
			Err:      true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.TestName, func(t *testing.T) {
			ap, ns, name, err := parseIntentionStringComponent(tc.Input, tc.EntMeta)
			if tc.Err {
				require.Error(t, err)
			} else {
				require.NoError(t, err)

				assert.Equal(t, tc.ExpectedAP, ap)
				assert.Equal(t, tc.ExpectedNS, ns)
				assert.Equal(t, tc.ExpectedName, name)
			}
		})
	}
}

// makeTenantedTokens returns *structs.ACLToken for (partition/namespace):
// 	- "default/foo"
// 	- "part1/default"
// 	- "part1/foo"
func makeTenantedTokens(t *testing.T, a *TestAgent) (*structs.ACLToken, *structs.ACLToken, *structs.ACLToken) {
	t.Helper()

	// insert test namespaces
	_, err := upsertTestNamespace(a.RPC, TestDefaultMasterToken, "dc1", "foo", nil)
	require.NoError(t, err)

	fooPolicy, err := upsertTestCustomizedPolicy(a.RPC, TestDefaultMasterToken, "dc1", func(policy *structs.ACLPolicy) {
		policy.Namespace = "foo"
		policy.Rules = `service_prefix "" { policy = "read" }`
	})
	require.NoError(t, err)

	fooToken, err := upsertTestToken(a.RPC, TestDefaultMasterToken, "dc1", func(token *structs.ACLToken) {
		token.Namespace = "foo"
		token.Policies = []structs.ACLTokenPolicyLink{{ID: fooPolicy.ID}}
	})
	require.NoError(t, err)

	// insert partition part1 and namespace foo within part1
	_, err = upsertTestPartition(a.rpcClientPartitions, TestDefaultMasterToken, "part1", nil)
	require.NoError(t, err)

	_, err = upsertTestNamespaceInPartition(a.RPC, TestDefaultMasterToken, "dc1", "foo", "part1", nil)
	require.NoError(t, err)

	part1Policy, err := upsertTestCustomizedPolicy(a.RPC, TestDefaultMasterToken, "dc1", func(policy *structs.ACLPolicy) {
		policy.Partition = "part1"
		policy.Rules = `service_prefix "" { policy = "read" }`
	})
	require.NoError(t, err)

	part1Token, err := upsertTestToken(a.RPC, TestDefaultMasterToken, "dc1", func(token *structs.ACLToken) {
		token.Partition = "part1"
		token.Policies = []structs.ACLTokenPolicyLink{{ID: part1Policy.ID}}
	})
	require.NoError(t, err)

	part1fooPolicy, err := upsertTestCustomizedPolicy(a.RPC, TestDefaultMasterToken, "dc1", func(policy *structs.ACLPolicy) {
		policy.Partition = "part1"
		policy.Namespace = "foo"
		policy.Rules = `service_prefix "" { policy = "read" }`
	})
	require.NoError(t, err)

	part1fooToken, err := upsertTestToken(a.RPC, TestDefaultMasterToken, "dc1", func(token *structs.ACLToken) {
		token.Partition = "part1"
		token.Namespace = "foo"
		token.Policies = []structs.ACLTokenPolicyLink{{ID: part1fooPolicy.ID}}
	})
	require.NoError(t, err)

	return fooToken, part1Token, part1fooToken
}
