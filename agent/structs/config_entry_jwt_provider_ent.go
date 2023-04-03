// Copyright (c) HashiCorp, Inc.

//go:build consulent
// +build consulent

package structs

func (e *JWTProviderConfigEntry) validatePartition() error {
	// No-op. This function is only used to ensure partitions are not allowed in OSS.
	return nil
}
