//go:build consulent

package dns

import (
	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/config"
)

// ParseLocality can parse namespace, partition, peer name, or datacenter from a DNS query's labels.
// Peer name is parsed from the same query part that datacenter is, so given this ambiguity
// we parse a "peerOrDatacenter". The caller or RPC handler are responsible for disambiguating.
func ParseLocality(labels []string, defaultEnterpriseMeta acl.EnterpriseMeta, cfg enterpriseDNSConfig) (queryLocality, bool) {
	locality := queryLocality{
		EnterpriseMeta: defaultEnterpriseMeta,
	}

	switch len(labels) {
	case 2, 4, 6:
		// Support the following formats:
		// - [.<namespace>.ns][.<partition>.ap][.<datacenter>.dc]
		// - <namespace>.<datacenter>
		// - [.<namespace>.ns][.<partition>.ap][.<peer>.peer]
		for i := 0; i < len(labels); i += 2 {
			switch labels[i+1] {
			case "ns":
				locality.EnterpriseMeta.Namespace = labels[i]
			case "ap":
				locality.EnterpriseMeta.Partition = labels[i]
			case "dc":
				locality.datacenter = labels[i]
			case "peer":
				locality.peer = labels[i]
			default:
				// The only case in which labels[i+1] is allowed to be a value
				// other than ns, ap, or dc is if n == 2 to support the format:
				// <namespace>.<datacenter>.
				if len(labels) == 2 {
					locality.peerOrDatacenter = labels[1]
					locality.EnterpriseMeta.Namespace = labels[0]
					return locality, true
				} else {
					return queryLocality{}, false
				}
			}
		}
		// Return error when both datacenter and peer are specified.
		if locality.datacenter != "" && locality.peer != "" {
			return queryLocality{}, false
		}

		return locality, true

	case 1:
		if cfg.preferNamespace {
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

// enterpriseDNSConfig is the configuration for enterprise DNS.
type enterpriseDNSConfig struct {
	preferNamespace bool
}

// getEnterpriseDNSConfig returns the enterprise DNS configuration.
func getEnterpriseDNSConfig(conf *config.RuntimeConfig) enterpriseDNSConfig {
	return enterpriseDNSConfig{preferNamespace: conf.EnterpriseRuntimeConfig.DNSPreferNamespace}
}
