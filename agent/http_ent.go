// +build consulent

package agent

import (
	"net/http"

	"github.com/hashicorp/consul/agent/structs"
)

func (s *HTTPServer) parseEntMeta(req *http.Request, entMeta *structs.EnterpriseMeta) error {
	ns := ""
	if headerNS := req.Header.Get("X-Consul-Namespace"); headerNS != "" {
		ns = headerNS
	}
	if queryNS := req.URL.Query().Get("ns"); queryNS != "" {
		ns = queryNS
	}
	entMeta.Namespace = ns
	return nil
}

func (s *HTTPServer) rewordUnknownEnterpriseFieldError(err error) error {
	return err
}
