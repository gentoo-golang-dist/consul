//go:build consulent
// +build consulent

package structs

func (e *ExportedServicesConfigEntry) validateServicesEnterprise() error {
	// No-op. This function is only used to ensure sameness groups and partitions are not allowed in OSS.
	return nil
}
