//go:build consulent

package agent

import (
	"crypto/ed25519"
	"fmt"
	"github.com/hashicorp/consul-licensing/license"
	"github.com/hashicorp/consul/agent/structs"
	"time"

	autoconf "github.com/hashicorp/consul/agent/auto-config"
	"github.com/hashicorp/consul/agent/config"
	"github.com/hashicorp/consul/agent/consul"
	"github.com/hashicorp/consul/agent/licensemanager"
)

var (
	// additionalLicensePublicKey specifies an ed25519 public key to also use
	// to validate licenses. This should only ever be set during testing
	// and is mainly used so that we can test out reloading licenses.
	additionalLicensePublicKey ed25519.PublicKey
)

func initEnterpriseBaseDeps(d BaseDeps, cfg *config.RuntimeConfig) (BaseDeps, error) {
	var entDeps consul.EnterpriseDeps
	var err error
	entDeps.LicenseManager, err = licensemanager.New(d.Logger, &licensemanager.LicensingConfig{
		ExpirationCheckInterval: time.Second * 30,
		BuildDate:               cfg.BuildDate,
		AdditionalPublicKey:     additionalLicensePublicKey,
	})

	if err != nil {
		return d, fmt.Errorf("error creating license manager: %w", err)
	}

	// we require that this is buffered so that we can prime the chan with data prior
	// to the license manager that will read from it actually being running yet.
	entDeps.LicenseUpdateCh = make(chan string, 1)

	d.EnterpriseDeps = entDeps
	return d, nil
}

func initEnterpriseAutoConfig(d consul.EnterpriseDeps, cfg *config.RuntimeConfig) autoconf.EnterpriseConfig {
	if d.LicenseManager == nil {
		panic(fmt.Errorf("a license manager is required"))
	}
	return autoconf.EnterpriseConfig{
		LicenseManager:        d.LicenseManager,
		LicenseUpdateCh:       d.LicenseUpdateCh,
		LicensePollBaseTime:   cfg.LicensePollBaseTime,
		LicensePollMaxTime:    cfg.LicensePollMaxTime,
		LicenseUpdateBaseTime: cfg.LicenseUpdateBaseTime,
		LicenseUpdateMaxTime:  cfg.LicenseUpdateMaxTime,
	}
}

// hasXDSCapability checks if the given service kind is allowed
func (b *BaseDeps) hasXDSCapability(kind structs.ServiceKind) (bool, error) {
	sm := b.LicenseManager.HasFeature(license.FeatureServiceMesh)
	switch kind {
	case structs.ServiceKindMeshGateway:
		// mesh gateway is always allowed
		return true, nil
	case structs.ServiceKindConnectProxy,
		structs.ServiceKindTerminatingGateway,
		structs.ServiceKindIngressGateway,
		structs.ServiceKindAPIGateway:
		// only available with service mesh license
		return sm, nil
	default:
		return false, fmt.Errorf("unknown service kind '%s'", kind)
	}
}
