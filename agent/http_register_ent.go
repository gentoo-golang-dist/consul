// +build consulent

package agent

func init() {
	registerEndpoint("/v1/acl/oidc/auth-url", []string{"POST"}, (*HTTPServer).ACLOIDCAuthURL)
	registerEndpoint("/v1/acl/oidc/callback", []string{"POST"}, (*HTTPServer).ACLOIDCCallback)
	registerEndpoint("/v1/internal/ui/oidc-auth-methods", []string{"GET"}, (*HTTPServer).UIOIDCAuthMethods)
	registerEndpoint("/v1/namespace", []string{"PUT"}, (*HTTPServer).NamespaceCreate)
	registerEndpoint("/v1/namespaces", []string{"GET"}, (*HTTPServer).NamespaceList)
	registerEndpoint("/v1/namespace/", []string{"GET", "PUT", "DELETE"}, (*HTTPServer).NamespaceCRUD)
	registerEndpoint("/v1/operator/area", []string{"GET", "POST"}, (*HTTPServer).OperatorAreaGeneral)
	registerEndpoint("/v1/operator/area/", []string{"GET", "PUT", "DELETE"}, (*HTTPServer).OperatorAreaSpecific)
	registerEndpoint("/v1/operator/segment", []string{"GET"}, (*HTTPServer).OperatorSegmentList)
	registerEndpoint("/v1/operator/license", []string{"GET", "PUT", "DELETE"}, (*HTTPServer).OperatorLicenseGeneral)
}
