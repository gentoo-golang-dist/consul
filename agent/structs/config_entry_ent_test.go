//go:build consulent
// +build consulent

package structs

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/hashicorp/hcl"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/envoyextensions/enterprise/localratelimiter"
)

func TestConfigEntry_Enterprise(t *testing.T) {
	cases := map[string]configEntryTestcase{
		"proxy config has invalid PrioritizeByLocality": {
			entry: &ProxyConfigEntry{
				Name:                 "global",
				PrioritizeByLocality: &ServiceResolverPrioritizeByLocality{Mode: "bad"},
			},
			validateErr: `Prioritize-by-locality mode must be one of '', 'none', or 'failover'`,
		},
		"proxy config has valid PrioritizeByLocality": {
			entry: &ProxyConfigEntry{
				Name:                 "global",
				PrioritizeByLocality: &ServiceResolverPrioritizeByLocality{Mode: "failover"},
			},
			expected: &ProxyConfigEntry{
				Name:                 ProxyConfigGlobal,
				Kind:                 ProxyDefaults,
				PrioritizeByLocality: &ServiceResolverPrioritizeByLocality{Mode: "failover"},
				EnterpriseMeta:       *acl.DefaultEnterpriseMeta(),
			},
		},
	}
	testConfigEntryNormalizeAndValidate(t, cases)
}

func TestEnterprise_ServiceConfigEntry(t *testing.T) {
	defaultMeta := DefaultEnterpriseMetaInDefaultPartition()

	cases := map[string]configEntryTestcase{
		// ===== PARTITIONS =====
		"upstream config defaults with partition": {
			entry: &ServiceConfigEntry{
				Name: "web",
				UpstreamConfig: &UpstreamConfiguration{
					Defaults: &UpstreamConfig{
						EnterpriseMeta: acl.EnterpriseMeta{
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
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "",
				},
				UpstreamConfig: &UpstreamConfiguration{
					Overrides: []*UpstreamConfig{
						{
							Name: "random",
							EnterpriseMeta: acl.EnterpriseMeta{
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
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "other",
				},
				UpstreamConfig: &UpstreamConfiguration{
					Overrides: []*UpstreamConfig{
						{
							Name: "random",
							EnterpriseMeta: acl.EnterpriseMeta{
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
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "other",
					Namespace: acl.DefaultNamespaceName,
				},
				UpstreamConfig: &UpstreamConfiguration{
					Overrides: []*UpstreamConfig{
						{
							Name: "random",
							EnterpriseMeta: acl.EnterpriseMeta{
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
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: acl.DefaultPartitionName,
				},
				UpstreamConfig: &UpstreamConfiguration{
					Overrides: []*UpstreamConfig{
						{
							Name: "random",
							EnterpriseMeta: acl.EnterpriseMeta{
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
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: acl.DefaultPartitionName,
				},
				UpstreamConfig: &UpstreamConfiguration{
					Overrides: []*UpstreamConfig{
						{
							Name: "random",
							EnterpriseMeta: acl.EnterpriseMeta{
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
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "other",
				},
				UpstreamConfig: &UpstreamConfiguration{
					Overrides: []*UpstreamConfig{
						{
							Name: "random",
							EnterpriseMeta: acl.EnterpriseMeta{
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
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "other",
				},
				UpstreamConfig: &UpstreamConfiguration{
					Overrides: []*UpstreamConfig{
						{
							Name: "random",
							EnterpriseMeta: acl.EnterpriseMeta{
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
						EnterpriseMeta: acl.EnterpriseMeta{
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
				EnterpriseMeta: acl.EnterpriseMeta{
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
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: acl.DefaultPartitionName,
					Namespace: "other",
				},
				UpstreamConfig: &UpstreamConfiguration{
					Overrides: []*UpstreamConfig{
						{
							Name: "random",
							EnterpriseMeta: acl.EnterpriseMeta{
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
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: "other",
				},
				UpstreamConfig: &UpstreamConfiguration{
					Overrides: []*UpstreamConfig{
						{
							Name: "random",
							EnterpriseMeta: acl.EnterpriseMeta{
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
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: acl.DefaultPartitionName,
					Namespace: "other",
				},
				UpstreamConfig: &UpstreamConfiguration{
					Overrides: []*UpstreamConfig{
						{
							Name: "random",
							EnterpriseMeta: acl.EnterpriseMeta{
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
							EnterpriseMeta: acl.EnterpriseMeta{Namespace: "LoWeRcAse"},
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
							EnterpriseMeta: acl.EnterpriseMeta{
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
							EnterpriseMeta: acl.EnterpriseMeta{Namespace: "*"},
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
		EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
	}

	barWeb := ConfigEntryQuery{
		Kind:           ServiceDefaults,
		Name:           "web",
		Datacenter:     "dc1",
		EnterpriseMeta: acl.EnterpriseMeta{Namespace: "bar"},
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
								EnterpriseMeta: acl.EnterpriseMeta{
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
								EnterpriseMeta: acl.EnterpriseMeta{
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
						EnterpriseMeta: acl.EnterpriseMeta{Namespace: "finance"},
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
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "bizdev"},
				Sources: []*SourceIntention{
					{
						Name:           "foo",
						EnterpriseMeta: acl.EnterpriseMeta{Namespace: "default"},
						Action:         "deny",
						Type:           "consul",
						Description:    "foo desc",
					},
					{
						Name:           "bar",
						EnterpriseMeta: acl.EnterpriseMeta{Namespace: "search"},
						Action:         "allow",
						Description:    "bar desc",
					},
					{
						Name:           "gir",
						EnterpriseMeta: acl.EnterpriseMeta{Namespace: ""},
						Action:         "allow",
						Description:    "gir desc",
					},
					{
						Name:           "*",
						EnterpriseMeta: acl.EnterpriseMeta{Namespace: ""},
						Action:         "deny",
						Description:    "wild desc",
					},
					{
						Name:           "*",
						EnterpriseMeta: acl.EnterpriseMeta{Namespace: "*"},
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
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "bizdev"},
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
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "*"},
				Sources: []*SourceIntention{
					{
						Name:   "foo",
						Action: "deny",
					},
				},
			},
		},
		{
			name: "exported-services: wildcard namespace",
			snake: `
				kind = "exported-services"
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
				Kind = "exported-services"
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
			expect: &ExportedServicesConfigEntry{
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
				EnterpriseMeta: acl.EnterpriseMeta{Partition: "foo"},
			},
		},
		{
			name: "service-router: kitchen sink",
			snake: `
				kind = "service-router"
				name = "main"
				meta {
					"foo" = "bar"
					"gir" = "zim"
				}
				routes = [
					{
						match {
							http {
								path_exact = "/foo"
								header = [
									{
										name = "debug1"
										present = true
									},
									{
										name = "debug2"
										present = false
										invert = true
									},
									{
										name = "debug3"
										exact = "1"
									},
									{
										name = "debug4"
										prefix = "aaa"
									},
									{
										name = "debug5"
										suffix = "bbb"
									},
									{
										name = "debug6"
										regex = "a.*z"
									},
								]
							}
						}
						destination {
						  service                  = "carrot"
						  service_subset           = "kale"
						  namespace                = "leek"
						  partition                = "chard"
						  prefix_rewrite           = "/alternate"
						  request_timeout          = "99s"
						  num_retries              = 12345
						  retry_on_connect_failure = true
						  retry_on_status_codes    = [401, 209]
							request_headers {
								add {
									x-foo = "bar"
								}
								set {
									bar = "baz"
								}
								remove = ["qux"]
							}
							response_headers {
								add {
									x-foo = "bar"
								}
								set {
									bar = "baz"
								}
								remove = ["qux"]
							}
						}
					},
					{
						match {
							http {
								path_prefix = "/foo"
								methods = [ "GET", "DELETE" ]
								query_param = [
									{
										name = "hack1"
										present = true
									},
									{
										name = "hack2"
										exact = "1"
									},
									{
										name = "hack3"
										regex = "a.*z"
									},
								]
							}
						}
					},
					{
						match {
							http {
								path_regex = "/foo"
							}
						}
					},
				]
			`,
			camel: `
				Kind = "service-router"
				Name = "main"
				Meta {
					"foo" = "bar"
					"gir" = "zim"
				}
				Routes = [
					{
						Match {
							HTTP {
								PathExact = "/foo"
								Header = [
									{
										Name = "debug1"
										Present = true
									},
									{
										Name = "debug2"
										Present = false
										Invert = true
									},
									{
										Name = "debug3"
										Exact = "1"
									},
									{
										Name = "debug4"
										Prefix = "aaa"
									},
									{
										Name = "debug5"
										Suffix = "bbb"
									},
									{
										Name = "debug6"
										Regex = "a.*z"
									},
								]
							}
						}
						Destination {
						  Service               = "carrot"
						  ServiceSubset         = "kale"
						  Namespace             = "leek"
						  Partition             = "chard"
						  PrefixRewrite         = "/alternate"
						  RequestTimeout        = "99s"
						  NumRetries            = 12345
						  RetryOnConnectFailure = true
						  RetryOnStatusCodes    = [401, 209]
							RequestHeaders {
								Add {
									x-foo = "bar"
								}
								Set {
									bar = "baz"
								}
								Remove = ["qux"]
							}
							ResponseHeaders {
								Add {
									x-foo = "bar"
								}
								Set {
									bar = "baz"
								}
								Remove = ["qux"]
							}
						}
					},
					{
						Match {
							HTTP {
								PathPrefix = "/foo"
								Methods = [ "GET", "DELETE" ]
								QueryParam = [
									{
										Name = "hack1"
										Present = true
									},
									{
										Name = "hack2"
										Exact = "1"
									},
									{
										Name = "hack3"
										Regex = "a.*z"
									},
								]
							}
						}
					},
					{
						Match {
							HTTP {
								PathRegex = "/foo"
							}
						}
					},
				]
			`,
			expect: &ServiceRouterConfigEntry{
				Kind: "service-router",
				Name: "main",
				Meta: map[string]string{
					"foo": "bar",
					"gir": "zim",
				},
				Routes: []ServiceRoute{
					{
						Match: &ServiceRouteMatch{
							HTTP: &ServiceRouteHTTPMatch{
								PathExact: "/foo",
								Header: []ServiceRouteHTTPMatchHeader{
									{
										Name:    "debug1",
										Present: true,
									},
									{
										Name:    "debug2",
										Present: false,
										Invert:  true,
									},
									{
										Name:  "debug3",
										Exact: "1",
									},
									{
										Name:   "debug4",
										Prefix: "aaa",
									},
									{
										Name:   "debug5",
										Suffix: "bbb",
									},
									{
										Name:  "debug6",
										Regex: "a.*z",
									},
								},
							},
						},
						Destination: &ServiceRouteDestination{
							Service:               "carrot",
							ServiceSubset:         "kale",
							Namespace:             "leek",
							Partition:             "chard",
							PrefixRewrite:         "/alternate",
							RequestTimeout:        99 * time.Second,
							NumRetries:            12345,
							RetryOnConnectFailure: true,
							RetryOnStatusCodes:    []uint32{401, 209},
							RequestHeaders: &HTTPHeaderModifiers{
								Add:    map[string]string{"x-foo": "bar"},
								Set:    map[string]string{"bar": "baz"},
								Remove: []string{"qux"},
							},
							ResponseHeaders: &HTTPHeaderModifiers{
								Add:    map[string]string{"x-foo": "bar"},
								Set:    map[string]string{"bar": "baz"},
								Remove: []string{"qux"},
							},
						},
					},
					{
						Match: &ServiceRouteMatch{
							HTTP: &ServiceRouteHTTPMatch{
								PathPrefix: "/foo",
								Methods:    []string{"GET", "DELETE"},
								QueryParam: []ServiceRouteHTTPMatchQueryParam{
									{
										Name:    "hack1",
										Present: true,
									},
									{
										Name:  "hack2",
										Exact: "1",
									},
									{
										Name:  "hack3",
										Regex: "a.*z",
									},
								},
							},
						},
					},
					{
						Match: &ServiceRouteMatch{
							HTTP: &ServiceRouteHTTPMatch{
								PathRegex: "/foo",
							},
						},
					},
				},
			},
		},
		{
			name: "service-splitter: kitchen sink",
			snake: `
				kind = "service-splitter"
				name = "main"
				meta {
					"foo" = "bar"
					"gir" = "zim"
				}
				splits = [
				  {
						weight        = 99.1
						service_subset = "v1"
						request_headers {
							add {
								foo = "bar"
							}
							set {
								bar = "baz"
							}
							remove = ["qux"]
						}
						response_headers {
							add {
								foo = "bar"
							}
							set {
								bar = "baz"
							}
							remove = ["qux"]
						}
				  },
				  {
						weight    = 0.9
						service   = "other"
						namespace = "alt"
						partition = "west",
				  },
				]
			`,
			camel: `
				Kind = "service-splitter"
				Name = "main"
				Meta {
					"foo" = "bar"
					"gir" = "zim"
				}
				Splits = [
				  {
						Weight        = 99.1
						ServiceSubset = "v1"
						RequestHeaders {
							Add {
								foo = "bar"
							}
							Set {
								bar = "baz"
							}
							Remove = ["qux"]
						}
						ResponseHeaders {
							Add {
								foo = "bar"
							}
							Set {
								bar = "baz"
							}
							Remove = ["qux"]
						}
				  },
				  {
						Weight    = 0.9
						Service   = "other"
						Namespace = "alt"
						Partition = "west"
				  },
				]
			`,
			expect: &ServiceSplitterConfigEntry{
				Kind: ServiceSplitter,
				Name: "main",
				Meta: map[string]string{
					"foo": "bar",
					"gir": "zim",
				},
				Splits: []ServiceSplit{
					{
						Weight:        99.1,
						ServiceSubset: "v1",
						RequestHeaders: &HTTPHeaderModifiers{
							Add:    map[string]string{"foo": "bar"},
							Set:    map[string]string{"bar": "baz"},
							Remove: []string{"qux"},
						},
						ResponseHeaders: &HTTPHeaderModifiers{
							Add:    map[string]string{"foo": "bar"},
							Set:    map[string]string{"bar": "baz"},
							Remove: []string{"qux"},
						},
					},
					{
						Weight:    0.9,
						Service:   "other",
						Namespace: "alt",
						Partition: "west",
					},
				},
			},
		},
		{
			name: "service-resolver: redirect",
			snake: `
				kind = "service-resolver"
				name = "main"
				prioritize_by_locality {
					mode = "failover"
				}
				redirect {
					service = "other"
					service_subset = "backup"
					namespace = "alt"
					partition = "west"
					datacenter = "dc9"
				}
			`,
			camel: `
				Kind = "service-resolver"
				Name = "main"
				PrioritizeByLocality {
					Mode = "failover"
				}
				Redirect {
					Service = "other"
					ServiceSubset = "backup"
					Namespace = "alt"
					Partition = "west"
					Datacenter = "dc9"
				}
			`,
			expect: &ServiceResolverConfigEntry{
				Kind: "service-resolver",
				Name: "main",
				PrioritizeByLocality: &ServiceResolverPrioritizeByLocality{
					Mode: "failover",
				},
				Redirect: &ServiceResolverRedirect{
					Service:       "other",
					ServiceSubset: "backup",
					Namespace:     "alt",
					Partition:     "west",
					Datacenter:    "dc9",
				},
			},
		},
		{
			name: "control-plane-request-limit",
			snake: `
				kind = "control-plane-request-limit"
				name = "foo"
				meta {
					"foo" = "bar"
					"gir" = "zim"
				}
				readrate = 500.0
				writerate = 500.0
				ACL {
					readrate = 50.0
					writerate = 10.0
				}
			`,
			camel: `
				Kind = "control-plane-request-limit"
				Name = "foo"
				Meta {
					"foo" = "bar"
					"gir" = "zim"
				}
				ReadRate = 500.0
				WriteRate = 500.0
				ACL {
					ReadRate = 50.0
					WriteRate = 10.0
				}
			`,
			expect: &RateLimitIPConfigEntry{
				Kind: "control-plane-request-limit",
				Name: "foo",
				Meta: map[string]string{
					"foo": "bar",
					"gir": "zim",
				},
				ReadRate:  500.0,
				WriteRate: 500.0,
				ACL: &ReadWriteRatesConfig{
					ReadRate:  50.0,
					WriteRate: 10.0,
				},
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

func TestRateLimitConfig_ToEnvoyExtension(t *testing.T) {
	type fields struct {
		RequestsPerSecond int
		RequestsMaxBurst  int
		Routes            []InstanceLevelRouteRateLimits
	}
	tests := []struct {
		name   string
		config RateLimits
		want   *EnvoyExtension
	}{
		{
			name:   "returns nil correctly",
			config: RateLimits{},
			want:   nil,
		},
		{
			name: "converts correctly",
			config: RateLimits{
				InstanceLevel: InstanceLevelRateLimits{
					RequestsPerSecond: 1234,
					RequestsMaxBurst:  2345,
					Routes: []InstanceLevelRouteRateLimits{
						{
							PathPrefix:        "/",
							RequestsPerSecond: 3333,
							RequestsMaxBurst:  4444,
						},
					},
				},
			},
			want: &EnvoyExtension{
				Name:     localratelimiter.Name,
				Required: true,
				Arguments: map[string]any{
					"Local": map[string]any{
						"RequestsPerSecond":       1234,
						"RequestsMaxBurst":        2345,
						"RequestsPercentEnabled":  100,
						"RequestsPercentEnforced": 100,
						"Routes": []map[string]any{
							{
								"PathExact":               "",
								"PathPrefix":              "/",
								"PathRegex":               "",
								"RequestsPerSecond":       3333,
								"RequestsMaxBurst":        4444,
								"RequestsPercentEnabled":  100,
								"RequestsPercentEnforced": 100,
							},
						},
					},
				},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, tt.config.ToEnvoyExtension())
		})
	}
}

func Test_GetLocalUpstreamIDs(t *testing.T) {
	sn := func(n, p, ns string) ServiceName {
		return ServiceName{
			Name:           n,
			EnterpriseMeta: acl.EnterpriseMeta{Partition: p, Namespace: ns},
		}
	}
	si := func(i, p, ns string) ServiceID {
		return ServiceID{
			ID:             i,
			EnterpriseMeta: acl.EnterpriseMeta{Partition: p, Namespace: ns},
		}
	}

	cases := map[string]struct {
		input  *ServiceConfigRequest
		expect []ServiceID
	}{
		"no_upstreams": {
			input: &ServiceConfigRequest{
				Name: "svc",
			},
			expect: nil,
		},
		"mixed_upstreams_with_normalization": {
			input: &ServiceConfigRequest{
				Name:           "svc",
				EnterpriseMeta: acl.EnterpriseMeta{Partition: "inherited-p", Namespace: "inherited-ns"},
				UpstreamServiceNames: []PeeredServiceName{
					{ServiceName: sn("a", "p1", "ns1")},
					{ServiceName: sn("b", "p1", "")},
					{ServiceName: sn("c", "", "ns1")},
					{ServiceName: sn("d", "", "")},
					{Peer: "p", ServiceName: sn("e", "", "")},
				},
			},
			expect: []ServiceID{
				si("a", "p1", "ns1"),
				si("b", "p1", "inherited-ns"),
				si("c", "inherited-p", "ns1"),
				si("d", "inherited-p", "inherited-ns"),
			},
		},
		"empty_entmeta_normalization": {
			input: &ServiceConfigRequest{
				Name:           "svc",
				EnterpriseMeta: acl.EnterpriseMeta{},
				UpstreamServiceNames: []PeeredServiceName{
					{ServiceName: sn("a", "p1", "ns1")},
					{ServiceName: sn("b", "p1", "")},
					{ServiceName: sn("c", "", "ns1")},
					{ServiceName: sn("d", "", "")},
					{Peer: "p", ServiceName: sn("e", "", "")},
				},
			},
			expect: []ServiceID{
				si("a", "p1", "ns1"),
				si("b", "p1", "default"),
				si("c", "default", "ns1"),
				si("d", "default", "default"),
			},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			before, err := json.Marshal(tc.input)
			require.NoError(t, err)
			// Ensure the correct output
			require.Equal(t, tc.expect, tc.input.GetLocalUpstreamIDs())
			after, err := json.Marshal(tc.input)
			require.NoError(t, err)
			// Ensure the input data is not modified.
			require.Equal(t, before, after)
		})
	}
}
