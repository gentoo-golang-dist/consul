//go:build consulent
// +build consulent

package state

import (
	"fmt"
	"reflect"
	"strings"

	"github.com/hashicorp/go-memdb"

	"github.com/hashicorp/consul/proto/pbnamespace"
	"github.com/hashicorp/consul/proto/pbpartition"
)

// addNamespaceIndex prepends a namespaceIndex to the slice of indexes.
// If the indexer is a memdb.CompoundIndex or memdb.CompoundMultiIndex a
// namespaceIndex is prepended.
// If the indexer implements memdb.MultiIndexer, a new CompoundMultiIndex will
// be created so that the namespaceIndex can be prepended.
// Otherwise, a new CompoundIndex will be created so that the
// namespaceIndex can be prepended.
//
// TODO: rename
func addNamespaceIndex(schema *memdb.IndexSchema) {
	indexer := schema.Indexer
	switch i := indexer.(type) {
	case indexerSingle:
		panic("not implemented")
	case indexerMulti:
		panic("not implemented")
	case indexerSingleWithPrefix:
		panic("not implemented")
	case *memdb.CompoundIndex:
		i.Indexes = append([]memdb.Indexer{&namespaceIndex{}}, i.Indexes...)
	case *memdb.CompoundMultiIndex:
		i.Indexes = append([]memdb.Indexer{&namespaceIndex{}}, i.Indexes...)
	case memdb.MultiIndexer:
		schema.Indexer = &memdb.CompoundMultiIndex{Indexes: []memdb.Indexer{&namespaceIndex{}, indexer}}
	default:
		schema.Indexer = &memdb.CompoundIndex{Indexes: []memdb.Indexer{&namespaceIndex{}, i}}
	}
}

// addNamespaceWildcardIndex prepends a namespaceWildcardIndex to the slice of indexes.
// If the indexer is a memdb.CompoundMultiIndex a
// namespaceWildcardIndex is prepended.
// If the indexer is some other type, a new memdb.CompoundMultiIndex will be created
// so that the namespaceWildcardIndex can be prepended.
func addNamespaceWildcardIndex(schema *memdb.IndexSchema) {
	indexer := schema.Indexer
	switch i := indexer.(type) {
	case *memdb.CompoundMultiIndex:
		i.Indexes = append([]memdb.Indexer{&namespaceWildcardIndex{}}, i.Indexes...)
	default:
		schema.Indexer = &memdb.CompoundMultiIndex{Indexes: []memdb.Indexer{&namespaceWildcardIndex{}, i}}
	}
}

type enterpriseIndexable interface {
	partitionIndexable
	namespaceIndexable
}

type partitionIndexable interface {
	PartitionOrDefault() string
}

type namespaceIndexable interface {
	NamespaceOrDefault() string
}

// indexWithEnterpriseIndexable adds partition and namespace to the index.
func indexWithEnterpriseIndexable(
	fn func(interface{}) ([]byte, error),
	ops ...func(enterpriseIndexable) error,
) func(interface{}) ([]byte, error) {
	return func(raw interface{}) ([]byte, error) {
		v, err := fn(raw)
		if err != nil {
			return nil, err
		}

		e, ok := raw.(enterpriseIndexable)
		if !ok {
			return nil, fmt.Errorf("type must be enterpriseIndexable: %T", raw)
		}

		for _, op := range ops {
			if err := op(e); err != nil {
				return nil, err
			}
		}

		ap := e.PartitionOrDefault()
		ns := e.NamespaceOrDefault()
		b := newIndexBuilder(len(v) + len(ns) + len(ap) + 2)
		b.String(ap)
		b.String(ns)
		b.Raw(v)
		return b.Bytes(), nil
	}
}

// indexWithNamespace adds only the namespace to the index.
func indexWithNamespace(
	fn func(interface{}) ([]byte, error),
	ops ...func(enterpriseIndexable) error,
) func(interface{}) ([]byte, error) {
	return func(raw interface{}) ([]byte, error) {
		v, err := fn(raw)
		if err != nil {
			return nil, err
		}

		e, ok := raw.(enterpriseIndexable)
		if !ok {
			return nil, fmt.Errorf("type must be enterpriseIndexable: %T", raw)
		}

		for _, op := range ops {
			if err := op(e); err != nil {
				return nil, err
			}
		}

		ns := e.NamespaceOrDefault()
		b := newIndexBuilder(len(v) + len(ns) + 1)
		b.String(ns)
		b.Raw(v)
		return b.Bytes(), nil
	}
}

// indexWithPartition adds only the partition to the index.
func indexWithPartition(
	fn func(interface{}) ([]byte, error),
	ops ...func(enterpriseIndexable) error,
) func(interface{}) ([]byte, error) {
	return func(raw interface{}) ([]byte, error) {
		v, err := fn(raw)
		if err != nil {
			return nil, err
		}

		e, ok := raw.(enterpriseIndexable)
		if !ok {
			return nil, fmt.Errorf("type must be enterpriseIndexable: %T", raw)
		}

		for _, op := range ops {
			if err := op(e); err != nil {
				return nil, err
			}
		}

		ap := e.PartitionOrDefault()
		b := newIndexBuilder(len(v) + len(ap) + 1)
		b.String(ap)
		b.Raw(v)
		return b.Bytes(), nil
	}
}

// multiIndexWithPartition adds the partition to multiple indices, and returns a list of multiple indices.
func multiIndexWithPartition(
	fn func(interface{}) ([][]byte, error),
	ops ...func(enterpriseIndexable) error,
) func(interface{}) ([][]byte, error) {
	return func(raw interface{}) ([][]byte, error) {
		results, err := fn(raw)
		if err != nil {
			return nil, err
		}

		e, ok := raw.(enterpriseIndexable)
		if !ok {
			return nil, fmt.Errorf("type must be enterpriseIndexable: %T", raw)
		}

		for _, op := range ops {
			if err := op(e); err != nil {
				return nil, err
			}
		}

		ap := e.PartitionOrDefault()
		for i, v := range results {
			b := newIndexBuilder(len(v) + len(ap) + 1)
			b.String(ap)
			b.Raw(v)
			results[i] = b.Bytes()
		}
		return results, nil
	}
}

// indexWithPartitionNoOps adds only the partition to the index, and doesn't run validation operations so it doesn't require an enterpriseIndexable input.
func indexWithPartitionNoOps(
	fn func(interface{}) ([]byte, error),
) func(interface{}) ([]byte, error) {
	return func(raw interface{}) ([]byte, error) {
		v, err := fn(raw)
		if err != nil {
			return nil, err
		}

		e, ok := raw.(partitionIndexable)
		if !ok {
			return nil, fmt.Errorf("type must be partitionIndexable: %T", raw)
		}

		ap := e.PartitionOrDefault()
		b := newIndexBuilder(len(v) + len(ap) + 1)
		b.String(ap)
		b.Raw(v)
		return b.Bytes(), nil
	}
}

// multiIndexWithPartitionNoOps adds the partition to multiple indices, and returns a list of multiple indices and doesn't run validation operations so it doesn't require an enterpriseIndexable input.
func multiIndexWithPartitionNoOps(
	fn func(interface{}) ([][]byte, error),
) func(interface{}) ([][]byte, error) {
	return func(raw interface{}) ([][]byte, error) {
		results, err := fn(raw)
		if err != nil {
			return nil, err
		}

		e, ok := raw.(partitionIndexable)
		if !ok {
			return nil, fmt.Errorf("type must be partitionIndexable: %T", raw)
		}

		ap := e.PartitionOrDefault()
		for i, v := range results {
			b := newIndexBuilder(len(v) + len(ap) + 1)
			b.String(ap)
			b.Raw(v)
			results[i] = b.Bytes()
		}
		return results, nil
	}
}

func validateNotWildcardNamespace(e enterpriseIndexable) error {
	if e.NamespaceOrDefault() == pbnamespace.WildcardName {
		return fmt.Errorf("cannot query using wildcard namespace")
	}
	return nil
}

func validateNotWildcardPartition(e enterpriseIndexable) error {
	// TODO(partitions): use this more?
	if e.PartitionOrDefault() == pbpartition.WildcardName {
		return fmt.Errorf("cannot query using wildcard partition")
	}
	return nil
}

// multiIndexWithPartition adds the partition and namespace to multiple indices, and returns a list of multiple indices.
func multiIndexWithEnterpriseIndexable(
	fn func(interface{}) ([][]byte, error),
	ops ...func(enterpriseIndexable) error,
) func(interface{}) ([][]byte, error) {
	return func(raw interface{}) ([][]byte, error) {
		results, err := fn(raw)
		if err != nil {
			return nil, err
		}

		e, ok := raw.(enterpriseIndexable)
		if !ok {
			return nil, fmt.Errorf("type must be enterpriseIndexable: %T", raw)
		}

		for _, op := range ops {
			if err := op(e); err != nil {
				return nil, err
			}
		}

		ap := e.PartitionOrDefault()
		ns := e.NamespaceOrDefault()
		for i, v := range results {
			b := newIndexBuilder(len(v) + len(ns) + len(ap) + 2)
			b.String(ap)
			b.String(ns)
			b.Raw(v)
			results[i] = b.Bytes()
		}
		return results, nil
	}
}

// indexWithWildcardNamespaceAndPartition wraps an single indexer function and returns a
// multi-indexer function which will produce three indexes: one with the true namespace and partition,
// one with the wildcard namespace prefixed, and one with both wildcard partition and namespace prefixed.
func indexWithWildcardNamespaceAndPartition(
	fn func(interface{}) ([]byte, error),
	ops ...func(enterpriseIndexable) error,
) func(interface{}) ([][]byte, error) {
	return func(raw interface{}) ([][]byte, error) {
		v, err := fn(raw)
		if err != nil {
			return nil, err
		}

		e, ok := raw.(enterpriseIndexable)
		if !ok {
			return nil, fmt.Errorf("type must be enterpriseIndexable: %T", raw)
		}

		for _, op := range ops {
			if err := op(e); err != nil {
				return nil, err
			}
		}

		combinations := []struct {
			ap string
			ns string
		}{
			{
				ap: pbpartition.WildcardName,
				ns: pbnamespace.WildcardName,
			},
			{
				ap: e.PartitionOrDefault(),
				ns: pbnamespace.WildcardName,
			},
			{
				ap: e.PartitionOrDefault(),
				ns: e.NamespaceOrDefault(),
			},
		}

		result := make([][]byte, 0, 3)
		for _, c := range combinations {
			b := newIndexBuilder(len(v) + len(c.ns) + len(c.ap) + 2)
			b.String(c.ap)
			b.String(c.ns)
			b.Raw(v)
			result = append(result, b.Bytes())
		}
		return result, nil
	}
}

// indexWithWildcardNamespace wraps an single indexer function and returns a
// multi-indexer function which will produce two indexes: one with the namespace
// prefixed, and one with the wildcard namespace prefixed.
func indexWithWildcardNamespace(
	fn func(interface{}) ([]byte, error),
	ops ...func(enterpriseIndexable) error,
) func(interface{}) ([][]byte, error) {
	return func(raw interface{}) ([][]byte, error) {
		v, err := fn(raw)
		if err != nil {
			return nil, err
		}

		e, ok := raw.(enterpriseIndexable)
		if !ok {
			return nil, fmt.Errorf("type must be enterpriseIndexable: %T", raw)
		}

		for _, op := range ops {
			if err := op(e); err != nil {
				return nil, err
			}
		}

		ap := e.PartitionOrDefault()
		result := make([][]byte, 0, 2)
		for _, ns := range []string{
			e.NamespaceOrDefault(),
			pbnamespace.WildcardName,
		} {
			b := newIndexBuilder(len(v) + len(ns) + len(ap) + 2)
			b.String(ap)
			b.String(ns)
			b.Raw(v)
			result = append(result, b.Bytes())
		}
		return result, nil
	}
}

// indexWithWildcardNamespaceOnly is the same as indexWithWildcardNamespace, but does not attach partition.
func indexWithWildcardNamespaceOnly(
	fn func(interface{}) ([]byte, error),
	ops ...func(enterpriseIndexable) error,
) func(interface{}) ([][]byte, error) {
	return func(raw interface{}) ([][]byte, error) {
		v, err := fn(raw)
		if err != nil {
			return nil, err
		}

		e, ok := raw.(enterpriseIndexable)
		if !ok {
			return nil, fmt.Errorf("type must be enterpriseIndexable: %T", raw)
		}

		for _, op := range ops {
			if err := op(e); err != nil {
				return nil, err
			}
		}

		result := make([][]byte, 0, 2)
		for _, ns := range []string{
			e.NamespaceOrDefault(),
			pbnamespace.WildcardName,
		} {
			b := newIndexBuilder(len(v) + len(ns) + 1)
			b.String(ns)
			b.Raw(v)
			result = append(result, b.Bytes())
		}
		return result, nil
	}
}

// namespaceIndex is a memdb.SingleIndexer which indexes all items by their
// namespace name.
//
// By default the namespace name is read from the field Namespace. To specify
// a different field set fieldName to the name of the field.
type namespaceIndex struct {
	fieldName string
}

func (index *namespaceIndex) FromObject(obj interface{}) (bool, []byte, error) {
	v := reflect.ValueOf(obj)
	v = reflect.Indirect(v) // Dereference the pointer if any

	fieldName := "Namespace"
	if index != nil && index.fieldName != "" {
		fieldName = index.fieldName
	}

	// We embed the EnterpriseMeta struct in others
	fv := v.FieldByName(fieldName)
	isPtr := fv.Kind() == reflect.Ptr
	fv = reflect.Indirect(fv)
	if !isPtr && !fv.IsValid() {
		return false, nil,
			fmt.Errorf("field '%s' for %#v is invalid %v ", fieldName, obj, isPtr)
	}

	// if its a pointer and nil then default it
	ns := ""
	if !isPtr || fv.IsValid() {
		ns = fv.String()
	}

	if ns == "" {
		ns = pbnamespace.DefaultName
	} else {
		// ensure its lower case - not needed for the default case as its already correct
		ns = strings.ToLower(ns)
	}

	// Add the null character as a terminator
	ns += "\x00"
	return true, []byte(ns), nil
}

func (index *namespaceIndex) FromArgs(args ...interface{}) ([]byte, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("must provide only a single argument")
	}
	ns, ok := args[0].(string)
	if !ok {
		return nil, fmt.Errorf("argument must be a string: %#v", args[0])
	}

	if ns == "" {
		ns = pbnamespace.DefaultName
	}

	ns = strings.ToLower(ns)

	// Add the null character as a terminator
	ns += "\x00"
	return []byte(ns), nil
}

func (index *namespaceIndex) PrefixFromArgs(args ...interface{}) ([]byte, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("must provide only a single argument")
	}
	ns, ok := args[0].(string)
	if !ok {
		return nil, fmt.Errorf("argument must be a string: %#v", args[0])
	}

	return []byte(strings.ToLower(ns)), nil
}

// namespaceWildcardIndex is a memdb.MultiIndexer which indexes all items with
// both their namespace name and the wildcard namespace.
//
// By default the namespace name is read from the field Namespace. To specify
// a different field set namespaceIndex.fieldName to the name of the
// field.
type namespaceWildcardIndex struct {
	*namespaceIndex
}

func (index *namespaceWildcardIndex) FromObject(raw interface{}) (bool, [][]byte, error) {
	ok, val, err := index.namespaceIndex.FromObject(raw)
	if err != nil || !ok {
		return false, nil, err
	}

	// This can be indexed using a real namespace or the wildcard ns
	return true, [][]byte{val, []byte(pbnamespace.WildcardName + "\x00")}, nil
}

func (index *namespaceWildcardIndex) FromArgs(args ...interface{}) ([]byte, error) {
	return index.namespaceIndex.FromArgs(args...)
}

func (index *namespaceWildcardIndex) PrefixFromArgs(args ...interface{}) ([]byte, error) {
	return index.namespaceIndex.PrefixFromArgs(args...)
}
