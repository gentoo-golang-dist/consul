//go:build consulent
// +build consulent

package consul

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
)

func TestFilter_Enterprise_DirEnt(t *testing.T) {
	t.Parallel()
	policy, _ := acl.NewPolicyFromSource(testFilterRulesEnt, acl.SyntaxCurrent, nil, &acl.EnterprisePolicyMeta{Namespace: "foo"})
	aclR, _ := acl.NewPolicyAuthorizerWithDefaults(acl.DenyAll(), []*acl.Policy{policy}, nil)

	in := structs.DirEntries{
		&structs.DirEntry{Key: "foo/test", EnterpriseMeta: structs.NewEnterpriseMetaInDefaultPartition("foo")},
		&structs.DirEntry{Key: "foo/priv/nope", EnterpriseMeta: structs.NewEnterpriseMetaInDefaultPartition("foo")},
		&structs.DirEntry{Key: "foo/other", EnterpriseMeta: structs.NewEnterpriseMetaInDefaultPartition("bar")},
		&structs.DirEntry{Key: "zoo", EnterpriseMeta: structs.NewEnterpriseMetaInDefaultPartition("bar")},
	}
	expected := structs.DirEntries{&structs.DirEntry{Key: "foo/test", EnterpriseMeta: structs.NewEnterpriseMetaInDefaultPartition("foo")}}

	out := FilterDirEnt(aclR, in)
	require.Equal(t, expected, out)
}

func TestFilter_Enterprise_TxnResults(t *testing.T) {
	t.Parallel()
	policy, _ := acl.NewPolicyFromSource(testFilterRulesEnt, acl.SyntaxCurrent, nil, &acl.EnterprisePolicyMeta{Namespace: "foo"})
	aclR, _ := acl.NewPolicyAuthorizerWithDefaults(acl.DenyAll(), []*acl.Policy{policy}, nil)

	fooMeta := structs.NewEnterpriseMetaInDefaultPartition("foo")
	barMeta := structs.NewEnterpriseMetaInDefaultPartition("bar")

	in := structs.TxnResults{
		&structs.TxnResult{KV: &structs.DirEntry{Key: "foo/test", EnterpriseMeta: fooMeta}},
		&structs.TxnResult{KV: &structs.DirEntry{Key: "foo/other", EnterpriseMeta: barMeta}},
		&structs.TxnResult{Service: &structs.NodeService{Service: "web", EnterpriseMeta: fooMeta}},
		&structs.TxnResult{Service: &structs.NodeService{Service: "web", EnterpriseMeta: barMeta}},
		&structs.TxnResult{Check: &structs.HealthCheck{Node: "test", CheckID: "blarg", EnterpriseMeta: fooMeta}},
		&structs.TxnResult{Check: &structs.HealthCheck{Node: "test", CheckID: "blarg", EnterpriseMeta: barMeta}},
		&structs.TxnResult{Check: &structs.HealthCheck{Node: "test", CheckID: "blarg", ServiceID: "web", ServiceName: "web", EnterpriseMeta: fooMeta}},
		&structs.TxnResult{Check: &structs.HealthCheck{Node: "test", CheckID: "blarg", ServiceID: "web", ServiceName: "web", EnterpriseMeta: barMeta}},
	}

	expected := structs.TxnResults{
		&structs.TxnResult{KV: &structs.DirEntry{Key: "foo/test", EnterpriseMeta: fooMeta}},
		&structs.TxnResult{Service: &structs.NodeService{Service: "web", EnterpriseMeta: fooMeta}},
		&structs.TxnResult{Check: &structs.HealthCheck{Node: "test", CheckID: "blarg", EnterpriseMeta: fooMeta}},
		&structs.TxnResult{Check: &structs.HealthCheck{Node: "test", CheckID: "blarg", ServiceID: "web", ServiceName: "web", EnterpriseMeta: fooMeta}},
	}

	results := FilterTxnResults(aclR, in)
	require.Equal(t, expected, results)
}

var testFilterRulesEnt = `
key_prefix "" {
	policy = "deny"
}
key_prefix "foo/" {
	policy = "read"
}
key_prefix "foo/priv/" {
	policy = "deny"
}
key_prefix "zip/" {
	policy = "read"
}
node_prefix "" {
	policy = "read"
}
service "web" {
	policy = "read"
}
`
