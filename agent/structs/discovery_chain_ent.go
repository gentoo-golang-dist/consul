//go:build consulent
// +build consulent

package structs

func (t *DiscoveryTarget) GetEnterpriseMetadata() *EnterpriseMeta {
	entMeta := &EnterpriseMeta{Namespace: t.Namespace, Partition: t.Partition}
	entMeta.Normalize()
	return entMeta
}
