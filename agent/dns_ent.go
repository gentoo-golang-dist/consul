//go:build consulent
// +build consulent

package agent

import (
	"fmt"

	"github.com/hashicorp/consul/agent/config"
	"github.com/hashicorp/consul/agent/structs"
)

type enterpriseDNSConfig struct {
	PreferNamespace bool
}

func getEnterpriseDNSConfig(conf *config.RuntimeConfig) enterpriseDNSConfig {
	return enterpriseDNSConfig{PreferNamespace: conf.EnterpriseRuntimeConfig.DNSPreferNamespace}
}

func (d *DNSServer) parseDatacenterAndEnterpriseMeta(labels []string, cfg *dnsConfig, datacenter *string, entMeta *structs.EnterpriseMeta) bool {
	switch len(labels) {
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

func serviceCanonicalDNSName(name, kind, datacenter, domain string, entMeta *structs.EnterpriseMeta) string {
	return fmt.Sprintf("%s.%s.%s.%s.%s", name, kind, entMeta.NamespaceOrDefault(), datacenter, domain)
}
