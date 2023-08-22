//go:build consulent
// +build consulent

package state

import (
	"fmt"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/configentry"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/go-memdb"
)

// SamenessGroupDefaultIndex is used to efficiently query the default sameness group for a
// given partition name. There can only be one default SamenessGroup per partition.
type SamenessGroupDefaultIndex struct{}

var _ memdb.Indexer = (*SamenessGroupDefaultIndex)(nil)
var _ memdb.MultiIndexer = (*SamenessGroupDefaultIndex)(nil)

func (*SamenessGroupDefaultIndex) FromObject(obj interface{}) (bool, [][]byte, error) {
	entry, ok := obj.(structs.ConfigEntry)
	if !ok {
		return false, nil, fmt.Errorf("object is not a ConfigEntry")
	}
	if entry.GetKind() != structs.SamenessGroup {
		return false, nil, nil
	}

	samenessGroup, ok := entry.(*structs.SamenessGroupConfigEntry)
	if !ok {
		return false, nil, nil
	}

	if !samenessGroup.DefaultForFailover {
		return false, nil, nil
	}
	partition := samenessGroup.PartitionOrDefault()
	// add 1 for null terminator at the end.
	buf := newIndexBuilder(len(partition) + 1)
	buf.String(partition)
	return true, [][]byte{buf.Bytes()}, nil
}

func (*SamenessGroupDefaultIndex) FromArgs(args ...interface{}) ([]byte, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("must provide only a single argument")
	}
	arg, ok := args[0].(string)
	if !ok {
		return nil, fmt.Errorf("argument must be a partition name as a string: %#v", args[0])
	}
	partition := acl.PartitionOrDefault(arg)
	// add 1 for null terminator at the end.
	buf := newIndexBuilder(len(partition) + 1)
	buf.String(partition)
	return buf.Bytes(), nil
}

// getExportedServicesConfigEntryTxn is a convenience method for fetching a
// sameness-group config entries.
//
// If an override KEY is present for the requested config entry, the index
// returned will be 0. Any override VALUE (nil or otherwise) will be returned
// if there is a KEY match.
func getSamenessGroupConfigEntryTxn(
	tx ReadTxn,
	ws memdb.WatchSet,
	name string,
	overrides map[configentry.KindName]structs.ConfigEntry,
	partition string,
) (uint64, *structs.SamenessGroupConfigEntry, error) {
	entMeta := acl.NewEnterpriseMetaWithPartition(partition, acl.DefaultNamespaceName)
	idx, entry, err := configEntryWithOverridesTxn(tx, ws, structs.SamenessGroup, name, overrides, &entMeta)
	if err != nil {
		return 0, nil, err
	}
	if entry == nil {
		return idx, nil, nil
	}

	samenessGroup, ok := entry.(*structs.SamenessGroupConfigEntry)
	if !ok {
		return 0, nil, fmt.Errorf("invalid service config type %T", entry)
	}
	return idx, samenessGroup, nil
}

func getDefaultSamenessGroup(tx ReadTxn, ws memdb.WatchSet, partition string) (uint64, *structs.SamenessGroupConfigEntry, error) {
	// Normalize the partition name.
	partition = acl.PartitionOrDefault(partition)

	idx := maxIndexTxn(tx, tableConfigEntries)
	watchCh, existing, err := tx.FirstWatch(tableConfigEntries, indexSamenessGroupDefault, partition)
	if err != nil {
		return 0, nil, fmt.Errorf("failed config entry lookup: %s", err)
	}
	ws.Add(watchCh)
	if existing == nil {
		return idx, nil, nil
	}

	samenessGroup, ok := existing.(*structs.SamenessGroupConfigEntry)
	if !ok {
		return 0, nil, fmt.Errorf("default sameness-group in partition %q is an invalid type: %T", partition, samenessGroup)
	}

	return idx, samenessGroup, nil
}

// checkSamenessGroup ensures that only one DefaultForFailover sameness group can exist for a given partition.
// Returns an error if a conflicting sameness group config exists.
func checkSamenessGroup(tx ReadTxn, newConfig structs.ConfigEntry) error {
	newGroup, ok := newConfig.(*structs.SamenessGroupConfigEntry)
	if !ok {
		return fmt.Errorf("invalid type for sameness-group")
	}
	// Ignore non-default entries.
	if !newGroup.DefaultForFailover {
		return nil
	}
	// Ensure that only one default entry can exist within a partition.
	_, oldGroup, err := getDefaultSamenessGroup(tx, nil, newGroup.GetEnterpriseMeta().PartitionOrDefault())
	if err != nil {
		return err
	}
	if oldGroup != nil && oldGroup.GetName() != newGroup.GetName() {
		return fmt.Errorf(
			"there cannot be multiple default sameness-groups in the same partition. %q conflicts with %q",
			oldGroup.GetName(), newGroup.GetName())
	}
	return nil
}
