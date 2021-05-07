// +build consulent

package agent

import (
	"time"

	"github.com/hashicorp/consul/agent/config"
	"github.com/hashicorp/consul/agent/consul"
	"github.com/hashicorp/consul/agent/licensemanager"
)

func initEnterpriseBaseDeps(d BaseDeps, cfg *config.RuntimeConfig) (BaseDeps, error) {
	var entDeps consul.EnterpriseDeps
	entDeps.LicenseManager = licensemanager.New(d.Logger, &licensemanager.LicensingConfig{
		ExpirationCheckInterval: time.Second * 30,
	})

	d.EnterpriseDeps = entDeps

	return d, nil
}
