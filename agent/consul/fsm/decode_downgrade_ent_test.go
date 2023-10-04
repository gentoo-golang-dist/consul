//go:build consulent
// +build consulent

package fsm

import (
	"testing"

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
			tenantedDataErr: errDroppingTenantedReq,
		},
		"non-default-partition-service": {
			partition:       "default",
			namespace:       "default",
			tenantedDataErr: nil,
			service: &structs.NodeService{
				ID: "123",
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: "default",
					Partition: "dev",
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
				ID:             "123",
				EnterpriseMeta: *acl.DefaultEnterpriseMeta(),
			},
			decodedService: &structs.NodeService{
				ID: "123",
			},
			check: &structs.HealthCheck{
				CheckID: "122",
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
				CheckID: "123",
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: "dev",
					Partition: "dev",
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
			require.Equal(t, len(c.decodedChecks), len(req.Checks))
		})
	}
}

func Test_decodeDeregistration(t *testing.T) {
	cases := map[string]struct {
		partition       string
		namespace       string
		tenantedDataErr error
	}{
		"non-default-partition": {
			partition:       "dev",
			namespace:       "default",
			tenantedDataErr: errDroppingTenantedReq,
		},
		"default-partition": {
			partition:       "default",
			namespace:       "default",
			tenantedDataErr: nil,
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			deregReq := structs.DeregisterRequest{
				Datacenter: "dc1",
				Node:       "foo",
				ServiceID:  "db",
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: c.namespace,
					Partition: c.partition,
				},
			}
			buf, err := structs.Encode(structs.DeregisterRequestType, deregReq)
			require.NoError(t, err)
			var req structs.DeregisterRequest
			errx := decodeDeregistration(buf[1:], &req)
			require.Equal(t, c.tenantedDataErr, errx)
		})
	}
}

func Test_decodeKvs(t *testing.T) {
	cases := map[string]struct {
		partition       string
		namespace       string
		tenantedDataErr error
	}{
		"non-default-partition": {
			partition:       "dev",
			namespace:       "default",
			tenantedDataErr: errDroppingTenantedReq,
		},
		"default-partition": {
			partition:       "default",
			namespace:       "default",
			tenantedDataErr: nil,
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			kvsReq := structs.KVSRequest{
				Datacenter: "dc1",
				Op:         api.KVSet,
				DirEnt: structs.DirEntry{
					Key:   "/test/path",
					Flags: 0,
					Value: []byte("test"),
					EnterpriseMeta: acl.EnterpriseMeta{
						Namespace: c.namespace,
						Partition: c.partition,
					},
				},
			}
			buf, err := structs.Encode(structs.KVSRequestType, kvsReq)
			require.NoError(t, err)
			var req structs.KVSRequest
			errx := decodeKVS(buf[1:], &req)
			require.Equal(t, c.tenantedDataErr, errx)
		})
	}
}

func Test_decodeSession(t *testing.T) {
	cases := map[string]struct {
		partition           string
		namespace           string
		tenantedDataErr     error
		serviceChecks       []structs.ServiceCheck
		decodedServiceCheck []structs.ServiceCheck
	}{
		"non-default-partition": {
			partition:       "dev",
			namespace:       "default",
			tenantedDataErr: errDroppingTenantedReq,
		},
		"default-partition": {
			partition:       "default",
			namespace:       "default",
			tenantedDataErr: nil,
			serviceChecks: []structs.ServiceCheck{{
				ID:        "124",
				Namespace: "default",
			}},
			decodedServiceCheck: []structs.ServiceCheck{{
				ID:        "124",
				Namespace: "default",
			}},
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			sessionReq := structs.SessionRequest{
				Datacenter: "dc1",
				Op:         structs.SessionCreate,
				Session: structs.Session{
					ID:     generateUUID(),
					Node:   "foo",
					Checks: []types.CheckID{"web"},
					EnterpriseMeta: acl.EnterpriseMeta{
						Namespace: c.namespace,
						Partition: c.partition,
					},
					ServiceChecks: c.serviceChecks,
				},
			}
			buf, err := structs.Encode(structs.SessionRequestType, sessionReq)
			require.NoError(t, err)
			var req structs.SessionRequest
			errx := decodeSession(buf[1:], &req)
			require.Equal(t, c.tenantedDataErr, errx)
			require.Equal(t, len(c.decodedServiceCheck), len(req.Session.ServiceChecks))
		})
	}
}

func Test_decodePreparedQuery(t *testing.T) {
	cases := map[string]struct {
		partition       string
		namespace       string
		tenantedDataErr error
	}{
		"non-default-partition": {
			partition:       "dev",
			namespace:       "default",
			tenantedDataErr: errDroppingTenantedReq,
		},
		"default-partition": {
			partition:       "default",
			namespace:       "default",
			tenantedDataErr: nil,
		},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			pqReq := structs.PreparedQueryRequest{
				Op: structs.PreparedQueryCreate,
				Query: &structs.PreparedQuery{
					ID: generateUUID(),
					Service: structs.ServiceQuery{
						Service: "web",
						EnterpriseMeta: acl.EnterpriseMeta{
							Namespace: c.namespace,
							Partition: c.partition,
						},
					},
				},
			}
			buf, err := structs.Encode(structs.PreparedQueryRequestType, pqReq)
			require.NoError(t, err)
			var req structs.PreparedQueryRequest
			errx := decodePreparedQuery(buf[1:], &req)
			require.Equal(t, c.tenantedDataErr, errx)
		})
	}
}

func Test_decodeTxn(t *testing.T) {
	pqReq := structs.TxnRequest{
		Datacenter: "dc1",
		Ops: structs.TxnOps{
			&structs.TxnOp{
				KV: &structs.TxnKVOp{
					Verb: api.KVSet,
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
			},
		},
	}
	buf, err := structs.Encode(structs.TxnRequestType, pqReq)
	require.NoError(t, err)
	var req structs.TxnRequest
	errx := decodeTxn(buf[1:], &req)
	require.NoError(t, errx)
}

func Test_decodeACLTokenBatchSet(t *testing.T) {
	tokenReq := structs.ACLTokenBatchSetRequest{
		Tokens: structs.ACLTokens{
			&structs.ACLToken{
				SecretID:    "3546546",
				AccessorID:  generateUUID(),
				Description: "default node token",
				Policies:    []structs.ACLTokenPolicyLink{{ID: "57686"}},
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: "default",
					Partition: "dev",
				},
			},
		},
	}
	buf, err := structs.Encode(structs.ACLTokenSetRequestType, tokenReq)
	require.NoError(t, err)
	var req structs.ACLTokenBatchSetRequest
	errx := decodeACLTokenBatchSet(buf[1:], &req)
	require.NoError(t, errx)
}

func Test_decodeACLPolicyBatchSet(t *testing.T) {
	policyReq := structs.ACLPolicyBatchSetRequest{
		Policies: structs.ACLPolicies{
			&structs.ACLPolicy{
				ID:    "668799",
				Name:  "default node policy with east permissions",
				Rules: `partition "east" { node "windows-ME" { policy = "write" } }`,
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: "default",
					Partition: "dev",
				},
			},
		},
	}
	buf, err := structs.Encode(structs.ACLPolicySetRequestType, policyReq)
	require.NoError(t, err)
	var req structs.ACLPolicyBatchSetRequest
	errx := decodeACLPolicyBatchSet(buf[1:], &req)
	require.NoError(t, errx)
}

func Test_decodeACLRoleBatchSet(t *testing.T) {
	roleReq := structs.ACLRoleBatchSetRequest{
		Roles: structs.ACLRoles{
			&structs.ACLRole{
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
			&structs.ACLRole{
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
		},
	}
	buf, err := structs.Encode(structs.ACLRoleSetRequestType, roleReq)
	require.NoError(t, err)
	var req structs.ACLRoleBatchSetRequest
	errx := decodeACLRoleBatchSet(buf[1:], &req)
	require.NoError(t, errx)
}

func Test_decodeACLBindingRuleBatchSet(t *testing.T) {
	bdReq := structs.ACLBindingRuleBatchSetRequest{
		BindingRules: structs.ACLBindingRules{
			{
				ID: "53t3",

				BindType: "service",
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: "default",
					Partition: "default",
				},
			},
		},
	}
	buf, err := structs.Encode(structs.ACLBindingRuleSetRequestType, bdReq)
	require.NoError(t, err)
	var req structs.ACLBindingRuleBatchSetRequest
	errx := decodeACLBindingRuleBatchSet(buf[1:], &req)
	require.NoError(t, errx)
}

func Test_decodeACLAuthMethodBatchSet(t *testing.T) {
	authReq := structs.ACLAuthMethodBatchSetRequest{
		AuthMethods: structs.ACLAuthMethods{
			{
				Name: "test",
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: "default",
					Partition: "default",
				},
			},
		},
	}
	buf, err := structs.Encode(structs.ACLAuthMethodSetRequestType, authReq)
	require.NoError(t, err)
	var req structs.ACLAuthMethodBatchSetRequest
	errx := decodeACLAuthMethodBatchSet(buf[1:], &req)
	require.NoError(t, errx)
}

func Test_decodeACLAuthMethodBatchDelete(t *testing.T) {
	cases := map[string]struct {
		partition       string
		namespace       string
		tenantedDataErr error
	}{
		"non-default-partition": {
			partition:       "dev",
			namespace:       "default",
			tenantedDataErr: errDroppingTenantedReq,
		},
		"default-partition": {
			partition:       "default",
			namespace:       "default",
			tenantedDataErr: nil,
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			authReq := structs.ACLAuthMethodBatchDeleteRequest{
				AuthMethodNames: []string{"test"},
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: c.namespace,
					Partition: c.partition,
				},
			}
			buf, err := structs.Encode(structs.ACLAuthMethodDeleteRequestType, authReq)
			require.NoError(t, err)
			var req structs.ACLAuthMethodBatchDeleteRequest
			errx := decodeACLAuthMethodBatchDelete(buf[1:], &req)
			require.Equal(t, c.tenantedDataErr, errx)
		})
	}
}

func Test_decodeServiceVirtualIP(t *testing.T) {
	cases := map[string]struct {
		partition       string
		namespace       string
		tenantedDataErr error
	}{
		"non-default-partition": {
			partition:       "dev",
			namespace:       "default",
			tenantedDataErr: errDroppingTenantedReq,
		},
		"default-partition": {
			partition:       "default",
			namespace:       "default",
			tenantedDataErr: nil,
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			vipReq := state.ServiceVirtualIP{
				Service: structs.PeeredServiceName{
					ServiceName: structs.NewServiceName("test", &acl.EnterpriseMeta{
						Namespace: c.namespace,
						Partition: c.partition,
					}),
				},
				ManualIPs: []string{"192.168.1.1"},
			}
			buf, err := structs.Encode(structs.ServiceVirtualIPRequestType, vipReq)
			require.NoError(t, err)
			var req state.ServiceVirtualIP
			errx := decodeServiceVirtualIP(buf[1:], &req)
			require.Equal(t, c.tenantedDataErr, errx)
		})
	}
}

func Test_decodePeeringWrite(t *testing.T) {
	cases := map[string]struct {
		partition       string
		tenantedDataErr error
	}{
		"non-default-partition": {
			partition:       "dev",
			tenantedDataErr: errDroppingTenantedReq,
		},
		"default-partition": {
			partition:       "default",
			tenantedDataErr: nil,
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			pwReq := pbpeering.PeeringWriteRequest{
				Peering: &pbpeering.Peering{
					Name:                "foo",
					Partition:           c.partition,
					State:               pbpeering.PeeringState_ESTABLISHING,
					PeerCAPems:          nil,
					PeerServerName:      "fooservername",
					PeerServerAddresses: []string{"addr1"},
				},
			}
			buf, err := structs.EncodeProto(structs.PeeringWriteType, &pwReq)
			require.NoError(t, err)
			var req pbpeering.PeeringWriteRequest
			errx := decodePeeringWrite(buf[1:], &req)
			require.Equal(t, c.tenantedDataErr, errx)
		})
	}
}

func Test_decodePeeringDelete(t *testing.T) {
	cases := map[string]struct {
		partition       string
		tenantedDataErr error
	}{
		"non-default-partition": {
			partition:       "dev",
			tenantedDataErr: errDroppingTenantedReq,
		},
		"default-partition": {
			partition:       "default",
			tenantedDataErr: nil,
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			pdReq := pbpeering.PeeringDeleteRequest{
				Name:      "foo",
				Partition: c.partition,
			}
			buf, err := structs.EncodeProto(structs.PeeringDeleteType, &pdReq)
			require.NoError(t, err)
			var req pbpeering.PeeringDeleteRequest
			errx := decodePeeringDelete(buf[1:], &req)
			require.Equal(t, c.tenantedDataErr, errx)
		})
	}
}

func Test_decodePeeringTrustBundleWrite(t *testing.T) {
	cases := map[string]struct {
		partition       string
		tenantedDataErr error
	}{
		"non-default-partition": {
			partition:       "dev",
			tenantedDataErr: errDroppingTenantedReq,
		},
		"default-partition": {
			partition:       "default",
			tenantedDataErr: nil,
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			pwReq := pbpeering.PeeringTrustBundleWriteRequest{
				PeeringTrustBundle: &pbpeering.PeeringTrustBundle{
					PeerName:  "foo",
					Partition: c.partition,
				},
			}
			buf, err := structs.EncodeProto(structs.PeeringTrustBundleWriteType, &pwReq)
			require.NoError(t, err)
			var req pbpeering.PeeringTrustBundleWriteRequest
			errx := decodePeeringTrustBundleWrite(buf[1:], &req)
			require.Equal(t, c.tenantedDataErr, errx)
		})
	}
}

func Test_decodePeeringTrustBundleDelete(t *testing.T) {
	cases := map[string]struct {
		partition       string
		tenantedDataErr error
	}{
		"non-default-partition": {
			partition:       "dev",
			tenantedDataErr: errDroppingTenantedReq,
		},
		"default-partition": {
			partition:       "default",
			tenantedDataErr: nil,
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			pwReq := pbpeering.PeeringTrustBundleDeleteRequest{
				Name:      "foo",
				Partition: c.partition,
			}
			buf, err := structs.EncodeProto(structs.PeeringTrustBundleDeleteType, &pwReq)
			require.NoError(t, err)
			var req pbpeering.PeeringTrustBundleDeleteRequest
			errx := decodePeeringTrustBundleDelete(buf[1:], &req)
			require.Equal(t, c.tenantedDataErr, errx)
		})
	}
}

func Test_decodeConfigEntryOperation(t *testing.T) {
	cases := map[string]struct {
		partition       string
		namespace       string
		tenantedDataErr error
	}{
		"non-default-partition": {
			partition:       "dev",
			namespace:       "default",
			tenantedDataErr: errDroppingTenantedReq,
		},
		"default-partition": {
			partition:       "default",
			namespace:       "default",
			tenantedDataErr: nil,
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			cfgReq := structs.ConfigEntryRequest{
				Op: structs.ConfigEntryUpsert,
				Entry: &structs.ProxyConfigEntry{
					Kind: structs.ProxyDefaults,
					Name: "global",
					Config: map[string]interface{}{
						"foo": "bar",
					},
					EnterpriseMeta: acl.EnterpriseMeta{
						Namespace: c.namespace,
						Partition: c.partition,
					},
				},
			}
			buf, err := structs.Encode(structs.ConfigEntryRequestType, &cfgReq)
			require.NoError(t, err)
			var req structs.ConfigEntryRequest
			errx := decodeConfigEntryOperation(buf[1:], &req)
			require.Equal(t, c.tenantedDataErr, errx)
		})
	}
}
