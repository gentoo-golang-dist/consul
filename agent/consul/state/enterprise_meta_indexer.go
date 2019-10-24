// +build consulent

package state

import (
	"fmt"
	"reflect"
	"strings"

	"github.com/hashicorp/consul/agent/agentpb"
	"github.com/hashicorp/consul/agent/structs"
)

type NamespaceIndex struct {
}

func (index *NamespaceIndex) FromObject(obj interface{}) (bool, []byte, error) {
	v := reflect.ValueOf(obj)
	v = reflect.Indirect(v) // Dereference the pointer if any

	// We embed the EnterpriseMeta struct in others
	fv := v.FieldByName("EnterpriseMeta")
	isPtr := fv.Kind() == reflect.Ptr
	fv = reflect.Indirect(fv)
	if !isPtr && !fv.IsValid() || !fv.CanInterface() {
		return false, nil,
			fmt.Errorf("field 'EnterpriseMeta' for %#v is invalid %v ", obj, isPtr)
	}

	entMeta, ok := fv.Interface().(structs.EnterpriseMeta)
	if !ok {
		return false, nil, fmt.Errorf("Field 'EnterpriseMeta' is not of type structs.EnterpriseMeta")
	}

	ns := entMeta.Namespace
	if ns == "" {
		ns = agentpb.NamespaceDefaultName
	}

	// ensure it's lowercase
	ns = strings.ToLower(ns)

	// Add the null character as a terminator
	ns += "\x00"
	return true, []byte(ns), nil
}

func (index *NamespaceIndex) FromArgs(args ...interface{}) ([]byte, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("must provide only a single argument")
	}
	ns, ok := args[0].(string)
	if !ok {
		return nil, fmt.Errorf("argument must be a string: %#v", args[0])
	}

	if ns == "" {
		ns = agentpb.NamespaceDefaultName
	}

	ns = strings.ToLower(ns)

	// Add the null character as a terminator
	ns += "\x00"
	return []byte(ns), nil
}

func (index *NamespaceIndex) PrefixFromArgs(args ...interface{}) ([]byte, error) {
	val, err := index.FromArgs(args...)
	if err != nil {
		return nil, err
	}

	// Strip the null terminator, the rest is a prefix
	n := len(val)
	if n > 0 {
		return val[:n-1], nil
	}
	return val, nil
}

type NamespaceMultiIndex struct {
	*NamespaceIndex
}

func (index *NamespaceMultiIndex) FromObject(raw interface{}) (bool, [][]byte, error) {
	ok, val, err := index.NamespaceIndex.FromObject(raw)
	if err != nil || !ok {
		return false, nil, err
	}

	// This can be indexed using a real namespace or the wildcard ns
	return true, [][]byte{val, []byte(agentpb.NamespaceWildcardName + "\x00")}, nil
}

func (index *NamespaceMultiIndex) FromArgs(args ...interface{}) ([]byte, error) {
	return index.NamespaceIndex.FromArgs(args...)
}

func (index *NamespaceMultiIndex) PrefixFromArgs(args ...interface{}) ([]byte, error) {
	return index.NamespaceIndex.PrefixFromArgs(args...)
}
