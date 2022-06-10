//go:build consulent
// +build consulent

package xds

import (
	"fmt"
	"path/filepath"
	"sort"
	"testing"

	envoy_rbac_v3 "github.com/envoyproxy/go-control-plane/envoy/config/rbac/v3"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/pbpartition"
)

func TestEnterprise_MakeRBACNetworkAndHTTPFilters(t *testing.T) {
	type ixnOpts struct {
		srcAP, srcNS, src string
		action            structs.IntentionAction
	}
	testIntention := func(t *testing.T, opts ixnOpts) *structs.Intention {
		t.Helper()
		ixn := structs.TestIntention(t)
		ixn.SourcePartition = opts.srcAP
		ixn.SourceNS = opts.srcNS
		ixn.SourceName = opts.src
		ixn.Action = opts.action

		// Destination is hardcoded, since RBAC rules are generated for a single destination
		ixn.DestinationPartition = "default"
		ixn.DestinationNS = "default"
		ixn.DestinationName = "api"

		//nolint:staticcheck
		ixn.UpdatePrecedence()
		return ixn
	}
	testSourceIntention := func(opts ixnOpts) *structs.Intention {
		return testIntention(t, opts)
	}
	testSourcePermIntention := func(opts ixnOpts, perms ...*structs.IntentionPermission) *structs.Intention {
		ixn := testIntention(t, opts)
		ixn.Permissions = perms
		return ixn
	}
	sorted := func(ixns ...*structs.Intention) structs.Intentions {
		sort.SliceStable(ixns, func(i, j int) bool {
			return ixns[j].Precedence < ixns[i].Precedence
		})
		return structs.Intentions(ixns)
	}

	tests := map[string]struct {
		intentionDefaultAllow bool
		intentions            structs.Intentions
	}{
		"default-deny-double-wildcard-allow": {
			intentionDefaultAllow: false,
			intentions: sorted(
				testSourceIntention(ixnOpts{
					srcNS: "*", src: "*",
					action: structs.IntentionActionAllow,
				}),
			),
		},
		"default-allow-double-wildcard-deny": {
			intentionDefaultAllow: true,
			intentions: sorted(
				testSourceIntention(ixnOpts{
					srcNS: "*", src: "*",
					action: structs.IntentionActionDeny,
				}),
			),
		},
		"default-deny-one-allow": {
			intentionDefaultAllow: false,
			intentions: sorted(
				testSourceIntention(ixnOpts{
					srcNS: "default", src: "web",
					action: structs.IntentionActionAllow,
				}),
			),
		},
		"default-allow-one-deny": {
			intentionDefaultAllow: true,
			intentions: sorted(
				testSourceIntention(ixnOpts{
					srcNS: "default", src: "web",
					action: structs.IntentionActionDeny,
				}),
			),
		},
		"default-deny-one-allow-namespaced": {
			intentionDefaultAllow: false,
			intentions: sorted(
				testSourceIntention(ixnOpts{
					srcNS: "foo", src: "web",
					action: structs.IntentionActionAllow,
				}),
			),
		},
		"default-allow-one-deny-namespaced": {
			intentionDefaultAllow: true,
			intentions: sorted(
				testSourceIntention(ixnOpts{
					srcNS: "foo", src: "web",
					action: structs.IntentionActionDeny,
				}),
			),
		},
		"default-deny-one-allow-partitioned": {
			intentionDefaultAllow: false,
			intentions: sorted(
				testSourceIntention(ixnOpts{
					srcAP: "west", srcNS: "foo", src: "web",
					action: structs.IntentionActionAllow,
				}),
			),
		},
		"default-allow-one-deny-partitioned": {
			intentionDefaultAllow: true,
			intentions: sorted(
				testSourceIntention(ixnOpts{
					srcAP: "west", srcNS: "foo", src: "web",
					action: structs.IntentionActionDeny,
				}),
			),
		},
		"default-deny-allow-three-partitioned": {
			intentionDefaultAllow: false,
			intentions: sorted(
				// Expect principals:
				// - west/foo/*
				// - east/*/*
				// - west/*/* AND NOT west/foo/*
				// First principal is NOT'ed since they share a source partition and namespace foo is already covered
				// by the higher-precedence intention above. The third principal covers everything else in "west".
				testSourceIntention(ixnOpts{
					srcAP: "west", srcNS: "*", src: "*",
					action: structs.IntentionActionAllow,
				}),
				testSourceIntention(ixnOpts{
					srcAP: "west", srcNS: "foo", src: "*",
					action: structs.IntentionActionAllow,
				}),
				testSourceIntention(ixnOpts{
					srcAP: "east", srcNS: "*", src: "*",
					action: structs.IntentionActionAllow,
				}),
			),
		},
		"default-allow-deny-three-partitioned": {
			intentionDefaultAllow: true,
			intentions: sorted(
				// Expect principals:
				// - west/foo/*
				// - east/*/*
				// - west/*/* AND NOT west/foo/*
				// First principal is NOT'ed since they share a source partition and namespace foo is already covered
				// by the higher-precedence intention above. The third principal covers everything else in "west".
				testSourceIntention(ixnOpts{
					srcAP: "west", srcNS: "*", src: "*",
					action: structs.IntentionActionDeny,
				}),
				testSourceIntention(ixnOpts{
					srcAP: "west", srcNS: "foo", src: "*",
					action: structs.IntentionActionDeny,
				}),
				testSourceIntention(ixnOpts{
					srcAP: "east", srcNS: "*", src: "*",
					action: structs.IntentionActionDeny,
				}),
			),
		},
		"default-deny-allow-deny-allow": {
			intentionDefaultAllow: false,
			intentions: sorted(
				testSourceIntention(ixnOpts{
					srcNS: "default", src: "web",
					action: structs.IntentionActionAllow,
				}),
				testSourceIntention(ixnOpts{
					srcNS: "default", src: "*",
					action: structs.IntentionActionDeny,
				}),
				testSourceIntention(ixnOpts{
					srcNS: "*", src: "*",
					action: structs.IntentionActionAllow,
				}),
			),
		},
		"default-deny-kitchen-sink": {
			intentionDefaultAllow: false,
			intentions: sorted(
				// (double exact) 2 sets of 3 that have inverted logic in both namespaces
				testSourceIntention(ixnOpts{
					srcNS: "one", src: "web",
					action: structs.IntentionActionAllow,
				}),
				testSourceIntention(ixnOpts{
					srcNS: "one", src: "unsafe",
					action: structs.IntentionActionDeny,
				}),
				testSourceIntention(ixnOpts{
					srcNS: "one", src: "cron",
					action: structs.IntentionActionAllow,
				}),
				testSourceIntention(ixnOpts{
					srcAP: "other", srcNS: "one", src: "cron",
					action: structs.IntentionActionDeny,
				}),
				testSourceIntention(ixnOpts{
					srcNS: "two", src: "web",
					action: structs.IntentionActionDeny,
				}),
				testSourceIntention(ixnOpts{
					srcNS: "two", src: "unsafe",
					action: structs.IntentionActionAllow,
				}),
				testSourceIntention(ixnOpts{
					srcNS: "two", src: "cron",
					action: structs.IntentionActionDeny,
				}),
				testSourceIntention(ixnOpts{
					srcAP: "other", srcNS: "two", src: "cron",
					action: structs.IntentionActionAllow,
				}),

				// (wild name)
				testSourceIntention(ixnOpts{
					srcNS: "wild-a", src: "foo",
					action: structs.IntentionActionAllow,
				}),
				testSourceIntention(ixnOpts{
					srcNS: "wild-a", src: "*",
					action: structs.IntentionActionDeny,
				}),
				testSourceIntention(ixnOpts{
					srcNS: "wild-b", src: "bar",
					action: structs.IntentionActionDeny,
				}),
				testSourceIntention(ixnOpts{
					srcNS: "wild-b", src: "*",
					action: structs.IntentionActionAllow,
				}),

				// and we invert the default-ness of the whole thing in the default partition
				testSourceIntention(ixnOpts{
					srcNS: "*", src: "*",
					action: structs.IntentionActionAllow,
				}),

				// wildcard deny in other partition should be flattened into default deny
				testSourceIntention(ixnOpts{
					srcAP: "other", srcNS: "*", src: "*",
					action: structs.IntentionActionDeny,
				}),
			),
		},
		"default-allow-kitchen-sink": {
			intentionDefaultAllow: true,
			intentions: sorted(
				// (double exact) 2 sets of 3 that have inverted logic in both namespaces
				testSourceIntention(ixnOpts{
					srcNS: "one", src: "web",
					action: structs.IntentionActionDeny,
				}),
				testSourceIntention(ixnOpts{
					srcNS: "one", src: "unsafe",
					action: structs.IntentionActionAllow,
				}),
				testSourceIntention(ixnOpts{
					srcNS: "one", src: "cron",
					action: structs.IntentionActionDeny,
				}),
				testSourceIntention(ixnOpts{
					srcAP: "other", srcNS: "one", src: "cron",
					action: structs.IntentionActionAllow,
				}),
				testSourceIntention(ixnOpts{
					srcNS: "two", src: "web",
					action: structs.IntentionActionAllow,
				}),
				testSourceIntention(ixnOpts{
					srcNS: "two", src: "unsafe",
					action: structs.IntentionActionDeny,
				}),
				testSourceIntention(ixnOpts{
					srcNS: "two", src: "cron",
					action: structs.IntentionActionAllow,
				}),
				testSourceIntention(ixnOpts{
					srcAP: "other", srcNS: "two", src: "cron",
					action: structs.IntentionActionDeny,
				}),

				// (wild name)
				testSourceIntention(ixnOpts{
					srcNS: "wild-a", src: "foo",
					action: structs.IntentionActionDeny,
				}),
				testSourceIntention(ixnOpts{
					srcNS: "wild-a", src: "*",
					action: structs.IntentionActionAllow,
				}),
				testSourceIntention(ixnOpts{
					srcNS: "wild-b", src: "bar",
					action: structs.IntentionActionAllow,
				}),
				testSourceIntention(ixnOpts{
					srcNS: "wild-b", src: "*",
					action: structs.IntentionActionDeny,
				}),

				// and we invert the default-ness of the whole thing in the default partition
				testSourceIntention(ixnOpts{
					srcNS: "*", src: "*",
					action: structs.IntentionActionDeny,
				}),

				// wildcard allow in other partition should be flattened into default allow
				testSourceIntention(ixnOpts{
					srcAP: "other", srcNS: "*", src: "*",
					action: structs.IntentionActionAllow,
				}),
			),
		},
		"default-deny-single-intention-with-kitchen-sink-perms": {
			intentionDefaultAllow: false,
			intentions: sorted(
				testSourcePermIntention(
					ixnOpts{
						srcNS: "one", src: "web",
					},
					&structs.IntentionPermission{
						Action: structs.IntentionActionDeny,
						HTTP: &structs.IntentionHTTPPermission{
							PathExact: "/v1/secret",
						},
					},
					&structs.IntentionPermission{
						Action: structs.IntentionActionAllow,
						HTTP: &structs.IntentionHTTPPermission{
							PathPrefix: "/v1",
						},
					},
					&structs.IntentionPermission{
						Action: structs.IntentionActionAllow,
						HTTP: &structs.IntentionHTTPPermission{
							PathRegex: "/v[123]",
							Methods:   []string{"GET", "HEAD", "OPTIONS"},
						},
					},
					&structs.IntentionPermission{
						Action: structs.IntentionActionAllow,
						HTTP: &structs.IntentionHTTPPermission{
							Header: []structs.IntentionHTTPHeaderPermission{
								{Name: "x-foo", Present: true},
								{Name: "x-bar", Exact: "xyz"},
								{Name: "x-dib", Prefix: "gaz"},
								{Name: "x-gir", Suffix: "zim"},
								{Name: "x-zim", Regex: "gi[rR]"},
								{Name: "z-foo", Present: true, Invert: true},
								{Name: "z-bar", Exact: "xyz", Invert: true},
								{Name: "z-dib", Prefix: "gaz", Invert: true},
								{Name: "z-gir", Suffix: "zim", Invert: true},
								{Name: "z-zim", Regex: "gi[rR]", Invert: true},
							},
						},
					},
				),
			),
		},
		"default-allow-single-intention-with-kitchen-sink-perms": {
			intentionDefaultAllow: true,
			intentions: sorted(
				testSourcePermIntention(
					ixnOpts{
						srcNS: "one", src: "web",
					},
					&structs.IntentionPermission{
						Action: structs.IntentionActionAllow,
						HTTP: &structs.IntentionHTTPPermission{
							PathExact: "/v1/secret",
						},
					},
					&structs.IntentionPermission{
						Action: structs.IntentionActionDeny,
						HTTP: &structs.IntentionHTTPPermission{
							PathPrefix: "/v1",
						},
					},
					&structs.IntentionPermission{
						Action: structs.IntentionActionDeny,
						HTTP: &structs.IntentionHTTPPermission{
							PathRegex: "/v[123]",
							Methods:   []string{"GET", "HEAD", "OPTIONS"},
						},
					},
					&structs.IntentionPermission{
						Action: structs.IntentionActionDeny,
						HTTP: &structs.IntentionHTTPPermission{
							Header: []structs.IntentionHTTPHeaderPermission{
								{Name: "x-foo", Present: true},
								{Name: "x-bar", Exact: "xyz"},
								{Name: "x-dib", Prefix: "gaz"},
								{Name: "x-gir", Suffix: "zim"},
								{Name: "x-zim", Regex: "gi[rR]"},
								{Name: "z-foo", Present: true, Invert: true},
								{Name: "z-bar", Exact: "xyz", Invert: true},
								{Name: "z-dib", Prefix: "gaz", Invert: true},
								{Name: "z-gir", Suffix: "zim", Invert: true},
								{Name: "z-zim", Regex: "gi[rR]", Invert: true},
							},
						},
					},
				),
			),
		},
	}

	for name, tt := range tests {
		tt := tt
		t.Run(name, func(t *testing.T) {
			t.Run("network filter", func(t *testing.T) {
				filter, err := makeRBACNetworkFilter(tt.intentions, tt.intentionDefaultAllow, nil)
				require.NoError(t, err)

				gotJSON := protoToJSON(t, filter)

				require.JSONEq(t, goldenSimple(t, filepath.Join("rbac", "enterprise--"+name), gotJSON), gotJSON)
			})
			t.Run("http filter", func(t *testing.T) {
				filter, err := makeRBACHTTPFilter(tt.intentions, tt.intentionDefaultAllow, nil)
				require.NoError(t, err)

				gotJSON := protoToJSON(t, filter)

				require.JSONEq(t, goldenSimple(t, filepath.Join("rbac", "enterprise--"+name+"--httpfilter"), gotJSON), gotJSON)
			})
		})
	}
}

func TestEnterprise_RemoveSameSourceIntentions(t *testing.T) {
	type ixnOpts struct {
		srcAP string
		srcNS string
		src   string
		dstAP string
		dstNS string
		dst   string
	}
	testIntention := func(t *testing.T, opts ixnOpts) *structs.Intention {
		t.Helper()
		ixn := structs.TestIntention(t)
		ixn.SourcePartition = opts.srcAP
		ixn.SourceNS = opts.srcNS
		ixn.SourceName = opts.src
		ixn.DestinationPartition = opts.dstAP
		ixn.DestinationNS = opts.dstNS
		ixn.DestinationName = opts.dst

		//nolint:staticcheck
		ixn.UpdatePrecedence()
		return ixn
	}
	sorted := func(ixns ...*structs.Intention) structs.Intentions {
		sort.SliceStable(ixns, func(i, j int) bool {
			return ixns[j].Precedence < ixns[i].Precedence
		})
		return structs.Intentions(ixns)
	}
	tests := map[string]struct {
		in     structs.Intentions
		expect structs.Intentions
	}{
		"empty": {},
		"single intentions are not filtered": {
			in: sorted(
				testIntention(t, ixnOpts{
					srcNS: "one", src: "*",
					dstNS: "two", dst: "*",
				}),
			),
			expect: sorted(
				testIntention(t, ixnOpts{
					srcNS: "one", src: "*",
					dstNS: "two", dst: "*",
				}),
			),
		},
		"two with no source match, same source namespace and partition": {
			in: sorted(
				testIntention(t, ixnOpts{
					srcAP: "default", srcNS: "one", src: "*",
					dstAP: "default", dstNS: "two", dst: "foo",
				}),
				testIntention(t, ixnOpts{
					srcAP: "default", srcNS: "one", src: "bar",
					dstAP: "default", dstNS: "two", dst: "*",
				}),
			),
			expect: sorted(
				testIntention(t, ixnOpts{
					srcAP: "default", srcNS: "one", src: "*",
					dstAP: "default", dstNS: "two", dst: "foo",
				}),
				testIntention(t, ixnOpts{
					srcAP: "default", srcNS: "one", src: "bar",
					dstAP: "default", dstNS: "two", dst: "*",
				}),
			),
		},
		"two with no source match, diff source namespace": {
			in: sorted(
				testIntention(t, ixnOpts{
					srcAP: "default", srcNS: "one", src: "bar",
					dstAP: "default", dstNS: "two", dst: "foo",
				}),
				testIntention(t, ixnOpts{
					srcAP: "default", srcNS: "two", src: "bar",
					dstAP: "default", dstNS: "two", dst: "*",
				}),
			),
			expect: sorted(
				testIntention(t, ixnOpts{
					srcAP: "default", srcNS: "one", src: "bar",
					dstAP: "default", dstNS: "two", dst: "foo",
				}),
				testIntention(t, ixnOpts{
					srcAP: "default", srcNS: "two", src: "bar",
					dstAP: "default", dstNS: "two", dst: "*",
				}),
			),
		},
		"two with no source match, diff source partition": {
			in: sorted(
				testIntention(t, ixnOpts{
					srcAP: "default", srcNS: "one", src: "*",
					dstAP: "default", dstNS: "two", dst: "foo",
				}),
				testIntention(t, ixnOpts{
					srcAP: "not-default", srcNS: "one", src: "*",
					dstAP: "default", dstNS: "two", dst: "*",
				}),
			),
			expect: sorted(
				testIntention(t, ixnOpts{
					srcAP: "default", srcNS: "one", src: "*",
					dstAP: "default", dstNS: "two", dst: "foo",
				}),
				testIntention(t, ixnOpts{
					srcAP: "not-default", srcNS: "one", src: "*",
					dstAP: "default", dstNS: "two", dst: "*",
				}),
			),
		},
		"two with source match, service wildcard": {
			in: sorted(
				testIntention(t, ixnOpts{
					srcAP: "default", srcNS: "one", src: "*",
					dstAP: "default", dstNS: "two", dst: "foo",
				}),
				testIntention(t, ixnOpts{
					srcAP: "default", srcNS: "one", src: "*",
					dstAP: "default", dstNS: "two", dst: "*",
				}),
			),
			expect: sorted(
				testIntention(t, ixnOpts{
					srcAP: "default", srcNS: "one", src: "*",
					dstAP: "default", dstNS: "two", dst: "foo",
				}),
			),
		},
		"two with source match, namespace wildcard": {
			in: sorted(
				testIntention(t, ixnOpts{
					srcAP: "default", srcNS: "*", src: "*",
					dstAP: "default", dstNS: "two", dst: "foo",
				}),
				testIntention(t, ixnOpts{
					srcAP: "default", srcNS: "*", src: "*",
					dstAP: "default", dstNS: "two", dst: "*",
				}),
			),
			expect: sorted(
				testIntention(t, ixnOpts{
					srcAP: "default", srcNS: "*", src: "*",
					dstAP: "default", dstNS: "two", dst: "foo",
				}),
			),
		},
		"four with one source match": {
			in: sorted(
				testIntention(t, ixnOpts{
					srcAP: "default", srcNS: "*", src: "*",
					dstAP: "default", dstNS: "two", dst: "foo",
				}),
				testIntention(t, ixnOpts{
					srcAP: "default", srcNS: "*", src: "*",
					dstAP: "default", dstNS: "two", dst: "*",
				}),
				// different ns
				testIntention(t, ixnOpts{
					srcAP: "default", srcNS: "one", src: "*",
					dstAP: "default", dstNS: "two", dst: "*",
				}),
				// different partition
				testIntention(t, ixnOpts{
					srcAP: "not-default", srcNS: "*", src: "*",
					dstAP: "default", dstNS: "two", dst: "*",
				}),
			),
			expect: sorted(
				testIntention(t, ixnOpts{
					srcAP: "default", srcNS: "*", src: "*",
					dstAP: "default", dstNS: "two", dst: "foo",
				}),
				testIntention(t, ixnOpts{
					srcAP: "default", srcNS: "one", src: "*",
					dstAP: "default", dstNS: "two", dst: "*",
				}),
				testIntention(t, ixnOpts{
					srcAP: "not-default", srcNS: "*", src: "*",
					dstAP: "default", dstNS: "two", dst: "*",
				}),
			),
		},
		"three with two source matches": {
			in: sorted(
				testIntention(t, ixnOpts{
					srcAP: "default", srcNS: "*", src: "*",
					dstAP: "default", dstNS: "two", dst: "foo",
				}),
				testIntention(t, ixnOpts{
					srcAP: "default", srcNS: "*", src: "*",
					dstAP: "default", dstNS: "two", dst: "*",
				}),
				testIntention(t, ixnOpts{
					srcAP: "default", srcNS: "*", src: "*",
					dstAP: "default", dstNS: "*", dst: "*",
				}),
			),
			expect: sorted(
				testIntention(t, ixnOpts{
					srcAP: "default", srcNS: "*", src: "*",
					dstAP: "default", dstNS: "two", dst: "foo",
				}),
			),
		},
	}

	for name, tc := range tests {
		tc := tc
		t.Run(name, func(t *testing.T) {
			got := removeSameSourceIntentions(tc.in)
			require.Equal(t, tc.expect, got)
		})
	}
}

func TestEnterprise_SimplifyNotSourceSlice(t *testing.T) {
	tests := map[string]struct {
		in     []string
		expect []string
	}{
		"empty": {},
		"one": {
			in:     []string{"default/foo/bar"},
			expect: []string{"default/foo/bar"},
		},
		"two with no match - different ns": {
			in:     []string{"default/billing/*", "default/foo/bar"},
			expect: []string{"default/foo/bar", "default/billing/*"},
		},
		"two with no match - different partition": {
			in:     []string{"default/foo/*", "other/foo/bar"},
			expect: []string{"other/foo/bar", "default/foo/*"},
		},
		"two with match - default/foo ns": {
			in:     []string{"default/foo/*", "default/foo/bar"},
			expect: []string{"default/foo/*"},
		},
		"two with match - default partition": {
			in:     []string{"default/*/*", "default/foo/*"},
			expect: []string{"default/*/*"},
		},
		"three with one match - default/foo ns": {
			in:     []string{"default/bar/*", "default/foo/*", "default/foo/bar"},
			expect: []string{"default/bar/*", "default/foo/*"},
		},
		"four with two matches down to two - default partition": {
			in:     []string{"other/*/*", "default/*/*", "default/foo/*", "default/foo/bar"},
			expect: []string{"other/*/*", "default/*/*"},
		},
		"three with two matches": {
			in:     []string{"default/foo/*", "default/foo/other", "default/foo/bar"},
			expect: []string{"default/foo/*"},
		},
	}

	for name, tc := range tests {
		tc := tc
		t.Run(name, func(t *testing.T) {
			got := simplifyNotSourceSlice(makeServiceNameSlice(tc.in))
			require.Equal(t, makeServiceNameSlice(tc.expect), got)
		})
	}
}

func TestEnterprise_IxnSourceMatches(t *testing.T) {
	// Wildcard partitions are not supported, so there are no tests for */*/*
	tests := []struct {
		tester, against string
		matches         bool
	}{
		// identical precedence
		{
			tester:  "default/default/web",
			against: "default/default/api",
			matches: false,
		},
		{
			tester:  "default/default/*",
			against: "default/default/*",
			matches: false,
		},
		{
			tester:  "default/foo/*",
			against: "default/bar/*",
			matches: false,
		},
		{
			tester:  "default/*/*",
			against: "default/*/*",
			matches: false,
		},
		{
			tester:  "zip/*/*",
			against: "zap/*/*",
			matches: false,
		},

		// backwards precedence
		// services with a lower precedence must not match against higher precedence
		{
			tester:  "default/default/*",
			against: "default/default/web",
			matches: false,
		},
		{
			tester:  "default/*/*",
			against: "default/default/web",
			matches: false,
		},
		{
			tester:  "default/*/*",
			against: "default/default/*",
			matches: false,
		},

		// service name wildcards
		{
			tester:  "default/default/web",
			against: "default/default/*",
			matches: true,
		},
		{
			tester:  "default/default/web",
			against: "default/bar/*",
			matches: false,
		},
		{
			tester:  "default/default/web",
			against: "zip/default/*",
			matches: false,
		},

		// ns wildcards
		{
			tester:  "default/default/web",
			against: "default/*/*",
			matches: true,
		},
		{
			tester:  "default/default/*",
			against: "default/*/*",
			matches: true,
		},
		{
			tester:  "default/default/*",
			against: "zip/*/*",
			matches: false,
		},
	}

	for _, tc := range tests {
		t.Run(fmt.Sprintf("%s cmp %s", tc.tester, tc.against), func(t *testing.T) {
			matches := ixnSourceMatches(
				rbacService{ServiceName: structs.ServiceNameFromString(tc.tester)},
				rbacService{ServiceName: structs.ServiceNameFromString(tc.against)},
			)
			assert.Equal(t, tc.matches, matches)
		})
	}
}

func TestCountWild(t *testing.T) {
	tt := []struct {
		name      string
		sn        rbacService
		count     int
		mustPanic bool
	}{
		{
			name:  "no wildcard",
			sn:    rbacService{ServiceName: structs.NewServiceName("api", structs.DefaultEnterpriseMetaInDefaultPartition())},
			count: 0,
		},
		{
			name:  "single wildcard",
			sn:    rbacService{ServiceName: structs.NewServiceName("*", structs.DefaultEnterpriseMetaInDefaultPartition())},
			count: 1,
		},
		{
			name:  "double wildcard",
			sn:    rbacService{ServiceName: structs.NewServiceName("*", structs.WildcardEnterpriseMetaInDefaultPartition())},
			count: 2,
		},
		{
			name:      "triple wildcard",
			sn:        rbacService{ServiceName: structs.NewServiceName("*", structs.WildcardEnterpriseMetaInPartition(acl.WildcardName))},
			mustPanic: true,
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			if tc.mustPanic {
				assert.Panics(t, func() { countWild(tc.sn) })
				return
			}
			got := countWild(tc.sn)
			assert.Equal(t, tc.count, got)
		})
	}
}

func TestMakeSpiffePattern(t *testing.T) {
	type testCase struct {
		name      string
		partition string
		namespace string
		service   string

		// following fields must all be set or left empty
		peer              string
		exportedPartition string
		trustDomain       string

		expect    string
		mustPanic bool
	}

	run := func(t *testing.T, tc testCase) {
		svc := rbacService{
			ServiceName: structs.NewServiceName(tc.service, &acl.EnterpriseMeta{
				Namespace: tc.namespace,
				Partition: tc.partition,
			}),
			Peer:              tc.peer,
			ExportedPartition: tc.exportedPartition,
			TrustDomain:       tc.trustDomain,
		}
		if tc.mustPanic {
			assert.Panics(t, func() { makeSpiffePattern(svc) })
			return
		}
		got := makeSpiffePattern(svc)
		assert.Equal(t, tc.expect, got)
	}

	tt := []testCase{
		{
			name:      "wildcard namespace and exact service must panic",
			namespace: structs.WildcardSpecifier,
			service:   "api",
			mustPanic: true,
		},
		{
			name:      "wildcard partition must panic",
			partition: structs.WildcardSpecifier,
			mustPanic: true,
		},
		{
			name:      "wildcard ns and service",
			partition: "west",
			namespace: structs.WildcardSpecifier,
			service:   structs.WildcardSpecifier,
			expect:    "^spiffe://[^/]+/ap/west/ns/[^/]+/dc/[^/]+/svc/[^/]+$",
		},
		{
			name:      "wildcard svc",
			partition: "west",
			namespace: "finance",
			service:   structs.WildcardSpecifier,
			expect:    "^spiffe://[^/]+/ap/west/ns/finance/dc/[^/]+/svc/[^/]+$",
		},
		{
			name:      "all exact values",
			partition: "west",
			namespace: "finance",
			service:   "billing",
			expect:    "^spiffe://[^/]+/ap/west/ns/finance/dc/[^/]+/svc/billing$",
		},
		{
			name:      "default partition omitted",
			partition: pbpartition.DefaultName,
			namespace: "finance",
			service:   "billing",
			expect:    "^spiffe://[^/]+/ns/finance/dc/[^/]+/svc/billing$",
		},
		{
			name:      "empty partition omitted",
			partition: pbpartition.DefaultName,
			namespace: "finance",
			service:   "billing",
			expect:    "^spiffe://[^/]+/ns/finance/dc/[^/]+/svc/billing$",
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			run(t, tc)
		})
	}
}

func TestEnterprise_RemoveIntentionPrecedence(t *testing.T) {
	type ixnOpts struct {
		srcAP, srcNS, src string
		action            structs.IntentionAction
	}
	testIntention := func(t *testing.T, opts ixnOpts) *structs.Intention {
		t.Helper()
		ixn := structs.TestIntention(t)
		ixn.SourcePartition = opts.srcAP
		ixn.SourceNS = opts.srcNS
		ixn.SourceName = opts.src
		ixn.Action = opts.action

		// Destination is hardcoded, since RBAC rules are generated for a single destination
		ixn.DestinationPartition = "default"
		ixn.DestinationNS = "default"
		ixn.DestinationName = "api"

		//nolint:staticcheck
		ixn.UpdatePrecedence()
		return ixn
	}
	testSourceIntention := func(opts ixnOpts) *structs.Intention {
		return testIntention(t, opts)
	}
	sorted := func(ixns ...*structs.Intention) structs.Intentions {
		sort.SliceStable(ixns, func(i, j int) bool {
			return ixns[j].Precedence < ixns[i].Precedence
		})
		return structs.Intentions(ixns)
	}

	var (
		nameWildWildWest = rbacService{ServiceName: structs.NewServiceName("*", &acl.EnterpriseMeta{Partition: "west", Namespace: "*"})}
		nameWildWildEast = rbacService{ServiceName: structs.NewServiceName("*", &acl.EnterpriseMeta{Partition: "east", Namespace: "*"})}
		nameWildFooWest  = rbacService{ServiceName: structs.NewServiceName("*", &acl.EnterpriseMeta{Partition: "west", Namespace: "foo"})}
	)

	// NOTE: these default=(allow|deny) wild=(allow|deny) path=(allow|deny)
	// tests below are meant to verify some of the behaviors work as expected
	// when the default acl mode changes for the system
	tests := map[string]struct {
		intentionDefaultAllow bool
		http                  bool
		intentions            structs.Intentions
		expect                []*rbacIntention
	}{
		"default-deny-allow-three-partitioned": {
			intentionDefaultAllow: false,
			intentions: sorted(
				// Expect principals:
				// - west/foo/*
				// - east/*/*
				// - west/*/* AND NOT west/foo/*
				// First principal is NOT'ed since they share a source partition and namespace foo is already covered
				// by the higher-precedence intention above. The third principal covers everything else in "west".
				testSourceIntention(ixnOpts{
					srcAP: "west", srcNS: "*", src: "*",
					action: structs.IntentionActionAllow,
				}),
				testSourceIntention(ixnOpts{
					srcAP: "west", srcNS: "foo", src: "*",
					action: structs.IntentionActionAllow,
				}),
				testSourceIntention(ixnOpts{
					srcAP: "east", srcNS: "*", src: "*",
					action: structs.IntentionActionAllow,
				}),
			),
			expect: []*rbacIntention{
				{
					Source:            nameWildFooWest,
					Action:            intentionActionAllow,
					Precedence:        8,
					Skip:              false,
					ComputedPrincipal: idPrincipal(nameWildFooWest),
				},
				{
					Source:            nameWildWildEast,
					Action:            intentionActionAllow,
					Precedence:        7,
					Skip:              false,
					ComputedPrincipal: idPrincipal(nameWildWildEast),
				},
				{
					Source: nameWildWildWest,
					NotSources: []rbacService{
						nameWildFooWest,
					},
					Action:      intentionActionAllow,
					Permissions: nil,
					Precedence:  7,
					Skip:        false,
					ComputedPrincipal: andPrincipals(
						[]*envoy_rbac_v3.Principal{
							idPrincipal(nameWildWildWest),
							notPrincipal(
								idPrincipal(nameWildFooWest),
							),
						},
					),
				},
			},
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			rbacIxns := intentionListToIntermediateRBACForm(tt.intentions, tt.http, nil)
			intentionDefaultAction := intentionActionFromBool(tt.intentionDefaultAllow)
			rbacIxns = removeIntentionPrecedence(rbacIxns, intentionDefaultAction)

			require.Equal(t, tt.expect, rbacIxns)
		})
	}
}
