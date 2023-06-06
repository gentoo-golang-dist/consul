//go:build consulent
// +build consulent

package connect

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPeeredServiceSNI_Enterprise(t *testing.T) {
	require.Equal(t, "api.billing.ap42.webstuff.external."+testTrustDomainSuffix1,
		PeeredServiceSNI("api", "billing", "ap42", "webstuff", testTrustDomainSuffix1))
}

func TestGatewaySNI_Enterprise(t *testing.T) {
	type testCase struct {
		name        string
		dc          string
		partition   string
		trustDomain string
		expect      string
	}

	run := func(t *testing.T, tc testCase) {
		got := GatewaySNI(tc.dc, tc.partition, tc.trustDomain)
		require.Equal(t, tc.expect, got)
	}

	cases := []testCase{
		{
			name:        "default partition excluded from SNI",
			dc:          "foo",
			partition:   "default",
			trustDomain: "domain1",
			expect:      "foo.internal.domain1",
		},
		{
			name:        "non-default partition included with internal-v1 infix",
			dc:          "bar",
			partition:   "west",
			trustDomain: "domain3",
			expect:      "west.bar.internal-v1.domain3",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			run(t, c)
		})
	}
}
