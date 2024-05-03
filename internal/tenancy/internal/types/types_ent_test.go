//go:build consulent

package types

import (
	"fmt"
	"testing"

	"github.com/hashicorp/consul/internal/resource"
	rtest "github.com/hashicorp/consul/internal/resource/resourcetest"
	"github.com/hashicorp/consul/proto-public/pbresource"
	pbtenancy "github.com/hashicorp/consul/proto-public/pbtenancy/v2beta1"
	"github.com/stretchr/testify/require"
)

func TestValidatePartition(t *testing.T) {
	type testCase struct {
		modFn       func(*pbresource.Resource)
		err         error
		errContains string
	}

	testCases := map[string]testCase{
		"invalid data": {
			modFn: func(res *pbresource.Resource) {
				res.Data = nil
			},
			err:         &resource.ErrDataParse{},
			errContains: "error parsing",
		},
		"owner not allowed": {
			modFn: func(res *pbresource.Resource) {
				res.Owner = &pbresource.ID{}
			},
			err:         &resource.ErrInvalidField{},
			errContains: "cannot have an owner",
		},
		"default partition immutable": {
			modFn: func(res *pbresource.Resource) {
				res.Id.Name = resource.DefaultPartitionName
			},
			err:         &resource.ErrInvalidField{},
			errContains: "default partition cannot be updated",
		},
		"validation successful": {
			modFn: func(res *pbresource.Resource) {},
			err:   nil,
		},
	}
	for _, reservedName := range []string{"system", "universal", "operator", "root"} {
		testCases[fmt.Sprintf("reserved name %s invalid", reservedName)] = testCase{
			modFn:       func(res *pbresource.Resource) { res.Id.Name = reservedName },
			err:         &resource.ErrInvalidField{},
			errContains: "reserved for future internal use",
		}
	}

	for desc, tc := range testCases {
		res := rtest.Resource(pbtenancy.PartitionType, "ap1").
			WithData(t, validPartition()).
			Build()

		t.Run(desc, func(t *testing.T) {
			tc.modFn(res)
			err := ValidatePartition(res)
			if tc.err == nil {
				require.NoError(t, err)
			} else {
				require.ErrorAs(t, err, tc.err)
				require.ErrorContains(t, err, tc.errContains)
			}
		})
	}
}

func validPartition() *pbtenancy.Partition {
	return &pbtenancy.Partition{
		Description: "admin partition",
	}
}
