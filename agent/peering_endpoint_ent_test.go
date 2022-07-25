//go:build consulent
// +build consulent

package agent

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/hashicorp/consul/agent/config"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/agent/token"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/proto/pbpeering"
	"github.com/hashicorp/consul/sdk/testutil/retry"
	"github.com/hashicorp/consul/testrpc"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
)

type mockPeeringServiceClient struct {
	mock.Mock
}

func (m *mockPeeringServiceClient) GenerateToken(ctx context.Context, in *pbpeering.GenerateTokenRequest, opts ...grpc.CallOption) (*pbpeering.GenerateTokenResponse, error) {
	ret := m.Called(ctx, in, opts)

	resp := ret.Get(0).(*pbpeering.GenerateTokenResponse)
	return resp, ret.Error(1)
}

func (m *mockPeeringServiceClient) Establish(ctx context.Context, in *pbpeering.EstablishRequest, opts ...grpc.CallOption) (*pbpeering.EstablishResponse, error) {
	ret := m.Called(ctx, in, opts)

	resp := ret.Get(0).(*pbpeering.EstablishResponse)
	return resp, ret.Error(1)
}

func (m *mockPeeringServiceClient) PeeringRead(ctx context.Context, in *pbpeering.PeeringReadRequest, opts ...grpc.CallOption) (*pbpeering.PeeringReadResponse, error) {
	ret := m.Called(ctx, in, opts)

	resp := ret.Get(0).(*pbpeering.PeeringReadResponse)
	return resp, ret.Error(1)
}

func (m *mockPeeringServiceClient) PeeringList(ctx context.Context, in *pbpeering.PeeringListRequest, opts ...grpc.CallOption) (*pbpeering.PeeringListResponse, error) {
	ret := m.Called(ctx, in, opts)

	resp := ret.Get(0).(*pbpeering.PeeringListResponse)
	return resp, ret.Error(1)
}

func (m *mockPeeringServiceClient) PeeringDelete(ctx context.Context, in *pbpeering.PeeringDeleteRequest, opts ...grpc.CallOption) (*pbpeering.PeeringDeleteResponse, error) {
	ret := m.Called(ctx, in, opts)

	resp := ret.Get(0).(*pbpeering.PeeringDeleteResponse)
	return resp, ret.Error(1)
}

func (m *mockPeeringServiceClient) PeeringWrite(ctx context.Context, in *pbpeering.PeeringWriteRequest, opts ...grpc.CallOption) (*pbpeering.PeeringWriteResponse, error) {
	ret := m.Called(ctx, in, opts)

	resp := ret.Get(0).(*pbpeering.PeeringWriteResponse)
	return resp, ret.Error(1)
}

func (m *mockPeeringServiceClient) TrustBundleListByService(ctx context.Context, in *pbpeering.TrustBundleListByServiceRequest, opts ...grpc.CallOption) (*pbpeering.TrustBundleListByServiceResponse, error) {
	ret := m.Called(ctx, in, opts)

	resp := ret.Get(0).(*pbpeering.TrustBundleListByServiceResponse)
	return resp, ret.Error(1)
}

func (m *mockPeeringServiceClient) TrustBundleRead(ctx context.Context, in *pbpeering.TrustBundleReadRequest, opts ...grpc.CallOption) (*pbpeering.TrustBundleReadResponse, error) {
	ret := m.Called(ctx, in, opts)

	resp := ret.Get(0).(*pbpeering.TrustBundleReadResponse)
	return resp, ret.Error(1)
}

func TestHTTP_Peering_Read_Partitioned(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	a := NewTestAgent(t, "")

	testrpc.WaitForTestAgent(t, a.RPC, "dc1")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Insert peerings directly to state store.
	// Note that the state store holds reference to the underlying
	// variables; do not modify them after writing.
	foo := &pbpeering.PeeringWriteRequest{
		Peering: &pbpeering.Peering{
			Name:                "foo",
			Partition:           "default",
			State:               pbpeering.PeeringState_ESTABLISHING,
			PeerCAPems:          nil,
			PeerServerName:      "fooservername",
			PeerServerAddresses: []string{"addr1"},
		},
	}
	_, err := a.rpcClientPeering.PeeringWrite(ctx, foo)
	require.NoError(t, err)
	bar := &pbpeering.PeeringWriteRequest{
		Peering: &pbpeering.Peering{
			Name:                "bar",
			Partition:           "part1",
			State:               pbpeering.PeeringState_ACTIVE,
			PeerCAPems:          nil,
			PeerServerName:      "barpart1servername",
			PeerServerAddresses: []string{"addr1"},
		},
	}
	_, err = a.rpcClientPeering.PeeringWrite(ctx, bar)
	require.NoError(t, err)

	t.Run("infer default partition", func(t *testing.T) {
		req, err := http.NewRequest("GET", "/v1/peering/foo", nil)
		require.NoError(t, err)
		resp := httptest.NewRecorder()
		a.srv.h.ServeHTTP(resp, req)
		require.Equal(t, http.StatusOK, resp.Code)

		// TODO(peering): replace with API types
		var apiResp api.Peering
		require.NoError(t, json.NewDecoder(resp.Body).Decode(&apiResp))

		require.Equal(t, foo.Peering.Name, apiResp.Name)
		require.Equal(t, foo.Peering.Partition, apiResp.Partition)
	})

	t.Run("read bar from part1", func(t *testing.T) {
		req, err := http.NewRequest("GET", "/v1/peering/bar?partition=part1", nil)
		require.NoError(t, err)
		resp := httptest.NewRecorder()
		a.srv.h.ServeHTTP(resp, req)
		require.Equal(t, http.StatusOK, resp.Code)

		var apiResp api.Peering
		require.NoError(t, json.NewDecoder(resp.Body).Decode(&apiResp))

		require.Equal(t, bar.Peering.Name, apiResp.Name)
		require.Equal(t, bar.Peering.Partition, apiResp.Partition)
	})

	t.Run("foo in part1 not found", func(t *testing.T) {
		req, err := http.NewRequest("GET", "/v1/peering/foo?partition=part1", nil)
		require.NoError(t, err)
		resp := httptest.NewRecorder()
		a.srv.h.ServeHTTP(resp, req)
		require.Equal(t, http.StatusNotFound, resp.Code)
	})
}

func TestHTTP_Peering_Delete_Partitioned(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	a := NewTestAgent(t, "")

	testrpc.WaitForTestAgent(t, a.RPC, "dc1")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Insert peerings directly to state store.
	// Note that the state store holds reference to the underlying
	// variables; do not modify them after writing.
	foo := &pbpeering.PeeringWriteRequest{
		Peering: &pbpeering.Peering{
			Name:                "foo",
			Partition:           "default",
			State:               pbpeering.PeeringState_ESTABLISHING,
			PeerCAPems:          nil,
			PeerServerName:      "fooservername",
			PeerServerAddresses: []string{"addr1"},
		},
	}
	_, err := a.rpcClientPeering.PeeringWrite(ctx, foo)
	require.NoError(t, err)
	bar := &pbpeering.PeeringWriteRequest{
		Peering: &pbpeering.Peering{
			Name:                "bar",
			Partition:           "part1",
			State:               pbpeering.PeeringState_ACTIVE,
			PeerCAPems:          nil,
			PeerServerName:      "barpart1servername",
			PeerServerAddresses: []string{"addr1"},
		},
	}
	_, err = a.rpcClientPeering.PeeringWrite(ctx, bar)
	require.NoError(t, err)

	t.Run("delete token but infer default partition", func(t *testing.T) {
		req, err := http.NewRequest("DELETE", "/v1/peering/foo", nil)
		require.NoError(t, err)
		resp := httptest.NewRecorder()
		a.srv.h.ServeHTTP(resp, req)
		require.Equal(t, http.StatusOK, resp.Code)

		retry.Run(t, func(r *retry.R) {
			req2, err := http.NewRequest("GET", "/v1/peering/foo", nil)
			require.NoError(r, err)
			resp2 := httptest.NewRecorder()
			a.srv.h.ServeHTTP(resp2, req2)
			require.Equal(r, http.StatusNotFound, resp2.Code)
		})
	})

	t.Run("delete bar from part1", func(t *testing.T) {
		req, err := http.NewRequest("DELETE", "/v1/peering/bar?partition=part1", nil)
		require.NoError(t, err)
		resp := httptest.NewRecorder()
		a.srv.h.ServeHTTP(resp, req)
		require.Equal(t, http.StatusOK, resp.Code)

		retry.Run(t, func(r *retry.R) {
			req2, err := http.NewRequest("GET", "/v1/peering/bar?partition=part1", nil)
			require.NoError(r, err)
			resp2 := httptest.NewRecorder()
			a.srv.h.ServeHTTP(resp2, req2)
			require.Equal(r, http.StatusNotFound, resp2.Code)
		})
	})
}

func TestHTTP_Peering_List_Partitioned(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	a := NewTestAgent(t, "")

	testrpc.WaitForTestAgent(t, a.RPC, "dc1")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Insert peerings directly to state store.
	// Note that the state store holds reference to the underlying
	// variables; do not modify them after writing.
	foo := &pbpeering.PeeringWriteRequest{
		Peering: &pbpeering.Peering{
			Name:                "foo",
			Partition:           "default",
			State:               pbpeering.PeeringState_ESTABLISHING,
			PeerCAPems:          nil,
			PeerServerName:      "fooservername",
			PeerServerAddresses: []string{"addr1"},
		},
	}
	_, err := a.rpcClientPeering.PeeringWrite(ctx, foo)
	require.NoError(t, err)
	foopart1 := &pbpeering.PeeringWriteRequest{
		Peering: &pbpeering.Peering{
			Name:                "foo",
			Partition:           "part1",
			State:               pbpeering.PeeringState_ESTABLISHING,
			PeerCAPems:          nil,
			PeerServerName:      "fooservername",
			PeerServerAddresses: []string{"addr1"},
		},
	}
	_, err = a.rpcClientPeering.PeeringWrite(ctx, foopart1)
	require.NoError(t, err)
	bar := &pbpeering.PeeringWriteRequest{
		Peering: &pbpeering.Peering{
			Name:                "bar",
			Partition:           "part1",
			State:               pbpeering.PeeringState_ACTIVE,
			PeerCAPems:          nil,
			PeerServerName:      "barpart1servername",
			PeerServerAddresses: []string{"addr1"},
		},
	}
	_, err = a.rpcClientPeering.PeeringWrite(ctx, bar)
	require.NoError(t, err)

	t.Run("default should get 1 result", func(t *testing.T) {
		req, err := http.NewRequest("GET", "/v1/peerings", nil)
		require.NoError(t, err)
		resp := httptest.NewRecorder()
		a.srv.h.ServeHTTP(resp, req)
		require.Equal(t, http.StatusOK, resp.Code)

		var apiResp []*api.Peering
		require.NoError(t, json.NewDecoder(resp.Body).Decode(&apiResp))

		require.Len(t, apiResp, 1)
	})

	t.Run("part1 should get 2 results", func(t *testing.T) {
		req, err := http.NewRequest("GET", "/v1/peerings?partition=part1", nil)
		require.NoError(t, err)
		resp := httptest.NewRecorder()
		a.srv.h.ServeHTTP(resp, req)
		require.Equal(t, http.StatusOK, resp.Code)

		var apiResp []*api.Peering
		require.NoError(t, json.NewDecoder(resp.Body).Decode(&apiResp))

		require.Len(t, apiResp, 2)
	})

	t.Run("part2 should get no results", func(t *testing.T) {
		req, err := http.NewRequest("GET", "/v1/peerings?partition=part2", nil)
		require.NoError(t, err)
		resp := httptest.NewRecorder()
		a.srv.h.ServeHTTP(resp, req)
		require.Equal(t, http.StatusOK, resp.Code)

		var apiResp []*api.Peering
		require.NoError(t, json.NewDecoder(resp.Body).Decode(&apiResp))

		require.Len(t, apiResp, 0)
	})
}

func TestHTTP_Peering_Establish_Partitions(t *testing.T) {
	tok := structs.PeeringToken{
		CA:              []string{validCA},
		ServerName:      "server.dc1.consul",
		ServerAddresses: []string{fmt.Sprintf("1.2.3.4:%d", 443)},
		PeerID:          "a0affd3e-f1c8-4bb9-9168-90fd902c441d",
	}
	tokenJSON, _ := json.Marshal(&tok)
	tokenB64 := base64.StdEncoding.EncodeToString(tokenJSON)

	expected := &pbpeering.EstablishRequest{
		PeerName:     "cluster2",
		PeeringToken: tokenB64,
		Partition:    "foo",
	}

	runTest := func(t *testing.T, req *http.Request) {
		t.Helper()
		var m mockPeeringServiceClient
		m.On("Establish", mock.Anything, expected, mock.Anything).
			Return(new(pbpeering.EstablishResponse), nil).
			Once()

		handlers := HTTPHandlers{
			agent: &Agent{
				rpcClientPeering: &m,
				config: &config.RuntimeConfig{
					Datacenter: "dc1",
				},
				tokens: &token.Store{},
			},
		}

		resp, err := handlers.PeeringEstablish(nil, req)
		require.NoError(t, err)
		require.NotNil(t, resp)

		m.AssertExpectations(t)
	}

	t.Run("body", func(t *testing.T) {
		body := &api.PeeringEstablishRequest{
			PeerName:     "cluster2",
			PeeringToken: tokenB64,
			Partition:    "foo",
		}

		bodyBytes, err := json.Marshal(body)
		require.NoError(t, err)

		req, err := http.NewRequest("POST", "/v1/peering/establish", bytes.NewReader(bodyBytes))
		require.NoError(t, err)

		runTest(t, req)
	})

	t.Run("query-param", func(t *testing.T) {
		body := &api.PeeringEstablishRequest{
			PeerName:     "cluster2",
			PeeringToken: tokenB64,
		}

		bodyBytes, err := json.Marshal(body)
		require.NoError(t, err)

		req, err := http.NewRequest("POST", "/v1/peering/establish?partition=foo", bytes.NewReader(bodyBytes))
		require.NoError(t, err)

		runTest(t, req)
	})

	t.Run("header", func(t *testing.T) {
		body := &api.PeeringEstablishRequest{
			PeerName:     "cluster2",
			PeeringToken: tokenB64,
		}

		bodyBytes, err := json.Marshal(body)
		require.NoError(t, err)

		req, err := http.NewRequest("POST", "/v1/peering/establish", bytes.NewReader(bodyBytes))
		require.NoError(t, err)
		req.Header.Add("X-Consul-Partition", "foo")

		runTest(t, req)
	})

	t.Run("body-precedence", func(t *testing.T) {
		body := &api.PeeringEstablishRequest{
			PeerName:     "cluster2",
			PeeringToken: tokenB64,
			Partition:    "foo",
		}

		bodyBytes, err := json.Marshal(body)
		require.NoError(t, err)

		req, err := http.NewRequest("POST", "/v1/peering/establish?partition=bar", bytes.NewReader(bodyBytes))
		require.NoError(t, err)

		runTest(t, req)
	})
}
