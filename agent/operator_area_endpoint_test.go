//go:build consulent
// +build consulent

package agent

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/sdk/testutil/retry"
	"github.com/hashicorp/consul/types"
)

func TestOperator_AreaCreate(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	t.Run("create area", func(t *testing.T) {
		a := NewTestAgent(t, "")
		defer a.Shutdown()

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
		obj, err := a.srv.OperatorAreaGeneral(resp, req)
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
		if err := a.RPC(context.Background(), "Operator.AreaGet", &args, &reply); err != nil {
			t.Fatalf("err: %v", err)
		}
		if len(reply.Areas) != 1 ||
			reply.Areas[0].ID != r.ID ||
			reply.Areas[0].PeerDatacenter != "nope" ||
			strings.Join(reply.Areas[0].RetryJoin, "|") != "127.0.0.1" {
			t.Fatalf("bad: %#v", reply)
		}
	})

	t.Run("ID not allowed", func(t *testing.T) {
		a := NewTestAgent(t, "")
		defer a.Shutdown()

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
		obj, err := a.srv.OperatorAreaGeneral(resp, req)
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

func TestOperator_AreaUpdate(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	t.Run("update area", func(t *testing.T) {
		a := NewTestAgent(t, "")
		defer a.Shutdown()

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
		obj, err := a.srv.OperatorAreaGeneral(resp, req)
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
		if err := a.RPC(context.Background(), "Operator.AreaGet", &args, &reply); err != nil {
			t.Fatalf("err: %v", err)
		}
		if len(reply.Areas) != 1 ||
			reply.Areas[0].ID != r.ID ||
			reply.Areas[0].PeerDatacenter != "nope" ||
			strings.Join(reply.Areas[0].RetryJoin, "|") != "127.0.0.1" {
			t.Fatalf("bad: %#v", reply)
		}

		body = bytes.NewBuffer([]byte(`
{
  "PeerDatacenter": "nope",
  "RetryJoin": ["127.0.0.1"],
  "UseTLS": true
}`))
		req, err = http.NewRequest("PUT", "/v1/operator/area/"+string(r.ID), body)
		if err != nil {
			t.Fatalf("err: %v", err)
		}

		resp = httptest.NewRecorder()
		_, err = a.srv.OperatorAreaSpecific(resp, req)
		if err != nil {
			t.Fatalf("err: %v", err)
		}
		if resp.Code != http.StatusOK {
			t.Fatalf("bad code: %d, %v", resp.Code, resp.Body.String())
		}

		if err := a.RPC(context.Background(), "Operator.AreaGet", &args, &reply); err != nil {
			t.Fatalf("err: %v", err)
		}
		if len(reply.Areas) != 1 ||
			reply.Areas[0].ID != r.ID ||
			reply.Areas[0].PeerDatacenter != "nope" ||
			!reply.Areas[0].UseTLS ||
			strings.Join(reply.Areas[0].RetryJoin, "|") != "127.0.0.1" {
			t.Fatalf("bad: %#v", reply)
		}
	})
}

func populateAreas(t *testing.T, srv *HTTPHandlers, n int) map[types.AreaID]struct{} {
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
		if err := srv.agent.RPC(context.Background(), "Operator.AreaApply", &args, &reply); err != nil {
			t.Fatalf("err: %v", err)
		}
		ids[reply] = struct{}{}
	}
	return ids
}

func TestOperator_AreaList(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	t.Run("empty list", func(t *testing.T) {
		a := NewTestAgent(t, "")
		defer a.Shutdown()

		req, err := http.NewRequest("GET", "/v1/operator/area", nil)
		if err != nil {
			t.Fatalf("err: %v", err)
		}

		resp := httptest.NewRecorder()
		obj, err := a.srv.OperatorAreaGeneral(resp, req)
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

	t.Run("several areas", func(t *testing.T) {
		a := NewTestAgent(t, "")
		defer a.Shutdown()

		ids := populateAreas(t, a.srv, 3)

		req, err := http.NewRequest("GET", "/v1/operator/area", nil)
		if err != nil {
			t.Fatalf("err: %v", err)
		}

		resp := httptest.NewRecorder()
		obj, err := a.srv.OperatorAreaGeneral(resp, req)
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
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	t.Run("unknown area", func(t *testing.T) {
		a := NewTestAgent(t, "")
		defer a.Shutdown()

		req, err := http.NewRequest("GET", "/v1/operator/area/49970e5c-2c23-1a17-4fd0-fe9a0adf4bdb", nil)
		if err != nil {
			t.Fatalf("err: %v", err)
		}

		resp := httptest.NewRecorder()
		obj, err := a.srv.OperatorAreaSpecific(resp, req)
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

	t.Run("valid areas", func(t *testing.T) {
		a := NewTestAgent(t, "")
		defer a.Shutdown()

		ids := populateAreas(t, a.srv, 3)
		for areaID := range ids {
			req, err := http.NewRequest("GET", "/v1/operator/area/"+string(areaID), nil)
			if err != nil {
				t.Fatalf("err: %v", err)
			}

			resp := httptest.NewRecorder()
			obj, err := a.srv.OperatorAreaSpecific(resp, req)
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
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	t.Run("unknown area", func(t *testing.T) {
		a := NewTestAgent(t, "")
		defer a.Shutdown()

		req, err := http.NewRequest("GET", "/v1/operator/area/49970e5c-2c23-1a17-4fd0-fe9a0adf4bdb/members", nil)
		if err != nil {
			t.Fatalf("err: %v", err)
		}

		resp := httptest.NewRecorder()
		obj, err := a.srv.OperatorAreaSpecific(resp, req)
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

	t.Run("valid areas", func(t *testing.T) {
		a := NewTestAgent(t, "")
		defer a.Shutdown()

		ids := populateAreas(t, a.srv, 3)
		for areaID := range ids {
			retry.Run(t, func(r *retry.R) {
				req, err := http.NewRequest("GET", "/v1/operator/area/"+string(areaID)+"/members", nil)
				if err != nil {
					r.Fatalf("err: %v", err)
				}

				resp := httptest.NewRecorder()
				obj, err := a.srv.OperatorAreaSpecific(resp, req)
				if err != nil {
					r.Fatalf("err: %v", err)

				}
				if resp.Code != http.StatusOK {
					r.Fatalf("bad code: %d", resp.Code)
				}
				members, ok := obj.(structs.SerfMembers)
				if !ok {
					r.Fatalf("unexpected: %T", obj)
				}
				if got, want := len(members), 1; got != want {
					r.Fatalf("got %d members want %d", got, want)
				}
			})
		}
	})
}

func TestOperator_AreaDelete(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	t.Run("valid areas", func(t *testing.T) {
		a := NewTestAgent(t, "")
		defer a.Shutdown()

		ids := populateAreas(t, a.srv, 3)
		for areaID := range ids {
			req, err := http.NewRequest("DELETE", "/v1/operator/area/"+string(areaID), nil)
			if err != nil {
				t.Fatalf("err: %v", err)
			}

			resp := httptest.NewRecorder()
			_, err = a.srv.OperatorAreaSpecific(resp, req)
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
			if err := a.RPC(context.Background(), "Operator.AreaGet", &args, &reply); err != nil {
				t.Fatalf("err: %v", err)
			}
			if len(reply.Areas) != 0 {
				t.Fatalf("bad")
			}
		}
	})
}

func TestOperator_AreaJoin(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	t.Run("unknown area", func(t *testing.T) {
		a := NewTestAgent(t, "")
		defer a.Shutdown()

		body := bytes.NewBuffer([]byte(`["127.0.0.1"]`))
		req, err := http.NewRequest("PUT", "/v1/operator/area/49970e5c-2c23-1a17-4fd0-fe9a0adf4bdb/join", body)
		if err != nil {
			t.Fatalf("err: %v", err)
		}

		resp := httptest.NewRecorder()
		obj, err := a.srv.OperatorAreaSpecific(resp, req)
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

	t.Run("valid areas", func(t *testing.T) {
		a := NewTestAgent(t, "")
		defer a.Shutdown()

		ids := populateAreas(t, a.srv, 3)
		for areaID := range ids {
			// We need to wait for the gossip network to get setup.
			retry.Run(t, func(r *retry.R) {
				args := structs.AreaSpecificRequest{
					Datacenter: "dc1",
					ID:         areaID,
				}
				var reply structs.AreaMembersResponse
				if err := a.RPC(context.Background(), "Operator.AreaMembers", &args, &reply); err != nil {
					r.Fatalf("err: %v", err)
				}
				if len(reply.Members) == 0 {
					r.Fatal("no members")
				}

				body := bytes.NewBufferString(fmt.Sprintf("[%q]", reply.Members[0].Addr))
				req, err := http.NewRequest("PUT", "/v1/operator/area/"+string(areaID)+"/join", body)
				if err != nil {
					r.Fatalf("err: %v", err)
				}

				resp := httptest.NewRecorder()
				obj, err := a.srv.OperatorAreaSpecific(resp, req)
				if err != nil {
					r.Fatalf("err: %v", err)

				}
				if got, want := resp.Code, http.StatusOK; got != want {
					r.Fatalf("got code %d want %d", got, want)
				}
				join, ok := obj.([]*structs.AreaJoinResult)
				if !ok {
					r.Fatalf("unexpected: %T", obj)
				}
				if len(join) != 1 || join[0].Joined == false {
					r.Fatalf("didn't join: %#v", r)
				}
			})
		}
	})
}
