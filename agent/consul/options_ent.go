//go:build consulent
// +build consulent

package consul

import (
	"github.com/hashicorp/consul/agent/licensemanager"
)

type EnterpriseDeps struct {
	LicenseManager  *licensemanager.LicenseManager
	LicenseUpdateCh chan string
}
