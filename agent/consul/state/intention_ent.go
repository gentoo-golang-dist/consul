//go:build consulent
// +build consulent

package state

import (
	"strings"

	memdb "github.com/hashicorp/go-memdb"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/connect"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/private/pbnamespace"
)

func intentionListTxn(tx ReadTxn, entMeta *acl.EnterpriseMeta) (memdb.ResultIterator, error) {
	ns := entMeta.NamespaceOrDefault()
	ns = strings.ToLower(ns)

	// Get all intentions
	iter, err := tx.Get(tableConnectIntentions, "id")
	if err != nil {
		return nil, err
	}

	if ns == pbnamespace.WildcardName {
		return iter, nil
	}

	return memdb.NewFilterIterator(iter, func(raw interface{}) bool {
		ixn := raw.(*structs.Intention)
		if ixn.SourceNS == structs.WildcardSpecifier ||
			ixn.DestinationNS == structs.WildcardSpecifier ||
			ixn.SourceNS == ns ||
			ixn.DestinationNS == ns {
			return false
		}
		return true
	}), nil
}

func getSimplifiedIntentions(
	tx ReadTxn,
	ws memdb.WatchSet,
	ixns structs.Intentions,
	entMeta acl.EnterpriseMeta,
) (uint64, structs.Intentions, error) {
	var maxIdx uint64
	var final structs.Intentions

	type mapping struct {
		intentions []*structs.Intention
		members    []structs.SamenessGroupMember
		missing    bool
	}

	sgMappings := make(map[string]mapping)

	for _, ixn := range ixns {
		sgName := ixn.SourceSamenessGroup

		if sgName == "" {
			final = append(final, ixn)
			continue
		}

		sgMapping := sgMappings[sgName]

		if sgMapping.missing {
			continue
		}

		if _, ok := sgMappings[sgName]; ok {
			sgMapping.intentions = append(sgMapping.intentions, ixn)
			sgMappings[sgName] = sgMapping
			continue
		}

		idx, sg, err := getSamenessGroupConfigEntryTxn(tx, ws, ixn.SourceSamenessGroup, nil, entMeta.PartitionOrDefault())
		if err != nil {
			return 0, nil, err
		}
		if idx > maxIdx {
			maxIdx = idx
		}
		// Skip missing sameness groups.
		if sg == nil {
			sgMapping.missing = true
			sgMappings[sgName] = sgMapping
			continue
		}

		sgMapping.members = sg.AllMembers()
		sgMapping.intentions = append(sgMapping.intentions, ixn)
		sgMappings[sgName] = sgMapping
	}

	for _, sgMapping := range sgMappings {
		if sgMapping.missing {
			continue
		}

		for _, ixn := range sgMapping.intentions {
			for _, m := range sgMapping.members {
				var match bool
				// There isn't a clear way to make this more efficient.
				for _, existingIxn := range final {
					// We only merge intentions with the same precedence. This will
					// be taken care of elsewhere when precedences are different.
					if existingIxn.Precedence != ixn.Precedence {
						continue
					}

					match = connect.IntentionMatch(existingIxn.SourceName, existingIxn.SourceNS, m.Partition, m.Peer, existingIxn, structs.IntentionMatchSource)
					if match {
						break
					}
				}

				if match {
					continue
				}

				copied := ixn.DeepCopy()
				copied.SourceSamenessGroup = ""
				if m.Peer != "" {
					copied.SourcePeer = m.Peer
					copied.SourcePartition = acl.PartitionOrDefault("")
				} else {
					copied.SourcePartition = m.Partition
				}
				final = append(final, copied)
			}
		}
	}

	return maxIdx, final, nil
}
