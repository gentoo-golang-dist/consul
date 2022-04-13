//go:build consulent
// +build consulent

package xdscommon

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/agent/proxycfg"
	"github.com/hashicorp/consul/api"
)

func TestMakePluginConfiguration_TerminatingGateway(t *testing.T) {
	snap := proxycfg.TestConfigSnapshotTerminatingGatewayEnterpriseWithLambdaServiceAndServiceResolvers(t)

	var (
		webService = api.CompoundServiceName{
			Name:      "web",
			Partition: "web-part",
			Namespace: "web-ns",
		}
		apiService = api.CompoundServiceName{
			Name:      "api",
			Partition: "default",
			Namespace: "api-ns",
		}
		dbService = api.CompoundServiceName{
			Name:      "db",
			Partition: "db-part",
			Namespace: "default",
		}
		cacheService = api.CompoundServiceName{
			Name:      "cache",
			Partition: "default",
			Namespace: "default",
		}
	)

	expected := PluginConfiguration{
		Kind: api.ServiceKindTerminatingGateway,
		ServiceConfigs: map[api.CompoundServiceName]ServiceConfig{
			webService: {
				Kind: api.ServiceKindTerminatingGateway,
				Meta: map[string]string{
					"serverless.consul.hashicorp.com/v1alpha1/lambda/enabled":             "true",
					"serverless.consul.hashicorp.com/v1alpha1/lambda/arn":                 "lambda-arn",
					"serverless.consul.hashicorp.com/v1alpha1/lambda/payload-passthrough": "true",
					"serverless.consul.hashicorp.com/v1alpha1/lambda/region":              "us-east-1",
					"serverless.consul.hashicorp.com/v1alpha1/lambda/invocation-mode":     "asynchronous",
				},
			},
			apiService: {
				Kind: api.ServiceKindTerminatingGateway,
			},
			cacheService: {
				Kind: api.ServiceKindTerminatingGateway,
			},
			dbService: {
				Kind: api.ServiceKindTerminatingGateway,
			},
		},
		SNIToServiceName: map[string]api.CompoundServiceName{
			"api.api-ns.dc1.internal.11111111-2222-3333-4444-555555555555.consul":                     apiService,
			"cache.default.dc1.internal.11111111-2222-3333-4444-555555555555.consul":                  cacheService,
			"db.default.db-part.dc1.internal-v1.11111111-2222-3333-4444-555555555555.consul":          dbService,
			"web.web-ns.web-part.dc1.internal-v1.11111111-2222-3333-4444-555555555555.consul":         webService,
			"canary1.web.web-ns.web-part.dc1.internal-v1.11111111-2222-3333-4444-555555555555.consul": webService,
			"canary2.web.web-ns.web-part.dc1.internal-v1.11111111-2222-3333-4444-555555555555.consul": webService,
		},
		EnvoyIDToServiceName: map[string]api.CompoundServiceName{
			"web-part/web-ns/web": webService,
			"db-part/default/db":  dbService,
			"cache":               cacheService,
			"default/api-ns/api":  apiService,
		},
	}

	require.Equal(t, expected, MakePluginConfiguration(snap))
}
