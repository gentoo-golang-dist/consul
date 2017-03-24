package api

import (
	"fmt"
	"testing"

	"github.com/hashicorp/consul/testutil"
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
	if err := testutil.WaitForResult(func() (bool, error) {
		members, _, err := operator.AreaMembers(areaID, nil)
		if err != nil {
			return false, fmt.Errorf("err: %v", err)
		}
		if len(members) != 1 {
			return false, fmt.Errorf("bad: %#v", members)
		}

		addresses := []string{members[0].Addr.String()}
		joins, _, err := operator.AreaJoin(areaID, addresses, nil)
		if err != nil {
			return false, fmt.Errorf("err: %v", err)
		}
		if len(joins) != 1 || !joins[0].Joined {
			return false, fmt.Errorf("bad: %#v", joins)
		}

		return true, nil
	}); err != nil {
		t.Fatal(err)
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
