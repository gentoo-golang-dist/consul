//go:build consulent
// +build consulent

package agent

import (
	"fmt"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/config"
)

type enterpriseDNSConfig struct {
	PreferNamespace bool
}

func getEnterpriseDNSConfig(conf *config.RuntimeConfig) enterpriseDNSConfig {
	return enterpriseDNSConfig{PreferNamespace: conf.EnterpriseRuntimeConfig.DNSPreferNamespace}
}

func (d *DNSServer) parseDatacenterAndEnterpriseMeta(labels []string, cfg *dnsConfig, datacenter *string, entMeta *acl.EnterpriseMeta) bool {
	n := len(labels)

	switch n {
	// 6: covers service lookups with <namespace>.ns.<partition>.ap.<datacenter>.dc
	// 4: covers node lookups with                   <partition>.ap.<datacenter>.dc
	case 6, 4:
		for i := 0; i < n; i += 2 {
			switch labels[i+1] {
			case "ns":
				entMeta.Namespace = labels[i]
			case "ap":
				entMeta.Partition = labels[i]
			case "dc":
				*datacenter = labels[i]
			default:
				return false
			}
		}
		return true
	case 2:
		*datacenter = labels[1]
		entMeta.Namespace = labels[0]
		return true
	case 1:
		if cfg.PreferNamespace {
			entMeta.Namespace = labels[0]
		} else {
			*datacenter = labels[0]
		}
		return true
	case 0:
		return true
	}

	return false
}

func serviceCanonicalDNSName(name, kind, datacenter, domain string, entMeta *acl.EnterpriseMeta) string {
	return fmt.Sprintf("%s.%s.%s.%s.%s", name, kind, entMeta.NamespaceOrDefault(), datacenter, domain)
}
