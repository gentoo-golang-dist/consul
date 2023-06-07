//go:build consulent
// +build consulent

package agent

func init() {
	registerEndpoint("/v1/acl/oidc/auth-url", []string{"POST"}, (*HTTPHandlers).ACLOIDCAuthURL)
	registerEndpoint("/v1/acl/oidc/callback", []string{"POST"}, (*HTTPHandlers).ACLOIDCCallback)
	registerEndpoint("/v1/internal/ui/oidc-auth-methods", []string{"GET"}, (*HTTPHandlers).UIOIDCAuthMethods)
	registerEndpoint("/v1/namespace", []string{"PUT"}, (*HTTPHandlers).NamespaceCreate)
	registerEndpoint("/v1/namespaces", []string{"GET"}, (*HTTPHandlers).NamespaceList)
	registerEndpoint("/v1/namespace/", []string{"GET", "PUT", "DELETE"}, (*HTTPHandlers).NamespaceCRUD)
	registerEndpoint("/v1/operator/area", []string{"GET", "POST"}, (*HTTPHandlers).OperatorAreaGeneral)
	registerEndpoint("/v1/operator/area/", []string{"GET", "PUT", "DELETE"}, (*HTTPHandlers).OperatorAreaSpecific)
	registerEndpoint("/v1/operator/audit-hash", []string{"POST"}, (*HTTPHandlers).operatorAuditHash)
	registerEndpoint("/v1/operator/segment", []string{"GET"}, (*HTTPHandlers).OperatorSegmentList)
	registerEndpoint("/v1/operator/license", []string{"GET"}, (*HTTPHandlers).OperatorLicenseGeneral)
	registerEndpoint("/v1/partition", []string{"PUT"}, (*HTTPHandlers).PartitionCreate)
	registerEndpoint("/v1/partitions", []string{"GET"}, (*HTTPHandlers).PartitionList)
	registerEndpoint("/v1/partition/", []string{"GET", "PUT", "DELETE"}, (*HTTPHandlers).PartitionCRUD)
}
