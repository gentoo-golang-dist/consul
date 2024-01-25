//go:build consulent

package expander_ent

import (
	"github.com/hashicorp/consul/internal/controller"
	"github.com/hashicorp/consul/internal/controller/cache"
	"github.com/hashicorp/consul/internal/controller/cache/index"
	"github.com/hashicorp/consul/internal/controller/cache/indexers"
	"github.com/hashicorp/consul/internal/resource"
	pbcatalog "github.com/hashicorp/consul/proto-public/pbcatalog/v2beta1"
	pbmulticluster "github.com/hashicorp/consul/proto-public/pbmulticluster/v2beta1"
	"github.com/hashicorp/consul/proto-public/pbresource"
)

type SamenessGroupExpander struct {
}

func New() *SamenessGroupExpander {
	return &SamenessGroupExpander{}
}

func (sgE *SamenessGroupExpander) ComputeFailoverDestinationsFromSamenessGroup(rt controller.Runtime, id *pbresource.ID, sgName string, port string) ([]*pbcatalog.FailoverDestination, string, error) {
	sg, err := cache.GetDecoded[*pbmulticluster.SamenessGroup](rt.Cache, pbmulticluster.SamenessGroupType, "id", &pbresource.Reference{
		Name:    sgName,
		Type:    pbmulticluster.SamenessGroupType,
		Tenancy: &pbresource.Tenancy{Partition: id.Tenancy.Partition, PeerName: resource.DefaultPeerName},
	})
	if err != nil {
		rt.Logger.Error("error retrieving Sameness Groups from cache", "error", err)
		return nil, "", err
	}
	if sg == nil {
		rt.Logger.Trace("missing Sameness Group from cache", "sameness-group", sgName)
		return nil, sgName, nil
	}

	refs := computeDestinationRefsFromSamenessGroup(sg.Data, id)

	dests := make([]*pbcatalog.FailoverDestination, 0, len(refs))
	for _, ref := range refs {
		dests = append(dests, &pbcatalog.FailoverDestination{
			Ref:  ref,
			Port: port,
		})
	}
	return dests, "", nil
}

const SgIndexName = "samenessGroupIndex"

func (sgE *SamenessGroupExpander) GetSamenessGroupIndex() *index.Index {
	return indexers.RefOrIDIndex(
		SgIndexName,
		func(r *resource.DecodedResource[*pbcatalog.FailoverPolicy]) []*pbresource.Reference {
			return getSGRefs(r)
		},
	)
}

func computeDestinationRefsFromSamenessGroup(sg *pbmulticluster.SamenessGroup, fpID *pbresource.ID) []*pbresource.Reference {
	if sg == nil || fpID == nil {
		return nil
	}

	var out []*pbresource.Reference
	for _, member := range sg.GetMembers() {
		ref := &pbresource.Reference{
			Type: pbcatalog.ServiceType,
			Tenancy: &pbresource.Tenancy{
				Namespace: fpID.GetTenancy().GetNamespace(),
				PeerName:  "local",
			},
			Name: fpID.Name,
		}
		switch m := member.Member.(type) {
		case *pbmulticluster.SamenessGroupMember_Partition:
			ref.Tenancy.Partition = m.Partition
		case *pbmulticluster.SamenessGroupMember_Peer:
			ref.Tenancy.Partition = fpID.Tenancy.Partition
			ref.Tenancy.PeerName = m.Peer
		}
		out = append(out, ref)
	}
	return out
}

func getSGRefs(r *resource.DecodedResource[*pbcatalog.FailoverPolicy]) []*pbresource.Reference {
	mkIndex := func(sg string) *pbresource.Reference {
		return &pbresource.Reference{
			Name: sg,
			Type: pbmulticluster.SamenessGroupType,
			Tenancy: &pbresource.Tenancy{
				Partition: r.GetResource().GetId().GetTenancy().GetPartition(),
			},
		}
	}
	var out []*pbresource.Reference
	if r.GetData().GetConfig().GetSamenessGroup() != "" {
		out = append(out, mkIndex(r.Data.Config.SamenessGroup))
	}
	for _, fc := range r.Data.PortConfigs {
		if fc.SamenessGroup != "" {
			out = append(out, mkIndex(fc.SamenessGroup))
		}
	}

	return out
}
