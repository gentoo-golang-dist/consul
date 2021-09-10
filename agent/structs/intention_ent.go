// +build consulent

package structs

import (
	"github.com/hashicorp/consul/acl"
)

func (ixn *Intention) SourceEnterpriseMeta() *EnterpriseMeta {
	entMeta := NewEnterpriseMetaWithPartition(ixn.SourcePartition, ixn.SourceNS)
	entMeta.Normalize()
	return &entMeta
}

func (ixn *Intention) DestinationEnterpriseMeta() *EnterpriseMeta {
	entMeta := NewEnterpriseMetaWithPartition(ixn.DestinationPartition, ixn.DestinationNS)
	entMeta.Normalize()
	return &entMeta
}

func (e *IntentionMatchEntry) GetEnterpriseMeta() *EnterpriseMeta {
	entMeta := NewEnterpriseMetaWithPartition(e.Partition, e.Namespace)
	entMeta.Normalize()
	return &entMeta
}

func (e *IntentionQueryExact) SourceEnterpriseMeta() *EnterpriseMeta {
	entMeta := NewEnterpriseMetaWithPartition(e.SourcePartition, e.SourceNS)
	entMeta.Normalize()
	return &entMeta
}

func (e *IntentionQueryExact) DestinationEnterpriseMeta() *EnterpriseMeta {
	entMeta := NewEnterpriseMetaWithPartition(e.DestinationPartition, e.DestinationNS)
	entMeta.Normalize()
	return &entMeta
}

// FillAuthzContext for the Intention will choose either the SourceNS or DestinationNS
// of the intention to populate the AuthorizerContext.Namespace field.
func (ixn *Intention) FillAuthzContext(authzContext *acl.AuthorizerContext, dest bool) {
	if dest {
		authzContext.Namespace = ixn.DestinationNS
		authzContext.Partition = ixn.DestinationPartition
	} else {
		authzContext.Namespace = ixn.SourceNS
		authzContext.Partition = ixn.SourcePartition
	}
}

// FillAuthzContext on the IntentionMatchEntry is responsible for translating the Namespace
// field of the entry to the Namespace field of the AuthorizerContext.
func (entry *IntentionMatchEntry) FillAuthzContext(authzContext *acl.AuthorizerContext) {
	authzContext.Namespace = entry.Namespace
	authzContext.Partition = entry.Partition
}

// FillAuthzContext populates the AuthorizerContext.Namespace field with the DestinationNS
// field of the IntentionQueryCheck.
func (check *IntentionQueryCheck) FillAuthzContext(authzContext *acl.AuthorizerContext) {
	// At some point in the future we may want to make this like FillAuthzContext for the
	// Intention type where we can switch on src vs dest but for now we wouldn't use it
	// anywhere so I didn't add the branching.
	authzContext.Namespace = check.DestinationNS
	authzContext.Partition = check.DestinationPartition
}

// FillPartitionAndNamespace will fill in empty source and destination partition/namespaces.
// If fillDefault is true, all fields are defaulted when the given enterprise meta does not
// specify them.
//
// fillDefault MUST be true on servers to ensure that all fields are populated on writes.
// fillDefault MUST be false on clients so that servers can correctly fill in the
// namespace/partition of the ACL token.
func (ixn *Intention) FillPartitionAndNamespace(entMeta *EnterpriseMeta, fillDefault bool) {
	if ixn == nil {
		return
	}
	var (
		ns        = entMeta.NamespaceOrEmpty()
		partition = entMeta.PartitionOrEmpty()
	)
	if fillDefault {
		if ns == "" {
			ns = acl.DefaultNamespaceName
		}
		if partition == "" {
			partition = acl.DefaultPartitionName
		}
	}

	if ixn.SourcePartition == "" {
		ixn.SourcePartition = partition
	}
	if ixn.SourceNS == "" {
		ixn.SourceNS = ns
	}
	if ixn.DestinationPartition == "" {
		ixn.DestinationPartition = partition
	}
	if ixn.DestinationNS == "" {
		ixn.DestinationNS = ns
	}
}

func (ixn *Intention) NormalizePartitionFields() {
	ixn.SourcePartition = PartitionOrDefault(ixn.SourcePartition)
	ixn.DestinationPartition = PartitionOrDefault(ixn.DestinationPartition)
}
