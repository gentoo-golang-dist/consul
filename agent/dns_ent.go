//go:build consulent

package agent

import (
	"fmt"
	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/config"
	agentdns "github.com/hashicorp/consul/agent/dns"
	"github.com/hashicorp/consul/agent/structs"
)

// NOTE: these functions have also been copied to agent/dns package for dns v2.
// If you change these functions, please also change the ones in agent/dns as well.
// These v1 versions will soon be deprecated.

type enterpriseDNSConfig struct {
	PreferNamespace bool
}

func getEnterpriseDNSConfig(conf *config.RuntimeConfig) enterpriseDNSConfig {
	return enterpriseDNSConfig{PreferNamespace: conf.EnterpriseRuntimeConfig.DNSPreferNamespace}
}

// parseLocality can parse namespace, partition, peer name, or datacenter from a DNS query's labels.
// Peer name is parsed from the same query part that datacenter is, so given this ambiguity
// we parse a "peerOrDatacenter". The caller or RPC handler are responsible for disambiguating.
func (d *DNSServer) parseLocality(labels []string, cfg *dnsRequestConfig) (queryLocality, bool) {
	locality := queryLocality{
		EnterpriseMeta: cfg.defaultEnterpriseMeta,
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

type querySameness struct {
	sg string
	ns string
	ap string
}

func (d *DNSServer) parseSameness(labels []string, cfg *dnsRequestConfig) (querySameness, bool) {
	switch len(labels) {
	case 2, 4, 6:
		// Support the following formats:
		// - [.<samenessGroup>.sg][.<partition>.ap][.<namespace>.ns]
		var q querySameness
		var dc string
		var peer string
		for i := 0; i < len(labels); i += 2 {
			switch labels[i+1] {
			case "ns":
				q.ns = labels[i]
			case "sg":
				q.sg = labels[i]
			case "ap":
				q.ap = labels[i]
			case "dc":
				dc = labels[i]
			case "peer":
				peer = labels[i]
			default:
				return querySameness{}, false
			}
		}

		// If sg isn't set, then we terminate here, let validation be done elsewhere. Otherwise
		// we need to validate that this a valid DNS including sg
		if q.sg != "" && (dc != "" || peer != "") {
			return querySameness{}, false
		} else if q.sg == "" {
			return querySameness{}, false
		} else if q.sg != "" && q.ap == "" {
			// Need to default AP to local AP.
			q.ap = cfg.defaultEnterpriseMeta.Partition
			return q, true
		} else {
			return q, true
		}
	default:
		// Not a sameness group case, so return empty without
		// any validity issues
		return querySameness{}, false
	}
}

// parseSamenessGroupLocality parses the labels dns query for a sameness group (sg) is specified. If a sg is specified then
// the members will be expanded and used to construct new dns queries.
// Example: svc1.service.sg1.sg.consul might resolve to multiple dns queries depending on the sg members
// svc1.service.sg1.sg.consul -> svc1.service.pt2.ap.consul, svc1.service.pt3.ap.consul, svc1.service.peer1.peer.consul
func (d *DNSServer) parseSamenessGroupLocality(cfg *dnsRequestConfig, labels []string, errfnc func() error) (queryLocality, error) {
	// For the case of a sameness group being included in the dns path, perform
	// special parsing of the querySuffixes to extract the relevant sameness group fields
	qs, qsOK := d.parseSameness(labels, cfg)
	if qsOK {
		return queryLocality{
			samenessGroup: qs.sg,
			EnterpriseMeta: acl.EnterpriseMeta{
				Namespace: qs.ns,
				Partition: qs.ap,
			},
		}, nil
	}

	// If there is no sameness group then parse the labels directly
	locality, ok := d.parseLocality(labels, cfg)
	if !ok {
		return queryLocality{}, errfnc()
	}
	return locality, nil
}

func serviceCanonicalDNSName(name, kind, datacenter, domain string, entMeta *acl.EnterpriseMeta) string {
	return fmt.Sprintf("%s.%s.%s.%s.%s", name, kind, entMeta.NamespaceOrDefault(), datacenter, domain)
}

func nodeCanonicalDNSName(node *structs.Node, respDomain string) string {
	if node.PeerName != "" {
		// We must return a more-specific DNS name for peering so
		// that there is no ambiguity with lookups.
		// Nodes are always registered in the default namespace, so
		// the `.ns` qualifier is not required.
		return fmt.Sprintf("%s.node.%s.peer.%s.ap.%s",
			node.Node,
			node.PeerName,
			node.PartitionOrDefault(),
			respDomain)
	}
	// Return a simpler format for non-peering nodes.
	return fmt.Sprintf("%s.node.%s.%s", node.Node, node.Datacenter, respDomain)
}

// setEnterpriseMetaFromRequestContext sets the DefaultNamespace and DefaultPartition on the requestDnsConfig
// based on the requestContext's DefaultNamespace and DefaultPartition.
func (d *DNSServer) setEnterpriseMetaFromRequestContext(requestContext agentdns.Context, requestDnsConfig *dnsRequestConfig) {
	// then use the request context's namespace and partition if they are set.
	if requestContext.DefaultNamespace != "" {
		requestDnsConfig.defaultEnterpriseMeta.Namespace = requestContext.DefaultNamespace
	}
	if requestContext.DefaultPartition != "" {
		requestDnsConfig.defaultEnterpriseMeta.Partition = requestContext.DefaultPartition
	}
}
