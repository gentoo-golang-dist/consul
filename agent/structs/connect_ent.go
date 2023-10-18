//go:build consulent

package structs

func (req *ConnectAuthorizeRequest) TargetNamespace() string {
	return req.EnterpriseMeta.NamespaceOrDefault()
}
