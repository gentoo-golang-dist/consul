// +build consulent

package structs

func (us *Upstream) GetEnterpriseMeta() *EnterpriseMeta {
	if us == nil {
		return DefaultEnterpriseMeta()
	}
	return &EnterpriseMeta{Namespace: us.DestinationNamespace}
}

func (us *Upstream) DestinationID() ServiceID {
	return ServiceID{
		ID:             us.DestinationName,
		EnterpriseMeta: EnterpriseMeta{Namespace: us.DestinationNamespace},
	}
}
