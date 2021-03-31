// +build consulent

package structs

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestIngressConfigEntry_Normalize_Namespaces(t *testing.T) {
	t.Parallel()

	customMeta := EnterpriseMeta{Namespace: "custom"}
	otherMeta := EnterpriseMeta{Namespace: "other"}

	cases := []struct {
		name     string
		entry    IngressGatewayConfigEntry
		expected IngressGatewayConfigEntry
	}{
		{
			name: "empty service and entry namespaces default to default namespace",
			entry: IngressGatewayConfigEntry{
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
			expected: IngressGatewayConfigEntry{
				Kind: "ingress-gateway",
				Name: "ingress-web",
				Listeners: []IngressListener{
					{
						Port:     1111,
						Protocol: "tcp",
						Services: []IngressService{
							{
								Name:           "foo",
								EnterpriseMeta: *DefaultEnterpriseMeta(),
							},
						},
					},
				},
				EnterpriseMeta: *DefaultEnterpriseMeta(),
			},
		},
		{
			name: "empty service namespace defaults to entry namespace",
			entry: IngressGatewayConfigEntry{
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
			expected: IngressGatewayConfigEntry{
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
		},
		{
			name: "service namespace and entry namespace can differ",
			entry: IngressGatewayConfigEntry{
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
			expected: IngressGatewayConfigEntry{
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
		},
		{
			name: "service namespace should end up lower case when not merged",
			entry: IngressGatewayConfigEntry{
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
			expected: IngressGatewayConfigEntry{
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
				EnterpriseMeta: *DefaultEnterpriseMeta(),
			},
		},
	}

	for _, test := range cases {
		// We explicitly copy the variable for the range statement so that can run
		// tests in parallel.
		tc := test
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := tc.entry.Normalize()
			require.NoError(t, err)
			require.Equal(t, tc.expected, tc.entry)
		})
	}
}

func TestIngressConfigEntry_Validate_Namespaces(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		entry     IngressGatewayConfigEntry
		expectErr string
	}{
		{
			name: "wildcard namespace on a service",
			entry: IngressGatewayConfigEntry{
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
			expectErr: "Wildcard namespace is not supported",
		},
	}

	for _, test := range cases {
		// We explicitly copy the variable for the range statement so that can run
		// tests in parallel.
		tc := test
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := tc.entry.Validate()
			if tc.expectErr != "" {
				require.Error(t, err)
				requireContainsLower(t, err.Error(), tc.expectErr)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func TestTerminatingConfigEntry_Normalize_Namespaces(t *testing.T) {
	t.Parallel()

	customMeta := EnterpriseMeta{Namespace: "custom"}
	otherMeta := EnterpriseMeta{Namespace: "other"}

	cases := []struct {
		name     string
		entry    TerminatingGatewayConfigEntry
		expected TerminatingGatewayConfigEntry
	}{
		{
			name: "empty service and entry namespaces default to default namespace",
			entry: TerminatingGatewayConfigEntry{
				Kind: "terminating-gateway",
				Name: "terminating-gw",
				Services: []LinkedService{
					{
						Name: "foo",
					},
				},
			},
			expected: TerminatingGatewayConfigEntry{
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
		},
		{
			name: "empty service namespace defaults to entry namespace",
			entry: TerminatingGatewayConfigEntry{
				Kind:           "terminating-gateway",
				Name:           "terminating-gw",
				EnterpriseMeta: customMeta,
				Services: []LinkedService{
					{
						Name: "foo",
					},
				},
			},
			expected: TerminatingGatewayConfigEntry{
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
		},
		{
			name: "service namespace and entry namespace can differ",
			entry: TerminatingGatewayConfigEntry{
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
			expected: TerminatingGatewayConfigEntry{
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
		},
		{
			name: "service namespace should end up lower case when not merged",
			entry: TerminatingGatewayConfigEntry{
				Kind: "terminating-gateway",
				Name: "terminating-gw",
				Services: []LinkedService{
					{
						Name:           "foo",
						EnterpriseMeta: EnterpriseMeta{Namespace: "LoWeRcAse"},
					},
				},
			},
			expected: TerminatingGatewayConfigEntry{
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
		},
	}

	for _, test := range cases {
		// We explicitly copy the variable for the range statement so that can run
		// tests in parallel.
		tc := test
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := tc.entry.Normalize()
			require.NoError(t, err)
			require.Equal(t, tc.expected, tc.entry)
		})
	}
}

func TestTerminatingConfigEntry_Validate_Namespaces(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		entry     TerminatingGatewayConfigEntry
		expectErr string
	}{
		{
			name: "wildcard namespace on a service",
			entry: TerminatingGatewayConfigEntry{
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
			expectErr: "Wildcard namespace is not supported",
		},
	}

	for _, test := range cases {
		// We explicitly copy the variable for the range statement so that can run
		// tests in parallel.
		tc := test
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			err := tc.entry.Validate()
			if tc.expectErr != "" {
				require.Error(t, err)
				requireContainsLower(t, err.Error(), tc.expectErr)
			} else {
				require.NoError(t, err)
			}
		})
	}
}
