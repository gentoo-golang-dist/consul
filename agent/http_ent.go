// +build consulent

package agent

import (
	"net/http"

	"github.com/hashicorp/consul-licensing/license"
	"github.com/hashicorp/consul/agent/agentpb"
	"github.com/hashicorp/consul/agent/structs"
)

func (s *HTTPServer) parseEntMetaNS(req *http.Request) string {
	ns := ""
	if headerNS := req.Header.Get("X-Consul-Namespace"); headerNS != "" {
		ns = headerNS
	}
	if queryNS := req.URL.Query().Get("ns"); queryNS != "" {
		ns = queryNS
	}

	return ns
}

func (s *HTTPServer) parseEntMetaNoWildcard(req *http.Request, entMeta *structs.EnterpriseMeta) error {
	ns := s.parseEntMetaNS(req)
	if ns == agentpb.NamespaceWildcardName {
		return BadRequestError{Reason: "Cannot use a wildcard namespace with this endpoint"}
	}

	entMeta.Namespace = ns
	return nil
}

func (s *HTTPServer) parseEntMeta(req *http.Request, entMeta *structs.EnterpriseMeta) error {
	entMeta.Namespace = s.parseEntMetaNS(req)
	return nil
}

func (s *HTTPServer) rewordUnknownEnterpriseFieldError(err error) error {
	return err
}

func (s *HTTPServer) addEnterpriseHTMLTemplateVars(vars map[string]interface{}) {
	vars["NamespacesEnabled"] = s.agent.delegate.FeatureCheck(license.FeatureNamespaces, true, false) == nil
	vars["SSOEnabled"] = s.agent.delegate.FeatureCheck(license.FeatureSSO, true, false) == nil
}

func parseACLAuthMethodEnterpriseMeta(req *http.Request, meta *structs.ACLAuthMethodEnterpriseMeta) error {
	if methodNS := req.URL.Query().Get("authmethod-ns"); methodNS != "" {
		meta.AuthMethodNamespace = methodNS
	}

	return nil
}

// fixme(kit): auditReq is a noop stub while we merge auditing in
func (s *HTTPServer) auditReq(req *http.Request) interface{} {
	return nil
}

// fixme(kit): auditResp is a noop stub while we merge auditing in
func (s *HTTPServer) auditResp(reqPayload interface{}, httpCode int) {
}
