//go:build consulent
// +build consulent

package acl

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestEqualTenancy(t *testing.T) {
	type testcase struct {
		a, b   string
		expect bool
	}
	cases := []testcase{
		{"", "", true},
		{"default", "", true},
		{"DeFaUlT", "", true},
		{"dEfAuLt", "", true},
		{"DeFaUlT", "dEfAuLt", true},
		{"", "foo", false},
		{"foo", "foo", true},
		{"FoO", "fOo", true},
		{"bar", "foo", false},
	}
	for _, tc := range cases {
		t.Run(tc.a+" eq? "+tc.b, func(t *testing.T) {
			assert.Equal(t, tc.expect, EqualPartitions(tc.a, tc.b))
			assert.Equal(t, tc.expect, EqualPartitions(tc.b, tc.a))

			assert.Equal(t, tc.expect, EqualNamespaces(tc.a, tc.b))
			assert.Equal(t, tc.expect, EqualNamespaces(tc.b, tc.a))
		})
	}
}

func TestIsDefaultTenancy(t *testing.T) {
	type testcase struct {
		in     string
		expect bool
	}
	cases := []testcase{
		{"", true},
		{"default", true},
		{"DeFaUlT", true},
		{"FoO", false},
		{"bar", false},
	}
	for _, tc := range cases {
		t.Run(tc.in, func(t *testing.T) {
			assert.Equal(t, tc.expect, IsDefaultPartition(tc.in))
			assert.Equal(t, tc.expect, IsDefaultNamespace(tc.in))
		})
	}
}
