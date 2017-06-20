package structs

import (
	"github.com/hashicorp/consul/types"
)

type Area struct {
	ID             types.AreaID
	PeerDatacenter string
	RetryJoin      []string
	RaftIndex
}

type Areas []*Area

type IndexedAreas struct {
	Areas Areas
	QueryMeta
}

type AreaOp string

const (
	AreaCreate AreaOp = "create"
	AreaDelete AreaOp = "delete"
)

type AreaRequest struct {
	Datacenter string
	Op         AreaOp
	Area       *Area
	WriteRequest
}

func (a *AreaRequest) RequestDatacenter() string {
	return a.Datacenter
}

type AreaSpecificRequest struct {
	Datacenter string
	ID         types.AreaID
	Join       []string
	QueryOptions
}

func (a *AreaSpecificRequest) RequestDatacenter() string {
	return a.Datacenter
}

type AreaMembersResponse struct {
	Area    *Area
	Members SerfMembers
}

type AreaJoinResult struct {
	Address string
	Joined  bool
	Error   string
}

type AreaJoinResponse struct {
	Area    *Area
	Results []*AreaJoinResult
}
