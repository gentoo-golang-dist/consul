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

// parseLocality can parse namespace, partition, peer name, or datacenter from a DNS query's labels.
// Peer name is parsed from the same query part that datacenter is, so given this ambiguity
// we parse a "peerOrDatacenter". The caller or RPC handler are responsible for disambiguating.
func (d *DNSServer) parseLocality(labels []string, cfg *dnsConfig) (queryLocality, bool) {
	n := len(labels)

	locality := queryLocality{
		EnterpriseMeta: d.defaultEnterpriseMeta,
	}

	switch n {
	// 6: covers service lookups with <namespace>.ns.<partition>.ap.<datacenter>.dc
	// 4: covers node lookups with any 2 pairings of ns, ap, dc.
	case 6, 4:
		for i := 0; i < n; i += 2 {
			switch labels[i+1] {
			case "ns":
				locality.EnterpriseMeta.Namespace = labels[i]
			case "ap":
				locality.EnterpriseMeta.Partition = labels[i]
			case "dc":
				locality.datacenter = labels[i]
			default:
				return queryLocality{}, false
			}
		}
		return locality, true

	case 2:
		locality.peerOrDatacenter = labels[1]
		locality.EnterpriseMeta.Namespace = labels[0]
		return locality, true

	case 1:
		if cfg.PreferNamespace {
			locality.EnterpriseMeta.Namespace = labels[0]
		} else {
			locality.peerOrDatacenter = labels[0]
		}
		return locality, true

	case 0:
		return locality, true
	}

	return queryLocality{}, false
}

func serviceCanonicalDNSName(name, kind, datacenter, domain string, entMeta *acl.EnterpriseMeta) string {
	return fmt.Sprintf("%s.%s.%s.%s.%s", name, kind, entMeta.NamespaceOrDefault(), datacenter, domain)
}
