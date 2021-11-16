//go:build consulent
// +build consulent

package autoconf

import (
	"testing"

	"github.com/hashicorp/consul-licensing/license"
	"github.com/stretchr/testify/mock"
)

type mockedEnterpriseConfig struct {
	EnterpriseConfig

	licenseManager  *mockLicenseManager
	licenseUpdateCh chan string
}

func newMockedEnterpriseConfig(t *testing.T) *mockedEnterpriseConfig {
	mlic := newMockLicenseManager(t)
	licUpdates := make(chan string, 1)

	t.Cleanup(func() {
		mlic.AssertExpectations(t)
		close(licUpdates)
	})

	return &mockedEnterpriseConfig{
		EnterpriseConfig: EnterpriseConfig{
			LicenseManager:  mlic,
			LicenseUpdateCh: licUpdates,
		},

		licenseManager:  mlic,
		licenseUpdateCh: licUpdates,
	}
}

type mockLicenseManager struct {
	mock.Mock
}

func newMockLicenseManager(t *testing.T) *mockLicenseManager {
	m := mockLicenseManager{}
	m.Test(t)
	return &m
}

func (m *mockLicenseManager) SetLicense(lic string) (*license.License, error) {
	ret := m.Called(lic)
	parsedRaw := ret.Get(0)
	if parsedRaw == nil {
		return nil, ret.Error(1)
	}
	return parsedRaw.(*license.License), ret.Error(1)
}

func (m *mockLicenseManager) License() (*license.License, error) {
	ret := m.Called()
	lic := ret.Get(0)
	if lic == nil {
		return nil, ret.Error(1)
	}
	return lic.(*license.License), ret.Error(1)
}
