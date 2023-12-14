//go:build consulent

package types

import (
	"testing"

	"github.com/hashicorp/consul/internal/resource"
	"github.com/hashicorp/consul/internal/resource/resourcetest"
	pbmulticluster "github.com/hashicorp/consul/proto-public/pbmulticluster/v2beta1"
	"github.com/hashicorp/consul/proto-public/pbresource"
	"github.com/hashicorp/consul/proto/private/prototest"
	"github.com/hashicorp/go-multierror"
	"github.com/stretchr/testify/require"
)

func TestSamenessGroupACLs(t *testing.T) {
	// Wire up a registry to generically invoke hooks
	registry := resource.NewRegistry()
	RegisterEnterpriseTypes(registry)

	type testcase struct {
		rules   string
		readOK  string
		writeOK string
		listOK  string
	}

	const (
		DENY    = resourcetest.DENY
		ALLOW   = resourcetest.ALLOW
		DEFAULT = resourcetest.DEFAULT
	)

	cases := map[string]testcase{
		"no rules": {
			rules:   ``,
			readOK:  DENY,
			writeOK: DENY,
			listOK:  DEFAULT,
		},
		"mesh read policy": {
			rules:   `mesh = "read"`,
			readOK:  ALLOW,
			writeOK: DENY,
			listOK:  DEFAULT,
		},
		"mesh write policy": {
			rules:   `mesh = "write"`,
			readOK:  ALLOW,
			writeOK: ALLOW,
			listOK:  DEFAULT,
		},
	}

	samenessGroupData := &pbmulticluster.SamenessGroup{
		Members: []*pbmulticluster.SamenessGroupMember{
			{
				Member: &pbmulticluster.SamenessGroupMember_Partition{Partition: "default"},
			},
		},
	}
	res := resourcetest.Resource(pbmulticluster.SamenessGroupType, "sameness-group").
		WithTenancy(resource.DefaultPartitionedTenancy()).
		WithData(t, samenessGroupData).
		Build()

	require.NotNil(t, res)
	resourcetest.ValidateAndNormalize(t, registry, res)

	for _, tc := range cases {
		aclTestCase := resourcetest.ACLTestCase{
			Rules:   tc.rules,
			Res:     res,
			ReadOK:  tc.readOK,
			WriteOK: tc.writeOK,
			ListOK:  tc.listOK,
		}
		resourcetest.RunACLTestCase(t, aclTestCase, registry)
	}
}

func TestSamenessGroupValidations(t *testing.T) {
	type testcase struct {
		Resource    *pbresource.Resource
		expectError []string
	}

	run := func(t *testing.T, tc testcase) {
		err := ValidateSamenessGroup(tc.Resource)
		if len(tc.expectError) == 0 {
			require.NoError(t, err)
		} else {
			require.Error(t, err)
			require.Equal(t, err.(*multierror.Error).Len(), len(tc.expectError))

			for _, er := range tc.expectError {
				require.ErrorContains(t, err, er)
			}
		}
	}

	cases := map[string]testcase{
		"sameness group with peer along with local partition": {
			Resource: resourcetest.Resource(pbmulticluster.SamenessGroupType, "sameness-group").
				WithTenancy(resource.DefaultPartitionedTenancy()).
				WithData(t, &pbmulticluster.SamenessGroup{
					Members: []*pbmulticluster.SamenessGroupMember{
						{
							Member: &pbmulticluster.SamenessGroupMember_Peer{
								Peer: "east",
							},
						},
						{
							Member: &pbmulticluster.SamenessGroupMember_Partition{
								Partition: "default",
							},
						},
					},
				}).
				Build(),
		},
		"sameness group with partition": {
			Resource: resourcetest.Resource(pbmulticluster.SamenessGroupType, "sameness-group").
				WithTenancy(&pbresource.Tenancy{Partition: "partition"}).
				WithData(t, &pbmulticluster.SamenessGroup{
					Members: []*pbmulticluster.SamenessGroupMember{
						{
							Member: &pbmulticluster.SamenessGroupMember_Partition{
								Partition: "partition",
							},
						},
					},
				}).
				Build(),
		},
		"sameness group with multiple partitions": {
			Resource: resourcetest.Resource(pbmulticluster.SamenessGroupType, "sameness-group").
				WithTenancy(resource.DefaultPartitionedTenancy()).
				WithData(t, &pbmulticluster.SamenessGroup{
					Members: []*pbmulticluster.SamenessGroupMember{
						{
							Member: &pbmulticluster.SamenessGroupMember_Partition{
								Partition: "partition",
							},
						},
						{
							Member: &pbmulticluster.SamenessGroupMember_Partition{
								Partition: "partition2",
							},
						},
						{
							Member: &pbmulticluster.SamenessGroupMember_Partition{
								Partition: "default",
							},
						},
					},
				}).
				Build(),
		},
		"sameness group with multiple peers": {
			Resource: resourcetest.Resource(pbmulticluster.SamenessGroupType, "sameness-group").
				WithTenancy(resource.DefaultPartitionedTenancy()).
				WithData(t, &pbmulticluster.SamenessGroup{
					Members: []*pbmulticluster.SamenessGroupMember{
						{
							Member: &pbmulticluster.SamenessGroupMember_Peer{
								Peer: "east",
							},
						},
						{
							Member: &pbmulticluster.SamenessGroupMember_Peer{
								Peer: "west",
							},
						},
						{
							Member: &pbmulticluster.SamenessGroupMember_Partition{
								Partition: "default",
							},
						},
					},
				}).
				Build(),
		},
		"sameness group with peers and partitions": {
			Resource: resourcetest.Resource(pbmulticluster.SamenessGroupType, "sameness-group").
				WithTenancy(resource.DefaultPartitionedTenancy()).
				WithData(t, &pbmulticluster.SamenessGroup{
					Members: []*pbmulticluster.SamenessGroupMember{
						{
							Member: &pbmulticluster.SamenessGroupMember_Peer{
								Peer: "east",
							},
						},
						{
							Member: &pbmulticluster.SamenessGroupMember_Peer{
								Peer: "west",
							},
						},
						{
							Member: &pbmulticluster.SamenessGroupMember_Partition{
								Partition: "partition",
							},
						},
						{
							Member: &pbmulticluster.SamenessGroupMember_Partition{
								Partition: "default",
							},
						},
					},
				}).
				Build(),
		},
		"sameness group with peers and partitions having same name": {
			Resource: resourcetest.Resource(pbmulticluster.SamenessGroupType, "sameness-group").
				WithTenancy(resource.DefaultPartitionedTenancy()).
				WithData(t, &pbmulticluster.SamenessGroup{
					Members: []*pbmulticluster.SamenessGroupMember{
						{
							Member: &pbmulticluster.SamenessGroupMember_Peer{
								Peer: "samename",
							},
						},
						{
							Member: &pbmulticluster.SamenessGroupMember_Peer{
								Peer: "west",
							},
						},
						{
							Member: &pbmulticluster.SamenessGroupMember_Partition{
								Partition: "default",
							},
						},
						{
							Member: &pbmulticluster.SamenessGroupMember_Partition{
								Partition: "samename",
							},
						},
					},
				}).
				Build(),
		},
		"sameness group with empty members": {
			Resource: resourcetest.Resource(pbmulticluster.SamenessGroupType, "sameness-group").
				WithTenancy(resource.DefaultPartitionedTenancy()).
				WithData(t, &pbmulticluster.SamenessGroup{
					Members: []*pbmulticluster.SamenessGroupMember{},
				}).
				Build(),
			expectError: []string{`sameness group must have at least one member`},
		},
		"sameness group does not include local partition ": {
			Resource: resourcetest.Resource(pbmulticluster.SamenessGroupType, "sameness-group").
				WithTenancy(resource.DefaultPartitionedTenancy()).
				WithData(t, &pbmulticluster.SamenessGroup{
					Members: []*pbmulticluster.SamenessGroupMember{
						{
							Member: &pbmulticluster.SamenessGroupMember_Partition{
								Partition: "partition",
							},
						},
					},
				}).
				Build(),
			expectError: []string{`the local partition must be a member of the sameness group`},
		},
		"sameness group with empty partition": {
			Resource: resourcetest.Resource(pbmulticluster.SamenessGroupType, "sameness-group").
				WithTenancy(resource.DefaultPartitionedTenancy()).
				WithData(t, &pbmulticluster.SamenessGroup{
					Members: []*pbmulticluster.SamenessGroupMember{
						{
							Member: &pbmulticluster.SamenessGroupMember_Partition{
								Partition: "default",
							},
						},
						{
							Member: &pbmulticluster.SamenessGroupMember_Partition{
								Partition: "",
							},
						},
					},
				}).
				Build(),
			expectError: []string{`invalid element at index 1 of list "partition": cannot be empty`},
		},
		"sameness group with empty peer": {
			Resource: resourcetest.Resource(pbmulticluster.SamenessGroupType, "sameness-group").
				WithTenancy(resource.DefaultPartitionedTenancy()).
				WithData(t, &pbmulticluster.SamenessGroup{
					Members: []*pbmulticluster.SamenessGroupMember{
						{
							Member: &pbmulticluster.SamenessGroupMember_Partition{
								Partition: "default",
							},
						},
						{
							Member: &pbmulticluster.SamenessGroupMember_Peer{
								Peer: "",
							},
						},
					},
				}).
				Build(),
			expectError: []string{`invalid element at index 1 of list "peer": cannot be empty`},
		},
		"sameness group with duplicate peer": {
			Resource: resourcetest.Resource(pbmulticluster.SamenessGroupType, "sameness-group").
				WithTenancy(resource.DefaultPartitionedTenancy()).
				WithData(t, &pbmulticluster.SamenessGroup{
					Members: []*pbmulticluster.SamenessGroupMember{
						{
							Member: &pbmulticluster.SamenessGroupMember_Partition{
								Partition: "default",
							},
						},
						{
							Member: &pbmulticluster.SamenessGroupMember_Peer{
								Peer: "east",
							},
						},
						{
							Member: &pbmulticluster.SamenessGroupMember_Peer{
								Peer: "east",
							},
						},
					},
				}).
				Build(),
			expectError: []string{`invalid element at index 2 of list "peer": sameness group peers must be unique`},
		},
		"sameness group with duplicate partition": {
			Resource: resourcetest.Resource(pbmulticluster.SamenessGroupType, "sameness-group").
				WithTenancy(resource.DefaultPartitionedTenancy()).
				WithData(t, &pbmulticluster.SamenessGroup{
					Members: []*pbmulticluster.SamenessGroupMember{
						{
							Member: &pbmulticluster.SamenessGroupMember_Partition{
								Partition: "default",
							},
						},
						{
							Member: &pbmulticluster.SamenessGroupMember_Partition{
								Partition: "default",
							},
						},
					},
				}).
				Build(),
			expectError: []string{`invalid element at index 1 of list "partition": sameness group partitions must be unique`},
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			run(t, tc)
		})
	}
}

func TestSamenessGroupMutation(t *testing.T) {
	type testcase struct {
		tenancy               *pbresource.Tenancy
		resource              *pbmulticluster.SamenessGroup
		expected              *pbmulticluster.SamenessGroup
		expectValidationError string
	}

	run := func(t *testing.T, tc testcase) {

		res := resourcetest.Resource(pbmulticluster.SamenessGroupType, "sameness-group").
			WithTenancy(tc.tenancy).
			WithData(t, tc.resource).
			Build()

		err := MutateSamenessGroup(res)
		require.NoError(t, err)

		err = ValidateSamenessGroup(res)
		if tc.expectValidationError != "" {
			require.ErrorContains(t, err, tc.expectValidationError)
		} else {
			require.NoError(t, err)

			got := resourcetest.MustDecode[*pbmulticluster.SamenessGroup](t, res)
			prototest.AssertDeepEqual(t, tc.expected, got.Data)
		}

	}

	cases := map[string]testcase{
		"sameness group with local partition at last": {
			tenancy: &pbresource.Tenancy{Partition: "partition"},
			resource: &pbmulticluster.SamenessGroup{
				Members: []*pbmulticluster.SamenessGroupMember{
					{
						Member: &pbmulticluster.SamenessGroupMember_Peer{
							Peer: "east",
						},
					},
					{
						Member: &pbmulticluster.SamenessGroupMember_Peer{
							Peer: "west",
						},
					},
					{
						Member: &pbmulticluster.SamenessGroupMember_Partition{
							Partition: "partition-1",
						},
					},
					{
						Member: &pbmulticluster.SamenessGroupMember_Partition{
							Partition: "partition",
						},
					},
				},
			},
			expected: &pbmulticluster.SamenessGroup{
				Members: []*pbmulticluster.SamenessGroupMember{
					{
						Member: &pbmulticluster.SamenessGroupMember_Partition{
							Partition: "partition",
						},
					},
					{
						Member: &pbmulticluster.SamenessGroupMember_Peer{
							Peer: "east",
						},
					},
					{
						Member: &pbmulticluster.SamenessGroupMember_Peer{
							Peer: "west",
						},
					},
					{
						Member: &pbmulticluster.SamenessGroupMember_Partition{
							Partition: "partition-1",
						},
					},
				},
			},
		},
		"sameness group with local partition in between last": {
			tenancy: &pbresource.Tenancy{Partition: "partition"},
			resource: &pbmulticluster.SamenessGroup{
				Members: []*pbmulticluster.SamenessGroupMember{
					{
						Member: &pbmulticluster.SamenessGroupMember_Peer{
							Peer: "east",
						},
					},
					{
						Member: &pbmulticluster.SamenessGroupMember_Partition{
							Partition: "partition",
						},
					},
					{
						Member: &pbmulticluster.SamenessGroupMember_Peer{
							Peer: "west",
						},
					},
					{
						Member: &pbmulticluster.SamenessGroupMember_Partition{
							Partition: "partition-1",
						},
					},
				},
			},
			expected: &pbmulticluster.SamenessGroup{
				Members: []*pbmulticluster.SamenessGroupMember{
					{
						Member: &pbmulticluster.SamenessGroupMember_Partition{
							Partition: "partition",
						},
					},
					{
						Member: &pbmulticluster.SamenessGroupMember_Peer{
							Peer: "east",
						},
					},
					{
						Member: &pbmulticluster.SamenessGroupMember_Peer{
							Peer: "west",
						},
					},
					{
						Member: &pbmulticluster.SamenessGroupMember_Partition{
							Partition: "partition-1",
						},
					},
				},
			},
		},
		"sameness group with local partition at first": {
			tenancy: &pbresource.Tenancy{Partition: "partition"},
			resource: &pbmulticluster.SamenessGroup{
				Members: []*pbmulticluster.SamenessGroupMember{
					{
						Member: &pbmulticluster.SamenessGroupMember_Partition{
							Partition: "partition",
						},
					},
					{
						Member: &pbmulticluster.SamenessGroupMember_Peer{
							Peer: "east",
						},
					},
					{
						Member: &pbmulticluster.SamenessGroupMember_Peer{
							Peer: "west",
						},
					},
					{
						Member: &pbmulticluster.SamenessGroupMember_Partition{
							Partition: "partition-1",
						},
					},
				},
			},
			expected: &pbmulticluster.SamenessGroup{
				Members: []*pbmulticluster.SamenessGroupMember{
					{
						Member: &pbmulticluster.SamenessGroupMember_Partition{
							Partition: "partition",
						},
					},
					{
						Member: &pbmulticluster.SamenessGroupMember_Peer{
							Peer: "east",
						},
					},
					{
						Member: &pbmulticluster.SamenessGroupMember_Peer{
							Peer: "west",
						},
					},
					{
						Member: &pbmulticluster.SamenessGroupMember_Partition{
							Partition: "partition-1",
						},
					},
				},
			},
		},
		"sameness group without local partition": {
			tenancy: &pbresource.Tenancy{Partition: "partition"},
			resource: &pbmulticluster.SamenessGroup{
				Members: []*pbmulticluster.SamenessGroupMember{
					{
						Member: &pbmulticluster.SamenessGroupMember_Peer{
							Peer: "east",
						},
					},
					{
						Member: &pbmulticluster.SamenessGroupMember_Peer{
							Peer: "west",
						},
					},
					{
						Member: &pbmulticluster.SamenessGroupMember_Partition{
							Partition: "partition-1",
						},
					},
				},
			},
			expectValidationError: "the local partition must be a member of the sameness group",
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			run(t, tc)
		})
	}
}
