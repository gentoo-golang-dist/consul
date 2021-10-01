// +build consulent

package agent

import (
	"fmt"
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

	// insert test namespaces
	_, err := upsertTestNamespace(a.RPC, TestDefaultMasterToken, "dc1", "foo", nil)
	require.NoError(t, err)

	_, err = upsertTestNamespace(a.RPC, TestDefaultMasterToken, "dc1", "bar", nil)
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

	// Create some intentions for the tests to use
	for _, v := range [][]string{
		{"default", "alpha", "default", "beta"},
		{"foo", "alpha", "default", "beta"},
		{"default", "alpha", "foo", "beta"},
		{"foo", "alpha", "foo", "beta"},
		{"foo", "*", "default", "*"},
		{"foo", "*", "*", "*"},
	} {
		req := structs.IntentionRequest{
			Datacenter: "dc1",
			Op:         structs.IntentionOpCreate,
			Intention:  structs.TestIntention(t),
			WriteRequest: structs.WriteRequest{
				Token: TestDefaultMasterToken,
			},
		}
		req.Intention.SourceNS = v[0]
		req.Intention.SourceName = v[1]
		req.Intention.DestinationNS = v[2]
		req.Intention.DestinationName = v[3]
		var reply string
		require.Nil(t, a.RPC("Intention.Apply", &req, &reply))
	}

	doList := func(t *testing.T, ns, token string) structs.Intentions {
		t.Helper()
		req, err := http.NewRequest("GET", "/v1/connect/intentions", nil)
		req.Header.Add("X-Consul-Token", token)
		req.Header.Add("X-Consul-Namespace", ns)
		require.NoError(t, err)

		resp := httptest.NewRecorder()
		obj, err := a.srv.IntentionList(resp, req)
		require.NoError(t, err)

		value, ok := obj.(structs.Intentions)
		require.True(t, ok)
		require.NotNil(t, value)
		return value
	}

	t.Run("defaulted namespace", func(t *testing.T) {
		value := doList(t, "", TestDefaultMasterToken)
		expectIntentions(t, [][]string{
			{"default/alpha", "default/beta"},
			{"foo/alpha", "default/beta"},
			{"default/alpha", "foo/beta"},
			// {"foo/alpha", "foo/beta"},
			{"foo/*", "default/*"},
			{"foo/*", "*/*"},
		}, value)
	})

	t.Run("wildcard namespace", func(t *testing.T) {
		value := doList(t, structs.WildcardSpecifier, TestDefaultMasterToken)
		expectIntentions(t, [][]string{
			{"default/alpha", "default/beta"},
			{"foo/alpha", "default/beta"},
			{"default/alpha", "foo/beta"},
			{"foo/alpha", "foo/beta"},
			{"foo/*", "default/*"},
			{"foo/*", "*/*"},
		}, value)
	})

	t.Run("token-defaulted namespace", func(t *testing.T) {
		value := doList(t, "", fooToken.SecretID)
		expectIntentions(t, [][]string{
			// {"default/alpha", "default/beta"},
			{"foo/alpha", "default/beta"},
			{"default/alpha", "foo/beta"},
			{"foo/alpha", "foo/beta"},
			{"foo/*", "default/*"},
			{"foo/*", "*/*"},
		}, value)
	})

	t.Run("empty namespace", func(t *testing.T) {
		value := doList(t, "bar", TestDefaultMasterToken)
		expectIntentions(t, [][]string{
			// {"default/alpha", "default/beta"},
			// {"foo/alpha", "default/beta"},
			// {"default/alpha", "foo/beta"},
			// {"foo/alpha", "foo/beta"},
			// {"foo/*", "default/*"},
			{"foo/*", "*/*"},
		}, value)
	})

	t.Run("populated namespace", func(t *testing.T) {
		value := doList(t, "foo", TestDefaultMasterToken)
		expectIntentions(t, [][]string{
			// {"default/alpha", "default/beta"},
			{"foo/alpha", "default/beta"},
			{"default/alpha", "foo/beta"},
			{"foo/alpha", "foo/beta"},
			{"foo/*", "default/*"},
			{"foo/*", "*/*"},
		}, value)
	})
}

func expectIntentions(t *testing.T, expect [][]string, got structs.Intentions) {
	t.Helper()
	var gotStr [][]string
	for _, ixn := range got {
		gotStr = append(gotStr, []string{
			ixn.SourceNS + "/" + ixn.SourceName,
			ixn.DestinationNS + "/" + ixn.DestinationName,
		})
	}

	require.ElementsMatch(t, expect, gotStr)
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

	// Create some intentions for the tests to use
	for _, v := range [][]string{
		{"default", "alpha", "default", "beta"},
		{"foo", "alpha", "default", "beta"},
		{"default", "alpha", "foo", "beta"},
		{"foo", "alpha", "foo", "beta"},
		{"foo", "*", "default", "*"},
		{"foo", "*", "*", "*"},
		{"*", "*", "*", "*"},
	} {
		req := structs.IntentionRequest{
			Datacenter: "dc1",
			Op:         structs.IntentionOpCreate,
			Intention:  structs.TestIntention(t),
			WriteRequest: structs.WriteRequest{
				Token: TestDefaultMasterToken,
			},
		}
		req.Intention.SourceNS = v[0]
		req.Intention.SourceName = v[1]
		req.Intention.DestinationNS = v[2]
		req.Intention.DestinationName = v[3]
		var reply string
		require.Nil(t, a.RPC("Intention.Apply", &req, &reply))
	}

	doMatch := func(ns, token, by, name string) (structs.Intentions, error) {
		req, err := http.NewRequest("GET", "/v1/connect/intentions/match?by="+by+"&name="+name, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Add("X-Consul-Token", token)
		req.Header.Add("X-Consul-Namespace", ns)

		resp := httptest.NewRecorder()
		obj, err := a.srv.IntentionMatch(resp, req)
		if err != nil {
			return nil, err
		}

		got := obj.(map[string]structs.Intentions)

		if len(got) != 1 {
			return nil, fmt.Errorf("unexpected map keys: %v", got)
		}

		ret, ok := got[name]
		if !ok {
			return nil, fmt.Errorf("unexpected map keys: %v", got)
		}

		return ret, nil
	}

	requireMatches := func(t *testing.T, got structs.Intentions, expect [][]string) {
		t.Helper()
		var actual [][]string
		for _, ixn := range got {
			actual = append(actual, []string{
				ixn.SourceNS,
				ixn.SourceName,
				ixn.DestinationNS,
				ixn.DestinationName,
			})
		}
		require.Equal(t, expect, actual)
	}

	t.Run("wildcard namespace fails", func(t *testing.T) {
		t.Run("destination", func(t *testing.T) {
			_, err := doMatch(structs.WildcardSpecifier, TestDefaultMasterToken, "destination", "beta")
			testutil.RequireErrorContains(t, err, "Bad request: Cannot use a wildcard namespace with this endpoint")
		})

		t.Run("source", func(t *testing.T) {
			_, err := doMatch(structs.WildcardSpecifier, TestDefaultMasterToken, "source", "beta")
			testutil.RequireErrorContains(t, err, "Bad request: Cannot use a wildcard namespace with this endpoint")
		})
	})

	t.Run("blank namespaces defaulted to default", func(t *testing.T) {
		t.Run("destination", func(t *testing.T) {
			got, err := doMatch("", TestDefaultMasterToken, "destination", "beta")
			require.NoError(t, err)
			requireMatches(t, got, [][]string{
				{"default", "alpha", "default", "beta"},
				{"foo", "alpha", "default", "beta"},
				{"foo", "*", "default", "*"},
				{"foo", "*", "*", "*"},
				{"*", "*", "*", "*"},
			})
		})

		t.Run("source", func(t *testing.T) {
			got, err := doMatch("", TestDefaultMasterToken, "source", "beta")
			require.NoError(t, err)
			requireMatches(t, got, [][]string{
				{"*", "*", "*", "*"},
			})
		})
	})

	t.Run("blank namespaces defaulted to provided namespace", func(t *testing.T) {
		t.Run("destination", func(t *testing.T) {
			got, err := doMatch("foo", TestDefaultMasterToken, "destination", "beta")
			require.NoError(t, err)
			requireMatches(t, got, [][]string{
				// {"default", "alpha", "default", "beta"},
				// {"foo", "alpha", "default", "beta"},
				{"default", "alpha", "foo", "beta"},
				{"foo", "alpha", "foo", "beta"},
				// {"foo", "*", "default", "*"},
				{"foo", "*", "*", "*"},
				{"*", "*", "*", "*"},
			})
		})

		t.Run("source", func(t *testing.T) {
			got, err := doMatch("foo", TestDefaultMasterToken, "source", "beta")
			require.NoError(t, err)
			requireMatches(t, got, [][]string{
				// {"default", "alpha", "default", "beta"},
				// {"foo", "alpha", "default", "beta"},
				// {"default", "alpha", "foo", "beta"},
				// {"foo", "alpha", "foo", "beta"},
				{"foo", "*", "default", "*"},
				{"foo", "*", "*", "*"},
				{"*", "*", "*", "*"},
			})
		})
	})

	t.Run("blank namespaces defaulted to token's namespace", func(t *testing.T) {
		t.Run("destination", func(t *testing.T) {
			got, err := doMatch("", fooToken.SecretID, "destination", "beta")
			require.NoError(t, err)
			requireMatches(t, got, [][]string{
				// {"default", "alpha", "default", "beta"},
				// {"foo", "alpha", "default", "beta"},
				{"default", "alpha", "foo", "beta"},
				{"foo", "alpha", "foo", "beta"},
				// {"foo", "*", "default", "*"},
				{"foo", "*", "*", "*"},
				{"*", "*", "*", "*"},
			})
		})

		t.Run("source", func(t *testing.T) {
			got, err := doMatch("", fooToken.SecretID, "source", "beta")
			require.NoError(t, err)
			requireMatches(t, got, [][]string{
				// {"default", "alpha", "default", "beta"},
				// {"foo", "alpha", "default", "beta"},
				// {"default", "alpha", "foo", "beta"},
				// {"foo", "alpha", "foo", "beta"},
				{"foo", "*", "default", "*"},
				{"foo", "*", "*", "*"},
				{"*", "*", "*", "*"},
			})
		})
	})
}

func TestEnterprise_IntentionMatch_basic(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	a := NewTestAgent(t, "")
	defer a.Shutdown()

	testrpc.WaitForTestAgent(t, a.RPC, "dc1")
	for _, ns := range []string{"foo", "bar"} {
		_, err := upsertTestNamespace(a.RPC, TestDefaultMasterToken, "dc1", ns, nil)
		require.NoError(t, err)
	}

	// Create some intentions
	{
		insert := [][]string{
			{"foo", "*", "foo", "*"},
			{"foo", "*", "foo", "bar"},
			{"foo", "*", "foo", "baz"}, // shouldn't match
			{"foo", "*", "bar", "bar"}, // shouldn't match
			{"foo", "*", "bar", "*"},   // shouldn't match
			{"foo", "*", "*", "*"},
			{"bar", "*", "foo", "bar"}, // duplicate destination different source
		}

		for _, v := range insert {
			ixn := structs.IntentionRequest{
				Datacenter: "dc1",
				Op:         structs.IntentionOpCreate,
				Intention:  structs.TestIntention(t),
			}
			ixn.Intention.SourceNS = v[0]
			ixn.Intention.SourceName = v[1]
			ixn.Intention.DestinationNS = v[2]
			ixn.Intention.DestinationName = v[3]

			// Create
			var reply string
			require.Nil(t, a.RPC("Intention.Apply", &ixn, &reply))
		}
	}

	// Request
	req, _ := http.NewRequest("GET",
		"/v1/connect/intentions/match?by=destination&name=foo/bar", nil)
	resp := httptest.NewRecorder()
	obj, err := a.srv.IntentionMatch(resp, req)
	require.Nil(t, err)

	value := obj.(map[string]structs.Intentions)
	require.Len(t, value, 1)

	var actual [][]string
	expected := [][]string{
		{"bar", "*", "foo", "bar"},
		{"foo", "*", "foo", "bar"},
		{"foo", "*", "foo", "*"},
		{"foo", "*", "*", "*"},
	}
	for _, ixn := range value["foo/bar"] {
		actual = append(actual, []string{
			ixn.SourceNS,
			ixn.SourceName,
			ixn.DestinationNS,
			ixn.DestinationName,
		})
	}

	require.Equal(t, expected, actual)
}

func TestEnterprise_IntentionCheck_basic(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	a := NewTestAgent(t, "")
	defer a.Shutdown()

	testrpc.WaitForTestAgent(t, a.RPC, "dc1")
	for _, ns := range []string{"foo", "bar"} {
		_, err := upsertTestNamespace(a.RPC, TestDefaultMasterToken, "dc1", ns, nil)
		require.NoError(t, err)
	}

	// Create some intentions
	{
		insert := [][]string{
			{"foo", "*", "foo", "*"},
			{"foo", "*", "foo", "bar"},
			{"bar", "*", "foo", "bar"},
		}

		for _, v := range insert {
			ixn := structs.IntentionRequest{
				Datacenter: "dc1",
				Op:         structs.IntentionOpCreate,
				Intention:  structs.TestIntention(t),
			}
			ixn.Intention.SourceNS = v[0]
			ixn.Intention.SourceName = v[1]
			ixn.Intention.DestinationNS = v[2]
			ixn.Intention.DestinationName = v[3]
			ixn.Intention.Action = structs.IntentionActionDeny

			// Create
			var reply string
			require.NoError(t, a.RPC("Intention.Apply", &ixn, &reply))
		}
	}

	// Request matching intention
	{
		req, _ := http.NewRequest("GET",
			"/v1/connect/intentions/test?source=foo/bar&destination=foo/baz", nil)
		resp := httptest.NewRecorder()
		obj, err := a.srv.IntentionCheck(resp, req)
		require.NoError(t, err)
		value := obj.(*structs.IntentionQueryCheckResponse)
		require.False(t, value.Allowed)
	}

	// Request non-matching intention
	{
		req, _ := http.NewRequest("GET",
			"/v1/connect/intentions/test?source=foo/bar&destination=bar/qux", nil)
		resp := httptest.NewRecorder()
		obj, err := a.srv.IntentionCheck(resp, req)
		require.NoError(t, err)
		value := obj.(*structs.IntentionQueryCheckResponse)
		require.True(t, value.Allowed)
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

	createTestIntentions(t, a,
		"allow", "default/s1", "default/s2",
		"allow", "foo/s3", "foo/s4",
	)

	doCheck := func(ns, token, src, dst string) (bool, error) {
		req, err := http.NewRequest("GET", "/v1/connect/intentions/test?source="+src+"&destination="+dst, nil)
		if err != nil {
			return false, err
		}
		req.Header.Add("X-Consul-Token", token)
		req.Header.Add("X-Consul-Namespace", ns)

		resp := httptest.NewRecorder()
		obj, err := a.srv.IntentionCheck(resp, req)
		if err != nil {
			return false, err
		}

		got := obj.(*structs.IntentionQueryCheckResponse)

		return got.Allowed, nil
	}

	t.Run("wildcard namespace fails", func(t *testing.T) {
		_, err := doCheck(structs.WildcardSpecifier, TestDefaultMasterToken, "alpha", "beta")
		testutil.RequireErrorContains(t, err, "Bad request: Cannot use a wildcard namespace with this endpoint")
	})

	t.Run("blank namespaces defaulted to default", func(t *testing.T) {
		allowed, err := doCheck("", TestDefaultMasterToken, "s1", "s2")
		require.NoError(t, err)
		require.True(t, allowed)
	})

	t.Run("blank namespaces defaulted to provided namespace", func(t *testing.T) {
		allowed, err := doCheck("foo", TestDefaultMasterToken, "s3", "s4")
		require.NoError(t, err)
		require.True(t, allowed)
	})

	t.Run("blank namespaces defaulted to token's namespace", func(t *testing.T) {
		allowed, err := doCheck("", fooToken.SecretID, "s3", "s4")
		require.NoError(t, err)
		require.True(t, allowed)
	})
}

func TestEnterprise_IntentionPutExact(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	a := NewTestAgent(t, "")
	defer a.Shutdown()
	testrpc.WaitForTestAgent(t, a.RPC, "dc1")

	// insert test namespaces
	for _, ns := range []string{"foo", "bar"} {
		_, err := upsertTestNamespace(a.RPC, "", "dc1", ns, nil)
		require.NoError(t, err)
	}

	t.Run("success", func(t *testing.T) {
		ixn := structs.TestIntention(t)
		ixn.SourceNS = "foo"
		ixn.SourceName = "oof"
		ixn.DestinationNS = "bar"
		ixn.DestinationName = "rab"
		req, err := http.NewRequest("PUT", "/v1/connect/intentions?source=foo/oof&destination=bar/rab", jsonReader(ixn))
		require.NoError(t, err)

		resp := httptest.NewRecorder()
		obj, err := a.srv.IntentionExact(resp, req)
		require.NoError(t, err)
		require.True(t, obj.(bool))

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
			require.Equal(t, "bar", actual.DestinationNS)
			require.Equal(t, "rab", actual.DestinationName)
			require.Empty(t, actual.ID) // new style
		}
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

	// insert test namespaces
	for _, ns := range []string{"foo", "bar"} {
		_, err := upsertTestNamespace(a.RPC, "", "dc1", ns, nil)
		require.NoError(t, err)
	}

	ixn := structs.TestIntention(t)
	ixn.SourceNS = "foo"
	ixn.SourceName = "oof"
	ixn.DestinationNS = "bar"
	ixn.DestinationName = "rab"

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
		require.Equal(t, "foo", actual.SourceNS)
		require.Equal(t, "oof", actual.SourceName)
		require.Equal(t, "bar", actual.DestinationNS)
		require.Equal(t, "rab", actual.DestinationName)
		require.Empty(t, actual.ID) // new style
	}

	t.Run("success", func(t *testing.T) {
		// Delete the intention
		req, err := http.NewRequest("DELETE", "/v1/connect/intentions/exact?source=foo/oof&destination=bar/rab", nil)
		require.NoError(t, err)

		resp := httptest.NewRecorder()
		obj, err := a.srv.IntentionExact(resp, req)
		require.NoError(t, err)
		require.Equal(t, true, obj)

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
