// +build consulent

package agent

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hashicorp/consul/agent/config"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/proto/pbpartition"
	"github.com/stretchr/testify/require"
)

// The only thing namespace specific in the Txn API is how the API
// types get converted to the internal types. This test is limited to ensuring that
// namespaces in the API request are preserved.
func TestTxnEndpoint_convertOps_Namespaced(t *testing.T) {
	t.Parallel()

	ops := api.TxnOps{
		&api.TxnOp{
			KV: &api.KVTxnOp{
				Verb:      api.KVGet,
				Key:       "test",
				Namespace: "foo",
			},
		},
		&api.TxnOp{
			Service: &api.ServiceTxnOp{
				Verb: api.ServiceGet,
				Node: "test",
				Service: api.AgentService{
					Service:   "web",
					Namespace: "bar",
				},
			},
		},
		&api.TxnOp{
			Check: &api.CheckTxnOp{
				Verb: api.CheckGet,
				Check: api.HealthCheck{
					Node:        "test",
					CheckID:     "bazcheck",
					Name:        "bazcheck",
					ServiceID:   "baz-svc",
					ServiceName: "baz-svc",
					Namespace:   "baz",
				},
			},
		},
	}

	req, err := http.NewRequest("PUT", "/v1/txn", jsonBody(ops))
	require.NoError(t, err)
	resp := httptest.NewRecorder()

	// this is just enough of the agent for calling convertOps which really
	// only uses the config
	cfg := config.RuntimeConfig{
		KVMaxValueSize: 12345678,
		Datacenter:     "dc1",
	}
	srv := HTTPHandlers{agent: &Agent{config: &cfg}}
	converted, _, ok := srv.convertOps(resp, req)
	require.True(t, ok)

	expected := structs.TxnOps{
		&structs.TxnOp{
			KV: &structs.TxnKVOp{
				Verb: api.KVGet,
				DirEnt: structs.DirEntry{
					Key: "test",
					EnterpriseMeta: structs.EnterpriseMeta{
						Partition: pbpartition.DefaultName,
						Namespace: "foo",
					},
				},
			},
		},
		&structs.TxnOp{
			Service: &structs.TxnServiceOp{
				Verb: api.ServiceGet,
				Node: "test",
				Service: structs.NodeService{
					Service: "web",
					Weights: &structs.Weights{},
					EnterpriseMeta: structs.EnterpriseMeta{
						Partition: pbpartition.DefaultName,
						Namespace: "bar",
					},
				},
			},
		},
		&structs.TxnOp{
			Check: &structs.TxnCheckOp{
				Verb: api.CheckGet,
				Check: structs.HealthCheck{
					Node:        "test",
					CheckID:     "bazcheck",
					Name:        "bazcheck",
					ServiceID:   "baz-svc",
					ServiceName: "baz-svc",
					EnterpriseMeta: structs.EnterpriseMeta{
						Partition: pbpartition.DefaultName,
						Namespace: "baz",
					},
				},
			},
		},
	}

	require.Equal(t, expected, converted)
}
