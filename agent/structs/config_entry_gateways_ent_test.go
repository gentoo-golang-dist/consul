// +build consulent

package structs

import (
	"testing"
)

func TestEnterprise_IngressGatewayConfigEntry(t *testing.T) {
	defaultMeta := DefaultEnterpriseMeta()
	customMeta := EnterpriseMeta{Namespace: "custom"}
	otherMeta := EnterpriseMeta{Namespace: "other"}

	cases := map[string]configEntryTestcase{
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
								Name:           "foo",
								EnterpriseMeta: EnterpriseMeta{Namespace: "lowercase"},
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
	customMeta := EnterpriseMeta{Namespace: "custom"}
	otherMeta := EnterpriseMeta{Namespace: "other"}

	cases := map[string]configEntryTestcase{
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
						EnterpriseMeta: *DefaultEnterpriseMeta(),
					},
				},
				EnterpriseMeta: *DefaultEnterpriseMeta(),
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
						Name:           "foo",
						EnterpriseMeta: EnterpriseMeta{Namespace: "LoWeRcAse"},
					},
				},
			},
			expected: &TerminatingGatewayConfigEntry{
				Kind: "terminating-gateway",
				Name: "terminating-gw",
				Services: []LinkedService{
					{
						Name:           "foo",
						EnterpriseMeta: EnterpriseMeta{Namespace: "lowercase"},
					},
				},
				EnterpriseMeta: *DefaultEnterpriseMeta(),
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
