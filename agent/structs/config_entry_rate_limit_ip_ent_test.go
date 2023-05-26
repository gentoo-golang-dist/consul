//go:build consulent

package structs

import (
	"fmt"
	"github.com/hashicorp/consul/acl"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestRateLimitIPConfigEntry_ForEachCategory(t *testing.T) {
	r := RateLimitIPConfigEntry{}
	m := make(map[OperationCategory]struct{})
	require.NoError(t, r.ForEachCategory(func(name string, v *ReadWriteRatesConfig) error {
		n := OperationCategory(name)
		found := false
		for _, o := range OperationCategoryList {
			if n == o {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("category not found")
		}
		m[OperationCategory(name)] = struct{}{}
		return nil
	}))
	require.Len(t, m, len(OperationCategoryList))
}

func TestRateLimitIPConfigEntry_Validate(t *testing.T) {
	r := RateLimitIPConfigEntry{
		EnterpriseMeta: acl.EnterpriseMeta{
			Namespace: "default",
			Partition: "default",
		},
		WriteRate: 0,
	}
	require.EqualError(t, r.Validate(), "Write rate can not be non-positive")
}
