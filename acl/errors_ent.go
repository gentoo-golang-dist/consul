//go:build consulent
// +build consulent

package acl

import "fmt"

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
