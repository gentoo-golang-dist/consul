package agent

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hashicorp/consul/consul/structs"
	"github.com/hashicorp/consul/testutil"
	"github.com/hashicorp/consul/types"
)

func TestOperator_AreaCreate(t *testing.T) {
	httpTest(t, func(srv *HTTPServer) {
		body := bytes.NewBuffer([]byte(`
{
  "PeerDatacenter": "nope",
  "RetryJoin": ["127.0.0.1"]
}`))
		req, err := http.NewRequest("POST", "/v1/operator/area", body)
		if err != nil {
			t.Fatalf("err: %v", err)
		}

		resp := httptest.NewRecorder()
		obj, err := srv.OperatorAreaGeneral(resp, req)
		if err != nil {
			t.Fatalf("err: %v", err)
		}
		if resp.Code != http.StatusOK {
			t.Fatalf("bad code: %d", resp.Code)
		}
		r, ok := obj.(areaCreateResponse)
		if !ok {
			t.Fatalf("unexpected: %T", obj)
		}

		args := structs.AreaSpecificRequest{
			Datacenter: "dc1",
			ID:         r.ID,
		}
		var reply structs.IndexedAreas
		if err := srv.agent.RPC("Operator.AreaGet", &args, &reply); err != nil {
			t.Fatalf("err: %v", err)
		}
		if len(reply.Areas) != 1 ||
			reply.Areas[0].ID != r.ID ||
			reply.Areas[0].PeerDatacenter != "nope" ||
			strings.Join(reply.Areas[0].RetryJoin, "|") != "127.0.0.1" {
			t.Fatalf("bad: %#v", reply)
		}
	})

	httpTest(t, func(srv *HTTPServer) {
		body := bytes.NewBuffer([]byte(`
{
  "ID": "49970e5c-2c23-1a17-4fd0-fe9a0adf4bdb",
  "PeerDatacenter": "nope",
  "RetryJoin": ["127.0.0.1"]
}`))
		req, err := http.NewRequest("POST", "/v1/operator/area", body)
		if err != nil {
			t.Fatalf("err: %v", err)
		}

		resp := httptest.NewRecorder()
		obj, err := srv.OperatorAreaGeneral(resp, req)
		if err != nil {
			t.Fatalf("err: %v", err)
		}
		if resp.Code != http.StatusBadRequest {
			t.Fatalf("bad code: %d", resp.Code)
		}
		if obj != nil {
			t.Fatalf("bad: %#v", obj)
		}
		msg := resp.Body.String()
		if !strings.Contains(msg, "ID must be empty") {
			t.Fatalf("bad: %s", msg)
		}
	})
}

func populateAreas(t *testing.T, srv *HTTPServer, n int) map[types.AreaID]struct{} {
	ids := make(map[types.AreaID]struct{})
	for i := 0; i < n; i++ {
		args := structs.AreaRequest{
			Datacenter: "dc1",
			Op:         structs.AreaCreate,
			Area: &structs.Area{
				PeerDatacenter: fmt.Sprintf("other%d", i+1),
			},
		}
		var reply types.AreaID
		if err := srv.agent.RPC("Operator.AreaApply", &args, &reply); err != nil {
			t.Fatalf("err: %v", err)
		}
		ids[reply] = struct{}{}
	}
	return ids
}

func TestOperator_AreaList(t *testing.T) {
	httpTest(t, func(srv *HTTPServer) {
		req, err := http.NewRequest("GET", "/v1/operator/area", nil)
		if err != nil {
			t.Fatalf("err: %v", err)
		}

		resp := httptest.NewRecorder()
		obj, err := srv.OperatorAreaGeneral(resp, req)
		if err != nil {
			t.Fatalf("err: %v", err)
		}
		if resp.Code != http.StatusOK {
			t.Fatalf("bad code: %d", resp.Code)
		}
		r, ok := obj.(structs.Areas)
		if !ok {
			t.Fatalf("unexpected: %T", obj)
		}
		if len(r) != 0 {
			t.Fatalf("bad: %#v", r)
		}
	})

	httpTest(t, func(srv *HTTPServer) {
		ids := populateAreas(t, srv, 3)

		req, err := http.NewRequest("GET", "/v1/operator/area", nil)
		if err != nil {
			t.Fatalf("err: %v", err)
		}

		resp := httptest.NewRecorder()
		obj, err := srv.OperatorAreaGeneral(resp, req)
		if err != nil {
			t.Fatalf("err: %v", err)
		}
		if resp.Code != http.StatusOK {
			t.Fatalf("bad code: %d", resp.Code)
		}
		r, ok := obj.(structs.Areas)
		if !ok {
			t.Fatalf("unexpected: %T", obj)
		}
		if len(r) != 3 {
			t.Fatalf("bad: %#v", r)
		}
		for _, area := range r {
			if _, ok := ids[area.ID]; !ok {
				t.Fatalf("bad: %#v", area)
			}
		}
	})
}

func TestOperator_AreaGet(t *testing.T) {
	httpTest(t, func(srv *HTTPServer) {
		req, err := http.NewRequest("GET", "/v1/operator/area/49970e5c-2c23-1a17-4fd0-fe9a0adf4bdb", nil)
		if err != nil {
			t.Fatalf("err: %v", err)
		}

		resp := httptest.NewRecorder()
		obj, err := srv.OperatorAreaSpecific(resp, req)
		if err != nil {
			t.Fatalf("err: %v", err)
		}
		if resp.Code != http.StatusNotFound {
			t.Fatalf("bad code: %d", resp.Code)
		}
		if obj != nil {
			t.Fatalf("unexpected: %T", obj)
		}
	})

	httpTest(t, func(srv *HTTPServer) {
		ids := populateAreas(t, srv, 3)
		for areaID, _ := range ids {
			req, err := http.NewRequest("GET", "/v1/operator/area/"+string(areaID), nil)
			if err != nil {
				t.Fatalf("err: %v", err)
			}

			resp := httptest.NewRecorder()
			obj, err := srv.OperatorAreaSpecific(resp, req)
			if err != nil {
				t.Fatalf("err: %v", err)
			}
			if resp.Code != http.StatusOK {
				t.Fatalf("bad code: %d", resp.Code)
			}
			r, ok := obj.(structs.Areas)
			if !ok {
				t.Fatalf("unexpected: %T", obj)
			}
			if len(r) != 1 {
				t.Fatalf("bad: %#v", r)
			}
			if r[0].ID != areaID {
				t.Fatalf("bad: %#v", r)
			}
		}
	})
}

func TestOperator_AreaMembers(t *testing.T) {
	httpTest(t, func(srv *HTTPServer) {
		req, err := http.NewRequest("GET", "/v1/operator/area/49970e5c-2c23-1a17-4fd0-fe9a0adf4bdb/members", nil)
		if err != nil {
			t.Fatalf("err: %v", err)
		}

		resp := httptest.NewRecorder()
		obj, err := srv.OperatorAreaSpecific(resp, req)
		if err != nil {
			t.Fatalf("err: %v", err)
		}
		if resp.Code != http.StatusNotFound {
			t.Fatalf("bad code: %d", resp.Code)
		}
		if obj != nil {
			t.Fatalf("unexpected: %T", obj)
		}
	})

	httpTest(t, func(srv *HTTPServer) {
		ids := populateAreas(t, srv, 3)
		for areaID, _ := range ids {
			// We need to wait for the gossip network to get setup.
			if err := testutil.WaitForResult(func() (bool, error) {
				req, err := http.NewRequest("GET", "/v1/operator/area/"+string(areaID)+"/members", nil)
				if err != nil {
					return false, fmt.Errorf("err: %v", err)
				}

				resp := httptest.NewRecorder()
				obj, err := srv.OperatorAreaSpecific(resp, req)
				if err != nil {
					return false, fmt.Errorf("err: %v", err)

				}
				if resp.Code != http.StatusOK {
					return false, fmt.Errorf("bad code: %d", resp.Code)
				}
				r, ok := obj.(structs.SerfMembers)
				if !ok {
					return false, fmt.Errorf("unexpected: %T", obj)
				}
				if len(r) != 1 {
					return false, fmt.Errorf("bad: %#v", r)
				}
				return true, nil
			}); err != nil {
				t.Fatal(err)
			}
		}
	})
}

func TestOperator_AreaDelete(t *testing.T) {
	httpTest(t, func(srv *HTTPServer) {
		ids := populateAreas(t, srv, 3)
		for areaID, _ := range ids {
			req, err := http.NewRequest("DELETE", "/v1/operator/area/"+string(areaID), nil)
			if err != nil {
				t.Fatalf("err: %v", err)
			}

			resp := httptest.NewRecorder()
			_, err = srv.OperatorAreaSpecific(resp, req)
			if err != nil {
				t.Fatalf("err: %v", err)
			}
			if resp.Code != http.StatusOK {
				t.Fatalf("bad code: %d", resp.Code)
			}

			args := structs.AreaSpecificRequest{
				Datacenter: "dc1",
				ID:         areaID,
			}
			var reply structs.IndexedAreas
			if err := srv.agent.RPC("Operator.AreaGet", &args, &reply); err != nil {
				t.Fatalf("err: %v", err)
			}
			if len(reply.Areas) != 0 {
				t.Fatalf("bad")
			}
		}
	})
}

func TestOperator_AreaJoin(t *testing.T) {
	httpTest(t, func(srv *HTTPServer) {
		body := bytes.NewBuffer([]byte(`["127.0.0.1"]`))
		req, err := http.NewRequest("PUT", "/v1/operator/area/49970e5c-2c23-1a17-4fd0-fe9a0adf4bdb/join", body)
		if err != nil {
			t.Fatalf("err: %v", err)
		}

		resp := httptest.NewRecorder()
		obj, err := srv.OperatorAreaSpecific(resp, req)
		if err != nil {
			t.Fatalf("err: %v", err)
		}
		if resp.Code != http.StatusNotFound {
			t.Fatalf("bad code: %d", resp.Code)
		}
		if obj != nil {
			t.Fatalf("unexpected: %T", obj)
		}
	})

	httpTest(t, func(srv *HTTPServer) {
		ids := populateAreas(t, srv, 3)
		for areaID, _ := range ids {
			// We need to wait for the gossip network to get setup.
			if err := testutil.WaitForResult(func() (bool, error) {
				args := structs.AreaSpecificRequest{
					Datacenter: "dc1",
					ID:         areaID,
				}
				var reply structs.AreaMembersResponse
				if err := srv.agent.RPC("Operator.AreaMembers", &args, &reply); err != nil {
					return false, fmt.Errorf("err: %v", err)
				}
				if len(reply.Members) == 0 {
					return false, fmt.Errorf("no members")
				}

				body := bytes.NewBufferString(fmt.Sprintf("[%q]", reply.Members[0].Addr))
				req, err := http.NewRequest("PUT", "/v1/operator/area/"+string(areaID)+"/join", body)
				if err != nil {
					return false, fmt.Errorf("err: %v", err)
				}

				resp := httptest.NewRecorder()
				obj, err := srv.OperatorAreaSpecific(resp, req)
				if err != nil {
					return false, fmt.Errorf("err: %v", err)

				}
				if resp.Code != http.StatusOK {
					return false, fmt.Errorf("bad code: %d", resp.Code)
				}
				r, ok := obj.([]*structs.AreaJoinResult)
				if !ok {
					return false, fmt.Errorf("unexpected: %T", obj)
				}
				if len(r) != 1 || r[0].Joined == false {
					return false, fmt.Errorf("bad join: %#v", r)
				}

				return true, nil
			}); err != nil {
				t.Fatal(err)
			}
		}
	})
}
