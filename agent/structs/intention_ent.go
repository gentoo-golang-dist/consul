// +build consulent

package structs

import (
	"github.com/hashicorp/consul/acl"
)

func (ixn *Intention) SourceEnterpriseMeta() *EnterpriseMeta {
	entMeta := NewEnterpriseMetaInDefaultPartition(ixn.SourceNS)
	return &entMeta
}

func (ixn *Intention) DestinationEnterpriseMeta() *EnterpriseMeta {
	entMeta := NewEnterpriseMetaInDefaultPartition(ixn.DestinationNS)
	return &entMeta
}

func (e *IntentionMatchEntry) GetEnterpriseMeta() *EnterpriseMeta {
	entMeta := NewEnterpriseMetaInDefaultPartition(e.Namespace)
	return &entMeta
}

func (e *IntentionQueryExact) SourceEnterpriseMeta() *EnterpriseMeta {
	entMeta := NewEnterpriseMetaInDefaultPartition(e.SourceNS)
	return &entMeta
}

func (e *IntentionQueryExact) DestinationEnterpriseMeta() *EnterpriseMeta {
	entMeta := NewEnterpriseMetaInDefaultPartition(e.DestinationNS)
	return &entMeta
}

// FillAuthzContext for the Intention will choose either the SourceNS or DestinationNS
// of the intention to populate the AuthorizerContext.Namespace field.
func (ixn *Intention) FillAuthzContext(authzContext *acl.AuthorizerContext, dest bool) {
	if dest {
		authzContext.Namespace = ixn.DestinationNS
	} else {
		authzContext.Namespace = ixn.SourceNS
	}
}

// FillAuthzContext on the IntentionMatchEntry is responsible for translating the Namespace
// field of the entry to the Namespace field of the AuthorizerContext.
func (entry *IntentionMatchEntry) FillAuthzContext(authzContext *acl.AuthorizerContext) {
	authzContext.Namespace = entry.Namespace
}

// FillAuthzContext populates the AuthorizerContext.Namespace field with the DestinationNS
// field of the IntentionQueryCheck.
func (check *IntentionQueryCheck) FillAuthzContext(authzContext *acl.AuthorizerContext) {
	// At some point in the future we may want to make this like FillAuthzContext for the
	// Intention type where we can switch on src vs dest but for now we wouldn't use it
	// anywhere so I didn't add the branching.
	authzContext.Namespace = check.DestinationNS
}

// DefaultNamespaces will fill in the SourceNS and DestinationNS fields with
// the default value if they are empty strings.
//
// This should only be invoked by the Server.
func (ixn *Intention) DefaultNamespaces(entMeta *EnterpriseMeta) {
	if ixn.SourceNS == "" {
		ixn.SourceNS = entMeta.NamespaceOrDefault()
	}
	if ixn.DestinationNS == "" {
		ixn.DestinationNS = entMeta.NamespaceOrDefault()
	}
}

// FillNonDefaultNamespaces will populate the SourceNS and DestinationNS fields
// if they are empty with the proper defaults, but only if the proper defaults
// are themselves not "default".
//
// This should usually be invoked by the Client.
func (ixn *Intention) FillNonDefaultNamespaces(entMeta *EnterpriseMeta) {
	if ixn == nil {
		return
	}
	if ixn.SourceNS == "" {
		ixn.SourceNS = entMeta.NamespaceOrEmpty()
	}
	if ixn.DestinationNS == "" {
		ixn.DestinationNS = entMeta.NamespaceOrEmpty()
	}
}
