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
) (uint64, structs.Intentions, error) {
	var maxIdx uint64
	var final structs.Intentions

	type mapping struct {
		intentions []*structs.Intention
		members    []structs.SamenessGroupMember
		missing    bool
	}

	type sgIdentifier struct {
		name      string
		partition string
	}

	sgMappings := make(map[sgIdentifier]mapping)

	for _, ixn := range ixns {
		// Don't expand non-sameness group intentions.
		if ixn.SourceSamenessGroup == "" {
			final = append(final, ixn)
			continue
		}

		id := sgIdentifier{
			name: ixn.SourceSamenessGroup,
			// Intentions are saved in the destination partition, so the sameness group associated
			// with them is also in the destination partition.
			partition: ixn.DestinationPartitionOrDefault(),
		}

		sgMapping, ok := sgMappings[id]

		// Don't refetch a sameness group that was missing in a previous iteration. We also
		// skip this intention because it can't be simplified.
		if sgMapping.missing {
			continue
		}

		if ok {
			sgMapping.intentions = append(sgMapping.intentions, ixn)
			sgMappings[id] = sgMapping
			continue
		}

		idx, sg, err := getSamenessGroupConfigEntryTxn(tx, ws, id.name, nil, id.partition)
		if err != nil {
			return 0, nil, err
		}
		if idx > maxIdx {
			maxIdx = idx
		}
		// Skip missing sameness groups.
		if sg == nil {
			sgMapping.missing = true
			sgMappings[id] = sgMapping
			continue
		}

		sgMapping.members = sg.AllMembers()
		sgMapping.intentions = append(sgMapping.intentions, ixn)
		sgMappings[id] = sgMapping
	}

	var sgIxns structs.Intentions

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
					copied.SourcePartition = ""
				} else {
					copied.SourcePartition = m.Partition
				}
				sgIxns = append(sgIxns, copied)
			}
		}
	}

	final = append(final, sgIxns...)

	return maxIdx, final, nil
}
