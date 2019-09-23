// +build consulent

package consul

import (
	"fmt"

	"github.com/hashicorp/consul/agent/agentpb"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/go-version"
)

var (
	// TODO (namespaces) change this to 1.7.0 later on. If we do it now
	// then we wont be able to actually use namespaces. We should really
	// change how we set versions to have the authoritative value in
	// version.go and not linked in from the output of git describe.
	minNamespaceVersion = version.Must(version.NewVersion("1.6.1"))
)

func (s *Server) initializeNamespaces() error {
	// we only inject Namespaces in the primary datacenter
	if s.config.PrimaryDatacenter != s.config.Datacenter {
		return nil
	}

	if !ServersMeetMinimumVersion(s.LANMembers(), minNamespaceVersion) {
		s.logger.Printf("[WARN] consul: not initializing the %q namespace - server versions not new enough", agentpb.NamespaceDefaultName)
		return nil
	}

	_, ns, err := s.fsm.State().NamespaceRead(nil, agentpb.NamespaceDefaultName)
	if err != nil {
		return fmt.Errorf("failed to lookup the builtin %q namespace: %v", agentpb.NamespaceDefaultName, err)
	}

	// abort without error if the namespace already exists
	if ns != nil {
		return nil
	}

	req := agentpb.NamespaceRaftWriteRequest{
		Namespaces: []*agentpb.Namespace{
			&agentpb.Namespace{
				Name:        agentpb.NamespaceDefaultName,
				Description: "Builtin Default Namespace",
			},
		},
	}

	resp, err := s.raftApplyProtobuf(structs.NamespaceWriteRequestType, &req)
	if err == nil {
		if respErr, ok := resp.(error); ok {
			err = respErr
		}
	}

	if err != nil {
		return fmt.Errorf("failed to create the builtin %q namespace: %v", agentpb.NamespaceDefaultName, err)
	}

	s.logger.Printf("[INFO] consul: Created the builtin namespace %q", agentpb.NamespaceDefaultName)

	return nil
}
