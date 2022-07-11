//go:build consulent
// +build consulent

package write

import (
	"os"
	"testing"

	"github.com/hashicorp/consul/agent"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/command/helpers"
	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/mitchellh/cli"
	"github.com/stretchr/testify/require"
)

func TestConfigWrite_Enterprise(t *testing.T) {
	t.Parallel()

	a := agent.NewTestAgent(t, ``)
	defer a.Shutdown()
	client := a.Client()

	ui := cli.NewMockUi()
	c := New(ui)

	// Create a namespace.
	ns := client.Namespaces()
	if _, _, err := ns.Create(&api.Namespace{Name: "foo"}, nil); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Create a service entry in the default namespace.
	{
		f := testutil.TempFile(t, "config-write-svc-web.hcl")
		defer os.Remove(f.Name())
		_, err := f.WriteString(`
		Kind = "service-defaults"
		Name = "web"
		Protocol = "udp"
		`)

		require.NoError(t, err)

		args := []string{
			"-http-addr=" + a.HTTPAddr(),
			f.Name(),
		}

		code := c.Run(args)
		require.Empty(t, ui.ErrorWriter.String())
		require.Equal(t, 0, code)
	}

	// Create an entry with the same name in the foo namespace.
	{
		f := testutil.TempFile(t, "config-write-svc-web-ns.hcl")
		defer os.Remove(f.Name())
		_, err := f.WriteString(`
		Kind = "service-defaults"
		Name = "web"
		Protocol = "http"
		`)

		require.NoError(t, err)

		args := []string{
			"-http-addr=" + a.HTTPAddr(),
			"-namespace", "foo",
			f.Name(),
		}

		code := c.Run(args)
		require.Empty(t, ui.ErrorWriter.String())
		require.Equal(t, 0, code)
	}

	// Make sure we can read the right service entry with the namespace flag.
	{
		entry, _, err := client.ConfigEntries().Get("service-defaults", "web", nil)
		require.NoError(t, err)
		svc, ok := entry.(*api.ServiceConfigEntry)
		require.True(t, ok)
		require.Equal(t, api.ServiceDefaults, svc.Kind)
		require.Equal(t, "web", svc.Name)
		require.Equal(t, "udp", svc.Protocol)
	}
	{
		entry, _, err := client.ConfigEntries().Get("service-defaults", "web", &api.QueryOptions{Namespace: "foo"})
		require.NoError(t, err)
		svc, ok := entry.(*api.ServiceConfigEntry)
		require.True(t, ok)
		require.Equal(t, api.ServiceDefaults, svc.Kind)
		require.Equal(t, "web", svc.Name)
		require.Equal(t, "http", svc.Protocol)
	}
}

// TestParseConfigEntry_Enterprise is the 'api' mirror image of
// agent/structs/config_entry_ent_test.go:TestDecodeConfigEntry_Enterprise
func TestParseConfigEntry_Enterprise(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name             string
		camel, camelJSON string
		snake, snakeJSON string
		expect           api.ConfigEntry
		expectJSON       api.ConfigEntry
		expectErr        string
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
			snakeJSON: `
			{
				"kind": "ingress-gateway",
				"name": "ingress-web",
				"listeners": [
					{
						"port": 8080,
						"protocol": "http",
						"services": [
							{
								"partition": "west",
								"namespace": "frontend",
								"name": "web"
							},
							{
								"name": "db"
							}
						]
					},
					{
						"port": 9999,
						"protocol": "tcp",
						"services": [
							{
								"partition": "central",
								"namespace": "ops",
								"name": "mysql"
							}
						]
					},
					{
						"port": 2234,
						"protocol": "tcp",
						"services": [
							{
								"name": "postgres"
							}
						]
					}
				]
			}
			`,
			camelJSON: `
			{
				"Kind": "ingress-gateway",
				"Name": "ingress-web",
				"Listeners": [
					{
						"Port": 8080,
						"Protocol": "http",
						"Services": [
							{
								"Partition": "west",
								"Namespace": "frontend",
								"Name": "web"
							},
							{
								"Name": "db"
							}
						]
					},
					{
						"Port": 9999,
						"Protocol": "tcp",
						"Services": [
							{
								"Partition": "central",
								"Namespace": "ops",
								"Name": "mysql"
							}
						]
					},
					{
						"Port": 2234,
						"Protocol": "tcp",
						"Services": [
							{
								"Name": "postgres"
							}
						]
					}
				]
			}
			`,
			expect: &api.IngressGatewayConfigEntry{
				Kind: "ingress-gateway",
				Name: "ingress-web",
				Listeners: []api.IngressListener{
					{
						Port:     8080,
						Protocol: "http",
						Services: []api.IngressService{
							{
								Name:      "web",
								Namespace: "frontend",
								Partition: "west",
							},
							{
								Name: "db",
							},
						},
					},
					{
						Port:     9999,
						Protocol: "tcp",
						Services: []api.IngressService{
							{
								Name:      "mysql",
								Namespace: "ops",
								Partition: "central",
							},
						},
					},
					{
						Port:     2234,
						Protocol: "tcp",
						Services: []api.IngressService{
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
					name      = "payments",
					ca_file   = "/etc/payments/ca.pem",
					cert_file = "/etc/payments/cert.pem",
					key_file  = "/etc/payments/tls.key",
					sni       = "mydomain",
				  },
				  {
					name      = "*",
					ca_file   = "/etc/all/ca.pem",
					cert_file = "/etc/all/cert.pem",
					key_file  = "/etc/all/tls.key",
					sni       = "my-alt-domain",
				  },
				]
			`,
			camel: `
				Kind = "terminating-gateway"
				Name = "terminating-gw-west"
				Services = [
				  {
					Namespace = "finance"
					Name      = "payments",
					CAFile    = "/etc/payments/ca.pem",
					CertFile  = "/etc/payments/cert.pem",
					KeyFile   = "/etc/payments/tls.key",
					SNI       = "mydomain",
				  },
				  {
					Name     = "*",
					CAFile   = "/etc/all/ca.pem",
					CertFile = "/etc/all/cert.pem",
					KeyFile  = "/etc/all/tls.key",
					SNI      = "my-alt-domain",
				  },
				]
			`,
			snakeJSON: `
			{
				"kind": "terminating-gateway",
				"name": "terminating-gw-west",
				"services": [
					{
						"namespace": "finance",
						"name": "payments",
						"ca_file": "/etc/payments/ca.pem",
						"cert_file": "/etc/payments/cert.pem",
						"key_file": "/etc/payments/tls.key",
						"sni": "mydomain"
					},
					{
						"name": "*",
						"ca_file": "/etc/all/ca.pem",
						"cert_file": "/etc/all/cert.pem",
						"key_file": "/etc/all/tls.key",
						"sni": "my-alt-domain"
					}
				]
			}
			`,
			camelJSON: `
			{
				"Kind": "terminating-gateway",
				"Name": "terminating-gw-west",
				"Services": [
					{
						"Namespace": "finance",
						"Name": "payments",
						"CAFile": "/etc/payments/ca.pem",
						"CertFile": "/etc/payments/cert.pem",
						"KeyFile": "/etc/payments/tls.key",
						"SNI": "mydomain"
					},
					{
						"Name": "*",
						"CAFile": "/etc/all/ca.pem",
						"CertFile": "/etc/all/cert.pem",
						"KeyFile": "/etc/all/tls.key",
						"SNI": "my-alt-domain"
					}
				]
			}
			`,
			expect: &api.TerminatingGatewayConfigEntry{
				Kind: "terminating-gateway",
				Name: "terminating-gw-west",
				Services: []api.LinkedService{
					{
						Name:      "payments",
						CAFile:    "/etc/payments/ca.pem",
						CertFile:  "/etc/payments/cert.pem",
						KeyFile:   "/etc/payments/tls.key",
						SNI:       "mydomain",
						Namespace: "finance",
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
			snakeJSON: `
			{
				"kind": "service-intentions",
				"name": "web",
				"namespace": "bizdev",
				"sources": [
					{
						"name": "foo",
						"namespace": "default",
						"action": "deny",
						"type": "consul",
						"description": "foo desc"
					},
					{
						"name": "bar",
						"namespace": "search",
						"action": "allow",
						"description": "bar desc"
					},
					{
						"name": "gir",
						"action": "allow",
						"description": "gir desc"
					},
					{
						"name": "*",
						"action": "deny",
						"description": "wild desc"
					},
					{
						"name": "*",
						"namespace": "*",
						"action": "allow",
						"description": "double wild desc"
					}
				]
			}
			`,
			camelJSON: `
			{
				"Kind": "service-intentions",
				"Name": "web",
				"Namespace": "bizdev",
				"Sources": [
					{
						"Name": "foo",
						"Namespace": "default",
						"Action": "deny",
						"Type": "consul",
						"Description": "foo desc"
					},
					{
						"Name": "bar",
						"Namespace": "search",
						"Action": "allow",
						"Description": "bar desc"
					},
					{
						"Name": "gir",
						"Action": "allow",
						"Description": "gir desc"
					},
					{
						"Name": "*",
						"Action": "deny",
						"Description": "wild desc"
					},
					{
						"Name": "*",
						"Namespace": "*",
						"Action": "allow",
						"Description": "double wild desc"
					}
				]
			}
		`,
			expect: &api.ServiceIntentionsConfigEntry{
				Kind:      "service-intentions",
				Name:      "web",
				Namespace: "bizdev",
				Sources: []*api.SourceIntention{
					{
						Name:        "foo",
						Namespace:   "default",
						Action:      "deny",
						Type:        "consul",
						Description: "foo desc",
					},
					{
						Name:        "bar",
						Namespace:   "search",
						Action:      "allow",
						Description: "bar desc",
					},
					{
						Name:        "gir",
						Namespace:   "",
						Action:      "allow",
						Description: "gir desc",
					},
					{
						Name:        "*",
						Namespace:   "",
						Action:      "deny",
						Description: "wild desc",
					},
					{
						Name:        "*",
						Namespace:   "*",
						Action:      "allow",
						Description: "double wild desc",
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
			snakeJSON: `
			{
				"kind": "service-intentions",
				"name": "*",
				"namespace": "bizdev",
				"sources": [
					{
						"name": "foo",
						"action": "deny"
					}
				]
			}
			`,
			camelJSON: `
			{
				"Kind": "service-intentions",
				"Name": "*",
				"Namespace": "bizdev",
				"Sources": [
					{
						"Name": "foo",
						"Action": "deny"
					}
				]
			}
			`,
			expect: &api.ServiceIntentionsConfigEntry{
				Kind:      "service-intentions",
				Name:      "*",
				Namespace: "bizdev",
				Sources: []*api.SourceIntention{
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
			snakeJSON: `
			{
				"kind": "service-intentions",
				"name": "*",
				"namespace": "*",
				"sources": [
					{
						"name": "foo",
						"action": "deny"
					}
				]
			}
			`,
			camelJSON: `
			{
				"Kind": "service-intentions",
				"Name": "*",
				"Namespace": "*",
				"Sources": [
					{
						"Name": "foo",
						"Action": "deny"
					}
				]
			}
			`,
			expect: &api.ServiceIntentionsConfigEntry{
				Kind:      "service-intentions",
				Name:      "*",
				Namespace: "*",
				Sources: []*api.SourceIntention{
					{
						Name:   "foo",
						Action: "deny",
					},
				},
			},
		},
		{
			name: "exported-services: double wildcard destination",
			snake: `
				kind = "exported-services"
				name = "foo"
				services = [
					{
						name = "*"
						namespace = "*"
						consumers = [
							{
								partition = "bar"
							}
						]
					}
				]
			`,
			camel: `
				Kind = "exported-services"
				Name = "foo"
				Services = [
					{
						Name = "*"
						Namespace = "*"
						Consumers = [
							{
								Partition = "bar"
							}
						]
					}
				]
			`,
			snakeJSON: `
			{
				"kind": "exported-services",
				"name": "foo",
				"services": [
					{
						"name": "*",
						"namespace": "*",
						"consumers": [
							{
								"partition": "bar"
							}
						]
					}
				]
			}
			`,
			camelJSON: `
			{
				"Kind": "exported-services",
				"Name": "foo",
				"Services": [
					{
						"Name": "*",
						"Namespace": "*",
						"Consumers": [
							{
								"Partition": "bar"
							}
						]
					}
				]
			}
			`,
			expect: &api.ExportedServicesConfigEntry{
				Name: "foo",
				Services: []api.ExportedService{
					{
						Name:      "*",
						Namespace: "*",
						Consumers: []api.ServiceConsumer{
							{
								Partition: "bar",
							},
						},
					},
				},
			},
		},
	} {
		tc := tc

		testbody := func(t *testing.T, body string, expect api.ConfigEntry) {
			t.Helper()
			got, err := helpers.ParseConfigEntry(body)
			if tc.expectErr != "" {
				require.Nil(t, got)
				require.Error(t, err)
				requireContainsLower(t, err.Error(), tc.expectErr)
			} else {
				require.NoError(t, err)
				require.Equal(t, expect, got)
			}
		}

		t.Run(tc.name+" (hcl snake case)", func(t *testing.T) {
			testbody(t, tc.snake, tc.expect)
		})
		t.Run(tc.name+" (hcl camel case)", func(t *testing.T) {
			testbody(t, tc.camel, tc.expect)
		})
		if tc.snakeJSON != "" {
			t.Run(tc.name+" (json snake case)", func(t *testing.T) {
				if tc.expectJSON != nil {
					testbody(t, tc.snakeJSON, tc.expectJSON)
				} else {
					testbody(t, tc.snakeJSON, tc.expect)
				}
			})
		}
		if tc.camelJSON != "" {
			t.Run(tc.name+" (json camel case)", func(t *testing.T) {
				if tc.expectJSON != nil {
					testbody(t, tc.camelJSON, tc.expectJSON)
				} else {
					testbody(t, tc.camelJSON, tc.expect)
				}
			})
		}
	}
}
