// +build consulent

package structs

import (
	"testing"

	"github.com/hashicorp/consul/acl"
)

func TestEnterprise_IngressGatewayConfigEntry(t *testing.T) {
	defaultMeta := DefaultEnterpriseMetaInDefaultPartition()
	customMeta := EnterpriseMeta{Partition: acl.DefaultPartitionName, Namespace: "custom"}
	otherMeta := EnterpriseMeta{Partition: acl.DefaultPartitionName, Namespace: "other"}

	cases := map[string]configEntryTestcase{
		// ===== PARTITIONS =====
		"normalize: empty config entry partition or listener partitions are normalized to the default": {
			entry: &IngressGatewayConfigEntry{
				Kind: "ingress-gateway",
				Name: "ingress-web",
				EnterpriseMeta: EnterpriseMeta{
					Partition: "",
				},
				Listeners: []IngressListener{
					{
						Port:     1111,
						Protocol: "tcp",
						Services: []IngressService{
							{
								Name: "foo",
								EnterpriseMeta: EnterpriseMeta{
									Partition: "",
								},
							},
						},
					},
				},
			},
			expected: &IngressGatewayConfigEntry{
				Kind:           "ingress-gateway",
				Name:           "ingress-web",
				EnterpriseMeta: *defaultMeta,
				Listeners: []IngressListener{
					{
						Port:     1111,
						Protocol: "tcp",
						Services: []IngressService{
							{
								Name:           "foo",
								EnterpriseMeta: *defaultMeta,
							},
						},
					},
				},
			},
			normalizeOnly: true,
		},
		"normalize: named listener partitions are normalized to the config entry's partition": {
			entry: &IngressGatewayConfigEntry{
				Kind: "ingress-gateway",
				Name: "ingress-web",
				EnterpriseMeta: EnterpriseMeta{
					Partition: "other",
				},
				Listeners: []IngressListener{
					{
						Port:     1111,
						Protocol: "tcp",
						Services: []IngressService{
							{
								Name: "foo",
								EnterpriseMeta: EnterpriseMeta{
									Partition: "",
								},
							},
						},
					},
				},
			},
			expected: &IngressGatewayConfigEntry{
				Kind: "ingress-gateway",
				Name: "ingress-web",
				EnterpriseMeta: EnterpriseMeta{
					Partition: "other",
					Namespace: acl.DefaultNamespaceName,
				},
				Listeners: []IngressListener{
					{
						Port:     1111,
						Protocol: "tcp",
						Services: []IngressService{
							{
								Name: "foo",
								EnterpriseMeta: EnterpriseMeta{
									Partition: "other",
									Namespace: acl.DefaultNamespaceName,
								},
							},
						},
					},
				},
			},
			normalizeOnly: true,
		},
		"default partition can have listeners in that partition": {
			entry: &IngressGatewayConfigEntry{
				Kind: "ingress-gateway",
				Name: "ingress-web",
				EnterpriseMeta: EnterpriseMeta{
					Partition: acl.DefaultPartitionName,
					Namespace: acl.DefaultNamespaceName,
				},
				Listeners: []IngressListener{
					{
						Port:     1111,
						Protocol: "tcp",
						Services: []IngressService{
							{
								Name: "foo",
								EnterpriseMeta: EnterpriseMeta{
									Partition: acl.DefaultPartitionName,
									Namespace: acl.DefaultNamespaceName,
								},
							},
						},
					},
				},
			},
		},
		"default partition can not have listeners in any other partition": {
			entry: &IngressGatewayConfigEntry{
				Kind: "ingress-gateway",
				Name: "ingress-web",
				EnterpriseMeta: EnterpriseMeta{
					Partition: acl.DefaultPartitionName,
					Namespace: acl.DefaultNamespaceName,
				},
				Listeners: []IngressListener{
					{
						Port:     1111,
						Protocol: "tcp",
						Services: []IngressService{
							{
								Name: "foo",
								EnterpriseMeta: EnterpriseMeta{
									Partition: "other",
									Namespace: acl.DefaultNamespaceName,
								},
							},
						},
					},
				},
			},
			validateErr: `services[0]: config-entry in partition "default" can not reference services in partition "other"`,
		},
		"named partition can have listeners in that partition": {
			entry: &IngressGatewayConfigEntry{
				Kind: "ingress-gateway",
				Name: "ingress-web",
				EnterpriseMeta: EnterpriseMeta{
					Partition: "other",
					Namespace: acl.DefaultNamespaceName,
				},
				Listeners: []IngressListener{
					{
						Port:     1111,
						Protocol: "tcp",
						Services: []IngressService{
							{
								Name: "foo",
								EnterpriseMeta: EnterpriseMeta{
									Partition: "other",
									Namespace: acl.DefaultNamespaceName,
								},
							},
						},
					},
				},
			},
		},
		"named partition can not have listeners in any other partition": {
			entry: &IngressGatewayConfigEntry{
				Kind: "ingress-gateway",
				Name: "ingress-web",
				EnterpriseMeta: EnterpriseMeta{
					Partition: "other",
					Namespace: acl.DefaultNamespaceName,
				},
				Listeners: []IngressListener{
					{
						Port:     1111,
						Protocol: "tcp",
						Services: []IngressService{
							{
								Name: "foo",
								EnterpriseMeta: EnterpriseMeta{
									Partition: "random",
									Namespace: acl.DefaultNamespaceName,
								},
							},
						},
					},
				},
			},
			validateErr: `services[0]: config-entry in partition "other" can not reference services in partition "random"`,
		},
		// ===== NAMESPACES =====
		"normalize: empty service and entry namespaces default to default namespace": {
			entry: &IngressGatewayConfigEntry{
				Kind: "ingress-gateway",
				Name: "ingress-web",
				Listeners: []IngressListener{
					{
						Port:     1111,
						Protocol: "tcp",
						Services: []IngressService{
							{
								Name: "foo",
							},
						},
					},
				},
			},
			expected: &IngressGatewayConfigEntry{
				Kind: "ingress-gateway",
				Name: "ingress-web",
				Listeners: []IngressListener{
					{
						Port:     1111,
						Protocol: "tcp",
						Services: []IngressService{
							{
								Name:           "foo",
								EnterpriseMeta: *defaultMeta,
							},
						},
					},
				},
				EnterpriseMeta: *defaultMeta,
			},
			normalizeOnly: true,
		},
		"normalize: empty service namespace defaults to entry namespace": {
			entry: &IngressGatewayConfigEntry{
				Kind:           "ingress-gateway",
				Name:           "ingress-web",
				EnterpriseMeta: customMeta,
				Listeners: []IngressListener{
					{
						Port:     1111,
						Protocol: "tcp",
						Services: []IngressService{
							{
								Name: "foo",
							},
						},
					},
				},
			},
			expected: &IngressGatewayConfigEntry{
				Kind: "ingress-gateway",
				Name: "ingress-web",
				Listeners: []IngressListener{
					{
						Port:     1111,
						Protocol: "tcp",
						Services: []IngressService{
							{
								Name:           "foo",
								EnterpriseMeta: customMeta,
							},
						},
					},
				},
				EnterpriseMeta: customMeta,
			},
			normalizeOnly: true,
		},
		"normalize: service namespace and entry namespace can differ": {
			entry: &IngressGatewayConfigEntry{
				Kind:           "ingress-gateway",
				Name:           "ingress-web",
				EnterpriseMeta: customMeta,
				Listeners: []IngressListener{
					{
						Port:     1111,
						Protocol: "tcp",
						Services: []IngressService{
							{
								Name:           "foo",
								EnterpriseMeta: otherMeta,
							},
						},
					},
				},
			},
			expected: &IngressGatewayConfigEntry{
				Kind: "ingress-gateway",
				Name: "ingress-web",
				Listeners: []IngressListener{
					{
						Port:     1111,
						Protocol: "tcp",
						Services: []IngressService{
							{
								Name:           "foo",
								EnterpriseMeta: otherMeta,
							},
						},
					},
				},
				EnterpriseMeta: customMeta,
			},
			normalizeOnly: true,
		},
		"normalize: service namespace should end up lower case when not merged": {
			entry: &IngressGatewayConfigEntry{
				Kind: "ingress-gateway",
				Name: "ingress-web",
				Listeners: []IngressListener{
					{
						Port:     1111,
						Protocol: "tcp",
						Services: []IngressService{
							{
								Name:           "foo",
								EnterpriseMeta: EnterpriseMeta{Namespace: "LoWeRcAse"},
							},
						},
					},
				},
			},
			expected: &IngressGatewayConfigEntry{
				Kind: "ingress-gateway",
				Name: "ingress-web",
				Listeners: []IngressListener{
					{
						Port:     1111,
						Protocol: "tcp",
						Services: []IngressService{
							{
								Name: "foo",
								EnterpriseMeta: EnterpriseMeta{
									Partition: acl.DefaultPartitionName,
									Namespace: "lowercase",
								},
							},
						},
					},
				},
				EnterpriseMeta: *defaultMeta,
			},
			normalizeOnly: true,
		},
		"wildcard namespace on a service": {
			entry: &IngressGatewayConfigEntry{
				Kind: "ingress-gateway",
				Name: "ingress-web",
				Listeners: []IngressListener{
					{
						Port:     1111,
						Protocol: "http",
						Services: []IngressService{
							{
								Name:           "db",
								EnterpriseMeta: EnterpriseMeta{Namespace: "*"},
							},
						},
					},
				},
			},
			validateErr: "Wildcard namespace is not supported",
		},
	}

	testConfigEntryNormalizeAndValidate(t, cases)
}

func TestEnterprise_TerminatingGatewayConfigEntry(t *testing.T) {
	defaultMeta := DefaultEnterpriseMetaInDefaultPartition()
	customMeta := EnterpriseMeta{Partition: acl.DefaultPartitionName, Namespace: "custom"}
	otherMeta := EnterpriseMeta{Partition: acl.DefaultPartitionName, Namespace: "other"}

	cases := map[string]configEntryTestcase{
		// ===== PARTITIONS =====
		"normalize: empty config entry partition or service partitions are normalized to the default": {
			entry: &TerminatingGatewayConfigEntry{
				Kind: "terminating-gateway",
				Name: "terminating-gw",
				EnterpriseMeta: EnterpriseMeta{
					Partition: "",
				},
				Services: []LinkedService{
					{
						Name: "foo",
						EnterpriseMeta: EnterpriseMeta{
							Partition: "",
						},
					},
				},
			},
			expected: &TerminatingGatewayConfigEntry{
				Kind:           "terminating-gateway",
				Name:           "terminating-gw",
				EnterpriseMeta: *defaultMeta,
				Services: []LinkedService{
					{
						Name:           "foo",
						EnterpriseMeta: *defaultMeta,
					},
				},
			},
		},
		"normalize: named service partitions are normalized to the config entry's partition": {
			entry: &TerminatingGatewayConfigEntry{
				Kind: "terminating-gateway",
				Name: "terminating-gw",
				EnterpriseMeta: EnterpriseMeta{
					Partition: "other",
				},
				Services: []LinkedService{
					{
						Name: "foo",
						EnterpriseMeta: EnterpriseMeta{
							Partition: "",
						},
					},
				},
			},
			expected: &TerminatingGatewayConfigEntry{
				Kind: "terminating-gateway",
				Name: "terminating-gw",
				EnterpriseMeta: EnterpriseMeta{
					Partition: "other",
					Namespace: acl.DefaultNamespaceName,
				},
				Services: []LinkedService{
					{
						Name: "foo",
						EnterpriseMeta: EnterpriseMeta{
							Partition: "other",
							Namespace: acl.DefaultNamespaceName,
						},
					},
				},
			},
		},
		"default partition can have services in that partition": {
			entry: &TerminatingGatewayConfigEntry{
				Kind: "terminating-gateway",
				Name: "terminating-gw",
				EnterpriseMeta: EnterpriseMeta{
					Partition: acl.DefaultPartitionName,
				},
				Services: []LinkedService{
					{
						Name: "foo",
						EnterpriseMeta: EnterpriseMeta{
							Partition: acl.DefaultPartitionName,
						},
					},
				},
			},
		},
		"default partition can not have services in any other partition": {
			entry: &TerminatingGatewayConfigEntry{
				Kind: "terminating-gateway",
				Name: "terminating-gw",
				EnterpriseMeta: EnterpriseMeta{
					Partition: acl.DefaultPartitionName,
				},
				Services: []LinkedService{
					{
						Name: "foo",
						EnterpriseMeta: EnterpriseMeta{
							Partition: "other",
						},
					},
				},
			},
			validateErr: `config-entry in partition "default" can not reference services in partition "other"`,
		},
		"named partition can have services in that partition": {
			entry: &TerminatingGatewayConfigEntry{
				Kind: "terminating-gateway",
				Name: "terminating-gw",
				EnterpriseMeta: EnterpriseMeta{
					Partition: "other",
				},
				Services: []LinkedService{
					{
						Name: "foo",
						EnterpriseMeta: EnterpriseMeta{
							Partition: "other",
						},
					},
				},
			},
		},
		"named partition can not have services in any other partition": {
			entry: &TerminatingGatewayConfigEntry{
				Kind: "terminating-gateway",
				Name: "terminating-gw",
				EnterpriseMeta: EnterpriseMeta{
					Partition: "other",
				},
				Services: []LinkedService{
					{
						Name: "foo",
						EnterpriseMeta: EnterpriseMeta{
							Partition: "random",
						},
					},
				},
			},
			validateErr: `config-entry in partition "other" can not reference services in partition "random"`,
		},
		// ===== NAMESPACES =====
		"normalize: empty service and entry namespaces default to default namespace": {
			entry: &TerminatingGatewayConfigEntry{
				Kind: "terminating-gateway",
				Name: "terminating-gw",
				Services: []LinkedService{
					{
						Name: "foo",
					},
				},
			},
			expected: &TerminatingGatewayConfigEntry{
				Kind: "terminating-gateway",
				Name: "terminating-gw",
				Services: []LinkedService{
					{
						Name:           "foo",
						EnterpriseMeta: *DefaultEnterpriseMetaInDefaultPartition(),
					},
				},
				EnterpriseMeta: *DefaultEnterpriseMetaInDefaultPartition(),
			},
			normalizeOnly: true,
		},
		"normalize: empty service namespace defaults to entry namespace": {
			entry: &TerminatingGatewayConfigEntry{
				Kind:           "terminating-gateway",
				Name:           "terminating-gw",
				EnterpriseMeta: customMeta,
				Services: []LinkedService{
					{
						Name: "foo",
					},
				},
			},
			expected: &TerminatingGatewayConfigEntry{
				Kind: "terminating-gateway",
				Name: "terminating-gw",
				Services: []LinkedService{
					{
						Name:           "foo",
						EnterpriseMeta: customMeta,
					},
				},
				EnterpriseMeta: customMeta,
			},
			normalizeOnly: true,
		},
		"normalize: service namespace and entry namespace can differ": {
			entry: &TerminatingGatewayConfigEntry{
				Kind:           "terminating-gateway",
				Name:           "terminating-gw",
				EnterpriseMeta: customMeta,
				Services: []LinkedService{
					{
						Name:           "foo",
						EnterpriseMeta: otherMeta,
					},
				},
			},
			expected: &TerminatingGatewayConfigEntry{
				Kind: "terminating-gateway",
				Name: "terminating-gw",
				Services: []LinkedService{
					{
						Name:           "foo",
						EnterpriseMeta: otherMeta,
					},
				},
				EnterpriseMeta: customMeta,
			},
			normalizeOnly: true,
		},
		"normalize: service namespace should end up lower case when not merged": {
			entry: &TerminatingGatewayConfigEntry{
				Kind: "terminating-gateway",
				Name: "terminating-gw",
				Services: []LinkedService{
					{
						Name: "foo",
						EnterpriseMeta: EnterpriseMeta{
							Partition: acl.DefaultPartitionName,
							Namespace: "LoWeRcAse",
						},
					},
				},
			},
			expected: &TerminatingGatewayConfigEntry{
				Kind: "terminating-gateway",
				Name: "terminating-gw",
				Services: []LinkedService{
					{
						Name: "foo",
						EnterpriseMeta: EnterpriseMeta{
							Partition: acl.DefaultPartitionName,
							Namespace: "lowercase",
						},
					},
				},
				EnterpriseMeta: *DefaultEnterpriseMetaInDefaultPartition(),
			},
			normalizeOnly: true,
		},
		"wildcard namespace on a service": {
			entry: &TerminatingGatewayConfigEntry{
				Kind: "terminating-gateway",
				Name: "terminating-gw-west",
				Services: []LinkedService{
					{
						Name:           "foo",
						EnterpriseMeta: EnterpriseMeta{Namespace: "*"},
					},
					{
						Name: "foo",
					},
				},
			},
			validateErr: "Wildcard namespace is not supported",
		},
	}
	testConfigEntryNormalizeAndValidate(t, cases)
}
