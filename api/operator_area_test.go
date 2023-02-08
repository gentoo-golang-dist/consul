//go:build consulent
// +build consulent

package api

import (
	"testing"

	"github.com/hashicorp/consul/sdk/testutil/retry"
)

func TestOperator_Area(t *testing.T) {
	t.Parallel()
	c, s := makeClient(t)
	defer s.Stop()

	area := &Area{
		PeerDatacenter: "nope",
	}

	operator := c.Operator()
	areaID, _, err := operator.AreaCreate(area, nil)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	areas, _, err := operator.AreaList(nil)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if len(areas) != 1 ||
		areas[0].ID != areaID ||
		areas[0].PeerDatacenter != "nope" {
		t.Fatalf("bad: %#v", areas)
	}

	areas, _, err = operator.AreaGet(areaID, nil)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if len(areas) != 1 ||
		areas[0].ID != areaID ||
		areas[0].PeerDatacenter != "nope" {
		t.Fatalf("bad: %#v", areas)
	}

	// We need to wait for the gossip network to get setup.
	retry.Run(t, func(r *retry.R) {
		members, _, err := operator.AreaMembers(areaID, nil)
		if err != nil {
			r.Fatalf("err: %v", err)
		}
		if got, want := len(members), 1; got != want {
			r.Fatalf("got %d members want %d", got, want)
		}

		addresses := []string{members[0].Addr.String()}
		joins, _, err := operator.AreaJoin(areaID, addresses, nil)
		if err != nil {
			r.Fatalf("err: %v", err)
		}
		if len(joins) != 1 || !joins[0].Joined {
			r.Fatalf("didn't join: %#v", joins)
		}
	})

	area.UseTLS = true
	if _, _, err := operator.AreaUpdate(areaID, area, nil); err != nil {
		t.Fatalf("err: %v", err)
	}

	areas, _, err = operator.AreaGet(areaID, nil)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if len(areas) != 1 ||
		areas[0].ID != areaID ||
		areas[0].PeerDatacenter != "nope" ||
		!areas[0].UseTLS {
		t.Fatalf("bad: %#v", areas)
	}

	if _, err := operator.AreaDelete(areaID, nil); err != nil {
		t.Fatalf("err: %v", err)
	}

	areas, _, err = operator.AreaList(nil)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if len(areas) != 0 {
		t.Fatalf("bad: %#v", areas)
	}
}
