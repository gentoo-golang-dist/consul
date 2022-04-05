//go:build consulent
// +build consulent

package state

import (
	"fmt"
	"strings"

	memdb "github.com/hashicorp/go-memdb"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/pbpartition"
)

func addEnterpriseIndexTableCoordinates(table *memdb.TableSchema) {
	table.Indexes[indexID].Indexer = indexerSingleWithPrefix{
		readIndex:   indexFromCoordinateQueryEnterprise,
		writeIndex:  indexFromCoordinateEnterprise,
		prefixIndex: prefixIndexFromQueryNoNamespace,
	}

	table.Indexes[indexNode].Indexer = indexerSingle{
		readIndex:  indexWithEnterpriseIndexableNoNamespace(indexFromQuery, validateNotWildcardPartition),
		writeIndex: indexNodeFromCoordinateEnterprise,
	}
}

func indexFromCoordinateEnterprise(raw interface{}) ([]byte, error) {
	c, ok := raw.(*structs.Coordinate)
	if !ok {
		return nil, fmt.Errorf("unexpected type %T for structs.Coordinate index", raw)
	}

	if c.Node == "" {
		return nil, errMissingValueForIndex
	}

	var b indexBuilder
	b.String(c.PartitionOrDefault())
	b.String(strings.ToLower(c.Node))
	b.String(strings.ToLower(c.Segment))
	return b.Bytes(), nil
}

func indexNodeFromCoordinateEnterprise(raw interface{}) ([]byte, error) {
	c, ok := raw.(*structs.Coordinate)
	if !ok {
		return nil, fmt.Errorf("unexpected type %T for structs.Coordinate index", raw)
	}

	if c.Node == "" {
		return nil, errMissingValueForIndex
	}

	var b indexBuilder
	b.String(c.PartitionOrDefault())
	b.String(strings.ToLower(c.Node))
	return b.Bytes(), nil
}

func indexFromCoordinateQueryEnterprise(raw interface{}) ([]byte, error) {
	q, ok := raw.(CoordinateQuery)
	if !ok {
		return nil, fmt.Errorf("unexpected type %T for CoordinateQuery index", raw)
	}

	if q.Node == "" {
		return nil, errMissingValueForIndex
	}

	var b indexBuilder
	b.String(q.PartitionOrDefault())
	b.String(strings.ToLower(q.Node))
	b.String(strings.ToLower(q.Segment))
	return b.Bytes(), nil
}

func prefixIndexFromCoordinateQueryEnterprise(arg interface{}) ([]byte, error) {
	var b indexBuilder
	switch v := arg.(type) {
	case string:
		if v == "" {
			v = pbpartition.DefaultName
		}
		b.String(strings.ToLower(v))
		return b.Bytes(), nil
	case *acl.EnterpriseMeta:
		b.String(v.PartitionOrDefault())
		return b.Bytes(), nil
	case acl.EnterpriseMeta:
		b.String(v.PartitionOrDefault())
		return b.Bytes(), nil
	case CoordinateQuery:
		b.String(v.PartitionOrDefault())
		// TODO(partitions): this index is not amenable to this sort of awfulness
		b.String(strings.ToLower(v.Node))
		b.String(strings.ToLower(v.Segment))
		return b.Bytes(), nil
	}

	return nil, fmt.Errorf("unexpected type %T for CoordinateQuery prefix index", arg)
}

func coordinatesMaxIndex(tx ReadTxn, entMeta *acl.EnterpriseMeta) uint64 {
	return maxIndexTxn(tx, partitionedIndexEntryName(tableCoordinates, entMeta.PartitionOrDefault()))
}

func updateCoordinatesIndexes(tx WriteTxn, idx uint64, entMeta *acl.EnterpriseMeta) error {
	ap := entMeta.PartitionOrDefault()

	// overall coordinates index
	if err := indexUpdateMaxTxn(tx, idx, tableCoordinates); err != nil {
		return fmt.Errorf("failed updating index: %s", err)
	}

	// partition index
	if err := indexUpdateMaxTxn(tx, idx, partitionedIndexEntryName(tableCoordinates, ap)); err != nil {
		return fmt.Errorf("failed updating index: %s", err)
	}

	return nil
}

func ensureCoordinateTxn(tx WriteTxn, idx uint64, coord *structs.Coordinate) error {
	// ensure that the Partition is always non-empty within the state store
	coord.Partition = acl.PartitionOrDefault(coord.Partition)

	if err := tx.Insert(tableCoordinates, coord); err != nil {
		return fmt.Errorf("failed inserting coordinate: %s", err)
	}

	if err := updateCoordinatesIndexes(tx, idx, coord.GetEnterpriseMeta()); err != nil {
		return fmt.Errorf("failed updating coordinate index: %s", err)
	}

	return nil
}
