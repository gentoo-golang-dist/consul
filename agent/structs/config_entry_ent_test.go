//go:build consulent
// +build consulent

package structs

import (
	"testing"

	"github.com/hashicorp/hcl"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
)

func TestEnterprise_ServiceConfigEntry(t *testing.T) {
	defaultMeta := DefaultEnterpriseMetaInDefaultPartition()

	cases := map[string]configEntryTestcase{
		// ===== PARTITIONS =====
		"upstream config defaults with partition": {
			entry: &ServiceConfigEntry{
				Name: "web",
				UpstreamConfig: &UpstreamConfiguration{
					Defaults: &UpstreamConfig{
						EnterpriseMeta: EnterpriseMeta{
							Partition: "other",
						},
						Protocol: "http2",
					},
				},
			},
			validateErr: `error in upstream defaults: Partition must be empty`,
		},
		"normalize: empty config entry partition or upstream config partitions are normalized to the default": {
			entry: &ServiceConfigEntry{
				Name: "web",
				EnterpriseMeta: EnterpriseMeta{
					Partition: "",
				},
				UpstreamConfig: &UpstreamConfiguration{
					Overrides: []*UpstreamConfig{
						{
							Name: "random",
							EnterpriseMeta: EnterpriseMeta{
								Partition: "",
							},
							Protocol: "grpc",
						},
					},
				},
			},
			expected: &ServiceConfigEntry{
				Name:           "web",
				Kind:           ServiceDefaults,
				EnterpriseMeta: *defaultMeta,
				UpstreamConfig: &UpstreamConfiguration{
					Overrides: []*UpstreamConfig{
						{
							Name:           "random",
							EnterpriseMeta: *defaultMeta,
							Protocol:       "grpc",
						},
					},
				},
			},
		},
		"normalize: upstream config partitions are normalized to the config entry's partition": {
			entry: &ServiceConfigEntry{
				Name: "web",
				EnterpriseMeta: EnterpriseMeta{
					Partition: "other",
				},
				UpstreamConfig: &UpstreamConfiguration{
					Overrides: []*UpstreamConfig{
						{
							Name: "random",
							EnterpriseMeta: EnterpriseMeta{
								Partition: "",
							},
							Protocol: "grpc",
						},
					},
				},
			},
			expected: &ServiceConfigEntry{
				Name: "web",
				Kind: ServiceDefaults,
				EnterpriseMeta: EnterpriseMeta{
					Partition: "other",
					Namespace: acl.DefaultNamespaceName,
				},
				UpstreamConfig: &UpstreamConfiguration{
					Overrides: []*UpstreamConfig{
						{
							Name: "random",
							EnterpriseMeta: EnterpriseMeta{
								Partition: "other",
								Namespace: acl.DefaultNamespaceName,
							},
							Protocol: "grpc",
						},
					},
				},
			},
		},
		"default partition can have upstream configs in that partition": {
			entry: &ServiceConfigEntry{
				Name: "web",
				EnterpriseMeta: EnterpriseMeta{
					Partition: acl.DefaultPartitionName,
				},
				UpstreamConfig: &UpstreamConfiguration{
					Overrides: []*UpstreamConfig{
						{
							Name: "random",
							EnterpriseMeta: EnterpriseMeta{
								Partition: acl.DefaultPartitionName,
							},
							Protocol: "grpc",
						},
					},
				},
			},
		},
		"default partition can have upstream configs in other partitions": {
			entry: &ServiceConfigEntry{
				Name: "web",
				EnterpriseMeta: EnterpriseMeta{
					Partition: acl.DefaultPartitionName,
				},
				UpstreamConfig: &UpstreamConfiguration{
					Overrides: []*UpstreamConfig{
						{
							Name: "random",
							EnterpriseMeta: EnterpriseMeta{
								Partition: "other",
							},
							Protocol: "grpc",
						},
					},
				},
			},
		},
		"named partition can have upstream configs in that partition": {
			entry: &ServiceConfigEntry{
				Name: "web",
				EnterpriseMeta: EnterpriseMeta{
					Partition: "other",
				},
				UpstreamConfig: &UpstreamConfiguration{
					Overrides: []*UpstreamConfig{
						{
							Name: "random",
							EnterpriseMeta: EnterpriseMeta{
								Partition: "other",
							},
							Protocol: "grpc",
						},
					},
				},
			},
		},
		"named partition can have upstream configs in other partitions": {
			entry: &ServiceConfigEntry{
				Name: "web",
				EnterpriseMeta: EnterpriseMeta{
					Partition: "other",
				},
				UpstreamConfig: &UpstreamConfiguration{
					Overrides: []*UpstreamConfig{
						{
							Name: "random",
							EnterpriseMeta: EnterpriseMeta{
								Partition: "random",
							},
							Protocol: "grpc",
						},
					},
				},
			},
		},
		// ===== NAMESPACES =====
		"upstream config defaults with namespace": {
			entry: &ServiceConfigEntry{
				Name: "web",
				UpstreamConfig: &UpstreamConfiguration{
					Defaults: &UpstreamConfig{
						EnterpriseMeta: EnterpriseMeta{
							Namespace: "other",
						},
						Protocol: "http2",
					},
				},
			},
			validateErr: `error in upstream defaults: Namespace must be empty`,
		},
		"normalize: empty upstream config namespace and entry namespace defaults to default namespace": {
			entry: &ServiceConfigEntry{
				Name: "web",
				UpstreamConfig: &UpstreamConfiguration{
					Overrides: []*UpstreamConfig{
						{
							Name:     "random",
							Protocol: "grpc",
						},
					},
				},
			},
			expected: &ServiceConfigEntry{
				Name:           "web",
				Kind:           ServiceDefaults,
				EnterpriseMeta: *defaultMeta,
				UpstreamConfig: &UpstreamConfiguration{
					Overrides: []*UpstreamConfig{
						{
							Name:           "random",
							EnterpriseMeta: *defaultMeta,
							Protocol:       "grpc",
						},
					},
				},
			},
			normalizeOnly: true,
		},
		"normalize: empty upstream config namespace defaults to entry namespace": {
			entry: &ServiceConfigEntry{
				Name: "web",
				EnterpriseMeta: EnterpriseMeta{
					Namespace: "other",
				},
				UpstreamConfig: &UpstreamConfiguration{
					Overrides: []*UpstreamConfig{
						{
							Name:     "random",
							Protocol: "grpc",
						},
					},
				},
			},
			expected: &ServiceConfigEntry{
				Name: "web",
				Kind: ServiceDefaults,
				EnterpriseMeta: EnterpriseMeta{
					Partition: acl.DefaultPartitionName,
					Namespace: "other",
				},
				UpstreamConfig: &UpstreamConfiguration{
					Overrides: []*UpstreamConfig{
						{
							Name: "random",
							EnterpriseMeta: EnterpriseMeta{
								Partition: acl.DefaultPartitionName,
								Namespace: "other",
							},
							Protocol: "grpc",
						},
					},
				},
			},
			normalizeOnly: true,
		},
		"normalize: upstream config namespace and entry namespace can differ": {
			entry: &ServiceConfigEntry{
				Name: "web",
				EnterpriseMeta: EnterpriseMeta{
					Namespace: "other",
				},
				UpstreamConfig: &UpstreamConfiguration{
					Overrides: []*UpstreamConfig{
						{
							Name: "random",
							EnterpriseMeta: EnterpriseMeta{
								Namespace: "custom",
							},
							Protocol: "grpc",
						},
					},
				},
			},
			expected: &ServiceConfigEntry{
				Name: "web",
				Kind: ServiceDefaults,
				EnterpriseMeta: EnterpriseMeta{
					Partition: acl.DefaultPartitionName,
					Namespace: "other",
				},
				UpstreamConfig: &UpstreamConfiguration{
					Overrides: []*UpstreamConfig{
						{
							Name: "random",
							EnterpriseMeta: EnterpriseMeta{
								Partition: acl.DefaultPartitionName,
								Namespace: "custom",
							},
							Protocol: "grpc",
						},
					},
				},
			},
			normalizeOnly: true,
		},
		"normalize: upstream config namespace should end up lower case when not merged": {
			entry: &ServiceConfigEntry{
				Name: "web",
				UpstreamConfig: &UpstreamConfiguration{
					Overrides: []*UpstreamConfig{
						{
							Name:           "random",
							EnterpriseMeta: EnterpriseMeta{Namespace: "LoWeRcAse"},
							Protocol:       "grpc",
						},
					},
				},
			},
			expected: &ServiceConfigEntry{
				Name:           "web",
				Kind:           ServiceDefaults,
				EnterpriseMeta: *defaultMeta,
				UpstreamConfig: &UpstreamConfiguration{
					Overrides: []*UpstreamConfig{
						{
							Name: "random",
							EnterpriseMeta: EnterpriseMeta{
								Partition: acl.DefaultPartitionName,
								Namespace: "lowercase",
							},
							Protocol: "grpc",
						},
					},
				},
			},
			normalizeOnly: true,
		},
		"wildcard namespace on an upstream config": {
			entry: &ServiceConfigEntry{
				Name: "web",
				UpstreamConfig: &UpstreamConfiguration{
					Overrides: []*UpstreamConfig{
						{
							Name:           "random",
							EnterpriseMeta: EnterpriseMeta{Namespace: "*"},
							Protocol:       "grpc",
						},
					},
				},
			},
			validateErr: "Wildcard namespace is not supported",
		},
		"wildcard name on an upstream config": {
			entry: &ServiceConfigEntry{
				Name: "web",
				UpstreamConfig: &UpstreamConfiguration{
					Overrides: []*UpstreamConfig{
						{
							Name:     "*",
							Protocol: "grpc",
						},
					},
				},
			},
			validateErr: "Wildcard name is not supported",
		},
	}
	testConfigEntryNormalizeAndValidate(t, cases)
}

func TestConfigEntryQuery_CacheKey_NamespacedServices(t *testing.T) {
	fooWeb := ConfigEntryQuery{
		Kind:           ServiceDefaults,
		Name:           "web",
		Datacenter:     "dc1",
		EnterpriseMeta: EnterpriseMeta{Namespace: "foo"},
	}

	barWeb := ConfigEntryQuery{
		Kind:           ServiceDefaults,
		Name:           "web",
		Datacenter:     "dc1",
		EnterpriseMeta: EnterpriseMeta{Namespace: "bar"},
	}

	fooWebInfo := fooWeb.CacheInfo()
	barWebInfo := barWeb.CacheInfo()

	require.NotEqual(t, fooWebInfo.Key, barWebInfo.Key)
}

// TestDecodeConfigEntry_Enterprise is the 'structs' mirror image of
// command/config/write/config_write_ent_test.go:TestParseConfigEntry_Enterprise
func TestDecodeConfigEntry_Enterprise(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name      string
		camel     string
		snake     string
		expect    ConfigEntry
		expectErr string
	}{
		{
			name: "ingress-gateway: kitchen sink",
			snake: `
				kind = "ingress-gateway"
				name = "ingress-web"
				listeners = [
				  {
					port     = 8080
					protocol = "http"
					services = [
					  {
						partition = "west"
						namespace = "frontend"
						name      = "web"
					  },
					  {
						name = "db"
					  }
					]
				  },
				  {
					port     = 9999
					protocol = "tcp"
					services = [
					  {
						partition = "central"
						namespace = "ops"
						name      = "mysql"
					  }
					]
				  },
				  {
					port     = 2234
					protocol = "tcp"
					services = [
					  {
						name = "postgres"
					  }
					]
				  }
				]
			`,
			camel: `
				Kind = "ingress-gateway"
				Name = "ingress-web"
				Listeners = [
				  {
					Port     = 8080
					Protocol = "http"
					Services = [
					  {
						Partition = "west"
						Namespace = "frontend"
						Name      = "web"
					  },
					  {
						Name = "db"
					  }
					]
				  },
				  {
					Port     = 9999
					Protocol = "tcp"
					Services = [
					  {
						Partition = "central"
						Namespace = "ops"
						Name      = "mysql"
					  }
					]
				  },
				  {
					Port     = 2234
					Protocol = "tcp"
					Services = [
					  {
						Name = "postgres"
					  }
					]
				  }
				]
			`,
			expect: &IngressGatewayConfigEntry{
				Kind: "ingress-gateway",
				Name: "ingress-web",
				Listeners: []IngressListener{
					{
						Port:     8080,
						Protocol: "http",
						Services: []IngressService{
							{
								Name: "web",
								EnterpriseMeta: EnterpriseMeta{
									Namespace: "frontend",
									Partition: "west",
								},
							},
							{
								Name: "db",
							},
						},
					},
					{
						Port:     9999,
						Protocol: "tcp",
						Services: []IngressService{
							{
								Name: "mysql",
								EnterpriseMeta: EnterpriseMeta{
									Namespace: "ops",
									Partition: "central",
								},
							},
						},
					},
					{
						Port:     2234,
						Protocol: "tcp",
						Services: []IngressService{
							{
								Name: "postgres",
							},
						},
					},
				},
			},
		},
		{
			name: "terminating-gateway: kitchen sink",
			snake: `
				kind = "terminating-gateway"
				name = "terminating-gw-west"
				services = [
					{
						namespace = "finance"
						name = "payments",
						ca_file = "/etc/payments/ca.pem",
						cert_file = "/etc/payments/cert.pem",
						key_file = "/etc/payments/tls.key",
						sni = "mydomain",
					},
					{
						name = "*",
						ca_file = "/etc/all/ca.pem",
						cert_file = "/etc/all/cert.pem",
						key_file = "/etc/all/tls.key",
						sni = "my-alt-domain",
					},
				]
			`,
			camel: `
				Kind = "terminating-gateway"
				Name = "terminating-gw-west"
				Services = [
					{
						Namespace = "finance"
						Name = "payments",
						CAFile = "/etc/payments/ca.pem",
						CertFile = "/etc/payments/cert.pem",
						KeyFile = "/etc/payments/tls.key",
						SNI = "mydomain",
					},
					{
						Name = "*",
						CAFile = "/etc/all/ca.pem",
						CertFile = "/etc/all/cert.pem",
						KeyFile = "/etc/all/tls.key",
						SNI = "my-alt-domain",
					},
				]
			`,
			expect: &TerminatingGatewayConfigEntry{
				Kind: "terminating-gateway",
				Name: "terminating-gw-west",
				Services: []LinkedService{
					{
						Name:           "payments",
						CAFile:         "/etc/payments/ca.pem",
						CertFile:       "/etc/payments/cert.pem",
						KeyFile:        "/etc/payments/tls.key",
						SNI:            "mydomain",
						EnterpriseMeta: EnterpriseMeta{Namespace: "finance"},
					},
					{
						Name:     "*",
						CAFile:   "/etc/all/ca.pem",
						CertFile: "/etc/all/cert.pem",
						KeyFile:  "/etc/all/tls.key",
						SNI:      "my-alt-domain",
					},
				},
			},
		},
		{
			name: "service-intentions: kitchen sink",
			snake: `
				kind      = "service-intentions"
				name      = "web"
				namespace = "bizdev"
				sources = [
				  {
					name        = "foo"
					namespace   = "default"
					action      = "deny"
					type        = "consul"
					description = "foo desc"
				  },
				  {
					name        = "bar"
					namespace   = "search"
					action      = "allow"
					description = "bar desc"
				  },
				  {
					name        = "gir"
					action      = "allow"
					description = "gir desc"
				  }
				]
				sources {
				  name        = "*"
				  action      = "deny"
				  description = "wild desc"
				}
				sources {
				  name        = "*"
				  namespace   = "*"
				  action      = "allow"
				  description = "double wild desc"
				}
			`,
			camel: `
				Kind      = "service-intentions"
				Name      = "web"
				Namespace = "bizdev"
				Sources = [
				  {
					Name        = "foo"
					Namespace   = "default"
					Action      = "deny"
					Type        = "consul"
					Description = "foo desc"
				  },
				  {
					Name        = "bar"
					Namespace   = "search"
					Action      = "allow"
					Description = "bar desc"
				  },
				  {
					Name        = "gir"
					Action      = "allow"
					Description = "gir desc"
				  }
				]
				Sources {
				  Name        = "*"
				  Action      = "deny"
				  Description = "wild desc"
				}
				Sources {
				  Name        = "*"
				  Namespace   = "*"
				  Action      = "allow"
				  Description = "double wild desc"
				}
			`,
			expect: &ServiceIntentionsConfigEntry{
				Kind:           "service-intentions",
				Name:           "web",
				EnterpriseMeta: EnterpriseMeta{Namespace: "bizdev"},
				Sources: []*SourceIntention{
					{
						Name:           "foo",
						EnterpriseMeta: EnterpriseMeta{Namespace: "default"},
						Action:         "deny",
						Type:           "consul",
						Description:    "foo desc",
					},
					{
						Name:           "bar",
						EnterpriseMeta: EnterpriseMeta{Namespace: "search"},
						Action:         "allow",
						Description:    "bar desc",
					},
					{
						Name:           "gir",
						EnterpriseMeta: EnterpriseMeta{Namespace: ""},
						Action:         "allow",
						Description:    "gir desc",
					},
					{
						Name:           "*",
						EnterpriseMeta: EnterpriseMeta{Namespace: ""},
						Action:         "deny",
						Description:    "wild desc",
					},
					{
						Name:           "*",
						EnterpriseMeta: EnterpriseMeta{Namespace: "*"},
						Action:         "allow",
						Description:    "double wild desc",
					},
				},
			},
		},
		{
			name: "service-intentions: wildcard destination",
			snake: `
				kind      = "service-intentions"
				name      = "*"
				namespace = "bizdev"
				sources {
				  name   = "foo"
				  action = "deny"
				}
			`,
			camel: `
				Kind      = "service-intentions"
				Name      = "*"
				Namespace = "bizdev"
				Sources {
				  Name   = "foo"
				  Action = "deny"
				}
			`,
			expect: &ServiceIntentionsConfigEntry{
				Kind:           "service-intentions",
				Name:           "*",
				EnterpriseMeta: EnterpriseMeta{Namespace: "bizdev"},
				Sources: []*SourceIntention{
					{
						Name:   "foo",
						Action: "deny",
					},
				},
			},
		},
		{
			name: "service-intentions: double wildcard destination",
			snake: `
				kind      = "service-intentions"
				name      = "*"
				namespace = "*"
				sources {
				  name   = "foo"
				  action = "deny"
				}
			`,
			camel: `
				Kind      = "service-intentions"
				Name      = "*"
				Namespace = "*"
				Sources {
				  Name   = "foo"
				  Action = "deny"
				}
			`,
			expect: &ServiceIntentionsConfigEntry{
				Kind:           "service-intentions",
				Name:           "*",
				EnterpriseMeta: EnterpriseMeta{Namespace: "*"},
				Sources: []*SourceIntention{
					{
						Name:   "foo",
						Action: "deny",
					},
				},
			},
		},
		{
			name: "partition-exports: wildcard namespace",
			snake: `
				kind = "partition-exports"
				name = "foo"
				partition = "foo"
				services = [
					{
						name = "web"
						namespace = "*"
						consumers = [
							{
								partition = "bar"
							}
						]
					},
				]
			`,
			camel: `
				Kind = "partition-exports"
				Name = "foo"
				Partition = "foo"
				Services = [
					{
						Name = "web"
						Namespace = "*"
						Consumers = [
							{
								Partition = "bar"
							}
						]
					}
				]
			`,
			expect: &PartitionExportsConfigEntry{
				Name: "foo",
				Services: []ExportedService{
					{
						Name:      "web",
						Namespace: "*",
						Consumers: []ServiceConsumer{
							{
								Partition: "bar",
							},
						},
					},
				},
				EnterpriseMeta: EnterpriseMeta{Partition: "foo"},
			},
		},
	} {
		tc := tc

		testbody := func(t *testing.T, body string) {
			t.Helper()

			var raw map[string]interface{}
			err := hcl.Decode(&raw, body)
			require.NoError(t, err)

			got, err := DecodeConfigEntry(raw)
			if tc.expectErr != "" {
				require.Nil(t, got)
				require.Error(t, err)
				requireContainsLower(t, err.Error(), tc.expectErr)
			} else {
				require.NoError(t, err)
				require.Equal(t, tc.expect, got)
			}
		}

		t.Run(tc.name+" (snake case)", func(t *testing.T) {
			testbody(t, tc.snake)
		})
		t.Run(tc.name+" (camel case)", func(t *testing.T) {
			testbody(t, tc.camel)
		})
	}
}
