// +build consulent

package structs

func (t *DiscoveryTarget) GetEnterpriseMetadata() *EnterpriseMeta {
	entMeta := &EnterpriseMeta{Namespace: t.Namespace}
	entMeta.Normalize()
	return entMeta
}
