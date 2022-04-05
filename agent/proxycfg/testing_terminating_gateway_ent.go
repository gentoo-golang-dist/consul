//go:build consulent
// +build consulent

package proxycfg

import (
	"github.com/mitchellh/go-testing-interface"

	"github.com/hashicorp/consul/acl"
	agentcache "github.com/hashicorp/consul/agent/cache"
	"github.com/hashicorp/consul/agent/structs"
)

func TestConfigSnapshotTerminatingGatewayEnterpriseWithLambdaService(t testing.T) *ConfigSnapshot {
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

	return TestConfigSnapshotTerminatingGateway(t, false, nil, []agentcache.UpdateEvent{
		{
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
		{
			CorrelationID: externalServiceIDPrefix + web.String(),
			Result: &structs.IndexedCheckServiceNodes{
				Nodes: webNodes,
			},
		},
		{
			CorrelationID: externalServiceIDPrefix + api.String(),
			Result: &structs.IndexedCheckServiceNodes{
				Nodes: apiNodes,
			},
		},
		{
			CorrelationID: externalServiceIDPrefix + db.String(),
			Result: &structs.IndexedCheckServiceNodes{
				Nodes: dbNodes,
			},
		},
		{
			CorrelationID: externalServiceIDPrefix + cache.String(),
			Result: &structs.IndexedCheckServiceNodes{
				Nodes: cacheNodes,
			},
		},
		// ========
		{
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
		{
			CorrelationID: serviceConfigIDPrefix + api.String(),
			Result: &structs.ServiceConfigResponse{
				ProxyConfig: map[string]interface{}{"protocol": "tcp"},
			},
		},
		{
			CorrelationID: serviceConfigIDPrefix + db.String(),
			Result: &structs.ServiceConfigResponse{
				ProxyConfig: map[string]interface{}{"protocol": "tcp"},
			},
		},
		{
			CorrelationID: serviceConfigIDPrefix + cache.String(),
			Result: &structs.ServiceConfigResponse{
				ProxyConfig: map[string]interface{}{"protocol": "tcp"},
			},
		},
		// ========
		{
			CorrelationID: serviceIntentionsIDPrefix + web.String(),
			Result: &structs.IndexedIntentionMatches{
				Matches: []structs.Intentions{
					nil,
				},
			},
		},
		{
			CorrelationID: serviceIntentionsIDPrefix + api.String(),
			Result: &structs.IndexedIntentionMatches{
				Matches: []structs.Intentions{
					nil,
				},
			},
		},
		{
			CorrelationID: serviceIntentionsIDPrefix + db.String(),
			Result: &structs.IndexedIntentionMatches{
				Matches: []structs.Intentions{
					nil,
				},
			},
		},
		{
			CorrelationID: serviceIntentionsIDPrefix + cache.String(),
			Result: &structs.IndexedIntentionMatches{
				Matches: []structs.Intentions{
					nil,
				},
			},
		},
		// ========
		{
			CorrelationID: serviceLeafIDPrefix + web.String(),
			Result: &structs.IssuedCert{
				CertPEM:       golden(t, "test-leaf-cert"),
				PrivateKeyPEM: golden(t, "test-leaf-key"),
			},
		},
		{
			CorrelationID: serviceLeafIDPrefix + api.String(),
			Result: &structs.IssuedCert{
				CertPEM:       golden(t, "alt-test-leaf-cert"),
				PrivateKeyPEM: golden(t, "alt-test-leaf-key"),
			},
		},
		{
			CorrelationID: serviceLeafIDPrefix + db.String(),
			Result: &structs.IssuedCert{
				CertPEM:       golden(t, "db-test-leaf-cert"),
				PrivateKeyPEM: golden(t, "db-test-leaf-key"),
			},
		},
		{
			CorrelationID: serviceLeafIDPrefix + cache.String(),
			Result: &structs.IssuedCert{
				CertPEM:       golden(t, "cache-test-leaf-cert"),
				PrivateKeyPEM: golden(t, "cache-test-leaf-key"),
			},
		},
		// ========
		{
			CorrelationID: serviceResolverIDPrefix + web.String(),
			Result: &structs.IndexedConfigEntries{
				Kind:    structs.ServiceResolver,
				Entries: nil,
			},
		},
		{
			CorrelationID: serviceResolverIDPrefix + api.String(),
			Result: &structs.IndexedConfigEntries{
				Kind:    structs.ServiceResolver,
				Entries: nil,
			},
		},
		{
			CorrelationID: serviceResolverIDPrefix + db.String(),
			Result: &structs.IndexedConfigEntries{
				Kind:    structs.ServiceResolver,
				Entries: nil,
			},
		},
		{
			CorrelationID: serviceResolverIDPrefix + cache.String(),
			Result: &structs.IndexedConfigEntries{
				Kind:    structs.ServiceResolver,
				Entries: nil,
			},
		},
	})
}
