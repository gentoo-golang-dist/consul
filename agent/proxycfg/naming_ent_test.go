//go:build consulent
// +build consulent

package proxycfg

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/agent/structs"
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
				EnterpriseMeta: structs.EnterpriseMeta{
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
				EnterpriseMeta: structs.EnterpriseMeta{
					Partition: "my-partition",
					Namespace: "my-ns",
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
				EnterpriseMeta: structs.EnterpriseMeta{
					Partition: "default",
					Namespace: "default",
				},
				Name: "foo",
			},
		},
		"normal dc oss": {
			"foo?dc=dc2",
			UpstreamID{
				EnterpriseMeta: structs.EnterpriseMeta{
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
				EnterpriseMeta: structs.EnterpriseMeta{
					Partition: "default",
					Namespace: "default",
				},
				Name: "foo",
			},
		},
		"normal dc": {
			"default/default/foo?dc=dc2",
			UpstreamID{
				EnterpriseMeta: structs.EnterpriseMeta{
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
				EnterpriseMeta: structs.EnterpriseMeta{
					Partition: "ugh",
					Namespace: "blah",
				},
				Name: "foo",
			},
		},
		"tenanted dc": {
			"ugh/blah/foo?dc=dc2",
			UpstreamID{
				EnterpriseMeta: structs.EnterpriseMeta{
					Partition: "ugh",
					Namespace: "blah",
				},
				Name:       "foo",
				Datacenter: "dc2",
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
				EnterpriseMeta: structs.EnterpriseMeta{
					Partition: "",
					Namespace: "",
				},
				Name: "foo",
			},
			"default/default/foo",
		},
		"default ap empty ns": {
			UpstreamID{
				EnterpriseMeta: structs.EnterpriseMeta{
					Partition: "default",
					Namespace: "",
				},
				Name: "foo",
			},
			"default/default/foo",
		},
		"empty ap default ns": {
			UpstreamID{
				EnterpriseMeta: structs.EnterpriseMeta{
					Partition: "",
					Namespace: "default",
				},
				Name: "foo",
			},
			"default/default/foo",
		},
		"default ap default ns": {
			UpstreamID{
				EnterpriseMeta: structs.EnterpriseMeta{
					Partition: "default",
					Namespace: "default",
				},
				Name: "foo",
			},
			"default/default/foo",
		},
		"default ap chosen ns": {
			UpstreamID{
				EnterpriseMeta: structs.EnterpriseMeta{
					Partition: "default",
					Namespace: "blah",
				},
				Name: "foo",
			},
			"default/blah/foo",
		},
		"chosen ap default ns": {
			UpstreamID{
				EnterpriseMeta: structs.EnterpriseMeta{
					Partition: "ugh",
					Namespace: "default",
				},
				Name: "foo",
			},
			"ugh/default/foo",
		},
		"chosen ap chosen ns": {
			UpstreamID{
				EnterpriseMeta: structs.EnterpriseMeta{
					Partition: "ugh",
					Namespace: "blah",
				},
				Name: "foo",
			},
			"ugh/blah/foo",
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
				EnterpriseMeta: structs.EnterpriseMeta{
					Partition: "",
					Namespace: "",
				},
				Name: "foo",
			},
			"foo",
		},
		"default ap empty ns": {
			UpstreamID{
				EnterpriseMeta: structs.EnterpriseMeta{
					Partition: "default",
					Namespace: "",
				},
				Name: "foo",
			},
			"foo",
		},
		"empty ap default ns": {
			UpstreamID{
				EnterpriseMeta: structs.EnterpriseMeta{
					Partition: "",
					Namespace: "default",
				},
				Name: "foo",
			},
			"foo",
		},
		"default ap default ns": {
			UpstreamID{
				EnterpriseMeta: structs.EnterpriseMeta{
					Partition: "default",
					Namespace: "default",
				},
				Name: "foo",
			},
			"foo",
		},
		"default ap chosen ns": {
			UpstreamID{
				EnterpriseMeta: structs.EnterpriseMeta{
					Partition: "default",
					Namespace: "blah",
				},
				Name: "foo",
			},
			"default/blah/foo",
		},
		"chosen ap default ns": {
			UpstreamID{
				EnterpriseMeta: structs.EnterpriseMeta{
					Partition: "ugh",
					Namespace: "default",
				},
				Name: "foo",
			},
			"ugh/default/foo",
		},
		"chosen ap chosen ns": {
			UpstreamID{
				EnterpriseMeta: structs.EnterpriseMeta{
					Partition: "ugh",
					Namespace: "blah",
				},
				Name: "foo",
			},
			"ugh/blah/foo",
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			run(t, tc)
		})
	}
}
