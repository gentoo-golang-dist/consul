//go:build consulent
// +build consulent

package agent

func (m *delegateMock) NotifyLicenseUpdate() {
	m.Called()
}

func (m *delegateMock) LicenseCheck() {
	m.Called()
}
