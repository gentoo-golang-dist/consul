// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: BUSL-1.1

//go:build linux
// +build linux

<<<<<<<< HEAD:agent/xds/platform/net_linux.go
package platform
========
package kernelsupport
>>>>>>>> 6feee11f50 (proxystate: listeners converter and xds compiles):agent/xds/kernelsupport/net_linux.go

import (
	"fmt"
	"os"
	"sync"
)

const ipv6SupportProcFile = "/proc/net/if_inet6"

var (
	ipv6SupportOnce  sync.Once
	ipv6Supported    bool
	ipv6SupportedErr error
)

<<<<<<<< HEAD:agent/xds/platform/net_linux.go
func SupportsIPv6() (bool, error) {
========
func KernelSupportsIPv6() (bool, error) {
>>>>>>>> 6feee11f50 (proxystate: listeners converter and xds compiles):agent/xds/kernelsupport/net_linux.go
	ipv6SupportOnce.Do(func() {
		ipv6Supported, ipv6SupportedErr = checkIfKernelSupportsIPv6()
	})
	return ipv6Supported, ipv6SupportedErr
}

func checkIfKernelSupportsIPv6() (bool, error) {
	_, err := os.Stat(ipv6SupportProcFile)
	if os.IsNotExist(err) {
		return false, nil
	} else if err != nil {
		return false, fmt.Errorf("error checking for ipv6 support file %s: %w", ipv6SupportProcFile, err)
	}

	return true, nil
}
