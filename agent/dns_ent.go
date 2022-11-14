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
	locality := queryLocality{
		EnterpriseMeta: d.defaultEnterpriseMeta,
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

func nodeCanonicalDNSName(lookup serviceLookup, nodeName, respDomain string) string {
	if lookup.PeerName != "" {
		// We must return a more-specific DNS name for peering so
		// that there is no ambiguity with lookups.
		// Nodes are always registered in the default namespace, so
		// the `.ns` qualifier is not required.
		return fmt.Sprintf("%s.node.%s.peer.%s.ap.%s",
			nodeName,
			lookup.PeerName,
			lookup.EnterpriseMeta.PartitionOrDefault(),
			respDomain)
	}
	// Return a simpler format for non-peering nodes.
	return fmt.Sprintf("%s.node.%s.%s", nodeName, lookup.Datacenter, respDomain)
}
