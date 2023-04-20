//go:build consulent
// +build consulent

package consul

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/hashicorp/consul/proto/private/pbpartition"

	"github.com/stretchr/testify/require"

	msgpackrpc "github.com/hashicorp/consul-net-rpc/net-rpc-msgpackrpc"
	"github.com/hashicorp/consul-net-rpc/net/rpc"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/sdk/testutil"
)

// This test applies to legacy intention operations.
func TestIntention_Enterprise_ACLEnforcement(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	_, srv, codec := testACLServerWithConfig(t, nil, false)
	waitForLeaderEstablishment(t, srv)

	insertTestNamespaces(t, srv, "")

	fooWrite, err := upsertTestTokenWithPolicyRules(codec, TestDefaultInitialManagementToken, "dc1", `namespace "foo" { service_prefix "" { policy = "deny" intentions = "write" } }`)
	require.NoError(t, err)
	fooRead, err := upsertTestTokenWithPolicyRules(codec, TestDefaultInitialManagementToken, "dc1", `namespace "foo" { service_prefix "" { policy = "deny" intentions = "read" } }`)
	require.NoError(t, err)
	barWrite, err := upsertTestTokenWithPolicyRules(codec, TestDefaultInitialManagementToken, "dc1", `namespace "bar" { service_prefix "" { policy = "deny" intentions = "write" } }`)
	require.NoError(t, err)
	barRead, err := upsertTestTokenWithPolicyRules(codec, TestDefaultInitialManagementToken, "dc1", `namespace "bar" { service_prefix "" { policy = "deny" intentions = "read" } }`)
	require.NoError(t, err)
	bazWrite, err := upsertTestTokenWithPolicyRules(codec, TestDefaultInitialManagementToken, "dc1", `namespace "baz" { service_prefix "" { policy = "deny" intentions = "write" } }`)
	require.NoError(t, err)
	denyToken, err := upsertTestTokenWithPolicyRules(codec, TestDefaultInitialManagementToken, "dc1", `namespace_prefix "" { service_prefix "" { policy = "deny" intentions = "deny" } }`)
	require.NoError(t, err)
	multiWrite, err := upsertTestTokenWithPolicyRules(codec, TestDefaultInitialManagementToken, "dc1", `namespace_prefix "" { service_prefix "" { policy = "deny" intentions = "write" } }`)
	require.NoError(t, err)

	doIntentionCreate := func(t *testing.T, token string, sourceNS, destNS, dest string, deny bool) string {
		t.Helper()
		ixn := structs.IntentionRequest{
			Datacenter: "dc1",
			Op:         structs.IntentionOpCreate,
			Intention: &structs.Intention{
				SourceNS:        sourceNS,
				SourceName:      "*",
				DestinationNS:   destNS,
				DestinationName: dest,
				Action:          structs.IntentionActionAllow,
				SourceType:      structs.IntentionSourceConsul,
			},
			WriteRequest: structs.WriteRequest{Token: token},
		}
		var reply string
		err := msgpackrpc.CallWithCodec(codec, "Intention.Apply", &ixn, &reply)
		if deny {
			require.Error(t, err)
			require.True(t, acl.IsErrPermissionDenied(err))
			return ""
		} else {
			require.NoError(t, err)
			require.NotEmpty(t, reply)
			return reply
		}
	}

	t.Run("deny-write-for-read-token", func(t *testing.T) {
		// ensures that all the read tokens cannot write intentions
		doIntentionCreate(t, fooRead.SecretID, "bar", "foo", "*", true)
		doIntentionCreate(t, fooRead.SecretID, "foo", "bar", "*", true)
		doIntentionCreate(t, barRead.SecretID, "bar", "foo", "*", true)
		doIntentionCreate(t, barRead.SecretID, "foo", "bar", "*", true)
	})

	t.Run("deny-write-for-ns-mistmatch", func(t *testing.T) {
		// these tokens have write access in the source namespace but not the destination
		doIntentionCreate(t, fooWrite.SecretID, "foo", "bar", "*", true)
		doIntentionCreate(t, barWrite.SecretID, "bar", "foo", "*", true)
	})

	foobarIntention := ""
	barfooIntention := ""
	bazbarIntention := ""
	allowWriteOk := t.Run("allow-write", func(t *testing.T) {
		// the tokens used DO have write access in the destination namespace
		// and therefore these should be allowed
		foobarIntention = doIntentionCreate(t, barWrite.SecretID, "foo", "bar", "*", false)
		barfooIntention = doIntentionCreate(t, fooWrite.SecretID, "bar", "foo", "*", false)
		bazbarIntention = doIntentionCreate(t, barWrite.SecretID, "baz", "bar", "*", false)
	})

	requireAllowWrite := func(t *testing.T) {
		t.Helper()
		if !allowWriteOk {
			t.Skip("Skipping because the allow-write subtest failed")
		}
	}

	doIntentionRead := func(t *testing.T, token string, intentionID string, deny bool) {
		t.Helper()
		requireAllowWrite(t)
		req := &structs.IntentionQueryRequest{
			Datacenter:   "dc1",
			IntentionID:  intentionID,
			QueryOptions: structs.QueryOptions{Token: token},
		}

		var resp structs.IndexedIntentions
		err := msgpackrpc.CallWithCodec(codec, "Intention.Get", req, &resp)
		if deny {
			require.Error(t, err)
			require.True(t, acl.IsErrPermissionDenied(err))
		} else {
			require.NoError(t, err)
			require.Len(t, resp.Intentions, 1)
		}
	}

	t.Run("allow-read-for-foo-token", func(t *testing.T) {
		// intentions:read granted on the intention's destination
		doIntentionRead(t, fooRead.SecretID, barfooIntention, false)
		// intentions:read granted on the intention's source
		doIntentionRead(t, fooRead.SecretID, foobarIntention, false)
	})

	t.Run("allow-read-for-bar-token", func(t *testing.T) {
		// intentions:read granted on the intention's destination
		doIntentionRead(t, barRead.SecretID, foobarIntention, false)
		doIntentionRead(t, barRead.SecretID, bazbarIntention, false)
		// intentions:read granted on the intention's source
		doIntentionRead(t, barRead.SecretID, barfooIntention, false)
	})

	t.Run("allow-read-for-baz-token", func(t *testing.T) {
		// intentions:read granted for the intention's source
		doIntentionRead(t, bazWrite.SecretID, bazbarIntention, false)
	})

	t.Run("deny-read-for-baz-token", func(t *testing.T) {
		// the token only can read intentions involving the baz namespace
		// which neither of these does
		doIntentionRead(t, bazWrite.SecretID, foobarIntention, true)
		doIntentionRead(t, bazWrite.SecretID, barfooIntention, true)
	})

	doIntentionList := func(t *testing.T, token string, deny bool, expectedIntentions int) {
		t.Helper()
		requireAllowWrite(t)
		req := &structs.IntentionListRequest{
			Datacenter:     "dc1",
			QueryOptions:   structs.QueryOptions{Token: token},
			EnterpriseMeta: *structs.WildcardEnterpriseMetaInDefaultPartition(),
		}

		var resp structs.IndexedIntentions
		err := msgpackrpc.CallWithCodec(codec, "Intention.List", req, &resp)
		// even with permission denied this should return success but with an empty list
		require.NoError(t, err)
		if deny {
			require.Empty(t, resp.Intentions)
		} else {
			require.Len(t, resp.Intentions, expectedIntentions)
		}
	}

	t.Run("allow-list-for-foo-token", func(t *testing.T) {
		// This should be able to list the foo -> bar and
		// bar -> foo intentions but not baz -> bar
		doIntentionList(t, fooRead.SecretID, false, 2)
	})

	t.Run("allow-list-for-bar-token", func(t *testing.T) {
		// this should be able to list all intentions as they
		// all involve the bar namespace somehow
		doIntentionList(t, barRead.SecretID, false, 3)
	})

	t.Run("allow-list-for-baz-token", func(t *testing.T) {
		// this should only be able to list the single token
		// affecting the baz namespace
		doIntentionList(t, bazWrite.SecretID, false, 1)
	})

	t.Run("deny-list-for-deny-token", func(t *testing.T) {
		doIntentionList(t, denyToken.SecretID, true, 0)
	})

	doIntentionMatch := func(t *testing.T, token string, matchType structs.IntentionMatchType, ns string, deny bool, expectedMatches int) {
		t.Helper()
		requireAllowWrite(t)
		req := &structs.IntentionQueryRequest{
			Datacenter: "dc1",
			Match: &structs.IntentionQueryMatch{
				Type: matchType,
				Entries: []structs.IntentionMatchEntry{
					{
						Namespace: ns,
						Name:      "*",
					},
				},
			},
			QueryOptions: structs.QueryOptions{Token: token},
		}

		var resp structs.IndexedIntentionMatches
		err := msgpackrpc.CallWithCodec(codec, "Intention.Match", req, &resp)
		if deny {
			require.Error(t, err)
			require.Empty(t, resp.Matches)
		} else {
			require.NoError(t, err)
			require.Len(t, resp.Matches, 1)
			require.Len(t, resp.Matches[0], expectedMatches)
		}
	}

	t.Run("allow-match-for-foo-token", func(t *testing.T) {
		doIntentionMatch(t, fooRead.SecretID, structs.IntentionMatchDestination, "foo", false, 1)
		doIntentionMatch(t, fooRead.SecretID, structs.IntentionMatchSource, "foo", false, 1)
	})

	t.Run("allow-match-for-bar-token", func(t *testing.T) {
		doIntentionMatch(t, barRead.SecretID, structs.IntentionMatchDestination, "bar", false, 2)
		doIntentionMatch(t, barRead.SecretID, structs.IntentionMatchSource, "bar", false, 1)
	})

	t.Run("allow-match-for-baz-token", func(t *testing.T) {
		doIntentionMatch(t, bazWrite.SecretID, structs.IntentionMatchDestination, "baz", false, 0)
		doIntentionMatch(t, bazWrite.SecretID, structs.IntentionMatchSource, "baz", false, 1)
	})

	t.Run("deny-match-for-deny-token", func(t *testing.T) {
		doIntentionMatch(t, denyToken.SecretID, structs.IntentionMatchSource, "foo", true, 0)
		doIntentionMatch(t, denyToken.SecretID, structs.IntentionMatchSource, "bar", true, 0)
		doIntentionMatch(t, denyToken.SecretID, structs.IntentionMatchSource, "baz", true, 0)
		doIntentionMatch(t, denyToken.SecretID, structs.IntentionMatchDestination, "foo", true, 0)
		doIntentionMatch(t, denyToken.SecretID, structs.IntentionMatchDestination, "bar", true, 0)
		doIntentionMatch(t, denyToken.SecretID, structs.IntentionMatchDestination, "baz", true, 0)
	})

	doIntentionUpdate := func(t *testing.T, token string, intentionID, destNS, description string, deny bool) {
		t.Helper()
		requireAllowWrite(t)
		ixn := structs.IntentionRequest{
			Datacenter: "dc1",
			Op:         structs.IntentionOpUpdate,
			Intention: &structs.Intention{
				ID:              intentionID,
				SourceNS:        "default",
				SourceName:      "*",
				DestinationNS:   destNS,
				DestinationName: "*",
				Description:     description,
				Action:          structs.IntentionActionAllow,
				SourceType:      structs.IntentionSourceConsul,
			},
			WriteRequest: structs.WriteRequest{Token: token},
		}
		var reply string
		err := msgpackrpc.CallWithCodec(codec, "Intention.Apply", &ixn, &reply)
		if deny {
			require.Error(t, err)
			require.True(t, acl.IsErrPermissionDenied(err))
		} else {
			require.NoError(t, err)
		}
	}

	t.Run("deny-update-for-foo-token", func(t *testing.T) {
		// token with foo privs can only edit intentions in the foo namespace
		doIntentionUpdate(t, fooWrite.SecretID, barfooIntention, "foo", "bar-desc", false)
		doIntentionUpdate(t, fooWrite.SecretID, foobarIntention, "bar", "foo-desc", true)
	})

	t.Run("allow-update-for-multi-token", func(t *testing.T) {
		// this token can edit multiple namespaces
		doIntentionUpdate(t, multiWrite.SecretID, bazbarIntention, "bar", "baz-desc", false)
		doIntentionUpdate(t, multiWrite.SecretID, barfooIntention, "foo", "bar-desc", false)
	})

	doIntentionDelete := func(t *testing.T, token string, intentionID string, deny bool) {
		t.Helper()
		requireAllowWrite(t)
		ixn := structs.IntentionRequest{
			Datacenter: "dc1",
			Op:         structs.IntentionOpDelete,
			Intention: &structs.Intention{
				ID: intentionID,
			},
			WriteRequest: structs.WriteRequest{Token: token},
		}
		var reply string
		err := msgpackrpc.CallWithCodec(codec, "Intention.Apply", &ixn, &reply)
		if deny {
			require.Error(t, err)
			require.True(t, acl.IsErrPermissionDenied(err))
		} else {
			require.NoError(t, err)
		}
	}

	t.Run("deny-delete-for-read-token", func(t *testing.T) {
		doIntentionDelete(t, fooRead.SecretID, barfooIntention, true)
		doIntentionDelete(t, barRead.SecretID, foobarIntention, true)
	})

	t.Run("deny-delete-ns-mismatch", func(t *testing.T) {
		doIntentionDelete(t, fooWrite.SecretID, foobarIntention, true)
		doIntentionDelete(t, barWrite.SecretID, barfooIntention, true)
	})

	t.Run("allow-delete", func(t *testing.T) {
		doIntentionDelete(t, barWrite.SecretID, foobarIntention, false)
		doIntentionDelete(t, fooWrite.SecretID, barfooIntention, false)
		doIntentionDelete(t, multiWrite.SecretID, bazbarIntention, false)
	})
}

// This test applies to legacy intention operations.
func TestIntention_Enterprise_WildcardACLEnforcement(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	// this test is specifically designed to exercise enforcement of ACLs
	// with regards to wildcarded namespaces.
	t.Parallel()

	_, srv, codec := testACLServerWithConfig(t, nil, false)
	waitForLeaderEstablishment(t, srv)

	insertTestNamespaces(t, srv, "")

	// create some test policies.

	writeToken, err := upsertTestTokenWithPolicyRules(codec, TestDefaultInitialManagementToken, "dc1", `namespace_prefix "" { service_prefix "" { policy = "deny" intentions = "write" } }`)
	require.NoError(t, err)
	writeRestrictedToken, err := upsertTestTokenWithPolicyRules(codec, TestDefaultInitialManagementToken, "dc1", `namespace_prefix "" { service_prefix "" { policy = "deny" intentions = "write" } } namespace "foo" { service_prefix "" { policy = "read"} }`)
	require.NoError(t, err)
	readToken, err := upsertTestTokenWithPolicyRules(codec, TestDefaultInitialManagementToken, "dc1", `namespace_prefix "" { service_prefix "" { policy = "deny" intentions = "read" } }`)
	require.NoError(t, err)
	fooToken, err := upsertTestTokenWithPolicyRules(codec, TestDefaultInitialManagementToken, "dc1", `namespace "foo" { service_prefix "" { policy = "deny" intentions = "write" } }`)
	require.NoError(t, err)
	denyToken, err := upsertTestTokenWithPolicyRules(codec, TestDefaultInitialManagementToken, "dc1", `namespace_prefix "" { service_prefix "" { policy = "deny" intentions = "deny" }}`)
	require.NoError(t, err)

	doIntentionCreate := func(t *testing.T, token string, destNS string, deny bool) string {
		t.Helper()
		ixn := structs.IntentionRequest{
			Datacenter: "dc1",
			Op:         structs.IntentionOpCreate,
			Intention: &structs.Intention{
				SourceNS:        "*",
				SourceName:      "*",
				DestinationNS:   destNS,
				DestinationName: "*",
				Action:          structs.IntentionActionAllow,
				SourceType:      structs.IntentionSourceConsul,
			},
			WriteRequest: structs.WriteRequest{Token: token},
		}
		var reply string
		err := msgpackrpc.CallWithCodec(codec, "Intention.Apply", &ixn, &reply)
		if deny {
			require.Error(t, err)
			require.True(t, acl.IsErrPermissionDenied(err))
			return ""
		} else {
			require.NoError(t, err)
			require.NotEmpty(t, reply)
			return reply
		}
	}

	t.Run("deny-write-for-read-token", func(t *testing.T) {
		// This tests ensures that tokens with only read access to all intentions
		// cannot create a wildcard intention
		doIntentionCreate(t, readToken.SecretID, "*", true)
	})

	t.Run("deny-write-for-restricted-token", func(t *testing.T) {
		// This tests ensures that just having the service "" prefix rule
		// in most namespaces isn't enough. The policy doesn't grant write access
		// in a single namespace and therefore this token does not have permissions
		// to create/update wildcard rules as they would affect that namespace.
		doIntentionCreate(t, writeRestrictedToken.SecretID, "*", true)
	})

	var (
		intentionID    string
		fooIntentionID string
	)
	allowWriteOk := t.Run("allow-write", func(t *testing.T) {
		// tests that a token with all the required privileges can create
		// intentions with a wildcard destination
		intentionID = doIntentionCreate(t, writeToken.SecretID, "*", false)
		fooIntentionID = doIntentionCreate(t, writeToken.SecretID, "foo", false)
	})

	requireAllowWrite := func(t *testing.T) {
		t.Helper()
		if !allowWriteOk {
			t.Skip("Skipping because the allow-write subtest failed")
		}
	}

	doIntentionRead := func(t *testing.T, token string, deny bool) {
		t.Helper()
		requireAllowWrite(t)
		req := &structs.IntentionQueryRequest{
			Datacenter:   "dc1",
			IntentionID:  intentionID,
			QueryOptions: structs.QueryOptions{Token: token},
		}

		var resp structs.IndexedIntentions
		err := msgpackrpc.CallWithCodec(codec, "Intention.Get", req, &resp)
		if deny {
			require.Error(t, err)
			require.True(t, acl.IsErrPermissionDenied(err))
		} else {
			require.NoError(t, err)
			require.Len(t, resp.Intentions, 1)
			require.Equal(t, "*", resp.Intentions[0].DestinationName)
		}
	}

	t.Run("allow-read-for-write-token", func(t *testing.T) {
		doIntentionRead(t, writeToken.SecretID, false)
	})

	t.Run("allow-read-for-read-token", func(t *testing.T) {
		doIntentionRead(t, readToken.SecretID, false)
	})

	t.Run("allow-read-for-foo-token", func(t *testing.T) {
		// this test ensures that having intentions:read in
		// one namespace allows you to read intentions
		// with a wildcard namespace
		doIntentionRead(t, fooToken.SecretID, false)
	})

	t.Run("deny-read-for-deny-token", func(t *testing.T) {
		doIntentionRead(t, denyToken.SecretID, true)
	})

	doIntentionList := func(t *testing.T, token string, expectDest []string, deny bool) {
		t.Helper()
		requireAllowWrite(t)
		req := &structs.IntentionListRequest{
			Datacenter:   "dc1",
			QueryOptions: structs.QueryOptions{Token: token},
		}

		var resp structs.IndexedIntentions
		err := msgpackrpc.CallWithCodec(codec, "Intention.List", req, &resp)
		// even with permission denied this should return success but with an empty list
		require.NoError(t, err)
		if deny {
			require.Empty(t, resp.Intentions)
		} else {
			var got []string
			for _, ixn := range resp.Intentions {
				sn := ixn.DestinationServiceName()
				got = append(got, sn.String())
			}
			require.Equal(t, expectDest, got)
		}
	}

	t.Run("allow-list-for-write-token", func(t *testing.T) {
		doIntentionList(t, writeToken.SecretID, []string{"default/foo/*", "default/*/*"}, false)
	})

	t.Run("allow-list-for-read-token", func(t *testing.T) {
		doIntentionList(t, readToken.SecretID, []string{"default/foo/*", "default/*/*"}, false)
	})

	t.Run("deny-list-for-deny-token", func(t *testing.T) {
		doIntentionList(t, denyToken.SecretID, []string{"default/foo/*", "default/*/*"}, true)
	})

	doIntentionMatch := func(t *testing.T, token string, deny bool) {
		t.Helper()
		requireAllowWrite(t)
		req := &structs.IntentionQueryRequest{
			Datacenter: "dc1",
			Match: &structs.IntentionQueryMatch{
				Type: structs.IntentionMatchDestination,
				Entries: []structs.IntentionMatchEntry{
					{
						Namespace: "default",
						Name:      "*",
					},
				},
			},
			QueryOptions: structs.QueryOptions{Token: token},
		}

		var resp structs.IndexedIntentionMatches
		err := msgpackrpc.CallWithCodec(codec, "Intention.Match", req, &resp)
		if deny {
			require.Error(t, err)
			require.Empty(t, resp.Matches)
		} else {
			require.NoError(t, err)
			require.Len(t, resp.Matches, 1)
			require.Len(t, resp.Matches[0], 1)
			require.Equal(t, "*", resp.Matches[0][0].DestinationName)
		}
	}

	t.Run("allow-match-for-write-token", func(t *testing.T) {
		doIntentionMatch(t, writeToken.SecretID, false)
	})

	t.Run("allow-match-for-read-token", func(t *testing.T) {
		doIntentionMatch(t, readToken.SecretID, false)
	})

	t.Run("deny-match-for-deny-token", func(t *testing.T) {
		doIntentionMatch(t, denyToken.SecretID, true)
	})

	doIntentionUpdate := func(t *testing.T, token string, intentionID, destNS, description string, deny bool) {
		t.Helper()
		requireAllowWrite(t)
		ixn := structs.IntentionRequest{
			Datacenter: "dc1",
			Op:         structs.IntentionOpUpdate,
			Intention: &structs.Intention{
				ID:              intentionID,
				SourceNS:        "default",
				SourceName:      "*",
				DestinationNS:   destNS,
				DestinationName: "*",
				Description:     description,
				Action:          structs.IntentionActionAllow,
				SourceType:      structs.IntentionSourceConsul,
			},
			WriteRequest: structs.WriteRequest{Token: token},
		}
		var reply string
		err := msgpackrpc.CallWithCodec(codec, "Intention.Apply", &ixn, &reply)
		if deny {
			require.Error(t, err)
			require.True(t, acl.IsErrPermissionDenied(err))
		} else {
			require.NoError(t, err)
		}
	}

	wildIntentionID := intentionID

	t.Run("deny-update-for-foo-token", func(t *testing.T) {
		// token with foo privs can only edit intentions in the foo namespace
		doIntentionUpdate(t, fooToken.SecretID, fooIntentionID, "foo", "foo-desc", false)
		doIntentionUpdate(t, fooToken.SecretID, wildIntentionID, "*", "foo-desc", true)
	})

	t.Run("allow-update-for-prefix-token", func(t *testing.T) {
		// this token can edit multiple namespaces
		doIntentionUpdate(t, writeToken.SecretID, fooIntentionID, "foo", "foo-desc-two", false)
		doIntentionUpdate(t, writeToken.SecretID, wildIntentionID, "*", "wild-desc-two", false)
	})

	doIntentionDelete := func(t *testing.T, token string, deny bool) {
		t.Helper()
		requireAllowWrite(t)
		ixn := structs.IntentionRequest{
			Datacenter: "dc1",
			Op:         structs.IntentionOpDelete,
			Intention: &structs.Intention{
				ID: intentionID,
			},
			WriteRequest: structs.WriteRequest{Token: token},
		}
		var reply string
		err := msgpackrpc.CallWithCodec(codec, "Intention.Apply", &ixn, &reply)
		if deny {
			require.Error(t, err)
			require.True(t, acl.IsErrPermissionDenied(err))
		} else {
			require.NoError(t, err)
		}
	}

	t.Run("deny-delete-for-read-token", func(t *testing.T) {
		doIntentionDelete(t, readToken.SecretID, true)
	})

	t.Run("allow-delete", func(t *testing.T) {
		// tests that a token with all the required privileges can delete
		// intentions with a wildcard destination
		doIntentionDelete(t, writeToken.SecretID, false)
	})
}

func TestIntention_Enterprise_Check_ACLEnforcement(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	// Intention.Check only requires service:read on the destination of the query
	// so this test is just ensuring that ACL enforcement based on namespaces works
	t.Parallel()
	_, srv, codec := testACLServerWithConfig(t, nil, false)
	waitForLeaderEstablishment(t, srv)

	// create some test policies.

	fooToken, err := upsertTestTokenWithPolicyRules(codec, TestDefaultInitialManagementToken, "dc1", `namespace "foo" { service_prefix "" { policy = "read" } }`)
	require.NoError(t, err)
	barToken, err := upsertTestTokenWithPolicyRules(codec, TestDefaultInitialManagementToken, "dc1", `namespace "bar" { service_prefix "" { policy = "read" } }`)
	require.NoError(t, err)

	// Setup the Request
	req := &structs.IntentionQueryRequest{
		Datacenter: "dc1",
		Check: &structs.IntentionQueryCheck{
			SourceNS:        "bar",
			SourceName:      "web",
			DestinationNS:   "foo",
			DestinationName: "api",
			SourceType:      structs.IntentionSourceConsul,
		},
	}
	req.QueryOptions.Token = barToken.SecretID
	var resp structs.IntentionQueryCheckResponse

	err = msgpackrpc.CallWithCodec(codec, "Intention.Check", req, &resp)
	require.Error(t, err)
	require.True(t, acl.IsErrPermissionDenied(err))

	req.QueryOptions.Token = fooToken.SecretID
	err = msgpackrpc.CallWithCodec(codec, "Intention.Check", req, &resp)
	require.NoError(t, err)
	// denied because there are no intentions and the default ACL policy is deny
	require.False(t, resp.Allowed)
}

// This test applies to legacy intention operations.
func TestIntentionApply_Enterprise_deleteGood(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	dir1, s1 := testServer(t)
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	waitForLeaderEstablishment(t, s1)
	insertTestNamespaces(t, s1, "")

	// Setup a basic record to create
	ixn := structs.IntentionRequest{
		Datacenter: "dc1",
		Op:         structs.IntentionOpCreate,
		Intention: &structs.Intention{
			SourceNS:        "foo",
			SourceName:      "test",
			DestinationNS:   "foo",
			DestinationName: "test",
			Action:          structs.IntentionActionAllow,
		},
	}
	var reply string

	// Create
	require.Nil(t, msgpackrpc.CallWithCodec(codec, "Intention.Apply", &ixn, &reply))
	require.NotEmpty(t, reply)

	// Delete
	ixn.Op = structs.IntentionOpDelete
	ixn.Intention.ID = reply
	require.Nil(t, msgpackrpc.CallWithCodec(codec, "Intention.Apply", &ixn, &reply))

	// Read
	ixn.Intention.ID = reply
	{
		req := &structs.IntentionQueryRequest{
			Datacenter:  "dc1",
			IntentionID: ixn.Intention.ID,
		}
		var resp structs.IndexedIntentions
		err := msgpackrpc.CallWithCodec(codec, "Intention.Get", req, &resp)
		require.NotNil(t, err)
		require.Contains(t, err, ErrIntentionNotFound.Error())
	}
}

func TestIntentionCheck_Enterprise_match(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	_, srv, codec := testACLServerWithConfig(t, nil, false)
	waitForLeaderEstablishment(t, srv)
	insertTestNamespaces(t, srv, "")

	token, err := upsertTestTokenWithPolicyRules(codec, TestDefaultInitialManagementToken, "dc1", `
	namespace "foo" {
		service_prefix "" { policy = "read" }
	}
	`)
	require.NoError(t, err)

	// Create some intentions
	{
		insert := [][]string{
			{"foo", "*", "foo", "*"},
			{"foo", "*", "foo", "bar"},
			{"bar", "*", "foo", "bar"}, // duplicate destination different source
		}

		for _, v := range insert {
			ixn := structs.IntentionRequest{
				Datacenter: "dc1",
				Op:         structs.IntentionOpCreate,
				Intention: &structs.Intention{
					SourceNS:        v[0],
					SourceName:      v[1],
					DestinationNS:   v[2],
					DestinationName: v[3],
					Action:          structs.IntentionActionAllow,
				},
				WriteRequest: structs.WriteRequest{Token: TestDefaultInitialManagementToken},
			}
			// Create
			var reply string
			require.NoError(t, msgpackrpc.CallWithCodec(codec, "Intention.Apply", &ixn, &reply))
		}
	}

	// Check
	req := &structs.IntentionQueryRequest{
		Datacenter: "dc1",
		Check: &structs.IntentionQueryCheck{
			SourceNS:        "foo",
			SourceName:      "qux",
			DestinationNS:   "foo",
			DestinationName: "bar",
			SourceType:      structs.IntentionSourceConsul,
		},
		QueryOptions: structs.QueryOptions{Token: token.SecretID},
	}
	var resp structs.IntentionQueryCheckResponse
	require.NoError(t, msgpackrpc.CallWithCodec(codec, "Intention.Check", req, &resp))
	require.True(t, resp.Allowed)

	// Test no match for sanity
	{
		req := &structs.IntentionQueryRequest{
			Datacenter: "dc1",
			Check: &structs.IntentionQueryCheck{
				SourceNS:        "baz",
				SourceName:      "qux",
				DestinationNS:   "foo",
				DestinationName: "bar",
				SourceType:      structs.IntentionSourceConsul,
			},
			QueryOptions: structs.QueryOptions{Token: token.SecretID},
		}
		var resp structs.IntentionQueryCheckResponse
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Intention.Check", req, &resp))
		require.False(t, resp.Allowed)
	}
}

// Checks that IntentionCheck respects server ACL configuration.
func TestIntentionCheck_Enterprise_ACL_ServerDefaults(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	run := func(t *testing.T, codec rpc.ClientCodec, allow bool) {
		t.Helper()
		req := &structs.IntentionQueryRequest{
			Datacenter: "dc1",
			Check: &structs.IntentionQueryCheck{
				SourceNS:        "foo",
				SourceName:      "bar",
				DestinationNS:   "foo",
				DestinationName: "qux",
				SourceType:      structs.IntentionSourceConsul,
			},
		}
		req.Token = "root"
		var resp structs.IntentionQueryCheckResponse
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Intention.Check", req, &resp))
		require.Equal(t, resp.Allowed, allow)
	}

	t.Run("default server with no ACL", func(t *testing.T) {
		_, s1 := testServer(t)
		codec := rpcClient(t, s1)
		waitForLeaderEstablishment(t, s1)

		run(t, codec, true)
	})

	t.Run("default deny with allowlist ACLs", func(t *testing.T) {
		_, s1 := testServerWithConfig(t, func(c *Config) {
			c.PrimaryDatacenter = "dc1"
			c.ACLsEnabled = true
			c.ACLInitialManagementToken = "root"
			c.ACLResolverSettings.ACLDefaultPolicy = "deny"
		})
		codec := rpcClient(t, s1)
		waitForLeaderEstablishment(t, s1)

		run(t, codec, false)
	})

	t.Run("default allow with denylist ACLs", func(t *testing.T) {
		_, s1 := testServerWithConfig(t, func(c *Config) {
			c.PrimaryDatacenter = "dc1"
			c.ACLsEnabled = true
			c.ACLInitialManagementToken = "root"
			c.ACLResolverSettings.ACLDefaultPolicy = "allow"
		})
		codec := rpcClient(t, s1)
		waitForLeaderEstablishment(t, s1)

		run(t, codec, true)
	})
}

// Test the Check method requires service:read permission.
func TestIntentionCheck_Enterprise_aclDeny(t *testing.T) {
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
	codec := rpcClient(t, s1)
	defer codec.Close()

	waitForLeaderEstablishment(t, s1)

	rules := `
service "bar" {
	policy = "read"
}`
	token := createToken(t, codec, rules)

	// Check
	req := &structs.IntentionQueryRequest{
		Datacenter: "dc1",
		Check: &structs.IntentionQueryCheck{
			SourceNS:        "foo",
			SourceName:      "qux",
			DestinationNS:   "foo",
			DestinationName: "baz",
			SourceType:      structs.IntentionSourceConsul,
		},
	}
	req.Token = token
	var resp structs.IntentionQueryCheckResponse
	err := msgpackrpc.CallWithCodec(codec, "Intention.Check", req, &resp)
	require.True(t, acl.IsErrPermissionDenied(err))
}

// Test basic matching. We don't need to exhaustively test inputs since this
// is tested in the agent/consul/state package.
func TestIntentionMatch_Enterprise_good(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	dir1, s1 := testServer(t)
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	waitForLeaderEstablishment(t, s1)
	insertTestNamespaces(t, s1, "")

	// Create some records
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
				Intention: &structs.Intention{
					SourceNS:        v[0],
					SourceName:      v[1],
					DestinationNS:   v[2],
					DestinationName: v[3],
					Action:          structs.IntentionActionAllow,
				},
			}

			// Create
			var reply string
			require.Nil(t, msgpackrpc.CallWithCodec(codec, "Intention.Apply", &ixn, &reply))
		}
	}

	// Match
	req := &structs.IntentionQueryRequest{
		Datacenter: "dc1",
		Match: &structs.IntentionQueryMatch{
			Type: structs.IntentionMatchDestination,
			Entries: []structs.IntentionMatchEntry{
				{
					Namespace: "foo",
					Name:      "bar",
				},
			},
		},
	}
	var resp structs.IndexedIntentionMatches
	require.Nil(t, msgpackrpc.CallWithCodec(codec, "Intention.Match", req, &resp))
	require.Len(t, resp.Matches, 1)

	expected := [][]string{
		{"bar", "*", "foo", "bar"},
		{"foo", "*", "foo", "bar"},
		{"foo", "*", "foo", "*"},
		{"foo", "*", "*", "*"},
	}
	var actual [][]string
	for _, ixn := range resp.Matches[0] {
		actual = append(actual, []string{
			ixn.SourceNS,
			ixn.SourceName,
			ixn.DestinationNS,
			ixn.DestinationName,
		})
	}
	require.Equal(t, expected, actual)
}

// A suite of ACL tests for non-legacy Intention.Apply with structs.IntentionOpUpsert and structs.IntentionOpDelete.
func TestIntentionApply_Enterprise_ACL(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	// START SETUP

	_, srv, codec := testACLServerWithConfig(t, nil, false)
	waitForLeaderEstablishment(t, srv)

	// east, west
	insertTestPartitions(t, srv)
	insertTestNamespaces(t, srv, "")
	insertTestNamespaces(t, srv, "east")
	insertTestNamespaces(t, srv, "west")

	type key struct {
		ap, ns       string
		allAP, allNS bool
		ixn          string
	}
	makeToken := func(t *testing.T, k key) string {
		t.Helper()
		s := fmt.Sprintf(`service_prefix "" { policy = "deny" intentions = "%s" }`, k.ixn)
		if k.allNS {
			s = fmt.Sprintf(`namespace_prefix "" { %s }`, s)
		} else if k.ns != "" {
			s = fmt.Sprintf(`namespace "%s" { %s }`, k.ns, s)
		}
		if k.allAP {
			s = fmt.Sprintf(`partition_prefix "" { %s }`, s)
		} else if k.ap != "" {
			s = fmt.Sprintf(`partition "%s" { %s }`, k.ap, s)
		}
		token, err := upsertTestTokenWithPolicyRules(codec, TestDefaultInitialManagementToken, "dc1", s)
		require.NoError(t, err)
		return token.SecretID
	}
	// use getters for lazy loading of tokens
	tokens := map[key]string{}
	getToken := func(t *testing.T, k key) string {
		t.Helper()
		if k.ixn == "" {
			t.Fatal("ixn must not be empty")
		}
		if t, ok := tokens[k]; ok {
			return t
		}
		return makeToken(t, k)
	}
	canAuthzWrite := func(token key, srcAP, srcNS, dstAP, dstNS string) bool {
		if dstAP == "" {
			dstAP = "default"
		}
		if dstNS == "" {
			dstNS = "default"
		}
		if token.ap == "" && !token.allAP {
			token.ap = "default"
		}
		if token.ns == "" && !token.allNS {
			token.ns = "default"
		}
		// token AP does not match and is not partition_prefix ""
		if token.ap != dstAP && !token.allAP {
			return false
		}
		// token NS does not match and is not namespace_prefix ""
		if token.ns != dstNS && !token.allNS {
			return false
		}
		if token.ixn == "read" || token.ixn == "deny" {
			return false
		}
		return true
	}

	// END SETUP

	type testcase struct {
		token        string
		srcAP, srcNS string
		dstAP, dstNS string
		allow        bool
	}
	run := func(t *testing.T, tc testcase) {
		t.Helper()
		ixn := structs.IntentionRequest{
			Datacenter: "dc1",
			Op:         structs.IntentionOpUpsert,
			Intention: &structs.Intention{
				SourcePartition:      tc.srcAP,
				SourceNS:             tc.srcNS,
				SourceName:           "*",
				DestinationPartition: tc.dstAP,
				DestinationNS:        tc.dstNS,
				DestinationName:      "*",
				Action:               structs.IntentionActionAllow,
				SourceType:           structs.IntentionSourceConsul,
			},
			WriteRequest: structs.WriteRequest{Token: tc.token},
		}
		var reply string
		err := msgpackrpc.CallWithCodec(codec, "Intention.Apply", &ixn, &reply)
		if tc.allow {
			require.NoError(t, err, "fail on upsert")
			require.Empty(t, reply, "fail on upsert") // should return "" on success
		} else {
			require.Error(t, err, "fail on upsert")
			require.True(t, acl.IsErrPermissionDenied(err), "fail on upsert")
		}
		// try deleting -- ACL check happens before existence check
		ixn.Op = structs.IntentionOpDelete
		err = msgpackrpc.CallWithCodec(codec, "Intention.Apply", &ixn, &reply)
		if tc.allow {
			require.NoError(t, err, "fail on delete")
			require.Empty(t, reply, "fail on delete") // should return "" on success
		} else {
			require.Error(t, err, "fail on delete")
			require.True(t, acl.IsErrPermissionDenied(err), "fail on delete")
		}
	}
	t.Run("permutations of tokens, src, and dst", func(t *testing.T) {
		aps := []string{"default", "east"}
		nss := []string{"default", "foo"}
		var counter int
		for _, ixn := range []string{"read", "write"} {
			for _, tokenAP := range aps {
				for _, tokenNS := range nss {
					for _, srcAP := range aps {
						for _, srcNS := range nss {
							for _, dstAP := range aps {
								for _, dstNS := range nss {
									counter++
									tokenKey := key{
										ap:  tokenAP,
										ns:  tokenNS,
										ixn: ixn,
									}
									allow := canAuthzWrite(tokenKey, srcAP, srcNS, dstAP, dstNS)
									name := fmt.Sprintf("%d:%s-token(ap=%s,ns=%s),src(ap=%s,ns=%s),dst(ap=%s,ns=%s) allow=%v",
										counter, ixn, tokenAP, tokenNS, srcAP, srcNS, dstAP, dstNS, allow)
									t.Run(name, func(t *testing.T) {
										tc := testcase{
											token: getToken(t, tokenKey),
											srcAP: srcAP,
											srcNS: srcNS,
											dstAP: dstAP,
											dstNS: dstNS,
											allow: allow,
										}
										run(t, tc)
									})
								}
							}
						}
					}
				}
			}
		}
	})
	t.Run("partition_prefix", func(t *testing.T) {
		aps := []string{"default", "east"}
		nss := []string{"default", "foo"}
		var counter int
		for _, ixn := range []string{"write", "deny"} {
			for _, tokenNS := range nss {
				for _, srcAP := range aps {
					for _, srcNS := range nss {
						for _, dstAP := range aps {
							for _, dstNS := range nss {
								counter++
								tokenKey := key{
									allAP: true,
									ns:    tokenNS,
									ixn:   ixn,
								}
								allow := canAuthzWrite(tokenKey, srcAP, srcNS, dstAP, dstNS)
								name := fmt.Sprintf(`%d:%s-token(ap_prefix="",ns=%s),src(ap=%s,ns=%s),dst(ap=%s,ns=%s) allow=%v`,
									counter, ixn, tokenNS, srcAP, srcNS, dstAP, dstNS, allow)
								t.Run(name, func(t *testing.T) {
									tc := testcase{
										token: getToken(t, tokenKey),
										srcAP: srcAP,
										srcNS: srcNS,
										dstAP: dstAP,
										dstNS: dstNS,
										allow: allow,
									}
									run(t, tc)
								})
							}
						}
					}
				}
			}
		}
	})
	t.Run("namespace_prefix", func(t *testing.T) {
		aps := []string{"default", "east"}
		nss := []string{"default", "foo"}
		var counter int
		for _, ixn := range []string{"write", "deny"} {
			for _, tokenAP := range aps {
				for _, srcAP := range aps {
					for _, srcNS := range nss {
						for _, dstAP := range aps {
							for _, dstNS := range nss {
								counter++
								tokenKey := key{
									allNS: true,
									ap:    tokenAP,
									ixn:   ixn,
								}
								allow := canAuthzWrite(tokenKey, srcAP, srcNS, dstAP, dstNS)
								name := fmt.Sprintf(`%d:%s-token(ap=%s,ns_prefix=""),src(ap=%s,ns=%s),dst(ap=%s,ns=%s) allow=%v`,
									counter, ixn, tokenAP, srcAP, srcNS, dstAP, dstNS, allow)
								t.Run(name, func(t *testing.T) {
									tc := testcase{
										token: getToken(t, tokenKey),
										srcAP: srcAP,
										srcNS: srcNS,
										dstAP: dstAP,
										dstNS: dstNS,
										allow: allow,
									}
									run(t, tc)
								})
							}
						}
					}
				}
			}
		}
	})
	t.Run("namespace_prefix with wildcard namespaces", func(t *testing.T) {
		var counter int
		for _, ixn := range []string{"read", "write", "deny"} {
			for _, dstNS := range []string{"default", "foo", "*"} {
				counter++
				tokenKey := key{
					allNS: true,
					ixn:   ixn,
				}
				allow := canAuthzWrite(tokenKey, "default", "default", "default", dstNS)
				name := fmt.Sprintf(`%d:%s-token(ap=default,ns_prefix=""),src(ap=default,ns=default),dst(ap=default,ns=%s) allow=%v`,
					counter, ixn, dstNS, allow)
				t.Run(name, func(t *testing.T) {
					tc := testcase{
						token: getToken(t, tokenKey),
						srcAP: "default",
						srcNS: "default",
						dstAP: "default",
						dstNS: dstNS,
						allow: allow,
					}
					run(t, tc)
				})
			}
		}
	})
	t.Run("namespace_prefix with limited write scope", func(t *testing.T) {
		// This token has intention:write privilege for namespace_prefix "" BUT only read privilege for
		// namespace "foo". It should not have the ability to write to foo or a wildcard namespace.
		writeRestrictedToken, err := upsertTestTokenWithPolicyRules(codec, TestDefaultInitialManagementToken, "dc1", `namespace_prefix "" { service_prefix "" { policy = "deny" intentions = "write" } } namespace "foo" { service_prefix "" { policy = "read"} }`)
		require.NoError(t, err)
		t.Run("can write to namespace bar", func(t *testing.T) {
			tc := testcase{
				token: writeRestrictedToken.SecretID,
				srcAP: "default",
				srcNS: "default",
				dstAP: "default",
				dstNS: "bar",
				allow: true,
			}
			run(t, tc)
		})
		t.Run("cannot write to namespace foo", func(t *testing.T) {
			tc := testcase{
				token: writeRestrictedToken.SecretID,
				srcAP: "default",
				srcNS: "default",
				dstAP: "default",
				dstNS: "foo",
				allow: false,
			}
			run(t, tc)
		})
		t.Run("cannot write to wildcard destination", func(t *testing.T) {
			tc := testcase{
				token: writeRestrictedToken.SecretID,
				srcAP: "default",
				srcNS: "default",
				dstAP: "default",
				dstNS: "*",
				allow: false,
			}
			run(t, tc)
		})
	})
	t.Run("partition_prefix with limited write scope", func(t *testing.T) {
		// This token has intention:write privilege for partition_prefix "" BUT only read privilege for
		// partition "west". It should not have the ability to write to west partition.
		writeRestrictedToken, err := upsertTestTokenWithPolicyRules(codec, TestDefaultInitialManagementToken, "dc1", `partition_prefix "" { service_prefix "" { policy = "deny" intentions = "write" } } partition "west" { service_prefix "" { policy = "read"} }`)
		require.NoError(t, err)
		t.Run("can write to east", func(t *testing.T) {
			tc := testcase{
				token: writeRestrictedToken.SecretID,
				srcAP: "default",
				srcNS: "default",
				dstAP: "east",
				dstNS: "default",
				allow: true,
			}
			run(t, tc)
		})
		t.Run("cannot write to west", func(t *testing.T) {
			tc := testcase{
				token: writeRestrictedToken.SecretID,
				srcAP: "default",
				srcNS: "default",
				dstAP: "west",
				dstNS: "default",
				allow: false,
			}
			run(t, tc)
		})

	})
	t.Run("partition_prefix deny and namespace allow", func(t *testing.T) {
		// This token has no intentions privilege for partition_prefix "" BUT namespace foo has intention:write.
		writeRestrictedToken, err := upsertTestTokenWithPolicyRules(codec, TestDefaultInitialManagementToken, "dc1", `partition_prefix "" { service_prefix "" { policy = "deny" } namespace "foo" { service_prefix "" { policy = "deny" intentions = "write" } } }`)
		require.NoError(t, err)
		t.Run("can write to foo", func(t *testing.T) {
			tc := testcase{
				token: writeRestrictedToken.SecretID,
				srcAP: "default",
				srcNS: "default",
				dstAP: "default",
				dstNS: "foo",
				allow: true,
			}
			run(t, tc)
		})
		t.Run("can write to namespace foo in west partition", func(t *testing.T) {
			tc := testcase{
				token: writeRestrictedToken.SecretID,
				srcAP: "default",
				srcNS: "default",
				dstAP: "west",
				dstNS: "foo",
				allow: true,
			}
			run(t, tc)
		})
		t.Run("cannot write to default", func(t *testing.T) {
			tc := testcase{
				token: writeRestrictedToken.SecretID,
				srcAP: "default",
				srcNS: "default",
				dstAP: "default",
				dstNS: "default",
				allow: false,
			}
			run(t, tc)
		})
		t.Run("cannot write to wildcard", func(t *testing.T) {
			tc := testcase{
				token: writeRestrictedToken.SecretID,
				srcAP: "default",
				srcNS: "default",
				dstAP: "default",
				dstNS: "*",
				allow: false,
			}
			run(t, tc)
		})
	})
	t.Run("partition_prefix allow and namespace deny", func(t *testing.T) {
		// This token has intentions:write privilege for partition_prefix "" BUT namespace foo is denied.
		writeRestrictedToken, err := upsertTestTokenWithPolicyRules(codec, TestDefaultInitialManagementToken, "dc1", `partition_prefix "" { service_prefix "" { policy = "deny" intentions = "write"} namespace "foo" { service_prefix "" { policy = "deny" } } }`)
		require.NoError(t, err)
		t.Run("cannot write to foo", func(t *testing.T) {
			tc := testcase{
				token: writeRestrictedToken.SecretID,
				srcAP: "default",
				srcNS: "default",
				dstAP: "default",
				dstNS: "foo",
				allow: false,
			}
			run(t, tc)
		})
		t.Run("cannot write to namespace foo in west partition", func(t *testing.T) {
			tc := testcase{
				token: writeRestrictedToken.SecretID,
				srcAP: "default",
				srcNS: "default",
				dstAP: "west",
				dstNS: "foo",
				allow: false,
			}
			run(t, tc)
		})
		t.Run("can write to default", func(t *testing.T) {
			tc := testcase{
				token: writeRestrictedToken.SecretID,
				srcAP: "default",
				srcNS: "default",
				dstAP: "default",
				dstNS: "default",
				allow: true,
			}
			run(t, tc)
		})
		t.Run("cannot write to wildcard", func(t *testing.T) {
			tc := testcase{
				token: writeRestrictedToken.SecretID,
				srcAP: "default",
				srcNS: "default",
				dstAP: "default",
				dstNS: "*",
				allow: false,
			}
			run(t, tc)
		})
	})
}

func TestIntentionGet_Enterprise_ACL(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}
	t.Parallel()

	// START SETUP

	_, srv := testServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
		c.ACLsEnabled = true
		c.ACLInitialManagementToken = "root"
		c.ACLResolverSettings.ACLDefaultPolicy = "deny"
	})
	codec := rpcClient(t, srv)

	waitForLeaderEstablishment(t, srv)
	// insert ap "east" and "west"
	insertTestPartitions(t, srv)
	// insert ns "foo" and "bar"
	insertTestNamespaces(t, srv, "")
	insertTestNamespaces(t, srv, "east")
	insertTestNamespaces(t, srv, "west")

	// Setup a basic record to create
	{
		ixn := structs.IntentionRequest{
			Datacenter: "dc1",
			Op:         structs.IntentionOpUpsert,
			Intention:  structs.TestIntention(t),
		}
		ixn.Intention.SourcePartition = "east"
		ixn.Intention.SourceNS = "foo"
		ixn.Intention.DestinationPartition = "west"
		ixn.Intention.DestinationNS = "bar"
		ixn.Intention.DestinationName = "foobar"
		ixn.WriteRequest.Token = "root"

		// Create
		var reply string
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Intention.Apply", &ixn, &reply))
		require.Empty(t, reply) // upsert returns ""
	}

	// END SETUP

	t.Run("Read by Exact without token should be error", func(t *testing.T) {
		req := &structs.IntentionQueryRequest{
			Datacenter: "dc1",
			Exact: &structs.IntentionQueryExact{
				SourcePartition:      "east",
				SourceNS:             "foo",
				SourceName:           "api",
				DestinationPartition: "west",
				DestinationNS:        "bar",
				DestinationName:      "foobar",
			},
		}

		var resp structs.IndexedIntentions
		err := msgpackrpc.CallWithCodec(codec, "Intention.Get", req, &resp)
		require.True(t, acl.IsErrPermissionDenied(err))
		require.Len(t, resp.Intentions, 0)
	})

	t.Run("Read by Exact with token should work", func(t *testing.T) {
		westBarToken, err := upsertTestTokenWithPolicyRules(codec, "root", "dc1", `partition "west" { namespace "bar" { service "foobar" { policy = "write" } } }`)
		require.NoError(t, err)
		req := &structs.IntentionQueryRequest{
			Datacenter: "dc1",
			Exact: &structs.IntentionQueryExact{
				SourcePartition:      "east",
				SourceNS:             "foo",
				SourceName:           "api",
				DestinationPartition: "west",
				DestinationNS:        "bar",
				DestinationName:      "foobar",
			},
			QueryOptions: structs.QueryOptions{Token: westBarToken.SecretID},
		}

		var resp structs.IndexedIntentions
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Intention.Get", req, &resp))
		require.Len(t, resp.Intentions, 1)
	})

	t.Run("Read by Exact with partition_prefix token should work", func(t *testing.T) {
		apPrefixBarToken, err := upsertTestTokenWithPolicyRules(codec, "root", "dc1", `partition_prefix "" { namespace "bar" { service "foobar" { policy = "write" } } }`)
		require.NoError(t, err)
		req := &structs.IntentionQueryRequest{
			Datacenter: "dc1",
			Exact: &structs.IntentionQueryExact{
				SourcePartition:      "east",
				SourceNS:             "foo",
				SourceName:           "api",
				DestinationPartition: "west",
				DestinationNS:        "bar",
				DestinationName:      "foobar",
			},
			QueryOptions: structs.QueryOptions{Token: apPrefixBarToken.SecretID},
		}

		var resp structs.IndexedIntentions
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Intention.Get", req, &resp))
		require.Len(t, resp.Intentions, 1)
	})

	t.Run("namespace_prefix token should work", func(t *testing.T) {
		westNSPrefixToken, err := upsertTestTokenWithPolicyRules(codec, "root", "dc1", `partition "west" { namespace_prefix "" { service "foobar" { policy = "write" } } }`)
		require.NoError(t, err)
		req := &structs.IntentionQueryRequest{
			Datacenter: "dc1",
			Exact: &structs.IntentionQueryExact{
				SourcePartition:      "east",
				SourceNS:             "foo",
				SourceName:           "api",
				DestinationPartition: "west",
				DestinationNS:        "bar",
				DestinationName:      "foobar",
			},
			QueryOptions: structs.QueryOptions{Token: westNSPrefixToken.SecretID},
		}

		var resp structs.IndexedIntentions
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Intention.Get", req, &resp))
		require.Len(t, resp.Intentions, 1)
	})

	t.Run("specific deny token should be error", func(t *testing.T) {
		token, err := upsertTestTokenWithPolicyRules(codec, "root", "dc1", `
		partition "west" {
			service_prefix "" { policy = "write" }
			namespace "bar" {
				service_prefix "" { policy = "deny" }
			}
		}`)
		require.NoError(t, err)
		req := &structs.IntentionQueryRequest{
			Datacenter: "dc1",
			Exact: &structs.IntentionQueryExact{
				SourcePartition:      "east",
				SourceNS:             "foo",
				SourceName:           "api",
				DestinationPartition: "west",
				DestinationNS:        "bar",
				DestinationName:      "foobar",
			},
			QueryOptions: structs.QueryOptions{Token: token.SecretID},
		}

		var resp structs.IndexedIntentions
		err = msgpackrpc.CallWithCodec(codec, "Intention.Get", req, &resp)
		require.True(t, acl.IsErrPermissionDenied(err))
		require.Len(t, resp.Intentions, 0)
	})

	t.Run("write policy on source should work", func(t *testing.T) {
		token, err := upsertTestTokenWithPolicyRules(codec, "root", "dc1", `
		partition "east" {
			namespace_prefix "" {
				service_prefix "" { policy = "write" }
			}
		}`)
		require.NoError(t, err)
		req := &structs.IntentionQueryRequest{
			Datacenter: "dc1",
			Exact: &structs.IntentionQueryExact{
				SourcePartition:      "east",
				SourceNS:             "foo",
				SourceName:           "api",
				DestinationPartition: "west",
				DestinationNS:        "bar",
				DestinationName:      "foobar",
			},
			QueryOptions: structs.QueryOptions{Token: token.SecretID},
		}

		var resp structs.IndexedIntentions
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Intention.Get", req, &resp))
		require.Len(t, resp.Intentions, 1)
	})

	t.Run("east partition denied but west partition write should work", func(t *testing.T) {
		// since we can still read the destination, this token should work
		token, err := upsertTestTokenWithPolicyRules(codec, "root", "dc1", `
		partition "east" {
			namespace_prefix "" {
				service_prefix "" { policy = "deny" }
			}
		}
		partition "west" {
			namespace_prefix "" {
				service_prefix "" { policy = "write" }
			}
		}`)
		require.NoError(t, err)
		req := &structs.IntentionQueryRequest{
			Datacenter: "dc1",
			Exact: &structs.IntentionQueryExact{
				SourcePartition:      "east",
				SourceNS:             "foo",
				SourceName:           "api",
				DestinationPartition: "west",
				DestinationNS:        "bar",
				DestinationName:      "foobar",
			},
			QueryOptions: structs.QueryOptions{Token: token.SecretID},
		}

		var resp structs.IndexedIntentions
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Intention.Get", req, &resp))
		require.Len(t, resp.Intentions, 1)
	})
}

func TestIntentionMatch_Enterprise_ACL(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}
	t.Parallel()

	// START SETUP

	_, srv := testServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
		c.ACLsEnabled = true
		c.ACLInitialManagementToken = "root"
		c.ACLResolverSettings.ACLDefaultPolicy = "deny"
	})
	codec := rpcClient(t, srv)
	waitForLeaderEstablishment(t, srv)

	// insert ap "east" and "west"
	insertTestPartitions(t, srv)
	// insert ns "foo" and "bar"
	insertTestNamespaces(t, srv, "")
	insertTestNamespaces(t, srv, "east")
	insertTestNamespaces(t, srv, "west")

	// Setup a basic record to create

	{
		for _, v := range [][]string{
			{"west", "foo", "*"},
			{"west", "foo", "bar"},
			{"west", "foo", "baz"},
			{"west", "bar", "bar"},
			{"west", "bar", "*"},
			{"west", "*", "*"},
			{"east", "*", "*"},
			{"east", "foo", "bar"},
		} {
			ixn := structs.IntentionRequest{
				Datacenter: "dc1",
				Op:         structs.IntentionOpUpsert,
				Intention:  structs.TestIntention(t),
			}
			ixn.Intention.DestinationPartition = v[0]
			ixn.Intention.DestinationNS = v[1]
			ixn.Intention.DestinationName = v[2]
			ixn.WriteRequest.Token = "root"

			// Create
			var reply string
			require.NoError(t, msgpackrpc.CallWithCodec(codec, "Intention.Apply", &ixn, &reply))
			require.Empty(t, reply) // upsert returns ""
		}
	}
	makeToken := func(t *testing.T, rules string) string {
		t.Helper()
		token, err := upsertTestTokenWithPolicyRules(codec, "root", "dc1", rules)
		require.NoError(t, err)
		return token.SecretID
	}

	// END SETUP
	type testcase struct {
		name     string
		token    string
		deny     bool
		expected [][]string // requested match entry is hardcoded "west/foo/bar" so this is redundant right now
	}

	run := func(t *testing.T, tc testcase) {
		t.Helper()

		// Intention.Match checks for intentions:read on the entry
		req := &structs.IntentionQueryRequest{
			Datacenter: "dc1",
			Match: &structs.IntentionQueryMatch{
				Type: structs.IntentionMatchDestination,
				Entries: []structs.IntentionMatchEntry{
					{
						Partition: "west",
						Namespace: "foo",
						Name:      "bar",
					},
				},
			},
			QueryOptions: structs.QueryOptions{Token: tc.token},
		}
		var resp structs.IndexedIntentionMatches
		err := msgpackrpc.CallWithCodec(codec, "Intention.Match", req, &resp)
		if tc.deny {
			require.True(t, acl.IsErrPermissionDenied(err))
			require.Len(t, resp.Matches, 0)
		} else {
			require.NotEmpty(t, resp.Matches)
			var actual [][]string
			for _, ixn := range resp.Matches[0] {
				actual = append(actual, []string{ixn.DestinationPartition, ixn.DestinationNS, ixn.DestinationName})
			}
			require.ElementsMatch(t, tc.expected, actual)
		}
	}
	tcs := []testcase{
		{
			name: "no token",
			deny: true,
		},
		{
			name: "token matching source partition and namespace is denied",
			// source is in default/default/api but we only authz
			// with destination so this token should not work
			token: makeToken(t, `
				service_prefix "" {
					policy = "deny"
					intentions = "read"
				}`),
			deny: true,
		},
		{
			name: "token with right partition and namespace",
			token: makeToken(t, `
				partition "west" {
					namespace "foo" {
						service_prefix "" {
							policy = "deny"
							intentions = "read"
						}
					}
				}`),
			expected: [][]string{
				{"west", "foo", "*"},
				{"west", "foo", "bar"},
				// {"west", "foo", "baz"},
				// {"west", "bar", "bar"},
				// {"west", "bar", "*"},
				{"west", "*", "*"},
				// {"east", "*", "*"},
				// {"east", "foo", "bar"},
			},
		},
		{
			name: "token with right partition but wrong namespace",
			token: makeToken(t, `
				partition "west" {
					namespace "bar" {
						service_prefix "" {
							policy = "deny"
							intentions = "read"
						}
					}
				}`),
			deny: true,
		},
		{
			name: "token with wrong partition but right namespace",
			token: makeToken(t, `
				partition "east" {
					namespace "bar" {
						service_prefix "" {
							policy = "deny"
							intentions = "read"
						}
					}
				}`),
			deny: true,
		},
		{
			name: "token with matching partition_prefix and right namespace",
			token: makeToken(t, `
				partition_prefix "" {
					namespace "foo" {
						service_prefix "" {
							policy = "deny"
							intentions = "read"
						}
					}
				}`),
			expected: [][]string{
				{"west", "foo", "*"},
				{"west", "foo", "bar"},
				// {"west", "foo", "baz"},
				// {"west", "bar", "bar"},
				// {"west", "bar", "*"},
				{"west", "*", "*"},
				// {"east", "*", "*"},
				// {"east", "foo", "bar"},
			},
		},
		{
			name: "token with matching partition_prefix and namespace_prefix",
			token: makeToken(t, `
				partition_prefix "" {
					namespace_prefix "" {
						service_prefix "" {
							policy = "deny"
							intentions = "read"
						}
					}
				}`),
			expected: [][]string{
				{"west", "foo", "*"},
				{"west", "foo", "bar"},
				// {"west", "foo", "baz"},
				// {"west", "bar", "bar"},
				// {"west", "bar", "*"},
				{"west", "*", "*"},
				// {"east", "*", "*"},
				// {"east", "foo", "bar"},
			},
		},
		{
			name: "token with wrong partition_prefix but matching namespace_prefix",
			token: makeToken(t, `
				partition_prefix "east" {
					namespace_prefix "" {
						service_prefix "" {
							policy = "deny"
							intentions = "read"
						}
					}
				}`),
			deny: true,
		},
		{
			name: "test namespace override",
			token: makeToken(t, `
				partition_prefix "" {
					intentions = "deny"
					namespace "foo" {
						service_prefix "" {
							policy = "deny"
							intentions = "read"
						}
					}
				}`),
			expected: [][]string{
				{"west", "foo", "*"},
				{"west", "foo", "bar"},
				// {"west", "foo", "baz"},
				// {"west", "bar", "bar"},
				// {"west", "bar", "*"},
				{"west", "*", "*"},
				// {"east", "*", "*"},
				// {"east", "foo", "bar"},
			},
		},
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			run(t, tc)
		})
	}
}

func TestIntentionMatch_Enterprise_SamenessGroups(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}
	t.Parallel()

	// START SETUP

	_, srv := testServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
	})
	codec := rpcClient(t, srv)
	waitForLeaderEstablishment(t, srv)

	configEntries := []structs.ConfigEntry{
		&structs.SamenessGroupConfigEntry{
			Name:         "group-1",
			IncludeLocal: true,
			Members: []structs.SamenessGroupMember{
				{Peer: "cluster-01"},
			},
		},
		&structs.ServiceIntentionsConfigEntry{
			Kind: structs.ServiceIntentions,
			Name: "foo",
			Sources: []*structs.SourceIntention{
				{
					Name:          "bar",
					SamenessGroup: "group-1",
					Action:        structs.IntentionActionAllow,
				},
			},
		},
	}

	for _, c := range configEntries {
		req := &structs.ConfigEntryRequest{
			Op:         structs.ConfigEntryUpsert,
			Datacenter: "dc1",
			Entry:      c,
		}

		var resp bool
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "ConfigEntry.Apply", &req, &resp))
		require.True(t, resp)
	}

	t.Run("with sameness groups set to true", func(t *testing.T) {
		// Intention.Match checks for intentions:read on the entry
		req := &structs.IntentionQueryRequest{
			Datacenter: "dc1",
			Match: &structs.IntentionQueryMatch{
				Type: structs.IntentionMatchDestination,
				Entries: []structs.IntentionMatchEntry{
					{
						Name: "foo",
					},
				},
				WithSamenessGroups: true,
			},
		}
		var resp structs.IndexedIntentionMatches
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Intention.Match", req, &resp))
		require.Len(t, resp.Matches, 1)
		ixns := resp.Matches[0]
		require.Len(t, ixns, 1)
		ixn := ixns[0]

		fmt.Printf("%#v\n", ixn)
		require.Equal(t, "bar", ixn.SourceName)
		require.Equal(t, "group-1", ixn.SourceSamenessGroup)
		require.Equal(t, "", ixn.SourcePeer)
	})

	t.Run("with sameness groups set to false", func(t *testing.T) {
		// Intention.Match checks for intentions:read on the entry
		req := &structs.IntentionQueryRequest{
			Datacenter: "dc1",
			Match: &structs.IntentionQueryMatch{
				Type: structs.IntentionMatchDestination,
				Entries: []structs.IntentionMatchEntry{
					{
						Name: "foo",
					},
				},
				WithSamenessGroups: false,
			},
		}
		var resp structs.IndexedIntentionMatches
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Intention.Match", req, &resp))
		require.Len(t, resp.Matches, 1)
		ixns := resp.Matches[0]
		require.Len(t, ixns, 2)

		localIxn := ixns[0]
		require.Equal(t, "bar", localIxn.SourceName)
		require.Equal(t, "", localIxn.SourceSamenessGroup)
		require.Equal(t, "", localIxn.SourcePeer)

		cluster01Ixn := ixns[1]
		require.Equal(t, "bar", cluster01Ixn.SourceName)
		require.Equal(t, "", cluster01Ixn.SourceSamenessGroup)
		require.Equal(t, "cluster-01", cluster01Ixn.SourcePeer)
	})
}

// Legacy intentions: Test intention create and update with partitions
func TestIntentionApply_Partitions(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	dir1, s1 := testServer(t)
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	waitForLeaderEstablishment(t, s1)

	s1.fsm.State().PartitionWrite(1, &pbpartition.Partition{Name: "foo"})
	s1.fsm.State().PartitionWrite(1, &pbpartition.Partition{Name: "bar"})
	// Setup a basic record to create
	ixn := structs.IntentionRequest{
		Datacenter: "dc1",
		Op:         structs.IntentionOpCreate,
		Intention: &structs.Intention{
			SourcePartition:      "foo",
			SourceNS:             structs.IntentionDefaultNamespace,
			SourceName:           "test",
			DestinationPartition: "bar",
			DestinationNS:        structs.IntentionDefaultNamespace,
			DestinationName:      "test",
			Action:               structs.IntentionActionAllow,
			SourceType:           structs.IntentionSourceConsul,
			Meta:                 map[string]string{},
		},
	}
	var reply string

	// Record now to check created at time
	now := time.Now()

	// Create
	require.NoError(t, msgpackrpc.CallWithCodec(codec, "Intention.Apply", &ixn, &reply))
	require.NotEmpty(t, reply)

	// Read
	ixn.Intention.ID = reply
	{
		req := &structs.IntentionQueryRequest{
			Datacenter:  "dc1",
			IntentionID: ixn.Intention.ID,
		}
		var resp structs.IndexedIntentions
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Intention.Get", req, &resp))
		require.Len(t, resp.Intentions, 1)
		actual := resp.Intentions[0]
		require.Equal(t, resp.Index, actual.ModifyIndex)
		require.WithinDuration(t, now, actual.CreatedAt, 5*time.Second)
		require.WithinDuration(t, now, actual.UpdatedAt, 5*time.Second)

		actual.CreateIndex, actual.ModifyIndex = 0, 0
		actual.CreatedAt = ixn.Intention.CreatedAt
		actual.UpdatedAt = ixn.Intention.UpdatedAt
		actual.Hash = ixn.Intention.Hash
		//nolint:staticcheck
		ixn.Intention.UpdatePrecedence()
		require.Equal(t, ixn.Intention, actual)
	}

	// Rename should fail
	t.Run("renaming the destination partition should fail", func(t *testing.T) {
		// Setup a basic record to create
		ixn2 := structs.IntentionRequest{
			Datacenter: "dc1",
			Op:         structs.IntentionOpUpdate,
			Intention: &structs.Intention{
				ID: ixn.Intention.ID,
				// omitting Source and Destination partitions imply "default"
				SourceNS:        structs.IntentionDefaultNamespace,
				SourceName:      "test",
				DestinationNS:   structs.IntentionDefaultNamespace,
				DestinationName: "test",
				Action:          structs.IntentionActionAllow,
				SourceType:      structs.IntentionSourceConsul,
				Meta:            map[string]string{},
			},
		}

		var reply string
		err := msgpackrpc.CallWithCodec(codec, "Intention.Apply", &ixn2, &reply)
		testutil.RequireErrorContains(t, err, "Cannot modify Destination partition/namespace/name for an intention once it exists.")
	})
}
