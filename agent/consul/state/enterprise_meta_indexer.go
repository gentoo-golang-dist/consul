// +build consulent

package state

import (
	"fmt"
	"reflect"
	"strings"

	"github.com/hashicorp/consul/agent/agentpb"
)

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
		ns = agentpb.NamespaceDefaultName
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
		ns = agentpb.NamespaceDefaultName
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

type namespaceMultiIndex struct {
	*namespaceIndex
}

func (index *namespaceMultiIndex) FromObject(raw interface{}) (bool, [][]byte, error) {
	ok, val, err := index.namespaceIndex.FromObject(raw)
	if err != nil || !ok {
		return false, nil, err
	}

	// This can be indexed using a real namespace or the wildcard ns
	return true, [][]byte{val, []byte(agentpb.NamespaceWildcardName + "\x00")}, nil
}

func (index *namespaceMultiIndex) FromArgs(args ...interface{}) ([]byte, error) {
	return index.namespaceIndex.FromArgs(args...)
}

func (index *namespaceMultiIndex) PrefixFromArgs(args ...interface{}) ([]byte, error) {
	return index.namespaceIndex.PrefixFromArgs(args...)
}
