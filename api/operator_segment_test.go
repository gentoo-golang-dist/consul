//go:build consulent
// +build consulent

package api

import (
	"testing"

	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/stretchr/testify/require"
)

func TestOperator_SegmentList(t *testing.T) {
	t.Parallel()
	c, s := makeClientWithConfig(t, nil, func(conf *testutil.TestServerConfig) {
		conf.Segments = []testutil.TestNetworkSegment{
			{
				Name:      "alpha",
				Bind:      "127.0.0.1",
				Advertise: "127.0.0.1",
				Port:      1234,
			},
		}
	})
	defer s.Stop()

	operator := c.Operator()
	segments, _, err := operator.SegmentList(nil)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	require.Equal(t, []string{"", "alpha"}, segments)
}
