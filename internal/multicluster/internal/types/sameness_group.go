//go:build consulent

package types

import (
	"fmt"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/internal/resource"
	pbmulticluster "github.com/hashicorp/consul/proto-public/pbmulticluster/v2beta1"
	"github.com/hashicorp/consul/proto-public/pbresource"
	"github.com/hashicorp/go-multierror"
)

func RegisterSamenessGroup(r resource.Registry) {
	r.Register(resource.Registration{
		Type:     pbmulticluster.SamenessGroupType,
		Proto:    &pbmulticluster.SamenessGroup{},
		Scope:    resource.ScopePartition,
		Validate: ValidateSamenessGroup,
		Mutate:   MutateSamenessGroup,
		ACLs: &resource.ACLHooks{
			Read:  aclReadHookSamenessGroup,
			Write: aclWriteHookSamenessGroup,
			List:  resource.NoOpACLListHook,
		},
	})
}

func aclReadHookSamenessGroup(authorizer acl.Authorizer, authzContext *acl.AuthorizerContext, _ *pbresource.ID, _ *pbresource.Resource) error {
	return authorizer.ToAllowAuthorizer().MeshReadAllowed(authzContext)
}

func aclWriteHookSamenessGroup(authorizer acl.Authorizer, authzContext *acl.AuthorizerContext, _ *pbresource.Resource) error {
	return authorizer.ToAllowAuthorizer().MeshWriteAllowed(authzContext)
}

var ValidateSamenessGroup = resource.DecodeAndValidate(validateSamenessGroup)

func validateSamenessGroup(res *DecodedSamenessGroup) error {

	var merr error

	if len(res.Data.Members) == 0 {
		merr = multierror.Append(merr, resource.ErrInvalidField{
			Name:    "Members",
			Wrapped: fmt.Errorf("sameness group must have at least one member"),
		})
		return merr
	}

	partition := res.Id.Tenancy.Partition
	includesLocal := false

	seenPartitions := make(map[string]struct{})
	seenPeers := make(map[string]struct{})
	for indx, member := range res.Data.Members {
		switch member.GetMember().(type) {
		case *pbmulticluster.SamenessGroupMember_Partition:
			if member.GetPartition() == "" {
				merr = multierror.Append(merr, resource.ErrInvalidListElement{
					Name:    "partition",
					Index:   indx,
					Wrapped: fmt.Errorf("cannot be empty"),
				})
			}

			if partition == member.GetPartition() {
				includesLocal = true
			}

			if _, ok := seenPartitions[member.GetPartition()]; ok {
				merr = multierror.Append(merr, resource.ErrInvalidListElement{
					Name:    "partition",
					Index:   indx,
					Wrapped: fmt.Errorf("sameness group partitions must be unique"),
				})
			}
			seenPartitions[member.GetPartition()] = struct{}{}
		case *pbmulticluster.SamenessGroupMember_Peer:
			if member.GetPeer() == "" {
				merr = multierror.Append(merr, resource.ErrInvalidListElement{
					Name:    "peer",
					Index:   indx,
					Wrapped: fmt.Errorf("cannot be empty"),
				})
			}

			if _, ok := seenPeers[member.GetPeer()]; ok {
				merr = multierror.Append(merr, resource.ErrInvalidListElement{
					Name:    "peer",
					Index:   indx,
					Wrapped: fmt.Errorf("sameness group peers must be unique"),
				})
			}
			seenPeers[member.GetPeer()] = struct{}{}
		}
	}

	if !includesLocal {
		merr = multierror.Append(merr, resource.ErrInvalidListElement{
			Name:    "partition",
			Wrapped: fmt.Errorf("the local partition must be a member of the sameness group"),
		})
	}

	return merr
}

var MutateSamenessGroup = resource.DecodeAndMutate(mutateSamenessGroup)

func mutateSamenessGroup(res *DecodedSamenessGroup) (bool, error) {
	// The mutation hook makes the local partition as first member of the sameness group

	localPartitionIndex := 0
	for idx, mem := range res.Data.Members {
		if mem.GetPartition() == res.Id.Tenancy.Partition {
			localPartitionIndex = idx
			break
		}
	}

	// If the local partition is the first member, we do not need mutation
	if localPartitionIndex == 0 {
		return false, nil
	}

	// Append the local partition at the beginning
	members := []*pbmulticluster.SamenessGroupMember{
		{
			Member: &pbmulticluster.SamenessGroupMember_Partition{
				Partition: res.Id.Tenancy.Partition,
			},
		},
	}

	members = append(members, res.Data.Members[:localPartitionIndex]...)
	res.Data.Members = append(members, res.Data.Members[localPartitionIndex+1:]...)

	return true, nil
}
