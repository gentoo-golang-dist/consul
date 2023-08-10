// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: MPL-2.0

//go:build consulent
// +build consulent

package consul

import (
	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/consul/state"
)

func (b *V1TenancyBridge) PartitionExists(partition string) (bool, error) {
	_, p, err := b.server.GetPartitionBackend().Store().PartitionRead(nil, partition)
	switch {
	case err != nil:
		return false, err
	case p == nil:
		return false, nil
	default:
		return true, nil
	}
}

func (b *V1TenancyBridge) IsPartitionMarkedForDeletion(partition string) (bool, error) {
	_, p, err := b.server.GetPartitionBackend().Store().PartitionRead(nil, partition)
	switch {
	case err != nil || p == nil:
		return false, err
	default:
		return p.DeletedAt != nil, nil
	}
}

func (b *V1TenancyBridge) NamespaceExists(partition, namespace string) (bool, error) {
	_, ns, err := b.server.GetState().NamespaceRead(nil, state.Query{
		Value:          namespace,
		EnterpriseMeta: acl.EnterpriseMeta{Partition: partition},
	})
	switch {
	case err != nil:
		return false, err
	case ns == nil:
		return false, nil
	default:
		return true, nil
	}
}

func (b *V1TenancyBridge) IsNamespaceMarkedForDeletion(partition, namespace string) (bool, error) {
	_, ns, err := b.server.GetState().NamespaceRead(nil, state.Query{
		Value:          namespace,
		EnterpriseMeta: acl.EnterpriseMeta{Partition: partition},
	})
	switch {
	case err != nil || ns == nil:
		return false, err
	default:
		return ns.DeletedAt != nil, nil
	}
}
