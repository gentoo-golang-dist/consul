// +build consulent

package agent

import (
	"net/http"

	"github.com/hashicorp/consul/agent/agentpb"
	"github.com/hashicorp/consul/agent/structs"
)

func (s *HTTPServer) parseEntMeta(req *http.Request, entMeta *structs.EnterpriseMeta) {
	ns := agentpb.NamespaceDefaultName
	if headerNS := req.Header.Get("X-Consul-Namespace"); headerNS != "" {
		ns = headerNS
	}
	if queryNS := req.URL.Query().Get("ns"); queryNS != "" {
		ns = queryNS
	}
	if ns == "" {
		ns = agentpb.NamespaceDefaultName
	}
	entMeta.Namespace = ns
}
