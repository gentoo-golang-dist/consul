//go:build consulent
// +build consulent

package acl

import (
	"errors"
	"fmt"
)

// These error constants define the standard ACL error types. The values
// must not be changed since the error values are sent via RPC calls
// from older clients and may not have the correct type.
const (
	errPartitionWildCardDisallowed = "Wildcards are not allowed in the partition field; wildcards are only allowed in  the namespace field"
)

var (
	// ErrPartitionWildCardDisallowed is returned when someone uses the wildcard in the partition field
	ErrPartitionWildCardDisallowed = errors.New(errPartitionWildCardDisallowed)
)

// In some sense we really want this to contain an EnterpriseMeta, but
// this turns out to be a convenient place to hang helper functions off of.
type ResourceDescriptor struct {
	Name      string
	Partition string
	Namespace string
}

func NewResourceDescriptor(name string, ctx *AuthorizerContext) ResourceDescriptor {
	if ctx != nil {
		return ResourceDescriptor{Name: name, Partition: ctx.Partition, Namespace: ctx.Namespace}
	} else {
		return ResourceDescriptor{Name: name, Partition: "", Namespace: ""}
	}
}

func (od *ResourceDescriptor) ToString() string {
	if od.Partition != "" && od.Namespace != "" {
		return fmt.Sprintf("%s/%s/%s", od.Partition, od.Namespace, od.Name)
	} else {
		return od.Name
	}
}
