// +build consulent

package consul

import (
	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/agentpb"
)

func (s *Server) ResolveEnterpriseNamespace(nsName string) (bool, *agentpb.Namespace, error) {
	index, ns, err := s.fsm.State().NamespaceRead(nil, nsName)
	if err != nil {
		return true, nil, err
	} else if ns != nil {
		if ns.DeletedAt != nil && !ns.DeletedAt.IsZero() {
			return true, nil, acl.ErrNotFound
		}
		return true, ns, nil
	}

	// If the max index of the namespaces table is non-zero then we have replicated some namespaces.
	// Until then we may need to allow remote resolution.
	return s.InACLDatacenter() || index > 0, nil, NamespaceNotFoundError{Name: nsName}
}
