//go:build consulent
// +build consulent

package proxycfg

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
)

func TestUpstreamIDFromTargetID_Enterprise(t *testing.T) {
	type testcase struct {
		tid    string
		expect UpstreamID
	}
	run := func(t *testing.T, tc testcase) {
		tc.expect.EnterpriseMeta.Normalize()

		got := NewUpstreamIDFromTargetID(tc.tid)
		require.Equal(t, tc.expect, got)
	}

	cases := map[string]testcase{
		"with subset": {
			tid: "v1.foo.my-ns.my-partition.dc2",
			expect: UpstreamID{
				Name:       "foo",
				Datacenter: "dc2",
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "my-partition",
					Namespace: "my-ns",
				},
			},
		},
		"without subset": {
			tid: "foo.my-ns.my-partition.dc2",
			expect: UpstreamID{
				Name:       "foo",
				Datacenter: "dc2",
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "my-partition",
					Namespace: "my-ns",
				},
			},
		},
		"peered": {
			tid: "foo.ns1.default.external.cluster-01",
			expect: UpstreamID{
				Name: "foo",
				Peer: "cluster-01",
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: "ns1",
				},
			},
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			run(t, tc)
		})
	}
}

func TestUpstreamIDFromString_Enterprise(t *testing.T) {
	type testcase struct {
		id     string
		expect UpstreamID
	}
	run := func(t *testing.T, tc testcase) {
		got := UpstreamIDFromString(tc.id)
		require.Equal(t, tc.expect, got)
	}

	// Deliberately not testing PQs again here.

	cases := map[string]testcase{
		"normal oss": {
			"foo",
			UpstreamID{
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "default",
					Namespace: "default",
				},
				Name: "foo",
			},
		},
		"normal dc oss": {
			"foo?dc=dc2",
			UpstreamID{
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "default",
					Namespace: "default",
				},
				Name:       "foo",
				Datacenter: "dc2",
			},
		},
		"normal": {
			"default/default/foo",
			UpstreamID{
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "default",
					Namespace: "default",
				},
				Name: "foo",
			},
		},
		"normal dc": {
			"default/default/foo?dc=dc2",
			UpstreamID{
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "default",
					Namespace: "default",
				},
				Name:       "foo",
				Datacenter: "dc2",
			},
		},
		"tenanted": {
			"ugh/blah/foo",
			UpstreamID{
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "ugh",
					Namespace: "blah",
				},
				Name: "foo",
			},
		},
		"tenanted dc": {
			"ugh/blah/foo?dc=dc2",
			UpstreamID{
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "ugh",
					Namespace: "blah",
				},
				Name:       "foo",
				Datacenter: "dc2",
			},
		},
		"normal with peer": {
			"default/default/foo?peer=billing",
			UpstreamID{
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "default",
					Namespace: "default",
				},
				Name: "foo",
				Peer: "billing",
			},
		},
		"normal with peer and partition": {
			"ugh/blah/foo?peer=billing",
			UpstreamID{
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "ugh",
					Namespace: "blah",
				},
				Name: "foo",
				Peer: "billing",
			},
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			run(t, tc)
		})
	}
}

func TestUpstreamID_String_Enterprise(t *testing.T) {
	type testcase struct {
		u      UpstreamID
		expect string
	}
	run := func(t *testing.T, tc testcase) {
		got := tc.u.String()
		require.Equal(t, tc.expect, got)
	}

	// Deliberately not testing PQs or DCs again here.

	cases := map[string]testcase{
		"empty ap empty ns": {
			UpstreamID{
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "",
					Namespace: "",
				},
				Name: "foo",
			},
			"default/default/foo",
		},
		"default ap empty ns": {
			UpstreamID{
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "default",
					Namespace: "",
				},
				Name: "foo",
			},
			"default/default/foo",
		},
		"empty ap default ns": {
			UpstreamID{
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "",
					Namespace: "default",
				},
				Name: "foo",
			},
			"default/default/foo",
		},
		"default ap default ns": {
			UpstreamID{
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "default",
					Namespace: "default",
				},
				Name: "foo",
			},
			"default/default/foo",
		},
		"default ap chosen ns": {
			UpstreamID{
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "default",
					Namespace: "blah",
				},
				Name: "foo",
			},
			"default/blah/foo",
		},
		"chosen ap default ns": {
			UpstreamID{
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "ugh",
					Namespace: "default",
				},
				Name: "foo",
			},
			"ugh/default/foo",
		},
		"chosen ap chosen ns": {
			UpstreamID{
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "ugh",
					Namespace: "blah",
				},
				Name: "foo",
			},
			"ugh/blah/foo",
		},
		"empty ap empty ns chosen peer": {
			UpstreamID{
				EnterpriseMeta: acl.EnterpriseMeta{},
				Name:           "foo",
				Peer:           "billing",
			},
			"default/default/foo?peer=billing",
		},
		"empty ap chosen ns chosen peer": {
			UpstreamID{
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "",
					Namespace: "blah",
				},
				Name: "foo",
				Peer: "billing",
			},
			"default/blah/foo?peer=billing",
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			run(t, tc)
		})
	}
}

func TestUpstreamID_EnvoyID_Enterprise(t *testing.T) {
	type testcase struct {
		u      UpstreamID
		expect string
	}
	run := func(t *testing.T, tc testcase) {
		got := tc.u.EnvoyID()
		require.Equal(t, tc.expect, got)
	}

	// Deliberately not testing PQs or DCs again here.

	cases := map[string]testcase{
		"empty ap empty ns": {
			UpstreamID{
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "",
					Namespace: "",
				},
				Name: "foo",
			},
			"foo",
		},
		"default ap empty ns": {
			UpstreamID{
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "default",
					Namespace: "",
				},
				Name: "foo",
			},
			"foo",
		},
		"empty ap default ns": {
			UpstreamID{
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "",
					Namespace: "default",
				},
				Name: "foo",
			},
			"foo",
		},
		"default ap default ns": {
			UpstreamID{
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "default",
					Namespace: "default",
				},
				Name: "foo",
			},
			"foo",
		},
		"default ap chosen ns": {
			UpstreamID{
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "default",
					Namespace: "blah",
				},
				Name: "foo",
			},
			"default/blah/foo",
		},
		"chosen ap default ns": {
			UpstreamID{
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "ugh",
					Namespace: "default",
				},
				Name: "foo",
			},
			"ugh/default/foo",
		},
		"chosen ap chosen ns": {
			UpstreamID{
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "ugh",
					Namespace: "blah",
				},
				Name: "foo",
			},
			"ugh/blah/foo",
		},
		"empty ap empty ns chosen peer": {
			UpstreamID{
				EnterpriseMeta: acl.EnterpriseMeta{},
				Name:           "foo",
				Peer:           "billing",
			},
			"foo?peer=billing",
		},
		"empty ap chosen ns chosen peer": {
			UpstreamID{
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "",
					Namespace: "blah",
				},
				Name: "foo",
				Peer: "billing",
			},
			"default/blah/foo?peer=billing",
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			run(t, tc)
		})
	}
}
