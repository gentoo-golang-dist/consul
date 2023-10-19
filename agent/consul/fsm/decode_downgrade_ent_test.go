//go:build consulent
// +build consulent

package fsm

import (
	"fmt"
	"testing"
	"time"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/consul/state"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/proto/private/pbpeering"
	"github.com/hashicorp/consul/types"
	"github.com/stretchr/testify/require"
)

func Test_decodeRegistration(t *testing.T) {
	cases := map[string]struct {
		partition       string
		namespace       string
		tenantedDataErr error
		service         *structs.NodeService
		decodedService  *structs.NodeService
		check           *structs.HealthCheck
		decodedCheck    *structs.HealthCheck
		checks          structs.HealthChecks
		decodedChecks   structs.HealthChecks
	}{
		"default-namespace-partition": {
			partition:       "default",
			namespace:       "default",
			tenantedDataErr: nil,
			service: &structs.NodeService{
				ID:             "123",
				EnterpriseMeta: *acl.DefaultEnterpriseMeta(),
			},
			decodedService: &structs.NodeService{
				ID: "123",
			},
			check: &structs.HealthCheck{
				CheckID:        "122",
				EnterpriseMeta: *acl.DefaultEnterpriseMeta(),
			},
			decodedCheck: &structs.HealthCheck{
				CheckID: "122",
			},
			checks: structs.HealthChecks{{
				CheckID:        "123",
				EnterpriseMeta: *acl.DefaultEnterpriseMeta(),
			}},
			decodedChecks: structs.HealthChecks{{
				CheckID: "123",
			}},
		},
		"non-default-partition": {
			partition:       "dev",
			namespace:       "default",
			tenantedDataErr: ErrDroppingTenantedReq,
		},
		"non-default-partition-service": {
			partition:       "default",
			namespace:       "default",
			tenantedDataErr: nil,
			service: &structs.NodeService{
				ID: "123",
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: "dev",
					Partition: "default",
				},
			},
			check: &structs.HealthCheck{
				CheckID:        "122",
				EnterpriseMeta: *acl.DefaultEnterpriseMeta(),
			},
			decodedCheck: &structs.HealthCheck{
				CheckID: "122",
			},
			checks: structs.HealthChecks{{
				CheckID:        "123",
				EnterpriseMeta: *acl.DefaultEnterpriseMeta(),
			}},
			decodedChecks: structs.HealthChecks{{
				CheckID: "123",
			}},
		},
		"non-default-partition-check": {
			partition:       "default",
			namespace:       "default",
			tenantedDataErr: nil,
			service: &structs.NodeService{
				ID:       "123",
				PeerName: "test",
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: "dev",
					Partition: "default",
				},
			},
			check: &structs.HealthCheck{
				CheckID:     "122",
				ServiceID:   "123",
				ServiceName: "test",
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: "dev",
					Partition: "default",
				},
			},
			checks: structs.HealthChecks{{
				CheckID:        "123",
				EnterpriseMeta: *acl.DefaultEnterpriseMeta(),
			}},
			decodedChecks: structs.HealthChecks{{
				CheckID: "123",
			}},
		},
		"non-default-partition-checks": {
			partition:       "default",
			namespace:       "default",
			tenantedDataErr: nil,
			service: &structs.NodeService{
				ID:       "123",
				PeerName: "test",
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: "dev",
					Partition: "default",
				},
			},
			check: &structs.HealthCheck{
				CheckID:        "122",
				EnterpriseMeta: *acl.DefaultEnterpriseMeta(),
			},
			decodedCheck: &structs.HealthCheck{
				CheckID: "122",
			},
			checks: structs.HealthChecks{{
				CheckID:     "123",
				ServiceID:   "123",
				ServiceName: "test",
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: "dev",
					Partition: "default",
				},
			}},
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			regReq := structs.RegisterRequest{
				Datacenter: "dc1",
				Node:       "foo",
				Address:    "127.0.0.1",
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: c.namespace,
					Partition: c.partition,
				},
				Service: c.service,
				Check:   c.check,
				Checks:  c.checks,
			}
			buf, err := structs.Encode(structs.RegisterRequestType, regReq)
			require.NoError(t, err)
			var req structs.RegisterRequest
			errx := decodeRegistration(buf[1:], &req)
			require.Equal(t, c.tenantedDataErr, errx)
			require.Equal(t, c.decodedService, req.Service)
			require.Equal(t, c.decodedCheck, req.Check)
			require.Equal(t, c.decodedChecks, req.Checks)
		})
	}
}

func Test_decodeDeregistration(t *testing.T) {
	cases := map[string]struct {
		deregReq        structs.DeregisterRequest
		decodedReq      structs.DeregisterRequest
		tenantedDataErr error
	}{
		"non-default-partition": {
			deregReq: structs.DeregisterRequest{
				Datacenter: "dc1",
				Node:       "foo",
				ServiceID:  "db",
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: "default",
					Partition: "dev",
				},
			},
			decodedReq:      structs.DeregisterRequest{},
			tenantedDataErr: ErrDroppingTenantedReq,
		},
		"non-default-namespace": {
			deregReq: structs.DeregisterRequest{
				Datacenter: "dc1",
				Node:       "foo",
				ServiceID:  "db",
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: "dev",
					Partition: "default",
				},
			},
			decodedReq:      structs.DeregisterRequest{},
			tenantedDataErr: ErrDroppingTenantedReq,
		},
		"default-partition": {
			deregReq: structs.DeregisterRequest{
				Datacenter: "dc1",
				Node:       "foo",
				ServiceID:  "db",
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: "default",
					Partition: "default",
				},
			},
			decodedReq: structs.DeregisterRequest{
				Datacenter: "dc1",
				Node:       "foo",
				ServiceID:  "db",
			},
			tenantedDataErr: nil,
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			buf, err := structs.Encode(structs.DeregisterRequestType, c.deregReq)
			require.NoError(t, err)
			var req structs.DeregisterRequest
			errx := decodeDeregistration(buf[1:], &req)
			require.Equal(t, c.tenantedDataErr, errx)
			require.Equal(t, c.decodedReq, req)
		})
	}
}

func Test_decodeKvs(t *testing.T) {
	cases := map[string]struct {
		kvsReq          structs.KVSRequest
		decodedReq      structs.KVSRequest
		tenantedDataErr error
	}{
		"non-default-partition": {
			kvsReq: structs.KVSRequest{
				Datacenter: "dc1",
				Op:         api.KVSet,
				DirEnt: structs.DirEntry{
					Key:   "/test/path",
					Flags: 0,
					Value: []byte("test"),
					EnterpriseMeta: acl.EnterpriseMeta{
						Namespace: "default",
						Partition: "dev",
					},
				},
			},
			decodedReq:      structs.KVSRequest{},
			tenantedDataErr: ErrDroppingTenantedReq,
		},
		"non-default-namespace": {
			kvsReq: structs.KVSRequest{
				Datacenter: "dc1",
				Op:         api.KVSet,
				DirEnt: structs.DirEntry{
					Key:   "/test/path",
					Flags: 0,
					Value: []byte("test"),
					EnterpriseMeta: acl.EnterpriseMeta{
						Namespace: "dev",
						Partition: "default",
					},
				},
			},
			decodedReq:      structs.KVSRequest{},
			tenantedDataErr: ErrDroppingTenantedReq,
		},
		"default-partition": {
			kvsReq: structs.KVSRequest{
				Datacenter: "dc1",
				Op:         api.KVSet,
				DirEnt: structs.DirEntry{
					Key:   "/test/path",
					Flags: 0,
					Value: []byte("test"),
					EnterpriseMeta: acl.EnterpriseMeta{
						Namespace: "default",
						Partition: "default",
					},
				},
			},
			decodedReq: structs.KVSRequest{
				Datacenter: "dc1",
				Op:         api.KVSet,
				DirEnt: structs.DirEntry{
					Key:   "/test/path",
					Flags: 0,
					Value: []byte("test"),
				},
			},
			tenantedDataErr: nil,
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			buf, err := structs.Encode(structs.KVSRequestType, c.kvsReq)
			require.NoError(t, err)
			var req structs.KVSRequest
			errx := decodeKVS(buf[1:], &req)
			require.Equal(t, c.tenantedDataErr, errx)
			require.Equal(t, c.decodedReq, req)
		})
	}
}

func Test_decodeSession(t *testing.T) {
	cases := map[string]struct {
		sessionReq        structs.SessionRequest
		decodedsessionReq structs.SessionRequest
		tenantedDataErr   error
	}{
		"non-default-partition": {
			sessionReq: structs.SessionRequest{
				Datacenter: "dc1",
				Op:         structs.SessionCreate,
				Session: structs.Session{
					ID:     "1",
					Node:   "foo",
					Checks: []types.CheckID{"web"},
					EnterpriseMeta: acl.EnterpriseMeta{
						Namespace: "default",
						Partition: "dev",
					},
					ServiceChecks: []structs.ServiceCheck{{
						ID:        "124",
						Namespace: "default",
					}, {
						ID:        "125",
						Namespace: "dev",
					}},
				},
			},
			decodedsessionReq: structs.SessionRequest{},
			tenantedDataErr:   ErrDroppingTenantedReq,
		},
		"non-default-namespace": {
			sessionReq: structs.SessionRequest{
				Datacenter: "dc1",
				Op:         structs.SessionCreate,
				Session: structs.Session{
					ID:     "2",
					Node:   "foo",
					Checks: []types.CheckID{"web"},
					EnterpriseMeta: acl.EnterpriseMeta{
						Namespace: "dev",
						Partition: "default",
					},
					ServiceChecks: []structs.ServiceCheck{{
						ID:        "124",
						Namespace: "default",
					}, {
						ID:        "125",
						Namespace: "dev",
					}},
				},
			},
			decodedsessionReq: structs.SessionRequest{},
			tenantedDataErr:   ErrDroppingTenantedReq,
		},
		"default-partition": {
			sessionReq: structs.SessionRequest{
				Datacenter: "dc1",
				Op:         structs.SessionCreate,
				Session: structs.Session{
					ID:     "3",
					Node:   "foo",
					Checks: []types.CheckID{"web"},
					EnterpriseMeta: acl.EnterpriseMeta{
						Namespace: "default",
						Partition: "default",
					},
					ServiceChecks: []structs.ServiceCheck{{
						ID:        "124",
						Namespace: "default",
					}, {
						ID:        "125",
						Namespace: "dev",
					}},
				},
			},
			decodedsessionReq: structs.SessionRequest{
				Datacenter: "dc1",
				Op:         structs.SessionCreate,
				Session: structs.Session{
					ID:     "3",
					Node:   "foo",
					Checks: []types.CheckID{"web"},
					ServiceChecks: []structs.ServiceCheck{{
						ID:        "124",
						Namespace: "default",
					}},
				},
			},
			tenantedDataErr: nil,
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			buf, err := structs.Encode(structs.SessionRequestType, c.sessionReq)
			require.NoError(t, err)
			var req structs.SessionRequest
			errx := decodeSession(buf[1:], &req)
			require.Equal(t, c.tenantedDataErr, errx)
			require.Equal(t, c.decodedsessionReq, req)
		})
	}
}

func Test_decodePreparedQuery(t *testing.T) {
	cases := map[string]struct {
		pqReq           structs.PreparedQueryRequest
		decodedpqReq    structs.PreparedQueryRequest
		tenantedDataErr error
	}{
		"non-default-partition": {
			pqReq: structs.PreparedQueryRequest{
				Op: structs.PreparedQueryCreate,
				Query: &structs.PreparedQuery{
					ID: "1",
					Service: structs.ServiceQuery{
						Service: "web",
						EnterpriseMeta: acl.EnterpriseMeta{
							Namespace: "default",
							Partition: "dev",
						},
					},
				},
			},
			decodedpqReq:    structs.PreparedQueryRequest{},
			tenantedDataErr: ErrDroppingTenantedReq,
		},
		"non-default-namespace": {
			pqReq: structs.PreparedQueryRequest{
				Op: structs.PreparedQueryCreate,
				Query: &structs.PreparedQuery{
					ID: "2",
					Service: structs.ServiceQuery{
						Service: "web",
						EnterpriseMeta: acl.EnterpriseMeta{
							Namespace: "dev",
							Partition: "default",
						},
					},
				},
			},
			decodedpqReq:    structs.PreparedQueryRequest{},
			tenantedDataErr: ErrDroppingTenantedReq,
		},
		"default-partition": {
			pqReq: structs.PreparedQueryRequest{
				Op: structs.PreparedQueryCreate,
				Query: &structs.PreparedQuery{
					ID: "3",
					Service: structs.ServiceQuery{
						Service: "web",
						EnterpriseMeta: acl.EnterpriseMeta{
							Namespace: "default",
							Partition: "default",
						},
					},
				},
			},
			decodedpqReq: structs.PreparedQueryRequest{
				Op: structs.PreparedQueryCreate,
				Query: &structs.PreparedQuery{
					ID: "3",
					Service: structs.ServiceQuery{
						Service: "web",
					},
				},
			},
			tenantedDataErr: nil,
		},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			buf, err := structs.Encode(structs.PreparedQueryRequestType, c.pqReq)
			require.NoError(t, err)
			var req structs.PreparedQueryRequest
			errx := decodePreparedQuery(buf[1:], &req)
			require.Equal(t, c.tenantedDataErr, errx)
			require.Equal(t, c.decodedpqReq, req)
		})
	}
}

func Test_decodeTxn(t *testing.T) {
	cases := map[string]struct {
		partition       string
		namespace       string
		tenantedDataErr error
	}{
		"non-default-partition": {
			partition: "dev",
			namespace: "default",
		},
		"non-default-namespace": {
			partition: "default",
			namespace: "dev",
		},
		"default-partition": {
			partition: "default",
			namespace: "default",
		},
	}
	testOps := map[string]func(string, string) (structs.TxnOps, structs.TxnOps){
		"kvop": func(namespace string, partition string) (structs.TxnOps, structs.TxnOps) {
			var decodedTxnOp structs.TxnOps
			if !IsEnterpriseData(namespace, partition) {
				decodedTxnOp = structs.TxnOps{
					{
						KV: &structs.TxnKVOp{
							Verb: api.KVSet,
							DirEnt: structs.DirEntry{
								Key:   "/test/path",
								Flags: 0,
								Value: []byte("test"),
							},
						},
					},
				}
			}
			return structs.TxnOps{
				{
					KV: &structs.TxnKVOp{
						Verb: api.KVSet,
						DirEnt: structs.DirEntry{
							Key:   "/test/path",
							Flags: 0,
							Value: []byte("test"),
							EnterpriseMeta: acl.EnterpriseMeta{
								Namespace: namespace,
								Partition: partition,
							},
						},
					},
				},
			}, decodedTxnOp
		},
		"serviceop": func(namespace string, partition string) (structs.TxnOps, structs.TxnOps) {
			var decodedTxnOp structs.TxnOps
			if !IsEnterpriseData(namespace, partition) {
				decodedTxnOp = structs.TxnOps{
					{
						Service: &structs.TxnServiceOp{
							Verb: api.ServiceSet,
							Node: "node1",
							Service: structs.NodeService{
								ID: "svc5",
							},
						},
					},
				}
			}
			return structs.TxnOps{
				{
					Service: &structs.TxnServiceOp{
						Verb: api.ServiceSet,
						Node: "node1",
						Service: structs.NodeService{
							ID: "svc5",
							EnterpriseMeta: acl.EnterpriseMeta{
								Namespace: namespace,
								Partition: partition,
							},
						},
					},
				},
			}, decodedTxnOp
		},
		"checkop": func(namespace string, partition string) (structs.TxnOps, structs.TxnOps) {
			var decodedTxnOp structs.TxnOps
			if !IsEnterpriseData(namespace, partition) {
				decodedTxnOp = structs.TxnOps{
					{
						Check: &structs.TxnCheckOp{
							Verb:  api.CheckSet,
							Check: structs.HealthCheck{Node: "node1", CheckID: "check5", Status: "passing"},
						},
					},
				}
			}
			return structs.TxnOps{
				{
					Check: &structs.TxnCheckOp{
						Verb: api.CheckSet,
						Check: structs.HealthCheck{
							Node:    "node1",
							CheckID: "check5",
							Status:  "passing",
							EnterpriseMeta: acl.EnterpriseMeta{
								Namespace: namespace,
								Partition: partition,
							},
						},
					},
				},
			}, decodedTxnOp
		},
		"sessionop": func(namespace string, partition string) (structs.TxnOps, structs.TxnOps) {
			var decodedTxnOp structs.TxnOps
			if !IsEnterpriseData(namespace, partition) {
				decodedTxnOp = structs.TxnOps{
					{
						Session: &structs.TxnSessionOp{
							Verb: api.SessionDelete,
							Session: structs.Session{
								ID:   "123",
								Name: "test",
								Node: "node1",
								ServiceChecks: []structs.ServiceCheck{{
									ID:        "124",
									Namespace: "default",
								}},
							},
						},
					},
				}
			}
			return structs.TxnOps{
				{
					Session: &structs.TxnSessionOp{
						Verb: api.SessionDelete,
						Session: structs.Session{
							ID:   "123",
							Name: "test",
							Node: "node1",
							ServiceChecks: []structs.ServiceCheck{{
								ID:        "124",
								Namespace: "default",
							}, {
								ID:        "125",
								Namespace: "dev",
							}},
							EnterpriseMeta: acl.EnterpriseMeta{
								Namespace: namespace,
								Partition: partition,
							},
						},
					},
				},
			}, decodedTxnOp
		},
	}
	for name, c := range cases {
		for op, f := range testOps {
			t.Run(fmt.Sprintf("%s-%s", op, name), func(t *testing.T) {
				txnOp, decodedTxnOp := f(c.namespace, c.partition)
				pqReq := structs.TxnRequest{
					Datacenter: "dc1",
					Ops:        txnOp,
				}
				buf, err := structs.Encode(structs.TxnRequestType, pqReq)
				require.NoError(t, err)
				var req structs.TxnRequest
				errx := decodeTxn(buf[1:], &req)
				require.NoError(t, errx)
				require.Equal(t, decodedTxnOp, req.Ops)
			})
		}
	}
}

func Test_decodeACLTokenBatchSet(t *testing.T) {
	tokenReq := structs.ACLTokenBatchSetRequest{
		Tokens: structs.ACLTokens{
			{
				SecretID:    "1546546",
				AccessorID:  generateUUID(),
				Description: "default node token",
				Policies:    []structs.ACLTokenPolicyLink{{ID: "57686"}},
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: "default",
					Partition: "dev",
				},
			},
			{
				SecretID:    "2546546",
				AccessorID:  generateUUID(),
				Description: "default node token",
				Policies:    []structs.ACLTokenPolicyLink{{ID: "67686"}},
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: "default",
					Partition: "default",
				},
			},
			{
				SecretID:    "3546546",
				AccessorID:  generateUUID(),
				Description: "default node token",
				Policies:    []structs.ACLTokenPolicyLink{{ID: "77686"}},
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: "dev",
					Partition: "default",
				},
			},
		},
	}
	decodedReq := structs.ACLTokenBatchSetRequest{
		Tokens: structs.ACLTokens{
			{
				SecretID:    "2546546",
				AccessorID:  tokenReq.Tokens[1].AccessorID,
				Description: "default node token",
				Policies:    []structs.ACLTokenPolicyLink{{ID: "67686"}},
			},
		},
	}
	buf, err := structs.Encode(structs.ACLTokenSetRequestType, tokenReq)
	require.NoError(t, err)
	var req structs.ACLTokenBatchSetRequest
	errx := decodeACLTokenBatchSet(buf[1:], &req)
	require.NoError(t, errx)
	require.Equal(t, decodedReq, req)
}

func Test_decodeACLPolicyBatchSet(t *testing.T) {
	policyReq := structs.ACLPolicyBatchSetRequest{
		Policies: structs.ACLPolicies{
			{
				ID:    "568799",
				Name:  "default node policy with east permissions",
				Rules: `partition "east" { node "windows-ME" { policy = "write" } }`,
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: "default",
					Partition: "dev",
				},
			},
			{
				ID:    "668799",
				Name:  "default node policy with east permissions",
				Rules: `partition "east" { node "windows-ME" { policy = "write" } }`,
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: "default",
					Partition: "default",
				},
			},
			{
				ID:    "768799",
				Name:  "default node policy with east permissions",
				Rules: `partition "east" { node "windows-ME" { policy = "write" } }`,
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: "dev",
					Partition: "default",
				},
			},
		},
	}
	decodedReq := structs.ACLPolicyBatchSetRequest{
		Policies: structs.ACLPolicies{
			{
				ID:    "668799",
				Name:  "default node policy with east permissions",
				Rules: `partition "east" { node "windows-ME" { policy = "write" } }`,
			},
		},
	}
	buf, err := structs.Encode(structs.ACLPolicySetRequestType, policyReq)
	require.NoError(t, err)
	var req structs.ACLPolicyBatchSetRequest
	errx := decodeACLPolicyBatchSet(buf[1:], &req)
	require.NoError(t, errx)
	require.Equal(t, decodedReq, req)
}

func Test_decodeACLRoleBatchSet(t *testing.T) {
	roleReq := structs.ACLRoleBatchSetRequest{
		Roles: structs.ACLRoles{
			{
				ID:   "69799",
				Name: "role1",
				Policies: []structs.ACLRolePolicyLink{
					{
						ID: "780",
					},
					{
						ID: "799",
					},
				},
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: "default",
					Partition: "dev",
				},
			},
			{
				ID:   "70980",
				Name: "role2",
				Policies: []structs.ACLRolePolicyLink{
					{
						ID: "979870",
					},
					{
						ID: "u798080",
					},
				},
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: "default",
					Partition: "default",
				},
			},
			{
				ID:   "80980",
				Name: "role3",
				Policies: []structs.ACLRolePolicyLink{
					{
						ID: "479870",
					},
					{
						ID: "v798080",
					},
				},
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: "dev",
					Partition: "default",
				},
			},
		},
	}
	decodedReq := structs.ACLRoleBatchSetRequest{
		Roles: structs.ACLRoles{
			{
				ID:   "70980",
				Name: "role2",
				Policies: []structs.ACLRolePolicyLink{
					{
						ID: "979870",
					},
					{
						ID: "u798080",
					},
				},
			},
		},
	}
	buf, err := structs.Encode(structs.ACLRoleSetRequestType, roleReq)
	require.NoError(t, err)
	var req structs.ACLRoleBatchSetRequest
	errx := decodeACLRoleBatchSet(buf[1:], &req)
	require.NoError(t, errx)
	require.Equal(t, decodedReq, req)
}

func Test_decodeACLBindingRuleBatchSet(t *testing.T) {
	bdReq := structs.ACLBindingRuleBatchSetRequest{
		BindingRules: structs.ACLBindingRules{
			{
				ID: "33t3",

				BindType: "service",
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: "default",
					Partition: "dev",
				},
			},
			{
				ID: "53t3",

				BindType: "service",
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: "default",
					Partition: "default",
				},
			},
			{
				ID: "63t3",

				BindType: "service",
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: "dev",
					Partition: "default",
				},
			},
		},
	}
	decodedReq := structs.ACLBindingRuleBatchSetRequest{
		BindingRules: structs.ACLBindingRules{
			{
				ID: "53t3",

				BindType: "service",
			},
		},
	}
	buf, err := structs.Encode(structs.ACLBindingRuleSetRequestType, bdReq)
	require.NoError(t, err)
	var req structs.ACLBindingRuleBatchSetRequest
	errx := decodeACLBindingRuleBatchSet(buf[1:], &req)
	require.NoError(t, errx)
	require.Equal(t, decodedReq, req)
}

func Test_decodeACLAuthMethodBatchSet(t *testing.T) {
	authReq := structs.ACLAuthMethodBatchSetRequest{
		AuthMethods: structs.ACLAuthMethods{
			{
				Name: "test-1",
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: "default",
					Partition: "dev",
				},
			},
			{
				Name: "test",
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: "default",
					Partition: "default",
				},
			},
			{
				Name: "test-2",
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: "dev",
					Partition: "default",
				},
			},
		},
	}
	decodedReq := structs.ACLAuthMethodBatchSetRequest{
		AuthMethods: structs.ACLAuthMethods{
			{
				Name: "test",
			},
		},
	}
	buf, err := structs.Encode(structs.ACLAuthMethodSetRequestType, authReq)
	require.NoError(t, err)
	var req structs.ACLAuthMethodBatchSetRequest
	errx := decodeACLAuthMethodBatchSet(buf[1:], &req)
	require.NoError(t, errx)
	require.Equal(t, decodedReq, req)
}

func Test_decodeACLAuthMethodBatchDelete(t *testing.T) {
	cases := map[string]struct {
		authReq         structs.ACLAuthMethodBatchDeleteRequest
		decodedAuthReq  structs.ACLAuthMethodBatchDeleteRequest
		tenantedDataErr error
	}{
		"non-default-partition": {
			authReq: structs.ACLAuthMethodBatchDeleteRequest{
				AuthMethodNames: []string{"test"},
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: "default",
					Partition: "dev",
				},
			},
			decodedAuthReq:  structs.ACLAuthMethodBatchDeleteRequest{},
			tenantedDataErr: ErrDroppingTenantedReq,
		},
		"non-default-namespace": {
			authReq: structs.ACLAuthMethodBatchDeleteRequest{
				AuthMethodNames: []string{"test"},
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: "default",
					Partition: "dev",
				},
			},
			decodedAuthReq:  structs.ACLAuthMethodBatchDeleteRequest{},
			tenantedDataErr: ErrDroppingTenantedReq,
		},
		"default-partition": {
			authReq: structs.ACLAuthMethodBatchDeleteRequest{
				AuthMethodNames: []string{"test"},
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: "default",
					Partition: "default",
				},
			},
			decodedAuthReq: structs.ACLAuthMethodBatchDeleteRequest{
				AuthMethodNames: []string{"test"},
			},
			tenantedDataErr: nil,
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			buf, err := structs.Encode(structs.ACLAuthMethodDeleteRequestType, c.authReq)
			require.NoError(t, err)
			var req structs.ACLAuthMethodBatchDeleteRequest
			errx := decodeACLAuthMethodBatchDelete(buf[1:], &req)
			require.Equal(t, c.tenantedDataErr, errx)
			require.Equal(t, c.decodedAuthReq, req)
		})
	}
}

func Test_decodeServiceVirtualIP(t *testing.T) {
	cases := map[string]struct {
		vipReq          state.ServiceVirtualIP
		decodedvipReq   state.ServiceVirtualIP
		tenantedDataErr error
	}{
		"non-default-partition": {
			vipReq: state.ServiceVirtualIP{
				Service: structs.PeeredServiceName{
					ServiceName: structs.ServiceName{
						Name: "test",
						EnterpriseMeta: acl.EnterpriseMeta{
							Namespace: "dev",
							Partition: "default",
						},
					},
				},
				ManualIPs: []string{"192.168.1.1"},
			},
			decodedvipReq:   state.ServiceVirtualIP{},
			tenantedDataErr: ErrDroppingTenantedReq,
		},
		"non-default-namespace": {
			vipReq: state.ServiceVirtualIP{
				Service: structs.PeeredServiceName{
					ServiceName: structs.ServiceName{
						Name: "test",
						EnterpriseMeta: acl.EnterpriseMeta{
							Namespace: "default",
							Partition: "dev",
						},
					},
				},
				ManualIPs: []string{"192.168.1.1"},
			},
			decodedvipReq:   state.ServiceVirtualIP{},
			tenantedDataErr: ErrDroppingTenantedReq,
		},
		"default-partition": {
			vipReq: state.ServiceVirtualIP{
				Service: structs.PeeredServiceName{
					ServiceName: structs.ServiceName{
						Name: "test",
						EnterpriseMeta: acl.EnterpriseMeta{
							Namespace: "default",
							Partition: "default",
						},
					},
				},
				ManualIPs: []string{"192.168.1.1"},
			},
			decodedvipReq: state.ServiceVirtualIP{
				Service: structs.PeeredServiceName{
					ServiceName: structs.ServiceName{
						Name: "test",
					},
				},
				ManualIPs: []string{"192.168.1.1"},
			},
			tenantedDataErr: nil,
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			buf, err := structs.Encode(structs.ServiceVirtualIPRequestType, c.vipReq)
			require.NoError(t, err)
			var req state.ServiceVirtualIP
			errx := decodeServiceVirtualIP(buf[1:], &req)
			require.Equal(t, c.tenantedDataErr, errx)
			require.Equal(t, c.decodedvipReq, req)
		})
	}
}

func Test_decodePeeringWrite(t *testing.T) {
	cases := map[string]struct {
		pwReq           pbpeering.PeeringWriteRequest
		decodedpwReq    pbpeering.PeeringWriteRequest
		partition       string
		tenantedDataErr error
	}{
		"non-default-partition": {
			pwReq: pbpeering.PeeringWriteRequest{
				Peering: &pbpeering.Peering{
					Name:                "foo-1",
					Partition:           "dev",
					State:               pbpeering.PeeringState_ESTABLISHING,
					PeerCAPems:          nil,
					PeerServerName:      "fooservername-1",
					PeerServerAddresses: []string{"addr1"},
				},
			},
			decodedpwReq: pbpeering.PeeringWriteRequest{
				Peering: &pbpeering.Peering{
					Name:                "foo-1",
					Partition:           "dev",
					State:               pbpeering.PeeringState_ESTABLISHING,
					PeerCAPems:          nil,
					PeerServerName:      "fooservername-1",
					PeerServerAddresses: []string{"addr1"},
				},
			},
			tenantedDataErr: ErrDroppingTenantedReq,
		},
		"default-partition": {
			pwReq: pbpeering.PeeringWriteRequest{
				Peering: &pbpeering.Peering{
					Name:                "foo",
					Partition:           "default",
					State:               pbpeering.PeeringState_ESTABLISHING,
					PeerCAPems:          nil,
					PeerServerName:      "fooservername",
					PeerServerAddresses: []string{"addr1"},
				},
			},
			decodedpwReq: pbpeering.PeeringWriteRequest{
				Peering: &pbpeering.Peering{
					Name:                "foo",
					Partition:           "default",
					State:               pbpeering.PeeringState_ESTABLISHING,
					PeerCAPems:          nil,
					PeerServerName:      "fooservername",
					PeerServerAddresses: []string{"addr1"},
				},
			},
			tenantedDataErr: nil,
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			buf, err := structs.EncodeProto(structs.PeeringWriteType, &c.pwReq)
			require.NoError(t, err)
			var req pbpeering.PeeringWriteRequest
			errx := decodePeeringWrite(buf[1:], &req)
			require.Equal(t, c.tenantedDataErr, errx)
			require.Equal(t, c.decodedpwReq.Peering.Name, req.Peering.Name)
			require.Equal(t, c.decodedpwReq.Peering.PeerServerName, req.Peering.PeerServerName)
		})
	}
}

func Test_decodePeeringDelete(t *testing.T) {
	cases := map[string]struct {
		pdReq           pbpeering.PeeringDeleteRequest
		decodedpdReq    pbpeering.PeeringDeleteRequest
		tenantedDataErr error
	}{
		"non-default-partition": {
			pdReq: pbpeering.PeeringDeleteRequest{
				Name:      "foo-1",
				Partition: "dev",
			},
			decodedpdReq: pbpeering.PeeringDeleteRequest{
				Name:      "foo-1",
				Partition: "dev",
			},
			tenantedDataErr: ErrDroppingTenantedReq,
		},
		"default-partition": {
			pdReq: pbpeering.PeeringDeleteRequest{
				Name:      "foo",
				Partition: "default",
			},
			decodedpdReq: pbpeering.PeeringDeleteRequest{
				Name:      "foo",
				Partition: "default",
			},
			tenantedDataErr: nil,
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			buf, err := structs.EncodeProto(structs.PeeringDeleteType, &c.pdReq)
			require.NoError(t, err)
			var req pbpeering.PeeringDeleteRequest
			errx := decodePeeringDelete(buf[1:], &req)
			require.Equal(t, c.tenantedDataErr, errx)
			require.Equal(t, c.decodedpdReq.Name, req.Name)
			require.Equal(t, c.decodedpdReq.Partition, req.Partition)
		})
	}
}

func Test_decodePeeringTrustBundleWrite(t *testing.T) {
	cases := map[string]struct {
		pwReq           pbpeering.PeeringTrustBundleWriteRequest
		decodedpwReq    pbpeering.PeeringTrustBundleWriteRequest
		tenantedDataErr error
	}{
		"non-default-partition": {
			pwReq: pbpeering.PeeringTrustBundleWriteRequest{
				PeeringTrustBundle: &pbpeering.PeeringTrustBundle{
					PeerName:  "foo",
					Partition: "dev",
				},
			},
			decodedpwReq: pbpeering.PeeringTrustBundleWriteRequest{
				PeeringTrustBundle: &pbpeering.PeeringTrustBundle{
					PeerName:  "foo",
					Partition: "dev",
				},
			},
			tenantedDataErr: ErrDroppingTenantedReq,
		},
		"default-partition": {
			pwReq: pbpeering.PeeringTrustBundleWriteRequest{
				PeeringTrustBundle: &pbpeering.PeeringTrustBundle{
					PeerName:  "foo",
					Partition: "default",
				},
			},
			decodedpwReq: pbpeering.PeeringTrustBundleWriteRequest{
				PeeringTrustBundle: &pbpeering.PeeringTrustBundle{
					PeerName:  "foo",
					Partition: "default",
				},
			},
			tenantedDataErr: nil,
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			buf, err := structs.EncodeProto(structs.PeeringTrustBundleWriteType, &c.pwReq)
			require.NoError(t, err)
			var req pbpeering.PeeringTrustBundleWriteRequest
			errx := decodePeeringTrustBundleWrite(buf[1:], &req)
			require.Equal(t, c.tenantedDataErr, errx)
			require.Equal(t, c.decodedpwReq.PeeringTrustBundle.PeerName, req.PeeringTrustBundle.PeerName)
			require.Equal(t, c.decodedpwReq.PeeringTrustBundle.Partition, req.PeeringTrustBundle.Partition)
		})
	}
}

func Test_decodePeeringTrustBundleDelete(t *testing.T) {
	cases := map[string]struct {
		pwReq           pbpeering.PeeringTrustBundleDeleteRequest
		decodedpwReq    pbpeering.PeeringTrustBundleDeleteRequest
		tenantedDataErr error
	}{
		"non-default-partition": {
			pwReq: pbpeering.PeeringTrustBundleDeleteRequest{
				Name:      "foo",
				Partition: "dev",
			},
			decodedpwReq: pbpeering.PeeringTrustBundleDeleteRequest{
				Name:      "foo",
				Partition: "dev",
			},
			tenantedDataErr: ErrDroppingTenantedReq,
		},
		"default-partition": {
			pwReq: pbpeering.PeeringTrustBundleDeleteRequest{
				Name:      "foo",
				Partition: "default",
			},
			decodedpwReq: pbpeering.PeeringTrustBundleDeleteRequest{
				Name:      "foo",
				Partition: "default",
			},
			tenantedDataErr: nil,
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			buf, err := structs.EncodeProto(structs.PeeringTrustBundleDeleteType, &c.pwReq)
			require.NoError(t, err)
			var req pbpeering.PeeringTrustBundleDeleteRequest
			errx := decodePeeringTrustBundleDelete(buf[1:], &req)
			require.Equal(t, c.tenantedDataErr, errx)
			require.Equal(t, c.decodedpwReq.Name, req.Name)
			require.Equal(t, c.decodedpwReq.Partition, req.Partition)
		})
	}
}

// Test_decodeConfigEntryOperation tests for the top level tenated fields
func Test_decodeConfigEntryOperation(t *testing.T) {
	cases := map[string]struct {
		partition       string
		namespace       string
		tenantedDataErr error
	}{
		"non-default-partition": {
			partition:       "dev",
			namespace:       "default",
			tenantedDataErr: ErrDroppingTenantedReq,
		},
		"non-default-namespace": {
			partition:       "default",
			namespace:       "dev",
			tenantedDataErr: ErrDroppingTenantedReq,
		},
		"default-partition": {
			partition:       "default",
			namespace:       "default",
			tenantedDataErr: nil,
		},
	}
	testTypes := map[string]func(string, string) structs.ConfigEntry{
		"proxy-config": func(namespace string, partition string) structs.ConfigEntry {
			return &structs.ProxyConfigEntry{
				Kind: structs.ProxyDefaults,
				Name: "global",
				Config: map[string]interface{}{
					"foo": "bar",
				},
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: namespace,
					Partition: partition,
				},
			}
		},
		"svc-config": func(namespace string, partition string) structs.ConfigEntry {
			return &structs.ServiceConfigEntry{
				Kind:     structs.ServiceDefaults,
				Name:     "web",
				Protocol: "http",
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: namespace,
					Partition: partition,
				},
			}
		},
		"rate-config": func(namespace string, partition string) structs.ConfigEntry {
			return &structs.RateLimitIPConfigEntry{
				Kind: structs.RateLimitIPConfig,
				Name: "cfg1",
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: namespace,
					Partition: partition,
				},
			}
		},
		"svcrouter-config": func(namespace string, partition string) structs.ConfigEntry {
			return &structs.ServiceRouterConfigEntry{
				Kind: structs.ServiceRouter,
				Name: "routing-config",
				Routes: []structs.ServiceRoute{
					{
						Match: &structs.ServiceRouteMatch{
							HTTP: &structs.ServiceRouteHTTPMatch{
								PathPrefix: "/v2",
							},
						},
						Destination: &structs.ServiceRouteDestination{
							Service: "counting-v2",
						},
					},
				},
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: namespace,
					Partition: partition,
				},
			}
		},
		"svcsplitter-config": func(namespace string, partition string) structs.ConfigEntry {
			return &structs.ServiceSplitterConfigEntry{
				Kind: structs.ServiceSplitter,
				Name: "web",
				Splits: []structs.ServiceSplit{
					{Weight: 100, Service: "web"},
				},
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: namespace,
					Partition: partition,
				},
			}
		},
		"svcresolver-config": func(namespace string, partition string) structs.ConfigEntry {
			return &structs.ServiceResolverConfigEntry{
				Kind:           structs.ServiceResolver,
				Name:           "web",
				ConnectTimeout: 33 * time.Second,
				Failover: map[string]structs.ServiceResolverFailover{
					"*": {
						Datacenters: []string{"dc2"},
					},
				},
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: namespace,
					Partition: partition,
				},
			}
		},
		"inggtw-config": func(namespace string, partition string) structs.ConfigEntry {
			return &structs.IngressGatewayConfigEntry{
				Name: "ingress",
				Kind: structs.IngressGateway,
				Listeners: []structs.IngressListener{
					{
						Port:     8080,
						Protocol: "tcp",
						Services: []structs.IngressService{
							{
								Name: "web",
							},
						},
					},
				},
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: namespace,
					Partition: partition,
				},
			}
		},
		"tmgtw-config": func(namespace string, partition string) structs.ConfigEntry {
			return &structs.TerminatingGatewayConfigEntry{
				Kind: "terminating-gateway",
				Name: "terminating",
				Services: []structs.LinkedService{
					{
						Name:     "api",
						CAFile:   "api/ca.crt",
						CertFile: "api/client.crt",
						KeyFile:  "api/client.key",
						SNI:      "my-domain",
					},
				},
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: namespace,
					Partition: partition,
				},
			}
		},
		"svcint-config": func(namespace string, partition string) structs.ConfigEntry {
			return &structs.ServiceIntentionsConfigEntry{
				Kind: structs.ServiceIntentions,
				Name: "foo",
				Sources: []*structs.SourceIntention{
					{
						Name:   "bar",
						Action: structs.IntentionActionAllow,
					},
				},
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: namespace,
					Partition: partition,
				},
			}
		},
		"mesh-config": func(namespace string, partition string) structs.ConfigEntry {
			return &structs.MeshConfigEntry{
				TransparentProxy: structs.TransparentProxyMeshConfig{
					MeshDestinationsOnly: true,
				},
				Meta: map[string]string{
					"key1": "value1",
					"key2": "value2",
				},
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: namespace,
					Partition: partition,
				},
			}
		},
		"expsvc-config": func(namespace string, partition string) structs.ConfigEntry {
			return &structs.ExportedServicesConfigEntry{
				Name: "default",
				Services: []structs.ExportedService{
					{
						Name: structs.WildcardSpecifier,
						Consumers: []structs.ServiceConsumer{
							{
								Partition: partition,
							},
						},
					},
				},
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: namespace,
					Partition: partition,
				},
			}
		},
		"sg-config": func(namespace string, partition string) structs.ConfigEntry {
			return &structs.SamenessGroupConfigEntry{
				Name:         "group-1",
				IncludeLocal: true,
				Members: []structs.SamenessGroupMember{
					{Peer: "cluster-01"},
				},
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: namespace,
					Partition: partition,
				},
			}
		},
		"apigtw-config": func(namespace string, partition string) structs.ConfigEntry {
			return &structs.APIGatewayConfigEntry{
				Kind: structs.APIGateway,
				Name: "global",
				Status: structs.Status{
					Conditions: []structs.Condition{{
						Status: string(api.ConditionStatusTrue),
					}},
				},
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: namespace,
					Partition: partition,
				},
			}
		},
		"boundapigtw-config": func(namespace string, partition string) structs.ConfigEntry {
			return &structs.BoundAPIGatewayConfigEntry{
				Kind: structs.BoundAPIGateway,
				Name: "gateway",
				Listeners: []structs.BoundAPIGatewayListener{
					{Name: "l1"},
				},
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: namespace,
					Partition: partition,
				},
			}
		},
		"inlinecf-config": func(namespace string, partition string) structs.ConfigEntry {
			return &structs.InlineCertificateConfigEntry{
				Kind: structs.InlineCertificate,
				Name: "certificate",
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: namespace,
					Partition: partition,
				},
			}
		},
		"httproute-config": func(namespace string, partition string) structs.ConfigEntry {
			return &structs.HTTPRouteConfigEntry{
				Kind: structs.HTTPRoute,
				Name: "route",
				Hostnames: []string{
					"example.com",
				},
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: namespace,
					Partition: partition,
				},
			}
		},
		"tcproute-config": func(namespace string, partition string) structs.ConfigEntry {
			return &structs.TCPRouteConfigEntry{
				Kind: structs.TCPRoute,
				Name: "Route",
				Parents: []structs.ResourceReference{
					{
						Kind:        structs.APIGateway,
						Name:        "Gateway",
						SectionName: "Listener",
					},
				},
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: namespace,
					Partition: partition,
				},
			}
		},
		"jwt-config": func(namespace string, partition string) structs.ConfigEntry {
			return &structs.JWTProviderConfigEntry{
				Kind: structs.JWTProvider,
				Name: "okta",
				JSONWebKeySet: &structs.JSONWebKeySet{
					Local: &structs.LocalJWKS{
						JWKS: "xxx",
					},
				},
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: namespace,
					Partition: partition,
				},
			}
		},
	}
	for name, c := range cases {
		for typName, f := range testTypes {
			t.Run(fmt.Sprintf("%s-%s", typName, name), func(t *testing.T) {
				entry := f(c.namespace, c.partition)
				cfgReq := structs.ConfigEntryRequest{
					Op:    structs.ConfigEntryUpsert,
					Entry: entry,
				}
				buf, err := structs.Encode(structs.ConfigEntryRequestType, &cfgReq)
				require.NoError(t, err)
				var req structs.ConfigEntryRequest
				errx := decodeConfigEntryOperation(buf[1:], &req)
				if entry.GetKind() == structs.RateLimitIPConfig {
					require.Equal(t, ErrDroppingTenantedReq, errx)
					return
				}
				require.Equal(t, c.tenantedDataErr, errx)
			})
		}

	}
}

// Test_decodeConfigEntryOperationFilter tests for cases where we have to filter out tananted fields
func Test_decodeConfigEntryOperationFilter(t *testing.T) {
	cases := map[string]struct {
		partition string
		namespace string
	}{
		"non-default-partition": {
			partition: "dev",
			namespace: "default",
		},
		"non-default-namespace": {
			partition: "default",
			namespace: "dev",
		},
	}

	testTypes := map[string]func(string, string) (structs.ConfigEntry, structs.ConfigEntry){
		"tmgtw-config": func(namespace string, partition string) (structs.ConfigEntry, structs.ConfigEntry) {
			decodedReq := &structs.TerminatingGatewayConfigEntry{
				Kind: "terminating-gateway",
				Name: "terminating",
				Services: []structs.LinkedService{
					{
						Name:     "api",
						CAFile:   "api/ca.crt",
						CertFile: "api/client.crt",
						KeyFile:  "api/client.key",
						SNI:      "my-domain",
					},
				},
			}
			if IsEnterpriseData(namespace, partition) {
				decodedReq = &structs.TerminatingGatewayConfigEntry{
					Kind: "terminating-gateway",
					Name: "terminating",
				}
			}
			return &structs.TerminatingGatewayConfigEntry{
				Kind: "terminating-gateway",
				Name: "terminating",
				Services: []structs.LinkedService{
					{
						Name:     "api",
						CAFile:   "api/ca.crt",
						CertFile: "api/client.crt",
						KeyFile:  "api/client.key",
						SNI:      "my-domain",
						EnterpriseMeta: acl.EnterpriseMeta{
							Namespace: namespace,
							Partition: partition,
						},
					},
				},
				EnterpriseMeta: *acl.DefaultEnterpriseMeta(),
			}, decodedReq
		},
		"inggtw-config": func(namespace string, partition string) (structs.ConfigEntry, structs.ConfigEntry) {
			decodedReq := &structs.IngressGatewayConfigEntry{
				Name: "ingress",
				Kind: structs.IngressGateway,
				Listeners: []structs.IngressListener{
					{
						Port:     8080,
						Protocol: "tcp",
						Services: []structs.IngressService{
							{
								Name: "web",
							},
						},
					},
				},
			}
			if IsEnterpriseData(namespace, partition) {
				decodedReq = &structs.IngressGatewayConfigEntry{
					Name: "ingress",
					Kind: structs.IngressGateway,
				}
			}
			return &structs.IngressGatewayConfigEntry{
				Name: "ingress",
				Kind: structs.IngressGateway,
				Listeners: []structs.IngressListener{
					{
						Port:     8080,
						Protocol: "tcp",
						Services: []structs.IngressService{
							{
								Name: "web",
								EnterpriseMeta: acl.EnterpriseMeta{
									Namespace: namespace,
									Partition: partition,
								},
							},
						},
					},
				},
				EnterpriseMeta: *acl.DefaultEnterpriseMeta(),
			}, decodedReq
		},
		"boundapigtw-config": func(namespace string, partition string) (structs.ConfigEntry, structs.ConfigEntry) {
			decodedReq := &structs.BoundAPIGatewayConfigEntry{
				Kind: structs.BoundAPIGateway,
				Name: "gateway",
				Listeners: []structs.BoundAPIGatewayListener{
					{
						Name: "l1",
						Routes: []structs.ResourceReference{{
							Kind: structs.TCPRoute,
							Name: "tcp-route",
						}},
						Certificates: []structs.ResourceReference{
							{
								Kind: structs.InlineCertificate,
								Name: "certificate",
							},
						},
					},
				},
			}
			if IsEnterpriseData(namespace, partition) {
				decodedReq = &structs.BoundAPIGatewayConfigEntry{
					Kind: structs.BoundAPIGateway,
					Name: "gateway",
					Listeners: []structs.BoundAPIGatewayListener{
						{
							Name: "l1",
						},
					},
				}
			}
			return &structs.BoundAPIGatewayConfigEntry{
				Kind: structs.BoundAPIGateway,
				Name: "gateway",
				Listeners: []structs.BoundAPIGatewayListener{
					{
						Name: "l1",
						Routes: []structs.ResourceReference{{
							Kind: structs.TCPRoute,
							Name: "tcp-route",
							EnterpriseMeta: acl.EnterpriseMeta{
								Namespace: namespace,
								Partition: partition,
							},
						}},
						Certificates: []structs.ResourceReference{
							{
								Kind: structs.InlineCertificate,
								Name: "certificate",
								EnterpriseMeta: acl.EnterpriseMeta{
									Namespace: namespace,
									Partition: partition,
								},
							},
						},
					},
				},
				EnterpriseMeta: *acl.DefaultEnterpriseMeta(),
			}, decodedReq
		},
		"httproute-config": func(namespace string, partition string) (structs.ConfigEntry, structs.ConfigEntry) {
			decodedReq := &structs.HTTPRouteConfigEntry{
				Name: "http-route",
				Kind: structs.HTTPRoute,
				Parents: []structs.ResourceReference{
					{
						Kind: structs.APIGateway,
						Name: "api-gateway",
					},
				},
				Rules: []structs.HTTPRouteRule{
					{
						Filters: structs.HTTPFilters{
							JWT: &structs.JWTFilter{
								Providers: []*structs.APIGatewayJWTProvider{
									{
										Name: "okta",
										VerifyClaims: []*structs.APIGatewayJWTClaimVerification{
											{
												Path:  []string{"aud"},
												Value: "something",
											},
										},
									},
								},
							},
						},
						Services: []structs.HTTPService{
							{Name: "http-service"},
						},
					},
				},
			}
			if IsEnterpriseData(namespace, partition) {
				decodedReq = &structs.HTTPRouteConfigEntry{
					Name: "http-route",
					Kind: structs.HTTPRoute,
					Rules: []structs.HTTPRouteRule{
						{
							Filters: structs.HTTPFilters{
								JWT: &structs.JWTFilter{
									Providers: []*structs.APIGatewayJWTProvider{
										{
											Name: "okta",
											VerifyClaims: []*structs.APIGatewayJWTClaimVerification{
												{
													Path:  []string{"aud"},
													Value: "something",
												},
											},
										},
									},
								},
							},
						},
					},
				}
			}
			return &structs.HTTPRouteConfigEntry{
				Name: "http-route",
				Kind: structs.HTTPRoute,
				Parents: []structs.ResourceReference{
					{
						Kind: structs.APIGateway,
						Name: "api-gateway",
						EnterpriseMeta: acl.EnterpriseMeta{
							Namespace: namespace,
							Partition: partition,
						},
					},
				},
				Rules: []structs.HTTPRouteRule{
					{
						Filters: structs.HTTPFilters{
							JWT: &structs.JWTFilter{
								Providers: []*structs.APIGatewayJWTProvider{
									{
										Name: "okta",
										VerifyClaims: []*structs.APIGatewayJWTClaimVerification{
											{
												Path:  []string{"aud"},
												Value: "something",
											},
										},
									},
								},
							},
						},
						Services: []structs.HTTPService{
							{
								Name: "http-service",

								EnterpriseMeta: acl.EnterpriseMeta{
									Namespace: namespace,
									Partition: partition,
								},
							},
						},
					},
				},
				EnterpriseMeta: *acl.DefaultEnterpriseMeta(),
			}, decodedReq

		},
		"tcproute-config": func(namespace string, partition string) (structs.ConfigEntry, structs.ConfigEntry) {
			decodedReq := &structs.TCPRouteConfigEntry{
				Kind: structs.TCPRoute,
				Name: "tcp-route-one",
				Services: []structs.TCPService{{
					Name: "tcp-upstream",
				}},
				Parents: []structs.ResourceReference{{
					Kind: structs.APIGateway,
					Name: "gateway",
				}},
			}
			if IsEnterpriseData(namespace, partition) {
				decodedReq = &structs.TCPRouteConfigEntry{
					Kind: structs.TCPRoute,
					Name: "tcp-route-one",
				}
			}
			return &structs.TCPRouteConfigEntry{
				Kind: structs.TCPRoute,
				Name: "tcp-route-one",
				Services: []structs.TCPService{{
					Name: "tcp-upstream",
					EnterpriseMeta: acl.EnterpriseMeta{
						Namespace: namespace,
						Partition: partition,
					},
				}},
				Parents: []structs.ResourceReference{{
					Kind: structs.APIGateway,
					Name: "gateway",
					EnterpriseMeta: acl.EnterpriseMeta{
						Namespace: namespace,
						Partition: partition,
					},
				}},
				EnterpriseMeta: *acl.DefaultEnterpriseMeta(),
			}, decodedReq
		},
		"svc-config": func(namespace string, partition string) (structs.ConfigEntry, structs.ConfigEntry) {
			decodedReq := &structs.ServiceConfigEntry{
				Name: "web",
				UpstreamConfig: &structs.UpstreamConfiguration{
					Overrides: []*structs.UpstreamConfig{
						{
							Name:     "random",
							Protocol: "grpc",
						},
					},
				},
			}
			if IsEnterpriseData(namespace, partition) {
				decodedReq = &structs.ServiceConfigEntry{
					Name:           "web",
					UpstreamConfig: nil,
				}
			}
			return &structs.ServiceConfigEntry{
				Name: "web",
				UpstreamConfig: &structs.UpstreamConfiguration{
					Overrides: []*structs.UpstreamConfig{
						{
							Name: "random",
							EnterpriseMeta: acl.EnterpriseMeta{
								Partition: partition,
								Namespace: namespace,
							},
							Protocol: "grpc",
						},
					},
				},
				EnterpriseMeta: *acl.DefaultEnterpriseMeta(),
			}, decodedReq
		},
	}

	for name, c := range cases {
		for typName, f := range testTypes {
			t.Run(fmt.Sprintf("%s-%s", typName, name), func(t *testing.T) {
				entry, decodedEntry := f(c.namespace, c.partition)
				cfgReq := structs.ConfigEntryRequest{
					Op:    structs.ConfigEntryUpsert,
					Entry: entry,
				}
				buf, err := structs.Encode(structs.ConfigEntryRequestType, &cfgReq)
				require.NoError(t, err)
				var req structs.ConfigEntryRequest
				errx := decodeConfigEntryOperation(buf[1:], &req)
				require.NoError(t, errx)
				require.Equal(t, decodedEntry, req.Entry)
			})
		}

	}

}

// Test_decodeConfigEntryOperationPanic tests for cases where we have to panic due to tenanted fields
func Test_decodeConfigEntryOperationPanic(t *testing.T) {
	cases := map[string]struct {
		partition       string
		namespace       string
		tenantedDataErr error
	}{
		"non-default-partition": {
			partition:       "dev",
			namespace:       "default",
			tenantedDataErr: errIncompatibleTenantedData,
		},
		"non-default-namespace": {
			partition:       "default",
			namespace:       "dev",
			tenantedDataErr: errIncompatibleTenantedData,
		},
		"default-partition": {
			partition:       "default",
			namespace:       "default",
			tenantedDataErr: nil,
		},
	}
	testTypes := map[string]func(string, string) structs.ConfigEntry{
		"svcrouter-config": func(namespace string, partition string) structs.ConfigEntry {
			return &structs.ServiceRouterConfigEntry{
				Kind: structs.ServiceRouter,
				Name: "routing-config",
				Routes: []structs.ServiceRoute{
					{
						Match: &structs.ServiceRouteMatch{
							HTTP: &structs.ServiceRouteHTTPMatch{
								PathPrefix: "/v2",
							},
						},
						Destination: &structs.ServiceRouteDestination{
							Service:   "counting-v2",
							Namespace: namespace,
							Partition: partition,
						},
					},
				},
				EnterpriseMeta: *acl.DefaultEnterpriseMeta(),
			}
		},
		"svcsplitter-config": func(namespace string, partition string) structs.ConfigEntry {
			return &structs.ServiceSplitterConfigEntry{
				Kind: structs.ServiceSplitter,
				Name: "web",
				Splits: []structs.ServiceSplit{
					{
						Weight:    100,
						Service:   "web",
						Namespace: namespace,
						Partition: partition,
					},
				},
				EnterpriseMeta: *acl.DefaultEnterpriseMeta(),
			}
		},
	}
	for name, c := range cases {
		for typName, f := range testTypes {
			t.Run(fmt.Sprintf("%s-%s", typName, name), func(t *testing.T) {
				entry := f(c.namespace, c.partition)
				cfgReq := structs.ConfigEntryRequest{
					Op:    structs.ConfigEntryUpsert,
					Entry: entry,
				}
				buf, err := structs.Encode(structs.ConfigEntryRequestType, &cfgReq)
				require.NoError(t, err)
				var req structs.ConfigEntryRequest
				errx := decodeConfigEntryOperation(buf[1:], &req)
				require.Equal(t, c.tenantedDataErr, errx)
			})
		}

	}
}

func Test_decodeConfigEntryOperationFilterServiceIntentions(t *testing.T) {
	cases := map[string]struct {
		partition     string
		namespace     string
		samenessGroup string
	}{
		"non-default-partition": {
			partition: "dev",
			namespace: "default",
		},
		"non-default-namespace": {
			partition: "default",
			namespace: "dev",
		},
		"non-default-sameness": {
			partition:     "default",
			namespace:     "default",
			samenessGroup: "dev",
		},
	}
	testTypes := map[string]func(string, string, string) (structs.ConfigEntry, structs.ConfigEntry){
		"svcint-config": func(namespace string, partition string, sameness string) (structs.ConfigEntry, structs.ConfigEntry) {
			decodedReq := &structs.ServiceIntentionsConfigEntry{
				Kind: structs.ServiceIntentions,
				Name: "foo",
				Sources: []*structs.SourceIntention{
					{
						Name:   "bar",
						Action: structs.IntentionActionAllow,
					},
				},
			}
			if IsEnterpriseData(namespace, partition) || sameness != "" {
				decodedReq = &structs.ServiceIntentionsConfigEntry{
					Kind: structs.ServiceIntentions,
					Name: "foo",
				}
			}
			return &structs.ServiceIntentionsConfigEntry{
				Kind: structs.ServiceIntentions,
				Name: "foo",
				Sources: []*structs.SourceIntention{
					{
						Name:   "bar",
						Action: structs.IntentionActionAllow,
						EnterpriseMeta: acl.EnterpriseMeta{
							Namespace: namespace,
							Partition: partition,
						},
						SamenessGroup: sameness,
					},
				},
				EnterpriseMeta: *acl.DefaultEnterpriseMeta(),
			}, decodedReq
		},
	}
	for name, c := range cases {
		for typName, f := range testTypes {
			t.Run(fmt.Sprintf("%s-%s", typName, name), func(t *testing.T) {
				entry, decodedEntry := f(c.namespace, c.partition, c.samenessGroup)
				cfgReq := structs.ConfigEntryRequest{
					Op:    structs.ConfigEntryUpsert,
					Entry: entry,
				}
				buf, err := structs.Encode(structs.ConfigEntryRequestType, &cfgReq)
				require.NoError(t, err)
				var req structs.ConfigEntryRequest
				errx := decodeConfigEntryOperation(buf[1:], &req)
				require.NoError(t, errx)
				require.Equal(t, decodedEntry, req.Entry)
			})
		}

	}

}
func Test_decodeConfigEntryOperationServiceResolverPanic(t *testing.T) {
	cases := map[string]struct {
		redirectPartition       string
		redirectNamespace       string
		redirectSamenessGroup   string
		failoverNamespace       string
		failoverSamenessGroup   string
		failoverTargetNamespace string
		failoverTargetPartition string
	}{
		"redirect-non-default-partion": {
			redirectPartition:     "dev",
			redirectNamespace:     "default",
			redirectSamenessGroup: "",
		},
		"redirect-non-default-namespace": {
			redirectPartition:     "default",
			redirectNamespace:     "dev",
			redirectSamenessGroup: "",
		},
		"redirect-non-default-samenessGroup": {
			redirectPartition:     "default",
			redirectNamespace:     "default",
			redirectSamenessGroup: "dev",
		},
		"failover-non-default-namespace": {
			failoverNamespace:     "dev",
			failoverSamenessGroup: "",
		},
		"failover-non-default-sameness": {
			failoverNamespace:     "default",
			failoverSamenessGroup: "dev",
		},
		"failoverTarget-non-default-namespace": {
			failoverTargetNamespace: "dev",
			failoverTargetPartition: "default",
		},
		"failoverTarget-non-default-partition": {
			failoverTargetNamespace: "default",
			failoverTargetPartition: "dev",
		},
	}

	for name, c := range cases {

		t.Run(name, func(t *testing.T) {
			entry := &structs.ServiceResolverConfigEntry{
				Kind:           structs.ServiceResolver,
				Name:           "web",
				ConnectTimeout: 33 * time.Second,
				Redirect: &structs.ServiceResolverRedirect{
					Service:       "test",
					Namespace:     c.redirectNamespace,
					Partition:     c.redirectPartition,
					SamenessGroup: c.redirectSamenessGroup,
				},
				Failover: map[string]structs.ServiceResolverFailover{
					"*": {
						Datacenters:   []string{"dc2"},
						Namespace:     c.failoverNamespace,
						SamenessGroup: c.failoverSamenessGroup,
						Targets: []structs.ServiceResolverFailoverTarget{{
							Service:   "test-1",
							Partition: c.failoverTargetPartition,
							Namespace: c.failoverTargetNamespace,
						}},
					},
				},
				EnterpriseMeta: *acl.DefaultEnterpriseMeta(),
			}
			cfgReq := structs.ConfigEntryRequest{
				Op:    structs.ConfigEntryUpsert,
				Entry: entry,
			}
			buf, err := structs.Encode(structs.ConfigEntryRequestType, &cfgReq)
			require.NoError(t, err)
			var req structs.ConfigEntryRequest
			errx := decodeConfigEntryOperation(buf[1:], &req)
			require.Equal(t, errIncompatibleTenantedData, errx)
		})

	}

}
