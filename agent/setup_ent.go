// +build consulent

package agent

import (
	"fmt"
	"time"

	autoconf "github.com/hashicorp/consul/agent/auto-config"
	"github.com/hashicorp/consul/agent/config"
	"github.com/hashicorp/consul/agent/consul"
	"github.com/hashicorp/consul/agent/licensemanager"
)

func initEnterpriseBaseDeps(d BaseDeps, cfg *config.RuntimeConfig) (BaseDeps, error) {
	var entDeps consul.EnterpriseDeps
	entDeps.LicenseManager = licensemanager.New(d.Logger, &licensemanager.LicensingConfig{
		ExpirationCheckInterval: time.Second * 30,
	})

	// we require that this is buffered so that we can prime the chan with data prior
	// to the license manager that will read from it actually being running yet.
	entDeps.LicenseUpdateCh = make(chan struct{}, 1)

	d.EnterpriseDeps = entDeps
	return d, nil
}

func initEnterpriseAutoConfig(d consul.EnterpriseDeps) autoconf.EnterpriseConfig {
	if d.LicenseManager == nil {
		panic(fmt.Errorf("a license manager is required"))
	}
	return autoconf.EnterpriseConfig{
		LicenseManager:  d.LicenseManager,
		LicenseUpdateCh: d.LicenseUpdateCh,
	}
}
