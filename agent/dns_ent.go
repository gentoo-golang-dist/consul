//go:build consulent

package agent

import (
	"context"
	"fmt"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/config"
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

type querySameness struct {
	sg string
	ns string
	ap string
}

func (d *DNSServer) parseSameness(labels []string) (querySameness, bool) {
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
				// The only case in which labels[i+1] is allowed to be a value
				// other than ns, ap, or dc is if n == 2 to support the format:
				// <namespace>.<datacenter>.
				if len(labels) == 2 {
					return querySameness{}, true
				} else {
					return querySameness{}, false
				}
			}
		}

		// If sg isn't set, then we terminate here, let validation be done elsewhere. Otherwise
		// we need to validate that this a valid DNS including sg
		if q.sg != "" && (dc != "" || peer != "") {
			return querySameness{}, false
		} else if q.sg == "" {
			return querySameness{}, true
		} else if q.sg != "" && q.ap == "" {
			// Need to default AP to local AP.
			q.ap = d.defaultEnterpriseMeta.Partition
			return q, true
		} else {
			return q, true
		}
	default:
		// Not a sameness group case, so return empty without
		// any validity issues
		return querySameness{}, true
	}
}

// parseSamenessGroupLocality parses the labels dns query for a sameness group (sg) is specified. If a sg is specified then
// the members will be expanded and used to construct new dns queries.
// Example: svc1.service.sg1.sg.consul might resolve to multiple dns queries depending on the sg members
// svc1.service.sg1.sg.consul -> svc1.service.pt2.ap.consul, svc1.service.pt3.ap.consul, svc1.service.peer1.peer.consul
func (d *DNSServer) parseSamenessGroupLocality(cfg *dnsConfig, labels []string, errfnc func() error) ([]queryLocality, error) {
	// For the case of a sameness group being included in the dns path, perform
	// special parsing of the querySuffixes to extract the relevant sameness group fields
	qs, ok := d.parseSameness(labels)
	if !ok {
		return nil, errfnc()
	}

	// If there is no sameness group then parse the labels directly
	if qs.sg == "" {
		locality, ok := d.parseLocality(labels, cfg)
		if !ok {
			return nil, errfnc()
		}
		return []queryLocality{locality}, nil
	}

	// The ap is used for retrieving the sameness group and also used
	// in subsequent dns lookups
	req := &structs.ConfigEntryQuery{
		Kind: structs.SamenessGroup,
		Name: qs.sg,
		EnterpriseMeta: acl.EnterpriseMeta{
			Partition: qs.ap,
		},
		QueryOptions: structs.QueryOptions{
			Token:            d.agent.tokens.UserToken(),
			AllowStale:       cfg.AllowStale,
			MaxAge:           cfg.CacheMaxAge,
			UseCache:         cfg.UseCache,
			MaxStaleDuration: cfg.MaxStale,
		},
	}
	sg, _, err := d.agent.rpcClientConfigEntry.GetSamenessGroup(context.TODO(), req)
	if err != nil {
		return nil, err
	}

	if !sg.DefaultForFailover {
		d.logger.Error("sameness group must be default for failover to be used in DNS queries", "sameness_group", sg)
		// should return name not found so that it maps to dns.RCodeNameError
		return nil, errfnc()
	}

	labelGroups := make([][]string, 0)
	for _, sgm := range sg.AllMembers() {
		labelGroups = append(labelGroups, samenessGroupMemberToLocality(sgm, qs.ns, qs.ap))
	}

	// Loop through the groups of labels and parse the respective localities
	localities := make([]queryLocality, 0)
	for _, sqs := range labelGroups {
		locality, ok := d.parseLocality(sqs, cfg)
		if !ok {
			return nil, errfnc()
		}
		localities = append(localities, locality)
	}

	return localities, nil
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
