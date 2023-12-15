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

	if !includesPartition(res.Data, res.Id.Tenancy.Partition) {
		merr = multierror.Append(merr, resource.ErrInvalidListElement{
			Name:    "partition",
			Wrapped: fmt.Errorf("the local partition must be a member of the sameness group"),
		})
	}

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

	return merr
}

var MutateSamenessGroup = resource.DecodeAndMutate(mutateSamenessGroup)

// The mutation hook makes the local partition as first member of the sameness group
func mutateSamenessGroup(res *DecodedSamenessGroup) (bool, error) {

	// If the local partition is the first member, we do not need to mutate
	if len(res.Data.Members) > 0 && res.Data.Members[0].GetPartition() == res.Id.Tenancy.Partition {
		return false, nil
	}

	if !includesPartition(res.Data, res.Id.Tenancy.Partition) {
		// Local partition is not part of members, so we are not mutating and
		// leaving it for validation to catch this error.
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

	for _, mem := range res.Data.Members {
		if mem.GetPartition() != res.Id.Tenancy.Partition {
			members = append(members, mem)
		}
	}

	res.Data.Members = members

	return true, nil
}

func includesPartition(samenessGroup *pbmulticluster.SamenessGroup, partition string) bool {
	for _, mem := range samenessGroup.Members {
		if mem.GetPartition() == partition {
			return true
		}
	}

	return false
}
