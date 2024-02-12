//go:build consulent

package expander_ent

import (
	"context"
	"sort"

	"github.com/hashicorp/consul/internal/auth/internal/types"
	"github.com/hashicorp/consul/internal/controller"
	"github.com/hashicorp/consul/internal/resource"
	pbauth "github.com/hashicorp/consul/proto-public/pbauth/v2beta1"
	pbmulticluster "github.com/hashicorp/consul/proto-public/pbmulticluster/v2beta1"
	"github.com/hashicorp/consul/proto-public/pbresource"
)

type SamenessGroupExpander struct {
}

func New() *SamenessGroupExpander {
	return &SamenessGroupExpander{}
}

func (sgE *SamenessGroupExpander) List(ctx context.Context, rt controller.Runtime,
	req controller.Request) (map[string][]*pbmulticluster.SamenessGroupMember, error) {

	samenessGroupNameToMemberMap := make(map[string][]*pbmulticluster.SamenessGroupMember)

	samenessGroups, err := resource.ListDecodedResource[*pbmulticluster.SamenessGroup](ctx, rt.Client, &pbresource.ListRequest{
		Tenancy: &pbresource.Tenancy{
			Partition: req.ID.Tenancy.Partition,
		},
		Type: pbmulticluster.SamenessGroupType,
	})
	if err != nil {
		rt.Logger.Error("error retrieving Sameness Groups for partition", "error", err)
		return nil, err
	}

	for _, sg := range samenessGroups {
		if sg == nil {
			panic("sameness group cannot be nil")
		}

		if sg.GetData() == nil {
			panic("sameness group data cannot be nil")
		}

		samenessGroupNameToMemberMap[sg.Id.GetName()] = sg.GetData().Members
	}
	return samenessGroupNameToMemberMap, nil
}

// Expand - Expands SamenessGroups Members and returns missing SamenessGroups
func (sgE *SamenessGroupExpander) Expand(xtp types.XTrafficPermissions,
	samenessGroupNameToMemberMap map[string][]*pbmulticluster.SamenessGroupMember) ([]*pbauth.Permission, []string) {

	if !HasReferencedSamenessGroups(xtp) {
		return xtp.GetPermissions(), nil
	}

	return expandSamenessGroups(xtp, samenessGroupNameToMemberMap)
}

func expandSamenessGroups(permissions types.XTrafficPermissions,
	samenessGroupNameToMemberMap map[string][]*pbmulticluster.SamenessGroupMember) ([]*pbauth.Permission, []string) {

	missingSamenessGroups := make(map[string]struct{})
	var validPermissions []*pbauth.Permission
	for _, permission := range permissions.GetPermissions() {
		perm := expandPermissionAndUpdateMissingSgMap(permission, samenessGroupNameToMemberMap, missingSamenessGroups)

		if len(perm.Sources) > 0 {
			validPermissions = append(validPermissions, perm)
		}
	}

	var missingSgs []string

	for missingSg := range missingSamenessGroups {
		missingSgs = append(missingSgs, missingSg)
	}

	sort.Strings(missingSgs)

	return validPermissions, missingSgs
}

func expandSamenessGroupInExclude(excludes []*pbauth.ExcludeSource,
	samenessGroupNameToMemberMap map[string][]*pbmulticluster.SamenessGroupMember, missingSgs map[string]struct{}) []*pbauth.ExcludeSource {

	var newExclude []*pbauth.ExcludeSource
	for _, exclude := range excludes {
		if exclude.SamenessGroup != "" {
			members, ok := samenessGroupNameToMemberMap[exclude.SamenessGroup]
			if !ok {
				missingSgs[exclude.SamenessGroup] = struct{}{}
				continue
			}
			for _, member := range members {
				switch member.Member.(type) {
				case *pbmulticluster.SamenessGroupMember_Peer:
					newExclude = append(newExclude, &pbauth.ExcludeSource{
						Peer:         member.GetPeer(),
						Partition:    exclude.GetPartition(),
						IdentityName: exclude.IdentityName,
						Namespace:    exclude.Namespace,
					})
				case *pbmulticluster.SamenessGroupMember_Partition:
					newExclude = append(newExclude, &pbauth.ExcludeSource{
						Peer:         exclude.GetPeer(),
						Partition:    member.GetPartition(),
						IdentityName: exclude.IdentityName,
						Namespace:    exclude.Namespace,
					})
				}
			}
		} else {
			newExclude = append(newExclude, exclude)
		}
	}
	return newExclude
}

func expandPermissionAndUpdateMissingSgMap(permission *pbauth.Permission,
	samenessGroupNameToMemberMap map[string][]*pbmulticluster.SamenessGroupMember,
	missingSgs map[string]struct{}) *pbauth.Permission {

	var newSources []*pbauth.Source
	for _, source := range permission.Sources {
		if source.SamenessGroup != "" {
			members, ok := samenessGroupNameToMemberMap[source.SamenessGroup]
			if !ok {
				missingSgs[source.SamenessGroup] = struct{}{}
				continue
			}
			for _, member := range members {
				switch member.Member.(type) {
				case *pbmulticluster.SamenessGroupMember_Peer:
					newSources = append(newSources, &pbauth.Source{
						Peer:         member.GetPeer(),
						Partition:    source.GetPartition(),
						Exclude:      source.Exclude,
						IdentityName: source.IdentityName,
						Namespace:    source.Namespace,
					})
				case *pbmulticluster.SamenessGroupMember_Partition:
					newSources = append(newSources, &pbauth.Source{
						Partition:    member.GetPartition(),
						Peer:         resource.DefaultPeerName,
						Exclude:      source.Exclude,
						IdentityName: source.IdentityName,
						Namespace:    source.Namespace,
					})
				}
			}
		} else {
			newSources = append(newSources, source)
		}
	}
	for _, newSource := range newSources {
		if newSource.Exclude != nil {
			newSource.Exclude = expandSamenessGroupInExclude(newSource.Exclude, samenessGroupNameToMemberMap, missingSgs)
		}
	}

	perm := permission.DeepCopy()
	perm.Sources = newSources
	return perm
}

func HasReferencedSamenessGroups(xtp types.XTrafficPermissions) bool {
	for _, dp := range xtp.GetPermissions() {
		for _, source := range dp.Sources {
			if source.SamenessGroup != "" {
				return true
			}
		}
	}
	return false
}
