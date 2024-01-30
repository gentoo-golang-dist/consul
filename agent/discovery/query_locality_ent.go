//go:build consulent

package discovery

import (
	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/config"
	"github.com/hashicorp/consul/agent/structs"
)

// ParseLocality can parse namespace, partition, peer name, or datacenter from a DNS query's labels.
// Peer name is parsed from the same query part that datacenter is, so given this ambiguity
// we parse a "peerOrDatacenter". The caller or RPC handler are responsible for disambiguating.
func ParseLocality(labels []string, defaultEnterpriseMeta acl.EnterpriseMeta, cfg EnterpriseDNSConfig) (QueryLocality, bool) {
	locality := QueryLocality{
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
				locality.Datacenter = labels[i]
			case "peer":
				locality.Peer = labels[i]
			default:
				// The only case in which labels[i+1] is allowed to be a value
				// other than ns, ap, or dc is if n == 2 to support the format:
				// <namespace>.<datacenter>.
				if len(labels) == 2 {
					locality.PeerOrDatacenter = labels[1]
					locality.EnterpriseMeta.Namespace = labels[0]
					return locality, true
				} else {
					return QueryLocality{}, false
				}
			}
		}
		// Return error when both datacenter and peer are specified.
		if locality.Datacenter != "" && locality.Peer != "" {
			return QueryLocality{}, false
		}

		return locality, true

	case 1:
		if cfg.PreferNamespace {
			locality.EnterpriseMeta.Namespace = labels[0]
		} else {
			locality.PeerOrDatacenter = labels[0]
		}
		return locality, true

	case 0:
		return locality, true
	}

	return QueryLocality{}, false
}

// QuerySameness is the sameness group, namespace, or partition from a DNS query's labels.
type QuerySameness struct {
	SamenessGroup string
	Namespace     string
	Partition     string
}

// ParseSameness can parse sameness group, namespace, or partition from a DNS query's labels.
func ParseSameness(labels []string, defaultEnterpriseMeta acl.EnterpriseMeta) (QuerySameness, bool) {
	switch len(labels) {
	case 2, 4, 6:
		// Support the following formats:
		// - [.<samenessGroup>.sg][.<partition>.ap][.<namespace>.ns]
		var q QuerySameness
		var dc string
		var peer string
		for i := 0; i < len(labels); i += 2 {
			switch labels[i+1] {
			case "ns":
				q.Namespace = labels[i]
			case "sg":
				q.SamenessGroup = labels[i]
			case "ap":
				q.Partition = labels[i]
			case "dc":
				dc = labels[i]
			case "peer":
				peer = labels[i]
			default:
				// The only case in which labels[i+1] is allowed to be a value
				// other than ns, ap, or dc is if n == 2 to support the format:
				// <namespace>.<datacenter>.
				if len(labels) == 2 {
					return QuerySameness{}, true
				} else {
					return QuerySameness{}, false
				}
			}
		}

		// If sg isn't set, then we terminate here, let validation be done elsewhere. Otherwise
		// we need to validate that this a valid DNS including sg
		if q.SamenessGroup != "" && (dc != "" || peer != "") {
			return QuerySameness{}, false
		} else if q.SamenessGroup == "" {
			return QuerySameness{}, true
		} else if q.SamenessGroup != "" && q.Partition == "" {
			// Need to default AP to local AP.
			q.Partition = defaultEnterpriseMeta.Partition
			return q, true
		} else {
			return q, true
		}
	default:
		// Not a sameness group case, so return empty without
		// any validity issues
		return QuerySameness{}, true
	}
}

func samenessGroupMemberToLocality(sgm structs.SamenessGroupMember, ns string, ap string) []string {
	labels := make([]string, 0)

	if sgm.Peer != "" {
		labels = append(labels, []string{sgm.Peer, "peer"}...)
	}

	// If we are looking for a partition member, add that as the ap
	// otherwise use the provided ap
	if sgm.Partition != "" {
		labels = append(labels, []string{sgm.Partition, "ap"}...)
	} else if ap != "" {
		labels = append(labels, []string{ap, "ap"}...)
	}

	if ns != "" {
		labels = append(labels, []string{ns, "ns"}...)
	}

	return labels
}

// enterpriseDNSConfig is the configuration for enterprise DNS.
type EnterpriseDNSConfig struct {
	PreferNamespace bool
}

// GetEnterpriseDNSConfig returns the enterprise DNS configuration.
func GetEnterpriseDNSConfig(conf *config.RuntimeConfig) EnterpriseDNSConfig {
	return EnterpriseDNSConfig{PreferNamespace: conf.EnterpriseRuntimeConfig.DNSPreferNamespace}
}
