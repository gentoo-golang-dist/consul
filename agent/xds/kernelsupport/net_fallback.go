// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: MPL-2.0

//go:build !linux
// +build !linux

<<<<<<<< HEAD:agent/xds/platform/net_fallback.go
package platform

func SupportsIPv6() (bool, error) {
========
package kernelsupport

func KernelSupportsIPv6() (bool, error) {
>>>>>>>> 6feee11f50 (proxystate: listeners converter and xds compiles):agent/xds/kernelsupport/net_fallback.go
	return true, nil
}
