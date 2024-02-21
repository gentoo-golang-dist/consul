//go:build consulent

package testing

import (
	"github.com/stretchr/testify/mock"

	"github.com/hashicorp/go-hclog"

	svc "github.com/hashicorp/consul/agent/grpc-external/services/resource"
	"github.com/hashicorp/consul/internal/resource"
	"github.com/hashicorp/consul/proto-public/pbresource"
)

// CE builder + license manager
type Builder struct {
	registry       resource.Registry
	registerFns    []func(resource.Registry)
	useV2Tenancy   bool
	tenancies      []*pbresource.Tenancy
	aclResolver    svc.ACLResolver
	serviceImpl    *svc.Server
	cloning        bool
	licenseManager svc.LicenseManager
}

func (b *Builder) WithLicenseManager(licenseManager svc.LicenseManager) *Builder {
	b.licenseManager = licenseManager
	return b
}

func (b *Builder) ensureLicenseManager() {
	if b.licenseManager != nil {
		return
	}
	mockLicenseManager := &svc.MockLicenseManager{}
	mockLicenseManager.
		On("FeatureCheck", mock.Anything, mock.Anything, mock.Anything).
		Return(nil)
	b.licenseManager = mockLicenseManager
}

func (b *Builder) newConfig(logger hclog.Logger, backend svc.Backend, tenancyBridge resource.TenancyBridge) *svc.Config {
	return &svc.Config{
		Logger:         logger,
		Registry:       b.registry,
		Backend:        backend,
		ACLResolver:    b.aclResolver,
		TenancyBridge:  tenancyBridge,
		UseV2Tenancy:   b.useV2Tenancy,
		LicenseManager: b.licenseManager,
	}
}
