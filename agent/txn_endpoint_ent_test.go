//go:build consulent
// +build consulent

package agent

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/config"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/api"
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
		&api.TxnOp{
			KV: &api.KVTxnOp{
				Verb:      api.KVGet,
				Key:       "test-2",
				Namespace: "foo",
				Partition: "alpha",
			},
		},
		&api.TxnOp{
			Service: &api.ServiceTxnOp{
				Verb: api.ServiceGet,
				Node: "test-2",
				Service: api.AgentService{
					Service:   "web-2",
					Namespace: "bar",
					Partition: "beta",
				},
			},
		},
		&api.TxnOp{
			Check: &api.CheckTxnOp{
				Verb: api.CheckGet,
				Check: api.HealthCheck{
					Node:        "test-2",
					CheckID:     "bazcheck",
					Name:        "bazcheck",
					ServiceID:   "baz-svc",
					ServiceName: "baz-svc",
					Namespace:   "baz",
					Partition:   "gamma",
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
	converted, _, err := srv.convertOps(resp, req)
	require.Nil(t, err)

	expected := structs.TxnOps{
		&structs.TxnOp{
			KV: &structs.TxnKVOp{
				Verb: api.KVGet,
				DirEnt: structs.DirEntry{
					Key: "test",
					EnterpriseMeta: acl.EnterpriseMeta{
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
					EnterpriseMeta: acl.EnterpriseMeta{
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
					EnterpriseMeta: acl.EnterpriseMeta{
						Namespace: "baz",
					},
				},
			},
		},
		&structs.TxnOp{
			KV: &structs.TxnKVOp{
				Verb: api.KVGet,
				DirEnt: structs.DirEntry{
					Key: "test-2",
					EnterpriseMeta: acl.EnterpriseMeta{
						Partition: "alpha",
						Namespace: "foo",
					},
				},
			},
		},
		&structs.TxnOp{
			Service: &structs.TxnServiceOp{
				Verb: api.ServiceGet,
				Node: "test-2",
				Service: structs.NodeService{
					Service: "web-2",
					Weights: &structs.Weights{},
					EnterpriseMeta: acl.EnterpriseMeta{
						Partition: "beta",
						Namespace: "bar",
					},
				},
			},
		},
		&structs.TxnOp{
			Check: &structs.TxnCheckOp{
				Verb: api.CheckGet,
				Check: structs.HealthCheck{
					Node:        "test-2",
					CheckID:     "bazcheck",
					Name:        "bazcheck",
					ServiceID:   "baz-svc",
					ServiceName: "baz-svc",
					EnterpriseMeta: acl.EnterpriseMeta{
						Partition: "gamma",
						Namespace: "baz",
					},
				},
			},
		},
	}

	require.Equal(t, expected, converted)
}
