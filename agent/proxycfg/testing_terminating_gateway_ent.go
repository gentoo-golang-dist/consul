//go:build consulent
// +build consulent

package proxycfg

import (
	"testing"

	agentcache "github.com/hashicorp/consul/agent/cache"
	"github.com/hashicorp/consul/agent/structs"
)

func TestConfigSnapshotTerminatingGatewayEnterpriseServiceConfigs(t *testing.T) *ConfigSnapshot {
	var (
		web   = structs.NewServiceName("web", &structs.EnterpriseMeta{Namespace: "web-ns", Partition: "web-part"})
		api   = structs.NewServiceName("api", &structs.EnterpriseMeta{Namespace: "api-ns"})
		db    = structs.NewServiceName("db", &structs.EnterpriseMeta{Partition: "db-part"})
		cache = structs.NewServiceName("cache", nil)
	)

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
		{
			CorrelationID: serviceConfigIDPrefix + web.String(),
			Result: &structs.ServiceConfigResponse{
				Meta: map[string]string{"a": "b"},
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
	})
}
