//go:build consulent
// +build consulent

package stream

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/agent/structs"
)

func TestSubscription_Subject_Enterprise(t *testing.T) {
	for desc, tc := range map[string]struct {
		req SubscribeRequest
		sub Subject
	}{
		"partition and namespace": {
			SubscribeRequest{Key: "foo", EnterpriseMeta: structs.EnterpriseMeta{Partition: "bar", Namespace: "baz"}},
			"bar/baz/foo",
		},
		"mixed casing": {
			SubscribeRequest{Key: "fOo", EnterpriseMeta: structs.EnterpriseMeta{Partition: "bAR", Namespace: "BAz"}},
			"bar/baz/foo",
		},
	} {
		t.Run(desc, func(t *testing.T) {
			require.Equal(t, tc.sub, tc.req.Subject())
		})
	}
}
