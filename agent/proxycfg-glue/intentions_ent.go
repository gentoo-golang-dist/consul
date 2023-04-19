//go:build consulent
// +build consulent

package proxycfgglue

import (
	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/private/pbsubscribe"
)

func (s serverIntentions) buildSubjects(serviceName string, entMeta acl.EnterpriseMeta) []*pbsubscribe.NamedSubject {
	// Based on getIntentionPrecedenceMatchServiceNames in the state package.
	switch {
	// Requested: <partition>/*/*
	//     Watch: <partition>/*/*
	case entMeta.Namespace == structs.WildcardSpecifier:
		return []*pbsubscribe.NamedSubject{
			{
				Key:       structs.WildcardSpecifier,
				Namespace: structs.WildcardSpecifier,
				Partition: entMeta.Partition,
				PeerName:  structs.DefaultPeerKeyword,
			},
		}
	// Requested: <partition>/<namespace>/*
	//     Watch: <partition>/<namespace>/*
	//            <partition>/*/*
	case serviceName == structs.WildcardSpecifier:
		return []*pbsubscribe.NamedSubject{
			{
				Key:       structs.WildcardSpecifier,
				Namespace: entMeta.Namespace,
				Partition: entMeta.Partition,
				PeerName:  structs.DefaultPeerKeyword,
			},
			{
				Key:       structs.WildcardSpecifier,
				Namespace: structs.WildcardSpecifier,
				Partition: entMeta.Partition,
				PeerName:  structs.DefaultPeerKeyword,
			},
		}
	// Requested: <partition>/<namespace>/<service>
	//     Watch: <partition>/<namespace>/<service>
	//            <partition>/<namespace>/*
	//            <partition>/*/*
	default:
		return []*pbsubscribe.NamedSubject{
			{
				Key:       serviceName,
				Namespace: entMeta.Namespace,
				Partition: entMeta.Partition,
				PeerName:  structs.DefaultPeerKeyword,
			},
			{
				Key:       structs.WildcardSpecifier,
				Namespace: entMeta.Namespace,
				Partition: entMeta.Partition,
				PeerName:  structs.DefaultPeerKeyword,
			},
			{
				Key:       structs.WildcardSpecifier,
				Namespace: structs.WildcardSpecifier,
				Partition: entMeta.Partition,
				PeerName:  structs.DefaultPeerKeyword,
			},
		}
	}
}
