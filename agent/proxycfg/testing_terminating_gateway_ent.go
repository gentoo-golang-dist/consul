//go:build consulent
// +build consulent

package proxycfg

import (
	"github.com/mitchellh/go-testing-interface"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
)

func TestConfigSnapshotTerminatingGatewayEnterpriseWithLambdaService(t testing.T, extraUpdateEvents ...UpdateEvent) *ConfigSnapshot {
	var (
		web   = structs.NewServiceName("web", &acl.EnterpriseMeta{Namespace: "web-ns", Partition: "web-part"})
		api   = structs.NewServiceName("api", &acl.EnterpriseMeta{Namespace: "api-ns"})
		db    = structs.NewServiceName("db", &acl.EnterpriseMeta{Partition: "db-part"})
		cache = structs.NewServiceName("cache", nil)
	)

	webNodes := TestUpstreamNodes(t, web.Name)
	webNodes[0].Service.Meta = map[string]string{"version": "1"}
	webNodes[1].Service.Meta = map[string]string{"version": "2"}

	apiNodes := structs.CheckServiceNodes{
		structs.CheckServiceNode{
			Node: &structs.Node{
				ID:         "api",
				Node:       "test1",
				Address:    "10.10.1.1",
				Datacenter: "dc1",
			},
			Service: &structs.NodeService{
				Service: "api",
				Address: "api.mydomain",
				Port:    8081,
			},
			Checks: structs.HealthChecks{
				{Status: "critical"},
			},
		},
	}

	dbNodes := structs.CheckServiceNodes{
		structs.CheckServiceNode{
			Node: &structs.Node{
				ID:         "db",
				Node:       "test4",
				Address:    "10.10.1.4",
				Datacenter: "dc1",
			},
			Service: &structs.NodeService{
				Service: "db",
				Address: "db.mydomain",
				Port:    8081,
			},
			Checks: structs.HealthChecks{
				{Status: "critical"},
			},
		},
	}

	cacheNodes := structs.CheckServiceNodes{
		{
			Node: &structs.Node{
				ID:         "cache",
				Node:       "test5",
				Address:    "10.10.1.5",
				Datacenter: "dc1",
			},
			Service: &structs.NodeService{
				Service: "cache",
				Address: "cache.mydomain",
				Port:    8081,
			},
		},
		{
			Node: &structs.Node{
				ID:         "cache",
				Node:       "test5",
				Address:    "10.10.1.5",
				Datacenter: "dc1",
			},
			Service: &structs.NodeService{
				Service: "cache",
				Address: "cache.mydomain",
				Port:    8081,
				Meta: map[string]string{
					"Env": "prod",
				},
			},
			Checks: structs.HealthChecks{
				{Status: "critical"},
			},
		},
	}

	updateEvents := append(extraUpdateEvents,
		UpdateEvent{
			CorrelationID: gatewayServicesWatchID,
			Result: &structs.IndexedGatewayServices{
				Services: []*structs.GatewayService{
					{
						Service: web,
						CAFile:  "ca.cert.pem",
					},
					{
						Service:  api,
						CAFile:   "ca.cert.pem",
						CertFile: "api.cert.pem",
						KeyFile:  "api.key.pem",
					},
					{
						Service: db,
					},
					{
						Service: cache,
					},
				},
			},
		},
		// ========
		UpdateEvent{
			CorrelationID: externalServiceIDPrefix + web.String(),
			Result: &structs.IndexedCheckServiceNodes{
				Nodes: webNodes,
			},
		},
		UpdateEvent{
			CorrelationID: externalServiceIDPrefix + api.String(),
			Result: &structs.IndexedCheckServiceNodes{
				Nodes: apiNodes,
			},
		},
		UpdateEvent{
			CorrelationID: externalServiceIDPrefix + db.String(),
			Result: &structs.IndexedCheckServiceNodes{
				Nodes: dbNodes,
			},
		},
		UpdateEvent{
			CorrelationID: externalServiceIDPrefix + cache.String(),
			Result: &structs.IndexedCheckServiceNodes{
				Nodes: cacheNodes,
			},
		},
		// ========
		UpdateEvent{
			CorrelationID: serviceConfigIDPrefix + web.String(),
			Result: &structs.ServiceConfigResponse{
				ProxyConfig: map[string]interface{}{"protocol": "http"},
				Meta: map[string]string{
					"serverless.consul.hashicorp.com/v1alpha1/lambda/enabled":             "true",
					"serverless.consul.hashicorp.com/v1alpha1/lambda/arn":                 "lambda-arn",
					"serverless.consul.hashicorp.com/v1alpha1/lambda/payload-passthrough": "true",
					"serverless.consul.hashicorp.com/v1alpha1/lambda/region":              "us-east-1",
					"serverless.consul.hashicorp.com/v1alpha1/lambda/invocation-mode":     "asynchronous",
				},
			},
		},
		UpdateEvent{
			CorrelationID: serviceConfigIDPrefix + api.String(),
			Result: &structs.ServiceConfigResponse{
				ProxyConfig: map[string]interface{}{"protocol": "tcp"},
			},
		},
		UpdateEvent{
			CorrelationID: serviceConfigIDPrefix + db.String(),
			Result: &structs.ServiceConfigResponse{
				ProxyConfig: map[string]interface{}{"protocol": "tcp"},
			},
		},
		UpdateEvent{
			CorrelationID: serviceConfigIDPrefix + cache.String(),
			Result: &structs.ServiceConfigResponse{
				ProxyConfig: map[string]interface{}{"protocol": "tcp"},
			},
		},
		// ========
		UpdateEvent{
			CorrelationID: serviceIntentionsIDPrefix + web.String(),
			Result: &structs.IndexedIntentionMatches{
				Matches: []structs.Intentions{
					nil,
				},
			},
		},
		UpdateEvent{
			CorrelationID: serviceIntentionsIDPrefix + api.String(),
			Result: &structs.IndexedIntentionMatches{
				Matches: []structs.Intentions{
					nil,
				},
			},
		},
		UpdateEvent{
			CorrelationID: serviceIntentionsIDPrefix + db.String(),
			Result: &structs.IndexedIntentionMatches{
				Matches: []structs.Intentions{
					nil,
				},
			},
		},
		UpdateEvent{
			CorrelationID: serviceIntentionsIDPrefix + cache.String(),
			Result: &structs.IndexedIntentionMatches{
				Matches: []structs.Intentions{
					nil,
				},
			},
		},
		// ========
		UpdateEvent{
			CorrelationID: serviceLeafIDPrefix + web.String(),
			Result: &structs.IssuedCert{
				CertPEM:       golden(t, "test-leaf-cert"),
				PrivateKeyPEM: golden(t, "test-leaf-key"),
			},
		},
		UpdateEvent{
			CorrelationID: serviceLeafIDPrefix + api.String(),
			Result: &structs.IssuedCert{
				CertPEM:       golden(t, "alt-test-leaf-cert"),
				PrivateKeyPEM: golden(t, "alt-test-leaf-key"),
			},
		},
		UpdateEvent{
			CorrelationID: serviceLeafIDPrefix + db.String(),
			Result: &structs.IssuedCert{
				CertPEM:       golden(t, "db-test-leaf-cert"),
				PrivateKeyPEM: golden(t, "db-test-leaf-key"),
			},
		},
		UpdateEvent{
			CorrelationID: serviceLeafIDPrefix + cache.String(),
			Result: &structs.IssuedCert{
				CertPEM:       golden(t, "cache-test-leaf-cert"),
				PrivateKeyPEM: golden(t, "cache-test-leaf-key"),
			},
		},
		// ========
		UpdateEvent{
			CorrelationID: serviceResolverIDPrefix + web.String(),
			Result: &structs.ConfigEntryResponse{
				Entry: nil,
			},
		},
		UpdateEvent{
			CorrelationID: serviceResolverIDPrefix + api.String(),
			Result: &structs.ConfigEntryResponse{
				Entry: nil,
			},
		},
		UpdateEvent{
			CorrelationID: serviceResolverIDPrefix + db.String(),
			Result: &structs.ConfigEntryResponse{
				Entry: nil,
			},
		},
		UpdateEvent{
			CorrelationID: serviceResolverIDPrefix + cache.String(),
			Result: &structs.ConfigEntryResponse{
				Entry: nil,
			},
		})

	return TestConfigSnapshotTerminatingGateway(t, false, nil, updateEvents)
}

func TestConfigSnapshotTerminatingGatewayEnterpriseWithLambdaServiceAndServiceResolvers(t testing.T) *ConfigSnapshot {
	web := structs.NewServiceName("web", &acl.EnterpriseMeta{Namespace: "web-ns", Partition: "web-part"})

	return TestConfigSnapshotTerminatingGatewayEnterpriseWithLambdaService(t,
		UpdateEvent{
			CorrelationID: serviceResolverIDPrefix + web.String(),
			Result: &structs.ConfigEntryResponse{
				Entry: &structs.ServiceResolverConfigEntry{
					Kind:           structs.ServiceResolver,
					Name:           web.String(),
					EnterpriseMeta: web.EnterpriseMeta,
					Subsets: map[string]structs.ServiceResolverSubset{
						"canary1": {},
						"canary2": {},
					},
				},
			},
		})
}

func TestConfigSnapshotTerminatingGatewayEnterpriseWithDestinations(t testing.T) *ConfigSnapshot {
	roots, _ := TestCerts(t)

	var (
		externalIPTCP       = structs.NewServiceName("external-IP-TCP", &acl.EnterpriseMeta{Partition: "part1"})
		externalHostnameTCP = structs.NewServiceName("external-hostname-TCP", &acl.EnterpriseMeta{Namespace: "ns2", Partition: "part2"})
	)

	tgtwyServices := []*structs.GatewayService{
		{
			Service:     externalIPTCP,
			ServiceKind: structs.GatewayServiceKindDestination,
		},
		{
			Service:     externalHostnameTCP,
			ServiceKind: structs.GatewayServiceKindDestination,
		},
	}

	updateEvents := []UpdateEvent{
		{
			CorrelationID: rootsWatchID,
			Result:        roots,
		},
		{
			CorrelationID: gatewayServicesWatchID,
			Result: &structs.IndexedGatewayServices{
				Services: nil,
			},
		},
		{
			CorrelationID: gatewayServicesWatchID,
			Result: &structs.IndexedGatewayServices{
				Services: tgtwyServices,
			},
		},
		// no intentions defined for these services
		{
			CorrelationID: serviceIntentionsIDPrefix + externalIPTCP.String(),
			Result: &structs.IndexedIntentionMatches{
				Matches: []structs.Intentions{
					nil,
				},
			},
		},
		{
			CorrelationID: serviceIntentionsIDPrefix + externalHostnameTCP.String(),
			Result: &structs.IndexedIntentionMatches{
				Matches: []structs.Intentions{
					nil,
				},
			},
		},
		// ========
		{
			CorrelationID: serviceLeafIDPrefix + externalIPTCP.String(),
			Result: &structs.IssuedCert{
				CertPEM:       "placeholder.crt",
				PrivateKeyPEM: "placeholder.key",
			},
		},
		{
			CorrelationID: serviceLeafIDPrefix + externalHostnameTCP.String(),
			Result: &structs.IssuedCert{
				CertPEM:       "placeholder.crt",
				PrivateKeyPEM: "placeholder.key",
			},
		},
		// ========
		{
			CorrelationID: serviceConfigIDPrefix + externalIPTCP.String(),
			Result: &structs.ServiceConfigResponse{
				Mode:        structs.ProxyModeTransparent,
				ProxyConfig: map[string]interface{}{"protocol": "tcp"},
				Destination: structs.DestinationConfig{
					Address: "192.168.0.1",
					Port:    80,
				},
			},
		},
		{
			CorrelationID: serviceConfigIDPrefix + externalHostnameTCP.String(),
			Result: &structs.ServiceConfigResponse{
				Mode:        structs.ProxyModeTransparent,
				ProxyConfig: map[string]interface{}{"protocol": "tcp"},
				Destination: structs.DestinationConfig{
					Address: "*.hashicorp.com",
					Port:    8089,
				},
			},
		},
	}

	return TestConfigSnapshotTerminatingGateway(t, false, nil, updateEvents)
}
